package mcpplugin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"sumika-native/internal/audience"
	"sumika-native/internal/jsjson"
	"sumika-native/internal/kernel"
	"sumika-native/internal/mcpclient"
	"sumika-native/internal/paths"
	"sumika-native/internal/runstate"
	"sumika-native/internal/store"
	"sumika-native/internal/turn"
)

func testScope() kernel.Scope {
	return kernel.Scope{
		CharacterID: "char", Conversation: "console:char", ScopeID: "console:char",
		Platform: "local", Channel: "console", Scene: "private",
		AccountID: "desktop", ActorKind: "owner", ActorID: "owner",
	}
}

func testCall(name, rawJSON string) turn.ToolCall {
	v, err := jsjson.Parse(rawJSON)
	if err != nil {
		panic(err)
	}
	scope := testScope()
	return turn.ToolCall{
		Name:         name,
		CharacterID:  scope.CharacterID,
		Conversation: scope.Conversation,
		TurnID:       "turn-1",
		Identity:     kernel.Invocation{Scope: scope, RootID: "turn-1", RunID: "turn-1", ToolID: "tool-1", Kind: kernel.KindForeground},
		Audience:     audience.Audience{Channel: "console", Scene: "private", PrivateOK: true, OwnerAsked: true, Conversation: scope.Conversation},
		Args:         v,
	}
}

func newPluginFixture(t *testing.T, approve func(context.Context, turn.ToolCall, *mcpclient.ResolvedCall) error) (*Plugin, *atomic.Int32) {
	t.Helper()
	p, err := paths.Init(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	set, err := store.OpenGo(p, "local")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = set.Close() })

	var calls atomic.Int32
	remote := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	remote.AddTool(&mcp.Tool{
		Name:        "search",
		Description: "搜索测试文档",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"},"slow":{"type":"boolean"}},"required":["query"],"additionalProperties":false}`),
	}, func(ctx context.Context, r *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		calls.Add(1)
		var args struct {
			Query string
			Slow  bool
		}
		_ = json.Unmarshal(r.Params.Arguments, &args)
		if args.Slow {
			select {
			case <-time.After(120 * time.Millisecond):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "结果:" + args.Query}}}, nil
	})
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return remote }, nil))
	t.Cleanup(srv.Close)

	client := mcpclient.New(store.EcosystemStore{DB: set.TraceStore().Trace})
	t.Cleanup(func() { _ = client.Close() })
	if err := client.Connect(t.Context(), mcpclient.ServerConfig{
		ID:     "docs",
		Type:   "http",
		URL:    srv.URL,
		Sumika: mcpclient.ServerPolicy{Enabled: true, Include: []string{"search"}, CallTimeoutMs: 5000},
	}); err != nil {
		t.Fatal(err)
	}
	plug := &Plugin{
		Client:  client,
		Results: mcpclient.NewMemoryResultStore(),
		Host: Host{
			Visible: func(a audience.Audience) bool { return a.Channel == "console" && a.Scene == "private" && a.PrivateOK },
			Authorize: func(_ context.Context, c turn.ToolCall) (mcpclient.Access, kernel.Invocation, error) {
				acc, err := mcpclient.NewAccess(c.Identity.Scope, func(_ context.Context, cap string) error {
					if cap != "mcp:docs" {
						return mcpclient.ErrDenied
					}
					return nil
				})
				return acc, c.Identity, err
			},
		},
		Approve: approve,
	}
	return plug, &calls
}

func TestMCPPluginSearchApproveExecuteAndRead(t *testing.T) {
	t.Parallel()
	allow := false
	plug, calls := newPluginFixture(t, func(_ context.Context, _ turn.ToolCall, target *mcpclient.ResolvedCall) error {
		if !allow {
			return errors.New("所有者拒绝了这次操作。")
		}
		return nil
	})

	// 1. 未知参数被 schema 拒绝
	if _, err := plug.execute(t.Context(), testCall("mcp_search", `{"query":"搜索","extra":1}`), "mcp_search"); err == nil {
		t.Fatal("未知参数应被拒绝")
	}

	// 2. 搜索返回 tool 和 schemaDigest
	res, err := plug.execute(t.Context(), testCall("mcp_search", `{"query":"搜索"}`), "mcp_search")
	if err != nil {
		t.Fatal(err)
	}
	var searchOut mcpclient.SearchResult
	if err := json.Unmarshal([]byte(res.Text), &searchOut); err != nil || len(searchOut.Items) != 1 {
		t.Fatalf("unexpected search output: %s %v", res.Text, err)
	}
	item := searchOut.Items[0]
	callArgs, _ := json.Marshal(map[string]any{
		"tool":         item.PublicID,
		"schemaDigest": item.SchemaDigest,
		"arguments":    map[string]any{"query": "hello"},
	})

	// 3. 拒绝确认时不执行远端工具
	denied, err := plug.execute(t.Context(), testCall("mcp_call", string(callArgs)), "mcp_call")
	if err != nil {
		t.Fatal(err)
	}
	if !denied.IsError || !strings.Contains(denied.Text, "拒绝") || calls.Load() != 0 {
		t.Fatalf("拒绝确认应拦截执行：res=%+v calls=%d", denied, calls.Load())
	}

	// 4. 批准后执行并返回可续读 Ref
	allow = true
	okRes, err := plug.execute(t.Context(), testCall("mcp_call", string(callArgs)), "mcp_call")
	if err != nil || okRes.IsError || calls.Load() != 1 {
		t.Fatalf("批准后应成功执行：res=%+v err=%v calls=%d", okRes, err, calls.Load())
	}
	var callOut struct {
		Preview string
		Ref     kernel.ResultRef
	}
	if err := json.Unmarshal([]byte(okRes.Text), &callOut); err != nil {
		t.Fatal(err)
	}
	if callOut.Preview != "结果:hello" || callOut.Ref.ID == "" {
		t.Fatalf("unexpected call output: %+v", callOut)
	}

	// 5. mcp_result_read 按 Ref 续读全文
	readArgs, _ := json.Marshal(map[string]any{"result": callOut.Ref.ID, "offset": 0, "limit": 4096})
	pageRes, err := plug.execute(t.Context(), testCall("mcp_result_read", string(readArgs)), "mcp_result_read")
	if err != nil || !strings.Contains(pageRes.Text, "结果:hello") {
		t.Fatalf("unexpected result read: %+v %v", pageRes, err)
	}
}

func TestMCPPluginBackgroundDetachAndRead(t *testing.T) {
	t.Parallel()
	plug, _ := newPluginFixture(t, func(context.Context, turn.ToolCall, *mcpclient.ResolvedCall) error { return nil })
	plug.ParentContext = func(context.Context, kernel.Invocation) (context.Context, error) { return t.Context(), nil }
	plug.Lifetime = runstate.New(nil)
	plug.DetachAfter = 15 * time.Millisecond

	res, err := plug.execute(t.Context(), testCall("mcp_search", `{"query":"搜索"}`), "mcp_search")
	if err != nil {
		t.Fatal(err)
	}
	var searchOut mcpclient.SearchResult
	if err := json.Unmarshal([]byte(res.Text), &searchOut); err != nil || len(searchOut.Items) != 1 {
		t.Fatalf("unexpected search output: %s %v", res.Text, err)
	}
	item := searchOut.Items[0]
	callArgs, _ := json.Marshal(map[string]any{
		"tool":         item.PublicID,
		"schemaDigest": item.SchemaDigest,
		"arguments":    map[string]any{"query": "bg", "slow": true},
	})
	detached, err := plug.execute(t.Context(), testCall("mcp_call", string(callArgs)), "mcp_call")
	if err != nil || detached.IsError {
		t.Fatalf("detach failed: %+v %v", detached, err)
	}
	var bg struct {
		Call   string `json:"call"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(detached.Text), &bg); err != nil || bg.Status != "running" || bg.Call == "" {
		t.Fatalf("expected running background call, got: %s", detached.Text)
	}
	job := plug.Client.Job(testScope(), bg.Call)
	if job == nil {
		t.Fatal("missing background job")
	}
	select {
	case <-job.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("background job did not finish")
	}
	readArgs, _ := json.Marshal(map[string]any{"result": bg.Call})
	finalRes, err := plug.execute(t.Context(), testCall("mcp_result_read", string(readArgs)), "mcp_result_read")
	if err != nil || !strings.Contains(finalRes.Text, "结果:bg") {
		t.Fatalf("expected final result from job id, got: %+v %v", finalRes, err)
	}
}
