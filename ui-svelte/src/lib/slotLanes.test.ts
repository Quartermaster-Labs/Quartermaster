import { describe, it, expect } from "vitest";
import {
  assignLanes,
  gridShape,
  decodeTps,
  prefillTps,
  laneFromStream,
  laneReading,
  BurstStats,
  IDLE_LANE,
} from "./slotLanes";
import type { LiveTokens } from "./types";

const lt = (p: Partial<LiveTokens>): LiveTokens => ({
  model: "m",
  request_id: 0,
  done: false,
  output_tokens: 0,
  elapsed_ms: 0,
  first_token_ms: -1,
  prompt_total: 0,
  prompt_cache: 0,
  prompt_processed: 0,
  prompt_ms: 0,
  ...p,
});

describe("assignLanes", () => {
  it("fills empty lanes oldest-first from an empty previous state", () => {
    expect(assignLanes([], [5, 3], 2)).toEqual({ lanes: [3, 5], queued: [] });
  });

  it("keeps a request in its lane when a neighbour finishes", () => {
    expect(assignLanes([3, 5], [5], 2)).toEqual({ lanes: [null, 5], queued: [] });
  });

  it("hands a freed lane to the oldest queued request", () => {
    expect(assignLanes([3, 5], [5, 7, 6], 2)).toEqual({ lanes: [6, 5], queued: [7] });
  });

  it("treats slots 0 or negative as one lane", () => {
    expect(assignLanes([], [4], 0).lanes).toEqual([4]);
    expect(assignLanes([], [4, 9], -3)).toEqual({ lanes: [4], queued: [9] });
  });

  it("queues the request in a dropped lane when slots shrink", () => {
    expect(assignLanes([1, 2, 3], [1, 2, 3], 2)).toEqual({ lanes: [1, 2], queued: [3] });
  });
});

describe("gridShape", () => {
  it("lays lanes out in columns up to six, then rows", () => {
    expect(gridShape(1)).toEqual({ cols: 1, rows: 1 });
    expect(gridShape(2)).toEqual({ cols: 2, rows: 1 });
    expect(gridShape(6)).toEqual({ cols: 6, rows: 1 });
    expect(gridShape(7)).toEqual({ cols: 6, rows: 2 });
    expect(gridShape(12)).toEqual({ cols: 6, rows: 2 });
    expect(gridShape(13)).toEqual({ cols: 6, rows: 3 });
    expect(gridShape(0)).toEqual({ cols: 1, rows: 1 });
  });
});

describe("decodeTps", () => {
  it("is 0 before a first token or with a single output token", () => {
    expect(decodeTps(lt({ first_token_ms: -1, output_tokens: 10, elapsed_ms: 2000 }))).toBe(0);
    expect(decodeTps(lt({ first_token_ms: 100, output_tokens: 1, elapsed_ms: 2000 }))).toBe(0);
  });

  it("measures tokens per second after the first token", () => {
    expect(decodeTps(lt({ output_tokens: 11, first_token_ms: 1000, elapsed_ms: 2000 }))).toBeCloseTo(10, 6);
  });
});

describe("prefillTps", () => {
  it("is 0 with no prompt progress", () => {
    expect(prefillTps(lt({ prompt_total: 0 }))).toBe(0);
  });

  it("counts only uncached tokens over prompt time", () => {
    expect(
      prefillTps(lt({ prompt_total: 8000, prompt_cache: 1000, prompt_processed: 3000, prompt_ms: 500 })),
    ).toBeCloseTo(4000, 6);
  });
});

describe("laneFromStream", () => {
  it("reports generating once output tokens arrive", () => {
    const lane = laneFromStream(7, lt({ request_id: 7, output_tokens: 5, first_token_ms: 100, elapsed_ms: 600 }));
    expect(lane.id).toBe(7);
    expect(lane.mode).toBe("generating");
    expect(lane.tokens).toBe(5);
  });

  it("reports prefill with progress while only the prompt is streaming", () => {
    const lane = laneFromStream(7, lt({ request_id: 7, prompt_total: 1000, prompt_processed: 630 }));
    expect(lane.mode).toBe("prefill");
    expect(lane.progress).toBeCloseTo(0.63, 6);
  });

  it("reports prefill with unknown progress when there is no stream data", () => {
    const lane = laneFromStream(7, undefined);
    expect(lane.mode).toBe("prefill");
    expect(lane.progress).toBe(-1);
  });
});

describe("laneReading", () => {
  it("shows the decode rate while generating", () => {
    expect(laneReading({ ...IDLE_LANE, id: 1, mode: "generating", tps: 48.4 })).toEqual({ value: "48", unit: "t/s" });
  });

  it("is empty while generating before a rate exists", () => {
    expect(laneReading({ ...IDLE_LANE, id: 1, mode: "generating", tps: 0 })).toEqual({ value: "", unit: "" });
  });

  it("shows prefill percent when progress is known", () => {
    expect(laneReading({ ...IDLE_LANE, id: 2, mode: "prefill", progress: 0.63 })).toEqual({ value: "63", unit: "%" });
  });

  it("shows 'prompt' when prefill progress is unknown", () => {
    expect(laneReading({ ...IDLE_LANE, id: 2, mode: "prefill", progress: -1 })).toEqual({ value: "prompt", unit: "" });
  });

  it("is empty for an idle lane", () => {
    expect(laneReading(IDLE_LANE)).toEqual({ value: "", unit: "" });
  });
});

describe("BurstStats", () => {
  it("aggregates per-request totals and mean TTFT", () => {
    const b = new BurstStats();
    b.observe([
      lt({ request_id: 1, first_token_ms: 100, output_tokens: 10, prompt_total: 50 }),
      lt({ request_id: 2, first_token_ms: 300, output_tokens: 20, prompt_total: 70 }),
    ]);
    const s = b.summary();
    expect(s.ttftMs).toBe(200);
    expect(s.outputTokens).toBe(30);
    expect(s.inputTokens).toBe(120);
    expect(s.requests).toBe(2);
  });

  it("keeps the maximum output count when a request reports fewer tokens", () => {
    const b = new BurstStats();
    b.observe([lt({ request_id: 1, first_token_ms: 100, output_tokens: 10, prompt_total: 50 })]);
    b.observe([lt({ request_id: 1, first_token_ms: 100, output_tokens: 3, prompt_total: 50 })]);
    expect(b.outputTokens).toBe(10);
    expect(b.requests).toBe(1);
  });

  it("excludes requests with no first token from the TTFT mean", () => {
    const b = new BurstStats();
    b.observe([
      lt({ request_id: 1, first_token_ms: -1, prompt_total: 10 }),
      lt({ request_id: 2, first_token_ms: 200, output_tokens: 4, prompt_total: 10 }),
    ]);
    expect(b.ttftMs).toBe(200);
  });

  it("averages non-zero rate samples only", () => {
    const b = new BurstStats();
    b.sample(0, 100);
    b.sample(40, 0);
    b.sample(60, 0);
    const s = b.summary();
    expect(s.genTps).toBe(50);
    expect(s.promptTps).toBe(100);
    expect(b.lastGen).toBe(60);
  });

  it("reset clears every total and sample", () => {
    const b = new BurstStats();
    b.observe([lt({ request_id: 1, first_token_ms: 100, output_tokens: 10, prompt_total: 50 })]);
    b.sample(40, 90);
    b.reset();
    const s = b.summary();
    expect(s.requests).toBe(0);
    expect(s.ttftMs).toBe(-1);
    expect(s.genTps).toBe(0);
    expect(s.promptTps).toBe(0);
    expect(s.outputTokens).toBe(0);
    expect(s.inputTokens).toBe(0);
  });
});
