// The app window's tab strip.
//
// Browser-shaped, with one difference: the DASHBOARD IS NOT A TAB. It is what
// the window is, and the name at the top of a tab's side menu is the way back to it
// (activeTabId "" means the dashboard is showing). Tabs are the things opened on
// top of it -- today the playground, on its own port, in a frame.
//
// Shell side only. The frames' half of the wire lives in lib/embed.ts.
import { get, writable } from "svelte/store";
import { embedURL } from "../lib/embed";
import { defaultEdge, type RowEdge } from "../lib/windowRow";

export interface AppTab {
  id: string;
  /** Frame src, already carrying the tab id and the shell origin. */
  url: string;
  /** Where "open in browser" sends it: the same page, minus the embed params. */
  externalURL: string;
  /** What the strip shows. The frame renames it as the open thread changes. */
  label: string;
  /** Frame is generating -- the strip's bolt. */
  busy: boolean;
  /** The frame's top row, screen px: the strip is drawn over it. */
  row: RowEdge;
}

export const appTabs = writable<AppTab[]>([]);

/** "" = the dashboard. Any other value is a tab id in `appTabs`. */
export const activeTabId = writable<string>("");

// Monotonic within a window session. Deliberately not random: lib/tabScope keys
// each tab's open-thread pointers off this id, so a stable counter means the
// first tab of the next session reopens on the thread the first tab had.
let seq = 0;

export function openTab(baseURL: string, label = "Playground"): string {
  const id = `t${++seq}`;
  const tab: AppTab = {
    id,
    url: embedURL(baseURL, id, window.location.origin),
    externalURL: baseURL,
    label,
    busy: false,
    // Until the frame has measured its own: it opens looking like the dashboard.
    row: defaultEdge(),
  };
  appTabs.update((t) => [...t, tab]);
  activeTabId.set(id);
  return id;
}

const KEPT = "qm-kept-tabs";

/** Before a reload the app asks for itself: the open tabs come back after it. */
export function keepTabs(): void {
  sessionStorage.setItem(KEPT, JSON.stringify(get(appTabs).map((t) => ({ id: t.id, url: t.externalURL, label: t.label }))));
}

/** Puts them back, behind the dashboard. Each keeps its id, and with it its open thread. */
export function restoreTabs(): void {
  try {
    const kept = JSON.parse(sessionStorage.getItem(KEPT) ?? "[]") as { id: string; url: string; label: string }[];
    sessionStorage.removeItem(KEPT);
    for (const t of kept) {
      // "?new=1" would start another empty chat in place of the one it had.
      const url = t.url.replace(/\?new=1$/, "");
      seq = Math.max(seq, Number(t.id.slice(1)) || 0);
      appTabs.update((l) => [...l, { id: t.id, url: embedURL(url, t.id, window.location.origin), externalURL: url, label: t.label, busy: false, row: defaultEdge() }]);
    }
  } catch {
    // Nothing kept.
  }
}

export function focusTab(id: string): void {
  activeTabId.set(id);
}

/** Back to the dashboard without closing anything -- the name in a tab's side menu. */
export function showDashboard(): void {
  activeTabId.set("");
}

export function closeTab(id: string): void {
  const list = get(appTabs);
  const i = list.findIndex((t) => t.id === id);
  if (i < 0) return;
  const next = list.filter((t) => t.id !== id);
  appTabs.set(next);
  // Closing the tab you are looking at falls to its right-hand neighbour, then
  // its left, then the dashboard -- the order every browser uses.
  if (get(activeTabId) === id) {
    activeTabId.set(next[i]?.id ?? next[i - 1]?.id ?? "");
  }
}

/** Applied from the frame's postMessage, like the label. */
export function setTabRow(id: string, row: RowEdge): void {
  appTabs.update((list) => list.map((t) => (t.id === id ? { ...t, row } : t)));
}

/** Applied from the frame's postMessage; ignored for a tab that just closed. */
export function setTabState(id: string, label: string, busy: boolean): void {
  appTabs.update((list) => list.map((t) => (t.id === id ? { ...t, label: label || t.label, busy } : t)));
}
