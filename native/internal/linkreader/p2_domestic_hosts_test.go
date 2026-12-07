package linkreader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"testing"
)

func TestDomesticAndBiliVideoCDNHostsAlignedWithMediaHost(t *testing.T) {
	wantBili := []string{
		"bilivideo.com",
		"upos-sz-mirrorcos.bilivideo.com",
		"UPOS-HZ-MIRRORAKAMAI.BILIVIDEO.COM.",
		"bilivideo.cn",
		"cn-sh-fx-01-02.bilivideo.cn",
		"hdslb.com",
		"i0.hdslb.com",
		"biliimg.com",
		"archive.biliimg.com",
	}
	for _, h := range wantBili {
		if !biliHost(h) {
			t.Errorf("biliHost(%q) = false, want true", h)
		}
		if !domesticHost(h) {
			t.Errorf("domesticHost(%q) = false, want true", h)
		}
	}

	wantDouyin := []string{
		"douyinvod.com",
		"v26-web.douyinvod.com",
		"V3-WEB.DOUYINVOD.COM.",
	}
	for _, h := range wantDouyin {
		if biliHost(h) {
			t.Errorf("biliHost(%q) = true, want false", h)
		}
		if !domesticHost(h) {
			t.Errorf("domesticHost(%q) = false, want true", h)
		}
	}

	reject := []string{
		"bilivideo.com.evil.example",
		"evilbilivideo.com",
		"bilivideo.cn.evil.example",
		"evilbilivideo.cn",
		"douyinvod.com.evil.example",
		"evildouyinvod.com",
		"hdslb.com.evil.example",
		"video.twimg.com",
		"googlevideo.com",
	}
	for _, h := range reject {
		if biliHost(h) {
			t.Errorf("biliHost(%q) = true, want false", h)
		}
		if domesticHost(h) {
			t.Errorf("domesticHost(%q) = true, want false", h)
		}
	}
}

func TestDomesticVideoCDNsUseDirectDNSNotProxyDoH(t *testing.T) {
	proxyHits := 0
	var proxyMu sync.Mutex
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyMu.Lock()
		proxyHits++
		proxyMu.Unlock()
		w.WriteHeader(502)
	}))
	defer proxy.Close()

	var directLooked []string
	var directMu sync.Mutex
	f, err := NewFetcher(FetchOptions{
		Proxy: proxy.URL,
		directLookup: func(_ context.Context, host string) ([]netip.Addr, error) {
			directMu.Lock()
			directLooked = append(directLooked, host)
			directMu.Unlock()
			return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, host := range []string{
		"upos-sz-mirrorcos.bilivideo.com",
		"cn-sh-fx-01.bilivideo.cn",
		"v26-web.douyinvod.com",
	} {
		ips, err := f.lookup(context.Background(), host)
		if err != nil || len(ips) != 1 || ips[0] != netip.MustParseAddr("1.1.1.1") {
			t.Fatalf("国内视频 CDN %s 应走直连解析：ips=%v err=%v", host, ips, err)
		}
	}
	proxyMu.Lock()
	gotProxy := proxyHits
	proxyMu.Unlock()
	if gotProxy != 0 {
		t.Fatalf("国内视频 CDN 解析不应命中代理 DoH：proxyHits=%d", gotProxy)
	}
	directMu.Lock()
	gotDirect := len(directLooked)
	directMu.Unlock()
	if gotDirect != 3 {
		t.Fatalf("应走直连解析 3 次，实际 %d 次", gotDirect)
	}
}
