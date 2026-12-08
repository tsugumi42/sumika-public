// Package linkcard 只负责已过政策和文字守卫的链接卡片，不读网络或文件。
package linkcard

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"sync"
	"time"

	// Steam 创意工坊等站的封面是 WebP，常是 VP8X 扩展格式（x/image/webp 只认基础格式，会报 invalid format）；
	// 这个纯 Go 解码器认全部 WebP（含动图，取第一帧），导入后 image.Decode 才认。
	_ "github.com/gen2brain/vpx/webp"

	"sumika-native/internal/assets/svgdoc"
)

const Width = 720
const maxHeight = 960

// DefaultTweetMaxHeight 是推特卡片高度封顶的默认值（图上像素，linkReader.expand.tweetCard.maxHeight）：
// 0 不封顶（用户 2026-11-13 定，QQ 这边默认不封顶），长推文整张画出来，但仍有硬上限 TweetHardMaxHeight，到了再按截断规则截；
// 要封顶写 480～8000 的像素值，旧的封顶是 960。通用卡片（Render）的 maxHeight 960 是另一回事，不动。
const (
	DefaultTweetMaxHeight = 0
	TweetHardMaxHeight    = 8000
	TweetMinMaxHeight     = 480
)
const maxEncoded = 2_000_000

// 通用链接卡片的浅色底板配色与默认字体（沿用原有纯白浅色卡片样式）。
var (
	cardBackground = rgb(255, 255, 255)
	cardSurface    = rgb(255, 255, 255)
	cardText       = rgb(0, 0, 0)
	cardTextMuted  = rgb(153, 153, 153)
)

const cardDefaultFont = ""

// Data 中的文字须由宿主先检查；封面是完成解码的位图，绘制不做 I/O。
type Data struct {
	Title, Author, DateDuration string
	Stats                       []string
	Cover                       *Bitmap
	// CoverIssue 非空说明有封面但没取到或解不开：画一块占位并写这句话。
	// Cover 和 CoverIssue 都空说明这个页面本来就没有封面（比如 Mastodon 帖子），不画封面区。
	CoverIssue string
}
type FieldLayout struct {
	Name, Text string
	X, Y, W, H int
}
type Output struct {
	Bytes         []byte
	MIME          string
	Width, Height int
	Layout        []FieldLayout
	// Theme、Coverage 只有推特卡片有：用的配色，和这张卡上的字由哪个字体画（fonts.go）
	Theme    string
	Coverage *Coverage
}

// Options 是渲染器的设置；零值能用（配色按北京时间、字体从 exe 旁的 fonts/ 和开发目录找）。
type Options struct {
	Theme             func() string
	MaxHeight         func() int
	Now               func() time.Time
	Logf              func(string, ...any)
	FontPaths         []string
	FallbackFontPaths []string
	EmojiDir          string
	// register 只给测试观测字体加载回调；nil 表示无需额外注册回调。
	register func([]byte, string) error
}
type request struct {
	ctx    context.Context
	data   Data
	tweet  *Tweet
	warmup bool
	done   chan response
}
type response struct {
	out Output
	err error
}

// Renderer 独占离屏渲染 worker；并发调用排入同一个 worker。
type Renderer struct {
	jobs         chan request
	stop         chan struct{}
	done         chan struct{}
	once         sync.Once
	warmupOnce   sync.Once
	opt          Options
	useFontCache bool
	fonts        *fontSet
}

func New() *Renderer { return NewWith(Options{}) }

func NewWith(o Options) *Renderer {
	if o.Now == nil {
		o.Now = time.Now
	}
	useFontCache := o.register == nil
	if o.register == nil {
		o.register = func([]byte, string) error { return nil }
	}
	r := &Renderer{jobs: make(chan request), stop: make(chan struct{}), done: make(chan struct{}), opt: o, useFontCache: useFontCache}
	go func() {
		defer close(r.done)
		for {
			select {
			case <-r.stop:
				return
			case j := <-r.jobs:
				if j.warmup {
					select {
					case <-r.stop:
						return
					default:
					}
					r.ensureFonts()
					continue
				}
				if err := j.ctx.Err(); err != nil {
					j.done <- response{err: err}
					continue
				}
				var out Output
				var err error
				if j.tweet != nil {
					out, err = r.renderTweet(*j.tweet)
				} else {
					out, err = render(j.data)
				}
				j.done <- response{out: out, err: err}
			}
		}
	}()
	return r
}

func (r *Renderer) tweetCap() int {
	v := DefaultTweetMaxHeight
	if r.opt.MaxHeight != nil {
		if c := r.opt.MaxHeight(); c >= 0 {
			v = c
		}
	}
	if v > 0 {
		v = min(max(v, TweetMinMaxHeight), TweetHardMaxHeight)
	}
	return v
}

func (r *Renderer) Uncapped() bool { return r.tweetCap() == 0 }

func (r *Renderer) Close() { r.once.Do(func() { close(r.stop) }); <-r.done }

func (r *Renderer) WarmupFonts() {
	if r == nil {
		return
	}
	r.warmupOnce.Do(func() {
		go func() {
			select {
			case <-r.stop:
				return
			case r.jobs <- request{ctx: context.Background(), warmup: true}:
			}
		}()
	})
}

func (r *Renderer) ensureFonts() {
	if r.fonts != nil {
		return
	}
	r.fonts = loadFontsWithCache(r.opt, r.opt.register, r.useFontCache, cardDefaultFont)
	for _, s := range r.fonts.issues {
		r.logf("推特卡片：%s", s)
	}
}

func (r *Renderer) Render(ctx context.Context, d Data) (Output, error) {
	return r.submit(ctx, request{ctx: ctx, data: d, done: make(chan response, 1)})
}

func (r *Renderer) RenderTweet(ctx context.Context, t Tweet) (Output, error) {
	return r.submit(ctx, request{ctx: ctx, tweet: &t, done: make(chan response, 1)})
}

func (r *Renderer) renderTweet(t Tweet) (Output, error) {
	r.ensureFonts()
	setting := ThemeAuto
	if r.opt.Theme != nil {
		setting = r.opt.Theme()
	}
	th := ThemeAt(setting, r.opt.Now())
	texts := []string{t.Author.Name, t.Author.Account, t.Text, beijingStamp(t.Published)}
	if t.Quote != nil {
		texts = append(texts, t.Quote.Author.Name, t.Quote.Author.Account, t.Quote.Text)
	}
	cov := r.fonts.check(texts...)
	if len(cov.Missing) > 0 {
		r.logf("推特卡片：%s", Coverage{Missing: cov.Missing, ByFallback: cov.ByFallback, Uncovered: cov.Uncovered}.Summary())
	}
	out, err := renderTweet(t, r.fonts, th, r.tweetCap())
	if err != nil {
		return Output{}, err
	}
	out.Theme, out.Coverage = th, &cov
	return out, nil
}

func (r *Renderer) logf(format string, args ...any) {
	if r.opt.Logf != nil {
		r.opt.Logf(format, args...)
	}
}

func (r *Renderer) submit(ctx context.Context, j request) (Output, error) {
	select {
	case <-ctx.Done():
		return Output{}, ctx.Err()
	case <-r.stop:
		return Output{}, errors.New("卡片渲染已关闭")
	case r.jobs <- j:
	}
	select {
	case <-ctx.Done():
		return Output{}, ctx.Err()
	case v := <-j.done:
		return v.out, v.err
	}
}

// DecodeCover 在分配像素之前检查实际容器尺寸，不把封面尺寸当视频尺寸。
func DecodeCover(b []byte) (*Bitmap, error) { return DecodeCoverReader(bytes.NewReader(b)) }
func DecodeCoverReader(r io.ReadSeeker) (*Bitmap, error) {
	cfg, _, err := image.DecodeConfig(r)
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 40_000_000 {
		return nil, errors.New("封面像素超限")
	}
	if _, err = r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(r)
	if err != nil {
		return nil, err
	}
	return NewBitmap(img), nil
}

func render(d Data) (Output, error) {
	fs := getDefaultCardFonts()
	var out Output
	type textItem struct {
		layout textLayout
		x, y   int
		w, h   int
	}
	var items []textItem

	y := 24
	hasCover := d.Cover != nil || d.CoverIssue != ""
	coverY := y
	if hasCover {
		out.Layout = append(out.Layout, FieldLayout{Name: "cover", X: 24, Y: y, W: 672, H: 378})
		y += 378 + 16
	}

	add := func(name, text string, size, line float32, limit int, gap int) error {
		if strings.TrimSpace(text) == "" {
			return nil
		}
		tl := shapeRichLayout(fs, []textSpan{{Text: text}}, size, line, 400, 672, limit, cardText, plainFeatures)
		n := max(1, len(tl.lines))
		height := n * int(line)
		// Normalize each line's Y/Height to the fixed grid line height.
		for i := range tl.lines {
			tl.lines[i].y = float32(i) * line
			tl.lines[i].height = line
		}
		tl.h = float32(height)
		if y+height+26 > maxHeight {
			return errors.New("卡片关键数据无法在960像素内排完")
		}
		out.Layout = append(out.Layout, FieldLayout{Name: name, Text: text, X: 24, Y: y, W: 672, H: height})
		items = append(items, textItem{layout: tl, x: 24, y: y, w: 672, h: height})
		y += height + gap
		return nil
	}

	if err := add("title", d.Title, 30, 40, 2, 16); err != nil {
		return Output{}, err
	}
	if err := add("author", d.Author, 28, 36, 1, 16); err != nil {
		return Output{}, err
	}
	if err := add("date-duration", d.DateDuration, 24, 32, 0, 0); err != nil {
		return Output{}, err
	}
	for _, s := range d.Stats {
		if err := add("stats", s, 24, 32, 0, 0); err != nil {
			return Output{}, err
		}
	}
	if d.CoverIssue != "" {
		if err := add("cover-issue", d.CoverIssue, 24, 32, 0, 0); err != nil {
			return Output{}, err
		}
	}
	h := y + 26
	if h > maxHeight {
		return Output{}, errors.New("卡片高度超限")
	}

	img := image.NewRGBA(image.Rect(0, 0, Width, h))
	fillSolid(img, cardBackground)

	if hasCover {
		cr := svgdoc.Rect{X: 24, Y: float32(coverY), W: 672, H: 378}
		svgdoc.FillRoundedRect(img, nil, cr, 16, cardSurface)
		if d.Cover != nil {
			var cp svgdoc.Path
			cp.AppendRoundedRect(float64(cr.X), float64(cr.Y), float64(cr.W), float64(cr.H), 16, 16)
			clip := svgdoc.MaskPath(image.Rect(24, coverY, 24+672, coverY+378), &cp, false)
			drawBitmapFit(img, clip, d.Cover, cr, false)
		} else {
			tl := shapeRichLayout(fs, []textSpan{{Text: "封面不可用"}}, 24, 32, 400, 672, 1, cardTextMuted, plainFeatures)
			drawTextLayout(img, nil, tl, 24, float32(coverY)+(378-tl.h)/2, 672, 1, alignCenter)
		}
	}
	for _, it := range items {
		drawTextLayout(img, nil, it.layout, float32(it.x), float32(it.y), float32(it.w), 1, alignStart)
	}
	if err := encode(&out, img, h); err != nil {
		return Output{}, err
	}
	return out, nil
}

const cardDirectJPEGHeight = 2400

var errPNGTooLarge = errors.New("png exceeds limit")

type boundedBuffer struct {
	buf   *bytes.Buffer
	limit int
}

func (w boundedBuffer) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.limit {
		return 0, errPNGTooLarge
	}
	return w.buf.Write(p)
}

func likelyExceedsPNG(img *image.RGBA, h int) bool {
	if h < cardDirectJPEGHeight {
		return false
	}
	w := min(Width, img.Bounds().Dx())
	maxY := min(h, img.Bounds().Dy())
	if w < 16 || maxY < cardDirectJPEGHeight {
		return false
	}
	const stepX, stepY = 8, 8
	samples, varied := 0, 0
	for y := 0; y < maxY; y += stepY {
		row := img.Pix[y*img.Stride:]
		for x := stepX; x < w; x += stepX {
			i0 := (x - stepX) * 4
			i1 := x * 4
			dr := int(row[i1]) - int(row[i0])
			dg := int(row[i1+1]) - int(row[i0+1])
			db := int(row[i1+2]) - int(row[i0+2])
			if dr < 0 {
				dr = -dr
			}
			if dg < 0 {
				dg = -dg
			}
			if db < 0 {
				db = -db
			}
			samples++
			if dr+dg+db >= 18 {
				varied++
			}
		}
	}
	return samples > 0 && int64(w)*int64(maxY)*int64(varied)/int64(samples) > 700_000
}

func encode(out *Output, img *image.RGBA, h int) error {
	out.Width, out.Height = Width, h
	cropped := img.SubImage(image.Rect(0, 0, Width, h))
	var b bytes.Buffer
	needJPEG := likelyExceedsPNG(img, h)
	if !needJPEG {
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		err := enc.Encode(boundedBuffer{buf: &b, limit: maxEncoded}, cropped)
		switch {
		case err == nil:
			out.MIME = "image/png"
			out.Bytes = b.Bytes()
			return nil
		case errors.Is(err, errPNGTooLarge):
			needJPEG = true
		default:
			return err
		}
	}
	for _, q := range []int{90, 80, 70} {
		b.Reset()
		if err := jpeg.Encode(&b, cropped, &jpeg.Options{Quality: q}); err != nil {
			return err
		}
		out.MIME = "image/jpeg"
		if b.Len() <= maxEncoded {
			out.Bytes = b.Bytes()
			return nil
		}
	}
	return errors.New("卡片编码超过2 MB")
}

func (d Data) Semantic() string {
	var lines []string
	for _, s := range append([]string{d.Title, d.Author, d.DateDuration}, d.Stats...) {
		if strings.TrimSpace(s) != "" {
			lines = append(lines, s)
		}
	}
	return strings.Join(lines, "\n")
}
