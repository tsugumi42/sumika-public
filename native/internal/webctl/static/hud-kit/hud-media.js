/**
 * Viewer HUD Kit v3.0 — Progressive Fluid Media Loader & Pro Lightbox Viewer (hud-media.js)
 * Zero-dependency, WebGPU-safe (zero backdrop-filter) media module:
 * binary GIF/APNG/WebP sniffing, progressive decode() reveals, WebCodecs frame player, and Spring FLIP Lightbox.
 */

import {
  createIcon, setButtonIcon, createSpring, HUD_SPRING_SETTLE, HUD_SPRING_GLIDE, HUD_SPRING_QUICK,
  dismissAnimated, attachTooltip, hideAllTooltips, attachPressSink, beginInteraction, endInteraction, isEditableElement,
} from "./hud-kit.js";
import { h, el, clamp, patchText, patchStyle, observeResize, recyclePool } from "./hud-core.js";

const nowMs = () => (typeof performance !== "undefined" ? performance.now() : Date.now());
const setVis = (node, show) => patchStyle(node, "display", show ? "" : "none");
const safeClose = (res) => { try { res?.close?.(); } catch {} };
const resolveMediaSrc = async (srcOrFn) => (typeof srcOrFn === "function" ? srcOrFn() : srcOrFn);
const elMap = (spec) => Object.fromEntries(Object.entries(spec).map(([k, [t, c, tx]]) => [k, el(t, c, tx)]));
const prefersReducedMotion = () =>
  typeof window !== "undefined" && typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
const isQuarterTurn = (deg) => { const r = (((Math.round(deg / 90) * 90) % 360) + 360) % 360; return r === 90 || r === 270; };
const mkImg = (cls, props = {}) => Object.assign(h("img", { class: cls, alt: "", decoding: "async", draggable: "false", ...props }), { draggable: false });
const detachVideo = (v) => { if (!v) return; try { v.pause(); } catch {} v.removeAttribute("src"); v.load?.(); };

/* --- 1. Pure Media Detection, Binary Sniffing & Viewport Geometry Helpers --- */

const VIDEO_EXTS = new Set(["mp4", "webm", "mov", "m4v", "ogv", "ogg", "mkv"]);
const IMAGE_EXTS = new Set(["png", "jpg", "jpeg", "webp", "avif", "gif", "apng", "svg", "bmp", "ico"]);
const EXT_TO_MIME = {
  mp4: "video/mp4", m4v: "video/mp4", webm: "video/webm", mov: "video/quicktime", ogv: "video/ogg", ogg: "video/ogg",
  gif: "image/gif", apng: "image/apng", png: "image/png", webp: "image/webp", jpg: "image/jpeg", jpeg: "image/jpeg",
  avif: "image/avif", svg: "image/svg+xml", bmp: "image/bmp",
};
const ANIM_TYPE_MAP = { gif: "gif", apng: "apng", "webp-anim": "webp", "animated-webp": "webp", awebp: "webp" };
const IMG_MIME_FMT = { "image/webp": "webp", "image/png": "png", "image/jpeg": "jpg", "image/avif": "avif", "image/svg+xml": "svg" };
const MAYBE_ANIM_FMTS = new Set(["png", "webp", "gif", "apng", "unknown"]);
const PNG_SIG = [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a];

function extractExtFromUrl(url) {
  if (typeof url !== "string" || !url || url.startsWith("data:") || url.startsWith("blob:")) return "";
  const clean = url.split(/[?#]/)[0], dot = clean.lastIndexOf(".");
  return dot < 0 || dot < clean.lastIndexOf("/") ? "" : clean.slice(dot + 1).toLowerCase();
}
const extractMimeFromDataUrl = (url) => (typeof url === "string" && url.startsWith("data:") ? (/^data:([^;,]+)/i.exec(url)?.[1]?.toLowerCase() || "") : "");

/** Classifies a media item or URL into { kind, format, mime, maybeAnimated }. */
export function detectMediaKind(itemOrUrl) {
  const item = typeof itemOrUrl === "string" ? { src: itemOrUrl } : (itemOrUrl || {});
  const url = String(item.fullSrc || item.src || item.url || "");
  const explicitType = String(item.type || item.kind || "").toLowerCase().trim();
  const explicitMime = String(item.mime || extractMimeFromDataUrl(url) || "").toLowerCase().trim();
  const ext = extractExtFromUrl(url);

  if (explicitType === "video" || explicitMime.startsWith("video/") || VIDEO_EXTS.has(ext)) {
    const format = explicitMime.includes("webm") ? "webm" : explicitMime.includes("quicktime") ? "mov"
      : explicitMime.includes("ogg") ? "ogv" : VIDEO_EXTS.has(ext) ? ext : "mp4";
    return { kind: "video", format, mime: explicitMime || EXT_TO_MIME[format] || "video/mp4", maybeAnimated: false };
  }
  const animFmt = ANIM_TYPE_MAP[explicitType]
    || (explicitMime === "image/gif" || ext === "gif" ? "gif" : "")
    || (explicitMime === "image/apng" || ext === "apng" ? "apng" : "")
    || (explicitType === "animated"
      ? (explicitMime.includes("webp") || ext === "webp" ? "webp" : explicitMime.includes("png") || ext === "png" ? "apng" : "gif")
      : "");
  if (animFmt) {
    return { kind: "animated", format: animFmt, mime: (explicitType === "animated" && explicitMime) || EXT_TO_MIME[animFmt] || "image/gif", maybeAnimated: true };
  }
  const format = IMG_MIME_FMT[explicitMime] || (ext === "jpeg" ? "jpg" : IMAGE_EXTS.has(ext) ? ext : "unknown");
  return { kind: "image", format, mime: explicitMime || EXT_TO_MIME[format] || "", maybeAnimated: MAYBE_ANIM_FMTS.has(format) };
}

const readU32BE = (b, i) => ((b[i] << 24) | (b[i + 1] << 16) | (b[i + 2] << 8) | b[i + 3]) >>> 0;
const readU32LE = (b, i) => (b[i] | (b[i + 1] << 8) | (b[i + 2] << 16) | (b[i + 3] << 24)) >>> 0;
const gifTableBytes = (packed) => (packed & 0x80 ? 3 * (1 << ((packed & 0x07) + 1)) : 0);
const matchTag = (b, off, tag) => { for (let i = 0; i < tag.length; i++) if (b[off + i] !== tag.charCodeAt(i)) return false; return true; };
const skipGifSubBlocks = (bytes, pos) => {
  for (const len = bytes.length; pos < len;) { const sub = bytes[pos++]; if (sub === 0) break; pos += sub; }
  return pos;
};

/** Pure binary header sniffer for GIF87a/89a, APNG (acTL), and Animated WebP (VP8X/ANIM/ANMF). */
export function detectAnimatedBytes(input) {
  const bytes = input instanceof Uint8Array ? input : input instanceof ArrayBuffer ? new Uint8Array(input)
    : ArrayBuffer.isView(input) ? new Uint8Array(input.buffer, input.byteOffset, input.byteLength) : null;
  if (!bytes || bytes.length < 12) return { animated: false, format: "unknown", frames: null };
  const len = bytes.length;

  // 1. GIF87a / GIF89a
  if (matchTag(bytes, 0, "GIF8") && (bytes[4] === 0x37 || bytes[4] === 0x39) && bytes[5] === 0x61) {
    let pos = 13 + gifTableBytes(bytes[10]), frames = 0;
    while (pos < len) {
      const block = bytes[pos++];
      if (block === 0x3b) break;
      if (block === 0x2c) { frames++; if (pos + 9 > len) break; pos += 9 + gifTableBytes(bytes[pos + 8]); }
      else if (block !== 0x21) break;
      if (pos >= len) break;
      pos = skipGifSubBlocks(bytes, pos + 1);
    }
    return { animated: frames > 1, format: "gif", frames };
  }
  // 2. PNG / APNG (\x89PNG\r\n\x1a\n)
  if (PNG_SIG.every((v, i) => bytes[i] === v)) {
    for (let pos = 8; pos + 12 <= len;) {
      const chunkLen = readU32BE(bytes, pos);
      if (matchTag(bytes, pos + 4, "acTL") && chunkLen >= 8 && pos + 16 <= len) {
        const numFrames = readU32BE(bytes, pos + 8);
        return { animated: numFrames > 1, format: numFrames > 1 ? "apng" : "png", frames: numFrames };
      }
      if (matchTag(bytes, pos + 4, "IDAT")) return { animated: false, format: "png", frames: 1 };
      if (matchTag(bytes, pos + 4, "IEND")) break;
      pos += 12 + chunkLen;
    }
    return { animated: false, format: "png", frames: 1 };
  }
  // 3. WebP (RIFF .... WEBP)
  if (matchTag(bytes, 0, "RIFF") && matchTag(bytes, 8, "WEBP")) {
    let hasAnimFlag = false, anmfCount = 0;
    for (let pos = 12; pos + 8 <= len;) {
      const chunkSize = readU32LE(bytes, pos + 4), dataStart = pos + 8;
      if (matchTag(bytes, pos, "VP8X") && dataStart < len && (bytes[dataStart] & 0x02)) hasAnimFlag = true;
      else if (matchTag(bytes, pos, "ANIM")) hasAnimFlag = true;
      else if (matchTag(bytes, pos, "ANMF")) anmfCount++;
      pos = dataStart + chunkSize + (chunkSize & 1);
    }
    const animated = anmfCount > 1 || hasAnimFlag;
    return { animated, format: "webp", frames: anmfCount > 0 ? anmfCount : (animated ? null : 1) };
  }
  return { animated: false, format: "unknown", frames: null };
}

/** Computes fitted rectangle for media inside stage dimensions, accounting for 90/270deg rotation. */
export function computeFitRect(mediaW, mediaH, stageW, stageH, opts = {}) {
  const { padding = 24, rotateDeg = 0, maxFitScale = 2.5 } = typeof opts === "number" ? { padding: opts } : opts;
  const mw = Math.max(1, Number(mediaW) || 1), mh = Math.max(1, Number(mediaH) || 1);
  const sw = Math.max(1, Number(stageW) || 1), sh = Math.max(1, Number(stageH) || 1);
  const swapped = isQuarterTurn(rotateDeg), effW = swapped ? mh : mw, effH = swapped ? mw : mh;
  const fitScale = Math.min(Math.max(32, sw - padding * 2) / effW, Math.max(32, sh - padding * 2) / effH, maxFitScale);
  const w = mw * fitScale, hPx = mh * fitScale;
  return { x: (sw - w) * 0.5, y: (sh - hPx) * 0.5, w, h: hPx, visW: effW * fitScale, visH: effH * fitScale, fitScale, effW, effH };
}

/** Anchors zoom around a cursor point so the pixel beneath the pointer stays fixed in screen space. */
export function computeZoomAroundPoint(panX, panY, zoom, nextZoom, cursorX, cursorY, stageCenterX, stageCenterY) {
  const z0 = Math.max(1e-4, Number(zoom) || 1), z1 = Math.max(1e-4, Number(nextZoom) || 1);
  const px = cursorX - stageCenterX, py = cursorY - stageCenterY, ratio = z1 / z0;
  return { panX: px - (px - panX) * ratio, panY: py - (py - panY) * ratio, zoom: z1 };
}
/** Computes pan boundaries so scaled media cannot drift completely off-stage. */
export function clampPanBounds(panX, panY, contentW, contentH, stageW, stageH) {
  const maxX = Math.max(0, (contentW - stageW) * 0.5), maxY = Math.max(0, (contentH - stageH) * 0.5);
  return { x: clamp(panX, -maxX, maxX) || 0, y: clamp(panY, -maxY, maxY) || 0, maxX, maxY };
}
/** Smooth hyperbolic rubber-band overscroll resistance for out-of-bounds dragging. */
export function applyRubberBand(val, min, max, resistance = 0.38, span = 180) {
  if (val < min) { const d = min - val; return min - (d * resistance * span) / (d * resistance + span); }
  if (val > max) { const d = val - max; return max + (d * resistance * span) / (d * resistance + span); }
  return val;
}
/** Formats seconds to tabular studio timecode (MM:SS.ff or H:MM:SS.ff). */
export function formatMediaTimecode(sec, fps = 30) {
  const rate = Math.max(1, Number(fps) || 30), roundRate = Math.round(rate);
  const totalFrames = Math.floor(Math.max(0, Number(sec) || 0) * rate + 1e-6);
  const ff = totalFrames % roundRate, wholeSec = Math.floor(totalFrames / roundRate);
  const ss = wholeSec % 60, mm = Math.floor(wholeSec / 60) % 60, hh = Math.floor(wholeSec / 3600);
  const p2 = (n) => String(n).padStart(2, "0");
  return hh > 0 ? `${hh}:${p2(mm)}:${p2(ss)}.${p2(ff)}` : `${p2(mm)}:${p2(ss)}.${p2(ff)}`;
}

/* --- 2. Progressive Fluid Media Surface (createProgressiveMedia) --- */

const _staggerBuckets = new Map();
function claimStaggerDelayMs(groupKey) {
  if (!groupKey) return 0;
  const now = nowMs();
  let bucket = _staggerBuckets.get(groupKey);
  if (!bucket || now - bucket.lastTs > 56) { bucket = { count: 0, lastTs: now }; _staggerBuckets.set(groupKey, bucket); }
  else bucket.lastTs = now;
  const delay = Math.min(108, bucket.count * 22);
  bucket.count++;
  return delay;
}

/**
 * Fluid progressive media surface supporting static/animated images and videos with img.decode() gating,
 * 4 reveal modes (bloom/curtain/crossfade/instant), calm breathing placeholder, cache fast-path, and retry UI.
 */
export function createProgressiveMedia(opts = {}) {
  const {
    fit = "cover", reveal: initReveal = "bloom", stagger = true, staggerGroup = "hud-media-default",
    spinnerDelayMs = 180, hoverPlay = true, lazy = false, formatBadge = false, onLoad = null, onError = null,
  } = opts;

  let revealMode = initReveal, currentOpts = { ...opts }, loadGen = 0, spinnerTimer = 0, settleTimer = 0;
  let state = "idle", mediaEl = null, posterEl = null, badgeEl = null, playBadgeEl = null, errorEl = null, hoverPlaying = false;

  // Calm breathing ambient placeholder + delayed micro-spinner
  const shimmer = el("div", "hud-media-shimmer");
  const placeholder = h("div", { class: "hud-media-placeholder" }, shimmer);
  const spinWrap = h("div", { class: "hud-media-spin-wrap", "aria-hidden": "true" }, el("span", "hud-media-spin-ring"));
  const root = h("div", { class: `hud-media-surface fit-${fit} reveal-${revealMode}` }, placeholder, spinWrap);

  const clearTimers = () => {
    if (spinnerTimer) { clearTimeout(spinnerTimer); spinnerTimer = 0; }
    if (settleTimer) { clearTimeout(settleTimer); settleTimer = 0; }
  };
  const clearErrorUi = () => { if (errorEl) { errorEl.remove(); errorEl = null; } };
  const clearMediaNodes = () => {
    if (mediaEl?.tagName === "VIDEO") detachVideo(mediaEl);
    mediaEl?.remove(); posterEl?.remove(); playBadgeEl?.remove(); badgeEl?.remove();
    mediaEl = posterEl = playBadgeEl = badgeEl = null;
  };
  const showErrorUi = (message = "加载失败") => {
    clearTimers(); state = "error";
    root.classList.remove("is-loading", "is-loaded", "is-settled", "is-fast", "show-spinner");
    root.classList.add("is-error");
    clearErrorUi();
    errorEl = h("div", { class: "hud-media-error" },
      el("span", "hud-media-error-msg", message),
      h("button", {
        type: "button", class: "hud-btn xs ghost hud-media-retry",
        onClick: (e) => { e.stopPropagation(); load(currentOpts, { forceReveal: true }); },
      }, createIcon("retry", 11), el("span", "", "重试")),
    );
    root.append(errorEl);
  };
  const applyFormatBadge = (info, item) => {
    if (!formatBadge) return;
    if (typeof formatBadge === "string") {
      badgeEl = el("span", `hud-media-kind-pill kind-${info.kind}`, formatBadge); root.append(badgeEl); return;
    }
    if (info.kind === "video") {
      badgeEl = h("span", { class: "hud-media-kind-pill kind-video" }, createIcon("play", 9), el("span", "", item.duration || info.format.toUpperCase()));
      root.append(badgeEl);
    } else if (info.kind === "animated") {
      badgeEl = el("span", "hud-media-kind-pill kind-animated", info.format.toUpperCase()); root.append(badgeEl);
    }
  };
  const settleLoaded = (gen, fastPath, delayMs) => {
    if (gen !== loadGen) return;
    clearTimers(); state = "loaded";
    root.classList.remove("is-loading", "is-error", "show-spinner");
    root.style.setProperty("--hud-media-delay", `${fastPath ? 0 : delayMs}ms`);
    const armSettle = (ms) => { settleTimer = setTimeout(() => { if (gen === loadGen) root.classList.add("is-settled"); }, ms); };
    if (fastPath || revealMode === "instant" || prefersReducedMotion()) {
      root.classList.add("is-fast", "is-loaded"); armSettle(95);
    } else {
      requestAnimationFrame(() => {
        if (gen !== loadGen) return;
        root.classList.add("is-loaded"); armSettle((revealMode === "curtain" ? 460 : 400) + delayMs);
      });
    }
  };
  const finishLoad = (gen, t0, forceReveal, payload) => {
    if (gen !== loadGen) return;
    const fastPath = !forceReveal && nowMs() - t0 < 36;
    settleLoaded(gen, fastPath, stagger && !fastPath ? claimStaggerDelayMs(staggerGroup) : 0);
    onLoad?.(payload);
  };

  const load = async (nextOpts = {}, overrides = {}) => {
    const gen = ++loadGen;
    clearTimers(); clearErrorUi(); clearMediaNodes();
    currentOpts = { ...currentOpts, ...nextOpts };
    const forceReveal = Boolean(overrides.forceReveal ?? currentOpts.forceReveal);
    const info = detectMediaKind(currentOpts);

    state = "loading";
    root.classList.remove("is-loaded", "is-settled", "is-fast", "is-error", "show-spinner", "is-hover-playing");
    root.classList.add("is-loading");
    root.style.setProperty("--hud-media-delay", "0ms");
    placeholder.style.background = currentOpts.placeholderColor || "";

    const lqip = currentOpts.lqip || (info.kind === "video" ? currentOpts.poster || currentOpts.thumbSrc : null);
    const hasLqip = Boolean(lqip && typeof lqip === "string");
    root.classList.toggle("has-lqip", hasLqip);
    if (hasLqip) { posterEl = mkImg("hud-media-lqip", { src: lqip }); placeholder.insertBefore(posterEl, shimmer); }
    if (spinnerDelayMs >= 0) {
      spinnerTimer = setTimeout(() => { if (gen === loadGen && state === "loading") root.classList.add("show-spinner"); }, spinnerDelayMs);
    }

    const t0 = nowMs();
    let resolvedUrl = "";
    try { resolvedUrl = await resolveMediaSrc(currentOpts.src); }
    catch (err) { if (gen === loadGen) { showErrorUi("资源读取失败"); onError?.(err); } return; }
    if (gen !== loadGen) return;
    if (!resolvedUrl) { showErrorUi("空媒体地址"); return; }

    if (info.kind === "video") {
      const video = Object.assign(
        h("video", { class: "hud-media-el hud-media-video", preload: "metadata", poster: currentOpts.poster || currentOpts.thumbSrc || null }),
        { muted: true, playsInline: true, loop: true },
      );
      mediaEl = video; root.insertBefore(video, spinWrap);
      playBadgeEl = h("div", { class: "hud-media-play-pill" }, createIcon("play", 11));
      root.append(playBadgeEl); applyFormatBadge(info, currentOpts);
      video.addEventListener("loadeddata", () => finishLoad(gen, t0, forceReveal, {
        el: video, width: video.videoWidth, height: video.videoHeight, duration: video.duration, kind: "video",
      }), { once: true });
      video.addEventListener("error", () => {
        if (gen !== loadGen) return;
        if (posterEl) settleLoaded(gen, false, 0); else showErrorUi("视频解码失败");
        onError?.(new Error("video load failed"));
      }, { once: true });
      video.src = resolvedUrl;
      return;
    }

    const img = mkImg("hud-media-el hud-media-img", { alt: currentOpts.alt || currentOpts.title || "", loading: lazy ? "lazy" : null });
    mediaEl = img; root.insertBefore(img, spinWrap); applyFormatBadge(info, currentOpts);
    let settled = false;
    const finalizeImage = async () => {
      if (settled || gen !== loadGen) return;
      settled = true;
      if (typeof img.decode === "function") { try { await img.decode(); } catch {} }
      finishLoad(gen, t0, forceReveal, { el: img, width: img.naturalWidth, height: img.naturalHeight, kind: info.kind });
    };
    img.addEventListener("load", finalizeImage, { once: true });
    img.addEventListener("error", (ev) => { if (gen === loadGen) { showErrorUi("图片加载失败"); onError?.(ev); } }, { once: true });
    img.src = resolvedUrl;
    if (img.complete && img.naturalWidth > 0) finalizeImage();
  };

  // Silent hover video preview
  const setHoverVideo = (active) => {
    if (mediaEl?.tagName !== "VIDEO" || (active ? !hoverPlay : !hoverPlaying)) return;
    hoverPlaying = active; root.classList.toggle("is-hover-playing", active);
    if (active) mediaEl.play?.().catch(() => {}); else { try { mediaEl.pause(); mediaEl.currentTime = 0; } catch {} }
  };
  const onEnter = () => setHoverVideo(true), onLeave = () => setHoverVideo(false);
  root.addEventListener("pointerenter", onEnter); root.addEventListener("pointerleave", onLeave);
  if (opts.src) load(opts);

  return {
    el: root,
    setSource: (nextOpts, overrides) => load(nextOpts, overrides),
    reload: (overrides = { forceReveal: true }) => load(currentOpts, overrides),
    setReveal(nextMode) { root.classList.remove(`reveal-${revealMode}`); revealMode = nextMode || "bloom"; root.classList.add(`reveal-${revealMode}`); },
    getState: () => state,
    getMediaEl: () => mediaEl,
    destroy() { loadGen++; clearTimers(); root.removeEventListener("pointerenter", onEnter); root.removeEventListener("pointerleave", onLeave); clearMediaNodes(); clearErrorUi(); },
  };
}

/* --- 3. Frame-Accurate Animated Image Player (GIF / APNG / Animated WebP) --- */

/** Decodes GIF/APNG/Animated WebP via WebCodecs ImageDecoder with LRU cache & playback controls. */
export function createAnimatedFramePlayer(opts = {}) {
  const { src, mime = "", canvas, autoplay = true, loop = true, onReady = null, onFrame = null, onFallback = null } = opts;
  const MAX_CACHE = 96, bitmapCache = new Map(), ctx = canvas ? canvas.getContext("2d") : null;
  let destroyed = false, decoder = null, frameCount = 0, currentFrame = 0;
  let playing = Boolean(autoplay), playMode = loop ? "loop" : "once", direction = 1, speed = 1;
  let rafId = 0, lastTs = 0, accumMs = 0, width = 0, height = 0, format = "gif", durationsMs = [], decodingFrame = false;

  const clearCache = () => { for (const entry of bitmapCache.values()) safeClose(entry?.bitmap); bitmapCache.clear(); };
  const blitToCanvas = (source, w, hPx) => {
    if (canvas.width !== w || canvas.height !== hPx) { canvas.width = w; canvas.height = hPx; }
    ctx.clearRect(0, 0, w, hPx);
    ctx.drawImage(source, 0, 0, w, hPx);
  };

  const drawFrameIndex = async (idx) => {
    if (destroyed || !decoder || !ctx || frameCount <= 0) return;
    const clamped = ((idx % frameCount) + frameCount) % frameCount;
    currentFrame = clamped;
    const cached = bitmapCache.get(clamped);
    if (cached) {
      bitmapCache.delete(clamped); bitmapCache.set(clamped, cached);
      blitToCanvas(cached.bitmap, cached.w, cached.h);
      onFrame?.(currentFrame, frameCount, cached.durationMs);
      return;
    }
    if (decodingFrame) return;
    decodingFrame = true;
    try {
      const { image: vf } = await decoder.decode({ frameIndex: clamped, completeFramesOnly: true });
      if (destroyed) { safeClose(vf); return; }
      const fw = vf.displayWidth || vf.codedWidth || width || 1, fh = vf.displayHeight || vf.codedHeight || height || 1;
      width = fw; height = fh;
      let durMs = vf.duration ? Math.round(vf.duration / 1000) : 60;
      if (durMs < 16) durMs = 60; // Standard browser clamp for 0/10ms GIF delays
      durationsMs[clamped] = durMs;
      blitToCanvas(vf, fw, fh);
      if (typeof createImageBitmap === "function" && fw * fh <= 1400 * 1400) {
        try {
          const bmp = await createImageBitmap(vf);
          if (!destroyed) {
            bitmapCache.set(clamped, { bitmap: bmp, w: fw, h: fh, durationMs: durMs });
            while (bitmapCache.size > MAX_CACHE) {
              const oldest = bitmapCache.keys().next().value;
              safeClose(bitmapCache.get(oldest)?.bitmap); bitmapCache.delete(oldest);
            }
          } else safeClose(bmp);
        } catch {}
      }
      safeClose(vf);
      onFrame?.(currentFrame, frameCount, durMs);
    } catch {} finally { decodingFrame = false; }
  };

  const stepLoop = (ts) => {
    rafId = 0;
    if (destroyed || !playing || frameCount <= 1) return;
    const dt = lastTs ? Math.min(120, Math.max(0, ts - lastTs)) : 16.67;
    lastTs = ts; accumMs += dt * speed;
    const curDur = durationsMs[currentFrame] || 60;
    if (accumMs >= curDur) {
      accumMs %= curDur;
      let next = currentFrame + direction;
      if (playMode === "pingpong") {
        if (next >= frameCount) { direction = -1; next = Math.max(0, frameCount - 2); }
        else if (next < 0) { direction = 1; next = Math.min(frameCount - 1, 1); }
      } else if (playMode === "once") {
        if (next >= frameCount) { playing = false; onFrame?.(currentFrame, frameCount, curDur); return; }
      } else next = ((next % frameCount) + frameCount) % frameCount;
      drawFrameIndex(next);
    }
    rafId = requestAnimationFrame(stepLoop);
  };
  const startLoop = () => { if (!destroyed && !rafId && playing && frameCount > 1) { lastTs = 0; rafId = requestAnimationFrame(stepLoop); } };
  const stopLoop = () => { if (rafId) { cancelAnimationFrame(rafId); rafId = 0; } lastTs = 0; };

  const init = async () => {
    if (typeof window === "undefined" || typeof window.ImageDecoder !== "function" || !src) { onFallback?.("unsupported"); return; }
    let buf;
    try {
      const resp = await fetch(src);
      if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
      buf = await resp.arrayBuffer();
    } catch { if (!destroyed) onFallback?.("cors"); return; }
    if (destroyed) return;
    const sniff = detectAnimatedBytes(new Uint8Array(buf));
    if (!sniff.animated) { onFallback?.("static", sniff); return; }
    format = sniff.format;
    const candidates = sniff.format === "apng" ? ["image/apng", "image/png"]
      : sniff.format === "gif" ? ["image/gif"] : sniff.format === "webp" ? ["image/webp"] : [];
    if (mime && !candidates.includes(mime)) candidates.push(mime);
    let chosenType = "";
    for (const t of candidates) { try { if (await window.ImageDecoder.isTypeSupported(t)) { chosenType = t; break; } } catch {} }
    if (!chosenType) { if (!destroyed) onFallback?.("mime-unsupported", sniff); return; }
    try {
      decoder = new window.ImageDecoder({ data: buf, type: chosenType });
      await decoder.tracks.ready;
      if (destroyed) { safeClose(decoder); return; }
      frameCount = decoder.tracks.selectedTrack?.frameCount || 0;
      if (frameCount <= 1) { safeClose(decoder); decoder = null; onFallback?.("static", sniff); return; }
      durationsMs = new Array(frameCount).fill(60);
      await drawFrameIndex(0);
      if (destroyed) return;
      onReady?.({ frameCount, width, height, format: sniff.format, durationMs: durationsMs[0] || 60 });
      if (playing) startLoop();
    } catch { safeClose(decoder); decoder = null; if (!destroyed) onFallback?.("decode-error", sniff); }
  };
  init();

  return {
    play() { if (frameCount > 1) { playing = true; accumMs = 0; startLoop(); } },
    pause() { playing = false; stopLoop(); },
    togglePlay() { if (playing) this.pause(); else this.play(); return playing; },
    isPlaying: () => playing,
    seekFrame(idx) { accumMs = 0; return drawFrameIndex(idx); },
    stepFrame(delta) { this.pause(); return drawFrameIndex(currentFrame + delta); },
    setSpeed(mult) { speed = clamp(Number(mult) || 1, 0.1, 4); return speed; },
    setMode(mode) { playMode = mode; if (mode !== "pingpong") direction = 1; return playMode; },
    getState: () => ({ frameCount, currentFrame, playing, speed, playMode, width, height, format, durationMs: durationsMs[currentFrame] || 60 }),
    capturePngDataUrl() { if (!canvas || canvas.width < 1 || canvas.height < 1) return ""; try { return canvas.toDataURL("image/png"); } catch { return ""; } },
    destroy() { destroyed = true; stopLoop(); clearCache(); safeClose(decoder); decoder = null; },
  };
}

/* --- 4. Spring-Driven FLIP Media Lightbox Viewer (openMediaViewer) --- */

let _activeViewer = null;
const BACKDROP_ORDER = ["dark", "gray", "checker"];
const BACKDROP_LABELS = { dark: "深色暗房背景", gray: "中性灰校色背景", checker: "透明棋盘格背景" };
const PLAYBACK_SPEEDS = [0.25, 0.5, 1, 1.5, 2];
const ANIM_MODES = ["loop", "pingpong", "once"];
const ANIM_MODE_LABELS = { loop: "循环播放", pingpong: "往返乒乓播放", once: "单次播放" };

function normalizeItems(opts) {
  if (Array.isArray(opts.items) && opts.items.length) return opts.items.map((it, i) => (typeof it === "string" ? { id: i, src: it, title: `Media ${i + 1}` } : it));
  if (opts.item) return [typeof opts.item === "string" ? { id: 0, src: opts.item, title: "Media" } : opts.item];
  return opts.src ? [{
    id: opts.id ?? 0, src: opts.src, fullSrc: opts.fullSrc, thumbSrc: opts.thumbSrc, poster: opts.poster,
    title: opts.title || "媒体预览", type: opts.type, mime: opts.mime, width: opts.width, height: opts.height, meta: opts.meta,
  }] : [];
}
const getVisibleRect = (node) => {
  if (!node?.isConnected) return null;
  const r = node.getBoundingClientRect();
  return r.width >= 4 && r.height >= 4 && r.bottom >= 0 && r.top <= window.innerHeight && r.right >= 0 && r.left <= window.innerWidth ? r : null;
};
const triggerDownload = (href, filename) => { const a = h("a", { href, download: filename }); document.body.append(a); a.click(); a.remove(); };

/** Opens the full-screen HUD Media Lightbox Viewer for images, animated GIF/APNG/WebP, and videos. */
export function openMediaViewer(opts = {}) {
  const items = normalizeItems(opts);
  if (!items.length) return null;
  if (_activeViewer) { _activeViewer.close({ immediate: true }); _activeViewer = null; }

  const {
    index: initIndex = 0, sourceEl = null, getSourceEl = null, backdrop: initBackdrop = "dark",
    showFilmstrip = items.length > 1, showInfo: initShowInfo = false,
    autoplay = true, loop: initLoop = true, onIndexChange = null, onClose = null,
  } = opts;

  let activeIdx = clamp(Math.floor(initIndex), 0, items.length - 1);
  let closed = false, closing = false, backdropMode = initBackdrop, infoOpen = Boolean(initShowInfo);
  let chromeHidden = false, pixelated = false, rotateDeg = 0, flipX = false;
  let loopEnabled = Boolean(initLoop), playbackSpeed = 1, animPlayMode = initLoop ? "loop" : "once";
  let mediaNatW = 800, mediaNatH = 600, loadGen = 0, videoRafId = 0, pillTimer = 0;
  let fitRect = { x: 0, y: 0, w: 600, h: 450, visW: 600, visH: 450, fitScale: 1 };
  let activeAnimPlayer = null, activeVideoEl = null, activeResolvedUrl = "", activeSourceGhost = null;
  let stageW = window.innerWidth, stageH = window.innerHeight, dismissDragY = 0;
  let closeLandingStarted = false, closeTargetX = 0, closeTargetY = 0, closeTargetScale = 1;
  const closeTimers = [], previouslyFocusedEl = typeof document !== "undefined" ? document.activeElement : null;

  const mkBtn = (icon, tip, key, onClick, { cls = "hud-btn sm ghost icon-only", text = "", size = 14, aria = null } = {}) => {
    const b = h("button", {
      type: "button", class: cls, text: text || null, "aria-label": aria,
      onClick: (e) => { e.stopPropagation(); onClick(b); },
    }, icon && createIcon(icon, size));
    attachPressSink(b);
    if (tip) attachTooltip(b, key ? { title: tip, shortcut: key } : { title: tip });
    return b;
  };
  const sep = () => el("span", "hud-lb-sep");

  // Declarative DOM assembly
  const dom = elMap({
    scrim: ["div", "hud-lb-scrim"], mediaPlate: ["div", "hud-lb-media-plate"], mediaSlot: ["div", "hud-lb-media-slot"],
    progressBar: ["div", "hud-lb-progress-bar"], pill: ["div", "hud-lb-pill"],
    countBadge: ["span", "hud-lb-count hud-num"], kindBadge: ["span", "hud-lb-format-pill"],
    titleEl: ["span", "hud-lb-title hud-truncate"], resEl: ["span", "hud-lb-res hud-num"],
    scrubBuf: ["div", "hud-lb-scrub-buf"], scrubFill: ["div", "hud-lb-scrub-fill"], scrubThumb: ["div", "hud-lb-scrub-thumb"],
    timeReadout: ["span", "hud-lb-time hud-num", "00:00.00"], infoBody: ["div", "hud-lb-info-body hud-scroll"],
  });

  const mediaWrap = h("div", { class: "hud-lb-media-wrap" }, dom.mediaPlate, dom.mediaSlot);
  const stage = h("div", { class: "hud-lb-stage" }, mediaWrap, dom.progressBar, dom.pill);

  const btnZoomReadout = mkBtn(null, "切换适应窗口 / 100% 原始尺寸", "0 / 1", () => toggleFitActual(), { cls: "hud-btn sm ghost hud-lb-zoom-btn hud-num", text: "Fit" });
  const btnFlipH = mkBtn("flipH", "水平镜像翻转", "F", () => toggleFlipH());
  const btnPixel = mkBtn("pixelGrid", "临近采样像素视图", "P", () => togglePixelated());
  const btnBackdrop = mkBtn("checker", "切换画布底色（深色 / 中灰 / 棋盘格）", "B", () => cycleBackdrop());
  const btnInfo = mkBtn("info", "媒体信息面板", "I", () => toggleInfo());
  btnBackdrop.classList.toggle("active", backdropMode === "checker");
  btnInfo.classList.toggle("active", infoOpen);

  const topBar = h("div", { class: "hud-lb-top" },
    h("div", { class: "hud-lb-top-left" }, dom.countBadge, dom.kindBadge, dom.titleEl, dom.resEl),
    h("div", { class: "hud-lb-top-right" },
      mkBtn("zoomOut", "缩小", "-", () => stepZoom(1 / 1.3)), btnZoomReadout, mkBtn("zoomIn", "放大", "+", () => stepZoom(1.3)), sep(),
      mkBtn("rotateCcw", "逆时针旋转 90°", "Shift+R", () => setRotation(rotateDeg - 90)),
      mkBtn("rotateCw", "顺时针旋转 90°", "R", () => setRotation(rotateDeg + 90)), btnFlipH, sep(),
      btnPixel, btnBackdrop, mkBtn("camera", "导出当前帧 / 下载原图", "S", () => exportCurrentFrame()), btnInfo, sep(),
      mkBtn("close", "关闭查看器", "Esc", () => close()),
    ),
  );

  const btnPrev = items.length > 1 ? mkBtn("chevronLeft", "", "", () => navigate(-1), { cls: "hud-lb-nav prev", size: 18, aria: "上一项" }) : null;
  const btnNext = items.length > 1 ? mkBtn("chevronRight", "", "", () => navigate(1), { cls: "hud-lb-nav next", size: 18, aria: "下一项" }) : null;
  const btnPlay = mkBtn("pause", "播放 / 暂停", "Space", () => toggleMediaPlay());
  const scrubWrap = h("div", { class: "hud-lb-scrub" }, h("div", { class: "hud-lb-scrub-track" }, dom.scrubBuf, dom.scrubFill, dom.scrubThumb));
  const btnSpeed = mkBtn(null, "切换播放倍速", "", () => cycleSpeed(), { cls: "hud-btn xs ghost hud-lb-speed-btn hud-num", text: "1x" });
  const btnLoopMode = mkBtn("loop", "循环 / 乒乓播放模式", "L", () => cycleLoopMode());
  btnLoopMode.classList.toggle("active", loopEnabled);

  const btnMute = mkBtn("volume", "静音 / 取消静音", "M", () => toggleMute());
  const volRange = h("input", {
    type: "range", class: "hud-lb-vol-range", min: "0", max: "1", step: "0.02", value: "0.85", style: "--hud-pct: 85%",
    onInput: () => {
      const v = Number(volRange.value);
      volRange.style.setProperty("--hud-pct", `${(v * 100).toFixed(0)}%`);
      if (activeVideoEl) { activeVideoEl.volume = v; activeVideoEl.muted = v <= 0.001; syncMuteIcon(); }
    },
  });
  const volWrap = h("div", { class: "hud-lb-vol" }, btnMute, volRange);
  const transportBar = h("div", { class: "hud-lb-transport" },
    btnPlay, mkBtn("stepBack", "上一帧", ",", () => stepMediaFrame(-1)), mkBtn("stepForward", "下一帧", ".", () => stepMediaFrame(1)),
    scrubWrap, dom.timeReadout, btnSpeed, btnLoopMode, volWrap,
  );
  setVis(transportBar, false);

  const filmThumbs = [];
  const filmstripEl = showFilmstrip && items.length > 1
    ? h("div", { class: "hud-lb-filmstrip hud-scroll" }, items.map((it, idx) => {
      const k = detectMediaKind(it), thumbSrc = it.thumbSrc || it.poster || (k.kind !== "video" && typeof it.src === "string" ? it.src : "");
      const btn = h("button", {
        type: "button", class: "hud-lb-film-item", title: it.title || `第 ${idx + 1} 项`,
        onClick: (e) => { e.stopPropagation(); btn.blur(); if (idx !== activeIdx) goTo(idx, idx > activeIdx ? 1 : -1); },
      },
        thumbSrc ? mkImg("", { src: thumbSrc }) : h("span", { class: "hud-lb-film-swatch", style: { background: it.placeholderColor || "var(--hud-bg-2)" } }),
        (k.kind === "video" || k.kind === "animated") && (k.kind === "video"
          ? h("span", { class: "hud-lb-film-tag" }, createIcon("play", 8))
          : el("span", "hud-lb-film-tag", k.format.toUpperCase())),
      );
      filmThumbs.push(btn);
      return btn;
    }))
    : null;

  const bottomDock = h("div", { class: "hud-lb-bottom" }, transportBar, filmstripEl);
  const infoDrawer = h("aside", { class: "hud-lb-info" },
    h("div", { class: "hud-lb-info-head" }, el("span", "hud-lb-info-title", "媒体属性"), mkBtn("close", "收起属性面板", "I", () => toggleInfo(false))),
    dom.infoBody,
    el("div", "hud-lb-info-foot", "滚轮缩放 · 拖曳平移 · 下滑关闭 · ,/. 逐帧 · B 棋盘格"),
  );
  const root = h("div", {
    class: `hud-lightbox bg-${backdropMode}${infoOpen ? " info-open" : ""}`,
    tabIndex: -1, role: "dialog", "aria-modal": "true", "aria-label": "媒体查看器",
  }, dom.scrim, stage, topBar, bottomDock, infoDrawer, btnPrev, btnNext);

  // Geometry, FLIP & UI helpers
  const resolveSourceEl = (idx) => (getSourceEl ? getSourceEl(idx, items[idx]) : (idx === initIndex ? sourceEl : null));
  const getRectOffsetFromStage = (rect) => {
    const sr = stage.getBoundingClientRect();
    return { dx: rect.left + rect.width * 0.5 - (sr.left + sr.width * 0.5), dy: rect.top + rect.height * 0.5 - (sr.top + sr.height * 0.5) };
  };
  const getScaledContentSize = (z) => {
    const swapped = isQuarterTurn(rotateDeg);
    return { cw: (swapped ? fitRect.h : fitRect.w) * z, ch: (swapped ? fitRect.w : fitRect.h) * z };
  };
  const showPill = (text) => {
    patchText(dom.pill, text); dom.pill.classList.add("is-show");
    if (pillTimer) clearTimeout(pillTimer);
    pillTimer = setTimeout(() => { dom.pill.classList.remove("is-show"); pillTimer = 0; }, 1150);
  };
  const scheduleCloseTimer = (fn, ms) => { const id = setTimeout(fn, ms); closeTimers.push(id); return id; };
  const releaseSourceGhost = () => { if (activeSourceGhost) { activeSourceGhost.classList.remove("hud-media-source-ghost"); activeSourceGhost = null; } };
  const beginLandingDissolve = () => {
    if (closeLandingStarted || closed) return;
    closeLandingStarted = true; releaseSourceGhost(); root.classList.add("is-landing");
    scheduleCloseTimer(finalizeClose, 95);
  };
  const showSlotError = (msg) => { dom.progressBar.classList.remove("is-active"); dom.mediaSlot.append(el("div", "hud-lb-error", msg)); };

  // Transform springs (velocity-preserving 2nd-order springs from hud-kit.js)
  const applyTransform = () => {
    const px = panXSpring.get(), py = panYSpring.get() + dismissDragY, z = zoomSpring.get();
    const dismissScale = dismissDragY > 0 ? clamp(1 - dismissDragY / 1100, 0.78, 1) : 1;
    mediaWrap.style.transform = `translate3d(${px.toFixed(2)}px, ${py.toFixed(2)}px, 0) scale(${(z * dismissScale).toFixed(4)}) rotate(${rotateDeg}deg) scaleX(${flipX ? -1 : 1})`;
    if (closing && !closeLandingStarted && root.classList.contains("is-fly-closing")) {
      if (Math.hypot(px - closeTargetX, py - closeTargetY) < 10 && Math.abs(z - closeTargetScale) < 0.045) beginLandingDissolve();
    }
    patchText(btnZoomReadout, Math.abs(z - 1) < 0.015 ? "Fit" : `${Math.round(z * fitRect.fitScale * 100)}%`);
    stage.classList.toggle("is-zoomed", z > 1.02);
  };
  const panXSpring = createSpring({ value: 0, ...HUD_SPRING_GLIDE, onUpdate: applyTransform });
  const panYSpring = createSpring({ value: 0, ...HUD_SPRING_GLIDE, onUpdate: applyTransform });
  const zoomSpring = createSpring({ value: 1, min: 0.05, max: 20, unit: true, ...HUD_SPRING_GLIDE, onUpdate: applyTransform });
  const setSprings = (x, y, z, springOpts) => {
    if (springOpts === true) { panXSpring.setImmediate(x); panYSpring.setImmediate(y); zoomSpring.setImmediate(z); }
    else { panXSpring.setTarget(x, springOpts); panYSpring.setTarget(y, springOpts); zoomSpring.setTarget(z, springOpts); }
  };
  const measureStage = () => {
    const sr = stage.getBoundingClientRect();
    stageW = sr.width || window.innerWidth; stageH = sr.height || window.innerHeight;
    const botPad = (transportBar.style.display !== "none" ? 56 : 16) + (filmstripEl ? 64 : 10);
    const usableW = Math.max(80, stageW - (items.length > 1 ? 112 : 48) - (infoOpen && stageW > 720 ? 256 : 0));
    fitRect = computeFitRect(mediaNatW, mediaNatH, usableW, Math.max(80, stageH - 62 - botPad), { padding: 8, rotateDeg, maxFitScale: 2.5 });
    patchStyle(mediaWrap, "width", `${fitRect.w.toFixed(2)}px`); patchStyle(mediaWrap, "height", `${fitRect.h.toFixed(2)}px`);
    applyTransform();
  };
  const updateNaturalSize = (w, hPx, forceMeasure = false) => {
    if (!(w > 0 && hPx > 0)) return;
    const changed = mediaNatW !== w || mediaNatH !== hPx;
    mediaNatW = w; mediaNatH = hPx; patchText(dom.resEl, `${mediaNatW} × ${mediaNatH}`);
    if (changed || forceMeasure) measureStage();
  };
  const clampAndSpringPan = (springOpts = HUD_SPRING_SETTLE) => {
    const { cw, ch } = getScaledContentSize(zoomSpring.getTarget());
    const b = clampPanBounds(panXSpring.getTarget(), panYSpring.getTarget(), cw, ch, stageW - 32, stageH - 80);
    panXSpring.setTarget(b.x, springOpts); panYSpring.setTarget(b.y, springOpts);
  };
  const resetViewTransform = (immediate = false) => {
    rotateDeg = 0; flipX = false; btnFlipH.classList.remove("active");
    measureStage(); setSprings(0, 0, 1, immediate ? true : HUD_SPRING_SETTLE);
  };
  const setZoomTo = (nextZoom, cx = stageW * 0.5, cy = stageH * 0.5, springOpts = HUD_SPRING_GLIDE) => {
    const maxZ = Math.max(8, 12 / Math.max(0.1, fitRect.fitScale));
    const res = computeZoomAroundPoint(
      panXSpring.getTarget(), panYSpring.getTarget(), zoomSpring.getTarget(),
      clamp(nextZoom, 0.25, maxZ), cx, cy, stageW * 0.5, stageH * 0.5,
    );
    if (res.zoom <= 1.01) { setSprings(0, 0, res.zoom, springOpts); return; }
    const { cw, ch } = getScaledContentSize(res.zoom);
    const b = clampPanBounds(res.panX, res.panY, cw, ch, stageW - 32, stageH - 80);
    setSprings(b.x, b.y, res.zoom, springOpts);
  };
  const toggleCls = (cls, on, btn) => { root.classList.toggle(cls, on); btn?.classList.toggle("active", on); };
  const stepZoom = (factor) => setZoomTo(zoomSpring.getTarget() * factor, stageW * 0.5, stageH * 0.5, HUD_SPRING_SETTLE);
  const toggleFitActual = (cx = stageW * 0.5, cy = stageH * 0.5) => {
    if (Math.abs(zoomSpring.getTarget() - 1) > 0.04) { setZoomTo(1, cx, cy, HUD_SPRING_SETTLE); showPill("适应窗口"); return; }
    const nativeZoom = 1 / Math.max(0.05, fitRect.fitScale), target = Math.abs(nativeZoom - 1) < 0.12 ? 2 : nativeZoom;
    setZoomTo(target, cx, cy, HUD_SPRING_SETTLE); showPill(target === 2 ? "200% 细节检视" : "100% 原始像素");
  };
  const setRotation = (deg) => { rotateDeg = deg; measureStage(); clampAndSpringPan(HUD_SPRING_SETTLE); showPill(`旋转 ${((rotateDeg % 360) + 360) % 360}°`); };
  const toggleFlipH = () => { flipX = !flipX; btnFlipH.classList.toggle("active", flipX); applyTransform(); showPill(flipX ? "已水平镜像" : "取消镜像"); };
  const togglePixelated = () => { pixelated = !pixelated; toggleCls("is-pixelated", pixelated, btnPixel); showPill(pixelated ? "像素网格：临近采样" : "像素网格：平滑采样"); };
  const applyBackdrop = (mode, announce = false) => {
    if (!BACKDROP_ORDER.includes(mode)) return;
    root.classList.remove(`bg-${backdropMode}`); backdropMode = mode; root.classList.add(`bg-${backdropMode}`);
    btnBackdrop.classList.toggle("active", backdropMode === "checker");
    if (announce) showPill(BACKDROP_LABELS[backdropMode]);
  };
  const cycleBackdrop = () => applyBackdrop(BACKDROP_ORDER[(BACKDROP_ORDER.indexOf(backdropMode) + 1) % BACKDROP_ORDER.length], true);
  const toggleInfo = (force) => { infoOpen = force != null ? Boolean(force) : !infoOpen; toggleCls("info-open", infoOpen, btnInfo); measureStage(); };
  const toggleChrome = () => { chromeHidden = !chromeHidden; toggleCls("chrome-hidden", chromeHidden); showPill(chromeHidden ? "纯粹预览（按 H 恢复控件）" : "已显示控件"); };

  const syncMuteIcon = () => { if (activeVideoEl) setButtonIcon(btnMute, activeVideoEl.muted || activeVideoEl.volume <= 0.001 ? "volumeOff" : "volume", "", 14); };
  const toggleMute = () => { if (activeVideoEl) { activeVideoEl.muted = !activeVideoEl.muted; syncMuteIcon(); } };
  const syncPlayIcon = (isPlaying) => setButtonIcon(btnPlay, isPlaying ? "pause" : "play", "", 14);

  const toggleMediaPlay = () => {
    if (activeVideoEl) {
      if (activeVideoEl.paused) { activeVideoEl.play?.().catch(() => {}); syncPlayIcon(true); }
      else { activeVideoEl.pause(); syncPlayIcon(false); }
    } else if (activeAnimPlayer) {
      const nowPlaying = activeAnimPlayer.togglePlay();
      syncPlayIcon(nowPlaying);
      showPill(nowPlaying ? "继续播放" : `已暂停 · 帧 ${activeAnimPlayer.getState().currentFrame + 1}`);
    }
  };

  const stepMediaFrame = (delta) => {
    if (activeVideoEl) {
      activeVideoEl.pause(); syncPlayIcon(false);
      const fps = Number(items[activeIdx]?.fps) || 30, dur = Number.isFinite(activeVideoEl.duration) ? activeVideoEl.duration : 0;
      const nextT = clamp(activeVideoEl.currentTime + delta / fps, 0, Math.max(0, dur - 0.001));
      activeVideoEl.currentTime = nextT; updateVideoScrubUi();
      showPill(`${delta > 0 ? "+1" : "-1"} 帧 · ${formatMediaTimecode(nextT, fps)}`);
    } else if (activeAnimPlayer) { activeAnimPlayer.stepFrame(delta); syncPlayIcon(false); }
  };

  const cycleSpeed = () => {
    playbackSpeed = PLAYBACK_SPEEDS[(PLAYBACK_SPEEDS.indexOf(playbackSpeed) + 1) % PLAYBACK_SPEEDS.length];
    patchText(btnSpeed, `${playbackSpeed}x`);
    if (activeVideoEl) activeVideoEl.playbackRate = playbackSpeed;
    if (activeAnimPlayer) activeAnimPlayer.setSpeed(playbackSpeed);
    showPill(`播放倍速 ${playbackSpeed}x`);
  };

  const cycleLoopMode = () => {
    if (activeAnimPlayer) {
      animPlayMode = ANIM_MODES[(ANIM_MODES.indexOf(animPlayMode) + 1) % ANIM_MODES.length];
      activeAnimPlayer.setMode(animPlayMode);
      setButtonIcon(btnLoopMode, animPlayMode === "pingpong" ? "pingpong" : "loop", "", 14);
      btnLoopMode.classList.toggle("active", animPlayMode !== "once");
      showPill(ANIM_MODE_LABELS[animPlayMode]);
      return;
    }
    loopEnabled = !loopEnabled;
    if (activeVideoEl) activeVideoEl.loop = loopEnabled;
    btnLoopMode.classList.toggle("active", loopEnabled);
    showPill(loopEnabled ? "循环播放 开" : "循环播放 关");
  };

  const exportCurrentFrame = () => {
    const item = items[activeIdx], baseName = (item?.title || "media").replace(/[^\w\u4e00-\u9fa5-]+/g, "_");
    if (activeAnimPlayer) {
      const url = activeAnimPlayer.capturePngDataUrl();
      if (url) {
        const frameNum = activeAnimPlayer.getState().currentFrame + 1;
        triggerDownload(url, `${baseName}_f${frameNum}.png`); showPill(`已保存第 ${frameNum} 帧 PNG`); return;
      }
    }
    if (activeVideoEl && activeVideoEl.videoWidth > 0) {
      try {
        const c = Object.assign(document.createElement("canvas"), { width: activeVideoEl.videoWidth, height: activeVideoEl.videoHeight });
        c.getContext("2d").drawImage(activeVideoEl, 0, 0);
        triggerDownload(c.toDataURL("image/png"), `${baseName}_frame.png`); showPill("已截取当前视频帧 PNG"); return;
      } catch { showPill("跨域视频不支持直接截帧"); return; }
    }
    const rawHref = activeResolvedUrl || (typeof item?.fullSrc === "string" ? item.fullSrc : (typeof item?.src === "string" ? item.src : ""));
    if (rawHref) { triggerDownload(rawHref, baseName); showPill("已触发媒体下载"); }
  };

  const renderInfoPanel = (item, extra = {}) => {
    const info = detectMediaKind(item);
    const rows = [
      ["名称", item.title || "未命名"],
      ["格式", (extra.format || info.format || "unknown").toUpperCase()],
      ["类别", extra.kindLabel || (info.kind === "video" ? "视频" : info.kind === "animated" ? "动图序列" : "静态图像")],
      ["分辨率", `${mediaNatW} × ${mediaNatH}`],
      ["宽高比", (mediaNatW / Math.max(1, mediaNatH)).toFixed(2)],
      ...(extra.frames ? [["帧数", `${extra.frames} 帧`]] : []),
      ...(extra.frameMs ? [["帧间隔", `${extra.frameMs} ms`]] : []),
      ...(extra.duration ? [["时长", extra.duration]] : []),
      ...(item.fps ? [["帧率", `${item.fps} fps`]] : []),
      ...(item.meta && typeof item.meta === "object" ? Object.entries(item.meta).map(([k, v]) => [k, String(v)]) : []),
    ];
    recyclePool(dom.infoBody, rows.length, () => {
      const kEl = el("span", "hud-lb-info-k"), vEl = el("span", "hud-lb-info-v hud-selectable");
      return { el: h("div", { class: "hud-lb-info-row" }, kEl, vEl), kEl, vEl };
    }, (entry, i) => { patchText(entry.kEl, rows[i][0]); patchText(entry.vEl, rows[i][1]); });
  };

  const setScrubPct = (pct) => { const s = `${pct.toFixed(2)}%`; patchStyle(dom.scrubFill, "width", s); patchStyle(dom.scrubThumb, "left", s); };
  const updateVideoScrubUi = () => {
    if (!activeVideoEl) return;
    const fps = Number(items[activeIdx]?.fps) || 30, cur = activeVideoEl.currentTime || 0;
    const dur = Number.isFinite(activeVideoEl.duration) && activeVideoEl.duration > 0 ? activeVideoEl.duration : 0;
    setScrubPct(dur > 0 ? clamp((cur / dur) * 100, 0, 100) : 0);
    if (dur > 0 && activeVideoEl.buffered?.length) {
      patchStyle(dom.scrubBuf, "width", `${clamp((activeVideoEl.buffered.end(activeVideoEl.buffered.length - 1) / dur) * 100, 0, 100).toFixed(2)}%`);
    }
    patchText(dom.timeReadout, dur > 0 ? `${formatMediaTimecode(cur, fps)} / ${formatMediaTimecode(dur, fps)}` : formatMediaTimecode(cur, fps));
  };
  const startVideoLoop = () => {
    if (videoRafId) cancelAnimationFrame(videoRafId);
    const tick = () => { videoRafId = 0; if (closed || !activeVideoEl) return; updateVideoScrubUi(); if (!activeVideoEl.paused) videoRafId = requestAnimationFrame(tick); };
    videoRafId = requestAnimationFrame(tick);
  };
  const showTransportBar = (isVideo) => {
    setVis(transportBar, true); setVis(volWrap, isVideo);
    setButtonIcon(btnLoopMode, "loop", "", 14); btnLoopMode.classList.toggle("active", loopEnabled);
    patchText(btnSpeed, `${playbackSpeed}x`); if (isVideo) syncMuteIcon(); measureStage();
  };

  // Interactive scrub bar (shared by Video & Animated Image frames)
  let scrubbing = false, wasPlayingBeforeScrub = false;
  const applyScrubClientX = (clientX) => {
    const r = scrubWrap.getBoundingClientRect(), p = clamp((clientX - r.left) / Math.max(1, r.width), 0, 1);
    if (activeVideoEl && Number.isFinite(activeVideoEl.duration) && activeVideoEl.duration > 0) {
      activeVideoEl.currentTime = p * activeVideoEl.duration; updateVideoScrubUi();
    } else if (activeAnimPlayer) {
      const st = activeAnimPlayer.getState();
      if (st.frameCount > 1) activeAnimPlayer.seekFrame(Math.round(p * (st.frameCount - 1)));
    }
  };
  scrubWrap.addEventListener("pointerdown", (e) => {
    e.stopPropagation(); e.preventDefault(); scrubbing = true; scrubWrap.setPointerCapture?.(e.pointerId); beginInteraction("scrub");
    if (activeVideoEl) { wasPlayingBeforeScrub = !activeVideoEl.paused; activeVideoEl.pause(); }
    else if (activeAnimPlayer) { wasPlayingBeforeScrub = activeAnimPlayer.isPlaying(); activeAnimPlayer.pause(); }
    applyScrubClientX(e.clientX);
  });
  scrubWrap.addEventListener("pointermove", (e) => { if (scrubbing) applyScrubClientX(e.clientX); });
  const endScrub = (e) => {
    if (!scrubbing) return;
    scrubbing = false; scrubWrap.releasePointerCapture?.(e.pointerId); endInteraction();
    if (!wasPlayingBeforeScrub) return;
    if (activeVideoEl) { activeVideoEl.play?.().catch(() => {}); startVideoLoop(); syncPlayIcon(true); }
    else if (activeAnimPlayer) { activeAnimPlayer.play(); syncPlayIcon(true); }
  };
  scrubWrap.addEventListener("pointerup", endScrub); scrubWrap.addEventListener("pointercancel", endScrub);

  const cleanupActiveMedia = () => {
    if (videoRafId) { cancelAnimationFrame(videoRafId); videoRafId = 0; }
    if (activeAnimPlayer) { activeAnimPlayer.destroy(); activeAnimPlayer = null; }
    if (activeVideoEl) { detachVideo(activeVideoEl); activeVideoEl = null; }
    activeResolvedUrl = ""; dom.mediaSlot.textContent = "";
    setVis(transportBar, false); dom.progressBar.classList.remove("is-active");
  };
  const setSourceGhost = (idx) => {
    releaseSourceGhost();
    const target = resolveSourceEl(idx);
    if (target?.isConnected) { target.classList.add("hud-media-source-ghost"); activeSourceGhost = target; }
  };

  const loadItem = async (idx, { isInitial = false, slideDir = 0 } = {}) => {
    const gen = ++loadGen;
    cleanupActiveMedia();

    const item = items[idx], info = detectMediaKind(item);
    patchText(dom.countBadge, `${idx + 1} / ${items.length}`);
    patchText(dom.kindBadge, info.kind === "video" || info.kind === "animated"
      ? info.format.toUpperCase() : (info.format !== "unknown" ? info.format.toUpperCase() : "IMG"));
    dom.kindBadge.className = `hud-lb-format-pill kind-${info.kind}`;
    patchText(dom.titleEl, item.title || `媒体 #${idx + 1}`);
    dom.titleEl.title = item.title || "";
    mediaNatW = Number(item.width) || (item.aspect ? Math.round(720 * item.aspect) : 960);
    mediaNatH = Number(item.height) || 720;
    patchText(dom.resEl, item.width && item.height ? `${item.width} × ${item.height}` : "");

    if (filmThumbs.length) {
      filmThumbs.forEach((b, i) => b.classList.toggle("active", i === idx));
      filmThumbs[idx]?.scrollIntoView?.({ block: "nearest", inline: "center", behavior: isInitial ? "auto" : "smooth" });
    }
    if (btnPrev) btnPrev.disabled = items.length <= 1;
    if (btnNext) btnNext.disabled = items.length <= 1;

    setSourceGhost(idx); resetViewTransform(true); renderInfoPanel(item);
    if (slideDir !== 0 && !prefersReducedMotion()) { panXSpring.setImmediate(slideDir * 42); panXSpring.setTarget(0, HUD_SPRING_SETTLE); }

    dom.progressBar.classList.add("is-active");
    const thumbUrl = item.thumbSrc || item.poster || "";
    const previewImg = thumbUrl && info.kind !== "video" ? mkImg("hud-lb-preview-img", { src: thumbUrl }) : null;
    if (previewImg) dom.mediaSlot.append(previewImg);

    // Shared-element FLIP spring open on initial reveal
    if (isInitial && !prefersReducedMotion()) {
      const originRect = getVisibleRect(resolveSourceEl(idx));
      if (originRect) {
        const { dx, dy } = getRectOffsetFromStage(originRect);
        setSprings(dx, dy, clamp(Math.min(originRect.width / Math.max(1, fitRect.w), originRect.height / Math.max(1, fitRect.h)), 0.08, 1.5), true);
      } else zoomSpring.setImmediate(0.93);
      requestAnimationFrame(() => { if (!closed && !closing) { root.classList.add("is-open"); setSprings(0, 0, 1, HUD_SPRING_SETTLE); } });
    } else if (isInitial) root.classList.add("is-open");

    let resolvedUrl = "";
    try { resolvedUrl = await resolveMediaSrc(item.fullSrc || item.src); }
    catch { if (gen === loadGen) showSlotError("无法加载该媒体资源"); return; }
    if (gen !== loadGen || closed) return;
    activeResolvedUrl = resolvedUrl || "";

    // Video branch
    if (info.kind === "video") {
      const video = Object.assign(
        h("video", { class: "hud-lb-video", poster: item.poster || item.thumbSrc || null }),
        { playsInline: true, loop: loopEnabled, volume: Number(volRange.value), playbackRate: playbackSpeed, src: resolvedUrl },
      );
      activeVideoEl = video; dom.mediaSlot.append(video); showTransportBar(true);
      video.addEventListener("loadedmetadata", () => {
        if (gen !== loadGen) return;
        updateNaturalSize(video.videoWidth, video.videoHeight, true);
        renderInfoPanel(item, { duration: Number.isFinite(video.duration) ? formatMediaTimecode(video.duration, item.fps || 30) : "流媒体", kindLabel: "视频" });
        updateVideoScrubUi();
      }, { once: true });
      video.addEventListener("loadeddata", () => {
        if (gen !== loadGen) return;
        dom.progressBar.classList.remove("is-active"); video.classList.add("is-ready");
        if (!autoplay) { syncPlayIcon(false); return; }
        const onStarted = () => { if (gen === loadGen) { syncPlayIcon(true); startVideoLoop(); } };
        video.play().then(onStarted).catch(() => { video.muted = true; syncMuteIcon(); video.play().then(onStarted).catch(() => syncPlayIcon(false)); });
      }, { once: true });
      video.addEventListener("play", () => { syncPlayIcon(true); startVideoLoop(); });
      video.addEventListener("pause", () => syncPlayIcon(false));
      video.addEventListener("ended", () => { if (!loopEnabled) syncPlayIcon(false); });
      video.addEventListener("error", () => { if (gen === loadGen) showSlotError("视频格式不受当前浏览器支持或加载失败"); }, { once: true });
      return;
    }

    // Image & WebCodecs Animated Image (GIF, APNG, Animated WebP) branch
    const fullImg = mkImg("hud-lb-full-img", { alt: item.title || "" });
    dom.mediaSlot.append(fullImg);
    fullImg.addEventListener("load", async () => {
      if (typeof fullImg.decode === "function") { try { await fullImg.decode(); } catch {} }
      if (gen !== loadGen || closed) return;
      dom.progressBar.classList.remove("is-active");
      updateNaturalSize(fullImg.naturalWidth, fullImg.naturalHeight);
      fullImg.classList.add("is-ready");
      if (previewImg) setTimeout(() => { if (gen === loadGen) previewImg.classList.add("is-retired"); }, 230);
      renderInfoPanel(item);
    }, { once: true });
    fullImg.addEventListener("error", () => { if (gen === loadGen) showSlotError("图片加载失败"); }, { once: true });
    fullImg.src = resolvedUrl;

    if (info.kind === "animated" || info.maybeAnimated) {
      const animCanvas = el("canvas", "hud-lb-anim-canvas");
      activeAnimPlayer = createAnimatedFramePlayer({
        src: resolvedUrl, mime: info.mime, canvas: animCanvas, autoplay, loop: loopEnabled,
        onReady(meta) {
          if (gen !== loadGen || closed) return;
          updateNaturalSize(meta.width || mediaNatW, meta.height || mediaNatH);
          patchText(dom.kindBadge, `${meta.format.toUpperCase()} · ${meta.frameCount}F`);
          dom.kindBadge.className = "hud-lb-format-pill kind-animated";
          dom.mediaSlot.append(animCanvas);
          requestAnimationFrame(() => animCanvas.classList.add("is-ready"));
          fullImg.classList.add("is-superseded");
          patchStyle(dom.scrubBuf, "width", "100%");
          animPlayMode = loopEnabled ? "loop" : "once";
          activeAnimPlayer.setSpeed(playbackSpeed); syncPlayIcon(autoplay); showTransportBar(false);
          renderInfoPanel(item, { format: meta.format, kindLabel: "逐帧动图 (WebCodecs)", frames: meta.frameCount, frameMs: meta.durationMs });
        },
        onFrame(frameIdx, total, durMs) {
          if (gen !== loadGen || closed) return;
          setScrubPct(total > 1 ? (frameIdx / (total - 1)) * 100 : 0);
          patchText(dom.timeReadout, `帧 ${String(frameIdx + 1).padStart(2, "0")} / ${total} · ${durMs}ms`);
        },
        onFallback(reason, sniff) {
          if (gen !== loadGen || closed || !sniff?.animated) return;
          patchText(dom.kindBadge, `${sniff.format.toUpperCase()} · ANIM`);
          dom.kindBadge.className = "hud-lb-format-pill kind-animated";
          renderInfoPanel(item, { format: sniff.format, kindLabel: reason === "cors" ? "动图（跨域原生播放）" : "动图（原生播放）", frames: sniff.frames || undefined });
        },
      });
    }
  };

  const navigate = (delta) => { if (items.length > 1) goTo((activeIdx + delta + items.length) % items.length, delta > 0 ? 1 : -1); };
  const goTo = (idx, slideDir = 0) => {
    const clamped = clamp(Math.floor(idx), 0, items.length - 1);
    if (clamped === activeIdx) return;
    activeIdx = clamped; loadItem(activeIdx, { isInitial: false, slideDir }); onIndexChange?.(activeIdx, items[activeIdx]);
  };

  // Pointer interactions: wheel zoom-to-cursor, pan drag, drag-down-to-dismiss, double-click zoom
  stage.addEventListener("wheel", (e) => {
    if (e.target.closest(".hud-lb-info-body, .hud-lb-filmstrip")) return;
    e.preventDefault();
    const factor = e.ctrlKey ? Math.exp(-e.deltaY * 0.01) : (e.deltaY < 0 ? 1.18 : 1 / 1.18);
    setZoomTo(zoomSpring.getTarget() * factor, e.clientX, e.clientY, HUD_SPRING_GLIDE);
  }, { passive: false });

  const drag = { mode: "", sx: 0, sy: 0, px: 0, py: 0, ly: 0, ts: 0, vy: 0, moved: 0 };
  stage.addEventListener("pointerdown", (e) => {
    if (e.button !== 0 || e.target.closest("button, input, .hud-lb-scrub")) return;
    Object.assign(drag, {
      mode: zoomSpring.get() > 1.02 ? "pan" : "dismiss",
      sx: e.clientX, sy: e.clientY, ly: e.clientY, ts: nowMs(), vy: 0, moved: 0, px: panXSpring.get(), py: panYSpring.get(),
    });
    stage.setPointerCapture?.(e.pointerId); stage.classList.add("is-dragging"); beginInteraction("drag");
  });
  stage.addEventListener("pointermove", (e) => {
    if (!drag.mode) return;
    const dx = e.clientX - drag.sx, dy = e.clientY - drag.sy, now = nowMs();
    drag.moved = Math.hypot(dx, dy);
    drag.vy = (e.clientY - drag.ly) / (Math.max(1, now - drag.ts) / 1000);
    drag.ly = e.clientY; drag.ts = now;
    if (drag.mode === "pan") {
      const { cw, ch } = getScaledContentSize(zoomSpring.get());
      const b = clampPanBounds(0, 0, cw, ch, stageW - 32, stageH - 80);
      panXSpring.jump(applyRubberBand(drag.px + dx, -b.maxX, b.maxX), now);
      panYSpring.jump(applyRubberBand(drag.py + dy, -b.maxY, b.maxY), now);
    } else {
      dismissDragY = dy > 0 ? dy : dy * 0.25;
      panXSpring.jump(dx * 0.32, now);
      patchStyle(dom.scrim, "opacity", String(clamp(1 - Math.max(0, dismissDragY) / 420, 0.22, 1)));
      applyTransform();
    }
  });
  const endStageDrag = (e) => {
    if (!drag.mode) return;
    const mode = drag.mode; drag.mode = "";
    stage.releasePointerCapture?.(e.pointerId); stage.classList.remove("is-dragging"); endInteraction();
    if (drag.moved < 4 && (e.target === stage || e.target === dom.scrim)) { close(); return; }
    if (mode === "pan") { clampAndSpringPan(HUD_SPRING_SETTLE); return; }
    if (dismissDragY > 110 || (dismissDragY > 36 && drag.vy > 620)) {
      panYSpring.jump(panYSpring.get() + dismissDragY); dismissDragY = 0; close({ releaseVelY: drag.vy });
    } else {
      const carryY = dismissDragY; dismissDragY = 0; patchStyle(dom.scrim, "opacity", "");
      panYSpring.jump(panYSpring.get() + carryY);
      panXSpring.setTarget(0, HUD_SPRING_SETTLE);
      panYSpring.setTarget(0, { ...HUD_SPRING_SETTLE, velocity: drag.vy * 0.35 });
    }
  };
  stage.addEventListener("pointerup", endStageDrag);
  stage.addEventListener("pointercancel", endStageDrag);
  stage.addEventListener("dblclick", (e) => {
    if (!e.target.closest("button, input, .hud-lb-scrub")) { e.stopPropagation(); toggleFitActual(e.clientX, e.clientY); }
  });

  // Capture-phase keyboard handler isolation so underlying workbench hotkeys never conflict
  const keyActions = {
    escape: () => close(), arrowleft: () => navigate(-1), arrowright: () => navigate(1),
    " ": () => { if (activeVideoEl || activeAnimPlayer) toggleMediaPlay(); },
    ",": () => stepMediaFrame(-1), ".": () => stepMediaFrame(1),
    "+": () => stepZoom(1.28), "=": () => stepZoom(1.28), "-": () => stepZoom(1 / 1.28), _: () => stepZoom(1 / 1.28),
    0: () => { setZoomTo(1, stageW * 0.5, stageH * 0.5, HUD_SPRING_SETTLE); showPill("适应窗口"); },
    1: () => { setZoomTo(1 / Math.max(0.05, fitRect.fitScale), stageW * 0.5, stageH * 0.5, HUD_SPRING_SETTLE); showPill("100% 原始像素"); },
    r: (e) => setRotation(rotateDeg + (e.shiftKey ? -90 : 90)),
    f: () => toggleFlipH(), b: () => cycleBackdrop(), p: () => togglePixelated(),
    i: () => toggleInfo(), h: () => toggleChrome(), m: () => toggleMute(), l: () => cycleLoopMode(), s: () => exportCurrentFrame(),
  };
  const onKeyDown = (e) => {
    if (closed || closing || isEditableElement(e.target)) return;
    const action = keyActions[e.key.toLowerCase()];
    if (!action) return;
    e.preventDefault(); e.stopPropagation(); action(e);
  };
  window.addEventListener("keydown", onKeyDown, true);

  // Shared singleton ResizeObserver via hud-core.js
  const unobserveStage = observeResize(stage, (cr) => {
    if (closed || !cr.width || !cr.height) return;
    if (Math.abs(cr.width - stageW) < 0.5 && Math.abs(cr.height - stageH) < 0.5) return;
    measureStage(); clampAndSpringPan(HUD_SPRING_QUICK);
  });

  const finalizeClose = () => {
    if (closed) return;
    closed = true;
    for (const id of closeTimers) clearTimeout(id);
    closeTimers.length = 0;
    hideAllTooltips(); cleanupActiveMedia(); panXSpring.stop(); panYSpring.stop(); zoomSpring.stop();
    if (pillTimer) { clearTimeout(pillTimer); pillTimer = 0; }
    releaseSourceGhost(); window.removeEventListener("keydown", onKeyDown, true); unobserveStage(); root.remove();
    if (_activeViewer === api) _activeViewer = null;
    try { previouslyFocusedEl?.focus?.({ preventScroll: true }); } catch {}
    onClose?.(activeIdx, items[activeIdx]);
  };

  const close = (closeOpts = {}) => {
    if (closed || closing) return;
    closing = true; hideAllTooltips();
    if (activeVideoEl) { try { activeVideoEl.pause(); } catch {} }
    if (activeAnimPlayer) activeAnimPlayer.pause();
    if (closeOpts.immediate || prefersReducedMotion()) { finalizeClose(); return; }

    const destRect = getVisibleRect(resolveSourceEl(activeIdx));
    root.classList.add("is-closing");
    patchStyle(dom.scrim, "opacity", "");

    if (destRect) {
      const { dx: tx, dy: ty } = getRectOffsetFromStage(destRect);
      const ts = clamp(Math.max(destRect.width / Math.max(1, fitRect.w), destRect.height / Math.max(1, fitRect.h)), 0.05, 1.5);
      // Clip aspect-ratio overhang cleanly to match cropped grid thumbnails on landing
      const excessW = Math.max(0, (fitRect.w * ts - destRect.width) / (2 * ts));
      const excessH = Math.max(0, (fitRect.h * ts - destRect.height) / (2 * ts));
      if (excessW > 0.5 || excessH > 0.5) {
        mediaWrap.style.transition = "clip-path 230ms var(--hud-ease-out), box-shadow 210ms var(--hud-ease-out), opacity 85ms ease-out";
        mediaWrap.style.clipPath = "inset(0px 0px 0px 0px round 6px)";
        void mediaWrap.offsetWidth;
        mediaWrap.style.clipPath = `inset(${excessH.toFixed(1)}px ${excessW.toFixed(1)}px round ${(6 / ts).toFixed(1)}px)`;
      }
      closeTargetX = tx; closeTargetY = ty; closeTargetScale = ts;
      root.classList.add("is-fly-closing"); rotateDeg = 0; flipX = false;
      const closeSpring = { duration: 0.25, bounce: 0 };
      panXSpring.setTarget(tx, closeSpring);
      panYSpring.setTarget(ty, { ...closeSpring, velocity: (closeOpts.releaseVelY || 0) * 0.25 });
      zoomSpring.setTarget(ts, closeSpring);
      // Smoothly restore source thumbnail border/content before landing dissolve + safety net
      scheduleCloseTimer(releaseSourceGhost, 130);
      scheduleCloseTimer(beginLandingDissolve, 225);
    } else {
      releaseSourceGhost(); dismissAnimated(root, 170); scheduleCloseTimer(finalizeClose, 185);
    }
  };

  document.body.append(root);
  try { root.focus({ preventScroll: true }); } catch {}
  measureStage(); loadItem(activeIdx, { isInitial: true });

  const api = {
    el: root, goTo, next: () => navigate(1), prev: () => navigate(-1),
    setBackdrop: (mode) => applyBackdrop(mode, false),
    setZoom: (z) => setZoomTo(z, stageW * 0.5, stageH * 0.5, HUD_SPRING_SETTLE),
    toggleInfo, getIndex: () => activeIdx, close,
  };
  return (_activeViewer = api);
}

/** Attaches 1-line click-to-expand Lightbox support to any container of images/videos. */
export function attachMediaViewer(containerEl, opts = {}) {
  if (!containerEl) return { destroy() {} };
  const { selector = "[data-hud-media], img[data-src], img.hud-media-img", viewerOpts = {} } = opts;
  const onClick = (e) => {
    const target = e.target.closest(selector);
    if (!target || !containerEl.contains(target)) return;
    const nodes = Array.from(containerEl.querySelectorAll(selector)), idx = nodes.indexOf(target);
    if (idx < 0) return;
    const items = nodes.map((n, i) => ({
      id: n.dataset.id || i,
      src: n.dataset.fullSrc || n.dataset.src || n.currentSrc || n.getAttribute("src") || "",
      thumbSrc: n.dataset.thumbSrc || n.currentSrc || n.getAttribute("src") || "",
      title: n.dataset.title || n.getAttribute("alt") || `媒体 #${i + 1}`,
      type: n.dataset.mediaType || "",
      width: Number(n.dataset.width || n.naturalWidth) || undefined,
      height: Number(n.dataset.height || n.naturalHeight) || undefined,
    }));
    openMediaViewer({ ...viewerOpts, items, index: idx, sourceEl: target, getSourceEl: (i) => nodes[i] || null });
  };
  containerEl.addEventListener("click", onClick);
  return { destroy: () => containerEl.removeEventListener("click", onClick) };
}

/* ==========================================================================
 * v3.2 Embeddable Studio Media Player (Chapters, A-B Loop, Tracks, Markers, Safe Frame)
 * ========================================================================== */

/** Embeddable inline video/audio/monitor player with chapters, A-B loop, frame step, tracks & annotations. */
export function createMediaPlayer(opts = {}) {
  const {
    src = "", poster = "", title = "", duration: initDuration = 30, fps = 30,
    chapters = [], markers: initMarkers = [], subtitles = [], audioTracks = [],
    safeArea = false, onTimeUpdate = null, onMarkerAdd = null, onExpand = null,
    onTrackChange = null, renderStage = null,
  } = opts;

  let curTime = 0, duration = Math.max(0.1, Number(initDuration) || 30), playing = false;
  let speed = 1, muted = false, volume = 0.85, showSafe = Boolean(safeArea);
  let loopA = null, loopB = null, loopAB = false;
  let activeSub = subtitles[0]?.id ?? "off", activeAud = audioTracks[0]?.id ?? "default";
  let markers = initMarkers.map((m, i) => ({ id: m.id || `m-${i}`, time: Number(m.time) || 0, label: m.label || "批注", color: m.color || "" }));
  let rafId = 0, lastTick = 0, seeking = false;

  const videoEl = src ? h("video", {
    class: "hud-mp-video", src, poster: poster || undefined, playsInline: true, preload: "metadata",
  }) : null;
  const fallbackCanvas = !src ? h("canvas", { class: "hud-mp-canvas" }) : null;
  const safeEl = h("div", { class: `hud-mp-safe${showSafe ? " visible" : ""}` }, el("div", "hud-mp-safe-title"));
  const subOverlay = el("div", "hud-mp-sub-overlay");
  const bigPlay = h("button", { type: "button", class: "hud-mp-bigplay", "aria-label": "播放/暂停" }, createIcon("play", 18));
  const stage = h("div", {
    class: "hud-mp-stage",
    onClick: () => togglePlay(),
  }, videoEl, fallbackCanvas, safeEl, subOverlay, bigPlay);

  const playBtn = h("button", { type: "button", class: "hud-btn xs ghost icon-only", title: "播放/暂停 (Space)", onClick: () => togglePlay() }, createIcon("play", 13));
  const prevFBtn = h("button", { type: "button", class: "hud-btn xs ghost icon-only", title: "上一帧 (,)", onClick: () => stepFrame(-1) }, createIcon("stepBack", 12));
  const nextFBtn = h("button", { type: "button", class: "hud-btn xs ghost icon-only", title: "下一帧 (.)", onClick: () => stepFrame(1) }, createIcon("stepForward", 12));
  const timeEl = el("span", "hud-mp-time hud-mono", `${formatMediaTimecode(0)} / ${formatMediaTimecode(duration)}`);

  const abLoopFill = el("div", "hud-mp-ab-range");
  const scrubFill = el("div", "hud-mp-scrub-fill");
  const scrubThumb = el("div", "hud-mp-scrub-thumb");
  const chapLayer = el("div", "hud-mp-chapters");
  const markLayer = el("div", "hud-mp-markers");
  const hoverTip = el("div", "hud-mp-tip");
  const scrubTrack = h("div", { class: "hud-mp-scrub-track" }, abLoopFill, scrubFill, chapLayer, markLayer, scrubThumb);
  const scrubWrap = h("div", { class: "hud-mp-scrub" }, scrubTrack, hoverTip);

  const btnA = h("button", { type: "button", class: "hud-btn xs ghost", title: "标记 A-B 循环起点 (I)", onClick: () => { loopA = curTime; if (loopB != null && loopB <= loopA) loopB = null; if (loopB != null) loopAB = true; syncAll(); } }, "A");
  const btnB = h("button", { type: "button", class: "hud-btn xs ghost", title: "标记 A-B 循环终点 (O)", onClick: () => { loopB = curTime; if (loopA == null || loopA >= loopB) loopA = 0; loopAB = true; syncAll(); } }, "B");
  const btnAB = h("button", {
    type: "button", class: "hud-btn xs ghost icon-only", title: "开关 A-B 区间循环（双击清除）",
    onClick: () => { if (loopA == null || loopB == null) { loopA = curTime; loopB = Math.min(duration, curTime + Math.max(2, duration * 0.2)); loopAB = true; } else loopAB = !loopAB; syncAll(); },
    onDblclick: () => { loopA = loopB = null; loopAB = false; syncAll(); },
  }, createIcon("loop", 12));

  const addMarkBtn = h("button", {
    type: "button", class: "hud-btn xs ghost icon-only", title: "在当前时间点打批注标记 (M)",
    onClick: () => {
      const m = { id: `m-${Date.now()}`, time: Number(curTime.toFixed(2)), label: `批注 @ ${formatMediaTimecode(curTime)}` };
      markers.push(m); renderTrackMarkers(); onMarkerAdd?.(m, markers.slice());
    },
  }, createIcon("pin", 12));

  const speedBtn = h("button", {
    type: "button", class: "hud-btn xs ghost hud-mp-speed", title: "播放倍速",
    onClick: () => {
      const speeds = [0.25, 0.5, 1, 1.25, 1.5, 2];
      speed = speeds[(speeds.indexOf(speed) + 1) % speeds.length];
      if (videoEl) videoEl.playbackRate = speed;
      patchText(speedBtn, `${speed}x`);
    },
  }, "1x");

  const subBtn = (subtitles.length || audioTracks.length) ? h("button", {
    type: "button", class: "hud-btn xs ghost icon-only", title: "字幕与音轨",
    onClick: () => {
      const optsList = [];
      if (subtitles.length) {
        for (const s of subtitles) optsList.push({ id: s.id, label: `字幕：${s.label}` });
        const idx = subtitles.findIndex((s) => s.id === activeSub);
        activeSub = subtitles[(idx + 1) % subtitles.length].id;
        syncSubtitle();
        onTrackChange?.({ subtitle: activeSub, audio: activeAud });
      }
    },
  }, createIcon("subtitles", 12)) : null;

  const safeBtn = h("button", {
    type: "button", class: `hud-btn xs ghost icon-only${showSafe ? " active" : ""}`, title: "安全框叠加 (Title/Action Safe)",
    onClick: () => { showSafe = !showSafe; safeEl.classList.toggle("visible", showSafe); safeBtn.classList.toggle("active", showSafe); },
  }, createIcon("focus", 12));

  const volBtn = h("button", {
    type: "button", class: "hud-btn xs ghost icon-only", title: "静音",
    onClick: () => { muted = !muted; if (videoEl) videoEl.muted = muted; setButtonIcon(volBtn, muted ? "volumeOff" : "volume", "", 12); },
  }, createIcon("volume", 12));

  const expandBtn = onExpand ? h("button", {
    type: "button", class: "hud-btn xs ghost icon-only", title: "全屏查看",
    onClick: () => onExpand(api),
  }, createIcon("expand", 12)) : null;

  const titleEl = title ? h("div", { class: "hud-mp-head" }, el("span", "hud-truncate", title)) : null;
  const bar = h("div", { class: "hud-mp-bar" },
    h("div", { class: "hud-mp-row" },
      h("div", { class: "hud-mp-grp" }, playBtn, prevFBtn, nextFBtn, timeEl),
      h("div", { class: "hud-mp-grp" }, btnA, btnB, btnAB, addMarkBtn, speedBtn, subBtn, safeBtn, volBtn, expandBtn),
    ),
    scrubWrap,
  );
  const root = h("div", { class: "hud-mp", tabIndex: 0 }, titleEl, stage, bar);

  const findChapterAt = (t) => {
    let hit = null;
    for (const c of chapters) if (c.time <= t) hit = c;
    return hit;
  };

  const syncSubtitle = () => {
    const curSub = subtitles.find((s) => s.id === activeSub);
    if (!curSub || !curSub.cues?.length) { subOverlay.style.display = "none"; return; }
    const cue = curSub.cues.find((c) => curTime >= c.start && curTime <= c.end);
    subOverlay.style.display = cue ? "" : "none";
    if (cue) patchText(subOverlay, cue.text);
  };

  const drawFallback = () => {
    if (!fallbackCanvas) return;
    const rect = stage.getBoundingClientRect();
    const w = Math.max(160, Math.round(rect.width || 320)), hh = Math.max(90, Math.round(rect.height || 180));
    if (fallbackCanvas.width !== w || fallbackCanvas.height !== hh) { fallbackCanvas.width = w; fallbackCanvas.height = hh; }
    const ctx = fallbackCanvas.getContext("2d");
    if (!ctx) return;
    if (renderStage) { renderStage(ctx, w, hh, curTime, duration, playing); return; }
    ctx.fillStyle = "#111622"; ctx.fillRect(0, 0, w, hh);
    const p = curTime / duration;
    // Subtle studio test-signal grid & animated time sweep bar
    ctx.strokeStyle = "rgba(148, 163, 184, 0.14)"; ctx.lineWidth = 1;
    for (let x = 32; x < w; x += 32) { ctx.beginPath(); ctx.moveTo(x + 0.5, 0); ctx.lineTo(x + 0.5, hh); ctx.stroke(); }
    for (let y = 32; y < hh; y += 32) { ctx.beginPath(); ctx.moveTo(0, y + 0.5); ctx.lineTo(w, y + 0.5); ctx.stroke(); }
    ctx.fillStyle = "rgba(56, 189, 248, 0.22)";
    ctx.fillRect(0, hh - 6, w * p, 6);
    ctx.strokeStyle = "rgba(56, 189, 248, 0.85)"; ctx.lineWidth = 2;
    ctx.beginPath();
    for (let x = 0; x < w; x += 3) {
      const ph = (x / w) * 14 + curTime * 5;
      const y = hh * 0.5 + Math.sin(ph) * (hh * 0.18) * Math.cos(ph * 0.27);
      if (x === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
    }
    ctx.stroke();
    ctx.fillStyle = "rgba(241, 245, 249, 0.82)"; ctx.font = "600 12px ui-monospace, monospace";
    const ch = findChapterAt(curTime);
    ctx.fillText(`TC ${formatMediaTimecode(curTime)} · F${Math.floor(curTime * fps)}${ch ? ` · ${ch.label}` : ""}`, 12, 22);
  };

  const renderTrackMarkers = () => {
    chapLayer.replaceChildren();
    for (const c of chapters) {
      const pct = clamp((c.time / duration) * 100, 0, 100);
      chapLayer.append(h("span", { class: "hud-mp-chap-tick", style: { left: `${pct}%` }, title: `${c.label} (${formatMediaTimecode(c.time)})` }));
    }
    markLayer.replaceChildren();
    for (const m of markers) {
      const pct = clamp((m.time / duration) * 100, 0, 100);
      markLayer.append(h("button", {
        type: "button", class: "hud-mp-mark", style: { left: `${pct}%`, background: m.color || undefined },
        title: `${m.label} (${formatMediaTimecode(m.time)})`,
        onClick: (e) => { e.stopPropagation(); seekTo(m.time); },
      }));
    }
  };

  const syncAll = () => {
    const pct = clamp((curTime / duration) * 100, 0, 100);
    scrubFill.style.width = `${pct}%`;
    scrubThumb.style.left = `${pct}%`;
    patchText(timeEl, `${formatMediaTimecode(curTime)} / ${formatMediaTimecode(duration)}`);
    setButtonIcon(playBtn, playing ? "pause" : "play", "", 13);
    bigPlay.style.opacity = playing ? "0" : "";
    btnA.classList.toggle("active", loopA != null);
    btnB.classList.toggle("active", loopB != null);
    btnAB.classList.toggle("active", loopAB && loopA != null && loopB != null);
    if (loopA != null && loopB != null && loopB > loopA) {
      abLoopFill.style.display = "";
      abLoopFill.style.left = `${clamp((loopA / duration) * 100, 0, 100)}%`;
      abLoopFill.style.width = `${clamp(((loopB - loopA) / duration) * 100, 0, 100)}%`;
    } else abLoopFill.style.display = "none";
    syncSubtitle();
    drawFallback();
  };

  const seekTo = (sec) => {
    curTime = clamp(Number(sec) || 0, 0, duration);
    if (videoEl && Number.isFinite(videoEl.duration)) videoEl.currentTime = curTime;
    syncAll();
    onTimeUpdate?.(curTime, duration);
  };
  const stepFrame = (dir) => { pause(); seekTo(curTime + dir / Math.max(1, fps)); };

  const tick = (now) => {
    if (!playing) { rafId = 0; return; }
    if (videoEl) {
      curTime = videoEl.currentTime || 0;
    } else {
      const dt = Math.min(0.1, (now - lastTick) / 1000);
      lastTick = now;
      curTime += dt * speed;
      if (curTime >= duration) curTime = 0;
    }
    if (loopAB && loopA != null && loopB != null && curTime >= loopB) {
      seekTo(loopA);
    } else {
      syncAll();
      onTimeUpdate?.(curTime, duration);
    }
    rafId = requestAnimationFrame(tick);
  };

  const play = () => {
    if (playing) return;
    playing = true; lastTick = nowMs();
    if (videoEl) { videoEl.playbackRate = speed; videoEl.volume = volume; videoEl.muted = muted; videoEl.play?.().catch(() => {}); }
    syncAll();
    if (typeof requestAnimationFrame === "function" && !rafId) rafId = requestAnimationFrame(tick);
  };
  const pause = () => {
    if (!playing) return;
    playing = false;
    if (videoEl) { try { videoEl.pause(); } catch {} }
    if (rafId) { cancelAnimationFrame(rafId); rafId = 0; }
    syncAll();
  };
  const togglePlay = () => (playing ? pause() : play());

  if (videoEl) {
    videoEl.addEventListener("loadedmetadata", () => { if (Number.isFinite(videoEl.duration) && videoEl.duration > 0) { duration = videoEl.duration; renderTrackMarkers(); syncAll(); } });
    videoEl.addEventListener("ended", () => { if (loopAB && loopA != null) { seekTo(loopA); play(); } else pause(); });
  }

  const timeFromPointer = (clientX) => {
    const r = scrubTrack.getBoundingClientRect();
    return clamp((clientX - r.left) / Math.max(1, r.width), 0, 1) * duration;
  };
  scrubWrap.addEventListener("pointermove", (e) => {
    const t = timeFromPointer(e.clientX);
    const ch = findChapterAt(t);
    const r = scrubTrack.getBoundingClientRect();
    hoverTip.style.display = "block";
    hoverTip.style.left = `${clamp(((e.clientX - r.left) / Math.max(1, r.width)) * 100, 8, 92)}%`;
    patchText(hoverTip, ch ? `${formatMediaTimecode(t)} · ${ch.label}` : formatMediaTimecode(t));
    if (seeking) seekTo(t);
  });
  scrubWrap.addEventListener("pointerleave", () => { if (!seeking) hoverTip.style.display = "none"; });
  scrubWrap.addEventListener("pointerdown", (e) => {
    seeking = true; scrubWrap.setPointerCapture?.(e.pointerId);
    seekTo(timeFromPointer(e.clientX));
  });
  scrubWrap.addEventListener("pointerup", () => { seeking = false; hoverTip.style.display = "none"; });

  root.addEventListener("keydown", (e) => {
    if (isEditableElement(e.target)) return;
    if (e.key === " ") { e.preventDefault(); togglePlay(); }
    else if (e.key === ",") { e.preventDefault(); stepFrame(-1); }
    else if (e.key === ".") { e.preventDefault(); stepFrame(1); }
    else if (e.key.toLowerCase() === "i") { loopA = curTime; syncAll(); }
    else if (e.key.toLowerCase() === "o") { loopB = curTime; if (loopA != null && loopB > loopA) loopAB = true; syncAll(); }
  });

  const unRO = observeResize(stage, drawFallback);
  renderTrackMarkers();
  syncAll();

  const api = {
    el: root, stage, video: videoEl,
    play, pause, togglePlay, seek: seekTo, stepFrame,
    setABLoop(a, b, enabled = true) { loopA = a; loopB = b; loopAB = Boolean(enabled && a != null && b != null); syncAll(); },
    addMarker(m) { markers.push({ id: m.id || `m-${Date.now()}`, time: Number(m.time) || curTime, label: m.label || "批注", color: m.color || "" }); renderTrackMarkers(); },
    getMarkers: () => markers.slice(),
    getTime: () => curTime,
    getDuration: () => duration,
    destroy() { pause(); unRO(); detachVideo(videoEl); },
  };
  return api;
}
