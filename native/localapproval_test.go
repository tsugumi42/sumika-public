package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sumika-native/internal/api"
)

type failFirstApproval struct {
	api.Reader
	api.LocalChat
	api.LocalInputs
	calls int
}

func (w *failFirstApproval) DecideLocal(ctx context.Context, k api.ConversationKey, id string, choice api.ApprovalChoice) error {
	w.calls++
	if w.calls == 1 {
		return errors.New("编造的提交失败")
	}
	return w.LocalChat.DecideLocal(ctx, k, id, choice)
}

// 提交失败不等于工具执行成功；原审批仍可展开、重试并只执行一次。
func TestLocalApprovalFailureDetailsAndRetry(t *testing.T) {
	t.Parallel()
	h := settingApprovalUI(t, "编造重试后的审批原因", "编造的重试完成")
	cfgPath := filepath.Join(h.dataDir, "config", "sumika.yml")
	writer := &failFirstApproval{Reader: h.a.reader, LocalChat: h.a.reader.(api.LocalChat), LocalInputs: h.a.reader.(api.LocalInputs)}
	h.a.reader = writer
	h.send(t, "编造的审批请求")
	h.until(t, "出现审批", func() bool { return h.tt.HasText("允许一次") })
	h.click(t, "查看详情")
	h.until(t, "详情展开", func() bool {
		for _, state := range h.a.approvalState {
			if state.detail {
				return h.tt.HasText("编造重试后的审批原因")
			}
		}
		return false
	})
	h.click(t, "收起详情")
	h.tt.Frame()
	h.click(t, "允许一次")
	h.until(t, "失败可见", func() bool { return h.tt.HasText("编造的提交失败") })
	before, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(before), `"maxLinks": 7`) || strings.Contains(string(before), `maxLinks: 7`) {
		t.Fatalf("失败被当成批准：%s", before)
	}
	h.click(t, "允许一次")
	h.until(t, "重试完成", func() bool { return !h.a.localRun("console:char00").busy && h.tt.HasText("编造的重试完成") })
	after, err := os.ReadFile(cfgPath)
	wrote := strings.Contains(string(after), `"maxLinks": 7`) || strings.Contains(string(after), `maxLinks: 7`)
	if err != nil || !wrote || writer.calls != 2 {
		t.Fatalf("重试未执行或重复：%s %v calls=%d", after, err, writer.calls)
	}
	if h.tt.HasText("编造的提交失败") || h.tt.HasText("允许一次") {
		t.Fatal("已结束审批仍有错误/操作")
	}
}
