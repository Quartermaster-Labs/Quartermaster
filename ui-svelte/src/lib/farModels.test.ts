import { describe, expect, it } from "vitest";
import { farList, farMetrics, isFar, keepsPick, nearFirst, splitFar, target, type FarModels } from "./farModels";
import type { Model } from "./types";

const model = (id: string, more: Partial<Model> = {}): Model => ({ id, name: "", state: "stopped", description: "", unlisted: false, peerID: "", ...more }) as Model;

describe("names", () => {
  it("splits and targets", () => {
    expect(splitFar("@ab/org/qwen")).toEqual({ machine: "ab", model: "org/qwen" });
    expect(target("@ab/qwen")).toEqual({ at: "/m/ab", model: "qwen" });
    expect(target("qwen")).toEqual({ at: "", model: "qwen" });
    expect(target("@auto/qwen").at).toBe("/m/auto");
    expect(isFar("@nothing")).toBe(false);
  });
  it("keeps a pick whose machine is away", () => {
    expect(keepsPick("@ab/qwen", [])).toBe(true);
    expect(keepsPick("qwen", [])).toBe(false);
  });
});

describe("lists", () => {
  const far: FarModels = {
    auto: true,
    machines: [
      { id: "ab", name: "Desk", auto: true, online: true, models: [model("qwen", { state: "ready", ctx: 8192, family: "f1" }), model("clip", { capabilities: { video_generation: true } as Model["capabilities"] })], metrics: [{ model: "qwen", n_ctx: 8192 } as never] },
      { id: "cd", name: "Attic", auto: false, online: true, models: [model("only-attic"), model("peer", { peerID: "x" })] },
    ],
  };
  const here = [model("qwen", { ctx: 32768 })];
  const list = farList(far, here);
  it("names each machine's models and leaves its peers out", () => {
    expect(list.map((m) => m.id)).toEqual(["@ab/qwen", "@ab/clip", "@cd/only-attic", "@auto/qwen"]);
    expect(list[0].machine).toEqual({ id: "ab", name: "Desk" });
    expect(list[0].family).toBe("ab:f1");
  });
  it("Auto has each model once: loaded if it is anywhere, with the smallest context", () => {
    const auto = list.find((m) => m.id === "@auto/qwen")!;
    expect([auto.state, auto.ctx]).toEqual(["ready", 8192]);
    expect(here[0].state).toBe("stopped");
  });
  it("offers no Auto while it is off", () => {
    expect(farList({ ...far, auto: false }, here).some((m) => m.id.startsWith("@auto/"))).toBe(false);
  });
  it("renames the readings", () => {
    expect(Object.keys(farMetrics(far))).toEqual(["@ab/qwen", "@auto/qwen"]);
  });
  it("prefers this machine", () => {
    expect(nearFirst([...list, ...here])).toEqual(here);
    expect(nearFirst(list)).toHaveLength(4);
  });
});
