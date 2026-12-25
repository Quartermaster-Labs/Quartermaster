// What the server did with saved KV caches, in words. A file that was read back
// is not yet a success: the model can load it and still read the whole text again,
// so those wait for the next request to say how much of it was really used.
import type { KvCacheEvent } from "../stores/api";

export type Tone = "good" | "bad" | "wait" | "plain";

const LOADED: Record<NonNullable<KvCacheEvent["outcome"]>, { text: string; tone: Tone }> = {
  pending: { text: "Restored, waiting for the next request", tone: "wait" },
  reused: { text: "Restored and reused", tone: "good" },
  "no-reuse": { text: "Restored, but the prompt was processed again", tone: "bad" },
  unconfirmed: { text: "Restored, but the model was unloaded first", tone: "plain" },
};

const DID: Record<string, { text: string; tone: Tone }> = {
  confirm: { text: "Restored and reused", tone: "good" },
  "confirm-miss": { text: "The prompt was processed again", tone: "bad" },
  "restore-hit": { text: "Restored", tone: "plain" },
  "restore-seed": { text: "Restored a shared prefix", tone: "plain" },
  "seed-pending": { text: "A shared prefix may be reused", tone: "wait" },
  "preamble-hit": { text: "Preamble restored", tone: "plain" },
  "preamble-warm": { text: "Preamble already in the slot", tone: "plain" },
  "preamble-mint": { text: "Preamble saved", tone: "plain" },
  save: { text: "Saved", tone: "plain" },
  "save-skip": { text: "Not saved", tone: "plain" },
  miss: { text: "Nothing saved for this prompt", tone: "plain" },
  "recurrent-skip-seed": { text: "Nothing saved, hybrid model cannot reuse a prefix", tone: "plain" },
  "recurrent-skip-shorter": { text: "Chat went back, saved cache not usable", tone: "plain" },
  error: { text: "Failed", tone: "bad" },
};

export function happened(e: Pick<KvCacheEvent, "op" | "outcome">): { text: string; tone: Tone } {
  return (e.outcome && LOADED[e.outcome]) || DID[e.op] || { text: e.op, tone: "plain" };
}

/** How much of the allowed space is taken, and whether either limit (space or number) is reached. */
export function fullness(s: { diskBytes?: number; maxBytes?: number; maxFiles?: number; files?: unknown[] | null }): { share: number; full: boolean } {
  const share = s.maxBytes ? Math.min(1, (s.diskBytes ?? 0) / s.maxBytes) : 0;
  return { share, full: share >= 1 || (!!s.maxFiles && (s.files?.length ?? 0) >= s.maxFiles) };
}

/** "570 MB", "1.6 GB": one decimal from a gigabyte up. */
export function size(bytes: number | undefined): string {
  const b = bytes ?? 0;
  if (b >= 1024 ** 3) return `${(b / 1024 ** 3).toFixed(1)} GB`;
  if (b >= 1024 ** 2) return `${Math.round(b / 1024 ** 2)} MB`;
  return b >= 1024 ? `${Math.round(b / 1024)} KB` : `${b} B`;
}
