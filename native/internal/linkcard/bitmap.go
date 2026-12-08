package linkcard

import (
	"image"
	"image/color"
	"math"

	xdraw "golang.org/x/image/draw"

	"sumika-native/internal/assets/svgdoc"
)

// Bitmap wraps a decoded image.Image for offscreen link and tweet cards.
type Bitmap struct {
	img image.Image
}

// NewBitmap wraps an image.Image into a card Bitmap.
func NewBitmap(img image.Image) *Bitmap {
	if img == nil {
		return nil
	}
	return &Bitmap{img: img}
}

// Size returns the pixel width and height of the bitmap.
func (b *Bitmap) Size() (int, int) {
	if b == nil || b.img == nil {
		return 0, 0
	}
	sz := b.img.Bounds().Size()
	return sz.X, sz.Y
}

// drawBitmapFit draws bmp into dst inside box r using cover (aspect fill) or contain (aspect fit),
// optionally clipped by clipMask.
func drawBitmapFit(dst *image.RGBA, clipMask *image.Alpha, bmp *Bitmap, r svgdoc.Rect, cover bool) {
	if dst == nil || bmp == nil || bmp.img == nil || r.W <= 0 || r.H <= 0 {
		return
	}
	sb := bmp.img.Bounds()
	sw, sh := float64(sb.Dx()), float64(sb.Dy())
	if sw <= 0 || sh <= 0 {
		return
	}
	dw, dh := float64(r.W), float64(r.H)

	var srcRect image.Rectangle
	var dstRect image.Rectangle

	if cover {
		scale := math.Max(dw/sw, dh/sh)
		cropW := dw / scale
		cropH := dh / scale
		cx := float64(sb.Min.X) + (sw-cropW)/2
		cy := float64(sb.Min.Y) + (sh-cropH)/2
		srcRect = image.Rect(
			int(math.Floor(cx)),
			int(math.Floor(cy)),
			int(math.Ceil(cx+cropW)),
			int(math.Ceil(cy+cropH)),
		).Intersect(sb)
		if srcRect.Empty() {
			srcRect = sb
		}
		dstRect = image.Rect(
			int(math.Round(float64(r.X))),
			int(math.Round(float64(r.Y))),
			int(math.Round(float64(r.X+r.W))),
			int(math.Round(float64(r.Y+r.H))),
		)
	} else {
		scale := math.Min(dw/sw, dh/sh)
		fitW := sw * scale
		fitH := sh * scale
		ox := float64(r.X) + (dw-fitW)/2
		oy := float64(r.Y) + (dh-fitH)/2
		srcRect = sb
		dstRect = image.Rect(
			int(math.Round(ox)),
			int(math.Round(oy)),
			int(math.Round(ox+fitW)),
			int(math.Round(oy+fitH)),
		)
	}
	if dstRect.Empty() {
		return
	}
	if clipMask == nil {
		xdraw.BiLinear.Scale(dst, dstRect, bmp.img, srcRect, xdraw.Over, nil)
		return
	}
	// Scale into a tight temporary RGBA buffer then composite through clipMask.
	tmp := image.NewRGBA(dstRect)
	xdraw.BiLinear.Scale(tmp, dstRect, bmp.img, srcRect, xdraw.Src, nil)
	vis := dstRect.Intersect(dst.Bounds()).Intersect(clipMask.Bounds())
	for y := vis.Min.Y; y < vis.Max.Y; y++ {
		tOff := tmp.PixOffset(vis.Min.X, y)
		dOff := dst.PixOffset(vis.Min.X, y)
		mOff := clipMask.PixOffset(vis.Min.X, y)
		for x := 0; x < vis.Dx(); x++ {
			ma := uint32(clipMask.Pix[mOff+x])
			if ma == 0 {
				continue
			}
			to := tOff + x*4
			do := dOff + x*4
			sr := uint32(tmp.Pix[to])
			sg := uint32(tmp.Pix[to+1])
			sbv := uint32(tmp.Pix[to+2])
			sa := uint32(tmp.Pix[to+3])
			if ma < 255 {
				sr = (sr*ma + 127) / 255
				sg = (sg*ma + 127) / 255
				sbv = (sbv*ma + 127) / 255
				sa = (sa*ma + 127) / 255
			}
			if sa >= 255 {
				dst.Pix[do] = uint8(sr)
				dst.Pix[do+1] = uint8(sg)
				dst.Pix[do+2] = uint8(sbv)
				dst.Pix[do+3] = 255
				continue
			}
			if sa == 0 {
				continue
			}
			inv := 255 - sa
			dst.Pix[do] = uint8(min(255, sr+(uint32(dst.Pix[do])*inv+127)/255))
			dst.Pix[do+1] = uint8(min(255, sg+(uint32(dst.Pix[do+1])*inv+127)/255))
			dst.Pix[do+2] = uint8(min(255, sbv+(uint32(dst.Pix[do+2])*inv+127)/255))
			dst.Pix[do+3] = uint8(min(255, sa+(uint32(dst.Pix[do+3])*inv+127)/255))
		}
	}
}

func fillSolid(dst *image.RGBA, c color.RGBA) {
	for i := 0; i < len(dst.Pix); i += 4 {
		dst.Pix[i] = c.R
		dst.Pix[i+1] = c.G
		dst.Pix[i+2] = c.B
		dst.Pix[i+3] = c.A
	}
}
