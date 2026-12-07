package selfcheck

import "context"

// receiptUnknown 是 S3 outlet.receipt_unknown：发出去的消息等不到回声，按"结果未知"收场、最后也没补救上的，当天次数达到阈值。
// 补救上的（原段回声晚到被认领、链接插件换形式重发确认了）出口另记 receiptRescued，这里减掉：它们最后送到了，不是真问题
// （2026-11-30～12-04 自检报的 5 次异常多是这种）。跨零点时昨天的未知今天才补救上，差可能比实际少一，最少按 0 算
type receiptUnknown struct{ threshold int64 }

func (receiptUnknown) ID() string   { return "outlet.receipt_unknown" }
func (receiptUnknown) Name() string { return "发送无回执（当天次数）" }
func (c receiptUnknown) Eval(_ context.Context, e *Env) Result {
	n := max(0, e.DayCount(OutletReceiptUnknown)-e.DayCount(OutletReceiptRescued))
	r := Result{State: Ok, Value: n, Threshold: c.threshold}
	if n >= c.threshold {
		r.State = Bad
	}
	return r
}
