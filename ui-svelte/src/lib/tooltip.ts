// Themed tooltips, as a Svelte action.
//
// The app had ~230 native `title=` attributes. The OS tooltip is unstyleable,
// takes about a second to appear, renders in the system font on a system-yellow
// (Windows) or grey (macOS) chip, and can't wrap the multi-line help strings the
// config panels pass it — so most of the app's explanatory text was delivered in
// a widget that looks nothing like the app.
//
// This is an action rather than a wrapper component so a call site converts in
// place: `title={txt}` -> `use:tip={txt}`, no extra element, no layout change.
//
// ONE shared node in <body>, positioned `fixed` from the target's viewport rect:
// an in-tree absolute tooltip gets clipped by every `overflow-auto` ancestor,
// and the rail, the model table and the config modal are all scroll containers.

import { cssZoom } from "./uiZoom";

/** Help with parts: a name, the flag it writes, what it does, what happens without it. */
export interface TipText {
  title?: string;
  flag?: string;
  text: string;
  foot?: string;
}
export type TipContent = string | TipText | undefined | null;

const plain = (c: TipContent): string => (!c ? "" : typeof c === "string" ? c : [c.title, c.flag, c.text, c.foot].filter(Boolean).join("\n"));

function fill(el: HTMLElement, c: TipContent): void {
  if (!c || typeof c === "string") {
    el.style.padding = "0.375rem 0.5rem";
    el.textContent = c ?? "";
    return;
  }
  el.style.padding = "0.5625rem 0.75rem 0.625rem";
  const line = (text: string | undefined, css: string) => {
    if (!text) return [];
    const d = document.createElement("div");
    d.style.cssText = css;
    d.textContent = text;
    return [d];
  };
  el.replaceChildren(
    ...line(c.title, "font-weight:600;font-size:0.8125rem"),
    ...line(c.flag, "font-family:var(--font-mono,monospace);font-size:0.6875rem;line-height:1rem;color:var(--color-txtsecondary)"),
    ...line(c.text, c.title || c.flag ? "margin-top:0.3125rem" : ""),
    ...line(c.foot, "margin-top:0.3125rem;color:var(--color-txtsecondary)"),
  );
}

let tipEl: HTMLDivElement | null = null;
let showTimer: ReturnType<typeof setTimeout> | undefined;
let activeTarget: HTMLElement | null = null;

const DELAY_MS = 300;

// A tap is not a hover. Mobile browsers fire compatibility `mouseenter` and a
// `focus` on the element a finger lands on, and with no `mouseleave` to follow,
// the tip then sat over the screen until the next tap somewhere else. A touch
// user cannot hover anyway, so a tip is never shown for an enter or focus that
// arrives right behind a touch. Pen is left alone: a pen does hover.
const TOUCH_GRACE_MS = 800;
let lastTouchAt = -Infinity;
let touchWatch = false;
function watchTouch(): void {
  if (touchWatch || typeof window === "undefined") return;
  touchWatch = true;
  window.addEventListener(
    "pointerdown",
    (e) => {
      if (e.pointerType === "touch") {
        lastTouchAt = performance.now();
        hide();
      }
    },
    { capture: true, passive: true },
  );
}
const GAP = 8; // px between the target and the tip
const EDGE = 8; // min distance from the viewport edge

function ensureEl(): HTMLDivElement {
  if (tipEl) return tipEl;
  const el = document.createElement("div");
  el.id = "qm-tooltip";
  el.setAttribute("role", "tooltip");
  el.style.cssText = [
    "position:fixed",
    "z-index:2147483647",
    "max-width:22rem",
    "padding:0.375rem 0.5rem",
    "border-radius:0.375rem",
    "font-size:0.75rem",
    "line-height:1.125rem",
    "white-space:pre-line", // callers pass "\n"-separated help text
    "pointer-events:none",
    "opacity:0",
    "transition:opacity 120ms ease",
    "background:var(--color-surface-2)",
    "color:var(--color-txtmain)",
    "border:1px solid var(--color-card-border)",
    "box-shadow:0 4px 16px rgba(0,0,0,0.25)",
  ].join(";");
  document.body.appendChild(el);
  tipEl = el;
  return el;
}

function place(target: HTMLElement, el: HTMLDivElement): void {
  const r = target.getBoundingClientRect();
  // The tip's own rect, not offsetWidth/Height: at any interface size other than
  // 100% the offset properties report LOCAL pixels while the target's rect is in
  // visual ones, and mixing the two mis-centres the tip by the zoom factor.
  const tr = el.getBoundingClientRect();
  const w = tr.width;
  const h = tr.height;
  // Above by default; flip below when the target sits near the top of the
  // viewport (the status rail and sticky table headers both do).
  const above = r.top - GAP - h >= EDGE;
  const top = above ? r.top - GAP - h : r.bottom + GAP;
  let left = r.left + r.width / 2 - w / 2;
  left = Math.max(EDGE, Math.min(left, window.innerWidth - w - EDGE));
  // Everything above is in visual pixels; `top`/`left` are read back in the
  // tip's local ones, which the zoom then re-multiplies. See lib/uiZoom.ts.
  const z = cssZoom(el);
  el.style.top = `${(Math.round(top) / z).toFixed(2)}px`;
  el.style.left = `${(Math.round(left) / z).toFixed(2)}px`;
}

function hide(): void {
  clearTimeout(showTimer);
  if (activeTarget) activeTarget.removeAttribute("aria-describedby");
  activeTarget = null;
  if (tipEl) {
    tipEl.style.opacity = "0";
    tipEl.style.left = "-9999px"; // park it so a stale rect can't widen the page
  }
}

function show(target: HTMLElement, content: TipContent): void {
  const el = ensureEl();
  // A showModal() <dialog> paints in the browser's top layer, which NO z-index
  // in the normal layer can beat — so for a target inside one, the tip has to
  // live in that dialog. Coordinates are viewport-relative either way.
  const host = target.closest("dialog") ?? document.body;
  if (el.parentNode !== host) host.appendChild(el);
  fill(el, content);
  el.style.left = "0px";
  el.style.top = "0px";
  activeTarget = target;
  target.setAttribute("aria-describedby", el.id);
  place(target, el);
  el.style.opacity = "1";
}

export function tip(node: HTMLElement, content: TipContent) {
  let text = content;

  // The native tooltip would otherwise show up alongside ours. Keep the string
  // reachable to assistive tech via aria-label when the node has no other name.
  function syncNative(): void {
    node.removeAttribute("title");
    if (plain(text) && !node.getAttribute("aria-label") && !node.textContent?.trim()) {
      node.setAttribute("aria-label", plain(text));
    }
  }

  function onEnter(): void {
    if (!plain(text)) return;
    if (performance.now() - lastTouchAt < TOUCH_GRACE_MS) return;
    clearTimeout(showTimer);
    showTimer = setTimeout(() => show(node, text), DELAY_MS);
  }
  function onLeave(): void {
    if (activeTarget === node || !activeTarget) hide();
    else clearTimeout(showTimer);
  }
  function onKey(e: KeyboardEvent): void {
    if (e.key === "Escape") onLeave();
  }

  syncNative();
  watchTouch();
  node.addEventListener("mouseenter", onEnter);
  node.addEventListener("mouseleave", onLeave);
  node.addEventListener("focus", onEnter);
  node.addEventListener("blur", onLeave);
  node.addEventListener("keydown", onKey);
  // A scroll moves the target out from under a `fixed` tip, so drop it rather
  // than chase it. Capture phase: catches scrolls in any ancestor container.
  window.addEventListener("scroll", onLeave, true);

  return {
    update(next: TipContent) {
      text = next;
      syncNative();
      // Nothing to say any more, like a button whose panel is now open.
      if (!plain(text)) return onLeave();
      if (activeTarget === node && tipEl) {
        fill(tipEl, text);
        place(node, tipEl);
      }
    },
    destroy() {
      onLeave();
      node.removeEventListener("mouseenter", onEnter);
      node.removeEventListener("mouseleave", onLeave);
      node.removeEventListener("focus", onEnter);
      node.removeEventListener("blur", onLeave);
      node.removeEventListener("keydown", onKey);
      window.removeEventListener("scroll", onLeave, true);
    },
  };
}
