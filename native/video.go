package main

import (
	"fmt"

	"sumika-native/internal/api"
	"sumika-native/internal/store"
)

// 验收替换系统打开动作，不启动真实播放器。
var openVideoFile = systemOpenVideoFile

type videoOpenState struct {
	busy   bool
	reason string
}

func videoDuration(ms int64) string {
	seconds := (ms + 999) / 1000
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

func videoNote(s seg) string {
	state := s.FetchState
	if state == "" {
		state = s.MediaState
	}
	switch state {
	case store.MediaFailed, store.MediaExpired:
		return "视频取不到，尚未下载"
	case store.MediaBlocked:
		return "视频地址不在允许的主机里，尚未下载"
	case store.MediaNotVideo:
		return "收到的文件不是支持的视频"
	case store.MediaPending:
		return "视频正在下载"
	case store.MediaTooBig:
		if s.Size > 0 {
			return "视频较大（" + humanSize(s.Size) + "），尚未下载"
		}
		return "视频较大，尚未下载"
	}
	return "视频还没下载"
}

func (a *app) playVideo(ref api.MediaRef, state *videoOpenState) {
	reader, ok := a.reader.(api.VideoReader)
	if !ok {
		state.reason = "当前后台不能打开视频"
		return
	}
	ctx := a.viewCtx
	if ctx == nil {
		ctx = a.base()
	}
	state.busy, state.reason = true, ""
	open := openVideoFile
	go func() {
		path, err := reader.PrepareVideo(ctx, ref)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			err = open(path)
		}
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			state.busy = false
			if err != nil {
				state.reason = "视频打不开，点一下再试"
			}
		})
	}()
}
