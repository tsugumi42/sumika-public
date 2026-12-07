//go:build manual

package chatui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func comboRender(tk Tokens, h Host, m *Msg) *ui.Tester {
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c.Key("root")).Width(520).Padding(20).Background(tk.C.ChatBg).Children(func() { h.Message(c, m, nil, nil) })
	}, 520, 640)
	tt.SetScale(1.25)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Frame()
	return tt
}

// 设 CHATUI_SHOT=目录 和 CHATUI_FONT=字体文件 时出图：每种组合浅色、深色各一张，只截气泡区域。平时跳过。
func TestShotImageCombos(t *testing.T) {
	dir, fontPath := os.Getenv("CHATUI_SHOT"), os.Getenv("CHATUI_FONT")
	if dir == "" || fontPath == "" {
		t.Skip("设 CHATUI_SHOT 和 CHATUI_FONT 才出图")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(fontPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := registerTestFont(data, "WY Rounded"); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		s := DefaultSettings()
		s.Dark = dark
		tk := Derive(s)
		for _, c := range imageCombos() {
			res := MediaResult{State: MediaReady, Image: photoBitmap(800, 500)}
			if strings.HasPrefix(c.Name, "sticker") {
				res.Image = photoBitmap(200, 200) // 真贴纸是方的
			}
			tt := comboRender(tk, comboHost(tk, "WY Rounded", c, res), c.Msg)
			bub, ok := tt.Find("气泡")
			if !ok {
				t.Fatalf("%s：没找到气泡", c.Name)
			}
			box := image.Rect(int((bub.X-24)*1.25), int((bub.Y-24)*1.25), int((bub.X+bub.W+24)*1.25), int((bub.Y+bub.H+24)*1.25)).Intersect(tt.Image().Bounds())
			name := c.Name + "-light.png"
			if dark {
				name = c.Name + "-dark.png"
			}
			f, err := os.Create(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, tt.Image().SubImage(box)); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
	}
}
