package linkexpand

import (
	"bytes"
	"container/list"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "golang.org/x/image/webp"
	"sumika-native/internal/channel/types"
	"sumika-native/internal/linkreader"
	"sumika-native/internal/toolchain"
)

const (
	imageLimit        int64 = 20_000_000
	defaultImageSlots       = 6
	defaultVideoSlots       = 2
)

// MediaManager 不持有协议端。图片槽（6）与视频/动图重任务槽（2）独立隔离，文件只进自己的实例目录。
// 内置短期 LRU 媒体缓存与 singleflight（默认 10 分钟 TTL、256 MiB 容量），跨群并发只下载/转码一次。
type MediaManager struct {
	fetch          *linkreader.Fetcher
	root, instance string
	imageSlots     chan struct{}
	videoSlots     chan struct{}

	cacheOff      bool
	cacheTTL      time.Duration
	cacheMaxBytes int64
	nowFn         func() time.Time

	baseCtx    context.Context
	baseCancel context.CancelFunc
	flightWG   sync.WaitGroup
	activeWG   sync.WaitGroup

	cacheMu       sync.Mutex
	closed        bool
	cacheBytes    int64
	cacheHits     int64
	cacheCoalesce int64
	cacheMisses   int64
	lru           *list.List
	entries       map[string]*cachedMedia
	inflight      map[string]*mediaFlight
}

func NewMedia(fetch *linkreader.Fetcher, dataDir string) *MediaManager {
	return NewMediaWithOptions(fetch, dataDir, MediaOptions{})
}

func NewMediaWithOptions(fetch *linkreader.Fetcher, dataDir string, opt MediaOptions) *MediaManager {
	ttl := opt.CacheTTL
	if ttl <= 0 {
		ttl = defaultMediaCacheTTL
	}
	maxBytes := opt.CacheMaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultMediaCacheMaxBytes
	}
	baseCtx, baseCancel := context.WithCancel(context.Background())
	return &MediaManager{
		fetch:         fetch,
		root:          filepath.Join(dataDir, "go", "tmp", "link-expand"),
		instance:      rand.Text(),
		imageSlots:    make(chan struct{}, defaultImageSlots),
		videoSlots:    make(chan struct{}, defaultVideoSlots),
		cacheOff:      opt.DisableCache,
		cacheTTL:      ttl,
		cacheMaxBytes: maxBytes,
		nowFn:         opt.Now,
		baseCtx:       baseCtx,
		baseCancel:    baseCancel,
		lru:           list.New(),
		entries:       map[string]*cachedMedia{},
		inflight:      map[string]*mediaFlight{},
	}
}
func acquireSlot(ctx context.Context, slots chan struct{}) error {
	select {
	case slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (m *MediaManager) acquireImage(ctx context.Context) error {
	return acquireSlot(ctx, m.imageSlots)
}
func (m *MediaManager) doneImage() { <-m.imageSlots }
func (m *MediaManager) acquireVideo(ctx context.Context) error {
	return acquireSlot(ctx, m.videoSlots)
}
func (m *MediaManager) doneVideo() { <-m.videoSlots }

// Sweep 只能由已持有后台独占运行锁的宿主调用；不跟随目录中的符号链接。
func (m *MediaManager) Sweep(now time.Time) error {
	entries, e := os.ReadDir(m.root)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	var out error
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || entry.Name() == m.instance {
			continue
		}
		info, e := entry.Info()
		if e != nil {
			out = errors.Join(out, e)
			continue
		}
		if now.Sub(info.ModTime()) > time.Hour {
			out = errors.Join(out, os.RemoveAll(filepath.Join(m.root, entry.Name())))
		}
	}
	return out
}
func (m *MediaManager) job() (string, error) {
	p := filepath.Join(m.root, m.instance, rand.Text())
	return p, os.MkdirAll(p, 0700)
}
func (m *MediaManager) Image(ctx context.Context, platform string, src linkreader.Media) (Loaded, error) {
	if src.URL.State != "available" || strings.TrimSpace(src.URL.Value) == "" {
		return Loaded{}, ErrPlayback
	}
	hasPixivFallback := platform == "pixiv" && src.Fallback != nil && src.Fallback.URL.State == "available" && src.Fallback.URL.Value != ""
	if src.Size.State == "available" && src.Size.Value > imageLimit && !hasPixivFallback {
		return Loaded{}, linkreader.ErrMediaLimit
	}
	if m.cacheOff {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		return m.fetchImageDirect(ctx, platform, src)
	}
	key := imageCacheKey(platform, src)
	budget := &linkreader.ByteBudget{Limit: imageLimit}
	return m.doCached(ctx, key, 20*time.Second, imageLimit, budget, func(flightCtx context.Context) (*cachedMedia, error) {
		loaded, err := m.fetchImageDirect(flightCtx, platform, src)
		if err != nil {
			return nil, err
		}
		return &cachedMedia{
			kind:     loaded.Kind,
			mime:     loaded.Resource.MIME,
			width:    loaded.Resource.Width,
			height:   loaded.Resource.Height,
			size:     loaded.Resource.Size,
			note:     loaded.Note,
			received: loaded.Received,
			mem:      loaded.Resource,
		}, nil
	})
}

func (m *MediaManager) fetchImageDirect(ctx context.Context, platform string, src linkreader.Media) (Loaded, error) {
	if e := m.acquireImage(ctx); e != nil {
		return Loaded{}, e
	}
	defer m.doneImage()
	if src.URL.State != "available" {
		return Loaded{}, ErrPlayback
	}
	raw, received, e := m.read(ctx, platform, src.URL.Value, imageLimit, src.Size)
	note := ""
	// 原图超限有两种情形：响应头里的 Content-Length 就超了（一个字节都没收，received 是 0，pixiv 的真实响应都是这样），
	// 或没有长度、流到一半才超。两种都改取 regular；以前只认后一种，真实的 24 MB 原图根本不会退档。
	if errors.Is(e, linkreader.ErrMediaLimit) && platform == "pixiv" && src.Fallback != nil && src.Fallback.URL.State == "available" && src.Fallback.URL.Value != "" {
		originalReceived := received
		raw, received, e = m.read(ctx, platform, src.Fallback.URL.Value, imageLimit, linkreader.Field[int64]{})
		received += originalReceived
		note = "原图超过20 MB，使用regular"
	}
	if e != nil {
		return Loaded{}, e
	}
	cfg, format, e := image.DecodeConfig(bytes.NewReader(raw))
	if e != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 40_000_000 {
		return Loaded{}, ErrContainer
	}
	mime := map[string]string{"jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif", "webp": "image/webp"}[format]
	if mime == "" {
		return Loaded{}, ErrContainer
	}
	kind := types.BodyImage
	if format == "gif" {
		kind = types.BodyGIF
	}
	return Loaded{Resource: types.MemoryMedia(rand.Text(), mime, cfg.Width, cfg.Height, raw), Kind: kind, Note: note, Received: received}, nil
}
func (m *MediaManager) read(ctx context.Context, platform, raw string, limit int64, size linkreader.Field[int64]) ([]byte, int64, error) {
	if size.State == "available" && size.Value > limit {
		return nil, 0, linkreader.ErrMediaLimit
	}
	var b bytes.Buffer
	budget := &linkreader.ByteBudget{Limit: limit}
	e := m.fetch.Stream(ctx, platform, raw, &b, budget)
	return b.Bytes(), budget.Received(), e
}
func (m *MediaManager) download(ctx context.Context, platform string, src linkreader.Media, path string, budget *linkreader.ByteBudget) error {
	if src.URL.State != "available" || src.URL.Value == "" {
		return ErrPlayback
	}
	if src.Size.State == "available" && src.Size.Value > budget.Remaining() {
		return linkreader.ErrMediaLimit
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	e = m.fetch.Stream(ctx, platform, src.URL.Value, f, budget)
	return errors.Join(e, f.Close())
}
func (m *MediaManager) Video(ctx context.Context, platform string, r *linkreader.Result, src linkreader.Media, limits VideoLimits, toGIF bool) (loaded Loaded, err error) {
	if !limits.Enabled {
		return Loaded{}, ErrVideoDisabled
	}
	key := ""
	if !m.cacheOff && limits.Bytes > 0 {
		key = videoCacheKey(platform, r, src, limits, toGIF)
	}
	if key == "" {
		ctx, cancel := context.WithTimeout(ctx, limits.Timeout)
		defer cancel()
		return m.fetchVideoDirect(ctx, platform, r, src, limits, toGIF)
	}
	maxBytes := limits.Bytes
	if toGIF && imageLimit < maxBytes {
		maxBytes = imageLimit
	}
	budget := &linkreader.ByteBudget{Limit: limits.Bytes}
	return m.doCached(ctx, key, limits.Timeout, maxBytes, budget, func(flightCtx context.Context) (*cachedMedia, error) {
		return m.fetchVideoForCache(flightCtx, platform, r, src, limits, toGIF)
	})
}

func (m *MediaManager) fetchVideoDirect(ctx context.Context, platform string, r *linkreader.Result, src linkreader.Media, limits VideoLimits, toGIF bool) (loaded Loaded, err error) {
	if e := m.acquireVideo(ctx); e != nil {
		return Loaded{}, e
	}
	defer m.doneVideo()
	return m.downloadVideo(ctx, platform, r, src, limits, toGIF)
}

func (m *MediaManager) fetchVideoForCache(ctx context.Context, platform string, r *linkreader.Result, src linkreader.Media, limits VideoLimits, toGIF bool) (*cachedMedia, error) {
	if e := m.acquireVideo(ctx); e != nil {
		return nil, e
	}
	defer m.doneVideo()
	loaded, err := m.downloadVideo(ctx, platform, r, src, limits, toGIF)
	if err != nil {
		return nil, err
	}
	if toGIF || !loaded.Resource.FileAvailable() {
		return &cachedMedia{
			kind:     loaded.Kind,
			mime:     loaded.Resource.MIME,
			width:    loaded.Resource.Width,
			height:   loaded.Resource.Height,
			size:     loaded.Resource.Size,
			note:     loaded.Note,
			received: loaded.Received,
			mem:      loaded.Resource,
		}, nil
	}
	srcPath, err := loaded.Resource.FileName()
	if err != nil {
		_ = loaded.Resource.Release()
		return nil, err
	}
	size, mime, w, h, kind, note, received := loaded.Resource.Size, loaded.Resource.MIME, loaded.Resource.Width, loaded.Resource.Height, loaded.Kind, loaded.Note, loaded.Received
	cacheDir, err := m.cacheEntryDir()
	if err != nil {
		_ = loaded.Resource.Release()
		return nil, err
	}
	cachePath := filepath.Join(cacheDir, "video.mp4")
	// 先建硬链接（不拷数据、不依赖关闭原句柄，Windows 下可安全跨目录链接），再释放本次下载的临时目录及中间轨文件。
	if err := linkOrCopyFile(srcPath, cachePath); err != nil {
		_ = os.RemoveAll(cacheDir)
		_ = loaded.Resource.Release()
		return nil, err
	}
	_ = loaded.Resource.Release()
	return &cachedMedia{
		kind:     kind,
		mime:     mime,
		width:    w,
		height:   h,
		size:     size,
		note:     note,
		received: received,
		filePath: cachePath,
		fileDir:  cacheDir,
		fileName: "video.mp4",
	}, nil
}

func (m *MediaManager) downloadVideo(ctx context.Context, platform string, r *linkreader.Result, src linkreader.Media, limits VideoLimits, toGIF bool) (loaded Loaded, err error) {
	budget := &linkreader.ByteBudget{Limit: limits.Bytes}
	playback := linkreader.Playback{}
	var videoCandidates []linkreader.Media
	if platform == "bilibili" && src.URL.State != "available" {
		playback, err = m.fetch.BiliPlayback(ctx, r)
		if err != nil {
			return Loaded{}, err
		}
	} else {
		// 候选必须是取数层给出的 MP4；按码率降序保留备选，下载超 maxMB 时自动降选次高码率，清单不交给外部程序联网。
		videoCandidates = mp4Candidates(src)
		if len(videoCandidates) == 0 {
			videoCandidates = []linkreader.Media{src}
		}
		playback.Video = []linkreader.Media{videoCandidates[0]}
	}
	dir, e := m.job()
	if e != nil {
		return Loaded{}, e
	}
	owned := false
	defer func() {
		if !owned {
			err = errors.Join(err, os.RemoveAll(dir))
		}
	}()
	var videoPaths, audioPaths []string
	var totalReceived int64
	if len(videoCandidates) > 1 {
		// 多码率 MP4 候选（例如 X 推文视频）：从最高码率起依次尝试，仅遇 ErrMediaLimit 时降选下一档。
		var lastErr error
		picked := ""
		for i, cand := range videoCandidates {
			p := filepath.Join(dir, fmt.Sprintf("track-0-%d.mp4", i))
			candBudget := &linkreader.ByteBudget{Limit: limits.Bytes}
			e = m.download(ctx, platform, cand, p, candBudget)
			totalReceived += candBudget.Received()
			if e != nil {
				_ = os.Remove(p)
				if errors.Is(e, linkreader.ErrMediaLimit) {
					lastErr = e
					continue
				}
				return Loaded{}, e
			}
			if e = mp4(p); e != nil {
				return Loaded{}, e
			}
			picked = p
			break
		}
		if picked == "" {
			if lastErr != nil {
				return Loaded{}, lastErr
			}
			return Loaded{}, ErrPlayback
		}
		videoPaths = append(videoPaths, picked)
		budget.Add(totalReceived)
	} else {
		type trackJob struct {
			group int
			idx   int
			media linkreader.Media
			path  string
		}
		var jobs []trackJob
		for i, t := range playback.Video {
			jobs = append(jobs, trackJob{group: 0, idx: i, media: t, path: filepath.Join(dir, fmt.Sprintf("track-0-%d.mp4", i))})
		}
		for i, t := range playback.Audio {
			jobs = append(jobs, trackJob{group: 1, idx: i, media: t, path: filepath.Join(dir, fmt.Sprintf("track-1-%d.mp4", i))})
		}
		videoPaths = make([]string, len(playback.Video))
		audioPaths = make([]string, len(playback.Audio))
		if len(jobs) == 1 {
			job := jobs[0]
			if e = m.download(ctx, platform, job.media, job.path, budget); e != nil {
				return Loaded{}, e
			}
			if e = mp4(job.path); e != nil {
				return Loaded{}, e
			}
			if job.group == 0 {
				videoPaths[job.idx] = job.path
			} else {
				audioPaths[job.idx] = job.path
			}
		} else if len(jobs) > 1 {
			dlCtx, dlCancel := context.WithCancel(ctx)
			defer dlCancel()
			sem := make(chan struct{}, min(4, len(jobs)))
			var errMu sync.Mutex
			var firstErr error
			recordErr := func(err error) {
				errMu.Lock()
				if firstErr == nil || (errors.Is(firstErr, context.Canceled) && !errors.Is(err, context.Canceled)) {
					firstErr = err
				}
				errMu.Unlock()
				dlCancel()
			}
			var wg sync.WaitGroup
			for _, job := range jobs {
				wg.Add(1)
				go func() {
					defer wg.Done()
					select {
					case sem <- struct{}{}:
					case <-dlCtx.Done():
						recordErr(dlCtx.Err())
						return
					}
					defer func() { <-sem }()
					if e := m.download(dlCtx, platform, job.media, job.path, budget); e != nil {
						recordErr(e)
						return
					}
					if e := mp4(job.path); e != nil {
						recordErr(e)
						return
					}
					if job.group == 0 {
						videoPaths[job.idx] = job.path
					} else {
						audioPaths[job.idx] = job.path
					}
				}()
			}
			wg.Wait()
			if firstErr != nil {
				return Loaded{}, firstErr
			}
		}
	}
	if len(videoPaths) == 0 {
		return Loaded{}, ErrPlayback
	}
	output := videoPaths[0]
	if len(videoPaths) > 1 || len(audioPaths) > 0 {
		args := []string{"-v", "error", "-nostdin", "-threads", "1", "-y"}
		if len(videoPaths) > 1 {
			var list strings.Builder
			for _, p := range videoPaths {
				fmt.Fprintf(&list, "file '%s'\n", filepath.Base(p))
			}
			manifest := filepath.Join(dir, "concat.txt")
			if e = os.WriteFile(manifest, []byte(list.String()), 0600); e != nil {
				return Loaded{}, e
			}
			args = append(args, "-protocol_whitelist", "file,pipe", "-f", "concat", "-safe", "1", "-i", manifest)
		} else {
			args = append(args, movInput(output)...)
		}
		if len(audioPaths) > 0 {
			args = append(args, movInput(audioPaths[0])...)
			args = append(args, "-map", "0:v:0", "-map", "1:a:0")
		}
		output = filepath.Join(dir, "combined.mp4")
		args = append(args, "-c", "copy", "-movflags", "+faststart", output)
		if _, e = m.command(ctx, "ffmpeg", args...); e != nil {
			return Loaded{}, e
		}
	}
	if e = m.probe(ctx, output); e != nil {
		return Loaded{}, e
	}
	if toGIF {
		gifPath := filepath.Join(dir, "animation.gif")
		args := []string{"-v", "error", "-nostdin", "-threads", "2", "-filter_complex_threads", "2", "-y"}
		args = append(args, movInput(output)...)
		args = append(args, "-filter_complex", "fps=15,scale=w='min(720,iw)':h='min(720,ih)':force_original_aspect_ratio=decrease,split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse", "-loop", "0", gifPath)
		if _, e = m.command(ctx, "ffmpeg", args...); e != nil {
			return Loaded{}, e
		}
		st, e := os.Stat(gifPath)
		if e != nil {
			return Loaded{}, e
		}
		if st.Size() > imageLimit {
			return Loaded{}, linkreader.ErrMediaLimit
		}
		raw, e := os.ReadFile(gifPath)
		if e != nil {
			return Loaded{}, e
		}
		cfg, _, e := image.DecodeConfig(bytes.NewReader(raw))
		if e != nil {
			return Loaded{}, ErrContainer
		}
		return Loaded{Resource: types.MemoryMedia(rand.Text(), "image/gif", cfg.Width, cfg.Height, raw), Kind: types.BodyGIF, Received: budget.Received()}, nil
	}
	st, e := os.Stat(output)
	if e != nil {
		return Loaded{}, e
	}
	if st.Size() > limits.Bytes {
		return Loaded{}, linkreader.ErrMediaLimit
	}
	f, e := os.Open(output)
	if e != nil {
		return Loaded{}, e
	}
	resource, e := types.FileMedia(rand.Text(), "video/mp4", f, func() error { return os.RemoveAll(dir) })
	if e != nil {
		f.Close()
		return Loaded{}, e
	}
	owned = true
	return Loaded{Resource: resource, Kind: types.BodyVideo, Received: budget.Received()}, nil
}

// mp4Candidates 把视频源整理成按码率降序的 MP4 下载候选列表（保留单条 URL 既有逻辑，去重不重复下）。
func mp4Candidates(src linkreader.Media) []linkreader.Media {
	variants := src.MP4VariantsDesc()
	out := make([]linkreader.Media, 0, len(variants)+1)
	seen := map[string]bool{}
	add := func(urlField linkreader.Field[string], sizeField linkreader.Field[int64]) {
		if urlField.State != "available" || urlField.Value == "" || seen[urlField.Value] {
			return
		}
		seen[urlField.Value] = true
		cand := src
		cand.URL, cand.Size = urlField, sizeField
		out = append(out, cand)
	}
	if len(variants) > 0 {
		for _, v := range variants {
			add(v.URL, v.Size)
		}
		// 若 src.URL 不在变体列表里（兼容手工构造或特殊来源），优先放在最前
		if src.URL.State == "available" && src.URL.Value != "" && !seen[src.URL.Value] {
			first := src
			out = append([]linkreader.Media{first}, out...)
		}
		return out
	}
	add(src.URL, src.Size)
	return out
}
func mp4(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	var b [12]byte
	if _, e = io.ReadFull(f, b[:]); e != nil || string(b[4:8]) != "ftyp" {
		return ErrContainer
	}
	return nil
}
func movInput(path string) []string {
	return []string{"-protocol_whitelist", "file,pipe", "-enable_drefs", "0", "-use_absolute_path", "0", "-i", path}
}

type diagnostic struct{ bytes.Buffer }

func (b *diagnostic) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 64*1024 {
		return 0, errors.New("转换诊断超过64 KiB")
	}
	return b.Buffer.Write(p)
}

// mediaTool 向登记表要：自带 → qq.media 配置 → PATH。
func mediaTool(name string) (string, error) {
	if r, ok := toolchain.Lookup(name); ok {
		return r.Path, nil
	}
	return "", fmt.Errorf("没找到 %s", name)
}

func (m *MediaManager) command(ctx context.Context, name string, args ...string) ([]byte, error) {
	path, e := mediaTool(name)
	if e != nil {
		return nil, e
	}
	cmd := exec.CommandContext(ctx, path, args...)
	mediaPriority(cmd)
	cmd.WaitDelay = time.Second
	var out, stderr diagnostic
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if e := cmd.Run(); e != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("媒体转换或验证失败")
	}
	return out.Bytes(), nil
}
func (m *MediaManager) probe(ctx context.Context, path string) error {
	args := []string{"-v", "error", "-threads", "1", "-protocol_whitelist", "file,pipe", "-enable_drefs", "0", "-use_absolute_path", "0", "-show_entries", "stream=codec_type,width,height", "-of", "json", path}
	raw, e := m.command(ctx, "ffprobe", args...)
	if e != nil {
		return e
	}
	var p struct {
		Streams []struct {
			Type          string `json:"codec_type"`
			Width, Height int
		}
	}
	if e = json.Unmarshal(raw, &p); e != nil {
		return ErrContainer
	}
	for _, s := range p.Streams {
		if s.Type == "video" && s.Width > 0 && s.Height > 0 && int64(s.Width)*int64(s.Height) <= 40_000_000 {
			return nil
		}
	}
	return ErrContainer
}
