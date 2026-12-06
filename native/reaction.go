package main

// 表情回应的数据归并与文案辅助（由 chatview.go 投影给 chatui 渲染）。

import (
	"strconv"
	"strings"

	"sumika-native/internal/api"
)

// reactionGroup 同一个表情的所有回应。
type reactionGroup struct {
	Ref  string
	Who  []string // 显示名，按先贴的先排；同一个人只出现一次
	Seen map[string]bool
}

// Count 这个表情被几个人贴了。
func (g reactionGroup) Count() int { return len(g.Who) }

// groupReactions 按表情合并，表情按第一次出现的先后排；同一个人（ActorID）同一个表情只算一次。
func groupReactions(rs []api.ReactionView) []reactionGroup {
	var out []reactionGroup
	at := map[string]int{}
	for _, r := range rs {
		if r.Ref == "" {
			continue
		}
		i, ok := at[r.Ref]
		if !ok {
			i = len(out)
			at[r.Ref] = i
			out = append(out, reactionGroup{Ref: r.Ref, Seen: map[string]bool{}})
		}
		g := &out[i]
		who := r.ActorKind + "\x00" + r.ActorID
		if r.ActorID == "" {
			who = "\x00" + r.ID
		}
		if g.Seen[who] {
			continue
		}
		g.Seen[who] = true
		g.Who = append(g.Who, reactorName(r))
	}
	return out
}

// reactorName 悬停里写的名字：后台给的显示名；查不到时后台退回的是带 qq: 前缀的号，去掉前缀只写号。
func reactorName(r api.ReactionView) string {
	n := strings.TrimSpace(r.DisplayName)
	if n == "" {
		n = r.ActorID
	}
	n = strings.TrimPrefix(n, "qq:")
	if n == "" {
		return "某人"
	}
	return n
}

// unicodeReaction 表情编号是 Unicode 码位的十进制（0x2000～0x10FFFF，除去代理区）时返回那个字符。
func unicodeReaction(ref string) (string, bool) {
	n, err := strconv.Atoi(ref)
	if err != nil || n < 0x2000 || n > 0x10FFFF || n >= 0xD800 && n <= 0xDFFF {
		return "", false
	}
	return string(rune(n)), true
}

// reactionTip 悬停的说明：谁贴的。人多了只列前几个。
func reactionTip(who []string) string {
	const show = 12
	if len(who) <= show {
		return strings.Join(who, "、")
	}
	return strings.Join(who[:show], "、") + "，等 " + strconv.Itoa(len(who)) + " 人"
}
