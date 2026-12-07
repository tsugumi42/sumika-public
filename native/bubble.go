package main

// 消息分组、状态标注与块投影辅助（由 chatview.go 投影给 chatui 渲染）。

import (
	"strings"

	"sumika-native/internal/segview"
)

// showName 一组的第一条上面要不要写名字。私聊不写；群里别人（左边）的都写；
// 右边的只有角色，且群里有两个以上角色说过话时才写。
func showName(group, mine, isChar, several, first bool) bool {
	if !group || !first {
		return false
	}
	if !mine {
		return true
	}
	return isChar && several
}

// sameRun 同一个人连着说的合成一组（5 分钟内）。按发送人的 id 比，不按显示名比。
func sameRun(a, b *msg) bool {
	return a.actor == b.actor && a.mine == b.mine && b.at-a.at < 5*60_000
}

// proactiveNote 是主动联系消息气泡时间旁的小标记（规格-主动联系 第十节第 1 条）。
const proactiveNote = "主动联系"

// notesOf 气泡末尾的灰色小字（规格 2.3）：主动联系、被打断、已撤回、没发出去。
func notesOf(m *msg, recalled bool) []string {
	var out []string
	if m.proactive != nil {
		out = append(out, proactiveNote)
	}
	if m.aborted {
		out = append(out, "被打断")
	}
	switch {
	case recalled || strings.Contains(m.unsent, "已撤回"):
		out = append(out, "已撤回")
	case m.unsent != "" && !m.partial:
		out = append(out, "没发出去")
	}
	return out
}

// docOf 只读转换时生成的块；没有段的消息也在进入界面前识别链接。
func docOf(m *msg) []segview.Block {
	return m.blocks
}

// onlyImages 全是图：不套壳，图本身就是气泡。
func onlyImages(bs []segview.Block) bool {
	for _, b := range bs {
		if b.Kind != segview.Images {
			return false
		}
	}
	return len(bs) > 0
}
