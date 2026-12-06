package main

// 新界面设置页的 6 个内容页（外观页在 workbench_settings.go）：
//   1. 链接解析（wbLinksPage）：默认打开，卡片化分组 + 18 站快速筛选 + 翻译模型下拉 + 进阶折叠
//   2. QQ 与接入（wbQQPage）：QQ 连接与运行（含与托盘同步的自动接收 / 开机自启开关）+ 接话与名单
//   3. 模型与角色（wbModelsPage）：服务商与角色 + 按场合思考 + 进阶上下文阈值与模型参数覆盖折叠
//   4. 记忆与提醒（wbMemoryPage）：隐藏 14 个死项的记忆与学习 + 陪伴通知与提醒 + 日历与天气（折叠免费接口）
//   5. 数据与系统（wbDataPage）：数据位置与密钥库 + 备份 + 诊断与开发者折叠（键名开关、调试死项开关、内置插件）
//   6. 工具与实验（wbToolsPage）：放行规则与审批 + 联网 + 定期任务 + 任务与审批通知
//
// 本文件严禁直接 import 任何旧组件库（CrychicUI / MewTypeUI / mygo-m3e），全部通过 winshell.Kit 渲染。

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/api"
	"sumika-native/internal/config"
	"sumika-native/internal/loadui"
	"sumika-native/internal/remotepick"
	"sumika-native/internal/winshell"
)

// ── 1. 链接解析 ──────────────────────────────────────────────────────────────

func (a *app) wbLinksPage(c *ui.Context, kit *winshell.Kit) {
	a.enterLinks()
	s := &a.linkSettings
	lv := s.load.View(c.Now())
	loadui.Wake(c, lv)

	// 真实窗口下预加载模型列表，让“翻译用的模型”下拉第一次点开就有选项
	if a.postFn == nil && !a.models.entered {
		if _, ok := a.reader.(api.ModelSettingsWriter); ok || a.demoMode || a.models.writer != nil {
			a.enterModels()
		}
	}

	if !s.loaded {
		kit.SettingGroup(c, "links-loading-group", "链接解析", func() {
			wbCardBody(c, kit, "links-loading-body", func() {
				message := "\u3000"
				if loadui.Visible(lv) {
					message = "正在读取链接解析设置…"
				}
				if s.note != "" {
					message = s.note
				}
				kit.Note(c, message, s.note != "")
			})
		})
		a.linkDialogs(c)
		return
	}

	e := s.view.Configured.Expand

	// Card 1：开关与会话名单
	kit.SettingGroup(c, "links-group-access", "开关与会话名单", func() {
		wbCardBody(c, kit, "links-access-body", func() {
			kit.Row(c, "setting-"+string(config.LinkEnabled), "自动展开", "按下方名单自动展开链接", func() {
				kit.SwitchValue(c, "setting-"+string(config.LinkEnabled)+"-switch", "自动展开", e.Enabled, s.busy, func(v bool) {
					a.linkJob(&api.LinkSettingsChange{Key: config.LinkEnabled, Bool: v})
				})
			})
			kit.Row(c, "setting-"+string(config.LinkContextEnabled), "给她看", "解析内容写入对话上下文", func() {
				kit.SwitchValue(c, "setting-"+string(config.LinkContextEnabled)+"-switch", "给她看", s.view.Configured.ContextEnabled, s.busy, func(v bool) {
					a.linkJob(&api.LinkSettingsChange{Key: config.LinkContextEnabled, Bool: v})
				})
			})
			listMode := 0
			listHint := "只在所选会话展开"
			if e.Mode == "blacklist" {
				listMode = 1
				listHint = "排除所选会话，其余展开"
			}
			kit.Row(c, "link-list-mode-row", "名单方式", listHint, func() {
				v := listMode
				if kit.SegmentWith(c, "link-list-mode", &v, []string{"白名单", "黑名单"}, winshell.SegmentOptions{Fit: true}) && !s.busy {
					if v == 1 {
						s.confirmBox.Open = true
						return
					}
					a.linkJob(&api.LinkSettingsChange{Key: config.LinkList, Mode: "whitelist", Conversations: slices.Clone(e.Conversations)})
				}
			})
			kit.ValueRow(c.Key("link-choose-convs"), "选择会话", fmt.Sprintf("已选 %d 个", len(e.Conversations)), true, s.busy, func() {
				s.listBox.Open = true
				s.query = ""
				s.dirty = true
				s.highlight = -1
				a.linkJob(nil)
			})
			kit.ValueRow(c.Key("link-refresh-convs"), "刷新本机会话目录", "", false, s.busy, func() {
				a.linkJob(nil)
			})
			kit.Break(c, "")
			senderModes := []string{config.SendersAll, config.SendersWhitelist, config.SendersBlacklist}
			senderLabels := []string{"全部", "白名单", "黑名单"}
			senderIdx := 0
			for i, m := range senderModes {
				if m == e.Senders.Mode {
					senderIdx = i
					break
				}
			}
			kit.Row(c, "link-senders-mode-row", "群触发发送者", "仅限群聊，主人始终允许", func() {
				v := senderIdx
				if kit.SegmentWith(c, "link-senders-mode", &v, senderLabels, winshell.SegmentOptions{Fit: true}) && !s.busy {
					if v >= 0 && v < len(senderModes) && senderModes[v] != e.Senders.Mode {
						a.linkJob(&api.LinkSettingsChange{Key: config.LinkSendersMode, Text: senderModes[v]})
					}
				}
			})
			if e.Senders.Mode != config.SendersAll {
				a.wbIDListEditor(c, kit, "link-senders-users", "输入允许或排除的 QQ 号", e.Senders.Users, s.busy, func(next []string) {
					a.linkJob(&api.LinkSettingsChange{Key: config.LinkSendersUsers, Users: next})
				})
			}
			if n := len(e.Senders.Groups); n > 0 {
				kit.Note(c, fmt.Sprintf("另有 %d 个群在配置中单独设了发送者规则，保存全局名单不会覆盖。", n), false)
			}
		})
	})

	// Card 2：网站与页面类型（含快速筛选 + 高频置顶 + 18 站手风琴）
	kit.SettingGroup(c, "links-group-sites", "网站与页面类型", func() {
		wbCardBody(c, kit, "links-sites-body", func() {
			a.linkPlatformsPage(c, kit, e)
		})
	})

	// Card 3：翻译与媒体（行内滑块/输入 + Stepper + 翻译模型 Picker，零数字弹窗）
	kit.SettingGroup(c, "links-group-media", "翻译与媒体", func() {
		wbCardBody(c, kit, "links-media-body", func() {
			a.linkToggle(c, "翻译外文正文", config.LinkTranslateEnabled, e.Translate.Enabled)
			a.wbLinkInlineText(c, kit, "翻译目标语言", "", "简体中文", config.LinkTranslateTarget, e.Translate.Target, kit.G.ControlWide*.65)
			a.wbLinkTranslateModelPicker(c, kit, e)
			kit.Row(c, "link-translate-retries-row", "翻译超时重试", "", func() {
				kit.Stepper(c, "link-translate-retries", "翻译超时重试", float64(e.Translate.Retries), winshell.StepperSpec{
					Min: 0, Max: 3, Step: 1, AllowZero: true, ZeroLabel: "不重试", Unit: "次", Disabled: s.busy,
				}, func(v float64) {
					n := max(0, min(3, int(math.Round(v))))
					if n != e.Translate.Retries && !s.busy {
						a.linkJob(&api.LinkSettingsChange{Key: config.LinkTranslateRetries, Int: n})
					}
				})
			})
			a.linkToggle(c, "下载视频", config.LinkVideoEnabled, e.Video.Enabled)
			imgMaxMB := max(1, min(20, e.ImageMaxMB))
			kit.SliderRowUnit(c, "link-image-max-mb", "单张图片上限", float64(imgMaxMB), winshell.SliderSpec{
				Min: 1, Max: 20, Step: 1, Unit: "MB", Ticks: true, CommitOnRelease: true, Disabled: s.busy,
			}, func(v float64) {
				n := max(1, min(20, int(math.Round(v))))
				if n != imgMaxMB && !s.busy {
					a.linkJob(&api.LinkSettingsChange{Key: config.LinkImageMaxMB, Int: n})
				}
			})
			kit.SliderRowUnit(c, "link-video-max-mb", "单个视频上限", float64(e.Video.MaxMB), winshell.SliderSpec{
				Stops:           sliderStopsWith([]float64{5, 10, 20, 50, 100, 200, 300, 500, 1000}, float64(e.Video.MaxMB)),
				Unit:            "MB",
				Ticks:           true,
				CommitOnRelease: true,
				Disabled:        s.busy,
			}, func(v float64) {
				n := max(1, min(1000, int(math.Round(v))))
				if n != e.Video.MaxMB && !s.busy {
					a.linkJob(&api.LinkSettingsChange{Key: config.LinkVideoMaxMB, Int: n})
				}
			})
			a.linkToggle(c, "识别裸 BV / av 号", config.LinkBareBiliID, e.BareBiliID)
		})
	})

	// Card 4：推文卡片与画师（全部立即热生效）
	kit.SettingGroup(c, "links-group-tweet", "推文卡片与画师", func() {
		wbCardBody(c, kit, "links-tweet-body", func() {
			a.linkToggle(c, "纯文字推文画成卡片", config.LinkTweetTextCard, e.TweetCard.TextOnly)
			tweetThemes := []string{config.TweetThemeAuto, config.TweetThemeLight, config.TweetThemeDark}
			tweetThemeCur := e.TweetCard.Theme
			if tweetThemeCur == "" {
				tweetThemeCur = config.TweetThemeAuto
			}
			themeIdx := 0
			for i, tm := range tweetThemes {
				if tm == tweetThemeCur {
					themeIdx = i
					break
				}
			}
			kit.Row(c, "link-tweet-theme-row", "推特卡片配色", "", func() {
				v := themeIdx
				if kit.SegmentWith(c, "link-tweet-theme", &v, []string{"自动", "浅色", "深色"}, winshell.SegmentOptions{Fit: true}) && !s.busy {
					if v >= 0 && v < len(tweetThemes) && tweetThemes[v] != tweetThemeCur {
						a.linkJob(&api.LinkSettingsChange{Key: config.LinkTweetCardTheme, Text: tweetThemes[v]})
					}
				}
			})
			artistModes := []string{config.ArtistCardAndOriginals, config.ArtistOriginalsOnly, config.ArtistOff}
			artistCur := e.Artist.EffectiveMode()
			artistIdx := 0
			for i, am := range artistModes {
				if am == artistCur {
					artistIdx = i
					break
				}
			}
			kit.Row(c, "link-artist-mode-row", "画师推文发法", "", func() {
				v := artistIdx
				if kit.SegmentWith(c, "link-artist-mode", &v, []string{"卡片+原图", "仅原图", "关"}, winshell.SegmentOptions{Fit: true}) && !s.busy {
					if v >= 0 && v < len(artistModes) && artistModes[v] != artistCur {
						a.linkJob(&api.LinkSettingsChange{Key: config.LinkArtistMode, Text: artistModes[v]})
					}
				}
			})
			kit.Row(c, "setting-"+string(config.LinkArtistAutoDetect), "自动发现候选画师", "记入待确认表，不自动生效", func() {
				kit.SwitchValue(c, "setting-"+string(config.LinkArtistAutoDetect)+"-switch", "自动发现候选画师", e.Artist.AutoDetect, s.busy, func(v bool) {
					a.linkJob(&api.LinkSettingsChange{Key: config.LinkArtistAutoDetect, Bool: v})
				})
			})
			a.linkToggle(c, "去掉结尾 #标签", config.LinkStripTrailingHashtags, e.Text.StripTrailingHashtags)
		})
	})

	// Disclose：进阶（发送策略、表情反馈与合并转发）
	kit.SettingGroup(c, "links-group-advanced", "", func() {
		wbCardBody(c, kit, "links-advanced-body", func() {
			kit.DisclosureRow(c, "links-advanced-toggle", "进阶：发送策略、表情反馈与合并转发", "上限、限速、代理与合并转发", s.advancedOpen, false, func() {
				s.advancedOpen = !s.advancedOpen
			}, nil)
			kit.Disclose(c, "links-advanced-disc", s.advancedOpen, kit.G.SpaceSmall, func() {
				maxLinks := max(1, min(20, e.MaxLinks))
				kit.SliderRowUnit(c, "link-max-links", "单条链接上限", float64(maxLinks), winshell.SliderSpec{
					Min: 1, Max: 20, Step: 1, Unit: "条", Ticks: true, CommitOnRelease: true, Disabled: s.busy,
				}, func(v float64) {
					n := max(1, min(20, int(math.Round(v))))
					if n != maxLinks && !s.busy {
						a.linkJob(&api.LinkSettingsChange{Key: config.LinkMaxLinks, Int: n})
					}
				})
				directMax := max(1, min(9, e.DirectImageMax))
				kit.Row(c, "link-direct-image-max", "直发图片上限", "超过自动走合并转发", func() {
					kit.SliderControl(c, "link-direct-image-max-ctl", "直发图片上限", float64(directMax), winshell.SliderSpec{
						Min: 1, Max: 9, Step: 1, Unit: "张", Ticks: true, CommitOnRelease: true, Disabled: s.busy,
					}, func(v float64) {
						n := max(1, min(9, int(math.Round(v))))
						if n != directMax && !s.busy {
							a.linkJob(&api.LinkSettingsChange{Key: config.LinkDirectImageMax, Int: n})
						}
					})
				})
				kit.Row(c, "link-tweet-max-height-row", "推特卡片高度封顶", "", func() {
					kit.Stepper(c, "link-tweet-max-height", "推特卡片高度封顶", float64(e.TweetCard.MaxHeight), winshell.StepperSpec{
						Min: 480, Max: 8000, Step: 160, AllowZero: true, ZeroLabel: "不封顶", Unit: "px", Disabled: s.busy,
					}, func(v float64) {
						n := int(math.Round(v))
						if n != 0 {
							n = max(480, min(8000, n))
						}
						if n != e.TweetCard.MaxHeight && !s.busy {
							a.linkJob(&api.LinkSettingsChange{Key: config.LinkTweetCardMaxHeight, Int: n})
						}
					})
				})
				a.linkToggle(c, "图被拒收后旋转重发一次", config.LinkRotateOnReject, e.RotateOnReject)
				a.linkToggle(c, "拼接后另附原图", config.LinkPanoramaOriginals, e.PanoramaOriginals)
				kit.SliderRowUnit(c, "link-translate-timeout", "翻译时限", float64(e.Translate.TimeoutSeconds), winshell.SliderSpec{
					Stops:           sliderStopsWith([]float64{5, 10, 15, 20, 30, 45, 60}, float64(e.Translate.TimeoutSeconds)),
					Unit:            "秒",
					Ticks:           true,
					CommitOnRelease: true,
					Disabled:        s.busy,
				}, func(v float64) {
					n := max(1, min(60, int(math.Round(v))))
					if n != e.Translate.TimeoutSeconds && !s.busy {
						a.linkJob(&api.LinkSettingsChange{Key: config.LinkTranslateTimeout, Int: n})
					}
				})
				kit.SliderRowUnit(c, "link-video-timeout", "视频下载超时", float64(e.Video.TimeoutSeconds), winshell.SliderSpec{
					Stops:           sliderStopsWith([]float64{15, 30, 60, 120, 180, 300, 600}, float64(e.Video.TimeoutSeconds)),
					Unit:            "秒",
					Ticks:           true,
					CommitOnRelease: true,
					Disabled:        s.busy,
				}, func(v float64) {
					n := max(1, min(600, int(math.Round(v))))
					if n != e.Video.TimeoutSeconds && !s.busy {
						a.linkJob(&api.LinkSettingsChange{Key: config.LinkVideoTimeout, Int: n})
					}
				})
				kit.Break(c, "")
				kit.SectionHeading(c, "发送确认与转发策略")
				echoMS := max(config.MinEchoWaitMS, min(config.MaxEchoWaitMS, e.Send.EchoWaitMS))
				kit.SliderRowUnit(c, "link-send-echo-wait", "等回声时间", float64(echoMS), winshell.SliderSpec{
					Stops:           sliderStopsWith([]float64{500, 1000, 2000, 3000, 5000, 8000, 10000}, float64(echoMS)),
					Ticks:           true,
					CommitOnRelease: true,
					Disabled:        s.busy,
					Format:          formatEchoWaitSeconds,
				}, func(v float64) {
					n := max(config.MinEchoWaitMS, min(config.MaxEchoWaitMS, int(math.Round(v))))
					if n != echoMS && !s.busy {
						a.linkJob(&api.LinkSettingsChange{Key: config.LinkSendEchoWaitMS, Int: n})
					}
				})
				a.linkToggle(c, "无回声时翻历史确认", config.LinkSendHistoryCheck, e.Send.HistoryCheck)
				a.linkToggle(c, "合并转发内嵌视频", config.LinkSendForwardVideo, e.Send.ForwardVideo)
				a.linkToggle(c, "合并转发引用推文", config.LinkSendForwardQuoteReply, e.Send.ForwardQuoteReply)
				kit.Break(c, "")
				kit.SectionHeading(c, "网络、限速与 X 线路（重启接收生效）")
				a.wbLinkInlineText(c, kit, "链接读取代理", "仅 http://，留空直连", "http://127.0.0.1:7897", config.LinkProxy, s.view.Configured.Proxy, kit.G.ControlWide)
				ratePM := max(1, min(600, s.view.Configured.Rate.PerMinute))
				kit.SliderRowUnit(c, "link-rate-per-minute", "每平台每分钟额度", float64(ratePM), winshell.SliderSpec{
					Stops:           sliderStopsWith([]float64{10, 20, 30, 60, 120, 240, 600}, float64(ratePM)),
					Unit:            "次/分",
					Ticks:           true,
					CommitOnRelease: true,
					Disabled:        s.busy,
				}, func(v float64) {
					n := max(1, min(600, int(math.Round(v))))
					if n != ratePM && !s.busy {
						a.linkJob(&api.LinkSettingsChange{Key: config.LinkRatePerMinute, Int: n})
					}
				})
				rateWait := max(0, min(120, s.view.Configured.Rate.MaxWaitSeconds))
				kit.SliderRowUnit(c, "link-rate-max-wait", "限速最长排队等待", float64(rateWait), winshell.SliderSpec{
					Stops:           sliderStopsWith([]float64{0, 15, 30, 45, 60, 90, 120}, float64(rateWait)),
					Ticks:           true,
					CommitOnRelease: true,
					Disabled:        s.busy,
					Format: func(v float64) string {
						n := int(math.Round(v))
						if n == 0 {
							return "不等"
						}
						return fmt.Sprintf("%d 秒", n)
					},
				}, func(v float64) {
					n := max(0, min(120, int(math.Round(v))))
					if n != rateWait && !s.busy {
						a.linkJob(&api.LinkSettingsChange{Key: config.LinkRateMaxWait, Int: n})
					}
				})
				fxSec := max(1, min(10, s.view.Configured.X.FXTimeoutSeconds))
				kit.SliderRowUnit(c, "link-x-fx-timeout", "推特 fx 线路时限", float64(fxSec), winshell.SliderSpec{
					Min: 1, Max: 10, Step: 1, Unit: "秒", Ticks: true, CommitOnRelease: true, Disabled: s.busy,
				}, func(v float64) {
					n := max(1, min(10, int(math.Round(v))))
					if n != fxSec && !s.busy {
						a.linkJob(&api.LinkSettingsChange{Key: config.LinkXFXTimeout, Int: n})
					}
				})
				a.linkToggle(c, "推特官方嵌入兜底", config.LinkXSyndication, s.view.Configured.X.Syndication)
				kit.Break(c, "")
				kit.SectionHeading(c, "状态提示与合并转发卡片")
				a.wbLinkInlineText(c, kit, "私聊开始状态", "", "留空不提示", config.LinkPrivateStatus, e.PrivateStatus, kit.G.ControlWide*.75)
				a.wbLinkInlineText(c, kit, "群开始表情编号", "", "留空不贴", config.LinkStartEmoji, e.StartEmoji, kit.G.ControlWide*.45)
				a.wbLinkInlineText(c, kit, "群完成表情编号", "", "留空不贴", config.LinkDoneEmoji, e.DoneEmoji, kit.G.ControlWide*.45)
				a.wbLinkInlineText(c, kit, "群失败表情编号", "", "留空不贴", config.LinkFailEmoji, e.FailEmoji, kit.G.ControlWide*.45)
				a.linkForwardPage(c, e)
			})
		})
	})

	if s.view.RunningReason != "" {
		kit.Note(c, s.view.RunningReason, false)
	}
	if s.view.DisabledReason != "" {
		kit.Note(c, s.view.DisabledReason, false)
	}
	if s.note != "" {
		kit.Note(c, s.note, true)
	}
	if s.busy && loadui.Visible(lv) {
		kit.Note(c, "正在保存或读取…", false)
	}
	a.linkDialogs(c)
}

// wbLinkTranslateModelPicker 用带搜索的分组下拉选翻译模型，替代旧版手打文本对话框。
func (a *app) wbLinkTranslateModelPicker(c *ui.Context, kit *winshell.Kit, e config.LinkExpand) {
	s := &a.linkSettings
	cur := e.Translate.Model
	shown := "跟后台模型"
	if cur != "" {
		shown = a.models.name(cur)
	}
	if s.translateModelOpen && !a.models.entered {
		a.enterModels()
	}
	pick := func(newID string) func() {
		return func() {
			if newID != cur && !s.busy {
				a.linkJob(&api.LinkSettingsChange{Key: config.LinkTranslateModel, Text: newID})
			}
		}
	}
	items := []winshell.MenuItem{
		{Label: "跟后台模型", Checked: cur == "", Action: pick("")},
	}
	items = append(items, a.models.modelMenuItems(cur, pick)...)
	kit.Row(c, "link-translate-model-row", "翻译用的模型", "默认跟随后台模型", func() {
		kit.Picker(c, "link-translate-model-picker", "翻译用的模型", shown, &s.translateModelOpen, &s.translateModelQuery, "搜索名称或供应商", items)
	})
}

func formatEchoWaitSeconds(ms float64) string {
	sec := math.Round(ms/100) / 10
	if sec == math.Trunc(sec) {
		return fmt.Sprintf("%.0f 秒", sec)
	}
	return fmt.Sprintf("%.1f 秒", sec)
}

// ── 2. QQ 与接入 ──────────────────────────────────────────────────────────────

func (a *app) wbQQPage(c *ui.Context, kit *winshell.Kit) {
	// Card 1：连接与运行（含与托盘菜单同步的两个桌面运行开关）
	kit.SettingGroup(c, "qq-group-conn", "连接与运行", func() {
		wbCardBody(c, kit, "qq-conn-body", func() {
			statusText := "未连接 QQ"
			tone := winshell.BadgeNeutral
			switch {
			case a.demoMode:
				statusText = "演示模式"
			case a.host.Phase == phaseReceiving:
				statusText = "接收中"
				tone = winshell.BadgeGood
			case a.host.Phase != "":
				statusText = phaseText(a.host.Phase)
			}
			connHint := a.runtime.Connection
			if a.host.Account != "" {
				if connHint != "" {
					connHint = "小号 " + a.host.Account + " · " + connHint
				} else {
					connHint = "小号 " + a.host.Account
				}
			}
			kit.Row(c, "qq-runtime-status", "QQ 连接状态", connHint, func() {
				kit.Badge(c, "qq-runtime-badge", statusText, tone)
			})

			// 启动后自动接收 QQ（与托盘菜单同步）
			autoOn, autoAvail := false, false
			if a.deskToggles.autoReceive != nil {
				autoOn, autoAvail = a.deskToggles.autoReceive()
			}
			autoHint := "启动后自动连上 QQ（与托盘同步）"
			if !autoAvail {
				if a.demoMode {
					autoHint = "演示模式下不改本机配置"
				} else {
					autoHint = "未找到数据目录"
				}
			}
			kit.Row(c, "desktop-auto-receive", "启动后自动接收 QQ", autoHint, func() {
				kit.SwitchValue(c, "desktop-auto-receive-switch", "启动后自动接收 QQ", autoOn, !autoAvail, func(v bool) {
					if a.deskToggles.setAutoReceive != nil {
						a.deskToggles.setAutoReceive(v)
					}
				})
			})

			// 开机自动启动（与托盘菜单同步）
			loginOn, loginAvail := false, false
			if a.deskToggles.openAtLogin != nil {
				loginOn, loginAvail = a.deskToggles.openAtLogin()
			}
			loginHint := "登录系统后后台自启（与托盘同步）"
			if !loginAvail {
				if a.demoMode {
					loginHint = "演示模式下不改开机自启"
				} else {
					loginHint = "当前环境不支持切换"
				}
			}
			kit.Row(c, "desktop-open-at-login", "开机自动启动", loginHint, func() {
				kit.SwitchValue(c, "desktop-open-at-login-switch", "开机自动启动", loginOn, !loginAvail, func(v bool) {
					if a.deskToggles.setOpenAtLogin != nil {
						a.deskToggles.setOpenAtLogin(v)
					}
				})
			})

			// 若已加载配置，顺带把 QQ 小号放在连接卡片里
			if a.real.State == api.Ready {
				a.wbSettingItemsOnly(c, kit, func(key string) bool {
					return key == "qq.accounts"
				})
			}
		})
	})

	// 接话、群聊发言、媒体与补录、进阶（有 SettingsRegistry 时提供完整行内控件；无注册表时退回只读行）
	if reg, ok := a.reader.(api.SettingsRegistry); ok {
		st := a.ensureReg(reg)
		w := &a.workbench.shell

		// Card 2：身份与接话
		kit.SettingGroup(c, "qq-group-access", "身份与接话", func() {
			wbCardBody(c, kit, "qq-access-body", func() {
				a.wbRegTextField(c, kit, reg, "qq.owner", "主人 QQ 号", "", "纯数字 QQ 号，留空未设", kit.G.ControlWide*.75, func(s string) (string, string) {
					if s == "" || isValidQQID(s) {
						return s, ""
					}
					return s, "主人 QQ 号须为正整数，留空表示未设"
				}, "")
				a.wbRegSwitch(c, kit, reg, "qq.reply", "QQ 私聊自动回复", "", false, false)
				a.wbRegSegment(c, kit, reg, "group.mode", "群聊默认开口档位", "", []string{"off", "dry", "speak"}, []string{"关闭", "试运行", "开口"}, "dry")
				freqRaw, freqKnown := st.floatVal("group.frequency", 0.3)
				freqPct := math.Round(max(0, min(1, freqRaw)) * 100)
				freqDisabled := st.busy || !freqKnown || st.readOnlyReason("group.frequency") != ""
				kit.Row(c, "setting-group.frequency", "群聊开口频率", st.hint("group.frequency", ""), func() {
					kit.SliderControl(c, "setting-group.frequency-ctl", "群聊开口频率", freqPct, winshell.SliderSpec{
						Min: 0, Max: 100, Step: 5, Ticks: true, CommitOnRelease: true, Disabled: freqDisabled,
						Format: func(v float64) string {
							n := int(math.Round(v))
							if n == 0 {
								return "仅主人@"
							}
							return fmt.Sprintf("%d%%", n)
						},
					}, func(v float64) {
						next := math.Round(max(0, min(100, v))) / 100
						if !freqDisabled && math.Abs(next-freqRaw) > 1e-6 {
							a.writeReg(reg, "group.frequency", next)
						}
					})
				})
				a.wbQQListRow(c, kit, reg, "qq.groups", "群白名单", "输入 QQ 群号")
				a.wbQQListRow(c, kit, reg, "qq.privateAllow", "私聊白名单", "输入私聊 QQ 号")
				if a.real.State == api.Ready {
					a.wbSettingItemsOnly(c, kit, func(key string) bool {
						return key == "reply.deny" || key == "plugins.sessions"
					})
				}
			})
		})

		// Card 3：媒体与补录
		kit.SettingGroup(c, "qq-group-media", "媒体与补录", func() {
			wbCardBody(c, kit, "qq-media-body", func() {
				a.wbRegSwitch(c, kit, reg, "qq.media.download", "下载 QQ 媒体", "保存图片、表情和视频", false, true)
				backfillOn := a.wbRegSwitch(c, kit, reg, "qq.backfill.enabled", "断线空档补录", "重连后补录离线消息", false, true)
				a.wbRegSwitch(c, kit, reg, "qq.backfill.groups", "补录群消息", "", !backfillOn, true)
				a.wbRegSwitch(c, kit, reg, "qq.forward.fetch", "取回合并转发", "", false, true)
			})
		})

		// Card 4：进阶（抖动、发送接管与外部媒体工具）
		kit.SettingGroup(c, "qq-group-advanced", "", func() {
			wbCardBody(c, kit, "qq-advanced-body", func() {
				kit.DisclosureRow(c, "qq-advanced-toggle", "进阶：抖动、发送接管与外部工具", "随机波动、Go 发送与 ffmpeg", w.qqAdvancedOpen, false, func() {
					w.qqAdvancedOpen = !w.qqAdvancedOpen
				}, nil)
				kit.Disclose(c, "qq-advanced-disc", w.qqAdvancedOpen, kit.G.SpaceSmall, func() {
					jitterRaw, jitterKnown := st.floatVal("group.jitter", 0.03)
					jitterPct := math.Round(max(0, min(0.2, jitterRaw)) * 100)
					jitterDisabled := st.busy || !jitterKnown || st.readOnlyReason("group.jitter") != ""
					kit.Row(c, "setting-group.jitter", "群聊开口抖动", st.hint("group.jitter", ""), func() {
						kit.SliderControl(c, "setting-group.jitter-ctl", "群聊开口抖动", jitterPct, winshell.SliderSpec{
							Min: 0, Max: 20, Step: 1, Unit: "%", Ticks: true, CommitOnRelease: true, Disabled: jitterDisabled,
						}, func(v float64) {
							next := math.Round(max(0, min(20, v))) / 100
							if !jitterDisabled && math.Abs(next-jitterRaw) > 1e-6 {
								a.writeReg(reg, "group.jitter", next)
							}
						})
					})
					a.wbRegSwitch(c, kit, reg, "qq.goSend", "Go 接管 QQ 发送", "", false, false)
					a.wbRegTextField(c, kit, reg, "qq.media.ffmpeg", "ffmpeg 路径", "", "留空自动查找", kit.G.ControlWide, nil, "")
					a.wbRegTextField(c, kit, reg, "qq.media.ffprobe", "ffprobe 路径", "", "留空自动查找", kit.G.ControlWide, nil, "")
					if a.showUnsupported && a.real.State == api.Ready {
						a.wbSettingItemsOnly(c, kit, func(key string) bool {
							return strings.HasPrefix(key, "platform.")
						})
					}
				})
			})
		})

		if st.hasRestartNeed("qq.", "group.") {
			kit.Note(c, "已保存，重新开始接收 QQ 后生效。", false)
		}
		return
	}

	// 无 SettingsRegistry（演示或只读快照）：退回只读展示，不摆假开关
	kit.SettingGroup(c, "qq-group-access", "接话与名单", func() {
		wbCardBody(c, kit, "qq-access-body", func() {
			a.wbSettingItems(c, kit, func(key string) bool {
				if key == "qq.accounts" || strings.HasPrefix(key, "qq.remoteApproval.") {
					return false
				}
				return strings.HasPrefix(key, "qq.") || strings.HasPrefix(key, "group.") || strings.HasPrefix(key, "reply.") || strings.HasPrefix(key, "plugins.") || strings.HasPrefix(key, "platform.")
			}, "演示模式：未连接真实 QQ 接话名单")
		})
	})
}

// ── 3. 模型与角色 ─────────────────────────────────────────────────────────────

func (a *app) wbModelsPage(c *ui.Context, kit *winshell.Kit) {
	a.enterModels()
	s := &a.models
	lv := s.load.View(c.Now())
	loadui.Wake(c, lv)

	// Card 1：服务商与角色（默认隐藏 3 个禁用死项：话题模型 / 话题压缩门槛 / 识图模型）
	kit.SettingGroup(c, "models-group-provider", "服务商与角色", func() {
		wbCardBody(c, kit, "models-provider-body", func() {
			address := s.readOnly("magpie.baseUrl").Value
			if address == "" {
				address = "未配置"
			}
			kit.Row(c, "models-magpie-url", "Magpie 地址", "", func() {
				kit.SettingValue(c, address)
			})
			status := "还没有读取模型列表"
			switch {
			case s.busy && !s.loaded:
				status = "\u3000"
				if loadui.Visible(lv) {
					status = "正在读取模型设置…"
				}
			case s.view.ModelsError != "":
				status = "连接失败，点这里重试"
			case !s.view.ModelsReadAt.IsZero():
				status = fmt.Sprintf("已连接，%d 个 · %s 读取", len(s.view.Models), s.view.ModelsReadAt.Local().Format("15:04"))
			case s.loaded && !s.view.ModelsEditable:
				status = s.view.ModelsDisabledReason
			}
			kit.ValueRow(c.Key("models-refresh-row"), "模型列表", status, false, s.busy || s.writer == nil, func() {
				a.modelJob(modelTarget{}, nil, true)
			})
			if s.view.ModelsError != "" {
				note := "连接失败：" + s.view.ModelsError
				if !s.view.ModelsReadAt.IsZero() {
					note += "；用的是 " + s.view.ModelsReadAt.Local().Format("15:04") + " 的缓存"
				}
				kit.Note(c, note, true)
			}
			if s.loadError != "" {
				kit.Note(c, s.loadError, true)
			}
			if !s.loaded {
				return
			}
			for _, ch := range s.view.Characters {
				name := ch.ID
				if character, ok := a.charOf(ch.ID); ok && character.Name != "" {
					name = character.Name
				}
				a.modelChoice(c, name+"的说话模型", modelTarget{field: config.CharacterModel, character: ch.ID})
				a.modelChoice(c, name+"的后台模型", modelTarget{field: config.CharacterBackground, character: ch.ID})
				if a.showUnsupported {
					kit.Row(c, "topic-"+ch.ID, name+"的话题模型", "", func() {
						kit.SettingValue(c, "话题还没做")
					})
				}
			}
			a.modelChoice(c, "全局后台模型", modelTarget{field: config.BackgroundModel})
			if a.showUnsupported {
				kit.Row(c, "vision-model-dead", "识图模型", "", func() {
					kit.SettingValue(c, "Go 还没做识图")
				})
			}
		})
	})

	if !s.loaded {
		a.modelDialogs(c)
		return
	}

	// Card 2：按场合思考（QQ 群聊 / QQ 私聊排在最前）
	kit.SettingGroup(c, "models-group-thinking", "按场合思考", func() {
		wbCardBody(c, kit, "models-thinking-body", func() {
			a.modelThinkingRow(c, "QQ 群聊思考", config.ThinkingGroup)
			a.modelThinkingRow(c, "QQ 私聊思考", config.ThinkingPrivate)
			a.modelThinkingRow(c, "本地思考", config.ThinkingLocal)
			a.modelThinkingRow(c, "后台思考", config.BackgroundThinking)
		})
	})

	// Disclose：进阶（上下文阈值与模型参数覆盖）
	kit.SettingGroup(c, "models-group-advanced", "", func() {
		wbCardBody(c, kit, "models-advanced-body", func() {
			kit.DisclosureRow(c, "models-advanced-toggle", "进阶：上下文阈值与模型参数覆盖", "压缩阈值与各模型上限", s.advancedOpen, false, func() {
				s.advancedOpen = !s.advancedOpen
			}, nil)
			kit.Disclose(c, "models-advanced-disc", s.advancedOpen, kit.G.SpaceSmall, func() {
				a.modelNumberRow(c, "上下文长度上限", config.ContextWindow)
				a.modelNumberRow(c, "留给回复和工具往返", config.ContextReserve)
				a.modelNumberRow(c, "压缩后保留的原文", config.ContextKeepTokens)
				a.modelNumberRow(c, "开始压缩的比例", config.ContextSoftRatio)
				a.modelNumberRow(c, "强制压缩的比例", config.ContextHardRatio)
				target := modelTarget{field: config.ContextAutoCompact}
				a.settingsToggle(c, target, "本地闲聊自动压缩", s.view.Configured.Context.AutoCompactChat, s.busy, func(value bool) {
					a.modelJob(target, &api.ModelSettingsChange{Field: target.field, Bool: &value}, false)
				})
				a.modelNote(c, s.reason(target), false)
				a.modelNote(c, s.notes[target], true)
				a.modelSavingNote(c, target)
				if a.showUnsupported {
					kit.Row(c, "topic-compact-dead", "话题压缩门槛", "", func() {
						kit.SettingValue(c, "话题还没做")
					})
				}
				kit.Break(c, "")
				a.modelLimitsSection(c)
			})
		})
	})

	a.modelDialogs(c)
}

// ── 4. 记忆与提醒 ─────────────────────────────────────────────────────────────

func (a *app) wbMemoryPage(c *ui.Context, kit *winshell.Kit) {
	// Card 1：记忆与学习（默认隐藏全部 14 个 fxNone 死项）
	kit.SettingGroup(c, "memory-group-live", "记忆与学习", func() {
		wbCardBody(c, kit, "memory-live-body", func() {
			a.wbSettingItems(c, kit, func(key string) bool {
				return strings.HasPrefix(key, "memory.") || strings.HasPrefix(key, "embed.") || strings.HasPrefix(key, "vision.") || strings.HasPrefix(key, "expression.")
			}, "演示模式：未连接真实记忆配置")
		})
	})

	// Card 2：提醒与陪伴通知（她的提问 / 提醒到点 + 提醒列表管理）
	kit.SettingGroup(c, "memory-group-reminders", "提醒与通知", func() {
		wbCardBody(c, kit, "memory-reminders-body", func() {
			if a.real.State == api.Ready {
				a.wbSettingItemsOnly(c, kit, func(key string) bool {
					return key == "notifications.question" || key == "notifications.reminder" ||
						(a.showUnsupported && (key == "notifications.alerts" || key == "notifications.autostart"))
				})
			}
			a.wbReminders(c, kit)
		})
	})

	// Card 3：日历与天气（所在地 + 免费接口收在 Disclose 里）
	a.enterLife()
	a.enterFreeAPI()
	kit.SettingGroup(c, "memory-group-life", "日历与天气", func() {
		wbCardBody(c, kit, "memory-life-body", func() {
			ls := &a.lifeSettings
			shown := ""
			if ls.view.Location.Set() {
				shown = ls.view.Location.Name
			}
			if ls.writer != nil {
				kit.Row(c, "life-location", "所在地", "默认天气城市（群内仅露城市）", func() {
					kit.RemotePicker(c, winshell.RemotePicker{
						Key: "life-place", State: &ls.pick, Value: shown, Empty: "没有设置", Placeholder: "搜索城市或地区", Busy: ls.busy,
						OnPick: func(p remotepick.Candidate) {
							if place, ok := p.Data.(api.Place); ok {
								loc := place.Location
								a.lifeSave(&loc)
							}
						},
						OnClear: func() { a.lifeSave(nil) },
					})
				})
			} else {
				val := shown
				if val == "" {
					val = "没有设置"
				}
				kit.Row(c, "life-location", "所在地", "默认天气城市（群内仅露城市）", func() {
					kit.SettingValue(c, val)
				})
			}
			if ls.note != "" {
				kit.Note(c, ls.note, true)
			}

			fs := &a.linkSettings.free
			flv := fs.load.View(c.Now())
			loadui.Wake(c, flv)
			kit.DisclosureRow(c, "memory-freeapi-toggle", "免费接口（天气、节假日、汇率）", "状态、限额与检测", fs.expanded, false, func() {
				fs.expanded = !fs.expanded
			}, nil)
			kit.Disclose(c, "memory-freeapi-disc", fs.expanded, kit.G.SpaceSmall, func() {
				if !fs.loaded {
					msg := "\u3000"
					if loadui.Visible(flv) {
						msg = "正在读取免费接口…"
					}
					if fs.note != "" {
						msg = fs.note
					}
					kit.Note(c, msg, fs.note != "")
					return
				}
				a.freeAPIBody(c, flv)
			})
		})
	})
	a.freeAPIDialog(c)
}

// ── 5. 数据与系统 ─────────────────────────────────────────────────────────────

func (a *app) wbDataPage(c *ui.Context, kit *winshell.Kit) {
	w := &a.workbench.shell

	// Card 1：数据位置与密钥库
	kit.SettingGroup(c, "data-group-location", "数据位置与密钥库", func() {
		wbCardBody(c, kit, "data-location-body", func() {
			a.wbDataLocation(c, kit)
			a.secretsGroup(c)
		})
	})

	// Card 2：备份
	kit.SettingGroup(c, "data-group-backup", "备份", func() {
		wbCardBody(c, kit, "data-backup-body", func() {
			a.wbSettingItems(c, kit, func(key string) bool {
				return strings.HasPrefix(key, "backup.")
			}, "演示模式：未连接真实备份配置")
		})
	})

	// Card 3：诊断与开发者（Disclose）
	kit.SettingGroup(c, "data-group-diag", "", func() {
		wbCardBody(c, kit, "data-diag-body", func() {
			kit.DisclosureRow(c, "data-diag-toggle", "诊断与开发者", "键名、调试项与内置插件", w.diagOpen, false, func() {
				w.diagOpen = !w.diagOpen
			}, nil)
			kit.Disclose(c, "data-diag-disc", w.diagOpen, kit.G.SpaceSmall, func() {
				kit.Row(c, "setting-detail-row", "显示配置键名和来源", "行下显示配置键名与来源路径", func() {
					kit.Switch(c, "setting-detail", "显示配置键名和来源", &a.realDetail)
				})
				kit.Row(c, "setting-unsupported-row", "显示尚未启用 / 未接上的设置项", "调试用：显示暂未启用的占位项", func() {
					kit.Switch(c, "setting-unsupported", "显示尚未启用 / 未接上的设置项", &a.showUnsupported)
				})
				if a.real.State == api.Ready {
					a.wbSettingItemsOnly(c, kit, func(key string) bool {
						return settingPage(key) == tabData && !strings.HasPrefix(key, "backup.")
					})
				}
				// 18 个内置插件收在紧凑的 SettingCollapsed 里
				if w.diagOpen && !a.linkSettings.entered {
					a.enterLinks()
				}
				plugins := a.linkSettings.view.Plugins
				if len(plugins) > 0 {
					kit.SettingCollapsed(c, "builtin-plugins", fmt.Sprintf("内置插件（共 %d 个，只读）", len(plugins)), plugins, &w.pluginsOpen, 3)
				} else if a.demoMode {
					kit.Note(c, "内置插件列表在正式后台模式下读取。", false)
				}
			})
		})
	})
}

// wbDataLocation 用 winshell.Kit 画数据根目录信息与修改入口（不依赖旧 CrychicUI）。
func (a *app) wbDataLocation(c *ui.Context, kit *winshell.Kit) {
	p := &a.location
	if p.err != nil {
		kit.Note(c, p.err.Error(), true)
		return
	}
	if p.current.Dir == "" {
		if a.demoMode {
			kit.Row(c, "data-root-demo", "当前根目录", "演示数据仅存内存", func() {
				kit.SettingValue(c, "演示模式")
			})
			return
		}
		if !p.load.Loading() {
			p.load.Begin()
		}
		lv := p.load.View(c.Now())
		loadui.Wake(c, lv)
		loadui.Line(lv, "正在定位数据…", func(s string) ui.Element {
			return ui.Text(c, s).FontSize(kit.G.MetaSize).FixedLineHeight(kit.G.MetaLine).TextColor(kit.P.Muted)
		})
		return
	}
	kit.Row(c, "data-root-current", "当前根目录", "来源："+p.current.Source, func() {
		ui.Text(c.Key("data-root-dir"), p.current.Dir).FontSize(kit.G.LabelSize).FixedLineHeight(kit.G.LabelLine).TextColor(kit.P.Muted).Selectable().Wrap()
	})
	if a.demoMode || p.save == nil {
		return
	}
	kit.Row(c, "data-root-edit-row", "重启后使用的根目录", "留空用程序目录，重启生效", func() {
		kit.TextField(c, "data-root", &p.edit, "根目录路径").Width(kit.G.ControlWide)
		kit.Button(c, "data-save", "保存数据位置", true, p.busy, func() {
			p.busy, p.notice = true, "正在保存…"
			p.save(p.edit)
		})
	})
	if p.notice != "" {
		kit.Note(c, p.notice, strings.HasPrefix(p.notice, "保存失败"))
	}
}

// ── 6. 工具与实验 ─────────────────────────────────────────────────────────────

func (a *app) wbToolsPage(c *ui.Context, kit *winshell.Kit) {
	// Card 1：放行规则与审批（含 tools.* 有效项 + qq.remoteApproval.*）
	kit.SettingGroup(c, "tools-group-approval", "放行规则与审批", func() {
		wbCardBody(c, kit, "tools-approval-body", func() {
			drawn := a.wbApprovalRules(c, kit)
			if drawn {
				kit.Break(c, "")
			}
			a.wbSettingItems(c, kit, func(key string) bool {
				return strings.HasPrefix(key, "tools.") || strings.HasPrefix(key, "qq.remoteApproval.")
			}, "演示模式：未连接真实工具审批配置")
		})
	})

	// Card 2：联网（搜索与网页读取顺序）
	if _, ok := a.reader.(api.SettingsRegistry); ok {
		kit.SettingGroup(c, "tools-group-web", "联网", func() {
			wbCardBody(c, kit, "tools-web-body", func() {
				a.wbWebOrder(c, kit)
			})
		})
	}

	// Card 3：定期任务
	kit.SettingGroup(c, "tools-group-loops", "定期任务", func() {
		wbCardBody(c, kit, "tools-loops-body", func() {
			a.wbLoops(c, kit)
		})
	})

	// Card 4：任务与审批通知（目标 / 定期任务 / 等你批准）
	kit.SettingGroup(c, "tools-group-notify", "任务与审批通知", func() {
		wbCardBody(c, kit, "tools-notify-body", func() {
			a.wbSettingItems(c, kit, func(key string) bool {
				return key == "notifications.goal" || key == "notifications.loop" || key == "notifications.approval"
			}, "演示模式：未连接真实通知开关")
		})
	})
}

// ── 通用只读/可写注册表行渲染（默认隐藏 api.Unsupported 死项） ───────────────────

// wbSettingItems 处理 a.real 的加载、错误、演示空态，并渲染匹配 match 的设置项。
func (a *app) wbSettingItems(c *ui.Context, kit *winshell.Kit, match func(key string) bool, demoNote string) {
	r := a.real
	switch {
	case a.demoMode && r.State != api.Ready:
		kit.Note(c, demoNote, false)
		return
	case r.State == "" || r.State == api.Loading:
		if !a.realLoad.Loading() {
			a.realLoad.Begin()
		}
		rv := a.realLoad.View(c.Now())
		loadui.Wake(c, rv)
		loadui.Line(rv, "正在读配置…", func(s string) ui.Element {
			return ui.Text(c, s).FontSize(kit.G.MetaSize).FixedLineHeight(kit.G.MetaLine).TextColor(kit.P.Muted)
		})
		return
	case r.State != api.Ready:
		msg := "读不到设置"
		if r.Err != nil {
			msg += "：" + r.Err.Error()
		}
		kit.Note(c, msg, true)
		return
	}
	if a.wbSettingItemsOnly(c, kit, match) == 0 {
		kit.Note(c, "这一组目前没有已启用的配置项。", false)
	}
}

// wbSettingItemsOnly 只遍历已就绪的 a.real 并渲染匹配项，返回实际画出的行数。
// 默认隐藏所有 api.Unsupported（fxNone / 还没启用 / 还没接上）行，除非开启了开发者调试开关 a.showUnsupported。
func (a *app) wbSettingItemsOnly(c *ui.Context, kit *winshell.Kit, match func(key string) bool) int {
	n := 0
	for _, it := range a.real.Value.Items.Items {
		key := it.Value.Key
		if settingPage(key) == noSettingsPage || !match(key) {
			continue
		}
		if it.State == api.Unsupported && !a.showUnsupported {
			continue
		}
		n++
		if key == remoteApprovalKey && a.remoteApprovalRow(c, it) {
			continue
		}
		if key == remoteApprovalAwayKey && a.remoteApprovalAwayRow(c, kit, it) {
			continue
		}
		if isNotifyKey(key) && a.notifyRow(c, it) {
			continue
		}
		a.settingRow(c, it)
		if key == embedBackendKey {
			a.embedMissingBlock(c)
		}
	}
	return n
}
