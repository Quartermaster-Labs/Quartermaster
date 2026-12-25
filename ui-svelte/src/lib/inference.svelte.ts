// What one model is doing, in detail: a lane per parallel request, the live rates,
// and the last run's figures. The one-line version for lists is stores/activity.ts.
//
// Call it while a component initialises; its effects live as long as the component.
import { untrack } from "svelte";
import { fromStore } from "svelte/store";
import { backendMetrics, liveRequests, metrics, upstreamLogs } from "../stores/api";
import { loads } from "../stores/activity";
import { modelCategory } from "./modelUtils";
import { assignLanes, BurstStats, hasStreamData, IDLE_LANE, laneFromStream, type Lane } from "./slotLanes";
import type { Model } from "./types";

// llama-server logs a timing line for the running task every 2-3 s, in both phases:
//   "task 1857 | prompt processing, n_tokens = 22902, progress = 0.35, t = 24.42 s / 937.78 tokens per second"
//   "task 1857 | n_gen = 1150, tg = 47.53 t/s, tg_3s = 52.13 t/s"
// It is the only live signal of a request that does not stream.
const TIMING_RE =
  /task\s+(\d+)\s*\|\s*(?:prompt processing, n_tokens\s*=\s*(\d+), progress\s*=\s*([\d.]+), t\s*=\s*([\d.]+)\s*s\s*\/\s*([\d.]+) tokens per second|n_gen\s*=\s*(\d+), tg\s*=\s*([\d.]+) t\/s)/g;
// Strata: "[strata] reading the prompt: 3,350 of 8,659 tokens, 2 s so far". The
// count includes a reused prefix, so a rate is the change between two lines of one
// prompt, never tokens / seconds.
const STRATA_RE = /\[strata\] reading the prompt: ([\d,]+) of ([\d,]+) tokens, ([\d.]+) s so far/g;

interface LogReading {
  phase: "prefill" | "generating";
  progress: number;
  promptTps: number;
  tps: number;
  tokens: number;
}

// Requests of one agent come a moment apart; without a hold the panel flaps to
// "Ready" between them.
const HOLD_MS = 600;

export interface LastRun {
  requests: number;
  tps: number;
  promptTps: number;
  ttftMs: number;
  /** When it ended, ISO. */
  at: string;
}

export function useInference(get: () => Model | undefined) {
  const live = fromStore(liveRequests);
  const log = fromStore(metrics);
  const logs = fromStore(upstreamLogs);
  const backends = fromStore(backendMetrics);
  const loadStates = fromStore(loads);

  const model = $derived(get());
  const id = $derived(model?.id ?? "");
  const isText = $derived(!!model && modelCategory(model) === "llm");
  const loading = $derived(model?.state === "starting");
  const load = $derived(loadStates.current[id]);

  const reqs = $derived(Object.values(live.current).filter((r) => r.model === id));
  const active = $derived(reqs.filter((r) => !r.done).sort((a, b) => a.request_id - b.request_id));

  let held = $state(false);
  $effect(() => {
    if (active.length) {
      held = true;
      return;
    }
    const t = setTimeout(() => (held = false), HOLD_MS);
    return () => clearTimeout(t);
  });
  const busy = $derived(model?.state === "ready" && (active.length > 0 || held));

  // Lanes: the slots the backend reports, else the most requests seen at once.
  const backend = $derived(backends.current[id]?.ok ? backends.current[id] : undefined);
  let peak = $state(0);
  $effect(() => {
    const n = active.length;
    if (n > untrack(() => peak)) peak = n;
    else if (!busy) peak = 0;
  });
  const laneN = $derived(Math.max(1, backend?.total_slots ?? 0, peak));
  let slots = $state<(number | null)[]>([null]);
  let queued = $state(0);
  $effect(() => {
    const r = assignLanes(untrack(() => slots), active.map((a) => a.request_id), laneN);
    slots = r.lanes;
    queued = r.queued.length;
  });

  // The log's reading, only while a lone request streams nothing: a log line does
  // not say whose it is.
  const silent = $derived(busy && isText && active.length === 1 && !hasStreamData(active[0]));
  let fromLog = $state<LogReading | null>(null);
  let stale: string | null = null;
  let seen = -1;
  let strataFirst: { total: number; done: number; s: number } | null = null;
  $effect(() => {
    if (!silent) {
      fromLog = null;
      seen = -1;
      return;
    }
    const text = logs.current.slice(-16000);
    const req = active[0].request_id;
    const last = [...text.matchAll(TIMING_RE)].at(-1);
    const strata = last ? undefined : [...text.matchAll(STRATA_RE)].at(-1);
    const line = (last ?? strata)?.[0] ?? null;
    if (seen !== req) {
      // The newest line when a request begins belongs to the one before it.
      seen = req;
      stale = line;
      strataFirst = null;
      fromLog = null;
    }
    if (!line || line === stale) return;
    stale = null;
    if (last) {
      fromLog =
        last[2] !== undefined
          ? { phase: "prefill", progress: Number(last[3]), promptTps: Number(last[5]), tps: 0, tokens: 0 }
          : { phase: "generating", progress: -1, promptTps: 0, tps: Number(last[7]), tokens: Number(last[6]) };
      return;
    }
    const [done, total, s] = [strata![1], strata![2], strata![3]].map((x) => Number(x.replace(/,/g, "")));
    if (!strataFirst || strataFirst.total !== total || done < strataFirst.done || s < strataFirst.s) strataFirst = { total, done, s };
    const span = s - strataFirst.s;
    fromLog = { phase: "prefill", progress: total > 0 ? done / total : 0, promptTps: span >= 1 ? (done - strataFirst.done) / span : 0, tps: 0, tokens: 0 };
  });

  const lanes = $derived.by<Lane[]>(() => {
    if (loading) return slots.map(() => ({ ...IDLE_LANE, mode: "loading", progress: load?.progress ?? -1 }));
    if (!busy) return slots.map(() => IDLE_LANE);
    const byId = new Map(active.map((a) => [a.request_id, a]));
    return slots.map((rid) => {
      if (rid == null) return IDLE_LANE;
      // A picture or a song has no phases to tell apart: it is being made.
      if (!isText) return { ...IDLE_LANE, id: rid, mode: "generating" };
      if (silent && fromLog) {
        return { id: rid, mode: fromLog.phase, progress: fromLog.progress, tps: fromLog.tps, promptTps: fromLog.promptTps, tokens: fromLog.tokens };
      }
      return laneFromStream(rid, byId.get(rid));
    });
  });
  const tps = $derived(lanes.reduce((a, l) => a + (l.mode === "generating" ? l.tps : 0), 0));
  const promptTps = $derived(lanes.reduce((a, l) => a + (l.mode === "prefill" ? l.promptTps : 0), 0));

  // One busy stretch, summed over its requests: per-request rates do not add up
  // unless the requests overlapped exactly.
  const burst = new BurstStats();
  let floor = 0;
  let ttftNow = $state(-1);
  let lastBurst = $state<LastRun | null>(null);
  $effect(() => {
    if (!busy) return;
    untrack(() => {
      burst.reset();
      ttftNow = -1;
      floor = log.current.reduce((a, m) => Math.max(a, m.id), 0);
    });
    const t = setInterval(() => burst.sample(tps, promptTps), 250);
    return () => {
      clearInterval(t);
      const s = burst.summary();
      const done = log.current.filter((m) => m.model === id && m.id > floor);
      const n = Math.max(s.requests, done.length);
      lastBurst = n > 1 ? { requests: n, tps: s.genTps, promptTps: s.promptTps, ttftMs: s.ttftMs, at: new Date().toISOString() } : null;
    };
  });
  $effect(() => {
    const list = reqs;
    if (!busy) return;
    untrack(() => {
      burst.observe(list.filter((r) => !r.done || burst.has(r.request_id)));
      ttftNow = burst.ttftMs;
    });
  });

  const last = $derived.by<LastRun | null>(() => {
    if (lastBurst) return lastBurst;
    const m = log.current.find((e) => e.model === id);
    if (!m) return null;
    return { requests: 1, tps: m.tokens.tokens_per_second, promptTps: m.tokens.prompt_per_second, ttftMs: m.tokens.time_to_first_ms, at: m.timestamp };
  });

  return {
    get loading() { return loading; },
    get load() { return load; },
    get busy() { return busy; },
    get lanes() { return lanes; },
    get queued() { return busy ? queued : (backend?.requests_deferred ?? 0); },
    get tps() { return tps; },
    get last() { return last; },
    /** Live while there is a live figure, the last run's otherwise. Below 0 = none. */
    get ttftMs() { return busy && ttftNow >= 0 ? ttftNow : (last?.ttftMs ?? -1); },
    get promptTps() { return busy && promptTps > 0 ? promptTps : (last?.promptTps ?? -1); },
    /** Tokens in the conversation and how many fit; 0 = unknown. */
    get ctxUsed() { return backend?.kv_cache_tokens ?? 0; },
    get ctxMax() { return backend?.n_ctx ?? 0; },
  };
}
