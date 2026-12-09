package webctl

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sumika-native/internal/api"
	"sumika-native/internal/applog"
	"sumika-native/internal/config"
	"sumika-native/internal/ctlproto"
	"sumika-native/internal/extbridge"
	"sumika-native/internal/kwreply"
	"sumika-native/internal/linkexpand"
	"sumika-native/internal/protocolctl"
)

type fakeBackend struct {
	logsRoot   *applog.Root
	proto      *protocolctl.Manager
	password   string
	recvActive bool
	autoRecv   bool
	linkView   api.LinkSettingsView
	cacheStats linkexpand.MediaCacheStats
	kwCfg      kwreply.Config
	kwInit     bool
	extCfg     extbridge.Config
	extInit    bool
	lastExtReq extbridge.ReplyRequest
	lastGate   string
	lastMode   string
	reader     api.Reader
}

func (f *fakeBackend) Status(context.Context) (ctlproto.Status, error) {
	phase := "archive"
	if f.recvActive {
		phase = "receiving"
	}
	return ctlproto.Status{
		Phase:       phase,
		Mode:        phase,
		Account:     "****45",
		AutoReceive: f.autoRecv,
		Alerts:      []ctlproto.Alert{},
	}, nil
}
func (f *fakeBackend) ReceiveStart(context.Context) (ctlproto.Receive, error) {
	f.recvActive = true
	return ctlproto.Receive{Phase: "receiving", Receiving: true, Settled: true}, nil
}
func (f *fakeBackend) ReceiveStop(context.Context) (ctlproto.Receive, error) {
	f.recvActive = false
	return ctlproto.Receive{Phase: "archive", Receiving: false, Settled: true}, nil
}
func (f *fakeBackend) SetAutoReceive(_ context.Context, on bool) error { f.autoRecv = on; return nil }
func (f *fakeBackend) SetAutostart(context.Context, bool) error        { return nil }
func (f *fakeBackend) Logs(context.Context, int, string, string) (ctlproto.Logs, error) {
	return ctlproto.Logs{
		Lines: []string{"2026-12-08 13:00:00 INFO linkplugin parsed video ok"},
	}, nil
}
func (f *fakeBackend) SubscribeLogs(buf int) (<-chan applog.Entry, func()) {
	return f.logsRoot.Subscribe(buf)
}
func (f *fakeBackend) GateList(context.Context) (ctlproto.GateList, error) {
	return ctlproto.GateList{
		Groups: []ctlproto.GateRow{{Conversation: "qq:group:10001", Name: "测试群", Mode: "dry", Source: "own"}},
	}, nil
}
func (f *fakeBackend) GateSet(_ context.Context, conv, mode string) (ctlproto.GateChange, error) {
	f.lastGate, f.lastMode = conv, mode
	return ctlproto.GateChange{Conversation: conv, Before: "dry", After: mode}, nil
}
func (f *fakeBackend) LinkSettings(context.Context) (api.LinkSettingsView, error) {
	return f.linkView, nil
}
func (f *fakeBackend) SetLinkSettings(_ context.Context, ch api.LinkSettingsChange, _ string) (api.LinkSettingsView, error) {
	if ch.Key == config.LinkEnabled {
		f.linkView.Configured.Expand.Enabled = ch.Bool
		f.linkView.Running.Expand.Enabled = ch.Bool
	}
	if ch.Key == config.LinkTweetCardTheme {
		f.linkView.Configured.Expand.TweetCard.Theme = ch.Text
	}
	return f.linkView, nil
}
func (f *fakeBackend) LinkMediaCacheStats(context.Context) (linkexpand.MediaCacheStats, error) {
	return f.cacheStats, nil
}
func (f *fakeBackend) ClearLinkMediaCache(context.Context) (int, error) {
	n := f.cacheStats.Entries
	f.cacheStats.Entries = 0
	f.cacheStats.Bytes = 0
	return n, nil
}
func (f *fakeBackend) KeywordReplyConfig(context.Context) (kwreply.Config, error) {
	if !f.kwInit {
		f.kwCfg = kwreply.DefaultConfig()
		f.kwInit = true
	}
	return f.kwCfg.Clone(), nil
}
func (f *fakeBackend) SaveKeywordReplyConfig(_ context.Context, cfg kwreply.Config) (kwreply.Config, error) {
	valid, err := kwreply.NormalizeAndValidate(cfg)
	if err != nil {
		return kwreply.Config{}, err
	}
	f.kwCfg = valid
	f.kwInit = true
	return valid.Clone(), nil
}
func (f *fakeBackend) ExtBridgeConfig(context.Context) (extbridge.Config, error) {
	if !f.extInit {
		f.extCfg = extbridge.DefaultConfig()
		f.extInit = true
	}
	return f.extCfg, nil
}
func (f *fakeBackend) SaveExtBridgeConfig(_ context.Context, cfg extbridge.Config) (extbridge.Config, error) {
	valid, err := extbridge.NormalizeAndValidate(cfg)
	if err != nil {
		return extbridge.Config{}, err
	}
	f.extCfg = valid
	f.extInit = true
	return valid, nil
}
func (f *fakeBackend) SendExtReply(_ context.Context, req extbridge.ReplyRequest) (extbridge.ReplyResult, error) {
	f.lastExtReq = req
	return extbridge.ReplyResult{
		Accepted:     true,
		Conversation: req.Conversation,
		SourceSeq:    req.SourceSeq,
		Quoted:       strings.TrimSpace(req.QuoteEventID) != "",
		DedupeKey:    req.DedupeKey,
	}, nil
}
func (f *fakeBackend) Reader() api.Reader             { return f.reader }
func (f *fakeBackend) Protocol() *protocolctl.Manager { return f.proto }
func (f *fakeBackend) SaveProtocolPassword(_ context.Context, pwd string) error {
	f.password = pwd
	return nil
}
func (f *fakeBackend) ClearProtocolPassword(context.Context) error { f.password = ""; return nil }
func (f *fakeBackend) ShowDesktopWindow(context.Context) error     { return nil }

func TestSecurityGuardsRejectBadHostAndCSRF(t *testing.T) {
	fb := &fakeBackend{logsRoot: applog.New(nil, time.Now)}
	srv := New(fb, Options{Port: 7720})
	h := srv.Handler()

	// DNS rebinding attempt via non-loopback Host header.
	req := httptest.NewRequest(http.MethodGet, "http://evil.example:7720/api/status", nil)
	req.Host = "evil.example:7720"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bad host, got %d", rec.Code)
	}

	// Mutating request missing X-Sumika-Client header.
	req2 := httptest.NewRequest(http.MethodPost, "http://localhost:7720/api/receive/start", nil)
	req2.Host = "localhost:7720"
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without client header, got %d", rec2.Code)
	}

	// Mutating request with cross-site Origin.
	req3 := httptest.NewRequest(http.MethodPost, "http://localhost:7720/api/receive/start", nil)
	req3.Host = "localhost:7720"
	req3.Header.Set("Origin", "https://evil.example")
	req3.Header.Set(clientHdr, "pwa")
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site origin, got %d", rec3.Code)
	}
}

func TestEndpointsAndGateSpeakBlocked(t *testing.T) {
	fb := &fakeBackend{
		logsRoot: applog.New(nil, time.Now),
		linkView: api.LinkSettingsView{Version: "v1"},
	}
	srv := New(fb, Options{Port: 7720})
	h := srv.Handler()

	// PWA static assets.
	for _, path := range []string{"/", "/manifest.webmanifest", "/sw.js"} {
		req := httptest.NewRequest(http.MethodGet, "http://localhost:7720"+path, nil)
		req.Host = "localhost:7720"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", path, rec.Code)
		}
	}

	// GateSet must reject speak mode.
	reqSpeak := httptest.NewRequest(http.MethodPost, "http://localhost:7720/api/gates/set", bytes.NewBufferString(`{"conversation":"qq:group:10001","mode":"speak"}`))
	reqSpeak.Host = "localhost:7720"
	reqSpeak.Header.Set(clientHdr, "pwa")
	recSpeak := httptest.NewRecorder()
	h.ServeHTTP(recSpeak, reqSpeak)
	if recSpeak.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when setting gate to speak, got %d", recSpeak.Code)
	}

	// GateSet accepts off.
	reqOff := httptest.NewRequest(http.MethodPost, "http://localhost:7720/api/gates/set", bytes.NewBufferString(`{"conversation":"qq:group:10001","mode":"off"}`))
	reqOff.Host = "localhost:7720"
	reqOff.Header.Set(clientHdr, "pwa")
	recOff := httptest.NewRecorder()
	h.ServeHTTP(recOff, reqOff)
	if recOff.Code != http.StatusOK || fb.lastMode != "off" {
		t.Fatalf("expected 200 and off mode, got code=%d mode=%q", recOff.Code, fb.lastMode)
	}

	// Link settings toggle.
	reqLink := httptest.NewRequest(http.MethodPost, "http://localhost:7720/api/links", bytes.NewBufferString(`{"key":"enabled","version":"v1","bool":true}`))
	reqLink.Host = "localhost:7720"
	reqLink.Header.Set(clientHdr, "pwa")
	recLink := httptest.NewRecorder()
	h.ServeHTTP(recLink, reqLink)
	if recLink.Code != http.StatusOK || !fb.linkView.Configured.Expand.Enabled {
		t.Fatalf("expected link toggle to succeed, code=%d body=%s", recLink.Code, recLink.Body.String())
	}

	// Logs endpoint returns parsed entries.
	reqLogs := httptest.NewRequest(http.MethodGet, "http://localhost:7720/api/logs?limit=50", nil)
	reqLogs.Host = "localhost:7720"
	recLogs := httptest.NewRecorder()
	h.ServeHTTP(recLogs, reqLogs)
	if recLogs.Code != http.StatusOK {
		t.Fatalf("GET /api/logs = %d", recLogs.Code)
	}
	var parsed struct {
		Entries []logItem `json:"entries"`
	}
	if err := json.Unmarshal(recLogs.Body.Bytes(), &parsed); err != nil || len(parsed.Entries) != 1 || parsed.Entries[0].Module != "linkplugin" {
		t.Fatalf("unexpected logs payload: %s", recLogs.Body.String())
	}

	// Extended link setting key + cache clear.
	fb.cacheStats = linkexpand.MediaCacheStats{Enabled: true, Entries: 2, Bytes: 4096, MaxBytes: 256 << 20, TTLSeconds: 600, Hits: 3}
	reqTheme := httptest.NewRequest(http.MethodPost, "http://localhost:7720/api/links", bytes.NewBufferString(`{"key":"tweetCardTheme","version":"v1","text":"dark"}`))
	reqTheme.Host = "localhost:7720"
	reqTheme.Header.Set(clientHdr, "pwa")
	recTheme := httptest.NewRecorder()
	h.ServeHTTP(recTheme, reqTheme)
	if recTheme.Code != http.StatusOK || fb.linkView.Configured.Expand.TweetCard.Theme != "dark" {
		t.Fatalf("expected tweetCardTheme update, code=%d body=%s", recTheme.Code, recTheme.Body.String())
	}

	reqClear := httptest.NewRequest(http.MethodPost, "http://localhost:7720/api/links/cache/clear", bytes.NewBufferString(`{}`))
	reqClear.Host = "localhost:7720"
	reqClear.Header.Set(clientHdr, "pwa")
	recClear := httptest.NewRecorder()
	h.ServeHTTP(recClear, reqClear)
	if recClear.Code != http.StatusOK || fb.cacheStats.Entries != 0 {
		t.Fatalf("expected cache clear 200, code=%d body=%s", recClear.Code, recClear.Body.String())
	}

	// Keyword reply GET, POST save, and POST test.
	reqKWGet := httptest.NewRequest(http.MethodGet, "http://localhost:7720/api/kwreply", nil)
	reqKWGet.Host = "localhost:7720"
	recKWGet := httptest.NewRecorder()
	h.ServeHTTP(recKWGet, reqKWGet)
	if recKWGet.Code != http.StatusOK || !strings.Contains(recKWGet.Body.String(), "吃什么") {
		t.Fatalf("unexpected GET /api/kwreply: %d %s", recKWGet.Code, recKWGet.Body.String())
	}

	reqKWTest := httptest.NewRequest(http.MethodPost, "http://localhost:7720/api/kwreply/test", bytes.NewBufferString(`{"text":"今晚吃什么呀"}`))
	reqKWTest.Host = "localhost:7720"
	reqKWTest.Header.Set(clientHdr, "pwa")
	recKWTest := httptest.NewRecorder()
	h.ServeHTTP(recKWTest, reqKWTest)
	if recKWTest.Code != http.StatusOK || !strings.Contains(recKWTest.Body.String(), "是啊 吃什么") {
		t.Fatalf("unexpected POST /api/kwreply/test: %d %s", recKWTest.Code, recKWTest.Body.String())
	}
}

func TestSSEStreamsLiveLogs(t *testing.T) {
	fb := &fakeBackend{logsRoot: applog.New(nil, time.Now)}
	srv := New(fb, Options{Port: 7720})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	done := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			line := sc.Text()
			if strings.Contains(line, "sse-hello-world") {
				done <- line
				return
			}
		}
	}()

	time.Sleep(50 * time.Millisecond)
	fb.logsRoot.Logf(applog.Linkplugin)("sse-hello-world")

	select {
	case got := <-done:
		if !strings.Contains(got, "linkplugin") {
			t.Fatalf("expected module linkplugin in SSE payload: %s", got)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for SSE live log event")
	}
}

func TestExtBridgeEndpointsAndHeaderScope(t *testing.T) {
	fb := &fakeBackend{logsRoot: applog.New(nil, time.Now)}
	srv := New(fb, Options{Port: 7720})
	h := srv.Handler()

	// X-Sumika-Client: ext must NOT unlock general control routes.
	bad := httptest.NewRequest(http.MethodPost, "http://localhost:7720/api/receive/start", nil)
	bad.Header.Set("X-Sumika-Client", "ext")
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, bad)
	if recBad.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for ext header on non-ext route, got %d", recBad.Code)
	}

	// GET /api/ext/config defaults closed.
	getReq := httptest.NewRequest(http.MethodGet, "http://localhost:7720/api/ext/config", nil)
	recGet := httptest.NewRecorder()
	h.ServeHTTP(recGet, getReq)
	if recGet.Code != http.StatusOK {
		t.Fatalf("GET /api/ext/config failed: %d %s", recGet.Code, recGet.Body.String())
	}
	var cfgResp struct {
		OK     bool             `json:"ok"`
		Config extbridge.Config `json:"config"`
	}
	if err := json.Unmarshal(recGet.Body.Bytes(), &cfgResp); err != nil || !cfgResp.OK || cfgResp.Config.Enabled {
		t.Fatalf("unexpected default ext config: %+v err=%v", cfgResp, err)
	}

	// POST /api/ext/reply accepts X-Sumika-Client: ext on loopback.
	body := bytes.NewBufferString(`{"conversation":"qq:group:10001","text":"来源：https://www.pixiv.net/artworks/12345","sourceSeq":42,"quoteEventId":"ev-42","dedupeKey":"sha-1"}`)
	postReq := httptest.NewRequest(http.MethodPost, "http://localhost:7720/api/ext/reply", body)
	postReq.Header.Set("X-Sumika-Client", "ext")
	recPost := httptest.NewRecorder()
	h.ServeHTTP(recPost, postReq)
	if recPost.Code != http.StatusOK {
		t.Fatalf("POST /api/ext/reply failed: %d %s", recPost.Code, recPost.Body.String())
	}
	if fb.lastExtReq.Conversation != "qq:group:10001" || fb.lastExtReq.SourceSeq != 42 {
		t.Fatalf("unexpected recorded ext reply: %+v", fb.lastExtReq)
	}
}
