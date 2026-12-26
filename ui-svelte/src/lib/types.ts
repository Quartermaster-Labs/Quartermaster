export type ConnectionState = "connected" | "connecting" | "disconnected";

export type ModelStatus = "ready" | "starting" | "stopping" | "stopped" | "shutdown" | "unknown";

export interface ModelCapabilities {
  vision?: boolean;
  audio_transcriptions?: boolean;
  audio_speech?: boolean;
  image_generation?: boolean;
  image_to_image?: boolean;
  // Image in, 3D mesh out (TRELLIS.2 on the /v1/3d/generations route).
  image_to_3d?: boolean;
  // Text in, video out (sd-server's ASYNC job API, not /sdapi txt2img). Its own
  // flag rather than a variant of image_generation because the ROUTE differs: a
  // client that treated it as an image model would block for minutes on a POST
  // that only ever returns a job id.
  video_generation?: boolean;
  // The video also carries a soundtrack (the DiT denoises an audio latent too).
  video_audio?: boolean;
  function_calling?: boolean;
  reranker?: boolean;
  embeddings?: boolean;
  segmentation?: boolean;
  // audio.cpp music generator (POST /v1/music/generations: ACE-Step, MiniMax).
  music_generation?: boolean;
  // Accepts repaint / complete / cover edits on POST /v1/music/edits (ACE-Step).
  music_edit?: boolean;
  // Notation of the written score the model can be conditioned on ("abc"); absent = none.
  music_score?: string;
  // Stem separator (POST /v1/audio/separations: HTDemucs).
  audio_separation?: boolean;
  // Score notation a transcriber writes ("abc" for SheetSage2).
  music_transcription?: string;
  // llama.cpp decision model served by POST /v1/systemone (TypeSafe System One).
  // Answers questions about a state with probabilities instead of chatting.
  decisions?: boolean;
  // Which decision family the model is ("kev", "laya", "openjev", "lfm2-d1-omni").
  decision_type?: string;
  // The llama.cpp build this decision model launches with predates
  // /v1/systemone (dashboard catalog only). See lib/decisionBackend.ts.
  decision_backend_outdated?: boolean;
  // Speech model that can REGISTER a new voice from a reference clip
  // (qwentts.cpp). Not implied by audio_speech: TTS.cpp/Kokoro synthesizes from a
  // fixed voice pack and has no clone route.
  voice_clone?: boolean;
  // The voice list can be read WITHOUT loading the model, because quartermaster
  // serves it off disk (audio.cpp: a voice is a wav in --voice-dir). Every other
  // engine keeps the list inside the process, so fetching it there costs a full
  // model load and the playground must wait until one is already running.
  voice_list_offline?: boolean;
  // Effort levels this model's chat template validates, e.g. ["xhigh","medium",
  // "low"]. Absent = the template has no reasoning_effort ladder, so the
  // composer offers a plain on/off instead of levels. Sending anything off this
  // list is what the template's raise-on-unknown guard 500s on.
  reasoning_effort?: string[];
}

// PromptEnhancerInfo is the rewrite model an image model delegates its prompt
// to, resolved server-side from `promptEnhancer: <id>` + the settings-wide
// promptEnhancers table. Present only when the id resolves, so the UI can treat
// "field present" as "the Enhance button is usable" without a second lookup.
export interface AlphaPrompt {
  prefix: string;
  suffix: string;
}

export interface PromptEnhancerInfo {
  // Catalog model id to send the rewrite request to. A normal chat model as far
  // as the router is concerned, so it swaps and evicts like any other.
  model: string;
  // Display label, falls back to the model id server-side.
  name: string;
  // The fixed instruction, configured once in Settings. Sent as the system
  // message on every rewrite; empty means the model was trained to need none.
  systemPrompt: string;
  // The enhancer reads the reference image(s) too, not just the text. Off for a
  // text-to-image rewriter, on for an edit rewriter like Qwen's PE-I2I.
  vision: boolean;
}

export interface ModelGenDefaults {
  steps?: number;
  cfg?: number;
  sampler?: string;
  width?: number;
  height?: number;
}

export interface Model {
  id: string;
  state: ModelStatus;
  name: string;
  description: string;
  unlisted: boolean;
  peerID: string;
  // The connected machine it is on, in the playground's list only (lib/farModels.ts).
  machine?: { id: string; name: string };
  capabilities?: ModelCapabilities;
  // Image-generation defaults read off this model's own launch line
  // (--steps/--cfg-scale/--sampling-method/--width/--height). Absent for
  // non-image models, and per-field absent when the flag was not emitted.
  genDefaults?: ModelGenDefaults;
  // Prompt-rewrite model this image model opts into. Absent => no enhancer
  // configured, or the configured id no longer names a model.
  promptEnhancer?: PromptEnhancerInfo;
  // The img2img half of the pair, used instead of promptEnhancer when the
  // request carries a reference image. Absent => promptEnhancer covers both.
  promptEnhancerEdit?: PromptEnhancerInfo;
  // Model-card wording that asks this image model for a transparent background.
  // Absent => no such mode. Server-owned (internal/server/imagealpha.go), the
  // same table that expands `transparent: true` for API callers.
  alphaPrompt?: AlphaPrompt;
  // Gguf path shared by a model's variants (ctx tiers, game, judge). Rows with
  // the same family are collapsed into one group. Empty => ungrouped.
  family?: string;
  // Swap group the model belongs to, and the listen addresses (ports) that
  // expose that group's catalog. The Models page sections by these.
  group?: string;
  listeners?: string[];
  // Configured context size (-c), 0 when the backend takes no such flag.
  ctx?: number;
  // Weight type parsed from the gguf FILENAME ("Q4_K_M") and the file's on-disk
  // size in GiB. The Models table groups a model's quants by these.
  quant?: string;
  sizeGB?: number;
  // The same weight type read off the gguf's TENSORS ("Q4_K", "IQ4_XS mix"),
  // sent only when the filename named none. Display only — never a grouping key:
  // two unrelated builds can compute the same label without being the same
  // download, which is exactly what `quant` is asserted to mean.
  quantLabel?: string;
  // What the gguf says it IS, keyed for grouping: models sharing modelKey are
  // one model (one row, a pill per quant), rows sharing familyKey are finetunes
  // of one base. Server-derived from the gguf header where it carries an
  // identity and from the id otherwise — do not re-derive either from the id
  // here, that guessing game is what made one model show up as several rows.
  modelKey?: string;
  familyKey?: string;
  // Autogen sizer's predicted footprint. estRamGB is non-zero only when part of
  // the weights is served from system memory (partial offload).
  estVramGB?: number;
  estRamGB?: number;
  // Actual argv the process spawned with, set only while running. Differs from
  // the config command after a live settings edit (new args apply on next load)
  // or a spawn-time offload rewrite — so the UI shows what's REALLY loaded.
  runningCmd?: string;
  // MB of the running process that Windows placed in system memory instead of
  // VRAM at load (server vramdemotion.go). Absent = none detected. A reload is
  // placed with that much less VRAM, so it lands resident.
  demotedMB?: number;
  // That demotion was a pinned placement with a chosen context, launched over
  // the card as written: a reload spills the same way, so no Reload is offered.
  demotedFixed?: boolean;
  // Why its last load did not work, or why it quit while running. Gone once it
  // starts again; never sent to a playground caller.
  failure?: ModelFailure;
}

export interface ModelFailure {
  /** The backend's own words; empty when it left none. */
  reason: string;
  /** Unix ms, which tells one failure from the next. */
  at: number;
  /** It had loaded and was running when it quit. */
  crashed?: boolean;
}

export interface TokenMetrics {
  cache_tokens: number;
  input_tokens: number;
  output_tokens: number;
  prompt_per_second: number;
  tokens_per_second: number;
  prompt_ms: number;
  time_to_first_ms: number;
}

export interface ActivityLogEntry {
  id: number;
  timestamp: string;
  model: string;
  req_path: string;
  resp_content_type: string;
  resp_status_code: number;
  tokens: TokenMetrics;
  duration_ms: number;
  has_capture: boolean;
  metadata?: Record<string, string>;
}

export interface ReqRespCapture {
  id: number;
  req_path: string;
  req_headers: Record<string, string>;
  req_body: string; // base64 encoded bytes
  resp_headers: Record<string, string>;
  resp_body: string; // base64 encoded bytes
  // Image routes store downscaled copies of the result instead of the body.
  resp_thumbs?: { mime: string; data: string }[]; // data is base64
}

export interface LogData {
  source: "upstream" | "proxy";
  data: string;
}

export interface InFlightStats {
  total: number;
}

// One request's live state. Every model-dispatched request gets a start event,
// throttled progress while it streams, and a final event with done set, all
// under one request_id, so the dashboard can draw a lane per parallel request.
export interface LiveTokens {
  model: string;
  request_id: number;
  done: boolean;
  output_tokens: number;
  elapsed_ms: number;
  // Measured time-to-first-token (ms); -1 until the first token lands.
  first_token_ms: number;
  // llama-server's latest per-batch prompt_progress frame; prompt_total 0 = none
  // seen. processed includes the cache-reused tokens and prompt_ms runs from the
  // task's start, so the live prefill rate is (processed - cache) / ms.
  prompt_total: number;
  prompt_cache: number;
  prompt_processed: number;
  prompt_ms: number;
}

// BackendMetrics is one running llama-server's live state, scraped from its own
// /metrics + /props endpoints (server/backendmetrics.go). Keyed by model id.
export interface BackendMetrics {
  model: string;
  timestamp: string;
  ok: boolean;
  kv_cache_usage_ratio: number;
  kv_cache_tokens: number;
  requests_processing: number;
  requests_deferred: number;
  prompt_tokens_total: number;
  tokens_predicted_total: number;
  n_decode_total: number;
  prompt_seconds_total: number;
  predicted_seconds_total: number;
  n_ctx: number;
  total_slots: number;
  // Live per-request snapshot (from /slots + /metrics gauges): current prompt
  // size and rolling prompt/gen throughput, surfaced while still streaming.
  prompt_tokens: number;
  prompt_tokens_seconds: number;
  predicted_tokens_seconds: number;
}

export interface NetIOStat {
  name: string;
  bytes_recv: number;
  bytes_sent: number;
}

export interface SysStat {
  timestamp: string;
  cpu_util_per_core: number[];
  mem_total_mb: number;
  mem_used_mb: number;
  mem_free_mb: number;
  swap_total_mb: number;
  swap_used_mb: number;
  load_avg_1: number;
  load_avg_5: number;
  load_avg_15: number;
  net_io: NetIOStat[];
}

export interface GpuStat {
  timestamp: string;
  id: number;
  name: string;
  uuid: string;
  temp_c: number;
  vram_temp_c: number;
  gpu_util_pct: number;
  mem_util_pct: number;
  mem_used_mb: number;
  mem_total_mb: number;
  fan_speed_pct: number;
  power_draw_w: number;
}

export interface ForeignGpuProc {
  pid: number;
  name: string;
  mem_mb: number;
}

// VRAM pooled across every adapter the router will load on, computed server-side.
// gpu_stats is a flat per-device history, so its newest entry is one card; on a
// multi-GPU box the gauge has to use this instead (issue #4).
export interface PooledVram {
  used_mb: number;
  total_mb: number;
  devices: number;
}

export interface PerformanceResponse {
  sys_stats: SysStat[];
  gpu_stats: GpuStat[];
  // Null when there is no GPU telemetry; absent from a server too old to send it,
  // in which case the gauge falls back to the newest single device.
  gpu_pooled?: PooledVram | null;
  // Current-snapshot tally of GPU memory held by llama-server/sd-server
  // processes we did not spawn (a stray llama.cpp). Always present.
  foreign?: { mb: number; procs?: ForeignGpuProc[] };
  // Idle system-VRAM floor (MiB) sampled server-side (min used while no model
  // running). 0 = not observed yet. Preferred over the browser-only baseline.
  system_mb?: number;
  // The OOM guard's live view: foreign_mb is VRAM held by everything that is NOT
  // one of our children, measured per-process on EVERY sample (unlike system_mb,
  // which freezes for as long as a model is resident). null/absent = no
  // trustworthy per-process attribution, or a server too old to send it.
  guard?: {
    foreign_mb: number;
    floor_mb: number;
    total_mb: number;
    ceiling_gb?: number;
  } | null;
}

export interface APIEventEnvelope {
  type: "modelStatus" | "logData" | "metrics" | "inflight" | "liveTokens" | "backendMetrics" | "perfsys" | "perfgpu";
  data: string;
}

export interface HistogramData {
  bins: number[];
  min: number;
  max: number;
  binSize: number;
  p99: number;
  p95: number;
  p50: number;
}

export interface VersionInfo {
  // This machine's name; absent for a browser that may not see the dashboard.
  host?: string;
  build_date: string;
  commit: string;
  version: string;
  // Present only on release builds (semver version) on a platform we publish a
  // binary for. Dev builds never check, so these stay undefined.
  update_available?: boolean;
  latest_version?: string;
  release_url?: string;
  // Non-empty when a self-update cannot work here (container, read-only install
  // dir). A reason to show, not an error: the user can still update by hand.
  update_blocked?: string;
  // "auto" (we relaunch ourselves) or "manual" (supervised — the operator does).
  update_restart?: string;
  update_phase?: UpdatePhase;
}

export type UpdatePhase =
  | "idle"
  | "downloading"
  | "verifying"
  | "staging"
  | "ready"
  | "error";

// GET /api/update/status — check + apply progress. Polled while an update runs;
// the apply itself lives on the server's lifetime, so closing the tab does not
// abort it and reopening picks the progress back up.
export interface UpdateStatus {
  current: string;
  latest: string;
  available: boolean;
  release_url: string;
  blocked?: string;
  restart: string;
  phase: UpdatePhase;
  done: number;
  total: number;
  error?: string;
  // False on a dev build, or a platform we publish no binary for. Without it,
  // "checked, you are current" and "this build never checks" look identical.
  enabled?: boolean;
  // RFC3339 stamp of the last successful poll; absent if none has landed yet.
  checked_at?: string;
}

// A managed API key. `models` empty => the key may reach every model (full
// access); otherwise it is scoped to that subset. `key` is the secret.
export interface ApiKey {
  name: string;
  key: string;
  models: string[];
  builtin?: boolean; // auto-managed Playground key; hidden from the key list
}

export type ScreenWidth = "xs" | "sm" | "md" | "lg" | "xl" | "2xl";

export type TextContentPart = {
  type: "text";
  text: string;
};

export type ImageContentPart = {
  type: "image_url";
  image_url: { url: string };
};

export type ContentPart = TextContentPart | ImageContentPart;

export interface ToolCall {
  id: string;
  type: "function";
  function: { name: string; arguments: string };
}

export interface ToolDef {
  type: "function";
  function: { name: string; description: string; parameters: object };
}

export interface ChatMessage {
  role: "user" | "assistant" | "system" | "tool";
  content: string | ContentPart[];
  reasoning_content?: string;
  // Model that produced this assistant turn, stamped at send time and shown above
  // the bubble — a thread can switch models mid-conversation, so "which model said
  // this" is not answerable from the composer's current selection.
  model?: string;
  reasoningTimeMs?: number;
  // Wall time of each inline <think> span in the content, in span order (the
  // server splices reasoning that arrives after the answer starts into the
  // content — see turns.go). Zipped onto the think boxes the UI tokenizes out.
  thinkMs?: number[];
  // One-line gists of the reasoning, from the CPU title model (server-side, one
  // per box as that box closes — see internal/server/titlegen.go). A blank entry
  // is a box the model hasn't titled yet, not a box with no title.
  // reasoningTitle covers the
  // reasoning_content field; thinkTitles is one per inline <think> span, same
  // order as thinkMs. Absent = the UI falls back to its local thinkSummary().
  reasoningTitle?: string;
  thinkTitles?: string[];
  // Total wall time of the assistant turn (ms), shown in the message footer.
  genTimeMs?: number;
  // The connected machine that answered. Absent for this one.
  machine?: string;
  tool_calls?: ToolCall[];
  tool_call_id?: string;
  // Web searches run during this assistant turn, folded into the one bubble and
  // shown as collapsible sections (like reasoning). Display-only; the raw tool
  // plumbing sent to the model is reconstructed separately and not stored here.
  // `at` is the assistant content offset where this search ran, so the UI can
  // render the block inline between the surrounding text (legacy items lack it
  // and fall back to the top of the bubble). `duringReasoning` marks a search the
  // model ran mid-think (field-based reasoning_content); `reasoningAt` is its
  // offset into reasoning_content, so the UI nests it inside the reasoning box
  // instead of dropping it below.
  searches?: { query: string; results: string; kind?: "web" | "wiki" | "quartermaster" | "memory" | "youtube" | "youtube-search" | "youtube-comments" | "page" | "currency" | "time" | "calc" | "units" | "weather" | "feed" | "file" | "picture" | "speech"; at?: number; reasoningAt?: number; duringReasoning?: boolean; sources?: { title: string; url: string }[]; file?: CreatedFile }[];
  // Inline-citation registry for this turn: the bracketed source numbers the
  // model was fed (and cites with, e.g. "[3]") mapped to their title + URL, so
  // the renderer can turn "[3]" in the answer into a clickable chip. A wiki
  // citation carries `wikiId` (article id) instead of a `url` — its chip opens
  // the in-app Help modal to that article rather than a browser tab.
  citations?: { n: number; title: string; url: string; wikiId?: string }[];
  // Rewrite mode. On a user message: the "how to help" instruction (content is the
  // prose to rewrite). On the assistant reply: the original text it was asked to
  // rewrite, so the bubble can render a side-by-side diff against its output.
  rewriteInstruction?: string;
  rewriteOriginal?: string;
  // On a user message sent in a composer mode (Picture, Read aloud): what was
  // asked for, so the turn runs without a chat model and can be run again.
  make?: import("./makeTools").Make;
  // A pending/resolved quartermaster config change the model proposed this turn.
  // Live-only (streamed via the turn SSE, not persisted): while status is
  // "pending" the bubble shows a before/after diff with Accept/Deny; once
  // resolved it shows the outcome, then drops on the post-turn server sync.
  approval?: QmApproval;
  // Oversize-message digest (internal/server/turnsdigest.go). Set by the server
  // on a user message too long for the model's context window: what the model
  // was actually sent in its place (notes on each part plus the verbatim
  // ending). Every later request sends this instead of `content`, byte for byte
  // so the KV prefix holds, through forModel(). Cleared when the message is edited.
  digest?: string;
  digestInfo?: { parts: number; tokens: number; task?: string };
  // On a user message: "the date is now ..." when this turn ran on a later
  // calendar day than the chat's frozen date line (chatHelpers dateChangeNote).
  // Stored with the message so every later request sends the same bytes, and
  // put in front of the text by forModel(); never shown in the bubble.
  dateNote?: string;
}

/**
 * The message as the model should see it: a digested message's notes in place
 * of its original text, with any images kept after them (the shape the server
 * built, turnsdigest.go joinContent), and a date-change note in front. The
 * display copy is left untouched; the digest and note fields are not sent.
 */
export function forModel(m: ChatMessage): ChatMessage {
  if (m.make) {
    // It never went to a chat model. The words are enough: a start picture would
    // be refused by a model that cannot read one.
    const { make: _make, ...rest } = m;
    return { ...rest, content: getTextContent(m.content) };
  }
  const { digest, digestInfo: _info, dateNote, ...rest } = m;
  if (typeof digest !== "string" && !dateNote) return m;
  let content = m.content;
  if (typeof digest === "string") {
    const media = typeof content === "string" ? [] : content.filter((p) => p.type !== "text");
    content = media.length ? [{ type: "text", text: digest }, ...media] : digest;
  }
  if (dateNote) {
    content = typeof content === "string" ? `${dateNote}

${content}` : [{ type: "text", text: dateNote }, ...content];
  }
  return { ...rest, content };
}

export interface QmApproval {
  id: string;
  target: string;
  diff: { key: string; before: unknown; after: unknown }[];
  status: "pending" | "applied" | "denied" | "timeout" | "error";
  detail?: string;
}

export function getTextContent(content: string | ContentPart[]): string {
  if (typeof content === "string") {
    return content;
  }
  const textParts = content.filter((part): part is TextContentPart => part.type === "text");
  return textParts.map((part) => part.text).join("\n");
}

export function getImageUrls(content: string | ContentPart[]): string[] {
  if (typeof content === "string") {
    return [];
  }
  return content
    .filter((part): part is ImageContentPart => part.type === "image_url")
    .map((part) => part.image_url.url);
}

export interface ChatCompletionRequest {
  model: string;
  messages: ChatMessage[];
  stream: boolean;
  temperature?: number;
  max_tokens?: number;
}

export interface ImageGenerationRequest {
  model: string;
  prompt: string;
  n?: number;
  size?: string;
}

export interface ImageGenerationResponse {
  created: number;
  data: Array<{
    url?: string;
    b64_json?: string;
  }>;
}

// SDAPI types (stable-diffusion.cpp)
export type ImageApiMode = "openai" | "sdapi";
// Generation mode in the Images playground. img2img needs a source image.
export type ImageGenMode = "txt2img" | "img2img";

export interface SdApiLora {
  name: string;
  path: string;
}

export interface SdApiLoraRef {
  path: string;
  multiplier: number;
}

export interface SdApiTxt2ImgRequest {
  model?: string;
  prompt: string;
  negative_prompt?: string;
  width?: number;
  height?: number;
  steps?: number;
  cfg_scale?: number;
  seed?: number;
  batch_size?: number;
  sampler_name?: string;
  scheduler?: string;
  lora?: SdApiLoraRef[];
  // Hires fix: generate, then run a second upscaled diffusion pass for sharper
  // detail at higher res. Only txt2img honors these — img2img ignores enable_hr
  // (verified against sd-server f440ad9). Upscalers: Latent, Lanczos, Nearest.
  // denoising_strength here is the second-pass strength.
  enable_hr?: boolean;
  hr_scale?: number;
  hr_upscaler?: string;
  hr_steps?: number;
  denoising_strength?: number;
  // Reference images (base64, no data-URI prefix) for Kontext-class models: the
  // model conditions on them while the prompt drives the edit — subject + style
  // refs for reference-driven / style-transfer generation. The /sdapi route reads
  // this array (→ gen_params.ref_images) on BOTH txt2img and img2img, verified
  // against stable-diffusion.cpp routes_sdapi.cpp. (The singular `ref_image` the
  // webui uses is ignored here — it's an array field named extra_images.)
  extra_images?: string[];
}

// img2img reuses every txt2img field plus a source image (base64, no data-URI
// prefix) and a denoise strength (0 = keep source, 1 = ignore it).
export interface SdApiImg2ImgRequest extends SdApiTxt2ImgRequest {
  init_images: string[];
  denoising_strength?: number;
  // Inpaint mask (base64, no data-URI prefix): white = regenerate, black = keep.
  // inpainting_mask_invert (0/1) flips that polarity. Both on the sdapi img2img
  // route (verified against sd-server f440ad9). Only sent when a mask is painted.
  mask?: string;
  inpainting_mask_invert?: number;
}

export interface SdApiResponse {
  images: string[];
  parameters: Record<string, unknown>;
  info: string;
}

// A saved style: the params that keep a batch of placeholders visually
// consistent. Stored in localStorage (no backend). size is "WxH".
export interface ImageStylePreset {
  name: string;
  suffix: string;
  negativePrompt: string;
  steps: number;
  cfgScale: number;
  sampler: string;
  scheduler: string;
  size: string;
  loras: SdApiLoraRef[];
}

export interface AudioTranscriptionRequest {
  file: File;
  model: string;
}

export interface AudioTranscriptionResponse {
  text: string;
}

export interface SpeechGenerationRequest {
  model: string;
  input: string;
  voice: string;
  // qwentts tts-server defaults to "pcm" (raw headerless s16le) which browsers
  // can't decode; ask for "wav" so the returned blob is a playable RIFF file.
  response_format?: "wav" | "pcm";
  // voice_design style description → tts-server ABI `instruct`.
  instructions?: string;
}

/** A file the assistant created with create_file (turnFile in internal/server/turnsfiles.go). */
export interface CreatedFile {
  name: string;
  url: string; // /api/media/<kind>/<hash>.<ext>
  format: "md" | "html" | "pdf" | "txt" | "csv" | "json" | "png" | "jpg" | "webp" | "wav";
  mime: string;
  size: number;
  // Pictures and sounds (internal/server/turnsmedia.go).
  width?: number;
  height?: number;
  shape?: string;
  model?: string;
  voice?: string;
  seconds?: number;
}
