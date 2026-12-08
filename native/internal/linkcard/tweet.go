package linkcard

// 推特卡片（规格-链接发送改版 C1、附录 C）：照 X 网页（react-tweet 的 CSS）画一张帖子的图。
// 版式按 550 逻辑像素宽排、按 720/550 放大成 720 像素宽的图，所以下面的数都是 react-tweet 的 CSS 像素原值。
// 这里不读网络和文件：头像、媒体由宿主下好、解好码再交进来；文字由宿主先过文字守卫。

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"sumika-native/internal/assets/emoji"
	"sumika-native/internal/assets/svgdoc"
	"sumika-native/internal/linktrunc"
)

// TweetMedia 是一张图或一个视频的缩略图
type TweetMedia struct {
	Image *Bitmap
	Video bool
	Ratio float64
}

// TweetAuthor 是作者；Verification 是 none / blue / business / government，空或别的都不画认证标
type TweetAuthor struct {
	Name, Account, Verification string
	Avatar                      *Bitmap
}

// Stat 是一个互动数；OK 为假是取数没给，不画这一项（不画成 0）
type Stat struct {
	N  int64
	OK bool
}

// Tweet 是一张推特卡片的全部内容。Quote 只画一层；QuoteGone 非空时画一个只写这句话的引用框。
type Tweet struct {
	Author                         TweetAuthor
	Text                           string
	Media                          []TweetMedia
	Quote                          *Tweet
	QuoteGone                      string
	Published                      time.Time
	Replies, Reposts, Likes, Views Stat
	Poll                           *TweetPoll
	Flow                           []FlowBlock
	TranslationNote                string
}

const (
	tweetW        float32 = 550
	cardBorder    float32 = 1
	padX          float32 = 16
	padY          float32 = 12
	avatarSize    float32 = 48
	authorGap     float32 = 8
	headerSize    float32 = 15
	headerLine    float32 = 20
	headerPB      float32 = 12
	badgeSize     float32 = 18.75
	badgeGap      float32 = 2
	bodySize      float32 = 20
	bodyLine      float32 = 24
	mediaMT       float32 = 12
	mediaGap      float32 = 2
	frameRadius   float32 = 12
	quoteMY       float32 = 12
	quotePad      float32 = 12
	quoteAvatar   float32 = 20
	quoteBodySize float32 = 15
	quoteBodyLine float32 = 20
	quoteBodyMT   float32 = 4
	quoteBodyMB   float32 = 12
	infoMT        float32 = 2
	infoSize      float32 = 15
	infoLine      float32 = 20
	actionsMT     float32 = 4
	actionsPT     float32 = 4
	actionSize    float32 = 14
	actionIcon    float32 = 17.5
	actionWrap    float32 = 28
	actionTextML  float32 = 4
	multiRatio    float32 = 0.5625
	noteSize      float32 = 13
	noteLine      float32 = 18
	noteMT        float32 = 4
	minBodyLines          = 3
	minQuoteLines         = 2
)

const tweetScale = float32(Width) / tweetW

type box struct{ X, Y, W, H float32 }

type cell struct {
	box
	m    TweetMedia
	more int
}

type action struct {
	icon string
	at   box
	text string
	tx   float32
	w    float32
}

type tweetLayout struct {
	H                       float32
	avatar, name, handle    box
	badge                   box
	badgeKind               string
	nameText, handleText    string
	body                    box
	note                    box
	noteText                string
	bodyLines, bodyAll      int
	bodyText                string
	media                   box
	cells                   []cell
	flow                    []flowBox
	poll                    box
	pollRows                []pollRow
	pollFoot                box
	pollFootText            string
	quote                   box
	qAvatar, qName, qHandle box
	qBadge                  box
	qBadgeKind              string
	qNameText, qHandleText  string
	qBody                   box
	qBodyLines, qBodyAll    int
	qBodyText               string
	qMedia                  box
	qCells                  []cell
	qGone                   string
	timeBox                 box
	timeText                string
	viewsText               string
	actionsLine             box
	actions                 []action
}

type measurer struct {
	fs     *fontSet
	family string
	emoji  *emoji.Set
}

func (m measurer) shape(s string, size, line float32, weight int, width float32) textLayout {
	sp, _ := emojiSpans(m.emoji, s, size, line)
	return shapeRichLayout(m.fs, sp, size, line, weight, width, 0, color.RGBA{A: 255}, trimFeatures)
}

func (m measurer) block(s string, size, line float32, weight int, width float32, limit int) (n int, h float32, all int) {
	if strings.TrimSpace(s) == "" {
		return 0, 0, 0
	}
	ls := m.shape(s, size, line, weight, width).lines
	all = len(ls)
	n = all
	if limit > 0 && n > limit {
		n = limit
	}
	if n == 0 {
		return 0, 0, all
	}
	last := ls[n-1]
	return n, last.y + last.height, all
}

func (m measurer) blockFit(s string, size, line float32, weight int, width float32, limit int) (shown string, n int, h float32, all int) {
	n, h, all = m.block(s, size, line, weight, width, 0)
	if limit <= 0 || all <= limit {
		return s, n, h, all
	}
	shown, _ = linktrunc.FitBodyLines(s, limit, func(d string) int {
		lines, _, _ := m.block(d, size, line, weight, width, 0)
		return lines
	})
	n, h, _ = m.block(shown, size, line, weight, width, 0)
	return shown, n, h, all
}

func (m measurer) lineHeight(size, line float32, weight int) float32 {
	_, h, _ := m.block("国Ag", size, line, weight, 0, 1)
	return max(h, line)
}

func (m measurer) width(s string, size float32, weight int) float32 {
	sp, _ := emojiSpans(m.emoji, s, size, size)
	return shapeRichLayout(m.fs, sp, size, size, weight, 0, 1, color.RGBA{A: 255}, trimFeatures).w
}

func (m measurer) widthPlain(s string, size float32, weight int) float32 {
	sp, _ := emojiSpans(m.emoji, s, size, size)
	return shapeRichLayout(m.fs, sp, size, size, weight, 0, 1, color.RGBA{A: 255}, plainFeatures).w
}

func badgeKind(v string) string {
	switch v {
	case "blue", "business", "government":
		return v
	}
	return ""
}

func mediaRatio(m TweetMedia) float32 {
	r := m.Ratio
	if r <= 0 && m.Image != nil {
		if w, h := m.Image.Size(); w > 0 {
			r = float64(h) / float64(w)
		}
	}
	if r <= 0 {
		r = float64(multiRatio)
	}
	return float32(r)
}

func grid(media []TweetMedia, x, y, w float32, singleMax float32, scale float32) (float32, []cell) {
	n := len(media)
	if n == 0 {
		return 0, nil
	}
	var h float32
	if n == 1 {
		h = w * min(max(mediaRatio(media[0]), 0.5), singleMax)
	} else {
		h = w * multiRatio
	}
	h = float32(math.Round(float64(h * scale)))
	half := (w - mediaGap) / 2
	halfH := (h - mediaGap) / 2
	at := func(i int, b box) cell { return cell{box: b, m: media[i]} }
	var cells []cell
	switch n {
	case 1:
		cells = []cell{at(0, box{x, y, w, h})}
	case 2:
		cells = []cell{at(0, box{x, y, half, h}), at(1, box{x + half + mediaGap, y, half, h})}
	case 3:
		cells = []cell{at(0, box{x, y, half, h}), at(1, box{x + half + mediaGap, y, half, halfH}), at(2, box{x + half + mediaGap, y + halfH + mediaGap, half, halfH})}
	default:
		cells = []cell{at(0, box{x, y, half, halfH}), at(1, box{x + half + mediaGap, y, half, halfH}), at(2, box{x, y + halfH + mediaGap, half, halfH}), at(3, box{x + half + mediaGap, y + halfH + mediaGap, half, halfH})}
		cells[3].more = n - 4
	}
	return h, cells
}

type fit struct {
	body, quote int
	media       float32
	long        bool
}

func layoutTweet(t Tweet, m measurer, f fit) tweetLayout {
	var l tweetLayout
	left := cardBorder + padX
	cw := tweetW - 2*left
	y := cardBorder + padY
	l.avatar = box{left, y, avatarSize, avatarSize}
	ax := left + avatarSize + authorGap
	maxName := cw - avatarSize - 2*authorGap
	l.badgeKind = badgeKind(t.Author.Verification)
	nameMax := maxName
	if l.badgeKind != "" {
		nameMax -= badgeSize + badgeGap
	}
	l.nameText = strings.TrimSpace(t.Author.Name)
	l.handleText = ""
	if a := strings.TrimSpace(t.Author.Account); a != "" {
		l.handleText = "@" + a
	}
	hl := m.lineHeight(headerSize, headerLine, 700)
	nameW := min(m.width(l.nameText, headerSize, 700), nameMax)
	top := y + (avatarSize-2*hl)/2
	l.name = box{ax, top, nameW, hl}
	if l.badgeKind != "" {
		l.badge = box{ax + nameW + badgeGap, top + (hl-badgeSize)/2, badgeSize, badgeSize}
	}
	l.handle = box{ax, top + hl, min(m.width(l.handleText, headerSize, 400), maxName), hl}
	y += avatarSize + headerPB

	if f.long {
		blocks := t.flowBlocks()
		flow, ey := layoutFlow(blocks, m, left, cw, y)
		l.flow = flow
		var texts []string
		for _, fb := range flow {
			if fb.kind == FlowPara || fb.kind == FlowHeading {
				texts = append(texts, fb.text)
				l.bodyLines += fb.lines
			}
		}
		l.bodyText = strings.Join(texts, "\n\n")
		l.bodyAll = l.bodyLines
		l.body = box{left, y, cw, ey - y}
		y = ey
		y = l.layoutNote(t, m, left, cw, y)
		if len(flow) > 0 {
			y += paraGap
		}
		if len(t.Flow) == 0 && len(t.Media) > 0 {
			y += mediaMT
			h, cells := grid(t.Media, left+cardBorder, y+cardBorder, cw-2*cardBorder, 1, f.media)
			l.media = box{left, y, cw, h + 2*cardBorder}
			l.cells = cells
			y += l.media.H
		}
	} else {
		shown, n, bh, all := m.blockFit(t.Text, bodySize, bodyLine, 400, cw, f.body)
		l.bodyText, l.bodyLines, l.bodyAll = shown, n, all
		l.body = box{left, y, cw, bh}
		y += l.body.H
		y = l.layoutNote(t, m, left, cw, y)

		if len(t.Media) > 0 {
			y += mediaMT
			h, cells := grid(t.Media, left+cardBorder, y+cardBorder, cw-2*cardBorder, 1, f.media)
			l.media = box{left, y, cw, h + 2*cardBorder}
			l.cells = cells
			y += l.media.H
		}
	}
	y = l.layoutPoll(t.Poll, m, left, cw, y)
	if t.Quote != nil || t.QuoteGone != "" {
		y += quoteMY
		qy := y
		qx := left + cardBorder + quotePad
		qw := cw - 2*cardBorder - 2*quotePad
		y += cardBorder + quotePad
		if t.Quote == nil {
			l.qGone = t.QuoteGone
			gh := m.lineHeight(quoteBodySize, quoteBodyLine, 400)
			l.qBody = box{qx, y, qw, gh}
			l.qBodyLines = 1
			y += gh + quotePad
		} else {
			q := t.Quote
			l.qAvatar = box{qx, y, quoteAvatar, quoteAvatar}
			nx := qx + quoteAvatar + authorGap
			l.qBadgeKind = badgeKind(q.Author.Verification)
			l.qNameText = strings.TrimSpace(q.Author.Name)
			if a := strings.TrimSpace(q.Author.Account); a != "" {
				l.qHandleText = "@" + a
			}
			room := qw - quoteAvatar - authorGap
			if l.qBadgeKind != "" {
				room -= badgeSize + badgeGap
			}
			qn := min(m.width(l.qNameText, headerSize, 700), room*0.7)
			l.qName = box{nx, y, qn, hl}
			l.qAvatar.Y = y + (hl-quoteAvatar)/2
			hx := nx + qn + 2
			if l.qBadgeKind != "" {
				l.qBadge = box{nx + qn + badgeGap, y + (hl-badgeSize)/2, badgeSize, badgeSize}
				hx += badgeSize + badgeGap
			}
			l.qHandle = box{hx, y, max(0, qx+qw-hx), hl}
			y += hl
			qshown, qn2, qbh, qall := m.blockFit(q.Text, quoteBodySize, quoteBodyLine, 400, qw, f.quote)
			l.qBodyText, l.qBodyLines, l.qBodyAll = qshown, qn2, qall
			if qn2 > 0 {
				y += quoteBodyMT
				l.qBody = box{qx, y, qw, qbh}
				y += l.qBody.H + quoteBodyMB
			} else {
				y += quoteBodyMB
			}
			if len(q.Media) > 0 {
				iw := cw - 2*cardBorder
				h, cells := grid(q.Media, left+cardBorder, y, iw, multiRatio, f.media)
				l.qMedia = box{left + cardBorder, y, iw, h}
				l.qCells = cells
				y += h
			}
		}
		y += cardBorder
		l.quote = box{left, qy, cw, y - qy}
		y += quoteMY
	}
	y += infoMT
	l.timeText = beijingStamp(t.Published)
	if t.Views.OK {
		l.viewsText = CompactCount(t.Views.N)
	}
	if l.timeText != "" || l.viewsText != "" {
		ih := m.lineHeight(infoSize, infoLine, 400)
		l.timeBox = box{left, y, cw, ih}
		y += ih
	}
	y += actionsMT
	l.actionsLine = box{left, y, cw, cardBorder}
	y += cardBorder + actionsPT
	var widths []float32
	for _, a := range []struct {
		icon string
		s    Stat
	}{{"reply", t.Replies}, {"repost", t.Reposts}, {"like", t.Likes}, {"views", t.Views}} {
		if !a.s.OK {
			continue
		}
		txt := CompactCount(a.s.N)
		l.actions = append(l.actions, action{icon: a.icon, text: txt})
		widths = append(widths, actionWrap+actionTextML+m.width(txt, actionSize, 700))
	}
	start, end := left-4, left+cw
	var gap, sum float32
	for _, w := range widths {
		sum += w
	}
	if n := len(widths); n > 1 {
		gap = (end - start - sum) / float32(n-1)
	}
	x := start
	for i := range l.actions {
		l.actions[i].at = box{x, y, actionWrap, actionWrap}
		l.actions[i].tx = x + actionWrap + actionTextML
		l.actions[i].w = widths[i]
		x += widths[i] + gap
	}
	y += actionWrap + padY + cardBorder
	l.H = y
	return l
}

func fitTweet(t Tweet, m measurer, capPx int) (tweetLayout, error) {
	if capPx == 0 {
		if l := layoutTweet(t, m, fit{media: 1, long: true}); l.H <= float32(TweetHardMaxHeight)/tweetScale {
			return l, nil
		}
		capPx = TweetHardMaxHeight
	}
	maxH := float32(capPx) / tweetScale
	f := fit{media: 1}
	l := layoutTweet(t, m, f)
	if l.H <= maxH {
		return l, nil
	}
	for l.H > maxH && l.bodyLines > minBodyLines {
		per := l.body.H / float32(l.bodyLines)
		over := int(math.Ceil(float64((l.H - maxH) / per)))
		f.body = max(minBodyLines, l.bodyLines-max(1, over))
		l = layoutTweet(t, m, f)
	}
	for l.H > maxH && l.qBodyLines > minQuoteLines && l.qGone == "" {
		f.quote = l.qBodyLines - 1
		l = layoutTweet(t, m, f)
	}
	for l.H > maxH && f.media > 0.5 {
		f.media -= 0.05
		l = layoutTweet(t, m, f)
	}
	if l.H > maxH {
		return l, fmt.Errorf("推特卡片收到最小也排不进%d像素", capPx)
	}
	return l, nil
}

func (l tweetLayout) infoText() string {
	switch {
	case l.viewsText == "":
		return l.timeText
	case l.timeText == "":
		return l.viewsText + " 查看"
	}
	return l.timeText + " · " + l.viewsText + " 查看"
}

func CompactCount(n int64) string {
	switch {
	case n >= 100_000_000:
		return trimZero(fmt.Sprintf("%.1f", float64(n)/1e8)) + "亿"
	case n >= 10_000:
		return trimZero(fmt.Sprintf("%.1f", float64(n)/1e4)) + "万"
	}
	return fmt.Sprint(n)
}
func trimZero(s string) string { return strings.TrimSuffix(s, ".0") }

func beijingStamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	b := t.In(beijing)
	half := "上午"
	if b.Hour() >= 12 {
		half = "下午"
	}
	h := b.Hour() % 12
	if h == 0 {
		h = 12
	}
	return fmt.Sprintf("%s%d:%02d · %d年%d月%d日", half, h, b.Minute(), b.Year(), int(b.Month()), b.Day())
}

func (t Tweet) Semantic() string {
	parts := []string{strings.TrimSpace(t.Author.Name + " @" + t.Author.Account), t.Text}
	if t.TranslationNote != "" && len(t.Flow) == 0 {
		parts = append(parts, t.TranslationNote)
	}
	if t.Poll != nil {
		for _, c := range t.Poll.Choices {
			parts = append(parts, c.Label)
		}
		parts = append(parts, t.Poll.Footer)
	}
	for _, b := range t.Flow {
		if b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	if t.Quote != nil {
		parts = append(parts, strings.TrimSpace(t.Quote.Author.Name+" @"+t.Quote.Author.Account), t.Quote.Text)
	} else if t.QuoteGone != "" {
		parts = append(parts, t.QuoteGone)
	}
	return strings.Join(parts, "\n")
}

// drawBadge 画认证标：八瓣圆章加白色对勾
func drawBadge(dst *image.RGBA, r svgdoc.Rect, c color.RGBA) {
	cx := float64(r.X + r.W/2)
	cy := float64(r.Y + r.H/2)
	R := float64(r.W / 2)
	var rosette svgdoc.Path
	const steps = 96
	for i := 0; i <= steps; i++ {
		a := float64(i) / steps * 2 * math.Pi
		rr := R * (0.9 + 0.1*math.Cos(8*a))
		x, y := cx+rr*math.Cos(a), cy+rr*math.Sin(a)
		if i == 0 {
			rosette.MoveTo(x, y)
		} else {
			rosette.LineTo(x, y)
		}
	}
	rosette.Close()
	svgdoc.FillPath(dst, nil, &rosette, c, false)

	var check svgdoc.Path
	check.MoveTo(cx-R*0.38, cy+R*0.02)
	check.LineTo(cx-R*0.1, cy+R*0.3)
	check.LineTo(cx+R*0.4, cy-R*0.28)
	svgdoc.StrokePath(dst, nil, &check, float32(R*0.2), rgb(255, 255, 255))
}

func drawPlay(dst *image.RGBA, clip *image.Alpha, r svgdoc.Rect, c color.RGBA) {
	d := min(r.W, r.H, 52*tweetScale)
	cx := float64(r.X + r.W/2)
	cy := float64(r.Y + r.H/2)
	var circle svgdoc.Path
	circle.AppendCircle(cx, cy, float64(d/2))
	svgdoc.FillPath(dst, clip, &circle, c, false)

	var tri svgdoc.Path
	tri.MoveTo(cx-float64(d)*0.14, cy-float64(d)*0.22)
	tri.LineTo(cx+float64(d)*0.24, cy)
	tri.LineTo(cx-float64(d)*0.14, cy+float64(d)*0.22)
	tri.Close()
	svgdoc.FillPath(dst, clip, &tri, rgb(255, 255, 255), false)
}

func scRect(b box) svgdoc.Rect {
	return svgdoc.Rect{
		X: b.X * tweetScale,
		Y: b.Y * tweetScale,
		W: b.W * tweetScale,
		H: b.H * tweetScale,
	}
}

func roundedClipMask(canvasBounds image.Rectangle, b box, radius float32) *image.Alpha {
	sr := scRect(b)
	mb := image.Rect(
		int(math.Floor(float64(sr.X))),
		int(math.Floor(float64(sr.Y))),
		int(math.Ceil(float64(sr.X+sr.W))),
		int(math.Ceil(float64(sr.Y+sr.H))),
	).Intersect(canvasBounds)
	if mb.Empty() {
		return nil
	}
	var p svgdoc.Path
	p.AppendRoundedRect(float64(sr.X), float64(sr.Y), float64(sr.W), float64(sr.H), float64(radius*tweetScale), float64(radius*tweetScale))
	return svgdoc.MaskPath(mb, &p, false)
}

func renderTweet(t Tweet, fs *fontSet, theme string, capPx int) (Output, error) {
	m := fs.measurer()
	l, err := fitTweet(t, m, capPx)
	if err != nil {
		return Output{}, err
	}
	col := colorsFor(theme)
	badgeColor := func(kind string) color.RGBA {
		switch kind {
		case "business":
			return col.badgeGold
		case "government":
			return col.badgeGray
		}
		return col.badgeBlue
	}

	var fields []FieldLayout
	field := func(name, text string, b box) {
		if b.W <= 0 && b.H <= 0 {
			return
		}
		px := func(v float32) int { return int(math.Round(float64(v * tweetScale))) }
		fields = append(fields, FieldLayout{Name: name, Text: text, X: px(b.X), Y: px(b.Y), W: px(b.X+b.W) - px(b.X), H: px(b.Y+b.H) - px(b.Y)})
	}

	h := l.H
	ph := int(math.Round(float64(h * tweetScale)))
	if ph > max(capPx, TweetHardMaxHeight) {
		return Output{}, errors.New("卡片高度超限")
	}
	if ph < 1 {
		ph = 1
	}

	img := image.NewRGBA(image.Rect(0, 0, Width, ph))
	fillSolid(img, col.bg)
	svgdoc.StrokeRoundedRect(img, nil, scRect(box{0, 0, tweetW, h}), frameRadius*tweetScale, cardBorder*tweetScale, col.border)

	drawText := func(s string, b box, size, line float32, weight int, lines int, c color.RGBA, align textAlign) {
		if s == "" || lines <= 0 {
			return
		}
		sp, _ := emojiSpans(m.emoji, s, size, line)
		maxW := b.W + 1
		if lines == 1 {
			maxW = 0
		}
		tl := shapeRichLayout(fs, sp, size, line, weight, maxW, lines, c, trimFeatures)
		clip := image.Rect(
			int(math.Floor(float64(b.X*tweetScale))),
			int(math.Floor(float64(b.Y*tweetScale))),
			int(math.Ceil(float64((b.X+b.W+1)*tweetScale))),
			int(math.Ceil(float64((b.Y+b.H+2)*tweetScale))),
		).Intersect(img.Bounds())
		var clipMask *image.Alpha
		if lines == 1 && tl.w > b.W+1 {
			clipMask = image.NewAlpha(clip)
			for i := range clipMask.Pix {
				clipMask.Pix[i] = 255
			}
		}
		drawTextLayout(img, clipMask, tl, b.X, b.Y, b.W, tweetScale, align)
	}

	drawImg := func(bmp *Bitmap, b box, radius float32, outerClip *image.Alpha) {
		sr := scRect(b)
		if radius > 0 {
			svgdoc.FillRoundedRect(img, outerClip, sr, radius*tweetScale, col.placeholder)
			if bmp != nil {
				clip := roundedClipMask(img.Bounds(), b, radius)
				drawBitmapFit(img, clip, bmp, sr, true)
			}
			return
		}
		svgdoc.FillRoundedRect(img, outerClip, sr, 0, col.placeholder)
		if bmp != nil {
			drawBitmapFit(img, outerClip, bmp, sr, true)
		}
	}

	drawCells := func(cs []cell, clip *image.Alpha) {
		for _, ce := range cs {
			drawImg(ce.m.Image, ce.box, 0, clip)
			if ce.m.Image == nil {
				tl := shapeRichLayout(fs, []textSpan{{Text: "图片未加载"}}, 14, 20, 400, ce.W, 1, col.secondary, trimFeatures)
				drawTextLayout(img, clip, tl, ce.X, ce.Y+(ce.H-tl.h)/2, ce.W, tweetScale, alignCenter)
			}
			if ce.m.Video {
				drawPlay(img, clip, scRect(ce.box), col.blue)
			}
			if ce.more > 0 {
				svgdoc.FillRoundedRect(img, clip, scRect(ce.box), 0, withAlpha(rgb(0, 0, 0), 0.45))
				tl := shapeRichLayout(fs, []textSpan{{Text: fmt.Sprintf("+%d", ce.more)}}, 26, 32, 700, ce.W, 1, rgb(255, 255, 255), trimFeatures)
				drawTextLayout(img, clip, tl, ce.X, ce.Y+(ce.H-tl.h)/2, ce.W, tweetScale, alignCenter)
			}
		}
	}

	drawImg(t.Author.Avatar, l.avatar, avatarSize/2, nil)
	field("avatar", "", l.avatar)
	drawText(l.nameText, l.name, headerSize, headerLine, 700, 1, col.text, alignStart)
	field("name", l.nameText, l.name)
	if l.badgeKind != "" {
		drawBadge(img, scRect(l.badge), badgeColor(l.badgeKind))
		field("badge", l.badgeKind, l.badge)
	}
	drawText(l.handleText, l.handle, headerSize, headerLine, 400, 1, col.secondary, alignStart)
	field("handle", l.handleText, l.handle)

	if len(l.flow) > 0 {
		for i, fb := range l.flow {
			switch fb.kind {
			case FlowPara:
				drawText(fb.text, fb.box, bodySize, bodyLine, 400, fb.lines, col.text, alignStart)
			case FlowHeading:
				drawText(fb.text, fb.box, headingSize, headingLine, 700, fb.lines, col.text, alignStart)
			case FlowRule:
				svgdoc.FillRoundedRect(img, nil, scRect(fb.box), 0, col.border)
			case FlowImage:
				mb := fb.box
				clip := roundedClipMask(img.Bounds(), mb, frameRadius)
				svgdoc.FillRoundedRect(img, clip, scRect(mb), frameRadius*tweetScale, col.border)
				inner := cell{box: box{mb.X + cardBorder, mb.Y + cardBorder, mb.W - 2*cardBorder, mb.H - 2*cardBorder}, m: fb.m}
				drawCells([]cell{inner}, clip)
				svgdoc.StrokeRoundedRect(img, nil, scRect(mb), frameRadius*tweetScale, cardBorder*tweetScale, col.border)
				field(fmt.Sprintf("flow-%d", i), string(fb.kind), mb)
			}
		}
		if l.bodyLines > 0 {
			field("body", l.bodyText, l.body)
		}
	} else {
		drawText(l.bodyText, l.body, bodySize, bodyLine, 400, l.bodyLines, col.text, alignStart)
		if l.bodyLines > 0 {
			field("body", l.bodyText, l.body)
		}
	}

	if l.noteText != "" {
		drawText(l.noteText, l.note, noteSize, noteLine, 400, 1, col.secondary, alignStart)
		field("translation-note", l.noteText, l.note)
	}

	if len(l.cells) > 0 {
		mb := l.media
		clip := roundedClipMask(img.Bounds(), mb, frameRadius)
		svgdoc.FillRoundedRect(img, clip, scRect(mb), frameRadius*tweetScale, col.border)
		drawCells(l.cells, clip)
		svgdoc.StrokeRoundedRect(img, nil, scRect(mb), frameRadius*tweetScale, cardBorder*tweetScale, col.border)
		field("media", fmt.Sprint(len(t.Media)), mb)
		for i, ce := range l.cells {
			field(fmt.Sprintf("media-%d", i), "", ce.box)
		}
	}

	if l.poll.H > 0 {
		barLead, barRest := withAlpha(col.blue, 0.35), col.border
		for _, pr := range l.pollRows {
			clip := roundedClipMask(img.Bounds(), pr.box, pollRadius)
			svgdoc.FillRoundedRect(img, clip, scRect(pr.box), pollRadius*tweetScale, col.placeholder)
			if pr.fill > 0 {
				bar := barRest
				if pr.lead {
					bar = barLead
				}
				svgdoc.FillRoundedRect(img, clip, scRect(box{pr.box.X, pr.box.Y, pr.fill, pr.box.H}), 0, bar)
			}
			lh := m.lineHeight(pollSize, 20, 400)
			weight := 400
			if pr.lead {
				weight = 700
			}
			ty := pr.box.Y + (pr.box.H-lh)/2
			drawText(pr.label, box{pr.box.X + pollPadX, ty, pr.box.W - 2*pollPadX - 56, lh}, pollSize, 20, weight, 1, col.text, alignStart)
			if pr.pct != "" {
				drawText(pr.pct, box{pr.box.X + pr.box.W - pollPadX - 56, ty, 56, lh}, pollSize, 20, weight, 1, col.text, alignEnd)
			}
		}
		field("poll", fmt.Sprint(len(l.pollRows)), l.poll)
		if l.pollFootText != "" {
			drawText(l.pollFootText, l.pollFoot, pollSize, 20, 400, 1, col.secondary, alignStart)
		}
	}

	if l.quote.H > 0 {
		qb := l.quote
		if len(l.qCells) > 0 {
			clip := roundedClipMask(img.Bounds(), qb, frameRadius)
			drawCells(l.qCells, clip)
		}
		svgdoc.StrokeRoundedRect(img, nil, scRect(qb), frameRadius*tweetScale, cardBorder*tweetScale, col.border)
		field("quote", "", qb)
		if l.qGone != "" {
			drawText(l.qGone, l.qBody, quoteBodySize, quoteBodyLine, 400, 1, col.secondary, alignStart)
			field("quote-gone", l.qGone, l.qBody)
		} else {
			drawImg(t.Quote.Author.Avatar, l.qAvatar, quoteAvatar/2, nil)
			field("quote-avatar", "", l.qAvatar)
			drawText(l.qNameText, l.qName, headerSize, headerLine, 700, 1, col.text, alignStart)
			field("quote-name", l.qNameText, l.qName)
			if l.qBadgeKind != "" {
				drawBadge(img, scRect(l.qBadge), badgeColor(l.qBadgeKind))
				field("quote-badge", l.qBadgeKind, l.qBadge)
			}
			drawText(l.qHandleText, l.qHandle, headerSize, headerLine, 400, 1, col.secondary, alignStart)
			drawText(l.qBodyText, l.qBody, quoteBodySize, quoteBodyLine, 400, l.qBodyLines, col.text, alignStart)
			if l.qBodyLines > 0 {
				field("quote-body", l.qBodyText, l.qBody)
			}
			if len(l.qCells) > 0 {
				field("quote-media", fmt.Sprint(len(t.Quote.Media)), l.qMedia)
			}
		}
	}

	if l.timeBox.H > 0 {
		var sp []textSpan
		if l.timeText != "" {
			sep := ""
			if l.viewsText != "" {
				sep = " · "
			}
			sp = append(sp, textSpan{Text: l.timeText + sep})
		}
		if l.viewsText != "" {
			sp = append(sp, textSpan{Text: l.viewsText, Weight: 700, Color: col.text}, textSpan{Text: " 查看"})
		}
		b := l.timeBox
		tl := shapeRichLayout(fs, sp, infoSize, infoLine, 400, 0, 1, col.secondary, trimFeatures)
		drawTextLayout(img, nil, tl, b.X, b.Y, b.W, tweetScale, alignStart)
		field("time", l.infoText(), l.timeBox)
	}

	svgdoc.FillRoundedRect(img, nil, scRect(l.actionsLine), 0, col.border)
	icons := actionIcons()
	for _, a := range l.actions {
		ib := box{a.at.X + (actionWrap-actionIcon)/2, a.at.Y + (actionWrap-actionIcon)/2, actionIcon, actionIcon}
		if ic := icons[a.icon]; ic != nil {
			ic.Draw(img, scRect(ib), col.secondary)
		}
		ah := m.lineHeight(actionSize, 16, 700)
		tb := box{a.tx, a.at.Y + (actionWrap-ah)/2, a.w - (a.tx - a.at.X), ah}
		drawText(a.text, tb, actionSize, 16, 700, 1, col.secondary, alignStart)
		field("action-"+a.icon, a.text, box{a.at.X, a.at.Y, a.w, actionWrap})
	}

	out := Output{Layout: fields}
	if err := encode(&out, img, ph); err != nil {
		return Output{}, err
	}
	return out, nil
}

func (l *tweetLayout) layoutNote(t Tweet, m measurer, left, cw, y float32) float32 {
	note := strings.TrimSpace(t.TranslationNote)
	if note == "" || len(t.Flow) > 0 || strings.TrimSpace(t.Text) == "" {
		return y
	}
	y += noteMT
	h := m.lineHeight(noteSize, noteLine, 400)
	l.note, l.noteText = box{left, y, cw, h}, note
	return y + h
}
