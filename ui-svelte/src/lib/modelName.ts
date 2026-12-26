// What a model is called on screen: "Qwen3.8 27B" + "IQ4_XS" + "32k context", out
// of an id like qwen3.8-27b-ud3-iq4_xs-32k. Cosmetic only: load, unload and links
// always use the id.
import type { Model } from "./types";
import { splitFar } from "./farModels";
import { baseKey, quantOf } from "./modelTable";

// Short tokens that are initials, not words.
const INITIALS = /^(?:it|qat|vl|tts|gte|lfm\d*|gsq|rco|ud\d*|mtp|awq|pe|t2i|i2i|moe|sdxl|sd\d*|nvfp\d+|ltx|xl|ace)$/i;
// Parameter counts: 27b, 1.7b, a3b, e4b, 350m.
const COUNT = /^[ae]?\d+(?:\.\d+)?[bm]$/i;

export function niceName(s: string): string {
  return s
    .split(/[-_\s]+/)
    .filter(Boolean)
    .map((w) => (COUNT.test(w) || INITIALS.test(w) ? w.toUpperCase() : w[0].toUpperCase() + w.slice(1)))
    .join(" ");
}

export interface ModelName {
  title: string;
  /** Weight type, "" when the file names none. */
  quant: string;
  /** What sets this entry apart from its siblings over the same file, "" for the plain one. */
  variant: string;
}

const escape = (s: string): string => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** "32k" -> "32k context", "game" -> "Game". */
export function variantLabel(v: string): string {
  if (!v) return "Default";
  return /^\d+(?:\.\d+)?[km]$/i.test(v) ? `${v.toLowerCase()} context` : niceName(v);
}

export function nameParts(m: Pick<Model, "id" | "name" | "quant" | "quantLabel">): ModelName {
  const id = splitFar(m.id).model;
  const base = baseKey(id);
  const quant = quantOf(m as Model);
  let rest = id.slice(base.length).replace(/^[-_:.]/, "");
  if (quant) rest = rest.replace(new RegExp(`^${escape(quant)}`, "i"), "").replace(/^[-_:.]/, "");
  // A name the user typed wins, whole.
  if (m.name && m.name !== m.id) return { title: m.name, quant, variant: rest };
  return { title: niceName(base), quant, variant: rest };
}

/** One-line title: the name, plus the variant when there is one. */
export function modelTitle(m: Pick<Model, "id" | "name" | "quant" | "quantLabel">): string {
  const p = nameParts(m);
  return p.variant && !(m.name && m.name !== m.id) ? `${p.title}, ${variantLabel(p.variant)}` : p.title;
}

/** 100352 -> "98k", 262144 -> "256k", 1048576 -> "1M". */
export function tokensK(n: number): string {
  if (n >= 1_048_576) return `${+(n / 1_048_576).toFixed(1)}M`;
  if (n >= 1000) return `${Math.round(n / 1024)}k`;
  return String(Math.round(n));
}
