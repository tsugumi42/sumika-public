package main

import (
	"github.com/egoist/mygo/ui"
	"sumika-native/internal/api"
	"sumika-native/internal/config"
	"sumika-native/internal/winshell"
)

// wbToolsState 是输入框底行药丸的状态。
type wbToolsState struct {
	modelOpen   bool
	gen         uint64 // 读的是哪一代数据源；后台换了要重读，不然读到一半被丢掉就再也没有了
	modelsAsked bool
}

// wbComposerTools 画本地输入框底行的模型药丸（私聊才有，本地群聊各角色各用各的模型）。
func (a *app) wbComposerTools(c *ui.Context, k api.ConversationKey) func() {
	kit := a.workbench.shell.kit
	if kit == nil {
		return nil
	}
	if st := &a.workbench.shell.tools; st.gen != a.srcGen {
		*st = wbToolsState{gen: a.srcGen}
	}
	char := ""
	if k.Scene == "private" {
		char = charOfConv(k)
	}
	if char == "" {
		return nil
	}
	a.loadModelsOnce()
	return func() {
		a.wbModelPill(c, kit, char)
	}
}

// loadModelsOnce 给药丸读一次模型设置。不能每帧调 enterModels：不在设置页时每帧都有 leave 把“进过”清掉，
// 那样每帧都发一次读取，还一直占着 busy，选了模型也写不进去。
func (a *app) loadModelsOnce() {
	st := &a.workbench.shell.tools
	if st.modelsAsked || a.models.loaded {
		return
	}
	st.modelsAsked = true
	a.enterModels()
}

// wbDemoTools 是演示模式的药丸：角色取会话的观察者，模型列表来自演示的模型设置。
func (a *app) wbDemoTools(c *ui.Context, char string) func() {
	kit := a.workbench.shell.kit
	if kit == nil {
		return nil
	}
	a.loadModelsOnce()
	return func() { a.wbModelPill(c, kit, char) }
}

// wbModelPill 显示这个角色配的说话模型，点开按供应商分组换。写入和设置页是同一个 modelJob，失败时值不变。
func (a *app) wbModelPill(c *ui.Context, kit *winshell.Kit, char string) {
	s, st := &a.models, &a.workbench.shell.tools
	current := ""
	for _, ch := range s.view.Characters {
		if ch.ID == char {
			current = ch.ConfiguredModel
		}
	}
	if current == "" {
		if ch, ok := a.charOf(char); ok {
			current = ch.Model
		}
	}
	if current == "" {
		return
	}
	target := modelTarget{field: config.CharacterModel, character: char}
	hint := "这个角色用的模型"
	if note := s.notes[target]; note != "" {
		hint = note
	}
	var items []winshell.MenuItem
	if s.loaded && s.view.ModelsEditable {
		items = s.modelMenuItems(current, func(id string) func() {
			return func() {
				if id != current {
					a.modelJob(target, &api.ModelSettingsChange{Field: target.field, Character: char, String: &id}, false)
				}
			}
		})
	}
	kit.PillMenu(c, "composer-model", s.name(current), hint, winshell.IconSpark, &st.modelOpen, items)
}
