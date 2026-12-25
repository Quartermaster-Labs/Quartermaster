// Pictures and read-aloud in the chat. The tools the model can call and the
// composer's own modes both end up in the same server code
// (internal/server/turnsmedia.go); this side says which models are used and with
// which settings, because the per-model picture settings live here (imageGen.ts).
import type { CreatedFile, Model, ToolDef } from "./types";
import { modelCategory } from "./modelUtils";
import { aspectDims, DEFAULT_MAX_DIM, defaultsFor, settingsFor } from "../components/playground/imageGen";

export const SHAPES = [
  { id: "square", label: "Square", aspect: "1:1" },
  { id: "wide", label: "Wide", aspect: "3:2" },
  { id: "tall", label: "Tall", aspect: "2:3" },
] as const;
export type Shape = (typeof SHAPES)[number]["id"];

// Advertised only while a model for it is installed. Their bytes sit in the
// KV-stable prefix like every tool's: do not change the wording casually.
export const CREATE_PICTURE_TOOL: ToolDef = {
  type: "function",
  function: {
    name: "create_picture",
    description:
      "Make a picture and show it in the chat. Use it when the user asks for a picture, drawing, photo, logo, card or illustration, or asks to change a picture made earlier. Not for charts or diagrams. Write the prompt as one full description in English: subject, setting, style, light. If the user gives words to appear in the picture, put them in quotes, unchanged. The picture ends your reply, so say anything important before calling it.",
    parameters: {
      type: "object",
      properties: {
        prompt: { type: "string", description: "What the picture shows. For a change: what should be different." },
        shape: { type: "string", enum: SHAPES.map((s) => s.id), description: "Default square" },
        change_last: { type: "boolean", description: "true to change the newest picture in this chat instead of making a new one" },
      },
      required: ["prompt"],
    },
  },
};

export const READ_ALOUD_TOOL: ToolDef = {
  type: "function",
  function: {
    name: "read_aloud",
    description:
      "Speak text and put the recording in the chat. Use it only when the user asks to hear something. Pass exactly the words to be spoken, as plain text without markdown. The recording ends your reply.",
    parameters: {
      type: "object",
      properties: { text: { type: "string", description: "The words to speak" } },
      required: ["text"],
    },
  },
};

/** What a composer mode asked for; kept on the user's message so it can be run again. */
export interface Make {
  kind: "picture" | "speech";
  model: string;
  shape?: Shape;
  /** The picture to change: a media ref or a data: URL. */
  from?: string;
  voice?: string;
}

// Known by name only: nothing in the catalog says a model cannot draw from words.
const NEEDS_PICTURE = /(^|[-_.])(edit|kontext|fill)([-_.]|$)/i;

/** Models that can draw from words alone. An edit-only model needs a picture first. */
export function pictureModels(models: readonly Model[]): Model[] {
  return models.filter((m) => modelCategory(m) === "image" && !NEEDS_PICTURE.test(m.id));
}

/** The picked model if it is still there, else the first. */
export function pickModel(list: readonly Model[], ...wanted: string[]): Model | undefined {
  for (const id of wanted) {
    const m = id && list.find((x) => x.id === id);
    if (m) return m;
  }
  return list[0];
}

export function modelName(m: Model | undefined): string {
  return m?.name || m?.id || "";
}

/** turnStart.picture for a model. */
export function pictureSetup(m: Model, last?: string) {
  const s = settingsFor(m.id, m.genDefaults);
  const [w, h] = (s.size ?? "").split("x").map(Number);
  const maxDim = defaultsFor(m.id)?.maxDim ?? DEFAULT_MAX_DIM;
  const long = Math.min(Math.max(w || 0, h || 0) || 1024, maxDim);
  return {
    model: m.id,
    name: modelName(m),
    body: {
      steps: s.steps,
      cfg_scale: s.cfg,
      seed: -1,
      ...(s.negative ? { negative_prompt: s.negative } : {}),
      ...(s.sampler ? { sampler_name: s.sampler } : {}),
      ...(s.scheduler ? { scheduler: s.scheduler } : {}),
    },
    sizes: Object.fromEntries(SHAPES.map((x) => [x.id, aspectDims(x.aspect, long)])) as Record<Shape, [number, number]>,
    refs: m.capabilities?.image_to_image === true,
    denoise: s.denoise,
    maxDim,
    ...(last ? { last } : {}),
  };
}

/** turnStart.direct for a composer mode. */
export function directCall(make: Make, text: string) {
  return make.kind === "speech"
    ? { tool: "read_aloud", args: { text } }
    : { tool: "create_picture", args: { prompt: text, shape: make.shape ?? "square", change_last: !!make.from } };
}

/** The newest picture in a chat: made by it, or attached by the user. */
export function lastPicture(messages: readonly { searches?: { kind?: string; file?: CreatedFile }[]; content: unknown }[]): string | undefined {
  for (let i = messages.length - 1; i >= 0; i--) {
    const made = messages[i].searches?.filter((s) => s.kind === "picture" && s.file).at(-1)?.file?.url;
    if (made) return made;
    const c = messages[i].content;
    if (Array.isArray(c)) {
      const img = c.filter((p) => p?.type === "image_url").at(-1)?.image_url?.url;
      if (img) return img;
    }
  }
  return undefined;
}

/** "af_heart" -> "Heart". Kokoro names its speakers language, gender, name. */
export function voiceName(v: string | undefined): string {
  if (!v) return "Default voice";
  const s = v.replace(/^[a-z]{2}_/, "").replace(/[_-]+/g, " ").trim() || v;
  return s[0].toUpperCase() + s.slice(1);
}

/** Seconds as words, coarse on purpose: the estimate is. */
export function aboutLeft(s: number): string {
  if (s <= 0) return "";
  if (s < 8) return "a few seconds left";
  if (s < 55) return `about ${Math.round(s / 5) * 5} seconds left`;
  const m = Math.max(1, Math.round(s / 60));
  return `about ${m} minute${m === 1 ? "" : "s"} left`;
}

