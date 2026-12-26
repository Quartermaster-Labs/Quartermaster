// What every loaded model is doing right now, for anything that draws it small: the
// side menu, the Home page, the Models list. The model page has the detailed version
// (lib/inference.svelte.ts).
import { derived, writable } from "svelte/store";
import { inFlightRequests, liveRequests, metrics, models } from "./api";
import { persistentStore } from "./persistent";
import { modelCategory } from "../lib/modelUtils";
import { laneFromStream } from "../lib/slotLanes";
import type { FireMode } from "../lib/fireField";
import type { ActivityLogEntry, Model, ModelStatus } from "../lib/types";

// ---- Loading ---------------------------------------------------------------
// No backend reports load progress, so it is estimated from how long this model took
// before. One watcher for the whole app: several views show it at once, and each
// load must be learned once.
const loadMs = persistentStore<Record<string, number>>("modelLoadMs", {});

export interface LoadState {
  startedAt: number;
  /** 0..1, or -1 with nothing to go by. */
  progress: number;
  /** Seconds left, or -1. */
  left: number;
}
export const loads = writable<Record<string, LoadState>>({});

const started = new Map<string, number>();
let known: Record<string, number> = {};
loadMs.subscribe((v) => (known = v));
let timer: ReturnType<typeof setInterval> | null = null;

function expected(id: string): number {
  if (known[id]) return known[id];
  const all = Object.values(known);
  return all.length ? all.reduce((a, b) => a + b, 0) / all.length : 0;
}

function tick(): void {
  const now = Date.now();
  const next: Record<string, LoadState> = {};
  for (const [id, at] of started) {
    const exp = expected(id);
    const ms = now - at;
    next[id] = {
      startedAt: at,
      progress: exp > 0 ? Math.min(0.99, Math.max(0.03, ms / exp)) : -1,
      left: exp > 0 && ms < exp ? Math.ceil((exp - ms) / 1000) : -1,
    };
  }
  loads.set(next);
  if (!started.size && timer) {
    clearInterval(timer);
    timer = null;
  }
}

models.subscribe((list) => {
  const state = new Map<string, ModelStatus>(list.map((m) => [m.id, m.state]));
  let changed = false;
  for (const [id, s] of state) {
    if (s === "starting" && !started.has(id)) {
      started.set(id, Date.now());
      changed = true;
    }
  }
  for (const [id, at] of [...started]) {
    const s = state.get(id);
    if (s === "starting") continue;
    started.delete(id);
    changed = true;
    const ms = Date.now() - at;
    if (s === "ready" && ms > 500 && ms < 600_000) {
      loadMs.update((v) => ({ ...v, [id]: Math.round(v[id] ? v[id] * 0.6 + ms * 0.4 : ms) }));
    }
  }
  if (started.size && !timer) timer = setInterval(tick, 250);
  if (changed) tick();
});

// ---- Activity --------------------------------------------------------------
export interface Activity {
  mode: FireMode;
  /** 0..1 while loading or reading, else -1. */
  progress: number;
  /** Tokens/s summed over its requests; 0 = unknown, or not a text model. */
  tps: number;
  /** The same for reading the prompt. */
  promptTps: number;
  tokens: number;
  /** Requests it is working on. */
  requests: number;
  /** One or two words: "Generating", "Painting", "Ready". */
  label: string;
}

const WORK: Record<string, string> = {
  llm: "Generating",
  image: "Painting",
  video: "Filming",
  "3d": "Modelling",
  segment: "Cutting out",
  music: "Composing",
  tts: "Speaking",
  transcribe: "Listening",
  embed: "Working",
  decision: "Deciding",
};

export function activityOf(m: Model, reqs: Parameters<typeof laneFromStream>[1][], load?: LoadState): Activity {
  const base = { progress: -1, tps: 0, promptTps: 0, tokens: 0, requests: reqs.length };
  if (m.state === "starting") return { ...base, mode: "loading", progress: load?.progress ?? -1, label: "Loading" };
  if (m.state === "stopping") return { ...base, mode: "idle", label: "Unloading" };
  if (!reqs.length) return { ...base, mode: "idle", label: "Ready" };
  const cat = modelCategory(m);
  if (cat !== "llm") return { ...base, mode: "generating", label: WORK[cat] };
  const lanes = reqs.map((r) => laneFromStream(r!.request_id, r));
  const writing = lanes.filter((l) => l.mode === "generating");
  if (writing.length) {
    return {
      ...base,
      mode: "generating",
      tps: writing.reduce((a, l) => a + l.tps, 0),
      tokens: writing.reduce((a, l) => a + l.tokens, 0),
      label: "Generating",
    };
  }
  const seen = lanes.filter((l) => l.progress >= 0);
  // A request that streams nothing shows no phase, so it is only "working".
  if (!seen.length) return { ...base, mode: "generating", label: "Working" };
  return { ...base, mode: "prefill", progress: seen.reduce((a, l) => a + l.progress, 0) / seen.length, promptTps: seen.reduce((a, l) => a + l.promptTps, 0), label: "Processing prompt" };
}

export const isUp = (m: Model): boolean => !m.peerID && !m.machine && (m.state === "ready" || m.state === "starting" || m.state === "stopping");

export const running = derived(models, ($m) =>
  $m.filter(isUp).sort((a, b) => (b.estVramGB || b.sizeGB || 0) - (a.estVramGB || a.sizeGB || 0) || a.id.localeCompare(b.id)),
);

/** Each model's newest finished request that says how fast it went. */
export const lastRun = derived(metrics, ($log) => {
  const out: Record<string, ActivityLogEntry> = {};
  for (const m of $log) if (!out[m.model] && m.tokens.tokens_per_second > 0) out[m.model] = m;
  return out;
});

export const activity = derived([running, liveRequests, loads, inFlightRequests], ([$run, $live, $loads, $inflight]) => {
  const out: Record<string, Activity> = {};
  const live = $inflight > 0 ? Object.values($live).filter((r) => !r.done) : [];
  for (const m of $run) out[m.id] = activityOf(m, live.filter((r) => r.model === m.id), $loads[m.id]);
  return out;
});
