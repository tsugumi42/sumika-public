package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"sumika-native/internal/channel"
	"sumika-native/internal/channel/sendlock"
	"sumika-native/internal/channel/types"
	"sumika-native/internal/embed"
)

// newNoEmbedExpandHost 构造“本机嵌入不可用（guardFull=false）”但其余 QQ 发送前置可控的测试宿主，
// 用于核验 ADR-312（链接展开豁免记忆守卫）与 AI 说话守卫钳制互不破坏。
func newNoEmbedExpandHost(t *testing.T, groupMode string, goSend bool, extraExpand string) (*testEnv, *App, *expandPeer, *linkFake) {
	t.Helper()
	e := newEnv(t)
	e.goSend = goSend
	f := &linkFake{}
	e.linkFetcher = f
	e.extraConfig = fmt.Sprintf(`linkReader:
  context: {enabled: false}
  expand:
    enabled: true
    mode: whitelist
    conversations: ["qq:group:%s", "qq:private:%s:%s"]
    startEmoji: "76"
    tweetCard: {textOnly: false}
%sreply:
  deny: {"qq:70011": bot}
`, testGroup, testAccount, testOwner, extraExpand)
	e.writeConfigFreq(testToken, "0")
	// 仅字面守卫（无本机嵌入）：guardFull 必须为 false
	guardFixture(t, e, false)
	writeSenderIntent(t, e.data, testAccount, sendlock.HolderGo)
	writeSenderRecord(t, e.data, testAccount)
	wire := &expandPeer{}
	e.peer.onAction = wire.handle
	opt := e.options()
	opt.NewEmbed = func(cfg embed.LocalConfig, _ func(string, ...any)) LocalEmbedding {
		return &sendEmbedding{&guardLocal{cfg: cfg}}
	}
	a, err := Open(context.Background(), opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.cfg.QQ.Reply = true
	if a.guardFull(testChar) {
		t.Fatal("测试前提不成立：无本机嵌入时 guardFull 必须为 false")
	}
	if err := a.set.TraceStore().SetGateMode("qq:group:"+testGroup, groupMode, e.now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	return e, a, wire, f
}

// Rule 7 矩阵验收：
// 1. guardFull=false + QQ 群 + linkOrigin（白名单/发信人/goSend/持锁/适配器全齐）→ ALLOWED（ModeSpeak + 真发出）且不清 AI 群钳制提醒
// 2. guardFull=false + QQ 群 + AI 说话（origin != linkOrigin）→ 仍被钳制（ModeDryRun，零 QQ 发帧，保留群钳制提醒）
// 3. guardFull=false + QQ 主人私聊 + AI 说话 → ALLOWED（ModeSpeak，ADR-311）；非主人私聊仍被钳
func TestLinkExpandGuardFullMatrix(t *testing.T) {
	t.Parallel()
	e, a, wire, _ := newNoEmbedExpandHost(t, "speak", true, "")
	groupConv := types.Conversation{Channel: "qq", Scene: types.SceneGroup, ID: testGroup}
	ownerPrivate := types.Conversation{Channel: "qq", Scene: types.ScenePrivate, Self: testAccount, ID: testOwner}
	otherPrivate := types.Conversation{Channel: "qq", Scene: types.ScenePrivate, Self: testAccount, ID: "70099"}

	// 启动前适配器尚未核验：链接展开与 AI 说话都不可发
	if got := a.outletMode(testChar, linkOrigin, groupConv); got != channel.ModeRecord {
		t.Fatalf("适配器未就绪时 linkOrigin 必须被拦为 record，实际 %s", got)
	}

	conn := startSend(t, e, a)

	// 场景 2：guardFull=false + QQ 群 + AI 说话（多种非 linkOrigin 及带空格仿冒 origin）→ 必须仍被钳制且触发群钳制提醒
	for _, origin := range []string{types.OriginCharacter, "automation:repeater", "automation:poke", "", linkOrigin + " "} {
		if got := a.outletMode(testChar, origin, groupConv); got != channel.ModeDryRun {
			t.Fatalf("guardFull=false 时 QQ 群 origin=%q 必须仍钳在 dry-run，实际 %s", origin, got)
		}
	}
	clampKey := "qq:" + testAccount + ":clamp:group"
	if al, ok := openAlert(a, clampKey); !ok || !strings.Contains(al.Body, "守卫没有 full 能力") {
		t.Fatalf("AI 群钳制提醒缺失或原因不对：ok=%v alert=%+v", ok, al)
	}
	// AI 经出口发消息：只记 dry-run，零线帧
	if _, err := a.outlet.Send(context.Background(), testChar, types.OriginCharacter, groupConv, []types.Part{types.Message("编的群回复")}); err != nil {
		t.Fatalf("AI dry-run 写入失败：%v", err)
	}
	if len(wire.snapshot()) != 0 {
		t.Fatalf("guardFull=false 时 AI 群回复不该发出任何 QQ 帧：%v", wire.snapshot())
	}

	// 场景 1：guardFull=false + QQ 群 + linkOrigin → ModeSpeak，端到端真实展开并发送，且不清掉 AI 的群钳制提醒
	if got := a.outletMode(testChar, linkOrigin, groupConv); got != channel.ModeSpeak {
		t.Fatalf("guardFull=false 时 QQ 群 linkOrigin 应放行（speak），实际 %s", got)
	}
	e.peer.send(t, conn, expandFrame(e, "9101", testOwner, "https://x.com/paper/status/91001"))
	waitFor(t, "guardFull=false 下 QQ 群链接展开照常发出", func() bool { return len(wire.snapshot()) == 4 })
	if al, ok := openAlert(a, clampKey); !ok || !strings.Contains(al.Body, "守卫没有 full 能力") {
		t.Fatalf("链接展开成功后绝不能清掉 AI 的群钳制提醒：ok=%v alert=%+v", ok, al)
	}
	// 再查一次 AI 说话仍被严格钳制
	if got := a.outletMode(testChar, types.OriginCharacter, groupConv); got != channel.ModeDryRun {
		t.Fatalf("链接展开后 AI 群说话被意外放宽：%s", got)
	}

	// 场景 4：guardFull=false + QQ 主人私聊 + AI 说话 → 允许（ADR-311）；非主人私聊仍钳制
	if got := a.outletMode(testChar, types.OriginCharacter, ownerPrivate); got != channel.ModeSpeak {
		t.Fatalf("guardFull=false 时 QQ 主人私聊 AI 说话应允许（ADR-311），实际 %s", got)
	}
	if !a.qqPrivateReplyOK(ownerPrivate) {
		t.Fatal("guardFull=false 时 QQ 主人私聊 qqPrivateReplyOK 应为 true")
	}
	if got := a.outletMode(testChar, types.OriginCharacter, otherPrivate); got != channel.ModeDryRun {
		t.Fatalf("guardFull=false 时 QQ 非主人私聊 AI 说话必须仍被钳，实际 %s", got)
	}

	// 拒绝名单与自己号发的消息仍不得触发展开
	before := len(wire.snapshot())
	e.peer.send(t, conn, expandFrame(e, "9102", "70011", "https://x.com/paper/status/91002"))
	expandStored(t, a, groupConv.String(), "9102")
	e.peer.send(t, conn, expandFrame(e, "9103", testAccount, "https://x.com/paper/status/91003"))
	expandStored(t, a, groupConv.String(), "9103")
	if len(wire.snapshot()) != before {
		t.Fatalf("deny 名单或自己号触发了展开：before=%d after=%d", before, len(wire.snapshot()))
	}
}

// Rule 7 场景 3：guardFull=false + QQ 群 + linkOrigin 在任一真实硬前置缺失时仍严格拦截（ModeRecord，零帧）
func TestLinkExpandStillBlockedWhenHardPreconditionsFail(t *testing.T) {
	t.Parallel()
	groupConv := types.Conversation{Channel: "qq", Scene: types.SceneGroup, ID: testGroup}

	t.Run("goSend关闭", func(t *testing.T) {
		t.Parallel()
		e, a, wire, _ := newNoEmbedExpandHost(t, "speak", false, "")
		conn := startSend(t, e, a)
		if got := a.outletMode(testChar, linkOrigin, groupConv); got != channel.ModeRecord {
			t.Fatalf("goSend=false 时 linkOrigin 应为 record，实际 %s", got)
		}
		e.peer.send(t, conn, expandFrame(e, "9201", testOwner, "https://x.com/paper/status/92001"))
		expandStored(t, a, groupConv.String(), "9201")
		if len(wire.snapshot()) != 0 {
			t.Fatalf("goSend=false 时不该发出任何展开帧：%v", wire.snapshot())
		}
	})

	t.Run("未持锁与意图交出与未白名单与形状异常", func(t *testing.T) {
		t.Parallel()
		e, a, _, _ := newNoEmbedExpandHost(t, "speak", true, "")
		_ = startSend(t, e, a)
		if got := a.outletMode(testChar, linkOrigin, groupConv); got != channel.ModeSpeak {
			t.Fatalf("前置齐全时应为 speak，实际 %s", got)
		}

		// 未在白名单的群、空/0 群号、错误角色名、非 QQ 渠道、非本号私聊 → 全部 ModeRecord
		badCases := []struct {
			name string
			char string
			conv types.Conversation
		}{
			{"未白名单群", testChar, types.Conversation{Channel: "qq", Scene: types.SceneGroup, ID: "999999"}},
			{"空群号", testChar, types.Conversation{Channel: "qq", Scene: types.SceneGroup, ID: ""}},
			{"零群号", testChar, types.Conversation{Channel: "qq", Scene: types.SceneGroup, ID: "0"}},
			{"空角色", "", groupConv},
			{"错误角色", "other-char", groupConv},
			{"本地私聊", testChar, types.Conversation{Channel: "console", Scene: types.ScenePrivate, Self: "owner", ID: testChar}},
			{"本地群聊", testChar, types.Conversation{Channel: "console", Scene: types.SceneGroup, ID: "local-g"}},
			{"其他号QQ私聊", testChar, types.Conversation{Channel: "qq", Scene: types.ScenePrivate, Self: "99999", ID: testOwner}},
		}
		for _, tc := range badCases {
			if got := a.outletMode(tc.char, linkOrigin, tc.conv); got != channel.ModeRecord {
				t.Errorf("%s：linkOrigin 应为 record，实际 %s", tc.name, got)
			}
		}

		// out.Check == nil → ModeRecord
		if got := a.qqLinkSendMode(&channel.OutletConfig{Check: nil})(groupConv); got != channel.ModeRecord {
			t.Fatalf("out.Check=nil 时应为 record，实际 %s", got)
		}

		// 意图改为 bun → ModeRecord
		writeSenderIntent(t, e.data, testAccount, sendlock.HolderBun)
		if got := a.outletMode(testChar, linkOrigin, groupConv); got != channel.ModeRecord {
			t.Fatalf("意图归 bun 时 linkOrigin 应为 record，实际 %s", got)
		}
		writeSenderIntent(t, e.data, testAccount, sendlock.HolderGo)
		if got := a.outletMode(testChar, linkOrigin, groupConv); got != channel.ModeSpeak {
			t.Fatalf("恢复意图后应回 speak，实际 %s", got)
		}

		// 释放发送锁 → ModeRecord
		a.releaseSendLock()
		if got := a.outletMode(testChar, linkOrigin, groupConv); got != channel.ModeRecord {
			t.Fatalf("未持锁时 linkOrigin 应为 record，实际 %s", got)
		}
	})

	t.Run("适配器为nil", func(t *testing.T) {
		t.Parallel()
		_, a, _, _ := newNoEmbedExpandHost(t, "speak", true, "")
		ad := a.adapter
		a.adapter = nil
		t.Cleanup(func() { a.adapter = ad })
		if got := a.outletMode(testChar, linkOrigin, groupConv); got != channel.ModeRecord {
			t.Fatalf("adapter=nil 时 linkOrigin 应为 record，实际 %s", got)
		}
	})
}
