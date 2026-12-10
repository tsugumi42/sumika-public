/**
 * Viewer HUD Kit v3.0 — Zero-dependency Adaptive HUD & Workbench Component Library
 *
 * 100% backward-compatible with v1.0 4-zone Floating HUD APIs while adding:
 * - Workbench Shell (Dock + Resizable Splitters + Responsive Narrow Drawers)
 * - Native @container Adaptive Box & Split Panes
 * - Unified Interaction & Marquee Selection Lock (zero accidental text selection)
 * - Searchable & Resettable Inspector Controls (all custom-styled, zero raw OS look)
 * - Reactive State Store (transparent, conflict-free state syncing across panels)
 * - Command History (Undo/Redo + Toast feedback) & Breadcrumbs
 * - Layered, Viewport-Clamped Context Menu System
 * - Auto-Contrast Theme & Accent Palette Engine
 */

import {
  srgbToOklab, oklabToLinearSrgb, oklabToSrgb, oklabToOklch, oklchToOklab,
  srgbToOklch, oklchToSrgb, maxOklchChroma, srgbToHsv, hsvToSrgb,
  parseColor, rgbaToHex, rgbaToCss, formatOklchCss, evaluateColorRamp,
} from "./hud-color.js";
import {
  clamp, el, svgEl, h, patchText, observeResize, observeVisibility,
  recyclePool, createWheelStepper,
} from "./hud-core.js";

export {
  srgbToOklab, oklabToSrgb, srgbToOklch, oklchToSrgb,
  parseColor, rgbaToHex, rgbaToCss, formatOklchCss, evaluateColorRamp,
};

/* ==========================================================================
 * Optically Centered 16x16 SVG Icon Library (Zero Font-Baseline Drift)
 * ========================================================================== */

export const HUD_ICONS = {
  play: '<path d="M5.2 3.5l7.8 4.5-7.8 4.5V3.5z" fill="currentColor" stroke="none"/>',
  pause: '<rect x="4.2" y="3.3" width="2.6" height="9.4" rx="0.9" fill="currentColor" stroke="none"/><rect x="9.2" y="3.3" width="2.6" height="9.4" rx="0.9" fill="currentColor" stroke="none"/>',
  rewind: '<rect x="3.2" y="3.5" width="1.7" height="9" rx="0.6" fill="currentColor" stroke="none"/><path d="M12.6 3.7L6.5 8l6.1 4.3V3.7z" fill="currentColor" stroke="none"/>',
  loop: '<path d="M3 7.2A4.2 4.2 0 0 1 7.2 3h4.3M10 1.5L12 3l-2 1.5M13 8.8A4.2 4.2 0 0 1 8.8 13H4.5M6 11.5L4 13l2 1.5"/>',
  undo: '<path d="M5.5 4.2L2.5 7l3 2.8M3.3 7h5.9a3.8 3.8 0 0 1 0 7.6H6.5"/>',
  redo: '<path d="M10.5 4.2L13.5 7l-3 2.8M12.7 7H6.8a3.8 3.8 0 0 0 0 7.6H9.5"/>',
  close: '<path d="M4.3 4.3l7.4 7.4M11.7 4.3l-7.4 7.4"/>',
  chevronLeft: '<path d="M10 3.5L5.5 8l4.5 4.5"/>',
  chevronRight: '<path d="M6 3.5L10.5 8 6 12.5"/>',
  chevronDown: '<path d="M3.5 6L8 10.5 12.5 6"/>',
  chevronUp: '<path d="M3.5 10L8 5.5 12.5 10"/>',
  panelLeft: '<rect x="2.2" y="2.6" width="11.6" height="10.8" rx="2"/><rect class="hud-ic-pane" data-edge="left" x="2.9" y="3.3" width="3.5" height="9.4" rx="1.1" fill="currentColor" stroke="none"/><path class="hud-ic-bar" data-edge="left" d="M6.4 3.2v9.6"/>',
  panelRight: '<rect x="2.2" y="2.6" width="11.6" height="10.8" rx="2"/><rect class="hud-ic-pane" data-edge="right" x="9.6" y="3.3" width="3.5" height="9.4" rx="1.1" fill="currentColor" stroke="none"/><path class="hud-ic-bar" data-edge="right" d="M9.6 3.2v9.6"/>',
  panelBottom: '<rect x="2.2" y="2.6" width="11.6" height="10.8" rx="2"/><rect class="hud-ic-pane" data-edge="bottom" x="2.9" y="9.4" width="10.2" height="3.3" rx="1.1" fill="currentColor" stroke="none"/><path class="hud-ic-bar" data-edge="bottom" d="M2.8 9.4h10.4"/>',
  sliders: '<path d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11" opacity="0.34"/><circle cx="5.8" cy="4.5" r="1.5" fill="currentColor" stroke="none"/><circle cx="10.4" cy="8" r="1.5" fill="currentColor" stroke="none"/><circle cx="5.4" cy="11.5" r="1.5" fill="currentColor" stroke="none"/>',
  cursor: '<path d="M4 2.5l8.2 5.4-3.7.8-1.8 3.8L4 2.5z" fill="currentColor" stroke="none"/>',
  scissors: '<circle cx="4.8" cy="4.8" r="1.7"/><path d="M6.4 6l6.4 4.9"/><circle cx="4.8" cy="11.2" r="1.7"/><path d="M6.4 10L12.8 5.1"/>',
  pen: '<path class="hud-ic-duotone" d="M11.2 2.6l2.2 2.2-7.3 7.3-2.9.7.7-2.9 7.3-7.3z"/>',
  magnet: '<path d="M4.5 3v5a3.5 3.5 0 0 0 7 0V3M5.3 5.5h1M9.7 5.5h1"/>',
  monitor: '<rect class="hud-ic-duotone" x="2" y="2.8" width="12" height="8.2" rx="1.6"/><path d="M5.5 13.4h5M8 11.4v2"/>',
  tablet: '<rect class="hud-ic-duotone" x="3" y="2.2" width="10" height="11.6" rx="1.6"/><circle cx="8" cy="11.6" r="0.8" fill="currentColor" stroke="none"/>',
  mobile: '<rect class="hud-ic-duotone" x="4.5" y="2" width="7" height="12" rx="1.5"/><circle cx="8" cy="11.8" r="0.8" fill="currentColor" stroke="none"/>',
  focus: '<circle class="hud-ic-fill" cx="8" cy="8" r="2.1"/><path d="M2.5 5.5V3.5a1 1 0 0 1 1-1h2M10.5 2.5h2a1 1 0 0 1 1 1v2M13.5 10.5v2a1 1 0 0 1-1 1h-2M5.5 13.5h-2a1 1 0 0 1-1-1v-2"/>',
  fly: '<path class="hud-ic-duotone" d="M2.4 7.6L13.6 2.8 9.8 13.6 7.8 9 2.4 7.6z"/>',
  spectrum: '<path d="M2.5 12.5V9M5.2 12.5V5.5M8 12.5V3.2M10.8 12.5V6.8M13.5 12.5V10"/>',
  curve: '<path d="M2 11.8c2 0 2.5-6.8 4.8-6.8s2.2 4 4.2 4 2-3.5 3-3.5"/>',
  waterfall: '<path d="M2.5 4h11M2.5 7h11M2.5 10h11M2.5 13h11"/><rect x="5" y="3.2" width="3" height="1.6" rx="0.6" fill="currentColor" stroke="none"/><rect x="7" y="6.2" width="4" height="1.6" rx="0.6" fill="currentColor" stroke="none"/><rect x="4" y="9.2" width="5" height="1.6" rx="0.6" fill="currentColor" stroke="none"/>',
  ring: '<circle cx="8" cy="8" r="5.2"/><path d="M8.8 7.2L11 5"/><circle cx="8" cy="8" r="1.2" fill="currentColor" stroke="none"/>',
  grid: '<rect class="hud-ic-duotone" x="2.5" y="2.5" width="4.4" height="4.4" rx="1"/><rect class="hud-ic-duotone" x="9.1" y="2.5" width="4.4" height="4.4" rx="1"/><rect class="hud-ic-duotone" x="2.5" y="9.1" width="4.4" height="4.4" rx="1"/><rect class="hud-ic-duotone" x="9.1" y="9.1" width="4.4" height="4.4" rx="1"/>',
  phase: '<circle cx="8" cy="8" r="5.4"/><path d="M4.6 11.4L11.4 4.6M4.6 4.6L11.4 11.4" opacity="0.4"/><ellipse cx="8" cy="8" rx="1.6" ry="3.6" transform="rotate(-35 8 8)"/>',
  wave: '<path d="M2 8h2l1.4-4 2.2 8 2-6 1.6 3.5L12.5 8H14"/>',
  check: '<path class="hud-ic-check-path" d="M3.2 8.4l3 3.1 6.6-6.8"/>',
  audit: '<circle class="hud-ic-duotone" cx="8" cy="8" r="5.5"/><path class="hud-ic-check-path" d="M5.6 8.2l1.6 1.7 3.3-3.5"/>',
  reset: '<path d="M3.4 8a4.6 4.6 0 1 0 1.2-3.1L3.2 6.2M3.2 3.2v3h3"/>',
  palette: '<circle class="hud-ic-duotone" cx="8" cy="8" r="5.4"/><circle cx="6" cy="6.2" r="0.9" fill="currentColor" stroke="none"/><circle cx="9.6" cy="5.8" r="0.9" fill="currentColor" stroke="none"/><circle cx="10.4" cy="9.2" r="0.9" fill="currentColor" stroke="none"/>',
  terminal: '<rect class="hud-ic-duotone" x="2.2" y="2.8" width="11.6" height="10.4" rx="1.8"/><path d="M5 6.4l2.2 1.8L5 10M8.5 10h2.5"/>',
  calendar: '<rect class="hud-ic-duotone" x="2.2" y="3.4" width="11.6" height="10.2" rx="1.8"/><path d="M3 6.8h10M5.2 2v1.6M10.8 2v1.6"/>',
  clock: '<circle class="hud-ic-duotone" cx="8" cy="8" r="5.6"/><path d="M8 4.8V8l2.4 1.6"/>',
  command: '<path d="M5.2 5.2a1.6 1.6 0 1 1 1.6-1.6v8.8a1.6 1.6 0 1 1-1.6-1.6h5.6a1.6 1.6 0 1 1-1.6 1.6V3.6a1.6 1.6 0 1 1 1.6 1.6H5.2z"/>',
  search: '<circle class="hud-ic-duotone" cx="7.2" cy="7.2" r="4.1"/><path d="M10.3 10.3L13.5 13.5"/>',
  folder: '<path class="hud-ic-duotone" d="M2.2 4.2a1.4 1.4 0 0 1 1.4-1.4h2.9l1.4 1.6h4.5a1.4 1.4 0 0 1 1.4 1.4v5.6a1.4 1.4 0 0 1-1.4 1.4H3.6a1.4 1.4 0 0 1-1.4-1.4V4.2z"/>',
  file: '<path class="hud-ic-duotone" d="M4 2.4h5l3 3v8.2a1.2 1.2 0 0 1-1.2 1.2H4.2A1.2 1.2 0 0 1 3 13.6V3.6A1.2 1.2 0 0 1 4.2 2.4z"/><path d="M9 3v2.4h2.4"/>',
  eye: '<path class="hud-ic-duotone" d="M1.8 8s2.4-4 6.2-4 6.2 4 6.2 4-2.4 4-6.2 4-6.2-4-6.2-4z"/><circle class="hud-ic-fill" cx="8" cy="8" r="1.7"/>',
  eyeOff: '<path class="hud-ic-slash" d="M2.2 2.2l11.6 11.6"/><path d="M6.4 4.3A6.8 6.8 0 0 1 8 4c3.8 0 6.2 4 6.2 4a10.4 10.4 0 0 1-2.2 2.6M4.2 5.6A10 10 0 0 0 1.8 8s2.4 4 6.2 4c.9 0 1.7-.2 2.4-.5"/>',
  lock: '<rect class="hud-ic-fill" x="3.5" y="7.2" width="9" height="6.2" rx="1.6"/><path d="M5.4 7.2V5.4a2.6 2.6 0 0 1 5.2 0v1.8"/>',
  unlock: '<rect x="3.5" y="7.2" width="9" height="6.2" rx="1.6"/><path d="M5.4 7.2V5.4a2.6 2.6 0 0 1 4.9-1.2"/>',
  upload: '<path d="M8 10.4V3M5.1 5.9L8 3l2.9 2.9"/><path d="M2.8 11.4v1.2a1.2 1.2 0 0 0 1.2 1.2h8a1.2 1.2 0 0 0 1.2-1.2v-1.2"/>',
  plus: '<path d="M8 2.8v10.4M2.8 8h10.4"/>',
  trash: '<path d="M3 4.6h10M6 4.2V3a.8.8 0 0 1 .8-.8h2.4a.8.8 0 0 1 .8.8v1.2"/><path d="M4.6 5.6l.5 7.2a1 1 0 0 0 1 .9h3.8a1 1 0 0 0 1-.9l.5-7.2"/>',
  sortUp: '<path d="M5 10l3-4 3 4"/>',
  sortDown: '<path d="M5 6l3 4 3-4"/>',
  pipette: '<path d="M11.6 2.4l2 2-1.8 1.8.8.8-1.1 1.1-.8-.8-4.5 4.5-2.6.8.8-2.6 4.5-4.5-.8-.8 1.1-1.1.8.8 1.8-1.8z"/>',
  masonry: '<rect class="hud-ic-duotone" x="2.2" y="2.2" width="4.8" height="6.8" rx="1.1"/><rect class="hud-ic-duotone" x="9" y="2.2" width="4.8" height="4.4" rx="1.1"/><rect class="hud-ic-duotone" x="2.2" y="10.6" width="4.8" height="3.2" rx="1.1"/><rect class="hud-ic-duotone" x="9" y="8.2" width="4.8" height="5.6" rx="1.1"/>',
  justified: '<rect class="hud-ic-duotone" x="2.2" y="2.4" width="6.8" height="4.6" rx="1.1"/><rect class="hud-ic-duotone" x="10.4" y="2.4" width="3.4" height="4.6" rx="1.1"/><rect class="hud-ic-duotone" x="2.2" y="8.8" width="4.4" height="4.8" rx="1.1"/><rect class="hud-ic-duotone" x="8" y="8.8" width="5.8" height="4.8" rx="1.1"/>',
  node: '<rect class="hud-ic-duotone" x="2" y="2.8" width="4.4" height="4.2" rx="1.1"/><rect class="hud-ic-duotone" x="9.6" y="9" width="4.4" height="4.2" rx="1.1"/><path d="M6.4 4.9C8.2 4.9 7.8 11.1 9.6 11.1"/>',
  cable: '<circle cx="3.8" cy="4.2" r="1.5"/><circle cx="12.2" cy="4.2" r="1.5"/><path d="M3.8 5.7C3.8 13 12.2 13 12.2 5.7"/>',
  save: '<path class="hud-ic-duotone" d="M3.2 2.5h7.8l2.5 2.5v8.2a1.2 1.2 0 0 1-1.2 1.2H3.7a1.2 1.2 0 0 1-1.2-1.2V3.7a1.2 1.2 0 0 1 1.2-1.2z"/><path d="M5.2 2.6v3.4h5V2.6M5 13.8V9.2h6v4.6"/>',
  more: '<circle cx="3.5" cy="8" r="1.15" fill="currentColor" stroke="none"/><circle cx="8" cy="8" r="1.15" fill="currentColor" stroke="none"/><circle cx="12.5" cy="8" r="1.15" fill="currentColor" stroke="none"/>',
  download: '<path d="M8 2.6v7.4M5.1 7.2L8 10.1l2.9-2.9"/><path d="M2.8 11.4v1.2a1.2 1.2 0 0 0 1.2 1.2h8a1.2 1.2 0 0 0 1.2-1.2v-1.2"/>',
  keyboard: '<rect class="hud-ic-duotone" x="1.8" y="3.8" width="12.4" height="8.4" rx="1.8"/><path d="M4.2 6.6h1M7.5 6.6h1M10.8 6.6h1M5.2 9.4h5.6"/>',
  help: '<circle class="hud-ic-duotone" cx="8" cy="8" r="5.6"/><path d="M6.2 6.3a1.9 1.9 0 0 1 3.6.7c0 1.3-1.8 1.5-1.8 2.6"/><circle cx="8" cy="11.8" r="0.8" fill="currentColor" stroke="none"/>',
  cube: '<path class="hud-ic-duotone" d="M8 2.2L13.2 5v6L8 13.8 2.8 11V5L8 2.2z"/><path d="M8 8v5.8M8 8l5.2-3M8 8L2.8 5"/>',
  compare: '<rect x="2.2" y="3" width="11.6" height="10" rx="1.8"/><path d="M8 1.8v12.4"/>',
  activity: '<path d="M1.8 8.4h2.5l1.6-4.2 2.4 7.6 1.8-4.4 1.3 1h2.8"/>',
  layers: '<path class="hud-ic-duotone" d="M8 2.5L13.5 5.5 8 8.5 2.5 5.5 8 2.5z"/><path d="M2.5 8.5L8 11.5l5.5-3M2.5 11.3L8 14.2l5.5-2.9"/>',
  copy: '<path d="M10.8 5.2V3.8a1.2 1.2 0 0 0-1.2-1.2H3.8a1.2 1.2 0 0 0-1.2 1.2v5.8a1.2 1.2 0 0 0 1.2 1.2h1.4"/><rect class="hud-ic-duotone" x="5.2" y="5.2" width="8.2" height="8.2" rx="1.6"/>',
  piano: '<rect x="2.2" y="2.8" width="11.6" height="10.4" rx="1.6"/><path d="M5.8 3.2v9.6M10.2 3.2v9.6"/><rect x="4.7" y="3" width="2.2" height="5.6" rx="0.5" fill="currentColor" stroke="none"/><rect x="9.1" y="3" width="2.2" height="5.6" rx="0.5" fill="currentColor" stroke="none"/>',
  inbox: '<path class="hud-ic-duotone" d="M2.4 9.2l1.6-5.6h8l1.6 5.6v3.2a1.2 1.2 0 0 1-1.2 1.2H3.6a1.2 1.2 0 0 1-1.2-1.2V9.2z"/><path d="M2.4 9.2h3.4l1.1 1.8h2.2l1.1-1.8h3.4"/>',
  list: '<path d="M5.5 4.4h7.8M5.5 8h7.8M5.5 11.6h7.8"/><circle cx="3" cy="4.4" r="0.9" fill="currentColor" stroke="none"/><circle cx="3" cy="8" r="0.9" fill="currentColor" stroke="none"/><circle cx="3" cy="11.6" r="0.9" fill="currentColor" stroke="none"/>',
  zoomIn: '<circle class="hud-ic-duotone" cx="7.2" cy="7.2" r="4.3"/><path d="M10.5 10.5L13.5 13.5M7.2 5.4v3.6M5.4 7.2h3.6"/>',
  zoomOut: '<circle class="hud-ic-duotone" cx="7.2" cy="7.2" r="4.3"/><path d="M10.5 10.5L13.5 13.5M5.4 7.2h3.6"/>',
  expand: '<path d="M9.6 2.6h3.8v3.8M13.2 2.8L9.2 6.8M6.4 13.4H2.6V9.6M2.8 13.2l4-4"/>',
  rotateCw: '<path d="M12.6 8a4.6 4.6 0 1 1-1.2-3.1l1.4 1.3M12.8 3.2v3h-3"/>',
  rotateCcw: '<path d="M3.4 8a4.6 4.6 0 1 0 1.2-3.1L3.2 6.2M3.2 3.2v3h3"/>',
  flipH: '<path d="M8 2.4v11.2" stroke-dasharray="1.6 1.8"/><path d="M6.2 4.4L2.6 8l3.6 3.6V4.4z" fill="currentColor" stroke="none"/><path d="M9.8 4.4L13.4 8l-3.6 3.6V4.4z"/>',
  checker: '<rect x="2.4" y="2.4" width="11.2" height="11.2" rx="1.6"/><rect x="3.2" y="3.2" width="3.2" height="3.2" fill="currentColor" stroke="none"/><rect x="9.6" y="3.2" width="3.2" height="3.2" fill="currentColor" stroke="none"/><rect x="6.4" y="6.4" width="3.2" height="3.2" fill="currentColor" stroke="none"/><rect x="3.2" y="9.6" width="3.2" height="3.2" fill="currentColor" stroke="none"/><rect x="9.6" y="9.6" width="3.2" height="3.2" fill="currentColor" stroke="none"/>',
  volume: '<path d="M2.6 6.2h2.4l3.2-2.6v8.8L5 9.8H2.6a.6.6 0 0 1-.6-.6V6.8a.6.6 0 0 1 .6-.6z" fill="currentColor" stroke="none"/><path d="M10.4 5.8a3.2 3.2 0 0 1 0 4.4M12.3 4a5.6 5.6 0 0 1 0 8"/>',
  volumeOff: '<path d="M2.6 6.2h2.4l3.2-2.6v8.8L5 9.8H2.6a.6.6 0 0 1-.6-.6V6.8a.6.6 0 0 1 .6-.6z" fill="currentColor" stroke="none"/><path class="hud-ic-slash" d="M10.4 6.2l3.4 3.6M13.8 6.2l-3.4 3.6"/>',
  info: '<circle class="hud-ic-duotone" cx="8" cy="8" r="5.6"/><path d="M8 7.4v3.4"/><circle cx="8" cy="5.2" r="0.85" fill="currentColor" stroke="none"/>',
  stepBack: '<rect x="3.2" y="3.8" width="1.7" height="8.4" rx="0.6" fill="currentColor" stroke="none"/><path d="M12.2 4.2L6.6 8l5.6 3.8V4.2z" fill="currentColor" stroke="none"/>',
  stepForward: '<path d="M3.8 4.2L9.4 8l-5.6 3.8V4.2z" fill="currentColor" stroke="none"/><rect x="11.1" y="3.8" width="1.7" height="8.4" rx="0.6" fill="currentColor" stroke="none"/>',
  film: '<rect class="hud-ic-duotone" x="2.2" y="3" width="11.6" height="10" rx="1.6"/><path d="M5 3.6v8.8M11 3.6v8.8M2.8 6.2h2.2M2.8 9.8h2.2M11 6.2h2.2M11 9.8h2.2"/>',
  camera: '<path class="hud-ic-duotone" d="M2.4 5.6a1.4 1.4 0 0 1 1.4-1.4h1.6l1-1.4h3.2l1 1.4h1.6a1.4 1.4 0 0 1 1.4 1.4v6.2a1.4 1.4 0 0 1-1.4 1.4H3.8a1.4 1.4 0 0 1-1.4-1.4V5.6z"/><circle cx="8" cy="8.7" r="2.2"/>',
  pixelGrid: '<rect x="2.4" y="2.4" width="3" height="3" rx="0.5" fill="currentColor" stroke="none"/><rect x="6.5" y="2.4" width="3" height="3" rx="0.5" fill="currentColor" stroke="none" opacity="0.4"/><rect x="10.6" y="2.4" width="3" height="3" rx="0.5" fill="currentColor" stroke="none"/><rect x="2.4" y="6.5" width="3" height="3" rx="0.5" fill="currentColor" stroke="none" opacity="0.4"/><rect x="6.5" y="6.5" width="3" height="3" rx="0.5" fill="currentColor" stroke="none"/><rect x="10.6" y="6.5" width="3" height="3" rx="0.5" fill="currentColor" stroke="none" opacity="0.4"/><rect x="2.4" y="10.6" width="3" height="3" rx="0.5" fill="currentColor" stroke="none"/><rect x="6.5" y="10.6" width="3" height="3" rx="0.5" fill="currentColor" stroke="none" opacity="0.4"/><rect x="10.6" y="10.6" width="3" height="3" rx="0.5" fill="currentColor" stroke="none"/>',
  pingpong: '<path d="M2.6 5.6h9.6M9.8 3.4l2.4 2.2-2.4 2.2M13.4 10.4H3.8M6.2 8.2L3.8 10.4l2.4 2.2"/>',
  retry: '<path d="M12.6 8a4.6 4.6 0 1 1-1.4-3.3M11.6 2.6v2.6H9"/>',
  book: '<path class="hud-ic-duotone" d="M2.6 3.6a1.4 1.4 0 0 1 1.4-1.4h3a1.6 1.6 0 0 1 1.6 1.6v9.6a1.4 1.4 0 0 0-1.4-1.2H4a1.4 1.4 0 0 1-1.4-1.4V3.6zM13.4 3.6a1.4 1.4 0 0 0-1.4-1.4H9a1.6 1.6 0 0 0-1.6 1.6v9.6a1.4 1.4 0 0 1 1.4-1.2H12a1.4 1.4 0 0 0 1.4-1.4V3.6z"/>',
  star: '<path class="hud-ic-fill" d="M8 2.2l1.7 3.5 3.8.55-2.75 2.68.65 3.8L8 10.95l-3.4 1.78.65-3.8L2.5 6.25l3.8-.55L8 2.2z"/>',
  starFilled: '<path d="M8 2.2l1.7 3.5 3.8.55-2.75 2.68.65 3.8L8 10.95l-3.4 1.78.65-3.8L2.5 6.25l3.8-.55L8 2.2z" fill="currentColor" stroke="none"/>',
  toc: '<path d="M2.6 4.2h10.8M4.8 8h8.6M4.8 11.8h6.4"/><circle cx="2.8" cy="8" r="0.85" fill="currentColor" stroke="none"/><circle cx="2.8" cy="11.8" r="0.85" fill="currentColor" stroke="none"/>',
  textSize: '<path d="M2.4 12.2L5.4 3.8l3 8.4M3.4 9.6h4M10.4 7.4h3.2M12 5.8V12.2"/>',
  link: '<path d="M6.4 9.6l3.2-3.2M5.2 10.8l-1.3 1.3a2.4 2.4 0 0 1-3.4-3.4l2.2-2.2a2.4 2.4 0 0 1 3.4 0M10.8 5.2l1.3-1.3a2.4 2.4 0 0 1 3.4 3.4l-2.2 2.2a2.4 2.4 0 0 1-3.4 0"/>',
  unlink: '<path d="M5.2 10.8l-1.3 1.3a2.4 2.4 0 0 1-3.4-3.4l2.2-2.2a2.4 2.4 0 0 1 3.4 0M10.8 5.2l1.3-1.3a2.4 2.4 0 0 1 3.4 3.4l-2.2 2.2a2.4 2.4 0 0 1-3.4 0"/><path class="hud-ic-slash" d="M2.6 2.6l10.8 10.8"/>',
  alertTriangle: '<path d="M8 2.4L14 13.2H2L8 2.4z"/><path d="M8 6.4v3"/><circle cx="8" cy="11.3" r="0.75" fill="currentColor" stroke="none"/>',
  alertCircle: '<circle cx="8" cy="8" r="5.6"/><path d="M8 5v3.6"/><circle cx="8" cy="11.1" r="0.8" fill="currentColor" stroke="none"/>',
  code: '<path d="M5.4 4.4L2 8l3.4 3.6M10.6 4.4L14 8l-3.4 3.6M9.2 3.2L6.8 12.8"/>',
  diff: '<path d="M4.8 3.2v5.2M2.2 5.8h5.2M8.6 10.6h5.2"/><path d="M8.6 5.8h5.2M2.2 10.6h5.2" opacity="0.35"/>',
  pin: '<path class="hud-ic-fill" d="M5.4 2.6h5.2l-.8 3.8 2 2v1H4.2v-1l2-2-.8-3.8z"/><path d="M8 9.4v4.2"/>',
  sparkles: '<path class="hud-ic-fill" d="M7.6 2.2l1.1 3.2 3.2 1.1-3.2 1.1-1.1 3.2-1.1-3.2-3.2-1.1 3.2-1.1 1.1-3.2z"/><path d="M12.6 10.4l.5 1.3 1.3.5-1.3.5-.5 1.3-.5-1.3-1.3-.5 1.3-.5.5-1.3z" fill="currentColor" stroke="none"/>',
  dice: '<rect class="hud-ic-duotone" x="2.4" y="2.4" width="11.2" height="11.2" rx="2.2"/><circle cx="5.6" cy="5.6" r="0.85" fill="currentColor" stroke="none"/><circle cx="10.4" cy="5.6" r="0.85" fill="currentColor" stroke="none"/><circle cx="8" cy="8" r="0.85" fill="currentColor" stroke="none"/><circle cx="5.6" cy="10.4" r="0.85" fill="currentColor" stroke="none"/><circle cx="10.4" cy="10.4" r="0.85" fill="currentColor" stroke="none"/>',
  mic: '<rect class="hud-ic-duotone" x="5.6" y="2.2" width="4.8" height="7" rx="2.4"/><path d="M3.6 7.8a4.4 4.4 0 0 0 8.8 0M8 12.2v1.8M5.8 14h4.4"/>',
  music: '<path d="M6.2 11.6V4.2l7-1.4v7.4"/><circle cx="4.6" cy="11.8" r="1.6"/><circle cx="11.6" cy="10.4" r="1.6"/>',
  image: '<rect class="hud-ic-duotone" x="2.2" y="2.8" width="11.6" height="10.4" rx="1.8"/><circle cx="5.6" cy="6" r="1.05" fill="currentColor" stroke="none"/><path d="M2.6 11.4l3.2-3.2 2.4 2.2 2-2 3.2 3"/>',
  brush: '<path class="hud-ic-duotone" d="M12.6 2.4a1.6 1.6 0 0 1 1 2.7L7.8 10.8l-2.6-2.6 5.7-5.8a1.6 1.6 0 0 1 1.7 0z"/><path d="M5.2 8.2c-1.5.5-2.2 1.8-2.4 3.4-.1.8-.6 1.4-1.2 1.6 1.4.6 3.6.4 4.8-.8.9-.9 1.2-2.1 1.4-2.6"/>',
  hand: '<path d="M6.4 8.2V3.6a.9.9 0 0 1 1.8 0v3.6M8.2 7.2V3a.9.9 0 0 1 1.8 0v4.4M10 7.4V4a.9.9 0 0 1 1.8 0v5.4a4.2 4.2 0 0 1-4.2 4.2H7a3.8 3.8 0 0 1-3.2-1.8L2.6 9.4a1 1 0 0 1 1.5-1.2l2.3 1.4"/>',
  shape: '<rect class="hud-ic-duotone" x="2.4" y="2.4" width="6.4" height="6.4" rx="1.4"/><circle class="hud-ic-duotone" cx="10.4" cy="10.4" r="3.4"/>',
  alignLeft: '<path d="M2.6 2.4v11.2"/><rect x="5" y="4" width="8" height="2.8" rx="0.8" fill="currentColor" stroke="none"/><rect x="5" y="9.2" width="5.2" height="2.8" rx="0.8" fill="currentColor" stroke="none"/>',
  alignCenterH: '<path d="M8 2.4v11.2"/><rect x="3.5" y="4" width="9" height="2.8" rx="0.8" fill="currentColor" stroke="none"/><rect x="5.2" y="9.2" width="5.6" height="2.8" rx="0.8" fill="currentColor" stroke="none"/>',
  alignRight: '<path d="M13.4 2.4v11.2"/><rect x="3" y="4" width="8" height="2.8" rx="0.8" fill="currentColor" stroke="none"/><rect x="5.8" y="9.2" width="5.2" height="2.8" rx="0.8" fill="currentColor" stroke="none"/>',
  alignTop: '<path d="M2.4 2.6h11.2"/><rect x="4" y="5" width="2.8" height="8" rx="0.8" fill="currentColor" stroke="none"/><rect x="9.2" y="5" width="2.8" height="5.2" rx="0.8" fill="currentColor" stroke="none"/>',
  alignCenterV: '<path d="M2.4 8h11.2"/><rect x="4" y="3.5" width="2.8" height="9" rx="0.8" fill="currentColor" stroke="none"/><rect x="9.2" y="5.2" width="2.8" height="5.6" rx="0.8" fill="currentColor" stroke="none"/>',
  alignBottom: '<path d="M2.4 13.4h11.2"/><rect x="4" y="3" width="2.8" height="8" rx="0.8" fill="currentColor" stroke="none"/><rect x="9.2" y="5.8" width="2.8" height="5.2" rx="0.8" fill="currentColor" stroke="none"/>',
  distH: '<path d="M2.4 2.6v10.8M13.6 2.6v10.8"/><rect x="6.4" y="4.4" width="3.2" height="7.2" rx="0.9" fill="currentColor" stroke="none"/>',
  distV: '<path d="M2.6 2.4h10.8M2.6 13.6h10.8"/><rect x="4.4" y="6.4" width="7.2" height="3.2" rx="0.9" fill="currentColor" stroke="none"/>',
  swap: '<path d="M3 5.6h9.6M10 3.2l2.6 2.4L10 8M13 10.4H3.4M6 8l-2.6 2.4L6 12.8"/>',
  rocket: '<path class="hud-ic-duotone" d="M9.8 6.2L6.2 9.8M13.4 2.6c-3 .2-5.4 1.6-7.2 3.8L4 7.2l-1.4 3 3.2 3.2 3-1.4.8-2.2c2.2-1.8 3.6-4.2 3.8-7.2z"/><path d="M3.2 12.8l1.6-1.6"/>',
  gitBranch: '<circle cx="4.8" cy="3.8" r="1.6"/><circle cx="4.8" cy="12.2" r="1.6"/><circle cx="11.4" cy="6.2" r="1.6"/><path d="M4.8 5.4v5.2M11.4 7.8c0 2.4-2.2 2.8-6.6 2.8"/>',
  history: '<path d="M3 8a5 5 0 1 0 1.4-3.5L2.8 6M2.8 2.8V6h3.2"/><path d="M8 5.2V8l2 1.4"/>',
  subtitles: '<rect class="hud-ic-duotone" x="2" y="3.4" width="12" height="9.2" rx="1.8"/><path d="M4.4 8.2h2.4M8.4 8.2h3.2M4.4 10.6h4.2M10.2 10.6h1.4"/>',
  sun: '<circle class="hud-ic-fill" cx="8" cy="8" r="2.7"/><path d="M8 1.8v1.5M8 12.7v1.5M1.8 8h1.5M12.7 8h1.5M3.6 3.6l1.1 1.1M11.3 11.3l1.1 1.1M12.4 3.6l-1.1 1.1M4.7 11.3l-1.1 1.1"/>',
  moon: '<path class="hud-ic-fill" d="M12.6 9.8A5.2 5.2 0 1 1 6.2 3.4a4.2 4.2 0 0 0 6.4 6.4z"/>',
  logOut: '<path d="M6.4 2.6H4a1.6 1.6 0 0 0-1.6 1.6v7.6A1.6 1.6 0 0 0 4 13.4h2.4M10.4 5.2L13.4 8l-3 2.8M6.2 8h7"/>',
  users: '<circle class="hud-ic-duotone" cx="6.2" cy="5.5" r="2.2"/><path d="M2.2 13a4 4 0 0 1 8 0"/><circle cx="11.4" cy="6.2" r="1.7"/><path d="M11.2 9.4a3.1 3.1 0 0 1 2.8 3.1"/>',
  // Navigation, Arrows & Actions
  externalLink: '<path d="M11.8 9.2v3a1.4 1.4 0 0 1-1.4 1.4H3.8a1.4 1.4 0 0 1-1.4-1.4V5.6a1.4 1.4 0 0 1 1.4-1.4h3"/><path class="hud-ic-nudge-tr" d="M9.2 2.4h4.4v4.4M7.2 8.8l6.2-6.2"/>',
  arrowUp: '<path d="M8 13V3M4.4 6.6L8 3l3.6 3.6"/>',
  arrowDown: '<path d="M8 3v10M4.4 9.4L8 13l3.6-3.6"/>',
  arrowLeft: '<path d="M13 8H3M6.6 4.4L3 8l3.6 3.6"/>',
  arrowRight: '<path d="M3 8h10M9.4 4.4L13 8l-3.6 3.6"/>',
  cornerUpLeft: '<path d="M6 4.4L2.8 7.6 6 10.8"/><path d="M13.2 12.6V9.8a2.2 2.2 0 0 0-2.2-2.2H3.2"/>',
  home: '<path class="hud-ic-duotone" d="M2.4 7.4L8 2.6l5.6 4.8v5.4a1.2 1.2 0 0 1-1.2 1.2H3.6a1.2 1.2 0 0 1-1.2-1.2V7.4z"/><path d="M6.4 14V9.8h3.2V14"/>',
  menu: '<path d="M2.6 4.4h10.8M2.6 8h10.8M2.6 11.6h10.8"/>',
  globe: '<circle class="hud-ic-duotone" cx="8" cy="8" r="5.6"/><path d="M2.6 8h10.8M8 2.4a8.2 8.2 0 0 1 0 11.2M8 2.4a8.2 8.2 0 0 0 0 11.2"/>',
  compass: '<circle class="hud-ic-duotone" cx="8" cy="8" r="5.6"/><polygon class="hud-ic-fill" points="10.4,5.6 9,9 5.6,10.4 7,7"/>',
  mapPin: '<path class="hud-ic-duotone" d="M8 14s4.6-3.7 4.6-7.4a4.6 4.6 0 1 0-9.2 0C3.4 10.3 8 14 8 14z"/><circle class="hud-ic-fill" cx="8" cy="6.6" r="1.5"/>',
  refresh: '<path d="M13 7.8a5 5 0 0 0-8.8-3.2L2.8 6M2.8 2.8V6H6M3 8.2a5 5 0 0 0 8.8 3.2l1.4-1.4M13.2 13.2V10H10"/>',
  settings: '<g class="hud-ic-gear"><circle class="hud-ic-duotone" cx="8" cy="8" r="2.2"/><path d="M8 2v1.6M8 12.4V14M2 8h1.6M12.4 8H14M3.7 3.7l1.1 1.1M11.2 11.2l1.1 1.1M12.3 3.7l-1.1 1.1M4.8 11.2l-1.1 1.1"/><circle cx="8" cy="8" r="4.4" stroke-dasharray="2.4 2.2"/></g>',
  wrench: '<path class="hud-ic-duotone" d="M10.8 2.4a3.4 3.4 0 0 0-3.3 4.4L3 11.3a1.4 1.4 0 1 0 2 2l4.5-4.5a3.4 3.4 0 0 0 4.4-3.3l-2 2-1.8-1.8 2-2a3.3 3.3 0 0 0-1.3-1.3z"/>',
  filter: '<path class="hud-ic-fill" d="M2.4 3.2h11.2L9.4 8.2v4.4L6.6 14V8.2L2.4 3.2z"/>',
  tag: '<path class="hud-ic-duotone" d="M2.6 2.6h4.8l6 6a1.4 1.4 0 0 1 0 2l-2.8 2.8a1.4 1.4 0 0 1-2 0l-6-6V2.6z"/><circle cx="5.6" cy="5.6" r="0.9" fill="currentColor" stroke="none"/>',
  tags: '<path class="hud-ic-duotone" d="M2.2 3.2h4.2l5.2 5.2a1.3 1.3 0 0 1 0 1.8l-2.4 2.4a1.3 1.3 0 0 1-1.8 0L2.2 7.4V3.2z"/><path d="M8.8 3.2l5 5a1.3 1.3 0 0 1 0 1.8l-2 2"/><circle cx="4.8" cy="5.8" r="0.85" fill="currentColor" stroke="none"/>',
  bookmark: '<path class="hud-ic-fill hud-ic-pop" d="M4.2 2.4h7.6a1 1 0 0 1 1 1v10.4L8 10.8l-4.8 3V3.4a1 1 0 0 1 1-1z"/>',
  bookmarkFilled: '<path class="hud-ic-pop" d="M4.2 2.4h7.6a1 1 0 0 1 1 1v10.4L8 10.8l-4.8 3V3.4a1 1 0 0 1 1-1z" fill="currentColor" stroke="none"/>',
  heart: '<path class="hud-ic-fill hud-ic-pop" d="M8 13.4s-5.4-3.4-5.4-6.9a3 3 0 0 1 5.4-1.8 3 3 0 0 1 5.4 1.8c0 3.5-5.4 6.9-5.4 6.9z"/>',
  heartFilled: '<path class="hud-ic-pop" d="M8 13.4s-5.4-3.4-5.4-6.9a3 3 0 0 1 5.4-1.8 3 3 0 0 1 5.4 1.8c0 3.5-5.4 6.9-5.4 6.9z" fill="currentColor" stroke="none"/>',
  share: '<circle class="hud-ic-duotone" cx="12" cy="3.8" r="1.6"/><circle class="hud-ic-duotone" cx="4" cy="8" r="1.6"/><circle class="hud-ic-duotone" cx="12" cy="12.2" r="1.6"/><path d="M5.4 7.2l5.2-2.6M5.4 8.8l5.2 2.6"/>',
  edit: '<path d="M7.6 3H3.8a1.4 1.4 0 0 0-1.4 1.4v7.8a1.4 1.4 0 0 0 1.4 1.4h7.8a1.4 1.4 0 0 0 1.4-1.4V8.4"/><path class="hud-ic-duotone" d="M11.6 2.4l2 2-5.4 5.4-2.4.4.4-2.4 5.4-5.4z"/>',
  minus: '<path d="M3 8h10"/>',
  maximize: '<path d="M10 2.4h3.6V6M6 13.6H2.4V10M13.4 2.6L9.4 6.6M2.6 13.4l4-4"/>',
  minimize: '<path d="M6.4 2.4V6H2.8M9.6 13.6V10h3.6M6.2 6.2L2.6 2.6M9.8 9.8l3.6 3.6"/>',
  checkCircle: '<circle class="hud-ic-duotone" cx="8" cy="8" r="5.6"/><path class="hud-ic-check-path" d="M5.4 8.2l1.8 1.8 3.6-3.8"/>',
  xCircle: '<circle class="hud-ic-duotone" cx="8" cy="8" r="5.6"/><path d="M5.8 5.8l4.4 4.4M10.2 5.8l-4.4 4.4"/>',
  ban: '<circle cx="8" cy="8" r="5.6"/><path class="hud-ic-slash" d="M4.1 4.1l7.8 7.8"/>',
  thumbsUp: '<path class="hud-ic-duotone" d="M5.4 7.2L7.8 2.8a1.3 1.3 0 0 1 2.2 1v2.6h2.4a1.3 1.3 0 0 1 1.3 1.5l-.8 4.4a1.4 1.4 0 0 1-1.4 1.1H5.4V7.2z"/><path d="M2.4 7.2h3v6.2h-3z"/>',
  thumbsDown: '<path class="hud-ic-duotone" d="M10.6 8.8l-2.4 4.4a1.3 1.3 0 0 1-2.2-1V9.6H3.6a1.3 1.3 0 0 1-1.3-1.5l.8-4.4a1.4 1.4 0 0 1 1.4-1.1h6.1v6.2z"/><path d="M10.6 2.6h3v6.2h-3z"/>',
  // Communication & Identity
  bell: '<path class="hud-ic-duotone" d="M12.2 10.6H3.8l1-1.6V6.6a3.2 3.2 0 1 1 6.4 0V9l1 1.6z"/><path d="M6.6 12.4a1.5 1.5 0 0 0 2.8 0"/>',
  bellOff: '<path d="M5.2 5.4a3.2 3.2 0 0 1 6 1.2V9l1 1.6H10M6.6 12.4a1.5 1.5 0 0 0 2.8 0M4.8 7.2V9l-1 1.6h4.4"/><path class="hud-ic-slash" d="M2.2 2.2l11.6 11.6"/>',
  mail: '<rect class="hud-ic-duotone" x="2" y="3.4" width="12" height="9.2" rx="1.6"/><path d="M2.6 4.4L8 8.6l5.4-4.2"/>',
  message: '<path class="hud-ic-duotone" d="M13.6 7.6a5.4 5.4 0 0 1-8.2 4.6L2.4 13l.9-2.8A5.4 5.4 0 1 1 13.6 7.6z"/>',
  send: '<path class="hud-ic-duotone" d="M13.6 2.6L7.4 8.8M13.6 2.6l-3.8 11-2.4-4.8-4.8-2.4 11-3.8z"/>',
  user: '<circle class="hud-ic-duotone" cx="8" cy="5.4" r="2.5"/><path class="hud-ic-duotone" d="M3 13.4a5 5 0 0 1 10 0"/>',
  userPlus: '<circle class="hud-ic-duotone" cx="6.4" cy="5.4" r="2.3"/><path d="M2.2 13.4a4.2 4.2 0 0 1 8.4 0M12.4 5.4v4M10.4 7.4h4"/>',
  bot: '<rect class="hud-ic-duotone" x="2.6" y="4.8" width="10.8" height="8.2" rx="2"/><path d="M8 2.4v2.4M6 8.4h.01M10 8.4h.01M6.2 10.8h3.6"/>',
  at: '<circle cx="8" cy="8" r="2.4"/><path d="M10.4 8v.8a1.6 1.6 0 0 0 3.2 0V8a5.6 5.6 0 1 0-2.2 4.4"/>',
  hash: '<path d="M3 6h10M2.6 10h10M6.4 2.6L4.8 13.4M11.2 2.6L9.6 13.4"/>',
  crown: '<path class="hud-ic-duotone" d="M2.4 11.8l1-6.4L6.4 8 8 3.6 9.6 8l3-2.6 1 6.4H2.4z"/><path d="M2.8 13.4h10.4"/>',
  award: '<circle class="hud-ic-duotone" cx="8" cy="6.2" r="3.6"/><path d="M6 9.4l-.8 4.4L8 12.4l2.8 1.4-.8-4.4"/>',
  // System, Storage & Network
  shield: '<path class="hud-ic-duotone" d="M8 2.2l5 2v3.6c0 3.2-2.2 5.4-5 6.4-2.8-1-5-3.2-5-6.4V4.2l5-2z"/>',
  shieldCheck: '<path class="hud-ic-duotone" d="M8 2.2l5 2v3.6c0 3.2-2.2 5.4-5 6.4-2.8-1-5-3.2-5-6.4V4.2l5-2z"/><path class="hud-ic-check-path" d="M5.8 8l1.6 1.6 3-3.2"/>',
  key: '<circle class="hud-ic-duotone" cx="5.4" cy="10.6" r="2.6"/><path d="M7.4 8.6l6-6M11.4 4.6l1.8 1.8M9.6 6.4l1.4 1.4"/>',
  cpu: '<rect class="hud-ic-duotone" x="4.2" y="4.2" width="7.6" height="7.6" rx="1.4"/><rect x="6.4" y="6.4" width="3.2" height="3.2" rx="0.5"/><path d="M6.4 2v2.2M9.6 2v2.2M6.4 11.8V14M9.6 11.8V14M2 6.4h2.2M2 9.6h2.2M11.8 6.4H14M11.8 9.6H14"/>',
  database: '<ellipse class="hud-ic-duotone" cx="8" cy="4.2" rx="5" ry="2"/><path d="M3 4.2v7.6c0 1.1 2.2 2 5 2s5-.9 5-2V4.2M3 8c0 1.1 2.2 2 5 2s5-.9 5-2"/>',
  hardDrive: '<path class="hud-ic-duotone" d="M2.2 9.4l1.6-5.2a1.4 1.4 0 0 1 1.3-1h5.8a1.4 1.4 0 0 1 1.3 1l1.6 5.2"/><rect class="hud-ic-duotone" x="2.2" y="9.4" width="11.6" height="3.8" rx="1.2"/><circle cx="11.2" cy="11.3" r="0.7" fill="currentColor" stroke="none"/>',
  server: '<rect class="hud-ic-duotone" x="2.2" y="2.6" width="11.6" height="4.4" rx="1.2"/><rect class="hud-ic-duotone" x="2.2" y="9" width="11.6" height="4.4" rx="1.2"/><circle cx="4.8" cy="4.8" r="0.7" fill="currentColor" stroke="none"/><circle cx="4.8" cy="11.2" r="0.7" fill="currentColor" stroke="none"/>',
  wifi: '<path d="M2.4 6.2a8.2 8.2 0 0 1 11.2 0M4.6 8.8a5.2 5.2 0 0 1 6.8 0M6.8 11.2a2.2 2.2 0 0 1 2.4 0"/><circle cx="8" cy="13.2" r="0.85" fill="currentColor" stroke="none"/>',
  wifiOff: '<path d="M2.4 6.2a8.2 8.2 0 0 1 4-1.8M11.2 5a8.2 8.2 0 0 1 2.4 1.2M4.6 8.8a5.2 5.2 0 0 1 2.6-1M6.8 11.2a2.2 2.2 0 0 1 2.4 0"/><circle cx="8" cy="13.2" r="0.85" fill="currentColor" stroke="none"/><path class="hud-ic-slash" d="M2.2 2.2l11.6 11.6"/>',
  cloud: '<path class="hud-ic-duotone" d="M4.6 12.6h7.2a2.8 2.8 0 0 0 .4-5.6 4.2 4.2 0 0 0-8-1A2.8 2.8 0 0 0 4.6 12.6z"/>',
  cloudDownload: '<path class="hud-ic-duotone" d="M4.6 11.8H4.2a2.6 2.6 0 0 1-.4-5.1 4 4 0 0 1 7.6-.9 2.6 2.6 0 0 1 .6 5.1h-.4"/><path d="M8 8.2v5.4M5.8 11.4L8 13.6l2.2-2.2"/>',
  cloudUpload: '<path class="hud-ic-duotone" d="M4.6 11.8H4.2a2.6 2.6 0 0 1-.4-5.1 4 4 0 0 1 7.6-.9 2.6 2.6 0 0 1 .6 5.1h-.4"/><path d="M8 13.6V8.2M5.8 10.4L8 8.2l2.2 2.2"/>',
  archive: '<rect class="hud-ic-duotone" x="2" y="2.6" width="12" height="3.2" rx="1"/><path class="hud-ic-duotone" d="M3.2 5.8h9.6v6.4a1.2 1.2 0 0 1-1.2 1.2H4.4a1.2 1.2 0 0 1-1.2-1.2V5.8zM6.4 8.8h3.2"/>',
  package: '<path class="hud-ic-duotone" d="M8 2.2L13.2 5v6L8 13.8 2.8 11V5L8 2.2z"/><path d="M8 8v5.8M8 8l5.2-3M8 8L2.8 5M5.4 3.6l5.2 3"/>',
  plug: '<path d="M6 2.2v3M10 2.2v3"/><path class="hud-ic-duotone" d="M4.2 5.2h7.6v2.6a3.8 3.8 0 0 1-7.6 0V5.2z"/><path d="M8 11.6v2.2"/>',
  power: '<path d="M8 2.4v5.2M4.8 4.4a4.8 4.8 0 1 0 6.4 0"/>',
  bug: '<rect class="hud-ic-duotone" x="5" y="5.4" width="6" height="7.6" rx="3"/><path d="M6.2 5.4a1.8 1.8 0 0 1 3.6 0M2.6 8.4H5M11 8.4h2.4M3.2 5.6L5.2 6.8M12.8 5.6l-2 1.2M3.2 11.6l2-1.2M12.8 11.6l-2-1.2"/>',
  flame: '<path class="hud-ic-fill" d="M8.4 2.2c.2 2.4-1.8 3.2-1.8 5.2 0 .8.6 1.4 1.3 1.4.9 0 1.5-.8 1.5-1.8 1.8 1.2 2.6 2.8 2.6 4.4a4 4 0 1 1-8 0c0-3 2.4-5.2 4.4-9.2z"/>',
  zap: '<path class="hud-ic-fill" d="M8.8 2.2L3.4 9h4.2l-.6 4.8L12.6 7H8.4l.4-4.8z"/>',
  shoppingBag: '<path class="hud-ic-duotone" d="M3.2 5.4h9.6l-.8 7.4a1.2 1.2 0 0 1-1.2 1H5.2a1.2 1.2 0 0 1-1.2-1l-.8-7.4z"/><path d="M5.8 5.4V4.2a2.2 2.2 0 0 1 4.4 0v1.2"/>',
  // Files & Media
  fileText: '<path class="hud-ic-duotone" d="M4 2.4h5l3 3v8.2a1.2 1.2 0 0 1-1.2 1.2H4.2A1.2 1.2 0 0 1 3 13.6V3.6A1.2 1.2 0 0 1 4.2 2.4z"/><path d="M9 2.6v2.8h2.8M5.4 8.2h5.2M5.4 10.8h3.6"/>',
  fileCode: '<path class="hud-ic-duotone" d="M4 2.4h5l3 3v8.2a1.2 1.2 0 0 1-1.2 1.2H4.2A1.2 1.2 0 0 1 3 13.6V3.6A1.2 1.2 0 0 1 4.2 2.4z"/><path d="M9 2.6v2.8h2.8M6.6 8.2L5.2 9.6 6.6 11M9.4 8.2l1.4 1.4-1.4 1.4"/>',
  fileImage: '<path class="hud-ic-duotone" d="M4 2.4h5l3 3v8.2a1.2 1.2 0 0 1-1.2 1.2H4.2A1.2 1.2 0 0 1 3 13.6V3.6A1.2 1.2 0 0 1 4.2 2.4z"/><path d="M9 2.6v2.8h2.8M3.4 12.2l2.6-2.6 2 1.8 1.6-1.4 2.4 2.2"/>',
  fileVideo: '<path class="hud-ic-duotone" d="M4 2.4h5l3 3v8.2a1.2 1.2 0 0 1-1.2 1.2H4.2A1.2 1.2 0 0 1 3 13.6V3.6A1.2 1.2 0 0 1 4.2 2.4z"/><path d="M9 2.6v2.8h2.8"/><path d="M6.8 7.8l3 1.8-3 1.8V7.8z" fill="currentColor" stroke="none"/>',
  fileAudio: '<path class="hud-ic-duotone" d="M4 2.4h5l3 3v8.2a1.2 1.2 0 0 1-1.2 1.2H4.2A1.2 1.2 0 0 1 3 13.6V3.6A1.2 1.2 0 0 1 4.2 2.4z"/><path d="M9 2.6v2.8h2.8M8.6 11.4V7.6l2-.6"/><circle cx="7.4" cy="11.4" r="1.2"/>',
  folderOpen: '<path class="hud-ic-duotone" d="M2 5a1.4 1.4 0 0 1 1.4-1.4h2.8l1.2 1.4h4.2a1.2 1.2 0 0 1 1.2 1.2v.6H4.6a1.4 1.4 0 0 0-1.3 1L2 12.6V5z"/><path class="hud-ic-duotone" d="M3.4 7.6h10.4a.8.8 0 0 1 .8 1l-1.2 4a1.2 1.2 0 0 1-1.2.8H2.4l1-5.8z"/>',
  video: '<rect class="hud-ic-duotone" x="2" y="4.2" width="8.6" height="7.6" rx="1.6"/><path d="M10.6 7l3.4-2v6l-3.4-2V7z"/>',
  stop: '<rect x="3.8" y="3.8" width="8.4" height="8.4" rx="1.6" fill="currentColor" stroke="none"/>',
  headphones: '<path d="M2.6 10V8a5.4 5.4 0 0 1 10.8 0v2"/><rect class="hud-ic-duotone" x="2.2" y="9.2" width="2.6" height="4.2" rx="1.1"/><rect class="hud-ic-duotone" x="11.2" y="9.2" width="2.6" height="4.2" rx="1.1"/>',
  repeat: '<path d="M11.6 2.4L13.6 4.4l-2 2M2.8 8V6.4a2 2 0 0 1 2-2h8.6M4.4 13.6L2.4 11.6l2-2M13.2 8v1.6a2 2 0 0 1-2 2H2.6"/>',
  shuffle: '<path d="M11.6 3l2 2-2 2M11.6 9l2 2-2 2M2.4 5h2.4c1.4 0 2.2 1.4 3.2 3s1.8 3 3.2 3h2.2M2.4 11h2.4c1 0 1.8-.8 2.4-1.8M9 6.6c.6-.9 1.3-1.6 2.2-1.6h2.2"/>',
  crop: '<path d="M4.6 2v9.4H14M2 4.6h9.4V14"/>',
};

const _CUSTOM_ICON_META = new Map();

/**
 * Registers project-specific SVG icons into HUD_ICONS so createIcon() stays the single entrypoint.
 * Each entry accepts either a raw 16x16 SVG inner markup string or { body, viewBox?, fill?, strokeWidth? }.
 */
export function registerIcons(map = {}) {
  if (!map || typeof map !== "object") return HUD_ICONS;
  for (const [name, def] of Object.entries(map)) {
    if (!name) continue;
    if (typeof def === "string") {
      HUD_ICONS[name] = def;
      _CUSTOM_ICON_META.delete(name);
    } else if (def && typeof def === "object" && typeof def.body === "string") {
      HUD_ICONS[name] = def.body;
      _CUSTOM_ICON_META.set(name, {
        viewBox: def.viewBox || "0 0 16 16",
        fill: def.fill ?? "none",
        stroke: def.stroke ?? (def.fill && def.fill !== "none" ? "none" : "currentColor"),
        strokeWidth: def.strokeWidth ?? "1.55",
      });
    }
  }
  return HUD_ICONS;
}

/** Creates a pixel-centered inline SVG icon node from HUD_ICONS with semantic micro-motion parts. */
export function createIcon(name, opts = {}) {
  const { size = 14, className = "" } = typeof opts === "number" ? { size: opts } : opts;
  const meta = _CUSTOM_ICON_META.get(name);
  const svg = svgEl("svg", {
    viewBox: meta?.viewBox || "0 0 16 16",
    fill: meta?.fill || "none",
    stroke: meta?.stroke || "currentColor",
    "stroke-width": meta?.strokeWidth || "1.55",
    "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true",
    "data-icon": name || "",
    class: className ? `hud-icon-svg ${className}` : "hud-icon-svg",
  });
  if (size !== 14) { svg.style.width = `${size}px`; svg.style.height = `${size}px`; }
  svg.innerHTML = HUD_ICONS[name] || "";
  return svg;
}

/** Replaces a button's icon cleanly with a spring morph-enter transition while keeping label alignment. */
export function setButtonIcon(btn, iconName, label = "", size = 14) {
  const prevIcon = btn.querySelector(":scope > .hud-icon-svg")?.dataset?.icon || "";
  btn.replaceChildren();
  if (iconName) {
    const ic = createIcon(iconName, { size, className: prevIcon && prevIcon !== iconName ? "hud-ic-enter" : "" });
    btn.append(ic);
  }
  if (label) btn.append(el("span", "", label));
}

/* ==========================================================================
 * General-Purpose Motion Primitives (reusable across ANY custom component)
 * ========================================================================== */

export const HUD_MOTION = Object.freeze({
  quick: 80, fast: 160, mid: 280, normal: 280, panel: 320, scene: 420,
  micro: 80, state: 160, switch: 320, exit: 160, numeric: 360,
  hoverIn: 80, hoverOut: 420,
});
export const HUD_SPRING_SNAPPY  = Object.freeze({ duration: 0.24, bounce: 0.28 });
export const HUD_SPRING_SETTLE  = Object.freeze({ duration: 0.28, bounce: 0.25 });
export const HUD_SPRING_GLIDE   = Object.freeze({ duration: 0.20, bounce: 0 });
export const HUD_SPRING_QUICK   = Object.freeze({ duration: 0.12, bounce: 0.16 });
export const HUD_SPRING_NUMERIC = Object.freeze({ duration: 0.34, bounce: 0 });
export const HUD_SPRING_SCENE   = Object.freeze({ duration: 0.42, bounce: 0.20 });

// Exact osu!lazer (ppy/osu-framework DefaultEasingFunction.cs) easing functions shared across JS animations
const _OSU_EC = (2 * Math.PI) / 0.3, _OSU_EC2 = 0.3 / 4;
const _OSU_OFF_HALF = Math.pow(2, -10) * Math.sin((0.5 - _OSU_EC2) * _OSU_EC);
const _OSU_OFF_QTR  = Math.pow(2, -10) * Math.sin((0.25 - _OSU_EC2) * _OSU_EC);
const _OSU_OFF_FULL = Math.pow(2, -11);
export const HUD_EASING = Object.freeze({
  outQuint: (t) => (t <= 0 ? 0 : t >= 1 ? 1 : 1 - Math.pow(1 - t, 5)),
  outElasticQuarter: (t) => (t <= 0 ? 0 : t >= 1 ? 1 : Math.pow(2, -10 * t) * Math.sin((0.25 * t - _OSU_EC2) * _OSU_EC) + 1 - _OSU_OFF_QTR * t),
  outElasticHalf: (t) => (t <= 0 ? 0 : t >= 1 ? 1 : Math.pow(2, -10 * t) * Math.sin((0.5 * t - _OSU_EC2) * _OSU_EC) + 1 - _OSU_OFF_HALF * t),
  outElastic: (t) => (t <= 0 ? 0 : t >= 1 ? 1 : Math.pow(2, -10 * t) * Math.sin((t - _OSU_EC2) * _OSU_EC) + 1 - _OSU_OFF_FULL * t),
});

const prefersReducedMotion = () =>
  typeof window !== "undefined" && Boolean(window.matchMedia?.("(prefers-reduced-motion: reduce)").matches);

export function springPhysics(opts = {}) {
  const m = Number(opts.mass ?? 1), eps = Number(opts.precision ?? (opts.unit ? 0.0025 : 0.001));
  if (!(m > 0) || !Number.isFinite(m)) throw new RangeError("hud: spring mass must be > 0");
  if (!(eps > 0) || !Number.isFinite(eps)) throw new RangeError("hud: spring precision must be > 0");
  let k, c;
  if (opts.stiffness != null || opts.damping != null) {
    k = Number(opts.stiffness ?? 170); c = Number(opts.damping ?? 26);
    if (!(k > 0) || !(c > 0)) throw new RangeError("hud: spring stiffness and damping must be > 0");
  } else {
    const bounce = Number(opts.bounce ?? 0), duration = Number(opts.duration ?? 0.28);
    if (!(bounce > -1 && bounce < 1)) throw new RangeError("hud: spring bounce must be in (-1, 1)");
    if (!(duration > 0) || !Number.isFinite(duration)) throw new RangeError("hud: spring duration must be > 0");
    const w = (2 * Math.PI) / duration, zeta = bounce < 0 ? 1 / (1 + bounce) : 1 - bounce;
    k = w * w * m; c = 2 * zeta * w * m;
  }
  return { m, k, c, eps };
}

export function solveSpring(x, v, m, k, c, dt) {
  if ((x === 0 && v === 0) || dt <= 0) return [x, v];
  const w = Math.sqrt(k / m), a = (c / m) * 0.5, d = a * a - w * w;
  if (Math.abs(d) < 1e-8 * w * w) {
    const b = v + a * x, dec = Math.exp(-a * dt);
    return [(x + b * dt) * dec, (v - a * b * dt) * dec];
  }
  if (d < 0) {
    const f = Math.sqrt(-d), sn = Math.sin(f * dt), cs = Math.cos(f * dt), b = (v + a * x) / f;
    const dec = Math.exp(-a * dt), y = x * cs + b * sn;
    return [y * dec, (f * (-x * sn + b * cs) - a * y) * dec];
  }
  const f = Math.sqrt(d), r1 = -(w * w) / (a + f), r2 = -a - f;
  const c1 = (v - r2 * x) / (r1 - r2), u = c1 * Math.exp(r1 * dt), z = (x - c1) * Math.exp(r2 * dt);
  return [u + z, r1 * u + r2 * z];
}

export function createSpring(opts = {}) {
  const { min = -Infinity, max = Infinity, unit = false, nonMotion = false, onUpdate = null } = opts;
  let phys = springPhysics(opts), value = clamp(Number(opts.value ?? 0), min, max), target = value;
  let velocity = Number(opts.velocity ?? 0), moving = false, jumped = false, lastTs = null, rafId = 0;

  const stop = () => {
    if (rafId && typeof cancelAnimationFrame === "function") cancelAnimationFrame(rafId);
    rafId = 0; lastTs = null; moving = false;
  };
  const stepAt = (ts) => {
    const dt = lastTs != null ? Math.min(0.05, Math.max(0, (ts - lastTs) / 1000)) : 1 / 60;
    lastTs = ts;
    const wasJumped = jumped; jumped = false;
    if (!moving) { if (!wasJumped || dt > 0.1) velocity = 0; return { value, velocity, moving: false }; }
    if (dt > 0) {
      const [nx, nv] = solveSpring(value - target, velocity, phys.m, phys.k, phys.c, dt);
      const raw = target + nx, clamped = clamp(raw, min, max);
      value = clamped;
      velocity = (clamped !== raw && ((clamped === min && nv < 0) || (clamped === max && nv > 0))) ? 0 : nv;
      const w = Math.sqrt(phys.k / phys.m);
      const posEps = opts.precision != null ? phys.eps : (unit ? 0.0025 : 0.25);
      const velEps = opts.precision != null ? phys.eps * w : (unit ? 0.08 : 8);
      if (Math.abs(value - target) <= posEps && Math.abs(velocity) <= velEps) { value = target; velocity = 0; moving = false; }
    }
    return { value, velocity, moving };
  };
  const tick = (ts) => {
    rafId = 0; stepAt(ts);
    if (moving) rafId = requestAnimationFrame(tick); else lastTs = null;
    if (onUpdate) onUpdate(value, target, velocity);
  };

  return {
    get: () => value, getTarget: () => target, getVelocity: () => velocity, isMoving: () => moving,
    setImmediate(v) {
      stop(); value = target = clamp(Number(v), min, max); velocity = 0; jumped = false;
      if (onUpdate) onUpdate(value, target, 0);
    },
    jump(v, nowMs = (typeof performance !== "undefined" ? performance.now() : Date.now())) {
      if (rafId && typeof cancelAnimationFrame === "function") { cancelAnimationFrame(rafId); rafId = 0; }
      const next = clamp(Number(v), min, max), dt = lastTs != null ? (nowMs - lastTs) / 1000 : 0;
      if (dt > 0 && dt <= 0.1) velocity = (next - value) / dt; else if (dt > 0.1) velocity = 0;
      value = target = next; lastTs = nowMs; moving = false; jumped = true;
      if (onUpdate) onUpdate(value, target, velocity);
      return value;
    },
    setTarget(v, nextOpts = null) {
      if (nextOpts) { phys = springPhysics({ ...opts, ...nextOpts }); if (nextOpts.velocity != null) velocity = Number(nextOpts.velocity); }
      target = clamp(Number(v), min, max);
      if ((prefersReducedMotion() && !nonMotion) || typeof requestAnimationFrame !== "function") {
        value = target; velocity = 0; moving = false; if (onUpdate) onUpdate(value, target, 0); return;
      }
      if (value === target && velocity === 0) { moving = false; return; }
      moving = true;
      if (!rafId) { if (!jumped) lastTs = null; rafId = requestAnimationFrame(tick); }
    },
    step(nowMs) { const res = stepAt(nowMs); if (onUpdate) onUpdate(value, target, velocity); return res; },
    stop,
  };
}

export function createCollapse(contentEl, opts = {}) {
  const initCollapsed = opts.collapsed != null ? Boolean(opts.collapsed) : opts.open != null ? !opts.open : false;
  const inner = h("div", { class: "hud-collapse-inner" }, contentEl);
  const outer = h("div", { class: "hud-collapse" + (initCollapsed ? " collapsed" : "") }, inner);
  let state = initCollapsed;
  outer.inert = state;
  return {
    el: outer, inner, isCollapsed: () => state, isOpen: () => !state,
    setCollapsed(next) { state = Boolean(next); outer.classList.toggle("collapsed", state); outer.inert = state; return state; },
    setOpen(next) { return !this.setCollapsed(!next); },
    toggle() { return this.setCollapsed(!state); },
  };
}

/** Unified sliding indicator primitive for segmented pills, tab underlines & vertical nav bars. */
export function attachSelectionIndicator(container, opts = {}) {
  const {
    variant = "underline", // "pill" | "underline" | "bar"
    orientation = variant === "bar" ? "vertical" : "horizontal",
    inset = variant === "pill" ? 0 : 6,
  } = opts;
  const cls = variant === "pill" ? "hud-seg-thumb" : variant === "bar" ? "hud-nav-indicator" : "hud-tab-indicator";
  const indicator = h("span", { class: cls, "aria-hidden": "true" });
  container.classList.add(variant === "pill" ? "has-thumb" : "has-indicator");
  container.prepend(indicator);

  let hasPos = false, lastTarget = null, rafId = 0;
  const sync = (targetEl = lastTarget, instant = false) => {
    if (targetEl) lastTarget = targetEl;
    const act = lastTarget;
    if (!act || act.offsetWidth <= 0 || act.offsetHeight <= 0) return;
    const noAnim = instant || !hasPos || prefersReducedMotion();
    if (noAnim) indicator.style.transition = "none";
    if (orientation === "vertical") {
      const hPx = Math.max(8, Math.round(act.offsetHeight - inset * 2));
      const yPx = Math.round(act.offsetTop + (act.offsetHeight - hPx) * 0.5);
      Object.assign(indicator.style, { height: `${hPx}px`, transform: `translate3d(0, ${yPx}px, 0)`, opacity: "1" });
    } else if (variant === "pill") {
      Object.assign(indicator.style, {
        width: `${Math.round(act.offsetWidth)}px`, height: `${Math.round(act.offsetHeight)}px`,
        transform: `translate3d(${Math.round(act.offsetLeft)}px, 0, 0)`, opacity: "1",
      });
    } else {
      const wPx = Math.max(10, Math.round(act.offsetWidth - inset * 2));
      const xPx = Math.round(act.offsetLeft + (act.offsetWidth - wPx) * 0.5);
      Object.assign(indicator.style, { width: `${wPx}px`, transform: `translate3d(${xPx}px, 0, 0)`, opacity: "1" });
    }
    if (noAnim) {
      hasPos = true;
      if (rafId) cancelAnimationFrame(rafId);
      if (typeof requestAnimationFrame === "function") {
        rafId = requestAnimationFrame(() => { rafId = 0; indicator.style.transition = ""; });
      } else {
        indicator.style.transition = "";
      }
    }
  };
  const unRO = observeResize(container, () => sync(lastTarget, true));
  return {
    el: indicator,
    update: sync,
    destroy() { if (rafId) cancelAnimationFrame(rafId); unRO(); indicator.remove(); },
  };
}

const _numState = new WeakMap();

/** Unified numeric transition primitive ("instant" | "tween" | "roll") calibrated to osu!lazer OutQuint RollingCounter. */
export function patchNumber(elNode, value, opts = {}) {
  if (!elNode) return;
  const num = Number(value);
  if (!Number.isFinite(num)) return;
  const {
    mode = "tween", format = null, prefix = "", suffix = "",
    decimals = 0, locale = true, duration = HUD_MOTION.numeric, easing = HUD_EASING.outQuint, animateInitial = false,
  } = opts;
  if (!elNode.classList.contains("hud-num")) elNode.classList.add("hud-num");
  const fmt = (v) => {
    if (format) return String(format(v));
    const fixed = decimals > 0 ? v.toFixed(decimals) : String(Math.round(v));
    const body = locale && decimals === 0 ? Math.round(v).toLocaleString() : fixed;
    return `${prefix}${body}${suffix}`;
  };
  let st = _numState.get(elNode);
  if (!st) {
    st = { current: num, target: num, rafId: 0, hasInit: false, rollRaf: 0 };
    _numState.set(elNode, st);
  }
  const reduced = prefersReducedMotion() || typeof requestAnimationFrame !== "function";
  if (mode === "instant" || reduced || (!st.hasInit && !animateInitial)) {
    if (st.rafId) { cancelAnimationFrame(st.rafId); st.rafId = 0; }
    st.current = st.target = num;
    st.hasInit = true;
    patchText(elNode, fmt(num));
    return;
  }
  if (Object.is(st.target, num)) return;
  const prevTarget = st.target;
  st.target = num;
  if (mode === "roll") {
    if (st.rafId) { cancelAnimationFrame(st.rafId); st.rafId = 0; }
    st.current = num;
    patchText(elNode, fmt(num));
    const cls = num >= prevTarget ? "hud-num-roll-up" : "hud-num-roll-down";
    elNode.classList.remove("hud-num-roll-up", "hud-num-roll-down");
    if (st.rollRaf) cancelAnimationFrame(st.rollRaf);
    st.rollRaf = requestAnimationFrame(() => { st.rollRaf = 0; elNode.classList.add(cls); });
    return;
  }
  if (st.rafId) { cancelAnimationFrame(st.rafId); st.rafId = 0; }
  const from = st.current, delta = num - from, startTs = performance.now(), dur = Math.max(16, Number(duration) || HUD_MOTION.numeric);
  const step = (now) => {
    const p = clamp((now - startTs) / dur, 0, 1);
    const v = p >= 1 ? num : from + delta * easing(p);
    st.current = v;
    patchText(elNode, fmt(v));
    if (p < 1) st.rafId = requestAnimationFrame(step);
    else st.rafId = 0;
  };
  st.rafId = requestAnimationFrame(step);
}

export function createSmoothValue(opts = {}) {
  if (opts.spring || opts.duration != null || opts.bounce != null) return createSpring(opts);
  const { min = -Infinity, max = Infinity, damping = 18, epsilon = 1e-4, onUpdate = null } = opts;
  let current = clamp(Number(opts.value ?? 0), min, max), target = current, rafId = 0, lastTs = 0;
  const stop = () => { if (rafId && typeof cancelAnimationFrame === "function") cancelAnimationFrame(rafId); rafId = 0; lastTs = 0; };
  const step = (ts) => {
    const dt = lastTs ? Math.min(0.05, (ts - lastTs) / 1000) : 1 / 60;
    lastTs = ts;
    current += (target - current) * (1 - Math.exp(-damping * dt));
    if (Math.abs(target - current) <= Math.max(epsilon, Math.abs(target) * 1e-4)) { current = target; rafId = 0; lastTs = 0; }
    else rafId = requestAnimationFrame(step);
    if (onUpdate) onUpdate(current, target);
  };
  return {
    get: () => current, getTarget: () => target,
    setImmediate(v) { stop(); current = target = clamp(Number(v), min, max); if (onUpdate) onUpdate(current, target); },
    setTarget(v) {
      target = clamp(Number(v), min, max);
      if (prefersReducedMotion() || typeof requestAnimationFrame !== "function") { current = target; if (onUpdate) onUpdate(current, target); return; }
      if (!rafId) rafId = requestAnimationFrame(step);
    },
    stop,
  };
}

const _flipAnims = new WeakMap();

export function animateFlip(targetEl, mutateFn, opts = {}) {
  const { duration = HUD_MOTION.panel, easing = "cubic-bezier(0.32, 0.72, 0, 1)" } = opts;
  if (!targetEl || typeof mutateFn !== "function") return;
  const cancelPrev = () => { const prev = _flipAnims.get(targetEl); if (prev) { prev.cancel(); _flipAnims.delete(targetEl); } };
  if (prefersReducedMotion() || typeof targetEl.animate !== "function") { cancelPrev(); mutateFn(); return; }
  const first = targetEl.getBoundingClientRect();
  cancelPrev();
  mutateFn();
  const last = targetEl.getBoundingClientRect();
  if (first.width < 1 || first.height < 1 || last.width < 1 || last.height < 1) return;
  const dx = first.left - last.left, dy = first.top - last.top, sx = first.width / last.width, sy = first.height / last.height;
  if (Math.abs(dx) < 0.5 && Math.abs(dy) < 0.5 && Math.abs(sx - 1) < 0.005 && Math.abs(sy - 1) < 0.005) return;
  const anim = targetEl.animate(
    [{ transformOrigin: "top left", transform: `translate(${dx}px, ${dy}px) scale(${sx}, ${sy})` }, { transformOrigin: "top left", transform: "none" }],
    { duration, easing },
  );
  _flipAnims.set(targetEl, anim);
  anim.onfinish = anim.oncancel = () => { if (_flipAnims.get(targetEl) === anim) _flipAnims.delete(targetEl); };
}

export function createFrameScheduler() {
  const tasks = new Map(), visMap = new WeakMap(), visUnsubs = new Map();
  let seq = 0, rafId = 0, running = false, lastGlobalTs = 0;

  const isVisible = (t) => !t.el || (t.el.isConnected && !t.el.closest?.(".collapsed, .hud-hidden-el, [inert]") && visMap.get(t.el) !== false);
  const kick = () => {
    if (!running || rafId || tasks.size === 0 || (typeof document !== "undefined" && document.hidden) || typeof requestAnimationFrame !== "function") return;
    lastGlobalTs = 0;
    rafId = requestAnimationFrame(loop);
  };
  const loop = (now) => {
    rafId = 0;
    if (!running || (typeof document !== "undefined" && document.hidden)) return;
    const globalDt = lastGlobalTs ? Math.min(0.05, (now - lastGlobalTs) / 1000) : 1 / 60;
    lastGlobalTs = now;
    for (const t of tasks.values()) {
      if (t.paused || (t.dirtyOnly && !t.dirty) || !isVisible(t)) continue;
      if (t.minIntervalMs > 0 && t.lastRunTs && now - t.lastRunTs < t.minIntervalMs) continue;
      const dt = t.lastRunTs ? Math.min(0.1, (now - t.lastRunTs) / 1000) : globalDt;
      t.lastRunTs = now; t.dirty = false; t.run(dt, now);
    }
    if (running && tasks.size > 0) rafId = requestAnimationFrame(loop);
  };
  const onVis = () => {
    if (typeof document === "undefined") return;
    if (document.hidden) { if (rafId && typeof cancelAnimationFrame === "function") cancelAnimationFrame(rafId); rafId = 0; }
    else kick();
  };
  if (typeof document !== "undefined") document.addEventListener("visibilitychange", onVis);

  return {
    add(opts = {}) {
      const id = opts.id ?? `task-${++seq}`;
      const task = {
        id, el: opts.el || null, minIntervalMs: opts.fps > 0 ? 1000 / opts.fps : 0,
        dirtyOnly: Boolean(opts.dirtyOnly), dirty: true, paused: Boolean(opts.paused), lastRunTs: 0, run: opts.run,
      };
      if (task.el) {
        visMap.set(task.el, true);
        visUnsubs.set(id, observeVisibility(task.el, (v) => visMap.set(task.el, v)));
      }
      tasks.set(id, task);
      if (running) kick();
      return {
        id,
        markDirty() { task.dirty = true; kick(); },
        pause() { task.paused = true; },
        resume() { task.paused = false; task.lastRunTs = 0; kick(); },
        setFps(fps) { task.minIntervalMs = fps > 0 ? 1000 / fps : 0; },
        remove() { visUnsubs.get(id)?.(); visUnsubs.delete(id); tasks.delete(id); },
      };
    },
    start() { running = true; kick(); },
    stop() { running = false; if (rafId && typeof cancelAnimationFrame === "function") cancelAnimationFrame(rafId); rafId = 0; },
    size: () => tasks.size,
    destroy() {
      this.stop();
      for (const u of visUnsubs.values()) u();
      visUnsubs.clear();
      if (typeof document !== "undefined") document.removeEventListener("visibilitychange", onVis);
      tasks.clear();
    },
  };
}

export function isDiscreteWheelEvent(e) {
  if (!e || e.ctrlKey || e.metaKey || e.shiftKey) return false;
  if (e.deltaMode === 1 || e.deltaMode === 2) return Math.abs(e.deltaY || 0) > 0;
  const dy = Number(e.deltaY || 0), dx = Number(e.deltaX || 0);
  return Math.abs(dy) >= 40 && Math.abs(dx) === 0 && Number.isInteger(dy);
}

export function createWheelSpring(opts = {}) {
  const slowSec = Number(opts.wheelSlow ?? 0.10), takeSec = Number(opts.wheelTake ?? 0.025);
  const settlePx = Number(opts.settle ?? 0.25), stillPxPerSec = Number(opts.still ?? 8);
  const slow = -1 / slowSec, quick = -1 / takeSec;
  let position = 0, to = 0, velocity = 0, updatedMs = null, lastTurnMs = null, moving = false;
  const limit = () => { const b = Math.abs(to - position) / takeSec; velocity = clamp(velocity, -b, b); };

  return {
    get position() { return position; }, get target() { return to; },
    get velocity() { return velocity; }, get remaining() { return moving ? to - position : 0; },
    isMoving: () => moving,
    sync(pos, nowMs = null) { position = to = pos; velocity = 0; updatedMs = nowMs; moving = false; },
    clampTarget(lo, hi) { to = clamp(to, lo, hi); limit(); },
    turn(delta, nowMs) {
      if (!delta) return;
      if (!moving) { position = to; velocity = 0; updatedMs = nowMs; }
      lastTurnMs = nowMs;
      if ((to - position) * delta < 0) { to = position + delta; velocity = 0; } else to += delta;
      const glide = (to - position) / slowSec;
      if (velocity * Math.sign(glide) < Math.abs(glide)) velocity = glide;
      limit();
      moving = to !== position || velocity !== 0;
    },
    carry(sinceMs, vel) { updatedMs = sinceMs; if (vel) { velocity = vel; limit(); } },
    step(nowMs) {
      if (!moving) return { delta: 0, position, moving: false };
      if (updatedMs == null) updatedMs = nowMs;
      const dt = Math.min(0.05, (nowMs - updatedMs) / 1000);
      if (dt <= 0) return { delta: 0, position, moving: true };
      updatedMs = nowMs;
      const x = position - to, b = (velocity - slow * x) / (quick - slow), a = x - b;
      const es = Math.exp(slow * dt), eq = Math.exp(quick * dt), next = to + a * es + b * eq;
      velocity = slow * a * es + quick * b * eq;
      let delta = next - position; position = next;
      if (Math.abs(to - position) <= settlePx && Math.abs(velocity) <= stillPxPerSec) {
        delta += to - position; position = to; velocity = 0; moving = false;
      }
      return { delta, position, moving };
    },
    quietMs: (nowMs) => (lastTurnMs != null ? Math.max(0, nowMs - lastTurnMs) : 0),
    cancel() { position = to = velocity = 0; updatedMs = lastTurnMs = null; moving = false; },
  };
}

export function createElasticOverscroll(opts = {}) {
  const resistance = Number(opts.resistance ?? 0.4), response = Number(opts.response ?? 0.7), dampingRatio = Number(opts.dampingRatio ?? 1.0);
  const omega = (2 * Math.PI) / response, stiffness = omega * omega, damping = 2 * dampingRatio * omega;
  let offset = 0, velocity = 0, travel = 0, limit = Number(opts.limit ?? 240);
  let updatedMs = 0, touchMs = 0, touched = false, held = false, tracked = 0, previous = 0;
  let speed = 0, sampledMs = 0, lastPhase = "notch", coasting = false, resting = true;

  const firstSpan = (p) => (p === "notch" ? 0.12 : 1 / 60);
  const band = (d) => (!d || limit <= 0 ? 0 : Math.sign(d) * ((limit * resistance * Math.abs(d)) / (limit + resistance * Math.abs(d))));
  const unband = (o) => {
    if (!o || limit <= 0 || resistance <= 0) return 0;
    const dist = Math.min(Math.abs(o), limit * 0.99);
    return Math.sign(o) * ((limit * dist) / (resistance * (limit - dist)));
  };
  const release = () => { held = touched = false; travel = 0; velocity = clamp(tracked, -1200, 1200); };
  const settle = () => { offset = velocity = travel = tracked = 0; held = touched = false; };
  const meet = (delta) => {
    let sp = -speed;
    if (sp * delta <= 0) sp = delta / firstSpan(lastPhase);
    sp *= resistance;
    if (!(velocity * delta > 0 && Math.abs(velocity) >= Math.abs(sp))) velocity = sp;
  };
  const integrate = (dt) => {
    for (let rem = dt; rem > 0;) {
      const step = Math.min(rem, 1 / 240);
      velocity += (-stiffness * offset - damping * velocity) * step;
      offset += velocity * step;
      rem -= step;
    }
    if (limit > 0 && Math.abs(offset) > limit) { offset = Math.sign(offset) * limit; if (velocity * offset > 0) velocity = 0; }
  };

  return {
    get offset() { return offset; }, get velocity() { return velocity; }, band, unband,
    observe(delta, phase = "notch", nowMs = updatedMs) {
      if (phase !== "momentum") coasting = false;
      if (!delta) return;
      const gap = sampledMs ? (nowMs - sampledMs) / 1000 : Infinity;
      if (!sampledMs || gap > 0.1 || gap < 0 || delta * speed < 0 || (phase === "notch" && lastPhase !== "notch")) speed = delta / firstSpan(phase);
      else speed += (delta / Math.max(gap, 1 / 120) - speed) * 0.5;
      sampledMs = nowMs; lastPhase = phase;
    },
    lift() { if (held) release(); },
    add(delta, maxLimit = limit, phase = "notch") {
      if (maxLimit <= 0) { this.reset(); return delta; }
      limit = maxLimit;
      if (!delta) return 0;
      const outward = offset === 0 || offset * delta > 0;
      if (phase === "direct") {
        coasting = false;
        if (!held) { travel = unband(offset); velocity = tracked = 0; previous = offset; }
        held = touched = true;
        const next = travel + delta;
        if (travel !== 0 && next * travel <= 0) { settle(); return next; }
        travel = next; offset = band(next); return 0;
      }
      if (phase === "momentum") {
        if (held) release();
        if (!outward) { if (velocity * offset > 0) velocity = 0; return delta; }
        if (coasting) return 0;
        coasting = true; meet(delta); return 0;
      }
      coasting = false;
      if (held) release();
      if (!outward) { if (velocity * offset > 0) velocity = 0; return delta; }
      meet(delta); return 0;
    },
    stretchWheel(delta, vel, maxLimit = limit, nowMs = updatedMs) {
      if (Math.abs(offset) > maxLimit) { this.lift(); this.step(nowMs, true); return; }
      const prev = offset; settle(); limit = maxLimit;
      const room = Math.max(0, limit - Math.abs(prev)), denom = Math.max(limit, 1);
      const frac = -Math.expm1(-(Math.abs(delta) * resistance) / denom);
      offset = prev + Math.sign(delta) * room * frac;
      velocity = vel * resistance * (room / denom) * (1 - frac);
      updatedMs = nowMs; lastPhase = "notch"; coasting = resting = false;
    },
    step(nowMs, animate = !prefersReducedMotion()) {
      if (!animate) { settle(); resting = true; return { offset: 0, moving: false }; }
      let dt = updatedMs && nowMs > updatedMs ? Math.min((nowMs - updatedMs) / 1000, 0.05) : 0;
      if (resting) dt = Math.min(dt, 1 / 60);
      const prevUpd = updatedMs;
      if (!prevUpd || nowMs > prevUpd) updatedMs = nowMs;
      resting = false;
      if (touched) { touched = false; touchMs = prevUpd && prevUpd < nowMs ? prevUpd : nowMs; }
      if (held) {
        if (nowMs - touchMs < 90) {
          if (dt > 0) tracked += ((offset - previous) / dt - tracked) * 0.5;
          previous = offset;
          return { offset, moving: true };
        }
        tracked = 0; release();
      }
      if (offset !== 0 || velocity !== 0) integrate(dt);
      if (Math.abs(offset) <= 0.25 && Math.abs(velocity) <= 8) { offset = velocity = 0; resting = true; return { offset: 0, moving: false }; }
      return { offset, moving: true };
    },
    reset() { settle(); updatedMs = touchMs = previous = speed = sampledMs = 0; coasting = false; resting = true; },
  };
}

function hasInnerScrollConsumer(container, node, dy) {
  for (let n = node instanceof Element ? node : null; n && n !== container; n = n.parentElement) {
    if (n.matches?.(".hud-ng, .hud-cgraph, .hud-knob, .hud-timeline, .hud-xypad, .hud-curve-wrap, textarea, select")) return true;
    if (n.scrollHeight > n.clientHeight + 2) {
      const cs = getComputedStyle(n);
      if (cs.overflowY === "auto" || cs.overflowY === "scroll") {
        const maxI = n.scrollHeight - n.clientHeight;
        if ((dy > 0 && n.scrollTop < maxI - 1) || (dy < 0 && n.scrollTop > 1) || cs.overscrollBehaviorY === "contain") return true;
      }
    }
  }
  return false;
}

export function attachSmoothScroll(container, opts = {}) {
  if (!container || container.__hudSmoothScroll) return container?.__hudSmoothScroll || { destroy() {}, sync() {} };
  const useExp = opts.mode === "exp" || (opts.stiffness != null && opts.wheelSlow == null && opts.wheelTake == null && opts.mode !== "spring");
  const { stiffness = 22, stepScale = 1.0, maxBoost = 1.65, epsilon = 0.5 } = opts;
  const spring = createWheelSpring({ wheelSlow: opts.wheelSlow ?? 0.10, wheelTake: opts.wheelTake ?? 0.025, settle: opts.settle ?? 0.25, still: opts.still ?? 8 });
  let cur = container.scrollTop, target = cur, lastApplied = cur, rafId = 0, lastFrameTs = 0, lastWheelTs = 0, streak = 0, lastDir = 0;

  const stop = () => {
    if (rafId) { cancelAnimationFrame(rafId); rafId = 0; }
    cur = target = lastApplied = container.scrollTop;
    spring.sync(cur, 0); streak = 0;
  };
  const step = (now) => {
    rafId = 0;
    const dt = lastFrameTs ? Math.min(0.05, Math.max(0.001, (now - lastFrameTs) / 1000)) : 1 / 60;
    lastFrameTs = now;
    if (Math.abs(container.scrollTop - lastApplied) > 2.5) { stop(); return; }
    const maxS = Math.max(0, container.scrollHeight - container.clientHeight);
    if (!useExp) {
      spring.clampTarget(0, maxS);
      const res = spring.step(now);
      cur = lastApplied = clamp(res.position, 0, maxS);
      target = clamp(spring.target, 0, maxS);
      container.scrollTop = cur;
      if (res.moving) rafId = requestAnimationFrame(step);
      return;
    }
    target = clamp(target, 0, maxS);
    const diff = target - cur;
    if (Math.abs(diff) <= epsilon) { cur = lastApplied = container.scrollTop = target; return; }
    cur += diff * (1 - Math.exp(-stiffness * dt));
    lastApplied = container.scrollTop = cur;
    rafId = requestAnimationFrame(step);
  };
  const onWheel = (e) => {
    if (e.defaultPrevented || prefersReducedMotion()) return;
    if (!isDiscreteWheelEvent(e)) { if (rafId) stop(); return; }
    const maxS = Math.max(0, container.scrollHeight - container.clientHeight);
    if (maxS <= 1) return;
    const rawDelta = e.deltaY * (e.deltaMode === 1 ? 32 : e.deltaMode === 2 ? container.clientHeight * 0.85 : 1);
    if (hasInnerScrollConsumer(container, e.target, rawDelta)) return;
    const dir = Math.sign(rawDelta), activeT = useExp ? target : spring.target;
    if ((dir > 0 && container.scrollTop >= maxS - 0.5 && activeT >= maxS - 0.5) || (dir < 0 && container.scrollTop <= 0.5 && activeT <= 0.5)) return;
    e.preventDefault();
    const now = performance.now();
    if (!rafId) { cur = target = lastApplied = container.scrollTop; lastFrameTs = now; spring.sync(cur, now); }
    streak = (now - lastWheelTs < 115 && dir === lastDir) ? Math.min(6, streak + 1) : 0;
    lastWheelTs = now; lastDir = dir;
    const stepDelta = rawDelta * stepScale * (1 + Math.min(streak * 0.12, maxBoost - 1));
    if (!useExp) {
      if (dir !== 0 && spring.remaining * dir < 0) streak = 0;
      spring.turn(stepDelta, now); spring.clampTarget(0, maxS); target = spring.target;
    } else {
      if (dir !== 0 && Math.sign(target - cur) === -dir) { target = cur; streak = 0; }
      target = clamp(target + stepDelta, 0, maxS);
    }
    if (!rafId) { lastFrameTs = now; rafId = requestAnimationFrame(step); }
  };
  const onDown = () => { if (rafId) stop(); };
  const onKey = (e) => { if (rafId && ["PageUp", "PageDown", "Home", "End", "ArrowUp", "ArrowDown", "Space"].includes(e.code)) stop(); };
  container.addEventListener("wheel", onWheel, { passive: false });
  container.addEventListener("pointerdown", onDown, { passive: true });
  window.addEventListener("keydown", onKey, { passive: true });
  return (container.__hudSmoothScroll = {
    sync: stop,
    destroy() {
      stop();
      container.removeEventListener("wheel", onWheel);
      container.removeEventListener("pointerdown", onDown);
      window.removeEventListener("keydown", onKey);
      delete container.__hudSmoothScroll;
    },
  });
}

/**
 * Reusable scroll-feed primitive combining:
 *  1) Automatic bottom infinite-scroll loading (IntersectionObserver + scroll fallback + error retry)
 *  2) Elastic top wheel/drag overshoot-to-refresh (rubber-band curve + analytical spring physics + top-settle guard)
 */
export function attachScrollFeed(scrollEl, opts = {}) {
  if (!scrollEl) return { sync() {}, triggerRefresh() { return Promise.resolve(); }, setDoneText() {}, getState: () => ({}), destroy() {} };
  if (scrollEl.__hudScrollFeed) scrollEl.__hudScrollFeed.destroy();

  const {
    contentEl = null,
    hasMore = () => false,
    onLoadMore = null,
    onRefresh = null,
    smoothScroll = true,
    rootMarginPx = 280,
    threshold = 52,
    maxPull = 96,
    resistance = 0.78,
    holdHeight = 46,
    settleGuardMs = 220,
    wheelReleaseMs = 240,
    wheelCommitMs = 150,
    minRefreshMs = 260,
    doneHoldMs = 340,
  } = opts;
  const labels = {
    pull: "继续上滑或下拉刷新",
    release: "松开刷新",
    armedWheel: "松手即刻刷新",
    refreshing: "正在刷新…",
    refreshed: "已刷新",
    refreshError: "刷新失败",
    loadingMore: "正在加载更多…",
    loadError: "加载失败",
    retry: "重试",
    moreHint: "",
    ...(opts.labels || {}),
  };

  let doneText = String(opts.doneText || "");
  let destroyed = false;
  let ptrState = "idle"; // "idle" | "pulling" | "armed" | "refreshing" | "done" | "error"
  let ptrInputMode = "wheel"; // "wheel" | "drag"
  let pullOffset = 0;
  let wheelTravel = 0;
  let wheelTimer = 0;
  let settleTimer = 0;
  let lastNonTopMs = -Infinity;
  let lastWheelEventMs = -Infinity;
  let wheelGestureBlocked = false;
  let drag = null;
  let suppressClickUntil = 0;
  let refreshing = false;
  let loadingMore = false;
  let loadError = false;
  let noGrowthCount = 0;
  let checkRaf = 0;

  scrollEl.classList.add("hud-scroll-feed", "hud-scroll");
  const ownsSmoothScroll = smoothScroll && !scrollEl.__hudSmoothScroll;
  const smoothHandle = ownsSmoothScroll ? attachSmoothScroll(scrollEl) : scrollEl.__hudSmoothScroll || null;

  const overscroll = createElasticOverscroll({ limit: maxPull, resistance });
  const maxTravel = overscroll.unband(maxPull * 0.96);

  // ---------------- Top Overshoot Indicator ----------------
  let ptrEl = null, ptrPill = null, ptrText = null;
  if (onRefresh) {
    const ringSvg = svgEl("svg", { viewBox: "0 0 16 16", class: "hud-ptr-svg", "aria-hidden": "true" },
      svgEl("circle", { class: "hud-ptr-track", cx: "8", cy: "8", r: "5.6" }),
      svgEl("circle", { class: "hud-ptr-arc", cx: "8", cy: "8", r: "5.6" }),
    );
    const checkIc = createIcon("check", { size: 14, className: "hud-ptr-check" });
    ptrText = el("span", "hud-ptr-label", labels.pull);
    ptrPill = h("div", { class: "hud-ptr-pill" }, ringSvg, checkIc, ptrText);
    ptrEl = h("div", { class: "hud-ptr-head", "aria-live": "polite" }, ptrPill);
    scrollEl.prepend(ptrEl);
  }

  // ---------------- Bottom Auto-Load Sentinel / Footer ----------------
  let footEl = null, footSpin = null, footLabel = null, footRetryBtn = null, io = null;
  if (onLoadMore) {
    footSpin = svgEl("svg", { viewBox: "0 0 20 20", class: "hud-spinner-svg hud-feed-spin", "aria-hidden": "true" },
      svgEl("circle", { cx: "10", cy: "10", r: "7.5", fill: "none", stroke: "currentColor", "stroke-width": "2", opacity: "0.2" }),
      svgEl("path", { d: "M10 2.5A7.5 7.5 0 0 1 17.5 10", fill: "none", stroke: "currentColor", "stroke-width": "2", "stroke-linecap": "round" }),
    );
    footLabel = el("span", "hud-feed-label", "");
    footRetryBtn = h("button", { type: "button", class: "hud-btn xs hud-feed-retry", text: labels.retry, onClick: () => { loadError = false; noGrowthCount = 0; triggerLoadMore(); } });
    footEl = h("div", { class: "hud-feed-foot", dataset: { state: "hidden" } }, footSpin, footLabel, footRetryBtn);
    scrollEl.append(footEl);
  }

  const getShiftTargets = () => (contentEl ? [contentEl] : Array.from(scrollEl.children).filter((c) => c !== ptrEl));

  const applyPullVisual = (rawY) => {
    const y = (rawY < 0.25 && ptrState === "idle") ? 0 : clamp(rawY, 0, maxPull + 12);
    pullOffset = y;
    const targets = getShiftTargets();
    const tf = y > 0 ? `translate3d(0, ${y.toFixed(2)}px, 0)` : "";
    for (const node of targets) node.style.transform = tf;
    if (ptrEl) {
      const visible = y > 0.5 || ptrState !== "idle";
      const settled = ptrState === "refreshing" || ptrState === "done" || ptrState === "error";
      ptrEl.classList.toggle("is-visible", visible);
      ptrEl.style.setProperty("--hud-ptr-y", `${y.toFixed(2)}px`);
      ptrEl.style.setProperty("--hud-ptr-p", settled ? "1" : clamp(y / Math.max(1, threshold), 0, 1).toFixed(3));
    }
  };

  const syncPtrUi = () => {
    if (!ptrPill || !ptrText) return;
    ptrPill.classList.toggle("is-armed", ptrState === "armed");
    ptrPill.classList.toggle("is-refreshing", ptrState === "refreshing");
    ptrPill.classList.toggle("is-done", ptrState === "done");
    ptrPill.classList.toggle("is-error", ptrState === "error");
    const txt = ptrState === "refreshing" ? labels.refreshing
      : ptrState === "done" ? labels.refreshed
      : ptrState === "error" ? labels.refreshError
      : ptrState === "armed" ? (ptrInputMode === "drag" ? labels.release : labels.armedWheel)
      : labels.pull;
    patchText(ptrText, txt);
  };

  const pullSpring = createSpring({
    value: 0, min: 0, max: maxPull + 12, duration: 0.26, bounce: 0.14,
    onUpdate(v) { applyPullVisual(v); },
  });

  const setPullTarget = (v, snapBack = false) => {
    pullSpring.setTarget(v, snapBack
      ? { duration: 0.24, bounce: 0 }
      : { duration: 0.20, bounce: 0.14 });
  };

  const clearWheelTimer = () => { if (wheelTimer) { clearTimeout(wheelTimer); wheelTimer = 0; } };
  const clearSettleTimer = () => { if (settleTimer) { clearTimeout(settleTimer); settleTimer = 0; } };

  const syncFootUi = () => {
    if (!footEl) return;
    const more = Boolean(hasMore());
    let st = "hidden";
    if (loadingMore) st = "loading";
    else if (loadError) st = "error";
    else if (more) st = "idle";
    else if (doneText) st = "done";
    footEl.dataset.state = st;
    if (st === "loading") patchText(footLabel, labels.loadingMore);
    else if (st === "error") patchText(footLabel, labels.loadError);
    else if (st === "done") patchText(footLabel, doneText);
    else if (st === "idle") patchText(footLabel, labels.moreHint);
    else patchText(footLabel, "");
  };

  const triggerLoadMore = async () => {
    if (destroyed || !onLoadMore || loadingMore || refreshing || loadError || !hasMore()) return;
    if (scrollEl.clientHeight <= 0) return;
    const prevHeight = scrollEl.scrollHeight;
    loadingMore = true;
    syncFootUi();
    try {
      await onLoadMore();
      const grew = scrollEl.scrollHeight > prevHeight + 4;
      noGrowthCount = grew ? 0 : noGrowthCount + 1;
    } catch {
      loadError = true;
    } finally {
      loadingMore = false;
      syncFootUi();
      if (!destroyed && !loadError && hasMore() && noGrowthCount < 2) {
        scheduleCheckLoadMore();
      }
    }
  };

  const checkLoadMore = () => {
    if (destroyed || !onLoadMore || loadingMore || refreshing || loadError || !hasMore()) return;
    if (scrollEl.clientHeight <= 0) return;
    const remaining = scrollEl.scrollHeight - scrollEl.scrollTop - scrollEl.clientHeight;
    if (remaining <= rootMarginPx) triggerLoadMore();
  };

  const scheduleCheckLoadMore = () => {
    if (checkRaf || destroyed || !onLoadMore) return;
    checkRaf = requestAnimationFrame(() => { checkRaf = 0; checkLoadMore(); });
  };

  const commitRefresh = async () => {
    if (destroyed || !onRefresh || refreshing) return;
    refreshing = true;
    wheelTravel = 0;
    clearWheelTimer();
    clearSettleTimer();
    ptrState = "refreshing";
    syncPtrUi();
    pullSpring.setTarget(holdHeight, { duration: 0.28, bounce: 0.18 });
    const started = performance.now();
    let ok = true;
    try {
      await onRefresh();
    } catch {
      ok = false;
    }
    if (destroyed) return;
    const elapsed = performance.now() - started;
    if (elapsed < minRefreshMs) {
      await new Promise((r) => setTimeout(r, minRefreshMs - elapsed));
    }
    if (destroyed) return;
    ptrState = ok ? "done" : "error";
    syncPtrUi();
    const holdAfter = ok ? doneHoldMs : 780;
    settleTimer = setTimeout(() => {
      settleTimer = 0;
      if (destroyed) return;
      ptrState = "idle";
      refreshing = false;
      noGrowthCount = 0;
      loadError = false;
      syncPtrUi();
      setPullTarget(0, true);
      syncFootUi();
      scheduleCheckLoadMore();
    }, holdAfter);
  };

  // ---------------- Event Handlers ----------------
  const onScroll = () => {
    if (scrollEl.scrollTop > 2) lastNonTopMs = performance.now();
    if (onLoadMore) scheduleCheckLoadMore();
  };

  const onWheel = (e) => {
    if (!onRefresh || destroyed || e.ctrlKey || e.metaKey || e.shiftKey) return;
    const rawDelta = e.deltaY * (e.deltaMode === 1 ? 32 : e.deltaMode === 2 ? scrollEl.clientHeight * 0.85 : 1);
    if (!rawDelta) return;
    if (hasInnerScrollConsumer(scrollEl, e.target, rawDelta)) return;

    const now = performance.now();
    const gap = now - lastWheelEventMs;
    lastWheelEventMs = now;
    if (gap > 160) wheelGestureBlocked = false;

    if (scrollEl.scrollTop > 1.5) {
      lastNonTopMs = now;
      if (rawDelta < 0) wheelGestureBlocked = true;
      return;
    }

    if (refreshing || ptrState === "done" || ptrState === "error") {
      if (rawDelta < 0) e.preventDefault();
      return;
    }

    // Reversing an active pull with downward wheel collapses cleanly before scrolling
    if (rawDelta > 0) {
      if (wheelTravel > 0 || pullOffset > 0.5) {
        e.preventDefault();
        clearWheelTimer();
        wheelTravel = Math.max(0, wheelTravel - rawDelta * 1.15);
        if (wheelTravel <= 0.5) {
          wheelTravel = 0;
          ptrState = "idle";
          syncPtrUi();
          setPullTarget(0, true);
        } else {
          const banded = overscroll.band(wheelTravel);
          ptrState = banded >= threshold ? "armed" : "pulling";
          syncPtrUi();
          setPullTarget(banded, false);
        }
      } else {
        wheelGestureBlocked = false;
      }
      return;
    }

    // Upward wheel at top (scrollTop <= 1.5): guard against fast scroll-to-top inertia
    if (wheelGestureBlocked || (now - lastNonTopMs) < settleGuardMs) {
      wheelGestureBlocked = true;
      return;
    }

    e.preventDefault();
    smoothHandle?.sync?.();
    const discrete = isDiscreteWheelEvent(e);
    const gain = Math.min(Math.abs(rawDelta), discrete ? 140 : 120) * (discrete ? 0.76 : 0.62);
    wheelTravel = Math.min(maxTravel, wheelTravel + gain);
    const banded = overscroll.band(wheelTravel);
    ptrInputMode = "wheel";
    ptrState = banded >= threshold ? "armed" : "pulling";
    syncPtrUi();
    setPullTarget(banded, false);

    clearWheelTimer();
    wheelTimer = setTimeout(() => {
      wheelTimer = 0;
      if (destroyed || refreshing) return;
      if (ptrState === "armed" || pullOffset >= threshold * 0.95) {
        commitRefresh();
      } else {
        wheelTravel = 0;
        ptrState = "idle";
        syncPtrUi();
        setPullTarget(0, true);
      }
    }, ptrState === "armed" ? wheelCommitMs : wheelReleaseMs);
  };

  const DRAG_EXCLUDE = "button, a, input, textarea, select, [contenteditable], .hud-btn, .hud-sel-trigger, .hud-slider, .hud-knob, .hud-vnav-item, .hud-tab, .hud-seg-opt, canvas, [draggable='true'], pre, code";

  const endDrag = (commit) => {
    window.removeEventListener("pointermove", onPointerMove);
    window.removeEventListener("pointerup", onPointerUp);
    window.removeEventListener("pointercancel", onPointerCancel);
    scrollEl.classList.remove("is-ptr-dragging");
    if (drag?.active) {
      try { if (scrollEl.hasPointerCapture?.(drag.id)) scrollEl.releasePointerCapture(drag.id); } catch {}
      suppressClickUntil = performance.now() + 260;
      if (commit && pullOffset >= threshold) {
        commitRefresh();
      } else {
        ptrState = "idle";
        syncPtrUi();
        setPullTarget(0, true);
      }
    }
    drag = null;
  };

  const onPointerMove = (e) => {
    if (!drag || e.pointerId !== drag.id || destroyed) return;
    const dx = e.clientX - drag.startX, dy = e.clientY - drag.startY;
    if (!drag.active) {
      if (scrollEl.scrollTop > 1.5 || dy < -6 || Math.abs(dx) > Math.max(14, Math.abs(dy) * 1.1)) {
        endDrag(false);
        return;
      }
      if (dy >= 10 && dy > Math.abs(dx) * 1.3) {
        drag.active = true;
        ptrInputMode = "drag";
        wheelTravel = 0;
        clearWheelTimer();
        scrollEl.classList.add("is-ptr-dragging");
        try { window.getSelection?.()?.removeAllRanges?.(); } catch {}
        try { scrollEl.setPointerCapture?.(drag.id); } catch {}
      } else {
        return;
      }
    }
    if (e.cancelable) e.preventDefault();
    const banded = overscroll.band(Math.max(0, dy - 10) * 1.15);
    pullSpring.jump(banded);
    ptrState = banded >= threshold ? "armed" : "pulling";
    syncPtrUi();
  };

  const onPointerUp = (e) => { if (drag && e.pointerId === drag.id) endDrag(true); };
  const onPointerCancel = (e) => { if (drag && e.pointerId === drag.id) endDrag(false); };

  const onPointerDown = (e) => {
    if (!onRefresh || destroyed || refreshing || ptrState === "done" || ptrState === "error") return;
    if (e.pointerType === "mouse" && e.button !== 0) return;
    if (scrollEl.scrollTop > 1.5) return;
    if (e.pointerType === "mouse") {
      const rect = scrollEl.getBoundingClientRect();
      if (scrollEl.clientWidth > 0 && (e.clientX - rect.left) >= scrollEl.clientWidth) return;
      if (e.target instanceof Element && e.target.closest(DRAG_EXCLUDE)) return;
    } else if (e.target instanceof Element && e.target.closest("input, textarea, select, [contenteditable], .hud-slider, .hud-knob, canvas")) {
      return;
    }
    drag = { id: e.pointerId, type: e.pointerType, startX: e.clientX, startY: e.clientY, active: false };
    window.addEventListener("pointermove", onPointerMove, { passive: false });
    window.addEventListener("pointerup", onPointerUp, { passive: true });
    window.addEventListener("pointercancel", onPointerCancel, { passive: true });
  };

  const onDragStart = (e) => {
    if (drag && !(e.target instanceof Element && e.target.closest("[draggable='true']"))) e.preventDefault();
  };

  const onClickCapture = (e) => {
    if (performance.now() < suppressClickUntil) {
      e.preventDefault();
      e.stopPropagation();
    }
  };

  scrollEl.addEventListener("scroll", onScroll, { passive: true });
  if (onRefresh) {
    scrollEl.addEventListener("wheel", onWheel, { capture: true, passive: false });
    scrollEl.addEventListener("pointerdown", onPointerDown, { passive: true });
    scrollEl.addEventListener("dragstart", onDragStart);
    scrollEl.addEventListener("click", onClickCapture, { capture: true });
  }
  if (onLoadMore && footEl && typeof IntersectionObserver === "function") {
    io = new IntersectionObserver((entries) => {
      if (entries.some((en) => en.isIntersecting)) checkLoadMore();
    }, { root: scrollEl, rootMargin: `0px 0px ${rootMarginPx}px 0px`, threshold: 0 });
    io.observe(footEl);
  }

  syncFootUi();

  const handle = {
    sync() {
      if (destroyed) return;
      loadError = false;
      noGrowthCount = 0;
      syncFootUi();
      scheduleCheckLoadMore();
    },
    setDoneText(nextText) {
      doneText = String(nextText || "");
      syncFootUi();
    },
    triggerRefresh() {
      return commitRefresh();
    },
    getState: () => ({ ptrState, pullOffset, refreshing, loadingMore, loadError }),
    destroy() {
      if (destroyed) return;
      destroyed = true;
      clearWheelTimer();
      clearSettleTimer();
      if (checkRaf) { cancelAnimationFrame(checkRaf); checkRaf = 0; }
      endDrag(false);
      pullSpring.stop();
      applyPullVisual(0);
      scrollEl.removeEventListener("scroll", onScroll);
      if (onRefresh) {
        scrollEl.removeEventListener("wheel", onWheel, { capture: true });
        scrollEl.removeEventListener("pointerdown", onPointerDown);
        scrollEl.removeEventListener("dragstart", onDragStart);
        scrollEl.removeEventListener("click", onClickCapture, { capture: true });
      }
      io?.disconnect();
      ptrEl?.remove();
      footEl?.remove();
      if (ownsSmoothScroll) smoothHandle?.destroy?.();
      scrollEl.classList.remove("hud-scroll-feed", "is-ptr-dragging");
      delete scrollEl.__hudScrollFeed;
    },
  };
  return (scrollEl.__hudScrollFeed = handle);
}

export function createVirtualList(opts = {}) {
  const { rowHeight = 24, overscan = 4, emptyText = "暂无条目", renderRow = null, className = "", smoothScroll = true } = opts;
  let items = Array.isArray(opts.items) ? opts.items : [], viewportH = 200, lastStart = -1, lastEnd = -1, scrollQueued = false;
  const spacer = el("div", "hud-vlist-spacer");
  const emptyEl = el("div", "hud-vlist-empty", emptyText);
  const root = h("div", { class: "hud-vlist hud-scroll" + (className ? ` ${className}` : "") }, spacer, emptyEl);
  const pool = [];

  const render = (force = false) => {
    const total = items.length;
    emptyEl.style.display = total === 0 ? "block" : "none";
    spacer.style.height = `${total * rowHeight}px`;
    if (total === 0) { for (const r of pool) r.style.display = "none"; lastStart = lastEnd = -1; return; }
    const vis = Math.max(1, Math.ceil(viewportH / rowHeight));
    const start = Math.max(0, Math.floor(root.scrollTop / rowHeight) - overscan);
    const end = Math.min(total - 1, start + vis + overscan * 2);
    if (!force && start === lastStart && end === lastEnd) return;
    lastStart = start; lastEnd = end;
    const needed = end - start + 1;
    while (pool.length < needed) {
      const row = h("div", { class: "hud-vlist-row", style: { height: `${rowHeight}px`, display: "none" } });
      spacer.append(row); pool.push(row);
    }
    for (let i = 0; i < pool.length; i++) {
      const row = pool[i];
      if (i < needed) {
        const idx = start + i;
        row.style.display = "flex";
        row.style.transform = `translateY(${idx * rowHeight}px)`;
        row.dataset.index = String(idx);
        if (renderRow) renderRow(row, items[idx], idx); else patchText(row, items[idx]);
      } else row.style.display = "none";
    }
  };
  root.addEventListener("scroll", () => {
    if (scrollQueued) return;
    scrollQueued = true;
    requestAnimationFrame(() => { scrollQueued = false; render(false); });
  }, { passive: true });
  const unRO = observeResize(root, (cr) => { if (cr.height > 0 && Math.abs(cr.height - viewportH) > 1) { viewportH = cr.height; render(true); } });
  const smoothHandle = smoothScroll ? attachSmoothScroll(root) : null;
  requestAnimationFrame(() => { if (root.clientHeight > 0) viewportH = root.clientHeight; render(true); });

  return {
    el: root,
    setItems(next) { items = Array.isArray(next) ? next : []; render(true); },
    refresh() { render(true); },
    scrollToIndex(idx, align = "nearest") {
      const top = clamp(idx, 0, Math.max(0, items.length - 1)) * rowHeight;
      if (align === "start") root.scrollTop = top;
      else if (align === "center") root.scrollTop = Math.max(0, top - viewportH * 0.5 + rowHeight * 0.5);
      else if (top < root.scrollTop) root.scrollTop = top;
      else if (top + rowHeight > root.scrollTop + viewportH) root.scrollTop = top + rowHeight - viewportH;
      smoothHandle?.sync(); render(true);
    },
    getStats: () => ({ total: items.length, domNodes: pool.length, start: lastStart, end: lastEnd }),
    destroy() { unRO(); smoothHandle?.destroy(); },
  };
}

/**
 * Thumbnail-first responsive visual card grid for mixed media/video/bookmark/talk/document/asset feeds.
 * Eliminates pure-text single-column vertical list slop on wide screens, provides graceful poster fallback
 * when an item has no thumbnail, and optionally composes directly with attachScrollFeed (infinite scroll + top pull refresh).
 */
export function createVisualCardGrid(opts = {}) {
  const {
    minWidth = 210,
    aspectRatio = "16 / 10",
    fit = "cover",
    emptyText = "暂无条目",
    emptyIcon = "image",
    className = "",
    getItem = null,
    renderOverlay = null,
    onSelect = null,
    onOpen = null,
    hasMore = null,
    onLoadMore = null,
    onRefresh = null,
    doneText = "",
    feedLabels = null,
    smoothScroll = true,
  } = opts;

  let rawItems = Array.isArray(opts.items) ? [...opts.items] : [];
  let selectedId = opts.selectedId ?? null;
  let emptyCaption = String(emptyText || "暂无条目");

  const grid = el("div", "hud-vcard-grid");
  const emptyWrap = h("div", { class: "hud-vcard-empty hud-hidden-el" },
    h("div", { class: "hud-vcard-empty-icon" }, createIcon(emptyIcon, 22)),
    el("div", "hud-vcard-empty-text", emptyCaption),
  );
  const root = h("div", {
    class: "hud-vcard-scroll hud-scroll" + (className ? ` ${className}` : ""),
  }, grid, emptyWrap);
  root.style.setProperty("--hud-vcard-min-w", `${Math.max(132, Number(minWidth) || 210)}px`);
  root.style.setProperty("--hud-vcard-ar", String(aspectRatio || "16 / 10"));

  const normalize = (raw, idx) => {
    const it = typeof getItem === "function" ? (getItem(raw, idx) || {}) : (raw || {});
    return {
      id: it.id != null ? String(it.id) : String(idx),
      title: String(it.title ?? it.name ?? ""),
      subtitle: String(it.subtitle ?? it.sub ?? it.author ?? ""),
      meta: String(it.meta ?? ""),
      thumb: it.thumb ?? it.thumbUrl ?? it.cover ?? "",
      icon: it.icon || emptyIcon || "image",
      badge: it.badge ? String(it.badge) : "",
      badgeTone: it.badgeTone ? String(it.badgeTone) : "",
      corner: it.corner ? String(it.corner) : "",
      cornerTone: it.cornerTone ? String(it.cornerTone) : "",
      tooltip: String(it.tooltip ?? it.title ?? ""),
      alt: String(it.alt ?? it.title ?? ""),
    };
  };

  const makeFallbackPoster = (it) => h("div", { class: "hud-vcard-placeholder" },
    createIcon(it.icon, 22),
    it.badge ? el("span", "hud-vcard-placeholder-tag", it.badge) : null,
  );

  const buildCard = (raw, idx) => {
    const it = normalize(raw, idx);
    const media = el("div", "hud-vcard-media" + (fit === "contain" ? " is-contain" : ""));
    if (it.thumb) {
      const img = h("img", { class: "hud-vcard-img", src: it.thumb, alt: it.alt, loading: "lazy", decoding: "async" });
      img.addEventListener("load", () => img.classList.add("is-loaded"), { once: true });
      if (img.complete && img.naturalWidth > 0) img.classList.add("is-loaded");
      img.addEventListener("error", () => {
        img.remove();
        if (!media.querySelector(".hud-vcard-placeholder")) media.prepend(makeFallbackPoster(it));
      }, { once: true });
      media.append(img);
    } else {
      media.append(makeFallbackPoster(it));
    }
    if (it.badge && it.thumb) {
      media.append(el("span", "hud-vcard-badge hud-pill" + (it.badgeTone ? ` tone-${it.badgeTone}` : ""), it.badge));
    }
    if (it.corner) {
      media.append(el("span", "hud-vcard-corner hud-pill" + (it.cornerTone ? ` tone-${it.cornerTone}` : ""), it.corner));
    }
    if (typeof renderOverlay === "function") renderOverlay(media, it, raw, idx);

    const body = h("div", { class: "hud-vcard-body" },
      h("div", { class: "hud-vcard-title", title: it.tooltip, text: it.title || it.id }),
      (it.subtitle || it.meta)
        ? h("div", { class: "hud-vcard-sub" },
          el("span", "hud-truncate", it.subtitle),
          it.meta ? el("span", "hud-vcard-meta hud-num", it.meta) : null)
        : null,
    );
    const card = h("article", {
      class: "hud-vcard" + (selectedId != null && String(selectedId) === it.id ? " is-selected" : ""),
      tabindex: "0",
      dataset: { cardId: it.id, cardIndex: String(idx) },
    }, media, body);
    return card;
  };

  const syncSelection = () => {
    const want = selectedId != null ? String(selectedId) : null;
    for (const c of grid.children) c.classList.toggle("is-selected", want !== null && c.dataset.cardId === want);
  };

  const renderAll = () => {
    const frag = document.createDocumentFragment();
    for (let i = 0; i < rawItems.length; i++) frag.append(buildCard(rawItems[i], i));
    grid.replaceChildren(frag);
    emptyWrap.classList.toggle("hud-hidden-el", rawItems.length > 0);
    feed?.sync();
  };

  const appendOnly = (more) => {
    if (!Array.isArray(more) || !more.length) { feed?.sync(); return; }
    const start = rawItems.length;
    rawItems.push(...more);
    const frag = document.createDocumentFragment();
    for (let i = 0; i < more.length; i++) frag.append(buildCard(more[i], start + i));
    grid.append(frag);
    emptyWrap.classList.toggle("hud-hidden-el", rawItems.length > 0);
    feed?.sync();
  };

  grid.addEventListener("click", (e) => {
    if (e.target instanceof Element && e.target.closest("button, a, input")) return;
    const card = e.target instanceof Element ? e.target.closest(".hud-vcard") : null;
    if (!card) return;
    const idx = Number(card.dataset.cardIndex);
    selectedId = card.dataset.cardId;
    syncSelection();
    onSelect?.(rawItems[idx], idx, card);
  });
  grid.addEventListener("dblclick", (e) => {
    if (e.target instanceof Element && e.target.closest("button, a, input")) return;
    const card = e.target instanceof Element ? e.target.closest(".hud-vcard") : null;
    if (!card) return;
    const idx = Number(card.dataset.cardIndex);
    onOpen?.(rawItems[idx], idx, card);
  });
  grid.addEventListener("keydown", (e) => {
    if (e.key !== "Enter" && e.key !== " ") return;
    const card = e.target instanceof Element ? e.target.closest(".hud-vcard") : null;
    if (!card) return;
    e.preventDefault();
    const idx = Number(card.dataset.cardIndex);
    if (e.key === "Enter" && onOpen) onOpen(rawItems[idx], idx, card);
    else { selectedId = card.dataset.cardId; syncSelection(); onSelect?.(rawItems[idx], idx, card); }
  });

  const feed = (onLoadMore || onRefresh)
    ? attachScrollFeed(root, {
      contentEl: grid,
      hasMore: hasMore || (() => false),
      onLoadMore,
      onRefresh,
      doneText,
      labels: feedLabels || undefined,
      smoothScroll,
    })
    : (smoothScroll ? { _smooth: attachSmoothScroll(root), sync() {}, setDoneText() {}, destroy() { this._smooth?.destroy?.(); } } : null);

  renderAll();

  return {
    el: root, grid, feed,
    setItems(next) { rawItems = Array.isArray(next) ? [...next] : []; renderAll(); },
    appendItems(more) { appendOnly(more); },
    getItems: () => rawItems,
    setSelected(id) { selectedId = id != null ? String(id) : null; syncSelection(); },
    getSelected: () => selectedId,
    setCardWidth(px) { root.style.setProperty("--hud-vcard-min-w", `${Math.max(132, Number(px) || 210)}px`); },
    setEmptyText(t) { emptyCaption = String(t || ""); const elT = emptyWrap.querySelector(".hud-vcard-empty-text"); if (elT) patchText(elT, emptyCaption); },
    destroy() { feed?.destroy?.(); grid.replaceChildren(); },
  };
}

export function isEditableElement(node) {
  if (!node) return false;
  if (node.isContentEditable || node.tagName === "TEXTAREA") return true;
  return node.tagName === "INPUT" && ["text", "search", "number", "email", "url", "password"].includes((node.type || "text").toLowerCase());
}

const parseHexColor = (hex) => {
  const m = /^#?([0-9a-f]{6})$/i.exec((hex || "").trim());
  if (!m) return null;
  const n = parseInt(m[1], 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
};
const relativeLuminance = (r, g, b) => {
  const f = (c) => { const s = c / 255; return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4); };
  return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
};
const syncRangeVisual = (inp) => {
  const min = Number(inp.min ?? 0), max = Number(inp.max ?? 100);
  const pct = max > min ? clamp(((Number(inp.value ?? min) - min) / (max - min)) * 100, 0, 100) : 0;
  inp.style.setProperty("--hud-pct", `${pct.toFixed(2)}%`);
};

const IS_MAC = typeof navigator !== "undefined" && /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent || "");
export function formatShortcut(str) {
  if (!str || !IS_MAC) return str || "";
  return str.replace(/Ctrl\+/gi, "⌘").replace(/Alt\+/gi, "⌥").replace(/Shift\+/gi, "⇧").replace(/\bDel\b/gi, "⌫");
}

function openInlineNumberEdit(anchorEl, { value, min, max, step, onCommit }) {
  if (anchorEl.dataset.editing === "1") return;
  anchorEl.dataset.editing = "1";
  const exactW = Math.max(26, Math.ceil(anchorEl.getBoundingClientRect().width));
  const inp = h("input", {
    type: "number", class: "hud-inline-edit", style: { width: `${exactW}px` },
    min: Number.isFinite(min) ? String(min) : undefined,
    max: Number.isFinite(max) ? String(max) : undefined,
    step: Number.isFinite(step) ? String(step) : undefined,
    value: String(Number(value)),
  });
  const prevDisplay = anchorEl.style.display;
  anchorEl.style.display = "none";
  anchorEl.after(inp);
  inp.focus(); inp.select();
  let done = false;
  const finish = (commit) => {
    if (done) return;
    done = true; delete anchorEl.dataset.editing; anchorEl.style.display = prevDisplay;
    const raw = Number(inp.value); inp.remove();
    if (commit && Number.isFinite(raw) && onCommit) onCommit(raw);
  };
  inp.addEventListener("keydown", (e) => {
    if (e.key === "Enter") { e.preventDefault(); finish(true); }
    else if (e.key === "Escape") { e.preventDefault(); finish(false); }
    e.stopPropagation();
  });
  inp.addEventListener("blur", () => finish(true));
}

const clearBrowserSelection = () => { try { const s = window.getSelection?.(); if (s && s.rangeCount > 0) s.removeAllRanges(); } catch {} };

export const HUD_ACCENT_PRESETS = Object.freeze({
  cyan: "#38bdf8",
  gold: "#f5b942",
  sakura: "#f48fb1",
  emerald: "#34d399",
  slate: "#818cf8",
  blue: "#2563eb",
});

const ACCENT_INLINE_KEYS = [
  "--hud-accent", "--hud-accent-2", "--hud-accent-fg", "--hud-accent-on",
  "--hud-accent-bg", "--hud-accent-bg-strong", "--hud-accent-border", "--hud-section-title", "--hud-focus-ring",
];

/** Pure OKLCH parametric accent generator: keeps chosen --hud-accent faithful while adapting text tokens for Day/Night APCA contrast. */
export function computeAccentPalette(hexOrColor, { light = false, accent2Hex = null } = {}) {
  const parsed = parseColor(hexOrColor, null);
  if (!parsed || !Number.isFinite(parsed.r) || !Number.isFinite(parsed.g) || !Number.isFinite(parsed.b)) return null;
  const rawRgb = [Math.round(parsed.r * 255), Math.round(parsed.g * 255), Math.round(parsed.b * 255)];
  const lch = srgbToOklch(parsed.r, parsed.g, parsed.b);
  const hDeg = Number.isFinite(lch.H) ? lch.H : 220;
  const toRgb255 = (L, C, H) => {
    const c = oklchToSrgb(clamp(L, 0.05, 0.98), Math.max(0, C), H);
    return [Math.round(c.r * 255), Math.round(c.g * 255), Math.round(c.b * 255)];
  };
  const rgbCss = (rgb) => `rgb(${rgb[0]}, ${rgb[1]}, ${rgb[2]})`;
  const rgbaCss255 = (rgb, a) => `rgba(${rgb[0]}, ${rgb[1]}, ${rgb[2]}, ${a})`;

  // Preserve exact picked color unless near-invisible against the Day (near-white) or Night (near-black) surface
  const needsGuard = light ? lch.L > 0.89 : lch.L < 0.30;
  const mainL = needsGuard ? (light ? 0.86 : 0.34) : lch.L;
  const mainRgb = needsGuard ? toRgb255(mainL, lch.C, hDeg) : rawRgb;
  const secRgb = toRgb255(clamp(mainL + (light ? -0.02 : 0.02), 0.28, 0.86), lch.C * 0.94, (hDeg + 24) % 360);
  // Adapt ONLY text-on-surface tokens minimally for APCA contrast; keep section titles calm neutral ink
  const fgRgb = light
    ? (lch.L <= 0.50 ? mainRgb : toRgb255(0.49, lch.C, hDeg))
    : (lch.L >= 0.74 ? mainRgb : toRgb255(0.75, lch.C, hDeg));
  const titleRgb = light
    ? toRgb255(0.20, Math.min(lch.C * 0.08, 0.015), hDeg)
    : toRgb255(0.95, Math.min(lch.C * 0.08, 0.015), hDeg);
  const onColor = relativeLuminance(mainRgb[0], mainRgb[1], mainRgb[2]) > 0.36 ? "#14161f" : "#ffffff";

  return {
    "--hud-accent": rgbCss(mainRgb),
    "--hud-accent-2": accent2Hex || rgbCss(secRgb),
    "--hud-accent-fg": rgbCss(fgRgb),
    "--hud-accent-on": onColor,
    "--hud-accent-bg": rgbaCss255(mainRgb, light ? 0.11 : 0.16),
    "--hud-accent-bg-strong": rgbaCss255(mainRgb, light ? 0.20 : 0.26),
    "--hud-accent-border": rgbaCss255(mainRgb, light ? 0.28 : 0.32),
    "--hud-section-title": rgbCss(titleRgb),
    "--hud-focus-ring": `0 0 0 2px ${rgbaCss255(mainRgb, light ? 0.30 : 0.36)}`,
  };
}

export function applyAccentColor(hex, accent2Hex = null, { emit = true } = {}) {
  if (typeof document === "undefined") return null;
  const root = document.documentElement;
  const isLight = root.dataset.hudTheme === "light";
  const pal = computeAccentPalette(hex, { light: isLight, accent2Hex });
  if (!pal) return null;
  root.dataset.hudAccent = String(hex);
  for (const [k, v] of Object.entries(pal)) root.style.setProperty(k, v);
  if (emit) window?.dispatchEvent?.(new CustomEvent("hud-theme-change", { detail: { theme: root.dataset.hudTheme || "dark", accent: String(hex) } }));
  return pal;
}

export function computePressScale(width, press = 1, { maxSinkPx = 3, maxRatio = 0.032 } = {}) {
  return press <= 0.001 ? 1 : 1 - Math.min(maxRatio, maxSinkPx / Math.max(Number(width) || 1, 1)) * clamp(press, 0, 1);
}
export function attachPressSink(targetEl) { targetEl?.classList?.add("hud-pressable"); return targetEl; }

let _lastPointerPos = null, _activePressEl = null;
const _clearActivePress = () => {
  if (!_activePressEl) return;
  delete _activePressEl.dataset.hudPressing;
  _activePressEl.style.removeProperty("--hud-press-scale");
  _activePressEl = null;
};
if (typeof window !== "undefined") {
  window.addEventListener("pointerdown", (e) => {
    _lastPointerPos = { x: e.clientX, y: e.clientY };
    if (e.button !== 0 || prefersReducedMotion() || document.documentElement?.hasAttribute("data-hud-interacting")) return;
    const hit = e.target instanceof Element ? e.target.closest(".hud-btn, .hud-pressable") : null;
    if (!hit || hit.disabled || hit.getAttribute("aria-disabled") === "true") return;
    _clearActivePress();
    hit.style.setProperty("--hud-press-scale", computePressScale(hit.offsetWidth || hit.getBoundingClientRect().width || 1, 1).toFixed(4));
    hit.dataset.hudPressing = "1";
    _activePressEl = hit;
  }, { capture: true, passive: true });
  for (const ev of ["pointerup", "pointercancel"]) window.addEventListener(ev, _clearActivePress, { capture: true, passive: true });
  window.addEventListener("blur", _clearActivePress, { passive: true });
}

export const HUD_FONT_PRESETS = Object.freeze({
  default: Object.freeze({
    id: "default",
    label: "光学西文 + Sarasa 优先",
    sans: "'Inter', 'Segoe UI Variable Text', 'Segoe UI', -apple-system, BlinkMacSystemFont, 'Sarasa UI SC', 'Sarasa Gothic SC', 'PingFang SC', 'HarmonyOS Sans SC', 'MiSans', 'Noto Sans SC', 'Microsoft YaHei UI', 'Microsoft YaHei', system-ui, sans-serif",
    mono: "'JetBrains Mono', 'Sarasa Mono SC', 'Sarasa Term SC', 'Cascadia Mono', 'Maple Mono NF CN', ui-monospace, SFMono-Regular, Consolas, monospace",
  }),
  sarasa: Object.freeze({
    id: "sarasa",
    label: "Sarasa 更纱黑体全栈",
    sans: "'Sarasa UI SC', 'Sarasa Gothic SC', 'Segoe UI Variable Text', 'PingFang SC', 'Noto Sans SC', 'Microsoft YaHei UI', system-ui, sans-serif",
    mono: "'Sarasa Mono SC', 'Sarasa Term SC', 'JetBrains Mono', 'Cascadia Mono', 'Maple Mono NF CN', ui-monospace, SFMono-Regular, Consolas, monospace",
  }),
  modern: Object.freeze({
    id: "modern",
    label: "现代全字重混排 (Noto / PingFang)",
    sans: "'Inter', 'Segoe UI Variable Text', 'Segoe UI', -apple-system, BlinkMacSystemFont, 'PingFang SC', 'HarmonyOS Sans SC', 'MiSans', 'Noto Sans SC', 'Microsoft YaHei UI', 'Microsoft YaHei', 'Sarasa UI SC', system-ui, sans-serif",
    mono: "'JetBrains Mono', 'Cascadia Mono', 'Maple Mono NF CN', 'Sarasa Mono SC', 'Sarasa Term SC', ui-monospace, SFMono-Regular, Consolas, monospace",
  }),
  rounded: Object.freeze({
    id: "rounded",
    label: "柔和圆体 (思源柔黑)",
    sans: "'Inter', 'Segoe UI Variable Text', -apple-system, BlinkMacSystemFont, 'Resource Han Rounded CN', 'PingFang SC', 'Noto Sans SC', 'Microsoft YaHei UI', system-ui, sans-serif",
    mono: "'Maple Mono NF CN', 'JetBrains Mono', 'Sarasa Mono SC', 'Cascadia Mono', ui-monospace, SFMono-Regular, Consolas, monospace",
  }),
});

/** Detects OS platform, logical/physical screen resolution, fractional DPR & display tier (compact/standard/qhd/uhd). */
export function detectDisplayProfile(win = typeof window !== "undefined" ? window : null) {
  const nav = win?.navigator || (typeof navigator !== "undefined" ? navigator : null);
  const rawPlat = String(nav?.userAgentData?.platform || nav?.platform || nav?.userAgent || "").toLowerCase();
  const os = /win/.test(rawPlat) ? "windows" : /mac|iphone|ipad|ios/.test(rawPlat) ? "macos" : "linux";
  const dpr = Math.max(0.5, Number(win?.devicePixelRatio) || 1);
  const screenWidth = Math.max(0, Math.round(Number(win?.screen?.width ?? win?.innerWidth ?? 0)));
  const screenHeight = Math.max(0, Math.round(Number(win?.screen?.height ?? win?.innerHeight ?? 0)));
  const physicalWidth = Math.round(screenWidth * dpr);
  const physicalHeight = Math.round(screenHeight * dpr);
  const fractionalDpr = Math.abs(dpr - Math.round(dpr)) > 0.01;
  let tier = "standard";
  if (screenWidth >= 2300 || (physicalWidth >= 3400 && screenWidth >= 1920 && dpr <= 1.55)) tier = "uhd";
  else if (physicalWidth >= 2400 && physicalHeight >= 1300) tier = "qhd";
  else if (screenWidth > 0 && screenWidth <= 1366 && screenHeight > 0 && screenHeight <= 800) tier = "compact";
  return { os, dpr, screenWidth, screenHeight, physicalWidth, physicalHeight, fractionalDpr, tier };
}

let _dprWatchCleanup = null;
let _manualDisplayTier = false;
function watchDisplayDprChanges() {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function" || _dprWatchCleanup) return;
  let mq = null;
  const rebind = () => {
    if (mq) { try { mq.removeEventListener("change", onChange); } catch {} }
    const dpr = window.devicePixelRatio || 1;
    mq = window.matchMedia(`(resolution: ${dpr}dppx)`);
    mq.addEventListener?.("change", onChange);
  };
  const onChange = () => {
    rebind();
    if (!_manualDisplayTier) applyTypography({ autoDetect: true });
  };
  rebind();
  _dprWatchCleanup = () => { if (mq) { try { mq.removeEventListener("change", onChange); } catch {} } _dprWatchCleanup = null; };
}

/**
 * Applies selectable font stack preset / custom stacks, optical font scale & automatic OS/resolution display tier.
 * Accepts a preset name ("default" | "sarasa" | "modern" | "rounded") or { preset, sans, mono, scale, display, autoDetect }.
 */
export function applyTypography(presetOrOpts = {}) {
  const opts = typeof presetOrOpts === "string" ? { preset: presetOrOpts } : (presetOrOpts || {});
  const profile = detectDisplayProfile();
  if (typeof document === "undefined") return profile;
  const root = document.documentElement;
  root.dataset.hudOs = profile.os;

  if (opts.display !== undefined) {
    _manualDisplayTier = Boolean(opts.display && opts.display !== "auto");
    if (!opts.display || opts.display === "auto" || opts.display === "standard") {
      if (opts.display === "auto") {
        if (profile.tier === "standard") delete root.dataset.hudDisplay;
        else root.dataset.hudDisplay = profile.tier;
      } else {
        delete root.dataset.hudDisplay;
      }
    } else {
      root.dataset.hudDisplay = String(opts.display);
    }
  } else if (opts.autoDetect !== false && !_manualDisplayTier) {
    if (profile.tier === "standard") delete root.dataset.hudDisplay;
    else root.dataset.hudDisplay = profile.tier;
    watchDisplayDprChanges();
  }

  if (opts.preset !== undefined) {
    const p = String(opts.preset || "default");
    if (p === "default" || !(p in HUD_FONT_PRESETS)) delete root.dataset.hudFont;
    else root.dataset.hudFont = p;
    if (!opts.sans) root.style.removeProperty("--hud-font");
    if (!opts.mono) root.style.removeProperty("--hud-mono");
  }
  if (typeof opts.sans === "string" && opts.sans.trim()) root.style.setProperty("--hud-font", opts.sans.trim());
  if (typeof opts.mono === "string" && opts.mono.trim()) root.style.setProperty("--hud-mono", opts.mono.trim());
  if (opts.scale !== undefined) {
    const sc = Number(opts.scale);
    if (!Number.isFinite(sc) || sc <= 0 || Math.abs(sc - 1) < 0.001) root.style.removeProperty("--hud-font-scale");
    else root.style.setProperty("--hud-font-scale", String(clamp(sc, 0.85, 1.35)));
  }

  window?.dispatchEvent?.(new CustomEvent("hud-typography-change", {
    detail: {
      preset: root.dataset.hudFont || "default",
      display: root.dataset.hudDisplay || "standard",
      os: profile.os,
      profile,
    },
  }));
  return profile;
}

export function applyDensity(mode = "default") {
  if (typeof document === "undefined") return;
  const root = document.documentElement;
  if (!mode || mode === "default") delete root.dataset.hudDensity;
  else root.dataset.hudDensity = String(mode);
  window?.dispatchEvent?.(new CustomEvent("hud-density-change", { detail: { density: root.dataset.hudDensity || "default" } }));
}

export function applyMaterial(mode = "solid") {
  if (typeof document === "undefined") return;
  const root = document.documentElement;
  const next = mode === "crystal" || mode === "frosted" ? mode : "solid";
  if (next === "solid") delete root.dataset.hudMaterial;
  else root.dataset.hudMaterial = next;
  window?.dispatchEvent?.(new CustomEvent("hud-material-change", { detail: { material: next } }));
  window?.dispatchEvent?.(new CustomEvent("hud-theme-change", { detail: { theme: root.dataset.hudTheme || "gold", material: next } }));
}

export function applyTheme(nameOrTokens, customOverridesOrOpts = null, maybeOpts = null) {
  let customOverrides = null, revealOpts = maybeOpts && typeof maybeOpts === "object" ? maybeOpts : null;
  if (customOverridesOrOpts && typeof customOverridesOrOpts === "object") {
    const isOpts = ["animate", "x", "y", "originEl", "feather", "duration"].some((k) => k in customOverridesOrOpts);
    if (isOpts) revealOpts = customOverridesOrOpts; else customOverrides = customOverridesOrOpts;
  }
  const commit = () => {
    const root = document.documentElement;
    if (typeof nameOrTokens === "string") {
      if (nameOrTokens === "light" || nameOrTokens === "day") {
        root.dataset.hudTheme = "light";
        if (root.dataset.hudAccent) applyAccentColor(root.dataset.hudAccent, null, { emit: false });
        else for (const k of ACCENT_INLINE_KEYS) root.style.removeProperty(k);
      } else if (nameOrTokens === "dark" || nameOrTokens === "night" || nameOrTokens === "default") {
        delete root.dataset.hudTheme;
        if (root.dataset.hudAccent) applyAccentColor(root.dataset.hudAccent, null, { emit: false });
        else for (const k of ACCENT_INLINE_KEYS) root.style.removeProperty(k);
      } else if (nameOrTokens in HUD_ACCENT_PRESETS) {
        delete root.dataset.hudTheme;
        applyAccentColor(HUD_ACCENT_PRESETS[nameOrTokens], null, { emit: false });
      } else {
        for (const k of ACCENT_INLINE_KEYS) root.style.removeProperty(k);
        root.dataset.hudTheme = nameOrTokens;
      }
    } else if (nameOrTokens && typeof nameOrTokens === "object") {
      for (const k of ACCENT_INLINE_KEYS) root.style.removeProperty(k);
      customOverrides = nameOrTokens;
    }
    if (customOverrides && typeof customOverrides === "object") {
      for (const [k, v] of Object.entries(customOverrides)) root.style.setProperty(k.startsWith("--") ? k : `--hud-${k}`, v);
    }
    window.dispatchEvent(new CustomEvent("hud-theme-change", { detail: { theme: root.dataset.hudTheme || "dark", accent: root.dataset.hudAccent || "" } }));
  };

  const hasOrigin = revealOpts?.originEl || typeof revealOpts?.x === "number" || Boolean(_lastPointerPos);
  if (typeof document === "undefined" || revealOpts?.animate === false || prefersReducedMotion() || !hasOrigin || typeof document.startViewTransition !== "function") {
    commit(); return;
  }
  let ox = window.innerWidth * 0.5, oy = window.innerHeight * 0.5;
  if (typeof revealOpts?.x === "number" && typeof revealOpts?.y === "number") { ox = revealOpts.x; oy = revealOpts.y; }
  else if (revealOpts?.originEl instanceof Element) { const r = revealOpts.originEl.getBoundingClientRect(); ox = r.left + r.width * 0.5; oy = r.top + r.height * 0.5; }
  else if (_lastPointerPos) { ox = _lastPointerPos.x; oy = _lastPointerPos.y; }

  const duration = Number(revealOpts?.duration ?? 460), easing = revealOpts?.easing || "cubic-bezier(0.42, 0.02, 0.74, 0.22)";
  const maxR = Math.hypot(Math.max(ox, window.innerWidth - ox), Math.max(oy, window.innerHeight - oy)) + 24;
  const root = document.documentElement;
  root.classList.add("hud-theme-revealing");
  try {
    const vt = document.startViewTransition(() => commit());
    vt.ready.then(() => {
      root.animate({ clipPath: [`circle(0px at ${Math.round(ox)}px ${Math.round(oy)}px)`, `circle(${Math.ceil(maxR)}px at ${Math.round(ox)}px ${Math.round(oy)}px)`] }, { duration, easing, pseudoElement: "::view-transition-new(root)" });
      if (revealOpts?.feather !== 0) {
        const size = Math.ceil(maxR * 2);
        const wave = h("div", { class: "hud-theme-wave", style: { width: `${size}px`, height: `${size}px`, left: `${Math.round(ox - maxR)}px`, top: `${Math.round(oy - maxR)}px` } });
        document.body.append(wave);
        wave.animate([{ transform: "scale(0.01)", opacity: 0.75 }, { transform: "scale(0.55)", opacity: 0.45, offset: 0.65 }, { transform: "scale(1.04)", opacity: 0 }], { duration, easing, fill: "forwards" }).onfinish = () => wave.remove();
      }
    }).catch(() => {});
    vt.finished.finally(() => root.classList.remove("hud-theme-revealing"));
  } catch { root.classList.remove("hud-theme-revealing"); commit(); }
}

export function enableWheelSelect(sel) {
  if (!sel || sel.__hudWheelBound) return sel;
  sel.__hudWheelBound = true;
  sel.addEventListener("wheel", (e) => {
    if (sel.options.length <= 1 || sel.disabled) return;
    e.preventDefault(); e.stopPropagation();
    const next = clamp(sel.selectedIndex + (e.deltaY > 0 ? 1 : -1), 0, sel.options.length - 1);
    if (next !== sel.selectedIndex) { sel.selectedIndex = next; sel.dispatchEvent(new Event("change", { bubbles: true })); }
  }, { passive: false });
  return sel;
}

export function enableHScroll(elNode, opts = {}) {
  if (!elNode || elNode.__hudHScrollBound) return elNode;
  elNode.__hudHScrollBound = true;
  const { drag = true, clickIntoView = true, dragThreshold = 5 } = opts;
  elNode.classList.add("hud-hscroll");
  elNode.addEventListener("wheel", (e) => {
    if (e.ctrlKey || elNode.scrollWidth <= elNode.clientWidth + 1) return;
    if (e.target?.closest?.("select, .hud-select-btn")) return;
    if (Math.abs(e.deltaX) >= Math.abs(e.deltaY)) return;
    const unit = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? elNode.clientWidth : 1;
    const before = elNode.scrollLeft;
    elNode.scrollLeft += e.deltaY * unit;
    if (elNode.scrollLeft !== before) e.preventDefault();
  }, { passive: false });

  if (drag) {
    let pid = -1, startX = 0, startScroll = 0, dragging = false, suppressClick = false;
    elNode.addEventListener("pointerdown", (e) => {
      if (e.button !== 0 || e.pointerType === "touch") return;
      if (e.target?.closest?.("select, input, textarea, .hud-select-btn")) return;
      if (elNode.scrollWidth <= elNode.clientWidth + 1) return;
      pid = e.pointerId; startX = e.clientX; startScroll = elNode.scrollLeft; dragging = false;
    });
    elNode.addEventListener("pointermove", (e) => {
      if (e.pointerId !== pid) return;
      const dx = e.clientX - startX;
      if (!dragging && Math.abs(dx) > dragThreshold) {
        dragging = true;
        try { elNode.setPointerCapture(pid); } catch { /* noop */ }
        elNode.classList.add("hud-hscroll-dragging");
      }
      if (dragging) elNode.scrollLeft = startScroll - dx;
    });
    const endDrag = (e) => {
      if (e.pointerId !== pid) return;
      if (dragging) {
        suppressClick = true;
        elNode.classList.remove("hud-hscroll-dragging");
        if (elNode.hasPointerCapture?.(pid)) { try { elNode.releasePointerCapture(pid); } catch { /* noop */ } }
      }
      pid = -1; dragging = false;
    };
    elNode.addEventListener("pointerup", endDrag);
    elNode.addEventListener("pointercancel", endDrag);
    elNode.addEventListener("click", (e) => {
      if (suppressClick) { suppressClick = false; e.preventDefault(); e.stopPropagation(); return; }
      if (clickIntoView) {
        const b = e.target?.closest?.("button");
        if (b && elNode.contains(b)) b.scrollIntoView?.({ inline: "nearest", block: "nearest", behavior: "smooth" });
      }
    }, true);
  }
  return elNode;
}

const activeInteractions = new Map();
let interactionSeq = 0;

export function beginInteraction(mode = "drag") {
  const token = ++interactionSeq;
  activeInteractions.set(token, mode);
  clearBrowserSelection();
  document.documentElement.dataset.hudInteracting = mode;
  return token;
}

export function endInteraction(token) {
  activeInteractions.delete(token);
  if (activeInteractions.size === 0) delete document.documentElement.dataset.hudInteracting;
  else document.documentElement.dataset.hudInteracting = Array.from(activeInteractions.values()).pop();
}

export function attachDragSession(target, opts = {}) {
  const { mode = "drag", button = 0, threshold = 0, shouldStart = null, onStart = null, onMove = null, onEnd = null, onCancel = null } = opts;
  const onDown = (e) => {
    if ((button !== null && e.button !== button) || (shouldStart && !shouldStart(e))) return;
    const startX = e.clientX, startY = e.clientY, pointerId = e.pointerId;
    let started = false, lockToken = null;
    const ctx = { startX, startY, lastX: startX, lastY: startY, dx: 0, dy: 0, stepX: 0, stepY: 0, event: e };
    const startNow = (ev) => {
      started = true; lockToken = beginInteraction(mode);
      try { target.setPointerCapture(pointerId); } catch {}
      ctx.event = ev; onStart?.(ctx, ev);
    };
    if (threshold <= 0) { e.preventDefault(); startNow(e); }
    const cleanup = () => {
      window.removeEventListener("pointermove", onMoveEv); window.removeEventListener("pointerup", onUp);
      window.removeEventListener("pointercancel", onCancelEv); window.removeEventListener("keydown", onKey);
      if (lockToken !== null) { endInteraction(lockToken); lockToken = null; }
      try { if (target.hasPointerCapture?.(pointerId)) target.releasePointerCapture(pointerId); } catch {}
    };
    const onMoveEv = (ev) => {
      if (ev.pointerId !== pointerId) return;
      const dx = ev.clientX - startX, dy = ev.clientY - startY;
      if (!started) { if (Math.hypot(dx, dy) < threshold) return; startNow(ev); }
      ev.preventDefault(); clearBrowserSelection();
      ctx.stepX = ev.clientX - ctx.lastX; ctx.stepY = ev.clientY - ctx.lastY;
      ctx.lastX = ev.clientX; ctx.lastY = ev.clientY; ctx.dx = dx; ctx.dy = dy; ctx.event = ev;
      onMove?.(ctx, ev);
    };
    const onUp = (ev) => { if (ev.pointerId !== pointerId) return; cleanup(); if (started) onEnd?.(ctx, ev); };
    const onCancelEv = (ev) => { if (ev.pointerId !== pointerId) return; cleanup(); if (started) onCancel?.(ctx, ev); };
    const onKey = (ev) => { if (ev.key === "Escape") { cleanup(); if (started) onCancel?.(ctx, ev); } };
    window.addEventListener("pointermove", onMoveEv); window.addEventListener("pointerup", onUp);
    window.addEventListener("pointercancel", onCancelEv); window.addEventListener("keydown", onKey);
  };
  target.addEventListener("pointerdown", onDown);
  return () => target.removeEventListener("pointerdown", onDown);
}

export function attachMarqueeSelect(target, opts = {}) {
  const { threshold = 4, shouldStart = null, onStart = null, onUpdate = null, onEnd = null, onCancel = null } = opts;
  let boxEl = null;
  const computeRect = (ctx) => {
    const b = target.getBoundingClientRect();
    const x1 = clamp(ctx.startX, b.left, b.right), y1 = clamp(ctx.startY, b.top, b.bottom);
    const x2 = clamp(ctx.lastX, b.left, b.right), y2 = clamp(ctx.lastY, b.top, b.bottom);
    const left = Math.min(x1, x2), top = Math.min(y1, y2), width = Math.abs(x2 - x1), height = Math.abs(y2 - y1);
    return {
      left, top, width, height, right: left + width, bottom: top + height,
      localX: left - b.left, localY: top - b.top,
      additive: Boolean(ctx.event?.shiftKey), subtractive: Boolean(ctx.event?.altKey),
    };
  };
  const syncBox = (r) => { if (boxEl) Object.assign(boxEl.style, { left: `${r.left}px`, top: `${r.top}px`, width: `${r.width}px`, height: `${r.height}px` }); };
  const removeBox = () => { boxEl?.remove(); boxEl = null; };
  return attachDragSession(target, {
    mode: "marquee", threshold, shouldStart,
    onStart(ctx, ev) { boxEl = el("div", "hud-marquee-box"); document.body.append(boxEl); const r = computeRect(ctx); syncBox(r); onStart?.(r, ev); },
    onMove(ctx, ev) { const r = computeRect(ctx); syncBox(r); onUpdate?.(r, ev); },
    onEnd(ctx, ev) { const r = computeRect(ctx); removeBox(); onEnd?.(r, ev); },
    onCancel(_c, ev) { removeBox(); onCancel?.(ev); },
  });
}

export function createHudState(initial = {}) {
  const data = { ...initial }, keySubs = new Map(), anySubs = new Set();
  const notify = (keys, prev, meta) => {
    for (const k of keys) { const s = keySubs.get(k); if (s) for (const fn of s) fn(data[k], prev[k], meta); }
    for (const fn of anySubs) fn({ ...data }, keys, meta);
  };
  return {
    get: (k) => (k === undefined ? { ...data } : data[k]),
    set(k, v, meta = {}) {
      if (Object.is(data[k], v)) return false;
      const prev = { [k]: data[k] }; data[k] = v; notify([k], prev, meta); return true;
    },
    patch(obj, meta = {}) {
      const changed = [], prev = {};
      for (const [k, v] of Object.entries(obj || {})) if (!Object.is(data[k], v)) { prev[k] = data[k]; data[k] = v; changed.push(k); }
      if (changed.length) notify(changed, prev, meta);
      return changed.length > 0;
    },
    subscribe(keyOrFn, fn) {
      if (typeof keyOrFn === "function") { anySubs.add(keyOrFn); return () => anySubs.delete(keyOrFn); }
      if (!keySubs.has(keyOrFn)) keySubs.set(keyOrFn, new Set());
      keySubs.get(keyOrFn).add(fn);
      return () => keySubs.get(keyOrFn)?.delete(fn);
    },
    snapshot: () => ({ ...data }),
  };
}

let toastStackEl = null;
const ensureToastStack = () => {
  if (!toastStackEl || !toastStackEl.isConnected) { toastStackEl = el("div", "hud-toast-stack hud-layer"); document.body.append(toastStackEl); }
  return toastStackEl;
};

export function showToast(message, opts = {}) {
  const { tone = "default", actionLabel = "", onAction = null, duration = 3200 } = opts;
  const stack = ensureToastStack();
  while (stack.children.length >= 4) stack.firstElementChild.remove();
  let timer = null;
  const dismiss = () => { if (timer) clearTimeout(timer); item.remove(); };
  const item = h("div", {
    class: `hud-toast${tone !== "default" ? ` tone-${tone}` : ""}`, title: message,
    onPointerenter: () => { if (timer) clearTimeout(timer); },
    onPointerleave: () => { if (duration > 0) timer = setTimeout(dismiss, duration); },
  },
    el("span", "hud-toast-dot"),
    el("span", "hud-toast-msg", message),
    actionLabel && onAction ? h("button", { type: "button", class: "hud-toast-action", text: actionLabel, onClick: () => { onAction(); dismiss(); } }) : null,
  );
  stack.append(item);
  if (duration > 0) timer = setTimeout(dismiss, duration);
  return { el: item, dismiss };
}

export function createCommandHistory(opts = {}) {
  const { max = 60, hotkeys = true, toast = true, onChange = null } = opts;
  const undoStack = [], redoStack = [], listeners = new Set();
  if (typeof onChange === "function") listeners.add(onChange);
  const stats = () => ({
    undoCount: undoStack.length, redoCount: redoStack.length,
    lastUndoLabel: undoStack.length ? undoStack[undoStack.length - 1].label : "",
    lastRedoLabel: redoStack.length ? redoStack[redoStack.length - 1].label : "",
  });
  const getEntries = () => {
    const entries = [];
    for (let i = 0; i < undoStack.length; i++) {
      const c = undoStack[i];
      entries.push({ index: i, label: c.label || `操作 #${i + 1}`, icon: c.icon || "", time: c.time || "", state: "done" });
    }
    for (let i = redoStack.length - 1; i >= 0; i--) {
      const c = redoStack[i];
      entries.push({ index: entries.length, label: c.label || `操作 #${entries.length + 1}`, icon: c.icon || "", time: c.time || "", state: "undone" });
    }
    return { entries, cursor: undoStack.length - 1 };
  };
  const emit = (type, cmd) => {
    const payload = { type, command: cmd || null, ...stats() };
    for (const fn of listeners) fn(payload);
  };
  const pushValid = (cmd, run, type, silent) => {
    if (!cmd || typeof cmd.do !== "function" || typeof cmd.undo !== "function") return;
    if (!cmd.time) {
      const d = new Date();
      cmd.time = `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}:${String(d.getSeconds()).padStart(2, "0")}`;
    }
    if (run) cmd.do();
    undoStack.push(cmd);
    if (undoStack.length > max) undoStack.shift();
    redoStack.length = 0;
    emit(type, cmd);
    if (run && toast && !silent && cmd.label) showToast(cmd.label, { tone: "default", actionLabel: "撤销", onAction: () => api.undo() });
  };
  const api = {
    execute(cmd, { silentToast = false } = {}) { pushValid(cmd, true, "execute", silentToast); },
    push(cmd) { pushValid(cmd, false, "push", true); },
    undo(silent = false) {
      const cmd = undoStack.pop();
      if (!cmd) { if (toast && !silent) showToast("没有可撤销的操作", { tone: "warn", duration: 1600 }); return false; }
      cmd.undo(); redoStack.push(cmd); emit("undo", cmd);
      if (toast && !silent) showToast(`已撤销：${cmd.label || "操作"}`, { tone: "default", actionLabel: "重做", onAction: () => api.redo() });
      return true;
    },
    redo(silent = false) {
      const cmd = redoStack.pop();
      if (!cmd) { if (toast && !silent) showToast("没有可重做的操作", { tone: "warn", duration: 1600 }); return false; }
      cmd.do(); undoStack.push(cmd); emit("redo", cmd);
      if (toast && !silent) showToast(`已重做：${cmd.label || "操作"}`, { tone: "ok", duration: 2000 });
      return true;
    },
    jumpTo(targetCursor) {
      const target = clamp(Math.floor(Number(targetCursor)), -1, undoStack.length + redoStack.length - 1);
      while (undoStack.length - 1 > target && undoStack.length > 0) { const c = undoStack.pop(); c.undo(); redoStack.push(c); }
      while (undoStack.length - 1 < target && redoStack.length > 0) { const c = redoStack.pop(); c.do(); undoStack.push(c); }
      emit("jump", undoStack[undoStack.length - 1] || null);
      return undoStack.length - 1;
    },
    subscribe(fn) { if (typeof fn === "function") listeners.add(fn); return () => listeners.delete(fn); },
    getEntries,
    canUndo: () => undoStack.length > 0,
    canRedo: () => redoStack.length > 0,
    clear() { undoStack.length = redoStack.length = 0; emit("clear", null); },
    stats,
    destroy() { listeners.clear(); if (keyHandler) window.removeEventListener("keydown", keyHandler); },
  };
  let keyHandler = null;
  if (hotkeys) {
    keyHandler = (e) => {
      if (isEditableElement(document.activeElement) || !(e.ctrlKey || e.metaKey) || e.altKey) return;
      const k = e.key.toLowerCase();
      if (k === "z" && !e.shiftKey) { e.preventDefault(); api.undo(); }
      else if ((k === "z" && e.shiftKey) || k === "y") { e.preventDefault(); api.redo(); }
    };
    window.addEventListener("keydown", keyHandler);
  }
  return api;
}

/* ==========================================================================
 * Layered Context Menu System (Viewport-Clamped, Deepest-Target-Wins)
 * ========================================================================== */

const ctxRegistry = new WeakMap();
let activeMenuEl = null, activeSubMenuEl = null, menuGlobalBound = false;

export function dismissAnimated(node, durationMs = HUD_MOTION.exit) {
  if (!node || !node.isConnected) return;
  if (prefersReducedMotion()) { node.remove(); return; }
  node.classList.add("is-closing");
  node.style.pointerEvents = "none";
  setTimeout(() => node.remove(), durationMs);
}

let _paneAnimTimer = 0;
export const isPaneAnimating = () => typeof document !== "undefined" && document.documentElement.dataset.hudPaneAnimating === "1";

export function notifyPaneAnimation(durationMs = 285) {
  if (typeof document === "undefined") return;
  document.documentElement.dataset.hudPaneAnimating = "1";
  if (_paneAnimTimer) clearTimeout(_paneAnimTimer);
  _paneAnimTimer = setTimeout(() => {
    _paneAnimTimer = 0;
    delete document.documentElement.dataset.hudPaneAnimating;
    window.dispatchEvent(new CustomEvent("hud-pane-settled"));
  }, durationMs);
}

export function classifyEdgeZone(u, hasStartJunction, hasEndJunction) {
  const t = clamp(u, 0, 1);
  if (hasStartJunction && hasEndJunction) return t < 1 / 3 ? "outer-start" : t > 2 / 3 ? "outer-end" : "coupled";
  if (hasStartJunction) return t <= 0.5 ? "coupled" : "outer-end";
  if (hasEndJunction) return t >= 0.5 ? "coupled" : "outer-start";
  return "coupled";
}

export function closeContextMenu() {
  if (activeSubMenuEl) { dismissAnimated(activeSubMenuEl, 125); activeSubMenuEl = null; }
  if (activeMenuEl) {
    const el = activeMenuEl; activeMenuEl = null;
    if (el.__closeMorph) el.__closeMorph();
    else { el.__onClose?.(); dismissAnimated(el, 125); }
  }
}

function positionMenu(menu, x, y, anchorRect = null, parentMenuRect = null) {
  document.body.append(menu);
  const mw = menu.offsetWidth, mh = menu.offsetHeight, vw = window.innerWidth, vh = window.innerHeight, pad = 8;
  let left = x, top = y, origX = "left", origY = "top";
  if (anchorRect) {
    const outer = parentMenuRect || anchorRect;
    left = outer.right + 6;
    if (left + mw > vw - pad) { left = Math.max(pad, outer.left - mw - 6); origX = "right"; }
    top = clamp(anchorRect.top - 5, pad, Math.max(pad, vh - mh - pad));
  } else {
    if (left + mw > vw - pad) { left = Math.max(pad, x - mw); origX = "right"; }
    if (top + mh > vh - pad) { top = Math.max(pad, y - mh); origY = "bottom"; }
    left = clamp(left, pad, Math.max(pad, vw - mw - pad));
    top = clamp(top, pad, Math.max(pad, vh - mh - pad));
  }
  Object.assign(menu.style, { transformOrigin: `${origY} ${origX}`, left: `${Math.round(left)}px`, top: `${Math.round(top)}px` });
}

export function pointInTriangle(px, py, ax, ay, bx, by, cx, cy) {
  const s1 = (px - bx) * (ay - by) - (ax - bx) * (py - by);
  const s2 = (px - cx) * (by - cy) - (bx - cx) * (py - cy);
  const s3 = (px - ax) * (cy - ay) - (cx - ax) * (py - ay);
  return !((s1 < 0 || s2 < 0 || s3 < 0) && (s1 > 0 || s2 > 0 || s3 > 0));
}

function buildMenuDom(items, isSub = false) {
  const menu = h("div", { class: "hud-menu", role: "menu", tabIndex: -1 });
  const focusables = [];
  let subOwnerBtn = null, subAimOrigin = null, subSwitchTimer = 0, focusIdx = -1;

  const clearSubTimer = () => { if (subSwitchTimer) { clearTimeout(subSwitchTimer); subSwitchTimer = 0; } };
  const isMovingTowardSub = (px, py) => {
    if (!activeSubMenuEl || !subAimOrigin) return false;
    const sr = activeSubMenuEl.getBoundingClientRect();
    if (sr.width < 2 || sr.height < 2) return false;
    const edgeX = sr.left >= subAimOrigin.x ? sr.left : sr.right;
    return pointInTriangle(px, py, subAimOrigin.x, subAimOrigin.y, edgeX, sr.top - 14, edgeX, sr.bottom + 14);
  };
  const closeSubOnly = () => { clearSubTimer(); activeSubMenuEl?.remove(); activeSubMenuEl = subOwnerBtn = subAimOrigin = null; };
  const openSubFor = (btn, subItems) => {
    clearSubTimer(); activeSubMenuEl?.remove(); subOwnerBtn = btn;
    activeSubMenuEl = buildMenuDom(subItems, true);
    positionMenu(activeSubMenuEl, 0, 0, btn.getBoundingClientRect(), menu.getBoundingClientRect());
  };
  if (!isSub) {
    menu.addEventListener("pointermove", (e) => {
      if (activeSubMenuEl && subOwnerBtn?.contains(e.target)) subAimOrigin = { x: e.clientX, y: e.clientY };
    });
  }

  for (const it of items) {
    if (!it) continue;
    if (it.type === "separator" || it === "---") { menu.append(el("div", "hud-menu-sep")); continue; }
    if (it.type === "label") { menu.append(el("div", "hud-menu-group-label", it.label)); continue; }
    const isDis = Boolean(it.disabled), hasSub = !isSub && Array.isArray(it.submenu) && it.submenu.length > 0;
    const leadIcon = it.checked !== undefined
      ? h("span", { class: "hud-menu-check" }, it.checked ? createIcon("check", 12) : null)
      : it.icon ? h("span", { class: "hud-menu-check" }, HUD_ICONS[it.icon] ? createIcon(it.icon, 12) : it.icon) : null;
    const btn = h("button", {
      type: "button", role: "menuitem", class: "hud-menu-item" + (it.danger ? " danger" : ""),
      disabled: isDis, title: isDis && it.disabledReason ? it.disabledReason : it.title,
      dataset: isDis && it.disabledReason ? { disabledReason: it.disabledReason } : undefined,
      onClick: (e) => { e.stopPropagation(); if (isDis || hasSub) return; closeContextMenu(); it.onSelect?.(it); },
    },
      h("span", { class: "hud-menu-item-main" }, leadIcon, el("span", "hud-truncate", it.label || "")),
      hasSub ? el("span", "hud-menu-kbd", "▸") : it.shortcut ? el("span", "hud-menu-kbd", formatShortcut(it.shortcut)) : null,
    );
    if (hasSub) {
      btn.addEventListener("pointerenter", (e) => {
        if (isDis) return;
        if (subOwnerBtn === btn && activeSubMenuEl) { clearSubTimer(); return; }
        if (activeSubMenuEl && isMovingTowardSub(e.clientX, e.clientY)) {
          clearSubTimer();
          subSwitchTimer = setTimeout(() => { subAimOrigin = { x: e.clientX, y: e.clientY }; openSubFor(btn, it.submenu); }, 260);
          return;
        }
        subAimOrigin = { x: e.clientX, y: e.clientY }; openSubFor(btn, it.submenu);
      });
    } else {
      btn.addEventListener("pointerenter", (e) => {
        if (isSub || !activeSubMenuEl) return;
        if (isMovingTowardSub(e.clientX, e.clientY)) {
          clearSubTimer();
          subSwitchTimer = setTimeout(() => { if (!activeSubMenuEl?.matches(":hover")) closeSubOnly(); }, 260);
          return;
        }
        closeSubOnly();
      });
    }
    if (!isDis) {
      btn.addEventListener("pointerenter", () => { if (focusIdx >= 0) setFocusedRow(-1); });
      focusables.push(btn);
    }
    menu.append(btn);
  }

  const setFocusedRow = (idx, { focusEl = false } = {}) => {
    focusIdx = idx;
    focusables.forEach((b, i) => b.classList.toggle("focused", i === focusIdx));
    if (focusEl && focusIdx >= 0) focusables[focusIdx]?.focus();
  };
  menu.__syncSelection = (idx) => {
    const rows = menu.querySelectorAll(".hud-menu-item");
    if (!rows.length) return;
    const clamped = clamp(idx, 0, rows.length - 1);
    rows.forEach((row, i) => {
      const isCur = i === clamped;
      row.classList.toggle("focused", isCur);
      row.setAttribute("aria-checked", String(isCur));
      const ck = row.querySelector(".hud-menu-check");
      if (ck) {
        const hasSvg = Boolean(ck.firstElementChild);
        if (isCur && !hasSvg) ck.append(createIcon("check", 12));
        else if (!isCur && hasSvg) ck.replaceChildren();
      }
      if (isCur) row.scrollIntoView?.({ block: "nearest" });
    });
    focusIdx = focusables.indexOf(rows[clamped]);
  };
  menu.addEventListener("keydown", (e) => {
    if (e.key === "Escape") { e.preventDefault(); closeContextMenu(); return; }
    if (!focusables.length) return;
    if (e.key === "ArrowDown") { e.preventDefault(); setFocusedRow((focusIdx + 1) % focusables.length, { focusEl: true }); }
    else if (e.key === "ArrowUp") { e.preventDefault(); setFocusedRow((focusIdx - 1 + focusables.length) % focusables.length, { focusEl: true }); }
    else if (e.key === "Enter" && focusIdx >= 0) { e.preventDefault(); focusables[focusIdx].click(); }
  });
  return menu;
}

function ensureMenuGlobalListeners() {
  if (menuGlobalBound) return;
  menuGlobalBound = true;
  window.addEventListener("pointerdown", (e) => {
    if (activeMenuEl && !activeMenuEl.contains(e.target) && !activeSubMenuEl?.contains(e.target)) closeContextMenu();
  }, true);
  window.addEventListener("resize", closeContextMenu);
  window.addEventListener("blur", closeContextMenu);
  window.addEventListener("contextmenu", (e) => {
    const sections = [];
    for (let cur = e.target instanceof Element ? e.target : null; cur; cur = cur.parentElement) {
      const entry = ctxRegistry.get(cur);
      if (!entry) continue;
      const resolved = typeof entry.resolver === "function" ? entry.resolver(e, cur) : entry.resolver;
      if (Array.isArray(resolved) && resolved.length) {
        sections.push({ items: resolved, mergeParent: entry.mergeParent });
        if (!entry.mergeParent) break;
      }
    }
    if (!sections.length) return;
    e.preventDefault();
    const merged = [];
    sections.forEach((sec, i) => { if (i > 0) merged.push({ type: "separator" }); merged.push(...sec.items); });
    showContextMenu(e.clientX, e.clientY, merged);
  });
}

export function showContextMenu(x, y, items) {
  ensureMenuGlobalListeners();
  closeContextMenu();
  if (!items || !items.length) return null;
  activeMenuEl = buildMenuDom(items, false);
  positionMenu(activeMenuEl, x, y);
  activeMenuEl.focus({ preventScroll: true });
  return activeMenuEl;
}

export function attachContextMenu(target, resolver, { mergeParent = false } = {}) {
  ensureMenuGlobalListeners();
  ctxRegistry.set(target, { resolver, mergeParent });
  return () => ctxRegistry.delete(target);
}

let activeTipNode = null, activeTipTarget = null, activeTipGroup = null, tipShowTimer = 0, tipGlobalBound = false, tipAutoTarget = null, tipSuppressedHost = null;
const tipGroupClosedAt = new Map();
const tipDefaults = { variant: "auto", delay: 420, placement: "top", className: "", autoTitle: true };
const TIP_SCOPE_SEL = ".hud-workbench, .hud-layer, .hud-box, .hud-popover, .hud-modal, .hud-drawer-sheet, .hud-menu, .hud-select-morph, .hud-tooltip-scope";
const TIP_INTERACTIVE_SEL = "button, [role='button'], [role='tab'], [role='separator'], a, input, select, textarea, .hud-splitter, .hud-split-gutter, .hud-drag-handle, .hud-junction, .hud-scrub-num, .hud-color-wrap, .hud-knob, .hud-perf, .hud-badge, .hud-pill, [data-hud-tip-always='1']";

/** Configures global defaults for all HUD custom tooltips (variant, delay, placement, className, autoTitle). */
export function configureTooltip(opts = {}) {
  if (opts && typeof opts === "object") Object.assign(tipDefaults, opts);
  return { ...tipDefaults };
}

function removeActiveTooltip(immediate = false) {
  if (tipShowTimer) { clearTimeout(tipShowTimer); tipShowTimer = 0; }
  if (!activeTipNode) return;
  const node = activeTipNode;
  if (activeTipGroup) tipGroupClosedAt.set(activeTipGroup, performance.now());
  activeTipNode = activeTipTarget = activeTipGroup = null;
  if (immediate) node.remove(); else dismissAnimated(node, 105);
}
export function hideAllTooltips() { tipAutoTarget = null; removeActiveTooltip(false); }

function renderTooltipNode(targetEl, cfg, handoff) {
  const title = cfg.title || "", desc = cfg.desc || "", shortcut = cfg.shortcut || "";
  if (!title && !desc && !shortcut) return;
  const group = cfg.group || "default";
  if (activeTipNode) removeActiveTooltip(true);
  const variant = cfg.variant || tipDefaults.variant || "auto";
  const isCompact = variant === "compact" || (variant === "auto" && !desc && !shortcut);
  const extraCls = [tipDefaults.className, cfg.className].filter(Boolean).join(" ");
  const cls = "hud-tooltip" + (isCompact ? " is-compact" : "") + (handoff ? " is-instant" : "") + (extraCls ? ` ${extraCls}` : "");
  const tip = isCompact
    ? h("div", { class: cls, role: "tooltip", style: cfg.style }, el("span", "hud-tooltip-title", title))
    : h("div", { class: cls, role: "tooltip", style: cfg.style },
        h("div", { class: "hud-tooltip-head" },
          title ? el("span", "hud-tooltip-title", title) : null,
          shortcut ? el("kbd", "hud-kbd", formatShortcut(shortcut)) : null,
        ),
        desc ? el("div", "hud-tooltip-desc", desc) : null,
      );
  document.body.append(tip);
  positionTooltip(tip, targetEl, cfg.placement || tipDefaults.placement || "top");
  activeTipNode = tip; activeTipTarget = targetEl; activeTipGroup = group;
}

function scheduleTooltipFor(targetEl, getCfg, force = false) {
  if (!targetEl?.isConnected) return;
  if (tipShowTimer) { clearTimeout(tipShowTimer); tipShowTimer = 0; }
  const cfg = getCfg();
  if (!cfg) return;
  const group = cfg.group || "default";
  const warm = (activeTipNode && activeTipGroup === group) || (performance.now() - (tipGroupClosedAt.get(group) || 0) < 340);
  const delay = force || warm ? 0 : (cfg.delay ?? tipDefaults.delay ?? 420);
  const go = () => {
    const fresh = getCfg();
    if (!fresh || !targetEl.isConnected) return;
    renderTooltipNode(targetEl, fresh, Boolean(activeTipNode && activeTipGroup === group));
  };
  if (delay <= 0) go(); else tipShowTimer = setTimeout(() => { tipShowTimer = 0; go(); }, delay);
}

function harvestNativeTitle(node) {
  if (!node || node.dataset.hudNativeTitle === "1" || node.dataset.hudTipBound === "1") return "";
  if (node.hasAttribute("title")) {
    const raw = node.getAttribute("title") || "";
    node.removeAttribute("title");
    if (raw) {
      node.dataset.hudTip = raw;
      if (!node.getAttribute("aria-label") && !node.textContent?.trim()) node.setAttribute("aria-label", raw);
    } else delete node.dataset.hudTip;
  }
  return node.dataset.hudTip || "";
}

function shouldShowAutoTip(node, text) {
  if (!text) return false;
  if (node.matches(TIP_INTERACTIVE_SEL)) {
    if (node.classList.contains("hud-select-btn") && node.dataset.hudTipMode !== "explicit") {
      const lbl = node.querySelector(".hud-select-label");
      if (lbl && lbl.scrollWidth <= lbl.clientWidth + 1 && lbl.textContent?.trim() === text.trim()) return false;
    }
    return true;
  }
  const ownText = (node.textContent || "").trim();
  if (ownText && ownText === text.trim()) {
    return node.scrollWidth > node.clientWidth + 1 || node.scrollHeight > node.clientHeight + 1;
  }
  return true;
}

function resolveAutoTipTarget(rawTarget) {
  if (!tipDefaults.autoTitle || !(rawTarget instanceof Element)) return null;
  if (!rawTarget.closest(TIP_SCOPE_SEL)) return null;
  const host = rawTarget.closest("[title], [data-hud-tip]");
  if (!host || host.dataset.hudNativeTitle === "1" || host.dataset.hudTipBound === "1") return null;
  return host;
}

function ensureTooltipGlobalListeners() {
  if (tipGlobalBound || typeof window === "undefined" || typeof document === "undefined") return;
  tipGlobalBound = true;
  window.addEventListener("pointerdown", (e) => {
    tipSuppressedHost = resolveAutoTipTarget(e.target);
    tipAutoTarget = null;
    removeActiveTooltip(true);
  }, true);
  window.addEventListener("scroll", () => { tipAutoTarget = null; tipSuppressedHost = null; removeActiveTooltip(true); }, true);
  window.addEventListener("blur", () => { tipAutoTarget = null; tipSuppressedHost = null; removeActiveTooltip(true); });
  window.addEventListener("keydown", (e) => { if (e.key === "Escape") { tipAutoTarget = null; removeActiveTooltip(false); } });

  const openAuto = (host, force) => {
    const text = harvestNativeTitle(host);
    if (!shouldShowAutoTip(host, text)) return;
    tipAutoTarget = host;
    const grpEl = host.closest(".hud-wb-top, .hud-bar, .hud-btn-group, .hud-segmented, .hud-pane-head, .hud-tool-rail, .hud-navrail");
    const group = host.dataset.hudTipGroup || (grpEl ? grpEl.className.split(" ")[0] : "hud-auto");
    scheduleTooltipFor(host, () => {
      const fresh = harvestNativeTitle(host);
      if (!shouldShowAutoTip(host, fresh)) return null;
      return {
        title: fresh,
        desc: host.dataset.hudTipDesc || "",
        shortcut: host.dataset.hudTipShortcut || "",
        placement: host.dataset.hudTipPlacement || tipDefaults.placement,
        variant: host.dataset.hudTipVariant || tipDefaults.variant,
        className: host.dataset.hudTipClass || "",
        group,
      };
    }, force);
  };

  document.addEventListener("pointerover", (e) => {
    const host = resolveAutoTipTarget(e.target);
    if (!host) return;
    if (host === tipSuppressedHost) return;
    if (tipSuppressedHost && host !== tipSuppressedHost) tipSuppressedHost = null;
    if (host === tipAutoTarget) return;
    openAuto(host, false);
  }, true);

  document.addEventListener("pointerout", (e) => {
    if (tipSuppressedHost && !(e.relatedTarget instanceof Node && tipSuppressedHost.contains(e.relatedTarget))) {
      tipSuppressedHost = null;
    }
    if (!tipAutoTarget) return;
    if (e.relatedTarget instanceof Node && tipAutoTarget.contains(e.relatedTarget)) return;
    const leaving = tipAutoTarget;
    tipAutoTarget = null;
    if (tipShowTimer) { clearTimeout(tipShowTimer); tipShowTimer = 0; }
    if (activeTipTarget === leaving) removeActiveTooltip(false);
  }, true);

  document.addEventListener("focusin", (e) => {
    const host = resolveAutoTipTarget(e.target);
    if (host && host.matches?.(":focus-visible")) openAuto(host, true);
  }, true);

  document.addEventListener("focusout", (e) => {
    if (!tipAutoTarget || e.target !== tipAutoTarget) return;
    const leaving = tipAutoTarget;
    tipAutoTarget = null;
    if (activeTipTarget === leaving) removeActiveTooltip(false);
  }, true);
}

function positionTooltip(tip, anchorEl, preferred = "top") {
  const ar = anchorEl.getBoundingClientRect(), tw = tip.offsetWidth, th = tip.offsetHeight;
  const vw = window.innerWidth, vh = window.innerHeight, gap = 7, pad = 8;
  let side = preferred;
  if (side === "top" && ar.top - th - gap < pad) side = "bottom";
  else if (side === "bottom" && ar.bottom + th + gap > vh - pad) side = "top";
  else if (side === "left" && ar.left - tw - gap < pad) side = "right";
  else if (side === "right" && ar.right + tw + gap > vw - pad) side = "left";
  const pos = side === "top" ? [ar.left + (ar.width - tw) * 0.5, ar.top - th - gap, "bottom center"]
    : side === "bottom" ? [ar.left + (ar.width - tw) * 0.5, ar.bottom + gap, "top center"]
    : side === "left" ? [ar.left - tw - gap, ar.top + (ar.height - th) * 0.5, "center right"]
    : [ar.right + gap, ar.top + (ar.height - th) * 0.5, "center left"];
  Object.assign(tip.style, {
    transformOrigin: pos[2],
    left: `${Math.round(clamp(pos[0], pad, Math.max(pad, vw - tw - pad)))}px`,
    top: `${Math.round(clamp(pos[1], pad, Math.max(pad, vh - th - pad)))}px`,
  });
  tip.dataset.side = side;
}

export function attachTooltip(targetEl, opts = {}) {
  if (!targetEl) return { update() {}, show() {}, hide() {}, destroy() {} };
  ensureTooltipGlobalListeners();
  const norm = (o) => (typeof o === "string" ? { title: o } : { ...(o || {}) });
  let cfg = norm(opts);
  if (!cfg.title && targetEl.title) cfg.title = targetEl.title;
  if (targetEl.hasAttribute("title")) {
    if (!targetEl.getAttribute("aria-label") && !targetEl.textContent?.trim()) targetEl.setAttribute("aria-label", targetEl.title);
    targetEl.removeAttribute("title");
  }
  targetEl.dataset.hudTipBound = "1";
  const isDis = () => (typeof cfg.disabled === "function" ? Boolean(cfg.disabled()) : Boolean(cfg.disabled));
  const valOf = (f) => (typeof f === "function" ? f() : (f || ""));
  const readCfg = () => {
    if (isDis()) return null;
    const title = valOf(cfg.title), desc = valOf(cfg.description || cfg.desc), shortcut = valOf(cfg.shortcut);
    if (!title && !desc && !shortcut) return null;
    return {
      title, desc, shortcut,
      group: cfg.group || "default",
      placement: cfg.placement || tipDefaults.placement,
      delay: cfg.delay,
      variant: cfg.variant || tipDefaults.variant,
      className: cfg.className || "",
      style: cfg.style,
    };
  };

  const renderNow = () => {
    const next = readCfg();
    if (!next || !targetEl.isConnected) return;
    renderTooltipNode(targetEl, next, Boolean(activeTipNode && activeTipGroup === next.group));
  };
  const scheduleShow = (force = false) => scheduleTooltipFor(targetEl, readCfg, force);
  const onEnter = () => scheduleShow(false);
  const onLeave = () => { if (tipShowTimer) { clearTimeout(tipShowTimer); tipShowTimer = 0; } if (activeTipTarget === targetEl) removeActiveTooltip(false); };
  const onFocus = () => { if (targetEl.matches?.(":focus-visible")) scheduleShow(true); };
  targetEl.addEventListener("pointerenter", onEnter); targetEl.addEventListener("pointerleave", onLeave);
  targetEl.addEventListener("focus", onFocus); targetEl.addEventListener("blur", onLeave);
  return {
    update(n) { cfg = { ...cfg, ...norm(n) }; if (activeTipTarget === targetEl) renderNow(); },
    show() { scheduleShow(true); },
    hide: onLeave,
    destroy() {
      onLeave();
      delete targetEl.dataset.hudTipBound;
      targetEl.removeEventListener("pointerenter", onEnter); targetEl.removeEventListener("pointerleave", onLeave);
      targetEl.removeEventListener("focus", onFocus); targetEl.removeEventListener("blur", onLeave);
    },
  };
}

export function createSelect(opts = {}) {
  const {
    id = "", title = "", width = "", icon = "", size = "", className = "", options = [], value = undefined,
    wheelWrap = false, wheelDebounceMs = 0, onWheelPreview = null, onChange = null,
  } = opts;
  const mapOpts = (arr) => (arr || []).map((o) => ({
    value: String(o.value), label: String(o.label ?? o.value), group: o.group ? String(o.group) : "", selected: Boolean(o.selected),
  }));
  let items = mapOpts(options);
  let selectedIdx = Math.max(0, items.findIndex((o) => (value !== undefined ? o.value === String(value) : o.selected)));
  let openedByThis = false, openMenu = null, wheelTimer = null;

  const lbl = el("span", "hud-select-label");
  const leadIc = icon && HUD_ICONS[icon] ? createIcon(icon, 12) : null;
  if (leadIc) leadIc.style.color = "var(--hud-text-dim)";
  const szCls = size === "sm" || size === "xs" ? ` ${size}` : "";
  const btn = h("button", {
    type: "button", class: `hud-select-btn${szCls}${className ? ` ${className}` : ""}`,
    id: id || undefined, title: title || undefined,
    dataset: title ? { hudTipMode: "explicit" } : undefined,
    style: width ? { width } : undefined, "aria-haspopup": "listbox", "aria-expanded": "false",
  }, leadIc, lbl, createIcon("chevronDown", { size: 12, className: "hud-select-caret" }));

  const syncLabel = () => {
    const cur = items[selectedIdx];
    lbl.textContent = cur ? cur.label : "";
    if (!title && cur) btn.title = cur.label;
    if (openMenu?.__headLabel) openMenu.__headLabel.textContent = cur ? cur.label : "";
  };
  syncLabel();

  const emitChange = () => {
    btn.dispatchEvent(new Event("change", { bubbles: true }));
    onChange?.(items[selectedIdx].value, btn);
  };
  const selectIndex = (idx, emit = true, { wrap = false, debounce = false } = {}) => {
    if (!items.length) return;
    const nextIdx = wrap ? ((idx % items.length) + items.length) % items.length : clamp(idx, 0, items.length - 1);
    const changed = nextIdx !== selectedIdx;
    selectedIdx = nextIdx; syncLabel();
    if (openedByThis && openMenu?.isConnected) openMenu.__syncSelection?.(selectedIdx);
    if (wheelTimer !== null) { clearTimeout(wheelTimer); wheelTimer = null; }
    if (!emit || !changed) return;
    if (debounce && wheelDebounceMs > 0) {
      onWheelPreview?.(items[selectedIdx], selectedIdx, items.length);
      wheelTimer = setTimeout(() => { wheelTimer = null; emitChange(); }, wheelDebounceMs);
    } else {
      emitChange();
    }
  };
  const stepWheel = createWheelStepper((step) => selectIndex(selectedIdx + step, true, { wrap: wheelWrap, debounce: true }));
  const handleSelectWheel = (e) => {
    if (items.length <= 1 || btn.disabled) return;
    e.preventDefault(); e.stopPropagation();
    stepWheel(e);
  };

  btn.addEventListener("click", (e) => {
    e.stopPropagation();
    if (openedByThis && activeMenuEl) { closeContextMenu(); return; }
    if (!items.length || btn.disabled) return;
    ensureMenuGlobalListeners();
    closeContextMenu();

    const r = btn.getBoundingClientRect();
    const cs = getComputedStyle(btn);
    const pad = 8, vw = window.innerWidth, vh = window.innerHeight;
    const pillRad = Math.min(Math.round(r.height * 0.5), parseFloat(cs.borderTopLeftRadius) || Math.round(r.height * 0.5));
    const padIn = r.height >= 30 ? 3 : 2;
    const itemRad = Math.max(8, pillRad - padIn);
    const headH = Math.max(18, Math.round(r.height) - padIn * 2 - 2);
    const optH = r.height >= 30 ? 30 : 28;
    const pl = Math.max(7, (parseFloat(cs.paddingLeft) || 12) - padIn);
    const pr = Math.max(6, (parseFloat(cs.paddingRight) || 10) - padIn);
    const reduced = prefersReducedMotion();
    const hasLead = Boolean(icon && HUD_ICONS[icon]);
    const hasGroups = items.some((o) => o.group);

    // Single unified list: currently selected item sits seamlessly at slot 0 (no separate header, no divider, no duplicate)
    const ordered = [selectedIdx, ...items.map((_, i) => i).filter((i) => i !== selectedIdx)];
    const listEl = h("div", { class: "hud-select-morph-list hud-scroll", role: "listbox" });
    const rows = [];
    let focusPos = 0, headLabel = null, lastGroup = "";

    ordered.forEach((origIdx, pos) => {
      const o = items[origIdx];
      const isCur = pos === 0;
      if (hasGroups && !isCur && o.group && o.group !== lastGroup) {
        lastGroup = o.group;
        listEl.append(el("div", "hud-select-group-hdr", o.group));
      }
      const leadNode = isCur
        ? (hasLead ? createIcon(icon, 12) : null)
        : (hasLead ? el("span", "hud-select-opt-spacer") : null);
      if (leadNode && isCur) leadNode.style.color = "var(--hud-text-dim)";
      const labelEl = el("span", "hud-truncate", o.label);
      if (isCur) headLabel = labelEl;
      const row = h("button", {
        type: "button", role: "option", "aria-selected": String(isCur),
        class: "hud-menu-item hud-select-opt" + (isCur ? " is-current focused" : ""),
        dataset: { origIdx: String(origIdx) },
        onClick: (ev) => {
          ev.stopPropagation();
          if (!isCur) {
            if (headLabel) headLabel.textContent = o.label;
            selectIndex(origIdx, true);
            rows.forEach((n, i) => n.classList.toggle("focused", i === 0));
          }
          closeContextMenu();
        },
      },
        h("span", { class: "hud-select-opt-main" }, leadNode, labelEl),
        isCur ? createIcon("chevronDown", { size: 12, className: "hud-select-caret" }) : null,
      );
      row.addEventListener("pointerenter", () => {
        focusPos = pos;
        rows.forEach((n, i) => n.classList.toggle("focused", i === pos));
      });
      rows.push(row);
      listEl.append(row);
    });

    const morph = h("div", { class: "hud-select-morph", tabIndex: -1 }, listEl);
    morph.style.setProperty("--morph-rad", `${pillRad}px`);
    morph.style.setProperty("--morph-pad", `${padIn}px`);
    morph.style.setProperty("--morph-item-rad", `${itemRad}px`);
    morph.style.setProperty("--morph-head-h", `${headH}px`);
    morph.style.setProperty("--morph-opt-h", `${optH}px`);
    morph.style.setProperty("--morph-pl", `${pl}px`);
    morph.style.setProperty("--morph-pr", `${pr}px`);
    morph.style.setProperty("--morph-fs", cs.fontSize);
    morph.style.setProperty("--morph-fw", cs.fontWeight);
    morph.__headLabel = headLabel;
    morph.__syncSelection = (origIdx) => {
      const targetPos = rows.findIndex((row) => Number(row.dataset.origIdx) === origIdx);
      const pos = targetPos >= 0 ? targetPos : 0;
      focusPos = pos;
      rows.forEach((row, i) => {
        row.classList.toggle("focused", i === pos);
        row.setAttribute("aria-selected", String(i === pos));
      });
      rows[pos]?.scrollIntoView?.({ block: "nearest" });
    };

    // Measure TRUE natural content width (minWidth: 0) so same-width options never expand unnecessarily
    const maxListH = Math.max(96, Math.min(268, vh - pad * 2));
    const maxW = Math.min(280, Math.max(160, vw - pad * 2));
    listEl.style.maxHeight = `${maxListH}px`;
    Object.assign(morph.style, {
      transition: "none",
      visibility: "hidden", left: "0px", top: "0px",
      minWidth: "0px",
      maxWidth: `${maxW}px`,
      width: "max-content", height: "auto",
      borderRadius: `${pillRad}px`,
    });
    document.body.append(morph);
    const naturalH = Math.ceil(morph.offsetHeight);
    const spaceBelow = vh - r.top - pad, spaceAbove = r.bottom - pad;
    const flipUp = naturalH > spaceBelow && spaceAbove > spaceBelow;
    if (flipUp) morph.classList.add("is-flip-up");
    const targetH = Math.min(naturalH, Math.max(Math.round(r.height) + 40, flipUp ? spaceAbove : spaceBelow));
    const needsScroll = naturalH > targetH + 1 || listEl.scrollHeight > maxListH + 1;
    let sbw = 0;
    if (needsScroll) {
      morph.classList.add("is-scrollable");
      listEl.style.overflowY = "auto";
      sbw = Math.max(0, listEl.offsetWidth - listEl.clientWidth);
      listEl.style.overflowY = "";
    }
    let maxClip = 0;
    for (const row of rows) {
      const txt = row.querySelector(".hud-truncate");
      if (txt && txt.scrollWidth > txt.clientWidth) maxClip = Math.max(maxClip, Math.ceil(txt.scrollWidth - txt.clientWidth));
    }
    const contentW = Math.ceil(morph.getBoundingClientRect().width) + sbw + maxClip;
    const startW = r.width;
    const targetW = contentW <= startW + 0.5 ? startW : Math.min(contentW + 2, maxW);
    const innerW = Math.max(0, targetW - 2 - padIn * 2 - sbw);
    morph.style.setProperty("--morph-inner-w", `${innerW.toFixed(2)}px`);
    const targetLeft = clamp(r.left, pad, Math.max(pad, vw - targetW - pad));
    const targetTop = flipUp ? Math.max(pad, r.bottom - targetH) : clamp(r.top, pad, Math.max(pad, vh - targetH - pad));

    let closed = false;
    const finishCleanup = () => {
      morph.remove();
      btn.classList.remove("is-morph-open", "open");
      btn.setAttribute("aria-expanded", "false");
    };
    const closeMorph = () => {
      if (closed) return;
      closed = true;
      openedByThis = false;
      openMenu = null;
      if (reduced || !btn.isConnected) { finishCleanup(); return; }
      const r2 = btn.getBoundingClientRect();
      morph.classList.remove("is-open");
      morph.classList.add("is-closing");
      Object.assign(morph.style, {
        left: `${r2.left.toFixed(2)}px`,
        top: `${r2.top.toFixed(2)}px`,
        width: `${r2.width.toFixed(2)}px`,
        height: `${r2.height.toFixed(2)}px`,
      });
      setTimeout(finishCleanup, 165);
    };
    morph.__closeMorph = closeMorph;

    // Lock start geometry directly over collapsed capsule with transition disabled
    Object.assign(morph.style, {
      transition: "none",
      minWidth: "0px",
      left: `${r.left.toFixed(2)}px`,
      top: `${r.top.toFixed(2)}px`,
      width: `${startW.toFixed(2)}px`,
      height: `${r.height.toFixed(2)}px`,
      borderRadius: `${pillRad}px`,
      visibility: "visible",
    });

    activeMenuEl = morph;
    openedByThis = true; openMenu = morph;
    btn.classList.add("open", "is-morph-open");
    btn.setAttribute("aria-expanded", "true");

    void morph.offsetWidth;
    morph.style.transition = "";
    morph.classList.add("is-open");
    Object.assign(morph.style, {
      left: `${targetLeft.toFixed(2)}px`,
      top: `${targetTop.toFixed(2)}px`,
      width: `${targetW.toFixed(2)}px`,
      height: `${targetH}px`,
    });

    morph.focus({ preventScroll: true });
    morph.addEventListener("wheel", handleSelectWheel, { passive: false });
    morph.addEventListener("keydown", (ev) => {
      if (ev.key === "Escape") { ev.preventDefault(); closeContextMenu(); btn.focus(); return; }
      if (!rows.length) return;
      if (ev.key === "ArrowDown") { ev.preventDefault(); focusPos = (focusPos + 1) % rows.length; rows.forEach((n, i) => n.classList.toggle("focused", i === focusPos)); rows[focusPos].focus(); }
      else if (ev.key === "ArrowUp") { ev.preventDefault(); focusPos = (focusPos - 1 + rows.length) % rows.length; rows.forEach((n, i) => n.classList.toggle("focused", i === focusPos)); rows[focusPos].focus(); }
      else if (ev.key === "Enter" && focusPos >= 0) {
        ev.preventDefault();
        const origIdx = Number(rows[focusPos].dataset.origIdx);
        if (focusPos !== 0) { if (headLabel) headLabel.textContent = items[origIdx]?.label ?? ""; selectIndex(origIdx, true); }
        closeContextMenu(); btn.focus();
      }
    });
    rows[0]?.scrollIntoView?.({ block: "nearest" });
  });
  btn.addEventListener("wheel", handleSelectWheel, { passive: false });

  Object.defineProperties(btn, {
    value: {
      get: () => items[selectedIdx]?.value ?? "",
      set(v) { const i = items.findIndex((o) => o.value === String(v)); if (i >= 0) selectIndex(i, false); },
      configurable: true,
    },
    selectedIndex: { get: () => selectedIdx, set(i) { selectIndex(Number(i), false); }, configurable: true },
    options: { get: () => items, configurable: true },
  });
  btn.setOptions = (nextOpts, nextVal) => {
    items = mapOpts(nextOpts);
    selectedIdx = Math.max(0, items.findIndex((o) => (nextVal !== undefined ? o.value === String(nextVal) : o.selected)));
    syncLabel();
  };
  btn.setDisabled = (dis) => { btn.disabled = Boolean(dis); };
  btn.cancelWheelDebounce = () => { if (wheelTimer !== null) { clearTimeout(wheelTimer); wheelTimer = null; } };
  return btn;
}

export function createBreadcrumb(items = [], opts = {}) {
  const { maxVisible = 4, onSelect = null } = opts;
  const nav = h("nav", { class: "hud-breadcrumb", "aria-label": "Breadcrumb" });
  const render = (list) => {
    nav.replaceChildren();
    const arr = list || [];
    const display = arr.length > maxVisible && maxVisible >= 3
      ? [arr[0], { id: "__ellipsis__", label: "…", ellipsis: true }, ...arr.slice(-(maxVisible - 2))] : arr;
    display.forEach((item, idx) => {
      if (idx > 0) nav.append(el("span", "hud-crumb-sep", "/"));
      const isLast = idx === display.length - 1;
      nav.append(h("span", { class: "hud-crumb-item" }, h("button", {
        type: "button", class: "hud-crumb-btn" + (isLast ? " current" : ""), text: item.label,
        title: item.title || item.label, disabled: Boolean(item.ellipsis),
        onClick: !item.ellipsis && !isLast ? () => { item.onClick?.(item); onSelect?.(item); } : undefined,
      })));
    });
  };
  render(items);
  return { el: nav, setItems: render };
}

export function createSegmentedControl(opts = {}) {
  const { items = [], value = null, stretch = false, onChange = null } = opts;
  const keyOf = (it) => (it?.id ?? it?.value ?? "");
  const wrap = h("div", { class: "hud-segmented" + (stretch ? " stretch" : ""), role: "group" });
  const indicator = attachSelectionIndicator(wrap, { variant: "pill" });
  let current = value ?? (items.length ? keyOf(items[0]) : null);
  const buttons = [];

  const sync = (instant = false) => {
    let actBtn = null;
    for (const b of buttons) {
      const act = b.dataset.segId === String(current);
      b.classList.toggle("active", act); b.setAttribute("aria-pressed", String(act));
      if (act) actBtn = b;
    }
    indicator.update(actBtn, instant);
  };
  for (const it of items) {
    const itemId = keyOf(it);
    const b = h("button", {
      type: "button", class: it.icon && !it.label ? "icon-only" : "", disabled: Boolean(it.disabled),
      title: it.disabled && it.disabledReason ? it.disabledReason : it.title,
      dataset: { segId: String(itemId), ...(it.disabled && it.disabledReason ? { disabledReason: it.disabledReason } : {}) },
      onClick: () => { if (b.disabled || String(itemId) === String(current)) return; current = itemId; sync(false); onChange?.(current, it); },
    }, it.icon ? createIcon(it.icon, it.iconSize || 13) : null, it.label ? el("span", "", it.label) : null);
    buttons.push(b); wrap.append(b);
  }
  sync(true);
  if (typeof requestAnimationFrame !== "undefined") requestAnimationFrame(() => sync(true));

  return {
    el: wrap,
    getValue: () => current,
    setValue(v, { silent = false } = {}) {
      current = v; sync(false);
      if (!silent) onChange?.(current, items.find((x) => String(keyOf(x)) === String(v)));
    },
    setDisabled(id, disabled, reason = "") {
      const b = buttons.find((x) => x.dataset.segId === String(id));
      if (!b) return;
      b.disabled = Boolean(disabled);
      if (disabled && reason) { b.title = reason; b.dataset.disabledReason = reason; } else delete b.dataset.disabledReason;
    },
  };
}

export function createTabs(opts = {}) {
  const { items = [], activeId = null, onChange = null } = opts;
  const keyOf = (it) => (it?.id ?? it?.value ?? "");
  const bar = h("div", { class: "hud-tabs", role: "tablist" });
  const indicator = attachSelectionIndicator(bar, { variant: "underline" });
  let current = activeId ?? (items.length ? keyOf(items[0]) : null);
  const buttons = items.map((it) => {
    const itemId = keyOf(it);
    return h("button", {
      type: "button", role: "tab", class: "hud-tab", text: it.label, title: it.title, dataset: { tabId: String(itemId) },
      onClick: () => { if (String(itemId) === String(current)) return; current = itemId; sync(false); onChange?.(current, it); },
    });
  });
  bar.append(...buttons);
  const sync = (instant = false) => {
    let actBtn = null;
    buttons.forEach((b) => {
      const act = b.dataset.tabId === String(current);
      b.classList.toggle("active", act); b.setAttribute("aria-selected", String(act));
      if (act) actBtn = b;
    });
    indicator.update(actBtn, instant);
  };
  sync(true);
  if (typeof requestAnimationFrame !== "undefined") requestAnimationFrame(() => sync(true));
  return {
    el: bar, getActive: () => current,
    setActive(id, { silent = false } = {}) { current = id; sync(false); if (!silent) onChange?.(current); },
  };
}

export function createScrubNumber(opts = {}) {
  const { label = "", value = 0, defaultValue = value, min = -Infinity, max = Infinity, step = 1, sensitivity = 0.25, unit = "", format = null, title = "", wheel = true, onChange = null } = opts;
  let cur = clamp(Number(value), min, max), startVal = cur, dragged = false;
  const fmt = format || ((v) => `${Number.isInteger(step) ? Math.round(v) : v.toFixed(1)}${unit}`);
  const valEl = el("span", "hud-scrub-v", fmt(cur));
  const wrap = h("div", {
    class: "hud-scrub-num",
    title: title || `${label ? label + "：" : ""}拖动/滚轮调节 · Shift精调 · 单击输入 · Alt+点击重置`,
  }, label ? el("span", "hud-scrub-k", label) : null, valEl);

  const apply = (next, emit = true) => {
    const snapped = Math.round(clamp(next, min, max) / step) * step;
    if (Object.is(snapped, cur)) return;
    cur = snapped; valEl.textContent = fmt(cur);
    if (emit) onChange?.(cur);
  };
  attachDragSession(wrap, {
    mode: "scrub", threshold: 3, shouldStart: (e) => !e.altKey,
    onStart() { startVal = cur; dragged = true; },
    onMove(ctx, ev) { apply(startVal + ctx.dx * sensitivity * step * (ev.shiftKey ? 0.1 : (ev.ctrlKey || ev.metaKey) ? 5 : 1), true); },
    onEnd() { setTimeout(() => { dragged = false; }, 0); },
    onCancel() { apply(startVal, true); setTimeout(() => { dragged = false; }, 0); },
  });
  wrap.addEventListener("click", (e) => {
    if (dragged) return;
    if (e.altKey) { e.preventDefault(); apply(defaultValue, true); return; }
    openInlineNumberEdit(valEl, { value: cur, min, max, step, onCommit: (v) => apply(v, true) });
  });
  wrap.addEventListener("dblclick", (e) => { e.preventDefault(); apply(defaultValue, true); });
  if (wheel) {
    wrap.addEventListener("wheel", (e) => {
      e.preventDefault(); e.stopPropagation();
      apply(cur + (e.deltaY < 0 ? 1 : -1) * step * (e.shiftKey ? 0.2 : (e.ctrlKey || e.metaKey) ? 5 : 1), true);
    }, { passive: false });
  }
  return { el: wrap, getValue: () => cur, setValue(v, { silent = false } = {}) { apply(Number(v), !silent); } };
}

export function createAdaptiveBox(opts = {}) {
  ensureTooltipGlobalListeners();
  const { title = "", badge = "", tone = "", overflow = "clip", glass = true, id = "" } = opts;
  let head = null, titleEl = null, badgeEl = null, metaEl = null;
  if (title || badge) {
    titleEl = h("span", { class: "hud-box-title", title, text: title });
    badgeEl = badge ? el("span", "hud-pill" + (tone ? ` tone-${tone}` : ""), badge) : null;
    metaEl = h("div", { class: "hud-box-meta" }, badgeEl);
    head = h("div", { class: "hud-box-head" }, titleEl, metaEl);
  }
  const body = el("div", "hud-box-body");
  const box = h("section", {
    id: id || undefined, dataset: { overflow },
    class: "hud-box" + (glass ? " hud-glass" : "") + (overflow === "scroll" ? " hud-scroll" : ""),
  }, head, body);
  return {
    el: box, head, body, meta: metaEl,
    setTitle(t) { if (titleEl) { titleEl.textContent = t; titleEl.title = t; } },
    setBadge(text, nextTone) {
      if (!badgeEl && metaEl) { badgeEl = el("span", "hud-pill"); metaEl.prepend(badgeEl); }
      if (badgeEl) { badgeEl.textContent = text; if (nextTone !== undefined) badgeEl.className = "hud-pill" + (nextTone ? ` tone-${nextTone}` : ""); }
    },
  };
}

/**
 * Semantic layout presets for createWorkbenchShell({ layout }).
 * Pick the minimal topology that fits the user's real core loop instead of defaulting to a 4-pane IDE.
 */
export const HUD_LAYOUT_PRESETS = Object.freeze({
  focused: Object.freeze({ showTop: true, showLeft: false, showRight: false, showBottom: false, showStatus: false, leftCollapsed: true, rightCollapsed: true, bottomCollapsed: true }),
  explorer: Object.freeze({ showTop: true, showLeft: false, showRight: true, showBottom: false, showStatus: false, leftCollapsed: true, rightCollapsed: true, bottomCollapsed: true }),
  "master-detail": Object.freeze({ showTop: true, showLeft: true, showRight: false, showBottom: false, showStatus: false, leftCollapsed: false, rightCollapsed: true, bottomCollapsed: true }),
  hub: Object.freeze({ showTop: false, showLeft: false, showRight: false, showBottom: false, showStatus: false, leftCollapsed: true, rightCollapsed: true, bottomCollapsed: true, hasRail: true }),
  studio: Object.freeze({ showTop: true, showLeft: true, showRight: true, showBottom: true, showStatus: true, leftCollapsed: false, rightCollapsed: false, bottomCollapsed: false }),
});

export function createWorkbenchShell(opts = {}) {
  ensureTooltipGlobalListeners();
  const layoutKey = opts.layout && opts.layout in HUD_LAYOUT_PRESETS ? opts.layout : "";
  const preset = layoutKey ? HUD_LAYOUT_PRESETS[layoutKey] : null;
  const {
    parent = document.body, theme = null, typography = null,
    leftTitle = "资源与轨道", rightTitle = "属性检查器", bottomTitle = "分析与输出",
    showTop = preset ? preset.showTop : true,
    showStatus = preset ? preset.showStatus : true,
    showLeft = preset ? preset.showLeft : true,
    showRight = preset ? preset.showRight : true,
    showBottom = preset ? preset.showBottom : true,
    leftCollapsed = preset ? preset.leftCollapsed : false,
    rightCollapsed = preset ? preset.rightCollapsed : false,
    bottomCollapsed = preset ? preset.bottomCollapsed : false,
    leftWidth = 248, rightWidth = 288, bottomHeight = 210,
    rail = null,
  } = opts;
  const hasRail = Boolean(rail || preset?.hasRail);
  if (theme) applyTheme(theme);
  if (typography) applyTypography(typography);
  else if (typeof document !== "undefined" && !document.documentElement.dataset.hudOs) applyTypography({ autoDetect: true });

  const root = h("div", {
    class: "hud-workbench hud-root" + (hasRail ? " has-rail" : ""),
    dataset: layoutKey ? { hudLayout: layoutKey } : {},
    style: { "--wb-left-w": `${leftWidth}px`, "--wb-right-w": `${rightWidth}px`, "--wb-bottom-h": `${bottomHeight}px` },
  });
  const railSlot = hasRail ? el("div", "hud-wb-rail") : null;
  if (railSlot && rail instanceof Node) railSlot.append(rail);
  const topLeft = el("div", "hud-wb-top-left"), topCenter = el("div", "hud-wb-top-center"), topRight = el("div", "hud-wb-top-right");
  const top = h("header", { class: "hud-wb-top" + (showTop ? "" : " is-hidden-slot") }, topLeft, topCenter, topRight);
  const scrim = el("div", "hud-wb-scrim");

  let stateLeft = !showLeft || leftCollapsed, stateRight = !showRight || rightCollapsed, stateBottom = !showBottom || bottomCollapsed, density = "wide";

  const makePane = (cls, title, collapsed, which) => {
    const headActions = h("div", { class: "hud-box-meta" }, h("button", {
      type: "button", class: "hud-btn ghost xs icon-only", title: `收起${title}`,
      onClick: () => api.setPaneOpen(which, false),
    }, createIcon("close", 12)));
    const head = h("div", { class: "hud-pane-head" }, h("span", { class: "hud-pane-title", title, text: title }), headActions);
    const body = el("div", "hud-pane-body hud-scroll");
    const clip = h("div", { class: "hud-pane-clip" }, h("div", { class: "hud-pane-track" }, head, body));
    const pane = h("aside", { class: cls + (collapsed ? " collapsed" : "") }, clip);
    return { pane, head, headActions, body };
  };
  const makeToggleBtn = (title, icon, getClosed, which) => h("button", {
    type: "button", class: "hud-btn sm icon-only", title: `切换${title}`,
    onClick: () => api.setPaneOpen(which, getClosed()),
  }, createIcon(icon, 14));

  const leftToggleBtn = makeToggleBtn(leftTitle, "panelLeft", () => stateLeft, "left");
  const bottomToggleBtn = makeToggleBtn(bottomTitle, "panelBottom", () => stateBottom, "bottom");
  const rightToggleBtn = makeToggleBtn(rightTitle, "panelRight", () => stateRight, "right");
  const leftObj = makePane("hud-wb-left", leftTitle, stateLeft, "left");
  const rightObj = makePane("hud-wb-right", rightTitle, stateRight, "right");
  const bottomObj = makePane("hud-wb-bottom", bottomTitle, stateBottom, "bottom");
  const main = el("main", "hud-wb-main");
  const statusHintEl = el("span", "hud-truncate", "就绪");
  const statusLeft = h("div", { class: "hud-wb-status-group" }, statusHintEl);
  const statusRight = el("div", "hud-wb-status-group");
  const status = h("footer", { class: "hud-wb-status" + (showStatus ? "" : " is-hidden-slot") }, statusLeft, statusRight);

  const bindResize = (handle, mode, readStart, onMoveSize, resetSizes) => {
    let s0 = null;
    attachDragSession(handle, {
      mode,
      onStart() { s0 = readStart(); handle.classList.add("dragging"); },
      onMove(ctx) { onMoveSize(s0, ctx); },
      onEnd() { handle.classList.remove("dragging"); },
      onCancel() { handle.classList.remove("dragging"); onMoveSize(s0, { dx: 0, dy: 0 }); },
    });
    handle.addEventListener("dblclick", resetSizes);
  };
  const setVar = (k, v) => root.style.setProperty(k, `${Math.round(v)}px`);

  if (showLeft) {
    const sp = h("div", { class: "hud-splitter hud-splitter-right", title: "拖动调整左栏宽度，双击重置" });
    leftObj.pane.append(sp);
    bindResize(sp, "resize-x", () => leftObj.pane.getBoundingClientRect().width,
      (w0, c) => setVar("--wb-left-w", clamp(w0 + c.dx, 168, Math.min(440, root.clientWidth * 0.45))),
      () => setVar("--wb-left-w", leftWidth));
  }
  if (showRight) {
    const sp = h("div", { class: "hud-splitter hud-splitter-left", title: "拖动调整右栏宽度，双击重置" });
    rightObj.pane.append(sp);
    bindResize(sp, "resize-x", () => rightObj.pane.getBoundingClientRect().width,
      (w0, c) => setVar("--wb-right-w", clamp(w0 - c.dx, 180, Math.min(480, root.clientWidth * 0.48))),
      () => setVar("--wb-right-w", rightWidth));
  }
  if (showBottom) {
    const sp = h("div", { class: "hud-splitter hud-splitter-top", title: "拖动调整底栏高度，双击重置" });
    bottomObj.pane.append(sp);
    bindResize(sp, "resize-y", () => bottomObj.pane.getBoundingClientRect().height,
      (h0, c) => setVar("--wb-bottom-h", clamp(h0 - c.dy, 96, Math.max(140, root.clientHeight * 0.56))),
      () => setVar("--wb-bottom-h", bottomHeight));
    const mountJunc = (cls, title, obj, wVar, sign, minW, maxW, maxRatio, defW) => {
      const j = h("div", { class: `hud-junction ${cls}`, title });
      root.append(j);
      bindResize(j, "drag", () => [obj.pane.getBoundingClientRect().width, bottomObj.pane.getBoundingClientRect().height],
        ([w0, h0], c) => {
          setVar(wVar, clamp(w0 + sign * c.dx, minW, Math.min(maxW, root.clientWidth * maxRatio)));
          setVar("--wb-bottom-h", clamp(h0 - c.dy, 96, Math.max(140, root.clientHeight * 0.56)));
        }, () => { setVar(wVar, defW); setVar("--wb-bottom-h", bottomHeight); });
      obj.junction = j;
    };
    if (showLeft) mountJunc("hud-wb-junc-l", "交叉点：同时拖动调整左栏宽与底栏高（双击重置）", leftObj, "--wb-left-w", 1, 168, 440, 0.45, leftWidth);
    if (showRight) mountJunc("hud-wb-junc-r", "交叉点：同时拖动调整右栏宽与底栏高（双击重置）", rightObj, "--wb-right-w", -1, 180, 480, 0.48, rightWidth);
  }

  let paneSettleRaf = 0;
  const syncPanes = (animate = true) => {
    const entering = [];
    for (const [obj, btn, closed] of [[leftObj, leftToggleBtn, stateLeft], [rightObj, rightToggleBtn, stateRight], [bottomObj, bottomToggleBtn, stateBottom]]) {
      const wasClosed = obj.pane.classList.contains("collapsed");
      obj.pane.classList.toggle("collapsed", closed); obj.pane.inert = closed;
      btn.classList.toggle("active", !closed); btn.setAttribute("aria-pressed", String(!closed));
      if (animate && density !== "narrow" && wasClosed && !closed && !prefersReducedMotion()) {
        obj.pane.classList.remove("is-entering");
        entering.push(obj.pane);
      }
    }
    if (entering.length && typeof requestAnimationFrame === "function") {
      requestAnimationFrame(() => {
        for (const p of entering) p.classList.add("is-entering");
        setTimeout(() => { for (const p of entering) p.classList.remove("is-entering"); }, 190);
      });
    }
    if (animate && density !== "narrow" && typeof requestAnimationFrame === "function") {
      if (paneSettleRaf) cancelAnimationFrame(paneSettleRaf);
      paneSettleRaf = requestAnimationFrame(() => { paneSettleRaf = 0; window.dispatchEvent(new CustomEvent("hud-pane-settled")); });
    }
    if (leftObj.junction) leftObj.junction.style.display = (stateLeft || stateBottom || density === "narrow") ? "none" : "flex";
    if (rightObj.junction) rightObj.junction.style.display = (stateRight || stateBottom || density === "narrow") ? "none" : "flex";
    scrim.classList.toggle("visible", density === "narrow" && (!stateLeft || !stateRight));
  };
  scrim.addEventListener("click", () => { stateLeft = stateRight = true; syncPanes(); });
  if (showLeft) topLeft.append(leftToggleBtn);
  if (showBottom) topRight.append(bottomToggleBtn);
  if (showRight) topRight.append(rightToggleBtn);

  const errorEl = el("div", "hud-error hud-selectable");
  root.append(...(railSlot ? [railSlot] : []), top, leftObj.pane, main, rightObj.pane, bottomObj.pane, scrim, status, errorEl);
  parent.append(root);

  const updateDensity = () => {
    const w = root.clientWidth || window.innerWidth;
    const next = w < 760 ? "narrow" : w < 1100 ? "compact" : "wide";
    if (next !== density) {
      density = next; root.dataset.density = density;
      if (density === "narrow") { stateLeft = stateRight = true; }
      syncPanes(false);
    }
  };
  const syncTopHeight = () => { const th = Math.round(top.getBoundingClientRect().height); if (th > 0) root.style.setProperty("--wb-top-actual-h", `${th}px`); };
  observeResize(root, () => { updateDensity(); syncTopHeight(); });
  observeResize(top, syncTopHeight);
  window.addEventListener("resize", () => { updateDensity(); syncTopHeight(); });
  updateDensity(); syncTopHeight(); syncPanes();

  const api = {
    el: root, rail: railSlot, top, topLeft, topCenter, topRight,
    left: leftObj.body, leftPane: leftObj.pane, leftActions: leftObj.headActions,
    right: rightObj.body, rightPane: rightObj.pane, rightActions: rightObj.headActions,
    bottom: bottomObj.body, bottomPane: bottomObj.pane, bottomActions: bottomObj.headActions,
    main, status, statusLeft, statusRight, errorEl, layout: layoutKey || "custom",
    setPaneOpen(which, open) {
      const want = Boolean(open);
      if (which === "left") { stateLeft = !want; if (want && density === "narrow") stateRight = true; }
      else if (which === "right") { stateRight = !want; if (want && density === "narrow") stateLeft = true; }
      else if (which === "bottom") stateBottom = !want;
      syncPanes();
    },
    getDensity: () => density,
    setStatusHint(text) { statusHintEl.textContent = text; statusHintEl.title = text; },
    reportError(msg) { errorEl.style.display = "block"; errorEl.textContent += String(msg) + "\n"; },
  };
  return api;
}

export function snapDragValue(val, min = 0, max = 1000, snapPoints = null, threshold = 14) {
  const clamped = clamp(Number(val) || 0, min, max);
  if (!Array.isArray(snapPoints) || !snapPoints.length || !(threshold > 0)) return { value: clamped, snapped: false, snapPoint: null };
  let best = null, bestDist = Infinity;
  for (const pt of snapPoints) {
    const p = clamp(Number(pt), min, max), d = Math.abs(clamped - p);
    if (d <= threshold && d < bestDist) { best = p; bestDist = d; }
  }
  return best !== null ? { value: best, snapped: true, snapPoint: best } : { value: clamped, snapped: false, snapPoint: null };
}

export function createDragHandle(opts = {}) {
  const {
    orientation = "horizontal", value: initValue = null, defaultValue = initValue,
    min = 0, max = 1000, step = 12, invert = false, snapPoints = null, snapThreshold = 14,
    springSnap = true, divider = true, label = "拖动调整尺寸，双击重置",
    onStart = null, onDrag = null, onEnd = null, onReset = null,
  } = opts;
  const isHorizBar = orientation !== "vertical", stateful = initValue !== null && initValue !== undefined;
  let curValue = stateful ? clamp(Number(initValue), min, max) : 0, startVal = curValue, lastRawVal = curValue;
  const resetTarget = defaultValue != null ? clamp(Number(defaultValue), min, max) : curValue;

  const root = h("div", {
    class: `hud-drag-handle is-${isHorizBar ? "horizontal" : "vertical"}${divider ? " has-divider" : ""}`,
    role: "separator", "aria-orientation": isHorizBar ? "horizontal" : "vertical", "aria-label": label, tabIndex: 0, title: label,
  }, h("span", { class: "hud-drag-handle-pill", "aria-hidden": "true" }));

  const syncAria = (v) => {
    if (!stateful) return;
    root.setAttribute("aria-valuemin", String(min)); root.setAttribute("aria-valuemax", String(max));
    root.setAttribute("aria-valuenow", String(Math.round(v)));
  };
  syncAria(curValue);
  const emitDrag = (v, delta, snapped = false) => {
    curValue = v; syncAria(v);
    onDrag?.({ value: v, delta, ratio: max > min ? (v - min) / (max - min) : 0, snapped });
  };
  const valSpring = stateful ? createSpring({ value: curValue, min, max, ...HUD_SPRING_SETTLE, onUpdate: (v) => emitDrag(v, 0, false) }) : null;

  attachDragSession(root, {
    mode: isHorizBar ? "resize-y" : "resize-x",
    onStart(ctx) { valSpring?.stop(); startVal = lastRawVal = curValue; root.classList.add("dragging"); onStart?.({ value: curValue, event: ctx.event }); },
    onMove(ctx) {
      const rawDelta = (isHorizBar ? ctx.dy : ctx.dx) * (invert ? -1 : 1);
      if (!stateful) { onDrag?.({ value: rawDelta, delta: rawDelta, ratio: 0, snapped: false }); return; }
      const nextRaw = clamp(startVal + rawDelta, min, max);
      lastRawVal = nextRaw;
      const res = ctx.event?.altKey ? { value: nextRaw, snapped: false } : snapDragValue(nextRaw, min, max, snapPoints, snapThreshold);
      root.classList.toggle("is-snapped", res.snapped);
      if (valSpring) valSpring.jump(res.value); else emitDrag(res.value, rawDelta, res.snapped);
    },
    onEnd(ctx) {
      root.classList.remove("dragging", "is-snapped");
      if (stateful && Array.isArray(snapPoints) && snapPoints.length && !ctx.event?.altKey) {
        const res = snapDragValue(lastRawVal, min, max, snapPoints, snapThreshold * 1.35);
        if (res.snapped) {
          if (springSnap && valSpring) valSpring.setTarget(res.value, HUD_SPRING_SETTLE); else emitDrag(res.value, 0, true);
          onEnd?.({ value: res.value, snapped: true }); return;
        }
      }
      onEnd?.({ value: curValue, snapped: false });
    },
    onCancel() {
      root.classList.remove("dragging", "is-snapped");
      if (stateful) { if (springSnap && valSpring) valSpring.setTarget(startVal, HUD_SPRING_SETTLE); else emitDrag(startVal, 0, false); }
      onEnd?.({ value: startVal, snapped: false, cancelled: true });
    },
  });
  const animateTo = (t, isReset = false) => {
    const next = clamp(Number(t), min, max);
    if (springSnap && valSpring) valSpring.setTarget(next, HUD_SPRING_SETTLE); else emitDrag(next, 0, false);
    if (isReset) onReset?.(next);
  };
  root.addEventListener("dblclick", () => (stateful ? animateTo(resetTarget, true) : onReset?.(0)));
  root.addEventListener("keydown", (e) => {
    if (!stateful) return;
    const mul = e.shiftKey ? 4 : 1, dir = invert ? -1 : 1;
    if (e.key === (isHorizBar ? "ArrowUp" : "ArrowLeft")) { e.preventDefault(); animateTo(curValue - step * mul * dir); }
    else if (e.key === (isHorizBar ? "ArrowDown" : "ArrowRight")) { e.preventDefault(); animateTo(curValue + step * mul * dir); }
    else if (e.key === "Home") { e.preventDefault(); animateTo(min); }
    else if (e.key === "End") { e.preventDefault(); animateTo(max); }
    else if (e.key === "Enter" || e.key === " ") { e.preventDefault(); animateTo(resetTarget, true); }
  });
  return {
    el: root, getValue: () => curValue,
    setValue(v, { animate = false } = {}) {
      if (!stateful) return;
      const c = clamp(Number(v), min, max);
      if (animate && valSpring) valSpring.setTarget(c, HUD_SPRING_SETTLE);
      else if (valSpring) valSpring.setImmediate(c); else emitDrag(c, 0, false);
    },
    reset() { if (stateful) animateTo(resetTarget, true); },
    destroy() { valSpring?.stop(); },
  };
}

export function createSplitPane(opts = {}) {
  const { direction = "horizontal", ratio = 0.5, minA = 110, minB = 110 } = opts;
  const isHoriz = direction !== "vertical", lbl = isHoriz ? "拖动调整左右分栏，双击重置" : "拖动调整上下分栏，双击重置";
  const paneA = el("div", "hud-split-pane"), paneB = el("div", "hud-split-pane");
  const gutter = h("div", { class: "hud-split-gutter", role: "separator", "aria-orientation": isHoriz ? "vertical" : "horizontal", "aria-label": lbl, title: lbl, tabIndex: 0 });
  const wrap = h("div", { class: `hud-split ${isHoriz ? "horizontal" : "vertical"}` }, paneA, gutter, paneB);
  let curRatio = clamp(ratio, 0.1, 0.9), startSize = 0, totalSize = 1;
  const applyRatio = (r) => {
    curRatio = clamp(r, 0.1, 0.9);
    paneA.style.flex = `0 0 calc(${(curRatio * 100).toFixed(2)}% - 5px)`;
    paneB.style.flex = "1 1 0";
    gutter.setAttribute("aria-valuenow", String(Math.round(curRatio * 100)));
  };
  applyRatio(curRatio);
  attachDragSession(gutter, {
    mode: isHoriz ? "resize-x" : "resize-y",
    onStart() {
      const ra = paneA.getBoundingClientRect(), rw = wrap.getBoundingClientRect();
      startSize = isHoriz ? ra.width : ra.height; totalSize = Math.max(1, (isHoriz ? rw.width : rw.height) - 10);
      gutter.classList.add("dragging");
    },
    onMove(ctx) { applyRatio(clamp(startSize + (isHoriz ? ctx.dx : ctx.dy), minA, Math.max(minA, totalSize - minB)) / totalSize); },
    onEnd() { gutter.classList.remove("dragging"); },
    onCancel() { gutter.classList.remove("dragging"); },
  });
  gutter.addEventListener("dblclick", () => applyRatio(ratio));
  gutter.addEventListener("keydown", (e) => {
    const st = e.shiftKey ? 0.1 : 0.03;
    if (e.key === (isHoriz ? "ArrowLeft" : "ArrowUp")) { e.preventDefault(); applyRatio(curRatio - st); }
    else if (e.key === (isHoriz ? "ArrowRight" : "ArrowDown")) { e.preventDefault(); applyRatio(curRatio + st); }
    else if (e.key === "Enter" || e.key === " ") { e.preventDefault(); applyRatio(ratio); }
  });
  return { el: wrap, paneA, paneB, setRatio: applyRatio, getRatio: () => curRatio };
}

export function createQuadSplit(opts = {}) {
  const { ratioX = 0.5, ratioY = 0.5, min = 44, snapPx = 10 } = opts;
  let mode = "h-spine", rxTop = clamp(ratioX, 0.15, 0.85), rxBot = rxTop, ryLeft = clamp(ratioY, 0.15, 0.85), ryRight = ryLeft;
  const topLeft = el("div", "hud-quad-pane"), topRight = el("div", "hud-quad-pane"), bottomLeft = el("div", "hud-quad-pane"), bottomRight = el("div", "hud-quad-pane");
  const segVTop = el("div", "hud-quad-seg v"), segVBot = el("div", "hud-quad-seg v"), segHLeft = el("div", "hud-quad-seg h"), segHRight = el("div", "hud-quad-seg h");
  const junction = h("div", { class: "hud-junction hud-quad-junc", title: "四向交叉点：同时拖动四格比例 · 双击重置对齐" });
  const root = h("div", { class: "hud-quad" }, topLeft, topRight, bottomLeft, bottomRight, segVTop, segVBot, segHLeft, segHRight, junction);
  const segs = [segVTop, segVBot, segHLeft, segHRight];
  const isFused = () => Math.abs(rxTop - rxBot) < 1e-4 && Math.abs(ryLeft - ryRight) < 1e-4;
  const setBox = (n, left, top, width, height) => Object.assign(n.style, { left, top, width, height });

  const renderLayout = () => {
    const g = 5, hg = 2.5, fused = isFused();
    if (mode === "h-spine") {
      const y = ryLeft * 100, xt = rxTop * 100, xb = rxBot * 100;
      setBox(topLeft, "0", "0", `calc(${xt}% - ${hg}px)`, `calc(${y}% - ${hg}px)`);
      setBox(topRight, `calc(${xt}% + ${hg}px)`, "0", `calc(${100 - xt}% - ${hg}px)`, `calc(${y}% - ${hg}px)`);
      setBox(bottomLeft, "0", `calc(${y}% + ${hg}px)`, `calc(${xb}% - ${hg}px)`, `calc(${100 - y}% - ${hg}px)`);
      setBox(bottomRight, `calc(${xb}% + ${hg}px)`, `calc(${y}% + ${hg}px)`, `calc(${100 - xb}% - ${hg}px)`, `calc(${100 - y}% - ${hg}px)`);
      setBox(segVTop, `calc(${xt}% - ${hg}px)`, "0", `${g}px`, `calc(${y}% - ${hg}px)`);
      setBox(segVBot, `calc(${xb}% - ${hg}px)`, `calc(${y}% + ${hg}px)`, `${g}px`, `calc(${100 - y}% - ${hg}px)`);
      setBox(segHLeft, "0", `calc(${y}% - ${hg}px)`, `${xt}%`, `${g}px`);
      setBox(segHRight, `${xt}%`, `calc(${y}% - ${hg}px)`, `${100 - xt}%`, `${g}px`);
    } else {
      const x = rxTop * 100, yl = ryLeft * 100, yr = ryRight * 100;
      setBox(topLeft, "0", "0", `calc(${x}% - ${hg}px)`, `calc(${yl}% - ${hg}px)`);
      setBox(bottomLeft, "0", `calc(${yl}% + ${hg}px)`, `calc(${x}% - ${hg}px)`, `calc(${100 - yl}% - ${hg}px)`);
      setBox(topRight, `calc(${x}% + ${hg}px)`, "0", `calc(${100 - x}% - ${hg}px)`, `calc(${yr}% - ${hg}px)`);
      setBox(bottomRight, `calc(${x}% + ${hg}px)`, `calc(${yr}% + ${hg}px)`, `calc(${100 - x}% - ${hg}px)`, `calc(${100 - yr}% - ${hg}px)`);
      setBox(segVTop, `calc(${x}% - ${hg}px)`, "0", `${g}px`, `${yl}%`);
      setBox(segVBot, `calc(${x}% - ${hg}px)`, `${yl}%`, `${g}px`, `${100 - yl}%`);
      setBox(segHLeft, "0", `calc(${yl}% - ${hg}px)`, `calc(${x}% - ${hg}px)`, `${g}px`);
      setBox(segHRight, `calc(${x}% + ${hg}px)`, `calc(${yr}% - ${hg}px)`, `calc(${100 - x}% - ${hg}px)`, `${g}px`);
    }
    root.classList.toggle("is-decoupled", !fused);
    Object.assign(junction.style, fused ? { left: `${(rxTop * 100).toFixed(2)}%`, top: `${(ryLeft * 100).toFixed(2)}%`, display: "flex" } : { display: "none" });
  };
  const applyAll = (nx, ny) => { mode = "h-spine"; rxTop = rxBot = clamp(nx, 0.14, 0.86); ryLeft = ryRight = clamp(ny, 0.14, 0.86); renderLayout(); };
  const clearHi = () => segs.forEach((s) => s.classList.remove("hi", "dragging"));

  const bindSegment = (seg, axis, which) => {
    const isV = axis === "v", pair = isV ? [segVTop, segVBot] : [segHLeft, segHRight];
    const getZone = (ev) => {
      const r = seg.getBoundingClientRect();
      const u = isV ? (ev.clientY - r.top) / Math.max(1, r.height) : (ev.clientX - r.left) / Math.max(1, r.width);
      return classifyEdgeZone(u, which === "bot" || which === "right", which === "top" || which === "left");
    };
    seg.addEventListener("pointermove", (ev) => {
      clearHi();
      const coupled = (mode === (isV ? "v-spine" : "h-spine")) || (isFused() && getZone(ev) === "coupled");
      seg.title = coupled ? `整条${isV ? "竖" : "横"}边联动拖动（移到靠外半段可单独解耦）` : `独立拖动本侧${isV ? "竖" : "横"}边（距对齐 10px 内自动磁吸融合 · 按 Alt 免吸附）`;
      if (coupled) pair.forEach((p) => p.classList.add("hi")); else seg.classList.add("hi");
    });
    seg.addEventListener("pointerleave", () => { if (!seg.classList.contains("dragging")) clearHi(); });

    let st = null, rw = 1, rh = 1, dragCoupled = true;
    attachDragSession(seg, {
      mode: isV ? "resize-x" : "resize-y",
      onStart(_c, ev) {
        const rr = root.getBoundingClientRect(); rw = Math.max(1, rr.width); rh = Math.max(1, rr.height);
        st = { mode, rxTop, rxBot, ryLeft, ryRight };
        const fused = isFused();
        dragCoupled = (mode === (isV ? "v-spine" : "h-spine") && !fused) || (fused && getZone(ev) === "coupled");
        if (!dragCoupled) { if (isV) { mode = "h-spine"; ryRight = ryLeft; } else { mode = "v-spine"; rxBot = rxTop; } }
        if (dragCoupled) pair.forEach((p) => p.classList.add("dragging")); else seg.classList.add("dragging");
      },
      onMove(ctx, ev) {
        const minR = Math.min(0.38, min / (isV ? rw : rh)), snapR = ev.altKey ? 0 : snapPx / (isV ? rw : rh);
        const snapTo = (v, other) => (Math.abs(v - other) <= snapR ? other : v);
        if (isV) {
          if (dragCoupled) rxTop = rxBot = clamp(st.rxTop + ctx.dx / rw, minR, 1 - minR);
          else if (which === "top") rxTop = snapTo(clamp(st.rxTop + ctx.dx / rw, minR, 1 - minR), rxBot);
          else rxBot = snapTo(clamp(st.rxBot + ctx.dx / rw, minR, 1 - minR), rxTop);
        } else {
          if (dragCoupled) ryLeft = ryRight = clamp(st.ryLeft + ctx.dy / rh, minR, 1 - minR);
          else if (which === "left") ryLeft = snapTo(clamp(st.ryLeft + ctx.dy / rh, minR, 1 - minR), ryRight);
          else ryRight = snapTo(clamp(st.ryRight + ctx.dy / rh, minR, 1 - minR), ryLeft);
        }
        renderLayout();
      },
      onEnd: clearHi,
      onCancel() { ({ mode, rxTop, rxBot, ryLeft, ryRight } = st); clearHi(); renderLayout(); },
    });
  };
  bindSegment(segVTop, "v", "top"); bindSegment(segVBot, "v", "bot");
  bindSegment(segHLeft, "h", "left"); bindSegment(segHRight, "h", "right");

  let jx = rxTop, jy = ryLeft, jw = 1, jh = 1;
  attachDragSession(junction, {
    mode: "drag",
    onStart() { const rr = root.getBoundingClientRect(); jw = Math.max(1, rr.width); jh = Math.max(1, rr.height); jx = rxTop; jy = ryLeft; junction.classList.add("dragging"); },
    onMove(ctx) { applyAll(clamp(jx + ctx.dx / jw, Math.min(0.38, min / jw), 1 - Math.min(0.38, min / jw)), clamp(jy + ctx.dy / jh, Math.min(0.38, min / jh), 1 - Math.min(0.38, min / jh))); },
    onEnd() { junction.classList.remove("dragging"); },
    onCancel() { junction.classList.remove("dragging"); applyAll(jx, jy); },
  });
  junction.addEventListener("dblclick", () => applyAll(ratioX, ratioY));
  applyAll(rxTop, ryLeft);
  return { el: root, topLeft, topRight, bottomLeft, bottomRight, setRatios: applyAll, getState: () => ({ mode, rxTop, rxBot, ryLeft, ryRight, fused: isFused() }) };
}

/* ==========================================================================
 * v1.0 4-Zone Floating HUD Shell (100% Compatible + Collision-Free Upgrade)
 * ========================================================================== */

export function createHudShell(opts = {}) {
  ensureTooltipGlobalListeners();
  const {
    parent = document.body, drawerLabel = "管线参数", leftLabel = "面板",
    defaultDrawerOpen = false, theme = null, typography = null, hideHotkey = "KeyH", onHiddenChange = null,
  } = opts;
  if (theme) applyTheme(theme);
  if (typography) applyTypography(typography);
  else if (typeof document !== "undefined" && !document.documentElement.dataset.hudOs) applyTypography({ autoDetect: true });

  const topLeft = el("div", "hud-top-left-stack hud-layer hud-scroll narrow-collapsed");
  const topBarZone = el("div", "hud-top-bar-zone hud-layer");
  const bottomBarZone = el("div", "hud-bottom-bar-zone hud-layer");
  const drawer = el("aside", "hud-drawer hud-glass hud-layer hud-scroll");
  const narrowScrim = h("div", { class: "hud-narrow-scrim hud-layer", onClick: () => {
    if (!isNarrow()) return;
    leftNarrowOpen = false; drawerOpen = false; syncPanels();
  } });
  const errorEl = h("div", { class: "hud-error hud-selectable", id: opts.errorId || "err" });
  const fatalTitleEl = el("h2", "", "初始化受限");
  const fatalMsgEl = el("p", "hud-wrap", "");
  const fatalOverlay = h("div", { class: "hud-fatal-overlay hud-hidden-el", role: "alertdialog", "aria-modal": "true" },
    h("div", { class: "hud-fatal-card hud-glass hud-selectable" }, fatalTitleEl, fatalMsgEl));
  let drawerOpen = Boolean(defaultDrawerOpen), leftNarrowOpen = false, hudHidden = false;
  const isNarrow = () => window.innerWidth < 760;
  let wasNarrow = isNarrow();

  // Prevent scrollable floating panels from leaking wheel zoom to a parent 3D viewport
  topLeft.addEventListener("wheel", (e) => e.stopPropagation(), { passive: true });
  drawer.addEventListener("wheel", (e) => e.stopPropagation(), { passive: true });

  const leftToggle = h("button", { type: "button", class: "hud-left-toggle hud-glass hud-layer", title: "展开 / 收起左侧信息面板",
    dataset: { hudTipPlacement: "right" },
    onClick: () => { leftNarrowOpen = !leftNarrowOpen; if (leftNarrowOpen && isNarrow()) drawerOpen = false; syncPanels(); } });
  const drawerToggle = h("button", { type: "button", class: "hud-drawer-toggle hud-glass hud-layer", title: "展开 / 收起技术参数面板（按 H 隐藏全部 UI）",
    dataset: { hudTipPlacement: "left" },
    onClick: () => { drawerOpen = !drawerOpen; if (drawerOpen && isNarrow()) leftNarrowOpen = false; syncPanels(); } });

  const measureBarNaturalW = (node) => {
    if (!node || node.classList.contains("hud-hidden-el") || node.offsetHeight <= 0) return 0;
    const track = node.querySelector(":scope > .hud-bar-track");
    const pinned = node.querySelector(":scope > .hud-bar-pinned");
    if (track) {
      return Math.max(node.offsetWidth, track.scrollWidth + (pinned ? pinned.offsetWidth + 5 : 0) + 18);
    }
    return node.offsetWidth;
  };

  const syncBottomClearance = () => {
    if (isNarrow()) {
      bottomBarZone.classList.remove("is-left-cleared", "is-right-cleared");
      return;
    }
    const bbRect = bottomBarZone.getBoundingClientRect();
    const tlRect = topLeft.getBoundingClientRect();
    const vw = window.innerWidth;
    if (bbRect.height <= 0) {
      bottomBarZone.classList.remove("is-left-cleared", "is-right-cleared");
      return;
    }
    let maxBarW = 0;
    for (const c of bottomBarZone.children) {
      const w = measureBarNaturalW(c);
      if (w > maxBarW) maxBarW = w;
    }
    if (maxBarW <= 0) {
      bottomBarZone.classList.remove("is-left-cleared", "is-right-cleared");
      return;
    }
    // Use actual visible children bottom so container padding doesn't false-trigger clearance
    let leftBottom = 0;
    for (const c of topLeft.children) {
      if (c.offsetHeight > 0) leftBottom = Math.max(leftBottom, c.getBoundingClientRect().bottom);
    }
    leftBottom = Math.min(leftBottom, tlRect.bottom);
    const leftVert = tlRect.width > 0 && leftBottom > bbRect.top - 12;
    const leftEdge = tlRect.right + 10;

    const drawerW = drawerOpen ? (drawer.offsetWidth || 296) : 0;
    const drawerBottom = drawerOpen ? 58 + drawer.offsetHeight : 0;
    const rightVert = drawerOpen && drawerW > 0 && drawerBottom > bbRect.top - 12;
    const rightEdge = vw - (drawerW + 14) - 10;

    let needLeft = leftVert && (vw - maxBarW) * 0.5 < leftEdge;
    let needRight = false;
    if (rightVert) {
      const zoneL = needLeft ? leftEdge : 14;
      const zoneW = Math.max(0, vw - 14 - zoneL);
      const barRight = zoneL + Math.max(0, (zoneW - maxBarW) * 0.5) + Math.min(maxBarW, zoneW);
      if (barRight > rightEdge) needRight = true;
    }
    if (needRight && !needLeft && leftVert) {
      const zoneR = rightEdge;
      const zoneW = Math.max(0, zoneR - 14);
      const barLeft = 14 + Math.max(0, (zoneW - maxBarW) * 0.5);
      if (barLeft < leftEdge) needLeft = true;
    }
    bottomBarZone.classList.toggle("is-left-cleared", needLeft);
    bottomBarZone.classList.toggle("is-right-cleared", needRight);
  };

  const syncPanels = () => {
    const narrow = isNarrow();
    drawer.classList.toggle("collapsed", !drawerOpen);
    drawer.inert = !drawerOpen;
    drawerToggle.classList.toggle("active", drawerOpen);
    setButtonIcon(drawerToggle, drawerOpen ? "chevronUp" : "sliders", drawerLabel, 13);
    topLeft.classList.toggle("narrow-collapsed", !leftNarrowOpen);
    topLeft.inert = narrow && !leftNarrowOpen;
    leftToggle.classList.toggle("active", leftNarrowOpen);
    setButtonIcon(leftToggle, leftNarrowOpen ? "chevronUp" : "panelLeft", leftLabel, 13);
    const narrowSheetOpen = narrow && (leftNarrowOpen || drawerOpen);
    topBarZone.classList.toggle("is-narrow-obscured", narrowSheetOpen);
    bottomBarZone.classList.toggle("is-narrow-obscured", narrowSheetOpen);
    narrowScrim.classList.toggle("visible", narrowSheetOpen);
    syncBottomClearance();
    requestAnimationFrame(syncBottomClearance);
  };
  const onResize = () => {
    const narrow = isNarrow();
    if (narrow !== wasNarrow) {
      wasNarrow = narrow;
      leftNarrowOpen = false;
      syncPanels();
    } else {
      syncBottomClearance();
    }
  };
  syncPanels();
  parent.append(narrowScrim, leftToggle, topLeft, topBarZone, bottomBarZone, drawerToggle, drawer, errorEl, fatalOverlay);
  observeResize(document.documentElement, onResize);
  observeResize(topLeft, syncBottomClearance);
  observeResize(drawer, syncBottomClearance);
  observeResize(bottomBarZone, syncBottomClearance);
  window.addEventListener("resize", onResize);
  requestAnimationFrame(syncBottomClearance);

  const setHidden = (hidden) => {
    hudHidden = Boolean(hidden);
    document.body.classList.toggle("hud-hidden", hudHidden);
    onHiddenChange?.(hudHidden);
  };

  if (hideHotkey) {
    window.addEventListener("keydown", (e) => {
      if (!isEditableElement(document.activeElement) && e.code === hideHotkey && !e.ctrlKey && !e.metaKey && !e.altKey) {
        setHidden(!hudHidden);
      }
    });
  }
  return {
    topLeft, topBarZone, bottomBarZone, drawer, drawerToggle, leftToggle, errorEl, fatalOverlay,
    setDrawerOpen(open) { drawerOpen = Boolean(open); if (drawerOpen && isNarrow()) leftNarrowOpen = false; syncPanels(); },
    isDrawerOpen: () => drawerOpen,
    setHidden,
    isHidden: () => hudHidden,
    syncLayout: syncBottomClearance,
    reportError(msg) { errorEl.style.display = "block"; errorEl.textContent += String(msg) + "\n"; },
    showFatalError(title, msg) {
      fatalTitleEl.textContent = title || "初始化受限";
      fatalMsgEl.textContent = String(msg || "");
      fatalOverlay.classList.remove("hud-hidden-el");
    },
    hideFatalError() { fatalOverlay.classList.add("hud-hidden-el"); },
  };
}

export function createIdentityCard(opts = {}) {
  const {
    badge = "WebGPU", title = "", tag = "", subtitle = "", entities = null,
    entityTitle = "列表", entityUnit = "项", entityCollapsed = false, onEntityToggle = null,
  } = opts;
  const badgeEl = el("span", "hud-badge tone-accent", badge);
  const titleSpan = h("span", { title, text: title }), tagEl = el("small", "", tag);
  const titleRow = h("div", { class: "hud-title-row" }, badgeEl, h("h1", null, titleSpan, tagEl));
  const subEl = h("p", { class: "hud-subtitle", title: subtitle, text: subtitle });
  const card = h("div", { class: "hud-id-card hud-glass" }, titleRow, subtitle ? subEl : null);

  let entitySec = null, entityGrid = null, entityCountPill = null, entityCollapse = null, entityTogBtn = null;
  let currentEntities = [], entitiesDisabled = false;
  const setEntityCollapsed = (c) => {
    if (!entitySec || !entityCollapse) return;
    const next = Boolean(c);
    entitySec.classList.toggle("collapsed", next);
    entityCollapse.setCollapsed(next);
    if (entityTogBtn) setButtonIcon(entityTogBtn, next ? "chevronDown" : "chevronUp", "", 12);
    onEntityToggle?.(next);
  };
  const renderEntities = (list) => {
    currentEntities = list || [];
    if (!entitySec) {
      entityCountPill = el("span", "hud-pill", `${currentEntities.length} ${entityUnit}`);
      entityGrid = el("div", "hud-entity-grid hud-scroll");
      entityCollapse = createCollapse(entityGrid, { collapsed: entityCollapsed });
      entityTogBtn = h("button", { type: "button", class: "hud-mini-btn icon-only", title: "展开 / 收起列表",
        onClick: () => setEntityCollapsed(!entitySec.classList.contains("collapsed")) }, createIcon(entityCollapsed ? "chevronDown" : "chevronUp", 12));
      entitySec = h("div", { class: "hud-entity-section" + (entityCollapsed ? " collapsed" : "") },
        h("div", { class: "hud-card-head" }, el("span", "hud-card-title", entityTitle), h("div", { class: "hud-card-actions" }, entityCountPill, entityTogBtn)),
        entityCollapse.el,
      );
      card.append(entitySec);
    }
    patchText(entityCountPill, `${currentEntities.length} ${entityUnit}`);
    recyclePool(entityGrid, currentEntities.length, () => {
      const dot = el("span", "hud-entity-dot");
      const av = h("img", { class: "hud-entity-avatar hud-hidden-el", loading: "lazy", alt: "" });
      const lbl = el("span");
      const btn = h("button", { type: "button", class: "hud-entity-btn" }, av, dot, lbl);
      av.addEventListener("error", () => { av.classList.add("hud-hidden-el"); dot.classList.remove("hud-hidden-el"); });
      btn.addEventListener("click", () => { if (!btn.disabled) btn._ent?.onClick?.(btn._ent, btn); });
      return { el: btn, av, dot, lbl };
    }, (slot, i) => {
      const ent = currentEntities[i];
      slot.el._ent = ent;
      slot.el.classList.toggle("active", Boolean(ent.active));
      slot.el.disabled = Boolean(entitiesDisabled || ent.disabled);
      slot.el.dataset.entityId = String(ent.id);
      slot.el.title = ent.title || ent.label;
      slot.dot.style.background = ent.accent2 && ent.color ? `linear-gradient(135deg, ${ent.color}, ${ent.accent2})` : (ent.color || "");
      if (ent.avatar) {
        if (slot.av.dataset.src !== ent.avatar) { slot.av.dataset.src = ent.avatar; slot.av.src = ent.avatar; }
        slot.av.style.borderColor = ent.color || "";
        slot.av.classList.remove("hud-hidden-el");
        slot.dot.classList.add("hud-hidden-el");
      } else {
        slot.av.classList.add("hud-hidden-el");
        slot.dot.classList.remove("hud-hidden-el");
      }
      patchText(slot.lbl, ent.label);
    });
  };
  if (entities?.length > 0) renderEntities(entities);

  return {
    el: card, badgeEl,
    setBadge(text, { tone = "accent" } = {}) {
      patchText(badgeEl, text);
      badgeEl.className = "hud-badge" + (tone ? ` tone-${tone}` : "");
    },
    setTitle(newTitle, newTag) { titleSpan.textContent = titleSpan.title = newTitle; if (newTag !== undefined) { tagEl.textContent = newTag; tagEl.title = newTag; } },
    setSubtitle(s) { subEl.textContent = subEl.title = s; if (s && !subEl.isConnected) titleRow.after(subEl); },
    setEntities: renderEntities,
    setEntitiesDisabled(dis) {
      entitiesDisabled = Boolean(dis);
      if (!entityGrid) return;
      for (const b of entityGrid.querySelectorAll(".hud-entity-btn")) b.disabled = entitiesDisabled || Boolean(b._ent?.disabled);
    },
    setActiveEntity(id) {
      if (!entityGrid) return;
      const sid = String(id);
      for (const b of entityGrid.querySelectorAll(".hud-entity-btn")) {
        const act = b.dataset.entityId === sid;
        b.classList.toggle("active", act);
        if (b._ent) b._ent.active = act;
      }
    },
    setEntityCollapsed,
    isEntityCollapsed: () => Boolean(entitySec?.classList.contains("collapsed")),
    get entityGrid() { return entityGrid; },
  };
}

export function createPerfMonitor(opts = {}) {
  const dot = el("span", "hud-perf-dot"), fpsEl = el("span", "hud-perf-fps", "-- FPS");
  const low1El = el("span", "hud-perf-dim hud-num hud-hidden-el", "");
  const msEl = el("span", "hud-perf-dim hud-num", "-- ms");
  const cpuEl = el("span", "hud-perf-dim hud-num", "");
  const resEl = el("span", "hud-perf-dim hud-perf-extra hud-num hud-perf-right", "--×--");
  const detailEl = el("span", "hud-perf-dim hud-perf-detail", opts.initialDetail || "initializing…");
  const tagEl = el("span", "hud-badge xs hud-hidden-el", "");
  const headRow = h("div", { class: "hud-perf-row" }, dot, fpsEl, low1El, msEl, resEl);
  const metricsRow = h("div", { class: "hud-perf-row hud-perf-extra hud-hidden-el" }, cpuEl);
  const detailRow = h("div", { class: "hud-perf-row hud-perf-extra" }, detailEl, tagEl);
  let splitMetrics = false;
  const ensureSplitMetrics = () => {
    if (splitMetrics) return;
    splitMetrics = true;
    msEl.classList.add("hud-perf-right");
    metricsRow.classList.remove("hud-hidden-el");
    metricsRow.append(resEl);
  };
  const card = h("div", {
    class: "hud-perf hud-glass" + (opts.compact ? " compact" : ""), id: opts.id || undefined,
    title: "点击切换精简 / 完整性能监控", onClick: () => card.classList.toggle("compact"),
  }, headRow, metricsRow, detailRow);
  return {
    el: card,
    setCompact(c) { card.classList.toggle("compact", Boolean(c)); },
    update({ fps, low1Fps, frameMs, cpuMs, gpuMs, width, height, dpr, detail, tooltip, idle, status, tag, tagTone }) {
      if (idle) {
        patchText(fpsEl, "休眠 · 0%");
        if (!low1El.classList.contains("hud-hidden-el")) patchText(low1El, "1%低 --");
        patchText(msEl, "0.0 ms");
        if (splitMetrics) patchText(cpuEl, "JS 0.00ms");
        dot.className = "hud-perf-dot";
      } else {
        if (fps !== undefined) {
          patchText(fpsEl, `${Math.round(fps)} FPS`);
          if (!status) dot.className = "hud-perf-dot " + (fps >= 55 ? "good" : fps >= 30 ? "warn" : "bad");
        }
        if (status) dot.className = "hud-perf-dot" + (status === "idle" ? "" : ` ${status}`);
        if (low1Fps !== undefined) {
          ensureSplitMetrics();
          low1El.classList.remove("hud-hidden-el");
          patchText(low1El, `1%低 ${Math.round(low1Fps)}`);
        }
        if (frameMs !== undefined) patchText(msEl, `${frameMs.toFixed(1)} ms`);
        if (cpuMs !== undefined) {
          ensureSplitMetrics();
          patchText(cpuEl, gpuMs && gpuMs > 0 ? `JS ${cpuMs.toFixed(1)} · GPU ${gpuMs.toFixed(1)}ms` : `JS ${cpuMs.toFixed(2)}ms`);
        }
      }
      if (width && height) {
        const dprLabel = dpr && dpr !== 1 ? ` @${Number.isInteger(dpr) ? dpr : dpr.toFixed(2).replace(/\.?0+$/, "")}x` : "";
        patchText(resEl, `${width}×${height}${dprLabel}`);
      }
      if (detail !== undefined) { patchText(detailEl, detail); detailEl.title = detail; }
      if (tag !== undefined) {
        tagEl.classList.toggle("hud-hidden-el", !tag);
        if (tag) { patchText(tagEl, tag); tagEl.className = `hud-badge xs tone-${tagTone || "danger"}`; }
      }
      if (tooltip !== undefined) { card.dataset.hudTip = tooltip; }
    },
  };
}

export function createCollapsibleCard(opts = {}) {
  const { title = "", pill = "", pillTone = "", collapsed = false, id = "", onToggle = null } = opts;
  const pillEl = el("span", "hud-pill" + (pillTone ? ` tone-${pillTone}` : "") + (pill ? "" : " hud-hidden-el"), pill);
  const body = el("div", "hud-card-body");
  const collapse = createCollapse(body, { collapsed });
  const chev = createIcon("chevronDown", { size: 12, className: "hud-ic-chevron" + (collapsed ? "" : " is-open") });
  const tog = h("button", { type: "button", class: "hud-mini-btn icon-only", title: "展开 / 收起", "aria-expanded": String(!collapsed), onClick: () => setCollapsed(!card.classList.contains("collapsed")) }, chev);
  const actions = h("div", { class: "hud-card-actions" }, pillEl, tog);
  const card = h("div", { class: "hud-card hud-glass" + (collapsed ? " collapsed" : ""), id: id || undefined },
    h("div", { class: "hud-card-head" }, h("span", { class: "hud-card-title", title, text: title }), actions), collapse.el);
  const setCollapsed = (c, { silent = false } = {}) => {
    const next = Boolean(c);
    if (card.classList.contains("collapsed") === next) return;
    card.classList.toggle("collapsed", next); collapse.setCollapsed(next);
    chev.classList.toggle("is-open", !next); tog.setAttribute("aria-expanded", String(!next));
    if (!silent) onToggle?.(next);
  };
  return {
    el: card, body, actions, pillEl,
    setPill(t, { tone, title: tip } = {}) {
      patchText(pillEl, t || "");
      pillEl.classList.toggle("hud-hidden-el", !t);
      if (tone !== undefined) pillEl.className = "hud-pill" + (tone ? ` tone-${tone}` : "") + (t ? "" : " hud-hidden-el");
      if (tip !== undefined) pillEl.title = tip;
    },
    addActionButton({ id: bid, text = "", icon = "", title: tip = "", active = false, onClick }) {
      const b = h("button", {
        type: "button", id: bid || undefined, title: tip || undefined, "aria-pressed": String(Boolean(active)),
        class: "hud-mini-btn" + (active ? " active" : "") + (icon && !text ? " icon-only" : ""),
        onClick: onClick ? (e) => onClick(b, e) : undefined,
      }, icon ? createIcon(icon, 12) : null, text ? el("span", "", text) : null);
      actions.insertBefore(b, tog);
      return b;
    },
    setCollapsed,
    isCollapsed: () => card.classList.contains("collapsed"),
  };
}

export function createFloatingBar(opts = {}) {
  const track = el("div", "hud-bar-track"), pinned = el("div", "hud-bar-pinned");
  const btnLeft = h("button", { type: "button", class: "hud-scroll-arrow left", title: "向左滚动", onClick: () => { track.scrollLeft -= 140; } }, createIcon("chevronLeft", 13));
  const btnRight = h("button", { type: "button", class: "hud-scroll-arrow right", title: "向右滚动", onClick: () => { track.scrollLeft += 140; } }, createIcon("chevronRight", 13));
  const bar = h("div", { class: "hud-bar hud-glass", id: opts.id || undefined }, btnLeft, track, btnRight, pinned);
  enableHScroll(track);

  const syncOverflow = () => {
    const maxS = track.scrollWidth - track.clientWidth;
    const canL = maxS > 2 && track.scrollLeft > 2, canR = maxS > 2 && track.scrollLeft < maxS - 2;
    btnLeft.classList.toggle("visible", canL); btnRight.classList.toggle("visible", canR);
    track.classList.toggle("fade-left", canL); track.classList.toggle("fade-right", canR);
  };
  track.addEventListener("scroll", syncOverflow, { passive: true });
  observeResize(bar, syncOverflow); observeResize(track, syncOverflow);
  window.addEventListener("resize", syncOverflow);
  requestAnimationFrame(syncOverflow);
  const mount = (node, pin) => { (pin ? pinned : track).append(node); requestAnimationFrame(syncOverflow); return node; };

  return {
    el: bar, track, pinned, syncOverflow,
    setVisible(vis) {
      bar.classList.toggle("hud-hidden-el", !vis);
      if (vis) requestAnimationFrame(syncOverflow);
    },
    addElement(node, { pin = false } = {}) { return mount(node, pin); },
    addPresetGroup(items, onSelect, { pin = false } = {}) {
      const grp = el("div", "hud-btn-group"), buttons = [];
      const setActive = (id) => buttons.forEach((b) => {
        const act = b.dataset.preset === String(id);
        b.classList.toggle("active", act); b.setAttribute("aria-pressed", String(act));
      });
      const setItems = (newItems) => {
        grp.replaceChildren(); buttons.length = 0;
        for (const it of (newItems || [])) {
          const b = h("button", {
            type: "button", class: it.active ? "active" : "", text: it.label, disabled: Boolean(it.disabled),
            "aria-pressed": String(Boolean(it.active)), title: it.disabled && it.disabledReason ? it.disabledReason : it.title,
            dataset: { preset: String(it.id), ...(it.disabled && it.disabledReason ? { disabledReason: it.disabledReason } : {}) },
            onClick: () => { if (b.disabled) return; if (!it.momentary) setActive(it.id); onSelect?.(it.id, it, b); },
          });
          buttons.push(b); grp.append(b);
        }
        requestAnimationFrame(syncOverflow);
      };
      setItems(items); mount(grp, pin);
      return { el: grp, buttons, setActive, setItems };
    },
    addDivider({ pin = false } = {}) { return mount(el("div", "hud-sep"), pin); },
    addSelect({ id, title = "", width, options = [], onChange, pin = false, wheelWrap = false }) { return mount(createSelect({ id, title, width, options, onChange, wheelWrap }), pin); },
    addIconButton({ id, text, icon, title = "", onClick, pin = false }) {
      const b = h("button", { type: "button", class: "hud-icon-btn", id: id || undefined, title: title || undefined, onClick: onClick ? (e) => onClick(b, e) : undefined }, icon ? createIcon(icon, 14) : text || null);
      return mount(b, pin);
    },
    addMiniButton({ id, text, icon, title = "", active = false, onClick, pin = false }) {
      const b = h("button", {
        type: "button", id: id || undefined, title: title || undefined, "aria-pressed": String(Boolean(active)),
        class: "hud-mini-btn" + (active ? " active" : "") + (icon && !text ? " icon-only" : ""),
        onClick: onClick ? (e) => onClick(b, e) : undefined,
      }, icon ? createIcon(icon, 13) : null, text ? el("span", "", text) : null);
      return mount(b, pin);
    },
    addScrubber({ id, min = 0, max = 100, step = 0.033, value = 0, width = "180px", timeSeparator = " / ", formatTime, onInput, onScrubStart, onScrubEnd, pin = false } = {}) {
      const fmt = formatTime || ((s) => {
        const t = Math.max(0, Math.floor(s));
        return `${String(Math.floor(t / 60)).padStart(2, "0")}:${String(t % 60).padStart(2, "0")}`;
      });
      const inp = h("input", { type: "range", id: id || undefined, min: String(min), max: String(max), step: String(step), value: String(value), style: { width } });
      const timeEl = el("span", "hud-bar-time hud-num", `${fmt(value)}${timeSeparator}${fmt(max)}`);
      const wrap = h("div", { class: "hud-bar-scrubber" }, inp, timeEl);
      let scrubbing = false;
      syncRangeVisual(inp);
      inp.addEventListener("pointerdown", () => { scrubbing = true; onScrubStart?.(); });
      inp.addEventListener("input", () => {
        const v = parseFloat(inp.value) || 0;
        syncRangeVisual(inp);
        patchText(timeEl, `${fmt(v)}${timeSeparator}${fmt(parseFloat(inp.max) || 0)}`);
        onInput?.(v, inp);
      });
      const finish = () => { if (!scrubbing) return; scrubbing = false; onScrubEnd?.(); };
      inp.addEventListener("change", finish);
      window.addEventListener("pointerup", finish);
      window.addEventListener("pointercancel", finish);
      mount(wrap, pin);
      return {
        el: wrap, input: inp, timeEl,
        setMax(m) { inp.max = Number(m).toFixed(3); syncRangeVisual(inp); },
        setValue(v, dur) {
          inp.value = Number(v).toFixed(3);
          syncRangeVisual(inp);
          if (dur !== undefined) patchText(timeEl, `${fmt(v)}${timeSeparator}${fmt(dur)}`);
        },
        setTimeText(txt) { patchText(timeEl, txt); },
      };
    },
    addVolume({ id, value = 0.7, width = "64px", title = "音量", onInput, pin = false } = {}) {
      let lastNonZero = value > 0 ? value : 0.7;
      const inp = h("input", { type: "range", id: id || undefined, min: "0", max: "1", step: "0.05", value: String(value), style: { width }, title });
      const muteBtn = h("button", { type: "button", class: "hud-mini-btn icon-only", title: "静音 / 恢复", onClick: () => {
        const cur = parseFloat(inp.value) || 0;
        const next = cur > 0 ? 0 : lastNonZero;
        inp.value = String(next); syncRangeVisual(inp);
        setButtonIcon(muteBtn, next <= 0 ? "volumeOff" : "volume", "", 13);
        onInput?.(next, inp);
      } }, createIcon(value <= 0 ? "volumeOff" : "volume", 13));
      syncRangeVisual(inp);
      inp.addEventListener("input", () => {
        const v = parseFloat(inp.value) || 0;
        if (v > 0) lastNonZero = v;
        syncRangeVisual(inp);
        setButtonIcon(muteBtn, v <= 0 ? "volumeOff" : "volume", "", 13);
        onInput?.(v, inp);
      });
      const wrap = h("div", { class: "hud-bar-vol" }, muteBtn, inp);
      mount(wrap, pin);
      return {
        el: wrap, input: inp, muteBtn,
        setValue(v) {
          const n = clamp(Number(v) || 0, 0, 1);
          if (n > 0) lastNonZero = n;
          inp.value = String(n); syncRangeVisual(inp);
          setButtonIcon(muteBtn, n <= 0 ? "volumeOff" : "volume", "", 13);
        },
      };
    },
  };
}

export function createDrawerSection(opts = {}) {
  const { title = "", collapsed = opts.open != null ? !opts.open : false, collapsible = true, body: initialBody = null, onModifyChange = null } = opts;
  const body = el("div", "hud-section-body"), collapse = createCollapse(body, { collapsed });
  if (initialBody != null) {
    if (Array.isArray(initialBody)) body.append(...initialBody.filter((n) => n != null));
    else body.append(initialBody);
  }
  let tog = null, chev = null;
  const head = h("div", { class: "hud-section-head" }, h("span", { class: "hud-section-title", title, text: title }));
  const sec = h("section", { class: "hud-section" + (collapsed ? " collapsed" : ""), dataset: { sectionTitle: title } }, head, collapse.el);
  const setCollapsed = (c) => {
    const next = Boolean(c);
    sec.classList.toggle("collapsed", next); collapse.setCollapsed(next);
    if (chev) chev.classList.toggle("is-open", !next);
    if (tog) tog.setAttribute("aria-expanded", String(!next));
  };
  if (collapsible) {
    chev = createIcon("chevronDown", { size: 12, className: "hud-ic-chevron" + (collapsed ? "" : " is-open") });
    tog = h("button", { type: "button", class: "hud-mini-btn icon-only", "aria-expanded": String(!collapsed), onClick: () => setCollapsed(!sec.classList.contains("collapsed")) }, chev);
    head.append(tog);
    head.addEventListener("click", (e) => {
      if (e.target.closest("button, a, input, select")) return;
      setCollapsed(!sec.classList.contains("collapsed"));
    });
  }

  const controls = [];
  const register = (entry) => { controls.push(entry); if (entry.row) entry.row.dataset.hudParam = (entry.label || "").toLowerCase(); return entry; };
  const notifyModify = () => onModifyChange?.();

  const makeCheck = ({ id, label, title = "", checked = false, defaultValue = checked, onChange }, isSwitch, mountTarget = body) => {
    let def = Boolean(defaultValue);
    const inp = h("input", { type: "checkbox", id: id || undefined, class: isSwitch ? "hud-switch-input" : "", checked: Boolean(checked) });
    const txt = h("span", { title: title || label, text: label });
    const row = h("label", { class: isSwitch ? "hud-switch-row" : "hud-check-row", title: title || undefined }, ...(isSwitch ? [txt, inp] : [inp, txt]));
    const isModified = () => inp.checked !== def;
    const sync = () => { row.classList.toggle("is-modified", isModified()); notifyModify(); };
    const setValue = (v, emit = false) => {
      const next = Boolean(v);
      const changed = inp.checked !== next;
      inp.checked = next; sync();
      if (emit && changed) onChange?.(inp.checked, inp);
    };
    inp.addEventListener("change", () => { sync(); onChange?.(inp.checked, inp); });
    mountTarget.append(row); sync();
    return register({
      row, input: inp, label, isModified, sync, setValue,
      setDefault(v) { def = Boolean(v); sync(); },
      reset: () => setValue(def, true),
    });
  };

  return {
    el: sec, body, controls, setCollapsed,
    resetAll() { for (const c of controls) c.reset?.(); },
    getModifiedCount: () => controls.reduce((acc, c) => acc + (c.isModified?.() ? 1 : 0), 0),
    addSlider({ id, label, min, max, step = 1, value, defaultValue = value, outputId, format, title = "", onInput }) {
      const fmt = format || ((v) => String(v));
      let defVal = Number(defaultValue);
      const modDot = h("span", { class: "hud-mod-dot", title: "点击重置为默认值", onClick: (e) => { e.stopPropagation(); setVal(defVal, true); } });
      const lbl = h("span", { class: "hud-slider-label", onClick: (e) => { if (e.altKey) { e.preventDefault(); setVal(defVal, true); } } },
        modDot, h("span", { title: title || `${label}（双击滑块或拖动数值微调）`, text: label }));
      const inp = h("input", { type: "range", id: id || undefined, min: String(min), max: String(max), step: String(step), value: String(value) });
      const out = h("output", { id: outputId || undefined, title: "拖动调节(Shift精调) · 单击精确输入 · Alt+点击/双击重置" });
      const row = h("div", { class: "hud-slider-row" }, lbl, inp, out);
      const isModified = () => Math.abs(Number(inp.value) - defVal) > Number(step) * 0.01;
      const sync = () => { out.textContent = fmt(Number(inp.value)); syncRangeVisual(inp); row.classList.toggle("is-modified", isModified()); notifyModify(); };
      const setVal = (n, emit = true) => {
        inp.value = String(Math.round(clamp(Number(n), Number(min), Number(max)) / Number(step)) * Number(step));
        sync(); if (emit) onInput?.(Number(inp.value), inp, out);
      };
      inp.addEventListener("input", () => { sync(); onInput?.(Number(inp.value), inp, out); });
      inp.addEventListener("pointerdown", (e) => { if (e.altKey) { e.preventDefault(); setVal(defVal, true); } });
      inp.addEventListener("dblclick", () => setVal(defVal, true));
      let scrubStart = Number(value), outDragged = false;
      attachDragSession(out, {
        mode: "scrub", threshold: 3, shouldStart: (e) => !e.altKey,
        onStart() { scrubStart = Number(inp.value); outDragged = true; },
        onMove(ctx, ev) { setVal(scrubStart + ctx.dx * ((Number(max) - Number(min)) / 180) * (ev.shiftKey ? 0.1 : (ev.ctrlKey || ev.metaKey) ? 4 : 1), true); },
        onEnd() { setTimeout(() => { outDragged = false; }, 0); },
        onCancel() { setVal(scrubStart, true); setTimeout(() => { outDragged = false; }, 0); },
      });
      out.addEventListener("click", (e) => {
        if (outDragged) return;
        if (e.altKey) { e.preventDefault(); setVal(defVal, true); return; }
        openInlineNumberEdit(out, { value: Number(inp.value), min: Number(min), max: Number(max), step: Number(step), onCommit: (v) => setVal(v, true) });
      });
      out.addEventListener("dblclick", (e) => { e.preventDefault(); setVal(defVal, true); });
      body.append(row); sync();
      return register({
        row, input: inp, output: out, label, sync, setValue: setVal,
        setDefault(v) { defVal = Number(v); sync(); },
        isModified, reset: () => setVal(defVal, true),
      });
    },
    addToggle(cfg) { return makeCheck(cfg, false); },
    addSwitch(cfg) { return makeCheck(cfg, true); },
    addToggleGrid(items) {
      const grid = el("div", "hud-check-grid"), map = {};
      for (const it of items) { const hdl = makeCheck(it, false, grid); if (it.id) map[it.id] = hdl.input; }
      body.append(grid);
      return { grid, map };
    },
    addSelect({ id, label, title = "", options = [], onChange }) {
      let defVal = String((options.find((o) => o.selected) || options[0])?.value ?? "");
      const sel = createSelect({ id, title: title || undefined, options, onChange: (v, n) => { sync(); onChange?.(v, n); } });
      const row = h("div", { class: "hud-field-row" }, h("label", { title: title || label, text: label }), sel);
      const isModified = () => sel.value !== defVal;
      const sync = () => { row.classList.toggle("is-modified", isModified()); notifyModify(); };
      body.append(row); sync();
      return register({
        row, select: sel, label, isModified, sync,
        setValue(v, emit = false) {
          const changed = sel.value !== String(v);
          sel.value = String(v); sync();
          if (emit && changed) onChange?.(sel.value, sel);
        },
        setDefault(v) { defVal = String(v); sync(); },
        reset: () => { if (sel.value !== defVal) { sel.value = defVal; sync(); onChange?.(sel.value, sel); } },
      });
    },
    addFieldRow({ label, title = "", control, isModified = null, reset = null }) {
      const row = h("div", { class: "hud-field-row" }, h("label", { title: title || label, text: label }), control);
      const checkMod = () => Boolean(isModified?.());
      const sync = () => { row.classList.toggle("is-modified", checkMod()); notifyModify(); };
      body.append(row); sync();
      return register({ row, control, label, isModified: checkMod, sync, reset: () => { reset?.(); sync(); } });
    },
    addSegmented({ label, items = [], value = null, onChange }) {
      const def = value ?? (items[0]?.id ?? null);
      const seg = createSegmentedControl({ items, value: def, onChange: (v, it) => { row.classList.toggle("is-modified", String(v) !== String(def)); notifyModify(); onChange?.(v, it); } });
      const row = h("div", { class: "hud-field-row" }, h("label", { title: label, text: label }), seg.el);
      body.append(row);
      return register({ row, control: seg, label, isModified: () => String(seg.getValue()) !== String(def), reset: () => seg.setValue(def) });
    },
    addColor({ id, label, value = "#38bdf8", defaultValue = value, alpha = false, mode = "oklch", onInput }) {
      const dp = parseColor(defaultValue);
      const defNorm = (alpha ? rgbaToCss(dp.r, dp.g, dp.b, dp.a) : rgbaToHex(dp.r, dp.g, dp.b, 1, false)).toLowerCase();
      const picker = createColorPicker({ id, value, alpha, mode, align: "right", onChange: (val, info) => { sync(); onInput?.(val, info); } });
      const lbl = h("label", { text: label }); if (id) lbl.htmlFor = id;
      const row = h("div", { class: "hud-field-row" }, lbl, picker.el);
      const isModified = () => picker.getValue().toLowerCase() !== defNorm;
      const sync = () => { row.classList.toggle("is-modified", isModified()); notifyModify(); };
      body.append(row); sync();
      return register({ row, input: picker, picker, label, isModified, reset: () => { picker.setValue(defaultValue, { silent: false }); sync(); } });
    },
    addButtonRow(buttons = []) {
      const row = h("div", { class: "hud-btn-row" }, buttons.map((b) => {
        const btn = h("button", { type: "button", class: `hud-btn sm${b.variant ? " " + b.variant : ""}`, text: b.label, title: b.title, disabled: Boolean(b.disabled), onClick: b.onClick ? (e) => b.onClick(btn, e) : undefined });
        return btn;
      }));
      body.append(row); return row;
    },
    addStatGrid(items = []) {
      const grid = el("div", "hud-stat-grid"), map = {};
      for (const it of items) {
        const v = el("span", "hud-stat-val", it.value ?? "--"), sub = it.sub !== undefined ? el("span", "hud-stat-sub", it.sub) : null;
        const tile = h("div", { class: "hud-stat-tile" }, el("span", "hud-stat-label", it.label), v, sub);
        grid.append(tile);
        if (it.id) map[it.id] = { tile, valEl: v, subEl: sub, set(val, s) { v.textContent = val; if (sub && s !== undefined) sub.textContent = s; } };
      }
      body.append(grid); return { grid, map };
    },
    addHint(text) { const p = el("div", "hud-hint", text); body.append(p); return p; },
    addContainer(id, className = "") { const d = h("div", { class: className, id: id || undefined }); body.append(d); return d; },
  };
}

export function createInspector(opts = {}) {
  const { searchable = true, filterModified = true, placeholder = "筛选参数…", onResetAll = null } = opts;
  const wrap = el("div", "hud-box-body"), sections = [];
  let onlyModified = false, query = "", modBtn = null, resetBtn = null;

  const applyFilter = () => {
    const q = query.trim().toLowerCase();
    let totalMod = 0;
    for (const sec of sections) {
      const secMatch = q && (sec.el.dataset.sectionTitle || "").toLowerCase().includes(q);
      let visible = 0;
      for (const c of sec.controls) {
        const mod = Boolean(c.isModified?.());
        if (mod) totalMod++;
        const show = (!q || secMatch || (c.label || "").toLowerCase().includes(q)) && (!onlyModified || mod);
        c.row?.classList.toggle("hud-hidden-el", !show);
        if (show) visible++;
      }
      sec.el.classList.toggle("hud-hidden-el", (q || onlyModified) && visible === 0 && !secMatch);
      if ((q || onlyModified) && visible > 0) sec.setCollapsed(false);
    }
    if (modBtn) { modBtn.textContent = totalMod > 0 ? `已改 ${totalMod}` : "已改"; modBtn.classList.toggle("active", onlyModified); }
    if (resetBtn) { resetBtn.disabled = totalMod === 0; resetBtn.title = totalMod > 0 ? `重置全部 ${totalMod} 项已修改参数` : "当前无已修改参数"; }
  };

  if (searchable || filterModified) {
    const bar = el("div", "hud-inspector-bar");
    if (searchable) {
      const inp = h("input", { type: "search", placeholder, onInput: () => { query = inp.value; sw.classList.toggle("has-value", query.length > 0); applyFilter(); } });
      const sw = h("div", { class: "hud-search-wrap" }, inp, h("button", {
        type: "button", class: "hud-search-clear", title: "清空筛选",
        onClick: () => { inp.value = query = ""; sw.classList.remove("has-value"); applyFilter(); inp.focus(); },
      }, createIcon("close", 11)));
      bar.append(sw);
    }
    if (filterModified) {
      modBtn = h("button", { type: "button", class: "hud-btn sm", text: "已改", title: "仅显示已修改的参数", onClick: () => { onlyModified = !onlyModified; applyFilter(); } });
      resetBtn = h("button", { type: "button", class: "hud-btn sm ghost", text: "重置", disabled: true, onClick: () => {
        for (const s of sections) s.resetAll();
        onResetAll?.(); applyFilter(); showToast("已重置全部参数为默认值", { tone: "ok", duration: 1800 });
      } });
      bar.append(modBtn, resetBtn);
    }
    wrap.append(bar);
  }
  const listEl = el("div", "hud-box-body");
  wrap.append(listEl);
  return {
    el: wrap, sections, refresh: applyFilter,
    addSection(secOpts = {}) { const sec = createDrawerSection({ ...secOpts, onModifyChange: applyFilter }); sections.push(sec); listEl.append(sec.el); applyFilter(); return sec; },
  };
}

const DEFAULT_SWATCHES = ["#38bdf8", "#818cf8", "#f48fb1", "#34d399", "#f5b942", "#fb7185", "#f8fafc", "#1e293b"];

export function createColorPicker(opts = {}) {
  const { id = "", value = "#38bdf8", alpha = false, mode: initMode = "oklch", swatches = DEFAULT_SWATCHES, compact = false, align = "right", onChange = null, onInput = null } = opts;
  let cur = parseColor(value); if (!alpha) cur.a = 1;
  let lch = srgbToOklch(cur.r, cur.g, cur.b), lab = srgbToOklab(cur.r, cur.g, cur.b), hsv = srgbToHsv(cur.r, cur.g, cur.b);
  let activeMode = initMode, outputFmt = "hex", pop = null, syncPop = null;

  const getValueString = () => (alpha ? rgbaToCss(cur.r, cur.g, cur.b, cur.a) : rgbaToHex(cur.r, cur.g, cur.b, 1, false));
  const getInfo = () => ({
    r: cur.r, g: cur.g, b: cur.b, a: cur.a,
    hex: rgbaToHex(cur.r, cur.g, cur.b, 1, false), hex8: rgbaToHex(cur.r, cur.g, cur.b, cur.a, true),
    css: rgbaToCss(cur.r, cur.g, cur.b, cur.a), oklchCss: formatOklchCss(cur.r, cur.g, cur.b, cur.a),
    oklch: { ...lch }, oklab: { ...lab }, hsv: { ...hsv },
  });

  const swatchFill = el("span", "hud-color-swatch-fill"), labelSpan = el("span", "hud-num hud-color-code");
  const trigger = h("button", {
    type: "button", id: id || undefined, class: "hud-color-wrap hud-color-trigger" + (compact ? " compact" : ""),
    title: "点击打开统一调色盘（支持 OKLCH / OKLab / HSV / RGB）",
    onClick: (e) => { e.stopPropagation(); open(); },
  }, h("span", { class: "hud-color-swatch" }, swatchFill), compact ? null : labelSpan);

  const syncTrigger = () => {
    swatchFill.style.backgroundColor = rgbaToCss(cur.r, cur.g, cur.b, cur.a);
    if (!compact) {
      const hx = rgbaToHex(cur.r, cur.g, cur.b, 1, false).toUpperCase();
      labelSpan.textContent = alpha && cur.a < 0.999 ? `${hx} ${Math.round(cur.a * 100)}%` : hx;
    }
  };
  const commit = (emit) => {
    syncTrigger(); syncPop?.();
    if (emit) { const val = getValueString(), info = getInfo(); onInput?.(val, info); onChange?.(val, info); }
  };
  const setFromRgba = (r, g, b, a = cur.a, { emit = true, preserveHue = false } = {}) => {
    const pLH = lch.H, pHH = hsv.h;
    cur = { r: clamp(r, 0, 1), g: clamp(g, 0, 1), b: clamp(b, 0, 1), a: alpha ? clamp(a, 0, 1) : 1 };
    lab = srgbToOklab(cur.r, cur.g, cur.b); lch = oklabToOklch(lab.L, lab.a, lab.b); hsv = srgbToHsv(cur.r, cur.g, cur.b);
    if (preserveHue && lch.C < 0.002) lch.H = pLH;
    if (preserveHue && (hsv.s < 0.002 || hsv.v < 0.002)) hsv.h = pHH;
    commit(emit);
  };
  const setFromOklch = (L, C, H, a = cur.a, emit = true) => {
    const nL = clamp(L, 0, 1), nH = ((H % 360) + 360) % 360, nC = clamp(C, 0, Math.max(0.0001, maxOklchChroma(nL, nH)));
    const rgb = oklchToSrgb(nL, nC, nH);
    cur = { r: rgb.r, g: rgb.g, b: rgb.b, a: alpha ? clamp(a, 0, 1) : 1 };
    lch = { L: nL, C: nC, H: nH }; lab = oklchToOklab(nL, nC, nH); hsv = srgbToHsv(cur.r, cur.g, cur.b);
    commit(emit);
  };
  const setFromOklab = (L, aCh, bCh, a = cur.a, emit = true) => {
    const rgb = oklabToSrgb(clamp(L, 0, 1), aCh, bCh);
    setFromRgba(rgb.r, rgb.g, rgb.b, a, { emit });
  };
  const setFromHsv = (hh, s, v, a = cur.a, emit = true) => {
    const nh = ((hh % 360) + 360) % 360, ns = clamp(s, 0, 1), nv = clamp(v, 0, 1), rgb = hsvToSrgb(nh, ns, nv);
    cur = { r: rgb.r, g: rgb.g, b: rgb.b, a: alpha ? clamp(a, 0, 1) : 1 };
    hsv = { h: nh, s: ns, v: nv }; lab = srgbToOklab(cur.r, cur.g, cur.b); lch = oklabToOklch(lab.L, lab.a, lab.b);
    commit(emit);
  };

  const onOutside = (e) => { if (pop && !pop.contains(e.target) && !trigger.contains(e.target)) close(); };
  const onKey = (e) => { if (e.key === "Escape") close(); };
  const close = () => {
    if (!pop) return;
    dismissAnimated(pop, 125); pop = syncPop = null; trigger.classList.remove("open");
    window.removeEventListener("pointerdown", onOutside, true); window.removeEventListener("keydown", onKey); window.removeEventListener("resize", close);
  };

  const open = () => {
    if (pop) { close(); return; }
    const modeSeg = createSegmentedControl({
      value: activeMode,
      items: [{ id: "oklch", label: "OKLCH" }, { id: "oklab", label: "OKLab" }, { id: "hsv", label: "HSV" }, { id: "rgb", label: "RGB" }],
      onChange: (m) => { activeMode = m; rebuildModeView(); },
    });
    const eyeBtn = (typeof window !== "undefined" && "EyeDropper" in window) ? h("button", {
      type: "button", class: "hud-btn sm ghost icon-only", title: "屏幕取色器",
      onClick: async () => { try { const res = await new window.EyeDropper().open(); if (res?.sRGBHex) { const p = parseColor(res.sRGBHex); setFromRgba(p.r, p.g, p.b, cur.a); } } catch {} },
    }, createIcon("pipette", 13)) : null;

    const dpr = Math.min(2, typeof window !== "undefined" ? (window.devicePixelRatio || 1) : 1);
    let FW = Math.round(320 * dpr), FH = Math.round(132 * dpr);
    const fieldCanvas = h("canvas", { width: FW, height: FH }), fCtx = fieldCanvas.getContext("2d");
    let fieldImg = fCtx.createImageData(FW, FH);
    const dot = el("div", "hud-cp-dot"), fieldWrap = h("div", { class: "hud-cp-field" }, fieldCanvas, dot);
    const syncFieldSize = () => {
      const w = Math.max(120, Math.round((fieldWrap.clientWidth || 320) * dpr)), ht = Math.max(80, Math.round((fieldWrap.clientHeight || 132) * dpr));
      if (w !== FW || ht !== FH) { FW = fieldCanvas.width = w; FH = fieldCanvas.height = ht; fieldImg = fCtx.createImageData(FW, FH); }
    };

    const makeBar = (labelText, onVal) => {
      const k = el("span", "hud-cp-bar-k", labelText), cv = h("canvas", { width: 180, height: 1 }), thumb = el("div", "hud-cp-bar-thumb"), vEl = el("span", "hud-cp-bar-v");
      const track = h("div", { class: "hud-cp-bar-track" }, cv, thumb), row = h("div", { class: "hud-cp-bar-row" }, k, track, vEl);
      const upd = (cx) => { const r = track.getBoundingClientRect(); onVal(clamp((cx - r.left) / Math.max(1, r.width), 0, 1)); };
      attachDragSession(track, { mode: "scrub", onStart: (_c, ev) => upd(ev.clientX), onMove: (_c, ev) => upd(ev.clientX) });
      return { row, cv, ctx: cv.getContext("2d"), setNorm(u, t) { thumb.style.left = `${(clamp(u, 0, 1) * 100).toFixed(2)}%`; vEl.textContent = t; }, setLabel(t) { k.textContent = t; } };
    };
    const bar1 = makeBar("H", (u) => {
      if (activeMode === "oklch") setFromOklch(lch.L, lch.C, u * 360);
      else if (activeMode === "oklab") setFromOklab(u, lab.a, lab.b);
      else if (activeMode === "hsv") setFromHsv(u * 360, hsv.s, hsv.v);
      else setFromRgba(u, cur.g, cur.b);
    });
    const bar2 = makeBar("G", (u) => { if (activeMode === "rgb") setFromRgba(cur.r, u, cur.b); });
    const bar3 = makeBar("B", (u) => { if (activeMode === "rgb") setFromRgba(cur.r, cur.g, u); });
    const barAlpha = alpha ? makeBar("A", (u) => setFromRgba(cur.r, cur.g, cur.b, u, { emit: true, preserveHue: true })) : null;
    barAlpha?.row.classList.add("is-alpha");
    const slidersWrap = h("div", { class: "hud-cp-sliders" }, bar1.row, bar2.row, bar3.row, barAlpha?.row);

    const readout = el("div", "hud-cp-readout"), previewFill = el("span", "hud-color-swatch-fill");
    const codeInp = h("input", { type: "text", class: "hud-cp-code-input", spellcheck: "false" });
    const fmtBtn = h("button", { type: "button", class: "hud-btn sm ghost", text: "HEX", title: "切换 HEX / OKLCH 显示格式",
      onClick: () => { outputFmt = outputFmt === "hex" ? "oklch" : "hex"; fmtBtn.textContent = outputFmt === "hex" ? "HEX" : "LCH"; syncCodeInput(); } });
    const commitCode = () => { const p = parseColor(codeInp.value, null); if (p) setFromRgba(p.r, p.g, p.b, alpha ? p.a : 1); else syncCodeInput(); };
    codeInp.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); commitCode(); } e.stopPropagation(); });
    codeInp.addEventListener("blur", commitCode);

    const swatchRow = h("div", { class: "hud-cp-swatches" }, swatches.map((sw) => h("button", {
      type: "button", class: "hud-cp-sw", title: sw, style: { background: sw },
      onClick: () => { const p = parseColor(sw); setFromRgba(p.r, p.g, p.b); },
    })));

    const pickField = (cx, cy) => {
      const r = fieldWrap.getBoundingClientRect(), nx = clamp((cx - r.left) / Math.max(1, r.width), 0, 1), ny = clamp((cy - r.top) / Math.max(1, r.height), 0, 1);
      if (activeMode === "oklch") setFromOklch(1 - ny, nx * 0.37, lch.H);
      else if (activeMode === "oklab") setFromOklab(lab.L, (nx - 0.5) * 0.66, (0.5 - ny) * 0.66);
      else if (activeMode === "hsv") setFromHsv(hsv.h, nx, 1 - ny);
    };
    attachDragSession(fieldWrap, { mode: "scrub", onStart: (_c, ev) => pickField(ev.clientX, ev.clientY), onMove: (_c, ev) => pickField(ev.clientX, ev.clientY) });

    const paintBar = (bar, sampler) => {
      const w = bar.cv.width, img = bar.ctx.createImageData(w, 1), d = img.data;
      for (let x = 0; x < w; x++) {
        const c = sampler(x / (w - 1)), o = x * 4;
        d[o] = Math.round(clamp(c.r, 0, 1) * 255); d[o + 1] = Math.round(clamp(c.g, 0, 1) * 255);
        d[o + 2] = Math.round(clamp(c.b, 0, 1) * 255); d[o + 3] = Math.round(clamp(c.a ?? 1, 0, 1) * 255);
      }
      bar.ctx.putImageData(img, 0, 0);
    };
    const to255 = (c) => (c <= 0 ? 0 : c >= 1 ? 255 : Math.round((c <= 0.0031308 ? c * 12.92 : 1.055 * Math.pow(c, 1 / 2.4) - 0.055) * 255));
    const paintField = () => {
      const d = fieldImg.data, hatchStep = Math.max(6, Math.round(7 * dpr)), hatchW = Math.max(1, Math.round(dpr));
      if (activeMode === "oklch") {
        const rad = (lch.H * Math.PI) / 180, cosH = Math.cos(rad), sinH = Math.sin(rad), pxPerC = (FW - 1) / 0.37;
        for (let y = 0; y < FH; y++) {
          const L = 1 - y / (FH - 1), maxC = maxOklchChroma(L, lch.H), eRgb = oklabToLinearSrgb(L, maxC * cosH, maxC * sinH);
          const er = to255(eRgb.r), eg = to255(eRgb.g), eb = to255(eRgb.b), edgeX = maxC * pxPerC;
          for (let x = 0; x < FW; x++) {
            const o = (y * FW + x) * 4, dp = edgeX - x;
            if (dp >= 1.25) {
              const lin = oklabToLinearSrgb(L, (x / (FW - 1)) * 0.37 * cosH, (x / (FW - 1)) * 0.37 * sinH);
              d[o] = to255(lin.r); d[o + 1] = to255(lin.g); d[o + 2] = to255(lin.b);
            } else {
              const hatch = ((x + y) % hatchStep < hatchW) ? 0.36 : 0.21;
              const or = er * hatch, og = eg * hatch, ob = eb * hatch;
              if (dp <= -1.25) { d[o] = Math.round(or); d[o + 1] = Math.round(og); d[o + 2] = Math.round(ob); }
              else {
                const t = clamp((dp + 1.25) / 2.5, 0, 1), s = t * t * (3 - 2 * t), rim = Math.exp(-dp * dp * 1.4) * 38;
                d[o] = Math.min(255, Math.round(or + (er - or) * s + rim));
                d[o + 1] = Math.min(255, Math.round(og + (eg - og) * s + rim));
                d[o + 2] = Math.min(255, Math.round(ob + (eb - ob) * s + rim));
              }
            }
            d[o + 3] = 255;
          }
        }
      } else if (activeMode === "oklab") {
        for (let y = 0; y < FH; y++) {
          const bCh = (0.5 - y / (FH - 1)) * 0.66;
          for (let x = 0; x < FW; x++) {
            const aCh = (x / (FW - 1) - 0.5) * 0.66, lin = oklabToLinearSrgb(lab.L, aCh, bCh);
            const margin = Math.min(lin.r, lin.g, lin.b, 1 - lin.r, 1 - lin.g, 1 - lin.b), o = (y * FW + x) * 4;
            if (margin >= 0.008) { d[o] = to255(lin.r); d[o + 1] = to255(lin.g); d[o + 2] = to255(lin.b); }
            else {
              const rgb = oklabToSrgb(lab.L, aCh, bCh), hatch = ((x + y) % hatchStep < hatchW) ? 0.34 : 0.20;
              const t = clamp((margin + 0.012) / 0.02, 0, 1), mul = margin <= -0.012 ? hatch : hatch + (1 - hatch) * t * t * (3 - 2 * t);
              const rim = margin <= -0.012 ? 0 : Math.exp(-Math.pow(margin / 0.006, 2)) * 34;
              d[o] = Math.min(255, Math.round(rgb.r * 255 * mul + rim));
              d[o + 1] = Math.min(255, Math.round(rgb.g * 255 * mul + rim));
              d[o + 2] = Math.min(255, Math.round(rgb.b * 255 * mul + rim));
            }
            d[o + 3] = 255;
          }
        }
      } else if (activeMode === "hsv") {
        for (let y = 0; y < FH; y++) {
          const v = 1 - y / (FH - 1);
          for (let x = 0; x < FW; x++) {
            const rgb = hsvToSrgb(hsv.h, x / (FW - 1), v), o = (y * FW + x) * 4;
            d[o] = Math.round(rgb.r * 255); d[o + 1] = Math.round(rgb.g * 255); d[o + 2] = Math.round(rgb.b * 255); d[o + 3] = 255;
          }
        }
      }
      fCtx.putImageData(fieldImg, 0, 0);
    };
    const syncCodeInput = () => {
      if (document.activeElement !== codeInp) {
        codeInp.value = outputFmt === "oklch" ? formatOklchCss(cur.r, cur.g, cur.b, cur.a) : rgbaToHex(cur.r, cur.g, cur.b, cur.a, alpha && cur.a < 0.999).toUpperCase();
      }
    };
    let lastFieldKey = "", lastBar1Key = "", lastAlphaKey = "", fieldRaf = 0;
    const scheduleField = (key, immediate) => {
      if (immediate) { lastFieldKey = key; paintField(); return; }
      if (key === lastFieldKey) return;
      lastFieldKey = key;
      if (!fieldRaf) fieldRaf = requestAnimationFrame(() => { fieldRaf = 0; if (pop) paintField(); });
    };
    const rebuildModeView = () => {
      const isRgb = activeMode === "rgb";
      fieldWrap.style.display = isRgb ? "none" : "";
      bar2.row.style.display = bar3.row.style.display = isRgb ? "" : "none";
      bar1.setLabel(activeMode === "oklab" ? "L" : activeMode === "rgb" ? "R" : "H");
      lastFieldKey = lastBar1Key = "";
      syncAll(true);
    };
    const syncAll = (imm = false) => {
      previewFill.style.backgroundColor = rgbaToCss(cur.r, cur.g, cur.b, cur.a);
      syncCodeInput();
      if (activeMode === "oklch") {
        scheduleField(`oklch:${lch.H.toFixed(2)}`, imm);
        dot.style.left = `${(clamp(lch.C / 0.37, 0, 1) * 100).toFixed(2)}%`;
        dot.style.top = `${((1 - clamp(lch.L, 0, 1)) * 100).toFixed(2)}%`;
        if (lastBar1Key !== "oklch-hue") { lastBar1Key = "oklch-hue"; paintBar(bar1, (u) => oklchToSrgb(0.72, 0.16, u * 360)); }
        bar1.setNorm(lch.H / 360, `${Math.round(lch.H)}°`);
        readout.textContent = `L ${(lch.L * 100).toFixed(1)}% · C ${lch.C.toFixed(3)} · H ${lch.H.toFixed(1)}°`;
      } else if (activeMode === "oklab") {
        scheduleField(`oklab:${lab.L.toFixed(3)}`, imm);
        dot.style.left = `${(clamp(lab.a / 0.66 + 0.5, 0, 1) * 100).toFixed(2)}%`;
        dot.style.top = `${(clamp(0.5 - lab.b / 0.66, 0, 1) * 100).toFixed(2)}%`;
        const bk = `oklab-l:${lab.a.toFixed(2)}:${lab.b.toFixed(2)}`;
        if (bk !== lastBar1Key) { lastBar1Key = bk; paintBar(bar1, (u) => oklabToSrgb(u, lab.a, lab.b)); }
        bar1.setNorm(lab.L, `${Math.round(lab.L * 100)}%`);
        readout.textContent = `L ${(lab.L * 100).toFixed(1)}% · a ${lab.a >= 0 ? "+" : ""}${lab.a.toFixed(3)} · b ${lab.b >= 0 ? "+" : ""}${lab.b.toFixed(3)}`;
      } else if (activeMode === "hsv") {
        scheduleField(`hsv:${hsv.h.toFixed(2)}`, imm);
        dot.style.left = `${(clamp(hsv.s, 0, 1) * 100).toFixed(2)}%`;
        dot.style.top = `${((1 - clamp(hsv.v, 0, 1)) * 100).toFixed(2)}%`;
        if (lastBar1Key !== "hsv-hue") { lastBar1Key = "hsv-hue"; paintBar(bar1, (u) => hsvToSrgb(u * 360, 1, 1)); }
        bar1.setNorm(hsv.h / 360, `${Math.round(hsv.h)}°`);
        readout.textContent = `H ${Math.round(hsv.h)}° · S ${Math.round(hsv.s * 100)}% · V ${Math.round(hsv.v * 100)}%`;
      } else {
        paintBar(bar1, (u) => ({ r: u, g: cur.g, b: cur.b })); paintBar(bar2, (u) => ({ r: cur.r, g: u, b: cur.b })); paintBar(bar3, (u) => ({ r: cur.r, g: cur.g, b: u }));
        bar1.setNorm(cur.r, `${Math.round(cur.r * 255)}`); bar2.setNorm(cur.g, `${Math.round(cur.g * 255)}`); bar3.setNorm(cur.b, `${Math.round(cur.b * 255)}`);
        readout.textContent = `RGB(${Math.round(cur.r * 255)}, ${Math.round(cur.g * 255)}, ${Math.round(cur.b * 255)})`;
      }
      if (barAlpha) {
        const ak = `${Math.round(cur.r * 255)},${Math.round(cur.g * 255)},${Math.round(cur.b * 255)}`;
        if (ak !== lastAlphaKey) { lastAlphaKey = ak; paintBar(barAlpha, (u) => ({ r: cur.r, g: cur.g, b: cur.b, a: u })); }
        barAlpha.setNorm(cur.a, `${Math.round(cur.a * 100)}%`);
      }
    };

    syncPop = syncAll;
    pop = h("div", { class: "hud-popover hud-cp-pop" },
      h("div", { class: "hud-cp-top" }, modeSeg.el, eyeBtn),
      fieldWrap, slidersWrap, readout,
      h("div", { class: "hud-cp-input-row" }, h("span", { class: "hud-color-swatch lg" }, previewFill), codeInp, fmtBtn),
      swatchRow,
    );
    document.body.append(pop);
    syncFieldSize(); rebuildModeView();
    const ar = trigger.getBoundingClientRect(), pw = pop.offsetWidth, ph = pop.offsetHeight, pad = 8;
    const flipUp = ar.bottom + 6 + ph > window.innerHeight - pad && ar.top - ph - 6 >= pad;
    Object.assign(pop.style, {
      transformOrigin: `${flipUp ? "bottom" : "top"} ${align === "right" ? "right" : "left"}`,
      left: `${Math.round(clamp(align === "right" ? ar.right - pw : ar.left, pad, Math.max(pad, window.innerWidth - pw - pad)))}px`,
      top: `${Math.round(flipUp ? ar.top - ph - 6 : ar.bottom + 6)}px`,
    });
    trigger.classList.add("open");
    window.addEventListener("pointerdown", onOutside, true); window.addEventListener("keydown", onKey); window.addEventListener("resize", close);
  };
  syncTrigger();
  return {
    el: trigger, open, close, getValue: getValueString, getInfo,
    get value() { return getValueString(); },
    set value(v) { const p = parseColor(v); setFromRgba(p.r, p.g, p.b, alpha ? p.a : 1, { emit: false }); },
    setValue(v, { silent = false } = {}) { const p = parseColor(v); setFromRgba(p.r, p.g, p.b, alpha ? p.a : 1, { emit: !silent }); },
  };
}

export function resolvePieSector(dx, dy, count = 4, deadzone = 18) {
  if (!count || count <= 0 || Math.hypot(dx, dy) < deadzone) return -1;
  const deg = ((Math.atan2(dy, dx) * 180) / Math.PI + 450) % 360, step = 360 / count;
  return Math.floor(((deg + step * 0.5) % 360) / step) % count;
}

let activePieHandle = null;

export function openPieMenu(x, y, items = [], opts = {}) {
  activePieHandle?.close(false);
  const list = (items || []).slice(0, 8);
  if (!list.length) return null;
  const { radius = 86, deadzone = 18, title = "", releaseKey = null, onClose = null } = opts;
  const margin = radius + 62;
  const cx = clamp(Number(x), margin, Math.max(margin, window.innerWidth - margin));
  const cy = clamp(Number(y), margin, Math.max(margin, window.innerHeight - margin));
  const ray = el("div", "hud-pie-ray"), centerDisc = h("div", { class: "hud-pie-center" }, title ? el("span", "hud-pie-title", title) : null);
  let activeIdx = -1, closed = false;
  const nodes = list.map((it, idx) => {
    const rad = ((idx * (360 / list.length) - 90) * Math.PI) / 180;
    return h("button", {
      type: "button", class: "hud-pie-item" + (it.active ? " is-active" : ""),
      style: { left: `${Math.round(Math.cos(rad) * radius)}px`, top: `${Math.round(Math.sin(rad) * radius)}px` },
      onClick: (e) => { e.stopPropagation(); activeIdx = idx; close(true); },
    }, it.icon && HUD_ICONS[it.icon] ? createIcon(it.icon, 14) : null, el("span", "", it.label || ""));
  });
  const hub = h("div", { class: "hud-pie-hub", style: { left: `${Math.round(cx)}px`, top: `${Math.round(cy)}px` } }, ray, centerDisc, nodes);
  const overlay = h("div", { class: "hud-pie-overlay" }, hub);
  document.body.append(overlay);

  const onMove = (e) => {
    const dx = e.clientX - cx, dy = e.clientY - cy, dist = Math.hypot(dx, dy);
    const next = resolvePieSector(dx, dy, list.length, deadzone);
    if (dist >= deadzone) {
      Object.assign(ray.style, { opacity: "1", width: `${Math.min(radius - 18, dist).toFixed(1)}px`, transform: `translateY(-50%) rotate(${((Math.atan2(dy, dx) * 180) / Math.PI).toFixed(1)}deg)` });
    } else ray.style.opacity = "0";
    if (next !== activeIdx) { activeIdx = next; nodes.forEach((n, i) => n.classList.toggle("is-hot", i === activeIdx)); }
  };
  const onDown = (e) => { if (!hub.contains(e.target)) close(activeIdx >= 0); };
  const onKeyDown = (e) => {
    if (e.key === "Escape") { e.preventDefault(); close(false); }
    else if (e.key === "Enter" && activeIdx >= 0) { e.preventDefault(); close(true); }
  };
  const onKeyUp = (e) => { if (releaseKey && e.key.toLowerCase() === releaseKey.toLowerCase()) { e.preventDefault(); close(activeIdx >= 0); } };
  const close = (commit = false) => {
    if (closed) return;
    closed = true;
    window.removeEventListener("pointermove", onMove, true); window.removeEventListener("pointerdown", onDown, true);
    window.removeEventListener("keydown", onKeyDown, true); window.removeEventListener("keyup", onKeyUp, true);
    if (activePieHandle?.el === overlay) activePieHandle = null;
    const picked = commit && activeIdx >= 0 ? list[activeIdx] : null;
    dismissAnimated(overlay, 120);
    picked?.onSelect?.(picked); onClose?.(picked);
  };
  window.addEventListener("pointermove", onMove, true); window.addEventListener("pointerdown", onDown, true);
  window.addEventListener("keydown", onKeyDown, true); if (releaseKey) window.addEventListener("keyup", onKeyUp, true);
  return (activePieHandle = { el: overlay, close });
}

export function attachPieMenu(opts = {}) {
  const { key = "z", title = "", items = [], radius = 86, isEnabled = null } = opts;
  let lastX = typeof window !== "undefined" ? window.innerWidth * 0.5 : 400, lastY = typeof window !== "undefined" ? window.innerHeight * 0.5 : 300;
  const onTrack = (e) => { lastX = e.clientX; lastY = e.clientY; };
  const onKeyDown = (e) => {
    if (e.repeat || e.ctrlKey || e.metaKey || e.altKey || isEditableElement(e.target) || e.key.toLowerCase() !== key.toLowerCase() || (isEnabled && !isEnabled())) return;
    e.preventDefault();
    openPieMenu(lastX, lastY, typeof items === "function" ? items() : items, { title, radius, releaseKey: key });
  };
  if (typeof window !== "undefined") { window.addEventListener("pointermove", onTrack, { passive: true }); window.addEventListener("keydown", onKeyDown); }
  return {
    openAt: (x, y) => openPieMenu(x, y, typeof items === "function" ? items() : items, { title, radius }),
    destroy() { if (typeof window !== "undefined") { window.removeEventListener("pointermove", onTrack); window.removeEventListener("keydown", onKeyDown); } },
  };
}
