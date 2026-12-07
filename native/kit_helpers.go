package main

// 统一走 winshell.Kit 的页面级控件入口：供记忆页、运行页、设置子页复用，
// 确保所有页面共享同一套视觉令牌与交互规范，无任何旧组件库分支。

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sumika-native/internal/api"
	"sumika-native/internal/winshell"
)

// dialogState 追踪一个设置页弹窗的开关状态。
type dialogState struct {
	Open bool
}

// numberState 追踪弹窗里数字输入框的文本草稿。
type numberState struct {
	Text string
}

// settingsRowOptions 描述“标题 + 值 + 可选箭头”的设置行。
type settingsRowOptions struct {
	Value      string
	MutedValue bool
	Arrow      bool
	Disabled   bool
	OnActivate func()
}

// kit 返回当前活跃的 winshell.Kit；测试里单独渲染子页面而未经过 workbenchView 时按需初始化。
func (a *app) kit(c *ui.Context) *winshell.Kit {
	if k := a.workbench.shell.kit; k != nil {
		return k
	}
	return a.wbKit(c.Theme().Dark, a.lookFont())
}

// settingsKit 返回外壳组件门面（始终通过 winshell.Kit 提供）。
func (a *app) settingsKit() *winshell.Kit {
	if k := a.workbench.shell.kit; k != nil {
		return k
	}
	return a.wbKit(a.look.dark, a.lookFont())
}

// pageTitle 是页面顶上的大标题：有自绘窗口按钮时，顶行已经写了页名，不再重复。
func (a *app) pageTitle(c *ui.Context, title string) {
	if a.winControls != nil {
		return
	}
	k := a.kit(c)
	ui.Text(c, title).FontSize(k.G.TitleSize).FontWeight(k.G.StrongWeight).FixedLineHeight(k.G.TitleLine).TextColor(k.P.Ink).Padding(k.G.SpaceSmall, 0)
}

// pageHeader 是页面子栏头部：主标题 + 副标题 + 可选右侧动作按钮。
func (a *app) pageHeader(c *ui.Context, title, subtitle string, actions func()) {
	k := a.kit(c)
	ui.Row(c).FillWidth().Padding(k.G.SpaceMedium, 0).Gap(k.G.SpaceMedium).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(k.G.SpaceMicro).Children(func() {
			ui.Text(c, title).FontSize(k.G.TitleSize).FontWeight(k.G.StrongWeight).FixedLineHeight(k.G.TitleLine).TextColor(k.P.Ink).SingleLine()
			if subtitle != "" {
				ui.Text(c, subtitle).FontSize(k.G.MetaSize).FixedLineHeight(k.G.MetaLine).TextColor(k.P.Muted).SingleLine()
			}
		})
		if actions != nil {
			ui.Row(c).Gap(k.G.SpaceSmall).AlignItems(ui.Center).Shrink(0).Children(actions)
		}
	})
}

func (a *app) caption(c *ui.Context, text string) ui.Element {
	k := a.kit(c)
	return ui.Text(c, text).FontSize(k.G.MetaSize).FixedLineHeight(k.G.MetaLine).TextColor(k.P.Muted)
}

func (a *app) dangerCaption(c *ui.Context, text string) ui.Element {
	k := a.kit(c)
	return ui.Text(c, text).FontSize(k.G.MetaSize).FixedLineHeight(k.G.MetaLine).TextColor(k.P.Danger)
}

func (a *app) mutedLine(c *ui.Context, text string) ui.Element {
	k := a.kit(c)
	return ui.Text(c, text).TextColor(k.P.Muted)
}

// segmentedChoice 是“几选一、固定几格”的分段控件。key 要在整窗里不重复。
func (a *app) segmentedChoice(c *ui.Context, key, label string, labels []string, sel *int) {
	_ = label
	a.kit(c).Segment(c, key, sel, labels)
}

// chipChoice 是“选项多、会换行”的筛选片。选中的标签必须在 labels 里。
func (a *app) chipChoice(c *ui.Context, key, label string, labels []string, sel *string) {
	_ = label
	idx := 0
	for i, l := range labels {
		if l == *sel {
			idx = i
		}
	}
	a.kit(c).Chips(c, key, labels, &idx)
	*sel = labels[idx]
}

// settingsToggle 是“一行字加一个开关”的设置项，要提交到后台的那种。
func (a *app) settingsToggle(c *ui.Context, key any, title string, value, disabled bool, onChange func(bool)) {
	k := a.kit(c)
	id := fmt.Sprint("setting-", key)
	k.Row(c, id, title, "", func() { k.SwitchValue(c, id+"-switch", title, value, disabled, onChange) })
}

// settingsRow 是“名字 + 当前值 + 箭头”的一行。
func (a *app) settingsRow(c *ui.Context, title string, o settingsRowOptions) {
	a.kit(c).ValueRow(c, title, o.Value, o.Arrow, o.Disabled, o.OnActivate)
}

// settingsGroup 是一组设置：小标题加内容列。
func (a *app) settingsGroup(c *ui.Context, title string, fn func()) {
	k := a.kit(c)
	k.SectionHeading(c, title)
	ui.Column(c).FillWidth().Gap(k.G.SpaceSmall).Children(fn)
}

// settingsHeading 是一节的小标题。
func (a *app) settingsHeading(c *ui.Context, title string) {
	a.kit(c).SectionHeading(c, title)
}

// settingsOneOf 是“几选一”的一行。值由外面管：点了调 onChange，等后台确认后才变。
func (a *app) settingsOneOf(c *ui.Context, key, title string, labels, legacy []string, sel int, disabled bool, onChange func(int)) {
	a.settingsOneOfHint(c, key, title, "", labels, legacy, sel, disabled, onChange)
}

// settingsOneOfHint 同 settingsOneOf，行名下面多一行说明。
func (a *app) settingsOneOfHint(c *ui.Context, key, title, hint string, labels, legacy []string, sel int, disabled bool, onChange func(int)) {
	_ = legacy
	k := a.kit(c)
	k.Row(c, key+"-row", title, hint, func() {
		v := max(sel, 0)
		if k.SegmentWith(c, key, &v, labels, winshell.SegmentOptions{Fit: true}) && !disabled {
			onChange(v)
		}
	})
}

// settingsLocalToggle 是只改界面状态的开关（不提交后台）：一行字加一个开关。
func (a *app) settingsLocalToggle(c *ui.Context, key, title, hint string, v *bool) {
	k := a.kit(c)
	k.Row(c, key+"-row", title, hint, func() { k.Switch(c, key, title, v) })
}

// settingRowKit 是后台配置项的一行：左边名字和说明，右边值；值的来源弱一档，完整路径悬停才出现。
func (a *app) settingRowKit(c *ui.Context, k *winshell.Kit, it api.Result[api.Setting], name, value, note, source string) {
	g, p := k.G, k.P
	s := it.Value
	hint := s.Help
	if a.realDetail {
		detail := s.Key
		if path := s.SourcePath(); path != "" {
			detail += " · " + path
		}
		hint = strings.TrimSpace(hint + "\n" + detail)
	}
	k.Row(c, "setting-"+s.Key, name, hint, func() {
		ui.Column(c).MaxWidth(g.ControlWide).Shrink(0).Gap(g.SpaceMicro).AlignItems(ui.End).Children(func() {
			v := ui.Text(c, value).FontSize(g.LabelSize).FixedLineHeight(g.LabelLine).TextColor(p.Ink).Selectable().Wrap()
			if it.State != api.Ready {
				v.TextColor(p.Muted)
			}
			small := func(text string) ui.Element {
				return ui.Text(c, text).FontSize(g.MetaSize).FixedLineHeight(g.MetaLine).TextColor(p.Muted).Wrap()
			}
			if note != "" {
				small(note)
			}
			if source != "" {
				e := small(source)
				if path := s.SourcePath(); path != "" {
					e.Tooltip("写在这个配置文件里\n" + path)
				}
			}
		})
	})
}

// settingsCheck 是一行勾选，值由外面管。
func (a *app) settingsCheck(c *ui.Context, key, label string, checked, disabled bool, onChange func(bool)) {
	a.kit(c).CheckValue(c, key, label, checked, disabled, onChange)
}

// settingsField 是一行文字输入，onSubmit 可以是 nil。
func (a *app) settingsField(c *ui.Context, key string, value *string, label string, onSubmit func()) {
	e := a.kit(c).TextField(c, key, value, label).FillWidth()
	if onSubmit != nil {
		e.OnSubmit(onSubmit)
	}
}

// settingsTextArea 是多行文字输入。
func (a *app) settingsTextArea(c *ui.Context, key string, value *string, label string, minLines, maxLines int) {
	a.kit(c).TextArea(c, key, value, label, minLines, maxLines)
}

// settingsNumber 是只收数字的输入；limit 为 0 不限上限；回车调 onSubmit。
func (a *app) settingsNumber(c *ui.Context, key string, st *numberState, label string, limit int, allowZero, failed bool, onSubmit func(string)) {
	_ = failed
	a.kit(c).NumberField(c, key, &st.Text, label, limit, allowZero, func() { onSubmit(st.Text) })
}

// settingsSearch 是搜索框。
func (a *app) settingsSearch(c *ui.Context, key string, value *string, hint string) {
	a.kit(c).SearchField(c, key, value, hint, nil)
}

// settingsButton 是按钮；primary 是强调色的主按钮。
func (a *app) settingsButton(c *ui.Context, key, label string, primary, disabled bool, fn func()) {
	a.kit(c).Button(c, key, label, primary, disabled, fn)
}

// ghostButton 是不抢眼的文字按钮，返回这一帧有没有被点。
func (a *app) ghostButton(c *ui.Context, label string) bool {
	return a.kit(c).Button(c, "ghost-"+label, label, false, false, func() {}).AlignSelf(ui.Start).Clicked()
}

// settingsDialogAction 是设置页对话框里的一个按钮。
type settingsDialogAction struct {
	ID, Label                                 string
	Default, Danger, Disabled, Left, KeepOpen bool
}

// settingsDialogSpec 是设置页对话框的标题、按钮和点了哪个之后的动作。
type settingsDialogSpec struct {
	Title      string
	Wide       bool
	BodyHeight float32
	Locked     bool
	Actions    []settingsDialogAction
	OnAction   func(id string)
}

// settingsDialog 是带按钮行的对话框，统一走 winshell.Kit.ActionDialog。
func (a *app) settingsDialog(c *ui.Context, key string, open *bool, sp settingsDialogSpec, body func()) {
	actions := make([]winshell.DialogAction, len(sp.Actions))
	for i, x := range sp.Actions {
		actions[i] = winshell.DialogAction{ID: x.ID, Label: x.Label, Default: x.Default, Disabled: x.Disabled, Left: x.Left, KeepOpen: x.KeepOpen}
	}
	a.kit(c).ActionDialog(c, key, open, winshell.DialogSpec{
		Title:      sp.Title,
		Wide:       sp.Wide,
		BodyHeight: sp.BodyHeight,
		Locked:     sp.Locked,
		Actions:    actions,
		OnAction:   sp.OnAction,
	}, body)
}

// pickDrop 是键值下拉：显示 labels，选中的键写进 *key，选了别的返回 true。fill 时铺满这一栏，否则定宽（放在一排里）。
func (a *app) pickDrop(c *ui.Context, label string, values []string, labels []string, key *string, fill bool) bool {
	idx := 0
	for i, v := range values {
		if v == *key {
			idx = i
		}
	}
	k := a.kit(c)
	if a.dropOpen == nil {
		a.dropOpen = map[string]*bool{}
	}
	open := a.dropOpen[label]
	if open == nil {
		open = new(bool)
		a.dropOpen[label] = open
	}
	changed := false
	trigger := k.Dropdown(c, "drop-"+label, label, open, idx, labels, func(i int) {
		*key = values[i]
		changed = true
	}, nil)
	if fill {
		trigger.FillWidth()
	} else {
		trigger.Width(k.G.ControlWide * .6)
	}
	return changed
}

// debouncedSearch 是停手一会儿才报告的搜索框。
func (a *app) debouncedSearch(c *ui.Context, key, label string, query, reported *string, hint, waiting string, delay time.Duration) {
	_, _ = label, waiting
	a.kit(c).DebouncedSearch(c, key, query, reported, hint, delay)
}

// emptyState 是“这里没东西”；返回按钮这一帧有没有被点。
func (a *app) emptyState(c *ui.Context, icon, title, reason, action string) bool {
	_ = icon
	return a.kit(c).EmptyState(c, "empty-"+title, title, reason, action)
}

// errorState 是“出错了”，带重试。返回重试这一帧有没有被点。
func (a *app) errorState(c *ui.Context, title, reason, retry string) bool {
	return a.kit(c).ErrorState(c, "error-"+title, title, reason, retry)
}

// badge 是一小块状态字。
func (a *app) badge(c *ui.Context, text string, tone winshell.BadgeTone) {
	a.kit(c).Badge(c, "badge-"+text, text, tone)
}

// statusBadge 是“能 / 不能”的状态字。
func (a *app) statusBadge(c *ui.Context, text string, good bool) {
	tone := winshell.BadgeNeutral
	if good {
		tone = winshell.BadgeGood
	}
	a.kit(c).Badge(c, "status-"+text, text, tone)
}

// keyValues 是详情里的“名字 + 值”列表。
func (a *app) keyValues(c *ui.Context, key string, items []winshell.KeyValue) {
	a.kit(c).KeyValues(c, key, items)
}
