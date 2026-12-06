package main

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/api"
	"sumika-native/internal/config"
	"sumika-native/internal/desksettings"
	"sumika-native/internal/settingsreg"
)

func TestWorkbenchSettingsTwoGroupIAAndDefaultLinks(t *testing.T) {
	f := &linkPageFake{demoLinkSettings: newDemoLinkSettings()}
	q := make(chan func(), 32)
	a := shellApp()
	a.rail, a.demoMode = 4, false
	a.linkSettings.writer = f
	a.postFn = func(fn func()) { q <- fn }
	tt := shellTester(a, 2048, 1030)

	drain := func(cond func() bool) {
		t.Helper()
		remoteWait(t, "链接解析设置加载完成", func() bool {
			for {
				select {
				case fn := <-q:
					fn()
					continue
				default:
				}
				break
			}
			tt.Frame()
			return cond()
		})
	}
	drain(func() bool { return a.linkSettings.loaded && !a.linkSettings.busy })

	// 1. 默认落在 Tab #1“链接解析”，双分组标题与 7 个分类按顺序排布
	if got := a.activeWorkbenchSettingsTab(); got != wbCatLinks {
		t.Fatalf("默认应落在 links，实际 %q", got)
	}
	for _, group := range []string{"常用", "系统与更多"} {
		if !tt.HasText(group) {
			t.Fatalf("左栏缺分组标题 %q：%q", group, tt.Texts())
		}
	}
	wantOrder := []string{wbCatLinks, wbCatQQ, wbCatModels, wbCatAppearance, wbCatMemory, wbCatData, wbCatTools}
	var prevY float32 = -1
	for _, id := range wantOrder {
		b := boxOf(t, tt, "category-"+id)
		if prevY >= 0 && b.Box.Y <= prevY {
			t.Fatalf("分类 %s 的 Y=%v 没有排在前一项 %v 下面", id, b.Box.Y, prevY)
		}
		prevY = b.Box.Y
	}
	// 常用组头在链接解析之上，系统与更多组头在模型与角色与外观之间
	gCommon := boxOf(t, tt, "group-常用").Box.Y
	gMore := boxOf(t, tt, "group-系统与更多").Box.Y
	if !(gCommon < boxOf(t, tt, "category-links").Box.Y &&
		boxOf(t, tt, "category-models").Box.Y < gMore &&
		gMore < boxOf(t, tt, "category-appearance").Box.Y) {
		t.Fatalf("双分组位置不对：常用=%v 系统与更多=%v", gCommon, gMore)
	}

	// 2. 链接解析默认展开（无外层折叠行），卡片齐全，进阶默认收起
	if tt.HasText("链接解析（link-reader）") {
		t.Fatal("新界面链接解析不应再有外层折叠行")
	}
	for _, want := range []string{"开关与会话名单", "网站与页面类型", "翻译与媒体", "进阶：发送策略、表情反馈与合并转发"} {
		if !tt.HasText(want) {
			t.Fatalf("链接解析页缺 %q：%q", want, tt.Texts())
		}
	}
	if tt.HasText("私聊开始状态") || tt.HasText("群开始表情编号") {
		t.Fatal("进阶折叠区默认应收起")
	}

	// 3. 高频 5 站（B站 / X / Pixiv / YouTube / 抖音）排在 GitHub 之前
	ordered := linkCatalogOrdered()
	wantTop := []string{"bilibili", "x", "pixiv", "youtube", "douyin"}
	for i, id := range wantTop {
		if ordered[i].ID != id {
			t.Fatalf("高频站点第 %d 位应为 %q，实际 %q", i, id, ordered[i].ID)
		}
	}
}

func TestWorkbenchLinksSiteFilterAndTranslateModelPicker(t *testing.T) {
	lf := &linkPageFake{demoLinkSettings: newDemoLinkSettings()}
	mf := &modelFake{demoModelSettings: newDemoModelSettings([]character{{ID: "r1", Name: "白羽"}})}
	q := make(chan func(), 64)
	a := shellApp()
	a.rail, a.demoMode = 4, false
	a.linkSettings.writer = lf
	a.models.writer = mf
	a.postFn = func(fn func()) { q <- fn }
	tt := shellTester(a, 2048, 4000)

	drain := func(cond func() bool) {
		t.Helper()
		remoteWait(t, "后台任务落地", func() bool {
			for {
				select {
				case fn := <-q:
					fn()
					continue
				default:
				}
				break
			}
			tt.Frame()
			return cond()
		})
	}
	drain(func() bool { return a.linkSettings.loaded && !a.linkSettings.busy })

	// 快速筛选：按简称“B站”只保留哔哩哔哩
	a.linkSettings.siteFilter = "B站"
	tt.Frame()
	tt.Frame()
	if !hasKey(tt, "plat-bilibili") || hasKey(tt, "plat-github") || hasKey(tt, "plat-steam") {
		t.Fatalf("筛选 B站 结果不对：bili=%v gh=%v steam=%v", hasKey(tt, "plat-bilibili"), hasKey(tt, "plat-github"), hasKey(tt, "plat-steam"))
	}
	a.linkSettings.siteFilter = "绝对不存在的站"
	tt.Frame()
	if !tt.HasText("没有匹配的网站，换个词试试。") {
		t.Fatalf("空筛选应显示提示：%q", tt.Texts())
	}
	a.linkSettings.siteFilter = ""
	tt.Frame()

	// 翻译模型改用 Kit.Picker 下拉，不再弹文本框
	if !hasKey(tt, "link-translate-model-picker") {
		t.Fatalf("缺少翻译模型 Picker：%q", tt.Texts())
	}
	clickKey(t, tt, "link-translate-model-picker")
	drain(func() bool { return a.models.loaded && !a.models.busy })
	tt.Frame()
	if a.linkSettings.editBox.Open {
		t.Fatal("翻译模型应打开 Picker 下拉，不应再弹旧文本框")
	}
	if !tt.HasText("跟后台模型") || len(a.models.view.Models) == 0 {
		t.Fatalf("翻译模型下拉未列出选项：%q", tt.Texts())
	}
	wantModel := a.models.view.Models[0]
	if err := tt.Click(wantModel.Name); err != nil {
		t.Fatalf("点击模型选项 %q 失败：%v（%q）", wantModel.Name, err, tt.Texts())
	}
	drain(func() bool {
		return a.linkSettings.view.Configured.Expand.Translate.Model == wantModel.ID && !a.linkSettings.busy
	})
	if got := a.linkSettings.view.Configured.Expand.Translate.Model; got != wantModel.ID {
		t.Fatalf("翻译模型未保存：got=%q want=%q", got, wantModel.ID)
	}
}

func TestWorkbenchSettingsHideDeadRowsAndDeveloperToggle(t *testing.T) {
	a := shellApp()
	a.rail, a.demoMode = 4, false
	a.real = realSettingsOf(t, nil)
	a.linkSettings.view.Plugins = []string{"link-reader", "plugin-02", "plugin-03", "plugin-04", "plugin-05"}
	a.linkSettings.loaded = true
	a.linkSettings.entered = true
	tt := shellTester(a, 2048, 3000)

	// 1. 记忆与提醒：隐藏全部 14 个 fxNone 死项，只保留有效项；且顶部没有“显示配置键名和来源”
	clickKey(t, tt, "category-"+wbCatMemory)
	if tt.HasText("显示配置键名和来源") {
		t.Fatal("显示配置键名和来源应移入数据与系统 → 诊断与开发者，不再常驻每页第一行")
	}
	for _, dead := range []string{"聊天安静多久整理一次", "从 QQ 群聊里学说法", "QQ 收到的图和表情包在后台看一遍", "同时看几张图", "还没启用"} {
		if tt.HasText(dead) {
			t.Fatalf("记忆与提醒默认不应显示死项 %q：%q", dead, tt.Texts())
		}
	}
	if hasKey(tt, "setting-vision.enabled") || hasKey(tt, "setting-memory.idleMinutes") || hasKey(tt, "setting-expression.learnGroups") {
		t.Fatal("记忆与提醒默认不应渲染 fxNone 死项元素")
	}
	for _, live := range []string{"能记事的角色", "记忆检索用的向量后端", "QQ 私聊发来的图直接给她看"} {
		if !tt.HasText(live) {
			t.Fatalf("记忆与提醒缺少有效项 %q：%q", live, tt.Texts())
		}
	}

	// 2. QQ 与接入：隐藏 platform.selectedAccount / platform.connection（还没接上）
	clickKey(t, tt, "category-"+wbCatQQ)
	if tt.HasText("还没接上") || tt.HasText("还没启用") {
		t.Fatalf("QQ 与接入默认不应显示未接上死项：%q", tt.Texts())
	}
	if !tt.HasText("启动后自动接收 QQ") || !tt.HasText("开机自动启动") || !tt.HasText("群白名单") {
		t.Fatalf("QQ 与接入缺核心项：%q", tt.Texts())
	}

	// 3. 数据与系统 → 诊断与开发者：默认折叠，展开后可见键名开关、调试死项开关与内置插件收起列表
	clickKey(t, tt, "category-"+wbCatData)
	if tt.HasText("显示配置键名和来源") || tt.HasText("显示尚未启用 / 未接上的设置项") {
		t.Fatal("诊断与开发者默认应折叠")
	}
	clickKey(t, tt, "data-diag-toggle")
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("显示配置键名和来源") || !tt.HasText("显示尚未启用 / 未接上的设置项") {
		t.Fatalf("展开诊断与开发者后缺开关：%q", tt.Texts())
	}
	if !tt.HasText("内置插件（共 5 个，只读）") {
		t.Fatalf("缺 SettingCollapsed 内置插件摘要：%q", tt.Texts())
	}
	if tt.HasText("plugin-02") {
		t.Fatal("内置插件列表默认应收起")
	}
	click(t, tt, "内置插件（共 5 个，只读）")
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("plugin-02") {
		t.Fatalf("点开内置插件列表应列出插件名：%q", tt.Texts())
	}

	// 打开开发者调试开关后，回到记忆与提醒应能看到未启用死项
	clickKey(t, tt, "setting-unsupported")
	if !a.showUnsupported {
		t.Fatal("点开开发者调试开关后 showUnsupported 应为 true")
	}
	clickKey(t, tt, "category-"+wbCatMemory)
	if !tt.HasText("聊天安静多久整理一次") || !tt.HasText("还没启用") {
		t.Fatalf("开启调试开关后应显示未启用项：%q", tt.Texts())
	}
}

func TestWorkbenchSettingsRealCrossTabSearch(t *testing.T) {
	lf := &linkPageFake{demoLinkSettings: newDemoLinkSettings()}
	mf := &modelFake{demoModelSettings: newDemoModelSettings([]character{{ID: "r1", Name: "白羽"}})}
	q := make(chan func(), 64)
	a := shellApp()
	a.rail, a.demoMode = 4, false
	a.real = realSettingsOf(t, nil)
	a.linkSettings.writer = lf
	a.models.writer = mf
	a.postFn = func(fn func()) { q <- fn }
	tt := shellTester(a, 2048, 3000)

	drain := func(cond func() bool) {
		t.Helper()
		remoteWait(t, "后台任务完成", func() bool {
			for {
				select {
				case fn := <-q:
					fn()
					continue
				default:
				}
				break
			}
			tt.Frame()
			return cond()
		})
	}
	drain(func() bool { return a.linkSettings.loaded && !a.linkSettings.busy })

	// 1. 搜“翻译”命中链接解析与进阶项，点击“翻译时限”自动展开进阶折叠区
	a.workbench.shell.settingsSearch = "翻译"
	tt.Frame()
	if !hasKey(tt, "search-result-links-translate-on") || !hasKey(tt, "search-result-links-translate-timeout") {
		t.Fatalf("搜“翻译”未命中预期项：%q", tt.Texts())
	}
	clickKey(t, tt, "search-result-links-translate-timeout")
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if !a.linkSettings.advancedOpen || !tt.HasText("翻译时限") || !hasKey(tt, "link-translate-timeout-ctl-slider") {
		t.Fatalf("点击进阶搜索结果应自动展开进阶区并展示翻译时限滑块：open=%v", a.linkSettings.advancedOpen)
	}

	// 2. 搜“白名单”跨页同时命中链接解析与 QQ 与接入
	a.workbench.shell.settingsSearch = "白名单"
	tt.Frame()
	if !hasKey(tt, "search-result-links-list-mode") || !hasKey(tt, "search-result-qq-groups") {
		t.Fatalf("搜“白名单”应跨页命中链接解析和 QQ 与接入：%q", tt.Texts())
	}

	// 3. 搜“B站”命中哔哩哔哩网站，点击后跳转链接解析 + 预筛站点 + 自动展开 B站
	a.selectWorkbenchSettingsTab(wbCatAppearance)
	a.workbench.shell.settingsSearch = "B站"
	tt.Frame()
	if !hasKey(tt, "search-result-site-bilibili") {
		t.Fatalf("搜“B站”未命中哔哩哔哩：%q", tt.Texts())
	}
	clickKey(t, tt, "search-result-site-bilibili")
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if a.activeWorkbenchSettingsTab() != wbCatLinks || a.linkSettings.siteFilter != "哔哩哔哩" || !a.linkSettings.platOpen["bilibili"] {
		t.Fatalf("点 B站 后状态不对：tab=%q filter=%q open=%v", a.activeWorkbenchSettingsTab(), a.linkSettings.siteFilter, a.linkSettings.platOpen["bilibili"])
	}
	if !tt.HasText("动态和图文") || hasKey(tt, "plat-github") {
		t.Fatalf("点 B站 后应只显示并展开哔哩哔哩：%q", tt.Texts())
	}

	// 4. 搜“自动接收” -> 跳转 QQ 与接入
	a.workbench.shell.settingsSearch = "自动接收"
	tt.Frame()
	clickKey(t, tt, "search-result-qq-auto-receive")
	if a.activeWorkbenchSettingsTab() != wbCatQQ || !tt.HasText("启动后自动接收 QQ") {
		t.Fatalf("搜“自动接收”未跳到 QQ 与接入：tab=%q", a.activeWorkbenchSettingsTab())
	}

	// 5. 搜“字号” -> 跳转外观
	a.workbench.shell.settingsSearch = "字号"
	tt.Frame()
	clickKey(t, tt, "search-result-look-text")
	if a.activeWorkbenchSettingsTab() != wbCatAppearance || !tt.HasText("主题与文字") {
		t.Fatalf("搜“字号”未跳到外观：tab=%q", a.activeWorkbenchSettingsTab())
	}

	// 6. 搜“密钥” -> 跳转数据与系统
	a.workbench.shell.settingsSearch = "密钥"
	tt.Frame()
	clickKey(t, tt, "search-result-data-secrets")
	if a.activeWorkbenchSettingsTab() != wbCatData || !tt.HasText("数据位置与密钥库") {
		t.Fatalf("搜“密钥”未跳到数据与系统：tab=%q", a.activeWorkbenchSettingsTab())
	}

	// 7. 搜“转发” -> 跳转链接解析并自动展开进阶 + 合并转发卡片预览
	a.linkSettings.advancedOpen = false
	a.linkSettings.fwd.open = false
	a.workbench.shell.settingsSearch = "转发"
	tt.Frame()
	clickKey(t, tt, "search-result-links-forward")
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if a.activeWorkbenchSettingsTab() != wbCatLinks || !a.linkSettings.advancedOpen || !a.linkSettings.fwd.open {
		t.Fatalf("搜“转发”未自动展开合并转发：tab=%q adv=%v fwd=%v", a.activeWorkbenchSettingsTab(), a.linkSettings.advancedOpen, a.linkSettings.fwd.open)
	}
	if !tt.HasText("合并转发卡片预览") && !hasKey(tt, "fwd-preview") {
		t.Fatalf("合并转发展开后应显示卡片预览：%q", tt.Texts())
	}

	// 8. 搜“上下文” -> 跳转模型与角色并自动展开进阶折叠区
	a.workbench.shell.settingsSearch = "上下文"
	tt.Frame()
	clickKey(t, tt, "search-result-models-context")
	drain(func() bool { return a.models.loaded && !a.models.busy })
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if a.activeWorkbenchSettingsTab() != wbCatModels || !a.models.advancedOpen {
		t.Fatalf("搜“上下文”未跳到模型与角色并展开进阶：tab=%q adv=%v", a.activeWorkbenchSettingsTab(), a.models.advancedOpen)
	}
}

func TestWorkbenchQQTraySyncedToggles(t *testing.T) {
	opt := hostFixture(t)
	st := desksettings.New(opt.DataDir)

	a := shellApp()
	a.rail, a.demoMode = 4, false
	a.real = realSettingsOf(t, nil)
	a.postFn = func(fn func()) { fn() }

	var loginState atomic.Bool
	sh := newShell(a, opt, false)
	sh.settings.Store(st)
	sh.openAtLogin = func() bool { return loginState.Load() }
	sh.setOpenAtLogin = func(on bool) error {
		loginState.Store(on)
		return nil
	}

	a.selectWorkbenchSettingsTab(wbCatQQ)
	tt := shellTester(a, 2048, 1200)

	// 在 QQ 与接入页拨开“启动后自动接收 QQ” -> 同步写入 desktop-settings.json 且与 shell.autoRecv 一致
	clickKey(t, tt, "desktop-auto-receive-switch")
	remoteWait(t, "自动接收开关落盘同步", func() bool {
		tt.Frame()
		return sh.autoRecv.Load()
	})
	if on, err := st.AutoReceive(); err != nil || !on {
		t.Fatalf("自动接收未写进桌面配置：on=%v err=%v", on, err)
	}

	// 拨开“开机自动启动” -> 同步调用 setOpenAtLogin 且与托盘缓存一致
	clickKey(t, tt, "desktop-open-at-login-switch")
	tt.Frame()
	if !loginState.Load() || !sh.cachedOpenAtLogin() {
		t.Fatalf("开机自动启动未同步：loginState=%v cached=%v", loginState.Load(), sh.cachedOpenAtLogin())
	}

	// 反向同步：模拟托盘侧关掉两者，设置页读到关闭状态
	if err := sh.setAutoReceive(false); err != nil {
		t.Fatal(err)
	}
	sh.toggleOpenAtLogin(false)
	tt.Frame()
	if on, _ := a.deskToggles.autoReceive(); on {
		t.Fatal("托盘关掉自动接收后设置页应同步为关")
	}
	if on, _ := a.deskToggles.openAtLogin(); on {
		t.Fatal("托盘关掉开机自启后设置页应同步为关")
	}
}

func TestWorkbenchModelsFoldedLimitsAndNoDeadRows(t *testing.T) {
	h := newWorkbenchModelHarness(t)

	// 默认不显示 3 个死项：话题模型 / 话题压缩门槛 / 识图模型
	for _, dead := range []string{"话题模型", "话题压缩门槛", "识图模型", "话题还没做", "Go 还没做识图"} {
		if h.tt.HasText(dead) {
			t.Fatalf("模型与角色页默认不应出现死项 %q：%q", dead, h.tt.Texts())
		}
	}
	// 上下文阈值与模型参数覆盖默认折叠
	if h.a.models.advancedOpen || h.tt.HasText("上下文长度上限") || h.tt.HasText("demo/model-00") {
		t.Fatalf("模型进阶区默认应折叠：%q", h.tt.Texts())
	}
	// 点击展开后可见 6 项上下文阈值与各模型覆盖列表
	clickKey(t, h.tt, "models-advanced-toggle")
	h.tt.Advance(500 * time.Millisecond)
	h.tt.Frame()
	for _, want := range []string{"上下文长度上限", "留给回复和工具往返", "压缩后保留的原文", "开始压缩的比例", "强制压缩的比例", "本地闲聊自动压缩", "模型资料库", "demo/model-00"} {
		if !h.tt.HasText(want) {
			t.Fatalf("展开模型进阶区后缺 %q：%q", want, h.tt.Texts())
		}
	}
	// 确认搜索索引里不包含被过滤掉的 fxNone 死项（未开调试开关）
	results := h.a.wbSearchSettings("话题压缩")
	for _, r := range results {
		if strings.Contains(r.Title, "话题压缩") {
			t.Fatalf("未开调试开关时搜索不应返回 fxNone 死项：%v", r)
		}
	}
}

// 回归：链接解析、模型按场合思考、免费接口的所有数值/短文本项改为行内单位滑块 / Stepper / 行内输入框，全程零弹窗。
func TestWorkbenchSettingsInlineSlidersNoNumericModals(t *testing.T) {
	lf := &linkPageFake{demoLinkSettings: newDemoLinkSettings()}
	mf := &modelFake{demoModelSettings: newDemoModelSettings([]character{{ID: "r1", Name: "白羽"}})}
	ff := newDemoFreeAPI()
	q := make(chan func(), 64)
	a := shellApp()
	a.rail, a.demoMode = 4, false
	a.linkSettings.writer = lf
	a.models.writer = mf
	a.linkSettings.free.writer = ff
	a.postFn = func(fn func()) { q <- fn }
	tt := shellTester(a, 2048, 3600)

	drain := func(cond func() bool) {
		t.Helper()
		remoteWait(t, "异步设置任务完成", func() bool {
			for {
				select {
				case fn := <-q:
					fn()
					continue
				default:
				}
				break
			}
			tt.Frame()
			return cond()
		})
	}
	drain(func() bool { return a.linkSettings.loaded && !a.linkSettings.busy })

	// 1. 链接解析：图片上限、视频上限直接滑块调节，不弹 editBox
	imgSlider := boxOf(t, tt, "link-image-max-mb-ctl-slider")
	if !tt.HasText("20 MB") {
		t.Fatalf("图片上限应显示带单位读数 20 MB：%q", tt.Texts())
	}
	tt.ClickAt(imgSlider.Box.X+imgSlider.Box.W*0.25, imgSlider.Box.Y+imgSlider.Box.H/2)
	tt.Frame()
	drain(func() bool { return a.linkSettings.view.Configured.Expand.ImageMaxMB != 20 && !a.linkSettings.busy })
	if a.linkSettings.editBox.Open {
		t.Fatal("调节图片上限不应弹出数字模态框")
	}

	// 翻译目标语言行内输入并回车提交，不弹 editBox
	targetField := boxOf(t, tt, "link-inline-"+string(config.LinkTranslateTarget))
	tt.ClickAt(targetField.Box.X+targetField.Box.W/2, targetField.Box.Y+targetField.Box.H/2)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("繁体中文")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	drain(func() bool {
		return a.linkSettings.view.Configured.Expand.Translate.Target == "繁体中文" && !a.linkSettings.busy
	})
	if a.linkSettings.editBox.Open {
		t.Fatal("修改翻译目标语言不应弹出模态框")
	}

	// 展开进阶：单条链接上限、翻译时限、视频下载超时均为行内单位滑块，点滑块直接保存且不弹窗
	clickKey(t, tt, "links-advanced-toggle")
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	for _, k := range []string{"link-max-links-ctl-slider", "link-translate-timeout-ctl-slider", "link-video-timeout-ctl-slider"} {
		if !hasKey(tt, k) {
			t.Fatalf("进阶区缺少行内滑块 %s", k)
		}
	}
	maxLinksSlider := boxOf(t, tt, "link-max-links-ctl-slider")
	tt.ClickAt(maxLinksSlider.Box.X+maxLinksSlider.Box.W*0.5, maxLinksSlider.Box.Y+maxLinksSlider.Box.H/2)
	tt.Frame()
	drain(func() bool { return a.linkSettings.view.Configured.Expand.MaxLinks != 3 && !a.linkSettings.busy })
	if a.linkSettings.editBox.Open {
		t.Fatal("调节单条链接上限不应弹出数字模态框")
	}

	// 2. 站点面板内：X 合并转发字节门槛为行内滑块，不弹 editBox
	clickKey(t, tt, "plat-x")
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("推文、长文和投票"); err != nil {
		t.Fatalf("展开 X 页面类型失败：%v", err)
	}
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if !hasKey(tt, "site-num-x-"+string(config.LinkSiteForwardBytes)+"-slider") || !tt.HasText("16500 字节") {
		t.Fatalf("X 合并转发字节门槛应为带字节单位的行内滑块：%q", tt.Texts())
	}
	if a.linkSettings.editBox.Open {
		t.Fatal("展开站点面板不应触发旧数字弹窗")
	}

	// 3. 模型与角色：按场合思考改为 7 档吸附滑块（替代 4 个下拉）
	clickKey(t, tt, "category-"+wbCatModels)
	drain(func() bool { return a.models.loaded && !a.models.busy })
	thinkKey := "model-thinking-" + string(config.ThinkingGroup) + "-slider"
	thinkSlider := boxOf(t, tt, thinkKey)
	beforeThink := a.models.view.Configured.Group
	tt.ClickAt(thinkSlider.Box.X+thinkSlider.Box.W*0.95, thinkSlider.Box.Y+thinkSlider.Box.H/2)
	tt.Frame()
	drain(func() bool { return a.models.view.Configured.Group != beforeThink && !a.models.busy })
	if a.models.view.Configured.Group != "max" {
		t.Fatalf("拖到最右思考深度应为 max，实际 %q", a.models.view.Configured.Group)
	}

	// 4. 记忆与提醒 → 免费接口：检测间隔为行内滑块、限额为行内 Stepper，零弹窗
	clickKey(t, tt, "category-"+wbCatMemory)
	drain(func() bool { return a.linkSettings.free.loaded && !a.linkSettings.free.busy })
	clickKey(t, tt, "memory-freeapi-toggle")
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	probeSlider := boxOf(t, tt, "free-probe-hours-ctl-slider")
	beforeHours := a.linkSettings.free.view.ProbeHours
	tt.ClickAt(probeSlider.Box.X+probeSlider.Box.W*0.95, probeSlider.Box.Y+probeSlider.Box.H/2)
	tt.Frame()
	drain(func() bool { return a.linkSettings.free.view.ProbeHours != beforeHours && !a.linkSettings.free.busy })
	if a.linkSettings.free.editBox.Open {
		t.Fatal("调节免费接口检测间隔不应弹出数字模态框")
	}
	if !hasKey(tt, "free-limit-actor-step-weather") {
		t.Fatalf("免费接口调用限额应使用行内 Stepper：%q", tt.Texts())
	}
}

// 回归：各设置页的分段候选项切换时文字不截断、且外观滑块显示清晰单位。
func TestWorkbenchSettingsSegmentedNoTruncationAndUnits(t *testing.T) {
	lf := &linkPageFake{demoLinkSettings: newDemoLinkSettings()}
	q := make(chan func(), 32)
	a := shellApp()
	a.rail, a.demoMode = 4, false
	a.linkSettings.writer = lf
	a.postFn = func(fn func()) { q <- fn }
	tt := shellTester(a, 1280, 2400)

	remoteWait(t, "链接设置加载", func() bool {
		for {
			select {
			case fn := <-q:
				fn()
				continue
			default:
			}
			break
		}
		tt.Frame()
		return a.linkSettings.loaded && !a.linkSettings.busy
	})

	// 展开 X 检查 7 字分段项「合并转发转图优先」与 5 字分段项「按规则自动」宽度足够不截断
	clickKey(t, tt, "plat-x")
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	rLong, ok := tt.Find("合并转发转图优先")
	if !ok {
		t.Fatalf("找不到分段选项「合并转发转图优先」：%q", tt.Texts())
	}
	if rLong.W < 110 {
		t.Fatalf("「合并转发转图优先」按钮宽 %.1f 过窄，可能截断中文", rLong.W)
	}
	if err := tt.Click("推文、长文和投票"); err != nil {
		t.Fatalf("展开 X 页面类型失败：%v", err)
	}
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	rAuto, ok := tt.Find("按规则自动")
	if !ok || rAuto.W < 70 {
		t.Fatalf("「按规则自动」按钮缺失或过窄：ok=%v rect=%+v", ok, rAuto)
	}

	// 切换到外观检查圆角/宽度单位读数与外观模式/材质分段不截断
	clickKey(t, tt, "category-"+wbCatAppearance)
	tt.Frame()
	if !tt.HasText("100%") || !tt.HasText("12 px") {
		t.Fatalf("外观页滑块应显示 %% 与 px 单位：%q", tt.Texts())
	}
	for _, seg := range []string{"跟随系统", "液态玻璃"} {
		if r, ok := tt.Find(seg); !ok || r.W < 64 {
			t.Fatalf("外观页分段选项 %q 缺失或过窄：ok=%v rect=%+v", seg, ok, r)
		}
	}
}

type phase3RegFake struct {
	api.Reader
	mu      sync.Mutex
	version int
	values  map[string]any
	writes  []string
	stale   int
}

func newPhase3RegFake() *phase3RegFake {
	return &phase3RegFake{
		version: 1,
		values: map[string]any{
			"qq.owner":                           "",
			"qq.reply":                           true,
			"group.mode":                         "dry",
			"group.frequency":                    0.3,
			"group.jitter":                       0.03,
			"qq.groups":                          []string{"90001"},
			"qq.privateAllow":                    []string{},
			"qq.media.download":                  true,
			"qq.backfill.enabled":                true,
			"qq.backfill.groups":                 true,
			"qq.forward.fetch":                   true,
			"qq.goSend":                          false,
			"qq.media.ffmpeg":                    "",
			"qq.media.ffprobe":                   "",
			"qq.remoteApproval.enabled":          true,
			"qq.remoteApproval.awayAfterSeconds": 60,
			"notifications.question":             true,
			"notifications.reminder":             true,
			"notifications.approval":             true,
			"notifications.goal":                 true,
			"notifications.loop":                 true,
		},
	}
}

func (r *phase3RegFake) view(effect string) api.SettingsView {
	items := make([]settingsreg.Value, 0, len(r.values))
	for k, v := range r.values {
		e, ok := settingsreg.Lookup(k)
		if !ok {
			e = settingsreg.Entry{Key: k}
		}
		items = append(items, settingsreg.Value{Entry: e, Value: v})
	}
	return api.SettingsView{
		Items:   items,
		Version: api.SettingsVersion{Config: strconv.Itoa(r.version)},
		Effect:  effect,
	}
}

func (r *phase3RegFake) ReadSettingsRegistry(context.Context) (api.SettingsView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.view(""), nil
}

func (r *phase3RegFake) WriteSetting(_ context.Context, ch api.SettingChange, ver api.SettingsVersion) (api.SettingsView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ver.Config != strconv.Itoa(r.version) {
		r.stale++
		return api.SettingsView{}, errors.New("版本旧了")
	}
	var decoded any
	if err := json.Unmarshal(ch.Value, &decoded); err != nil {
		return api.SettingsView{}, err
	}
	r.values[ch.Key] = decoded
	r.writes = append(r.writes, ch.Key+"="+string(ch.Value))
	r.version++
	eff := settingsreg.EffectNow
	if e, ok := settingsreg.Lookup(ch.Key); ok && e.Effect != "" {
		eff = e.Effect
	}
	return r.view(eff), nil
}

// Phase 3：QQ 与接入 12 项高配控件 + 白名单受控增删 + 共享 registryBinder 跨页连续写无版本碰撞。
func TestWorkbenchSettingsQQControlsAndSharedBinder(t *testing.T) {
	reg := newPhase3RegFake()
	q := make(chan func(), 64)
	a := shellApp()
	a.rail, a.demoMode = 4, false
	a.reader = reg
	a.real = realSettingsOf(t, nil)
	a.postFn = func(fn func()) { q <- fn }
	a.selectWorkbenchSettingsTab(wbCatQQ)
	tt := shellTester(a, 1440, 2600)

	drain := func(cond func() bool) {
		t.Helper()
		remoteWait(t, "设置注册表同步", func() bool {
			for {
				select {
				case fn := <-q:
					fn()
					continue
				default:
				}
				break
			}
			tt.Frame()
			return cond()
		})
	}
	drain(func() bool { return a.reg.loaded && !a.reg.busy })

	// 1. qq.owner 校验非数字并接受合法 QQ 号提交
	clickKey(t, tt, "setting-qq.owner-input")
	tt.Type("abc")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("主人 QQ 号须为正整数，留空表示未设") {
		t.Fatalf("非法主人 QQ 号未提示校验错误：%q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("123456")
	tt.Key(0, ui.KeyEnter)
	drain(func() bool {
		v, _ := a.reg.stringVal("qq.owner", "")
		return v == "123456" && !a.reg.busy
	})

	// 2. qq.reply 开关 & group.mode 分段 & group.frequency 滑块
	clickKey(t, tt, "setting-qq.reply-switch")
	drain(func() bool {
		v, _ := a.reg.boolVal("qq.reply", true)
		return !v && !a.reg.busy
	})
	click(t, tt, "开口")
	drain(func() bool {
		v, _ := a.reg.stringVal("group.mode", "")
		return v == "speak" && !a.reg.busy
	})
	freqSlider := boxOf(t, tt, "setting-group.frequency-ctl-slider")
	tt.ClickAt(freqSlider.Box.X+2, freqSlider.Box.Y+freqSlider.Box.H/2)
	drain(func() bool {
		v, _ := a.reg.floatVal("group.frequency", 1)
		return v == 0 && !a.reg.busy
	})
	if !tt.HasText("仅主人@") {
		t.Fatalf("group.frequency=0 应显示「仅主人@」：%q", tt.Texts())
	}

	// 3. qq.groups 默认折叠不暴露原号，展开后可受控添加/移除
	if tt.HasText("90001") {
		t.Fatal("群白名单默认收起时不应暴露具体群号")
	}
	clickKey(t, tt, "setting-qq.groups")
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	clickKey(t, tt, "setting-qq.groups-input")
	tt.Type("987654")
	clickKey(t, tt, "setting-qq.groups-add-btn")
	drain(func() bool {
		items, _ := a.reg.stringSliceVal("qq.groups")
		return len(items) == 2 && !a.reg.busy
	})
	clickKey(t, tt, "setting-qq.groups-del-987654")
	drain(func() bool {
		items, _ := a.reg.stringSliceVal("qq.groups")
		return len(items) == 1 && !a.reg.busy
	})

	// 4. 关闭 qq.backfill.enabled 后 qq.backfill.groups 应禁用
	clickKey(t, tt, "setting-qq.backfill.enabled-switch")
	drain(func() bool {
		v, _ := a.reg.boolVal("qq.backfill.enabled", true)
		return !v && !a.reg.busy
	})
	writesBefore := len(reg.writes)
	clickKey(t, tt, "setting-qq.backfill.groups-switch")
	tt.Frame()
	if len(reg.writes) != writesBefore {
		t.Fatalf("断线空档补录关闭时不应允许修改补录群消息：%v", reg.writes)
	}

	// 5. 展开 QQ 进阶区修改 qq.goSend
	clickKey(t, tt, "qq-advanced-toggle")
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	clickKey(t, tt, "setting-qq.goSend-switch")
	drain(func() bool {
		v, _ := a.reg.boolVal("qq.goSend", false)
		return v && !a.reg.busy
	})

	// 6. 跨页连续写（工具页 awayAfterSeconds 滑块 + 记忆页通知开关），共享版本号不得产生旧版本碰撞
	clickKey(t, tt, "category-"+wbCatTools)
	tt.Frame()
	awaySlider := boxOf(t, tt, "setting-qq.remoteApproval.awayAfterSeconds-ctl-slider")
	tt.ClickAt(awaySlider.Box.X+2, awaySlider.Box.Y+awaySlider.Box.H/2)
	drain(func() bool {
		v, _ := a.reg.intVal("qq.remoteApproval.awayAfterSeconds", 60)
		return v == 0 && !a.reg.busy
	})
	if !tt.HasText("立即") {
		t.Fatalf("离开电脑时间=0 应显示「立即」：%q", tt.Texts())
	}

	clickKey(t, tt, "category-"+wbCatMemory)
	tt.Frame()
	clickKey(t, tt, "setting-notifications.reminder-switch")
	drain(func() bool {
		v, _ := a.reg.boolVal("notifications.reminder", true)
		return !v && !a.reg.busy
	})

	if reg.stale != 0 {
		t.Fatalf("共享 registryBinder 跨页写入出现 %d 次版本碰撞：%v", reg.stale, reg.writes)
	}
}

// Phase 3：链接解析 Tier A/B/C 新控件（发信人名单、重试 Stepper、推文卡片与画师、进阶限速/代理）+ 跨页搜索直达。
func TestWorkbenchSettingsLinkPhase3ControlsAndSearch(t *testing.T) {
	demo := newDemoLinkSettings()
	demo.raw = []byte("linkReader:\n  expand:\n    senders:\n      mode: all\n      groups:\n        '90001':\n          mode: blacklist\n          users: ['20002']\n")
	lf := &linkPageFake{demoLinkSettings: demo}
	q := make(chan func(), 64)
	a := shellApp()
	a.rail, a.demoMode = 4, false
	a.linkSettings.writer = lf
	a.real = realSettingsOf(t, nil)
	a.postFn = func(fn func()) { q <- fn }
	tt := shellTester(a, 1440, 3600)

	drain := func(cond func() bool) {
		t.Helper()
		remoteWait(t, "链接设置同步", func() bool {
			for {
				select {
				case fn := <-q:
					fn()
					continue
				default:
				}
				break
			}
			tt.Frame()
			return cond()
		})
	}
	drain(func() bool { return a.linkSettings.loaded && !a.linkSettings.busy })

	if !tt.HasText("另有 1 个群在配置中单独设了发送者规则，保存全局名单不会覆盖。") {
		t.Fatalf("应提示分群发送者规则不被覆盖：%q", tt.Texts())
	}

	// Tier C：群触发发送者切白名单并添加 QQ 号，不覆盖 senders.groups
	click(t, tt, "全部")
	// 选“白名单”按钮位于 link-senders-mode 分段内
	sendersSeg := boxOf(t, tt, "link-senders-mode")
	tt.ClickAt(sendersSeg.Box.X+sendersSeg.Box.W*0.5, sendersSeg.Box.Y+sendersSeg.Box.H/2)
	drain(func() bool {
		return a.linkSettings.view.Configured.Expand.Senders.Mode == config.SendersWhitelist && !a.linkSettings.busy
	})

	clickKey(t, tt, "link-senders-users-input")
	tt.Type("555666")
	clickKey(t, tt, "link-senders-users-add-btn")
	drain(func() bool {
		return len(a.linkSettings.view.Configured.Expand.Senders.Users) == 1 && !a.linkSettings.busy
	})
	if grp := a.linkSettings.view.Configured.Expand.Senders.Groups["90001"]; grp.Mode != "blacklist" {
		t.Fatalf("保存全局发送者名单破坏了分群覆写：%+v", grp)
	}

	// Tier A：翻译超时重试 Stepper 加 1
	beforeRetries := a.linkSettings.view.Configured.Expand.Translate.Retries
	clickKey(t, tt, "link-translate-retries-plus")
	drain(func() bool {
		return a.linkSettings.view.Configured.Expand.Translate.Retries == beforeRetries+1 && !a.linkSettings.busy
	})

	// Tier B：推特卡片配色、画师推文发法、去掉结尾 #标签
	click(t, tt, "深色")
	drain(func() bool {
		return a.linkSettings.view.Configured.Expand.TweetCard.Theme == config.TweetThemeDark && !a.linkSettings.busy
	})
	click(t, tt, "仅原图")
	drain(func() bool {
		return a.linkSettings.view.Configured.Expand.Artist.Mode == config.ArtistOriginalsOnly && !a.linkSettings.busy
	})
	stripBefore := a.linkSettings.view.Configured.Expand.Text.StripTrailingHashtags
	clickKey(t, tt, "setting-"+string(config.LinkStripTrailingHashtags)+"-switch")
	drain(func() bool {
		return a.linkSettings.view.Configured.Expand.Text.StripTrailingHashtags != stripBefore && !a.linkSettings.busy
	})

	// 进阶区：直发图片上限、卡片封顶、等回声时间（秒格式）、代理、限速、fx 线路时限
	clickKey(t, tt, "links-advanced-toggle")
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	proxyKey := "link-inline-" + string(config.LinkProxy)
	if !hasKey(tt, "link-direct-image-max-ctl-slider") || !hasKey(tt, "link-tweet-max-height") || !hasKey(tt, "link-send-echo-wait-ctl-slider") ||
		!hasKey(tt, proxyKey) || !hasKey(tt, "link-rate-per-minute-ctl-slider") || !hasKey(tt, "link-x-fx-timeout-ctl-slider") {
		t.Fatalf("链接解析进阶区缺 Phase 3 新控件：%q", tt.Texts())
	}
	clickKey(t, tt, proxyKey)
	tt.Type("http://127.0.0.1:7897")
	tt.Key(0, ui.KeyEnter)
	drain(func() bool {
		return a.linkSettings.view.Configured.Proxy == "http://127.0.0.1:7897" && !a.linkSettings.busy
	})

	// 跨页搜索：命中新 QQ / 链接 / 外观重置条目，并自动展开对应进阶折叠区
	a.linkSettings.advancedOpen = false
	a.workbench.shell.qqAdvancedOpen = false
	cases := []struct {
		query  string
		wantID string
		tab    string
		check  func() bool
	}{
		{"群聊开口频率", "search-result-qq-group-frequency", wbCatQQ, nil},
		{"Go 接管", "search-result-qq-gosend", wbCatQQ, func() bool { return a.workbench.shell.qqAdvancedOpen }},
		{"画师推文发法", "search-result-links-artist-mode", wbCatLinks, nil},
		{"链接读取代理", "search-result-links-proxy", wbCatLinks, func() bool { return a.linkSettings.advancedOpen }},
		{"恢复默认外观", "search-result-look-reset", wbCatAppearance, nil},
	}
	for _, tc := range cases {
		click(t, tt, "搜索设置")
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(tc.query)
		tt.Frame()
		if !hasKey(tt, tc.wantID) {
			t.Fatalf("搜索 %q 应命中 %s：%v", tc.query, tc.wantID, tt.Texts())
		}
		clickKey(t, tt, tc.wantID)
		if a.activeWorkbenchSettingsTab() != tc.tab {
			t.Fatalf("搜索 %q 跳到 %q，期望 %q", tc.query, a.activeWorkbenchSettingsTab(), tc.tab)
		}
		if tc.check != nil && !tc.check() {
			t.Fatalf("搜索 %q 未自动展开对应折叠区", tc.query)
		}
	}
}
