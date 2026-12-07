package linkreader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"sumika-native/internal/netsafe"
)

// dohCacheTTL 是代理解析结果的缓存时长：同一个主机在这段时间内不再查 DoH。
// 经代理的每次 DoH 往返要几秒，一次取数里同一个主机会解析好几次（取数连接、封面检查），不缓存会把取数时限吃掉。
// 每次拨号与媒体预检仍走 netPolicy.judge 校验公网/私网/fake-ip 红线，缓存不绕过任何安全检查。
const dohCacheTTL = 15 * time.Minute

// defaultDoHAAAAGrace 是 A 记录返回有效公网 IPv4 后，等待并发 AAAA 记录返回的最大宽限期；
// 超出宽限期或 AAAA 失败时不作废已拿到的有效公网 IPv4，也不切换备用 DoH。
const defaultDoHAAAAGrace = 150 * time.Millisecond

// dohDemoteFor 是一个 DoH 服务失败后排到后面的时长：这段时间里先问别的服务，免得每次解析都先等坏掉的那个超时。
const dohDemoteFor = time.Minute

type dohEntry struct {
	ips []netip.Addr
	exp time.Time
}

type dohFlight struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	ips     []netip.Addr
	err     error
}

// newDoHTransport 造公共 DoH 请求传输：启用 HTTP/2 多路复用，让并发 A/AAAA 与多主机查询共用单条隧道。
func newDoHTransport(addr string, proxy *url.URL, timeout time.Duration) *http.Transport {
	tr := newLinkTransport(func(ctx context.Context, network, _ string) (net.Conn, error) {
		return dialPinned(ctx, network, addr, proxy)
	}, timeout)
	tr.ForceAttemptHTTP2 = true
	return tr
}

func allPublicIPv4(ips []netip.Addr) bool {
	if len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if !ip.Is4() || !netsafe.PublicIP(ip) {
			return false
		}
	}
	return true
}

// dohServer 是一个公共 DoH 服务的 JSON 接口：经代理 CONNECT 到 addr（数字地址），TLS 按 host 校验。
type dohServer struct {
	host string // URL 和 TLS 校验用的主机名
	addr string // 经代理连接的数字地址
	path string // JSON 接口路径
}

// dohServers 按优先顺序排列；前一个网络失败（连接错误、EOF、超时、非 2xx、响应无效、SERVFAIL 之类）换下一个。
// 两家的 JSON 接口都是 GET ?name=&type=，响应同为 {"Status":…,"Answer":[{"type":…,"data":…}]}：
// Cloudflare https://developers.cloudflare.com/1.1.1.1/encryption/dns-over-https/make-api-requests/dns-json/ （要 Accept: application/dns-json）
// Google https://developers.google.com/speed/public-dns/docs/doh/json （默认就回 JSON，Accept 不影响）
// 2026-12-04 下午 cloudflare-dns.com 经代理连续四小时 EOF，X、pixiv、Telegram 取数全挂，所以加了备用。
var dohServers = []dohServer{
	{host: "cloudflare-dns.com", addr: "1.1.1.1:443", path: "/dns-query"},
	{host: "dns.google", addr: "8.8.8.8:443", path: "/resolve"},
}

// dohAnswerErr 是服务给出的明确回答（NXDOMAIN），换服务也不会变，不回退。
type dohAnswerErr struct{ err error }

// 代理环境可能使用假 IP；解析走 TLS 校验的公共 DoH，连接仍绑定数字 IP。
// A 和 AAAA 同时查（一轮往返而不是两轮），结果按主机缓存；DoH 是公共解析服务，不套目标站点的请求间隔。
// 一个服务失败就换 dohServers 里的下一个再查一轮；最近失败过的服务排到后面。
// dohTransport 非空时替代所有服务“经代理连数字地址”的传输（只供测试注入，按请求的 URL 主机区分服务）。
func (f *Fetcher) proxyLookup(proxy *url.URL, timeout time.Duration, dohTransport http.RoundTripper) lookupIP {
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	clients := make([]*http.Client, len(dohServers))
	for i, s := range dohServers {
		rt := dohTransport
		if rt == nil {
			rt = newDoHTransport(s.addr, proxy, timeout)
		}
		clients[i] = &http.Client{Transport: rt, Timeout: timeout, CheckRedirect: noRedirect}
	}
	var mu sync.Mutex
	cache := map[string]dohEntry{}
	flights := map[string]*dohFlight{}
	downUntil := make([]time.Time, len(dohServers))

	// query 问一个服务一种记录。服务坏了返回原始错误；明确回答 NXDOMAIN 返回 dohAnswerErr。
	query := func(ctx context.Context, i int, host, kind string) ([]netip.Addr, error) {
		s := dohServers[i]
		req, err := http.NewRequestWithContext(ctx, "GET", "https://"+s.host+s.path+"?name="+url.QueryEscape(host)+"&type="+kind, nil)
		if err != nil {
			return nil, dohAnswerErr{failure("network", "dns")}
		}
		req.Header.Set("Accept", "application/dns-json")
		req.Header.Set("User-Agent", f.userAgent)
		f.requests.Add(1)
		resp, err := clients[i].Do(req)
		if err != nil {
			return nil, err
		}
		b, readErr := io.ReadAll(io.LimitReader(resp.Body, 65537))
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		if readErr != nil {
			return nil, readErr
		}
		if len(b) > 65536 {
			return nil, errors.New("响应过大")
		}
		var answer struct {
			Status *int `json:"Status"`
			Answer []struct {
				Type int    `json:"type"`
				Data string `json:"data"`
			} `json:"Answer"`
		}
		if json.Unmarshal(b, &answer) != nil || answer.Status == nil {
			return nil, errors.New("响应不是 DNS JSON")
		}
		switch *answer.Status {
		case 0:
		case 3: // NXDOMAIN：域名不存在是明确回答
			fe := failure("network", "dns")
			fe.Detail = s.host + " 回答域名不存在（NXDOMAIN）"
			return nil, dohAnswerErr{fe}
		default: // SERVFAIL、REFUSED 等是服务这边没查成
			return nil, fmt.Errorf("DNS 状态 %d", *answer.Status)
		}
		var ips []netip.Addr
		for _, a := range answer.Answer {
			if a.Type == 1 || a.Type == 28 {
				ip, err := netip.ParseAddr(a.Data)
				if err != nil {
					return nil, errors.New("记录不是 IP 地址")
				}
				ips = append(ips, ip)
			}
		}
		return ips, nil
	}

	// resolve 在一个服务上并行查 A 和 AAAA，且两者解耦：
	// 当 A 已返回有效公网 IPv4 时，只给 AAAA 短宽限期；AAAA 失败或慢于宽限期时直接用 IPv4 返回，不作废整轮也不切备用 DoH。
	// 若 A 含私网/回环/fake-ip 或未返回有效公网 IPv4，则照旧等待两路完整结果交由 netPolicy.judge 裁决。
	resolve := func(ctx context.Context, i int, host string) ([]netip.Addr, error) {
		type queryResult struct {
			ips []netip.Addr
			err error
		}
		combine := func(aRes, aaaaRes queryResult) ([]netip.Addr, error) {
			if aRes.err == nil && allPublicIPv4(aRes.ips) {
				if aaaaRes.err == nil {
					return append(aRes.ips, aaaaRes.ips...), nil
				}
				return aRes.ips, nil
			}
			var answerErr error
			for _, err := range []error{aRes.err, aaaaRes.err} {
				var ae dohAnswerErr
				if errors.As(err, &ae) {
					answerErr = err
				} else if err != nil {
					return nil, err
				}
			}
			if answerErr != nil {
				return nil, answerErr
			}
			return append(aRes.ips, aaaaRes.ips...), nil
		}
		qCtx, qCancel := context.WithCancel(ctx)
		defer qCancel()
		aCh := make(chan queryResult, 1)
		aaaaCh := make(chan queryResult, 1)
		go func() {
			ips, err := query(qCtx, i, host, "A")
			aCh <- queryResult{ips: ips, err: err}
		}()
		go func() {
			ips, err := query(qCtx, i, host, "AAAA")
			aaaaCh <- queryResult{ips: ips, err: err}
		}()
		var aRes, aaaaRes queryResult
		select {
		case aRes = <-aCh:
			if aRes.err == nil && allPublicIPv4(aRes.ips) {
				grace := f.dohAAAAGrace
				if grace <= 0 {
					grace = defaultDoHAAAAGrace
				}
				timer := time.NewTimer(grace)
				defer timer.Stop()
				select {
				case aaaaRes = <-aaaaCh:
					return combine(aRes, aaaaRes)
				case <-timer.C:
					qCancel()
					return aRes.ips, nil
				case <-ctx.Done():
					qCancel()
					return nil, ctx.Err()
				}
			}
			aaaaRes = <-aaaaCh
			return combine(aRes, aaaaRes)
		case aaaaRes = <-aaaaCh:
			aRes = <-aCh
			return combine(aRes, aaaaRes)
		}
	}

	lookupUncached := func(ctx context.Context, host, key string) ([]netip.Addr, error) {
		now := time.Now()
		mu.Lock()
		order := make([]int, 0, len(dohServers))
		var demoted []int
		for i := range dohServers {
			if now.Before(downUntil[i]) {
				demoted = append(demoted, i)
			} else {
				order = append(order, i)
			}
		}
		mu.Unlock()
		order = append(order, demoted...)

		var tried []string
		var lastErr error
		allTimeout := true
		// sameFE：每个服务都栽在同一种 FetchError 上（拨号时代理拒绝 CONNECT 之类）就是那个种类，换哪个服务都一样；否则为 nil
		var sameFE *FetchError
		firstFE := true
		for _, i := range order {
			if len(tried) > 0 && ctx.Err() != nil {
				break
			}
			ips, err := resolve(ctx, i, host)
			if err == nil {
				mu.Lock()
				downUntil[i] = time.Time{}
				if len(ips) > 0 {
					cache[key] = dohEntry{ips: append([]netip.Addr(nil), ips...), exp: time.Now().Add(dohCacheTTL)}
				}
				mu.Unlock()
				return ips, nil
			}
			var ae dohAnswerErr
			if errors.As(err, &ae) {
				return nil, ae.err
			}
			mu.Lock()
			downUntil[i] = time.Now().Add(dohDemoteFor)
			mu.Unlock()
			tried = append(tried, dohServers[i].host+": "+netErrDetail(err))
			lastErr = err
			var fe *FetchError
			if !errors.As(err, &fe) || (!firstFE && (sameFE == nil || fe.Kind != sameFE.Kind)) {
				fe = nil
			}
			sameFE, firstFE = fe, false
			var ne net.Error
			if !errors.Is(err, context.DeadlineExceeded) && !(errors.As(err, &ne) && ne.Timeout()) {
				allTimeout = false
			}
		}
		detail := "DoH 全部失败：" + strings.Join(tried, "；")
		if sameFE != nil {
			out := *sameFE
			out.Detail = detail
			return nil, &out
		}
		kind := "network"
		switch {
		case errors.Is(lastErr, context.Canceled) || errors.Is(ctx.Err(), context.Canceled):
			kind = "canceled"
		case allTimeout:
			kind = "timeout"
		}
		fe := failure(kind, "dns")
		fe.Detail = detail
		return nil, fe
	}

	ctxErr := func(err error) error {
		if errors.Is(err, context.Canceled) {
			return failure("canceled", "dns")
		}
		return failure("timeout", "dns")
	}

	return func(ctx context.Context, host string) ([]netip.Addr, error) {
		if ip, err := netip.ParseAddr(host); err == nil {
			return []netip.Addr{ip}, nil
		}
		key := strings.ToLower(host)
		for {
			if err := ctx.Err(); err != nil {
				return nil, ctxErr(err)
			}
			now := time.Now()
			mu.Lock()
			if e, ok := cache[key]; ok && now.Before(e.exp) {
				mu.Unlock()
				return append([]netip.Addr(nil), e.ips...), nil
			}
			fl := flights[key]
			if fl != nil && fl.waiters == 0 {
				done := fl.done
				mu.Unlock()
				select {
				case <-ctx.Done():
					return nil, ctxErr(ctx.Err())
				case <-done:
					continue
				}
			}
			if fl == nil {
				flightTimeout := timeout * time.Duration(len(dohServers))
				if flightTimeout <= 0 {
					flightTimeout = 20 * time.Second
				}
				work, cancel := context.WithTimeout(context.Background(), flightTimeout)
				fl = &dohFlight{done: make(chan struct{}), cancel: cancel}
				flights[key] = fl
				go func() {
					defer cancel()
					ips, err := lookupUncached(work, host, key)
					mu.Lock()
					fl.ips, fl.err = ips, err
					if flights[key] == fl {
						delete(flights, key)
					}
					close(fl.done)
					mu.Unlock()
				}()
			}
			fl.waiters++
			mu.Unlock()
			defer func() {
				mu.Lock()
				fl.waiters--
				if fl.waiters == 0 {
					fl.cancel()
				}
				mu.Unlock()
			}()
			select {
			case <-ctx.Done():
				return nil, ctxErr(ctx.Err())
			case <-fl.done:
				if fl.err != nil {
					return nil, fl.err
				}
				return append([]netip.Addr(nil), fl.ips...), nil
			}
		}
	}
}

func (e dohAnswerErr) Error() string { return e.err.Error() }
func (e dohAnswerErr) Unwrap() error { return e.err }
