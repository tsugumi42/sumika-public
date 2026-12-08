package linkexpand

import (
	"bytes"
	"context"
	"image/color"
	"io"
	"net/http"
	"testing"
	"time"

	"sumika-native/internal/linkreader"
)

func TestMediaCacheStatsAndClear(t *testing.T) {
	pngBytes := mediaPNG(t, color.RGBA{R: 120, G: 180, B: 220, A: 255})
	var reqs int
	f, err := linkreader.NewFetcher(linkreader.FetchOptions{
		Rate: linkreader.RateOptions{RequestsPerMinute: 10000},
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			reqs++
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
	now := time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC)
	mm := NewMediaWithOptions(f, t.TempDir(), MediaOptions{
		CacheTTL:      10 * time.Minute,
		CacheMaxBytes: 16 << 20,
		Now:           func() time.Time { return now },
	})
	defer mm.Close()

	src := linkreader.Media{URL: linkreader.Field[string]{State: "available", Value: "https://pbs.twimg.com/media/cache-stats-a.png"}}
	l1, err := mm.Image(context.Background(), "x", src)
	if err != nil {
		t.Fatal(err)
	}
	_ = l1.Resource.Release()

	l2, err := mm.Image(context.Background(), "x", src)
	if err != nil {
		t.Fatal(err)
	}
	_ = l2.Resource.Release()

	st := mm.Stats()
	if !st.Enabled || st.Entries != 1 || st.Hits != 1 || st.Misses != 1 || st.TTLSeconds != 600 || st.Bytes <= 0 {
		t.Fatalf("unexpected cache stats: %+v", st)
	}
	if reqs != 1 {
		t.Fatalf("expected 1 upstream download, got %d", reqs)
	}
	if cleared := mm.ClearCache(); cleared != 1 {
		t.Fatalf("ClearCache = %d, want 1", cleared)
	}
	if st2 := mm.Stats(); st2.Entries != 0 || st2.Bytes != 0 {
		t.Fatalf("expected empty cache after clear, got %+v", st2)
	}
}
