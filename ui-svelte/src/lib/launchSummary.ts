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
  return [...new Set((spec ?? "").split(/[,+]/).filter((s) => s && s !== "none"))].join(" + ") || "off";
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
    add("CFG scale", f.cfg);
    add("Sampling method", f.sampler);
    if (f.width && f.height) add("Size", `${f.width} x ${f.height}`);
    add("Offload to CPU", /--offload-to-cpu/.test(cmd) ? "on" : "off");
  } else {
    const slots = Number(f.parallel) || 1;
    const ctx = m.ctx || (Number(f.ctx) || 0) / slots;
    add("Context size", ctx ? tokensK(ctx) : undefined);
    const blocks = cfg?.blockCount ?? 0;
    const ngl = Number(f.ngl);
    if (f.ngl && Number.isFinite(ngl)) add("GPU layers", blocks ? `${Math.min(ngl, blocks)} of ${blocks}` : f.ngl);
    if (Number(f.ncmoe) > 0) add("CPU MoE layers", f.ncmoe);
    if (f.kvK) add("KV cache", f.kvV && f.kvV !== f.kvK ? `${f.kvK}, ${f.kvV}` : f.kvK);
    if (f.ctx || f.spec) add("Speculative decoding", specText(f.spec));
    if (slots > 1) add("Parallel slots", String(slots));
    if (f.reasoning === "off") add("Reasoning", "off");
  }
  add("Backend", backendName(cmd, cfg));
  return out;
}
