import type { ModelVariant } from "../stores/api";

/** A copy of a variant under a free name. `v` must be plain data, not a proxy. */
export function copyVariant(v: ModelVariant, taken: string[]): ModelVariant {
  const used = new Set(taken.map((n) => n.toLowerCase()));
  const base = `${v.name || "variant"}-copy`;
  let name = base;
  for (let n = 2; used.has(name.toLowerCase()); n++) name = `${base}${n}`;
  const copy = { ...structuredClone(v), name };
  // The one named "vision" has its projector on the GPU because of that name. The
  // copy has another, so what the original got for free is written down.
  if (v.name.toLowerCase() === "vision" && !v.mmproj) copy.mmproj = "gpu";
  return copy;
}
