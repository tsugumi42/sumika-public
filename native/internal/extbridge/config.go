package extbridge

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"sumika-native/internal/channel/types"
)

const (
	ID     = "ext-bridge"
	Origin = "automation:" + ID

	ScopeWhitelist = "whitelist"
	ScopeBlacklist = "blacklist"
	ScopeAll       = "all"

	DefaultCooldownSec  = 600
	DefaultMinGapSec    = 5
	DefaultMaxTextRunes = 1000
)

// Config controls which external local tools may trigger guarded QQ replies.
// Safe closed by default: Enabled=false with an empty whitelist.
type Config struct {
	Enabled       bool     `json:"enabled"`
	ScopeMode     string   `json:"scopeMode"`
	Conversations []string `json:"conversations"`
	CooldownSec   int      `json:"cooldownSec"`
	MinGapSec     int      `json:"minGapSec"`
	MaxTextRunes  int      `json:"maxTextRunes"`
}

// ReplyRequest describes a single external tool request to reply in a QQ conversation.
type ReplyRequest struct {
	Conversation string `json:"conversation"`
	Text         string `json:"text"`
	SourceSeq    int64  `json:"sourceSeq,omitempty"`
	QuoteEventID string `json:"quoteEventId,omitempty"`
	DedupeKey    string `json:"dedupeKey,omitempty"`
	Source       string `json:"source,omitempty"`
}

// ReplyResult summarizes an accepted external reply submission.
type ReplyResult struct {
	Accepted     bool   `json:"accepted"`
	Conversation string `json:"conversation"`
	SourceSeq    int64  `json:"sourceSeq,omitempty"`
	Quoted       bool   `json:"quoted"`
	DedupeKey    string `json:"dedupeKey,omitempty"`
}

// DefaultConfig returns the safe closed-by-default external bridge configuration.
func DefaultConfig() Config {
	return Config{
		Enabled:       false,
		ScopeMode:     ScopeWhitelist,
		Conversations: []string{},
		CooldownSec:   DefaultCooldownSec,
		MinGapSec:     DefaultMinGapSec,
		MaxTextRunes:  DefaultMaxTextRunes,
	}
}

// IsValidQQConversation reports whether raw is a canonical qq:group:<digits> or qq:private:<digits> key.
func IsValidQQConversation(raw string) bool {
	s := strings.TrimSpace(raw)
	var rest string
	switch {
	case strings.HasPrefix(s, "qq:group:"):
		rest = strings.TrimPrefix(s, "qq:group:")
	case strings.HasPrefix(s, "qq:private:"):
		rest = strings.TrimPrefix(s, "qq:private:")
	default:
		return false
	}
	if rest == "" || len(rest) > 24 {
		return false
	}
	for _, r := range rest {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// NormalizeAndValidate canonicalizes cfg and rejects unsafe or invalid values.
func NormalizeAndValidate(cfg Config) (Config, error) {
	mode := strings.ToLower(strings.TrimSpace(cfg.ScopeMode))
	if mode == "" {
		mode = ScopeWhitelist
	}
	switch mode {
	case ScopeWhitelist, ScopeBlacklist, ScopeAll:
	default:
		return Config{}, fmt.Errorf("无效的作用范围模式：%q", cfg.ScopeMode)
	}
	cfg.ScopeMode = mode

	seen := make(map[string]bool, len(cfg.Conversations))
	clean := make([]string, 0, len(cfg.Conversations))
	for _, raw := range cfg.Conversations {
		c := strings.TrimSpace(raw)
		if c == "" {
			continue
		}
		if !IsValidQQConversation(c) {
			return Config{}, fmt.Errorf("无效的 QQ 会话标识：%q", raw)
		}
		if !seen[c] {
			seen[c] = true
			clean = append(clean, c)
		}
	}
	cfg.Conversations = clean

	if cfg.CooldownSec < 0 || cfg.CooldownSec > 86400 {
		return Config{}, errors.New("去重冷却秒数必须在 0–86400 之间")
	}
	if cfg.MinGapSec <= 0 {
		cfg.MinGapSec = DefaultMinGapSec
	}
	if cfg.MinGapSec > 3600 {
		return Config{}, errors.New("同会话最小发送间隔必须在 1–3600 秒之间")
	}
	if cfg.MaxTextRunes <= 0 {
		cfg.MaxTextRunes = DefaultMaxTextRunes
	}
	if cfg.MaxTextRunes < 50 || cfg.MaxTextRunes > 2000 {
		return Config{}, errors.New("最大回复字符数必须在 50–2000 之间")
	}
	return cfg, nil
}

// Allows reports whether external replies are allowed in conv under cfg.
func (cfg Config) Allows(conv types.Conversation) bool {
	if !cfg.Enabled {
		return false
	}
	if conv.Channel != "qq" {
		return false
	}
	key := conv.String()
	inList := false
	for _, c := range cfg.Conversations {
		if c == key {
			inList = true
			break
		}
	}
	switch cfg.ScopeMode {
	case ScopeAll:
		return true
	case ScopeBlacklist:
		return !inList
	default:
		return inList
	}
}
