package svgdoc

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image/color"
	"io"
	"math"
	"strconv"
	"strings"
)

type parseState struct {
	fill         color.RGBA
	fillNone     bool
	currentColor bool
	evenOdd      bool
	opacity      float32
	transform    Matrix
	clipID       string
}

func defaultState() parseState {
	return parseState{
		fill:      color.RGBA{A: 255},
		opacity:   1,
		transform: Identity(),
	}
}

type clipDef struct {
	path    Path
	evenOdd bool
}

// Parse parses an SVG document into a rasterizable Doc.
func Parse(data []byte) (*Doc, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("svgdoc: empty input")
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false

	var rootSeen bool
	doc := &Doc{}
	clips := map[string]clipDef{}
	stack := []parseState{defaultState()}
	inDefs := 0
	var activeClipID string
	var activeClip clipDef

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("svgdoc: xml: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			attrs := map[string]string{}
			for _, a := range t.Attr {
				attrs[strings.ToLower(a.Name.Local)] = strings.TrimSpace(a.Value)
			}
			if !rootSeen {
				if name != "svg" {
					return nil, fmt.Errorf("svgdoc: root element is <%s>, expected <svg>", name)
				}
				rootSeen = true
				doc.ViewBox = parseViewBox(attrs)
				st := inheritState(stack[len(stack)-1], attrs)
				stack = append(stack, st)
				continue
			}

			st := inheritState(stack[len(stack)-1], attrs)
			stack = append(stack, st)

			switch name {
			case "defs":
				inDefs++
				continue
			case "clippath":
				activeClipID = attrs["id"]
				activeClip = clipDef{evenOdd: strings.EqualFold(attrs["clip-rule"], "evenodd")}
				continue
			case "g", "svg":
				continue
			}

			p, ok, perr := shapePathOf(name, attrs)
			if perr != nil {
				return nil, perr
			}
			if !ok {
				continue
			}
			tp := p.Transform(st.transform)
			if activeClipID != "" {
				if strings.EqualFold(attrs["clip-rule"], "evenodd") {
					activeClip.evenOdd = true
				}
				activeClip.path.Append(tp)
				continue
			}
			if inDefs > 0 {
				continue
			}
			if st.fillNone || st.opacity <= 0 {
				continue
			}
			sh := Shape{
				Path:         tp,
				Fill:         st.fill,
				CurrentColor: st.currentColor,
				EvenOdd:      st.evenOdd,
				Opacity:      st.opacity,
			}
			if st.clipID != "" {
				if cd, found := clips[st.clipID]; found {
					cp := cd.path
					sh.Clip = &cp
					sh.ClipEvenOdd = cd.evenOdd
				}
			}
			doc.Shapes = append(doc.Shapes, sh)

		case xml.EndElement:
			name := strings.ToLower(t.Name.Local)
			if name == "defs" && inDefs > 0 {
				inDefs--
			}
			if name == "clippath" && activeClipID != "" {
				clips[activeClipID] = activeClip
				activeClipID = ""
				activeClip = clipDef{}
			}
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	if !rootSeen {
		return nil, errors.New("svgdoc: missing <svg> root")
	}
	if doc.ViewBox.W <= 0 || doc.ViewBox.H <= 0 {
		doc.ViewBox = Rect{W: 24, H: 24}
	}
	return doc, nil
}

func parseViewBox(attrs map[string]string) Rect {
	if vb := attrs["viewbox"]; vb != "" {
		nums := parseNumbers(vb)
		if len(nums) >= 4 && nums[2] > 0 && nums[3] > 0 {
			return Rect{X: float32(nums[0]), Y: float32(nums[1]), W: float32(nums[2]), H: float32(nums[3])}
		}
	}
	w := parseLength(attrs["width"])
	h := parseLength(attrs["height"])
	if w > 0 && h > 0 {
		return Rect{W: float32(w), H: float32(h)}
	}
	return Rect{W: 24, H: 24}
}

func parseLength(s string) float64 {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(s, "px"), "pt"))
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

func inheritState(parent parseState, attrs map[string]string) parseState {
	st := parent
	if style := attrs["style"]; style != "" {
		for _, decl := range strings.Split(style, ";") {
			k, v, ok := strings.Cut(decl, ":")
			if !ok {
				continue
			}
			k = strings.ToLower(strings.TrimSpace(k))
			v = strings.TrimSpace(v)
			if _, exists := attrs[k]; !exists {
				attrs[k] = v
			}
		}
	}
	if f, ok := attrs["fill"]; ok && f != "" {
		switch strings.ToLower(f) {
		case "none":
			st.fillNone = true
			st.currentColor = false
		case "currentcolor":
			st.fillNone = false
			st.currentColor = true
		default:
			if col, ok := parseColor(f); ok {
				st.fill = col
				st.fillNone = false
				st.currentColor = false
			}
		}
	}
	if fr := strings.ToLower(attrs["fill-rule"]); fr != "" {
		st.evenOdd = fr == "evenodd"
	}
	if op := attrs["opacity"]; op != "" {
		if v, err := strconv.ParseFloat(op, 64); err == nil {
			st.opacity *= clamp01(v)
		}
	}
	if op := attrs["fill-opacity"]; op != "" {
		if v, err := strconv.ParseFloat(op, 64); err == nil {
			st.opacity *= clamp01(v)
		}
	}
	if tf := attrs["transform"]; tf != "" {
		st.transform = st.transform.Mul(parseTransform(tf))
	}
	if cp := attrs["clip-path"]; cp != "" {
		if id := extractURLID(cp); id != "" {
			st.clipID = id
		}
	}
	return st
}

func clamp01(v float64) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return float32(v)
}

func extractURLID(s string) string {
	i := strings.Index(s, "#")
	if i < 0 {
		return ""
	}
	rest := s[i+1:]
	if j := strings.IndexAny(rest, ")'\" "); j >= 0 {
		rest = rest[:j]
	}
	return strings.TrimSpace(rest)
}

func shapePathOf(name string, attrs map[string]string) (Path, bool, error) {
	var p Path
	switch name {
	case "path":
		d := attrs["d"]
		if d == "" {
			return p, false, nil
		}
		if err := parsePathData(&p, d); err != nil {
			return p, false, err
		}
		return p, true, nil
	case "circle":
		cx, _ := strconv.ParseFloat(attrs["cx"], 64)
		cy, _ := strconv.ParseFloat(attrs["cy"], 64)
		r, _ := strconv.ParseFloat(attrs["r"], 64)
		p.AppendCircle(cx, cy, r)
		return p, r > 0, nil
	case "ellipse":
		cx, _ := strconv.ParseFloat(attrs["cx"], 64)
		cy, _ := strconv.ParseFloat(attrs["cy"], 64)
		rx, _ := strconv.ParseFloat(attrs["rx"], 64)
		ry, _ := strconv.ParseFloat(attrs["ry"], 64)
		p.AppendEllipse(cx, cy, rx, ry)
		return p, rx > 0 && ry > 0, nil
	case "rect":
		x, _ := strconv.ParseFloat(attrs["x"], 64)
		y, _ := strconv.ParseFloat(attrs["y"], 64)
		w, _ := strconv.ParseFloat(attrs["width"], 64)
		h, _ := strconv.ParseFloat(attrs["height"], 64)
		rx, _ := strconv.ParseFloat(attrs["rx"], 64)
		ry, _ := strconv.ParseFloat(attrs["ry"], 64)
		if rx == 0 {
			rx = ry
		}
		if ry == 0 {
			ry = rx
		}
		p.AppendRoundedRect(x, y, w, h, rx, ry)
		return p, w > 0 && h > 0, nil
	case "polygon", "polyline":
		nums := parseNumbers(attrs["points"])
		if len(nums) < 4 {
			return p, false, nil
		}
		p.MoveTo(nums[0], nums[1])
		for i := 2; i+1 < len(nums); i += 2 {
			p.LineTo(nums[i], nums[i+1])
		}
		if name == "polygon" {
			p.Close()
		}
		return p, true, nil
	default:
		return p, false, nil
	}
}

func parseColor(s string) (color.RGBA, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if strings.HasPrefix(s, "#") {
		h := s[1:]
		switch len(h) {
		case 3:
			r, e1 := strconv.ParseUint(h[0:1], 16, 8)
			g, e2 := strconv.ParseUint(h[1:2], 16, 8)
			b, e3 := strconv.ParseUint(h[2:3], 16, 8)
			if e1 == nil && e2 == nil && e3 == nil {
				return color.RGBA{R: uint8(r * 17), G: uint8(g * 17), B: uint8(b * 17), A: 255}, true
			}
		case 6:
			v, err := strconv.ParseUint(h, 16, 32)
			if err == nil {
				return color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}, true
			}
		case 8:
			v, err := strconv.ParseUint(h, 16, 32)
			if err == nil {
				return color.RGBA{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: uint8(v)}, true
			}
		}
		return color.RGBA{}, false
	}
	if strings.HasPrefix(s, "rgb(") && strings.HasSuffix(s, ")") {
		nums := parseNumbers(s[4 : len(s)-1])
		if len(nums) >= 3 {
			return color.RGBA{R: clampByte(nums[0]), G: clampByte(nums[1]), B: clampByte(nums[2]), A: 255}, true
		}
	}
	if strings.HasPrefix(s, "rgba(") && strings.HasSuffix(s, ")") {
		nums := parseNumbers(s[5 : len(s)-1])
		if len(nums) >= 4 {
			a := nums[3]
			if a <= 1 {
				a *= 255
			}
			return color.RGBA{R: clampByte(nums[0]), G: clampByte(nums[1]), B: clampByte(nums[2]), A: clampByte(a)}, true
		}
	}
	switch s {
	case "black":
		return color.RGBA{A: 255}, true
	case "white":
		return color.RGBA{R: 255, G: 255, B: 255, A: 255}, true
	case "red":
		return color.RGBA{R: 255, A: 255}, true
	case "green":
		return color.RGBA{G: 128, A: 255}, true
	case "blue":
		return color.RGBA{B: 255, A: 255}, true
	case "yellow":
		return color.RGBA{R: 255, G: 255, A: 255}, true
	case "gray", "grey":
		return color.RGBA{R: 128, G: 128, B: 128, A: 255}, true
	case "transparent":
		return color.RGBA{}, true
	}
	return color.RGBA{}, false
}

func clampByte(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func parseTransform(s string) Matrix {
	m := Identity()
	for i := 0; i < len(s); {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == ',') {
			i++
		}
		open := strings.IndexByte(s[i:], '(')
		if open < 0 {
			break
		}
		fn := strings.ToLower(strings.TrimSpace(s[i : i+open]))
		i += open + 1
		closeIdx := strings.IndexByte(s[i:], ')')
		if closeIdx < 0 {
			break
		}
		args := parseNumbers(s[i : i+closeIdx])
		i += closeIdx + 1
		switch fn {
		case "translate":
			if len(args) >= 1 {
				ty := 0.0
				if len(args) >= 2 {
					ty = args[1]
				}
				m = m.Mul(Translate(args[0], ty))
			}
		case "scale":
			if len(args) >= 1 {
				sy := args[0]
				if len(args) >= 2 {
					sy = args[1]
				}
				m = m.Mul(Scale(args[0], sy))
			}
		case "rotate":
			if len(args) >= 1 {
				if len(args) >= 3 {
					m = m.Mul(Translate(args[1], args[2])).Mul(Rotate(args[0])).Mul(Translate(-args[1], -args[2]))
				} else {
					m = m.Mul(Rotate(args[0]))
				}
			}
		case "matrix":
			if len(args) >= 6 {
				m = m.Mul(Matrix{A: args[0], B: args[1], C: args[2], D: args[3], E: args[4], F: args[5]})
			}
		}
	}
	return m
}

func parseNumbers(s string) []float64 {
	var out []float64
	sc := pathScanner{s: s}
	for {
		v, ok := sc.nextNumber()
		if !ok {
			break
		}
		out = append(out, v)
	}
	return out
}

// pathScanner tokenizes compact SVG path data (including implicit negative signs,
// adjacent decimal points like ".5.5", scientific notation, and compact arc flags "01").
type pathScanner struct {
	s string
	i int
}

func (sc *pathScanner) skipSep() {
	for sc.i < len(sc.s) {
		switch sc.s[sc.i] {
		case ' ', '\t', '\r', '\n', ',':
			sc.i++
		default:
			return
		}
	}
}

func (sc *pathScanner) peekIsCmd() bool {
	sc.skipSep()
	if sc.i >= len(sc.s) {
		return false
	}
	c := sc.s[sc.i]
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func (sc *pathScanner) nextCmd() (byte, bool) {
	sc.skipSep()
	if sc.i >= len(sc.s) {
		return 0, false
	}
	c := sc.s[sc.i]
	if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
		sc.i++
		return c, true
	}
	return 0, false
}

func (sc *pathScanner) nextFlag() (bool, bool) {
	sc.skipSep()
	if sc.i >= len(sc.s) {
		return false, false
	}
	switch sc.s[sc.i] {
	case '0':
		sc.i++
		return false, true
	case '1':
		sc.i++
		return true, true
	default:
		return false, false
	}
}

func (sc *pathScanner) nextNumber() (float64, bool) {
	sc.skipSep()
	if sc.i >= len(sc.s) {
		return 0, false
	}
	start := sc.i
	if sc.s[sc.i] == '+' || sc.s[sc.i] == '-' {
		sc.i++
	}
	hasDigit := false
	for sc.i < len(sc.s) && sc.s[sc.i] >= '0' && sc.s[sc.i] <= '9' {
		sc.i++
		hasDigit = true
	}
	if sc.i < len(sc.s) && sc.s[sc.i] == '.' {
		sc.i++
		for sc.i < len(sc.s) && sc.s[sc.i] >= '0' && sc.s[sc.i] <= '9' {
			sc.i++
			hasDigit = true
		}
	}
	if !hasDigit {
		sc.i = start
		return 0, false
	}
	if sc.i < len(sc.s) && (sc.s[sc.i] == 'e' || sc.s[sc.i] == 'E') {
		expPos := sc.i
		sc.i++
		if sc.i < len(sc.s) && (sc.s[sc.i] == '+' || sc.s[sc.i] == '-') {
			sc.i++
		}
		expDigit := false
		for sc.i < len(sc.s) && sc.s[sc.i] >= '0' && sc.s[sc.i] <= '9' {
			sc.i++
			expDigit = true
		}
		if !expDigit {
			sc.i = expPos
		}
	}
	v, err := strconv.ParseFloat(sc.s[start:sc.i], 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func parsePathData(p *Path, d string) error {
	sc := pathScanner{s: d}
	var cmd byte
	var cx, cy float64
	var sx, sy float64
	var lastCtrlX, lastCtrlY float64
	var lastCmd byte

	for {
		if sc.peekIsCmd() {
			cmd, _ = sc.nextCmd()
		} else if cmd == 0 {
			sc.skipSep()
			if sc.i >= len(sc.s) {
				break
			}
			return fmt.Errorf("svgdoc: unexpected token at %d in path", sc.i)
		} else {
			// Implicit repeat command after M/m becomes L/l.
			switch cmd {
			case 'M':
				cmd = 'L'
			case 'm':
				cmd = 'l'
			case 'Z', 'z':
				sc.skipSep()
				if sc.i >= len(sc.s) {
					return nil
				}
				return fmt.Errorf("svgdoc: trailing data after Z at %d", sc.i)
			}
		}

		switch cmd {
		case 'M', 'm':
			x, ok1 := sc.nextNumber()
			y, ok2 := sc.nextNumber()
			if !ok1 || !ok2 {
				return errors.New("svgdoc: truncated M command")
			}
			if cmd == 'm' {
				x += cx
				y += cy
			}
			p.MoveTo(x, y)
			cx, cy = x, y
			sx, sy = x, y
			lastCmd = cmd
		case 'L', 'l':
			x, ok1 := sc.nextNumber()
			y, ok2 := sc.nextNumber()
			if !ok1 || !ok2 {
				return errors.New("svgdoc: truncated L command")
			}
			if cmd == 'l' {
				x += cx
				y += cy
			}
			p.LineTo(x, y)
			cx, cy = x, y
			lastCmd = cmd
		case 'H', 'h':
			x, ok := sc.nextNumber()
			if !ok {
				return errors.New("svgdoc: truncated H command")
			}
			if cmd == 'h' {
				x += cx
			}
			p.LineTo(x, cy)
			cx = x
			lastCmd = cmd
		case 'V', 'v':
			y, ok := sc.nextNumber()
			if !ok {
				return errors.New("svgdoc: truncated V command")
			}
			if cmd == 'v' {
				y += cy
			}
			p.LineTo(cx, y)
			cy = y
			lastCmd = cmd
		case 'C', 'c':
			x1, ok1 := sc.nextNumber()
			y1, ok2 := sc.nextNumber()
			x2, ok3 := sc.nextNumber()
			y2, ok4 := sc.nextNumber()
			x, ok5 := sc.nextNumber()
			y, ok6 := sc.nextNumber()
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
				return errors.New("svgdoc: truncated C command")
			}
			if cmd == 'c' {
				x1 += cx
				y1 += cy
				x2 += cx
				y2 += cy
				x += cx
				y += cy
			}
			p.CubeTo(x1, y1, x2, y2, x, y)
			lastCtrlX, lastCtrlY = x2, y2
			cx, cy = x, y
			lastCmd = cmd
		case 'S', 's':
			x2, ok1 := sc.nextNumber()
			y2, ok2 := sc.nextNumber()
			x, ok3 := sc.nextNumber()
			y, ok4 := sc.nextNumber()
			if !ok1 || !ok2 || !ok3 || !ok4 {
				return errors.New("svgdoc: truncated S command")
			}
			x1, y1 := cx, cy
			if lastCmd == 'C' || lastCmd == 'c' || lastCmd == 'S' || lastCmd == 's' {
				x1 = 2*cx - lastCtrlX
				y1 = 2*cy - lastCtrlY
			}
			if cmd == 's' {
				x2 += cx
				y2 += cy
				x += cx
				y += cy
			}
			p.CubeTo(x1, y1, x2, y2, x, y)
			lastCtrlX, lastCtrlY = x2, y2
			cx, cy = x, y
			lastCmd = cmd
		case 'Q', 'q':
			x1, ok1 := sc.nextNumber()
			y1, ok2 := sc.nextNumber()
			x, ok3 := sc.nextNumber()
			y, ok4 := sc.nextNumber()
			if !ok1 || !ok2 || !ok3 || !ok4 {
				return errors.New("svgdoc: truncated Q command")
			}
			if cmd == 'q' {
				x1 += cx
				y1 += cy
				x += cx
				y += cy
			}
			p.QuadTo(x1, y1, x, y)
			lastCtrlX, lastCtrlY = x1, y1
			cx, cy = x, y
			lastCmd = cmd
		case 'T', 't':
			x, ok1 := sc.nextNumber()
			y, ok2 := sc.nextNumber()
			if !ok1 || !ok2 {
				return errors.New("svgdoc: truncated T command")
			}
			x1, y1 := cx, cy
			if lastCmd == 'Q' || lastCmd == 'q' || lastCmd == 'T' || lastCmd == 't' {
				x1 = 2*cx - lastCtrlX
				y1 = 2*cy - lastCtrlY
			}
			if cmd == 't' {
				x += cx
				y += cy
			}
			p.QuadTo(x1, y1, x, y)
			lastCtrlX, lastCtrlY = x1, y1
			cx, cy = x, y
			lastCmd = cmd
		case 'A', 'a':
			rx, ok1 := sc.nextNumber()
			ry, ok2 := sc.nextNumber()
			rot, ok3 := sc.nextNumber()
			large, ok4 := sc.nextFlag()
			sweep, ok5 := sc.nextFlag()
			x, ok6 := sc.nextNumber()
			y, ok7 := sc.nextNumber()
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 {
				return errors.New("svgdoc: truncated A command")
			}
			if cmd == 'a' {
				x += cx
				y += cy
			}
			p.ArcTo(rx, ry, rot, large, sweep, x, y)
			cx, cy = x, y
			lastCmd = cmd
		case 'Z', 'z':
			p.Close()
			cx, cy = sx, sy
			lastCmd = cmd
		default:
			return fmt.Errorf("svgdoc: unknown path command %q", cmd)
		}

		sc.skipSep()
		if sc.i >= len(sc.s) {
			break
		}
	}
	return nil
}
