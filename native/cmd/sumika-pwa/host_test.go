package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	backend "sumika-native/internal/app"
	"sumika-native/internal/ctlproto"
	"sumika-native/internal/webctl"
)

func TestWatchChildArgs(t *testing.T) {
	got := watchChildArgs([]string{"-root", "foo", "-watch", "--watch=true", "-account", "12345"})
	want := []string{"-root", "foo", "-account", "12345", "-quiet"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("watchChildArgs() = %v, want %v", got, want)
	}

	gotQuiet := watchChildArgs([]string{"-watch", "-quiet"})
	wantQuiet := []string{"-quiet"}
	if !reflect.DeepEqual(gotQuiet, wantQuiet) {
		t.Fatalf("watchChildArgs(with quiet) = %v, want %v", gotQuiet, wantQuiet)
	}
}

func TestPWAHostLifecycleAndHTTPControlPlane(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	cfgDir := filepath.Join(dataDir, "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	charDir := filepath.Join(dataDir, "characters", "example", "card")
	if err := os.MkdirAll(charDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(charDir, "character.yml"), []byte("name: TestChar\ncolor: \"#8a7cff\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(charDir, "character.md"), []byte("Test character prompt.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Minimal valid config with a synthetic bot account (starts fast in archive mode).
	yml := "dataDir: ./data\nqq:\n  accounts:\n    - id: \"12345\"\n      character: example\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "sumika.yml"), []byte(yml), 0o644); err != nil {
		t.Fatal(err)
	}

	h := newPWAHost(backend.Options{
		Root:    root,
		DataDir: dataDir,
		Logf:    t.Logf,
	}, "", nil, nil)
	h.disablePipe = true
	h.disableBeat = true
	h.disablePower = true
	h.openURLFn = func(string) error { return nil }
	defer func() { _ = h.Shutdown() }()

	h.openLog()
	h.initSettings()
	h.StartBackend()

	hs := h.current()
	if hs.Phase != phaseArchive {
		t.Fatalf("expected phase %q, got %q (reason: %s)", phaseArchive, hs.Phase, hs.Reason)
	}
	if hs.Reader == nil {
		t.Fatal("expected non-nil api.Reader after StartBackend")
	}

	if err := h.SetAutoReceive(true); err != nil {
		t.Fatalf("SetAutoReceive(true): %v", err)
	}
	if !h.AutoReceive() {
		t.Fatal("expected AutoReceive() == true")
	}

	srv := webctl.New(&webAdapter{h: h}, webctl.Options{Logf: t.Logf})
	handler := srv.Handler()

	// 1. /api/status
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://localhost:7720/api/status", nil)
	handler.ServeHTTP(rec, req)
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
		t.Fatalf("unexpected status payload: %+v", stResp)
	}

	// 2. /api/links
	recLinks := httptest.NewRecorder()
	reqLinks := httptest.NewRequest(http.MethodGet, "http://localhost:7720/api/links", nil)
	handler.ServeHTTP(recLinks, reqLinks)
	if recLinks.Code != http.StatusOK {
		t.Fatalf("/api/links HTTP %d: %s", recLinks.Code, recLinks.Body.String())
	}

	// 2. /api/history/conversations
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "http://localhost:7720/api/history/conversations", nil)
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("/api/history/conversations HTTP %d: %s", rec2.Code, rec2.Body.String())
	}

	// 3. /api/history/images/recent
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodGet, "http://localhost:7720/api/history/images/recent?limit=10", nil)
	handler.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("/api/history/images/recent HTTP %d: %s", rec3.Code, rec3.Body.String())
	}
}
