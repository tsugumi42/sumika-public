package winshell

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/uitest"
)

// 下拉族统一（主人 2026-12-03 试用反馈）：有搜索和没搜索的下拉是同一个控件；搜索在入口那一格里打；收起时面板里的字不重排、不错位。

// choiceText 是一帧里一段字的排版结果。
type choiceText struct {
	text  string
	box   ui.Rect
	lines int
	tw    float32
}

func choiceTexts(tt *ui.Tester) []choiceText {
	var out []choiceText
	uitest.Tree(tt).Walk(func(n *uitest.Node) {
		if n.Kind == 1 && n.Text != "" {
			out = append(out, choiceText{n.Text, n.Box, n.TextLines, n.TextW})
		}
	})
	return out
}

func choiceInputs(tt *ui.Tester) []*uitest.Node {
	var out []*uitest.Node
	uitest.Tree(tt).Walk(func(n *uitest.Node) {
		if n.Kind == 3 {
			out = append(out, n)
		}
	})
	return out
}

func sameSpot(a, b choiceText) bool {
	return a.text == b.text && abs32(a.box.X-b.box.X) <= .5 && abs32(a.box.Y-b.box.Y) <= .5 && abs32(a.box.H-b.box.H) <= .5 &&
		a.lines == b.lines && abs32(a.tw-b.tw) <= .5
}

// closeWithoutReflow 收起以后逐帧量：淡出那几帧里的每一段字都在展开时同一段字的位置上，行数、自然宽、行高都不变；
// 至少有几帧还看得到（是淡出，不是一下没了），放完以后不留东西、不再要帧。
func closeWithoutReflow(t *testing.T, tt *ui.Tester, open []choiceText, keep func(choiceText) bool) {
	t.Helper()
	shown := 0
	for i := 0; i < 40; i++ {
		step(tt, 16*time.Millisecond)
		ghost := 0
		for _, got := range choiceTexts(tt) {
			if !keep(got) {
				continue
			}
			ghost++
			ok := false
			for _, want := range open {
				if sameSpot(got, want) {
					ok = true
					break
				}
			}
			if !ok {
				t.Fatalf("收起第 %d 帧 %q 在 %+v（%d 行、自然宽 %.1f），展开时没有这一段排在这里：字重排或错位了\n展开时：%+v", i, got.text, got.box, got.lines, got.tw, open)
			}
			if got.lines != 1 {
				t.Fatalf("收起第 %d 帧 %q 折成了 %d 行", i, got.text, got.lines)
			}
		}
		if ghost > 0 {
			shown++
		}
		if !tt.FramePending() && ghost == 0 {
			break
		}
	}
	if shown < 3 {
		t.Errorf("收起只看到了 %d 帧淡出，应该是淡出而不是一下没了", shown)
	}
	if tt.FramePending() {
		t.Error("收起放完还在要帧")
	}
}

func optionTexts(labels ...string) func(choiceText) bool {
	return func(c choiceText) bool {
		for _, l := range labels {
			if c.text == l {
				return true
			}
		}
		return false
	}
}

// 不带搜索的下拉：Esc 收起、点选收起，淡出的每一帧里选项的字都在原处（以前收起的那一份面板没把行放进去，
// 行铺满整窗画在窗口左上角，收起时字闪到别处）。
func TestDropdownCloseFadesWithoutReflow(t *testing.T) {
	for _, how := range []string{"esc", "pick"} {
		t.Run(how, func(t *testing.T) {
			k := testKit()
			open, cur := false, 1
			items := []string{"跟随系统", "最低", "合并转发里的模板", "高"}
			tt := motionTester(func(c *ui.Context) {
				c.SetTheme(&k.Theme)
				ui.Column(c.Key("root")).Width(400).Padding(20).Children(func() {
					k.SettingSelect(c, "dd", "模式", &open, cur, items, func(i int) { cur = i })
				})
			}, 500, 400, false)
			tt.Frame()
			tt.Frame()
			if err := tt.Click("模式"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			before := choiceTexts(tt)
			trig, _ := tt.Find("模式")
			if how == "esc" {
				tt.Key(0, ui.KeyEscape)
				closeWithoutReflow(t, tt, before, optionTexts(items...))
			} else {
				if err := tt.Click("合并转发里的模板"); err != nil {
					t.Fatal(err)
				}
				// 选中后顶上一行写的是新选的值（和入口一样），只比入口以下的选项
				below := func(c choiceText) bool { return optionTexts(items...)(c) && c.box.Y > trig.Y+trig.H }
				closeWithoutReflow(t, tt, before, below)
				if cur != 2 {
					t.Fatalf("没选上：%d", cur)
				}
			}
			if open {
				t.Fatal("没收起")
			}
			if !tt.Focused("模式") {
				t.Error("收起以后焦点没回到入口")
			}
		})
	}
}

// 带搜索的下拉：Esc 收起，淡出的每一帧里选项的字都在原处；顶上一行先换成入口一样的当前值再淡，不叠出两行字。
func TestPickerCloseFadesWithoutReflow(t *testing.T) {
	k := testKit()
	open, query := false, ""
	items := []MenuItem{{Label: "跟全局", Action: func() {}}, {Label: "Agnes 2.5 Flash", Group: "agnes", Action: func() {}}, {Label: "DeepSeek V4.1 Flash", Group: "deepseek", Checked: true, Action: func() {}}}
	tt := motionTester(func(c *ui.Context) {
		c.SetTheme(&k.Theme)
		ui.Column(c.Key("root")).Width(400).Padding(20).Children(func() {
			k.Picker(c, "pk", "模型", "DeepSeek V4.1 Flash", &open, &query, "搜索", items)
		})
	}, 500, 500, false)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("模型"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	before := choiceTexts(tt)
	tt.Key(0, ui.KeyEscape)
	closeWithoutReflow(t, tt, before, optionTexts("跟全局", "agnes", "Agnes 2.5 Flash", "deepseek", "DeepSeek V4.1 Flash"))
	if open || query != "" {
		t.Fatalf("Esc 该收起并清掉搜索字：open=%v query=%q", open, query)
	}
	if !tt.Focused("模型") {
		t.Error("Esc 以后焦点没回到入口")
	}
}

// 带搜索的下拉没有另一个搜索框：展开后整窗只有一个输入框，就在入口那一格（和入口同位同宽同高），选项区里没有输入框；
// 打开即聚焦，不点任何搜索框直接打字就能筛，方向键加回车能选。
func TestPickerSearchLivesInTrigger(t *testing.T) {
	k := testKit()
	_, rects := collectSurfaces(k)
	open, query, picked := false, "", ""
	pick := func(id string) func() { return func() { picked = id } }
	items := []MenuItem{
		{Label: "跟全局", Action: pick("")},
		{Label: "Agnes 2.5 Flash", Group: "agnes", Action: pick("a")},
		{Label: "DeepSeek V4.1 Flash", Group: "deepseek", Action: pick("d")},
		{Label: "DeepSeek R2", Group: "deepseek", Action: pick("r")},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(&k.Theme)
		ui.Column(c.Key("root")).Width(400).Padding(20).Children(func() {
			k.Picker(c, "pk", "模型", "跟全局", &open, &query, "搜索名称或供应商", items)
		})
	}, 520, 520)
	tt.Frame()
	tt.Frame()
	if n := len(choiceInputs(tt)); n != 0 {
		t.Fatalf("收起时不该有输入框（入口和普通下拉一样）：%d 个", n)
	}
	trig := rects["pk"]
	if err := tt.Click("模型"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	ins := choiceInputs(tt)
	if len(ins) != 1 {
		t.Fatalf("展开后应只有入口那一格一个输入框，实际 %d 个", len(ins))
	}
	head := ins[0].Parent
	if head == nil || abs32(head.Box.X-trig.X) > .5 || abs32(head.Box.Y-trig.Y) > .5 || abs32(head.Box.W-trig.W) > .5 || abs32(head.Box.H-trig.H) > .5 {
		t.Fatalf("输入框那一行 %+v 应和入口 %+v 重合", head, trig)
	}
	if list := uitest.Tree(tt).Find("pk-list"); list == nil {
		t.Fatal("没有选项列表")
	} else {
		list.Walk(func(n *uitest.Node) {
			if n.Kind == 3 {
				t.Fatalf("选项区里不该再有搜索框：%s", n.Name())
			}
		})
		if list.Box.Y < trig.Y+trig.H-.5 {
			t.Fatalf("选项列表 %+v 应在入口那一行下面", list.Box)
		}
	}
	if !tt.Focused("模型") {
		t.Fatal("展开后光标该在入口那一格里")
	}
	tt.Type("deep")
	tt.Frame()
	tt.Frame()
	if query != "deep" {
		t.Fatalf("在入口那一格打字该改搜索字：%q", query)
	}
	listed := map[string]bool{} // 只看选项列表里的字（入口在底下还写着当前值“跟全局”）
	if list := uitest.Tree(tt).Find("pk-list"); list != nil {
		list.Walk(func(n *uitest.Node) {
			if n.Kind == 1 {
				listed[n.Text] = true
			}
		})
	}
	if listed["Agnes 2.5 Flash"] || listed["跟全局"] || !listed["DeepSeek V4.1 Flash"] || !listed["DeepSeek R2"] {
		t.Fatalf("筛选不对：%v", listed)
	}
	// 打字时高亮第一项；下一项、回车选中
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if picked != "r" {
		t.Fatalf("方向键加回车该选到第二项：%q", picked)
	}
	if open || query != "" {
		t.Fatalf("选完该收起并清掉搜索字：open=%v query=%q", open, query)
	}
	settle(tt)
	if n := len(choiceInputs(tt)); n != 0 {
		t.Fatalf("收起后不该留输入框：%d 个", n)
	}
}

// 异步搜索下拉也一样：入口那一格就是输入框，候选区里没有输入框，正在查、失败的说明也在同一块面板里。
func TestRemotePickerSearchLivesInTrigger(t *testing.T) {
	r := newPickRig(t)
	_, rects := collectSurfaces(r.k)
	r.results["haidian"] = haidian()
	r.frames()
	if n := len(choiceInputs(r.tt)); n != 0 {
		t.Fatalf("收起时不该有输入框：%d 个", n)
	}
	trig := rects["place"]
	r.focusInput()
	ins := choiceInputs(r.tt)
	if len(ins) != 1 {
		t.Fatalf("展开后应只有入口那一格一个输入框，实际 %d 个", len(ins))
	}
	if head := ins[0].Parent; head == nil || abs32(head.Box.Y-trig.Y) > .5 || abs32(head.Box.X-trig.X) > .5 || abs32(head.Box.W-trig.W) > .5 {
		t.Fatalf("输入框那一行 %+v 应和入口 %+v 重合", head, trig)
	}
	r.typeAndSettle("haidian")
	r.waitAsked(1)
	r.deliver()
	list := uitest.Tree(r.tt).Find("place-list")
	if list == nil {
		t.Fatalf("候选没出来：%q", r.tt.Texts())
	}
	list.Walk(func(n *uitest.Node) {
		if n.Kind == 3 {
			t.Fatalf("候选区里不该再有输入框：%s", n.Name())
		}
	})
	if list.Box.Y < trig.Y+trig.H-.5 {
		t.Fatalf("候选列表 %+v 应在入口那一行下面", list.Box)
	}
}

// 两种下拉是同一个样子：入口同高同圆角同一种“凹下去”；展开的面板和入口重合、同圆角；选项同行高、同圆角、同内距、
// 离面板边一样远；当前项右边都有对勾；面板不比入口宽。
func TestDropdownAndPickerShareOneLook(t *testing.T) {
	k := testKit()
	infos, rects := collectSurfaces(k)
	g := k.G
	ddOpen, pkOpen, q := false, false, ""
	items := []MenuItem{{Label: "跟全局", Action: func() {}}, {Label: "Agnes 2.5 Flash", Checked: true, Action: func() {}}, {Label: "DeepSeek V4.1 Flash", Action: func() {}}}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(&k.Theme)
		ui.Row(c.Key("root")).Padding(20).Gap(40).Children(func() {
			k.SettingSelect(c, "dd", "模式", &ddOpen, 1, []string{"跟随系统", "亮色", "夜间"}, func(int) {})
			k.Picker(c, "pk", "模型", "Agnes 2.5 Flash", &pkOpen, &q, "搜索", items)
		})
	}, 720, 400)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Frame()
	ddOpen, pkOpen = true, true
	settle(tt)
	settle(tt)
	for _, pair := range [][2]string{{"dd", "pk"}, {"dd-popup", "pk-popup"}, {"dd-1", "pk-item-1"}} {
		a, b := infos[pair[0]], infos[pair[1]]
		if a.Kind == "" || b.Kind == "" {
			t.Fatalf("%s / %s 没登记：%+v %+v", pair[0], pair[1], a, b)
		}
		if a.Kind != b.Kind || a.Radius != b.Radius || a.Inset != b.Inset {
			t.Errorf("%s %+v 和 %s %+v 应是同一种（种类、圆角、内距）", pair[0], a, pair[1], b)
		}
	}
	if infos["dd-popup"].Radius != g.Pill(g.RowHeight) {
		t.Errorf("面板圆角 %v 应是入口高度的一半 %v", infos["dd-popup"].Radius, g.Pill(g.RowHeight))
	}
	for _, key := range []string{"dd", "pk"} {
		tr, pn := rects[key], rects[key+"-popup"]
		if tr.H != g.RowHeight {
			t.Errorf("%s 入口高 %v，应为 %v", key, tr.H, g.RowHeight)
		}
		if abs32(tr.X-pn.X) > .5 || abs32(tr.Y-pn.Y) > .5 || abs32(tr.W-pn.W) > .5 {
			t.Errorf("%s 面板 %+v 应和入口 %+v 左、上、宽重合", key, pn, tr)
		}
	}
	ddItem, pkItem := rects["dd-1"], rects["pk-item-1"]
	if ddItem.H != g.HitSmall || pkItem.H != g.HitSmall {
		t.Errorf("选项行高 %v / %v，应都是 %v", ddItem.H, pkItem.H, g.HitSmall)
	}
	if dl, pl := ddItem.X-rects["dd-popup"].X, pkItem.X-rects["pk-popup"].X; abs32(dl-pl) > .5 || abs32(dl-g.SpaceTight) > .5 {
		t.Errorf("选项离面板左边 %v / %v，应都是 %v", dl, pl, g.SpaceTight)
	}
	// 当前项的对勾：两边都有一个图标贴在当前项右边
	for _, it := range []struct {
		name string
		row  ui.Rect
	}{{"dd", ddItem}, {"pk", pkItem}} {
		found := false
		uitest.Tree(tt).Walk(func(n *uitest.Node) {
			if n.Kind == 4 && n.Box.X > it.row.X+it.row.W/2 && n.Box.Y >= it.row.Y-.5 && n.Box.Y+n.Box.H <= it.row.Y+it.row.H+.5 {
				found = true
			}
		})
		if !found {
			t.Errorf("%s 当前项右边没有对勾", it.name)
		}
	}
}

// 两种下拉选项多到要滚动时都留出同宽的滚动条通道：选项、对勾都不压滚动条。
func TestDropdownAndPickerScrollGutterMatch(t *testing.T) {
	k := testKit()
	_, rects := collectSurfaces(k)
	ddOpen, pkOpen, q := false, false, ""
	var labels []string
	var items []MenuItem
	for i := 0; i < 14; i++ {
		l := fmt.Sprintf("选项 %02d", i+1)
		labels = append(labels, l)
		items = append(items, MenuItem{Label: l, Checked: i == 0, Action: func() {}})
	}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(&k.Theme)
		ui.Row(c.Key("root")).Padding(20).Gap(40).Children(func() {
			k.Dropdown(c, "dd", "甲", &ddOpen, 0, labels, func(int) {}, nil).Width(k.G.ControlWide)
			k.Picker(c, "pk", "乙", labels[0], &pkOpen, &q, "搜索", items)
		})
	}, 760, 700)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	ddOpen, pkOpen = true, true
	settle(tt)
	settle(tt)
	root := uitest.Tree(tt)
	for _, it := range []struct{ list, item string }{{"dd-list", "dd-0"}, {"pk-list", "pk-item-0"}} {
		scroll := root.Find(it.list)
		if scroll == nil {
			t.Fatalf("找不到 %s", it.list)
		}
		gutter := root.Find(it.list + "-gutter")
		if gutter == nil || abs32(gutter.Box.W-k.scrollbarGutter()) > .5 {
			t.Fatalf("%s 没留滚动条通道：%+v", it.list, gutter)
		}
		trackX := scrollbarTrackX(k, scroll.Box)
		if r := rects[it.item]; r.W <= 0 || r.X+r.W > trackX+.01 {
			t.Errorf("%s 当前项 %+v 压进滚动条轨道 %.2f", it.item, r, trackX)
		}
	}
	if a, b := rects["dd-0"].W, rects["pk-item-0"].W; abs32(a-b) > .5 {
		t.Errorf("两种下拉同宽时选项行宽 %v / %v 应一样", a, b)
	}
}
