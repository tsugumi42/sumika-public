package snowluma

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"sumika-native/internal/channel/types"
	"sumika-native/internal/store"
)

type lateSink struct {
	mu  sync.Mutex
	got []types.LateReceipt
	ch  chan struct{}
}

func newLateSink() *lateSink { return &lateSink{ch: make(chan struct{}, 4)} }

func (s *lateSink) add(r types.LateReceipt) {
	s.mu.Lock()
	s.got = append(s.got, r)
	s.mu.Unlock()
	s.ch <- struct{}{}
}

func (s *lateSink) snapshot() []types.LateReceipt {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]types.LateReceipt(nil), s.got...)
}

// timedOut 发一条、让它等回包超时、计划变成结果未知；返回假协议端看到的 echo 和段号
func (e *sendEnv) timedOut(t *testing.T) (echo, partID string) {
	t.Helper()
	id := e.sendParts(groupConv(), []types.Part{types.Message(sendText)})
	act := e.peer.waitActions(t, 1)[0]
	e.clk.WaitTimer(t, callTimeout)
	e.clk.Advance(callTimeout)
	p := e.waitPlan(id, store.PlanUnknown)
	if p.Parts[0].Err != types.NoReplyErr {
		t.Fatalf("先决条件：等回包超时，结果未知：%+v", p.Parts[0])
	}
	return act.Echo, id + ":0"
}

// 等回包超时、回执已按“写出以后没有回包”交出去以后，回包才到：认得出是哪一段，照正常回包分类交给回调，记一行日志，
// 不再当“对不上的 action 回包”丢掉（规格-链接发送改版 B17；2026-11-30～12-04 日志 12 次这样丢掉）。
// 改坏检查：complete 里不把超时的 echo 记进迟到表，这条红（又成了对不上丢掉）
func TestLateReplyAfterTimeoutIsRecognized(t *testing.T) {
	e := newSendEnv(t, noReply)
	sink := newLateSink()
	e.ad.OnLateReceipt(sink.add)
	echo, partID := e.timedOut(t)
	e.clk.Advance(3 * time.Second)
	e.peer.send(t, `{"echo":"`+echo+`","status":"ok","retcode":0,"data":{"message_id":-7654321}}`)
	select {
	case <-sink.ch:
	case <-time.After(testPatience):
		t.Fatalf("迟到回包没交给回调；日志：%s", e.logsText())
	}
	got := sink.snapshot()
	if len(got) != 1 || got[0].Receipt.Status != types.ReceiptConfirmed || got[0].Receipt.PlatformID != "-7654321" || got[0].Receipt.PartID != partID {
		t.Fatalf("迟到回包按正常回包分类、带段号：%+v", got)
	}
	if got[0].After != callTimeout+3*time.Second {
		t.Fatalf("迟到时长从调用开始算：%v", got[0].After)
	}
	logs := e.logsText()
	if strings.Contains(logs, "对不上的 action 回包丢掉了") || !strings.Contains(logs, "发送回包迟到了 13000 毫秒") || !strings.Contains(logs, "协议端确认已发出") {
		t.Fatalf("日志：%s", logs)
	}
}

// 迟到的回包说失败、或仍不能确认：照样分类交出去（出口不据此重发，见 Outlet.LateReceipt），日志写明
func TestLateReplyFailedIsClassified(t *testing.T) {
	e := newSendEnv(t, noReply)
	sink := newLateSink()
	e.ad.OnLateReceipt(sink.add)
	echo, _ := e.timedOut(t)
	e.peer.send(t, `{"echo":"`+echo+`","status":"failed","retcode":1200,"msg":"group message delivery was not confirmed"}`)
	select {
	case <-sink.ch:
	case <-time.After(testPatience):
		t.Fatalf("迟到回包没交给回调；日志：%s", e.logsText())
	}
	if got := sink.snapshot(); len(got) != 1 || got[0].Receipt.Status != types.ReceiptUnknown {
		t.Fatalf("没确认送达的迟到回包仍是结果未知：%+v", got)
	}
	if !strings.Contains(e.logsText(), "仍不能确认") {
		t.Fatalf("日志：%s", e.logsText())
	}
}

// 过了 lateReplyWindow 才到的：取不出（照旧按对不上丢掉）；取过一次就删，同一个 echo 再来也不认
func TestLateReplyWindowAndOnce(t *testing.T) {
	a := &Adapter{}
	now := time.Unix(1_800_000_000, 0)
	a.keepLateLocked("s1", lateCall{partID: "p:0", start: now}, now)
	a.keepLateLocked("s2", lateCall{partID: "p:1", start: now}, now)
	if _, ok := a.takeLateLocked("s1", now.Add(lateReplyWindow)); ok {
		t.Fatalf("过了窗口不认")
	}
	if _, ok := a.takeLateLocked("s2", now.Add(lateReplyWindow-time.Millisecond)); !ok {
		t.Fatalf("窗口内认")
	}
	if _, ok := a.takeLateLocked("s2", now); ok {
		t.Fatalf("取过一次就删")
	}
	if _, ok := a.takeLateLocked("没记过", now); ok {
		t.Fatalf("没记过的不认")
	}
}

// 只有“写出以后等回包超时”记进迟到表：取消、断线、没写出去、不是发送（late 为空）的都不记
func TestOnlyTimeoutKeepsLate(t *testing.T) {
	lc := &lateCall{partID: "p:0"}
	cases := []struct {
		name     string
		wrote    bool
		fallback error
		late     *lateCall
		want     bool
	}{
		{"超时", true, errCallTimeout, lc, true},
		{"取消", true, context.Canceled, lc, false},
		{"断线", true, errConnLost, lc, false},
		{"没写出去", false, errCallTimeout, lc, false},
		{"不是发送", true, errCallTimeout, nil, false},
	}
	for _, c := range cases {
		a := &Adapter{pend: map[string]chan callResult{}}
		ch := make(chan callResult, 1)
		a.pend["s1"] = ch
		a.complete("s1", ch, c.wrote, c.fallback, c.late)
		if _, ok := a.late["s1"]; ok != c.want {
			t.Errorf("%s：记进迟到表 = %v，要 %v", c.name, ok, c.want)
		}
	}
}

// 迟到表有上限：满了丢最早的，不会无限长
func TestLateBookIsBounded(t *testing.T) {
	a := &Adapter{}
	now := time.Unix(1_800_000_000, 0)
	for i := 0; i < lateBookMax+10; i++ {
		a.keepLateLocked(string(rune('a'+i%26))+strings.Repeat("x", i), lateCall{partID: "p:0", start: now.Add(time.Duration(i) * time.Millisecond)}, now)
	}
	if len(a.late) != lateBookMax {
		t.Fatalf("迟到表最多 %d 条：%d", lateBookMax, len(a.late))
	}
	if _, ok := a.late["a"]; ok {
		t.Fatalf("满了丢最早的")
	}
}
