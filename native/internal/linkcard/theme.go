package linkcard

import (
	"image/color"
	"math"
	"time"
	// Windows 上不靠系统时区库：用 Go 自带的时区数据找 Asia/Shanghai
	_ "time/tzdata"
)

// 推特卡片的配色：照 react-tweet 的 light 和 dark（就是 X 的“昏暗”）两套变量
const (
	ThemeAuto  = "auto"
	ThemeLight = "light"
	ThemeDark  = "dark"
)

var beijing = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600) // 中国没有夏令时，取不到时区数据时固定东八区
}()

// ThemeAt 是这一刻该用的配色：设置写死 light / dark 就照设置；auto（以及没写、写了别的）按北京时间，
// 06:00 ≤ t < 18:00 浅色，其余深色。不看本机时区。
func ThemeAt(setting string, now time.Time) string {
	switch setting {
	case ThemeLight, ThemeDark:
		return setting
	}
	if h := now.In(beijing).Hour(); h >= 6 && h < 18 {
		return ThemeLight
	}
	return ThemeDark
}

func rgb(r, g, b uint8) color.RGBA { return color.RGBA{R: r, G: g, B: b, A: 255} }

func withAlpha(c color.RGBA, a float32) color.RGBA {
	if a < 0 {
		a = 0
	}
	if a > 1 {
		a = 1
	}
	c.A = uint8(math.Round(float64(a * 255)))
	return c
}

type tweetColors struct {
	bg, border, text, secondary, blue, placeholder color.RGBA
	badgeBlue, badgeGold, badgeGray                color.RGBA
}

func colorsFor(theme string) tweetColors {
	c := tweetColors{
		bg: rgb(255, 255, 255), border: rgb(207, 217, 222), text: rgb(15, 20, 25), secondary: rgb(83, 100, 113),
		blue: rgb(29, 155, 240), placeholder: rgb(247, 249, 249),
	}
	if theme == ThemeDark {
		c.bg, c.border, c.text, c.secondary, c.placeholder = rgb(21, 32, 43), rgb(66, 83, 100), rgb(247, 249, 249), rgb(139, 152, 165), rgb(30, 39, 50)
	}
	// 认证标：蓝、金、灰。蓝和灰照 react-tweet；金是商家认证常见的金黄
	c.badgeBlue, c.badgeGold, c.badgeGray = rgb(29, 155, 240), rgb(226, 176, 22), rgb(130, 154, 171)
	return c
}
