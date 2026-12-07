package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"sumika-native/internal/audience"
	"sumika-native/internal/channel"
	"sumika-native/internal/channel/sendlock"
	"sumika-native/internal/channel/types"
	"sumika-native/internal/embed"
	"sumika-native/internal/kernel"
	"sumika-native/internal/linkplugin"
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

	// U3：literal-pending 提醒明确告知 QQ 群 AI 发言会因此保持只存不回
	if al, ok := openAlert(a, "guard:literal-pending"); !ok || !strings.Contains(al.Body, "QQ 群 AI 发言") {
		t.Fatalf("guard:literal-pending 提醒应说明 QQ 群 AI 发言受影响：ok=%v alert=%+v", ok, al)
	}

	// 启动前适配器尚未核验：链接展开与 AI 说话都不可发
	if got := a.outletMode(testChar, linkOrigin, groupConv); got != channel.ModeRecord {
		t.Fatalf("适配器未就绪时 linkOrigin 必须被拦为 record，实际 %s", got)
	}

	conn := startSend(t, e, a)

	// 场景 2：guardFull=false + QQ 群 + AI 说话/复读/仿冒 origin → 必须仍被钳制且触发群钳制提醒
	for _, origin := range []string{types.OriginCharacter, "automation:repeater", "", linkOrigin + " ", pokeOrigin + " "} {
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
		var blk *linkplugin.Blocked
		if err := a.checkLinkParts(testChar, groupConv, []types.Part{{SourceSeq: 1}}); !errors.As(err, &blk) || !strings.Contains(blk.Why, "qq.goSend 没开") {
			t.Fatalf("U1：goSend=false 时 checkLinkParts 应报真实原因，实际 %v", err)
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

		// out.Check == nil → ModeRecord 且报真实原因
		if got, why := a.qqNoGuardSendCheck(&channel.OutletConfig{Check: nil})(groupConv); got != channel.ModeRecord || !strings.Contains(why, "没接发送检查") {
			t.Fatalf("out.Check=nil 时应为 record 且报真实原因，实际 mode=%s why=%q", got, why)
		}
		// U1：未白名单群应报真实原因而非硬编码 qq.goSend
		var blk *linkplugin.Blocked
		if err := a.checkLinkParts(testChar, types.Conversation{Channel: "qq", Scene: types.SceneGroup, ID: "999999"}, []types.Part{{SourceSeq: 1}}); !errors.As(err, &blk) || !strings.Contains(blk.Why, "未开启链接自动展开") || strings.Contains(blk.Why, "比如 qq.goSend 没开") {
			t.Fatalf("U1：未白名单群应报真实原因，实际 %v", err)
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

		// 释放发送锁 → ModeRecord 且报真实原因
		a.releaseSendLock()
		if got := a.outletMode(testChar, linkOrigin, groupConv); got != channel.ModeRecord {
			t.Fatalf("未持锁时 linkOrigin 应为 record，实际 %s", got)
		}
		if err := a.checkLinkParts(testChar, groupConv, []types.Part{{SourceSeq: 1}}); !errors.As(err, &blk) || !strings.Contains(blk.Why, "没有持锁") {
			t.Fatalf("U1：未持锁时 checkLinkParts 应报真实原因，实际 %v", err)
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

// Rule 7 [B2] 矩阵验收：automation:poke（戳回去）按 ADR-187/189 豁免 !guardFull，
// 但严格保留群原档位（off/dry 不发）、5 项 QQ 硬前置、私聊限制、只允许 PartPoke（防文字夹带），
// 且绝不放宽文字复读（automation:repeater）或 AI 群发言。
func TestPokeExemptFromGuardFullMatrix(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.goSend = true
	e.extraConfig = fmt.Sprintf(`plugins:
  sessions:
    "qq:group:%s": {poke: true, repeater: true}
`, testGroup)
	e.writeConfigFreq(testToken, "0")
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
		t.Fatal("前提不成立：guardFull 应为 false")
	}

	groupConv := types.Conversation{Channel: "qq", Scene: types.SceneGroup, ID: testGroup}
	otherPrivate := types.Conversation{Channel: "qq", Scene: types.ScenePrivate, Self: testAccount, ID: "70099"}
	if err := a.set.TraceStore().SetGateMode(groupConv.String(), "speak", e.now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	conn := startSend(t, e, a)

	// 1. guardFull=false + QQ speak 群 + pokeOrigin → ModeSpeak，且端到端发出 group_poke
	if got := a.outletMode(testChar, pokeOrigin, groupConv); got != channel.ModeSpeak {
		t.Fatalf("B2：guardFull=false 时 speak 群 pokeOrigin 应为 speak，实际 %s", got)
	}
	// clientinfo 同步上报 poke 可用、repeater 仍不可用
	caps := a.clientCapabilities(kernel.Scope{Channel: "qq", Scene: "group", Conversation: groupConv.String(), CharacterID: testChar}, audience.Audience{Channel: "qq", Scene: "group", Conversation: groupConv.String()}, a.currentLinks())
	var pokeAvail, repAvail bool
	for _, c := range caps {
		if c.ID == "poke" {
			pokeAvail = c.Available
		}
		if c.ID == "repeater" {
			repAvail = c.Available
		}
	}
	if !pokeAvail || repAvail {
		t.Fatalf("B2：clientinfo 上报不对：poke=%v (want true) repeater=%v (want false)", pokeAvail, repAvail)
	}
	// 端到端戳一戳通知 → 真实发出 group_poke
	e.peer.send(t, conn, fmt.Sprintf(`{"post_type":"notice","notice_type":"notify","sub_type":"poke","time":%d,"self_id":%s,"group_id":%s,"user_id":%s,"target_id":%s}`, e.now.Unix()+1, testAccount, testGroup, testOwner, testAccount))
	waitFor(t, "guardFull=false 下 QQ 群戳回去照常发出", func() bool {
		for _, f := range wire.snapshot() {
			if strings.Contains(f, `"group_poke"`) {
				return true
			}
		}
		return false
	})

	// 2. AI 说话与文字复读在同群仍严格钳制，绝不放宽
	for _, origin := range []string{types.OriginCharacter, "automation:repeater"} {
		if got := a.outletMode(testChar, origin, groupConv); got != channel.ModeDryRun {
			t.Fatalf("guardFull=false 时 QQ 群 %s 必须仍钳在 dry-run，实际 %s", origin, got)
		}
	}
	// 3. 防旁路：pokeOrigin 夹带文字段必须被 checkQQSend 拒绝
	if err := a.checkQQSend(testChar, pokeOrigin, groupConv, []types.Part{types.Message("偷渡私密文字")}); err == nil {
		t.Fatal("B2 防旁路：pokeOrigin 夹带文字段必须被拒")
	}
	// 4. 非主人 QQ 私聊 pokeOrigin 仍被钳制
	if got := a.outletMode(testChar, pokeOrigin, otherPrivate); got != channel.ModeDryRun {
		t.Fatalf("非主人私聊 pokeOrigin 必须仍钳在 dry-run，实际 %s", got)
	}
	// 5. 群原档位为 dry / off 时 pokeOrigin 不放行
	if err := a.set.TraceStore().SetGateMode(groupConv.String(), "dry", e.now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if got := a.outletMode(testChar, pokeOrigin, groupConv); got != channel.ModeDryRun {
		t.Fatalf("dry 群 pokeOrigin 应为 dry-run，实际 %s", got)
	}
	if err := a.set.TraceStore().SetGateMode(groupConv.String(), "off", e.now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if got := a.outletMode(testChar, pokeOrigin, groupConv); got != channel.ModeRecord {
		t.Fatalf("off 群 pokeOrigin 应为 record，实际 %s", got)
	}
	// 6. 失去发送锁时 speak 群 pokeOrigin 也被钳
	if err := a.set.TraceStore().SetGateMode(groupConv.String(), "speak", e.now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	a.releaseSendLock()
	if got := a.outletMode(testChar, pokeOrigin, groupConv); got == channel.ModeSpeak {
		t.Fatalf("未持锁时 pokeOrigin 不得为 speak，实际 %s", got)
	}
}

// Rule 7 [B3] 回归测试：qqSendMode 按 c.Scene 隔离 enabled 状态，
// 群因 !guardFull 钳制时绝不清零 ownerPrivate 已就绪态，短暂适配器波动不击穿主人私聊。
func TestQQSendModePerSceneEnabledIsolation(t *testing.T) {
	t.Parallel()
	e, a, _, _ := newNoEmbedExpandHost(t, "speak", true, "")
	groupConv := types.Conversation{Channel: "qq", Scene: types.SceneGroup, ID: testGroup}
	ownerPrivate := types.Conversation{Channel: "qq", Scene: types.ScenePrivate, Self: testAccount, ID: testOwner}

	_ = startSend(t, e, a)
	// 1. 主人私聊首次检查就绪 → enabled["private"]=true
	if got := a.modeOf(ownerPrivate); got != channel.ModeSpeak {
		t.Fatalf("就绪时主人私聊应为 speak，实际 %s", got)
	}
	// 2. 群因 !guardFull 钳制 → 只置 enabled["group"]=false，不得污染 enabled["private"]
	if got := a.modeOf(groupConv); got != channel.ModeDryRun {
		t.Fatalf("guardFull=false 时群应为 dry-run，实际 %s", got)
	}
	// 3. 模拟适配器短暂不健康（adapter=nil 等价于 !Ready()）→ 私聊因已就绪仍保持 speak、不误弹私聊钳制提醒
	ad := a.adapter
	a.adapter = nil
	t.Cleanup(func() { a.adapter = ad })
	if got := a.modeOf(ownerPrivate); got != channel.ModeSpeak {
		t.Fatalf("B3：群 !guardFull 钳制污染了私聊就绪态，短暂断连后私聊被误钳为 %s", got)
	}
	if al, ok := openAlert(a, "qq:"+testAccount+":clamp:private"); ok {
		t.Fatalf("B3：不应误弹私聊钳制提醒：%+v", al)
	}
	// 4. 真正失去发送锁时，私聊仍必须立即被钳
	a.releaseSendLock()
	if got := a.modeOf(ownerPrivate); got != channel.ModeDryRun {
		t.Fatalf("失去发送锁时私聊必须立即钳为 dry-run，实际 %s", got)
	}
}

// Rule 7 [B5] 回归测试：QQ 通道被闸门暂停后，recallLink 与 recallLinkDup 必须拒绝撤回。
func TestLinkRecallBlockedWhenGatePaused(t *testing.T) {
	t.Parallel()
	e, a, _, _ := newNoEmbedExpandHost(t, "speak", true, "")
	groupConv := types.Conversation{Channel: "qq", Scene: types.SceneGroup, ID: testGroup}
	_ = startSend(t, e, a)

	// 连续三次失败触发 QQ 通道门暂停
	for i := 0; i < 3; i++ {
		a.gate.PartEnded("qq", false, true)
	}
	if _, paused := a.gate.Paused("qq"); !paused {
		t.Fatal("测试前提不成立：QQ 通道门应已暂停")
	}
	if why := a.recallRefusal(groupConv, "p1", 0, "12345"); !strings.Contains(why, "暂停") {
		t.Fatalf("B5：QQ 通道暂停时 recallRefusal 必须拒绝，实际 %q", why)
	}
	if why := a.recallDupRefusal(groupConv, linkplugin.PartRef{PlanID: "p1", Idx: 0, PlatformID: "12345"}, linkplugin.PartRef{PlanID: "p2", Idx: 0, PlatformID: "12346"}); !strings.Contains(why, "暂停") {
		t.Fatalf("B5：QQ 通道暂停时 recallDupRefusal 必须拒绝，实际 %q", why)
	}
}
