package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"sumika-native/internal/api"
)

type localRun struct {
	busy      bool
	draft     api.LocalDraft
	err       string
	errDetail string // 失败的技术细节（供应商原文），折叠起来才看
	errOpen   bool
	input     string
	cancel    context.CancelFunc
	stopping  bool
	stopped   bool
	ended     bool
	// 输入区（workbench_composer.go）：提交有没有回音、这一轮的编号和停止用的序号
	submitting bool
	runID      string
	through    uint64
	// 插话和排队（workbench_held.go）：已受理、还没轮到的话；放行 / 放弃 held 的话时防连点
	queued   []queuedInput
	heldBusy map[string]bool
	// 消息列里的临时行（live_rows.go）
	pending []*msg
	replies []*msg
	procs   []*msg // 思考和工具（过程气泡），真回复到了就挂到它前面
	handed  int    // 这一轮已经被真消息接替的步数
	replied []int  // 这一轮说过话的步
	typing  *msg
	sentAt  int64
	// 本地群聊：一轮里好几位成员轮流说，actor 是现在说话的这位，turn 分清换了人（live_group.go）
	actor  string
	turn   string
	sealed int
}

type approvalUI struct {
	busy   bool
	detail bool
	err    string
	shown  time.Time // 审批卡第一次出现的时刻
}

func (a *app) localRun(key string) *localRun {
	if a.localRuns == nil {
		a.localRuns = map[string]*localRun{}
	}
	if a.localRuns[key] == nil {
		a.localRuns[key] = &localRun{}
	}
	return a.localRuns[key]
}

func (a *app) sendLocal(writer api.Reader, k api.ConversationKey, text string) {
	a.sendLocalShown(writer, k, text, text)
}

// sendLocalShown 发出 text，消息列里先显示 shown：折叠粘贴的全文只发给后台，不铺进待发气泡。
func (a *app) sendLocalShown(writer api.Reader, k api.ConversationKey, text, shown string) {
	state := a.localRun(k.Conversation)
	if state.busy || strings.TrimSpace(text) == "" {
		return
	}
	state.busy, state.err, state.draft, state.stopped = true, "", api.LocalDraft{}, false
	state.turn, state.actor, state.sealed = "", "", 0
	state.input = ""
	a.addPending(k.Conversation, shown)
	gen, ctx := a.srcGen, a.viewCtx
	if ctx == nil {
		ctx = a.base()
	}
	// UI 当场持有这次请求的取消权：worker 尚未登记时按停止也能取消。
	runCtx, cancel := context.WithCancel(ctx)
	state.cancel = cancel
	state.ended = false
	go func() {
		defer cancel()
		var err error
		if k.Scene == "group" {
			req := api.LocalGroupSend{Key: k, Text: text}
			alive := func() bool { return a.srcGen == gen && ctx.Err() == nil && !state.stopped }
			req.Draft = func(v api.LocalDraft) {
				a.post(func() {
					if alive() {
						a.liveGroupDraft(k.Conversation, state, v)
					}
				})
			}
			req.Process = func(turn string, steps []api.LocalProcessStep) {
				a.post(func() {
					if alive() && turn == state.turn {
						a.liveProcessUpdate(k.Conversation, state, steps)
					}
				})
			}
			err = writer.(api.LocalGroupWriter).SendLocalGroup(runCtx, req)
		} else {
			err = writer.(api.LocalChat).SendLocal(runCtx, k, text, func(v api.LocalDraft) {
				a.post(func() {
					if a.srcGen == gen && ctx.Err() == nil && !state.stopping && !state.stopped {
						state.draft = v
					}
				})
			})
		}
		// 内核在请求前或审批等待中被停下时也会返回普通 aborted 错误，按这次请求的取消事实认。
		stopped := runCtx.Err() != nil
		a.post(func() {
			if a.srcGen != gen || ctx.Err() != nil {
				return
			}
			state.ended, state.busy, state.draft = true, state.stopping, api.LocalDraft{}
			state.cancel = nil
			a.clearLive(k.Conversation, state)
			if err != nil && !stopped && !errors.Is(err, context.Canceled) {
				state.err = "发送失败：" + err.Error()
			}
		})
	}()
}

func (a *app) stopLocal(writer api.Reader, k api.ConversationKey) {
	state := a.localRun(k.Conversation)
	if !state.busy || state.stopping || state.stopped {
		return
	}
	// 确认停止后立刻显示已停止；busy 留到发送 worker 真实退出，宽限在后台走。
	state.stopping = true
	state.stopped = true
	state.draft = api.LocalDraft{}
	a.clearLive(k.Conversation, state)
	state.cancel()
	gen, ctx := a.srcGen, a.viewCtx
	if ctx == nil {
		ctx = a.base()
	}
	go func() {
		var err error
		if k.Scene == "group" {
			err = writer.(api.LocalGroupWriter).StopLocalGroup(ctx, k)
		} else {
			err = writer.(api.LocalChat).StopLocal(ctx, k)
		}
		a.post(func() {
			if a.srcGen != gen || ctx.Err() != nil {
				return
			}
			state.stopping = false
			if err != nil {
				state.stopped = false
				state.err = "停止失败：" + err.Error()
			}
			state.busy = !state.ended
		})
	}()
}

func (a *app) watchLocalApprovals(ctx context.Context, writer api.LocalChat, gen uint64) {
	sub, err := writer.WatchLocalApprovals(ctx)
	if errors.Is(err, api.ErrLocalChatUnsupported) {
		return
	}
	if err != nil {
		a.post(func() {
			if a.srcGen == gen && ctx.Err() == nil {
				a.approvalErr = "读取审批失败：" + err.Error()
			}
		})
		return
	}
	defer sub.Close()
	for snap := range sub.Updates() {
		value := snap.Value
		a.post(func() {
			if a.srcGen != gen || ctx.Err() != nil {
				return
			}
			a.approvals = value
			active := map[string]bool{}
			for _, v := range value {
				active[v.ID] = true
			}
			for id := range a.approvalState {
				if !active[id] {
					delete(a.approvalState, id)
				}
			}
		})
	}
}

func (a *app) decideLocal(v api.LocalApproval, state *approvalUI, choice api.ApprovalChoice) {
	writer := a.reader.(api.LocalChat)
	state.busy = true
	state.err = ""
	gen, ctx := a.srcGen, a.viewCtx
	if ctx == nil {
		ctx = a.base()
	}
	go func() {
		err := writer.DecideLocal(ctx, v.Key, v.ID, choice)
		a.post(func() {
			if a.srcGen != gen || ctx.Err() != nil {
				return
			}
			state.busy = false
			if err != nil {
				state.err = err.Error()
			}
		})
	}()
}
