package main

import (
	"context"
	"slices"
	"testing"

	"github.com/egoist/mygo"

	"sumika-native/internal/api"
	backend "sumika-native/internal/app"
)

func TestShellKeepRunningLifecycle(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a := &app{ctx: ctx, cancel: cancel, keys: map[string]api.ConversationKey{}}
	sh := newShell(a, backend.Options{}, false)
	var held, acquires, releases int
	var gotReason string
	sh.keepRunning = func(reason string) func() {
		acquires++
		held++
		gotReason = reason
		return func() {
			releases++
			held--
		}
	}
	sh.quitApp = func() {}
	a.postFn = func(fn func()) { fn() }

	// 只看历史阶段不申请 KeepRunning
	sh.applyHost(hostState{Phase: phaseArchive, Mode: backend.Archive})
	if held != 0 || acquires != 0 {
		t.Fatalf("archive 阶段不应持有 KeepRunning：held=%d acquires=%d", held, acquires)
	}

	// 进入接收中：申请一次
	sh.applyHost(hostState{Phase: phaseReceiving, Mode: backend.Receive})
	if held != 1 || acquires != 1 || gotReason == "" {
		t.Fatalf("receiving 阶段应持有 1 份 KeepRunning：held=%d acquires=%d reason=%q", held, acquires, gotReason)
	}

	// 同态重复发布或切到本地活跃态不重复申请
	sh.applyHost(hostState{Phase: phaseReceiving, Mode: backend.Receive})
	sh.applyHost(hostState{Phase: phaseLocal, Mode: backend.Receive})
	if held != 1 || acquires != 1 {
		t.Fatalf("活跃态间切换不应重复申请 KeepRunning：held=%d acquires=%d", held, acquires)
	}

	// 停止接收回到只看历史：释放
	sh.applyHost(hostState{Phase: phaseArchive, Mode: backend.Archive})
	if held != 0 || releases != 1 {
		t.Fatalf("回到 archive 后应释放 KeepRunning：held=%d releases=%d", held, releases)
	}

	// 再次进入接收中，走退出（beforeQuit + willQuit）：只释放一次
	sh.applyHost(hostState{Phase: phaseReceiving, Mode: backend.Receive})
	if held != 1 || acquires != 2 {
		t.Fatalf("重新进入 receiving 应再次申请：held=%d acquires=%d", held, acquires)
	}
	sh.beforeQuit(&mygo.QuitEvent{})
	sh.willQuit()
	if held != 0 || releases != 2 {
		t.Fatalf("退出后应干净释放 KeepRunning：held=%d releases=%d", held, releases)
	}

	// 演示模式永不申请 KeepRunning
	demoApp := &app{keys: map[string]api.ConversationKey{}}
	demoSh := newShell(demoApp, backend.Options{}, true)
	demoAcquires := 0
	demoSh.keepRunning = func(string) func() {
		demoAcquires++
		return func() {}
	}
	demoSh.applyHost(hostState{Phase: phaseReceiving, Mode: backend.Receive})
	demoSh.applyHost(hostState{Phase: phaseLocal, Mode: backend.Receive})
	if demoAcquires != 0 {
		t.Fatalf("demo 模式不应申请 KeepRunning，得到 %d 次", demoAcquires)
	}
}

func TestTaskbarUnreadBadgeSync(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a := &app{ctx: ctx, cancel: cancel, keys: map[string]api.ConversationKey{}}
	sh := newShell(a, backend.Options{}, false)
	var got []int
	sh.setBadgeCount = func(n int) { got = append(got, n) }
	sh.quitApp = func() {}
	a.postFn = func(fn func()) { fn() }

	ov := func(items ...api.ConversationView) api.Result[api.Overview] {
		return api.Result[api.Overview]{
			Value: api.Overview{
				Conversations: api.List[api.ConversationView]{Items: items},
			},
		}
	}
	// 本地私聊(2) + 本地群聊(1) + QQ 群(4) + 负数未读(-3 按 0 计) = 7
	a.applyOverview(a.srcGen, ov(
		api.ConversationView{Key: api.ConversationKey{Platform: "local", Scene: "private", Conversation: "local:r1"}, Unread: 2},
		api.ConversationView{Key: api.ConversationKey{Platform: "local", Scene: "group", Conversation: "home:g1"}, Unread: 1},
		api.ConversationView{Key: api.ConversationKey{Platform: "qq", Scene: "group", Conversation: "qq:group:100"}, Unread: 4},
		api.ConversationView{Key: api.ConversationKey{Platform: "qq", Scene: "private", Conversation: "qq:private:1:2"}, Unread: -3},
	))
	// 相同未读总数再刷一次不重复调系统接口
	a.applyOverview(a.srcGen, ov(
		api.ConversationView{Key: api.ConversationKey{Platform: "qq", Scene: "group", Conversation: "qq:group:100"}, Unread: 7},
	))
	// 全部已读时清零
	a.applyOverview(a.srcGen, ov(
		api.ConversationView{Key: api.ConversationKey{Platform: "qq", Scene: "group", Conversation: "qq:group:100"}, Unread: 0},
	))
	// 再有未读然后退出：退出时必须清零
	a.applyOverview(a.srcGen, ov(
		api.ConversationView{Key: api.ConversationKey{Platform: "qq", Scene: "group", Conversation: "qq:group:100"}, Unread: 3},
	))
	sh.beforeQuit(&mygo.QuitEvent{})
	sh.willQuit()

	want := []int{7, 0, 3, 0}
	if !slices.Equal(got, want) {
		t.Fatalf("任务栏角标同步序列 = %v，期望 %v", got, want)
	}
}
