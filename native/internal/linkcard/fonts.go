package linkcard

// 推特卡片与通用卡片的字体：文渊圆体为主，缺的字用 Maple Mono NF CN 兜，再缺回落到内置 Go Regular 字体。
// 表情先用 Twemoji SVG 绘制（emoji.go），没有图才回落字体。
// 字体解析和排版全部使用纯 Go 的 go-text/typesetting（无 GUI 框架或系统渲染器依赖）。

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode"

	tsfont "github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"golang.org/x/image/font/gofont/goregular"

	"sumika-native/internal/assets"
	"sumika-native/internal/assets/emoji"
	"sumika-native/internal/assets/fonts"
)

const (
	familyPrimary  = "Sumika Card WenYuan"
	familyFallback = "Sumika Card Maple"
)

var wghtTag = ot.MustNewTag("wght")

// fontFace 是一份解析后的纯 Go 字体及其常规/粗体 Face（每个 fontSet 独占 Face，不跨协程复用）。
type fontFace struct {
	path     string
	font     *tsfont.Font
	boldFont *tsfont.Font
	regFace  *tsfont.Face
	boldFace *tsfont.Face
	// cover 只给测试：替代字表说有没有这个字
	cover func(rune) bool
}

func newFontFace(path string, f, bold *tsfont.Font) *fontFace {
	ff := &fontFace{path: path, font: f, boldFont: bold}
	if f != nil {
		ff.regFace = tsfont.NewFace(f)
		if bold != nil {
			ff.boldFace = tsfont.NewFace(bold)
		} else {
			bf := tsfont.NewFace(f)
			bf.SetVariations([]tsfont.Variation{{Tag: wghtTag, Value: 700}})
			ff.boldFace = bf
		}
	}
	return ff
}

func (f *fontFace) faceFor(weight int) *tsfont.Face {
	if f == nil {
		return nil
	}
	if weight >= 600 && f.boldFace != nil {
		return f.boldFace
	}
	return f.regFace
}

func (f *fontFace) has(r rune) bool {
	if f != nil && f.cover != nil {
		return f.cover(r)
	}
	if f == nil || f.font == nil {
		return false
	}
	_, ok := f.font.Cmap.Lookup(r)
	return ok
}

// fontSet 是卡片用的一套字体；只在渲染 worker 里用。
type fontSet struct {
	primary, fallback *fontFace
	builtin           *fontFace
	// family 保留字族列表字符串（用于诊断日志与兼容测试）
	family string
	// issues 是加载时出的问题（找不到、解析失败），每次渲染都带进 Coverage
	issues []string
	// emoji 是 Twemoji 的图；nil 表示没找到目录
	emoji *emoji.Set
}

func (fs *fontSet) measurer() measurer {
	return measurer{fs: fs, family: fs.family, emoji: fs.emoji}
}

func (fs *fontSet) facesFor(weight int) []*tsfont.Face {
	var out []*tsfont.Face
	if fs != nil {
		if f := fs.primary.faceFor(weight); f != nil {
			out = append(out, f)
		}
		if f := fs.fallback.faceFor(weight); f != nil {
			out = append(out, f)
		}
		if f := fs.builtin.faceFor(weight); f != nil {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		out = append(out, builtinFace().faceFor(weight))
	}
	return out
}

type fontCacheKey struct {
	family  string
	path    string
	size    int64
	modNano int64
}

type cachedFontPair struct {
	reg  *tsfont.Font
	bold *tsfont.Font
}

// 进程级只读字体缓存：48 MB 文渊圆体与 Maple 字表在同进程内全局共享，
// 避免多 Renderer 或后台预热重复读盘与堆内存暴涨；每个 fontFace 各自持有独立 *tsfont.Face 保证并发安全。
var (
	sharedFontMu sync.Mutex
	sharedFonts  = map[fontCacheKey]cachedFontPair{}

	builtinFontOnce sync.Once
	builtinTSFont   *tsfont.Font

	defaultCardFontsMu sync.Mutex
	defaultCardFontSet *fontSet
)

func builtinFont() *tsfont.Font {
	builtinFontOnce.Do(func() {
		f, err := tsfont.ParseTTF(bytes.NewReader(goregular.TTF))
		if err == nil && f != nil {
			builtinTSFont = f.Font
		}
	})
	return builtinTSFont
}

func builtinFace() *fontFace {
	return newFontFace("goregular", builtinFont(), nil)
}

func getDefaultCardFonts() *fontSet {
	defaultCardFontsMu.Lock()
	defer defaultCardFontsMu.Unlock()
	if defaultCardFontSet == nil {
		defaultCardFontSet = loadFontsWithCache(Options{}, func([]byte, string) error { return nil }, true, cardDefaultFont)
	}
	return defaultCardFontSet
}

func loadFace(path, family string, register func([]byte, string) error, useCache bool, siblings ...string) (*fontFace, error) {
	if useCache {
		st, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		key := fontCacheKey{family: family, path: filepath.Clean(path), size: st.Size(), modNano: st.ModTime().UnixNano()}
		sharedFontMu.Lock()
		defer sharedFontMu.Unlock()
		if cached, ok := sharedFonts[key]; ok {
			return newFontFace(path, cached.reg, cached.bold), nil
		}
		face, err := loadFaceUncached(path, family, register, siblings...)
		if err != nil {
			return nil, err
		}
		sharedFonts[key] = cachedFontPair{reg: face.font, bold: face.boldFont}
		return face, nil
	}
	return loadFaceUncached(path, family, register, siblings...)
}

func loadFaceUncached(path, family string, register func([]byte, string) error, siblings ...string) (*fontFace, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f, err := tsfont.ParseTTF(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("读不了字表：%w", err)
	}
	if register != nil {
		if err := register(b, family); err != nil {
			return nil, fmt.Errorf("注册失败：%w", err)
		}
	}
	var boldFont *tsfont.Font
	for _, s := range siblings {
		if sb, err := os.ReadFile(s); err == nil {
			if register != nil {
				_ = register(sb, family)
			}
			if bf, perr := tsfont.ParseTTF(bytes.NewReader(sb)); perr == nil && bf != nil && boldFont == nil {
				boldFont = bf.Font
			}
		}
	}
	return newFontFace(path, f.Font, boldFont), nil
}

func primaryCandidates(o Options) []string {
	if len(o.FontPaths) > 0 {
		return o.FontPaths
	}
	return fonts.WenYuanCandidates(fonts.Options{})
}

func fallbackCandidates(o Options) []string {
	if o.FallbackFontPaths != nil {
		return o.FallbackFontPaths
	}
	return fonts.MapleCandidates(fonts.Options{}, 400)
}

func loadFonts(o Options, register func([]byte, string) error, themeFont string) *fontSet {
	return loadFontsWithCache(o, register, false, themeFont)
}

func loadFontsWithCache(o Options, register func([]byte, string) error, useCache bool, themeFont string) *fontSet {
	fs := &fontSet{builtin: builtinFace()}
	var tried []string
	for _, p := range primaryCandidates(o) {
		face, err := loadFace(p, familyPrimary, register, useCache)
		if err == nil {
			fs.primary = face
			break
		}
		tried = append(tried, filepath.Base(p)+"："+shortErr(err))
	}
	if fs.primary == nil {
		fs.issues = append(fs.issues, "文渊圆体没加载（"+strings.Join(tried, "；")+"），卡片用 Maple Mono 和系统字体画")
	}
	tried = tried[:0]
	for _, p := range fallbackCandidates(o) {
		bold := strings.Replace(p, "-Regular.", "-Bold.", 1)
		face, err := loadFace(p, familyFallback, register, useCache, bold)
		if err == nil {
			fs.fallback = face
			break
		}
		tried = append(tried, filepath.Base(p)+"："+shortErr(err))
	}
	if fs.fallback == nil {
		fs.issues = append(fs.issues, "Maple Mono NF CN 没加载（"+strings.Join(tried, "；")+"），文渊圆体缺的字直接交系统字体")
	}
	var fams []string
	switch {
	case fs.primary != nil:
		fams = append(fams, familyPrimary)
		if fs.fallback != nil {
			fams = append(fams, familyFallback)
		}
		if themeFont != "" {
			fams = append(fams, themeFont)
		}
	default:
		if themeFont != "" {
			fams = append(fams, themeFont)
		}
		if fs.fallback != nil {
			fams = append(fams, familyFallback)
		}
	}
	if len(fams) == 0 {
		fams = append(fams, "system-ui")
	}
	fs.family = strings.Join(fams, ", ")
	if dir, tried := assets.Twemoji(o.EmojiDir); dir != "" {
		fs.emoji = emoji.NewSet(dir)
	} else {
		fs.issues = append(fs.issues, "没找到 Twemoji 表情图（找了 "+strings.Join(tried, "；")+"），表情交系统字体画")
	}
	return fs
}

func shortErr(err error) string {
	if os.IsNotExist(err) {
		return "没有这个文件"
	}
	return err.Error()
}

// Coverage 是一张卡片上的字由谁来画：文渊圆体有的、它缺而 Maple 兜住的、两个都缺交给系统字体的（彩色表情单独数）。
type Coverage struct {
	Total      int      `json:"total"`
	Primary    int      `json:"primary"`
	Emoji      int      `json:"emoji"`
	ByFallback []rune   `json:"by_fallback"`
	Uncovered  []rune   `json:"uncovered"`
	Missing    []rune   `json:"missing_in_primary"`
	Issues     []string `json:"issues,omitempty"`
}

func skipRune(r rune) bool {
	return unicode.IsSpace(r) || unicode.IsControl(r) || r == 0x200D || r == 0x200B || r == 0xFEFF ||
		(r >= 0xFE00 && r <= 0xFE0F) || (r >= 0xE0100 && r <= 0xE01EF) || (r >= 0x1F3FB && r <= 0x1F3FF) || (r >= 0xE0020 && r <= 0xE007F)
}

func emojiRune(r rune) bool {
	return (r >= 0x1F000 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF) || (r >= 0x1F1E6 && r <= 0x1F1FF) || r == 0x2B50 || r == 0x2B55 || r == 0x203C || r == 0x2049
}

func (fs *fontSet) check(texts ...string) Coverage {
	cov := Coverage{Issues: fs.issues}
	seen := map[rune]bool{}
	seenEmoji := map[string]bool{}
	for _, t := range texts {
		var plain strings.Builder
		for _, p := range emoji.Split(t) {
			if p.Emoji && fs.emoji.SVG(p.Text) != nil {
				if !seenEmoji[p.Text] {
					seenEmoji[p.Text] = true
					cov.Total++
					cov.Emoji++
				}
				continue
			}
			plain.WriteString(p.Text)
		}
		for _, r := range plain.String() {
			if seen[r] || skipRune(r) {
				continue
			}
			seen[r] = true
			cov.Total++
			switch {
			case fs.primary.has(r):
				cov.Primary++
			case fs.fallback.has(r):
				cov.Missing = append(cov.Missing, r)
				cov.ByFallback = append(cov.ByFallback, r)
			case emojiRune(r):
				cov.Emoji++
			default:
				cov.Missing = append(cov.Missing, r)
				cov.Uncovered = append(cov.Uncovered, r)
			}
		}
	}
	for _, s := range [][]rune{cov.Missing, cov.ByFallback, cov.Uncovered} {
		sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	}
	return cov
}

func (c Coverage) Summary() string {
	var parts []string
	parts = append(parts, c.Issues...)
	if len(c.Missing) > 0 {
		parts = append(parts, fmt.Sprintf("文渊圆体缺 %d 个字，Maple Mono 兜住 %d 个（%s），剩 %d 个交系统字体（%s）",
			len(c.Missing), len(c.ByFallback), clipRunes(c.ByFallback), len(c.Uncovered), clipRunes(c.Uncovered)))
	}
	return strings.Join(parts, "；")
}

func clipRunes(rs []rune) string {
	if len(rs) == 0 {
		return "无"
	}
	var b strings.Builder
	for i, r := range rs {
		if i == 20 {
			b.WriteString("…")
			break
		}
		fmt.Fprintf(&b, "%c", r)
	}
	return b.String()
}
