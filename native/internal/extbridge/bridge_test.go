package extbridge

import (
	"path/filepath"
	"testing"
	"time"

	"sumika-native/internal/channel/types"
)

func TestDefaultConfigIsClosedByDefault(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Enabled {
		t.Fatal("default config must be disabled")
	}
	conv := types.Conversation{Channel: "qq", Scene: types.SceneGroup, ID: "10001"}
	if cfg.Allows(conv) {
		t.Fatal("default config must deny all conversations")
	}
}

func TestNormalizeAndAllows(t *testing.T) {
	if _, err := NormalizeAndValidate(Config{
		Enabled:       true,
		ScopeMode:     ScopeWhitelist,
		Conversations: []string{"qq:group:notanumber"},
	}); err == nil {
		t.Fatal("expected invalid conversation id error")
	}

	cfg, err := NormalizeAndValidate(Config{
		Enabled:       true,
		ScopeMode:     ScopeWhitelist,
		Conversations: []string{"qq:group:10001", "qq:group:10001"},
		CooldownSec:   300,
		MinGapSec:     5,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cfg.Conversations) != 1 {
		t.Fatalf("expected deduplicated whitelist, got %v", cfg.Conversations)
	}
	if !cfg.Allows(types.Conversation{Channel: "qq", Scene: types.SceneGroup, ID: "10001"}) {
		t.Fatal("expected whitelisted group allowed")
	}
	if cfg.Allows(types.Conversation{Channel: "qq", Scene: types.SceneGroup, ID: "10002"}) {
		t.Fatal("expected non-whitelisted group denied")
	}
	if cfg.Allows(types.Conversation{Channel: "console", Scene: types.ScenePrivate, ID: "owner"}) {
		t.Fatal("expected non-qq channel denied")
	}
}

func TestStorePersistenceAndRateDedupe(t *testing.T) {
	fp := filepath.Join(t.TempDir(), "ext-bridge.json")
	st, err := NewStore(fp)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	saved, err := st.Save(Config{
		Enabled:       true,
		ScopeMode:     ScopeWhitelist,
		Conversations: []string{"qq:group:10001"},
		CooldownSec:   60,
		MinGapSec:     5,
		MaxTextRunes:  500,
	})
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if !saved.Enabled || len(saved.Conversations) != 1 {
		t.Fatalf("unexpected saved config: %+v", saved)
	}

	reloaded, err := NewStore(fp)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if !reloaded.Get().Enabled {
		t.Fatal("expected reloaded enabled=true")
	}

	t0 := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	if err := reloaded.CheckAndReserve("qq:group:10001", "sha-abc", t0); err != nil {
		t.Fatalf("first reserve failed: %v", err)
	}
	if err := reloaded.CheckAndReserve("qq:group:10001", "sha-def", t0.Add(2*time.Second)); err == nil {
		t.Fatal("expected minGapSec rate limit rejection")
	}
	if err := reloaded.CheckAndReserve("qq:group:10001", "sha-abc", t0.Add(10*time.Second)); err == nil {
		t.Fatal("expected dedupe cooldown rejection")
	}
	if err := reloaded.CheckAndReserve("qq:group:10001", "sha-def", t0.Add(10*time.Second)); err != nil {
		t.Fatalf("expected different dedupeKey after minGap to succeed: %v", err)
	}
	if err := reloaded.CheckAndReserve("qq:group:10001", "sha-abc", t0.Add(65*time.Second)); err != nil {
		t.Fatalf("expected same dedupeKey after cooldown to succeed: %v", err)
	}
}
