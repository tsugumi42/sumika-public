package winshell

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/chatui"
)

// 下拉族：Dropdown、SettingSelect（不带搜索）和 Picker、RemotePicker（带搜索）是同一个控件（主人 2026-12-03：
// 有搜索和没搜索的下拉长得要一样；搜索和输入框是同一类东西，搜索就在入口那一格里打，面板里不再另放搜索框）。
//
//	入口 choiceTrigger：凹下去的胶囊，当前值 + 右边的箭头；带搜索的收起时和不带搜索的一模一样。
//	展开 growChoice：入口自己往下长（下面放不下就往上长），高度用“利落”弹簧不过冲，箭头转 180°，入口在最初四分之一里淡出。
//	面板 choiceShell：贴着入口、同宽、同圆角（入口高度的一半），浮层档的玻璃和阴影，边线和入口同一条里侧细线；
//	  顶上一行 choiceHead 和入口重合：不带搜索的是当前值，带搜索的就是输入框（打开即聚焦，直接打字筛选）。
//	选项 choiceRow：同一种行高、内距、圆角（面板圆角 − 内距，同心）、悬停浅底、当前项强调色浅底加对勾；
//	  选项区按全高排好，长的过程中只是被面板露出来，不随面板高度重排；要滚动时右边留出滚动条通道（scrollListBody）。
//	收起：面板原样淡出（不缩、不挪、不重排），入口在底下直接回到收起的样子。
//	  以前不带搜索的下拉收起时另搭一份面板接着缩，可里面的行没放进那份面板，铺满整窗画在窗口左上角，收起那一下字就闪到别处（2026-12-03 主人试用）。

// dropdownRows 是下拉面板不滚动时最多放几行。
const dropdownRows = 10

// remoteRows 是异步搜索下拉最多露几行候选，再多就滚动。
const remoteRows = 6

// choiceState 是下拉族一份的记忆（按键记）。
type choiceState struct {
	anchor  ui.Handle      // 入口：面板和它同宽，朝上朝下按它量
	up      bool           // 往上长：收起时定，长的过程中不翻面
	full    bool           // 这一次展开已经长到位：之后选项变多变少高度直接跟上，不再从头长、从头淡入
	last    choiceGrow     // 最近一帧展开的样子：Dropdown 收起淡出时照它画
	hi      int            // Dropdown 最近一帧高亮的项：淡出时照样画
	scroll  ui.ScrollState // 选项列表滚到哪：展开和淡出共用，淡出时不跳回顶上
	body    ui.Handle      // 带搜索的：选项区，量它本来多高
	cbOpen  bool           // 带搜索的：输入框的候选已经打开过（之后它自己关了，就是 Esc、点了外面或选中了）
	closing bool           // 带搜索的：要收起了，这一帧顶上一行先换成入口的样子
	back    bool           // 带搜索的：收起时焦点回到入口（Esc、选中；点了外面不抢）
}

func (k *Kit) choice(key string) *choiceState {
	if k.choices == nil {
		k.choices = map[string]*choiceState{}
	}
	cs := k.choices[key]
	if cs == nil {
		cs = &choiceState{hi: -1}
		k.choices[key] = cs
	}
	return cs
}

// choiceGrow 是一帧里展开到哪：面板的高、箭头的角度、长了几成、入口还剩几成不透明、朝不朝上。
type choiceGrow struct {
	h, turn, grown, veil float32
	up                   bool
}

// growChoice 算展开：host 是一直在的入口（通道挂在它上面），fullH 是长到位的高，need 是收起时判断下面放不放得下要的高（入口以外）。
// 收起时通道直接回到入口的高：收起由面板的淡出接手，入口在底下立刻是收起的样子，下次展开还从入口的高长起。
func (k *Kit) growChoice(c *ui.Context, cs *choiceState, host ui.Element, open bool, fullH, need float32) choiceGrow {
	rowH := k.G.RowHeight
	if !open {
		host.Jump("grow", rowH)
		host.Jump("turn", 0)
		cs.full = false
		if b := cs.anchor.Bounds(c); b.H > 0 {
			_, vh := c.Size()
			below, above := vh-(b.Y+b.H), b.Y
			cs.up = below < need && above > below
		}
		return choiceGrow{h: rowH, veil: 1, up: cs.up}
	}
	// 长到位以后选项区再变高变矮（打字筛选、候选异步到了）：高度直接跟上，新来的候选立刻看得见、点得到
	var h float32
	if cs.full {
		h = host.Jump("grow", fullH)
	} else {
		h = host.AnimateTo("grow", fullH, DropdownGrow)
	}
	turn := host.AnimateTo("turn", 180, DropdownGrow)
	grown := float32(1)
	if !cs.full && fullH-rowH > .5 {
		grown = max(0, min((h-rowH)/(fullH-rowH), 1))
	}
	if grown >= 1 || h >= fullH-.5 {
		cs.full, grown = true, 1
	}
	// 面板的底（玻璃、阴影、边线）在最初的四分之一里淡入，入口同时淡出：展开的那一刻和普通入口一模一样
	gr := choiceGrow{h: h, turn: turn, grown: grown, veil: 1 - min(grown*4, 1), up: cs.up}
	cs.last = gr
	return gr
}

// choiceTrigger 给下拉族的入口上样子：单行胶囊，“凹下去”，当前值加箭头；muted 时当前值是弱一档的“没设”。
// 面板的边线和它同色同粗（Palette.Line 1），面板顶上一行和它重合。
func (k *Kit) choiceTrigger(c *ui.Context, key, value string, muted bool, trigger ui.Element, cs *choiceState, gr choiceGrow) {
	g, p := k.G, k.P
	trigger.Height(g.RowHeight).Gap(g.SpaceSmall).Radius(g.Pill(g.RowHeight)).AlignItems(ui.Center).Shrink(1).MinWidth(0).Bind(&cs.anchor)
	k.pillPadding(trigger, g.FieldInset)
	k.Sunken(trigger)
	if gr.veil < 1 {
		trigger.Opacity(max(gr.veil, 0))
	}
	trigger.Children(func() {
		t := ui.Text(c, value).FontSize(g.LabelSize).FixedLineHeight(g.MetaLine).SingleLine().Grow(1).MinWidth(0)
		if muted {
			t.TextColor(p.Muted)
		}
		ui.Icon(c, chatui.Icon("down", false)).Size(g.IconSmall, g.IconSmall).Shrink(0).Rotate(gr.turn)
	})
	k.surface(c, trigger, key, "choice", g.Pill(g.RowHeight), g.FieldInset)
}

// choiceShell 给展开的面板上样子：贴着入口长（朝上时底边贴着入口）、和入口同宽同圆角，浮层档的玻璃、阴影和里侧细线。
// fade 是收起淡出走到哪（展开时是 1）。
func (k *Kit) choiceShell(c *ui.Context, key string, panel, host ui.Element, cs *choiceState, gr choiceGrow, fade float32) {
	g, p := k.G, k.P
	radius := g.Pill(g.RowHeight)
	at, self := ui.AnchorTopStart, ui.AnchorTopStart
	if gr.up {
		at, self = ui.AnchorBottomStart, ui.AnchorBottomStart
		panel.Justify(ui.End)
	}
	// 滚动条只给里面的选项列表；长的过程中面板自己装不下，不显示
	panel.AttachTo(host, at, self).Height(gr.h).Radius(radius).Clip().Scrollbars(false)
	if w := cs.anchor.Bounds(c).W; w > 0 {
		panel.Width(w)
	}
	if a := (1 - gr.veil) * fade; a < 1 {
		panel.Opacity(max(a, 0))
	}
	k.Glass(panel, LevelFloat, k.T.C.Float)
	k.FloatShadow(panel)
	panel.InsetShadow(0, 0, 0, sunkenRing, p.Line) // 不占布局：入口和第一行才对得齐
	k.surface(c, panel, key+"-popup", "choice-popup", radius, g.SpaceTight)
}

// choiceHead 是面板顶上和入口重合的那一行：content 画左边（当前值或输入框），右边是转过去的箭头。
func (k *Kit) choiceHead(c *ui.Context, key string, gr choiceGrow, content func()) ui.Element {
	g := k.G
	row := ui.Row(c.Key(key + "-head")).FillWidth().Height(g.RowHeight).Shrink(0).Gap(g.SpaceSmall).AlignItems(ui.Center)
	k.pillPadding(row, g.FieldInset)
	row.Children(func() {
		content()
		ui.Icon(c, chatui.Icon("down", false)).Size(g.IconSmall, g.IconSmall).Shrink(0).Rotate(gr.turn)
	})
	return row
}

// choiceRow 给下拉族的一个选项上样子：行高 HitSmall、四边 ControlInset、圆角和面板同心；当前项是强调色浅底加右边的对勾，
// 高亮（悬停、方向键）是浅底。字不换行；入口和面板按最长的选项定宽（dropdownFitWidth），切换选项不截断。
func (k *Kit) choiceRow(c *ui.Context, row ui.Element, id string, it MenuItem, highlighted bool, font string) {
	g, p := k.G, k.P
	r := g.Inner(g.Pill(g.RowHeight), g.SpaceTight)
	ink := p.Ink
	if it.Danger {
		ink = k.T.C.DangerText
	}
	row.Height(g.HitSmall).Shrink(0).MinWidth(g.HitSmall).Padding(g.ControlInset).Gap(g.SpaceSmall).AlignItems(ui.Center).Radius(r).TextColor(ink)
	switch {
	case it.Disabled:
		row.Opacity(DisabledAlpha)
	case it.Checked:
		k.selectBg(row, selTag) // 当前项和筛选片的选中同一种强调
	case highlighted:
		row.Background(p.Hover)
	}
	row.Children(func() {
		if it.Icon != nil {
			ui.Icon(c, it.Icon).Size(g.IconSmall, g.IconSmall).Shrink(0)
		}
		t := ui.Text(c, it.Label).FontSize(g.LabelSize).FixedLineHeight(g.MetaLine).SingleLine().Grow(1).MinWidth(0)
		if font != "" { // 每一项用它自己的字体画，选之前就看得到样子
			t.Font(font)
		}
		if it.Trailing != "" {
			ui.Text(c, it.Trailing).FontSize(g.MetaSize).FixedLineHeight(g.MetaLine).TextColor(p.Meta).SingleLine().Shrink(1).MinWidth(0)
		}
		if it.Checked {
			ui.Icon(c, IconCheck).Size(g.IconSmall, g.IconSmall).TextColor(p.Accent).Shrink(0)
		}
	})
	k.surface(c, row, id, "choice-item", r, g.ControlInset)
}

// scrollbarGutter 是滚动容器里为竖向滚动条留出的右侧空位（轨道宽 + 呼吸缝），避免滚动条压住选项高亮底、勾选图标或右对齐文字。
func (k *Kit) scrollbarGutter() float32 {
	st := ui.ScrollbarStyle{}.Resolve(&k.Theme)
	return st.TrackWidth + k.G.SpaceMicro
}

// scrollListBody 在 ui.Scroll 内部排内容：需要滚动时在右侧显式留出滚动条通道，四边 padding 保持同档且选项永不与滚动条重叠。
func (k *Kit) scrollListBody(c *ui.Context, key string, scrolls bool, items func()) {
	g := k.G
	if scrolls {
		ui.Row(c.Key(key + "-body")).FillWidth().Children(func() {
			ui.Column(c.Key(key + "-items")).Grow(1).MinWidth(0).Gap(g.SpaceTight).Children(items)
			ui.Box(c.Key(key + "-gutter")).Width(k.scrollbarGutter()).Shrink(0).PassThrough()
		})
		return
	}
	ui.Column(c.Key(key + "-items")).FillWidth().Gap(g.SpaceTight).Children(items)
}

// dropdownFitWidth 计算下拉入口和弹出面板展示全部候选项所需的自然最小宽度（选项行带当前项的对勾），避免选短字时入口过窄、打开后截断较长候选项。
func (k *Kit) dropdownFitWidth(items []string, scrolls bool) float32 {
	g := k.G
	var maxText float32
	for _, it := range items {
		if w := labelWidth(it, g.LabelSize); w > maxText {
			maxText = w
		}
	}
	maxText += g.SpaceTight
	trigNeed := 2*g.FieldInset + maxText + g.SpaceSmall + g.IconSmall
	popNeed := 2*g.SpaceTight + 2*g.ControlInset + maxText + g.SpaceSmall + g.IconSmall
	if scrolls {
		popNeed += k.scrollbarGutter()
	}
	return min(max(trigNeed, popNeed, g.HitRegular*2), g.ControlWide)
}

// DropdownHeight 是 n 个选项的下拉展开后的高度（入口那一行加选项区，最多放 dropdownRows 行，再多在里面滚动）。
// 页面要给展开的下拉留位置、测试量终点，都用它。
func (k *Kit) DropdownHeight(n int) float32 {
	g := k.G
	rows := min(n, dropdownRows)
	if rows <= 0 {
		return g.RowHeight
	}
	return g.RowHeight + g.SpaceTight + float32(rows)*g.HitSmall + float32(rows-1)*g.SpaceTight + g.SpaceTight
}

// Dropdown 是下拉选择：收起时是一个凹下去的胶囊入口，展开时是这个入口自己往下长（下面放不下就往上长），收起时面板原样淡出。
// items 是选项文字，current 是当前选中的下标，选了别的调 onChoose。open 由调用方持有（每个下拉一份）。
// 方向键上下、回车选中、Esc 收起和焦点回到入口都是 mygo MenuBase 的。
func (k *Kit) Dropdown(c *ui.Context, key, label string, open *bool, current int, items []string, onChoose func(i int), itemFont func(i int) string) ui.Element {
	g := k.G
	m := ui.MenuBase(c.Key(key), open)
	cur := ""
	if current >= 0 && current < len(items) {
		cur = items[current]
	}
	rowH := g.RowHeight
	rows := min(len(items), dropdownRows)
	listH := float32(rows)*g.HitSmall + float32(max(rows-1, 0))*g.SpaceTight
	scrolls := len(items) > dropdownRows
	fullH := k.DropdownHeight(len(items))
	cs := k.choice(key)
	gr := k.growChoice(c, cs, m.Trigger, *open, fullH, fullH-rowH)
	m.Trigger.Label(label)
	k.choiceTrigger(c, key, cur, false, m.Trigger, cs, gr)
	m.Trigger.MinWidth(k.dropdownFitWidth(items, scrolls))
	// 收起淡出：真菜单一关，这里按最后展开的样子摆一份一样的面板，原地淡掉，不收点击和焦点
	fade := float32(1)
	if *open {
		m.Trigger.Jump("fade", 1)
	} else {
		fade = m.Trigger.AnimateTo("fade", 0, DropdownFade)
	}
	// body 搭面板：顶上一行是入口的复刻，下面是选项；朝上长时倒过来，入口在最下面。live 为假是淡出时的摆设。
	body := func(panel ui.Element, live bool, gr choiceGrow, fade float32) {
		k.choiceShell(c, key, panel, m.Trigger, cs, gr, fade)
		head := func() {
			row := k.choiceHead(c, key, gr, func() {
				ui.Text(c, cur).FontSize(g.LabelSize).FixedLineHeight(g.MetaLine).SingleLine().Grow(1).MinWidth(0)
			})
			row.Label(label)
			if live {
				row.OnClick(func() { *open = false })
			}
		}
		list := func() {
			if rows == 0 {
				return
			}
			box := ui.Column(c.Key(key + "-opts")).FillWidth().Height(fullH - rowH).Shrink(0).Padding(g.SpaceTight)
			if gr.grown < 1 {
				box.Opacity(gr.grown) // 选项的字跟着长出来慢慢显
			}
			box.Children(func() {
				ui.Scroll(c.Key(key + "-list")).FillWidth().Height(listH).Shrink(0).TrackScroll(&cs.scroll).Children(func() {
					k.scrollListBody(c, key+"-list", scrolls, func() {
						if live {
							cs.hi = -1
						}
						for i, it := range items {
							var row ui.Element
							if live {
								row = m.Item().Label(it)
								k.StaggerIn(c, row, i, len(items), !cs.full) // 展开时选项一个接一个淡入（长到位以后不再放；淡出的摆设不动）
								if row.Highlighted() {
									cs.hi = i
								}
							} else {
								row = ui.Row(c.Key(key + "-ghost-" + strconv.Itoa(i)))
							}
							font := ""
							if itemFont != nil {
								font = itemFont(i)
							}
							k.choiceRow(c, row, key+"-"+strconv.Itoa(i), MenuItem{Label: it, Checked: i == current}, cs.hi == i, font)
							if live && row.Clicked() && i != current {
								onChoose(i)
							}
						}
					})
				})
			})
		}
		if gr.up {
			list()
			head()
		} else {
			head()
			list()
		}
	}
	if *open {
		m.Popup(func(panel ui.Element) { body(panel, true, gr, 1) })
	} else if fade > .01 {
		ui.Overlay(c, func() {
			settled := cs.last
			settled.turn = 0 // 顶上一行和底下的入口一字不差（当前值已经是新选的，箭头朝下），淡出时不叠出两行
			ghost := ui.Column(c.Key(key + "-ghost"))
			ghost.Children(func() { body(ghost, false, settled, fade) }) // 行要放进这份面板里，不然铺满整窗画在左上角
		})
	}
	return m.Trigger
}

// SettingSelect 是设置行右边的下拉：入口至少宽 SettingsSelectWidth，候选项更长时按内容适度放宽（封顶 ControlWide），切换选项不变宽且不截断。
func (k *Kit) SettingSelect(c *ui.Context, key, label string, open *bool, current int, items []string, onChoose func(i int)) {
	w := max(k.G.SettingsSelectWidth, k.dropdownFitWidth(items, len(items) > dropdownRows))
	k.Dropdown(c, key, label, open, current, items, onChoose, nil).Width(w)
}

// comboSpec 是带搜索的下拉（Picker、RemotePicker）共用那一份要的东西。
type comboSpec struct {
	Key, Label  string
	Value       string // 收起时入口里写的：当前值，或“没设”的提示
	Muted       bool   // Value 是“没设”的提示：弱一档
	Placeholder string // 展开后输入框里还没打字时的提示
	Text        *string
	Open        *bool
	Disabled    bool
	Width       float32 // 入口定宽；0 = 占满所在行剩下的宽
	HasBody     bool    // 现在选项区有没有东西（候选、没有匹配、正在查、失败）
	Estimate    float32 // 还没量到选项区多高时先按它长
	Need        float32 // 收起时判断下面放不放得下要的高（入口以外）
	List        func(cb ui.ComboboxParts)
	OnChosen    func(id string)
	OnClose     func() // 收起时（Esc、点了外面、选中）：清掉搜索字，入口回到当前值
}

// combo 是带搜索的下拉：入口、展开、面板和 Dropdown 一样；面板顶上那一行就是输入框，打开即聚焦，打字直接筛选下面的选项。
// 输入框、方向键上下、回车、鼠标点选、Esc 和点外面收起都是 mygo 的 ComboboxBase；选项在它的候选浮层里，叠在面板的选项区上，
// 和面板一起长、一起淡出。
func (k *Kit) combo(c *ui.Context, o comboSpec) {
	g, p := k.G, k.P
	cs := k.choice(o.Key)
	if o.Disabled {
		*o.Open = false
	}
	trigger := ui.ButtonBase(c.Key(o.Key)).Label(o.Label).Disabled(o.Disabled).OnClick(func() { *o.Open = true })
	rowH := g.RowHeight
	bodyH := float32(0)
	if o.HasBody {
		bodyH = o.Estimate
		if h := cs.body.Bounds(c).H; h > 0 {
			bodyH = h
		}
	}
	gr := k.growChoice(c, cs, trigger, *o.Open, rowH+bodyH, o.Need)
	k.choiceTrigger(c, o.Key, o.Value, o.Muted, trigger, cs, gr)
	if o.Width > 0 {
		trigger.Width(o.Width)
	} else {
		trigger.Grow(1)
	}
	if o.Disabled {
		trigger.Opacity(DisabledAlpha)
	}
	if !*o.Open {
		cs.cbOpen, cs.closing = false, false
		return
	}
	reduce := c.Preferences().ReduceMotion
	// 要收起（选中、Esc、点了外面）：先清掉搜索字，下一帧把顶上一行换成和入口一模一样的当前值再收，
	// 面板照那一帧原地淡出，底下的入口和它一字不差，不会两行字叠着淡变。back：Esc、选中时焦点回到入口（点了外面不抢焦点）。
	closeSoon := func(back bool) {
		cs.closing, cs.back = true, back
		if o.OnClose != nil {
			o.OnClose()
		}
	}
	ui.Overlay(c, func() {
		shell := ui.Column(c.Key(o.Key + "-panel"))
		k.choiceShell(c, o.Key, shell, trigger, cs, gr, 1)
		if !reduce { // 收起时 mygo 拷贝最后一帧原地淡出；减少动态效果时直接拿掉，和 Dropdown 一样
			shell.Transition(DropdownExit)
		}
		shell.Children(func() {
			if cs.closing {
				settled := gr
				settled.turn = 0 // 箭头也和入口一样朝下
				k.choiceHead(c, o.Key, settled, func() {
					t := ui.Text(c.Key(o.Key+"-settled"), o.Value).FontSize(g.LabelSize).FixedLineHeight(g.MetaLine).SingleLine().Grow(1).MinWidth(0)
					if o.Muted {
						t.TextColor(p.Muted)
					}
				})
				if cs.back {
					trigger.Focus()
				}
				*o.Open, cs.cbOpen, cs.closing = false, false, false
				return
			}
			var cb ui.ComboboxParts
			head := k.choiceHead(c, o.Key, gr, func() {
				cb = ui.ComboboxBase(c.Key(o.Key+"-input"), o.Text)
				// 输入框本身透明、和入口的字同一个起点：收起的入口和展开的输入框在同一格里
				cb.Input.Label(o.Label).Placeholder(o.Placeholder).PlaceholderColor(p.Muted).FontSize(g.LabelSize).FixedLineHeight(g.MetaLine).
					Grow(1).MinWidth(0).FocusRing(false)
			})
			if !cs.cbOpen { // 刚展开：光标进输入框，候选直接列出来
				cb.Input.Focus()
				cb.SetOpen(true)
				cs.cbOpen = true
			}
			cb.Popup(func(list ui.Element) {
				at, self := ui.AnchorBottomStart, ui.AnchorTopStart
				if gr.up {
					at, self = ui.AnchorTopStart, ui.AnchorBottomStart
					list.Justify(ui.End)
				}
				list.AttachTo(head, at, self).Height(max(gr.h-rowH, 0)).Clip().Scrollbars(false)
				if w := cs.anchor.Bounds(c).W; w > 0 {
					list.Width(w)
				}
				if a := (1 - gr.veil) * gr.grown; a < 1 {
					list.Opacity(max(a, 0)) // 选项的字跟着长出来慢慢显
				}
				if !reduce {
					list.Transition(DropdownExit)
				}
				if !o.HasBody {
					return
				}
				ui.Column(c.Key(o.Key + "-body")).FillWidth().Shrink(0).Padding(g.SpaceTight).Gap(g.SpaceTight).Bind(&cs.body).Children(func() { o.List(cb) })
			})
			if id, ok := cb.Chosen(); ok {
				if o.OnChosen != nil { // 先交出选中的项，再收起（收起会清掉搜索字和候选）
					o.OnChosen(id)
				}
				closeSoon(true)
			} else if !cb.Open() {
				closeSoon(cb.Input.Focused())
			}
		})
	})
}

// Picker 是带搜索的分组下拉（选模型这种选项多的）：收起时和普通下拉一样；点开后入口那一格就是搜索框，
// 打字按名字和分组筛，下面按组列出来。value 是当前值，hint 是没有当前值时输入框里的提示。
func (k *Kit) Picker(c *ui.Context, key, label, value string, open *bool, query *string, hint string, items []MenuItem) {
	g, p := k.G, k.P
	if !*open {
		*query = ""
	}
	shown := filterMenuItems(items, *query)
	maxListH := g.HitSmall*dropdownRows + g.SpaceTight*float32(dropdownRows-1)
	ch := k.menuContentHeight(shown)
	if len(shown) == 0 {
		ch = g.HitSmall // “没有匹配的选项”一行
	}
	placeholder := value
	if placeholder == "" {
		placeholder = hint
	}
	k.combo(c, comboSpec{
		Key: key, Label: label, Value: value, Placeholder: placeholder, Text: query, Open: open, Width: g.ControlWide, // 选项的名字长，入口和面板都定宽
		HasBody: true, Estimate: 2*g.SpaceTight + min(ch, maxListH), Need: 2*g.SpaceTight + min(k.menuContentHeight(items), maxListH),
		List: func(cb ui.ComboboxParts) {
			list := ui.Scroll(c.Key(key + "-list")).FillWidth().MaxHeight(maxListH)
			scrolls := ch > maxListH+.5 || (list.Bounds().H > 0 && ch > list.Bounds().H+.5)
			list.Children(func() {
				k.scrollListBody(c, key+"-list", scrolls, func() {
					if len(shown) == 0 {
						ui.Text(c.Key(key+"-empty"), "没有匹配的选项").FontSize(g.LabelSize).FixedLineHeight(g.MetaLine).TextColor(p.Muted).SingleLine().Padding(g.ControlInset)
					}
					group := ""
					for i, it := range shown {
						if it.Group != group {
							group = it.Group
							if group != "" {
								ui.Text(c.Key(fmt.Sprint(key, "-group-", i)), group).FontSize(g.MetaSize).FixedLineHeight(g.MetaLine).TextColor(p.Meta).SingleLine().Padding(g.SpaceTight, g.ControlInset, 0, g.ControlInset)
							}
						}
						row := cb.Item(strconv.Itoa(i))
						k.StaggerIn(c, row, i, len(shown), !k.choice(key).full) // 和 Dropdown 一样只在展开时错开淡入；打字筛出来的行直接出现
						k.choiceRow(c, row, key+"-item-"+strconv.Itoa(i), it, row.Highlighted(), "")
					}
				})
			})
		},
		OnChosen: func(id string) {
			if i, err := strconv.Atoi(id); err == nil && i >= 0 && i < len(shown) && shown[i].Action != nil && !shown[i].Disabled {
				shown[i].Action()
			}
		},
		OnClose: func() { *query = "" },
	})
}

// filterMenuItems 按名字和分组筛，不分大小写。
func filterMenuItems(items []MenuItem, query string) []MenuItem {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return items
	}
	var out []MenuItem
	for _, it := range items {
		if strings.Contains(strings.ToLower(it.Label), q) || strings.Contains(strings.ToLower(it.Group), q) {
			out = append(out, it)
		}
	}
	return out
}
