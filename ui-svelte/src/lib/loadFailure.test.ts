import { describe, expect, it } from "vitest";
import { failureHint, openFailures } from "./loadFailure";

const f = (id: string, at: number, reason = "x") => ({ id, at, reason, crashed: false });

describe("openFailures", () => {
  it("shows the newest first and prefers what the server heard", () => {
    const got = openFailures([f("a", 10, "server")], [f("a", 11, "window"), f("b", 20)], {});
    expect(got.map((x) => [x.id, x.reason])).toEqual([["b", "x"], ["a", "server"]]);
  });
  it("hides a dismissed one, and shows the next failure of the same model", () => {
    expect(openFailures([f("a", 10)], [], { a: 10 })).toEqual([]);
    expect(openFailures([f("a", 11)], [], { a: 10 })).toHaveLength(1);
  });
});

describe("failureHint", () => {
  it("knows the usual causes", () => {
    expect(failureHint("allocating 18000 MiB on device 0: cudaMalloc failed: out of memory")).toMatch(/context size/);
    expect(failureHint("health check timed out after 2m0s")).toMatch(/timeout/);
    expect(failureHint("error loading model architecture: unknown model architecture: 'qwen9'")).toMatch(/Backends/);
    expect(failureHint('error while handling argument "--foo"')).toMatch(/launch argument/);
    expect(failureHint("something else")).toBe("");
  });
});
