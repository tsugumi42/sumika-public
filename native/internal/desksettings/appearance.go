package desksettings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"
)

// Appearance 是窗口自己的外观偏好：明暗模式、字体家族与正文字号。
// 读取时兼容旧版 MewTypeUI 的 {mode, light: {font, typography: {body: {size}}}, night: {...}} 格式。
type Appearance struct {
	Mode     string  `json:"mode"`
	Font     string  `json:"font"`
	TextSize float32 `json:"textSize"`
}

// DefaultFont 是默认界面字体的家族名：程序启动时从 exe 旁边的 fonts/ 注册文渊圆体；没找到时 mygo 对不认识的家族名回退到系统字体。
const DefaultFont = "WY Rounded"

// SystemFont 是“明确选了系统字体”存的值。它不是真的字体名，mygo 对不认识的家族名回退到系统字体，正好是想要的效果；
// 空字符串和缺这一项都读成默认字体，这样加默认字体之前存下来的外观（字体是空的）也会换成新默认。
const SystemFont = "系统字体"

// DefaultTextSize 是没存过设置时的正文字号（ADR-350）。
const DefaultTextSize float32 = 15

// ErrTextReset：存的字号或字体不合理，已改回默认值。返回的 Appearance 可用，宿主应写回一次。
var ErrTextReset = errors.New("文字设置不合理")

// 字号的合理范围；设置页只给 13 到 18，手改文件放宽一点，再外面的当坏值。
const minTextSize, maxTextSize = 8, 40

func DefaultAppearance() Appearance {
	return Appearance{
		Mode:     "system",
		Font:     DefaultFont,
		TextSize: DefaultTextSize,
	}
}

// Validate 在外部输入边界检查模式、字号与字体名。
func (a Appearance) Validate() error {
	switch a.Mode {
	case "system", "light", "night":
	default:
		return fmt.Errorf("appearance.mode: 不认识 %q", a.Mode)
	}
	if !validTextSize(a.TextSize) {
		return fmt.Errorf("appearance.textSize: 超出范围 %v", a.TextSize)
	}
	if !validFont(a.Font) {
		return fmt.Errorf("appearance.font: 字体名不合法")
	}
	return nil
}

func validTextSize(v float32) bool {
	f := float64(v)
	return !math.IsNaN(f) && !math.IsInf(f, 0) && v >= minTextSize && v <= maxTextSize
}

func validFont(font string) bool {
	return len(font) <= 128 && !strings.ContainsFunc(font, unicode.IsControl)
}

type legacyThemeDef struct {
	Font       *string `json:"font"`
	Typography *struct {
		Body *struct {
			Size *float32 `json:"size"`
		} `json:"body"`
	} `json:"typography"`
}

func (d *legacyThemeDef) font() *string {
	if d == nil {
		return nil
	}
	return d.Font
}

func (d *legacyThemeDef) bodySize() *float32 {
	if d == nil || d.Typography == nil || d.Typography.Body == nil {
		return nil
	}
	return d.Typography.Body.Size
}

// Appearance 缺项用默认；坏文件也交出默认，同时把错误交给宿主提示。
// 兼容旧版 MewTypeUI 存下来的 light/night 主题定义：提取 mode、font 和 typography.body.size，静默转为新结构。
func (s *Store) Appearance() (Appearance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fallback := DefaultAppearance()
	m, err := s.load()
	if err != nil {
		return fallback, err
	}
	raw, ok := m["appearance"]
	if !ok {
		return fallback, nil
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return fallback, fmt.Errorf("appearance: 不能为 null")
	}
	var wire struct {
		Mode     string          `json:"mode"`
		Font     *string         `json:"font"`
		TextSize *float32        `json:"textSize"`
		Light    *legacyThemeDef `json:"light"`
		Night    *legacyThemeDef `json:"night"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return fallback, fmt.Errorf("appearance: %w", err)
	}
	switch wire.Mode {
	case "system", "light", "night":
	default:
		return fallback, fmt.Errorf("appearance.mode: 不认识 %q", wire.Mode)
	}
	font := DefaultFont
	for _, candidate := range []*string{wire.Font, wire.Light.font(), wire.Night.font()} {
		if candidate != nil {
			if *candidate != "" {
				font = *candidate
			}
			break
		}
	}
	textSize := DefaultTextSize
	for _, candidate := range []*float32{wire.TextSize, wire.Light.bodySize(), wire.Night.bodySize()} {
		if candidate != nil {
			textSize = *candidate
			break
		}
	}
	var bad []string
	if !validTextSize(textSize) {
		bad = append(bad, fmt.Sprintf("字号 %v 已改回默认字号", textSize))
		textSize = DefaultTextSize
	}
	if !validFont(font) {
		bad = append(bad, "字体名不合法，已改回默认字体")
		font = DefaultFont
	}
	a := Appearance{Mode: wire.Mode, Font: font, TextSize: textSize}
	if len(bad) > 0 {
		return a, fmt.Errorf("%w：%s", ErrTextReset, strings.Join(bad, "、"))
	}
	return a, nil
}

// SetAppearance 保存外观偏好，校验留在读取与编辑边界。
func (s *Store) SetAppearance(a Appearance) error {
	if a.Font == "" {
		a.Font = DefaultFont
	}
	if a.TextSize == 0 {
		a.TextSize = DefaultTextSize
	}
	return s.setKey("appearance", a)
}
