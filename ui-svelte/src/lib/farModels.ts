// Models of the connected machines, as the playground lists them beside this one's.
//
// Such a model is called "@<machine>/<its id there>". The name travels through the
// pickers, the saved choices and the chats like any other id; only where a request
// is made does it turn into that machine's address and the model's own name
// (`target`, and farModel in internal/server/autoroute.go for the chat turns).
import type { BackendMetrics, Model } from "./types";
import { modelCategory, type ModelCategory } from "./modelUtils";

export const AUTO = "auto";

export interface FarMachine {
  id: string;
  name: string;
  /** Auto may choose it. */
  auto: boolean;
  online: boolean;
  models: Model[];
  metrics?: BackendMetrics[];
}
export interface FarModels {
  /** The Auto address is on. */
  auto: boolean;
  machines: FarMachine[];
}

export function splitFar(id: string): { machine: string; model: string } {
  const m = /^@([^/]+)\/(.+)$/s.exec(id);
  return m ? { machine: m[1], model: m[2] } : { machine: "", model: id };
}
export const isFar = (id: string): boolean => splitFar(id).machine !== "";
export const farId = (machine: string, model: string): string => (machine ? `@${machine}/${model}` : model);

/** Where requests for a model go: put `at` before the path and `model` in the request. */
export function target(id: string): { at: string; model: string } {
  const { machine, model } = splitFar(id);
  return { at: machine ? `/m/${encodeURIComponent(machine)}` : "", model };
}

/** The kinds Auto takes. The others leave something behind on one machine: a video job, a voice. */
const AUTO_KINDS: ModelCategory[] = ["llm", "image", "transcribe", "segment", "decision", "embed"];

function move(m: Model, id: string, name: string): Model {
  const far = <T extends { model: string } | undefined>(e: T): T => (e ? { ...e, model: farId(id, e.model) } : e);
  return {
    ...m,
    id: farId(id, m.id),
    machine: { id, name },
    // Two machines can have the same file: only entries of one machine are variants of each other.
    family: m.family && `${id}:${m.family}`,
    promptEnhancer: far(m.promptEnhancer),
    promptEnhancerEdit: far(m.promptEnhancerEdit),
  };
}

/** Everything the picker offers beside this machine's own models. */
export function farList(far: FarModels, here: readonly Model[]): Model[] {
  const out: Model[] = [];
  for (const mc of far.machines) for (const m of mc.models) if (!m.peerID) out.push(move(m, mc.id, mc.name));
  if (!far.auto) return out;
  const auto = new Map<string, Model>();
  for (const m of [...here, ...far.machines.filter((x) => x.auto).flatMap((x) => x.models)]) {
    if (m.peerID || !AUTO_KINDS.includes(modelCategory(m))) continue;
    const had = auto.get(m.id);
    if (!had) auto.set(m.id, { ...m });
    else {
      if (m.state === "ready") had.state = "ready";
      if (m.ctx && had.ctx) had.ctx = Math.min(had.ctx, m.ctx);
    }
  }
  for (const m of auto.values()) out.push(move(m, AUTO, "Auto"));
  return out;
}

/** The live readings of the far models, under the names they have here. */
export function farMetrics(far: FarModels): Record<string, BackendMetrics> {
  const out: Record<string, BackendMetrics> = {};
  for (const mc of far.machines) {
    for (const b of mc.metrics ?? []) {
      out[farId(mc.id, b.model)] = b;
      if (far.auto && mc.auto) out[farId(AUTO, b.model)] ??= b;
    }
  }
  return out;
}

/** This machine's models, or everything when it has none: for a choice nobody made by hand. */
export function nearFirst<T extends { machine?: unknown }>(list: readonly T[]): T[] {
  const near = list.filter((m) => !m.machine);
  return near.length ? near : [...list];
}

/** A saved pick stands while its machine is offline. Falling back to another model would answer from somewhere else without a word. */
export const keepsPick = (id: string, list: readonly { id: string }[]): boolean => list.some((m) => m.id === id) || isFar(id);
