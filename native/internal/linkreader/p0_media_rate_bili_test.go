package linkreader

import (
	"context"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"
)

// X 推文视频 MP4VariantsDesc 按码率降序、去重并过滤非 MP4，且不破坏原 Variants 顺序。
func TestXMP4VariantsDescKeepsBitrateOrderAndPreservesOriginal(t *testing.T) {
	m := Media{
		Type: "video",
		Variants: available([]MediaVariant{
			{URL: available("https://video.twimg.com/p.m3u8"), Container: "m3u8", Bitrate: missing[int64]("omitted")},
			{URL: available("https://video.twimg.com/low.mp4"), Container: "mp4", Bitrate: available(int64(256000))},
			{URL: available("https://video.twimg.com/high.mp4"), Container: "video/mp4", Bitrate: available(int64(2176000))},
			{URL: available("https://video.twimg.com/mid.mp4"), Container: "mp4", Bitrate: available(int64(832000))},
			{URL: available("https://video.twimg.com/high.mp4"), Container: "mp4", Bitrate: available(int64(2176000))},
			{URL: available("https://video.twimg.com/nobitrate.mp4"), Container: "mp4", Bitrate: missing[int64]("omitted")},
		}),
	}
	got := m.MP4VariantsDesc()
	want := []string{
		"https://video.twimg.com/high.mp4",
		"https://video.twimg.com/mid.mp4",
		"https://video.twimg.com/low.mp4",
		"https://video.twimg.com/nobitrate.mp4",
	}
	if len(got) != len(want) {
		t.Fatalf("MP4VariantsDesc 数量不对：%d %+v", len(got), got)
	}
	for i, w := range want {
		if got[i].URL.Value != w {
			t.Fatalf("第 %d 项 = %s，要 %s", i, got[i].URL.Value, w)
		}
	}
	// 原 Variants 顺序不变
	if m.Variants.Value[0].Container != "m3u8" || m.Variants.Value[1].URL.Value != "https://video.twimg.com/low.mp4" {
		t.Fatalf("原 Variants 顺序被改坏：%+v", m.Variants.Value)
	}
}

// 全平台媒体流下载拆成 <platform>_media 独立预算桶（与 B 站 API 10 req/min 隔离），
// 保留 CDN 速率上限与 429 冷却，并用 waitAllow 排队等待而非满额秒失败。
func TestAllPlatformsMediaBucketIsolatedAndWaitAllow(t *testing.T) {
	t.Run("B站CDN独立媒体桶与API10次预算和429冷却完全隔离", func(t *testing.T) {
		now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
		f, err := NewFetcher(FetchOptions{
			Rate: RateOptions{
				RequestsPerMinute: 4,
				PerPlatform:       map[string]int{"bilibili": 2},
				Now:               func() time.Time { return now },
			},
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == "/429.jpg" {
					return response(429, ""), nil
				}
				return response(200, `{}`), nil
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		// 打满 B 站 API 2 次/分预算
		for range 2 {
			if _, _, _, err := f.request(context.Background(), "https://api.bilibili.com/x/web-interface/view?bvid=BV1xx411c7mD", "bili_view"); err != nil {
				t.Fatal(err)
			}
		}
		_, _, _, apiErr := f.request(context.Background(), "https://api.bilibili.com/x/web-interface/view?bvid=BV1xx411c7mD", "bili_view")
		wantError(t, apiErr, "rate_limited")

		// B 站媒体桶独立拥有 RequestsPerMinute=4 额度，不被 API 预算挡住
		for i := range 4 {
			if err := f.Stream(context.Background(), "bilibili", "https://i0.hdslb.com/bfs/archive/cover.jpg", io.Discard, &ByteBudget{Limit: 32}); err != nil {
				t.Fatalf("第 %d 次 B 站媒体下载不应被 API 预算挡住：%v", i+1, err)
			}
		}
		// 媒体桶自身满额（MaxBudgetWait=0）仍受限
		wantError(t, f.Stream(context.Background(), "bilibili", "https://i0.hdslb.com/bfs/archive/cover.jpg", io.Discard, &ByteBudget{Limit: 32}), "rate_limited")

		// 跨平台检查：pixiv / telegram 也各自拥有独立媒体桶
		if mediaBudgetKey("bilibili") != "bilibili_media" || mediaBudgetKey("pixiv") != "pixiv_media" || mediaBudgetKey("telegram") != "telegram_media" || mediaBudgetKey("x") != "x_media" {
			t.Fatalf("mediaBudgetKey 异常")
		}

		// B 站媒体 429 只冷却 bilibili_media，不冷却 bilibili API
		now = now.Add(2 * time.Minute)
		_ = f.Stream(context.Background(), "bilibili", "https://i0.hdslb.com/429.jpg", io.Discard, &ByteBudget{Limit: 32})
		wantError(t, f.Stream(context.Background(), "bilibili", "https://i0.hdslb.com/ok.jpg", io.Discard, &ByteBudget{Limit: 32}), "rate_limited")
		if _, _, _, err := f.request(context.Background(), "https://api.bilibili.com/x/web-interface/view?bvid=BV1xx411c7mD", "bili_view"); err != nil {
			t.Fatalf("B 站媒体 429 不应冷却 API：%v", err)
		}
	})

	t.Run("媒体流满额走waitAllow排队等待而非秒失败", func(t *testing.T) {
		var mu sync.Mutex
		now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
		var slept []time.Duration
		f, err := NewFetcher(FetchOptions{
			Rate: RateOptions{
				RequestsPerMinute: 2,
				MaxBudgetWait:     2 * time.Minute,
				Now: func() time.Time {
					mu.Lock()
					defer mu.Unlock()
					return now
				},
				Sleep: func(ctx context.Context, d time.Duration) error {
					if ctx.Err() != nil {
						return ctx.Err()
					}
					mu.Lock()
					slept = append(slept, d)
					now = now.Add(d)
					mu.Unlock()
					return nil
				},
			},
			Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return response(200, "img"), nil
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		for i := range 3 {
			if err := f.Stream(context.Background(), "bilibili", "https://i0.hdslb.com/bfs/archive/pic.jpg", io.Discard, &ByteBudget{Limit: 32}); err != nil {
				t.Fatalf("第 %d 次应排队放行而不是秒报 rate_limited：%v", i+1, err)
			}
		}
		if len(slept) != 1 || slept[0] != time.Minute {
			t.Fatalf("第 3 次应经 waitAllow 等待 1 分钟窗口腾位：slept=%v", slept)
		}
	})
}

// B 站 tags 与 comments 并发抓取：用双向屏障证明两者同时进入传输层，绝不串行叠加两次 RTT；
// 完整保留 Tags 与 Comments 结果字段。
func TestBiliTagsAndCommentsFetchConcurrently(t *testing.T) {
	tagsEntered := make(chan struct{})
	commentsEntered := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	f := testFetcher(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/x/web-interface/view":
			return response(200, fixture(t, "bili-single")), nil
		case "/x/tag/archive/tags":
			close(tagsEntered)
			select {
			case <-commentsEntered:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
			return response(200, `{"code":0,"data":[{"tag_name":"番剧"},{"tag_name":"原画"}]}`), nil
		case "/x/v2/reply":
			close(commentsEntered)
			select {
			case <-tagsEntered:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
			return response(200, `{"code":0,"data":{"page":{"count":1},"replies":[{"rpid":1,"like":42,"rcount":3,"member":{"uname":"热评用户"},"content":{"message":"并发抓取正常"}}]}}`), nil
		default:
			t.Fatalf("意外请求：%s", req.URL)
			return nil, nil
		}
	})

	r, err := f.Fetch(ctx, link(t, "https://www.bilibili.com/video/BV1xx411c7mD"))
	if err != nil {
		t.Fatalf("tags 与 comments 未并发执行导致屏障超时或失败：%v", err)
	}
	if r.Tags.State != "available" || len(r.Tags.Value) != 2 || r.Tags.Value[0] != "番剧" {
		t.Fatalf("Tags 字段不完整：%+v", r.Tags)
	}
	if r.Comments.State != "available" || len(r.Comments.Value) != 1 || r.Comments.Value[0].Text != "并发抓取正常" {
		t.Fatalf("Comments 字段不完整：%+v", r.Comments)
	}
}
