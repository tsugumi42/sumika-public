package channel

// 结果未知的段后来补救上了（自检 S3 outlet.receipt_unknown 只数最后没补救成的，待办 2026-11-13 晚）。
//
// 一段按结果未知收场时出口当场记一次 receiptUnknown，并把段号登记在这里；之后两种补救会把它划掉、记一次 receiptRescued：
//   - 回声认领：原段的回声晚到，被认成确认（ClaimEcho）——它其实发出去了；
//   - 来源说补上了：链接插件等不到回声、按没送到换形式重发，换的那份确认了（AutomationOutlet.Rescued）。
//
// 每段最多划一次（划掉就从表里删），两种补救都来、或同一来源报两遍，只算一次；没登记过的段（回包确认的、别的来源的、
// 重启前的）报上来什么也不做。S3 用 receiptUnknown − receiptRescued。两个都是只增的计数器，不改已有计数的含义。
//
// 表只在内存里：重启前结果未知、重启后才补救的不划（偏向多数，不漏数真没送到的）。超过 rescueWindow 还没补救的段
// 在下次登记时清掉——回声认领只认 5 分钟内的，链接插件换形式几级加起来也远到不了一小时。

import (
	"time"

	"sumika-native/internal/selfcheck"
)

// rescueWindow 是一段结果未知以后还能被划掉的时长
const rescueWindow = time.Hour

type unknownPart struct {
	at     time.Time
	origin string
}

// noteUnknown 登记一段已经按结果未知计过数（outlet_run.go 计数的地方调）
func (o *Outlet) noteUnknown(id, origin string) {
	now := o.clock.Now()
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.unknowns == nil {
		o.unknowns = map[string]unknownPart{}
	}
	for k, u := range o.unknowns {
		if now.Sub(u.at) > rescueWindow {
			delete(o.unknowns, k)
		}
	}
	o.unknowns[id] = unknownPart{at: now, origin: origin}
}

// rescue 把一段从“结果未知、还没补救”里划掉并记一次补救。origin 非空时只划这个来源自己发的段（插件不能替别人的段报补救）
func (o *Outlet) rescue(id, origin string) bool {
	o.mu.Lock()
	u, ok := o.unknowns[id]
	if ok && origin != "" && u.origin != origin {
		ok = false
	}
	if ok {
		delete(o.unknowns, id)
	}
	o.mu.Unlock()
	if ok {
		o.cfg.Selfcheck.Add(selfcheck.OutletReceiptRescued)
	}
	return ok
}

// Rescued 是来源告诉出口：它发的这一段结果未知以后，换了形式重发、确认送到了，这一段不算没补救的无回执。
// 不是它自己发的段、没按结果未知计过数的段什么也不做；报两遍只算一次
func (o *AutomationOutlet) Rescued(planID string, idx int) {
	if o == nil || o.out == nil {
		return
	}
	o.out.rescue(partID(planID, idx), o.origin)
}
