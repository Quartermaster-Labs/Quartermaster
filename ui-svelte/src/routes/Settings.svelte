<script lang="ts">
  import { tip } from "../lib/tooltip";
  import { viewed } from "../lib/machineView";
  import { onMount } from "svelte";
  import { FolderOpen, Trash2, Star, Plus, Variable } from "lucide-svelte";
  import { envTextIssues } from "../lib/envText";
  import { getSettings, putSettings, putSlotCache, putBackends, putGuards, putAdvanced, resetAdvanced, pickFolder, pickBackend, resetSettings, getAutostart, putAutostart, fetchProcessSettings, putProcessSettings, listPromptEnhancers, savePromptEnhancers, listExtraModels, saveExtraModels, pickFileOfKind, models, type AppSettings, type BackendEntry, type AutostartStatus, type ProcessSettingsResponse, type ExtraModelInfo } from "../stores/api";
  import type { PromptEnhancerInfo } from "../lib/types";
  import { BACKEND_CLASSES, backendClass, backendClasses, backendServesClass, isStrataBackend, type BackendClassDef } from "../lib/backends";
  import ManagedBackends from "../components/ManagedBackends.svelte";
  import SoftwareUpdate from "../components/SoftwareUpdate.svelte";
  import QuitApp from "../components/QuitApp.svelte";
  import Select from "../components/Select.svelte";
  import Combobox, { type ComboOption } from "../components/Combobox.svelte";
  import Toggle from "../components/Toggle.svelte";
  import UIScaleControl from "../components/UIScaleControl.svelte";
  import SettingGroup from "../components/SettingGroup.svelte";
  import SettingRow from "../components/SettingRow.svelte";
  import { themeMode, type ThemeMode } from "../stores/theme";
  import { modelCategory } from "../lib/modelUtils";
  import { latestSys, vramTotals } from "../stores/perf";

  /** The tab to show; components/SettingsModal.svelte has the list. */
  let { cat }: { cat: string } = $props();

  /** One number: how it reads, and where it goes. */
  interface Num {
    label: string;
    help: string;
    foot?: string;
    min?: number;
    max?: number;
    step?: number;
    disabled?: boolean;
    get: () => number;
    set: (v: number) => void;
    blur?: () => void;
    /** One notch of the mouse wheel over the focused field. */
    wheel?: (d: 1 | -1) => void;
  }

  // Appearance is client-only (localStorage), so it works even when the server
  // was started without -generate and every other category is unavailable.
  const themeOptions = [
    { value: "system", label: "System", detail: "Follow the OS light/dark setting" },
    { value: "light", label: "Light", detail: "" },
    { value: "dark", label: "Dark", detail: "" },
  ];

  // --- Global settings (VRAM budget + idle eviction + slot KV) ---
  let settings = $state<AppSettings | null>(null);
  let settingsAvailable = $state(true); // false when server lacks -generate (501)
  let tVram = $state(0);
  let tHead = $state(0);
  let tRam = $state(0);
  let tTtl = $state(0); // idle-eviction seconds; 0 = never auto-unload
  let savingSettings = $state(false);
  let settingsErr = $state<string | null>(null);

  function syncSettingsForm(s: AppSettings): void {
    tVram = s.targetVramGB;
    tHead = s.vramOverheadGB;
    tRam = s.maxRamGB;
    tTtl = s.ttlSec;
    slotEnable = s.slotCache.enable;
    slotPath = s.slotCache.path;
    slotMinTokens = s.slotCache.minSaveTokens;
    slotMaxDiskGB = s.slotCache.maxDiskGB;
    slotMaxSessions = s.slotCache.maxSessions;
    slotMaxIdleDays = s.slotCache.maxIdleDays;
    slotPreamble = s.slotCache.preambleCaches;
    backends = editableBackends(s.backendList);
    syncAdvancedForm(s);
  }

  // --- Backend registry (llama-server / sd-server / tts-server / vllm / …) ---
  // A list of backends the loader can spawn, grouped by the model class each
  // serves (see lib/backends.ts — llama.cpp and vLLM are both "llm" engines).
  // Point a llama/sd/tts row at a Vulkan/ROCm build on AMD/Intel GPUs. The ★
  // entry of a class is the auto-pick; per-model overrides live in the model
  // config editor.
  let backends = $state<BackendEntry[]>([]);

  // What the editor edits = the registry minus the derived rows (one per
  // installed build of a managed component). Those exist so a model can pin a
  // build instead of taking the activated one; a save that echoed them back
  // would let this tab rewrite rows other models point at, so the server
  // re-attaches them and this list leaves them out.
  // Rows whose env box is expanded, by row id. A row that already carries env
  // opens expanded so the setting is never invisible.
  let envOpen = $state<Record<string, boolean>>({});

  function editableBackends(list: BackendEntry[]): BackendEntry[] {
    return list.filter((b) => !b.build).map((b) => ({ ...b }));
  }

  // Rows bucketed by class, in BACKEND_CLASSES order. Carries each row's index
  // in `backends` so the mutators stay index-based (ids are client-only).
  const backendGroups = $derived(
    BACKEND_CLASSES.map((cls) => ({
      cls,
      rows: backends.map((be, i) => ({ be, i })).filter(({ be }) => backendClass(be.kind) === cls.id),
    })),
  );
  let savingBackends = $state(false);
  let backendsErr = $state<string | null>(null);
  let backendsSaved = $state(false); // brief "Saved" flash after a successful write

  // ponytail: cheap id, only needs to be stable within this list. NOT
  // crypto.randomUUID: browsers expose it only in a secure context (https or
  // localhost), so a headless box reached over plain http on the LAN had it
  // undefined and the Add button threw (issue #93). getRandomValues has no such
  // gate.
  function newBackendId(): string {
    const b = crypto.getRandomValues(new Uint8Array(16));
    return Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
  }

  // Add an empty row to one class, seeded with that class's first engine. Not
  // saved until it has a path (saveBackendsNow drops pathless rows).
  function addBackend(cls: BackendClassDef): void {
    backends = [...backends, { id: newBackendId(), kind: cls.engines[0].kind, name: "", path: "", default: false }];
    backendsSaved = false;
  }

  // Mark row i the auto-pick for EVERY class it serves, clearing the flag on the
  // incumbent of each. One ★ per class is the invariant, and audio.cpp covers
  // two, so a group-equality test would leave the old Speech pick starred beside
  // it (the server mirrors this in setClassDefault).
  async function setDefaultBackend(i: number): Promise<void> {
    // Strata can't run what the ★ picks (a gguf); the server refuses it too.
    if (isStrataBackend(backends[i].kind)) return;
    const classes = backendClasses(backends[i].kind);
    backends = backends.map((b, j) =>
      classes.some((c) => backendServesClass(b.kind, c)) ? { ...b, default: j === i } : b,
    );
    await saveBackendsNow();
  }

  async function removeBackend(i: number): Promise<void> {
    backends = backends.filter((_, j) => j !== i);
    await saveBackendsNow();
  }

  // Persist the whole registry. Called on add/remove, native pick, and field
  // blur (autosave — no explicit Save button). No-ops if nothing changed.
  async function saveBackendsNow(): Promise<void> {
    if (!settings) return;
    // A pathless row can't be launched — the server drops it (UpsertSidecarBackendList).
    // Persist only complete rows; keep pathless ones as in-progress editor rows so
    // blurring the name field (before the path is typed) doesn't wipe the new row.
    const next = backends.filter((b) => b.path.trim()).map((b) => ({ ...b, name: b.name.trim(), path: b.path.trim() }));
    if (JSON.stringify(next) === JSON.stringify(editableBackends(settings.backendList))) return;
    savingBackends = true;
    backendsErr = null;
    backendsSaved = false;
    try {
      const inProgress = backends.filter((b) => !b.path.trim());
      await putBackends(next);
      await loadSettings();
      if (inProgress.length) backends = [...backends, ...inProgress];
      backendsSaved = true;
    } catch (e) {
      backendsErr = e instanceof Error ? e.message : String(e);
    } finally {
      savingBackends = false;
    }
  }

  // Open the host's native file dialog for one backend row, then autosave.
  async function browseBackend(i: number): Promise<void> {
    backendsErr = null;
    try {
      const picked = await pickBackend(backends[i].path);
      if (!picked) return; // cancelled / unsupported — keep the text field
      backends[i].path = picked;
      await saveBackendsNow();
    } catch (e) {
      backendsErr = e instanceof Error ? e.message : String(e);
    }
  }

  // --- Slot KV-cache persistence (global master switch + shared knobs) ---
  let slotEnable = $state(false);
  let slotPath = $state("");
  let slotMinTokens = $state(0); // 0 => server default (30000)
  let slotMaxDiskGB = $state(0); // 0 => server default (10)
  let slotMaxSessions = $state(0); // 0 => server default (20)
  let slotMaxIdleDays = $state(0); // 0 => server default (7)
  // Preamble caches: the shared system+tools seed, minted per agent without the
  // user asking. Separate switch because it is the half that appears unprompted
  // and is exempt from the LRU caps above. Default on (a fresh config has no key).
  let slotPreamble = $state(true);
  let savingSlot = $state(false);
  let slotErr = $state<string | null>(null);

  const slotDirty = $derived(
    !!settings &&
      (slotEnable !== settings.slotCache.enable ||
        slotPath !== settings.slotCache.path ||
        Number(slotMinTokens) !== settings.slotCache.minSaveTokens ||
        Number(slotMaxDiskGB) !== settings.slotCache.maxDiskGB ||
        Number(slotMaxSessions) !== settings.slotCache.maxSessions ||
        Number(slotMaxIdleDays) !== settings.slotCache.maxIdleDays ||
        slotPreamble !== settings.slotCache.preambleCaches),
  );

  async function browseSlotDir(): Promise<void> {
    try {
      const picked = await pickFolder(slotPath);
      if (picked) slotPath = picked;
    } catch (e) {
      slotErr = e instanceof Error ? e.message : String(e);
    }
  }

  let slotSaved = $state(false); // brief "Saved" flash after a successful write
  let slotFlashTimer: ReturnType<typeof setTimeout> | undefined;

  async function saveSlotCache(): Promise<void> {
    savingSlot = true;
    slotErr = null;
    try {
      await putSlotCache({
        enable: slotEnable,
        path: slotPath.trim(),
        minSaveTokens: Number(slotMinTokens) || 0,
        maxDiskGB: Number(slotMaxDiskGB) || 0,
        maxSessions: Number(slotMaxSessions) || 0,
        maxIdleDays: Number(slotMaxIdleDays) || 0,
        preambleCaches: slotPreamble,
      });
      await loadSettings();
      slotSaved = true;
      clearTimeout(slotFlashTimer);
      slotFlashTimer = setTimeout(() => (slotSaved = false), 2500);
    } catch (e) {
      slotErr = e instanceof Error ? e.message : String(e);
    } finally {
      savingSlot = false;
    }
  }

  // Autosave, same debounce as the memory knobs (each write regenerates + reloads).
  let slotAutosaveTimer: ReturnType<typeof setTimeout> | undefined;
  $effect(() => {
    if (!slotDirty || savingSlot) return;
    clearTimeout(slotAutosaveTimer);
    slotAutosaveTimer = setTimeout(saveSlotCache, 900);
    return () => clearTimeout(slotAutosaveTimer);
  });

  async function loadSettings(): Promise<void> {
    try {
      const s = await getSettings();
      settings = s;
      syncSettingsForm(s);
    } catch (e) {
      settingsAvailable = false; // 501 => server without -generate
      console.warn("settings unavailable", e);
    }
  }

  // Physical ceilings. 0 means "not known yet", which leaves the field uncapped
  // rather than clamping it to nothing.
  //
  // The VRAM ceiling is POOLED across every inference-eligible adapter and comes
  // from the server (settings.gpu), not from the perf poll. Reading it off a
  // single card is what made a 12 GB + 16 GB pair cap at 15: clampSettingsForm
  // pushed anything larger back down, so the pooled budget the sizer plans
  // splits against could not be entered at all (issue #4). $vramTotals is the
  // fallback for a server too old to send the block, and is itself pooled.
  const gpus = $derived(settings?.gpu?.devices ?? []);
  const gpuMaxGb = $derived(
    settings?.gpu && settings.gpu.totalGB > 0
      ? Math.floor(settings.gpu.totalGB)
      : $vramTotals
        ? Math.floor($vramTotals.totalMb / 1024)
        : 0,
  );
  const sysMaxGb = $derived($latestSys ? Math.floor($latestSys.mem_total_mb / 1024) : 0);

  // Which cards the budget is made of, when that is not simply the one card.
  const gpuNote = $derived.by(() => {
    const shared = (g: (typeof gpus)[number]) => (g.sharedTotalGB ?? 0).toFixed(0);
    if (gpus.length > 1)
      return `Pooled across ${gpus.length} GPUs: ${gpus.map((g) => `${g.name} ${g.totalGB.toFixed(0)} GB${g.integrated ? ` (${shared(g)} GB of it shared system memory)` : ""}`).join(", ")}. A model larger than one card is split over them.`;
    if (gpus[0]?.integrated) return `${gpus[0].name} is an integrated GPU: ${shared(gpus[0])} GB of this is system memory, which it competes for with Max RAM below.`;
    return "";
  });

  const settingsDirty = $derived(
    !!settings &&
      (tVram !== settings.targetVramGB ||
        tHead !== settings.vramOverheadGB ||
        tRam !== settings.maxRamGB ||
        Number(tTtl) !== settings.ttlSec),
  );

  const settingsOverCapacity = $derived(
    (gpuMaxGb > 0 && (tVram > gpuMaxGb || tHead > gpuMaxGb)) || (sysMaxGb > 0 && tRam > sysMaxGb),
  );

  function clampSettingsForm(): void {
    if (gpuMaxGb > 0) {
      if (tVram > gpuMaxGb) tVram = gpuMaxGb;
      if (tHead > gpuMaxGb) tHead = gpuMaxGb;
    }
    if (sysMaxGb > 0 && tRam > sysMaxGb) tRam = sysMaxGb;
    if (tTtl < 0) tTtl = 0;
  }

  let settingsSaved = $state(false); // brief "Saved" flash after a successful write
  let savedFlashTimer: ReturnType<typeof setTimeout> | undefined;

  async function saveSettings(): Promise<void> {
    clampSettingsForm();
    savingSettings = true;
    settingsErr = null;
    try {
      await putSettings({ targetVramGB: tVram, vramOverheadGB: tHead, maxRamGB: tRam, ttlSec: Number(tTtl) || 0 });
      await loadSettings();
      settingsSaved = true;
      clearTimeout(savedFlashTimer);
      savedFlashTimer = setTimeout(() => (settingsSaved = false), 2500);
    } catch (e) {
      settingsErr = e instanceof Error ? e.message : String(e);
    } finally {
      savingSettings = false;
    }
  }

  // Autosave: debounce edits to the memory/eviction fields, no Save button. The
  // write regenerates the config + hot-reloads, so it must not fire per keystroke.
  let autosaveTimer: ReturnType<typeof setTimeout> | undefined;
  $effect(() => {
    if (!settingsDirty || savingSettings) return;
    // touch the fields so the effect re-runs on each edit
    void tVram; void tHead; void tRam; void tTtl;
    clearTimeout(autosaveTimer);
    autosaveTimer = setTimeout(saveSettings, 900);
    return () => clearTimeout(autosaveTimer);
  });

  async function resetSettingsToDefault(): Promise<void> {
    savingSettings = true;
    settingsErr = null;
    try {
      await resetSettings();
      await loadSettings();
    } catch (e) {
      settingsErr = e instanceof Error ? e.message : String(e);
    } finally {
      savingSettings = false;
    }
  }

  // --- OOM guard + GPU usage -------------------------------------------------
  // Saved through their own endpoint: the server carries every other section's
  // settings forward, so this write can't revert the memory or advanced fields.
  let gEvict = $state(true);
  let gReserve = $state(0);
  let gGrace = $state(30);
  let gMinGpu = $state(0.5);
  let gMulti = $state(true);
  let gMultiGpu = $state(true);
  let savingGuards = $state(false);
  let guardsErr = $state<string | null>(null);
  let guardsSaved = $state(false);
  let guardsFlashTimer: ReturnType<typeof setTimeout> | undefined;

  const guardsDirty = $derived(
    !!settings &&
      (gEvict !== settings.guards.oomGuardEvict ||
        Number(gReserve) !== settings.guards.oomGuardReserveGB ||
        Number(gGrace) !== settings.guards.oomGuardGraceSec ||
        Number(gMinGpu) !== settings.guards.minGpuFraction ||
        gMulti !== settings.guards.multiResident ||
        gMultiGpu !== settings.guards.multiGpu),
  );

  async function saveGuards(): Promise<void> {
    // Clamp to what the endpoint accepts rather than letting a mid-typing "0"
    // bounce back as a 400 the user has to read to understand.
    if (Number(gGrace) < 1) gGrace = 1;
    if (Number(gMinGpu) > 1) gMinGpu = 1;
    if (Number(gReserve) < 0) gReserve = 0;
    savingGuards = true;
    guardsErr = null;
    try {
      await putGuards({
        oomGuardEvict: gEvict,
        oomGuardReserveGB: Number(gReserve) || 0,
        oomGuardGraceSec: Number(gGrace) || 1,
        minGpuFraction: Number(gMinGpu) || 0,
        multiResident: gMulti,
        multiGpu: gMultiGpu,
      });
      await loadSettings();
      guardsSaved = true;
      clearTimeout(guardsFlashTimer);
      guardsFlashTimer = setTimeout(() => (guardsSaved = false), 2500);
    } catch (e) {
      guardsErr = e instanceof Error ? e.message : String(e);
    } finally {
      savingGuards = false;
    }
  }

  let guardsAutosaveTimer: ReturnType<typeof setTimeout> | undefined;
  $effect(() => {
    if (!guardsDirty || savingGuards) return;
    void gEvict; void gReserve; void gGrace; void gMinGpu; void gMulti; void gMultiGpu;
    clearTimeout(guardsAutosaveTimer);
    guardsAutosaveTimer = setTimeout(saveGuards, 900);
    return () => clearTimeout(guardsAutosaveTimer);
  });

  // --- Advanced sizer knobs + fleet-wide model defaults ----------------------
  // ONE form object behind three UI cards (the Advanced disclosure here, KV quant
  // in the KV Cache tab, the LoRA folder in Backends) because they share one
  // endpoint: a save sends the whole advanced block. Editing in one card and
  // saving from another therefore flushes both, which is the intended behaviour -
  // it is a single settings object, not three.
  //
  // Unlike every other section, the sizer knobs do NOT autosave: a half-typed
  // context ladder that regenerates the config on a 900ms timer is exactly the
  // failure mode the warning above them is about. They get an explicit Apply.
  let advOpen = $state(false);
  // The hand-editable backend registry. Collapsed by default: it is the
  // low-level view of what the managed installs above already write for you.
  let backendRegOpen = $state(false);
  let aCompute = $state(1);
  let aVisionOverhead = $state(1);
  let aMinGpuVram = $state(3);
  let aSharedMem = $state("auto");
  let aPoolIntegrated = $state(false);
  let aVisionCtx = $state(8192);
  let aMoeCtx = $state(65536);
  let aMaxSlots = $state(16);
  let aDenseMin = $state(32768);
  let aLadder = $state(""); // comma-separated; parsed on save
  let aThreads = $state(0);
  let aHealth = $state(300);
  let aKv = $state("");
  let aLora = $state("");
  let savingAdv = $state(false);
  let advErr = $state<string | null>(null);
  let advSaved = $state(false);
  let advFlashTimer: ReturnType<typeof setTimeout> | undefined;

  const kvQuantOptions = [
    { value: "", label: "Auto", detail: "Per-model default chosen by the sizer" },
    { value: "f16", label: "f16", detail: "Full quality, largest KV" },
    { value: "bf16", label: "bf16", detail: "Same size as f16, wider range" },
    { value: "q8_0", label: "q8_0", detail: "Half the KV, near-lossless" },
    { value: "q5_1", label: "q5_1", detail: "" },
    { value: "q5_0", label: "q5_0", detail: "" },
    { value: "q4_1", label: "q4_1", detail: "" },
    { value: "q4_0", label: "q4_0", detail: "Smallest KV, visible quality loss" },
  ];

  function syncAdvancedForm(s: AppSettings): void {
    gEvict = s.guards.oomGuardEvict;
    gReserve = s.guards.oomGuardReserveGB;
    gGrace = s.guards.oomGuardGraceSec;
    gMinGpu = s.guards.minGpuFraction;
    gMulti = s.guards.multiResident;
    gMultiGpu = s.guards.multiGpu;
    aCompute = s.advanced.computeBufFactor;
    aVisionOverhead = s.advanced.visionOverheadGB;
    aVisionCtx = s.advanced.visionCtx;
    aMoeCtx = s.advanced.moeCtxTarget;
    aMaxSlots = s.advanced.maxParallelSlots;
    aDenseMin = s.advanced.denseMinCtx;
    aLadder = (s.advanced.denseCtxLadder ?? []).join(", ");
    aThreads = s.advanced.threads;
    aHealth = s.advanced.healthCheckTimeout;
    aKv = s.advanced.kvQuant;
    aLora = s.advanced.loraDir;
    aMinGpuVram = s.advanced.minGpuVramGB;
    aSharedMem = s.advanced.sharedMemory || "auto";
    aPoolIntegrated = s.advanced.poolIntegratedGpu;
  }

  // A blank/garbage entry is dropped rather than sent as 0 - the endpoint
  // rejects a non-positive ladder step, and a silent 400 on an unrelated save
  // would be baffling.
  const parsedLadder = $derived(
    aLadder
      .split(/[,\s]+/)
      .map((v) => Number(v))
      .filter((n) => Number.isFinite(n) && n > 0),
  );

  async function saveAdvanced(): Promise<void> {
    savingAdv = true;
    advErr = null;
    try {
      await putAdvanced({
        computeBufFactor: Number(aCompute) || 0,
        visionOverheadGB: Number(aVisionOverhead) || 0,
        visionCtx: Number(aVisionCtx) || 0,
        moeCtxTarget: Number(aMoeCtx) || 0,
        maxParallelSlots: Number(aMaxSlots) || 0,
        denseMinCtx: Number(aDenseMin) || 0,
        denseCtxLadder: parsedLadder,
        threads: Number(aThreads) || 0,
        healthCheckTimeout: Number(aHealth) || 0,
        kvQuant: aKv,
        loraDir: aLora.trim(),
        minGpuVramGB: Number(aMinGpuVram) || 0,
        sharedMemory: aSharedMem === "auto" ? "" : aSharedMem,
        poolIntegratedGpu: aPoolIntegrated,
      });
      await loadSettings();
      advSaved = true;
      clearTimeout(advFlashTimer);
      advFlashTimer = setTimeout(() => (advSaved = false), 2500);
    } catch (e) {
      advErr = e instanceof Error ? e.message : String(e);
    } finally {
      savingAdv = false;
    }
  }

  async function resetAdvancedToDefault(): Promise<void> {
    savingAdv = true;
    advErr = null;
    try {
      await resetAdvanced();
      await loadSettings(); // repopulates the form with the recomputed defaults
    } catch (e) {
      advErr = e instanceof Error ? e.message : String(e);
    } finally {
      savingAdv = false;
    }
  }

  const advNums = $derived.by((): Num[] => {
    const d = settings?.advancedDefaults;
    return [
      { label: "Compute buffer ×", help: "Scales the modeled GPU compute buffer (logits + activations) before it is charged against the VRAM budget. Raise it if models with very large vocabularies spill; lower it to reclaim budget on models that never do.", foot: `Default ${d?.computeBufFactor}`, step: 0.05, get: () => aCompute, set: (v) => (aCompute = v) },
      { label: "Vision overhead (GB)", help: "VRAM reserved for a vision model's CLIP/projector weights and image buffers, which are not part of the gguf the sizer measures.", foot: `Default ${d?.visionOverheadGB}`, step: 0.25, get: () => aVisionOverhead, set: (v) => (aVisionOverhead = v) },
      { label: "Min GPU VRAM (GB)", help: "Smallest adapter that counts as inference VRAM; a smaller GPU is ignored. An integrated GPU is the exception: its own memory is a slice of system RAM, so its shared pool is what counts (see Shared memory), and an APU with no other GPU keeps the whole budget instead of being dropped.", foot: `Default ${d?.minGpuVramGB}`, step: 0.5, get: () => aMinGpuVram, set: (v) => (aMinGpuVram = v) },
      { label: "Vision context", help: "Default context window (tokens) for the auto-generated vision variant of a model. Images eat context fast, but a large window here costs VRAM on every vision load.", foot: `Default ${d?.visionCtx}`, step: 1024, get: () => aVisionCtx, set: (v) => (aVisionCtx = v) },
      { label: "MoE context target", help: "Context window the sizer aims for on mixture-of-experts models before it starts trading context away for GPU layers.", foot: `Default ${d?.moeCtxTarget}`, step: 4096, get: () => aMoeCtx, set: (v) => (aMoeCtx = v) },
      { label: "Max parallel slots", help: "Upper bound on a model's Parallel slots (--parallel). A guard against typos, not a memory limit: the estimate charges every slot's KV, so the card decides how many fit. Raise it for a fleet of many short-context agents.", foot: `Default ${d?.maxParallelSlots}`, get: () => aMaxSlots, set: (v) => (aMaxSlots = v) },
      { label: "Dense min context", help: "Floor for dense models: the sizer will not walk the ladder below this, even if that means offloading more layers to the CPU.", foot: `Default ${d?.denseMinCtx}`, step: 4096, get: () => aDenseMin, set: (v) => (aDenseMin = v) },
      { label: "Threads", help: "CPU threads passed to every backend (-t). Leave at the default unless you are pinning cores; oversubscribing slows generation rather than speeding it up.", foot: `Default ${d?.threads}`, get: () => aThreads, set: (v) => (aThreads = v) },
      { label: "Health timeout (s)", help: "How long a backend has to come up and answer its health check before the load is declared failed. Raise it for very large models on slow disks: a load that is merely slow otherwise looks like a crash.", foot: `Default ${d?.healthCheckTimeout}`, step: 30, get: () => aHealth, set: (v) => (aHealth = v) },
    ];
  });

  async function browseLoraDir(): Promise<void> {
    const p = await pickFolder(aLora);
    if (p) {
      aLora = p;
      await saveAdvanced();
    }
  }

  // --- Start with the system (Windows Run key, shared across installs) ---
  let autostart = $state<AutostartStatus | null>(null);
  let autostartBusy = $state(false);
  let autostartErr = $state<string | null>(null);

  async function loadAutostart(): Promise<void> {
    try {
      autostart = await getAutostart();
    } catch (e) {
      console.warn("autostart unavailable", e);
    }
  }

  async function toggleAutostart(enabled: boolean, takeover = false): Promise<void> {
    autostartBusy = true;
    autostartErr = null;
    try {
      const st = await putAutostart(enabled, takeover);
      // A 409 returns the unchanged status (enabled by a foreign exe), which
      // the markup renders as the take-over prompt.
      autostart = st;
    } catch (e) {
      autostartErr = e instanceof Error ? e.message : String(e);
    } finally {
      autostartBusy = false;
    }
  }

  // --- Prompt enhancers (settings-wide prompt-rewrite models) ---
  // A normal chat model the image pipeline can call to rewrite a prompt before
  // rendering. Whole-table save rather than per-keystroke autosave: the server
  // drops rows with a blank model id and regenerates the config on every write.
  let enhancers = $state<PromptEnhancerInfo[]>([]);
  let enhancersOpen = $state(false);
  let savingEnhancers = $state(false);
  let enhancersErr = $state<string | null>(null);
  let enhancersSaved = $state(false);
  let enhancersFlashTimer: ReturnType<typeof setTimeout> | undefined;

  // Suggestions only. Any id is accepted, including one this install does not
  // serve: the id is simply what the rewrite request is made with, so a model
  // added later works without touching this table. Narrowed to chat models
  // because that is the only thing a rewrite request can be answered by, and
  // marked for vision, which is the one property that decides whether ticking
  // the box beside it will do anything.
  const enhancerIdOptions = $derived<ComboOption[]>(
    $models
      .filter((m) => modelCategory(m) === "llm" && !m.capabilities?.reranker)
      .map((m) => ({ value: m.id, detail: m.capabilities?.vision ? "vision" : undefined })),
  );

  // A ticked vision box on a model with no projector is the one mistake here
  // that looks like it worked: the request is accepted and the images are
  // dropped (or the chat template 500s), so the rewrite silently ignores the
  // picture it was supposed to read. An id this install does not serve says
  // nothing, since there is no projector to check for.
  function visionMismatch(e: PromptEnhancerInfo): boolean {
    if (!e.vision) return false;
    const id = e.model.trim().toLowerCase();
    const m = $models.find((x) => x.id.toLowerCase() === id);
    return !!m && m.capabilities?.vision !== true;
  }

  async function loadPromptEnhancers(): Promise<void> {
    try {
      enhancers = await listPromptEnhancers();
    } catch (e) {
      enhancersErr = e instanceof Error ? e.message : String(e);
    }
  }

  function addEnhancer(): void {
    enhancers = [...enhancers, { model: "", name: "", systemPrompt: "", vision: false }];
    enhancersOpen = true;
    enhancersSaved = false;
  }

  function removeEnhancer(i: number): void {
    enhancers = enhancers.filter((_, j) => j !== i);
    enhancersSaved = false;
  }

  async function saveEnhancers(): Promise<void> {
    if (savingEnhancers) return;
    savingEnhancers = true;
    enhancersErr = null;
    enhancersSaved = false;
    try {
      // Trim so stray whitespace cannot smuggle a row past the server's
      // blank-model drop.
      await savePromptEnhancers(enhancers.map((e) => ({ ...e, model: e.model.trim(), name: e.name.trim() })));
      await loadPromptEnhancers(); // reflect what the server kept
      enhancersSaved = true;
      clearTimeout(enhancersFlashTimer);
      enhancersFlashTimer = setTimeout(() => (enhancersSaved = false), 2500);
    } catch (e) {
      enhancersErr = e instanceof Error ? e.message : String(e);
    } finally {
      savingEnhancers = false;
    }
  }

  // --- Manual image models (hand-declared diffusion checkpoints) ---
  // Same shape as the enhancer table: one whole-table save, because each write
  // regenerates the config. Rows the generate file owns are read-only but can be
  // deleted: the save sends the table as shown, and a file row missing from it
  // is hidden via the sidecar (the generate file itself is never rewritten).
  let extraModels = $state<ExtraModelInfo[]>([]);
  let extraOpen = $state(false);
  let savingExtra = $state(false);
  let extraErr = $state<string | null>(null);
  let extraSaved = $state(false);
  let extraFlashTimer: ReturnType<typeof setTimeout> | undefined;

  type ExtraPathField = "modelPath" | "vaePath" | "llmPath" | "clipLPath" | "clipGPath" | "t5Path";
  const EXTRA_PATH_FIELDS: [ExtraPathField, string][] = [
    ["modelPath", "Model file"],
    ["vaePath", "VAE"],
    ["llmPath", "LLM encoder"],
    ["clipLPath", "CLIP-L"],
    ["clipGPath", "CLIP-G"],
    ["t5Path", "T5-XXL"],
  ];

  async function loadExtraModels(): Promise<void> {
    try {
      extraModels = await listExtraModels();
    } catch (e) {
      extraErr = e instanceof Error ? e.message : String(e);
    }
  }

  function addExtraModel(): void {
    extraModels = [
      ...extraModels,
      {
        name: "",
        modelPath: "",
        modelFlag: "--diffusion-model",
        vaePath: "",
        llmPath: "",
        clipLPath: "",
        clipGPath: "",
        t5Path: "",
        source: "ui",
      },
    ];
    extraOpen = true;
    extraSaved = false;
  }

  function removeExtraModel(i: number): void {
    extraModels = extraModels.filter((_, j) => j !== i);
    extraSaved = false;
  }

  async function saveExtra(): Promise<void> {
    if (savingExtra) return;
    savingExtra = true;
    extraErr = null;
    extraSaved = false;
    try {
      // Trim so stray whitespace cannot sneak past the server's path checks.
      const rows = extraModels.map((m) => ({
          ...m,
          name: m.name.trim(),
          modelPath: m.modelPath.trim(),
          vaePath: m.vaePath.trim(),
          llmPath: m.llmPath.trim(),
          clipLPath: m.clipLPath.trim(),
          clipGPath: m.clipGPath.trim(),
          t5Path: m.t5Path.trim(),
        }));
      await saveExtraModels(rows);
      await loadExtraModels(); // reflect what the server kept
      extraSaved = true;
      clearTimeout(extraFlashTimer);
      extraFlashTimer = setTimeout(() => (extraSaved = false), 2500);
    } catch (e) {
      extraErr = e instanceof Error ? e.message : String(e);
    } finally {
      savingExtra = false;
    }
  }

  async function browse(i: number, field: ExtraPathField): Promise<void> {
    try {
      const path = await pickFileOfKind("weights");
      if (path !== null) extraModels[i][field] = path;
    } catch (e) {
      extraErr = e instanceof Error ? e.message : String(e);
    }
  }

  // Friendly readout for the idle-eviction seconds field.
  const ttlHuman = $derived(
    Number(tTtl) <= 0 ? "never auto-unload" : Number(tTtl) % 60 === 0 ? `${Number(tTtl) / 60} min` : `${tTtl}s`,
  );

  // --- Process-level settings: ports, remote access, updates, HF token ------
  //
  // The odd section out. Every other block on this page regenerates the config
  // and hot-reloads; these are read by the process at startup, so a save is
  // only a save. `proc.running` is what the process actually bound, and the
  // per-field diff below is how the page says "restart to apply" about the
  // fields that need it, and stays quiet about the ones that don't.
  //
  // No autosave here either: half-typed ports are not a thing to persist, and
  // the value only takes effect on a deliberate restart anyway.
  let proc = $state<ProcessSettingsResponse | null>(null);
  let pListen = $state("");
  let pPlayground = $state("");
  let pAdminAllow = $state("");
  let pAdminHosts = $state("");
  let pAdminOpen = $state(false);
  let pWatch = $state(true);
  let pWatchInterval = $state(5);
  let pUpdate = $state(true);
  // The stored token is never returned, so the box starts blank and an empty
  // box means "leave it". Clearing is the explicit button.
  let pHfToken = $state("");
  let savingProc = $state(false);
  let procErr = $state("");
  let procSaved = $state(false);

  function syncProcForm(r: ProcessSettingsResponse) {
    proc = r;
    pListen = r.settings.listen;
    pPlayground = r.settings.playgroundListen;
    pAdminAllow = r.settings.adminAllow;
    pAdminHosts = r.settings.adminHosts;
    pAdminOpen = r.settings.adminOpen;
    pWatch = r.settings.watchModels;
    pWatchInterval = r.settings.watchModelsIntervalSec || r.running.watchModelsIntervalSec || 5;
    pUpdate = r.settings.updateCheck;
    pHfToken = "";
  }

  async function loadProcSettings() {
    try {
      syncProcForm(await fetchProcessSettings());
    } catch (e) {
      procErr = e instanceof Error ? e.message : String(e);
    }
  }

  // A blank field means "unset - use the built-in default", and the built-in
  // default is what the process is running, so an empty box must NOT read as a
  // pending change against a non-empty running value.
  function pendingAddr(saved: string, running: string): boolean {
    return saved.trim() !== "" && saved.trim() !== running;
  }

  // Which saved values are not yet in force. Only the socket/policy ones can
  // be pending: watch-models and the update poll are re-read on each cycle.
  const restartNeeded = $derived.by(() => {
    if (!proc) return [] as string[];
    const s = proc.settings, r = proc.running;
    const out: string[] = [];
    if (pendingAddr(s.listen, r.listen)) out.push("API address");
    if (pendingAddr(s.playgroundListen, r.playgroundListen)) out.push("Playground address");
    if (s.adminAllow.trim() !== r.adminAllow.trim()) out.push("Dashboard access list");
    if (s.adminHosts.trim() !== r.adminHosts.trim()) out.push("Dashboard names");
    if (s.adminOpen !== r.adminOpen) out.push("Open dashboard");
    if (s.watchModels !== r.watchModels) out.push("Watch models folder");
    if (s.watchModelsIntervalSec > 0 && s.watchModelsIntervalSec !== r.watchModelsIntervalSec)
      out.push("Scan interval");
    if (s.updateCheck !== r.updateCheck) out.push("Automatic updates");
    return out;
  });

  const procDirty = $derived(
    !!proc &&
      (pListen !== proc.settings.listen ||
        pPlayground !== proc.settings.playgroundListen ||
        pAdminAllow !== proc.settings.adminAllow ||
        pAdminHosts !== proc.settings.adminHosts ||
        pAdminOpen !== proc.settings.adminOpen ||
        pWatch !== proc.settings.watchModels ||
        pWatchInterval !== (proc.settings.watchModelsIntervalSec || proc.running.watchModelsIntervalSec) ||
        pUpdate !== proc.settings.updateCheck ||
        pHfToken.trim() !== ""),
  );

  async function saveProc(opts: { clearToken?: boolean } = {}) {
    if (savingProc) return;
    savingProc = true;
    procErr = "";
    procSaved = false;
    try {
      await putProcessSettings({
        listen: pListen.trim(),
        playgroundListen: pPlayground.trim(),
        adminAllow: pAdminAllow.trim(),
        adminHosts: pAdminHosts.trim(),
        adminOpen: pAdminOpen,
        watchModels: pWatch,
        watchModelsIntervalSec: Math.max(0, Math.round(pWatchInterval || 0)),
        updateCheck: pUpdate,
        hfToken: pHfToken.trim(),
        hfTokenClear: !!opts.clearToken,
        hfTokenSet: false,
      });
      // Re-read rather than patching locally: the restart banner is driven by
      // the server's saved-vs-running diff, and the token field by a flag the
      // client cannot compute.
      syncProcForm(await fetchProcessSettings());
      procSaved = true;
      setTimeout(() => (procSaved = false), 2000);
    } catch (e) {
      procErr = e instanceof Error ? e.message : String(e);
    } finally {
      savingProc = false;
    }
  }

  onMount(() => {
    loadSettings();
    loadAutostart();
    loadProcSettings();
    loadPromptEnhancers();
    loadExtraModels();
  });
</script>

{#snippet num(o: Num)}
  <SettingRow label={o.label} help={o.help} foot={o.foot} off={o.disabled}>
    <input
      type="number"
      class="cfg-input cfg-num tabular-nums"
      min={o.min ?? 0}
      max={o.max || undefined}
      step={o.step ?? 1}
      disabled={o.disabled}
      bind:value={o.get, o.set}
      onblur={o.blur}
      onwheel={(e) => {
        if (!o.wheel || document.activeElement !== e.currentTarget) return;
        e.preventDefault();
        o.wheel(e.deltaY < 0 ? 1 : -1);
      }}
    />
  </SettingRow>
{/snippet}

{#snippet warn(text: string)}<p class="cfg-warn">{text}</p>{/snippet}

<!-- What a table's Save does and how the last one went. -->
{#snippet saveBar(run: () => void, busy: boolean, done: boolean, error: string | null)}
  <div class="mt-3 flex items-center gap-3">
    <button class="btn btn--sm" disabled={busy} onclick={run}>Save</button>
    <span class="text-label {error ? 'text-error' : 'text-txtsecondary'}">{error || (busy ? "Saving…" : done ? "Saved" : "Saves the whole table and reloads the config.")}</span>
  </div>
{/snippet}

{#snippet foldHead(title: string, help: string, count: number, add?: () => void)}
  <summary class="cfg-fold min-h-10">
    <span class="font-semibold text-txtmain" use:tip={{ title, text: help }}>{title}</span>
    <span class="text-label tabular-nums">{count}</span>
    {#if add}
      <button
        type="button"
        class="btn btn--sm ml-auto inline-flex shrink-0 items-center gap-1"
        onclick={(e) => {
          e.preventDefault(); // not the fold's press
          add();
        }}><Plus size={13} /> Add</button
      >
    {/if}
  </summary>
{/snippet}

<div class="cfg">
  {#if cat === "appearance"}
    <!-- Kept in this browser, so it works with or without -generate. -->
    <div class="max-w-[30rem]">
      <SettingRow label="Theme" help="Light, dark, or whatever the operating system is set to. Kept in this browser or app window only." as="div">
        <Select value={$themeMode} onchange={(v) => themeMode.set(v as ThemeMode)} options={themeOptions} ariaLabel="Theme" />
      </SettingRow>
      <SettingRow label="Interface size" help="Scales the whole interface. Ctrl+Plus, Ctrl+Minus and Ctrl+0 do the same anywhere. Kept in this browser or app window only." as="div">
        <UIScaleControl />
      </SettingRow>
    </div>
  {:else if !settingsAvailable}
    <p class="cfg-note">Settings editing requires the server to run with <span class="font-mono text-txtmain">-generate</span>.</p>
  {:else if cat === "general"}
    <div class="cfg-cols">
      <SettingGroup
        title="Memory budget"
        help={"What models are sized against when they load. Changes save by themselves, regenerate the config and apply on each model's next load." +
          (settings?.autoVram ? "\n\nauto-vram: the free VRAM is measured at startup. Saving a target turns that off." : "")}
        note={[settings?.overridden ? "custom" : "", settings?.autoVram ? "auto-vram" : ""].filter(Boolean).join(", ")}
        saving={savingSettings}
        saved={settingsSaved}
        error={settingsErr}
      >
        {#snippet action()}
          {#if settings?.overridden}
            <button class="btn btn--sm" onclick={resetSettingsToDefault} disabled={savingSettings} use:tip={"Revert to the generate file's values"}>Reset</button>
          {/if}
        {/snippet}
        {@render num({
          label: "Target VRAM (GB)",
          help: "Total GPU memory the loader may fill. The sizer chooses GPU layers / CPU-MoE offload so the model + KV cache fit under this. Higher = more on GPU = faster, until you risk OOM." + (gpuNote ? "\n\n" + gpuNote : ""),
          foot: `Default ${settings?.defaults.targetVramGB}${gpuMaxGb ? `, max ${gpuMaxGb}` : ""}`,
          min: 1, max: gpuMaxGb, step: 0.5, get: () => tVram, set: (v) => (tVram = v), blur: clampSettingsForm,
          wheel: (d) => { tVram = Math.max(1, Math.round((tVram + d * 0.5) * 100) / 100); clampSettingsForm(); },
        })}
        {@render num({
          label: "Headroom (GB)",
          help: "Safety margin subtracted from Target VRAM before any model is sized. It pads Quartermaster's own estimate of what a model costs, covering CUDA context, compute buffers and allocator fragmentation. Charged always, even on an idle card, and baked into the config at generate time. Not the same as the OOM guard's Reserve, which is about other apps and is only charged while one is actually growing. Raise this if you hit OOM right after a load.",
          foot: `Default ${settings?.defaults.vramOverheadGB}`,
          max: gpuMaxGb, step: 0.25, get: () => tHead, set: (v) => (tHead = v), blur: clampSettingsForm,
          wheel: (d) => { tHead = Math.max(0, Math.round((tHead + d * 0.25) * 100) / 100); clampSettingsForm(); },
        })}
        {@render num({
          label: "Max RAM (GB)",
          help: "Ceiling on system RAM for CPU-offloaded MoE experts and any KV kept in RAM. A model whose plan needs more than this gets sized down (fewer experts offloaded).",
          foot: `Default ${settings?.defaults.maxRamGB}${sysMaxGb ? `, max ${sysMaxGb}` : ""}`,
          min: 1, max: sysMaxGb, get: () => tRam, set: (v) => (tRam = v), blur: clampSettingsForm,
          wheel: (d) => { tRam = Math.max(1, tRam + d); clampSettingsForm(); },
        })}
        {@render num({
          label: "Idle unload (s)",
          help: "Every model's ttl: one with no requests for this many seconds is unloaded to free VRAM. 0 = never.",
          foot: `Now ${ttlHuman}. Default ${settings?.defaults.ttlSec}`,
          step: 30, get: () => tTtl, set: (v) => (tTtl = v), blur: clampSettingsForm,
          wheel: (d) => { tTtl = Math.max(0, Number(tTtl) + d * 30); },
        })}
        {#if settingsOverCapacity}{@render warn("More than this machine has: it is lowered on save.")}{/if}
      </SettingGroup>

      <!-- Whether a model may load at all, and whether two may share the card. -->
      <SettingGroup title="GPU usage">
        {@render num({
          label: "Minimum GPU share",
          help: "The least of a model's layers that must end up on the GPU for the load to go ahead. At 0.5, a model that could only get 40% of itself onto the card, because something else took the VRAM, is refused rather than launched at a crawl over PCIe. Lower it to allow heavier CPU offload, or set 0 to always launch whatever fits.",
          foot: "0 to 1. Default 0.5",
          max: 1, step: 0.05, get: () => gMinGpu, set: (v) => (gMinGpu = v),
        })}
        <SettingRow label="Split models across GPUs" help="Pools every eligible GPU into one VRAM budget and splits a model over them, sized so no single card goes over. Off, every model stays on one card. An integrated GPU counts only if Pool integrated GPU (Advanced) is on." flag="-sm layer --tensor-split">
          <Toggle size="sm" checked={gMultiGpu} onchange={(v: boolean) => (gMultiGpu = v)} />
        </SettingRow>
        <SettingRow label="Several models at once" help="Lets more than one model stay in GPU memory, each sized against the VRAM actually left. Off, one model at a time is sized as if it had the whole card: simpler and safer, at the cost of a full unload and reload on every swap.">
          <Toggle size="sm" checked={gMulti} onchange={(v: boolean) => (gMulti = v)} />
        </SettingRow>
      </SettingGroup>

      <!-- After a model is loaded and something else starts eating the same VRAM. -->
      <SettingGroup title="OOM guard" help="What happens when a game, a browser or another app grows into the VRAM that loaded models need." note={settings?.guardsOverridden ? "custom" : ""} saving={savingGuards} saved={guardsSaved} error={guardsErr}>
        <!-- Never greyed out by the toggle below: that one only stops the watchdog,
             the reserve is charged on every load either way (vramguard.go). -->
        {@render num({
          label: "Reserve (GB)",
          help: "VRAM left free for other apps that are still growing, and charged only while one actually is: the live ceiling is the budget minus foreign usage above its idle baseline minus this. On a quiet machine it costs nothing. The case it exists for is a game that has just claimed 8 GB and is not done allocating: a model loaded into the exact leftovers puts the next allocation, from either side, into shared memory. 0 = load into the raw leftovers.",
          foot: "Default 1",
          step: 0.25, get: () => gReserve, set: (v) => (gReserve = v),
        })}
        <SettingRow label="Unload idle models when VRAM runs out" help="A watchdog for models that are already loaded. When something outside Quartermaster grows into the VRAM they need and stays there past the grace period, idle models are unloaded, newest first, until the set fits again. A model serving a request is never touched. Off keeps everything loaded and lets the driver decide, which usually means a crash or a fallback to shared system memory. It does not affect the reserve above.">
          <Toggle size="sm" checked={gEvict} onchange={(v: boolean) => (gEvict = v)} />
        </SettingRow>
        {@render num({
          label: "Grace (s)",
          help: "How long the loaded models must stay over the live ceiling before anything is unloaded. A shader compile or a video decode spikes VRAM for a second or two, and a short grace would evict a model because of it.",
          foot: "At least 1. Default 30",
          min: 1, step: 5, disabled: !gEvict, get: () => gGrace, set: (v) => (gGrace = v),
        })}
      </SettingGroup>
    </div>

    <!-- The sizer's constants: folded away, warned about, and saved only on Apply
         (see the script). -->
    <details bind:open={advOpen}>
      <summary class="cfg-fold min-h-10"><span class="font-semibold text-txtmain">Advanced</span>{#if settings?.advancedOverridden}<span class="text-label">custom</span>{/if}</summary>
      {@render warn("The sizer's own constants. A wrong value mis-sizes every model, silently: failed loads or out-of-memory crashes long after the change. Restore defaults brings them back.")}
      <div class="cfg-cols pt-1">
        {#each advNums as a (a.label)}{@render num(a)}{/each}
        <SettingRow as="div" label="Shared memory" help="How much of the system memory a GPU can address (AMD GTT, the aperture a card maps host RAM into) counts toward the VRAM budget. Auto counts it only for an integrated GPU, whose real usable pool is exactly that: a discrete card's aperture is far slower than its own memory. On and off override the guess." foot={`Default ${settings?.advancedDefaults.sharedMemory || "auto"}`}>
          <Select bind:value={aSharedMem} ariaLabel="Shared memory" options={["auto", "on", "off"].map((v) => ({ value: v, label: v }))} class="!flex-none w-[5.25rem]" />
        </SettingRow>
        <SettingRow label="Pool integrated GPU" help="Let an integrated GPU be a split target beside a real card. Layers on an iGPU are slower than the RAM-bound ones they replace, so splitting across one costs more than it buys. An APU with no other GPU is used either way." flag="-sm layer --tensor-split" foot="Default off">
          <Toggle size="sm" checked={aPoolIntegrated} onchange={(v: boolean) => (aPoolIntegrated = v)} />
        </SettingRow>
        <SettingRow wide label="Dense context ladder" help="Context ceiling for a dense model, largest first: the top rung caps how far the sizer may grow the window, and within that cap it takes the largest context whose KV cache fits the budget (rounded to 4096). Keep the top rung at or above the trained window of your largest-context model, or that model will be pinned below it. Comma-separated; anything that is not a positive number is dropped." foot={`Default ${(settings?.advancedDefaults.denseCtxLadder ?? []).join(", ")}`}>
          <input type="text" class="cfg-input min-w-0 flex-1 font-mono" spellcheck="false" bind:value={aLadder} />
        </SettingRow>
      </div>
      <div class="mt-2 flex flex-wrap items-center gap-2">
        <button class="btn btn--sm btn--primary" onclick={saveAdvanced} disabled={savingAdv}>Apply</button>
        <button class="btn btn--sm" onclick={resetAdvancedToDefault} disabled={savingAdv || !settings?.advancedOverridden} use:tip={"Every setting in this section back to its computed default. The memory and guard settings stay."}>Restore defaults</button>
        <span class="text-label {advErr ? 'text-error' : 'text-txtsecondary'}">{advErr || (savingAdv ? "Saving…" : advSaved ? "Saved" : "")}</span>
      </div>
    </details>
  {:else if cat === "kvcache"}
    <div class="max-w-[34rem]">
      <!-- For every model. Saved with the advanced block (see the script). -->
      <SettingGroup title="KV cache" saving={savingAdv} saved={advSaved} error={advErr}>
        <SettingRow as="div" label="KV cache type" flag="-ctk -ctv" help="The precision every model's KV cache is stored at. Auto lets the sizer pick per model. Quantising the cache roughly halves (q8_0) or quarters (q4_0) the VRAM a context window costs, which buys a longer window at some quality cost: q8_0 is close to lossless, q4_0 is visibly not. A model's own setting wins over this. Applies on each model's next load.">
          <Select
            value={aKv}
            options={kvQuantOptions}
            ariaLabel="KV cache type"
            onchange={(v: string) => {
              aKv = v;
              void saveAdvanced();
            }}
          />
        </SettingRow>
      </SettingGroup>
      <div class="h-4"></div>
      <SettingGroup
        title="Slot cache"
        help={'Writes a long conversation\'s KV cache to disk so it survives being evicted from its slot, and is restored instead of reprocessed. Each model opts in with "Slot cache on disk" on its Parameters page.\n\nExperimental: exact save and restore works on standard transformers and on hybrid or recurrent models. Those cannot be seeded from part of a prompt, since a recurrent state can be continued but never rewound, so preambles are skipped for them.'}
        note="experimental"
        saving={savingSlot}
        saved={slotSaved}
        error={slotErr}
      >
        <SettingRow label="Allow slot cache on disk" help="On, each model decides for itself on its Parameters page. Off, no model saves or restores anything, whatever its own setting says.">
          <Toggle size="sm" bind:checked={slotEnable} />
        </SettingRow>
        <SettingRow wide label="Directory" flag="--slot-save-path" help="Folder for the .bin KV snapshots." foot="Default: a .cache folder next to Quartermaster" off={!slotEnable}>
          <input type="text" class="cfg-input min-w-0 flex-1 font-mono" bind:value={slotPath} placeholder=".cache next to Quartermaster" disabled={!slotEnable} />
          <button type="button" class="icon-btn" onclick={browseSlotDir} disabled={!slotEnable} aria-label="Choose a folder" use:tip={"Choose a folder"}><FolderOpen size={15} /></button>
        </SettingRow>
        {@render num({ label: "Min context to save (tokens)", help: "Only conversations whose live KV is at least this many tokens are saved. Short chats are not worth the disk write.", foot: "Default 30000", step: 1000, disabled: !slotEnable, get: () => slotMinTokens, set: (v) => (slotMinTokens = v) })}
        {@render num({ label: "Max disk size (GB)", help: "Total budget for saved snapshots. The oldest are deleted (LRU) once this or the session cap is exceeded.", foot: "Default 10", disabled: !slotEnable, get: () => slotMaxDiskGB, set: (v) => (slotMaxDiskGB = v) })}
        {@render num({ label: "Max sessions", help: "Cap on the number of saved conversations. The oldest are deleted (LRU) past this.", foot: "Default 20", disabled: !slotEnable, get: () => slotMaxSessions, set: (v) => (slotMaxSessions = v) })}
        {@render num({ label: "Delete unused after (days)", help: "Snapshots not restored or saved for this many days are deleted. 0 = 7.", foot: "Default 7", disabled: !slotEnable, get: () => slotMaxIdleDays, set: (v) => (slotMaxIdleDays = v) })}
        <SettingRow label="Preamble caches" off={!slotEnable} help={"One shared KV of the system prompt and tools per agent (not per chat), prefilled once and reused as the start of every cold load that sends the same preamble. Made unprompted on an agent's first request, hundreds of MB each, and not counted against the disk and session caps above (only the newest 3 per model are kept), which is why it switches off separately.\n\nOff, no model makes or restores one. A single model can also be excluded on its Parameters page. Saved conversations are unaffected either way."}>
          <Toggle size="sm" bind:checked={slotPreamble} disabled={!slotEnable} />
        </SettingRow>
      </SettingGroup>
    </div>
  {:else if cat === "system"}
    <div class="cfg-cols">
      <SoftwareUpdate />
      <SettingGroup title="This computer" error={autostartErr}>
        {#if autostart?.supported}
          <SettingRow label="Start with system" help="Start in the tray when you sign in to Windows. All Quartermaster installs on this machine share one startup entry, so only one can start with the system: if another install owns it, take it over from here.">
            <Toggle size="sm" disabled={autostartBusy} checked={autostart.enabled && autostart.ownedByUs} onchange={(on) => toggleAutostart(on)} />
          </SettingRow>
          {#if autostart.enabled && !autostart.ownedByUs}
            <div class="cfg-warn">
              <div class="flex items-center justify-between gap-2">
                Another install starts instead
                <button class="btn btn--sm" disabled={autostartBusy} onclick={() => toggleAutostart(true, true)}>{autostartBusy ? "Working…" : "Take over"}</button>
              </div>
              <p class="mt-1 truncate font-mono text-label text-txtsecondary" use:tip={autostart.ownerExe}>{autostart.ownerExe}</p>
            </div>
          {/if}
        {:else}
          <p class="cfg-note">Starting with the system is a Windows-only option.</p>
        {/if}
        {#if !viewed}<QuitApp />{/if}
      </SettingGroup>
    </div>

    <!-- What a packaged install has no command line to pass. Kept beside the config,
         read at the next start. -->
    <div class="cfg-cols">
      <SettingGroup title="Network" help={'host:port, where an empty host (":1250") or 0.0.0.0 means every interface and 127.0.0.1 this machine only. Blank uses the built-in default. Bound once at launch, so a change applies after a restart.'}>
        <SettingRow wide label="API address" flag="-listen" help="The main listener: the OpenAI-compatible API, the dashboard and this settings page." foot={`Running: ${proc?.running.listen || "-"}`}>
          <input type="text" class="cfg-input min-w-0 flex-1 font-mono" spellcheck="false" placeholder={proc?.running.listen || "0.0.0.0:1250"} bind:value={pListen} />
        </SettingRow>
        <SettingRow wide label="Playground address" flag="-playground-port" help="The extra listener for the playground, which has its own login and chat history. Blank uses the default: 0.0.0.0:8081 on a packaged install, none on a dev build." foot={`Running: ${proc?.running.playgroundListen || "off"}`}>
          <input type="text" class="cfg-input min-w-0 flex-1 font-mono" spellcheck="false" placeholder="0.0.0.0:8081" bind:value={pPlayground} />
        </SettingRow>
        <SettingRow wide label="Dashboard hosts" help="When the API listens beyond this machine, the dashboard and admin endpoints stay restricted to localhost; the inference API is unaffected. List extra IPs or CIDR ranges to let them in too, comma-separated. A tailnet is the usual case: 100.64.0.0/10. Empty means this machine only.">
          <input type="text" class="cfg-input min-w-0 flex-1 font-mono" spellcheck="false" placeholder="this machine only" bind:value={pAdminAllow} />
        </SettingRow>
        <SettingRow wide label="Dashboard names" flag="-admin-host" help="Only for a reverse proxy on this machine that serves the dashboard under your own domain: list that name here, for example qm.example.com. localhost, IP addresses, .local names and Tailscale names always work.">
          <input type="text" class="cfg-input min-w-0 flex-1 font-mono" spellcheck="false" placeholder="none" bind:value={pAdminHosts} />
        </SettingRow>
        <SettingRow label="Dashboard for every host" help="The dashboard has no password. This hands config editing, the model browser and the API keys page to anyone who can reach the port. Prefer the list of hosts above.">
          <Toggle size="sm" checked={pAdminOpen} onchange={(v: boolean) => (pAdminOpen = v)} />
        </SettingRow>
        {#if pAdminOpen}{@render warn("The dashboard has no password: anyone who can reach the API address can change everything in it.")}{/if}
      </SettingGroup>

      <SettingGroup title="Models folder">
        <SettingRow label="Watch for changes" help="Re-scan for added or removed GGUFs and reload the catalog automatically. Turn it off if the models live on a slow or sleeping drive that a poll keeps waking.">
          <Toggle size="sm" checked={pWatch} onchange={(v: boolean) => (pWatch = v)} />
        </SettingRow>
        {@render num({ label: "Scan interval (s)", foot: "Default 5", help: "How often the models folder is looked at.", min: 1, disabled: !pWatch, get: () => pWatchInterval, set: (v) => (pWatchInterval = v) })}
      </SettingGroup>

      <SettingGroup title="Online">
        <SettingRow label="Check for new versions" help="Looks at the Quartermaster releases page on GitHub now and then, so an upgrade of the app itself can be offered. Installing one is always your click. Nothing to do with your models, and never active in a dev build.">
          <Toggle size="sm" checked={pUpdate} onchange={(v: boolean) => (pUpdate = v)} />
        </SettingRow>
        <SettingRow wide label="Hugging Face token" flag="HF_TOKEN" help="From huggingface.co/settings/tokens, read access is enough. The model browser searches and downloads with it, which gets you gated repositories (Llama, Gemma and friends) and a much higher rate limit. Kept in the overrides file next to your config and never shown again after saving. Applies from the next restart.">
          <input type="password" class="cfg-input min-w-0 flex-1 font-mono" spellcheck="false" autocomplete="off" placeholder={proc?.settings.hfTokenSet ? "stored, type to replace" : "hf_…"} bind:value={pHfToken} />
          {#if proc?.settings.hfTokenSet}
            <button class="btn btn--sm btn--danger-hover" disabled={savingProc} onclick={() => saveProc({ clearToken: true })}>Clear</button>
          {/if}
        </SettingRow>
        {#if proc?.envToken}{@render warn("HF_TOKEN is set in this process's environment and always wins: a token saved here is ignored until that is unset.")}{/if}
      </SettingGroup>
    </div>

    {#if restartNeeded.length > 0}{@render warn(`Saved, but not in force yet: ${restartNeeded.join(", ")}. Restart Quartermaster to apply.`)}{/if}
    {#if procDirty || savingProc || procSaved || procErr}
      <!-- For the three groups above; stays in view while there is something to save. -->
      <div class="sticky -bottom-6 -mx-2 mt-1 flex items-center gap-3 bg-surface px-2 pb-6 pt-3">
        <button class="btn btn--sm btn--primary" disabled={savingProc || !procDirty} onclick={() => saveProc()}>{savingProc ? "Saving…" : "Save"}</button>
        <span class="min-w-0 text-label {procErr ? 'text-error' : 'text-txtsecondary'}">{procErr || (procSaved ? "Saved" : procDirty ? "Network, models folder and online settings have unsaved changes" : "")}</span>
      </div>
    {/if}
  {:else}
    <!-- Managed installs first, then the registry they write into. -->
    <ManagedBackends onchanged={loadSettings} />

    <details bind:open={backendRegOpen}>
      {@render foldHead(
        "Registered binaries",
        "Every inference server binary Quartermaster can spawn, grouped by the kind of model it serves: the installs above plus any path you enter by hand. On AMD or Intel GPUs point a row at a Vulkan (or ROCm/HIP) build, since a CUDA build silently falls back to CPU. The starred entry of a group is the auto-pick; a model can be pinned to any other entry of its group on its Parameters page.",
        backends.length,
      )}
      <p class="cfg-note">Saved as you go. An empty group uses the built-in default (llama-server on PATH, sd and tts beside it).</p>
      <div class="flex flex-col gap-4 pb-4">
        {#each backendGroups as g (g.cls.id)}
          <section>
            <div class="flex min-h-9 items-center gap-2">
              <h4 class="text-sm font-medium" use:tip={g.cls.blurb}>{g.cls.label}</h4>
              <button type="button" class="btn btn--sm ml-auto inline-flex shrink-0 items-center gap-1" onclick={() => addBackend(g.cls)}><Plus size={13} /> Add</button>
            </div>
            {#each g.rows as { be, i } (be.id)}
              {@const showEnv = envOpen[be.id] ?? !!be.env?.trim()}
              {@const envIssues = envTextIssues(be.env)}
              <div class="flex items-center gap-1.5 py-1 narrow:flex-wrap">
                {#if isStrataBackend(be.kind)}
                  <span class="icon-btn opacity-40" use:tip={"Never the default: Strata serves only its own installed models (strata-<name>), never a gguf"}><Star size={14} fill="none" /></span>
                {:else}
                  <button
                    type="button"
                    class="icon-btn shrink-0"
                    use:tip={be.default ? `Default ${g.cls.label.toLowerCase()} backend` : "Make the default for this group"}
                    aria-label="Default for this group"
                    aria-pressed={be.default}
                    onclick={() => setDefaultBackend(i)}><Star size={14} fill={be.default ? "currentColor" : "none"} /></button
                  >
                {/if}
                {#if g.cls.engines.length > 1}
                  <span class="cfg-row !min-h-0 w-28 shrink-0"
                    ><Select
                      bind:value={be.kind}
                      onchange={saveBackendsNow}
                      options={g.cls.engines.map((e) => ({ value: e.kind, label: e.label, detail: e.hint }))}
                      tooltip="Engine: decides which arguments are generated"
                      ariaLabel="Engine"
                      class="!flex-1"
                    /></span
                  >
                {:else}
                  <span class="w-28 shrink-0 truncate px-2 text-label text-txtsecondary" use:tip={g.cls.engines[0]?.hint ?? ""}>{g.cls.engines[0]?.label ?? be.kind}</span>
                {/if}
                <input type="text" class="cfg-input w-32 shrink-0 narrow:min-w-0 narrow:flex-1" bind:value={be.name} placeholder="label" aria-label="Label" onblur={saveBackendsNow} />
                <input
                  type="text"
                  class="cfg-input min-w-0 flex-1 font-mono narrow:order-last narrow:ml-10 narrow:basis-[calc(100%-2.5rem)] {be.managed ? 'opacity-60' : ''}"
                  bind:value={be.path}
                  placeholder="path to executable"
                  aria-label="Path"
                  onblur={saveBackendsNow}
                  readonly={be.managed}
                  use:tip={be.managed ? `${be.path}\nInstalled build ${be.version} (${be.variant}): change it above` : be.path}
                />
                {#if !be.managed}
                  <button type="button" class="icon-btn shrink-0" use:tip={"Browse"} aria-label="Browse for executable" onclick={() => browseBackend(i)}><FolderOpen size={15} /></button>
                {/if}
                <button
                  type="button"
                  class="icon-btn shrink-0 {be.env?.trim() ? '!text-primary' : ''}"
                  use:tip={"Environment variables for every model launched with this backend"}
                  aria-label="Environment variables"
                  aria-expanded={showEnv}
                  onclick={() => (envOpen[be.id] = !showEnv)}><Variable size={15} /></button
                >
                <button type="button" class="icon-btn shrink-0 hover:!text-error" use:tip={"Remove backend"} aria-label="Remove backend" onclick={() => removeBackend(i)}><Trash2 size={15} /></button>
              </div>
              {#if showEnv}
                <div class="pb-2 pl-10">
                  <textarea
                    bind:value={be.env}
                    onblur={saveBackendsNow}
                    rows="3"
                    spellcheck="false"
                    aria-label="Environment variables"
                    placeholder={"NAME=VALUE per line, set on every model launched with this backend\ne.g. GGML_CUDA_ZC=3"}
                    class="cfg-input w-full resize-y !py-1.5 font-mono {envIssues.length ? '!border-error' : ''}"
                  ></textarea>
                  {#each envIssues as issue}<p class="text-label text-error">{issue}</p>{/each}
                  <p class="text-label text-txtsecondary">A model's own variables win over these on a shared name.</p>
                </div>
              {/if}
            {:else}
              <p class="text-label text-txtsecondary">None registered.</p>
            {/each}
          </section>
        {/each}
        <p class="text-label {backendsErr ? 'text-error' : 'text-txtsecondary'}">{backendsErr || (savingBackends ? "Saving…" : backendsSaved ? "Saved. New paths apply on each model's next load." : "")}</p>
      </div>
    </details>

    <!-- One Save for the whole table, because each write regenerates the config. -->
    <details bind:open={enhancersOpen}>
      {@render foldHead(
        "Prompt enhancers",
        "A prompt enhancer is a chat model that rewrites an image prompt into a more precise one before rendering. Set it up once here, then pick it per image model on that model's Parameters page. The playground shows an Enhance button for models that have one.",
        enhancers.length,
        addEnhancer,
      )}
      <p class="cfg-note max-w-[42rem]">
        A row without a model id is dropped on save. A vision enhancer needs no projector of its own: naming the model is enough. Its <span class="font-mono">-vision</span> id is the same pair with the projector
        held in VRAM, which encodes faster but costs the VRAM.
      </p>
      {#each enhancers as e, i (i)}
        <section class="mt-2 flex flex-col gap-2 rounded-2xl bg-field p-3">
          <div class="flex flex-wrap items-center gap-2">
            <Combobox
              bind:value={e.model}
              options={enhancerIdOptions}
              mono
              placeholder="model id, e.g. qwen-image-2.1-pe-i2i"
              ariaLabel="Enhancer model id"
              class="min-w-[14rem] flex-1"
              inputClass="cfg-input w-full !pr-7"
            />
            <input type="text" class="cfg-input w-40 shrink-0" bind:value={e.name} placeholder="label" aria-label="Label" />
            <label class="flex shrink-0 items-center gap-2 text-label text-txtsecondary" use:tip={"On when the enhancer should also see the pictures the prompt is about."}>Vision <Toggle size="sm" bind:checked={e.vision} /></label>
            {#if visionMismatch(e)}
              <span
                class="shrink-0 text-label text-warning"
                use:tip={"This model has no mmproj projector wired, so the images will be ignored. Quartermaster pairs a projector automatically when it sits beside the weights; otherwise set one on the model's Parameters page."}>no projector</span
              >
            {/if}
            <button type="button" class="icon-btn shrink-0 hover:!text-error" use:tip={"Remove enhancer"} aria-label="Remove enhancer" onclick={() => removeEnhancer(i)}><Trash2 size={15} /></button>
          </div>
          <textarea class="cfg-input w-full resize-y !py-1.5 font-mono" bind:value={e.systemPrompt} rows={6} spellcheck="false" placeholder="fixed system prompt" aria-label="System prompt"></textarea>
        </section>
      {:else}
        <p class="text-label text-txtsecondary">None configured.</p>
      {/each}
      <div class="pb-4">{@render saveBar(saveEnhancers, savingEnhancers, enhancersSaved, enhancersErr)}</div>
    </details>

    <!-- Safetensors the scan cannot classify. Rows of the generate file are read-only. -->
    <details bind:open={extraOpen}>
      {@render foldHead(
        "Manual image models",
        "For image models Quartermaster cannot detect on its own, typically single-file .safetensors diffusion models that need a separate VAE and text encoder. Each row becomes a normal model; tune cfg, steps and offload on its Parameters page.",
        extraModels.length,
        addExtraModel,
      )}
      <p class="cfg-note max-w-[42rem]">
        <span class="font-mono">--diffusion-model</span> is for a bare DiT with separate encoders, <span class="font-mono">-m</span> for an all-in-one checkpoint. Rows from the generate file are read-only here, but you can
        remove them.
      </p>
      {#each extraModels as m, i (i)}
        <section class="mt-2 rounded-2xl bg-field p-3">
          <div class="mb-1 flex flex-wrap items-center gap-2">
            <input type="text" class="cfg-input min-w-[14rem] flex-1 font-mono" bind:value={m.name} placeholder="served id, e.g. my-flux-dit" aria-label="Served id" disabled={m.source === "file"} />
            {#if m.source === "file"}<span class="shrink-0 text-label text-txtsecondary">generate file</span>{/if}
            <span class="cfg-row !min-h-0 w-44 shrink-0"
              ><Select
                bind:value={m.modelFlag}
                disabled={m.source === "file"}
                ariaLabel="Model flag"
                class="!flex-1"
                options={[
                  { value: "--diffusion-model", label: "--diffusion-model" },
                  { value: "-m", label: "all-in-one (-m)" },
                ]}
              /></span
            >
            <button
              type="button"
              class="icon-btn shrink-0 hover:!text-error"
              use:tip={m.source === "file" ? "Remove model. It stays in quartermaster-generate.yaml but is no longer served; add a row with the same name to bring it back." : "Remove model"}
              aria-label="Remove model"
              onclick={() => removeExtraModel(i)}><Trash2 size={15} /></button
            >
          </div>
          {#each EXTRA_PATH_FIELDS as [field, label] (field)}
            <div class="flex items-center gap-2 py-0.5">
              <span class="w-24 shrink-0 text-label text-txtsecondary">{label}</span>
              <input type="text" class="cfg-input min-w-0 flex-1 font-mono" bind:value={m[field]} disabled={m.source === "file"} aria-label={label} />
              {#if m.source !== "file"}
                <button type="button" class="icon-btn shrink-0" aria-label="Browse for {label}" use:tip={"Browse"} onclick={() => browse(i, field)}><FolderOpen size={15} /></button>
              {/if}
            </div>
          {/each}
        </section>
      {:else}
        <p class="text-label text-txtsecondary">None configured.</p>
      {/each}
      <div class="pb-4">{@render saveBar(saveExtra, savingExtra, extraSaved, extraErr)}</div>
    </details>

    <div class="mt-1 max-w-[34rem]">
      <SettingRow
        wide
        label="LoRA folder"
        flag="--lora-model-dir"
        help="For every category without a folder of its own on the Models page. Image and video backends list this folder and each request picks from it. For text models it is only a base path: llama.cpp names each adapter at launch, so adapters are attached per model on its Parameters page, and a bare filename there is looked up here. A model's own LoRA folder wins, then the category's, then this one."
        foot="Default: each model's own folder"
      >
        <input type="text" class="cfg-input min-w-0 flex-1 font-mono" bind:value={aLora} spellcheck="false" placeholder="each model's own folder" onblur={saveAdvanced} />
        <button type="button" class="icon-btn" onclick={browseLoraDir} use:tip={"Choose a folder"} aria-label="Browse for LoRA folder"><FolderOpen size={15} /></button>
      </SettingRow>
      {#if advErr}<p class="cfg-note !text-error">{advErr}</p>{/if}
    </div>
  {/if}
</div>
