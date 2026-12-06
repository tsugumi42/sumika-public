package main

// 统一设置注册表绑定器（registryBinder）：
// 让所有通过 api.SettingsRegistry 读写 sumika.yml 的设置控件（QQ 与接入、远程审批、通知开关、联网顺序、嵌入模型目录）
// 共享同一份 api.SettingsVersion 与快照缓存，消除跨控件连续保存时的旧版本号碰撞。
// 本文件严禁 import 任何旧组件库（CrychicUI / MewTypeUI / mygo-m3e），全部通过 winshell.Kit 渲染。

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/api"
	"sumika-native/internal/config"
	"sumika-native/internal/settingsreg"
	"sumika-native/internal/winshell"
)

type regInlineText struct {
	draft   string
	last    string
	seen    bool
	focused bool
	err     string
}

type regIDListDraft struct {
	input string
	err   string
	open  bool
}

type registryBinder struct {
	gen         uint64
	asked       bool
	busy        bool
	loaded      bool
	version     api.SettingsVersion
	loadErr     string
	items       map[string]settingsreg.Value
	notes       map[string]string
	restartNeed map[string]bool
	inlineTexts map[string]*regInlineText
	idLists     map[string]*regIDListDraft
}

func (st *registryBinder) reset(gen uint64) {
	*st = registryBinder{
		gen:         gen,
		items:       map[string]settingsreg.Value{},
		notes:       map[string]string{},
		restartNeed: map[string]bool{},
		inlineTexts: map[string]*regInlineText{},
		idLists:     map[string]*regIDListDraft{},
	}
}

func (a *app) ensureReg(reg api.SettingsRegistry) *registryBinder {
	st := &a.reg
	if st.gen != a.srcGen || st.items == nil {
		st.reset(a.srcGen)
	}
	if a.notifyUI.gen != a.srcGen || a.notifyUI.known == nil {
		a.notifyUI = notifyToggleUI{gen: a.srcGen, known: map[string]bool{}, enabled: map[string]bool{}, readOnly: map[string]string{}}
	}
	if a.remoteUI.gen != a.srcGen {
		a.remoteUI = remoteApprovalUI{gen: a.srcGen}
	}
	if !st.asked && !st.busy {
		st.asked, st.busy = true, true
		a.notifyUI.asked, a.notifyUI.busy = true, true
		a.remoteUI.asked, a.remoteUI.busy = true, true
		a.loadReg(reg)
	}
	return st
}

func (a *app) loadReg(reg api.SettingsRegistry) {
	ctx, generation := a.base(), a.srcGen
	go func() {
		v, err := reg.ReadSettingsRegistry(ctx)
		a.post(func() {
			if a.srcGen != generation {
				return
			}
			st := &a.reg
			st.busy = false
			a.notifyUI.busy = false
			a.remoteUI.busy = false
			if err != nil {
				st.loadErr = err.Error()
				a.notifyUI.loadErr = st.loadErr
				a.remoteUI.loadErr = st.loadErr
				return
			}
			a.applyRegView(v)
		})
	}()
}

// applyRegView 把最新一份 SettingsView 同步到共享绑定器及所有仍保留字段镜像的注册表消费者，确保版本号全局一致。
func (a *app) applyRegView(v api.SettingsView) {
	st := &a.reg
	if st.gen != a.srcGen || st.items == nil {
		st.reset(a.srcGen)
	}
	st.version = v.Version
	st.loaded = true
	st.asked = true
	st.loadErr = ""
	for _, item := range v.Items {
		st.items[item.Key] = item
	}

	if a.notifyUI.gen != a.srcGen || a.notifyUI.known == nil {
		a.notifyUI = notifyToggleUI{gen: a.srcGen, known: map[string]bool{}, enabled: map[string]bool{}, readOnly: map[string]string{}}
	}
	a.notifyUI.asked = true
	a.notifyUI.loadErr = ""
	a.notifyUI.apply(v)

	if a.remoteUI.gen != a.srcGen {
		a.remoteUI = remoteApprovalUI{gen: a.srcGen}
	}
	a.remoteUI.asked = true
	a.remoteUI.loadErr = ""
	a.remoteUI.apply(v)

	if a.webUI.gen == a.srcGen && a.webUI.known {
		a.webUI.version = v.Version
	}
	if a.embedUI.gen == a.srcGen && a.embedUI.asked {
		a.embedUI.version = v.Version
	}
}

// writeReg 通过共享版本号写入任意一个设置注册表键；成功刷新全局快照，失败保留旧值并在下一帧自动重读最新版本号。
func (a *app) writeReg(reg api.SettingsRegistry, key string, val any) {
	st := a.ensureReg(reg)
	if st.busy {
		return
	}
	raw, err := json.Marshal(val)
	if err != nil {
		st.notes[key] = "没有改成：" + err.Error()
		return
	}
	st.busy = true
	delete(st.notes, key)
	if isNotifyKey(key) {
		a.notifyUI.busy, a.notifyUI.note = true, ""
	}
	if key == remoteApprovalKey {
		a.remoteUI.busy, a.remoteUI.note = true, ""
	}
	ctx, generation, version := a.base(), a.srcGen, st.version
	go func() {
		v, err := reg.WriteSetting(ctx, api.SettingChange{Key: key, Value: raw}, version)
		a.post(func() {
			if a.srcGen != generation {
				return
			}
			st := &a.reg
			st.busy = false
			if isNotifyKey(key) {
				a.notifyUI.busy = false
			}
			if key == remoteApprovalKey {
				a.remoteUI.busy = false
			}
			if err != nil {
				var saved *api.SavedSettingsError
				msg := "没有改成：" + strings.TrimSpace(err.Error())
				if errors.As(err, &saved) {
					msg = "已保存，但重新读取设置失败：" + saved.Cause.Error()
				}
				st.notes[key] = msg
				st.asked = false
				if isNotifyKey(key) {
					a.notifyUI.note = msg
					a.notifyUI.asked = false
				}
				if key == remoteApprovalKey {
					a.remoteUI.note = msg
					a.remoteUI.asked = false
				}
				return
			}
			a.applyRegView(v)
			if v.Effect == settingsreg.EffectRestartReceive || v.Effect == settingsreg.EffectRestartApp {
				st.restartNeed[key] = true
			}
		})
	}()
}

func (st *registryBinder) item(key string) (settingsreg.Value, bool) {
	v, ok := st.items[key]
	return v, ok
}

func (st *registryBinder) readOnlyReason(key string) string {
	v, ok := st.items[key]
	if !ok || !v.ReadOnly {
		return ""
	}
	if v.Reason != "" {
		return v.Reason
	}
	return "这里只能看"
}

func (st *registryBinder) hint(key, base string) string {
	if st.loadErr != "" {
		return "读不到：" + st.loadErr
	}
	if note := st.notes[key]; note != "" {
		return note
	}
	if ro := st.readOnlyReason(key); ro != "" {
		return ro
	}
	return base
}

func (st *registryBinder) boolVal(key string, fallback bool) (bool, bool) {
	v, ok := st.items[key]
	if !ok {
		return fallback, false
	}
	if b, ok := v.Value.(bool); ok {
		return b, true
	}
	return fallback, false
}

func (st *registryBinder) stringVal(key, fallback string) (string, bool) {
	v, ok := st.items[key]
	if !ok {
		return fallback, false
	}
	switch x := v.Value.(type) {
	case string:
		return x, true
	case config.QQID:
		return string(x), true
	}
	return fallback, false
}

func (st *registryBinder) floatVal(key string, fallback float64) (float64, bool) {
	v, ok := st.items[key]
	if !ok {
		return fallback, false
	}
	switch x := v.Value.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return f, true
		}
	}
	return fallback, false
}

func (st *registryBinder) intVal(key string, fallback int) (int, bool) {
	f, ok := st.floatVal(key, float64(fallback))
	if !ok {
		return fallback, false
	}
	return int(f), true
}

func (st *registryBinder) stringSliceVal(key string) ([]string, bool) {
	v, ok := st.items[key]
	if !ok {
		return nil, false
	}
	switch x := v.Value.(type) {
	case []string:
		return slices.Clone(x), true
	case []config.QQID:
		out := make([]string, len(x))
		for i, id := range x {
			out[i] = string(id)
		}
		return out, true
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			switch s := item.(type) {
			case string:
				out = append(out, s)
			case config.QQID:
				out = append(out, string(s))
			}
		}
		return out, true
	}
	return nil, false
}

func (st *registryBinder) hasRestartNeed(prefixes ...string) bool {
	for k, need := range st.restartNeed {
		if !need {
			continue
		}
		for _, p := range prefixes {
			if strings.HasPrefix(k, p) {
				return true
			}
		}
	}
	return false
}

// isValidQQID 检查字符串是否为合法的纯数字正整数 QQ 号（不带前导零）。
func isValidQQID(s string) bool {
	n, err := strconv.ParseUint(s, 10, 64)
	return err == nil && n > 0 && strconv.FormatUint(n, 10) == s
}

// wbRegSwitch 渲染绑定到 SettingsRegistry 的二值开关行。
func (a *app) wbRegSwitch(c *ui.Context, kit *winshell.Kit, reg api.SettingsRegistry, key, title, baseHint string, extraDisabled, fallback bool) bool {
	st := a.ensureReg(reg)
	val, known := st.boolVal(key, fallback)
	ro := st.readOnlyReason(key)
	disabled := extraDisabled || st.busy || !known || ro != ""
	id := "setting-" + key
	kit.Row(c, id, title, st.hint(key, baseHint), func() {
		kit.SwitchValue(c, id+"-switch", title, val, disabled, func(next bool) {
			if !disabled && next != val {
				a.writeReg(reg, key, next)
			}
		})
	})
	return val
}

// wbRegSegment 渲染绑定到 SettingsRegistry 的 2～4 项分段选择行（Fit: true 防长中文截断）。
func (a *app) wbRegSegment(c *ui.Context, kit *winshell.Kit, reg api.SettingsRegistry, key, title, baseHint string, values, labels []string, fallback string) {
	st := a.ensureReg(reg)
	cur, known := st.stringVal(key, fallback)
	ro := st.readOnlyReason(key)
	disabled := st.busy || !known || ro != ""
	sel := 0
	for i, v := range values {
		if v == cur {
			sel = i
			break
		}
	}
	id := "setting-" + key
	kit.Row(c, id, title, st.hint(key, baseHint), func() {
		v := sel
		if kit.SegmentWith(c, id+"-seg", &v, labels, winshell.SegmentOptions{Fit: true}) && !disabled {
			if v >= 0 && v < len(values) && values[v] != cur {
				a.writeReg(reg, key, values[v])
			}
		}
	})
}

// wbRegTextField 渲染绑定到 SettingsRegistry 的行内单行文本输入（回车或失焦提交，零模态框）。
func (a *app) wbRegTextField(c *ui.Context, kit *winshell.Kit, reg api.SettingsRegistry, key, title, baseHint, placeholder string, width float32, validate func(string) (string, string), fallback string) {
	st := a.ensureReg(reg)
	val, known := st.stringVal(key, fallback)
	ro := st.readOnlyReason(key)
	disabled := st.busy || !known || ro != ""
	ed := st.inlineTexts[key]
	if ed == nil {
		ed = &regInlineText{}
		st.inlineTexts[key] = ed
	}
	if !ed.seen || ed.last != val || !ed.focused {
		if ed.last != val {
			ed.err = ""
		}
		ed.draft, ed.last, ed.seen = val, val, true
	}
	commit := func() {
		if disabled {
			return
		}
		next := strings.TrimSpace(ed.draft)
		if validate != nil {
			var errMsg string
			next, errMsg = validate(next)
			if errMsg != "" {
				ed.err = errMsg
				return
			}
		}
		ed.err = ""
		if next != val {
			a.writeReg(reg, key, next)
		}
	}
	hint := st.hint(key, baseHint)
	if ed.err != "" {
		hint = ed.err
	}
	id := "setting-" + key
	kit.Row(c, id, title, hint, func() {
		e := kit.TextField(c, id+"-input", &ed.draft, title).Placeholder(placeholder).Width(width).Disabled(disabled).OnSubmit(commit)
		foc := e.Focused()
		if foc != ed.focused {
			ed.focused = foc
			if !foc {
				commit()
			}
		}
	})
}

// wbIDListEditor 渲染受控的行内 QQ 号列表编辑区（输入校验 + 添加按钮 + 可删除标签片，零模态框、不用逗号分隔文本）。
func (a *app) wbIDListEditor(c *ui.Context, kit *winshell.Kit, key, placeholder string, items []string, disabled bool, onSave func([]string)) {
	st := &a.reg
	if st.idLists == nil {
		st.idLists = map[string]*regIDListDraft{}
	}
	ed := st.idLists[key]
	if ed == nil {
		ed = &regIDListDraft{}
		st.idLists[key] = ed
	}
	add := func() {
		if disabled {
			return
		}
		id := strings.TrimSpace(ed.input)
		if !isValidQQID(id) {
			ed.err = "请输入有效的 QQ 号（正整数）"
			return
		}
		if slices.Contains(items, id) {
			ed.err = "这个号码已在名单里"
			return
		}
		ed.input, ed.err = "", ""
		onSave(append(slices.Clone(items), id))
	}
	g, p := kit.G, kit.P
	ui.Column(c.Key(key + "-editor")).FillWidth().Gap(g.SpaceSmall).Children(func() {
		ui.Row(c.Key(key + "-add-row")).FillWidth().Gap(g.SpaceSmall).AlignItems(ui.Center).Children(func() {
			kit.TextField(c, key+"-input", &ed.input, placeholder).Placeholder(placeholder).Width(g.ControlWide * .75).Disabled(disabled).OnSubmit(add)
			kit.FieldButton(c, key+"-add-btn", "添加", false, disabled, add)
		})
		if ed.err != "" {
			kit.Note(c, ed.err, true)
		}
		if len(items) == 0 {
			kit.Note(c, "名单为空", false)
			return
		}
		ui.Row(c.Key(key + "-chips")).FillWidth().Wrap().Gap(g.SpaceSmall).Children(func() {
			for _, id := range items {
				id := id
				h := g.HitSmall
				r := g.Pill(h)
				chip := ui.Row(c.Key(key+"-chip-"+id)).Shrink(0).Height(h).Padding(0, g.SpaceSmall, 0, g.SpaceMedium).Gap(g.SpaceTight).AlignItems(ui.Center).Radius(r).Background(p.Track)
				chip.Children(func() {
					ui.Text(c.Key("id"), id).FontSize(g.MetaSize).FixedLineHeight(g.MetaLine).TextColor(p.Ink).SingleLine()
					btn := ui.ButtonBase(c.Key(key+"-del-"+id)).Label("移除 "+id).Size(g.HitSmall-g.SpaceTight, g.HitSmall-g.SpaceTight).Center().Radius(g.Inner(r, g.SpaceTight)).TextColor(p.Muted).Disabled(disabled).OnClick(func() {
						if disabled {
							return
						}
						next := slices.DeleteFunc(slices.Clone(items), func(x string) bool { return x == id })
						onSave(next)
					})
					kit.Flat(btn, ui.Transparent, !disabled && btn.Pressed(), !disabled && btn.Hovered())
					btn.Children(func() {
						ui.Text(c, "×").FontSize(g.LabelSize).FixedLineHeight(g.MetaLine)
					})
				})
			}
		})
	})
}

// wbQQListRow 渲染折叠式的 QQ 白名单行（默认收起仅显数量保护隐私，展开后行内受控增删）。
func (a *app) wbQQListRow(c *ui.Context, kit *winshell.Kit, reg api.SettingsRegistry, key, title, placeholder string) {
	st := a.ensureReg(reg)
	items, known := st.stringSliceVal(key)
	ro := st.readOnlyReason(key)
	disabled := st.busy || !known || ro != ""
	ed := st.idLists[key]
	if ed == nil {
		ed = &regIDListDraft{}
		st.idLists[key] = ed
	}
	summary := "未设"
	if !known {
		summary = "读取中…"
	} else if len(items) > 0 {
		summary = fmt.Sprintf("已设 %d 个", len(items))
	}
	if note := st.notes[key]; note != "" {
		summary = note
	} else if ro != "" {
		summary = ro
	}
	kit.DisclosureRow(c, "setting-"+key, title, summary, ed.open, false, func() {
		ed.open = !ed.open
	}, nil)
	kit.Disclose(c, "setting-"+key+"-disc", ed.open, kit.G.SpaceSmall, func() {
		a.wbIDListEditor(c, kit, "setting-"+key, placeholder, items, disabled, func(next []string) {
			a.writeReg(reg, key, next)
		})
	})
}
