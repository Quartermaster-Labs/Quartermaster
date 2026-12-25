// Graphics memory, card by card. Pure: the live stores sit in stores/cards.ts.
//
// What is measured is each card's TOTAL use. How a model divides over several cards
// is not reported by anything, so that part is worked out from the split it was
// launched with (--tensor-split), the same way internal/autogen/gpuset.go plans it:
// weights and conversation follow the split, the working buffers sit on the main
// card, and every further card pays a small fixed cost.
import type { ActivityLogEntry, GpuStat } from "./types";

/** Fixed cost of a card that is not the main one (gpuset.go). */
export const EXTRA_CARD_GB = 0.3;

export interface Card {
  id: number;
  name: string;
  usedGB: number;
  totalGB: number;
  tempC: number;
  utilPct: number;
}

/** One model's memory, by what it is for. GB. */
export interface Parts {
  model: number;
  talk: number;
  work: number;
  other: number;
}

export const PART_KEYS = ["model", "talk", "work", "other"] as const;
export type PartKey = (typeof PART_KEYS)[number];
export const PART_LABEL: Record<PartKey, string> = {
  model: "Model",
  talk: "Conversation",
  work: "Working space",
  other: "Other",
};
export const PART_COLOR: Record<PartKey, string> = {
  model: "var(--color-seg-model)",
  talk: "var(--color-seg-talk)",
  work: "var(--color-seg-work)",
  other: "var(--color-seg-other)",
};

export const noParts = (): Parts => ({ model: 0, talk: 0, work: 0, other: 0 });
export const partsTotal = (p: Parts): number => p.model + p.talk + p.work + p.other;
export function addParts(a: Parts, b: Parts): Parts {
  return { model: a.model + b.model, talk: a.talk + b.talk, work: a.work + b.work, other: a.other + b.other };
}

const shortCard = (name: string): string => name.replace(/^(?:AMD|NVIDIA|Intel(?:\(R\))?)\s+/i, "").replace(/^(?:Radeon|GeForce)(?:\(TM\))?\s+/i, "");

/**
 * The newest reading of every card. `devices` is how many the server places models
 * on; the monitor may also list a built-in one, which is the smallest.
 */
export function newestCards(stats: readonly GpuStat[], devices = 0): Card[] {
  const last = new Map<number, GpuStat>();
  for (const s of stats) if (s.mem_total_mb > 0) last.set(s.id, s);
  let list = [...last.values()];
  if (devices > 0 && list.length > devices) {
    const keep = new Set([...list].sort((a, b) => b.mem_total_mb - a.mem_total_mb).slice(0, devices).map((s) => s.id));
    list = list.filter((s) => keep.has(s.id));
  }
  list.sort((a, b) => a.id - b.id);
  const names = list.map((s) => shortCard(s.name || `Card ${s.id + 1}`));
  return list.map((s, i) => {
    const twins = names.filter((n) => n === names[i]).length > 1;
    const nth = names.slice(0, i + 1).filter((n) => n === names[i]).length;
    return {
      id: s.id,
      name: twins ? `${names[i]} (${nth})` : names[i],
      usedGB: s.mem_used_mb / 1024,
      totalGB: s.mem_total_mb / 1024,
      tempC: s.temp_c,
      utilPct: s.gpu_util_pct,
    };
  });
}

/** The card that carries the working buffers: the largest, first on a tie. */
export function mainCard(cards: readonly Pick<Card, "totalGB">[]): number {
  let best = 0;
  cards.forEach((c, i) => {
    if (c.totalGB > cards[best].totalGB + 0.01) best = i;
  });
  return best;
}

/** Each card's share (0..1) of a model, read off its launch command. */
export function splitOf(cmd: string, cards: readonly Pick<Card, "totalGB">[], shared: boolean): number[] {
  const n = cards.length;
  const only = (i: number) => cards.map((_, k) => (k === i ? 1 : 0));
  if (n <= 1) return n ? [1] : [];
  if (!shared) return only(mainCard(cards));
  const m = cmd.match(/(?:^|\s)(?:--tensor-split|-ts)[\s=]+([\d.,/]+)/);
  if (m) {
    const v = m[1].split(/[,/]/).map(Number);
    const r = cards.map((_, i) => (Number.isFinite(v[i]) ? Math.max(0, v[i]) : 0));
    const sum = r.reduce((a, b) => a + b, 0);
    if (sum > 0) return r.map((x) => x / sum);
  }
  if (/(?:^|\s)(?:--split-mode|-sm)[\s=]+none/.test(cmd)) return only(mainCard(cards));
  // No split given: llama.cpp divides by free memory, which on a card per model is its size.
  const total = cards.reduce((a, c) => a + c.totalGB, 0);
  return cards.map((c) => c.totalGB / total);
}

/** One model's parts, card by card. */
export function placeParts(p: Parts, share: readonly number[], main: number): Parts[] {
  const used = share.filter((s) => s > 0).length;
  const extra = share.reduce((n, s, i) => n + (s > 0 && i !== main ? EXTRA_CARD_GB : 0), 0);
  return share.map((s, i) => ({
    model: p.model * s,
    talk: p.talk * s,
    // The plan's total already holds the extra cards' cost, so it comes off the main card.
    work: i === main ? (used > 1 ? Math.max(0, p.work - extra) : p.work) : s > 0 ? Math.min(EXTRA_CARD_GB, p.work) : 0,
    other: i === main ? p.other : 0,
  }));
}

export interface LoadedModel {
  id: string;
  parts: Parts;
  share: number[];
}

export interface CardUse extends Card {
  /** Memory per loaded model on this card. */
  models: Record<string, Parts>;
  /** The desktop, other programs, and whatever the plan did not name. */
  otherApps: number;
  freeGB: number;
}

/**
 * Splits each card's measured use into its models and everything else. `restGB` is
 * the measured use that is not ours, when the server knows it (whole machine).
 */
export function cardUse(cards: readonly Card[], loaded: readonly LoadedModel[], restGB: number | null): CardUse[] {
  const main = mainCard(cards);
  const placed = loaded.map((m) => placeParts(m.parts, m.share, main));
  return cards.map((c, i) => {
    const planned = placed.map((p) => p[i] ?? noParts());
    const sum = planned.reduce((a, p) => a + partsTotal(p), 0);
    // With one card the two measured halves are exact, so the plan is stretched to
    // fit them. With several, only this card's total is known.
    const rest = cards.length === 1 && restGB !== null ? Math.min(c.usedGB, Math.max(0, restGB)) : Math.max(0, c.usedGB - sum);
    const ours = Math.max(0, c.usedGB - rest);
    const k = sum > ours && sum > 0 ? ours / sum : 1;
    const surplus = Math.max(0, ours - sum);
    const models: Record<string, Parts> = {};
    loaded.forEach((m, j) => {
      const p = planned[j];
      const own = sum > 0 ? partsTotal(p) / sum : 1 / loaded.length;
      models[m.id] = { model: p.model * k, talk: p.talk * k, work: p.work * k, other: p.other * k + surplus * own };
    });
    return { ...c, models, otherApps: loaded.length ? rest : c.usedGB, freeGB: Math.max(0, c.totalGB - c.usedGB) };
  });
}

/**
 * How busy a set of requests kept a model, as `cols` columns over the last `spanMs`:
 * 0 = idle, 1 = working the whole column. A request's timestamp is when it ended.
 */
export function busyColumns(rows: readonly Pick<ActivityLogEntry, "timestamp" | "duration_ms">[], now: number, cols: number, spanMs: number): number[] {
  const out = new Array<number>(cols).fill(0);
  const w = spanMs / cols;
  const start = now - spanMs;
  for (const r of rows) {
    const end = Date.parse(r.timestamp);
    if (!Number.isFinite(end) || end < start) continue;
    const from = Math.max(start, end - Math.max(0, r.duration_ms));
    const last = Math.min(cols - 1, Math.floor((end - start) / w));
    for (let c = Math.max(0, Math.floor((from - start) / w)); c <= last; c++) {
      const overlap = Math.min(end, start + (c + 1) * w) - Math.max(from, start + c * w);
      // A short answer still leaves a mark.
      out[c] = Math.min(1, out[c] + Math.max(0.12, overlap / w));
    }
  }
  return out;
}

/** One card's load over the last `spanMs`, `cols` columns, from the monitor's samples. */
export function loadColumns(samples: readonly { t: number; util: number }[], now: number, cols: number, spanMs: number): number[] {
  const sum = new Array<number>(cols).fill(0);
  const n = new Array<number>(cols).fill(0);
  for (const s of samples) {
    const c = Math.floor(((s.t - (now - spanMs)) / spanMs) * cols);
    if (c < 0 || c >= cols) continue;
    sum[c] += s.util / 100;
    n[c]++;
  }
  return sum.map((v, i) => (n[i] ? Math.min(1, v / n[i]) : 0));
}

export const gbText = (gb: number): string => `${gb.toFixed(1)} GB`;
