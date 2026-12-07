package channel

import (
	"strconv"
	"strings"
	"time"

	"sumika-native/internal/channel/types"
	"sumika-native/internal/store"
)

// LateReceipt 收适配器的迟到回包（types.LateReceiptSource，规格-链接发送改版 B17，ADR-400）：
// 一段发送等回包超时、已按“写出以后没有回包”记了结果未知，协议端的回包这才到，而且是确认。
//
// 只在内存里通知，不改库：正在等这一段回声的（链接插件）立刻醒来、按到了算，不再按没送到补发；
// 已经等过放弃了的，交给认领回调（Late），插件据此不再补发、开着看守的记下原段到了。
// 库里这一段仍是结果未知，留给随后真正的回声去认领：回声会带上图在不在（MediaMissing）、图的 md5 对不对得上（Strong），
// 回包没有这些；要是先把平台消息号写进库，回声来时就成了“已认识的号”，认领不到，插件也就拿不到强匹配、不敢撤补发的那份。
// 所以这里给的 EchoNote 标 FromReply、不是 Strong。
//
// 明确失败、仍不能确认的迟到回包只由适配器记日志，这里不动：回执已经交出去了，结果未知的段不重发（出口一贯的规矩），
// 回包说失败也不比“结果未知”多给能用的东西。
func (o *Outlet) LateReceipt(channelName string, lr types.LateReceipt) {
	r := lr.Receipt
	if r.Status != types.ReceiptConfirmed || !store.HasPlatformID(r.PlatformID) {
		return
	}
	planID, idx, ok := splitPartID(r.PartID)
	if !ok {
		return
	}
	var notify func()
	defer func() {
		if notify != nil {
			notify()
		}
	}()
	o.resultMu.Lock()
	defer o.resultMu.Unlock()
	db, err := o.cfg.Stores.For(channelName)
	if err != nil {
		return
	}
	var plan store.Plan
	if err := o.db(func() (e error) { plan, e = db.GetPlan(planID); return }); err != nil {
		return
	}
	if idx < 0 || idx >= len(plan.Parts) {
		return
	}
	if st := plan.Parts[idx].State; st != store.PartUnknown && st != store.PartSending {
		// 回声已经先认领了（或别的终态）：不用再说。发送中也接：适配器交了超时、出口还没写成结果未知的那一下，
		// 回包可能正好落进来；迟到表的条目已经取走，这里不接就再没人接了（复核问题 3）
		return
	}
	note := EchoNote{PlatformID: r.PlatformID, Account: plan.Account, LatencyMS: lr.After.Milliseconds(), FromReply: true}
	notify = o.echoes.replied(o.clock.Now(), o.cfg.EchoWindow, plan.Origin, planID, idx, note)
	o.logf("会话 %s 的计划 %s（来源 %s）第 %d 段：回包迟到 %d 毫秒，协议端确认已发出（库里仍记结果未知，等回声认领）", plan.Conversation, planID, plan.Origin, idx, lr.After.Milliseconds())
}

// RepliedID 是这一段迟到回包确认的平台消息号（窗口内、还没被真回声的记录盖掉；没有为空串）。
// 宿主撤补发份时用：补发份只靠迟到回包确认、库里仍是结果未知，协议端也已经说了它以这个号发出去了（复核问题 1）
func (o *Outlet) RepliedID(planID string, idx int) string {
	b := &o.echoes
	b.mu.Lock()
	defer b.mu.Unlock()
	r, ok := b.notes[partID(planID, idx)]
	if !ok || !o.clock.Now().Before(r.until) || !r.note.FromReply {
		return ""
	}
	return r.note.PlatformID
}

// splitPartID 拆 partID（“计划号:段序”）
func splitPartID(id string) (string, int, bool) {
	i := strings.LastIndexByte(id, ':')
	if i <= 0 {
		return "", 0, false
	}
	n, err := strconv.Atoi(id[i+1:])
	if err != nil || n < 0 {
		return "", 0, false
	}
	return id[:i], n, true
}

// replied 记下一段的迟到回包确认（见 Outlet.LateReceipt）：叫醒等它回声的；已经有回声认领的记录就不覆盖。
// 和 claimed 不同，不清“等过、放弃了”的标记：随后真正的回声再来时仍算迟到，带着强匹配交给认领回调，插件才能据此撤补发的那份。
// 返回要在锁外调的认领回调（没人放弃过、或没登记回调时为 nil）
func (b *echoBook) replied(now time.Time, window time.Duration, origin, planID string, idx int, note EchoNote) func() {
	id := partID(planID, idx)
	b.mu.Lock()
	b.init()
	b.prune(now)
	if r, ok := b.notes[id]; ok && now.Before(r.until) && !r.note.FromReply {
		b.mu.Unlock()
		return nil // 回声已经认领过（带着图的样子），回包不添新东西
	}
	b.notes[id] = echoRecord{note: note, origin: origin, until: now.Add(window)}
	if ch := b.waiters[id]; ch != nil {
		ch <- note
		delete(b.waiters, id)
	}
	_, late := b.gaveUp[id]
	hook := b.hooks[origin]
	b.mu.Unlock()
	if hook == nil || !late {
		return nil
	}
	return func() { hook(EchoClaimed{PlanID: planID, Idx: idx, Note: note, Late: true}) }
}
