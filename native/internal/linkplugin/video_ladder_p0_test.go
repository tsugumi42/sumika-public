package linkplugin

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image/png"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"sumika-native/internal/channel"
	"sumika-native/internal/channel/types"
	"sumika-native/internal/config"
	"sumika-native/internal/linkreader"
)

// syntheticMP4 构造最小合规的 ISOBMFF（ftyp + moov + mdat）测试视频字节（纯 Go、无外部依赖）。
func syntheticMP4(mdatPayload []byte) []byte {
	box := func(typ string, payload []byte) []byte {
		out := make([]byte, 8+len(payload))
		binary.BigEndian.PutUint32(out[0:4], uint32(len(out)))
		copy(out[4:8], typ)
		copy(out[8:], payload)
		return out
	}
	var b bytes.Buffer
	b.Write(box("ftyp", []byte("isom\x00\x00\x02\x00isommp41")))
	b.Write(box("moov", []byte{0, 0, 0, 0}))
	b.Write(box("mdat", mdatPayload))
	return b.Bytes()
}

func makeTempVideo(t *testing.T, root string, payload []byte) *types.MediaResource {
	t.Helper()
	vdir := filepath.Join(root, "v1")
	if err := os.MkdirAll(vdir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(vdir, "clip.mp4")
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	vf, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	res, err := types.FileMedia("v", "video/mp4", vf, func() error { return os.RemoveAll(vdir) })
	if err != nil {
		vf.Close()
		t.Fatal(err)
	}
	return res
}

func countFilesUnder(t *testing.T, root string) []string {
	t.Helper()
	var left []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !d.IsDir() {
			left = append(left, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return left
}

type submittedVideo struct {
	kind string
	md5  string
	size int64
	tail []byte
}

// videoInspectOut 在 scriptOut 释放资源前记录视频 MD5/大小/尾部，同时支持 Rescued 记账。
type videoInspectOut struct {
	*rescueSpy
	vmu    sync.Mutex
	videos []submittedVideo
}

func (v *videoInspectOut) Submit(ctx context.Context, character string, conv types.Conversation, parts []types.Part, res []*types.MediaResource) (channel.Held, error) {
	inspect := func(kind string, body []types.BodySegment) {
		for _, s := range body {
			if s.Kind != types.BodyVideo || s.Media == nil {
				continue
			}
			var raw []byte
			_ = s.Media.Read(func(r io.Reader) error {
				var err error
				raw, err = io.ReadAll(r)
				return err
			})
			sum := md5.Sum(raw)
			tail := raw
			if len(tail) > 16 {
				tail = append([]byte(nil), tail[len(tail)-16:]...)
			}
			v.vmu.Lock()
			v.videos = append(v.videos, submittedVideo{kind: kind, md5: hex.EncodeToString(sum[:]), size: int64(len(raw)), tail: tail})
			v.vmu.Unlock()
		}
	}
	for _, p := range parts {
		inspect(p.Kind, p.Body)
		for _, n := range p.Nodes {
			inspect(p.Kind, n.Body)
		}
	}
	return v.rescueSpy.Submit(ctx, character, conv, parts, res)
}

func (v *videoInspectOut) recordedVideos() []submittedVideo {
	v.vmu.Lock()
	defer v.vmu.Unlock()
	return append([]submittedVideo(nil), v.videos...)
}

func inspectOn(f *flow) *videoInspectOut {
	spy := &rescueSpy{scriptOut: f.out}
	vo := &videoInspectOut{rescueSpy: spy}
	f.r.p.opt.Expand.Outlet = vo
	return vo
}

// 大视频在 linkplugin/echoWait 按真实字节放宽回声等待（含 NoReply 加 10s），
// 并受 lateGuard 保护：回声在退路发出前到达则中止补发；强匹配回声在文字版落地后到达则撤回文字版。
func TestBigStandaloneVideoGetsEchoAllowanceAndLateGuard(t *testing.T) {
	t.Parallel()
	t.Run("大视频按字节放宽回声等待且NoReply再加10s", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "inst")
		vdir := filepath.Join(root, "big")
		if err := os.MkdirAll(vdir, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(vdir, "big.mp4")
		pf, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		// 10 MiB 稀疏文件（不读入内存、不占真实磁盘）
		if err := pf.Truncate(10 << 20); err != nil {
			pf.Close()
			t.Fatal(err)
		}
		vid, err := types.FileMedia("bigv", "video/mp4", pf, func() error { return os.RemoveAll(vdir) })
		if err != nil {
			pf.Close()
			t.Fatal(err)
		}

		var f *flow
		f = newFlow(t, func(n int, _ sentPart) echoReply {
			if n == 1 {
				r := unconfirmed(f.clock)
				r.out.NoReply = true
				r.echo = echoed(f.clock, "mv1", false).echo
				return r
			}
			return ok("m2")
		}, nil)
		f.out.echoNeeds = 35 * time.Second
		rep := f.deliver(nil, types.Part{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}})
		if !rep.delivered || len(f.out.sent()) != 1 {
			t.Fatalf("大视频在 35s 收到回声应成功且不补发：rep=%+v sent=%d", rep, len(f.out.sent()))
		}
		want := 2*time.Second + noReplyGrace + types.EchoAllowance(10<<20)
		if len(f.out.waits) != 1 || f.out.waits[0] != want {
			t.Fatalf("大视频回声等待应为 %v，实际 %v", want, f.out.waits)
		}
		if left := countFilesUnder(t, root); len(left) != 0 {
			t.Fatalf("临时文件未清干净：%v", left)
		}
	})

	t.Run("大视频原段强匹配回声晚到撤回补发文字版", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "inst")
		// 用非标准 10 字节文件让 rehash 失败、关掉 ForwardVideo，直退文字版后模拟原视频强匹配回声晚到
		vid := makeTempVideo(t, root, []byte("not-mp4"))
		var f *flow
		f = newFlow(t, func(n int, p sentPart) echoReply {
			if p.videos > 0 {
				return unconfirmed(f.clock)
			}
			return okSent("-77002", f.clock)
		}, nil)
		f.r.p.opt.Expand.Caps = func(types.Conversation) types.Caps {
			return types.Caps{ForwardGroup: true, MediaGroup: types.MediaCaps{Video: true, ForwardVideo: false}}
		}
		rep := f.deliver(nil, types.Part{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}})
		if !rep.fallback || !rep.delivered {
			t.Fatalf("应退文字版并送达：%+v", rep)
		}
		// 模拟原视频（p1:0）的强匹配回声晚到
		f.out.hook(channel.EchoClaimed{
			PlanID: "p1", Idx: 0, Late: true,
			Note: channel.EchoNote{PlatformID: "-77001", Account: acct, LatencyMS: 18000, Strong: true},
		})
		f.waitLate()
		dups := f.dupSnapshot()
		if len(dups) != 1 || dups[0].orig.PlatformID != "-77001" || dups[0].dup.PlatformID != "-77002" {
			t.Fatalf("原视频强匹配回声晚到应撤回补发文字版：%+v", dups)
		}
	})
}

// 方案 A：独立视频遭静默吞包（CategoryNoEcho）或被拒时的两级轻量退路矩阵（群/私聊 × 成功层级 × Caps/quirks × 无临时文件泄漏）。
func TestVideoOptionAFallbackMatrix(t *testing.T) {
	t.Parallel()
	origBytes := syntheticMP4([]byte("sample-video-stream-payload-0123456789"))
	origSum := md5.Sum(origBytes)
	origMD5 := hex.EncodeToString(origSum[:])

	t.Run("第1级无损换哈希直接重发成功_验证MD5变化与freeBox与rescue记账与零泄漏", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "inst")
		vid := makeTempVideo(t, root, origBytes)
		var f *flow
		f = newFlow(t, func(n int, _ sentPart) echoReply {
			if n == 1 {
				return unconfirmed(f.clock)
			}
			return ok("mv-rehash")
		}, nil)
		vo := inspectOn(f)
		cap := f.capture()
		rep := f.deliver(nil, types.Part{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}})
		if !rep.delivered || rep.fallback {
			t.Fatalf("第 1 级应救回成功且不退文字版：%+v", rep)
		}
		vs := vo.recordedVideos()
		if len(vs) != 2 || vs[0].kind != types.PartMessage || vs[1].kind != types.PartMessage {
			t.Fatalf("应原发 1 次 + 换哈希直发 1 次：%+v", vs)
		}
		if vs[0].md5 != origMD5 || vs[1].md5 == origMD5 {
			t.Fatalf("换哈希副本 MD5 必须变化：orig=%s got=%s", origMD5, vs[1].md5)
		}
		if vs[1].size != int64(len(origBytes))+16 || string(vs[1].tail[4:8]) != "free" {
			t.Fatalf("标准 MP4 应尾部追加 16 字节 free box：size=%d orig=%d tail=%x", vs[1].size, len(origBytes), vs[1].tail)
		}
		if !slices.Contains(vo.reports(), "p1:0") {
			t.Fatalf("第 1 级救回后应报原段补救：%v", vo.reports())
		}
		if !cap.has("换哈希直接重发：成功") {
			t.Fatalf("运行页应记录换哈希直接重发成功：%q", cap.logs)
		}
		if left := countFilesUnder(t, root); len(left) != 0 {
			t.Fatalf("退路结束后存在临时文件泄漏：%v", left)
		}
	})

	t.Run("第1级仍无回声_第2级包进单节点合并转发成功_同时rescue两段", func(t *testing.T) {
		t.Parallel()
		for _, scene := range []string{types.SceneGroup, types.ScenePrivate} {
			t.Run(scene, func(t *testing.T) {
				t.Parallel()
				root := filepath.Join(t.TempDir(), "inst")
				vid := makeTempVideo(t, root, origBytes)
				conv := g1
				if scene == types.ScenePrivate {
					conv = types.Conversation{Channel: "qq", Scene: types.ScenePrivate, Self: acct, ID: "30001"}
				}
				allowConv := func(e *config.LinkExpand) {
					e.Conversations = []string{conv.String()}
				}
				var f *flow
				f = newFlow(t, func(n int, p sentPart) echoReply {
					if p.kind == types.PartForward && p.videos == 1 {
						return ok("mv-fwd")
					}
					return unconfirmed(f.clock)
				}, allowConv)
				vo := inspectOn(f)
				f.r.p.opt.Expand.Caps = func(types.Conversation) types.Caps {
					media := types.MediaCaps{Video: true, ForwardVideo: true}
					return types.Caps{ForwardGroup: true, ForwardPrivate: true, MediaGroup: media, MediaPrivate: media}
				}
				rep := f.deliverConv(conv, allowConv, types.Part{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}})
				if !rep.delivered || rep.fallback {
					t.Fatalf("第 2 级合并转发应救回成功：%+v", rep)
				}
				vs := vo.recordedVideos()
				if len(vs) != 3 || vs[0].kind != types.PartMessage || vs[1].kind != types.PartMessage || vs[2].kind != types.PartForward {
					t.Fatalf("应依次走 直接发 -> 换哈希直接发 -> 单节点合并转发：%+v", vs)
				}
				reports := vo.reports()
				if !slices.Contains(reports, "p1:0") || !slices.Contains(reports, "p2:0") {
					t.Fatalf("第 2 级救回后原段与第 1 级均应报补救：%v", reports)
				}
				if left := countFilesUnder(t, root); len(left) != 0 {
					t.Fatalf("存在临时文件泄漏：%v", left)
				}
			})
		}
	})

	t.Run("两级均未确认送达才退文字版_文案准确且不报rescue", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "inst")
		vid := makeTempVideo(t, root, origBytes)
		var f *flow
		f = newFlow(t, func(_ int, p sentPart) echoReply {
			if p.videos > 0 {
				return unconfirmed(f.clock)
			}
			return ok("m-text")
		}, nil)
		vo := inspectOn(f)
		rep := f.deliver(nil, types.Part{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}})
		if !rep.delivered || !rep.fallback {
			t.Fatalf("应退文字版：%+v", rep)
		}
		sent := f.out.sent()
		if len(sent) != 4 || sent[3].videos != 0 {
			t.Fatalf("应发 4 帧（原发、换哈希、合并转发、文字版）：%+v", sent)
		}
		text := sent[3].text
		if strings.Contains(text, "拒收") || !strings.Contains(text, "视频可能没发出去：一直没等到 QQ 确认送达（试过直接发、换哈希直接重发、合并转发）") {
			t.Fatalf("未确认送达退文字文案不对：%q", text)
		}
		if len(vo.reports()) != 0 {
			t.Fatalf("退文字版不应报 rescue：%v", vo.reports())
		}
		if left := countFilesUnder(t, root); len(left) != 0 {
			t.Fatalf("存在临时文件泄漏：%v", left)
		}
	})

	t.Run("Caps禁止ForwardVideo或触发quirk时跳过第2级直接退文字", func(t *testing.T) {
		t.Parallel()
		for _, mode := range []string{"caps_off", "quirk_on"} {
			t.Run(mode, func(t *testing.T) {
				t.Parallel()
				root := filepath.Join(t.TempDir(), "inst")
				vid := makeTempVideo(t, root, origBytes)
				var f *flow
				f = newFlow(t, func(_ int, p sentPart) echoReply {
					if p.videos > 0 {
						return unconfirmed(f.clock)
					}
					return ok("m-text")
				}, nil)
				if mode == "caps_off" {
					f.r.p.opt.Expand.Caps = func(types.Conversation) types.Caps {
						return types.Caps{ForwardGroup: true, MediaGroup: types.MediaCaps{Video: true, ForwardVideo: false}}
					}
				} else {
					f.r.p.quirks.mark(quirkKey(g1, "video"), f.clock)
				}
				f.deliver(nil, types.Part{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}})
				sent := f.out.sent()
				if len(sent) != 3 || sent[1].kind != types.PartMessage || sent[2].videos != 0 {
					t.Fatalf("%s 应跳过合并转发（共 3 帧）：%+v", mode, sent)
				}
				if !strings.Contains(sent[2].text, "（试过直接发、换哈希直接重发）") {
					t.Fatalf("文案应只列实际试过的形式：%q", sent[2].text)
				}
				if left := countFilesUnder(t, root); len(left) != 0 {
					t.Fatalf("存在临时文件泄漏：%v", left)
				}
			})
		}
	})

	t.Run("明确被拒走完两级并在转发被拒时记quirk", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "inst")
		vid := makeTempVideo(t, root, origBytes)
		f := newFlow(t, func(_ int, p sentPart) echoReply {
			if p.videos > 0 {
				return rejected()
			}
			return ok("m-text")
		}, nil)
		f.deliver(nil, types.Part{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}})
		sent := f.out.sent()
		if len(sent) != 4 || !strings.Contains(sent[3].text, "视频没发出去：QQ 拒收了这个视频（直接发、换哈希直接重发、合并转发都被拒）") {
			t.Fatalf("明确被拒退文字文案不对：%d %+v", len(sent), sent)
		}
		if f.r.p.forwardVideoOn(true, g1) {
			t.Fatal("转发视频明确被拒应记录 6h quirk")
		}
	})

	t.Run("非标准MP4(末box size=0)不直接追加freeBox而走ffmpeg回退", func(t *testing.T) {
		t.Parallel()
		// 构造一个末 box size=0（延伸至 EOF）的样本，验证 validISOBMFFForAppend 返回 false
		dir := t.TempDir()
		badPath := filepath.Join(dir, "eofbox.mp4")
		var b bytes.Buffer
		ftyp := make([]byte, 16)
		binary.BigEndian.PutUint32(ftyp[0:4], 16)
		copy(ftyp[4:8], "ftyp")
		copy(ftyp[8:16], "isommp41")
		b.Write(ftyp)
		moov := make([]byte, 12)
		binary.BigEndian.PutUint32(moov[0:4], 12)
		copy(moov[4:8], "moov")
		b.Write(moov)
		mdatZero := make([]byte, 16)
		binary.BigEndian.PutUint32(mdatZero[0:4], 0) // size == 0: 延续至 EOF
		copy(mdatZero[4:8], "mdat")
		b.Write(mdatZero)
		if err := os.WriteFile(badPath, b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(badPath)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		st, _ := f.Stat()
		if validISOBMFFForAppend(f, st.Size()) {
			t.Fatal("末 box size==0 时严禁直接尾部追加 free box")
		}
		// 若本机有 ffmpeg，进一步验证真短片走 remuxMP4WithUniqueComment 换哈希且可播
		if _, err := exec.LookPath("ffmpeg"); err == nil {
			realSrc := filepath.Join(dir, "real.mp4")
			realDst := filepath.Join(dir, "remux.mp4")
			cmd := exec.Command("ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "color=c=green:s=64x64:r=10:d=0.2", "-c:v", "mpeg4", "-threads", "1", "-y", realSrc)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("生成测试短片失败：%v %s", err, out)
			}
			if err := remuxMP4WithUniqueComment(context.Background(), realSrc, realDst); err != nil {
				t.Fatalf("ffmpeg remux 回退失败：%v", err)
			}
			raw1, _ := os.ReadFile(realSrc)
			raw2, _ := os.ReadFile(realDst)
			if md5.Sum(raw1) == md5.Sum(raw2) {
				t.Fatal("ffmpeg remux 后文件 MD5 未变化")
			}
		}
	})
}

// deliverConv 允许指定群/私聊会话运行 deliver。
func (f *flow) deliverConv(conv types.Conversation, mut func(*config.LinkExpand), parts ...types.Part) sendReport {
	f.t.Helper()
	var res []*types.MediaResource
	for _, p := range parts {
		for _, s := range mediaSegs(p) {
			if s.Media != nil {
				res = append(res, s.Media)
			}
		}
	}
	snap := expandSettings(mut)()
	run := &expansionRun{source: channel.Stored{Character: "c1", Seq: 1, Inbound: types.Inbound{Conv: conv, PlatformID: "src1"}}, ctx: context.Background()}
	rep, err := f.r.p.deliver(run, retryInput{snapshot: snap, result: &linkreader.Result{Platform: "x", CleanURL: "https://x.com/paper/status/1"}}, parts, res)
	if err != nil {
		f.t.Fatalf("deliver: %v", err)
	}
	return rep
}

// rotateBody 多图并发旋转严格保持原顺序，并在任一图损坏时释放其余已旋图资源且返回错误。
func TestRotateBodyConcurrentPreservesOrderAndCleansUpOnError(t *testing.T) {
	t.Parallel()
	widths := []int{3, 5, 7, 9, 11, 13}
	body := make([]types.BodySegment, 0, len(widths)+1)
	body = append(body, types.BodySegment{Kind: types.BodyText, Text: "顺序标题"})
	for _, w := range widths {
		body = append(body, types.BodySegment{Kind: types.BodyImage, Media: picture(t, w)})
	}
	turned, err := rotateBody(body)
	if err != nil {
		t.Fatalf("并发旋转失败：%v", err)
	}
	if len(turned) != len(body) || turned[0].Kind != types.BodyText || turned[0].Text != "顺序标题" {
		t.Fatalf("文字段或长度错位：%+v", turned)
	}
	for i, w := range widths {
		seg := turned[i+1]
		if seg.Kind != types.BodyImage || seg.Media == nil || seg.Media.Width != w {
			t.Fatalf("第 %d 张图顺序错乱：got=%+v wantWidth=%d", i, seg.Media, w)
		}
		var raw []byte
		_ = seg.Media.Read(func(r io.Reader) error { var e error; raw, e = io.ReadAll(r); return e })
		im, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("第 %d 张输出解码失败：%v", i, err)
		}
		// 原图左上角 (0,0) 红点转 180° 后应在右下角 (w-1, 1)
		r, _, _, _ := im.At(w-1, 1).RGBA()
		if r == 0 {
			t.Fatalf("第 %d 张图未旋转 180°", i)
		}
	}

	// 错误路径：第 2 张图损坏，应返回错且不崩溃
	badBody := []types.BodySegment{
		{Kind: types.BodyImage, Media: picture(t, 4)},
		{Kind: types.BodyImage, Media: types.MemoryMedia("corrupt", "image/png", 2, 2, []byte{1, 2, 3})},
		{Kind: types.BodyImage, Media: picture(t, 6)},
	}
	if out, err := rotateBody(badBody); err == nil || out != nil {
		t.Fatalf("含坏图应返回错误：out=%v err=%v", out, err)
	}
}

// 协议端 Caps 声明 ForwardQuoteReply: false（SnowLuma）时，linkplugin 从源头直接走无引用转发，
// 不再每 6 小时白撞一次 forward_reply_unsupported；对照：Caps 声明 true 时照常发带引用转发。
func TestForwardQuoteReplyStrippedUpfrontWhenCapsFalse(t *testing.T) {
	t.Parallel()
	mk := func() types.Part {
		return types.Part{Kind: types.PartForward, Nodes: []types.ForwardNode{
			{Name: "被引", Body: []types.BodySegment{{Kind: types.BodyText, Text: "原推"}}},
			{Name: "引用", ReplyTo: 1, Body: []types.BodySegment{{Kind: types.BodyText, Text: "评论"}}},
		}}
	}

	fOff := newFlow(t, func(_ int, p sentPart) echoReply {
		if p.reply {
			t.Error("Caps.ForwardQuoteReply == false 时不应再提交带 ReplyTo 的转发")
		}
		return ok("m1")
	}, nil)
	fOff.r.p.opt.Expand.Caps = func(types.Conversation) types.Caps {
		return types.Caps{ForwardGroup: true, ForwardQuoteReply: false}
	}
	rep := fOff.deliver(nil, mk())
	if !rep.delivered || len(fOff.out.sent()) != 1 || fOff.out.sent()[0].reply {
		t.Fatalf("应首帧无引用一次成功：rep=%+v sent=%+v", rep, fOff.out.sent())
	}
	for _, ev := range fOff.sink.snapshot() {
		if ev.Kind == kindFwdReply {
			t.Fatalf("不应产生 forward_reply_unsupported 报错事件：%+v", ev)
		}
	}

	fOn := newFlow(t, func(_ int, _ sentPart) echoReply { return ok("m2") }, nil)
	fOn.r.p.opt.Expand.Caps = func(types.Conversation) types.Caps {
		return types.Caps{ForwardGroup: true, ForwardQuoteReply: true}
	}
	fOn.deliver(nil, mk())
	if s := fOn.out.sent(); len(s) != 1 || !s[0].reply {
		t.Fatalf("Caps.ForwardQuoteReply == true 时应保留 ReplyTo：%+v", s)
	}
}

type failingSubmitOut struct {
	err error
}

func (o failingSubmitOut) Submit(_ context.Context, _ string, _ types.Conversation, _ []types.Part, res []*types.MediaResource) (channel.Held, error) {
	for _, r := range res {
		_ = r.Release()
	}
	return channel.Held{}, o.err
}
func (failingSubmitOut) CancelPlan(string) {}

// runParts 因前段入队失败置 broken 或首组返回错提前退出时，必须释放后续未送出的 sendItem.res（避免泄漏本地视频文件句柄与临时目录）。
func TestRunPartsReleasesRemainingResourcesOnEarlyAbort(t *testing.T) {
	t.Parallel()
	t.Run("前段moded入队失败置broken时释放后段视频资源", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "inst")
		vid := makeTempVideo(t, root, syntheticMP4([]byte("video-tail-leak-check")))
		img := picture(t, 4)

		f := newFlow(t, nil, nil)
		f.r.p.opt.Expand.Outlet = failingSubmitOut{err: errors.New("outlet closed")}

		parts := []types.Part{
			{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyImage, Media: img}}},
			{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}},
		}
		snap := expandSettings(func(e *config.LinkExpand) {
			if e.Platforms == nil {
				e.Platforms = map[string]config.LinkPlatform{}
			}
			pl := e.Platforms["x"]
			pl.ImageMode = config.ImageModeRotate
			e.Platforms["x"] = pl
		})()
		run := &expansionRun{
			source: channel.Stored{Character: "c1", Seq: 1, Inbound: types.Inbound{Conv: g1, PlatformID: "src1"}},
			ctx:    context.Background(),
		}
		rep, err := f.r.p.deliver(run, retryInput{snapshot: snap, result: &linkreader.Result{Platform: "x", CleanURL: "https://x.com/paper/status/1"}}, parts, []*types.MediaResource{img, vid})
		if err != nil {
			t.Fatalf("moded 路径应置 broken 而非返回 error：%v", err)
		}
		if !rep.broken {
			t.Fatalf("应置 broken：%+v", rep)
		}
		if vid.Available() {
			t.Fatal("提前退出后后段视频资源仍未释放")
		}
		if left := countFilesUnder(t, root); len(left) != 0 {
			t.Fatalf("提前退出后不应残留视频临时文件：%v", left)
		}
	})

	t.Run("首组sendGroup返回错时释放后续未发送分组资源", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "inst")
		vid := makeTempVideo(t, root, syntheticMP4([]byte("video-second-group-leak")))
		img := picture(t, 4)

		f := newFlow(t, nil, nil)
		f.r.p.opt.Expand.Outlet = failingSubmitOut{err: errors.New("submit rejected")}

		parts := []types.Part{
			{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyText, Text: "首段文字"}}},
			{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyImage, Media: img}}},
			{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}},
		}
		snap := expandSettings(func(e *config.LinkExpand) {
			if e.Platforms == nil {
				e.Platforms = map[string]config.LinkPlatform{}
			}
			pl := e.Platforms["x"]
			pl.ImageMode = config.ImageModeRotate
			e.Platforms["x"] = pl
		})()
		run := &expansionRun{
			source: channel.Stored{Character: "c1", Seq: 1, Inbound: types.Inbound{Conv: g1, PlatformID: "src1"}},
			ctx:    context.Background(),
		}
		_, err := f.r.p.deliver(run, retryInput{snapshot: snap, result: &linkreader.Result{Platform: "x", CleanURL: "https://x.com/paper/status/1"}}, parts, []*types.MediaResource{img, vid})
		if err == nil {
			t.Fatal("首组入队失败应返回错误")
		}
		if img.Available() || vid.Available() {
			t.Fatalf("首组返回错误后剩余分组资源未释放：img=%v vid=%v", img.Available(), vid.Available())
		}
		if left := countFilesUnder(t, root); len(left) != 0 {
			t.Fatalf("首组返回错误后不应残留视频临时文件：%v", left)
		}
	})
}
