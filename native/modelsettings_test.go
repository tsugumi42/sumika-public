package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/api"
	"sumika-native/internal/config"
)

type modelCall struct {
	change  api.ModelSettingsChange
	version string
}
type modelFake struct {
	*demoModelSettings
	reads, refreshes int
	calls            []modelCall
	failure          error
	response         func(api.ModelSettingsView) api.ModelSettingsView
	gate             chan struct{}
}

func (f *modelFake) ModelSettings(ctx context.Context) (api.ModelSettingsView, error) {
	f.reads++
	return f.demoModelSettings.ModelSettings(ctx)
}
func (f *modelFake) RefreshModels(ctx context.Context) (api.ModelSettingsView, error) {
	f.refreshes++
	return f.demoModelSettings.ModelSettings(ctx)
}
func (f *modelFake) SetModelSettings(ctx context.Context, ch api.ModelSettingsChange, v string) (api.ModelSettingsView, error) {
	f.calls = append(f.calls, modelCall{ch, v})
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return api.ModelSettingsView{}, ctx.Err()
		}
	}
	if f.failure != nil {
		view, err := f.demoModelSettings.ModelSettings(ctx)
		if err != nil {
			return view, err
		}
		if f.response != nil {
			view = f.response(view)
		}
		return view, f.failure
	}
	return f.demoModelSettings.SetModelSettings(ctx, ch, v)
}

type modelHarness struct {
	a    *app
	fake *modelFake
	tt   *ui.Tester
	q    chan func()
}

func legacyModelView(a *app) func(*ui.Context) {
	return legacySettingsBodyView(func(c *ui.Context) {
		if a.realTab != tabModels {
			a.models.leave()
			return
		}
		a.pageModelSettings(c)
	})
}

func newModelHarness(t *testing.T) *modelHarness {
	t.Helper()
	f := &modelFake{demoModelSettings: newDemoModelSettings([]character{{ID: "test-a", Name: "编造角色"}})}
	h := &modelHarness{fake: f, q: make(chan func(), 32)}
	h.a = &app{realTab: tabModels, chars: []character{{ID: "test-a", Name: "编造角色"}}}
	h.a.models.writer = f
	h.a.postFn = func(fn func()) { h.q <- fn }
	h.tt = testerOf(2048, 1030, legacyModelView(h.a))
	h.wait(t)
	return h
}
func (h *modelHarness) wait(t *testing.T) {
	t.Helper()
	select {
	case fn := <-h.q:
		fn()
		h.tt.Frame()
	case <-time.After(uiWaitLimit):
		t.Fatal("后台没有返回")
	}
}
func (h *modelHarness) click(t *testing.T, label string) {
	t.Helper()
	if err := h.tt.Click(label); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
}
func (h *modelHarness) openPicker(t *testing.T, key string) {
	t.Helper()
	b := boxOf(t, h.tt, key).Box
	h.tt.ClickAt(b.X+b.W-20, b.Y+b.H/2)
	h.tt.Frame()
	h.tt.Frame()
}
func (h *modelHarness) selectModelNamed(t *testing.T, name string) {
	t.Helper()
	h.openPicker(t, fmt.Sprint("model-picker-", config.CharacterModel, "-test-a"))
	h.tt.Type(name)
	h.tt.Frame()
	h.click(t, name)
}
func (h *modelHarness) selectModel(t *testing.T) {
	t.Helper()
	h.selectModelNamed(t, "示例模型 17")
}
func modelAssert(t *testing.T, id string, ok bool, h *modelHarness) {
	t.Helper()
	if !ok {
		t.Fatalf("%s: %v", id, h.tt.Texts())
	}
}

func TestModelPageOpenAndSearch(t *testing.T) {
	t.Parallel()
	h := newModelHarness(t)
	h.tt.Frame()
	h.tt.Frame()
	modelAssert(t, "open-once", h.fake.reads == 1 && h.tt.HasText("46 个"), h)
	modelAssert(t, "status-settled", !h.tt.FramePending(), h)
	h.openPicker(t, fmt.Sprint("model-picker-", config.CharacterModel, "-test-a"))
	modelAssert(t, "open-chooser", h.tt.HasText("示例服务商 1") && h.tt.HasText("示例模型 01"), h)
	h.tt.Type("示例模型 17")
	h.tt.Frame()
	modelAssert(t, "search", h.tt.HasText("示例模型 17") && !h.tt.HasText("示例模型 01"), h)
	h.click(t, "示例模型 17")
	h.wait(t)
	call := h.fake.calls[0]
	modelAssert(t, "save-target", call.change.Field == config.CharacterModel && call.change.Character == "test-a" && call.change.String != nil && *call.change.String == "demo/model-17" && call.version != "" && h.tt.HasText("示例模型 17") && !h.tt.HasText("正在保存"), h)
	firstVersion := call.version
	h.selectModelNamed(t, "示例模型 18")
	h.wait(t)
	modelAssert(t, "save-version", h.fake.calls[1].version != firstVersion, h)
}
func TestModelPageSaveStates(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"failed", "conflict", "saved"} {
		t.Run(kind, func(t *testing.T) {
			h := newModelHarness(t)
			h.fake.gate = make(chan struct{})
			want := "磁盘写不进去"
			h.fake.failure = errors.New(want)
			switch kind {
			case "conflict":
				h.fake.failure = api.ErrModelSettingsVersion
				want = "配置文件在外面改过，已重新读取"
			case "saved":
				h.fake.failure = &api.SavedModelSettingsError{Reasons: []string{"编造角色：总结启动失败"}}
				want = "已保存，部分没生效"
			}
			if kind != "failed" {
				h.fake.response = func(v api.ModelSettingsView) api.ModelSettingsView {
					v.Version = "external-version"
					x := v.Configured.Characters["test-a"]
					x.Model = "demo/model-23"
					v.Configured.Characters["test-a"] = x
					v.Characters[0].ConfiguredModel = x.Model
					return v
				}
			}
			h.selectModel(t)
			h.advance(350 * time.Millisecond) // 保存的提示过了阈值才写（loadstate）
			modelAssert(t, "saving-"+kind, h.tt.HasText("正在保存"), h)
			close(h.fake.gate)
			h.wait(t)
			if kind == "failed" {
				modelAssert(t, "rollback", h.tt.HasText(want) && h.tt.HasText("示例模型 00") && !h.tt.HasText("示例模型 17"), h)
			} else {
				modelAssert(t, kind, h.tt.HasText(want) && h.tt.HasText("示例模型 23") && h.a.models.view.Version == "external-version" && h.fake.reads == 1, h)
			}
		})
	}
}
func TestModelPageArchive(t *testing.T) {
	t.Parallel()
	h := newModelHarness(t)
	h.a.models.view.ModelsEditable = false
	h.a.models.view.ModelsDisabledReason = "开始接收以后才能选模型"
	h.tt.Frame()
	h.click(t, "编造角色的说话模型")
	st := h.a.models.pickers[modelTarget{field: config.CharacterModel, character: "test-a"}]
	modelAssert(t, "archive-model", (st == nil || !st.open) && h.tt.HasText("开始接收以后才能选模型"), h)
}
func TestModelPageNumbers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		text  string
		field config.ModelField
		valid bool
	}{
		{"0", config.ContextWindow, true},
		{"999", config.ContextWindow, false},
		{"0", config.ContextReserve, true},
		{"999", config.ContextKeepTokens, false},
		{"20001", config.ContextKeepTokens, true},
		{"0.765", config.ContextSoftRatio, true},
		{"0.99", config.ContextSoftRatio, false},
		{"0.91", config.ContextHardRatio, true},
		{"0.1", config.ContextHardRatio, false},
	} {
		t.Run(fmt.Sprint(tc.field, "/", tc.text), func(t *testing.T) {
			h := newModelHarness(t)
			errMsg := h.a.modelNumberApply(modelTarget{field: tc.field}, tc.text)
			if !tc.valid {
				modelAssert(t, "number-invalid", errMsg != "" && len(h.fake.calls) == 0, h)
				return
			}
			if errMsg != "" {
				t.Fatalf("合法值被拒：%s", errMsg)
			}
			h.wait(t)
			call := h.fake.calls[0].change
			value := ""
			if call.Int != nil {
				value = fmt.Sprint(*call.Int)
			} else if call.Float != nil {
				value = fmt.Sprint(*call.Float)
			}
			modelAssert(t, "number-save", call.Field == tc.field && value == tc.text, h)
		})
	}
}
func TestModelPageInheritanceAndToggle(t *testing.T) {
	t.Parallel()
	h := newModelHarness(t)
	// 先把角色后台模型改成独立模型，再选回“跟全局”验证继承写入空串。
	bgKey := fmt.Sprint("model-picker-", config.CharacterBackground, "-test-a")
	h.openPicker(t, bgKey)
	h.tt.Type("示例模型 17")
	h.tt.Frame()
	h.click(t, "示例模型 17")
	h.wait(t)
	h.openPicker(t, bgKey)
	h.tt.Type("跟全局")
	h.tt.Frame()
	h.click(t, "跟全局")
	h.wait(t)
	modelAssert(t, "inherit", h.fake.calls[1].change.Field == config.CharacterBackground && *h.fake.calls[1].change.String == "", h)
	h.tt.SetSize(2048, 2400)
	h.tt.Frame()
	switches := keysLike(h.tt, "-switch")
	if len(switches) == 0 {
		t.Fatalf("找不到自动压缩开关：%v", h.tt.Texts())
	}
	clickKey(t, h.tt, switches[0])
	h.tt.Frame()
	h.wait(t)
	modelAssert(t, "toggle", h.fake.calls[2].change.Field == config.ContextAutoCompact && h.fake.calls[2].change.Bool != nil && !*h.fake.calls[2].change.Bool, h)
}
func TestModelPageRefreshAndMissing(t *testing.T) {
	t.Parallel()
	h := newModelHarness(t)
	h.tt.SetSize(2048, 2400)
	h.tt.Frame()
	h.fake.models = h.fake.models[1:]
	h.click(t, "模型列表")
	h.wait(t)
	modelAssert(t, "refresh-missing", h.fake.refreshes == 1 && h.tt.HasText("列表里没有了") && h.tt.HasText("demo/model-00"), h)
	h.a.models.view.ModelsError = "编造的网关不可用"
	h.tt.Frame()
	modelAssert(t, "catalog-error", h.tt.HasText("编造的网关不可用") && h.tt.HasText("用的是 12:00 的缓存"), h)
	// 上下文长度上限是 0（跟着模型）时不露裸 0（由 Stepper ZeroLabel 承接）
	modelAssert(t, "window-follows-model", h.a.models.view.Configured.Context.Window == 0 && !hasExact(h.tt, "0"), h)
}
func TestModelPageRuntimeAndStale(t *testing.T) {
	t.Parallel()
	h := newModelHarness(t)
	v := h.a.models.view
	v.Active = []api.ModelUse{{Character: "test-a", Model: "demo/old"}}
	v.RunningReason = "这一轮还没结束，下一轮换上"
	h.a.models.accept(v)
	h.tt.Frame()
	modelAssert(t, "active-reason", h.tt.HasText("这一轮还没结束"), h)
	h.fake.gate = make(chan struct{})
	h.selectModel(t)
	h.a.srcGen++
	h.a.models = modelPageState{entered: true, loadError: "新的数据源"}
	close(h.fake.gate)
	h.wait(t)
	modelAssert(t, "stale-result", !h.a.models.loaded && h.tt.HasText("新的数据源"), h)
}
func TestModelPageReopenAndDemo(t *testing.T) {
	t.Parallel()
	h := newModelHarness(t)
	h.a.realTab = tabLook
	h.tt.Frame()
	h.a.realTab = tabModels
	h.tt.Frame()
	h.wait(t)
	modelAssert(t, "reopen", h.fake.reads == 2, h)
	h.a.demoMode = true
	h.a.realTab = tabModels
	h.a.models = modelPageState{}
	h.tt = testerOf(2048, 1030, legacyModelView(h.a))
	h.wait(t)
	h.selectModel(t)
	h.wait(t)
	modelAssert(t, "demo", strings.Contains(h.a.models.view.Configured.Characters["test-a"].Model, "model-17") && h.tt.HasText("示例模型 17"), h)
}
