// Models that did not load, or quit while running, until dismissed or loaded again.
import { derived, get, writable } from "svelte/store";
import { models } from "./api";
import { persistentStore } from "./persistent";
import { openFailures, type Failed } from "../lib/loadFailure";

// Only what this window's own request was told, for a load that never reached
// the backend and so left no reason with the model.
const local = writable<Record<string, Failed>>({});
/** The failure last dismissed, per model. Kept, so a reload does not bring it back. */
const dismissed = persistentStore<Record<string, number>>("dismissedFailures", {});

export const failures = derived([models, local, dismissed], ([$models, $local, $dismissed]) =>
  openFailures(
    $models.flatMap((m) => (m.failure ? [{ id: m.id, reason: m.failure.reason, at: m.failure.at, crashed: !!m.failure.crashed }] : [])),
    // A model that is up has got over it.
    Object.values($local).filter((f) => $models.some((m) => m.id === f.id && m.state === "stopped")),
    $dismissed,
  ),
);

export function reportFailure(id: string, reason: string): void {
  local.update((l) => ({ ...l, [id]: { id, reason, at: Date.now(), crashed: false } }));
}
export function clearFailure(id: string): void {
  local.update(({ [id]: _, ...rest }) => rest);
}
export function dismissFailure(f: Failed): void {
  clearFailure(f.id);
  // Models that are gone from the catalog would pile up here for good.
  const known = new Set(get(models).map((m) => m.id));
  dismissed.update((d) => ({ ...Object.fromEntries(Object.entries(d).filter(([id]) => known.has(id))), [f.id]: f.at }));
}
