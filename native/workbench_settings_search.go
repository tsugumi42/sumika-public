package main

// 新界面设置页的跨分类真实搜索（workbench_settings_search.go）：
// 汇总三类来源：
//   1. 7 个新分类里的界面设置项（含所在 Disclose 折叠区标记，点击时自动展开）
//   2. 18 个链接解析网站与页面类型（含 B站 / 推特 / 油管 / P站 等常见简称，点击时自动预筛并展开该站）
//   3. internal/settingsreg 注册表里的中文名、说明与别名（默认跳过 fxNone 死项，开启调试开关时纳入）
//
// 本文件不直接 import 任何旧组件库，只依赖标准库与内部包。

import (
	"slices"
	"sort"
	"strings"
	"sync"

	"sumika-native/internal/settingsreg"
	"sumika-native/internal/winshell"
)

type wbSearchEntry struct {
	id            string
	title         string
	categoryID    string
	categoryLabel string
	snippet       string
	aliases       []string
	keywords      string // 预转小写的检索串（说明、键名、别名、页面类型）
	key           string // 对应 settingsreg 的键（用于去重与合并注册表别名）
	section       string // 点击后自动展开的 Disclose 区域
	siteID        string // 若命中 18 个链接解析站点，记录站点 ID
	siteLabel     string // 站点显示名，点击后填入快速筛选框
	inert         bool   // 是否为 fxNone 死项
	commonGroup   bool   // 属于“常用”组时同分略优先
}

const (
	wbSecLinkAdvanced  = "link-advanced"
	wbSecLinkForward   = "link-forward"
	wbSecQQAdvanced    = "qq-advanced"
	wbSecModelAdvanced = "model-advanced"
	wbSecMemoryFreeAPI = "memory-freeapi"
	wbSecDataDiag      = "data-diag"
	wbSecDataPlugins   = "data-plugins"
)

var (
	wbSearchOnce  sync.Once
	wbSearchIndex []wbSearchEntry
)

func wbCategoryLabel(id string) string {
	if d, ok := wbCatDef(id); ok {
		return d.label
	}
	return ""
}

func wbIsCommonCategory(id string) bool {
	if d, ok := wbCatDef(id); ok {
		return d.group == "常用"
	}
	return false
}

// wbCategoryForRegKey 把 settingsreg 键映射到新界面的 7 个分类与可选折叠区。
func wbCategoryForRegKey(key string) (catID, section string) {
	if settingPage(key) == noSettingsPage {
		return "", ""
	}
	switch {
	case strings.HasPrefix(key, "linkReader.expand.forward."):
		return wbCatLinks, wbSecLinkForward
	case strings.HasPrefix(key, "linkReader.expand.send.") ||
		strings.HasPrefix(key, "linkReader.rate.") ||
		strings.HasPrefix(key, "linkReader.x.") ||
		key == "linkReader.proxy" ||
		key == "linkReader.expand.tweetCard.maxHeight" ||
		key == "linkReader.expand.directImageMax" ||
		key == "linkReader.expand.maxLinks" ||
		key == "linkReader.expand.rotateOnReject" ||
		key == "linkReader.expand.panoramaOriginals" ||
		key == "linkReader.expand.translate.timeoutSeconds" ||
		key == "linkReader.expand.video.timeoutSeconds" ||
		key == "linkReader.expand.privateStatus" ||
		key == "linkReader.expand.startEmoji" ||
		key == "linkReader.expand.doneEmoji" ||
		key == "linkReader.expand.failEmoji":
		return wbCatLinks, wbSecLinkAdvanced
	case strings.HasPrefix(key, "linkReader."):
		return wbCatLinks, ""
	case strings.HasPrefix(key, "qq.remoteApproval."):
		return wbCatTools, ""
	case key == "group.jitter" || key == "qq.goSend" || key == "qq.media.ffmpeg" || key == "qq.media.ffprobe":
		return wbCatQQ, wbSecQQAdvanced
	case strings.HasPrefix(key, "qq.") || strings.HasPrefix(key, "group.") || strings.HasPrefix(key, "reply.") || strings.HasPrefix(key, "plugins.") || strings.HasPrefix(key, "platform."):
		return wbCatQQ, ""
	case strings.HasPrefix(key, "agent.context.") || strings.HasPrefix(key, "modelMeta."):
		return wbCatModels, wbSecModelAdvanced
	case strings.HasPrefix(key, "magpie.") || strings.HasPrefix(key, "defaults.") || strings.HasPrefix(key, "agent.") || strings.HasPrefix(key, "characters.") || strings.HasPrefix(key, "models.") || strings.HasPrefix(key, "providers."):
		return wbCatModels, ""
	case strings.HasPrefix(key, "appearance."):
		return wbCatAppearance, ""
	case strings.HasPrefix(key, "memory.") || strings.HasPrefix(key, "embed.") || strings.HasPrefix(key, "vision.") || strings.HasPrefix(key, "expression.") || strings.HasPrefix(key, "reminders."):
		return wbCatMemory, ""
	case key == "notifications.question" || key == "notifications.reminder" || key == "notifications.alerts" || key == "notifications.autostart":
		return wbCatMemory, ""
	case strings.HasPrefix(key, "notifications."):
		return wbCatTools, ""
	case strings.HasPrefix(key, "tools.") || strings.HasPrefix(key, "web.") || strings.HasPrefix(key, "skills.") || strings.HasPrefix(key, "subagents."):
		return wbCatTools, ""
	case strings.HasPrefix(key, "backup."):
		return wbCatData, ""
	case strings.HasPrefix(key, "data.") || key == "dataDir" || strings.HasPrefix(key, "logs.") || strings.HasPrefix(key, "watchdog.") || strings.HasPrefix(key, "selfcheck."):
		return wbCatData, wbSecDataDiag
	}
	return wbCatData, wbSecDataDiag
}

func buildWbSearchIndex() []wbSearchEntry {
	curated := []wbSearchEntry{
		// 1. 链接解析
		{id: "links-enabled", title: "自动展开", categoryID: wbCatLinks, snippet: "自动展开群聊和私聊里的链接", key: "linkReader.expand.enabled", aliases: []string{"链接解析", "链接自动展开", "自动展开链接"}},
		{id: "links-context", title: "给她看", categoryID: wbCatLinks, snippet: "把链接解析内容加入对话上下文", key: "linkReader.context.enabled", aliases: []string{"链接上下文", "给模型看链接"}},
		{id: "links-list-mode", title: "名单方式（白名单 / 黑名单）", categoryID: wbCatLinks, snippet: "选择展开链接的会话白名单或黑名单模式", key: "linkReader.expand.mode", aliases: []string{"白名单", "黑名单", "展开名单", "会话白名单"}},
		{id: "links-conversations", title: "选择会话", categoryID: wbCatLinks, snippet: "勾选允许或排除自动展开链接的 QQ 会话", key: "linkReader.expand.conversations", aliases: []string{"展开会话", "会话名单", "白名单会话"}},
		{id: "links-senders-mode", title: "群触发发送者（全部 / 白名单 / 黑名单）", categoryID: wbCatLinks, snippet: "控制群里谁发的链接能触发展开，主人始终允许", key: "linkReader.expand.senders.mode", aliases: []string{"发送者名单", "群发送者", "谁发的链接", "触发名单"}},
		{id: "links-senders-users", title: "发送者 QQ 名单", categoryID: wbCatLinks, snippet: "配置群内允许或排除触发展开的 QQ 号列表", key: "linkReader.expand.senders.users", aliases: []string{"发送者QQ号", "白名单QQ", "黑名单QQ"}},
		{id: "links-translate-on", title: "翻译外文正文", categoryID: wbCatLinks, snippet: "自动翻译外文帖子正文", key: "linkReader.expand.translate.enabled", aliases: []string{"翻译", "外文翻译", "链接翻译"}},
		{id: "links-translate-target", title: "翻译目标语言", categoryID: wbCatLinks, snippet: "链接翻译的目标语言", key: "linkReader.expand.translate.target", aliases: []string{"翻译语言", "目标语言", "翻译成什么语言"}},
		{id: "links-translate-model", title: "翻译用的模型", categoryID: wbCatLinks, snippet: "默认跟随后台模型", key: "linkReader.expand.translate.model", aliases: []string{"翻译模型"}},
		{id: "links-translate-retries", title: "翻译超时重试", categoryID: wbCatLinks, snippet: "翻译超时后自动重试次数（0 不重试）", key: "linkReader.expand.translate.retries", aliases: []string{"翻译重试", "重试次数"}},
		{id: "links-video-on", title: "下载视频", categoryID: wbCatLinks, snippet: "展开链接时下载并发送视频", key: "linkReader.expand.video.enabled", aliases: []string{"视频下载", "链接视频"}},
		{id: "links-image-max", title: "单张图片上限", categoryID: wbCatLinks, snippet: "单张图片体积上限（MB）", key: "linkReader.expand.imageMaxMB", aliases: []string{"图片上限", "图片大小", "MB"}},
		{id: "links-video-max", title: "单个视频上限", categoryID: wbCatLinks, snippet: "单个视频体积上限（MB）", key: "linkReader.expand.video.maxMB", aliases: []string{"视频上限", "视频大小", "MB"}},
		{id: "links-bare-bv", title: "识别裸 BV / av 号", categoryID: wbCatLinks, snippet: "直接识别 BV / av 号解析 B 站视频", key: "linkReader.expand.bareBiliID", aliases: []string{"B站", "BV号", "av号", "裸BV"}},
		{id: "links-tweet-card", title: "纯文字推文画成卡片", categoryID: wbCatLinks, snippet: "纯文字推文画成卡片直发", key: "linkReader.expand.tweetCard.textOnly", aliases: []string{"推文卡片", "推特卡片", "纯文字推文"}},
		{id: "links-tweet-theme", title: "推特卡片配色", categoryID: wbCatLinks, snippet: "自动按昼夜切换，或固定浅色 / 深色", key: "linkReader.expand.tweetCard.theme", aliases: []string{"卡片配色", "推特主题", "浅色深色"}},
		{id: "links-artist-mode", title: "画师推文发法", categoryID: wbCatLinks, snippet: "选择卡片+原图、仅原图或关闭特殊处理", key: "linkReader.expand.artist.mode", aliases: []string{"画师", "画师原图", "原图模式"}},
		{id: "links-artist-detect", title: "自动发现候选画师", categoryID: wbCatLinks, snippet: "展开原创带图推文时记入待确认画师表", key: "linkReader.expand.artist.autoDetect", aliases: []string{"候选画师", "发现画师"}},
		{id: "links-strip-hashtags", title: "去掉结尾 #标签", categoryID: wbCatLinks, snippet: "自动清理帖子正文结尾连续的话题标签", key: "linkReader.expand.text.stripTrailingHashtags", aliases: []string{"话题标签", "hashtag", "去标签"}},
		// 链接解析 · 进阶折叠
		{id: "links-max-links", title: "单条链接上限", categoryID: wbCatLinks, snippet: "进阶：每条消息最多展开的链接数", key: "linkReader.expand.maxLinks", section: wbSecLinkAdvanced, aliases: []string{"链接上限", "单条最多链接", "每条消息最多几个链接"}},
		{id: "links-direct-image-max", title: "直发图片上限", categoryID: wbCatLinks, snippet: "进阶：直接发送的图片张数上限，超过走合并转发", key: "linkReader.expand.directImageMax", section: wbSecLinkAdvanced, aliases: []string{"直发图数", "合并转发图数", "图片张数"}},
		{id: "links-tweet-max-height", title: "推特卡片高度封顶", categoryID: wbCatLinks, snippet: "进阶：推特卡片最大像素高度（0 不封顶）", key: "linkReader.expand.tweetCard.maxHeight", section: wbSecLinkAdvanced, aliases: []string{"卡片高度", "高度封顶", "长推文"}},
		{id: "links-rotate", title: "图被拒收后旋转重发一次", categoryID: wbCatLinks, snippet: "进阶：被 QQ 拒收时旋转 180° 重试", key: "linkReader.expand.rotateOnReject", section: wbSecLinkAdvanced, aliases: []string{"转图重发", "旋转重发"}},
		{id: "links-panorama", title: "拼接后另附原图", categoryID: wbCatLinks, snippet: "进阶：拆图拼回后附带原图", key: "linkReader.expand.panoramaOriginals", section: wbSecLinkAdvanced, aliases: []string{"原图", "拼接原图"}},
		{id: "links-translate-timeout", title: "翻译时限", categoryID: wbCatLinks, snippet: "进阶：链接翻译超时时间（秒）", key: "linkReader.expand.translate.timeoutSeconds", section: wbSecLinkAdvanced, aliases: []string{"翻译超时", "翻译时限"}},
		{id: "links-video-timeout", title: "视频下载超时", categoryID: wbCatLinks, snippet: "进阶：链接视频下载超时（秒）", key: "linkReader.expand.video.timeoutSeconds", section: wbSecLinkAdvanced, aliases: []string{"视频超时", "单个视频超时"}},
		{id: "links-send-echo", title: "等回声时间", categoryID: wbCatLinks, snippet: "进阶：发包未确认送达时等待回声的秒数", key: "linkReader.expand.send.echoWaitMS", section: wbSecLinkAdvanced, aliases: []string{"回声", "送达确认", "回声等待"}},
		{id: "links-send-history", title: "无回声时翻历史确认", categoryID: wbCatLinks, snippet: "进阶：等不到回声时翻查一次消息历史核实", key: "linkReader.expand.send.historyCheck", section: wbSecLinkAdvanced, aliases: []string{"历史核实", "翻历史"}},
		{id: "links-send-fwd-video", title: "合并转发内嵌视频", categoryID: wbCatLinks, snippet: "进阶：合并转发时尝试内嵌视频，失败自动单发", key: "linkReader.expand.send.forwardVideo", section: wbSecLinkAdvanced, aliases: []string{"转发视频", "内嵌视频"}},
		{id: "links-send-fwd-quote", title: "合并转发引用推文", categoryID: wbCatLinks, snippet: "进阶：合并转发中用 QQ 引用指向被引推文节点", key: "linkReader.expand.send.forwardQuoteReply", section: wbSecLinkAdvanced, aliases: []string{"引用推文", "转发引用"}},
		{id: "links-proxy", title: "链接读取代理", categoryID: wbCatLinks, snippet: "进阶：链接取数使用的 HTTP 代理（留空直连，重启接收生效）", key: "linkReader.proxy", section: wbSecLinkAdvanced, aliases: []string{"代理", "网络代理", "链接代理", "proxy"}},
		{id: "links-rate-per-minute", title: "每平台每分钟额度", categoryID: wbCatLinks, snippet: "进阶：每平台每分钟链接取数上限，用满排队（重启接收生效）", key: "linkReader.rate.perMinute", section: wbSecLinkAdvanced, aliases: []string{"限速", "取数额度", "每分钟请求"}},
		{id: "links-rate-max-wait", title: "限速最长排队等待", categoryID: wbCatLinks, snippet: "进阶：额度用满时最多排队等待秒数（重启接收生效）", key: "linkReader.rate.maxWaitSeconds", section: wbSecLinkAdvanced, aliases: []string{"排队等待", "限速等待"}},
		{id: "links-x-fx-timeout", title: "推特 fx 线路时限", categoryID: wbCatLinks, snippet: "进阶：推特 fx 主线路超时秒数（重启接收生效）", key: "linkReader.x.fxTimeoutSeconds", section: wbSecLinkAdvanced, aliases: []string{"fx超时", "推特线路"}},
		{id: "links-x-syndication", title: "推特官方嵌入兜底", categoryID: wbCatLinks, snippet: "进阶：主线路失败时尝试推特官方嵌入接口（重启接收生效）", key: "linkReader.x.syndication", section: wbSecLinkAdvanced, aliases: []string{"官方嵌入", "syndication", "推特兜底"}},
		{id: "links-private-status", title: "私聊开始状态", categoryID: wbCatLinks, snippet: "进阶：私聊开始解析时的提示文字", key: "linkReader.expand.privateStatus", section: wbSecLinkAdvanced, aliases: []string{"私聊提示"}},
		{id: "links-emoji", title: "群开始 / 完成 / 失败表情编号", categoryID: wbCatLinks, snippet: "进阶：群聊解析链接时贴的表情回应编号", key: "linkReader.expand.startEmoji", section: wbSecLinkAdvanced, aliases: []string{"表情反馈", "群表情", "回应表情", "表情编号"}},
		{id: "links-forward", title: "合并转发 · 节点名和卡片文字", categoryID: wbCatLinks, snippet: "进阶：自定义合并转发节点名、标题、摘要与卡片预览", key: "linkReader.expand.forward.nodeName", section: wbSecLinkForward, aliases: []string{"合并转发", "转发卡片", "节点名", "卡片预览", "转发"}},

		// 2. QQ 与接入
		{id: "qq-auto-receive", title: "启动后自动接收 QQ", categoryID: wbCatQQ, snippet: "启动 Sumika 后自动连上 QQ 开始接收，与托盘菜单同步", aliases: []string{"自动接收", "自动接收QQ", "启动接收", "托盘"}},
		{id: "qq-open-at-login", title: "开机自动启动", categoryID: wbCatQQ, snippet: "登录 Windows 后自动在后台启动，与托盘菜单同步", aliases: []string{"开机自启", "开机启动", "自启动", "托盘"}},
		{id: "qq-accounts", title: "QQ 小号", categoryID: wbCatQQ, snippet: "哪个 QQ 号交给哪个角色", key: "qq.accounts", aliases: []string{"QQ账号", "小号", "协议端"}},
		{id: "qq-owner", title: "主人 QQ 号", categoryID: wbCatQQ, snippet: "识别主人身份的 QQ 号，留空表示未设", key: "qq.owner", aliases: []string{"主人号", "主账号", "主人QQ"}},
		{id: "qq-reply", title: "QQ 私聊自动回复", categoryID: wbCatQQ, snippet: "允许在 QQ 私聊里自动接话", key: "qq.reply", aliases: []string{"私聊自动回复", "私信回复"}},
		{id: "qq-group-mode", title: "群聊默认开口档位", categoryID: wbCatQQ, snippet: "群聊默认模式：关闭 / 试运行 / 开口", key: "group.mode", aliases: []string{"开口档位", "群聊模式", "试运行", "群闸门"}},
		{id: "qq-group-frequency", title: "群聊开口频率", categoryID: wbCatQQ, snippet: "0 为仅主人 @ 时回复，100% 不设门槛", key: "group.frequency", aliases: []string{"开口频率", "群聊发言概率", "发言频率"}},
		{id: "qq-groups", title: "群白名单", categoryID: wbCatQQ, snippet: "允许接话的 QQ 群白名单", key: "qq.groups", aliases: []string{"QQ群白名单", "白名单"}},
		{id: "qq-private", title: "私聊白名单", categoryID: wbCatQQ, snippet: "允许接话的 QQ 私聊白名单", key: "qq.privateAllow", aliases: []string{"QQ私聊白名单", "白名单"}},
		{id: "qq-deny", title: "不接话名单", categoryID: wbCatQQ, snippet: "屏蔽名单：不触发回复，原文仍可见", key: "reply.deny", aliases: []string{"回复拒绝名单", "黑名单", "屏蔽名单"}},
		{id: "qq-sessions", title: "复读与戳回去", categoryID: wbCatQQ, snippet: "按会话设置的插件开关表", key: "plugins.sessions", aliases: []string{"会话记录", "会话插件", "复读", "戳一戳"}},
		{id: "qq-media-download", title: "下载 QQ 媒体", categoryID: wbCatQQ, snippet: "自动保存 QQ 图片、表情和视频", key: "qq.media.download", aliases: []string{"媒体下载", "下载图片", "下载表情"}},
		{id: "qq-backfill-enabled", title: "断线空档补录", categoryID: wbCatQQ, snippet: "重连后补录离线期间错过的 QQ 消息", key: "qq.backfill.enabled", aliases: []string{"断线补录", "空档补录", "离线消息"}},
		{id: "qq-backfill-groups", title: "补录群消息", categoryID: wbCatQQ, snippet: "断线补录时一并补录白名单 QQ 群消息", key: "qq.backfill.groups", aliases: []string{"群补录", "补录QQ群"}},
		{id: "qq-forward-fetch", title: "取回合并转发", categoryID: wbCatQQ, snippet: "自动拉取 QQ 合并转发消息里的正文内容", key: "qq.forward.fetch", aliases: []string{"合并转发取回", "拉取转发"}},
		{id: "qq-group-jitter", title: "群聊开口抖动", categoryID: wbCatQQ, snippet: "进阶：群聊开口门槛的随机波动范围（0～20%）", key: "group.jitter", section: wbSecQQAdvanced, aliases: []string{"开口抖动", "随机波动"}},
		{id: "qq-gosend", title: "Go 接管 QQ 发送", categoryID: wbCatQQ, snippet: "进阶：允许 Go 后台直接向 QQ 发消息", key: "qq.goSend", section: wbSecQQAdvanced, aliases: []string{"接管发送", "发送权", "goSend"}},
		{id: "qq-ffmpeg", title: "ffmpeg 路径", categoryID: wbCatQQ, snippet: "进阶：视频处理程序路径，留空自动从系统查找", key: "qq.media.ffmpeg", section: wbSecQQAdvanced, aliases: []string{"ffmpeg", "视频转码"}},
		{id: "qq-ffprobe", title: "ffprobe 路径", categoryID: wbCatQQ, snippet: "进阶：媒体探测程序路径，留空自动从系统查找", key: "qq.media.ffprobe", section: wbSecQQAdvanced, aliases: []string{"ffprobe", "媒体探测"}},

		// 3. 模型与角色
		{id: "models-magpie", title: "Magpie 地址", categoryID: wbCatModels, snippet: "模型网关地址", key: "magpie.baseUrl", aliases: []string{"网关地址", "模型地址", "服务商"}},
		{id: "models-refresh", title: "模型列表", categoryID: wbCatModels, snippet: "查看连接状态并刷新可用模型列表", aliases: []string{"刷新模型", "模型目录"}},
		{id: "models-char", title: "角色说话模型与后台模型", categoryID: wbCatModels, snippet: "为每个角色分别指定说话模型和后台模型", key: "characters.*.model", aliases: []string{"说话模型", "角色模型", "后台模型"}},
		{id: "models-bg", title: "全局后台模型", categoryID: wbCatModels, snippet: "总结记忆、学说法等后台任务使用的默认模型", key: "defaults.backgroundModel", aliases: []string{"后台模型"}},
		{id: "models-thinking", title: "按场合思考（QQ 群聊 / 私聊 / 本地 / 后台）", categoryID: wbCatModels, snippet: "分别设置 QQ 群聊、QQ 私聊、本地与后台任务的思考深度", key: "agent.thinking.group", aliases: []string{"思考深度", "QQ群聊思考", "QQ私聊思考", "本地思考", "后台思考"}},
		{id: "models-context", title: "上下文阈值（窗口 / 预留 / 压缩比例）", categoryID: wbCatModels, snippet: "进阶：上下文长度上限、保留原文与软硬压缩比例", key: "agent.context.window", section: wbSecModelAdvanced, aliases: []string{"上下文", "压缩比例", "自动压缩", "上下文窗口"}},
		{id: "models-overrides", title: "模型上下文和单次输出覆盖", categoryID: wbCatModels, snippet: "进阶：按模型单独覆盖上下文窗口和单次输出上限", key: "modelMeta.overrides.*.contextWindow", section: wbSecModelAdvanced, aliases: []string{"模型参数覆盖", "模型资料库", "输出上限"}},

		// 4. 外观
		{id: "look-mode", title: "外观模式（跟随系统 / 亮色 / 夜间）", categoryID: wbCatAppearance, snippet: "切换浅色、夜间或跟随系统深浅色", aliases: []string{"主题", "深色模式", "夜间模式", "浅色"}},
		{id: "look-text", title: "字号", categoryID: wbCatAppearance, snippet: "调节界面与聊天消息字号（12～20）", aliases: []string{"字体大小", "文字大小"}},
		{id: "look-font", title: "字体", categoryID: wbCatAppearance, snippet: "选择文渊圆体、系统字体或本机中文字体", aliases: []string{"中文字体", "文渊圆体"}},
		{id: "look-radius", title: "圆角与疏密", categoryID: wbCatAppearance, snippet: "调节卡片气泡圆角和界面间距疏密", aliases: []string{"圆角", "疏密", "间距"}},
		{id: "look-width", title: "私聊区 / 群聊区宽度", categoryID: wbCatAppearance, snippet: "按百分比调节私聊与群聊消息列宽度", aliases: []string{"聊天宽度", "消息宽度"}},
		{id: "look-material", title: "底色、背景图案与面板材质", categoryID: wbCatAppearance, snippet: "调节底色冷暖、聊天背景图案、液态玻璃 / 磨砂 / 实色", aliases: []string{"面板材质", "液态玻璃", "磨砂", "背景图案", "连字", "等宽字连字"}},
		{id: "look-reset", title: "恢复默认外观", categoryID: wbCatAppearance, snippet: "将模式、字号、字体、圆角、宽度与面板材质恢复为默认值", aliases: []string{"恢复默认", "重置外观", "重置主题"}},

		// 5. 记忆与提醒
		{id: "memory-write", title: "记忆写入与整理", categoryID: wbCatMemory, snippet: "能记事的角色、自动整理场合与自动确认规则", key: "memory.write.characters", aliases: []string{"记忆", "自动整理记忆", "向量后端", "重排模型"}},
		{id: "memory-reminders", title: "提醒管理", categoryID: wbCatMemory, snippet: "新建、修改、暂停或删除角色与主人的提醒", aliases: []string{"提醒", "闹钟", "定时提醒"}},
		{id: "memory-notify", title: "陪伴通知（她的提问 / 提醒到点）", categoryID: wbCatMemory, snippet: "控制提问和提醒到点时是否弹出系统通知", key: "notifications.reminder", aliases: []string{"通知", "她的提问", "提醒到点"}},
		{id: "memory-location", title: "日历与天气 · 所在地", categoryID: wbCatMemory, snippet: "搜索并设置天气默认查询的城市或地区", aliases: []string{"天气", "日历", "所在地", "城市"}},
		{id: "memory-freeapi", title: "免费接口（天气、节假日、汇率）", categoryID: wbCatMemory, snippet: "查看各家免费接口状态、成功率、调用上限与健康检测", section: wbSecMemoryFreeAPI, aliases: []string{"免费接口", "节假日", "汇率"}},

		// 6. 数据与系统
		{id: "data-location", title: "数据位置（根目录）", categoryID: wbCatData, snippet: "查看和修改重启后使用的数据根目录", key: "dataDir", aliases: []string{"数据目录", "根目录", "数据位置"}},
		{id: "data-secrets", title: "密钥库", categoryID: wbCatData, snippet: "管理主密码、恢复码与本机加密存储的密钥", aliases: []string{"密钥", "主密码", "恢复码", "token", "secrets"}},
		{id: "data-backup", title: "每日自动备份", categoryID: wbCatData, snippet: "备份目录、媒体范围、空间告警线与退出等待时间", key: "backup.daily", aliases: []string{"备份", "备份目录"}},
		{id: "data-detail", title: "显示配置键名和来源", categoryID: wbCatData, snippet: "诊断与开发者：对照配置文件时显示键名与来源路径", section: wbSecDataDiag, aliases: []string{"配置键名", "键名", "来源路径", "开发者", "诊断"}},
		{id: "data-unsupported", title: "显示尚未启用 / 未接上的设置项", categoryID: wbCatData, snippet: "诊断与开发者：调试时显示后台暂未读取的占位项", section: wbSecDataDiag, aliases: []string{"未启用", "未接上", "调试", "开发者"}},
		{id: "data-plugins", title: "内置插件列表（只读）", categoryID: wbCatData, snippet: "诊断与开发者：查看已注册的内置插件清单", section: wbSecDataPlugins, aliases: []string{"内置插件", "插件列表"}},

		// 7. 工具与实验
		{id: "tools-rules", title: "放行规则与工具审批", categoryID: wbCatTools, snippet: "管理自动放行规则、审批方式与工作目录", key: "tools.approvalMode", aliases: []string{"放行规则", "审批方式", "工作目录", "工具"}},
		{id: "tools-remote-approval", title: "在 QQ 私聊里批准（远程审批）", categoryID: wbCatTools, snippet: "离开电脑时把审批单发到主人 QQ 私聊", key: "qq.remoteApproval.enabled", aliases: []string{"远程审批", "QQ审批", "私聊批准"}},
		{id: "tools-remote-away", title: "离开多久后发到 QQ", categoryID: wbCatTools, snippet: "本地审批无人处理且离开电脑后转发到 QQ 的等待秒数（0 为立即）", key: "qq.remoteApproval.awayAfterSeconds", aliases: []string{"离开多久发QQ", "审批转发等待", "远程审批等待"}},
		{id: "tools-web", title: "联网（搜索与网页读取顺序）", categoryID: wbCatTools, snippet: "拖动调整网络搜索与网页抓取服务顺序", key: "web.searchOrder", aliases: []string{"联网", "网络搜索", "网页读取"}},
		{id: "tools-loops", title: "定期任务", categoryID: wbCatTools, snippet: "管理 /loop 创建的周期性任务与运行历史", aliases: []string{"定期任务", "循环任务", "loop"}},
		{id: "tools-notify", title: "任务与审批通知（目标 / 定期任务 / 等你批准）", categoryID: wbCatTools, snippet: "控制目标、定期任务和审批的系统通知开关", key: "notifications.goal", aliases: []string{"目标通知", "审批通知", "定期任务通知"}},
	}

	seenKeys := make(map[string]bool, len(curated))
	entries := make([]wbSearchEntry, 0, len(curated)+128)

	// 合并 settingsreg 元信息到精选条目
	for _, it := range curated {
		it.categoryLabel = wbCategoryLabel(it.categoryID)
		it.commonGroup = wbIsCommonCategory(it.categoryID)
		var kw strings.Builder
		kw.WriteString(strings.ToLower(it.title))
		kw.WriteByte(' ')
		kw.WriteString(strings.ToLower(it.snippet))
		kw.WriteByte(' ')
		kw.WriteString(strings.ToLower(it.categoryLabel))
		for _, al := range it.aliases {
			kw.WriteByte(' ')
			kw.WriteString(strings.ToLower(al))
		}
		if it.key != "" {
			seenKeys[it.key] = true
			kw.WriteByte(' ')
			kw.WriteString(strings.ToLower(it.key))
			if reg, ok := settingsreg.Lookup(it.key); ok {
				if reg.Name != "" {
					kw.WriteByte(' ')
					kw.WriteString(strings.ToLower(reg.Name))
				}
				if reg.UI != nil {
					if reg.UI.Name != "" {
						kw.WriteByte(' ')
						kw.WriteString(strings.ToLower(reg.UI.Name))
					}
					if reg.UI.Help != "" {
						kw.WriteByte(' ')
						kw.WriteString(strings.ToLower(reg.UI.Help))
					}
				}
				if reg.Description != "" {
					kw.WriteByte(' ')
					kw.WriteString(strings.ToLower(reg.Description))
				}
				for _, al := range reg.Aliases {
					it.aliases = append(it.aliases, al)
					kw.WriteByte(' ')
					kw.WriteString(strings.ToLower(al))
				}
			}
		}
		it.keywords = kw.String()
		entries = append(entries, it)
	}

	// 18 个链接解析网站（按高频优先顺序）
	for _, p := range linkCatalogOrdered() {
		aliases := slices.Clone(linkPlatformAliases(p.ID))
		var kindLabels []string
		var kw strings.Builder
		kw.WriteString(strings.ToLower(p.ID))
		kw.WriteByte(' ')
		kw.WriteString(strings.ToLower(p.Label))
		kw.WriteString(" 网站 链接解析")
		for _, al := range aliases {
			kw.WriteByte(' ')
			kw.WriteString(strings.ToLower(al))
		}
		for _, k := range p.Kinds {
			kindLabels = append(kindLabels, k.Label)
			kw.WriteByte(' ')
			kw.WriteString(strings.ToLower(k.ID))
			kw.WriteByte(' ')
			kw.WriteString(strings.ToLower(k.Label))
		}
		snippet := platformSummary(p)
		if len(kindLabels) > 0 {
			maxK := min(len(kindLabels), 4)
			snippet = strings.Join(kindLabels[:maxK], " / ")
			if len(kindLabels) > maxK {
				snippet += " 等"
			}
		}
		entries = append(entries, wbSearchEntry{
			id:            "site-" + p.ID,
			title:         p.Label,
			categoryID:    wbCatLinks,
			categoryLabel: "链接解析 · 网站",
			snippet:       snippet,
			aliases:       aliases,
			keywords:      kw.String(),
			siteID:        p.ID,
			siteLabel:     p.Label,
			commonGroup:   true,
		})
	}

	// 补齐 settingsreg 里其余带中文名/说明/别名的条目
	for _, reg := range settingsreg.Entries() {
		if seenKeys[reg.Key] {
			continue
		}
		catID, sec := wbCategoryForRegKey(reg.Key)
		if catID == "" {
			continue
		}
		title := reg.Name
		snippet := reg.Description
		if reg.UI != nil {
			if reg.UI.Name != "" {
				title = reg.UI.Name
			}
			if reg.UI.Help != "" {
				snippet = reg.UI.Help
			}
		}
		if title == "" {
			continue
		}
		var kw strings.Builder
		kw.WriteString(strings.ToLower(title))
		kw.WriteByte(' ')
		kw.WriteString(strings.ToLower(reg.Name))
		kw.WriteByte(' ')
		kw.WriteString(strings.ToLower(reg.Key))
		kw.WriteByte(' ')
		kw.WriteString(strings.ToLower(snippet))
		kw.WriteByte(' ')
		kw.WriteString(strings.ToLower(reg.Description))
		for _, al := range reg.Aliases {
			kw.WriteByte(' ')
			kw.WriteString(strings.ToLower(al))
		}
		entries = append(entries, wbSearchEntry{
			id:            "reg-" + reg.Key,
			title:         title,
			categoryID:    catID,
			categoryLabel: wbCategoryLabel(catID),
			snippet:       snippet,
			aliases:       slices.Clone(reg.Aliases),
			keywords:      kw.String(),
			key:           reg.Key,
			section:       sec,
			inert:         reg.Inert(),
			commonGroup:   wbIsCommonCategory(catID),
		})
	}

	return entries
}

func wbSettingsSearchIndex() []wbSearchEntry {
	wbSearchOnce.Do(func() {
		wbSearchIndex = buildWbSearchIndex()
	})
	return wbSearchIndex
}

// wbSearchSettings 返回匹配 query 的跨分类设置搜索结果；点击直达目标分类、自动展开折叠区并预筛网站。
func (a *app) wbSearchSettings(query string) []winshell.SettingsSearchResult {
	terms := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	if len(terms) == 0 {
		return nil
	}
	type scored struct {
		entry wbSearchEntry
		score int
		order int
	}
	index := wbSettingsSearchIndex()
	matches := make([]scored, 0, 16)
	for i, e := range index {
		if e.inert && !a.showUnsupported {
			continue
		}
		s := scoreSearchEntry(e, terms)
		if s <= 0 {
			continue
		}
		if e.commonGroup {
			s += 10
		}
		matches = append(matches, scored{entry: e, score: s, order: i})
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].order < matches[j].order
	})
	const maxResults = 24
	if len(matches) > maxResults {
		matches = matches[:maxResults]
	}
	out := make([]winshell.SettingsSearchResult, 0, len(matches))
	for _, m := range matches {
		e := m.entry
		out = append(out, winshell.SettingsSearchResult{
			ID:       e.id,
			Title:    e.title,
			Category: e.categoryLabel,
			Snippet:  e.snippet,
			OnSelect: func() { a.applyWbSearchJump(e) },
		})
	}
	return out
}

// applyWbSearchJump 执行搜索结果跳转：切换目标分类、自动展开所属 Disclose 折叠区，命中网站时自动预筛并展开该站。
func (a *app) applyWbSearchJump(e wbSearchEntry) {
	a.selectWorkbenchSettingsTab(e.categoryID)
	switch e.section {
	case wbSecLinkAdvanced:
		a.linkSettings.advancedOpen = true
	case wbSecLinkForward:
		a.linkSettings.advancedOpen = true
		a.linkSettings.fwd.open = true
	case wbSecQQAdvanced:
		a.workbench.shell.qqAdvancedOpen = true
	case wbSecModelAdvanced:
		a.models.advancedOpen = true
	case wbSecMemoryFreeAPI:
		a.linkSettings.free.expanded = true
	case wbSecDataDiag:
		a.workbench.shell.diagOpen = true
	case wbSecDataPlugins:
		a.workbench.shell.diagOpen = true
		a.workbench.shell.pluginsOpen = true
	}
	if e.siteID != "" {
		a.linkSettings.siteFilter = e.siteLabel
		if a.linkSettings.platOpen == nil {
			a.linkSettings.platOpen = map[string]bool{}
		}
		a.linkSettings.platOpen[e.siteID] = true
	} else if e.categoryID == wbCatLinks {
		a.linkSettings.siteFilter = ""
	}
}

// scoreSearchEntry 计算多词与子序列模糊匹配分数；任一词没命中返回 0。
func scoreSearchEntry(e wbSearchEntry, terms []string) int {
	titleLow := strings.ToLower(e.title)
	total := 0
	for _, term := range terms {
		best := 0
		switch {
		case titleLow == term:
			best = 1000
		case strings.HasPrefix(titleLow, term):
			best = 850
		case strings.Contains(titleLow, term):
			best = 700
		}
		if best < 650 {
			for _, al := range e.aliases {
				alLow := strings.ToLower(al)
				if alLow == term {
					best = max(best, 650)
					break
				}
				if strings.Contains(alLow, term) {
					best = max(best, 550)
				}
			}
		}
		if best == 0 {
			switch {
			case strings.Contains(e.keywords, term):
				best = 400
			case fuzzySubsequence(titleLow, term):
				best = 250
			case fuzzySubsequence(e.keywords, term):
				best = 120
			}
		}
		if best == 0 {
			return 0
		}
		total += best
	}
	return total
}

// fuzzySubsequence 按 Unicode 字符顺序判断 needle 是否是 haystack 的子序列。
func fuzzySubsequence(haystack, needle string) bool {
	nr := []rune(needle)
	if len(nr) == 0 {
		return true
	}
	j := 0
	for _, r := range haystack {
		if r == nr[j] {
			j++
			if j == len(nr) {
				return true
			}
		}
	}
	return false
}
