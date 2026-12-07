package channel

import (
	"context"
	"sync"
	"testing"
	"time"

	"sumika-native/internal/channel/types"
	"sumika-native/internal/store"
)

// 迟到回包确认（Outlet.LateReceipt，规格-链接发送改版 B17）。号、群、文字、图都是编的。

const linkSrc = "automation:link-reader"

func lateOK(planID string, idx int, platformID string, after time.Duration) types.LateReceipt {
	return types.LateReceipt{Receipt: types.Receipt{PartID: partID(planID, idx), Status: types.ReceiptConfirmed, PlatformID: platformID}, After: after}
}

func (h *oh) waitWaiter(id string) {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		h.out.echoes.mu.Lock()
		_, ok := h.out.echoes.waiters[id]
		h.out.echoes.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(time.Millisecond)
	}
	h.t.Fatal("等回声的一方没登记上")
}

// 正在等回声的时候迟到的回包确认到了：等待方立刻醒来，拿到 FromReply、不是强匹配的记录；库里这一段仍是结果未知（留给回声认领）
// 改坏检查：replied 里不叫醒等待者，这条红（等满一小时）
func TestLateReceiptWakesWaiterWithoutTouchingStore(t *testing.T) {
	t.Parallel()
	h := newOH(t, mediaCaps, unguardedLinks)
	h.withIntake()
	h.unknownReceipts()
	id := h.sendPics("看图", 1)
	h.waitPlan(id, store.PlanUnknown)
	got := make(chan EchoNote, 1)
	go func() {
		n, _ := h.out.AwaitPart(context.Background(), linkSrc, id, 0, time.Hour)
		got <- n
	}()
	h.waitWaiter(partID(id, 0))
	h.out.LateReceipt(h.ad.Name(), lateOK(id, 0, "7001", 13*time.Second))
	select {
	case n := <-got:
		if !n.FromReply || n.Strong || n.PlatformID != "7001" || n.LatencyMS != 13000 {
			t.Fatalf("回包确认的记录：%+v", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("迟到回包没叫醒等待方")
	}
	if p := h.plan(id); p.Parts[0].State != store.PartUnknown || p.Parts[0].PlatformID != "" {
		t.Fatalf("库里不动，留给回声认领：%+v", p.Parts[0])
	}
	// 随后真正的回声照样认领得到（号没被先写进库），带着强匹配
	if !h.claim(picEcho("7001", "看图", md5Of(1)+".png")) {
		t.Fatal("回声该认领得到")
	}
	if n, ok := h.out.AwaitPart(context.Background(), linkSrc, id, 0, 0); !ok || n.FromReply || !n.Strong {
		t.Fatalf("回声认领后换成回声的记录：%+v %v", n, ok)
	}
}

// 等过、放弃了以后迟到的回包确认才到：交认领回调（Late、FromReply）；随后的回声仍算迟到、带着强匹配再交一次（插件据此撤补发的那份）
// 改坏检查：replied 里清掉 gaveUp，这条红（回声那一次不是 Late）
func TestLateReceiptAfterGiveUpThenEchoBothReachHook(t *testing.T) {
	t.Parallel()
	h := newOH(t, mediaCaps, unguardedLinks)
	h.withIntake()
	h.unknownReceipts()
	var mu sync.Mutex
	var seen []EchoClaimed
	h.out.onClaim(linkSrc, func(c EchoClaimed) { mu.Lock(); seen = append(seen, c); mu.Unlock() })
	id := h.sendPics("看图", 1)
	h.waitPlan(id, store.PlanUnknown)
	done := make(chan struct{})
	go func() {
		h.out.AwaitPart(context.Background(), linkSrc, id, 0, 2*time.Second)
		close(done)
	}()
	h.waitWaiter(partID(id, 0))
	h.clk.Advance(2 * time.Second)
	<-done
	h.out.LateReceipt(h.ad.Name(), lateOK(id, 0, "7001", 14*time.Second))
	if !h.claim(picEcho("7001", "看图", md5Of(1)+".png")) {
		t.Fatal("回声该认领得到")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 || !seen[0].Late || !seen[0].Note.FromReply || !seen[1].Late || seen[1].Note.FromReply || !seen[1].Note.Strong {
		t.Fatalf("回包一次（迟到、弱）、回声一次（迟到、强）：%+v", seen)
	}
}

// 不该有动静的：回声已经先认领了；迟到回包不是确认；段号拆不开；没有这个计划
func TestLateReceiptIgnoresSettledAndNonConfirmed(t *testing.T) {
	t.Parallel()
	h := newOH(t, mediaCaps, unguardedLinks)
	h.withIntake()
	h.unknownReceipts()
	var mu sync.Mutex
	var seen []EchoClaimed
	h.out.onClaim(linkSrc, func(c EchoClaimed) { mu.Lock(); seen = append(seen, c); mu.Unlock() })
	id := h.sendPics("看图", 1)
	h.waitPlan(id, store.PlanUnknown)
	if !h.claim(picEcho("7001", "看图", md5Of(1)+".png")) {
		t.Fatal("回声该认领得到")
	}
	mu.Lock()
	seen = nil
	mu.Unlock()
	h.out.LateReceipt(h.ad.Name(), lateOK(id, 0, "7001", time.Second))
	failed := lateOK(id, 0, "", time.Second)
	failed.Receipt.Status = types.ReceiptFailed
	h.out.LateReceipt(h.ad.Name(), failed)
	h.out.LateReceipt(h.ad.Name(), types.LateReceipt{Receipt: types.Receipt{PartID: "没有冒号", Status: types.ReceiptConfirmed, PlatformID: "7002"}})
	h.out.LateReceipt(h.ad.Name(), lateOK("没有这个计划", 0, "7003", time.Second))
	if n, ok := h.out.AwaitPart(context.Background(), linkSrc, id, 0, 0); !ok || n.FromReply || !n.Strong {
		t.Fatalf("回声的记录不被回包覆盖：%+v %v", n, ok)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 0 {
		t.Fatalf("没有动静：%+v", seen)
	}
}

func TestSplitPartID(t *testing.T) {
	for in, want := range map[string]struct {
		plan string
		idx  int
		ok   bool
	}{
		"01ABC:0":  {"01ABC", 0, true},
		"a:b:12":   {"a:b", 12, true},
		"01ABC":    {"", 0, false},
		":3":       {"", 0, false},
		"01ABC:-1": {"", 0, false},
		"01ABC:x":  {"", 0, false},
	} {
		p, i, ok := splitPartID(in)
		if p != want.plan || i != want.idx || ok != want.ok {
			t.Errorf("%q：%q %d %v", in, p, i, ok)
		}
	}
}

// 回声先认领了，随后的迟到回包不覆盖回声的记录（直接测 echoBook.replied：LateReceipt 的库状态检查会先挡住，测不到这一支，复核问题 6）
// 改坏检查：replied 里去掉 !r.note.FromReply 的判断，这条红
func TestRepliedKeepsEchoRecord(t *testing.T) {
	t.Parallel()
	var b echoBook
	now := time.Unix(1_800_000_000, 0)
	b.claimed(now, time.Minute, linkSrc, "p1", 0, EchoNote{PlatformID: "7001", Strong: true, MediaMissing: true})
	if fn := b.replied(now, time.Minute, linkSrc, "p1", 0, EchoNote{PlatformID: "7001", FromReply: true}); fn != nil {
		t.Fatal("没放弃过，不交回调")
	}
	if r := b.notes[partID("p1", 0)]; r.note.FromReply || !r.note.Strong || !r.note.MediaMissing {
		t.Fatalf("回声的记录（图在不在、强匹配）不能被回包盖掉：%+v", r.note)
	}
	// 回包的记录可以被后来的回包换掉（同一段只会有一个回包，这里只验不卡住）
	b.replied(now, time.Minute, linkSrc, "p2", 0, EchoNote{PlatformID: "7002", FromReply: true, LatencyMS: 1})
	b.replied(now, time.Minute, linkSrc, "p2", 0, EchoNote{PlatformID: "7002", FromReply: true, LatencyMS: 2})
	if r := b.notes[partID("p2", 0)]; r.note.LatencyMS != 2 {
		t.Fatalf("%+v", r.note)
	}
}

// 适配器交了超时、出口还没写成结果未知（段仍是发送中）时回包落进来：照样接住，等的人随后拿得到（复核问题 3）。
// RepliedID 给出回包确认的号；回声认领后不再算“只靠回包”
// 改坏检查：LateReceipt 只接 PartUnknown，这条红
func TestLateReceiptWhileSendingAndRepliedID(t *testing.T) {
	t.Parallel()
	h := newOH(t, mediaCaps, unguardedLinks)
	h.withIntake()
	h.unknownReceipts()
	id := h.sendPics("看图", 1)
	h.waitPlan(id, store.PlanUnknown)
	st := h.st
	if _, err := st.Events.Exec(`UPDATE outbound_parts SET state = ? WHERE plan_id = ? AND idx = 0`, store.PartSending, id); err != nil {
		t.Fatal(err)
	}
	h.out.LateReceipt(h.ad.Name(), lateOK(id, 0, "7001", 10*time.Second))
	if _, err := st.Events.Exec(`UPDATE outbound_parts SET state = ? WHERE plan_id = ? AND idx = 0`, store.PartUnknown, id); err != nil {
		t.Fatal(err)
	}
	if n, ok := h.out.AwaitPart(context.Background(), linkSrc, id, 0, 0); !ok || !n.FromReply || n.PlatformID != "7001" {
		t.Fatalf("发送中落进来的回包也接住：%+v %v", n, ok)
	}
	if got := h.out.RepliedID(id, 0); got != "7001" {
		t.Fatalf("RepliedID：%q", got)
	}
	if !h.claim(picEcho("7001", "看图", md5Of(1)+".png")) {
		t.Fatal("回声该认领得到")
	}
	if got := h.out.RepliedID(id, 0); got != "" {
		t.Fatalf("回声认领后不再是只靠回包：%q", got)
	}
}
