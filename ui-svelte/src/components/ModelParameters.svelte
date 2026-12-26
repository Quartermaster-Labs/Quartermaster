<script lang="ts">
  import {
    getModelConfig,
    putModelOverride,
    putModelDisplayName,
    deleteModelDisplayName,
    putDefaultVariants,
    resetModelOverride,
    estimatePlan,
    previewCmd,
    getSettings,
    pickFileOfKind,
    getModelLoras,
    listPromptEnhancers,
    listDetectedPromptEnhancers,
    type DetectedEnhancer,
    type LoraListing,
    type LoraRef,
    type ModelConfig,
    type ModelOverride,
    type ModelVariant,
    type PlanEstimate,
    type PreviewLayers,
    type StrataInfo,
    models,
  } from "../stores/api";
  import type { Model, PromptEnhancerInfo } from "../lib/types";
  import { baseKey } from "../lib/modelTable";
  import { modelCategory } from "../lib/modelUtils";
  import { get } from "svelte/store";
  import { onDestroy, onMount, tick, untrack, type Snippet } from "svelte";
  import { Copy, FolderOpen, Globe, Plus, Trash2, Undo2, X } from "lucide-svelte";
  import { copyVariant } from "../lib/variantCopy";
  import { tip } from "../lib/tooltip";
  import { askConfirm, notify } from "../lib/confirm";
  import { teleport } from "../lib/teleport";
  import { variantLabel } from "../lib/modelName";
  import { fitText } from "../lib/fit";
  import { gbText, mainCard, noParts, partsTotal, placeParts, splitOf } from "../lib/cards";
  import { cards, cardsInUse, planParts } from "../stores/cards";
  import { running } from "../stores/activity";
  import { modelTitle } from "../lib/modelName";
  import { takeOf } from "../stores/fit";
  import { wantPlan } from "../stores/plans";
  import { room } from "../lib/room";
  import { LLAMA, OTHER, SD, STRATA, clearFields, isOwn, onlyCtx, ownParams, paramTip, variantFacts, type Param } from "../lib/params";
  import KnobSlider from "./KnobSlider.svelte";
  import PlanBars from "./PlanBars.svelte";
  import MemoryBar from "./MemoryBar.svelte";
  import { latestSys } from "../stores/perf";
  import Menu from "./Menu.svelte";
  import LaunchArgsPanes from "./LaunchArgsPanes.svelte";
  import LaunchEnvPane from "./LaunchEnvPane.svelte";
  import Dialog from "./Dialog.svelte";
  import Select, { type SelectOption } from "./Select.svelte";
  import Combobox, { type ComboOption } from "./Combobox.svelte";
  import Toggle from "./Toggle.svelte";
  import { otherHoldersText } from "../stores/vram";
  import {
    backendServesClass,
    backendPickOptions,
    hideDuplicateBuildRows,
    isAudioCppBackend,
    isStrataBackend,
  } from "../lib/backends";
  import {
    IMG_SAMPLERS,
    fmtCtx,
    genDefaultNum,
    genDefaultSpec,
    hoistChatTemplate,
    hoistCms,
    knobTokens,
    lockedBool,
    noNoMmap,
    ctxTierName,
    parseCtx,
    resolveSpecs,
    specToggle,
  } from "./modelCmdForm";
  import { previewMismatch } from "../lib/previewCheck";

  interface Props {
    modelId: string | null;
    /** Where Save and Reset go: the page's first row. */
    actions?: HTMLElement;
    /** False while another of the page's tabs is in front. */
    actionsShown?: boolean;
    /** After a save, a rename or a reset: what the page shows about it is old. */
    onchanged?: () => void;
    /** Full model id of the row whose gear was clicked. Matched against the
     * resolved variant list to land on the right variant; the family base id
     * (no variant suffix) => the Default entry. */
    openForId?: string;
  }

  let { modelId, actions, actionsShown = true, onchanged, openForId = "" }: Props = $props();

  let loading = $state(false);
  let saving = $state(false);
  let saved = $state(false);
  let error = $state<string | null>(null);
  let savedTimer: ReturnType<typeof setTimeout> | undefined;
  let config = $state<ModelConfig | null>(null);

  // The advertised name; the id keeps routing, and variants take the name too.
  let nameDraft = $state("");
  async function commitName() {
    if (!modelId || !config) return;
    const next = nameDraft.trim();
    const cur = config.displayName ?? "";
    if (next === cur) return;
    saving = true;
    error = null;
    try {
      if (next === "") await deleteModelDisplayName(modelId);
      else await putModelDisplayName(modelId, next);
      // Not a re-read: that would drop edits not saved yet.
      config.displayName = next;
      onchanged?.();
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      saving = false;
    }
  }

  // Editable form state (mirrors ModelOverride; "" / 0 means inherit default).
  let ctx = $state<number>(8192);
  let ctxAuto = $state(true);
  let autoCtx = $state(0); // effective ctx the autogen sizer picked (parsed from -c in the launch cmd)
  let kvK = $state("");
  let kvV = $state("");
  let kvInRam = $state(false);
  // Target VRAM + offload are sliders with an "auto" toggle (auto => inherit the
  // global target / let the sizer pick the offload). vramTarget/cpuOffload hold
  // the slider position; the *Auto flags decide whether it's sent.
  let vramTarget = $state<number>(0);
  let vramAuto = $state(true);
  let cpuOffload = $state<number>(0);
  let cpuAuto = $state(true);
  // Model-wide placement: device "gpu" is stored as "" so existing configs stay unchanged.
  let device = $state<string>("gpu");
  let swapGroup = $state<string>("");
  const SWAP_GROUP_SEL = $derived<SelectOption[]>([
    { value: "", label: "auto", detail: "Follows the device" },
    { value: "gpu", label: "GPU (VRAM budget)" },
    { value: "cpu", label: "CPU (RAM budget)", disabled: device !== "cpu" },
  ]);
  let globalTargetGB = $state(0); // global VRAM budget; slider ceiling for vramTarget
  let spec = $state("");
  // Projector placement for this model's TEXT ids (default + ctx tiers + named
  // variants): "" / "ram" = host RAM, "gpu" = VRAM, "none" = no image input at
  // all. The -vision twin has its own pin on the reserved vision variant.
  let mmprojMode = $state("");
  // LoRA adapters bound into this model at spawn. A list rather than a single
  // path because llama-server accumulates --lora, and rather than free text in
  // extraArgs because the emitter has to resolve bare names against the LoRA
  // folder (and because --lora is Additive, a copy in extraArgs would ADD a
  // second adapter rather than correct the first).
  let loras = $state<LoraRef[]>([]);
  // What sits in the folder those bare names resolve against, fetched per model.
  // dir is carried so an empty or surprising list can say which folder it read;
  // with no LoRA folder configured the ladder ends at the model's OWN directory,
  // where the "adapters" on offer are really its base weights.
  let loraList = $state<LoraListing>({ dir: "", files: [] });
  // One suggestion list for every adapter row. Size is the detail line because
  // a folder of adapters is told apart by size far more often than by name.
  const loraSuggestions = $derived<ComboOption[]>(
    loraList.files.map((f) => ({ value: f.name, detail: `${f.sizeGB.toFixed(2)} GB` })),
  );
  // Boolean toggles. Stored as strings on the override ("" = default-on, "off" =
  // forced off); surfaced here as plain on/off checkboxes (auto state dropped).
  let reasoningOn = $state(true); // false => reasoningFmt "off"
  let preserveThinking = $state(true); // keep prior-turn <think> in history (needs reasoning on); default ON
  let reasoningBudget = $state<number | "">(""); // --reasoning-budget token cap; "" => no cap
  let flashOn = $state(true); // false => flashAttn "off"
  let mmapOn = $state(true); // false => mmap "off" (--no-mmap)
  // mmap inherit default: a blank ("") mmap override inherits the sizer's
  // placement choice, which shows as --no-mmap in the base launch args for
  // GPU-resident / expert-offloaded models. Used to render blank mmap checkboxes
  // (Default + variant tabs) truthfully instead of always-on.
  // ponytail: base cmd is the best available proxy — per-variant cmds aren't
  // fetched, so a variant with different offload than base can read stale.
  const mmapInheritOn = $derived(noNoMmap(config?.cmd ?? ""));
  // Per-variant launch cmds, keyed by variant name, fetched at load() (each
  // variant is its own served id "<base>-<name>"). Lets a blank variant mmap
  // checkbox read that variant's own placement default instead of the base's.
  let variantCmds = $state<Record<string, string>>({});
  // True when a variant's mmap checkbox should show checked: explicit override
  // wins; blank inherits from the variant's own cmd, falling back to the base
  // until that fetch lands.
  function variantMmapInherit(v: ModelVariant): boolean {
    const c = variantCmds[v.name];
    return c != null ? noNoMmap(c) : mmapInheritOn;
  }
  function variantMmapOn(v: ModelVariant): boolean {
    return v.mmap ? v.mmap !== "off" : variantMmapInherit(v);
  }

  // ---- Custom launch arguments own these controls ------------------------
  // When the custom text sets a knob, it wins at spawn and the form control
  // bound to that knob is ignored. The control says so instead of quietly
  // disagreeing: badge the flag, disable and dim it, and (toggles) show the
  // token's on/off. Read-only - the text stays the only editor.
  const customKnobs = (knobs: string | string[]) => knobTokens(cmdLayers?.tokens, knobs);
  const knobOwned = (knobs: string | string[]) => customKnobs(knobs).length > 0;
  const lockedToggle = (knobs: string | string[], on: string[] = [], off: string[] = []) => lockedBool(customKnobs(knobs)[0], on, off);

  let mlock = $state(false);
  let threads = $state<number | "">(""); // "" = global default
  let parallel = $state<number | "">(""); // "" = 1
  let ub = $state<number | "">(""); // "" = auto physical batch
  // DRY sampler (Default). dryOn drives on/off; values "" => generator default
  // (0.8 / 1.75 / 3).
  let dryOn = $state(false);
  let dryMultiplier = $state<number | "">("");
  let dryBase = $state<number | "">("");
  let dryAllowedLength = $state<number | "">("");
  // Speculative-decode sub-knobs (Default), emitted per spec backend; "" / false
  // => omit (llama-server default).
  let specDraftNMax = $state<number | "">(""); // draft-mtp; "" => 2
  let specDefault = $state(false);
  let specNgramSizeN = $state<number | "">("");
  let specNgramSizeM = $state<number | "">("");
  let specNgramMinHits = $state<number | "">("");
  // Advanced / power-user knobs (Default tab), one object to keep load/save compact.
  // Numeric fields hold "" (=inherit/omit) or a number; tri-states hold ""/"on"/"off".
  type AdvKnobs = {
    threadsBatch: number | ""; prio: number | ""; directIo: boolean; noOpOffload: boolean; noRepack: boolean;
    kvKDraft: string; kvVDraft: string; kvSwa: string; cacheReuse: number | ""; logVerbosity: number | ""; cacheRamMB: number | ""; cacheIdleSlots: string;
    swaFull: boolean; checkpointMinStep: number | ""; contextShift: string; specDraftNMin: number | "";
    slotPromptSimilarity: number | ""; ropeScaling: string; ropeScale: number | ""; ropeFreqBase: number | "";
    yarnOrigCtx: number | ""; splitMode: string; tensorSplit: string; mainGpu: number | ""; overrideTensor: string;
    chatTemplateFile: string; mmprojFile: string; ngramFile: string; ngramIo: string;
    listenPort: number | ""; concurrencyLimit: number | ""; stripParams: string; setParams: string;
    // Sampler defaults. "" => omit the flag (llama's default, or the arch
    // baseline for top-k/min-p); a number pins it, INCLUDING 0 — which is why
    // these round-trip through null rather than the 0-means-inherit convention
    // the knobs above use.
    temp: number | ""; topK: number | ""; topP: number | ""; minP: number | ""; presencePenalty: number | "";
  };
  function blankAdv(): AdvKnobs {
    return {
      threadsBatch: "", prio: "", directIo: false, noOpOffload: false, noRepack: false,
      kvKDraft: "", kvVDraft: "", kvSwa: "", cacheReuse: "", logVerbosity: "", cacheRamMB: "", cacheIdleSlots: "",
      swaFull: false, checkpointMinStep: "", contextShift: "", specDraftNMin: "",
      slotPromptSimilarity: "", ropeScaling: "", ropeScale: "", ropeFreqBase: "",
      yarnOrigCtx: "", splitMode: "", tensorSplit: "", mainGpu: "", overrideTensor: "",
      chatTemplateFile: "", mmprojFile: "", ngramFile: "", ngramIo: "", listenPort: "", concurrencyLimit: "", stripParams: "", setParams: "",
      temp: "", topK: "", topP: "", minP: "", presencePenalty: "",
    };
  }
  let adv = $state<AdvKnobs>(blankAdv());
  // adv object <-> ModelOverride's advanced fields.
  function advFromOverride(o: ModelOverride | null): AdvKnobs {
    return {
      threadsBatch: o?.threadsBatch || "", prio: o?.prio || "", directIo: o?.directIo ?? false,
      noOpOffload: o?.noOpOffload ?? false, noRepack: o?.noRepack ?? false,
      kvKDraft: o?.kvKDraft ?? "", kvVDraft: o?.kvVDraft ?? "", kvSwa: o?.kvSwa ?? "",
      cacheReuse: o?.cacheReuse || "", logVerbosity: o?.logVerbosity || "", cacheRamMB: o?.cacheRamMB || "", cacheIdleSlots: o?.cacheIdleSlots ?? "",
      swaFull: o?.swaFull ?? false, checkpointMinStep: o?.checkpointMinStep || "", contextShift: o?.contextShift ?? "",
      specDraftNMin: o?.specDraftNMin || "", slotPromptSimilarity: o?.slotPromptSimilarity || "",
      ropeScaling: o?.ropeScaling ?? "", ropeScale: o?.ropeScale || "", ropeFreqBase: o?.ropeFreqBase || "",
      yarnOrigCtx: o?.yarnOrigCtx || "", splitMode: o?.splitMode ?? "", tensorSplit: o?.tensorSplit ?? "",
      mainGpu: o?.mainGpu || "", overrideTensor: o?.overrideTensor ?? "",
      chatTemplateFile: o?.chatTemplateFile ?? "", mmprojFile: o?.mmprojFile ?? "",
      ngramFile: o?.ngramFile ?? "", ngramIo: o?.ngramIo === "disk" ? "" : (o?.ngramIo ?? ""),
      listenPort: o?.listenPort || "", concurrencyLimit: o?.concurrencyLimit || "",
      stripParams: o?.stripParams ?? "", setParams: o?.setParams ?? "",
      // `?? ""`, never `|| ""`: a saved 0 (greedy temp, min-p off) is a pin, and
      // `||` would silently read it back as "inherit".
      temp: o?.temp ?? "", topK: o?.topK ?? "", topP: o?.topP ?? "",
      minP: o?.minP ?? "", presencePenalty: o?.presencePenalty ?? "",
    };
  }
  function advToOverride(): Partial<ModelOverride> {
    const n = (v: number | "") => (v === "" ? 0 : Number(v));
    // Sampler defaults are nullable, so "inherit" is null rather than 0. Also
    // guards null/undefined explicitly: Svelte's number binding writes null for
    // an emptied input, and Number(null) is 0 — which here would silently pin
    // greedy sampling instead of clearing the field.
    const nn = (v: number | "" | null | undefined) =>
      v === "" || v == null || Number.isNaN(Number(v)) ? null : Number(v);
    return {
      threadsBatch: n(adv.threadsBatch), prio: n(adv.prio), directIo: adv.directIo,
      noOpOffload: adv.noOpOffload, noRepack: adv.noRepack, kvKDraft: adv.kvKDraft, kvVDraft: adv.kvVDraft, kvSwa: adv.kvSwa,
      cacheReuse: n(adv.cacheReuse), logVerbosity: n(adv.logVerbosity), cacheRamMB: n(adv.cacheRamMB), cacheIdleSlots: adv.cacheIdleSlots,
      swaFull: adv.swaFull, checkpointMinStep: n(adv.checkpointMinStep), contextShift: adv.contextShift,
      specDraftNMin: n(adv.specDraftNMin), slotPromptSimilarity: n(adv.slotPromptSimilarity),
      ropeScaling: adv.ropeScaling, ropeScale: n(adv.ropeScale), ropeFreqBase: n(adv.ropeFreqBase),
      yarnOrigCtx: n(adv.yarnOrigCtx), splitMode: adv.splitMode, tensorSplit: adv.tensorSplit,
      mainGpu: n(adv.mainGpu), overrideTensor: adv.overrideTensor,
      chatTemplateFile: adv.chatTemplateFile.trim(), mmprojFile: adv.mmprojFile.trim(),
      ngramFile: adv.ngramFile.trim(), ngramIo: adv.ngramIo,
      listenPort: n(adv.listenPort), concurrencyLimit: n(adv.concurrencyLimit),
      stripParams: adv.stripParams.trim(), setParams: adv.setParams.trim(),
      temp: nn(adv.temp), topK: nn(adv.topK), topP: nn(adv.topP),
      minP: nn(adv.minP), presencePenalty: nn(adv.presencePenalty),
    };
  }
  // Native open-file dialog for a path field (the dialog opens on the server
  // host — the operator's own machine for a local install). The kind is a
  // server-side whitelist key (pickfile_spec.go), never a filter built here.
  // Falls back to the web picker when no native dialog can reach this browser.
  // Returns null on cancel, leaving the field alone.
  async function browseFile(kind: string, apply: (path: string) => void, start = ""): Promise<void> {
    try {
      const picked = await pickFileOfKind(kind, start);
      if (picked) apply(picked);
    } catch {
      // picker failed — the field stays typable, no need to nag
    }
  }

  let unlisted = $state(false);
  let skip = $state(false);
  // Opt this model into on-disk slot KV persistence (--slot-save-path). OFF by
  // default: the global toggle only arms the feature, so a fleet doesn't start
  // strewing snapshots and preamble caches across every model that ever gets a
  // big prefill. Only takes effect when that master switch is also on.
  let slotCacheOn = $state(false);
  // The preamble half of the above: the shared system+tools KV minted once per
  // agent and reused as a seed. On by default for a model that opted in; turn it
  // off to keep conversation snapshots without the unprompted preamble files.
  let slotCachePreambleOn = $state(true);
  // Model-wide --ctx-checkpoints default; null => auto (sizer/llama default),
  // explicit (incl. 0) pins it. Variants inherit this unless they set their own.
  let ctxCheckpoints = $state<number | null>(null);
  // audio.cpp only: the --device pin. null => let the generator probe and pick
  // the first discrete GPU, which is what the iGPU-enumerates-first case needs.
  let audioDevice = $state<number | null>(null);
  // audio.cpp MiniMax only: "" auto, "native" or "f16".
  let audioWeightType = $state("");
  let variants = $state<ModelVariant[]>([]);
  // Per-model ctx tiers (32k/64k…), seeded from override.ctxVariants ints as
  // editable variant entries. On save, tiers that only set ctx collapse back to
  // ctxVariants ints; tiers given extra knobs promote to named variants.
  let ctxTiers = $state<ModelVariant[]>([]);
  // Fleet-wide default variants (e.g. game) shared by every model. Editable here
  // but saved globally; a snapshot detects edits so we only PUT when changed.
  let defaultVariants = $state<ModelVariant[]>([]);
  let origDefaultVariants = $state("");
  // Serialized form state as last loaded/saved, for the unsaved-changes guard.
  // "" = nothing loaded yet, which must not read as dirty.
  let origOverride = $state("");

  // Launch arguments, two panes (ui-svelte/launch-args.md): the user's text is
  // stored verbatim and never parsed back into fields, and the read-only pane
  // renders the composed command the server returns. Diffusion models compose
  // the same way, against sd-server's own flag table
  // (internal/autogen/flagtable_sd.go); only the audio and SAM forms still use
  // the old two-way box (cmdDraft), because their emitters still append
  // extraArgs verbatim.
  let customArgs = $state("");
  let customArgsOff = $state(false);
  let cmdLayers = $state<PreviewLayers | null>(null);
  let cmdDraft = $state("");
  let extraArgs = $state("");
  // Launch environment (NAME=VALUE lines), every model kind.
  let env = $state("");

  // --- Backend selection (per-model) ---
  // backend = the registry entry id ("" => auto-pick the class default). vllm
  // knobs apply only when the selected backend's kind is "vllm".
  let backend = $state("");
  let vllmGpuUtil = $state<number | "">("");
  let vllmTensorParallel = $state<number | "">("");
  let vllmTokenizer = $state("");
  let vllmToolParser = $state("");
  // Strata knobs (config.strata set). Blank / "" = Auto, which is the value QM
  // launches with today (config.strata carries it for the Auto labels).
  let strataKv = $state("");
  let strataMtpOff = $state(false);
  let strataSpec = $state("");
  let strataPrefill = $state("");
  let strataRamKeepGiB = $state<number | "">("");
  // The n-gram table on Strata keeps "disk" distinct from "": disk forces
  // --ple-io direct, blank leaves the engine's own residency policy (which may
  // pick RAM). The llama form's adv.ngramIo folds the two together.
  let strataPleIo = $state("");
  // KV streaming window (--kv-resident): "" = the run config's own, "-1" = off,
  // else the cells of each attention layer kept in VRAM.
  let strataKvResident = $state("");
  const STRATA_KV_WINDOWS = [20480, 32768, 65536];
  function strataKvStreamLabel(n: number): string {
    return n > 0 ? `${fmtCtx(n)} in VRAM` : "off";
  }
  function strataKvStreamOpts(now: string, detail: string): SelectOption[] {
    return [
      { value: "", label: now, detail },
      { value: "-1", label: "off", detail: "All of it in VRAM" },
      ...STRATA_KV_WINDOWS.map((n) => ({ value: String(n), label: `${fmtCtx(n)} in VRAM` })),
    ];
  }
  // vLLM's built-in --tool-call-parser names (`vllm serve --help=tool-call-parser`).
  // Suggestions only: a --tool-parser-plugin registers names no list can know.
  const VLLM_TOOL_PARSERS: ComboOption[] = [
    { value: "none", detail: "No tool calling; requests with tools are rejected" },
    ...["apertus", "cohere_command3", "cohere_command4", "deepseek_v3", "deepseek_v31", "deepseek_v32", "deepseek_v4",
      "ernie45", "functiongemma", "gemma4", "gigachat3", "glm45", "glm47", "granite", "granite-20b-fc", "granite4",
      "hermes", "hunyuan_a13b", "hy_v3", "internlm", "jamba", "kimi_k2", "lfm2", "llama3_json", "llama4_json",
      "llama4_pythonic", "longcat", "mimo", "minicpm5", "minimax_m2", "minimax_m3", "mistral", "olmo3", "openai",
      "phi4_mini_json", "poolside_v1", "pythonic", "qwen3_coder", "qwen3_xml", "seed_oss", "step3", "step3p5", "xlam",
    ].map((value) => ({ value })),
  ];

  // --- Image (diffusion / sd-server) fields. Only used when config.isImage. ---
  // Component paths (external VAE + text encoders); "" => omit the flag.
  let vaePath = $state("");
  let clipLPath = $state("");
  let clipGPath = $state("");
  let t5Path = $state("");
  let textEncoderPath = $state("");
  // Placement: offload is tri-state (auto/on/off); the rest default-on ("" => on,
  // "off" => omit the flag), surfaced as plain on/off checkboxes.
  let offloadToCpu = $state(""); // "" auto | "on" | "off"
  let teOnCpu = $state(""); // "" on | "off"
  let vaeOnCpu = $state(""); // "" gpu (default) | "on" cpu
  let vaeTiling = $state(""); // "" on | "off"
  // Video-only: emitted only for a model the backend scan called a video DiT,
  // so on an image model these are inert whatever they read.
  let temporalTiling = $state(""); // "" on | "off"
  let streamLayers = $state(""); // "" on | "off"
  let diffusionFa = $state(""); // "" on | "off"
  // Reference edit: does this model take its source image as an edit reference
  // (extra conditioning tokens) rather than an img2img base? Not detectable from
  // the weights - a base and an edit checkpoint have identical tensor shapes.
  let refEdit = $state(""); // "" auto (name detection) | "on" | "off"
  // Prompt enhancer: the id of a settings-wide promptEnhancers entry this model
  // hands its prompt to before rendering. "" => none. The options come from
  // Settings, not from the catalog, because an enhancer is only usable once its
  // fixed system prompt has been configured there.
  let promptEnhancer = $state("");
  // The img2img half. Qwen ships PE-T2I and PE-I2I as a pair: one composes a
  // scene from nothing, the other rewrites an instruction about a picture that
  // already exists. Left empty, the text one covers both directions.
  let promptEnhancerEdit = $state("");
  let enhancerOptions = $state<PromptEnhancerInfo[]>([]);
  // The enhancers the server RECOGNISED BY NAME in the catalog. Suggestions, not
  // a filter: the fields below stay free text.
  let detectedEnhancers = $state<DetectedEnhancer[]>([]);
  // This model's own system prompt per direction, pasted in through the dialog
  // below. Overrides the Settings row's, because one rewriter serves checkpoints
  // that want very different output and the prompt is written for the target.
  let promptEnhancerPrompt = $state("");
  let promptEnhancerEditPrompt = $state("");
  // "" => the prompt dialog is closed; otherwise the direction being edited.
  let promptDialogDir = $state<"" | "t2i" | "i2i">("");
  let promptDraft = $state("");

  // Generation defaults baked into the launch cmd; "" => sd-server default.
  let defaultSteps = $state<number | "">("");
  let defaultCfg = $state<number | "">("");
  let defaultSampler = $state("");
  let defaultWidth = $state<number | "">("");
  let defaultHeight = $state<number | "">("");
  let defaultFrames = $state<number | "">("");
  let defaultFps = $state<number | "">("");
  let audioVaePath = $state("");

  // The Settings row the typed id resolves to, or undefined. Free text, NOT a
  // dropdown: the enhancer id is just a string the chat request is made with,
  // so restricting it to a list would be a UI-invented rule the server does not
  // have. The combobox suggests the configured ones; anything else is allowed.
  const enhancerMatch = $derived(
    enhancerOptions.find((e) => e.model.toLowerCase() === promptEnhancer.trim().toLowerCase()),
  );
  const enhancerEditMatch = $derived(
    enhancerOptions.find((e) => e.model.toLowerCase() === promptEnhancerEdit.trim().toLowerCase()),
  );

  // Does the typed id name a model this install actually serves? A Settings row
  // and a system prompt say nothing about that, and an id that resolves to
  // nothing fails only later, at the Enhance button, as a bare 404 from the
  // composer - far from the field that caused it. Still a warning and not a
  // block: naming a model you are about to install is a legitimate thing to do.
  function enhancerMissing(id: string): boolean {
    const v = id.trim().toLowerCase();
    if (!v || v === ENHANCER_NONE) return false;
    return !$models.some((m) => m.id.toLowerCase() === v);
  }
  // The mistake this catches in practice is a TRUNCATED id: the catalog names a
  // model by family plus quant, and "gemma-4-e2b-it-qat" looks complete next to
  // "gemma-4-e2b-it-qat-ud-q4_k_xl". So prefer a prefix hit, and offer it as a
  // one-click fix rather than as prose.
  function enhancerDidYouMean(id: string): string {
    const v = id.trim().toLowerCase();
    if (!v) return "";
    const ids = $models.map((m) => m.id);
    return (
      ids.find((m) => m.toLowerCase().startsWith(v)) ?? ids.find((m) => m.toLowerCase().includes(v)) ?? ""
    );
  }
  const textMissing = $derived(enhancerMissing(promptEnhancer));
  const editMissing = $derived(enhancerMissing(promptEnhancerEdit));

  // The enhancer detection pairs on the image model's base key, the same key the
  // model table groups quants under, so every quant of a checkpoint finds the
  // enhancer published beside it. Separators are folded first: publishers mix
  // "-", "_" and " " and the Go side folds them too.
  const modelFamily = $derived(baseKey((modelId ?? "").toLowerCase().replace(/[_ ]/g, "-")));
  // What the server WOULD fill in for a field left empty (autogen does the same
  // resolution at generate time; this only mirrors it so the user can see it).
  const autoText = $derived(
    detectedEnhancers.find((d) => d.imageModel === modelFamily && d.direction !== "i2i")?.model ??
      "",
  );
  const autoEdit = $derived(
    detectedEnhancers.find((d) => d.imageModel === modelFamily && d.direction === "i2i")?.model ??
      "",
  );

  // Configured rows first, then anything detected that is not already one of
  // them. A detection with no direction in its name is offered for both fields,
  // since that is exactly what "we cannot tell" means.
  // An enhancer is a CHAT model: text in, text out. Everything else in the
  // catalog answers on some other route entirely (a diffusion sampler, a TTS
  // engine), so offering it here could only ever produce a request its backend
  // cannot serve. modelCategory is the app's own bucketing, reused rather than
  // re-derived: a second capability ladder here would drift from the one the
  // Models tab sections by. A reranker is the one thing it buckets as "llm"
  // that cannot hold a conversation, so it is dropped by name.
  function isChatModel(m: Model): boolean {
    return modelCategory(m) === "llm" && !m.capabilities?.reranker;
  }

  function enhancerSuggestions(dir: "t2i" | "i2i"): ComboOption[] {
    // detail, not a second column: the id IS the value, so a label that merely
    // repeats it would be noise. Drop it in that case.
    const out: ComboOption[] = enhancerOptions.map((e) => ({
      value: e.model,
      detail: e.name && e.name !== e.model ? e.name : undefined,
      group: "Configured enhancers",
    }));
    const have = new Set(out.map((o) => o.value.toLowerCase()));
    for (const d of detectedEnhancers) {
      if (have.has(d.model.toLowerCase()) || (d.direction && d.direction !== dir)) continue;
      have.add(d.model.toLowerCase());
      out.push({
        value: d.model,
        detail: d.imageModel ? `beside ${d.imageModel}` : undefined,
        group: "Detected",
      });
    }
    // The rest of the catalog, last. This field takes a plain model id and any
    // chat model is a legal one, so leaving the catalog out meant typing an id
    // from memory - and an id carries its quant, so a remembered one comes out
    // truncated ("gemma-4-e2b-it-qat" for "gemma-4-e2b-it-qat-ud-q4_k_xl") and
    // 404s at the Enhance button. Offering them is what stops that being typed
    // in the first place.
    for (const m of $models) {
      if (have.has(m.id.toLowerCase()) || !isChatModel(m)) continue;
      have.add(m.id.toLowerCase());
      const bits = [m.name && m.name !== m.id ? m.name : "", m.capabilities?.vision ? "vision" : ""];
      out.push({ value: m.id, detail: bits.filter(Boolean).join(" · ") || undefined, group: "Catalog" });
    }
    return out;
  }
  const suggestT2I = $derived(enhancerSuggestions("t2i"));
  const suggestI2I = $derived(enhancerSuggestions("i2i"));

  // "none" is a real value, not a blank: with detection filling an empty field,
  // clearing the box would otherwise be undone by the next regeneration and
  // there would be no way at all to say no.
  const ENHANCER_NONE = "none";
  const textDisabled = $derived(promptEnhancer.trim().toLowerCase() === ENHANCER_NONE);
  const editDisabled = $derived(promptEnhancerEdit.trim().toLowerCase() === ENHANCER_NONE);

  function openPromptDialog(dir: "t2i" | "i2i") {
    promptDraft = dir === "t2i" ? promptEnhancerPrompt : promptEnhancerEditPrompt;
    promptDialogDir = dir;
  }
  function savePromptDialog() {
    if (promptDialogDir === "t2i") promptEnhancerPrompt = promptDraft;
    else promptEnhancerEditPrompt = promptDraft;
    promptDialogDir = "";
  }

  const imageMode = $derived(config?.isImage ?? false);
  // A video DiT takes the same form as a still, minus two knobs: the emitter
  // gates --stream-layers and --temporal-tiling on vid.is(), so on an image
  // model they cannot reach the command line at all. They used to render
  // regardless, and because "" means auto they painted as ON, which reads as
  // "this still image model is streaming its layers". Hide them instead.
  const videoMode = $derived(config?.isVideo ?? false);
  // Qwen3-TTS talker (tts-server): minimal form, no KV/ctx/spec/estimate. The
  // talker + codec are tiny and fully resident; voice/temperature are per-request.
  const audioMode = $derived(config?.isAudio ?? false);
  // SAM segmentation (sam3_server): minimal form, no KV/ctx/spec/estimate. Only
  // launch knobs are the backend pick + extraArgs + listing toggles; box/point
  // prompts are per-request (/v1/segment). CPU vs GPU is auto (VRAM-aware) or
  // pinned via extraArgs --no-gpu.
  const samMode = $derived(config?.isSam ?? false);
  // TRELLIS.2 image-to-mesh (trellis2-server): minimal form, no KV/ctx/spec/
  // estimate. The server streams its checkpoints through a bounded GPU stage
  // cache and takes the source image per request, so the launch flags are the
  // backend pick, the cache budget (emitted by autogen) and extraArgs.
  const threeDMode = $derived(config?.is3d ?? false);
  // Strata (MoE experts streamed from host RAM): no gguf, a run config instead.
  // Its own form (no llama knobs, but its own variants: each is served as
  // <id>-<name> and inherits what it leaves blank) and its own estimate split:
  // fixed weights, KV, MTP head, scratch, and an elastic expert cache that
  // takes the rest of the budget. See internal/autogen/strata.md.
  const strataMode = $derived(!!config?.strata);
  // What a Strata "Prompt chunk" left on Auto launches with at this window and
  // slot count: the server's strataPrefillFor, mirrored so the placeholder
  // follows the context field instead of the run config's window.
  function strataAutoPrefill(st: StrataInfo, window: number, slots: number): string {
    if (st.prefillLong && st.prefillLongCells && window * Math.max(slots, 1) > st.prefillLongCells) return st.prefillLong;
    return st.prefill;
  }
  const strataWindow = $derived(ctxAuto ? autoCtx : Number(ctx));
  const strataSlots = $derived(parallel === "" ? 1 : Number(parallel));
  // Draft tokens per step when the knob is on Auto: the MTP default with the
  // head on, else the run config's own --spec.
  const strataAutoSpec = $derived(
    config?.strata ? (config.strata.hasMtp && !strataMtpOff ? config.strata.mtpSpec : config.strata.spec) : 0,
  );
  // What the slot knob means on Auto: the run config's own count, one at a time
  // when it sets none.
  const strataAutoParallel = $derived(
    config?.strata && config.strata.parallel > 1 ? String(config.strata.parallel) : "1",
  );
  // Which speech engine this model runs on. The two are not interchangeable
  // (TTS.cpp reads Kokoro/Parler/Orpheus ggufs, qwentts.cpp reads a talker +
  // paired codec), so the form blurb must not claim the wrong one.
  const ttscppMode = $derived(audioMode && /(^|\s)--model-path(\s|=)/.test(config?.cmd ?? ""));

  // Backends compatible with this model, the selected one's kind, and whether it
  // is vllm (drives which knobs apply). Empty registry => no picker shown.
  // The server names the class (it knows which emitter ran); the form flags are
  // only a fallback for an older backend, and they can't tell TTS from ASR.
  const modelClass = $derived(
    config?.class || (imageMode ? "image" : audioMode ? "tts" : samMode ? "segment" : threeDMode ? "3d" : "llm"),
  );
  // backendServesClass, not an equality test against the row's group: audio.cpp
  // is filed under "Audio" but serves tts AND asr, so an equality test hid it
  // from the picker on exactly the models it can run.
  //
  // The second half of the filter splits the speech classes by ENGINE, mirroring
  // what autogen does when it resolves: an audio.cpp model sees audio.cpp rows
  // only (onlyAudioCpp) and every other model sees everything else
  // (withoutAudioCpp), because the two formats are mutually unreadable. Offering
  // a pin the resolver is going to ignore is worse than offering nothing.
  const audioCppMode = $derived(config?.isAudioCpp ?? false);
  const classBackends = $derived(
    hideDuplicateBuildRows(
      (config?.backends ?? []).filter(
        // Strata is filed as an LLM engine but cannot read a gguf (autogen
        // refuses the pin, errStrataGguf), so it is never offered here.
        (b) =>
          backendServesClass(b.kind, modelClass) &&
          isAudioCppBackend(b.kind) === audioCppMode &&
          !isStrataBackend(b.kind),
      ),
      backend,
    ),
  );
  const selectedKind = $derived(classBackends.find((b) => b.id === backend)?.kind ?? "");
  // The one registry row that serves a Strata model: the install its run config
  // belongs to (the server names it), else the first Strata row for an older
  // server that does not.
  const strataBackendRow = $derived(
    (config?.backends ?? []).find((b) => !!config?.strata?.backend && b.id === config.strata.backend) ??
      (config?.backends ?? []).find((b) => isStrataBackend(b.kind)),
  );

  // Why the picker is missing the OTHER speech engine. The filter above is a
  // hard partition by weight format, so on a box that has the same voice in
  // both formats (Qwen3-TTS ships as a qwentts.cpp gguf AND as an audio.cpp
  // package) the dropdown looks arbitrarily short with nothing saying why.
  // Only audio classes split this way; every other class has one format.
  const audioEngineNote = $derived(
    !(modelClass === "tts" || modelClass === "asr")
      ? ""
      : audioCppMode
        ? "These weights are an audio.cpp package, which no other speech engine can read, so only audio.cpp is listed."
        : "audio.cpp is not listed: it reads only its own packaged GGUFs, and these weights are in another engine's format. The audio.cpp build of a model is a separate download in Discover.",
  );
  const isVllm = $derived(selectedKind === "vllm");


  // Placeholder for an empty sampler box: what this model launches with today,
  // falling back to llama-server's own default when the flag isn't emitted at
  // all. Explicit `=== ""` rather than `||` — the arch baseline emits --min-p 0,
  // and a falsy test would advertise 0.05 on exactly the models that have one.
  function samplerPlaceholder(flag: string, llamaDefault: number): string {
    const v = genDefaultNum(config, flag);
    return String(v === "" ? llamaDefault : v);
  }

  // Re-render the launch command from the active entry (Default or the selected
  // variant), debounced. Skipped until the model config has loaded.
  let cmdTimer: ReturnType<typeof setTimeout> | undefined;
  $effect(() => {
    const deps = [
      config, selectedVariant,
      ctx, ctxAuto, kvK, kvV, kvInRam, spec, reasoningOn, reasoningBudget, preserveThinking, flashOn, mmapOn, mlock, threads, parallel, ub, vramTarget, vramAuto, cpuOffload, cpuAuto, device, swapGroup, customArgs, customArgsOff, ctxCheckpoints, audioDevice, audioWeightType,
      dryOn, dryMultiplier, dryBase, dryAllowedLength, specDraftNMax, specDefault, specNgramSizeN, specNgramSizeM, specNgramMinHits,
      vaePath, clipLPath, clipGPath, t5Path, textEncoderPath, offloadToCpu, teOnCpu, vaeOnCpu, vaeTiling, diffusionFa,
      temporalTiling, streamLayers,
      defaultSteps, defaultCfg, defaultSampler, defaultWidth, defaultHeight, defaultFrames, defaultFps, audioVaePath,
      strataKv, strataMtpOff, strataSpec, strataPrefill, strataRamKeepGiB, strataPleIo, strataKvResident, env, slotCacheOn, mmprojMode,
      selectedV?.ctx, selectedV?.kvK, selectedV?.kvV, selectedV?.kvInRam, selectedV?.spec,
      selectedV?.reasoningFmt, selectedV?.flashAttn, selectedV?.mmap, selectedV?.mlock,
      selectedV?.threads, selectedV?.parallel, selectedV?.ub, selectedV?.vramTargetGB,
      selectedV?.cpuOffload, selectedV?.ctxCheckpoints, selectedV?.dry, selectedV?.customArgs, selectedV?.preserveThinking,
      selectedV?.dryMultiplier, selectedV?.dryBase, selectedV?.dryAllowedLength,
      selectedV?.specDraftNMax, selectedV?.specDefault, selectedV?.specNgramSizeN, selectedV?.specNgramSizeM, selectedV?.specNgramMinHits,
      // Advanced knobs (Default via adv, variant via selectedV) — deep-read so any
      // nested change re-renders the launch-command preview.
      JSON.stringify(adv), JSON.stringify(selectedV), JSON.stringify(loras),
    ];
    void deps;
    if (!config || !modelId) return;
    const ov = selectedV ? variantToOverride(selectedV) : buildOverride();
    clearTimeout(cmdTimer);
    cmdTimer = setTimeout(async () => {
      try {
        const layers = await previewCmd(modelId!, ov);
        // A Strata preview carries tokens tagged by source but no flag check
        // (no flag table) and no ownership: see LaunchArgsPanes' strata prop.
        cmdLayers = layers;
        cmdDraft = layers.effective;
      } catch {
        /* leave the last good command in the box */
      }
    }, 150);
  });

  // Resolve one inheriting free-form string knob the same way autogen does
  // (internal/autogen/inherit.go): blank inherits the model-wide value, the
  // literal "none" forces the knob off, anything else pins. Kept in sync by
  // hand — the preview must render the command the generator will emit, and a
  // plain `||` chain would show `--chat-template-file none`.
  const NONE_SENTINEL = "none";
  const isNone = (v: string | undefined): boolean => (v ?? "").trim().toLowerCase() === NONE_SENTINEL;
  function inheritStr(variant: string | undefined, model: string | undefined): string {
    const v = (variant ?? "").trim();
    if (v === "") return model ?? "";
    if (v.toLowerCase() === NONE_SENTINEL) return "";
    return variant ?? "";
  }

  // The window and VRAM target a variant launches with; 0 = the sizer's pick. The
  // reserved "vision" variant IS the model's own twin, so the generator starts it
  // from the model's pins, or a VL model's short image-chat window. Every other
  // named variant is sized on its own.
  function twinSize(v: ModelVariant): { ctx: number; vram: number } {
    const twin = v.name === "vision";
    return {
      ctx: Number(v.ctx) || (twin && (ctxAuto ? config?.visionCtx : Number(ctx))) || 0,
      vram: Number(v.vramTargetGB) || (twin && !vramAuto ? Number(vramTarget) : 0) || 0,
    };
  }

  // A named variant INHERITS the model-wide override (the Default tab) and layers
  // its own non-blank fields on top — same as the generate path. So the preview
  // override is the base merged with the variant's set fields, NOT a standalone
  // render. unlisted/variants stay variant-local (never inherited).
  function variantToOverride(v: ModelVariant): ModelOverride {
    // Image variants inherit the model-wide base (component paths + placement) and
    // override only their preset; preview merges base + variant so the cmd is real.
    if (imageMode) {
      const base = buildOverride();
      return {
        ...base,
        vaePath: inheritStr(v.vaePath, base.vaePath),
        clipLPath: inheritStr(v.clipLPath, base.clipLPath),
        clipGPath: inheritStr(v.clipGPath, base.clipGPath),
        t5Path: inheritStr(v.t5Path, base.t5Path),
        textEncoderPath: inheritStr(v.textEncoderPath, base.textEncoderPath),
        audioVaePath: inheritStr(v.audioVaePath, base.audioVaePath),
        offloadToCpu: v.offloadToCpu || base.offloadToCpu,
        teOnCpu: v.teOnCpu || base.teOnCpu,
        vaeOnCpu: v.vaeOnCpu || base.vaeOnCpu,
        vaeTiling: v.vaeTiling || base.vaeTiling,
        temporalTiling: v.temporalTiling || base.temporalTiling,
        streamLayers: v.streamLayers || base.streamLayers,
        diffusionFa: v.diffusionFa || base.diffusionFa,
        vramTargetGB: v.vramTargetGB || base.vramTargetGB,
        threads: v.threads || base.threads,
        defaultSteps: v.defaultSteps || base.defaultSteps,
        defaultCfg: v.defaultCfg || base.defaultCfg,
        defaultSampler: v.defaultSampler || base.defaultSampler,
        defaultWidth: v.defaultWidth || base.defaultWidth,
        defaultHeight: v.defaultHeight || base.defaultHeight,
        defaultFrames: v.defaultFrames || base.defaultFrames,
        defaultFps: v.defaultFps || base.defaultFps,
        extraArgs: inheritStr(v.extraArgs, base.extraArgs),
        customArgs: "",
        unlisted: v.unlisted ?? false,
        variants: [],
      };
    }
    // A Strata variant is served as its own model (<id>-<name>) and inherits
    // every Strata knob it leaves blank/0 (strataMtp: "" inherits, "off" turns
    // the head off). The llama fields never reach its engine, so they stay at
    // the base's.
    if (strataMode) {
      const base = buildOverride();
      return {
        ...base,
        ctx: v.ctx || base.ctx || 0,
        vramTargetGB: v.vramTargetGB || base.vramTargetGB || 0,
        parallel: v.parallel || base.parallel || 0,
        strataKv: v.strataKv || base.strataKv || "",
        strataMtp: v.strataMtp || base.strataMtp || "",
        strataSpec: v.strataSpec || base.strataSpec || 0,
        strataPrefill: (v.strataPrefill ?? "").trim() || base.strataPrefill || "",
        strataRamKeepGiB: v.strataRamKeepGiB || base.strataRamKeepGiB || 0,
        ngramIo: v.ngramIo || base.ngramIo || "",
        strataKvResident: v.strataKvResident || base.strataKvResident || 0,
        // Blank inherits the model's text (unless it is switched off), "none"
        // drops it.
        customArgs: inheritStr(v.customArgs, base.customArgsOff ? "" : base.customArgs),
        customArgsOff: false,
        slotCache: v.slotCache ?? base.slotCache ?? false,
        // variant-local: never inherited from the base.
        unlisted: v.unlisted ?? false,
        skip: false,
        variants: [],
        ctxVariants: [],
      };
    }
    const base = buildOverride();
    return {
      ...base,
      // Window, budget, offload and checkpoints are the variant's own or automatic:
      // generate.go never takes these four from the model (the vision twin aside, see twinSize).
      ctx: twinSize(v).ctx,
      kvK: v.kvK || base.kvK || "",
      kvV: v.kvV || base.kvV || "",
      // A variant can only turn these switches on: generate.go ORs them with the model's.
      kvInRam: v.kvInRam || base.kvInRam || false,
      vramTargetGB: twinSize(v).vram,
      cpuOffload: v.cpuOffload || 0,
      cpuOffloadPinned: false,
      spec: v.spec || base.spec || "",
      reasoningFmt: v.reasoningFmt || base.reasoningFmt || "",
      preserveThinking: (v.reasoningFmt || base.reasoningFmt) !== "off" && (v.preserveThinking ?? base.preserveThinking ?? true),
      slotCache: v.slotCache ?? base.slotCache ?? false,
      flashAttn: v.flashAttn || base.flashAttn || "",
      mmap: v.mmap || base.mmap || "",
      mlock: v.mlock || base.mlock || false,
      threads: v.threads || base.threads || 0,
      parallel: v.parallel || base.parallel || 0,
      ub: v.ub || base.ub || 0,
      // llama-server composes customArgs; a vllm backend has no such
      // composition and still reads the legacy passthrough bucket.
      customArgs: isVllm ? "" : inheritStr(v.customArgs, base.customArgs),
      extraArgs: isVllm ? inheritStr(v.customArgs, base.customArgs) : "",
      dry: v.dry ?? base.dry ?? null,
      dryMultiplier: v.dryMultiplier || base.dryMultiplier || 0,
      dryBase: v.dryBase || base.dryBase || 0,
      dryAllowedLength: v.dryAllowedLength || base.dryAllowedLength || 0,
      // Sampler defaults: `??` chain, not `||` — a pinned 0 must survive.
      temp: v.temp ?? base.temp ?? null,
      topK: v.topK ?? base.topK ?? null,
      topP: v.topP ?? base.topP ?? null,
      minP: v.minP ?? base.minP ?? null,
      presencePenalty: v.presencePenalty ?? base.presencePenalty ?? null,
      specDraftNMax: v.specDraftNMax || base.specDraftNMax || 0,
      specDefault: v.specDefault || base.specDefault || false,
      specNgramSizeN: v.specNgramSizeN || base.specNgramSizeN || 0,
      specNgramSizeM: v.specNgramSizeM || base.specNgramSizeM || 0,
      specNgramMinHits: v.specNgramMinHits || base.specNgramMinHits || 0,
      // Advanced knobs: variant value wins, else inherit the base (Default tab).
      threadsBatch: v.threadsBatch || base.threadsBatch || 0,
      prio: v.prio || base.prio || 0,
      directIo: v.directIo || base.directIo || false,
      noOpOffload: v.noOpOffload || base.noOpOffload || false,
      noRepack: v.noRepack || base.noRepack || false,
      kvKDraft: inheritStr(v.kvKDraft, base.kvKDraft),
      kvVDraft: inheritStr(v.kvVDraft, base.kvVDraft),
      kvSwa: inheritStr(v.kvSwa, base.kvSwa),
      cacheReuse: v.cacheReuse || base.cacheReuse || 0,
      cacheRamMB: v.cacheRamMB || base.cacheRamMB || 0,
      cacheIdleSlots: v.cacheIdleSlots || base.cacheIdleSlots || "",
      swaFull: v.swaFull || base.swaFull || false,
      checkpointMinStep: v.checkpointMinStep || base.checkpointMinStep || 0,
      contextShift: v.contextShift || base.contextShift || "",
      specDraftNMin: v.specDraftNMin || base.specDraftNMin || 0,
      slotPromptSimilarity: v.slotPromptSimilarity || base.slotPromptSimilarity || 0,
      ropeScaling: v.ropeScaling || base.ropeScaling || "",
      ropeScale: v.ropeScale || base.ropeScale || 0,
      ropeFreqBase: v.ropeFreqBase || base.ropeFreqBase || 0,
      yarnOrigCtx: v.yarnOrigCtx || base.yarnOrigCtx || 0,
      splitMode: v.splitMode || base.splitMode || "",
      tensorSplit: inheritStr(v.tensorSplit, base.tensorSplit),
      mainGpu: v.mainGpu || base.mainGpu || 0,
      overrideTensor: inheritStr(v.overrideTensor, base.overrideTensor),
      chatTemplateFile: inheritStr(v.chatTemplateFile, base.chatTemplateFile),
      // The vision variant is the one that pays VRAM for the projector unless told otherwise.
      mmproj: v.mmproj || (v.name === "vision" ? "gpu" : base.mmproj) || "",
      mmprojFile: inheritStr(v.mmprojFile, base.mmprojFile),
      ngramFile: inheritStr(v.ngramFile, base.ngramFile),
      ngramIo: v.ngramIo || base.ngramIo || "",
      ctxCheckpoints: v.ctxCheckpoints ?? null,
      // variant-local: never inherited from the base.
      unlisted: v.unlisted ?? false,
      skip: false,
      // single-variant preview: don't fan nested variants/tiers back in.
      variants: [],
      ctxVariants: [],
    };
  }

  // Live load-plan estimate for the current (unsaved) curated fields.
  let estimate = $state<PlanEstimate | null>(null);
  let estimateError = $state<string | null>(null);
  // Which variant that estimate is of (null = Default): it lags the selection.
  let estimateOf = $state.raw<ModelVariant | null | undefined>();
  /** The last size worked out here, by variant name. */
  let lastGB = $state<Record<string, number>>({});
  // Whether estimate.saved is the launch of the tab on screen (set per reply).
  let estimateOwnLaunch = $state(false);
  let estTimer: ReturnType<typeof setTimeout> | undefined;
  // Monotonic request id: dragging a slider outruns the 100ms debounce, and the
  // responses are not ordered. Without this the LAST-ARRIVING reply wins rather
  // than the last-fired one, so the bar can settle on a window the form has
  // already left behind.
  let estSeq = 0;

  // The estimate is a CANDIDATE: it describes the form as it would launch,
  // never the running process. A process can be older than the config (a save
  // applies without a restart), and seeding from its argv made the readout snap
  // back to the old window right after a save. What IS loaded is the dashboard's
  // job: its band asks the server for `actual=true` (stores/vram.ts).

  // Which entry the form edits: "" = the Default (base override, full field set);
  // a variant name = that variant (a subset of fields; the rest inherit Default).
  // Default is a pinned, non-deletable entry — opening any variant's gear lands
  // here with that variant selected.
  // Selection is keyed by object REFERENCE, not name: a variant's name can be
  // momentarily empty while the user retypes its suffix, and an empty name would
  // otherwise collide with the Default tab's "" sentinel and snap the editor back
  // to Default. null = Default tab.
  let selectedV = $state<ModelVariant | null>(null);
  const selectedVariant = $derived(selectedV?.name ?? "");
  // settings.maxParallelSlots (from the config response): --parallel past this
  // is clamped by autogen. 16 is its default, for a response from an older server.
  const MAX_SLOTS = $derived(config?.maxParallel || 16);
  // The same for the selected Strata variant: its own MTP switch, else the
  // model-wide one.
  const vStrataMtpOff = $derived(selectedV?.strataMtp ? selectedV.strataMtp === "off" : strataMtpOff);
  const vStrataAutoSpec = $derived(
    config?.strata ? (config.strata.hasMtp && !vStrataMtpOff ? config.strata.mtpSpec : config.strata.spec) : 0,
  );
  // Slot count the estimate is charging (clamped like the server). Used for the
  // CTX readout and the ctx slider step: the sizer works in per-slot windows,
  // while -c is the pool, so a multi-slot launch reads "<per-slot>×<slots>".
  // Strata has no shared -c pool: its slots are separate sessions, each the full
  // window, and the readout already shows that window, so it never multiplies.
  const estSlots = $derived(
    strataMode ? 1 : Math.min(Math.max(Number(selectedV?.parallel || parallel) || 1, 1), MAX_SLOTS),
  );
  // The selected tab is a fleet-wide default variant (game) => edits save globally.
  const selectedIsDefault = $derived(
    !!selectedV && defaultVariants.includes(selectedV),
  );
  // Tooltip on the reserved "vision" variant's name field. When the projector
  // was borrowed from a family member it names the file, so nobody hunts this
  // model's own folder for an mmproj that isn't there.
  // The projector this model's twin actually loads, in three distinguishable
  // states: pinned by hand (mmprojFile beats everything), borrowed from a family
  // sibling, or simply sitting in the model's own folder. Only the first two are
  // worth saying out loud - a dir-local projector is what everyone expects.
  const mmprojPinned = $derived(adv.mmprojFile.trim());
  const mmprojResolved = $derived(mmprojPinned || config?.mmprojPath || "");
  const visionNameTip = $derived(
    "Reserved: the auto-generated vision twin that loads the mmproj image projector. Tune its ctx/VRAM/visibility here; uncheck Unlisted to surface it in the model picker." +
      (mmprojPinned
        ? ` Projector: ${mmprojPinned} (pinned by hand, discovery ignored).`
        : config?.mmprojInherited && config.mmprojPath
          ? ` Projector: ${config.mmprojPath} (borrowed from a family member).`
          : ""),
  );

  // llama.cpp's kv_cache_types. iq4_nl needs a build with its FA kernel (rdna-boosts GGML_CUDA_FA_QUANTS).
  const KV_OPTS = ["f32", "f16", "bf16", "q8_0", "q5_1", "q5_0", "q4_1", "q4_0", "iq4_nl"];

  // Default tab: where the projector sits on the text ids (default + ctx tiers
  // + named variants). Blank IS "ram", so the two share an entry - a stored
  // "ram" normalises to "" on load.
  const audioWeightSel = $derived<SelectOption[]>([
    { value: "", label: `Auto (${config?.audioWeightTypeAuto === "f16" ? "F16" : "Native"} on this backend)` },
    { value: "native", label: "Native", detail: "The file's own types: smallest footprint" },
    { value: "f16", label: "F16", detail: "Dequantize on load: fixes the Vulkan hiss, about twice the VRAM of q8_0" },
  ]);
  const STRATA_PLE_IO_OPTS: SelectOption[] = [
    { value: "disk", label: "Disk" },
    { value: "ram", label: "RAM" },
  ];
  const STRATA_READER_SEL: SelectOption[] = [
    { value: "", label: "RAM", detail: "On the CPU, no VRAM" },
    { value: "gpu", label: "GPU", detail: "Fast, about 1.5 GB from the expert cache" },
    { value: "none", label: "None", detail: "No image input" },
  ];
  const MMPROJ_SEL: SelectOption[] = [
    { value: "", label: "RAM", detail: "No VRAM, some seconds per image" },
    { value: "gpu", label: "GPU", detail: "Fast images, costs VRAM" },
    { value: "none", label: "None", detail: "No image input" },
  ];
  // The vision tab places the TWIN's projector, and only the twin's. Blank is
  // the twin's own default (VRAM), not the Default tab's pick.
  const MMPROJ_SEL_INHERIT: SelectOption[] = [
    { value: "", label: "GPU", detail: "What a vision variant does when unset" },
    { value: "ram", label: "RAM", detail: "No VRAM, some seconds per image" },
    { value: "none", label: "None", detail: "No vision variant" },
  ];
  // Any other variant: the blank entry, which follows Default, is added in place.
  const MMPROJ_SEL_VARIANT: SelectOption[] = [
    { value: "gpu", label: "GPU", detail: "Fast images, costs VRAM" },
    { value: "ram", label: "RAM", detail: "No VRAM, some seconds per image" },
    { value: "none", label: "None", detail: "No image input on this id" },
  ];
  // Only where the engine has the flag; one already chosen stays visible either way.
  function withHybrid(list: SelectOption[], now: string | undefined): SelectOption[] {
    if (!config?.mmprojHybridSupported && now !== "hybrid") return list;
    const none = list.findIndex((o) => o.value === "none");
    return [...list.slice(0, none), { value: "hybrid", label: "Hybrid", detail: config?.mmprojHybridSupported ? "Fast images, weights stay in RAM" : "This engine lacks it, runs as RAM" }, ...list.slice(none)];
  }
  const DEVICE_SEL: SelectOption[] = [
    { value: "gpu", label: "GPU" },
    { value: "cpu", label: "CPU only" },
  ];
  const backendSel = $derived<SelectOption[]>([
    { value: "", label: "Auto (default)" },
    ...backendPickOptions(classBackends),
  ]);

  // Slider ceiling = trained context length (fallback 32k). Floor 4k.
  const CTX_MIN = 4096;
  // Ctx slider step. A window you set is emitted as set (autogen only floors the
  // windows it picks), so a finer step is reachable; it is offered only with
  // slots, where a fleet of short windows has to land on its pool (13 x 10k in
  // 128k), and a single window keeps the 4k stride so the slider stays quick.
  const ctxStep = $derived(estSlots > 1 ? 1024 : 4096);
  const nativeCtx = $derived(config?.maxCtx && config.maxCtx > CTX_MIN ? config.maxCtx : 32768);
  // RoPE scaling is what makes a ctx past the trained length meaningful rather
  // than garbage, so it's the one knob that lifts the slider's ceiling (the Go
  // sizer applies the same rule and derives --rope-scale from the chosen ctx).
  // Cap at 4x: past that even YaRN degrades badly.
  const ropeOn = $derived(adv.ropeScaling === "yarn" || adv.ropeScaling === "linear");
  const maxCtx = $derived(ropeOn ? nativeCtx * 4 : nativeCtx);
  const ctxOverNative = $derived(!ctxAuto && ctx > nativeCtx);

  // Toggling extension off must also pull the ctx back under the ceiling — the
  // sizer would clamp it anyway, and a slider showing 256k on a 128k model that
  // launches at 128k is a lie.
  function toggleRope(on: boolean) {
    adv.ropeScaling = on ? "yarn" : "";
    if (!on) {
      adv.ropeScale = "";
      if (ctx > nativeCtx) ctx = nativeCtx;
    }
  }
  // Offload slider ceiling = transformer block count (fallback 64).
  const maxOffload = $derived(config?.blockCount && config.blockCount > 0 ? config.blockCount : 64);
  // VRAM slider ceiling = the global budget (fallback 24 GB until settings load).
  const maxVram = $derived(globalTargetGB > 0 ? globalTargetGB : 24);

  // Speculative backends are chainable (e.g. draft-mtp + ngram-map-k4v), so spec
  // is a "+"-joined list. draft-mtp/draft-dflash are only offered when the model
  // has a paired draft (MTP layers/sidecar, or a *-dflash-*.gguf sidecar).
  const specBackends = $derived([
    ...(config?.isMTP ? ["draft-mtp"] : []),
    ...(config?.isDflash ? ["draft-dflash"] : []),
    "ngram-mod",
    "ngram-map-k4v",
  ]);

  // draft-dflash runs every DFlash-family drafter (llama.cpp reads the variant
  // from the file), so the chip names the one actually paired: a DSpark file
  // otherwise shows up as a bare "draft-dflash" and reads as missing.
  const DFLASH_NAMES: Record<string, string> = { dspark: "DSpark", dflash2: "DFlash2", lilicorr: "LiLiCorr" };
  const draftName = $derived(config?.draftPath ? (config.draftPath.split(/[\\/]/).pop() ?? "") : "");
  const draftVariantName = $derived(DFLASH_NAMES[config?.draftVariant ?? ""] ?? "DFlash");
  function specLabel(b: string): string {
    return b === "draft-dflash" && draftVariantName !== "DFlash" ? `${b} (${draftVariantName})` : b;
  }

  // `inherited` is what a blank resolves to before the generator default: the
  // Default tab's spec on a variant tab, nothing on the Default tab itself.
  function activeSpecs(s: string | undefined, inherited?: string): string[] {
    return resolveSpecs(s, inherited, config);
  }
  const effSpecs = $derived(activeSpecs(spec)); // Default tab
  // Variant tab: own spec list, else the Default tab's (variants INHERIT it at
  // generate, generate.go), else the generator default.
  const vEffSpecs = $derived(activeSpecs(selectedV?.spec, spec));

  onMount(() => void load());


  // Seed the structured form fields from a stored override (or autogen defaults
  // when null). Split out so "revert to auto" can re-seed without a refetch.
  function seedFromOverride(o: ModelOverride | null) {
    ctxAuto = !o?.ctx;
    // Slider seeds from the override, else the sizer's effective ctx, else 8k.
    ctx = o?.ctx || autoCtx || Math.min(8192, config?.maxCtx || 8192);
    kvK = o?.kvK ?? "";
    kvV = o?.kvV ?? "";
    kvInRam = o?.kvInRam ?? false;
    vramAuto = !o?.vramTargetGB;
    vramTarget = o?.vramTargetGB || globalTargetGB || 0;
    cpuAuto = !o?.cpuOffload && !o?.cpuOffloadPinned;
    cpuOffload = o?.cpuOffload || 0;
    device = o?.device === "cpu" ? "cpu" : "gpu";
    swapGroup = o?.swapGroup ?? "";
    spec = o?.spec ?? "";
    // "ram" and blank are the same placement; collapse so the select matches.
    mmprojMode = (o?.mmproj ?? "") === "ram" ? "" : (o?.mmproj ?? "");
    // Copied, not aliased: the rows are edited in place and o is the loaded
    // config, which the cancel path restores from.
    loras = (o?.loras ?? []).map((l) => ({ path: l.path, scale: l.scale ?? null }));
    backend = o?.backend ?? "";
    vllmGpuUtil = o?.vllmGpuUtil ? o.vllmGpuUtil : "";
    vllmTensorParallel = o?.vllmTensorParallel ? o.vllmTensorParallel : "";
    vllmTokenizer = o?.vllmTokenizer ?? "";
    vllmToolParser = o?.vllmToolParser ?? "";
    strataKv = o?.strataKv ?? "";
    strataMtpOff = o?.strataMtp === "off";
    strataSpec = o?.strataSpec ? String(o.strataSpec) : "";
    strataPrefill = o?.strataPrefill ?? "";
    strataRamKeepGiB = o?.strataRamKeepGiB ? o.strataRamKeepGiB : "";
    strataPleIo = o?.ngramIo ?? "";
    strataKvResident = o?.strataKvResident ? String(o.strataKvResident) : "";
    reasoningOn = (o?.reasoningFmt ?? "") !== "off";
    reasoningBudget = o?.reasoningBudget ? o.reasoningBudget : "";
    preserveThinking = o?.preserveThinking ?? true;
    flashOn = (o?.flashAttn ?? "") !== "off";
    // mmap blank (inherit) => reflect the placement default the sizer actually
    // emitted (--no-mmap for GPU-resident/expert-offloaded models), read from the
    // launch args; an explicit on/off override wins over that.
    mmapOn =
      (o?.mmap ?? "") === "" ? mmapInheritOn : o?.mmap !== "off";
    mlock = o?.mlock ?? false;
    threads = o?.threads ? o.threads : "";
    parallel = o?.parallel ? o.parallel : "";
    ub = o?.ub ? o.ub : "";
    dryOn = o?.dry ?? false; // null/undefined => off (fleet default)
    dryMultiplier = o?.dryMultiplier ? o.dryMultiplier : "";
    dryBase = o?.dryBase ? o.dryBase : "";
    dryAllowedLength = o?.dryAllowedLength ? o.dryAllowedLength : "";
    specDraftNMax = o?.specDraftNMax ? o.specDraftNMax : "";
    specDefault = o?.specDefault ?? false;
    specNgramSizeN = o?.specNgramSizeN ? o.specNgramSizeN : "";
    specNgramSizeM = o?.specNgramSizeM ? o.specNgramSizeM : "";
    specNgramMinHits = o?.specNgramMinHits ? o.specNgramMinHits : "";
    adv = advFromOverride(o);
    // Launch text. The new pane stores customArgs verbatim; a sidecar from the
    // old box, qm-tools or a hand edit only has extraArgs, so seed the text from
    // it and clear the legacy bucket in the form. The next save migrates it (the
    // server still falls back to extraArgs for sidecars nobody opened).
    if (audioMode || samMode) {
      extraArgs = o?.extraArgs ?? "";
      // A template set through extraArgs (qm-tools, hand-edited sidecar) belongs
      // in the advanced field; these forms still round-trip through the box.
      const h = hoistChatTemplate(extraArgs);
      if (h.path) {
        extraArgs = h.extra;
        if (!adv.chatTemplateFile) adv.chatTemplateFile = h.path;
      }
      // Same for a -cms captured into extraArgs before the box parsed it.
      const c = hoistCms(extraArgs);
      if (c.step !== "") {
        extraArgs = c.extra;
        if (!adv.checkpointMinStep) adv.checkpointMinStep = c.step;
      }
      customArgs = "";
      customArgsOff = false;
    } else {
      customArgs = o?.customArgs || o?.extraArgs || "";
      extraArgs = "";
      customArgsOff = o?.customArgsOff ?? false;
    }
    unlisted = o?.unlisted ?? false;
    env = o?.env ?? "";
    skip = o?.skip ?? false;
    slotCacheOn = o?.slotCache ?? false;
    slotCachePreambleOn = o?.slotCachePreamble ?? true;
    ctxCheckpoints = o?.ctxCheckpoints ?? null;
    audioDevice = o?.audioDevice ?? null;
    audioWeightType = o?.audioWeightType ?? "";
    variants = (o?.variants ?? []).map((v) => {
      const c = { ...v };
      if (audioMode || samMode) {
        const h = hoistChatTemplate(c.extraArgs ?? "");
        if (h.path) {
          c.extraArgs = h.extra;
          if (!c.chatTemplateFile) c.chatTemplateFile = h.path;
        }
        const m = hoistCms(c.extraArgs ?? "");
        if (m.step !== "") {
          c.extraArgs = m.extra;
          if (!c.checkpointMinStep) c.checkpointMinStep = m.step;
        }
        c.customArgs = "";
      } else {
        // Verbatim text; an empty box inherited or a "none" clear both survive.
        c.customArgs = c.customArgs || c.extraArgs || "";
        c.extraArgs = "";
      }
      return c;
    });
    ctxTiers = (o?.ctxVariants ?? []).map((n) => blankVariant(ctxTierName(n), n));
    // Image fields (no-op for llama models — left at "").
    vaePath = o?.vaePath ?? "";
    clipLPath = o?.clipLPath ?? "";
    clipGPath = o?.clipGPath ?? "";
    t5Path = o?.t5Path ?? "";
    textEncoderPath = o?.textEncoderPath ?? "";
    offloadToCpu = o?.offloadToCpu ?? "";
    teOnCpu = o?.teOnCpu ?? "";
    vaeOnCpu = o?.vaeOnCpu ?? "";
    vaeTiling = o?.vaeTiling ?? "";
    temporalTiling = o?.temporalTiling ?? "";
    streamLayers = o?.streamLayers ?? "";
    diffusionFa = o?.diffusionFa ?? "";
    refEdit = o?.refEdit ?? "";
    promptEnhancer = o?.promptEnhancer ?? "";
    promptEnhancerEdit = o?.promptEnhancerEdit ?? "";
    promptEnhancerPrompt = o?.promptEnhancerPrompt ?? "";
    promptEnhancerEditPrompt = o?.promptEnhancerEditPrompt ?? "";
    defaultSteps = o?.defaultSteps ? o.defaultSteps : "";
    defaultCfg = o?.defaultCfg ? o.defaultCfg : "";
    defaultSampler = o?.defaultSampler ?? "";
    defaultWidth = o?.defaultWidth ? o.defaultWidth : "";
    defaultHeight = o?.defaultHeight ? o.defaultHeight : "";
    defaultFrames = o?.defaultFrames || "";
    defaultFps = o?.defaultFps || "";
    audioVaePath = o?.audioVaePath ?? "";
  }

  // A ModelVariant with every field at its inherit/default value except name+ctx.
  // Used to render a ctx tier (or a fresh variant) through the variant editor.
  function blankVariant(name: string, ctx: number): ModelVariant {
    return {
      name, ctx, vramTargetGB: 0, kvK: "", kvV: "", spec: "", ub: 0,
      reasoningFmt: "", unlisted: false, ctxCheckpoints: null, dry: null, preserveThinking: null,
      slotCache: null,
      kvInRam: false, cpuOffload: 0, flashAttn: "", mmap: "", mlock: false,
      threads: 0, parallel: 0, extraArgs: "", customArgs: "", env: "", chatTemplateFile: "", mmprojFile: "", ngramFile: "", ngramIo: "",
      dryMultiplier: 0, dryBase: 0, dryAllowedLength: 0,
      temp: null, topK: null, topP: null, minP: null, presencePenalty: null,
      specDraftNMax: 0, specDefault: false, specNgramSizeN: 0, specNgramSizeM: 0, specNgramMinHits: 0,
      vaePath: "", clipLPath: "", clipGPath: "", t5Path: "", textEncoderPath: "",
      offloadToCpu: "", teOnCpu: "", vaeOnCpu: "", vaeTiling: "", diffusionFa: "", refEdit: "",
      temporalTiling: "", streamLayers: "",
      defaultSteps: 0, defaultCfg: 0, defaultSampler: "", defaultWidth: 0, defaultHeight: 0, defaultFrames: 0, defaultFps: 0,
    };
  }

  // Add a fresh image variant (inherits the model's paths/placement; overrides
  // only its generation preset) and select it.
  function addImageVariantEntry() {
    let n = 1;
    let name = "preset";
    const taken = (nm: string) => variants.some((v) => v.name.toLowerCase() === nm.toLowerCase());
    while (taken(name)) name = `preset${++n}`;
    variants = [...variants, blankVariant(name, 0)];
    // Select the ARRAY's element, not the raw literal: $state wraps elements in a
    // proxy, so `selectedV = nv` never `===` the rendered tab and nothing lights up.
    selectedV = variants[variants.length - 1];
    focusVariantName();
  }

  // Add a fresh Strata variant (v1, v2, ...: every knob blank, so it inherits
  // the Default tab until one is set) and select it.
  function addStrataVariantEntry() {
    let n = 1;
    const taken = (nm: string) => variants.some((v) => v.name.toLowerCase() === nm.toLowerCase());
    while (taken(`v${n}`)) n++;
    variants = [...variants, blankVariant(`v${n}`, 0)];
    // The array's proxied element, not the literal (see addImageVariantEntry).
    selectedV = variants[variants.length - 1];
    focusVariantName();
  }

  // keepView: re-seed in place after a save instead of landing on the tab the
  // modal was originally opened for. Saving from a variant used to drop you back
  // on Default at the top of the page - the config had not changed tab, only the
  // re-seed had forgotten which one you were on.
  async function load(keepView = false) {
    if (!modelId) return;
    const keepName = keepView ? (selectedV?.name ?? "") : "";
    loading = true;
    error = null;
    try {
      const cfg = await getModelConfig(modelId);
      config = cfg;
      nameDraft = cfg.displayName ?? "";
      // Global VRAM budget powers the target-VRAM slider ceiling + auto display.
      try {
        globalTargetGB = (await getSettings()).targetVramGB || 0;
      } catch {
        globalTargetGB = 0;
      }
      // Only image models offer an enhancer, so only they pay for the fetch. A
      // failure here is not fatal: the picker degrades to the stored id.
      if (cfg.isImage) {
        try {
          enhancerOptions = await listPromptEnhancers();
        } catch {
          enhancerOptions = [];
        }
        try {
          detectedEnhancers = await listDetectedPromptEnhancers();
        } catch {
          detectedEnhancers = [];
        }
      } else {
        enhancerOptions = [];
        detectedEnhancers = [];
      }
      const o = cfg.override;
      // A Strata serve command carries no -c: its Auto window is the run config's.
      autoCtx = cfg.strata ? cfg.strata.maxContext : parseCtx(cfg.cmd);
      cmdDraft = cfg.cmd; // render effect refreshes this to the canonical (${PORT}) form
      seedFromOverride(o);
      defaultVariants = (cfg.defaultVariants ?? []).map((v) => ({ ...v }));
      origDefaultVariants = JSON.stringify(defaultVariants);
      // Vision twin: models shipping an mmproj projector get an auto-generated
      // "<id>-vision" profile. Surface it as an editable "vision" variant tab —
      // generate.go merges a "vision" variant back into that twin in place. Seed
      // a blank (listed, matching the auto default) when none is saved yet.
      if (get(models).some((m) => m.id === `${modelId}-vision`) && !variants.some((v) => v.name === "vision")) {
        const nv = blankVariant("vision", 0);
        variants = [...variants, nv];
      }
      // Land on the clicked row's variant: the model id ends with "-<name>" for
      // a variant/tier, or is the bare base for Default. Match the longest name so a
      // name that's a suffix of another doesn't win.
      let chosen = keepName;
      if (!chosen && openForId) {
        for (const v of [...variants, ...ctxTiers, ...defaultVariants]) {
          if (openForId.endsWith(`-${servedTag(v)}`) && v.name.length > chosen.length) chosen = v.name;
        }
      }
      selectedV = chosen
        ? ([...variants, ...ctxTiers, ...defaultVariants].find((v) => v.name === chosen) ?? null)
        : null;
      // Fetch each variant's own launch cmd so blank mmap checkboxes reflect that
      // variant's placement (not the base's). Best-effort, parallel, non-blocking.
      const idSet = new Set(get(models).map((m) => m.id));
      const cmds: Record<string, string> = {};
      await Promise.all(
        [...variants, ...ctxTiers, ...defaultVariants].map(async (v) => {
          const vid = `${modelId}-${servedTag(v)}`;
          if (!idSet.has(vid)) return;
          try {
            cmds[v.name] = (await getModelConfig(vid)).cmd;
          } catch {
            /* leave blank => base fallback */
          }
        }),
      );
      variantCmds = cmds;
      // Taken from buildOverride(), not from cfg.override: the seed fills in
      // effective values (a blank vision variant, the sizer's ctx) that the
      // stored override doesn't carry, and comparing against the raw stored
      // copy would report every freshly opened model as dirty.
      origOverride = JSON.stringify(buildOverride());
    } catch (e) {
      // Drop the previous model's config: `config` is what the whole body renders
      // from, so keeping it on a failed load showed the LAST model's settings under
      // this model's title — and a save then wrote those values to the wrong gguf.
      config = null;
      error = e instanceof Error ? e.message : String(e);
    } finally {
      loading = false;
    }
  }

  // Re-estimate (debounced) whenever a memory-affecting field changes while open.
  // Reads each dep synchronously so Svelte tracks them.
  $effect(() => {
    const deps = [
      config, selectedVariant,
      ctx, ctxAuto, kvK, kvV, kvInRam, spec, vramTarget, vramAuto, cpuOffload, cpuAuto, ctxCheckpoints,
      device,
      // ub scales the compute buffer, -cms scales each checkpoint's KV term and
      // rope scaling decides the ctx ceiling: all three move the estimate.
      ub, adv.checkpointMinStep, adv.ropeScaling,
      // parallel charges every slot's KV share, and the custom text's pins win
      // over the form fields server-side (see autogen/pins.go).
      parallel, customArgs, customArgsOff,
      // Projector placement: GPU charges its weights + CLIP buffer.
      mmprojMode, selectedV?.mmproj,
      selectedV?.ctx, selectedV?.kvK, selectedV?.kvV, selectedV?.spec,
      selectedV?.vramTargetGB, selectedV?.ub, selectedV?.ctxCheckpoints,
      selectedV?.kvInRam, selectedV?.cpuOffload,
      selectedV?.checkpointMinStep, selectedV?.ropeScaling,
      selectedV?.parallel, selectedV?.customArgs,
      // Strata: KV type, the MTP head and the draft window come out of the
      // expert cache; the prompt chunk borrows from it. So does a GPU picture reader.
      strataKv, strataMtpOff, strataSpec, strataPrefill, strataPleIo, strataKvResident, mmprojMode,
      selectedV?.strataKv, selectedV?.strataMtp, selectedV?.strataSpec, selectedV?.strataPrefill, selectedV?.ngramIo, selectedV?.strataKvResident,
    ];
    void deps;
    // Diffusion/TTS/vllm sizing isn't modeled by the llama sizer; skip the estimate.
    // Strata passes: its estimate has its own server-side model.
    // `config` arrives before the fields are filled from it, so wait for the end of the load:
    // a plan of the empty form is not this model's, and it was reported as a wrong preview.
    if (loading || !config || !modelId || imageMode || audioMode || samMode || threeDMode || isVllm) return;
    clearTimeout(estTimer);
    estTimer = setTimeout(runEstimate, 100);
  });

  // The adapter list is a property of the FOLDER, not of the form, so it is
  // fetched once per model open rather than on every edit: re-reading a
  // directory on each keystroke would be the same cost as the estimate for none
  // of the benefit. Same mode guard as the estimate, because --lora is a
  // llama-server flag and the other backends have their own LoRA stories (or
  // none).
  $effect(() => {
    modelId;
    if (loading || !config || !modelId || imageMode || audioMode || samMode || threeDMode || isVllm || strataMode) {
      loraList = { dir: "", files: [] };
      return;
    }
    void (async () => {
      try {
        loraList = await getModelLoras(modelId);
      } catch {
        // A failed listing costs the picker its suggestions, nothing else: the
        // path field still takes a typed name, so there is no error to raise.
        loraList = { dir: "", files: [] };
      }
    })();
  });

  // The end of a variant's served id. The server turns a text model's variant name
  // into lowercase words with dashes (`slugify`, generate_emit.go): "game_chat" is
  // served as "-game-chat". Image, video and Strata ids keep the name as typed.
  const servedTag = (v: ModelVariant): string =>
    imageMode || strataMode ? v.name.trim() : v.name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");

  async function runEstimate() {
    if (!modelId || !config) return;
    const seq = ++estSeq;
    estimateError = null;
    try {
      // A variant INHERITS the model-wide override (Default form fields) and
      // overrides with its own non-blank fields — same as the generate path. So a
      // blank kv/spec/vram falls back to the Default values, not the bare backend
      // default, keeping the preview estimate in step with the emitted config.
      // The model we actually estimate against. A variant with its OWN served model
      // (the reserved "vision" twin) estimates against that twin so its real cmd —
      // e.g. --mmproj — drives the plan (else mmprojGB is 0 and the bar drops the
      // Vision projector segment). Opening the base model's vision tab passes the
      // BASE id here, so `${modelId}-vision` resolves the twin; opening the config
      // from the dashboard passes the twin's OWN id as modelId, where that suffix
      // wouldn't exist (double "-vision") and we fall back to modelId (already the
      // twin). Both land on the twin id.
      const selV = selectedV;
      const estId =
        selV && get(models).some((m) => m.id === `${modelId}-${servedTag(selV)}`)
          ? `${modelId}-${servedTag(selV)}`
          : modelId;
      // Strata takes only its own knobs: the llama fields below mean nothing to
      // its engine, and the server would ignore them anyway.
      // A selected variant inherits the Default tab's value for every knob it
      // leaves blank, so send the RESOLVED value (the Default tab is the same
      // rule with no variant on top).
      const params = strataMode
        ? {
            ctx: selV?.ctx ? Number(selV.ctx) : ctxAuto ? undefined : Number(ctx),
            vram: selV?.vramTargetGB ? Number(selV.vramTargetGB) : vramAuto ? undefined : Number(vramTarget),
            strataKv: selV?.strataKv || strataKv || undefined,
            strataMtp: selV?.strataMtp || (strataMtpOff ? "off" : undefined),
            strataSpec: Number(selV?.strataSpec || strataSpec) || undefined,
            strataPrefill: (selV?.strataPrefill ?? "").trim() || strataPrefill.trim() || undefined,
            strataKvResident: selV?.strataKvResident || Number(strataKvResident) || undefined,
            parallel: Number(selV?.parallel || parallel) || undefined,
            ngramIo: selV?.ngramIo || strataPleIo || undefined,
            mmproj: mmprojMode || "ram",
          }
        : selectedV
        ? {
            ctx: twinSize(selectedV).ctx || undefined,
            kvK: selectedV.kvK || kvK || undefined,
            kvV: selectedV.kvV || kvV || undefined,
            kvInRam: selectedV.kvInRam || kvInRam,
            // Send the RESOLVED spec (blank => the Default tab's, then the
            // generator default) so the server charges the draft's VRAM, matching
            // what generate bakes. A raw blank would drop to undefined and
            // under-report.
            spec: vEffSpecs.length ? vEffSpecs.join("+") : "none",
            kvSwa: inheritStr(selectedV.kvSwa, adv.kvSwa) || undefined,
            kvKDraft: inheritStr(selectedV.kvKDraft, adv.kvKDraft) || undefined,
            kvVDraft: inheritStr(selectedV.kvVDraft, adv.kvVDraft) || undefined,
            vram: twinSize(selectedV).vram || undefined,
            cpuOffload: Number(selectedV.cpuOffload) || undefined,
            // Model-wide: a CPU-device pin moves every profile to RAM.
            device: device === "cpu" ? "cpu" : "gpu",
            ctxCheckpoints: selectedV.ctxCheckpoints ?? undefined,
            // Variant fields inherit the Default when blank, exactly as the
            // generator merges them — send the resolved value or the preview
            // sizes a launch shape neither entry has.
            checkpointMinStep: Number(selectedV.checkpointMinStep || adv.checkpointMinStep) || undefined,
            ub: Number(selectedV.ub || ub) || undefined,
            ropeScaling: selectedV.ropeScaling || adv.ropeScaling || undefined,
            // Slot count: the variant's own, else the model-wide field. The
            // server charges every slot's KV share of the shared -c pool.
            parallel: Number(selectedV.parallel || parallel) || undefined,
            // The text that applies to this tab: its own, else the model-wide one
            // (blank inherits, "none" drops it) — same rule as the generator and
            // the panes. Pins in it win over every field above, server-side.
            custom: inheritStr(selectedV.customArgs, customArgsOff ? "" : customArgs) || undefined,
            // The vision tab places the twin's projector (blank = GPU); any
            // other tab its own, blank inheriting the Default tab's (blank = RAM).
            mmproj: selectedV.name === "vision" ? selectedV.mmproj || "gpu" : selectedV.mmproj || mmprojMode || "ram",
          }
        : {
            ctx: ctxAuto ? undefined : Number(ctx),
            kvK: kvK || undefined,
            kvV: kvV || undefined,
            kvInRam,
            // Resolved spec (blank => generator default, e.g. baked draft-mtp) so
            // the default tab charges the drafter's VRAM like the variant tabs do.
            spec: effSpecs.length ? effSpecs.join("+") : "none",
            kvSwa: adv.kvSwa || undefined,
            kvKDraft: adv.kvKDraft || undefined,
            kvVDraft: adv.kvVDraft || undefined,
            vram: vramAuto ? undefined : Number(vramTarget),
            cpuOffload: cpuAuto ? undefined : Number(cpuOffload),
            // Model-wide: a CPU-device pin moves every profile to RAM.
            device: device === "cpu" ? "cpu" : "gpu",
            ctxCheckpoints: ctxCheckpoints ?? undefined,
            checkpointMinStep: Number(adv.checkpointMinStep) || undefined,
            ub: Number(ub) || undefined,
            ropeScaling: adv.ropeScaling || undefined,
            parallel: Number(parallel) || undefined,
            custom: customArgsOff ? undefined : customArgs || undefined,
            mmproj: mmprojMode || "ram",
          };
      const res = await estimatePlan(estId, params);
      if (seq !== estSeq) return; // a newer request is in flight — drop this reply
      // `saved` is the launch of estId. It describes THIS tab only when estId is
      // the tab's own served id: a variant tab with no twin of its own falls
      // back to the base id, and the Default tab of a config opened from a twin
      // estimates against that twin. Either way the comparison would be noise.
      const isTwinId = (id: string) =>
        [...variants, ...ctxTiers, ...defaultVariants].some((v) => v.name && id.endsWith(`-${servedTag(v)}`));
      estimateOwnLaunch = selV
        ? estId === `${modelId}-${servedTag(selV)}` || modelId.endsWith(`-${servedTag(selV)}`)
        : !isTwinId(modelId);
      estimate = res;
      estimateOf = selV ?? null;
      lastGB[selV?.name ?? ""] = willTake.gb;
    } catch (e) {
      if (seq !== estSeq) return;
      estimateError = e instanceof Error ? e.message : String(e);
      estimate = null;
    }
  }

  function buildOverride(): ModelOverride {
    return {
      ctx: ctxAuto ? 0 : Number(ctx),
      kvK,
      kvV,
      kvInRam,
      vramTargetGB: vramAuto ? 0 : Number(vramTarget),
      cpuOffload: cpuAuto ? 0 : Number(cpuOffload),
      cpuOffloadPinned: !cpuAuto && Number(cpuOffload) === 0,
      device: device === "cpu" ? "cpu" : "",
      swapGroup: device === "cpu" || swapGroup !== "cpu" ? swapGroup : "",
      backend,
      vllmGpuUtil: vllmGpuUtil === "" ? 0 : Number(vllmGpuUtil),
      vllmTensorParallel: vllmTensorParallel === "" ? 0 : Number(vllmTensorParallel),
      vllmTokenizer,
      vllmToolParser: vllmToolParser.trim(),
      strataKv,
      strataMtp: strataMtpOff ? "off" : "",
      strataSpec: Number(strataSpec) || 0,
      strataPrefill: strataPrefill.trim(),
      strataRamKeepGiB: strataRamKeepGiB === "" ? 0 : Number(strataRamKeepGiB),
      strataKvResident: Number(strataKvResident) || 0,
      spec,
      mmproj: mmprojMode,
      reasoningFmt: reasoningOn ? "" : "off",
      reasoningBudget: reasoningBudget === "" ? 0 : Number(reasoningBudget),
      // null = "not set", which the generator reads as ON. Only an explicit
      // false strips --reasoning-preserve, so agreeing with the default must not
      // pin the model to it.
      preserveThinking: reasoningOn && preserveThinking ? null : false,
      flashAttn: flashOn ? "" : "off",
      // Same shape for mmap: "" lets the sizer keep deciding per placement
      // (mmap only where weights sit on the CPU). Pin only a disagreement.
      mmap: mmapOn === mmapInheritOn ? "" : mmapOn ? "on" : "off",
      mlock,
      threads: threads === "" ? 0 : Number(threads),
      parallel: parallel === "" ? 0 : Number(parallel),
      ub: ub === "" ? 0 : Number(ub),
      dry: dryOn, // explicit on/off (fleet default is off, so on must be explicit)
      dryMultiplier: dryMultiplier === "" ? 0 : Number(dryMultiplier),
      dryBase: dryBase === "" ? 0 : Number(dryBase),
      dryAllowedLength: dryAllowedLength === "" ? 0 : Number(dryAllowedLength),
      specDraftNMax: specDraftNMax === "" ? 0 : Number(specDraftNMax),
      specDefault,
      specNgramSizeN: specNgramSizeN === "" ? 0 : Number(specNgramSizeN),
      specNgramSizeM: specNgramSizeM === "" ? 0 : Number(specNgramSizeM),
      specNgramMinHits: specNgramMinHits === "" ? 0 : Number(specNgramMinHits),
      // Blank rows are dropped here as well as server-side: the launch-command
      // preview re-renders on every keystroke, and a half-typed row would
      // otherwise flash a --lora with no filename into the box.
      loras: loras.filter((l) => l.path.trim() !== "").map((l) => ({ path: l.path.trim(), scale: l.scale })),
      ...advToOverride(),
      // Strata keeps its own n-gram residency (disk and Auto differ there).
      ...(strataMode ? { ngramIo: strataPleIo } : {}),
      // Launch text. llama-server and sd-server both compose customArgs; vllm
      // and the audio/SAM emitters still read the legacy extraArgs bucket, so the
      // same box feeds whichever applies. Off keeps the text saved but unapplied
      // (vllm has no off switch server-side, so there it clears the passthrough).
      // A diffusion model saves extraArgs as "" on purpose: the load path moved
      // its text into customArgs, and leaving the old copy behind would emit both.
      extraArgs: isVllm ? (customArgsOff ? "" : customArgs) : extraArgs,
      customArgs: audioMode || samMode ? "" : customArgs,
      customArgsOff: audioMode || samMode ? false : customArgsOff,
      env,
      unlisted,
      skip,
      slotCache: slotCacheOn,
      // Only meaningful when the model persists at all; sent as null when on so an
      // untouched model never freezes an explicit value into its override.
      slotCachePreamble: slotCachePreambleOn ? null : false,
      ctxCheckpoints,
      audioDevice,
      audioWeightType,
      // ctx tiers with nothing but a ctx stay compact ints; any with extra knobs
      // promote to named variants alongside the explicit ones.
      // A tier with nothing but its ctx is saved as that number, else as a variant.
      ctxVariants: ctxTiers.filter(onlyCtx).map((v) => v.ctx ?? 0).filter((n) => n > 0),
      variants: [...variants, ...ctxTiers.filter((v) => !onlyCtx(v))],
      // Image fields (zero/empty for llama models => emit nothing).
      vaePath,
      clipLPath,
      clipGPath,
      t5Path,
      textEncoderPath,
      offloadToCpu,
      teOnCpu,
      vaeOnCpu,
      vaeTiling,
      temporalTiling,
      streamLayers,
      diffusionFa,
      refEdit,
      promptEnhancer,
      promptEnhancerEdit,
      promptEnhancerPrompt,
      promptEnhancerEditPrompt,
      defaultSteps: defaultSteps === "" ? 0 : Number(defaultSteps),
      defaultCfg: defaultCfg === "" ? 0 : Number(defaultCfg),
      defaultSampler,
      defaultWidth: defaultWidth === "" ? 0 : Number(defaultWidth),
      defaultHeight: defaultHeight === "" ? 0 : Number(defaultHeight),
      defaultFrames: Number(defaultFrames) || 0,
      defaultFps: Number(defaultFps) || 0,
      audioVaePath: audioVaePath.trim(),
    };
  }

  // Snapshot the current Default tab into a standalone variant. A new per-model
  // variant copies the Default's launch knobs ONCE at creation (so it starts
  // matching what the model launches with); afterwards it is fully independent —
  // later Default edits don't touch it. Sizing fields (ctx/vram/cpuOffload) stay
  // auto so the variant sizes itself. Model-specific, so only used for per-model
  // variants, never fleet-wide ones.
  function variantFromDefault(name: string): ModelVariant {
    const o = buildOverride();
    return {
      name, ctx: 0, vramTargetGB: 0, cpuOffload: 0,
      // MTP/DFlash-paired models default a new variant to the matching draft spec
      // even when the model-wide spec is disabled/empty — no reason to leave
      // speculative speed on the table.
      kvK: o.kvK ?? "", kvV: o.kvV ?? "", kvInRam: o.kvInRam ?? false,
      spec: (config?.isMTP || config?.isDflash) && (!o.spec || o.spec === "none") ? genDefaultSpec(config) : (o.spec ?? ""),
      reasoningFmt: o.reasoningFmt ?? "",
      preserveThinking: o.preserveThinking === false ? false : null,
      flashAttn: o.flashAttn ?? "", mmap: o.mmap ?? "", mlock: o.mlock ?? false,
      threads: o.threads ?? 0, parallel: o.parallel ?? 0, ub: o.ub ?? 0,
      dry: o.dry ?? null,
      dryMultiplier: o.dryMultiplier ?? 0, dryBase: o.dryBase ?? 0, dryAllowedLength: o.dryAllowedLength ?? 0,
      specDraftNMax: o.specDraftNMax ?? 0, specDefault: o.specDefault ?? false,
      specNgramSizeN: o.specNgramSizeN ?? 0, specNgramSizeM: o.specNgramSizeM ?? 0, specNgramMinHits: o.specNgramMinHits ?? 0,
      extraArgs: o.extraArgs ?? "", customArgs: o.customArgs ?? "", unlisted: false, ctxCheckpoints: o.ctxCheckpoints ?? null,
      // Snapshot the Default tab's advanced knobs too (variant then drifts freely).
      ...advToOverride(),
    };
  }

  // Add a fresh variant (unique placeholder name) and select it for editing.
  function addVariantEntry() {
    let n = 1;
    let name = "variant";
    const taken = (nm: string) =>
      [...variants, ...ctxTiers, ...defaultVariants].some((v) => v.name.toLowerCase() === nm.toLowerCase());
    while (taken(name)) name = `variant${++n}`;
    variants = [...variants, variantFromDefault(name)];
    // Select the proxied array element (see addImageVariantEntry).
    selectedV = variants[variants.length - 1];
    focusVariantName();
  }

  // Add a fresh fleet-wide variant (shared by every model) and select it. Saved
  // globally via putDefaultVariants; the snapshot compare in save() detects it.
  function addDefaultVariantEntry() {
    let n = 1;
    let name = "fleet";
    const taken = (nm: string) =>
      [...variants, ...ctxTiers, ...defaultVariants].some((v) => v.name.toLowerCase() === nm.toLowerCase());
    while (taken(name)) name = `fleet${++n}`;
    // Seed from the current Default (spec, kv, engine knobs) like a per-model
    // variant: it inherits at creation, then drifts independently (standalone).
    defaultVariants = [...defaultVariants, variantFromDefault(name)];
    selectedV = defaultVariants[defaultVariants.length - 1];
    focusVariantName();
  }

  // Always this model's own, also when the original is shared by every model: a
  // copy is made to be changed, and that should not reach the others.
  function duplicateVariantEntry(from: ModelVariant) {
    variants = [...variants, copyVariant($state.snapshot(from) as ModelVariant, [...variants, ...ctxTiers, ...defaultVariants].map((v) => v.name))];
    selectedV = variants[variants.length - 1];
    void focusVariantName();
  }

  // Remove a tab from whichever bucket holds it (per-model variant, ctx tier, or
  // fleet-wide default variant). Fleet-wide removals save globally.
  async function removeVariantEntry(gone: ModelVariant) {
    const ok = await askConfirm({
      title: `Delete variant "${gone.name}"?`,
      body: defaultVariants.includes(gone) ? "Every model loses it once you save." : "It is gone once you save.",
      confirmLabel: "Delete",
      danger: true,
    });
    if (!ok) return;
    variants = variants.filter((v) => v !== gone);
    ctxTiers = ctxTiers.filter((v) => v !== gone);
    defaultVariants = defaultVariants.filter((v) => v !== gone);
    if (selectedV === gone) selectedV = null;
  }

  // Variant ctx auto = 0 (sizer picks). Toggling seeds a sane starting value.
  function setVCtxAuto(auto: boolean) {
    if (selectedV) selectedV.ctx = auto ? 0 : Math.min(8192, maxCtx);
  }
  // Strata variant window: Auto = inherit the Default tab's. Pinning starts from
  // the window the variant would have had (the Default tab's value, else the run
  // config's own) rather than dropping it to 8k.
  function setVStrataCtxAuto(auto: boolean) {
    if (!selectedV) return;
    selectedV.ctx = auto ? 0 : Math.min(Math.max(ctxAuto ? autoCtx || 8192 : Number(ctx) || 8192, CTX_MIN), nativeCtx);
  }
  // Variant target-VRAM auto = 0 (inherit global). Seed to the global budget.
  function setVVramAuto(auto: boolean) {
    if (selectedV) selectedV.vramTargetGB = auto ? 0 : globalTargetGB || maxVram;
  }
  // Variant offload auto = 0 (sizer picks). Seed to 1 when pinned.
  function setVOffloadAuto(auto: boolean) {
    if (selectedV) selectedV.cpuOffload = auto ? 0 : 1;
  }
  // The selected variant's name field, so a freshly added variant can put the
  // caret in it. Only one of the two name inputs (image preset / llm variant) is
  // ever mounted, so a single ref is enough.
  let nameInput = $state<HTMLInputElement | null>(null);

  // A new variant is born holding a placeholder ("variant", "preset2") that is
  // never what the user meant to keep, and the name drives the served id, so the
  // first thing they always do is rename it. Focus the field and SELECT the
  // placeholder, so the next keystroke replaces it instead of appending to it.
  // tick() first: the field only enters the DOM once the new tab's panel renders.
  async function focusVariantName() {
    await tick();
    nameInput?.focus();
    nameInput?.select();
  }

  // Renaming the selected variant must move the selection pointer with it so the
  // derived `selectedV` keeps resolving to the same array element.
  function renameSelectedVariant(e: Event) {
    // Selection follows the object ref, so an empty name no longer drops us to
    // Default — just write it through.
    if (selectedV) selectedV.name = (e.currentTarget as HTMLInputElement).value;
  }
  const dirty = $derived.by(
    () =>
      origOverride !== "" &&
      (JSON.stringify(buildOverride()) !== origOverride || JSON.stringify(defaultVariants) !== origDefaultVariants),
  );

  // The preview must not lie. With no unsaved edits the preview and the saved
  // launch describe the same thing, so a disagreement means the editor resolved
  // this tab differently from the generator (lib/previewCheck.ts).
  const previewLie = $derived(
    !dirty && estimate && estimateOwnLaunch ? previewMismatch(estimate, estimate.saved) : null,
  );
  $effect(() => {
    if (previewLie) console.error(`[ModelParameters] ${modelId}: preview disagrees with the saved launch: ${previewLie}`);
  });

  // A save never touches a running process: it keeps the settings it started with.
  const isLoaded = $derived($running.some((m) => m.id === modelId || m.id.startsWith(`${modelId}-`)));

  // Leaving with edits: the page is gone by the time the question is on screen, so
  // what would be saved is taken now.
  onDestroy(() => {
    if (!dirty || !modelId) return;
    const id = modelId;
    const edits = buildOverride();
    const shared = JSON.stringify(defaultVariants) !== origDefaultVariants ? $state.snapshot(defaultVariants) : null;
    void askConfirm({
      title: "Save your changes?",
      body: `You changed the parameters of ${id} and did not save them.`,
      confirmLabel: "Save",
      cancelLabel: "Discard",
    }).then(async (ok) => {
      if (!ok) return;
      try {
        await putModelOverride(id, edits);
        if (shared) await putDefaultVariants(shared);
      } catch (e) {
        await notify("The changes were not saved", e instanceof Error ? e.message : String(e));
      }
    });
  });

  // An unknown launch flag only fails at spawn, after the save looks successful,
  // so ask before storing one. The preview is the authority (flag table ∪ this
  // backend's --help) and it runs against the very override about to be PUT, so
  // a debounced keystroke cannot make the confirm lie. Checks the Default tab
  // and every variant that carries its own text.
  async function unknownLaunchFlags(): Promise<string[]> {
    if (!modelId || isVllm || audioMode || samMode || strataMode) return [];
    const ask = (ov: ModelOverride) =>
      previewCmd(modelId!, ov)
        .then((l) => (l.issues ?? []).filter((i) => i.kind === "unknown").map((i) => i.token))
        .catch(() => []);
    const checks: Promise<string[]>[] = [];
    if (customArgs.trim() !== "") checks.push(ask(buildOverride()));
    for (const v of variants) {
      if ((v.customArgs ?? "").trim() !== "") checks.push(ask(variantToOverride(v)));
    }
    return [...new Set((await Promise.all(checks)).flat())];
  }

  async function save() {
    if (!modelId) return;
    saving = true;
    error = null;
    try {
      const unknown = await unknownLaunchFlags();
      if (unknown.length) {
        // Release the button so the dialog is the only thing to answer.
        saving = false;
        const ok = await askConfirm({
          title: unknown.length === 1 ? "Unknown launch flag" : `${unknown.length} unknown launch flags`,
          body: `llama-server will refuse to start with ${unknown.join(", ")} in the custom launch arguments.`,
          confirmLabel: "Save anyway",
          danger: true,
        });
        if (!ok) return;
        saving = true;
      }
      await putModelOverride(modelId, buildOverride());
      // Fleet-wide default variants saved separately (global) only when edited.
      if (JSON.stringify(defaultVariants) !== origDefaultVariants) {
        await putDefaultVariants(defaultVariants);
      }
      // Stay open — the live reload applies in the background. Re-seed from the
      // regenerated config so the modal reflects what actually got saved, without
      // moving the user off the tab they saved from.
      await load(true);
      saved = true;
      onchanged?.();
      clearTimeout(savedTimer);
      savedTimer = setTimeout(() => (saved = false), 5000);
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      saving = false;
    }
  }

  async function reset() {
    if (!modelId) return;
    const ok = await askConfirm({
      title: "Reset this model to autogen defaults?",
      body: "Removes all custom params and variants.",
      confirmLabel: "Reset",
      danger: true,
    });
    if (!ok) return;
    saving = true;
    error = null;
    try {
      await resetModelOverride(modelId);
      await load(true);
      onchanged?.();
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      saving = false;
    }
  }

  // ---- What it will take -----------------------------------------------------
  const sized = $derived(!!config && !imageMode && !audioMode && !samMode && !threeDMode && !isVllm);
  const catalog = $derived($models.find((m) => m.id === (openForId || modelId)));
  const moe = $derived(!!estimate?.isMoE);
  const allOnCard = $derived(!!estimate && !estimate.strata && estimate.nCpuMoe === 0 && estimate.ngl >= (config?.blockCount ?? 0));
  /** The layer slider's automatic position, in its own direction. */
  const autoLayers = $derived(!estimate ? undefined : moe ? estimate.nCpuMoe : Math.min(estimate.ngl, maxOffload));
  const gbKnob = (v: number): string => `${v % 1 ? v.toFixed(1) : v} GB`;

  // The largest context that still leaves the whole model on the card: the
  // conversation grows evenly with it, everything else stays. Remembered while part
  // of the model is off the card, when the plan no longer shows it.
  let ctxRoom = $state<number | undefined>();
  $effect(() => {
    const e = estimate;
    if (!e || e.strata || !e.ctx) return;
    if (!allOnCard) return;
    if (e.kvReserveGB <= 0.01) {
      ctxRoom = undefined;
      return;
    }
    const rest = e.estVramGB - (e.credit?.gb ?? 0) - e.kvReserveGB;
    ctxRoom = Math.max(CTX_MIN, Math.floor(((e.targetVramGB - rest) / (e.kvReserveGB / e.ctx)) / ctxStep) * ctxStep);
  });
  $effect(() => {
    // These change what a token costs, so a remembered figure no longer holds.
    void [kvK, kvV, kvInRam, parallel, selectedV, vramTarget, vramAuto];
    if (!untrack(() => allOnCard)) ctxRoom = undefined;
  });
  const ctxNote = $derived.by(() => {
    const own = selectedV ? undefined : customKnobs("ctx")[0]?.value;
    if (own) return `Set to ${own} by the custom arguments`;
    if (!selectedV && ctxAuto && estimate?.heldBackGB && estimate.plannedCtx && estimate.plannedCtx !== estimate.ctx) {
      return `Meant to be ${fmtCtx(estimate.plannedCtx)}; smaller for now, see above`;
    }
    if (ctxRoom === undefined) return estimate && !allOnCard && !estimate.strata ? "Part of the model runs on the CPU" : "";
    return ctxRoom >= maxCtx ? "Every size fits" : `Fits up to ${fmtCtx(ctxRoom)}`;
  });

  // What it takes of system memory. estRamGB alone is what was moved off the card.
  const ramTake = $derived.by((): { gb: number; parts: { label: string; gb: number; color: string; help: string }[] } => {
    if (!estimate) return { gb: catalog?.estRamGB ?? 0, parts: [] };
    const r = estimate.ram ?? { offloadGB: estimate.estRamGB - (estimate.kvPinnedRamGB ?? 0), kvGB: estimate.kvPinnedRamGB ?? 0, mmprojGB: 0, hostGB: 0, totalGB: estimate.estRamGB };
    const parts = [
      { label: estimate.strata ? "Weights" : estimate.nCpuMoe ? "CPU MoE layers" : "CPU layers", gb: r.offloadGB, color: "var(--color-seg-model)", help: "The part of the model that runs on the CPU." },
      { label: "KV cache", gb: r.kvGB, color: "var(--color-seg-talk)", help: "The KV cache, kept in RAM." },
      { label: "mmproj", gb: r.mmprojGB, color: "var(--color-seg-work)", help: "The vision projector's weights, kept in RAM. mmproj offload moves them." },
      { label: "Host buffers", gb: r.hostGB, color: "var(--color-seg-other)", help: `What llama.cpp keeps in RAM on any load: token embeddings, attention masks, staging buffers. ${r.hostMeasured ? "Measured on this model's earlier loads." : "An upper bound until this model has been loaded once."}` },
    ];
    return { gb: r.totalGB, parts: parts.filter((p) => p.gb > 0.05) };
  });
  // The prompt cache's limit in MiB: 0 = off, below 0 = no limit. llama-server's own default is 8192.
  const promptCacheMB = $derived.by(() => {
    if (!sized || strataMode || catalog?.capabilities?.decisions) return 0;
    const own = selectedV ? undefined : customKnobs("cacheRam")[0]?.value;
    return Number(own ?? (selectedV?.cacheRamMB || adv.cacheRamMB || 8192)) || 0;
  });

  const willTake = $derived.by(() => {
    if (!estimate) {
      const t = catalog ? $takeOf(catalog) : undefined;
      return t ?? { gb: 0, text: "", parts: { model: 0, talk: 0, work: 0, other: 0 }, placed: [], detailed: false };
    }
    const parts = planParts(estimate);
    // The measured difference is the model's: that is the largest estimate in it.
    parts.model = Math.max(0, parts.model - (estimate.credit?.gb ?? 0));
    const gb = partsTotal(parts);
    const family = $running.filter((m) => m.id === modelId || m.id.startsWith(`${modelId}-`));
    const split = adv.tensorSplit.trim() ? `-ts ${adv.tensorSplit.trim()}` : "";
    return {
      gb,
      parts,
      placed: placeParts(parts, splitOf(split, $cards, true), mainCard($cards)),
      detailed: !estimate.strata || !!estimate.strataProfiled,
      text: fitText({
        needGB: gb,
        totalGB: $cards.map((c) => c.totalGB),
        // What it holds now is its own to use again.
        freeGB: $cardsInUse.map((c) => c.freeGB + family.reduce((a, m) => a + partsTotal(c.models[m.id] ?? noParts()), 0)),
        running: $running.filter((m) => !family.includes(m)).map(modelTitle),
      }),
    };
  });
  // ---- The rows --------------------------------------------------------------
  // A row reads and writes one value; where that value lives (Default's state, the
  // advanced bag, the selected variant) is all that differs between the forms.
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  interface Field { get: () => any; set: (v: any) => void }
  interface NumOpts { min?: number; max?: number; step?: number; ph?: string; w?: number; off?: boolean; label?: string }
  interface SliderField { value: number; auto: boolean; label: string; set: (v: number) => void; setAuto: (on: boolean) => void }
  type SpecKey = "specDraftNMax" | "specNgramSizeN" | "specNgramSizeM" | "specNgramMinHits";
  type SampKey = "temp" | "topK" | "topP" | "minP" | "presencePenalty";
  type DryKey = "dryMultiplier" | "dryBase" | "dryAllowedLength";

  const plainField = (get: () => unknown, set: (v: any) => void): Field => ({ get, set }); // eslint-disable-line @typescript-eslint/no-explicit-any
  function write(k: keyof ModelVariant, v: unknown): void {
    if (selectedV) (selectedV as unknown as Record<string, unknown>)[k] = v;
  }
  function writeAdv(k: keyof AdvKnobs, v: unknown): void {
    (adv as unknown as Record<string, unknown>)[k] = v;
  }
  const NULL_BLANK = new Set<keyof ModelVariant>(["temp", "topK", "topP", "minP", "presencePenalty", "ctxCheckpoints"]);
  const TEXT_FIELD = new Set<keyof ModelVariant>(["strataPrefill"]);
  /** A field of the selected variant. Emptied goes back to "not set": null where 0 is a value, else 0 or "". */
  const vf = (k: keyof ModelVariant): Field => ({
    get: () => (NULL_BLANK.has(k) ? (selectedV?.[k] ?? "") : selectedV?.[k] || ""),
    set: (v) => {
      const num = typeof selectedV?.[k] === "number";
      write(k, NULL_BLANK.has(k) ? (v === "" ? null : v) : v === "" && num && !TEXT_FIELD.has(k) ? 0 : k === "strataKvResident" ? Number(v) || 0 : v);
    },
  });
  const af = (k: keyof AdvKnobs): Field => ({ get: () => adv[k] ?? "", set: (v) => writeAdv(k, v) });
  const specField = (k: SpecKey): Field =>
    ({
      specDraftNMax: plainField(() => specDraftNMax, (v) => (specDraftNMax = v)),
      specNgramSizeN: plainField(() => specNgramSizeN, (v) => (specNgramSizeN = v)),
      specNgramSizeM: plainField(() => specNgramSizeM, (v) => (specNgramSizeM = v)),
      specNgramMinHits: plainField(() => specNgramMinHits, (v) => (specNgramMinHits = v)),
    })[k];
  const dryField = (k: DryKey): Field =>
    ({
      dryMultiplier: plainField(() => dryMultiplier, (v) => (dryMultiplier = v)),
      dryBase: plainField(() => dryBase, (v) => (dryBase = v)),
      dryAllowedLength: plainField(() => dryAllowedLength, (v) => (dryAllowedLength = v)),
    })[k];
  /** What Default has for a field, as the grey text of a variant's box. */
  const baseOf = (k: SpecKey | DryKey): string =>
    String({ specDraftNMax, specNgramSizeN, specNgramSizeM, specNgramMinHits, dryMultiplier, dryBase, dryAllowedLength }[k] || "");

  const SAMPLERS: [SampKey, Param, string, number, number, number | undefined][] = [
    ["temp", LLAMA.temp, "--temp", 0.8, 0.05, undefined],
    ["topK", LLAMA.topK, "--top-k", 40, 1, undefined],
    ["topP", LLAMA.topP, "--top-p", 0.95, 0.01, 1],
    ["minP", LLAMA.minP, "--min-p", 0.05, 0.01, 1],
    ["presencePenalty", LLAMA.presence, "--presence-penalty", 0, 0.1, 2],
  ];
  const DRY: [DryKey, string, string, number][] = [
    ["dryMultiplier", "multiplier", "0.8", 0.05],
    ["dryBase", "base", "1.75", 0.05],
    ["dryAllowedLength", "allowed length", "3", 1],
  ];
  interface AdvRow { k: keyof AdvKnobs; q: Param; kind: "num" | "sel" | "text" | "lines" | "add" | "kv"; step?: number; max?: number; ph?: string; options?: string[]; browse?: string; none?: boolean }
  const ONOFF = ["on", "off"];
  /** Rows drawn from the plain knob list, by key: each section below names the ones it holds. */
  const KNOBS = Object.fromEntries(([
    { k: "threadsBatch", q: LLAMA.tb, kind: "num", ph: "same as -t" },
    { k: "prio", q: LLAMA.prio, kind: "num", max: 3, ph: "0" },
    { k: "cacheRamMB", q: LLAMA.cram, kind: "num", step: 512, ph: "8192" },
    { k: "cacheReuse", q: LLAMA.cacheReuse, kind: "num", step: 64, ph: "off" },
    { k: "checkpointMinStep", q: LLAMA.cms, kind: "num", step: 512, ph: "8192" },
    { k: "slotPromptSimilarity", q: LLAMA.sps, kind: "num", step: 0.05, max: 1, ph: "0.1" },
    { k: "cacheIdleSlots", q: LLAMA.idle, kind: "sel", options: ONOFF },
    { k: "contextShift", q: LLAMA.shift, kind: "sel", options: ONOFF },
    { k: "specDraftNMin", q: LLAMA.nmin, kind: "num", ph: "0" },
    { k: "kvKDraft", q: LLAMA.ctkd, kind: "kv" },
    { k: "kvSwa", q: LLAMA.kvSwa, kind: "text", ph: "same" },
    { k: "swaFull", q: LLAMA.swaFull, kind: "add" },
    { k: "ropeScaling", q: LLAMA.ropeType, kind: "sel", options: ["none", "linear", "yarn"] },
    { k: "ropeScale", q: LLAMA.ropeScale, kind: "num", step: 0.5 },
    { k: "ropeFreqBase", q: LLAMA.ropeBase, kind: "num", step: 10000 },
    { k: "yarnOrigCtx", q: LLAMA.yarnCtx, kind: "num", step: 1024 },
    { k: "splitMode", q: LLAMA.sm, kind: "sel", options: ["none", "layer", "row", "tensor"] },
    { k: "mainGpu", q: LLAMA.mg, kind: "num" },
    { k: "tensorSplit", q: LLAMA.ts, kind: "text", none: true },
    { k: "overrideTensor", q: LLAMA.ot, kind: "text", ph: "regex=BUFFER", none: true },
    { k: "chatTemplateFile", q: LLAMA.template, kind: "text", browse: "template", ph: "built in", none: true },
    { k: "directIo", q: LLAMA.dio, kind: "add" },
    { k: "noOpOffload", q: LLAMA.noOp, kind: "add" },
    { k: "noRepack", q: LLAMA.noRepack, kind: "add" },
    { k: "logVerbosity", q: LLAMA.lv, kind: "num", max: 5, ph: "default" },
    { k: "listenPort", q: LLAMA.port, kind: "num", max: 65535, ph: "shared" },
    { k: "concurrencyLimit", q: LLAMA.limit, kind: "num", ph: "auto" },
    { k: "stripParams", q: LLAMA.strip, kind: "text", ph: "temperature, top_p", none: true },
    { k: "setParams", q: LLAMA.set, kind: "lines", ph: "top_k: 20" },
  ] as AdvRow[]).map((a) => [a.k, a]));

  // Examples that fit a model which does not sample text.
  const PH_OTHER: Record<string, string> = { stripParams: "seed", setParams: "seed: 42" };
  const textModel = $derived(!imageMode && !audioMode && !samMode && !threeDMode);

  /** A closed list with its "not set" entry, which says what not set comes to. */
  const withBlank = (values: string[], now: string): SelectOption[] => [
    { value: "", label: now, detail: selectedV ? "Same as Default" : now === "auto" ? "Picked for you" : undefined },
    ...values.map((v) => ({ value: v, label: v })),
  ];
  const triOpts = (now: string): SelectOption[] => withBlank(ONOFF, now);

  // On a variant these are sized for it when not set, instead of following Default.
  const AUTO_ON_VARIANT = new Set<Param>([LLAMA.ctx, LLAMA.ngl, LLAMA.ncmoe, LLAMA.vram, LLAMA.ckpt]);
  function tipOf(q: Param) {
    if (!selectedV || !q.keys || q === LLAMA.unlisted) return paramTip(q);
    if (AUTO_ON_VARIANT.has(q)) return paramTip(q, `${q === LLAMA.vram ? "the global target in Settings" : "worked out for this variant"}, whatever Default has`);
    if (q === LLAMA.mmprojAt && selectedV.name === "vision") return paramTip(q, "the GPU, whatever Default has");
    return paramTip(q, "same as Default");
  }
  const rowOwn = (q: Param): boolean => !!selectedV && !!q.keys && isOwn(selectedV, q.keys);
  const rowClass = (q: Param): string => (!selectedV ? "" : rowOwn(q) || q === LLAMA.suffix ? "own" : "follows");
  const off = (q: Param, more = false): boolean => more || (!selectedV && !!q.knobs && knobOwned(q.knobs));

  // A number box. While it is being typed in, its text is the user's ("0." is not
  // 0 yet); otherwise it shows the value. The wheel turns it only while focused.
  function num(node: HTMLInputElement, p: { value: unknown; set: (v: number | "") => void }) {
    let typing = false;
    const paint = () => (node.value = p.value == null ? "" : String(p.value));
    const oninput = () => {
      typing = true;
      p.set(node.value === "" ? "" : Number(node.value));
    };
    const onblur = () => {
      typing = false;
      paint();
    };
    const onwheel = (e: WheelEvent) => {
      if (node.disabled || document.activeElement !== node) return;
      e.preventDefault();
      const lim = (s: string, d: number) => (s === "" ? d : Number(s));
      const next = Number(node.value || 0) + (e.deltaY < 0 ? 1 : -1) * (Number(node.step) || 1);
      node.value = String(+Math.min(lim(node.max, Infinity), Math.max(lim(node.min, -Infinity), next)).toFixed(4));
      oninput();
    };
    paint();
    node.addEventListener("input", oninput);
    node.addEventListener("blur", onblur);
    node.addEventListener("wheel", onwheel, { passive: false });
    return {
      update(next: typeof p) {
        p = next;
        if (!(typing && document.activeElement === node)) paint();
      },
      destroy() {
        node.removeEventListener("input", oninput);
        node.removeEventListener("blur", onblur);
        node.removeEventListener("wheel", onwheel);
      },
    };
  }

  function vSlider(k: "ctx" | "vramTargetGB" | "cpuOffload", setAuto: (on: boolean) => void, min = 0): SliderField {
    return { value: selectedV?.[k] || min, auto: !selectedV?.[k], label: "Automatic", set: (v) => write(k, v), setAuto };
  }
  const baseVram = $derived<SliderField>({ value: vramTarget, auto: vramAuto, label: "Automatic", set: (v) => (vramTarget = v), setAuto: (on) => (vramAuto = on) });
  const vramAutoValue = $derived(selectedV && (imageMode || strataMode) && !vramAuto ? Number(vramTarget) : globalTargetGB || maxVram);

  // ---- The list of variants ----------------------------------------------------
  const SD_ROWS: Record<string, Param> = { ...SD, unlisted: LLAMA.unlisted, port: LLAMA.port, limit: LLAMA.limit, strip: LLAMA.strip, set: LLAMA.set };
  const STRATA_ROWS: Record<string, Param> = { ...STRATA, unlisted: LLAMA.unlisted, port: LLAMA.port, limit: LLAMA.limit, strip: LLAMA.strip, set: LLAMA.set };
  const table = $derived<Record<string, Param>>(imageMode ? SD_ROWS : strataMode ? STRATA_ROWS : LLAMA);
  const allVariants = $derived(imageMode || strataMode ? variants : [...variants, ...ctxTiers, ...defaultVariants]);
  /** Show only what the variant sets itself. */
  let onlyOwn = $state(false);
  const adds = $derived<[string, string, () => void][]>(
    audioMode || samMode || threeDMode ? []
    : imageMode ? [["Add a preset", "Its own steps, CFG scale and size", addImageVariantEntry]]
    : strataMode ? [["Add a variant", "Loads as <model id>-<suffix>", addStrataVariantEntry]]
    : [["Add a variant", "For this model only", addVariantEntry], ["Add one for every model", "A 32k context for example", addDefaultVariantEntry]],
  );
  const cardsGB = $derived($cards.reduce((a, c) => a + c.totalGB, 0) || maxVram);
  const servedAs = (v: ModelVariant | null): Model | undefined => $models.find((m) => m.id === (v ? `${modelId}-${servedTag(v)}` : modelId));
  $effect(() => {
    if (!config || !adds.length) return;
    for (const v of [null, ...allVariants]) {
      const m = servedAs(v);
      if (m) wantPlan(m);
    }
  });
  function sizeOf(v: ModelVariant | null): number {
    if (estimate && estimateOf === v && selectedV === v) return willTake.gb;
    const known = lastGB[v?.name ?? ""];
    if (known) return known;
    const m = servedAs(v);
    return m ? $takeOf(m).gb : 0;
  }
  const sizedList = $derived([null, ...allVariants].some((v) => sizeOf(v) > 0));
  function factsOf(v: ModelVariant | null): string {
    const served = servedAs(v);
    if (!v) {
      if (imageMode) return [defaultSteps && `${defaultSteps} steps`, defaultCfg && `CFG ${defaultCfg}`].filter(Boolean).join(", ") || "What the presets follow";
      const n = ctxAuto ? estimateOf === null && estimate ? estimate.ctx : autoCtx : Number(ctx);
      return [n ? `${fmtCtx(n)} ctx` : "", strataMode ? strataKv && `${strataKv} KV` : kvK && `${kvK} KV`].filter(Boolean).join(", ") || "What the others follow";
    }
    // Without a projector the server has nothing to build the vision twin from.
    if (v.name === "vision" && !imageMode && !served && $models.length) return "Not served, no mmproj file";
    const facts = variantFacts(v);
    if (!imageMode && !v.ctx && served?.ctx) facts.unshift(`${fmtCtx(served.ctx)} ctx`);
    return facts.filter((f) => f !== `${v.name.toLowerCase()} ctx`).join(", ") || "Same as Default";
  }

  /** What the launch passes for a flag right now, as the grey text of an unset box. */
  function launchVal(flag: string): string {
    return new RegExp(`(?:^|\\s)${flag}\\s+("[^"]*"|\\S+)`).exec(cmdLayers?.generated ?? "")?.[1].replaceAll('"', "") ?? "";
  }
  const launchFile = (flag: string): string => launchVal(flag).split("/").pop() ?? "";

  /** The page is long and Save is always in reach, so what went wrong comes to the reader. */
  const reveal = (node: HTMLElement) => node.scrollIntoView({ block: "center" });

  const splitSays = $derived.by(() => {
    const s = splitOf(adv.tensorSplit.trim() ? `-ts ${adv.tensorSplit.trim()}` : "", $cards, true).map((x) => `${Math.round(x * 100)}%`);
    return `${adv.tensorSplit.trim() ? "By hand" : "Automatic"}, ${s.length > 1 ? `${s.slice(0, -1).join(", ")} and ${s[s.length - 1]}` : s[0]}`;
  });
</script>

<!-- ---- One setting -------------------------------------------------------------
     Its name as the engine calls it, with the flag and what it does in the tip.
     On a variant, a row it sets itself is marked and has a way back. -->
{#snippet nm(q: Param, extra?: Snippet)}
  <span class="cfg-name">
    <span class="cfg-label has-tip" use:tip={tipOf(q)}>{q.name}</span>
    {@render extra?.()}
    {#if !selectedV && q.knobs}{@render knobBadge(q.knobs)}{/if}
    {#if rowOwn(q)}
      <button type="button" class="cfg-back" aria-label={`Unset ${q.name}`} use:tip={AUTO_ON_VARIANT.has(q) ? "Back to automatic" : "Back to Default's"} onclick={() => q.keys && selectedV && clearFields(selectedV, q.keys)}><Undo2 size={13} /></button>
    {/if}
  </span>
{/snippet}

<!-- A setting the custom launch arguments own: the flag is the truth and
     the control under it is ignored. Paired with `disabled` at the site. -->
{#snippet knobBadge(knobs: string | string[])}
  {@const locks = customKnobs(knobs)}
  {#if locks.length}
    <span
      class="inline-flex shrink-0 cursor-help items-center rounded bg-warning/10 px-1 py-0.5 font-mono text-micro font-normal text-warning"
      use:tip={`Set by ${locks.map((l) => `"${l.text}"`).join(" and ")} in Custom launch arguments. This control is ignored until ${locks.length === 1 ? "that flag is" : "those flags are"} removed.`}
      aria-label="set by custom launch arguments"
    >{locks.map((l) => l.text).join(" ")}</span>
  {/if}
{/snippet}

{#snippet numIn(q: Param, f: Field, o: NumOpts = {})}
  {@const v = f.get()}
  <input
    type="number" min={o.min ?? 0} max={o.max} step={o.step ?? 1} placeholder={o.ph ?? ""} aria-label={o.label ?? q.name}
    disabled={off(q, o.off)} use:num={{ value: v, set: f.set }} class="cfg-input cfg-num" style={o.w ? `width:${o.w}rem` : ""}
  />
{/snippet}

{#snippet numRow(q: Param, f: Field, o: NumOpts = {})}
  <label class="cfg-row {rowClass(q)}">{@render nm(q)}{@render numIn(q, f, o)}</label>
{/snippet}

{#snippet selRow(q: Param, f: Field, options: SelectOption[], extra?: Snippet)}
  <div class="cfg-row {rowClass(q)}">
    {@render nm(q, extra)}
    <Select value={String(f.get() ?? "")} onchange={f.set} {options} ariaLabel={q.name} disabled={off(q)} />
  </div>
{/snippet}

{#snippet togRow(q: Param, on: boolean, set: (on: boolean) => void, disabled = false)}
  <label class="cfg-row {rowClass(q)}">
    {@render nm(q)}
    <Toggle checked={on} onchange={set} disabled={off(q, disabled)} ariaLabel={q.name} />
  </label>
{/snippet}

<!-- A switch a variant can turn on but not off: the server adds it to Default's. -->
{#snippet addRow(q: Param, k: keyof ModelVariant, base: boolean)}
  <label class="cfg-row {rowClass(q)}">
    {@render nm(q)}
    <span use:tip={base ? "On in Default, which every variant follows" : ""}>
      <Toggle checked={!!selectedV?.[k] || base} disabled={base} onchange={(on) => write(k, on)} ariaLabel={q.name} />
    </span>
  </label>
{/snippet}

<!-- A path or other text. `browse` is the server's file-dialog kind; `none` offers
     the sentinel that drops Default's value on a variant. -->
{#snippet textRow(q: Param, f: Field, o: { ph?: string; browse?: string; none?: string; extra?: Snippet; after?: Snippet } = {})}
  <div class="cfg-row cfg-text {rowClass(q)}">
    {@render nm(q, o.extra)}
    <span class="cfg-ctl">
      <input
        type="text" value={f.get() ?? ""} oninput={(e) => f.set(e.currentTarget.value)} placeholder={o.ph ?? ""} spellcheck="false"
        aria-label={q.name} disabled={off(q)} class="cfg-input min-w-0 flex-1 {o.browse ? 'font-mono text-label' : ''}"
      />
      {#if o.browse}
        <button type="button" class="icon-btn shrink-0" use:tip={"Browse"} aria-label={`Browse for ${q.name}`} disabled={off(q)} onclick={() => browseFile(o.browse ?? "", f.set, String(f.get() ?? ""))}><FolderOpen size={14} /></button>
      {/if}
      {#if o.none}
        <button type="button" class="chip-toggle shrink-0" use:tip={o.none} aria-pressed={isNone(f.get())} disabled={off(q)} onclick={() => f.set(isNone(f.get()) ? "" : NONE_SENTINEL)}>None</button>
      {/if}
      {@render o.after?.()}
    </span>
  </div>
{/snippet}

<!-- Text of several lines, under its name. -->
{#snippet linesRow(q: Param, f: Field, ph: string)}
  <div class="cfg-row {rowClass(q)}">
    {@render nm(q)}
    <textarea
      value={String(f.get() ?? "")} oninput={(e) => f.set(e.currentTarget.value)} placeholder={ph} aria-label={q.name} spellcheck="false"
      rows={3} class="cfg-input cfg-under cfg-lines"
    ></textarea>
  </div>
{/snippet}

<!-- A letter right before its own control, for a setting with two halves. -->
{#snippet half(letter: string, what: string, f: Field, options: SelectOption[], knob: string)}
  <span class="cfg-half"><span aria-hidden="true">{letter}</span><Select value={String(f.get() ?? "")} onchange={f.set} {options} ariaLabel={what} disabled={!selectedV && knobOwned(knob)} class="w-[4.75rem]" /></span>
{/snippet}

<!-- "Borrowed" badge for a sidecar that is not in this model's folder: it
     came from a header-compatible family member (internal/autogen/family.go).
     Without it the draft chips and the vision twin claim a file the folder
     visibly does not have. Same wording for both so the badge means one thing. -->
{#snippet borrowedBadge(text: string, label: string)}
  <span class="cursor-help rounded bg-surface px-1.5 text-micro font-normal text-txtsecondary" use:tip={text}>{label}</span>
{/snippet}
{#snippet borrowedDraft()}
  {#if config?.draftInherited}
    {@render borrowedBadge(
      `This model's folder ships no draft model. draft-* loads ${config.draftPath ?? "a sibling's drafter"}, borrowed from another quant or a finetune with the same architecture, layer count, embedding width and vocabulary. Put a drafter next to this model to use that one instead.`,
      "borrowed",
    )}
  {/if}
{/snippet}
{#snippet borrowedMmproj()}
  {#if mmprojPinned}
    {@render borrowedBadge(`Set by hand: the vision variant loads ${mmprojPinned}. Clear the mmproj file to go back to the one found automatically.`, "pinned")}
  {:else if config?.mmprojInherited}
    {@render borrowedBadge(
      `This model's folder ships no projector. The vision variant loads ${config.mmprojPath ?? "a sibling's projector"}, borrowed from another quant or a finetune with the same architecture, layer count, embedding width and vocabulary. Put an mmproj next to this model to use that one instead.`,
      "borrowed",
    )}
  {/if}
{/snippet}

<!-- Speculative backends, on Default and on a variant. Three states in one row:
     automatic (unset: what the generator picks, shown beside the switch), a chain
     picked by hand (chips), and none picked (stored as "none" = off). -->
{#snippet specControl(cur: string | undefined, set: (v: string) => void, inherited?: string)}
  {@const auto = (cur ?? "") === ""}
  {@const picked = activeSpecs(cur, inherited)}
  {@const disabled = off(LLAMA.spec)}
  <div class="cfg-row cfg-spec {rowClass(LLAMA.spec)}">
    {@render nm(LLAMA.spec, borrowedDraft)}
    <label class="cfg-auto"><Toggle size="sm" checked={auto} onchange={(on) => set(on ? "" : picked.length ? picked.join("+") : "none")} {disabled} /> {inherited === undefined ? "Automatic" : "Same as Default"}</label>
    <div class="cfg-under flex flex-wrap items-center gap-1.5 {disabled ? 'opacity-40' : ''}">
      {#if auto}
        <span class="text-sm text-txtsecondary">{picked.length ? picked.map(specLabel).join(" + ") : "Off"}</span>
        {#if config?.isDflash && !picked.includes("draft-dflash")}
          <!-- A button, not only a tip: a tap never shows a tip on a phone. -->
          <button type="button" class="chip-toggle disabled:opacity-40" aria-pressed="false" {disabled} onclick={() => set(specToggle(picked.join("+") || "none", "draft-dflash", true))} use:tip={`${draftName || "The drafter"} is never picked automatically: its weights and KV cache grow against the budget over a long session. This turns Automatic off and uses draft-dflash in place of any MTP drafter.`}>Use {draftVariantName}</button>
        {/if}
      {:else}
        {#each specBackends as b (b)}
          <button type="button" class="chip-toggle disabled:opacity-40" aria-pressed={picked.includes(b)} {disabled} onclick={() => set(specToggle(cur, b, !picked.includes(b)))} use:tip={b === "draft-dflash" && draftName ? `${b}: ${draftName}` : ""}>{specLabel(b)}</button>
        {/each}
      {/if}
    </div>
  </div>
{/snippet}

<!-- The knobs only the picked speculative backends read. -->
{#snippet specParts(active: string[], f: (k: SpecKey) => Field, base: (k: SpecKey) => string)}
  {#if active.includes("draft-mtp") || active.includes("draft-dflash")}
    {@render numRow(LLAMA.nmax, f("specDraftNMax"), { ph: base("specDraftNMax") || (active.includes("draft-dflash") ? (config?.draftVariant === "dspark" ? "2" : "5") : "2") })}
  {/if}
  {#if active.includes("ngram-map-k4v")}
    <div class="cfg-row {rowClass(LLAMA.ngramSize)}">
      {@render nm(LLAMA.ngramSize)}
      <span class="cfg-half"><span aria-hidden="true">N</span>{@render numIn(LLAMA.ngramSize, f("specNgramSizeN"), { ph: base("specNgramSizeN") || "12", w: 4, label: "N-gram size N" })}</span>
      <span class="cfg-half"><span aria-hidden="true">M</span>{@render numIn(LLAMA.ngramSize, f("specNgramSizeM"), { ph: base("specNgramSizeM") || "48", w: 4, label: "N-gram size M" })}</span>
    </div>
    {@render numRow(LLAMA.ngramHits, f("specNgramMinHits"), { ph: base("specNgramMinHits") || "1" })}
    {#if selectedV}{@render addRow(LLAMA.specDefault, "specDefault", specDefault)}
    {:else}{@render togRow(LLAMA.specDefault, lockedToggle("specDefault") ?? specDefault, (on) => (specDefault = on))}{/if}
  {/if}
{/snippet}

{#snippet samplingRow(f: (k: SampKey) => Field, base: (k: SampKey) => string)}
  <div class="cfg-row cfg-stack {rowClass(LLAMA.sampling)}">
    {@render nm(LLAMA.sampling)}
    <div class="cfg-under flex gap-2">
      {#each SAMPLERS as [k, q, flag, own, step, max] (k)}
        <label class="min-w-0 flex-1 text-label text-txtsecondary"><span use:tip={paramTip(q)}>{q.name}</span>
          <input type="number" min={k === "presencePenalty" ? -2 : 0} {max} {step} placeholder={base(k) || samplerPlaceholder(flag, own)} disabled={!selectedV && knobOwned(k)} use:num={{ value: f(k).get(), set: f(k).set }} class="cfg-input mt-0.5 w-full min-w-0 px-2" />
        </label>
      {/each}
    </div>
  </div>
{/snippet}

{#snippet dryRow(on: boolean, set: (on: boolean) => void, f: (k: DryKey) => Field, base: (k: DryKey) => string)}
  <div class="cfg-row {rowClass(LLAMA.dry)}">
    {@render nm(LLAMA.dry)}
    <Toggle checked={on} onchange={set} disabled={off(LLAMA.dry)} ariaLabel="DRY" />
    {#if on}
      <div class="cfg-under flex gap-2">
        {#each DRY as [k, label, def, step] (k)}
          <label class="min-w-0 flex-1 text-label text-txtsecondary">{label}
            <input type="number" min="0" {step} placeholder={base(k) || def} disabled={!selectedV && knobOwned(k)} use:num={{ value: f(k).get(), set: f(k).set }} class="cfg-input mt-0.5 w-full min-w-0 px-2" />
          </label>
        {/each}
      </div>
    {/if}
  </div>
{/snippet}

<!-- Rows of the plain knob list, the same on Default and on a variant. -->
{#snippet knobs(keys: (keyof AdvKnobs)[])}
  {#each keys.map((k) => KNOBS[k]) as a (a.k)}
    {#if a.kind === "add"}
      {#if selectedV}{@render addRow(a.q, a.k as keyof ModelVariant, !!adv[a.k])}
      {:else}{@render togRow(a.q, (a.k === "directIo" ? lockedToggle("loadMode", ["-dio", "--direct-io", "dio"], ["--no-mmap", "none", "mmap", "mlock", "mmap+mlock"]) : lockedToggle(a.q.knobs ?? "")) ?? !!adv[a.k], (on) => writeAdv(a.k, on))}{/if}
    {:else if !(selectedV && !a.q.keys)}
      {@const f = selectedV ? vf(a.k as keyof ModelVariant) : af(a.k)}
      {@const ph = (selectedV && String(adv[a.k] ?? "")) || (textModel ? a.ph : (PH_OTHER[a.k] ?? a.ph)) || "auto"}
      {#if a.kind === "kv"}
        <div class="cfg-row {rowClass(a.q)}">
          {@render nm(a.q)}
          {@render half("K", "Draft KV cache type K", f, withBlank(KV_OPTS, (selectedV && adv.kvKDraft) || "same"), "kvKDraft")}
          {@render half("V", "Draft KV cache type V", selectedV ? vf("kvVDraft") : af("kvVDraft"), withBlank(KV_OPTS, (selectedV && adv.kvVDraft) || "same"), "kvVDraft")}
        </div>
      {:else if a.kind === "num"}{@render numRow(a.q, f, { step: a.step, max: a.max, ph })}
      {:else if a.kind === "sel"}{@render selRow(a.q, f, withBlank(a.options ?? [], ph))}
      {:else if a.kind === "lines"}{@render linesRow(a.q, f, ph)}
      {:else}{@render textRow(a.q, f, { ph, browse: a.browse, none: selectedV && a.none ? "Drops Default's value on this variant" : undefined })}{/if}
    {/if}
  {/each}
{/snippet}

<!-- ---- Rows every kind of model has ---- -->
{#snippet nameRow()}
  {#if config}
    <label class="cfg-row cfg-text">{@render nm(LLAMA.name)}
      <span class="cfg-ctl"><input type="text" class="cfg-input min-w-0 flex-1" bind:value={nameDraft} placeholder={config.id} onblur={commitName} onkeydown={(e) => e.key === "Enter" && e.currentTarget.blur()} /></span>
    </label>
  {/if}
{/snippet}
{#snippet backendRows()}
  <!-- Strata: read-only. A run config belongs to exactly one Strata install (no
       gguf), and a llama pin would be refused by autogen. -->
  {#if strataMode}
    <div class="cfg-row">{@render nm({ ...LLAMA.backend, help: "This model is a Strata run config, which belongs to this install, so there is no other backend to pick." })}
      <Select value={strataBackendRow?.id ?? ""} options={strataBackendRow ? backendPickOptions([strataBackendRow]) : [{ value: "", label: "Strata" }]} disabled ariaLabel="Backend" />
    </div>
  {:else if classBackends.length > 0}
    <div class="cfg-row">{@render nm(LLAMA.backend)}<Select bind:value={backend} options={backendSel} ariaLabel="Backend" /></div>
    {#if audioEngineNote}<p class="cfg-note">{audioEngineNote}</p>{/if}
    {#if isVllm}
      <p class="cfg-note">vLLM: the llama.cpp settings are ignored. The context size sets <span class="font-mono">--max-model-len</span>.</p>
      {@render numRow(LLAMA.gpuUtil, plainField(() => vllmGpuUtil, (v) => (vllmGpuUtil = v)), { min: 0.1, max: 1, step: 0.05, ph: "auto" })}
      {@render numRow(LLAMA.tps, plainField(() => vllmTensorParallel, (v) => (vllmTensorParallel = v)), { min: 1, ph: "1" })}
      {@render textRow(LLAMA.tokenizer, plainField(() => vllmTokenizer, (v) => (vllmTokenizer = v)), { ph: "Qwen/Qwen3-8B" })}
      <div class="cfg-row cfg-text">{@render nm(LLAMA.toolParser)}<Combobox bind:value={vllmToolParser} options={VLLM_TOOL_PARSERS} class="min-w-0 flex-1" placeholder="auto" mono ariaLabel="vLLM tool-call parser" /></div>
    {/if}
  {/if}
{/snippet}
{#snippet listRows()}
  {@render togRow(LLAMA.unlisted, unlisted, (on) => (unlisted = on))}
  {@render togRow(LLAMA.skip, skip, (on) => (skip = on))}
{/snippet}
{#snippet suffixRow(ph: string)}
  {#if selectedV}
    <label class="cfg-row cfg-text">
      {@render nm(LLAMA.suffix, selectedV.name === "vision" ? borrowedMmproj : undefined)}
      <span class="cfg-ctl">
        {#if selectedV.name === "vision"}
          <input type="text" value="vision" readonly class="cfg-input min-w-0 flex-1 opacity-70" use:tip={visionNameTip} />
        {:else}
          <input type="text" bind:this={nameInput} value={selectedV.name} oninput={renameSelectedVariant} class="cfg-input min-w-0 flex-1" placeholder={ph} />
        {/if}
      </span>
    </label>
  {/if}
{/snippet}
<!-- What it is called and who gets to see it. -->
{#snippet accessSection(ph: string)}
  <section class="cfg-sec">
    <h2 class="cfg-title">Access and requests</h2>
    <div class="cfg-cols">
      {#if selectedV}
        {@render suffixRow(ph)}
        {@render knobs(["listenPort", "concurrencyLimit"])}
        {@render togRow(LLAMA.unlisted, !!selectedV.unlisted, (on) => write("unlisted", on))}
        {@render knobs(["stripParams", "setParams"])}
      {:else}
        {@render nameRow()}
        <!-- audio.cpp renders one job at a time, whatever is asked. -->
        {@render knobs(audioCppMode ? ["listenPort"] : ["listenPort", "concurrencyLimit"])}
        {@render listRows()}
        {@render knobs(["stripParams", "setParams"])}
      {/if}
    </div>
  </section>
{/snippet}

<!-- The launch panes: the user's text as written, and the composed command. -->
{#snippet launchSection(o: { strata?: boolean; rows?: Snippet } = {})}
  {#if !(onlyOwn && selectedV) || selectedV.customArgs || selectedV.env || (o.rows && isOwn(selectedV, LLAMA.lv.keys ?? []))}
    <section class="cfg-sec cfg-launch">
      <h2 class="cfg-title">Launch</h2>
      {#if o.rows}<div class="cfg-cols">{@render o.rows()}</div>{/if}
      <div class="cfg-panes">
        {#if selectedV}
          {@const sv = selectedV}
          <LaunchArgsPanes bind:customArgs={() => sv.customArgs ?? "", (v) => (sv.customArgs = v)} customArgsOff={false} layers={cmdLayers} inherited={customArgs} variant strata={o.strata} />
          <LaunchEnvPane bind:env={() => sv.env ?? "", (v) => (sv.env = v)} inherited={env} variant />
        {:else}
          <LaunchArgsPanes bind:customArgs bind:customArgsOff layers={cmdLayers} fallback={cmdDraft} strata={o.strata} />
          <LaunchEnvPane bind:env />
        {/if}
      </div>
    </section>
  {/if}
{/snippet}

<!-- ---- The three sliders: what decides the memory ---- -->
{#snippet lead(q: Param)}{@render nm(q)}{/snippet}
{#snippet ctxSlider(q: Param, f: SliderField, o: { max: number; step: number; autoValue: number; limit?: number; mark?: number; note?: string })}
  <div class="cfg-slide cfg-ctx {rowClass(q)}">
    <KnobSlider label={q.name} min={CTX_MIN} max={o.max} step={o.step} value={f.value} auto={f.auto} autoValue={o.autoValue} autoLabel={f.label} onvalue={f.set} onauto={f.setAuto} disabled={off(q)} limit={o.limit} mark={o.mark} note={o.note} show={fmtCtx}>
      {#snippet name()}{@render lead(q)}{/snippet}
    </KnobSlider>
    {#if q === LLAMA.ctx && !selectedV}
      <label class="mt-1.5 flex w-fit items-center gap-2 text-label {ropeOn ? 'text-warning' : 'text-txtsecondary'}">
        <Toggle size="sm" checked={ropeOn} onchange={toggleRope} disabled={knobOwned("ropeScaling")} /> <span class="cfg-label has-tip" use:tip={paramTip(LLAMA.rope)}>{LLAMA.rope.name}</span>
        {#if ctxOverNative}<span>{(Math.ceil((ctx / nativeCtx) * 2) / 2).toFixed(1)}x the trained {fmtCtx(nativeCtx)}</span>{/if}
        {@render knobBadge("ropeScaling")}
      </label>
    {/if}
  </div>
{/snippet}
{#snippet vramSlider(q: Param, f: SliderField)}
  <div class="cfg-slide {rowClass(q)}">
    <KnobSlider label={q.name} max={maxVram} step={0.5} value={f.value} auto={f.auto} autoValue={vramAutoValue} autoLabel={f.label} onvalue={f.set} onauto={f.setAuto} show={gbKnob} disabled={off(q)}>
      {#snippet name()}{@render lead(q)}{/snippet}
    </KnobSlider>
  </div>
{/snippet}
{#snippet layerSlider(f: SliderField)}
  {@const q = moe ? LLAMA.ncmoe : LLAMA.ngl}
  <div class="cfg-slide {rowClass(q)}">
    <KnobSlider label={q.name} max={maxOffload} value={f.value} auto={f.auto} autoValue={autoLayers} autoLabel={f.label} onvalue={f.set} onauto={f.setAuto} disabled={off(q, device === "cpu")} end={`of ${maxOffload}`}>
      {#snippet name()}{@render lead(q)}{/snippet}
    </KnobSlider>
  </div>
{/snippet}

<!-- ---- The variants, always in sight ---- -->
{#snippet variantItem(v: ModelVariant | null)}
  {@const on = selectedV === v}
  {@const gb = sizeOf(v)}
  {@const shared = !!v && defaultVariants.includes(v)}
  <button type="button" class="variant" aria-pressed={on} onclick={() => (selectedV = v)}>
    <span class="flex items-center gap-1.5">
      <span class="min-w-0 truncate {on ? 'font-semibold' : 'font-medium'}">{v ? (v.name ? variantLabel(v.name) : "New variant") : "Default"}</span>
      {#if shared}<span class="shrink-0 text-txtsecondary" use:tip={"Shared by every model"}><Globe size={12} aria-label="Shared by every model" /></span>{/if}
      {#if sizedList}<span class="ml-auto shrink-0 text-label narrow:hidden">{gb ? gbText(gb) : "-"}</span>{/if}
    </span>
    <span class="block truncate text-label text-txtsecondary">{factsOf(v)}</span>
    {#if sizedList}
      <span class="mt-1.5 block h-1 overflow-hidden rounded-full bg-sel narrow:hidden"><span class="block h-full rounded-full {on ? 'bg-primary' : 'bg-control-border'}" style="width: {Math.min(100, (gb / cardsGB) * 100)}%"></span></span>
    {/if}
  </button>
{/snippet}

<!-- ---- What it will take, across the top ---- -->
{#snippet amount(gb: number, name: string, help: string)}
  <div class="w-[4.75rem] shrink-0 whitespace-nowrap snug:flex snug:items-baseline snug:gap-2" use:tip={help}>
    <div class="text-[1.25rem] font-semibold leading-7 tracking-[-0.01em]">{gb > 0 ? gbText(gb) : "-"}</div>
    <div class="text-label text-txtsecondary">{name}</div>
  </div>
{/snippet}
{#snippet takes()}
  <!-- data-shot: the crop anchor for the site's load-plan screenshot (scripts/shots.mjs). -->
  <div data-shot="load-plan" class="mb-4">
    <!-- VRAM and RAM share a line when there is room for both. -->
    <div class="flex flex-wrap gap-x-11 gap-y-3 snug:block">
    <div class="cfg-take">
      {@render amount(willTake.gb, "VRAM", "Graphics memory this load takes, out of what the card has.")}
      <div class="min-w-0 flex-1 pt-2 snug:pt-1">
        <PlanBars across parts={willTake.parts} placed={willTake.placed} detailed={willTake.detailed} labels={estimate?.strata ? { model: "Weights and expert cache" } : {}} />
      </div>
    </div>
    <div class="cfg-take snug:mt-3">
      {@render amount(ramTake.gb, "RAM", "System memory this load takes, out of what the machine has.")}
      <div class="min-w-0 flex-1 pt-2 snug:pt-1">
        <MemoryBar totalGB={($latestSys?.mem_total_mb ?? 0) / 1024 || estimate?.maxRamGB || 0} segments={ramTake.parts} />
        <dl class="mt-2 flex min-h-[1.125rem] flex-wrap gap-x-5 gap-y-1 text-label">
          {#each ramTake.parts as p (p.label)}
            <div class="flex items-center gap-1.5" use:tip={p.help}><i class="h-2 w-2 rounded-[3px]" style="background: {p.color}"></i><dt class="text-txtsecondary">{p.label}</dt><dd>{gbText(p.gb)}</dd></div>
          {/each}
          {#if promptCacheMB !== 0}
            <div class="flex items-center gap-1.5" use:tip={{ title: "Prompt cache", flag: "-cram, --cache-ram", text: "Starts empty and grows as chats lose their slot, up to this limit. Not counted in the total. Set it with Cache RAM under Advanced." }}>
              <i class="h-2 w-2 rounded-[3px] border border-control-border"></i><dt class="text-txtsecondary">Prompt cache</dt><dd>{promptCacheMB < 0 ? "no limit" : `up to ${gbText(promptCacheMB / 1024)}`}</dd>
            </div>
          {/if}
          {#if !sized && !ramTake.gb}<span class="text-txtsecondary">Not estimated for this kind of model</span>{/if}
        </dl>
      </div>
    </div>
    </div>
    {#if estimateError}
      <p class="cfg-say text-error" role="alert">{estimateError}</p>
    {:else}
      <p class="cfg-say min-h-[1.1875rem] text-txtsecondary">
        {sized && !estimate ? "Working out the size" : willTake.text.replace(/^Takes [^.]*\.\d* GB\. /, "")}
        {#if estimate?.credit?.gb}
          Measured on its last load{estimate.credit.current ? "" : ", with other settings"}: {gbText(Math.abs(estimate.credit.gb))} {estimate.credit.gb > 0 ? "less" : "more"} than planned.
        {/if}
      </p>
    {/if}
    {#if previewLie}
      <p class="cfg-say text-error" role="alert">This preview is wrong: it is {previewLie}. These numbers are not what this launches. Please report it.</p>
    {/if}
    {#if estimate}
      {#if estimate.strata && !estimate.strataProfiled}
        <p class="cfg-say text-txtsecondary">No VRAM profile for this Strata model yet, so the bar shows its whole budget (the engine fills exactly that much). One is measured the first time the model loads.</p>
      {:else if estimate.strata && config?.strata?.fit?.source}
        {@const fit = config.strata.fit}
        <p class="cfg-say text-txtsecondary">
          {fit.source === "measured" ? `VRAM profile fitted from ${fit.loads} load${fit.loads === 1 ? "" : "s"}${fit.engine ? ` (engine ${fit.engine})` : ""}.` : "Built-in VRAM profile, refined from this model's own loads."}
          {#if fit.lastSlots}Last load: {fit.lastSlots.toLocaleString()} expert slots{fit.lastPredicted ? `, predicted ${fit.lastPredicted.toLocaleString()}` : ""}.{/if}
        </p>
      {/if}
      {#if estimate.ramExceeded}<p class="cfg-say text-error">Estimated RAM exceeds the configured ceiling.</p>{/if}
      {#if estimate.overCardGB}
        <p class="cfg-say text-warning">
          Too big for this card: it needs about {(estimate.needGB ?? 0).toFixed(1)} GB, and the card has {(estimate.cardRoomGB ?? 0).toFixed(1)} GB for models{estimate.cardTotalGB ? ` (${estimate.cardTotalGB.toFixed(1)} GB less the ${(estimate.desktopGB ?? 0).toFixed(1)} GB the desktop uses)` : ""}. The context and the offload are both pinned, so nothing shrinks to fit: Windows pages the rest into RAM and generation slows. Lower the context{estSlots > 1 ? " or the parallel slots" : ""}, or set the offload to automatic.
        </p>
      {:else if estimate.liveShortGB}
        <p class="cfg-say text-warning">
          Only {(estimate.liveFreeGB ?? 0).toFixed(1)} GB is free right now, and this model needs about {(estimate.needGB ?? 0).toFixed(1)} GB, so it can't load until more is released. {otherHoldersText(estimate)}
        </p>
      {/if}
      {#if estimate.heldBackGB}
        <p class="cfg-say text-warning">
          Next launch holds back {estimate.heldBackGB.toFixed(1)} GB: this model's last load spilled into RAM, so it is placed against {estimate.targetVramGB.toFixed(1)} GB{estimate.plannedVramGB ? ` instead of ${estimate.plannedVramGB.toFixed(1)} GB` : ""}{estimate.plannedCtx && estimate.plannedCtx !== estimate.ctx ? ` and gets ${fmtCtx(estimate.ctx)} instead of ${fmtCtx(estimate.plannedCtx)}` : ""}. Clears once that much more memory is free, or on a restart.
        </p>
      {/if}
    {/if}
  </div>
{/snippet}

<!-- Which variant this is, and the way to see only what it changes. -->
{#snippet variantHead()}
  {#if selectedV}
    {@const n = ownParams(selectedV, table).length + (selectedV.customArgs ? 1 : 0) + (selectedV.env ? 1 : 0)}
    <div class="mb-3 flex flex-wrap items-center gap-x-3 gap-y-2 text-sm">
      <p class="min-w-0 flex-[1_1_14rem] text-txtsecondary">
        <span class="font-medium text-txtmain">{selectedV.name ? variantLabel(selectedV.name) : "New variant"}</span>
        sets {n || "no"} parameter{n === 1 ? "" : "s"} of its own. The rest follows Default.
        {#if selectedIsDefault}<span class="text-warning">Every model has this variant, so a change here is for all of them.</span>{/if}
      </p>
      <div class="seg shrink-0" role="group" aria-label="Which parameters to show">
        <button type="button" aria-pressed={!onlyOwn} onclick={() => (onlyOwn = false)}>Everything</button>
        <button type="button" aria-pressed={onlyOwn} onclick={() => (onlyOwn = true)}>Only its own</button>
      </div>
      <button type="button" class="icon-btn" aria-label={`Duplicate ${selectedV.name || "this variant"}`} use:tip={selectedIsDefault ? "Duplicate, for this model only" : "Duplicate this variant"} onclick={() => selectedV && duplicateVariantEntry(selectedV)}><Copy size={15} /></button>
      <button type="button" class="icon-btn hover:!text-error" aria-label={`Delete ${selectedV.name || "this variant"}`} use:tip={selectedIsDefault ? "Delete it from every model" : "Delete this variant"} onclick={() => selectedV && removeVariantEntry(selectedV)}><Trash2 size={15} /></button>
    </div>
  {/if}
{/snippet}

<div use:teleport={actions} class="flex items-center gap-2 {actionsShown ? '' : 'hidden'}">
  {#if saved && isLoaded}<span class="text-sm text-txtsecondary snug:hidden">Used from its next load</span>
  {:else if dirty}<span class="text-sm text-txtsecondary snug:hidden">Not saved</span>{/if}
  <button type="button" onclick={reset} class="btn" disabled={saving || !config?.hasOverride} use:tip={"Remove everything set by hand"}>Reset</button>
  <button type="button" onclick={save} class="btn btn--primary" disabled={saving || loading || !config || !dirty}>
    {saving ? "Saving" : saved ? "Saved" : "Save"}
  </button>
</div>

<div class="flex min-h-0 flex-1 flex-col" use:room>
  <div class="flex min-h-0 flex-1 narrow:flex-col">
    {#if config && adds.length}
      <nav class="variants pretty-scroll" aria-label="Variants">
        <div class="mb-1 flex items-center pl-3 pr-1 narrow:hidden">
          <h2 class="text-sm font-semibold">Variants</h2>
          <span class="ml-auto">{@render addVariant()}</span>
        </div>
        {@render variantItem(null)}
        {#each allVariants as v (v)}{@render variantItem(v)}{/each}
        <span class="hidden shrink-0 self-center narrow:block">{@render addVariant()}</span>
      </nav>
    {/if}
    <div class="pretty-scroll min-w-0 flex-1 overflow-y-auto">
      <div use:room>
        <div class="cfg px-7 pb-10 pt-4 snug:px-4" class:only={onlyOwn && !!selectedV}>
          {#if loading && !config}
            <p class="text-sm text-txtsecondary">Reading its settings</p>
          {:else if error}
            <p class="mb-4 whitespace-pre-wrap rounded-lg bg-error/12 px-4 py-3 text-sm text-error" role="alert" use:reveal>{error}</p>
          {/if}
          {#if config}
            {@render takes()}
            {@render variantHead()}
            {#if imageMode}{@render imageForm()}
            {:else if audioMode || samMode || threeDMode}{@render smallForm()}
            {:else if strataMode && config.strata}{@render strataForm(config.strata)}
            {:else}{@render textForm()}{/if}
            <p class="mt-5 break-all text-label text-txtsecondary">{config.gguf ?? ""}</p>
          {/if}
        </div>
      </div>
    </div>
  </div>
</div>

{#snippet addVariant()}
  {#if adds.length > 1}
    <Menu icon={Plus} label="Add a variant" items={adds.map(([label, note, run]) => ({ label, note, run }))} />
  {:else}
    {#each adds as [label, note, run] (label)}
      <button type="button" class="icon-btn" aria-label={label} use:tip={note} onclick={run}><Plus size={17} /></button>
    {/each}
  {/if}
{/snippet}

<!-- ---- llama-server ------------------------------------------------------------ -->
{#snippet slotCacheNote()}
  {#if config?.slotCacheOff && (selectedV?.slotCache ?? slotCacheOn)}<p class="cfg-note text-warning">Switched off for every model in Settings, KV cache.</p>{/if}
{/snippet}
{#snippet logRow()}{@render knobs(["logVerbosity"])}{/snippet}
{#snippet textForm()}
  {@const v = selectedV}
  <section class="cfg-sec">
    <h2 class="cfg-title">Basic</h2>
    <div class="cfg-slides">
      {@render ctxSlider(LLAMA.ctx, v ? vSlider("ctx", setVCtxAuto, CTX_MIN) : { value: Number(ctx), auto: ctxAuto, label: "Automatic", set: (x) => (ctx = x), setAuto: (on) => (ctxAuto = on) }, {
        max: maxCtx, step: v ? 4096 : ctxStep, autoValue: estimate?.ctx || (v ? 0 : autoCtx) || CTX_MIN, limit: ctxRoom, mark: maxCtx > nativeCtx ? nativeCtx : undefined, note: ctxNote,
      })}
      {@render layerSlider(v
        ? { ...vSlider("cpuOffload", setVOffloadAuto), value: moe ? v.cpuOffload || 0 : maxOffload - (v.cpuOffload || 0), set: (x) => (v.cpuOffload = moe ? x : maxOffload - x) }
        : { value: moe ? Number(cpuOffload) : maxOffload - Number(cpuOffload), auto: cpuAuto, label: "Automatic", set: (x) => (cpuOffload = moe ? x : maxOffload - x), setAuto: (on) => (cpuAuto = on) })}
      {@render vramSlider(LLAMA.vram, v ? vSlider("vramTargetGB", setVVramAuto) : baseVram)}
    </div>
    <div class="cfg-cols">
      <div class="cfg-row {rowClass(LLAMA.kv)}">
        {@render nm(LLAMA.kv)}
        {@render half("K", "KV cache type K", v ? vf("kvK") : plainField(() => kvK, (x) => (kvK = x)), withBlank(KV_OPTS, (v && kvK) || "auto"), "kvK")}
        {@render half("V", "KV cache type V", v ? vf("kvV") : plainField(() => kvV, (x) => (kvV = x)), withBlank(KV_OPTS, (v && kvV) || "auto"), "kvV")}
      </div>
      {@render numRow(LLAMA.parallel, v ? vf("parallel") : plainField(() => parallel, (x) => (parallel = x)), { max: MAX_SLOTS, ph: (v && String(parallel ?? "")) || "1" })}
      <div class="break-inside-avoid">
        {#if v}
          {@render specControl(v.spec, (x) => (v.spec = x), spec)}
          {@render specParts(vEffSpecs, vf, (k) => baseOf(k))}
        {:else}
          {@render specControl(spec, (x) => (spec = x))}
          {@render specParts(effSpecs, specField, () => "")}
        {/if}
      </div>
      {#if v ? v.name === "vision" || mmprojResolved || v.mmproj || v.mmprojFile : mmprojResolved}
        {@render selRow(LLAMA.mmprojAt, v ? vf("mmproj") : plainField(() => mmprojMode, (x) => (mmprojMode = x)), withHybrid(v ? (v.name === "vision" ? MMPROJ_SEL_INHERIT : [{ value: "", label: withHybrid(MMPROJ_SEL, mmprojMode).find((o) => o.value === mmprojMode)?.label ?? "RAM", detail: "Same as Default" }, ...MMPROJ_SEL_VARIANT]) : MMPROJ_SEL, v ? v.mmproj : mmprojMode))}
      {/if}
            {#if v}
        {@const thinks = v.reasoningFmt ? v.reasoningFmt !== "off" : reasoningOn}
        {@render togRow(LLAMA.reasoning, thinks, (on) => (v.reasoningFmt = on === reasoningOn ? "" : on ? "auto" : "off"))}
      {:else}
        {@render togRow(LLAMA.reasoning, lockedToggle("reasoningFmt") ?? reasoningOn, (on) => (reasoningOn = on))}
        {@render backendRows()}
      {/if}
    </div>
  </section>
  <section class="cfg-sec">
    <h2 class="cfg-title">Prompt cache and sessions</h2>
    <div class="cfg-cols">
      {@render knobs(["cacheRamMB"])}
      {#if v}{@render togRow(LLAMA.slotSave, v.slotCache ?? slotCacheOn, (on) => (v.slotCache = on === slotCacheOn ? null : on))}
      {:else}
        {@render togRow(LLAMA.slotSave, knobOwned("slotSavePath") ? true : slotCacheOn, (on) => (slotCacheOn = on))}
        {@render slotCacheNote()}
        {@render togRow(LLAMA.preamble, slotCacheOn && slotCachePreambleOn, (on) => (slotCachePreambleOn = on), !slotCacheOn)}
      {/if}
      {@render knobs(["cacheIdleSlots"])}
      {@render numRow(LLAMA.ckpt, v ? vf("ctxCheckpoints") : plainField(() => ctxCheckpoints ?? "", (x) => (ctxCheckpoints = x === "" ? null : x)), { ph: "auto" })}
      {@render knobs(["checkpointMinStep", "slotPromptSimilarity", "cacheReuse", "contextShift"])}
    </div>
  </section>
  <section class="cfg-sec">
    <h2 class="cfg-title">Reasoning and sampling</h2>
    <div class="cfg-cols">
            {#if v}
        {@const thinks = v.reasoningFmt ? v.reasoningFmt !== "off" : reasoningOn}
        {@render togRow(LLAMA.preserve, thinks && (v.preserveThinking ?? preserveThinking), (on) => (v.preserveThinking = on === preserveThinking ? null : on), !thinks)}
        {@render samplingRow(vf, (k) => String(adv[k] ?? ""))}
        {@render dryRow(v.dry ?? dryOn, (on) => (v.dry = on === dryOn ? null : on), vf, (k) => baseOf(k))}
      {:else}
        {@render togRow(LLAMA.preserve, reasoningOn && (lockedToggle("reasoningPreserve", [], ["--no-reasoning-preserve"]) ?? preserveThinking), (on) => (preserveThinking = on), !reasoningOn)}
        {@render numRow(LLAMA.budget, plainField(() => reasoningBudget, (x) => (reasoningBudget = x)), { step: 1000, ph: "none", off: !reasoningOn })}
        {@render samplingRow(af, () => "")}
        {@render dryRow(knobOwned(LLAMA.dry.knobs ?? "") || dryOn, (on) => (dryOn = on), dryField, () => "")}
      {/if}
      {@render knobs(["chatTemplateFile"])}
    </div>
  </section>
  <section class="cfg-sec">
    <h2 class="cfg-title">Speed</h2>
    <div class="cfg-cols">
      {@render numRow(LLAMA.ub, v ? vf("ub") : plainField(() => ub, (x) => (ub = x)), { step: 64, ph: (v && String(ub ?? "")) || "auto" })}
      {#if v}{@render togRow(LLAMA.fa, v.flashAttn ? v.flashAttn !== "off" : flashOn, (on) => (v.flashAttn = on === flashOn ? "" : on ? "on" : "off"))}
      {:else}{@render togRow(LLAMA.fa, lockedToggle("flashAttn") ?? flashOn, (on) => (flashOn = on))}{/if}
      {@render numRow(LLAMA.threads, v ? vf("threads") : plainField(() => threads, (x) => (threads = x)), { ph: (v && String(threads ?? "")) || "global" })}
      {@render knobs(["threadsBatch", "prio", "specDraftNMin", "kvKDraft"])}
    </div>
  </section>
  <section class="cfg-sec">
    <h2 class="cfg-title">Memory and devices</h2>
    <div class="cfg-cols">
            {#if !v}
        <div class="cfg-row">{@render nm(LLAMA.device)}
          <Select bind:value={device} options={DEVICE_SEL} ariaLabel="Device" onchange={(x) => { if (x !== "cpu" && swapGroup === "cpu") swapGroup = ""; }} />
        </div>
        <div class="cfg-row">{@render nm(LLAMA.swapGroup)}<Select bind:value={swapGroup} options={SWAP_GROUP_SEL} ariaLabel="Swap group" /></div>
        {#if device === "cpu"}<p class="cfg-note">Runs with no GPU at all. In the CPU swap group it is checked against the RAM budget and never unloads a model on the GPU.</p>{/if}
      {/if}
      {#if v}
        <label class="cfg-row {rowClass(LLAMA.kvo)}">
          {@render nm(LLAMA.kvo)}
          <span use:tip={kvInRam ? "Off in Default, which every variant follows" : ""}><Toggle checked={!(v.kvInRam || kvInRam)} disabled={kvInRam} onchange={(on) => (v.kvInRam = !on)} ariaLabel="KV offload" /></span>
        </label>
      {:else}
        {@render togRow(LLAMA.kvo, !(lockedToggle("kvInRam", ["--no-kv-offload", "-nkvo"], ["--kv-offload", "-kvo"]) ?? kvInRam), (on) => (kvInRam = !on))}
      {/if}
      {#if v}
        {@render togRow(LLAMA.mmap, variantMmapOn(v), (on) => (v.mmap = on === variantMmapInherit(v) ? "" : on ? "on" : "off"))}
        {@render addRow(LLAMA.mlock, "mlock", mlock)}
      {:else}
        {@render togRow(LLAMA.mmap, lockedToggle("loadMode", ["mmap", "mlock", "mmap+mlock", "--mlock"], ["--no-mmap", "-dio", "--direct-io", "none", "dio"]) ?? mmapOn, (on) => (mmapOn = on))}
        {@render togRow(LLAMA.mlock, lockedToggle("loadMode", ["mlock", "mmap+mlock", "--mlock"], ["none", "mmap", "dio"]) ?? mlock, (on) => (mlock = on))}
      {/if}
      {@render knobs(["directIo", "splitMode", "mainGpu"])}
            {#if $cards.length > 1}
        {@render textRow(LLAMA.ts, v ? vf("tensorSplit") : af("tensorSplit"), { ph: (v && adv.tensorSplit) || "auto", none: v ? "Drops Default's split on this variant" : undefined })}
        {#if !v}<p class="cfg-note !pt-0">{splitSays}</p>{/if}
      {:else}{@render knobs(["tensorSplit"])}{/if}
      {@render knobs(["overrideTensor", "noOpOffload", "noRepack"])}
    </div>
  </section>
  <section class="cfg-sec">
    <h2 class="cfg-title">Files</h2>
    <div class="cfg-cols">
      {#if !v || v.name === "vision" || mmprojResolved || v.mmprojFile}
        {@render textRow(LLAMA.mmproj, v ? vf("mmprojFile") : af("mmprojFile"), {
          browse: "mmproj", extra: v ? undefined : borrowedMmproj, ph: (v && adv.mmprojFile) || config?.mmprojPath || "auto",
          none: v ? "Ignores Default's file and goes back to the one found automatically" : undefined,
        })}
      {/if}
      {#if config?.ngramRelevant || (v ? v.ngramFile || v.ngramIo : adv.ngramFile || adv.ngramIo)}
        <div class="break-inside-avoid">
          {@render textRow(LLAMA.ple, v ? vf("ngramFile") : af("ngramFile"), {
            browse: "ngram", none: "Load without a table (no --ple)", ph: (v && adv.ngramFile) || config?.ngramPath || "auto",
          })}
          <div class="cfg-row {rowClass(LLAMA.ple)}">
            <span class="cfg-name pl-3 font-normal text-txtsecondary">Read from{#if config?.ngramSizeGB}, {config.ngramSizeGB.toFixed(1)} GB{/if}{#if config?.ngramInherited}{@render borrowedBadge("This build ships without a table, so it uses a family member's.", "borrowed")}{/if}</span>
            <Select value={(v ? v.ngramIo : adv.ngramIo) ?? ""} onchange={(x) => (v ? (v.ngramIo = x) : (adv.ngramIo = x))} options={v ? [{ value: "", label: adv.ngramIo === "ram" ? "RAM" : "Disk", detail: "Same as Default" }, { value: "disk", label: "Disk" }, { value: "ram", label: "RAM" }] : [{ value: "", label: "Disk" }, { value: "ram", label: "RAM" }]} ariaLabel="N-gram table read from" />
          </div>
        </div>
      {/if}
      {#if !v && !isVllm}
        <!-- No badge: --lora is Additive, so a copy in the launch box ADDS an
             adapter rather than taking the knob over. -->
        <div class="cfg-row">
          {@render nm(LLAMA.lora)}
          <button type="button" class="chip-toggle gap-1" onclick={() => (loras = [...loras, { path: "", scale: null }])}><Plus size={13} /> Add</button>
          {#each loras as l, i (i)}
            <div class="cfg-under flex items-center gap-2">
              <Combobox bind:value={l.path} options={loraSuggestions} mono class="min-w-0 flex-1" placeholder="adapter.gguf" ariaLabel="LoRA adapter path" />
              <!-- Emptied is null, not 0: 0 means "load it inert". -->
              <input type="number" step="0.05" value={l.scale ?? ""} oninput={(e) => (l.scale = e.currentTarget.value === "" ? null : Number(e.currentTarget.value))} class="cfg-input cfg-num" placeholder="1.0" aria-label="LoRA strength" />
              <button type="button" use:tip={"Remove this adapter"} aria-label="Remove this LoRA adapter" class="icon-btn shrink-0" onclick={() => (loras = loras.filter((_, n) => n !== i))}><X size={14} /></button>
            </div>
          {/each}
          {#if loras.length && loraList.dir}<span class="cfg-under truncate font-mono text-micro text-txtsecondary" use:tip={loraList.dir}>{loraList.files.length} in {loraList.dir}</span>{/if}
        </div>
      {/if}
    </div>
  </section>
  <section class="cfg-sec">
    <h2 class="cfg-title">RoPE and SWA</h2>
    <div class="cfg-cols">
      {@render knobs(["ropeScaling", "ropeScale", "ropeFreqBase", "yarnOrigCtx", "kvSwa", "swaFull"])}
    </div>
  </section>
  {@render accessSection("game, long, judge")}
  {@render launchSection({ rows: logRow })}
{/snippet}

<!-- ---- Strata -------------------------------------------------------------------
     The engine streams MoE experts from host RAM through a GPU cache that takes
     whatever the budget leaves, so every knob here trades against cache slots.
     answer_room and the routing tail skip are not knobs: QM forces them off
     because they change the output (internal/autogen/strata.md). -->
{#snippet strataForm(st: StrataInfo)}
  {@const v = selectedV}
  <section class="cfg-sec">
    <h2 class="cfg-title">Basic</h2>
    <div class="cfg-slides">
      {@render ctxSlider(STRATA.ctx, v ? { ...vSlider("ctx", setVStrataCtxAuto, CTX_MIN), label: "Same as Default" } : { value: Number(ctx), auto: ctxAuto, label: "Automatic", set: (x) => (ctx = x), setAuto: (on) => (ctxAuto = on) }, {
        max: nativeCtx, step: v ? 4096 : ctxStep, autoValue: (v && !ctxAuto ? Number(ctx) : autoCtx) || CTX_MIN,
      })}
      {@render vramSlider(STRATA.vram, v ? { ...vSlider("vramTargetGB", setVVramAuto), label: "Same as Default" } : baseVram)}
    </div>
    <div class="cfg-cols">
      {@render selRow(STRATA.kv, v ? vf("strataKv") : plainField(() => strataKv, (x) => (strataKv = x)), [{ value: "", label: (v && strataKv) || st.kv || "auto", detail: v ? "Same as Default" : "Automatic" }, ...st.kvTypes.map((k) => ({ value: k, label: k }))])}
      {@render numRow(STRATA.parallel, v ? vf("parallel") : plainField(() => parallel, (x) => (parallel = x)), { min: 1, max: st.maxParallel, ph: (v && Number(parallel) ? String(parallel) : strataAutoParallel) })}
      {#if st.hasMtp}
        {#if v}
          <label class="cfg-row {rowClass(STRATA.mtp)}">{@render nm(STRATA.mtp)}
            <span use:tip={strataMtpOff ? "Off in Default, which every variant follows" : ""}><Toggle checked={!vStrataMtpOff} disabled={strataMtpOff} onchange={(on) => (v.strataMtp = on ? "" : "off")} ariaLabel="MTP head" /></span>
          </label>
        {:else}{@render togRow(STRATA.mtp, !strataMtpOff, (on) => (strataMtpOff = !on))}{/if}
      {/if}
      {@render selRow(STRATA.spec, v ? { get: () => v.strataSpec || "", set: (x) => (v.strataSpec = Number(x) || 0) } : plainField(() => strataSpec, (x) => (strataSpec = x)), [{ value: "", label: String((v ? Number(strataSpec) || vStrataAutoSpec : strataAutoSpec) || "auto"), detail: v ? "Same as Default" : "Automatic" }, ...[2, 3, 4, 5, 6, 7, 8].map((n) => ({ value: String(n), label: String(n) }))])}
      {#if !v}
        {#if st.ownVision}<p class="cfg-note">Images: the run config has its own vision section, which is used as written.</p>
        {:else if st.mmproj || mmprojMode === "none" || mmprojMode === "gpu"}
          {@render selRow(STRATA.vision, plainField(() => mmprojMode, (x) => (mmprojMode = x)), STRATA_READER_SEL)}
        {/if}
      {/if}
      {#if !v}{@render backendRows()}{/if}
    </div>
  </section>
  <section class="cfg-sec">
    <h2 class="cfg-title">Prompt cache and speed</h2>
    <div class="cfg-cols">
      {@render togRow(STRATA.slotSave, v ? (v.slotCache ?? slotCacheOn) : slotCacheOn, (on) => (v ? (v.slotCache = on === slotCacheOn ? null : on) : (slotCacheOn = on)))}
      {@render slotCacheNote()}
      {@render textRow(STRATA.prefill, v ? vf("strataPrefill") : plainField(() => strataPrefill, (x) => (strataPrefill = x)), { ph: (v && strataPrefill.trim()) || strataAutoPrefill(st, (v && v.ctx) || strataWindow, (v && v.parallel) || strataSlots) || "engine default" })}
    </div>
  </section>
  <section class="cfg-sec">
    <h2 class="cfg-title">Memory</h2>
    <div class="cfg-cols">
      {@render selRow(STRATA.resident, v ? vf("strataKvResident") : plainField(() => strataKvResident, (x) => (strataKvResident = x)), strataKvStreamOpts(strataKvStreamLabel((v && Number(strataKvResident)) || st.kvResident || 0), v ? "Same as Default" : "Automatic"))}
      {@render numRow(STRATA.ramKeep, v ? vf("strataRamKeepGiB") : plainField(() => strataRamKeepGiB, (x) => (strataRamKeepGiB = x)), { ph: String((v && Number(strataRamKeepGiB)) || st.ramKeepGiB || 0) })}
      {#if st.pleGB || (v ? v.ngramIo : strataPleIo)}
        {@render selRow(STRATA.ple, v ? vf("ngramIo") : plainField(() => strataPleIo, (x) => (strataPleIo = x)), [{ value: "", label: (v && STRATA_PLE_IO_OPTS.find((o) => o.value === strataPleIo)?.label) || "auto", detail: v ? "Same as Default" : "RAM when it fits, else disk" }, ...STRATA_PLE_IO_OPTS])}
      {/if}
    </div>
  </section>
  {@render accessSection("fast, long, wide")}
  {@render launchSection({ strata: true })}
{/snippet}

<!-- ---- sd-server: images and video ---- -->
{#snippet imageForm()}
  {@const v = selectedV}
  <section class="cfg-sec">
    <h2 class="cfg-title">Basic</h2>
    <div class="cfg-slides">
      {@render vramSlider(SD.vram, v ? { ...vSlider("vramTargetGB", setVVramAuto), label: "Same as Default" } : baseVram)}
    </div>
    <div class="cfg-cols">
      {@render numRow(SD.steps, v ? vf("defaultSteps") : plainField(() => defaultSteps, (x) => (defaultSteps = x)), { ph: launchVal("--steps") || "default" })}
      {@render numRow(SD.cfg, v ? vf("defaultCfg") : plainField(() => defaultCfg, (x) => (defaultCfg = x)), { step: 0.5, ph: launchVal("--cfg-scale") || "default" })}
      {@render selRow(SD.sampler, v ? vf("defaultSampler") : plainField(() => defaultSampler, (x) => (defaultSampler = x)), withBlank(IMG_SAMPLERS, (v && defaultSampler) || (!(v ?? { defaultSampler }).defaultSampler && launchVal("--sampling-method")) || "default"))}
      {@render numRow(SD.width, v ? vf("defaultWidth") : plainField(() => defaultWidth, (x) => (defaultWidth = x)), { step: 64, ph: launchVal("--width") || "512" })}
      {@render numRow(SD.height, v ? vf("defaultHeight") : plainField(() => defaultHeight, (x) => (defaultHeight = x)), { step: 64, ph: launchVal("--height") || "512" })}
      {#if videoMode}
        {@render numRow(SD.frames, v ? vf("defaultFrames") : plainField(() => defaultFrames, (x) => (defaultFrames = x)), { ph: launchVal("--video-frames") || "default" })}
        {@render numRow(SD.fps, v ? vf("defaultFps") : plainField(() => defaultFps, (x) => (defaultFps = x)), { ph: launchVal("--fps") || "default" })}
      {/if}
      {@render selRow(SD.refEdit, v ? vf("refEdit") : plainField(() => refEdit, (x) => (refEdit = x)), triOpts((v && refEdit) || "auto"))}
      {#if !v}{@render backendRows()}{/if}
    </div>
  </section>
  <section class="cfg-sec">
    <h2 class="cfg-title">Memory and speed</h2>
    <div class="cfg-cols">
      {@render selRow(SD.offload, v ? vf("offloadToCpu") : plainField(() => offloadToCpu, (x) => (offloadToCpu = x)), triOpts((v && offloadToCpu) || "auto"))}
      {#if !v}
        {@render togRow(SD.te, lockedToggle("sdBackend") ?? teOnCpu !== "off", (on) => (teOnCpu = on ? "" : "off"))}
        {@render togRow(SD.vaeCpu, lockedToggle(["sdBackend", "vaeOnCpu"]) ?? vaeOnCpu === "on", (on) => (vaeOnCpu = on ? "on" : ""))}
        {@render togRow(SD.tiling, lockedToggle("vaeTiling") ?? vaeTiling !== "off", (on) => (vaeTiling = on ? "" : "off"))}
        {#if videoMode}
          {@render togRow(SD.temporal, lockedToggle("temporalTiling") ?? temporalTiling !== "off", (on) => (temporalTiling = on ? "" : "off"))}
          {@render togRow(SD.stream, lockedToggle("streamLayers") ?? streamLayers !== "off", (on) => (streamLayers = on ? "" : "off"))}
        {/if}
        {@render togRow(SD.fa, lockedToggle("diffusionFa") ?? diffusionFa !== "off", (on) => (diffusionFa = on ? "" : "off"))}
        {@render numRow(SD.threads, plainField(() => threads, (x) => (threads = x)), { ph: "global" })}
      {/if}
    </div>
  </section>
  {#if !v}
    <section class="cfg-sec">
      <h2 class="cfg-title">Prompt enhancer</h2>
      <div class="cfg-cols">
        <div class="cfg-row">
          <span class="cfg-name"><span class="cfg-label has-tip" use:tip={videoMode
                ? "Id of a chat model that rewrites this model's prompt into a more precise one before rendering. Used when the request carries no first-frame reference, and for first-frame renders too unless the field below names a different one. Any model id is accepted; the suggestions are the enhancers configured in Settings, which is also where each one's fixed system prompt lives. The Video tab then offers an Enhance button that shows you the rewrite before you render it. Never applied automatically. Worth setting for LTX, which was trained on long single-paragraph audio-visual captions and degrades on a short prompt: Lightricks drives it with a stock Gemma-4-E2B-it and ships the two system prompts (gemma4_t2v / gemma4_i2v) in the LTX-2 repo."
                : "Id of a chat model that rewrites this model's prompt into a more precise one before rendering. Used when the request carries no reference image, and for img2img too unless the field below names a different one. Any model id is accepted; the suggestions are the enhancers configured in Settings, which is also where each one's fixed system prompt lives. The Images tab then offers an Enhance button that shows you the rewrite before you render it. Never applied automatically."}>Prompt enhancer ({videoMode ? "text-to-video" : "txt2img"})</span></span>
          <div class="cfg-under flex items-center gap-2 !pb-1">
            <Combobox
              bind:value={promptEnhancer}
              options={suggestT2I}
              mono
              placeholder={autoText ? `${autoText} (detected)` : "none"}
              class="flex-1 min-w-0"
              ariaLabel="Prompt enhancer for txt2img"
            />
            {@render enhancerPromptBtn("t2i", promptEnhancerPrompt, textDisabled)}
          </div>
          <!-- Say what this id actually resolves to. Free text plus detection
               means three different sources end up in one box, and which one
               won is the thing that is otherwise invisible. -->
          {#if textDisabled}
            <span class="cfg-under text-label text-txtsecondary">
              No enhancer: the prompt renders exactly as typed.
            </span>
          {:else if !promptEnhancer.trim() && autoText}
            <span class="cfg-under text-label text-txtsecondary">
              Auto-detected beside this model. <button
                type="button"
                class="underline hover:text-txtmain"
                onclick={() => (promptEnhancer = ENHANCER_NONE)}>Don't use one</button
              >
            </span>
          {:else if textMissing}
            {@const near = enhancerDidYouMean(promptEnhancer)}
            <span class="cfg-under text-label text-warning">
              No model with this id is in the catalog: Enhance will fail with a 404.
              {#if near}
                <button
                  type="button"
                  class="underline hover:text-txtmain"
                  onclick={() => (promptEnhancer = near)}>Use {near}</button
                >
              {/if}
            </span>
          {:else if promptEnhancer.trim() && !enhancerMatch}
            <span class="cfg-under text-label {promptEnhancerPrompt.trim() ? 'text-txtsecondary' : 'text-warning'}">
              {promptEnhancerPrompt.trim()
                ? "Using this model's own system prompt."
                : "No Settings row and no system prompt here: it will be called with none."}
            </span>
          {:else if enhancerMatch}
            <span class="cfg-under text-label text-txtsecondary">
              {enhancerMatch.vision ? "Reads the reference image." : "Text only."}
              {promptEnhancerPrompt.trim()
                ? "This model's own system prompt overrides the Settings one."
                : enhancerMatch.systemPrompt.trim()
                  ? ""
                  : "No system prompt configured."}
            </span>
          {/if}
        </div>

        <div class="cfg-row">
          <span class="cfg-name"><span class="cfg-label has-tip" use:tip={videoMode
                ? "Used instead of the one above when the request carries a first-frame reference. The two are not interchangeable: this one has to describe a frame that already exists and narrate forward from it, the other composes a shot from nothing. It should be a vision enhancer, since it is shown the frame. Leave empty to use the text-to-video enhancer in both directions."
                : "Used instead of the one above when the request carries a reference image. Qwen ships the pair (PE-T2I, PE-I2I) and they are not interchangeable: the img2img one rewrites an instruction about a picture that already exists, the txt2img one composes a scene from nothing. Leave empty to use the txt2img enhancer in both directions."}>Prompt enhancer ({videoMode ? "first frame" : "img2img"})</span></span>
          <div class="cfg-under flex items-center gap-2 !pb-1">
            <Combobox
              bind:value={promptEnhancerEdit}
              options={suggestI2I}
              mono
              placeholder={autoEdit
                ? `${autoEdit} (detected)`
                : promptEnhancer.trim()
                  ? "same as above"
                  : "none"}
              class="flex-1 min-w-0"
              ariaLabel="Prompt enhancer for img2img"
            />
            {@render enhancerPromptBtn("i2i", promptEnhancerEditPrompt, editDisabled)}
          </div>
          {#if editDisabled}
            <span class="cfg-under text-label text-txtsecondary">
              No enhancer for edits, even if the txt2img one is set.
            </span>
          {:else if !promptEnhancerEdit.trim() && autoEdit}
            <span class="cfg-under text-label text-txtsecondary">
              Auto-detected beside this model. <button
                type="button"
                class="underline hover:text-txtmain"
                onclick={() => (promptEnhancerEdit = ENHANCER_NONE)}>Don't use one</button
              >
            </span>
          {:else if editMissing}
            {@const near = enhancerDidYouMean(promptEnhancerEdit)}
            <span class="cfg-under text-label text-warning">
              No model with this id is in the catalog: Enhance will fail with a 404.
              {#if near}
                <button
                  type="button"
                  class="underline hover:text-txtmain"
                  onclick={() => (promptEnhancerEdit = near)}>Use {near}</button
                >
              {/if}
            </span>
          {:else if promptEnhancerEdit.trim() && !enhancerEditMatch}
            <span class="cfg-under text-label {promptEnhancerEditPrompt.trim() ? 'text-txtsecondary' : 'text-warning'}">
              {promptEnhancerEditPrompt.trim()
                ? "Using this model's own system prompt."
                : "No Settings row and no system prompt here: it will be called with none."}
            </span>
          {:else if enhancerEditMatch && !enhancerEditMatch.vision}
            <!-- An edit rewriter that cannot see the picture it is rewriting an
                 instruction about is the pairing most likely to be wrong. -->
            <span class="cfg-under text-label text-warning">
              This enhancer is text only, so it will not see the image being edited.
            </span>
          {:else if enhancerEditMatch}
            <span class="cfg-under text-label text-txtsecondary">Reads the reference image.</span>
          {/if}
        </div>
      </div>
    </section>
    <section class="cfg-sec">
      <h2 class="cfg-title">Component files</h2>
      <div class="cfg-cols">
        {@render textRow(SD.vae, plainField(() => vaePath, (x) => (vaePath = x)), { ph: launchFile("--vae") || "ae.safetensors" })}
        {@render textRow(SD.llm, plainField(() => textEncoderPath, (x) => (textEncoderPath = x)), { ph: launchFile("--llm") || "qwen3-4b-q8_0.gguf" })}
        {@render textRow(SD.clipL, plainField(() => clipLPath, (x) => (clipLPath = x)), { ph: launchFile("--clip_l") || "clip_l.safetensors" })}
        {@render textRow(SD.clipG, plainField(() => clipGPath, (x) => (clipGPath = x)), { ph: launchFile("--clip_g") || "clip_g.safetensors" })}
        {@render textRow(SD.t5, plainField(() => t5Path, (x) => (t5Path = x)), { ph: launchFile("--t5xxl") || "t5xxl.safetensors" })}
        {#if videoMode}{@render textRow(SD.audioVae, plainField(() => audioVaePath, (x) => (audioVaePath = x)), { ph: launchFile("--audio-vae") || "none found" })}{/if}
      </div>
    </section>
  {/if}
  {@render accessSection("fast, quality, hd")}
  {@render launchSection()}
{/snippet}

<!-- ---- Voice, segmentation, 3D: one small server each, a handful of settings ---- -->
{#snippet smallForm()}
  <p class="cfg-note mb-2 max-w-[46rem]">
    {#if threeDMode}
      Served by <code>trellis2-server</code> (<code>POST /v1/3d/generations?model=&lt;id&gt;</code>, the source image as the body). It writes a textured GLB, sent back as the answer, or kept under <code>/upstream/&lt;id&gt;/output/&lt;name&gt;</code> with <code>?keep=1</code>. The 512 profile is the tested one: <code>--pipeline 1024</code> resets RDNA3 drivers, so leave it alone on AMD.
    {:else if samMode}
      Served by <code>sam3_server</code> (<code>POST /v1/segment</code>) with box and point prompts. Runs beside the loaded model, on the CPU when VRAM is tight.
    {:else if audioCppMode}
      Served by audio.cpp <code>audiocpp_server</code> (<code>/v1/audio/speech</code>, <code>/v1/audio/transcriptions</code>, <code>/v1/music/generations</code>, <code>/v1/audio/separations</code>). The model is named in a JSON config written when it starts, so the command has no <code>--model</code>. Voice, sampling and style are chosen per request.
    {:else if ttscppMode}
      Served by TTS.cpp <code>tts-server</code> (<code>/v1/audio/speech</code>). One gguf, CPU only. The voice is chosen per request.
    {:else}
      Served by qwentts.cpp <code>tts-server</code> (<code>/v1/audio/speech</code>). The talker loads with its paired codec gguf. The voice is chosen per request.
    {/if}
  </p>
  <section class="cfg-sec">
    <h2 class="cfg-title">Basic</h2>
    <div class="cfg-cols">
      {@render backendRows()}
      {#if audioCppMode}
        {@render numRow(OTHER.device, plainField(() => audioDevice ?? "", (x) => (audioDevice = x === "" ? null : x)), { min: -1, ph: "auto" })}
        {#if config?.audioWeightTypeAuto}
          {@render selRow(OTHER.weight, plainField(() => audioWeightType, (x) => (audioWeightType = x)), audioWeightSel)}
        {/if}
      {/if}
      {@render textRow(OTHER.extra, plainField(() => extraArgs, (x) => (extraArgs = x)), { ph: threeDMode ? "--texture-size 2048" : samMode ? "--no-gpu" : "--temperature 0.7" })}
    </div>
  </section>
  {@render accessSection("")}
  <section class="cfg-sec">
    <h2 class="cfg-title">Launch</h2>
    <div class="cfg-panes">
      <div class="cfg-pane">
        <h3 class="cfg-head">Final launch arguments</h3>
        <textarea value={cmdDraft} readonly spellcheck="false" rows="4" aria-label="Final launch arguments" class="cfg-code"></textarea>
      </div>
      <LaunchEnvPane bind:env />
    </div>
  </section>
{/snippet}

<!-- The per-model system prompt lives behind a button: it is a multi-KB document
     written once and then hardly looked at. -->
{#snippet enhancerPromptBtn(dir: "t2i" | "i2i", value: string, disabled: boolean)}
  <button
    type="button" class="btn btn--sm shrink-0" {disabled} onclick={() => openPromptDialog(dir)}
    use:tip={"The system prompt this model runs its enhancer under, in place of the one in Settings. Qwen ships the exact text as system_prompt.txt in each PE repo; paste it here."}
  >
    {value.trim() ? "Edit prompt" : "Prompt"}
  </button>
{/snippet}

{#if promptDialogDir}
  <Dialog title="System prompt of the {promptDialogDir === 't2i' ? 'txt2img' : 'img2img'} enhancer" width={46} keep onclose={() => (promptDialogDir = "")}>
    <p class="cfg-note !pt-0">
      Sent as the system message of the rewrite request, for this image model only. Empty falls back to the Settings row's prompt, and a rewriter with no prompt at all answers the instruction instead of rewriting it.
    </p>
    <textarea bind:value={promptDraft} spellcheck="false" rows="14" class="cfg-input mt-1 w-full resize-y !rounded-2xl !px-4 !py-3 font-mono" aria-label="Enhancer system prompt"></textarea>
    {#snippet foot()}
      <button type="button" class="btn mr-auto" onclick={() => (promptDraft = "")}>Clear</button>
      <button type="button" class="btn" onclick={() => (promptDialogDir = "")}>Cancel</button>
      <button type="button" class="btn btn--primary" onclick={savePromptDialog}>Apply</button>
    {/snippet}
  </Dialog>
{/if}

<style>
  /* ---- The variants: a list beside the settings, a strip above them when narrow ---- */
  .variants {
    width: 14.75rem;
    flex-shrink: 0;
    overflow-y: auto;
    padding: 0.75rem 0.75rem 1.5rem;
    background: var(--color-side-page);
  }
  .variant {
    display: block;
    width: 100%;
    margin-bottom: 0.125rem;
    padding: 0.5rem 0.75rem 0.625rem;
    border-radius: 0.75rem;
    text-align: left;
    font-size: 0.875rem;
    transition: background-color 150ms;
  }
  .variant:hover {
    background: var(--color-secondary);
  }
  .variant[aria-pressed="true"] {
    background: var(--color-sel);
  }
  :global([data-room~="narrow"]) .variants {
    display: flex;
    gap: 0.375rem;
    width: auto;
    overflow: auto hidden;
    padding: 0.625rem 1.25rem;
  }
  :global([data-room~="narrow"]) .variant {
    flex: none;
    width: 9.5rem;
    margin: 0;
    padding: 0.375rem 0.75rem 0.4375rem;
  }

  .cfg-take {
    display: flex;
    flex: 1 1 34rem;
    align-items: flex-start;
    gap: 1.25rem;
    min-width: 0;
  }
  :global([data-room~="snug"]) .cfg-take {
    display: block;
  }
  .cfg-say {
    margin-top: 0.375rem;
    font-size: 0.8125rem;
    line-height: 1.1875rem;
  }

  /* ---- The sliders ---- */
  .cfg-slides {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(17rem, 1fr));
    gap: 1rem 2.75rem;
    margin-bottom: 1rem;
  }
  .cfg-ctx {
    grid-column: 1 / -1;
  }
  .cfg-slide {
    position: relative;
  }

  /* ---- Rows: forms.css has the plain ones ---- */
  .cfg-spec,
  .cfg-stack {
    padding-top: 0.5rem;
  }
  .cfg-stack > .cfg-under,
  .cfg-spec > .cfg-under {
    padding-top: 0.25rem;
  }
  .cfg-half {
    display: flex;
    align-items: center;
    gap: 0.375rem;
    font-size: 0.8125rem;
    color: var(--color-txtsecondary);
  }
  .cfg-half + .cfg-half {
    margin-left: 0.125rem;
  }
  .cfg-auto {
    display: flex;
    align-items: center;
    gap: 0.375rem;
    font-size: 0.8125rem;
    color: var(--color-txtsecondary);
  }

  /* ---- On a variant: its own settings stand out, the rest is Default's ---- */
  .own .cfg-label {
    font-weight: 600;
  }
  .own::before {
    content: "";
    position: absolute;
    left: -0.8125rem;
    top: 0.9375rem;
    width: 0.375rem;
    height: 0.375rem;
    border-radius: 50%;
    background: var(--color-primary);
  }
  .cfg-slide.own::before {
    top: 0.4375rem;
  }
  .follows .cfg-label {
    color: var(--color-txtsecondary);
  }
  .cfg-row.follows > :global(:not(.cfg-name)),
  .cfg-slide.follows :global(.knob) {
    opacity: 0.6;
    transition: opacity 150ms;
  }
  .cfg-row.follows:hover > :global(:not(.cfg-name)),
  .cfg-row.follows:focus-within > :global(:not(.cfg-name)),
  .cfg-slide.follows:hover :global(.knob),
  .cfg-slide.follows:focus-within :global(.knob) {
    opacity: 1;
  }
  .cfg-back {
    display: grid;
    place-items: center;
    flex: none;
    width: 1.375rem;
    height: 1.375rem;
    border-radius: 50%;
    color: var(--color-txtsecondary);
  }
  .cfg-back:hover {
    background: var(--color-surface);
    color: var(--color-txtmain);
  }
  .only .cfg-row:not(.own),
  .only .cfg-slide:not(.own),
  .only .cfg-note,
  .only .cfg-sec:not(.cfg-launch):not(:has(:global(.own))),
  .only .cfg-slides:not(:has(:global(.own))) {
    display: none;
  }
</style>
