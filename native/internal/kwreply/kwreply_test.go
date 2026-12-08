package kwreply

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"sumika-native/internal/channel"
	"sumika-native/internal/channel/types"
)

type fakeTimer struct {
	ch chan time.Time
}

func (t *fakeTimer) C() <-chan time.Time { return t.ch }
func (t *fakeTimer) Stop() bool          { return true }

type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	delays  []time.Duration
	timers  []*fakeTimer
	created chan struct{}
}

func newFakeClock(start time.Time) *fakeClock {
	return &fakeClock{now: start, created: make(chan struct{}, 16)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) NewTimer(d time.Duration) types.Timer {
	t := &fakeTimer{ch: make(chan time.Time, 1)}
	c.mu.Lock()
	c.delays = append(c.delays, d)
	c.timers = append(c.timers, t)
	c.mu.Unlock()
	select {
	case c.created <- struct{}{}:
	default:
	}
	return t
}

func (c *fakeClock) fireAll() {
	c.mu.Lock()
	ts := append([]*fakeTimer(nil), c.timers...)
	now := c.now
	c.timers = nil
	c.mu.Unlock()
	for _, t := range ts {
		select {
		case t.ch <- now:
		default:
		}
	}
}

type sentCall struct {
	character string
	conv      types.Conversation
	text      string
	sourceSeq int64
}

type fakeOutbox struct {
	mu    sync.Mutex
	calls []sentCall
	done  chan struct{}
}

func (f *fakeOutbox) Submit(_ context.Context, character string, conv types.Conversation, parts []types.Part, _ []*types.MediaResource) (channel.Held, error) {
	f.mu.Lock()
	text := ""
	var seq int64
	if len(parts) > 0 {
		seq = parts[0].SourceSeq
		if len(parts[0].Body) > 0 {
			text = parts[0].Body[0].Text
		}
	}
	f.calls = append(f.calls, sentCall{character: character, conv: conv, text: text, sourceSeq: seq})
	f.mu.Unlock()
	select {
	case f.done <- struct{}{}:
	default:
	}
	return channel.Held{}, nil
}

func sampleStored(conv string, seq int64, actorKind, origin, text string) channel.Stored {
	c, _ := types.ParseConversation(conv)
	return channel.Stored{
		Seq:       seq,
		Character: "sumika",
		Origin:    origin,
		Actor:     channel.Actor{Kind: actorKind, ID: "10086"},
		Inbound: types.Inbound{
			Kind:       types.InboundMessage,
			Conv:       c,
			Account:    "20001",
			PlatformID: "9001",
			Segs:       []types.Seg{{Kind: types.SegText, Text: text}},
		},
	}
}

func TestMatcherTypesAndValidation(t *testing.T) {
	cfg := Config{
		Enabled:       true,
		ScopeMode:     ScopeAll,
		Conversations: []string{},
		Rules: []Rule{
			{
				ID:         "r-contains",
				Enabled:    true,
				MatchType:  MatchContains,
				Keywords:   []string{"吃什么"},
				ReplyType:  ReplyText,
				Reply:      "是啊 吃什么",
				DelayMinMS: 1000,
				DelayMaxMS: 3000,
			},
			{
				ID:         "r-exact",
				Enabled:    true,
				MatchType:  MatchExact,
				Keywords:   []string{"早安"},
				ReplyType:  ReplyRandom,
				Replies:    []string{"早呀", "早上好"},
				DelayMinMS: 1000,
				DelayMaxMS: 2000,
			},
			{
				ID:         "r-regex",
				Enabled:    true,
				MatchType:  MatchRegex,
				Keywords:   []string{`^抽卡\s*\d+连$`},
				ReplyType:  ReplyText,
				Reply:      "祝欧！",
				DelayMinMS: 1000,
				DelayMaxMS: 3000,
			},
		},
	}
	valid, err := NormalizeAndValidate(cfg)
	if err != nil {
		t.Fatalf("NormalizeAndValidate failed: %v", err)
	}

	m1 := TestMatch(valid, "中午吃什么呀", "qq:group:10001", func(int) int { return 0 })
	if !m1.Matched || m1.RuleID != "r-contains" || m1.ReplyText != "是啊 吃什么" {
		t.Fatalf("contains mismatch: %+v", m1)
	}

	m2 := TestMatch(valid, "早安", "qq:group:10001", func(int) int { return 1 })
	if !m2.Matched || m2.RuleID != "r-exact" || m2.ReplyText != "早上好" {
		t.Fatalf("exact/random mismatch: %+v", m2)
	}
	if m2b := TestMatch(valid, "早安呀", "qq:group:10001", nil); m2b.Matched {
		t.Fatalf("exact should not match substring: %+v", m2b)
	}

	m3 := TestMatch(valid, "抽卡 10连", "qq:group:10001", nil)
	if !m3.Matched || m3.RuleID != "r-regex" || m3.ReplyText != "祝欧！" {
		t.Fatalf("regex mismatch: %+v", m3)
	}

	// Bad regex rejected.
	bad := valid.Clone()
	bad.Rules = append(bad.Rules, Rule{
		ID:        "bad-re",
		Enabled:   true,
		MatchType: MatchRegex,
		Keywords:  []string{"[unclosed"},
		ReplyType: ReplyText,
		Reply:     "x",
	})
	if _, err := NormalizeAndValidate(bad); err == nil {
		t.Fatal("expected invalid regex error")
	}
}

func TestStorePersistAndReload(t *testing.T) {
	fp := filepath.Join(t.TempDir(), "plugins", "keyword-reply.json")
	st, err := NewStore(fp)
	if err != nil {
		t.Fatal(err)
	}
	cfg := st.Get()
	if len(cfg.Rules) != 1 || cfg.Rules[0].Keywords[0] != "吃什么" || cfg.Rules[0].Reply != "是啊 吃什么" {
		t.Fatalf("unexpected default config: %+v", cfg)
	}
	cfg.Conversations = []string{"qq:group:10001"}
	if _, err := st.Save(cfg); err != nil {
		t.Fatal(err)
	}
	st2, err := NewStore(fp)
	if err != nil {
		t.Fatal(err)
	}
	got := st2.Get()
	if len(got.Conversations) != 1 || got.Conversations[0] != "qq:group:10001" {
		t.Fatalf("reloaded conversations mismatch: %+v", got)
	}
}

func TestPluginDelayedSendRecallCooldownAndAntiLoop(t *testing.T) {
	st, err := NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.Conversations = []string{"qq:group:10001"}
	if _, err := st.Save(cfg); err != nil {
		t.Fatal(err)
	}

	clk := newFakeClock(time.Date(2026, 12, 8, 18, 30, 0, 0, time.UTC))
	out := &fakeOutbox{done: make(chan struct{}, 4)}
	p, err := New(Options{
		Store:  st,
		Outlet: out,
		Clock:  clk,
		Now:    clk.Now,
		RandN:  func(n int) int { return 750 % n }, // 1000 + 750 = 1750ms
		Admit: func(s channel.Stored) bool {
			return s.Actor.Kind == channel.ActorHuman || s.Actor.Kind == channel.ActorOwner
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	// 1. Self/character message ("是啊 吃什么") MUST NOT trigger loop.
	p.OnStored(sampleStored("qq:group:10001", 1, channel.ActorCharacter, types.OriginCharacter, "是啊 吃什么"))
	select {
	case <-clk.created:
		t.Fatal("self message should not trigger keyword reply")
	default:
	}

	// 2. Unlisted group blocked by whitelist.
	p.OnStored(sampleStored("qq:group:99999", 2, channel.ActorHuman, channel.OriginPeer, "晚上吃什么"))
	select {
	case <-clk.created:
		t.Fatal("non-whitelisted group should not trigger")
	default:
	}

	// 3. Whitelisted group triggers delayed reply with 1750ms delay.
	p.OnStored(sampleStored("qq:group:10001", 3, channel.ActorHuman, channel.OriginPeer, "今晚吃什么"))
	<-clk.created
	clk.mu.Lock()
	gotDelay := clk.delays[0]
	clk.mu.Unlock()
	if gotDelay != 1750*time.Millisecond {
		t.Fatalf("delay = %v, want 1750ms", gotDelay)
	}

	// 4. Cooldown blocks immediate second trigger in same group.
	p.OnStored(sampleStored("qq:group:10001", 4, channel.ActorHuman, channel.OriginPeer, "吃什么好呢"))
	select {
	case <-clk.created:
		t.Fatal("cooldown should suppress second trigger")
	default:
	}

	clk.fireAll()
	<-out.done
	out.mu.Lock()
	if len(out.calls) != 1 || out.calls[0].text != "是啊 吃什么" || out.calls[0].sourceSeq != 3 {
		t.Fatalf("unexpected sent calls: %+v", out.calls)
	}
	out.mu.Unlock()

	// 5. Recall during delay cancels send cleanly.
	clk.mu.Lock()
	clk.now = clk.now.Add(20 * time.Second)
	clk.mu.Unlock()
	conv, _ := types.ParseConversation("qq:group:10001")
	p.OnStored(sampleStored("qq:group:10001", 5, channel.ActorHuman, channel.OriginPeer, "吃什么"))
	<-clk.created
	p.Recall(conv, 5)
	clk.fireAll()
	time.Sleep(30 * time.Millisecond)
	out.mu.Lock()
	if len(out.calls) != 1 {
		t.Fatalf("recalled message should not send, calls=%+v", out.calls)
	}
	out.mu.Unlock()
}
