package main

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sumika-native/internal/desksettings"
)

func TestWorkbenchSettingsTwoGroupIAAndDefaultLinks(t *testing.T) {
	f := &linkPageFake{demoLinkSettings: newDemoLinkSettings()}
	q := make(chan func(), 32)
	a := shellApp()
	a.rail, a.demoMode = 4, false
	a.set = nil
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
	if tt.HasText("私聊开始状态") || tt.HasText("群开始表情编号（留空不贴）") {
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
	a.set = nil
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
	a.set = nil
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
	a.set = nil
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

	// 1. 搜“翻译”命中链接解析与进阶项，点击“翻译时限（秒）”自动展开进阶折叠区
	a.workbench.shell.settingsSearch = "翻译"
	tt.Frame()
	if !hasKey(tt, "search-result-links-translate-on") || !hasKey(tt, "search-result-links-translate-timeout") {
		t.Fatalf("搜“翻译”未命中预期项：%q", tt.Texts())
	}
	clickKey(t, tt, "search-result-links-translate-timeout")
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if !a.linkSettings.advancedOpen || !tt.HasText("翻译时限（秒，1～60）") {
		t.Fatalf("点击进阶搜索结果应自动展开进阶区：open=%v", a.linkSettings.advancedOpen)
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
	a.set = nil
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
