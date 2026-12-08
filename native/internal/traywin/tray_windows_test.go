//go:build windows

package traywin

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestIconFromPNGOnWindows(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 56, G: 189, B: 248, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	h := iconFromPNG(buf.Bytes())
	if h == 0 {
		t.Fatalf("CreateIconFromResourceEx returned null HICON for valid 32x32 PNG")
	}
	_, _, _ = procDestroyIcon.Call(h)
}
