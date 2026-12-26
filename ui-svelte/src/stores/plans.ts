// Load plans of models that are not loaded, for "what will it take". Fetched once
// per id and thrown away when the catalog changes, which is what a config edit does.
import { writable } from "svelte/store";
import { estimatePlan, models, type PlanEstimate } from "./api";
import { llamaSized } from "./vram";
import type { Model } from "../lib/types";

export const plans = writable<Record<string, PlanEstimate>>({});
const asked = new Set<string>();
let sizes = "";

models.subscribe((list) => {
  const now = list.map((m) => `${m.id}:${m.estVramGB ?? 0}:${m.ctx ?? 0}`).join();
  if (now === sizes) return;
  sizes = now;
  asked.clear();
  plans.set({});
});

export function wantPlan(m: Model): void {
  if (asked.has(m.id) || m.peerID || m.machine || !llamaSized(m)) return;
  asked.add(m.id);
  estimatePlan(m.id, { actual: true })
    .then((p) => plans.update((all) => ({ ...all, [m.id]: p })))
    .catch(() => {}); // no plan for this backend: the total is all there is
}
