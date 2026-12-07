package channel

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"sumika-native/internal/channel/fake"
	"sumika-native/internal/channel/types"
	"sumika-native/internal/store"
)

func tempVideoFile(t *testing.T, payload []byte, truncateSize int64) (*types.MediaResource, string, *atomic.Int32) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "vid-job")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "clip.mp4")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(payload) > 0 {
		if _, err := f.Write(payload); err != nil {
			f.Close()
			t.Fatal(err)
		}
	}
	if truncateSize > 0 {
		if err := f.Truncate(truncateSize); err != nil {
			f.Close()
			t.Fatal(err)
		}
	}
	var released atomic.Int32
	m, err := types.FileMedia("vid", "video/mp4", f, func() error {
		released.Add(1)
		return os.RemoveAll(dir)
	})
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	return m, path, &released
}

var videoCaps = types.Caps{
	ForwardGroup:   true,
	ForwardPrivate: true,
	MediaGroup:     types.MediaCaps{Image: true, ImageBase64: true, Video: true, GIF: true, ForwardImage: true, ForwardVideo: true, ForwardGIF: true},
	MediaPrivate:   types.MediaCaps{Image: true, ImageBase64: true, Video: true, GIF: true, ForwardImage: true, ForwardVideo: true, ForwardGIF: true},
}

// 独立视频消息在出口里按真实文件字节放宽 SendTimeout（不乘 3/2），合并转发内视频保持 30s 不拖慢 ADR-360 退路。
func TestOutletSendTimeoutGrowsForStandaloneVideoNotForward(t *testing.T) {
	t.Parallel()
	t.Run("独立大视频放宽SendTimeout", func(t *testing.T) {
		t.Parallel()
		h := newOH(t, videoCaps, unguardedLinks)
		h.run(nil)
		cancelled := make(chan struct{})
		h.ad.OnSend(func(ctx context.Context, _ fake.SendCall) (types.Receipt, error) {
			<-ctx.Done()
			close(cancelled)
			return types.Receipt{}, nil
		})
		vid, _, _ := tempVideoFile(t, nil, 20<<20)
		p := types.Part{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}}
		id, err := h.out.SendOwned(context.Background(), "ca", "automation:link-reader", group("g1"), []types.Part{p}, []*types.MediaResource{vid})
		if err != nil {
			t.Fatal(err)
		}
		h.waitSent(1)
		want := 30*time.Second + types.UploadAllowance(20<<20)
		h.clk.WaitTimer(t, want)
		h.clk.Advance(30 * time.Second)
		select {
		case <-cancelled:
			t.Fatal("20MiB 独立视频不该在 30s 被出口掐断")
		case <-time.After(30 * time.Millisecond):
		}
		h.clk.Advance(want - 30*time.Second)
		h.waitPlan(id, store.PlanUnknown)
		<-cancelled
	})

	t.Run("合并转发内视频保持基础30s不放宽", func(t *testing.T) {
		t.Parallel()
		h := newOH(t, videoCaps, unguardedLinks)
		h.run(nil)
		cancelled := make(chan struct{})
		h.ad.OnSend(func(ctx context.Context, _ fake.SendCall) (types.Receipt, error) {
			<-ctx.Done()
			close(cancelled)
			return types.Receipt{}, nil
		})
		vid, _, _ := tempVideoFile(t, nil, 20<<20)
		p := types.Part{Kind: types.PartForward, Nodes: []types.ForwardNode{{Name: "作者", Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}}}}
		id, err := h.out.SendOwned(context.Background(), "ca", "automation:link-reader", group("g1"), []types.Part{p}, []*types.MediaResource{vid})
		if err != nil {
			t.Fatal(err)
		}
		h.waitSent(1)
		h.clk.WaitTimer(t, 30*time.Second)
		h.clk.Advance(30 * time.Second)
		h.waitPlan(id, store.PlanUnknown)
		<-cancelled
	})
}

// 计划以 PartUnknown 结束且关联本地 FileMedia 时：
// 1) held.Done 立刻关闭不阻塞调用方等回声/走退路，但磁盘文件延后 UnknownFileHold 再删盘；
// 2) 同计划里的 MemoryMedia 立刻释放，不拖累内存；
// 3) 出口 Close 时立即唤醒并同步清理全部延迟文件；
// 4) 明确确认/失败的计划照常立刻释放磁盘文件。
func TestOutletPartUnknownDelaysFileMediaReleaseUntilHoldOrClose(t *testing.T) {
	t.Parallel()
	const hold = 5 * time.Minute

	t.Run("PartUnknown延后删盘而MemoryMedia立刻释放且不阻塞Done", func(t *testing.T) {
		t.Parallel()
		h := newOH(t, videoCaps, unguardedLinks, func(c *OutletConfig) { c.UnknownFileHold = hold })
		h.run(nil)
		h.ad.OnSend(func(_ context.Context, c fake.SendCall) (types.Receipt, error) {
			if c.Part.Body[0].Kind == types.BodyVideo {
				return fake.Unknown(c.Part.ID, types.NoReplyErr, c.At), nil
			}
			return fake.Confirmed(c.Part.ID, "-1001", c.At), nil
		})
		img := types.MemoryMedia("img", "image/png", 2, 2, []byte("png-bytes"))
		vid, path, released := tempVideoFile(t, []byte("video-payload"), 0)
		held, err := h.out.sendHeld(context.Background(), "ca", "automation:link-reader", group("g1"), []types.Part{
			{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyImage, Media: img}}},
			{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}},
		}, []*types.MediaResource{img, vid}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := held.Start(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-held.Done:
		case <-time.After(2 * time.Second):
			t.Fatal("PartUnknown 延迟删盘不应阻塞 held.Done")
		}
		if img.Available() {
			t.Fatal("同计划的 MemoryMedia 应立刻释放")
		}
		if released.Load() != 0 || !vid.Available() {
			t.Fatal("PartUnknown 关联的本地视频文件绝不能立刻释放删盘")
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("延迟期内视频文件必须在盘上：%v", err)
		}
		h.clk.WaitTimer(t, hold)
		h.clk.Advance(hold - time.Second)
		if released.Load() != 0 {
			t.Fatal("未满 UnknownFileHold 不应提前删盘")
		}
		h.clk.Advance(time.Second)
		eventually(t, "到期后释放并删盘", func() bool { return released.Load() == 1 && !vid.Available() })
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("到期后文件未删除：%v", err)
		}
	})

	t.Run("Close时安全唤醒并同步清理延迟文件", func(t *testing.T) {
		t.Parallel()
		h := newOH(t, videoCaps, unguardedLinks, func(c *OutletConfig) { c.UnknownFileHold = hold })
		h.run(nil)
		h.unknownReceipts()
		vid, path, released := tempVideoFile(t, []byte("video-close"), 0)
		held, err := h.out.sendHeld(context.Background(), "ca", "automation:link-reader", group("g1"), []types.Part{
			{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}},
		}, []*types.MediaResource{vid}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := held.Start(); err != nil {
			t.Fatal(err)
		}
		<-held.Done
		h.clk.WaitTimer(t, hold)
		if released.Load() != 0 {
			t.Fatal("Close 前应保持延迟")
		}
		h.out.Close()
		if released.Load() != 1 || vid.Available() {
			t.Fatalf("Close 返回前必须安全释放全部延迟文件：released=%d avail=%v", released.Load(), vid.Available())
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("Close 后文件残留：%v", err)
		}
	})

	t.Run("明确确认或失败的本地视频仍立刻释放不延迟", func(t *testing.T) {
		t.Parallel()
		for _, status := range []string{types.ReceiptConfirmed, types.ReceiptFailed} {
			t.Run(status, func(t *testing.T) {
				t.Parallel()
				h := newOH(t, videoCaps, unguardedLinks, func(c *OutletConfig) { c.UnknownFileHold = hold })
				h.run(nil)
				h.ad.OnSend(func(_ context.Context, c fake.SendCall) (types.Receipt, error) {
					if status == types.ReceiptConfirmed {
						return fake.Confirmed(c.Part.ID, "-2001", c.At), nil
					}
					return fake.Failed(c.Part.ID, types.RejectedErr, c.At), nil
				})
				vid, path, released := tempVideoFile(t, []byte("video-done"), 0)
				held, err := h.out.sendHeld(context.Background(), "ca", "automation:link-reader", group("g1"), []types.Part{
					{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}},
				}, []*types.MediaResource{vid}, nil)
				if err != nil {
					t.Fatal(err)
				}
				if err := held.Start(); err != nil {
					t.Fatal(err)
				}
				<-held.Done
				if released.Load() != 1 {
					t.Fatalf("%s 终态应立刻释放：released=%d", status, released.Load())
				}
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("%s 终态文件残留：%v", status, err)
				}
			})
		}
	})
}

// 视频入队时流式算 MD5：回声带匹配 32 位十六进制 MD5 认领为强匹配（支持迟到去重撤回），
// 错 MD5 拒认防止串认另一段视频，不透明 file_id 仍可弱认领。
func TestVideoEchoMD5StrongMatchAndMismatchProtection(t *testing.T) {
	t.Parallel()
	h := newOH(t, videoCaps, unguardedLinks, func(c *OutletConfig) { c.UnknownFileHold = time.Minute })
	h.withIntake()
	h.unknownReceipts()
	payload := []byte("real-video-bytes-for-md5-check")
	sum := md5.Sum(payload)
	wantMD5 := hex.EncodeToString(sum[:])

	vid1, _, _ := tempVideoFile(t, payload, 0)
	id1, err := h.out.SendOwned(context.Background(), "ca", "automation:link-reader", group("g1"),
		[]types.Part{{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid1}}}},
		[]*types.MediaResource{vid1})
	if err != nil {
		t.Fatal(err)
	}
	h.waitPlan(id1, store.PlanUnknown)

	// 错误 MD5 不得认领
	wrong := types.Inbound{Kind: types.InboundSelf, Account: acctA, Conv: group("g1"), PlatformID: "8001", From: types.User{ID: acctA}, Time: h.clk.Now(),
		Segs: []types.Seg{{Kind: types.SegVideo, File: "ffffffffffffffffffffffffffffffff.mp4"}}}
	if h.claim(wrong) {
		t.Fatal("错 MD5 的视频回声不该认领")
	}
	// 正确 MD5 认领为强匹配
	right := types.Inbound{Kind: types.InboundSelf, Account: acctA, Conv: group("g1"), PlatformID: "8002", From: types.User{ID: acctA}, Time: h.clk.Now(),
		Segs: []types.Seg{{Kind: types.SegVideo, File: wantMD5 + ".mp4"}}}
	if !h.claim(right) {
		t.Fatal("MD5 对得上的视频回声应认领")
	}
	n, ok := h.out.AwaitPart(context.Background(), "automation:link-reader", id1, 0, 0)
	if !ok || !n.Strong || n.PlatformID != "8002" {
		t.Fatalf("MD5 匹配的视频回声应为强匹配：%+v %v", n, ok)
	}
	if !h.out.ClaimedStrong(id1, 0, "8002") {
		t.Fatal("出口应登记视频强匹配以支持迟到去重撤回")
	}

	// 不透明 file_id：照样认领但不是强匹配
	vid2, _, _ := tempVideoFile(t, []byte("other-video-bytes"), 0)
	id2, err := h.out.SendOwned(context.Background(), "ca", "automation:link-reader", group("g1"),
		[]types.Part{{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid2}}}},
		[]*types.MediaResource{vid2})
	if err != nil {
		t.Fatal(err)
	}
	h.waitPlan(id2, store.PlanUnknown)
	opaque := types.Inbound{Kind: types.InboundSelf, Account: acctA, Conv: group("g1"), PlatformID: "8003", From: types.User{ID: acctA}, Time: h.clk.Now(),
		Segs: []types.Seg{{Kind: types.SegVideo, File: "opaque-video-id"}}}
	if !h.claim(opaque) {
		t.Fatal("不透明视频回声应弱认领")
	}
	if h.out.ClaimedStrong(id2, 0, "8003") {
		t.Fatal("不透明视频回声不能算强匹配")
	}
}

// Close 必须等待正在收尾的 finishPlan 异步资源释放协程完成，再清理实例临时目录并返回，
// 防止 Close 返回后文件句柄仍未关闭或实例临时目录删不掉残留磁盘。
func TestOutletCloseWaitsForFinishPlanResourceRelease(t *testing.T) {
	t.Parallel()
	t.Run("Close等待finishPlan异步释放完成", func(t *testing.T) {
		t.Parallel()
		h := newOH(t, videoCaps, unguardedLinks)
		h.run(nil)
		h.ad.OnSend(func(_ context.Context, c fake.SendCall) (types.Receipt, error) {
			return fake.Confirmed(c.Part.ID, "-3001", c.At), nil
		})

		dir := filepath.Join(t.TempDir(), "slow-release")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "clip.mp4")
		if err := os.WriteFile(path, []byte("video-close-wait"), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		releaseEntered := make(chan struct{})
		allowRelease := make(chan struct{})
		var released atomic.Int32
		vid, err := types.FileMedia("vid-wait", "video/mp4", f, func() error {
			close(releaseEntered)
			<-allowRelease
			released.Add(1)
			return os.RemoveAll(dir)
		})
		if err != nil {
			f.Close()
			t.Fatal(err)
		}

		id, err := h.out.SendOwned(context.Background(), "ca", "automation:link-reader", group("g1"),
			[]types.Part{{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}}},
			[]*types.MediaResource{vid})
		if err != nil {
			t.Fatal(err)
		}
		h.waitPlan(id, store.PlanDone)
		<-releaseEntered

		closeDone := make(chan struct{})
		go func() {
			h.out.Close()
			close(closeDone)
		}()

		// 等待 Close 真正进入 waitReleases，确认它不会在 finishPlan 释放完前提前返回
		for {
			h.out.mu.Lock()
			waiting := h.out.releaseDone != nil
			h.out.mu.Unlock()
			if waiting {
				break
			}
			select {
			case <-closeDone:
				t.Fatal("Close 在 finishPlan 释放资源前就返回了")
			default:
				runtime.Gosched()
			}
		}
		select {
		case <-closeDone:
			t.Fatal("allowRelease 未放行时 Close 不应返回")
		default:
		}

		close(allowRelease)
		<-closeDone
		if released.Load() != 1 {
			t.Fatalf("Close 返回后资源应已释放完毕：released=%d", released.Load())
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("Close 返回后临时视频文件仍残留：%v", err)
		}
	})

	t.Run("大图落盘后立即Close彻底清理实例目录", func(t *testing.T) {
		t.Parallel()
		mediaDir := t.TempDir()
		caps := videoCaps
		caps.MediaGroup.ImageFile = true
		h := newOH(t, caps, unguardedLinks, func(c *OutletConfig) { c.MediaTempDir = mediaDir })
		h.run(nil)
		h.ad.OnSend(func(_ context.Context, c fake.SendCall) (types.Receipt, error) {
			return fake.Confirmed(c.Part.ID, "-3002", c.At), nil
		})
		big := types.MemoryMedia("big-img", "image/png", 10, 10, make([]byte, types.ImageFileSingleBytes))
		id, err := h.out.SendOwned(context.Background(), "ca", "automation:link-reader", group("g1"),
			[]types.Part{{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyImage, Media: big}}}},
			[]*types.MediaResource{big})
		if err != nil {
			t.Fatal(err)
		}
		h.waitPlan(id, store.PlanDone)
		h.out.Close()
		instDir := filepath.Join(mediaDir, h.out.tempInstance)
		if _, err := os.Stat(instDir); !os.IsNotExist(err) {
			t.Fatalf("Close 返回后出口实例临时目录应已清空删除：%v", err)
		}
	})
}
