// Package kwreply implements an extensible keyword auto-reply automation plugin.
// Matched messages wait a configurable random delay (default 1–3 seconds) before sending
// fixed or randomly selected text replies through a dedicated AutomationOutlet.
package kwreply

import (
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"sumika-native/internal/channel/types"
	"sumika-native/internal/config"
)

const (
	// ID is the automation identifier bound on channel.Outlet.
	ID = "keyword-reply"
	// Origin is the full outlet origin string ("automation:keyword-reply").
	Origin = types.OriginAutomationPrefix + ID

	ScopeWhitelist = "whitelist"
	ScopeBlacklist = "blacklist"
	ScopeAll       = "all"

	DefaultDelayMinMS  = 1000
	DefaultDelayMaxMS  = 3000
	MaxDelayMS         = 30000
	DefaultCooldownSec = 15
	MaxCooldownSec     = 86400
	maxRules           = 200
	maxKeywordsPerRule = 50
	maxRepliesPerRule  = 30
	maxKeywordRunes    = 256
	maxReplyRunes      = 2000
)

// MatchType defines how an incoming message text is matched against a rule's keywords.
type MatchType string

const (
	MatchContains MatchType = "contains"
	MatchExact    MatchType = "exact"
	MatchPrefix   MatchType = "prefix"
	MatchSuffix   MatchType = "suffix"
	MatchRegex    MatchType = "regex"
)

// ReplyType defines how a matched rule produces its outbound reply.
type ReplyType string

const (
	ReplyText   ReplyType = "text"
	ReplyRandom ReplyType = "random"
)

// Rule configures one keyword-reply entry.
type Rule struct {
	ID            string    `json:"id"`
	Name          string    `json:"name,omitempty"`
	Enabled       bool      `json:"enabled"`
	MatchType     MatchType `json:"matchType"`
	Keywords      []string  `json:"keywords"`
	CaseSensitive bool      `json:"caseSensitive,omitempty"`
	ReplyType     ReplyType `json:"replyType"`
	Reply         string    `json:"reply"`
	Replies       []string  `json:"replies,omitempty"`
	DelayMinMS    int       `json:"delayMinMs"`
	DelayMaxMS    int       `json:"delayMaxMs"`
	CooldownSec   int       `json:"cooldownSec"`
	Conversations []string  `json:"conversations,omitempty"`
}

// Config is the persisted configuration for the keyword-reply plugin.
type Config struct {
	Enabled       bool     `json:"enabled"`
	ScopeMode     string   `json:"scopeMode"`
	Conversations []string `json:"conversations"`
	Rules         []Rule   `json:"rules"`
}

// DefaultConfig returns the initial safe default configuration with one example rule.
// ScopeMode defaults to whitelist so no unapproved QQ group receives unexpected replies.
func DefaultConfig() Config {
	return Config{
		Enabled:       true,
		ScopeMode:     ScopeWhitelist,
		Conversations: []string{},
		Rules: []Rule{
			{
				ID:          "eat-what",
				Name:        "吃什么附和",
				Enabled:     true,
				MatchType:   MatchContains,
				Keywords:    []string{"吃什么"},
				ReplyType:   ReplyText,
				Reply:       "是啊 吃什么",
				DelayMinMS:  DefaultDelayMinMS,
				DelayMaxMS:  DefaultDelayMaxMS,
				CooldownSec: DefaultCooldownSec,
			},
		},
	}
}

// Clone returns a deep copy of Config.
func (c Config) Clone() Config {
	out := Config{
		Enabled:       c.Enabled,
		ScopeMode:     c.ScopeMode,
		Conversations: slices.Clone(c.Conversations),
		Rules:         make([]Rule, len(c.Rules)),
	}
	if out.Conversations == nil {
		out.Conversations = []string{}
	}
	for i, r := range c.Rules {
		r.Keywords = slices.Clone(r.Keywords)
		r.Replies = slices.Clone(r.Replies)
		r.Conversations = slices.Clone(r.Conversations)
		out.Rules[i] = r
	}
	return out
}

// Allows reports whether the global scope permits replying in conv.
func (c Config) Allows(conv types.Conversation) bool {
	if !c.Enabled || !config.ValidLinkConversation(conv.String()) {
		return false
	}
	switch c.ScopeMode {
	case ScopeAll:
		return true
	case ScopeBlacklist:
		return !slices.Contains(c.Conversations, conv.String())
	default:
		return slices.Contains(c.Conversations, conv.String())
	}
}

func hasDisallowedControl(s string, allowNewline bool) bool {
	for _, r := range s {
		if allowNewline && (r == '\n' || r == '\r' || r == '\t') {
			continue
		}
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func cleanConversations(in []string, field string) ([]string, error) {
	if len(in) == 0 {
		return []string{}, nil
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, raw := range in {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if !config.ValidLinkConversation(id) {
			return nil, fmt.Errorf("%s 包含非法会话 ID：%q", field, id)
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

// NormalizeAndValidate cleans and validates a Config before saving or applying.
func NormalizeAndValidate(in Config) (Config, error) {
	out := in.Clone()
	if out.ScopeMode == "" {
		out.ScopeMode = ScopeWhitelist
	}
	if out.ScopeMode != ScopeWhitelist && out.ScopeMode != ScopeBlacklist && out.ScopeMode != ScopeAll {
		return Config{}, fmt.Errorf("生效范围模式只能为 whitelist / blacklist / all，收到 %q", out.ScopeMode)
	}
	convs, err := cleanConversations(out.Conversations, "全局会话名单")
	if err != nil {
		return Config{}, err
	}
	out.Conversations = convs

	if len(out.Rules) > maxRules {
		return Config{}, fmt.Errorf("关键词规则最多 %d 条", maxRules)
	}

	seenIDs := make(map[string]bool, len(out.Rules))
	for i := range out.Rules {
		r := out.Rules[i]
		r.ID = strings.TrimSpace(r.ID)
		if r.ID == "" {
			r.ID = "kw-" + strings.ToLower(rand.Text()[:8])
		}
		if hasDisallowedControl(r.ID, false) || utf8.RuneCountInString(r.ID) > 64 {
			return Config{}, fmt.Errorf("第 %d 条规则 ID 格式无效", i+1)
		}
		if seenIDs[r.ID] {
			return Config{}, fmt.Errorf("规则 ID 重复：%s", r.ID)
		}
		seenIDs[r.ID] = true

		r.Name = strings.TrimSpace(r.Name)
		if hasDisallowedControl(r.Name, false) || utf8.RuneCountInString(r.Name) > 80 {
			return Config{}, fmt.Errorf("规则 %q 名称无效（最多 80 字且不含控制字符）", r.ID)
		}

		if r.MatchType == "" {
			r.MatchType = MatchContains
		}
		switch r.MatchType {
		case MatchContains, MatchExact, MatchPrefix, MatchSuffix, MatchRegex:
		default:
			return Config{}, fmt.Errorf("规则 %q 不支持的匹配类型：%q", r.ID, r.MatchType)
		}

		kws := make([]string, 0, len(r.Keywords))
		seenKW := make(map[string]bool, len(r.Keywords))
		for _, raw := range r.Keywords {
			kw := strings.TrimSpace(raw)
			if kw == "" {
				continue
			}
			if hasDisallowedControl(kw, false) || utf8.RuneCountInString(kw) > maxKeywordRunes {
				return Config{}, fmt.Errorf("规则 %q 含非法关键词（最多 %d 字且不含换行）", r.ID, maxKeywordRunes)
			}
			if r.MatchType == MatchRegex {
				pattern := kw
				if !r.CaseSensitive {
					pattern = "(?i)" + pattern
				}
				if _, err := regexp.Compile(pattern); err != nil {
					return Config{}, fmt.Errorf("规则 %q 正则表达式无效（%q）：%v", r.ID, kw, err)
				}
			}
			if !seenKW[kw] {
				seenKW[kw] = true
				kws = append(kws, kw)
			}
		}
		if len(kws) == 0 {
			return Config{}, fmt.Errorf("规则 %q 至少需要 1 个触发关键词", r.ID)
		}
		if len(kws) > maxKeywordsPerRule {
			return Config{}, fmt.Errorf("规则 %q 关键词数量不能超过 %d 个", r.ID, maxKeywordsPerRule)
		}
		r.Keywords = kws

		if r.ReplyType == "" {
			r.ReplyType = ReplyText
		}
		switch r.ReplyType {
		case ReplyText:
			r.Reply = strings.TrimSpace(r.Reply)
			if r.Reply == "" {
				return Config{}, fmt.Errorf("规则 %q 回复内容不能为空", r.ID)
			}
			if hasDisallowedControl(r.Reply, true) || utf8.RuneCountInString(r.Reply) > maxReplyRunes {
				return Config{}, fmt.Errorf("规则 %q 回复内容无效（最多 %d 字）", r.ID, maxReplyRunes)
			}
			r.Replies = nil
		case ReplyRandom:
			reps := make([]string, 0, len(r.Replies))
			for _, raw := range r.Replies {
				s := strings.TrimSpace(raw)
				if s == "" {
					continue
				}
				if hasDisallowedControl(s, true) || utf8.RuneCountInString(s) > maxReplyRunes {
					return Config{}, fmt.Errorf("规则 %q 候选回复无效（最多 %d 字）", r.ID, maxReplyRunes)
				}
				reps = append(reps, s)
			}
			if len(reps) == 0 && strings.TrimSpace(r.Reply) != "" {
				reps = []string{strings.TrimSpace(r.Reply)}
			}
			if len(reps) == 0 {
				return Config{}, fmt.Errorf("规则 %q 至少需要 1 条候选回复", r.ID)
			}
			if len(reps) > maxRepliesPerRule {
				return Config{}, fmt.Errorf("规则 %q 候选回复最多 %d 条", r.ID, maxRepliesPerRule)
			}
			r.Replies = reps
			r.Reply = reps[0]
		default:
			return Config{}, fmt.Errorf("规则 %q 不支持的回复类型：%q", r.ID, r.ReplyType)
		}

		if r.DelayMinMS == 0 && r.DelayMaxMS == 0 {
			r.DelayMinMS = DefaultDelayMinMS
			r.DelayMaxMS = DefaultDelayMaxMS
		}
		if r.DelayMinMS < 0 || r.DelayMaxMS < 0 || r.DelayMinMS > MaxDelayMS || r.DelayMaxMS > MaxDelayMS {
			return Config{}, fmt.Errorf("规则 %q 延迟范围须在 0～%d 毫秒", r.ID, MaxDelayMS)
		}
		if r.DelayMaxMS < r.DelayMinMS {
			return Config{}, fmt.Errorf("规则 %q 最大延迟不能小于最小延迟", r.ID)
		}
		if r.CooldownSec < 0 || r.CooldownSec > MaxCooldownSec {
			return Config{}, fmt.Errorf("规则 %q 冷却秒数须在 0～%d 秒", r.ID, MaxCooldownSec)
		}

		ruleConvs, err := cleanConversations(r.Conversations, "规则 "+r.ID+" 限定会话")
		if err != nil {
			return Config{}, err
		}
		if len(ruleConvs) == 0 {
			r.Conversations = nil
		} else {
			r.Conversations = ruleConvs
		}

		out.Rules[i] = r
	}
	return out, nil
}

// ErrInvalidConfig wraps validation failures on user-supplied configs.
var ErrInvalidConfig = errors.New("关键词回复配置无效")
