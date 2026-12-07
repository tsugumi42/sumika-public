package linkcard

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestEncodeTallNoisyCardSkipsPNGAndTallSolidStaysPNG(t *testing.T) {
	t.Run("超长高熵卡片预判直接走JPEG不浪费巨型PNG", func(t *testing.T) {
		const h = 3000
		img := image.NewRGBA(image.Rect(0, 0, Width, h))
		rng := rand.New(rand.NewSource(11))
		for i := 0; i < len(img.Pix); i += 4 {
			v := uint32(rng.Int63())
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(v), byte(v>>8), byte(v>>16), 255
		}
		if !likelyExceedsPNG(img, h) {
			t.Fatal("3000px 高熵图应触发 likelyExceedsPNG 直走 JPEG 预判")
		}
		var out Output
		if err := encode(&out, img, h); err != nil {
			t.Fatalf("编码失败：%v", err)
		}
		if out.MIME != "image/jpeg" || len(out.Bytes) > maxEncoded {
			t.Fatalf("应直接产出限内 JPEG：mime=%s len=%d", out.MIME, len(out.Bytes))
		}
		decoded, format, err := image.Decode(bytes.NewReader(out.Bytes))
		if err != nil || format != "jpeg" || decoded.Bounds().Dx() != Width || decoded.Bounds().Dy() != h {
			t.Fatalf("JPEG 解码不符：format=%s bounds=%v err=%v", format, decoded.Bounds(), err)
		}
	})

	t.Run("超长纯色低熵文字风格卡片保持PNG清晰度", func(t *testing.T) {
		const h = 3000
		img := image.NewRGBA(image.Rect(0, 0, Width, h))
		draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{R: 255, G: 255, B: 255, A: 255}}, image.Point{}, draw.Src)
		// 画少量横线模拟文字行
		for y := 40; y < h; y += 36 {
			draw.Draw(img, image.Rect(24, y, 420, y+4), &image.Uniform{C: color.RGBA{R: 20, G: 20, B: 20, A: 255}}, image.Point{}, draw.Src)
		}
		if likelyExceedsPNG(img, h) {
			t.Fatal("低熵文字风格超长图不应跳过 PNG")
		}
		var out Output
		if err := encode(&out, img, h); err != nil {
			t.Fatalf("编码失败：%v", err)
		}
		if out.MIME != "image/png" || len(out.Bytes) > maxEncoded {
			t.Fatalf("低熵长图应保持 PNG：mime=%s len=%d", out.MIME, len(out.Bytes))
		}
	})

	t.Run("中等高度高熵卡片超2MB早停PNG回退JPEG", func(t *testing.T) {
		const h = 1600
		img := image.NewRGBA(image.Rect(0, 0, Width, h))
		rng := rand.New(rand.NewSource(23))
		for i := 0; i < len(img.Pix); i += 4 {
			v := uint32(rng.Int63())
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(v), byte(v>>8), byte(v>>16), 255
		}
		if likelyExceedsPNG(img, h) {
			t.Fatal("1600px 低于 cardDirectJPEGHeight，应走早停 PNG 路径")
		}
		var out Output
		if err := encode(&out, img, h); err != nil {
			t.Fatalf("早停 PNG 回退 JPEG 失败：%v", err)
		}
		if out.MIME != "image/jpeg" || len(out.Bytes) > maxEncoded {
			t.Fatalf("应回退到限内 JPEG：mime=%s len=%d", out.MIME, len(out.Bytes))
		}
	})
}

func TestWarmupFontsIdempotentNonBlockingAndCloseSafe(t *testing.T) {
	dir := t.TempDir()
	primary := filepath.Join(dir, "primary.ttf")
	if err := os.WriteFile(primary, goRegular(), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("幂等异步预热后RenderTweet不再重复加载字体", func(t *testing.T) {
		var regCalls atomic.Int32
		warmed := make(chan struct{})
		var warmOnce sync.Once
		r := NewWith(Options{
			FontPaths:         []string{primary},
			FallbackFontPaths: []string{},
			EmojiDir:          dir,
			register: func(b []byte, fam string) error {
				regCalls.Add(1)
				warmOnce.Do(func() { close(warmed) })
				return nil
			},
		})
		defer r.Close()

		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r.WarmupFonts()
			}()
		}
		wg.Wait()

		select {
		case <-warmed:
		case <-time.After(3 * time.Second):
			t.Fatal("WarmupFonts 未在后台完成字体预热")
		}

		// 提交一次 Render 排在 worker 后面，确保 warmup 循环迭代已经彻底收尾
		if _, err := r.Render(context.Background(), Data{Title: "测试标题"}); err != nil {
			t.Fatal(err)
		}
		if got := regCalls.Load(); got != 1 {
			t.Fatalf("多次并发 WarmupFonts 应幂等只注册 1 次主字体，实际 %d 次", got)
		}
		// 后续 RenderTweet 直接复用已预热字体，不再重复注册
		if _, err := r.RenderTweet(context.Background(), sampleTweet()); err != nil {
			t.Fatal(err)
		}
		if got := regCalls.Load(); got != 1 {
			t.Fatalf("RenderTweet 不应重复加载已预热的字体，实际注册 %d 次", got)
		}
	})

	t.Run("WarmupFonts后立即Close不死锁不泄漏", func(t *testing.T) {
		r := NewWith(Options{
			FontPaths:         []string{primary},
			FallbackFontPaths: []string{},
			EmojiDir:          dir,
			register:          func([]byte, string) error { return nil },
		})
		r.WarmupFonts()
		done := make(chan struct{})
		go func() {
			r.Close()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("WarmupFonts 后 Close 超时阻塞")
		}
		// Close 后再调 WarmupFonts 安全无副作用
		r.WarmupFonts()
	})

	t.Run("进程级字体缓存避免多Renderer重复读盘解析48MB字体", func(t *testing.T) {
		var regCalls atomic.Int32
		reg := func([]byte, string) error {
			regCalls.Add(1)
			return nil
		}
		f1, err := loadFace(primary, "Sumika Test Shared Family", reg, true)
		if err != nil || f1 == nil || f1.font == nil {
			t.Fatalf("首次加载失败：%v", err)
		}
		f2, err := loadFace(primary, "Sumika Test Shared Family", reg, true)
		if err != nil || f2 == nil || f2.font != f1.font {
			t.Fatalf("二次加载未命中共享字表缓存：%v", err)
		}
		if got := regCalls.Load(); got != 1 {
			t.Fatalf("进程级缓存命中应只注册 1 次，实际 %d 次", got)
		}
		// 各自独立的 sfnt.Buffer 可安全并发查字表
		var wg sync.WaitGroup
		for _, face := range []*fontFace{f1, f2} {
			wg.Add(1)
			go func(fc *fontFace) {
				defer wg.Done()
				for _, r := range "Hello World 12345" {
					_ = fc.has(r)
				}
			}(face)
		}
		wg.Wait()
	})
}
