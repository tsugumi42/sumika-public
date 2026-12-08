package linkcard

// 卡片上的表情用 Twemoji 的 SVG 画（CC-BY 4.0，jdecked/twemoji，ADR-150），
// 正文切成普通字和表情序列，有图的表情换成一个 U+FFFC 内嵌对象，量和画用同一份 textSpan。
// 没有 Twemoji 目录、或这个序列没有图时退回字体画。

import (
	"image/color"
	"strings"

	"sumika-native/internal/assets/emoji"
	"sumika-native/internal/assets/svgdoc"
)

// 照 X 网页的表情图：高宽 1.2em、左右各留 0.075em、vertical-align -20%（相对行高）
const (
	emojiImage  float32 = 1.2
	emojiMargin float32 = 0.075
	emojiDrop   float32 = 0.2
)

type textSpan struct {
	Text          string
	Weight        int
	Color         color.RGBA
	Emoji         *svgdoc.Doc
	ObjectWidth   float32
	ObjectHeight  float32
	ObjectDescent float32
}

// emojiSpans 把字排成 Span：有图的表情换成 U+FFFC 对象，objs 按对象在整段字里的字序号（rune）记图。
// line 是这段字的行高（vertical-align -20% 相对行高）。一个表情都没有时就是一个 Span，和直接排字一样。
func emojiSpans(set *emoji.Set, s string, size, line float32) (sp []textSpan, objs map[int]*svgdoc.Doc) {
	n := 0
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			sp = append(sp, textSpan{Text: text.String()})
			text.Reset()
		}
	}
	for _, p := range emoji.Split(s) {
		var svg *svgdoc.Doc
		if p.Emoji {
			svg = set.SVG(p.Text)
		}
		if svg == nil {
			text.WriteString(p.Text)
			n += len([]rune(p.Text))
			continue
		}
		flush()
		drop := emojiDrop * line
		sp = append(sp, textSpan{
			Text:          "\uFFFC",
			Emoji:         svg,
			ObjectWidth:   size * (emojiImage + 2*emojiMargin),
			ObjectHeight:  size*emojiImage - drop,
			ObjectDescent: drop,
		})
		if objs == nil {
			objs = map[int]*svgdoc.Doc{}
		}
		objs[n] = svg
		n++
	}
	flush()
	if len(sp) == 0 {
		sp = []textSpan{{Text: s}}
	}
	return sp, objs
}
