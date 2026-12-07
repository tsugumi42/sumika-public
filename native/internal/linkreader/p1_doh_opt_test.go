package linkreader

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestTransportPoolAndDoHHTTP2Settings 验证连接池参数、DoH HTTP/2 复用与 15 分钟 DoH 缓存 TTL。
func TestTransportPoolAndDoHHTTP2Settings(t *testing.T) {
	f, err := NewFetcher(FetchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for name, client := range map[string]*http.Client{"main": f.client, "bili": f.biliClient} {
		tr, ok := client.Transport.(*http.Transport)
		if !ok {
			t.Fatalf("%s transport 类型 %T", name, client.Transport)
		}
		if tr.MaxIdleConns != 64 || tr.MaxIdleConnsPerHost != 16 {
			t.Fatalf("%s 连接池参数：MaxIdleConns=%d MaxIdleConnsPerHost=%d，应为 64/16", name, tr.MaxIdleConns, tr.MaxIdleConnsPerHost)
		}
	}
	proxyURL, _ := url.Parse("http://127.0.0.1:7897")
	dohTR := newDoHTransport("1.1.1.1:443", proxyURL, 10*time.Second)
	if !dohTR.ForceAttemptHTTP2 {
		t.Fatal("DoH transport 未启用 ForceAttemptHTTP2")
	}
	if dohTR.MaxIdleConns != 64 || dohTR.MaxIdleConnsPerHost != 16 {
		t.Fatalf("DoH transport 连接池参数不对：%d/%d", dohTR.MaxIdleConns, dohTR.MaxIdleConnsPerHost)
	}
	if dohCacheTTL != 15*time.Minute {
		t.Fatalf("dohCacheTTL=%v，应为 15m", dohCacheTTL)
	}
}

// TestProxyLookupSingleflightMergesConcurrentQueries 验证同 host 并发解析走 singleflight 合并，避免缓存到期惊群；
// 同时验证单个等待者取消不会打断同组其他等待者。
func TestProxyLookupSingleflightMergesConcurrentQueries(t *testing.T) {
	firstArrived := make(chan struct{})
	var firstOnce sync.Once
	release := make(chan struct{})
	var calls atomic.Int32

	doh := newDohByHost(map[string]func(*http.Request) (*http.Response, error){
		cfHost: func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			firstOnce.Do(func() { close(firstArrived) })
			select {
			case <-release:
				return dohAnswer(r)
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		},
		googleHost: googleOK,
	})
	f := proxyFetcher(t, doh)

	const callers = 8
	var wg sync.WaitGroup
	errs := make([]error, callers)
	results := make([][]netip.Addr, callers)

	// 第 0 个等待者中途取消，其余 7 个应共享同一轮 DoH 查询成功返回
	ctx0, cancel0 := context.WithCancel(context.Background())
	defer cancel0()
	wg.Add(1)
	go func() {
		defer wg.Done()
		results[0], errs[0] = f.lookup(ctx0, "pbs.twimg.com")
	}()
	<-firstArrived

	joined := make([]*joinedContext, callers)
	for i := 1; i < callers; i++ {
		jc := &joinedContext{Context: context.Background(), joined: make(chan struct{})}
		joined[i] = jc
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = f.lookup(jc, "pbs.twimg.com")
		}()
	}
	for i := 1; i < callers; i++ {
		<-joined[i].joined
	}
	cancel0()
	close(release)
	wg.Wait()

	if errs[0] == nil {
		t.Fatal("已取消的等待者应返回错误")
	}
	for i := 1; i < callers; i++ {
		if errs[i] != nil || len(results[i]) != 2 {
			t.Fatalf("等待者 %d 失败：ips=%v err=%v", i, results[i], errs[i])
		}
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("8 路并发同主机应合并为 1 轮 A+AAAA（2 次 DoH），实际 %d 次", got)
	}
}

// TestProxyLookupADecoupledFromAAAAFailureOrSlowness 验证 A 拿到有效公网 IPv4 时不被 AAAA 失败或超时拖垮，
// 且不削弱任何私网/混合 DNS 安全红线。
func TestProxyLookupADecoupledFromAAAAFailureOrSlowness(t *testing.T) {
	t.Run("A有效公网IPv4而AAAA返回503不切备用DoH", func(t *testing.T) {
		doh := newDohByHost(map[string]func(*http.Request) (*http.Response, error){
			cfHost: func(r *http.Request) (*http.Response, error) {
				if r.URL.Query().Get("type") == "AAAA" {
					return dohJSON(503, ""), nil
				}
				return dohJSON(200, `{"Status":0,"Answer":[{"type":1,"data":"93.184.216.34"}]}`), nil
			},
			googleHost: googleOK,
		})
		f := proxyFetcher(t, doh)
		ips, err := f.lookup(context.Background(), "pbs.twimg.com")
		if err != nil {
			t.Fatalf("A 成功时 AAAA 503 不应导致失败：%v", err)
		}
		if len(ips) != 1 || ips[0].String() != "93.184.216.34" {
			t.Fatalf("ips=%v", ips)
		}
		if got := doh.count(googleHost); got != 0 {
			t.Fatalf("不应切换备用 DoH：google=%d", got)
		}
		// Cloudflare 也不该被降级：下一次查新主机仍先问 Cloudflare
		if _, err := f.lookup(context.Background(), "video.twimg.com"); err != nil {
			t.Fatal(err)
		}
		if got := doh.count(googleHost); got != 0 {
			t.Fatalf("Cloudflare 不应被降级：google=%d", got)
		}
	})

	t.Run("A有效公网IPv4而AAAA慢于宽限期时取消AAAA并直接返回IPv4", func(t *testing.T) {
		aaaaCanceled := make(chan struct{})
		doh := newDohByHost(map[string]func(*http.Request) (*http.Response, error){
			cfHost: func(r *http.Request) (*http.Response, error) {
				if r.URL.Query().Get("type") == "AAAA" {
					<-r.Context().Done()
					close(aaaaCanceled)
					return nil, r.Context().Err()
				}
				return dohJSON(200, `{"Status":0,"Answer":[{"type":1,"data":"93.184.216.34"}]}`), nil
			},
			googleHost: googleOK,
		})
		f := proxyFetcher(t, doh)
		f.dohAAAAGrace = 30 * time.Millisecond
		ips, err := f.lookup(context.Background(), "pbs.twimg.com")
		if err != nil {
			t.Fatalf("慢 AAAA 不应拖垮有效 IPv4：%v", err)
		}
		if len(ips) != 1 || ips[0].String() != "93.184.216.34" {
			t.Fatalf("ips=%v", ips)
		}
		select {
		case <-aaaaCanceled:
		case <-time.After(2 * time.Second):
			t.Fatal("超过宽限期后未取消慢 AAAA 请求")
		}
		if got := doh.count(googleHost); got != 0 {
			t.Fatalf("不应切换备用 DoH：google=%d", got)
		}
	})

	t.Run("安全红线不变：A含私网或快速AAAA含回环均拦截", func(t *testing.T) {
		doh := newDohByHost(map[string]func(*http.Request) (*http.Response, error){
			cfHost: func(r *http.Request) (*http.Response, error) {
				if r.URL.Query().Get("type") == "AAAA" {
					return dohJSON(200, `{"Status":0,"Answer":[{"type":28,"data":"::1"}]}`), nil
				}
				return dohJSON(200, `{"Status":0,"Answer":[{"type":1,"data":"93.184.216.34"}]}`), nil
			},
			googleHost: googleOK,
		})
		f := proxyFetcher(t, doh)
		ips, err := f.lookup(context.Background(), "mixed.example")
		if err != nil {
			t.Fatal(err)
		}
		if _, fe := (netPolicy{}).judge("mixed.example", "443", ips, "dns"); fe == nil || fe.Kind != "unsafe_target" {
			t.Fatalf("含回环 AAAA 必须被安全裁决拦截：ips=%v fe=%+v", ips, fe)
		}
	})
}

// TestDialFallsBackAcrossCandidateIPs 验证拨号路径支持候选公网 IP 依次回退，且绝不放过含私网 IP 的列表。
func TestDialFallsBackAcrossCandidateIPs(t *testing.T) {
	var mu sync.Mutex
	var dialed []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		dialed = append(dialed, r.Host)
		mu.Unlock()
		if r.Host == "1.1.1.1:443" {
			w.WriteHeader(502)
			return
		}
		w.WriteHeader(200)
	}))
	defer server.Close()
	proxy, _ := url.Parse(server.URL)

	lookup := func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{
			netip.MustParseAddr("1.1.1.1"),
			netip.MustParseAddr("1.1.1.1"), // 重复 IP 去重只拨一次
			netip.MustParseAddr("1.0.0.1"),
		}, nil
	}
	conn, err := safeDial(proxy, lookup, netPolicy{})(context.Background(), "tcp", "api.fxtwitter.com:443")
	if err != nil {
		t.Fatalf("第 1 个 IP 失败后应回退到第 2 个 IP：%v", err)
	}
	conn.Close()

	mu.Lock()
	got := append([]string(nil), dialed...)
	mu.Unlock()
	if strings.Join(got, ",") != "1.1.1.1:443,1.0.0.1:443" {
		t.Fatalf("候选 IP 回退序列不对：%v", got)
	}

	// 含私网 IP 的候选列表在拨号前整次拦截，绝不拨任何 IP
	badLookup := func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("10.0.0.1")}, nil
	}
	conn, err = safeDial(proxy, badLookup, netPolicy{})(context.Background(), "tcp", "api.fxtwitter.com:443")
	if conn != nil {
		conn.Close()
		t.Fatal("含私网 IP 不应拨通")
	}
	wantError(t, err, "unsafe_target")
}

// TestByteBudgetConcurrentAtomicSafety 验证多线程共享 ByteBudget 并发流式下载无数据竞争且严格守住上限。
func TestByteBudgetConcurrentAtomicSafety(t *testing.T) {
	payload := bytes.Repeat([]byte("a"), 30)
	f, err := NewFetcher(FetchOptions{
		Rate: RateOptions{RequestsPerMinute: 10000},
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode:    200,
				Header:        http.Header{},
				ContentLength: -1,
				Body:          io.NopCloser(bytes.NewReader(payload)),
			}, nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	budget := &ByteBudget{Limit: 100}
	const workers = 8
	var wg sync.WaitGroup
	var totalWritten atomic.Int64
	var limitHits atomic.Int32
	errs := make([]error, workers)
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var buf bytes.Buffer
			e := f.Stream(context.Background(), "bilibili", "https://upos.bilivideo.com/track.mp4", &buf, budget)
			totalWritten.Add(int64(buf.Len()))
			if errors.Is(e, ErrMediaLimit) {
				limitHits.Add(1)
			}
			errs[i] = e
		}()
	}
	wg.Wait()
	if totalWritten.Load() > budget.Limit {
		t.Fatalf("并发写入总字节 %d 超过上限 %d", totalWritten.Load(), budget.Limit)
	}
	if limitHits.Load() == 0 {
		t.Fatalf("8×30=240 字节超过 100 上限应触发 ErrMediaLimit：errs=%v", errs)
	}
	if budget.Received() <= budget.Limit {
		t.Fatalf("原子累计接收字节应超过上限以反映超限终止：%d", budget.Received())
	}
}
