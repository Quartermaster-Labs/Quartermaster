import { viewed } from "../lib/machineView";
import { farList, farMetrics, isFar, type FarModels } from "../lib/farModels";
import { get, writable } from "svelte/store";
import { confirmDecisionBackend } from "../lib/decisionBackend";
import { persistentStore } from "./persistent";
import type {
  Model,
  ActivityLogEntry,
  VersionInfo,
  LogData,
  APIEventEnvelope,
  ReqRespCapture,
  InFlightStats,
  LiveTokens,
  BackendMetrics,
  PerformanceResponse,
  ApiKey,
  PromptEnhancerInfo,
} from "../lib/types";
import { connectionState } from "./theme";
import { openWebPicker, type WebPickRequest } from "../lib/webPicker";

const LOG_LENGTH_LIMIT = 1024 * 100; /* 100KB of log data */

// Stores
export const models = writable<Model[]>([]);
// The playground also lists the models of the connected machines (stores/farModels.ts):
// `models` and `backendMetrics` hold both, whichever of the two changed last.
export const farModels = writable<FarModels>({ auto: false, machines: [] });
let ownModels: Model[] = [];
let ownMetrics: Record<string, BackendMetrics> = {};
function publishModels(): void {
  models.set([...ownModels, ...farList(get(farModels), ownModels)]);
}
function publishMetrics(): void {
  backendMetrics.set({ ...ownMetrics, ...farMetrics(get(farModels)) });
}
// Last modelStatus snapshot, for detecting load-start edges (clear stale stats).
let prevModelStatus: Model[] = [];
export const proxyLogs = writable<string>("");
export const upstreamLogs = writable<string>("");
export const metrics = writable<ActivityLogEntry[]>([]);
export const inFlightRequests = writable<number>(0);
// Live progress of every request in flight, keyed by request_id. An entry is
// added by the request's start event and removed by its done event; the
// dashboard draws one fire lane per entry.
export const liveRequests = writable<Record<number, LiveTokens>>({});
// Safety net for a lost done event: once nothing has been in flight for a
// moment, drop whatever is left. Delayed rather than immediate because the
// in-flight count and the live events travel on separate subscriptions, so a
// stale "0" can land just after the NEXT request's start event.
let liveSweep: ReturnType<typeof setTimeout> | null = null;
// Per-running-backend live state scraped from llama-server /metrics + /props,
// keyed by model id (KV-cache fill, slot/queue saturation, throughput totals).
export const backendMetrics = writable<Record<string, BackendMetrics>>({});
export const versionInfo = writable<VersionInfo>({
  build_date: "unknown",
  commit: "unknown",
  version: "unknown",
});

farModels.subscribe((far) => {
  if (!far.machines.length && !get(models).some((m) => m.machine)) return;
  publishModels();
  publishMetrics();
});

let apiEventSource: EventSource | null = null;

// Coalesce log appends into one store update per animation frame. A chatty
// backend (e.g. an sd-server stuck in an output loop) can emit thousands of
// lines/sec; one store.update per message = thousands of full <pre> re-renders
// + forced reflows/sec, which freezes the page until the process is killed.
// Buffering to a single flush/frame caps that at ~60 renders/sec regardless of
// input rate. Pending buffer is bounded to the same 100KB so a hidden tab (no
// rAF) can't grow it unboundedly.
const pendingLog = new Map<typeof proxyLogs, string>();
let logFlushScheduled = false;

function flushLogs(): void {
  logFlushScheduled = false;
  for (const [store, buf] of pendingLog) {
    store.update((prev) => {
      const updated = prev + buf;
      return updated.length > LOG_LENGTH_LIMIT
        ? updated.slice(-LOG_LENGTH_LIMIT)
        : updated;
    });
  }
  pendingLog.clear();
}

function appendLog(
  newData: string,
  store: typeof proxyLogs | typeof upstreamLogs,
): void {
  const buf = (pendingLog.get(store) ?? "") + newData;
  pendingLog.set(
    store,
    buf.length > LOG_LENGTH_LIMIT ? buf.slice(-LOG_LENGTH_LIMIT) : buf,
  );
  if (!logFlushScheduled) {
    logFlushScheduled = true;
    requestAnimationFrame(flushLogs);
  }
}

export function enableAPIEvents(enabled: boolean): void {
  if (!enabled) {
    apiEventSource?.close();
    apiEventSource = null;
    metrics.set([]);
    inFlightRequests.set(0);
    liveRequests.set({});
    backendMetrics.set({});
    return;
  }

  let retryCount = 0;
  const initialDelay = 1000; // 1 second

  const connect = () => {
    apiEventSource?.close();
    apiEventSource = new EventSource("/api/events");

    connectionState.set("connecting");

    apiEventSource.onopen = () => {
      // Clear everything on connect to keep things in sync
      proxyLogs.set("");
      upstreamLogs.set("");
      metrics.set([]);
      inFlightRequests.set(0);
      liveRequests.set({});
      backendMetrics.set({});
      ownModels = [];
      ownMetrics = {};
      models.set([]);
      prevModelStatus = [];
      retryCount = 0;
      connectionState.set("connected");
    };

    apiEventSource.onmessage = (e: MessageEvent) => {
      try {
        const message = JSON.parse(e.data) as APIEventEnvelope;
        switch (message.type) {
          case "modelStatus": {
            const newModels = JSON.parse(message.data) as Model[];
            // Sort models by name and id
            newModels.sort((a, b) => {
              return (a.name + a.id).localeCompare(b.name + b.id, undefined, {
                numeric: true,
              });
            });
            // Clear stale inference readout when a model just started loading:
            // any id newly entering "starting" means a (re)load is underway, so
            // the previous model's live token/KV stats no longer apply.
            const prevStarting = new Set(
              prevModelStatus
                .filter((m) => m.state === "starting")
                .map((m) => m.id),
            );
            const nowStarting = newModels.filter(
              (m) => m.state === "starting" && !prevStarting.has(m.id),
            );
            if (nowStarting.length > 0) {
              liveRequests.set({});
              ownMetrics = {};
              publishMetrics();
              // Tally EVERY real load edge (button, playground, or API-triggered
              // swap) so the quick-load ranking reflects actual usage, not only
              // dashboard-button loads.
              for (const m of nowStarting) recordLoad(m.id);
            }
            prevModelStatus = newModels;
            ownModels = newModels;
            publishModels();
            break;
          }

          case "logData": {
            const logData = JSON.parse(message.data) as LogData;
            switch (logData.source) {
              case "proxy":
                appendLog(logData.data, proxyLogs);
                break;
              case "upstream":
                appendLog(logData.data, upstreamLogs);
                break;
            }
            break;
          }

          case "metrics": {
            const newMetrics = JSON.parse(message.data) as ActivityLogEntry[];
            metrics.update((prevMetrics) => [...newMetrics, ...prevMetrics]);
            break;
          }
          case "inflight": {
            const stats = JSON.parse(message.data) as InFlightStats;
            const total = stats.total ?? 0;
            inFlightRequests.set(total);
            if (liveSweep) clearTimeout(liveSweep);
            liveSweep = null;
            if (total <= 0) {
              liveSweep = setTimeout(() => {
                liveSweep = null;
                if (get(inFlightRequests) <= 0) liveRequests.set({});
              }, 1500);
            }
            break;
          }
          case "liveTokens": {
            const lt = JSON.parse(message.data) as LiveTokens;
            // A done entry lingers briefly instead of vanishing: it carries the
            // request's final counts (the throttle can hold the last ~200 ms of
            // tokens back), which the dashboard's burst totals need. Lanes
            // filter it out at once.
            liveRequests.update((prev) => ({ ...prev, [lt.request_id]: lt }));
            if (lt.done) {
              setTimeout(() => {
                liveRequests.update((prev) => {
                  if (!prev[lt.request_id]?.done) return prev;
                  const next = { ...prev };
                  delete next[lt.request_id];
                  return next;
                });
              }, 3000);
            }
            break;
          }
          case "backendMetrics": {
            const snapshot = JSON.parse(message.data) as BackendMetrics[];
            ownMetrics = Object.fromEntries(snapshot.map((m) => [m.model, m]));
            publishMetrics();
            break;
          }
        }
      } catch (err) {
        console.error(e.data, err);
      }
    };

    apiEventSource.onerror = () => {
      apiEventSource?.close();
      retryCount++;
      const delay = Math.min(initialDelay * Math.pow(2, retryCount - 1), 5000);
      connectionState.set("disconnected");
      setTimeout(connect, delay);
    };
  };

  connect();
}

// Fetch version info when connected
connectionState.subscribe(async (status) => {
  if (status === "connected") {
    try {
      const response = await fetch("/api/version");
      if (!response.ok) {
        throw new Error(`HTTP error! status: ${response.status}`);
      }
      const data: VersionInfo = await response.json();
      versionInfo.set(data);
    } catch (error) {
      console.error(error);
    }
  }
});

export async function listModels(): Promise<Model[]> {
  try {
    const response = await fetch("/api/models/");
    if (!response.ok) {
      throw new Error(`HTTP error! status: ${response.status}`);
    }
    const data = await response.json();
    return data || [];
  } catch (error) {
    console.error("Failed to fetch models:", error);
    return [];
  }
}

export async function unloadAllModels(): Promise<void> {
  try {
    const response = await fetch(`/api/models/unload`, {
      method: "POST",
    });
    if (!response.ok) {
      throw new Error(`Failed to unload models: ${response.status}`);
    }
  } catch (error) {
    console.error("Failed to unload models:", error);
    throw error;
  }
}

export async function unloadSingleModel(model: string): Promise<void> {
  if (isFar(model)) return; // what runs over there is that machine's to stop
  try {
    const response = await fetch(`/api/models/unload/${model}`, {
      method: "POST",
    });
    if (!response.ok) {
      throw new Error(`Failed to unload model: ${response.status}`);
    }
  } catch (error) {
    console.error("Failed to unload model", model, error);
    throw error;
  }
}

// Per-model load tally, persisted. Powers "most-loaded first" ordering in the
// dashboard quick-load picker.
export const loadCounts = persistentStore<Record<string, number>>(
  "loadCounts",
  {},
);
function recordLoad(model: string): void {
  if (viewed) return; // another machine's habits
  loadCounts.update((c) => ({ ...c, [model]: (c[model] ?? 0) + 1 }));
}

export async function loadModel(
  model: string,
  signal?: AbortSignal,
): Promise<void> {
  if (isFar(model)) return; // the request itself loads it there
  // Every load button comes through here, so this is the one place the
  // outdated-backend warning has to live.
  if (!(await confirmDecisionBackend(get(models).find((m) => m.id === model)))) return;
  try {
    const response = await fetch(`/upstream/${model}/?_=${Date.now()}`, {
      method: "GET",
      // The server's own error page is the reason; as text it needs no parsing.
      headers: { Accept: "text/plain" },
      signal,
    });
    if (!response.ok) {
      const said = (await response.text().catch(() => "")).match(/^quartermaster: (.+)/)?.[1];
      throw new Error(said ?? `The server answered ${response.status}.`);
    }
    // Load tallying happens on the modelStatus "starting" edge (captures
    // playground + API-swap loads too), so no manual recordLoad here.
  } catch (error) {
    if (error instanceof DOMException && error.name === "AbortError") {
      return;
    }
    console.error("Failed to load model:", error);
    throw error;
  }
}

// ---- Per-model config editor (cogwheel) ----

export interface ModelVariant {
  name: string;
  ctx?: number;
  vramTargetGB?: number;
  kvK?: string;
  kvV?: string;
  spec?: string;
  reasoningFmt?: string;
  ub?: number;
  dry?: boolean | null;
  ctxCheckpoints?: number | null; // null/undefined => generator default
  unlisted?: boolean;
  preserveThinking?: boolean | null; // null/undefined => on (Qwen3.6 default)
  slotCache?: boolean | null; // null/undefined => inherit model-wide; true/false explicit
  listenPort?: number; // 0/absent => the model's
  concurrencyLimit?: number;
  stripParams?: string; // "none" drops the model's
  setParams?: string; // laid over the model's
  // Strata knobs (a Strata variant only; same meaning as on ModelOverride).
  // Blank/0 => inherit the model-wide value; strataMtp "off" turns the head off.
  strataKv?: string;
  strataMtp?: string;
  strataSpec?: number;
  strataPrefill?: string;
  strataRamKeepGiB?: number;
  strataKvResident?: number;
  // Engine knobs (variant carries the full launch shape; zero/empty => generator default).
  kvInRam?: boolean;
  cpuOffload?: number;
  flashAttn?: string; // "" (inherit/on) | "on" | "off"
  mmap?: string; // "" (inherit) | "on" | "off"
  mlock?: boolean;
  threads?: number;
  parallel?: number;
  extraArgs?: string;
  /** Verbatim launch-argument text for this variant. "" => inherit the model's,
   *  "none" => run the variant with none. */
  customArgs?: string;
  /** NAME=VALUE lines. "" => inherit the model's; other lines are layered
   *  on top of it; "none" => run the variant without the model's. */
  env?: string;
  chatTemplateFile?: string; // .jinja path; "" => inherit model-wide
  // Only read on the reserved "vision" variant: the projector gguf this twin
  // loads. "" => inherit the model-wide mmprojFile; "none" => back to discovery.
  mmprojFile?: string;
  // n-gram table (--ple). "" => inherit model-wide; "none" => no --ple on this variant.
  ngramFile?: string;
  // "" (inherit) | "disk" | "ram". Never "vram": the engine keeps the table in host memory.
  ngramIo?: string;
  // Projector placement: "" (inherit; the twin's own default on "vision") | "gpu" | "ram" | "none".
  mmproj?: string;
  // Sampler / speculative sub-knobs (0/empty => inherit model-wide).
  dryMultiplier?: number;
  dryBase?: number;
  dryAllowedLength?: number;
  // Sampler defaults; null/undefined => inherit the model-wide value. Nullable
  // rather than 0-gated: 0 is a real setting (greedy temp, min-p off).
  temp?: number | null;
  topK?: number | null;
  topP?: number | null;
  minP?: number | null;
  presencePenalty?: number | null;
  specDraftNMax?: number;
  specDefault?: boolean;
  specNgramSizeN?: number;
  specNgramSizeM?: number;
  specNgramMinHits?: number;
  // Advanced / power-user llama-server knobs; 0/""/false => inherit / omit.
  threadsBatch?: number;
  prio?: number;
  directIo?: boolean;
  noOpOffload?: boolean;
  noRepack?: boolean;
  kvKDraft?: string;
  kvSwa?: string;
  kvVDraft?: string;
  cacheReuse?: number;
  cacheRamMB?: number;
  cacheIdleSlots?: string;
  swaFull?: boolean;
  checkpointMinStep?: number;
  contextShift?: string;
  specDraftNMin?: number;
  slotPromptSimilarity?: number;
  ropeScaling?: string;
  ropeScale?: number;
  ropeFreqBase?: number;
  yarnOrigCtx?: number;
  splitMode?: string;
  tensorSplit?: string;
  mainGpu?: number;
  overrideTensor?: string;
  // Image (sd-server) knobs; empty/0 => inherit the model-wide override.
  vaePath?: string;
  clipLPath?: string;
  clipGPath?: string;
  t5Path?: string;
  textEncoderPath?: string;
  audioVaePath?: string;
  offloadToCpu?: string;
  teOnCpu?: string;
  vaeOnCpu?: string;
  vaeTiling?: string;
  temporalTiling?: string;
  streamLayers?: string;
  diffusionFa?: string;
  refEdit?: string;
  defaultSteps?: number;
  defaultCfg?: number;
  defaultSampler?: string;
  defaultWidth?: number;
  defaultHeight?: number;
  defaultFrames?: number; // video only, like fps
  defaultFps?: number;
}

// LoraRef is one attached LoRA adapter. A bare `path` resolves against the LLM
// LoRA folder (settings.loraDirs.llm, then advanced.loraDir, then the model's
// own directory); an absolute path is used as written.
//
// scale is nullable rather than defaulted because 0 is a real value here:
// llama.cpp loads a scale-0 adapter as present-but-inert, which a request can
// then raise via "lora":[{id,scale}]. null => plain --lora at llama.cpp's own
// 1.0.
export interface LoraRef {
  path: string;
  scale: number | null;
}

// LoraListing is what the config editor's adapter picker offers: the .gguf
// files in the folder the model's LoRA paths resolve against, plus that folder
// itself so the UI can say where it looked when the list is empty or wrong.
export interface LoraListing {
  dir: string;
  files: { name: string; sizeGB: number }[];
}

// getModelLoras lists the LoRA adapters available to one model. Never throws on
// a missing or unreadable folder - the server answers with an empty list and
// the directory it tried, which is the state the picker has to render anyway.
export async function getModelLoras(model: string): Promise<LoraListing> {
  const response = await fetch(
    `/api/models/${encodeURIComponent(model)}/loras`,
  );
  if (!response.ok) {
    throw new Error(`Failed to list LoRA adapters: ${response.status}`);
  }
  return (await response.json()) as LoraListing;
}

export interface ModelOverride {
  // Backend registry entry id this model launches with ("" => auto-pick the class
  // default). Its kind decides which knobs below apply (llama vs vllm).
  backend?: string;
  vllmGpuUtil?: number; // --gpu-memory-utilization (0/undefined => derived from the VRAM budget)
  vllmTensorParallel?: number; // --tensor-parallel-size (>1 emits the flag)
  // Strata knobs (a Strata model only; ctx and vramTargetGB apply too). Unset
  // => QM's default, which ModelConfig.strata describes.
  strataKv?: string; // --kv: fp16 | int8 | fp8 | k8v4 | q4_0
  strataMtp?: string; // "off" launches without the MTP draft head
  strataSpec?: number; // --spec draft tokens (2-8)
  strataPrefill?: string; // --prefill: "auto", "auto:N" or N
  strataRamKeepGiB?: number; // --ram-keep-gib
  /** --kv-resident: KV streaming window in cells (>= kvResidentMin), -1 => off
   *  (the whole K/V in VRAM), 0/unset => the run config's own. */
  strataKvResident?: number;
  vllmTokenizer?: string; // --tokenizer: base-model repo id or path (never guessed)
  vllmToolParser?: string; // --tool-call-parser ("" => picked from the arch, "none" => off)
  ctx?: number;
  kvK?: string;
  kvV?: string;
  kvInRam?: boolean;
  vramTargetGB?: number;
  cpuOffload?: number;
  // cpuOffload 0 is "auto" unless this is set; then it pins every layer on the GPU.
  cpuOffloadPinned?: boolean;
  device?: string; // "" or "gpu" = normal, "cpu" = CPU only (model-wide)
  swapGroup?: string; // "" follows device, "gpu" or "cpu" (model-wide)
  spec?: string;
  reasoningFmt?: string;
  reasoningBudget?: number; // --reasoning-budget token cap; 0/undefined => no cap
  preserveThinking?: boolean | null; // null/undefined => on; only an explicit false strips it. Needs reasoning on.
  /** Vision-twin projector placement: "" auto (sized both ways) | "gpu" (pin in
   * VRAM) | "ram" (--no-mmproj-offload, slow encode, no VRAM) | "hybrid"
   * (--mmproj-host-weights: weights in RAM, the GPU encodes) | "none" (no
   * vision twin at all). Only meaningful for a model with a projector. */
  mmproj?: string;
  flashAttn?: string; // "" (on) | "on" | "off" | "auto"
  mmap?: string; // "" (auto) | "on" | "off"
  mlock?: boolean;
  threads?: number; // 0 => global default
  parallel?: number; // 0 => 1
  ub?: number; // 0 => auto (physical batch -ub/-b)
  extraArgs?: string; // LEGACY free-form bucket from the old two-way box; new saves use customArgs
  /** Verbatim launch-argument text. Empty => the generated command runs as-is.
   *  A flag written here replaces the generated flag for the same setting. */
  customArgs?: string;
  /** Keep customArgs stored but unapplied (the editor's enable toggle). */
  customArgsOff?: boolean;
  /** Launch environment, NAME=VALUE per line; merged over the backend row's. */
  env?: string;
  chatTemplateFile?: string; // --chat-template-file path; "" => the gguf's baked-in template
  // --mmproj path. "" => whatever discovery pairs (dir-local, or a family
  // sibling's). Set => that file, and the "-vision" twin exists even when
  // nothing was discovered.
  mmprojFile?: string;
  // --ple path: the n-gram table of a split Qwen4 build whose second file is
  // missing. "" => whatever discovery pairs (the model's folder or its ngram/
  // subfolder, BF16 before Q8_0); a path => that file; "none" => no --ple.
  ngramFile?: string;
  // Where the table is read from: "" or "disk" (stream it, the default) | "ram"
  // (read it all in). There is no "vram": the engine pins this table to host memory.
  ngramIo?: string;
  // LoRA adapters bound into this model at spawn, one --lora/--lora-scaled each.
  // llama-server models only: llama.cpp has no LoRA directory flag, so unlike
  // the sd-server side the adapter set is a per-model launch decision and not a
  // per-request one.
  loras?: LoraRef[];
  unlisted?: boolean;
  skip?: boolean;
  slotCache?: boolean; // opt this model into on-disk slot KV persistence
  listenPort?: number; // also serve it on a port of its own; 0 => main address only
  concurrencyLimit?: number; // requests passed on at once; 0 => the scheduler's default
  stripParams?: string; // request fields removed, comma list
  setParams?: string; // request fields set, one `name: value` per line
  // Preamble (shared system+tools seed) half only. undefined/null => on for a
  // model that set slotCache; false => conversation snapshots but never mint a
  // preamble cache for it.
  slotCachePreamble?: boolean | null;
  ctxVariants?: number[]; // per-model ctx tiers (e.g. 32768, 65536)
  ctxCheckpoints?: number | null; // model-wide --ctx-checkpoints; null/undefined => auto, 0 disables
  // audio.cpp only: which adapter the model loads onto (--device N).
  // null/undefined => the generator reads the backend's own --list-devices and
  // picks the first discrete GPU; a negative value emits no flag at all.
  audioDevice?: number | null;
  // audio.cpp, MiniMax Music 3 only: how the weights are stored once loaded.
  // ""/undefined => auto (f16 on Vulkan for the quantized packages), "native",
  // or "f16".
  audioWeightType?: string;
  variants?: ModelVariant[];
  // Dry sampler: null/undefined => fleet default (off), true => on, false => off.
  dry?: boolean | null;
  dryMultiplier?: number; // 0/undefined => 0.8
  dryBase?: number; // 0/undefined => 1.75
  dryAllowedLength?: number; // 0/undefined => 3
  // Server-side sampler defaults baked into the launch command; llama-server
  // applies each only when a request omits that field. null/undefined => omit
  // the flag, except topK/minP where an arch baseline may still apply (Qwen3 =>
  // top-k 20, min-p 0). topK/minP have no OpenAI-API field, so the launch flag
  // is the ONLY thing that ever sets them; temp/topP are overridden by almost
  // every client request.
  temp?: number | null;
  topK?: number | null;
  topP?: number | null;
  minP?: number | null;
  presencePenalty?: number | null;
  // Speculative-decode sub-knobs (emitted per spec backend; 0/false => omit).
  specDraftNMax?: number; // draft-mtp; 0 => 2
  specDefault?: boolean;
  specNgramSizeN?: number;
  specNgramSizeM?: number;
  specNgramMinHits?: number;
  // Advanced / power-user llama-server knobs; 0/""/false => inherit / omit.
  threadsBatch?: number;
  prio?: number;
  directIo?: boolean;
  noOpOffload?: boolean;
  noRepack?: boolean;
  kvKDraft?: string;
  kvSwa?: string;
  kvVDraft?: string;
  cacheReuse?: number;
  cacheRamMB?: number;
  cacheIdleSlots?: string;
  logVerbosity?: number;
  swaFull?: boolean;
  checkpointMinStep?: number;
  contextShift?: string;
  specDraftNMin?: number;
  slotPromptSimilarity?: number;
  ropeScaling?: string;
  ropeScale?: number;
  ropeFreqBase?: number;
  yarnOrigCtx?: number;
  splitMode?: string;
  tensorSplit?: string;
  mainGpu?: number;
  overrideTensor?: string;
  // Image (sd-server) knobs; ignored for llama models. Component paths empty => omit.
  vaePath?: string;
  clipLPath?: string;
  clipGPath?: string;
  t5Path?: string;
  textEncoderPath?: string;
  audioVaePath?: string;
  // Placement tri-states: "" => generator default, "on"/"off" pin it.
  offloadToCpu?: string;
  teOnCpu?: string;
  vaeOnCpu?: string;
  vaeTiling?: string;
  temporalTiling?: string;
  streamLayers?: string;
  diffusionFa?: string;
  refEdit?: string;
  // Id of a settings-wide promptEnhancers entry. Empty => no enhancer. Not a
  // path: the enhancer is a catalog model the one router schedules.
  promptEnhancer?: string;
  // Used instead of promptEnhancer when a reference image is attached. Empty =>
  // promptEnhancer covers both directions.
  promptEnhancerEdit?: string;
  // This model's OWN system prompt for each direction, overriding the settings
  // row's. Per image model because the same rewriter serves checkpoints that
  // want very different output, and a rewrite is only as good as the target it
  // was told to write for. Empty => use the settings row's, if there is one.
  promptEnhancerPrompt?: string;
  promptEnhancerEditPrompt?: string;
  // Generation defaults (0/empty => sd-server default).
  defaultSteps?: number;
  defaultCfg?: number;
  defaultSampler?: string;
  defaultWidth?: number;
  defaultHeight?: number;
  defaultFrames?: number; // video only, like fps
  defaultFps?: number;
}

export interface ModelConfig {
  id: string;
  gguf: string;
  cmd: string;
  maxCtx: number;
  maxParallel: number; // settings.maxParallelSlots: the --parallel cap
  blockCount: number;
  isMTP: boolean;
  isDflash: boolean; // paired *-dflash-*.gguf sidecar => draft-dflash usable
  // dspark / dflash2 / lilicorr / dflash: which DFlash-family drafter that is.
  // All run under draft-dflash; this only names it.
  draftVariant?: string;
  /** The drafter is NOT in this model's folder — it is borrowed from a
   *  header-compatible family member (another quant, or a finetune of the same
   *  base). Surfaced so "draft-mtp available" doesn't read as a bug when the
   *  folder visibly holds no drafter. */
  draftInherited?: boolean;
  draftPath?: string; // the drafter that would be loaded, wherever it lives
  /** Same for the mmproj projector behind the "-vision" twin: borrowed from a
   *  family member rather than shipped in this model's folder. */
  mmprojInherited?: boolean;
  mmprojPath?: string; // the projector the vision twin loads, wherever it lives
  /** This model's engine has --mmproj-host-weights; without it "hybrid" launches as "ram". */
  mmprojHybridSupported?: boolean;
  /** True when this model is a split build with an n-gram table (the knobs apply). */
  ngramRelevant?: boolean;
  ngramPath?: string; // the table --ple points at (paired or pinned), "" when none
  ngramSizeGB?: number; // its size on disk
  ngramInherited?: boolean; // the table was borrowed from a family sibling, not found beside the model
  isImage: boolean; // diffusion model => image config form
  isVideo?: boolean; // ...and specifically a video DiT: same form, but the video-only knobs apply
  isAudio: boolean; // TTS or ASR model => audio config form
  isSam?: boolean; // SAM segmentation (sam3_server) => minimal segment form
  is3d?: boolean; // TRELLIS.2 image-to-mesh (trellis2-server) => minimal 3D form
  /** Backend class (autogen kindClass): llm/image/tts/asr/segment/3d. Filters the
   *  backend picker — TTS and ASR share the audio form but not their engines. */
  class?: string;
  /** True when this gguf is an audio.cpp model (the generated config carries an
   *  `audiocpp:` block). Splits tts/asr one level finer than `class`: audio.cpp
   *  weights are its own format, so it and the legacy speech engines are not
   *  interchangeable even though they share a class. */
  isAudioCpp?: boolean;
  /** Set only for an audio.cpp family that offers a weight storage choice:
   *  what Auto resolves to on this box ("native" | "f16"). */
  audioWeightTypeAuto?: string;
  hasOverride: boolean;
  /** Settings switched the disk slot cache off for every model. */
  slotCacheOff?: boolean;
  /** The vision twin's window when nothing pins one; absent = automatic. */
  visionCtx?: number;
  /** UI-set advertised name (cascades to variants); "" => unrenamed, shows id. */
  displayName?: string;
  override: ModelOverride | null;
  /** Fleet-wide variants (e.g. game), shared by every model; saved globally. */
  defaultVariants?: ModelVariant[];
  /** Backend registry, so the editor can offer a per-model backend picker. */
  backends?: BackendEntry[];
  /** Set for a Strata model: it gets the Strata form instead of the llama one. */
  strata?: StrataInfo;
}

/** A Strata model as the editor sees it. kv/spec/maxContext are the run
 *  config's own values ("" / 0 when it sets none); prefill and ramKeepGiB are
 *  what a knob left on Auto launches with. */
export interface StrataInfo {
  family: string;
  baseModel: string;
  hasMtp: boolean;
  kv: string;
  spec: number;
  maxContext: number;
  prefill: string;
  /** What Auto launches with instead once the window times the slots exceeds
   *  prefillLongCells (a long window leaves the chunk less expert cache to
   *  borrow). Absent when Auto leaves the run config's --prefill alone. */
  prefillLong?: string;
  prefillLongCells?: number;
  /** --spec QM launches with when the MTP head is on. */
  mtpSpec: number;
  ramKeepGiB: number;
  /** The run config's own --kv-resident (0 = it does not stream the K/V). */
  kvResident?: number;
  /** The window the editor's "on" asks for, and the smallest one Strata takes. */
  kvResidentDefault?: number;
  kvResidentMin?: number;
  kvTypes: string[];
  /** QM has a VRAM model for it; false => the estimate is one undivided total. */
  profiled: boolean;
  /** Where that VRAM model comes from and how the last load compared. */
  fit?: StrataFit;
  /** The projector QM paired for the picture reader ("" = none). */
  mmproj?: string;
  /** The run config has its own vision section (setup picked the reader). */
  ownVision?: boolean;
  /** The highest batch slot count Strata accepts. */
  maxParallel: number;
  /** The run config's own slot count (0 = one at a time): what Auto means for
   *  the slot knob. */
  parallel: number;
  /** Id of the backend registry row (an entry of `backends`) whose install
   *  serves this model. "" from an older server. */
  backend: string;
  /** Size of the run config's n-gram (PLE) table in GiB (0 = none). */
  pleGB?: number;
  /** The run config's own --ple-io ("" = the engine's residency policy). */
  pleIo?: string;
}

/** "measured": fitted from this model's own recorded loads; "builtin": QM's
 *  shipped profile; absent: no profile yet. */
export interface StrataFit {
  source?: "measured" | "builtin";
  loads?: number;
  engine?: string;
  /** The newest load's expert slots, and QM's prediction for it beforehand
   *  (absent when it had no profile yet). */
  lastSlots?: number;
  lastPredicted?: number;
  lastAt?: string;
}

export async function getModelConfig(model: string): Promise<ModelConfig> {
  const response = await fetch(
    `/api/models/${encodeURIComponent(model)}/config`,
  );
  if (!response.ok) {
    throw new Error(
      `Failed to load model config: ${response.status} ${await response.text()}`,
    );
  }
  return await response.json();
}

export async function putModelOverride(
  model: string,
  override: ModelOverride,
): Promise<void> {
  const response = await fetch(
    `/api/models/${encodeURIComponent(model)}/override`,
    {
      method: "PUT",
      headers: { "Content-Type": "application/json", Accept: "text/plain" },
      body: JSON.stringify(override),
    },
  );
  if (!response.ok) {
    throw new Error(
      `Not saved. ${(await response.text()).replace(/^quartermaster: /, "").trim() || `The server answered ${response.status}.`}`,
    );
  }
}

export async function resetModelOverride(model: string): Promise<void> {
  const response = await fetch(
    `/api/models/${encodeURIComponent(model)}/override`,
    {
      method: "DELETE",
    },
  );
  if (!response.ok) {
    throw new Error(
      `Failed to reset override: ${response.status} ${await response.text()}`,
    );
  }
}

export async function putModelDisplayName(
  model: string,
  name: string,
): Promise<void> {
  const response = await fetch(
    `/api/models/${encodeURIComponent(model)}/display-name`,
    {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name }),
    },
  );
  if (!response.ok) {
    throw new Error(
      `Failed to rename model: ${response.status} ${await response.text()}`,
    );
  }
}

export async function deleteModelDisplayName(model: string): Promise<void> {
  const response = await fetch(
    `/api/models/${encodeURIComponent(model)}/display-name`,
    {
      method: "DELETE",
    },
  );
  if (!response.ok) {
    throw new Error(
      `Failed to reset model name: ${response.status} ${await response.text()}`,
    );
  }
}

// What deleting a model's weights would remove (internal/server/modeldelete.go).
export interface ModelDeletePlan {
  model: string;
  files: { path: string; size: number }[];
  bytes: number;
  removes: string[];
  running?: string[];
  usedBy?: string[];
  kept?: { path: string; size: number }[];
  // Subset of kept that only this model's ids launch with (its own mmproj);
  // deleteModelFiles(..., true) removes them too.
  companions?: { path: string; size: number }[];
}

export async function getModelDeletePlan(model: string): Promise<ModelDeletePlan> {
  const response = await fetch(`/api/models/${encodeURIComponent(model)}/delete-plan`);
  if (!response.ok) {
    throw new Error(await response.text());
  }
  return response.json();
}

export async function deleteModelFiles(model: string, companions = false): Promise<void> {
  const q = companions ? "?companions=1" : "";
  const response = await fetch(`/api/models/${encodeURIComponent(model)}/files${q}`, { method: "DELETE" });
  if (!response.ok) {
    throw new Error(await response.text());
  }
}

export async function putModelVariant(
  model: string,
  variant: ModelVariant,
): Promise<void> {
  const response = await fetch(
    `/api/models/${encodeURIComponent(model)}/variant`,
    {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(variant),
    },
  );
  if (!response.ok) {
    throw new Error(
      `Failed to save variant: ${response.status} ${await response.text()}`,
    );
  }
}

// Replace the fleet-wide default variants (e.g. game). Shared by every model, so
// this is a global save distinct from a per-model override.
export async function putDefaultVariants(
  variants: ModelVariant[],
): Promise<void> {
  const response = await fetch(`/api/default-variants`, {
    method: "PUT",
    headers: { "Content-Type": "application/json", Accept: "text/plain" },
    body: JSON.stringify(variants),
  });
  if (!response.ok) {
    throw new Error(
      `Not saved. ${(await response.text()).replace(/^quartermaster: /, "").trim() || `The server answered ${response.status}.`}`,
    );
  }
}

// --- API key manager (admin-only, local) ---

// List the managed API keys. Secrets are included; the UI hides them behind a
// per-row visibility toggle.
export async function listApiKeys(): Promise<ApiKey[]> {
  const response = await fetch("/api/apikeys");
  if (!response.ok) {
    throw new Error(
      `Failed to load API keys: ${response.status} ${await response.text()}`,
    );
  }
  return (await response.json()) || [];
}

// Create (new name) or update (existing name keeps its secret) an API key.
// `models` empty => full access. Returns the resulting key incl. its secret.
export async function upsertApiKey(
  name: string,
  models: string[],
): Promise<ApiKey> {
  const response = await fetch("/api/apikeys", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name, models }),
  });
  if (!response.ok) {
    throw new Error(
      `Failed to save API key: ${response.status} ${await response.text()}`,
    );
  }
  return await response.json();
}

export async function deleteApiKey(name: string): Promise<void> {
  const response = await fetch(`/api/apikeys/${encodeURIComponent(name)}`, {
    method: "DELETE",
  });
  if (!response.ok) {
    throw new Error(
      `Failed to delete API key: ${response.status} ${await response.text()}`,
    );
  }
}

// --- Prompt enhancers (admin-only) ---

// The settings-wide rewrite-model table. Whole-list GET/PUT rather than
// per-row: unlike an API key, an enhancer holds no server-minted secret, so
// there is nothing to preserve across a replace.
export async function listPromptEnhancers(): Promise<PromptEnhancerInfo[]> {
  const response = await fetch("/api/prompt-enhancers");
  if (!response.ok) {
    throw new Error(
      `Failed to load prompt enhancers: ${response.status} ${await response.text()}`,
    );
  }
  return (await response.json()) || [];
}

// Replace the whole table. Rows with a blank model id are dropped server-side.
// Triggers a config regenerate + reload, so it is not free: save once, not per
// keystroke.
export async function savePromptEnhancers(
  list: PromptEnhancerInfo[],
): Promise<void> {
  const response = await fetch("/api/prompt-enhancers", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(list),
  });
  if (!response.ok) {
    throw new Error(
      `Failed to save prompt enhancers: ${response.status} ${await response.text()}`,
    );
  }
}

// ExtraModelInfo is one hand-declared image model (Settings > "Add model
// manually"): a safetensors DiT the scan can't classify, wired from explicit
// paths. source "file" rows come from the generate file and are read-only in
// the UI but deletable. Save sends the table as shown; a file row missing from
// it is hidden (the generate file is never rewritten). Tuning (cfg, steps, offload)
// is done in the model's own config editor, not here.
export interface ExtraModelInfo {
  name: string;
  modelPath: string;
  modelFlag: "" | "-m" | "--diffusion-model";
  vaePath: string;
  llmPath: string;
  clipLPath: string;
  clipGPath: string;
  t5Path: string;
  source: "ui" | "file";
}

export async function listExtraModels(): Promise<ExtraModelInfo[]> {
  const response = await fetch("/api/extra-models");
  if (!response.ok) {
    throw new Error(
      `Failed to load manual models: ${response.status} ${await response.text()}`,
    );
  }
  return (await response.json()) || [];
}

// Save the table as shown, file rows included. The server checks
// every path exists and refuses a name a discovered model already uses (409),
// then regenerates + reloads.
export async function saveExtraModels(list: ExtraModelInfo[]): Promise<void> {
  const response = await fetch("/api/extra-models", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(list),
  });
  if (!response.ok) {
    throw new Error(`Save failed: ${(await response.text()).trim()}`);
  }
}

// DetectedEnhancer is a catalog model whose NAME says it is a prompt rewriter
// (Qwen-Image-2.1-PE-I2I and friends). Suggestions only: the model editor's
// enhancer fields stay free text, because no classifier covers every name a
// publisher will ever pick, and being unable to type an id you can see in the
// model list would be the worse failure.
export interface DetectedEnhancer {
  model: string;
  // "t2i" | "i2i" | "" when the name says enhancer but not which direction.
  direction: string;
  // Family key of the image model the name was built from ("qwen-image-2.1"),
  // which is what pairs the two without anyone configuring it.
  imageModel: string;
}

// The enhancers found by name in the loaded catalog. Read off the config rather
// than a disk scan, so it can only ever suggest ids that actually resolve.
export async function listDetectedPromptEnhancers(): Promise<
  DetectedEnhancer[]
> {
  const response = await fetch("/api/prompt-enhancers/detected");
  if (!response.ok) {
    throw new Error(`Failed to load detected enhancers: ${response.status}`);
  }
  return (await response.json()) || [];
}

// Live load-plan preview for a candidate tuning (no persistence). Powers the
// editor's VRAM/RAM estimate.
export interface PlanEstimate {
  ctx: number;
  ngl: number;
  nCpuMoe: number;
  estVramGB: number;
  estRamGB: number;
  targetVramGB: number;
  maxRamGB: number;
  kvReserveGB: number;
  checkpointGB: number;
  draftGB: number;
  computeBufGB: number;
  mmprojGB: number;
  overheadGB: number;
  ramExceeded: boolean;
  isMoE: boolean;
  /** The speculative chain this plan was sized for ("+"-joined): the request's,
   * or the auto pick when it sent none. */
  spec?: string;
  /** Set when this model's last load was demoted into system memory: the next
   * spawn is placed against this much less VRAM, and the plan above is the
   * capped launch. plannedCtx / plannedVramGB are the plan as configured. */
  heldBackGB?: number;
  plannedCtx?: number;
  plannedVramGB?: number;
  /** How far the plan runs past the card itself (total VRAM less the idle
   * desktop floor, cardRoomGB), counting the estimate less its headroom and
   * the model's measured credit. Only a pinned window on a pinned placement
   * gets there; Windows pages the excess into system memory at load. */
  overCardGB?: number;
  cardRoomGB?: number;
  /** The footprint both fit checks compare (estimate less headroom and
   * credit), and the two halves of cardRoomGB. */
  needGB?: number;
  cardTotalGB?: number;
  desktopGB?: number;
  /** Set when the card has room but other programs hold too much of it right
   * now (another session's llama-server above all): how far short, what is
   * free, what the others hold, and the stray inference servers by name. */
  liveShortGB?: number;
  liveFreeGB?: number;
  otherGB?: number;
  otherProcs?: { pid: number; name: string; mem_mb: number }[];
  /** The model's stored measured credit, when the plan was sized without it
   * (every editor preview). The editor takes it off the headline and shows it
   * as its own correction segment. current=false: measured under an earlier
   * config, re-measured on the next load. */
  credit?: { gb: number; estGB?: number; measuredGB?: number; measuredAt: string; current: boolean };
  /** What the served config's command for this id launches (its -c and its
   * --spec-type chain, "+"-joined). The editor checks its own preview against
   * it while the form has no unsaved edits (lib/previewCheck.ts). */
  saved?: { ctx: number; spec?: string };
  /** A Strata plan. The expert cache takes whatever the budget leaves after
   * the fixed weights, KV, MTP head and buffers (expertSlots experts), and a
   * prompt chunk borrows promptChunkGB of it while a prompt is read. With
   * strataProfiled false QM has no VRAM model and estVramGB is undivided. */
  strata?: boolean;
  strataProfiled?: boolean;
  strataKv?: string;
  expertCacheGB?: number;
  promptChunkGB?: number;
  expertSlots?: number;
  /** Strata batch slots the plan charges (0/absent = solo). Each is an extra
   * session sized to the context window, paid out of the expert cache. */
  strataBatch?: number;
  /** KV streaming: the cells of each attention layer kept in VRAM (absent =
   * the whole K/V on the card) and the pinned RAM the whole K/V takes. */
  strataKvResident?: number;
  kvPinnedRamGB?: number;
  /** What the load takes of system memory, part by part. estRamGB is only the
   * share the sizer moved off the card. Absent for Strata, whose estRamGB is all. */
  ram?: RamUse;
}

export interface RamUse {
  /** Layers or experts on the CPU, with their KV. */
  offloadGB: number;
  /** The KV cache, with KV offload off. */
  kvGB: number;
  mmprojGB: number;
  /** llama.cpp's own host buffers; hostMeasured: from this model's earlier loads. */
  hostGB: number;
  hostMeasured?: boolean;
  totalGB: number;
}

export interface EstimateParams {
  ctx?: number;
  kvK?: string;
  kvV?: string;
  kvInRam?: boolean;
  spec?: string;
  /** SWA-layer and drafter KV cache types (kvSwa / kvKDraft / kvVDraft pins). */
  kvSwa?: string;
  kvKDraft?: string;
  kvVDraft?: string;
  vram?: number;
  cpuOffload?: number;
  /** "cpu" previews a CPU-device pin (everything in RAM); "gpu" overrides a
   * seeded `--device none`. Undefined leaves the seed alone. */
  device?: string;
  /** null/undefined => llama default (32); 0 disables. */
  ctxCheckpoints?: number | null;
  /** -cms checkpoint spacing: scales each snapshot's KV term. 0 => arch default. */
  checkpointMinStep?: number;
  /** -ub physical batch: the compute buffer scales with it. 0 => auto (1024/512). */
  ub?: number;
  /** "linear"/"yarn" let ctx exceed the trained length; "none" clamps to it.
   * Without it the preview sizes a window the launch won't have. */
  ropeScaling?: string;
  /** Seed the estimate from the model's loaded command (the running variant)
   * instead of re-sizing the solo profile with defaults. */
  actual?: boolean;
  /** --parallel slot count. Each slot carries its own window over one shared -c
   * pool, so the sizer charges Parallel x the per-slot KV. */
  parallel?: number;
  /** Custom launch arguments, verbatim. The server folds their pins over the
   * other params (a pinned -c wins over ctx), so the panel shows the launch the
   * text describes instead of the one the sizer would have picked alone. */
  custom?: string;
  /** Projector placement the form holds: "gpu" charges its VRAM, "ram"/"none"
   * charge nothing. Undefined reads it off the saved cmd. */
  mmproj?: string;
  /** Strata form knobs (ctx and vram apply too); the rest are ignored there. */
  strataKv?: string;
  strataMtp?: string;
  strataSpec?: number;
  strataPrefill?: string;
  /** Where the n-gram table lives: "" engine decides, "disk" streamed, "ram". */
  ngramIo?: string;
  strataKvResident?: number;
}

// One token of a rendered launch command, with the provenance the editor needs
// to render it without diffing strings. Suppressed tokens are generated tokens
// a custom flag replaced; they are reported so the pane can strike them through.
export interface CmdToken {
  text: string;
  /** "runconfig" is Strata only: an engine flag its run config already had. */
  source: "generated" | "custom" | "runconfig";
  knob?: string;
  suppressed?: boolean;
  /** Strata only: this token starts a new block, headed with this text. */
  section?: string;
}

// One complaint from the launch-argument flag check. "unknown" means neither
// the flag table nor the selected backend's --help knows the flag, so the spawn
// will die; "unverified" means the probe could not run; "backend-missing" means
// the table has the flag but this build's help does not list it.
export interface CmdIssue {
  token: string;
  kind: "unknown" | "unverified" | "backend-missing" | string;
  message: string;
  suggestions?: string[];
}

// A rendered launch command in layers.
export interface PreviewLayers {
  /** The effective command (also returned as `cmd`). */
  effective: string;
  /** The command as plain text (Strata's preview also sets this). */
  cmd?: string;
  /** The command as the generator emitted it, no custom text. */
  generated: string;
  /** The user's text, unchanged. */
  custom?: string;
  /** Knobs the custom text sets, so the pane can say what it replaced. */
  ownedKnobs?: string[];
  tokens?: CmdToken[];
  /** Flag check results, table ∪ the selected backend's --help. */
  issues?: CmdIssue[];
}

// Render the full launch command for a candidate override (no persistence), in
// layers: what the generator emitted, what will actually run, and per-token
// provenance for the editor's read-only pane.
export async function previewCmd(
  model: string,
  override: ModelOverride,
): Promise<PreviewLayers> {
  const response = await fetch(
    `/api/models/${encodeURIComponent(model)}/preview`,
    {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(override),
    },
  );
  if (!response.ok) {
    throw new Error(
      `Failed to preview command: ${response.status} ${await response.text()}`,
    );
  }
  return await response.json();
}

export async function estimatePlan(
  model: string,
  p: EstimateParams,
): Promise<PlanEstimate> {
  const q = new URLSearchParams();
  if (p.ctx) q.set("ctx", String(p.ctx));
  if (p.kvK) q.set("kvK", p.kvK);
  if (p.kvV) q.set("kvV", p.kvV);
  if (p.kvInRam) q.set("kvInRam", "true");
  if (p.spec) q.set("spec", p.spec);
  if (p.kvSwa) q.set("kvSwa", p.kvSwa);
  if (p.kvKDraft) q.set("kvKDraft", p.kvKDraft);
  if (p.kvVDraft) q.set("kvVDraft", p.kvVDraft);
  if (p.vram) q.set("vram", String(p.vram));
  // Present = pinned, so 0 (every layer on GPU) must go out too; auto is undefined.
  if (p.cpuOffload != null) q.set("cpuOffload", String(p.cpuOffload));
  if (p.device) q.set("device", p.device);
  if (p.ctxCheckpoints != null)
    q.set("ctxCheckpoints", String(p.ctxCheckpoints));
  if (p.checkpointMinStep)
    q.set("checkpointMinStep", String(p.checkpointMinStep));
  if (p.ub) q.set("ub", String(p.ub));
  if (p.parallel) q.set("parallel", String(p.parallel));
  if (p.ropeScaling) q.set("ropeScaling", p.ropeScaling);
  if (p.actual) q.set("actual", "true");
  if (p.custom?.trim()) q.set("custom", p.custom);
  if (p.mmproj) q.set("mmproj", p.mmproj);
  if (p.strataKv) q.set("strataKv", p.strataKv);
  if (p.strataMtp) q.set("strataMtp", p.strataMtp);
  if (p.strataSpec) q.set("strataSpec", String(p.strataSpec));
  if (p.strataPrefill) q.set("strataPrefill", p.strataPrefill);
  if (p.ngramIo) q.set("ngramIo", p.ngramIo);
  if (p.strataKvResident) q.set("strataKvResident", String(p.strataKvResident));
  const response = await fetch(
    `/api/models/${encodeURIComponent(model)}/estimate?${q.toString()}`,
  );
  if (!response.ok) {
    throw new Error(
      `Failed to estimate plan: ${response.status} ${await response.text()}`,
    );
  }
  return await response.json();
}

// ---- Global settings (dashboard GPU-memory card) ----

export interface AppSettings {
  targetVramGB: number;
  vramOverheadGB: number;
  maxRamGB: number;
  ttlSec: number; // idle-eviction timeout baked into every model's ttl (0 = never)
  autoVram: boolean;
  overridden: boolean;
  defaults: {
    targetVramGB: number;
    vramOverheadGB: number;
    maxRamGB: number;
    ttlSec: number;
  };
  modelsRoot: string;
  categoryRoots: Record<string, string> | null;
  // Per-category LoRA folder; only "image" and "video" are meaningful. A missing
  // key falls back to advanced.loraDir, then to each model's own directory.
  loraDirs: Record<string, string> | null;
  slotCache: SlotCacheSettings;
  backends: BackendExes;
  backendList: BackendEntry[];
  guards: GuardSettings;
  guardsOverridden: boolean;
  advanced: AdvancedSettings;
  advancedDefaults: AdvancedSettings; // what the "restore defaults" button reverts to
  advancedOverridden: boolean;
  // Physical GPU ceiling, pooled across every INFERENCE-ELIGIBLE adapter. The
  // server owns this rather than the perf poll, because eligibility is policy
  // (an inference floor, and multiGpu off collapsing to one card) and the perf
  // stream is a flat sample history whose newest entry is an arbitrary device.
  gpu: GpuCapacity;
}

// GpuDevice mirrors one row of the server's eligible-adapter set. `integrated`
// marks an APU-style device: totalGB includes sharedTotalGB, which is system RAM
// the GPU allocates from, not a dedicated card's own memory.
export interface GpuDevice {
  index: number;
  name: string;
  totalGB: number;
  freeGB: number;
  integrated?: boolean;
  sharedTotalGB?: number;
  sharedFreeGB?: number;
}

// GpuCapacity mirrors the server's eligible-adapter set. Empty devices means
// telemetry has not answered yet, NOT "no GPU" - treat totalGB 0 as unknown and
// leave the form uncapped rather than clamping every field to zero.
export interface GpuCapacity {
  devices: GpuDevice[];
  totalGB: number;
  freeGB: number;
  multi: boolean; // more than one eligible adapter, with splitting enabled
}

// OOM guard + GPU-usage admission. 0/negative are real values here, not "unset":
// a 0 reserve admits into the raw leftovers, a 0-or-less minGpuFraction turns the
// admission floor off entirely. Saved via putGuards.
export interface GuardSettings {
  oomGuardEvict: boolean;
  oomGuardReserveGB: number;
  oomGuardGraceSec: number; // must be >= 1; the server rejects 0 (use oomGuardEvict to disable)
  minGpuFraction: number; // 0..1
  multiResident: boolean;
  // Split one model across every eligible GPU (-sm layer + --tensor-split).
  // Off pins every model to a single card.
  multiGpu: boolean;
}

// The advanced sizer knobs. GET always returns effective values (defaults
// included, never blank). On PUT, 0/"" means "unpin this one" - the server maps
// it back to nil so the computed default applies again; it never stores a zero.
export interface AdvancedSettings {
  computeBufFactor: number;
  visionOverheadGB: number;
  visionCtx: number;
  moeCtxTarget: number;
  maxParallelSlots: number;
  denseMinCtx: number;
  denseCtxLadder: number[];
  threads: number;
  healthCheckTimeout: number;
  kvQuant: string; // "" = auto; else f32|f16|bf16|q8_0|q5_1|q5_0|q4_1|q4_0
  loraDir: string; // "" = the image model's own folder

  minGpuVramGB: number; // smallest adapter that counts as inference VRAM (0 = default 3)
  // How a device's shared system-memory pool (AMD GTT) counts toward its budget:
  // "auto" = only for an integrated device whose dedicated memory is under the
  // floor, "on" = for any device, "off" = never. "" is auto.
  sharedMemory: string;
  // Allow an integrated device to be a split target beside a real card. An APU
  // with no other GPU gets the whole budget either way.
  poolIntegratedGpu: boolean;
}

// Backend executable paths (llama-server / sd-server / tts-server). Blank => the
// generate-file value / sibling default. Set a Vulkan/ROCm build here on AMD/Intel.
export interface BackendExes {
  serverExe: string;
  sdServerExe: string;
  ttsServerExe: string;
  asrServerExe: string;
}

// One row of the backend registry. kind ∈ llama | sd | tts | vllm | custom.
// Only llama/sd/tts currently feed model loading; extras persist for later wiring.
export interface BackendEntry {
  id: string;
  kind: string;
  name: string;
  path: string;
  default: boolean; // the auto-pick for this backend's model class
  // Set on a row the in-app installer owns: its path tracks whichever installed
  // build is active, so the editor shows it read-only and defers to the
  // installer above for version switching. Server-owned — a PUT ignores them.
  managed?: boolean;
  component?: string;
  version?: string;
  variant?: string;
  // NAME=VALUE lines set on every model launched with this backend (a fork's
  // GGML_* switches, a runtime toggle). A model's own env wins on a shared name.
  env?: string;
  // Set on a derived row: one installed build of a managed component, kept so a
  // model can pin a specific build. Hidden from the backend editor, which is why
  // the server re-attaches them on save.
  build?: boolean;
}

// On-disk slot KV persistence knobs (dashboard slot-KV section). Zero values
// fall back to the server defaults (30k tokens / 10 GB / 20 sessions).
export interface SlotCacheSettings {
  enable: boolean;
  path: string;
  minSaveTokens: number;
  maxDiskGB: number;
  maxSessions: number;
  maxIdleDays: number;
  // Fleet-wide switch for the preamble half (the shared system+tools seed minted
  // per agent). Sessions keep saving when this is off.
  preambleCaches: boolean;
}

export async function getSettings(): Promise<AppSettings> {
  const response = await fetch("/api/settings");
  if (!response.ok) {
    throw new Error(
      `Failed to load settings: ${response.status} ${await response.text()}`,
    );
  }
  return await response.json();
}

export async function putSettings(p: {
  targetVramGB: number;
  vramOverheadGB: number;
  maxRamGB: number;
  ttlSec: number;
}): Promise<void> {
  const response = await fetch("/api/settings", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(p),
  });
  if (!response.ok) {
    throw new Error(
      `Failed to save settings: ${response.status} ${await response.text()}`,
    );
  }
}

// "Start with the system" — OS-level (Windows Run key), not autogen config.
// All quartermaster installs share ONE registry entry, so `ownedByUs` false
// with `enabled` true means a different install owns login startup.
export interface AutostartStatus {
  supported: boolean;
  enabled: boolean;
  ownedByUs: boolean;
  ownerExe: string;
  ownerCmd: string;
  selfExe: string;
  selfCmd: string;
}

export async function getAutostart(): Promise<AutostartStatus> {
  const response = await fetch("/api/autostart");
  if (!response.ok) {
    throw new Error(
      `Failed to load autostart: ${response.status} ${await response.text()}`,
    );
  }
  return await response.json();
}

// Returns the fresh status on success. A 409 means another install owns the
// entry — the caller re-sends with takeover:true after the user confirms.
export async function putAutostart(
  enabled: boolean,
  takeover = false,
): Promise<AutostartStatus> {
  const response = await fetch("/api/autostart", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ enabled, takeover }),
  });
  const body = await response.json().catch(() => null);
  if (response.status === 409) {
    return body as AutostartStatus; // conflict: caller inspects ownerExe
  }
  if (!response.ok) {
    throw new Error(`Failed to save autostart: ${response.status}`);
  }
  return body as AutostartStatus;
}

export async function putBackends(list: BackendEntry[]): Promise<void> {
  const response = await fetch("/api/settings/backends", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(list),
  });
  if (!response.ok) {
    throw new Error(
      `Failed to save backends: ${response.status} ${await response.text()}`,
    );
  }
}

// Saves the OOM-guard + GPU-usage section. Sends only those fields: every other
// global setting is carried forward server-side (MergeSettingsPatch), so this
// cannot revert the memory or advanced sections.
export async function putGuards(p: GuardSettings): Promise<void> {
  const response = await fetch("/api/settings/guards", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(p),
  });
  if (!response.ok) {
    throw new Error(
      `Failed to save guard settings: ${response.status} ${await response.text()}`,
    );
  }
}

// Saves the advanced sizer knobs. Send 0/"" for a field to un-pin it.
export async function putAdvanced(p: AdvancedSettings): Promise<void> {
  const response = await fetch("/api/settings/advanced", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(p),
  });
  if (!response.ok) {
    throw new Error(
      `Failed to save advanced settings: ${response.status} ${await response.text()}`,
    );
  }
}

// Restores every advanced knob to its computed default, leaving the memory and
// guard sections untouched.
export async function resetAdvanced(): Promise<void> {
  const response = await fetch("/api/settings/advanced", { method: "DELETE" });
  if (!response.ok) {
    throw new Error(
      `Failed to reset advanced settings: ${response.status} ${await response.text()}`,
    );
  }
}

// --- Process-level settings (ports, remote access, updates, HF token) -------
//
// Separate from AppSettings above (which is the generated-config tuning) because
// these are consumed by the process at startup, not by the config generator.
// Saving one does NOT hot-reload: a bound socket cannot be moved, so the UI
// diffs `settings` against `running` to say what still needs a restart.

export interface ProcessSettings {
  listen: string;
  playgroundListen: string;
  adminAllow: string;
  adminHosts: string;
  adminOpen: boolean;
  watchModels: boolean;
  watchModelsIntervalSec: number;
  updateCheck: boolean;
  // Write-only: a GET never returns the token, only whether one is stored.
  hfToken?: string;
  hfTokenClear?: boolean;
  hfTokenSet: boolean;
}

export interface ProcessSettingsResponse {
  settings: ProcessSettings;
  // What this process actually started with. Anything that differs from
  // `settings` is saved-but-not-yet-live.
  running: {
    listen: string;
    playgroundListen: string;
    adminAllow: string;
    adminHosts: string;
    adminOpen: boolean;
    watchModels: boolean;
    watchModelsIntervalSec: number;
    updateCheck: boolean;
  };
  overridden: boolean;
  // HF_TOKEN is set in the environment, which wins over anything stored here.
  envToken: boolean;
}

export async function fetchProcessSettings(): Promise<ProcessSettingsResponse> {
  const response = await fetch("/api/settings/app");
  if (!response.ok) {
    throw new Error(`Failed to fetch app settings: ${response.status}`);
  }
  return response.json();
}

export async function putProcessSettings(p: ProcessSettings): Promise<void> {
  const response = await fetch("/api/settings/app", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(p),
  });
  if (!response.ok) {
    throw new Error(
      `Failed to save app settings: ${response.status} ${await response.text()}`,
    );
  }
}

export async function putSlotCache(p: SlotCacheSettings): Promise<void> {
  const response = await fetch("/api/settings/slotcache", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(p),
  });
  if (!response.ok) {
    throw new Error(
      `Failed to save slot-cache settings: ${response.status} ${await response.text()}`,
    );
  }
}

// Every Browse button asks the server for a NATIVE dialog first. 501 means none
// can reach this browser (headless server, or the dashboard open from another
// machine), and the web picker (lib/webPicker.ts) takes over. 204 is a cancel.
type PickOutcome = { path: string | null } | { web: true };

async function readPick(
  response: Response,
  what: string,
  allowWeb: boolean,
): Promise<PickOutcome> {
  if (response.status === 501 && allowWeb) return { web: true };
  if (response.status === 204) return { path: null };
  if (!response.ok) {
    throw new Error(`${what}: ${response.status} ${await response.text()}`);
  }
  const body = (await response.json()) as { path: string };
  return { path: body.path };
}

// A persisting folder pick: the server opens its dialog, or, on 501, is sent
// the path the web picker chose instead. Clearing never opens either.
async function pickAndStoreFolder(
  url: string,
  category: string,
  clear: boolean,
  what: string,
  web: WebPickRequest,
): Promise<string | null> {
  const post = (path?: string) =>
    fetch(url, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ category, clear, path }),
    });
  const out = await readPick(await post(), what, !clear);
  if (!("web" in out)) return out.path;
  const chosen = await openWebPicker(web);
  if (!chosen) return null;
  const stored = await readPick(await post(chosen), what, false);
  return "web" in stored ? null : stored.path;
}

// Sets the scan folder for one category from a folder dialog. With clear=true
// it skips the dialog and drops the category back to the shared models folder
// instead. Returns the stored path ("" after a clear), or null when the user
// cancelled.
export function pickModelsFolder(
  category: string,
  clear = false,
  start = "",
): Promise<string | null> {
  return pickAndStoreFolder(
    "/api/settings/root/pick",
    category,
    clear,
    "Failed to set models folder",
    { kind: "folder", title: `Scan folder (${category})`, start },
  );
}

// pickLoraFolder sets the per-category LoRA folder (settings.loraDirs[category])
// from a folder dialog, or clears it back to the fleet-wide default with
// clear=true. Returns the stored path ("" after a clear), or null when the user
// cancelled. Persists and regenerates, like pickModelsFolder.
export function pickLoraFolder(
  category: string,
  clear = false,
  start = "",
): Promise<string | null> {
  return pickAndStoreFolder(
    "/api/settings/loradir/pick",
    category,
    clear,
    "Failed to set LoRA folder",
    { kind: "folder", title: `LoRA folder (${category})`, start },
  );
}

// Opens a folder dialog and returns the chosen path (or null when cancelled).
// Unlike pickModelsFolder it does not persist: the caller binds the path into
// a form field.
export async function pickFolder(start = ""): Promise<string | null> {
  const response = await fetch("/api/pick-folder", { method: "POST" });
  const out = await readPick(response, "Folder picker failed", true);
  if (!("web" in out)) return out.path;
  return openWebPicker({ kind: "folder", title: "Select folder", start });
}

// Opens a file dialog to pick a backend executable. Returns the path, or null
// when cancelled; the caller then leaves the field as-is for manual typing.
export async function pickBackend(start = ""): Promise<string | null> {
  const response = await fetch("/api/settings/backend/pick", {
    method: "POST",
  });
  const out = await readPick(response, "File picker failed", true);
  if (!("web" in out)) return out.path;
  return openWebPicker({ kind: "backend", title: "Select backend executable", start });
}

// Opens a file dialog for a whitelisted kind (e.g. "template" for a .jinja
// chat template). Returns the path, or null when cancelled; the caller leaves
// the field for manual typing.
export async function pickFileOfKind(
  kind: string,
  start = "",
): Promise<string | null> {
  const response = await fetch(
    `/api/pick-file?kind=${encodeURIComponent(kind)}`,
    { method: "POST" },
  );
  const out = await readPick(response, "File picker failed", true);
  if (!("web" in out)) return out.path;
  return openWebPicker({ kind, title: "Select file", start });
}

// ---- Managed backend installs (Settings → Backends) ----
//
// The manager downloads an inference-server build from its upstream GitHub
// release, keeps several versions side by side, and registers the active one
// into the same backend registry hand-entered paths live in. Distinct from
// putBackends above, which only records a path the user typed.

export interface ManagedVariant {
  id: string;
  label: string;
  note?: string;
  available: boolean; // upstream publishes this flavour for this OS
}

export interface ManagedBuild {
  version: string;
  variant: string;
  exe: string;
  installedAt: string;
  sizeBytes: number;
  active: boolean; // the registry currently points here
  // Set when the build is on disk but cannot launch — nearly always an upstream
  // archive packaged without its GPU runtime. Without this the failure only ever
  // shows up as an unexplained "exited prematurely" at generation time.
  warning?: string;
}

export interface ManagedComponent {
  id: string;
  name: string;
  blurb: string;
  repo: string;
  kind: string; // "" => helper binary, installed but never registered
  // True for an engine Quartermaster can drive but not install, because upstream
  // ships no self-contained executable (vLLM publishes Python wheels). `setup`
  // is shown in place of the install controls.
  manual: boolean;
  setup?: string;
  supported: boolean;
  suggested: string; // variant preselected for this host's GPU
  variants: ManagedVariant[];
  installed: ManagedBuild[];
  active?: ManagedBuild;
  // False when some other registry row (usually a hand-entered backend set up
  // before this one) is the ★ auto-pick for the class, so installing this did
  // not change what Quartermaster actually launches. defaultOwner names it.
  isDefault: boolean;
  defaultOwner?: string;
  // The win came from being first of its class, not from a deliberate ★ — say
  // "used because it is first" rather than calling it the default.
  defaultImplicit?: boolean;
  // The group that competes for one ★ (llama and vllm are both "text").
  class?: string;
  // True for a repo the user added themselves: same install controls, plus edit
  // and stop-tracking.
  custom?: boolean;
}

export interface BackendJob {
  id: string;
  component: string;
  variant: string;
  version: string;
  phase:
    | "resolving"
    | "downloading"
    | "extracting"
    | "registering"
    | "done"
    | "error";
  asset?: string;
  downloaded: number;
  total: number;
  error?: string;
  // Installed, but the result cannot run; see ManagedBuild.warning.
  warning?: string;
  exe?: string;
  started: string;
  finished?: string;
}

export interface BackendCatalog {
  root: string;
  os: string;
  components: ManagedComponent[];
  jobs: BackendJob[];
  gpus: string[];
}

export interface BackendRelease {
  tag: string;
  name: string;
  publishedAt: string;
  prerelease: boolean;
  variants: string[]; // installable flavours in this release, on this OS
}

// Carries the HTTP status so callers can tell "this server has no backend
// manager" (501) apart from a real failure worth showing the user.
export class BackendApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

export async function getBackendCatalog(): Promise<BackendCatalog> {
  const response = await fetch("/api/backends/catalog");
  if (!response.ok) {
    throw new BackendApiError(
      response.status,
      `Failed to load the backend catalog: ${response.status} ${await response.text()}`,
    );
  }
  const catalog: BackendCatalog = await response.json();
  // Go marshals an empty slice as null unless it was allocated, and the UI walks
  // these lists unconditionally. Normalise once here so one nil slice on the
  // server can never blank the whole section.
  catalog.jobs ??= [];
  catalog.gpus ??= [];
  catalog.components ??= [];
  for (const comp of catalog.components) {
    comp.variants ??= [];
    comp.installed ??= [];
  }
  return catalog;
}

// Lists a component's upstream releases. Cached server-side for 10 minutes;
// refresh forces a fresh check ("check for updates").
export async function getBackendReleases(
  component: string,
  refresh = false,
): Promise<BackendRelease[]> {
  const url = `/api/backends/${encodeURIComponent(component)}/releases${refresh ? "?refresh=1" : ""}`;
  const response = await fetch(url);
  if (!response.ok) {
    throw new Error(
      `Failed to list releases: ${response.status} ${await response.text()}`,
    );
  }
  return await response.json();
}

// Starts a download+install and returns the job id; poll getBackendJobs for
// progress. version "" installs the newest stable release.
export async function installBackend(
  component: string,
  variant: string,
  version = "",
): Promise<string> {
  const response = await fetch("/api/backends/install", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ component, variant, version }),
  });
  if (!response.ok) {
    throw new Error(`Install failed: ${await response.text()}`);
  }
  const body = (await response.json()) as { jobId: string };
  return body.jobId;
}

export async function getBackendJobs(): Promise<BackendJob[]> {
  const response = await fetch("/api/backends/jobs");
  if (!response.ok) {
    throw new Error(`Failed to load install jobs: ${response.status}`);
  }
  return (await response.json()) ?? [];
}

// Points the registry at an already-installed build (switch build / roll back).
export async function activateBackend(
  component: string,
  version: string,
  variant: string,
): Promise<void> {
  const response = await fetch("/api/backends/activate", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ component, version, variant }),
  });
  if (!response.ok) {
    throw new Error(`Activation failed: ${await response.text()}`);
  }
}

// Makes a managed component the ★ auto-pick for its class, taking it from
// whichever registry row holds it now.
export async function makeBackendDefault(component: string): Promise<void> {
  const response = await fetch("/api/backends/default", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ component }),
  });
  if (!response.ok) {
    throw new Error(`Could not make it the default: ${await response.text()}`);
  }
}

// Deletes one installed build. The active build is refused (409) — activate
// another version first.
export async function uninstallBackend(
  component: string,
  version: string,
  variant: string,
): Promise<void> {
  const response = await fetch("/api/backends/uninstall", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ component, version, variant }),
  });
  if (!response.ok) {
    throw new Error(`Uninstall failed: ${await response.text()}`);
  }
}

// --- tracked backend repos ---
//
// A tracked source is a GitHub repo the built-in catalog doesn't know about,
// added by the user. The deliberate omission in these types is an asset regex:
// the user picks a real asset out of a real release and the server derives the
// pattern from it. `pattern` comes back read-only, purely so the editor can show
// what was derived; nothing in the UI ever sends one.

export interface BackendSourceVariant {
  id?: string;
  label: string;
  asset: string; // the example asset the user ticked
  pattern?: string; // derived server-side; display only
  extras?: string[]; // companion assets unpacked alongside (cudart zips etc.)
}

export interface BackendSource {
  id?: string;
  name: string;
  blurb?: string;
  repo: string;
  kind: string; // autogen backend kind — decides which models can use it
  exe: string; // executable to find inside the archive
  bare?: boolean; // the asset IS the executable, nothing to unpack
  allowPrerelease?: boolean;
  os?: string;
  tag?: string; // release the assets were picked from
  variants: BackendSourceVariant[];
}

export interface BackendSourceAsset {
  name: string;
  size: number;
  // The server's guess at whether this is a runnable build for this host; the
  // picker shows these first but lets you tick anything.
  recommended: boolean;
}

export interface BackendSourceAssets {
  repo: string;
  tag: string;
  hasStable: boolean;
  releases: BackendRelease[];
  assets: BackendSourceAsset[];
}

// What an install would download right now — the preview shown in place of the
// derived pattern, because a file name is something a user can actually judge.
export interface BackendResolved {
  component: string;
  variant: string;
  tag: string;
  asset?: string;
  error?: string;
  closest?: string; // nearest asset by name, when nothing matched
  score?: number;
}

export async function getBackendSources(): Promise<BackendSource[]> {
  const response = await fetch("/api/backends/sources");
  if (!response.ok) {
    throw new BackendApiError(
      response.status,
      `Failed to load tracked repos: ${await response.text()}`,
    );
  }
  return (await response.json()) ?? [];
}

// Lists one release's assets for the picker. Works on an untracked repo, which
// is what the add-a-repo form needs.
export async function getBackendSourceAssets(
  repo: string,
  tag = "",
  refresh = false,
): Promise<BackendSourceAssets> {
  const params = new URLSearchParams({ repo });
  if (tag) params.set("tag", tag);
  if (refresh) params.set("refresh", "1");
  const response = await fetch(`/api/backends/sources/assets?${params}`);
  if (!response.ok) {
    throw new BackendApiError(response.status, await response.text());
  }
  const body: BackendSourceAssets = await response.json();
  body.assets ??= [];
  body.releases ??= [];
  return body;
}

// Creates or updates a tracked repo. Send the picked asset names and the tag
// they came from; the server derives the match patterns.
export async function saveBackendSource(
  src: BackendSource,
): Promise<BackendSource> {
  const response = await fetch("/api/backends/sources", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(src),
  });
  if (!response.ok) {
    throw new BackendApiError(response.status, await response.text());
  }
  return await response.json();
}

// Stops tracking a repo. Refused (409) while builds from it are installed.
export async function deleteBackendSource(id: string): Promise<void> {
  const response = await fetch("/api/backends/sources/delete", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ id }),
  });
  if (!response.ok) {
    throw new BackendApiError(response.status, await response.text());
  }
}

export async function resolveBackendAsset(
  component: string,
  variant: string,
  version = "",
): Promise<BackendResolved> {
  const params = new URLSearchParams({ variant });
  if (version) params.set("version", version);
  const response = await fetch(
    `/api/backends/${encodeURIComponent(component)}/resolve?${params}`,
  );
  if (!response.ok) {
    throw new BackendApiError(response.status, await response.text());
  }
  return await response.json();
}

export async function resetSettings(): Promise<void> {
  const response = await fetch("/api/settings", { method: "DELETE" });
  if (!response.ok) {
    throw new Error(
      `Failed to reset settings: ${response.status} ${await response.text()}`,
    );
  }
}

export async function getCapture(id: number): Promise<ReqRespCapture | null> {
  try {
    const response = await fetch(`/api/captures/${id}`);
    if (response.status === 404) {
      return null;
    }
    if (!response.ok) {
      throw new Error(`Failed to fetch capture: ${response.status}`);
    }
    return await response.json();
  } catch (error) {
    console.error("Failed to fetch capture:", error);
    return null;
  }
}

// --- Slot KV-cache monitoring (Observe → KV Cache tab) ---

export interface KvCacheCounters {
  saves: number;
  restoreHits: number;
  restoreSeeds: number;
  misses: number;
  errors: number;
  confirmedReuses: number;
  confirmedMisses: number;
  cachedTokensSeen: number;
  preambleMints: number;
  preambleHits: number;
}

export interface KvCacheEvent {
  time: string;
  model: string;
  // llama-server slot the op targeted. 0 on single-slot models (the default),
  // so the UI only shows it when a model actually runs more than one slot.
  slot: number;
  op: string; // save | restore-hit | restore-seed | seed-pending | miss | error
  key: string;
  detail?: string;
  bytes?: number;
  tokens?: number;
  // Stable id of this event, used server-side to resolve `outcome` when the
  // confirming request finally lands.
  seq: number;
  // Set only on ops that load KV and then wait to see whether it was reused:
  // "pending" -> "reused" | "no-reuse" | "unconfirmed" (process died first).
  // A loaded file is not a hit; only `reused` is.
  outcome?: "pending" | "reused" | "no-reuse" | "unconfirmed";
}

export interface KvCacheFile {
  model: string;
  key: string;
  bytes: number;
  modAt: string;
  preamble?: string;
}

// KvCacheSlot is one live server slot and the conversation currently sitting on
// it - the view that makes a multi-slot model (--parallel N) legible.
export interface KvCacheSlot {
  model: string;
  slot: number;
  key: string;
  dirty: boolean; // has generated since its last save
  lastUsed: string;
  preamble?: string;
}

export interface KvCacheStats {
  enabled: boolean;
  dir?: string;
  maxBytes?: number;
  maxFiles?: number;
  diskBytes?: number;
  counters?: KvCacheCounters;
  files?: KvCacheFile[];
  preambleFiles?: KvCacheFile[];
  events?: KvCacheEvent[];
  slots?: KvCacheSlot[];
}

export async function fetchKvCache(): Promise<KvCacheStats | null> {
  try {
    const response = await fetch("/api/kvcache");
    if (!response.ok) throw new Error(`HTTP error! status: ${response.status}`);
    return await response.json();
  } catch (error) {
    console.error("Failed to fetch KV cache stats:", error);
    return null;
  }
}

// --- Prompt canonicalization monitoring (Context Management → Canonicalization) ---

export interface CanonCounters {
  seen: number;
  rewritten: number;
  bytesRemoved: number;
}

export interface CanonEvent {
  time: string;
  model: string;
  rule: string;
  bytes: number;
}

export interface CanonStats {
  counters?: CanonCounters;
  events?: CanonEvent[];
}

export async function fetchCanon(): Promise<CanonStats | null> {
  try {
    const response = await fetch("/api/canon");
    if (!response.ok) throw new Error(`HTTP error! status: ${response.status}`);
    return await response.json();
  } catch (error) {
    console.error("Failed to fetch canonicalization stats:", error);
    return null;
  }
}

// A request the server is still working on (the status rail's in-flight
// panel). model is absent until the request reaches the point where the server
// resolves it; has_body is false for a GET, or with captures off.
export interface InflightRequest {
  id: number;
  method: string;
  path: string;
  model?: string;
  started: string;
  has_body: boolean;
}

export async function fetchInflight(): Promise<InflightRequest[]> {
  try {
    const r = await fetch("/api/inflight");
    return r.ok ? await r.json() : [];
  } catch {
    return [];
  }
}

// null = it finished between the list and the click; the caller points at
// Activity instead.
export async function fetchInflightRequest(
  id: number,
): Promise<(InflightRequest & { capture: ReqRespCapture }) | null> {
  try {
    const r = await fetch(`/api/inflight/${id}`);
    return r.ok ? await r.json() : null;
  } catch {
    return null;
  }
}

export async function fetchPerformance(
  after?: string,
): Promise<PerformanceResponse | null> {
  try {
    const url = after
      ? `/api/performance?after=${encodeURIComponent(after)}`
      : "/api/performance";
    const response = await fetch(url);
    if (!response.ok) {
      throw new Error(`HTTP error! status: ${response.status}`);
    }
    return await response.json();
  } catch (error) {
    console.error("Failed to fetch performance data:", error);
    return null;
  }
}
