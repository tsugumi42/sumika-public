package desksettings

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
)

func TestAppearancePersistence(t *testing.T) {
	s := New(newDir(t))
	want := Appearance{Mode: "night", Font: "Microsoft YaHei", TextSize: 17}
	if err := s.SetAutoReceive(true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAppearance(want); err != nil {
		t.Fatal(err)
	}
	got, err := New(s.Dir()).Appearance()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("往返：%+v %v", got, err)
	}
	on, err := s.AutoReceive()
	if err != nil || !on {
		t.Fatalf("写主题破坏了其他桌面设置：%v %v", on, err)
	}
	for _, raw := range []string{
		`broken`,
		`{"appearance":null}`,
		`{"appearance":[]}`,
		`{"appearance":{"mode":"other","font":"WY Rounded","textSize":15}}`,
		`{"appearance":{}}`,
	} {
		if err := os.WriteFile(s.File(), []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err = s.Appearance()
		if err == nil || !reflect.DeepEqual(got, DefaultAppearance()) {
			t.Fatalf("坏文件 %s：%+v %v", raw, got, err)
		}
	}
	if err := os.Remove(s.File()); err != nil {
		t.Fatal(err)
	}
	got, err = s.Appearance()
	if err != nil || !reflect.DeepEqual(got, DefaultAppearance()) {
		t.Fatalf("缺文件：%+v %v", got, err)
	}
}

// 旧版 MewTypeUI 写下的 desktop-settings.json（含 light/night/colors/metrics/旧版本号）
// 必须静默无错读出，保留 mode、font 和 typography.body.size。
func TestAppearanceLegacyJSONCompat(t *testing.T) {
	s := New(newDir(t))
	cases := []struct {
		name string
		raw  string
		want Appearance
	}{
		{
			name: "legacy v9 with custom font and body size",
			raw:  `{"appearance":{"mode":"night","light":{"version":9,"base":"desktop-light","font":"Microsoft YaHei","typography":{"body":{"size":17,"weight":400}},"colors":{"window.text":"#111111ff"}},"night":{"version":9,"base":"desktop-dark","font":"Microsoft YaHei","typography":{"body":{"size":17,"weight":400}}}}}`,
			want: Appearance{Mode: "night", Font: "Microsoft YaHei", TextSize: 17},
		},
		{
			name: "legacy v6 old version preserves mode",
			raw:  `{"appearance":{"mode":"light","light":{"version":6,"dark":false,"colors":{"window.text":"#000000ff"}},"night":{"version":9,"base":"desktop-dark"}}}`,
			want: Appearance{Mode: "light", Font: DefaultFont, TextSize: DefaultTextSize},
		},
		{
			name: "legacy empty font falls back to DefaultFont",
			raw:  `{"appearance":{"mode":"system","light":{"version":9,"base":"desktop-light","font":""},"night":{"version":9,"base":"desktop-dark"}}}`,
			want: Appearance{Mode: "system", Font: DefaultFont, TextSize: DefaultTextSize},
		},
		{
			name: "legacy system font preserved",
			raw:  `{"appearance":{"mode":"light","light":{"version":9,"base":"desktop-light","font":"` + SystemFont + `"},"night":{"version":9,"base":"desktop-dark"}}}`,
			want: Appearance{Mode: "light", Font: SystemFont, TextSize: DefaultTextSize},
		},
		{
			name: "legacy night-only font and size",
			raw:  `{"appearance":{"mode":"night","light":{"version":9,"base":"desktop-light"},"night":{"version":9,"base":"desktop-dark","font":"Maple Mono NF CN","typography":{"body":{"size":14}}}}}`,
			want: Appearance{Mode: "night", Font: "Maple Mono NF CN", TextSize: 14},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, s, tc.raw)
			got, err := s.Appearance()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// 字体：空的读成默认字体，明确选的系统字体和别的字体名原样保留；坏值重置并报 ErrTextReset。
func TestAppearanceFontDefaults(t *testing.T) {
	s := New(newDir(t))
	for font, want := range map[string]string{`""`: DefaultFont, `"` + SystemFont + `"`: SystemFont, `"Microsoft YaHei"`: "Microsoft YaHei"} {
		raw := fmt.Sprintf(`{"appearance":{"mode":"light","font":%s,"textSize":15}}`, font)
		writeFile(t, s, raw)
		got, err := s.Appearance()
		if err != nil || got.Font != want {
			t.Fatalf("font=%s：%q %v", font, got.Font, err)
		}
	}
	// 字号离谱或字体名带控制字符（含旧版 JSON 形态）：改回默认并报 ErrTextReset，其余设置留着
	for _, bad := range []string{
		`{"appearance":{"mode":"night","font":"a\u0000b","textSize":900}}`,
		`{"appearance":{"mode":"night","light":{"version":9,"base":"desktop-light","typography":{"body":{"size":900,"weight":400}},"font":"a\u0000b"},"night":{"version":9,"base":"desktop-dark"}}}`,
	} {
		writeFile(t, s, bad)
		got, err := s.Appearance()
		if !errors.Is(err, ErrTextReset) || got.Mode != "night" {
			t.Fatalf("坏值 %s：%+v %v", bad, got, err)
		}
		if got.TextSize != DefaultTextSize || got.Font != DefaultFont {
			t.Fatalf("坏值没改回默认：%+v", got)
		}
		if err := got.Validate(); err != nil {
			t.Fatalf("重置后的外观应合法：%v", err)
		}
	}
}

func TestDefaultAppearanceTextSize(t *testing.T) {
	def := DefaultAppearance()
	if err := def.Validate(); err != nil {
		t.Fatal(err)
	}
	if def.TextSize != DefaultTextSize || def.Font != DefaultFont || def.Mode != "system" {
		t.Fatalf("unexpected default appearance: %+v", def)
	}
}
