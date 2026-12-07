<script module lang="ts">
  // Load-tracking state lives at MODULE scope so it survives this component
  // unmounting when the user navigates away from the Models page mid-load.
  // Instance-local state resets on remount, which restarted the progress bar at
  // 0% (looking like a slower/restarted load) and recorded a too-short duration
  // into the load-time EMA. Module scope persists for the page's lifetime; a
  // full reload resetting it is fine (the load is usually finished by then).
  let gLoadStart = 0;
  let gLoadId: string | null = null;
  let gPrevLoading = false;
</script>

<script lang="ts">
  import { untrack } from "svelte";
  import { tip } from "../lib/tooltip";
  import { inFlightRequests, metrics, liveRequests, upstreamLogs, backendMetrics } from "../stores/api";
  import { persistentStore } from "../stores/persistent";
  import type { Model, ActivityLogEntry } from "../lib/types";
  import { formatRelativeTime } from "../lib/activityFormat";
  import { assignLanes, BurstStats, gridShape, hasStreamData, IDLE_LANE, laneFromStream, laneReading, type Lane } from "../lib/slotLanes";
  import FireField from "./FireField.svelte";
  import { scrollFade } from "../lib/scrollFade";

  interface Props {
    // The active (loaded/staged) models shown in the top panel. Used to pick the
    // most recent completed request for an idle readout.
    models: Model[];
    /** Out: rows of fires, so the band can grow for a second row. */
    fireRows?: number;
  }
  let { models, fireRows = $bindable(1) }: Props = $props();

  // This fork serves one model on the GPU at a time (exclusive groups), so the
  // global in-flight count maps cleanly to "the active model is thinking".
  // But a fresh request first triggers a model load (state=starting) while the
  // in-flight count is already >0 — so split that out as "loading" rather than
  // mislabelling the spin-up as generation.
  // "loading" also covers the pre-spawn gap: a request can bump the in-flight
  // count before the process state flips to "starting", and during that window
  // nothing is actually serving — so treat in-flight-with-no-ready-model as
  // loading rather than letting `busy` flash "Inferencing".
  const ready = $derived(models.some((m) => m.state === "ready"));
  const loading = $derived(models.some((m) => m.state === "starting") || ($inFlightRequests > 0 && !ready));

  // Hold "active" true for a short grace period after all activity signals drop.
  // Both the in-flight count and the loading→generating handoff can briefly read
  // zero/idle (especially on a cold first prompt while the model is still
  // loading); without this hold the panel flashes its idle state mid-inference.
  const BUSY_GRACE_MS = 600;
  let activeHold = $state(false);
  let holdTimer: ReturnType<typeof setTimeout> | null = null;
  // Track whether the current active window ever saw a real in-flight request.
  // A pure model load (e.g. UI load via /upstream/, preload) flips state
  // starting→ready with no in-flight generation behind it; without this guard
  // the grace hold below would carry over into `busy` and flash "Inferencing"
  // for BUSY_GRACE_MS between load completing and the panel settling to idle.
  let sawInflight = $state(false);
  $effect(() => {
    if ($inFlightRequests > 0) sawInflight = true;
  });
  $effect(() => {
    const active = loading || $inFlightRequests > 0;
    if (active) {
      if (holdTimer) {
        clearTimeout(holdTimer);
        holdTimer = null;
      }
      activeHold = true;
    } else if (activeHold && !holdTimer) {
      holdTimer = setTimeout(() => {
        activeHold = false;
        sawInflight = false;
        holdTimer = null;
      }, BUSY_GRACE_MS);
    }
  });
  // Generating = held-active, not in the model-loading phase, and actually
  // backed by an in-flight request (not just a model load winding down).
  const busy = $derived(activeHold && !loading && sawInflight);

  let phase = $state(0);
  let now = $state(Date.now());
  let elapsedMs = $state(0);
  let startMs = $state(0);
  // Elapsed since the load began, derived from the module-scoped start so it is
  // correct immediately on remount (survives navigation mid-load).
  let loadElapsedMs = $state(0);

  // ---- Requests in flight, one lane each ----
  // Every request this panel's models are serving, by id. A finished one lingers
  // a moment with done set (stores/api.ts) so the burst can read its final
  // counts; it no longer holds a lane.
  const modelIds = $derived(new Set(models.map((m) => m.id)));
  const reqs = $derived(Object.values($liveRequests).filter((lt) => modelIds.has(lt.model)));
  const active = $derived(reqs.filter((lt) => !lt.done).sort((a, b) => a.request_id - b.request_id));
  const byId = $derived(new Map(active.map((lt) => [lt.request_id, lt])));

  // Lane count: the slots llama-server reports (/props total_slots, read
  // between requests), else the most requests seen at once this window, which
  // is all a backend without /props (Strata) offers.
  const knownSlots = $derived(models.filter((m) => m.state === "ready").reduce((s, m) => s + ($backendMetrics[m.id]?.total_slots ?? 0), 0));
  let peak = $state(0);
  $effect(() => {
    const n = active.length;
    if (n > untrack(() => peak)) peak = n;
  });
  const laneN = $derived(Math.max(1, knownSlots, peak));

  // Sticky: a request keeps its lane until it ends (lib/slotLanes.ts).
  let lanes = $state<(number | null)[]>([null]);
  let queued = $state(0);
  $effect(() => {
    const r = assignLanes(
      untrack(() => lanes),
      active.map((lt) => lt.request_id),
      laneN,
    );
    lanes = r.lanes;
    queued = r.queued.length;
  });

  // ---- The busy window ("burst") ----
  // Aggregates over every request the window served: the live readouts sum the
  // lanes, the idle readout is the whole burst's (or, for a lone request, the
  // backend's own final numbers, as before lanes existed).
  const burst = new BurstStats();
  type BurstView = { requests: number; ttftMs: number; inputTokens: number; outputTokens: number };
  const EMPTY_BURST: BurstView = { requests: 0, ttftMs: -1, inputTokens: 0, outputTokens: 0 };
  let bv = $state<BurstView>(EMPTY_BURST);
  // Held live rates, so a readout does not flash to "-" between one request
  // finishing its decode and the next one starting its own.
  let heldGen = $state(0);
  let heldPrompt = $state(0);
  // Activity-log id at the window's start: entries above it finished in it.
  let metricsFloor = 0;
  type LastBurst = BurstView & { genTps: number; promptTps: number; wallMs: number; at: string };
  let lastBurst = $state<LastBurst | null>(null);

  function snapBurst(): BurstView {
    return { requests: burst.requests, ttftMs: burst.ttftMs, inputTokens: burst.inputTokens, outputTokens: burst.outputTokens };
  }
  function startBurst() {
    burst.reset();
    metricsFloor = $metrics.reduce((mx, m) => Math.max(mx, m.id), 0);
    burst.observe(active);
    bv = snapBurst();
    heldGen = heldPrompt = 0;
  }
  function endBurst(wallMs: number) {
    const s = burst.summary();
    // The activity log has every finished request's final numbers, streamed or
    // not, so it outranks what the stream saw for counts and TTFT. Only the
    // stream knows the aggregate rates: per-request rates do not add up unless
    // the requests overlapped exactly.
    const done = $metrics.filter((m) => modelIds.has(m.model) && m.id > metricsFloor);
    const requests = Math.max(s.requests, done.length);
    if (requests === 0) return; // a load with no request behind it
    const ttfts = done.map((m) => m.tokens.time_to_first_ms).filter((ms) => ms > 0);
    lastBurst = {
      requests,
      genTps: s.genTps,
      promptTps: s.promptTps,
      ttftMs: ttfts.length ? ttfts.reduce((a, b) => a + b, 0) / ttfts.length : s.ttftMs,
      inputTokens: done.length ? done.reduce((a, m) => a + m.tokens.input_tokens, 0) : s.inputTokens,
      outputTokens: done.length ? done.reduce((a, m) => a + m.tokens.output_tokens, 0) : s.outputTokens,
      wallMs,
      at: new Date().toISOString(),
    };
  }

  // Track when an active window begins so the tick can compute elapsed time,
  // and open/close the burst on the same edges.
  $effect(() => {
    if (busy || loading) {
      if (startMs === 0) {
        startMs = Date.now();
        untrack(startBurst);
      }
    } else {
      if (startMs !== 0) {
        const wall = Date.now() - startMs;
        untrack(() => endBurst(wall));
      }
      startMs = 0;
      peak = 0;
    }
  });

  // Fold each request's latest state into the burst. A done event counts only
  // for a request the window already saw: one lingering from the previous
  // burst must not leak into this one.
  $effect(() => {
    const list = reqs;
    if (!(busy || loading)) return;
    untrack(() => {
      burst.observe(list.filter((lt) => !lt.done || burst.has(lt.request_id)));
      bv = snapBurst();
    });
  });

  // ONE stable interval drives the text readouts (the fire runs its own frame
  // loop). It reads busy/loading/startMs inside the (async) callback, which
  // Svelte does not track as dependencies — so the effect has no reactive deps,
  // runs once, and never rebuilds. That keeps the tick rate constant (no
  // overlapping intervals speeding it up).
  $effect(() => {
    const t = setInterval(() => {
      phase = (phase + 1) % 1_000_000;
      now = Date.now();
      elapsedMs = busy || loading ? Date.now() - startMs : 0;
      loadElapsedMs = loading && gLoadStart ? Date.now() - gLoadStart : 0;
      // One time sample of the aggregate rates: the burst's idle readout is
      // their mean over the samples where each was non-zero.
      if (busy) {
        burst.sample(liveGen, livePromptTps);
        heldGen = burst.lastGen;
        heldPrompt = burst.lastPrompt;
      }
    }, 225);
    return () => clearInterval(t);
  });

  // ---- Loading progress bar ----
  // llama.cpp exposes no real load-progress signal, so estimate it from a
  // learned per-model load time: record each successful load's duration (EMA)
  // and render elapsed/expected as a percentage. With no history yet, fall back
  // to an indeterminate sweeping bar.
  const loadMsStore = persistentStore<Record<string, number>>("modelLoadMs", {});
  const loadingModelId = $derived(models.find((m) => m.state === "starting")?.id ?? null);

  $effect(() => {
    const nowLoading = loading; // tracked
    const startingId = loadingModelId; // tracked
    if (nowLoading && !gPrevLoading) {
      gLoadStart = Date.now();
      gLoadId = startingId;
    } else if (nowLoading && !gLoadId && startingId) {
      gLoadId = startingId; // id only known once the process flips to "starting"
    } else if (!nowLoading && gPrevLoading) {
      const dur = Date.now() - gLoadStart;
      const id = gLoadId;
      const isReady = id !== null && models.some((m) => m.id === id && m.state === "ready");
      if (id && isReady && dur > 500 && dur < 10 * 60 * 1000) {
        loadMsStore.update((prev) => ({ ...prev, [id]: Math.round(prev[id] ? prev[id] * 0.6 + dur * 0.4 : dur) }));
      }
      gLoadId = null;
      gLoadStart = 0;
    }
    gPrevLoading = nowLoading;
  });

  // Mean of every learned load time — a cross-model fallback so a model with no
  // history of its own (or the pre-spawn gap where the id isn't known yet) still
  // gets a determinate bar instead of flipping to the indeterminate sweep.
  const avgLoadMs = $derived.by<number>(() => {
    const vals = Object.values($loadMsStore);
    return vals.length ? vals.reduce((a, b) => a + b, 0) / vals.length : 0;
  });
  const expLoadMs = $derived((loadingModelId ? $loadMsStore[loadingModelId] : 0) || avgLoadMs);
  // -1 => indeterminate (no history); otherwise clamped 3..99 while loading.
  const loadPct = $derived.by<number>(() => {
    if (!loading || expLoadMs <= 0) return -1;
    return Math.min(99, Math.max(3, (loadElapsedMs / expLoadMs) * 100));
  });

  // ---- Phase and rates from llama-server's own timing lines ----
  // llama-server logs a timing line for the running task every ~2-3 s, in BOTH
  // phases (captured into upstreamLogs):
  //   prefill: "task 1857 | prompt processing, n_tokens = 22902, progress = 0.35, t = 24.42 s / 937.78 tokens per second"
  //   decode:  "task 1857 | n_gen = 1150, tg = 47.53 t/s, tg_3s = 52.13 t/s"
  // This is the only live signal a NON-streamed request gives (the playground's
  // digest notes, most API clients): its lane has no stream data for those, so without
  // it the box sat on "prompt 100%" through minutes of generation, every readout "-".
  // It is also the only live prefill rate: /metrics averages finished requests.
  const TIMING_RE =
    /task\s+(\d+)\s*\|\s*(?:prompt processing, n_tokens\s*=\s*(\d+), progress\s*=\s*([\d.]+), t\s*=\s*([\d.]+)\s*s\s*\/\s*([\d.]+) tokens per second|n_gen\s*=\s*(\d+), tg\s*=\s*([\d.]+) t\/s)/g;
  type Timing = {
    task: number;
    phase: "prefill" | "decode";
    prompt: { tokens: number; progress: number; ms: number; tps: number } | null;
    gen: { tokens: number; tps: number } | null;
  };
  let timing = $state<Timing | null>(null);
  // The newest timing line when this active window began. It belongs to an
  // earlier request, so nothing is shown until a different line arrives.
  let staleLine: string | null = null;
  let prevBusyForTiming = false;
  $effect(() => {
    const logs = $upstreamLogs; // tracked: re-run as new log lines stream in
    if (!busy) {
      timing = null;
      prevBusyForTiming = false;
      return;
    }
    const matches = [...logs.slice(-24000).matchAll(TIMING_RE)];
    const newest = matches.length ? matches[matches.length - 1] : null;
    if (!prevBusyForTiming) {
      prevBusyForTiming = true;
      staleLine = newest?.[0] ?? null;
      timing = null;
    }
    if (!newest || newest[0] === staleLine) return;
    staleLine = null;
    const task = Number(newest[1]);
    // A long decode scrolls the task's prompt lines out of the window: keep what
    // was read while they were still in it.
    // untrack: this effect writes timing, and must not re-run on its own write.
    const prev = untrack(() => timing);
    let prompt = prev?.task === task ? prev.prompt : null;
    let gen: Timing["gen"] = null;
    for (const m of matches) {
      if (Number(m[1]) !== task) continue;
      if (m[2] !== undefined) {
        prompt = { tokens: Number(m[2]), progress: Number(m[3]), ms: Number(m[4]) * 1000, tps: Number(m[5]) };
      } else {
        gen = { tokens: Number(m[6]), tps: Number(m[7]) };
      }
    }
    timing = { task, phase: newest[2] !== undefined ? "prefill" : "decode", prompt, gen };
  });
  // Strata prints its own progress line every couple of seconds:
  //   "[strata] reading the prompt: 3,350 of 8,659 tokens, 2 s so far"
  // Whole seconds only, so its rate is rough, but it is Strata's one live signal.
  // The count is the position reached, and a REUSED prefix counts as read
  // (strata serve/server.py _progress, its #29), so done / seconds turned a
  // 70k-token cache hit into "71011 tok/s". The rate is the change between
  // lines of one prompt instead: the reuse lands before the first line, so
  // it drops out of the difference. One line alone has no rate.
  const STRATA_RE = /\[strata\] reading the prompt: ([\d,]+) of ([\d,]+) tokens, ([\d.]+) s so far/g;
  let strataPrompt = $state<Timing["prompt"]>(null);
  let strataStale: string | null = null;
  let prevBusyForStrata = false;
  let strataFirst: { total: number; done: number; s: number } | null = null;
  $effect(() => {
    const logs = $upstreamLogs;
    if (!busy) {
      strataPrompt = null;
      prevBusyForStrata = false;
      strataFirst = null;
      return;
    }
    const all = [...logs.slice(-8000).matchAll(STRATA_RE)];
    const m = all.length ? all[all.length - 1] : null;
    if (!prevBusyForStrata) {
      prevBusyForStrata = true;
      strataStale = m?.[0] ?? null;
      strataPrompt = null;
      strataFirst = null;
    }
    if (!m || m[0] === strataStale) return;
    strataStale = null;
    const done = Number(m[1].replace(/,/g, ""));
    const total = Number(m[2].replace(/,/g, ""));
    const s = Number(m[3]);
    if (!strataFirst || strataFirst.total !== total || done < strataFirst.done || s < strataFirst.s) strataFirst = { total, done, s };
    const span = s - strataFirst.s;
    const tps = span >= 1 ? (done - strataFirst.done) / span : 0;
    strataPrompt = { tokens: total, progress: total > 0 ? done / total : 0, ms: s * 1000, tps };
  });

  // The log lines' prefill picture: llama-server's "prompt processing" lines,
  // else Strata's. Only the single-lane fallback below reads it: they name no
  // request, and two parallel tasks interleave their lines.
  const livePrompt = $derived(timing?.prompt ?? strataPrompt);

  // ---- What each lane's fire is doing ----
  // Best source: the request's own stream (tokens, plus llama-server's
  // per-batch prompt_progress frames the proxy asks for on streaming chat). A
  // request that streams nothing (not streamed at all, or a route with no
  // progress frames) falls back to the log lines, but only when it is the
  // one request running: with two, a log line cannot say whose it is. Busy
  // with no tracked request (a route the proxy does not meter) is the same
  // single-lane case.
  const fallback = $derived(busy && active.length <= 1 && !hasStreamData(active[0]) && (active.length === 1 || $inFlightRequests > 0));
  const decodingByLog = $derived(timing?.phase === "decode");
  function fallbackLane(id: number | null): Lane {
    if (decodingByLog) {
      return { id, mode: "generating", progress: -1, tps: timing?.gen?.tps ?? 0, promptTps: 0, tokens: timing?.gen?.tokens ?? 0 };
    }
    return { id, mode: "prefill", progress: livePrompt?.progress ?? -1, tps: 0, promptTps: livePrompt?.tps ?? 0, tokens: 0 };
  }
  const fireProgress = $derived(loading && loadPct >= 0 ? loadPct / 100 : -1);
  const laneViews = $derived.by<Lane[]>(() => {
    if (loading) return lanes.map(() => ({ ...IDLE_LANE, mode: "loading", progress: fireProgress }));
    if (!busy) return lanes.map(() => IDLE_LANE);
    if (fallback) {
      const id = active[0]?.request_id ?? null;
      const at = Math.max(0, id == null ? 0 : lanes.indexOf(id));
      return lanes.map((_, i) => (i === at ? fallbackLane(id) : IDLE_LANE));
    }
    return lanes.map((id) => (id == null ? IDLE_LANE : laneFromStream(id, byId.get(id))));
  });
  const grid = $derived(gridShape(laneViews.length));
  $effect(() => {
    fireRows = grid.rows;
  });
  const busyLanes = $derived(laneViews.filter((l) => l.id != null || l.mode !== "idle").length);

  // Aggregate live rates: the sum over the lanes, so two slots decoding at 40
  // read 80. Total throughput is what the operator is sizing --parallel for.
  const liveGen = $derived(laneViews.reduce((s, l) => s + (l.mode === "generating" ? l.tps : 0), 0));
  const livePromptTps = $derived(laneViews.reduce((s, l) => s + (l.mode === "prefill" ? l.promptTps : 0), 0));
  const anyGenerating = $derived(laneViews.some((l) => l.mode === "generating"));
  // A phase is KNOWN once a stream or a log line says so; a non-streamed
  // request reads "Inferencing" until then.
  const prefillKnown = $derived(laneViews.some((l) => l.mode === "prefill" && (l.progress >= 0 || hasStreamData(byId.get(l.id ?? -1)))) || (fallback && timing?.phase === "prefill"));
  // Determinate prefill progress for the header; only meaningful for one lane.
  const promptProgress = $derived(busy && laneN === 1 && laneViews[0]?.mode === "prefill" ? laneViews[0].progress : -1);

  // The idle readout is the last burst's aggregate when it served more than
  // one request; a lone request keeps the backend's own final numbers.
  const showBurst = $derived(!busy && !loading && lastBurst != null && lastBurst.requests > 1);

  // Unified stat readout: the six stats are fixed and always rendered, only
  // their values and colour change. While busy, each reads live and glows
  // accent; one not known yet shows "-", never a stale value from the previous
  // burst. Idle => all neutral.
  // Each readout is a value and its unit, kept apart so the unit can sit small
  // beside a large number. "-" with no unit = not known yet.
  type Stat = { value: string; unit: string };
  const NONE: Stat = { value: "-", unit: "" };
  function speed(n: number): Stat {
    return n > 0 ? { value: n.toFixed(1), unit: "tok/s" } : NONE;
  }
  function dur(ms: number): Stat {
    if (ms < 0) return NONE;
    const [v, u] = fmtDur(Math.round(ms)).match(/^([\d.]+)(\D+)$/)!.slice(1);
    return { value: v, unit: u };
  }
  const stats = $derived.by(() => {
    if (busy) {
      const tp = fallback ? livePrompt : null;
      // TTFT: the mean over the burst's requests that have a first token. A
      // lone non-streamed request has none, but its prompt's processing time
      // (from the log) is all of its TTFT but the queue wait.
      const ttft = bv.ttftMs >= 0 ? dur(bv.ttftMs) : fallback && decodingByLog && tp ? dur(tp.ms) : NONE;
      const input = bv.inputTokens || tp?.tokens || activeBackend?.prompt_tokens || 0;
      const output = bv.outputTokens + (fallback ? (timing?.gen?.tokens ?? 0) : 0);
      return {
        gen: speed(liveGen || heldGen),
        ttft,
        prompt: speed(livePromptTps || heldPrompt || (activeBackend?.prompt_tokens_seconds ?? -1)),
        duration: elapsedMs > 0 ? fmtDur(elapsedMs) : "-",
        input: input > 0 ? input.toLocaleString() : "-",
        output: output.toLocaleString(),
      };
    }
    if (showBurst && lastBurst) {
      const b = lastBurst;
      return {
        gen: speed(b.genTps),
        ttft: dur(b.ttftMs),
        prompt: speed(b.promptTps),
        duration: fmtDur(b.wallMs),
        input: b.inputTokens.toLocaleString(),
        output: b.outputTokens.toLocaleString(),
      };
    }
    const t = last?.tokens;
    return {
      gen: speed(t?.tokens_per_second ?? -1),
      ttft: t ? dur(t.time_to_first_ms) : NONE,
      prompt: speed(t?.prompt_per_second ?? -1),
      duration: last ? fmtDur(last.duration_ms) : "-",
      input: (t?.input_tokens ?? 0).toLocaleString(),
      output: (t?.output_tokens ?? 0).toLocaleString(),
    };
  });

  // Most recent completed request for any active model (highest id = newest).
  const last = $derived.by<ActivityLogEntry | null>(() => {
    const ids = new Set(models.map((m) => m.id));
    let best: ActivityLogEntry | null = null;
    for (const m of $metrics) {
      if (!ids.has(m.model)) continue;
      if (!best || m.id > best.id) best = m;
    }
    return best;
  });

  // Live backend gauges (KV-cache fill, slot/queue saturation) for the active
  // model, scraped from its llama-server /metrics + /props. Prefer the ready
  // model; fall back to any running backend with a successful scrape.
  const activeBackend = $derived.by(() => {
    const ids = models.filter((m) => m.state === "ready").map((m) => m.id);
    const order = ids.length ? ids : models.map((m) => m.id);
    for (const id of order) {
      const bm = $backendMetrics[id];
      if (bm && bm.ok) return bm;
    }
    return null;
  });
  const kvPct = $derived(activeBackend ? Math.min(100, Math.max(0, activeBackend.kv_cache_usage_ratio * 100)) : -1);
  // Token counts, abbreviated: 65536 -> "64k", 1.5M -> "1.5M". Always k once >=1k
  // so the readout reads "1k/100k", never "1000/100k".
  function fmtK(n: number): string {
    if (n >= 1_000_000) return `${(n / 1_048_576).toFixed(1)}M`;
    if (n >= 1000) return `${Math.round(n / 1024)}k`;
    return String(n);
  }

  // Header status + animated ellipsis (0–3 dots, 450ms/step) for active states.
  // "Inferencing" only until a token, a progress frame or a timing line says
  // which phase. Across lanes, any decoding wins: it is the phase that ends.
  const statusText = $derived(
    loading ? "Loading" : !busy ? "Idle" : anyGenerating ? "Generating" : prefillKnown ? "Processing prompt" : "Inferencing",
  );
  const dots = $derived(".".repeat(Math.floor(phase / 2) % 4));

  // Promote the unit once the count would hit triple digits: ms -> s -> m -> h,
  // so the readout never grows past "99.9" in any unit.
  function fmtDur(ms: number): string {
    if (ms < 1000) return `${ms}ms`;
    const s = ms / 1000;
    if (s < 100) return `${s.toFixed(1)}s`;
    const m = s / 60;
    if (m < 100) return `${m.toFixed(1)}m`;
    return `${(m / 60).toFixed(1)}h`;
  }
</script>

{#snippet hero(label: string, st: Stat, size: string, help: string)}
  <div class="min-w-0">
    <div class="text-micro font-medium uppercase tracking-wide text-txtsecondary truncate" use:tip={help}>{label}</div>
    <div class="font-mono tabular-nums leading-tight whitespace-nowrap {size} {busy && st.value !== '-' ? 'text-primary' : 'text-txtmain'}">
      {st.value}<span class="ml-1 text-micro text-txtsecondary">{st.unit}</span>
    </div>
  </div>
{/snippet}

<div class="h-full flex flex-col min-h-0">
  <!-- min-h matches the staging card's header row, whose icon buttons make it
       taller than text alone — so the dot/label baselines line up across cards. -->
  <div class="flex items-center gap-2 shrink-0 min-h-[30px]">
    <span class="inline-block w-2.5 h-2.5 rounded-full {busy || loading ? 'bg-primary animate-pulse' : 'bg-txtsecondary'}"></span>
    <span class="text-micro font-medium uppercase tracking-wide text-txtsecondary">
      {statusText}{#if busy || loading}<span class="inline-block w-3 text-left text-primary">{dots}</span>{/if}
    </span>
    <!-- Right corner: a determinate percentage while there is one (model load,
         then a lone request's prompt processing), the slot occupancy while
         several lanes run, otherwise how long ago the last request or burst
         ended. Decode has no determinate signal, so it shows neither. -->
    {#if loading}
      <span class="ml-auto font-mono text-micro tabular-nums text-primary" use:tip={"Model load, estimated from past load times"}>{loadPct >= 0 ? `${loadPct.toFixed(0)}%` : "loading…"}</span>
    {:else if busy && promptProgress >= 0}
      <span class="ml-auto font-mono text-micro tabular-nums text-primary" use:tip={"Prompt processing"}>prompt {Math.round(promptProgress * 100)}%</span>
    {:else if busy && laneN > 1}
      <span class="ml-auto font-mono text-micro tabular-nums text-primary" use:tip={"Slots serving a request"}>{busyLanes}/{laneN} slots</span>
    {:else if showBurst && lastBurst}
      <span class="ml-auto text-micro font-medium uppercase tracking-wide text-txtsecondary">Last burst · {lastBurst.requests} requests · {formatRelativeTime(lastBurst.at, now)}</span>
    {:else if !busy && last}
      <span class="ml-auto text-micro font-medium uppercase tracking-wide text-txtsecondary">Last request · {formatRelativeTime(last.timestamp, now)}</span>
    {/if}
  </div>

  <!-- Aggregates across every slot: the sum of the lanes' rates while busy,
       the last burst's (or lone request's) figures while idle. -->
  <div class="grid grid-cols-[1.3fr_1fr_1fr] gap-x-4 shrink-0">
    {@render hero("Generation", stats.gen, "text-3xl", "Decode speed summed across slots: live while generating, else the last burst")}
    {@render hero("Time to first token", stats.ttft, "text-xl mt-1.5", "Queue + prompt processing until the first token, averaged over the burst's requests")}
    {@render hero("Prompt", stats.prompt, "text-xl mt-1.5", "Prompt processing (prefill) speed summed across slots")}
  </div>

  <!-- One fire per slot (lib/fireField.ts, lib/slotLanes.ts): side by side up
       to 6, then rows of 6. It takes whatever height the band has left, so the
       numbers stay put and the animation absorbs the slack. The band grows for
       a second row (fireRows -> ActiveModelsPanel); past two rows the grid
       grows to rows x half the band and scrolls. -->
  <!-- scroll-fade: the only cue that slots 9+ sit below the fold. -->
  <div class="relative flex-1 min-h-10 my-1 overflow-y-auto pretty-scroll scroll-fade-y" use:scrollFade>
    <div
      class="grid gap-x-2 gap-y-1"
      style="grid-template-columns: repeat({grid.cols}, minmax(0, 1fr)); grid-template-rows: repeat({grid.rows}, minmax(0, 1fr)); height: {grid.rows <= 2 ? 100 : grid.rows * 50}%"
    >
      {#each laneViews as lane, i (i)}
        <div class="min-h-0 min-w-0">
          <!-- The slot caption is drawn on the canvas, snapped to the dot grid. -->
          <FireField
            mode={lane.mode}
            progress={lane.progress}
            tps={lane.tps}
            tokens={lane.tokens}
            slot={laneViews.length > 1 ? String(i + 1) : ""}
            value={laneViews.length > 1 ? laneReading(lane).value : ""}
            unit={laneReading(lane).unit}
            readingLit={lane.mode === "generating" || lane.mode === "prefill"}
            class="h-full"
          />
        </div>
      {/each}
    </div>
  </div>

  <!-- Live backend KV-cache fill (from llama-server /slots): how full the
       context window is — the "about to evict / truncate" signal the
       per-request stats can't see. -->
  {#if activeBackend}
    <div class="mt-3 shrink-0" use:tip={"KV cache fill"}>
      <div class="flex items-center gap-2 text-micro">
        <span class="font-medium uppercase tracking-wide text-txtsecondary">Context in use</span>
        <span class="ml-auto font-mono tabular-nums text-txtmain">
          {fmtK(activeBackend.kv_cache_tokens)}<span class="text-txtsecondary"> / {fmtK(activeBackend.n_ctx)} tok · {Math.round(kvPct)}%</span>
        </span>
        <!-- llama-server's deferred count is scraped between requests only, so
             while busy the lanes' own overflow is the live figure. -->
        {#if (busy ? queued : activeBackend.requests_deferred) > 0}<span class="font-mono tabular-nums text-warning">· {busy ? queued : activeBackend.requests_deferred} queued</span>{/if}
      </div>
      <div class="mt-1.5 h-1.5 rounded-full bg-secondary overflow-hidden">
        <div class="h-full rounded-full transition-[width] duration-500 {kvPct >= 90 ? 'bg-warning' : 'bg-primary'}" style="width: {kvPct}%"></div>
      </div>
    </div>
  {/if}

  <div class="mt-2.5 flex gap-4 shrink-0 font-mono text-micro tabular-nums text-txtsecondary">
    <span>in <span class="text-txtmain">{stats.input}</span></span>
    <span>out <span class={busy ? "text-primary" : "text-txtmain"}>{stats.output}</span></span>
    <span>wall <span class={busy ? "text-primary" : "text-txtmain"}>{stats.duration}</span></span>
  </div>
</div>
