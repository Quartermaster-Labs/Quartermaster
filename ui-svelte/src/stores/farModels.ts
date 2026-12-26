// The connected machines' models in the playground's list, kept fresh while it is looked at.
import { derived, get } from "svelte/store";
import { AUTO, splitFar, type FarModels } from "../lib/farModels";
import { farModels } from "./api";

const EVERY = 10_000;
// Nothing connected: look now and then, a machine may be added or come online.
const EVERY_IDLE = 30_000;

export async function refreshFar(): Promise<void> {
  try {
    const res = await fetch("/api/machine-models");
    if (!res.ok) return;
    const got = (await res.json()) as FarModels;
    if (Array.isArray(got?.machines)) farModels.set(got);
  } catch {
    // The list stays as it was; the next look is a moment away.
  }
}

export function watchFar(): () => void {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let stopped = false;
  const tick = async () => {
    clearTimeout(timer);
    if (!document.hidden) await refreshFar();
    if (!stopped) timer = setTimeout(tick, get(farModels).machines.length ? EVERY : EVERY_IDLE);
  };
  const seen = () => void (document.hidden || tick());
  document.addEventListener("visibilitychange", seen);
  void tick();
  return () => {
    stopped = true;
    clearTimeout(timer);
    document.removeEventListener("visibilitychange", seen);
  };
}

/** What a model's machine is called, "" for this one. */
export const machineOf = derived(farModels, ($far) => (id: string): string => {
  const { machine } = splitFar(id);
  if (!machine) return "";
  return machine === AUTO ? "Auto" : ($far.machines.find((m) => m.id === machine)?.name ?? "another machine");
});

/** A model id for reading: "qwen3.8-27b on Living Room". `answered` is the machine that did it, when known. */
export const modelLabel = derived(machineOf, ($name) => (id: string | undefined, answered = ""): string => {
  if (!id) return "";
  const { machine, model } = splitFar(id);
  const where = answered || (machine === AUTO ? "" : $name(id));
  return where ? `${model} on ${where}` : model;
});
