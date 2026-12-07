package main

// 引用块的纯数据投影、翻页跳转与 @ 隐私打码测试。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sumika-native/internal/api"
)

func TestQuoteOf(t *testing.T) {
	t.Parallel()
	ready := func(who, text string) api.Result[api.QuoteView] {
		return api.Result[api.QuoteView]{State: api.Ready, Value: api.QuoteView{DisplayName: who, Text: text}}
	}
	ref := &api.EventRef{Event: api.EventKey{Platform: "qq", EventID: "o"}}
	cases := []struct {
		name string
		v    api.MessageView
		want *quote
	}{
		{"没有引用", api.MessageView{}, nil},
		{"读到了原消息", api.MessageView{ReplyTo: ref, Reply: ready("豆沙包", "今天\n也是  摸鱼")}, &quote{target: "o", who: "豆沙包", text: "今天 也是 摸鱼", ok: true}},
		{"原消息没有文字（只有图之类）", api.MessageView{ReplyTo: ref, Reply: ready("豆沙包", " \n ")}, &quote{target: "o", who: "豆沙包", text: quoteNoText, ok: true}},
		{"原消息没有发言人名字", api.MessageView{ReplyTo: ref, Reply: ready("", "嗯")}, &quote{target: "o", who: "某人", text: "嗯", ok: true}},
		{"后台读不到原消息", api.MessageView{ReplyTo: ref, Reply: api.Result[api.QuoteView]{State: api.Unsupported}}, &quote{target: "o"}},
		{"只有引用段、reply_to 没连上", api.MessageView{Segments: []api.DisplaySegment{{Kind: "reply", Target: "5001"}}}, &quote{}},
		{"控制字符去掉", api.MessageView{ReplyTo: ref, Reply: ready("甲", "a\x00b")}, &quote{target: "o", who: "甲", text: "ab", ok: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := quoteOf(c.v)
			if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
				t.Fatalf("得 %+v，应为 %+v", got, c.want)
			}
		})
	}
	long := quoteOf(api.MessageView{ReplyTo: ref, Reply: ready("甲", strings.Repeat("长", 500))})
	if n := len([]rune(long.text)); n != quoteMaxRunes {
		t.Fatalf("长文字应截到 %d 个字，实际 %d", quoteMaxRunes, n)
	}
}

func TestQuoteInMsg(t *testing.T) {
	t.Parallel()
	v := quoting(view("b", "human", "某人", "好", t0), "a", "甲", "原话", true)
	if m := msgFromView(demoKey("qq:group:1001"), v, charOf); m.quote == nil || !m.quote.ok || m.quote.target != "a" {
		t.Fatalf("%+v", m.quote)
	}
	if m := msgFromView(demoKey("qq:group:1001"), view("c", "human", "某人", "好", t0), charOf); m.quote != nil {
		t.Fatalf("没引用却有引用块：%+v", m.quote)
	}
}

// jumpApp 一个读演示数据的 app：只加载了会话最新的 50 条，更早的在后台。
func jumpApp(t *testing.T, conv string) (*app, func(want func() bool)) {
	t.Helper()
	a := &app{recalled: map[string]bool{}, speakers: map[string]bool{}, started: time.Now(), demoMode: true}
	a.imgFetch = func(context.Context, api.MediaRef, int) ([]byte, error) { return nil, errNotFound }
	queue := make(chan func(), 16)
	a.postFn = func(f func()) { queue <- f }
	a.reader = demoReader{}
	k := demoKey(conv)
	a.keys = map[string]api.ConversationKey{conv: k}
	a.sel, a.title, a.group, a.list = conv, "测试", true, a.newList()
	a.firstDone = true
	res, err := a.reader.ReadMessages(context.Background(), api.ConversationRequest{Key: k, Limit: 50}, "")
	if err != nil || !res.Value.HasMore {
		t.Fatalf("演示数据读不出一页或没有更早的：%v %+v", err, res.State)
	}
	page := a.build(k, res.Value.Items, charOf)
	a.takePage(page.msgs, page.gone, false)
	a.cursor, a.hasMore = res.Value.NextCursor, res.Value.HasMore
	pump := func(want func() bool) {
		t.Helper()
		deadline := time.After(20 * time.Second)
		for !want() {
			select {
			case f := <-queue:
				f()
			case <-deadline:
				t.Fatalf("等了 20 秒还没好：status=%q jump=%+v loading=%v", a.status, a.jump, a.loading)
			}
		}
	}
	return a, pump
}

func TestQuoteJumpLoadsOlder(t *testing.T) {
	t.Parallel()
	const conv = "qq:group:1002"
	a, pump := jumpApp(t, conv)
	oldID := conv + "#10"
	if a.indexOf(oldID) >= 0 {
		t.Fatalf("起点不对：%s 不该在第一页里", oldID)
	}
	a.jumpTo(oldID)
	if a.jump.id != oldID || !a.loading || a.jump.left != jumpPages-1 {
		t.Fatalf("点引用后应开始往上翻：jump=%+v loading=%v", a.jump, a.loading)
	}
	pump(func() bool { return a.jump.id == "" && !a.loading })
	n := len(a.msgs)
	if a.indexOf(oldID) < 0 || a.flashID != oldID || a.status != "" {
		t.Fatalf("翻页以后应找到并闪它：index=%d flash=%q status=%q", a.indexOf(oldID), a.flashID, a.status)
	}
	if n != 800 || a.hasMore {
		t.Fatalf("800 条翻了两页应全部加载完：%d 条，hasMore=%v", n, a.hasMore)
	}
	a.flashID = ""
	a.jumpTo(conv + "#99999")
	pump(func() bool { return a.jump.id == "" && !a.loading })
	if a.flashID != "" || !strings.Contains(a.status, "不在已有的记录里") {
		t.Fatalf("找不到应写明：flash=%q status=%q", a.flashID, a.status)
	}
}

func TestQuoteJumpStopsAfterPages(t *testing.T) {
	t.Parallel()
	const conv = "qq:group:1001" // 一万条
	a, pump := jumpApp(t, conv)
	a.jumpTo(conv + "#5")
	pump(func() bool { return a.jump.id == "" && !a.loading })
	want := 50 + jumpPages*500
	if len(a.msgs) != want || !a.hasMore || a.flashID != "" || !strings.Contains(a.status, fmt.Sprint(jumpPages*500)) {
		t.Fatalf("应翻 %d 页停下（共 %d 条）：实际 %d 条 hasMore=%v flash=%q status=%q", jumpPages, want, len(a.msgs), a.hasMore, a.flashID, a.status)
	}
	a.jump = jumpState{id: "x", left: 3}
	a.switchTo("qq:group:1003")
	if a.jump.id != "" || a.flashID != "" {
		t.Fatalf("换会话应清掉：%+v", a.jump)
	}
}

func TestQuoteMentionNamesAcrossScenes(t *testing.T) {
	t.Parallel()
	for _, conv := range []string{"console:a", "home:room", "qq:private:10003:10004", "qq:group:10005"} {
		t.Run(conv, func(t *testing.T) {
			key := demoKey(conv)
			if conv == "console:a" {
				key = api.ConversationKey{Platform: "local", Channel: "console", Scene: "private", Conversation: conv}
			}
			segs := []api.DisplaySegment{{Kind: "at", Target: "10001", Name: "编的群名片"}, {Kind: "text", Text: " 红气泡 "}, {Kind: "at", Target: "10002"}, {Kind: "text", Text: " "}, {Kind: "at", Target: "all"}, {Kind: "text", Text: " "}, {Kind: "at", Target: "伪造名字"}, {Kind: "text", Text: " "}, {Kind: "at", Target: "0"}}
			body := "@10001 红气泡 @10002"
			want := body
			if key.Platform == "qq" {
				want = "@编的群名片 红气泡 @***02 @全体成员 @某人 @***"
			}
			v := api.MessageView{Ref: api.EventRef{Conversation: key, Event: api.EventKey{Platform: key.Platform, EventID: "reply"}}, ActorKind: "human", Text: body}
			if key.Platform == "qq" {
				v.Segments = segs
			}
			v.ReplyTo = &api.EventRef{Conversation: key, Event: api.EventKey{Platform: key.Platform, EventID: "original"}}
			v.Reply = api.Result[api.QuoteView]{State: api.Ready, Value: api.QuoteView{DisplayName: "编的甲", Text: body, Segments: segs}}
			m := msgFromView(key, v, charOf)
			a := chatApp([]*msg{m}, true)
			a.sel = conv
			tt := testerOf(900, 700, func(c *ui.Context) { a.workbenchChat(c) })
			if m.quote.text != want || !tt.HasText(want) {
				t.Fatalf("引用显示=%q，要=%q；界面=%v", m.quote.text, want, tt.Texts())
			}
			last := convFromView(api.ConversationView{Key: key, Last: &v})
			if last.Last.Text != want {
				t.Fatalf("最后一句=%q", last.Last.Text)
			}
			if key.Platform == "qq" {
				if strings.Contains(strings.Join(tt.Texts(), "|"), "10001") || strings.Contains(strings.Join(tt.Texts(), "|"), "10002") {
					t.Fatal("界面仍显示完整号码")
				}
				v.Reply.Value.Segments = nil
				if got := quoteOf(v).text; got != "@***01 红气泡 @***02" {
					t.Fatalf("旧引用原文=%q", got)
				}
				forward := forwardNodeMsg(api.ForwardRequest{Source: v.Ref, ID: "outer"}, api.ForwardNode{Segments: []api.DisplaySegment{{Kind: "reply", Summary: body}}}, 0)
				if forward.quote.text != "@***01 红气泡 @***02" {
					t.Fatal(forward.quote.text)
				}
			}
		})
	}
}
