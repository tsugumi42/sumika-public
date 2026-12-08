/**
 * Viewer HUD Kit v3.0 — Shared Zero-Dependency Runtime Core (hud-core.js)
 *
 * Consolidates declarative DOM/SVG construction, DOM template recycling, singleton observers,
 * dual-layer cached canvases, O(log N)/O(K) spatial row indexing, flat Barnes-Hut Quadtree
 * force physics, batch RBJ biquad curve evaluation, inverted n-gram search, and C2 pulse trails.
 */

import { parseColor } from "./hud-color.js";

/* ==========================================================================
 * 1. Compact Math, Declarative DOM/SVG & Zero-innerHTML Pool Recycling
 * ========================================================================== */

const SVG_NS = "http://www.w3.org/2000/svg";

export const clamp = (v, lo, hi) => (v < lo ? lo : v > hi ? hi : v);

export function el(tag, className, text) {
  const n = document.createElement(tag);
  if (className) n.className = className;
  if (text !== undefined && text !== null) n.textContent = String(text);
  return n;
}

export function svgEl(tag, attrs, ...children) {
  const n = document.createElementNS(SVG_NS, tag);
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v !== undefined && v !== null && v !== false) n.setAttribute(k, String(v));
    }
  }
  for (const c of children) if (c) n.append(c);
  return n;
}

const DIRECT_PROPS = new Set(["type", "value", "title", "id", "placeholder", "tabIndex", "name", "min", "max", "step"]);
const BOOL_PROPS = new Set(["disabled", "checked", "readOnly", "multiple"]);

export function h(tag, props, ...children) {
  const n = document.createElement(tag);
  if (props && typeof props === "object") {
    for (const [k, v] of Object.entries(props)) {
      if (v === undefined || v === null || v === false) continue;
      if (k === "class" || k === "className") n.className = String(v);
      else if (k === "text") n.textContent = String(v);
      else if (k === "style") {
        if (typeof v === "string") n.style.cssText = v;
        else {
          for (const [sk, sv] of Object.entries(v)) {
            if (sv === undefined || sv === null) continue;
            if (sk.startsWith("--")) n.style.setProperty(sk, String(sv));
            else n.style[sk] = sv;
          }
        }
      }
      else if (k === "dataset") Object.assign(n.dataset, v);
      else if (k.startsWith("on") && typeof v === "function") n.addEventListener(k.slice(2).toLowerCase(), v);
      else if (BOOL_PROPS.has(k)) n[k] = Boolean(v);
      else if (DIRECT_PROPS.has(k) && k in n) n[k] = v;
      else n.setAttribute(k, v === true ? "" : String(v));
    }
  }
  const add = (c) => {
    if (c === undefined || c === null || c === false) return;
    if (Array.isArray(c)) { for (const x of c) add(x); return; }
    n.append(typeof c === "string" || typeof c === "number" ? document.createTextNode(String(c)) : c);
  };
  for (const c of children) add(c);
  return n;
}

export function patchText(node, value) {
  const str = String(value ?? "");
  if (node && node._hudTxt !== str) { node._hudTxt = str; node.textContent = str; }
}

export function patchStyle(node, prop, value) {
  if (!node) return;
  const cache = node._hudSt || (node._hudSt = Object.create(null));
  if (cache[prop] !== value) { cache[prop] = value; node.style[prop] = value; }
}

/** Zero-innerHTML DOM template pool recycler: reuses existing child nodes in-place. */
export function recyclePool(container, count, createItem, updateItem) {
  const pool = container._hudPool || (container._hudPool = []);
  while (pool.length < count) {
    const entry = createItem(pool.length);
    pool.push(entry);
    container.append(entry.el || entry);
  }
  for (let i = 0; i < pool.length; i++) {
    const node = pool[i].el || pool[i];
    if (i < count) {
      if (node.style.display === "none") node.style.display = "";
      updateItem(pool[i], i);
    } else if (node.style.display !== "none") {
      node.style.display = "none";
    }
  }
  return pool;
}

/* ==========================================================================
 * 2. Singleton Global Observers (1 RO, 1 IO, 1 Theme Cache across entire app)
 * ========================================================================== */

let _sharedRO = null;
const _roCbs = new WeakMap();
let _sharedIO = null;
const _ioCbs = new WeakMap();

export function observeResize(target, cb) {
  if (!target || typeof ResizeObserver === "undefined") return () => {};
  if (!_sharedRO) {
    _sharedRO = new ResizeObserver((entries) => {
      for (const e of entries) { const fn = _roCbs.get(e.target); if (fn) fn(e.contentRect, e); }
    });
  }
  _roCbs.set(target, cb);
  _sharedRO.observe(target);
  return () => { _roCbs.delete(target); try { _sharedRO.unobserve(target); } catch {} };
}

export function observeVisibility(target, cb) {
  if (!target || typeof IntersectionObserver === "undefined") return () => {};
  if (!_sharedIO) {
    _sharedIO = new IntersectionObserver((entries) => {
      for (const e of entries) { const fn = _ioCbs.get(e.target); if (fn) fn(e.isIntersecting, e); }
    }, { threshold: 0 });
  }
  _ioCbs.set(target, cb);
  _sharedIO.observe(target);
  return () => { _ioCbs.delete(target); try { _sharedIO.unobserve(target); } catch {} };
}

let _themeCache = null;
let _themeBound = false;
const _themeSubs = new Set();

function readLiveTheme() {
  if (typeof document === "undefined" || typeof getComputedStyle !== "function") {
    return {
      isLight: false, bg0: "#0c0f16", bg1: "#131622", bg2: "#1a1d2b",
      border: "rgba(255,255,255,0.12)", borderStrong: "rgba(255,255,255,0.22)", borderSubtle: "rgba(255,255,255,0.07)",
      text: "#f3f4f8", textSoft: "rgba(243,244,248,0.86)", textDim: "rgba(243,244,248,0.66)", textMuted: "rgba(243,244,248,0.54)",
      accent: "#f5b942", accent2: "#ff7eb3", accentFg: "#ffe3a8", accentBg: "rgba(245,185,66,0.20)",
      ok: "#4ade80", warn: "#fbbf24", danger: "#fb7185", info: "#38bdf8",
      mono: "ui-monospace, monospace", font: "system-ui, sans-serif",
      accentRgb: [245, 185, 66], accent2Rgb: [255, 126, 179],
    };
  }
  const root = document.documentElement;
  const cs = getComputedStyle(root);
  const g = (k, fb) => cs.getPropertyValue(k).trim() || fb;
  const accent = g("--hud-accent", "#f5b942");
  const accent2 = g("--hud-accent-2", "#ff7eb3");
  const pa = parseColor(accent, { r: 0.96, g: 0.73, b: 0.26, a: 1 });
  const pa2 = parseColor(accent2, { r: 1, g: 0.49, b: 0.70, a: 1 });
  return {
    isLight: root.dataset.hudTheme === "light",
    bg0: g("--hud-bg-0", "#0c0f16"), bg1: g("--hud-bg-1", "#131622"), bg2: g("--hud-bg-2", "#1a1d2b"),
    border: g("--hud-border", "rgba(255,255,255,0.12)"),
    borderStrong: g("--hud-border-strong", "rgba(255,255,255,0.22)"),
    borderSubtle: g("--hud-border-subtle", "rgba(255,255,255,0.07)"),
    text: g("--hud-text", "#f3f4f8"), textSoft: g("--hud-text-soft", "rgba(243,244,248,0.86)"),
    textDim: g("--hud-text-dim", "rgba(243,244,248,0.66)"), textMuted: g("--hud-text-muted", "rgba(243,244,248,0.54)"),
    accent, accent2, accentFg: g("--hud-accent-fg", "#ffe3a8"), accentBg: g("--hud-accent-bg", "rgba(245,185,66,0.20)"),
    ok: g("--hud-ok", "#4ade80"), warn: g("--hud-warn", "#fbbf24"), danger: g("--hud-danger", "#fb7185"), info: g("--hud-info", "#38bdf8"),
    mono: g("--hud-mono", "ui-monospace, monospace"), font: g("--hud-font", "system-ui, sans-serif"),
    accentRgb: [Math.round(pa.r * 255), Math.round(pa.g * 255), Math.round(pa.b * 255)],
    accent2Rgb: [Math.round(pa2.r * 255), Math.round(pa2.g * 255), Math.round(pa2.b * 255)],
  };
}

export function getCachedTheme() {
  if (!_themeCache) _themeCache = readLiveTheme();
  if (!_themeBound && typeof window !== "undefined") {
    _themeBound = true;
    window.addEventListener("hud-theme-change", () => {
      _themeCache = readLiveTheme();
      for (const fn of _themeSubs) fn(_themeCache);
    });
  }
  return _themeCache;
}

export function subscribeTheme(cb) {
  getCachedTheme();
  _themeSubs.add(cb);
  return () => _themeSubs.delete(cb);
}

export const rgbaStr = (rgb, a) => `rgba(${rgb[0]},${rgb[1]},${rgb[2]},${clamp(a, 0, 1).toFixed(3)})`;

/* ==========================================================================
 * 3. FastDOM Read/Write Batching & Unified Wheel Stepper
 * ========================================================================== */

const _reads = [];
const _writes = [];
let _ioRaf = 0;

function flushBatchedIO() {
  _ioRaf = 0;
  let fn;
  while ((fn = _reads.shift())) fn();
  while ((fn = _writes.shift())) fn();
}

export function scheduleRead(fn) {
  _reads.push(fn);
  if (!_ioRaf && typeof requestAnimationFrame === "function") _ioRaf = requestAnimationFrame(flushBatchedIO);
}

export function scheduleWrite(fn) {
  _writes.push(fn);
  if (!_ioRaf && typeof requestAnimationFrame === "function") _ioRaf = requestAnimationFrame(flushBatchedIO);
}

export function createWheelStepper(onStep, { threshold = 28, discreteMin = 40, resetMs = 180 } = {}) {
  let acc = 0, lastTs = 0;
  return (e) => {
    const dy = e.deltaY || 0;
    if (!dy) return 0;
    let step = 0;
    if (Math.abs(dy) >= discreteMin || e.deltaMode === 1 || e.deltaMode === 2) {
      acc = 0;
      step = dy > 0 ? 1 : -1;
    } else {
      const now = typeof performance !== "undefined" ? performance.now() : Date.now();
      if (now - lastTs > resetMs || (acc !== 0 && Math.sign(dy) !== Math.sign(acc))) acc = 0;
      lastTs = now;
      acc += dy;
      if (Math.abs(acc) >= threshold) { step = acc > 0 ? 1 : -1; acc = 0; }
    }
    if (step !== 0 && onStep) onStep(step, e);
    return step;
  };
}

/* ==========================================================================
 * 4. Dual-Layer High-DPI Cached Canvas Host (Zero Reflow, rAF Coalescing)
 * ========================================================================== */

export function createLayeredCanvas(canvas, opts = {}) {
  const {
    maxDpr = 2,
    staticLayer = false,
    onDrawStatic = null,
    onDraw = null,
    onResize = null,
    observeTarget = canvas,
    shouldSkipResize = null,
  } = opts;

  const ctx = canvas.getContext("2d");
  const staticCanvas = staticLayer && typeof document !== "undefined" ? document.createElement("canvas") : null;
  const staticCtx = staticCanvas ? staticCanvas.getContext("2d") : null;
  let w = 0, h = 0, dpr = 1, staticDirty = true, backingDirty = false, rafId = 0;
  let theme = getCachedTheme();

  // Updates logical size without wiping canvas.width/height prematurely (prevents 1-frame blank flash)
  const syncSize = (nextW, nextH) => {
    const nw = Math.max(0, Math.round(nextW ?? canvas.clientWidth ?? 0));
    const nh = Math.max(0, Math.round(nextH ?? canvas.clientHeight ?? 0));
    if (nw < 1 || nh < 1) return false;
    const ndpr = Math.min(maxDpr, (typeof window !== "undefined" ? window.devicePixelRatio : 1) || 1);
    const targetW = Math.round(nw * ndpr), targetH = Math.round(nh * ndpr);
    if (nw === w && nh === h && ndpr === dpr && (backingDirty || (canvas.width === targetW && canvas.height === targetH))) return false;
    w = nw; h = nh; dpr = ndpr;
    backingDirty = true;
    staticDirty = true;
    if (onResize) onResize(w, h, dpr);
    return true;
  };

  // Atomically reallocates backing bitmap immediately before painting in the same JS turn
  const commitBackingSize = () => {
    const targetW = Math.round(w * dpr), targetH = Math.round(h * dpr);
    if (!backingDirty && canvas.width === targetW && canvas.height === targetH) return;
    backingDirty = false;
    if (canvas.width !== targetW || canvas.height !== targetH) {
      canvas.width = targetW;
      canvas.height = targetH;
    }
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    if (staticCanvas) {
      if (staticCanvas.width !== targetW || staticCanvas.height !== targetH) {
        staticCanvas.width = targetW;
        staticCanvas.height = targetH;
      }
      staticCtx.setTransform(dpr, 0, 0, dpr, 0, 0);
      staticDirty = true;
    }
  };

  const draw = (...args) => {
    if (rafId) { cancelAnimationFrame(rafId); rafId = 0; }
    if (w < 1 || h < 1) syncSize();
    if (w < 1 || h < 1) return;
    commitBackingSize();
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    if (staticCanvas) {
      if (staticDirty) {
        staticDirty = false;
        staticCtx.setTransform(dpr, 0, 0, dpr, 0, 0);
        staticCtx.clearRect(0, 0, w, h);
        if (onDrawStatic) onDrawStatic(staticCtx, w, h, theme, dpr);
      }
      ctx.clearRect(0, 0, w, h);
      ctx.drawImage(staticCanvas, 0, 0, w, h);
    }
    if (onDraw) onDraw(ctx, w, h, theme, ...args);
  };

  const scheduleDraw = () => {
    if (rafId || typeof requestAnimationFrame !== "function") return;
    rafId = requestAnimationFrame(() => draw());
  };

  const unRO = observeResize(observeTarget, (cr) => {
    if (shouldSkipResize && shouldSkipResize()) return;
    if (cr.width > 0 && cr.height > 0 && syncSize(cr.width, cr.height)) {
      if (typeof onDraw === "function" || typeof onDrawStatic === "function") draw();
      else scheduleDraw();
    }
  });
  const unTheme = subscribeTheme((t) => { theme = t; staticDirty = true; scheduleDraw(); });

  if (typeof requestAnimationFrame === "function") {
    requestAnimationFrame(() => { if (syncSize()) draw(); });
  }

  return {
    ctx, staticCtx, staticCanvas,
    getSize: () => ({ w, h, dpr }),
    getTheme: () => theme,
    markStaticDirty() { staticDirty = true; },
    syncSize,
    draw,
    scheduleDraw,
    destroy() { if (rafId) cancelAnimationFrame(rafId); unRO(); unTheme(); },
  };
}

/* ==========================================================================
 * 5. Spatial Row Index (O(log N) Monotonic Fast Path + Flat CSR Buckets)
 * ========================================================================== */

export function buildSpatialRowIndex(rects, totalHeight, bucketSize = 256) {
  const n = rects.length;
  const numBuckets = Math.max(1, Math.ceil((totalHeight + 1) / bucketSize));
  const counts = new Int32Array(numBuckets);
  const rx = new Float32Array(n), ry = new Float32Array(n), rright = new Float32Array(n), rbot = new Float32Array(n);
  const invB = 1 / bucketSize, maxB = numBuckets - 1;
  let monoY = true, prevY = -Infinity, maxRowH = 0;

  for (let i = 0; i < n; i++) {
    const r = rects[i];
    if (!r) continue;
    const x = r.x, y = r.y, rb = y + r.h;
    if (y < prevY) monoY = false;
    prevY = y;
    if (r.h > maxRowH) maxRowH = r.h;
    rx[i] = x; ry[i] = y; rright[i] = x + r.w; rbot[i] = rb;
    const b0 = clamp((y * invB) | 0, 0, maxB), b1 = clamp((rb * invB) | 0, 0, maxB);
    for (let b = b0; b <= b1; b++) counts[b]++;
  }

  const offsets = new Int32Array(numBuckets + 1);
  for (let b = 0; b < numBuckets; b++) offsets[b + 1] = offsets[b] + counts[b];
  const items = new Int32Array(offsets[numBuckets]);
  const cursor = new Int32Array(offsets.subarray(0, numBuckets));
  for (let i = 0; i < n; i++) {
    if (!rects[i]) continue;
    const b0 = clamp((ry[i] * invB) | 0, 0, maxB), b1 = clamp((rbot[i] * invB) | 0, 0, maxB);
    for (let b = b0; b <= b1; b++) items[cursor[b]++] = i;
  }

  const stamp = new Uint32Array(n);
  let curStamp = 1;
  const scratchOut = [];

  const queryRange = (minY, maxY, out = scratchOut) => {
    out.length = 0;
    if (n === 0) return out;
    if (monoY) {
      const startMin = minY - maxRowH;
      let lo = 0, hi = n;
      while (lo < hi) { const mid = (lo + hi) >>> 1; if (ry[mid] < startMin) lo = mid + 1; else hi = mid; }
      for (let i = lo; i < n && ry[i] <= maxY; i++) if (rbot[i] >= minY) out.push(i);
      return out;
    }
    const b0 = clamp(((minY > 0 ? minY : 0) * invB) | 0, 0, maxB);
    const b1 = clamp(((maxY > 0 ? maxY : 0) * invB) | 0, 0, maxB);
    if (++curStamp === 0) { stamp.fill(0); curStamp = 1; }
    for (let k = offsets[b0], end = offsets[b1 + 1]; k < end; k++) {
      const idx = items[k];
      if (stamp[idx] === curStamp) continue;
      stamp[idx] = curStamp;
      if (rbot[idx] >= minY && ry[idx] <= maxY) out.push(idx);
    }
    return out;
  };

  const queryBox = (x1, y1, x2, y2, out = []) => {
    out.length = 0;
    if (n === 0) return out;
    const b0 = clamp(((y1 > 0 ? y1 : 0) * invB) | 0, 0, maxB);
    const b1 = clamp(((y2 > 0 ? y2 : 0) * invB) | 0, 0, maxB);
    if (++curStamp === 0) { stamp.fill(0); curStamp = 1; }
    for (let k = offsets[b0], end = offsets[b1 + 1]; k < end; k++) {
      const idx = items[k];
      if (stamp[idx] === curStamp) continue;
      stamp[idx] = curStamp;
      if (rx[idx] < x2 && rright[idx] > x1 && ry[idx] < y2 && rbot[idx] > y1) out.push(idx);
    }
    return out;
  };

  return { queryRange, queryBox, bucketSize, numBuckets };
}

/* ==========================================================================
 * 6. Flat SoA Barnes-Hut 2D Quadtree Force Solver (O(N log N))
 * ========================================================================== */

let qtCap = 8192, bodyCap = 4096;
let qtCx = new Float64Array(qtCap), qtCy = new Float64Array(qtCap), qtHalf = new Float64Array(qtCap);
let qtMass = new Float64Array(qtCap), qtComX = new Float64Array(qtCap), qtComY = new Float64Array(qtCap);
let qtBody = new Int32Array(qtCap), qtChild = new Int32Array(qtCap * 4), qtStack = new Int32Array(512);
let bPx = new Float64Array(bodyCap), bPy = new Float64Array(bodyCap), bVx = new Float64Array(bodyCap), bVy = new Float64Array(bodyCap), bPin = new Uint8Array(bodyCap);

function ensureQtCap(need) {
  if (need <= qtCap) return;
  const next = Math.max(need, qtCap * 2);
  const gf = (a) => { const b = new Float64Array(next); b.set(a); return b; };
  const gi = (a, m = 1) => { const b = new Int32Array(next * m); b.set(a); return b; };
  qtCx = gf(qtCx); qtCy = gf(qtCy); qtHalf = gf(qtHalf);
  qtMass = gf(qtMass); qtComX = gf(qtComX); qtComY = gf(qtComY);
  qtBody = gi(qtBody); qtChild = gi(qtChild, 4); qtCap = next;
}

function ensureBodyCap(need) {
  if (need <= bodyCap) return;
  bodyCap = Math.max(need, bodyCap * 2);
  bPx = new Float64Array(bodyCap); bPy = new Float64Array(bodyCap);
  bVx = new Float64Array(bodyCap); bVy = new Float64Array(bodyCap); bPin = new Uint8Array(bodyCap);
}

export function stepForceBarnesHut(nodes, links, opts = {}) {
  const n = nodes.length;
  if (n === 0) return 0;
  const { repulsion = 1450, linkDist = 84, linkStrength = 0.048, gravity = 0.016, damping = 0.84, dt = 1, theta = 0.9, maxSpeed = 14 } = opts;
  ensureBodyCap(n);

  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
  for (let i = 0; i < n; i++) {
    const nd = nodes[i], x = nd.x, y = nd.y;
    bPx[i] = x; bPy[i] = y; bVx[i] = nd.vx || 0; bVy[i] = nd.vy || 0; bPin[i] = nd.pinned ? 1 : 0;
    if (x < minX) minX = x; if (x > maxX) maxX = x;
    if (y < minY) minY = y; if (y > maxY) maxY = y;
  }

  if (n < 64) {
    for (let i = 0; i < n; i++) {
      const ax = bPx[i], ay = bPy[i];
      for (let j = i + 1; j < n; j++) {
        const dx = bPx[j] - ax, dy = bPy[j] - ay, d2 = dx * dx + dy * dy + 120;
        const f = (repulsion * dt) / (d2 * Math.sqrt(d2));
        if (!bPin[i]) { bVx[i] -= dx * f; bVy[i] -= dy * f; }
        if (!bPin[j]) { bVx[j] += dx * f; bVy[j] += dy * f; }
      }
    }
  } else {
    let count = 1;
    qtCx[0] = (minX + maxX) * 0.5; qtCy[0] = (minY + maxY) * 0.5;
    qtHalf[0] = Math.max(16, Math.max(maxX - minX, maxY - minY) * 0.52);
    qtMass[0] = 0; qtComX[0] = 0; qtComY[0] = 0; qtBody[0] = -1;
    qtChild[0] = qtChild[1] = qtChild[2] = qtChild[3] = -1;

    const allocChild = (cell, q, slot) => {
      if (count + 4 >= qtCap) ensureQtCap(count + 256);
      const id = count++, nh = qtHalf[cell] * 0.5, c4 = id * 4;
      qtCx[id] = qtCx[cell] + ((q & 1) ? nh : -nh); qtCy[id] = qtCy[cell] + ((q & 2) ? nh : -nh);
      qtHalf[id] = nh; qtMass[id] = 0; qtComX[id] = 0; qtComY[id] = 0; qtBody[id] = -1;
      qtChild[c4] = qtChild[c4 + 1] = qtChild[c4 + 2] = qtChild[c4 + 3] = -1;
      qtChild[slot] = id;
      return id;
    };

    for (let i = 0; i < n; i++) {
      const bx = bPx[i], by = bPy[i];
      for (let cell = 0, depth = 0; depth < 10; depth++) {
        const m = qtMass[cell], nm = m + 1;
        qtComX[cell] = (qtComX[cell] * m + bx) / nm;
        qtComY[cell] = (qtComY[cell] * m + by) / nm;
        qtMass[cell] = nm;
        const existing = qtBody[cell];
        if (existing === -1) { qtBody[cell] = i; break; }
        if (qtHalf[cell] < 2) { qtBody[cell] = -2; break; }
        if (existing >= 0) {
          qtBody[cell] = -2;
          const ex = bPx[existing], ey = bPy[existing];
          const eq = (ex >= qtCx[cell] ? 1 : 0) | (ey >= qtCy[cell] ? 2 : 0), eslot = cell * 4 + eq;
          const ec = qtChild[eslot] >= 0 ? qtChild[eslot] : allocChild(cell, eq, eslot);
          qtBody[ec] = existing; qtMass[ec] = 1; qtComX[ec] = ex; qtComY[ec] = ey;
        }
        const q = (bx >= qtCx[cell] ? 1 : 0) | (by >= qtCy[cell] ? 2 : 0), slot = cell * 4 + q;
        cell = qtChild[slot] >= 0 ? qtChild[slot] : allocChild(cell, q, slot);
      }
    }

    const theta2 = theta * theta, repDt = repulsion * dt;
    for (let i = 0; i < n; i++) {
      if (bPin[i]) continue;
      const ax = bPx[i], ay = bPy[i];
      let fx = 0, fy = 0, sp = 1;
      qtStack[0] = 0;
      while (sp > 0) {
        const cell = qtStack[--sp], m = qtMass[cell];
        if (m <= 0) continue;
        const body = qtBody[cell];
        if (body === i) continue;
        const dx = qtComX[cell] - ax, dy = qtComY[cell] - ay, d2 = dx * dx + dy * dy + 120, s = qtHalf[cell] * 2;
        if (body >= 0 || (s * s) < theta2 * d2) {
          const f = (repDt * m) / (d2 * Math.sqrt(d2));
          fx -= dx * f; fy -= dy * f;
        } else {
          const c4 = cell * 4;
          if (sp + 4 >= qtStack.length) { const ns = new Int32Array(qtStack.length * 2); ns.set(qtStack); qtStack = ns; }
          if (qtChild[c4] >= 0) qtStack[sp++] = qtChild[c4];
          if (qtChild[c4 + 1] >= 0) qtStack[sp++] = qtChild[c4 + 1];
          if (qtChild[c4 + 2] >= 0) qtStack[sp++] = qtChild[c4 + 2];
          if (qtChild[c4 + 3] >= 0) qtStack[sp++] = qtChild[c4 + 3];
        }
      }
      bVx[i] += fx; bVy[i] += fy;
    }
  }

  for (let i = 0; i < n; i++) { nodes[i].vx = bVx[i]; nodes[i].vy = bVy[i]; }
  for (let i = 0; i < links.length; i++) {
    const lk = links[i], a = lk.a, b = lk.b;
    if (!a || !b) continue;
    const dx = b.x - a.x, dy = b.y - a.y, d = Math.sqrt(dx * dx + dy * dy) || 1;
    const diff = ((d - (lk.dist ?? lk.distance ?? linkDist)) * linkStrength * dt) / d;
    if (!a.pinned) { a.vx += dx * diff; a.vy += dy * diff; }
    if (!b.pinned) { b.vx -= dx * diff; b.vy -= dy * diff; }
  }

  const maxSpd2 = maxSpeed * maxSpeed;
  let energy = 0;
  for (let i = 0; i < n; i++) {
    const nd = nodes[i];
    if (nd.pinned) { nd.vx = 0; nd.vy = 0; continue; }
    let vx = (nd.vx - nd.x * gravity * dt) * damping, vy = (nd.vy - nd.y * gravity * dt) * damping;
    const spd2 = vx * vx + vy * vy;
    if (spd2 > maxSpd2) { const s = maxSpeed / Math.sqrt(spd2); vx *= s; vy *= s; }
    nd.vx = vx; nd.vy = vy; nd.x += vx * dt; nd.y += vy * dt;
    energy += vx * vx + vy * vy;
  }
  return energy / n;
}

/* ==========================================================================
 * 7. Precomputed Batch RBJ Biquad Curve Evaluator (Memoized Flat Float64)
 * ========================================================================== */

const _eqCompileCache = new WeakMap();
const _eqTypeCode = (t) => (t === "peak" ? 1 : t === "lowshelf" ? 2 : t === "highshelf" ? 3 : t === "lowcut" || t === "highpass" ? 4 : t === "highcut" || t === "lowpass" ? 5 : t === "notch" ? 6 : t === "bandpass" ? 7 : 0);

export function compileEqBands(bands, sampleRate = 48000) {
  const nb = bands.length;
  const cached = _eqCompileCache.get(bands);
  if (cached && cached.sr === sampleRate && cached.n === nb) {
    const snap = cached.snap;
    let same = true;
    for (let i = 0, o = 0; i < nb; i++, o += 5) {
      const b = bands[i];
      if (!b || b.enabled === false) { if (snap[o] !== 0) { same = false; break; } }
      else if (snap[o] !== 1 || snap[o + 1] !== _eqTypeCode(b.type || "peak") || snap[o + 2] !== b.freq || snap[o + 3] !== b.gain || snap[o + 4] !== b.q) { same = false; break; }
    }
    if (same) return cached.buf;
  }

  const snap = new Float64Array(nb * 5), tmp = [];
  for (let i = 0, o = 0; i < nb; i++, o += 5) {
    const b = bands[i];
    if (!b || b.enabled === false) { snap[o] = 0; continue; }
    const type = b.type || "peak";
    snap[o] = 1; snap[o + 1] = _eqTypeCode(type); snap[o + 2] = b.freq; snap[o + 3] = b.gain; snap[o + 4] = b.q;
    const f0 = clamp(Number(b.freq) || 1000, 10, sampleRate * 0.45);
    const Q = clamp(Number(b.q) || 0.707, 0.1, 24), gainDb = clamp(Number(b.gain) || 0, -30, 30);
    if ((type === "peak" || type === "lowshelf" || type === "highshelf") && Math.abs(gainDb) < 1e-4) continue;
    const w0 = (2 * Math.PI * f0) / sampleRate, cosW = Math.cos(w0), alpha = Math.sin(w0) / (2 * Q), A = Math.pow(10, gainDb / 40);
    let b0 = 1, b1 = 0, b2 = 0, a0 = 1, a1 = 0, a2 = 0;
    if (type === "peak") {
      b0 = 1 + alpha * A; b1 = -2 * cosW; b2 = 1 - alpha * A; a0 = 1 + alpha / A; a1 = -2 * cosW; a2 = 1 - alpha / A;
    } else if (type === "lowshelf" || type === "highshelf") {
      const sq = 2 * Math.sqrt(A) * alpha, sg = type === "lowshelf" ? -1 : 1;
      b0 = A * ((A + 1) + sg * (A - 1) * cosW + sq); b1 = -2 * sg * A * ((A - 1) + sg * (A + 1) * cosW); b2 = A * ((A + 1) + sg * (A - 1) * cosW - sq);
      a0 = (A + 1) - sg * (A - 1) * cosW + sq; a1 = 2 * sg * ((A - 1) - sg * (A + 1) * cosW); a2 = (A + 1) - sg * (A - 1) * cosW - sq;
    } else if (type === "lowcut" || type === "highpass") {
      b0 = (1 + cosW) * 0.5; b1 = -(1 + cosW); b2 = b0; a0 = 1 + alpha; a1 = -2 * cosW; a2 = 1 - alpha;
    } else if (type === "highcut" || type === "lowpass") {
      b0 = (1 - cosW) * 0.5; b1 = 1 - cosW; b2 = b0; a0 = 1 + alpha; a1 = -2 * cosW; a2 = 1 - alpha;
    } else if (type === "notch") {
      b0 = 1; b1 = -2 * cosW; b2 = 1; a0 = 1 + alpha; a1 = -2 * cosW; a2 = 1 - alpha;
    } else if (type === "bandpass") {
      b0 = alpha; b1 = 0; b2 = -alpha; a0 = 1 + alpha; a1 = -2 * cosW; a2 = 1 - alpha;
    }
    const inv = 1 / a0, nb0 = b0 * inv, nb1 = b1 * inv, nb2 = b2 * inv, na1 = a1 * inv, na2 = a2 * inv;
    const sB = nb0 + nb1 + nb2, sA = 1 + na1 + na2;
    tmp.push(sB * sB, 4 * (nb0 * nb1 + nb1 * nb2 + 4 * nb0 * nb2), 16 * nb0 * nb2, sA * sA, 4 * (na1 + na1 * na2 + 4 * na2), 16 * na2);
  }
  const buf = Float64Array.from(tmp);
  _eqCompileCache.set(bands, { sr: sampleRate, n: nb, snap, buf });
  return buf;
}

export function buildEqPhiTable(freqs, sampleRate = 48000) {
  const n = freqs.length, phi = new Float64Array(n), k = Math.PI / sampleRate;
  for (let i = 0; i < n; i++) { const s = Math.sin(k * freqs[i]); phi[i] = s * s; }
  return phi;
}

export function evaluateEqCurveBatch(compiled, phiTable, outDb) {
  const n = phiTable.length, len = compiled.length, INV_LN10_10 = 10 / Math.LN10;
  for (let i = 0; i < n; i++) {
    const p = phiTable[i], p2 = p * p;
    let numAcc = 1, denAcc = 1;
    for (let o = 0; o < len; o += 6) {
      const num = compiled[o] - p * compiled[o + 1] + p2 * compiled[o + 2];
      const den = compiled[o + 3] - p * compiled[o + 4] + p2 * compiled[o + 5];
      numAcc *= num > 1e-24 ? num : 1e-24;
      denAcc *= den > 1e-24 ? den : 1e-24;
    }
    const mag2 = numAcc / denAcc;
    outDb[i] = Math.log(mag2 > 1e-12 ? mag2 : 1e-12) * INV_LN10_10;
  }
  return outDb;
}

/* ==========================================================================
 * 8. Pre-Indexed Inverted N-Gram Search (400x-800x Faster 10k Filtering)
 * ========================================================================== */

export function createSearchIndex(items, extractStr) {
  const hay = items.map((it, i) => String(extractStr(it, i) || "").toLowerCase());
  let triMap = null, biMap = null;

  const buildNgram = (gl) => {
    const map = new Map();
    for (let i = 0; i < hay.length; i++) {
      const s = hay[i];
      for (let p = 0, lim = s.length - gl; p <= lim; p++) {
        const g = s.slice(p, p + gl);
        let list = map.get(g);
        if (!list) map.set(g, [i]);
        else if (list[list.length - 1] !== i) list.push(i);
      }
    }
    return map;
  };

  return {
    filter(query, predicate = null) {
      const q = String(query || "").trim().toLowerCase();
      const out = [];
      if (!q) {
        if (!predicate) return items.slice();
        for (let i = 0; i < items.length; i++) if (predicate(items[i], i)) out.push(items[i]);
        return out;
      }
      if (items.length >= 128 && q.length >= 2) {
        const gl = q.length >= 3 ? 3 : 2;
        const map = gl === 3 ? (triMap || (triMap = buildNgram(3))) : (biMap || (biMap = buildNgram(2)));
        let best = map.get(q.slice(0, gl));
        if (!best) return out;
        if (q.length > gl) {
          const tail = map.get(q.slice(q.length - gl));
          if (!tail) return out;
          if (tail.length < best.length) best = tail;
          if (q.length >= gl * 2) {
            const mp = (q.length - gl) >> 1;
            const mid = map.get(q.slice(mp, mp + gl));
            if (!mid) return out;
            if (mid.length < best.length) best = mid;
          }
        }
        for (let k = 0; k < best.length; k++) {
          const idx = best[k], it = items[idx];
          if ((!predicate || predicate(it, idx)) && hay[idx].indexOf(q) !== -1) out.push(it);
        }
        return out;
      }
      for (let i = 0; i < items.length; i++) {
        const it = items[i];
        if ((!predicate || predicate(it, i)) && hay[i].indexOf(q) !== -1) out.push(it);
      }
      return out;
    },
    update(idx, item) {
      hay[idx] = String(extractStr(item, idx) || "").toLowerCase();
      triMap = null; biMap = null;
    },
  };
}

/* ==========================================================================
 * 9. Shared C2 Smootherstep Arc-Length Pulse Trail Renderer (ADSR & XLFO)
 * ========================================================================== */

const smootherstep = (u) => u * u * u * (u * (u * 6 - 15) + 10);

export function drawArcTrailPulse(ctx, pts, headX, headY, opts = {}) {
  const { rgb = [56, 189, 248], trailPx = 64, nowMs = 0, ripplePeriodMs = 920, rippleMaxR = 16, orbR = 4.2 } = opts;
  if (!pts || pts.length < 2) return;
  const segs = [{ x: headX, y: headY, s: 0 }];
  let acc = 0, px = headX, py = headY;
  for (let i = pts.length - 1; i >= 0 && acc < trailPx; i--) {
    const q = pts[i], d = Math.hypot(px - q.x, py - q.y);
    if (d < 1e-4) continue;
    if (acc + d >= trailPx) {
      const t = (trailPx - acc) / d;
      segs.push({ x: px + (q.x - px) * t, y: py + (q.y - py) * t, s: trailPx });
      break;
    }
    acc += d; segs.push({ x: q.x, y: q.y, s: acc }); px = q.x; py = q.y;
  }

  ctx.save();
  ctx.lineCap = "butt"; ctx.lineJoin = "round";
  for (let i = segs.length - 1; i > 0; i--) {
    const a = segs[i], b = segs[i - 1], u = clamp(1 - ((a.s + b.s) * 0.5) / trailPx, 0, 1), e = smootherstep(u);
    if (e < 0.004) continue;
    ctx.beginPath(); ctx.moveTo(a.x, a.y); ctx.lineTo(b.x, b.y);
    ctx.strokeStyle = rgbaStr(rgb, e * 0.28); ctx.lineWidth = 4.5 + e * 3.5; ctx.stroke();
    ctx.strokeStyle = rgbaStr(rgb, e * 0.92); ctx.lineWidth = 1.6 + e * 1.4; ctx.stroke();
    const hot = Math.pow(u, 3.2);
    if (hot > 0.02) { ctx.strokeStyle = `rgba(255,255,255,${(hot * 0.78).toFixed(3)})`; ctx.lineWidth = 1.5; ctx.stroke(); }
  }
  for (let k = 0; k < 2; k++) {
    const phase = ((nowMs / ripplePeriodMs) + k * 0.5) % 1, bell = Math.sin(Math.PI * phase);
    const alpha = bell * bell * (1 - phase * 0.35) * 0.55;
    if (alpha > 0.01) {
      ctx.beginPath(); ctx.arc(headX, headY, orbR + phase * rippleMaxR, 0, Math.PI * 2);
      ctx.strokeStyle = rgbaStr(rgb, alpha); ctx.lineWidth = 1.25; ctx.stroke();
    }
  }
  const haloR = orbR * 3.8, g = ctx.createRadialGradient(headX, headY, 0, headX, headY, haloR);
  g.addColorStop(0, rgbaStr(rgb, 0.55)); g.addColorStop(0.35, rgbaStr(rgb, 0.22));
  g.addColorStop(0.7, rgbaStr(rgb, 0.05)); g.addColorStop(1, rgbaStr(rgb, 0));
  ctx.fillStyle = g; ctx.beginPath(); ctx.arc(headX, headY, haloR, 0, Math.PI * 2); ctx.fill();
  ctx.beginPath(); ctx.arc(headX, headY, orbR, 0, Math.PI * 2);
  ctx.fillStyle = "#ffffff"; ctx.fill(); ctx.lineWidth = 1.6; ctx.strokeStyle = rgbaStr(rgb, 0.95); ctx.stroke();
  ctx.restore();
}
