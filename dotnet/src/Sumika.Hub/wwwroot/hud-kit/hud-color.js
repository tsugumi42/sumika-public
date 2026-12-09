/* ==========================================================================
 * Viewer HUD Kit v3.0 — Color Space & Interpolation Engine (hud-color.js)
 * Zero dependencies · Pure ES Module (Browser & Node compatible)
 * ========================================================================== */

const clamp01 = (v) => (v < 0 ? 0 : v > 1 ? 1 : v);

export function srgbToLinear(c) {
  return c <= 0.04045 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
}

export function linearToSrgb(c) {
  if (c <= 0) return 0;
  if (c >= 1) return 1;
  return c <= 0.0031308 ? c * 12.92 : 1.055 * Math.pow(c, 1 / 2.4) - 0.055;
}

export function srgbToOklab(r, g, b) {
  const lr = srgbToLinear(clamp01(r));
  const lg = srgbToLinear(clamp01(g));
  const lb = srgbToLinear(clamp01(b));
  const l_ = Math.cbrt(0.4122214708 * lr + 0.5363325363 * lg + 0.0514459929 * lb);
  const m_ = Math.cbrt(0.2119034982 * lr + 0.6806995451 * lg + 0.1073969566 * lb);
  const s_ = Math.cbrt(0.0883024619 * lr + 0.2817188376 * lg + 0.6299787005 * lb);
  return {
    L: 0.2104542553 * l_ + 0.7936177850 * m_ - 0.0040720468 * s_,
    a: 1.9779984951 * l_ - 2.4285922050 * m_ + 0.4505937099 * s_,
    b: 0.0259040371 * l_ + 0.7827717662 * m_ - 0.8086757660 * s_,
  };
}

export function oklabToLinearSrgb(L, a, b) {
  const l_ = L + 0.3963377774 * a + 0.2158037573 * b;
  const m_ = L - 0.1055613458 * a - 0.0638541728 * b;
  const s_ = L - 0.0894841775 * a - 1.2914855480 * b;
  const l = l_ * l_ * l_, m = m_ * m_ * m_, s = s_ * s_ * s_;
  return {
    r: +4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
    g: -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
    b: -0.0041960863 * l - 0.7034186147 * m + 1.7076147010 * s,
  };
}

export function isInSrgbGamut(lin) {
  const eps = 1e-4;
  return lin.r >= -eps && lin.r <= 1 + eps && lin.g >= -eps && lin.g <= 1 + eps && lin.b >= -eps && lin.b <= 1 + eps;
}

export function oklabToSrgb(L, a, b) {
  const Lc = clamp01(L);
  const direct = oklabToLinearSrgb(Lc, a, b);
  if (isInSrgbGamut(direct)) {
    return { r: linearToSrgb(direct.r), g: linearToSrgb(direct.g), b: linearToSrgb(direct.b), inGamut: true };
  }
  // Perceptual chroma-reduction gamut clip preserving L and hue angle
  let lo = 0, hi = 1;
  for (let i = 0; i < 12; i++) {
    const mid = (lo + hi) * 0.5;
    if (isInSrgbGamut(oklabToLinearSrgb(Lc, a * mid, b * mid))) lo = mid;
    else hi = mid;
  }
  const clipped = oklabToLinearSrgb(Lc, a * lo, b * lo);
  return { r: linearToSrgb(clipped.r), g: linearToSrgb(clipped.g), b: linearToSrgb(clipped.b), inGamut: false };
}

export function oklabToOklch(L, a, b) {
  const C = Math.hypot(a, b);
  let H = C < 1e-6 ? 0 : (Math.atan2(b, a) * 180) / Math.PI;
  return { L, C, H: H < 0 ? H + 360 : H };
}

export function oklchToOklab(L, C, H) {
  const rad = (H * Math.PI) / 180;
  return { L, a: C * Math.cos(rad), b: C * Math.sin(rad) };
}

export function srgbToOklch(r, g, b) {
  const { L, a, b: bCh } = srgbToOklab(r, g, b);
  return oklabToOklch(L, a, bCh);
}

export function oklchToSrgb(L, C, H) {
  const { L: l, a, b } = oklchToOklab(L, Math.max(0, C), H);
  return oklabToSrgb(l, a, b);
}

export function maxOklchChroma(L, H) {
  const Lc = clamp01(L);
  if (Lc <= 0.001 || Lc >= 0.999) return 0;
  const rad = (H * Math.PI) / 180, cosH = Math.cos(rad), sinH = Math.sin(rad);
  let lo = 0, hi = 0.37;
  for (let i = 0; i < 11; i++) {
    const mid = (lo + hi) * 0.5;
    if (isInSrgbGamut(oklabToLinearSrgb(Lc, mid * cosH, mid * sinH))) lo = mid;
    else hi = mid;
  }
  return lo;
}

export function srgbToHsv(r, g, b) {
  const max = Math.max(r, g, b), min = Math.min(r, g, b), d = max - min;
  let h = 0;
  if (d > 1e-6) {
    h = max === r ? ((g - b) / d) % 6 : max === g ? (b - r) / d + 2 : (r - g) / d + 4;
    h *= 60;
    if (h < 0) h += 360;
  }
  return { h, s: max <= 1e-6 ? 0 : d / max, v: max };
}

export function hsvToSrgb(h, s, v) {
  const hh = ((h % 360) + 360) % 360;
  const c = clamp01(v) * clamp01(s);
  const x = c * (1 - Math.abs(((hh / 60) % 2) - 1));
  const m = clamp01(v) - c;
  const [r, g, b] = hh < 60 ? [c, x, 0] : hh < 120 ? [x, c, 0] : hh < 180 ? [0, c, x]
    : hh < 240 ? [0, x, c] : hh < 300 ? [x, 0, c] : [c, 0, x];
  return { r: r + m, g: g + m, b: b + m };
}

const parsePctOrNum = (s) => (s.endsWith("%") ? parseFloat(s) / 100 : parseFloat(s));

export function parseColor(input, fallback = { r: 0.22, g: 0.74, b: 0.97, a: 1 }) {
  if (!input) return { ...fallback };
  if (typeof input === "object" && typeof input.r === "number") {
    return { r: clamp01(input.r), g: clamp01(input.g), b: clamp01(input.b), a: clamp01(input.a ?? 1) };
  }
  const s = String(input).trim();
  if (s.startsWith("#")) {
    let hex = s.slice(1);
    if (hex.length === 3 || hex.length === 4) hex = hex.split("").map((c) => c + c).join("");
    if (hex.length === 6 || hex.length === 8) {
      const n = parseInt(hex.slice(0, 6), 16);
      if (Number.isFinite(n)) {
        const a = hex.length === 8 ? parseInt(hex.slice(6, 8), 16) / 255 : 1;
        return { r: ((n >> 16) & 255) / 255, g: ((n >> 8) & 255) / 255, b: (n & 255) / 255, a: Number.isFinite(a) ? clamp01(a) : 1 };
      }
    }
  }
  const rgbM = s.match(/^rgba?\(\s*([\d.]+)\s*[,\s]\s*([\d.]+)\s*[,\s]\s*([\d.]+)(?:\s*[,/]\s*([\d.]+%?))?\s*\)$/i);
  if (rgbM) {
    return {
      r: clamp01(parseFloat(rgbM[1]) / 255),
      g: clamp01(parseFloat(rgbM[2]) / 255),
      b: clamp01(parseFloat(rgbM[3]) / 255),
      a: clamp01(rgbM[4] !== undefined ? parsePctOrNum(rgbM[4]) : 1),
    };
  }
  const lchM = s.match(/^oklch\(\s*([\d.]+%?)\s+([\d.]+)\s+([\d.-]+)(?:deg)?(?:\s*\/\s*([\d.]+%?))?\s*\)$/i);
  if (lchM) {
    const rgb = oklchToSrgb(parsePctOrNum(lchM[1]), parseFloat(lchM[2]), parseFloat(lchM[3]));
    return { r: rgb.r, g: rgb.g, b: rgb.b, a: clamp01(lchM[4] !== undefined ? parsePctOrNum(lchM[4]) : 1) };
  }
  const labM = s.match(/^oklab\(\s*([\d.]+%?)\s+([\d.-]+)\s+([\d.-]+)(?:\s*\/\s*([\d.]+%?))?\s*\)$/i);
  if (labM) {
    const rgb = oklabToSrgb(parsePctOrNum(labM[1]), parseFloat(labM[2]), parseFloat(labM[3]));
    return { r: rgb.r, g: rgb.g, b: rgb.b, a: clamp01(labM[4] !== undefined ? parsePctOrNum(labM[4]) : 1) };
  }
  return { ...fallback };
}

const byteHex = (v) => Math.round(clamp01(v) * 255).toString(16).padStart(2, "0");

export function rgbaToHex(r, g, b, a = 1, includeAlpha = false) {
  const base = `#${byteHex(r)}${byteHex(g)}${byteHex(b)}`;
  return includeAlpha ? base + byteHex(a) : base;
}

export function rgbaToCss(r, g, b, a = 1) {
  const A = clamp01(a);
  if (A >= 0.999) return rgbaToHex(r, g, b, 1, false);
  return `rgba(${Math.round(clamp01(r) * 255)}, ${Math.round(clamp01(g) * 255)}, ${Math.round(clamp01(b) * 255)}, ${Number(A.toFixed(3))})`;
}

export function formatOklchCss(r, g, b, a = 1) {
  const { L, C, H } = srgbToOklch(r, g, b), A = clamp01(a);
  const base = `oklch(${(L * 100).toFixed(1)}% ${C.toFixed(3)} ${H.toFixed(1)}`;
  return A >= 0.999 ? `${base})` : `${base} / ${Math.round(A * 100)}%)`;
}

const wrapRgba = (r, g, b, a) => ({ r, g, b, a, css: rgbaToCss(r, g, b, a) });

export function evaluateColorRamp(stops, t, mode = "oklab") {
  if (!stops || stops.length === 0) return { r: 0, g: 0, b: 0, a: 1, css: "#000000" };
  const sorted = stops.map((s) => {
    const c = parseColor(s.color);
    return { pos: clamp01(s.pos), r: c.r, g: c.g, b: c.b, a: s.alpha !== undefined ? clamp01(s.alpha) : c.a };
  }).sort((a, b) => a.pos - b.pos);

  const u = clamp01(t);
  if (sorted.length === 1 || u <= sorted[0].pos) return wrapRgba(sorted[0].r, sorted[0].g, sorted[0].b, sorted[0].a);
  const last = sorted[sorted.length - 1];
  if (u >= last.pos) return wrapRgba(last.r, last.g, last.b, last.a);

  let idx = 0;
  while (idx < sorted.length - 2 && sorted[idx + 1].pos <= u) idx++;
  const s1 = sorted[idx], s2 = sorted[idx + 1];
  if (mode === "constant") return wrapRgba(s1.r, s1.g, s1.b, s1.a);

  const f = clamp01((u - s1.pos) / Math.max(1e-6, s2.pos - s1.pos));
  if (mode === "linear") {
    return wrapRgba(s1.r + (s2.r - s1.r) * f, s1.g + (s2.g - s1.g) * f, s1.b + (s2.b - s1.b) * f, s1.a + (s2.a - s1.a) * f);
  }
  if (mode === "b-spline") {
    const p0 = sorted[Math.max(0, idx - 1)], p3 = sorted[Math.min(sorted.length - 1, idx + 2)];
    const f2 = f * f, f3 = f2 * f, mf = 1 - f;
    const w0 = (mf * mf * mf) / 6, w1 = (3 * f3 - 6 * f2 + 4) / 6, w2 = (-3 * f3 + 3 * f2 + 3 * f + 1) / 6, w3 = f3 / 6;
    const c0 = srgbToOklab(p0.r, p0.g, p0.b), c1 = srgbToOklab(s1.r, s1.g, s1.b);
    const c2 = srgbToOklab(s2.r, s2.g, s2.b), c3 = srgbToOklab(p3.r, p3.g, p3.b);
    const rgb = oklabToSrgb(w0 * c0.L + w1 * c1.L + w2 * c2.L + w3 * c3.L, w0 * c0.a + w1 * c1.a + w2 * c2.a + w3 * c3.a, w0 * c0.b + w1 * c1.b + w2 * c2.b + w3 * c3.b);
    return wrapRgba(rgb.r, rgb.g, rgb.b, clamp01(w0 * p0.a + w1 * s1.a + w2 * s2.a + w3 * p3.a));
  }
  const l1 = srgbToOklab(s1.r, s1.g, s1.b), l2 = srgbToOklab(s2.r, s2.g, s2.b);
  const rgb = oklabToSrgb(l1.L + (l2.L - l1.L) * f, l1.a + (l2.a - l1.a) * f, l1.b + (l2.b - l1.b) * f);
  return wrapRgba(rgb.r, rgb.g, rgb.b, clamp01(s1.a + (s2.a - s1.a) * f));
}
