package selfcheck_test

import (
	"context"
	"testing"

	"sumika-native/internal/selfcheck"
)

// S3：当天无回执次数到阈值才 bad，阈值以下是 ok（偶发的一两次是正常）
func TestS3ReceiptUnknown(t *testing.T) {
	th := selfcheck.DefaultThresholds()
	th.ReceiptUnknownPerDay = 3
	c := findCheck(t, "outlet.receipt_unknown", th)
	live := selfcheck.NewCounters()
	for i := 1; i <= 4; i++ {
		live.Add(selfcheck.OutletReceiptUnknown)
		r := c.Eval(context.Background(), envAt(t0, live))
		want := selfcheck.Ok
		if i >= 3 {
			want = selfcheck.Bad
		}
		if r.State != want || r.Value != int64(i) || r.Threshold != 3 {
			t.Fatalf("第 %d 次：%+v，想要 %s", i, r, want)
		}
	}
}

// S3 数的是“结果未知 − 补救上的”：补救上的不算进阈值；补救比未知多（跨零点昨天的未知今天才补上）按 0 算
func TestS3ReceiptUnknownMinusRescued(t *testing.T) {
	th := selfcheck.DefaultThresholds()
	th.ReceiptUnknownPerDay = 3
	c := findCheck(t, "outlet.receipt_unknown", th)
	live := selfcheck.NewCounters()
	live.Add(selfcheck.OutletReceiptRescued)
	if r := c.Eval(context.Background(), envAt(t0, live)); r.Value != 0 || r.State != selfcheck.Ok {
		t.Fatalf("只有补救、没有未知：%+v", r)
	}
	for range 4 {
		live.Add(selfcheck.OutletReceiptUnknown)
	}
	live.Add(selfcheck.OutletReceiptRescued)
	if r := c.Eval(context.Background(), envAt(t0, live)); r.Value != 2 || r.State != selfcheck.Ok {
		t.Fatalf("4 次未知、2 次补救上：剩 2，阈值 3 以下：%+v", r)
	}
	live.Add(selfcheck.OutletReceiptUnknown)
	if r := c.Eval(context.Background(), envAt(t0, live)); r.Value != 3 || r.State != selfcheck.Bad {
		t.Fatalf("没补救的到 3 次照样报：%+v", r)
	}
}
