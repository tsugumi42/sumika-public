package linkplugin

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sumika-native/internal/channel"
	"sumika-native/internal/channel/types"
	"sumika-native/internal/config"
	"sumika-native/internal/linkexpand"
	"sumika-native/internal/linkreader"
	"sumika-native/internal/plugintrace"
	"sumika-native/internal/turn"
)

// TestDefaultWorkersIsFiveAndRespectsExplicitOverride 验证默认并发 Worker 提升至 5，同时尊重显式配置覆盖。
func TestDefaultWorkersIsFiveAndRespectsExplicitOverride(t *testing.T) {
	t.Run("默认5个Worker可同时并发抓取5条消息", func(t *testing.T) {
		g := newGate("5101", "5102", "5103", "5104", "5105")
		r := newRig(t, &g.fakeFetcher, Options{}, g)
		if r.p.opt.Workers != 5 {
			t.Fatalf("默认 Workers=%d，应为 5", r.p.opt.Workers)
		}
		for i, id := range []string{"5101", "5102", "5103", "5104", "5105"} {
			r.msg(int64(i+1), g1, statusURL(id), "ca")
		}
		// 旧默认 2 Worker 会卡死在这里等不到第 3~5 条开始
		g.waitStarted(t, "5101", "5102", "5103", "5104", "5105")
		g.release("5101", "5102", "5103", "5104", "5105")
		r.idle()
	})

	t.Run("显式配置Workers=2仍严格生效", func(t *testing.T) {
		g := newGate("5201", "5202", "5203")
		r := newRig(t, &g.fakeFetcher, Options{Workers: 2}, g)
		if r.p.opt.Workers != 2 {
			t.Fatalf("显式 Workers=%d，应为 2", r.p.opt.Workers)
		}
		for i, id := range []string{"5201", "5202", "5203"} {
			r.msg(int64(i+1), g1, statusURL(id), "ca")
		}
		g.waitStarted(t, "5201", "5202")
		if g.didStart("5203") {
			t.Fatal("Workers=2 时第 3 条不应在前 2 条未完成时启动")
		}
		g.release("5201", "5202", "5203")
		r.idle()
	})
}

// TestExpandFlowSingleServiceGetWhenContextAndExpandEnabled 验证 context 与 expand 同开时：
// 1. 缓存命中或未命中都只调用 1 次 Service.Get（不双读 SQLite、不做双倍 JSON 深拷贝）；
// 2. 取数期间展开被取消时，上下文关联（给她看）依然保住。
func TestExpandFlowSingleServiceGetWhenContextAndExpandEnabled(t *testing.T) {
	bothOn := func(allowExpand *atomic.Bool) func() Snapshot {
		return func() Snapshot {
			s := config.DefaultLinks()
			s.Context.Enabled = true
			s.Expand.Enabled = allowExpand.Load()
			s.Expand.Mode, s.Expand.Conversations = "whitelist", []string{g1.String()}
			s.Expand.StartEmoji, s.Expand.DoneEmoji, s.Expand.FailEmoji = "", "", ""
			return Snapshot{Settings: s, Version: "t"}
		}
	}

	t.Run("缓存命中时同开context与expand只调1次Service.Get", func(t *testing.T) {
		var allowExpand atomic.Bool
		allowExpand.Store(true)
		f := &fakeFetcher{}
		r, sink := newTraceRig(t, f, Options{
			Settings: bothOn(&allowExpand),
			Expand:   sendingExpand(confirmed, nil),
		})
		// 先预热 SQLite 缓存
		if _, err := r.svc.Get(context.Background(), statusURL("6101")); err != nil {
			t.Fatal(err)
		}
		var getCalls atomic.Int32
		r.p.getLinkHook = func(ctx context.Context, raw string) (linkreader.Result, error) {
			getCalls.Add(1)
			return r.svc.Get(ctx, raw)
		}
		r.msg(1, g1, statusURL("6101"), "ca")
		waitSendRows(t, sink, 1)
		r.idle()
		if got := getCalls.Load(); got != 1 {
			t.Fatalf("context+expand 同开应只调用 1 次 Service.Get，实际 %d 次", got)
		}
		c, err := r.ctxLines("ca", map[string]any{})
		if err != nil || c == nil {
			t.Fatalf("上下文摘要缺失：%v %v", c, err)
		}
	})

	t.Run("取数中途关闭展开仍只调1次Service.Get且保住上下文关联", func(t *testing.T) {
		var allowExpand atomic.Bool
		allowExpand.Store(true)
		g := newGate("6102")
		out := &fakeOut{}
		exp := sendingExpand(confirmed, nil)
		exp.Outlet = out
		r, sink := newGateRig(t, g, Options{
			Settings: bothOn(&allowExpand),
			Expand:   exp,
		})
		var getCalls atomic.Int32
		r.p.getLinkHook = func(ctx context.Context, raw string) (linkreader.Result, error) {
			getCalls.Add(1)
			return r.svc.Get(ctx, raw)
		}
		r.msg(2, g1, statusURL("6102"), "ca")
		g.waitStarted(t, "6102")
		// 取数中途撤掉展开开关并刷新：展开取消，但 context 不取消
		allowExpand.Store(false)
		r.p.Refresh()
		g.release("6102")
		r.idle()
		if got := getCalls.Load(); got != 1 {
			t.Fatalf("中途取消展开应只调用 1 次 Service.Get，实际 %d 次", got)
		}
		if sent := out.n.Load(); sent != 0 {
			t.Fatalf("取消展开后不应向出口提交消息：Submit=%d", sent)
		}
		for _, row := range sendRows(sink) {
			if row.Result == plugintrace.OK {
				t.Fatalf("取消展开后不应出现成功的发送记录：%+v", row)
			}
		}
		c, err := r.ctxLines("ca", map[string]any{})
		if err != nil || c == nil {
			t.Fatalf("取消展开不应丢失上下文关联：%v %v", c, err)
		}
	})
}

// controlledOut 是可按计划类型精确阻塞/检查分段数的假出口。
type controlledOut struct {
	mu       sync.Mutex
	plans    []controlledPlan
	outcomes map[string][]PartOutcome
	onSubmit func(id string, parts []types.Part, done chan struct{}) []PartOutcome
	onCancel func(id string)
	canceled []string
}

type controlledPlan struct {
	id    string
	parts []types.Part
}

func (o *controlledOut) Submit(_ context.Context, _ string, _ types.Conversation, parts []types.Part, res []*types.MediaResource) (channel.Held, error) {
	for _, r := range res {
		_ = r.Release()
	}
	o.mu.Lock()
	id := fmt.Sprintf("cp-%d", len(o.plans)+1)
	cp := append([]types.Part(nil), parts...)
	o.plans = append(o.plans, controlledPlan{id: id, parts: cp})
	if o.outcomes == nil {
		o.outcomes = map[string][]PartOutcome{}
	}
	done := make(chan struct{})
	cb := o.onSubmit
	o.mu.Unlock()

	if cb != nil {
		outs := cb(id, cp, done)
		o.mu.Lock()
		o.outcomes[id] = outs
		o.mu.Unlock()
	} else {
		outs := make([]PartOutcome, len(cp))
		for i := range cp {
			outs[i] = PartOutcome{Index: i, State: OutcomeConfirmed, PlatformID: fmt.Sprintf("m-%s-%d", id, i)}
		}
		o.mu.Lock()
		o.outcomes[id] = outs
		o.mu.Unlock()
		close(done)
	}
	return channel.Held{PlanID: id, Done: done}, nil
}

func (o *controlledOut) CancelPlan(id string) {
	o.mu.Lock()
	o.canceled = append(o.canceled, id)
	cb := o.onCancel
	o.mu.Unlock()
	if cb != nil {
		cb(id)
	}
}

func (o *controlledOut) readOutcomes(_ types.Conversation, planID string) ([]PartOutcome, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]PartOutcome(nil), o.outcomes[planID]...), nil
}

func (o *controlledOut) snapshotPlans() []controlledPlan {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]controlledPlan(nil), o.plans...)
}

func emojiExpandOptions(out *controlledOut) *ExpandOptions {
	return &ExpandOptions{
		Outlet: out,
		Admit:  func(channel.Stored) bool { return true },
		Permit: func(channel.Stored, []types.Part) error { return nil },
		Prepare: func(_ context.Context, _ channel.Stored, _ Snapshot, _ *linkreader.Result, d *linkexpand.Draft) (linkexpand.Prepared, error) {
			return linkexpand.Prepared{Parts: []types.Part{{Kind: types.PartMessage, Body: types.TextBody(d.CleanURL)}}}, nil
		},
		Outcomes: out.readOutcomes,
		Block:    func(types.Conversation, types.Part, string) {},
	}
}

func emojiSettings() func() Snapshot {
	return func() Snapshot {
		s := config.DefaultLinks()
		s.Context.Enabled = false
		s.Expand.Enabled, s.Expand.Mode, s.Expand.Conversations = true, "whitelist", []string{g1.String()}
		s.Expand.StartEmoji, s.Expand.DoneEmoji, s.Expand.FailEmoji = "76", "124", "9"
		return Snapshot{Settings: s, Version: "t"}
	}
}

// TestStartFetchConcurrencyAsyncConcludeAndCloseDrain 验证：
// 1. start(贴开始表情) 与 fetch(抓链接) 真正并发启动（阻塞 start 不堵 fetch）；
// 2. conclude 严格等 start 完成后再读 run.reacted（零数据竞争），并将撤+贴合并为单次 2-part 计划；
// 3. conclude 异步执行立刻归还 worker（1 个 worker 下 Job1 收尾阻塞时不堵 Job2）；
// 4. Plugin.Close 在异步 conclude 阻塞时安全取消并排空，不留协程、不操作已关闭资源；
// 5. 2-part 计划里第 0 段（撤）失败中止第 1 段时自动补贴结果表情。
func TestStartFetchConcurrencyAsyncConcludeAndCloseDrain(t *testing.T) {
	t.Run("start与fetch并发且conclude合并为单次2-part计划", func(t *testing.T) {
		startBlocked := make(chan struct{})
		releaseStart := make(chan struct{})
		concludeSeen := make(chan []types.Part, 1)

		out := &controlledOut{}
		out.onSubmit = func(id string, parts []types.Part, done chan struct{}) []PartOutcome {
			outs := make([]PartOutcome, len(parts))
			for i := range parts {
				outs[i] = PartOutcome{Index: i, State: OutcomeConfirmed, PlatformID: fmt.Sprintf("m-%s-%d", id, i)}
			}
			// 第 1 次是开始表情：阻塞直到测试确认 fetch 已启动后再放行
			if len(parts) == 1 && parts[0].Kind == types.PartReact && !parts[0].Unset && parts[0].EmojiID == "76" {
				close(startBlocked)
				go func() {
					<-releaseStart
					close(done)
				}()
				return outs
			}
			if len(parts) == 2 && parts[0].Kind == types.PartReact && parts[0].Unset {
				concludeSeen <- parts
			}
			close(done)
			return outs
		}

		g := newGate("7101")
		r, _ := newGateRig(t, g, Options{
			Workers:  1,
			Settings: emojiSettings(),
			Expand:   emojiExpandOptions(out),
		})
		r.p.OnStored(storedMsg(1, statusSegs("7101")))

		// start 正在阻塞时，fetch 必须已经并发启动！旧串行代码会死锁在 startBlocked
		waitClosed(t, "start 阻塞", startBlocked)
		g.waitStarted(t, "7101")

		// 放行 start 和 fetch
		close(releaseStart)
		g.release("7101")

		select {
		case parts := <-concludeSeen:
			if len(parts) != 2 || !parts[0].Unset || parts[0].EmojiID != "76" || parts[1].Unset || parts[1].EmojiID != "124" {
				t.Fatalf("conclude 应合并为 [撤76, 贴124] 2-part 计划：%+v", parts)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("未收到合并的 2-part conclude 计划")
		}
		r.p.concludeWG.Wait()
		plans := out.snapshotPlans()
		if len(plans) != 3 {
			t.Fatalf("整次展开应只提交 3 个计划（开始表情、正文、2-part 收尾），实际 %d 个", len(plans))
		}
		if plans[0].parts[0].Kind != types.PartReact || plans[1].parts[0].Kind != types.PartMessage || len(plans[2].parts) != 2 {
			t.Fatalf("计划顺序不对：%+v", plans)
		}
	})

	t.Run("conclude异步执行立刻归还Worker且Close安全排空", func(t *testing.T) {
		conclude1Entered := make(chan struct{})
		conclude1Canceled := make(chan struct{})
		releaseConclude1 := make(chan struct{})
		job2Delivered := make(chan struct{})
		var conclude1PlanID atomic.Value
		var concludeEnteredOnce sync.Once
		var cancelOnce sync.Once
		var job2Once sync.Once
		var submitAfterClose atomic.Bool
		var closed atomic.Bool

		out := &controlledOut{}
		out.onSubmit = func(id string, parts []types.Part, done chan struct{}) []PartOutcome {
			if closed.Load() {
				submitAfterClose.Store(true)
			}
			outs := make([]PartOutcome, len(parts))
			for i := range parts {
				outs[i] = PartOutcome{Index: i, State: OutcomeConfirmed, PlatformID: fmt.Sprintf("m-%s-%d", id, i)}
			}
			if len(parts) == 1 && parts[0].Kind == types.PartMessage && types.BodyTextOf(parts[0].Body) == statusURL("7202") {
				job2Once.Do(func() { close(job2Delivered) })
			}
			// 卡住第一条消息的收尾 2-part 计划，同时验证唯一 Worker 已被归还可以处理第二条消息
			if len(parts) == 2 && parts[0].Kind == types.PartReact && parts[0].Unset {
				entered := false
				concludeEnteredOnce.Do(func() {
					entered = true
					conclude1PlanID.Store(id)
					close(conclude1Entered)
				})
				if entered {
					go func() {
						<-releaseConclude1
						close(done)
					}()
					return outs
				}
			}
			close(done)
			return outs
		}
		out.onCancel = func(id string) {
			if want, ok := conclude1PlanID.Load().(string); ok && id == want {
				cancelOnce.Do(func() {
					close(conclude1Canceled)
					close(releaseConclude1)
				})
			}
		}

		// 明确只给 1 个 Worker：如果 conclude 是同步的，卡住 Job1 的 conclude 会彻底堵死 Job2！
		r := newRig(t, &fakeFetcher{}, Options{
			Workers:  1,
			Settings: emojiSettings(),
			Expand:   emojiExpandOptions(out),
		})
		r.p.OnStored(storedMsg(1, statusSegs("7201")))
		waitClosed(t, "Job1 进入异步 conclude", conclude1Entered)

		// Job1 的 conclude 仍卡着，但唯一的 Worker 已经归还，必须立刻完成 Job2 的发送！
		r.p.OnStored(storedMsg(2, statusSegs("7202")))
		waitClosed(t, "Job2 在单 Worker 下不受 Job1 异步 conclude 阻塞", job2Delivered)

		// 在 Job1 的 conclude 仍挂起时调 Close：Close 应取消挂起计划并等它排空后才返回
		closeDone := make(chan struct{})
		go func() {
			r.p.Close()
			closed.Store(true)
			close(closeDone)
		}()
		waitClosed(t, "Close 触发异步 conclude 的 CancelPlan", conclude1Canceled)
		waitClosed(t, "Close 排空挂起的异步 conclude", closeDone)
		if submitAfterClose.Load() {
			t.Fatal("Close 返回后仍有协程操作出口")
		}
		if n := len(r.p.Active()); n != 0 {
			t.Fatalf("Close 排空后 active 应清空，剩余 %d", n)
		}
	})

	t.Run("2-part收尾中撤开始表情失败中止结果表情时单独补贴结果表情", func(t *testing.T) {
		fallbackSeen := make(chan types.Part, 1)
		out := &controlledOut{}
		out.onSubmit = func(id string, parts []types.Part, done chan struct{}) []PartOutcome {
			close(done)
			if len(parts) == 2 && parts[0].Kind == types.PartReact && parts[0].Unset {
				return []PartOutcome{
					{Index: 0, State: OutcomeFailed, Category: CategoryRejected},
					{Index: 1, State: OutcomeAborted},
				}
			}
			if len(parts) == 1 && parts[0].Kind == types.PartReact && !parts[0].Unset && parts[0].EmojiID == "124" {
				fallbackSeen <- parts[0]
			}
			outs := make([]PartOutcome, len(parts))
			for i := range parts {
				outs[i] = PartOutcome{Index: i, State: OutcomeConfirmed, PlatformID: fmt.Sprintf("m-%s-%d", id, i)}
			}
			return outs
		}
		r := newRig(t, &fakeFetcher{}, Options{
			Workers:  1,
			Settings: emojiSettings(),
			Expand:   emojiExpandOptions(out),
		})
		r.p.OnStored(storedMsg(1, statusSegs("7301")))
		select {
		case p := <-fallbackSeen:
			if p.EmojiID != "124" || p.Unset {
				t.Fatalf("补贴的结果表情不对：%+v", p)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("撤表情失败导致第 2 段中止后未单独补贴结果表情")
		}
		r.p.concludeWG.Wait()
	})
}

var _ turn.Plugin = (*Plugin)(nil)
