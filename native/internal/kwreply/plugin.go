package kwreply

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"sumika-native/internal/channel"
	"sumika-native/internal/channel/types"
)

// Outbox submits delayed keyword replies through a bound AutomationOutlet.
type Outbox interface {
	Submit(ctx context.Context, character string, conv types.Conversation, parts []types.Part, resources []*types.MediaResource) (channel.Held, error)
}

// Options configures the keyword-reply plugin runtime.
type Options struct {
	Store  *Store
	Outlet Outbox
	Admit  func(channel.Stored) bool
	Permit func(channel.Stored, []types.Part) error
	Clock  types.Clock
	Now    func() time.Time
	RandN  func(n int) int
	Logf   func(string, ...any)
	Warnf  func(string, ...any)
}

type pendingKey struct {
	conv string
	seq  int64
}

type cooldownKey struct {
	conv   string
	ruleID string
}

// Plugin listens to stored inbound messages, applies hot-reloaded keyword rules,
// waits a random 1–3s delay (cancellable on recall/shutdown), and submits fixed text replies.
type Plugin struct {
	opt Options

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu       sync.Mutex
	closed   bool
	pending  map[pendingKey]context.CancelFunc
	cooldown map[cooldownKey]time.Time
}

// New constructs a running keyword-reply Plugin.
func New(opt Options) (*Plugin, error) {
	if opt.Store == nil {
		return nil, errors.New("关键词回复插件缺少规则存储")
	}
	if opt.Outlet == nil {
		return nil, errors.New("关键词回复插件缺少自动化出口")
	}
	if opt.Clock == nil {
		opt.Clock = channel.SystemClock{}
	}
	if opt.Now == nil {
		opt.Now = opt.Clock.Now
	}
	if opt.RandN == nil {
		opt.RandN = rand.IntN
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Plugin{
		opt:      opt,
		ctx:      ctx,
		cancel:   cancel,
		pending:  map[pendingKey]context.CancelFunc{},
		cooldown: map[cooldownKey]time.Time{},
	}, nil
}

func (p *Plugin) logf(format string, args ...any) {
	if p.opt.Logf != nil {
		p.opt.Logf(format, args...)
	}
}

func (p *Plugin) warnf(format string, args ...any) {
	if p.opt.Warnf != nil {
		p.opt.Warnf(format, args...)
	}
}

// extractPlainText concatenates text segments from an inbound message.
func extractPlainText(segs []types.Seg) string {
	var b strings.Builder
	for _, s := range segs {
		if s.Kind == types.SegText {
			b.WriteString(s.Text)
		}
	}
	return strings.TrimSpace(b.String())
}

// OnStored evaluates one newly stored inbound message asynchronously without blocking intake.
func (p *Plugin) OnStored(s channel.Stored) {
	if p == nil || p.opt.Admit == nil || !p.opt.Admit(s) {
		return
	}
	text := extractPlainText(s.Inbound.Segs)
	if text == "" {
		return
	}
	snap := p.opt.Store.snapshot()
	convStr := s.Inbound.Conv.String()
	res := snap.match(text, convStr, false, p.opt.RandN)
	if !res.Matched {
		return
	}

	now := p.opt.Now()
	ck := cooldownKey{conv: convStr, ruleID: res.RuleID}
	pk := pendingKey{conv: convStr, seq: s.Seq}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	if res.Cooldown > 0 {
		if until, ok := p.cooldown[ck]; ok && now.Before(until) {
			p.mu.Unlock()
			return
		}
		p.cooldown[ck] = now.Add(time.Duration(res.Cooldown) * time.Second)
	}
	if prev, ok := p.pending[pk]; ok {
		prev()
	}
	jobCtx, jobCancel := context.WithCancel(p.ctx)
	p.pending[pk] = jobCancel
	p.wg.Add(1)
	p.mu.Unlock()

	delay := p.pickDelay(res.DelayMin, res.DelayMax)
	go p.runDelayed(jobCtx, pk, s, res, delay)
}

func (p *Plugin) pickDelay(minMS, maxMS int) time.Duration {
	if maxMS <= minMS {
		if minMS <= 0 {
			return 0
		}
		return time.Duration(minMS) * time.Millisecond
	}
	span := maxMS - minMS + 1
	offset := p.opt.RandN(span)
	if offset < 0 {
		offset = 0
	} else if offset >= span {
		offset = span - 1
	}
	return time.Duration(minMS+offset) * time.Millisecond
}

func (p *Plugin) runDelayed(ctx context.Context, pk pendingKey, s channel.Stored, res MatchResult, delay time.Duration) {
	defer p.wg.Done()
	defer func() {
		p.mu.Lock()
		delete(p.pending, pk)
		p.mu.Unlock()
	}()

	if delay > 0 {
		t := p.opt.Clock.NewTimer(delay)
		defer t.Stop()
		select {
		case <-t.C():
		case <-ctx.Done():
			return
		}
	}
	if ctx.Err() != nil {
		return
	}

	// Re-check live config after delay so disabling a rule or scope immediately cancels pending sends.
	live := p.opt.Store.Get()
	if !live.Allows(s.Inbound.Conv) {
		return
	}
	stillOn := false
	for _, r := range live.Rules {
		if r.ID == res.RuleID && r.Enabled {
			stillOn = true
			break
		}
	}
	if !stillOn {
		return
	}

	parts := []types.Part{{
		Kind:      types.PartMessage,
		SourceSeq: s.Seq,
		Body:      []types.BodySegment{{Kind: types.BodyText, Text: res.ReplyText}},
	}}
	if p.opt.Permit != nil {
		if err := p.opt.Permit(s, parts); err != nil {
			p.logf("关键词回复跳过（规则 %s）：%v", res.RuleID, err)
			return
		}
	}

	if _, err := p.opt.Outlet.Submit(ctx, s.Character, s.Inbound.Conv, parts, nil); err != nil {
		if ctx.Err() == nil {
			p.warnf("关键词回复提交失败（规则 %s，延迟 %v）：%v", res.RuleID, delay, err)
		}
		return
	}
	p.logf("关键词回复已发送（规则 %s，延迟 %v，会话 %s）", res.RuleID, delay, s.Inbound.Conv.String())
}

// Recall cancels any pending delayed reply triggered by a recalled message.
func (p *Plugin) Recall(conv types.Conversation, seq int64) {
	if p == nil || seq <= 0 {
		return
	}
	pk := pendingKey{conv: conv.String(), seq: seq}
	p.mu.Lock()
	cancel := p.pending[pk]
	delete(p.pending, pk)
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Close cancels all pending delayed replies and waits for background goroutines to exit.
func (p *Plugin) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	for k, cancel := range p.pending {
		cancel()
		delete(p.pending, k)
	}
	p.mu.Unlock()
	p.cancel()
	p.wg.Wait()
}
