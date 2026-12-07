package winshell

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/uitest"
)

// scrollbarTrackX 返回滚动容器右侧竖向滚动条轨道（hit area）的左边缘坐标。
func scrollbarTrackX(k *Kit, scrollBox ui.Rect) float32 {
	st := ui.ScrollbarStyle{}.Resolve(&k.Theme)
	return scrollBox.X + scrollBox.W - st.TrackWidth
}

// TestDropdownScrollableNoScrollbarOverlap 验证可滚动下拉菜单展开后，
// 所有选项（尤其是当前选中项）及其文字与右侧滚动条轨道完全分离，零重叠。
func TestDropdownScrollableNoScrollbarOverlap(t *testing.T) {
	k := testKit()
	_, rects := collectSurfaces(k)
	open := false
	items := make([]string, 15)
	for i := range items {
		items[i] = fmt.Sprintf("第 %02d 项较长中文配置名称", i+1)
	}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(&k.Theme)
		ui.Column(c.Key("root")).Width(320).Padding(16).Children(func() {
			k.Dropdown(c, "dd", "选项", &open, 1, items, func(int) {}, nil).Width(200)
		})
	}, 420, 620)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Frame()
	if err := tt.Click("选项"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()

	root := uitest.Tree(tt)
	scroll := root.Find("dd-list")
	if scroll == nil || scroll.Box.W <= 0 {
		t.Fatalf("找不到可滚动列表 dd-list")
	}
	trackX := scrollbarTrackX(k, scroll.Box)
	checked := 0
	for i := 0; i < dropdownRows; i++ {
		id := fmt.Sprintf("dd-%d", i)
		r, ok := rects[id]
		if !ok || r.W <= 0 {
			continue
		}
		checked++
		if r.X+r.W > trackX+.01 {
			t.Errorf("选项 %s 右边缘 %.2f 压进了滚动条轨道 %.2f（列表右沿 %.2f）", id, r.X+r.W, trackX, scroll.Box.X+scroll.Box.W)
		}
	}
	if checked < dropdownRows {
		t.Fatalf("只检查到 %d 行可见选项，期望至少 %d 行", checked, dropdownRows)
	}
	// 确认当前选中项（下标 1）也在滚动条左侧且文字不越界
	sel := rects["dd-1"]
	if sel.W <= 0 || sel.X+sel.W > trackX+.01 {
		t.Fatalf("当前选中项 dd-1 %+v 与滚动条轨道 %.2f 重叠", sel, trackX)
	}
	for _, n := range flat(scroll) {
		if n.Kind == 1 && n.Text != "" && n.Box.X+n.Box.W > trackX+.01 {
			t.Errorf("下拉选项文字 %q 右边缘 %.2f 越过滚动条轨道 %.2f", n.Text, n.Box.X+n.Box.W, trackX)
		}
	}
}

// TestPickerScrollableSelectedCheckNoScrollbarOverlap 验证带搜索分组下拉（Picker）滚动时，
// 选中菜单项的高亮底、勾选图标（IconCheck）和文字都严格位于滚动条轨道左侧，零重叠。
func TestPickerScrollableSelectedCheckNoScrollbarOverlap(t *testing.T) {
	k := testKit()
	_, rects := collectSurfaces(k)
	open, query := false, ""
	var items []MenuItem
	for i := 0; i < 18; i++ {
		grp := "第一组"
		if i >= 9 {
			grp = "第二组"
		}
		items = append(items, MenuItem{
			Label:    fmt.Sprintf("候选站点 %02d", i+1),
			Group:    grp,
			Checked:  i == 1,
			Trailing: "默认",
			Action:   func() {},
		})
	}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(&k.Theme)
		ui.Column(c.Key("root")).Width(340).Padding(16).Children(func() {
			k.Picker(c, "pk", "站点", "候选站点 02", &open, &query, "搜索站点", items)
		})
	}, 460, 700)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Frame()
	if err := tt.Click("站点"); err != nil {
		t.Fatal(err)
	}
	settle(tt)

	root := uitest.Tree(tt)
	scroll := root.Find("pk-list")
	if scroll == nil || scroll.Box.W <= 0 {
		t.Fatal("找不到 Picker 滚动容器 pk-list")
	}
	trackX := scrollbarTrackX(k, scroll.Box)
	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("pk-item-%d", i)
		r := rects[id]
		if r.W <= 0 {
			t.Fatalf("菜单项 %s 未渲染", id)
		}
		if r.X+r.W > trackX+.01 {
			t.Errorf("Picker 菜单项 %s 右边缘 %.2f 压进滚动条轨道 %.2f", id, r.X+r.W, trackX)
		}
	}
	// 列表里所有子节点（包含勾选图标与 Trailing 文本）均不得侵入滚动条轨道
	for _, n := range flat(scroll) {
		if n == scroll || n.Key == "pk-list-body" || n.Key == "pk-list-gutter" {
			continue
		}
		if n.Box.W > 0 && n.Box.X+n.Box.W > trackX+.01 {
			t.Errorf("Picker 列表子元素 %s（text=%q）右边缘 %.2f 侵入滚动条轨道 %.2f", n.Name(), n.Text, n.Box.X+n.Box.W, trackX)
		}
	}
}

// TestPillMenuScrollableNoScrollbarOverlap 验证 PillMenu 选项溢出滚动时，菜单项和勾选图标不与滚动条重叠。
func TestPillMenuScrollableNoScrollbarOverlap(t *testing.T) {
	k := testKit()
	_, rects := collectSurfaces(k)
	open := false
	var items []MenuItem
	for i := 0; i < 18; i++ {
		items = append(items, MenuItem{
			Label:   fmt.Sprintf("模型路线 %02d", i+1),
			Checked: i == 0,
			Action:  func() {},
		})
	}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(&k.Theme)
		ui.Column(c.Key("root")).Width(360).Padding(16).Children(func() {
			k.PillMenu(c, "pm", "模型", "切换模型", IconSpark, &open, items)
		})
	}, 460, 700)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	open = true
	settle(tt)

	root := uitest.Tree(tt)
	scroll := root.Find("pm-scroll")
	if scroll == nil || scroll.Box.W <= 0 {
		t.Fatal("找不到 PillMenu 滚动容器 pm-scroll")
	}
	trackX := scrollbarTrackX(k, scroll.Box)
	if r := rects["pm-item-0"]; r.W <= 0 || r.X+r.W > trackX+.01 {
		t.Fatalf("PillMenu 选中项 pm-item-0 %+v 侵入滚动条轨道 %.2f", r, trackX)
	}
}

// TestChineseOptionsNotTruncated 验证常见中文候选项在 Segment、Dropdown、SettingSelect、Chips 中切换时不被截断。
func TestChineseOptionsNotTruncated(t *testing.T) {
	k := testKit()
	trunc := map[string]bool{}
	k.Surface = func(c *ui.Context, e ui.Element, info SurfaceInfo) {
		trunc[info.ID] = e.Truncated()
	}
	segMode := 0
	segFwd := 0
	segMat := 0
	segTpl := 0
	segList := 0
	chipSel := 0
	ddOpen := false
	ddCur := 0
	ssOpen := false
	ssCur := 0

	thinkLabels := []string{"关", "最低", "低", "中", "高", "很高", "最高"}
	selectLabels := []string{"按规则自动", "合并转发里的模板", "直发图文消息"}

	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(&k.Theme)
		ui.Column(c.Key("root")).Width(640).Padding(12).Gap(8).Children(func() {
			k.SettingGroup(c, "grp", "候选测试", func() {
				k.SettingItem(c, "i-mode", "外观模式", "", SettingItemOptions{}, func() {
					ui.Column(c.Key("box-mode")).Width(k.G.ControlWide).Shrink(1).MinWidth(0).Children(func() {
						k.Segment(c, "seg-mode", &segMode, []string{"跟随系统", "亮色", "夜间"})
					})
				})
				k.SettingItem(c, "i-fwd", "合并转发", "", SettingItemOptions{}, func() {
					k.Segment(c, "seg-fwd", &segFwd, []string{"按规则自动", "总是", "从不"})
				})
				k.SettingItem(c, "i-mat", "面板材质", "", SettingItemOptions{}, func() {
					ui.Column(c.Key("box-mat")).Width(k.G.ControlWide).Shrink(1).MinWidth(0).Children(func() {
						k.Segment(c, "seg-mat", &segMat, []string{"液态玻璃", "磨砂", "实色"})
					})
				})
				k.SettingItem(c, "i-tpl", "模板类型", "", SettingItemOptions{}, func() {
					k.Segment(c, "seg-tpl", &segTpl, []string{"消息模板", "合并转发里的模板"})
				})
				k.SettingItem(c, "i-list", "名单模式", "", SettingItemOptions{}, func() {
					k.Segment(c, "seg-list", &segList, []string{"白名单", "黑名单"})
				})
				k.SettingItem(c, "i-think", "思考深度", "", SettingItemOptions{}, func() {
					k.Dropdown(c, "dd-think", "思考深度", &ddOpen, ddCur, thinkLabels, func(i int) { ddCur = i }, nil)
				})
				k.SettingItem(c, "i-sel", "发图方式", "", SettingItemOptions{}, func() {
					k.SettingSelect(c, "ss-img", "发图方式", &ssOpen, ssCur, selectLabels, func(i int) { ssCur = i })
				})
				k.SettingItem(c, "i-chips", "筛选", "", SettingItemOptions{Below: true}, func() {
					k.Chips(c, "chips-opt", []string{"白名单", "黑名单", "消息模板", "合并转发"}, &chipSel)
				})
			})
		})
	}, 720, 760)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})

	checkNoTrunc := func(phase string) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		for id, cut := range trunc {
			if cut {
				t.Errorf("%s：控件 %s 出现文本截断（Truncated=true）", phase, id)
			}
		}
	}

	checkNoTrunc("初始态")

	// 切换各候选项，确认切换后仍无截断
	segMode, segFwd, segMat, segTpl, segList, chipSel = 1, 1, 2, 1, 1, 2
	ddCur, ssCur = 5, 1
	checkNoTrunc("切换候选项后")

	// 切回短字“关”再打开思考深度下拉：展开后的“最低/很高/最高”不应被窄入口截断
	ddCur = 0
	ddOpen = true
	checkNoTrunc("短字入口展开思考深度下拉")
	ddOpen = false
	ssOpen = true
	checkNoTrunc("展开 SettingSelect 下拉")
}

// TestSliderControlUnitSnappingAndStableLayout 验证 SliderControl 按步长吸附、显示单位且数值变化时不引起水平抖动。
func TestSliderControlUnitSnappingAndStableLayout(t *testing.T) {
	k := testKit()
	value := 30.0
	var calls []float64
	spec := SliderSpec{Min: 5, Max: 60, Step: 5, Unit: "秒", Ticks: true}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(&k.Theme)
		ui.Column(c.Key("root")).Width(600).Padding(12).Children(func() {
			k.SettingGroup(c, "g", "超时", func() {
				k.SettingItem(c, "timeout", "请求超时", "等待页面响应的最长时间", SettingItemOptions{}, func() {
					k.SliderControl(c, "to-slider", "请求超时", value, spec, func(v float64) {
						calls = append(calls, v)
						value = v
					})
				})
			})
		})
	}, 680, 260)
	tt.Frame()
	tt.Frame()

	if !tt.HasText("30 秒") {
		t.Fatalf("初始读数应为 “30 秒”，得到：%q", tt.Texts())
	}
	root := uitest.Tree(tt)
	slNode := root.Find("to-slider-slider")
	if slNode == nil {
		t.Fatal("找不到滑块 to-slider-slider")
	}
	xBefore, wBefore := slNode.Box.X, slNode.Box.W

	// 点到最右端，值应吸附到 60 秒；点到最左端，值应吸附到 5 秒
	y := slNode.Box.Y + slNode.Box.H/2
	tt.ClickAt(slNode.Box.X+slNode.Box.W-2, y)
	tt.Frame()
	if value != 60 || !tt.HasText("60 秒") {
		t.Fatalf("点最右端应吸附到 60 秒，得到 value=%v texts=%q", value, tt.Texts())
	}
	tt.ClickAt(slNode.Box.X+2, y)
	tt.Frame()
	if value != 5 || !tt.HasText("5 秒") {
		t.Fatalf("点最左端应吸附到 5 秒，得到 value=%v texts=%q", value, tt.Texts())
	}
	// 点到中间偏右，确认严格吸附到 5 的倍数
	tt.ClickAt(slNode.Box.X+slNode.Box.W*0.63, y)
	tt.Frame()
	if math.Mod(value, 5) != 0 || value < 5 || value > 60 {
		t.Fatalf("值 %v 未按步长 5 吸附", value)
	}
	if len(calls) < 3 {
		t.Fatalf("期望至少触发 3 次 onChange，实际 %v", calls)
	}

	// 从 "30 秒" → "60 秒" → "5 秒" 变化过程中，滑块轨道位置和宽度不应水平偏移
	slAfter := uitest.Tree(tt).Find("to-slider-slider")
	if abs32(slAfter.Box.X-xBefore) > .5 || abs32(slAfter.Box.W-wBefore) > .5 {
		t.Errorf("数值变化导致滑块水平位移：%.2f/%.2f → %.2f/%.2f", xBefore, wBefore, slAfter.Box.X, slAfter.Box.W)
	}

	// 校验 SliderControl 自身满足几何规矩（SettingItem 按设计规范左右用 SettingsInsetX=12、上下用 SpaceSmall=8，故检查控件子树）
	var pairs []uitest.Pair
	uitest.CheckTree(t, uitest.Tree(tt).Find("to-slider"), "行内滑块", k.T.RInnerMin, &pairs)
	if len(pairs) == 0 {
		t.Fatal("几何检查走空")
	}
}

// TestSliderControlDiscreteStopsAndCommitOnRelease 验证离散档位吸附、CommitOnRelease 拖动预览与松手提交、以及禁用态。
func TestSliderControlDiscreteStopsAndCommitOnRelease(t *testing.T) {
	k := testKit()
	value := 20.0
	disabled := false
	var commits []float64
	spec := SliderSpec{
		Stops:           []float64{5, 10, 20, 30, 50, 100},
		Unit:            "MB",
		Ticks:           true,
		CommitOnRelease: true,
	}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(&k.Theme)
		sp := spec
		sp.Disabled = disabled
		ui.Column(c.Key("root")).Width(560).Padding(12).Children(func() {
			k.SliderRowUnit(c, "size-row", "单文件大小上限", value, sp, func(v float64) {
				commits = append(commits, v)
				value = v
			})
		})
	}, 640, 200)
	tt.Frame()
	tt.Frame()

	if !tt.HasText("20 MB") {
		t.Fatalf("初始应显示 20 MB：%q", tt.Texts())
	}
	sl := uitest.Tree(tt).Find("size-row-ctl-slider")
	if sl == nil {
		t.Fatal("找不到 size-row-ctl-slider")
	}
	y := sl.Box.Y + sl.Box.H/2
	// 按住并拖到最右端：拖动中读数实时变为 100 MB，但不触发提交
	tt.Press(sl.Box.X+sl.Box.W*0.4, y)
	tt.Frame()
	tt.Move(sl.Box.X+sl.Box.W-2, y)
	tt.Frame()
	tt.Frame()
	if len(commits) != 0 {
		t.Fatalf("CommitOnRelease 拖动中不应提交：%v", commits)
	}
	if !tt.HasText("100 MB") {
		t.Fatalf("拖动中读数应实时预览 100 MB：%q", tt.Texts())
	}
	// 松手提交一次
	tt.Release(sl.Box.X+sl.Box.W-2, y)
	tt.Frame()
	if len(commits) != 1 || commits[0] != 100 || value != 100 {
		t.Fatalf("松手后应提交一次 100：commits=%v value=%v", commits, value)
	}

	// 禁用态下忽略点击
	disabled = true
	tt.Frame()
	tt.ClickAt(sl.Box.X+2, y)
	tt.Frame()
	if len(commits) != 1 || value != 100 {
		t.Fatalf("禁用态不该响应：commits=%v value=%v", commits, value)
	}
	var pairs []uitest.Pair
	uitest.CheckTree(t, uitest.Tree(tt).Find("size-row"), "整行单位滑块", k.T.RInnerMin, &pairs)
	if len(pairs) == 0 {
		t.Fatal("整行单位滑块几何检查走空")
	}
}

// TestDialogCalmTransitionNoClipWarp 验证从普通设置行打开对话框时，标题首帧即居中可见、无卵形裁剪变形、无过冲回弹。
func TestDialogCalmTransitionNoClipWarp(t *testing.T) {
	k := testKit()
	k.SetMaterial(MaterialSolid)
	open := false
	tt := motionTester(func(c *ui.Context) {
		c.SetTheme(&k.Theme)
		c.Root().Background(ui.RGB(255, 255, 255))
		ui.Column(c.Key("root")).Width(500).Padding(16).Children(func() {
			k.ValueRow(c.Key("num-row"), "最大条数", "5", true, false, func() { open = true })
		})
		k.ActionDialog(c, "edit", &open, DialogSpec{
			Title:   "修改数值",
			Actions: []DialogAction{{ID: "ok", Label: "保存", Default: true}},
		}, func() {
			ui.Text(c, "内容")
		})
	}, 600, 420, false)
	tt.Frame()
	tt.Frame()

	if err := tt.Click("最大条数"); err != nil {
		t.Fatal(err)
	}
	step(tt, 16*time.Millisecond)
	early, ok := tt.Find("修改数值")
	if !ok || early.W <= 0 {
		t.Fatalf("首帧标题应清晰可见、不被裁剪遮挡：%q", strings.Join(tt.Texts(), ", "))
	}
	settle(tt)
	final, ok := tt.Find("修改数值")
	if !ok {
		t.Fatal("停稳后找不到标题")
	}
	// 水平方向保持居中不飞移，垂直方向只做克制短距位移
	if dx := abs32((early.X + early.W/2) - (final.X + final.W/2)); dx > 2 {
		t.Errorf("对话框水平位置发生飞移：首帧中心 %.1f，停稳 %.1f", early.X+early.W/2, final.X+final.W/2)
	}
	if dy := abs32(final.Y - early.Y); dy > k.G.SpacePanel {
		t.Errorf("对话框进场位移过大：%.1f（上限 %.1f）", dy, k.G.SpacePanel)
	}
}
