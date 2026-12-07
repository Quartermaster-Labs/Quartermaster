// Per-slot lanes for the dashboard's inference box: one fire per request that
// a model is serving in parallel (llama-server --parallel N), plus the
// aggregate readouts above them.
//
// A lane is a REQUEST, not a llama-server slot read off /slots. /slots posts a
// task onto llama-server's inference queue (backendmetrics.go skips it while
// anything is in flight for exactly that reason), so reading it live would slow
// down the very work being drawn. The proxy sees every request start and end
// for free, and for N requests <= N slots the picture is the same. The one
// mismatch: a request pinned to a busy slot (slotcache's id_slot) can wait
// inside llama-server while a lane is free; it shows as "reading the prompt"
// with no progress until its slot frees.
//
// Pure: no Svelte, no DOM (slotLanes.test.ts).

import type { FireMode } from "./fireField";
import type { LiveTokens } from "./types";

/**
 * Lanes visible side by side before a new row starts. Six keeps 1-6 slots on
 * one row of full-height fires; the band grows for a second row (7-12), so
 * a fire is about the same height at any slot count.
 */
export const LANES_PER_ROW = 6;

/**
 * Sticky lane assignment. A request keeps its lane for its whole life, so a
 * fire never jumps sideways when a neighbour finishes. Free lanes go to the
 * oldest waiting requests (ids ascend with arrival); what does not fit is
 * queued, which is what llama-server is doing with it too.
 */
export function assignLanes(prev: readonly (number | null)[], active: readonly number[], slots: number): { lanes: (number | null)[]; queued: number[] } {
  const n = Math.max(1, Math.floor(slots));
  const live = new Set(active);
  const lanes: (number | null)[] = Array.from({ length: n }, (_, i) => {
    const id = prev[i];
    return id != null && live.has(id) ? id : null;
  });
  const placed = new Set(lanes.filter((id): id is number => id != null));
  const waiting = [...active].filter((id) => !placed.has(id)).sort((a, b) => a - b);
  for (let i = 0; i < n && waiting.length; i++) {
    if (lanes[i] == null) lanes[i] = waiting.shift()!;
  }
  return { lanes, queued: waiting };
}

/**
 * Grid for n lanes: side-by-side columns up to LANES_PER_ROW (a fire is a
 * vertical thing, so a narrow full-height column reads far better than a
 * short wide strip), then further rows of LANES_PER_ROW. The host shows two
 * rows at a time and scrolls the rest.
 */
export function gridShape(n: number): { cols: number; rows: number } {
  const count = Math.max(1, Math.floor(n));
  return { cols: Math.min(count, LANES_PER_ROW), rows: Math.ceil(count / LANES_PER_ROW) };
}

/** Decode rate of one streamed request, tokens/sec, excluding prefill. 0 until it has one. */
export function decodeTps(lt: LiveTokens | undefined): number {
  if (!lt || lt.first_token_ms < 0 || lt.output_tokens <= 1) return 0;
  const ms = lt.elapsed_ms - lt.first_token_ms;
  return ms > 0 ? ((lt.output_tokens - 1) / ms) * 1000 : 0;
}

/** Live prefill rate of one request from its prompt_progress frames; 0 = none. */
export function prefillTps(lt: LiveTokens | undefined): number {
  if (!lt || !(lt.prompt_total > 0)) return 0;
  const fresh = lt.prompt_processed - lt.prompt_cache;
  return fresh > 0 && lt.prompt_ms > 0 ? (fresh / lt.prompt_ms) * 1000 : 0;
}

/** Whether a request has sent anything beyond its start event. */
export function hasStreamData(lt: LiveTokens | undefined): boolean {
  return !!lt && (lt.output_tokens > 0 || lt.prompt_total > 0);
}

export interface Lane {
  /** Request in this lane; null = the slot is idle. */
  id: number | null;
  mode: FireMode;
  /** 0..1 determinate prefill progress; < 0 = unknown. */
  progress: number;
  /** Decode tokens/sec (generating). */
  tps: number;
  /** Prefill tokens/sec while reading the prompt; 0 = unknown. */
  promptTps: number;
  /** Cumulative output tokens (the fire throws a spark per token). */
  tokens: number;
}

export const IDLE_LANE: Lane = { id: null, mode: "idle", progress: -1, tps: 0, promptTps: 0, tokens: 0 };

/** What one lane's fire is doing, from its request's streamed state. */
export function laneFromStream(id: number, lt: LiveTokens | undefined): Lane {
  if (lt && lt.output_tokens > 0) {
    return { id, mode: "generating", progress: -1, tps: decodeTps(lt), promptTps: 0, tokens: lt.output_tokens };
  }
  const progress = lt && lt.prompt_total > 0 ? Math.min(1, lt.prompt_processed / lt.prompt_total) : -1;
  return { id, mode: "prefill", progress, tps: 0, promptTps: prefillTps(lt), tokens: 0 };
}

/** A lane's reading: a value and its unit, drawn apart (bright value, dim unit). */
export interface LaneReading {
  value: string;
  unit: string;
}

/**
 * What a lane is doing, for the caption beside its slot number. Empty value =
 * nothing to say: idle, or decoding before a rate exists.
 */
export function laneReading(lane: Lane): LaneReading {
  if (lane.mode === "generating") return lane.tps > 0 ? { value: lane.tps.toFixed(0), unit: "t/s" } : { value: "", unit: "" };
  if (lane.mode === "prefill") return lane.progress >= 0 ? { value: String(Math.round(lane.progress * 100)), unit: "%" } : { value: "prompt", unit: "" };
  return { value: "", unit: "" };
}

export interface BurstSummary {
  /** Distinct requests seen in the window. */
  requests: number;
  /** Mean time to first token over requests that streamed one; -1 = none. */
  ttftMs: number;
  /** Mean aggregate decode rate over the time anything was decoding; 0 = none. */
  genTps: number;
  /** Mean aggregate prefill rate over the time anything was reading a prompt; 0 = none. */
  promptTps: number;
  inputTokens: number;
  outputTokens: number;
}

/**
 * Accumulates one busy window ("burst") of requests: per-request totals that
 * outlive the request's lane, and time-sampled aggregate rates, so the idle
 * readout can say what the burst as a whole did rather than what its last
 * request did. Rates are averaged over the samples where they were non-zero:
 * a burst that spent half its time prefilling should not report half its
 * decode rate.
 */
export class BurstStats {
  private reqs = new Map<number, { ttft: number; out: number; input: number }>();
  private genSum = 0;
  private genN = 0;
  private promptSum = 0;
  private promptN = 0;
  /** Last non-zero live aggregates, held so a readout does not flash to "-". */
  lastGen = 0;
  lastPrompt = 0;

  reset(): void {
    this.reqs.clear();
    this.genSum = this.genN = this.promptSum = this.promptN = 0;
    this.lastGen = this.lastPrompt = 0;
  }

  /** Record the latest state of every live request. */
  observe(reqs: readonly LiveTokens[]): void {
    for (const lt of reqs) {
      const r = this.reqs.get(lt.request_id) ?? { ttft: -1, out: 0, input: 0 };
      if (lt.first_token_ms >= 0) r.ttft = lt.first_token_ms;
      r.out = Math.max(r.out, lt.output_tokens);
      if (lt.prompt_total > 0) r.input = lt.prompt_total;
      this.reqs.set(lt.request_id, r);
    }
  }

  /** One time sample of the live aggregate rates (call on a steady tick). */
  sample(genTps: number, promptTps: number): void {
    if (genTps > 0) {
      this.genSum += genTps;
      this.genN++;
      this.lastGen = genTps;
    }
    if (promptTps > 0) {
      this.promptSum += promptTps;
      this.promptN++;
      this.lastPrompt = promptTps;
    }
  }

  get requests(): number {
    return this.reqs.size;
  }

  /** Whether the window has seen this request (a done event only counts for one it has). */
  has(id: number): boolean {
    return this.reqs.has(id);
  }

  /** Mean TTFT of the requests that have one so far; -1 = none. */
  get ttftMs(): number {
    let sum = 0;
    let n = 0;
    for (const r of this.reqs.values()) {
      if (r.ttft >= 0) {
        sum += r.ttft;
        n++;
      }
    }
    return n ? sum / n : -1;
  }

  get outputTokens(): number {
    let s = 0;
    for (const r of this.reqs.values()) s += r.out;
    return s;
  }

  get inputTokens(): number {
    let s = 0;
    for (const r of this.reqs.values()) s += r.input;
    return s;
  }

  summary(): BurstSummary {
    return {
      requests: this.requests,
      ttftMs: this.ttftMs,
      genTps: this.genN ? this.genSum / this.genN : 0,
      promptTps: this.promptN ? this.promptSum / this.promptN : 0,
      inputTokens: this.inputTokens,
      outputTokens: this.outputTokens,
    };
  }
}
