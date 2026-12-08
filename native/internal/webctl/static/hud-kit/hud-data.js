/**
 * Viewer HUD Kit v3.0 — Structured Data & Hierarchy Views (hud-data.js)
 *
 * DOM-pooled data views powered by `hud-core.js`: createTreeView, createDataTable,
 * computeJustifiedLayout, computeMasonryLayout, computeGridLayout, createMediaGrid,
 * createLayerStack, and createConsolePanel.
 */

import {
  createVirtualList, createIcon, createSegmentedControl, createSelect,
  attachDragSession, attachMarqueeSelect, attachSmoothScroll, isPaneAnimating,
} from "./hud-kit.js";
import {
  h, el, clamp, patchText, patchStyle,
  observeResize, recyclePool, buildSpatialRowIndex, createSearchIndex,
} from "./hud-core.js";

let _measureCtx = null;
function measureTextPx(text, font = "700 11px sans-serif") {
  if (typeof document === "undefined") return String(text || "").length * 10;
  if (!_measureCtx) _measureCtx = document.createElement("canvas").getContext("2d");
  _measureCtx.font = font;
  return Math.ceil(_measureCtx.measureText(String(text || "")).width);
}

const toggleSet = (set, key) => (set.has(key) ? set.delete(key) : set.add(key));
const btn = (cls, onClick, extra, ...kids) => h("button", { type: "button", class: cls, onClick, ...extra }, ...kids);
const patchTitleText = (node, text) => { const s = String(text ?? ""); if (node._hudTxt !== s) { patchText(node, s); node.title = s; } };
const patchShownText = (node, show, text) => { patchStyle(node, "display", show ? "" : "none"); if (show) patchText(node, text); };

function patchIcon(host, name, opts = 14) {
  const key = name ? `${name}:${typeof opts === "object" ? `${opts.size || 14}:${opts.className || ""}` : opts}` : "";
  if (host._hudIco === key) return;
  host._hudIco = key;
  if (name) host.replaceChildren(createIcon(name, opts)); else host.replaceChildren();
}

function patchFlagBtn(node, active, baseCls, icon, size, title) {
  node.className = active ? `${baseCls} active` : baseCls;
  if (title !== undefined) node.title = title;
  patchIcon(node, icon, size);
}

function onSettledResize(targets, callback) {
  let pending = false;
  const run = (cr) => { if (isPaneAnimating()) { pending = true; return; } pending = false; callback(cr); };
  const onSettled = () => { if (pending) run(); };
  if (typeof window !== "undefined") window.addEventListener("hud-pane-settled", onSettled);
  const unsubs = (Array.isArray(targets) ? targets : [targets]).map((t) => observeResize(t, run));
  return () => {
    if (typeof window !== "undefined") window.removeEventListener("hud-pane-settled", onSettled);
    for (const u of unsubs) u();
  };
}

/* --- 1. Virtualized Outliner / Hierarchy Tree View (createTreeView) --- */

export function createTreeView(opts = {}) {
  const { rowHeight = 24, showEye = true, showLock = true, onSelect = null, onToggleFlag = null } = opts;
  let treeNodes = opts.nodes || [], filterQuery = "", flatRows = [], searchIdx = null;
  const expanded = new Set(opts.expandedIds || []), selected = new Set(opts.selectedIds || []);

  const seedExpand = (list, depth, maxDepth) => {
    if (depth >= maxDepth) return;
    for (const n of list) if (n.children?.length) { expanded.add(n.id); seedExpand(n.children, depth + 1, maxDepth); }
  };
  if (!opts.expandedIds) seedExpand(treeNodes, 0, opts.defaultExpandDepth ?? 2);

  const indexTree = () => {
    const all = [];
    const visit = (list, parent) => {
      for (const node of list) { const rec = { node, parent }; all.push(rec); if (node.children?.length) visit(node.children, rec); }
    };
    visit(treeNodes, null);
    searchIdx = createSearchIndex(all, (r) => r.node.label || "");
  };

  const flatten = () => {
    const out = [], q = filterQuery.trim();
    let keep = null;
    if (q && searchIdx) {
      keep = new Set();
      for (const rec of searchIdx.filter(q)) for (let cur = rec; cur && !keep.has(cur.node); cur = cur.parent) keep.add(cur.node);
    }
    const walk = (list, depth, parentDimmed, ancestorLines) => {
      const visible = keep ? list.filter((n) => keep.has(n)) : list;
      for (let i = 0; i < visible.length; i++) {
        const node = visible[i], isLast = i === visible.length - 1;
        const hasChildren = Boolean(node.children?.length), dimmed = parentDimmed || node.visible === false;
        out.push({ node, depth, hasChildren, dimmed, isLast, ancestorLines });
        if (hasChildren && (q || expanded.has(node.id))) walk(node.children, depth + 1, dimmed, depth === 0 ? [] : [...ancestorLines, !isLast]);
      }
    };
    walk(treeNodes, 0, false, []);
    flatRows = out;
  };

  const initRow = (rowEl) => {
    const st = { node: null, hasChildren: false, kindKey: "file" };
    const guides = el("span", "hud-tree-guides"), name = el("span", "hud-truncate");
    const kindIcon = createIcon("file", { size: 12, className: "hud-tree-icon" });
    const twist = btn("hud-tree-twist", (e) => {
      if (!st.node || !st.hasChildren) return;
      e.stopPropagation(); toggleSet(expanded, st.node.id); rebuild();
    });
    const mkAct = (flag) => btn("hud-tree-act", (e) => {
      e.stopPropagation();
      if (!st.node) return;
      st.node[flag] = flag === "visible" ? st.node.visible === false : !st.node.locked;
      rebuild();
      if (onToggleFlag) onToggleFlag(st.node, flag, st.node[flag]);
    });
    const eye = showEye ? mkAct("visible") : null, lock = showLock ? mkAct("locked") : null;
    rowEl.append(h("div", { class: "hud-tree-main" }, guides, twist, kindIcon, name), h("div", { class: "hud-tree-acts" }, eye, lock));
    rowEl.addEventListener("click", (e) => {
      if (!st.node) return;
      if (e.ctrlKey || e.metaKey) toggleSet(selected, st.node.id); else { selected.clear(); selected.add(st.node.id); }
      vlist.refresh();
      if (onSelect) onSelect(Array.from(selected), st.node);
    });
    return (rowEl._tree = Object.assign(st, { guides, twist, kindIcon, name, eye, lock }));
  };

  const root = el("div", "hud-tree");
  const vlist = createVirtualList({
    items: [], rowHeight, overscan: 5, emptyText: "无匹配节点",
    renderRow: (rowEl, entry) => {
      const { node, depth, hasChildren, dimmed, isLast, ancestorLines } = entry;
      const st = rowEl._tree || initRow(rowEl);
      st.node = node; st.hasChildren = hasChildren;
      rowEl.className = "hud-vlist-row hud-tree-row" + (selected.has(node.id) ? " selected" : "") + (dimmed ? " dimmed" : "");
      patchStyle(st.guides, "display", depth > 0 ? "" : "none");
      if (depth > 0) {
        recyclePool(st.guides, ancestorLines.length + 1, () => el("span", "hud-guide-col"), (g, i) => {
          g.className = i < ancestorLines.length ? (ancestorLines[i] ? "hud-guide-col line" : "hud-guide-col") : `hud-guide-col ${isLast ? "elbow" : "tee"}`;
        });
      }
      st.twist.className = hasChildren ? "hud-tree-twist" : "hud-tree-twist leaf";
      patchIcon(st.twist, hasChildren ? (expanded.has(node.id) ? "chevronDown" : "chevronRight") : "", 11);
      const iconName = node.icon || (hasChildren ? "folder" : "file");
      if (st.kindKey !== iconName) { const next = createIcon(iconName, { size: 12, className: "hud-tree-icon" }); st.kindIcon.replaceWith(next); st.kindIcon = next; st.kindKey = iconName; }
      patchTitleText(st.name, node.label || node.id);
      if (st.eye) { const vis = node.visible !== false; patchFlagBtn(st.eye, !vis, "hud-tree-act", vis ? "eye" : "eyeOff", 12, vis ? "隐藏" : "显示"); }
      if (st.lock) { const lk = Boolean(node.locked); patchFlagBtn(st.lock, lk, "hud-tree-act", lk ? "lock" : "unlock", 12, lk ? "解锁" : "锁定"); }
    },
  });
  root.append(vlist.el);
  const rebuild = () => { flatten(); vlist.setItems(flatRows); };
  indexTree(); rebuild();

  return {
    el: root,
    setNodes(next) { treeNodes = next || []; indexTree(); rebuild(); },
    setFilter(q) { filterQuery = q || ""; rebuild(); },
    getSelectedIds: () => Array.from(selected),
    expandAll() { seedExpand(treeNodes, 0, Infinity); rebuild(); },
    collapseAll() { expanded.clear(); rebuild(); },
    destroy: () => vlist.destroy(),
  };
}

/* --- 2. Virtualized Sortable & Resizable Data Table (createDataTable) --- */

export function createDataTable(opts = {}) {
  const { rowHeight = 28, resizeMode = "fit", allowHeaderEllipsis = false, onSelect = null } = opts;
  const columns = (opts.columns || []).map((c) => {
    const label = String(c.label ?? c.key);
    const headerMin = allowHeaderEllipsis ? 44 : Math.max(58, measureTextPx(label, "700 11px 'Sarasa UI SC', 'Segoe UI', sans-serif") + 38);
    const minWidth = Math.max(Number(c.minWidth ?? 56), headerMin), maxWidth = Number(c.maxWidth ?? 520);
    const initW = clamp(Number(c.width ?? 116), minWidth, maxWidth);
    return { key: c.key, label, width: initW, baseWidth: initW, minWidth, maxWidth, numeric: Boolean(c.numeric), sortable: c.sortable !== false, format: c.format || null };
  });

  let sourceRows = [...(opts.rows || [])], sortedRows = [...sourceRows];
  let sortKey = opts.sortKey || null, sortDir = opts.sortDir || "asc";
  let selectedId = null, containerWidth = 0, justDragged = false, vlistSpacer = null;

  const headTrack = el("div", "hud-table-head-track"), head = h("div", { class: "hud-table-head" }, headTrack);
  const guide = el("div", "hud-table-guide"), root = el("div", "hud-table");
  const sumCol = (k) => columns.reduce((acc, c) => acc + c[k], 0);
  const needsHScroll = () => resizeMode === "scroll" || (containerWidth > 0 && sumCol("minWidth") > containerWidth);

  const fitColumnsToContainer = (targetW) => {
    if (resizeMode !== "fit" || !columns.length || targetW <= 0) return;
    if (targetW <= sumCol("minWidth")) { for (const c of columns) c.width = c.minWidth; return; }
    const curTotal = sumCol("width");
    if (Math.abs(curTotal - targetW) <= 1) return;
    const scale = targetW / Math.max(1, curTotal);
    const next = columns.map((c) => Math.round(clamp(c.width * scale, c.minWidth, c.maxWidth)));
    let diff = targetW - next.reduce((a, b) => a + b, 0);
    for (let pass = 0; pass < 3 && diff !== 0; pass++) {
      for (let i = columns.length - 1; i >= 0 && diff !== 0; i--) {
        const c = columns[i], room = diff > 0 ? c.maxWidth - next[i] : next[i] - c.minWidth;
        if (room > 0) { const step = Math.min(room, Math.abs(diff)); next[i] += diff > 0 ? step : -step; diff += diff > 0 ? -step : step; }
      }
    }
    for (let i = 0; i < columns.length; i++) columns[i].width = next[i];
  };

  const applyFitResize = (idx, startW, rawDx) => {
    for (let i = 0; i < columns.length; i++) columns[i].width = startW[i];
    if (!rawDx) return;
    const grow = rawDx > 0, sgn = grow ? 1 : -1;
    const room = (j, up) => (up ? columns[j].maxWidth - startW[j] : startW[j] - columns[j].minWidth);
    let avail = 0;
    for (let j = idx + 1; j < columns.length; j++) avail += room(j, !grow);
    let rem = Math.max(0, Math.round(Math.min(Math.abs(rawDx), room(idx, grow), avail)));
    columns[idx].width = startW[idx] + sgn * rem;
    for (let j = idx + 1; j < columns.length && rem > 0; j++) { const step = Math.min(room(j, !grow), rem); columns[j].width = startW[j] - sgn * step; rem -= step; }
  };

  const applySort = () => {
    if (!sortKey) { sortedRows = [...sourceRows]; return; }
    const col = columns.find((c) => c.key === sortKey), mult = sortDir === "asc" ? 1 : -1;
    sortedRows = [...sourceRows].sort((a, b) => {
      const av = a[sortKey], bv = b[sortKey];
      return (col?.numeric || (typeof av === "number" && typeof bv === "number") ? Number(av) - Number(bv) : String(av ?? "").localeCompare(String(bv ?? ""), "zh-CN")) * mult;
    });
  };

  const syncDomWidths = () => {
    const hScroll = needsHScroll(), total = sumCol("width");
    patchStyle(headTrack, "width", hScroll ? `${total}px` : "100%");
    for (let i = 0; i < columns.length && i < thSlots.length; i++) patchStyle(thSlots[i].el, "width", `${columns[i].width}px`);
    if (!vlist?.el) return;
    patchStyle(vlist.el, "overflowX", hScroll ? "auto" : "hidden");
    if (!hScroll && vlist.el.scrollLeft !== 0) { vlist.el.scrollLeft = 0; patchStyle(headTrack, "transform", ""); }
    if (!vlistSpacer) vlistSpacer = vlist.el.querySelector(".hud-vlist-spacer");
    if (vlistSpacer) patchStyle(vlistSpacer, "minWidth", hScroll ? `${total}px` : "");
    vlist.refresh();
  };

  const autoFitColumn = (idx) => {
    const col = columns[idx], font = col.numeric ? "400 11.5px 'Sarasa Mono SC', monospace" : "400 11.5px 'Sarasa UI SC', sans-serif";
    let ideal = col.minWidth;
    for (let r = 0, lim = Math.min(sortedRows.length, 60); r < lim; r++) {
      const row = sortedRows[r], text = col.format ? col.format(row[col.key], row) : String(row[col.key] ?? "");
      ideal = Math.max(ideal, measureTextPx(text, font) + 22);
    }
    ideal = Math.round(clamp(ideal, col.minWidth, col.maxWidth));
    if (resizeMode === "fit" && containerWidth > sumCol("minWidth")) { const snap = columns.map((c) => c.width); applyFitResize(idx, snap, ideal - snap[idx]); }
    else col.width = ideal;
    syncDomWidths();
  };

  const thSlots = columns.map((col, idx) => {
    const txt = el("span", "hud-truncate", col.label);
    const th = h("div", {
      class: "hud-th" + (col.numeric ? " num" : ""), style: { width: `${col.width}px` },
      onClick: col.sortable ? (e) => {
        if (justDragged || e.target.classList.contains("hud-th-resizer")) return;
        if (sortKey === col.key) sortDir = sortDir === "asc" ? "desc" : "asc";
        else { sortKey = col.key; sortDir = col.numeric ? "desc" : "asc"; }
        applySort(); syncHeadSort(); vlist.setItems(sortedRows);
      } : null,
    }, txt);
    if (idx < columns.length - 1 || resizeMode === "scroll") {
      const rz = h("div", { class: "hud-th-resizer", title: "拖动调整列宽 · 双击自动适配内容宽度", onDblClick: (e) => { e.stopPropagation(); autoFitColumn(idx); } });
      let startW = [];
      const finish = () => { root.classList.remove("is-resizing"); setTimeout(() => { justDragged = false; }, 0); };
      attachDragSession(rz, {
        mode: "resize-x",
        onStart() {
          startW = columns.map((c) => c.width); root.classList.add("is-resizing");
          const rr = root.getBoundingClientRect(), rzr = rz.getBoundingClientRect();
          guide.style.left = `${Math.round(rzr.left + rzr.width * 0.5 - rr.left)}px`;
        },
        onMove(ctx) {
          justDragged = true;
          if (resizeMode === "fit" && containerWidth >= sumCol("minWidth")) applyFitResize(idx, startW, ctx.dx);
          else col.width = Math.round(clamp(startW[idx] + ctx.dx, col.minWidth, col.maxWidth));
          syncDomWidths();
          guide.style.left = `${Math.round(th.getBoundingClientRect().right - root.getBoundingClientRect().left)}px`;
        },
        onEnd: finish,
        onCancel() { for (let i = 0; i < columns.length; i++) columns[i].width = startW[i]; syncDomWidths(); finish(); },
      });
      th.append(rz);
    }
    headTrack.append(th);
    return { el: th, col, txt, sortSvg: null, sortKey: "" };
  });

  const syncHeadSort = () => {
    patchStyle(headTrack, "width", needsHScroll() || !containerWidth ? `${sumCol("width")}px` : "100%");
    for (const s of thSlots) {
      const iconName = sortKey === s.col.key ? (sortDir === "asc" ? "sortUp" : "sortDown") : "";
      if (s.sortKey === iconName) continue;
      s.sortKey = iconName;
      if (s.sortSvg) { s.sortSvg.remove(); s.sortSvg = null; }
      if (iconName) { s.sortSvg = createIcon(iconName, 11); s.txt.after(s.sortSvg); }
    }
  };

  const vlist = createVirtualList({
    items: [], rowHeight, overscan: 5, emptyText: "暂无数据",
    renderRow: (rowEl, row, idx) => {
      const rid = row.id ?? idx;
      rowEl.className = "hud-vlist-row hud-tr" + ((idx & 1) ? " is-even" : "") + (rid === selectedId ? " selected" : "");
      patchStyle(rowEl, "width", needsHScroll() ? `${sumCol("width")}px` : "");
      recyclePool(rowEl, columns.length, (c) => el("div", "hud-td" + (columns[c].numeric ? " num" : "")), (td, c) => {
        const col = columns[c];
        patchStyle(td, "width", `${col.width}px`);
        patchTitleText(td, col.format ? col.format(row[col.key], row) : row[col.key]);
      });
      rowEl._row = row; rowEl._rid = rid;
      if (!rowEl._boundClick) {
        rowEl._boundClick = true;
        rowEl.addEventListener("click", () => { selectedId = rowEl._rid; vlist.refresh(); if (onSelect) onSelect(rowEl._row, rowEl._rid); });
      }
    },
  });

  patchStyle(vlist.el, "overflowX", "hidden");
  vlist.el.addEventListener("scroll", () => patchStyle(headTrack, "transform", vlist.el.scrollLeft ? `translate3d(${-vlist.el.scrollLeft}px, 0, 0)` : ""), { passive: true });
  root.append(head, vlist.el, guide);

  const handleResize = () => {
    const innerW = Math.max(0, Math.floor(vlist.el.clientWidth || (root.clientWidth - 6)));
    if (innerW <= 0 || innerW === containerWidth) return;
    containerWidth = innerW;
    if (resizeMode === "fit") { fitColumnsToContainer(containerWidth); syncDomWidths(); }
  };
  const unResize = onSettledResize([root, vlist.el], handleResize);
  applySort(); syncHeadSort(); vlist.setItems(sortedRows);
  if (typeof requestAnimationFrame === "function") requestAnimationFrame(handleResize);

  return {
    el: root, autoFitColumn,
    setRows(next) { sourceRows = [...(next || [])]; applySort(); vlist.setItems(sortedRows); },
    getColumnWidths: () => columns.map((c) => ({ key: c.key, width: c.width, minWidth: c.minWidth, maxWidth: c.maxWidth })),
    getStats: () => vlist.getStats(),
    destroy() { unResize(); vlist.destroy(); },
  };
}

/* --- 3. Eagle-Style Layout Solvers & Virtualized Media Grid (createMediaGrid) --- */

function itemAspect(item, fallback = 1) {
  if (typeof item.aspect === "number" && item.aspect > 0.05) return clamp(item.aspect, 0.25, 4.5);
  return item.width > 0 && item.height > 0 ? clamp(item.width / item.height, 0.25, 4.5) : fallback;
}

function gridCols(containerWidth, targetWidth, gap, padding) {
  const usableW = Math.max(80, containerWidth - padding * 2);
  const cols = Math.max(1, Math.floor((usableW + gap) / (targetWidth + gap)));
  return { cols, colW: Math.floor((usableW - gap * (cols - 1)) / cols) };
}

function withSpatial(rects, totalHeight, extra) {
  const { queryRange, queryBox } = buildSpatialRowIndex(rects, totalHeight);
  return { rects, totalHeight, ...extra, queryRange, queryBox };
}

export function computeJustifiedLayout(items, containerWidth, opts = {}) {
  const { targetHeight = 116, gap = 8, padding = 8, maxRowScale = 1.6 } = opts;
  const usableW = Math.max(80, containerWidth - padding * 2), rects = new Array(items.length);
  let y = padding, rowStart = 0, aspectSum = 0;
  const flushRow = (start, end, isLast) => {
    const count = end - start;
    if (count <= 0) return;
    let rowH = (usableW - gap * (count - 1)) / Math.max(0.01, aspectSum);
    rowH = Math.max(44, Math.round(isLast ? Math.min(targetHeight, rowH) : Math.min(rowH, targetHeight * maxRowScale)));
    for (let i = start, x = padding; i < end; i++) {
      let w = Math.round(rowH * itemAspect(items[i], 1));
      if (!isLast && i === end - 1) w = Math.max(32, padding + usableW - x);
      rects[i] = { index: i, x, y, w, h: rowH };
      x += w + gap;
    }
    y += rowH + gap;
  };
  for (let i = 0; i < items.length; i++) {
    aspectSum += itemAspect(items[i], 1);
    if (aspectSum * targetHeight + gap * (i - rowStart) >= usableW) { flushRow(rowStart, i + 1, false); rowStart = i + 1; aspectSum = 0; }
  }
  if (rowStart < items.length) flushRow(rowStart, items.length, true);
  return withSpatial(rects, Math.max(padding * 2, y - gap + padding));
}

export function computeMasonryLayout(items, containerWidth, opts = {}) {
  const { targetWidth = 128, gap = 8, padding = 8 } = opts;
  const { cols, colW } = gridCols(containerWidth, targetWidth, gap, padding);
  const colY = new Float64Array(cols).fill(padding), rects = new Array(items.length);
  for (let i = 0; i < items.length; i++) {
    let minCol = 0;
    for (let c = 1; c < cols; c++) if (colY[c] < colY[minCol]) minCol = c;
    const hPx = Math.max(40, Math.round(colW / itemAspect(items[i], 1))), y = colY[minCol];
    rects[i] = { index: i, x: padding + minCol * (colW + gap), y, w: colW, h: hPx };
    colY[minCol] = y + hPx + gap;
  }
  let totalHeight = padding * 2;
  for (let c = 0; c < cols; c++) totalHeight = Math.max(totalHeight, colY[c] - gap + padding);
  return withSpatial(rects, totalHeight, { columns: cols });
}

export function computeGridLayout(items, containerWidth, opts = {}) {
  const { targetWidth = 120, tileAspect = 1, gap = 8, padding = 8 } = opts;
  const { cols, colW } = gridCols(containerWidth, targetWidth, gap, padding);
  const tileH = Math.max(44, Math.round(colW / tileAspect)), rects = new Array(items.length);
  for (let i = 0; i < items.length; i++) {
    rects[i] = { index: i, x: padding + (i % cols) * (colW + gap), y: padding + Math.floor(i / cols) * (tileH + gap), w: colW, h: tileH };
  }
  const rows = Math.ceil(items.length / cols);
  return withSpatial(rects, rows > 0 ? padding * 2 + rows * tileH + (rows - 1) * gap : padding * 2, { columns: cols });
}

const MGRID_MODES = [
  { id: "justified", icon: "justified", label: "等高行", title: "同行等高自适应铺满（Eagle / Google Photos 风格）" },
  { id: "masonry", icon: "masonry", label: "瀑布流", title: "自适应高度最短列瀑布流（Eagle / Pinterest 风格）" },
  { id: "grid", icon: "grid", label: "网格", title: "统一宽高比资产网格" },
];

export function createMediaGrid(opts = {}) {
  const {
    layout: initLayout = "justified", targetSize: initSize = 108, minSize = 64, maxSize = 200,
    gap = 8, padding = 8, tileAspect = 1.25, overscanPx = 260, showToolbar = true,
    smoothScroll = true, renderItem = null, onSelect = null, onOpen = null, openOn = "dblclick", onRecycle = null,
  } = opts;

  let items = [...(opts.items || [])], layoutMode = initLayout, targetSize = initSize, viewW = 0, lastClickedIdx = -1;
  let layoutResult = { rects: [], totalHeight: 0 }, selectedIds = new Set();
  const root = el("div", "hud-mgrid"), canvas = el("div", "hud-mgrid-canvas");
  const viewport = h("div", { class: "hud-mgrid-viewport hud-scroll", tabIndex: 0 }, canvas);

  let statsEl = null, modeSeg = null, scaleInp = null;
  const syncScale = () => {
    if (!scaleInp) return;
    scaleInp.value = String(targetSize);
    scaleInp.style.setProperty("--hud-pct", `${(((targetSize - minSize) / Math.max(1, maxSize - minSize)) * 100).toFixed(1)}%`);
  };

  if (showToolbar) {
    modeSeg = createSegmentedControl({ value: layoutMode, items: MGRID_MODES, onChange: (m) => { layoutMode = m; triggerMorphRelayout(); } });
    scaleInp = h("input", {
      type: "range", class: "hud-mgrid-scale", min: String(minSize), max: String(maxSize), step: "4",
      value: String(targetSize), title: "调节缩略图缩放密度", onInput: () => { targetSize = Number(scaleInp.value); syncScale(); relayout(); },
    });
    syncScale();
    statsEl = el("span", "hud-num hud-ramp-pos", "0 项");
    root.append(h("div", { class: "hud-mgrid-toolbar" }, h("div", { class: "hud-mgrid-tools-left" }, modeSeg.el), h("div", { class: "hud-mgrid-tools-right" }, scaleInp, statsEl)));
  }
  root.append(viewport);

  const activeTiles = new Map(), freePool = [], visibleIdxBuf = [], visibleSet = new Set();
  const emitSelect = () => { if (onSelect) onSelect(Array.from(selectedIds), items.filter((it, idx) => selectedIds.has(it.id ?? idx))); };
  const syncSelectionClasses = () => { for (const [idx, tile] of activeTiles.entries()) tile.classList.toggle("selected", selectedIds.has(items[idx]?.id ?? idx)); };
  const resetActiveTiles = () => { for (const tile of activeTiles.values()) { if (tile._boundId !== null && onRecycle) onRecycle(tile._media, tile); tile._boundId = null; } };

  const getTile = () => {
    if (freePool.length) return freePool.pop();
    const media = el("div", "hud-mgrid-media"), badge = el("span", "hud-mgrid-badge"), cap = el("div", "hud-mgrid-cap");
    const openBtn = onOpen ? btn("hud-mgrid-open-btn", (e) => { e.stopPropagation(); onOpen(tile._item, tile._idx, tile); }, { title: "展开查看", "aria-label": "展开查看" }, createIcon("expand", 12)) : null;
    const tile = h("div", {
      class: "hud-mgrid-tile",
      onClick: (e) => {
        e.stopPropagation();
        const idx = tile._idx, item = tile._item, id = item.id ?? idx, hasMod = e.shiftKey || e.ctrlKey || e.metaKey;
        if (e.shiftKey && lastClickedIdx >= 0) {
          for (let k = Math.min(lastClickedIdx, idx), hi = Math.max(lastClickedIdx, idx); k <= hi; k++) selectedIds.add(items[k].id ?? k);
        } else if (e.ctrlKey || e.metaKey) { toggleSet(selectedIds, id); lastClickedIdx = idx; }
        else { selectedIds = new Set([id]); lastClickedIdx = idx; }
        syncSelectionClasses(); emitSelect();
        if (onOpen && openOn === "click" && !hasMod) onOpen(item, idx, tile);
      },
      onDblClick: onOpen ? (e) => { e.stopPropagation(); onOpen(tile._item, tile._idx, tile); } : null,
    }, media, badge, openBtn, cap);
    return Object.assign(tile, { _media: media, _badge: badge, _cap: cap, _boundId: null });
  };

  const bindTileContent = (tile, idx, rect) => {
    const item = items[idx], id = item.id ?? idx;
    tile._idx = idx; tile._item = item; tile.dataset.idx = String(idx);
    patchStyle(tile, "transform", `translate3d(${rect.x}px, ${rect.y}px, 0)`);
    patchStyle(tile, "width", `${rect.w}px`); patchStyle(tile, "height", `${rect.h}px`);
    tile.classList.toggle("selected", selectedIds.has(id));
    if (tile._boundId !== id) {
      if (tile._boundId !== null && onRecycle) onRecycle(tile._media, tile);
      tile._boundId = id;
      patchShownText(tile._badge, Boolean(item.badge), item.badge);
      patchText(tile._cap, item.title || String(id));
      if (renderItem) renderItem(tile._media, item, rect, idx); else patchStyle(tile._media, "background", item.color || "var(--hud-bg-2)");
    }
  };

  const renderVisible = () => {
    const rects = layoutResult.rects, scrollTop = viewport.scrollTop;
    const minY = scrollTop - overscanPx, maxY = scrollTop + (viewport.clientHeight || 320) + overscanPx;
    visibleSet.clear();
    if (layoutResult.queryRange && rects.length) {
      layoutResult.queryRange(minY, maxY, visibleIdxBuf);
      for (let i = 0; i < visibleIdxBuf.length; i++) visibleSet.add(visibleIdxBuf[i]);
    }
    for (const [idx, tile] of activeTiles.entries()) {
      if (!visibleSet.has(idx)) {
        if (onRecycle) onRecycle(tile._media, tile);
        tile.remove(); tile._boundId = null; freePool.push(tile); activeTiles.delete(idx);
      }
    }
    const isMorphing = root.classList.contains("is-morphing");
    for (const idx of visibleSet) {
      let tile = activeTiles.get(idx), isFresh = !tile;
      if (isFresh) { tile = getTile(); activeTiles.set(idx, tile); canvas.append(tile); }
      bindTileContent(tile, idx, rects[idx]);
      if (isFresh && isMorphing) { tile.classList.add("is-entering"); tile.addEventListener("animationend", () => tile.classList.remove("is-entering"), { once: true }); }
    }
    if (statsEl) patchText(statsEl, `${items.length} 项 · DOM ${activeTiles.size}`);
  };

  const relayout = () => {
    const w = viewW || viewport.clientWidth || 360;
    layoutResult = layoutMode === "masonry" ? computeMasonryLayout(items, w, { targetWidth: targetSize, gap, padding })
      : layoutMode === "grid" ? computeGridLayout(items, w, { targetWidth: targetSize, tileAspect, gap, padding })
        : computeJustifiedLayout(items, w, { targetHeight: targetSize, gap, padding });
    patchStyle(canvas, "height", `${Math.ceil(layoutResult.totalHeight)}px`);
    renderVisible();
  };

  const smoothHandle = smoothScroll ? attachSmoothScroll(viewport) : null;
  let rafPending = false, morphTimer = 0, morphStartRaf = 0, resizeRaf = 0;
  viewport.addEventListener("scroll", () => { if (!rafPending) { rafPending = true; requestAnimationFrame(() => { rafPending = false; renderVisible(); }); } }, { passive: true });
  attachMarqueeSelect(viewport, {
    onChange(box, ev) {
      const vr = viewport.getBoundingClientRect();
      const bx1 = box.left - vr.left, by1 = box.top - vr.top + viewport.scrollTop, bx2 = box.right - vr.left, by2 = box.bottom - vr.top + viewport.scrollTop;
      const next = (ev.ctrlKey || ev.metaKey || ev.shiftKey) ? new Set(selectedIds) : new Set();
      if (layoutResult.queryBox) for (const idx of layoutResult.queryBox(bx1, by1, bx2, by2)) next.add(items[idx].id ?? idx);
      selectedIds = next; syncSelectionClasses();
    },
    onEnd: emitSelect,
  });
  viewport.addEventListener("click", (e) => { if (e.target === viewport || e.target === canvas) { selectedIds.clear(); syncSelectionClasses(); emitSelect(); } });

  const triggerMorphRelayout = () => {
    if (morphTimer) { clearTimeout(morphTimer); morphTimer = 0; }
    if (morphStartRaf) { cancelAnimationFrame(morphStartRaf); morphStartRaf = 0; }
    // Flush .is-morphing transition rules ONCE before updating tile geometry
    root.classList.add("is-morphing"); void canvas.offsetWidth;
    relayout();
    morphStartRaf = requestAnimationFrame(() => { morphStartRaf = 0; morphTimer = setTimeout(() => { root.classList.remove("is-morphing"); morphTimer = 0; }, 400); });
  };
  const scheduleRelayout = () => { if (!resizeRaf) resizeRaf = requestAnimationFrame(() => { resizeRaf = 0; relayout(); }); };
  const unResize = onSettledResize(viewport, (cr) => {
    const w = cr ? cr.width : viewport.clientWidth;
    if (w > 0 && Math.abs(w - viewW) >= 1) { viewW = Math.floor(w); root.classList.remove("is-morphing"); scheduleRelayout(); }
  });
  if (typeof requestAnimationFrame === "function") requestAnimationFrame(() => { if (viewport.clientWidth > 0) viewW = viewport.clientWidth; relayout(); });

  const onViewportKeyDown = (e) => {
    if (onOpen && (e.key === " " || e.key === "Enter") && lastClickedIdx >= 0 && items[lastClickedIdx]) {
      e.preventDefault(); onOpen(items[lastClickedIdx], lastClickedIdx, activeTiles.get(lastClickedIdx) || null);
    }
  };
  viewport.addEventListener("keydown", onViewportKeyDown);

  return {
    el: root, getLayout: () => layoutMode, getTileEl: (idx) => activeTiles.get(idx) || null,
    getStats: () => ({ total: items.length, domNodes: activeTiles.size, layout: layoutMode }),
    setItems(next) { items = [...(next || [])]; selectedIds.clear(); resetActiveTiles(); relayout(); },
    refresh() { resetActiveTiles(); renderVisible(); },
    setLayout(mode) { layoutMode = mode; if (modeSeg) modeSeg.setValue(mode); triggerMorphRelayout(); },
    setTargetSize(px) { targetSize = clamp(Number(px) || initSize, minSize, maxSize); syncScale(); relayout(); },
    scrollToIndex(idx) {
      const r = layoutResult.rects[idx];
      if (!r) return;
      const top = viewport.scrollTop, vh = viewport.clientHeight || 300;
      if (r.y < top + 8) viewport.scrollTop = Math.max(0, r.y - 8);
      else if (r.y + r.h > top + vh - 8) viewport.scrollTop = Math.max(0, r.y + r.h - vh + 8);
      renderVisible();
    },
    destroy() {
      if (morphTimer) clearTimeout(morphTimer); if (morphStartRaf) cancelAnimationFrame(morphStartRaf); if (resizeRaf) cancelAnimationFrame(resizeRaf);
      unResize(); if (smoothHandle) smoothHandle.destroy();
      viewport.removeEventListener("keydown", onViewportKeyDown); activeTiles.clear(); freePool.length = 0;
    },
  };
}

/* --- 4. Draggable Layer Stack (createLayerStack) --- */

const LAYER_BLENDS = ["normal", "add", "multiply", "screen", "overlay"].map((v) => ({ value: v, label: v[0].toUpperCase() + v.slice(1) }));
const LAYER_PALETTE = ["#38bdf8", "#a78bfa", "#34d399", "#fbbf24", "#f472b6"];
const LAYER_DEFAULTS = [
  { id: "l1", name: "Outline Pass", color: "#f472b6", blend: "normal", opacity: 1, visible: true, locked: false },
  { id: "l2", name: "Rim Glow FX", color: "#38bdf8", blend: "add", opacity: 0.72, visible: true, locked: false },
  { id: "l3", name: "AO Multiply", color: "#818cf8", blend: "multiply", opacity: 0.55, visible: true, locked: false },
  { id: "l4", name: "Base Albedo", color: "#34d399", blend: "normal", opacity: 1, visible: true, locked: true },
];

export function createLayerStack(opts = {}) {
  const { title = "Layer Stack", layers: initLayers = LAYER_DEFAULTS, onChange = null, onSelect = null } = opts;
  let layers = initLayers.map((l, i) => ({
    id: l.id ?? `layer-${i + 1}`, name: l.name ?? `Layer ${i + 1}`, color: l.color || "#38bdf8",
    blend: l.blend || "normal", opacity: clamp(Number(l.opacity ?? 1), 0, 1), visible: l.visible !== false, locked: Boolean(l.locked),
  }));
  let activeId = layers[0]?.id ?? null, dragFromIdx = -1;
  const emit = () => { if (onChange) onChange(layers.map((l) => ({ ...l }))); };

  const addBtn = btn("hud-btn sm", () => {
    const next = { id: `layer-${Date.now().toString(36)}`, name: `Layer ${layers.length + 1}`, color: LAYER_PALETTE[layers.length % LAYER_PALETTE.length], blend: "normal", opacity: 1, visible: true, locked: false };
    layers.unshift(next); activeId = next.id; render(); emit();
  }, null, createIcon("plus", 11), el("span", "", "图层"));
  const listEl = el("div", "hud-layers-list");
  const root = h("div", { class: "hud-layers" }, h("div", { class: "hud-fx-head" }, el("span", "hud-fx-title", title), addBtn), listEl);

  const createRow = () => {
    const slot = { layer: null, idx: -1 };
    const swatch = el("span", "hud-layer-swatch"), nameEl = el("span", "hud-layer-name hud-truncate");
    const blendSel = createSelect({ options: LAYER_BLENDS, value: "normal", onChange(v) { if (slot.layer) { slot.layer.blend = v; emit(); } } });
    blendSel.addEventListener("click", (e) => e.stopPropagation());
    const opChip = h("span", { class: "hud-layer-op", title: "左右拖动调节图层不透明度" });
    let op0 = 1;
    attachDragSession(opChip, {
      mode: "ew-resize",
      onStart() { op0 = slot.layer ? slot.layer.opacity : 1; },
      onMove(c, ev) { if (!slot.layer) return; slot.layer.opacity = clamp(op0 + (c.dx / 85) * (ev.shiftKey ? 0.2 : 1), 0, 1); patchText(opChip, `${Math.round(slot.layer.opacity * 100)}%`); emit(); },
      onCancel() { if (!slot.layer) return; slot.layer.opacity = op0; patchText(opChip, `${Math.round(slot.layer.opacity * 100)}%`); },
    });
    const actCls = "hud-btn ghost sm icon-only hud-layer-act";
    const mkFlagBtn = (flag) => btn(actCls, (e) => { e.stopPropagation(); if (!slot.layer) return; slot.layer[flag] = !slot.layer[flag]; render(); emit(); });
    const visBtn = mkFlagBtn("visible"), lockBtn = mkFlagBtn("locked");
    const delBtn = btn(actCls, (e) => {
      e.stopPropagation();
      if (!slot.layer || layers.length <= 1 || slot.layer.locked) return;
      const removedId = slot.layer.id; layers.splice(slot.idx, 1);
      if (activeId === removedId) activeId = layers[0]?.id ?? null;
      render(); emit();
    }, null, createIcon("close", 11));
    const row = h("div", {
      class: "hud-layer-row", draggable: "true",
      onDragStart: (e) => { dragFromIdx = slot.idx; row.classList.add("is-dragging"); e.dataTransfer?.setData("text/plain", String(slot.idx)); },
      onDragEnd: () => { dragFromIdx = -1; for (const s of listEl._hudPool || []) s.el.classList.remove("is-dragging", "is-drop-over"); },
      onDragOver: (e) => { e.preventDefault(); if (dragFromIdx >= 0 && dragFromIdx !== slot.idx) row.classList.add("is-drop-over"); },
      onDragLeave: () => row.classList.remove("is-drop-over"),
      onDrop: (e) => {
        e.preventDefault(); row.classList.remove("is-drop-over");
        if (dragFromIdx < 0 || dragFromIdx === slot.idx) return;
        layers.splice(slot.idx, 0, layers.splice(dragFromIdx, 1)[0]); dragFromIdx = -1; render(); emit();
      },
      onClick: () => {
        if (!slot.layer || activeId === slot.layer.id) return;
        activeId = slot.layer.id;
        for (let i = 0, pool = listEl._hudPool || []; i < layers.length; i++) pool[i]?.el.classList.toggle("is-active", layers[i].id === activeId);
        if (onSelect) onSelect({ ...slot.layer });
      },
    }, swatch, nameEl, blendSel, opChip, visBtn, lockBtn, delBtn);
    return Object.assign(slot, { el: row, swatch, nameEl, blendSel, opChip, visBtn, lockBtn, delBtn });
  };

  const render = () => {
    recyclePool(listEl, layers.length, createRow, (slot, idx) => {
      const layer = layers[idx];
      slot.layer = layer; slot.idx = idx; slot.el.dataset.idx = String(idx);
      slot.el.className = "hud-layer-row" + (layer.id === activeId ? " is-active" : "") + (!layer.visible ? " is-hidden" : "");
      patchStyle(slot.swatch, "background", layer.color);
      patchTitleText(slot.nameEl, layer.name);
      if (slot.blendSel.value !== layer.blend) slot.blendSel.value = layer.blend;
      patchText(slot.opChip, `${Math.round(layer.opacity * 100)}%`);
      patchIcon(slot.visBtn, layer.visible ? "eye" : "eyeOff", 12);
      patchFlagBtn(slot.lockBtn, layer.locked, "hud-btn ghost sm icon-only hud-layer-act", layer.locked ? "lock" : "unlock", 12);
      slot.delBtn.disabled = layers.length <= 1 || layer.locked;
    });
  };
  render();
  return { el: root, getLayers: () => layers.map((l) => ({ ...l })), setLayers(next) { layers = [...next]; render(); }, destroy() {} };
}

/* --- 5. Structured Diagnostic Console Panel (createConsolePanel) --- */

export function createConsolePanel(opts = {}) {
  const { logs: initLogs = [], maxEntries = 300, height = 200 } = opts;
  let entries = [], levelFilter = "all", query = "", searchIdx = null, searchDirty = true;

  const filterPills = [];
  const [cntAll, cntInfo, cntWarn, cntErr] = [["all", "All"], ["info", "Info"], ["warn", "Warn"], ["error", "Err"]].map(([id, label]) => {
    const cnt = el("span", "hud-console-cnt", "0");
    filterPills.push(btn("hud-console-pill" + (id === "all" ? " is-active" : ""), () => {
      levelFilter = id; for (const p of filterPills) p.classList.toggle("is-active", p.dataset.lv === id); render();
    }, { dataset: { lv: id } }, el("span", "", label), cnt));
    return cnt;
  });

  const searchInp = h("input", { type: "search", class: "hud-console-search", placeholder: "过滤日志…", onInput: () => { query = searchInp.value.trim(); render(); } });
  const clear = () => { entries = []; searchDirty = true; render(); };
  const clearBtn = btn("hud-btn sm icon-only", clear, { title: "清空日志" }, createIcon("trash", 12));
  const emptyEl = el("div", "hud-console-empty", "无匹配日志记录");
  const listEl = h("div", { class: "hud-console-list hud-selectable", style: { height: `${height}px` } }, emptyEl);
  const smoothHandle = attachSmoothScroll(listEl);
  const root = h("div", { class: "hud-console" }, h("div", { class: "hud-console-bar" }, h("div", { class: "hud-console-filters" }, filterPills), searchInp, clearBtn), listEl);

  const fmtTime = (ts) => {
    const d = ts instanceof Date ? ts : new Date(ts || Date.now()), p = (n) => String(n).padStart(2, "0");
    return `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
  };

  const createRow = () => {
    const slot = { entry: null };
    const ts = el("span", "hud-console-ts"), tag = el("span", "hud-console-tag");
    const src = el("span", "hud-console-src"), msg = el("span", "hud-console-msg"), pre = el("pre", "hud-console-pre");
    const expBtn = btn("hud-console-exp", () => {
      const e = slot.entry;
      if (!e) return;
      e.expanded = !e.expanded;
      patchText(expBtn, e.expanded ? "收起" : "详情");
      patchStyle(pre, "display", e.expanded && e.detailStr ? "" : "none");
    });
    const cpBtn = btn("hud-console-copy", () => {
      const e = slot.entry;
      if (!e) return;
      const text = `[${e.time}] [${e.level.toUpperCase()}] ${e.source ? `(${e.source}) ` : ""}${e.message}${e.detailStr ? `\n${e.detailStr}` : ""}`;
      navigator.clipboard?.writeText?.(text).catch(() => {});
    }, { title: "复制此条日志" }, createIcon("copy", 11));
    const item = h("div", { class: "hud-console-row" }, h("div", { class: "hud-console-row-head" }, ts, tag, src, msg, expBtn, cpBtn), pre);
    return Object.assign(slot, { el: item, ts, tag, src, msg, expBtn, pre });
  };

  const render = () => {
    let nInfo = 0, nWarn = 0, nErr = 0;
    for (const e of entries) { if (e.level === "error") nErr++; else if (e.level === "warn") nWarn++; else nInfo++; }
    patchText(cntAll, entries.length); patchText(cntInfo, nInfo); patchText(cntWarn, nWarn); patchText(cntErr, nErr);
    const pred = levelFilter === "all" ? null : (e) => e.level === levelFilter;
    let filtered;
    if (query) {
      if (searchDirty || !searchIdx) { searchIdx = createSearchIndex(entries, (e) => `${e.message}\0${e.source}\0${e.detailStr}`); searchDirty = false; }
      filtered = searchIdx.filter(query, pred);
    } else filtered = pred ? entries.filter(pred) : entries;
    patchStyle(emptyEl, "display", filtered.length ? "none" : "");
    recyclePool(listEl, filtered.length, createRow, (slot, i) => {
      const e = filtered[i];
      slot.entry = e; slot.el.className = `hud-console-row is-${e.level}`;
      patchText(slot.ts, e.time); slot.tag.className = `hud-console-tag is-${e.level}`; patchText(slot.tag, e.level.toUpperCase());
      patchShownText(slot.src, Boolean(e.source), e.source); patchText(slot.msg, e.message);
      patchShownText(slot.expBtn, e.data !== undefined && e.data !== null, e.expanded ? "收起" : "详情");
      patchShownText(slot.pre, Boolean(e.expanded && e.detailStr), e.detailStr);
    });
  };

  const appendEntry = (entry) => {
    const level = entry?.level === "warn" || entry?.level === "error" ? entry.level : "info", data = entry?.data;
    let detailStr = "";
    if (data !== undefined && data !== null) { try { detailStr = typeof data === "string" ? data : JSON.stringify(data, null, 2); } catch { detailStr = String(data); } }
    entries.push({ level, source: entry?.source || "", message: String(entry?.message ?? ""), time: entry?.time || fmtTime(entry?.ts), data, detailStr, expanded: false });
    if (entries.length > maxEntries) entries.shift();
    searchDirty = true;
  };

  const push = (entry) => { appendEntry(entry); render(); listEl.scrollTop = listEl.scrollHeight; };
  for (const it of initLogs) appendEntry(it);
  render();
  if (entries.length) listEl.scrollTop = listEl.scrollHeight;

  return {
    el: root, log: push, clear, getLogs: () => entries.map((e) => ({ ...e })),
    info: (message, data, source) => push({ level: "info", message, data, source }),
    warn: (message, data, source) => push({ level: "warn", message, data, source }),
    error: (message, data, source) => push({ level: "error", message, data, source }),
    destroy() { if (smoothHandle) smoothHandle.destroy(); },
  };
}
