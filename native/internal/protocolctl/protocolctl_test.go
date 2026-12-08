package protocolctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestReadRuntimeEndpoint(t *testing.T) {
	if ep := ReadRuntimeEndpoint(""); ep.BaseURL() != "http://127.0.0.1:5099" {
		t.Fatalf("empty dir gave %s", ep.BaseURL())
	}

	dir := t.TempDir()
	cfgDir := filepath.Join(dir, "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "runtime.json"), []byte(`{"webuiHost":"0.0.0.0","webuiPort":5123,"webuiTls":{"enabled":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ep := ReadRuntimeEndpoint(dir)
	if ep.BaseURL() != "https://127.0.0.1:5123" {
		t.Fatalf("got %s, want https://127.0.0.1:5123", ep.BaseURL())
	}
}

func TestClassifyProcessProtectsOwnerAndAllowsBot(t *testing.T) {
	bots := []string{"12345"}
	owner := "23456"

	ownerProc := ClassifyProcess(ProcessInfo{PID: 1001, RawUIN: owner}, bots, owner)
	if ownerProc.Role != RoleOwner || ownerProc.CanInject {
		t.Fatalf("owner process must be locked out: %+v", ownerProc)
	}

	// Even if owner UIN were misconfigured into bot list, owner protection must still win.
	conflictProc := ClassifyProcess(ProcessInfo{PID: 1002, RawUIN: owner}, []string{owner}, owner)
	if conflictProc.Role != RoleOwner || conflictProc.CanInject {
		t.Fatalf("owner protection must override bot list: %+v", conflictProc)
	}

	botProc := ClassifyProcess(ProcessInfo{PID: 2002, RawUIN: "12345"}, bots, owner)
	if botProc.Role != RoleBot || !botProc.CanInject {
		t.Fatalf("bot process should be injectable: %+v", botProc)
	}

	otherProc := ClassifyProcess(ProcessInfo{PID: 3003, RawUIN: "34567"}, bots, owner)
	if otherProc.Role != RoleOther || otherProc.CanInject {
		t.Fatalf("unconfigured account should not be injectable: %+v", otherProc)
	}

	unloggedProc := ClassifyProcess(ProcessInfo{PID: 4004}, bots, owner)
	if unloggedProc.Role != RoleUnlogged || unloggedProc.CanInject {
		t.Fatalf("unlogged process should not be injectable: %+v", unloggedProc)
	}
}

func TestManagerInjectBotBlocksOwnerAndOneClickTargetsOnlyBot(t *testing.T) {
	var mu sync.Mutex
	loadedPIDs := []int{}
	botLoaded := false
	var loginCalls atomic.Int32
	token := "tok-initial"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/ui/public":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.URL.Path == "/api/login":
			var body struct{ Password string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Password != "s3cr3t" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"success":false,"message":"密码错误"}`))
				return
			}
			n := loginCalls.Add(1)
			mu.Lock()
			token = fmt.Sprintf("tok-%d", n)
			cur := token
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "token": cur})
		case r.URL.Path == "/api/processes":
			mu.Lock()
			want := "Bearer " + token
			loaded := botLoaded
			mu.Unlock()
			if r.Header.Get("Authorization") != want {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"list": []map[string]any{
					{
						"pid": 1001, "name": "QQ.exe", "status": "available",
						"account": map[string]any{"uin": "23456", "nickname": "OwnerMain"},
					},
					{
						"pid": 2002, "name": "QQ.exe", "status": "available",
						"injected": loaded, "connected": loaded,
						"account": map[string]any{"uin": "12345", "nickname": "BotSub"},
					},
				},
			})
		case r.URL.Path == "/api/processes/1001/load":
			t.Errorf("owner PID 1001 must NEVER be loaded")
			w.WriteHeader(http.StatusInternalServerError)
		case r.URL.Path == "/api/processes/2002/load":
			mu.Lock()
			loadedPIDs = append(loadedPIDs, 2002)
			botLoaded = true
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"process": map[string]any{
					"pid": 2002, "name": "QQ.exe", "injected": true, "connected": true, "status": "connected",
					"account": map[string]any{"uin": "12345", "nickname": "BotSub"},
				},
			})
		case r.URL.Path == "/api/qq-list":
			mu.Lock()
			loaded := botLoaded
			mu.Unlock()
			list := []map[string]any{}
			if loaded {
				list = append(list, map[string]any{"uin": "12345", "nickname": "BotSub"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"list": list})
		case r.URL.Path == "/api/logs/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			fmt.Fprint(w, "data: {\"type\":\"ready\"}\n\n")
			fmt.Fprint(w, "data: {\"level\":\"warn\",\"scope\":\"Hook\",\"message\":\"bot connected\"}\n\n")
			if fl != nil {
				fl.Flush()
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	mgr := NewManager(Options{
		BaseURL: srv.URL,
		LoadConfig: func() SourceConfig {
			return SourceConfig{
				BotUINs:  []string{"12345"},
				OwnerUIN: "23456",
				Password: "s3cr3t",
			}
		},
	})

	ctx := context.Background()
	if _, err := mgr.InjectBot(ctx, 1001); !errors.Is(err, ErrOwnerProtected) {
		t.Fatalf("expected ErrOwnerProtected for owner PID 1001, got %v", err)
	}

	receiveStarted := false
	res := mgr.OneClick(ctx, OneClickOptions{
		WaitInject: 2 * time.Second,
		StartReceive: func(context.Context) error {
			receiveStarted = true
			return nil
		},
	})
	if !res.OK || res.InjectedPID != 2002 || !receiveStarted {
		t.Fatalf("unexpected OneClick result: %+v receiveStarted=%v", res, receiveStarted)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(loadedPIDs) != 1 || loadedPIDs[0] != 2002 {
		t.Fatalf("expected only bot PID 2002 loaded, got %v", loadedPIDs)
	}

	// Verify SSE log stream parsing.
	var gotLogs []LogEntry
	if err := mgr.StreamLogs(ctx, func(e LogEntry) { gotLogs = append(gotLogs, e) }); err != nil {
		t.Fatalf("StreamLogs failed: %v", err)
	}
	if len(gotLogs) != 1 || gotLogs[0].Level != "WARN" || gotLogs[0].Module != "proto:Hook" || gotLogs[0].Message != "bot connected" {
		t.Fatalf("unexpected streamed logs: %+v", gotLogs)
	}
}
