package main

// 窗口主题状态：持有桌面外观偏好（明暗模式、字体、字号），每帧应用到 winshell.Kit。
import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sumika-native/internal/desksettings"
)

type appearanceState struct {
	settings    desksettings.Appearance
	inited      bool
	revision    uint64
	notice      string
	appliedDark bool
	textDirty   bool // 字号在滑块上拖着改了、还没写盘（松手才写）
	dark        bool // 这一帧窗口是不是夜间（随系统或用户选的）：外壳据此挑令牌的深浅
	buttonsSet  bool
	save        func(desksettings.Appearance, uint64)
	bundled     bundledFont
}

func (a *app) initLook() {
	if !a.look.inited {
		a.look.settings = desksettings.DefaultAppearance()
		a.look.inited = true
	}
}

func (a *app) lookFont() string {
	a.initLook()
	if a.look.settings.Font != "" {
		return a.look.settings.Font
	}
	return desksettings.DefaultFont
}

func (a *app) applyLook(c *ui.Context) {
	a.initLook()
	s := &a.look
	dark := c.Theme().Dark // 切换前为 mygo 按系统给出的基础主题明暗。
	if s.settings.Mode != "system" {
		dark = s.settings.Mode == "night"
	}
	s.dark = dark
	kit := a.wbKit(dark, a.lookFont())
	c.SetTheme(&kit.Theme)
	if a.win != nil && (!s.buttonsSet || s.appliedDark != dark) {
		if dark {
			a.win.SetWindowButtonsTheme(mygo.ThemeDark)
		} else {
			a.win.SetWindowButtonsTheme(mygo.ThemeLight)
		}
		s.appliedDark, s.buttonsSet = dark, true
	}
}

func (a *app) setFontFamily(family string) {
	a.initLook()
	if family == "" {
		family = desksettings.DefaultFont
	}
	a.look.settings.Font = family
	a.persistLook()
}

func (a *app) persistLook() {
	s := &a.look
	s.revision++
	s.notice = ""
	if s.save != nil {
		s.save(s.settings, s.revision)
	}
}

func (a *app) resetLook() {
	s := &a.look
	s.settings = desksettings.DefaultAppearance()
	s.inited = true
	s.textDirty = false
	a.persistLook()
}
