package main

// 新界面的设置页接线：winshell 画双分组左栏、跨页搜索和卡片式内容区；
// 7 个分类分两组（常用：链接解析 / QQ 与接入 / 模型与角色；系统与更多：外观 / 记忆与提醒 / 数据与系统 / 工具与实验），
// 默认落在高频第一页“链接解析”，隐藏所有尚未启用的死项（可在数据与系统 → 诊断与开发者里打开）。
// 这个文件和 workbench_*.go 一样不许直接 import 任何组件库、不许调旧主题桥（archcheck/newui_test.go）。

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/chatui"
	"sumika-native/internal/desksettings"
	"sumika-native/internal/winshell"
)

// 旧设置页的 8 个分类下标：保留给 settingPage 与兼容入口，不再维护第二套旧设置外壳。
const (
	tabLook = iota
	tabModels
	tabMemory
	tabTools
	tabAccounts
	tabNotify
	tabData
	tabPlugins
)

// 面板材质三档：名字存进桌面设置，标签给设置页。
var (
	panelMaterialNames  = []string{desksettings.MaterialLiquid, desksettings.MaterialBlur, desksettings.MaterialSolid}
	panelMaterialLabels = []string{"液态玻璃", "磨砂", "实色"}
)

func panelMaterialIndex(name string) int {
	for i, n := range panelMaterialNames {
		if n == name {
			return i
		}
	}
	return 0 // 没设或坏值：液态玻璃
}

// 新界面设置页的 7 个分类 ID。
const (
	wbCatLinks      = "links"
	wbCatQQ         = "qq"
	wbCatModels     = "models"
	wbCatAppearance = "appearance"
	wbCatMemory     = "memory"
	wbCatData       = "data"
	wbCatTools      = "tools"
)

type wbSettingCategoryDef struct {
	id, label, icon, group string
	legacyTab              int
}

// wbSettingsDefs 是新界面设置页双分组 IA 的唯一数据源：顺序就是左栏顺序。
var wbSettingsDefs = []wbSettingCategoryDef{
	{id: wbCatLinks, label: "链接解析", icon: "link", group: "常用", legacyTab: tabPlugins},
	{id: wbCatQQ, label: "QQ 与接入", icon: "qq", group: "常用", legacyTab: tabAccounts},
	{id: wbCatModels, label: "模型与角色", icon: "ai", group: "常用", legacyTab: tabModels},
	{id: wbCatAppearance, label: "外观", icon: "palette", group: "系统与更多", legacyTab: tabLook},
	{id: wbCatMemory, label: "记忆与提醒", icon: "brain", group: "系统与更多", legacyTab: tabMemory},
	{id: wbCatData, label: "数据与系统", icon: "folder", group: "系统与更多", legacyTab: tabData},
	{id: wbCatTools, label: "工具与实验", icon: "tool", group: "系统与更多", legacyTab: tabTools},
}

const wbLookSaveDelay = 500 * time.Millisecond

func wbCatDef(id string) (wbSettingCategoryDef, bool) {
	for _, d := range wbSettingsDefs {
		if d.id == id {
			return d, true
		}
	}
	return wbSettingCategoryDef{}, false
}

func wbCatForLegacyTab(tab int) string {
	switch tab {
	case tabPlugins:
		return wbCatLinks
	case tabAccounts:
		return wbCatQQ
	case tabModels:
		return wbCatModels
	case tabLook:
		return wbCatAppearance
	case tabMemory, tabNotify:
		return wbCatMemory
	case tabData:
		return wbCatData
	case tabTools:
		return wbCatTools
	}
	return wbCatLinks
}

// openWorkbenchSettings 跳到设置页的指定新分类，并同步旧 realTab 字段。
func (a *app) openWorkbenchSettings(catID string) {
	a.rail = 4
	a.selectWorkbenchSettingsTab(catID)
}

func (a *app) selectWorkbenchSettingsTab(catID string) {
	def, ok := wbCatDef(catID)
	if !ok {
		def = wbSettingsDefs[0]
	}
	w := &a.workbench.shell
	w.settingsTab = def.id
	a.realTab = def.legacyTab
	w.lastRealTab = def.legacyTab
	a.remindUI.page = false
	a.loopsUI.page = false
}

// activeWorkbenchSettingsTab 返回当前应该展示的新设置分类。
// 首次进入且外部没指定其他分类时默认落在第一页“链接解析”；若外部代码或测试改了 a.realTab / remindUI.page / loopsUI.page 则跟着切过去。
func (a *app) activeWorkbenchSettingsTab() string {
	w := &a.workbench.shell
	if a.remindUI.page {
		w.settingsTab = wbCatMemory
		a.remindUI.page = false
	} else if a.loopsUI.page {
		w.settingsTab = wbCatTools
		a.loopsUI.page = false
	} else if a.realTab != w.lastRealTab {
		w.settingsTab = wbCatForLegacyTab(a.realTab)
		w.lastRealTab = a.realTab
	}
	if _, ok := wbCatDef(w.settingsTab); !ok {
		w.settingsTab = wbCatLinks
		w.lastRealTab = a.realTab
	}
	return w.settingsTab
}

func (a *app) wbSettingsSpec(c *ui.Context, kit *winshell.Kit) *winshell.SettingsSpec {
	w := &a.workbench.shell
	selected := a.activeWorkbenchSettingsTab()
	def, _ := wbCatDef(selected)

	// 离开不需要后台状态的分类时收起对应资源（免费接口和所在地在“记忆与提醒”页用）
	if selected != wbCatModels && selected != wbCatLinks {
		a.models.leave()
	}
	if selected != wbCatMemory {
		a.embedUI.asked = false
		a.lifeSettings.leave()
		a.linkSettings.free.leave()
	}
	if selected != wbCatLinks && selected != wbCatData {
		a.linkSettings.leaveLinks()
	}

	cats := make([]winshell.Category, 0, len(wbSettingsDefs))
	for _, d := range wbSettingsDefs {
		cats = append(cats, winshell.Category{
			ID:    d.id,
			Label: d.label,
			Icon:  chatui.Icon(d.icon, false),
			Group: d.group,
		})
	}
	return &winshell.SettingsSpec{
		Categories:    cats,
		Selected:      selected,
		OnSelect:      a.selectWorkbenchSettingsTab,
		Search:        &w.settingsSearch,
		SearchResults: a.wbSearchSettings,
		Title:         def.label,
		Content: func() {
			switch selected {
			case wbCatLinks:
				a.wbLinksPage(c, kit)
			case wbCatQQ:
				a.wbQQPage(c, kit)
			case wbCatModels:
				a.wbModelsPage(c, kit)
			case wbCatAppearance:
				a.wbAppearance(c, kit)
			case wbCatMemory:
				a.wbMemoryPage(c, kit)
			case wbCatData:
				a.wbDataPage(c, kit)
			case wbCatTools:
				a.wbToolsPage(c, kit)
			}
		},
	}
}

// wbLegacySettings 让旧界面外壳（MainViewLegacy）的“设置”入口也复用新界面的 7 分类设置面板，不再保留旧设置外壳。
func (a *app) wbLegacySettings(c *ui.Context) {
	kit := a.wbKit(a.look.dark, c.Theme().Font)
	c.SetTheme(&kit.Theme)
	sp := a.wbSettingsSpec(c, kit)
	_, h := c.Size()
	if h <= 0 {
		h = 900
	}
	kit.SettingsPane(c, "legacy-wb-settings", winshell.SettingsPaneSpec{
		Categories: sp.Categories,
		Selected:   sp.Selected,
		OnSelect:   sp.OnSelect,
		Height:     h,
		Content:    sp.Content,
	})
}

// wbCardBody 是 SettingGroup 卡片里的统一内容列：左右留 SettingsInsetX、项之间隔 SpaceSmall，
// 让 Row / ValueRow / DisclosureRow / SliderRow 在分组卡片里四边对齐且不越界。
func wbCardBody(c *ui.Context, kit *winshell.Kit, key string, body func()) {
	g := kit.G
	ui.Column(c.Key(key)).FillWidth().Padding(g.SpaceSmall, g.SettingsInsetX).Gap(g.SpaceSmall).Children(body)
}

var wbModes = []string{"system", "light", "night"}

func modeIndex(mode string) int {
	for i, m := range wbModes {
		if m == mode {
			return i
		}
	}
	return 0
}

// lookFromDesk、lookToDesk 在桌面设置里存的外观和 chatui 的设置之间转换（字号走桌面主题，深浅每帧带进来）。
func lookFromDesk(l desksettings.Look) chatui.Settings {
	s := chatui.DefaultSettings()
	s.Radius, s.Density, s.Neutral, s.Wallpaper, s.Ligatures = l.Radius, l.Density, chatui.Neutral(l.Neutral), l.Wallpaper, l.Ligatures
	return s
}

func (a *app) lookToDesk(s chatui.Settings) desksettings.Look {
	l := desksettings.Look{Radius: s.Radius, Density: s.Density, Neutral: int(s.Neutral), Wallpaper: s.Wallpaper, Ligatures: s.Ligatures, GroupWidth: 100, PrivateWidth: 0}
	if p := a.workbench.shell.widthPct; p[0] != 0 {
		l.PrivateWidth = p[0]
	}
	if p := a.workbench.shell.widthPct; p[1] != 0 {
		l.GroupWidth = p[1]
	}
	return l
}

// wbLookChanged 记下外观改了：之后 500 毫秒没再动就写进桌面设置（拖滑块不会一帧写一次）。
func (a *app) wbLookChanged(c *ui.Context) {
	w := &a.workbench.shell
	w.lookDirty, w.lookAt = true, c.Now()
	w.lookTrack.rearm()
	c.After(wbLookSaveDelay)
}

func (a *app) flushWbLook(c *ui.Context) {
	w := &a.workbench.shell
	if !w.lookDirty || a.desktop == nil {
		return
	}
	if rest := wbLookSaveDelay - c.Now().Sub(w.lookAt); rest > 0 {
		c.After(rest)
		return
	}
	l, st := a.lookToDesk(w.look), a.desktop
	if w.lookTrack.skip(l) {
		return // 这一份刚写失败过：留着“没存上”，等用户再改
	}
	w.lookDirty = false
	seq := w.lookTrack.begin()
	a.deskSaves.add(func() {
		err := st.SetLook(l)
		a.post(func() { // 回界面线程对账：序号不是最新的旧结果不改账
			if w.lookTrack.finish(seq, l, err) {
				w.lookDirty = true
				a.status = "外观没写下：" + err.Error()
			}
		})
	})
}

// resetWbAppearance 把外观页的全部选项恢复为默认值并立即持久化：模式、字号、字体、圆角、疏密、聊天宽度、底色、背景图案、连字与面板材质。
func (a *app) resetWbAppearance() {
	a.resetLook()
	w := &a.workbench.shell
	def := desksettings.DefaultLook()
	w.look = lookFromDesk(def)
	w.lookInit = true
	w.widthPct = [2]float32{def.PrivateWidth, def.GroupWidth}
	w.lookDirty = false
	w.lookTrack.rearm()
	if a.desktop != nil {
		st := a.desktop
		seq := w.lookTrack.begin()
		a.deskSaves.add(func() {
			err := st.SetLook(def)
			a.post(func() {
				if w.lookTrack.finish(seq, def, err) {
					w.lookDirty = true
					a.status = "外观没写下：" + err.Error()
				}
			})
		})
	}
	a.setPanelMaterial(desksettings.MaterialLiquid)
}

// wbAppearance 是“外观”一页：按 3 张分组卡片整理（主题与文字 / 聊天宽度 / 材质与预览），下面附实时气泡预览与恢复默认。
func (a *app) wbAppearance(c *ui.Context, kit *winshell.Kit) {
	w := &a.workbench.shell
	g := kit.G
	changed := false
	control := func(key string, f func()) {
		ui.Column(c.Key(key)).Width(g.ControlWide).Shrink(1).MinWidth(0).Children(f)
	}

	kit.SettingGroup(c, "look-group-theme", "主题与文字", func() {
		// 拖字号滑块时右侧到卡片边的总内距保持 16（默认 SpaceTight 4 + SettingsInsetX 12），防止滑块横向抖动
		rightPad := max(0, 16-g.SpaceTight)
		ui.Column(c.Key("look-theme-body")).FillWidth().Padding(g.SpaceSmall, rightPad, g.SpaceSmall, g.SettingsInsetX).Gap(g.SpaceSmall).Children(func() {
			mode := modeIndex(a.look.settings.Mode)
			kit.Row(c, "look-mode-row", "外观模式", "", func() {
				control("look-mode-box", func() {
					if kit.Segment(c, "look-mode", &mode, []string{"跟随系统", "亮色", "夜间"}) {
						a.look.settings.Mode = wbModes[mode]
						a.persistLook()
					}
				})
			})
			size := a.legacyTextSize()
			sizeChanged, dragging := kit.SliderRowTicks(c, "look-text", "字号", &size, chatui.TextMin, chatui.TextMax, 1, true)
			if sizeChanged {
				a.setTextSizeLive(size)
			}
			if !dragging && a.look.textDirty {
				a.look.textDirty = false
				a.persistLook()
			}
			a.wbFontRow(c, kit)
			kit.Row(c, "look-radius-row", "圆角", "", func() {
				kit.SliderControl(c, "look-radius", "圆角", float64(w.look.Radius), winshell.SliderSpec{
					Min: float64(chatui.RadiusMin), Max: float64(chatui.RadiusMax), Step: 1, Unit: "px", Width: g.ControlWide,
				}, func(v float64) {
					w.look.Radius = float32(v)
					changed = true
				})
			})
			changed = kit.SliderRow(c, "look-density", "疏密", &w.look.Density, chatui.DensityMin, chatui.DensityMax, 0.5) || changed
		})
	})

	kit.SettingGroup(c, "look-group-width", "聊天宽度", func() {
		wbCardBody(c, kit, "look-width-body", func() {
			for i, row := range []struct{ key, label string }{{"look-width-private", "私聊区宽度"}, {"look-width-group", "群聊区宽度"}} {
				v := w.widthPct[i]
				if v == 0 {
					v = 100
				}
				kit.Row(c, row.key+"-row", row.label, "", func() {
					kit.SliderControl(c, row.key, row.label, float64(v), winshell.SliderSpec{
						Min: 40, Max: 100, Step: 5, Unit: "%", Ticks: true, Width: g.ControlWide,
					}, func(nv float64) {
						w.widthPct[i] = float32(nv)
						changed = true
					})
				})
			}
		})
	})

	kit.SettingGroup(c, "look-group-material", "材质与预览", func() {
		wbCardBody(c, kit, "look-material-body", func() {
			n := int(w.look.Neutral)
			kit.Row(c, "look-neutral-row", "底色", "", func() {
				control("look-neutral-box", func() {
					if kit.Segment(c, "look-neutral", &n, []string{"偏冷", "中性", "偏暖"}) {
						w.look.Neutral = chatui.Neutral(n)
						changed = true
					}
				})
			})
			kit.Row(c, "look-wallpaper-row", "聊天背景图案", "", func() {
				before := w.look.Wallpaper
				kit.Switch(c, "look-wallpaper", "聊天背景图案", &w.look.Wallpaper)
				changed = changed || before != w.look.Wallpaper
			})
			materialIdx := panelMaterialIndex(w.material)
			kit.Row(c, "look-material-row", "面板材质", "浮层标题栏与输入框材质", func() {
				control("look-material-box", func() {
					if kit.Segment(c, "look-material", &materialIdx, panelMaterialLabels) {
						a.setPanelMaterial(panelMaterialNames[materialIdx])
					}
				})
			})
			kit.Row(c, "look-ligatures-row", "等宽字连字", "", func() {
				before := w.look.Ligatures
				kit.Switch(c, "look-ligatures", "等宽字连字", &w.look.Ligatures)
				changed = changed || before != w.look.Ligatures
			})
			ui.Text(c, "预览").FontSize(g.LabelSize).FontWeight(g.StrongWeight).FixedLineHeight(g.LabelLine)
			kit.Preview(c)
			kit.Break(c, "")
			kit.Row(c, "look-reset-row", "恢复默认外观", "重置模式、字号、字体、圆角、宽度与材质", func() {
				kit.Button(c, "look-reset", "恢复默认", false, false, a.resetWbAppearance)
			})
		})
	})

	if changed {
		a.wbLookChanged(c)
	}
	a.flushWbLook(c)
}

// wbFontRow 是字体那一行：下拉，选项来自 fontChoices（文渊圆体、系统字体、本机装了的中文字体），当前字体不在里面也列出来。
func (a *app) wbFontRow(c *ui.Context, kit *winshell.Kit) {
	w := &a.workbench.shell
	current := ""
	if t := a.look.current; t != nil {
		current = t.Typography().Font()
	}
	choices := fontChoices(current, fontInstalled)
	labels := make([]string, len(choices))
	idx := 0
	for i, ch := range choices {
		labels[i] = ch.Label
		if strings.EqualFold(ch.Family, current) {
			idx = i
		}
	}
	note := fontNote(current, a.look.bundled, fontInstalled)
	kit.Row(c, "look-font-row", "字体", note, func() {
		ui.Column(c.Key("look-font-box")).Width(kit.G.ControlWide).Shrink(1).MinWidth(0).Children(func() {
			kit.Dropdown(c, "look-font", "字体", &w.fontOpen, idx, labels, func(i int) { a.setFontFamily(choices[i].Family) }, func(i int) string {
				if choices[i].Family == desksettings.SystemFont {
					return ""
				}
				return choices[i].Family
			})
		})
	})
}
