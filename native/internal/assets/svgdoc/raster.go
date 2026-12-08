package svgdoc

import (
	"image"
	"image/color"
	"math"
	"sort"
)

type edge struct {
	y0, y1 float64
	x0     float64
	dxdy   float64
	dir    int
}

func collectEdges(p *Path) ([]edge, float64, float64, float64, float64) {
	var edges []edge
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)

	addSeg := func(ax, ay, bx, by float64) {
		if ax < minX {
			minX = ax
		}
		if bx < minX {
			minX = bx
		}
		if ax > maxX {
			maxX = ax
		}
		if bx > maxX {
			maxX = bx
		}
		if ay < minY {
			minY = ay
		}
		if by < minY {
			minY = by
		}
		if ay > maxY {
			maxY = ay
		}
		if by > maxY {
			maxY = by
		}
		if math.Abs(ay-by) < 1e-9 {
			return
		}
		dir := 1
		if ay > by {
			ax, ay, bx, by = bx, by, ax, ay
			dir = -1
		}
		edges = append(edges, edge{
			y0:   ay,
			y1:   by,
			x0:   ax,
			dxdy: (bx - ax) / (by - ay),
			dir:  dir,
		})
	}

	for _, s := range p.subs {
		n := len(s.pts)
		if n < 2 {
			continue
		}
		for i := 0; i < n-1; i++ {
			addSeg(s.pts[i].x, s.pts[i].y, s.pts[i+1].x, s.pts[i+1].y)
		}
		// Always close filled contours back to first vertex.
		addSeg(s.pts[n-1].x, s.pts[n-1].y, s.pts[0].x, s.pts[0].y)
	}
	return edges, minX, minY, maxX, maxY
}

type crossing struct {
	x   float64
	dir int
}

const subSamples = 4

// rasterizeScanlines computes anti-aliased horizontal coverage for every row in [yStart, yEnd)
// and invokes emit(y, xStart, covRow) for each covered row.
func rasterizeScanlines(p *Path, bounds image.Rectangle, evenOdd bool, emit func(y, xStart int, cov []float32)) {
	edges, minX, minY, maxX, maxY := collectEdges(p)
	if len(edges) == 0 || bounds.Empty() {
		return
	}
	x0 := max(bounds.Min.X, int(math.Floor(minX)))
	x1 := min(bounds.Max.X, int(math.Ceil(maxX)))
	y0 := max(bounds.Min.Y, int(math.Floor(minY)))
	y1 := min(bounds.Max.Y, int(math.Ceil(maxY)))
	if x0 >= x1 || y0 >= y1 {
		return
	}
	rowW := x1 - x0
	cov := make([]float32, rowW)
	var xs []crossing
	const invSub = float32(1.0 / subSamples)

	for y := y0; y < y1; y++ {
		clear(cov)
		anyCov := false
		for s := 0; s < subSamples; s++ {
			sy := float64(y) + (float64(s)+0.5)/subSamples
			xs = xs[:0]
			for i := range edges {
				e := &edges[i]
				if sy >= e.y0 && sy < e.y1 {
					xs = append(xs, crossing{
						x:   e.x0 + (sy-e.y0)*e.dxdy,
						dir: e.dir,
					})
				}
			}
			if len(xs) < 2 {
				continue
			}
			sort.Slice(xs, func(i, j int) bool { return xs[i].x < xs[j].x })
			winding := 0
			for i := 0; i < len(xs)-1; i++ {
				winding += xs[i].dir
				inside := winding != 0
				if evenOdd {
					inside = (winding & 1) != 0
				}
				if !inside {
					continue
				}
				lx := xs[i].x
				rx := xs[i+1].x
				if rx <= float64(x0) || lx >= float64(x1) || rx <= lx {
					continue
				}
				if lx < float64(x0) {
					lx = float64(x0)
				}
				if rx > float64(x1) {
					rx = float64(x1)
				}
				ix0 := int(math.Floor(lx))
				ix1 := int(math.Floor(rx))
				if ix0 == ix1 {
					if idx := ix0 - x0; idx >= 0 && idx < rowW {
						cov[idx] += float32(rx-lx) * invSub
						anyCov = true
					}
					continue
				}
				if idx := ix0 - x0; idx >= 0 && idx < rowW {
					cov[idx] += float32(float64(ix0+1)-lx) * invSub
					anyCov = true
				}
				endFull := min(ix1, x1)
				for ix := max(ix0+1, x0); ix < endFull; ix++ {
					cov[ix-x0] += invSub
					anyCov = true
				}
				if ix1 < x1 {
					if idx := ix1 - x0; idx >= 0 && idx < rowW {
						cov[idx] += float32(rx-float64(ix1)) * invSub
						anyCov = true
					}
				}
			}
		}
		if anyCov {
			emit(y, x0, cov)
		}
	}
}

// MaskPath rasterizes p into an *image.Alpha mask over bounds.
func MaskPath(bounds image.Rectangle, p *Path, evenOdd bool) *image.Alpha {
	mask := image.NewAlpha(bounds)
	rasterizeScanlines(p, bounds, evenOdd, func(y, xStart int, cov []float32) {
		off := mask.PixOffset(xStart, y)
		for i, c := range cov {
			if c <= 0 {
				continue
			}
			if c >= 1 {
				mask.Pix[off+i] = 255
			} else {
				mask.Pix[off+i] = uint8(c*255 + 0.5)
			}
		}
	})
	return mask
}

// FillPath fills p onto dst with straight-alpha color c, optionally masked by clip.
func FillPath(dst *image.RGBA, clip *image.Alpha, p *Path, c color.RGBA, evenOdd bool) {
	if dst == nil || c.A == 0 {
		return
	}
	bounds := dst.Bounds()
	if clip != nil {
		bounds = bounds.Intersect(clip.Bounds())
	}
	if bounds.Empty() {
		return
	}
	sr := uint32(c.R)
	sg := uint32(c.G)
	sb := uint32(c.B)
	sa := float32(c.A) / 255.0

	rasterizeScanlines(p, bounds, evenOdd, func(y, xStart int, cov []float32) {
		pixOff := dst.PixOffset(xStart, y)
		var clipOff int
		if clip != nil {
			clipOff = clip.PixOffset(xStart, y)
		}
		for i, cv := range cov {
			if cv <= 0 {
				continue
			}
			if cv > 1 {
				cv = 1
			}
			alpha := cv * sa
			if clip != nil {
				ca := clip.Pix[clipOff+i]
				if ca == 0 {
					continue
				}
				if ca < 255 {
					alpha *= float32(ca) / 255.0
				}
			}
			a := uint32(alpha*255.0 + 0.5)
			if a == 0 {
				continue
			}
			o := pixOff + i*4
			if a >= 255 {
				dst.Pix[o] = uint8(sr)
				dst.Pix[o+1] = uint8(sg)
				dst.Pix[o+2] = uint8(sb)
				dst.Pix[o+3] = 255
				continue
			}
			inv := 255 - a
			da := uint32(dst.Pix[o+3])
			// dst stores premultiplied RGBA; convert straight src to premultiplied and Porter-Duff Over.
			dst.Pix[o] = uint8((sr*a + uint32(dst.Pix[o])*inv + 127) / 255)
			dst.Pix[o+1] = uint8((sg*a + uint32(dst.Pix[o+1])*inv + 127) / 255)
			dst.Pix[o+2] = uint8((sb*a + uint32(dst.Pix[o+2])*inv + 127) / 255)
			dst.Pix[o+3] = uint8((a*255 + da*inv + 127) / 255)
		}
	})
}

// StrokePath strokes p with round caps and round joins onto dst.
func StrokePath(dst *image.RGBA, clip *image.Alpha, p *Path, width float32, c color.RGBA) {
	if dst == nil || c.A == 0 || width <= 0 {
		return
	}
	r := float64(width) * 0.5
	var outline Path
	addCap := func(x, y float64) {
		outline.AppendCircle(x, y, r)
	}
	addSeg := func(ax, ay, bx, by float64) {
		dx, dy := bx-ax, by-ay
		l := math.Hypot(dx, dy)
		if l < 1e-9 {
			return
		}
		nx, ny := -dy/l*r, dx/l*r
		outline.MoveTo(ax+nx, ay+ny)
		outline.LineTo(bx+nx, by+ny)
		outline.LineTo(bx-nx, by-ny)
		outline.LineTo(ax-nx, ay-ny)
		outline.Close()
	}
	for _, s := range p.subs {
		n := len(s.pts)
		if n == 0 {
			continue
		}
		if n == 1 {
			addCap(s.pts[0].x, s.pts[0].y)
			continue
		}
		for i := 0; i < n-1; i++ {
			addSeg(s.pts[i].x, s.pts[i].y, s.pts[i+1].x, s.pts[i+1].y)
			addCap(s.pts[i].x, s.pts[i].y)
		}
		addCap(s.pts[n-1].x, s.pts[n-1].y)
		if s.closed {
			addSeg(s.pts[n-1].x, s.pts[n-1].y, s.pts[0].x, s.pts[0].y)
		}
	}
	FillPath(dst, clip, &outline, c, false)
}

// FillRoundedRect fills a rounded rectangle on dst.
func FillRoundedRect(dst *image.RGBA, clip *image.Alpha, r Rect, radius float32, c color.RGBA) {
	var p Path
	p.AppendRoundedRect(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), float64(radius), float64(radius))
	FillPath(dst, clip, &p, c, false)
}

// StrokeRoundedRect draws an inner border of width bw inside rounded rect r.
func StrokeRoundedRect(dst *image.RGBA, clip *image.Alpha, r Rect, radius, bw float32, c color.RGBA) {
	if bw <= 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	var p Path
	p.AppendRoundedRect(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), float64(radius), float64(radius))
	ix := float64(r.X + bw)
	iy := float64(r.Y + bw)
	iw := float64(r.W - 2*bw)
	ih := float64(r.H - 2*bw)
	ir := math.Max(0, float64(radius-bw))
	if iw > 0 && ih > 0 {
		p.AppendRoundedRect(ix, iy, iw, ih, ir, ir)
	}
	FillPath(dst, clip, &p, c, true)
}
