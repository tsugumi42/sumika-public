package app

import (
	"context"
	"fmt"
	"time"

	"sumika-native/internal/approval"
	"sumika-native/internal/jsjson"
	"sumika-native/internal/store"
	"sumika-native/internal/tools"
	"sumika-native/internal/turn"
)

const defaultApprovalWait = 10 * time.Minute

func (a *App) approvalWaitDuration() time.Duration {
	if a.approvalWait > 0 {
		return a.approvalWait
	}
	return defaultApprovalWait
}

// desktopGate 为桌面内置操作（open、写入剪贴板）提供最小确认卡队列；只读剪贴板、系统通知和已校验听众的插件工具直接放行。
type desktopGate struct {
	app *App
}

func (g desktopGate) Allow(ctx context.Context, call turn.ToolCall) string {
	a := g.app
	if a == nil || a.approvals == nil {
		return ""
	}
	var title, subject, why string
	switch call.Name {
	case "open":
		title = "打开文件或链接"
		subject = tools.CallTarget(call.Name, call.Args)
		why = "会调用本机默认程序打开目标，需要所有者确认"
	case "clipboard":
		if v, ok := call.Args.Obj["action"]; ok && v.Kind == jsjson.String && v.Str == "read" {
			return ""
		}
		title = "写入剪贴板"
		subject = tools.CallTarget(call.Name, call.Args)
		why = "会覆盖当前系统剪贴板内容，需要所有者确认"
	default:
		return ""
	}
	if call.Audience.Channel != "console" || call.Audience.Scene == "group" || !call.Audience.PrivateOK {
		return fmt.Sprintf("工具 %s 只能在所有者本地私聊中使用。", call.Name)
	}
	now := a.now()
	d := a.approvals.Ask(ctx, approval.Request{
		CharacterID:  call.CharacterID,
		Conversation: call.Conversation,
		ToolCallID:   call.Identity.ToolID,
		Identity:     call.Identity,
		Tool:         call.Name,
		Title:        title,
		Subject:      subject,
		Why:          why,
		Options:      []string{"once", "deny"},
		CreatedAt:    now.UnixMilli(),
		ExpiresAt:    now.Add(a.approvalWaitDuration()).UnixMilli(),
	})
	switch d.Kind {
	case "approved":
		return ""
	case "denied":
		if d.Reason != "" {
			return "所有者拒绝了这次操作：" + d.Reason
		}
		return "所有者拒绝了这次操作。"
	case "expired":
		return "确认卡片已超时，操作未执行。"
	default:
		return "确认已取消，操作未执行。"
	}
}

// wireApprovalSteps 把确认卡的等待与裁决状态写进 trace.db 的 steps 表，供过程卡片和崩溃恢复核对。
func wireApprovalSteps(a *approval.Approvals, st *store.Store) {
	a.Persist = func(req approval.Request, d *approval.Decision) error {
		if req.Identity.ToolID != "" {
			req.ToolCallID = req.Identity.ToolID
		}
		if req.Identity.RunID != "" {
			if err := st.RecordStepIdentity(req.ToolCallID, req.Identity, -1); err != nil {
				return err
			}
		}
		if d == nil {
			_, err := st.Trace.Exec(`INSERT INTO steps (id, character_id, kind, status, approval_json)
				VALUES (?1, ?2, 'tool', 'waiting', ?3)
				ON CONFLICT(id) DO UPDATE SET status = 'waiting', approval_json = ?3
				WHERE steps.ended_at IS NULL AND json_extract(steps.approval_json, '$.decision') IS NULL`,
				req.ToolCallID, req.CharacterID, `{"title":`+jsjson.Quote(req.Title)+`}`)
			return err
		}
		status := d.Kind
		if status == "approved" {
			status = "running"
		}
		_, err := st.Trace.Exec(`INSERT INTO steps (id, character_id, kind, status, approval_json)
			VALUES (?1, ?2, 'tool', ?3, ?4)
			ON CONFLICT(id) DO UPDATE SET approval_json = ?4,
			status = CASE WHEN ?3 = 'running' AND steps.ended_at IS NOT NULL THEN steps.status ELSE ?3 END`,
			req.ToolCallID, req.CharacterID, status, `{"title":`+jsjson.Quote(req.Title)+`,"decision":`+jsjson.Quote(d.Kind)+`}`)
		return err
	}
}
