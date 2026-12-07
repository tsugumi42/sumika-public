package main

// 字号是全局外观设置，直接写进 desksettings.Appearance.TextSize 并驱动 winshell.Kit 的字号档。
import (
	"math"

	"sumika-native/internal/desksettings"
)

// textSizes 是设置里可选的基准字号档位；没存过设置时默认 15（desksettings.DefaultTextSize）。
var textSizes = []float32{13, 14, 15, 16, 17, 18}

// legacyTextSize 返回桌面外观里存的正文字号，驱动 chatui/winshell 的字号档（默认 15，ADR-350）。
func (a *app) legacyTextSize() float32 {
	a.initLook()
	if a.look.settings.TextSize > 0 {
		return a.look.settings.TextSize
	}
	return desksettings.DefaultTextSize
}

// textSizeIndex 取离正文字号最近的一档。
func textSizeIndex(body float32) int {
	best := 0
	for i, v := range textSizes {
		if math.Abs(float64(v-body)) < math.Abs(float64(textSizes[best]-body)) {
			best = i
		}
	}
	return best
}

// setTextSizeLive 拖字号滑块时调用：界面实时跟着变，但不写盘（a.look.textDirty 记着，松手再 persistLook 一次）。
func (a *app) setTextSizeLive(size float32) {
	a.initLook()
	a.look.settings.TextSize = size
	a.look.textDirty = true
}

// setTextSize 在设置页选了一档之后调用并持久化。
func (a *app) setTextSize(size float32) {
	a.initLook()
	a.look.settings.TextSize = size
	a.look.textDirty = false
	a.persistLook()
}
