package snowluma

import (
	"encoding/json"
	"time"

	"sumika-native/internal/channel/types"
)

// 迟到的发送回包（规格-链接发送改版 B17，ADR-400）。
//
// 一次发送写出去以后，回包等满时限（callTimeout 加放宽量）没到，回执按“写出以后没有回包”的结果未知交出去，
// 等待项随之删掉；以前回包随后才到时就对不上 echo，只记一行“对不上的 action 回包丢掉了”。
// 2026-11-30～12-04 日志里这一行出现 12 次，几乎都紧跟在“写出以后没有回包”后面 3～4 秒：带图的发送上传慢，
// 回包其实在路上，被丢掉以后链接插件只能靠回声判断，回声又在 4～8 秒后才到，插件已经按没送到补发，群里两份。
//
// 现在超时的发送不直接忘掉：echo 连同段号、段类型、开始时刻再记 lateReplyWindow，回包到了照正常回包分类，
// 写一行日志（几毫秒、什么结果），交给登记的回调（出口）；过了窗口、或根本不是超时留下的，仍按对不上丢掉。
// 只管“写出以后等回包超时”这一种：取消、断线、没写出去的都不记进迟到表（断线后旧连接上不会再有回包）。
//
// 另有一类噪声（2026-11-24～12-07 日志 13/24 次“对不上的 action 回包丢掉了”）：回声先于回包到达时，
// 出口提前返回 callWoken 并取消 Send ctx（context.Canceled），几十毫秒后协议端正常的 OK 回包到达。
// 这类 echo 单独记进短 TTL 的已取消静默表（canceledReplyWindow），仅静默忽略随后到达的正常 OK 回包，不进 lateHook、不刷 WARN。

const (
	// lateReplyWindow 是超时的发送还认回包的时长。出口的回声窗口是 5 分钟，回包再晚也不会晚过回声太多；
	// 2 分钟足够覆盖日志里见过的最晚一次（超时后 4 秒左右），又不会让表无限长
	lateReplyWindow = 2 * time.Minute
	lateBookMax     = 64
	// canceledReplyWindow 是发送被取消后静默忽略正常 OK 回包的时长。
	canceledReplyWindow = 30 * time.Second
	canceledBookMax     = 64
)

// lateCall 是一次等回包超时的发送
type lateCall struct {
	partID string
	kind   string
	start  time.Time
	until  time.Time
}

// OnLateReceipt 登记迟到回包的回调（types.LateReceiptSource）
func (a *Adapter) OnLateReceipt(fn func(types.LateReceipt)) {
	a.mu.Lock()
	a.lateHook = fn
	a.mu.Unlock()
}

// keepLateLocked 把一次超时的发送记下（调用方持有 a.mu）。顺手清过期的；满了丢最早的
func (a *Adapter) keepLateLocked(echo string, lc lateCall, now time.Time) {
	if a.late == nil {
		a.late = map[string]lateCall{}
	}
	for k, v := range a.late {
		if !now.Before(v.until) {
			delete(a.late, k)
		}
	}
	if len(a.late) >= lateBookMax {
		var oldest string
		for k, v := range a.late {
			if oldest == "" || v.start.Before(a.late[oldest].start) {
				oldest = k
			}
		}
		delete(a.late, oldest)
	}
	lc.until = now.Add(lateReplyWindow)
	a.late[echo] = lc
}

// takeLateLocked 取走 echo 对应的超时发送（调用方持有 a.mu）；没有或过了窗口返回 false
func (a *Adapter) takeLateLocked(echo string, now time.Time) (lateCall, bool) {
	lc, ok := a.late[echo]
	if !ok {
		return lateCall{}, false
	}
	delete(a.late, echo)
	return lc, now.Before(lc.until)
}

// keepCanceledLocked 把一次因 context.Canceled 提前结束等待的已写出发送 echo 记进短 TTL 静默表（调用方持有 a.mu）。
func (a *Adapter) keepCanceledLocked(echo string, now time.Time) {
	if a.canceled == nil {
		a.canceled = map[string]time.Time{}
	}
	for k, until := range a.canceled {
		if !now.Before(until) {
			delete(a.canceled, k)
		}
	}
	if len(a.canceled) >= canceledBookMax {
		var oldest string
		for k, until := range a.canceled {
			if oldest == "" || until.Before(a.canceled[oldest]) {
				oldest = k
			}
		}
		delete(a.canceled, oldest)
	}
	a.canceled[echo] = now.Add(canceledReplyWindow)
}

// takeCanceledLocked 取走 echo 对应的已取消记录（调用方持有 a.mu）；只消费一次，过了窗口返回 false。
func (a *Adapter) takeCanceledLocked(echo string, now time.Time) bool {
	until, ok := a.canceled[echo]
	if !ok {
		return false
	}
	delete(a.canceled, echo)
	return now.Before(until)
}

// isOKReply 说一帧 action 回包是不是正常的成功回包（非 failed 且 retcode 为 0）。
func isOKReply(frame []byte) bool {
	var o object
	if json.Unmarshal(frame, &o) != nil || o == nil {
		return false
	}
	return str(o, "status") != "failed" && string(o["retcode"]) == "0"
}

// lateReply 处理一个认出来的迟到回包：分类、记日志、交回调（不持锁调用）
func (a *Adapter) lateReply(lc lateCall, frame []byte, hook func(types.LateReceipt)) {
	now := a.now()
	r := classifyReply(lc.partID, lc.kind, frame, now)
	after := now.Sub(lc.start)
	switch r.Status {
	case types.ReceiptConfirmed:
		a.logf("发送回包迟到了 %d 毫秒（之前已按“写出以后没有回包”交了结果未知）：协议端确认已发出", after.Milliseconds())
	case types.ReceiptFailed:
		a.logf("发送回包迟到了 %d 毫秒（之前已按“写出以后没有回包”交了结果未知）：协议端说没发出去（%s）", after.Milliseconds(), r.Err)
	default:
		a.logf("发送回包迟到了 %d 毫秒（之前已按“写出以后没有回包”交了结果未知）：仍不能确认（%s）", after.Milliseconds(), r.Err)
	}
	if hook != nil {
		// 另起协程交：回调要拿出口的认领锁、读库、写插件日志，不能卡住收帧（复核问题 5）。
		// 晚交一点不要紧：随后的回声若先被认领，出口看到段已确认就不再处理这个回包
		go hook(types.LateReceipt{Receipt: r, After: after})
	}
}
