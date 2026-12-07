package approval

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func newApprovals(t *testing.T) *Approvals {
	t.Helper()
	return NewApprovals()
}

func card(id string) Request {
	return Request{ID: id, CharacterID: "c", Options: []string{"once", "deny"}, CreatedAt: 0, ExpiresAt: 600_000}
}

func approvalRecv[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(time.Minute):
		t.Fatalf("等%s超过一分钟", what)
		var zero T
		return zero
	}
}

func TestResolvedAfterRequest(t *testing.T) {
	a := newApprovals(t)
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	order := make(chan string, 2)
	a.Subscribe(func(req Request) {
		close(entered)
		<-release
		order <- fmt.Sprintf("request:%d", req.Version)
	}, func(req Request, d Decision) {
		order <- fmt.Sprintf("resolved:%s:%d", d.Kind, req.Version)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	asked := make(chan Decision, 1)
	go func() { asked <- a.Ask(ctx, card("x")) }()
	approvalRecv(t, entered, "请求通知进入")
	cancel()
	if d := approvalRecv(t, asked, "通知卡住时取消"); d.Kind != "cancelled" {
		t.Fatalf("应该是取消，得到 %s", d.Kind)
	}
	select {
	case got := <-order:
		t.Fatalf("请求尚未完成却先收到 %s", got)
	default:
	}
	release <- struct{}{}
	if first, second := approvalRecv(t, order, "请求副作用"), approvalRecv(t, order, "结局副作用"); first != "request:1" || second != "resolved:cancelled:2" {
		t.Fatalf("通知顺序或版本错：%s → %s", first, second)
	}
}

func TestDecideOnceAndDeny(t *testing.T) {
	for _, tc := range []struct {
		choice   string
		reason   string
		wantKind string
	}{
		{"once", "", "approved"},
		{"deny", "  先别改  ", "denied"},
	} {
		t.Run(tc.choice, func(t *testing.T) {
			a := newApprovals(t)
			requests := make(chan Request, 1)
			a.Subscribe(func(r Request) { requests <- r }, nil)
			asked := make(chan Decision, 1)
			go func() { asked <- a.Ask(context.Background(), card("k-"+tc.choice)) }()
			req := approvalRecv(t, requests, "确认卡")
			ok, err := a.Decide(req.ID, tc.choice, tc.reason)
			if err != nil || !ok {
				t.Fatalf("Decide 失败：ok=%v err=%v", ok, err)
			}
			d := approvalRecv(t, asked, "确认结局")
			if d.Kind != tc.wantKind {
				t.Fatalf("结局 = %+v，要 %s", d, tc.wantKind)
			}
			if tc.choice == "deny" && d.Reason != "先别改" {
				t.Fatalf("拒绝原因没修剪：%q", d.Reason)
			}
			if ok, err := a.Decide(req.ID, "once", ""); err != nil || ok {
				t.Fatalf("重复回答应返回 false：ok=%v err=%v", ok, err)
			}
		})
	}
	a := newApprovals(t)
	if _, err := a.Decide("missing", "always", ""); err == nil {
		t.Fatal("不支持的选择应报错")
	}
}

func TestApprovalDrainWaitsForWrites(t *testing.T) {
	for _, phase := range []string{"request", "resolved"} {
		t.Run(phase, func(t *testing.T) {
			a := newApprovals(t)
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			defer unblock()
			var writes int
			a.Persist = func(_ Request, d *Decision) error {
				if (phase == "request" && d == nil) || (phase == "resolved" && d != nil) {
					close(entered)
					<-release
				}
				writes++
				return nil
			}
			requests := make(chan Request, 1)
			a.Subscribe(func(r Request) { requests <- r }, nil)
			asked := make(chan Decision, 1)
			go func() { asked <- a.Ask(context.Background(), card("drain")) }()
			if phase != "request" {
				approvalRecv(t, requests, "待收尾卡片")
				a.Decide("drain", "once", "")
			}
			approvalRecv(t, entered, "写入卡住")
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			defer cancel()
			if n, err := a.Drain(ctx); n != 1 || !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("截止时应报 1 张未收尾，实际 %d %v", n, err)
			}
			if d := a.Ask(context.Background(), card("after-close")); d.Kind != "cancelled" || d.Reason != "审批已经关闭" {
				t.Fatalf("关掉后不能接新审批：%+v", d)
			}
			finishCtx, stopFinish := context.WithTimeout(context.Background(), time.Second)
			defer stopFinish()
			drained := make(chan error, 1)
			go func() {
				n, err := a.Drain(finishCtx)
				if n != 0 {
					err = errors.New("收尾后仍有卡片")
				}
				drained <- err
			}()
			unblock()
			if err := approvalRecv(t, drained, "写成后 Drain 返回"); err != nil {
				t.Fatal(err)
			}
			approvalRecv(t, asked, "审批调用退出")
			if writes != 2 {
				t.Fatalf("收尾必须完成等待和结局两次持久化，实际 %d", writes)
			}
		})
	}
}
