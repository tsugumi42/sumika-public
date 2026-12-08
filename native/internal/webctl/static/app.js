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

let deferredInstallPrompt = null;
let currentTheme = localStorage.getItem(PREF_THEME) || "cyan";
let currentDensity = localStorage.getItem(PREF_DENSITY) || "default";
let activeView = localStorage.getItem(PREF_VIEW) || "overview";
if (!["overview", "history", "links", "gates"].includes(activeView)) {
  activeView = "overview";
}

let lastStatus = null;
let lastLinks = null;
let lastPlatforms = [];
let lastGates = [];
let historyConvs = [];
let historySelectedConv = "__recent_images__";
let historyImagesOnly = false;
let historyNextCursor = "";
let historyMessages = [];
let recentImages = [];
let authCollapsedSynced = false;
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
    { id: "links", label: "链接解析", icon: "link", title: "热生效调整链接展开、站点开关与会话名单" },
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
const viewGates = el("section", "sk-view");

stageEl.append(viewOverview, viewHistory, viewLinks, viewGates);
wb.main.append(stageEl);

function switchView(id) {
  activeView = id;
  localStorage.setItem(PREF_VIEW, id);
  viewOverview.hidden = id !== "overview";
  viewHistory.hidden = id !== "history";
  viewLinks.hidden = id !== "links";
  viewGates.hidden = id !== "gates";
  if (id === "history") refreshHistory(true);
  if (id === "links") refreshLinks();
  if (id === "gates") refreshGates();
}

// =========================================================================
// View 1: Overview & Protocol Control Center (Centered .hud-page-wrap)
// =========================================================================
const overviewScroll = el("div", "sk-view-scroll hud-scroll");
const overviewPage = el("div", "hud-page-wrap sk-page-wide");

// 1.1 Hero Bar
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

// 1.2 Active Alerts (hidden when empty)
const alertsWrap = el("div", "sk-alerts-stack");
alertsWrap.hidden = true;

// 1.3 4-Step Pipeline
const pipelineEl = el("div", "sk-pipeline");

// 1.4 Two-Column Bento: Left = QQ Processes & Auth, Right = Runtime Toggles & Summary
const procListEl = el("div", "sk-flat-list");
const pwdBadge = el("span", "hud-badge sm", "未保存");

const authSec = createDrawerSection({ title: "协议端 WebUI 鉴权密码", collapsed: false });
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
// View 2: QQ History & Image Recognition Feed (Full-Width Explorer)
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
// View 3: LinkReader Settings (Balanced 2-Column Page)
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

const linkInspector = createInspector({
  searchable: true,
  filterModified: false,
  placeholder: "筛选解析开关…",
});
linkInspector.el.classList.add("sk-links-inspector");
const linkCoreSec = linkInspector.addSection({ title: "总开关与触发", collapsible: false });
const linkMediaSec = linkInspector.addSection({ title: "图片、视频与翻译", collapsible: false });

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
    renderLinks(lastLinks, lastPlatforms);
    showToast("链接设置已热生效", { tone: "ok", duration: 1500 });
  } catch (err) {
    showToast(err.message, { tone: "danger" });
    if (err.data?.links) {
      lastLinks = err.data.links;
      if (Array.isArray(err.data.platforms)) lastPlatforms = err.data.platforms;
      renderLinks(lastLinks, lastPlatforms);
    } else {
      refreshLinks();
    }
  }
}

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
linkControls.maxLinks = linkCoreSec.addSlider({
  label: "单条上限",
  min: 1,
  max: 10,
  step: 1,
  value: 3,
  format: (v) => `${Math.round(v)} 条`,
  onInput: (v) => scheduleLinkSetting("maxLinks", { int: Math.round(v) }),
});

linkControls.videoEnabled = linkMediaSec.addSwitch({
  label: "发送解析视频",
  title: "展开支持视频的站点时自动下载并发送视频",
  onChange: (v) => updateLinkSetting("videoEnabled", { bool: v }),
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
linkControls.translateEnabled = linkMediaSec.addSwitch({
  label: "外文自动翻译",
  title: "对 X 等外文帖文附带中文译文",
  onChange: (v) => updateLinkSetting("translateEnabled", { bool: v }),
});
linkControls.stripHashtags = linkMediaSec.addSwitch({
  label: "去结尾标签",
  title: "去掉帖子结尾堆砌的 #标签",
  onChange: (v) => updateLinkSetting("stripTrailingHashtags", { bool: v }),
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

const linkLeftCard = h("div", { class: "sk-card" }, linkInspector.el);

// Right column: Site switches + Proxy & Conversation List
const siteCountBadge = el("span", "hud-badge sm", "0 / 0");
const linkPlatformsGridEl = el("div", "sk-matrix-grid");
const linkSitesCard = h(
  "div",
  { class: "sk-card" },
  h(
    "div",
    { class: "sk-card-head" },
    h("div", { class: "sk-card-head-text" }, el("div", "sk-card-title", "各站点独立开关")),
    siteCountBadge
  ),
  linkPlatformsGridEl
);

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
    h("div", { class: "hud-pane-section-head" }, el("span", "hud-pane-section-title", "解析代理地址")),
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

const linksGrid = h(
  "div",
  { class: "sk-links-grid" },
  linkLeftCard,
  h("div", { class: "sk-col-stack" }, linkSitesCard, linkNetCard)
);

linksPage.append(linksHead, linksGrid);
linksScroll.append(linksPage);
viewLinks.append(linksScroll);

// =========================================================================
// View 4: Group Gates (Clean Narrow Reading Measure)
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

  // Hero summary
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

  // Password status & smart one-time auto-collapse when already saved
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

  // Alerts (only rendered when non-empty)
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

  // Runtime switches
  toggleSyncing = true;
  swAutoRecvInp.checked = Boolean(s.autoReceive);
  if (typeof s.autostart === "boolean") {
    swAutostartInp.checked = s.autostart;
  }
  toggleSyncing = false;

  // Key-value summary using native .hud-kv-row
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

function renderLinks(view, platforms = lastPlatforms) {
  if (!view) return;
  const cfg = view.Configured || {};
  const exp = cfg.Expand || {};
  patchText(linkStatusSub, view.RunningReason || "所有开关修改后立即热生效，并自动备份配置。");
  patchText(linkStatusBadge, exp.Enabled ? "已开启展开" : "展开已关");
  linkStatusBadge.className = "hud-badge sm " + (exp.Enabled ? "tone-ok" : "tone-warn");

  linkSyncing = true;
  linkControls.enabled.setValue(Boolean(exp.Enabled), false);
  linkControls.contextEnabled.setValue(Boolean(cfg.ContextEnabled), false);
  linkControls.bareBiliID.setValue(Boolean(exp.BareBiliID), false);
  linkControls.sendersMode.setValue(exp.Senders?.Mode || "all", false);
  linkControls.maxLinks.setValue(Number(exp.MaxLinks) || 3, false);
  linkControls.videoEnabled.setValue(Boolean(exp.Video?.Enabled), false);
  linkControls.rotateOnReject.setValue(Boolean(exp.RotateOnReject), false);
  linkControls.panoramaOriginals.setValue(Boolean(exp.PanoramaOriginals), false);
  linkControls.translateEnabled.setValue(Boolean(exp.Translate?.Enabled), false);
  linkControls.stripHashtags.setValue(Boolean(exp.StripTrailingHashtags), false);
  linkControls.imageMaxMB.setValue(Number(exp.ImageMaxMB) || 20, false);

  proxyInput.value = cfg.Proxy || "";
  linkListMode = exp.Mode || "whitelist";
  linkListModeSel.value = linkListMode;
  linkSelectedConvs = new Set(exp.Conversations || []);
  linkSyncing = false;

  patchText(linkConvCountBadge, `已选 ${linkSelectedConvs.size}`);

  // Known conversations checklist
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

  // Per-platform switches
  const siteList = platforms || [];
  const enabledCount = siteList.filter((p) => p.enabled).length;
  patchText(siteCountBadge, `${enabledCount} / ${siteList.length} 已启`);
  linkPlatformsGridEl.textContent = "";
  for (const p of siteList) {
    const sw = h("input", {
      type: "checkbox",
      class: "hud-switch-input",
      checked: Boolean(p.enabled),
      onChange: () => updateLinkSetting("platformEnabled", { site: p.id, bool: sw.checked }),
    });
    linkPlatformsGridEl.append(
      h("label", { class: "hud-switch-row", title: `站点标识：${p.id}` }, el("span", "hud-truncate", p.label || p.id), sw)
    );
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
    renderLinks(lastLinks, lastPlatforms);
  } catch (err) {
    patchText(linkStatusSub, `读取链接设置失败：${err.message}`);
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
  if (activeView === "gates") jobs.push(refreshGates());
  await Promise.all(jobs);
  if (notify) showToast("已刷新", { duration: 1200 });
}

// ---------------- Boot ----------------
switchView(activeView);
await Promise.all([refreshStatus(), loadInitialLogs()]);
connectSSE();
