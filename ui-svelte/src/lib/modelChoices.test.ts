import { describe, expect, it } from "vitest";
import { chipLabel, fitChips, modelChoices } from "./modelChoices";
import type { Model } from "./types";

const m = (id: string, o: Partial<Model> = {}): Model => ({ id, name: "", description: "", state: "stopped", unlisted: false, peerID: "", ...o }) as Model;
const big = { family: "/a.gguf", modelKey: "qwen3.8-27b", quant: "Q8_0" };
const list = [
  m("qwen3.8-27b-q8_0", { ...big, estVramGB: 21, sizeGB: 15 }),
  m("qwen3.8-27b-q8_0-64k", big),
  m("qwen3.8-27b-q8_0-vision", big),
  m("gemma4-12b-q4_k_m", { family: "/b.gguf", modelKey: "gemma4-12b", quant: "Q4_K_M", sizeGB: 8 }),
  m("hidden", { unlisted: true }),
  m("org/far-model", { peerID: "attic" }),
];
const ids = (g = modelChoices(list, [])) => g.map((x) => x.items.map((c) => c.id));

describe("modelChoices", () => {
  it("makes one entry of a file and its variants", () => {
    const q = modelChoices(list, [])[0].items.find((c) => c.id.startsWith("qwen"))!;
    expect(q).toMatchObject({ id: "qwen3.8-27b-q8_0", title: "Qwen3.8 27B", quant: "Q8_0", gb: 21 });
    expect(q.variants.map((v) => v.label)).toEqual(["64k", "Vision"]);
  });
  it("puts the pinned first, then the loaded, then by name", () => {
    expect(ids()).toEqual([["gemma4-12b-q4_k_m", "qwen3.8-27b-q8_0"], ["org/far-model"]]);
    const live = list.map((x) => (x.id.endsWith("64k") ? { ...x, state: "ready" as const } : x));
    expect(ids(modelChoices(live, []))[0][0]).toBe("qwen3.8-27b-q8_0");
    expect(ids(modelChoices(live, ["gemma4-12b-q4_k_m"]))[0][0]).toBe("gemma4-12b-q4_k_m");
  });
  it("finds a model by a variant, its shown name or its quant, all words together", () => {
    expect(ids(modelChoices(list, [], "64k"))).toEqual([["qwen3.8-27b-q8_0"]]);
    expect(ids(modelChoices(list, [], "gemma4 12B q4"))).toEqual([["gemma4-12b-q4_k_m"]]);
    expect(ids(modelChoices(list, [], "gemma 64k"))).toEqual([]);
  });
  it("shows ids to those who asked for ids, and leaves another machine's as they are", () => {
    expect(modelChoices(list, [], "", "id")[0].items[0]).toMatchObject({ title: "gemma4-12b-q4_k_m", quant: "" });
    expect(modelChoices(list, [])[1]).toMatchObject({ peer: "attic", items: [{ title: "org/far-model" }] });
  });
  it("keeps chips short", () => expect(["32K", "game", "vision"].map(chipLabel)).toEqual(["32k", "Game", "Vision"]));
});

describe("fitChips", () => {
  const fit = (room: number, first?: number[]) => [...fitChips([40, 40, 40, 60], room, 5, 30, first)].sort();
  it("shows all when they fit, to the pixel", () => {
    expect(fit(195)).toEqual([0, 1, 2, 3]);
    expect(fit(194)).toEqual([0, 1, 2]);
  });
  it("leaves room for the +N chip", () => {
    expect(fit(120)).toEqual([0, 1]);
    expect(fit(30)).toEqual([]);
  });
  it("keeps the one in use before the others", () => {
    expect(fit(140, [3])).toEqual([0, 3]);
    expect(fit(80, [3])).toEqual([0]);
  });
  it("has nothing to show for a model without variants", () => expect(fitChips([], 0, 5, 30).size).toBe(0));
});
