package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"sumika-native/internal/alert"
	"sumika-native/internal/applog"
	"sumika-native/internal/approval"
	"sumika-native/internal/audience"
	"sumika-native/internal/kernel"
	"sumika-native/internal/mcpclient"
	"sumika-native/internal/mcpplugin"
	"sumika-native/internal/turn"
)

func (a *App) openMCP(ctx context.Context) error {
	a.mcpClient = mcpclient.New(a.mcpStore())
	a.mcpClient.SetLogDir(filepath.Join(a.paths.LogsDir(), "mcp"))
	a.mcpClient.SetOnChange(a.refreshMCPAlert)
	a.mcpClient.SetLogf(a.logf)
	a.recoverMCPCalls(ctx, a.mcpStore())

	data, err := os.ReadFile(a.paths.MCPConfigFile())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			a.clearMCPConfigAlert()
			return nil
		}
		a.warnFor(applog.Misc)("读取 MCP 配置失败，已跳过 MCP（其余功能照常）：%v", err)
		a.alerts.Raise(alert.Alert{Key: "mcp:config", Class: "mcp", Title: "MCP 配置读取失败，已跳过 MCP", Body: "其余功能照常运行，修好 config/mcp.json 后重开接收即可：" + err.Error()})
		return nil
	}
	servers, err := mcpclient.ParseConfiguration(data, a.paths.MCPConfigFile(), a.resolveSecretRef)
	if err != nil {
		a.warnFor(applog.Misc)("解析 MCP 配置失败，已跳过 MCP（其余功能照常）：%v", err)
		a.alerts.Raise(alert.Alert{Key: "mcp:config", Class: "mcp", Title: "MCP 配置无效，已跳过 MCP", Body: "其余功能照常运行，修好 config/mcp.json 后重开接收即可：" + err.Error()})
		return nil
	}
	a.clearMCPConfigAlert()
	if !servers.Sumika.Enabled {
		return nil
	}
	a.mcpServers = map[string]mcpclient.ServerConfig{}
	for id, server := range servers.MCPServers {
		if !server.Sumika.Enabled {
			continue
		}
		a.mcpServers[id] = server
		if err := a.connectMCPServer(ctx, id, server); err != nil {
			// 一个 MCP 服务连不上不该拖垮整个后台：写日志、发提醒、跳过它（ADR-311：失败要查得到）
			a.logf("MCP 服务 %s 没连上，这次不用它：%v", id, err)
			if errors.Is(err, mcpclient.ErrQuarantined) {
				a.refreshMCPAlert(id) // 被隔离：提醒里写清怎么解除
			} else {
				a.alerts.Raise(alert.Alert{Key: "mcp:" + id, Class: "mcp", Title: "MCP 服务 " + id + " 没连上", Body: "这次启动跳过了它，其余照常：" + err.Error()})
			}
		}
	}
	a.mcpResults = mcpclient.NewMemoryResultStore()
	host := mcpplugin.Host{
		Visible: func(aud audience.Audience) bool {
			return aud.Channel == "console" && aud.Scene != "group" && aud.PrivateOK &&
				!strings.Contains(aud.Conversation, ":group:") && !audience.IsThread(aud.Conversation)
		},
		Authorize: func(ctx context.Context, call turn.ToolCall) (mcpclient.Access, kernel.Invocation, error) {
			if err := a.hub.CheckInvocation(ctx, call.Identity); err != nil {
				return mcpclient.Access{}, kernel.Invocation{}, err
			}
			s := call.Identity.Scope
			if audience.IsThread(s.Conversation) || !s.LocalWork() {
				return mcpclient.Access{}, kernel.Invocation{}, mcpclient.ErrDenied
			}
			access, err := mcpclient.NewAccess(s, func(checkCtx context.Context, cap string) error {
				if err := a.hub.CheckInvocation(checkCtx, call.Identity); err != nil {
					return mcpclient.ErrDenied
				}
				serverID, ok := strings.CutPrefix(cap, "mcp:")
				if !ok {
					return mcpclient.ErrDenied
				}
				if cfg, exists := a.mcpServers[serverID]; !exists || !cfg.Sumika.Enabled {
					return mcpclient.ErrDenied
				}
				return nil
			})
			if err != nil {
				return mcpclient.Access{}, kernel.Invocation{}, err
			}
			return access, call.Identity, nil
		},
	}
	plugin := &mcpplugin.Plugin{
		Client:        a.mcpClient,
		Host:          host,
		Results:       a.mcpResults,
		Approve:       a.approveMCPCall,
		ParentContext: a.hub.InvocationContext,
		Lifetime:      a.hub.Cfg.Lifetime,
	}
	return a.hub.Use(plugin)
}

// approveMCPCall 为单次冻结的 MCP 调用向主窗口弹出确认卡；只在所有者本地私聊生效，
// 服务器自称只读只作提示、不放宽确认，确认完成后再次核对目标未变更。
func (a *App) approveMCPCall(ctx context.Context, call turn.ToolCall, target *mcpclient.ResolvedCall) error {
	if !target.Valid() {
		return mcpclient.ErrDenied
	}
	if call.Audience.Channel != "console" || call.Audience.Scene == "group" || !call.Audience.PrivateOK ||
		strings.Contains(call.Conversation, ":group:") || audience.IsThread(call.Conversation) ||
		!call.Identity.Scope.LocalWork() {
		return errors.New("MCP 工具只能在所有者本地私聊中使用。")
	}
	if a.approvals == nil {
		return errors.New("没有本机确认能力，操作未执行。")
	}
	server, raw, public, digest := target.Target()
	now := a.now()
	req := approval.Request{
		Identity:     call.Identity,
		ID:           call.Identity.ToolID,
		CharacterID:  call.CharacterID,
		Conversation: call.Conversation,
		ToolCallID:   call.Identity.ToolID,
		Tool:         "mcp_call",
		Title:        "调用 MCP 工具",
		Subject:      strings.Join([]string{server, raw, public}, " / "),
		Preview:      &approval.Preview{Kind: "mcp", Text: "schema=" + digest + "\n" + string(target.Arguments())},
		Why:          "会调用外部 MCP 服务工具，需要所有者确认",
		Options:      []string{"once", "deny"},
		CreatedAt:    now.UnixMilli(),
		ExpiresAt:    now.Add(a.approvalWaitDuration()).UnixMilli(),
	}
	if target.ReadOnlyClaim() {
		req.Notes = append(req.Notes, "服务器自称这个工具只读（没有核实）")
	}
	d := a.approvals.Ask(ctx, req)
	switch d.Kind {
	case "approved":
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !target.Valid() {
			return mcpclient.ErrDenied
		}
		return nil
	case "denied":
		if d.Reason != "" {
			return errors.New("所有者拒绝了这次操作：" + d.Reason)
		}
		return errors.New("所有者拒绝了这次操作。")
	case "expired":
		return errors.New("确认卡片已超时，操作未执行。")
	default:
		return errors.New("确认已取消，操作未执行。")
	}
}

func (a *App) clearMCPConfigAlert() {
	if a.alerts == nil {
		return
	}
	for _, x := range a.alerts.Open() {
		if x.Key == "mcp:config" {
			a.alerts.Clear("mcp:config", alert.Note{Title: "MCP 配置已恢复", Body: "config/mcp.json 已可正常读取"})
			return
		}
	}
}

func (a *App) closeMCP(_ context.Context) error {
	if a.hub != nil {
		a.hub.StopPlugin("mcp")
	}
	if a.mcpClient == nil {
		return nil
	}
	return a.mcpClient.Close()
}
