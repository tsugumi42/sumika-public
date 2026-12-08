package linkexpand

import (
	"container/list"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sumika-native/internal/channel/types"
	"sumika-native/internal/linkreader"
)

const (
	defaultMediaCacheTTL      = 10 * time.Minute
	defaultMediaCacheMaxBytes = 256 << 20 // 256 MiB
)

// MediaOptions 控制 MediaManager 的进程内短期媒体缓存；零值启用默认 10 分钟 TTL 与 256 MiB 容量上限。
type MediaOptions struct {
	CacheTTL      time.Duration    // <=0 使用默认 10 分钟
	CacheMaxBytes int64            // <=0 使用默认 256 MiB
	DisableCache  bool             // 为真关闭短期缓存
	Now           func() time.Time // nil 使用 time.Now
}

type cachedMedia struct {
	key      string
	kind     string
	mime     string
	width    int
	height   int
	size     int64
	note     string
	received int64
	expires  time.Time

	// 内存媒体：缓存持有只读模板，命中时通过 Share 零拷贝产出独立生命周期视图。
	mem *types.MediaResource
	// 磁盘媒体：仅记录缓存路径与所属目录（不长期占用文件句柄），命中时硬链接或流式拷贝到本次请求目录。
	filePath string
	fileDir  string
	fileName string

	elem    *list.Element
	refs    int
	evicted bool
}

type mediaFlight struct {
	waiters  int
	finished bool
	holdRef  bool
	cancel   context.CancelFunc
	done     chan struct{}
	entry    *cachedMedia
	err      error
}

func (m *MediaManager) now() time.Time {
	if m.nowFn != nil {
		return m.nowFn()
	}
	return time.Now()
}

func (m *MediaManager) cacheEntryDir() (string, error) {
	p := filepath.Join(m.root, m.instance, "cache", rand.Text())
	return p, os.MkdirAll(p, 0o700)
}

// Close 取消在途缓存下载并彻底清理短期缓存目录中的磁盘文件；幂等，可重复调用。
func (m *MediaManager) Close() error {
	if m == nil {
		return nil
	}
	m.cacheMu.Lock()
	already := m.closed
	m.closed = true
	m.cacheMu.Unlock()
	if !already && m.baseCancel != nil {
		m.baseCancel()
	}
	m.flightWG.Wait()
	m.activeWG.Wait()

	var removeDirs []string
	m.cacheMu.Lock()
	for _, entry := range m.entries {
		if dir := m.evictLocked(entry); dir != "" {
			removeDirs = append(removeDirs, dir)
		}
	}
	m.cacheBytes = 0
	m.cacheMu.Unlock()

	var out error
	for _, dir := range removeDirs {
		out = errors.Join(out, os.RemoveAll(dir))
	}
	cacheDir := filepath.Join(m.root, m.instance, "cache")
	if err := os.RemoveAll(cacheDir); err != nil && !os.IsNotExist(err) {
		out = errors.Join(out, err)
	}
	_ = os.Remove(filepath.Join(m.root, m.instance))
	return out
}

func (m *MediaManager) evictLocked(e *cachedMedia) string {
	delete(m.entries, e.key)
	if e.elem != nil {
		m.lru.Remove(e.elem)
		e.elem = nil
	}
	m.cacheBytes -= e.size
	if m.cacheBytes < 0 {
		m.cacheBytes = 0
	}
	e.evicted = true
	if e.refs == 0 && e.fileDir != "" {
		dir := e.fileDir
		e.fileDir = ""
		return dir
	}
	return ""
}

func (m *MediaManager) pruneExpiredLocked(now time.Time) []string {
	var dropDirs []string
	for _, e := range m.entries {
		if !now.Before(e.expires) {
			if dir := m.evictLocked(e); dir != "" {
				dropDirs = append(dropDirs, dir)
			}
		}
	}
	return dropDirs
}

func (m *MediaManager) insertLocked(entry *cachedMedia) []string {
	var dropDirs []string
	if old, exists := m.entries[entry.key]; exists {
		if dir := m.evictLocked(old); dir != "" {
			dropDirs = append(dropDirs, dir)
		}
	}
	for m.cacheBytes+entry.size > m.cacheMaxBytes {
		back := m.lru.Back()
		if back == nil {
			break
		}
		victim := back.Value.(*cachedMedia)
		if dir := m.evictLocked(victim); dir != "" {
			dropDirs = append(dropDirs, dir)
		}
	}
	entry.elem = m.lru.PushFront(entry)
	m.entries[entry.key] = entry
	m.cacheBytes += entry.size
	return dropDirs
}

func (m *MediaManager) releaseEntry(e *cachedMedia) {
	var removeDir string
	m.cacheMu.Lock()
	e.refs--
	if e.refs == 0 && e.evicted && e.fileDir != "" {
		removeDir = e.fileDir
		e.fileDir = ""
	}
	m.cacheMu.Unlock()
	if removeDir != "" {
		_ = os.RemoveAll(removeDir)
	}
}

// MediaCacheStats 描述短期媒体缓存当前的运行状态，用于控制面展示。
type MediaCacheStats struct {
	Enabled    bool  `json:"enabled"`
	Entries    int   `json:"entries"`
	Bytes      int64 `json:"bytes"`
	MaxBytes   int64 `json:"maxBytes"`
	TTLSeconds int   `json:"ttlSeconds"`
	Hits       int64 `json:"hits"`
	Coalesced  int64 `json:"coalesced"`
	Misses     int64 `json:"misses"`
}

// Stats 返回短期媒体缓存当前快照（自动先清掉已过期的条目）。
func (m *MediaManager) Stats() MediaCacheStats {
	if m == nil {
		return MediaCacheStats{}
	}
	m.cacheMu.Lock()
	staleDirs := m.pruneExpiredLocked(m.now())
	out := MediaCacheStats{
		Enabled:    !m.cacheOff,
		Entries:    len(m.entries),
		Bytes:      m.cacheBytes,
		MaxBytes:   m.cacheMaxBytes,
		TTLSeconds: int(m.cacheTTL / time.Second),
		Hits:       m.cacheHits,
		Coalesced:  m.cacheCoalesce,
		Misses:     m.cacheMisses,
	}
	m.cacheMu.Unlock()
	removeDirs(staleDirs)
	return out
}

// ClearCache 清空当前已缓存的全部图片/视频条目（正在发送的引用会在释放后自动删盘），返回清除条目数。
func (m *MediaManager) ClearCache() int {
	if m == nil {
		return 0
	}
	var dropDirs []string
	m.cacheMu.Lock()
	n := len(m.entries)
	for _, entry := range m.entries {
		if dir := m.evictLocked(entry); dir != "" {
			dropDirs = append(dropDirs, dir)
		}
	}
	m.cacheBytes = 0
	m.cacheMu.Unlock()
	removeDirs(dropDirs)
	return n
}

func removeDirs(dirs []string) {
	for _, dir := range dirs {
		_ = os.RemoveAll(dir)
	}
}

// doCached 查询短期 LRU 缓存；未命中时通过可取消的 singleflight 合并同键并发请求，只下载/转码一次且仅缓存成功结果。
func (m *MediaManager) doCached(ctx context.Context, key string, timeout time.Duration, maxBytes int64, budget *linkreader.ByteBudget, fn func(context.Context) (*cachedMedia, error)) (Loaded, error) {
	if err := ctx.Err(); err != nil {
		return Loaded{}, err
	}
	m.cacheMu.Lock()
	if m.closed {
		m.cacheMu.Unlock()
		return Loaded{}, context.Canceled
	}
	now := m.now()
	staleDirs := m.pruneExpiredLocked(now)
	if e, ok := m.entries[key]; ok {
		m.cacheHits++
		m.lru.MoveToFront(e.elem)
		e.refs++
		m.activeWG.Add(1)
		m.cacheMu.Unlock()
		removeDirs(staleDirs)
		defer m.activeWG.Done()
		defer m.releaseEntry(e)
		return m.materialize(e, maxBytes, budget, true)
	}
	call := m.inflight[key]
	if call != nil {
		m.cacheCoalesce++
		call.waiters++
		m.cacheMu.Unlock()
		removeDirs(staleDirs)
	} else {
		m.cacheMisses++
		flightCtx, flightCancel := context.WithTimeout(m.baseCtx, timeout)
		call = &mediaFlight{
			waiters: 1,
			cancel:  flightCancel,
			done:    make(chan struct{}),
		}
		m.inflight[key] = call
		m.flightWG.Add(1)
		m.cacheMu.Unlock()
		removeDirs(staleDirs)
		go m.runFlight(key, call, flightCtx, fn)
	}

	select {
	case <-call.done:
		m.cacheMu.Lock()
		call.waiters--
		lastWaiter := call.waiters == 0
		entry, err := call.entry, call.err
		var dropDir string
		if err == nil && entry != nil {
			if m.closed {
				err = context.Canceled
			} else {
				entry.refs++
				m.activeWG.Add(1)
			}
		}
		if lastWaiter && entry != nil && call.holdRef {
			call.holdRef = false
			entry.refs--
			if entry.refs == 0 && entry.evicted && entry.fileDir != "" {
				dropDir = entry.fileDir
				entry.fileDir = ""
			}
		}
		m.cacheMu.Unlock()
		if dropDir != "" {
			_ = os.RemoveAll(dropDir)
		}
		if err != nil {
			return Loaded{}, err
		}
		defer m.activeWG.Done()
		defer m.releaseEntry(entry)
		return m.materialize(entry, maxBytes, budget, false)

	case <-ctx.Done():
		m.cacheMu.Lock()
		call.waiters--
		lastWaiter := call.waiters == 0
		finished := call.finished
		var cancelFn context.CancelFunc
		var dropDir string
		if lastWaiter {
			if !finished {
				cancelFn = call.cancel
				if m.inflight[key] == call {
					delete(m.inflight, key)
				}
			} else if call.entry != nil && call.holdRef {
				call.holdRef = false
				call.entry.refs--
				if call.entry.refs == 0 && call.entry.evicted && call.entry.fileDir != "" {
					dropDir = call.entry.fileDir
					call.entry.fileDir = ""
				}
			}
		}
		m.cacheMu.Unlock()
		if cancelFn != nil {
			cancelFn()
		}
		if dropDir != "" {
			_ = os.RemoveAll(dropDir)
		}
		return Loaded{}, ctx.Err()
	}
}

func (m *MediaManager) runFlight(key string, call *mediaFlight, flightCtx context.Context, fn func(context.Context) (*cachedMedia, error)) {
	defer m.flightWG.Done()
	defer call.cancel()
	entry, err := fn(flightCtx)

	var dropDirs []string
	m.cacheMu.Lock()
	if m.inflight[key] == call {
		delete(m.inflight, key)
	}
	call.finished = true
	if err == nil && entry != nil {
		now := m.now()
		dropDirs = append(dropDirs, m.pruneExpiredLocked(now)...)
		if !m.closed && entry.size <= m.cacheMaxBytes {
			entry.key = key
			entry.expires = now.Add(m.cacheTTL)
			dropDirs = append(dropDirs, m.insertLocked(entry)...)
		} else {
			entry.evicted = true
		}
		if call.waiters > 0 {
			call.holdRef = true
			entry.refs++
		} else if entry.evicted && entry.fileDir != "" {
			dropDirs = append(dropDirs, entry.fileDir)
			entry.fileDir = ""
		}
		call.entry = entry
	} else {
		if entry != nil && entry.fileDir != "" {
			dropDirs = append(dropDirs, entry.fileDir)
		}
		call.err = err
	}
	close(call.done)
	m.cacheMu.Unlock()
	removeDirs(dropDirs)
}

func (m *MediaManager) materialize(entry *cachedMedia, maxBytes int64, budget *linkreader.ByteBudget, fromCache bool) (Loaded, error) {
	if maxBytes > 0 && entry.size > maxBytes {
		return Loaded{}, linkreader.ErrMediaLimit
	}
	if budget != nil {
		if entry.size > budget.Remaining() {
			return Loaded{}, linkreader.ErrMediaLimit
		}
		if budget.Add(entry.size) > budget.Limit {
			return Loaded{}, linkreader.ErrMediaLimit
		}
	}
	received := entry.received
	if fromCache && budget != nil {
		received = budget.Received()
	}
	if entry.mem != nil {
		shared := entry.mem.Share(rand.Text())
		if shared == nil {
			return Loaded{}, errors.New("缓存媒体不可读")
		}
		return Loaded{
			Resource: shared,
			Kind:     entry.kind,
			Note:     entry.note,
			Received: received,
		}, nil
	}
	dir, err := m.job()
	if err != nil {
		return Loaded{}, err
	}
	handed := false
	defer func() {
		if !handed {
			_ = os.RemoveAll(dir)
		}
	}()
	name := entry.fileName
	if name == "" {
		name = "video.mp4"
	}
	dstPath := filepath.Join(dir, name)
	if err := linkOrCopyFile(entry.filePath, dstPath); err != nil {
		return Loaded{}, err
	}
	f, err := os.Open(dstPath)
	if err != nil {
		return Loaded{}, err
	}
	res, err := types.FileMedia(rand.Text(), entry.mime, f, func() error { return os.RemoveAll(dir) })
	if err != nil {
		_ = f.Close()
		return Loaded{}, err
	}
	res.Width, res.Height = entry.width, entry.height
	handed = true
	return Loaded{
		Resource: res,
		Kind:     entry.kind,
		Note:     entry.note,
		Received: received,
	}, nil
}

func linkOrCopyFile(src, dst string) error {
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	return copyFileStream(src, dst)
}

func copyFileStream(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return nil
}

func normalizeMediaURL(raw string) string {
	s := strings.TrimSpace(raw)
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	if (u.Scheme == "https" && u.Port() == "443") || (u.Scheme == "http" && u.Port() == "80") {
		u.Host = u.Hostname()
	}
	u.Fragment = ""
	return u.String()
}

func imageCacheKey(platform string, src linkreader.Media) string {
	norm := normalizeMediaURL(src.URL.Value)
	fb := ""
	if platform == "pixiv" && src.Fallback != nil && src.Fallback.URL.State == "available" && src.Fallback.URL.Value != "" {
		fb = normalizeMediaURL(src.Fallback.URL.Value)
	}
	return "img|" + platform + "|" + norm + "|" + fb
}

func videoCacheKey(platform string, r *linkreader.Result, src linkreader.Media, limits VideoLimits, toGIF bool) string {
	if platform == "bilibili" && src.URL.State != "available" {
		if r == nil || r.Platform != "bilibili" || r.Kind != "video" || r.SelectedPart.State != "available" || r.ID == "" || r.SelectedPart.Value.CID == "" {
			return ""
		}
		return fmt.Sprintf("vid|bili|%t|%d|%s|%s", toGIF, limits.Bytes, r.ID, r.SelectedPart.Value.CID)
	}
	cands := mp4Candidates(src)
	if len(cands) == 0 {
		if src.URL.State != "available" || src.URL.Value == "" {
			return ""
		}
		cands = []linkreader.Media{src}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "vid|%s|%t|%d", platform, toGIF, limits.Bytes)
	for _, c := range cands {
		b.WriteByte('|')
		b.WriteString(normalizeMediaURL(c.URL.Value))
	}
	return b.String()
}

func ugoiraCacheKey(p *linkreader.UgoiraInfo) string {
	h := sha256.New()
	for _, f := range p.Frames.Value {
		fmt.Fprintf(h, "%s:%d;", f.File, f.DelayMS)
	}
	return "ugoira|" + normalizeMediaURL(p.ZIP.Value) + "|" + hex.EncodeToString(h.Sum(nil)[:12])
}
