package types

import "time"

// 大图上传慢时放宽等待（用户 2026-11-13，规格-链接发送改版 B12 第 4 条）：十几 MB 的图（pixiv 漫画原图 15.8 MB，
// base64 以后二十多 MB）从 SnowLuma 传到 QQ 服务器要十几秒，固定的 10 秒调用时限、2 秒等回声会把“还在上传”判成被拒或没回包，
// 接着转 180° 重发，原来那条后来又到了，群里就有两份。下面三处都按体积放宽：适配器的调用时限（snowluma/call.go，按帧长）、
// 出口的兜底时限（channel/outlet_run.go，按段里媒体的字节数）、链接插件等回声的时长（linkplugin/echo.go，同上）。
// 小图不受影响：前 256 KiB 不放宽，超出的部分按字节线性算（所以文字、小图的时限一个字节都没变）。

const (
	// uploadPerMiB 是每 MiB 多等多久：按 0.5 MiB/s 的上行估（4 Mbps，比一般宽带慢，宁可多等）
	uploadPerMiB = 2 * time.Second
	// uploadFree 是不放宽的那一小段：文字、表情、几百 KB 的图不加时间
	uploadFree int64 = 256 << 10
	// MaxUploadAllowance 是放宽量的上限：再大的包等两分钟也该有结论（撤回的门槛 RecallWithin 也是两分钟）
	MaxUploadAllowance = 2 * time.Minute
	// VideoCallFloor 是独立视频消息在适配器里的调用时限下限：覆盖 SnowLuma 自身 15 秒包超时并留余量，
	// 避免 10 秒旧上限在协议端还在上传/等包时提前掐断并记成无回包。
	VideoCallFloor = 20 * time.Second
	// MaxVideoCallTimeout 是独立视频消息在适配器里的调用时限上限（含下限与按文件大小算出的上传放宽量）。
	MaxVideoCallTimeout = 2 * time.Minute
	// BigMediaBytes 是“大图”的线：段里的媒体加起来到了它，等回声的时间按 EchoAllowance 放得更宽，
	// 回声迟到时要靠 linkplugin 的去重撤回保证群里只剩一份
	BigMediaBytes int64 = 2 << 20
	// ImageFileSingleBytes 是单张静态图/动图切换受管本地 file:/// 传输的门槛（1 MiB），
	// 避免 base64 1.33x 膨胀占用 WS 写锁或触发 Close 1009。
	ImageFileSingleBytes int64 = 1 << 20
	// ImageFilePartBytes 是单段（含合并转发所有节点）内存图片合计切换受管 file:/// 传输的门槛（4 MiB）。
	ImageFilePartBytes int64 = 4 << 20

	// bigEchoPerMiB 是大图等回声时每 MiB 多等多久。数据（2026-11-13 起 4 次大图没回声）：2～3 MiB 的图等了 6～8 秒都没回声，
	// 之后日志里也没有一条晚到的回声，说明被 QQ 吞掉的多、慢上传的少；所以只放宽到 30 秒上下，
	// 再长就是让用户白等（要走完阶梯，每一级都要等一轮），也占着链接插件的发送协程
	bigEchoPerMiB = 9 * time.Second
	// MaxEchoAllowance 是大图等回声的放宽量上限：加上默认的 2 秒基础值，等回声最长 30 秒
	MaxEchoAllowance = 28 * time.Second
)

// UploadAllowance 是发 n 字节要在基础时限上多等多久；不超过 256 KiB 是 0
func UploadAllowance(n int64) time.Duration {
	if n <= uploadFree {
		return 0
	}
	d := time.Duration(n-uploadFree) * uploadPerMiB / (1 << 20)
	return min(d, MaxUploadAllowance)
}

// EchoAllowance 是等回声要在基础时限上多等多久（只给链接插件等回声用，适配器和出口的调用时限仍用 UploadAllowance）。
// 小于 BigMediaBytes 的和 UploadAllowance 完全一样（小图的行为一个字节都没变）；
// 大图：前 256 KiB 不加，往上每 MiB 多等 9 秒，上限 28 秒（2 MiB 约 15.8 秒，3 MiB 约 24.8 秒，加基础值 2 秒是 17.8、26.8 秒）
func EchoAllowance(n int64) time.Duration {
	if n < BigMediaBytes {
		return UploadAllowance(n)
	}
	n = min(n, 64<<20) // 防乘法溢出；再大早已碰上限
	return min(time.Duration(n-uploadFree)*bigEchoPerMiB/(1<<20), MaxEchoAllowance)
}

// PartMediaBytes 是一段里用于放宽等待的媒体字节数：正文与转发节点里的图片/动图，以及独立消息段（PartMessage）里的视频。
// 合并转发节点（PartForward）里的视频不计入：转发内视频在探测或不支持时仍需快速触发 ADR-360/A6 退回单独一条，不被大视频时限拖慢。
func PartMediaBytes(p Part) int64 {
	var n int64
	add := func(body []BodySegment, includeVideo bool) {
		for _, s := range body {
			if s.Media == nil {
				continue
			}
			if s.Kind != BodyVideo || includeVideo {
				n += s.Media.Size
			}
		}
	}
	add(p.Body, p.Kind == PartMessage)
	for _, node := range p.Nodes {
		add(node.Body, false)
	}
	return n
}

// PartUploadAllowance 是出口发这一段时在 SendTimeout 基础上要多等的上传放宽量：
// 走帧内 base64 的图片和动图按 3/2 计入 base64/JSON 膨胀；已落盘走 file:// 的图片/动图与独立消息段里的视频不膨胀，按真实文件字节计入。
// 合并转发节点里的视频不放大，保持 ADR-360/A6 退回路径响应快。
func PartUploadAllowance(p Part) time.Duration {
	var frameMedia, fileBytes int64
	add := func(body []BodySegment, includeVideo bool) {
		for _, s := range body {
			if s.Media == nil {
				continue
			}
			if s.Kind == BodyVideo {
				if includeVideo {
					fileBytes += s.Media.Size
				}
				continue
			}
			if s.Media.FileAvailable() {
				fileBytes += s.Media.Size
			} else {
				frameMedia += s.Media.Size
			}
		}
	}
	add(p.Body, p.Kind == PartMessage)
	for _, node := range p.Nodes {
		add(node.Body, false)
	}
	return UploadAllowance(frameMedia*3/2 + fileBytes)
}

// PartFileMediaBytes 是一段里经 file://（非帧内 base64）交给协议端的真实文件字节数，
// 以及是否包含独立消息段视频（用于覆盖 SnowLuma 15s 包超时的下限）。
// 合并转发节点里的视频不计入，避免拖慢转发内视频探测/不支持时的退回。
func PartFileMediaBytes(p Part, imageBase64 bool) (bytes int64, standaloneVideo bool) {
	add := func(body []BodySegment, includeVideo bool) {
		for _, s := range body {
			if s.Media == nil {
				continue
			}
			switch s.Kind {
			case BodyVideo:
				if includeVideo {
					bytes += s.Media.Size
					standaloneVideo = true
				}
			case BodyImage, BodyGIF:
				if !imageBase64 || s.Media.FileAvailable() {
					bytes += s.Media.Size
				}
			}
		}
	}
	add(p.Body, p.Kind == PartMessage)
	for _, node := range p.Nodes {
		add(node.Body, false)
	}
	return bytes, standaloneVideo
}
