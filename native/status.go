package main

// 运行页的“状态”标签与共享设置行渲染（规格-界面接Go后台 3.2、4.6）：
// 统一使用 winshell.Kit 令牌与控件，无旧组件库依赖。

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"sumika-native/internal/api"
	"sumika-native/internal/envcheck"
	"sumika-native/internal/loadui"
	"sumika-native/internal/winshell"
)

func (a *app) statusGroup(c *ui.Context, title, hint string, fn func()) {
	k := a.kit(c)
	ui.Column(c).FillWidth().Gap(k.G.SpaceSmall).Children(func() {
		k.SectionHeading(c, title)
		if hint != "" {
			a.caption(c, hint).Wrap()
		}
		fn()
	})
}

func (a *app) statusRow(c *ui.Context, label, hint string, ctl func()) {
	k := a.kit(c)
	ui.Row(c).FillWidth().Gap(k.G.SpaceMedium).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(k.G.SpaceMicro).Children(func() {
			ui.Text(c, label).FontSize(k.G.LabelSize).FixedLineHeight(k.G.LabelLine).FontWeight(k.G.MediumWeight).TextColor(k.P.Ink).Wrap()
			if hint != "" {
				a.caption(c, hint).Wrap()
			}
		})
		if ctl != nil {
			ui.Row(c).Gap(k.G.SpaceSmall).AlignItems(ui.Center).Children(ctl)
		}
	})
}

// dataLocationInfo 给运行页的 statusBody 显示当前根目录与解析错误。
func (a *app) dataLocationInfo(c *ui.Context) {
	p := &a.location
	a.settingsGroup(c, "数据位置", func() {
		if p.err != nil {
			a.dangerCaption(c, p.err.Error()).Wrap()
			return
		}
		if p.current.Dir == "" {
			if !p.load.Loading() {
				p.load.Begin()
			}
			lv := p.load.View(c.Now())
			loadui.Wake(c, lv)
			loadui.Line(lv, "正在定位数据…", func(s string) ui.Element { return a.caption(c, s) })
			return
		}
		ui.Text(c, "当前根目录："+p.current.Dir).Selectable().Wrap()
		a.caption(c, "来源："+p.current.Source)
	})
}

// statusView 独立成页展示后台状态（主要供测试与诊断复用）。
func (a *app) statusView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Grow(1).Padding(t.Space(6), t.Space(8)).Gap(t.Space(6)).MaxWidth(860).Children(func() {
		a.pageHeader(c, "后台状态", "关掉窗口后台照常运行；退出要用托盘菜单", nil)
		a.statusBody(c)
	})
}

// statusBody 是后台状态页的内容；运行页的“状态”标签直接放它。
func (a *app) statusBody(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Gap(t.Space(6)).Children(func() {
		if a.demoMode {
			a.statusGroup(c, "数据", "", func() { a.statusRow(c, "演示数据", "全是编的，不碰任何库", nil) })
			return
		}
		h, rt := a.host, a.runtime
		a.statusGroup(c, "现在", "", func() {
			a.statusRow(c, phaseText(h.Phase), h.Reason, nil)
			if h.Account != "" {
				a.statusRow(c, "开始接收用的小号", h.Account, nil)
			} else if h.NoRecv != "" {
				a.statusRow(c, "不能开始接收", h.NoRecv, nil)
			}
			if rt.Connection != "" {
				a.statusRow(c, "QQ 连接", rt.Connection, nil)
			}
		})
		if len(h.StoreUnavailable) > 0 {
			a.statusGroup(c, "平台库没打开", "", func() {
				for _, line := range h.StoreUnavailable {
					a.statusRow(c, line, "", nil)
				}
			})
		}
		a.dataLocationInfo(c)
		if len(rt.Alerts.Items) > 0 {
			a.statusGroup(c, "没恢复的提醒", "", func() {
				for _, al := range rt.Alerts.Items {
					a.statusRow(c, al.Title, al.Body, nil)
				}
			})
		}
		if len(a.chars) > 0 {
			a.statusGroup(c, "角色", "", func() {
				for _, ch := range a.chars {
					hint := ch.Status
					if ch.Err != "" {
						hint = "读不到：" + ch.Err
					} else if ch.Model == "" {
						hint += " · 还没选模型"
					} else {
						hint += " · " + ch.Model
					}
					a.statusRow(c, ch.Name, hint, nil)
				}
			})
		}
		if a.status != "" {
			a.dangerCaption(c, a.status).Wrap()
		}
		a.envGroup(c, h.Env)
	})
}

// noSettingsPage 是不属于任何一页的键：表示“这个键现在没有页面”。
const noSettingsPage = -1

// settingPage 每个键归哪一页（返回 tabXxx，下标含义见 workbench_settings.go）。
func settingPage(key string) int {
	for _, p := range []string{"occupation", "shortcuts.", "tools."} {
		if strings.HasPrefix(key, p) {
			return noSettingsPage
		}
	}
	for _, g := range []struct {
		tab      int
		prefixes []string
	}{
		{tabLook, []string{"appearance."}},
		{tabModels, []string{"magpie.", "defaults.", "agent.", "characters.", "models."}},
		{tabMemory, []string{"memory.", "expression.", "vision.", "embed."}},
		{tabTools, []string{"web."}},
		{tabAccounts, []string{"qq.", "group.", "platform.", "plugins.", "reply."}},
		{tabNotify, []string{"notifications."}},
		{tabData, []string{"data.", "backup."}},
	} {
		for _, p := range g.prefixes {
			if strings.HasPrefix(key, p) {
				return g.tab
			}
		}
	}
	return tabData
}

// settingRow 渲染一项只读/诊断后台配置项，统一走 winshell.Kit 的 settingRowKit。
func (a *app) settingRow(c *ui.Context, it api.Result[api.Setting]) {
	s := it.Value
	name := s.Name
	if name == "" {
		name = s.Key
	}
	value, note, source := "", "", ""
	switch it.State {
	case api.Ready:
		value = s.Display(s.Value)
		source = s.SourceText()
		if s.Effective {
			if running := s.Display(s.EffectiveValue); running != value {
				note = "运行中：" + running
			}
		}
	case api.Unsupported:
		value = "还没启用"
		if s.Source == "runtime" {
			value = "还没接上"
		}
		if s.Configured {
			note = "配置里写了：" + s.Display(s.Value)
		}
	default:
		value = "读不到"
		if it.Err != nil {
			note = it.Err.Error()
		}
	}
	a.settingRowKit(c, a.kit(c), it, name, value, note, source)
}

// ───────────── 环境 ─────────────

// envGroup 是运行页“状态”里的“环境”一组（规格-环境自检 设计第 5 条）：只列不是正常的项，
// 下一步和影响折叠在各自那一行下面；全是正常时就一行。
func (a *app) envGroup(c *ui.Context, snap envcheck.Snapshot) {
	a.statusGroup(c, "环境", "命令行：sumika-ctl doctor", func() {
		if len(snap.Items) == 0 {
			a.statusRow(c, "环境检查还没跑完", "", nil)
			return
		}
		problems := 0
		for _, it := range snap.Items {
			if !envListed(it.State) {
				continue
			}
			problems++
			a.envItem(c, it)
		}
		if problems == 0 {
			a.statusRow(c, fmt.Sprintf("环境检查都正常（%d 项）", len(snap.Items)), "", nil)
		}
	})
}

func envListed(s envcheck.State) bool {
	return s == envcheck.Bad || s == envcheck.Warn || s == envcheck.Unknown
}

func envStateName(s envcheck.State) string {
	switch s {
	case envcheck.Bad:
		return "有问题"
	case envcheck.Warn:
		return "要注意"
	case envcheck.Unknown:
		return "不知道"
	}
	return ""
}

func envStateInk(c *ui.Context, s envcheck.State) ui.Color {
	t := c.Theme()
	switch s {
	case envcheck.Bad:
		return t.Danger
	case envcheck.Warn:
		return t.Warning
	}
	return t.TextMuted
}

// envItem 是一项：一行状态标记、名字和详情；点开通过 winshell.Kit.Disclose 展开下一步、影响和没找到的子项。
func (a *app) envItem(c *ui.Context, it envcheck.Item) {
	t := c.Theme()
	k := a.kit(c)
	if a.envOpen == nil {
		a.envOpen = map[string]bool{}
	}
	open := a.envOpen[it.ID]
	subs := envSubProblems(it.Sub)
	more := it.Next != "" || it.Affects != "" || len(subs) > 0
	e := ui.ButtonBase(c.Key("env-"+it.ID)).Label(it.Name).FillWidth().MinHeight(t.Space(6)).Gap(k.G.SpaceSmall).AlignItems(ui.Center).Padding(k.G.SpaceMicro, k.G.SpaceSmall).Radius(k.G.RadiusControl)
	if more {
		if e.Pressed() {
			e.Background(k.P.Press)
		} else if e.Hovered() {
			e.Background(k.P.Hover)
		}
		e.OnClick(func() { a.envOpen[it.ID] = !open })
	}
	e.Children(func() {
		ui.Text(c.Key("state"), envStateName(it.State)).FontSize(k.G.MetaSize).FixedLineHeight(k.G.MetaLine).TextColor(envStateInk(c, it.State)).SingleLine().Shrink(0)
		ui.Text(c.Key("name"), it.Name).FontWeight(k.G.MediumWeight).TextColor(k.P.Ink).SingleLine().Shrink(0)
		ui.Text(c.Key("detail"), it.Detail).TextColor(k.P.Muted).SingleLine().Grow(1).MinWidth(0).Tooltip(it.Detail)
		if more {
			deg := float32(0)
			if open {
				deg = 90
			}
			ui.Icon(c.Key("chevron"), winshell.IconRight).Size(k.G.IconSmall, k.G.IconSmall).Shrink(0).TextColor(k.P.Muted).Rotate(deg)
		}
	})
	k.Disclose(c, "env-more-"+it.ID, open, 0, func() {
		ui.Column(c.Key("more")).Gap(k.G.SpaceTight).Padding(k.G.SpaceTight, 0, k.G.SpaceTight, k.G.SpacePanel).Children(func() {
			if it.Next != "" {
				ui.Text(c, "下一步："+it.Next).TextColor(k.P.Ink).Wrap()
			}
			if it.Affects != "" {
				ui.Text(c, "影响："+it.Affects).TextColor(k.P.Muted).Wrap()
			}
			for _, sub := range subs {
				ui.Row(c.Key("sub-" + sub.Name)).FillWidth().MinHeight(t.Space(5)).Gap(k.G.SpaceSmall).AlignItems(ui.Center).Children(func() {
					ui.Text(c.Key("state"), envStateName(sub.State)).FontSize(k.G.MetaSize).FixedLineHeight(k.G.MetaLine).TextColor(envStateInk(c, sub.State)).Shrink(0)
					ui.Text(c.Key("name"), sub.Name).FontWeight(k.G.MediumWeight).TextColor(k.P.Ink).SingleLine().Shrink(0)
					ui.Text(c.Key("detail"), sub.Detail).TextColor(k.P.Muted).SingleLine().Grow(1).MinWidth(0).Tooltip(sub.Detail)
				})
			}
		})
	})
}

func envSubProblems(subs []envcheck.SubItem) []envcheck.SubItem {
	var out []envcheck.SubItem
	for _, sub := range subs {
		if envListed(sub.State) {
			out = append(out, sub)
		}
	}
	return out
}
