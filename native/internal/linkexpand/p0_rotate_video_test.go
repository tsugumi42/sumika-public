package linkexpand

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	vpxwebp "github.com/gen2brain/vpx/webp"
	xwebp "golang.org/x/image/webp"

	"sumika-native/internal/channel/types"
	"sumika-native/internal/linkreader"
)

func encodeTestWebP(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := vpxwebp.Encode(&buf, img, vpxwebp.EncodeOptions{Lossless: true}); err != nil {
		t.Fatalf("编码 WebP 测试图失败：%v", err)
	}
	raw := buf.Bytes()
	if _, err := xwebp.Decode(bytes.NewReader(raw)); err != nil {
		t.Fatalf("测试夹具必须能被 x/image/webp 解码：%v", err)
	}
	return raw
}

// Rotate180 支持 WebP（无透明通道转 JPEG 92，有透明通道转 PNG BestSpeed），
// 且 PNG 旋转后超过上限时自动降转 JPEG 92。
func TestRotate180WebPOpaqueTransparentAndPNGSizeFallback(t *testing.T) {
	t.Run("无透明WebP旋转180度编为JPEG92", func(t *testing.T) {
		im := image.NewNRGBA(image.Rect(0, 0, 8, 4))
		for y := range 4 {
			for x := range 8 {
				c := color.NRGBA{R: 240, G: 20, B: 20, A: 255}
				if x >= 4 {
					c = color.NRGBA{R: 20, G: 20, B: 240, A: 255}
				}
				im.SetNRGBA(x, y, c)
			}
		}
		raw := encodeTestWebP(t, im)
		out, err := Rotate180(types.MemoryMedia("w1", "image/webp", 8, 4, raw))
		if err != nil {
			t.Fatalf("无透明 WebP 旋转失败：%v", err)
		}
		if out.MIME != "image/jpeg" || out.Width != 8 || out.Height != 4 {
			t.Fatalf("无透明 WebP 应输出 JPEG 8x4：%+v", out)
		}
		decoded, err := jpeg.Decode(bytes.NewReader(readAll(t, out)))
		if err != nil {
			t.Fatalf("输出不是合法 JPEG：%v", err)
		}
		// 原图左红右蓝，转 180° 后左上像素应偏蓝
		r, _, b, _ := decoded.At(0, 0).RGBA()
		if b <= r {
			t.Fatalf("WebP 未正确旋转 180°：左上像素 R=%d B=%d", r, b)
		}
	})

	t.Run("带透明通道WebP旋转180度编为PNG并保留透明像素", func(t *testing.T) {
		im := image.NewNRGBA(image.Rect(0, 0, 4, 2))
		im.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
		im.SetNRGBA(3, 1, color.NRGBA{R: 0, G: 255, B: 0, A: 80})
		raw := encodeTestWebP(t, im)
		out, err := Rotate180(types.MemoryMedia("w2", "image/webp", 4, 2, raw))
		if err != nil {
			t.Fatalf("透明 WebP 旋转失败：%v", err)
		}
		if out.MIME != "image/png" || out.Width != 4 || out.Height != 2 {
			t.Fatalf("透明 WebP 应输出 PNG 4x2：%+v", out)
		}
		decoded, err := png.Decode(bytes.NewReader(readAll(t, out)))
		if err != nil {
			t.Fatalf("输出不是合法 PNG：%v", err)
		}
		// 原图 (3,1) 半透明绿旋转到 (0,0)
		_, g, _, a := decoded.At(0, 0).RGBA()
		if a == 0xffff || g == 0 {
			t.Fatalf("透明像素未正确旋转保留：G=%d A=%d", g, a)
		}
	})

	t.Run("PNG旋转超maxBytes自动降转JPEG92", func(t *testing.T) {
		rng := rand.New(rand.NewSource(11))
		im := image.NewNRGBA(image.Rect(0, 0, 160, 120))
		for i := 0; i < len(im.Pix); i += 4 {
			v := uint32(rng.Int63())
			im.Pix[i], im.Pix[i+1], im.Pix[i+2], im.Pix[i+3] = byte(v), byte(v>>8), byte(v>>16), 255
		}
		var pb bytes.Buffer
		if err := png.Encode(&pb, im); err != nil {
			t.Fatal(err)
		}
		orig := types.MemoryMedia("p", "image/png", 160, 120, pb.Bytes())

		// 上限足够时保持 PNG（BestSpeed）
		kept, err := Rotate180WithLimit(orig, 1<<20)
		if err != nil || kept.MIME != "image/png" {
			t.Fatalf("未超上限应保持 PNG：%v %+v", err, kept)
		}
		// 上限低于 PNG 字节数时自动降转 JPEG 92
		downgraded, err := Rotate180WithLimit(orig, kept.Size-1)
		if err != nil {
			t.Fatalf("超限降转 JPEG 失败：%v", err)
		}
		if downgraded.MIME != "image/jpeg" || downgraded.Size >= kept.Size {
			t.Fatalf("超限 PNG 应降转为更小的 JPEG：png=%d got=%+v", kept.Size, downgraded)
		}
		if _, err := jpeg.Decode(bytes.NewReader(readAll(t, downgraded))); err != nil {
			t.Fatalf("降转输出不是合法 JPEG：%v", err)
		}
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func makeTinyMP4Bytes(t *testing.T) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("没有 ffmpeg，跳过真实 MP4 夹具生成")
	}
	fixture := filepath.Join(t.TempDir(), "tiny.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "color=c=blue:s=64x64:r=10:d=0.2", "-c:v", "mpeg4", "-threads", "1", "-y", fixture)
	mediaPriority(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("生成测试 MP4 失败：%v %s", err, out)
	}
	raw, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// X 视频下载超 maxMB 时按码率降序自动降选次高码率 MP4 变体；非限额错误（如 403）不静默降档。
func TestVideoBitrateDowngradeOnMediaLimit(t *testing.T) {
	mp4Bytes := makeTinyMP4Bytes(t)
	bigBytes := append(bytes.Clone(mp4Bytes), bytes.Repeat([]byte{0}, len(mp4Bytes)*3)...)
	limit := int64(len(mp4Bytes) + 1024)

	var mu sync.Mutex
	var requested []string
	f, err := linkreader.NewFetcher(linkreader.FetchOptions{
		Rate: linkreader.RateOptions{RequestsPerMinute: 1000},
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			mu.Lock()
			requested = append(requested, req.URL.Path)
			mu.Unlock()
			switch req.URL.Path {
			case "/1080p.mp4":
				return &http.Response{StatusCode: 200, Header: http.Header{}, ContentLength: -1, Body: io.NopCloser(bytes.NewReader(bigBytes))}, nil
			case "/720p.mp4":
				return &http.Response{StatusCode: 200, Header: http.Header{}, ContentLength: int64(len(mp4Bytes)), Body: io.NopCloser(bytes.NewReader(mp4Bytes))}, nil
			case "/403.mp4":
				return &http.Response{StatusCode: 403, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil))}, nil
			default:
				return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil))}, nil
			}
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	m := NewMediaWithOptions(f, t.TempDir(), MediaOptions{DisableCache: true})
	defer m.Close()
	limits := VideoLimits{Enabled: true, Timeout: 30 * time.Second, Bytes: limit}

	t.Run("声明超限直接跳过且流超限降选次高码率", func(t *testing.T) {
		mu.Lock()
		requested = nil
		mu.Unlock()
		src := linkreader.Media{
			Type: "video",
			URL:  mediaField("https://video.twimg.com/4k.mp4"),
			Size: mediaField(limit + 5000),
			Variants: mediaField([]linkreader.MediaVariant{
				{URL: mediaField("https://video.twimg.com/4k.mp4"), Container: "mp4", Bitrate: mediaField(int64(8000000)), Size: mediaField(limit + 5000)},
				{URL: mediaField("https://video.twimg.com/1080p.mp4"), Container: "mp4", Bitrate: mediaField(int64(2176000))},
				{URL: mediaField("https://video.twimg.com/720p.mp4"), Container: "mp4", Bitrate: mediaField(int64(832000))},
			}),
		}
		loaded, err := m.Video(context.Background(), "x", nil, src, limits, false)
		if err != nil {
			t.Fatalf("应降选 720p 成功：%v", err)
		}
		defer loaded.Resource.Release()
		if loaded.Resource.Size != int64(len(mp4Bytes)) {
			t.Fatalf("应下载到 720p 字节数 %d，实际 %d", len(mp4Bytes), loaded.Resource.Size)
		}
		mu.Lock()
		gotReqs := append([]string(nil), requested...)
		mu.Unlock()
		// 4k 因声明超限被 0 请求跳过，先试 1080p 超限再降选 720p
		if len(gotReqs) != 2 || gotReqs[0] != "/1080p.mp4" || gotReqs[1] != "/720p.mp4" {
			t.Fatalf("请求序列不对：%v", gotReqs)
		}
	})

	t.Run("全部变体超限返回ErrMediaLimit且不残留临时文件", func(t *testing.T) {
		src := linkreader.Media{
			Type: "video",
			URL:  mediaField("https://video.twimg.com/1080p.mp4"),
			Variants: mediaField([]linkreader.MediaVariant{
				{URL: mediaField("https://video.twimg.com/1080p.mp4"), Container: "mp4", Bitrate: mediaField(int64(2176000))},
			}),
		}
		if _, err := m.Video(context.Background(), "x", nil, src, limits, false); !errors.Is(err, linkreader.ErrMediaLimit) {
			t.Fatalf("全超限应报 ErrMediaLimit：%v", err)
		}
		if count, _ := mediaFiles(t, m.root); count != 0 {
			t.Fatalf("失败后不应残留临时文件：%d", count)
		}
	})

	t.Run("非限额错误403不降档", func(t *testing.T) {
		mu.Lock()
		requested = nil
		mu.Unlock()
		src := linkreader.Media{
			Type: "video",
			URL:  mediaField("https://video.twimg.com/403.mp4"),
			Variants: mediaField([]linkreader.MediaVariant{
				{URL: mediaField("https://video.twimg.com/403.mp4"), Container: "mp4", Bitrate: mediaField(int64(2176000))},
				{URL: mediaField("https://video.twimg.com/720p.mp4"), Container: "mp4", Bitrate: mediaField(int64(832000))},
			}),
		}
		if _, err := m.Video(context.Background(), "x", nil, src, limits, false); err == nil {
			t.Fatal("403 不应成功")
		}
		mu.Lock()
		gotReqs := append([]string(nil), requested...)
		mu.Unlock()
		if len(gotReqs) != 1 || gotReqs[0] != "/403.mp4" {
			t.Fatalf("403 不应降档试 720p：%v", gotReqs)
		}
	})
}

// B 站 DASH remux（ffmpeg -c copy -movflags +faststart）输出的 combined.mp4 必须把 moov 移到 mdat 之前。
func TestDASHRemuxIncludesFaststart(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("没有 ffmpeg，跳过 DASH faststart 测试")
	}
	tmp := t.TempDir()
	vidPath := filepath.Join(tmp, "v.mp4")
	audPath := filepath.Join(tmp, "a.mp4")
	cmdV := exec.Command("ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "color=c=red:s=64x64:r=10:d=0.3", "-c:v", "mpeg4", "-threads", "1", "-y", vidPath)
	mediaPriority(cmdV)
	if out, err := cmdV.CombinedOutput(); err != nil {
		t.Fatalf("生成视频轨失败：%v %s", err, out)
	}
	cmdA := exec.Command("ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "sine=frequency=440:duration=0.3", "-c:a", "aac", "-threads", "1", "-y", audPath)
	mediaPriority(cmdA)
	if out, err := cmdA.CombinedOutput(); err != nil {
		t.Fatalf("生成音频轨失败：%v %s", err, out)
	}
	vBytes, _ := os.ReadFile(vidPath)
	aBytes, _ := os.ReadFile(audPath)

	f, err := linkreader.NewFetcher(linkreader.FetchOptions{
		Rate: linkreader.RateOptions{RequestsPerMinute: 1000},
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case "/x/player/wbi/playurl", "/x/player/playurl":
				if req.URL.Query().Get("fnval") == "1" {
					return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewBufferString(`{"code":0,"data":{}}`))}, nil
				}
				body := `{"code":0,"data":{"dash":{"video":[{"id":32,"codecid":7,"bandwidth":500000,"baseUrl":"https://upos.bilivideo.com/v.mp4"}],"audio":[{"id":30216,"bandwidth":64000,"baseUrl":"https://upos.bilivideo.com/a.mp4"}]}}}`
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewBufferString(body))}, nil
			case "/v.mp4":
				return &http.Response{StatusCode: 200, Header: http.Header{}, ContentLength: int64(len(vBytes)), Body: io.NopCloser(bytes.NewReader(vBytes))}, nil
			case "/a.mp4":
				return &http.Response{StatusCode: 200, Header: http.Header{}, ContentLength: int64(len(aBytes)), Body: io.NopCloser(bytes.NewReader(aBytes))}, nil
			default:
				return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil))}, nil
			}
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	m := NewMedia(f, t.TempDir())
	defer m.Close()
	res := &linkreader.Result{
		Platform:     "bilibili",
		Kind:         "video",
		ID:           "BV1xx411c7mD",
		SelectedPart: mediaField(linkreader.VideoPart{Number: 1, CID: "12345"}),
	}
	src := linkreader.Media{Type: "video", URL: linkreader.Field[string]{State: "unsupported", Reason: "playback_not_requested"}}
	loaded, err := m.Video(context.Background(), "bilibili", res, src, VideoLimits{Enabled: true, Timeout: 30 * time.Second, Bytes: 5_000_000}, false)
	if err != nil {
		t.Fatalf("DASH 合成失败：%v", err)
	}
	defer loaded.Resource.Release()
	p, err := loaded.Resource.FileName()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	moovPos, mdatPos := topLevelBoxOffset(raw, "moov"), topLevelBoxOffset(raw, "mdat")
	if moovPos < 0 || mdatPos < 0 || moovPos >= mdatPos {
		t.Fatalf("开启 -movflags +faststart 后 moov 应位于 mdat 之前：moov=%d mdat=%d", moovPos, mdatPos)
	}
}

func topLevelBoxOffset(raw []byte, want string) int {
	off := 0
	for off+8 <= len(raw) {
		sz := int(binary.BigEndian.Uint32(raw[off : off+4]))
		typ := string(raw[off+4 : off+8])
		if typ == want {
			return off
		}
		if sz == 1 && off+16 <= len(raw) {
			sz = int(binary.BigEndian.Uint64(raw[off+8 : off+16]))
		}
		if sz < 8 || off+sz > len(raw) {
			return -1
		}
		off += sz
	}
	return -1
}
