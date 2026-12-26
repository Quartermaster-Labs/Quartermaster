// What to say about a model that did not load, or quit while running.

/** One thing to change, for the failures that have a usual cause. "" = none. */
export function failureHint(reason: string): string {
  if (/out of memory|unable to allocate|failed to allocate|failed to fit|OutOfDeviceMemory|OutOfHostMemory|bad_alloc/i.test(reason))
    return "It ran out of memory. Lower the context size, the parallel slots or the GPU layers, or unload something else.";
  if (/health check timed out/i.test(reason)) return "It was still loading when the time ran out. A very large model may need a longer health check timeout.";
  if (/unknown (?:model )?architecture/i.test(reason)) return "This backend is too old for the model. Update it in Settings, Backends.";
  if (/invalid argument|unknown argument|error while handling argument/i.test(reason)) return "The backend refused a launch argument. Check the custom launch arguments.";
  return "";
}

export interface Failed {
  id: string;
  reason: string;
  at: number;
  crashed: boolean;
}

/** What is left to show: the newest first, without what was dismissed. */
export function openFailures(server: Failed[], local: Failed[], dismissed: Record<string, number>): Failed[] {
  // The server heard it from the backend; this window only saw its request fail.
  const known = new Set(server.map((f) => f.id));
  return [...server, ...local.filter((f) => !known.has(f.id))]
    .filter((f) => f.at > (dismissed[f.id] ?? 0))
    .sort((a, b) => b.at - a.at);
}
