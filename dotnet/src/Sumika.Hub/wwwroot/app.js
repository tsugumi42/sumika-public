import {
  applyTheme,
  createIcon,
  createSegmentedControl,
  createSelect,
  createWorkbenchShell,
  showToast,
} from "./hud-kit/hud-kit.js";
import { el, h } from "./hud-kit/hud-core.js";
import { openModal } from "./hud-kit/hud-controls.js";

const PREF_THEME = "sumika.hub.theme";
let currentTheme = localStorage.getItem(PREF_THEME) || "cyan";

const state = {
  tab: "nodes",
  nodes: [],
  specs: [],
  autoSource: null,
  autoResults: [],
  qqExtConfig: null,
  busEvents: [],
  busTopicFilter: "",
  logs: [],
  logNodeFilter: "",
  busyNodes: new Set(),
  qqCsStatus: null,
  qqCsConfig: null,
  qqCsConversations: [],
  qqCsMessages: [],
  qqCsConvFilter: "",
  qqCsSearchQuery: "",
  qqCsCardPreviewUrl: "",
  qqCsCardBlobUrl: "",
};

const api = {
  async get(path) {
    const resp = await fetch(path, { cache: "no-store" });
    const data = await resp.json();
    if (!resp.ok || data.ok === false) {
      throw new Error(data.error || `HTTP ${resp.status}`);
    }
    return data;
  },
  async post(path, body, client = "hub") {
    const resp = await fetch(path, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-Sumika-Client": client,
      },
      body: JSON.stringify(body ?? {}),
    });
    const data = await resp.json();
    if (!resp.ok || data.ok === false) {
      throw new Error(data.error || `HTTP ${resp.status}`);
    }
    return data;
  },
};

function esc(v) {
  return String(v ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function fmtTime(ms) {
  if (!ms) return "-";
  return new Date(ms).toTimeString().slice(0, 8);
}

function fmtUptime(startedAtMs) {
  if (!startedAtMs) return "-";
  const sec = Math.max(0, Math.floor((Date.now() - startedAtMs) / 1000));
  if (sec < 60) return `${sec}s`;
  const min = Math.floor(sec / 60);
  if (min < 60) return `${min}m ${sec % 60}s`;
  return `${Math.floor(min / 60)}h ${min % 60}m`;
}

function nodeBadge(node) {
  if (node.building) return { cls: "tone-warn", text: "编译中" };
  if (node.state === "running" || node.state === "online") {
    return node.healthy
      ? { cls: "tone-ok", text: node.managed ? "运行中" : "在线" }
      : { cls: "tone-warn", text: "待检测" };
  }
  if (node.state === "crashed" || node.state === "error") {
    return { cls: "tone-danger", text: "异常退出" };
  }
  return { cls: "", text: node.managed ? "已停止" : "离线" };
}

function outcomeBadge(outcome) {
  switch (outcome) {
    case "matched":
      return { cls: "tone-ok", text: "命中来源" };
    case "missed":
      return { cls: "tone-warn", text: "未命中" };
    case "skipped_non_anime":
      return { cls: "", text: "非二次元" };
    case "error":
      return { cls: "tone-danger", text: "处理失败" };
    default:
      return { cls: "", text: "已跳过" };
  }
}

applyTheme(currentTheme);

const wb = createWorkbenchShell({
  parent: document.getElementById("hub-root"),
  layout: "focused",
  theme: currentTheme,
  showTop: true,
  showStatus: true,
  showLeft: false,
  showRight: false,
  showBottom: false,
});

const brandEl = el("span", "hub-brand", "Sumika Hub");
const hubBadge = el("span", "hud-badge sm tone-ok", "总线就绪");
wb.topLeft.append(brandEl, hubBadge);

const navControl = createSegmentedControl({
  ariaLabel: "控台视图切换",
  value: state.tab,
  items: [
    { id: "nodes", label: "节点控台", icon: "activity" },
    { id: "qqcs", label: "QQ 业务", icon: "search" },
    { id: "autosource", label: "自动识图", icon: "image" },
    { id: "bus", label: "事件总线", icon: "sparkles" },
    { id: "logs", label: "节点日志", icon: "terminal" },
  ],
  onChange: (id) => switchTab(id),
});
wb.topCenter.append(navControl.el);

const addNodeBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm accent",
    onClick: () => openNodeModal(null),
  },
  el("span", "", "新增节点")
);

const refreshBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm ghost icon-only",
    title: "刷新状态",
    onClick: () => refreshAll(),
  },
  createIcon("retry", 14)
);

const themeBtn = h(
  "button",
  {
    type: "button",
    class: "hud-btn sm ghost icon-only",
    title: "切换深浅主题",
    onClick: () => {
      currentTheme = currentTheme === "light" ? "cyan" : "light";
      localStorage.setItem(PREF_THEME, currentTheme);
      applyTheme(currentTheme);
    },
  },
  createIcon("palette", 14)
);

wb.topRight.append(addNodeBtn, refreshBtn, themeBtn);

const statusTextEl = el("span", "", "本地回环控台");
const statusCountEl = el("span", "", "0 节点");
wb.statusLeft.append(statusTextEl);
wb.statusRight.append(statusCountEl);

const stageEl = el("div", "hub-stage");
wb.main.append(stageEl);

function switchTab(id) {
  state.tab = id;
  navControl.setValue(id, { silent: true });
  renderStage();
  if (id === "qqcs") loadQqCs();
  if (id === "autosource") loadAutoSource();
  if (id === "bus") loadBusRecent();
  if (id === "logs") loadLogs();
}

function updateStatusBar() {
  const onlineCount = state.nodes.filter((n) => n.healthy || n.running).length;
  statusCountEl.textContent = `在线 ${onlineCount} / ${state.nodes.length} · 总线 ${state.busEvents.length} 事件`;
}

function renderStage() {
  updateStatusBar();
  if (state.tab === "nodes") {
    renderNodesTab();
  } else if (state.tab === "qqcs") {
    renderQqCsTab();
  } else if (state.tab === "autosource") {
    renderAutoSourceTab();
  } else if (state.tab === "bus") {
    renderBusTab();
  } else {
    renderLogsTab();
  }
}

function renderNodesTab() {
  const onlineCount = state.nodes.filter((n) => n.healthy || n.running).length;
  const managedCount = state.nodes.filter((n) => n.managed).length;
  const matchedCount = state.autoResults.filter((r) => r.outcome === "matched").length;

  const groups = [
    { id: "core", title: "核心网关", sub: "QQ 协议连接与基础消息底座" },
    { id: "capability", title: "能力服务", sub: "视觉推理、多平台检索等重型能力" },
    { id: "automation", title: "自动化 Worker", sub: "独立子进程任务，改完可单独重编并热替换" },
  ];

  const groupHtml = groups
    .map((g) => {
      const items = state.nodes.filter((n) => n.group === g.id);
      if (items.length === 0) return "";
      return `
        <section class="hub-list">
          <div class="hub-section-head">
            <div>
              <h2 class="hub-section-title">${esc(g.title)}</h2>
              <div class="hub-section-sub">${esc(g.sub)}</div>
            </div>
          </div>
          <div class="hub-node-grid">
            ${items.map(renderNodeCard).join("")}
          </div>
        </section>
      `;
    })
    .join("");

  stageEl.innerHTML = `
    <div class="hub-container">
      <div class="hub-kpi-grid">
        <div class="hub-kpi">
          <span class="hub-kpi-label">在线节点</span>
          <span class="hub-kpi-val">${onlineCount} / ${state.nodes.length}</span>
        </div>
        <div class="hub-kpi">
          <span class="hub-kpi-label">受管子进程</span>
          <span class="hub-kpi-val">${managedCount}</span>
        </div>
        <div class="hub-kpi">
          <span class="hub-kpi-label">总线近期事件</span>
          <span class="hub-kpi-val">${state.busEvents.length}</span>
        </div>
        <div class="hub-kpi">
          <span class="hub-kpi-label">近期识图命中</span>
          <span class="hub-kpi-val">${matchedCount}</span>
        </div>
      </div>
      ${groupHtml || '<div class="hub-empty">暂无已注册节点，点击右上角「新增节点」添加。</div>'}
    </div>
  `;

  stageEl.querySelectorAll("[data-node-action]").forEach((btn) => {
    btn.addEventListener("click", () => {
      handleNodeAction(btn.dataset.nodeId, btn.dataset.nodeAction);
    });
  });
}

function renderNodeCard(n) {
  const b = nodeBadge(n);
  const busy = state.busyNodes.has(n.id) || n.building;
  const spec = state.specs.find((s) => s.id === n.id);
  const canStart = Boolean(spec && spec.command);
  return `
    <article class="hub-card">
      <div class="hub-card-head">
        <div>
          <h3 class="hub-card-title">${esc(n.name)}</h3>
          <div class="hub-card-id">${esc(n.id)} · ${esc(n.kind)}</div>
        </div>
        <span class="hud-badge sm ${b.cls}">${esc(b.text)}</span>
      </div>
      <p class="hub-card-desc">${esc(n.description || "无描述")}</p>
      <div class="hub-meta-row">
        <span>PID: ${n.pid ?? "-"}</span>
        <span>时长: ${fmtUptime(n.startedAtMs)}</span>
        <span>重启: ${n.restartCount}</span>
        ${n.lastBuildStatus ? `<span>编译: ${esc(n.lastBuildStatus)}</span>` : ""}
      </div>
      ${n.lastError ? `<div class="hub-err-note">${esc(n.lastError)}</div>` : ""}
      <div class="hub-actions">
        ${
          canStart && !n.running
            ? `<button type="button" class="hud-btn sm accent" ${busy ? "disabled" : ""} data-node-id="${esc(n.id)}" data-node-action="start">启动</button>`
            : ""
        }
        ${
          n.running
            ? `<button type="button" class="hud-btn sm" ${busy ? "disabled" : ""} data-node-id="${esc(n.id)}" data-node-action="restart">重启</button>
               <button type="button" class="hud-btn sm" ${busy ? "disabled" : ""} data-node-id="${esc(n.id)}" data-node-action="stop">停止</button>`
            : ""
        }
        ${
          n.canRebuild
            ? `<button type="button" class="hud-btn sm accent" ${busy ? "disabled" : ""} data-node-id="${esc(n.id)}" data-node-action="rebuild">重编重启</button>`
            : ""
        }
        ${
          n.id === "sumika-qq-cs"
            ? `<button type="button" class="hud-btn sm" data-node-id="${esc(n.id)}" data-node-action="open-qqcs">打开面板</button>`
            : n.id === "auto-source"
              ? `<button type="button" class="hud-btn sm" data-node-id="${esc(n.id)}" data-node-action="open-autosource">打开面板</button>`
              : n.webUrl
                ? `<a class="hud-btn sm" href="${esc(n.webUrl)}" target="_blank" rel="noopener">打开面板</a>`
                : ""
        }
        <button type="button" class="hud-btn sm" data-node-id="${esc(n.id)}" data-node-action="logs">日志</button>
        <button type="button" class="hud-btn sm" data-node-id="${esc(n.id)}" data-node-action="edit">编辑</button>
      </div>
    </article>
  `;
}

async function handleNodeAction(nodeId, action) {
  if (action === "open-qqcs") {
    switchTab("qqcs");
    return;
  }
  if (action === "open-autosource") {
    switchTab("autosource");
    return;
  }
  if (action === "logs") {
    state.logNodeFilter = nodeId;
    switchTab("logs");
    return;
  }
  if (action === "edit") {
    const spec = state.specs.find((s) => s.id === nodeId);
    if (spec) openNodeModal(spec);
    return;
  }
  state.busyNodes.add(nodeId);
  renderStage();
  try {
    if (action === "rebuild") {
      showToast(`正在独立编译 ${nodeId}...`);
      const res = await api.post(`/api/nodes/${encodeURIComponent(nodeId)}/rebuild`, {});
      showToast(res.message || "独立重编并重启完成");
    } else {
      await api.post(`/api/nodes/${encodeURIComponent(nodeId)}/${action}`, {});
      showToast(`节点 ${nodeId} 已执行 ${action}`);
    }
    await loadNodes();
  } catch (err) {
    showToast(`操作失败：${err.message}`, "err");
  } finally {
    state.busyNodes.delete(nodeId);
    renderStage();
  }
}

function openNodeModal(existing) {
  const isEdit = Boolean(existing);
  const spec = existing || {
    id: "",
    name: "",
    description: "",
    kind: "worker",
    group: "automation",
    command: "dotnet",
    args: [],
    workingDirectory: ".",
    buildCommand: "",
    buildArgs: [],
    healthUrl: "",
    webUrl: "",
    autoStart: false,
    restartOnCrash: true,
    restartBackoffSec: 3,
  };

  const form = document.createElement("div");
  form.className = "hub-form";
  form.innerHTML = `
    <div class="hub-field-row">
      <div class="hub-field">
        <label>节点 ID</label>
        <input type="text" id="nm-id" value="${esc(spec.id)}" ${isEdit ? "disabled" : ""} placeholder="worker-my-task" />
      </div>
      <div class="hub-field">
        <label>显示名称</label>
        <input type="text" id="nm-name" value="${esc(spec.name)}" placeholder="我的常驻任务" />
      </div>
    </div>
    <div class="hub-field">
      <label>说明</label>
      <input type="text" id="nm-desc" value="${esc(spec.description)}" placeholder="简述该节点负责的职责" />
    </div>
    <div class="hub-field-row">
      <div class="hub-field">
        <label>节点类型</label>
        <div id="nm-kind-slot"></div>
      </div>
      <div class="hub-field">
        <label>分组</label>
        <div id="nm-group-slot"></div>
      </div>
    </div>
    <div class="hub-field-row">
      <div class="hub-field">
        <label>启动命令</label>
        <input type="text" id="nm-cmd" value="${esc(spec.command)}" placeholder="dotnet" />
      </div>
      <div class="hub-field">
        <label>工作目录</label>
        <input type="text" id="nm-cwd" value="${esc(spec.workingDirectory)}" placeholder="." />
      </div>
    </div>
    <div class="hub-field">
      <label>启动参数（每行一个）</label>
      <textarea id="nm-args" rows="2">${esc((spec.args || []).join("\n"))}</textarea>
    </div>
    <div class="hub-field-row">
      <div class="hub-field">
        <label>独立编译命令（可选）</label>
        <input type="text" id="nm-bcmd" value="${esc(spec.buildCommand)}" placeholder="dotnet" />
      </div>
      <div class="hub-field">
        <label>编译参数（每行一个）</label>
        <textarea id="nm-bargs" rows="2">${esc((spec.buildArgs || []).join("\n"))}</textarea>
      </div>
    </div>
    <div class="hub-field-row">
      <div class="hub-field">
        <label>健康检查 URL</label>
        <input type="url" id="nm-health" value="${esc(spec.healthUrl)}" placeholder="http://127.0.0.1:8785/api/status" />
      </div>
      <div class="hub-field">
        <label>Web 面板 URL</label>
        <input type="url" id="nm-web" value="${esc(spec.webUrl)}" placeholder="http://127.0.0.1:8785" />
      </div>
    </div>
    <label class="hub-check-row">
      <span>随 Hub 自动启动</span>
      <input type="checkbox" id="nm-auto" ${spec.autoStart ? "checked" : ""} />
    </label>
    <label class="hub-check-row">
      <span>异常退出后自动拉起</span>
      <input type="checkbox" id="nm-crash" ${spec.restartOnCrash ? "checked" : ""} />
    </label>
  `;

  let selectedKind = spec.kind || "worker";
  let selectedGroup = spec.group || "automation";
  const kindSelect = createSelect({
    width: "100%",
    value: selectedKind,
    options: [
      { value: "worker", label: "worker（独立子进程）" },
      { value: "managed", label: "managed（受控服务）" },
      { value: "external", label: "external（外部探测）" },
    ],
    onChange: (v) => { selectedKind = v; },
  });
  const groupSelect = createSelect({
    width: "100%",
    value: selectedGroup,
    options: [
      { value: "core", label: "核心网关" },
      { value: "capability", label: "能力服务" },
      { value: "automation", label: "自动化 Worker" },
    ],
    onChange: (v) => { selectedGroup = v; },
  });
  form.querySelector("#nm-kind-slot").append(kindSelect.el);
  form.querySelector("#nm-group-slot").append(groupSelect.el);

  const actions = [
    { label: "取消", onClick: ({ close }) => close(false) },
    {
      label: "保存",
      variant: "accent",
      onClick: async ({ close }) => {
        const id = form.querySelector("#nm-id").value.trim();
        if (!id) {
          showToast("请填写节点 ID", "err");
          return;
        }
        const nextSpec = {
          id,
          name: form.querySelector("#nm-name").value.trim() || id,
          description: form.querySelector("#nm-desc").value.trim(),
          kind: selectedKind,
          group: selectedGroup,
          command: form.querySelector("#nm-cmd").value.trim(),
          args: form.querySelector("#nm-args").value.split(/\r?\n/).map((s) => s.trim()).filter(Boolean),
          workingDirectory: form.querySelector("#nm-cwd").value.trim(),
          env: spec.env || {},
          buildCommand: form.querySelector("#nm-bcmd").value.trim(),
          buildArgs: form.querySelector("#nm-bargs").value.split(/\r?\n/).map((s) => s.trim()).filter(Boolean),
          healthUrl: form.querySelector("#nm-health").value.trim(),
          webUrl: form.querySelector("#nm-web").value.trim(),
          autoStart: form.querySelector("#nm-auto").checked,
          restartOnCrash: form.querySelector("#nm-crash").checked,
          restartBackoffSec: spec.restartBackoffSec || 3,
        };
        const updated = isEdit
          ? state.specs.map((s) => (s.id === id ? nextSpec : s))
          : [...state.specs.filter((s) => s.id !== id), nextSpec];
        try {
          await api.post("/api/nodes", { version: 1, nodes: updated });
          await loadNodes();
          renderStage();
          showToast(`节点 ${id} 已保存`);
          close(true);
        } catch (err) {
          showToast(`保存失败：${err.message}`, "err");
        }
      },
    },
  ];

  if (isEdit) {
    actions.splice(1, 0, {
      label: "删除节点",
      onClick: async ({ close }) => {
        try {
          const updated = state.specs.filter((s) => s.id !== spec.id);
          await api.post("/api/nodes", { version: 1, nodes: updated });
          await loadNodes();
          renderStage();
          showToast(`已移除节点 ${spec.id}`);
          close(true);
        } catch (err) {
          showToast(`删除失败：${err.message}`, "err");
        }
      },
    });
  }

  openModal({
    title: isEdit ? `编辑节点 · ${spec.id}` : "新增常驻节点",
    width: 560,
    body: form,
    actions,
  });
}

function renderAutoSourceTab() {
  const cfg = state.autoSource || {
    enabled: false,
    autoReply: false,
    scopeMode: "whitelist",
    conversations: [],
    qqNodeBaseUrl: "http://127.0.0.1:7725",
    pixivMatcherBaseUrl: "http://127.0.0.1:8785",
    nonPaintingThreshold: 0.75,
    enableOnlineLookup: true,
    onlineMinScore: 0.78,
    autoStashWild: true,
    skipStickers: true,
    skipAnimated: true,
    quoteReply: true,
    cooldownSec: 600,
    replyPrefix: "来源",
  };

  const qqExt = state.qqExtConfig;
  const qqExtNote = qqExt
    ? `QQ 外接回复闸门：${qqExt.enabled ? "已开启" : "已关闭（默认安全关）"} · 白名单 ${qqExt.conversations?.length ?? 0} 个`
    : "QQ 网关离线或未启用受控回复口（仅观察模式仍可用）";

  stageEl.innerHTML = `
    <div class="hub-container">
      <div class="hub-two-col">
        <section class="hub-card">
          <div class="hub-section-head">
            <h2 class="hub-section-title">自动识图规则</h2>
            <span class="hub-section-sub">热生效</span>
          </div>
          <div class="hub-form" id="as-form">
            <label class="hub-check-row">
              <span>启用自动识图流水线</span>
              <input type="checkbox" id="as-enabled" ${cfg.enabled ? "checked" : ""} />
            </label>
            <label class="hub-check-row">
              <span>命中来源后自动回发到 QQ</span>
              <input type="checkbox" id="as-reply" ${cfg.autoReply ? "checked" : ""} />
            </label>
            <div class="hub-field-row">
              <div class="hub-field">
                <label>作用范围</label>
                <div id="as-scope-slot"></div>
              </div>
              <div class="hub-field">
                <label>回复前缀</label>
                <input type="text" id="as-prefix" value="${esc(cfg.replyPrefix)}" />
              </div>
            </div>
            <div class="hub-field">
              <label>会话列表（每行一个，如 qq:group:123456）</label>
              <textarea id="as-convs" rows="3" placeholder="qq:group:10001">${esc((cfg.conversations || []).join("\n"))}</textarea>
            </div>
            <div class="hub-field-row">
              <div class="hub-field">
                <label>非二次元跳过阈值</label>
                <input type="number" step="0.05" min="0.1" max="0.99" id="as-nonpaint" value="${cfg.nonPaintingThreshold}" />
              </div>
              <div class="hub-field">
                <label>联网查源最低分</label>
                <input type="number" step="0.02" min="0.45" max="0.99" id="as-minscore" value="${cfg.onlineMinScore}" />
              </div>
            </div>
            <div class="hub-field-row">
              <div class="hub-field">
                <label>同群同图冷却（秒）</label>
                <input type="number" min="0" max="86400" id="as-cool" value="${cfg.cooldownSec}" />
              </div>
              <div class="hub-field">
                <label>PixivMatcher 地址</label>
                <input type="url" id="as-pmurl" value="${esc(cfg.pixivMatcherBaseUrl)}" />
              </div>
            </div>
            <div class="hub-field">
              <label>QQ 网关地址</label>
              <input type="url" id="as-qqurl" value="${esc(cfg.qqNodeBaseUrl)}" />
            </div>
            <label class="hub-check-row">
              <span>本地未命中时联网查源</span>
              <input type="checkbox" id="as-online" ${cfg.enableOnlineLookup ? "checked" : ""} />
            </label>
            <label class="hub-check-row">
              <span>未命中插画暂存 Wild Inbox</span>
              <input type="checkbox" id="as-wild" ${cfg.autoStashWild ? "checked" : ""} />
            </label>
            <label class="hub-check-row">
              <span>跳过表情包 / 贴纸</span>
              <input type="checkbox" id="as-sticker" ${cfg.skipStickers ? "checked" : ""} />
            </label>
            <label class="hub-check-row">
              <span>跳过动图</span>
              <input type="checkbox" id="as-anim" ${cfg.skipAnimated ? "checked" : ""} />
            </label>
            <label class="hub-check-row">
              <span>回复时引用原图消息</span>
              <input type="checkbox" id="as-quote" ${cfg.quoteReply ? "checked" : ""} />
            </label>
            <div class="hub-section-sub">${esc(qqExtNote)}</div>
            <div class="hub-actions">
              <button type="button" class="hud-btn sm accent" id="as-save">保存规则</button>
              <button type="button" class="hud-btn sm" id="as-sync-qq" ${qqExt ? "" : "disabled"}>同步 QQ 外接白名单</button>
            </div>
          </div>
        </section>

        <section class="hub-list">
          <div class="hub-section-head">
            <h2 class="hub-section-title">近期识图流水</h2>
            <span class="hub-section-sub">共 ${state.autoResults.length} 条</span>
          </div>
          ${
            state.autoResults.length === 0
              ? '<div class="hub-empty">暂无自动识图记录。开启规则且有新图片进入后，这里会实时展示判定结果。</div>'
              : state.autoResults.map(renderAutoResultItem).join("")
          }
        </section>
      </div>
    </div>
  `;

  let selectedScope = cfg.scopeMode || "whitelist";
  const scopeSelect = createSelect({
    width: "100%",
    value: selectedScope,
    options: [
      { value: "whitelist", label: "白名单（推荐）" },
      { value: "blacklist", label: "黑名单" },
      { value: "all", label: "全部 QQ 会话" },
    ],
    onChange: (v) => { selectedScope = v; },
  });
  stageEl.querySelector("#as-scope-slot").append(scopeSelect.el);

  const readFormCfg = () => ({
    enabled: stageEl.querySelector("#as-enabled").checked,
    autoReply: stageEl.querySelector("#as-reply").checked,
    scopeMode: selectedScope,
    conversations: stageEl.querySelector("#as-convs").value.split(/\r?\n/).map((s) => s.trim()).filter(Boolean),
    qqNodeBaseUrl: stageEl.querySelector("#as-qqurl").value.trim(),
    pixivMatcherBaseUrl: stageEl.querySelector("#as-pmurl").value.trim(),
    nonPaintingThreshold: parseFloat(stageEl.querySelector("#as-nonpaint").value) || 0.75,
    enableOnlineLookup: stageEl.querySelector("#as-online").checked,
    onlineMinScore: parseFloat(stageEl.querySelector("#as-minscore").value) || 0.78,
    autoStashWild: stageEl.querySelector("#as-wild").checked,
    skipStickers: stageEl.querySelector("#as-sticker").checked,
    skipAnimated: stageEl.querySelector("#as-anim").checked,
    quoteReply: stageEl.querySelector("#as-quote").checked,
    cooldownSec: parseInt(stageEl.querySelector("#as-cool").value, 10) || 600,
    replyPrefix: stageEl.querySelector("#as-prefix").value.trim() || "来源",
  });

  stageEl.querySelector("#as-save").addEventListener("click", async () => {
    try {
      const res = await api.post("/api/autosource/config", readFormCfg());
      state.autoSource = res.config;
      showToast("自动识图规则已保存并热生效");
    } catch (err) {
      showToast(`保存失败：${err.message}`, "err");
    }
  });

  stageEl.querySelector("#as-sync-qq").addEventListener("click", async () => {
    const cfgNext = readFormCfg();
    try {
      const res = await api.post(
        "/n/sumika-qq/api/ext/config",
        {
          config: {
            enabled: cfgNext.autoReply,
            scopeMode: cfgNext.scopeMode,
            conversations: cfgNext.conversations,
            cooldownSec: cfgNext.cooldownSec,
            minGapSec: 5,
            maxTextRunes: 1000,
          },
        },
        "ext"
      );
      state.qqExtConfig = res.config;
      renderAutoSourceTab();
      showToast("已同步到 QQ 外接回复白名单");
    } catch (err) {
      showToast(`同步失败：${err.message}`, "err");
    }
  });
}

function renderAutoResultItem(r) {
  const b = outcomeBadge(r.outcome);
  return `
    <article class="hub-event-item">
      <div class="hub-card-head">
        <div>
          <strong>${esc(r.title || r.conversation)}</strong>
          <span class="hub-card-id"> · ${esc(r.senderName || "匿名")} · ${fmtTime(r.timestampMs)}</span>
        </div>
        <span class="hud-badge sm ${b.cls}">${esc(b.text)}</span>
      </div>
      <div class="hub-meta-row">
        <span>${esc(r.note)}</span>
        ${r.matchSource ? `<span>通道: ${esc(r.matchSource)} (${(r.matchScore * 100).toFixed(1)}%)</span>` : ""}
        ${r.stashedWild ? "<span>已入 Wild Inbox</span>" : ""}
        ${r.replied ? "<span>已回发 QQ</span>" : ""}
      </div>
      ${
        r.sourceUrl
          ? `<div><a class="hub-link" href="${esc(r.sourceUrl)}" target="_blank" rel="noopener">${esc(r.sourceUrl)}</a>${
              r.artistName ? ` · ${esc(r.artistName)}` : ""
            }</div>`
          : ""
      }
    </article>
  `;
}

function renderBusTab() {
  const filtered = state.busTopicFilter
    ? state.busEvents.filter((e) => e.topic.toLowerCase().includes(state.busTopicFilter.toLowerCase()))
    : state.busEvents;

  stageEl.innerHTML = `
    <div class="hub-container">
      <div class="hub-two-col">
        <section class="hub-card">
          <h2 class="hub-section-title">发布测试事件</h2>
          <div class="hub-form">
            <div class="hub-field">
              <label>Topic</label>
              <input type="text" id="bus-pub-topic" value="debug.ping" />
            </div>
            <div class="hub-field">
              <label>Payload (JSON)</label>
              <textarea id="bus-pub-payload" rows="4">{"message":"hello hub"}</textarea>
            </div>
            <div class="hub-actions">
              <button type="button" class="hud-btn sm accent" id="bus-pub-send">发送到总线</button>
            </div>
          </div>
        </section>

        <section class="hub-list">
          <div class="hub-section-head">
            <h2 class="hub-section-title">实时总线事件</h2>
            <input type="text" id="bus-filter" style="max-width:220px" placeholder="按 topic 过滤..." value="${esc(state.busTopicFilter)}" />
          </div>
          ${
            filtered.length === 0
              ? '<div class="hub-empty">暂无事件记录。</div>'
              : filtered
                  .slice()
                  .reverse()
                  .slice(0, 60)
                  .map(
                    (e) => `
                  <article class="hub-event-item">
                    <div class="hub-card-head">
                      <span class="hub-card-id">#${e.seq} · ${esc(e.topic)} · ${esc(e.source)}</span>
                      <span class="hub-card-id">${fmtTime(e.createdAtMs)}</span>
                    </div>
                    <pre class="hub-code">${esc(JSON.stringify(e.payload, null, 2))}</pre>
                  </article>
                `
                  )
                  .join("")
          }
        </section>
      </div>
    </div>
  `;

  stageEl.querySelector("#bus-filter").addEventListener("input", (ev) => {
    state.busTopicFilter = ev.target.value;
    renderBusTab();
  });

  stageEl.querySelector("#bus-pub-send").addEventListener("click", async () => {
    try {
      const topic = stageEl.querySelector("#bus-pub-topic").value.trim();
      const payload = JSON.parse(stageEl.querySelector("#bus-pub-payload").value || "{}");
      await api.post("/api/bus/publish", { topic, source: "hub-ui", payload });
      showToast(`已发布 ${topic}`);
    } catch (err) {
      showToast(`发布失败：${err.message}`, "err");
    }
  });
}

function renderLogsTab() {
  const visible = state.logNodeFilter
    ? state.logs.filter((l) => l.nodeId === state.logNodeFilter)
    : state.logs;

  stageEl.innerHTML = `
    <div class="hub-container">
      <div class="hub-section-head">
        <h2 class="hub-section-title">实时节点日志</h2>
        <div class="hub-actions">
          <div id="log-node-slot"></div>
          <button type="button" class="hud-btn sm" id="log-clear">清空显示</button>
        </div>
      </div>
      <div class="hub-log-box" id="log-box">
        ${
          visible.length === 0
            ? '<div class="hub-empty">暂无日志输出。</div>'
            : visible
                .slice(-300)
                .map((l) => {
                  const cls =
                    l.stream === "stderr"
                      ? "hub-log-stderr"
                      : l.stream === "build"
                      ? "hub-log-build"
                      : "";
                  return `<div class="hub-log-line ${cls}"><span class="hub-log-ts">${fmtTime(l.timestampMs)}</span><span class="hub-log-node">[${esc(l.nodeId)}]</span><span>${esc(l.text)}</span></div>`;
                })
                .join("")
        }
      </div>
    </div>
  `;

  const box = stageEl.querySelector("#log-box");
  if (box) box.scrollTop = box.scrollHeight;

  const logSelect = createSelect({
    width: "210px",
    value: state.logNodeFilter || "",
    options: [
      { value: "", label: "全部节点" },
      ...state.nodes.map((n) => ({ value: n.id, label: `${n.name} (${n.id})` })),
    ],
    onChange: (v) => {
      state.logNodeFilter = v;
      renderLogsTab();
    },
  });
  stageEl.querySelector("#log-node-slot").append(logSelect.el);
  stageEl.querySelector("#log-clear").addEventListener("click", () => {
    state.logs = [];
    renderLogsTab();
  });
}

async function loadNodes() {
  const data = await api.get("/api/nodes");
  state.nodes = data.nodes || [];
  state.specs = data.specs || [];
}

function isQqCsOnline() {
  const n = state.nodes.find((x) => x.id === "sumika-qq-cs");
  return Boolean(n && (n.healthy || n.running));
}

async function loadQqCs(beforeSeq = null) {
  if (!isQqCsOnline()) {
    state.qqCsStatus = null;
    state.qqCsConfig = null;
    if (state.tab === "qqcs") renderQqCsTab();
    return;
  }
  try {
    const qs = new URLSearchParams({ limit: "15" });
    if (state.qqCsConvFilter) qs.set("conversation", state.qqCsConvFilter);
    if (state.qqCsSearchQuery.trim()) qs.set("q", state.qqCsSearchQuery.trim());
    if (beforeSeq) qs.set("beforeSeq", String(beforeSeq));

    const [st, cfg, convs, msgs] = await Promise.all([
      api.get("/n/sumika-qq-cs/api/status"),
      api.get("/n/sumika-qq-cs/api/config"),
      api.get("/n/sumika-qq-cs/api/history/conversations"),
      api.get(`/n/sumika-qq-cs/api/history/messages?${qs.toString()}`),
    ]);
    state.qqCsStatus = st;
    state.qqCsConfig = cfg.config;
    state.qqCsConversations = convs.items || [];
    state.qqCsMessages = beforeSeq
      ? [...state.qqCsMessages, ...(msgs.items || [])]
      : (msgs.items || []);
  } catch (err) {
    state.qqCsStatus = null;
    showToast(`读取 Sumika.QQ 失败：${err.message}`, "err");
  }
  if (state.tab === "qqcs") renderQqCsTab();
}

function parseGroupIdList(raw) {
  return String(raw || "")
    .split(/[\s,，]+/)
    .map((x) => Number(x.trim()))
    .filter((n) => Number.isInteger(n) && n > 0);
}

function renderQqCsTab() {
  stageEl.replaceChildren();
  const online = isQqCsOnline();
  const st = state.qqCsStatus;
  const cfg = state.qqCsConfig;

  const head = el("div", "hub-section-head");
  head.append(
    h(
      "div",
      {},
      el("h2", "", "QQ 业务与聊天回溯"),
      el("div", "hub-section-sub", "对接独立 C# OneBot 框架（sumika-qq-cs）：本地 SQLite 历史回溯、离线补拉、关键词回复、复读与卡片预览。")
    ),
    h(
      "div",
      { class: "hub-actions" },
      h(
        "button",
        {
          type: "button",
          class: "hud-btn sm",
          disabled: !online,
          onClick: async () => {
            try {
              const body = state.qqCsConvFilter.startsWith("group:")
                ? { groupId: Number(state.qqCsConvFilter.slice(6)) }
                : {};
              const res = await api.post("/n/sumika-qq-cs/api/history/backfill", body);
              const total = (res.reports || []).reduce((acc, r) => acc + (r.insertedCount || 0), 0);
              showToast(`离线回溯完成，新补录 ${total} 条消息`, "ok");
              await loadQqCs();
            } catch (err) {
              showToast(`离线回溯失败：${err.message}`, "err");
            }
          },
        },
        "离线补拉历史"
      ),
      h(
        "button",
        {
          type: "button",
          class: "hud-btn sm ghost",
          onClick: () => loadQqCs(),
        },
        "刷新"
      )
    )
  );
  stageEl.append(head);

  if (!online || !cfg) {
    const empty = el("div", "hub-card hub-empty");
    empty.textContent = "独立节点 sumika-qq-cs 当前未运行。请先在「节点控台」启动 sumika-qq-cs 后刷新本页。";
    stageEl.append(empty);
    return;
  }

  const twoCol = el("div", "hub-two-col");

  const histCard = el("div", "hub-card");
  const obState = st?.oneBot?.connected
    ? el("span", "hud-badge sm tone-ok", "OneBot 已连接")
    : el("span", "hud-badge sm tone-warn", "OneBot 未连接");
  histCard.append(
    h(
      "div",
      { class: "hub-card-head" },
      h("div", {}, el("h3", "", "聊天记录本地回溯"), el("div", "hub-card-id", st?.dbPath || "chat.db")),
      obState
    )
  );

  const filterBar = el("div", "hub-field-row");
  const convOptions = [
    { value: "", label: `全部会话 (${state.qqCsConversations.length})` },
    ...state.qqCsConversations.map((c) => ({
      value: c.conversationKey,
      label: `${c.conversationKey} (${c.messageCount})`,
    })),
  ];
  const convSelect = createSelect({
    value: state.qqCsConvFilter,
    options: convOptions,
    ariaLabel: "按会话筛选",
    onChange: (val) => {
      state.qqCsConvFilter = val;
      loadQqCs();
    },
  });
  const searchInput = h("input", {
    type: "text",
    value: state.qqCsSearchQuery,
    placeholder: "按关键词或发言人检索历史...",
  });
  searchInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      state.qqCsSearchQuery = searchInput.value;
      loadQqCs();
    }
  });
  const searchBtn = h(
    "button",
    {
      type: "button",
      class: "hud-btn sm accent",
      onClick: () => {
        state.qqCsSearchQuery = searchInput.value;
        loadQqCs();
      },
    },
    "检索"
  );
  filterBar.append(convSelect.el, searchInput, searchBtn);
  histCard.append(filterBar);

  const msgList = el("div", "hub-list");
  if (state.qqCsMessages.length === 0) {
    msgList.append(el("div", "hub-empty", "暂无匹配的本地聊天记录"));
  } else {
    for (const m of state.qqCsMessages) {
      const row = el("div", "hub-msg-row");
      const meta = el("div", "hub-meta-row");
      meta.append(
        el("span", "hub-card-id", m.conversationKey),
        el("span", "", m.senderName || String(m.userId)),
        el("span", "hub-card-id", fmtTime(m.occurredAtMs || m.receivedAtMs))
      );
      if (m.isBackfill) meta.append(el("span", "hud-badge sm", "补拉"));
      if (m.urls?.length) meta.append(el("span", "hud-badge sm tone-ok", `${m.urls.length} 链接`));
      if (m.imageUrls?.length) meta.append(el("span", "hud-badge sm", `${m.imageUrls.length} 图`));
      row.append(meta, el("div", "hub-msg-text", m.plainText || "(无纯文本内容)"));
      msgList.append(row);
    }
  }
  histCard.append(msgList);

  if (state.qqCsMessages.length >= 15) {
    const oldestSeq = state.qqCsMessages[state.qqCsMessages.length - 1]?.seq;
    if (oldestSeq) {
      histCard.append(
        h(
          "button",
          {
            type: "button",
            class: "hud-btn sm ghost",
            onClick: () => loadQqCs(oldestSeq),
          },
          "加载更早消息"
        )
      );
    }
  }

  const rightCol = el("div", "hub-col-stack");

  const cfgCard = el("div", "hub-card");
  cfgCard.append(
    h(
      "div",
      { class: "hub-card-head" },
      h("div", {}, el("h3", "", "插件与安全护栏配置"), el("div", "hub-card-id", `已挂载：${(st?.plugins || []).join(" · ")}`)),
      cfg.sendEnabled
        ? el("span", "hud-badge sm tone-ok", "允许白名单外发")
        : el("span", "hud-badge sm tone-warn", "只读观察模式")
    )
  );

  const sendEnabledCb = h("input", { type: "checkbox", checked: Boolean(cfg.sendEnabled) });
  const backfillCb = h("input", { type: "checkbox", checked: Boolean(cfg.backfillOnConnect) });
  const groupsInput = h("input", {
    type: "text",
    value: (cfg.allowedGroups || []).join(", "),
    placeholder: "白名单群号，逗号分隔（空表示不外发）",
  });

  const kwCfg = cfg.keywordReply || { enabled: false, rules: [] };
  const kwEnabledCb = h("input", { type: "checkbox", checked: Boolean(kwCfg.enabled) });
  const rulesCopy = (kwCfg.rules || []).map((r) => ({ ...r }));

  const repCfg = cfg.repeater || { enabled: false, chance: 1, cooldownSec: 180, homophones: [], allowedGroups: [] };
  const repEnabledCb = h("input", { type: "checkbox", checked: Boolean(repCfg.enabled) });
  const repChanceInput = h("input", { type: "number", step: "0.05", min: "0", max: "1", value: String(repCfg.chance ?? 1) });
  const repCoolInput = h("input", { type: "number", min: "0", max: "86400", value: String(repCfg.cooldownSec ?? 180) });
  const repGroupsInput = h("input", {
    type: "text",
    value: (repCfg.allowedGroups || []).join(", "),
    placeholder: "留空=所有白名单群；可填指定复读群号，逗号分隔",
  });
  const repHomoInput = h("textarea", {
    rows: "2",
    placeholder: "同音写法每行一组，逗号分隔，例如：我超,我草",
  });
  repHomoInput.value = (repCfg.homophones || []).map((g) => g.join(",")).join("\n");

  const rulesListEl = el("div", "hub-list");
  function renderRulesList() {
    rulesListEl.replaceChildren();
    if (rulesCopy.length === 0) {
      rulesListEl.append(el("div", "hub-empty", "暂无关键词规则"));
      return;
    }
    rulesCopy.forEach((r, idx) => {
      const item = el("div", "hub-rule-row");
      item.append(
        h(
          "div",
          {},
          el("strong", "", (r.keywords || []).join(" / ") || r.id),
          el("div", "hub-card-id", `→ ${r.reply || "(随机池)"} · ${r.delayMinMs ?? 1000}-${r.delayMaxMs ?? 3000}ms · 冷却 ${r.cooldownSec ?? 15}s`)
        ),
        h(
          "button",
          {
            type: "button",
            class: "hud-btn sm ghost",
            onClick: () => {
              rulesCopy.splice(idx, 1);
              renderRulesList();
            },
          },
          "删除"
        )
      );
      rulesListEl.append(item);
    });
  }
  renderRulesList();

  const newKwInput = h("input", { type: "text", placeholder: "触发关键词（如：吃什么）" });
  const newReplyInput = h("input", { type: "text", placeholder: "固定回复（如：是啊 吃什么）" });
  const addRuleBtn = h(
    "button",
    {
      type: "button",
      class: "hud-btn sm",
      onClick: () => {
        const kw = newKwInput.value.trim();
        const rp = newReplyInput.value.trim();
        if (!kw || !rp) {
          showToast("请填写关键词与回复内容", "warn");
          return;
        }
        rulesCopy.push({
          id: `rule-${Date.now().toString(36)}`,
          name: kw,
          enabled: true,
          matchType: "contains",
          keywords: [kw],
          replyType: "text",
          reply: rp,
          delayMinMs: 1000,
          delayMaxMs: 3000,
          cooldownSec: 15,
          groups: [],
        });
        newKwInput.value = "";
        newReplyInput.value = "";
        renderRulesList();
      },
    },
    "添加规则"
  );

  const mkCheck = (labelText, cb) => h("label", { class: "hub-check" }, cb, el("span", "", labelText));
  const checkGrid = el("div", "hub-check-grid");
  checkGrid.append(
    mkCheck("允许群外发（总闸）", sendEnabledCb),
    mkCheck("连接自动离线补拉", backfillCb),
    mkCheck("启用关键词回复", kwEnabledCb),
    mkCheck("启用群复读", repEnabledCb)
  );

  const saveCfgBtn = h(
    "button",
    {
      type: "button",
      class: "hud-btn sm accent",
      onClick: async () => {
        try {
          const homophones = repHomoInput.value
            .split(/\r?\n/)
            .map((line) => line.split(/[,，]/).map((s) => s.trim()).filter(Boolean))
            .filter((g) => g.length >= 2);
          const nextCfg = {
            ...cfg,
            sendEnabled: sendEnabledCb.checked,
            allowedGroups: parseGroupIdList(groupsInput.value),
            backfillOnConnect: backfillCb.checked,
            keywordReply: {
              ...kwCfg,
              enabled: kwEnabledCb.checked,
              rules: rulesCopy,
            },
            repeater: {
              ...repCfg,
              enabled: repEnabledCb.checked,
              chance: Number(repChanceInput.value) || 1,
              cooldownSec: Number(repCoolInput.value) || 180,
              allowedGroups: parseGroupIdList(repGroupsInput.value),
              homophones,
            },
          };
          await api.post("/n/sumika-qq-cs/api/config", nextCfg);
          showToast("Sumika.QQ 插件配置已保存并立即生效", "ok");
          await loadQqCs();
        } catch (err) {
          showToast(`保存失败：${err.message}`, "err");
        }
      },
    },
    "保存插件配置"
  );

  cfgCard.append(
    checkGrid,
    h("div", { class: "hub-field" }, el("label", "", "允许外发白名单群号"), groupsInput),
    h("div", { class: "hub-field" }, el("label", "", "关键词回复规则（1-3 秒随机延迟）"), rulesListEl, h("div", { class: "hub-field-row" }, newKwInput, newReplyInput, addRuleBtn)),
    h(
      "div",
      { class: "hub-field-row" },
      h("div", { class: "hub-field" }, el("label", "", "复读概率 (0-1)"), repChanceInput),
      h("div", { class: "hub-field" }, el("label", "", "复读群冷却 (秒)"), repCoolInput)
    ),
    h("div", { class: "hub-field" }, el("label", "", "复读启用群号（分群开关）"), repGroupsInput),
    h("div", { class: "hub-field" }, el("label", "", "复读同音写法组"), repHomoInput),
    h("div", { class: "hub-actions" }, saveCfgBtn)
  );

  // Dedicated Link Reader & Translation configuration card
  const linkCfgCard = el("div", "hub-card");
  linkCfgCard.append(
    h(
      "div",
      { class: "hub-card-head" },
      h("div", {}, el("h3", "", "链接解析与翻译配置"), el("div", "hub-card-id", "卡片风格 · 合并转发门槛 · Google/Edge/AI 结构化翻译")),
      cfg.linkParseEnabled
        ? el("span", "hud-badge sm tone-ok", "已启用")
        : el("span", "hud-badge sm", "已关闭")
    )
  );

  const linkEnabledCb = h("input", { type: "checkbox", checked: Boolean(cfg.linkParseEnabled) });
  const ownerPrivCb = h("input", { type: "checkbox", checked: Boolean(cfg.allowOwnerPrivateLinkReply) });
  const cardImgCb = h("input", { type: "checkbox", checked: Boolean(cfg.linkSendCardImage) });
  const attachOrigCb = h("input", { type: "checkbox", checked: cfg.linkAttachOriginalImages !== false });
  const sendVideoCb = h("input", { type: "checkbox", checked: cfg.linkSendVideo !== false });
  const rotateRejectCb = h("input", { type: "checkbox", checked: cfg.linkRotateOnReject !== false });
  const transEnabledCb = h("input", { type: "checkbox", checked: Boolean(cfg.linkTranslateEnabled) });

  const linkCheckGrid = el("div", "hub-check-grid");
  linkCheckGrid.append(
    mkCheck("启用链接解析", linkEnabledCb),
    mkCheck("允许主人私聊解析", ownerPrivCb),
    mkCheck("发送卡片图", cardImgCb),
    mkCheck("附带原图", attachOrigCb),
    mkCheck("单独发送视频", sendVideoCb),
    mkCheck("拒图旋转180°重试", rotateRejectCb),
    mkCheck("自动翻译外语", transEnabledCb)
  );

  let brandVal = cfg.linkXBrandStyle || "twitter";
  const brandSelect = createSelect({
    value: brandVal,
    options: [
      { value: "twitter", label: "经典 Twitter 蓝鸟 (Dim 深蓝)" },
      { value: "x", label: "新版 X (纯黑)" },
    ],
    ariaLabel: "Twitter/X 卡片风格",
    onChange: (v) => { brandVal = v; },
  });

  const fwdThresholdInput = h("input", {
    type: "number",
    min: "0",
    max: "50",
    value: String(cfg.linkForwardThreshold ?? 4),
    placeholder: "默认 4（0 表示不合并）",
  });

  const perGroupFwdText = Object.entries(cfg.linkForwardThresholdByGroup || {})
    .map(([g, n]) => `${g}=${n}`)
    .join("\n");
  const perGroupFwdInput = h("textarea", {
    rows: "2",
    placeholder: "按群单独覆盖，每行一条：群号=张数（含卡片图本身，优先于全局默认值）",
  });
  perGroupFwdInput.value = perGroupFwdText;

  const startEmojiInput = h("input", { type: "text", value: cfg.linkStartEmoji ?? "289", placeholder: "默认 289（留空关闭）" });
  const doneEmojiInput = h("input", { type: "text", value: cfg.linkDoneEmoji ?? "124", placeholder: "默认 124（留空关闭）" });
  const failEmojiInput = h("input", { type: "text", value: cfg.linkFailEmoji ?? "9", placeholder: "默认 9（留空关闭）" });

  const sendersByGroupText = Object.entries(cfg.linkSendersByGroup || {})
    .map(([g, list]) => `${g}=${(list || []).join(",")}`)
    .join("\n");
  const sendersByGroupInput = h("textarea", {
    rows: "2",
    placeholder: "按群限制触发人，每行一条：群号=QQ1,QQ2（留空QQ则仅主人触发）",
  });
  sendersByGroupInput.value = sendersByGroupText;

  const fwdNodeNameInput = h("input", { type: "text", value: cfg.linkForwardNodeName || "", placeholder: "例如：亚托莉" });
  const fwdPromptInput = h("input", { type: "text", value: cfg.linkForwardPromptTemplate || "", placeholder: "例如：$标题" });
  const fwdSummaryInput = h("input", { type: "text", value: cfg.linkForwardSummaryTemplate || "", placeholder: "例如：$UP主 · $图片数" });

  const crossRulesCopy = (cfg.linkCrossForwardRules || []).map((r) => ({ ...r }));
  const crossRulesListEl = el("div", "hub-list");
  function renderCrossRulesList() {
    crossRulesListEl.replaceChildren();
    if (crossRulesCopy.length === 0) {
      crossRulesListEl.append(el("div", "hub-empty", "暂无跨群自动转发规则"));
      return;
    }
    crossRulesCopy.forEach((r, idx) => {
      const desc = [
        `目标群: ${(r.targetGroups || []).join(",")}`,
        r.allowedUsers?.length ? `白名单: ${r.allowedUsers.join(",")}` : "",
        r.blockedUsers?.length ? `黑名单: ${r.blockedUsers.join(",")}` : "",
      ].filter(Boolean).join(" · ");
      const item = el("div", "hub-rule-row");
      item.append(
        h("div", {}, el("strong", "", (r.keywords || []).join(" / ") || r.id), el("div", "hub-card-id", desc)),
        h("button", {
          type: "button",
          class: "hud-btn sm ghost",
          onClick: () => {
            crossRulesCopy.splice(idx, 1);
            renderCrossRulesList();
          },
        }, "删除")
      );
      crossRulesListEl.append(item);
    });
  }
  renderCrossRulesList();

  const cfKwInput = h("input", { type: "text", placeholder: "触发关键词，逗号分隔（如：转群,分享）" });
  const cfTargetsInput = h("input", { type: "text", placeholder: "目标群号，逗号分隔" });
  const cfAllowInput = h("input", { type: "text", placeholder: "用户白名单 QQ（可选）" });
  const cfBlockInput = h("input", { type: "text", placeholder: "用户黑名单 QQ（可选）" });
  const addCrossRuleBtn = h("button", {
    type: "button",
    class: "hud-btn sm",
    onClick: () => {
      const kws = cfKwInput.value.split(/[,，\s]+/).map((s) => s.trim()).filter(Boolean);
      const tgs = parseGroupIdList(cfTargetsInput.value);
      if (kws.length === 0 || tgs.length === 0) {
        showToast("请填写触发关键词和目标群号", "warn");
        return;
      }
      crossRulesCopy.push({
        id: `cf-${Date.now().toString(36)}`,
        name: kws[0],
        enabled: true,
        keywords: kws,
        sourceGroups: [],
        targetGroups: tgs,
        allowedUsers: parseGroupIdList(cfAllowInput.value),
        blockedUsers: parseGroupIdList(cfBlockInput.value),
      });
      cfKwInput.value = "";
      cfTargetsInput.value = "";
      cfAllowInput.value = "";
      cfBlockInput.value = "";
      renderCrossRulesList();
    },
  }, "添加跨群规则");

  let engineVal = cfg.linkTranslationEngine || "google";
  let transModeVal = cfg.linkTranslationDisplayMode || "original_first";

  const aiBaseUrlInput = h("input", {
    type: "text",
    value: cfg.linkTranslationAiBaseUrl || "",
    placeholder: "例如 https://api.deepseek.com/v1 或 https://generativelanguage.googleapis.com/v1beta/openai",
  });
  const aiModelInput = h("input", {
    type: "text",
    value: cfg.linkTranslationAiModel || "",
    placeholder: "例如 deepseek-chat / gemini-2.5-flash / gpt-4o-mini",
  });
  const aiApiKeyInput = h("input", {
    type: "password",
    value: cfg.linkTranslationAiApiKey || "",
    placeholder: cfg.linkTranslationAiApiKey === "***" ? "已保存密钥（留 *** 保持不变）" : "输入 API Key",
  });
  const aiPromptInput = h("textarea", {
    rows: "3",
    placeholder: "留空使用内置社媒高质量 JSON 翻译规范（自动对齐主推与引用推文上下文）",
  });
  aiPromptInput.value = cfg.linkTranslationAiPrompt || "";

  const xAuthTokenInput = h("input", {
    type: "password",
    value: cfg.linkXAuthToken || "",
    placeholder: cfg.linkXAuthToken === "***" ? "已保存（留 *** 保持不变，清空保存即移除）" : "输入 X auth_token（用于年龄限制/NSFW 推文）",
  });
  const xCt0Input = h("input", {
    type: "password",
    value: cfg.linkXCt0 || "",
    placeholder: cfg.linkXCt0 === "***" ? "已保存（留 *** 保持不变，清空保存即移除）" : "输入 X ct0（与 auth_token 成对使用）",
  });
  const biliCookieInput = h("input", {
    type: "password",
    value: cfg.linkBilibiliCookie || "",
    placeholder: cfg.linkBilibiliCookie === "***" ? "已保存（留 *** 保持不变，清空保存即移除）" : "输入 B站 SESSDATA 或完整 Cookie（可选）",
  });
  const pixivCookieInput = h("input", {
    type: "password",
    value: cfg.linkPixivCookie || "",
    placeholder: cfg.linkPixivCookie === "***" ? "已保存（留 *** 保持不变，清空保存即移除）" : "输入 Pixiv PHPSESSID 或完整 Cookie（用于 R-18）",
  });
  const platformAuthBox = h(
    "div",
    { class: "hub-subbox", style: "margin-top:8px;padding:10px 12px;border:1px solid var(--line);border-radius:8px;display:flex;flex-direction:column;gap:8px;" },
    el("div", "hub-card-id", "平台登录态管理（仅存本地并自动脱敏 ***，清空保存即移除）"),
    h(
      "div",
      { class: "hub-field-row" },
      h("div", { class: "hub-field" }, el("label", "", "X / Twitter auth_token"), xAuthTokenInput),
      h("div", { class: "hub-field" }, el("label", "", "X / Twitter ct0"), xCt0Input)
    ),
    h(
      "div",
      { class: "hub-field-row" },
      h("div", { class: "hub-field" }, el("label", "", "Bilibili SESSDATA / Cookie"), biliCookieInput),
      h("div", { class: "hub-field" }, el("label", "", "Pixiv PHPSESSID / Cookie"), pixivCookieInput)
    )
  );

  const aiConfigBox = el("div", "hub-col-stack");
  aiConfigBox.style.display = engineVal === "ai" ? "" : "none";
  aiConfigBox.append(
    h(
      "div",
      { class: "hub-field-row" },
      h("div", { class: "hub-field" }, el("label", "", "AI Base URL (OpenAI 兼容)"), aiBaseUrlInput),
      h("div", { class: "hub-field" }, el("label", "", "AI 模型名称"), aiModelInput)
    ),
    h("div", { class: "hub-field" }, el("label", "", "AI API Key"), aiApiKeyInput),
    h("div", { class: "hub-field" }, el("label", "", "自定义系统提示词（可选）"), aiPromptInput)
  );

  const engineSelect = createSelect({
    value: engineVal,
    options: [
      { value: "google", label: "Google（Chrome 扩展渠道 + Edge 兜底）" },
      { value: "edge", label: "Microsoft Edge 免费翻译" },
      { value: "fxtwitter", label: "FxTwitter（X 官方 Grok 优先）" },
      { value: "ai", label: "AI 模型（JSON 结构化输出）" },
    ],
    ariaLabel: "翻译引擎",
    onChange: (v) => {
      engineVal = v;
      aiConfigBox.style.display = v === "ai" ? "" : "none";
    },
  });

  const transModeSelect = createSelect({
    value: transModeVal,
    options: [
      { value: "original_first", label: "双语：原文在前 / 译文在后" },
      { value: "translated_first", label: "双语：译文在前 / 原文在后" },
      { value: "translated_only", label: "仅显示译文" },
    ],
    ariaLabel: "译文排版顺序",
    onChange: (v) => { transModeVal = v; },
  });

  const saveLinkCfgBtn = h(
    "button",
    {
      type: "button",
      class: "hud-btn sm accent",
      onClick: async () => {
        try {
          const byGroup = {};
          for (const rawLine of perGroupFwdInput.value.split(/\r?\n/)) {
            const line = rawLine.trim();
            if (!line) continue;
            const parts = line.split(/[=:：,\s]+/).filter(Boolean);
            if (parts.length >= 2) {
              const gId = Number(parts[0]);
              const th = Number(parts[1]);
              if (Number.isInteger(gId) && gId > 0 && Number.isInteger(th) && th >= 0) {
                byGroup[String(gId)] = th;
              }
            }
          }
          const sendersByGroup = {};
          for (const rawLine of sendersByGroupInput.value.split(/\r?\n/)) {
            const line = rawLine.trim();
            if (!line) continue;
            const eq = line.indexOf("=");
            if (eq > 0) {
              const gKey = line.slice(0, eq).trim();
              if (/^\d+$/.test(gKey)) {
                sendersByGroup[gKey] = parseGroupIdList(line.slice(eq + 1));
              }
            }
          }
          const nextCfg = {
            ...cfg,
            linkParseEnabled: linkEnabledCb.checked,
            allowOwnerPrivateLinkReply: ownerPrivCb.checked,
            linkSendCardImage: cardImgCb.checked,
            linkAttachOriginalImages: attachOrigCb.checked,
            linkSendVideo: sendVideoCb.checked,
            linkRotateOnReject: rotateRejectCb.checked,
            linkXBrandStyle: brandVal,
            linkForwardThreshold: Math.max(0, Number.parseInt(fwdThresholdInput.value, 10) || 0),
            linkForwardThresholdByGroup: byGroup,
            linkSendersByGroup: sendersByGroup,
            linkForwardNodeName: fwdNodeNameInput.value.trim(),
            linkForwardPromptTemplate: fwdPromptInput.value.trim(),
            linkForwardSummaryTemplate: fwdSummaryInput.value.trim(),
            linkCrossForwardRules: crossRulesCopy,
            linkStartEmoji: startEmojiInput.value.trim(),
            linkDoneEmoji: doneEmojiInput.value.trim(),
            linkFailEmoji: failEmojiInput.value.trim(),
            linkTranslateEnabled: transEnabledCb.checked,
            linkTranslationEngine: engineVal,
            linkTranslationDisplayMode: transModeVal,
            linkTranslationAiBaseUrl: aiBaseUrlInput.value.trim(),
            linkTranslationAiModel: aiModelInput.value.trim(),
            linkTranslationAiApiKey: aiApiKeyInput.value.trim(),
            linkTranslationAiPrompt: aiPromptInput.value.trim(),
            linkXAuthToken: xAuthTokenInput.value.trim(),
            linkXCt0: xCt0Input.value.trim(),
            linkBilibiliCookie: biliCookieInput.value.trim(),
            linkPixivCookie: pixivCookieInput.value.trim(),
          };
          await api.post("/n/sumika-qq-cs/api/config", nextCfg);
          showToast("链接解析与翻译配置已保存并立即生效", "ok");
          await loadQqCs();
        } catch (err) {
          showToast(`保存失败：${err.message}`, "err");
        }
      },
    },
    "保存链接解析配置"
  );

  linkCfgCard.append(
    linkCheckGrid,
    h(
      "div",
      { class: "hub-field-row" },
      h("div", { class: "hub-field" }, el("label", "", "Twitter / X 卡片主题"), brandSelect.el),
      h("div", { class: "hub-field" }, el("label", "", "全局合并转发图数门槛（含卡片）"), fwdThresholdInput)
    ),
    h("div", { class: "hub-field" }, el("label", "", "按群覆盖合并图数（群号=张数）"), perGroupFwdInput),
    h(
      "div",
      { class: "hub-field-row" },
      h("div", { class: "hub-field" }, el("label", "", "收到解析表情 ID"), startEmojiInput),
      h("div", { class: "hub-field" }, el("label", "", "完成表情 ID"), doneEmojiInput),
      h("div", { class: "hub-field" }, el("label", "", "失败表情 ID"), failEmojiInput)
    ),
    h("div", { class: "hub-field" }, el("label", "", "按群限制链接触发人（群号=QQ1,QQ2；主人始终放行）"), sendersByGroupInput),
    h(
      "div",
      { class: "hub-field-row" },
      h("div", { class: "hub-field" }, el("label", "", "合并转发节点名"), fwdNodeNameInput),
      h("div", { class: "hub-field" }, el("label", "", "外显提示模板"), fwdPromptInput),
      h("div", { class: "hub-field" }, el("label", "", "外显摘要模板"), fwdSummaryInput)
    ),
    h(
      "div",
      { class: "hub-field" },
      el("label", "", "链接附带关键词跨群自动转发规则"),
      crossRulesListEl,
      h("div", { class: "hub-field-row" }, cfKwInput, cfTargetsInput),
      h("div", { class: "hub-field-row" }, cfAllowInput, cfBlockInput, addCrossRuleBtn)
    ),
    h(
      "div",
      { class: "hub-field-row" },
      h("div", { class: "hub-field" }, el("label", "", "翻译引擎"), engineSelect.el),
      h("div", { class: "hub-field" }, el("label", "", "译文排版模式"), transModeSelect.el)
    ),
    aiConfigBox,
    platformAuthBox,
    h("div", { class: "hub-actions" }, saveLinkCfgBtn)
  );

  const previewCard = el("div", "hub-card");
  previewCard.append(
    h("div", { class: "hub-card-head" }, h("div", {}, el("h3", "", "链接解析与卡片预览"), el("div", "hub-card-id", "走 SkiaSharp + 当前翻译与主题配置")))
  );
  const urlInput = h("input", {
    type: "text",
    value: state.qqCsCardPreviewUrl,
    placeholder: "输入 B站 / Pixiv / X / BOOTH / 网页链接...",
  });
  let previewThemeVal = "auto";
  const previewThemeSelect = createSelect({
    value: previewThemeVal,
    options: [
      { value: "auto", label: "主题：自动昼夜" },
      { value: "light", label: "主题：浅色" },
      { value: "dark", label: "主题：深色" },
    ],
    ariaLabel: "预览主题",
    onChange: (v) => { previewThemeVal = v; },
  });
  const previewTransCb = h("input", { type: "checkbox", checked: Boolean(cfg.linkTranslateEnabled) });
  const previewBox = el("div", "hub-card-preview");
  if (state.qqCsCardBlobUrl) {
    previewBox.append(h("img", { src: state.qqCsCardBlobUrl, alt: "链接卡片预览" }));
  } else {
    previewBox.append(el("div", "hub-empty", "输入链接点击「生成卡片」即可实时预览 SkiaSharp 渲染效果"));
  }
  const previewBtn = h(
    "button",
    {
      type: "button",
      class: "hud-btn sm accent",
      onClick: async () => {
        const target = urlInput.value.trim();
        if (!target) return;
        state.qqCsCardPreviewUrl = target;
        previewBtn.disabled = true;
        try {
          const resp = await fetch("/n/sumika-qq-cs/api/links/card", {
            method: "POST",
            headers: { "Content-Type": "application/json", "X-Sumika-Client": "hub" },
            body: JSON.stringify({
              url: target,
              theme: previewThemeVal,
              brand: brandVal,
              autoTranslate: previewTransCb.checked,
              translationEngine: engineVal,
              translationMode: transModeVal,
            }),
          });
          if (!resp.ok) {
            const errJson = await resp.json().catch(() => ({}));
            throw new Error(errJson.error || `HTTP ${resp.status}`);
          }
          const blob = await resp.blob();
          if (state.qqCsCardBlobUrl) URL.revokeObjectURL(state.qqCsCardBlobUrl);
          state.qqCsCardBlobUrl = URL.createObjectURL(blob);
          previewBox.replaceChildren(h("img", { src: state.qqCsCardBlobUrl, alt: "链接卡片预览" }));
          showToast("卡片渲染完成", "ok");
        } catch (err) {
          showToast(`卡片渲染失败：${err.message}`, "err");
        } finally {
          previewBtn.disabled = false;
        }
      },
    },
    "生成卡片"
  );
  previewCard.append(
    h("div", { class: "hub-field-row" }, urlInput, previewBtn),
    h("div", { class: "hub-field-row" }, previewThemeSelect.el, mkCheck("预览时实时翻译", previewTransCb)),
    previewBox
  );

  rightCol.append(linkCfgCard, previewCard, cfgCard);
  twoCol.append(histCard, rightCol);
  stageEl.append(twoCol);
}

async function loadAutoSource() {
  const data = await api.get("/api/autosource/config");
  state.autoSource = data.config;
  state.autoResults = data.results || [];
  const qqNode = state.nodes.find((n) => n.id === "sumika-qq");
  if (qqNode && (qqNode.healthy || qqNode.running)) {
    try {
      const qqData = await api.get("/n/sumika-qq/api/ext/config");
      state.qqExtConfig = qqData.config || null;
    } catch {
      state.qqExtConfig = null;
    }
  } else {
    state.qqExtConfig = null;
  }
  if (state.tab === "autosource") renderAutoSourceTab();
}

async function loadBusRecent() {
  const data = await api.get("/api/bus/recent?limit=120");
  state.busEvents = data.events || [];
  if (state.tab === "bus") renderBusTab();
}

async function loadLogs() {
  const q = state.logNodeFilter ? `?nodeId=${encodeURIComponent(state.logNodeFilter)}&limit=300` : "?limit=300";
  const data = await api.get(`/api/nodes/logs${q}`);
  state.logs = data.entries || [];
  if (state.tab === "logs") renderLogsTab();
}

async function refreshAll() {
  try {
    await Promise.all([loadNodes(), loadAutoSource(), loadBusRecent(), loadLogs()]);
    renderStage();
  } catch (err) {
    showToast(`刷新失败：${err.message}`, "err");
  }
}

function connectStreams() {
  const busEs = new EventSource("/api/bus/events");
  busEs.addEventListener("event", (msg) => {
    try {
      const ev = JSON.parse(msg.data);
      state.busEvents.push(ev);
      if (state.busEvents.length > 300) state.busEvents.shift();

      if (ev.topic === "node.state" && ev.payload?.id) {
        const idx = state.nodes.findIndex((n) => n.id === ev.payload.id);
        if (idx >= 0) state.nodes[idx] = ev.payload;
        else state.nodes.push(ev.payload);
        if (state.tab === "nodes") renderNodesTab();
        else updateStatusBar();
      } else if (ev.topic === "autosource.result" && ev.payload) {
        state.autoResults.unshift(ev.payload);
        if (state.autoResults.length > 100) state.autoResults.pop();
        if (state.tab === "autosource") renderAutoSourceTab();
        else if (state.tab === "nodes") renderNodesTab();
        else updateStatusBar();
      } else if (state.tab === "bus") {
        renderBusTab();
      } else {
        updateStatusBar();
      }
    } catch {}
  });

  const logEs = new EventSource("/api/nodes/logs/stream");
  logEs.addEventListener("log", (msg) => {
    try {
      const line = JSON.parse(msg.data);
      state.logs.push(line);
      if (state.logs.length > 600) state.logs.shift();
      if (state.tab === "logs") renderLogsTab();
    } catch {}
  });
}

await refreshAll();
connectStreams();
