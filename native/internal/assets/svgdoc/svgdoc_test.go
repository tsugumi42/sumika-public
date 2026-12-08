package svgdoc

import (
	"image"
	"image/color"
	"testing"
)

func TestParseAndDrawEvenOddAndCurrentColor(t *testing.T) {
	// Outer square [2..22] with inner square hole [8..16], fill-rule="evenodd".
	raw := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" fill-rule="evenodd" d="M2 2h20v20H2ZM8 8h8v8H8Z"/></svg>`)
	doc, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	dst := image.NewRGBA(image.Rect(0, 0, 48, 48))
	doc.Draw(dst, Rect{W: 48, H: 48}, color.RGBA{R: 20, G: 160, B: 240, A: 255})

	// Ring pixel (x=10, y=10 -> SVG x=5, y=5) must be tinted blue.
	ring := dst.RGBAAt(10, 10)
	if ring.A < 250 || ring.B < 230 || ring.R > 30 {
		t.Fatalf("expected tinted ring pixel at (10,10), got %+v", ring)
	}
	// Center hole pixel (x=24, y=24 -> SVG x=12, y=12) must remain empty (alpha=0).
	hole := dst.RGBAAt(24, 24)
	if hole.A != 0 {
		t.Fatalf("expected empty center hole under evenodd fill-rule, got %+v", hole)
	}
}

func TestParseRejectsNonSVG(t *testing.T) {
	if _, err := Parse([]byte("not svg at all")); err == nil {
		t.Fatal("expected error for invalid SVG")
	}
	if _, err := Parse([]byte("<div></div>")); err == nil {
		t.Fatal("expected error for non-svg root")
	}
}

func TestClipPathAndCircle(t *testing.T) {
	raw := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 36 36">
		<defs><clipPath id="c"><rect x="0" y="0" width="18" height="36"/></clipPath></defs>
		<g clip-path="url(#c)"><circle cx="18" cy="18" r="16" fill="#ff0000"/></g>
	</svg>`)
	doc, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	dst := image.NewRGBA(image.Rect(0, 0, 36, 36))
	doc.Draw(dst, Rect{W: 36, H: 36}, color.RGBA{A: 255})
	if left := dst.RGBAAt(10, 18); left.R < 240 || left.A < 240 {
		t.Fatalf("left half inside clip should be red, got %+v", left)
	}
	if right := dst.RGBAAt(26, 18); right.A != 0 {
		t.Fatalf("right half outside clip should be transparent, got %+v", right)
	}
}
