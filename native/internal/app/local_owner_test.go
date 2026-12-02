package app

// 本地写锁（go/local.lock）行为：
//   - receive 阶段同时持有 backend.lock 和 local.lock；
//   - local.lock 已被其他进程持有时拒绝启动并释放 backend.lock；
//   - archive 只读不持有也不新建 local.lock。

import (
	"context"
	"errors"
	"testing"

	"sumika-native/internal/datalock"
	"sumika-native/internal/llm/llmtest"
	"sumika-native/internal/paths"
	"sumika-native/internal/store"
)

func localStoreOf(t *testing.T, a *App) *store.Store {
	t.Helper()
	st, ok := a.set.Platform("local")
	if !ok {
		t.Fatal("没有 local 库")
	}
	return st
}

func mustPaths(t *testing.T, data string) paths.Paths {
	t.Helper()
	p, err := paths.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// receive 模式：两把锁都拿，local.db 可写，本地组件正常装配。
func TestGoModeKeepsBothLocksAndWrites(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	a, _ := localDesktop(t, e, llmtest.Script{Reply: llmtest.Text("好")})
	if _, err := datalock.LockData(e.data); !errors.Is(err, datalock.ErrDataInUse) {
		t.Fatalf("backend.lock 该被占：%v", err)
	}
	if _, err := datalock.LockLocal(e.data); !errors.Is(err, datalock.ErrLocalInUse) {
		t.Fatalf("receive 模式该占着 local.lock：%v", err)
	}
	if localStoreOf(t, a).ReadOnly() {
		t.Fatal("local.db 该可写")
	}
	if a.goals == nil || a.loops == nil || a.reminders == nil || a.groups == nil || a.whisper == nil {
		t.Fatal("receive 模式照旧装目标、定期任务、提醒、本地群聊、悄悄话")
	}
}

// local.lock 已被占用时拒绝启动并报 ErrLocalInUse，同时释放 backend.lock。
func TestGoModeRefusesWhenLocalLockHeld(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	held, err := datalock.LockLocal(e.data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Close() })
	_, err = Open(context.Background(), e.options())
	if !errors.Is(err, datalock.ErrLocalInUse) {
		t.Fatalf("local.lock 被占该拒绝启动并报 ErrLocalInUse：%v", err)
	}
	l, err := datalock.LockData(e.data)
	if err != nil {
		t.Fatalf("启动失败后 backend.lock 该放掉：%v", err)
	}
	_ = l.Close()
}

// archive 只读：不拿也不建 local.lock（之后切到 receive 才拿）。
func TestGoModeArchiveDoesNotTouchLocalLock(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	set, err := store.OpenGoWith(mustPaths(t, e.data), store.DefaultRegistry)
	if err != nil {
		t.Fatal(err)
	}
	_ = set.Close()
	opt := e.options()
	opt.Mode, opt.Account = Archive, ""
	a, err := Open(context.Background(), opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	l, err := datalock.LockLocal(e.data)
	if err != nil {
		t.Fatalf("archive 不该占 local.lock：%v", err)
	}
	_ = l.Close()
}
