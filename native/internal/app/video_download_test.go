package app

import (
	"context"
	"testing"
	"time"

	"sumika-native/internal/api"
	"sumika-native/internal/channel"
	"sumika-native/internal/channel/types"
)

// 实时、补录都经过真实入库回调；声明 60 MiB 能抓住旧的 50 MiB 限额。
func TestVideoStoredPaths(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	is := newImgServer(t)
	content := []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom")
	is.serve("/video", 200, content)
	a := e.openWith(is)
	defer a.Close()
	for i, tc := range []struct {
		conv types.Conversation
		kind string
	}{
		{types.Conversation{Channel: "qq", Scene: types.ScenePrivate, Self: testAccount, ID: testOwner}, types.SegVideo},
		{backfillGroup(), types.SegVideo},
		{types.Conversation{Channel: "qq", Scene: types.ScenePrivate, Self: testAccount, ID: testOwner}, types.SegFile},
		{backfillGroup(), types.SegFile},
	} {
		conv := tc.conv
		pid := []string{"8400", "8401", "8402", "8403"}[i]
		in := types.Inbound{Kind: types.InboundMessage, Account: testAccount, Conv: conv, PlatformID: pid, From: types.User{ID: testOwner}, Time: e.now,
			Segs: []types.Seg{{Kind: tc.kind, URL: imgURL("/video"), File: "编的视频.mp4", Size: 60 << 20}}}
		// 每轮独立防死锁上限（与下方 waitFor 的 60 秒一致），避免上一轮 ffprobe + waitFor 耗尽下一轮 Submit/Wait 的 ctx
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		ticket, err := a.intake.Submit(ctx, in, channel.Options{Backfill: i%2 == 1})
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		_, err = ticket.Wait(ctx)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "实时或补录视频入库", func() bool { return e.segHash(a, pid, 0) == sum256(content) })
	}
	if is.hits("/video") != 4 || !e.mediaOK(a, sum256(content), content) {
		t.Fatal("视频没有下载进同一媒体库")
	}
	desk := a.Desktop()
	defer desk.Close()
	if _, ok := any(desk.Reader).(api.VideoDownloadActions); !ok {
		t.Fatal("桌面未提供可选视频动作")
	}
}
