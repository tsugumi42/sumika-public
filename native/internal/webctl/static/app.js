import {
  createWorkbenchShell,
  createDrawerSection,
  createInspector,
  createTabs,
  createSelect,
  createIcon,
  showToast,
  applyTheme,
  applyDensity,
} from "./hud-kit/hud-kit.js";
import { h, el, patchText } from "./hud-kit/hud-core.js";
import { createConsolePanel } from "./hud-kit/hud-data.js";

const PREF_THEME = "sumika.pwa.theme";
const PREF_DENSITY = "sumika.pwa.density";

let deferredInstallPrompt = null;
let lastStatus = null;
let lastLinks = null;
let lastPlatforms = [];
let lastGates = [];
let historyConvs = [];
let historySelectedConv = "__recent_images__";
let historyImagesOnly = false;
let historyNextCursor = "";
let historyMessages = [];
let eventSource = null;

// ---------------- Service Worker & PWA Install ----------------
if ("serviceWorker" in navigator) {
  navigator.serviceWorker.register("/sw.js").catch(() => {});
}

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

// ---------------- Mount Workbench Shell ----------------
const savedTheme = localStorage.getItem(PREF_THEME) || "cyan";
const savedDensity = localStorage.getItem(PREF_DENSITY) || "default";
applyTheme(savedTheme);
applyDensity(savedDensity);

const wb = createWorkbenchShell({
  parent: document.getElementById("app"),
  theme: savedTheme,
  leftTitle: "协议与进程",
  rightTitle: "运行与开关",
  bottomTitle: "合并实时日志",
  leftWidth: 312,
  rightWidth: 296,
  bottomHeight: 248,
});

// ---------------- Top Bar ----------------
const brandEl = h(
  "div",
  { class: "sk-brand" },
  h("img", { src: "/icons/icon-256.png", alt: "Sumika", class: "sk-brand-icon" }),
  el("span", "sk-brand-name", "Sumika")
);
const phaseBadge = el("span", "hud-badge sm", "连接中");
wb.topLeft.append(brandEl, phaseBadge);

const oneClickBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm accent",
    title: "顺序拉起协议端、识别并仅注入配置的机器人小号（跳过大号），随后开启 Sumika 接收",
    onClick: () => runOneClick(false),
  },
  createIcon("rocket", 14),
  el("span", "", "一键注入并连接")
);

const recvBtn = h(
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
    class: "hud-btn sm icon-only",
    title: "立即刷新状态与进程列表",
    onClick: () => refreshAll(true),
  },
  createIcon("retry", 14)
);

wb.topCenter.append(oneClickBtn, recvBtn, refreshBtn);

const installBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm",
    style: { display: "none" },
    title: "将 Sumika 控制台安装为独立桌面窗口（PWA）",
    onClick: async () => {
      if (!deferredInstallPrompt) return;
      deferredInstallPrompt.prompt();
      await deferredInstallPrompt.userChoice.catch(() => {});
      deferredInstallPrompt = null;
      installBtn.style.display = "none";
    },
  },
  createIcon("download", 14),
  el("span", "", "安装应用")
);

window.addEventListener("beforeinstallprompt", (e) => {
  e.preventDefault();
  deferredInstallPrompt = e;
  installBtn.style.display = "";
});

const themeSelect = createSelect({
  title: "切换主题配色",
  size: "sm",
  options: [
    { value: "cyan", label: "深空青", selected: savedTheme === "cyan" },
    { value: "slate", label: "冷石板", selected: savedTheme === "slate" },
    { value: "gold", label: "琥珀金", selected: savedTheme === "gold" },
    { value: "emerald", label: "翠绿", selected: savedTheme === "emerald" },
    { value: "sakura", label: "樱粉", selected: savedTheme === "sakura" },
    { value: "light", label: "浅色", selected: savedTheme === "light" },
  ],
  onChange: (val) => {
    applyTheme(val);
    localStorage.setItem(PREF_THEME, val);
  },
});
themeSelect.value = savedTheme;

const densitySelect = createSelect({
  title: "切换界面密度",
  size: "sm",
  options: [
    { value: "compact", label: "紧凑", selected: savedDensity === "compact" },
    { value: "default", label: "标准", selected: savedDensity === "default" },
    { value: "comfortable", label: "舒展", selected: savedDensity === "comfortable" },
  ],
  onChange: (val) => {
    applyDensity(val);
    localStorage.setItem(PREF_DENSITY, val);
  },
});
densitySelect.value = savedDensity;

const showDesktopBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm ghost icon-only",
    title: "唤起本地原生窗口（兼容旧界面）",
    onClick: async () => {
      try {
        await apiPost("/api/desktop/show");
      } catch (err) {
        showToast(err.message, { tone: "err" });
      }
    },
  },
  createIcon("monitor", 14)
);

wb.topRight.prepend(installBtn, themeSelect, densitySelect, showDesktopBtn);

// ---------------- Left Pane: Protocol & QQ Process Supervisor ----------------
const protoSec = createDrawerSection({ title: "协议端控制", collapsible: false });
const protoStats = protoSec.addStatGrid([
  { id: "protoState", label: "协议端", value: "检测中", sub: "--" },
  { id: "botOnline", label: "在线小号", value: "0", sub: "OneBot" },
]);
protoSec.addButtonRow([
  {
    label: "启动协议端",
    title: "按配置的 qq.protocolDir 在后台拉起协议端",
    onClick: () => runAction("/api/protocol/start", {}, "已启动本地协议端"),
  },
  {
    label: "拉起 QQ",
    title: "按配置的 qq.qqDir 启动 QQ 客户端（需手动登录小号）",
    onClick: () => runAction("/api/protocol/launch-qq", {}, "已拉起 QQ 客户端"),
  },
]);
protoSec.addButtonRow([
  {
    label: "停止托管",
    title: "仅停止由 Sumika 拉起的协议端进程，不碰外部进程与 QQ",
    onClick: () => runAction("/api/protocol/stop", {}, "已停止托管的协议端"),
  },
  {
    label: "含拉起一键",
    title: "若尚未登录小号则自动拉起 QQ，否则直接启动协议端并注入小号",
    onClick: () => runOneClick(true),
  },
]);
wb.left.append(protoSec.el);

const authSec = createDrawerSection({ title: "协议端鉴权", collapsed: false });
const pwdStatusHint = authSec.addHint("加密存于 Sumika 本地密钥库，绝不写进配置文件或日志。");
const pwdInput = h("input", {
  type: "password",
  class: "sm",
  placeholder: "输入协议端 WebUI 密码",
  autocomplete: "off",
});
const pwdSaveBtn = h(
  "button",
  {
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
        showToast("协议端密码已加密存入密钥库", { tone: "ok" });
        await refreshStatus();
      } catch (err) {
        showToast(err.message, { tone: "err" });
      }
    },
  }
);
const pwdClearBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm ghost icon-only",
    title: "清除已保存的协议端密码",
    onClick: async () => {
      try {
        await apiPost("/api/protocol/password", { clear: true });
        showToast("已清除协议端密码", { tone: "ok" });
        await refreshStatus();
      } catch (err) {
        showToast(err.message, { tone: "err" });
      }
    },
  },
  createIcon("trash", 13)
);
const pwdWrap = authSec.addContainer("", "sk-pwd-form");
pwdWrap.append(pwdInput, pwdSaveBtn, pwdClearBtn);
wb.left.append(authSec.el);

const procSec = createDrawerSection({ title: "QQ 进程与精准注入", collapsible: false });
procSec.addHint("大号已硬锁定保护，下班/周末同时挂号绝不会误注。");
const procListEl = procSec.addContainer("", "sk-proc-list");
wb.left.append(procSec.el);

// ---------------- Main Stage: Tabs (Overview / LinkReader / Gates) ----------------
const mainWrap = el("div", "sk-main-wrap");
const mainHead = el("div", "sk-main-head");
const sseBadge = el("span", "hud-badge sm", "实时流未连");

const panelOverview = el("div", "sk-tab-panel");
const panelHistory = el("div", "sk-tab-panel");
const panelLinks = el("div", "sk-tab-panel");
const panelGates = el("div", "sk-tab-panel");
panelHistory.hidden = true;
panelLinks.hidden = true;
panelGates.hidden = true;

const tabs = createTabs({
  items: [
    { id: "overview", label: "启动总览", title: "四步连接流水线与运行摘要" },
    { id: "history", label: "历史与识图", title: "查看 QQ 历史记录、近期图片流与外部识图 API" },
    { id: "links", label: "链接解析", title: "热生效调整链接展开、站点开关与会话名单" },
    { id: "gates", label: "群聊闸门", title: "查看各群档位，支持紧急调低为关闭或试运行" },
  ],
  activeId: "overview",
  onChange: (id) => {
    panelOverview.hidden = id !== "overview";
    panelHistory.hidden = id !== "history";
    panelLinks.hidden = id !== "links";
    panelGates.hidden = id !== "gates";
    if (id === "history") refreshHistory(true);
    if (id === "links") refreshLinks();
    if (id === "gates") refreshGates();
  },
});

mainHead.append(tabs.el, sseBadge);
const tabBody = el("div", "sk-tab-body hud-scroll");
tabBody.append(panelOverview, panelHistory, panelLinks, panelGates);
mainWrap.append(mainHead, tabBody);
wb.main.append(mainWrap);

// -- Tab 1: Overview Pipeline --
const pipelineEl = el("div", "sk-pipeline");
const overviewKVSec = createDrawerSection({ title: "运行摘要", collapsible: false });
const kvListEl = overviewKVSec.addContainer("", "sk-kv-list");
const alertsSec = createDrawerSection({ title: "运行提醒", collapsible: false });
const alertsListEl = alertsSec.addContainer("", "sk-alert-list");
panelOverview.append(pipelineEl, overviewKVSec.el, alertsSec.el);

// -- Tab 2: QQ History & Image Recognition Feed --
const histBar = el("div", "sk-hist-bar");
const histConvSelect = createSelect({
  title: "选择要查看的 QQ 群聊、私聊或全局近期图片流",
  size: "sm",
  options: [{ value: "__recent_images__", label: "全部近期图片（识图流）", selected: true }],
  onChange: (val) => {
    historySelectedConv = val;
    historyNextCursor = "";
    historyMessages = [];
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
const histOnlyImgLabel = h("label", { class: "hud-switch-row", title: "在会话历史中仅保留包含图片的消息" }, el("span", "", "仅看含图"), histOnlyImgInp);

const histRefreshBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm",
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
    title: "复制可供外部自动识图工具直接拉取的本机 HTTP JSON 接口地址",
    onClick: () => {
      const origin = location.origin;
      const apiUrl = historySelectedConv === "__recent_images__"
        ? `${origin}/api/history/images/recent?limit=30&sinceSeq=0`
        : `${origin}/api/history/images/recent?conversation=${encodeURIComponent(historySelectedConv)}&limit=30&sinceSeq=0`;
      navigator.clipboard?.writeText(apiUrl).then(
        () => showToast("已复制识图接口地址", { tone: "ok" }),
        () => showToast(apiUrl, { duration: 4000 })
      );
    },
  },
  createIcon("copy", 13),
  el("span", "", "复制识图 API")
);

histBar.append(histConvSelect, histOnlyImgLabel, histRefreshBtn, histCopyApiBtn);
const histInfoHint = el("div", "hud-hint hud-selectable", "外部识图工具可直接 GET /api/history/images/recent?sinceSeq=0 获取最新图片元信息与原图地址（无需登录，仅本机回环可访问）。");
const histContentEl = el("div", "sk-msg-list");
const histMoreBtn = h("button", {
  type: "button",
  class: "hud-btn sm",
  text: "加载更早消息",
  style: { display: "none", alignSelf: "center" },
  onClick: () => loadHistoryContent(true),
});
panelHistory.append(histBar, histInfoHint, histContentEl, histMoreBtn);

// Lightbox for full-res image inspection
const lightboxImg = h("img", { class: "sk-lightbox-img", alt: "原图预览" });
const lightboxInfo = el("span", "hud-badge sm", "");
const lightboxCopyBtn = h("button", { type: "button", class: "hud-btn sm accent", text: "复制原图地址" });
const lightboxOpenBtn = h("button", { type: "button", class: "hud-btn sm", text: "新标签打开" });
const lightboxCloseBtn = h("button", { type: "button", class: "hud-btn sm ghost icon-only", title: "关闭" }, createIcon("close", 14));
const lightboxEl = h(
  "div",
  { class: "sk-lightbox", hidden: true },
  lightboxImg,
  h("div", { class: "sk-lightbox-bar" }, lightboxInfo, lightboxCopyBtn, lightboxOpenBtn, lightboxCloseBtn)
);
let currentLightboxURL = "";
function openLightbox(img) {
  currentLightboxURL = `${location.origin}${img.url}`;
  lightboxImg.src = img.url;
  const dim = img.width && img.height ? `${img.width}×${img.height}` : "原图";
  patchText(lightboxInfo, `${dim} · ${String(img.hash || "").slice(0, 12)}`);
  lightboxEl.hidden = false;
}
function closeLightbox() {
  lightboxEl.hidden = true;
  lightboxImg.src = "";
}
lightboxCloseBtn.addEventListener("click", closeLightbox);
lightboxEl.addEventListener("click", (e) => { if (e.target === lightboxEl) closeLightbox(); });
window.addEventListener("keydown", (e) => { if (e.key === "Escape" && !lightboxEl.hidden) closeLightbox(); });
lightboxCopyBtn.addEventListener("click", () => {
  if (!currentLightboxURL) return;
  navigator.clipboard?.writeText(currentLightboxURL).then(() => showToast("已复制原图 URL", { tone: "ok" }));
});
lightboxOpenBtn.addEventListener("click", () => {
  if (currentLightboxURL) window.open(currentLightboxURL, "_blank", "noopener");
});
document.body.append(lightboxEl);

// -- Tab 3: LinkReader Inspector --
const linkStatusHint = el("div", "hud-hint", "加载链接解析设置中…");
const linkInspector = createInspector({
  searchable: true,
  filterModified: false,
  placeholder: "筛选链接解析开关…",
});
const linkCoreSec = linkInspector.addSection({ title: "总开关与触发", collapsible: false });
const linkMediaSec = linkInspector.addSection({ title: "图片、视频与翻译", collapsible: false });

const linkControls = {};
let linkSyncing = false;
const linkDebounceTimers = new Map();
function scheduleLinkSetting(key, payload) {
  if (linkSyncing) return;
  const prev = linkDebounceTimers.get(key);
  if (prev) clearTimeout(prev);
  linkDebounceTimers.set(key, setTimeout(() => {
    linkDebounceTimers.delete(key);
    updateLinkSetting(key, payload);
  }, 280));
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
    showToast(err.message, { tone: "err" });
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

// Proxy, Conversation Allow/Block List, and Per-Platform Switches
const linkNetSec = createDrawerSection({ title: "代理与会话展开名单", collapsed: false });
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
const proxyWrap = linkNetSec.addContainer("", "sk-pwd-form");
proxyWrap.append(proxyInput, proxySaveBtn);

let linkListMode = "whitelist";
let linkSelectedConvs = new Set();
const linkListModeSel = linkNetSec.addSelect({
  label: "名单模式",
  title: "决定下方勾选的会话是允许展开的白名单还是排除的黑名单",
  options: [
    { value: "whitelist", label: "仅展开已勾选会话（白名单）" },
    { value: "blacklist", label: "排除已勾选会话（黑名单）" },
  ],
  onChange: (val) => {
    linkListMode = val;
    if (!linkSyncing) {
      updateLinkSetting("list", { mode: linkListMode, conversations: [...linkSelectedConvs] });
    }
  },
});
const linkConvGridEl = linkNetSec.addContainer("", "sk-platform-grid");

const linkSitesSec = createDrawerSection({ title: "各站点独立开关", collapsed: false });
const linkPlatformsGridEl = linkSitesSec.addContainer("", "sk-platform-grid");

panelLinks.append(linkStatusHint, linkInspector.el, linkNetSec.el, linkSitesSec.el);

// -- Tab 3: Group Gates --
const gateHint = el("div", "hud-hint", "控制面支持查看全部群聊档位，并可紧急调低为「关闭」或「试运行」；正式开口保持由主配置确认。");
const gateListEl = el("div", "sk-gate-list");
panelGates.append(gateHint, gateListEl);

// ---------------- Right Pane: Desktop Toggles & Diagnostics ----------------
const toggleSec = createDrawerSection({ title: "桌面运行开关", collapsible: false });
let toggleSyncing = false;
const swAutoRecv = toggleSec.addSwitch({
  label: "启动自动接收",
  title: "启动 Sumika 后自动连接 QQ 接收消息",
  onChange: async (on) => {
    if (toggleSyncing) return;
    await runAction("/api/desktop/toggles", { autoReceive: on }, on ? "已开启启动自动接收" : "已关闭启动自动接收");
  },
});
const swAutostart = toggleSec.addSwitch({
  label: "开机自动启动",
  title: "登录 Windows 时自动在后台启动 Sumika",
  onChange: async (on) => {
    if (toggleSyncing) return;
    await runAction("/api/desktop/toggles", { autostart: on }, on ? "已开启开机自启" : "已关闭开机自启");
  },
});
wb.right.append(toggleSec.el);

const diagSec = createDrawerSection({ title: "连接与自检", collapsible: false });
const diagStats = diagSec.addStatGrid([
  { id: "conn", label: "OneBot", value: "--", sub: "连接态" },
  { id: "turns", label: "进行中回合", value: "0", sub: "活跃" },
]);
const diagTextEl = diagSec.addContainer("", "sk-kv-list hud-selectable");
wb.right.append(diagSec.el);

// ---------------- Bottom Pane: Merged Live Console ----------------
const consoleHost = el("div", "sk-console-host");
const logConsole = createConsolePanel({ maxEntries: 600, height: 180 });
consoleHost.append(logConsole.el);
wb.bottom.append(consoleHost);

const statusRightBadge = el("span", "hud-truncate hud-num", "localhost:7720");
wb.statusRight.append(statusRightBadge);

// ---------------- Renderers ----------------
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
        name: "1. 协议端服务",
        state: proto.reachable ? "ok" : "warn",
        detail: proto.reachable
          ? `在线 (${proto.endpoint})${proto.managedRunning ? ` · 托管 PID ${proto.managedPid}` : ""}`
          : `未运行 (${proto.endpoint || "127.0.0.1:5099"})`,
      },
      {
        name: "2. 机器人小号",
        state: bots.length > 0 ? "ok" : "warn",
        detail: bots.length > 0
          ? `发现 ${bots.length} 个小号进程${owners.length ? `（已跳过 ${owners.length} 个大号）` : ""}`
          : proto.authError || (owners.length ? `仅见 ${owners.length} 个大号（已保护）` : "尚未检测到小号 QQ"),
      },
      {
        name: "3. 精准注入",
        state: injectedBot ? "ok" : (bots.length > 0 ? "pending" : "warn"),
        detail: injectedBot
          ? `小号 ${injectedBot.uinMasked}（PID ${injectedBot.pid}）已注入连接`
          : bots.length > 0 ? "小号就绪，可点一键注入" : "等待小号进程",
      },
      {
        name: "4. Sumika 接收",
        state: sumika.phase === "receiving" ? "ok" : (sumika.phase === "blocked" ? "error" : "pending"),
        detail: sumika.connection || phaseLabel(sumika.phase),
      },
    ];
  }

  for (const s of steps) {
    const stateText = s.state === "ok" ? "正常" : s.state === "error" ? "失败" : s.state === "warn" ? "待处理" : s.state === "running" ? "执行中" : "等待";
    const tone = s.state === "ok" ? "tone-ok" : s.state === "error" ? "tone-danger" : s.state === "warn" ? "tone-warn" : s.state === "running" ? "tone-accent" : "";
    const card = h(
      "div",
      { class: "sk-step" },
      h(
        "div",
        { class: "sk-step-top" },
        el("span", "sk-step-name", s.name),
        el("span", `hud-badge ${tone}`, stateText)
      ),
      el("div", "sk-step-detail", s.detail || "--")
    );
    pipelineEl.append(card);
  }
}

function renderProcesses(proto) {
  procListEl.textContent = "";
  if (!proto) {
    procListEl.append(el("div", "sk-empty", "协议端托管未启用"));
    return;
  }
  if (!proto.reachable) {
    procListEl.append(el("div", "sk-empty", "协议端未运行，点上方「启动协议端」或「一键注入并连接」"));
    return;
  }
  if (proto.authError) {
    procListEl.append(el("div", "sk-empty", proto.authError));
    return;
  }
  const list = proto.processes || [];
  if (list.length === 0) {
    procListEl.append(el("div", "sk-empty", "未检测到运行中的 QQ 进程"));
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
          ? el("span", "hud-badge", "未配置号")
          : el("span", "hud-badge", "未登录");

    const titleText = p.nickname
      ? `${p.nickname} (${p.uinMasked || "--"})`
      : p.uinMasked || `PID ${p.pid}`;
    const stateDesc = p.injected
      ? (p.connected ? "已注入 · 已连接" : `已注入 · ${p.status || "连接中"}`)
      : (p.injectBlockReason || `PID ${p.pid} · 未注入`);

    const actions = el("div", "sk-proc-actions");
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
        h("span", { class: "hud-btn xs ghost icon-only", title: p.injectBlockReason, style: { opacity: "0.65", pointerEvents: "none" } }, createIcon("lock", 12))
      );
    }

    const row = h(
      "div",
      { class: "sk-proc-row" },
      h(
        "div",
        { class: "sk-proc-meta" },
        h("div", { class: "sk-proc-title" }, el("span", "hud-truncate", titleText), roleTag),
        el("div", "sk-proc-sub", stateDesc)
      ),
      actions
    );
    procListEl.append(row);
  }
}

function renderStatus(data) {
  lastStatus = data;
  const s = data.sumika || {};
  const p = data.protocol || {};

  patchText(phaseBadge, phaseLabel(s.phase));
  phaseBadge.className = "hud-badge sm " + (s.phase === "receiving" ? "tone-ok" : s.phase === "blocked" ? "tone-danger" : "");
  patchText(statusRightBadge, `${data.url || "http://localhost:7720"} · PID ${s.pid || "--"}`);
  wb.setStatusHint(s.reason || s.selfcheck || s.env || "运行正常");

  const receiving = s.phase === "receiving";
  recvBtn.textContent = "";
  recvBtn.append(createIcon(receiving ? "pause" : "play", 14), el("span", "", receiving ? "停止接收" : "开始接收"));
  recvBtn.classList.toggle("active", receiving);

  oneClickBtn.disabled = Boolean(p.oneClickRunning);

  protoStats.map.protoState.set(
    p.reachable ? "在线" : "未运行",
    p.protocolKind || (p.protocolDirConfigured ? "已配目录" : "未配目录")
  );
  protoStats.map.botOnline.set(
    String((p.onlineAccounts || []).length),
    p.hasPassword ? "已存密码" : "待填密码"
  );
  patchText(
    pwdStatusHint,
    p.hasPassword
      ? "协议端 WebUI 密码已加密保存在 Sumika 密钥库中（可重新输入覆盖或右侧清空）。"
      : "尚未保存协议端 WebUI 密码；填一次后即可免开浏览器精准注入小号。"
  );

  renderProcesses(p);
  renderPipeline(data);

  // Overview KV summary
  kvListEl.textContent = "";
  const kvRows = [
    ["当前阶段", phaseLabel(s.phase)],
    ["绑定小号", s.account || "未指定"],
    ["数据目录", s.dataDir || "--"],
    ["协议端地址", p.endpoint || "--"],
    ["构建版本", s.version || "--"],
    ["运行自检", s.selfcheck || "正常"],
  ];
  for (const [k, v] of kvRows) {
    kvListEl.append(
      h("div", { class: "sk-kv-row" }, el("span", "sk-kv-k", k), h("span", { class: "sk-kv-v hud-selectable", title: v, text: v }))
    );
  }

  // Alerts
  alertsListEl.textContent = "";
  const alerts = s.alerts || [];
  if (alerts.length === 0) {
    alertsListEl.append(el("div", "sk-empty", "当前没有未恢复的运行提醒"));
  } else {
    for (const al of alerts) {
      alertsListEl.append(
        h("div", { class: "sk-alert-row hud-selectable" }, el("div", "sk-alert-title", al.title || "提醒"), el("div", "sk-alert-body", al.body || ""))
      );
    }
  }

  // Right pane toggles & diagnostics
  toggleSyncing = true;
  swAutoRecv.setValue(Boolean(s.autoReceive), false);
  if (typeof s.autostart === "boolean") {
    swAutostart.setValue(s.autostart, false);
  }
  toggleSyncing = false;

  diagStats.map.conn.set(s.connection ? "已连" : (receiving ? "连接中" : "未连"), s.connection || phaseLabel(s.phase));
  diagStats.map.turns.set(String(s.runningTurns || 0), "并发对话");

  diagTextEl.textContent = "";
  const diagRows = [
    ["环境检查", s.env || "正常"],
    ["看门狗", s.watchdog || "独立运行"],
    ["托管协议端", p.managedRunning ? `PID ${p.managedPid}` : "外部/未托管"],
  ];
  for (const [k, v] of diagRows) {
    diagTextEl.append(
      h("div", { class: "sk-kv-row" }, el("span", "sk-kv-k", k), h("span", { class: "sk-kv-v", title: v, text: v }))
    );
  }
}

function renderLinks(view, platforms = lastPlatforms) {
  if (!view) return;
  const cfg = view.Configured || {};
  const exp = cfg.Expand || {};
  patchText(linkStatusHint, view.RunningReason || "修改后立即热生效，自动备份配置文件。");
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
  linkListModeSel.setValue(linkListMode, false);
  linkSelectedConvs = new Set(exp.Conversations || []);
  linkSyncing = false;

  // Render known QQ conversations checklist
  linkConvGridEl.textContent = "";
  const known = view.KnownConversations || [];
  if (known.length === 0) {
    linkConvGridEl.append(el("div", "sk-empty", "当前暂无已知 QQ 会话记录"));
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

  // Render per-platform switches
  linkPlatformsGridEl.textContent = "";
  for (const p of platforms || []) {
    const sw = h("input", {
      type: "checkbox",
      class: "hud-switch-input",
      checked: Boolean(p.enabled),
      onChange: () => updateLinkSetting("platformEnabled", { site: p.id, bool: sw.checked }),
    });
    linkPlatformsGridEl.append(
      h("label", { class: "hud-switch-row", title: `平台键：${p.id}` }, el("span", "hud-truncate", p.label || p.id), sw)
    );
  }
}

function fmtTimestamp(ms) {
  if (!ms) return "--";
  const d = new Date(ms);
  const p = (n) => String(n).padStart(2, "0");
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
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
      const valid = opts.some((o) => o.value === historySelectedConv);
      if (!valid) historySelectedConv = "__recent_images__";
      histConvSelect.setOptions(opts, historySelectedConv);
    } catch (err) {
      histContentEl.textContent = "";
      histContentEl.append(el("div", "sk-empty", `读取 QQ 会话失败：${err.message}`));
      return;
    }
  }
  await loadHistoryContent(false);
}

async function loadHistoryContent(append) {
  if (historySelectedConv === "__recent_images__") {
    histMoreBtn.style.display = "none";
    try {
      const data = await apiGet("/api/history/images/recent?limit=48");
      renderRecentImages(data.images || []);
    } catch (err) {
      histContentEl.textContent = "";
      histContentEl.append(el("div", "sk-empty", `加载近期图片失败：${err.message}`));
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
    histMoreBtn.style.display = data.hasMore && historyNextCursor ? "" : "none";
    historyMessages = append ? [...pageMsgs, ...historyMessages] : pageMsgs;
    renderHistoryMessages(historyMessages);
  } catch (err) {
    histContentEl.textContent = "";
    histContentEl.append(el("div", "sk-empty", `读取消息历史失败：${err.message}`));
  }
}

function renderRecentImages(images) {
  histContentEl.textContent = "";
  if (!images || images.length === 0) {
    histContentEl.append(el("div", "sk-empty", "近期暂无已下载的 QQ 图片记录"));
    return;
  }
  const grid = el("div", "sk-img-grid");
  for (const img of images) {
    const thumb = h("img", { class: "sk-img-thumb", src: img.thumbUrl, loading: "lazy", alt: img.summary || "图片" });
    const wrap = h("div", { class: "sk-img-thumb-wrap", onClick: () => openLightbox(img) }, thumb);
    const dim = img.width && img.height ? `${img.width}×${img.height}` : (img.animated ? "动图" : "图片");
    const copyBtn = h(
      "button",
      {
        type: "button",
        class: "hud-btn xs ghost icon-only",
        title: "复制此图原图 URL（供识图工具使用）",
        onClick: (e) => {
          e.stopPropagation();
          navigator.clipboard?.writeText(`${location.origin}${img.url}`).then(() => showToast("已复制原图 URL", { tone: "ok" }));
        },
      },
      createIcon("copy", 12)
    );
    const card = h(
      "div",
      { class: "sk-img-card" },
      wrap,
      h(
        "div",
        { class: "sk-img-meta" },
        el("div", "sk-img-title", `${img.title || maskConversation(img.conversation)} · ${img.senderName || "群友"}`),
        h("div", { class: "sk-img-sub" }, el("span", "hud-truncate", `${fmtTimestamp(img.createdAt)} · ${dim}`), copyBtn)
      )
    );
    grid.append(card);
  }
  histContentEl.append(grid);
}

function renderHistoryMessages(msgs) {
  histContentEl.textContent = "";
  if (!msgs || msgs.length === 0) {
    histContentEl.append(el("div", "sk-empty", historyImagesOnly ? "当前页没有含图消息" : "暂无消息记录"));
    return;
  }
  // Display newest first for quick scanning in console
  const ordered = [...msgs].reverse();
  for (const m of ordered) {
    const row = h(
      "div",
      { class: "sk-msg-row" },
      h(
        "div",
        { class: "sk-msg-head" },
        el("span", "sk-msg-who", m.displayName || m.actorId || "未知"),
        el("span", "sk-msg-time", `${fmtTimestamp(m.createdAt)} · #${m.seq}`)
      )
    );
    if (m.text) {
      row.append(el("div", "sk-msg-text hud-selectable", m.text));
    }
    if (m.images && m.images.length > 0) {
      const thumbs = el("div", "sk-msg-thumbs");
      for (const img of m.images) {
        thumbs.append(
          h("img", {
            class: "sk-msg-thumb",
            src: img.thumbUrl,
            loading: "lazy",
            title: `点击预览原图（${img.width || "?"}×${img.height || "?"}）`,
            onClick: () => openLightbox(img),
          })
        );
      }
      row.append(thumbs);
    }
    histContentEl.append(row);
  }
}

function renderGates(groups) {
  gateListEl.textContent = "";
  if (!groups || groups.length === 0) {
    gateListEl.append(el("div", "sk-empty", "当前没有已记录的 QQ 群聊"));
    return;
  }
  for (const g of groups) {
    const modeLabel = g.mode === "speak" ? "开口" : g.mode === "dry" ? "试运行" : "关闭";
    const modeCls = g.mode === "speak" ? "tone-ok" : g.mode === "dry" ? "tone-warn" : "";
    const actions = el("div", "sk-gate-actions");
    actions.append(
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
        { class: "sk-gate-row" },
        h(
          "div",
          { class: "sk-gate-meta" },
          h("div", { class: "sk-gate-title" }, el("span", "hud-truncate", g.name || maskConversation(g.conversation)), el("span", `hud-badge ${modeCls}`, modeLabel)),
          el("div", "sk-gate-sub", `${maskConversation(g.conversation)}${g.actual && g.actual !== g.mode ? ` · 实际 ${g.actual}` : ""}`)
        ),
        actions
      )
    );
  }
}

// ---------------- Actions ----------------
async function runAction(path, body, okMsg) {
  try {
    await apiPost(path, body);
    if (okMsg) showToast(okMsg, { tone: "ok" });
    await refreshStatus();
  } catch (err) {
    showToast(err.message, { tone: "err", duration: 3500 });
  }
}

async function runOneClick(launchQQ) {
  oneClickBtn.disabled = true;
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
    oneClickBtn.disabled = false;
  }
}

async function toggleReceive() {
  const receiving = lastStatus?.sumika?.phase === "receiving";
  recvBtn.disabled = true;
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
    showToast(err.message, { tone: "err", duration: 3200 });
  } finally {
    recvBtn.disabled = false;
  }
}

async function setGate(conversation, mode) {
  try {
    await apiPost("/api/gates/set", { conversation, mode });
    showToast(`群聊档位已调整为 ${mode}`, { tone: "ok" });
    await refreshGates();
  } catch (err) {
    showToast(err.message, { tone: "err", duration: 3200 });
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
    patchText(linkStatusHint, `读取链接设置失败：${err.message}`);
  }
}

async function refreshGates() {
  try {
    const data = await apiGet("/api/gates");
    lastGates = data.groups || [];
    renderGates(lastGates);
  } catch (err) {
    gateListEl.textContent = "";
    gateListEl.append(el("div", "sk-empty", `读取群聊档位失败：${err.message}`));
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
    sseBadge.className = "hud-badge sm tone-ok";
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
    sseBadge.className = "hud-badge sm tone-warn";
  };
}

async function refreshAll(notify = false) {
  await Promise.all([refreshStatus(), refreshLinks(), refreshGates()]);
  if (notify) showToast("已刷新", { duration: 1200 });
}

// ---------------- Boot ----------------
await Promise.all([refreshStatus(), loadInitialLogs()]);
connectSSE();
