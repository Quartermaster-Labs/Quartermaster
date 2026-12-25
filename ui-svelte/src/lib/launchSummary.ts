// The handful of launch settings worth reading at a glance, off the real command.
import type { Model } from "./types";
import type { ModelConfig } from "../stores/api";
import { tokensK } from "./modelName";

const FLAG: Record<string, string> = {
  "-c": "ctx", "--ctx-size": "ctx", "--max-context": "ctx",
  "-ngl": "ngl", "--n-gpu-layers": "ngl", "--gpu-layers": "ngl",
  "-ncmoe": "ncmoe", "--n-cpu-moe": "ncmoe",
  "-ctk": "kvK", "--cache-type-k": "kvK", "-ctv": "kvV", "--cache-type-v": "kvV", "--kv": "kvK",
  "--spec-type": "spec", "-np": "parallel", "--parallel": "parallel",
  "--reasoning": "reasoning", "--reasoning-budget": "budget",
  "--steps": "steps", "--cfg-scale": "cfg", "--sampling-method": "sampler", "--width": "width", "--height": "height",
};
const SPEC: Record<string, string> = {
  "draft-mtp": "Draft layers", "draft-dflash": "Draft model", "draft-simple": "Draft model", "draft-eagle3": "Draft model",
  "ngram-mod": "repeats", "ngram-simple": "repeats", "ngram-cache": "repeats", "ngram-map-k": "repeats", "ngram-map-k4v": "repeats",
};

export function readFlags(cmd: string): Record<string, string> {
  const out: Record<string, string> = {};
  const t = cmd.split(/\s+/).filter(Boolean);
  for (let i = 0; i < t.length - 1; i++) {
    const k = FLAG[t[i]];
    if (k) out[k] = k === "spec" && out.spec ? `${out.spec},${t[i + 1]}` : t[i + 1];
  }
  return out;
}

export function specText(spec: string | undefined): string {
  const parts = [...new Set((spec ?? "").split(/[,+]/).filter((s) => s && s !== "none").map((s) => SPEC[s] ?? s))];
  if (!parts.length) return "Off";
  const s = parts.join(" + ");
  return s[0].toUpperCase() + s.slice(1);
}

/** Which registered backend a command starts: the row whose program it names. */
export function backendName(cmd: string, cfg?: Pick<ModelConfig, "backends" | "override">): string {
  const norm = (s: string) => s.replace(/["']/g, "").replace(/\\/g, "/").toLowerCase();
  const c = norm(cmd);
  const hit = cfg?.backends?.filter((b) => b.path && c.includes(norm(b.path))).sort((a, b) => b.path.length - a.path.length || Number(!!b.build) - Number(!!a.build))[0];
  if (hit) return hit.version && !hit.name.includes(hit.version) ? `${hit.name} ${hit.version}` : hit.name;
  return cmd.match(/([\w.-]+?)(?:\.exe)?["']?(?:\s|$)/)?.[1] ?? "";
}

export function launchSummary(m: Model, cmd: string, cfg?: ModelConfig): [string, string][] {
  const f = readFlags(cmd);
  const out: [string, string][] = [];
  const add = (k: string, v: string | undefined) => v && out.push([k, v]);
  if (f.steps || f.width || cfg?.isImage) {
    add("Steps", f.steps);
    add("Guidance", f.cfg);
    add("Sampler", f.sampler);
    if (f.width && f.height) add("Size", `${f.width} x ${f.height}`);
    add("Weights", /--offload-to-cpu/.test(cmd) ? "In main memory" : "On the graphics card");
  } else {
    const slots = Number(f.parallel) || 1;
    const ctx = m.ctx || (Number(f.ctx) || 0) / slots;
    add("Context", ctx ? tokensK(ctx) : undefined);
    const blocks = cfg?.blockCount ?? 0;
    const ngl = Number(f.ngl);
    if (f.ngl && Number.isFinite(ngl)) add("Layers", blocks ? `${Math.min(ngl, blocks)} of ${blocks}` : f.ngl);
    if (Number(f.ncmoe) > 0) add("Expert layers in main memory", f.ncmoe);
    if (f.kvK) add("Conversation cache", f.kvV && f.kvV !== f.kvK ? `${f.kvK}, ${f.kvV}` : f.kvK);
    if (f.ctx || f.spec) add("Speed-up", specText(f.spec));
    if (slots > 1) add("Answers at once", String(slots));
    if (f.reasoning === "off") add("Thinking", "Off");
  }
  add("Backend", backendName(cmd, cfg));
  return out;
}
