package linkexpand

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sumika-native/internal/channel/types"
	"sumika-native/internal/linkreader"
)

func TestMediaCacheImageHitSingleflightAndFailureNotCached(t *testing.T) {
	pngA := mediaPNG(t, color.RGBA{R: 220, G: 40, B: 40, A: 255})
	pngB := mediaPNG(t, color.RGBA{R: 40, G: 220, B: 40, A: 255})

	var callsA, callsFlaky atomic.Int32
	startedA := make(chan struct{})
	releaseA := make(chan struct{})
	var startOnce sync.Once

	f, err := linkreader.NewFetcher(linkreader.FetchOptions{
		Rate: linkreader.RateOptions{RequestsPerMinute: 10000},
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case "/a.png":
				if callsA.Add(1) == 1 {
					startOnce.Do(func() { close(startedA) })
					select {
					case <-releaseA:
					case <-req.Context().Done():
						return nil, req.Context().Err()
					}
				}
				return &http.Response{
					StatusCode:    200,
					Header:        http.Header{"Content-Type": []string{"image/png"}},
					ContentLength: int64(len(pngA)),
					Body:          io.NopCloser(bytes.NewReader(pngA)),
				}, nil
			case "/flaky.png":
				n := callsFlaky.Add(1)
				if n == 1 {
					return &http.Response{StatusCode: 500, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil))}, nil
				}
				return &http.Response{
					StatusCode:    200,
					Header:        http.Header{"Content-Type": []string{"image/png"}},
					ContentLength: int64(len(pngB)),
					Body:          io.NopCloser(bytes.NewReader(pngB)),
				}, nil
			default:
				return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil))}, nil
			}
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}

	m := NewMediaWithOptions(f, t.TempDir(), MediaOptions{
		CacheTTL:      5 * time.Minute,
		CacheMaxBytes: 1 << 20,
		Now:           nowFn,
	})
	defer m.Close()

	// 1. 并发 8 路请求同一图片（含大小写/默认端口/fragment 规范化变体）：singleflight 合并只发 1 次 HTTP
	const conc = 8
	var wg sync.WaitGroup
	results := make([]Loaded, conc)
	errs := make([]error, conc)
	urls := []string{
		"https://pbs.twimg.com/a.png",
		"HTTPS://PBS.TWIMG.COM:443/a.png#frag",
	}
	for i := range conc {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			src := linkreader.Media{Type: "image", URL: mediaField(urls[idx%len(urls)])}
			results[idx], errs[idx] = m.Image(context.Background(), "x", src)
		}(i)
	}
	<-startedA
	time.Sleep(15 * time.Millisecond)
	close(releaseA)
	wg.Wait()

	if got := callsA.Load(); got != 1 {
		t.Fatalf("并发请求同一 URL 应 singleflight 只下载 1 次，实际 %d 次", got)
	}
	for i := range conc {
		if errs[i] != nil {
			t.Fatalf("并发第 %d 路失败：%v", i, errs[i])
		}
		if results[i].Resource == nil || !results[i].Resource.Available() {
			t.Fatalf("并发第 %d 路资源不可用", i)
		}
	}
	// 释放第一路不影响其余共享视图，也不影响后续缓存命中
	if err := results[0].Resource.Release(); err != nil {
		t.Fatal(err)
	}
	if !results[1].Resource.Available() {
		t.Fatal("释放视图 0 误伤视图 1")
	}
	for i := 1; i < conc; i++ {
		if err := results[i].Resource.Release(); err != nil {
			t.Fatal(err)
		}
	}

	// 2. 再次串行请求同一 URL 命中短期缓存：HTTP 请求数仍为 1
	hit, err := m.Image(context.Background(), "x", linkreader.Media{Type: "image", URL: mediaField("https://pbs.twimg.com/a.png")})
	if err != nil {
		t.Fatal(err)
	}
	if callsA.Load() != 1 || hit.Received != int64(len(pngA)) {
		t.Fatalf("缓存命中不应重下且应扣减 ByteBudget：calls=%d received=%d", callsA.Load(), hit.Received)
	}
	var gotBytes []byte
	if err := hit.Resource.Read(func(r io.Reader) error { var e error; gotBytes, e = io.ReadAll(r); return e }); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotBytes, pngA) {
		t.Fatal("缓存命中字节不符")
	}
	_ = hit.Resource.Release()

	// 3. TTL 过期后重新下载
	advance(6 * time.Minute)
	hit2, err := m.Image(context.Background(), "x", linkreader.Media{Type: "image", URL: mediaField("https://pbs.twimg.com/a.png")})
	if err != nil {
		t.Fatal(err)
	}
	_ = hit2.Resource.Release()
	if callsA.Load() != 2 {
		t.Fatalf("TTL 过期后应重新下载：calls=%d", callsA.Load())
	}

	// 4. 失败（500）绝不缓存：第二次请求应重试并成功
	flakySrc := linkreader.Media{Type: "image", URL: mediaField("https://pbs.twimg.com/flaky.png")}
	if _, err := m.Image(context.Background(), "x", flakySrc); err == nil {
		t.Fatal("首次 500 应失败")
	}
	okLoaded, err := m.Image(context.Background(), "x", flakySrc)
	if err != nil {
		t.Fatalf("失败不应被缓存，第二次应成功：%v", err)
	}
	_ = okLoaded.Resource.Release()
	if callsFlaky.Load() != 2 {
		t.Fatalf("失败不缓存应发起 2 次请求：calls=%d", callsFlaky.Load())
	}
}

func TestMediaCacheSingleflightCancelIsolation(t *testing.T) {
	pngBytes := mediaPNG(t, color.RGBA{B: 200, A: 255})
	entered := make(chan struct{})
	release := make(chan struct{})
	var httpCanceled atomic.Bool
	var reqCount atomic.Int32

	f, err := linkreader.NewFetcher(linkreader.FetchOptions{
		Rate: linkreader.RateOptions{RequestsPerMinute: 10000},
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			reqCount.Add(1)
			select {
			case <-entered:
			default:
				close(entered)
			}
			select {
			case <-release:
				return &http.Response{
					StatusCode:    200,
					Header:        http.Header{"Content-Type": []string{"image/png"}},
					ContentLength: int64(len(pngBytes)),
					Body:          io.NopCloser(bytes.NewReader(pngBytes)),
				}, nil
			case <-req.Context().Done():
				httpCanceled.Store(true)
				return nil, req.Context().Err()
			}
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("首调用方取消不影响同飞后继调用方", func(t *testing.T) {
		m := NewMedia(f, t.TempDir())
		defer m.Close()
		src := linkreader.Media{Type: "image", URL: mediaField("https://pbs.twimg.com/shared.png")}
		ctx1, cancel1 := context.WithCancel(context.Background())
		err1Ch := make(chan error, 1)
		go func() {
			_, e := m.Image(ctx1, "x", src)
			err1Ch <- e
		}()
		<-entered

		done2 := make(chan error, 1)
		go func() {
			l, e := m.Image(context.Background(), "x", src)
			if e == nil {
				_ = l.Resource.Release()
			}
			done2 <- e
		}()
		// 等 follower 加入 inflight 后取消 leader
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			m.cacheMu.Lock()
			c := m.inflight[imageCacheKey("x", src)]
			w := 0
			if c != nil {
				w = c.waiters
			}
			m.cacheMu.Unlock()
			if w == 2 {
				break
			}
			time.Sleep(time.Millisecond)
		}
		cancel1()
		if err := <-err1Ch; !errors.Is(err, context.Canceled) {
			t.Fatalf("被取消的 leader 应返回 context.Canceled：%v", err)
		}
		close(release)
		if err := <-done2; err != nil {
			t.Fatalf("leader 取消不应连坐 follower：%v", err)
		}
		if httpCanceled.Load() || reqCount.Load() != 1 {
			t.Fatalf("不应取消底层请求或重下：canceled=%v reqs=%d", httpCanceled.Load(), reqCount.Load())
		}
	})

	t.Run("全部等待者取消立即中止底层下载且不缓存", func(t *testing.T) {
		entered = make(chan struct{})
		release = make(chan struct{})
		httpCanceled.Store(false)
		m := NewMedia(f, t.TempDir())
		defer m.Close()
		src := linkreader.Media{Type: "image", URL: mediaField("https://pbs.twimg.com/all-cancel.png")}
		ctx, cancel := context.WithCancel(context.Background())
		errCh := make(chan error, 1)
		go func() {
			_, e := m.Image(ctx, "x", src)
			errCh <- e
		}()
		<-entered
		cancel()
		if err := <-errCh; !errors.Is(err, context.Canceled) {
			t.Fatalf("应返回 context.Canceled：%v", err)
		}
		m.flightWG.Wait()
		if !httpCanceled.Load() {
			t.Fatal("所有等待者取消后应立即取消底层下载")
		}
		m.cacheMu.Lock()
		n := len(m.entries)
		m.cacheMu.Unlock()
		if n != 0 {
			t.Fatalf("取消的结果绝不应进缓存：entries=%d", n)
		}
	})
}

func TestMediaCacheDiskVideoHardlinkLifecycleEvictionAndClose(t *testing.T) {
	if testing.Short() {
		t.Skip("heavy ffmpeg transcode runs in non-short nightly")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("没有 ffmpeg，跳过真实视频磁盘缓存测试")
	}
	fixture := filepath.Join(t.TempDir(), "sample.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "color=c=blue:s=128x72:r=10:d=0.2", "-c:v", "mpeg4", "-threads", "1", "-y", fixture)
	mediaPriority(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("生成视频夹具失败：%v %s", err, out)
	}
	videoBytes, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}

	var videoReqs atomic.Int32
	f, err := linkreader.NewFetcher(linkreader.FetchOptions{
		Rate: linkreader.RateOptions{RequestsPerMinute: 10000},
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			videoReqs.Add(1)
			return &http.Response{
				StatusCode:    200,
				Header:        http.Header{"Content-Type": []string{"video/mp4"}},
				ContentLength: int64(len(videoBytes)),
				Body:          io.NopCloser(bytes.NewReader(videoBytes)),
			}, nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 容量设为刚好放得下 1 条视频但放不下 2 条，测试 LRU 淘汰清盘
	capBytes := int64(len(videoBytes)) + 1024
	m := NewMediaWithOptions(f, t.TempDir(), MediaOptions{
		CacheTTL:      10 * time.Minute,
		CacheMaxBytes: capBytes,
	})
	limits := VideoLimits{Enabled: true, Timeout: 30 * time.Second, Bytes: 2_000_000}
	src1 := linkreader.Media{Type: "video", URL: mediaField("https://video.twimg.com/v1.mp4")}

	// 第 1 次下载进缓存，第 2 次命中缓存（独立 job 硬链接）
	hit1, err := m.Video(context.Background(), "x", nil, src1, limits, false)
	if err != nil {
		t.Fatal(err)
	}
	hit2, err := m.Video(context.Background(), "x", nil, src1, limits, false)
	if err != nil {
		t.Fatal(err)
	}
	if videoReqs.Load() != 1 {
		t.Fatalf("视频缓存命中应只下载 1 次，实际 %d 次", videoReqs.Load())
	}
	path1, err := hit1.Resource.FileName()
	if err != nil {
		t.Fatal(err)
	}
	path2, err := hit2.Resource.FileName()
	if err != nil {
		t.Fatal(err)
	}
	if path1 == path2 {
		t.Fatalf("两次请求必须拿到独立目录硬链接，不能共用同一路径：%q", path1)
	}

	// (a) 释放 hit1 只删 hit1 的 job 目录，不影响缓存与 hit2
	if err := hit1.Resource.Release(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path1); !os.IsNotExist(err) {
		t.Fatalf("hit1 释放后其文件应被删除：%v", err)
	}
	got2, err := os.ReadFile(path2)
	if err != nil || !bytes.Equal(got2, videoBytes) {
		t.Fatalf("hit1 释放不应影响 hit2 读取：%v", err)
	}

	// (b) 写入第 2 个视频触发 LRU 容量淘汰（淘汰 v1 的缓存目录），此时仍被打开的 hit2 不受影响！
	src2 := linkreader.Media{Type: "video", URL: mediaField("https://video.twimg.com/v2.mp4")}
	hit3, err := m.Video(context.Background(), "x", nil, src2, limits, false)
	if err != nil {
		t.Fatal(err)
	}
	if videoReqs.Load() != 2 {
		t.Fatalf("v2 应新下 1 次：reqs=%d", videoReqs.Load())
	}
	// hit2 仍可读出完整字节（与缓存生命周期彻底解耦）
	var readFromHit2 []byte
	if err := hit2.Resource.Read(func(r io.Reader) error { var e error; readFromHit2, e = io.ReadAll(r); return e }); err != nil || !bytes.Equal(readFromHit2, videoBytes) {
		t.Fatalf("缓存淘汰后已打开的 hit2 仍应完好可读：%v", err)
	}

	// (c) Close 时清理缓存目录，且仍不影响尚未释放的 hit2/hit3；等两者全部 Release 后 m.root 下 0 文件残留
	if err := m.Close(); err != nil {
		t.Fatalf("MediaManager.Close 失败：%v", err)
	}
	cacheDir := filepath.Join(m.root, m.instance, "cache")
	if _, err := os.Stat(cacheDir); !os.IsNotExist(err) {
		t.Fatalf("Close 后缓存目录未彻底清理：%v", err)
	}
	if err := hit2.Resource.Release(); err != nil {
		t.Fatal(err)
	}
	if err := hit3.Resource.Release(); err != nil {
		t.Fatal(err)
	}
	if count, _ := mediaFiles(t, m.root); count != 0 {
		t.Fatalf("全部释放并 Close 后 m.root 不应残留任何文件：%d", count)
	}
}

func TestMediaCacheMaterializeEnforcesMaxBytesAndBudget(t *testing.T) {
	pngBytes := mediaPNG(t, color.RGBA{R: 100, G: 100, B: 200, A: 255})
	entry := &cachedMedia{
		kind:     types.BodyImage,
		mime:     "image/png",
		width:    2,
		height:   2,
		size:     int64(len(pngBytes)),
		received: int64(len(pngBytes)),
		mem:      types.MemoryMedia("cached", "image/png", 2, 2, pngBytes),
	}
	m := NewMedia(nil, t.TempDir())
	defer m.Close()

	// maxBytes 过小直接拒绝
	if _, err := m.materialize(entry, entry.size-1, &linkreader.ByteBudget{Limit: entry.size * 2}, true); !errors.Is(err, linkreader.ErrMediaLimit) {
		t.Fatalf("超过 maxBytes 应报 ErrMediaLimit：%v", err)
	}
	// ByteBudget 剩余不足拒绝
	smallBudget := &linkreader.ByteBudget{Limit: entry.size}
	smallBudget.Add(1)
	if _, err := m.materialize(entry, entry.size*2, smallBudget, true); !errors.Is(err, linkreader.ErrMediaLimit) {
		t.Fatalf("ByteBudget 剩余不足应报 ErrMediaLimit：%v", err)
	}
	// ByteBudget 足够时正确扣减
	okBudget := &linkreader.ByteBudget{Limit: entry.size * 2}
	loaded, err := m.materialize(entry, entry.size*2, okBudget, true)
	if err != nil {
		t.Fatalf("预算足够应命中：%v", err)
	}
	defer loaded.Resource.Release()
	if okBudget.Received() != entry.size || loaded.Received != entry.size {
		t.Fatalf("命中缓存未正确扣减 ByteBudget：budget=%d loaded=%d want=%d", okBudget.Received(), loaded.Received, entry.size)
	}
}

func TestMediaCacheLRUEvictsLeastRecentlyUsed(t *testing.T) {
	pngs := make([][]byte, 3)
	for i := range 3 {
		pngs[i] = distinctPNG(t, 40+i)
	}
	var reqs [3]atomic.Int32
	f, err := linkreader.NewFetcher(linkreader.FetchOptions{
		Rate: linkreader.RateOptions{RequestsPerMinute: 10000},
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			var idx int
			if _, err := fmt.Sscanf(req.URL.Path, "/item-%d.png", &idx); err != nil || idx < 0 || idx >= 3 {
				return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil))}, nil
			}
			reqs[idx].Add(1)
			b := pngs[idx]
			return &http.Response{
				StatusCode:    200,
				Header:        http.Header{"Content-Type": []string{"image/png"}},
				ContentLength: int64(len(b)),
				Body:          io.NopCloser(bytes.NewReader(b)),
			}, nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 容量允许 2 张、放不下 3 张
	maxTwo := int64(len(pngs[0])+len(pngs[1])) + 16
	if maxTwo >= int64(len(pngs[0])+len(pngs[1])+len(pngs[2])) {
		maxTwo = int64(len(pngs[0])+len(pngs[1])+len(pngs[2])) - 1
	}
	m := NewMediaWithOptions(f, t.TempDir(), MediaOptions{CacheTTL: time.Hour, CacheMaxBytes: maxTwo})
	defer m.Close()

	get := func(i int) {
		t.Helper()
		l, e := m.Image(context.Background(), "x", linkreader.Media{Type: "image", URL: mediaField(fmt.Sprintf("https://pbs.twimg.com/item-%d.png", i))})
		if e != nil {
			t.Fatal(e)
		}
		_ = l.Resource.Release()
	}

	get(0) // LRU: [0]
	get(1) // LRU: [1, 0]
	get(0) // 刷新 0 -> LRU: [0, 1]，0 命中不重下
	if reqs[0].Load() != 1 {
		t.Fatalf("item-0 应命中缓存：reqs=%d", reqs[0].Load())
	}
	get(2) // 淘汰最久未用的 item-1 -> LRU: [2, 0]
	get(0) // item-0 仍在缓存
	if reqs[0].Load() != 1 {
		t.Fatalf("最近使用的 item-0 不应被淘汰：reqs=%d", reqs[0].Load())
	}
	get(1) // item-1 已被淘汰，应重新下载
	if reqs[1].Load() != 2 {
		t.Fatalf("最久未用的 item-1 应已被淘汰重下：reqs=%d", reqs[1].Load())
	}
}

// 单飞最后一位等待者取消时必须立即把已取消的 flight 从 inflight 摘除，
// 防止新调用方在旧 flight 尚未退出前搭上已取消的便车并无辜收到 context.Canceled。
func TestMediaCacheSingleflightCancelDoesNotPoisonNextCaller(t *testing.T) {
	pngBytes := mediaPNG(t, color.RGBA{R: 30, G: 180, B: 90, A: 255})
	var reqCount atomic.Int32
	req1Started := make(chan struct{})
	allowReq1Exit := make(chan struct{})

	f, err := linkreader.NewFetcher(linkreader.FetchOptions{
		Rate: linkreader.RateOptions{RequestsPerMinute: 10000},
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			n := reqCount.Add(1)
			if n == 1 {
				close(req1Started)
				// 模拟底层传输尚未及时响应取消、flight 协程仍在收尾的窗口
				<-allowReq1Exit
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
	src := linkreader.Media{Type: "image", URL: mediaField("https://pbs.twimg.com/stale-cancel.png")}

	ctx1, cancel1 := context.WithCancel(context.Background())
	err1Ch := make(chan error, 1)
	go func() {
		_, e := m.Image(ctx1, "x", src)
		err1Ch <- e
	}()

	<-req1Started
	cancel1()
	if e := <-err1Ch; !errors.Is(e, context.Canceled) {
		t.Fatalf("调用方 1 取消应返回 context.Canceled：%v", e)
	}

	// 旧 flight 仍在阻塞未退出时，调用方 2 应独立发起新 flight 并立即成功，不得继承调用方 1 的取消
	loaded2, err := m.Image(context.Background(), "x", src)
	if err != nil {
		close(allowReq1Exit)
		_ = m.Close()
		t.Fatalf("调用方 2 不应继承已取消旧 flight 的错误：%v", err)
	}
	if err := loaded2.Resource.Release(); err != nil {
		t.Fatalf("释放调用方 2 资源失败：%v", err)
	}
	if reqCount.Load() != 2 {
		t.Fatalf("调用方 2 应发起第 2 次请求：got=%d", reqCount.Load())
	}

	close(allowReq1Exit)
	if err := m.Close(); err != nil {
		t.Fatalf("Close 失败：%v", err)
	}
}
