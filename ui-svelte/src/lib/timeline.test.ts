import { describe, expect, it } from "vitest";
import type { ActivityLogEntry } from "./types";
import { nearest, timeline, times, totals } from "./timeline";

const T = Date.parse("2026-12-25T12:00:00Z");
const row = (id: number, endS: number, ms: number, over: Partial<ActivityLogEntry> = {}, tok = {}): ActivityLogEntry => ({
  id, timestamp: new Date(T + endS * 1000).toISOString(), model: "a", req_path: "/v1/chat/completions", resp_content_type: "", resp_status_code: 200, duration_ms: ms, has_capture: false,
  tokens: { cache_tokens: 0, input_tokens: 100, output_tokens: 50, prompt_per_second: 100, tokens_per_second: 50, prompt_ms: 0, time_to_first_ms: 0, ...tok },
  ...over,
});

describe("times", () => {
  it("counts back from the end: reading, then writing", () => {
    const t = times(row(1, 10, 4000));
    expect([t.start - T, t.firstWord - T, t.end - T]).toEqual([6000, 9000, 10000]);
  });
  it("never puts the first word before the start", () => {
    expect(times(row(1, 10, 500)).firstWord).toBe(T + 9500);
  });
});

describe("timeline", () => {
  it("lights reading low and writing tall", () => {
    const [l] = timeline([row(1, 9.9, 4000)], T, T + 10_000, 10);
    expect(l.cells.map((c) => c.doing)).toEqual(["", "", "", "", "", "read", "read", "read", "write", "write"]);
    expect(l.cells[9].level).toBe(1);
  });
  it("keeps a request shorter than a column, and orders by time spent", () => {
    const l = timeline([row(1, 5, 1), row(2, 8, 3000, { model: "b" }, { output_tokens: 0 })], T, T + 10_000, 10);
    expect(l.map((x) => x.model)).toEqual(["b", "a"]);
    expect(l[1].cells.filter((c) => c.doing)).not.toHaveLength(0);
    expect(l[0].cells[6].doing).toBe("work");
  });
  it("shows a failure over anything else and drops what is outside", () => {
    const l = timeline([row(1, 5, 2000), row(2, 5, 2000, { resp_status_code: 500 }), row(3, -60, 1000, { model: "old" })], T, T + 10_000, 10);
    expect(l).toHaveLength(1);
    expect(l[0].cells[4].doing).toBe("failed");
  });
  it("finds the request under the pointer", () => {
    const [l] = timeline([row(7, 5, 100)], T, T + 10_000, 10);
    expect(nearest(l.cells, 6)).toBe(7);
    expect(nearest(l.cells, 0)).toBe(-1);
  });
});

it("adds up, ignoring unknown (negative) counts", () => {
  const t = totals([row(1, 1, 1), row(2, 2, 1, { resp_status_code: 500 }, { cache_tokens: -1, tokens_per_second: 0 })]);
  expect(t).toEqual({ requests: 2, failed: 1, read: 200, remembered: 0, written: 100, readSpeed: 100, writeSpeed: 50 });
});
