package kwreply

import (
	"regexp"
	"slices"
	"strings"
)

// MatchResult describes the outcome of matching message text against a rule set.
type MatchResult struct {
	Matched   bool   `json:"matched"`
	RuleID    string `json:"ruleId,omitempty"`
	RuleName  string `json:"ruleName,omitempty"`
	MatchType string `json:"matchType,omitempty"`
	Keyword   string `json:"keyword,omitempty"`
	ReplyText string `json:"replyText,omitempty"`
	DelayMin  int    `json:"delayMinMs,omitempty"`
	DelayMax  int    `json:"delayMaxMs,omitempty"`
	Cooldown  int    `json:"cooldownSec,omitempty"`
	Rule      Rule   `json:"-"`
}

type compiledRule struct {
	rule     Rule
	lowerKWs []string
	regexps  []*regexp.Regexp
}

type compiledSet struct {
	cfg   Config
	rules []compiledRule
}

func compileConfig(cfg Config) *compiledSet {
	cs := &compiledSet{
		cfg:   cfg.Clone(),
		rules: make([]compiledRule, 0, len(cfg.Rules)),
	}
	for _, r := range cs.cfg.Rules {
		cr := compiledRule{rule: r}
		if r.MatchType == MatchRegex {
			cr.regexps = make([]*regexp.Regexp, len(r.Keywords))
			for i, kw := range r.Keywords {
				pat := kw
				if !r.CaseSensitive {
					pat = "(?i)" + pat
				}
				if re, err := regexp.Compile(pat); err == nil {
					cr.regexps[i] = re
				}
			}
		} else if !r.CaseSensitive {
			cr.lowerKWs = make([]string, len(r.Keywords))
			for i, kw := range r.Keywords {
				cr.lowerKWs[i] = strings.ToLower(kw)
			}
		}
		cs.rules = append(cs.rules, cr)
	}
	return cs
}

func (cr *compiledRule) matchText(raw, lower string) (string, bool) {
	if !cr.rule.Enabled {
		return "", false
	}
	target := raw
	kws := cr.rule.Keywords
	if !cr.rule.CaseSensitive && cr.rule.MatchType != MatchRegex {
		target = lower
		kws = cr.lowerKWs
	}
	for i, kw := range kws {
		switch cr.rule.MatchType {
		case MatchContains:
			if strings.Contains(target, kw) {
				return cr.rule.Keywords[i], true
			}
		case MatchExact:
			if target == kw {
				return cr.rule.Keywords[i], true
			}
		case MatchPrefix:
			if strings.HasPrefix(target, kw) {
				return cr.rule.Keywords[i], true
			}
		case MatchSuffix:
			if strings.HasSuffix(target, kw) {
				return cr.rule.Keywords[i], true
			}
		case MatchRegex:
			if i < len(cr.regexps) && cr.regexps[i] != nil && cr.regexps[i].MatchString(raw) {
				return cr.rule.Keywords[i], true
			}
		}
	}
	return "", false
}

func pickReply(r Rule, randN func(int) int) string {
	if r.ReplyType == ReplyRandom && len(r.Replies) > 0 {
		idx := 0
		if randN != nil && len(r.Replies) > 1 {
			idx = randN(len(r.Replies))
			if idx < 0 || idx >= len(r.Replies) {
				idx = 0
			}
		}
		return r.Replies[idx]
	}
	return r.Reply
}

func (cs *compiledSet) match(text, conv string, ignoreScope bool, randN func(int) int) MatchResult {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return MatchResult{}
	}
	if !ignoreScope && !cs.cfg.Enabled {
		return MatchResult{}
	}
	if !ignoreScope && conv != "" {
		switch cs.cfg.ScopeMode {
		case ScopeAll:
		case ScopeBlacklist:
			if slices.Contains(cs.cfg.Conversations, conv) {
				return MatchResult{}
			}
		default:
			if !slices.Contains(cs.cfg.Conversations, conv) {
				return MatchResult{}
			}
		}
	}
	lower := strings.ToLower(trimmed)
	for i := range cs.rules {
		cr := &cs.rules[i]
		if !cr.rule.Enabled {
			continue
		}
		if conv != "" && len(cr.rule.Conversations) > 0 && !slices.Contains(cr.rule.Conversations, conv) {
			continue
		}
		if kw, ok := cr.matchText(trimmed, lower); ok {
			return MatchResult{
				Matched:   true,
				RuleID:    cr.rule.ID,
				RuleName:  cr.rule.Name,
				MatchType: string(cr.rule.MatchType),
				Keyword:   kw,
				ReplyText: pickReply(cr.rule, randN),
				DelayMin:  cr.rule.DelayMinMS,
				DelayMax:  cr.rule.DelayMaxMS,
				Cooldown:  cr.rule.CooldownSec,
				Rule:      cr.rule,
			}
		}
	}
	return MatchResult{}
}

// TestMatch runs the matcher against a Config without sending anything (for UI live testing).
func TestMatch(cfg Config, text, conv string, randN func(int) int) MatchResult {
	return compileConfig(cfg).match(text, conv, conv == "", randN)
}
