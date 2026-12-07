package main

import (
	"testing"
)

// 新设置页分类清单（workbench_settings.go 的 wbSettingsDefs）是左栏、内容区、图标与兼容 tabXxx 映射的唯一数据源。
// 这几个测试守的是“分类定义一致、已撤除的页不再出现、每个分类点开是它自己的页面”。

// 7 个分类的名称、图标、分组一致；撤掉的两页（职业、快捷键）不再有。
func TestSettingsTabsStayPaired(t *testing.T) {
	t.Parallel()
	type wantDef struct {
		id, label, icon, group string
		legacyTab              int
	}
	want := []wantDef{
		{wbCatLinks, "链接解析", "link", "常用", tabPlugins},
		{wbCatQQ, "QQ 与接入", "qq", "常用", tabAccounts},
		{wbCatModels, "模型与角色", "ai", "常用", tabModels},
		{wbCatAppearance, "外观", "palette", "系统与更多", tabLook},
		{wbCatMemory, "记忆与提醒", "brain", "系统与更多", tabMemory},
		{wbCatData, "数据与系统", "folder", "系统与更多", tabData},
		{wbCatTools, "工具与实验", "tool", "系统与更多", tabTools},
	}
	if len(wbSettingsDefs) != len(want) {
		t.Fatalf("wbSettingsDefs 有 %d 页，期望 %d 页：%v", len(wbSettingsDefs), len(want), wbSettingsDefs)
	}
	for i, w := range want {
		d := wbSettingsDefs[i]
		if d.id != w.id || d.label != w.label || d.icon != w.icon || d.group != w.group || d.legacyTab != w.legacyTab {
			t.Errorf("第 %d 项应为 %+v，实际 %+v", i, w, d)
		}
		if d.label == "职业" || d.label == "快捷键" {
			t.Errorf("%q 页是空页，已撤掉，不该回来", d.label)
		}
	}
}

// 每个键归哪一页：撤掉的两页的键不归任何一页，也不掉进“认不出前缀就落在数据页”的兜底。
func TestSettingPageKeepsRemovedKeysOffEveryPage(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"occupation", "shortcuts.registered", "shortcuts.anything", "tools.workdir"} {
		if got := settingPage(key); got != noSettingsPage {
			t.Errorf("%s 应不属于任何一页，实际落在第 %d 页", key, got)
		}
	}
	for key, want := range map[string]int{
		"appearance.mode": tabLook, "models.chat": tabModels, "memory.topK": tabMemory, "web.enabled": tabTools,
		"qq.owner": tabAccounts, "group.mode": tabAccounts, "notifications.sound": tabNotify,
		"data.root": tabData, "backup.dir": tabData, "某个认不出的前缀.x": tabData,
	} {
		if got := settingPage(key); got != want {
			t.Errorf("%s 应在第 %d 页，实际 %d", key, want, got)
		}
	}
}

// 新外壳里点左栏 7 个新分类：选中的 ID 就是该页，内容是这一页自己的有效行，别页的行和已撤掉的两页不出现。
func TestShellSettingsEveryCategoryOpensItsOwnPage(t *testing.T) {
	t.Parallel()
	r := realSettingsOf(t, nil)
	var gone []string // 不属于任何一页的行
	for _, it := range r.Value.Items.Items {
		if settingPage(it.Value.Key) == noSettingsPage {
			gone = append(gone, it.Value.Name)
		}
	}
	if len(gone) == 0 {
		t.Fatal("注册表里应还有不属于任何页的行（职业、快捷键的占位），这个测试没查到东西")
	}
	marker := map[string]string{
		wbCatQQ:         "群白名单",
		wbCatAppearance: "主题与文字",
		wbCatMemory:     "记忆检索用的向量后端",
		wbCatData:       "备份放在哪",
		wbCatTools:      "新建定期任务",
	}

	a := shellAppFlat()
	a.rail, a.demoMode = 4, false
	a.real = r
	tt := shellTester(a, 2048, 2400)
	for _, def := range wbSettingsDefs {
		clickKey(t, tt, "category-"+def.id)
		if a.activeWorkbenchSettingsTab() != def.id {
			t.Fatalf("点左栏“%s”后 tab=%q，应为 %q", def.label, a.activeWorkbenchSettingsTab(), def.id)
		}
		for catID, m := range marker {
			has := tt.HasText(m)
			if catID == def.id && !has {
				t.Errorf("“%s”页里没有它自己的行 %q：%v", def.label, m, tt.Texts())
			}
			if catID != def.id && has {
				t.Errorf("“%s”页里出现了“%s”页的行 %q", def.label, wbCategoryLabel(catID), m)
			}
		}
		for _, g := range gone {
			if tt.HasText(g) {
				t.Errorf("“%s”页里出现了没有页面的行 %q", def.label, g)
			}
		}
	}
	for _, label := range []string{"职业", "快捷键"} {
		if tt.HasText(label) {
			t.Errorf("左栏不该再有“%s”", label)
		}
	}
}
