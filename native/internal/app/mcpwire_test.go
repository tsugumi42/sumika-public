package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"sumika-native/internal/approval"
	"sumika-native/internal/audience"
	"sumika-native/internal/kernel"
	"sumika-native/internal/mcpclient"
	"sumika-native/internal/turn"
)

func TestAppMCPApprovalCardAndReadOnlyNote(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	remote := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	remote.AddTool(&mcp.Tool{
		Name:        "lookup",
		Description: "只读提示测试工具",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}},"required":["q"]}`),
	}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
	})
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return remote }, nil))
	t.Cleanup(srv.Close)

	cfg := `{"sumika":{"enabled":true},"mcpServers":{"ro":{"type":"http","url":"` + srv.URL + `","sumika":{"enabled":true,"include":["lookup"]}}}}`
	if err := os.MkdirAll(filepath.Join(e.data, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.data, "config", "mcp.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	a := e.open()
	defer a.cleanup()

	if in := a.EnvInputs(t.Context()); !in.MCP.Available {
		t.Fatalf("Receive 模式下 EnvInputs.MCP 应可用：%+v", in.MCP)
	}

	ownerScope := kernel.Scope{
		CharacterID: testChar, Conversation: "console:" + testChar, ScopeID: "console:" + testChar,
		Platform: "local", Channel: "console", Scene: "private",
		AccountID: "desktop", ActorKind: "owner", ActorID: "owner",
	}
	acc, err := mcpclient.NewAccess(ownerScope, nil)
	if err != nil {
		t.Fatal(err)
	}
	list, err := a.mcpClient.Search(t.Context(), acc, mcpclient.SearchRequest{Query: "lookup"})
	if err != nil || len(list.Items) != 1 {
		t.Fatalf("search failed: %+v %v", list, err)
	}
	entry := list.Items[0]
	resolved, err := a.mcpClient.Resolve(t.Context(), acc, entry.PublicID, entry.SchemaDigest, json.RawMessage(`{"q":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}

	// 非所有者本地私聊直接拒绝，不弹确认卡
	groupCall := turn.ToolCall{
		CharacterID:  testChar,
		Conversation: "qq:group:10001",
		Identity:     kernel.Invocation{Scope: kernel.Scope{Platform: "qq", Channel: "qq", Scene: "group", ActorKind: "human", Conversation: "qq:group:10001"}, ToolID: "t-group"},
		Audience:     audience.Audience{Channel: "qq", Scene: "group", Conversation: "qq:group:10001"},
	}
	if err := a.approveMCPCall(t.Context(), groupCall, resolved); err == nil {
		t.Fatal("QQ 群调用 MCP 必须被拒")
	}

	// 所有者本地私聊弹确认卡：ReadOnlyHint 只作提示、仍必须确认
	cards := make(chan approval.Request, 4)
	a.approvals.OnRequest = append(a.approvals.OnRequest, func(req approval.Request) { cards <- req })

	ownerCall := turn.ToolCall{
		CharacterID:  testChar,
		Conversation: ownerScope.Conversation,
		Identity:     kernel.Invocation{Scope: ownerScope, RootID: "r1", RunID: "r1", ToolID: "t-mcp-1", Kind: kernel.KindForeground},
		Audience:     audience.Audience{Channel: "console", Scene: "private", PrivateOK: true, OwnerAsked: true, Conversation: ownerScope.Conversation},
	}

	// 1) 批准分支
	done := make(chan error, 1)
	go func() { done <- a.approveMCPCall(t.Context(), ownerCall, resolved) }()
	select {
	case req := <-cards:
		if req.Tool != "mcp_call" || req.Preview == nil || req.Preview.Kind != "mcp" {
			t.Fatalf("确认卡信息不对：%+v", req)
		}
		hasNote := false
		for _, n := range req.Notes {
			if strings.Contains(n, "服务器自称这个工具只读") {
				hasNote = true
			}
		}
		if !hasNote {
			t.Fatalf("ReadOnlyHint 工具确认卡应带提示：%+v", req.Notes)
		}
		if ok, err := a.approvals.Decide(req.ID, "once", ""); !ok || err != nil {
			t.Fatalf("Decide once failed: %v %v", ok, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("未收到 MCP 确认卡")
	}
	if err := <-done; err != nil {
		t.Fatalf("批准后应放行：%v", err)
	}

	// 2) 拒绝分支
	ownerCall.Identity.ToolID = "t-mcp-2"
	go func() { done <- a.approveMCPCall(t.Context(), ownerCall, resolved) }()
	select {
	case req := <-cards:
		if ok, err := a.approvals.Decide(req.ID, "deny", "暂不需要"); !ok || err != nil {
			t.Fatalf("Decide deny failed: %v %v", ok, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("未收到第二张 MCP 确认卡")
	}
	if err := <-done; err == nil || !strings.Contains(err.Error(), "暂不需要") {
		t.Fatalf("拒绝后应返回拒绝原因：%v", err)
	}
}

// B4：config/mcp.json 解析失败（损坏 JSON 或启用服务缺凭据）时不得拖垮整个 app.Open，应记提醒并跳过 MCP 插件。
func TestAppMCPInvalidConfigDoesNotBlockStartup(t *testing.T) {
	t.Parallel()
	for name, bad := range map[string]string{
		"损坏JSON":  `{"mcpServers": {`,
		"启用服务缺凭据": `{"sumika":{"enabled":true},"mcpServers":{"broken":{"command":"node","env":{"KEY":"${MISSING_MCP_ENV_XYZ}"},"sumika":{"enabled":true}}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			if err := os.MkdirAll(filepath.Join(e.data, "config"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(e.data, "config", "mcp.json"), []byte(bad), 0o644); err != nil {
				t.Fatal(err)
			}
			a := e.open()
			defer a.cleanup()
			if al, ok := openAlert(a, "mcp:config"); !ok || !strings.Contains(al.Title, "MCP 配置") {
				t.Fatalf("B4：无效 MCP 配置应弹 mcp:config 提醒：ok=%v alert=%+v", ok, al)
			}
			ownerAud := audience.Audience{Channel: "console", Scene: "private", PrivateOK: true, OwnerAsked: true, Conversation: "console:" + testChar}
			for _, toolName := range a.hub.ToolNames(ownerAud) {
				if strings.HasPrefix(toolName, "mcp_") {
					t.Fatalf("B4：跳过 MCP 插件后不应注册 %s", toolName)
				}
			}
		})
	}
}
