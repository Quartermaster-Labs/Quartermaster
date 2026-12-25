// Loads started from this window, so any view can show and cancel them.
import { get, writable } from "svelte/store";
import { SvelteSet } from "svelte/reactivity";
import { loadModel, models, unloadSingleModel } from "./api";
import { notify } from "../lib/confirm";

export const pendingLoads = writable<Record<string, boolean>>({});
const controllers = new Map<string, AbortController>();

export async function startLoad(id: string): Promise<void> {
  if (controllers.has(id)) return;
  const c = new AbortController();
  controllers.set(id, c);
  pendingLoads.update((p) => ({ ...p, [id]: true }));
  try {
    await loadModel(id, c.signal);
  } catch (e) {
    await notify("This model did not load", e instanceof Error ? e.message : String(e));
  } finally {
    controllers.delete(id);
    pendingLoads.update(({ [id]: _, ...rest }) => rest);
  }
}

/** Stops a load, whoever asked for it. */
export function cancelLoad(id: string): void {
  controllers.get(id)?.abort();
  if (get(models).some((m) => m.id === id && m.state === "starting")) void unload(id);
}

/** Models on their way out, so a button can say so before the server does. */
export const unloading = new SvelteSet<string>();
export async function unload(id: string): Promise<void> {
  if (unloading.has(id)) return;
  unloading.add(id);
  try {
    await unloadSingleModel(id);
  } catch (e) {
    await notify("This model did not unload", e instanceof Error ? e.message : String(e));
  } finally {
    unloading.delete(id);
  }
}

/** Unload, then load: a model Windows moved to main memory gets placed again. */
export async function reload(id: string): Promise<void> {
  await unload(id);
  await startLoad(id);
}
