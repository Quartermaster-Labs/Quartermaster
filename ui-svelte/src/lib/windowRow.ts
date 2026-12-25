// The app window's top row.
//
// The window has no caption, so its first row belongs to the page: the side menu's
// name on the left, then the tabs, then the three window buttons
// (components/TitleBar.svelte draws the last two over the page).
// This is what the pages need for that: a way to make a row drag the window, and
// a way to say where the side menu ends, so the tabs start beside it.
import { get, writable } from "svelte/store";
import { embedTabId, isEmbedded, postToShell } from "./embed";
import { isNative, titleBarMouseDown } from "./native";
import { cssZoom } from "./uiZoom";
import { uiScale } from "../stores/uiScale";

/** True where the page's first row is the window's top row, tab frames included. */
export const ownsWindowRow = isNative || isEmbedded;

/** Row height in rem. `h-11` / `pt-11` in the markup. */
export const ROW_REM = 2.75;

export interface RowEdge {
  /** Where the side menu ends and how tall the row is, in this window's pixels:
   *  a tab frame has an interface size of its own. */
  left: number;
  height: number;
}
/** This document's own edge. A frame's goes to the shell instead. */
export const rowEdge = writable<RowEdge>({ left: 0, height: 0 });

const CONTROL = "button,a,input,textarea,select,label,[role=slider],[role=menu],[contenteditable]";
const SLOP = 4; // px the mouse must travel before a press is a drag

/** Makes an element move the window, except where one of its controls is pressed. */
export function windowDrag(node: HTMLElement): { destroy(): void } | void {
  if (!ownsWindowRow) return;
  node.style.userSelect = "none";
  const onControl = (e: MouseEvent) => !!(e.target as Element).closest?.(CONTROL);

  if (isNative) {
    const down = (e: MouseEvent) => {
      if (!onControl(e)) titleBarMouseDown(e);
    };
    node.addEventListener("mousedown", down);
    return { destroy: () => node.removeEventListener("mousedown", down) };
  }

  // A frame cannot reach the window, so it asks the shell. Only once the mouse has
  // moved: that leaves an ordinary double-click for the browser to report.
  // It also lets a button marked `data-drag` be both: still, it is a click.
  let from: MouseEvent | null = null;
  let dragged = false;
  const down = (e: MouseEvent) => {
    dragged = false;
    from = e.button === 0 && (!onControl(e) || !!(e.target as Element).closest?.("[data-drag]")) ? e : null;
  };
  const move = (e: MouseEvent) => {
    if (!from) return;
    if (!(e.buttons & 1)) from = null;
    else if (Math.hypot(e.screenX - from.screenX, e.screenY - from.screenY) >= SLOP) {
      from = null;
      dragged = true;
      postToShell({ type: "qm-tab-window", tab: embedTabId, act: "drag" });
    }
  };
  const dbl = (e: MouseEvent) => {
    if (!onControl(e)) postToShell({ type: "qm-tab-window", tab: embedTabId, act: "maximize" });
  };
  // The window manager usually keeps the release of a drag; where it does not,
  // that release is no click.
  const click = (e: MouseEvent) => {
    if (!dragged) return;
    dragged = false;
    e.preventDefault();
    e.stopPropagation();
  };
  node.addEventListener("mousedown", down);
  node.addEventListener("click", click, true);
  window.addEventListener("mousemove", move);
  node.addEventListener("dblclick", dbl);
  return {
    destroy() {
      node.removeEventListener("mousedown", down);
      node.removeEventListener("click", click, true);
      window.removeEventListener("mousemove", move);
      node.removeEventListener("dblclick", dbl);
    },
  };
}

function publish(left: number): void {
  const edge = { left, height: ROW_REM * 16 * cssZoom(document.documentElement) };
  if (isEmbedded) postToShell({ type: "qm-tab-row", tab: embedTabId, ...edge, width: window.innerWidth });
  else rowEdge.set(edge);
}

/** On the side menu: keeps its right edge known, whatever moves it. */
export function menuEdge(node: HTMLElement): { destroy(): void } | void {
  if (!ownsWindowRow) return;
  const measure = () => {
    // Hidden behind a tab it measures 0; what was known still holds.
    if (node.offsetParent === null && !node.offsetWidth) return;
    // Off to the left on a narrow window (a closed sheet) it takes no room.
    publish(Math.max(0, node.getBoundingClientRect().right));
  };
  const ro = new ResizeObserver(measure);
  ro.observe(node);
  // After the zoom is applied, which happens in another subscriber.
  const stop = uiScale.subscribe(() => requestAnimationFrame(measure));
  window.addEventListener("resize", measure);
  return {
    destroy() {
      ro.disconnect();
      stop();
      window.removeEventListener("resize", measure);
    },
  };
}

/** For a page with no side menu (sign-in): the row starts at the window's edge. */
export function noMenu(): void {
  if (ownsWindowRow) publish(0);
}

/** The row's height before anything was measured, in screen pixels. */
export function defaultEdge(): RowEdge {
  const own = get(rowEdge);
  return own.height ? own : { left: 0, height: ROW_REM * 16 * cssZoom(document.documentElement) };
}
