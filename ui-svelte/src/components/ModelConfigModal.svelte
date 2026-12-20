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
  import { tick } from "svelte";
  import { FolderOpen, HelpCircle, Plus, X } from "lucide-svelte";
  import { tip } from "../lib/tooltip";
  import { askConfirm } from "../lib/confirm";
  import VramGauge from "./VramGauge.svelte";
  import LaunchArgsPanes from "./LaunchArgsPanes.svelte";
  import LaunchEnvPane from "./LaunchEnvPane.svelte";
  import Select, { type SelectOption } from "./Select.svelte";
  import Combobox, { type ComboOption } from "./Combobox.svelte";
  import Toggle from "./Toggle.svelte";
  import { estimateSegments, estimateCorrection, otherHoldersText } from "../stores/vram";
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
    nglDisplay,
    noNoMmap,
    ctxTierName,
    parseCtx,
    resolveSpecs,
    specToggle,
  } from "./modelCmdForm";
  import { previewMismatch } from "../lib/previewCheck";

  interface Props {
    modelId: string | null;
    open: boolean;
    onclose: () => void;
    /** Full model id of the row whose gear was clicked. Matched against the
     * resolved variant list to land on the right variant; the family base id
     * (no variant suffix) => the Default entry. */
    openForId?: string;
  }

  let { modelId, open, onclose, openForId = "" }: Props = $props();

  let dialogEl: HTMLDialogElement | undefined = $state();
  // The scrolling body, so a post-save re-seed can restore the reading position.
  let bodyEl: HTMLDivElement | undefined = $state();

  let loading = $state(false);
  let saving = $state(false);
  let saved = $state(false);
  let error = $state<string | null>(null);
  let savedTimer: ReturnType<typeof setTimeout> | undefined;
  let config = $state<ModelConfig | null>(null);

  // Click-to-edit display name (advertised alias -> real id; cascades to variants).
  let editingName = $state(false);
  let nameDraft = $state("");
  // Focus on mount instead of the `autofocus` attribute (a11y_autofocus): the
  // input only exists while editing, so mounting is the moment to focus.
  function focusOnMount(node: HTMLInputElement) {
    node.focus();
    node.select();
  }
  async function commitName() {
    if (!modelId || !config) return;
    editingName = false;
    const next = nameDraft.trim();
    const cur = config.displayName ?? "";
    if (next === cur) return;
    saving = true;
    error = null;
    try {
      if (next === "") await deleteModelDisplayName(modelId);
      else await putModelDisplayName(modelId, next);
      await load();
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
    { value: "", label: "auto (follows device)" },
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
      chatTemplateFile: "", mmprojFile: "", ngramFile: "", ngramIo: "",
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
    return n > 0 ? `on, ${fmtCtx(n)} in VRAM` : "off";
  }
  function strataKvStreamOpts(first: string): { value: string; label: string }[] {
    return [
      { value: "", label: first },
      { value: "-1", label: "Off: the whole K/V in VRAM" },
      ...STRATA_KV_WINDOWS.map((n) => ({ value: String(n), label: `On: ${fmtCtx(n)} window in VRAM` })),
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
  let vaeTiling = $state(""); // "" family default | "on" | "off"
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
  // Blank vaeTiling takes the model's default, which is off for MiniMax-H3
  // (every tile split seams its decode), so the toggle has to know it.
  const vaeTilingDefaultOn = $derived(!(config?.vaeTilingDefaultOff ?? false));
  const vaeTilingOn = $derived(vaeTiling === "on" || (vaeTiling !== "off" && vaeTilingDefaultOn));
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
        : "audio.cpp is not listed: it reads only its own packaged GGUFs, and these weights are in another engine's format. The audio.cpp build of a model is a separate download in Browse.",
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
      open, config, selectedVariant,
      ctx, ctxAuto, kvK, kvV, kvInRam, spec, reasoningOn, reasoningBudget, preserveThinking, flashOn, mmapOn, mlock, threads, parallel, ub, vramTarget, vramAuto, cpuOffload, cpuAuto, device, swapGroup, customArgs, customArgsOff, ctxCheckpoints, audioDevice, audioWeightType,
      dryOn, dryMultiplier, dryBase, dryAllowedLength, specDraftNMax, specDefault, specNgramSizeN, specNgramSizeM, specNgramMinHits,
      vaePath, clipLPath, clipGPath, t5Path, textEncoderPath, offloadToCpu, teOnCpu, vaeOnCpu, vaeTiling, diffusionFa,
      temporalTiling, streamLayers,
      defaultSteps, defaultCfg, defaultSampler, defaultWidth, defaultHeight,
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
    if (!open || !config || !modelId) return;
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
      ctx: v.ctx || base.ctx || 0,
      kvK: v.kvK || base.kvK || "",
      kvV: v.kvV || base.kvV || "",
      kvInRam: v.kvInRam ?? base.kvInRam ?? false,
      vramTargetGB: v.vramTargetGB || base.vramTargetGB || 0,
      cpuOffload: v.cpuOffload || base.cpuOffload || 0,
      spec: v.spec || base.spec || "",
      reasoningFmt: v.reasoningFmt || base.reasoningFmt || "",
      // preserve-thinking defaults on for reasoning variants; off when reasoning off.
      preserveThinking: v.reasoningFmt !== "off" && (v.preserveThinking ?? true),
      slotCache: v.slotCache ?? base.slotCache ?? false,
      flashAttn: v.flashAttn || base.flashAttn || "",
      mmap: v.mmap || base.mmap || "",
      mlock: v.mlock ?? base.mlock ?? false,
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
      directIo: v.directIo ?? base.directIo ?? false,
      noOpOffload: v.noOpOffload ?? base.noOpOffload ?? false,
      noRepack: v.noRepack ?? base.noRepack ?? false,
      kvKDraft: inheritStr(v.kvKDraft, base.kvKDraft),
      kvVDraft: inheritStr(v.kvVDraft, base.kvVDraft),
      kvSwa: inheritStr(v.kvSwa, base.kvSwa),
      cacheReuse: v.cacheReuse || base.cacheReuse || 0,
      cacheRamMB: v.cacheRamMB || base.cacheRamMB || 0,
      cacheIdleSlots: v.cacheIdleSlots || base.cacheIdleSlots || "",
      swaFull: v.swaFull ?? base.swaFull ?? false,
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

  // Hint on the Strata "Parallel slots" knob (Default tab and variants).
  const STRATA_PARALLEL_HINT =
    "Batch slots (Strata --batch): serve N requests at once. Each slot is an extra session sized to the context window, so the context here becomes the per-slot window and each slot's KV comes out of the expert cache. Batched slots do not draft with the MTP head, and a batched model leaves the slot KV cache. Blank keeps the run config's own count.";

  // llama.cpp's kv_cache_types. iq4_nl needs a build with its FA kernel (rdna-boosts GGML_CUDA_FA_QUANTS).
  const KV_OPTS = ["", "f32", "f16", "bf16", "q8_0", "q5_1", "q5_0", "q4_1", "q4_0", "iq4_nl"];

  // Option lists for <Select>. The empty value means "not set" everywhere, but
  // it reads as "default (auto)" on the Default tab and "inherit" on a variant
  // tab, so each list comes in both flavours.
  function optList(values: string[], emptyLabel: string): SelectOption[] {
    return values.map((v) => ({ value: v, label: v === "" ? emptyLabel : v }));
  }
  const KV_SEL_DEFAULT = optList(KV_OPTS, "default (auto)");
  const KV_SEL_INHERIT = optList(KV_OPTS, "inherit");
  const SAMPLER_SEL_DEFAULT = optList(IMG_SAMPLERS,"default");
  const SAMPLER_SEL_INHERIT = optList(IMG_SAMPLERS,"inherit");
  const ONOFF_INHERIT: SelectOption[] = optList(["", "on", "off"], "inherit");
  const NGRAM_IO_OPTS: SelectOption[] = [
    { value: "", label: "Stream from disk (default)" },
    { value: "ram", label: "Keep in RAM" },
  ];
  const STRATA_PLE_IO_OPTS: SelectOption[] = [
    { value: "", label: "Auto (engine decides)" },
    { value: "disk", label: "Stream from disk" },
    { value: "ram", label: "Keep in RAM" },
  ];
  const NGRAM_IO_OPTS_VARIANT: SelectOption[] = [
    { value: "", label: "inherit" },
    { value: "disk", label: "Stream from disk" },
    { value: "ram", label: "Keep in RAM" },
  ];
  const ONOFF_INHERIT_OFF: SelectOption[] = [
    { value: "inherit", label: "inherit (off)" },
    { value: "on", label: "on" },
    { value: "off", label: "off" },
  ];
  const ONOFF_INHERIT_PLAIN: SelectOption[] = [
    { value: "inherit", label: "inherit" },
    { value: "on", label: "on" },
    { value: "off", label: "off" },
  ];
  // Default tab: where the projector sits on the text ids (default + ctx tiers
  // + named variants). Blank IS "ram", so the two share an entry - a stored
  // "ram" normalises to "" on load.
  const audioWeightSel = $derived<SelectOption[]>([
    { value: "", label: `Auto (${config?.audioWeightTypeAuto === "f16" ? "F16" : "Native"} on this backend)` },
    { value: "native", label: "Native", detail: "The file's own types: smallest footprint" },
    { value: "f16", label: "F16", detail: "Dequantize on load: fixes the Vulkan hiss, about twice the VRAM of q8_0" },
  ]);
  const STRATA_READER_SEL: SelectOption[] = [
    { value: "", label: "in RAM (CPU reader, default, no VRAM)" },
    { value: "gpu", label: "on GPU (fast pictures, ~1.5 GB from the expert cache)" },
    { value: "none", label: "none (no picture input)" },
  ];
  const MMPROJ_SEL: SelectOption[] = [
    { value: "", label: "in RAM (default, no VRAM cost)" },
    { value: "gpu", label: "on GPU (fast images, costs VRAM)" },
    { value: "none", label: "none (no image input)" },
  ];
  // The vision tab places the TWIN's projector, and only the twin's. Blank is
  // the twin's own default (VRAM), not the Default tab's pick.
  const MMPROJ_SEL_INHERIT: SelectOption[] = [
    { value: "", label: "on GPU (twin default)" },
    { value: "gpu", label: "on GPU (fast images)" },
    { value: "ram", label: "in RAM (slow images, no VRAM)" },
    { value: "none", label: "none (no vision twin)" },
  ];
  // Any other variant tab: blank inherits the Default tab's pick, whatever it is.
  const MMPROJ_SEL_VARIANT: SelectOption[] = [
    { value: "", label: "inherit (Default tab)" },
    { value: "gpu", label: "on GPU (fast images, costs VRAM)" },
    { value: "ram", label: "in RAM (slow images, no VRAM)" },
    { value: "none", label: "none (no image input on this id)" },
  ];
  const ROPE_SEL_AUTO = optList(["", "none", "linear", "yarn"], "auto");
  const ROPE_SEL_INHERIT = optList(["", "none", "linear", "yarn"], "inherit");
  const SPLIT_SEL_AUTO = optList(["", "none", "layer", "row", "tensor"], "auto");
  const SPLIT_SEL_INHERIT = optList(["", "none", "layer", "row", "tensor"], "inherit");
  const DEVICE_SEL: SelectOption[] = [
    { value: "gpu", label: "GPU" },
    { value: "cpu", label: "CPU only" },
  ];
  const OFFLOAD_SEL_AUTO: SelectOption[] = [
    { value: "", label: "auto (sizer decides)" },
    { value: "on", label: "on (force offload)" },
    { value: "off", label: "off (keep on GPU)" },
  ];
  const OFFLOAD_SEL_INHERIT: SelectOption[] = [
    { value: "", label: "inherit" },
    { value: "on", label: "on (force offload)" },
    { value: "off", label: "off (keep on GPU)" },
  ];
  const REFEDIT_SEL_AUTO: SelectOption[] = [
    { value: "", label: "auto (detect from name)" },
    { value: "on", label: "on (reference edit)" },
    { value: "off", label: "off (img2img)" },
  ];
  const REFEDIT_SEL_INHERIT: SelectOption[] = [
    { value: "", label: "inherit" },
    { value: "on", label: "on (reference edit)" },
    { value: "off", label: "off (img2img)" },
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
  // Where the trained length sits on the (extended) slider track, as a %.
  const nativePct = $derived(
    maxCtx > nativeCtx ? ((nativeCtx - CTX_MIN) / (maxCtx - CTX_MIN)) * 100 : 100,
  );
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
    return b === "draft-dflash" && DFLASH_NAMES[config?.draftVariant ?? ""] ? `draft-dflash (${draftVariantName})` : b;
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

  $effect(() => {
    if (open && dialogEl) {
      dialogEl.showModal();
      void load();
    } else if (!open && dialogEl) {
      dialogEl.close();
    }
  });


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
      defaultSteps: 0, defaultCfg: 0, defaultSampler: "", defaultWidth: 0, defaultHeight: 0,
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

  // True when a ctx tier carries nothing but its ctx value, so it round-trips as
  // a compact ctxVariants int instead of a full named variant.
  function ctxTierIsPure(v: ModelVariant): boolean {
    return (
      !v.vramTargetGB && !v.kvK && !v.kvV && !v.spec && !v.ub && !v.mmproj &&
      !v.reasoningFmt && !v.unlisted &&
      v.ctxCheckpoints == null && v.dry == null && v.preserveThinking == null && v.slotCache == null && !v.kvInRam && !v.cpuOffload &&
      !v.flashAttn && !v.mmap && !v.mlock && !v.threads && !v.parallel && !v.extraArgs && !v.customArgs && !v.env && !v.chatTemplateFile && !v.mmprojFile && !v.ngramFile && !v.ngramIo &&
      !v.dryMultiplier && !v.dryBase && !v.dryAllowedLength &&
      v.temp == null && v.topK == null && v.topP == null && v.minP == null && v.presencePenalty == null &&
      !v.specDraftNMax && !v.specDefault && !v.specNgramSizeN && !v.specNgramSizeM && !v.specNgramMinHits
    );
  }

  // keepView: re-seed in place after a save instead of landing on the tab the
  // modal was originally opened for. Saving from a variant used to drop you back
  // on Default at the top of the page - the config had not changed tab, only the
  // re-seed had forgotten which one you were on.
  async function load(keepView = false) {
    if (!modelId) return;
    const keepName = keepView ? (selectedV?.name ?? "") : "";
    const keepScroll = keepView ? (bodyEl?.scrollTop ?? 0) : 0;
    loading = true;
    error = null;
    try {
      const cfg = await getModelConfig(modelId);
      config = cfg;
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
          if (openForId.endsWith("-" + v.name) && v.name.length > chosen.length) chosen = v.name;
        }
      }
      selectedV = chosen
        ? ([...variants, ...ctxTiers, ...defaultVariants].find((v) => v.name === chosen) ?? null)
        : null;
      // The re-seed re-renders the body, which resets its scroll. Put it back on
      // the next frame, once the new content has laid out.
      if (keepScroll > 0) requestAnimationFrame(() => bodyEl?.scrollTo({ top: keepScroll }));
      // Fetch each variant's own launch cmd so blank mmap checkboxes reflect that
      // variant's placement (not the base's). Best-effort, parallel, non-blocking.
      const idSet = new Set(get(models).map((m) => m.id));
      const cmds: Record<string, string> = {};
      await Promise.all(
        [...variants, ...ctxTiers, ...defaultVariants].map(async (v) => {
          const vid = `${modelId}-${v.name}`;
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
      open, config, selectedVariant,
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
    if (!open || !config || !modelId || imageMode || audioMode || samMode || threeDMode || isVllm) return;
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
    open;
    if (!open || !modelId || imageMode || audioMode || samMode || threeDMode || isVllm || strataMode) {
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
        selV && get(models).some((m) => m.id === `${modelId}-${selV.name}`)
          ? `${modelId}-${selV.name}`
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
            ctx: selectedV.ctx ? Number(selectedV.ctx) : ctxAuto ? undefined : Number(ctx),
            kvK: selectedV.kvK || kvK || undefined,
            kvV: selectedV.kvV || kvV || undefined,
            kvInRam: selectedV.kvInRam ?? kvInRam,
            // Send the RESOLVED spec (blank => the Default tab's, then the
            // generator default) so the server charges the draft's VRAM, matching
            // what generate bakes. A raw blank would drop to undefined and
            // under-report.
            spec: vEffSpecs.length ? vEffSpecs.join("+") : "none",
            kvSwa: inheritStr(selectedV.kvSwa, adv.kvSwa) || undefined,
            kvKDraft: inheritStr(selectedV.kvKDraft, adv.kvKDraft) || undefined,
            kvVDraft: inheritStr(selectedV.kvVDraft, adv.kvVDraft) || undefined,
            vram: selectedV.vramTargetGB ? Number(selectedV.vramTargetGB) : vramAuto ? undefined : Number(vramTarget),
            cpuOffload: selectedV.cpuOffload ? Number(selectedV.cpuOffload) : cpuAuto ? undefined : Number(cpuOffload),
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
        [...variants, ...ctxTiers, ...defaultVariants].some((v) => v.name && id.endsWith(`-${v.name}`));
      estimateOwnLaunch = selV
        ? estId === `${modelId}-${selV.name}` || modelId.endsWith(`-${selV.name}`)
        : !isTwinId(modelId);
      estimate = res;
    } catch (e) {
      if (seq !== estSeq) return;
      estimateError = e instanceof Error ? e.message : String(e);
      estimate = null;
    }
  }

  // Wheel-to-adjust for numeric/range inputs: scrolling over the field nudges
  // its value by `step` and swallows the event so the modal body doesn't scroll
  // at the same time. Dispatches `input` so Svelte's bind:value picks it up.
  function wheelAdjust(node: HTMLInputElement) {
    function onwheel(e: WheelEvent) {
      if (node.disabled) return;
      // Only adjust when the field is focused; otherwise let the page scroll.
      if (document.activeElement !== node) return;
      e.preventDefault();
      const step = Number(node.step) || 1;
      const dir = e.deltaY < 0 ? 1 : -1;
      const cur = node.value === "" ? 0 : Number(node.value);
      const min = node.min !== "" ? Number(node.min) : -Infinity;
      const max = node.max !== "" ? Number(node.max) : Infinity;
      const next = Math.min(max, Math.max(min, cur + dir * step));
      node.value = String(next);
      node.dispatchEvent(new Event("input", { bubbles: true }));
    }
    node.addEventListener("wheel", onwheel, { passive: false });
    return { destroy: () => node.removeEventListener("wheel", onwheel) };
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
      ctxVariants: ctxTiers.filter(ctxTierIsPure).map((v) => v.ctx ?? 0).filter((n) => n > 0),
      variants: [...variants, ...ctxTiers.filter((v) => !ctxTierIsPure(v))],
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

  // Remove a tab from whichever bucket holds it (per-model variant, ctx tier, or
  // fleet-wide default variant). Fleet-wide removals save globally.
  async function removeVariantEntry(name: string) {
    const ok = await askConfirm({
      title: `Delete variant "${name}"?`,
      body: "This cannot be undone until you save.",
      confirmLabel: "Delete",
      danger: true,
    });
    if (!ok) return;
    variants = variants.filter((v) => v.name !== name);
    ctxTiers = ctxTiers.filter((v) => v.name !== name);
    defaultVariants = defaultVariants.filter((v) => v.name !== name);
    if (selectedV?.name === name) selectedV = null;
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
  // Variant checkpoints: undefined/null => inherit the model-wide default.
  function setVCheckpointsInherit(inherit: boolean) {
    if (selectedV) selectedV.ctxCheckpoints = inherit ? null : 0;
  }
  // Variant DRY: null/undefined => inherit (sampler default on); else explicit.
  function vDryValue(): string {
    if (!selectedV || selectedV.dry == null) return "inherit";
    return selectedV.dry ? "on" : "off";
  }
  function setVDry(val: string) {
    if (selectedV) selectedV.dry = val === "inherit" ? null : val === "on";
  }
  // Variant slot-cache: null/undefined => inherit the model-wide flag; else explicit.
  function vSlotCacheValue(): string {
    if (!selectedV || selectedV.slotCache == null) return "inherit";
    return selectedV.slotCache ? "on" : "off";
  }
  function setVSlotCache(val: string) {
    if (selectedV) selectedV.slotCache = val === "inherit" ? null : val === "on";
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
  // A variant's "inherit by zero" number field: show blank for 0 so the
  // placeholder (the inherited value) surfaces instead of a literal "0".
  function vnum(n: number | null | undefined): string {
    return n ? String(n) : "";
  }
  // vnum's null-aware twin for the sampler defaults, where 0 is a pinned value
  // and only null/undefined means "inherit" — vnum would render a pinned 0 as an
  // empty box, and the next save would read it back as inherit.
  function vsamp(n: number | null | undefined): string {
    return n == null ? "" : String(n);
  }
  function vsampSet(e: Event): number | null {
    const s = (e.currentTarget as HTMLInputElement).value;
    return s === "" || Number.isNaN(Number(s)) ? null : Number(s);
  }

  // A native <dialog> only closes on Escape; its ::backdrop is part of the
  // dialog element itself, so an outside click arrives here with the dialog as
  // target. Hit-test the box rather than trusting target === dialogEl: the panel
  // is a child that fills it, but a Select popover or a drag that starts inside
  // and ends outside would otherwise read as a backdrop click. mousedown (not
  // click) so releasing a text selection past the edge doesn't dismiss it.
  function backdropClose(e: MouseEvent) {
    if (e.target !== dialogEl) return;
    const r = dialogEl.getBoundingClientRect();
    const inside = e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom;
    if (!inside) void requestClose();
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
    if (previewLie) console.error(`[ModelConfigModal] ${modelId}: preview disagrees with the saved launch: ${previewLie}`);
  });

  // Every dismissal path (X, Close, Escape, backdrop) funnels through here so
  // the guard can't be walked around; Save/Reset close on their own terms.
  async function requestClose() {
    if (dirty) {
      const ok = await askConfirm({
        title: "Discard unsaved changes?",
        body: "The edits to this model's parameters have not been saved.",
        confirmLabel: "Discard",
        danger: true,
      });
      if (!ok) return;
    }
    dialogEl?.close();
  }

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
      clearTimeout(savedTimer);
      savedTimer = setTimeout(() => (saved = false), 2000);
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
      onclose();
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      saving = false;
    }
  }
</script>

<dialog
  bind:this={dialogEl}
  onclose={onclose}
  oncancel={(e) => {
    // Escape fires "cancel" and would close before the guard can ask; take the
    // dismissal over ourselves instead.
    e.preventDefault();
    void requestClose();
  }}
  onmousedown={backdropClose}
  class="bg-surface text-txtmain rounded-lg shadow-xl max-w-[640px] w-full max-h-[calc(90vh/var(--qm-scale))] p-0 backdrop:bg-black/50 m-auto"
>
  <div class="flex flex-col max-h-[calc(90vh/var(--qm-scale))]">
    <div class="flex justify-between items-center p-4 border-b border-card-border">
      <h2 class="text-xl font-bold pb-0">
        Model parameters
        {#if config}
          {@const suffix = selectedVariant && !config.id.endsWith(`-${selectedVariant}`) ? `-${selectedVariant}` : ""}
          {#if editingName}
            <input
              class="text-base font-mono font-normal bg-background border border-card-border rounded px-1 py-0.5 text-txtmain w-64"
              bind:value={nameDraft}
              onblur={commitName}
              onkeydown={(e) => { if (e.key === "Enter") commitName(); else if (e.key === "Escape") editingName = false; }}
              placeholder={config.id}
              use:focusOnMount
            />
          {:else}
            <button
              type="button"
              class="text-base font-mono font-normal text-txtsecondary hover:text-txtmain hover:underline decoration-dotted"
              use:tip={"Click to rename (advertised name; real id still routes, cascades to variants)"}
              onclick={() => { nameDraft = config?.displayName ?? ""; editingName = true; }}
            >{(config.displayName || config.id) + suffix}</button>
          {/if}
        {/if}
      </h2>
      <button onclick={requestClose} class="text-txtsecondary hover:text-txtmain transition-colors" aria-label="Close">
        <X size={18} />
      </button>
    </div>

    <!-- Sticky live estimate: stays pinned above the scrolling form so the memory
         cost of the current tuning is always visible while editing. -->
    {#if config && !loading && !imageMode && !audioMode && !samMode && !threeDMode && !isVllm}
      <!-- data-shot: the crop anchor for the site's load-plan screenshot
           (scripts/shots.mjs, "model-config-vram"). Not a style hook. -->
      <div data-shot="load-plan" class="px-4 py-2 border-b border-card-border bg-background/60 shrink-0">
        {#if estimateError}
          <p class="font-mono text-xs text-error">{estimateError}</p>
        {:else if estimate}
          {#if previewLie}
            <p class="font-mono text-xs text-error mb-1.5" role="alert">
              ⚠ This preview is wrong: it is {previewLie}. The numbers below are not what this tab launches; please report it.
            </p>
          {/if}
          <div class="flex items-start gap-3">
            <span class="text-micro font-medium uppercase tracking-wide text-txtsecondary shrink-0 leading-tight pt-0.5">Est.<br />load</span>
            <div class="flex-1 min-w-0">
              <!-- The headline is the estimate less the measured correction,
                   which is drawn hatched over the end of the parts. -->
              <VramGauge
                usedMb={(estimate.estVramGB - (estimate.credit?.gb ?? 0)) * 1024}
                totalMb={estimate.targetVramGB * 1024}
                height="0.55rem"
                showLabel={true}
                showLegend={true}
                segments={estimateSegments(estimate, kvInRam)}
                correction={estimateCorrection(estimate)}
              />
            </div>
            <div class="flex gap-3 font-mono text-[0.7rem] tabular-nums shrink-0">
              <div class="text-center leading-tight">
                <div class="text-micro font-medium uppercase tracking-wide text-txtsecondary">CTX</div>
                <div class="text-txtmain" use:tip={estSlots > 1 ? `Per-slot window; the shared pool (-c) is ${estSlots} x this` : "Context window"}>{fmtCtx(estimate.ctx)}{estSlots > 1 ? `×${estSlots}` : ""}</div>
              </div>
              <div class="text-center leading-tight">
                <div class="text-micro font-medium uppercase tracking-wide text-txtsecondary">RAM</div>
                <div class={estimate.ramExceeded ? "text-error" : "text-txtmain"}>
                  {estimate.estRamGB.toFixed(1)}{estimate.maxRamGB ? `/${estimate.maxRamGB.toFixed(0)}` : ""}G
                </div>
              </div>
              {#if estimate.strata}
                <!-- Strata has no layer placement: every layer is on the GPU and
                     the experts stream through a cache, so the readouts are the
                     cache's size and the KV type that shaped it. -->
                <div class="leading-tight">
                  <div use:tip={"Expert slots the GPU cache holds; the rest stream from host RAM on a miss"}><span class="text-txtsecondary">Slots</span> {estimate.strataProfiled ? (estimate.expertSlots ?? 0).toLocaleString() : "-"}</div>
                  <div use:tip={"KV cache type"}><span class="text-txtsecondary">KV</span> {estimate.strataKv || "-"}</div>
                  {#if estimate.strataKvResident}
                    <div use:tip={`KV streaming: ${fmtCtx(estimate.strataKvResident)} of each attention layer stays in VRAM, the whole K/V sits in ${(estimate.kvPinnedRamGB ?? 0).toFixed(1)} GB of pinned RAM (counted in RAM)`}><span class="text-txtsecondary">Stream</span> {(estimate.kvPinnedRamGB ?? 0).toFixed(1)}G</div>
                  {/if}
                </div>
              {:else}
                <div class="leading-tight">
                  <div use:tip={"GPU layers"}><span class="text-txtsecondary">GPU</span> {nglDisplay(estimate.ngl, config.blockCount)}</div>
                  <div use:tip={"CPU-offloaded MoE layers"}><span class="text-txtsecondary">MoE</span> {estimate.nCpuMoe}</div>
                </div>
              {/if}
            </div>
          </div>
          {#if estimate.strata && !estimate.strataProfiled}
            <p class="mt-1 font-mono text-[0.65rem] text-txtsecondary">
              No VRAM profile for this Strata model yet, so the bar shows its whole budget (the engine fills exactly that much). QM measures one the first time the model loads.
            </p>
          {:else if estimate.strata && config.strata?.fit?.source}
            {@const fit = config.strata.fit}
            <p class="mt-1 font-mono text-[0.65rem] text-txtsecondary">
              {#if fit.source === "measured"}
                VRAM profile fitted from {fit.loads} load{fit.loads === 1 ? "" : "s"}{fit.engine ? ` (engine ${fit.engine})` : ""}.
              {:else}
                Built-in VRAM profile; QM refines it from this model's own loads.
              {/if}
              {#if fit.lastSlots}
                Last load: {fit.lastSlots.toLocaleString()} slots{fit.lastPredicted ? `, predicted ${fit.lastPredicted.toLocaleString()}` : ""}.
              {/if}
            </p>
          {/if}
          {#if estimate.ramExceeded}
            <p class="mt-1 font-mono text-[0.65rem] text-error">⚠ Estimated RAM exceeds the configured ceiling.</p>
          {/if}
          {#if estimate.overCardGB}
            <p class="mt-1 font-mono text-[0.65rem] text-warning">
              ⚠ Too big for this card: it needs about {(estimate.needGB ?? 0).toFixed(1)} GB, and the card has {(estimate.cardRoomGB ?? 0).toFixed(1)} GB for models{estimate.cardTotalGB ? ` (${estimate.cardTotalGB.toFixed(1)} GB less the ${(estimate.desktopGB ?? 0).toFixed(1)} GB the desktop uses)` : ""}. The context and the GPU placement are both pinned, so nothing shrinks to fit: Windows pages the rest into system RAM and generation slows. Lower the context{estSlots > 1 ? " or the parallel slots" : ""}, or let QM choose the placement.
            </p>
          {:else if estimate.liveShortGB}
            <p class="mt-1 font-mono text-[0.65rem] text-warning">
              ⚠ Only {(estimate.liveFreeGB ?? 0).toFixed(1)} GB of VRAM is free right now, and this model needs about {(estimate.needGB ?? 0).toFixed(1)} GB, so it can't load until more is released. {otherHoldersText(estimate)}
            </p>
          {/if}
          {#if estimate.heldBackGB}
            <p class="mt-1 font-mono text-[0.65rem] text-warning">
              ⚠ Next launch holds back {estimate.heldBackGB.toFixed(1)} GB: this model's last load spilled into system RAM, so it is placed against {estimate.targetVramGB.toFixed(1)} GB{estimate.plannedVramGB ? ` instead of ${estimate.plannedVramGB.toFixed(1)} GB` : ""}{estimate.plannedCtx && estimate.plannedCtx !== estimate.ctx ? ` and gets ${fmtCtx(estimate.ctx)} instead of ${fmtCtx(estimate.plannedCtx)}` : ""}. Clears once that much more VRAM is free, or on a restart.
            </p>
          {/if}
        {:else}
          <p class="font-mono text-xs text-txtsecondary">Estimating…</p>
        {/if}
      </div>
    {/if}

    <div bind:this={bodyEl} class="overflow-y-auto flex-1 p-4 space-y-4 pretty-scroll">
      {#if loading}
        <p class="text-txtsecondary">Loading…</p>
      {:else if error}
        <p class="text-error text-sm font-mono whitespace-pre-wrap">{error}</p>
      {/if}

      {#snippet hint(text: string)}
        <!-- lucide glyph rather than the hand-drawn "?" bubble: that one needed a
             sub-11px font to fit inside its circle, which the scale no longer has. -->
        <span class="inline-flex shrink-0 text-txtsecondary cursor-help hover:text-txtmain" use:tip={text} aria-label={text}>
          <HelpCircle size={12} />
        </span>
      {/snippet}

      <!-- A setting the custom launch arguments own: the flag is the truth and
           the control under it is ignored. Paired with `disabled` at the site. -->
      <!-- The per-model system prompt lives behind a button rather than in a
           textarea on the form: it is a multi-KB document that would push every
           other image knob off the screen, and it is written once and then never
           looked at again. The dot is the only thing the form has to say about
           it - whether there is one. -->
      {#snippet enhancerPromptBtn(dir: "t2i" | "i2i", value: string, off: boolean)}
        <button
          type="button"
          class="px-2 py-1 rounded text-xs shrink-0 border transition-colors {value.trim()
            ? 'border-info text-info hover:bg-info hover:text-btn-primary-text'
            : 'border-card-border text-txtsecondary hover:text-txtmain'}"
          disabled={off}
          onclick={() => openPromptDialog(dir)}
          use:tip={"The system prompt this model runs its enhancer under, overriding the Settings row's. Qwen ships the exact text as system_prompt.txt in each PE repo; paste it here."}
        >
          {value.trim() ? "Prompt ●" : "Prompt"}
        </button>
      {/snippet}

      {#snippet knobBadge(knobs: string | string[])}
        {@const locks = customKnobs(knobs)}
        {#if locks.length}
          <span
            class="inline-flex shrink-0 items-center rounded bg-warning/10 px-1 py-0.5 font-mono text-[0.6rem] font-normal normal-case text-warning cursor-help"
            use:tip={`Set by ${locks.map((l) => `"${l.text}"`).join(" and ")} in Custom launch arguments. This control is ignored until ${locks.length === 1 ? "that flag is" : "those flags are"} removed.`}
            aria-label="set by custom launch arguments"
          >{locks.map((l) => l.text).join(" ")}</span>
        {/if}
      {/snippet}

      <!-- "Borrowed" badge for a sidecar that is not in this model's folder: it
           came from a header-compatible family member (internal/autogen/family.go).
           Without it the draft-mtp / draft-dflash chips — and the vision twin —
           claim a capability the folder visibly has no file for, which reads as
           a bug. Same wording for both so the badge means one thing. -->
      {#snippet borrowedBadge(text: string, label: string)}
        <span
          class="rounded border border-card-border px-1.5 py-px text-[10px] uppercase tracking-wide text-txtsecondary cursor-help"
          use:tip={text}>{label}</span>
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
          {@render borrowedBadge(
            `Projector file set by hand: the vision twin loads ${mmprojPinned}. Discovery and family inheritance are ignored while this is set - clear the Projector file field to go back to them.`,
            "pinned",
          )}
        {:else if config?.mmprojInherited}
          {@render borrowedBadge(
            `This model's folder ships no image projector. The vision twin loads ${config.mmprojPath ?? "a sibling's projector"}, borrowed from another quant or a finetune with the same architecture, layer count, embedding width and vocabulary. Put an mmproj next to this model to use that one instead.`,
            "borrowed",
          )}
        {/if}
      {/snippet}

      <!-- Speculative backend picker, shared by the Default and Variant tabs.
           Three states in one row: Auto (spec unset => whatever the generator
           picks, shown read-only beside the toggle), an explicit chain (chips),
           and nothing picked (stored as "none" = speculation off). "none" is a
           state rather than a chip of its own — as a peer checkbox it read like
           a backend you could combine with the others. -->
      {#snippet specRow(cur: string | undefined, set: (v: string) => void, disabled = false, inherited?: string)}
        {@const auto = (cur ?? "") === ""}
        {@const picked = activeSpecs(cur, inherited)}
        <div class="flex flex-wrap items-center gap-x-2 gap-y-1 {disabled ? 'opacity-40' : ''}">
          <label class="flex items-center gap-1.5 text-xs text-txtsecondary whitespace-nowrap">
            <Toggle size="sm" checked={auto} onchange={(on) => set(on ? "" : picked.length ? picked.join("+") : "none")} {disabled} /> Auto
          </label>
          {#if auto}
            <span class="font-mono text-xs text-txtsecondary">{picked.length ? picked.map(specLabel).join(" + ") : "none"}</span>
            {#if config?.isDflash && !picked.includes("draft-dflash")}
              <!-- A button, not a tooltip-only hint: the tip was the one place that
                   said "turn Auto off", and a tap never shows a tip on a phone. -->
              <button type="button" class="chip-toggle disabled:opacity-40" aria-pressed="false" {disabled} onclick={() => set(specToggle(picked.join("+") || "none", "draft-dflash", true))} use:tip={`${draftName || "The drafter"} is opt-in, never auto-picked: its own weights and KV grow against the budget over a long session. This turns Auto off and pins the chain to what Auto picks now, with draft-dflash in place of any MTP drafter.`}>Use {draftVariantName} drafter</button>
            {/if}
          {:else}
            {#each specBackends as b}
              <button type="button" class="chip-toggle disabled:opacity-40" aria-pressed={picked.includes(b)} disabled={disabled} onclick={() => set(specToggle(cur, b, !picked.includes(b)))} use:tip={b === "draft-dflash" && draftName ? `-md ${draftName}` : undefined}>{specLabel(b)}</button>
            {/each}
            {#if picked.length === 0}
              <span class="text-xs text-txtsecondary">none (speculation off)</span>
            {/if}
          {/if}
        </div>
      {/snippet}

      {#if config}
        <!-- Strata: the same row, read-only. A run config belongs to exactly one
             Strata install (no gguf), and a llama pin would be refused by
             autogen, so the picker lists only that install's row. -->
        {#if strataMode && config.strata}
          {@const st = config.strata}
          <div class="flex items-center gap-2">
            <span class="text-txtsecondary text-sm">Backend</span>
            {@render hint(`Strata engine. This model is a Strata run config${st.family ? ` (${st.family}${st.baseModel ? `, ${st.baseModel}` : ""})` : ""}, which belongs to this install, so there is no other backend to pick.`)}
            <Select
              value={strataBackendRow?.id ?? ""}
              options={strataBackendRow ? backendPickOptions([strataBackendRow]) : [{ value: "", label: "Strata" }]}
              disabled
              ariaLabel="Backend"
              class="ml-auto w-56"
            />
          </div>
        {/if}
        {#if classBackends.length > 0 && !strataMode}
          <div class="flex items-center gap-2">
            <span class="text-txtsecondary text-sm">Backend</span>
            {@render hint("Which inference backend serves this model. Auto uses the ★ default for the model's class (Settings → Backends). Switching backend kind changes which knobs apply.")}
            <Select bind:value={backend} options={backendSel} ariaLabel="Backend" class="ml-auto w-56" />
          </div>
          {#if audioEngineNote}
            <p class="text-xs text-txtsecondary -mt-1">{audioEngineNote}</p>
          {/if}
          {#if isVllm}
            <div class="rounded border border-card-border p-3 space-y-2">
              <p class="text-xs text-txtsecondary">vLLM backend - llama.cpp knobs below are ignored. Context sets <span class="font-mono">--max-model-len</span>; blank sizes it against the VRAM budget.</p>
              <label class="flex items-center gap-2 text-sm">
                <span>GPU memory utilization</span>
                {@render hint("--gpu-memory-utilization: fraction of each GPU vLLM may fill (weights + KV + activations). Blank derives it from the VRAM budget and the card's size, and pins the KV pool with --kv-cache-memory-bytes. Setting it hands KV sizing back to vLLM (needed for vLLM older than 0.11).")}
                <input type="number" min="0.1" max="1" step="0.05" bind:value={vllmGpuUtil} class="cfg-input w-24 ml-auto" placeholder="0.90" />
              </label>
              <label class="flex items-center gap-2 text-sm">
                <span>Tensor parallel size</span>
                {@render hint("--tensor-parallel-size: shard the model across N GPUs. Default 1 (single GPU).")}
                <input type="number" min="1" step="1" bind:value={vllmTensorParallel} class="cfg-input w-24 ml-auto" placeholder="1" />
              </label>
              <label class="flex items-center gap-2 text-sm">
                <span>Tokenizer</span>
                {@render hint("--tokenizer: the base model's tokenizer (Hugging Face repo id or a local path). vLLM recommends this over the one converted out of the GGUF, which is slow and unstable. Blank omits the flag - it is never guessed, since the discovered model only knows its local folder name.")}
                <input type="text" bind:value={vllmTokenizer} class="cfg-input flex-1 ml-auto" placeholder="Qwen/Qwen3-8B" />
              </label>
              <div class="flex items-center gap-2 text-sm">
                <span>Tool-call parser</span>
                {@render hint("--tool-call-parser (with --enable-auto-tool-choice): the model family's tool-call format. vLLM rejects every request carrying tools without one. Blank picks it from the architecture when known (the launch parameters show the result); 'none' turns tool calling off. A wrong parser does not error, it leaves tool calls as plain text in the reply.")}
                <Combobox bind:value={vllmToolParser} options={VLLM_TOOL_PARSERS} class="flex-1 ml-auto" placeholder="auto" mono ariaLabel="vLLM tool-call parser" />
              </div>
            </div>
          {/if}
        {/if}
        {#if imageMode}
        <!-- Image (diffusion / sd-server) form. Mirrors the Default tab's design
             but with diffusion-relevant knobs: external component paths, placement,
             and per-model generation defaults. No KV/ctx/spec; no estimate. Variants
             are generation presets (steps/cfg/size) inheriting the model's paths. -->
        <div class="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            class="px-2.5 py-1 rounded text-xs font-mono border transition-colors {selectedV === null
              ? 'bg-primary text-white border-primary'
              : 'border-card-border text-txtsecondary hover:text-txtmain'}"
            onclick={() => (selectedV = null)}
          >default</button>
          {#each variants as v (v.name)}
            <span class="inline-flex items-center rounded border overflow-hidden {selectedV === v ? 'border-primary' : 'border-card-border'}">
              <button
                type="button"
                class="px-2.5 py-1 text-xs font-mono transition-colors {selectedV === v ? 'bg-primary text-white' : 'text-txtsecondary hover:text-txtmain'}"
                onclick={() => (selectedV = v)}>{v.name || "(unnamed)"}</button>
              <button
                type="button"
                use:tip={"Remove preset"}
                aria-label="Remove preset {v.name}"
                class="px-1.5 py-1 text-xs {selectedV === v ? 'bg-primary text-white hover:bg-black/25' : 'text-txtsecondary hover:text-error'}"
                onclick={() => removeVariantEntry(v.name)}>×</button>
            </span>
          {/each}
          <button
            type="button"
            use:tip={"Add a generation preset (steps / cfg / size), inheriting this model's paths"}
            class="px-2.5 py-1 rounded text-xs font-semibold border border-dashed border-info text-info hover:bg-info hover:text-btn-primary-text transition-colors"
            onclick={addImageVariantEntry}>+ preset</button>
        </div>

        {#if selectedV === null}
        <div class="grid grid-cols-2 gap-3">
          <div class="col-span-2 font-mono text-[0.6rem] uppercase tracking-wider text-txtsecondary">Component paths</div>
          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              VAE
              {@render hint("--vae. External VAE file (decodes the latent to pixels). A diffusion-only GGUF needs this supplied separately.")}
              {@render knobBadge("vaePath")}
            </span>
            <input type="text" bind:value={vaePath} class="cfg-input" placeholder="e.g. /models/ae.safetensors" spellcheck="false" disabled={knobOwned("vaePath")} />
          </label>
          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Text encoder (LLM)
              {@render hint("--llm. Text-encoder model for Z-Image / Lumina-family diffusion (e.g. a Qwen3 GGUF). Use this OR the CLIP/T5 encoders below, per the model family.")}
              {@render knobBadge("textEncoderPath")}
            </span>
            <input type="text" bind:value={textEncoderPath} class="cfg-input" placeholder="e.g. /models/qwen3-4b-q8_0.gguf" spellcheck="false" disabled={knobOwned("textEncoderPath")} />
          </label>
          <label class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              CLIP-L
              {@render hint("--clip_l. CLIP-L text encoder (SD/SDXL/Flux).")}
              {@render knobBadge("clipLPath")}
            </span>
            <input type="text" bind:value={clipLPath} class="cfg-input" placeholder="clip_l.safetensors" spellcheck="false" disabled={knobOwned("clipLPath")} />
          </label>
          <label class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              CLIP-G
              {@render hint("--clip_g. CLIP-G text encoder (SDXL).")}
              {@render knobBadge("clipGPath")}
            </span>
            <input type="text" bind:value={clipGPath} class="cfg-input" placeholder="clip_g.safetensors" spellcheck="false" disabled={knobOwned("clipGPath")} />
          </label>
          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              T5-XXL
              {@render hint("--t5xxl. T5-XXL text encoder (Flux / SD3).")}
              {@render knobBadge("t5Path")}
            </span>
            <input type="text" bind:value={t5Path} class="cfg-input" placeholder="t5xxl.safetensors" spellcheck="false" disabled={knobOwned("t5Path")} />
          </label>

          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Target VRAM
              {@render hint("How much VRAM to size this model against (--max-vram). Auto = the global target. sd.cpp graph-cuts to fit it; lower it to leave headroom for other apps.")}
              {@render knobBadge("maxVram")}
              <span class="ml-auto font-mono text-txtmain">
                {vramAuto ? (globalTargetGB ? `auto · ${globalTargetGB.toFixed(1)} GB` : "auto") : `${Number(vramTarget).toFixed(1)} GB`}
              </span>
            </span>
            <div class="flex items-center gap-3">
              <label class="flex items-center gap-1.5 text-xs text-txtsecondary whitespace-nowrap">
                <Toggle size="sm" bind:checked={vramAuto} /> Auto
              </label>
              <input type="range" min="0" max={maxVram} step="0.5" bind:value={vramTarget} disabled={vramAuto || knobOwned("maxVram")} use:wheelAdjust class="flex-1 disabled:opacity-40" />
              <span class="text-xs text-txtsecondary font-mono whitespace-nowrap">max {maxVram.toFixed(0)}G</span>
            </div>
          </label>

          <div class="col-span-2 font-mono text-[0.6rem] uppercase tracking-wider text-txtsecondary mt-1">Generation defaults</div>
          <label class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              Steps
              {@render hint("--steps. Default sampling steps when a request omits it. Turbo/LCM models need few (e.g. 8); standard models 20-30. Empty = sd-server default.")}
              {@render knobBadge("defaultSteps")}
            </span>
            <input type="number" min="0" step="1" bind:value={defaultSteps} use:wheelAdjust class="cfg-input" placeholder="default" disabled={knobOwned("defaultSteps")} />
          </label>
          <label class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              CFG scale
              {@render hint("--cfg-scale. Prompt-adherence strength. Turbo/distilled models REQUIRE 1.0 (higher blurs output); standard models ~7. Empty = sd-server default.")}
              {@render knobBadge("defaultCfg")}
            </span>
            <input type="number" min="0" step="0.5" bind:value={defaultCfg} use:wheelAdjust class="cfg-input" placeholder="default" disabled={knobOwned("defaultCfg")} />
          </label>
          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Sampler
              {@render hint("--sampling-method. Default sampling method when a request omits it. Empty = sd-server default.")}
              {@render knobBadge("defaultSampler")}
            </span>
            <Select bind:value={defaultSampler} options={SAMPLER_SEL_DEFAULT} ariaLabel="Default sampler" disabled={knobOwned("defaultSampler")} />
          </label>
          <label class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              Default width
              {@render hint("--width. Default image width in px when a request omits it. Empty = sd-server default (512).")}
              {@render knobBadge("defaultWidth")}
            </span>
            <input type="number" min="0" step="64" bind:value={defaultWidth} use:wheelAdjust class="cfg-input" placeholder="default" disabled={knobOwned("defaultWidth")} />
          </label>
          <label class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              Default height
              {@render hint("--height. Default image height in px when a request omits it. Empty = sd-server default (512).")}
              {@render knobBadge("defaultHeight")}
            </span>
            <input type="number" min="0" step="64" bind:value={defaultHeight} use:wheelAdjust class="cfg-input" placeholder="default" disabled={knobOwned("defaultHeight")} />
          </label>

          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              CPU offload
              {@render hint("--offload-to-cpu. Page the diffusion weights to RAM (loaded to VRAM on use) to fit a tight budget. Auto = the sizer offloads when weights + compute don't fit the target.")}
              {@render knobBadge("offloadToCpu")}
            </span>
            <Select bind:value={offloadToCpu} options={OFFLOAD_SEL_AUTO} ariaLabel="Offload to CPU" disabled={knobOwned("offloadToCpu")} />
          </label>

          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Reference edit
              {@render hint("Does this model take an input image as an edit reference (Kontext / Qwen-Image-Edit / LongCat) rather than an img2img base? Reference edits keep the full step count; img2img cuts it by the denoise strength, which is what causes heavy artifacting on a low-step turbo model. Auto detects it from the model name.")}
            </span>
            <Select bind:value={refEdit} options={REFEDIT_SEL_AUTO} ariaLabel="Reference edit" />
          </label>

          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Prompt enhancer ({videoMode ? "text-to-video" : "txt2img"})
              {@render hint(
                videoMode
                  ? "Id of a chat model that rewrites this model's prompt into a more precise one before rendering. Used when the request carries no first-frame reference, and for first-frame renders too unless the field below names a different one. Any model id is accepted; the suggestions are the enhancers configured in Settings, which is also where each one's fixed system prompt lives. The Video tab then offers an Enhance button that shows you the rewrite before you render it. Never applied automatically. Worth setting for LTX, which was trained on long single-paragraph audio-visual captions and degrades on a short prompt: Lightricks drives it with a stock Gemma-4-E2B-it and ships the two system prompts (gemma4_t2v / gemma4_i2v) in the LTX-2 repo."
                  : "Id of a chat model that rewrites this model's prompt into a more precise one before rendering. Used when the request carries no reference image, and for img2img too unless the field below names a different one. Any model id is accepted; the suggestions are the enhancers configured in Settings, which is also where each one's fixed system prompt lives. The Images tab then offers an Enhance button that shows you the rewrite before you render it. Never applied automatically.",
              )}
            </span>
            <div class="flex items-center gap-1">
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
              <span class="text-micro text-txtsecondary">
                No enhancer: the prompt renders exactly as typed.
              </span>
            {:else if !promptEnhancer.trim() && autoText}
              <span class="text-micro text-txtsecondary">
                Auto-detected beside this model. <button
                  type="button"
                  class="underline hover:text-txtmain"
                  onclick={() => (promptEnhancer = ENHANCER_NONE)}>Don't use one</button
                >
              </span>
            {:else if textMissing}
              {@const near = enhancerDidYouMean(promptEnhancer)}
              <span class="text-micro text-warning">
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
              <span class="text-micro {promptEnhancerPrompt.trim() ? 'text-txtsecondary' : 'text-warning'}">
                {promptEnhancerPrompt.trim()
                  ? "Using this model's own system prompt."
                  : "No Settings row and no system prompt here: it will be called with none."}
              </span>
            {:else if enhancerMatch}
              <span class="text-micro text-txtsecondary">
                {enhancerMatch.vision ? "Reads the reference image." : "Text only."}
                {promptEnhancerPrompt.trim()
                  ? "This model's own system prompt overrides the Settings one."
                  : enhancerMatch.systemPrompt.trim()
                    ? ""
                    : "No system prompt configured."}
              </span>
            {/if}
          </label>

          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Prompt enhancer ({videoMode ? "first frame" : "img2img"})
              {@render hint(
                videoMode
                  ? "Used instead of the one above when the request carries a first-frame reference. The two are not interchangeable: this one has to describe a frame that already exists and narrate forward from it, the other composes a shot from nothing. It should be a vision enhancer, since it is shown the frame. Leave empty to use the text-to-video enhancer in both directions."
                  : "Used instead of the one above when the request carries a reference image. Qwen ships the pair (PE-T2I, PE-I2I) and they are not interchangeable: the img2img one rewrites an instruction about a picture that already exists, the txt2img one composes a scene from nothing. Leave empty to use the txt2img enhancer in both directions.",
              )}
            </span>
            <div class="flex items-center gap-1">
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
              <span class="text-micro text-txtsecondary">
                No enhancer for edits, even if the txt2img one is set.
              </span>
            {:else if !promptEnhancerEdit.trim() && autoEdit}
              <span class="text-micro text-txtsecondary">
                Auto-detected beside this model. <button
                  type="button"
                  class="underline hover:text-txtmain"
                  onclick={() => (promptEnhancerEdit = ENHANCER_NONE)}>Don't use one</button
                >
              </span>
            {:else if editMissing}
              {@const near = enhancerDidYouMean(promptEnhancerEdit)}
              <span class="text-micro text-warning">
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
              <span class="text-micro {promptEnhancerEditPrompt.trim() ? 'text-txtsecondary' : 'text-warning'}">
                {promptEnhancerEditPrompt.trim()
                  ? "Using this model's own system prompt."
                  : "No Settings row and no system prompt here: it will be called with none."}
              </span>
            {:else if enhancerEditMatch && !enhancerEditMatch.vision}
              <!-- An edit rewriter that cannot see the picture it is rewriting an
                   instruction about is the pairing most likely to be wrong. -->
              <span class="text-micro text-warning">
                This enhancer is text only, so it will not see the image being edited.
              </span>
            {:else if enhancerEditMatch}
              <span class="text-micro text-txtsecondary">Reads the reference image.</span>
            {/if}
          </label>

          <label class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              Threads
              {@render hint("-t. CPU threads. Empty = the global default. Matters for the CPU-side text encoder / offloaded weights.")}
              {@render knobBadge("threads")}
            </span>
            <input type="number" min="0" step="1" bind:value={threads} use:wheelAdjust class="cfg-input" placeholder="global default" disabled={knobOwned("threads")} />
          </label>
        </div>

        <!-- Toggles: the on/off knobs, grouped at the bottom (mirrors the LLM tab). -->
        <div>
          <div class="font-mono text-[0.6rem] uppercase tracking-wider text-txtsecondary mb-2">Toggles</div>
          <div class="grid grid-cols-2 gap-x-4 gap-y-2">
            <label class="flex items-center gap-2 text-sm">
              <Toggle size="sm" checked={lockedToggle("sdBackend") ?? (teOnCpu !== "off")} onchange={(on) => (teOnCpu = on ? "" : "off")} disabled={knobOwned("sdBackend")} />
              <span class="text-txtsecondary flex items-center gap-1">
                Text encoder on CPU
                {@render hint("--backend te=cpu. Run the text encoder on the CPU (on by default). It runs once per generation, so it's the cheapest component to keep off the GPU. Turn off only if you have VRAM headroom.")}
                {@render knobBadge("sdBackend")}
              </span>
            </label>
            <label class="flex items-center gap-2 text-sm">
              <Toggle size="sm" checked={lockedToggle(["sdBackend", "vaeOnCpu"]) ?? (vaeOnCpu === "on")} onchange={(on) => (vaeOnCpu = on ? "on" : "")} disabled={knobOwned(["sdBackend", "vaeOnCpu"])} />
              <span class="text-txtsecondary flex items-center gap-1">
                VAE on CPU
                {@render hint("--backend vae=cpu. Force the VAE decoder onto the CPU (off by default - it decodes on the GPU). Turn on if the GPU VAE outputs a blank/white image (a bf16 VAE whitens on some backends); costs decode speed.")}
                {@render knobBadge(["sdBackend", "vaeOnCpu"])}
              </span>
            </label>
            <label class="flex items-center gap-2 text-sm">
              <Toggle size="sm" checked={lockedToggle("vaeTiling") ?? vaeTilingOn} onchange={(on) => (vaeTiling = on === vaeTilingDefaultOn ? "" : on ? "on" : "off")} disabled={knobOwned("vaeTiling")} />
              <span class="text-txtsecondary flex items-center gap-1">
                VAE tiling
                {@render hint(vaeTilingDefaultOn ? "--vae-tiling. Tile the VAE decode to cap its VRAM spike (on by default). Decoding a full latent whole can OOM on a tight card. Quality is steps/cfg, not this." : "--vae-tiling. Off by default for this model: every tile split leaves visible seams in its video. Turn on only if the decode runs out of VRAM.")}
                {@render knobBadge("vaeTiling")}
              </span>
            </label>
            {#if videoMode}
              <label class="flex items-center gap-2 text-sm">
                <Toggle size="sm" checked={lockedToggle("temporalTiling") ?? (temporalTiling !== "off")} onchange={(on) => (temporalTiling = on ? "" : "off")} disabled={knobOwned("temporalTiling")} />
                <span class="text-txtsecondary flex items-center gap-1">
                  Temporal tiling <span class="text-[0.6rem] uppercase opacity-50">video</span>
                  {@render hint("--temporal-tiling. Tile the VAE decode along TIME as well. VAE tiling above chunks the decode spatially, which is all a still needs; a clip's decode also grows with frame count and this is the only flag that chunks that axis. On by default only where the VAE can actually do it (Wan today, NOT MiniMax-H3, whose decode ignores the flag and processes every frame at once). Turning it on here forces it out anyway, for a backend build that has since gained support.")}
                  {@render knobBadge("temporalTiling")}
                </span>
              </label>
              <label class="flex items-center gap-2 text-sm">
                <Toggle size="sm" checked={lockedToggle("streamLayers") ?? (streamLayers !== "off")} onchange={(on) => (streamLayers = on ? "" : "off")} disabled={knobOwned("streamLayers")} />
                <span class="text-txtsecondary flex items-center gap-1">
                  Stream layers <span class="text-[0.6rem] uppercase opacity-50">video</span>
                  {@render hint("--stream-layers. Stream the diffusion weights against the max-VRAM budget with prefetch instead of holding them resident (on by default, video models only). Hands that headroom back to the sampler, which is what buys longer clips. Turn off if renders that already fit get slower. Emitted only for video models.")}
                  {@render knobBadge("streamLayers")}
                </span>
              </label>
            {/if}
            <label class="flex items-center gap-2 text-sm">
              <Toggle size="sm" checked={lockedToggle("diffusionFa") ?? (diffusionFa !== "off")} onchange={(on) => (diffusionFa = on ? "" : "off")} disabled={knobOwned("diffusionFa")} />
              <span class="text-txtsecondary flex items-center gap-1">
                Diffusion flash-attn
                {@render hint("--diffusion-fa. Flash attention for the diffusion model (on by default). Near-free VRAM saver.")}
                {@render knobBadge("diffusionFa")}
              </span>
            </label>
            <label class="flex items-center gap-2 text-sm">
              <Toggle size="sm" bind:checked={unlisted} />
              <span class="text-txtsecondary flex items-center gap-1">
                Unlisted
                {@render hint("Hide from /v1/models listings, but still loadable by exact id.")}
              </span>
            </label>
            <label class="flex items-center gap-2 text-sm">
              <Toggle size="sm" bind:checked={skip} />
              <span class="text-txtsecondary flex items-center gap-1">
                Skip (don't emit)
                {@render hint("Exclude this model from the generated config entirely.")}
              </span>
            </label>
          </div>
        </div>

        <!-- Launch arguments: the user's text verbatim, and the composed command
             it produces. Same one-way composition as the LLM tab, resolved against
             sd-server's flag table, so a pinned flag REPLACES the generated one
             instead of being appended beside it (ui-svelte/launch-args.md). -->
        <LaunchArgsPanes bind:customArgs bind:customArgsOff layers={cmdLayers} fallback={cmdDraft} />
        <LaunchEnvPane bind:env />
        <p class="text-xs text-txtsecondary mt-1 font-mono break-all">{config.gguf}</p>
        {:else if selectedV}
          {@const sv = selectedV}
          <p class="text-xs text-txtsecondary -mt-1">
            Editing preset <span class="font-mono text-txtmain">{config.id}-{sv.name || "(unnamed)"}</span>.
            Inherits this model's component paths + placement; set only what differs.
          </p>
          <div class="grid grid-cols-2 gap-3">
            <label class="flex flex-col gap-1 text-sm col-span-2">
              <span class="text-txtsecondary flex items-center gap-1">
                Name (suffix)
                {@render hint("The preset's id suffix. Loads as <base-id>-<name>.")}
              </span>
              <input type="text" bind:this={nameInput} value={sv.name} oninput={renameSelectedVariant} class="cfg-input" placeholder="e.g. fast, quality, hd" />
            </label>

            <div class="col-span-2 font-mono text-[0.6rem] uppercase tracking-wider text-txtsecondary mt-1">Generation defaults</div>
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">Steps{@render hint("--steps for this preset. Empty / 0 = inherit the model default.")}</span>
              <input type="number" min="0" step="1" bind:value={sv.defaultSteps} use:wheelAdjust class="cfg-input" placeholder="inherit" />
            </label>
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">CFG scale{@render hint("--cfg-scale for this preset. Empty / 0 = inherit. Turbo/distilled need 1.0.")}</span>
              <input type="number" min="0" step="0.5" bind:value={sv.defaultCfg} use:wheelAdjust class="cfg-input" placeholder="inherit" />
            </label>
            <label class="flex flex-col gap-1 text-sm col-span-2">
              <span class="text-txtsecondary flex items-center gap-1">Sampler{@render hint("--sampling-method for this preset. 'inherit' = the model default.")}</span>
              <Select bind:value={sv.defaultSampler} options={SAMPLER_SEL_INHERIT} ariaLabel="Sampler" />
            </label>
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">Width{@render hint("--width for this preset. Empty / 0 = inherit.")}</span>
              <input type="number" min="0" step="64" bind:value={sv.defaultWidth} use:wheelAdjust class="cfg-input" placeholder="inherit" />
            </label>
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">Height{@render hint("--height for this preset. Empty / 0 = inherit.")}</span>
              <input type="number" min="0" step="64" bind:value={sv.defaultHeight} use:wheelAdjust class="cfg-input" placeholder="inherit" />
            </label>

            <label class="flex flex-col gap-1 text-sm col-span-2">
              <span class="text-txtsecondary flex items-center gap-1">
                Target VRAM
                {@render hint("Size this preset against this VRAM budget (--max-vram). Auto = inherit the model/global target.")}
                <span class="ml-auto font-mono text-txtmain">{sv.vramTargetGB ? `${Number(sv.vramTargetGB).toFixed(1)} GB` : "inherit"}</span>
              </span>
              <div class="flex items-center gap-3">
                <label class="flex items-center gap-1.5 text-xs text-txtsecondary whitespace-nowrap">
                  <Toggle size="sm" checked={!sv.vramTargetGB} onchange={(on) => setVVramAuto(on)} /> Auto
                </label>
                <input type="range" min="0" max={maxVram} step="0.5" value={sv.vramTargetGB || 0} oninput={(e) => (sv.vramTargetGB = Number((e.currentTarget as HTMLInputElement).value))} disabled={!sv.vramTargetGB} use:wheelAdjust class="flex-1 disabled:opacity-40" />
                <span class="text-xs text-txtsecondary font-mono whitespace-nowrap">max {maxVram.toFixed(0)}G</span>
              </div>
            </label>
            <label class="flex flex-col gap-1 text-sm col-span-2">
              <span class="text-txtsecondary flex items-center gap-1">
                CPU offload
                {@render hint("--offload-to-cpu for this preset. Inherit = use the model's setting.")}
              </span>
              <Select bind:value={sv.offloadToCpu} options={OFFLOAD_SEL_INHERIT} ariaLabel="Offload to CPU" />
            </label>
            <label class="flex flex-col gap-1 text-sm col-span-2">
              <span class="text-txtsecondary flex items-center gap-1">
                Reference edit
                {@render hint("Treat an input image as an edit reference for this preset. Inherit = use the model's setting.")}
              </span>
              <Select bind:value={sv.refEdit} options={REFEDIT_SEL_INHERIT} ariaLabel="Reference edit" />
            </label>
            <label class="flex items-center gap-2 text-sm col-span-2">
              <Toggle size="sm" bind:checked={sv.unlisted} />
              <span class="text-txtsecondary flex items-center gap-1">
                Unlisted
                {@render hint("Hide this preset from /v1/models, but keep it loadable by exact id.")}
              </span>
            </label>
          </div>

          <!-- Launch arguments for this preset: the text overrides the model's,
               the composed command is read-only. -->
          <LaunchArgsPanes
            bind:customArgs={() => sv.customArgs ?? "", (v) => (sv.customArgs = v)}
            customArgsOff={false}
            layers={cmdLayers}
            inherited={customArgs}
            variant
          />
          <LaunchEnvPane bind:env={() => sv.env ?? "", (v) => (sv.env = v)} inherited={env} variant />
        {/if}
        {:else if audioMode}
        <!-- Audio (Qwen3-TTS / qwentts.cpp tts-server) form. No KV/ctx/spec/estimate:
             the talker + paired codec are tiny and fully resident. Voice, temperature,
             top_k etc. are per-request (/v1/audio/speech), not launch flags — so the
             only launch knobs are extraArgs passthrough + listing toggles. No variants
             (base/customvoice/voicedesign ship as separate ggufs = separate models). -->
        <div class="grid grid-cols-2 gap-3">
          <p class="col-span-2 text-xs text-txtsecondary">
            {#if audioCppMode}
              Served by audio.cpp <code>audiocpp_server</code> (OpenAI <code>/v1/audio/speech</code>
              and <code>/v1/audio/transcriptions</code>). The model is named in a JSON config
              written at spawn, not on the command line, so there is no <code>--model</code> flag
              below; voice and sampling are chosen per request.
            {:else if ttscppMode}
              Served by TTS.cpp <code>tts-server</code> (OpenAI <code>/v1/audio/speech</code>).
              Self-contained gguf, CPU only; voice is chosen per request.
            {:else}
              Served by qwentts.cpp <code>tts-server</code> (OpenAI <code>/v1/audio/speech</code>).
              The talker loads with its paired codec gguf; voice is chosen per request.
            {/if}
          </p>
          {#if audioCppMode}
            <!-- Which adapter, not whether to use one. audio.cpp takes device 0 of
                 its backend when left alone, and that is the integrated GPU on any
                 box enumerating one first: the model quietly runs from shared
                 system memory. Auto reads the backend's own --list-devices and
                 pins the first discrete GPU. -->
            <label class="flex flex-col gap-1 text-sm col-span-2">
              <span class="text-txtsecondary flex items-center gap-1">
                GPU device
                {@render hint("Which adapter audio.cpp loads onto (--device N), numbered within the backend it was built for. Auto reads the backend's --list-devices and pins the first discrete GPU, so an integrated one that enumerates first is skipped. Set -1 to emit no flag and take audio.cpp's own default. The composed command below shows the result.")}
              </span>
              <div class="flex items-center gap-2">
                <Toggle size="sm" checked={audioDevice == null} onchange={(on) => (audioDevice = on ? null : 0)} />
                <span class="text-xs text-txtsecondary">Auto</span>
                {#if audioDevice != null}
                  <input type="number" min="-1" step="1" bind:value={audioDevice} use:wheelAdjust class="cfg-input flex-1" />
                {/if}
              </div>
            </label>
            {#if config?.audioWeightTypeAuto}
              <!-- MiniMax Music 3 only. Auto converts the quantized packages to
                   f16 on Vulkan, where they otherwise render a hiss; the pin is
                   for a backend or build where that trade is wrong. -->
              <label class="flex flex-col gap-1 text-sm col-span-2">
                <span class="text-txtsecondary flex items-center gap-1">
                  Weight storage
                  {@render hint("How the weights are held once loaded (weight_type). F16 dequantizes the q8_0/q4_0 components on load: needed on Vulkan, where they otherwise render a hiss instead of music, but it costs q4_0 the VRAM of q8_0. Native keeps the file's own types and the smaller footprint. The VRAM estimate follows the choice.")}
                </span>
                <Select bind:value={audioWeightType} options={audioWeightSel} ariaLabel="Weight storage" />
              </label>
            {/if}
          {/if}
          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Extra args
              {@render hint("Appended verbatim to the tts-server command, for flags autogen doesn't model.")}
            </span>
            <input type="text" bind:value={extraArgs} class="cfg-input" placeholder="e.g. --temperature 0.7" spellcheck="false" />
          </label>
          <div class="col-span-2"><LaunchEnvPane bind:env /></div>
          <label class="flex items-center gap-2 text-sm">
            <Toggle size="sm" bind:checked={unlisted} />
            <span class="text-txtsecondary flex items-center gap-1">
              Unlisted
              {@render hint("Hide from /v1/models listings, but still loadable by exact id.")}
            </span>
          </label>
          <label class="flex items-center gap-2 text-sm">
            <Toggle size="sm" bind:checked={skip} />
            <span class="text-txtsecondary flex items-center gap-1">
              Skip (don't emit)
              {@render hint("Exclude this model from the generated config entirely.")}
            </span>
          </label>
        </div>

        <details class="group">
          <summary class="cursor-pointer font-semibold text-sm uppercase tracking-wider text-txtsecondary hover:text-txtmain">
            Launch parameters {config.hasOverride ? "(custom)" : "(autogen default)"}
          </summary>
          <textarea value={cmdDraft} readonly spellcheck="false" rows="4" class="mt-2 w-full bg-background rounded border border-card-border p-3 text-xs font-mono whitespace-pre-wrap break-all resize-y text-txtmain opacity-90"></textarea>
          <p class="text-xs text-txtsecondary mt-1 font-mono break-all">{config.gguf}</p>
        </details>
        {:else if samMode}
        <!-- SAM segmentation (sam3.cpp tts-server sibling: sam3_server) form. No
             KV/ctx/spec/estimate - SAM models are tiny and fully resident. Box/
             point prompts are per-request (/v1/segment), not launch flags. CPU vs
             GPU placement is auto (VRAM-aware, coexists with the loaded model);
             pin it with extraArgs --no-gpu. Only launch knobs are the backend pick
             (above) + extraArgs passthrough + listing toggles. No variants. -->
        <div class="grid grid-cols-2 gap-3">
          <p class="col-span-2 text-xs text-txtsecondary">
            Served by <code>sam3_server</code> (<code>POST /v1/segment</code>) with box / point
            prompts. Runs alongside the loaded model - auto-placed on CPU when VRAM is tight
            (pin with <code>--no-gpu</code> below). Used from the image playground's AI-select tool.
          </p>
          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Extra args
              {@render hint("Appended verbatim to the sam3_server command, for flags autogen doesn't model. Use --no-gpu to force CPU regardless of the auto placement.")}
            </span>
            <input type="text" bind:value={extraArgs} class="cfg-input" placeholder="e.g. --no-gpu" spellcheck="false" />
          </label>
          <div class="col-span-2"><LaunchEnvPane bind:env /></div>
          <label class="flex items-center gap-2 text-sm">
            <Toggle size="sm" bind:checked={unlisted} />
            <span class="text-txtsecondary flex items-center gap-1">
              Unlisted
              {@render hint("Hide from /v1/models listings, but still loadable by exact id.")}
            </span>
          </label>
          <label class="flex items-center gap-2 text-sm">
            <Toggle size="sm" bind:checked={skip} />
            <span class="text-txtsecondary flex items-center gap-1">
              Skip (don't emit)
              {@render hint("Exclude this model from the generated config entirely.")}
            </span>
          </label>
        </div>

        <details class="group">
          <summary class="cursor-pointer font-semibold text-sm uppercase tracking-wider text-txtsecondary hover:text-txtmain">
            Launch parameters {config.hasOverride ? "(custom)" : "(autogen default)"}
          </summary>
          <textarea value={cmdDraft} readonly spellcheck="false" rows="4" class="mt-2 w-full bg-background rounded border border-card-border p-3 text-xs font-mono whitespace-pre-wrap break-all resize-y text-txtmain opacity-90"></textarea>
          <p class="text-xs text-txtsecondary mt-1 font-mono break-all">{config.gguf}</p>
        </details>
        {:else if threeDMode}
        <!-- TRELLIS.2 image-to-mesh (trellis2-server) form. No KV/ctx/spec/
             estimate: the checkpoints are streamed through a bounded GPU stage
             cache (--model-cache-budget-mib, emitted by autogen) and the source
             image arrives per request, not as a launch flag. Resolution, steps
             and texture size are per-request query options; extraArgs bakes a
             different default in. -->
        <div class="grid grid-cols-2 gap-3">
          <p class="col-span-2 text-xs text-txtsecondary">
            Served by <code>trellis2-server</code>
            (<code>POST /v1/3d/generations?model=&lt;id&gt;</code> with the source image as the
            body), which writes a textured GLB you fetch from
            <code>/upstream/&lt;id&gt;/output/&lt;name&gt;</code> when <code>?keep=1</code> is set,
            or receive as the response body when it is not.
            The 512 profile is the tested default; <code>--pipeline 1024</code> resets RDNA3
            drivers, so leave it alone on AMD.
          </p>
          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Extra args
              {@render hint("Appended verbatim to the trellis2-server command, for flags autogen doesn't model. --pipeline / --steps / --texture-size change the quality profile; --model-cache-budget-mib trades VRAM for speed.")}
            </span>
            <input type="text" bind:value={extraArgs} class="cfg-input" placeholder="e.g. --texture-size 2048" spellcheck="false" />
          </label>
          <div class="col-span-2"><LaunchEnvPane bind:env /></div>
          <label class="flex items-center gap-2 text-sm">
            <Toggle size="sm" bind:checked={unlisted} />
            <span class="text-txtsecondary flex items-center gap-1">
              Unlisted
              {@render hint("Hide from /v1/models listings, but still loadable by exact id.")}
            </span>
          </label>
          <label class="flex items-center gap-2 text-sm">
            <Toggle size="sm" bind:checked={skip} />
            <span class="text-txtsecondary flex items-center gap-1">
              Skip (don't emit)
              {@render hint("Exclude this model from the generated config entirely.")}
            </span>
          </label>
        </div>

        <details class="group">
          <summary class="cursor-pointer font-semibold text-sm uppercase tracking-wider text-txtsecondary hover:text-txtmain">
            Launch parameters {config.hasOverride ? "(custom)" : "(autogen default)"}
          </summary>
          <textarea value={cmdDraft} readonly spellcheck="false" rows="4" class="mt-2 w-full bg-background rounded border border-card-border p-3 text-xs font-mono whitespace-pre-wrap break-all resize-y text-txtmain opacity-90"></textarea>
          <p class="text-xs text-txtsecondary mt-1 font-mono break-all">{config.gguf}</p>
        </details>
        {:else if strataMode && config.strata}
        <!-- Strata form. The engine streams MoE experts from host RAM through a
             GPU cache that takes whatever the budget leaves, so every knob here
             trades against cache slots (the bar above shows the split). A
             variant (default pill + one per variant, as on an image model) is
             served as <id>-<name> and inherits every knob it leaves blank. Blank
             / Auto = the value in each label, which is what QM launches with
             today. answer_room and the routing tail skip are not knobs: QM forces
             them off because they change the output (internal/autogen/strata.md). -->
        {@const st = config.strata}
        <div class="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            class="px-2.5 py-1 rounded text-xs font-mono border transition-colors {selectedV === null
              ? 'bg-primary text-white border-primary'
              : 'border-card-border text-txtsecondary hover:text-txtmain'}"
            onclick={() => (selectedV = null)}
          >default</button>
          {#each variants as v (v.name)}
            <span class="inline-flex items-center rounded border overflow-hidden {selectedV === v ? 'border-primary' : 'border-card-border'}">
              <button
                type="button"
                class="px-2.5 py-1 text-xs font-mono transition-colors {selectedV === v ? 'bg-primary text-white' : 'text-txtsecondary hover:text-txtmain'}"
                onclick={() => (selectedV = v)}>{v.name || "(unnamed)"}</button>
              <button
                type="button"
                use:tip={"Remove variant"}
                aria-label="Remove variant {v.name}"
                class="px-1.5 py-1 text-xs {selectedV === v ? 'bg-primary text-white hover:bg-black/25' : 'text-txtsecondary hover:text-error'}"
                onclick={() => removeVariantEntry(v.name)}>×</button>
            </span>
          {/each}
          <button
            type="button"
            use:tip={"Add a variant: its own context, VRAM budget, slots or KV type, served as <id>-<name>, inheriting the rest from Default"}
            class="px-2.5 py-1 rounded text-xs font-semibold border border-dashed border-info text-info hover:bg-info hover:text-btn-primary-text transition-colors"
            onclick={addStrataVariantEntry}>+ variant</button>
        </div>

        {#if selectedV === null}
        <div class="grid grid-cols-2 gap-3">
          <p class="col-span-2 text-xs text-txtsecondary">
            The experts stream from host RAM through a GPU cache sized to whatever the VRAM budget
            leaves after the weights, KV, draft head and scratch, so a bigger window or KV type
            costs cache slots rather than VRAM.
          </p>

          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Context window
              {@render hint("--max-context. Auto = the run config's own window. The KV for the whole window is reserved up front, out of the expert cache.")}
              <span class="ml-auto font-mono text-txtmain">
                {ctxAuto ? (autoCtx ? `auto · ${fmtCtx(autoCtx)}` : "auto") : fmtCtx(ctx)}
              </span>
            </span>
            <div class="flex items-center gap-3">
              <label class="flex items-center gap-1.5 text-xs text-txtsecondary whitespace-nowrap">
                <Toggle size="sm" bind:checked={ctxAuto} /> Auto
              </label>
              <input type="range" min={CTX_MIN} max={nativeCtx} step={ctxStep} bind:value={ctx} disabled={ctxAuto} use:wheelAdjust class="flex-1 disabled:opacity-40" />
              <span class="text-xs text-txtsecondary font-mono whitespace-nowrap">max {fmtCtx(nativeCtx)}</span>
            </div>
          </label>

          <label class="flex items-center gap-2 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Parallel slots
              {@render hint(STRATA_PARALLEL_HINT)}
            </span>
            <input type="number" min="1" max={st.maxParallel} step="1" bind:value={parallel} use:wheelAdjust class="cfg-input w-24 ml-auto" placeholder={strataAutoParallel} />
          </label>

          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Target VRAM
              {@render hint("The budget Strata fills. Auto = the global target. At spawn QM reserves everything beyond it, so the engine uses exactly this much and the expert cache grows or shrinks to fit.")}
              <span class="ml-auto font-mono text-txtmain">
                {vramAuto ? (globalTargetGB ? `auto · ${globalTargetGB.toFixed(1)} GB` : "auto") : `${Number(vramTarget).toFixed(1)} GB`}
              </span>
            </span>
            <div class="flex items-center gap-3">
              <label class="flex items-center gap-1.5 text-xs text-txtsecondary whitespace-nowrap">
                <Toggle size="sm" bind:checked={vramAuto} /> Auto
              </label>
              <input type="range" min="0" max={maxVram} step="0.5" bind:value={vramTarget} disabled={vramAuto} use:wheelAdjust class="flex-1 disabled:opacity-40" />
              <span class="text-xs text-txtsecondary font-mono whitespace-nowrap">max {maxVram.toFixed(0)}G</span>
            </div>
          </label>

          <div class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              KV cache type
              {@render hint("--kv. Smaller types leave more expert slots; int8 also measured ~10% faster prefill than fp16 on Qwen4.")}
            </span>
            <Select
              bind:value={strataKv}
              options={[{ value: "", label: `Auto (${st.kv || "engine default"})` }, ...st.kvTypes.map((k) => ({ value: k, label: k }))]}
              ariaLabel="Strata KV cache type"
            />
          </div>

          <div class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              Draft tokens
              {@render hint("--spec: tokens proposed per step. The model verifies every draft, so this sets speed, not the answer. Auto = 3 with the MTP head (measured best on Qwen4), else the run config's own.")}
            </span>
            <Select
              bind:value={strataSpec}
              options={[{ value: "", label: `Auto (${strataAutoSpec || "engine default"})` }, ...[2, 3, 4, 5, 6, 7, 8].map((n) => ({ value: String(n), label: String(n) }))]}
              ariaLabel="Strata draft tokens"
            />
          </div>

          {#if st.hasMtp}
            <label class="flex items-center gap-2 text-sm col-span-2">
              <Toggle size="sm" checked={!strataMtpOff} onchange={(on) => (strataMtpOff = !on)} />
              <span class="text-txtsecondary flex items-center gap-1">
                MTP draft head
                {@render hint("--mtp: the multi-token-prediction head drafts the tokens above. Off frees its weights and KV for expert slots, at the cost of decode speed.")}
              </span>
            </label>
          {/if}

          <label class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              Prompt chunk
              {@render hint("--prefill: how much prompt each prefill step takes. auto:N lets the engine pick up to N tokens. The chunk's scratch is borrowed from the expert cache while a prompt is processed. Blank = Auto.")}
            </span>
            <input type="text" bind:value={strataPrefill} class="cfg-input font-mono" placeholder={strataAutoPrefill(st, strataWindow, strataSlots) || "engine default"} spellcheck="false" />
          </label>

          <label class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              RAM to keep free (GiB)
              {@render hint("--ram-keep-gib: Strata keeps a full RAM copy of the experts only when this much stays free after it; otherwise it copies the hottest and reads the rest from the model files. Blank = Auto.")}
            </span>
            <input type="number" min="0" step="1" bind:value={strataRamKeepGiB} use:wheelAdjust class="cfg-input" placeholder={st.ramKeepGiB ? String(st.ramKeepGiB) : "0"} />
          </label>

          {#if st.pleGB || strataPleIo}
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                N-gram table{st.pleGB ? ` (${st.pleGB.toFixed(1)} GiB)` : ""}
                {@render hint("--ple-io: where Strata reads this model's n-gram (PLE) table. Auto leaves it to the engine, which keeps it in RAM when it and the expert copy fit, and otherwise streams it. Stream from disk always reads it from the file (--ple-io direct): no RAM held, a little slower per token. Keep in RAM loads it whole (--ple-io ram), which is charged to the RAM budget and competes with the RAM copy of the experts. VRAM is not an option: the engine reads the table on the CPU.")}
              </span>
              <Select bind:value={strataPleIo} options={STRATA_PLE_IO_OPTS} ariaLabel="N-gram table residency" />
            </label>
          {/if}

          <div class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              KV streaming
              {@render hint("--kv-resident: keep only a window of each attention layer's K/V in VRAM and the whole K/V in pinned RAM; the VRAM it frees goes to expert slots. Pays off at long contexts (it does nothing at or under the window), costs some decode speed, and the pinned RAM cannot be paged out. Auto = the run config's own.")}
            </span>
            <Select
              bind:value={strataKvResident}
              options={strataKvStreamOpts(`Auto (${strataKvStreamLabel(st.kvResident ?? 0)})`)}
              ariaLabel="Strata KV streaming"
            />
          </div>

          {#if st.ownVision}
            <p class="col-span-2 text-xs text-txtsecondary">Pictures: the run config has its own vision section, so Strata setup's choice of reader is used as written.</p>
          {:else if st.mmproj || mmprojMode === "none" || mmprojMode === "gpu"}
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                Picture reader
                {@render hint("Where Strata reads an attached picture (strata-vision with this model's projector). In RAM is the default: no VRAM at all, a few seconds per picture on the CPU, up to 300 image tokens each. On GPU (strata-vision-hip on AMD) reads in a fraction of a second at up to 1024 image tokens, but stays loaded and takes about 1.5 GB out of the expert cache whether a picture comes or not, so decode is a little slower. If the GPU reader cannot start, that load runs text-only (see the engine log). None turns pictures off.")}
              </span>
              <Select bind:value={mmprojMode} options={STRATA_READER_SEL} ariaLabel="Picture reader placement" />
            </label>
          {/if}

          <div class="col-span-2"><LaunchEnvPane bind:env /></div>
          <label class="flex items-center gap-2 text-sm">
            <Toggle size="sm" bind:checked={unlisted} />
            <span class="text-txtsecondary flex items-center gap-1">
              Unlisted
              {@render hint("Hide from /v1/models listings, but still loadable by exact id.")}
            </span>
          </label>
          <label class="flex items-center gap-2 text-sm">
            <Toggle size="sm" bind:checked={skip} />
            <span class="text-txtsecondary flex items-center gap-1">
              Skip (don't emit)
              {@render hint("Exclude this model from the generated config entirely.")}
            </span>
          </label>
          <label class="flex items-center gap-2 text-sm">
            <Toggle size="sm" bind:checked={slotCacheOn} />
            <span class="text-txtsecondary flex items-center gap-1">
              Save KV cache to disk
              {@render hint("Strata's session files (slot_save_path): a conversation is saved when the model is swapped out or another chat takes its place, and restored instead of reprocessed when it comes back. About 1.2 GB per 63K tokens. Exact restores only, no preamble caches. Needs the global slot-cache toggle on (Settings -> KV cache).")}
            </span>
          </label>
        </div>

        <LaunchArgsPanes bind:customArgs bind:customArgsOff layers={cmdLayers} fallback={cmdDraft} strata />
        <p class="text-xs text-txtsecondary font-mono break-all">{config.gguf}</p>
        {:else if selectedV}
          {@const sv = selectedV}
          <p class="text-xs text-txtsecondary -mt-1">
            Editing variant <span class="font-mono text-txtmain">{config.id}{config.id.endsWith(`-${sv.name}`) ? "" : `-${sv.name || "(unnamed)"}`}</span>.
            Anything left unset inherits from <button type="button" class="underline hover:text-txtmain" onclick={() => (selectedV = null)}>Default</button>.
          </p>
          <div class="grid grid-cols-2 gap-3">
            <label class="flex flex-col gap-1 text-sm col-span-2">
              <span class="text-txtsecondary flex items-center gap-1">
                Name (suffix)
                {@render hint("The variant's id suffix. The model loads as <base-id>-<name>.")}
              </span>
              <input type="text" bind:this={nameInput} value={sv.name} oninput={renameSelectedVariant} class="cfg-input" placeholder="e.g. fast, long, wide" />
            </label>

            <label class="flex flex-col gap-1 text-sm col-span-2">
              <span class="text-txtsecondary flex items-center gap-1">
                Context window
                {@render hint("--max-context for this variant. Auto = inherit the Default tab's window. The KV for the whole window is reserved up front, out of the expert cache.")}
                <span class="ml-auto font-mono text-txtmain">
                  {sv.ctx ? fmtCtx(sv.ctx) : `inherit · ${ctxAuto ? (autoCtx ? fmtCtx(autoCtx) : "auto") : fmtCtx(Number(ctx))}`}
                </span>
              </span>
              <div class="flex items-center gap-3">
                <label class="flex items-center gap-1.5 text-xs text-txtsecondary whitespace-nowrap">
                  <Toggle size="sm" checked={!sv.ctx} onchange={(on) => setVStrataCtxAuto(on)} /> Auto
                </label>
                <input type="range" min={CTX_MIN} max={nativeCtx} step="4096" value={sv.ctx || CTX_MIN} oninput={(e) => (sv.ctx = Number((e.currentTarget as HTMLInputElement).value))} disabled={!sv.ctx} use:wheelAdjust class="flex-1 disabled:opacity-40" />
                <span class="text-xs text-txtsecondary font-mono whitespace-nowrap">max {fmtCtx(nativeCtx)}</span>
              </div>
            </label>

            <label class="flex items-center gap-2 text-sm col-span-2">
              <span class="text-txtsecondary flex items-center gap-1">
                Parallel slots
                {@render hint(STRATA_PARALLEL_HINT)}
              </span>
              <input
                type="number" min="1" max={st.maxParallel} step="1"
                value={vnum(sv.parallel)}
                oninput={(e) => (sv.parallel = Number((e.currentTarget as HTMLInputElement).value) || 0)}
                use:wheelAdjust class="cfg-input w-24 ml-auto"
                placeholder={`inherit (${Number(parallel) ? parallel : strataAutoParallel})`}
              />
            </label>

            <label class="flex flex-col gap-1 text-sm col-span-2">
              <span class="text-txtsecondary flex items-center gap-1">
                Target VRAM
                {@render hint("The budget this variant's Strata fills. Auto = inherit the Default tab's budget.")}
                <span class="ml-auto font-mono text-txtmain">
                  {sv.vramTargetGB ? `${Number(sv.vramTargetGB).toFixed(1)} GB` : `inherit · ${vramAuto ? (globalTargetGB ? `${globalTargetGB.toFixed(1)} GB` : "auto") : `${Number(vramTarget).toFixed(1)} GB`}`}
                </span>
              </span>
              <div class="flex items-center gap-3">
                <label class="flex items-center gap-1.5 text-xs text-txtsecondary whitespace-nowrap">
                  <Toggle size="sm" checked={!sv.vramTargetGB} onchange={(on) => setVVramAuto(on)} /> Auto
                </label>
                <input type="range" min="0" max={maxVram} step="0.5" value={sv.vramTargetGB || 0} oninput={(e) => (sv.vramTargetGB = Number((e.currentTarget as HTMLInputElement).value))} disabled={!sv.vramTargetGB} use:wheelAdjust class="flex-1 disabled:opacity-40" />
                <span class="text-xs text-txtsecondary font-mono whitespace-nowrap">max {maxVram.toFixed(0)}G</span>
              </div>
            </label>

            <div class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                KV cache type
                {@render hint("--kv for this variant. Inherit = the Default tab's type. Smaller types leave more expert slots.")}
              </span>
              <Select
                bind:value={sv.strataKv}
                options={[{ value: "", label: `Inherit (${strataKv || st.kv || "engine default"})` }, ...st.kvTypes.map((k) => ({ value: k, label: k }))]}
                ariaLabel="Strata KV cache type"
              />
            </div>

            <div class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                Draft tokens
                {@render hint("--spec for this variant: tokens proposed per step. Inherit = the Default tab's count, else Auto (3 with the MTP head, else the run config's own).")}
              </span>
              <Select
                value={sv.strataSpec ? String(sv.strataSpec) : ""}
                onchange={(v) => (sv.strataSpec = Number(v) || 0)}
                options={[{ value: "", label: `Inherit (${Number(strataSpec) || vStrataAutoSpec || "engine default"})` }, ...[2, 3, 4, 5, 6, 7, 8].map((n) => ({ value: String(n), label: String(n) }))]}
                ariaLabel="Strata draft tokens"
              />
            </div>

            {#if st.hasMtp}
              <div class="flex flex-col gap-1 text-sm col-span-2">
                <span class="text-txtsecondary flex items-center gap-1">
                  MTP draft head
                  {@render hint("--mtp for this variant. Off frees the head's weights and KV for expert slots, at the cost of decode speed. A variant can only turn the head off: with it off on the Default tab, every variant runs without it too.")}
                </span>
                <Select
                  value={sv.strataMtp ?? ""}
                  onchange={(v) => (sv.strataMtp = v)}
                  options={[{ value: "", label: `Inherit (${strataMtpOff ? "off" : "on"})` }, { value: "off", label: "Off" }]}
                  ariaLabel="Strata MTP draft head"
                />
              </div>
            {/if}

            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                Prompt chunk
                {@render hint("--prefill for this variant. auto:N lets the engine pick up to N tokens. Blank = inherit.")}
              </span>
              <input
                type="text" value={sv.strataPrefill ?? ""}
                oninput={(e) => (sv.strataPrefill = (e.currentTarget as HTMLInputElement).value)}
                class="cfg-input font-mono" spellcheck="false"
                placeholder={`inherit (${strataPrefill.trim() || strataAutoPrefill(st, sv.ctx || strataWindow, sv.parallel || strataSlots) || "engine default"})`}
              />
            </label>

            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                RAM to keep free (GiB)
                {@render hint("--ram-keep-gib for this variant. Blank = inherit.")}
              </span>
              <input
                type="number" min="0" step="1"
                value={vnum(sv.strataRamKeepGiB)}
                oninput={(e) => (sv.strataRamKeepGiB = Number((e.currentTarget as HTMLInputElement).value) || 0)}
                use:wheelAdjust class="cfg-input"
                placeholder={`inherit (${Number(strataRamKeepGiB) || st.ramKeepGiB || 0})`}
              />
            </label>

            {#if st.pleGB || sv.ngramIo}
              <label class="flex flex-col gap-1 text-sm">
                <span class="text-txtsecondary flex items-center gap-1">
                  N-gram table
                  {@render hint("--ple-io for this variant. Blank = inherit.")}
                </span>
                <Select bind:value={sv.ngramIo} options={[{ value: "", label: `inherit (${STRATA_PLE_IO_OPTS.find((o) => o.value === strataPleIo)?.label ?? "Auto"})` }, ...STRATA_PLE_IO_OPTS.slice(1)]} ariaLabel="N-gram table residency" />
              </label>
            {/if}

            <div class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                KV streaming
                {@render hint("--kv-resident for this variant. Inherit = the Default tab's choice. Useful on a long-context variant: the window stays in VRAM, the rest of the K/V in pinned RAM.")}
              </span>
              <Select
                value={sv.strataKvResident ? String(sv.strataKvResident) : ""}
                onchange={(v) => (sv.strataKvResident = Number(v) || 0)}
                options={strataKvStreamOpts(`Inherit (${strataKvStreamLabel(Number(strataKvResident) || st.kvResident || 0)})`)}
                ariaLabel="Strata KV streaming"
              />
            </div>

            <label class="flex items-center gap-2 text-sm">
              <Toggle size="sm" bind:checked={sv.unlisted} />
              <span class="text-txtsecondary flex items-center gap-1">
                Unlisted
                {@render hint("Hide this variant from /v1/models, but keep it loadable by exact id.")}
              </span>
            </label>
            <label class="flex items-center gap-2 text-sm col-span-2">
              <span class="text-txtsecondary flex items-center gap-1 shrink-0">
                Save KV cache to disk
                {@render hint("Persist this variant's Strata session files so a conversation is restored instead of reprocessed. inherit = use the Default tab's setting. Needs the global slot-cache toggle on. A batched variant (more than one parallel slot) leaves the slot KV cache.")}
              </span>
              <Select value={vSlotCacheValue()} onchange={setVSlotCache} options={ONOFF_INHERIT_PLAIN} ariaLabel="Slot cache" class="ml-auto w-32" />
            </label>
          </div>

          <!-- Launch arguments for this variant: the text overrides the model's,
               the composed command is read-only. -->
          <LaunchArgsPanes
            bind:customArgs={() => sv.customArgs ?? "", (v) => (sv.customArgs = v)}
            customArgsOff={false}
            layers={cmdLayers}
            inherited={customArgs}
            variant
            strata
          />
          <LaunchEnvPane bind:env={() => sv.env ?? "", (v) => (sv.env = v)} inherited={env} variant />
        {/if}
        {:else}
        <!-- Entry selector: Default is a pinned, non-deletable entry; variants
             follow. Editing one shows its fields below - everything a variant
             doesn't set inherits from Default. -->
        <div class="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            class="px-2.5 py-1 rounded text-xs font-mono border transition-colors {selectedV === null
              ? 'bg-primary text-white border-primary'
              : 'border-card-border text-txtsecondary hover:text-txtmain'}"
            onclick={() => (selectedV = null)}
          >default</button>
          {#each variants as v (v.name)}
            <span
              class="inline-flex items-center rounded border overflow-hidden {selectedV === v
                ? 'border-primary'
                : 'border-card-border'}"
            >
              <button
                type="button"
                class="px-2.5 py-1 text-xs font-mono transition-colors {selectedV === v
                  ? 'bg-primary text-white'
                  : 'text-txtsecondary hover:text-txtmain'}"
                onclick={() => (selectedV = v)}>{v.name || "(unnamed)"}</button>
              <button
                type="button"
                use:tip={"Remove variant"}
                aria-label="Remove variant {v.name}"
                class="px-1.5 py-1 text-xs {selectedV === v ? 'bg-primary text-white hover:bg-black/25' : 'text-txtsecondary hover:text-error'}"
                onclick={() => removeVariantEntry(v.name)}>×</button>
            </span>
          {/each}
          <!-- Ctx tiers (32k/64k…): per-model, removable like variants. -->
          {#each ctxTiers as v (v.name)}
            <span
              class="inline-flex items-center rounded border overflow-hidden {selectedV === v
                ? 'border-primary'
                : 'border-card-border'}"
            >
              <button
                type="button"
                use:tip={"Context tier"}
                class="px-2.5 py-1 text-xs font-mono transition-colors {selectedV === v
                  ? 'bg-primary text-white'
                  : 'text-txtsecondary hover:text-txtmain'}"
                onclick={() => (selectedV = v)}>{v.name || "(unnamed)"}</button>
              <button
                type="button"
                use:tip={"Remove ctx tier"}
                aria-label="Remove ctx tier {v.name}"
                class="px-1.5 py-1 text-xs {selectedV === v ? 'bg-primary text-white hover:bg-black/25' : 'text-txtsecondary hover:text-error'}"
                onclick={() => removeVariantEntry(v.name)}>×</button>
            </span>
          {/each}
          <!-- Fleet-wide default variants (e.g. game): shared by every model.
               Adding/removing/editing one writes them globally on save. -->
          {#each defaultVariants as v (v.name)}
            <span
              class="inline-flex items-center rounded border overflow-hidden {selectedV === v
                ? 'border-primary'
                : 'border-card-border'}"
            >
              <button
                type="button"
                use:tip={"Fleet-wide variant (shared by all models)"}
                class="px-2.5 py-1 text-xs font-mono transition-colors {selectedV === v
                  ? 'bg-primary text-white'
                  : 'text-txtsecondary hover:text-txtmain'}"
                onclick={() => (selectedV = v)}>{v.name || "(unnamed)"} <span class="opacity-60">⊕</span></button>
              <button
                type="button"
                use:tip={"Remove fleet-wide variant"}
                aria-label="Remove fleet-wide variant {v.name}"
                class="px-1.5 py-1 text-xs {selectedV === v ? 'bg-primary text-white hover:bg-black/25' : 'text-txtsecondary hover:text-error'}"
                onclick={() => removeVariantEntry(v.name)}>×</button>
            </span>
          {/each}
          <button
            type="button"
            use:tip={"Add a per-model variant (only this model)"}
            class="px-2.5 py-1 rounded text-xs font-semibold border border-dashed border-info text-info hover:bg-info hover:text-btn-primary-text transition-colors"
            onclick={addVariantEntry}>+ variant</button>
          <button
            type="button"
            use:tip={"Add a fleet-wide variant shared by every model (e.g. a 32k ctx tier or a low-VRAM coexistence variant)"}
            class="px-2.5 py-1 rounded text-xs font-semibold border border-dashed border-success text-success hover:bg-success hover:text-btn-primary-text transition-colors"
            onclick={addDefaultVariantEntry}>+ fleet variant ⊕</button>
        </div>

        {#if selectedV === null}
        <!-- Curated override fields, ordered most-tinkered (top) to least (bottom). -->
        <div class="grid grid-cols-2 gap-3">
          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Context window
              {@render hint("Tokens the model can attend to. Auto = the size the autogen sizer picked to fit free VRAM (shown). Slider ranges 4k to the model's trained max, or 4x that with RoPE extension on.")}
              {@render knobBadge("ctx")}
              <span class="ml-auto font-mono {ctxOverNative ? 'text-warning' : 'text-txtmain'}">
                {#if !customKnobs("ctx")[0]?.value && ctxAuto && estimate?.heldBackGB && estimate.plannedCtx && estimate.ctx !== estimate.plannedCtx}
                  <span class="text-warning" use:tip={`Configured ${fmtCtx(estimate.plannedCtx)}; launches at ${fmtCtx(estimate.ctx)} while ${estimate.heldBackGB.toFixed(1)} GB is held back after a demoted load`}>auto · {fmtCtx(estimate.ctx)}</span>
                {:else}
                  {customKnobs("ctx")[0]?.value || (ctxAuto ? (autoCtx ? `auto · ${fmtCtx(autoCtx)}` : "auto") : fmtCtx(ctx))}
                {/if}
                {#if ctxOverNative}<span class="text-xs"> · {(ctx / nativeCtx).toFixed(2)}x native</span>{/if}
              </span>
            </span>
            <div class="flex items-center gap-3">
              <label class="flex items-center gap-1.5 text-xs text-txtsecondary whitespace-nowrap">
                <Toggle size="sm" bind:checked={ctxAuto} disabled={knobOwned("ctx")} /> Auto
              </label>
              <!-- The track carries a tick at the trained length; everything right
                   of it only works because RoPE is being stretched. -->
              <div class="relative flex-1 flex items-center">
                {#if maxCtx > nativeCtx}
                  <div
                    class="pointer-events-none absolute top-0 bottom-0 w-px bg-warning/70"
                    style="left: {nativePct}%"
                  ></div>
                {/if}
                <!-- ctxStep: 1024 with slots, else 4096 (see its declaration). -->
                <input
                  type="range"
                  min={CTX_MIN}
                  max={maxCtx}
                  step={ctxStep}
                  bind:value={ctx}
                  disabled={ctxAuto || knobOwned("ctx")}
                  use:wheelAdjust
                  class="w-full disabled:opacity-40 {ctxOverNative ? 'accent-warning' : ''}"
                />
              </div>
              <label
                class="flex items-center gap-1.5 text-xs whitespace-nowrap {ropeOn ? 'text-warning' : 'text-txtsecondary'}"
                use:tip={`Extend past the model's trained ${fmtCtx(nativeCtx)} context with YaRN RoPE scaling (--rope-scaling yarn). The scale factor is derived from the ctx you pick. Quality degrades the further past native you go.`}
              >
                <Toggle size="sm" checked={ropeOn} onchange={(on) => toggleRope(on)} disabled={knobOwned("ropeScaling")} /> RoPE
                {@render knobBadge("ropeScaling")}
              </label>
              <span class="text-xs text-txtsecondary font-mono whitespace-nowrap">max {fmtCtx(maxCtx)}</span>
            </div>
            {#if ctxOverNative}
              <span class="text-xs text-warning">
                Past the trained {fmtCtx(nativeCtx)} - YaRN scaling at {(Math.ceil((ctx / nativeCtx) * 2) / 2).toFixed(1)}x. Long-range recall degrades; verify before relying on it.
              </span>
            {/if}
          </label>

          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Target VRAM
              {@render hint("How much VRAM to size this model against. Auto = the global target. Lower it to leave headroom for other apps (e.g. a game); the sizer recomputes the offload to fit.")}
              <span class="ml-auto font-mono text-txtmain">
                {vramAuto ? (globalTargetGB ? `auto · ${globalTargetGB.toFixed(1)} GB` : "auto") : `${Number(vramTarget).toFixed(1)} GB`}
              </span>
            </span>
            <div class="flex items-center gap-3">
              <label class="flex items-center gap-1.5 text-xs text-txtsecondary whitespace-nowrap">
                <Toggle size="sm" bind:checked={vramAuto} /> Auto
              </label>
              <input type="range" min="0" max={maxVram} step="0.5" bind:value={vramTarget} disabled={vramAuto} use:wheelAdjust class="flex-1 disabled:opacity-40" />
              <span class="text-xs text-txtsecondary font-mono whitespace-nowrap">max {maxVram.toFixed(0)}G</span>
            </div>
          </label>

          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Offloaded layers
              {@render hint("Force how many layers run on the CPU, overriding the auto sizer. Auto = let the sizer pick. MoE models offload expert layers (--n-cpu-moe); dense models drop GPU layers. More offload = less VRAM, slower.")}
              {@render knobBadge(["ngl", "nCpuMoe"])}
              <span class="ml-auto font-mono text-txtmain">{cpuAuto ? "auto" : `${cpuOffload}/${maxOffload}`}</span>
            </span>
            <div class="flex items-center gap-3">
              <label class="flex items-center gap-1.5 text-xs text-txtsecondary whitespace-nowrap">
                <Toggle size="sm" bind:checked={cpuAuto} disabled={device === "cpu" || knobOwned(["ngl", "nCpuMoe"])} /> Auto
              </label>
              <input type="range" min="0" max={maxOffload} step="1" bind:value={cpuOffload} disabled={cpuAuto || device === "cpu" || knobOwned(["ngl", "nCpuMoe"])} use:wheelAdjust class="flex-1 disabled:opacity-40" />
              <span class="text-xs text-txtsecondary font-mono whitespace-nowrap">max {maxOffload}</span>
            </div>
          </label>

          <div class="grid grid-cols-2 gap-3 col-span-2">
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                Device
                {@render hint("Where the model runs. CPU only launches with no GPU at all (--device none): every layer, the KV cache and the compute buffer live in RAM.")}
              </span>
              <Select
                bind:value={device}
                options={DEVICE_SEL}
                ariaLabel="Device"
                onchange={(v) => {
                  if (v !== "cpu" && swapGroup === "cpu") swapGroup = "";
                }}
              />
            </label>
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                Swap group
                {@render hint("Which pool this model is admitted against. A CPU group is checked against the RAM budget and never evicts GPU models. Auto follows the device.")}
              </span>
              <Select bind:value={swapGroup} options={SWAP_GROUP_SEL} ariaLabel="Swap group" />
            </label>
            {#if device === "cpu"}
              <p class="col-span-2 text-xs text-txtsecondary">
                Runs with no GPU at all (--device none). CPU swap group models are admitted against the RAM budget and never evict GPU models.
              </p>
            {/if}
          </div>

          <label class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              KV cache K
              {@render hint("Quantization of the attention key cache. Lower bits = less VRAM, but quantized KV costs long-context recall well before it shows in perplexity. Default is f16, dropping to q8_0 only when f16 cannot reach the minimum context in the VRAM budget.")}
              {@render knobBadge("kvK")}
            </span>
            <Select bind:value={kvK} options={KV_SEL_DEFAULT} ariaLabel="KV cache K" disabled={knobOwned("kvK")} />
          </label>
          <label class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              KV cache V
              {@render hint("Quantization of the attention value cache. Must match K for flash-attention. Same default as K.")}
              {@render knobBadge("kvV")}
            </span>
            <Select bind:value={kvV} options={KV_SEL_DEFAULT} ariaLabel="KV cache V" disabled={knobOwned("kvV")} />
          </label>

          <div class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              Speculative
              {@render hint("Speculative decoding backends. Auto = the generator's pick. Turn Auto off to chain them by hand (e.g. draft-mtp + ngram-map-k4v); draft-mtp and draft-dflash are exclusive since they share the one draft-model slot. No chip picked = speculation off. draft-mtp needs a model with MTP layers, draft-dflash a paired *-dflash-*.gguf sidecar; either may be inherited from a model in the same family.")}
              {@render borrowedDraft()}
              {@render knobBadge("spec")}
            </span>
            {@render specRow(spec, (v) => (spec = v), knobOwned("spec"))}
          </div>

          {#if mmprojResolved}
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                Image projector
                {@render hint("Where this model's CLIP projector lives on its normal ids (default, context tiers, named variants) - every one of them loads it, so any of them takes images. In RAM (--no-mmproj-offload) is the default: no VRAM at all, so the context window and layer placement are exactly what they would be without images, paid for by a one-off CPU encode of each image sent. On GPU pins it in VRAM here too: fastest encode, and every request pays for it in context/offload whether it carries an image or not. None wires no projector anywhere and drops the vision twin. The twin, and any named variant, can pin its own on its tab.")}
                {@render borrowedMmproj()}
                {@render knobBadge("mmprojOffload")}
              </span>
              <Select bind:value={mmprojMode} options={MMPROJ_SEL} ariaLabel="Image projector placement" disabled={knobOwned("mmprojOffload")} />
            </label>
          {/if}

          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Projector file
              {@render hint("--mmproj. The vision projector gguf this model's twin loads. Empty = whatever sits in the model's own folder, or is borrowed from a family member. Set it when one shared projector lives in a folder of its own, pointed at by several models: an explicit path also CREATES the vision twin for a model that pairs with nothing. Discovery is deliberately not widened - a projector belongs to one vision tower, and an unrelated one loads clean and then hallucinates on every image - so the path is checked to be a clip gguf when you save.")}
              {@render borrowedMmproj()}
            </span>
            <div class="flex items-center gap-2">
              <input type="text" bind:value={adv.mmprojFile} disabled={knobOwned("mmprojFile")} class="cfg-input flex-1 font-mono disabled:opacity-40" placeholder={config?.mmprojPath || "D:/LLM/Models/mmproj/qwen3vl-mmproj-f16.gguf"} spellcheck="false" />
              <button
                type="button" use:tip={"Browse for a projector .gguf"} aria-label="Browse for a vision projector file"
                disabled={knobOwned("mmprojFile")}
                class="shrink-0 p-1.5 rounded border border-transparent text-txtsecondary hover:text-primary hover:border-primary transition-colors"
                onclick={() => browseFile("mmproj", (p) => (adv.mmprojFile = p), adv.mmprojFile)}
              ><FolderOpen size={14} /></button>
            </div>
          </label>

          {#if config?.ngramRelevant || adv.ngramFile || adv.ngramIo}
            <div class="flex flex-col gap-1 text-sm col-span-2">
              <span class="text-txtsecondary flex items-center gap-1">
                N-gram table
                {@render hint("--ple. Qwen4 ships a second gguf holding a ~20B-parameter n-gram table. When the build has only file 1, the table is paired from the model's folder or its ngram/ subfolder (BF16 before Q8_0). Empty = that pairing, a path = that file, none = no --ple. A complete set (shard 2 beside file 1) needs nothing here: llama.cpp finds it itself.")}
                {@render knobBadge("ngramFile")}
              </span>
              <div class="flex items-center gap-2">
                <input type="text" bind:value={adv.ngramFile} disabled={knobOwned("ngramFile")} class="cfg-input flex-1 font-mono disabled:opacity-40" placeholder={config?.ngramPath || "D:/LLM/Models/ngram/Qwen4-35B-A3B-ngram-BF16.gguf"} spellcheck="false" />
                <button
                  type="button" use:tip={"Browse for an n-gram table .gguf"} aria-label="Browse for an n-gram table file"
                  disabled={knobOwned("ngramFile")}
                  class="shrink-0 p-1.5 rounded border border-transparent text-txtsecondary hover:text-primary hover:border-primary transition-colors"
                  onclick={() => browseFile("ngram", (p) => (adv.ngramFile = p), adv.ngramFile)}
                ><FolderOpen size={14} /></button>
                <button
                  type="button"
                  use:tip={"Load without an external table (no --ple), ignoring the pairing"}
                  disabled={knobOwned("ngramFile")}
                  aria-pressed={isNone(adv.ngramFile)}
                  class="shrink-0 px-1.5 py-1 rounded border text-xs transition-colors {isNone(adv.ngramFile) ? 'border-primary text-primary' : 'border-transparent text-txtsecondary hover:text-primary hover:border-primary'}"
                  onclick={() => (adv.ngramFile = isNone(adv.ngramFile) ? "" : NONE_SENTINEL)}
                >None</button>
                <Select bind:value={adv.ngramIo} options={NGRAM_IO_OPTS} ariaLabel="N-gram table I/O" class="w-52 shrink-0" />
              </div>
              <span class="text-xs text-txtsecondary">
                {#if config?.ngramSizeGB}Table: {config.ngramSizeGB.toFixed(1)} GB{config.ngramPath ? ` (${config.ngramPath})` : ""}{config.ngramInherited ? ", borrowed from a family sibling because this build ships without one" : ""}. {/if}Stream from disk pages rows in as needed and costs almost no RAM. Keep in RAM reads the whole table in (memory-mapping is turned off unless you pin it). VRAM is not an option: the engine keeps this table in host memory.
              </span>
            </div>
          {/if}

          {#if !isVllm}
            <div class="flex flex-col gap-1 text-sm col-span-2">
              <span class="text-txtsecondary flex items-center gap-1">
                LoRA adapters
                {@render hint("--lora / --lora-scaled. Adapters merged into this model when it loads. llama.cpp has no LoRA folder flag - each adapter is named at launch and stays bound for the life of the process - so this is a per-model choice, not a per-request one like the image tab's. A bare filename resolves against the LLM LoRA folder (Models page, LLM tab); an absolute path is used as written. Leave the strength blank for llama.cpp's own 1.0. Zero is not the same as removing the row: the adapter still loads, inert, and a request can raise it with \"lora\":[{id,scale}].")}
                <!-- No knobBadge: --lora is Additive, so a copy in the launch
                     box ADDS an adapter rather than taking the knob over, and
                     the "owned by custom args" state this badge reports can
                     never happen for it. -->
              </span>
              {#each loras as l, i (i)}
                <div class="flex items-center gap-2">
                  <Combobox
                    bind:value={l.path} options={loraSuggestions} mono
                    class="flex-1 min-w-0" placeholder="adapter.gguf"
                    ariaLabel="LoRA adapter path"
                  />
                  <input
                    type="number" step="0.05"
                    value={l.scale ?? ""}
                    oninput={(e) => {
                      const raw = (e.currentTarget as HTMLInputElement).value;
                      // Emptying a number input hands back "", and Number("") is
                      // 0 - which here means "load it inert", not "unset". Map
                      // the empty box to null explicitly.
                      l.scale = raw === "" ? null : Number(raw);
                    }}
                    class="cfg-input w-24 font-mono" placeholder="1.0"
                    aria-label="LoRA strength"
                  />
                  <button
                    type="button" use:tip={"Remove this adapter"} aria-label="Remove this LoRA adapter"
                    class="shrink-0 p-1.5 rounded border border-transparent text-txtsecondary hover:text-primary hover:border-primary transition-colors"
                    onclick={() => (loras = loras.filter((_, n) => n !== i))}
                  ><X size={14} /></button>
                </div>
              {/each}
              <div class="flex items-center gap-2">
                <button
                  type="button" class="btn btn--sm inline-flex items-center gap-1"
                  onclick={() => (loras = [...loras, { path: "", scale: null }])}
                ><Plus size={14} /> Add adapter</button>
                {#if loraList.dir}
                  <span class="min-w-0 truncate font-mono text-[0.65rem] text-txtsecondary" title={loraList.dir}>
                    {loraList.files.length} in {loraList.dir}
                  </span>
                {/if}
              </div>
            </div>
          {/if}

          {#if effSpecs.includes("draft-mtp") || effSpecs.includes("draft-dflash")}
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                Draft n-max
                {@render hint(`--spec-draft-n-max. Max draft tokens proposed per step. Empty = ${effSpecs.includes("draft-dflash") ? (config?.draftVariant === "dspark" ? "2 (DSpark)" : "5 (draft-dflash)") : "2 (draft-mtp)"}.`)}
                {@render knobBadge("specDraftNMax")}
              </span>
              <input type="number" min="0" step="1" bind:value={specDraftNMax} disabled={knobOwned("specDraftNMax")} use:wheelAdjust class="cfg-input disabled:opacity-40" placeholder={effSpecs.includes("draft-dflash") ? "5" : "2"} />
            </label>
          {/if}
          {#if effSpecs.includes("ngram-map-k4v")}
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                ngram size-n / size-m
                {@render hint("--spec-ngram-map-k4v-size-n / -size-m. ngram map dimensions. Empty = llama-server default.")}
                {@render knobBadge(["specNgramSizeN", "specNgramSizeM"])}
              </span>
              <div class="flex items-end gap-2">
                <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">size-n<input type="number" min="0" step="1" bind:value={specNgramSizeN} disabled={knobOwned("specNgramSizeN")} use:wheelAdjust class="cfg-input w-full min-w-0 disabled:opacity-40" placeholder="n" /></span>
                <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">size-m<input type="number" min="0" step="1" bind:value={specNgramSizeM} disabled={knobOwned("specNgramSizeM")} use:wheelAdjust class="cfg-input w-full min-w-0 disabled:opacity-40" placeholder="m" /></span>
              </div>
            </label>
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                ngram min-hits
                {@render hint("--spec-ngram-map-k4v-min-hits. Min ngram hits before drafting. Empty = default.")}
                {@render knobBadge("specNgramMinHits")}
              </span>
              <input type="number" min="0" step="1" bind:value={specNgramMinHits} disabled={knobOwned("specNgramMinHits")} use:wheelAdjust class="cfg-input disabled:opacity-40" placeholder="default" />
            </label>
            <label class="flex items-center gap-2 text-sm self-end">
              <Toggle size="sm" checked={lockedToggle("specDefault") ?? specDefault} onchange={(on) => (specDefault = on)} disabled={knobOwned("specDefault")} />
              <span class="text-txtsecondary flex items-center gap-1">
                spec-default
                {@render hint("--spec-default. Apply llama-server's built-in default speculative parameters.")}
                {@render knobBadge("specDefault")}
              </span>
            </label>
          {/if}

          <label class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              <Toggle
                size="sm"
                checked={knobOwned(["dryMultiplier", "dryBase", "dryAllowedLength"]) ? true : dryOn}
                onchange={(on) => (dryOn = on)}
                disabled={knobOwned(["dryMultiplier", "dryBase", "dryAllowedLength"])}
              />
              DRY sampler
              {@render hint("--dry-* repetition penalty. Off by default. Multiplier / base / allowed-length: empty = 0.8 / 1.75 / 3.")}
              {@render knobBadge(["dryMultiplier", "dryBase", "dryAllowedLength"])}
            </span>
            {#if dryOn}
              <div class="flex items-end gap-2">
                <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">multiplier<input type="number" min="0" step="0.05" bind:value={dryMultiplier} disabled={knobOwned("dryMultiplier")} use:wheelAdjust class="cfg-input w-full min-w-0 disabled:opacity-40" placeholder="0.8" /></span>
                <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">base<input type="number" min="0" step="0.05" bind:value={dryBase} disabled={knobOwned("dryBase")} use:wheelAdjust class="cfg-input w-full min-w-0 disabled:opacity-40" placeholder="1.75" /></span>
                <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">allowed-len<input type="number" min="0" step="1" bind:value={dryAllowedLength} disabled={knobOwned("dryAllowedLength")} use:wheelAdjust class="cfg-input w-full min-w-0 disabled:opacity-40" placeholder="3" /></span>
              </div>
            {/if}
          </label>

          <div class="flex flex-col gap-1 text-sm col-span-2">
            <span class="text-txtsecondary flex items-center gap-1">
              Sampler defaults
              {@render hint("Server-side defaults, applied only to requests that omit the field. top-k and min-p have no OpenAI-API field, so a client cannot set them and these flags are the only thing that ever does; temperature / top-p / presence are overridden by almost every client request. Empty = the placeholder (what this model launches with today).")}
              {@render knobBadge(["temp", "topK", "topP", "minP", "presencePenalty"])}
            </span>
            <div class="flex items-end gap-2">
              <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">temp<input type="number" min="0" step="0.05" bind:value={adv.temp} disabled={knobOwned("temp")} use:wheelAdjust class="cfg-input w-full min-w-0 disabled:opacity-40" placeholder={samplerPlaceholder("--temp", 0.8)} /></span>
              <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">top-k<input type="number" min="0" step="1" bind:value={adv.topK} disabled={knobOwned("topK")} use:wheelAdjust class="cfg-input w-full min-w-0 disabled:opacity-40" placeholder={samplerPlaceholder("--top-k", 40)} /></span>
              <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">top-p<input type="number" min="0" max="1" step="0.01" bind:value={adv.topP} disabled={knobOwned("topP")} use:wheelAdjust class="cfg-input w-full min-w-0 disabled:opacity-40" placeholder={samplerPlaceholder("--top-p", 0.95)} /></span>
              <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">min-p<input type="number" min="0" max="1" step="0.01" bind:value={adv.minP} disabled={knobOwned("minP")} use:wheelAdjust class="cfg-input w-full min-w-0 disabled:opacity-40" placeholder={samplerPlaceholder("--min-p", 0.05)} /></span>
              <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">presence<input type="number" min="-2" max="2" step="0.1" bind:value={adv.presencePenalty} disabled={knobOwned("presencePenalty")} use:wheelAdjust class="cfg-input w-full min-w-0 disabled:opacity-40" placeholder={samplerPlaceholder("--presence-penalty", 0)} /></span>
            </div>
          </div>

          <label class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              Parallel slots
              {@render hint("--parallel. Concurrent conversation slots, each holding its own chat. Empty = 1, max set by Settings > Max parallel slots. The context above is the window ONE conversation gets: N slots reserve N x that KV. On an auto-sized context, raising this shrinks the window. A pinned context stays as set, so N x it plus a pinned placement can run past the card (the estimate warns).")}
              {@render knobBadge("parallel")}
            </span>
            <input type="number" min="0" max={MAX_SLOTS} step="1" bind:value={parallel} disabled={knobOwned("parallel")} use:wheelAdjust class="cfg-input disabled:opacity-40" placeholder="1" />
          </label>

          <label class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              Threads
              {@render hint("-t. CPU threads for token generation. Empty = the global default. Mostly matters for CPU-offloaded layers.")}
              {@render knobBadge("threads")}
            </span>
            <input type="number" min="0" step="1" bind:value={threads} disabled={knobOwned("threads")} use:wheelAdjust class="cfg-input disabled:opacity-40" placeholder="global default" />
          </label>
          <label class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              Batch size
              {@render hint("-ub/-b physical batch. Empty = auto (1024, or 512 for ≥64k context). Larger = faster prompt processing, more VRAM.")}
              {@render knobBadge("ub")}
            </span>
            <input type="number" min="0" step="64" bind:value={ub} disabled={knobOwned("ub")} use:wheelAdjust class="cfg-input disabled:opacity-40" placeholder="auto" />
          </label>

          <label class="flex flex-col gap-1 text-sm">
            <span class="text-txtsecondary flex items-center gap-1">
              Context checkpoints
              {@render hint("--ctx-checkpoints. KV snapshots kept to restore a diverging prompt instead of reprocessing. Auto = the sizer's pick (llama default 32). 0 disables and reserves no checkpoint VRAM. Variants inherit this unless they set their own.")}
              {@render knobBadge("ctxCheckpoints")}
            </span>
            <div class="flex items-center gap-2">
              <label class="flex items-center gap-1.5 text-xs text-txtsecondary whitespace-nowrap">
                <Toggle size="sm" checked={knobOwned("ctxCheckpoints") ? false : ctxCheckpoints == null} onchange={(on) => (ctxCheckpoints = on ? null : 0)} disabled={knobOwned("ctxCheckpoints")} /> Auto
              </label>
              {#if ctxCheckpoints != null}
                <input type="number" min="0" step="1" bind:value={ctxCheckpoints} disabled={knobOwned("ctxCheckpoints")} use:wheelAdjust class="cfg-input flex-1 disabled:opacity-40" />
              {/if}
            </div>
          </label>

        </div>

        <!-- Toggles: the on/off knobs, least-tinkered, grouped at the bottom. -->
        <div>
          <div class="font-mono text-[0.6rem] uppercase tracking-wider text-txtsecondary mb-2">Toggles</div>
          <div class="grid grid-cols-2 gap-x-4 gap-y-2">
            <label class="flex items-center gap-2 text-sm" class:opacity-40={knobOwned("reasoningFmt")}>
              <Toggle size="sm" checked={lockedToggle("reasoningFmt") ?? reasoningOn} onchange={(on) => (reasoningOn = on)} disabled={knobOwned("reasoningFmt")} />
              <span class="text-txtsecondary flex items-center gap-1">
                Reasoning
                {@render hint("Chain-of-thought reasoning. On = llama.cpp auto-detects and exposes it (default). Off disables reasoning (--reasoning-format none).")}
                {@render knobBadge("reasoningFmt")}
              </span>
            </label>
            <label class="flex items-center gap-2 text-sm" class:opacity-40={!reasoningOn || knobOwned("reasoningPreserve")}>
              <Toggle
                size="sm"
                checked={lockedToggle("reasoningPreserve", [], ["--no-reasoning-preserve"]) ?? preserveThinking}
                onchange={(on) => (preserveThinking = on)}
                disabled={!reasoningOn || knobOwned("reasoningPreserve")}
              />
              <span class="text-txtsecondary flex items-center gap-1">
                Preserve thinking
                {@render hint("Keep prior-turn <think> blocks in chat history instead of stripping them (Qwen3.6+ via --reasoning-preserve). Avoids reasoning amnesia in multi-turn/agentic loops. Needs reasoning on, a template that supports preservation, and the client must send reasoning_content back.")}
                {@render knobBadge("reasoningPreserve")}
              </span>
            </label>
            <label class="flex items-center gap-2 text-sm" class:opacity-40={!reasoningOn}>
              <span class="text-txtsecondary flex items-center gap-1">
                Reasoning budget
                {@render hint("--reasoning-budget. Max thinking tokens before the model is forced to answer. Empty = no cap. Needs reasoning on.")}
                {@render knobBadge("reasoningBudget")}
              </span>
              <input type="number" min="0" step="1000" bind:value={reasoningBudget} use:wheelAdjust disabled={!reasoningOn || knobOwned("reasoningBudget")} class="cfg-input w-24 ml-auto disabled:opacity-40" placeholder="none" />
            </label>
            <label class="flex items-center gap-2 text-sm" class:opacity-40={knobOwned("kvInRam")}>
              <Toggle size="sm" checked={lockedToggle("kvInRam", ["--no-kv-offload", "-nkvo"]) ?? kvInRam} onchange={(on) => (kvInRam = on)} disabled={knobOwned("kvInRam")} />
              <span class="text-txtsecondary flex items-center gap-1">
                KV in RAM
                {@render hint("Keep the KV cache in system RAM instead of VRAM (--no-kv-offload). Frees VRAM at the cost of speed.")}
                {@render knobBadge("kvInRam")}
              </span>
            </label>
            <label class="flex items-center gap-2 text-sm" class:opacity-40={knobOwned("flashAttn")}>
              <Toggle size="sm" checked={lockedToggle("flashAttn") ?? flashOn} onchange={(on) => (flashOn = on)} disabled={knobOwned("flashAttn")} />
              <span class="text-txtsecondary flex items-center gap-1">
                Flash attention
                {@render hint("-fa. On by default and required for a quantized KV cache (q8_0 etc.). Turn off only with an f16 KV cache.")}
                {@render knobBadge("flashAttn")}
              </span>
            </label>
            <label class="flex items-center gap-2 text-sm" class:opacity-40={knobOwned("loadMode")}>
              <Toggle
                size="sm"
                checked={lockedToggle("loadMode", ["mmap", "mlock", "mmap+mlock", "--mlock"], ["--no-mmap", "-dio", "--direct-io", "none", "dio"]) ?? mmapOn}
                onchange={(on) => (mmapOn = on)}
                disabled={knobOwned("loadMode")}
              />
              <span class="text-txtsecondary flex items-center gap-1">
                Memory-map (mmap)
                {@render hint("Memory-map weights from disk. Follows the sizer's placement default: OFF (--load-mode none) when fully GPU-resident / expert-offloaded, ON when weights sit on CPU. Toggle to force either way.")}
                {@render knobBadge("loadMode")}
              </span>
            </label>
            <label class="flex items-center gap-2 text-sm" class:opacity-40={knobOwned("loadMode")}>
              <Toggle
                size="sm"
                checked={lockedToggle("loadMode", ["mlock", "mmap+mlock", "--mlock"], ["none", "mmap", "dio"]) ?? mlock}
                onchange={(on) => (mlock = on)}
                disabled={knobOwned("loadMode")}
              />
              <span class="text-txtsecondary flex items-center gap-1">
                mlock
                {@render hint("--mlock. Lock the model in RAM so the OS never swaps it out. Needs enough free RAM for the whole model.")}
                {@render knobBadge("loadMode")}
              </span>
            </label>
            <label class="flex items-center gap-2 text-sm">
              <Toggle size="sm" bind:checked={unlisted} />
              <span class="text-txtsecondary flex items-center gap-1">
                Unlisted
                {@render hint("Hide from /v1/models listings, but still loadable by exact id.")}
              </span>
            </label>
            <label class="flex items-center gap-2 text-sm">
              <Toggle size="sm" bind:checked={skip} />
              <span class="text-txtsecondary flex items-center gap-1">
                Skip (don't emit)
                {@render hint("Exclude this model from the generated config entirely.")}
              </span>
            </label>
            <label class="flex items-center gap-2 text-sm" class:opacity-40={knobOwned("slotSavePath")}>
              <Toggle size="sm" checked={knobOwned("slotSavePath") ? true : slotCacheOn} onchange={(on) => (slotCacheOn = on)} disabled={knobOwned("slotSavePath")} />
              <span class="text-txtsecondary flex items-center gap-1">
                Save KV cache to disk
                {@render hint("Persist this model's conversations to disk (one file per chat) so a long chat survives being evicted from the slot, and is restored instead of reprocessed. Opt-in per model, and needs the global slot-cache toggle on (Settings -> KV cache) - otherwise every model in the fleet would start leaving snapshots behind.")}
                {@render knobBadge("slotSavePath")}
              </span>
            </label>
            <label class="flex items-center gap-2 text-sm {slotCacheOn ? '' : 'opacity-50'}">
              <Toggle size="sm" bind:checked={slotCachePreambleOn} disabled={!slotCacheOn} />
              <span class="text-txtsecondary flex items-center gap-1">
                Preamble caches
                {@render hint("The other half of the above: one shared system+tools KV per agent (not per chat), minted unprompted on that agent's first request and reused as the seed of every cold load with the same preamble. Hundreds of MB each and exempt from the disk / session caps (newest 3 per model kept), so it can be turned off on its own while conversation snapshots keep saving. Skipped automatically on hybrid/recurrent models.")}
              </span>
            </label>
          </div>
        </div>

        <!-- Advanced / power-user llama-server knobs. Collapsed; every field
             inherits/omits unless set. Same knobs available per-variant below. -->
        <details class="group">
          <summary class="cursor-pointer font-semibold text-sm uppercase tracking-wider text-txtsecondary hover:text-txtmain">
            Advanced
          </summary>
          <div class="mt-2 grid grid-cols-2 gap-x-4 gap-y-2 text-sm">
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">Batch threads {@render hint("-tb. CPU threads for prompt/batch processing. Empty = same as -t.")}{@render knobBadge("threadsBatch")}</span>
              <input type="number" min="0" step="1" bind:value={adv.threadsBatch} disabled={knobOwned("threadsBatch")} use:wheelAdjust class="cfg-input w-20 ml-auto disabled:opacity-40" placeholder="auto" />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">Priority {@render hint("--prio. 0 normal, 1 medium, 2 high, 3 realtime.")}{@render knobBadge("prio")}</span>
              <input type="number" min="0" max="3" step="1" bind:value={adv.prio} disabled={knobOwned("prio")} use:wheelAdjust class="cfg-input w-20 ml-auto disabled:opacity-40" placeholder="0" />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">Cache reuse {@render hint("--cache-reuse N. Min chunk reused from the prompt cache via KV-shifting. 0 = off.")}{@render knobBadge("cacheReuse")}</span>
              <input type="number" min="0" step="64" bind:value={adv.cacheReuse} disabled={knobOwned("cacheReuse")} use:wheelAdjust class="cfg-input w-20 ml-auto disabled:opacity-40" placeholder="off" />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">Log verbosity {@render hint("-lv N. llama-server log verbosity threshold. Raise it to capture the load-time buffer-size report in the model log. Empty = backend default.")}{@render knobBadge("logVerbosity")}</span>
              <input type="number" min="0" step="1" bind:value={adv.logVerbosity} disabled={knobOwned("logVerbosity")} use:wheelAdjust class="cfg-input w-20 ml-auto disabled:opacity-40" placeholder="default" />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">Cache RAM (MiB) {@render hint("-cram. Max prompt-cache size in MiB. Empty = llama default (8192).")}{@render knobBadge("cacheRam")}</span>
              <input type="number" min="0" step="512" bind:value={adv.cacheRamMB} disabled={knobOwned("cacheRam")} use:wheelAdjust class="cfg-input w-20 ml-auto disabled:opacity-40" placeholder="8192" />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">Checkpoint spacing {@render hint("-cms. Min tokens between context checkpoints. Empty = llama default (8192).")}{@render knobBadge("checkpointMinStep")}</span>
              <input type="number" min="0" step="512" bind:value={adv.checkpointMinStep} disabled={knobOwned("checkpointMinStep")} use:wheelAdjust class="cfg-input w-20 ml-auto disabled:opacity-40" placeholder="8192" />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">Spec draft n-min {@render hint("--spec-draft-n-min. Minimum draft tokens per speculative step. 0 = default.")}{@render knobBadge("specDraftNMin")}</span>
              <input type="number" min="0" step="1" bind:value={adv.specDraftNMin} disabled={knobOwned("specDraftNMin")} use:wheelAdjust class="cfg-input w-20 ml-auto disabled:opacity-40" placeholder="0" />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">Slot match {@render hint("-sps. Prompt-similarity threshold (0..1) to reuse a slot. 0 = omit.")}{@render knobBadge("slotPromptSimilarity")}</span>
              <input type="number" min="0" max="1" step="0.05" bind:value={adv.slotPromptSimilarity} disabled={knobOwned("slotPromptSimilarity")} use:wheelAdjust class="cfg-input w-20 ml-auto disabled:opacity-40" placeholder="off" />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">Main GPU {@render hint("-mg. Primary GPU index. Applies only with split mode none or row; the default layer split ignores it. Empty = the device quartermaster picked (the one with the most capacity), not GPU 0.")}{@render knobBadge("mainGpu")}</span>
              <input type="number" min="0" step="1" bind:value={adv.mainGpu} disabled={knobOwned("mainGpu")} use:wheelAdjust class="cfg-input w-20 ml-auto disabled:opacity-40" placeholder="auto" />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">Draft KV-K {@render hint("-ctkd. Draft/spec context K cache type, including a baked-in MTP head. Empty = match KV-K.")}{@render knobBadge("kvKDraft")}</span>
              <input type="text" bind:value={adv.kvKDraft} disabled={knobOwned("kvKDraft")} class="cfg-input w-20 ml-auto disabled:opacity-40" placeholder="f16" />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">Draft KV-V {@render hint("-ctvd. Draft/spec context V cache type, including a baked-in MTP head. Empty = match KV-V.")}{@render knobBadge("kvVDraft")}</span>
              <input type="text" bind:value={adv.kvVDraft} disabled={knobOwned("kvVDraft")} class="cfg-input w-20 ml-auto disabled:opacity-40" placeholder="f16" />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">SWA KV {@render hint("--cache-type-k-swa / -v-swa. Cache type for the sliding-window layers (K and V). Empty = match KV-K/KV-V. Only emitted on SWA models with a backend that supports it.")}{@render knobBadge("kvSwa")}</span>
              <input type="text" bind:value={adv.kvSwa} disabled={knobOwned("kvSwa")} class="cfg-input w-20 ml-auto disabled:opacity-40" placeholder="same" />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">Idle-slot cache {@render hint("--cache-idle-slots. Save idle slots to the prompt cache. inherit = llama default.")}{@render knobBadge("cacheIdleSlots")}</span>
              <Select bind:value={adv.cacheIdleSlots} options={ONOFF_INHERIT} ariaLabel="Cache idle slots" class="ml-auto w-32" disabled={knobOwned("cacheIdleSlots")} />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">Context shift {@render hint("--context-shift. Slide the window on overflow. inherit = llama default (off).")}{@render knobBadge("contextShift")}</span>
              <Select bind:value={adv.contextShift} options={ONOFF_INHERIT} ariaLabel="Context shift" class="ml-auto w-32" disabled={knobOwned("contextShift")} />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">RoPE scaling {@render hint("--rope-scaling. Context-extension method. auto = from model.")}{@render knobBadge("ropeScaling")}</span>
              <Select bind:value={adv.ropeScaling} options={ROPE_SEL_AUTO} ariaLabel="RoPE scaling" class="ml-auto w-32" disabled={knobOwned("ropeScaling")} />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">Split mode {@render hint("-sm. Multi-GPU split strategy. auto = from model.")}{@render knobBadge("splitMode")}</span>
              <Select bind:value={adv.splitMode} options={SPLIT_SEL_AUTO} ariaLabel="Split mode" class="ml-auto w-32" disabled={knobOwned("splitMode")} />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">RoPE scale {@render hint("--rope-scale. Context scaling factor (expand ctx by N). 0 = omit.")}{@render knobBadge("ropeScale")}</span>
              <input type="number" min="0" step="0.5" bind:value={adv.ropeScale} disabled={knobOwned("ropeScale")} use:wheelAdjust class="cfg-input w-20 ml-auto disabled:opacity-40" placeholder="auto" />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">RoPE freq base {@render hint("--rope-freq-base. NTK base frequency. 0 = from model.")}{@render knobBadge("ropeFreqBase")}</span>
              <input type="number" min="0" step="10000" bind:value={adv.ropeFreqBase} disabled={knobOwned("ropeFreqBase")} use:wheelAdjust class="cfg-input w-24 ml-auto disabled:opacity-40" placeholder="auto" />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">YaRN orig ctx {@render hint("--yarn-orig-ctx. Model's original training context. 0 = from model.")}{@render knobBadge("yarnOrigCtx")}</span>
              <input type="number" min="0" step="1024" bind:value={adv.yarnOrigCtx} disabled={knobOwned("yarnOrigCtx")} use:wheelAdjust class="cfg-input w-24 ml-auto disabled:opacity-40" placeholder="auto" />
            </label>
            <label class="flex items-center gap-2">
              <span class="text-txtsecondary flex items-center gap-1">Tensor split {@render hint("-ts. Per-GPU proportion, comma list e.g. 3,1. Empty = the split quartermaster generated across your GPUs.")}{@render knobBadge("tensorSplit")}</span>
              <input type="text" bind:value={adv.tensorSplit} disabled={knobOwned("tensorSplit")} class="cfg-input w-24 ml-auto disabled:opacity-40" placeholder="auto" />
            </label>
            <label class="flex items-center gap-2 col-span-2">
              <span class="text-txtsecondary flex items-center gap-1 shrink-0">Override tensor {@render hint("-ot. Manual tensor→buffer placement pattern, e.g. exps=CPU. Empty = omit.")}{@render knobBadge("overrideTensor")}</span>
              <input type="text" bind:value={adv.overrideTensor} disabled={knobOwned("overrideTensor")} class="cfg-input flex-1 ml-auto font-mono disabled:opacity-40" placeholder="regex=BUFFER" />
            </label>
            <label class="flex items-center gap-2 col-span-2">
              <span class="text-txtsecondary flex items-center gap-1 shrink-0">Chat template file {@render hint("--chat-template-file. Path to a .jinja chat template replacing the gguf's baked-in one - use a vendor-fixed template (e.g. Gemma, Qwen) without rebuilding the gguf. Empty = the baked-in template (or Quartermaster's built-in Qwen 3.5/3.6 fix).")}{@render knobBadge("chatTemplateFile")}</span>
              <input type="text" bind:value={adv.chatTemplateFile} disabled={knobOwned("chatTemplateFile")} class="cfg-input flex-1 ml-auto font-mono disabled:opacity-40" placeholder="D:/LLM/Models/templates/gemma4.jinja" spellcheck="false" />
              <button
                type="button" use:tip={"Browse for a .jinja template"} aria-label="Browse for a chat template file"
                disabled={knobOwned("chatTemplateFile")}
                class="shrink-0 p-1.5 rounded border border-transparent text-txtsecondary hover:text-primary hover:border-primary transition-colors"
                onclick={() => browseFile("template", (p) => (adv.chatTemplateFile = p), adv.chatTemplateFile)}
              ><FolderOpen size={14} /></button>
            </label>
            <label class="flex items-center gap-2">
              <Toggle size="sm" checked={lockedToggle("loadMode", ["-dio", "--direct-io", "dio"], ["--no-mmap", "none", "mmap", "mlock", "mmap+mlock"]) ?? adv.directIo} onchange={(on) => (adv.directIo = on)} disabled={knobOwned("loadMode")} />
              <span class="text-txtsecondary flex items-center gap-1">Direct I/O {@render hint("-dio. DirectIO for faster cold model load where supported.")}{@render knobBadge("loadMode")}</span>
            </label>
            <label class="flex items-center gap-2">
              <Toggle size="sm" checked={lockedToggle("swaFull") ?? adv.swaFull} onchange={(on) => (adv.swaFull = on)} disabled={knobOwned("swaFull")} />
              <span class="text-txtsecondary flex items-center gap-1">Full SWA cache {@render hint("--swa-full. Keep the full sliding-window KV cache (Gemma etc.).")}{@render knobBadge("swaFull")}</span>
            </label>
            <label class="flex items-center gap-2">
              <Toggle size="sm" checked={lockedToggle("noOpOffload") ?? adv.noOpOffload} onchange={(on) => (adv.noOpOffload = on)} disabled={knobOwned("noOpOffload")} />
              <span class="text-txtsecondary flex items-center gap-1">No op-offload {@render hint("--no-op-offload. Keep host tensor ops on the CPU.")}{@render knobBadge("noOpOffload")}</span>
            </label>
            <label class="flex items-center gap-2">
              <Toggle size="sm" checked={lockedToggle("noRepack") ?? adv.noRepack} onchange={(on) => (adv.noRepack = on)} disabled={knobOwned("noRepack")} />
              <span class="text-txtsecondary flex items-center gap-1">No repack {@render hint("--no-repack. Disable weight repacking at load.")}{@render knobBadge("noRepack")}</span>
            </label>
          </div>
        </details>

        <!-- Launch arguments: the user's text verbatim, and the composed command
             it produces. Both collapsed; the form fields keep owning their knobs
             and the server composes the two layers (ui-svelte/launch-args.md). -->
        <LaunchArgsPanes bind:customArgs bind:customArgsOff layers={cmdLayers} fallback={cmdDraft} />
        <LaunchEnvPane bind:env />
        <p class="text-xs text-txtsecondary mt-1 font-mono break-all">{config.gguf}</p>
        {:else if selectedV}
          {@const sv = selectedV}
          <p class="text-xs text-txtsecondary -mt-1">
            Editing variant <span class="font-mono text-txtmain">{config.id}{config.id.endsWith(`-${sv.name}`) ? "" : `-${sv.name || "(unnamed)"}`}</span>.
            Anything left unset inherits from <button type="button" class="underline hover:text-txtmain" onclick={() => (selectedV = null)}>Default</button>.
          </p>
          {#if selectedIsDefault}
            <p class="text-xs text-warning bg-warning/10 border border-warning/30 rounded px-2 py-1.5">
              ⚠ Fleet-wide variant - shared by <strong>every</strong> model. Saving rewrites it globally, not just for {config.id}.
            </p>
          {/if}
          <div class="grid grid-cols-2 gap-3">
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                Name (suffix)
                {@render hint("The variant's id suffix and listen-name. The model loads as <base-id>-<name>.")}
                {#if sv.name === "vision"}{@render borrowedMmproj()}{/if}
              </span>
              {#if sv.name === "vision"}
                <input type="text" value="vision" readonly class="cfg-input opacity-70" use:tip={visionNameTip} />
              {:else}
                <input type="text" bind:this={nameInput} value={sv.name} oninput={renameSelectedVariant} class="cfg-input" placeholder="e.g. game, long, judge" />
              {/if}
            </label>
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                Target VRAM
                {@render hint("Size this variant against this VRAM budget. Auto = inherit the global target.")}
                <span class="ml-auto font-mono text-txtmain">{sv.vramTargetGB ? `${Number(sv.vramTargetGB).toFixed(1)} GB` : "auto"}</span>
              </span>
              <div class="flex items-center gap-3">
                <label class="flex items-center gap-1.5 text-xs text-txtsecondary whitespace-nowrap">
                  <Toggle size="sm" checked={!sv.vramTargetGB} onchange={(on) => setVVramAuto(on)} /> Auto
                </label>
                <input type="range" min="0" max={maxVram} step="0.5" value={sv.vramTargetGB || 0} oninput={(e) => (sv.vramTargetGB = Number((e.currentTarget as HTMLInputElement).value))} disabled={!sv.vramTargetGB} use:wheelAdjust class="flex-1 disabled:opacity-40" />
                <span class="text-xs text-txtsecondary font-mono whitespace-nowrap">max {maxVram.toFixed(0)}G</span>
              </div>
            </label>

            <label class="flex flex-col gap-1 text-sm col-span-2">
              <span class="text-txtsecondary flex items-center gap-1">
                Context window
                {@render hint("Tokens this variant can attend to. Auto = the sizer picks to fit VRAM.")}
                <span class="ml-auto font-mono text-txtmain">{sv.ctx ? fmtCtx(sv.ctx) : "auto"}</span>
              </span>
              <div class="flex items-center gap-3">
                <label class="flex items-center gap-1.5 text-xs text-txtsecondary whitespace-nowrap">
                  <Toggle size="sm" checked={!sv.ctx} onchange={(on) => setVCtxAuto(on)} /> Auto
                </label>
                <input type="range" min={CTX_MIN} max={maxCtx} step="4096" value={sv.ctx || CTX_MIN} oninput={(e) => (sv.ctx = Number((e.currentTarget as HTMLInputElement).value))} disabled={!sv.ctx} use:wheelAdjust class="flex-1 disabled:opacity-40" />
                <span class="text-xs text-txtsecondary font-mono whitespace-nowrap">max {fmtCtx(maxCtx)}</span>
              </div>
            </label>

            <label class="flex flex-col gap-1 text-sm col-span-2">
              <span class="text-txtsecondary flex items-center gap-1">
                Offloaded layers
                {@render hint("Force how many layers run on the CPU for this variant, overriding the auto sizer. Auto = inherit / let the sizer pick.")}
                <span class="ml-auto font-mono text-txtmain">{sv.cpuOffload ? `${sv.cpuOffload}/${maxOffload}` : "auto"}</span>
              </span>
              <div class="flex items-center gap-3">
                <label class="flex items-center gap-1.5 text-xs text-txtsecondary whitespace-nowrap">
                  <Toggle size="sm" checked={!sv.cpuOffload} onchange={(on) => setVOffloadAuto(on)} /> Auto
                </label>
                <input type="range" min="0" max={maxOffload} step="1" value={sv.cpuOffload || 0} oninput={(e) => (sv.cpuOffload = Number((e.currentTarget as HTMLInputElement).value))} disabled={!sv.cpuOffload} use:wheelAdjust class="flex-1 disabled:opacity-40" />
                <span class="text-xs text-txtsecondary font-mono whitespace-nowrap">max {maxOffload}</span>
              </div>
            </label>

            {#if sv.name === "vision" || mmprojResolved || sv.mmproj || sv.mmprojFile}
              <label class="flex flex-col gap-1 text-sm col-span-2">
                <span class="text-txtsecondary flex items-center gap-1">
                  Image projector
                  {#if sv.name === "vision"}
                    {@render hint("Where THIS twin's CLIP projector lives: the Default tab pins the default id and its tiers. Blank keeps the twin on the GPU, which is what it exists for - the fastest image encode, paid for in context/offload on every request. In RAM (--no-mmproj-offload) frees that VRAM and encodes on the CPU: seconds per image, token speed untouched. None drops the twin; the other ids keep taking images.")}
                  {:else}
                    {@render hint("Where this variant's CLIP projector lives. Blank inherits the Default tab's pick. On GPU: the fastest image encode, paid for in context/offload on every request. In RAM (--no-mmproj-offload): no VRAM, a CPU encode of seconds per image. None: this id takes no images; the others keep them.")}
                  {/if}
                </span>
                <Select bind:value={sv.mmproj} options={sv.name === "vision" ? MMPROJ_SEL_INHERIT : MMPROJ_SEL_VARIANT} ariaLabel="Image projector placement" />
              </label>
              <label class="flex flex-col gap-1 text-sm col-span-2">
                <span class="text-txtsecondary flex items-center gap-1">
                  Projector file
                  {@render hint("--mmproj. The projector gguf this variant loads. Empty inherits the Default tab's path; none forces it back to discovery (the projector next to the model, or a family member's).")}
                </span>
                <div class="flex items-center gap-2">
                  <input type="text" value={sv.mmprojFile ?? ""} oninput={(e) => (sv.mmprojFile = (e.currentTarget as HTMLInputElement).value)} class="cfg-input flex-1 font-mono" placeholder="inherit / none" spellcheck="false" />
                  <button
                    type="button" use:tip={"Browse for a projector .gguf"} aria-label="Browse for a vision projector file"
                    class="shrink-0 p-1.5 rounded border border-transparent text-txtsecondary hover:text-primary hover:border-primary transition-colors"
                    onclick={() => browseFile("mmproj", (p) => (sv.mmprojFile = p), sv.mmprojFile)}
                  ><FolderOpen size={14} /></button>
                  <button
                    type="button"
                    use:tip={"No pinned projector: this variant goes back to discovery, ignoring the model-wide path"}
                    aria-pressed={isNone(sv.mmprojFile)}
                    class="shrink-0 px-1.5 py-1 rounded border text-xs transition-colors {isNone(sv.mmprojFile) ? 'border-primary text-primary' : 'border-transparent text-txtsecondary hover:text-primary hover:border-primary'}"
                    onclick={() => (sv.mmprojFile = isNone(sv.mmprojFile) ? "" : NONE_SENTINEL)}
                  >None</button>
                </div>
              </label>
            {/if}
            {#if config?.ngramRelevant || sv.ngramFile || sv.ngramIo}
              <div class="flex flex-col gap-1 text-sm col-span-2">
                <span class="text-txtsecondary flex items-center gap-1">
                  N-gram table
                  {@render hint("--ple. Empty inherits the Default tab's table; none drops --ple on this variant. The I/O choice inherits too. VRAM is not an option: the engine keeps this table in host memory.")}
                </span>
                <div class="flex items-center gap-2">
                  <input type="text" value={sv.ngramFile ?? ""} oninput={(e) => (sv.ngramFile = (e.currentTarget as HTMLInputElement).value)} class="cfg-input flex-1 font-mono" placeholder="inherit / none" spellcheck="false" />
                  <button
                    type="button" use:tip={"Browse for an n-gram table .gguf"} aria-label="Browse for an n-gram table file"
                    class="shrink-0 p-1.5 rounded border border-transparent text-txtsecondary hover:text-primary hover:border-primary transition-colors"
                    onclick={() => browseFile("ngram", (p) => (sv.ngramFile = p), sv.ngramFile)}
                  ><FolderOpen size={14} /></button>
                  <button
                    type="button"
                    use:tip={"No external table: this variant loads without --ple"}
                    aria-pressed={isNone(sv.ngramFile)}
                    class="shrink-0 px-1.5 py-1 rounded border text-xs transition-colors {isNone(sv.ngramFile) ? 'border-primary text-primary' : 'border-transparent text-txtsecondary hover:text-primary hover:border-primary'}"
                    onclick={() => (sv.ngramFile = isNone(sv.ngramFile) ? "" : NONE_SENTINEL)}
                  >None</button>
                  <Select bind:value={sv.ngramIo} options={NGRAM_IO_OPTS_VARIANT} ariaLabel="N-gram table I/O" class="w-44 shrink-0" />
                </div>
              </div>
            {/if}
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary">KV cache K</span>
              <Select bind:value={sv.kvK} options={KV_SEL_INHERIT} ariaLabel="KV cache K" />
            </label>
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary">KV cache V</span>
              <Select bind:value={sv.kvV} options={KV_SEL_INHERIT} ariaLabel="KV cache V" />
            </label>

            <div class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                Speculative
                {@render borrowedDraft()}
              </span>
              {@render specRow(sv.spec, (v) => (sv.spec = v), false, spec)}
            </div>

            {#if vEffSpecs.includes("draft-mtp") || vEffSpecs.includes("draft-dflash")}
              <label class="flex flex-col gap-1 text-sm">
                <span class="text-txtsecondary flex items-center gap-1">
                  Draft n-max
                  {@render hint(`--spec-draft-n-max for this variant. Empty / 0 = inherit (${specDraftNMax !== "" && Number(specDraftNMax) > 0 ? specDraftNMax : vEffSpecs.includes("draft-dflash") ? "5" : "2"}).`)}
                </span>
                <input type="number" min="0" step="1" value={vnum(sv.specDraftNMax)} oninput={(e) => (sv.specDraftNMax = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input" placeholder={`inherit (${specDraftNMax !== "" && Number(specDraftNMax) > 0 ? specDraftNMax : vEffSpecs.includes("draft-dflash") ? "5" : "2"})`} />
              </label>
            {/if}
            {#if vEffSpecs.includes("ngram-map-k4v")}
              <label class="flex flex-col gap-1 text-sm">
                <span class="text-txtsecondary flex items-center gap-1">
                  ngram size-n / size-m
                  {@render hint("--spec-ngram-map-k4v-size-n / -size-m for this variant. Empty / 0 = inherit.")}
                </span>
                <div class="flex items-end gap-2">
                  <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">size-n<input type="number" min="0" step="1" value={vnum(sv.specNgramSizeN)} oninput={(e) => (sv.specNgramSizeN = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-full min-w-0" placeholder="inherit" /></span>
                  <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">size-m<input type="number" min="0" step="1" value={vnum(sv.specNgramSizeM)} oninput={(e) => (sv.specNgramSizeM = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-full min-w-0" placeholder="inherit" /></span>
                </div>
              </label>
              <label class="flex flex-col gap-1 text-sm">
                <span class="text-txtsecondary flex items-center gap-1">
                  ngram min-hits
                  {@render hint("--spec-ngram-map-k4v-min-hits for this variant. Empty / 0 = inherit.")}
                </span>
                <input type="number" min="0" step="1" value={vnum(sv.specNgramMinHits)} oninput={(e) => (sv.specNgramMinHits = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input" placeholder="inherit" />
              </label>
              <label class="flex items-center gap-2 text-sm self-end">
                <Toggle size="sm" bind:checked={sv.specDefault} />
                <span class="text-txtsecondary flex items-center gap-1">
                  spec-default
                  {@render hint("--spec-default for this variant.")}
                </span>
              </label>
            {/if}
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                Batch size
                {@render hint("-ub/-b physical batch for this variant. Empty / 0 = inherit.")}
              </span>
              <input type="number" min="0" step="64" value={vnum(sv.ub)} oninput={(e) => (sv.ub = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input" placeholder={ub === "" ? "inherit (auto)" : `inherit (${ub})`} />
            </label>

            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                Threads
                {@render hint("-t. CPU threads for this variant. Empty / 0 = inherit.")}
              </span>
              <input type="number" min="0" step="1" value={vnum(sv.threads)} oninput={(e) => (sv.threads = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input" placeholder={threads === "" ? "inherit (global)" : `inherit (${threads})`} />
            </label>
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                Parallel slots
                {@render hint("--parallel concurrent request slots for this variant. Empty / 0 = inherit (1).")}
              </span>
              <input type="number" min="0" step="1" value={vnum(sv.parallel)} oninput={(e) => (sv.parallel = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input" placeholder={parallel === "" ? "inherit (1)" : `inherit (${parallel})`} />
            </label>

            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                Context checkpoints
                {@render hint("--ctx-checkpoints. KV snapshots kept to restore a diverging prompt instead of reprocessing. Inherit = model-wide default (32). 0 disables and reserves no checkpoint VRAM (used by the judge variant).")}
              </span>
              <div class="flex items-center gap-2">
                <label class="flex items-center gap-1.5 text-xs text-txtsecondary whitespace-nowrap">
                  <Toggle size="sm" checked={sv.ctxCheckpoints == null} onchange={(on) => setVCheckpointsInherit(on)} /> Inherit
                </label>
                {#if sv.ctxCheckpoints != null}
                  <input type="number" min="0" step="1" bind:value={sv.ctxCheckpoints} use:wheelAdjust class="cfg-input flex-1" />
                {/if}
              </div>
            </label>
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                DRY sampler
                {@render hint("DRY repetition penalty. Inherit = model default (on). Off disables it for this variant (the judge variant turns it off).")}
              </span>
              <Select value={vDryValue()} onchange={setVDry} options={ONOFF_INHERIT_OFF} ariaLabel="DRY sampler" />
              {#if vDryValue() !== "off"}
                <div class="flex items-end gap-2">
                  <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">multiplier<input type="number" min="0" step="0.05" value={vnum(sv.dryMultiplier)} oninput={(e) => (sv.dryMultiplier = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-full min-w-0" placeholder="0.8" /></span>
                  <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">base<input type="number" min="0" step="0.05" value={vnum(sv.dryBase)} oninput={(e) => (sv.dryBase = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-full min-w-0" placeholder="1.75" /></span>
                  <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">allowed-len<input type="number" min="0" step="1" value={vnum(sv.dryAllowedLength)} oninput={(e) => (sv.dryAllowedLength = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-full min-w-0" placeholder="3" /></span>
                </div>
              {/if}
            </label>
            <div class="flex flex-col gap-1 text-sm">
              <span class="text-txtsecondary flex items-center gap-1">
                Sampler defaults
                {@render hint("Server-side defaults for requests that omit the field. Empty = inherit the model-wide value. 0 is a real setting here (greedy temp, min-p off), so clear the box to inherit; don't type 0.")}
              </span>
              <div class="flex items-end gap-2">
                <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">temp<input type="number" min="0" step="0.05" value={vsamp(sv.temp)} oninput={(e) => (sv.temp = vsampSet(e))} use:wheelAdjust class="cfg-input w-full min-w-0" placeholder={samplerPlaceholder("--temp", 0.8)} /></span>
                <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">top-k<input type="number" min="0" step="1" value={vsamp(sv.topK)} oninput={(e) => (sv.topK = vsampSet(e))} use:wheelAdjust class="cfg-input w-full min-w-0" placeholder={samplerPlaceholder("--top-k", 40)} /></span>
                <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">top-p<input type="number" min="0" max="1" step="0.01" value={vsamp(sv.topP)} oninput={(e) => (sv.topP = vsampSet(e))} use:wheelAdjust class="cfg-input w-full min-w-0" placeholder={samplerPlaceholder("--top-p", 0.95)} /></span>
                <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">min-p<input type="number" min="0" max="1" step="0.01" value={vsamp(sv.minP)} oninput={(e) => (sv.minP = vsampSet(e))} use:wheelAdjust class="cfg-input w-full min-w-0" placeholder={samplerPlaceholder("--min-p", 0.05)} /></span>
                <span class="flex flex-col gap-0.5 flex-1 min-w-0 text-xs text-txtsecondary">presence<input type="number" min="-2" max="2" step="0.1" value={vsamp(sv.presencePenalty)} oninput={(e) => (sv.presencePenalty = vsampSet(e))} use:wheelAdjust class="cfg-input w-full min-w-0" placeholder={samplerPlaceholder("--presence-penalty", 0)} /></span>
              </div>
            </div>

          </div>

          <!-- Toggles: same knobs as Default, scoped to this variant. -->
          <div>
            <div class="font-mono text-[0.6rem] uppercase tracking-wider text-txtsecondary mb-2">Toggles</div>
            <div class="grid grid-cols-2 gap-x-4 gap-y-2">
              <label class="flex items-center gap-2 text-sm">
                <Toggle size="sm" checked={sv.reasoningFmt !== "off"} onchange={(on) => (sv.reasoningFmt = on ? "" : "off")} />
                <span class="text-txtsecondary flex items-center gap-1">
                  Reasoning
                  {@render hint("Chain-of-thought reasoning. Off disables it (--reasoning-format none) for this variant.")}
                </span>
              </label>
              <label class="flex items-center gap-2 text-sm">
                <Toggle size="sm" checked={sv.preserveThinking !== false} disabled={sv.reasoningFmt === "off"} onchange={(on) => (sv.preserveThinking = on ? null : false)} />
                <span class="text-txtsecondary flex items-center gap-1">
                  Preserve thinking
                  {@render hint("Keep prior-turn <think> blocks in chat history (Qwen3.6+). On by default for this variant; needs reasoning on.")}
                </span>
              </label>
              <label class="flex items-center gap-2 text-sm">
                <Toggle size="sm" bind:checked={sv.kvInRam} />
                <span class="text-txtsecondary flex items-center gap-1">
                  KV in RAM
                  {@render hint("Keep this variant's KV cache in system RAM (--no-kv-offload). Frees VRAM at the cost of speed.")}
                </span>
              </label>
              <label class="flex items-center gap-2 text-sm">
                <Toggle size="sm" checked={sv.flashAttn !== "off"} onchange={(on) => (sv.flashAttn = on ? "" : "off")} />
                <span class="text-txtsecondary flex items-center gap-1">
                  Flash attention
                  {@render hint("-fa. On by default and required for a quantized KV cache. Turn off only with an f16 KV cache.")}
                </span>
              </label>
              <label class="flex items-center gap-2 text-sm">
                <Toggle size="sm" checked={variantMmapOn(sv)} onchange={(on) => (sv.mmap = on === variantMmapInherit(sv) ? "" : on ? "on" : "off")} />
                <span class="text-txtsecondary flex items-center gap-1">
                  Memory-map (mmap)
                  {@render hint("Memory-map weights from disk. Follows this variant's placement default (off when GPU-resident). Off forces --load-mode none, reading weights into RAM up front.")}
                </span>
              </label>
              <label class="flex items-center gap-2 text-sm">
                <Toggle size="sm" bind:checked={sv.mlock} />
                <span class="text-txtsecondary flex items-center gap-1">
                  mlock
                  {@render hint("--mlock. Lock the model in RAM so the OS never swaps it out.")}
                </span>
              </label>
              <label class="flex items-center gap-2 text-sm">
                <Toggle size="sm" bind:checked={sv.unlisted} />
                <span class="text-txtsecondary flex items-center gap-1">
                  Unlisted
                  {@render hint("Hide this variant from /v1/models, but keep it loadable by exact id.")}
                </span>
              </label>
              <label class="flex items-center gap-2 text-sm col-span-2">
                <span class="text-txtsecondary flex items-center gap-1 shrink-0">
                  Save KV cache to disk
                  {@render hint("Persist this variant's KV cache to disk so a long chat survives slot eviction and is restored instead of reprocessed. inherit = use the Default tab's setting. Needs the global slot-cache toggle on (Dashboard).")}
                </span>
                <Select value={vSlotCacheValue()} onchange={setVSlotCache} options={ONOFF_INHERIT_PLAIN} ariaLabel="Slot cache" class="ml-auto w-32" />
              </label>
            </div>
          </div>

          <!-- Advanced knobs for this variant; empty/unset inherits Default. -->
          <details class="group">
            <summary class="cursor-pointer font-semibold text-sm uppercase tracking-wider text-txtsecondary hover:text-txtmain">
              Advanced
            </summary>
            <div class="mt-2 grid grid-cols-2 gap-x-4 gap-y-2 text-sm">
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">Batch threads {@render hint("-tb. CPU threads for prompt/batch processing.")}</span>
                <input type="number" min="0" step="1" value={vnum(sv.threadsBatch)} oninput={(e) => (sv.threadsBatch = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-20 ml-auto" placeholder="inherit" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">Priority {@render hint("--prio. 0 normal, 1 medium, 2 high, 3 realtime.")}</span>
                <input type="number" min="0" max="3" step="1" value={vnum(sv.prio)} oninput={(e) => (sv.prio = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-20 ml-auto" placeholder="inherit" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">Cache reuse {@render hint("--cache-reuse N. Prefix KV-shift reuse. 0 = off.")}</span>
                <input type="number" min="0" step="64" value={vnum(sv.cacheReuse)} oninput={(e) => (sv.cacheReuse = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-20 ml-auto" placeholder="inherit" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">Cache RAM (MiB) {@render hint("-cram. Prompt-cache size MiB.")}</span>
                <input type="number" min="0" step="512" value={vnum(sv.cacheRamMB)} oninput={(e) => (sv.cacheRamMB = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-20 ml-auto" placeholder="inherit" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">Checkpoint spacing {@render hint("-cms. Min tokens between context checkpoints.")}</span>
                <input type="number" min="0" step="512" value={vnum(sv.checkpointMinStep)} oninput={(e) => (sv.checkpointMinStep = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-20 ml-auto" placeholder="inherit" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">Spec draft n-min {@render hint("--spec-draft-n-min. Min draft tokens per step.")}</span>
                <input type="number" min="0" step="1" value={vnum(sv.specDraftNMin)} oninput={(e) => (sv.specDraftNMin = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-20 ml-auto" placeholder="inherit" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">Slot match {@render hint("-sps. Slot prompt-similarity threshold (0..1).")}</span>
                <input type="number" min="0" max="1" step="0.05" value={vnum(sv.slotPromptSimilarity)} oninput={(e) => (sv.slotPromptSimilarity = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-20 ml-auto" placeholder="inherit" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">Main GPU {@render hint("-mg. Primary GPU index.")}</span>
                <input type="number" min="0" step="1" value={vnum(sv.mainGpu)} oninput={(e) => (sv.mainGpu = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-20 ml-auto" placeholder="inherit" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">Draft KV-K {@render hint("-ctkd. Draft/spec K cache type.")}</span>
                <input type="text" value={sv.kvKDraft ?? ""} oninput={(e) => (sv.kvKDraft = (e.currentTarget as HTMLInputElement).value)} class="cfg-input w-20 ml-auto" placeholder="inherit" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">Draft KV-V {@render hint("-ctvd. Draft/spec V cache type.")}</span>
                <input type="text" value={sv.kvVDraft ?? ""} oninput={(e) => (sv.kvVDraft = (e.currentTarget as HTMLInputElement).value)} class="cfg-input w-20 ml-auto" placeholder="inherit" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">SWA KV {@render hint("--cache-type-k-swa / -v-swa. Cache type for the sliding-window layers (K and V).")}</span>
                <input type="text" value={sv.kvSwa ?? ""} oninput={(e) => (sv.kvSwa = (e.currentTarget as HTMLInputElement).value)} class="cfg-input w-20 ml-auto" placeholder="inherit" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">Idle-slot cache {@render hint("--cache-idle-slots. inherit = Default's value.")}</span>
                <Select value={sv.cacheIdleSlots ?? ""} onchange={(v) => (sv.cacheIdleSlots = v)} options={ONOFF_INHERIT} ariaLabel="Cache idle slots" class="ml-auto w-32" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">Context shift {@render hint("--context-shift. inherit = Default's value.")}</span>
                <Select value={sv.contextShift ?? ""} onchange={(v) => (sv.contextShift = v)} options={ONOFF_INHERIT} ariaLabel="Context shift" class="ml-auto w-32" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">RoPE scaling {@render hint("--rope-scaling. Context-extension method.")}</span>
                <Select value={sv.ropeScaling ?? ""} onchange={(v) => (sv.ropeScaling = v)} options={ROPE_SEL_INHERIT} ariaLabel="RoPE scaling" class="ml-auto w-32" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">Split mode {@render hint("-sm. Multi-GPU split strategy.")}</span>
                <Select value={sv.splitMode ?? ""} onchange={(v) => (sv.splitMode = v)} options={SPLIT_SEL_INHERIT} ariaLabel="Split mode" class="ml-auto w-32" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">RoPE scale {@render hint("--rope-scale. Ctx scaling factor. 0 = inherit.")}</span>
                <input type="number" min="0" step="0.5" value={vnum(sv.ropeScale)} oninput={(e) => (sv.ropeScale = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-20 ml-auto" placeholder="inherit" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">RoPE freq base {@render hint("--rope-freq-base. NTK base frequency.")}</span>
                <input type="number" min="0" step="10000" value={vnum(sv.ropeFreqBase)} oninput={(e) => (sv.ropeFreqBase = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-24 ml-auto" placeholder="inherit" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">YaRN orig ctx {@render hint("--yarn-orig-ctx. Model's original training context.")}</span>
                <input type="number" min="0" step="1024" value={vnum(sv.yarnOrigCtx)} oninput={(e) => (sv.yarnOrigCtx = Number((e.currentTarget as HTMLInputElement).value))} use:wheelAdjust class="cfg-input w-24 ml-auto" placeholder="inherit" />
              </label>
              <label class="flex items-center gap-2">
                <span class="text-txtsecondary flex items-center gap-1">Tensor split {@render hint("-ts. Per-GPU proportion, e.g. 3,1. Empty inherits the model-wide value; none forces it off.")}</span>
                <input type="text" value={sv.tensorSplit ?? ""} oninput={(e) => (sv.tensorSplit = (e.currentTarget as HTMLInputElement).value)} class="cfg-input w-24 ml-auto" placeholder="inherit / none" />
              </label>
              <label class="flex items-center gap-2 col-span-2">
                <span class="text-txtsecondary flex items-center gap-1 shrink-0">Override tensor {@render hint("-ot. Manual tensor→buffer placement, e.g. exps=CPU. Empty inherits the model-wide value; none forces it off.")}</span>
                <input type="text" value={sv.overrideTensor ?? ""} oninput={(e) => (sv.overrideTensor = (e.currentTarget as HTMLInputElement).value)} class="cfg-input flex-1 ml-auto font-mono" placeholder="inherit / none" />
              </label>
              <label class="flex items-center gap-2 col-span-2">
                <span class="text-txtsecondary flex items-center gap-1 shrink-0">Chat template file {@render hint("--chat-template-file. Path to a .jinja chat template replacing the gguf's baked-in one. Empty inherits the model-wide value; none forces it off (the gguf's baked-in template).")}</span>
                <input type="text" value={sv.chatTemplateFile ?? ""} oninput={(e) => (sv.chatTemplateFile = (e.currentTarget as HTMLInputElement).value)} class="cfg-input flex-1 ml-auto font-mono" placeholder="inherit / none" spellcheck="false" />
                <button
                  type="button" use:tip={"Browse for a .jinja template"} aria-label="Browse for a chat template file"
                  class="shrink-0 p-1.5 rounded border border-transparent text-txtsecondary hover:text-primary hover:border-primary transition-colors"
                  onclick={() => browseFile("template", (p) => (sv.chatTemplateFile = p), sv.chatTemplateFile)}
                ><FolderOpen size={14} /></button>
                <button
                  type="button"
                  use:tip={"No template: run this variant on the gguf's baked-in one, ignoring the model-wide pin"}
                  aria-pressed={isNone(sv.chatTemplateFile)}
                  class="shrink-0 px-1.5 py-1 rounded border text-xs transition-colors {isNone(sv.chatTemplateFile) ? 'border-primary text-primary' : 'border-transparent text-txtsecondary hover:text-primary hover:border-primary'}"
                  onclick={() => (sv.chatTemplateFile = isNone(sv.chatTemplateFile) ? "" : NONE_SENTINEL)}
                >None</button>
              </label>
              <label class="flex items-center gap-2">
                <Toggle size="sm" checked={!!sv.directIo} onchange={(on) => (sv.directIo = on)} />
                <span class="text-txtsecondary flex items-center gap-1">Direct I/O {@render hint("-dio. Faster cold model load where supported.")}</span>
              </label>
              <label class="flex items-center gap-2">
                <Toggle size="sm" checked={!!sv.swaFull} onchange={(on) => (sv.swaFull = on)} />
                <span class="text-txtsecondary flex items-center gap-1">Full SWA cache {@render hint("--swa-full. Full sliding-window KV cache.")}</span>
              </label>
              <label class="flex items-center gap-2">
                <Toggle size="sm" checked={!!sv.noOpOffload} onchange={(on) => (sv.noOpOffload = on)} />
                <span class="text-txtsecondary flex items-center gap-1">No op-offload {@render hint("--no-op-offload. Keep host tensor ops on CPU.")}</span>
              </label>
              <label class="flex items-center gap-2">
                <Toggle size="sm" checked={!!sv.noRepack} onchange={(on) => (sv.noRepack = on)} />
                <span class="text-txtsecondary flex items-center gap-1">No repack {@render hint("--no-repack. Disable weight repacking at load.")}</span>
              </label>
            </div>
          </details>

          <!-- Launch arguments for this variant: the text overrides the model's,
               the composed command is read-only. -->
          <LaunchArgsPanes
            bind:customArgs={() => sv.customArgs ?? "", (v) => (sv.customArgs = v)}
            customArgsOff={false}
            layers={cmdLayers}
            inherited={customArgs}
            variant
          />
          <LaunchEnvPane bind:env={() => sv.env ?? "", (v) => (sv.env = v)} inherited={env} variant />
        {/if}
        {/if}
      {/if}
    </div>

    <div class="p-4 border-t border-card-border flex justify-between items-center">
      <button onclick={reset} class="btn btn--sm" disabled={saving || !config?.hasOverride}>Reset to default</button>
      <div class="flex gap-2">
        <button onclick={requestClose} class="btn btn--sm">Close</button>
        <button onclick={save} class="btn btn--sm btn--primary" disabled={saving || loading}>
          {saving ? "Saving…" : saved ? "Saved ✓" : "Save & reload"}
        </button>
      </div>
    </div>
  </div>

  <!-- Nested inside the <dialog> so it shares the top layer: a sibling overlay
       would paint UNDER the model editor no matter what z-index it carried. -->
  {#if promptDialogDir}
    <div class="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-6">
      <!-- bg-surface, not bg-card: there is no --color-card token, so bg-card
           resolves to nothing and the panel (and everything on it) shows the
           editor through the scrim. -->
      <div
        class="w-full max-w-2xl rounded-lg border border-card-border bg-surface text-txtmain shadow-xl p-4 flex flex-col gap-3"
      >
        <div class="flex items-center justify-between">
          <h3 class="text-sm font-semibold">
            System prompt: {promptDialogDir === "t2i" ? "txt2img" : "img2img"} enhancer
          </h3>
          <button
            type="button"
            class="text-txtsecondary hover:text-txtmain"
            aria-label="Close"
            onclick={() => (promptDialogDir = "")}><X size={16} /></button
          >
        </div>
        <p class="text-micro text-txtsecondary">
          Sent as the system message of the rewrite request, for this image model only. Empty falls
          back to the Settings row's prompt, and a rewriter with no prompt at all answers the
          instruction instead of rewriting it.
        </p>
        <textarea
          bind:value={promptDraft}
          spellcheck="false"
          rows="14"
          class="cfg-input font-mono text-xs resize-y bg-background"
          aria-label="Enhancer system prompt"
        ></textarea>
        <div class="flex justify-end gap-2">
          <button
            type="button"
            class="px-2.5 py-1 rounded text-xs text-txtsecondary hover:text-txtmain"
            onclick={() => (promptDraft = "")}>Clear</button
          >
          <button
            type="button"
            class="px-2.5 py-1 rounded text-xs text-txtsecondary hover:text-txtmain"
            onclick={() => (promptDialogDir = "")}>Cancel</button
          >
          <button
            type="button"
            class="px-2.5 py-1 rounded text-xs font-semibold bg-primary text-white"
            onclick={savePromptDialog}>Apply</button
          >
        </div>
      </div>
    </div>
  {/if}
</dialog>

<style>
  .cfg-input {
    padding: 4px 8px;
    border-radius: 4px;
    background: var(--color-background);
    border: 1px solid var(--color-card-border);
    color: var(--color-txtmain);
    font-size: 0.85rem;
  }
</style>
