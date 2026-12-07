package linkreader

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestServiceFlightTimeout45sWakesTimeoutRetry 验证 Service 共享 flight 超时提至 45s，
// 使 X 首轮三路超时（约 20s）后仍有 ≥13s（5s 等待 + 8s 第二轮）预算真正唤醒 5 秒超时重试。
func TestServiceFlightTimeout45sWakesTimeoutRetry(t *testing.T) {
	t.Run("默认flight超时为45s且扣去20s首轮仍有充足重试预算", func(t *testing.T) {
		st, _ := cacheStores(t)
		var gotRem time.Duration
		f := cacheFetcher{fetch: func(ctx context.Context, l Link) (Result, error) {
			dl, ok := ctx.Deadline()
			if !ok {
				t.Error("flight 缺少截止时间")
			} else {
				gotRem = time.Until(dl)
			}
			return sampleResult(l, time.Now()), nil
		}}
		s := cacheService(t, st, f, nil)
		if s.flightTimeout != 45*time.Second {
			t.Fatalf("默认 flightTimeout=%v，应为 45s", s.flightTimeout)
		}
		if _, err := s.Get(context.Background(), cacheURL); err != nil {
			t.Fatal(err)
		}
		if gotRem < 40*time.Second || gotRem > 45*time.Second {
			t.Fatalf("传入 Fetch 的剩余时限=%v，应落在 (40s, 45s]", gotRem)
		}
		// 首轮 X 三路超时耗 20s 后，剩余预算必须仍 ≥ timeoutRetryDelay(5s)+retryMinRound(8s)=13s
		if remAfterRound1 := gotRem - 20*time.Second; remAfterRound1 < timeoutRetryDelay+retryMinRound {
			t.Fatalf("扣去 20s 首轮后剩余 %v < 13s，无法触发 5 秒重试", remAfterRound1)
		}
	})

	t.Run("经Service.Get触发全超时后第二轮重试成功", func(t *testing.T) {
		// 按 1/100 比例缩放到毫秒级验证：450ms flight、200ms 第一轮全超时、50ms 等待 + 80ms 最短第二轮 = 130ms
		// 若为旧的 30s（缩成 300ms），200ms 首轮后只剩 100ms < 130ms，永远不会重试。
		fxBody, vxBody := fixture(t, "x-video"), fixture(t, "vx-video")
		f, rig := timeoutRetryFetcher(t, FetchOptions{NoSyndication: true, Timeout: time.Second}, func(r *http.Request) (*http.Response, bool) {
			switch r.URL.Hostname() {
			case "api.fxtwitter.com":
				return response(200, fxBody), true
			case "api.vxtwitter.com":
				return response(200, vxBody), true
			}
			return nil, false
		})
		f.roundTime = 200 * time.Millisecond
		f.retry = retryTiming{delay: 50 * time.Millisecond, minRound: 80 * time.Millisecond, maxRound: 150 * time.Millisecond}
		st, _ := cacheStores(t)
		s := cacheService(t, st, f, nil)
		s.flightTimeout = 450 * time.Millisecond

		r, err := s.Get(context.Background(), "https://x.com/AP/status/1900000000000000013")
		if err != nil {
			t.Fatalf("45s flight 预算下全超时后应重试成功：%v", err)
		}
		if !r.RetriedAfterTimeout {
			t.Fatal("未标记 RetriedAfterTimeout")
		}
		if waits := rig.waitList(); len(waits) != 1 || waits[0] != 50*time.Millisecond {
			t.Fatalf("重试等待记录不对：%v", waits)
		}
	})
}

// TestPixivSingleFetchViaServiceGetAndGetPermitted 验证消除 Pixiv 双抓/三抓：
// Service.Get 与许可通过的 Service.GetPermitted 对主接口 /ajax/illust/<id>、/ajax/novel/<id> 均只发 1 次请求。
func TestPixivSingleFetchViaServiceGetAndGetPermitted(t *testing.T) {
	t.Run("Service.Get单页作品仅请求一次illust主接口", func(t *testing.T) {
		var illustCalls atomic.Int32
		f := testFetcher(t, func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == "/ajax/illust/100000000" {
				illustCalls.Add(1)
				return response(200, fixture(t, "more-pixiv-one")), nil
			}
			return response(404, `{}`), nil
		})
		st, _ := cacheStores(t)
		s := cacheService(t, st, f, nil)
		r, err := s.Get(context.Background(), "https://www.pixiv.net/artworks/100000000")
		if err != nil {
			t.Fatal(err)
		}
		if illustCalls.Load() != 1 {
			t.Fatalf("Service.Get 对 /ajax/illust 应只发 1 次请求，实际 %d 次", illustCalls.Load())
		}
		if r.Media.State != "available" || len(r.Media.Value) != 1 {
			t.Fatalf("作品媒体缺失：%+v", r.Media)
		}
	})

	t.Run("Service.Get多页作品仅请求一次illust和一次pages", func(t *testing.T) {
		var illustCalls, pagesCalls atomic.Int32
		body := strings.Replace(fixture(t, "more-pixiv-one"), `"pageCount": 1`, `"pageCount": 2`, 1)
		f := testFetcher(t, func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case "/ajax/illust/100000000":
				illustCalls.Add(1)
				return response(200, body), nil
			case "/ajax/illust/100000000/pages":
				pagesCalls.Add(1)
				return response(200, `{"error":false,"body":[{"urls":{"original":"https://i.pximg.net/p0.png","regular":"https://i.pximg.net/p0.jpg"}},{"urls":{"original":"https://i.pximg.net/p1.png","regular":"https://i.pximg.net/p1.jpg"}}]}`), nil
			}
			return response(404, `{}`), nil
		})
		st, _ := cacheStores(t)
		s := cacheService(t, st, f, nil)
		r, err := s.Get(context.Background(), "https://www.pixiv.net/artworks/100000000")
		if err != nil {
			t.Fatal(err)
		}
		if illustCalls.Load() != 1 || pagesCalls.Load() != 1 || len(r.Media.Value) != 2 {
			t.Fatalf("illust=%d pages=%d media=%d", illustCalls.Load(), pagesCalls.Load(), len(r.Media.Value))
		}
	})

	t.Run("GetPermitted许可通过后复用暂存响应不重复请求主接口", func(t *testing.T) {
		for _, tc := range []struct {
			name, raw, fix, mainPath string
		}{
			{"artwork", "https://www.pixiv.net/artworks/100000000", "more-pixiv-one", "/ajax/illust/100000000"},
			{"novel", "https://www.pixiv.net/novel/show.php?id=90010", "pixiv-novel", "/ajax/novel/90010"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var mainCalls atomic.Int32
				var envelope map[string]any
				if err := json.Unmarshal([]byte(fixture(t, tc.fix)), &envelope); err != nil {
					t.Fatal(err)
				}
				envelope["body"].(map[string]any)["xRestrict"] = 0
				rawBody, _ := json.Marshal(envelope)

				f := testFetcher(t, func(req *http.Request) (*http.Response, error) {
					if req.URL.Path == tc.mainPath {
						mainCalls.Add(1)
						return response(200, string(rawBody)), nil
					}
					return response(404, `{}`), nil
				})
				st, _ := cacheStores(t)
				s := cacheService(t, st, f, nil)
				sawMeta := false
				r, err := s.GetPermitted(context.Background(), tc.raw, func(meta *Result) bool {
					sawMeta = meta.Stage == "metadata" && meta.Media.State != "available" && meta.Text.State != "available"
					return true
				})
				if err != nil || !sawMeta {
					t.Fatalf("GetPermitted 失败：err=%v sawMeta=%v", err, sawMeta)
				}
				if mainCalls.Load() != 1 {
					t.Fatalf("%s 许可通过后主接口应仍只请求 1 次，实际 %d 次", tc.name, mainCalls.Load())
				}
				if r.Stage == "metadata" || (tc.name == "artwork" && r.Media.State != "available") || (tc.name == "novel" && r.Text.State != "available") {
					t.Fatalf("补全后缺少正文或媒体：%+v", r)
				}
				if _, found, err := st.TraceStore().LinkResult(context.Background(), tc.raw); err != nil || !found {
					t.Fatalf("完整结果未写入 SQLite 缓存：found=%v err=%v", found, err)
				}
			})
		}
	})
}

// TestXFillQuoteDepthDoesNotLoseRaceToVX 验证 fillQuoteDepth 移出 fx_v2/vx 竞速后，
// 主响应更快的 fx_v2 不会因串行补查引用深度而反输给缺少 AuthorProfile/Variants 的 vx。
func TestXFillQuoteDepthDoesNotLoseRaceToVX(t *testing.T) {
	fxMain := `{"code":200,"status":{"id":"90001","text":"主推文","media":{},"author":{"name":"画师甲","screen_name":"artist_a","description":"插画师","followers":1000},"quote":{"id":"90002","text":"被引推文","media":{}}}}`
	fxQuote := `{"code":200,"status":{"id":"90002","text":"被引推文","media":{},"quote":{"id":"90003","text":"更深引用","media":{}}}}`
	vxMain := `{"tweetID":"90001","text":"主推文","user_name":"画师甲","user_screen_name":"artist_a"}`

	fxMainReturned := make(chan struct{})
	vxCanceled := make(chan struct{})

	f, err := NewFetcher(FetchOptions{
		NoSyndication: true,
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Hostname() {
			case "api.fxtwitter.com":
				if strings.HasSuffix(req.URL.Path, "/90001") {
					defer close(fxMainReturned)
					return response(200, fxMain), nil
				}
				if strings.HasSuffix(req.URL.Path, "/90002") {
					// 关键断言：fillQuoteDepth 必须在 fx_v2 胜出并取消 vx 之后才发生，绝不能拖住竞速。
					select {
					case <-vxCanceled:
						return response(200, fxQuote), nil
					case <-req.Context().Done():
						return nil, req.Context().Err()
					}
				}
			case "api.vxtwitter.com":
				// 等 fx_v2 主请求已经回来之后才尝试回应：
				// 若 fillQuoteDepth 还在竞速内，fx_v2 卡在 /90002 等 vxCanceled，vx 会立刻抢胜并取消 fx_v2！
				<-fxMainReturned
				select {
				case <-req.Context().Done():
					close(vxCanceled)
					return nil, req.Context().Err()
				case <-time.After(80 * time.Millisecond):
					return response(200, vxMain), nil
				}
			}
			return response(404, `{}`), nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := f.Fetch(context.Background(), link(t, "https://x.com/artist_a/status/90001"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Source != RouteFX {
		t.Fatalf("fx_v2 主请求更快却输给了 %s（疑似 fillQuoteDepth 仍在竞速内）", r.Source)
	}
	if r.Author.Profile == nil || r.Author.Profile.Bio != "插画师" {
		t.Fatalf("应保留 fx_v2 完整的 AuthorProfile：%+v", r.Author)
	}
	if r.Quote.Value == nil || !r.Quote.Value.MoreQuotes.Value {
		t.Fatalf("fx_v2 胜出后仍应补全引用深度 MoreQuotes=true：%+v", r.Quote.Value)
	}
}

// TestXFillArticleTweetsConcurrentAndPreservesOrder 验证文章内多条嵌入推文以有界并发（最多 4）抓取、去重且严格保序。
func TestXFillArticleTweetsConcurrentAndPreservesOrder(t *testing.T) {
	// 5 个 TWEET 实体，含 4 个不重复 ID（8001~8004）和 1 个重复 ID（8002）
	article := `{"code":200,"status":{"id":"90001","text":"长文","media":{},"article":{"title":"并发长文","content":{"blocks":[` +
		`{"type":"atomic","text":"","entityRanges":[{"key":0}]},` +
		`{"type":"atomic","text":"","entityRanges":[{"key":1}]},` +
		`{"type":"atomic","text":"","entityRanges":[{"key":2}]},` +
		`{"type":"atomic","text":"","entityRanges":[{"key":3}]},` +
		`{"type":"atomic","text":"","entityRanges":[{"key":4}]}` +
		`],"entityMap":[` +
		`{"key":"0","value":{"type":"TWEET","data":{"tweetId":"8001"}}},` +
		`{"key":"1","value":{"type":"TWEET","data":{"tweetId":"8002"}}},` +
		`{"key":"2","value":{"type":"TWEET","data":{"tweetId":"8003"}}},` +
		`{"key":"3","value":{"type":"TWEET","data":{"tweetId":"8004"}}},` +
		`{"key":"4","value":{"type":"TWEET","data":{"tweetId":"8002"}}}` +
		`]}}}}`

	var active, peak, arrived atomic.Int32
	barrier := make(chan struct{})
	releaseFirst := make(chan struct{})
	var mu sync.Mutex
	counts := map[string]int{}

	f := testFetcher(t, fxOnly(func(req *http.Request) (*http.Response, error) {
		if strings.HasSuffix(req.URL.Path, "/90001") {
			return response(200, article), nil
		}
		id := req.URL.Path[strings.LastIndex(req.URL.Path, "/")+1:]
		mu.Lock()
		counts[id]++
		mu.Unlock()
		cur := active.Add(1)
		for old := peak.Load(); cur > old && !peak.CompareAndSwap(old, cur); old = peak.Load() {
		}
		defer active.Add(-1)
		if arrived.Add(1) == maxInlineTweetConcurrency {
			close(barrier)
		}
		select {
		case <-barrier:
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
		// 故意让 8001 等 8004 返回后再返回，验证乱序完成仍严格保序
		if id == "8001" {
			select {
			case <-releaseFirst:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
		}
		if id == "8004" {
			defer func() {
				select {
				case <-releaseFirst:
				default:
					close(releaseFirst)
				}
			}()
		}
		return response(200, fmt.Sprintf(`{"code":200,"status":{"id":%q,"text":"嵌入_%s","media":{}}}`, id, id)), nil
	}))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, err := f.Fetch(ctx, link(t, "https://x.com/paper/status/90001"))
	if err != nil {
		t.Fatal(err)
	}
	if peak.Load() != maxInlineTweetConcurrency {
		t.Fatalf("嵌入推文并发峰值应为 %d，实际 %d", maxInlineTweetConcurrency, peak.Load())
	}
	wantIDs := []string{"8001", "8002", "8003", "8004", "8002"}
	var gotBlocks []*Block
	for i := range r.Blocks {
		if r.Blocks[i].Type == "quote" {
			gotBlocks = append(gotBlocks, &r.Blocks[i])
		}
	}
	if len(gotBlocks) != len(wantIDs) {
		t.Fatalf("嵌入推文块数=%d，应为 %d", len(gotBlocks), len(wantIDs))
	}
	for i, wantID := range wantIDs {
		if gotBlocks[i].State != "available" || gotBlocks[i].Quote == nil || gotBlocks[i].Quote.ID != wantID || gotBlocks[i].Quote.Text.Value != "嵌入_"+wantID {
			t.Fatalf("第 %d 块错序或缺失：%+v", i, gotBlocks[i])
		}
	}
	if gotBlocks[1].Quote != gotBlocks[4].Quote {
		t.Fatal("重复嵌入推文应共享已补全结果指针")
	}
	mu.Lock()
	defer mu.Unlock()
	if counts["8002"] != 1 {
		t.Fatalf("重复嵌入推文 8002 应只抓 1 次，实际 %d 次", counts["8002"])
	}
}
