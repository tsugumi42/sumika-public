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
};

/** Creates a pixel-centered inline SVG icon node from HUD_ICONS with semantic micro-motion parts. */
export function createIcon(name, opts = {}) {
  const { size = 14, className = "" } = typeof opts === "number" ? { size: opts } : opts;
  const svg = svgEl("svg", {
    viewBox: "0 0 16 16", fill: "none", stroke: "currentColor",
    "stroke-width": "1.55", "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true",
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

export const HUD_MOTION = Object.freeze({ quick: 90, normal: 200, panel: 280, scene: 420, hoverIn: 90, hoverOut: 200 });
export const HUD_SPRING_SETTLE = Object.freeze({ duration: 0.28, bounce: 0.25 });
export const HUD_SPRING_GLIDE  = Object.freeze({ duration: 0.20, bounce: 0 });
export const HUD_SPRING_QUICK  = Object.freeze({ duration: 0.09, bounce: 0 });
export const HUD_SPRING_SCENE  = Object.freeze({ duration: 0.42, bounce: 0.25 });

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

export function createCollapse(contentEl, { collapsed = false } = {}) {
  const inner = h("div", { class: "hud-collapse-inner" }, contentEl);
  const outer = h("div", { class: "hud-collapse" + (collapsed ? " collapsed" : "") }, inner);
  let state = Boolean(collapsed);
  outer.inert = state;
  return {
    el: outer, inner, isCollapsed: () => state,
    setCollapsed(next) { state = Boolean(next); outer.classList.toggle("collapsed", state); outer.inert = state; return state; },
    toggle() { return this.setCollapsed(!state); },
  };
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
  const hasInnerConsumer = (node, dy) => {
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
    if (hasInnerConsumer(e.target, rawDelta)) return;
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

export function computePressScale(width, press = 1, { maxSinkPx = 3, maxRatio = 0.012 } = {}) {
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
  const handle = ++interactionSeq;
  activeInteractions.set(handle, mode);
  clearBrowserSelection();
  document.documentElement.dataset.hudInteracting = mode;
  return handle;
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

export function dismissAnimated(node, durationMs = 135) {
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

let activeTipNode = null, activeTipTarget = null, activeTipGroup = null, tipShowTimer = 0, tipGlobalBound = false, tipAutoTarget = null;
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
  for (const ev of ["pointerdown", "scroll"]) window.addEventListener(ev, () => { tipAutoTarget = null; removeActiveTooltip(true); }, true);
  window.addEventListener("blur", () => { tipAutoTarget = null; removeActiveTooltip(true); });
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
    if (host === tipAutoTarget) return;
    openAuto(host, false);
  }, true);

  document.addEventListener("pointerout", (e) => {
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
  const thumb = h("span", { class: "hud-seg-thumb", "aria-hidden": "true" });
  const wrap = h("div", { class: "hud-segmented has-thumb" + (stretch ? " stretch" : ""), role: "group" }, thumb);
  let current = value ?? (items[0]?.id ?? null), hasPos = false;
  const buttons = [];

  let thumbRaf = 0;
  const syncThumb = (instant = false) => {
    const act = buttons.find((b) => b.dataset.segId === String(current));
    if (!act || act.offsetWidth <= 0) return;
    if (instant || !hasPos) thumb.style.transition = "none";
    Object.assign(thumb.style, {
      width: `${Math.round(act.offsetWidth)}px`, height: `${Math.round(act.offsetHeight)}px`,
      transform: `translate3d(${Math.round(act.offsetLeft)}px, 0, 0)`, opacity: "1",
    });
    if (instant || !hasPos) {
      hasPos = true;
      if (thumbRaf) cancelAnimationFrame(thumbRaf);
      if (typeof requestAnimationFrame === "function") {
        thumbRaf = requestAnimationFrame(() => { thumbRaf = 0; thumb.style.transition = ""; });
      } else {
        thumb.style.transition = "";
      }
    }
  };
  const sync = (instant = false) => {
    for (const b of buttons) {
      const act = b.dataset.segId === String(current);
      b.classList.toggle("active", act); b.setAttribute("aria-pressed", String(act));
    }
    syncThumb(instant);
  };
  for (const it of items) {
    const b = h("button", {
      type: "button", class: it.icon && !it.label ? "icon-only" : "", disabled: Boolean(it.disabled),
      title: it.disabled && it.disabledReason ? it.disabledReason : it.title,
      dataset: { segId: String(it.id), ...(it.disabled && it.disabledReason ? { disabledReason: it.disabledReason } : {}) },
      onClick: () => { if (b.disabled || String(it.id) === String(current)) return; current = it.id; sync(false); onChange?.(current, it); },
    }, it.icon ? createIcon(it.icon, it.iconSize || 13) : null, it.label ? el("span", "", it.label) : null);
    buttons.push(b); wrap.append(b);
  }
  sync(true);
  observeResize(wrap, () => syncThumb(true));
  if (typeof requestAnimationFrame !== "undefined") requestAnimationFrame(() => syncThumb(true));

  return {
    el: wrap,
    getValue: () => current,
    setValue(v, { silent = false } = {}) {
      current = v; sync(false);
      if (!silent) onChange?.(current, items.find((x) => String(x.id) === String(v)));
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
  const bar = h("div", { class: "hud-tabs", role: "tablist" });
  let current = activeId ?? (items[0]?.id ?? null);
  const buttons = items.map((it) => h("button", {
    type: "button", role: "tab", class: "hud-tab", text: it.label, title: it.title, dataset: { tabId: String(it.id) },
    onClick: () => { if (String(it.id) === String(current)) return; current = it.id; sync(); onChange?.(current, it); },
  }));
  bar.append(...buttons);
  const sync = () => buttons.forEach((b) => {
    const act = b.dataset.tabId === String(current);
    b.classList.toggle("active", act); b.setAttribute("aria-selected", String(act));
  });
  sync();
  return {
    el: bar, getActive: () => current,
    setActive(id, { silent = false } = {}) { current = id; sync(); if (!silent) onChange?.(current); },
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

export function createWorkbenchShell(opts = {}) {
  ensureTooltipGlobalListeners();
  const {
    parent = document.body, theme = null,
    leftTitle = "资源与轨道", rightTitle = "属性检查器", bottomTitle = "分析与输出",
    showLeft = true, showRight = true, showBottom = true,
    leftCollapsed = false, rightCollapsed = false, bottomCollapsed = false,
    leftWidth = 248, rightWidth = 288, bottomHeight = 210,
  } = opts;
  if (theme) applyTheme(theme);

  const root = h("div", { class: "hud-workbench hud-root", style: { "--wb-left-w": `${leftWidth}px`, "--wb-right-w": `${rightWidth}px`, "--wb-bottom-h": `${bottomHeight}px` } });
  const topLeft = el("div", "hud-wb-top-left"), topCenter = el("div", "hud-wb-top-center"), topRight = el("div", "hud-wb-top-right");
  const top = h("header", { class: "hud-wb-top" }, topLeft, topCenter, topRight);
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
  const status = h("footer", { class: "hud-wb-status" }, statusLeft, statusRight);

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
  root.append(top, leftObj.pane, main, rightObj.pane, bottomObj.pane, scrim, status, errorEl);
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
    el: root, top, topLeft, topCenter, topRight,
    left: leftObj.body, leftPane: leftObj.pane, leftActions: leftObj.headActions,
    right: rightObj.body, rightPane: rightObj.pane, rightActions: rightObj.headActions,
    bottom: bottomObj.body, bottomPane: bottomObj.pane, bottomActions: bottomObj.headActions,
    main, status, statusLeft, statusRight, errorEl,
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
    defaultDrawerOpen = false, theme = null, hideHotkey = "KeyH", onHiddenChange = null,
  } = opts;
  if (theme) applyTheme(theme);

  const topLeft = el("div", "hud-top-left-stack hud-layer hud-scroll narrow-collapsed");
  const topBarZone = el("div", "hud-top-bar-zone hud-layer");
  const bottomBarZone = el("div", "hud-bottom-bar-zone hud-layer");
  const drawer = el("aside", "hud-drawer hud-glass hud-layer hud-scroll");
  const errorEl = h("div", { class: "hud-error hud-selectable", id: opts.errorId || "err" });
  const fatalTitleEl = el("h2", "", "初始化受限");
  const fatalMsgEl = el("p", "hud-wrap", "");
  const fatalOverlay = h("div", { class: "hud-fatal-overlay hud-hidden-el", role: "alertdialog", "aria-modal": "true" },
    h("div", { class: "hud-fatal-card hud-glass hud-selectable" }, fatalTitleEl, fatalMsgEl));
  let drawerOpen = Boolean(defaultDrawerOpen), leftNarrowOpen = false, hudHidden = false;
  const isNarrow = () => window.innerWidth < 760;

  // Prevent scrollable floating panels from leaking wheel zoom to a parent 3D viewport
  topLeft.addEventListener("wheel", (e) => e.stopPropagation(), { passive: true });
  drawer.addEventListener("wheel", (e) => e.stopPropagation(), { passive: true });

  const leftToggle = h("button", { type: "button", class: "hud-left-toggle hud-glass hud-layer", title: "展开 / 收起左侧信息面板",
    onClick: () => { leftNarrowOpen = !leftNarrowOpen; if (leftNarrowOpen && isNarrow()) drawerOpen = false; syncPanels(); } });
  const drawerToggle = h("button", { type: "button", class: "hud-drawer-toggle hud-glass hud-layer", title: "展开 / 收起技术参数面板（按 H 隐藏全部 UI）",
    onClick: () => { drawerOpen = !drawerOpen; if (drawerOpen && isNarrow()) leftNarrowOpen = false; syncPanels(); } });

  const syncBottomClearance = () => {
    if (isNarrow()) { bottomBarZone.classList.remove("is-left-cleared"); return; }
    const bbRect = bottomBarZone.getBoundingClientRect();
    const tlRect = topLeft.getBoundingClientRect();
    if (bbRect.height <= 0 || tlRect.width <= 0) { bottomBarZone.classList.remove("is-left-cleared"); return; }
    let maxBarW = 0;
    for (const c of bottomBarZone.children) {
      if (c.offsetWidth > maxBarW) maxBarW = c.offsetWidth;
    }
    const vertOverlap = tlRect.bottom > bbRect.top - 12;
    const centeredLeft = (window.innerWidth - maxBarW) * 0.5;
    bottomBarZone.classList.toggle("is-left-cleared", vertOverlap && maxBarW > 0 && centeredLeft < tlRect.right + 12);
  };

  const syncPanels = () => {
    drawer.classList.toggle("collapsed", !drawerOpen);
    drawerToggle.classList.toggle("active", drawerOpen);
    setButtonIcon(drawerToggle, drawerOpen ? "chevronUp" : "sliders", drawerLabel, 13);
    topLeft.classList.toggle("narrow-collapsed", !leftNarrowOpen);
    leftToggle.classList.toggle("active", leftNarrowOpen);
    setButtonIcon(leftToggle, leftNarrowOpen ? "chevronUp" : "panelLeft", leftLabel, 13);
    requestAnimationFrame(syncBottomClearance);
  };
  syncPanels();
  parent.append(leftToggle, topLeft, topBarZone, bottomBarZone, drawerToggle, drawer, errorEl, fatalOverlay);
  observeResize(topLeft, syncBottomClearance);
  observeResize(bottomBarZone, syncBottomClearance);
  window.addEventListener("resize", syncBottomClearance);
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
  const cpuEl = el("span", "hud-perf-dim hud-perf-extra hud-num hud-hidden-el", "");
  const resEl = el("span", "hud-perf-dim hud-perf-extra hud-num", "--×--");
  const detailEl = el("span", "hud-perf-dim", opts.initialDetail || "initializing…");
  const tagEl = el("span", "hud-badge xs hud-hidden-el", "");
  const card = h("div", {
    class: "hud-perf hud-glass" + (opts.compact ? " compact" : ""), id: opts.id || undefined,
    title: "点击切换精简 / 完整性能监控", onClick: () => card.classList.toggle("compact"),
  },
    h("div", { class: "hud-perf-row" }, dot, fpsEl, low1El, msEl, cpuEl, resEl),
    h("div", { class: "hud-perf-row hud-perf-extra" }, detailEl, tagEl),
  );
  return {
    el: card,
    setCompact(c) { card.classList.toggle("compact", Boolean(c)); },
    update({ fps, low1Fps, frameMs, cpuMs, gpuMs, width, height, dpr, detail, tooltip, idle, status, tag, tagTone }) {
      if (idle) {
        patchText(fpsEl, "休眠 · 0%");
        if (!low1El.classList.contains("hud-hidden-el")) patchText(low1El, "1%低 --");
        patchText(msEl, "0.0 ms");
        if (!cpuEl.classList.contains("hud-hidden-el")) patchText(cpuEl, "JS 0.00ms");
        dot.className = "hud-perf-dot";
      } else {
        if (fps !== undefined) {
          patchText(fpsEl, `${Math.round(fps)} FPS`);
          if (!status) dot.className = "hud-perf-dot " + (fps >= 55 ? "good" : fps >= 30 ? "warn" : "bad");
        }
        if (status) dot.className = "hud-perf-dot" + (status === "idle" ? "" : ` ${status}`);
        if (low1Fps !== undefined) {
          low1El.classList.remove("hud-hidden-el");
          patchText(low1El, `1%低 ${Math.round(low1Fps)}`);
        }
        if (frameMs !== undefined) patchText(msEl, `${frameMs.toFixed(1)} ms`);
        if (cpuMs !== undefined) {
          cpuEl.classList.remove("hud-hidden-el");
          patchText(cpuEl, gpuMs && gpuMs > 0 ? `JS ${cpuMs.toFixed(1)} / GPU ${gpuMs.toFixed(1)}ms` : `JS ${cpuMs.toFixed(2)}ms`);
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
  const tog = h("button", { type: "button", class: "hud-mini-btn icon-only", title: "展开 / 收起", onClick: () => setCollapsed(!card.classList.contains("collapsed")) }, createIcon(collapsed ? "chevronDown" : "chevronUp", 12));
  const actions = h("div", { class: "hud-card-actions" }, pillEl, tog);
  const card = h("div", { class: "hud-card hud-glass" + (collapsed ? " collapsed" : ""), id: id || undefined },
    h("div", { class: "hud-card-head" }, h("span", { class: "hud-card-title", title, text: title }), actions), collapse.el);
  const setCollapsed = (c, { silent = false } = {}) => {
    const next = Boolean(c);
    if (card.classList.contains("collapsed") === next) return;
    card.classList.toggle("collapsed", next); collapse.setCollapsed(next);
    setButtonIcon(tog, next ? "chevronDown" : "chevronUp", "", 12);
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
    addScrubber({ id, min = 0, max = 100, step = 0.033, value = 0, width = "180px", formatTime, onInput, onScrubStart, onScrubEnd, pin = false } = {}) {
      const fmt = formatTime || ((s) => {
        const t = Math.max(0, Math.floor(s));
        return `${String(Math.floor(t / 60)).padStart(2, "0")}:${String(t % 60).padStart(2, "0")}`;
      });
      const inp = h("input", { type: "range", id: id || undefined, min: String(min), max: String(max), step: String(step), value: String(value), style: { width } });
      const timeEl = el("span", "hud-bar-time hud-num", `${fmt(value)} / ${fmt(max)}`);
      const wrap = h("div", { class: "hud-bar-scrubber" }, inp, timeEl);
      let scrubbing = false;
      syncRangeVisual(inp);
      inp.addEventListener("pointerdown", () => { scrubbing = true; onScrubStart?.(); });
      inp.addEventListener("input", () => {
        const v = parseFloat(inp.value) || 0;
        syncRangeVisual(inp);
        patchText(timeEl, `${fmt(v)} / ${fmt(parseFloat(inp.max) || 0)}`);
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
          if (dur !== undefined) patchText(timeEl, `${fmt(v)} / ${fmt(dur)}`);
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
  const { title = "", collapsed = false, collapsible = true, onModifyChange = null } = opts;
  const body = el("div", "hud-section-body"), collapse = createCollapse(body, { collapsed });
  let tog = null;
  const head = h("div", { class: "hud-section-head" }, h("span", { class: "hud-section-title", title, text: title }));
  const sec = h("section", { class: "hud-section" + (collapsed ? " collapsed" : ""), dataset: { sectionTitle: title } }, head, collapse.el);
  const setCollapsed = (c) => {
    const next = Boolean(c);
    sec.classList.toggle("collapsed", next); collapse.setCollapsed(next);
    if (tog) setButtonIcon(tog, next ? "chevronDown" : "chevronUp", "", 12);
  };
  if (collapsible) {
    tog = h("button", { type: "button", class: "hud-mini-btn icon-only", onClick: () => setCollapsed(!sec.classList.contains("collapsed")) }, createIcon(collapsed ? "chevronDown" : "chevronUp", 12));
    head.append(tog);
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
