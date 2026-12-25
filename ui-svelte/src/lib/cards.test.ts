import { describe, it, expect } from "vitest";
import { busyColumns, cardUse, loadColumns, mainCard, newestCards, partsTotal, placeParts, splitOf, type Card, type Parts } from "./cards";
import type { GpuStat } from "./types";

const card = (id: number, name: string, used: number, total: number): Card => ({ id, name, usedGB: used, totalGB: total, tempC: 0, utilPct: 0 });
const stat = (id: number, name: string, used: number, total: number): GpuStat => ({
  timestamp: "", id, name, uuid: "", temp_c: 0, vram_temp_c: 0, gpu_util_pct: 0, mem_util_pct: 0,
  mem_used_mb: used * 1024, mem_total_mb: total * 1024, fan_speed_pct: 0, power_draw_w: 0,
});
const parts: Parts = { model: 16, talk: 4, work: 1.5, other: 1 };

describe("newestCards", () => {
  it("keeps each card's last reading, in card order", () => {
    const c = newestCards([stat(1, "NVIDIA GeForce RTX 4070", 1, 12), stat(0, "NVIDIA GeForce RTX 4090", 2, 24), stat(0, "NVIDIA GeForce RTX 4090", 9, 24)]);
    expect(c.map((x) => [x.name, x.usedGB])).toEqual([["RTX 4090", 9], ["RTX 4070", 1]]);
  });
  it("drops a built-in card the server does not use", () => {
    expect(newestCards([stat(0, "AMD Radeon(TM) Graphics", 0.1, 0.5), stat(1, "AMD Radeon RX 7900 XTX", 3, 24)], 1).map((c) => c.name)).toEqual(["RX 7900 XTX"]);
  });
  it("numbers two cards of the same name", () => {
    expect(newestCards([stat(0, "RTX 3090", 0, 24), stat(1, "RTX 3090", 0, 24)]).map((c) => c.name)).toEqual(["RTX 3090 (1)", "RTX 3090 (2)"]);
  });
});

describe("splitOf", () => {
  const two = [card(0, "a", 0, 24), card(1, "b", 0, 12)];
  it("reads the launch command", () => {
    expect(splitOf("llama-server --tensor-split 65,35 -c 1", two, true)).toEqual([0.65, 0.35]);
    expect(splitOf("llama-server -ts 3/1", two, true)).toEqual([0.75, 0.25]);
  });
  it("puts a model that cannot be shared on the largest card", () => {
    expect(splitOf("sd-server --tensor-split 1,1", [two[1], two[0]], false)).toEqual([0, 1]);
    expect(splitOf("llama-server --split-mode none", two, true)).toEqual([1, 0]);
  });
  it("falls back to the cards' sizes", () => {
    const r = splitOf("llama-server", two, true);
    expect(r[0]).toBeCloseTo(2 / 3);
  });
  it("is trivial with one card", () => {
    expect(splitOf("--tensor-split 1,1", [two[0]], true)).toEqual([1]);
  });
});

describe("placeParts", () => {
  it("loses nothing", () => {
    for (const share of [[1], [0.65, 0.35], [0.25, 0.25, 0.25, 0.25], [0, 1]]) {
      const sum = placeParts(parts, share, share.length === 2 && share[0] === 0 ? 1 : 0).reduce((a, p) => a + partsTotal(p), 0);
      expect(sum).toBeCloseTo(partsTotal(parts));
    }
  });
});

describe("cardUse", () => {
  it("adds up to what the card measured", () => {
    const [u] = cardUse([card(0, "a", 23, 24)], [{ id: "m", parts, share: [1] }], 0.5);
    expect(partsTotal(u.models.m) + u.otherApps).toBeCloseTo(23);
    expect(u.otherApps).toBeCloseTo(0.5);
    expect(u.models.m.other).toBeCloseTo(1); // 22.5 measured = 22.5 planned
  });
  it("shrinks a plan that over-counts and never goes negative", () => {
    const [u] = cardUse([card(0, "a", 12, 24)], [{ id: "m", parts, share: [1] }], 2);
    expect(partsTotal(u.models.m)).toBeCloseTo(10);
    expect(u.freeGB).toBeCloseTo(12);
  });
  it("splits several cards and leaves the rest to other programs", () => {
    const cards = [card(0, "a", 18, 24), card(1, "b", 8, 12)];
    const use = cardUse(cards, [{ id: "m", parts, share: [0.65, 0.35] }], 0.5);
    use.forEach((u, i) => expect(partsTotal(u.models.m) + u.otherApps).toBeCloseTo(cards[i].usedGB));
    expect(use[0].models.m.model).toBeGreaterThan(use[1].models.m.model);
  });
  it("is all other programs when nothing is loaded", () => {
    expect(cardUse([card(0, "a", 2, 24)], [], 2)[0].otherApps).toBe(2);
  });
});

it("mainCard is the largest, the first on a tie", () => {
  expect(mainCard([card(0, "a", 0, 12), card(1, "b", 0, 24)])).toBe(1);
  expect(mainCard([card(0, "a", 0, 24), card(1, "b", 0, 24)])).toBe(0);
});

describe("history", () => {
  const now = Date.parse("2026-12-25T12:00:00Z");
  it("marks the time a request ran, not the moment it ended", () => {
    const h = busyColumns([{ timestamp: new Date(now - 60_000).toISOString(), duration_ms: 120_000 }], now, 10, 600_000);
    expect(h.map((v) => v > 0)).toEqual([false, false, false, false, false, false, false, true, true, true]);
    expect(h[7]).toBe(1);
  });
  it("ignores what is older than the window", () => {
    expect(busyColumns([{ timestamp: new Date(now - 700_000).toISOString(), duration_ms: 1000 }], now, 10, 600_000).every((v) => v === 0)).toBe(true);
  });
  it("averages a card's load per column", () => {
    expect(loadColumns([{ t: now - 1000, util: 40 }, { t: now - 2000, util: 60 }], now, 2, 10_000)).toEqual([0, 0.5]);
  });
});
