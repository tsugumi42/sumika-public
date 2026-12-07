package main

// 模型设置页：宿主持有配置，统一走 winshell.Kit 控件。
import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/api"
	"sumika-native/internal/config"
	"sumika-native/internal/loadstate"
	"sumika-native/internal/loadui"
	"sumika-native/internal/winshell"
)

type modelTarget struct {
	field     config.ModelField
	character string
	// model 只给“模型的窗口和单次输出”那一节用：被查看或覆盖的模型 ID
	model string
}

// modelPickerState 是设置页里一个模型下拉的开合和搜索字。
type modelPickerState struct {
	open  bool
	query string
}

type modelThinkingOption struct {
	ID, Title string
}

type modelPageState struct {
	pickers               map[modelTarget]*modelPickerState
	writer                api.ModelSettingsWriter
	view                  api.ModelSettingsView
	entered, loaded, busy bool
	load                  loadstate.Loader // 读取、保存的提示什么时候出现（延迟出现、出现后留够；见 loadstate）
	request               uint64
	pending               modelTarget
	notes                 map[modelTarget]string
	loadError             string
	limitOpen             map[string]bool // “模型的上下文和输出”里展开了哪几个模型（按模型 ID）
	advancedOpen          bool            // “进阶：上下文阈值与模型参数覆盖”折叠区
}

// 所有读写共用一个在途槽；保存版本来自最后一次接受的视图，不让并发写互相冲突。
func (a *app) modelJob(target modelTarget, change *api.ModelSettingsChange, refresh bool) {
	s := &a.models
	if s.busy {
		return
	}
	s.busy, s.pending = true, target
	s.load.Begin()
	s.request++
	request, generation, writer, version := s.request, a.srcGen, s.writer, s.view.Version
	ctx := a.viewCtx
	if ctx == nil {
		ctx = a.base()
	}
	go func() {
		var v api.ModelSettingsView
		var err error
		switch {
		case change != nil:
			v, err = writer.SetModelSettings(ctx, *change, version)
		case refresh:
			v, err = writer.RefreshModels(ctx)
		default:
			v, err = writer.ModelSettings(ctx)
		}
		a.post(func() {
			if a.srcGen != generation || a.models.request != request {
				return
			}
			s := &a.models
			s.busy = false
			defer func() {
				if s.loaded {
					s.load.Succeed()
				} else {
					s.load.Fail()
				}
			}()
			var saved *api.SavedModelSettingsError
			switch {
			case err == nil:
				s.accept(v)
				delete(s.notes, target)
				s.loadError = ""
			case errors.Is(err, api.ErrModelSettingsVersion):
				s.accept(v)
				s.notes[target] = "配置文件在外面改过，已重新读取"
			case errors.As(err, &saved):
				s.accept(v)
				s.notes[target] = "已保存，部分没生效：" + strings.Join(saved.Reasons, "；")
			case change != nil:
				s.notes[target] = err.Error()
			default:
				s.loadError = "读不到模型设置：" + err.Error()
			}
		})
	}()
}

func (s *modelPageState) accept(v api.ModelSettingsView) {
	s.view, s.loaded = v, true
	if s.notes == nil {
		s.notes = map[modelTarget]string{}
	}
}

func (a *app) enterModels() {
	s := &a.models
	if s.entered {
		return
	}
	s.entered = true
	if s.writer == nil && a.demoMode {
		s.writer = newDemoModelSettings(a.chars)
	}
	if s.writer == nil {
		s.writer, _ = a.reader.(api.ModelSettingsWriter)
	}
	if s.writer == nil {
		s.loadError = "当前后台没有提供模型设置"
		return
	}
	if s.notes == nil {
		s.notes = map[modelTarget]string{}
	}
	a.modelJob(modelTarget{}, nil, false)
}

func (s *modelPageState) leave() {
	s.entered = false
	s.load.Cancel()
}

func (s *modelPageState) name(id string) string {
	if id == "" {
		return "还没有选择"
	}
	for _, m := range s.view.Models {
		if m.ID == id {
			return m.Name
		}
	}
	return id
}

func (s *modelPageState) readOnly(key string) api.ModelReadOnly {
	for _, r := range s.view.ReadOnly {
		if r.Key == key {
			return r
		}
	}
	return api.ModelReadOnly{}
}

func (s *modelPageState) value(target modelTarget, v api.ModelSettingsValues) string {
	switch target.field {
	case config.CharacterModel:
		return v.Characters[target.character].Model
	case config.CharacterBackground:
		return v.Characters[target.character].Background
	case config.BackgroundModel:
		return v.BackgroundModel
	case config.BackgroundThinking:
		return string(v.BackgroundThinking)
	case config.ThinkingLocal:
		return string(v.Local)
	case config.ThinkingPrivate:
		return string(v.Private)
	case config.ThinkingGroup:
		return string(v.Group)
	case config.ContextWindow:
		return strconv.Itoa(v.Context.Window)
	case config.ContextReserve:
		return strconv.Itoa(v.Context.Reserve)
	case config.ContextKeepTokens:
		return strconv.Itoa(v.Context.KeepTokens)
	case config.ContextSoftRatio:
		return strconv.FormatFloat(v.Context.SoftRatio, 'f', -1, 64)
	case config.ContextHardRatio:
		return strconv.FormatFloat(v.Context.HardRatio, 'f', -1, 64)
	case config.ContextAutoCompact:
		return strconv.FormatBool(v.Context.AutoCompactChat)
	}
	return ""
}

func (s *modelPageState) reason(target modelTarget) string {
	v := s.view
	if !v.RunningKnown {
		return "开始接收以后生效"
	}
	configured, running := s.value(target, v.Configured), s.value(target, v.Running)
	if configured != running {
		return "实际在用：" + running + "；" + v.RunningReason
	}
	for _, ch := range v.Characters {
		if ch.ID == target.character && target.field == config.CharacterModel && ch.ConfiguredModel != ch.RunningModel {
			return "实际在用：" + s.name(ch.RunningModel) + "；" + v.RunningReason
		}
	}
	for _, active := range v.Active {
		if target.character != "" && active.Character != target.character {
			continue
		}
		different := false
		switch target.field {
		case config.CharacterModel:
			different = active.Model != configured
		case config.ThinkingLocal:
			different = strings.HasPrefix(active.Conversation, "console:") && active.Thinking != configured
		case config.ThinkingPrivate:
			different = strings.HasPrefix(active.Conversation, "qq:private:") && active.Thinking != configured
		case config.ThinkingGroup:
			different = strings.HasPrefix(active.Conversation, "qq:group:") && active.Thinking != configured
		case config.ContextWindow:
			different = v.Configured.Context.Window != 0 && active.Window != v.Configured.Context.Window
		case config.ContextReserve:
			different = v.Configured.Context.Reserve != 0 && active.Reserve != v.Configured.Context.Reserve
		case config.ContextSoftRatio:
			different = active.Soft != v.Configured.Context.SoftRatio
		case config.ContextHardRatio:
			different = active.Hard != v.Configured.Context.HardRatio
		}
		if different {
			return v.RunningReason
		}
	}
	if target.field == config.BackgroundModel || target.field == config.CharacterBackground {
		return strings.Join(v.ApplyErrors, "；")
	}
	return ""
}

func (a *app) modelNote(c *ui.Context, text string, failure bool) {
	if text == "" {
		return
	}
	a.kit(c).Note(c, text, failure)
}

func (a *app) modelRow(c *ui.Context, title, value string, target modelTarget, disabled bool, action func()) {
	s := &a.models
	lv := s.load.View(c.Now())
	loadui.Wake(c, lv)
	if s.busy && s.pending == target && loadui.Visible(lv) {
		value += " · 正在保存…"
	}
	a.settingsRow(c.Key(target), title, settingsRowOptions{Value: value, MutedValue: true, Arrow: true, Disabled: disabled || s.busy, OnActivate: action})
	if disabled {
		a.modelNote(c, s.view.ModelsDisabledReason, false)
	}
	a.modelNote(c, s.reason(target), false)
	a.modelNote(c, s.notes[target], true)
}

func (a *app) modelChoice(c *ui.Context, title string, target modelTarget) {
	s := &a.models
	id := s.value(target, s.view.Configured)
	value := s.name(id)
	if id == "" && target.field == config.CharacterBackground {
		value = "跟全局"
	}
	if id == "" && target.field == config.BackgroundModel {
		value = "不设置"
	}
	if s.view.ModelsEditable {
		a.modelPicker(c, a.kit(c), title, value, target, id)
	} else {
		a.modelRow(c, title, value, target, true, nil)
	}
	missing := id != "" && !s.view.ModelsReadAt.IsZero()
	for _, m := range s.view.Models {
		if m.ID == id {
			missing = false
			break
		}
	}
	if missing {
		a.modelNote(c, "列表里没有了", true)
	}
}

// modelPicker 是选模型：一行里一个带搜索的分组下拉。
func (a *app) modelPicker(c *ui.Context, k *winshell.Kit, title, value string, target modelTarget, id string) {
	s := &a.models
	if s.pickers == nil {
		s.pickers = map[modelTarget]*modelPickerState{}
	}
	st := s.pickers[target]
	if st == nil {
		st = &modelPickerState{}
		s.pickers[target] = st
	}
	var items []winshell.MenuItem
	pick := func(newID string) func() {
		return func() {
			if newID != id {
				a.modelJob(target, &api.ModelSettingsChange{Field: target.field, Character: target.character, String: &newID}, false)
			}
		}
	}
	if target.field != config.CharacterModel {
		label := "不设置"
		if target.field == config.CharacterBackground {
			label = "跟全局"
		}
		items = append(items, winshell.MenuItem{Label: label, Checked: id == "", Action: pick("")})
	}
	items = append(items, s.modelMenuItems(id, pick)...)
	key := fmt.Sprint("model-picker-", target.field, "-", target.character)
	lv := s.load.View(c.Now())
	loadui.Wake(c, lv)
	if s.busy && s.pending == target && loadui.Visible(lv) {
		value += " · 正在保存…"
	}
	k.Row(c, key+"-row", title, "", func() { k.Picker(c, key, title, value, &st.open, &st.query, "搜索名称或供应商", items) })
	a.modelNote(c, s.reason(target), false)
	a.modelNote(c, s.notes[target], true)
}

// modelMenuItems 是按供应商分组的模型菜单项；同一组里同名的带上 id 才分得清。输入框的模型胶囊也用它。
func (s *modelPageState) modelMenuItems(current string, pick func(id string) func()) []winshell.MenuItem {
	names := map[string]int{}
	for _, g := range s.view.Groups {
		for _, m := range g.Models {
			names[g.Provider+"\x00"+m.Name]++
		}
	}
	var items []winshell.MenuItem
	add := func(group string, m api.ModelOption) {
		label := m.Name
		if names[group+"\x00"+m.Name] > 1 {
			label = m.ID[strings.LastIndex(m.ID, "/")+1:]
		}
		items = append(items, winshell.MenuItem{Label: label, Group: group, Checked: m.ID == current, Action: pick(m.ID)})
	}
	for _, g := range s.view.Groups {
		for _, m := range g.Models {
			add(g.Provider, m)
		}
	}
	if len(s.view.Groups) == 0 {
		for _, m := range s.view.Models {
			add("", m)
		}
	}
	return items
}

var modelThinkingStops = []float64{0, 1, 2, 3, 4, 5, 6}

var modelThinking = []modelThinkingOption{
	{ID: "off", Title: "关"}, {ID: "minimal", Title: "最低"}, {ID: "low", Title: "低"}, {ID: "medium", Title: "中"}, {ID: "high", Title: "高"}, {ID: "xhigh", Title: "很高"}, {ID: "max", Title: "最高"},
}

// modelThinkingSlider 是思考深度：7 档有序强度，带刻度的行内吸附滑块。
func (a *app) modelThinkingSlider(c *ui.Context, k *winshell.Kit, title string, target modelTarget, id string) {
	s := &a.models
	current := 0
	for i, level := range modelThinking {
		if level.ID == id {
			current = i
			break
		}
	}
	key := fmt.Sprint("model-thinking-", target.field)
	k.Row(c, key+"-row", title, "", func() {
		k.SliderControl(c, key, title, float64(current), winshell.SliderSpec{
			Stops:           modelThinkingStops,
			Ticks:           true,
			CommitOnRelease: true,
			Disabled:        s.busy,
			Format: func(v float64) string {
				idx := max(0, min(len(modelThinking)-1, int(math.Round(v))))
				return modelThinking[idx].Title
			},
		}, func(v float64) {
			idx := max(0, min(len(modelThinking)-1, int(math.Round(v))))
			value := modelThinking[idx].ID
			if value != id && !s.busy {
				a.modelJob(target, &api.ModelSettingsChange{Field: target.field, String: &value}, false)
			}
		})
	})
	a.modelNote(c, s.reason(target), false)
	a.modelNote(c, s.notes[target], true)
}

func (a *app) modelThinkingRow(c *ui.Context, title string, field config.ModelField) {
	s := &a.models
	target := modelTarget{field: field}
	id := s.value(target, s.view.Configured)
	a.modelThinkingSlider(c, a.kit(c), title, target, id)
}

func (a *app) modelNumberRow(c *ui.Context, title string, field config.ModelField) {
	s := &a.models
	target := modelTarget{field: field}
	value := s.value(target, s.view.Configured)
	a.modelNumberStepper(c, a.kit(c), title, target, value)
}

// modelNumberApply 校验一个数并交给后台保存。不合法就不写入，返回原因；合法返回空串。
func (a *app) modelNumberApply(target modelTarget, text string) string {
	s := &a.models
	ch := api.ModelSettingsChange{Field: target.field, Model: target.model}
	if target.model != "" {
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil || n < 0 || n != 0 && target.field == config.ModelContextOverride && n < 1000 {
			return "请输入整数：0 去掉覆盖，窗口至少 1000"
		}
		ch.Int = &n
		delete(s.notes, target)
		a.modelJob(target, &ch, false)
		return ""
	}
	ratio := ch.Field == config.ContextSoftRatio || ch.Field == config.ContextHardRatio
	if ratio {
		n, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(n) || n < .1 || n > 1 {
			return "请输入 0.1 到 1 之间的小数"
		}
		if ch.Field == config.ContextSoftRatio && n > s.view.Configured.Context.HardRatio || ch.Field == config.ContextHardRatio && n < s.view.Configured.Context.SoftRatio {
			return "开始压缩的比例不能大于强制压缩的比例"
		}
		ch.Float = &n
		delete(s.notes, modelTarget{field: config.ContextSoftRatio})
		delete(s.notes, modelTarget{field: config.ContextHardRatio})
	} else {
		n, err := strconv.Atoi(text)
		if err != nil || n < 0 || ch.Field == config.ContextWindow && n != 0 && n < 1000 || ch.Field == config.ContextKeepTokens && n < 1000 {
			return "请输入范围内的整数：" + modelNumberHint(target)
		}
		ch.Int = &n
	}
	delete(s.notes, target)
	a.modelJob(target, &ch, false)
	return ""
}

func modelNumberHint(target modelTarget) string {
	switch {
	case target.field == config.ContextSoftRatio || target.field == config.ContextHardRatio:
		return "范围 0.1 到 1；开始压缩不能晚于强制压缩"
	case target.field == config.ContextKeepTokens:
		return "最少保留 1000 token"
	case target.field == config.ContextWindow:
		return "0 表示跟着模型，手动设置至少 1000 token"
	case target.model != "":
		return "写 0 去掉这项覆盖，回到服务商或资料库的值"
	}
	return "请输入大于或等于 0 的整数"
}

func modelNumberSpec(field config.ModelField) (spec winshell.StepperSpec, percent bool) {
	switch field {
	case config.ContextWindow:
		return winshell.StepperSpec{Min: 1000, Step: 10000, AllowZero: true, ZeroLabel: "跟模型"}, false
	case config.ContextReserve:
		return winshell.StepperSpec{Step: 1000, AllowZero: true}, false
	case config.ContextKeepTokens:
		return winshell.StepperSpec{Min: 1000, Step: 5000}, false
	case config.ContextSoftRatio, config.ContextHardRatio:
		return winshell.StepperSpec{Min: 10, Max: 100, Step: 5, Unit: "%"}, true
	}
	return winshell.StepperSpec{Step: 1000, AllowZero: true}, false
}

func (a *app) modelNumberStepper(c *ui.Context, k *winshell.Kit, title string, target modelTarget, value string) {
	s := &a.models
	spec, percent := modelNumberSpec(target.field)
	spec.Disabled = s.busy
	shown, _ := strconv.ParseFloat(value, 64)
	if percent {
		shown = math.Round(shown*1e8) / 1e6
	}
	key := fmt.Sprint("model-number-", target.field)
	k.Row(c, key+"-row", title, "", func() {
		k.Stepper(c, key, title, shown, spec, func(v float64) {
			if percent {
				v /= 100
			}
			if msg := a.modelNumberApply(target, strconv.FormatFloat(v, 'f', -1, 64)); msg != "" {
				if s.notes == nil {
					s.notes = map[modelTarget]string{}
				}
				s.notes[target] = msg
			}
		})
	})
	a.modelNote(c, s.reason(target), false)
	a.modelNote(c, s.notes[target], true)
	a.modelSavingNote(c, target)
}

func (a *app) modelSavingNote(c *ui.Context, target modelTarget) {
	s := &a.models
	if lv := s.load.View(c.Now()); s.busy && s.pending == target && loadui.Visible(lv) {
		a.modelNote(c, "正在保存…", false)
	}
}

func (a *app) pageModelSettings(c *ui.Context) {
	a.enterModels()
	s := &a.models
	ui.Column(c).FillWidth().MinWidth(0).Gap(0).Children(func() {
		a.settingsHeading(c, "服务商")
		address := s.readOnly("magpie.baseUrl").Value
		a.settingsRow(c, "Magpie 地址", settingsRowOptions{Value: address, MutedValue: true, Disabled: true})
		lv := s.load.View(c.Now())
		loadui.Wake(c, lv)
		status := "还没有读取模型列表"
		switch {
		case s.busy && !s.loaded:
			status = "\u3000"
			if loadui.Visible(lv) {
				status = "正在读取模型设置…"
			}
		case s.view.ModelsError != "":
			status = "连接失败，点这里重试"
		case !s.view.ModelsReadAt.IsZero():
			status = fmt.Sprintf("已连接，%d 个 · %s 读取", len(s.view.Models), s.view.ModelsReadAt.Local().Format("15:04"))
		case s.loaded && !s.view.ModelsEditable:
			status = s.view.ModelsDisabledReason
		}
		a.settingsRow(c, "模型列表", settingsRowOptions{Value: status, MutedValue: true, Disabled: s.busy || s.writer == nil, OnActivate: func() { a.modelJob(modelTarget{}, nil, true) }})
		if s.view.ModelsError != "" {
			note := "连接失败：" + s.view.ModelsError
			if !s.view.ModelsReadAt.IsZero() {
				note += "；用的是 " + s.view.ModelsReadAt.Local().Format("15:04") + " 的缓存"
			}
			a.modelNote(c, note, true)
		}
		a.modelNote(c, s.loadError, true)
		if !s.loaded {
			return
		}
		a.settingsHeading(c, "角色模型")
		for _, ch := range s.view.Characters {
			name := ch.ID
			if character, ok := a.charOf(ch.ID); ok {
				name = character.Name
			}
			a.modelChoice(c, name+"的说话模型", modelTarget{field: config.CharacterModel, character: ch.ID})
			a.modelChoice(c, name+"的后台模型", modelTarget{field: config.CharacterBackground, character: ch.ID})
			a.settingsRow(c.Key("topic-"+ch.ID), name+"的话题模型", settingsRowOptions{Value: "话题还没做", MutedValue: true, Disabled: true})
		}
		a.settingsHeading(c, "后台任务")
		a.modelChoice(c, "全局后台模型", modelTarget{field: config.BackgroundModel})
		a.modelThinkingRow(c, "后台思考", config.BackgroundThinking)
		a.settingsHeading(c, "按场合思考")
		a.modelThinkingRow(c, "本地思考", config.ThinkingLocal)
		a.modelThinkingRow(c, "QQ 私聊思考", config.ThinkingPrivate)
		a.modelThinkingRow(c, "QQ 群聊思考", config.ThinkingGroup)
		a.settingsHeading(c, "上下文")
		a.modelNumberRow(c, "上下文长度上限", config.ContextWindow)
		a.modelNumberRow(c, "留给回复和工具往返", config.ContextReserve)
		a.modelNumberRow(c, "压缩后保留的原文", config.ContextKeepTokens)
		a.modelNumberRow(c, "开始压缩的比例", config.ContextSoftRatio)
		a.modelNumberRow(c, "强制压缩的比例", config.ContextHardRatio)
		target := modelTarget{field: config.ContextAutoCompact}
		a.settingsToggle(c, target, "本地闲聊自动压缩", s.view.Configured.Context.AutoCompactChat, s.busy, func(value bool) {
			a.modelJob(target, &api.ModelSettingsChange{Field: target.field, Bool: &value}, false)
		})
		a.modelNote(c, s.reason(target), false)
		a.modelNote(c, s.notes[target], true)
		if lv := s.load.View(c.Now()); s.busy && s.pending == target && loadui.Visible(lv) {
			a.modelNote(c, "正在保存…", false)
		}
		a.settingsRow(c, "话题压缩门槛", settingsRowOptions{Value: "话题还没做", MutedValue: true, Disabled: true})
		a.modelLimitsSection(c)
		a.settingsHeading(c, "识图")
		a.settingsRow(c, "识图模型", settingsRowOptions{Value: "Go 还没做识图", MutedValue: true, Disabled: true})
	})
}
