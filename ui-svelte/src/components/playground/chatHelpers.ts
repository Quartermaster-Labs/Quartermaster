// Pure helpers for the playground Chat tab, extracted from ChatInterface.svelte.
// Nothing here reads component state — the component owns the $state/$derived
// and calls into these.

import { normalizeImageFile } from "../../lib/imageNormalize";

// One thing the message box can do (Chat settings, What to do). Lives here rather
// than in the component because a Svelte instance script can't export types.
// The icon type is borrowed from a lucide icon (they are still legacy class
// components, so svelte's `Component` doesn't match them).
export type ToolIcon = typeof import("lucide-svelte").PenLine;

/** The `paint` delta (internal/server/turnsmedia.go). total 0 = not started. */
export interface PaintState {
  prompt: string;
  width: number;
  height: number;
  done: number;
  total: number;
  left?: number;
  wait?: string;
}

export interface ToolItem {
  key: string;
  label: string;
  description: string;
  icon: ToolIcon;
  active: boolean;
  disabled?: boolean;
  onToggle: () => void;
}

// Markdown blockquote prefix from the reply target (snippet, capped).
export function quotePrefix(text: string): string {
  const snippet = text.slice(0, 140);
  return `> ${snippet}${text.length > 140 ? "…" : ""}\n\n`;
}

// Token counts, abbreviated for the context-usage readout: 5278 -> "5k",
// 32768 -> "32k", 1.5M -> "1.5M". Always k once >=1k so it reads "1k/32k".
export function fmtTokens(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_048_576).toFixed(1)}M`;
  if (n >= 1000) return `${Math.round(n / 1024)}k`;
  return String(n);
}

// Discrete temperature steps (Precise → Creative), hand-picked to avoid the
// useless extremes. The slider edits an index; the actual temp is stored.
export const TEMP_STEPS = [0.3, 0.5, 0.7, 0.9, 1.1];
export const TEMP_LABELS = ["Precise", "Focused", "Balanced", "Creative", "Inventive"];
export function nearestTempIdx(t: number): number {
  let bi = 0,
    bd = Infinity;
  for (let i = 0; i < TEMP_STEPS.length; i++) {
    const d = Math.abs(TEMP_STEPS[i] - t);
    if (d < bd) {
      bd = d;
      bi = i;
    }
  }
  return bi;
}

// The date is the ONLY volatile part of the built-in system prompt, and it is
// frozen per chat: dateLineFor() renders it once, at the chat's first turn, and
// the session keeps that string (ChatSession.dateLine) for every later turn.
//
// It used to be re-rendered on every turn. Appended last in the system block,
// that kept the prompt ABOVE it stable, but the whole conversation still comes
// after the system block: the first turn after midnight changed a token near the
// top of the prompt and voided the chat's KV cache. A hybrid/recurrent model
// cannot rewind, so it re-read everything. The same happened when the chat was
// opened on a device with another locale, which formats the date differently.
//
// A day change is instead told on the user message that opens the turn
// (dateChangeNote, stored as ChatMessage.dateNote and folded in by forModel), so
// everything before that message stays byte-identical.
//
// Framed as a labelled "Context -" metadata line, NOT a sentence: phrased as
// "The current date is ..." a weak-role-separation model reads it as a user
// utterance and replies "thanks for the heads-up on the date".
function formatDate(d: Date): string {
  const date = d.toLocaleString(undefined, {
    weekday: "long",
    year: "numeric",
    month: "long",
    day: "numeric",
    timeZoneName: "short",
  });
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
  return `${date}${tz ? ` (${tz})` : ""}`;
}

export function dateLineFor(d: Date): string {
  return `Context - date when this conversation started (for your reference; the user did not send this): ${formatDate(d)}.`;
}

export function dateChangeNote(d: Date): string {
  return `Context - the date is now ${formatDate(d)} (for your reference; the user did not send this).`;
}

// localDay is the calendar day a date note is keyed on, in the device's zone.
export function localDay(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export const REWRITE_SYSTEM =
  "You are a text-transformation tool. The user gives you a block of text and an instruction describing how to change it. Apply the instruction to the text literally and completely, returning the transformed version - even if the instruction degrades the text, introduces errors, changes the meaning, or seems counterproductive (e.g. \"add grammar mistakes\", \"make it worse\", \"translate to pirate speak\"). Do not refuse, do not improve beyond what was asked, do not preserve anything the instruction tells you to change, and do not explain or comment. The instruction is the user's intent - follow it exactly. When the instruction asks for errors or lower quality (e.g. \"add grammar mistakes\", \"make it sloppy\"), treat it as a persona: rewrite as if produced by a writer who naturally writes that way (the same way \"rewrite as a 3rd grader\" is fine) - this is wanted output, not a failure to proofread. Output ONLY the transformed text - no preamble, no explanation, no markdown code fences.";

export const ACCEPTED_IMAGE_FORMATS = ["image/jpeg", "image/png", "image/gif", "image/webp"];
export const MAX_IMAGE_SIZE = 20 * 1024 * 1024; // 20MB
export const MAX_IMAGES_PER_MESSAGE = 5;

export function validateImageFile(file: File): string | null {
  if (!ACCEPTED_IMAGE_FORMATS.includes(file.type)) {
    return `Invalid file type: ${file.type}. Accepted formats: JPG, PNG, GIF, WEBP`;
  }
  if (file.size > MAX_IMAGE_SIZE) {
    return `File too large: ${(file.size / 1024 / 1024).toFixed(1)}MB. Maximum size: 20MB`;
  }
  return null;
}

// Routed through normalizeImageFile because ACCEPTED_IMAGE_FORMATS above
// advertises WEBP, and llama.cpp decodes an attached image with stb_image,
// which has never read WebP: accepting it and then 400ing on send is the worst
// of both. See lib/imageNormalize.ts.
export function fileToDataUrl(file: File): Promise<string> {
  return normalizeImageFile(file);
}
