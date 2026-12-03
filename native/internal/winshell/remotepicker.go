package winshell

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/remotepick"
)

// 搜索下拉（异步候选）：设置页里“字不好打对”的项通用（所在地、以后的模型、会话）。
// 和 Picker 是同一个控件（combo，见 choice.go）：收起时入口写当前规范结果，点开后入口那一格就是输入框；
// 取候选的状态机在 remotepick，这个文件只管候选区画什么：候选、正在查、没有匹配、失败文字加重试。

// RemotePicker 是一个搜索下拉的描述。State 要先填好 Fetch、Post；每帧都用同一个 State。
type RemotePicker struct {
	Key         string
	State       *remotepick.State
	Value       string // 当前已选的规范结果；空 = 没设
	Empty       string // 没设时显示的字，比如“没有设置”
	Placeholder string // 入口的读屏名，也是没设时输入框里的提示，比如“搜索城市或地区”
	Busy        bool   // 保存中：不让再选、不让清空
	OnPick      func(remotepick.Candidate)
	OnClear     func() // nil = 不能清空
}

// RemotePicker 画一个搜索下拉：入口（当前规范结果）旁边是“清空”；点开后在入口那一格打字，候选在下面。
func (k *Kit) RemotePicker(c *ui.Context, o RemotePicker) {
	g := k.G
	st := o.State
	now := c.Now()
	st.Edit(now, st.Text)
	if wait := st.Step(now); wait > 0 {
		c.After(wait + time.Millisecond)
	}
	row := ui.Row(c.Key(o.Key)).Width(g.ControlWide).Shrink(1).MinWidth(0).Gap(g.SpaceSmall).AlignItems(ui.Center)
	open := ui.Local(row, "open", func() bool { return false })
	row.Children(func() {
		value, muted := o.Value, false
		if value == "" {
			value, muted = o.Empty, true
		}
		placeholder := o.Value
		if placeholder == "" {
			placeholder = o.Placeholder
		}
		rows := min(len(st.Items), remoteRows)
		estimate := 2*g.SpaceTight + float32(rows)*g.HitSmall + float32(max(rows-1, 0))*g.SpaceTight
		if st.Err != "" || st.Loading || st.Empty() {
			estimate += g.HitSmall // 一行说明（失败时还有重试，量到以后按实际的高）
		}
		k.combo(c, comboSpec{
			Key: o.Key, Label: o.Placeholder, Value: value, Muted: muted, Placeholder: placeholder, Text: &st.Text, Open: open, Disabled: o.Busy,
			HasBody:  len(st.Items) > 0 || st.Err != "" || st.Loading || st.Empty(),
			Estimate: estimate,
			Need:     2*g.SpaceTight + float32(remoteRows)*g.HitSmall + float32(remoteRows-1)*g.SpaceTight,
			List:     func(cb ui.ComboboxParts) { k.remoteList(c, o, cb) },
			OnChosen: func(id string) {
				for _, cand := range st.Items {
					if cand.ID == id {
						if o.OnPick != nil && !o.Busy {
							o.OnPick(cand)
						}
						break
					}
				}
			},
			OnClose: st.Reset, // 收起就清掉搜索字和候选：入口回到当前规范结果，不是打的原文
		})
		if o.Value != "" && o.OnClear != nil {
			k.FieldButton(c, o.Key+"-clear", "清空", false, o.Busy, o.OnClear) // 和入口同一行同一档高
		}
	})
}

// remoteList 是候选区：候选（规范结果加右边一句说明），下面是正在查、没有匹配或失败加重试。
func (k *Kit) remoteList(c *ui.Context, o RemotePicker, cb ui.ComboboxParts) {
	g, p := k.G, k.P
	st := o.State
	note := func(key, s string, ink ui.Color) {
		ui.Text(c.Key(o.Key+"-"+key), s).FontSize(g.LabelSize).FixedLineHeight(g.MetaLine).TextColor(ink).Wrap().Padding(g.ControlInset)
	}
	if len(st.Items) > 0 {
		maxListH := g.HitSmall*remoteRows + g.SpaceTight*float32(remoteRows-1)
		ui.Scroll(c.Key(o.Key + "-list")).FillWidth().MaxHeight(maxListH).Children(func() {
			k.scrollListBody(c, o.Key+"-list", len(st.Items) > remoteRows, func() {
				for i, cand := range st.Items {
					row := cb.Item(cand.ID)
					k.choiceRow(c, row, o.Key+"-item-"+strconv.Itoa(i), MenuItem{Label: cand.Label, Trailing: cand.Detail, Checked: cand.Label == o.Value}, row.Highlighted(), "")
				}
			})
		})
	}
	switch {
	case st.Err != "":
		note("error", st.Err, k.T.C.DangerText)
		k.Button(c, o.Key+"-retry", "重试", false, false, st.Retry)
	case st.Loading && len(st.Items) == 0:
		note("loading", "正在查…", p.Muted)
	case st.Empty():
		note("empty", "没有匹配的结果", p.Muted)
	}
}
