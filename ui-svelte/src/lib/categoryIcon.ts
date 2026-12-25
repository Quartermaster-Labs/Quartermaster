import { AudioLines, Box, Film, Image, Layers, MessageSquare, Mic, Music, ScanLine, Split } from "lucide-svelte";
import type { ModelCategory } from "./modelUtils";
import { shortReqPath } from "./activityFormat";

export const CATEGORY_ICON = {
  llm: MessageSquare,
  image: Image,
  video: Film,
  "3d": Box,
  segment: ScanLine,
  music: Music,
  tts: AudioLines,
  transcribe: Mic,
  embed: Layers,
  decision: Split,
} satisfies Record<ModelCategory, unknown>;

/**
 * What a request was for. The endpoint says it better than the model's category:
 * a chat model can answer an embeddings call, and a peer's model is not in our list.
 */
export function requestKind(path: string): { label: string; cat: ModelCategory } {
  const p = shortReqPath(path);
  if (p.includes("video")) return { label: "Video", cat: "video" };
  if (p.includes("images/upscale")) return { label: "Upscale", cat: "image" };
  if (p.includes("images") || p.startsWith("sdapi")) return { label: "Picture", cat: "image" };
  if (p.includes("transcriptions")) return { label: "Transcript", cat: "transcribe" };
  if (p.includes("music") || p.includes("separations")) return { label: "Music", cat: "music" };
  if (p.includes("audio") || p.includes("speech")) return { label: "Speech", cat: "tts" };
  if (p.includes("embeddings")) return { label: "Embedding", cat: "embed" };
  if (p.includes("rerank")) return { label: "Ranking", cat: "embed" };
  if (p.includes("systemone")) return { label: "Decision", cat: "decision" };
  if (p.includes("segment")) return { label: "Cut-out", cat: "segment" };
  if (p.includes("3d")) return { label: "3D model", cat: "3d" };
  if (p.startsWith("chat") || p.startsWith("messages") || p.startsWith("responses")) return { label: "Chat", cat: "llm" };
  if (p.startsWith("completions") || p.startsWith("infill")) return { label: "Text", cat: "llm" };
  return { label: p.split("/")[0] || "Request", cat: "llm" };
}
