// What a model picker lists: one entry per file, its variants with it, the pinned and the
// loaded ones first.
import type { Model } from "./types";
import { buildRows, isLive } from "./modelTable";
import { splitFar } from "./farModels";
import { modelTitle, niceName } from "./modelName";

export interface ChoiceVariant {
  id: string;
  label: string;
  live: boolean;
}
export interface Choice {
  id: string;
  title: string;
  quant: string;
  /** GiB on the card, or of the file when nothing is estimated; 0 when unknown. */
  gb: number;
  /** One of its entries, the plain one or a variant, is in memory. */
  live: boolean;
  /** The plain entry itself is. */
  baseLive: boolean;
  pinned: boolean;
  variants: ChoiceVariant[];
}
export interface ChoiceGroup {
  /** "" for this machine. */
  peer: string;
  items: Choice[];
}

/** A variant on a small chip: "64k", "Vision". */
export function chipLabel(v: string): string {
  return /^\d+(?:\.\d+)?[km]$/i.test(v) ? v.toLowerCase() : niceName(v);
}

/**
 * Which chips go on a line `room` wide: all of them, or as many as leave space for the "+N" chip
 * (`more` wide). `first` are the ones to keep before any other, by index.
 */
export function fitChips(widths: readonly number[], room: number, gap: number, more: number, first: readonly number[] = []): Set<number> {
  const all = [...widths.keys()];
  if (widths.reduce((sum, w) => sum + w + gap, -gap) <= room) return new Set(all);
  const kept = new Set<number>();
  let used = more;
  for (const i of new Set([...first, ...all])) {
    if (used + gap + widths[i] <= room) {
      used += gap + widths[i];
      kept.add(i);
    } else if (!first.includes(i)) break;
  }
  return kept;
}

export function modelChoices(models: readonly Model[], pins: readonly string[], query = "", names: "id" | "name" = "name"): ChoiceGroup[] {
  const terms = query.toLowerCase().split(/\s+/).filter(Boolean);
  const pinned = new Set(pins);
  const keep = (c: Choice, name = "") => {
    const hay = [c.id, c.title, c.quant, name, ...c.variants.map((v) => v.id)].join(" ").toLowerCase();
    return terms.every((t) => hay.includes(t));
  };
  const order = (a: Choice, b: Choice) =>
    Number(b.pinned) - Number(a.pinned) || Number(b.live) - Number(a.live) || a.title.localeCompare(b.title, undefined, { numeric: true }) || b.gb - a.gb || a.id.localeCompare(b.id);
  const out: ChoiceGroup[] = [];
  const add = (peer: string, items: Choice[]) => items.length && out.push({ peer, items: items.sort(order) });

  const local = models.filter((m) => !m.peerID && !m.unlisted);
  add(
    "",
    buildRows(local)
      .flatMap((r) => r.quants)
      .map((q) => ({
        name: q.base.name,
        id: q.base.id,
        title: names === "id" ? splitFar(q.base.id).model : modelTitle(q.base),
        quant: names === "id" ? "" : q.quant,
        gb: q.base.estVramGB || q.base.sizeGB || 0,
        live: q.live,
        baseLive: isLive(q.base),
        pinned: pinned.has(q.base.id),
        variants: q.variants.map((v) => ({ id: v.model.id, label: chipLabel(v.label), live: isLive(v.model) })),
      }))
      .filter((c) => keep(c, c.name)),
  );

  // Another machine's models: its ids are all that is known about them.
  const peers = new Map<string, Choice[]>();
  for (const m of models) {
    if (!m.peerID || m.unlisted) continue;
    const c: Choice = { id: m.id, title: m.name || m.id, quant: "", gb: 0, live: isLive(m), baseLive: isLive(m), pinned: pinned.has(m.id), variants: [] };
    if (keep(c)) peers.set(m.peerID, [...(peers.get(m.peerID) ?? []), c]);
  }
  for (const [peer, items] of [...peers].sort(([a], [b]) => a.localeCompare(b))) add(peer, items);
  return out;
}
