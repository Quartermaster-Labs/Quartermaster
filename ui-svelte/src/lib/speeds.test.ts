import { describe, expect, it } from "vitest";
import { speeds } from "./speeds";
import type { ActivityLogEntry } from "./types";

const last = { tokens: { prompt_per_second: 1734.2, tokens_per_second: 55.23, time_to_first_ms: 440 } } as ActivityLogEntry;

describe("speeds", () => {
  it("shows the last request's figures while the model is idle", () => {
    expect(speeds({ promptTps: 0, tps: 0 }, last)).toEqual({ prompt: "1,734 tokens/s", generation: "55.2 tokens/s", firstToken: "0.44 s" });
  });
  it("replaces only the figure that is live", () => {
    expect(speeds({ promptTps: 0, tps: 104.4 }, last)).toMatchObject({ prompt: "1,734 tokens/s", generation: "104 tokens/s" });
  });
  it("shows a dash before the first request, and for what a backend does not report", () => {
    expect(speeds(undefined, undefined)).toEqual({ prompt: "-", generation: "-", firstToken: "-" });
    expect(speeds(undefined, { tokens: { prompt_per_second: -1, tokens_per_second: 0, time_to_first_ms: -1 } } as ActivityLogEntry)).toEqual({ prompt: "-", generation: "-", firstToken: "-" });
  });
});
