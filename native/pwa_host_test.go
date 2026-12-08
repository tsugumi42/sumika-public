package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"sumika-native/internal/ctlproto"
	"sumika-native/internal/protocolctl"
	"sumika-native/internal/webctl"
)

func TestShellWebControlPlaneEndToEnd(t *testing.T) {
	t.Parallel()
	opt := hostFixture(t)
	sh := newShell(opt, false)
	noLoginSwitch(sh)
	sh.openConsoleFn = func() {}
	sh.host = newHost(opt, sh.applyHost)
	sh.openLog()
	sh.initSettings()
	sh.host.start()
	t.Cleanup(sh.shutdown)

	if hs := sh.currentState(); hs.Phase != phaseArchive || hs.Reader == nil {
		t.Fatalf("expected archive phase with non-nil reader, got %+v", hs)
	}
	if err := sh.setAutoReceive(true); err != nil {
		t.Fatalf("setAutoReceive(true): %v", err)
	}

	wb := &webBackend{
		s:   sh,
		ctl: &ctlBackend{s: sh},
		proto: protocolctl.NewManager(protocolctl.Options{
			LoadConfig: sh.protocolSourceConfig,
			Logf:       sh.logf,
		}),
	}
	handler := webctl.New(wb, webctl.Options{Logf: sh.logf}).Handler()

	// 1. /api/status
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost:7720/api/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/status HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var stResp struct {
		OK     bool            `json:"ok"`
		Sumika ctlproto.Status `json:"sumika"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &stResp); err != nil {
		t.Fatalf("decode /api/status: %v", err)
	}
	if !stResp.OK || stResp.Sumika.Phase != phaseArchive || !stResp.Sumika.AutoReceive {
		t.Fatalf("unexpected /api/status payload: %+v", stResp)
	}

	// 2. /api/links
	recLinks := httptest.NewRecorder()
	handler.ServeHTTP(recLinks, httptest.NewRequest(http.MethodGet, "http://localhost:7720/api/links", nil))
	if recLinks.Code != http.StatusOK {
		t.Fatalf("/api/links HTTP %d: %s", recLinks.Code, recLinks.Body.String())
	}

	// 3. /api/history/conversations
	recConv := httptest.NewRecorder()
	handler.ServeHTTP(recConv, httptest.NewRequest(http.MethodGet, "http://localhost:7720/api/history/conversations", nil))
	if recConv.Code != http.StatusOK {
		t.Fatalf("/api/history/conversations HTTP %d: %s", recConv.Code, recConv.Body.String())
	}

	// 4. /api/history/images/recent
	recImg := httptest.NewRecorder()
	handler.ServeHTTP(recImg, httptest.NewRequest(http.MethodGet, "http://localhost:7720/api/history/images/recent?limit=10", nil))
	if recImg.Code != http.StatusOK {
		t.Fatalf("/api/history/images/recent HTTP %d: %s", recImg.Code, recImg.Body.String())
	}
}
