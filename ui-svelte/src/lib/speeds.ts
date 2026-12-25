// How fast a text model is: the live figure where there is one, the last request's otherwise.
// Only one of the two rates is live at a time; the other keeps what it last was.
import type { ActivityLogEntry } from "./types";

export interface Speeds {
  prompt: string;
  generation: string;
  firstToken: string;
}

const rate = (n: number): string => `${n >= 100 ? Math.round(n).toLocaleString("en-US") : n.toFixed(1)} tokens/s`;

export function speeds(live: { promptTps: number; tps: number } | undefined, last: ActivityLogEntry | undefined): Speeds {
  const t = last?.tokens;
  const prompt = live?.promptTps || t?.prompt_per_second || 0;
  const generation = live?.tps || t?.tokens_per_second || 0;
  const first = t?.time_to_first_ms ?? 0;
  return {
    prompt: prompt > 0 ? rate(prompt) : "-",
    generation: generation > 0 ? rate(generation) : "-",
    firstToken: first > 0 ? `${(first / 1000).toFixed(2)} s` : "-",
  };
}
