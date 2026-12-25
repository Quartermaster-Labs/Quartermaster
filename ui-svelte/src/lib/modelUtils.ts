import type { Model } from "./types";

export interface GroupedModels {
  local: Model[];
  localMatching: Model[];
  peersByProvider: Record<string, Model[]>;
}

// prettifyModelName turns a raw model id ("gemma-3-12b-it") into a display label
// ("Gemma 3 12b It"): dashes/underscores become spaces, each word capitalized.
// Cosmetic only — callers keep model.id for load/unload/links.
export function prettifyModelName(s: string): string {
  return s
    .split(/[-_]/)
    .map((w) => (w ? w[0].toUpperCase() + w.slice(1) : w))
    .join(" ");
}

export type ModelCategory = "llm" | "image" | "video" | "3d" | "segment" | "music" | "tts" | "transcribe" | "embed" | "decision";

// Sub-menu order under the Models tab. LLM is the catch-all default.
export const MODEL_CATEGORIES: { id: ModelCategory; label: string }[] = [
  { id: "llm", label: "Chat" },
  { id: "image", label: "Pictures" },
  { id: "video", label: "Video" },
  { id: "3d", label: "3D" },
  { id: "segment", label: "Cut-outs" },
  { id: "music", label: "Music" },
  { id: "tts", label: "Voices" },
  { id: "transcribe", label: "Transcription" },
  { id: "embed", label: "Embeddings" },
  { id: "decision", label: "Decisions" },
];

export const CATEGORY_LABEL = Object.fromEntries(MODEL_CATEGORIES.map((c) => [c.id, c.label])) as Record<ModelCategory, string>;

// The Models page's top tabs: categories grouped by what they work on, so the
// bar stays three tabs however many categories exist. Every category belongs to
// exactly one group (a test pins that), and the group's leaves are listed in
// MODEL_CATEGORIES order so the sub-chips read the same as the old flat tabs.
export type ModelGroup = "text" | "visual" | "audio";
export const MODEL_GROUPS: { id: ModelGroup; label: string; categories: ModelCategory[] }[] = [
  { id: "text", label: "Text", categories: ["llm", "embed", "decision"] },
  { id: "visual", label: "Visual", categories: ["image", "video", "3d", "segment"] },
  { id: "audio", label: "Audio", categories: ["music", "tts", "transcribe"] },
];

export function modelGroupOf(c: ModelCategory): ModelGroup {
  return MODEL_GROUPS.find((g) => g.categories.includes(c))?.id ?? "text";
}

// Bucket a model by its declared capabilities. Anything that isn't clearly an
// image/audio/embedding model falls through to "llm". Segmentation is checked
// BEFORE image because SAM also declares in:image/out:image (image_to_image),
// and 3D before image for the same reason: a TRELLIS.2 model takes an image and
// is not a diffusion one.
export function modelCategory(m: Model): ModelCategory {
  const c = m.capabilities;
  if (c?.segmentation) return "segment";
  if (c?.image_to_3d) return "3d";
  // Before image: a video model is an sd-server diffusion model like any other
  // and may well advertise image capabilities alongside, but it answers on the
  // job API, so bucketing it as "image" would put it in the wrong tab.
  if (c?.video_generation) return "video";
  if (c?.image_generation || c?.image_to_image) return "image";
  // Before tts: music and separation models are audio.cpp models like the
  // speech ones, but answer only on /v1/music/* and /v1/audio/separations.
  if (c?.music_generation || c?.music_edit || c?.audio_separation || c?.music_transcription) return "music";
  if (c?.audio_speech) return "tts";
  if (c?.audio_transcriptions) return "transcribe";
  // Before embeddings and the llm fallback: a decision model is a llama-server model
  // like any other (it may even advertise vision), but it answers /v1/systemone, not
  // chat, so bucketing it as "llm" would offer it in every chat picker.
  if (c?.decisions) return "decision";
  if (c?.embeddings) return "embed";
  return "llm";
}

// How much of the GPU a loaded model is holding, for ranking several live models
// against each other. The sizer's prediction comes first because that is what is
// actually resident; the file size is the fallback for rows it never estimated
// (exec-per-request backends, peers). Both are optional, so `||` rather than
// `??`: a 0 here means "unknown", not "a zero-byte model".
export function modelWeightGB(m: Model): number {
  return m.estVramGB || m.sizeGB || 0;
}

// The one to name when the rail has room for a single model. Ties fall back to
// the id so the pick is stable frame to frame rather than depending on the order
// the server happened to list them in.
export function largestModel(ms: Model[]): Model | undefined {
  return ms.slice().sort((a, b) => modelWeightGB(b) - modelWeightGB(a) || a.id.localeCompare(b.id))[0];
}

// A capability is on when it is true, or a non-empty string naming a format
// (music_score: "abc", music_transcription: "abc").
function capOn(v: unknown): boolean {
  return v === true || (typeof v === "string" && v !== "");
}

export function matchesCapabilities(model: Model, required: string[], matchAny = false): boolean {
  if (!required.length) return true;
  if (!model.capabilities) return false;
  const caps = model.capabilities as Record<string, boolean>;
  if (matchAny) {
    return required.some((cap) => capOn(caps[cap]));
  }
  return required.every((cap) => capOn(caps[cap]));
}

export function groupModels(models: Model[], capabilities?: string[], matchAny = false): GroupedModels {
  const available = models.filter((m) => !m.unlisted);
  const local = available.filter((m) => !m.peerID);
  const peerModels = available.filter((m) => m.peerID);

  let localMatching: Model[] = [];
  let localRest: Model[] = [];

  if (capabilities && capabilities.length > 0) {
    for (const model of local) {
      if (matchesCapabilities(model, capabilities, matchAny)) {
        localMatching.push(model);
      } else {
        localRest.push(model);
      }
    }
  } else {
    localRest = local;
  }

  const peersByProvider = peerModels.reduce(
    (acc, model) => {
      const peerId = model.peerID || "unknown";
      if (!acc[peerId]) acc[peerId] = [];
      acc[peerId].push(model);
      return acc;
    },
    {} as Record<string, Model[]>
  );

  return { local: localRest, localMatching, peersByProvider };
}

// Which playground tab a model opens in, and what the row's button says. Both
// are keyed off modelCategory so the precedence rules live in ONE place: a video
// model also advertises image_generation, and a TRELLIS.2 one advertises
// image_to_image, so testing raw capability flags here (as the panels used to)
// labelled them "Generate"/"Chat" for the wrong tab. null = no interactive UI:
// embedders/rerankers are API-only, SAM segmenters are driven from the Images
// playground's select tool, and 3D has no playground surface yet.
const PLAYGROUND_TABS: Partial<Record<ModelCategory, { tab: string; label: string }>> = {
  llm: { tab: "chat", label: "Chat" },
  image: { tab: "images", label: "Generate" },
  video: { tab: "video", label: "Generate" },
  "3d": { tab: "3d", label: "Generate" },
  tts: { tab: "speech", label: "Speak" },
  music: { tab: "music", label: "Compose" },
  transcribe: { tab: "audio", label: "Transcribe" },
  decision: { tab: "decision", label: "Decide" },
};

export function playgroundTarget(m: Model): { tab: string; label: string } | null {
  if (m.capabilities?.reranker) return null;
  return PLAYGROUND_TABS[modelCategory(m)] ?? null;
}
