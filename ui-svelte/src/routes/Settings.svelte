<script lang="ts">
  import { tip } from "../lib/tooltip";
  import { onMount } from "svelte";
  import { SlidersHorizontal, HardDrive, Cpu, FolderOpen, Trash2, Star, Plus, Power, HelpCircle, Palette, Variable } from "lucide-svelte";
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
  import { themeMode, type ThemeMode } from "../stores/theme";
  import { modelCategory } from "../lib/modelUtils";
  import { latestSys, vramTotals } from "../stores/perf";

  // Category side-nav — mirrors the playground settings modal's pattern.
  type SettingsCat = "appearance" | "general" | "kvcache" | "backends" | "system";
  let cat = $state<SettingsCat>("general");
  const cats: { id: SettingsCat; label: string; icon: typeof SlidersHorizontal }[] = [
    { id: "appearance", label: "Appearance", icon: Palette },
    { id: "general", label: "Memory & Eviction", icon: SlidersHorizontal },
    { id: "kvcache", label: "KV Cache", icon: HardDrive },
    { id: "backends", label: "Backends", icon: Cpu },
    { id: "system", label: "System", icon: Power },
  ];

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

<div class="flex flex-1 min-h-0">
  {#snippet hint(text: string)}
    <!-- lucide glyph rather than a hand-drawn "?" bubble: the old one needed a
         sub-11px font to fit its circle, which no longer exists in the scale. -->
    <span
      class="inline-flex shrink-0 align-middle text-txtsecondary cursor-help hover:text-txtmain"
      use:tip={text}
      aria-label={text}><HelpCircle size={12} /></span>
  {/snippet}

  <!-- Category side-nav -->
    <nav class="shrink-0 w-44 flex flex-col gap-0.5 py-3 border-r border-card-border bg-background/40">
      {#each cats as c (c.id)}
        {@const active = cat === c.id}
        <button
          onclick={() => (cat = c.id)}
          class="w-full flex items-center gap-2.5 px-3 py-2 border-l-2 text-left transition-colors {active
            ? 'border-primary text-txtmain bg-secondary/60'
            : 'border-transparent text-txtsecondary hover:text-txtmain hover:bg-secondary/40'}"
        >
          <c.icon size={15} class="shrink-0" />
          <span class="text-[0.8125rem]">{c.label}</span>
        </button>
      {/each}
    </nav>

    <div class="flex-1 min-w-0 overflow-y-auto pretty-scroll p-4">
    {#if cat === "appearance"}
    <!-- Client-only: theme + interface size both live in localStorage, so this
         panel works with or without -generate. -->
    <div>
      <div class="flex items-center gap-2 mb-3">
        <h6 >Appearance</h6>
        {@render hint("How the dashboard is drawn. Both settings are stored in this browser (or app window) only - they are not part of the server config.")}
      </div>

      <div class="rounded border border-card-border bg-surface p-3 flex flex-col gap-3">
        <div class="flex items-center justify-between gap-4">
          <span class="min-w-0">
            <span class="block text-sm text-txtmain">Theme</span>
            <span class="block mt-0.5 text-micro text-txtsecondary">
              Light, dark, or whatever the operating system is set to.
            </span>
          </span>
          <Select
            value={$themeMode}
            onchange={(v) => themeMode.set(v as ThemeMode)}
            options={themeOptions}
            ariaLabel="Theme"
            class="w-36 shrink-0"
          />
        </div>

        <div class="flex items-center justify-between gap-4 border-t border-card-border pt-3">
          <span class="min-w-0">
            <span class="block text-sm text-txtmain">Interface size</span>
            <span class="block mt-0.5 text-micro text-txtsecondary">
              Scales the whole UI. Ctrl+Plus / Ctrl+Minus / Ctrl+0 do the same thing anywhere.
            </span>
          </span>
          <UIScaleControl />
        </div>
      </div>
    </div>

    {:else if !settingsAvailable}
    <div class="card">
      <p class="text-label text-txtsecondary">
        Settings editing requires the server to run with <span class="text-txtmain">-generate</span>.
      </p>
    </div>

    {:else if cat === "general"}
    <!-- Memory budget + idle eviction -->
    <div>
      <div class="flex items-center justify-between mb-3">
        <div class="flex items-center gap-2">
          <h6 >Memory budget</h6>
          {#if settings?.overridden}
            <span class="text-micro font-medium uppercase tracking-wide text-primary border border-primary/40 rounded px-1.5 py-0.5">custom</span>
          {:else}
            <span class="text-micro font-medium uppercase tracking-wide text-txtsecondary">default</span>
          {/if}
          {#if settings?.autoVram}
            <span class="text-micro font-medium uppercase tracking-wide text-txtsecondary" use:tip={"Live free-VRAM is sampled at startup; saving a target disables this."}>auto-vram</span>
          {/if}
        </div>
        <button
          class="btn btn--sm"
          onclick={resetSettingsToDefault}
          disabled={savingSettings || !settings?.overridden}
          use:tip={"Revert to the generate file's values"}
        >
          Reset
        </button>
      </div>

      <div class="grid grid-cols-2 md:grid-cols-3 gap-3 text-label">
        <label class="flex flex-col gap-1">
          <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
            Target VRAM (GB)
            {@render hint("Total GPU memory the loader may fill. The sizer chooses GPU layers / CPU-MoE offload so the model + KV cache fit under this. Higher = more on GPU = faster, until you risk OOM.")}
          </span>
          <input
            type="number" min="1" step="0.5" max={gpuMaxGb || undefined} bind:value={tVram} onblur={clampSettingsForm}
            onwheel={(e) => {
              if (document.activeElement !== e.currentTarget) return;
              e.preventDefault();
              tVram = Math.max(1, Math.round((tVram + (e.deltaY < 0 ? 0.5 : -0.5)) * 100) / 100);
              clampSettingsForm();
            }}
            class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary"
          />
          <span class="text-micro text-txtsecondary">
            default {settings?.defaults.targetVramGB}{gpuMaxGb ? ` · max ${gpuMaxGb}` : ""}
            {#if gpus.length > 1}
              <span use:tip={`Pooled across ${gpus.length} GPUs: ${gpus.map((g) => `${g.index}:${g.name} ${g.totalGB.toFixed(0)}GB${g.integrated ? ` (incl. ${(g.sharedTotalGB ?? 0).toFixed(0)}GB shared system memory)` : ""}`).join(", ")}. A model larger than one card is split over them with --tensor-split.`}
                >({gpus.map((g) => `${g.totalGB.toFixed(0)}${g.integrated ? "*" : ""}`).join(" + ")})</span
              >
            {:else if gpus.length === 1 && gpus[0].integrated}
              <span use:tip={`${gpus[0].name} is an integrated GPU: ${(gpus[0].sharedTotalGB ?? 0).toFixed(1)}GB of this is system memory the GPU allocates from, and it competes with the RAM budget below.`}
                >({(gpus[0].sharedTotalGB ?? 0) > 0 ? `incl. ${(gpus[0].sharedTotalGB ?? 0).toFixed(0)}GB shared` : "shared memory"})</span
              >
            {/if}
          </span>
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
            Headroom (GB)
            {@render hint("Safety margin subtracted from Target VRAM before any model is sized - it pads Quartermaster's own estimate of what a model costs, covering CUDA context, compute buffers and allocator fragmentation. Charged ALWAYS, even on an idle card, and baked into the config at generate time. Not the same as the OOM guard's Reserve, which is about other apps and is only charged while one is actually growing. Raise this if you hit OOM right after a load; it does not account for current desktop/game usage (auto-vram does that at startup).")}
          </span>
          <input
            type="number" min="0" step="0.25" max={gpuMaxGb || undefined} bind:value={tHead} onblur={clampSettingsForm}
            onwheel={(e) => {
              if (document.activeElement !== e.currentTarget) return;
              e.preventDefault();
              tHead = Math.max(0, Math.round((tHead + (e.deltaY < 0 ? 0.25 : -0.25)) * 100) / 100);
              clampSettingsForm();
            }}
            class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary"
          />
          <span class="text-micro text-txtsecondary">default {settings?.defaults.vramOverheadGB}</span>
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
            Max RAM (GB)
            {@render hint("Ceiling on system RAM for CPU-offloaded MoE experts + any KV kept in RAM. A model whose plan needs more than this gets sized down (fewer experts offloaded).")}
          </span>
          <input
            type="number" min="1" step="1" max={sysMaxGb || undefined} bind:value={tRam} onblur={clampSettingsForm}
            onwheel={(e) => {
              if (document.activeElement !== e.currentTarget) return;
              e.preventDefault();
              tRam = Math.max(1, tRam + (e.deltaY < 0 ? 1 : -1));
              clampSettingsForm();
            }}
            class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary"
          />
          <span class="text-micro text-txtsecondary">default {settings?.defaults.maxRamGB}{sysMaxGb ? ` · max ${sysMaxGb}` : ""}</span>
        </label>
      </div>

      <!-- Idle unload sits on its own row: it is the only EVICTION knob here,
           and squeezing it in as a fourth column of VRAM/RAM budgets read as
           though it were part of the sizing math. -->
      <div class="mt-3 grid grid-cols-2 md:grid-cols-3 gap-3 text-label">
        <label class="flex flex-col gap-1">
          <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
            Idle unload (s)
            {@render hint("Idle-eviction timeout baked into every model's ttl: a model with no requests for this many seconds is unloaded to free VRAM. 0 = never auto-unload. Saving regenerates the config and applies on each model's next load.")}
          </span>
          <input
            type="number" min="0" step="30" bind:value={tTtl} onblur={clampSettingsForm}
            onwheel={(e) => {
              if (document.activeElement !== e.currentTarget) return;
              e.preventDefault();
              tTtl = Math.max(0, Number(tTtl) + (e.deltaY < 0 ? 30 : -30));
            }}
            class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary"
          />
          <span class="text-micro text-txtsecondary">{ttlHuman} · default {settings?.defaults.ttlSec}</span>
        </label>
      </div>

      {#if settingsOverCapacity}
        <p class="mt-2 text-micro text-warning">⚠ Value exceeds installed hardware - will be clamped on save.</p>
      {/if}

      <div class="mt-3 flex items-center justify-between gap-3">
        <span class="text-micro text-txtsecondary">Changes save automatically, regenerate the config and hot-reload.</span>
        <span class="text-micro">
          {#if settingsErr}
            <span class="text-error">{settingsErr}</span>
          {:else if savingSettings}
            <span class="text-txtsecondary">Saving…</span>
          {:else if settingsSaved}
            <span class="text-primary">Saved!</span>
          {/if}
        </span>
      </div>
    </div>

    <!-- OOM guard: what happens AFTER a model is resident and something else
         (a game, a browser) starts eating the same VRAM. Separate from the
         memory budget above, which only sizes models at load time. -->
    <div class="mt-6">
      <div class="flex items-center justify-between mb-3">
        <div class="flex items-center gap-2">
          <h6>OOM guard</h6>
          {#if settings?.guardsOverridden}
            <span class="text-micro font-medium uppercase tracking-wide text-primary border border-primary/40 rounded px-1.5 py-0.5">custom</span>
          {:else}
            <span class="text-micro font-medium uppercase tracking-wide text-txtsecondary">default</span>
          {/if}
        </div>
        <span class="text-micro">
          {#if guardsErr}
            <span class="text-error">{guardsErr}</span>
          {:else if savingGuards}
            <span class="text-txtsecondary">Saving…</span>
          {:else if guardsSaved}
            <span class="text-primary">Saved!</span>
          {/if}
        </span>
      </div>

      <!-- Reserve is deliberately ABOVE the toggle and never disabled by it.
           OomGuardEvict gates the post-load watchdog only (vramguard.go, the
           shed loop); the reserve is subtracted in ceilingGB(), which the
           ADMISSION path calls on every spawn regardless. Greying it out with
           the toggle said it was inert when it was still in force. -->
      <label class="flex flex-col gap-1 text-label mb-3 max-w-xs">
        <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
          Reserve (GB)
          {@render hint("VRAM left free for OTHER apps that are still growing, and charged only while one actually is: the live ceiling is the budget minus foreign usage above its idle baseline minus this. On a quiet machine it costs nothing. The case it exists for is a game that has just claimed 8GB and is not done allocating - loading a model into the exact leftovers puts the next allocation, from either side, into shared memory. Distinct from Headroom above, which pads every model's own size estimate and is charged always.")}
        </span>
        <input
          type="number" min="0" step="0.25" bind:value={gReserve}
          class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary"
        />
        <span class="text-micro text-txtsecondary">0 = admit into the raw leftovers · default 1</span>
      </label>

      <label class="flex items-start gap-3 mb-3">
        <Toggle size="sm" checked={gEvict} onchange={(v: boolean) => (gEvict = v)} />
        <span class="text-label">
          <span class="text-txtmain flex items-center gap-1">
            Shed idle models when VRAM runs out
            {@render hint("A watchdog that runs after models are loaded. When something outside Quartermaster (a game, a browser, another app) grows into the VRAM the resident models need, and stays there past the grace period, the guard unloads IDLE models - newest-loaded first - until the set fits again. A model serving a request is never touched. Off means the loader keeps everything resident and lets the driver decide, which usually means a crash or a fallback to shared system memory. It does NOT affect the reserve above, which applies when a model is admitted.")}
          </span>
          <span class="text-micro text-txtsecondary">Off: nothing is unloaded once loaded, whatever else is on the card.</span>
        </span>
      </label>

      <label class="flex flex-col gap-1 text-label max-w-xs" class:opacity-50={!gEvict}>
        <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
          Grace (s)
          {@render hint("How long the resident set must stay over the live ceiling before anything is unloaded. This is the anti-thrash delay: a shader compile or a video decode spikes VRAM for a second or two, and a short grace would evict a model because of it. Minimum 1 - to disable shedding entirely, use the toggle above.")}
        </span>
        <input
          type="number" min="1" step="5" bind:value={gGrace} disabled={!gEvict}
          class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary"
        />
        <span class="text-micro text-txtsecondary">longer = fewer false evictions · default 30</span>
      </label>
    </div>

    <!-- GPU usage: the admission side - whether a model is allowed to load at
         all, and whether two may share the card. -->
    <div class="mt-6">
      <div class="flex items-center justify-between mb-3">
        <h6>GPU usage</h6>
      </div>

      <label class="flex flex-col gap-1 text-label mb-3 max-w-xs">
        <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
          Minimum GPU share
          {@render hint("The admission floor for the spawn-time sizer: the least of a model's layers that must end up on the GPU for the load to go ahead. At 0.5, a model that could only get 40% of itself onto the card - because something else took the VRAM - is refused rather than launched at a crawl over PCIe. Lower it to allow heavier CPU offload, or set 0 to always launch whatever fits.")}
        </span>
        <input
          type="number" min="0" max="1" step="0.05" bind:value={gMinGpu}
          class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary"
        />
        <span class="text-micro text-txtsecondary">0-1 · 0 disables the floor · default 0.5</span>
      </label>

      <label class="flex items-start gap-3">
        <Toggle size="sm" checked={gMultiGpu} onchange={(v: boolean) => (gMultiGpu = v)} />
        <span class="text-label">
          <span class="text-txtmain flex items-center gap-1">
            Split models across GPUs
            {@render hint("Pools every eligible GPU into one VRAM budget and splits a model over them (-sm layer + --tensor-split), sized so no single card goes over. Turn it off to pin every model to one card, which is what a single-GPU box does anyway. An integrated GPU counts as eligible here only if 'Pool integrated GPU' is on (Settings -> Advanced).")}
          </span>
          <span class="text-micro text-txtsecondary">Off: one card only, budgeted and loaded as a single GPU.</span>
        </span>
      </label>

      <label class="flex items-start gap-3">
        <Toggle size="sm" checked={gMulti} onchange={(v: boolean) => (gMulti = v)} />
        <span class="text-label">
          <span class="text-txtmain flex items-center gap-1">
            Allow several models on the GPU at once
            {@render hint("Lets more than one model stay resident, each sized against the VRAM actually left rather than against the whole card. Turn it off to have every model sized as if it were alone - simpler and safer for a single card, at the cost of a full unload/reload on every swap.")}
          </span>
          <span class="text-micro text-txtsecondary">Off: one model at a time, each sized against the full budget.</span>
        </span>
      </label>
    </div>

    <!-- Advanced sizer knobs. Collapsed, warned, and explicitly applied - see
         the note in the script block on why these alone do not autosave. -->
    <div class="mt-6">
      <button
        class="flex items-center gap-2 text-txtsecondary hover:text-txtmain"
        onclick={() => (advOpen = !advOpen)}
        aria-expanded={advOpen}
      >
        <h6 class="!m-0">Advanced</h6>
        <span class="text-micro">{advOpen ? "▾" : "▸"}</span>
        {#if settings?.advancedOverridden}
          <span class="text-micro font-medium uppercase tracking-wide text-primary border border-primary/40 rounded px-1.5 py-0.5">custom</span>
        {/if}
      </button>

      {#if advOpen}
        <p class="mt-2 mb-3 text-label text-warning">
          ⚠ These are the sizer's internal constants. Wrong values mis-size <em>every</em> model -
          silently, as failed loads or out-of-memory crashes long after the change. Do not touch them
          unless you know what you are doing; use Restore defaults to get back.
        </p>

        <div class="grid grid-cols-2 md:grid-cols-4 gap-3 text-label">
          <label class="flex flex-col gap-1">
            <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
              Compute buffer ×
              {@render hint("Scales the modeled GPU compute buffer (logits + activations) before it is charged against the VRAM budget. Raise it if models with very large vocabularies spill; lower it to reclaim budget on models that never do.")}
            </span>
            <input type="number" min="0" step="0.05" bind:value={aCompute} class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary" />
            <span class="text-micro text-txtsecondary">default {settings?.advancedDefaults.computeBufFactor}</span>
          </label>
          <label class="flex flex-col gap-1">
            <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
              Vision overhead (GB)
              {@render hint("VRAM reserved for a vision model's CLIP/projector weights and image buffers, which are not part of the gguf the sizer measures.")}
            </span>
            <input type="number" min="0" step="0.25" bind:value={aVisionOverhead} class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary" />
            <span class="text-micro text-txtsecondary">default {settings?.advancedDefaults.visionOverheadGB}</span>
          </label>
          <label class="flex flex-col gap-1">
            <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
              Min GPU VRAM (GB)
              {@render hint("Smallest adapter that counts as inference VRAM. Below this a GPU is normally ignored entirely. An integrated GPU is the exception: its own memory is a slice of system RAM, so its shared pool is what counts (see Shared memory below), and an APU with no other GPU keeps the whole budget instead of being dropped.")}
            </span>
            <input type="number" min="0" step="0.5" bind:value={aMinGpuVram} class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary" />
            <span class="text-micro text-txtsecondary">default {settings?.advancedDefaults.minGpuVramGB}</span>
          </label>
          <label class="flex flex-col gap-1">
            <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
              Shared memory
              {@render hint("How much of the system memory a GPU can address (AMD GTT, the aperture a card maps host RAM into) counts toward the VRAM budget. Auto counts it only for an integrated GPU, whose real usable pool is exactly that - a discrete card's aperture is far slower than its own memory and is not budget. On/Off override the guess.")}
            </span>
            <select bind:value={aSharedMem} class="w-full rounded border border-card-border bg-surface px-2 py-1 text-txtmain focus:outline-none focus:ring-2 focus:ring-primary">
              <option value="auto">auto</option>
              <option value="on">on</option>
              <option value="off">off</option>
            </select>
            <span class="text-micro text-txtsecondary">default {settings?.advancedDefaults.sharedMemory || "auto"}</span>
          </label>
          <label class="flex flex-col gap-1">
            <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
              Pool integrated GPU
              {@render hint("Let an integrated GPU be a split target beside a real card (-sm layer --tensor-split). Off by default: layers on an iGPU are slower than the RAM-bound ones they replace, so splitting across one costs more than it buys. An APU with no other GPU is used either way.")}
            </span>
            <div class="flex items-center h-8">
              <Toggle size="sm" checked={aPoolIntegrated} onchange={(v: boolean) => (aPoolIntegrated = v)} />
            </div>
            <span class="text-micro text-txtsecondary">default off</span>
          </label>
          <label class="flex flex-col gap-1">
            <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
              Vision context
              {@render hint("Default context window (tokens) for the auto-generated vision variant of a model. Images eat context fast, but a large window here costs VRAM on every vision load.")}
            </span>
            <input type="number" min="0" step="1024" bind:value={aVisionCtx} class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary" />
            <span class="text-micro text-txtsecondary">default {settings?.advancedDefaults.visionCtx}</span>
          </label>
          <label class="flex flex-col gap-1">
            <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
              MoE context target
              {@render hint("Context window the sizer aims for on mixture-of-experts models before it starts trading context away for GPU layers.")}
            </span>
            <input type="number" min="0" step="4096" bind:value={aMoeCtx} class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary" />
            <span class="text-micro text-txtsecondary">default {settings?.advancedDefaults.moeCtxTarget}</span>
          </label>
          <label class="flex flex-col gap-1">
            <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
              Max parallel slots
              {@render hint("Upper bound on a model's Parallel slots (--parallel). A guard against typos, not a memory limit: the estimate charges every slot's KV, so the card decides how many fit. Raise it for a fleet of many short-context agents.")}
            </span>
            <input type="number" min="0" step="1" bind:value={aMaxSlots} class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary" />
            <span class="text-micro text-txtsecondary">default {settings?.advancedDefaults.maxParallelSlots}</span>
          </label>
          <label class="flex flex-col gap-1">
            <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
              Dense min context
              {@render hint("Floor for dense models: the sizer will not walk the ladder below this, even if that means offloading more layers to the CPU.")}
            </span>
            <input type="number" min="0" step="4096" bind:value={aDenseMin} class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary" />
            <span class="text-micro text-txtsecondary">default {settings?.advancedDefaults.denseMinCtx}</span>
          </label>
          <label class="flex flex-col gap-1 col-span-2">
            <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
              Dense context ladder
              {@render hint("Context ceiling for a dense model, largest first: the top rung caps how far the sizer may grow the window, and within that cap it takes the largest context whose KV cache fits the budget (rounded to 4096). Keep the top rung at or above the trained window of your largest-context model, or that model will be pinned below it. Comma-separated; entries that are not positive numbers are dropped.")}
            </span>
            <input type="text" bind:value={aLadder} spellcheck="false" class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain focus:outline-none focus:ring-2 focus:ring-primary" />
            <span class="text-micro text-txtsecondary">default {(settings?.advancedDefaults.denseCtxLadder ?? []).join(", ")}</span>
          </label>
          <label class="flex flex-col gap-1">
            <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
              Threads
              {@render hint("CPU threads passed to every backend (-t). Leave at the default unless you are pinning cores; oversubscribing slows generation rather than speeding it up.")}
            </span>
            <input type="number" min="0" step="1" bind:value={aThreads} class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary" />
            <span class="text-micro text-txtsecondary">default {settings?.advancedDefaults.threads}</span>
          </label>
          <label class="flex flex-col gap-1">
            <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
              Health timeout (s)
              {@render hint("How long a backend has to come up and answer its health check before the load is declared failed. Raise it for very large models on slow disks - a load that is merely slow otherwise looks like a crash.")}
            </span>
            <input type="number" min="0" step="30" bind:value={aHealth} class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary" />
            <span class="text-micro text-txtsecondary">default {settings?.advancedDefaults.healthCheckTimeout}</span>
          </label>
        </div>

        <div class="mt-3 flex items-center justify-between gap-3">
          <span class="text-micro">
            {#if advErr}
              <span class="text-error">{advErr}</span>
            {:else if savingAdv}
              <span class="text-txtsecondary">Saving…</span>
            {:else if advSaved}
              <span class="text-primary">Saved!</span>
            {:else}
              <span class="text-txtsecondary">Applying regenerates the config and hot-reloads.</span>
            {/if}
          </span>
          <span class="flex items-center gap-2">
            <button
              class="btn btn--sm"
              onclick={resetAdvancedToDefault}
              disabled={savingAdv || !settings?.advancedOverridden}
              use:tip={"Restore every knob in this section to its computed default. Leaves the memory and guard settings alone."}
            >
              Restore defaults
            </button>
            <button class="btn btn--sm btn--primary" onclick={saveAdvanced} disabled={savingAdv}>
              Apply
            </button>
          </span>
        </div>
      {/if}
    </div>

    {:else if cat === "system"}
    <!-- The app itself first: which build is running, and how it gets newer. -->
    <SoftwareUpdate />

    <!-- Then how it starts (Windows only) -->
    {#if autostart?.supported}
      <div>
        <div class="flex items-center gap-2 mb-3">
          <h6 >Startup</h6>
          {@render hint("Launch Quartermaster in the system tray when you log in to Windows. All Quartermaster installs on this machine share ONE startup entry, so only one can start with the system - if another install owns it, take it over from here.")}
        </div>

        <div class="rounded border border-card-border bg-surface p-3">
          <label class="flex items-start justify-between gap-4 cursor-pointer">
            <span class="min-w-0">
              <span class="block text-sm text-txtmain">Start with system</span>
              <span class="block mt-0.5 text-micro text-txtsecondary">
                Launch minimized to the tray when you sign in to Windows.
              </span>
            </span>
            <Toggle
              class="mt-0.5"
              disabled={autostartBusy}
              checked={autostart.enabled && autostart.ownedByUs}
              onchange={(on) => toggleAutostart(on)}
            />
          </label>

          {#if autostart.enabled && !autostart.ownedByUs}
            <div class="mt-3 rounded border border-warning/40 bg-warning/10 p-2 text-micro">
              <div class="flex items-center justify-between gap-2">
                <span class="text-warning">⚠ Owned by another Quartermaster install</span>
                <button
                  class="btn btn--sm"
                  disabled={autostartBusy}
                  onclick={() => toggleAutostart(true, true)}
                >
                  {autostartBusy ? "Working…" : "Take over"}
                </button>
              </div>
              <p class="mt-1.5 truncate font-mono text-txtsecondary" use:tip={autostart.ownerExe}>
                {autostart.ownerExe}
              </p>
            </div>
          {/if}

          {#if autostartErr}
            <p class="mt-2 text-micro text-error">{autostartErr}</p>
          {/if}
        </div>
      </div>
    {:else}
      <p class="text-label text-txtsecondary">Starting with the system is a Windows-only option.</p>
    {/if}
    <QuitApp />

    <!-- Network & updates: the flags a packaged install has no command line to
         pass. Saved to the sidecar, applied at the next start. -->
    <div class="mt-6">
      <div class="flex items-center gap-2 mb-1">
        <h6>Network</h6>
        {@render hint("Which addresses Quartermaster binds. host:port, where an empty host (\":1250\") or 0.0.0.0 means every interface and 127.0.0.1 means this machine only. Leave a field blank to use the built-in default. These are bound once at launch, so a change takes effect on the next restart.")}
      </div>
      <p class="text-micro text-txtsecondary mb-3">
        Bound at launch; changes here apply after a restart.
      </p>

      <div class="rounded border border-card-border bg-surface p-3 grid gap-3 sm:grid-cols-2">
        <label class="grid gap-1">
          <span class="text-label text-txtmain flex items-center gap-1">
            API &amp; dashboard address
            {@render hint("The main listener: the OpenAI-compatible API, the dashboard, and this settings page. Currently bound to " + (proc?.running.listen || "?") + ".")}
          </span>
          <input
            type="text" spellcheck="false" placeholder={proc?.running.listen || "0.0.0.0:1250"}
            bind:value={pListen}
            class="w-full font-mono rounded border border-card-border bg-background px-2 py-1 text-txtmain focus:outline-none focus:ring-2 focus:ring-primary"
          />
          <span class="text-micro text-txtsecondary">running: <span class="font-mono">{proc?.running.listen || "—"}</span></span>
        </label>

        <label class="grid gap-1">
          <span class="text-label text-txtmain flex items-center gap-1">
            Playground address
            {@render hint("The extra listener serving the standalone playground app (its own login and chat history). Leave it blank to use the built-in default - 0.0.0.0:8081 on a packaged install, and no playground listener at all on a dev build.")}
          </span>
          <input
            type="text" spellcheck="false" placeholder="0.0.0.0:8081"
            bind:value={pPlayground}
            class="w-full font-mono rounded border border-card-border bg-background px-2 py-1 text-txtmain focus:outline-none focus:ring-2 focus:ring-primary"
          />
          <span class="text-micro text-txtsecondary">
            running: <span class="font-mono">{proc?.running.playgroundListen || "off"}</span> · blank uses the default
          </span>
        </label>
      </div>

      <div class="mt-3 rounded border border-card-border bg-surface p-3 grid gap-3">
        <label class="grid gap-1">
          <span class="text-label text-txtmain flex items-center gap-1">
            Extra hosts allowed on the dashboard
            {@render hint("When the API listens beyond this machine, the dashboard and admin endpoints stay restricted to localhost - the inference API is unaffected. List extra IPs or CIDR ranges here to let them in too, comma separated. A tailnet is the usual case: 100.64.0.0/10.")}
          </span>
          <input
            type="text" spellcheck="false" placeholder="e.g. 100.64.0.0/10, 192.168.1.50"
            bind:value={pAdminAllow}
            class="w-full font-mono rounded border border-card-border bg-background px-2 py-1 text-txtmain focus:outline-none focus:ring-2 focus:ring-primary"
          />
          <span class="text-micro text-txtsecondary">Comma-separated IPs or CIDR ranges. Empty means this machine only.</span>
        </label>

        <label class="flex items-start gap-3 cursor-pointer">
          <Toggle size="sm" checked={pAdminOpen} onchange={(v: boolean) => (pAdminOpen = v)} />
          <span class="text-label min-w-0">
            <span class="text-txtmain">Serve the dashboard to every host</span>
            <span class="block mt-0.5 text-micro text-txtsecondary">
              The dashboard has <strong>no password</strong>. Turning this on hands config editing,
              the model browser and the API keys page to anyone who can reach the port. Prefer the
              allow-list above.
            </span>
          </span>
        </label>

        {#if pAdminOpen}
          <div class="rounded border border-warning/40 bg-warning/10 p-2 text-micro text-warning">
            ⚠ The unauthenticated dashboard will be reachable from every host that can reach the API address.
          </div>
        {/if}
      </div>
    </div>

    <div class="mt-6">
      <div class="flex items-center gap-2 mb-3">
        <h6>Models folder</h6>
        {@render hint("Whether Quartermaster notices GGUFs appearing in or leaving the models folder on its own, without a restart or a manual rescan.")}
      </div>

      <div class="rounded border border-card-border bg-surface p-3 grid gap-3">
        <label class="flex items-start gap-3 cursor-pointer">
          <Toggle size="sm" checked={pWatch} onchange={(v: boolean) => (pWatch = v)} />
          <span class="text-label min-w-0">
            <span class="text-txtmain">Watch the models folder</span>
            <span class="block mt-0.5 text-micro text-txtsecondary">
              Re-scan for added or removed GGUFs and reload the catalog automatically. Turn it off if
              the models live on a slow or sleeping drive that a poll keeps waking.
            </span>
          </span>
        </label>

        <label class="grid gap-1 max-w-[12rem]" class:opacity-40={!pWatch}>
          <span class="text-label text-txtmain">Scan interval (s)</span>
          <input
            type="number" min="1" step="1" disabled={!pWatch} bind:value={pWatchInterval}
            class="w-full font-mono rounded border border-card-border bg-background px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary"
          />
          <span class="text-micro text-txtsecondary">default 5</span>
        </label>
      </div>
    </div>

    <!-- Its own section, NOT filed under the models folder above: this polls for
         new builds of Quartermaster, and an app-update toggle sitting under a
         heading about models reads as "check for model updates". -->
    <div class="mt-6">
      <div class="flex items-center gap-2 mb-3">
        <h6>Quartermaster updates</h6>
        {@render hint("Whether the app looks for newer builds of ITSELF. Nothing to do with your models - it polls the Quartermaster releases page on GitHub. Release builds only; a dev build never checks.")}
      </div>

      <div class="rounded border border-card-border bg-surface p-3">
        <label class="flex items-start gap-3 cursor-pointer">
          <Toggle size="sm" checked={pUpdate} onchange={(v: boolean) => (pUpdate = v)} />
          <span class="text-label min-w-0">
            <span class="text-txtmain">Check for new Quartermaster versions</span>
            <span class="block mt-0.5 text-micro text-txtsecondary">
              Poll the releases page in the background so Settings can flag an upgrade of the app itself.
              Installing one is always a deliberate click; see the Quartermaster card at the top of
              this tab. Never active in a dev build.
            </span>
          </span>
        </label>
      </div>
    </div>

    <div class="mt-6">
      <div class="flex items-center gap-2 mb-3">
        <h6>Hugging Face token</h6>
        {@render hint("An access token from huggingface.co/settings/tokens. It authenticates the model browser's searches and downloads, which gets you gated repositories (Llama, Gemma and friends) and a much higher rate limit. Read access is enough.")}
      </div>

      <div class="rounded border border-card-border bg-surface p-3 grid gap-2">
        <div class="flex items-end gap-2">
          <label class="grid gap-1 flex-1 min-w-0">
            <span class="text-label text-txtmain">Token</span>
            <input
              type="password" spellcheck="false" autocomplete="off"
              placeholder={proc?.settings.hfTokenSet ? "•••••••• stored, type to replace" : "hf_…"}
              bind:value={pHfToken}
              class="w-full font-mono rounded border border-card-border bg-background px-2 py-1 text-txtmain focus:outline-none focus:ring-2 focus:ring-primary"
            />
          </label>
          {#if proc?.settings.hfTokenSet}
            <button
              class="btn btn--sm btn--danger-hover"
              disabled={savingProc}
              onclick={() => saveProc({ clearToken: true })}
            >
              Clear
            </button>
          {/if}
        </div>
        <p class="text-micro text-txtsecondary">
          Stored in the overrides file next to your config, and never shown again after saving.
          Applies to the model browser from the next restart.
        </p>
        {#if proc?.envToken}
          <div class="rounded border border-warning/40 bg-warning/10 p-2 text-micro text-warning">
            ⚠ HF_TOKEN is set in this process's environment, and an environment token always wins, so
            anything saved here will be ignored until it is unset.
          </div>
        {/if}
      </div>
    </div>

    <div class="mt-4 flex items-center gap-3">
      <button
        class="btn btn--sm"
        disabled={savingProc || !procDirty}
        onclick={() => saveProc()}
      >
        {savingProc ? "Saving…" : "Save"}
      </button>
      {#if procErr}
        <span class="text-micro text-error">{procErr}</span>
      {:else if procSaved}
        <span class="text-micro text-primary">Saved!</span>
      {:else if procDirty}
        <span class="text-micro text-txtsecondary">Unsaved changes</span>
      {/if}
    </div>

    {#if restartNeeded.length > 0}
      <div class="mt-3 rounded border border-warning/40 bg-warning/10 p-2 text-micro text-warning">
        ⚠ Saved, but not in force yet: {restartNeeded.join(", ")}. Restart Quartermaster to apply.
      </div>
    {/if}
    {:else if cat === "kvcache"}
    <!-- Fleet-wide KV type. Lives here rather than in the advanced block because
         it is a quality/VRAM trade-off a user can reason about, not a sizer
         constant - but it shares the advanced save (see the script block). -->
    <div class="mb-6">
      <div class="flex items-baseline gap-2 mb-1">
        <h6>KV cache type</h6>
        {@render hint("The precision every model's KV cache is stored at (-ctk/-ctv). Auto lets the sizer pick per model. Quantising the cache roughly halves (q8_0) or quarters (q4_0) the VRAM a context window costs, which buys a longer window at some quality cost - q8_0 is close to lossless, q4_0 is visibly not. A per-model setting in the model config editor still wins over this.")}
      </div>
      <div class="flex items-end gap-3 max-w-md">
        <div class="flex-1">
          <Select
            value={aKv}
            options={kvQuantOptions}
            onchange={(v: string) => {
              aKv = v;
              void saveAdvanced();
            }}
          />
        </div>
        <span class="text-micro pb-1">
          {#if advErr}
            <span class="text-error">{advErr}</span>
          {:else if savingAdv}
            <span class="text-txtsecondary">Saving…</span>
          {:else if advSaved}
            <span class="text-primary">Saved!</span>
          {/if}
        </span>
      </div>
      <p class="mt-1 text-micro text-txtsecondary">Applies on each model's next load.</p>
    </div>

    <!-- Slot KV-cache persistence -->
    <div>
      <div class="flex items-center justify-between mb-3">
        <div class="flex items-center gap-2">
          <h6 >KV-cache disk save</h6>
          <span class="status bg-warning/10 text-warning text-micro !px-1.5 !py-0.5">Experimental</span>
          {@render hint("Persist a long conversation's KV cache to disk so it survives being evicted from the live slot, and is restored instead of reprocessed. Master switch: each model opts in via its config editor (\"Save KV cache to disk\").\n\nExperimental: exact save/restore of a conversation works on both standard transformers and hybrid/recurrent models (e.g. Qwen3.5/3.6 GatedDeltaNet) - a restored session continues by appending, reusing ~100% of its tokens. What hybrids can't do is partial-prefix seeding (preamble mint / best-seed reuse): a recurrent state can be continued forward but never rewound or trimmed, so those paths are skipped automatically on recurrent models.")}
        </div>
        <label class="flex items-center gap-2 text-sm">
          <Toggle size="sm" bind:checked={slotEnable} />
          <span class="text-txtsecondary text-micro font-medium uppercase tracking-wide">Enable</span>
        </label>
      </div>

      <div class="grid grid-cols-2 gap-3 text-label">
        <label class="flex flex-col gap-1 col-span-2">
          <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
            Directory
            {@render hint("Folder for the .bin KV snapshots (also passed to llama-server as --slot-save-path). Defaults to a .cache folder next to the Quartermaster binary.")}
          </span>
          <div class="flex gap-2">
            <input
              type="text" bind:value={slotPath} placeholder="(.cache next to Quartermaster)" disabled={!slotEnable}
              class="flex-1 font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain focus:outline-none focus:ring-2 focus:ring-primary disabled:opacity-50"
            />
            <button
              type="button"
              class="btn btn--sm"
              onclick={browseSlotDir}
              disabled={!slotEnable}
            >
              <FolderOpen size={13} class="inline-block -mt-px mr-1" />Browse…
            </button>
          </div>
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
            Min context to save
            {@render hint("Only persist a conversation whose live KV is at least this many tokens - cheap chats aren't worth the disk write.")}
          </span>
          <input
            type="number" min="0" step="1000" bind:value={slotMinTokens} disabled={!slotEnable}
            class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary disabled:opacity-50"
          />
          <span class="text-micro text-txtsecondary">tokens · default 30000</span>
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
            Max disk size
            {@render hint("Total budget for saved snapshots. Oldest are evicted (LRU) once this or the session cap is exceeded.")}
          </span>
          <input
            type="number" min="0" step="1" bind:value={slotMaxDiskGB} disabled={!slotEnable}
            class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary disabled:opacity-50"
          />
          <span class="text-micro text-txtsecondary">GB · default 10</span>
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
            Max sessions
            {@render hint("Cap on the number of saved conversations. Oldest evicted (LRU) past this.")}
          </span>
          <input
            type="number" min="0" step="1" bind:value={slotMaxSessions} disabled={!slotEnable}
            class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary disabled:opacity-50"
          />
          <span class="text-micro text-txtsecondary">files · default 20</span>
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
            Delete unused after (days)
            {@render hint("Snapshots not restored or saved for this many days are deleted. 0 = 7.")}
          </span>
          <input
            type="number" min="0" step="1" bind:value={slotMaxIdleDays} disabled={!slotEnable}
            class="w-full font-mono rounded border border-card-border bg-surface px-2 py-1 text-txtmain tabular-nums focus:outline-none focus:ring-2 focus:ring-primary disabled:opacity-50"
          />
          <span class="text-micro text-txtsecondary">days · default 7</span>
        </label>
        <label class="col-span-2 flex items-center gap-2 pt-1">
          <Toggle size="sm" bind:checked={slotPreamble} disabled={!slotEnable} />
          <span class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">
            Preamble caches
            {@render hint("The OTHER half of the feature: one shared system+tools KV per agent (not per chat), prefilled once and reused as the seed of every cold load that sends the same preamble. Minted unprompted on an agent's first request, hundreds of MB each, and NOT counted against the disk / session caps above (only the newest 3 per model are kept), which is why it switches off separately.\n\nOff here means no model mints or restores one; a single model can also be excluded from its config editor. Conversation snapshots are unaffected either way.")}
          </span>
        </label>
      </div>

      <div class="mt-3 flex items-center justify-between gap-3">
        <span class="text-micro text-txtsecondary">Changes save automatically, regenerate the config and hot-reload.</span>
        <span class="text-micro">
          {#if slotErr}
            <span class="text-error">{slotErr}</span>
          {:else if savingSlot}
            <span class="text-txtsecondary">Saving…</span>
          {:else if slotSaved}
            <span class="text-primary">Saved!</span>
          {/if}
        </span>
      </div>
    </div>
    {:else}
    <!-- Managed installs first, then the hand-entered registry they write into -->
    <div>
      <ManagedBackends onchanged={loadSettings} />

      <div class="flex items-baseline gap-2 mb-1">
        <button
          class="flex items-baseline gap-2 text-txtsecondary hover:text-txtmain"
          onclick={() => (backendRegOpen = !backendRegOpen)}
          aria-expanded={backendRegOpen}
        >
          <h6 class="!m-0">Registered binaries</h6>
          <span class="text-micro">{backendRegOpen ? "▾" : "▸"}</span>
          <span class="text-micro font-mono text-txtsecondary">{backends.length}</span>
        </button>
        {@render hint("Every inference server binary Quartermaster can spawn, grouped by the kind of model it serves - the installs above plus any path you enter by hand. On AMD/Intel GPUs point a row at a Vulkan (or ROCm/HIP) build - a CUDA build silently falls back to CPU. The ★ entry of a group is the auto-pick; a model can be pinned to any other entry of its group from its config editor.")}
      </div>

      {#if backendRegOpen}
      <p class="text-[0.7rem] text-txtsecondary mb-4">
        Blank groups fall back to the built-in defaults (llama-server on PATH, sd/tts as siblings).
      </p>

      <div class="flex flex-col gap-3">
        {#each backendGroups as g (g.cls.id)}
          <section class="rounded-md border border-card-border bg-surface/40">
            <header class="flex items-center gap-2 px-3 py-2 border-b border-card-border">
              <span class="text-[0.8125rem] text-txtmain">{g.cls.label}</span>
              <span class="text-micro font-medium uppercase tracking-wide text-txtsecondary border border-card-border rounded px-1.5 py-0.5">{g.cls.id}</span>
              <span class="text-[0.7rem] text-txtsecondary truncate">{g.cls.blurb}</span>
              <button
                type="button"
                class="btn btn--sm ml-auto shrink-0 inline-flex items-center gap-1"
                onclick={() => addBackend(g.cls)}
              ><Plus size={12} /> Add</button>
            </header>

            {#if g.rows.length === 0}
              <p class="px-3 py-2.5 text-[0.7rem] text-txtsecondary">None registered.</p>
            {:else}
              <div class="flex flex-col divide-y divide-card-border">
                {#each g.rows as { be, i } (be.id)}
                  {@const showEnv = envOpen[be.id] ?? !!be.env?.trim()}
                  {@const envIssues = envTextIssues(be.env)}
                  <div>
                  <div class="flex gap-2 items-center px-3 py-2 font-mono text-xs">
                    {#if isStrataBackend(be.kind)}
                      <span
                        class="shrink-0 p-1 text-txtsecondary/40"
                        use:tip={"Never the default: Strata serves only its own installed models (strata-<name>), never a gguf"}
                      ><Star size={14} fill="none" /></span>
                    {:else}
                      <button
                        type="button"
                        class="shrink-0 p-1 rounded transition-colors {be.default ? 'text-primary' : 'text-txtsecondary hover:text-txtmain'}"
                        use:tip={be.default ? `Default ${g.cls.label.toLowerCase()} backend` : "Make the default for this group"}
                        aria-pressed={be.default}
                        onclick={() => setDefaultBackend(i)}
                      ><Star size={14} fill={be.default ? "currentColor" : "none"} /></button>
                    {/if}

                    {#if g.cls.engines.length > 1}
                      <Select
                        bind:value={be.kind}
                        onchange={saveBackendsNow}
                        options={g.cls.engines.map((e) => ({ value: e.kind, label: e.label, detail: e.hint }))}
                        tooltip="Engine - decides which arg set is generated"
                        ariaLabel="Engine"
                        class="w-28 shrink-0"
                      />
                    {:else}
                      <span class="w-28 shrink-0 px-2 py-1 text-txtsecondary truncate" use:tip={g.cls.engines[0]?.hint ?? ""}>{g.cls.engines[0]?.label ?? be.kind}</span>
                    {/if}

                    <input
                      type="text" bind:value={be.name} placeholder="label (optional)" onblur={saveBackendsNow}
                      class="w-32 shrink-0 rounded border border-card-border bg-surface px-2 py-1 text-txtmain placeholder:text-txtsecondary/60 focus:outline-none focus:ring-2 focus:ring-primary"
                    />
                    <input
                      type="text" bind:value={be.path} placeholder="path to executable" onblur={saveBackendsNow}
                      readonly={be.managed}
                      use:tip={be.managed ? `Installed build ${be.version} (${be.variant}) - change it from Install a backend above` : ""}
                      class="flex-1 min-w-0 rounded border border-card-border bg-surface px-2 py-1 text-txtmain placeholder:text-txtsecondary/60 focus:outline-none focus:ring-2 focus:ring-primary {be.managed ? 'opacity-60' : ''}"
                    />
                    {#if be.managed}
                      <span class="shrink-0 text-micro font-medium uppercase tracking-wide text-primary border border-primary rounded px-1.5 py-0.5">installed</span>
                    {:else}
                      <button
                        type="button" use:tip={"Browse…"} aria-label="Browse for executable"
                        class="shrink-0 p-1.5 rounded border border-transparent text-txtsecondary hover:text-primary hover:border-primary transition-colors"
                        onclick={() => browseBackend(i)}
                      ><FolderOpen size={14} /></button>
                    {/if}
                    <button
                      type="button"
                      use:tip={"Environment variables for every model launched with this backend"}
                      aria-label="Environment variables"
                      aria-expanded={showEnv}
                      class="shrink-0 p-1.5 rounded border border-transparent transition-colors {be.env?.trim() ? 'text-primary' : 'text-txtsecondary'} hover:text-primary hover:border-primary"
                      onclick={() => (envOpen[be.id] = !showEnv)}
                    ><Variable size={14} /></button>
                    <button
                      type="button" use:tip={"Remove backend"} aria-label="Remove backend"
                      class="shrink-0 p-1.5 rounded border border-transparent text-txtsecondary hover:text-error hover:border-error transition-colors"
                      onclick={() => removeBackend(i)}
                    ><Trash2 size={14} /></button>
                  </div>
                  {#if showEnv}
                    <div class="px-3 pb-2 pl-12">
                      <textarea
                        bind:value={be.env}
                        onblur={saveBackendsNow}
                        rows="3"
                        spellcheck="false"
                        placeholder={"NAME=VALUE per line, set on every model launched with this backend\ne.g. GGML_CUDA_ZC=3"}
                        class="w-full rounded border {envIssues.length ? 'border-error' : 'border-card-border'} bg-surface px-2 py-1 font-mono text-xs text-txtmain placeholder:text-txtsecondary/60 focus:outline-none focus:ring-2 focus:ring-primary resize-y"
                      ></textarea>
                      {#each envIssues as issue}
                        <p class="text-micro text-error">{issue}</p>
                      {/each}
                      <p class="text-micro text-txtsecondary">A model's own variables (model editor) win over these on a shared name.</p>
                    </div>
                  {/if}
                  </div>
                {/each}
              </div>
            {/if}
          </section>
        {/each}
      </div>

      <div class="mt-3 flex items-center gap-3">
        <span class="text-micro text-txtsecondary">
          {savingBackends ? "Saving…" : backendsSaved ? "Saved - config regenerated; new paths apply on each model's next load." : "Autosaves on change; regenerates the config and hot-reloads."}
        </span>
        {#if backendsErr}
          <span class="text-micro text-error">{backendsErr}</span>
        {/if}
      </div>
      {/if}

      <!-- Prompt enhancers: the settings-wide rewrite models the image pipeline
           can delegate to. Collapsed by default like the registry above; one
           explicit Save because each write regenerates the config. -->
      <div class="mt-6">
        <div class="flex items-baseline gap-2 mb-1">
          <button
            class="flex items-baseline gap-2 text-txtsecondary hover:text-txtmain"
            onclick={() => (enhancersOpen = !enhancersOpen)}
            aria-expanded={enhancersOpen}
          >
            <h6 class="!m-0">Prompt enhancers</h6>
            <span class="text-micro">{enhancersOpen ? "▾" : "▸"}</span>
            <span class="text-micro font-mono text-txtsecondary">{enhancers.length}</span>
          </button>
          {@render hint("A prompt enhancer is a chat model that rewrites an image prompt into a more precise one before rendering. Configure it once here, then pick it per image model in that model's config editor. The playground Images tab shows an Enhance button for models that have one.")}
          <button
            type="button"
            class="btn btn--sm ml-auto shrink-0 inline-flex items-center gap-1"
            onclick={addEnhancer}
          ><Plus size={12} /> Add</button>
        </div>

        {#if enhancersOpen}
        <p class="text-[0.7rem] text-txtsecondary mb-4">
          Rows with a blank model id are dropped on save. A vision enhancer needs no separate
          projector entry: Quartermaster wires a model's mmproj on every profile of that model, so
          naming the model is enough. Its <span class="font-mono">-vision</span> id is the same
          pair with the projector held in VRAM, which encodes faster but costs the VRAM.
        </p>

        {#if enhancers.length === 0}
          <p class="px-3 py-2.5 text-[0.7rem] text-txtsecondary">None configured.</p>
        {:else}
          <div class="flex flex-col gap-3">
            {#each enhancers as e, i (i)}
              <section class="rounded-md border border-card-border bg-surface/40 p-3 flex flex-col gap-2">
                <div class="flex flex-wrap items-center gap-2">
                  <Combobox
                    bind:value={e.model} options={enhancerIdOptions} mono
                    placeholder="model id, e.g. qwen-image-2.1-pe-i2i"
                    ariaLabel="Enhancer model id"
                    class="flex-1 min-w-[16rem]"
                    inputClass="w-full text-label rounded border border-card-border bg-surface pl-2 pr-6 py-1 text-txtmain placeholder:text-txtsecondary/60 focus:outline-none focus:ring-2 focus:ring-primary"
                  />
                  <input
                    type="text" bind:value={e.name} placeholder="label (optional)"
                    class="w-44 shrink-0 rounded border border-card-border bg-surface px-2 py-1 text-txtmain placeholder:text-txtsecondary/60 focus:outline-none focus:ring-2 focus:ring-primary"
                  />
                  <label class="flex items-center gap-2 shrink-0 text-txtsecondary" use:tip={"Turn on when the enhancer should also see the reference image(s) it is rewriting."}>
                    <input type="checkbox" class="accent-primary" bind:checked={e.vision} />
                    <span class="text-micro uppercase tracking-wide">vision</span>
                  </label>
                  {#if visionMismatch(e)}
                    <span class="text-micro text-warning shrink-0" use:tip={"This model has no mmproj projector wired, so the images will be ignored. Quartermaster pairs a projector automatically when it sits beside the weights; otherwise point the model's own config editor at one."}>
                      no projector
                    </span>
                  {/if}
                  <button
                    type="button" use:tip={"Remove enhancer"} aria-label="Remove enhancer"
                    class="ml-auto shrink-0 p-1.5 rounded border border-transparent text-txtsecondary hover:text-error hover:border-error transition-colors"
                    onclick={() => removeEnhancer(i)}
                  ><Trash2 size={14} /></button>
                </div>
                <textarea
                  bind:value={e.systemPrompt} rows={6} spellcheck="false" placeholder="fixed system prompt"
                  class="w-full font-mono text-label rounded border border-card-border bg-surface px-2 py-1 text-txtmain placeholder:text-txtsecondary/60 focus:outline-none focus:ring-2 focus:ring-primary resize-y"
                ></textarea>
              </section>
            {/each}
          </div>
        {/if}

        <div class="mt-3 flex items-center justify-between gap-3">
          <span class="text-micro text-txtsecondary">Saves the whole table; regenerates the config and hot-reloads.</span>
          <span class="flex items-center gap-3">
            <span class="text-micro">
              {#if enhancersErr}
                <span class="text-error">{enhancersErr}</span>
              {:else if savingEnhancers}
                <span class="text-txtsecondary">Saving…</span>
              {:else if enhancersSaved}
                <span class="text-primary">Saved!</span>
              {/if}
            </span>
            <button class="btn btn--sm" disabled={savingEnhancers} onclick={saveEnhancers}>
              Save
            </button>
          </span>
        </div>
        {/if}
      </div>

      <!-- Manual image models: hand-wired safetensors the scan cannot
           classify. Collapsed by default like the tables above; rows the
           generate file owns are shown read-only. -->
      <div class="mt-6">
        <div class="flex items-baseline gap-2 mb-1">
          <button
            class="flex items-baseline gap-2 text-txtsecondary hover:text-txtmain"
            onclick={() => (extraOpen = !extraOpen)}
            aria-expanded={extraOpen}
          >
            <h6 class="!m-0">Manual image models</h6>
            <span class="text-micro">{extraOpen ? "▾" : "▸"}</span>
            <span class="text-micro font-mono text-txtsecondary">{extraModels.length}</span>
          </button>
          {@render hint("For image models Quartermaster cannot detect on its own, typically single-file .safetensors diffusion models that need a separate VAE and text encoder. Each row becomes a normal model entry; tune cfg, steps and offload in that model's config editor.")}
          <button
            type="button"
            class="btn btn--sm ml-auto shrink-0 inline-flex items-center gap-1 uppercase tracking-wide hover:border-primary hover:text-primary"
            onclick={addExtraModel}
          ><Plus size={12} /> Add</button>
        </div>

        {#if extraOpen}
        <p class="text-[0.7rem] text-txtsecondary mb-4">
          Use --diffusion-model for a bare DiT with separate encoders, -m for an all-in-one
          checkpoint. Rows from the generate file are read-only here, but you can remove them.
        </p>

        {#if extraModels.length === 0}
          <p class="px-3 py-2.5 text-[0.7rem] text-txtsecondary">None configured.</p>
        {:else}
          <div class="flex flex-col gap-3">
            {#each extraModels as m, i (i)}
              <section class="rounded-md border border-card-border bg-surface/40 p-3 flex flex-col gap-2">
                <div class="flex flex-wrap items-center gap-2">
                  <input
                    type="text" bind:value={m.name} placeholder="served id, e.g. my-flux-dit"
                    disabled={m.source === "file"}
                    class="flex-1 min-w-[16rem] font-mono text-label rounded border border-card-border bg-surface px-2 py-1 text-txtmain placeholder:text-txtsecondary/60 focus:outline-none focus:ring-2 focus:ring-primary"
                  />
                  {#if m.source === "file"}
                    <span class="shrink-0 text-micro text-txtsecondary">generate file</span>
                  {/if}
                  <select
                    bind:value={m.modelFlag} disabled={m.source === "file"}
                    aria-label="Model flag"
                    class="shrink-0 rounded border border-card-border bg-surface px-2 py-1 text-label text-txtmain focus:outline-none focus:ring-2 focus:ring-primary"
                  >
                    <option value="--diffusion-model">--diffusion-model</option>
                    <option value="-m">all-in-one (-m)</option>
                  </select>
                  <button
                    type="button"
                    use:tip={m.source === "file" ? "Remove model. It stays in quartermaster-generate.yaml but is no longer served; add a row with the same name to bring it back." : "Remove model"}
                    aria-label="Remove model"
                    class="ml-auto shrink-0 p-1.5 rounded border border-transparent text-txtsecondary hover:text-error hover:border-error transition-colors"
                    onclick={() => removeExtraModel(i)}
                  ><Trash2 size={14} /></button>
                </div>

                <div class="grid grid-cols-[6rem_1fr_auto] gap-2 items-center">
                  {#each EXTRA_PATH_FIELDS as [field, label] (field)}
                    <span class="text-micro text-txtsecondary">{label}</span>
                    <input
                      type="text" bind:value={m[field]} disabled={m.source === "file"} aria-label={label}
                      class="w-full font-mono text-label rounded border border-card-border bg-surface px-2 py-1 text-txtmain placeholder:text-txtsecondary/60 focus:outline-none focus:ring-2 focus:ring-primary"
                    />
                    {#if m.source === "file"}
                      <span></span>
                    {:else}
                      <button type="button" class="btn btn--sm" onclick={() => browse(i, field)}>Browse</button>
                    {/if}
                  {/each}
                </div>
              </section>
            {/each}
          </div>
        {/if}

        <div class="mt-3 flex items-center justify-between gap-3">
          <span class="text-micro text-txtsecondary">Saves the whole table; regenerates the config and hot-reloads.</span>
          <span class="flex items-center gap-3">
            <span class="text-micro">
              {#if extraErr}
                <span class="text-error">{extraErr}</span>
              {:else if savingExtra}
                <span class="text-txtsecondary">Saving…</span>
              {:else if extraSaved}
                <span class="text-primary">Saved!</span>
              {/if}
            </span>
            <button class="btn btn--sm" disabled={savingExtra} onclick={saveExtra}>
              Save
            </button>
          </span>
        </div>
        {/if}
      </div>

      <div class="mt-6">
        <div class="flex items-baseline gap-2 mb-1">
          <h6>LoRA folder</h6>
          {@render hint("The fallback LoRA folder for every category that has no folder of its own on the Models page. For image and video it is handed to the backend as --lora-model-dir, the folder it lists and each request picks from. For text models it is only a base path: llama.cpp names each adapter at launch, so the adapters themselves are attached per model in the config editor, and a bare filename there resolves against this folder. Highest wins: a per-model LoRA folder in the model config editor, then the per-category folder on the Models page, then this value, then each model's own folder, which is the default.")}
        </div>
        <div class="flex items-center gap-2 max-w-2xl">
          <input
            type="text" bind:value={aLora} spellcheck="false" placeholder="each model's own folder"
            onblur={saveAdvanced}
            class="flex-1 font-mono text-label rounded border border-card-border bg-surface px-2 py-1 text-txtmain focus:outline-none focus:ring-2 focus:ring-primary"
          />
          <button class="btn btn--sm" onclick={browseLoraDir} use:tip={"Choose a folder"} aria-label="Browse for LoRA folder">
            <FolderOpen size={14} />
          </button>
        </div>
      </div>
    </div>
    {/if}
    </div>
</div>
