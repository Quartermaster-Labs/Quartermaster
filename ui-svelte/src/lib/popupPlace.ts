import { cssZoom } from "./uiZoom";

/**
 * Where a popup list should sit relative to the control that opened it.
 *
 * All values are LOCAL (post-zoom) pixels, except `viewportH`, which rides
 * along in the same units so a list that flipped upward can anchor with
 * `bottom` without the caller having to convert anything itself.
 */
export interface PopupPos {
  left: number;
  top: number;
  width: number;
  maxHeight: number;
  above: boolean;
  viewportH: number;
}

const GAP = 4;
const EDGE = 8;

/**
 * Measure `anchor` and decide where its popup goes.
 *
 * Shared by Select and Combobox so the two cannot drift apart: they are the
 * same popup with a different trigger, and a list that flips at a different
 * threshold or clamps to a different screen edge reads as a different widget.
 *
 * The popup is position:fixed rather than absolute so it escapes a modal body's
 * overflow clipping, but it still lives inside the component's own DOM: a
 * showModal() <dialog> paints in the browser's top layer, so a popup portalled
 * to <body> would be painted UNDER the dialog it belongs to.
 */
export function placePopup(anchor: HTMLElement): PopupPos {
  const r = anchor.getBoundingClientRect();
  // Rect and viewport are visual pixels; the list's own left/top/width are
  // local ones. Divide by the interface zoom or the list drifts off its
  // anchor - see lib/uiZoom.ts.
  const z = cssZoom(anchor);
  const below = window.innerHeight - r.bottom - GAP - EDGE;
  const above = r.top - GAP - EDGE;
  // Flip up only when the gap below is genuinely too small AND above is
  // roomier - a list that jumps sides on every few pixels of scroll is worse
  // than one that scrolls internally.
  const flip = below < 160 && above > below;
  return {
    left: Math.max(EDGE, Math.min(r.left, window.innerWidth - r.width - EDGE)) / z,
    top: (flip ? r.top - GAP : r.bottom + GAP) / z,
    width: r.width / z,
    maxHeight: Math.max(120, Math.min(280, flip ? above : below)) / z,
    above: flip,
    viewportH: window.innerHeight / z,
  };
}

/** The inline style string that puts a popup list where `placePopup` said. */
export function popupStyle(pos: PopupPos): string {
  const vertical = pos.above ? `bottom:${pos.viewportH - pos.top}px` : `top:${pos.top}px`;
  return `left:${pos.left}px; width:${pos.width}px; max-height:${pos.maxHeight}px; ${vertical}`;
}

interface Box {
  left: number;
  right: number;
  top: number;
  bottom: number;
}

/**
 * Where a menu of its own size goes: under its button with the right edges in line, moved
 * sideways to stay in the window, and above the button when only there it fits. Visual pixels.
 */
export function placeMenu(r: Box, menu: { width: number; height: number }, win: { width: number; height: number }) {
  const below = win.height - r.bottom - GAP - EDGE;
  const above = r.top - GAP - EDGE;
  const flip = menu.height > below && above > below;
  const maxHeight = Math.max(0, flip ? above : below);
  return {
    left: Math.max(EDGE, Math.min(r.right - menu.width, win.width - menu.width - EDGE)),
    top: flip ? r.top - GAP - Math.min(menu.height, maxHeight) : r.bottom + GAP,
    maxHeight,
  };
}

/** `placeMenu` for an open menu, as the inline style of a `position: fixed` element. */
export function menuStyle(anchor: HTMLElement, menu: HTMLElement): string {
  // Its natural height, not one an earlier placement capped.
  menu.style.maxHeight = "";
  const z = cssZoom(anchor);
  const at = placeMenu(anchor.getBoundingClientRect(), menu.getBoundingClientRect(), { width: window.innerWidth, height: window.innerHeight });
  return `left:${at.left / z}px; top:${at.top / z}px; max-height:${at.maxHeight / z}px`;
}

/**
 * Where a panel of a fixed width goes: under or over its button, one edge in line with the
 * button's, kept in the window. The side is chosen by the height it may grow to, not by what
 * is in it now, so a list that shrinks while one types stays where it is. Visual pixels;
 * `offset` counts from the top of the window, or from the bottom when it opens upward.
 */
export function placePanel(r: Box, want: { width: number; height: number }, win: { width: number; height: number }, align: "left" | "right" = "left") {
  const below = win.height - r.bottom - GAP - EDGE;
  const above = r.top - GAP - EDGE;
  const up = want.height > below && above > below;
  const width = Math.min(want.width, win.width - 2 * EDGE);
  return {
    left: Math.max(EDGE, Math.min(align === "right" ? r.right - width : r.left, win.width - width - EDGE)),
    width,
    up,
    offset: up ? win.height - r.top + GAP : r.bottom + GAP,
    maxHeight: Math.max(0, Math.min(want.height, up ? above : below)),
  };
}

/** `placePanel` for a panel sized in rem, as the inline style of a `position: fixed` element. */
export function panelStyle(anchor: HTMLElement, rem: { width: number; height: number }, align: "left" | "right" = "left"): string {
  const z = cssZoom(anchor);
  const want = { width: rem.width * 16 * z, height: rem.height * 16 * z };
  const at = placePanel(anchor.getBoundingClientRect(), want, { width: window.innerWidth, height: window.innerHeight }, align);
  return `left:${at.left / z}px; width:${at.width / z}px; max-height:${at.maxHeight / z}px; ${at.up ? "bottom" : "top"}:${at.offset / z}px`;
}
