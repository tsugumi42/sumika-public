package main

import (
	"image"

	"github.com/egoist/mygo/ui"
)

// 20 张 40/100ms 混合贴纸须满足 96MiB/s 上传预算，显示尺寸由 chatui 决定。
const stickerFrameMax = 256

func isSticker(s seg) bool { return s.Sticker || s.Kind == "emoji" && s.Media != nil }

// 灯箱的加载占位；不将它传给查看器伪装 Ready。
var emptyBitmap = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))

func imagePresentation(e *imgEntry) (mediaStatus, string) {
	switch e.state {
	case imgOK:
		return mediaReady, ""
	case imgFailed:
		return mediaFailed, "图片没取到，点一下再试"
	case imgBad:
		return mediaFailed, "图片打不开"
	}
	return mediaLoading, ""
}

// 查看器只取当前及前后原图；动图共用聊天缓存和播放产物。
func (a *app) largeOf(imgs []seg, shown []*imgEntry, open bool, at int) []*ui.Bitmap {
	st := a.is()
	out := make([]*ui.Bitmap, len(imgs))
	for i, s := range imgs {
		out[i] = emptyBitmap
		if i < len(shown) && shown[i] != nil && shown[i].state == imgOK {
			out[i] = shown[i].bmp
		}
		if s.Animated {
			if open && abs(i-at) <= 1 && i < len(shown) && shown[i] != nil && shown[i].state == imgOK {
				out[i] = shown[i].stillBitmap()
				if i == at {
					out[i] = shown[i].bmp
				}
			}
			continue
		}
		k := imgKey{mediaID(s), lightboxTier, false}
		var e *imgEntry
		if open && abs(i-at) <= 1 {
			e = st.getRef(k, refOf(s))
		} else {
			e = st.peek(k)
		}
		if e != nil && e.state == imgOK {
			out[i] = e.bmp
		}
	}
	return out
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// 播放只跟随当前列表的可见行，减少动态效果只显示首帧。
func (a *app) play(c *ui.Context, e *imgEntry) {
	if e.anim == nil {
		return
	}
	mode := playLive
	switch {
	case c.Preferences().ReduceMotion:
		mode = playStill
	case !a.rowVisible():
		mode = playHold
	}
	a.is().advance(c, e, mode)
}

func (a *app) rowVisible() bool {
	if layer := a.forward.rendering; layer != nil {
		first, last := layer.list.Visible()
		return a.forward.rowAt >= first && a.forward.rowAt <= last
	}
	st := a.is()
	if a.visFrame != st.frame {
		a.visFrame = st.frame
		a.visFirst, a.visLast = a.list.Visible()
	}
	return a.rowAt >= a.visFirst && a.rowAt <= a.visLast
}
