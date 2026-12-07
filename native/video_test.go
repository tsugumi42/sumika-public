package main

import (
	"testing"

	"sumika-native/internal/api"
	"sumika-native/internal/store"
)

func TestVideoNoteFallsBackToMediaState(t *testing.T) {
	t.Parallel()
	s := segFromDisplay(api.DisplaySegment{MediaState: store.MediaTooBig, Size: 60 << 20})
	if got := videoNote(s); got != "视频较大（60.0 MB），尚未下载" {
		t.Fatalf("媒体状态回退：%q", got)
	}
	s.FetchState = store.MediaBlocked
	if got := videoNote(s); got != "视频地址不在允许的主机里，尚未下载" {
		t.Fatalf("下载状态应优先：%q", got)
	}
}
