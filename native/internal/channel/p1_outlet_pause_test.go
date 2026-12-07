package channel

import (
	"context"
	"fmt"
	"testing"
	"time"

	"sumika-native/internal/channel/types"
	"sumika-native/internal/store"
)

// TestOutletPauseForExemptsLinkReaderButKeepsCharacterPause 验证 automation:link-reader 拆条豁免打字停顿（PauseMS=0 且不等待计时器），
// 同时角色/AI 对话回复（character）完整保留自然的逐段打字停顿。
func TestOutletPauseForExemptsLinkReaderButKeepsCharacterPause(t *testing.T) {
	t.Parallel()
	h := newOH(t, types.Caps{MediaGroup: types.MediaCaps{Image: true}, Echo: true}, func(c *OutletConfig) {
		c.UnguardedOrigins = map[string]bool{originLinkReader: true}
	})
	h.run(nil)
	conv := group("g1")

	// 1. automation:link-reader 拆成 3 段长文字：全部 PauseMS=0，不需要推进虚拟时钟即可立刻发完
	auto, err := h.out.BindAutomation("link-reader")
	if err != nil {
		t.Fatal(err)
	}
	parts := []types.Part{
		txt("第一段链接展开正文"),
		txt("第二段是比较长的链接展开内容，普通对话应停顿超过一秒"),
		txt("第三段链接展开末尾说明"),
	}
	held, err := auto.Submit(context.Background(), "ca", conv, parts, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.waitPlan(held.PlanID, store.PlanDone)
	lp := h.plan(held.PlanID)
	for i, pt := range lp.Parts {
		if pt.PauseMS != 0 {
			t.Fatalf("automation:link-reader 第 %d 段应豁免打字停顿（PauseMS=0），实际 %dms", i, pt.PauseMS)
		}
	}

	// 2. 真人/AI 对话回复（origin=character）：第二、三段必须保留打字停顿，且未到点前不会发送
	charID := h.say("第一句", "第二句是比较长的一段回复", "第三句")
	cp := h.plan(charID)
	var gotPauses []int
	for _, pt := range cp.Parts {
		gotPauses = append(gotPauses, pt.PauseMS)
	}
	// 第二句 12 字 × 40ms = 480ms，第三句 3 字 × 40ms = 120ms
	if want := []int{0, 480, 120}; fmt.Sprint(gotPauses) != fmt.Sprint(want) {
		t.Fatalf("AI 对话回复应保留打字停顿：got=%v want=%v", gotPauses, want)
	}
	h.waitSent(4) // 前 3 段来自 link-reader + 本条第 1 段
	h.waitPart(charID, 0, store.PartConfirmed)
	h.clk.WaitTimer(t, 480*time.Millisecond)
	h.clk.Advance(480 * time.Millisecond)
	h.waitSent(5)
	h.waitPart(charID, 1, store.PartConfirmed)
	h.clk.WaitTimer(t, 120*time.Millisecond)
	h.clk.Advance(120 * time.Millisecond)
	h.waitPlan(charID, store.PlanDone)
}
