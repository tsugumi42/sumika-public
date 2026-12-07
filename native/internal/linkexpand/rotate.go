package linkexpand

import (
	"bytes"
	"crypto/rand"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"

	_ "golang.org/x/image/webp"
	"sumika-native/internal/channel/types"
)

// Rotate180 把一张静态图转 180° 后作为新资源交回，原资源不动（调用方负责释放）；解不开、不是 PNG / JPEG / WebP 时返回错误。
// 只服务“图被协议端拒收或没确认送达后换形式重发”：不加噪点、不改尺寸。
// WebP 无透明通道编 JPEG 92、有透明通道编 PNG BestSpeed；PNG 统一用 BestSpeed，若旋转后超过默认图片上限（imageLimit）自动降转 JPEG 92。
// 卡片是渲染好的整张图、封面已经画在里面，所以转整张图就等于封面也转了；动图、视频不转（调用方只传静态图）。
func Rotate180(res *types.MediaResource) (*types.MediaResource, error) {
	return Rotate180WithLimit(res, defaultImageMaxBytes)
}

// Rotate180WithLimit 同 Rotate180，允许指定旋转后的字节上限（<=0 用 defaultImageMaxBytes）；
// PNG（及带透明通道的 WebP）编出超过 maxBytes 时自动降转 JPEG quality 92。
func Rotate180WithLimit(res *types.MediaResource, maxBytes int64) (*types.MediaResource, error) {
	if res == nil {
		return nil, errors.New("没有图片")
	}
	if maxBytes <= 0 {
		maxBytes = defaultImageMaxBytes
	}
	var raw []byte
	if e := res.Read(func(r io.Reader) error {
		var err error
		raw, err = io.ReadAll(io.LimitReader(r, 64<<20))
		return err
	}); e != nil {
		return nil, e
	}
	src, format, e := image.Decode(bytes.NewReader(raw))
	if e != nil {
		return nil, e
	}
	if format != "jpeg" && format != "png" && format != "webp" {
		return nil, errors.New("只旋转 PNG、JPEG 和 WebP")
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	flat := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(flat, flat.Bounds(), src, b.Min, draw.Src)
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	hasAlpha := false
	for y := range h {
		srcRow := flat.Pix[y*flat.Stride : y*flat.Stride+w*4]
		dstRow := dst.Pix[(h-1-y)*dst.Stride : (h-1-y)*dst.Stride+w*4]
		for x := range w {
			si := x * 4
			di := (w - 1 - x) * 4
			dstRow[di] = srcRow[si]
			dstRow[di+1] = srcRow[si+1]
			dstRow[di+2] = srcRow[si+2]
			a := srcRow[si+3]
			dstRow[di+3] = a
			if a != 0xff {
				hasAlpha = true
			}
		}
	}
	var out bytes.Buffer
	mime := "image/png"
	if format == "jpeg" || (format == "webp" && !hasAlpha) {
		if e = encodeJPEG92(&out, dst, false); e != nil {
			return nil, e
		}
		mime = "image/jpeg"
	} else {
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		if e = enc.Encode(&out, dst); e != nil {
			return nil, e
		}
		if int64(out.Len()) > maxBytes {
			out.Reset()
			if e = encodeJPEG92(&out, dst, hasAlpha); e != nil {
				return nil, e
			}
			mime = "image/jpeg"
		}
	}
	return types.MemoryMedia(rand.Text(), mime, w, h, out.Bytes()), nil
}

func encodeJPEG92(out *bytes.Buffer, dst *image.NRGBA, hasAlpha bool) error {
	if !hasAlpha {
		return jpeg.Encode(out, dst, &jpeg.Options{Quality: 92})
	}
	bg := image.NewRGBA(dst.Bounds())
	draw.Draw(bg, bg.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(bg, bg.Bounds(), dst, image.Point{}, draw.Over)
	return jpeg.Encode(out, bg, &jpeg.Options{Quality: 92})
}
