package winshell

import (
	"math"
	"strconv"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/chatui"
)

// SliderSpec 描述行内带单位和步进/档位吸附的滑块。
// 可直接放进 SettingItem 或 Row 的右侧控件位，替代“点击弹出数字框”或冗长下拉。
type SliderSpec struct {
	Min, Max        float64                // 连续或等步范围；设了 Stops（>=2 项）时忽略
	Step            float64                // 吸附步长（<= 0 时不额外量化）；设了 Stops 时忽略
	Stops           []float64              // 可选离散吸附档位（如 5, 10, 20, 30, 50, 100）；>= 2 项时按档位吸附
	Unit            string                 // 数值后的单位，如 "条"、"MB"、"秒"、"%"
	Format          func(v float64) string // 可选自定义显示（如 0 显示 "不限"）；nil 时按数值与 Unit 拼接
	Ticks           bool                   // 在轨道下方画每一档刻度（档数 <= 24 时绘制）
	Width           float32                // 滑块轨道宽度；<= 0 时使用适配 SettingItem 右栏的紧凑默认宽
	ValueWidth      float32                // 读数槽固定宽；<= 0 时按范围和单位自动估算，避免拖动时水平抖动
	CommitOnRelease bool                   // 拖动期间仅本地预览，松手（或点击/按键）后调一次 onChange；适合异步保存的设置项
	Disabled        bool                   // 禁用（如保存中）：降不透明度且不响应交互
}

// sliderState 存单个 CommitOnRelease 滑块在拖动中的临时预览值。
type sliderState struct {
	dragging bool
	draft    float64
}

// SliderControl 画一个行内吸附滑块：[等宽读数+单位] [滑块轨道]，可直接放进 SettingItem 或 Row 右侧。
// 返回当前帧是否正按着滑块拖动。
func (k *Kit) SliderControl(c *ui.Context, key, label string, value float64, sp SliderSpec, onChange func(v float64)) (dragging bool) {
	g, p := k.G, k.P
	if k.sliders == nil {
		k.sliders = map[string]*sliderState{}
	}
	st := k.sliders[key]
	if st == nil {
		st = &sliderState{}
		k.sliders[key] = st
	}
	if sp.Disabled {
		st.dragging = false
	}

	shown := value
	if sp.CommitOnRelease && st.dragging {
		shown = st.draft
	}

	useStops := len(sp.Stops) >= 2
	var lo, hi, step float32
	var pos float64
	if useStops {
		lo, hi, step = 0, float32(len(sp.Stops)-1), 1
		pos = float64(nearestStopIndex(sp.Stops, shown))
	} else {
		lo, hi, step = float32(sp.Min), float32(sp.Max), float32(sp.Step)
		pos = clampSlider(shown, sp.Min, sp.Max)
	}

	valW := sp.ValueWidth
	if valW <= 0 {
		valW = k.sliderValueWidth(sp, shown)
	}
	trackW := sp.Width
	if trackW <= 0 {
		trackW = g.ControlWide * .65
	}

	var pressed bool
	row := ui.Row(c.Key(key)).Shrink(0).Height(g.RowHeight).Gap(g.SpaceSmall).AlignItems(ui.Center)
	if sp.Disabled {
		row.Opacity(DisabledAlpha)
	}
	row.Children(func() {
		ui.Text(c.Key(key+"-value"), formatSliderValue(shown, sp)).
			FontSize(g.LabelSize).FixedLineHeight(g.MetaLine).FontFeatures(chatui.Tabular).
			TextColor(p.Muted).TextAlign(ui.End).SingleLine().Width(valW).Shrink(0)
		sl := k.Slider(c, key+"-slider", &pos, lo, hi, step, label, sp.Ticks).Width(trackW)
		if sp.Disabled {
			sl.Disabled(true)
		} else {
			_, pressed = sl.PressedButton()
		}
	})

	if sp.Disabled {
		return false
	}

	var next float64
	if useStops {
		idx := max(0, min(len(sp.Stops)-1, int(math.Round(pos))))
		next = sp.Stops[idx]
	} else {
		next = snapSliderValue(pos, sp.Min, sp.Max, sp.Step)
	}

	if sp.CommitOnRelease {
		if pressed {
			st.dragging = true
			st.draft = next
			return true
		}
		if st.dragging {
			st.dragging = false
			if next != value && onChange != nil {
				onChange(next)
			}
			return false
		}
		if next != value && onChange != nil {
			onChange(next)
		}
		return false
	}

	st.dragging = pressed
	if next != value && onChange != nil {
		onChange(next)
	}
	return pressed
}

// SliderRowUnit 是整行带单位和吸附的滑块设置项（标题在左，读数与滑块在右）。
func (k *Kit) SliderRowUnit(c *ui.Context, key, label string, value float64, sp SliderSpec, onChange func(v float64)) (dragging bool) {
	k.Row(c, key, label, "", func() {
		dragging = k.SliderControl(c, key+"-ctl", label, value, sp, onChange)
	})
	return dragging
}

// formatSliderValue 按 SliderSpec 格式化读数：自定义 Format 优先，百分号/度数紧贴数字，其余单位留一格空格。
func formatSliderValue(v float64, sp SliderSpec) string {
	v = roundStep(v)
	if sp.Format != nil {
		return sp.Format(v)
	}
	num := strconv.FormatFloat(v, 'f', -1, 64)
	if sp.Unit == "" {
		return num
	}
	if sp.Unit == "%" || sp.Unit == "°" {
		return num + sp.Unit
	}
	return num + " " + sp.Unit
}

// sliderValueWidth 按范围端点（或所有 Stops）和当前值估算读数槽的稳定宽度，防止拖动时数值位数变化引起滑块抖动。
func (k *Kit) sliderValueWidth(sp SliderSpec, current float64) float32 {
	g := k.G
	w := labelWidth(formatSliderValue(current, sp), g.LabelSize)
	if len(sp.Stops) >= 2 {
		for _, sv := range sp.Stops {
			if sw := labelWidth(formatSliderValue(sv, sp), g.LabelSize); sw > w {
				w = sw
			}
		}
	} else {
		for _, ev := range []float64{sp.Min, sp.Max} {
			if ew := labelWidth(formatSliderValue(ev, sp), g.LabelSize); ew > w {
				w = ew
			}
		}
		if sp.Step > 0 && sp.Step < 1 {
			if sw := labelWidth(formatSliderValue(sp.Min+sp.Step, sp), g.LabelSize); sw > w {
				w = sw
			}
		}
	}
	return max(g.ValueWidth, w+g.SpaceTight)
}

func clampSlider(v, lo, hi float64) float64 {
	if hi < lo {
		return lo
	}
	return max(lo, min(hi, v))
}

// snapSliderValue 按步长吸附到 [lo, hi] 内的离散格点，并消去浮点尾差。
func snapSliderValue(v, lo, hi, step float64) float64 {
	v = clampSlider(v, lo, hi)
	if step <= 0 {
		return roundStep(v)
	}
	steps := math.Round((v - lo) / step)
	return roundStep(clampSlider(lo+steps*step, lo, hi))
}

func nearestStopIndex(stops []float64, v float64) int {
	best := 0
	bestDist := math.Abs(stops[0] - v)
	for i := 1; i < len(stops); i++ {
		if d := math.Abs(stops[i] - v); d < bestDist {
			best, bestDist = i, d
		}
	}
	return best
}
