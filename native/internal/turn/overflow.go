package turn

import (
	"context"

	"sumika-native/internal/llm"
	"sumika-native/internal/persona"
)

// maxOverflowTries 限制单轮上下文溢出的恢复次数。
func maxOverflowTries(_ Config, _ Input) int { return 1 }

// recoverOverflow 恢复一次上下文溢出，只重发失败的这一步：压本轮之前的历史，压成才换上快照；
// 本轮已经执行的工具、参考信息、插话原样接回，不重跑。
func (h *Hub) recoverOverflow(ctx context.Context, l *Live, c persona.Character, in Input, historyEnd, try int) (bool, int, error) {
	l.mu.Lock()
	l.compacting = true
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.compacting = false
		l.mu.Unlock()
	}()
	if try != 1 {
		return false, historyEnd, nil
	}
	previous := &Live{cfg: l.cfg, b: l.b, in: l.in, msgs: l.msgs[:historyEnd], lastTotalInput: l.lastTotalInput}
	r := h.compactOrWait(ctx, previous, "overflow", 0)
	if ctx.Err() != nil {
		h.plugins.logf("会话 %s 上下文超了，压缩的时候被停下了：%s", in.Conversation, r.Err)
		return false, historyEnd, nil
	}
	if !r.OK {
		h.plugins.logf("会话 %s 上下文超了，压缩没成：%s", in.Conversation, r.Err)
		return false, historyEnd, nil
	}
	var err error
	if historyEnd, err = h.swapHistory(l, c, in, historyEnd); err != nil {
		return false, historyEnd, err
	}
	// 尾部回复带的是压之前的用量：留着的话 requestFor 会以为上下文还是满的，把输出上限压成 1
	for i := historyEnd; i < len(l.msgs); i++ {
		l.msgs[i].Usage = nil
	}
	return true, historyEnd, nil
}

// swapHistory 换上新快照：前面的轮次从库里重建，本轮的尾部原样接回。返回本轮在新实例里从哪里开始。
func (h *Hub) swapHistory(l *Live, c persona.Character, in Input, historyEnd int) (int, error) {
	tail, seqs, contexts := l.msgs[historyEnd:], l.turnSeqs, l.turnCtx
	from := l.turnFrom
	relation, clock, state := l.relation, l.lastClockAt, l.state
	l.midRun = true
	err := h.rebuildIn(l, c, l.b.Model, in, false, RebuildProviderExceed)
	l.midRun = false
	if err != nil {
		return historyEnd, err
	}
	end := len(l.msgs)
	delta := end - historyEnd
	l.turnFrom, l.turnSeqs, l.turnCtx = from+delta, seqs, contexts
	for i := range l.turnCtx {
		l.turnCtx[i].at += delta
	}
	l.relation, l.lastClockAt, l.state = relation, clock, state
	for _, seq := range seqs {
		l.seen[seq] = true
	}
	l.msgs = append(l.msgs, tail...)
	return end, nil
}

// compactingNotice 是通知，不让界面回调的 panic 打断压缩或这一轮；结束通知也照样发。
func (h *Hub) compactingNotice(cfg Config, b *Built, starting bool) {
	if cfg.OnCompacting == nil {
		return
	}
	defer func() {
		if p := recover(); p != nil {
			h.plugins.logf("会话 %s 压缩回调出错：%v", b.Conversation, p)
		}
	}()
	cfg.OnCompacting(b.CharacterID, b.Conversation, starting)
}

func resultOverflow(res *llm.Result, window int) bool {
	if window <= 0 {
		return false
	}
	input := res.Usage.Input + res.Usage.CacheRead
	return res.Stop == "stop" && input > int64(window) ||
		res.Stop == "length" && res.Usage.Output == 0 && float64(input) >= float64(window)*0.99
}
