/**
 * Viewer HUD Kit v2.0 — Extended Interactive Controls Module (hud-controls.js)
 *
 * Zero-dependency, 100% --hud-* token-driven controls:
 * - createTickSlider (ticked + bipolar center-origin slider)
 * - createRangeSlider (dual-thumb min..max + draggable range span)
 * - createKnob (270-degree SVG rotary dial with vertical drag, wheel, Alt/dblclick reset)
 * - createVectorInput (Vec2/Vec3/Vec4 axis-coded scrub + inline type)
 * - createXYPad (DPR 2D modulation/vector pad)
 * - createCurveEditor (interactive curve/easing/EQ node editor)
 * - createColorRamp (Blender-style multi-stop gradient ramp editor)
 * - createTokenInput (multi-tag/token field)
 * - createDropzone (drag-and-drop file selector)
 * - createPopover (anchored viewport-clamped popover)
 * - openModal (centered dialog with backdrop & Esc dismiss)
 * - createCommandPalette (Ctrl+K / Cmd+K global fuzzy command launcher)
 */

import {
  attachDragSession, attachTooltip, createColorPicker, createDragHandle, createIcon,
  createSelect, createVirtualList, dismissAnimated, enableHScroll, evaluateColorRamp, formatShortcut, isEditableElement,
  parseColor, rgbaToCss, setButtonIcon, showContextMenu,
} from "./hud-kit.js";
import {
  clamp, el, svgEl, h, patchText, observeResize, createLayeredCanvas,
  createWheelStepper, createSearchIndex, recyclePool,
} from "./hud-core.js";

export { createColorPicker };

function snapStep(v, min, max, step) {
  const c = clamp(v, min, max);
  if (!step || step <= 0) return c;
  const base = Number.isFinite(min) ? min : 0;
  return clamp(Number((Math.round((c - base) / step) * step + base).toFixed(6)), min, max);
}

function buildTicksEl(ticks, min, max) {
  if (!Array.isArray(ticks) || !ticks.length) return null;
  return h("div", { class: "hud-ticks" }, ticks.map((tk) => {
    const val = typeof tk === "number" ? tk : tk.value, lbl = typeof tk === "number" ? String(tk) : tk.label;
    return h("div", { class: "hud-tick", style: { left: `${clamp(((val - min) / (max - min)) * 100, 0, 100)}%` } },
      el("span", "hud-tick-line"), lbl !== undefined ? el("span", "hud-tick-label", lbl) : null);
  }));
}

export function createTickSlider(opts = {}) {
  const { label = "", min = 0, max = 100, step = 1, value = min, defaultValue = value, bipolar = false, center = bipolar ? (min + max) * 0.5 : min, ticks = null, snapToTicks = false, format = (v) => String(v), onChange = null } = opts;
  let cur = snapStep(value, min, max, step), startVal = cur;
  const normTicks = Array.isArray(ticks) ? ticks.map((t) => (typeof t === "number" ? { value: t, label: String(t) } : t)) : [];
  const valEl = el("span", "hud-adv-slider-val", format(cur));
  const modDot = h("span", { class: "hud-mod-dot", title: "重置默认值", onClick: (e) => { e.stopPropagation(); apply(defaultValue, true); } });
  const fill = el("div", "hud-track-fill"), thumb = el("div", "hud-thumb");
  const rail = h("div", { class: "hud-track-rail" }, fill, bipolar ? h("div", { class: "hud-track-center-mark", style: { left: `${((center - min) / (max - min)) * 100}%` } }) : null, thumb);
  const trackWrap = h("div", { class: "hud-track-wrap", onDblclick: () => apply(defaultValue, true) }, rail);
  const root = h("div", { class: "hud-adv-slider" },
    h("div", { class: "hud-adv-slider-head" }, h("span", { class: "hud-slider-label" }, modDot, el("span", "", label)), valEl),
    trackWrap, buildTicksEl(normTicks, min, max));

  const sync = () => {
    const pct = clamp(((cur - min) / (max - min)) * 100, 0, 100);
    thumb.style.left = `${pct}%`;
    if (bipolar) {
      const cp = clamp(((center - min) / (max - min)) * 100, 0, 100);
      fill.style.left = `${Math.min(cp, pct)}%`; fill.style.width = `${Math.abs(pct - cp)}%`;
    } else { fill.style.left = "0%"; fill.style.width = `${pct}%`; }
    patchText(valEl, format(cur));
    root.classList.toggle("is-modified", Math.abs(cur - defaultValue) > (step || 0.01) * 0.01);
  };
  const apply = (next, emit = true) => {
    let v = snapStep(next, min, max, step);
    if (snapToTicks && normTicks.length) v = normTicks.reduce((b, t) => (Math.abs(t.value - v) < Math.abs(b - v) ? t.value : b), normTicks[0].value);
    if (Object.is(v, cur)) return;
    cur = v; sync(); if (emit) onChange?.(cur);
  };
  const valAtX = (cx) => { const r = rail.getBoundingClientRect(); return min + clamp((cx - r.left) / Math.max(1, r.width), 0, 1) * (max - min); };
  attachDragSession(trackWrap, {
    mode: "scrub",
    shouldStart: (e) => { if (e.altKey) { apply(defaultValue, true); return false; } return true; },
    onStart(_c, ev) { thumb.classList.add("active"); apply(valAtX(ev.clientX), true); startVal = cur; },
    onMove(ctx, ev) {
      if (ev.shiftKey) apply(startVal + (ctx.dx / Math.max(1, rail.getBoundingClientRect().width)) * (max - min) * 0.15, true);
      else { apply(valAtX(ev.clientX), true); startVal = cur; }
    },
    onEnd() { thumb.classList.remove("active"); }, onCancel() { thumb.classList.remove("active"); },
  });
  sync();
  return { el: root, getValue: () => cur, setValue(v, { silent = false } = {}) { apply(Number(v), !silent); }, reset: () => apply(defaultValue, true) };
}

export function createRangeSlider(opts = {}) {
  const { label = "", min = 0, max = 100, step = 1, minValue = min + (max - min) * 0.2, maxValue = min + (max - min) * 0.8, minGap = step, ticks = null, format = (a, b) => `${a} – ${b}`, onChange = null } = opts;
  let lo = snapStep(minValue, min, max - minGap, step), hi = snapStep(Math.max(lo + minGap, maxValue), min + minGap, max, step);
  const defLo = lo, defHi = hi;
  let activePart = null, origLo = lo, origHi = hi;
  const reset = () => { lo = defLo; hi = defHi; sync(); onChange?.([lo, hi]); };
  const valEl = el("span", "hud-adv-slider-val", format(lo, hi));
  const fill = h("div", { class: "hud-track-fill", style: { cursor: "grab" } }), thLo = el("div", "hud-thumb"), thHi = el("div", "hud-thumb");
  const rail = h("div", { class: "hud-track-rail" }, fill, thLo, thHi);
  const trackWrap = h("div", { class: "hud-track-wrap", onDblclick: reset }, rail);
  const root = h("div", { class: "hud-adv-slider" },
    h("div", { class: "hud-adv-slider-head" }, h("span", { class: "hud-slider-label" }, h("span", { class: "hud-mod-dot", onClick: (e) => { e.stopPropagation(); reset(); } }), el("span", "", label)), valEl),
    trackWrap, buildTicksEl(ticks, min, max));

  const sync = () => {
    const pLo = clamp(((lo - min) / (max - min)) * 100, 0, 100), pHi = clamp(((hi - min) / (max - min)) * 100, 0, 100);
    thLo.style.left = fill.style.left = `${pLo}%`; thHi.style.left = `${pHi}%`; fill.style.width = `${Math.max(0, pHi - pLo)}%`;
    patchText(valEl, format(lo, hi));
    root.classList.toggle("is-modified", Math.abs(lo - defLo) > 1e-4 || Math.abs(hi - defHi) > 1e-4);
  };
  attachDragSession(trackWrap, {
    mode: "scrub",
    shouldStart: (e) => { if (e.altKey) { reset(); return false; } return true; },
    onStart(_c, ev) {
      const r = rail.getBoundingClientRect(), v = min + clamp((ev.clientX - r.left) / Math.max(1, r.width), 0, 1) * (max - min);
      origLo = lo; origHi = hi;
      activePart = ev.target === thLo ? "lo" : ev.target === thHi ? "hi"
        : (v > lo && v < hi && Math.abs(v - lo) > (max - min) * 0.06 && Math.abs(v - hi) > (max - min) * 0.06) ? "span"
        : (Math.abs(v - lo) <= Math.abs(v - hi) ? "lo" : "hi");
      if (activePart === "lo") thLo.classList.add("active");
      if (activePart === "hi") thHi.classList.add("active");
    },
    onMove(ctx, ev) {
      const dv = (ctx.dx / Math.max(1, rail.getBoundingClientRect().width)) * (max - min) * (ev.shiftKey ? 0.15 : 1);
      if (activePart === "lo") lo = snapStep(origLo + dv, min, hi - minGap, step);
      else if (activePart === "hi") hi = snapStep(origHi + dv, lo + minGap, max, step);
      else if (activePart === "span") { const sp = origHi - origLo; lo = snapStep(origLo + dv, min, max - sp, step); hi = snapStep(lo + sp, min + minGap, max, step); }
      sync(); onChange?.([lo, hi]);
    },
    onEnd() { thLo.classList.remove("active"); thHi.classList.remove("active"); activePart = null; },
    onCancel() { lo = origLo; hi = origHi; sync(); onChange?.([lo, hi]); thLo.classList.remove("active"); thHi.classList.remove("active"); },
  });
  sync();
  return {
    el: root, getValue: () => [lo, hi],
    setValue(nLo, nHi, { silent = false } = {}) {
      lo = snapStep(nLo, min, max - minGap, step); hi = snapStep(Math.max(lo + minGap, nHi), min + minGap, max, step);
      sync(); if (!silent) onChange?.([lo, hi]);
    },
  };
}

export function createKnob(opts = {}) {
  const { label = "", min = 0, max = 100, step = 1, value = min, defaultValue = value, bipolar = false, dragMode = "xy", format = (v) => String(v), onChange = null } = opts;
  let cur = snapStep(value, min, max, step), startVal = cur, modDepth = 0, modLive = 0;

  const arcPath = (sDeg, eDeg, r = 17) => {
    const rad = (d) => ((d - 90) * Math.PI) / 180;
    const x1 = 22 + r * Math.cos(rad(sDeg)), y1 = 22 + r * Math.sin(rad(sDeg));
    const x2 = 22 + r * Math.cos(rad(eDeg)), y2 = 22 + r * Math.sin(rad(eDeg));
    return `M ${x1.toFixed(2)} ${y1.toFixed(2)} A ${r} ${r} 0 ${Math.abs(eDeg - sDeg) > 180 ? 1 : 0} ${eDeg >= sDeg ? 1 : 0} ${x2.toFixed(2)} ${y2.toFixed(2)}`;
  };
  const mkPath = (stroke, w, extra = {}) => svgEl("path", { fill: "none", stroke, "stroke-width": w, "stroke-linecap": "round", ...extra });
  const modRangeArc = mkPath("var(--hud-ok, #34d399)", 2.1, { opacity: 0.35 }), modLiveArc = mkPath("var(--hud-ok, #34d399)", 2.3);
  const valArc = mkPath("var(--hud-accent)", 3.2), needle = mkPath("var(--hud-text)", 2);
  const svg = svgEl("svg", { viewBox: "-3 -3 50 50" },
    modRangeArc, modLiveArc, mkPath("var(--hud-border-strong)", 3, { d: arcPath(-135, 135) }), valArc,
    svgEl("circle", { cx: 22, cy: 22, r: 12.5, fill: "var(--hud-bg-2)", stroke: "var(--hud-border)", "stroke-width": 1.2 }), needle);
  const valEl = el("span", "hud-knob-val", format(cur));
  const root = h("div", { class: "hud-knob", title: `${label}：上下/左右拖动或滚轮调节 · Shift精调 · Alt+点击/双击重置`, onDblclick: () => apply(defaultValue, true) },
    svg, valEl, el("span", "hud-knob-label", label));

  const syncModRing = () => {
    if (Math.abs(modDepth) < 0.001 && Math.abs(modLive) < 0.001) { modRangeArc.setAttribute("d", ""); modLiveArc.setAttribute("d", ""); return; }
    const norm = clamp((cur - min) / (max - min), 0, 1), base = -135 + norm * 270;
    const dEnd = -135 + clamp(norm + modDepth, 0, 1) * 270, lEnd = -135 + clamp(norm + modLive, 0, 1) * 270;
    const col = modDepth < 0 ? "var(--hud-warn, #f59e0b)" : "var(--hud-ok, #34d399)";
    modRangeArc.setAttribute("stroke", col); modLiveArc.setAttribute("stroke", col);
    modRangeArc.setAttribute("d", Math.abs(dEnd - base) >= 0.8 ? arcPath(Math.min(base, dEnd), Math.max(base, dEnd), 21.2) : "");
    modLiveArc.setAttribute("d", Math.abs(lEnd - base) >= 0.8 ? arcPath(Math.min(base, lEnd), Math.max(base, lEnd), 21.2) : "");
  };
  const sync = () => {
    const norm = clamp((cur - min) / (max - min), 0, 1), deg = -135 + norm * 270, rad = ((deg - 90) * Math.PI) / 180;
    valArc.setAttribute("d", bipolar ? (Math.abs(deg) < 0.5 ? "" : arcPath(Math.min(0, deg), Math.max(0, deg))) : (norm < 0.002 ? "" : arcPath(-135, deg)));
    needle.setAttribute("d", `M ${(22 + 4 * Math.cos(rad)).toFixed(2)} ${(22 + 4 * Math.sin(rad)).toFixed(2)} L ${(22 + 10.5 * Math.cos(rad)).toFixed(2)} ${(22 + 10.5 * Math.sin(rad)).toFixed(2)}`);
    patchText(valEl, format(cur)); syncModRing();
  };
  const apply = (next, emit = true) => { const v = snapStep(next, min, max, step); if (Object.is(v, cur)) return; cur = v; sync(); if (emit) onChange?.(cur); };
  let dragVal = cur;
  attachDragSession(root, {
    mode: "scrub",
    shouldStart: (e) => { if (e.altKey) { apply(defaultValue, true); return false; } return true; },
    onStart() { startVal = cur; dragVal = cur; },
    onMove(ctx, ev) {
      if (dragMode === "circular") {
        const r = svg.getBoundingClientRect();
        let deg = (((Math.atan2(ev.clientY - (r.top + r.height * 0.5), ev.clientX - (r.left + r.width * 0.5)) * 180) / Math.PI + 270) % 360) - 180;
        if (deg < -180) deg += 360;
        apply(min + clamp((deg + 135) / 270, 0, 1) * (max - min), true);
        return;
      }
      const sx = ctx.stepX, sy = -ctx.stepY;
      let dp;
      if (dragMode === "vertical") dp = sy;
      else if (dragMode === "horizontal") dp = sx;
      else dp = sx * sy >= 0 ? (sx + sy >= 0 ? 1 : -1) * Math.hypot(sx, sy) : sx + sy;
      dragVal = clamp(dragVal + (dp / 140) * (max - min) * (ev.shiftKey ? 0.12 : 1), min, max);
      apply(dragVal, true);
    },
    onCancel() { dragVal = startVal; apply(startVal, true); },
  });
  root.addEventListener("wheel", (e) => { e.preventDefault(); e.stopPropagation(); apply(cur + (e.deltaY < 0 ? 1 : -1) * step * (e.shiftKey ? 0.2 : 1), true); }, { passive: false });
  sync();
  return {
    el: root, getValue: () => cur,
    setValue(v, { silent = false } = {}) { apply(Number(v), !silent); },
    setModulation(depth = 0, liveOffset = depth) { modDepth = clamp(Number(depth) || 0, -1, 1); modLive = clamp(Number(liveOffset) || 0, -1, 1); syncModRing(); },
  };
}

const AXIS_COLORS = ["var(--hud-axis-x)", "var(--hud-axis-y)", "var(--hud-axis-z)", "var(--hud-axis-w)"];

export function createVectorInput(opts = {}) {
  const { label = "", axes = ["X", "Y", "Z"], value = axes.map(() => 0), defaultValue = [...value], min = -Infinity, max = Infinity, step = 0.05, precision = 2, linkable = false, linked: initLinked = false, onChange = null } = opts;
  const vals = axes.map((_, i) => Number(value[i] ?? 0));
  let isLinked = Boolean(linkable && initLinked);
  const chainHandle = linkable ? createChainToggle({ linked: isLinked, onChange: (v) => { isLinked = v; } }) : null;
  const grid = h("div", { class: "hud-vec-grid", style: { "--vec-cols": String(axes.length) } });
  const rowWrap = chainHandle ? h("div", { class: "hud-vec-linked-row" }, grid, chainHandle.el) : grid;
  const root = h("div", { class: "hud-vec" }, label ? h("div", { class: "hud-adv-slider-head" }, el("span", "hud-slider-label", label)) : null, rowWrap);

  const valEls = [];
  const syncCell = (i) => patchText(valEls[i], vals[i].toFixed(precision));

  axes.forEach((ax, i) => {
    const valSpan = el("span", "hud-vec-val", vals[i].toFixed(precision));
    const cell = h("div", { class: "hud-vec-cell", title: `${ax} 轴：左右拖动调节 · Shift精调 · 单击输入 · Alt+点击重置` },
      h("span", { class: "hud-vec-axis", style: { "--axis-color": AXIS_COLORS[i % AXIS_COLORS.length] }, text: ax }), valSpan);
    grid.append(cell); valEls.push(valSpan);

    const setAxis = (next, emit = true) => {
      const snapped = snapStep(next, min, max, step), prev = vals[i];
      if (Object.is(snapped, prev)) return;
      if (isLinked && axes.length > 1) {
        const useRatio = Math.abs(prev) > 1e-6;
        const ratio = useRatio ? snapped / prev : 1, delta = snapped - prev;
        for (let k = 0; k < vals.length; k++) {
          vals[k] = k === i ? snapped : snapStep(useRatio ? vals[k] * ratio : vals[k] + delta, min, max, step);
          syncCell(k);
        }
      } else { vals[i] = snapped; syncCell(i); }
      if (emit) onChange?.([...vals], i);
    };
    let startV = vals[i], dragged = false;
    attachDragSession(cell, {
      mode: "scrub", threshold: 3, shouldStart: (e) => !e.altKey,
      onStart() { startV = vals[i]; dragged = true; },
      onMove(ctx, ev) { setAxis(startV + ctx.dx * step * 0.5 * (ev.shiftKey ? 0.1 : (ev.ctrlKey || ev.metaKey) ? 5 : 1), true); },
      onEnd() { setTimeout(() => { dragged = false; }, 0); },
      onCancel() { setAxis(startV, true); setTimeout(() => { dragged = false; }, 0); },
    });
    cell.addEventListener("click", (e) => {
      if (dragged) return;
      if (e.altKey) { e.preventDefault(); setAxis(defaultValue[i] ?? 0, true); return; }
      if (valSpan.dataset.editing === "1") return;
      valSpan.dataset.editing = "1";
      const inp = h("input", { type: "number", class: "hud-inline-edit", step: String(step), value: String(vals[i]), style: { width: `${Math.max(32, Math.floor(valSpan.getBoundingClientRect().width))}px` } });
      valSpan.style.display = "none"; valSpan.after(inp); inp.focus(); inp.select();
      let done = false;
      const finish = (commit) => {
        if (done) return;
        done = true; delete valSpan.dataset.editing; valSpan.style.display = "";
        const raw = Number(inp.value); inp.remove();
        if (commit && Number.isFinite(raw)) setAxis(raw, true);
      };
      inp.addEventListener("keydown", (ev) => {
        if (ev.key === "Enter") { ev.preventDefault(); finish(true); }
        else if (ev.key === "Escape") { ev.preventDefault(); finish(false); }
        ev.stopPropagation();
      });
      inp.addEventListener("blur", () => finish(true));
    });
    cell.addEventListener("dblclick", () => setAxis(defaultValue[i] ?? 0, true));
  });

  return {
    el: root, getValue: () => [...vals],
    isLinked: () => isLinked,
    setLinked(flag) { isLinked = Boolean(flag); chainHandle?.setLinked(isLinked, { silent: true }); },
    setValue(arr, { silent = false } = {}) {
      for (let i = 0; i < vals.length; i++) if (arr[i] !== undefined) { vals[i] = snapStep(Number(arr[i]), min, max, step); syncCell(i); }
      if (!silent) onChange?.([...vals], -1);
    },
  };
}

export function createXYPad(opts = {}) {
  const { label = "", minX = -1, maxX = 1, minY = -1, maxY = 1, x = 0, y = 0, defaultX = x, defaultY = y, onChange = null } = opts;
  let cx = clamp(x, minX, maxX), cy = clamp(y, minY, maxY), sx = cx, sy = cy;
  const valEl = el("span", "hud-adv-slider-val"), canvas = document.createElement("canvas");
  const pad = h("div", { class: "hud-xypad", onDblclick: () => { cx = defaultX; cy = defaultY; host.draw(); onChange?.({ x: cx, y: cy }); } }, canvas);
  const root = h("div", { class: "hud-adv-slider" }, h("div", { class: "hud-adv-slider-head" }, el("span", "hud-slider-label", label), valEl), pad);

  const host = createLayeredCanvas(canvas, {
    observeTarget: pad, staticLayer: true,
    onDrawStatic(sctx, w, ht, colors) {
      sctx.fillStyle = colors.bg0; sctx.fillRect(0, 0, w, ht);
      sctx.strokeStyle = colors.borderSubtle; sctx.lineWidth = 1;
      for (let i = 1; i < 4; i++) {
        const gx = Math.round((w * i) / 4) + 0.5, gy = Math.round((ht * i) / 4) + 0.5;
        sctx.beginPath(); sctx.moveTo(gx, 0); sctx.lineTo(gx, ht); sctx.moveTo(0, gy); sctx.lineTo(w, gy); sctx.stroke();
      }
      sctx.strokeStyle = colors.border; sctx.beginPath();
      sctx.moveTo(Math.round(w * 0.5) + 0.5, 0); sctx.lineTo(Math.round(w * 0.5) + 0.5, ht);
      sctx.moveTo(0, Math.round(ht * 0.5) + 0.5); sctx.lineTo(w, Math.round(ht * 0.5) + 0.5); sctx.stroke();
    },
    onDraw(ctx, w, ht, colors) {
      const { dpr } = host.getSize();
      const px = Math.round((8 + ((cx - minX) / (maxX - minX)) * (w - 16)) * dpr) / dpr;
      const py = Math.round((8 + (1 - (cy - minY) / (maxY - minY)) * (ht - 16)) * dpr) / dpr;
      ctx.strokeStyle = colors.accentBorder || colors.accent; ctx.setLineDash([3, 3]);
      ctx.beginPath(); ctx.moveTo(px, 0); ctx.lineTo(px, ht); ctx.moveTo(0, py); ctx.lineTo(w, py); ctx.stroke();
      ctx.setLineDash([]);
      for (const [r, fill] of [[10, colors.accentBg], [5.5, colors.accent], [3.1, "#ffffff"]]) {
        ctx.fillStyle = fill; ctx.beginPath(); ctx.arc(px, py, r, 0, Math.PI * 2); ctx.fill();
      }
      patchText(valEl, `${cx.toFixed(2)}, ${cy.toFixed(2)}`);
    },
  });
  const setFromClient = (mx, my) => {
    const r = pad.getBoundingClientRect();
    cx = minX + clamp((mx - r.left - 8) / Math.max(1, r.width - 16), 0, 1) * (maxX - minX);
    cy = minY + (1 - clamp((my - r.top - 8) / Math.max(1, r.height - 16), 0, 1)) * (maxY - minY);
    host.draw(); onChange?.({ x: cx, y: cy });
  };
  attachDragSession(pad, {
    mode: "scrub",
    shouldStart: (e) => { if (e.altKey) { cx = defaultX; cy = defaultY; host.draw(); onChange?.({ x: cx, y: cy }); return false; } return true; },
    onStart(_c, ev) { setFromClient(ev.clientX, ev.clientY); sx = cx; sy = cy; },
    onMove(ctx, ev) {
      if (ev.shiftKey) {
        const r = pad.getBoundingClientRect();
        cx = clamp(sx + (ctx.dx / Math.max(1, r.width)) * (maxX - minX) * 0.18, minX, maxX);
        cy = clamp(sy - (ctx.dy / Math.max(1, r.height)) * (maxY - minY) * 0.18, minY, maxY);
        host.draw(); onChange?.({ x: cx, y: cy });
      } else { setFromClient(ev.clientX, ev.clientY); sx = cx; sy = cy; }
    },
  });
  return { el: root, getValue: () => ({ x: cx, y: cy }), setValue(nx, ny) { cx = clamp(nx, minX, maxX); cy = clamp(ny, minY, maxY); host.draw(); } };
}

export function createCurveEditor(opts = {}) {
  const { label = "曲线", onChange = null } = opts;
  let pts = (opts.points || [{ x: 0, y: 0 }, { x: 0.35, y: 0.2 }, { x: 0.7, y: 0.85 }, { x: 1, y: 1 }])
    .map((p) => ({ x: clamp(p.x, 0, 1), y: clamp(p.y, 0, 1) })).sort((a, b) => a.x - b.x);
  let activeIdx = -1;
  const pad = 10, info = el("span", "hud-adv-slider-val", `${pts.length} 点`), canvas = document.createElement("canvas");
  const wrap = h("div", { class: "hud-curve-wrap", title: "拖动控制点 · 双击空白加点 · 右键内部点删除" }, canvas);
  const root = h("div", { class: "hud-adv-slider" }, h("div", { class: "hud-adv-slider-head" }, el("span", "hud-slider-label", label), info), wrap);

  const ptToPx = (p, w, ht) => [pad + p.x * (w - pad * 2), pad + (1 - p.y) * (ht - pad * 2)];
  const pxToPt = (px, py, w, ht) => ({ x: clamp((px - pad) / Math.max(1, w - pad * 2), 0, 1), y: clamp(1 - (py - pad) / Math.max(1, ht - pad * 2), 0, 1) });
  const evalCurve = (t) => {
    if (t <= pts[0].x) return pts[0].y;
    if (t >= pts[pts.length - 1].x) return pts[pts.length - 1].y;
    let i = 0; while (i < pts.length - 2 && pts[i + 1].x < t) i++;
    const p0 = pts[Math.max(0, i - 1)], p1 = pts[i], p2 = pts[i + 1], p3 = pts[Math.min(pts.length - 1, i + 2)];
    const u = (t - p1.x) / Math.max(1e-5, p2.x - p1.x), u2 = u * u, u3 = u2 * u;
    return clamp(0.5 * (2 * p1.y + (-p0.y + p2.y) * u + (2 * p0.y - 5 * p1.y + 4 * p2.y - p3.y) * u2 + (-p0.y + 3 * p1.y - 3 * p2.y + p3.y) * u3), 0, 1);
  };
  const host = createLayeredCanvas(canvas, {
    observeTarget: wrap, staticLayer: true,
    onDrawStatic(sctx, w, ht, colors) {
      sctx.fillStyle = colors.bg0; sctx.fillRect(0, 0, w, ht);
      sctx.strokeStyle = colors.borderSubtle; sctx.lineWidth = 1;
      for (let i = 0; i <= 4; i++) {
        const gx = Math.round(pad + ((w - pad * 2) * i) / 4) + 0.5, gy = Math.round(pad + ((ht - pad * 2) * i) / 4) + 0.5;
        sctx.beginPath(); sctx.moveTo(gx, pad); sctx.lineTo(gx, ht - pad); sctx.moveTo(pad, gy); sctx.lineTo(w - pad, gy); sctx.stroke();
      }
      sctx.strokeStyle = colors.border; sctx.setLineDash([3, 3]);
      sctx.beginPath(); sctx.moveTo(pad, ht - pad); sctx.lineTo(w - pad, pad); sctx.stroke(); sctx.setLineDash([]);
    },
    onDraw(ctx, w, ht, colors) {
      const { dpr } = host.getSize();
      ctx.beginPath();
      for (let s = 0; s <= 64; s++) { const [px, py] = ptToPx({ x: s / 64, y: evalCurve(s / 64) }, w, ht); if (s === 0) ctx.moveTo(px, py); else ctx.lineTo(px, py); }
      ctx.strokeStyle = colors.accent; ctx.lineWidth = 2; ctx.stroke();
      ctx.lineTo(w - pad, ht - pad); ctx.lineTo(pad, ht - pad); ctx.closePath();
      ctx.fillStyle = colors.accent; ctx.globalAlpha = 0.14; ctx.fill(); ctx.globalAlpha = 1;
      pts.forEach((p, idx) => {
        const [rx, ry] = ptToPx(p, w, ht), px = Math.round(rx * dpr) / dpr, py = Math.round(ry * dpr) / dpr, act = idx === activeIdx;
        ctx.fillStyle = act ? "#ffffff" : colors.accent; ctx.beginPath(); ctx.arc(px, py, act ? 6 : 5, 0, Math.PI * 2); ctx.fill();
        ctx.fillStyle = act ? colors.accent : "#ffffff"; ctx.beginPath(); ctx.arc(px, py, act ? 3.4 : 2.8, 0, Math.PI * 2); ctx.fill();
      });
      patchText(info, `${pts.length} 点`);
    },
  });
  const hitPoint = (lx, ly) => {
    const { w, h: ht } = host.getSize();
    return pts.findIndex((p) => { const [px, py] = ptToPx(p, w, ht); return Math.hypot(lx - px, ly - py) <= 10; });
  };
  const emitPts = () => { host.draw(); onChange?.(pts.map((p) => ({ ...p }))); };
  attachDragSession(wrap, {
    mode: "drag",
    shouldStart: (e) => { const r = wrap.getBoundingClientRect(); activeIdx = hitPoint(e.clientX - r.left, e.clientY - r.top); host.draw(); return activeIdx >= 0; },
    onMove(_c, ev) {
      if (activeIdx < 0) return;
      const r = wrap.getBoundingClientRect(), { w, h: ht } = host.getSize(), np = pxToPt(ev.clientX - r.left, ev.clientY - r.top, w, ht);
      np.x = activeIdx === 0 ? 0 : activeIdx === pts.length - 1 ? 1 : clamp(np.x, pts[activeIdx - 1].x + 0.02, pts[activeIdx + 1].x - 0.02);
      pts[activeIdx] = np; emitPts();
    },
  });
  wrap.addEventListener("dblclick", (e) => {
    const r = wrap.getBoundingClientRect(), lx = e.clientX - r.left, ly = e.clientY - r.top, hit = hitPoint(lx, ly), { w, h: ht } = host.getSize();
    if (hit > 0 && hit < pts.length - 1) { pts.splice(hit, 1); activeIdx = -1; }
    else if (hit < 0) { const np = pxToPt(lx, ly, w, ht); pts.push(np); pts.sort((a, b) => a.x - b.x); activeIdx = pts.indexOf(np); }
    emitPts();
  });
  wrap.addEventListener("contextmenu", (e) => {
    const r = wrap.getBoundingClientRect(), hit = hitPoint(e.clientX - r.left, e.clientY - r.top);
    if (hit > 0 && hit < pts.length - 1) { e.preventDefault(); pts.splice(hit, 1); activeIdx = -1; emitPts(); }
  });
  return { el: root, evaluate: evalCurve, getPoints: () => pts.map((p) => ({ ...p })) };
}

export function createColorRamp(opts = {}) {
  const { label = "渐变色带", interpolation: initInterp = "oklab", alpha = true, onChange = null } = opts;
  let interp = initInterp, selectedIdx = 1;
  let stops = (opts.stops || [{ pos: 0, color: "#1e293b", alpha: 1 }, { pos: 0.5, color: "#38bdf8", alpha: 1 }, { pos: 1, color: "#f5b942", alpha: 0.85 }]).map((s) => {
    const p = parseColor(s.color);
    return { pos: clamp(s.pos, 0, 1), color: rgbaToCss(p.r, p.g, p.b, 1), alpha: s.alpha !== undefined ? clamp(s.alpha, 0, 1) : p.a };
  });
  const emit = () => onChange?.(stops.map((s) => ({ pos: s.pos, color: s.color, alpha: s.alpha })).sort((a, b) => a.pos - b.pos), { interpolation: interp });
  const stopCss = (st) => { const p = parseColor(st.color); return rgbaToCss(p.r, p.g, p.b, alpha ? st.alpha : 1); };

  const interpSel = createSelect({
    width: "88px", size: "xs", title: "色带插值模式（OKLab 感知均匀 / B-Spline 平滑 / Linear / Constant 赛璐璐阶跃）",
    options: [{ value: "oklab", label: "OKLab" }, { value: "b-spline", label: "B样条" }, { value: "linear", label: "线性" }, { value: "constant", label: "阶跃" }].map((o) => ({ ...o, selected: interp === o.value })),
    onChange: (val) => { interp = val; paintBar(); emit(); },
  });

  const colorPicker = createColorPicker({
    value: stops[selectedIdx]?.color || "#38bdf8", alpha, compact: true, align: "right",
    onChange: (_val, info) => {
      const cur = stops[selectedIdx]; if (!cur) return;
      cur.color = info.hex; cur.alpha = alpha ? info.a : 1;
      paintBar(); stopsRow.children[selectedIdx]?.style.setProperty("--stop-color", stopCss(cur)); syncMeta(); emit();
    },
  });
  const posLbl = el("span", "hud-num hud-ramp-pos", "50%");
  const delBtn = h("button", { type: "button", class: "hud-btn sm ghost icon-only", title: "删除当前色标", onClick: () => {
    if (stops.length <= 2) return;
    stops.splice(selectedIdx, 1); selectedIdx = Math.max(0, selectedIdx - 1); render(); emit();
  } }, createIcon("trash", 12));
  const barCanvas = h("canvas", { width: 256, height: 1 }), barCtx = barCanvas.getContext("2d");
  const bar = h("div", { class: "hud-ramp-bar", title: "点击色带任意位置按当前插值新增色标", onClick: (e) => {
    const r = bar.getBoundingClientRect(), pos = clamp((e.clientX - r.left) / Math.max(1, r.width), 0, 1), s = evaluateColorRamp(stops, pos, interp);
    const hex = `#${[s.r, s.g, s.b].map((v) => Math.round(clamp(v, 0, 1) * 255).toString(16).padStart(2, "0")).join("")}`;
    stops.push({ pos, color: hex, alpha: alpha ? s.a : 1 }); selectedIdx = stops.length - 1; render(); emit();
  } }, barCanvas);
  const stopsRow = el("div", "hud-ramp-stops");
  const root = h("div", { class: "hud-ramp" },
    h("div", { class: "hud-adv-slider-head" }, el("span", "hud-slider-label", label), h("div", { class: "hud-box-meta" }, interpSel, colorPicker.el, posLbl, delBtn)),
    bar, stopsRow);

  const paintBar = () => {
    const w = barCanvas.width, img = barCtx.createImageData(w, 1), d = img.data;
    for (let x = 0; x < w; x++) {
      const c = evaluateColorRamp(stops, x / (w - 1), interp), o = x * 4;
      d[o] = Math.round(clamp(c.r, 0, 1) * 255); d[o + 1] = Math.round(clamp(c.g, 0, 1) * 255);
      d[o + 2] = Math.round(clamp(c.b, 0, 1) * 255); d[o + 3] = Math.round(clamp(c.a, 0, 1) * 255);
    }
    barCtx.putImageData(img, 0, 0);
  };
  const syncSel = () => Array.from(stopsRow.children).forEach((c, i) => c.classList.toggle("selected", i === selectedIdx));
  const syncMeta = () => {
    const cur = stops[selectedIdx] || stops[0]; if (!cur) return;
    colorPicker.setValue(stopCss(cur), { silent: true });
    posLbl.textContent = alpha && cur.alpha < 0.995 ? `${Math.round(cur.pos * 100)}%·${Math.round(cur.alpha * 100)}%` : `${Math.round(cur.pos * 100)}%`;
    delBtn.disabled = stops.length <= 2;
  };
  const render = () => {
    paintBar();
    recyclePool(stopsRow, stops.length, () => {
      const pin = h("div", { class: "hud-ramp-stop" }, el("span", "hud-ramp-stop-fill"));
      attachDragSession(pin, {
        mode: "scrub",
        onStart() { selectedIdx = pin._idx; syncMeta(); syncSel(); },
        onMove(_c, ev) {
          const st = stops[pin._idx], r = bar.getBoundingClientRect();
          st.pos = clamp((ev.clientX - r.left) / Math.max(1, r.width), 0, 1);
          pin.style.left = `${(st.pos * 100).toFixed(2)}%`; paintBar(); syncMeta(); emit();
        },
      });
      pin.addEventListener("dblclick", (e) => { e.stopPropagation(); selectedIdx = pin._idx; syncMeta(); syncSel(); colorPicker.open(); });
      return pin;
    }, (pin, idx) => {
      const st = stops[idx]; pin._idx = idx;
      pin.classList.toggle("selected", idx === selectedIdx);
      pin.style.left = `${(st.pos * 100).toFixed(2)}%`; pin.style.setProperty("--stop-color", stopCss(st));
      pin.title = `${Math.round(st.pos * 100)}% · 拖动调整位置 · 双击调色`;
    });
    syncMeta();
  };
  render();
  return {
    el: root, evaluate: (t) => evaluateColorRamp(stops, t, interp), getInterpolation: () => interp,
    setInterpolation(m) { interp = m; interpSel.value = m; paintBar(); emit(); },
    getStops: () => stops.map((s) => ({ pos: s.pos, color: s.color, alpha: s.alpha })).sort((a, b) => a.pos - b.pos),
  };
}

export function createTokenInput(opts = {}) {
  const { placeholder = "回车添加标签…", onChange = null } = opts;
  const tags = [...(opts.values || [])];
  const inp = h("input", { type: "text", class: "hud-token-input", placeholder });
  const field = h("div", { class: "hud-token-field", onClick: () => inp.focus() });
  const render = () => {
    field.replaceChildren(...tags.map((t, idx) => h("span", { class: "hud-token" },
      el("span", "hud-truncate", t),
      h("button", { type: "button", class: "hud-token-del", onClick: (e) => { e.stopPropagation(); tags.splice(idx, 1); render(); onChange?.([...tags]); } }, createIcon("close", 10)),
    )), inp);
  };
  inp.addEventListener("keydown", (e) => {
    if (e.key === "Enter" || e.key === ",") {
      e.preventDefault();
      const clean = inp.value.trim();
      if (clean && !tags.includes(clean)) { tags.push(clean); inp.value = ""; render(); inp.focus(); onChange?.([...tags]); }
    } else if (e.key === "Backspace" && !inp.value && tags.length) {
      tags.pop(); render(); inp.focus(); onChange?.([...tags]);
    }
  });
  render();
  return { el: field, getValues: () => [...tags], setValues(next) { tags.length = 0; tags.push(...(next || [])); render(); } };
}

export function createDropzone(opts = {}) {
  const { label = "拖入文件或点击选择", accept = "", multiple = true, onFiles = null } = opts;
  const list = el("div", "hud-chip-list");
  const handleFiles = (fl) => {
    const arr = Array.from(fl || []); if (!arr.length) return;
    list.replaceChildren(...arr.slice(0, 6).map((f) => el("span", "hud-pill", `${f.name} · ${f.size >= 1048576 ? `${(f.size / 1048576).toFixed(1)} MB` : `${Math.max(1, Math.round(f.size / 1024))} KB`}`)));
    onFiles?.(arr);
  };
  const fileInp = h("input", { type: "file", accept: accept || undefined, multiple: Boolean(multiple), style: { display: "none" }, onChange: () => handleFiles(fileInp.files) });
  const zone = h("div", {
    class: "hud-dropzone", tabIndex: 0, onClick: () => fileInp.click(),
    onKeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); fileInp.click(); } },
    onDragover: (e) => { e.preventDefault(); zone.classList.add("dragover"); },
    onDragleave: () => zone.classList.remove("dragover"),
    onDrop: (e) => { e.preventDefault(); zone.classList.remove("dragover"); handleFiles(e.dataTransfer?.files); },
  }, createIcon("upload", 18), el("span", "", label));
  return { el: h("div", { class: "hud-box-body" }, zone, fileInp, list), zone };
}

export function createPopover(anchorEl, contentOrBuilder, opts = {}) {
  const { align = "left", onOpen = null, onClose = null } = opts;
  let pop = null;
  const onOutside = (e) => { if (pop && !pop.contains(e.target) && !anchorEl.contains(e.target)) close(); };
  const onKey = (e) => { if (e.key === "Escape") close(); };
  const close = () => {
    if (!pop) return;
    dismissAnimated(pop, 125); pop = null;
    window.removeEventListener("pointerdown", onOutside, true); window.removeEventListener("keydown", onKey); window.removeEventListener("resize", close);
    anchorEl.classList.remove("open"); onClose?.();
  };
  const open = () => {
    if (pop) { close(); return; }
    pop = el("div", "hud-popover");
    const content = typeof contentOrBuilder === "function" ? contentOrBuilder({ close }) : contentOrBuilder;
    if (content) pop.append(content);
    document.body.append(pop);
    const ar = anchorEl.getBoundingClientRect(), pw = pop.offsetWidth, ph = pop.offsetHeight, pad = 8;
    const flipUp = ar.bottom + 6 + ph > window.innerHeight - pad && ar.top - ph - 6 >= pad;
    Object.assign(pop.style, {
      transformOrigin: `${flipUp ? "bottom" : "top"} ${align === "right" ? "right" : "left"}`,
      left: `${Math.round(clamp(align === "right" ? ar.right - pw : ar.left, pad, Math.max(pad, window.innerWidth - pw - pad)))}px`,
      top: `${Math.round(flipUp ? ar.top - ph - 6 : ar.bottom + 6)}px`,
    });
    anchorEl.classList.add("open");
    window.addEventListener("pointerdown", onOutside, true); window.addEventListener("keydown", onKey); window.addEventListener("resize", close);
    onOpen?.(pop);
  };
  anchorEl.addEventListener("click", (e) => { e.stopPropagation(); open(); });
  return { open, close, isOpen: () => Boolean(pop) };
}

export function openModal(opts = {}) {
  const { title = "确认操作", body = "", confirmLabel = "确定", cancelLabel = "取消", danger = false, width = null, actions = null, onConfirm = null, onCancel = null, onClose = null } = opts;
  const prevFocus = document.activeElement;
  let closed = false;
  const onKey = (e) => { if (e.key === "Escape") { e.preventDefault(); close(false); } };
  const close = (confirmed = false) => {
    if (closed) return;
    closed = true; window.removeEventListener("keydown", onKey); dismissAnimated(backdrop, 145);
    prevFocus?.focus?.();
    if (confirmed) onConfirm?.(); else onCancel?.();
    onClose?.(confirmed);
  };
  const closeBtn = h("button", { type: "button", class: "hud-btn ghost sm icon-only", onClick: () => close(false) }, createIcon("close", 13));
  let focusBtn = closeBtn;
  const footBtns = Array.isArray(actions) && actions.length
    ? actions.map((a) => {
      const b = h("button", { type: "button", class: `hud-btn sm ${a.danger ? "danger" : a.accent ? "accent" : "ghost"}`, text: a.label || "确定", onClick: () => (a.onClick ? a.onClick({ close }) : close(Boolean(a.accent))) });
      if (a.accent) focusBtn = b; return b;
    })
    : (() => {
      const ok = h("button", { type: "button", class: `hud-btn sm ${danger ? "danger" : "accent"}`, text: confirmLabel, onClick: () => close(true) });
      focusBtn = ok;
      return [h("button", { type: "button", class: "hud-btn sm ghost", text: cancelLabel, onClick: () => close(false) }, ), ok];
    })();
  const dialog = h("div", {
    class: "hud-modal", role: "dialog", "aria-modal": "true",
    style: width ? { width: typeof width === "number" ? `min(${width}px, calc(100vw - 24px))` : String(width) } : undefined,
  },
    h("div", { class: "hud-modal-head" }, el("span", "hud-modal-title", title), closeBtn),
    h("div", { class: "hud-modal-body hud-scroll" }, typeof body === "string" ? el("p", "hud-wrap", body) : body instanceof Node ? body : null),
    h("div", { class: "hud-modal-foot" }, footBtns),
  );
  const backdrop = h("div", { class: "hud-modal-backdrop", onClick: (e) => { if (e.target === backdrop) close(false); } }, dialog);
  document.body.append(backdrop);
  window.addEventListener("keydown", onKey);
  focusBtn.focus();
  return { el: dialog, close };
}

export function createCommandPalette(opts = {}) {
  const { commands = [], hotkey = "KeyK", placeholder = "输入命令或跳转目标…" } = opts;
  let items = [...commands], searchIdx = createSearchIndex(items, (c) => `${c.label} ${c.group || ""} ${c.keywords || ""}`), backdrop = null;
  const close = () => { if (backdrop) { dismissAnimated(backdrop, 140); backdrop = null; } };
  const open = () => {
    if (backdrop) { close(); return; }
    let filtered = [], focusIdx = 0;
    const list = el("div", "hud-cmdk-list hud-scroll"), emptyEl = el("div", "hud-vlist-empty", "无匹配命令");
    const inp = h("input", { type: "search", class: "hud-cmdk-input", placeholder, onInput: () => { focusIdx = 0; renderList(); } });
    const renderList = () => {
      filtered = searchIdx.filter(inp.value);
      focusIdx = clamp(focusIdx, 0, Math.max(0, filtered.length - 1));
      emptyEl.style.display = filtered.length ? "none" : "block";
      recyclePool(list, filtered.length, () => {
        const iconSlot = el("span"), lbl = el("span", "hud-truncate"), grp = el("span", "hud-cmdk-group"), kbd = el("span", "hud-menu-kbd");
        const row = h("button", { type: "button", class: "hud-cmdk-item" }, h("span", { class: "hud-cmdk-item-l" }, iconSlot, lbl, grp), kbd);
        row.addEventListener("pointerenter", () => { focusIdx = row._idx; for (const n of list.children) n.classList?.toggle("focused", n._idx === focusIdx); });
        row.addEventListener("click", () => { const c = row._cmd; close(); c?.onSelect?.(c); });
        return { el: row, iconSlot, lbl, grp, kbd };
      }, (s, i) => {
        const cmd = filtered[i]; s.el._idx = i; s.el._cmd = cmd;
        s.el.classList.toggle("focused", i === focusIdx);
        s.iconSlot.replaceChildren(cmd.icon ? createIcon(cmd.icon, 13) : "");
        s.iconSlot.style.display = cmd.icon ? "inline-flex" : "none";
        patchText(s.lbl, cmd.label); patchText(s.grp, cmd.group || ""); s.grp.style.display = cmd.group ? "" : "none";
        patchText(s.kbd, cmd.shortcut ? formatShortcut(cmd.shortcut) : ""); s.kbd.style.display = cmd.shortcut ? "" : "none";
      });
      if (!emptyEl.isConnected) list.after(emptyEl);
    };
    inp.addEventListener("keydown", (e) => {
      if (e.key === "Escape") { e.preventDefault(); close(); }
      else if (e.key === "ArrowDown" && filtered.length) { e.preventDefault(); focusIdx = (focusIdx + 1) % filtered.length; renderList(); }
      else if (e.key === "ArrowUp" && filtered.length) { e.preventDefault(); focusIdx = (focusIdx - 1 + filtered.length) % filtered.length; renderList(); }
      else if (e.key === "Enter" && filtered[focusIdx]) { e.preventDefault(); const c = filtered[focusIdx]; close(); c.onSelect?.(c); }
    });
    backdrop = h("div", { class: "hud-modal-backdrop", style: { alignItems: "flex-start", paddingTop: "12vh" }, onClick: (e) => { if (e.target === backdrop) close(); } },
      h("div", { class: "hud-cmdk" }, h("div", { class: "hud-cmdk-head" }, createIcon("search", 15), inp, el("span", "hud-menu-kbd", "ESC")), list, emptyEl));
    document.body.append(backdrop);
    renderList(); inp.focus();
  };
  let keyHandler = null;
  if (hotkey) {
    keyHandler = (e) => {
      if ((e.ctrlKey || e.metaKey) && !e.altKey && e.code === hotkey) { e.preventDefault(); open(); }
      else if (e.key === "Escape" && backdrop) close();
    };
    window.addEventListener("keydown", keyHandler);
  }
  return {
    open, close,
    setCommands(next) { items = [...(next || [])]; searchIdx = createSearchIndex(items, (c) => `${c.label} ${c.group || ""} ${c.keywords || ""}`); },
    destroy() { close(); if (keyHandler) window.removeEventListener("keydown", keyHandler); },
  };
}

/* ==========================================================================
 * 13. Progress Bar (Linear GPU), Progress Ring (SVG) & Spinners
 * ========================================================================== */

export function createProgressBar(opts = {}) {
  const { label = "", value: initVal = 0, max = 100, indeterminate: initIndet = false, tone: initTone = "accent", showValue = true, format = (v, m) => `${Math.round((v / Math.max(1e-6, m)) * 100)}%` } = opts;
  let cur = clamp(initVal, 0, max), indet = Boolean(initIndet), tone = initTone;
  const valEl = showValue ? el("span", "hud-num hud-progress-val") : null;
  const fill = el("div", "hud-progress-fill");
  const root = h("div", { class: "hud-progress", dataset: tone && tone !== "accent" ? { tone } : undefined },
    (label || showValue) ? h("div", { class: "hud-progress-head" }, label ? el("span", "hud-truncate", label) : null, valEl) : null,
    h("div", { class: "hud-progress-track" }, fill));
  const sync = () => {
    root.classList.toggle("indeterminate", indet);
    fill.style.transform = indet ? "" : `scaleX(${clamp(cur / Math.max(1e-6, max), 0, 1).toFixed(4)})`;
    if (valEl) patchText(valEl, indet ? "处理中…" : format(cur, max));
  };
  sync();
  return {
    el: root, getValue: () => cur,
    setValue(v) { cur = clamp(Number(v) || 0, 0, max); indet = false; sync(); },
    setIndeterminate(f) { indet = Boolean(f); sync(); },
    setTone(t) { tone = t || "accent"; if (tone === "accent") delete root.dataset.tone; else root.dataset.tone = tone; },
  };
}

export function createProgressRing(opts = {}) {
  const { value: initVal = 0, max = 100, size = 48, strokeWidth = 4, indeterminate: initIndet = false, tone: initTone = "accent", showValue = true, label = "" } = opts;
  let cur = clamp(initVal, 0, max), indet = Boolean(initIndet);
  const r = (size - strokeWidth) * 0.5, c = 2 * Math.PI * r, cx = size * 0.5;
  const fg = svgEl("circle", { cx, cy: cx, r: r.toFixed(2), fill: "none", stroke: "var(--hud-prog-color, var(--hud-accent))", "stroke-width": strokeWidth, "stroke-linecap": "round", "stroke-dasharray": c.toFixed(2), class: "hud-ring-fg" });
  const svg = svgEl("svg", { viewBox: `0 0 ${size} ${size}`, class: "hud-ring-svg" },
    svgEl("circle", { cx, cy: cx, r: r.toFixed(2), fill: "none", stroke: "var(--hud-border-strong)", "stroke-width": strokeWidth }), fg);
  const valEl = showValue ? el("span", "hud-num hud-ring-val") : null;
  const wrap = h("div", { class: "hud-ring-wrap", dataset: initTone && initTone !== "accent" ? { tone: initTone } : undefined },
    h("div", { class: "hud-ring-box", style: { width: `${size}px`, height: `${size}px` } }, svg, valEl),
    label ? el("span", "hud-ring-label", label) : null);
  const sync = () => {
    wrap.classList.toggle("indeterminate", indet);
    const ratio = clamp(cur / Math.max(1e-6, max), 0, 1);
    fg.style.strokeDashoffset = (c * (indet ? 0.72 : 1 - ratio)).toFixed(2);
    if (valEl) patchText(valEl, indet ? "" : `${Math.round(ratio * 100)}%`);
  };
  sync();
  return {
    el: wrap, getValue: () => cur,
    setValue(v) { cur = clamp(Number(v) || 0, 0, max); indet = false; sync(); },
    setIndeterminate(f) { indet = Boolean(f); sync(); },
    setTone(t) { if (!t || t === "accent") delete wrap.dataset.tone; else wrap.dataset.tone = t; },
  };
}

export function createSpinner(opts = {}) {
  const { variant = "ring", size = 16, label = "" } = opts;
  const graphic = variant === "dots"
    ? h("span", { class: "hud-spinner-dots" }, el("i"), el("i"), el("i"))
    : svgEl("svg", { viewBox: "0 0 20 20", class: "hud-spinner-svg", style: `width:${size}px;height:${size}px` },
      svgEl("circle", { cx: 10, cy: 10, r: 7.5, fill: "none", stroke: "var(--hud-border-strong)", "stroke-width": 2.2 }),
      svgEl("circle", { cx: 10, cy: 10, r: 7.5, fill: "none", stroke: "var(--hud-accent)", "stroke-width": 2.2, "stroke-linecap": "round", "stroke-dasharray": "32 48" }));
  return { el: h("span", { class: "hud-spinner-wrap" }, graphic, label ? el("span", "hud-spinner-label", label) : null) };
}

export function createRollingNumber(opts = {}) {
  const { value: initVal = 0, decimals = 0, minDigits = 3, padZero = true, prefix = "", suffix = "", size = "md", drum = true, variant = drum ? "drum" : "fade", direction = "value" } = opts;
  let cur = Number(initVal) || 0, slots = [];
  const stepPct = 100 / 30, trackWrap = el("span", "hud-odo-digits");
  const root = h("span", { class: `hud-odo size-${size} ${variant === "fade" ? "fade" : "drum"}` },
    prefix ? el("span", "hud-odo-affix", prefix) : null, trackWrap, suffix ? el("span", "hud-odo-affix", suffix) : null);

  const fmt = (v) => {
    const [ip, dp] = Math.abs(v).toFixed(decimals).split(".");
    return (v < 0 ? "-" : "") + (padZero ? ip.padStart(minDigits, "0") : ip) + (dp !== undefined ? `.${dp}` : "");
  };
  const setRow = (slot, rowIdx, instant = false) => {
    slot.row = rowIdx;
    if (instant) slot.strip.style.transition = "none";
    slot.strip.style.transform = `translate3d(0, ${(-rowIdx * stepPct).toFixed(4)}%, 0)`;
    if (instant) { void slot.strip.offsetHeight; slot.strip.style.transition = ""; }
  };
  const makeDigit = (ch) => {
    const strip = el("span", "hud-odo-strip");
    for (let b = 0; b < 3; b++) for (let d = 0; d <= 9; d++) strip.append(el("span", "hud-odo-cell", String(d)));
    const dVal = Number(ch) || 0, slot = { type: "digit", el: h("span", { class: "hud-odo-col" }, strip), strip, digit: dVal, row: 10 + dVal };
    strip.style.transform = `translate3d(0, ${(-slot.row * stepPct).toFixed(4)}%, 0)`;
    strip.addEventListener("transitionend", () => { if (slot.row !== 10 + slot.digit) setRow(slot, 10 + slot.digit, true); });
    return slot;
  };
  const render = (v, immediate = false) => {
    const prev = cur; cur = Number(v) || 0;
    const chars = Array.from(fmt(cur));
    const same = slots.length === chars.length && chars.every((ch, i) => (ch >= "0" && ch <= "9" ? slots[i].type === "digit" : slots[i].type === "static" && slots[i].ch === ch));
    if (!same) {
      slots = chars.map((ch) => (ch >= "0" && ch <= "9" ? makeDigit(ch) : { type: "static", el: el("span", "hud-odo-static", ch), ch }));
      trackWrap.replaceChildren(...slots.map((s) => s.el));
      return;
    }
    const dirSign = cur >= prev ? 1 : -1;
    chars.forEach((ch, i) => {
      const slot = slots[i];
      if (slot.type !== "digit") return;
      const nextD = Number(ch); if (nextD === slot.digit) return;
      const oldD = slot.digit; slot.digit = nextD;
      if (immediate) { setRow(slot, 10 + nextD, true); return; }
      if (slot.row < 10 || slot.row >= 20) setRow(slot, 10 + oldD, true);
      let delta = nextD - oldD;
      if (direction === "shortest") { if (delta > 5) delta -= 10; else if (delta < -5) delta += 10; }
      else if (dirSign > 0 && delta < 0) delta += 10;
      else if (dirSign < 0 && delta > 0) delta -= 10;
      setRow(slot, slot.row + delta, false);
    });
  };
  render(cur, true);
  return { el: root, getValue: () => cur, setValue(v, { immediate = false } = {}) { render(v, immediate); } };
}

export function createPresetBar(opts = {}) {
  const { presets: initPresets = [], value = null, dirty: initDirty = false, placeholder = "选择预设…", onSelect = null, onSave = null, onSaveAs = null, onImport = null, onExport = null, onReset = null, onDelete = null } = opts;
  const mapList = (arr) => arr.map((p, i) => ({ id: p.id ?? `preset-${i}`, name: p.name ?? `Preset ${i + 1}`, group: p.group ?? "", data: p.data ?? {}, builtin: Boolean(p.builtin) }));
  let list = mapList(initPresets), activeId = value ?? list[0]?.id ?? null, isDirty = Boolean(initDirty), syncOpenList = null;

  const getActive = () => list.find((p) => p.id === activeId) || list[0] || null;
  const groupTag = el("span", "hud-preset-group-tag"), nameSpan = el("span", "hud-preset-name"), dirtyDot = el("span", "hud-preset-dirty", "*");
  const prevBtn = h("button", { type: "button", class: "hud-btn icon-only xs hud-preset-nav", "aria-label": "上一个预设", onClick: () => stepPreset(-1) }, createIcon("chevronLeft", 13));
  const nextBtn = h("button", { type: "button", class: "hud-btn icon-only xs hud-preset-nav", "aria-label": "下一个预设", onClick: () => stepPreset(1) }, createIcon("chevronRight", 13));
  const saveBtn = h("button", { type: "button", class: "hud-btn icon-only xs hud-preset-save", "aria-label": "保存预设", onClick: () => { const c = getActive(); if (!c) return; isDirty = false; syncUi(); onSave?.(c); } }, createIcon("save", 13));
  const moreBtn = h("button", { type: "button", class: "hud-btn icon-only xs hud-preset-more", "aria-label": "预设管理操作" }, createIcon("more", 13));
  const triggerBtn = h("button", { type: "button", class: "hud-preset-trigger" }, groupTag, nameSpan, dirtyDot, createIcon("chevronDown", { size: 12, className: "hud-preset-caret" }));
  const root = h("div", { class: "hud-preset-bar" }, prevBtn, triggerBtn, nextBtn, saveBtn, moreBtn);

  const tips = [
    attachTooltip(prevBtn, { title: "上一个预设", group: "preset-bar" }),
    attachTooltip(nextBtn, { title: "下一个预设", group: "preset-bar" }),
    attachTooltip(saveBtn, { title: "保存当前预设", description: "覆盖当前选中的预设参数", shortcut: "Ctrl+S", group: "preset-bar" }),
    attachTooltip(moreBtn, { title: "预设管理", description: "另存、复制、导入/导出 JSON 或重置", group: "preset-bar" }),
  ];

  const syncUi = () => {
    const cur = getActive();
    activeId = cur ? cur.id : activeId;
    patchText(nameSpan, cur ? cur.name : placeholder);
    patchText(groupTag, cur?.group || "");
    groupTag.style.display = cur?.group ? "" : "none";
    dirtyDot.classList.toggle("is-visible", isDirty);
    saveBtn.classList.toggle("is-dirty", isDirty);
    prevBtn.disabled = nextBtn.disabled = list.length <= 1;
    syncOpenList?.();
  };
  const selectById = (id, emit = true) => {
    const found = list.find((p) => p.id === id); if (!found) return;
    activeId = found.id; isDirty = false; syncUi(); if (emit) onSelect?.(found);
  };
  const stepPreset = (delta) => {
    if (list.length <= 1) return;
    const idx = Math.max(0, list.findIndex((p) => p.id === activeId));
    selectById(list[(idx + delta + list.length) % list.length].id, true);
  };
  const stepWheel = createWheelStepper((s) => stepPreset(s));
  const handleWheel = (e) => { if (list.length > 1 && e.deltaY) { e.preventDefault(); e.stopPropagation(); stepWheel(e); } };
  triggerBtn.addEventListener("wheel", handleWheel, { passive: false });

  const openSaveAs = () => {
    const cur = getActive();
    const nameInput = h("input", { type: "text", class: "hud-input", placeholder: "输入新预设名称…", value: cur ? `${cur.name} Copy` : "New Preset" });
    const groupInput = h("input", { type: "text", class: "hud-input", placeholder: "分组名称（可选，如 User / Studio）", value: cur?.group || "User" });
    const modal = openModal({
      title: "另存为新预设",
      body: h("div", { class: "hud-preset-modal-form" },
        h("div", { class: "hud-preset-field" }, el("label", "hud-preset-field-label", "预设名称"), nameInput),
        h("div", { class: "hud-preset-field" }, el("label", "hud-preset-field-label", "所属分组"), groupInput)),
      actions: [
        { label: "取消", onClick: () => modal.close() },
        {
          label: "保存预设", accent: true,
          onClick: () => {
            const name = nameInput.value.trim(); if (!name) return;
            const group = groupInput.value.trim();
            if (onSaveAs) { const c = onSaveAs(name, group, cur); if (c?.id) { list.push(c); selectById(c.id, false); } }
            else { const c = { id: `user-${Date.now().toString(36)}`, name, group, data: cur ? JSON.parse(JSON.stringify(cur.data ?? {})) : {}, builtin: false }; list.push(c); selectById(c.id, true); }
            modal.close();
          },
        },
      ],
    });
    requestAnimationFrame(() => { nameInput.focus(); nameInput.select(); });
  };
  const exportJson = () => {
    const cur = getActive(); if (!cur) return;
    if (onExport) { onExport(cur); return; }
    const url = URL.createObjectURL(new Blob([JSON.stringify(cur, null, 2)], { type: "application/json" }));
    h("a", { href: url, download: `${cur.name.replace(/[^\w\u4e00-\u9fa5-]+/g, "_")}.json` }).click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  };
  const importJson = () => {
    const inp = h("input", { type: "file", accept: ".json,application/json", onChange: () => {
      const f = inp.files?.[0]; if (!f) return;
      const rd = new FileReader();
      rd.onload = () => {
        try {
          const parsed = JSON.parse(String(rd.result || "{}"));
          if (onImport) { onImport(parsed); return; }
          let last = null;
          for (const it of (Array.isArray(parsed) ? parsed : [parsed])) {
            if (!it || typeof it !== "object") continue;
            last = { id: it.id && !list.some((x) => x.id === it.id) ? it.id : `imp-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 5)}`, name: it.name || f.name.replace(/\.json$/i, ""), group: it.group || "Imported", data: it.data ?? it, builtin: false };
            list.push(last);
          }
          if (last) selectById(last.id, true);
        } catch {}
      };
      rd.readAsText(f);
    } });
    inp.click();
  };

  moreBtn.addEventListener("click", (e) => {
    e.stopPropagation();
    const cur = getActive(), rect = moreBtn.getBoundingClientRect();
    const menuItems = [
      { label: "另存为新预设…", icon: "save", onSelect: openSaveAs },
      { label: "复制当前预设", icon: "copy", disabled: !cur, onSelect: () => { if (!cur) return; const dup = { id: `dup-${Date.now().toString(36)}`, name: `${cur.name} (副本)`, group: cur.group || "User", data: JSON.parse(JSON.stringify(cur.data ?? {})), builtin: false }; list.push(dup); selectById(dup.id, true); } },
      { type: "separator" },
      { label: "导入 JSON 预设…", icon: "upload", onSelect: importJson },
      { label: "导出当前 JSON", icon: "download", disabled: !cur, onSelect: exportJson },
      { type: "separator" },
      { label: "重置为预设默认值", icon: "reset", disabled: !cur, onSelect: () => { if (!cur) return; isDirty = false; syncUi(); (onReset || onSelect)?.(cur); } },
    ];
    if (cur && !cur.builtin) {
      menuItems.push({ label: "删除此用户预设", icon: "trash", danger: true, onSelect: () => {
        const idx = list.findIndex((p) => p.id === cur.id); if (idx >= 0) list.splice(idx, 1);
        onDelete?.(cur); const fb = list[Math.max(0, idx - 1)] || list[0] || null;
        activeId = fb?.id ?? null; isDirty = false; syncUi(); if (fb) onSelect?.(fb);
      } });
    }
    showContextMenu(rect.left, rect.bottom + 4, menuItems);
  });

  createPopover(triggerBtn, ({ close }) => {
    let filtered = [], hiIndex = 0;
    const listEl = el("div", "hud-preset-list");
    const searchInput = h("input", { type: "search", class: "hud-preset-search", placeholder: "搜索预设或分组…", onInput: () => renderList(searchInput.value) });
    const panel = h("div", { class: "hud-preset-menu" }, h("div", { class: "hud-preset-search-wrap" }, createIcon("search", 13), searchInput), listEl);

    const renderList = (query = "") => {
      const q = query.trim().toLowerCase();
      filtered = list.filter((p) => !q || p.name.toLowerCase().includes(q) || (p.group || "").toLowerCase().includes(q));
      listEl.replaceChildren();
      if (!filtered.length) { listEl.append(el("div", "hud-preset-empty", "未找到匹配的预设")); return; }
      hiIndex = Math.max(0, filtered.findIndex((p) => p.id === activeId));
      const groups = new Map();
      for (const p of filtered) { const g = p.group || ""; if (!groups.has(g)) groups.set(g, []); groups.get(g).push(p); }
      let flatIdx = 0;
      for (const [gName, gItems] of groups) {
        if (gName) listEl.append(el("div", "hud-preset-group-hdr", gName));
        for (const p of gItems) {
          const rIdx = flatIdx++;
          const row = h("button", {
            type: "button", class: "hud-preset-item" + (p.id === activeId ? " is-active" : "") + (rIdx === hiIndex ? " is-hi" : ""),
            dataset: { idx: String(rIdx), presetId: String(p.id) },
            onPointerenter: () => { hiIndex = rIdx; listEl.querySelectorAll(".hud-preset-item").forEach((n) => n.classList.toggle("is-hi", Number(n.dataset.idx) === hiIndex)); },
            onClick: () => { selectById(p.id, true); close(); },
          }, h("span", { class: "hud-preset-check" }, p.id === activeId ? createIcon("check", 12) : null),
            el("span", "hud-preset-item-name", p.name), p.builtin ? el("span", "hud-preset-item-tag", "内置") : null);
          listEl.append(row);
        }
      }
    };
    searchInput.addEventListener("keydown", (e) => {
      if (!filtered.length) return;
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault(); hiIndex = (hiIndex + (e.key === "ArrowDown" ? 1 : -1) + filtered.length) % filtered.length;
        listEl.querySelectorAll(".hud-preset-item").forEach((n) => { const on = Number(n.dataset.idx) === hiIndex; n.classList.toggle("is-hi", on); if (on) n.scrollIntoView({ block: "nearest" }); });
      } else if (e.key === "Enter" && filtered[hiIndex]) { e.preventDefault(); selectById(filtered[hiIndex].id, true); close(); }
    });
    renderList("");
    syncOpenList = () => {
      if (!panel.isConnected) { syncOpenList = null; return; }
      const nextHi = filtered.findIndex((p) => p.id === activeId); if (nextHi >= 0) hiIndex = nextHi;
      listEl.querySelectorAll(".hud-preset-item").forEach((row) => {
        const isAct = row.dataset.presetId === String(activeId), isHi = Number(row.dataset.idx) === hiIndex;
        row.classList.toggle("is-active", isAct); row.classList.toggle("is-hi", isHi);
        const ck = row.querySelector(".hud-preset-check");
        if (ck) { if (isAct && !ck.firstElementChild) ck.append(createIcon("check", 12)); else if (!isAct && ck.firstElementChild) ck.replaceChildren(); }
        if (isAct) row.scrollIntoView?.({ block: "nearest" });
      });
    };
    panel.addEventListener("wheel", (e) => { if (listEl.scrollHeight <= listEl.clientHeight + 2) handleWheel(e); }, { passive: false });
    requestAnimationFrame(() => searchInput.focus());
    return panel;
  }, { align: "left" });

  syncUi();
  return {
    el: root, getActive, getPresets: () => [...list],
    setActive(id, { silent = false } = {}) { selectById(id, !silent); },
    setDirty(f) { isDirty = Boolean(f); syncUi(); },
    setPresets(next, nextId = null) { list = mapList(next); if (nextId !== null) activeId = nextId; syncUi(); },
    destroy() { tips.forEach((t) => t.destroy()); },
  };
}

export function createHotkeySheet(opts = {}) {
  const { title = "快捷键速查", groups = [], bindQuestionMark = true } = opts;
  let activeModal = null;
  const open = () => {
    if (activeModal) { activeModal.close(); return; }
    const grid = el("div", "hud-hotkeys-grid");
    const searchInput = h("input", { type: "search", class: "hud-preset-search", placeholder: "按功能或按键搜索快捷键…", onInput: () => render(searchInput.value) });
    const render = (q = "") => {
      const needle = q.trim().toLowerCase();
      grid.replaceChildren();
      let total = 0;
      for (const g of groups) {
        const items = (g.items || []).filter((it) => !needle || (it.label || "").toLowerCase().includes(needle) || (it.shortcut || "").toLowerCase().includes(needle) || (g.title || "").toLowerCase().includes(needle));
        if (!items.length) continue;
        total += items.length;
        grid.append(h("div", { class: "hud-hotkeys-group" },
          el("div", "hud-hotkeys-group-title", g.title || "通用"),
          items.map((it) => {
            const parts = String(it.shortcut || "").split(/\s*\/\s*/).filter(Boolean);
            return h("div", { class: "hud-hotkeys-row" }, el("span", "hud-hotkeys-label", it.label || ""),
              h("span", { class: "hud-hotkeys-keys" }, parts.flatMap((p, i) => (i > 0 ? [el("span", "hud-hotkeys-sep", "/"), el("kbd", "hud-kbd", formatShortcut(p))] : [el("kbd", "hud-kbd", formatShortcut(p))]))));
          }),
        ));
      }
      if (!total) grid.append(el("div", "hud-preset-empty", "未找到匹配的快捷键"));
    };
    render("");
    activeModal = openModal({
      title, width: 560, onClose: () => { activeModal = null; },
      body: h("div", { class: "hud-hotkeys" }, h("div", { class: "hud-preset-search-wrap" }, createIcon("search", 13), searchInput), grid),
      actions: [{ label: "关闭 (Esc)", onClick: () => activeModal?.close() }],
    });
    requestAnimationFrame(() => searchInput.focus());
  };
  const onKeyDown = (e) => { if (bindQuestionMark && e.key === "?" && !e.ctrlKey && !e.metaKey && !e.altKey && !isEditableElement(e.target)) { e.preventDefault(); open(); } };
  if (bindQuestionMark && typeof window !== "undefined") window.addEventListener("keydown", onKeyDown);
  return {
    open, close: () => activeModal?.close(), isOpen: () => Boolean(activeModal),
    destroy() { activeModal?.close(); if (bindQuestionMark && typeof window !== "undefined") window.removeEventListener("keydown", onKeyDown); },
  };
}

export function createTaskQueue(opts = {}) {
  const { tasks: initTasks = [], onCancel = null, onRetry = null, onClearCompleted = null } = opts;
  const taskMap = new Map(), barHandles = new Map();
  for (const t of initTasks) if (t?.id) taskMap.set(t.id, { status: "running", progress: 0, ...t });
  let listContainer = null;
  const badgeIcon = el("span", "hud-taskq-icon"), badgeText = el("span", "hud-taskq-text", "空闲");
  const trigger = h("button", { type: "button", class: "hud-taskq-trigger" }, badgeIcon, badgeText);

  const syncTrigger = () => {
    const all = [...taskMap.values()], running = all.filter((t) => t.status === "running"), failed = all.filter((t) => t.status === "error");
    badgeIcon.replaceChildren();
    trigger.classList.toggle("is-busy", running.length > 0);
    trigger.classList.toggle("is-error", running.length === 0 && failed.length > 0);
    if (running.length > 0) {
      badgeIcon.append(createSpinner({ variant: "ring", size: 12 }).el);
      patchText(badgeText, `${running.length} 个任务 · ${Math.round(running.reduce((s, t) => s + clamp(Number(t.progress ?? 0), 0, 100), 0) / running.length)}%`);
    } else if (failed.length > 0) { badgeIcon.append(createIcon("activity", 12)); patchText(badgeText, `${failed.length} 个任务失败`); }
    else { badgeIcon.append(createIcon("check", 12)); patchText(badgeText, all.length ? `已完成 (${all.length})` : "后台空闲"); }
  };
  const renderList = () => {
    if (!listContainer) return;
    listContainer.replaceChildren(); barHandles.clear();
    const all = [...taskMap.values()];
    if (!all.length) { listContainer.append(el("div", "hud-preset-empty", "当前没有后台任务")); return; }
    for (const t of all) {
      const pb = t.status === "running" ? createProgressBar({ value: t.progress ?? 0, indeterminate: t.indeterminate === true, showValue: false }) : null;
      if (pb) barHandles.set(t.id, pb);
      const actBtn = t.status === "running"
        ? h("button", { type: "button", class: "hud-btn hud-taskq-mini", text: "取消", onClick: () => { t.status = "canceled"; syncTrigger(); renderList(); onCancel?.(t.id, t); } })
        : (t.status === "error" || t.status === "canceled")
          ? h("button", { type: "button", class: "hud-btn hud-taskq-mini", text: "重试", onClick: () => { t.status = "running"; t.progress = 0; syncTrigger(); renderList(); onRetry?.(t.id, t); } }) : null;
      listContainer.append(h("div", { class: `hud-taskq-item is-${t.status || "running"}` },
        h("div", { class: "hud-taskq-item-top" }, el("span", "hud-taskq-item-title", t.title || t.id),
          el("span", "hud-taskq-item-status", t.status === "done" ? "完成" : t.status === "error" ? "失败" : t.status === "canceled" ? "已取消" : `${Math.round(t.progress ?? 0)}%`)),
        t.detail ? el("div", "hud-taskq-item-detail", t.detail) : null, pb?.el,
        actBtn ? h("div", { class: "hud-taskq-item-acts" }, actBtn) : null));
    }
  };
  const pop = createPopover(trigger, () => {
    listContainer = el("div", "hud-taskq-list");
    const panel = h("div", { class: "hud-taskq-pop" },
      h("div", { class: "hud-taskq-pop-head" }, el("span", "hud-taskq-pop-title", "后台任务队列"),
        h("button", { type: "button", class: "hud-btn hud-taskq-mini", text: "清理已完成", onClick: () => {
          for (const [id, t] of [...taskMap.entries()]) if (t.status !== "running") taskMap.delete(id);
          syncTrigger(); renderList(); onClearCompleted?.();
        } })), listContainer);
    renderList(); return panel;
  }, { align: "right", onClose() { listContainer = null; barHandles.clear(); } });
  const tip = attachTooltip(trigger, { title: "后台任务队列", description: "查看着色器编译、音频渲染与资产导出进度" });
  syncTrigger();
  return {
    el: trigger,
    upsertTask(task) {
      if (!task?.id) return;
      const prev = taskMap.get(task.id), next = { status: "running", progress: 0, ...prev, ...task };
      taskMap.set(task.id, next); syncTrigger();
      if (prev && prev.status === next.status && next.status === "running" && barHandles.has(task.id)) {
        barHandles.get(task.id).setValue(next.progress ?? 0);
        const stEl = listContainer?.querySelectorAll(".hud-taskq-item")[[...taskMap.keys()].indexOf(task.id)]?.querySelector(".hud-taskq-item-status");
        if (stEl) patchText(stEl, `${Math.round(next.progress ?? 0)}%`);
      } else if (listContainer) renderList();
    },
    removeTask(id) { taskMap.delete(id); syncTrigger(); if (listContainer) renderList(); },
    getTasks: () => [...taskMap.values()].map((t) => ({ ...t })),
    open: () => pop.open(), close: () => pop.close(),
    destroy() { pop.close(); tip.destroy(); },
  };
}

export function createEmptyState(opts = {}) {
  const { icon = "inbox", title = "暂无内容", description = "", actions = [], compact = false } = opts;
  return {
    el: h("div", { class: "hud-empty" + (compact ? " is-compact" : "") },
      icon ? h("div", { class: "hud-empty-icon" }, createIcon(icon, compact ? 18 : 24)) : null,
      title ? el("div", "hud-empty-title", title) : null,
      description ? el("div", "hud-empty-desc", description) : null,
      actions.length ? h("div", { class: "hud-empty-actions" }, actions.map((a) => h("button", {
        type: "button", class: "hud-btn" + (a.accent ? " accent" : ""), onClick: () => a.onClick?.(),
      }, a.icon ? createIcon(a.icon, 13) : null, el("span", "", a.label || "操作")))) : null),
  };
}

/* ==========================================================================
 * 20. v3.0 High-Frequency Tool Widgets (ChainToggle, SplitButton, Combobox,
 *     ToggleGroup, ConfirmPopover, AlertBanner, Drawer, OverflowToolbar, HotkeyRecorder)
 * ========================================================================== */

/** Proportional / axis lock chain button (used standalone or inside createVectorInput). */
export function createChainToggle(opts = {}) {
  const { linked: initLinked = true, title = "切换等比联动锁定", size = 13, onChange = null } = opts;
  let linked = Boolean(initLinked);
  const btn = h("button", {
    type: "button", class: "hud-btn sm icon-only hud-chain-btn" + (linked ? " active" : ""),
    title, "aria-label": title, "aria-pressed": String(linked),
    onClick: () => setLinked(!linked),
  });
  const sync = () => {
    btn.classList.toggle("active", linked);
    btn.setAttribute("aria-pressed", String(linked));
    setButtonIcon(btn, linked ? "link" : "unlink", "", size);
  };
  const setLinked = (v, { silent = false } = {}) => { linked = Boolean(v); sync(); if (!silent) onChange?.(linked); };
  sync();
  return { el: btn, isLinked: () => linked, setLinked };
}

/** Primary action button paired with an attached dropdown menu chevron. */
export function createSplitButton(opts = {}) {
  const { label = "执行", icon = "", variant = "", size = "sm", items = [], title = "", onClick = null } = opts;
  const mainBtn = h("button", {
    type: "button", class: `hud-btn ${size}${variant ? " " + variant : ""} hud-split-main`,
    title: title || label, onClick: (e) => onClick?.(e),
  }, icon ? createIcon(icon, 13) : null, el("span", "", label));
  const dropBtn = h("button", {
    type: "button", class: `hud-btn ${size}${variant ? " " + variant : ""} icon-only hud-split-caret`,
    "aria-haspopup": "menu", "aria-expanded": "false", "aria-label": `${label} 更多操作`,
    onClick: (e) => {
      e.stopPropagation();
      const r = root.getBoundingClientRect();
      const menu = showContextMenu(r.left, r.bottom + 4, items);
      if (menu) {
        dropBtn.setAttribute("aria-expanded", "true");
        menu.__onClose = () => dropBtn.setAttribute("aria-expanded", "false");
      }
    },
  }, createIcon("chevronDown", 12));
  const root = h("div", { class: "hud-split-btn" }, mainBtn, dropBtn);
  return { el: root, mainBtn, dropBtn, setLabel(t) { mainBtn.lastChild.textContent = t; } };
}

/** Searchable, grouped Combobox with wheel sync, optional thumbnails, debounced cycling, and keyboard nav. */
export function createCombobox(opts = {}) {
  const {
    id = "", title = "", className = "", options: initOpts = [], value: initVal = null,
    placeholder = "选择或搜索…", searchPlaceholder = "输入关键词筛选…", creatable = false,
    width = "", size = "", minPopupWidth = 220, showThumb = false, onThumbClick = null,
    wheelWrap = false, wheelDebounceMs = 0, onWheelPreview = null,
    onChange = null, onCreate = null,
  } = opts;
  const normOpts = (arr) => (arr || []).map((o) => (
    typeof o === "string"
      ? { value: o, label: o, shortLabel: "", group: "", thumb: "", keywords: "" }
      : {
          value: String(o.value),
          label: String(o.label ?? o.value),
          shortLabel: o.shortLabel ? String(o.shortLabel) : "",
          group: o.group || "",
          thumb: o.thumb || "",
          keywords: o.keywords || "",
        }
  ));
  let items = normOpts(initOpts), selectedVal = initVal !== null ? String(initVal) : (items[0]?.value ?? "");
  const indexText = (o) => `${o.label} ${o.shortLabel} ${o.value} ${o.group} ${o.keywords}`;
  let searchIdx = createSearchIndex(items, indexText), syncOpen = null, wheelTimer = null;

  const lbl = el("span", "hud-select-label");
  const leadThumb = showThumb
    ? h("img", { class: "hud-combo-lead-thumb hud-hidden-el", alt: "", title: onThumbClick ? "点击展开缩略图图鉴" : undefined })
    : null;
  if (leadThumb) {
    leadThumb.addEventListener("error", () => leadThumb.classList.add("hud-hidden-el"));
    if (onThumbClick) {
      leadThumb.classList.add("is-clickable");
      leadThumb.addEventListener("click", (e) => { e.preventDefault(); e.stopPropagation(); onThumbClick(selectedVal); });
    }
  }
  const szCls = size === "sm" || size === "xs" ? ` ${size}` : "";
  const trigger = h("button", {
    type: "button", id: id || undefined,
    class: `hud-select-btn hud-combobox-btn${szCls}${className ? ` ${className}` : ""}`,
    title: title || undefined, dataset: title ? { hudTipMode: "explicit" } : undefined,
    "aria-haspopup": "listbox", "aria-expanded": "false",
    style: width ? { width } : undefined,
  }, leadThumb, lbl, createIcon("chevronDown", { size: 12, className: "hud-select-caret" }));

  const syncLabel = () => {
    const cur = items.find((o) => o.value === selectedVal);
    patchText(lbl, cur ? (cur.shortLabel || cur.label) : placeholder);
    if (!title) trigger.title = cur ? cur.label : placeholder;
    else if (cur && cur.shortLabel && cur.shortLabel !== cur.label) trigger.dataset.hudTip = `${cur.label} · ${title}`;
    if (leadThumb) {
      if (cur?.thumb) {
        if (leadThumb.dataset.src !== cur.thumb) { leadThumb.dataset.src = cur.thumb; leadThumb.src = cur.thumb; }
        leadThumb.classList.remove("hud-hidden-el");
      } else {
        leadThumb.classList.add("hud-hidden-el");
      }
    }
  };
  const emitNow = () => onChange?.(selectedVal, items.find((o) => o.value === selectedVal) || null);
  const setVal = (v, emit = true, { debounce = false } = {}) => {
    const s = String(v);
    if (s === selectedVal) return;
    selectedVal = s; syncLabel(); syncOpen?.();
    if (wheelTimer !== null) { clearTimeout(wheelTimer); wheelTimer = null; }
    if (!emit) return;
    if (debounce && wheelDebounceMs > 0) {
      const idx = Math.max(0, items.findIndex((o) => o.value === selectedVal));
      onWheelPreview?.(items[idx] || null, idx, items.length);
      wheelTimer = setTimeout(() => { wheelTimer = null; emitNow(); }, wheelDebounceMs);
    } else {
      emitNow();
    }
  };
  const stepWheel = createWheelStepper((step) => {
    if (items.length <= 1 || trigger.disabled) return;
    const idx = Math.max(0, items.findIndex((o) => o.value === selectedVal));
    const nextIdx = wheelWrap ? ((idx + step) % items.length + items.length) % items.length : clamp(idx + step, 0, items.length - 1);
    setVal(items[nextIdx].value, true, { debounce: true });
  });
  trigger.addEventListener("wheel", (e) => { if (items.length > 1 && !trigger.disabled) { e.preventDefault(); e.stopPropagation(); stepWheel(e); } }, { passive: false });

  createPopover(trigger, ({ close }) => {
    let filtered = [], hi = 0;
    const listEl = el("div", "hud-preset-list hud-scroll");
    const inp = h("input", { type: "search", class: "hud-preset-search", placeholder: searchPlaceholder, onInput: () => { hi = 0; render(); } });
    const panel = h("div", { class: "hud-preset-menu hud-combobox-pop", style: { minWidth: `${minPopupWidth}px` } },
      h("div", { class: "hud-preset-search-wrap" }, createIcon("search", 13), inp), listEl);
    const syncHi = () => {
      listEl.querySelectorAll(".hud-preset-item").forEach((n) => {
        const isHi = Number(n.dataset.idx) === hi;
        n.classList.toggle("is-hi", isHi);
        if (isHi) n.scrollIntoView?.({ block: "nearest" });
      });
    };
    const render = () => {
      const rawQ = inp.value.trim();
      filtered = searchIdx.filter(rawQ);
      listEl.replaceChildren();
      if (!filtered.length && !creatable) { listEl.append(el("div", "hud-preset-empty", "无匹配项")); return; }
      hi = clamp(hi, 0, Math.max(0, filtered.length - 1));
      const groups = new Map();
      for (const o of filtered) { if (!groups.has(o.group)) groups.set(o.group, []); groups.get(o.group).push(o); }
      let flat = 0;
      for (const [g, arr] of groups) {
        if (g) listEl.append(el("div", "hud-preset-group-hdr", g));
        for (const o of arr) {
          const rIdx = flat++, isAct = o.value === selectedVal;
          const th = o.thumb ? h("img", { class: "hud-combo-opt-thumb", loading: "lazy", alt: "", src: o.thumb }) : null;
          if (th) th.addEventListener("error", () => th.remove());
          listEl.append(h("button", {
            type: "button", class: "hud-preset-item" + (isAct ? " is-active" : "") + (rIdx === hi ? " is-hi" : ""),
            dataset: { idx: String(rIdx), val: o.value }, title: o.label,
            onPointerenter: () => { hi = rIdx; listEl.querySelectorAll(".hud-preset-item").forEach((n) => n.classList.toggle("is-hi", Number(n.dataset.idx) === hi)); },
            onClick: () => { setVal(o.value, true); close(); },
          }, h("span", { class: "hud-preset-check" }, isAct ? createIcon("check", 12) : null), th, el("span", "hud-preset-item-name", o.label)));
        }
      }
      if (creatable && rawQ && !items.some((o) => o.label.toLowerCase() === rawQ.toLowerCase())) {
        listEl.append(h("button", {
          type: "button", class: "hud-preset-item hud-combobox-create",
          onClick: () => {
            const added = { value: rawQ, label: rawQ, shortLabel: "", group: "", thumb: "", keywords: "" };
            items.push(added); searchIdx = createSearchIndex(items, indexText);
            onCreate?.(added); setVal(added.value, true); close();
          },
        }, createIcon("plus", 12), el("span", "hud-preset-item-name", `新建 “${rawQ}”`)));
      }
    };
    inp.addEventListener("keydown", (e) => {
      e.stopPropagation();
      if (e.key === "ArrowDown" && filtered.length) { e.preventDefault(); hi = (hi + 1) % filtered.length; syncHi(); }
      else if (e.key === "ArrowUp" && filtered.length) { e.preventDefault(); hi = (hi - 1 + filtered.length) % filtered.length; syncHi(); }
      else if (e.key === "Enter" && filtered[hi]) { e.preventDefault(); setVal(filtered[hi].value, true); close(); }
    });
    panel.addEventListener("wheel", (e) => { e.stopPropagation(); if (listEl.scrollHeight <= listEl.clientHeight + 2) { e.preventDefault(); stepWheel(e); } }, { passive: false });
    syncOpen = () => { if (!panel.isConnected) { syncOpen = null; return; } render(); };
    render();
    requestAnimationFrame(() => {
      listEl.querySelector(".hud-preset-item.is-active")?.scrollIntoView?.({ block: "nearest" });
      inp.focus();
    });
    return panel;
  }, { align: "left", onOpen: () => trigger.setAttribute("aria-expanded", "true"), onClose: () => { trigger.setAttribute("aria-expanded", "false"); syncOpen = null; } });
  syncLabel();
  return {
    el: trigger, getValue: () => selectedVal, getOptions: () => items,
    setValue(v, { silent = false } = {}) { setVal(v, !silent); },
    setDisabled(dis) { trigger.disabled = Boolean(dis); },
    cancelWheelDebounce() { if (wheelTimer !== null) { clearTimeout(wheelTimer); wheelTimer = null; } },
    setOptions(next, nextVal) { items = normOpts(next); searchIdx = createSearchIndex(items, indexText); if (nextVal !== undefined) selectedVal = String(nextVal); syncLabel(); },
  };
}

/** W3C APG Toggle Group (single/multi icon toolbar or Radio Card mode with roving focus). */
export function createToggleGroup(opts = {}) {
  const { items = [], multiple = false, variant = "toolbar", value = multiple ? [] : (items[0]?.id ?? null), allowEmpty = false, onChange = null } = opts;
  const selected = new Set(multiple ? (Array.isArray(value) ? value.map(String) : []) : (value != null ? [String(value)] : []));
  const root = h("div", { class: `hud-toggle-group variant-${variant}`, role: multiple ? "group" : "radiogroup" });
  const btns = [];

  const sync = () => {
    btns.forEach((b, i) => {
      const act = selected.has(b.dataset.tid);
      b.classList.toggle("active", act);
      b.setAttribute(multiple ? "aria-pressed" : "aria-checked", String(act));
      b.tabIndex = (act || (selected.size === 0 && i === 0)) ? 0 : -1;
    });
  };
  const toggleItem = (it) => {
    const id = String(it.id);
    if (multiple) {
      if (selected.has(id)) { if (allowEmpty || selected.size > 1) selected.delete(id); } else selected.add(id);
    } else {
      if (selected.has(id)) { if (allowEmpty) selected.clear(); else return; }
      else { selected.clear(); selected.add(id); }
    }
    sync();
    onChange?.(multiple ? [...selected] : ([...selected][0] ?? null), it);
  };
  items.forEach((it, idx) => {
    const b = h("button", {
      type: "button", role: multiple ? undefined : "radio", dataset: { tid: String(it.id) },
      class: variant === "cards" ? "hud-radio-card" : ("hud-toggle-btn" + (it.icon && !it.label ? " icon-only" : "")),
      title: it.title || it.label, disabled: Boolean(it.disabled), onClick: () => toggleItem(it),
      onKeydown: (e) => {
        if (e.key === "ArrowRight" || e.key === "ArrowDown") { e.preventDefault(); const n = btns[(idx + 1) % btns.length]; n.focus(); if (!multiple) n.click(); }
        else if (e.key === "ArrowLeft" || e.key === "ArrowUp") { e.preventDefault(); const p = btns[(idx - 1 + btns.length) % btns.length]; p.focus(); if (!multiple) p.click(); }
      },
    },
      it.icon ? createIcon(it.icon, variant === "cards" ? 15 : 13) : null,
      variant === "cards"
        ? h("span", { class: "hud-radio-card-text" }, el("span", "hud-radio-card-title", it.label || ""), it.description ? el("span", "hud-radio-card-desc", it.description) : null)
        : (it.label ? el("span", "", it.label) : null));
    btns.push(b); root.append(b);
  });
  sync();
  return {
    el: root,
    getValue: () => (multiple ? [...selected] : ([...selected][0] ?? null)),
    setValue(v, { silent = false } = {}) {
      selected.clear();
      for (const x of (multiple ? (Array.isArray(v) ? v : []) : (v != null ? [v] : []))) selected.add(String(x));
      sync();
      if (!silent) onChange?.(this.getValue());
    },
  };
}

/** Lightweight anchored confirmation popover (replaces full-screen modal for inline destructive actions). */
export function createConfirmPopover(anchorEl, opts = {}) {
  const { title = "确认执行此操作？", description = "", confirmLabel = "确认", cancelLabel = "取消", danger = true, align = "right", onConfirm = null, onCancel = null } = opts;
  return createPopover(anchorEl, ({ close }) => {
    const okBtn = h("button", { type: "button", class: `hud-btn sm ${danger ? "danger" : "accent"}`, text: confirmLabel, onClick: () => { close(); onConfirm?.(); } });
    const panel = h("div", { class: "hud-confirm-pop" },
      h("div", { class: "hud-confirm-head" }, createIcon(danger ? "alertTriangle" : "info", 14), el("span", "hud-confirm-title", title)),
      description ? el("div", "hud-confirm-desc", description) : null,
      h("div", { class: "hud-confirm-foot" },
        h("button", { type: "button", class: "hud-btn sm ghost", text: cancelLabel, onClick: () => { close(); onCancel?.(); } }), okBtn));
    requestAnimationFrame(() => okBtn.focus());
    return panel;
  }, { align });
}

/** Inline semantic Alert Banner (info / ok / warn / danger) with optional action & dismiss. */
export function createAlertBanner(opts = {}) {
  const { tone = "info", title = "", description = "", actionLabel = "", onAction = null, dismissible = true, onDismiss = null } = opts;
  const iconName = tone === "ok" ? "check" : tone === "warn" ? "alertTriangle" : tone === "danger" ? "alertCircle" : "info";
  const dismiss = () => { dismissAnimated(root, 125); onDismiss?.(); };
  const root = h("div", { class: `hud-alert tone-${tone}`, role: tone === "danger" || tone === "warn" ? "alert" : "status" },
    h("span", { class: "hud-alert-icon" }, createIcon(iconName, 14)),
    h("div", { class: "hud-alert-body" }, title ? el("div", "hud-alert-title", title) : null, description ? el("div", "hud-alert-desc", description) : null),
    actionLabel && onAction ? h("button", { type: "button", class: "hud-btn xs ghost hud-alert-act", text: actionLabel, onClick: () => onAction({ dismiss }) }) : null,
    dismissible ? h("button", { type: "button", class: "hud-btn xs ghost icon-only hud-alert-close", "aria-label": "关闭提示", onClick: dismiss }, createIcon("close", 11)) : null);
  return { el: root, dismiss };
}

/** Slide-over Resizable Drawer (left / right / bottom) reusing createDragHandle pill grabber. */
export function createDrawer(opts = {}) {
  const { side = "right", title = "详情抽屉", size: initSize = 360, minSize = 240, maxSize = 640, snapPoints = null, body = null, onClose = null } = opts;
  let openState = false, curSize = clamp(initSize, minSize, maxSize), prevFocus = null;
  const isBottom = side === "bottom";
  const bodyEl = h("div", { class: "hud-drawer-sheet-body hud-scroll" }, typeof body === "string" ? el("p", "hud-wrap", body) : body);
  const applySize = (sz) => { curSize = clamp(sz, minSize, maxSize); panel.style[isBottom ? "height" : "width"] = `${Math.round(curSize)}px`; };
  const handle = createDragHandle({
    orientation: isBottom ? "horizontal" : "vertical", value: curSize, defaultValue: initSize,
    min: minSize, max: maxSize, invert: side === "right" || isBottom, snapPoints, divider: false,
    onDrag: ({ value }) => applySize(value),
  });
  const panel = h("aside", { class: `hud-drawer-sheet side-${side}`, role: "dialog", "aria-modal": "true" },
    handle.el,
    h("div", { class: "hud-drawer-sheet-head" }, el("span", "hud-drawer-sheet-title", title),
      h("button", { type: "button", class: "hud-btn ghost sm icon-only", "aria-label": "关闭抽屉", onClick: () => close() }, createIcon("close", 13))),
    bodyEl);
  const backdrop = h("div", { class: "hud-drawer-backdrop", onClick: (e) => { if (e.target === backdrop) close(); } }, panel);
  applySize(curSize);

  const onKey = (e) => { if (e.key === "Escape" && openState) { e.preventDefault(); close(); } };
  const open = () => {
    if (openState) return;
    openState = true; prevFocus = document.activeElement;
    document.body.append(backdrop);
    requestAnimationFrame(() => backdrop.classList.add("is-open"));
    window.addEventListener("keydown", onKey);
  };
  const close = () => {
    if (!openState) return;
    openState = false; window.removeEventListener("keydown", onKey);
    backdrop.classList.remove("is-open");
    dismissAnimated(backdrop, 200);
    prevFocus?.focus?.(); onClose?.();
  };
  return { el: panel, body: bodyEl, open, close, isOpen: () => openState, setSize: (v) => handle.setValue(v, { animate: true }), destroy() { close(); handle.destroy(); } };
}

/** Auto-folding Overflow Toolbar using singleton observeResize (folds excess items into `···` menu). */
export function createOverflowToolbar(opts = {}) {
  const { items = [], gap = 4 } = opts;
  const track = h("div", { class: "hud-otb-track", style: { gap: `${gap}px` } });
  let hiddenItems = [];
  const moreBtn = h("button", {
    type: "button", class: "hud-btn sm ghost icon-only hud-otb-more", title: "更多工具", "aria-label": "更多工具", style: { display: "none" },
    onClick: (e) => {
      e.stopPropagation();
      const r = moreBtn.getBoundingClientRect();
      showContextMenu(r.left, r.bottom + 4, hiddenItems.map((it) => ({ label: it.label || it.title || it.id, icon: it.icon, disabled: it.disabled, onSelect: () => it.onClick?.(it) })));
    },
  }, createIcon("more", 13));
  const root = h("div", { class: "hud-otb" }, track, moreBtn);

  const nodes = items.map((it) => {
    const b = h("button", {
      type: "button", class: `hud-btn sm${it.active ? " active" : ""}${it.icon && !it.label ? " icon-only" : ""}`,
      title: it.title || it.label, disabled: Boolean(it.disabled), onClick: () => it.onClick?.(it, b),
    }, it.icon ? createIcon(it.icon, 13) : null, it.label ? el("span", "", it.label) : null);
    track.append(b);
    return { item: it, el: b, w: 0 };
  });

  const reflow = () => {
    const avail = root.clientWidth;
    if (avail <= 0) return;
    for (const n of nodes) { n.el.style.display = ""; if (!n.w) n.w = n.el.offsetWidth || 48; }
    let used = 0, cut = nodes.length;
    for (let i = 0; i < nodes.length; i++) {
      const need = used + (i > 0 ? gap : 0) + nodes[i].w;
      const reserveMore = i < nodes.length - 1 ? 32 : 0;
      if (need + reserveMore > avail) { cut = i; break; }
      used = need;
    }
    hiddenItems = [];
    nodes.forEach((n, i) => {
      const hide = i >= cut;
      n.el.style.display = hide ? "none" : "";
      if (hide) hiddenItems.push(n.item);
    });
    moreBtn.style.display = hiddenItems.length ? "" : "none";
  };
  const unRO = observeResize(root, reflow);
  if (typeof requestAnimationFrame === "function") requestAnimationFrame(reflow);
  return { el: root, reflow, getOverflowCount: () => hiddenItems.length, destroy: unRO };
}

/** Pure helper: normalizes a KeyboardEvent into canonical combo string like "Ctrl+Shift+K". */
export function normalizeHotkeyCombo(e) {
  if (!e || !e.key) return "";
  const modNames = new Set(["Control", "Shift", "Alt", "Meta"]);
  if (modNames.has(e.key)) return "";
  const parts = [];
  if (e.ctrlKey || e.metaKey) parts.push("Ctrl");
  if (e.altKey) parts.push("Alt");
  if (e.shiftKey) parts.push("Shift");
  const k = e.key === " " ? "Space" : e.key.length === 1 ? e.key.toUpperCase() : e.key;
  parts.push(k);
  return parts.join("+");
}

/** Interactive click-to-record keyboard shortcut field with conflict detection & formatShortcut display. */
export function createHotkeyRecorder(opts = {}) {
  const { value: initVal = "", placeholder = "点击录制快捷键…", checkConflict = null, onChange = null } = opts;
  let cur = String(initVal || ""), recording = false, conflictMsg = "";
  const kbdEl = el("span", "hud-hk-val"), conflictEl = el("span", "hud-hk-conflict");
  const clrBtn = h("button", { type: "button", class: "hud-btn xs ghost icon-only", title: "清除快捷键", onClick: (e) => { e.stopPropagation(); setCombo("", true); } }, createIcon("close", 10));
  const box = h("div", { class: "hud-hk-recorder", tabIndex: 0, role: "button", "aria-label": "快捷键录制器" }, createIcon("keyboard", 13), kbdEl, clrBtn);
  const root = h("div", { class: "hud-hk-wrap" }, box, conflictEl);

  const sync = () => {
    box.classList.toggle("is-recording", recording);
    box.classList.toggle("is-conflict", Boolean(conflictMsg));
    patchText(kbdEl, recording ? "请按下组合键 (Esc 取消)…" : (cur ? formatShortcut(cur) : placeholder));
    kbdEl.classList.toggle("is-placeholder", !recording && !cur);
    clrBtn.style.display = cur && !recording ? "" : "none";
    patchText(conflictEl, conflictMsg);
    conflictEl.style.display = conflictMsg ? "" : "none";
  };
  const setCombo = (next, emit = true) => {
    cur = String(next || "");
    conflictMsg = cur && checkConflict ? (checkConflict(cur) || "") : "";
    sync();
    if (emit && !conflictMsg) onChange?.(cur);
  };
  const stopRec = () => { if (!recording) return; recording = false; window.removeEventListener("keydown", onKey, true); sync(); };
  const onKey = (e) => {
    e.preventDefault(); e.stopPropagation();
    if (e.key === "Escape") { stopRec(); return; }
    if (e.key === "Backspace" && !e.ctrlKey && !e.altKey && !e.shiftKey && !e.metaKey) { stopRec(); setCombo("", true); return; }
    const combo = normalizeHotkeyCombo(e);
    if (!combo) return;
    stopRec(); setCombo(combo, true);
  };
  box.addEventListener("click", () => { if (recording) stopRec(); else { recording = true; box.focus(); window.addEventListener("keydown", onKey, true); sync(); } });
  box.addEventListener("blur", stopRec);
  sync();
  return { el: root, getValue: () => cur, setValue(v, { silent = false } = {}) { setCombo(v, !silent); }, destroy: stopRec };
}

/* ==========================================================================
 * v3.2 Universal Workspace Primitives (DockTabs, AssetSlot, AppNavRail, HistoryPanel)
 * ========================================================================== */

/** IDE/DCC multi-document tab strip: closable, dirty dot, pinnable, drag-reorder, wheel h-scroll, context menu. */
export function createDockTabs(opts = {}) {
  const {
    tabs: initTabs = [], activeId: initActive = null, addable = false, addLabel = "新建标签页",
    onSelect = null, onClose = null, onReorder = null, onAdd = null, onPinChange = null,
  } = opts;
  let tabs = initTabs.map((t) => ({ closable: true, dirty: false, pinned: false, ...t }));
  let activeId = initActive ?? (tabs[0]?.id ?? null), dragId = null;

  const track = el("div", "hud-dtabs-track");
  const addBtn = addable ? h("button", {
    type: "button", class: "hud-btn xs ghost icon-only hud-dtabs-add", title: addLabel, "aria-label": addLabel,
    onClick: () => onAdd?.(),
  }, createIcon("plus", 12)) : null;
  const root = h("div", { class: "hud-dtabs", role: "tablist" }, track, addBtn);

  track.addEventListener("wheel", (e) => {
    if (Math.abs(e.deltaY) > Math.abs(e.deltaX) && track.scrollWidth > track.clientWidth) {
      e.preventDefault(); track.scrollLeft += e.deltaY;
    }
  }, { passive: false });

  const sortPinnedFirst = () => {
    tabs = [...tabs.filter((t) => t.pinned), ...tabs.filter((t) => !t.pinned)];
  };

  const closeByIds = (ids) => {
    const idSet = new Set(ids);
    const removed = tabs.filter((t) => idSet.has(t.id) && t.closable !== false && !t.pinned);
    if (!removed.length) return;
    const prevIdx = tabs.findIndex((t) => t.id === activeId);
    tabs = tabs.filter((t) => !removed.includes(t));
    if (removed.some((t) => t.id === activeId)) {
      const next = tabs[Math.min(prevIdx, tabs.length - 1)] || null;
      activeId = next ? next.id : null;
      if (next) onSelect?.(next.id, next);
    }
    render();
    for (const r of removed) onClose?.(r.id, r);
  };

  const render = () => {
    sortPinnedFirst();
    track.replaceChildren();
    for (const tab of tabs) {
      const isAct = tab.id === activeId;
      const closeBtn = tab.closable !== false && !tab.pinned ? h("button", {
        type: "button", class: "hud-dtab-close", title: "关闭", "aria-label": `关闭 ${tab.label}`,
        onClick: (e) => { e.stopPropagation(); closeByIds([tab.id]); },
      }, createIcon("close", 10)) : null;
      const pinEl = tab.pinned ? createIcon("pin", 11) : null;
      const dirtyEl = tab.dirty ? el("span", "hud-dtab-dirty") : null;
      const node = h("div", {
        class: `hud-dtab${isAct ? " active" : ""}${tab.pinned ? " is-pinned" : ""}${tab.dirty ? " is-dirty" : ""}`,
        role: "tab", tabIndex: isAct ? 0 : -1, "aria-selected": String(isAct), title: tab.title || tab.label,
        draggable: "true",
        onClick: () => { if (activeId !== tab.id) { activeId = tab.id; render(); onSelect?.(tab.id, tab); } },
        onAuxclick: (e) => { if (e.button === 1 && tab.closable !== false && !tab.pinned) { e.preventDefault(); closeByIds([tab.id]); } },
        onContextmenu: (e) => {
          e.preventDefault();
          const idx = tabs.indexOf(tab);
          showContextMenu(e.clientX, e.clientY, [
            { label: tab.pinned ? "取消固定" : "固定标签", icon: "pin", onClick: () => { tab.pinned = !tab.pinned; render(); onPinChange?.(tab.id, tab.pinned, tab); } },
            { type: "separator" },
            { label: "关闭标签", icon: "close", disabled: tab.closable === false || tab.pinned, onClick: () => closeByIds([tab.id]) },
            { label: "关闭其他", onClick: () => closeByIds(tabs.filter((x) => x.id !== tab.id).map((x) => x.id)) },
            { label: "关闭右侧", disabled: idx >= tabs.length - 1, onClick: () => closeByIds(tabs.slice(idx + 1).map((x) => x.id)) },
          ]);
        },
        onDragstart: (e) => { dragId = tab.id; node.classList.add("is-dragging"); e.dataTransfer?.setData("text/plain", String(tab.id)); },
        onDragend: () => { dragId = null; node.classList.remove("is-dragging"); track.querySelectorAll(".drag-over").forEach((n) => n.classList.remove("drag-over")); },
        onDragover: (e) => { if (dragId && dragId !== tab.id) { e.preventDefault(); node.classList.add("drag-over"); } },
        onDragleave: () => node.classList.remove("drag-over"),
        onDrop: (e) => {
          e.preventDefault(); node.classList.remove("drag-over");
          if (!dragId || dragId === tab.id) return;
          const from = tabs.findIndex((x) => x.id === dragId), to = tabs.findIndex((x) => x.id === tab.id);
          if (from < 0 || to < 0) return;
          const [moved] = tabs.splice(from, 1);
          moved.pinned = tab.pinned;
          tabs.splice(to, 0, moved);
          render(); onReorder?.(tabs.slice());
        },
      }, tab.icon ? createIcon(tab.icon, 12) : null, el("span", "hud-dtab-label", tab.label), dirtyEl, pinEl, closeBtn);
      track.append(node);
    }
  };
  render();

  return {
    el: root,
    getTabs: () => tabs.slice(),
    getActive: () => activeId,
    setActive(id, { silent = false } = {}) {
      const hit = tabs.find((t) => t.id === id);
      if (!hit) return;
      activeId = hit.id; render();
      if (!silent) onSelect?.(hit.id, hit);
    },
    addTab(tab, activate = true) {
      const next = { closable: true, dirty: false, pinned: false, ...tab };
      tabs.push(next);
      if (activate) activeId = next.id;
      render();
      if (activate) onSelect?.(next.id, next);
    },
    setDirty(id, dirty) { const t = tabs.find((x) => x.id === id); if (t) { t.dirty = Boolean(dirty); render(); } },
    setTabs(nextTabs, nextActive) {
      tabs = nextTabs.map((t) => ({ closable: true, dirty: false, pinned: false, ...t }));
      activeId = nextActive ?? (tabs.some((t) => t.id === activeId) ? activeId : (tabs[0]?.id ?? null));
      render();
    },
    closeTab(id) { closeByIds([id]); },
  };
}

/** Universal asset/media/model/voice/texture slot (compact row or visual card) with DnD & optional weight scrub. */
export function createAssetSlot(opts = {}) {
  const {
    label = "", kind = "ASSET", placeholder = "拖入或选择资源…", variant = "row",
    value: initVal = null, showWeight = false, weight = 1, weightMin = 0, weightMax = 2, weightStep = 0.05,
    accept = "", onPick = null, onChange = null, onWeightChange = null,
  } = opts;
  let asset = initVal ? { ...initVal } : null;
  let curW = clamp(Number(weight ?? 1), weightMin, weightMax);

  const thumbEl = el("div", "hud-aslot-thumb");
  const nameEl = el("span", "hud-aslot-name");
  const metaEl = el("span", "hud-aslot-meta");
  const kindEl = el("span", "hud-aslot-kind", kind);
  const clrBtn = h("button", {
    type: "button", class: "hud-btn xs ghost icon-only hud-aslot-clear", title: "清空插槽",
    onClick: (e) => { e.stopPropagation(); setAsset(null, true); },
  }, createIcon("close", 10));

  let wInput = null, wValEl = null, weightWrap = null;
  if (showWeight) {
    wValEl = el("span", "hud-aslot-wval", curW.toFixed(2));
    wInput = h("input", {
      type: "range", min: weightMin, max: weightMax, step: weightStep, value: curW, title: "调节资源权重/强度",
      onClick: (e) => e.stopPropagation(),
      onInput: () => {
        curW = Number(wInput.value);
        syncWeight();
        onWeightChange?.(curW, asset);
        onChange?.(asset, curW);
      },
    });
    weightWrap = h("div", { class: "hud-aslot-weight", onClick: (e) => e.stopPropagation() }, wInput, wValEl);
  }
  const syncWeight = () => {
    if (!wInput) return;
    const pct = ((curW - weightMin) / Math.max(1e-6, weightMax - weightMin)) * 100;
    wInput.style.setProperty("--hud-pct", `${pct.toFixed(1)}%`);
    patchText(wValEl, curW.toFixed(2));
  };

  const fileInput = accept !== false ? h("input", {
    type: "file", accept: accept || undefined, style: { display: "none" },
    onChange: () => {
      const f = fileInput.files?.[0];
      if (!f) return;
      const next = { id: f.name, name: f.name, kind: (f.name.split(".").pop() || kind).toUpperCase(), size: `${Math.max(1, Math.round(f.size / 1024))} KB`, file: f };
      if (f.type?.startsWith("image/") && typeof URL !== "undefined") next.thumb = URL.createObjectURL(f);
      setAsset(next, true);
      fileInput.value = "";
    },
  }) : null;

  const box = h("div", {
    class: `hud-aslot variant-${variant}`, tabIndex: 0, role: "button", "aria-label": label || placeholder,
    onClick: () => { if (onPick) onPick(api); else fileInput?.click(); },
    onKeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); if (onPick) onPick(api); else fileInput?.click(); } },
    onDragover: (e) => { e.preventDefault(); box.classList.add("dragover"); },
    onDragleave: () => box.classList.remove("dragover"),
    onDrop: (e) => {
      e.preventDefault(); box.classList.remove("dragover");
      const raw = e.dataTransfer?.getData("application/x-hud-asset");
      if (raw) {
        try { setAsset(JSON.parse(raw), true); return; } catch {}
      }
      const f = e.dataTransfer?.files?.[0];
      if (f) {
        const next = { id: f.name, name: f.name, kind: (f.name.split(".").pop() || kind).toUpperCase(), size: `${Math.max(1, Math.round(f.size / 1024))} KB`, file: f };
        if (f.type?.startsWith("image/") && typeof URL !== "undefined") next.thumb = URL.createObjectURL(f);
        setAsset(next, true);
      }
    },
  },
    thumbEl,
    h("div", { class: "hud-aslot-info" },
      h("div", { class: "hud-aslot-top" }, label ? el("span", "hud-aslot-lbl", label) : null, kindEl),
      nameEl, metaEl,
    ),
    clrBtn,
    weightWrap,
    fileInput,
  );

  const sync = () => {
    box.classList.toggle("is-empty", !asset);
    thumbEl.replaceChildren();
    if (asset?.thumb) {
      thumbEl.style.background = "";
      thumbEl.append(h("img", { src: asset.thumb, alt: asset.name || "" }));
    } else if (asset?.color) {
      thumbEl.style.background = asset.color;
      thumbEl.append(createIcon(asset.icon || "image", 14));
    } else {
      thumbEl.style.background = "";
      thumbEl.append(createIcon(asset?.icon || "upload", 14));
    }
    patchText(kindEl, (asset?.kind || kind || "ASSET").toUpperCase());
    patchText(nameEl, asset ? (asset.name || asset.label || "未命名资源") : placeholder);
    patchText(metaEl, asset ? (asset.meta || asset.size || "") : "");
    metaEl.style.display = asset && (asset.meta || asset.size) ? "" : "none";
    clrBtn.style.display = asset ? "" : "none";
    syncWeight();
  };

  const setAsset = (next, emit = false) => {
    asset = next ? { ...next } : null;
    sync();
    if (emit) onChange?.(asset, curW);
  };
  sync();

  const api = {
    el: box,
    getValue: () => (asset ? { ...asset, weight: curW } : null),
    setValue(next, { silent = false } = {}) { setAsset(next, !silent); },
    getWeight: () => curW,
    setWeight(w, { silent = false } = {}) {
      curW = clamp(Number(w), weightMin, weightMax);
      if (wInput) wInput.value = String(curW);
      syncWeight();
      if (!silent) onWeightChange?.(curW, asset);
    },
  };
  return api;
}

/** Collapsible vertical application navigation rail (icons + optional labels, groups, badges, footer). */
export function createAppNavRail(opts = {}) {
  const {
    items = [], footerItems = [], value: initVal = null, collapsed: initCollapsed = false,
    title = "", collapsible = true, onChange = null, onToggleCollapse = null,
  } = opts;
  let activeId = initVal ?? (items.find((x) => x.id)?.id ?? null);
  let collapsed = Boolean(initCollapsed);

  const listEl = el("div", "hud-navrail-list hud-scroll");
  const footEl = el("div", "hud-navrail-foot");
  const toggleBtn = collapsible ? h("button", {
    type: "button", class: "hud-btn xs ghost icon-only hud-navrail-toggle", title: "折叠/展开导航栏",
    onClick: () => api.setCollapsed(!collapsed),
  }, createIcon(collapsed ? "chevronRight" : "chevronLeft", 12)) : null;
  const headEl = (title || collapsible) ? h("div", { class: "hud-navrail-head" },
    title ? el("span", "hud-navrail-brand", title) : null, toggleBtn,
  ) : null;
  const root = h("nav", { class: `hud-navrail${collapsed ? " is-collapsed" : ""}`, "aria-label": title || "主导航" }, headEl, listEl, footEl);

  const renderGroup = (container, arr) => {
    container.replaceChildren();
    let lastGroup = "";
    for (const it of arr) {
      if (it.group && it.group !== lastGroup) {
        lastGroup = it.group;
        container.append(el("div", "hud-navrail-group", it.group));
      }
      const isAct = it.id === activeId;
      const badgeEl = it.badge !== undefined && it.badge !== "" && it.badge !== 0
        ? el("span", `hud-navrail-badge${it.tone ? ` tone-${it.tone}` : ""}`, String(it.badge)) : null;
      const btn = h("button", {
        type: "button", class: `hud-navrail-item${isAct ? " active" : ""}`, "aria-current": isAct ? "page" : undefined,
        onClick: () => {
          if (it.onClick) { it.onClick(it); if (!it.selectable) return; }
          if (activeId !== it.id) { activeId = it.id; render(); onChange?.(it.id, it); }
        },
      }, createIcon(it.icon || "grid", 15), el("span", "hud-navrail-label", it.label || it.id), badgeEl);
      attachTooltip(btn, { title: it.label || it.id, description: it.description || "", shortcut: it.shortcut || "", side: "right", group: "navrail" });
      container.append(btn);
    }
  };

  const render = () => {
    root.classList.toggle("is-collapsed", collapsed);
    if (toggleBtn) { toggleBtn.replaceChildren(createIcon(collapsed ? "chevronRight" : "chevronLeft", 12)); }
    renderGroup(listEl, items);
    renderGroup(footEl, footerItems);
    footEl.style.display = footerItems.length ? "" : "none";
  };
  render();

  const api = {
    el: root,
    getValue: () => activeId,
    setValue(id, { silent = false } = {}) {
      activeId = id; render();
      if (!silent) onChange?.(id, [...items, ...footerItems].find((x) => x.id === id));
    },
    setCollapsed(next) { collapsed = Boolean(next); render(); onToggleCollapse?.(collapsed); },
    isCollapsed: () => collapsed,
    setBadge(id, badge) {
      const hit = [...items, ...footerItems].find((x) => x.id === id);
      if (hit) { hit.badge = badge; render(); }
    },
  };
  return api;
}

/** Visual Undo/Redo history time-travel panel with snapshots; binds directly to createCommandHistory. */
export function createHistoryPanel(opts = {}) {
  const {
    history = null, entries: initEntries = [], cursor: initCursor = -1,
    initialLabel = "初始状态", maxHeight = 240, onJump = null, onSnapshot = null,
  } = opts;
  let entries = initEntries.slice(), cursor = initCursor, snapshots = [];

  const countEl = el("span", "hud-pill");
  const snapBtn = h("button", {
    type: "button", class: "hud-btn xs ghost", title: "保存当前位置为快照书签",
    onClick: () => {
      const curLabel = cursor >= 0 && entries[cursor] ? entries[cursor].label : initialLabel;
      const snap = { id: `s-${Date.now()}`, cursor, label: `快照 #${snapshots.length + 1} (${curLabel})` };
      snapshots.push(snap); renderSnaps(); onSnapshot?.(snap);
    },
  }, createIcon("camera", 11), el("span", "", "快照"));
  const headEl = h("div", { class: "hud-hist-head" },
    h("div", { class: "hud-hist-head-l" }, createIcon("history", 13), el("span", "hud-hist-title", "历史记录"), countEl),
    snapBtn,
  );
  const snapsEl = el("div", "hud-hist-snaps");
  const listEl = el("div", "hud-hist-list hud-scroll");
  if (maxHeight) listEl.style.maxHeight = typeof maxHeight === "number" ? `${maxHeight}px` : maxHeight;
  const root = h("div", { class: "hud-hist" }, headEl, snapsEl, listEl);

  const jump = (targetIdx) => {
    if (history?.jumpTo) { history.jumpTo(targetIdx); syncFromHistory(); }
    else { cursor = clamp(targetIdx, -1, entries.length - 1); render(); }
    onJump?.(cursor, cursor >= 0 ? entries[cursor] : null);
  };

  const renderSnaps = () => {
    snapsEl.replaceChildren();
    snapsEl.style.display = snapshots.length ? "" : "none";
    for (const s of snapshots) {
      snapsEl.append(h("button", {
        type: "button", class: `hud-hist-snap${s.cursor === cursor ? " active" : ""}`, title: `跳转至：${s.label}`,
        onClick: () => jump(s.cursor),
      }, createIcon("pin", 10), el("span", "", s.label)));
    }
  };

  const render = () => {
    patchText(countEl, `${Math.max(0, cursor + 1)}/${entries.length}`);
    listEl.replaceChildren();
    const mkRow = (idx, label, icon, time, state) => h("button", {
      type: "button",
      class: `hud-hist-row${idx === cursor ? " is-current" : ""}${state === "undone" ? " is-undone" : ""}`,
      onClick: () => jump(idx),
    },
      el("span", "hud-hist-idx", idx < 0 ? "0" : String(idx + 1)),
      icon ? createIcon(icon, 11) : null,
      el("span", "hud-hist-lbl", label),
      time ? el("span", "hud-hist-time", time) : null,
    );
    listEl.append(mkRow(-1, initialLabel, "reset", "", cursor < 0 ? "current" : "done"));
    entries.forEach((it, i) => listEl.append(mkRow(i, it.label || `步骤 ${i + 1}`, it.icon || "", it.time || "", i <= cursor ? "done" : "undone")));
    renderSnaps();
  };

  const syncFromHistory = () => {
    if (!history?.getEntries) return;
    const snap = history.getEntries();
    entries = snap.entries; cursor = snap.cursor;
    render();
  };
  let unsub = null;
  if (history) {
    syncFromHistory();
    unsub = history.subscribe?.(syncFromHistory) || null;
  } else render();

  return {
    el: root,
    setEntries(nextEntries, nextCursor = nextEntries.length - 1) { entries = nextEntries.slice(); cursor = nextCursor; render(); },
    jumpTo: jump,
    refresh: syncFromHistory,
    destroy() { unsub?.(); },
  };
}

/** Horizontal scrollable or wrapping filter chip bar (single-select or mixed/multi toggle chips). */
export function createFilterChips(opts = {}) {
  const { items: initItems = [], scrollable = true, ariaLabel = "筛选", onSelect = null } = opts;
  let items = initItems.slice();
  const root = h("div", {
    class: "hud-chip-list hud-filter-chips",
    role: "group", "aria-label": ariaLabel,
    dataset: scrollable ? { overflow: "scroll" } : undefined,
  });
  if (scrollable) enableHScroll(root);

  const render = () => {
    recyclePool(root, items.length, () => {
      const b = h("button", { type: "button", class: "hud-filter-chip" });
      b.addEventListener("click", () => {
        const it = b._chip;
        if (!it || b.disabled) return;
        it.onClick?.(it, b);
        onSelect?.(it.id, it, b);
      });
      return { el: b };
    }, (slot, i) => {
      const it = items[i];
      slot.el._chip = it;
      slot.el.classList.toggle("active", Boolean(it.active));
      slot.el.setAttribute("aria-pressed", String(Boolean(it.active)));
      slot.el.disabled = Boolean(it.disabled);
      slot.el.title = it.title || it.label;
      patchText(slot.el, it.label);
    });
  };
  render();
  return {
    el: root,
    setItems(next) { items = (next || []).slice(); render(); },
    setVisible(vis) { root.classList.toggle("hud-hidden-el", !vis); },
  };
}

/** Virtualized compact 2-line catalog list (cover thumb, title, subtitle + tags, right tabular meta, active/loading states). */
export function createCatalogList(opts = {}) {
  const { rowHeight = 46, maxHeight = "184px", emptyText = "暂无匹配项", ariaLabel = "目录列表", onSelect = null } = opts;
  let items = Array.isArray(opts.items) ? opts.items.slice() : [];
  let activeId = opts.activeId ?? null, loadingId = null, disabled = false;

  const vlist = createVirtualList({
    rowHeight, overscan: 5, emptyText, className: "hud-catalog-vlist",
    renderRow(row, it) {
      let btn = row._catBtn;
      if (!btn) {
        const img = h("img", { class: "hud-cat-thumb hud-hidden-el", loading: "lazy", alt: "" });
        img.addEventListener("error", () => img.classList.add("hud-hidden-el"));
        const titleEl = el("span", "hud-cat-title hud-truncate");
        const subTxt = el("span", "hud-cat-sub-text hud-truncate");
        const tagsEl = el("span", "hud-cat-tags");
        const subRow = h("span", { class: "hud-cat-sub" }, subTxt, tagsEl);
        const main = h("span", { class: "hud-cat-main" }, titleEl, subRow);
        const metaEl = el("span", "hud-cat-meta hud-num");
        btn = h("button", { type: "button", class: "hud-cat-item", role: "option" }, img, main, metaEl);
        btn.addEventListener("click", () => { if (!btn.disabled && btn._it) onSelect?.(btn._it, btn); });
        row.replaceChildren(btn);
        row._catBtn = btn; row._catImg = img; row._catTitle = titleEl; row._catSub = subTxt; row._catTags = tagsEl; row._catMeta = metaEl;
      }
      btn._it = it;
      const isAct = activeId !== null && String(it.id) === String(activeId);
      const isLoad = loadingId !== null && String(it.id) === String(loadingId);
      btn.className = "hud-cat-item" + (it.tone ? ` tone-${it.tone}` : "") + (isAct ? " active" : "") + (isLoad ? " is-loading" : "");
      btn.setAttribute("aria-selected", String(isAct));
      btn.disabled = Boolean(disabled || it.disabled);
      btn.title = it.title || it.label || "";
      if (it.thumb) {
        if (row._catImg.dataset.src !== it.thumb) { row._catImg.dataset.src = it.thumb; row._catImg.src = it.thumb; }
        row._catImg.classList.remove("hud-hidden-el");
      } else {
        row._catImg.classList.add("hud-hidden-el");
      }
      patchText(row._catTitle, it.label || "");
      patchText(row._catSub, it.subtitle || "");
      const tags = it.tags || [];
      recyclePool(row._catTags, tags.length, () => ({ el: el("span", "hud-cat-tag") }), (s, ti) => patchText(s.el, tags[ti]));
      row._catTags.classList.toggle("hud-hidden-el", tags.length === 0);
      patchText(row._catMeta, isLoad ? "加载中" : (it.meta || ""));
    },
  });
  vlist.el.setAttribute("role", "listbox");
  vlist.el.setAttribute("aria-label", ariaLabel);
  const maxPx = typeof maxHeight === "number" ? maxHeight : (parseFloat(maxHeight) || 184);
  if (maxHeight) vlist.el.style.maxHeight = typeof maxHeight === "number" ? `${maxHeight}px` : maxHeight;
  const syncHeight = () => {
    const targetH = items.length === 0 ? Math.min(maxPx, rowHeight) : Math.min(maxPx, Math.max(rowHeight, items.length * rowHeight));
    vlist.el.style.height = `${targetH}px`;
  };
  syncHeight();
  vlist.setItems(items);

  return {
    el: vlist.el,
    setItems(next) { items = Array.isArray(next) ? next.slice() : []; syncHeight(); vlist.setItems(items); },
    setActive(id) { activeId = id ?? null; vlist.refresh(); },
    setLoading(id) { loadingId = id ?? null; vlist.refresh(); },
    setDisabled(dis) { disabled = Boolean(dis); vlist.refresh(); },
    scrollToActive() {
      if (activeId === null) return;
      const idx = items.findIndex((it) => String(it.id) === String(activeId));
      if (idx >= 0) vlist.scrollToIndex(idx, "nearest");
    },
    destroy: () => vlist.destroy(),
  };
}

/** Compact inline thumbnail grid picker (DOM-pooled 3-col cards with optional tabs, search, and broken-image fallback). */
export function createThumbPicker(opts = {}) {
  const {
    tabs = null, activeTab: initTab = null, items: initItems = [], activeId: initActive = null,
    searchable = true, searchPlaceholder = "筛选名称 / 编号…", columns = 3, maxHeight = "204px",
    emptyText = "无匹配条目", onSelect = null, onTabChange = null,
  } = opts;
  let items = Array.isArray(initItems) ? initItems.slice() : [];
  let activeId = initActive ?? null, activeTab = initTab ?? (tabs?.[0]?.id ?? null), query = "";

  const tabBtns = new Map();
  let tabStrip = null;
  if (tabs?.length) {
    tabStrip = el("div", "hud-tpick-tabs");
    for (const t of tabs) {
      const b = h("button", {
        type: "button", class: "hud-mini-btn" + (t.id === activeTab ? " active" : ""),
        text: t.label, "aria-pressed": String(t.id === activeTab),
        onClick: () => { if (t.id === activeTab) return; setTab(t.id); onTabChange?.(t.id); },
      });
      tabBtns.set(t.id, b); tabStrip.append(b);
    }
  }
  const searchInp = searchable ? h("input", {
    type: "search", class: "hud-tpick-search", placeholder: searchPlaceholder,
    onInput: () => { query = searchInp.value; render(); },
    onKeydown: (e) => e.stopPropagation(),
  }) : null;
  const bar = (tabStrip || searchInp) ? h("div", { class: "hud-tpick-bar" }, tabStrip, searchInp) : null;
  const grid = h("div", { class: "hud-tpick-grid hud-scroll", style: { "--tpick-cols": String(columns), maxHeight } });
  const emptyEl = el("div", "hud-tpick-empty hud-hidden-el", emptyText);
  const root = h("div", { class: "hud-tpick" }, bar, grid, emptyEl);

  const setTab = (id) => {
    activeTab = id;
    for (const [tid, b] of tabBtns) {
      const act = tid === id;
      b.classList.toggle("active", act); b.setAttribute("aria-pressed", String(act));
    }
  };
  const render = () => {
    const q = query.trim().toLowerCase();
    const shown = q ? items.filter((it) => (it.searchText || `${it.id} ${it.label} ${it.group || ""}`).toLowerCase().includes(q)) : items;
    emptyEl.classList.toggle("hud-hidden-el", shown.length > 0);
    grid.classList.toggle("hud-hidden-el", shown.length === 0);
    recyclePool(grid, shown.length, () => {
      const img = h("img", { class: "hud-tpick-img hud-hidden-el", loading: "lazy", alt: "" });
      const fb = el("div", "hud-tpick-fb hud-hidden-el");
      const lbl = el("span", "hud-tpick-label hud-truncate");
      const card = h("button", { type: "button", class: "hud-tpick-card" }, img, fb, lbl);
      img.addEventListener("error", () => { img.classList.add("hud-hidden-el"); fb.classList.remove("hud-hidden-el"); });
      card.addEventListener("click", () => { if (card._it) onSelect?.(card._it, card); });
      return { el: card, img, fb, lbl };
    }, (slot, i) => {
      const it = shown[i];
      slot.el._it = it;
      slot.el.classList.toggle("active", activeId !== null && String(it.id) === String(activeId));
      slot.el.title = it.title || it.label || String(it.id);
      patchText(slot.fb, it.fallback || String(it.id));
      patchText(slot.lbl, it.shortLabel || it.label || String(it.id));
      if (it.thumb) {
        if (slot.img.dataset.src !== it.thumb) { slot.img.dataset.src = it.thumb; slot.img.src = it.thumb; }
        slot.img.classList.remove("hud-hidden-el");
        slot.fb.classList.add("hud-hidden-el");
      } else {
        slot.img.classList.add("hud-hidden-el");
        slot.fb.classList.remove("hud-hidden-el");
      }
    });
  };
  render();
  return {
    el: root,
    setItems(next) { items = Array.isArray(next) ? next.slice() : []; render(); },
    setActive(id) {
      activeId = id ?? null;
      for (const c of grid.children) c.classList.toggle("active", activeId !== null && String(c._it?.id) === String(activeId));
    },
    setTab,
    getTab: () => activeTab,
    setSearch(q) { query = String(q || ""); if (searchInp) searchInp.value = query; render(); },
    setVisible(vis) { root.classList.toggle("hud-hidden-el", !vis); if (vis) render(); },
  };
}

/**
 * WebGPU-safe, zero-backdrop-filter stage loading curtain & non-blocking floating activity pill.
 * Uses strictly compositor-only opacity/transform animations so heavy GPU/main-thread loads stay smooth.
 */
export function createLoadingOverlay(opts = {}) {
  const {
    parent = document.body,
    variant: defaultVariant = "curtain",
    id = "",
    zIndex = null,
    className = "",
  } = opts;

  let curVariant = defaultVariant === "pill" ? "pill" : "curtain";
  let visible = false, activeToken = 0, delayTimer = 0, hideTimer = 0, cancelCb = null;
  let lastProgress = 0, isIndet = true;

  const badgeEl = el("span", "hud-badge xs tone-accent hud-hidden-el");
  const titleEl = el("div", "hud-loader-title hud-truncate", "加载中…");
  const subEl = el("div", "hud-loader-sub hud-truncate");
  const pctEl = el("span", "hud-loader-pct hud-num");

  const ringSvg = svgEl("svg", { viewBox: "0 0 36 36", class: "hud-loader-ring-svg", "aria-hidden": "true" },
    svgEl("circle", { cx: 18, cy: 18, r: 15, fill: "none", stroke: "var(--hud-border-strong)", "stroke-width": 2.4 }),
    svgEl("circle", { cx: 18, cy: 18, r: 15, fill: "none", stroke: "var(--hud-accent)", "stroke-width": 2.6, "stroke-linecap": "round", "stroke-dasharray": "34 64", class: "hud-loader-ring-arc" }),
  );
  const thumbImg = h("img", { class: "hud-loader-thumb hud-hidden-el", alt: "" });
  thumbImg.addEventListener("error", () => { thumbImg.classList.add("hud-hidden-el"); ringSvg.classList.remove("is-over-thumb"); });
  const emblem = h("div", { class: "hud-loader-emblem" }, thumbImg, ringSvg);

  const headMain = h("div", { class: "hud-loader-head-main" },
    h("div", { class: "hud-loader-title-row" }, badgeEl, titleEl),
    subEl,
  );
  const headRow = h("div", { class: "hud-loader-head" }, emblem, headMain, pctEl);

  const progFill = el("div", "hud-loader-bar-fill");
  const progTrack = h("div", { class: "hud-loader-bar-track indeterminate" }, progFill);

  const detailEl = el("span", "hud-loader-detail hud-truncate");
  const cancelBtn = h("button", {
    type: "button", class: "hud-btn xs ghost hud-hidden-el", text: "取消",
    onClick: () => { const fn = cancelCb; fn?.(); },
  });
  const footRow = h("div", { class: "hud-loader-foot hud-hidden-el" }, detailEl, cancelBtn);

  const card = h("div", { class: "hud-loader-card" }, headRow, progTrack, footRow);

  const pillSpin = createSpinner({ variant: "ring", size: 13 }).el;
  const pillThumb = h("img", { class: "hud-loader-pill-thumb hud-hidden-el", alt: "" });
  pillThumb.addEventListener("error", () => pillThumb.classList.add("hud-hidden-el"));
  const pillTitle = el("span", "hud-loader-pill-text hud-truncate");
  const pillBarFill = el("div", "hud-loader-pill-fill");
  const pillBar = h("div", { class: "hud-loader-pill-bar hud-hidden-el" }, pillBarFill);
  const pillEl = h("div", { class: "hud-loader-pill" }, pillSpin, pillThumb, pillTitle, pillBar);

  const root = h("div", {
    id: id || undefined,
    class: `hud-loader-overlay hud-layer hud-hidden-el${className ? ` ${className}` : ""}`,
    role: "status",
    "aria-live": "polite",
    style: zIndex != null ? { zIndex: String(zIndex) } : undefined,
  }, card, pillEl);
  parent.append(root);

  const clearTimers = () => {
    if (delayTimer) { clearTimeout(delayTimer); delayTimer = 0; }
    if (hideTimer) { clearTimeout(hideTimer); hideTimer = 0; }
  };

  const applyVariant = (v) => {
    curVariant = v === "pill" ? "pill" : "curtain";
    root.dataset.variant = curVariant;
    card.classList.toggle("hud-hidden-el", curVariant !== "curtain");
    pillEl.classList.toggle("hud-hidden-el", curVariant !== "pill");
  };

  const applyState = (patch = {}) => {
    if (patch.variant !== undefined) applyVariant(patch.variant);
    if (patch.tone !== undefined) {
      if (!patch.tone || patch.tone === "accent") delete root.dataset.tone;
      else root.dataset.tone = String(patch.tone);
    }
    if (patch.badge !== undefined) {
      const b = String(patch.badge || "");
      patchText(badgeEl, b);
      badgeEl.classList.toggle("hud-hidden-el", !b);
      if (patch.badgeTone) badgeEl.className = `hud-badge xs tone-${patch.badgeTone}` + (b ? "" : " hud-hidden-el");
    }
    if (patch.title !== undefined) {
      const t = String(patch.title || "");
      patchText(titleEl, t);
      patchText(pillTitle, patch.subtitle ? `${t} · ${patch.subtitle}` : t);
    }
    if (patch.subtitle !== undefined) {
      const s = String(patch.subtitle || "");
      patchText(subEl, s);
      subEl.classList.toggle("hud-hidden-el", !s);
      if (patch.title === undefined && curVariant === "pill" && s) {
        patchText(pillTitle, s);
      }
    }
    if (patch.thumb !== undefined) {
      const src = patch.thumb ? String(patch.thumb) : "";
      if (src) {
        if (thumbImg.dataset.src !== src) { thumbImg.dataset.src = src; thumbImg.src = src; }
        thumbImg.classList.remove("hud-hidden-el");
        ringSvg.classList.add("is-over-thumb");
        if (pillThumb.dataset.src !== src) { pillThumb.dataset.src = src; pillThumb.src = src; }
        pillThumb.classList.remove("hud-hidden-el");
      } else {
        thumbImg.classList.add("hud-hidden-el");
        ringSvg.classList.remove("is-over-thumb");
        pillThumb.classList.add("hud-hidden-el");
      }
    }
    if (patch.indeterminate !== undefined) {
      isIndet = Boolean(patch.indeterminate);
    }
    if (patch.progress !== undefined && patch.progress !== null) {
      const raw = Number(patch.progress);
      const norm = Number.isFinite(raw) ? clamp(raw > 1 ? raw / 100 : raw, 0, 1) : 0;
      lastProgress = norm;
      if (patch.indeterminate === undefined) isIndet = false;
    }
    progTrack.classList.toggle("indeterminate", isIndet);
    if (isIndet) {
      progFill.style.transform = "";
      patchText(pctEl, "");
      pillBar.classList.add("hud-hidden-el");
    } else {
      const s = lastProgress.toFixed(4);
      progFill.style.transform = `scaleX(${s})`;
      patchText(pctEl, `${Math.round(lastProgress * 100)}%`);
      pillBar.classList.toggle("hud-hidden-el", lastProgress <= 0);
      pillBarFill.style.transform = `scaleX(${s})`;
    }
    if (patch.detail !== undefined || patch.onCancel !== undefined || patch.cancellable !== undefined) {
      if (patch.detail !== undefined) patchText(detailEl, String(patch.detail || ""));
      if (patch.onCancel !== undefined) cancelCb = typeof patch.onCancel === "function" ? patch.onCancel : null;
      const showCancel = Boolean(cancelCb && patch.cancellable !== false);
      cancelBtn.classList.toggle("hud-hidden-el", !showCancel);
      const hasDetail = Boolean(detailEl.textContent);
      footRow.classList.toggle("hud-hidden-el", !hasDetail && !showCancel);
    }
  };

  const revealNow = () => {
    visible = true;
    root.classList.remove("hud-hidden-el", "is-leaving");
    // Force style flush so opacity/transform entry transition triggers cleanly
    void root.offsetWidth;
    root.classList.add("is-visible");
  };

  const reducedMotion = () =>
    typeof window !== "undefined" && Boolean(window.matchMedia?.("(prefers-reduced-motion: reduce)").matches);

  applyVariant(curVariant);

  return {
    el: root,
    show(cfg = {}) {
      const token = ++activeToken;
      clearTimers();
      cancelCb = typeof cfg.onCancel === "function" ? cfg.onCancel : null;
      lastProgress = 0;
      isIndet = cfg.progress === undefined || cfg.progress === null || Boolean(cfg.indeterminate);
      applyState({
        variant: cfg.variant ?? defaultVariant,
        tone: cfg.tone ?? "accent",
        badge: cfg.badge ?? "",
        badgeTone: cfg.badgeTone ?? "accent",
        title: cfg.title ?? "加载中…",
        subtitle: cfg.subtitle ?? "",
        detail: cfg.detail ?? "",
        thumb: cfg.thumb ?? "",
        progress: cfg.progress,
        indeterminate: isIndet,
        cancellable: cfg.cancellable,
        onCancel: cancelCb,
      });
      const delay = Math.max(0, Number(cfg.delayMs) || 0);
      if (delay > 0 && !visible) {
        delayTimer = setTimeout(() => { delayTimer = 0; if (token === activeToken) revealNow(); }, delay);
      } else {
        revealNow();
      }
      return token;
    },
    update(patch = {}, token) {
      if (token !== undefined && token !== activeToken) return;
      applyState(patch);
    },
    hide(optsHide = {}) {
      const { instant = false, completeFirst = true, token } = optsHide;
      if (token !== undefined && token !== activeToken) return;
      clearTimers();
      if (!visible) {
        root.classList.add("hud-hidden-el");
        root.classList.remove("is-visible", "is-leaving");
        return;
      }
      const finishHide = () => {
        visible = false;
        cancelCb = null;
        root.classList.remove("is-visible", "is-leaving");
        root.classList.add("hud-hidden-el");
      };
      if (instant || reducedMotion()) {
        finishHide();
        return;
      }
      const startExit = () => {
        root.classList.remove("is-visible");
        root.classList.add("is-leaving");
        hideTimer = setTimeout(() => { hideTimer = 0; finishHide(); }, 220);
      };
      if (completeFirst && curVariant === "curtain" && !isIndet && lastProgress < 1) {
        applyState({ progress: 1, indeterminate: false });
        hideTimer = setTimeout(() => { hideTimer = 0; startExit(); }, 95);
      } else {
        startExit();
      }
    },
    waitForPaint() {
      return new Promise((resolve) => {
        if (typeof requestAnimationFrame !== "function") { resolve(); return; }
        requestAnimationFrame(() => resolve());
      });
    },
    isVisible: () => visible,
    getActiveToken: () => activeToken,
    destroy() {
      clearTimers();
      root.remove();
    },
  };
}
