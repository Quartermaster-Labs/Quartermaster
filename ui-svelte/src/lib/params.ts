// What every launch setting is called, which flag it writes, and what it does.
//
// Names follow the engine (llama.cpp, sd.cpp, Strata), so what a page calls a
// setting is what its documentation, its log and other people call it. What it
// means goes in the tooltip, never into a friendlier name.
import type { ModelVariant } from "../stores/api";
import type { TipText } from "./tooltip";

export interface Param {
  name: string;
  /** As typed on a command line. Absent = Quartermaster's own, no engine flag. */
  flag?: string;
  help: string;
  /** What an unset one does. */
  unset?: string;
  /** Knob names in the generator's flag table: a custom launch argument that sets one owns the control. */
  knobs?: string | string[];
  /** The fields of a variant this row edits. */
  keys?: readonly (keyof ModelVariant)[];
}

const p = <K extends string>(t: Record<K, Param>): Record<K, Param> => t;

/** llama-server. */
export const LLAMA = p({
  ctx: {
    name: "Context size", flag: "-c, --ctx-size", knobs: "ctx", keys: ["ctx"],
    help: "Tokens one conversation can hold, prompt and answer together. The KV cache grows in step with it. With several parallel slots, each slot gets this much.",
    unset: "the largest that fits the target VRAM",
  },
  rope: {
    name: "RoPE extension", flag: "--rope-scaling yarn", knobs: "ropeScaling",
    help: "Lets the context go past the trained length, up to 4x. The scale factor follows from the context you pick. Recall gets worse the further past it you go.",
  },
  ngl: {
    name: "GPU layers", flag: "-ngl, --n-gpu-layers", knobs: ["ngl", "nCpuMoe"], keys: ["cpuOffload"],
    help: "Layers kept in VRAM. The rest runs on the CPU out of RAM, which is much slower.",
    unset: "as many as fit the target VRAM",
  },
  ncmoe: {
    name: "CPU MoE layers", flag: "-ncmoe, --n-cpu-moe", knobs: ["ngl", "nCpuMoe"], keys: ["cpuOffload"],
    help: "Layers whose expert weights stay in RAM while the rest of the layer stays on the GPU. More of them frees VRAM for context and slows generation.",
    unset: "as few as fit the target VRAM",
  },
  vram: {
    name: "Target VRAM", keys: ["vramTargetGB"],
    help: "The VRAM budget this is sized against. Quartermaster picks the context and the offload to stay under it. Lower it to leave room for another program, a game for example.",
    unset: "the global target in Settings",
  },
  kv: {
    name: "KV cache", flag: "-ctk, -ctv", knobs: ["kvK", "kvV"], keys: ["kvK", "kvV"],
    help: "Data type of the KV cache. q8_0 is about half the size of f16, q4_0 about a quarter. Low types cost recall in a long context well before a short test shows it. A quantized cache needs flash attention. Keep K and V the same.",
    unset: "f16, or q8_0 when f16 cannot reach the minimum context",
  },
  kvo: {
    name: "KV offload", flag: "-kvo, -nkvo", knobs: "kvInRam", keys: ["kvInRam"],
    help: "On keeps the KV cache in VRAM. Off keeps it in RAM: frees VRAM, and slows both prompt processing and generation.",
    unset: "on",
  },
  parallel: {
    name: "Parallel slots", flag: "-np, --parallel", knobs: "parallel", keys: ["parallel"],
    help: "Requests served at once, each slot holding its own conversation. The context size is per slot, so N slots reserve N times that KV cache. With an automatic context, more slots shrink it; with a fixed one they can push the model past the card.",
    unset: "1. The most allowed is set in Settings",
  },
  ckpt: {
    name: "Context checkpoints", flag: "-ctxcp, --ctx-checkpoints", knobs: "ctxCheckpoints", keys: ["ctxCheckpoints"],
    help: "Snapshots kept per slot, so a prompt that goes back to an earlier point is restored instead of processed again. Matters most for hybrid and sliding-window models, whose cache cannot simply be cut back. 0 turns them off and reserves no memory for them.",
    unset: "what the sizer picks (llama.cpp's own default is 32)",
  },
  slotSave: {
    name: "Slot cache on disk", flag: "--slot-save-path", knobs: "slotSavePath", keys: ["slotCache"],
    help: "Saves each conversation's KV cache to a file, so a long chat that lost its slot is restored instead of processed again. The folder, size limits and an off switch for every model are in Settings, KV cache.",
    unset: "off",
  },
  preamble: {
    name: "Preamble cache",
    help: "Also saves the system prompt and tools that all chats of one app share, and starts new chats from that file. Hundreds of MB each, the newest 3 per model are kept, outside the disk limit. Skipped on hybrid and recurrent models.",
    unset: "on, when the slot cache is",
  },
  spec: {
    name: "Speculative decoding", flag: "--spec-type", knobs: "spec", keys: ["spec"],
    help: "Drafts tokens ahead and has the model check them in one pass, so it changes the speed and not the answer.\ndraft-mtp: the model's own MTP layers.\ndraft-dflash: a separate drafter file.\nngram-mod, ngram-map-k4v: text that repeats in the context, no drafter needed.\nThe two draft types cannot be combined. None picked = off.",
    unset: "draft-mtp when the model has MTP layers, plus an n-gram type",
  },
  nmax: {
    name: "Draft n-max", flag: "--spec-draft-n-max", knobs: "specDraftNMax", keys: ["specDraftNMax"],
    help: "The most tokens drafted per step. Deeper drafts pay off on predictable text such as code. Too deep, and the time goes into drafts that are thrown away.",
  },
  ngramSize: {
    name: "N-gram size", flag: "--spec-ngram-map-k4v-size-n, -size-m", knobs: ["specNgramSizeN", "specNgramSizeM"], keys: ["specNgramSizeN", "specNgramSizeM"],
    help: "N: how many tokens have to match earlier text. M: how many tokens are drafted from there.",
    unset: "12 and 48",
  },
  ngramHits: {
    name: "N-gram min hits", flag: "--spec-ngram-map-k4v-min-hits", knobs: "specNgramMinHits", keys: ["specNgramMinHits"],
    help: "How often a match must have been seen before it is drafted from.",
    unset: "1",
  },
  specDefault: {
    name: "Spec default", flag: "--spec-default", knobs: "specDefault", keys: ["specDefault"],
    help: "Turns on llama-server's own default speculative setup.",
    unset: "off",
  },
  ub: {
    name: "Ubatch size", flag: "-ub (and -b)", knobs: "ub", keys: ["ub"],
    help: "Prompt tokens processed per step. Larger reads long prompts faster when part of the model runs on the CPU, does little when all of it is on the GPU, and makes the compute buffer bigger.",
    unset: "1024, or 512 from a 64k context up",
  },
  threads: {
    name: "Threads", flag: "-t, --threads", knobs: "threads", keys: ["threads"],
    help: "CPU threads used to generate. Matters for the layers that run on the CPU.",
    unset: "the global number in Settings",
  },
  fa: {
    name: "Flash attention", flag: "-fa, --flash-attn", knobs: "flashAttn", keys: ["flashAttn"],
    help: "Faster attention with a smaller compute buffer. A quantized KV cache does not work without it, so turn it off only with f16.",
    unset: "on",
  },
  reasoning: {
    name: "Reasoning", flag: "--reasoning, --reasoning-format", knobs: "reasoningFmt", keys: ["reasoningFmt"],
    help: "On lets the model think and returns the thinking apart from the answer (format auto). Off starts every answer without thinking (--reasoning off).",
    unset: "on",
  },
  preserve: {
    name: "Preserve reasoning", flag: "--reasoning-preserve", knobs: "reasoningPreserve", keys: ["preserveThinking"],
    help: "Keeps the thinking of earlier turns in the prompt instead of only the last one's. Helps long agent runs and uses more context. Needs a chat template that supports it, and an app that sends reasoning_content back.",
    unset: "on",
  },
  budget: {
    name: "Reasoning budget", flag: "--reasoning-budget", knobs: "reasoningBudget",
    help: "The most tokens it may think before it has to answer.",
    unset: "no limit",
  },
  sampling: {
    name: "Sampling", knobs: ["temp", "topK", "topP", "minP", "presencePenalty"], keys: ["temp", "topK", "topP", "minP", "presencePenalty"],
    help: "Used for requests that do not set their own. Most apps send temperature and top-p; top-k and min-p are not part of the OpenAI API, so for many apps this is the only place that sets them. 0 is a real value here: clear the box to unset it.",
    unset: "the grey value",
  },
  temp: { name: "temp", flag: "--temp", help: "Randomness. 0 always takes the likeliest token." },
  topK: { name: "top-k", flag: "--top-k", help: "Only the K likeliest tokens are considered. 0 = no limit." },
  topP: { name: "top-p", flag: "--top-p", help: "Only the likeliest tokens that together reach this probability are considered. 1 = no limit." },
  minP: { name: "min-p", flag: "--min-p", help: "Drops tokens less likely than this share of the likeliest one. 0 = off." },
  presence: { name: "presence", flag: "--presence-penalty", help: "Lowers every token that already appeared, once. 0 = off." },
  dry: {
    name: "DRY", flag: "--dry-multiplier, --dry-base, --dry-allowed-length",
    knobs: ["dryMultiplier", "dryBase", "dryAllowedLength"], keys: ["dry", "dryMultiplier", "dryBase", "dryAllowedLength"],
    help: "Penalizes repeating a sequence of tokens that already appeared. Stops loops, and can hurt code and tables, which repeat on purpose. With it on: multiplier 0.8, base 1.75, allowed length 3 unless set.",
    unset: "off",
  },
  backend: {
    name: "Backend",
    help: "The engine build that runs this model. Auto takes the default of the model's class (Settings, Backends). Another kind of engine changes which settings apply.",
  },
  device: {
    name: "Device", flag: "-dev, --device",
    help: "CPU runs with no GPU at all (--device none): every layer, the KV cache and the compute buffer are in RAM.",
    unset: "GPU",
  },
  swapGroup: {
    name: "Swap group",
    help: "Which models this one shares a budget with, and may unload to make room. A model in the CPU group is checked against the RAM budget and never unloads one on the GPU.",
    unset: "follows the device",
  },
  ts: {
    name: "Tensor split", flag: "-ts, --tensor-split", knobs: "tensorSplit", keys: ["tensorSplit"],
    help: "Each GPU's share of the model, as a list: 3,1 puts three quarters on the first.",
    unset: "by how much room each GPU has",
  },
  mmprojAt: {
    name: "mmproj offload", flag: "--mmproj-offload, --no-mmproj-offload, --mmproj-host-weights", knobs: "mmprojOffload", keys: ["mmproj"],
    help: "Where the vision projector lives. In RAM costs no VRAM, so the context and the offload stay what they were, and each image takes some seconds on the CPU. On the GPU images are read fastest, and every request pays for that VRAM, with or without an image. Hybrid keeps the weights in RAM and reads images on the GPU, nearly as fast for about 0.8 GB; only some llama.cpp builds have it. None: no image input.",
    unset: "RAM. The vision variant: GPU",
  },
  mmproj: {
    name: "mmproj file", flag: "-mm, --mmproj", knobs: "mmprojFile", keys: ["mmprojFile"],
    help: "The vision projector this model loads. A projector belongs to one vision tower: a wrong one loads without an error and the model then makes up what it sees. Setting one also creates the vision variant for a model that has none.",
    unset: "the one beside the model, or a family member's",
  },
  ple: {
    name: "N-gram table", flag: "--ple", knobs: "ngramFile", keys: ["ngramFile", "ngramIo"],
    help: "Qwen4's second file, a table of n-gram embeddings. From disk, rows are read as needed and it costs almost no RAM. In RAM the whole table is loaded (mmap goes off unless you set it). It is never in VRAM.",
    unset: "the one beside the model or in its ngram folder. None = no --ple",
  },
  lora: {
    name: "LoRA adapters", flag: "--lora, --lora-scaled",
    help: "Loaded with the model and active for every request. A bare file name is looked up in the LLM LoRA folder. No strength = 1.0. With 0 the adapter is loaded but has no effect until a request raises it with \"lora\":[{id,scale}].",
  },
  mmap: {
    name: "mmap", flag: "-lm, --load-mode mmap", knobs: "loadMode", keys: ["mmap"],
    help: "Maps the model file into memory instead of reading it in. Good for weights that stay on the CPU, no use for a model that is all in VRAM.",
    unset: "on when part of the weights is in RAM, else off",
  },
  mlock: {
    name: "mlock", flag: "--mlock", knobs: "loadMode", keys: ["mlock"],
    help: "Locks the model in RAM, so the system never moves it to the page file. Needs that much RAM free.",
    unset: "off",
  },
  port: {
    name: "Port", keys: ["listenPort"],
    help: "Also serves this model on a port of its own, beside the main address. An app pointed at that port sees only the models that name it, so it cannot pick or load another. Models can share a port. Memory and unloading work as before, whichever port a request came in on.",
    unset: "the main address only",
  },
  limit: {
    name: "Concurrency limit", keys: ["concurrencyLimit"],
    help: "Requests passed on to the engine at once. The rest wait in Quartermaster's queue. Below the number of parallel slots, some slots stay empty.",
    unset: "10, or the number of parallel slots when that is higher",
  },
  strip: {
    name: "Strip params", flag: "filters.stripParams", keys: ["stripParams"],
    help: "Request fields removed before the engine sees them, separated by commas. For an app that always sends its own sampling: temperature, top_p, top_k.",
    unset: "none",
  },
  set: {
    name: "Set params", flag: "filters.setParams", keys: ["setParams"],
    help: "Request fields set on every request, whatever the app sends. One name: value per line, or a JSON object. A dot reaches inside a field: chat_template_kwargs.enable_thinking: false. Applied after Strip params.",
    unset: "none",
  },
  unlisted: {
    name: "Unlisted", keys: ["unlisted"],
    help: "Left out of /v1/models, so apps do not offer it. It still loads when asked for by its exact id.",
    unset: "listed",
  },
  skip: { name: "Skip", help: "Leaves this model out of the generated config, so it cannot be loaded at all.", unset: "off" },
  name: { name: "Display name", help: "What lists and apps show. The id does not change, so requests by id keep working. Variants take the name too.", unset: "the id" },
  suffix: { name: "Suffix", help: "Added to the model id: requests ask for <model id>-<suffix>." },

  // Advanced.
  tb: { name: "Threads batch", flag: "-tb, --threads-batch", knobs: "threadsBatch", keys: ["threadsBatch"], help: "CPU threads used to process the prompt.", unset: "same as Threads" },
  prio: { name: "Priority", flag: "--prio", knobs: "prio", keys: ["prio"], help: "Process and thread priority: 0 normal, 1 medium, 2 high, 3 realtime.", unset: "0" },
  cacheReuse: { name: "Cache reuse", flag: "--cache-reuse", knobs: "cacheReuse", keys: ["cacheReuse"], help: "The smallest chunk, in tokens, to reuse from the prompt cache by shifting the KV cache, when a prompt matches after a changed part.", unset: "0, off" },
  lv: { name: "Log verbosity", flag: "-lv, --log-verbosity", knobs: "logVerbosity", help: "0 generic output, 1 errors, 2 warnings, 3 info, 4 trace, 5 debug. Raise it to see the buffer sizes in the model's log while it loads.", unset: "3" },
  cram: { name: "Cache RAM (MiB)", flag: "-cram, --cache-ram", knobs: "cacheRam", keys: ["cacheRamMB"], help: "The most RAM the prompt cache may use, for conversations that lost their slot.", unset: "8192" },
  cms: { name: "Checkpoint min step", flag: "-cms, --checkpoint-min-step", knobs: "checkpointMinStep", keys: ["checkpointMinStep"], help: "The least tokens between two context checkpoints.", unset: "8192" },
  nmin: { name: "Draft n-min", flag: "--spec-draft-n-min", knobs: "specDraftNMin", keys: ["specDraftNMin"], help: "Drafts shorter than this are not used.", unset: "0" },
  sps: { name: "Slot prompt similarity", flag: "-sps, --slot-prompt-similarity", knobs: "slotPromptSimilarity", keys: ["slotPromptSimilarity"], help: "How much of a request's prompt has to match a slot's for it to take that slot, 0 to 1.", unset: "0.1" },
  mg: { name: "Main GPU", flag: "-mg, --main-gpu", knobs: "mainGpu", keys: ["mainGpu"], help: "The GPU used with split mode none, or for intermediate results with row. The layer split ignores it.", unset: "the one with the most room" },
  ctkd: { name: "Draft KV cache", flag: "-ctkd, -ctvd", knobs: ["kvKDraft", "kvVDraft"], keys: ["kvKDraft", "kvVDraft"], help: "Data type of the drafter's KV cache, a built-in MTP head included.", unset: "same as the model's" },
  kvSwa: { name: "SWA KV cache type", flag: "--cache-type-k-swa, -v-swa", knobs: "kvSwa", keys: ["kvSwa"], help: "KV cache type, K and V, of the sliding-window layers. Only for a model that has them, on a build that knows the flag.", unset: "same as the other layers" },
  idle: { name: "Cache idle slots", flag: "--cache-idle-slots", knobs: "cacheIdleSlots", keys: ["cacheIdleSlots"], help: "Saves idle slots to the prompt cache when a new request comes in. Needs cache RAM.", unset: "on" },
  shift: { name: "Context shift", flag: "--context-shift", knobs: "contextShift", keys: ["contextShift"], help: "When the context is full, drops the oldest part and goes on instead of stopping.", unset: "off" },
  ropeType: { name: "RoPE scaling", flag: "--rope-scaling", knobs: "ropeScaling", keys: ["ropeScaling"], help: "How the context is stretched past the trained length: none, linear or yarn.", unset: "from the model" },
  sm: { name: "Split mode", flag: "-sm, --split-mode", knobs: "splitMode", keys: ["splitMode"], help: "How the model is divided over several GPUs. none: one GPU only. layer: layers and KV cache are shared out. row: each weight is cut by rows. tensor: weights and KV cache, experimental.", unset: "layer" },
  ropeScale: { name: "RoPE scale", flag: "--rope-scale", knobs: "ropeScale", keys: ["ropeScale"], help: "Stretches the context by this factor.", unset: "from the model" },
  ropeBase: { name: "RoPE freq base", flag: "--rope-freq-base", knobs: "ropeFreqBase", keys: ["ropeFreqBase"], help: "Base frequency for NTK-aware scaling.", unset: "from the model" },
  yarnCtx: { name: "YaRN orig ctx", flag: "--yarn-orig-ctx", knobs: "yarnOrigCtx", keys: ["yarnOrigCtx"], help: "The context the model was trained with, as YaRN should see it.", unset: "from the model" },
  ot: { name: "Override tensor", flag: "-ot, --override-tensor", knobs: "overrideTensor", keys: ["overrideTensor"], help: "Puts the tensors whose name matches a pattern into a given buffer, exps=CPU for example. Overrides the placement above.", unset: "none" },
  template: { name: "Chat template file", flag: "--chat-template-file", knobs: "chatTemplateFile", keys: ["chatTemplateFile"], help: "A .jinja file used instead of the template inside the model, for a fixed one from the vendor.", unset: "the model's own" },
  dio: { name: "Direct I/O", flag: "-dio, --load-mode dio", knobs: "loadMode", keys: ["directIo"], help: "Reads the file past the system's file cache. Can make a first load faster.", unset: "off" },
  swaFull: { name: "SWA full", flag: "--swa-full", knobs: "swaFull", keys: ["swaFull"], help: "Keeps the KV cache of the sliding-window layers at full size, so an earlier point of a prompt can be reused. Costs memory.", unset: "off" },
  noOp: { name: "No op offload", flag: "--no-op-offload", knobs: "noOpOffload", keys: ["noOpOffload"], help: "Keeps operations on tensors in RAM on the CPU instead of sending them to the GPU.", unset: "off" },
  noRepack: { name: "No repack", flag: "-nr, --no-repack", knobs: "noRepack", keys: ["noRepack"], help: "Leaves CPU weights as they are in the file instead of rearranging them for speed while loading.", unset: "off" },

  // vLLM.
  gpuUtil: { name: "GPU memory utilization", flag: "--gpu-memory-utilization", help: "The share of each GPU vLLM may fill with weights, KV cache and activations. Setting it leaves the size of the KV cache to vLLM (needed before vLLM 0.11).", unset: "worked out from the target VRAM, with --kv-cache-memory-bytes" },
  tps: { name: "Tensor parallel size", flag: "--tensor-parallel-size", help: "GPUs the model is spread over.", unset: "1" },
  tokenizer: { name: "Tokenizer", flag: "--tokenizer", help: "The original model's tokenizer: a Hugging Face repo id or a folder. vLLM advises it over the one converted from the gguf, which is slow and unstable.", unset: "the one in the gguf" },
  toolParser: { name: "Tool-call parser", flag: "--tool-call-parser", help: "The model family's tool-call format. Without one vLLM refuses requests that bring tools. A wrong one gives no error and leaves the calls in the answer as text. none = no tool calling.", unset: "from the architecture, when it is known" },
});

/** Strata's `serve` and run config. */
export const STRATA = p({
  ctx: { name: "Context size", flag: "--max-context", keys: ["ctx"], help: "Tokens one conversation can hold. The KV cache for all of it is reserved up front, out of the expert cache.", unset: "the run config's own" },
  vram: { name: "Target VRAM", keys: ["vramTargetGB"], help: "The budget the engine fills. Quartermaster reserves everything beyond it when the engine starts, so the expert cache grows or shrinks to fit.", unset: "the global target in Settings" },
  parallel: { name: "Parallel slots", flag: "--batch", keys: ["parallel"], help: "Requests served at once. Each slot is a session of the full context size and takes its KV cache out of the expert cache. Batched slots do not draft with the MTP head, and a batched model leaves the slot cache on disk.", unset: "the run config's own" },
  kv: { name: "KV cache", flag: "--kv", keys: ["strataKv"], help: "Data type of the KV cache. A smaller one leaves more expert slots. On Qwen4 int8 also processed prompts about 10% faster than fp16.", unset: "the run config's own" },
  resident: { name: "KV resident window", flag: "--kv-resident", keys: ["strataKvResident"], help: "Keeps only a window of each attention layer's KV cache in VRAM and all of it in pinned RAM. The VRAM goes to expert slots. Pays off in a long context, does nothing at or below the window, costs some generation speed, and that RAM cannot be paged out.", unset: "the run config's own" },
  mtp: { name: "MTP head", flag: "--mtp", keys: ["strataMtp"], help: "The model's multi-token-prediction head drafts tokens ahead. Every draft is checked, so it changes the speed and not the answer. Off gives its weights and KV cache to expert slots.", unset: "on" },
  spec: { name: "Draft tokens", flag: "--spec", keys: ["strataSpec"], help: "Tokens drafted per step. Every draft is checked, so it changes the speed and not the answer.", unset: "3 with the MTP head, else the run config's own" },
  prefill: { name: "Prefill chunk", flag: "--prefill", keys: ["strataPrefill"], help: "Prompt tokens processed per step. auto:N lets the engine pick up to N. The scratch memory for it is borrowed from the expert cache while a prompt is processed." },
  ramKeep: { name: "RAM keep (GiB)", flag: "--ram-keep-gib", keys: ["strataRamKeepGiB"], help: "A full copy of the experts is kept in RAM only when this much stays free beside it. Otherwise the most used ones are copied and the rest is read from the model files." },
  ple: { name: "N-gram table", flag: "--ple-io", keys: ["ngramIo"], help: "Where the n-gram (PLE) table is read from. Disk uses no RAM and is a little slower per token. RAM loads all of it, which counts against the RAM budget and competes with the experts. It is never in VRAM.", unset: "RAM when it fits beside the experts, else disk" },
  vision: { name: "Vision reader", keys: ["mmproj"], help: "Where strata-vision reads an image. In RAM: no VRAM, a few seconds per image, up to 300 image tokens. On the GPU: a fraction of a second, up to 1024 image tokens, and about 1.5 GB less expert cache all the time. If the GPU reader cannot start, the model runs without images (see its log).", unset: "RAM" },
  slotSave: { name: "Slot cache on disk", flag: "slot_save_path", keys: ["slotCache"], help: "Saves a conversation when the model is unloaded or another chat takes its place, and restores it when it comes back. About 1.2 GB per 63k tokens. The folder, size limits and an off switch for every model are in Settings, KV cache.", unset: "off" },
});

/** sd-server. */
export const SD = p({
  vae: { name: "VAE", flag: "--vae", knobs: "vaePath", help: "The VAE file, which turns the result into pixels. Needed when the model file holds only the diffusion model." },
  llm: { name: "LLM text encoder", flag: "--llm", knobs: "textEncoderPath", help: "The text encoder of the Z-Image, Lumina and Qwen-Image families, a Qwen3 gguf for example. A model uses either this or CLIP and T5." },
  clipL: { name: "CLIP-L", flag: "--clip_l", knobs: "clipLPath", help: "CLIP-L text encoder, for SD, SDXL and Flux." },
  clipG: { name: "CLIP-G", flag: "--clip_g", knobs: "clipGPath", help: "CLIP-G text encoder, for SDXL." },
  t5: { name: "T5-XXL", flag: "--t5xxl", knobs: "t5Path", help: "T5-XXL text encoder, for Flux and SD3." },
  vram: { name: "Max VRAM", flag: "--max-vram", knobs: "maxVram", keys: ["vramTargetGB"], help: "The most VRAM this may use. sd.cpp cuts the work into pieces that fit. Lower it to leave room for another program.", unset: "the global target in Settings" },
  steps: { name: "Steps", flag: "--steps", knobs: "defaultSteps", keys: ["defaultSteps"], help: "Sampling steps, for requests that do not set them. Turbo and LCM models need few, 8 for example; others 20 to 30.", unset: "sd-server's own" },
  cfg: { name: "CFG scale", flag: "--cfg-scale", knobs: "defaultCfg", keys: ["defaultCfg"], help: "How closely the image follows the prompt. Turbo and distilled models need 1.0, more blurs them. Others take about 7.", unset: "sd-server's own" },
  sampler: { name: "Sampling method", flag: "--sampling-method", knobs: "defaultSampler", keys: ["defaultSampler"], help: "The sampler, for requests that do not set one.", unset: "sd-server's own" },
  width: { name: "Width", flag: "-W, --width", knobs: "defaultWidth", keys: ["defaultWidth"], help: "Image width in pixels, for requests that do not set it.", unset: "512" },
  height: { name: "Height", flag: "-H, --height", knobs: "defaultHeight", keys: ["defaultHeight"], help: "Image height in pixels, for requests that do not set it.", unset: "512" },
  frames: { name: "Video frames", flag: "--video-frames", knobs: "defaultFrames", keys: ["defaultFrames"], help: "Clip length in frames, for requests that do not set it. sd.cpp moves it to the nearest length the model can make: 17k+5 for MiniMax-H3 (56, 73, 90), 4n+1 for others (81, 121). Longer clips need more VRAM, and the estimate counts it.", unset: "the model family's usual length" },
  fps: { name: "FPS", flag: "--fps", knobs: "defaultFps", keys: ["defaultFps"], help: "Frames per second, for requests that do not set it. MiniMax-H3 always runs at 24 and ignores this.", unset: "the model family's own" },
  audioVae: { name: "Audio VAE", flag: "--audio-vae", knobs: "audioVaePath", help: "Turns the sound of a clip into audio, for video models that make sound (MiniMax-H3, LTX). Must be from the same family as the model.", unset: "the matching file found in the models folder" },
  offload: { name: "Offload to CPU", flag: "--offload-to-cpu", knobs: "offloadToCpu", keys: ["offloadToCpu"], help: "Keeps the weights in RAM and moves them to VRAM only while they are used. Slower, and fits a smaller card.", unset: "on when weights and compute buffer do not fit the max VRAM" },
  refEdit: { name: "Reference edit", keys: ["refEdit"], help: "Whether an input image is a reference to edit (Kontext, Qwen-Image-Edit, LongCat) or a base to paint over (img2img). A reference edit runs every step. img2img cuts them by the denoise strength, which ruins the result of a turbo model.", unset: "from the model's name" },
  te: { name: "Text encoder on CPU", flag: "--backend te=cpu", knobs: "sdBackend", help: "The text encoder runs once per image, so it is the cheapest part to keep off the GPU.", unset: "on" },
  vaeCpu: { name: "VAE on CPU", flag: "--backend vae=cpu", knobs: ["sdBackend", "vaeOnCpu"], help: "Decodes on the CPU, which is slower. Turn it on when images come out blank or white: a bf16 VAE does that on some backends.", unset: "off" },
  tiling: { name: "VAE tiling", flag: "--vae-tiling", knobs: "vaeTiling", help: "Decodes the image in tiles, so the last step does not need a burst of VRAM. Does not change the quality of the picture itself.", unset: "on" },
  temporal: { name: "Temporal tiling", flag: "--temporal-tiling", knobs: "temporalTiling", help: "Decodes a clip in pieces of time as well. VAE tiling only cuts each frame, while the memory for decoding also grows with the number of frames.", unset: "on where the VAE supports it (Wan does, MiniMax-H3 does not)" },
  stream: { name: "Stream layers", flag: "--stream-layers", knobs: "streamLayers", help: "Streams the weights within the max VRAM instead of keeping them loaded, which leaves room for longer clips. Turn it off if clips that already fit get slower.", unset: "on" },
  fa: { name: "Diffusion flash attention", flag: "--diffusion-fa", knobs: "diffusionFa", help: "Flash attention for the diffusion model. Saves VRAM at almost no cost.", unset: "on" },
  threads: { name: "Threads", flag: "-t, --threads", knobs: "threads", help: "CPU threads. Matters for a text encoder or weights on the CPU.", unset: "the global number in Settings" },
});

/** audio.cpp and the small servers. */
export const OTHER = p({
  device: { name: "GPU device", flag: "--device", help: "The adapter to load onto, numbered as the backend's --list-devices shows them. -1 writes no flag and leaves it to audio.cpp, which takes the first, often the built-in one.", unset: "the first separate GPU" },
  weight: { name: "Weight type", flag: "weight_type", help: "How the weights are kept once loaded. f16 unpacks q8_0 and q4_0 while loading: needed on Vulkan, where they give a hiss instead of music, at about the VRAM of q8_0 or more. Native keeps the file's own types." },
  extra: { name: "Extra launch arguments", help: "Added to the end of the command as written, for flags that have no setting here." },
});

/** A variant field that is not set, so Default's (or the automatic) value applies. */
export function unsetField(v: ModelVariant, k: keyof ModelVariant): boolean {
  const x = v[k];
  // On these 0 and false are values of their own; only null means "not set".
  if (NULLABLE.has(k)) return x == null;
  return !x;
}
const NULLABLE = new Set<keyof ModelVariant>(["temp", "topK", "topP", "minP", "presencePenalty", "ctxCheckpoints", "dry", "preserveThinking", "slotCache"]);

export const isOwn = (v: ModelVariant, keys: readonly (keyof ModelVariant)[]): boolean => keys.some((k) => !unsetField(v, k));

/** Nothing but a context size of its own. */
export const onlyCtx = (v: ModelVariant): boolean =>
  (Object.keys(v) as (keyof ModelVariant)[]).every((k) => k === "name" || k === "ctx" || unsetField(v, k));

/** Back to not set. */
export function clearFields(v: ModelVariant, keys: readonly (keyof ModelVariant)[]): void {
  for (const k of keys) {
    const was = v[k];
    (v as unknown as Record<string, unknown>)[k] = NULLABLE.has(k) ? null : typeof was === "number" ? 0 : typeof was === "boolean" ? false : "";
  }
}

/** The settings a variant sets itself, by row, in the order of the table. */
export function ownParams(v: ModelVariant, table: Record<string, Param>): string[] {
  const seen = new Set<string>();
  return Object.entries(table)
    .filter(([, q]) => {
      if (!q.keys || !isOwn(v, q.keys)) return false;
      // Two names over one field (GPU layers and CPU MoE layers) are one setting.
      const id = q.keys.join();
      return !seen.has(id) && !!seen.add(id);
    })
    .map(([k]) => k);
}

const ctxShort = (n: number): string => (n >= 1_048_576 ? `${+(n / 1_048_576).toFixed(1)}M` : `${Math.round(n / 1024)}k`);

/** What sets a variant apart, for its line in the list. Most telling first. */
export function variantFacts(v: ModelVariant): string[] {
  const out: string[] = [];
  const add = (on: unknown, s: string) => on && out.push(s);
  add(v.ctx, `${ctxShort(v.ctx ?? 0)} ctx`);
  add(v.vramTargetGB, `${v.vramTargetGB} GB target`);
  const k = v.kvK || v.strataKv;
  const kv = k && v.kvV && v.kvV !== k ? `${k}/${v.kvV}` : k || v.kvV;
  add(kv, `${kv} KV`);
  add(v.kvInRam, "KV in RAM");
  add((v.parallel ?? 0) > 1, `${v.parallel} slots`);
  add(v.reasoningFmt === "off", "reasoning off");
  add(v.mmproj, v.mmproj === "gpu" ? "mmproj on GPU" : v.mmproj === "ram" ? "mmproj in RAM" : v.mmproj === "hybrid" ? "mmproj hybrid" : "no mmproj");
  add(v.defaultSteps, `${v.defaultSteps} steps`);
  add(v.defaultCfg, `CFG ${v.defaultCfg}`);
  add(v.defaultWidth && v.defaultHeight, `${v.defaultWidth} x ${v.defaultHeight}`);
  add(v.defaultFrames, `${v.defaultFrames} frames`);
  add(v.spec, v.spec === "none" ? "no drafts" : (v.spec ?? ""));
  add(v.strataMtp === "off", "no MTP");
  add(v.ub, `ubatch ${v.ub}`);
  add(v.customArgs || v.extraArgs, "custom args");
  add(v.unlisted, "unlisted");
  return out;
}

/** The tooltip of one setting. */
export function paramTip(q: Param, unset?: string): TipText {
  const u = unset ?? q.unset;
  return { title: q.name, flag: q.flag, text: q.help, foot: u ? `Unset: ${u}.` : undefined };
}
