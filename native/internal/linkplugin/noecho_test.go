package linkplugin

import (
	"strings"
	"testing"
)

// 没确认送达、等满了也没回声的图：照旧走阶梯（转 180° 重发、再退文字版），但它不是“被拒”——
// 运行页记“没确认送达”，文字版不写“拒收”，按图的结论只记“没等到确认”、不记“被拒”。
// 2026-11-30～12-04 日志：24 次没回声全被记成“直接发：被拒”，群里的文字版写“QQ 拒收了这张图”，其中 4 次原图后来到了。
// 改坏检查：把 echo.go confirm 里的 CategoryNoEcho 改回 CategoryRejected，这条红。
func TestNoEchoIsNotRejected(t *testing.T) {
	t.Parallel()
	pic := picture(t, 2)
	var f *flow
	f = newFlow(t, func(n int, p sentPart) echoReply {
		if len(p.images) > 0 {
			return unconfirmed(f.clock)
		}
		return okSent("mt", f.clock)
	}, nil)
	c := f.capture()
	f.deliver(nil, textAndPics("编的正文", pic))
	s := f.out.sent()
	if len(s) != 3 || len(s[1].images) != 1 || len(s[2].images) != 0 {
		t.Fatalf("先决条件：原图、转 180° 的图、文字版：%+v", s)
	}
	if strings.Contains(s[2].text, "拒收") || strings.Contains(s[2].text, "被拒") {
		t.Fatalf("没回声不是被拒，文字版不该写拒收：%q", s[2].text)
	}
	if !strings.Contains(s[2].text, "一直没等到 QQ 确认送达（试过直接发、转 180° 直接发）") {
		t.Fatalf("文字版写明没等到确认、试过哪几种：%q", s[2].text)
	}
	if c.has("被拒") || !c.has("直接发：没确认送达") || !c.has("转 180° 直接发：没确认送达") {
		t.Fatalf("运行页记“没确认送达”，不记“被拒”：%q", c.logs)
	}
	bad, quiet, _ := f.r.p.verdicts.get(g1.String()+"|"+partKey(textAndPics("编的正文", picture(t, 2))), f.clock)
	if bad[formDirect] || bad[formRotated] || !quiet[formDirect] || !quiet[formRotated] {
		t.Fatalf("按图的结论只记没等到确认、不记被拒：bad=%v quiet=%v", bad, quiet)
	}
}

// 同一张图两次都没等到确认：第二次跳过原样、从转 180° 起步（省一次多半白发的提交），但转 180° 照试，不直接退文字版。
// 旧代码把两级都记成“被拒”，第二次一级都不试就退文字版（2026-12-03 23:58 日志：“之前被这个场合明确拒收过”→“跳过这一级”→ 文字版）。
// 改坏检查：rungs 里把 quiet 也当成跳过，这条红（第二次只发文字版）。
func TestNoEchoTwiceStillTriesRotated(t *testing.T) {
	t.Parallel()
	pic := picture(t, 2)
	var f *flow
	f = newFlow(t, func(n int, p sentPart) echoReply {
		if len(p.images) > 0 {
			return unconfirmed(f.clock)
		}
		return okSent("mt", f.clock)
	}, nil)
	f.deliver(nil, textAndPics("编的正文", pic))
	c := f.capture()
	f.deliver(nil, textAndPics("编的正文", picture(t, 2))) // 同一张图（内容一样）；资源发完就释放了，再造一份
	s := f.out.sent()
	if len(s) != 5 {
		t.Fatalf("第一次 3 帧（原图、转图、文字版），第二次 2 帧（转图、文字版）：%d 帧 %+v", len(s), s)
	}
	if len(s[3].images) != 1 || s[3].images[0] != s[1].images[0] || len(s[4].images) != 0 {
		t.Fatalf("第二次从转 180° 起步，再退文字版：%+v", s[3:])
	}
	if !f.r.logged("没等到确认，这次直接换形式起步") || f.r.logged("明确拒收") || f.r.logged("被拒收过，跳过这一级") {
		t.Fatalf("第二次的日志写“没等到确认”，不写“明确拒收”“跳过这一级”")
	}
	if c.has("被拒") {
		t.Fatalf("运行页不记“被拒”：%q", c.logs)
	}
}

// 对照：明确被拒的形式照旧 6 小时内跳过（第二次原样和转图都不试，直接文字版）。
func TestRejectedTwiceSkipsBothRungs(t *testing.T) {
	t.Parallel()
	pic := picture(t, 2)
	f := newFlow(t, func(n int, p sentPart) echoReply {
		if len(p.images) > 0 {
			return rejected()
		}
		return ok("mt")
	}, nil)
	f.deliver(nil, textAndPics("编的正文", pic))
	f.deliver(nil, textAndPics("编的正文", picture(t, 2)))
	s := f.out.sent()
	if len(s) != 4 || len(s[3].images) != 0 {
		t.Fatalf("第一次原图、转图、文字版，第二次只发文字版：%d 帧 %+v", len(s), s)
	}
}
