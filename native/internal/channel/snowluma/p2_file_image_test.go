package snowluma

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"sumika-native/internal/channel"
	"sumika-native/internal/channel/fake"
	"sumika-native/internal/channel/types"
	"sumika-native/internal/paths"
	"sumika-native/internal/store"
)

func fileURIToPath(t *testing.T, uri string) string {
	t.Helper()
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		t.Fatalf("非法 file URI：%q (%v)", uri, err)
	}
	p := u.Path
	if runtime.GOOS == "windows" && strings.HasPrefix(p, "/") && len(p) >= 3 && p[2] == ':' {
		p = p[1:]
	}
	return filepath.FromSlash(p)
}

func countFilesUnder(root string) (int, error) {
	n := 0
	err := filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !d.IsDir() {
			n++
		}
		return nil
	})
	return n, err
}

func newSendEnvWithMediaDir(t *testing.T, reply replyFunc, mediaDir string, unknownHold time.Duration) *sendEnv {
	t.Helper()
	p, err := paths.Init(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.OpenFresh(p)
	if err != nil {
		t.Fatal(err)
	}
	clk := fake.NewClock(time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC))
	peer := newActionPeer(t, reply)
	base := newTestSink()
	hook := &hookSink{testSink: base}
	alerts := newTestAlerts()
	e := &sendEnv{t: t, clk: clk, peer: peer, st: st, sink: base, hook: hook, alerts: alerts}
	cfg := Config{URL: peer.url(), Token: sendToken, Account: sendAccount, Logf: e.logf, Warnf: e.levelf("WARN"), Errorf: e.levelf("ERROR")}
	ad, err := NewWS(cfg, clk, alerts)
	if err != nil {
		t.Fatal(err)
	}
	ad.jitter = func(d time.Duration) time.Duration { return d }
	e.ad = ad
	e.out, err = channel.NewOutlet(channel.OutletConfig{
		Stores:          store.Single(st),
		Roster:          channel.Roster{Accounts: []channel.Account{{Channel: "qq", ID: sendAccount, Character: "ca"}}},
		Adapters:        []types.Adapter{ad},
		Clock:           clk,
		Logf:            e.logf,
		GuardFor:        func(string) channel.Guard { return mediaGuard{} },
		MediaTempDir:    mediaDir,
		UnknownFileHold: unknownHold,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- ad.Run(ctx, e.hook) }()
	recvStatus(t, e.sink, types.StatusConnected)
	t.Cleanup(func() {
		cancel()
		waitRun(t, done)
		finished := make(chan struct{})
		go func() { e.out.Close(); close(finished) }()
		deadline := time.Now().Add(2 * time.Second)
		for {
			select {
			case <-finished:
				st.Close()
				return
			default:
				if time.Now().After(deadline) {
					t.Error("关闭超时")
					st.Close()
					return
				}
				clk.Advance(time.Second)
				time.Sleep(time.Millisecond)
			}
		}
	})
	return e
}

// 验证单张大图（>= 1 MiB）走受管 file:/// 发送：
// 1. WS 帧不含巨型 base64、帧长极小；
// 2. file:/// 路径合法且协议端收到 action 时可读出完整原字节；
// 3. 计划确认完成后临时文件彻底清理零残留；
// 4. 小图（< 1 MiB）仍保持 base64:// 兼容。
func TestLargeSingleImageUsesManagedFileURIAndCleansUp(t *testing.T) {
	mediaDir := t.TempDir()
	bigBytes := bytes.Repeat([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, int(types.ImageFileSingleBytes/8)+128)

	var seenMu sync.Mutex
	var seenFilePath string
	var seenDiskBytes []byte

	e := newSendEnvWithMediaDir(t, func(act sentAction) (string, bool) {
		var segs []struct {
			Type string
			Data map[string]string
		}
		if err := json.Unmarshal(act.Params["message"], &segs); err == nil {
			for _, s := range segs {
				if s.Type == "image" && strings.HasPrefix(s.Data["file"], "file:///") {
					p := fileURIToPath(t, s.Data["file"])
					raw, readErr := os.ReadFile(p)
					seenMu.Lock()
					seenFilePath = p
					if readErr == nil {
						seenDiskBytes = raw
					}
					seenMu.Unlock()
				}
			}
		}
		return `{"status":"ok","retcode":0,"data":{"message_id":-91001}}`, true
	}, mediaDir, 5*time.Minute)

	big := types.MemoryMedia("big-pic", "image/png", 1600, 1200, bigBytes)
	smallBytes := []byte("small-png-bytes")
	small := types.MemoryMedia("small-pic", "image/png", 10, 10, smallBytes)

	part := types.Part{
		Kind: types.PartMessage,
		Body: []types.BodySegment{
			{Kind: types.BodyText, Text: "一大一小"},
			{Kind: types.BodyImage, Media: big},
			{Kind: types.BodyImage, Media: small},
		},
	}
	id, err := e.out.SendOwned(context.Background(), "ca", "automation:link-reader", groupConv(), []types.Part{part}, []*types.MediaResource{big, small})
	if err != nil {
		t.Fatal(err)
	}
	e.waitPlan(id, store.PlanDone)

	act := e.peer.waitActions(t, 1)[0]
	if len(act.Raw) > 8192 {
		t.Fatalf("大图走 file:/// 后 WS 帧不应膨胀：len=%d", len(act.Raw))
	}
	var segs []struct {
		Type string
		Data map[string]string
	}
	if err := json.Unmarshal(act.Params["message"], &segs); err != nil {
		t.Fatal(err)
	}
	if len(segs) != 3 {
		t.Fatalf("段数异常：%d", len(segs))
	}
	if !strings.HasPrefix(segs[1].Data["file"], "file:///") {
		t.Fatalf("大图应走 file:///，实际 %q", segs[1].Data["file"])
	}
	if !strings.HasPrefix(segs[2].Data["file"], "base64://") {
		t.Fatalf("小图应兼容 base64://，实际 %q", segs[2].Data["file"])
	}

	seenMu.Lock()
	gotPath, gotBytes := seenFilePath, seenDiskBytes
	seenMu.Unlock()
	if gotPath == "" || !bytes.Equal(gotBytes, bigBytes) {
		t.Fatalf("协议端读到的 file:/// 字节与原图不符：path=%q gotLen=%d wantLen=%d", gotPath, len(gotBytes), len(bigBytes))
	}
	// 完成后临时文件必须彻底清理，不留孤儿
	waitFor(t, func() bool {
		_, err := os.Stat(gotPath)
		n, walkErr := countFilesUnder(mediaDir)
		return os.IsNotExist(err) && walkErr == nil && n == 0
	})
}

// 验证大合并转发（单张均 < 1 MiB，但合计 >= 4 MiB）整段切 file:///，彻底根治 WS Close 1009，且完成后零残留。
func TestLargeForwardPartSpoolsAllImagesToFileURI(t *testing.T) {
	mediaDir := t.TempDir()
	e := newSendEnvWithMediaDir(t, fixedReply(`{"status":"ok","retcode":0,"data":{"message_id":-91002}}`), mediaDir, 5*time.Minute)

	const count = 5
	const eachSize = 900 << 10 // 5 × 900 KiB = 4.5 MiB >= 4 MiB，单张均 < 1 MiB
	nodes := make([]types.ForwardNode, count)
	res := make([]*types.MediaResource, count)
	for i := range count {
		m := types.MemoryMedia("fwd-img", "image/jpeg", 800, 800, bytes.Repeat([]byte{byte(i + 1)}, eachSize))
		res[i] = m
		nodes[i] = types.ForwardNode{Name: "作者", Body: []types.BodySegment{{Kind: types.BodyImage, Media: m}}}
	}
	part := types.Part{Kind: types.PartForward, Nodes: nodes}
	id, err := e.out.SendOwned(context.Background(), "ca", "automation:link-reader", groupConv(), []types.Part{part}, res)
	if err != nil {
		t.Fatal(err)
	}
	e.waitPlan(id, store.PlanDone)

	act := e.peer.waitActions(t, 1)[0]
	if strings.Contains(act.Raw, "base64://") || len(act.Raw) > 16384 {
		t.Fatalf("合计 >= 4 MiB 的合并转发不得携带 base64 巨帧：len=%d", len(act.Raw))
	}
	var wireNodes []struct {
		Data struct {
			Content []struct {
				Type string
				Data map[string]string
			}
		}
	}
	if err := json.Unmarshal(act.Params["messages"], &wireNodes); err != nil {
		t.Fatal(err)
	}
	if len(wireNodes) != count {
		t.Fatalf("转发节点数=%d", len(wireNodes))
	}
	for i, n := range wireNodes {
		if len(n.Data.Content) != 1 || !strings.HasPrefix(n.Data.Content[0].Data["file"], "file:///") {
			t.Fatalf("节点 %d 未走 file:///：%+v", i, n.Data.Content)
		}
	}
	waitFor(t, func() bool {
		n, err := countFilesUnder(mediaDir)
		return err == nil && n == 0
	})
}

// 验证走 file:/// 的大图同时满足：
// (a) 计入 snowluma/call.go 的 PartFileMediaBytes 放宽上传超时；
// (b) PartUnknown 时受 Outlet UnknownFileHold 保护不提前删盘，到期后彻底删除；
// (c) outlet_echo.go 照常完成 MD5 强回声匹配。
func TestFileImageUnknownHoldEchoMatchAndUploadTimeout(t *testing.T) {
	t.Run("PartUnknown延迟删盘与MD5强回声匹配", func(t *testing.T) {
		mediaDir := t.TempDir()
		const hold = 3 * time.Minute
		bigBytes := bytes.Repeat([]byte{0x42, 0x24}, int(types.ImageFileSingleBytes/2)+64)
		sum := md5.Sum(bigBytes)
		wantMD5 := hex.EncodeToString(sum[:])

		var filePathMu sync.Mutex
		var spooledPath string
		// 模拟 SnowLuma 返回未确认送达 -> PartUnknown
		e := newSendEnvWithMediaDir(t, func(act sentAction) (string, bool) {
			var segs []struct {
				Type string
				Data map[string]string
			}
			if json.Unmarshal(act.Params["message"], &segs) == nil {
				for _, s := range segs {
					if s.Type == "image" && strings.HasPrefix(s.Data["file"], "file:///") {
						filePathMu.Lock()
						spooledPath = fileURIToPath(t, s.Data["file"])
						filePathMu.Unlock()
					}
				}
			}
			return `{"status":"failed","retcode":100,"message":"group message delivery was not confirmed: QQ returned no message receipt"}`, true
		}, mediaDir, hold)

		big := types.MemoryMedia("big-unknown", "image/png", 1200, 900, bigBytes)
		part := types.Part{
			Kind: types.PartMessage,
			Body: []types.BodySegment{{Kind: types.BodyText, Text: "大图未知测试"}, {Kind: types.BodyImage, Media: big}},
		}
		id, err := e.out.SendOwned(context.Background(), "ca", "automation:link-reader", groupConv(), []types.Part{part}, []*types.MediaResource{big})
		if err != nil {
			t.Fatal(err)
		}
		e.waitPlan(id, store.PlanUnknown)

		filePathMu.Lock()
		p := spooledPath
		filePathMu.Unlock()
		if p == "" {
			t.Fatal("未观察到 file:/// 发送路径")
		}
		// PartUnknown 阶段文件必须仍在盘上，不能提前删盘
		e.clk.WaitTimer(t, hold)
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("PartUnknown 延迟期内文件被提前删除：%v", err)
		}

		// 回声带相同 MD5：强匹配成功
		ok, err := e.out.ClaimEcho(types.Inbound{
			Conv:       groupConv(),
			Account:    sendAccount,
			From:       types.User{ID: sendAccount},
			PlatformID: "-91099",
			Time:       e.clk.Now(),
			Segs: []types.Seg{
				{Kind: types.SegText, Text: "大图未知测试"},
				{Kind: types.SegImage, File: wantMD5 + ".png"},
			},
		})
		if err != nil || !ok {
			t.Fatalf("file:/// 大图回声认领失败：ok=%v err=%v", ok, err)
		}
		note, got := e.out.AwaitPart(context.Background(), "automation:link-reader", id, 0, 0)
		if !got || !note.Strong || note.MediaMissing || note.PlatformID != "-91099" {
			t.Fatalf("file:/// 大图应完成 MD5 强回声匹配：got=%v note=%+v", got, note)
		}

		// 延迟到期后文件彻底清理
		e.clk.Advance(hold)
		waitFor(t, func() bool {
			_, err := os.Stat(p)
			n, walkErr := countFilesUnder(mediaDir)
			return os.IsNotExist(err) && walkErr == nil && n == 0
		})
	})

	t.Run("已落盘大图计入snowluma上传超时放宽", func(t *testing.T) {
		a, clk, c, _, sid := reviewAdapter()
		a.markReady(sid)
		dir := t.TempDir()
		p := filepath.Join(dir, "huge.png")
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		const imgSize int64 = 12 << 20
		if err := f.Truncate(imgSize); err != nil {
			f.Close()
			t.Fatal(err)
		}
		img, err := types.FileMedia("huge", "image/png", f, func() error { return os.RemoveAll(dir) })
		if err != nil {
			f.Close()
			t.Fatal(err)
		}
		defer img.Release()

		type sent struct {
			echo string
			raw  []byte
		}
		sentCh := make(chan sent, 1)
		c.write = func(_ context.Context, b []byte) error {
			sentCh <- sent{echo: parseAction(b).Echo, raw: append([]byte(nil), b...)}
			return nil
		}
		done := make(chan types.Receipt, 1)
		go func() {
			r, err := a.Send(context.Background(), sendAccount, types.Part{
				ID: "p:0", Kind: types.PartMessage, Conv: groupConv(),
				Body: []types.BodySegment{{Kind: types.BodyImage, Media: img}},
			})
			if err != nil {
				t.Errorf("Send err: %v", err)
			}
			done <- r
		}()

		s := <-sentCh
		if strings.Contains(string(s.raw), "base64://") || !strings.Contains(string(s.raw), "file:///") {
			t.Fatalf("已落盘图片应直接走 file:///：%s", string(s.raw))
		}
		wantLimit := callTimeout + types.UploadAllowance(int64(len(s.raw))+imgSize)
		clk.WaitTimer(t, wantLimit)
		// 超过默认 10s 但未满放宽时限时不得超时
		clk.Advance(callTimeout + 5*time.Second)
		select {
		case r := <-done:
			t.Fatalf("12 MiB file:/// 大图不应在 15s 被掐断：%+v", r)
		case <-time.After(30 * time.Millisecond):
		}
		a.takeReply(withEcho(`{"status":"ok","retcode":0,"data":{"message_id":-91088}}`, s.echo))
		r := <-done
		if r.Status != types.ReceiptConfirmed || r.PlatformID != "-91088" {
			t.Fatalf("慢上传回包到达应确认：%+v", r)
		}
	})
}
