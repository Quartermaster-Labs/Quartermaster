// What loading a given model would take, against the cards as they are now.
import { derived } from "svelte/store";
import { cards, planParts } from "./cards";
import { plans } from "./plans";
import { running } from "./activity";
import { llamaSized } from "./vram";
import { fitText } from "../lib/fit";
import { mainCard, noParts, partsTotal, placeParts, splitOf, type Parts } from "../lib/cards";
import { modelTitle } from "../lib/modelName";
import type { Model } from "../lib/types";

export interface Take {
  parts: Parts;
  gb: number;
  /** The same parts, card by card. */
  placed: Parts[];
  text: string;
  /** False while only its total is known, not what it is made of. */
  detailed: boolean;
}

export const takeOf = derived([plans, cards, running], ([$plans, $cards, $running]) => (m: Model): Take => {
  const plan = $plans[m.id];
  const parts = plan ? planParts(plan) : { ...noParts(), model: m.estVramGB || m.sizeGB || 0 };
  const gb = partsTotal(parts);
  return {
    parts,
    gb,
    placed: placeParts(parts, splitOf("", $cards, llamaSized(m)), mainCard($cards)),
    detailed: !!plan,
    text: fitText({
      needGB: gb,
      totalGB: $cards.map((c) => c.totalGB),
      freeGB: $cards.map((c) => Math.max(0, c.totalGB - c.usedGB)),
      running: $running.filter((r) => r.id !== m.id).map(modelTitle),
    }),
  };
});
