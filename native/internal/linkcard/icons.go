package linkcard

import (
	"sync"

	"sumika-native/internal/assets/icons"
	"sumika-native/internal/assets/svgdoc"
)

// 互动行的四个图标取自公共图标包（MingCute line 版，24×24），颜色是 currentColor，跟着前景色走：
// 回复 chat_3、转推 repeat、喜欢 heart、浏览 chart_bar。
var actionIconNames = map[string]string{
	"reply":  "chat_3",
	"repost": "repeat",
	"like":   "heart",
	"views":  "chart_bar",
}

var actionIcons = sync.OnceValue(func() map[string]*svgdoc.Doc {
	out := make(map[string]*svgdoc.Doc, len(actionIconNames))
	for name, mc := range actionIconNames {
		out[name] = icons.Must(mc, false)
	}
	return out
})
