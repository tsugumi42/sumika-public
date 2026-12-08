// Package svgdoc provides a zero-dependency pure-Go SVG parser and anti-aliased
// vector rasterizer supporting both non-zero and even-odd fill rules, transforms,
// clipPaths, and currentColor tinting (for Twemoji SVGs, MingCute icons, and offscreen cards).
package svgdoc

import (
	"image"
	"image/color"
	"math"
)

// Rect is a floating-point 2D rectangle in canvas or SVG coordinates.
type Rect struct {
	X, Y, W, H float32
}

// Matrix is a 2D affine transform:
//
//	x' = A*x + C*y + E
//	y' = B*x + D*y + F
type Matrix struct {
	A, B, C, D, E, F float64
}

// Identity returns the identity affine matrix.
func Identity() Matrix { return Matrix{A: 1, D: 1} }

// Mul composes m * o (apply o first, then m).
func (m Matrix) Mul(o Matrix) Matrix {
	return Matrix{
		A: m.A*o.A + m.C*o.B,
		B: m.B*o.A + m.D*o.B,
		C: m.A*o.C + m.C*o.D,
		D: m.B*o.C + m.D*o.D,
		E: m.A*o.E + m.C*o.F + m.E,
		F: m.B*o.E + m.D*o.F + m.F,
	}
}

// Apply transforms point (x, y).
func (m Matrix) Apply(x, y float64) (float64, float64) {
	return m.A*x + m.C*y + m.E, m.B*x + m.D*y + m.F
}

// Translate returns a translation matrix.
func Translate(tx, ty float64) Matrix { return Matrix{A: 1, D: 1, E: tx, F: ty} }

// Scale returns a scaling matrix.
func Scale(sx, sy float64) Matrix { return Matrix{A: sx, D: sy} }

// Rotate returns a rotation matrix for deg degrees around origin.
func Rotate(deg float64) Matrix {
	rad := deg * math.Pi / 180
	c, s := math.Cos(rad), math.Sin(rad)
	return Matrix{A: c, B: s, C: -s, D: c}
}

// Shape is one filled vector shape inside a parsed SVG document.
type Shape struct {
	Path         Path
	Fill         color.RGBA
	CurrentColor bool
	EvenOdd      bool
	Opacity      float32
	Clip         *Path
	ClipEvenOdd  bool
}

// Doc is a parsed immutable SVG document safe for concurrent drawing.
type Doc struct {
	ViewBox Rect
	Shapes  []Shape
}

// Draw renders the SVG document into dst, aspect-preserving (contain) inside r.
// Shapes with fill="currentColor" use tint.
func (d *Doc) Draw(dst *image.RGBA, r Rect, tint color.RGBA) {
	if d == nil || dst == nil || r.W <= 0 || r.H <= 0 || d.ViewBox.W <= 0 || d.ViewBox.H <= 0 {
		return
	}
	sx := float64(r.W) / float64(d.ViewBox.W)
	sy := float64(r.H) / float64(d.ViewBox.H)
	s := sx
	if sy < s {
		s = sy
	}
	ox := float64(r.X) + (float64(r.W)-float64(d.ViewBox.W)*s)/2 - float64(d.ViewBox.X)*s
	oy := float64(r.Y) + (float64(r.H)-float64(d.ViewBox.H)*s)/2 - float64(d.ViewBox.Y)*s
	xf := Matrix{A: s, D: s, E: ox, F: oy}

	for i := range d.Shapes {
		sh := &d.Shapes[i]
		col := sh.Fill
		if sh.CurrentColor {
			col = tint
		}
		a := float32(col.A) * sh.Opacity
		if a <= 0 {
			continue
		}
		if a > 255 {
			a = 255
		}
		col.A = uint8(math.Round(float64(a)))

		var clipMask *image.Alpha
		if sh.Clip != nil {
			cp := sh.Clip.Transform(xf)
			clipBounds := image.Rect(
				int(math.Floor(float64(r.X))),
				int(math.Floor(float64(r.Y))),
				int(math.Ceil(float64(r.X+r.W))),
				int(math.Ceil(float64(r.Y+r.H))),
			).Intersect(dst.Bounds())
			if clipBounds.Empty() {
				continue
			}
			clipMask = MaskPath(clipBounds, &cp, sh.ClipEvenOdd)
		}
		tp := sh.Path.Transform(xf)
		FillPath(dst, clipMask, &tp, col, sh.EvenOdd)
	}
}
