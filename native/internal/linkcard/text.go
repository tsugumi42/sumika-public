package linkcard

import (
	"image"
	"image/color"
	"math"
	"strings"
	"unicode"

	"github.com/go-text/typesetting/di"
	tsfont "github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"

	"sumika-native/internal/assets/svgdoc"
)

type textAlign uint8

const (
	alignStart textAlign = iota
	alignCenter
	alignEnd
)

var (
	trimFeatures = []shaping.FontFeature{
		{Tag: ot.MustNewTag("chws"), Value: 1},
		{Tag: ot.MustNewTag("liga"), Value: 1},
		{Tag: ot.MustNewTag("clig"), Value: 1},
		{Tag: ot.MustNewTag("calt"), Value: 1},
		{Tag: ot.MustNewTag("kern"), Value: 1},
	}
	plainFeatures = []shaping.FontFeature{
		{Tag: ot.MustNewTag("liga"), Value: 1},
		{Tag: ot.MustNewTag("clig"), Value: 1},
		{Tag: ot.MustNewTag("calt"), Value: 1},
		{Tag: ot.MustNewTag("kern"), Value: 1},
	}
)

type shapedRun struct {
	face   *tsfont.Face
	out    shaping.Output
	color  color.RGBA
	emoji  *svgdoc.Doc
	objW   float32
	objH   float32
	objDes float32
	adv    float32
}

type shapedLine struct {
	runs     []shapedRun
	width    float32
	y        float32
	height   float32
	ascent   float32
	descent  float32
	fontSize float32
}

type textLayout struct {
	lines []shapedLine
	w, h  float32
}

func fixedToFloat32(v fixed.Int26_6) float32 { return float32(v) / 64.0 }

func float32ToFixed(v float32) fixed.Int26_6 { return fixed.Int26_6(math.Round(float64(v * 64.0))) }

func faceMetrics(f *tsfont.Face, size, minLine float32) (lineH, ascent, descent float32) {
	if f != nil {
		if ext, ok := f.FontHExtents(); ok && f.Upem() > 0 {
			s := size / float32(f.Upem())
			asc := ext.Ascender * s
			desc := -ext.Descender * s
			gap := ext.LineGap * s
			if asc <= 0 {
				asc = size * 0.8
			}
			if desc < 0 {
				desc = size * 0.2
			}
			nat := asc + desc + max(gap, 0)
			if nat < minLine {
				nat = minLine
			}
			return nat, asc, desc
		}
	}
	lh := max(size*1.2, minLine)
	return lh, size * 0.8, size * 0.2
}

func resolveFaceForRune(faces []*tsfont.Face, r rune) *tsfont.Face {
	for _, f := range faces {
		if f == nil {
			continue
		}
		if _, ok := f.NominalGlyph(r); ok {
			return f
		}
	}
	for _, f := range faces {
		if f != nil {
			return f
		}
	}
	return nil
}

func shapePlainRun(shaper *shaping.HarfbuzzShaper, faces []*tsfont.Face, runes []rune, size float32, features []shaping.FontFeature, col color.RGBA) []shapedRun {
	if len(runes) == 0 {
		return nil
	}
	var out []shapedRun
	fSize := float32ToFixed(size)
	for i := 0; i < len(runes); {
		f := resolveFaceForRune(faces, runes[i])
		j := i + 1
		for j < len(runes) && resolveFaceForRune(faces, runes[j]) == f {
			j++
		}
		if f == nil {
			i = j
			continue
		}
		res := shaper.Shape(shaping.Input{
			Text:         runes,
			RunStart:     i,
			RunEnd:       j,
			Direction:    di.DirectionLTR,
			Face:         f,
			FontFeatures: features,
			Size:         fSize,
		})
		out = append(out, shapedRun{
			face:  f,
			out:   res,
			color: col,
			adv:   fixedToFloat32(res.Advance),
		})
		i = j
	}
	return out
}

// isBreakableRune reports whether a line wrap break is allowed after/around r (CJK/ideographs/fullwidth punctuation).
func isBreakableRune(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch {
	case r >= 0x2E80 && r <= 0x9FFF: // CJK radicals, punctuation, kana, han
		return true
	case r >= 0xAC00 && r <= 0xD7AF: // Hangul
		return true
	case r >= 0xF900 && r <= 0xFAFF: // CJK compatibility ideographs
		return true
	case r >= 0xFE30 && r <= 0xFE6F: // CJK compatibility forms
		return true
	case r >= 0xFF00 && r <= 0xFFEF: // Fullwidth forms
		return true
	case r >= 0x20000 && r <= 0x2FA1F: // CJK Extension B+
		return true
	case r == '—' || r == '…' || r == '·' || r == '/' || r == '-' || r == '｜':
		return true
	}
	return false
}

// isNoLineStartRune keeps closing punctuation attached to the preceding character when possible.
func isNoLineStartRune(r rune) bool {
	switch r {
	case '，', '。', '、', '！', '？', '：', '；', '）', '」', '』', '】', '》', '”', '’',
		',', '.', '!', '?', ':', ';', ')', ']', '}':
		return true
	}
	return false
}

// atom is an indivisible inline unit (a word, a CJK rune, a space, or an inline emoji).
type atom struct {
	text   string
	weight int
	color  color.RGBA
	emoji  *svgdoc.Doc
	objW   float32
	objH   float32
	objDes float32
	space  bool
	noHead bool
}

func spansToLines(spans []textSpan, defaultWeight int, defaultColor color.RGBA) [][]atom {
	var lines [][]atom
	var cur []atom
	for _, sp := range spans {
		w := sp.Weight
		if w == 0 {
			w = defaultWeight
		}
		c := sp.Color
		if c.A == 0 {
			c = defaultColor
		}
		if sp.Emoji != nil {
			cur = append(cur, atom{
				text:   sp.Text,
				weight: w,
				color:  c,
				emoji:  sp.Emoji,
				objW:   sp.ObjectWidth,
				objH:   sp.ObjectHeight,
				objDes: sp.ObjectDescent,
			})
			continue
		}
		parts := strings.Split(strings.ReplaceAll(sp.Text, "\r\n", "\n"), "\n")
		for pi, part := range parts {
			if pi > 0 {
				lines = append(lines, cur)
				cur = nil
			}
			rs := []rune(part)
			for i := 0; i < len(rs); {
				r := rs[i]
				if unicode.IsSpace(r) {
					j := i + 1
					for j < len(rs) && unicode.IsSpace(rs[j]) {
						j++
					}
					cur = append(cur, atom{text: string(rs[i:j]), weight: w, color: c, space: true})
					i = j
					continue
				}
				if isBreakableRune(r) {
					cur = append(cur, atom{text: string(r), weight: w, color: c, noHead: isNoLineStartRune(r)})
					i++
					continue
				}
				j := i + 1
				for j < len(rs) && !isBreakableRune(rs[j]) {
					j++
				}
				cur = append(cur, atom{text: string(rs[i:j]), weight: w, color: c})
				i = j
			}
		}
	}
	lines = append(lines, cur)
	return lines
}

func shapeAtomsLine(fs *fontSet, shaper *shaping.HarfbuzzShaper, atoms []atom, size, line float32, defaultWeight int, features []shaping.FontFeature) shapedLine {
	faces := fs.facesFor(defaultWeight)
	lh, asc, desc := faceMetrics(faces[0], size, line)
	sl := shapedLine{height: lh, ascent: asc, descent: desc, fontSize: size}

	// Merge contiguous text atoms sharing weight and color so HarfBuzz shapes full words & punctuation pairs (chws/kern/liga).
	for i := 0; i < len(atoms); {
		a := atoms[i]
		if a.emoji != nil {
			sl.runs = append(sl.runs, shapedRun{
				emoji:  a.emoji,
				color:  a.color,
				objW:   a.objW,
				objH:   a.objH,
				objDes: a.objDes,
				adv:    a.objW,
			})
			sl.width += a.objW
			i++
			continue
		}
		var sb strings.Builder
		sb.WriteString(a.text)
		j := i + 1
		for j < len(atoms) && atoms[j].emoji == nil && atoms[j].weight == a.weight && atoms[j].color == a.color {
			sb.WriteString(atoms[j].text)
			j++
		}
		runFaces := fs.facesFor(a.weight)
		runs := shapePlainRun(shaper, runFaces, []rune(sb.String()), size, features, a.color)
		for _, r := range runs {
			sl.runs = append(sl.runs, r)
			sl.width += r.adv
		}
		i = j
	}
	return sl
}

func measureAtomWidth(fs *fontSet, shaper *shaping.HarfbuzzShaper, a atom, size float32, features []shaping.FontFeature) float32 {
	if a.emoji != nil {
		return a.objW
	}
	runs := shapePlainRun(shaper, fs.facesFor(a.weight), []rune(a.text), size, features, a.color)
	var w float32
	for _, r := range runs {
		w += r.adv
	}
	return w
}

func shapeRichLayout(fs *fontSet, spans []textSpan, size, line float32, weight int, maxWidth float32, maxLines int, defaultColor color.RGBA, features []shaping.FontFeature) textLayout {
	var shaper shaping.HarfbuzzShaper
	hardLines := spansToLines(spans, weight, defaultColor)
	var outLines []shapedLine

	emit := func(atoms []atom) {
		sl := shapeAtomsLine(fs, &shaper, atoms, size, line, weight, features)
		outLines = append(outLines, sl)
	}

	for _, hl := range hardLines {
		if maxWidth <= 0 || len(hl) == 0 {
			emit(hl)
			continue
		}
		// Fast path: check if entire hard line already fits (exact HarfBuzz width including chws).
		full := shapeAtomsLine(fs, &shaper, hl, size, line, weight, features)
		if full.width <= maxWidth+0.25 {
			outLines = append(outLines, full)
			continue
		}
		// Wrap greedily with exact line-level verification so chws/kerning stays accurate.
		var cur []atom
		var estW float32
		for idx := 0; idx < len(hl); idx++ {
			a := hl[idx]
			if len(cur) == 0 && a.space {
				continue
			}
			aw := measureAtomWidth(fs, &shaper, a, size, features)
			if len(cur) > 0 && estW+aw > maxWidth+0.25 {
				// Re-measure exact shaped width of cur+a because chws can shrink adjacent CJK punctuation.
				trial := append(append([]atom(nil), cur...), a)
				exactW := shapeAtomsLine(fs, &shaper, trial, size, line, weight, features).width
				if exactW <= maxWidth+0.25 {
					cur = trial
					estW = exactW
					continue
				}
				// Trim trailing spaces before flushing line.
				for len(cur) > 0 && cur[len(cur)-1].space {
					cur = cur[:len(cur)-1]
				}
				// Avoid stranding closing punctuation at start of next line when cur has >1 atom.
				if a.noHead && len(cur) > 1 && !cur[len(cur)-1].space {
					last := cur[len(cur)-1]
					cur = cur[:len(cur)-1]
					emit(cur)
					cur = []atom{last, a}
					estW = shapeAtomsLine(fs, &shaper, cur, size, line, weight, features).width
					continue
				}
				emit(cur)
				cur = nil
				estW = 0
				if a.space {
					continue
				}
			}
			// If a single long non-CJK token exceeds maxWidth on an empty line, break by rune.
			if len(cur) == 0 && a.emoji == nil && aw > maxWidth+0.25 && len([]rune(a.text)) > 1 {
				rs := []rune(a.text)
				start := 0
				for start < len(rs) {
					lo, hi := start+1, len(rs)
					best := start + 1
					for lo <= hi {
						mid := (lo + hi) / 2
						seg := atom{text: string(rs[start:mid]), weight: a.weight, color: a.color}
						w := measureAtomWidth(fs, &shaper, seg, size, features)
						if w <= maxWidth+0.25 {
							best = mid
							lo = mid + 1
						} else {
							hi = mid - 1
						}
					}
					piece := atom{text: string(rs[start:best]), weight: a.weight, color: a.color}
					if best < len(rs) {
						emit([]atom{piece})
					} else {
						cur = []atom{piece}
						estW = measureAtomWidth(fs, &shaper, piece, size, features)
					}
					start = best
				}
				continue
			}
			cur = append(cur, a)
			estW += aw
		}
		if len(cur) > 0 {
			emit(cur)
		}
	}

	if maxLines > 0 && len(outLines) > maxLines {
		outLines = outLines[:maxLines]
	}
	var y, maxW float32
	for i := range outLines {
		outLines[i].y = y
		y += outLines[i].height
		if outLines[i].width > maxW {
			maxW = outLines[i].width
		}
	}
	return textLayout{lines: outLines, w: maxW, h: y}
}

func drawTextLayout(dst *image.RGBA, clip *image.Alpha, tl textLayout, originX, originY, boxW, scale float32, align textAlign) {
	if dst == nil {
		return
	}
	for _, ln := range tl.lines {
		startX := originX
		switch align {
		case alignCenter:
			startX = originX + (boxW-ln.width)/2
		case alignEnd:
			startX = originX + boxW - ln.width
		}
		penX := startX
		// Vertically center glyph em-box inside line height.
		visH := ln.ascent + ln.descent
		baselineY := originY + ln.y + (ln.height-visH)/2 + ln.ascent

		for _, run := range ln.runs {
			if run.emoji != nil {
				d := ln.fontSize * emojiImage
				ex := (penX + (run.objW-d)/2) * scale
				ey := (originY + ln.y + (ln.height-d)/2 + run.objDes*0.25) * scale
				run.emoji.Draw(dst, svgdoc.Rect{X: ex, Y: ey, W: d * scale, H: d * scale}, run.color)
				penX += run.adv
				continue
			}
			if run.face == nil || run.face.Upem() == 0 {
				penX += run.adv
				continue
			}
			upemScale := float64(ln.fontSize*scale) / float64(run.face.Upem())
			for _, g := range run.out.Glyphs {
				gx := float64((penX + fixedToFloat32(g.XOffset)) * scale)
				gy := float64((baselineY - fixedToFloat32(g.YOffset)) * scale)
				if outline, ok := run.face.GlyphDataOutline(g.GlyphID); ok && len(outline.Segments) > 0 {
					var p svgdoc.Path
					for _, seg := range outline.Segments {
						switch seg.Op {
						case ot.SegmentOpMoveTo:
							p.MoveTo(gx+float64(seg.Args[0].X)*upemScale, gy-float64(seg.Args[0].Y)*upemScale)
						case ot.SegmentOpLineTo:
							p.LineTo(gx+float64(seg.Args[0].X)*upemScale, gy-float64(seg.Args[0].Y)*upemScale)
						case ot.SegmentOpQuadTo:
							p.QuadTo(
								gx+float64(seg.Args[0].X)*upemScale, gy-float64(seg.Args[0].Y)*upemScale,
								gx+float64(seg.Args[1].X)*upemScale, gy-float64(seg.Args[1].Y)*upemScale,
							)
						case ot.SegmentOpCubeTo:
							p.CubeTo(
								gx+float64(seg.Args[0].X)*upemScale, gy-float64(seg.Args[0].Y)*upemScale,
								gx+float64(seg.Args[1].X)*upemScale, gy-float64(seg.Args[1].Y)*upemScale,
								gx+float64(seg.Args[2].X)*upemScale, gy-float64(seg.Args[2].Y)*upemScale,
							)
						}
					}
					svgdoc.FillPath(dst, clip, &p, run.color, false)
				}
				penX += fixedToFloat32(g.Advance)
			}
		}
	}
}
