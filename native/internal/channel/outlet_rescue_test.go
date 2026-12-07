package channel

import (
	"context"
	"testing"
	"time"

	"sumika-native/internal/channel/types"
	"sumika-native/internal/selfcheck"
	"sumika-native/internal/store"
)

// 自检 S3 只数最后没补救上的结果未知（outlet_rescue.go）。号、群、文字都是编的

// s3 用真的 S3 检查（阈值 3）判这组计数器
func s3(t *testing.T, sc *selfcheck.Counters) selfcheck.Result {
	t.Helper()
	th := selfcheck.DefaultThresholds()
	th.ReceiptUnknownPerDay = 3
	day := map[string]int64{}
	for _, k := range []selfcheck.Counter{selfcheck.OutletReceiptUnknown, selfcheck.OutletReceiptRescued} {
		day[k.Name()] = sc.Get(k)
	}
	for _, c := range selfcheck.Checks(th) {
		if c.ID() == "outlet.receipt_unknown" {
			return c.Eval(context.Background(), &selfcheck.Env{Now: time.Now(), Live: sc, Day: day, KV: &selfcheck.KV{}})
		}
	}
	t.Fatal("没有 S3")
	return selfcheck.Result{}
}

func newRescueOH(t *testing.T) (*oh, *selfcheck.Counters) {
	sc := selfcheck.NewCounters()
	h := newOH(t, types.Caps{}, func(c *OutletConfig) { c.Selfcheck = sc })
	h.run(nil)
	h.unknownReceipts()
	return h, sc
}

// 结果未知以后原段的回声晚到、被认领：记一次补救，S3 不算它；同一段第二个回声不再认领，也不重复记
func TestS3SkipsUnknownClaimedByLateEcho(t *testing.T) {
	t.Parallel()
	h, sc := newRescueOH(t)
	id := h.say("好的")
	h.waitPlan(id, store.PlanUnknown)
	if n := sc.Get(selfcheck.OutletReceiptUnknown); n != 1 {
		t.Fatalf("结果未知当场数 1 次：%d", n)
	}
	h.clk.Advance(time.Minute)
	if !h.claim(echoOf(acctA, group("g1"), "7001", "好的")) {
		t.Fatal("窗口内该认领")
	}
	h.claim(echoOf(acctA, group("g1"), "7002", "好的"))
	if n := sc.Get(selfcheck.OutletReceiptRescued); n != 1 {
		t.Fatalf("回声晚到认领算补救上，只记一次：%d", n)
	}
	if r := s3(t, sc); r.Value != 0 || r.State != selfcheck.Ok {
		t.Fatalf("补救上的不算：%+v", r)
	}
}

// 来源说换形式补上了（链接插件）：记一次补救，S3 不算；报两遍、之后原段回声又到都只算一次；
// 别的来源替它报、给回包确认过的段报，都不记
func TestS3SkipsUnknownRescuedByFormChange(t *testing.T) {
	t.Parallel()
	h, sc := newRescueOH(t)
	link := &AutomationOutlet{out: h.out, origin: "automation:link-reader"}
	other := &AutomationOutlet{out: h.out, origin: "automation:other"}
	id, err := h.out.Send(context.Background(), "ca", link.origin, group("g1"), []types.Part{txt("链接预览")})
	if err != nil {
		t.Fatal(err)
	}
	h.waitPlan(id, store.PlanUnknown)
	other.Rescued(id, 0)
	if n := sc.Get(selfcheck.OutletReceiptRescued); n != 0 {
		t.Fatalf("别的来源不能替它报补救：%d", n)
	}
	link.Rescued(id, 0)
	link.Rescued(id, 0)
	h.claim(echoOf(acctA, group("g1"), "7001", "链接预览")) // 换形式以后原段回声才到：已经划过，不再记
	if n := sc.Get(selfcheck.OutletReceiptRescued); n != 1 {
		t.Fatalf("同一段只算一次补救：%d", n)
	}
	link.Rescued(id, 1)    // 没有这一段
	link.Rescued("p-x", 0) // 没有这个计划
	if r := s3(t, sc); r.Value != 0 {
		t.Fatalf("补救上的不算：%+v", r)
	}
}

// 反例：结果未知、最后没补救上的（没有回声、来源也没报——退成文字版的就是这样）照数，到阈值照样报异常
func TestS3CountsUnrescuedUnknown(t *testing.T) {
	t.Parallel()
	h, sc := newRescueOH(t)
	rescued := h.say("会被认领的")
	h.waitPlan(rescued, store.PlanUnknown)
	h.claim(echoOf(acctA, group("g1"), "7001", "会被认领的"))
	for i, text := range []string{"没回声一", "没回声二", "没回声三"} {
		id := h.say(text)
		h.waitPlan(id, store.PlanUnknown)
		r := s3(t, sc)
		want := selfcheck.Ok
		if i+1 >= 3 {
			want = selfcheck.Bad
		}
		if r.Value != int64(i+1) || r.State != want {
			t.Fatalf("第 %d 个没补救的：%+v，想要 %s", i+1, r, want)
		}
	}
	if u, g := sc.Get(selfcheck.OutletReceiptUnknown), sc.Get(selfcheck.OutletReceiptRescued); u != 4 || g != 1 {
		t.Fatalf("计数：未知 %d、补救 %d", u, g)
	}
}

// 超过 rescueWindow 还没补救的段在下次登记时清掉，之后再报也不记（表不会一直长）
func TestRescueWindowPrunes(t *testing.T) {
	t.Parallel()
	h, sc := newRescueOH(t)
	link := &AutomationOutlet{out: h.out, origin: "automation:link-reader"}
	old, err := h.out.Send(context.Background(), "ca", link.origin, group("g1"), []types.Part{txt("早的")})
	if err != nil {
		t.Fatal(err)
	}
	h.waitPlan(old, store.PlanUnknown)
	h.clk.Advance(rescueWindow + time.Second)
	id := h.say("晚的")
	h.waitPlan(id, store.PlanUnknown)
	h.out.mu.Lock()
	_, kept := h.out.unknowns[partID(old, 0)]
	n := len(h.out.unknowns)
	h.out.mu.Unlock()
	if kept || n != 1 {
		t.Fatalf("超时的该清掉：留着 %v，表里 %d 段", kept, n)
	}
	link.Rescued(old, 0)
	if g := sc.Get(selfcheck.OutletReceiptRescued); g != 0 {
		t.Fatalf("清掉的不再记补救：%d", g)
	}
}
