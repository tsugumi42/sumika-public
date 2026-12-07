package app

import (
	"testing"

	"sumika-native/internal/channel"
	"sumika-native/internal/channel/types"
	"sumika-native/internal/linkplugin"
	"sumika-native/internal/taskrun"
)

// Rule 7 入口 × 形状矩阵：
// - linkOrigin 且含媒体（HasMedia == true）的发送失败（不论 Rejected / RetryExhausted / Unsupported）绝不触发全局 QQ 通道门熔断；
// - linkOrigin 纯文字段（HasMedia == false）失败（不论 Rejected / RetryExhausted）必须继续计入通道门保底，连败 3 次熔断；
// - 非 linkOrigin（character 等）即使含媒体也照旧计入通道门熔断。
func TestOnQQPartGateMediaExemptVsPureTextRedline(t *testing.T) {
	t.Parallel()
	newAppForGate := func(t *testing.T) *App {
		t.Helper()
		_, a, _ := newScriptHost(t, onePic(), nil)
		return a
	}
	scenes := []types.Conversation{
		{Channel: "qq", Scene: types.SceneGroup, ID: testGroup},
		{Channel: "qq", Scene: types.ScenePrivate, Self: testAccount, ID: testOwner},
	}

	t.Run("linkOrigin媒体段连败不熔断通道门", func(t *testing.T) {
		t.Parallel()
		for _, conv := range scenes {
			conv := conv
			for _, cls := range []string{taskrun.ClassRejected, taskrun.ClassRetryExhausted, taskrun.ClassUnsupported} {
				cls := cls
				t.Run(conv.Scene+"/"+cls, func(t *testing.T) {
					t.Parallel()
					a := newAppForGate(t)
					for i := range 5 {
						a.onQQPart(channel.PartResult{
							Conv: conv, Character: testChar, Origin: linkOrigin,
							PlanID: "p", Index: i, Confirmed: false, Class: cls, HasMedia: true,
						})
					}
					if why, paused := a.gate.Paused("qq"); paused {
						t.Fatalf("linkOrigin 媒体段失败（%s）不应熔断 QQ 通道门：%s", cls, why)
					}
				})
			}
		}
	})

	t.Run("linkOrigin纯文字段连败3次必须熔断通道门保底", func(t *testing.T) {
		t.Parallel()
		for _, conv := range scenes {
			conv := conv
			for _, cls := range []string{taskrun.ClassRetryExhausted, taskrun.ClassRejected} {
				cls := cls
				t.Run(conv.Scene+"/"+cls, func(t *testing.T) {
					t.Parallel()
					a := newAppForGate(t)
					for i := range 3 {
						a.onQQPart(channel.PartResult{
							Conv: conv, Character: testChar, Origin: linkOrigin,
							PlanID: "p", Index: i, Confirmed: false, Class: cls, HasMedia: false,
						})
					}
					if _, paused := a.gate.Paused("qq"); !paused {
						t.Fatalf("linkOrigin 纯文字段连败 3 次（%s）必须触发 QQ 通道门熔断保底", cls)
					}
				})
			}
		}
	})

	t.Run("非linkOrigin角色发言含媒体连败3次仍必须熔断通道门", func(t *testing.T) {
		t.Parallel()
		a := newAppForGate(t)
		for i := range 3 {
			a.onQQPart(channel.PartResult{
				Conv: scenes[0], Character: testChar, Origin: types.OriginCharacter,
				PlanID: "p", Index: i, Confirmed: false, Class: taskrun.ClassRetryExhausted, HasMedia: true,
			})
		}
		if _, paused := a.gate.Paused("qq"); !paused {
			t.Fatal("角色发言（非 linkOrigin）含媒体连败 3 次必须熔断 QQ 通道门")
		}
	})

	t.Run("端到端经真实Outlet验证媒体段RetryExhausted豁免与纯文字段熔断", func(t *testing.T) {
		t.Parallel()
		noEmoji := "    startEmoji: \"\"\n    doneEmoji: \"\"\n    failEmoji: \"\"\n"
		t.Run("媒体段连续RetryExhausted不熔断", func(t *testing.T) {
			t.Parallel()
			// 场景 A：3 张独立图片段连续遭遇非标准 failed（ClassRetryExhausted），期间无任何确认段重置，仍绝不熔断 QQ 通道门
			e1, a1, peer1 := newScriptHost(t, picsFetcher{names: []string{"w2.png", "w3.png", "w4.png"}, noText: true}, func(f sentFrame) string {
				if len(f.Images) > 0 {
					return replyTransient
				}
				return replyOK
			}, noEmoji, "    templates:\n      x: \"$正文\"\n")
			conn1 := startSend(t, e1, a1)
			scriptLink(t, e1, a1, conn1, entryGroup, "981", "https://x.com/paper/status/79001")
			waitTextHas(t, peer1, "https://x.com/paper/status/79001")
			peer1.settle(t)
			if why, paused := a1.gate.Paused("qq"); paused {
				t.Fatalf("链接展开 3 张图片连续非标准失败（ClassRetryExhausted）不应熔断 QQ 通道门：%s", why)
			}
		})

		t.Run("纯文字段连败3次熔断", func(t *testing.T) {
			t.Parallel()
			// 场景 B：关掉反应表情避免确认段重置计数；链接展开纯文字段（文字版退路）连续遭遇非标准 failed，连败 3 次必须熔断 QQ 通道门
			e2, a2, _ := newScriptHost(t, onePic(), func(f sentFrame) string {
				return replyTransient
			}, noEmoji)
			conn2 := startSend(t, e2, a2)
			for i, url := range []string{"https://x.com/paper/status/79101", "https://x.com/paper/status/79102", "https://x.com/paper/status/79103"} {
				scriptLink(t, e2, a2, conn2, entryGroup, "99"+string(rune('1'+i)), url)
				if i < 2 {
					waitRows(t, a2, "form_degrade", "failed", i+1)
				}
			}
			waitFor(t, "纯文字退路连败 3 次触发 QQ 通道门熔断", func() bool {
				_, paused := a2.gate.Paused("qq")
				return paused
			})
		})
	})
}

// a.linkCaps 透传 SnowLuma 的 ForwardQuoteReply: false，并叠加 mediaBlocks 按场合收窄 ForwardVideo。
func TestLinkCapsExposesSnowLumaForwardQuoteReplyFalseAndNarrowsMediaBlock(t *testing.T) {
	t.Parallel()
	_, a, _ := newScriptHost(t, onePic(), nil)
	gConv := types.Conversation{Channel: "qq", Scene: types.SceneGroup, ID: testGroup}
	pConv := types.Conversation{Channel: "qq", Scene: types.ScenePrivate, Self: testAccount, ID: testOwner}

	gc := a.linkCaps(gConv)
	if gc.ForwardQuoteReply {
		t.Fatal("SnowLuma 环境下 a.linkCaps.ForwardQuoteReply 必须为 false")
	}
	if !gc.Media(types.SceneGroup).ForwardVideo {
		t.Fatal("未拉黑前群 ForwardVideo 应为 true")
	}
	a.recordLinkMediaFailure(gConv, types.Part{
		Kind:  types.PartForward,
		Nodes: []types.ForwardNode{{Name: "作者", Body: []types.BodySegment{{Kind: types.BodyVideo}}}},
	}, linkplugin.CategoryUnsupported)
	if a.linkCaps(gConv).Media(types.SceneGroup).ForwardVideo {
		t.Fatal("群内转发视频被 mediaBlocks 降级后，a.linkCaps 应返回 ForwardVideo=false")
	}
	if !a.linkCaps(pConv).Media(types.ScenePrivate).ForwardVideo {
		t.Fatal("群内降级不应影响私聊 ForwardVideo 能力")
	}
}
