// Where things live, for every link and button that goes there.
import { get } from "svelte/store";
import { push } from "svelte-spa-router";
import { playgroundPort } from "../stores/playgroundAuth";
import { openTab } from "../stores/appTabs";
import { startLoad } from "../stores/loadJobs";
import { isNative } from "./native";
import { playgroundTarget } from "./modelUtils";
import type { Model } from "./types";

export type ModelTab = "now" | "parameters" | "requests" | "log";

export function modelPath(id: string, tab: ModelTab = "now"): string {
  return `/model/${encodeURIComponent(id)}${tab === "now" ? "" : `/${tab}`}`;
}
export function openModel(id: string, tab: ModelTab = "now"): void {
  void push(modelPath(id, tab));
}

/** The playground's address, "" when it is not enabled. It is an app of its own, on its own port. */
export function playgroundURL(port: string, m?: Model): string {
  if (!port) return "";
  const q = m ? `?model=${encodeURIComponent(m.id)}&tab=${playgroundTarget(m)?.tab ?? "chat"}` : "";
  return `${window.location.protocol}//${window.location.hostname}:${port}/ui/${q}`;
}

/** Opens the app window's tab for a chat that has not started yet. */
export function newChatTab(): void {
  const url = playgroundURL(get(playgroundPort));
  if (url) openTab(`${url}?new=1`, "New chat");
}

/** Opens the playground: a tab in the app window, a browser tab in a browser. */
export function openPlayground(m?: Model): void {
  const url = playgroundURL(get(playgroundPort), m);
  if (!url) {
    void push("/test");
    return;
  }
  // window.open is routed to the system browser in the app window (lib/native.ts).
  if (isNative) openTab(url);
  else window.open(url, "_blank", "noopener");
}

/** Loads the model if it is not up yet, and opens it in the playground. */
export function useModel(m: Model): void {
  if (m.state === "stopped") void startLoad(m.id);
  openPlayground(m);
}
