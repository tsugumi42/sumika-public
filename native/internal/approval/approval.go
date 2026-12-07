// Package approval 提供极简确认卡队列：用于设置修改（settingtool）与桌面确认操作（tools/desktop 的写入剪贴板、打开文件/网址）。
// 仅保留单次确认（once / deny）、等待/过期/取消、持久化回调与订阅分发，不含命令策略或路径规则引擎。
package approval

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"sumika-native/internal/jsstr"
	"sumika-native/internal/kernel"
	"sumika-native/internal/store"
)

// Preview 是确认卡上展示的内容预览（如设置变更对照或将写入剪贴板的文字）。
type Preview struct {
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
}

// Request 是发给主窗口的一张确认卡。
type Request struct {
	Identity     kernel.Invocation `json:"identity"`
	ID           string            `json:"id"`
	Version      uint64            `json:"version,omitempty"` // 同一张卡片的状态版本，接收方只接受更大的版本
	CharacterID  string            `json:"characterId"`
	Conversation string            `json:"conversation,omitempty"`
	ToolCallID   string            `json:"toolCallId"`
	Tool         string            `json:"tool"`
	Title        string            `json:"title"`
	Subject      string            `json:"subject"`
	Preview      *Preview          `json:"preview,omitempty"`
	Why          string            `json:"why,omitempty"`
	Purpose      string            `json:"purpose,omitempty"`
	Notes        []string          `json:"notes,omitempty"`
	Options      []string          `json:"options,omitempty"`
	KindLabel    string            `json:"kindLabel,omitempty"`
	CreatedAt    int64             `json:"createdAt"`
	ExpiresAt    int64             `json:"expiresAt"`
}

// Decision 是主人的回答：approved / denied / expired / cancelled。
type Decision struct {
	Kind   string
	Reason string
}

// Approvals 管所有还在等的确认卡。
type Approvals struct {
	Now        func() time.Time
	OnRequest  []func(Request)
	OnResolved []func(Request, Decision)
	Persist    func(Request, *Decision) error
	Logf       func(format string, args ...any)
	Errorf     func(format string, args ...any)
	Report     func(title, body string)

	mu          sync.Mutex
	pending     map[string]*pend
	active      map[*pend]struct{}
	closing     bool
	records     map[string]State
	finished    []string
	subscribers []*subscription
	requests    int
	resolved    int
	nextSeq     uint64
}

type pend struct {
	req       Request
	done      chan struct{}
	persisted chan struct{}
	stopped   chan struct{}
	expired   chan struct{}
	notified  <-chan struct{}
	result    Decision
	delivered Decision
	stop      Decision
	timer     *time.Timer
}

// NewApprovals 创建一个确认卡队列。
func NewApprovals() *Approvals {
	return &Approvals{pending: map[string]*pend{}, Now: time.Now}
}

func (a *Approvals) logf(format string, args ...any) {
	if a.Logf != nil {
		a.Logf(format, args...)
		return
	}
	log.Printf(format, args...)
}

func (a *Approvals) errorf(format string, args ...any) {
	if a.Errorf != nil {
		a.Errorf(format, args...)
		return
	}
	a.logf(format, args...)
}

func (a *Approvals) report(title, body string) {
	if a.Report != nil {
		a.Report(title, body)
	}
}

// Ask 先记等待再发卡，结局写成后才放行。取消和到期最多等 250 毫秒收尾。
func (a *Approvals) Ask(ctx context.Context, req Request) (result Decision) {
	req.Version = 1
	a.mu.Lock()
	if a.closing {
		a.mu.Unlock()
		return Decision{Kind: "cancelled", Reason: "审批已经关闭"}
	}
	if a.pending == nil {
		a.pending = map[string]*pend{}
	}
	if req.ID == "" {
		a.nextSeq++
		req.ID = fmt.Sprintf("ap-%d", a.nextSeq)
	}
	p := &pend{
		req:       req,
		done:      make(chan struct{}),
		persisted: make(chan struct{}),
		stopped:   make(chan struct{}),
		expired:   make(chan struct{}),
	}
	a.registerCallbacks()
	if a.active == nil {
		a.active = map[*pend]struct{}{}
	}
	a.active[p] = struct{}{}
	d := time.Duration(req.ExpiresAt-req.CreatedAt) * time.Millisecond
	if d <= 0 {
		d = 10 * time.Minute
	}
	p.timer = time.AfterFunc(d, func() { a.settle(req.ID, "expired", "") })
	a.pending[req.ID] = p
	a.mu.Unlock()

	stop := context.AfterFunc(ctx, func() { a.settle(req.ID, "cancelled", "") })
	defer stop()
	go a.persistAndNotify(p)

	defer func() {
		select {
		case <-p.persisted:
			result = p.delivered
		default:
		}
	}()

	waitStop := Decision{}
	select {
	case <-p.persisted:
	case <-p.stopped:
		waitStop = p.stop
	case <-ctx.Done():
		a.settle(req.ID, "cancelled", "")
		waitStop = Decision{Kind: "cancelled"}
	case <-p.expired:
		waitStop = Decision{Kind: "expired"}
	}
	grace := time.NewTimer(approvalNotifyLimit)
	defer grace.Stop()
	if waitStop.Kind != "" {
		select {
		case <-p.persisted:
		case <-grace.C:
			return waitStop
		}
	}
	select {
	case <-ctx.Done():
		return Decision{Kind: "cancelled"}
	case <-p.expired:
		return Decision{Kind: "expired"}
	case <-p.notified:
	case <-grace.C:
	}
	if waitStop.Kind != "" {
		return waitStop
	}
	if ctx.Err() != nil {
		return Decision{Kind: "cancelled"}
	}
	select {
	case <-p.expired:
		return Decision{Kind: "expired"}
	default:
		return p.delivered
	}
}

func (a *Approvals) persistAndNotify(p *pend) {
	defer func() {
		p.timer.Stop()
		a.mu.Lock()
		delete(a.active, p)
		close(p.persisted)
		a.mu.Unlock()
	}()
	var persistErr error
	if a.Persist != nil {
		persistErr = a.Persist(p.req, nil)
	}
	if persistErr != nil {
		a.errorf("记录等待确认 %s 失败，确认卡没发出，按拒绝处理：%v", p.req.ID, persistErr)
		a.report("确认没能建立", "要等你确认的操作因为记录写不进库，确认卡没发出来，这一步按拒绝处理、没有执行。")
		a.settle(p.req.ID, "denied", "记录等待确认失败："+persistErr.Error())
	} else {
		a.publish(State{Request: p.req})
	}
	<-p.done
	d := p.result
	if persistErr != nil {
		d = Decision{Kind: "denied", Reason: "记录确认失败：" + persistErr.Error()}
	}
	req := p.req
	req.Version++
	if a.Persist != nil {
		if err := a.Persist(req, &d); err != nil {
			persistErr = err
		}
	}
	if persistErr != nil {
		a.errorf("记录确认 %s 失败：%v", req.ID, persistErr)
		if p.result.Kind == "approved" {
			a.report("你的允许没有生效", "确认结果写不进库，这次已按拒绝处理、操作没有执行。")
		}
		d = Decision{Kind: "denied", Reason: "记录确认失败：" + persistErr.Error()}
	}
	p.delivered = d
	p.notified = a.publish(State{Request: req, Decision: &d})
}

// Decide 处理主人的回答：仅认 once 与 deny；找不到（已超时、取消或已回答）返回 false。
func (a *Approvals) Decide(id, choice, reason string) (bool, error) {
	decision, said := "", ""
	switch choice {
	case "once":
		decision = "approved"
	case "deny":
		decision = "denied"
		said = store.JSSlice(jsstr.Trim(reason), 200)
	default:
		return false, fmt.Errorf("不认识的审批选择：%q", choice)
	}
	a.mu.Lock()
	p := a.pending[id]
	if p == nil {
		a.mu.Unlock()
		return false, nil
	}
	delete(a.pending, id)
	a.finish(p, decision, said)
	a.mu.Unlock()
	return true, nil
}

// Pending 是还在等的卡片。
func (a *Approvals) Pending() []Request {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]Request, 0, len(a.pending))
	for _, p := range a.pending {
		out = append(out, p.req)
	}
	return out
}

// Cancel 只取消这一张；找不到返回 false。
func (a *Approvals) Cancel(id string) bool { return a.settle(id, "cancelled", "") }

// CancelAll 取消全部等待中的确认卡。
func (a *Approvals) CancelAll() {
	a.mu.Lock()
	ids := make([]string, 0, len(a.pending))
	for id := range a.pending {
		ids = append(ids, id)
	}
	a.mu.Unlock()
	for _, id := range ids {
		a.settle(id, "cancelled", "")
	}
}

func (a *Approvals) settle(id, decision, reason string) bool {
	a.mu.Lock()
	p := a.pending[id]
	if p == nil {
		a.mu.Unlock()
		return false
	}
	delete(a.pending, id)
	a.finish(p, decision, reason)
	a.mu.Unlock()
	return true
}

func (a *Approvals) finish(p *pend, decision, reason string) {
	p.result = Decision{Kind: decision, Reason: reason}
	if decision == "expired" {
		close(p.expired)
	}
	if decision == "cancelled" || decision == "expired" {
		p.stop = p.result
		close(p.stopped)
	}
	close(p.done)
}

const approvalNotifyLimit = 250 * time.Millisecond

// Drain 关闭新确认，取消等待，并在关库前等持久化收尾。
func (a *Approvals) Drain(ctx context.Context) (int, error) {
	a.mu.Lock()
	a.closing = true
	a.mu.Unlock()
	a.CancelAll()
	for {
		a.mu.Lock()
		remaining := len(a.active)
		var next <-chan struct{}
		for p := range a.active {
			next = p.persisted
			break
		}
		a.mu.Unlock()
		if remaining == 0 {
			return 0, nil
		}
		select {
		case <-next:
		case <-ctx.Done():
			a.mu.Lock()
			remaining = len(a.active)
			a.mu.Unlock()
			if remaining == 0 {
				return 0, nil
			}
			return remaining, ctx.Err()
		}
	}
}
