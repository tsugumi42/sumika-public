package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 字号对亮色和夜间两套主题同步生效，来回切不漂移，档外值吸附到最近档。
func TestTextSizeScalesBothThemes(t *testing.T) {
	t.Parallel()
	a := &app{}
	a.initLook()
	a.setTextSize(18)
	for _, dark := range []bool{false, true} {
		k := a.wbKit(dark, a.lookFont())
		if k.Theme.FontSize != 18 {
			t.Fatalf("dark=%v 正文字号 %v，期望 18", dark, k.Theme.FontSize)
		}
		if k.G.BodySize != 18 {
			t.Fatalf("dark=%v Geometry.BodySize=%v，期望 18", dark, k.G.BodySize)
		}
	}
	// 来回切不累积误差
	a.setTextSize(13)
	if k := a.wbKit(true, a.lookFont()); k.Theme.FontSize != 13 {
		t.Fatalf("切回 13 有漂移：%v", k.Theme.FontSize)
	}
	// 档外的值显示最近一档
	if textSizeIndex(20) != len(textSizes)-1 || textSizeIndex(11) != 0 {
		t.Fatal("档外取最近")
	}
}

// 16 和 18 下各页面的文字高度变大，且设置页的文字不出界。
func TestTextSizePagesFit(t *testing.T) {
	t.Parallel()
	for _, rail := range []int{0, 1, 2, 3, 4} {
		var heights [2]float32
		for i, size := range []float32{16, 18} {
			a := &app{rail: rail}
			if rail == 4 {
				a.selectWorkbenchSettingsTab(wbCatAppearance)
			}
			a.initLook()
			a.setTextSize(size)
			var fs float32
			tt := ui.NewTester(func(c *ui.Context) { a.view(c); fs = c.Theme().FontSize }, 1300, 1030)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Frame()
			if fs != size {
				t.Fatalf("rail %d: ui 字号 %v", rail, fs)
			}
			heights[i] = fs
			if rail == 4 {
				for _, label := range []string{"字号", "外观模式"} {
					r, ok := tt.Find(label)
					if !ok || r.X < 0 || r.X+r.W > 1300 || r.Y < 0 || r.Y+r.H > 1030 {
						t.Fatalf("设置页 %s 在 %v 下出界：%v %v", label, size, r, ok)
					}
				}
			}
		}
		if heights[1] <= heights[0] {
			t.Fatalf("rail %d 字号没变大", rail)
		}
	}
}
