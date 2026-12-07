package linkexpand

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sumika-native/internal/channel/types"
	"sumika-native/internal/linkcard"
	"sumika-native/internal/linkreader"
)

// TestMediaVideoSlotsFullDoesNotBlockImageSlots 验证视频槽（2）占满时不阻塞图片槽（6），且图片槽可并发跑满 6 路。
func TestMediaVideoSlotsFullDoesNotBlockImageSlots(t *testing.T) {
	pngBytes := mediaPNG(t, color.RGBA{R: 20, G: 180, B: 90, A: 255})
	videoStarted := make(chan struct{}, 2)
	releaseVideos := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseVideos) }) }
	defer release()

	var imgArrived atomic.Int32
	imgBarrier := make(chan struct{})

	f, err := linkreader.NewFetcher(linkreader.FetchOptions{
		Rate: linkreader.RateOptions{RequestsPerMinute: 10000},
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if strings.HasPrefix(req.URL.Path, "/slow-") {
				videoStarted <- struct{}{}
				select {
				case <-releaseVideos:
					return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil))}, nil
				case <-req.Context().Done():
					return nil, req.Context().Err()
				}
			}
			// 6 张图片必须同时在途才能越过屏障；如果共享旧的 2 槽会死锁超时。
			if imgArrived.Add(1) == defaultImageSlots {
				close(imgBarrier)
			}
			select {
			case <-imgBarrier:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
			return &http.Response{
				StatusCode:    200,
				Header:        http.Header{"Content-Type": []string{"image/png"}},
				ContentLength: int64(len(pngBytes)),
				Body:          io.NopCloser(bytes.NewReader(pngBytes)),
			}, nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	m := NewMedia(f, t.TempDir())
	defer m.Close()
	limits := VideoLimits{Enabled: true, Timeout: 10 * time.Second, Bytes: 1_000_000}

	var vidWG sync.WaitGroup
	for i := range defaultVideoSlots {
		vidWG.Add(1)
		go func() {
			defer vidWG.Done()
			vidSrc := linkreader.Media{Type: "video", URL: mediaField(fmt.Sprintf("https://video.twimg.com/slow-%d.mp4", i))}
			_, _ = m.Video(context.Background(), "x", nil, vidSrc, limits, false)
		}()
	}
	for range defaultVideoSlots {
		select {
		case <-videoStarted:
		case <-time.After(5 * time.Second):
			t.Fatal("等待视频占满 2 槽超时")
		}
	}

	// 第 3 个视频应被 videoSlots=2 阻塞并在短 ctx 取消时返回
	thirdCtx, thirdCancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer thirdCancel()
	thirdSrc := linkreader.Media{Type: "video", URL: mediaField("https://video.twimg.com/slow-third.mp4")}
	if _, err := m.Video(thirdCtx, "x", nil, thirdSrc, limits, false); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("视频槽满时第 3 个视频应阻塞至超时：%v", err)
	}

	// 两个视频槽全满期间，6 路图片仍能同时并发完成
	imgCtx, imgCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer imgCancel()
	var imgWG sync.WaitGroup
	imgErrs := make([]error, defaultImageSlots)
	for i := range defaultImageSlots {
		imgWG.Add(1)
		go func() {
			defer imgWG.Done()
			src := linkreader.Media{Type: "image", URL: mediaField(fmt.Sprintf("https://pbs.twimg.com/media/img-%d.png", i))}
			loaded, e := m.Image(imgCtx, "x", src)
			if e == nil {
				_ = loaded.Resource.Release()
			}
			imgErrs[i] = e
		}()
	}
	imgWG.Wait()
	for i, e := range imgErrs {
		if e != nil {
			t.Fatalf("视频占满时第 %d 张图片被阻塞或失败：%v", i, e)
		}
	}

	// 释放阻塞的视频协程并验证无临时文件残留
	release()
	vidWG.Wait()
	if count, _ := mediaFiles(t, m.root); count != 0 {
		t.Fatalf("视频退出后残留临时文件：%d", count)
	}
}

type barrierImageLoader struct {
	mu       sync.Mutex
	active   int32
	peak     int32
	wantConc int32
	arrived  int32
	barrier  chan struct{}
	onLoad   func(ctx context.Context, url string) (Loaded, error)
}

func (l *barrierImageLoader) Image(ctx context.Context, _ string, src linkreader.Media) (Loaded, error) {
	l.mu.Lock()
	l.active++
	if l.active > l.peak {
		l.peak = l.active
	}
	if l.wantConc > 0 && l.barrier != nil {
		l.arrived++
		if l.arrived == l.wantConc {
			close(l.barrier)
		}
	}
	barrier := l.barrier
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.active--
		l.mu.Unlock()
	}()
	if barrier != nil {
		select {
		case <-barrier:
		case <-ctx.Done():
			return Loaded{}, ctx.Err()
		}
	}
	return l.onLoad(ctx, src.URL.Value)
}

func (*barrierImageLoader) Video(context.Context, string, *linkreader.Result, linkreader.Media, VideoLimits, bool) (Loaded, error) {
	return Loaded{}, errors.New("不该下载视频")
}
func (*barrierImageLoader) Ugoira(context.Context, *linkreader.UgoiraInfo) (Loaded, error) {
	return Loaded{}, errors.New("不该下载动图")
}

func distinctPNG(t *testing.T, w int) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, w, 4))
	im.Set(0, 0, color.RGBA{R: uint8(w), G: 100, B: 200, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestPrepareMultiImageConcurrentPreservesOrderAndCleansUp 验证多图并发下载（并发度 4）、严格保序以及取消时释放已下资源。
func TestPrepareMultiImageConcurrentPreservesOrderAndCleansUp(t *testing.T) {
	t.Run("多节点9图并发度4且乱序完成仍严格保序", func(t *testing.T) {
		const total = 9
		releaseFirst := make(chan struct{})
		loader := &barrierImageLoader{
			wantConc: maxImageConcurrency,
			barrier:  make(chan struct{}),
		}
		loader.onLoad = func(ctx context.Context, raw string) (Loaded, error) {
			var idx int
			_, _ = fmt.Sscanf(raw, "https://i.pximg.net/p%d.png", &idx)
			// 让第 0 张等第 3 张先完成后再返回，验证结果顺序不随完成顺序打乱
			if idx == 0 {
				select {
				case <-releaseFirst:
				case <-ctx.Done():
					return Loaded{}, ctx.Err()
				}
			}
			if idx == 3 {
				defer func() {
					select {
					case <-releaseFirst:
					default:
						close(releaseFirst)
					}
				}()
			}
			w := 10 + idx
			rawPNG := distinctPNG(t, w)
			return Loaded{Kind: types.BodyImage, Resource: types.MemoryMedia(fmt.Sprintf("img-%d", idx), "image/png", w, 4, rawPNG)}, nil
		}
		nodes := make([]Node, total)
		for i := range total {
			nodes[i] = Node{Name: fmt.Sprintf("p%d", i), Body: []Item{{
				Kind:  types.BodyImage,
				Media: linkreader.Media{Type: "image", URL: mediaField(fmt.Sprintf("https://i.pximg.net/p%d.png", i))},
			}}}
		}
		caps := types.MediaCaps{Image: true, ImageBase64: true, ForwardImage: true}
		p := Preparer{
			Media:   loader,
			Direct:  caps,
			Forward: caps,
			Check:   func(context.Context) error { return nil },
			Guard:   func(context.Context, string) error { return nil },
		}
		d := Draft{Parts: []Part{{Kind: types.PartForward, Nodes: nodes}}}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		prepared, err := p.Prepare(ctx, &linkreader.Result{Platform: "pixiv"}, &d)
		if err != nil {
			t.Fatal(err)
		}
		defer prepared.Release()
		if loader.peak != maxImageConcurrency {
			t.Fatalf("并发峰值应为 %d，实际 %d", maxImageConcurrency, loader.peak)
		}
		gotNodes := prepared.Parts[0].Nodes
		if len(gotNodes) != total {
			t.Fatalf("节点数=%d，应为 %d", len(gotNodes), total)
		}
		for i := range total {
			wantW := 10 + i
			if got := gotNodes[i].Body[0].Media.Width; got != wantW {
				t.Fatalf("第 %d 张图顺序错乱：width=%d，应为 %d", i, got, wantW)
			}
		}
	})

	t.Run("推特卡片多图有界并发且保序", func(t *testing.T) {
		loader := &barrierImageLoader{
			wantConc: maxImageConcurrency,
			barrier:  make(chan struct{}),
		}
		loader.onLoad = func(_ context.Context, raw string) (Loaded, error) {
			var idx int
			if _, err := fmt.Sscanf(raw, "https://pbs.twimg.com/media/pic-%d.jpg", &idx); err != nil {
				idx = 99
			}
			w := 20 + idx
			rawPNG := distinctPNG(t, w)
			return Loaded{Kind: types.BodyImage, Resource: types.MemoryMedia(raw, "image/png", w, 4, rawPNG)}, nil
		}
		cards := linkcard.New()
		defer cards.Close()
		p := Preparer{
			Media:  loader,
			Cards:  cards,
			Direct: types.MediaCaps{Image: true, ImageBase64: true},
			Check:  func(context.Context) error { return nil },
			Guard:  func(context.Context, string) error { return nil },
		}
		r := xPost("四图卡片")
		r.Author.Avatar = av("https://pbs.twimg.com/profile_images/1/avatar.jpg")
		r.Media = av([]linkreader.Media{
			{Type: "image", URL: av("https://pbs.twimg.com/media/pic-0.jpg?format=jpg&name=orig"), Width: av(100), Height: av(100)},
			{Type: "image", URL: av("https://pbs.twimg.com/media/pic-1.jpg?format=jpg&name=orig"), Width: av(100), Height: av(100)},
			{Type: "image", URL: av("https://pbs.twimg.com/media/pic-2.jpg?format=jpg&name=orig"), Width: av(100), Height: av(100)},
			{Type: "image", URL: av("https://pbs.twimg.com/media/pic-3.jpg?format=jpg&name=orig"), Width: av(100), Height: av(100)},
		})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		tw := p.tweetData(ctx, &r, true)
		if loader.peak != maxImageConcurrency {
			t.Fatalf("卡片并发峰值应为 %d，实际 %d", maxImageConcurrency, loader.peak)
		}
		if tw.Author.Avatar == nil {
			t.Fatal("主头像丢失")
		}
		if len(tw.Media) != 4 {
			t.Fatalf("卡片图数=%d", len(tw.Media))
		}
		for i := range 4 {
			if tw.Media[i].Image == nil {
				t.Fatalf("第 %d 张卡片图缺失", i)
			}
			wantW := 20 + i
			if w, _ := tw.Media[i].Image.Size(); w != wantW {
				t.Fatalf("卡片第 %d 张图错序：width=%d，应为 %d", i, w, wantW)
			}
		}
	})

	t.Run("并发预取中途取消必须释放已下资源", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		var mu sync.Mutex
		var created []*types.MediaResource
		firstDone := make(chan struct{})
		secondEntered := make(chan struct{})
		loader := &barrierImageLoader{}
		loader.onLoad = func(c context.Context, raw string) (Loaded, error) {
			if raw == "https://i.pximg.net/cancel-0.png" {
				res := types.MemoryMedia("c0", "image/png", 2, 2, distinctPNG(t, 2))
				mu.Lock()
				created = append(created, res)
				mu.Unlock()
				close(firstDone)
				return Loaded{Kind: types.BodyImage, Resource: res}, nil
			}
			close(secondEntered)
			<-c.Done()
			return Loaded{}, c.Err()
		}
		go func() {
			<-firstDone
			<-secondEntered
			cancel()
		}()
		caps := types.MediaCaps{Image: true, ImageBase64: true}
		p := Preparer{Media: loader, Direct: caps, Check: func(context.Context) error { return nil }, Guard: func(context.Context, string) error { return nil }}
		d := Draft{Parts: []Part{{Kind: types.PartMessage, Body: []Item{
			{Kind: types.BodyImage, Media: linkreader.Media{Type: "image", URL: mediaField("https://i.pximg.net/cancel-0.png")}},
			{Kind: types.BodyImage, Media: linkreader.Media{Type: "image", URL: mediaField("https://i.pximg.net/cancel-1.png")}},
		}}}}
		if _, err := p.Prepare(ctx, &linkreader.Result{Platform: "pixiv"}, &d); !errors.Is(err, context.Canceled) {
			t.Fatalf("取消应返回 context.Canceled：%v", err)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(created) != 1 || created[0].Available() {
			t.Fatalf("取消后已下载资源未释放：created=%d available=%v", len(created), len(created) > 0 && created[0].Available())
		}
	})
}

type lazyThumbLoader struct {
	mu       sync.Mutex
	imgCalls []string
	vidErr   error
}

func (l *lazyThumbLoader) Image(_ context.Context, _ string, src linkreader.Media) (Loaded, error) {
	l.mu.Lock()
	l.imgCalls = append(l.imgCalls, src.URL.Value)
	l.mu.Unlock()
	return Loaded{Kind: types.BodyImage, Resource: types.MemoryMedia("img", "image/png", 2, 2, []byte("png"))}, nil
}
func (l *lazyThumbLoader) Video(context.Context, string, *linkreader.Result, linkreader.Media, VideoLimits, bool) (Loaded, error) {
	if l.vidErr != nil {
		return Loaded{}, l.vidErr
	}
	return Loaded{Kind: types.BodyVideo, Resource: types.MemoryMedia("vid", "video/mp4", 2, 2, []byte("mp4"))}, nil
}
func (*lazyThumbLoader) Ugoira(context.Context, *linkreader.UgoiraInfo) (Loaded, error) {
	return Loaded{}, errors.New("unused")
}

// TestPrepareLazyVideoThumbnail 验证视频成功时不白下备用缩略图，失败/跳过/超限时才下；且独立封面段照常下载。
func TestPrepareLazyVideoThumbnail(t *testing.T) {
	caps := types.MediaCaps{Image: true, ImageBase64: true, Video: true}
	const thumbURL = "https://pbs.twimg.com/thumb.jpg"
	const coverURL = "https://i0.hdslb.com/cover.jpg"

	t.Run("视频成功时不下载备用缩略图", func(t *testing.T) {
		l := &lazyThumbLoader{}
		p := Preparer{Media: l, Direct: caps, Limits: VideoLimits{Enabled: true}, Check: func(context.Context) error { return nil }, Guard: func(context.Context, string) error { return nil }}
		d := Draft{Parts: []Part{{Kind: types.PartMessage, Body: []Item{
			{Kind: types.BodyText, Text: "正文"},
			{Kind: types.BodyVideo, Standalone: true, Media: linkreader.Media{Type: "video", URL: mediaField("https://video.twimg.com/a.mp4"), Thumbnail: mediaField(thumbURL)}},
		}}}}
		prepared, err := p.Prepare(context.Background(), &linkreader.Result{Platform: "x"}, &d)
		if err != nil {
			t.Fatal(err)
		}
		defer prepared.Release()
		if len(l.imgCalls) != 0 {
			t.Fatalf("视频成功时不应下载备用缩略图：%v", l.imgCalls)
		}
	})

	t.Run("视频超限或关闭时懒下载备用缩略图", func(t *testing.T) {
		for name, vidErr := range map[string]error{"超限": linkreader.ErrMediaLimit, "关闭": ErrVideoDisabled} {
			t.Run(name, func(t *testing.T) {
				l := &lazyThumbLoader{vidErr: vidErr}
				p := Preparer{Media: l, Direct: caps, Limits: VideoLimits{Enabled: true}, Check: func(context.Context) error { return nil }, Guard: func(context.Context, string) error { return nil }}
				d := Draft{Parts: []Part{{Kind: types.PartMessage, Body: []Item{
					{Kind: types.BodyText, Text: "正文"},
					{Kind: types.BodyVideo, Standalone: true, Media: linkreader.Media{Type: "video", URL: mediaField("https://video.twimg.com/a.mp4"), Thumbnail: mediaField(thumbURL)}},
				}}}}
				prepared, err := p.Prepare(context.Background(), &linkreader.Result{Platform: "x"}, &d)
				if err != nil {
					t.Fatal(err)
				}
				defer prepared.Release()
				if len(l.imgCalls) != 1 || l.imgCalls[0] != thumbURL {
					t.Fatalf("视频 %s 时应懒下载缩略图：%v", name, l.imgCalls)
				}
				if countVisual(prepared.Parts[0].Body) != 1 {
					t.Fatalf("缩略图未加入正文段：%+v", prepared.Parts[0].Body)
				}
			})
		}
	})

	t.Run("B站独立封面段照常下载且视频成功不重复下缩略图", func(t *testing.T) {
		l := &lazyThumbLoader{}
		p := Preparer{Media: l, Direct: caps, Limits: VideoLimits{Enabled: true}, Check: func(context.Context) error { return nil }, Guard: func(context.Context, string) error { return nil }}
		d := Draft{Parts: []Part{{Kind: types.PartMessage, Body: []Item{
			{Kind: types.BodyImage, Media: linkreader.Media{Type: "image", URL: mediaField(coverURL)}},
			{Kind: types.BodyText, Text: "视频标题"},
			{Kind: types.BodyVideo, Standalone: true, Media: linkreader.Media{Type: "video", URL: mediaField("https://upos.bilivideo.com/v.mp4"), Thumbnail: mediaField(thumbURL)}},
		}}}}
		prepared, err := p.Prepare(context.Background(), &linkreader.Result{Platform: "bilibili"}, &d)
		if err != nil {
			t.Fatal(err)
		}
		defer prepared.Release()
		if len(l.imgCalls) != 1 || l.imgCalls[0] != coverURL {
			t.Fatalf("应仅下载独立封面段，不白下视频备用缩略图：%v", l.imgCalls)
		}
	})
}

// TestDASHConcurrentDownloadAndCancelCleanup 验证 B 站 DASH 音视频轨并发下载、共享原子 ByteBudget、单轨失败立刻取消对端且 0 临时文件泄漏。
func TestDASHConcurrentDownloadAndCancelCleanup(t *testing.T) {
	if testing.Short() {
		t.Skip("heavy ffmpeg transcode runs in non-short nightly")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("没有 ffmpeg，跳过 DASH 并发测试")
	}
	tmp := t.TempDir()
	vidPath := filepath.Join(tmp, "v.mp4")
	audPath := filepath.Join(tmp, "a.mp4")
	for _, spec := range []struct {
		path string
		args []string
	}{
		{vidPath, []string{"-v", "error", "-nostdin", "-f", "lavfi", "-i", "color=c=green:s=64x64:r=10:d=0.2", "-c:v", "mpeg4", "-threads", "1", "-y", vidPath}},
		{audPath, []string{"-v", "error", "-nostdin", "-f", "lavfi", "-i", "sine=frequency=440:duration=0.2", "-c:a", "aac", "-threads", "1", "-y", audPath}},
	} {
		cmd := exec.Command("ffmpeg", spec.args...)
		mediaPriority(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("生成夹具失败：%v %s", err, out)
		}
	}
	vBytes, _ := os.ReadFile(vidPath)
	aBytes, _ := os.ReadFile(audPath)

	dashPlay := func(req *http.Request) *http.Response {
		if req.URL.Query().Get("fnval") == "1" {
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewBufferString(`{"code":0,"data":{}}`))}
		}
		body := `{"code":0,"data":{"dash":{"video":[{"id":32,"codecid":7,"bandwidth":500000,"baseUrl":"https://upos.bilivideo.com/v.mp4"}],"audio":[{"id":30216,"bandwidth":64000,"baseUrl":"https://upos.bilivideo.com/a.mp4"}]}}}`
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewBufferString(body))}
	}
	biliRes := &linkreader.Result{
		Platform:     "bilibili",
		Kind:         "video",
		ID:           "BV1xx411c7mD",
		SelectedPart: mediaField(linkreader.VideoPart{Number: 1, CID: "12345"}),
	}
	src := linkreader.Media{Type: "video", URL: linkreader.Field[string]{State: "unsupported", Reason: "playback_not_requested"}}

	t.Run("音视频轨并发越过屏障且累计字节准确", func(t *testing.T) {
		var arrived atomic.Int32
		barrier := make(chan struct{})
		f, err := linkreader.NewFetcher(linkreader.FetchOptions{
			Rate: linkreader.RateOptions{RequestsPerMinute: 1000},
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case "/x/player/playurl":
					return dashPlay(req), nil
				case "/v.mp4", "/a.mp4":
					if arrived.Add(1) == 2 {
						close(barrier)
					}
					select {
					case <-barrier:
					case <-req.Context().Done():
						return nil, req.Context().Err()
					}
					if req.URL.Path == "/v.mp4" {
						return &http.Response{StatusCode: 200, Header: http.Header{}, ContentLength: int64(len(vBytes)), Body: io.NopCloser(bytes.NewReader(vBytes))}, nil
					}
					return &http.Response{StatusCode: 200, Header: http.Header{}, ContentLength: int64(len(aBytes)), Body: io.NopCloser(bytes.NewReader(aBytes))}, nil
				default:
					return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil))}, nil
				}
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		m := NewMedia(f, t.TempDir())
		defer m.Close()
		loaded, err := m.Video(context.Background(), "bilibili", biliRes, src, VideoLimits{Enabled: true, Timeout: 10 * time.Second, Bytes: 5_000_000}, false)
		if err != nil {
			t.Fatalf("DASH 并发下载应成功：%v", err)
		}
		defer loaded.Resource.Release()
		if want := int64(len(vBytes) + len(aBytes)); loaded.Received != want {
			t.Fatalf("原子预算累计字节=%d，应为 %d", loaded.Received, want)
		}
	})

	t.Run("音轨失败立即取消画轨并清理全部临时文件", func(t *testing.T) {
		videoEntered := make(chan struct{})
		videoCanceled := make(chan struct{})
		f, err := linkreader.NewFetcher(linkreader.FetchOptions{
			Rate: linkreader.RateOptions{RequestsPerMinute: 1000},
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case "/x/player/playurl":
					return dashPlay(req), nil
				case "/v.mp4":
					close(videoEntered)
					<-req.Context().Done()
					close(videoCanceled)
					return nil, req.Context().Err()
				case "/a.mp4":
					<-videoEntered
					return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil))}, nil
				default:
					return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil))}, nil
				}
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		m := NewMedia(f, t.TempDir())
		defer m.Close()
		_, err = m.Video(context.Background(), "bilibili", biliRes, src, VideoLimits{Enabled: true, Timeout: 10 * time.Second, Bytes: 5_000_000}, false)
		if err == nil || errors.Is(err, context.Canceled) {
			t.Fatalf("应返回音轨的真实失败错误（非 context.Canceled）：%v", err)
		}
		select {
		case <-videoCanceled:
		case <-time.After(2 * time.Second):
			t.Fatal("音轨失败后未立即取消画轨")
		}
		if count, _ := mediaFiles(t, m.root); count != 0 {
			t.Fatalf("失败后残留临时文件：%d", count)
		}
	})
}

// TestXVideoToGIFTranscodeValid 验证放宽线程与 palettegen=stats_mode=diff 后 X 动图转码产出合法 GIF 且不残留临时文件。
func TestXVideoToGIFTranscodeValid(t *testing.T) {
	if testing.Short() {
		t.Skip("heavy ffmpeg transcode runs in non-short nightly")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("没有 ffmpeg，跳过动图转码测试")
	}
	fixture := filepath.Join(t.TempDir(), "moving.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "testsrc=duration=0.4:size=160x90:rate=15", "-c:v", "mpeg4", "-threads", "1", "-y", fixture)
	mediaPriority(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("生成测试短片失败：%v %s", err, out)
	}
	mp4Bytes, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	f, err := linkreader.NewFetcher(linkreader.FetchOptions{
		Rate: linkreader.RateOptions{RequestsPerMinute: 1000},
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{}, ContentLength: int64(len(mp4Bytes)), Body: io.NopCloser(bytes.NewReader(mp4Bytes))}, nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	m := NewMedia(f, t.TempDir())
	defer m.Close()
	loaded, err := m.Video(context.Background(), "x", nil, linkreader.Media{Type: "gif", URL: mediaField("https://video.twimg.com/loop.mp4")}, VideoLimits{Enabled: true, Timeout: 30 * time.Second, Bytes: 5_000_000}, true)
	if err != nil {
		t.Fatalf("MP4 转 GIF 失败：%v", err)
	}
	defer loaded.Resource.Release()
	if loaded.Kind != types.BodyGIF || loaded.Resource.MIME != "image/gif" {
		t.Fatalf("输出类型不对：%+v", loaded)
	}
	var anim *gif.GIF
	if err := loaded.Resource.Read(func(r io.Reader) error { var e error; anim, e = gif.DecodeAll(r); return e }); err != nil {
		t.Fatalf("输出不是合法 GIF：%v", err)
	}
	if len(anim.Image) < 2 {
		t.Fatalf("动图帧数异常：%d", len(anim.Image))
	}
	if count, _ := mediaFiles(t, m.root); count != 0 {
		t.Fatalf("转 GIF 后不应残留磁盘临时文件：%d", count)
	}
}
