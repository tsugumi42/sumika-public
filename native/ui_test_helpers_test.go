package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/api"
)

// regReader 是用于设置页测试初始化的最小假数据源，测试在构建界面后会替换为各自专用的 Reader。
type regReader struct {
	api.Reader
	mu      sync.Mutex
	version int
}

func (r *regReader) ReadSettingsRegistry(context.Context) (api.SettingsView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return api.SettingsView{Version: api.SettingsVersion{Config: string(rune('a' + r.version))}}, nil
}

func (r *regReader) WriteSetting(_ context.Context, _ api.SettingChange, _ api.SettingsVersion) (api.SettingsView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.version++
	return api.SettingsView{Version: api.SettingsVersion{Config: string(rune('a' + r.version))}, Effect: "立即"}, nil
}

// remoteUIApp 是停在设置页、后台带设置注册表的新界面。post 进队列，由测试在界面线程上放行。
func remoteUIApp(t *testing.T, reader api.Reader) (*app, *ui.Tester, func()) {
	t.Helper()
	a := shellAppFlat()
	a.rail, a.realTab, a.demoMode = 4, tabTools, false
	a.real = realSettingsOf(t, nil)
	a.reader = reader
	var mu sync.Mutex
	var queue []func()
	a.postFn = func(f func()) { mu.Lock(); queue = append(queue, f); mu.Unlock() }
	tt := shellTester(a, 2048, 2400)
	pump := func() {
		for range 50 {
			mu.Lock()
			q := queue
			queue = nil
			mu.Unlock()
			if len(q) == 0 {
				tt.Frame()
				mu.Lock()
				empty := len(queue) == 0
				mu.Unlock()
				if empty {
					return
				}
				continue
			}
			for _, f := range q {
				f()
			}
			tt.Frame()
		}
	}
	return a, tt, pump
}

func remoteWait(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for range 2000 {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("等不到：%s", what)
}
