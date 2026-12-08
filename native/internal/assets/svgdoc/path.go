package svgdoc

import (
	"math"
)

type point struct {
	x, y float64
}

type subpath struct {
	pts    []point
	closed bool
}

// Path holds flattened polyline contours ready for transformation, filling, or stroking.
type Path struct {
	subs []subpath
	cur  point
	has  bool
}

// MoveTo starts a new subpath at (x, y).
func (p *Path) MoveTo(x, y float64) {
	p.subs = append(p.subs, subpath{pts: []point{{x, y}}})
	p.cur = point{x, y}
	p.has = true
}

// LineTo extends the current subpath to (x, y).
func (p *Path) LineTo(x, y float64) {
	if !p.has || len(p.subs) == 0 {
		p.MoveTo(x, y)
		return
	}
	last := &p.subs[len(p.subs)-1]
	if last.closed {
		p.MoveTo(x, y)
		return
	}
	if math.Abs(x-p.cur.x) > 1e-9 || math.Abs(y-p.cur.y) > 1e-9 {
		last.pts = append(last.pts, point{x, y})
		p.cur = point{x, y}
	}
}

// QuadTo appends a flattened quadratic Bezier curve from current point via (cx, cy) to (x, y).
func (p *Path) QuadTo(cx, cy, x, y float64) {
	if !p.has {
		p.MoveTo(cx, cy)
	}
	p.flattenQuad(p.cur.x, p.cur.y, cx, cy, x, y, 0)
}

func (p *Path) flattenQuad(x0, y0, cx, cy, x1, y1 float64, depth int) {
	// Distance of control point from midpoint of chord.
	mx, my := (x0+x1)*0.5, (y0+y1)*0.5
	dx, dy := cx-mx, cy-my
	if depth >= 10 || dx*dx+dy*dy <= 0.04 {
		p.LineTo(x1, y1)
		return
	}
	q0x, q0y := (x0+cx)*0.5, (y0+cy)*0.5
	q1x, q1y := (cx+x1)*0.5, (cy+y1)*0.5
	rx, ry := (q0x+q1x)*0.5, (q0y+q1y)*0.5
	p.flattenQuad(x0, y0, q0x, q0y, rx, ry, depth+1)
	p.flattenQuad(rx, ry, q1x, q1y, x1, y1, depth+1)
}

// CubeTo appends a flattened cubic Bezier curve from current point via (c1) and (c2) to (x, y).
func (p *Path) CubeTo(c1x, c1y, c2x, c2y, x, y float64) {
	if !p.has {
		p.MoveTo(c1x, c1y)
	}
	p.flattenCube(p.cur.x, p.cur.y, c1x, c1y, c2x, c2y, x, y, 0)
}

func (p *Path) flattenCube(x0, y0, c1x, c1y, c2x, c2y, x1, y1 float64, depth int) {
	dx, dy := x1-x0, y1-y0
	d1 := math.Abs((c1x-x1)*dy - (c1y-y1)*dx)
	d2 := math.Abs((c2x-x1)*dy - (c2y-y1)*dx)
	d := d1 + d2
	if depth >= 10 || d*d <= 0.06*(dx*dx+dy*dy+1e-9) {
		p.LineTo(x1, y1)
		return
	}
	x01, y01 := (x0+c1x)*0.5, (y0+c1y)*0.5
	x12, y12 := (c1x+c2x)*0.5, (c1y+c2y)*0.5
	x23, y23 := (c2x+x1)*0.5, (c2y+y1)*0.5
	x012, y012 := (x01+x12)*0.5, (y01+y12)*0.5
	x123, y123 := (x12+x23)*0.5, (y12+y23)*0.5
	x0123, y0123 := (x012+x123)*0.5, (y012+y123)*0.5
	p.flattenCube(x0, y0, x01, y01, x012, y012, x0123, y0123, depth+1)
	p.flattenCube(x0123, y0123, x123, y123, x23, y23, x1, y1, depth+1)
}

// ArcTo appends an SVG elliptical arc from current point to (x, y).
func (p *Path) ArcTo(rx, ry, xAxisRotDeg float64, largeArc, sweep bool, x, y float64) {
	if !p.has {
		p.MoveTo(x, y)
		return
	}
	x1, y1 := p.cur.x, p.cur.y
	if math.Abs(x1-x) < 1e-9 && math.Abs(y1-y) < 1e-9 {
		return
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx < 1e-9 || ry < 1e-9 {
		p.LineTo(x, y)
		return
	}
	phi := xAxisRotDeg * math.Pi / 180
	cosPhi, sinPhi := math.Cos(phi), math.Sin(phi)
	dx2, dy2 := (x1-x)*0.5, (y1-y)*0.5
	x1p := cosPhi*dx2 + sinPhi*dy2
	y1p := -sinPhi*dx2 + cosPhi*dy2

	rx2, ry2 := rx*rx, ry*ry
	x1p2, y1p2 := x1p*x1p, y1p*y1p
	lam := x1p2/rx2 + y1p2/ry2
	if lam > 1 {
		s := math.Sqrt(lam)
		rx *= s
		ry *= s
		rx2, ry2 = rx*rx, ry*ry
	}
	num := rx2*ry2 - rx2*y1p2 - ry2*x1p2
	den := rx2*y1p2 + ry2*x1p2
	if num < 0 {
		num = 0
	}
	coef := 0.0
	if den > 0 {
		coef = math.Sqrt(num / den)
	}
	if largeArc == sweep {
		coef = -coef
	}
	cxp := coef * (rx * y1p / ry)
	cyp := coef * (-ry * x1p / rx)
	cx := cosPhi*cxp - sinPhi*cyp + (x1+x)*0.5
	cy := sinPhi*cxp + cosPhi*cyp + (y1+y)*0.5

	vecAngle := func(ux, uy, vx, vy float64) float64 {
		dot := ux*vx + uy*vy
		mag := math.Sqrt((ux*ux + uy*uy) * (vx*vx + vy*vy))
		if mag == 0 {
			return 0
		}
		v := dot / mag
		if v < -1 {
			v = -1
		} else if v > 1 {
			v = 1
		}
		ang := math.Acos(v)
		if ux*vy-uy*vx < 0 {
			ang = -ang
		}
		return ang
	}
	theta1 := vecAngle(1, 0, (x1p-cxp)/rx, (y1p-cyp)/ry)
	dTheta := vecAngle((x1p-cxp)/rx, (y1p-cyp)/ry, (-x1p-cxp)/rx, (-y1p-cyp)/ry)
	if !sweep && dTheta > 0 {
		dTheta -= 2 * math.Pi
	} else if sweep && dTheta < 0 {
		dTheta += 2 * math.Pi
	}
	steps := max(8, int(math.Ceil(math.Abs(dTheta)/(math.Pi/24))))
	for i := 1; i <= steps; i++ {
		t := theta1 + dTheta*float64(i)/float64(steps)
		ct, st := math.Cos(t), math.Sin(t)
		px := cosPhi*rx*ct - sinPhi*ry*st + cx
		py := sinPhi*rx*ct + cosPhi*ry*st + cy
		p.LineTo(px, py)
	}
}

// Close closes the current subpath back to its starting point.
func (p *Path) Close() {
	if len(p.subs) == 0 {
		return
	}
	last := &p.subs[len(p.subs)-1]
	last.closed = true
	if len(last.pts) > 0 {
		p.cur = last.pts[0]
	}
}

// Append adds all contours of o onto p.
func (p *Path) Append(o Path) {
	for _, s := range o.subs {
		cp := make([]point, len(s.pts))
		copy(cp, s.pts)
		p.subs = append(p.subs, subpath{pts: cp, closed: s.closed})
	}
}

// Transform returns a new Path with all vertices transformed by m.
func (p *Path) Transform(m Matrix) Path {
	out := Path{subs: make([]subpath, len(p.subs))}
	for i, s := range p.subs {
		pts := make([]point, len(s.pts))
		for j, pt := range s.pts {
			x, y := m.Apply(pt.x, pt.y)
			pts[j] = point{x, y}
		}
		out.subs[i] = subpath{pts: pts, closed: s.closed}
	}
	return out
}

// AppendCircle appends a closed circle contour.
func (p *Path) AppendCircle(cx, cy, r float64) {
	p.AppendEllipse(cx, cy, r, r)
}

// AppendEllipse appends a closed ellipse contour.
func (p *Path) AppendEllipse(cx, cy, rx, ry float64) {
	if rx <= 0 || ry <= 0 {
		return
	}
	const k = 0.5522847498307936
	kx, ky := rx*k, ry*k
	p.MoveTo(cx+rx, cy)
	p.CubeTo(cx+rx, cy+ky, cx+kx, cy+ry, cx, cy+ry)
	p.CubeTo(cx-kx, cy+ry, cx-rx, cy+ky, cx-rx, cy)
	p.CubeTo(cx-rx, cy-ky, cx-kx, cy-ry, cx, cy-ry)
	p.CubeTo(cx+kx, cy-ry, cx+rx, cy-ky, cx+rx, cy)
	p.Close()
}

// AppendRoundedRect appends a closed rounded rectangle contour.
func (p *Path) AppendRoundedRect(x, y, w, h, rx, ry float64) {
	if w <= 0 || h <= 0 {
		return
	}
	if rx < 0 {
		rx = 0
	}
	if ry < 0 {
		ry = 0
	}
	if rx > w/2 {
		rx = w / 2
	}
	if ry > h/2 {
		ry = h / 2
	}
	if rx == 0 || ry == 0 {
		p.MoveTo(x, y)
		p.LineTo(x+w, y)
		p.LineTo(x+w, y+h)
		p.LineTo(x, y+h)
		p.Close()
		return
	}
	const k = 0.5522847498307936
	kx, ky := rx*k, ry*k
	p.MoveTo(x+rx, y)
	p.LineTo(x+w-rx, y)
	p.CubeTo(x+w-rx+kx, y, x+w, y+ry-ky, x+w, y+ry)
	p.LineTo(x+w, y+h-ry)
	p.CubeTo(x+w, y+h-ry+ky, x+w-rx+kx, y+h, x+w-rx, y+h)
	p.LineTo(x+rx, y+h)
	p.CubeTo(x+rx-kx, y+h, x, y+h-ry+ky, x, y+h-ry)
	p.LineTo(x, y+ry)
	p.CubeTo(x, y+ry-ky, x+rx-kx, y, x+rx, y)
	p.Close()
}
