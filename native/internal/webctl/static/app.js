import {
  createWorkbenchShell,
  createDrawerSection,
  createInspector,
  createSegmentedControl,
  createSelect,
  createVisualCardGrid,
  createIcon,
  showToast,
  applyTheme,
  applyDensity,
} from "./hud-kit/hud-kit.js";
import { h, el, patchText } from "./hud-kit/hud-core.js";
import { createConsolePanel } from "./hud-kit/hud-data.js";
import {
  createPopover,
  createEmptyState,
  createAlertBanner,
  openModal,
} from "./hud-kit/hud-controls.js";
import { openMediaViewer } from "./hud-kit/hud-media.js";

const PREF_THEME = "sumika.pwa.theme";
const PREF_DENSITY = "sumika.pwa.density";
const PREF_VIEW = "sumika.pwa.view";

const THEME_OPTIONS = [
  { value: "cyan", label: "深空青" },
  { value: "slate", label: "冷石板" },
  { value: "gold", label: "琥珀金" },
  { value: "emerald", label: "翠绿" },
  { value: "sakura", label: "樱粉" },
  { value: "light", label: "浅色" },
];

const MATCH_TYPE_LABELS = {
  contains: "包含",
  exact: "完全匹配",
  prefix: "前缀",
  suffix: "后缀",
  regex: "正则",
};

const MATCH_TYPE_OPTIONS = [
  { value: "contains", label: "包含关键词" },
  { value: "exact", label: "整句完全匹配" },
  { value: "prefix", label: "前缀匹配" },
  { value: "suffix", label: "后缀匹配" },
  { value: "regex", label: "正则表达式" },
];

const REPLY_TYPE_OPTIONS = [
  { value: "text", label: "固定文本" },
  { value: "random", label: "多条随机选一" },
];

const VALID_VIEWS = ["overview", "history", "links", "kwreply", "gates"];

let deferredInstallPrompt = null;
let currentTheme = localStorage.getItem(PREF_THEME) || "cyan";
let currentDensity = localStorage.getItem(PREF_DENSITY) || "default";
let activeView = localStorage.getItem(PREF_VIEW) || "overview";
if (!VALID_VIEWS.includes(activeView)) {
  activeView = "overview";
}

let lastStatus = null;
let lastLinks = null;
let lastPlatforms = [];
let lastMediaCache = null;
let lastGates = [];
let kwConfig = null;
let kwKnownConvs = [];
let historyConvs = [];
let historySelectedConv = "__recent_images__";
let historyImagesOnly = false;
let historyNextCursor = "";
let historyMessages = [];
let recentImages = [];
let authCollapsedSynced = false;
let siteSearchQuery = "";
const expandedSiteKinds = new Set();
let eventSource = null;

// ---------------- Service Worker & PWA Install ----------------
if ("serviceWorker" in navigator) {
  navigator.serviceWorker.register("/sw.js").catch(() => {});
}

window.addEventListener("beforeinstallprompt", (e) => {
  e.preventDefault();
  deferredInstallPrompt = e;
});

// ---------------- API Helpers ----------------
async function apiGet(path) {
  const res = await fetch(path, { cache: "no-store" });
  const data = await res.json().catch(() => ({}));
  if (!res.ok || data.ok === false) {
    throw new Error(data.error || `请求失败（HTTP ${res.status}）`);
  }
  return data;
}

async function apiPost(path, body = {}) {
  const res = await fetch(path, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "X-Sumika-Client": "pwa",
    },
    body: JSON.stringify(body),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok || data.ok === false) {
    const err = new Error(data.error || data.result?.message || `操作失败（HTTP ${res.status}）`);
    err.data = data;
    throw err;
  }
  return data;
}

function phaseLabel(phase) {
  switch (phase) {
    case "receiving": return "接收中";
    case "archive": return "只看历史";
    case "local": return "仅本地";
    case "starting": return "启动中";
    case "switching": return "切换中";
    case "blocked": return "已受阻";
    case "demo": return "演示模式";
    default: return phase || "未知";
  }
}

function maskConversation(conv) {
  const m = /^qq:group:(\d+)$/.exec(String(conv || ""));
  if (!m) return String(conv || "");
  const id = m[1];
  if (id.length <= 4) return "群 ****";
  return `群 ${id.slice(0, 2)}***${id.slice(-2)}`;
}

function fmtTimestamp(ms) {
  if (!ms) return "--";
  const d = new Date(ms);
  const p = (n) => String(n).padStart(2, "0");
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
}

function fmtMB(bytes) {
  const n = Number(bytes) || 0;
  if (n <= 0) return "0 MB";
  return `${(n / (1024 * 1024)).toFixed(n < 10 * 1024 * 1024 ? 1 : 0)} MB`;
}

function fmtDelayRange(minMS, maxMS) {
  const a = ((Number(minMS) || 0) / 1000).toFixed(minMS % 1000 === 0 ? 0 : 1);
  const b = ((Number(maxMS) || 0) / 1000).toFixed(maxMS % 1000 === 0 ? 0 : 1);
  return a === b ? `${a}s` : `${a}–${b}s`;
}

function parseListTokens(raw) {
  return String(raw || "")
    .split(/[\n,，、;；]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

function copyText(text, okMsg) {
  if (!text) return;
  navigator.clipboard?.writeText(text).then(
    () => showToast(okMsg || "已复制到剪贴板", { tone: "ok" }),
    () => showToast(text, { duration: 4000 })
  );
}

// ---------------- Mount Focused Workbench Shell ----------------
applyTheme(currentTheme);
applyDensity(currentDensity);

const wb = createWorkbenchShell({
  parent: document.getElementById("app"),
  layout: "focused",
  theme: currentTheme,
  showTop: true,
  showStatus: true,
  showLeft: false,
  showRight: false,
  showBottom: true,
  bottomCollapsed: true,
  bottomTitle: "实时日志",
  bottomHeight: 236,
});

// ---------------- Single Unified Top Bar ----------------
const brandEl = h(
  "div",
  { class: "sk-brand" },
  h("img", { src: "/icons/icon-256.png", alt: "Sumika", class: "sk-brand-icon" }),
  el("span", "sk-brand-name", "Sumika")
);
const phaseBadge = el("span", "hud-badge sm", "连接中");
wb.topLeft.append(brandEl, phaseBadge);

const navControl = createSegmentedControl({
  ariaLabel: "主功能导航",
  value: activeView,
  items: [
    { id: "overview", label: "总览", icon: "activity", title: "连接流水线、协议进程与运行设置" },
    { id: "history", label: "历史与识图", icon: "image", title: "QQ 近期图片流、消息历史与外部识图接口" },
    { id: "links", label: "链接解析", icon: "link", title: "完整链接解析配置、短期媒体缓存与站点控制" },
    { id: "kwreply", label: "关键词回复", icon: "sparkles", title: "关键词自动延迟回复插件与规则管理" },
    { id: "gates", label: "群聊闸门", icon: "users", title: "查看各群发言档位，支持紧急调低" },
  ],
  onChange: (id) => switchView(id),
});
wb.topCenter.append(navControl.el);

const topOneClickBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm accent",
    title: "拉起协议端、精准注入已配置小号（硬跳过大号）并开启接收",
    onClick: () => runOneClick(false),
  },
  createIcon("rocket", 14),
  el("span", "", "一键注入")
);

const topRecvBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm",
    title: "切换 Sumika QQ 接收状态",
    onClick: () => toggleReceive(),
  },
  createIcon("play", 14),
  el("span", "", "开始接收")
);

const refreshBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm ghost icon-only",
    title: "刷新状态与当前视图数据",
    onClick: () => refreshAll(true),
  },
  createIcon("retry", 14)
);

const appearBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm ghost icon-only",
    title: "主题配色与界面密度",
  },
  createIcon("palette", 14)
);

createPopover(
  appearBtn,
  ({ close }) => {
    const themeGrid = el("div", "sk-theme-grid");
    const themeBtns = [];
    for (const opt of THEME_OPTIONS) {
      const btn = h("button", {
        type: "button",
        class: "hud-btn xs" + (currentTheme === opt.value ? " active" : " ghost"),
        text: opt.label,
        onClick: () => {
          currentTheme = opt.value;
          applyTheme(currentTheme);
          localStorage.setItem(PREF_THEME, currentTheme);
          for (const [v, b] of themeBtns) {
            b.classList.toggle("active", v === currentTheme);
            b.classList.toggle("ghost", v !== currentTheme);
          }
        },
      });
      themeBtns.push([opt.value, btn]);
      themeGrid.append(btn);
    }

    const densitySeg = createSegmentedControl({
      size: "xs",
      ariaLabel: "界面密度",
      value: currentDensity,
      items: [
        { id: "compact", label: "紧凑" },
        { id: "default", label: "标准" },
        { id: "comfortable", label: "舒展" },
      ],
      onChange: (val) => {
        currentDensity = val;
        applyDensity(currentDensity);
        localStorage.setItem(PREF_DENSITY, currentDensity);
      },
    });

    const panel = h(
      "div",
      { class: "sk-pop-panel" },
      h("div", { class: "sk-pop-group" }, el("div", "sk-pop-label", "主题配色"), themeGrid),
      h("div", { class: "sk-pop-group" }, el("div", "sk-pop-label", "界面密度"), densitySeg.el)
    );

    if (deferredInstallPrompt) {
      panel.append(
        h(
          "button",
          {
            type: "button",
            class: "hud-btn sm accent",
            onClick: async () => {
              close();
              if (!deferredInstallPrompt) return;
              deferredInstallPrompt.prompt();
              await deferredInstallPrompt.userChoice.catch(() => {});
              deferredInstallPrompt = null;
            },
          },
          createIcon("download", 14),
          el("span", "", "安装为独立窗口")
        )
      );
    }
    return panel;
  },
  { align: "right" }
);

wb.topRight.prepend(topOneClickBtn, topRecvBtn, refreshBtn, appearBtn);

// ---------------- Main Stage Views ----------------
const stageEl = el("div", "sk-stage");
const viewOverview = el("section", "sk-view");
const viewHistory = el("section", "sk-view");
const viewLinks = el("section", "sk-view");
const viewKWReply = el("section", "sk-view");
const viewGates = el("section", "sk-view");

stageEl.append(viewOverview, viewHistory, viewLinks, viewKWReply, viewGates);
wb.main.append(stageEl);

function switchView(id) {
  activeView = id;
  localStorage.setItem(PREF_VIEW, id);
  viewOverview.hidden = id !== "overview";
  viewHistory.hidden = id !== "history";
  viewLinks.hidden = id !== "links";
  viewKWReply.hidden = id !== "kwreply";
  viewGates.hidden = id !== "gates";
  if (id === "history") refreshHistory(true);
  if (id === "links") refreshLinks();
  if (id === "kwreply") refreshKWReply();
  if (id === "gates") refreshGates();
}

// =========================================================================
// View 1: Overview & Protocol Control Center
// =========================================================================
const overviewScroll = el("div", "sk-view-scroll hud-scroll");
const overviewPage = el("div", "hud-page-wrap sk-page-wide");

const heroTitleEl = el("span", "sk-hero-title", "正在连接本地服务");
const heroProtoBadge = el("span", "hud-badge sm", "协议端检测中");
const heroOnlineBadge = el("span", "hud-badge sm", "小号 0");
const heroSubEl = el("div", "sk-hero-sub", "等待读取运行状态与协议端快照…");

const heroOneClickBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm accent",
    title: "自动拉起协议端、仅注入配置的机器人小号并开启 Sumika 接收",
    onClick: () => runOneClick(false),
  },
  createIcon("rocket", 14),
  el("span", "", "一键注入并连接")
);

const heroStartProtoBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm",
    title: "按配置的 qq.protocolDir 在后台拉起协议端",
    onClick: () => runAction("/api/protocol/start", {}, "已启动本地协议端"),
  },
  createIcon("play", 13),
  el("span", "", "启动协议端")
);

const heroLaunchQQBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm",
    title: "按配置的 qq.qqDir 启动 QQ 客户端以便登录小号",
    onClick: () => runAction("/api/protocol/launch-qq", {}, "已拉起 QQ 客户端"),
  },
  el("span", "", "拉起 QQ")
);

const heroMoreBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm ghost icon-only",
    title: "更多协议端操作",
  },
  createIcon("more", 14)
);

createPopover(
  heroMoreBtn,
  ({ close }) =>
    h(
      "div",
      { class: "sk-action-menu" },
      h(
        "button",
        {
          type: "button",
          class: "hud-btn sm ghost",
          title: "若未检测到小号进程则自动拉起 QQ，随后启动协议端并注入",
          onClick: () => {
            close();
            runOneClick(true);
          },
        },
        createIcon("rocket", 13),
        el("span", "", "含拉起 QQ 一键连接")
      ),
      h(
        "button",
        {
          type: "button",
          class: "hud-btn sm ghost",
          title: "仅停止由 Sumika 托管拉起的协议端，不碰外部进程和 QQ",
          onClick: () => {
            close();
            runAction("/api/protocol/stop", {}, "已停止托管的协议端");
          },
        },
        createIcon("pause", 13),
        el("span", "", "停止托管协议端")
      )
    ),
  { align: "right" }
);

const heroEl = h(
  "div",
  { class: "sk-hero" },
  h(
    "div",
    { class: "sk-hero-info" },
    h("div", { class: "sk-hero-title-row" }, heroTitleEl, heroProtoBadge, heroOnlineBadge),
    heroSubEl
  ),
  h("div", { class: "sk-hero-actions" }, heroOneClickBtn, heroStartProtoBtn, heroLaunchQQBtn, heroMoreBtn)
);

const alertsWrap = el("div", "sk-alerts-stack");
alertsWrap.hidden = true;

const pipelineEl = el("div", "sk-pipeline");
const procListEl = el("div", "sk-flat-list");
const pwdBadge = el("span", "hud-badge sm", "未保存");

const authSec = createDrawerSection({ title: "协议端鉴权密码", collapsed: false });
const pwdStatusHint = authSec.addHint("加密保存在本地密钥库，不写入配置或日志。");
const pwdInput = h("input", {
  type: "password",
  class: "sm",
  placeholder: "输入协议端 WebUI 密码",
  autocomplete: "off",
});
const pwdSaveBtn = h("button", {
  type: "button",
  class: "hud-btn sm accent",
  text: "保存",
  onClick: async () => {
    const password = pwdInput.value;
    if (!password.trim()) {
      showToast("请输入协议端 WebUI 密码", { tone: "warn" });
      return;
    }
    try {
      await apiPost("/api/protocol/password", { password });
      pwdInput.value = "";
      authSec.setCollapsed(true);
      showToast("协议端密码已加密存入密钥库", { tone: "ok" });
      await refreshStatus();
    } catch (err) {
      showToast(err.message, { tone: "danger" });
    }
  },
});
const pwdClearBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm ghost icon-only",
    title: "清除已保存的协议端密码",
    onClick: async () => {
      try {
        await apiPost("/api/protocol/password", { clear: true });
        authSec.setCollapsed(false);
        showToast("已清除协议端密码", { tone: "ok" });
        await refreshStatus();
      } catch (err) {
        showToast(err.message, { tone: "danger" });
      }
    },
  },
  createIcon("trash", 13)
);
const pwdWrap = authSec.addContainer("", "sk-inline-form");
pwdWrap.append(pwdInput, pwdSaveBtn, pwdClearBtn);

const procCard = h(
  "div",
  { class: "sk-card" },
  h(
    "div",
    { class: "sk-card-head" },
    h(
      "div",
      { class: "sk-card-head-text" },
      el("div", "sk-card-title", "QQ 进程与精准注入"),
      el("div", "sk-card-sub", "大号已硬锁定保护，多号同挂时绝不误注。")
    ),
    h("div", { class: "sk-row-actions" }, pwdBadge, el("span", "hud-badge sm tone-warn", "大号保护"))
  ),
  procListEl,
  authSec.el
);

let toggleSyncing = false;
const swAutoRecvInp = h("input", {
  type: "checkbox",
  class: "hud-switch-input",
  onChange: async () => {
    if (toggleSyncing) return;
    const on = swAutoRecvInp.checked;
    await runAction("/api/desktop/toggles", { autoReceive: on }, on ? "已开启启动自动接收" : "已关闭启动自动接收");
  },
});
const swAutostartInp = h("input", {
  type: "checkbox",
  class: "hud-switch-input",
  onChange: async () => {
    if (toggleSyncing) return;
    const on = swAutostartInp.checked;
    await runAction("/api/desktop/toggles", { autostart: on }, on ? "已开启开机自启" : "已关闭开机自启");
  },
});

const kvStackEl = el("div", "sk-kv-stack hud-selectable");
const runtimeCard = h(
  "div",
  { class: "sk-card" },
  h(
    "div",
    { class: "sk-card-head" },
    h("div", { class: "sk-card-head-text" }, el("div", "sk-card-title", "运行设置与摘要"))
  ),
  h(
    "div",
    { class: "hud-pane-section" },
    h("label", { class: "hud-switch-row", title: "启动 Sumika 后自动连接 QQ 接收消息" }, el("span", "", "启动自动接收"), swAutoRecvInp),
    h("label", { class: "hud-switch-row", title: "登录 Windows 时自动在后台启动 Sumika" }, el("span", "", "开机自动启动"), swAutostartInp)
  ),
  h(
    "div",
    { class: "hud-pane-section" },
    h("div", { class: "hud-pane-section-head" }, el("span", "hud-pane-section-title", "环境与连接信息")),
    kvStackEl
  )
);

const overviewGrid = h("div", { class: "sk-two-col" }, procCard, runtimeCard);
overviewPage.append(heroEl, alertsWrap, pipelineEl, overviewGrid);
overviewScroll.append(overviewPage);
viewOverview.append(overviewScroll);

// =========================================================================
// View 2: QQ History & Image Recognition Feed
// =========================================================================
const histConvSelect = createSelect({
  title: "选择全局近期图片流或指定 QQ 会话",
  size: "sm",
  className: "sk-hist-select",
  options: [{ value: "__recent_images__", label: "全部近期图片（识图流）", selected: true }],
  onChange: (val) => {
    historySelectedConv = val;
    historyNextCursor = "";
    historyMessages = [];
    syncHistoryToolbar();
    loadHistoryContent(false);
  },
});

const histOnlyImgInp = h("input", {
  type: "checkbox",
  class: "hud-switch-input",
  checked: false,
  onChange: () => {
    historyImagesOnly = histOnlyImgInp.checked;
    if (historySelectedConv !== "__recent_images__") {
      historyNextCursor = "";
      historyMessages = [];
      loadHistoryContent(false);
    }
  },
});
const histOnlyImgLabel = h(
  "label",
  { class: "hud-switch-row", title: "在会话消息中仅保留含图消息" },
  el("span", "", "仅看含图"),
  histOnlyImgInp
);

const histCountBadge = el("span", "hud-badge sm", "0 项");

const histRefreshBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm",
    title: "重新拉取当前视图数据",
    onClick: () => refreshHistory(true),
  },
  createIcon("retry", 13),
  el("span", "", "刷新")
);

const histCopyApiBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm accent",
    title: "复制外部自动识图工具可直接轮询的本地 JSON 接口：GET /api/history/images/recent?sinceSeq=0",
    onClick: () => {
      const origin = location.origin;
      const apiUrl = historySelectedConv === "__recent_images__"
        ? `${origin}/api/history/images/recent?limit=30&sinceSeq=0`
        : `${origin}/api/history/images/recent?conversation=${encodeURIComponent(historySelectedConv)}&limit=30&sinceSeq=0`;
      copyText(apiUrl, "已复制识图 JSON 接口地址");
    },
  },
  createIcon("copy", 13),
  el("span", "", "复制识图 API")
);

const histToolbar = h(
  "div",
  { class: "sk-toolbar" },
  h("div", { class: "sk-toolbar-group" }, histConvSelect, histOnlyImgLabel, histCountBadge),
  h("div", { class: "sk-toolbar-group" }, histRefreshBtn, histCopyApiBtn)
);

function openImagesInViewer(images, startIdx, sourceEl = null) {
  if (!images || !images.length) return;
  const items = images.map((img, i) => ({
    id: `${img.eventId || i}:${img.hash || i}`,
    src: img.url,
    fullSrc: img.url,
    thumbSrc: img.thumbUrl,
    title: `${img.title || maskConversation(img.conversation) || "QQ 图片"} · ${img.senderName || "群友"}`,
    width: img.width || undefined,
    height: img.height || undefined,
    type: img.animated ? "gif" : "image",
    meta: {
      来源会话: img.title || maskConversation(img.conversation) || "--",
      发送者: img.senderName || img.actorId || "--",
      时间: fmtTimestamp(img.createdAt),
      序号: img.seq ? `#${img.seq}` : "--",
      原图接口: `${location.origin}${img.url}`,
    },
  }));
  openMediaViewer({
    items,
    index: startIdx,
    sourceEl,
    showFilmstrip: items.length > 1,
    getSourceEl: (idx) => {
      const card = imageGrid.grid.children[idx];
      return card ? card.querySelector("img") : null;
    },
  });
}

const imageGrid = createVisualCardGrid({
  minWidth: 212,
  aspectRatio: "4 / 3",
  fit: "cover",
  emptyIcon: "image",
  emptyText: "近期暂无已下载的 QQ 图片记录",
  getItem: (img, idx) => {
    const dim = img.width && img.height ? `${img.width}×${img.height}` : "";
    const badge = img.sticker ? "表情" : img.animated ? "动图" : "";
    return {
      id: `${img.eventId || idx}:${img.hash || idx}`,
      title: `${img.title || maskConversation(img.conversation)} · ${img.senderName || "群友"}`,
      subtitle: fmtTimestamp(img.createdAt),
      meta: dim || (img.seq ? `#${img.seq}` : ""),
      thumb: img.thumbUrl,
      badge,
      badgeTone: img.animated ? "accent" : "",
      tooltip: `${img.title || maskConversation(img.conversation)} · ${img.senderName || "群友"} (${fmtTimestamp(img.createdAt)})`,
    };
  },
  renderOverlay: (mediaEl, _it, raw) => {
    const btn = h(
      "button",
      {
        type: "button",
        class: "hud-btn xs icon-only sk-card-copy-btn",
        title: "复制原图 URL 供外部识图工具读取",
        onClick: (e) => {
          e.stopPropagation();
          copyText(`${location.origin}${raw.url}`, "已复制原图 URL");
        },
      },
      createIcon("copy", 12)
    );
    mediaEl.append(btn);
  },
  onSelect: (_raw, idx, card) => {
    openImagesInViewer(recentImages, idx, card?.querySelector("img") || null);
  },
  onOpen: (_raw, idx, card) => {
    openImagesInViewer(recentImages, idx, card?.querySelector("img") || null);
  },
  onRefresh: () => refreshHistory(false),
});

const msgListHost = el("div", "sk-msg-list");
const msgEmptyHost = el("div");
const histMoreBtn = h("button", {
  type: "button",
  class: "hud-btn sm sk-load-more",
  text: "加载更早消息",
  hidden: true,
  onClick: () => loadHistoryContent(true),
});
const msgWrap = h("div", { class: "sk-msg-wrap" }, msgListHost, msgEmptyHost, histMoreBtn);
const msgScroll = h("div", { class: "sk-msg-scroll hud-scroll", hidden: true }, msgWrap);

viewHistory.append(histToolbar, imageGrid.el, msgScroll);

function syncHistoryToolbar() {
  const isFeed = historySelectedConv === "__recent_images__";
  histOnlyImgLabel.hidden = isFeed;
  imageGrid.el.hidden = !isFeed;
  msgScroll.hidden = isFeed;
}
syncHistoryToolbar();

// =========================================================================
// View 3: LinkReader Full Settings + Media Reuse Cache
// =========================================================================
const linksScroll = el("div", "sk-view-scroll hud-scroll");
const linksPage = el("div", "hud-page-wrap sk-page-wide");

const linkStatusBadge = el("span", "hud-badge sm tone-ok", "热生效");
const linkStatusSub = el("div", "sk-card-sub", "加载链接解析设置中…");
const linksHead = h(
  "div",
  { class: "sk-card-head" },
  h(
    "div",
    { class: "sk-card-head-text" },
    el("div", "sk-hero-title", "链接解析与媒体展开"),
    linkStatusSub
  ),
  linkStatusBadge
);

// Live Media Reuse Cache Status Strip
const cacheSubEl = el("div", "sk-card-sub", "跨群转发同一推文或图片/视频时自动零拷贝复用（默认 10 分钟 / 256 MiB）。");
const cacheEntriesBadge = el("span", "hud-badge sm", "已缓 0 项");
const cacheBytesBadge = el("span", "hud-badge sm", "0 MB");
const cacheHitsBadge = el("span", "hud-badge sm tone-ok", "复用 0 次");
const cacheClearBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn xs ghost",
    title: "清空短期图片/视频复用缓存",
    onClick: async () => {
      try {
        const data = await apiPost("/api/links/cache/clear", {});
        lastMediaCache = data.mediaCache || null;
        renderMediaCache(lastMediaCache);
        showToast(`已清空 ${data.cleared || 0} 条缓存`, { tone: "ok" });
      } catch (err) {
        showToast(err.message, { tone: "danger" });
      }
    },
  },
  createIcon("trash", 12),
  el("span", "", "清空缓存")
);

const cacheBarEl = h(
  "div",
  { class: "sk-cache-bar" },
  h("div", { class: "sk-card-head-text" }, el("div", "sk-card-title", "短期媒体复用缓存"), cacheSubEl),
  h("div", { class: "sk-row-actions" }, cacheEntriesBadge, cacheBytesBadge, cacheHitsBadge, cacheClearBtn)
);

const linkInspector = createInspector({
  searchable: true,
  filterModified: false,
  placeholder: "筛选链接解析设置…",
});
linkInspector.el.classList.add("sk-links-inspector");
const linkCoreSec = linkInspector.addSection({ title: "总开关与触发", collapsible: false });
const linkMediaSec = linkInspector.addSection({ title: "图片、视频与卡片", collapsible: false });
const linkTransSec = linkInspector.addSection({ title: "外文自动翻译", collapsible: false });

const linkControls = {};
let linkSyncing = false;
const linkDebounceTimers = new Map();

function scheduleLinkSetting(key, payload) {
  if (linkSyncing) return;
  const prev = linkDebounceTimers.get(key);
  if (prev) clearTimeout(prev);
  linkDebounceTimers.set(
    key,
    setTimeout(() => {
      linkDebounceTimers.delete(key);
      updateLinkSetting(key, payload);
    }, 280)
  );
}

async function updateLinkSetting(key, payload) {
  if (linkSyncing || !lastLinks) return;
  try {
    const data = await apiPost("/api/links", {
      key,
      version: lastLinks.Version || "",
      ...payload,
    });
    lastLinks = data.links;
    if (Array.isArray(data.platforms)) lastPlatforms = data.platforms;
    if (data.mediaCache) lastMediaCache = data.mediaCache;
    renderLinks(lastLinks, lastPlatforms, lastMediaCache);
    showToast("链接设置已热生效", { tone: "ok", duration: 1500 });
  } catch (err) {
    showToast(err.message, { tone: "danger" });
    if (err.data?.links) {
      lastLinks = err.data.links;
      if (Array.isArray(err.data.platforms)) lastPlatforms = err.data.platforms;
      if (err.data.mediaCache) lastMediaCache = err.data.mediaCache;
      renderLinks(lastLinks, lastPlatforms, lastMediaCache);
    } else {
      refreshLinks();
    }
  }
}

// Section 1: Core & Trigger
linkControls.enabled = linkCoreSec.addSwitch({
  label: "自动展开链接",
  title: "收到群聊/私聊链接时自动解析并发送卡片或图文",
  onChange: (v) => updateLinkSetting("enabled", { bool: v }),
});
linkControls.contextEnabled = linkCoreSec.addSwitch({
  label: "链接入上下文",
  title: "把链接正文提供给对话模型阅读，与自动展开独立",
  onChange: (v) => updateLinkSetting("contextEnabled", { bool: v }),
});
linkControls.bareBiliID = linkCoreSec.addSwitch({
  label: "裸 BV/av 号",
  title: "识别不带链接前缀的 B 站视频号",
  onChange: (v) => updateLinkSetting("bareBiliID", { bool: v }),
});
linkControls.maxLinks = linkCoreSec.addSlider({
  label: "单条上限",
  min: 1,
  max: 20,
  step: 1,
  value: 3,
  format: (v) => `${Math.round(v)} 条`,
  onInput: (v) => scheduleLinkSetting("maxLinks", { int: Math.round(v) }),
});
linkControls.sendersMode = linkCoreSec.addSelect({
  label: "群触发名单",
  title: "限制群里谁发的链接能触发展开（主人永远可触发）",
  options: [
    { value: "all", label: "全部群友" },
    { value: "whitelist", label: "仅白名单" },
    { value: "blacklist", label: "排除黑名单" },
  ],
  onChange: (v) => updateLinkSetting("sendersMode", { mode: v }),
});

// Section 2: Media, Video & Cards
linkControls.directImageMax = linkMediaSec.addSlider({
  label: "直发图数上限",
  title: "单条消息直发图片张数上限，超出自动合并转发",
  min: 1,
  max: 9,
  step: 1,
  value: 3,
  format: (v) => `${Math.round(v)} 张`,
  onInput: (v) => scheduleLinkSetting("directImageMax", { int: Math.round(v) }),
});
linkControls.imageMaxMB = linkMediaSec.addSlider({
  label: "单图上限",
  min: 1,
  max: 20,
  step: 1,
  value: 20,
  format: (v) => `${Math.round(v)} MB`,
  onInput: (v) => scheduleLinkSetting("imageMaxMB", { int: Math.round(v) }),
});
linkControls.rotateOnReject = linkMediaSec.addSwitch({
  label: "拒收旋转重发",
  title: "图片被协议端风控拒收时自动旋转 180° 重试",
  onChange: (v) => updateLinkSetting("rotateOnReject", { bool: v }),
});
linkControls.panoramaOriginals = linkMediaSec.addSwitch({
  label: "拼图附原图",
  title: "长图/多格拆图拼回后同时附带原图",
  onChange: (v) => updateLinkSetting("panoramaOriginals", { bool: v }),
});
linkControls.videoEnabled = linkMediaSec.addSwitch({
  label: "发送解析视频",
  title: "展开支持视频的站点时自动下载并发送视频",
  onChange: (v) => updateLinkSetting("videoEnabled", { bool: v }),
});
linkControls.videoMaxMB = linkMediaSec.addSlider({
  label: "视频上限",
  title: "允许下载并发送的最大视频体积（1～1000 MB）",
  min: 10,
  max: 500,
  step: 10,
  value: 100,
  format: (v) => `${Math.round(v)} MB`,
  onInput: (v) => scheduleLinkSetting("videoMaxMB", { int: Math.round(v) }),
});
linkControls.videoTimeout = linkMediaSec.addSlider({
  label: "视频超时",
  title: "视频下载与转码最大等待秒数",
  min: 15,
  max: 300,
  step: 5,
  value: 60,
  format: (v) => `${Math.round(v)} 秒`,
  onInput: (v) => scheduleLinkSetting("videoTimeout", { int: Math.round(v) }),
});
linkControls.tweetTextCard = linkMediaSec.addSwitch({
  label: "纯文推画卡片",
  title: "纯文字推文自动渲染推特卡片图片发送",
  onChange: (v) => updateLinkSetting("tweetTextCard", { bool: v }),
});
linkControls.tweetCardTheme = linkMediaSec.addSelect({
  label: "推卡配色",
  title: "推特卡片配色主题（自动按北京时间切换日夜）",
  options: [
    { value: "auto", label: "跟随日夜" },
    { value: "light", label: "固定浅色" },
    { value: "dark", label: "固定深色" },
  ],
  onChange: (v) => updateLinkSetting("tweetCardTheme", { text: v }),
});
linkControls.tweetCardMaxHeight = linkMediaSec.addSelect({
  label: "推卡封顶高度",
  title: "超长推文卡片像素高度封顶（0 表示不封顶完整绘制）",
  options: [
    { value: "0", label: "不封顶（默认）" },
    { value: "960", label: "960 px" },
    { value: "1600", label: "1600 px" },
    { value: "2400", label: "2400 px" },
    { value: "4000", label: "4000 px" },
  ],
  onChange: (v) => updateLinkSetting("tweetCardMaxHeight", { int: Number(v) || 0 }),
});
linkControls.artistMode = linkMediaSec.addSelect({
  label: "画师推文发法",
  title: "命中已确认画师的带图推文时的发送方式",
  options: [
    { value: "cardAndOriginals", label: "卡片加原图" },
    { value: "originalsOnly", label: "仅发原图" },
    { value: "off", label: "普通处理" },
  ],
  onChange: (v) => updateLinkSetting("artistMode", { text: v }),
});
linkControls.artistAutoDetect = linkMediaSec.addSwitch({
  label: "自动发现画师",
  title: "遇到带图原创推文作者时记录候选画师供确认",
  onChange: (v) => updateLinkSetting("artistAutoDetect", { bool: v }),
});
linkControls.stripHashtags = linkMediaSec.addSwitch({
  label: "去结尾标签",
  title: "去掉帖子结尾堆砌的 #标签",
  onChange: (v) => updateLinkSetting("stripTrailingHashtags", { bool: v }),
});

// Section 3: Translation
linkControls.translateEnabled = linkTransSec.addSwitch({
  label: "外文自动翻译",
  title: "对 X 等外文帖文附带中文译文",
  onChange: (v) => updateLinkSetting("translateEnabled", { bool: v }),
});
linkControls.translateTimeout = linkTransSec.addSlider({
  label: "翻译超时",
  min: 1,
  max: 60,
  step: 1,
  value: 15,
  format: (v) => `${Math.round(v)} 秒`,
  onInput: (v) => scheduleLinkSetting("translateTimeout", { int: Math.round(v) }),
});
linkControls.translateRetries = linkTransSec.addSlider({
  label: "超时重试",
  min: 0,
  max: 3,
  step: 1,
  value: 1,
  format: (v) => `${Math.round(v)} 次`,
  onInput: (v) => scheduleLinkSetting("translateRetries", { int: Math.round(v) }),
});

const linkLeftMainCard = h("div", { class: "sk-card" }, linkInspector.el);

// Left Bottom Card: Detailed Text Fields & Collapsible Advanced Controls
const sendersUsersInput = h("input", {
  type: "text",
  class: "sm",
  placeholder: "输入 QQ 号，多个用逗号隔开",
});
const sendersUsersSaveBtn = h("button", {
  type: "button",
  class: "hud-btn sm accent",
  text: "保存名单",
  onClick: () => updateLinkSetting("sendersUsers", { users: parseListTokens(sendersUsersInput.value) }),
});

const transTargetInput = h("input", { type: "text", class: "sm", placeholder: "简体中文" });
const transTargetSaveBtn = h("button", {
  type: "button",
  class: "hud-btn sm",
  text: "保存",
  onClick: () => updateLinkSetting("translateTarget", { text: transTargetInput.value.trim() }),
});
const transModelInput = h("input", { type: "text", class: "sm", placeholder: "留空跟随后台模型" });
const transModelSaveBtn = h("button", {
  type: "button",
  class: "hud-btn sm",
  text: "保存",
  onClick: () => updateLinkSetting("translateModel", { text: transModelInput.value.trim() }),
});

const emojiSec = createDrawerSection({ title: "表情回应与私聊提示", collapsed: true });
const startEmojiInp = h("input", { type: "text", class: "sm", placeholder: "289" });
const doneEmojiInp = h("input", { type: "text", class: "sm", placeholder: "124" });
const failEmojiInp = h("input", { type: "text", class: "sm", placeholder: "9" });
const privStatusInp = h("input", { type: "text", class: "sm", placeholder: "开始解析链接……" });
const emojiSaveBtn = h("button", {
  type: "button",
  class: "hud-btn sm accent",
  text: "保存提示与表情",
  onClick: async () => {
    await updateLinkSetting("startEmoji", { text: startEmojiInp.value.trim() });
    await updateLinkSetting("doneEmoji", { text: doneEmojiInp.value.trim() });
    await updateLinkSetting("failEmoji", { text: failEmojiInp.value.trim() });
    if (privStatusInp.value.trim()) {
      await updateLinkSetting("privateStatus", { text: privStatusInp.value.trim() });
    }
  },
});
emojiSec.body.append(
  h(
    "div",
    { class: "sk-field-grid-3" },
    h("label", { class: "sk-field" }, el("span", "sk-field-label", "开始表情 ID"), startEmojiInp),
    h("label", { class: "sk-field" }, el("span", "sk-field-label", "完成表情 ID"), doneEmojiInp),
    h("label", { class: "sk-field" }, el("span", "sk-field-label", "失败表情 ID"), failEmojiInp)
  ),
  h("label", { class: "sk-field" }, el("span", "sk-field-label", "私聊解析状态文字"), privStatusInp),
  emojiSaveBtn
);

const advNetSec = createDrawerSection({ title: "发送回声、限速与 X 线路", collapsed: true });
linkControls.sendEchoWaitMS = advNetSec.addSlider({
  label: "等回声毫秒",
  min: 500,
  max: 10000,
  step: 250,
  value: 2000,
  format: (v) => `${Math.round(v)} ms`,
  onInput: (v) => scheduleLinkSetting("sendEchoWaitMS", { int: Math.round(v) }),
});
linkControls.sendHistoryCheck = advNetSec.addSwitch({
  label: "翻历史核实",
  title: "等不到回声时翻历史记录确认是否已发成功",
  onChange: (v) => updateLinkSetting("sendHistoryCheck", { bool: v }),
});
linkControls.sendForwardVideo = advNetSec.addSwitch({
  label: "转发内嵌视频",
  title: "合并转发容器内尝试直接嵌入视频",
  onChange: (v) => updateLinkSetting("sendForwardVideo", { bool: v }),
});
linkControls.sendForwardQuoteReply = advNetSec.addSwitch({
  label: "引用带 reply",
  title: "合并转发里引用推文指向被引用节点",
  onChange: (v) => updateLinkSetting("sendForwardQuoteReply", { bool: v }),
});
linkControls.ratePerMinute = advNetSec.addSlider({
  label: "每分请求额度",
  min: 5,
  max: 300,
  step: 5,
  value: 60,
  format: (v) => `${Math.round(v)} 次`,
  onInput: (v) => scheduleLinkSetting("ratePerMinute", { int: Math.round(v) }),
});
linkControls.rateMaxWait = advNetSec.addSlider({
  label: "排队等待上限",
  min: 0,
  max: 120,
  step: 5,
  value: 45,
  format: (v) => `${Math.round(v)} 秒`,
  onInput: (v) => scheduleLinkSetting("rateMaxWait", { int: Math.round(v) }),
});
linkControls.xFXTimeout = advNetSec.addSlider({
  label: "X 主线时限",
  min: 1,
  max: 10,
  step: 1,
  value: 4,
  format: (v) => `${Math.round(v)} 秒`,
  onInput: (v) => scheduleLinkSetting("xFXTimeout", { int: Math.round(v) }),
});
linkControls.xSyndication = advNetSec.addSwitch({
  label: "X 官方兜底",
  title: "fx/vx 均失败时尝试 X 官方嵌入接口",
  onChange: (v) => updateLinkSetting("xSyndication", { bool: v }),
});

const linkLeftExtraCard = h(
  "div",
  { class: "sk-card" },
  h(
    "div",
    { class: "hud-pane-section" },
    h("div", { class: "hud-pane-section-head" }, el("span", "hud-pane-section-title", "群触发发送者 QQ 名单")),
    h("div", { class: "sk-inline-form" }, sendersUsersInput, sendersUsersSaveBtn)
  ),
  h(
    "div",
    { class: "hud-pane-section" },
    h("div", { class: "hud-pane-section-head" }, el("span", "hud-pane-section-title", "翻译语言与模型")),
    h("div", { class: "sk-inline-form" }, transTargetInput, transTargetSaveBtn),
    h("div", { class: "sk-inline-form" }, transModelInput, transModelSaveBtn)
  ),
  emojiSec.el,
  advNetSec.el
);

// Right Top Card: Proxy & Conversation Allow/Block List
const proxyInput = h("input", {
  type: "text",
  class: "sm",
  placeholder: "http://127.0.0.1:7897（留空直连）",
});
const proxySaveBtn = h("button", {
  type: "button",
  class: "hud-btn sm accent",
  text: "保存代理",
  onClick: () => updateLinkSetting("proxy", { text: proxyInput.value.trim() }),
});

let linkListMode = "whitelist";
let linkSelectedConvs = new Set();
const linkConvCountBadge = el("span", "hud-badge sm", "已选 0");
const linkListModeSel = createSelect({
  title: "决定下方勾选会话为允许展开的白名单或排除的黑名单",
  size: "sm",
  options: [
    { value: "whitelist", label: "仅展开已勾选会话（白名单）", selected: true },
    { value: "blacklist", label: "排除已勾选会话（黑名单）" },
  ],
  onChange: (val) => {
    linkListMode = val;
    if (!linkSyncing) {
      updateLinkSetting("list", { mode: linkListMode, conversations: [...linkSelectedConvs] });
    }
  },
});
const linkConvGridEl = el("div", "sk-conv-grid");

const linkNetCard = h(
  "div",
  { class: "sk-card" },
  h(
    "div",
    { class: "sk-card-head" },
    h("div", { class: "sk-card-head-text" }, el("div", "sk-card-title", "代理与会话展开名单")),
    linkConvCountBadge
  ),
  h(
    "div",
    { class: "hud-pane-section" },
    h("div", { class: "hud-pane-section-head" }, el("span", "hud-pane-section-title", "解析代理地址（重启接收生效）")),
    h("div", { class: "sk-inline-form" }, proxyInput, proxySaveBtn)
  ),
  h(
    "div",
    { class: "hud-pane-section" },
    h("div", { class: "hud-pane-section-head" }, el("span", "hud-pane-section-title", "生效模式与已知会话")),
    linkListModeSel,
    linkConvGridEl
  )
);

// Right Middle Card: Fine-Grained Per-Platform Controls
const siteCountBadge = el("span", "hud-badge sm", "0 / 0");
const siteSearchInp = h("input", {
  type: "search",
  class: "sm",
  placeholder: "筛选站点或子类型…",
  onInput: () => {
    siteSearchQuery = siteSearchInp.value.trim().toLowerCase();
    renderSiteList(lastPlatforms);
  },
});
const linkSitesListEl = el("div", "sk-site-list");
const linkSitesCard = h(
  "div",
  { class: "sk-card" },
  h(
    "div",
    { class: "sk-card-head" },
    h(
      "div",
      { class: "sk-card-head-text" },
      el("div", "sk-card-title", "各站点精细控制"),
      el("div", "sk-card-sub", "按站点调整开关、发图方式、翻译及页面子类型。")
    ),
    siteCountBadge
  ),
  siteSearchInp,
  linkSitesListEl
);

// Right Bottom Card: Collapsible Forward Card Appearance
const fwdSec = createDrawerSection({ title: "合并转发卡片外观", collapsed: true });
const fwdNodeInp = h("input", { type: "text", class: "sm", placeholder: "留空使用小号昵称" });
const fwdSourceInp = h("input", { type: "text", class: "sm", placeholder: "留空使用 QQ 默认标题" });
const fwdSummaryInp = h("input", { type: "text", class: "sm", placeholder: "留空使用 QQ 默认底部摘要" });
const fwdPromptInp = h("input", { type: "text", class: "sm", placeholder: "留空使用 QQ 默认外显文字" });
const fwdNewsInp = h("textarea", { class: "sk-textarea-sm", placeholder: "卡片预览文字（最多 2 行，留空默认）" });
const fwdSaveBtn = h("button", {
  type: "button",
  class: "hud-btn sm accent",
  text: "保存转发外观",
  onClick: () => {
    const news = fwdNewsInp.value
      .split("\n")
      .map((s) => s.trim())
      .filter(Boolean)
      .slice(0, 2);
    updateLinkSetting("forwardCard", {
      card: {
        NodeName: fwdNodeInp.value.trim(),
        Source: fwdSourceInp.value.trim(),
        Summary: fwdSummaryInp.value.trim(),
        Prompt: fwdPromptInp.value.trim(),
        News: news,
      },
    });
  },
});
fwdSec.body.append(
  h(
    "div",
    { class: "sk-field-grid-2" },
    h("label", { class: "sk-field" }, el("span", "sk-field-label", "节点昵称"), fwdNodeInp),
    h("label", { class: "sk-field" }, el("span", "sk-field-label", "卡片标题"), fwdSourceInp),
    h("label", { class: "sk-field" }, el("span", "sk-field-label", "底部摘要"), fwdSummaryInp),
    h("label", { class: "sk-field" }, el("span", "sk-field-label", "列表外显"), fwdPromptInp)
  ),
  h("label", { class: "sk-field" }, el("span", "sk-field-label", "预览内容（最多两行）"), fwdNewsInp),
  fwdSaveBtn
);
const linkFwdCard = h("div", { class: "sk-card" }, fwdSec.el);

const linksGrid = h(
  "div",
  { class: "sk-links-grid" },
  h("div", { class: "sk-col-stack" }, linkLeftMainCard, linkLeftExtraCard),
  h("div", { class: "sk-col-stack" }, linkNetCard, linkSitesCard, linkFwdCard)
);

linksPage.append(linksHead, cacheBarEl, linksGrid);
linksScroll.append(linksPage);
viewLinks.append(linksScroll);

// =========================================================================
// View 4: Keyword Reply Plugin
// =========================================================================
const kwScroll = el("div", "sk-view-scroll hud-scroll");
const kwPage = el("div", "hud-page-wrap sk-page-wide");

const kwStatusBadge = el("span", "hud-badge sm", "加载中");
let kwSyncing = false;
const kwGlobalSwitch = h("input", {
  type: "checkbox",
  class: "hud-switch-input",
  onChange: () => {
    if (kwSyncing || !kwConfig) return;
    saveKWConfig({ ...kwConfig, enabled: kwGlobalSwitch.checked }, kwGlobalSwitch.checked ? "已启用关键词回复" : "已暂停关键词回复");
  },
});
const kwAddRuleBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm accent",
    onClick: () => openKWRuleModal(null),
  },
  createIcon("plus", 14),
  el("span", "", "新增规则")
);

const kwHeroEl = h(
  "div",
  { class: "sk-hero" },
  h(
    "div",
    { class: "sk-hero-info" },
    h("div", { class: "sk-hero-title-row" }, el("span", "sk-hero-title", "关键词自动回复"), kwStatusBadge),
    el("div", "sk-hero-sub", "检测到群友消息命中规则后，随机等待 1–3 秒发送回复；自动跳过机器人自身消息并支持单群冷却防刷屏。")
  ),
  h(
    "div",
    { class: "sk-hero-actions" },
    h("label", { class: "hud-switch-row", title: "总开关，关闭后所有规则立即停止触发" }, el("span", "", "总开关"), kwGlobalSwitch),
    kwAddRuleBtn
  )
);

const kwRuleCountBadge = el("span", "hud-badge sm", "0 条");
const kwRuleListEl = el("div", "sk-flat-list");
const kwRulesCard = h(
  "div",
  { class: "sk-card" },
  h(
    "div",
    { class: "sk-card-head" },
    h(
      "div",
      { class: "sk-card-head-text" },
      el("div", "sk-card-title", "触发规则列表"),
      el("div", "sk-card-sub", "支持包含、完全匹配、前缀、后缀与正则表达式，按顺序命中首条启用规则。")
    ),
    kwRuleCountBadge
  ),
  kwRuleListEl
);

const kwScopeCountBadge = el("span", "hud-badge sm", "已选 0");
const kwScopeSel = createSelect({
  title: "控制关键词回复在哪些 QQ 会话生效",
  size: "sm",
  options: [
    { value: "whitelist", label: "仅已勾选会话（白名单）", selected: true },
    { value: "blacklist", label: "排除已勾选会话（黑名单）" },
    { value: "all", label: "全部已接入 QQ 会话" },
  ],
  onChange: (val) => {
    if (kwSyncing || !kwConfig) return;
    saveKWConfig({ ...kwConfig, scopeMode: val }, "已更新生效范围模式");
  },
});
const kwConvGridEl = el("div", "sk-conv-grid");
const kwScopeCard = h(
  "div",
  { class: "sk-card" },
  h(
    "div",
    { class: "sk-card-head" },
    h(
      "div",
      { class: "sk-card-head-text" },
      el("div", "sk-card-title", "生效会话范围"),
      el("div", "sk-card-sub", "默认白名单保护，勾选目标群聊或切到全部后立即生效。")
    ),
    kwScopeCountBadge
  ),
  kwScopeSel,
  kwConvGridEl
);

const kwTestInput = h("input", {
  type: "text",
  class: "sm",
  placeholder: "输入模拟消息测试匹配，如：今晚吃什么",
  onKeydown: (e) => {
    if (e.key === "Enter") runKWTest();
  },
});
const kwTestBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm",
    onClick: () => runKWTest(),
  },
  createIcon("search", 13),
  el("span", "", "测试")
);
const kwTestOutEl = el("div", "sk-kw-result");
kwTestOutEl.hidden = true;

const kwTestCard = h(
  "div",
  { class: "sk-card" },
  h(
    "div",
    { class: "sk-card-head" },
    h(
      "div",
      { class: "sk-card-head-text" },
      el("div", "sk-card-title", "在线匹配测试"),
      el("div", "sk-card-sub", "仅验证规则命中与回复结果，不会向 QQ 发消息。")
    )
  ),
  h("div", { class: "sk-inline-form" }, kwTestInput, kwTestBtn),
  kwTestOutEl
);

const kwGrid = h(
  "div",
  { class: "sk-two-col" },
  kwRulesCard,
  h("div", { class: "sk-col-stack" }, kwScopeCard, kwTestCard)
);

kwPage.append(kwHeroEl, kwGrid);
kwScroll.append(kwPage);
viewKWReply.append(kwScroll);

function openKWRuleModal(existingRule) {
  const isEdit = Boolean(existingRule);
  const draft = existingRule
    ? { ...existingRule }
    : {
        id: "",
        name: "",
        enabled: true,
        matchType: "contains",
        keywords: [],
        caseSensitive: false,
        replyType: "text",
        reply: "",
        replies: [],
        delayMinMs: 1000,
        delayMaxMs: 3000,
        cooldownSec: 15,
      };

  const nameInp = h("input", { type: "text", value: draft.name || "", placeholder: "例如：吃什么附和（可选）" });
  let matchTypeVal = draft.matchType || "contains";
  const matchSel = createSelect({
    size: "sm",
    value: matchTypeVal,
    options: MATCH_TYPE_OPTIONS.map((o) => ({ ...o, selected: o.value === matchTypeVal })),
    onChange: (v) => { matchTypeVal = v; },
  });

  const kwArea = h("textarea", {
    value: (draft.keywords || []).join("\n"),
    placeholder: "每行一个触发词（也支持逗号分隔），例如：\n吃什么\n吃啥",
  });

  const caseInp = h("input", {
    type: "checkbox",
    class: "hud-switch-input",
    checked: Boolean(draft.caseSensitive),
  });

  let replyTypeVal = draft.replyType || "text";
  const replyArea = h("textarea", {
    value: replyTypeVal === "random" ? (draft.replies || [draft.reply || ""]).filter(Boolean).join("\n") : (draft.reply || ""),
    placeholder: replyTypeVal === "random" ? "每行一条候选回复，触发时随机选一条" : "输入固定回复内容，例如：是啊 吃什么",
  });
  const replySel = createSelect({
    size: "sm",
    value: replyTypeVal,
    options: REPLY_TYPE_OPTIONS.map((o) => ({ ...o, selected: o.value === replyTypeVal })),
    onChange: (v) => {
      replyTypeVal = v;
      replyArea.placeholder = v === "random" ? "每行一条候选回复，触发时随机选一条" : "输入固定回复内容，例如：是啊 吃什么";
    },
  });

  const delayMinInp = h("input", {
    type: "number",
    min: "0",
    max: "30",
    step: "0.5",
    value: String((Number(draft.delayMinMs) || 0) / 1000),
  });
  const delayMaxInp = h("input", {
    type: "number",
    min: "0",
    max: "30",
    step: "0.5",
    value: String((Number(draft.delayMaxMs) || 3000) / 1000),
  });
  const cooldownInp = h("input", {
    type: "number",
    min: "0",
    max: "86400",
    step: "1",
    value: String(draft.cooldownSec ?? 15),
  });

  const form = h(
    "div",
    { class: "sk-modal-form" },
    h(
      "div",
      { class: "sk-field-grid-2" },
      h("label", { class: "sk-field" }, el("span", "sk-field-label", "规则名称"), nameInp),
      h("label", { class: "sk-field" }, el("span", "sk-field-label", "匹配类型"), matchSel)
    ),
    h("label", { class: "sk-field" }, el("span", "sk-field-label", "触发关键词"), kwArea),
    h(
      "div",
      { class: "sk-field-grid-2" },
      h("label", { class: "sk-field" }, el("span", "sk-field-label", "回复类型"), replySel),
      h("label", { class: "hud-switch-row" }, el("span", "", "区分大小写"), caseInp)
    ),
    h("label", { class: "sk-field" }, el("span", "sk-field-label", "回复内容"), replyArea),
    h(
      "div",
      { class: "sk-field-grid-3" },
      h("label", { class: "sk-field" }, el("span", "sk-field-label", "最小延迟（秒）"), delayMinInp),
      h("label", { class: "sk-field" }, el("span", "sk-field-label", "最大延迟（秒）"), delayMaxInp),
      h("label", { class: "sk-field" }, el("span", "sk-field-label", "同群冷却（秒）"), cooldownInp)
    )
  );

  openModal({
    title: isEdit ? "编辑关键词规则" : "新增关键词规则",
    width: 520,
    body: form,
    actions: [
      { label: "取消", onClick: ({ close }) => close(false) },
      {
        label: isEdit ? "保存修改" : "添加规则",
        accent: true,
        onClick: async ({ close }) => {
          if (!kwConfig) return;
          const kws = matchTypeVal === "regex"
            ? kwArea.value.split("\n").map((s) => s.trim()).filter(Boolean)
            : parseListTokens(kwArea.value);
          if (kws.length === 0) {
            showToast("请至少填写 1 个触发关键词", { tone: "warn" });
            return;
          }
          const minMS = Math.round(Math.max(0, Number(delayMinInp.value) || 0) * 1000);
          const maxMS = Math.round(Math.max(0, Number(delayMaxInp.value) || 0) * 1000);
          const cdSec = Math.max(0, Math.round(Number(cooldownInp.value) || 0));
          const replies = replyTypeVal === "random"
            ? replyArea.value.split("\n").map((s) => s.trim()).filter(Boolean)
            : [];
          const replyStr = replyTypeVal === "random" ? (replies[0] || "") : replyArea.value.trim();
          if (!replyStr) {
            showToast("请填写回复内容", { tone: "warn" });
            return;
          }
          const nextRule = {
            id: draft.id || "",
            name: nameInp.value.trim(),
            enabled: draft.enabled !== false,
            matchType: matchTypeVal,
            keywords: kws,
            caseSensitive: caseInp.checked,
            replyType: replyTypeVal,
            reply: replyStr,
            replies,
            delayMinMs: minMS,
            delayMaxMs: maxMS,
            cooldownSec: cdSec,
            conversations: draft.conversations || undefined,
          };
          const nextRules = [...(kwConfig.rules || [])];
          if (isEdit) {
            const idx = nextRules.findIndex((r) => r.id === existingRule.id);
            if (idx >= 0) nextRules[idx] = nextRule;
            else nextRules.push(nextRule);
          } else {
            nextRules.push(nextRule);
          }
          const ok = await saveKWConfig({ ...kwConfig, rules: nextRules }, isEdit ? "规则已更新并热生效" : "新规则已添加并热生效");
          if (ok) close(true);
        },
      },
    ],
  });
}

// =========================================================================
// View 5: Group Gates
// =========================================================================
const gatesScroll = el("div", "sk-view-scroll hud-scroll");
const gatesPage = el("div", "hud-page-wrap sk-page-narrow");
const gatesCountBadge = el("span", "hud-badge sm", "0 群");
const gateListEl = el("div", "sk-flat-list");
const gatesCard = h(
  "div",
  { class: "sk-card" },
  h(
    "div",
    { class: "sk-card-head" },
    h(
      "div",
      { class: "sk-card-head-text" },
      el("div", "sk-card-title", "群聊发言闸门"),
      el("div", "sk-card-sub", "支持随时将群聊下调为「试运行」或「关闭」；正式开口保持由主配置确认。")
    ),
    gatesCountBadge
  ),
  gateListEl
);
gatesPage.append(gatesCard);
gatesScroll.append(gatesPage);
viewGates.append(gatesScroll);

// =========================================================================
// Bottom Collapsible Live Console & Slim Status Footer
// =========================================================================
const consoleHost = el("div", "sk-console-host");
const logConsole = createConsolePanel({ maxEntries: 600, height: 180 });
consoleHost.append(logConsole.el);
wb.bottom.append(consoleHost);

const sseBadge = el("span", "hud-badge xs", "实时流未连");
wb.statusLeft.prepend(sseBadge);

const statusLogBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn xs ghost sk-status-link",
    title: "展开或收起实时日志抽屉",
    onClick: () => wb.setPaneOpen("bottom", wb.bottomPane.classList.contains("collapsed")),
  },
  createIcon("terminal", 12),
  el("span", "", "日志")
);
const statusRightBadge = el("span", "hud-truncate hud-num", "localhost:7720");
wb.statusRight.append(statusLogBtn, statusRightBadge);

// =========================================================================
// Renderers
// =========================================================================
function renderPipeline(status) {
  pipelineEl.textContent = "";
  const sumika = status?.sumika || {};
  const proto = status?.protocol || {};
  const lastOC = proto.lastOneClick;

  let steps;
  if (lastOC && Array.isArray(lastOC.steps) && lastOC.steps.length === 4) {
    steps = lastOC.steps;
  } else {
    const bots = (proto.processes || []).filter((p) => p.role === "bot");
    const owners = (proto.processes || []).filter((p) => p.role === "owner");
    const injectedBot = bots.find((p) => p.injected && p.connected);
    steps = [
      {
        name: "协议端服务",
        state: proto.reachable ? "ok" : "warn",
        detail: proto.reachable
          ? `在线 (${proto.endpoint})${proto.managedRunning ? ` · PID ${proto.managedPid}` : ""}`
          : `未运行 (${proto.endpoint || "127.0.0.1:5099"})`,
      },
      {
        name: "机器人小号",
        state: bots.length > 0 ? "ok" : "warn",
        detail: bots.length > 0
          ? `发现 ${bots.length} 个小号${owners.length ? `，已跳过 ${owners.length} 个大号` : ""}`
          : proto.authError || (owners.length ? `仅见 ${owners.length} 个大号（已锁定跳过）` : "尚未检测到小号 QQ"),
      },
      {
        name: "精准注入",
        state: injectedBot ? "ok" : (bots.length > 0 ? "pending" : "warn"),
        detail: injectedBot
          ? `小号 ${injectedBot.uinMasked}（PID ${injectedBot.pid}）已连接`
          : bots.length > 0 ? "小号已就绪，可点击一键注入" : "等待小号进程",
      },
      {
        name: "Sumika 接收",
        state: sumika.phase === "receiving" ? "ok" : (sumika.phase === "blocked" ? "error" : "pending"),
        detail: sumika.connection || phaseLabel(sumika.phase),
      },
    ];
  }

  for (const s of steps) {
    const cleanName = String(s.name || "").replace(/^\d+\.\s*/, "");
    const stateText = s.state === "ok" ? "正常" : s.state === "error" ? "失败" : s.state === "warn" ? "待处理" : s.state === "running" ? "执行中" : "等待";
    const tone = s.state === "ok" ? "tone-ok" : s.state === "error" ? "tone-danger" : s.state === "warn" ? "tone-warn" : s.state === "running" ? "tone-accent" : "";
    pipelineEl.append(
      h(
        "div",
        { class: "sk-step" },
        h(
          "div",
          { class: "sk-step-top" },
          el("span", "sk-step-name", cleanName),
          el("span", `hud-badge ${tone}`, stateText)
        ),
        el("div", "sk-step-detail", s.detail || "--")
      )
    );
  }
}

function renderProcesses(proto) {
  procListEl.textContent = "";
  if (!proto) {
    procListEl.append(createEmptyState({ compact: true, icon: "inbox", title: "协议端托管未启用" }).el);
    return;
  }
  if (!proto.reachable) {
    procListEl.append(
      createEmptyState({
        compact: true,
        icon: "rocket",
        title: "协议端尚未运行",
        description: "点击上方「启动协议端」或「一键注入并连接」自动拉起。",
      }).el
    );
    return;
  }
  if (proto.authError) {
    procListEl.append(
      createEmptyState({
        compact: true,
        icon: "lock",
        title: "需要协议端鉴权密码",
        description: proto.authError,
      }).el
    );
    return;
  }
  const list = proto.processes || [];
  if (list.length === 0) {
    procListEl.append(createEmptyState({ compact: true, icon: "users", title: "未检测到运行中的 QQ 进程" }).el);
    return;
  }

  for (const p of list) {
    const isBot = p.role === "bot";
    const isOwner = p.role === "owner";
    const roleTag = isBot
      ? el("span", "hud-badge tone-ok", "小号")
      : isOwner
        ? el("span", "hud-badge tone-warn", "大号保护")
        : p.role === "other"
          ? el("span", "hud-badge", "未配置")
          : el("span", "hud-badge", "未登录");

    const titleText = p.nickname
      ? `${p.nickname} (${p.uinMasked || "--"})`
      : p.uinMasked || `PID ${p.pid}`;
    const stateDesc = p.injected
      ? (p.connected ? `PID ${p.pid} · 已注入并连接` : `PID ${p.pid} · ${p.status || "连接中"}`)
      : (p.injectBlockReason || `PID ${p.pid} · 未注入`);

    const actions = el("div", "sk-row-actions");
    if (isBot) {
      if (p.injected) {
        actions.append(
          h("button", {
            type: "button",
            class: "hud-btn xs ghost",
            text: "卸载",
            title: `卸载 PID ${p.pid} 的 Hook 注入`,
            onClick: () => runAction("/api/protocol/unload", { pid: p.pid }, `已卸载小号 PID ${p.pid}`),
          })
        );
      } else {
        actions.append(
          h("button", {
            type: "button",
            class: "hud-btn xs accent",
            text: "注入",
            title: `仅注入此机器人小号进程（PID ${p.pid}）`,
            onClick: () => runAction("/api/protocol/inject", { pid: p.pid }, `已精准注入小号 PID ${p.pid}`),
          })
        );
      }
    } else if (isOwner) {
      actions.append(
        h("span", { class: "sk-lock-chip", title: p.injectBlockReason || "大号已硬锁定禁止注入" }, createIcon("lock", 12), el("span", "", "已锁"))
      );
    }

    procListEl.append(
      h(
        "div",
        { class: "hud-list-row" },
        h(
          "div",
          { class: "sk-row-meta" },
          h("div", { class: "sk-row-title" }, el("span", "hud-truncate", titleText), roleTag),
          el("div", "sk-row-sub", stateDesc)
        ),
        actions
      )
    );
  }
}

function renderStatus(data) {
  lastStatus = data;
  const s = data.sumika || {};
  const p = data.protocol || {};
  const receiving = s.phase === "receiving";

  const phaseText = phaseLabel(s.phase);
  patchText(phaseBadge, phaseText);
  phaseBadge.className = "hud-badge sm " + (receiving ? "tone-ok" : s.phase === "blocked" ? "tone-danger" : "");

  patchText(statusRightBadge, `${data.url || "http://localhost:7720"} · PID ${s.pid || "--"}`);
  wb.setStatusHint(s.reason || s.selfcheck || s.env || "运行正常");

  topRecvBtn.replaceChildren(createIcon(receiving ? "pause" : "play", 14), el("span", "", receiving ? "停止接收" : "开始接收"));
  topRecvBtn.classList.toggle("active", receiving);

  const busyOC = Boolean(p.oneClickRunning);
  topOneClickBtn.disabled = busyOC;
  heroOneClickBtn.disabled = busyOC;

  patchText(heroTitleEl, receiving ? "正在接收 QQ 消息与链接" : `当前状态：${phaseText}`);
  patchText(heroProtoBadge, p.reachable ? "协议端在线" : "协议端未运行");
  heroProtoBadge.title = p.reachable ? `协议端类型：${p.protocolKind || "WebUI"} · ${p.endpoint || ""}` : "协议端尚未启动";
  heroProtoBadge.className = "hud-badge sm " + (p.reachable ? "tone-ok" : "tone-warn");
  const onlineCount = (p.onlineAccounts || []).length;
  patchText(heroOnlineBadge, `在线小号 ${onlineCount}`);
  heroOnlineBadge.className = "hud-badge sm " + (onlineCount > 0 ? "tone-accent" : "");
  patchText(
    heroSubEl,
    s.connection
      ? `OneBot ${s.connection} · 绑定小号 ${s.account || "未指定"}`
      : (s.reason || `绑定小号 ${s.account || "未指定"} · 协议端 ${p.endpoint || "127.0.0.1:5099"}`)
  );

  patchText(pwdBadge, p.hasPassword ? "密码已存" : "待填密码");
  pwdBadge.className = "hud-badge sm " + (p.hasPassword ? "tone-ok" : "tone-warn");
  patchText(
    pwdStatusHint,
    p.hasPassword
      ? "协议端 WebUI 密码已加密存入本地密钥库，如需修改可直接覆盖或清空。"
      : "填写一次协议端 WebUI 密码即可免开浏览器精准注入小号。"
  );
  if (!authCollapsedSynced) {
    authCollapsedSynced = true;
    authSec.setCollapsed(Boolean(p.hasPassword));
  }

  alertsWrap.textContent = "";
  const alerts = s.alerts || [];
  alertsWrap.hidden = alerts.length === 0;
  for (const al of alerts) {
    alertsWrap.append(
      createAlertBanner({
        tone: "warn",
        title: al.title || "运行提醒",
        description: al.body || "",
        dismissible: false,
      }).el
    );
  }

  renderPipeline(data);
  renderProcesses(p);

  toggleSyncing = true;
  swAutoRecvInp.checked = Boolean(s.autoReceive);
  if (typeof s.autostart === "boolean") {
    swAutostartInp.checked = s.autostart;
  }
  toggleSyncing = false;

  kvStackEl.textContent = "";
  const kvRows = [
    ["绑定小号", s.account || "未指定"],
    ["OneBot 连接", s.connection || (receiving ? "连接中" : "未连接")],
    ["协议端地址", p.endpoint || "--"],
    ["托管协议端", p.managedRunning ? `PID ${p.managedPid}` : "外部/未托管"],
    ["活跃回合", String(s.runningTurns || 0)],
    ["看门狗", s.watchdog || "独立运行"],
    ["构建版本", s.version || "--"],
    ["环境自检", s.selfcheck || s.env || "正常"],
    ["数据目录", s.dataDir || "--"],
  ];
  for (const [k, v] of kvRows) {
    kvStackEl.append(
      h("div", { class: "hud-kv-row" }, el("span", "hud-kv-key", k), h("span", { class: "hud-kv-val", title: v, text: v }))
    );
  }
}

function renderMediaCache(stats) {
  if (!stats || !stats.enabled) {
    patchText(cacheSubEl, "跨群转发同一推文或图片/视频时自动零拷贝复用（接收启动后生效）。");
    patchText(cacheEntriesBadge, "未启动");
    patchText(cacheBytesBadge, "0 MB");
    patchText(cacheHitsBadge, "复用 0 次");
    cacheClearBtn.disabled = true;
    return;
  }
  const ttlMin = Math.max(1, Math.round((stats.ttlSeconds || 600) / 60));
  const maxMB = Math.max(1, Math.round((stats.maxBytes || (256 * 1024 * 1024)) / (1024 * 1024)));
  const totalReuse = (stats.hits || 0) + (stats.coalesced || 0);
  patchText(cacheSubEl, `图片内存零拷贝 + 视频硬链接复用（有效期 ${ttlMin} 分钟 · 上限 ${maxMB} MB；网页元数据另有 24 小时持久缓存）。`);
  patchText(cacheEntriesBadge, `已缓 ${stats.entries || 0} 项`);
  patchText(cacheBytesBadge, fmtMB(stats.bytes));
  patchText(cacheHitsBadge, `复用 ${totalReuse} 次`);
  cacheHitsBadge.title = `缓存命中 ${stats.hits || 0} 次 · 并发合并 ${stats.coalesced || 0} 次 · 首次下载 ${stats.misses || 0} 次`;
  cacheClearBtn.disabled = !(stats.entries > 0);
}

function renderSiteList(platforms) {
  linkSitesListEl.textContent = "";
  const list = platforms || [];
  const enabledCount = list.filter((p) => p.enabled).length;
  patchText(siteCountBadge, `${enabledCount} / ${list.length} 已启`);

  const q = siteSearchQuery;
  const filtered = q
    ? list.filter((p) => {
        if ((p.label || "").toLowerCase().includes(q) || (p.id || "").toLowerCase().includes(q)) return true;
        return (p.kinds || []).some((k) => (k.label || "").toLowerCase().includes(q) || (k.id || "").toLowerCase().includes(q));
      })
    : list;

  if (filtered.length === 0) {
    linkSitesListEl.append(createEmptyState({ compact: true, icon: "search", title: "没有匹配的站点" }).el);
    return;
  }

  for (const p of filtered) {
    const imgModeSel = createSelect({
      size: "xs",
      title: `${p.label || p.id} 发图方式`,
      value: p.imageMode || "auto",
      options: [
        { value: "auto", label: "普通发图", selected: (p.imageMode || "auto") === "auto" },
        { value: "rotate", label: "旋转180°", selected: p.imageMode === "rotate" },
        { value: "forward", label: "转发180°", selected: p.imageMode === "forward" },
      ],
      onChange: (val) => updateLinkSetting("platformImage", { site: p.id, text: val }),
    });

    const sw = h("input", {
      type: "checkbox",
      class: "hud-switch-input",
      checked: Boolean(p.enabled),
      title: `开启或关闭 ${p.label || p.id} 自动展开`,
      onChange: () => updateLinkSetting("platformEnabled", { site: p.id, bool: sw.checked }),
    });

    const controls = el("div", "sk-site-controls");
    if (p.translatable) {
      const trChip = h("button", {
        type: "button",
        class: "hud-tag-chip" + (p.translateOn ? " active" : ""),
        title: `${p.label || p.id} 正文自动翻译开关`,
        text: "翻译",
        onClick: () => updateLinkSetting("platformTranslate", { site: p.id, bool: !p.translateOn }),
      });
      controls.append(trChip);
    }

    const kinds = p.kinds || [];
    let kindsRow = null;
    if (kinds.length > 1) {
      const autoExpand = kinds.length <= 4 && !q;
      const isOpen = expandedSiteKinds.has(p.id) || (q && !autoExpand) || autoExpand;
      const enabledKinds = kinds.filter((k) => k.enabled).length;
      if (kinds.length > 4) {
        const toggleKindsBtn = h("button", {
          type: "button",
          class: "hud-btn xs ghost",
          title: `展开或收起 ${p.label || p.id} 的页面子类型开关`,
          text: `子类型 ${enabledKinds}/${kinds.length}`,
          onClick: () => {
            if (expandedSiteKinds.has(p.id)) expandedSiteKinds.delete(p.id);
            else expandedSiteKinds.add(p.id);
            renderSiteList(lastPlatforms);
          },
        });
        controls.append(toggleKindsBtn);
      }
      kindsRow = el("div", "sk-chip-row");
      kindsRow.hidden = !isOpen;
      for (const k of kinds) {
        kindsRow.append(
          h("button", {
            type: "button",
            class: "hud-tag-chip" + (k.enabled ? " active" : ""),
            title: `${p.label || p.id} · ${k.label}（${k.id}）`,
            text: k.label,
            onClick: () => updateLinkSetting("kindEnabled", { site: p.id, text: k.id, bool: !k.enabled }),
          })
        );
      }
    }

    controls.append(imgModeSel, sw);
    const item = h(
      "div",
      { class: "sk-site-item" },
      h("div", { class: "sk-site-top" }, el("span", "sk-site-name", p.label || p.id), controls)
    );
    if (kindsRow) item.append(kindsRow);
    linkSitesListEl.append(item);
  }
}

function renderLinks(view, platforms = lastPlatforms, cacheStats = lastMediaCache) {
  renderMediaCache(cacheStats);
  if (!view) return;
  const cfg = view.Configured || {};
  const exp = cfg.Expand || {};
  const rate = cfg.Rate || {};
  const xCfg = cfg.X || {};
  const sendCfg = exp.Send || {};
  const cardCfg = exp.TweetCard || {};
  const artistCfg = exp.Artist || {};
  const transCfg = exp.Translate || {};
  const fwdCfg = exp.Forward || {};

  patchText(linkStatusSub, view.RunningReason || "所有开关修改后立即热生效，并自动备份配置。");
  patchText(linkStatusBadge, exp.Enabled ? "已开启展开" : "展开已关");
  linkStatusBadge.className = "hud-badge sm " + (exp.Enabled ? "tone-ok" : "tone-warn");

  linkSyncing = true;
  linkControls.enabled.setValue(Boolean(exp.Enabled), false);
  linkControls.contextEnabled.setValue(Boolean(cfg.ContextEnabled), false);
  linkControls.bareBiliID.setValue(Boolean(exp.BareBiliID), false);
  linkControls.maxLinks.setValue(Number(exp.MaxLinks) || 3, false);
  linkControls.sendersMode.setValue(exp.Senders?.Mode || "all", false);

  linkControls.directImageMax.setValue(Number(exp.DirectImageMax) || 3, false);
  linkControls.imageMaxMB.setValue(Number(exp.ImageMaxMB) || 20, false);
  linkControls.rotateOnReject.setValue(Boolean(exp.RotateOnReject), false);
  linkControls.panoramaOriginals.setValue(Boolean(exp.PanoramaOriginals), false);
  linkControls.videoEnabled.setValue(Boolean(exp.Video?.Enabled), false);
  linkControls.videoMaxMB.setValue(Math.min(500, Math.max(10, Number(exp.Video?.MaxMB) || 100)), false);
  linkControls.videoTimeout.setValue(Math.min(300, Math.max(15, Number(exp.Video?.TimeoutSeconds) || 60)), false);
  linkControls.tweetTextCard.setValue(Boolean(cardCfg.TextOnly), false);
  linkControls.tweetCardTheme.setValue(cardCfg.Theme || "auto", false);
  const mh = String(Number(cardCfg.MaxHeight) || 0);
  const presetHeights = ["0", "960", "1600", "2400", "4000"];
  linkControls.tweetCardMaxHeight.setValue(presetHeights.includes(mh) ? mh : "0", false);
  linkControls.artistMode.setValue(artistCfg.Mode || "cardAndOriginals", false);
  linkControls.artistAutoDetect.setValue(Boolean(artistCfg.AutoDetect), false);
  linkControls.stripHashtags.setValue(Boolean(exp.Text?.StripTrailingHashtags), false);

  linkControls.translateEnabled.setValue(Boolean(transCfg.Enabled), false);
  linkControls.translateTimeout.setValue(Number(transCfg.TimeoutSeconds) || 15, false);
  linkControls.translateRetries.setValue(Number(transCfg.Retries ?? 1), false);

  linkControls.sendEchoWaitMS.setValue(Number(sendCfg.EchoWaitMS) || 2000, false);
  linkControls.sendHistoryCheck.setValue(Boolean(sendCfg.HistoryCheck), false);
  linkControls.sendForwardVideo.setValue(Boolean(sendCfg.ForwardVideo), false);
  linkControls.sendForwardQuoteReply.setValue(Boolean(sendCfg.ForwardQuoteReply), false);
  linkControls.ratePerMinute.setValue(Math.min(300, Math.max(5, Number(rate.PerMinute) || 60)), false);
  linkControls.rateMaxWait.setValue(Math.min(120, Math.max(0, Number(rate.MaxWaitSeconds ?? 45))), false);
  linkControls.xFXTimeout.setValue(Number(xCfg.FXTimeoutSeconds) || 4, false);
  linkControls.xSyndication.setValue(Boolean(xCfg.Syndication), false);

  sendersUsersInput.value = (exp.Senders?.Users || []).join(", ");
  transTargetInput.value = transCfg.Target || "简体中文";
  transModelInput.value = transCfg.Model || "";
  startEmojiInp.value = exp.StartEmoji || "";
  doneEmojiInp.value = exp.DoneEmoji || "";
  failEmojiInp.value = exp.FailEmoji || "";
  privStatusInp.value = exp.PrivateStatus || "";

  fwdNodeInp.value = fwdCfg.NodeName || "";
  fwdSourceInp.value = fwdCfg.Source || "";
  fwdSummaryInp.value = fwdCfg.Summary || "";
  fwdPromptInp.value = fwdCfg.Prompt || "";
  fwdNewsInp.value = (fwdCfg.News || []).join("\n");

  proxyInput.value = cfg.Proxy || "";
  linkListMode = exp.Mode || "whitelist";
  linkListModeSel.value = linkListMode;
  linkSelectedConvs = new Set(exp.Conversations || []);
  linkSyncing = false;

  patchText(linkConvCountBadge, `已选 ${linkSelectedConvs.size}`);

  linkConvGridEl.textContent = "";
  const known = view.KnownConversations || [];
  if (known.length === 0) {
    linkConvGridEl.append(createEmptyState({ compact: true, icon: "users", title: "暂无已知 QQ 会话记录" }).el);
  } else {
    for (const c of known) {
      const checked = linkSelectedConvs.has(c.ID);
      const cb = h("input", {
        type: "checkbox",
        checked,
        onChange: () => {
          if (cb.checked) linkSelectedConvs.add(c.ID);
          else linkSelectedConvs.delete(c.ID);
          updateLinkSetting("list", { mode: linkListMode, conversations: [...linkSelectedConvs] });
        },
      });
      const labelText = c.Name || c.Target || maskConversation(c.ID);
      linkConvGridEl.append(
        h("label", { class: "hud-check-row", title: `${labelText} (${c.Target || c.ID})` }, cb, el("span", "hud-truncate", labelText))
      );
    }
  }

  renderSiteList(platforms);
}

function renderKWReply() {
  if (!kwConfig) return;
  kwSyncing = true;
  kwGlobalSwitch.checked = Boolean(kwConfig.enabled);
  kwScopeSel.value = kwConfig.scopeMode || "whitelist";
  kwSyncing = false;

  patchText(kwStatusBadge, kwConfig.enabled ? "已启用" : "已暂停");
  kwStatusBadge.className = "hud-badge sm " + (kwConfig.enabled ? "tone-ok" : "tone-warn");

  const rules = kwConfig.rules || [];
  patchText(kwRuleCountBadge, `${rules.length} 条`);
  kwRuleListEl.textContent = "";

  if (rules.length === 0) {
    kwRuleListEl.append(
      createEmptyState({
        compact: true,
        icon: "sparkles",
        title: "暂无关键词规则",
        description: "点击右上角「新增规则」创建第一条自动回复规则。",
        actions: [{ label: "新增规则", accent: true, icon: "plus", onClick: () => openKWRuleModal(null) }],
      }).el
    );
  } else {
    for (const r of rules) {
      const matchLabel = MATCH_TYPE_LABELS[r.matchType] || r.matchType || "包含";
      const kwPreview = (r.keywords || []).slice(0, 4).join(" / ") + ((r.keywords || []).length > 4 ? ` 等 ${r.keywords.length} 个` : "");
      const replyPreview = r.replyType === "random" && (r.replies || []).length > 1
        ? `随机 ${r.replies.length} 条（如：${r.replies[0]}）`
        : (r.reply || "");
      const titleText = r.name || (r.keywords && r.keywords[0]) || r.id;

      const sw = h("input", {
        type: "checkbox",
        class: "hud-switch-input",
        checked: Boolean(r.enabled),
        title: "启用或停用此规则",
        onChange: () => {
          const next = (kwConfig.rules || []).map((x) => (x.id === r.id ? { ...x, enabled: sw.checked } : x));
          saveKWConfig({ ...kwConfig, rules: next }, sw.checked ? "规则已启用" : "规则已停用");
        },
      });

      const editBtn = h(
        "button",
        {
          type: "button",
          class: "hud-btn xs ghost icon-only",
          title: "编辑规则",
          onClick: () => openKWRuleModal(r),
        },
        createIcon("pen", 12)
      );

      const delBtn = h(
        "button",
        {
          type: "button",
          class: "hud-btn xs ghost icon-only",
          title: "删除规则",
          onClick: () => {
            const next = (kwConfig.rules || []).filter((x) => x.id !== r.id);
            saveKWConfig({ ...kwConfig, rules: next }, "已删除规则");
          },
        },
        createIcon("trash", 12)
      );

      kwRuleListEl.append(
        h(
          "div",
          { class: "hud-list-row" },
          h(
            "div",
            { class: "sk-row-meta" },
            h(
              "div",
              { class: "sk-row-title" },
              el("span", "hud-truncate", titleText),
              el("span", "hud-badge", matchLabel),
              r.replyType === "random" ? el("span", "hud-badge tone-accent", "随机回复") : null
            ),
            el("div", "sk-row-sub-wrap", `触发词：${kwPreview}  ·  回复：${replyPreview}`),
            el("div", "sk-row-sub", `随机延迟 ${fmtDelayRange(r.delayMinMs, r.delayMaxMs)} · 冷却 ${r.cooldownSec || 0} 秒`)
          ),
          h("div", { class: "sk-row-actions" }, sw, editBtn, delBtn)
        )
      );
    }
  }

  // Scope conversations checklist
  const selectedSet = new Set(kwConfig.conversations || []);
  patchText(kwScopeCountBadge, kwConfig.scopeMode === "all" ? "全部会话" : `已选 ${selectedSet.size}`);
  kwConvGridEl.textContent = "";
  kwConvGridEl.hidden = kwConfig.scopeMode === "all";
  if (kwConfig.scopeMode !== "all") {
    if (!kwKnownConvs || kwKnownConvs.length === 0) {
      kwConvGridEl.append(createEmptyState({ compact: true, icon: "users", title: "暂无已知 QQ 会话记录" }).el);
    } else {
      for (const c of kwKnownConvs) {
        const cb = h("input", {
          type: "checkbox",
          checked: selectedSet.has(c.ID),
          onChange: () => {
            const next = new Set(kwConfig.conversations || []);
            if (cb.checked) next.add(c.ID);
            else next.delete(c.ID);
            saveKWConfig({ ...kwConfig, conversations: [...next] }, "已更新关键词生效会话");
          },
        });
        const labelText = c.Name || c.Target || maskConversation(c.ID);
        kwConvGridEl.append(
          h("label", { class: "hud-check-row", title: `${labelText} (${c.Target || c.ID})` }, cb, el("span", "hud-truncate", labelText))
        );
      }
    }
  }
}

async function refreshHistory(reloadConvs = false) {
  if (reloadConvs) {
    try {
      const data = await apiGet("/api/history/conversations?limit=100");
      historyConvs = data.conversations || [];
      const opts = [{ value: "__recent_images__", label: "全部近期图片（识图流）" }];
      for (const c of historyConvs) {
        const tag = c.scene === "group" ? "群" : "私";
        const name = c.title || maskConversation(c.conversation);
        opts.push({ value: c.conversation, label: `[${tag}] ${name}` });
      }
      if (!opts.some((o) => o.value === historySelectedConv)) {
        historySelectedConv = "__recent_images__";
      }
      histConvSelect.setOptions(opts, historySelectedConv);
      syncHistoryToolbar();
    } catch (err) {
      showToast(`读取 QQ 会话失败：${err.message}`, { tone: "danger" });
      return;
    }
  }
  await loadHistoryContent(false);
}

async function loadHistoryContent(append) {
  syncHistoryToolbar();
  if (historySelectedConv === "__recent_images__") {
    try {
      const data = await apiGet("/api/history/images/recent?limit=48");
      recentImages = data.images || [];
      imageGrid.setItems(recentImages);
      patchText(histCountBadge, `${recentImages.length} 张`);
    } catch (err) {
      recentImages = [];
      imageGrid.setItems([]);
      imageGrid.setEmptyText(`加载近期图片失败：${err.message}`);
      patchText(histCountBadge, "0 张");
    }
    return;
  }

  try {
    const qs = new URLSearchParams({
      conversation: historySelectedConv,
      limit: "50",
    });
    if (historyImagesOnly) qs.set("imagesOnly", "1");
    if (append && historyNextCursor) qs.set("cursor", historyNextCursor);
    const data = await apiGet(`/api/history/messages?${qs.toString()}`);
    const pageMsgs = data.messages || [];
    historyNextCursor = data.nextCursor || "";
    histMoreBtn.hidden = !(data.hasMore && historyNextCursor);
    historyMessages = append ? [...pageMsgs, ...historyMessages] : pageMsgs;
    renderHistoryMessages(historyMessages);
  } catch (err) {
    msgListHost.textContent = "";
    msgListHost.hidden = true;
    msgEmptyHost.replaceChildren(createEmptyState({ icon: "inbox", title: "读取消息历史失败", description: err.message }).el);
    patchText(histCountBadge, "0 条");
  }
}

function renderHistoryMessages(msgs) {
  msgListHost.textContent = "";
  msgEmptyHost.textContent = "";
  patchText(histCountBadge, `${msgs ? msgs.length : 0} 条`);
  if (!msgs || msgs.length === 0) {
    msgListHost.hidden = true;
    msgEmptyHost.append(
      createEmptyState({
        icon: "inbox",
        title: historyImagesOnly ? "当前页没有含图消息" : "暂无消息记录",
      }).el
    );
    return;
  }
  msgListHost.hidden = false;

  const ordered = [...msgs].reverse();
  const allImgs = [];
  for (const m of ordered) {
    if (m.images && m.images.length) {
      for (const img of m.images) allImgs.push(img);
    }
  }

  let imgOffset = 0;
  for (const m of ordered) {
    const item = h(
      "article",
      { class: "sk-msg-item" },
      h(
        "div",
        { class: "sk-msg-head" },
        el("span", "sk-msg-who", m.displayName || m.actorId || "未知"),
        el("span", "sk-msg-time", `${fmtTimestamp(m.createdAt)} · #${m.seq}`)
      )
    );
    if (m.text) {
      item.append(el("div", "sk-msg-text hud-selectable", m.text));
    }
    if (m.images && m.images.length > 0) {
      const thumbs = el("div", "sk-msg-thumbs");
      for (const img of m.images) {
        const idx = imgOffset++;
        const thumbEl = h("img", {
          class: "sk-msg-thumb",
          src: img.thumbUrl,
          loading: "lazy",
          alt: img.summary || "图片",
          title: `点击预览原图（${img.width || "?"}×${img.height || "?"}）`,
          onClick: (e) => openImagesInViewer(allImgs, idx, e.currentTarget),
        });
        thumbs.append(thumbEl);
      }
      item.append(thumbs);
    }
    msgListHost.append(item);
  }
}

function renderGates(groups) {
  gateListEl.textContent = "";
  patchText(gatesCountBadge, `${groups ? groups.length : 0} 群`);
  if (!groups || groups.length === 0) {
    gateListEl.append(createEmptyState({ compact: true, icon: "users", title: "当前没有已记录的 QQ 群聊" }).el);
    return;
  }
  for (const g of groups) {
    const modeLabel = g.mode === "speak" ? "开口" : g.mode === "dry" ? "试运行" : "关闭";
    const modeCls = g.mode === "speak" ? "tone-ok" : g.mode === "dry" ? "tone-warn" : "";
    const actions = h(
      "div",
      { class: "sk-row-actions" },
      h("button", {
        type: "button",
        class: "hud-btn xs" + (g.mode === "dry" ? " active" : " ghost"),
        text: "试运行",
        disabled: g.mode === "dry",
        onClick: () => setGate(g.conversation, "dry"),
      }),
      h("button", {
        type: "button",
        class: "hud-btn xs" + (g.mode === "off" ? " active" : " ghost"),
        text: "关闭",
        disabled: g.mode === "off",
        onClick: () => setGate(g.conversation, "off"),
      })
    );
    gateListEl.append(
      h(
        "div",
        { class: "hud-list-row" },
        h(
          "div",
          { class: "sk-row-meta" },
          h(
            "div",
            { class: "sk-row-title" },
            el("span", "hud-truncate", g.name || maskConversation(g.conversation)),
            el("span", `hud-badge ${modeCls}`, modeLabel)
          ),
          el("div", "sk-row-sub", `${maskConversation(g.conversation)}${g.actual && g.actual !== g.mode ? ` · 实际 ${g.actual}` : ""}`)
        ),
        actions
      )
    );
  }
}

// =========================================================================
// Actions & Data Fetching
// =========================================================================
async function runAction(path, body, okMsg) {
  try {
    await apiPost(path, body);
    if (okMsg) showToast(okMsg, { tone: "ok" });
    await refreshStatus();
  } catch (err) {
    showToast(err.message, { tone: "danger", duration: 3500 });
  }
}

async function runOneClick(launchQQ) {
  topOneClickBtn.disabled = true;
  heroOneClickBtn.disabled = true;
  showToast("开始执行一键启动与小号精准注入…", { duration: 2200 });
  try {
    const data = await apiPost("/api/protocol/oneclick", {
      startProtocol: true,
      launchQQ,
      startReceive: true,
    });
    showToast(data.result?.message || "小号已精准注入并连接", { tone: "ok", duration: 3200 });
    await refreshStatus();
  } catch (err) {
    showToast(err.message, { tone: "warn", duration: 4000 });
    await refreshStatus();
  } finally {
    topOneClickBtn.disabled = false;
    heroOneClickBtn.disabled = false;
  }
}

async function toggleReceive() {
  const receiving = lastStatus?.sumika?.phase === "receiving";
  topRecvBtn.disabled = true;
  try {
    if (receiving) {
      await apiPost("/api/receive/stop");
      showToast("已停止 QQ 接收", { tone: "ok" });
    } else {
      await apiPost("/api/receive/start");
      showToast("已开启 QQ 接收", { tone: "ok" });
    }
    await refreshStatus();
  } catch (err) {
    showToast(err.message, { tone: "danger", duration: 3200 });
  } finally {
    topRecvBtn.disabled = false;
  }
}

async function setGate(conversation, mode) {
  try {
    await apiPost("/api/gates/set", { conversation, mode });
    showToast(`群聊档位已调整为 ${mode}`, { tone: "ok" });
    await refreshGates();
  } catch (err) {
    showToast(err.message, { tone: "danger", duration: 3200 });
  }
}

async function saveKWConfig(nextCfg, okMsg) {
  try {
    const data = await apiPost("/api/kwreply", { config: nextCfg });
    kwConfig = data.config;
    renderKWReply();
    if (okMsg) showToast(okMsg, { tone: "ok", duration: 1800 });
    return true;
  } catch (err) {
    showToast(err.message, { tone: "danger", duration: 3500 });
    await refreshKWReply();
    return false;
  }
}

async function runKWTest() {
  const text = kwTestInput.value.trim();
  if (!text) {
    showToast("请输入要测试的消息内容", { tone: "warn" });
    return;
  }
  try {
    const data = await apiPost("/api/kwreply/test", { text });
    const r = data.result || {};
    kwTestOutEl.hidden = false;
    if (r.matched) {
      patchText(
        kwTestOutEl,
        `命中规则「${r.ruleName || r.ruleId}」（${MATCH_TYPE_LABELS[r.matchType] || r.matchType}：${r.keyword}）→ 延迟 ${fmtDelayRange(r.delayMinMs, r.delayMaxMs)} 后回复：「${r.replyText}」`
      );
    } else {
      patchText(kwTestOutEl, "未命中任何已启用的关键词规则。");
    }
  } catch (err) {
    showToast(err.message, { tone: "danger" });
  }
}

async function refreshStatus() {
  try {
    const data = await apiGet("/api/status");
    renderStatus(data);
  } catch (err) {
    wb.setStatusHint(`连接失败：${err.message}`);
  }
}

async function refreshLinks() {
  try {
    const data = await apiGet("/api/links");
    lastLinks = data.links;
    lastPlatforms = data.platforms || [];
    lastMediaCache = data.mediaCache || null;
    renderLinks(lastLinks, lastPlatforms, lastMediaCache);
  } catch (err) {
    patchText(linkStatusSub, `读取链接设置失败：${err.message}`);
  }
}

async function refreshKWReply() {
  try {
    const data = await apiGet("/api/kwreply");
    kwConfig = data.config;
    kwKnownConvs = data.knownConversations || [];
    renderKWReply();
  } catch (err) {
    kwRuleListEl.textContent = "";
    kwRuleListEl.append(createEmptyState({ compact: true, icon: "inbox", title: "读取关键词配置失败", description: err.message }).el);
  }
}

async function refreshGates() {
  try {
    const data = await apiGet("/api/gates");
    lastGates = data.groups || [];
    renderGates(lastGates);
  } catch (err) {
    gateListEl.textContent = "";
    gateListEl.append(createEmptyState({ compact: true, icon: "inbox", title: "读取群聊档位失败", description: err.message }).el);
  }
}

async function loadInitialLogs() {
  try {
    const data = await apiGet("/api/logs?limit=150");
    logConsole.clear();
    for (const e of data.entries || []) {
      logConsole.log({
        time: e.time || "",
        level: (e.level || "info").toLowerCase(),
        source: e.module || "sumika",
        message: e.message || "",
      });
    }
  } catch {
    // Non-fatal in archive/demo modes without log file.
  }
}

function connectSSE() {
  if (eventSource) {
    eventSource.close();
  }
  eventSource = new EventSource("/api/events");
  eventSource.addEventListener("ready", () => {
    patchText(sseBadge, "实时流已连");
    sseBadge.className = "hud-badge xs tone-ok";
  });
  eventSource.addEventListener("status", (ev) => {
    try {
      renderStatus(JSON.parse(ev.data));
    } catch {}
  });
  eventSource.addEventListener("log", (ev) => {
    try {
      const e = JSON.parse(ev.data);
      logConsole.log({
        time: e.time || "",
        level: (e.level || "info").toLowerCase(),
        source: e.module || "sumika",
        message: e.message || "",
      });
    } catch {}
  });
  eventSource.onerror = () => {
    patchText(sseBadge, "重连中");
    sseBadge.className = "hud-badge xs tone-warn";
  };
}

async function refreshAll(notify = false) {
  const jobs = [refreshStatus()];
  if (activeView === "history") jobs.push(refreshHistory(true));
  if (activeView === "links") jobs.push(refreshLinks());
  if (activeView === "kwreply") jobs.push(refreshKWReply());
  if (activeView === "gates") jobs.push(refreshGates());
  await Promise.all(jobs);
  if (notify) showToast("已刷新", { duration: 1200 });
}

// ---------------- Boot ----------------
switchView(activeView);
await Promise.all([refreshStatus(), loadInitialLogs()]);
connectSSE();
