package main

// 表情回应显示的测试：合并计数、认人按号、悬停文案。数据全是编的。

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"sumika-native/internal/api"
)

// rv 编一条回应
func rv(id, ref, kind, actor, name string) api.ReactionView {
	return api.ReactionView{ID: id, Ref: ref, ActorKind: kind, ActorID: actor, DisplayName: name, At: t0}
}

func TestGroupReactions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   []api.ReactionView
		want []string // "表情×个数:名字,名字"
	}{
		{"没有回应", nil, nil},
		{"同一个表情合并，表情按第一次出现的先后排",
			[]api.ReactionView{rv("1", "76", "human", "qq:1", "甲"), rv("2", "5", "human", "qq:2", "乙"), rv("3", "76", "human", "qq:3", "丙")},
			[]string{"76×2:甲,丙", "5×1:乙"}},
		{"同一个人把同一个表情贴两次只算一次",
			[]api.ReactionView{rv("1", "76", "human", "qq:1", "甲"), rv("2", "76", "human", "qq:1", "甲")},
			[]string{"76×1:甲"}},
		{"同一个人贴两个不同的表情，各算一次",
			[]api.ReactionView{rv("1", "76", "human", "qq:1", "甲"), rv("2", "5", "human", "qq:1", "甲")},
			[]string{"76×1:甲", "5×1:甲"}},
		{"两个人同名各算一个（认人按号不按名字）",
			[]api.ReactionView{rv("1", "76", "human", "qq:1", "路人"), rv("2", "76", "human", "qq:2", "路人")},
			[]string{"76×2:路人,路人"}},
		{"一个人换了名字，号一样还是一个人",
			[]api.ReactionView{rv("1", "76", "human", "qq:1", "旧名"), rv("2", "76", "human", "qq:1", "新名")},
			[]string{"76×1:旧名"}},
		{"没有表情编号的认不出是哪个，不算", []api.ReactionView{rv("1", "", "human", "qq:1", "甲")}, nil},
		{"名字空的退回号码，去掉 qq: 前缀；都没有写某人",
			[]api.ReactionView{rv("1", "76", "human", "qq:90001", ""), rv("2", "76", "human", "qq:90001x", "qq:90002"), rv("3", "76", "human", "", "")},
			[]string{"76×3:90001,90002,某人"}},
		{"没有号的（协议端没说是谁）每条算一个人，不并成一个",
			[]api.ReactionView{rv("1", "76", "human", "", "甲"), rv("2", "76", "human", "", "乙")},
			[]string{"76×2:甲,乙"}},
		{"同号不同身份种类（人和主人）不并",
			[]api.ReactionView{rv("1", "76", "human", "x", "甲"), rv("2", "76", "owner", "x", "主人")},
			[]string{"76×2:甲,主人"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, g := range groupReactions(c.in) {
				got = append(got, fmt.Sprintf("%s×%d:%s", g.Ref, g.Count(), strings.Join(g.Who, ",")))
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("得 %q，应为 %q", got, c.want)
			}
		})
	}
}

func TestUnicodeReaction(t *testing.T) {
	t.Parallel()
	cases := []struct {
		ref  string
		want string
		ok   bool
	}{
		{"128077", "👍", true},
		{"8192", " ", true}, // 0x2000：下界，含
		{"8191", "", false}, // 0x1FFF：小黄脸的编号走不到这里
		{"76", "", false},
		{"515", "", false}, // 小黄脸编号的最大值
		{"1114111", "\U0010FFFF", true},
		{"1114112", "", false},
		{"55295", "퟿", true},
		{"55296", "", false}, // 代理区
		{"57343", "", false},
		{"-5", "", false},
		{"abc", "", false},
		{"", "", false},
		{"0x1F44D", "", false},
	}
	for _, c := range cases {
		got, ok := unicodeReaction(c.ref)
		if got != c.want || ok != c.ok {
			t.Errorf("%q：得 %q %v，应为 %q %v", c.ref, got, ok, c.want, c.ok)
		}
	}
}

func TestReactionTip(t *testing.T) {
	t.Parallel()
	if got := reactionTip([]string{"甲", "乙"}); got != "甲、乙" {
		t.Fatal(got)
	}
	var many []string
	for i := range 30 {
		many = append(many, fmt.Sprint("人", i))
	}
	got := reactionTip(many)
	if !strings.HasSuffix(got, "，等 30 人") || strings.Contains(got, "人12") || !strings.Contains(got, "人11") {
		t.Fatalf("人多了只列前 12 个：%q", got)
	}
}

// withReactions 给一条展示 DTO 贴上回应
func withReactions(v api.MessageView, rs ...api.ReactionView) api.MessageView {
	v.Reactions = rs
	return v
}
