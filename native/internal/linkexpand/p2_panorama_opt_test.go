package linkexpand

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand"
	"testing"
	"time"

	"sumika-native/internal/channel/types"
)

// genericImageWrap 隐藏具体像素类型，强制走 At() 回退路径做逐像素对拍基准。
type genericImageWrap struct{ image.Image }

func TestPanoramaFastPixMatchesGenericAtExactly(t *testing.T) {
	base := texturedBanner(160, 120, 42)
	// 注入半透明像素，检验 NRGBA/RGBA 预乘与白底合成的精确一致性
	for y := 10; y < 30; y++ {
		for x := 0; x < 160; x++ {
			base.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y * 5), B: 180, A: uint8((x * 3) % 256)})
		}
	}

	rgba := image.NewRGBA(base.Bounds())
	draw.Draw(rgba, rgba.Bounds(), base, base.Bounds().Min, draw.Src)

	// 带非零 Rect.Min 的 SubImage
	subNRGBA := base.SubImage(image.Rect(12, 8, 152, 116)).(*image.NRGBA)
	subRGBA := rgba.SubImage(image.Rect(12, 8, 152, 116)).(*image.RGBA)

	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, base, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	ycbcrImg, err := jpeg.Decode(&jpgBuf)
	if err != nil {
		t.Fatal(err)
	}
	ycbcr, ok := ycbcrImg.(*image.YCbCr)
	if !ok {
		t.Fatalf("JPEG 解码应产出 *image.YCbCr，实际 %T", ycbcrImg)
	}
	subYCbCr := ycbcr.SubImage(image.Rect(12, 8, 152, 116)).(*image.YCbCr)

	cases := []struct {
		name string
		img  image.Image
	}{
		{"NRGBA", base},
		{"RGBA", rgba},
		{"SubNRGBA", subNRGBA},
		{"SubRGBA", subRGBA},
		{"YCbCr", ycbcr},
		{"SubYCbCr", subYCbCr},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ref := genericImageWrap{tc.img}
			w := tc.img.Bounds().Dx()
			gotBand := bandRows(tc.img, 0, panoBand)
			wantBand := bandRows(ref, 0, panoBand)
			for i := range wantBand {
				for c := range 3 {
					if math.Abs(gotBand[i][c]-wantBand[i][c]) > 1e-9 {
						t.Fatalf("bandRows[%d][%d] 不一致：fast=%.9f generic=%.9f", i, c, gotBand[i][c], wantBand[i][c])
					}
				}
			}
			gotBandR := bandRows(tc.img, w-panoBand, w)
			wantBandR := bandRows(ref, w-panoBand, w)
			for i := range wantBandR {
				for c := range 3 {
					if math.Abs(gotBandR[i][c]-wantBandR[i][c]) > 1e-9 {
						t.Fatalf("右侧 bandRows[%d][%d] 不一致：fast=%.9f generic=%.9f", i, c, gotBandR[i][c], wantBandR[i][c])
					}
				}
			}
			if gotHash, wantHash := dHash(tc.img), dHash(ref); gotHash != wantHash {
				t.Fatalf("dHash 不一致：fast=%016x generic=%016x", gotHash, wantHash)
			}

			// 拼接结果与通用 draw.Over 对拍：不透明像素必须逐字节完全一致，仅半透明混合允许 1 级取整误差
			gotStitch := stitchPanorama([]image.Image{tc.img, tc.img})
			wantStitch := stitchPanorama([]image.Image{ref, ref})
			if gotStitch.Bounds() != wantStitch.Bounds() {
				t.Fatalf("拼接尺寸不一致：%v vs %v", gotStitch.Bounds(), wantStitch.Bounds())
			}
			sb := tc.img.Bounds()
			for y := 0; y < wantStitch.Bounds().Dy(); y++ {
				for x := 0; x < wantStitch.Bounds().Dx(); x++ {
					a := gotStitch.NRGBAAt(x, y)
					b := wantStitch.NRGBAAt(x, y)
					_, _, _, srcA := tc.img.At(sb.Min.X+(x%sb.Dx()), sb.Min.Y+y).RGBA()
					tol := 0
					if srcA > 0 && srcA < 0xffff {
						tol = 1
					}
					if absDiff(a.R, b.R) > tol || absDiff(a.G, b.G) > tol || absDiff(a.B, b.B) > tol || a.A != 255 || b.A != 255 {
						t.Fatalf("拼接像素 (%d,%d) 不一致（tol=%d）：fast=%+v generic=%+v", x, y, tol, a, b)
					}
				}
			}
		})
	}
}

func absDiff(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func TestPanoramaConcurrentDecodePreservesOrderAndPNGFallback(t *testing.T) {
	banner := texturedBanner(1024, 384, 17)
	strips := slice(banner, 256, 256, 256, 256)
	loaded := make([]Loaded, len(strips))
	for i, s := range strips {
		var buf bytes.Buffer
		if err := png.Encode(&buf, s); err != nil {
			t.Fatal(err)
		}
		res := types.MemoryMedia("p", "image/png", s.Bounds().Dx(), s.Bounds().Dy(), buf.Bytes())
		defer res.Release()
		loaded[i] = Loaded{Kind: types.BodyImage, Resource: res}
	}

	// 并发解码严格保序且识别全 PNG
	imgs, allPNG, err := decodePanoramaImages(context.Background(), loaded)
	if err != nil || !allPNG || len(imgs) != 4 {
		t.Fatalf("并发解码异常：allPNG=%v len=%d err=%v", allPNG, len(imgs), err)
	}
	v := analyzePanorama(imgs)
	if !v.OK {
		t.Fatalf("保序解码后应通过横幅判定：%s", v)
	}

	// PNG BestSpeed 正常在限内输出 image/png
	stitched := stitchPanorama(imgs)
	data, mime, w, h, err := encodePanorama(stitched, true, 20<<20)
	if err != nil || mime != "image/png" || w != 1024 || h != 384 {
		t.Fatalf("PNG 限内应保持 image/png：%s %dx%d err=%v", mime, w, h, err)
	}
	if _, fmtName, err := image.Decode(bytes.NewReader(data)); err != nil || fmtName != "png" {
		t.Fatalf("产出非合法 PNG：%s %v", fmtName, err)
	}

	// 噪点大图让 PNG BestSpeed 超限，自动在原分辨率回退 JPEG 92
	rng := rand.New(rand.NewSource(99))
	noisy := image.NewNRGBA(image.Rect(0, 0, 800, 600))
	for i := 0; i < len(noisy.Pix); i += 4 {
		v := uint32(rng.Int63())
		noisy.Pix[i], noisy.Pix[i+1], noisy.Pix[i+2], noisy.Pix[i+3] = byte(v), byte(v>>8), byte(v>>16), 255
	}
	var jpgOnly bytes.Buffer
	if err := jpeg.Encode(&jpgOnly, noisy, &jpeg.Options{Quality: panoJPEGQuality}); err != nil {
		t.Fatal(err)
	}
	limit := int64(jpgOnly.Len()) + 4096 // 明显小于 ~1.4MB 噪点 PNG，但大于 JPEG 92
	fbData, fbMIME, fbW, fbH, err := encodePanorama(noisy, true, limit)
	if err != nil || fbMIME != "image/jpeg" || fbW != 800 || fbH != 600 || int64(len(fbData)) > limit {
		t.Fatalf("PNG 超限应原分辨率回退 JPEG：mime=%s %dx%d len=%d limit=%d err=%v", fbMIME, fbW, fbH, len(fbData), limit, err)
	}
}

func TestPanoramaCanceledContextAbortsDecodeAndEncode(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	banner := texturedBanner(400, 200, 3)
	if _, _, _, _, err := encodePanoramaContext(ctx, banner, true, 20<<20); !errors.Is(err, context.Canceled) {
		t.Fatalf("已取消 ctx 编码应立即返回 context.Canceled：%v", err)
	}
	p := &Preparer{PanoramaTimeout: 5 * time.Second}
	var buf bytes.Buffer
	if err := png.Encode(&buf, banner); err != nil {
		t.Fatal(err)
	}
	res := types.MemoryMedia("c", "image/png", 400, 200, buf.Bytes())
	defer res.Release()
	out := p.stitchLoaded(ctx, []Loaded{{Kind: types.BodyImage, Resource: res}, {Kind: types.BodyImage, Resource: res}})
	if out.res != nil || out.verdict.Reason != "timeout" || !errors.Is(out.err, context.Canceled) {
		t.Fatalf("已取消 ctx 的 stitchLoaded 应立即退出：%+v", out)
	}
}
