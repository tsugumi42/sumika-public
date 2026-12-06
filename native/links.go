package main

import (
	"sumika-native/internal/linkreader"
	"sumika-native/internal/segview"
)

func hasLinks(b segview.Block) bool {
	for _, r := range b.Runs {
		if r.Link != nil {
			return true
		}
	}
	return false
}

// 调用点在 DTO 转换中；绘制只读已算好的表，正文在前、卡片在后。
func linksOf(m *msg) []segview.LinkRef {
	var out []segview.LinkRef
	seen := map[string]bool{}
	add := func(l segview.LinkRef) {
		if !seen[l.Clean] && len(out) < 20 {
			seen[l.Clean] = true
			out = append(out, l)
		}
	}
	for _, b := range docOf(m) {
		for _, r := range b.Runs {
			if r.Link != nil {
				add(*r.Link)
			}
		}
	}
	for _, s := range m.segs {
		for _, raw := range s.Links {
			if clean, err := linkreader.CleanAny(raw); err == nil {
				add(segview.LinkRef{Raw: raw, Open: raw, Clean: clean})
			}
		}
	}
	return out
}

func clipURL(raw string) string {
	rs := []rune(raw)
	if len(rs) > 200 {
		return string(rs[:200]) + "…"
	}
	return raw
}
