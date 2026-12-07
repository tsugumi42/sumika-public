package snowluma

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"sumika-native/internal/channel/fake"
	"sumika-native/internal/channel/types"
)

func sparseVideoMedia(t *testing.T, size int64) *types.MediaResource {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.mp4")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		f.Close()
		t.Fatal(err)
	}
	m, err := types.FileMedia("vid", "video/mp4", f, func() error { return os.RemoveAll(dir) })
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Release() })
	return m
}

// 独立视频消息按真实文件字节计算 UploadAllowance 并覆盖 SnowLuma 15s 包超时下限（20s~120s）；
// 合并转发内视频保持 10s，不拖慢 ADR-360/A6 探测与不支持退回路径。
func TestStandaloneVideoCallTimeoutCovers15sAndGrowsWithFileSize(t *testing.T) {
	t.Run("小独立视频覆盖15s下限到20s", func(t *testing.T) {
		a, clk, c, _, sid := reviewAdapter()
		a.markReady(sid)
		started := make(chan struct{})
		c.write = func(context.Context, []byte) error { close(started); return nil }
		vid := sparseVideoMedia(t, 128<<10)
		done := make(chan types.Receipt, 1)
		go func() {
			r, err := a.Send(context.Background(), sendAccount, types.Part{
				ID: "p:0", Kind: types.PartMessage, Conv: groupConv(),
				Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}},
			})
			if err != nil {
				t.Errorf("Send err: %v", err)
			}
			done <- r
		}()
		<-started
		clk.WaitTimer(t, types.VideoCallFloor)
		clk.Advance(15*time.Second + time.Second) // 16s：旧 10s 和 SnowLuma 15s 都已过，仍不能超时
		select {
		case r := <-done:
			t.Fatalf("16s 不该超时：%v", r)
		case <-time.After(30 * time.Millisecond):
		}
		clk.Advance(types.VideoCallFloor - 16*time.Second)
		r := <-done
		if r.Status != types.ReceiptUnknown || r.Err != types.NoReplyErr {
			t.Fatalf("20s 到点应为无回包未知：%+v", r)
		}
	})

	t.Run("38MiB大视频按真实文件字节放宽并成功收回包", func(t *testing.T) {
		a, clk, c, _, sid := reviewAdapter()
		a.markReady(sid)
		vid := sparseVideoMedia(t, 38<<20)
		type sentFrame struct {
			echo     string
			frameLen int
		}
		sentCh := make(chan sentFrame, 1)
		c.write = func(_ context.Context, b []byte) error {
			sentCh <- sentFrame{echo: parseAction(b).Echo, frameLen: len(b)}
			return nil
		}
		done := make(chan types.Receipt, 1)
		go func() {
			r, err := a.Send(context.Background(), sendAccount, types.Part{
				ID: "p:0", Kind: types.PartMessage, Conv: groupConv(),
				Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}},
			})
			if err != nil {
				t.Errorf("Send err: %v", err)
			}
			done <- r
		}()
		sent := <-sentCh
		wantLimit := types.VideoCallFloor + types.UploadAllowance(int64(sent.frameLen)+vid.Size)
		clk.WaitTimer(t, wantLimit)
		clk.Advance(60 * time.Second) // 60s：远超 10s 旧上限，但小于 ~95.5s
		select {
		case r := <-done:
			t.Fatalf("38MiB 视频在 60s 不该超时：%+v", r)
		case <-time.After(30 * time.Millisecond):
		}
		a.takeReply(withEcho(`{"status":"ok","retcode":0,"data":{"message_id":-77001}}`, sent.echo))
		r := <-done
		if r.Status != types.ReceiptConfirmed || r.PlatformID != "-77001" {
			t.Fatalf("慢上传回包到达应确认：%+v", r)
		}
	})

	t.Run("100MiB超大视频封顶在120s", func(t *testing.T) {
		a, clk, c, _, sid := reviewAdapter()
		a.markReady(sid)
		vid := sparseVideoMedia(t, 100<<20)
		started := make(chan struct{})
		c.write = func(context.Context, []byte) error { close(started); return nil }
		done := make(chan types.Receipt, 1)
		go func() {
			r, _ := a.Send(context.Background(), sendAccount, types.Part{
				ID: "p:0", Kind: types.PartMessage, Conv: privateConv(),
				Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}},
			})
			done <- r
		}()
		<-started
		clk.WaitTimer(t, types.MaxVideoCallTimeout)
		clk.Advance(types.MaxVideoCallTimeout)
		r := <-done
		if r.Status != types.ReceiptUnknown || r.Err != types.NoReplyErr {
			t.Fatalf("120s 封顶到点应为无回包未知：%+v", r)
		}
	})

	t.Run("合并转发内视频不放大保持10s不拖慢ADR-360退路", func(t *testing.T) {
		a, clk, c, _, sid := reviewAdapter()
		a.markReady(sid)
		vid := sparseVideoMedia(t, 38<<20)
		started := make(chan struct{})
		c.write = func(context.Context, []byte) error { close(started); return nil }
		done := make(chan types.Receipt, 1)
		go func() {
			r, _ := a.Send(context.Background(), sendAccount, types.Part{
				ID: "p:0", Kind: types.PartForward, Conv: groupConv(),
				Nodes: []types.ForwardNode{{Name: "作者", Body: []types.BodySegment{{Kind: types.BodyVideo, Media: vid}}}},
			})
			done <- r
		}()
		<-started
		clk.WaitTimer(t, callTimeout)
		clk.Advance(callTimeout)
		r := <-done
		if r.Status != types.ReceiptUnknown || r.Err != types.NoReplyErr {
			t.Fatalf("转发内视频应保持 10s 超时：%+v", r)
		}
	})
}

// 对齐 SnowLuma 真实源码错误词表：未确认送达、能力缺失、内容拒绝与瞬时失败必须各自归类准确。
func TestClassifyReplySnowLumaRealWordings(t *testing.T) {
	cases := []struct {
		name   string
		msg    string
		status string
		err    string
	}{
		{"未确认送达-标准", "group message delivery was not confirmed: QQ returned no message receipt; check the conversation before retrying", types.ReceiptUnknown, types.UnconfirmedErr},
		{"未确认送达-简写", "group message delivery unconfirmed: result=0 sequence=null responseBytes=18", types.ReceiptUnknown, types.UnconfirmedErr},
		{"未确认送达-15s超时", "send reply 42 timed out after 15000 ms", types.ReceiptUnknown, types.UnconfirmedErr},
		{"未确认送达-无delivery", "send_tuwen_ark response has no delivery result", types.ReceiptUnknown, types.UnconfirmedErr},
		{"能力缺失-视频单段", `message element "video" must be the only segment in a message`, types.ReceiptFailed, types.RejectedErr + "：不支持这类消息"},
		{"能力缺失-视频多段", `message element "video" may appear only once in a message`, types.ReceiptFailed, types.RejectedErr + "：不支持这类消息"},
		{"能力缺失-转发文件", "forward of file segment is not supported", types.ReceiptFailed, types.RejectedErr + "：不支持这类消息"},
		{"能力缺失-私聊回应", "emoji reactions are not supported on private messages", types.ReceiptFailed, types.RejectedErr + "：不支持这类消息"},
		{"能力缺失-仅私聊戳", `message element "poke" can only be sent in a direct private chat`, types.ReceiptFailed, types.RejectedErr + "：不支持这类消息"},
		{"拒绝-体积超限", "stage source too large: 120000000 > 100000000", types.ReceiptFailed, types.RejectedErr},
		{"拒绝-视频格式", "invalid video container header", types.ReceiptFailed, types.RejectedErr},
		{"拒绝-单图格式不支持", "image format not supported by decoder", types.ReceiptFailed, types.RejectedErr},
		{"瞬时失败-无词", "send failed", types.ReceiptFailed, transientErr},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			frame := []byte(`{"status":"failed","retcode":100,"message":` + `"` + strings.ReplaceAll(c.msg, `"`, `\"`) + `"` + `}`)
			r := classifyReply("p:0", types.PartMessage, frame, time.Unix(1, 0))
			if r.Status != c.status || r.Err != c.err {
				t.Fatalf("%q => %+v, want status=%s err=%q", c.msg, r, c.status, c.err)
			}
		})
	}
}

// Send 因 context.Canceled（如回声先到提前取消等待）结束时，echo 登记进短 TTL 静默表：
// 窗口内首个正常 OK 回包静默忽略不刷 WARN、不走 lateHook；非 OK、二次重复、过期、未知 echo 及断线后仍照旧报 WARN。
func TestCanceledSendSuppressesLateOKReplyWithoutWarn(t *testing.T) {
	newAdapter := func() (*Adapter, *fake.Clock, *sync.Mutex, *[]string, *lateSink, *reviewConn, *live) {
		a, clk, c, l, sid := reviewAdapter()
		a.markReady(sid)
		var mu sync.Mutex
		var warns []string
		a.cfg.Warnf = func(format string, args ...any) {
			mu.Lock()
			warns = append(warns, format)
			mu.Unlock()
		}
		sink := newLateSink()
		a.OnLateReceipt(sink.add)
		return a, clk, &mu, &warns, sink, c, l
	}
	warnCount := func(mu *sync.Mutex, warns *[]string) int {
		mu.Lock()
		defer mu.Unlock()
		return len(*warns)
	}
	sendAndCancel := func(t *testing.T, a *Adapter, c *reviewConn) string {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		echoCh := make(chan string, 1)
		c.write = func(_ context.Context, b []byte) error {
			echoCh <- parseAction(b).Echo
			return nil
		}
		done := make(chan types.Receipt, 1)
		go func() {
			r, _ := a.Send(ctx, sendAccount, types.Part{ID: "p:0", Kind: types.PartMessage, Conv: groupConv(), Body: types.TextBody(sendText)})
			done <- r
		}()
		echo := <-echoCh
		cancel()
		r := <-done
		if r.Status != types.ReceiptUnknown || r.Err != "取消了等待" {
			t.Fatalf("取消等待回执不对：%+v", r)
		}
		return echo
	}

	t.Run("窗口内正常OK回包静默忽略且只消费一次", func(t *testing.T) {
		a, _, mu, warns, sink, c, _ := newAdapter()
		echo := sendAndCancel(t, a, c)
		a.takeReply(withEcho(`{"status":"ok","retcode":0,"data":{"message_id":-88001}}`, echo))
		if warnCount(mu, warns) != 0 || len(sink.snapshot()) != 0 {
			t.Fatalf("取消后首个正常 OK 回包不应刷 WARN 或进 lateHook：warns=%v late=%v", *warns, sink.snapshot())
		}
		// 同一 echo 第二次再来：已经消费过，应按对不上报 WARN
		a.takeReply(withEcho(`{"status":"ok","retcode":0,"data":{"message_id":-88001}}`, echo))
		if warnCount(mu, warns) != 1 {
			t.Fatalf("同一 echo 二次回包应报 WARN：warns=%v", *warns)
		}
	})

	t.Run("非OK回包不静默仍报WARN", func(t *testing.T) {
		a, _, mu, warns, _, c, _ := newAdapter()
		echo := sendAndCancel(t, a, c)
		a.takeReply(withEcho(`{"status":"failed","retcode":100,"msg":"send failed"}`, echo))
		if warnCount(mu, warns) != 1 {
			t.Fatalf("取消后到达的 failed 回包不应静默：warns=%v", *warns)
		}
	})

	t.Run("超过短TTL后不再静默", func(t *testing.T) {
		a, clk, mu, warns, _, c, _ := newAdapter()
		echo := sendAndCancel(t, a, c)
		clk.Advance(canceledReplyWindow)
		a.takeReply(withEcho(`{"status":"ok","retcode":0,"data":{"message_id":-88002}}`, echo))
		if warnCount(mu, warns) != 1 {
			t.Fatalf("超过短 TTL 后回包应照旧报 WARN：warns=%v", *warns)
		}
	})

	t.Run("未知echo与断线后清空均照旧报WARN", func(t *testing.T) {
		a, _, mu, warns, _, c, l := newAdapter()
		a.takeReply([]byte(`{"echo":"s99999","status":"ok","retcode":0,"data":{"message_id":-88003}}`))
		if warnCount(mu, warns) != 1 {
			t.Fatalf("未登记 echo 应报 WARN：warns=%v", *warns)
		}
		echo := sendAndCancel(t, a, c)
		a.detach(l)
		a.takeReply(withEcho(`{"status":"ok","retcode":0,"data":{"message_id":-88004}}`, echo))
		if warnCount(mu, warns) != 2 {
			t.Fatalf("断线清空静默表后应报 WARN：warns=%v", *warns)
		}
	})
}
