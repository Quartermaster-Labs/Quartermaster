// Every graphics card with what is on it, live. The arithmetic is lib/cards.ts.
import { derived } from "svelte/store";
import { cardSamples, gpuReadings, pooledVram } from "./perf";
import { activeEstimates, llamaSized, vramBreakdown } from "./vram";
import { running } from "./activity";
import { cardUse, newestCards, noParts, splitOf, type CardUse, type Parts } from "../lib/cards";
import type { Model } from "../lib/types";
import type { PlanEstimate } from "./api";

export const cards = derived([gpuReadings, pooledVram], ([$g, $p]) => newestCards($g, $p?.devices ?? 0));

/** A load plan, grouped into the four parts the app shows. */
export function planParts(e: PlanEstimate): Parts {
  const talk = (e.ram?.kvGB ? 0 : Math.max(0, e.kvReserveGB)) + Math.max(0, e.checkpointGB ?? 0);
  const work = Math.max(0, e.computeBufGB ?? 0) + Math.max(0, e.promptChunkGB ?? 0);
  const other = Math.max(0, e.draftGB ?? 0) + Math.max(0, e.mmprojGB ?? 0) + Math.max(0, e.overheadGB ?? 0);
  const total = Math.max(0, e.estVramGB);
  return { model: Math.max(0, total - talk - work - other), talk, work, other };
}

/** All the system memory a plan takes. */
export const planRamGB = (e: PlanEstimate): number => e.ram?.totalGB ?? e.estRamGB;

/** A loaded model's parts: its plan when it has one, else its size as one block. */
function partsOf(m: Model, est?: PlanEstimate): Parts {
  if (est) return planParts(est);
  return { ...noParts(), model: m.estVramGB || m.sizeGB || 0 };
}

export const cardsInUse = derived([cards, running, activeEstimates, vramBreakdown], ([$cards, $run, $est, $bd]): CardUse[] => {
  const loaded = $run.map((m) => ({
    id: m.id,
    parts: partsOf(m, $est[m.id]),
    share: splitOf(m.runningCmd ?? "", $cards, llamaSized(m)),
  }));
  // Stray servers count as other programs: they are not ours to show as a model.
  const rest = $bd ? $bd.segments.filter((s) => s.label === "System" || s.label === "Foreign").reduce((a, s) => a + s.mb, 0) / 1024 : null;
  return cardUse($cards, loaded, rest);
});

export { cardSamples };
