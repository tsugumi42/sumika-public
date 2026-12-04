package linkreader

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// dohByHost 是按 DoH 服务分开回应的假传输：每个服务主机一个处理函数，记下各自被问了几次。
type dohByHost struct {
	mu       sync.Mutex
	calls    map[string]int
	handlers map[string]func(*http.Request) (*http.Response, error)
}

func newDohByHost(h map[string]func(*http.Request) (*http.Response, error)) *dohByHost {
	return &dohByHost{calls: map[string]int{}, handlers: h}
}
func (d *dohByHost) RoundTrip(r *http.Request) (*http.Response, error) {
	d.mu.Lock()
	d.calls[r.URL.Host]++
	h := d.handlers[r.URL.Host]
	d.mu.Unlock()
	if h == nil {
		return nil, errors.New("没有登记的 DoH 主机 " + r.URL.Host)
	}
	return h(r)
}
func (d *dohByHost) count(host string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls[host]
}

func dohJSON(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

// dohAnswer 回一条 A 或 AAAA 记录（按请求的 type）。
func dohAnswer(r *http.Request) (*http.Response, error) {
	if r.URL.Query().Get("type") == "AAAA" {
		return dohJSON(200, `{"Status":0,"Answer":[{"type":28,"data":"2606:2800:220:1::1"}]}`), nil
	}
	return dohJSON(200, `{"Status":0,"Answer":[{"type":1,"data":"93.184.216.34"}]}`), nil
}

// googleOK 模拟 dns.google 的 JSON 接口：只认 /resolve 路径。
func googleOK(r *http.Request) (*http.Response, error) {
	if r.URL.Path != "/resolve" {
		return dohJSON(404, ""), nil
	}
	return dohAnswer(r)
}

const (
	cfHost     = "cloudflare-dns.com"
	googleHost = "dns.google"
)

// 第一个 DoH 服务网络失败（2026-12-04 cloudflare-dns.com 连续 EOF 四小时）时换备用服务再查，解析照样成功。
func TestProxyLookupFallsBackWhenFirstDoHFails(t *testing.T) {
	cases := map[string]func(*http.Request) (*http.Response, error){
		"EOF": func(*http.Request) (*http.Response, error) { return nil, io.EOF },
		"连接失败": func(*http.Request) (*http.Response, error) {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
		},
		"HTTP 503": func(*http.Request) (*http.Response, error) { return dohJSON(503, ""), nil },
		"SERVFAIL": func(*http.Request) (*http.Response, error) { return dohJSON(200, `{"Status":2}`), nil },
		"无效响应":     func(*http.Request) (*http.Response, error) { return dohJSON(200, `<html>`), nil },
	}
	for name, broken := range cases {
		t.Run(name, func(t *testing.T) {
			doh := newDohByHost(map[string]func(*http.Request) (*http.Response, error){cfHost: broken, googleHost: googleOK})
			f := proxyFetcher(t, doh)
			ips, err := f.lookup(context.Background(), "cdn.syndication.twimg.com")
			if err != nil {
				t.Fatalf("第一个服务坏了应换备用：%v", err)
			}
			if len(ips) != 2 {
				t.Fatalf("ips=%v", ips)
			}
			if doh.count(cfHost) == 0 || doh.count(googleHost) != 2 {
				t.Fatalf("cloudflare=%d google=%d", doh.count(cfHost), doh.count(googleHost))
			}
			// 备用服务查到的结果也缓存
			if _, err := f.lookup(context.Background(), "cdn.syndication.twimg.com"); err != nil {
				t.Fatal(err)
			}
			if doh.count(googleHost) != 2 {
				t.Fatalf("备用服务的结果没缓存：google=%d", doh.count(googleHost))
			}
		})
	}
}

// 服务明确回答域名不存在（NXDOMAIN）不是服务坏了，不去问备用服务。
func TestProxyLookupNXDOMAINDoesNotFallBack(t *testing.T) {
	doh := newDohByHost(map[string]func(*http.Request) (*http.Response, error){
		cfHost:     func(*http.Request) (*http.Response, error) { return dohJSON(200, `{"Status":3}`), nil },
		googleHost: googleOK,
	})
	f := proxyFetcher(t, doh)
	if _, err := f.lookup(context.Background(), "no-such.example"); err == nil {
		t.Fatal("NXDOMAIN 应报错")
	}
	if doh.count(googleHost) != 0 {
		t.Fatalf("NXDOMAIN 不该换服务，google 被问了 %d 次", doh.count(googleHost))
	}
}

// 没有记录（Status 0、Answer 为空）也是明确回答，不换服务。
func TestProxyLookupEmptyAnswerDoesNotFallBack(t *testing.T) {
	doh := newDohByHost(map[string]func(*http.Request) (*http.Response, error){
		cfHost:     func(*http.Request) (*http.Response, error) { return dohJSON(200, `{"Status":0}`), nil },
		googleHost: googleOK,
	})
	f := proxyFetcher(t, doh)
	ips, err := f.lookup(context.Background(), "empty.example")
	if err != nil || len(ips) != 0 {
		t.Fatalf("ips=%v err=%v", ips, err)
	}
	if doh.count(googleHost) != 0 {
		t.Fatalf("无记录不该换服务，google 被问了 %d 次", doh.count(googleHost))
	}
}

// 两个服务都坏时，报错的 Detail 里两个服务各自的失败原因都在。
func TestProxyLookupAllDoHFailReportsEach(t *testing.T) {
	doh := newDohByHost(map[string]func(*http.Request) (*http.Response, error){
		cfHost:     func(*http.Request) (*http.Response, error) { return nil, io.EOF },
		googleHost: func(*http.Request) (*http.Response, error) { return dohJSON(502, ""), nil },
	})
	f := proxyFetcher(t, doh)
	_, err := f.lookup(context.Background(), "i.pximg.net")
	var fe *FetchError
	if !errors.As(err, &fe) {
		t.Fatalf("应返回 FetchError：%v", err)
	}
	if fe.Kind != "network" || fe.Source != "dns" {
		t.Fatalf("kind=%s source=%s", fe.Kind, fe.Source)
	}
	for _, want := range []string{cfHost + ": EOF", googleHost + ": HTTP 502"} {
		if !strings.Contains(fe.Detail, want) {
			t.Fatalf("Detail 缺 %q：%s", want, fe.Detail)
		}
	}
	if strings.Contains(fe.Detail, "i.pximg.net") {
		t.Fatalf("Detail 不该带查询的网址：%s", fe.Detail)
	}
}

// 刚失败过的服务短时间内排到后面：下一次解析直接先问备用服务。
func TestProxyLookupDemotesRecentlyFailedServer(t *testing.T) {
	doh := newDohByHost(map[string]func(*http.Request) (*http.Response, error){
		cfHost:     func(*http.Request) (*http.Response, error) { return nil, io.EOF },
		googleHost: googleOK,
	})
	f := proxyFetcher(t, doh)
	if _, err := f.lookup(context.Background(), "a.example"); err != nil {
		t.Fatal(err)
	}
	before := doh.count(cfHost)
	if _, err := f.lookup(context.Background(), "b.example"); err != nil {
		t.Fatal(err)
	}
	if got := doh.count(cfHost); got != before {
		t.Fatalf("刚失败的服务不该先问：cloudflare %d → %d", before, got)
	}
}
