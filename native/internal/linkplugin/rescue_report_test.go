package linkplugin

import (
	"fmt"
	"slices"
	"sync"
	"testing"
)

// rescueSpy 是能收补救报告的假出口：其余照 scriptOut，Rescued 记下“计划号:段号”
type rescueSpy struct {
	*scriptOut
	mu  sync.Mutex
	got []string
}

func (s *rescueSpy) Rescued(planID string, idx int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, fmt.Sprintf("%s:%d", planID, idx))
}

func (s *rescueSpy) reports() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.got...)
}

func spyOn(f *flow) *rescueSpy {
	spy := &rescueSpy{scriptOut: f.out}
	f.r.p.opt.Expand.Outlet = spy
	return spy
}

// 原段没确认、等不到回声，按没送到换形式（转 180°）重发确认了：告诉出口原段补救上了（自检 S3 不算它）
func TestRescueReportedWhenFormChangeSucceeds(t *testing.T) {
	t.Parallel()
	var f *flow
	f = newFlow(t, func(n int, _ sentPart) echoReply {
		if n == 1 {
			return unconfirmed(f.clock)
		}
		return ok("m2")
	}, nil)
	spy := spyOn(f)
	f.deliver(nil, textAndPics("编的正文", picture(t, 2)))
	if s := f.out.sent(); len(s) != 2 {
		t.Fatalf("应原样一次、转图一次：%+v", s)
	}
	if got := spy.reports(); !slices.Contains(got, "p1:0") {
		t.Fatalf("换形式发成了，原段 p1:0 应报补救：%v", got)
	}
}

// 原段没确认、回声在等的时间里到了：当场报补救（出口认领时已经划过，再报一遍只算一次）
func TestRescueReportedWhenEchoArrives(t *testing.T) {
	t.Parallel()
	var f *flow
	f = newFlow(t, func(int, sentPart) echoReply { return echoed(f.clock, "m1", false) }, nil)
	spy := spyOn(f)
	f.deliver(nil, textAndPics("编的正文", picture(t, 2)))
	if got := spy.reports(); !slices.Contains(got, "p1:0") {
		t.Fatalf("回声到了应报补救：%v", got)
	}
}

// 反例：原段等不到回声，转图也被拒，最后退成文字版——原段没补救上，不报（自检照数）
func TestNoRescueWhenFallsBackToText(t *testing.T) {
	t.Parallel()
	var f *flow
	f = newFlow(t, func(n int, p sentPart) echoReply {
		switch {
		case n == 1:
			return unconfirmed(f.clock)
		case len(p.images) > 0:
			return rejected()
		}
		return ok("mt")
	}, nil)
	spy := spyOn(f)
	f.deliver(nil, textAndPics("编的正文", picture(t, 2)))
	s := f.out.sent()
	if len(s) < 3 || len(s[len(s)-1].images) != 0 {
		t.Fatalf("应原样、转图都没成，最后发文字版：%+v", s)
	}
	if got := spy.reports(); slices.Contains(got, "p1:0") {
		t.Fatalf("退成文字版不算补救上，不该报 p1:0：%v", got)
	}
}

// 反例：原段等不到回声，换形式那一级结果也不明——不报
func TestNoRescueWhenFormChangeUnsure(t *testing.T) {
	t.Parallel()
	var f *flow
	f = newFlow(t, func(n int, _ sentPart) echoReply {
		if n == 1 {
			return unconfirmed(f.clock)
		}
		return echoReply{out: PartOutcome{State: OutcomeUnknown}} // 结果不明、不等回声
	}, nil)
	spy := spyOn(f)
	f.deliver(nil, textAndPics("编的正文", picture(t, 2)))
	if got := spy.reports(); len(got) != 0 {
		t.Fatalf("换形式结果不明不算补救上：%v", got)
	}
}
