<script lang="ts">
  import UIScaleControl from "../components/UIScaleControl.svelte";
  import { tip as tooltip } from "../lib/tooltip";
  import { get } from "svelte/store";
  import {
    selectedTabStore,
    maxTokensStore,
    reasoningBudgetStore,
    webSearchStore,
    searxngUrlStore,
    searchProvidersStore,
    searchMaxPerTurnStore,
    searchThrottleMsStore,
    searchDedupeStore,
    systemPresetsStore,
    activeSystemPresetStore,
    chatTtsModelStore,
    effectiveTtsModel,
    ttsModels,
    chatTtsVoiceStore,
    setModelVoice,
    memoryStore,
    selectedModelStore,
    narrowStore,
    navOpenStore,
  } from "../stores/playground";
  import { cachedVoices, fetchVoices, hasCachedVoices, voiceLabel, voiceSubstitution } from "../lib/voices";
  import { generateSpeech } from "../lib/speechApi";
  import { models } from "../stores/api";
  import { watchFar } from "../stores/farModels";
  import {
    DEFAULT_BUILTIN_PROMPT,
    DEFAULT_SEARCH_PROMPT,
    DEFAULT_WIKI_PROMPT,
    DEFAULT_YOUTUBE_PROMPT,
    DEFAULT_CITE_PROMPT,
    PROMPT_VARS,
    type SystemPreset,
  } from "../lib/systemPrompt";
  import {
    SEARCH_PROVIDER_META,
    normalizeProviders,
    providerReady,
    searchViaChain,
    type SearchProviderCfg,
    type SearchProviderId,
  } from "../lib/webSearch";
  import { openWikiArticle } from "../stores/wiki";
  import { memories, saveMemory, deleteMemory } from "../stores/memories";
  import type { MemoryEntry } from "../lib/memoryTools";
  import { me, logout } from "../stores/playgroundAuth";
  import { themeMode } from "../stores/theme";
  import { newChatId } from "../stores/chatHistory";
  import { askConfirm } from "../lib/confirm";
  import { ArrowDown, ArrowUp, Plus, Trash2, SlidersHorizontal, Search, FileText, Pencil, BrainCircuit, RefreshCw, Square, Menu, Volume2 } from "lucide-svelte";
  import Dialog from "../components/Dialog.svelte";
  import SettingRow from "../components/SettingRow.svelte";
  import { modelTitle } from "../lib/modelName";
  import WikiModal from "../components/WikiModal.svelte";
  import ChatInterface from "../components/playground/ChatInterface.svelte";
  import Select from "../components/Select.svelte";
  import Toggle from "../components/Toggle.svelte";
  import ImageInterface from "../components/playground/ImageInterface.svelte";
  import VideoInterface from "../components/playground/VideoInterface.svelte";
  import ThreeDInterface from "../components/playground/ThreeDInterface.svelte";
  import AudioInterface from "../components/playground/AudioInterface.svelte";
  import DecisionInterface from "../components/playground/DecisionInterface.svelte";
  import SpeechInterface from "../components/playground/SpeechInterface.svelte";
  import MusicInterface from "../components/playground/MusicInterface.svelte";
  import PlaygroundSidebar, { PLACES } from "../components/playground/PlaygroundSidebar.svelte";
  import { fade } from "svelte/transition";
  import { ownsWindowRow, windowDrag } from "../lib/windowRow";

  $effect(() => watchFar());

  let showSettings = $state(false);
  // Which settings category the modal's side-nav has selected.
  type SettingsCat = "general" | "memory" | "search" | "prompt";
  let settingsCat = $state<SettingsCat>("general");
  const settingsCats: { id: SettingsCat; label: string; icon: typeof Search }[] = [
    { id: "general", label: "General", icon: SlidersHorizontal },
    { id: "memory", label: "Memory", icon: BrainCircuit },
    { id: "search", label: "Web Search", icon: Search },
    { id: "prompt", label: "System Prompt", icon: FileText },
  ];

  // --- Read-aloud voices --------------------------------------------------
  // The voice list is per TTS model and shared with the Speech tab (same pref
  // key, one person one voice). Rendered from the localStorage cache and only
  // fetched when that model is already loaded: GET /v1/audio/voices proxies to
  // tts-server, so an eager fetch would swap a model out of VRAM just because
  // someone opened Settings. The refresh button is the explicit opt-in.
  let ttsVoices = $state<string[]>([""]);
  let ttsVoicesLoading = $state(false);
  // False while the list is still the [""] placeholder — see the clamp effect.
  let ttsVoicesKnown = $state(false);

  const ttsModelReady = $derived(
    !!$effectiveTtsModel && $models.some((m) => m.id === $effectiveTtsModel && m.state === "ready"),
  );
  // Some engines' voice lists cost nothing to read: audio.cpp's is a directory
  // quartermaster serves itself, so there is no model to swap in and the "only
  // fetch when already loaded" rule above does not apply. Without this a voice
  // cloned against an idle model never reached this dropdown, which left exactly
  // one option in it and no way to pick the voice that had just been made.
  const ttsVoicesOffline = $derived(
    $models.find((m) => m.id === $effectiveTtsModel)?.capabilities?.voice_list_offline ?? false,
  );

  let lastVoiceModel: string | null = null;
  let lastVoiceFetch: string | null = null;
  $effect(() => {
    const model = $effectiveTtsModel;
    const ready = ttsModelReady;
    if (model !== lastVoiceModel) {
      lastVoiceModel = model;
      ttsVoices = cachedVoices(model);
      ttsVoicesKnown = hasCachedVoices(model);
    }
    // Fetch when the model BECOMES ready, not only when the selection changes.
    // Settings is normally opened while the TTS model is idle, and the old
    // model-changed guard then never fired again — the dropdown sat on the
    // placeholder for the rest of the session however long the model ran. Same
    // fix the Speech tab already carries.
    const key = `${model}|${ready}`;
    if (model && (ready || ttsVoicesOffline) && key !== lastVoiceFetch) {
      lastVoiceFetch = key;
      void refreshTtsVoices();
    }
  });

  // A model whose chat template declares reasoning-effort levels ignores the
  // thinking budget (the server skips it — see turns.go runLoop), so the field
  // is disabled rather than silently doing nothing.
  let hasEffortLadder = $derived(
    ($models.find((m) => m.id === $selectedModelStore)?.capabilities?.reasoning_effort ?? []).length > 0,
  );

  // Keep the stored pick inside the list, so the <select> never sits on a value
  // it can't show (a voice cloned on another model, say) while sending it.
  // Gated on ttsVoicesKnown: clamping against the [""] placeholder wipes the
  // saved voice pref for every model whose list hasn't been fetched yet. Writes
  // only the read-aloud model's own pick, never another model's.
  $effect(() => {
    if (ttsVoicesKnown && ttsVoices.length && !ttsVoices.includes($chatTtsVoiceStore)) {
      setModelVoice(get(effectiveTtsModel), ttsVoices[0]);
    }
  });

  // What actually reaches the server is safeVoice()'s answer, which is not always
  // the name in the dropdown. Say so: a silent swap and a mislabelled voice pack
  // sound identical from the outside. Depends on ttsVoices/ttsVoicesKnown so it
  // re-derives when the cache behind voiceSubstitution changes.
  const voiceSwapNote = $derived.by(() => {
    void ttsVoices;
    void ttsVoicesKnown;
    return voiceSubstitution($effectiveTtsModel, $chatTtsVoiceStore);
  });

  // Preview the selected voice. Deliberately one short sentence — the point is
  // "is this the voice I want", and every extra word is generation time on a
  // model that had to be loaded to answer at all.
  // Plain ASCII on purpose: an em dash / curly quote reaches the phonemizer as an
  // unknown token, and TTS.cpp's Kokoro runner is happy to abort on one.
  const VOICE_TEST_LINE = "Hello, this is how I will read your messages out loud.";
  let ttsTestBusy = $state(false);
  let ttsTestError = $state("");
  // Lets a second click cancel a generation that is still in flight instead of
  // being swallowed — a TTS request that has to load the model first can run for
  // tens of seconds, and an unresponsive button reads as broken.
  let ttsTestAbort: AbortController | null = null;
  // $state, not a plain let: the button swaps to Stop while it plays.
  let ttsTestAudio = $state<HTMLAudioElement | null>(null);
  // "model|voice" of whatever is playing, so a click after changing the voice
  // reads as "preview THAT one" instead of as a stop.
  let ttsTestKey = "";
  // Bumped per preview attempt; see testVoice.
  let ttsTestSeq = 0;

  function stopVoiceTest() {
    ttsTestAbort?.abort();
    ttsTestAbort = null;
    ttsTestKey = "";
    if (!ttsTestAudio) return;
    ttsTestAudio.pause();
    // A paused Audio still holds the blob URL.
    URL.revokeObjectURL(ttsTestAudio.src);
    ttsTestAudio = null;
    ttsTestKey = "";
  }

  // Only the element that is CURRENTLY the preview may clear the button state:
  // an old element's ended/error can land after the next preview started, and
  // stopping unconditionally would kill the new one.
  function finishPreview(a: HTMLAudioElement) {
    if (ttsTestAudio !== a) {
      URL.revokeObjectURL(a.src);
      return;
    }
    stopVoiceTest();
  }

  // A cancelled preview is a user action, not a failure: a fetch aborted mid-
  // flight and a play() interrupted by our own pause() both reject, and showing
  // either as red text under the picker is how "I clicked while the last one was
  // still going" turned into an error message.
  function isCancellation(e: unknown): boolean {
    if (!(e instanceof Error)) return false;
    return e.name === "AbortError" || e.message.includes("interrupted by a call to pause");
  }

  async function testVoice() {
    const model = get(effectiveTtsModel);
    if (!model) return;
    const voice = get(chatTtsVoiceStore);
    const key = `${model}|${voice}`;

    // A click while the previous preview is still generating OR still playing
    // cancels it. Same voice = stop, different voice = play that one instead.
    // Generation can run for tens of seconds when the model has to load first,
    // and the old code just swallowed clicks in that window.
    if (ttsTestBusy || ttsTestAudio) {
      const sameVoice = ttsTestKey === key;
      stopVoiceTest();
      ttsTestError = "";
      if (sameVoice) return;
    }

    // Seq guards against the aborted request's own unwinding: its catch/finally
    // run AFTER this one started and would otherwise clear busy or post an error
    // belonging to a preview nobody is waiting for.
    const seq = ++ttsTestSeq;
    const abort = new AbortController();
    ttsTestAbort = abort;
    ttsTestBusy = true;
    ttsTestKey = key;
    ttsTestError = "";
    try {
      const blob = await generateSpeech(model, VOICE_TEST_LINE, voice, abort.signal);
      if (seq !== ttsTestSeq) return; // superseded while generating
      const audio = new Audio(URL.createObjectURL(blob));
      audio.onended = () => finishPreview(audio);
      // A decode failure with no handler leaves the button stuck in Stop.
      audio.onerror = () => finishPreview(audio);
      ttsTestAudio = audio;
      await audio.play();
    } catch (e) {
      if (seq !== ttsTestSeq || isCancellation(e)) return;
      ttsTestError = e instanceof Error ? e.message : String(e);
      stopVoiceTest();
    } finally {
      if (seq === ttsTestSeq) ttsTestBusy = false;
    }
  }

  // Leaving the playground mid-preview must not leave audio playing or the blob
  // URL alive.
  $effect(() => () => stopVoiceTest());

  // A refresh asked for while one is in flight is queued, not dropped: the
  // in-flight one may be for the model the user just switched away from.
  let ttsRefetch = false;
  async function refreshTtsVoices() {
    const model = get(effectiveTtsModel);
    if (!model) return;
    if (ttsVoicesLoading) {
      ttsRefetch = true;
      return;
    }
    ttsVoicesLoading = true;
    try {
      const voices = await fetchVoices(model);
      // Another model's list: applying it would clamp this model's pick
      // against the wrong voice pack.
      if (get(effectiveTtsModel) !== model) return;
      ttsVoices = voices;
      // fetchVoices caches on success and returns DEFAULT_VOICES on failure, so
      // the cache — not the return value — is what says whether we really know.
      ttsVoicesKnown = hasCachedVoices(model);
    } finally {
      ttsVoicesLoading = false;
      if (ttsRefetch) {
        ttsRefetch = false;
        void refreshTtsVoices();
      }
    }
  }

  // --- Memory panel ------------------------------------------------------
  // The list is server-owned (the chat model writes it too), so every edit is a
  // request, not a local mutation flushed later. memEditId: null = not editing,
  // "" = composing a new one.
  let memEditId = $state<string | null>(null);
  let memDraft = $state("");
  let memBusy = $state(false);
  let memError = $state("");

  function startNewMemory() {
    memEditId = "";
    memDraft = "";
    memError = "";
  }
  function startEditMemory(m: MemoryEntry) {
    memEditId = m.id;
    memDraft = m.text;
    memError = "";
  }
  async function commitMemory() {
    const text = memDraft.trim();
    if (!text || memBusy) return;
    memBusy = true;
    memError = "";
    try {
      await saveMemory(memEditId ? { id: memEditId, text } : { text });
      memEditId = null;
      memDraft = "";
    } catch (e) {
      memError = e instanceof Error ? e.message : "could not save";
    } finally {
      memBusy = false;
    }
  }
  async function removeMemory(id: string) {
    memBusy = true;
    memError = "";
    try {
      await deleteMemory(id);
      if (memEditId === id) memEditId = null;
    } catch (e) {
      memError = e instanceof Error ? e.message : "could not delete";
    } finally {
      memBusy = false;
    }
  }
  // Dates only: a memory's usefulness is measured in weeks, and a wall-clock
  // time on every row is noise.
  function memDate(unix: number): string {
    return unix ? new Date(unix * 1000).toLocaleDateString() : "";
  }
  // Preset editor. A preset bundles the persona (content) AND its tool
  // sub-prompts (search/wiki/youtube/cite). The editor lists the sections;
  // clicking one opens a big single-section editor (openSection) with revert +
  // save. content: blank = no system prompt. tool fields: blank = shipped default.
  type SectionKey = "content" | "search" | "wiki" | "youtube" | "cite";
  const PRESET_SECTIONS = [
    { key: "content", label: "System Prompt", def: DEFAULT_BUILTIN_PROMPT, blank: "No system prompt", note: "The persona and instructions. Blank means no system prompt.", vars: true },
    { key: "search", label: "Web Search", def: DEFAULT_SEARCH_PROMPT, blank: "Shipped default", note: "Appended when Web Search is on. Blank uses the shipped default.", vars: false },
    { key: "wiki", label: "Wiki", def: DEFAULT_WIKI_PROMPT, blank: "Shipped default", note: "Appended when the help wiki tool is active (always on in chat). Blank uses the shipped default.", vars: false },
    { key: "youtube", label: "YouTube", def: DEFAULT_YOUTUBE_PROMPT, blank: "Shipped default", note: "Appended in every chat (the transcript tool is always on; YouTube search and comments ride Web Search). Blank uses the shipped default.", vars: false },
    { key: "cite", label: "Citations", def: DEFAULT_CITE_PROMPT, blank: "Shipped default", note: "Appended when a citing tool is on - how to cite [n]. Blank uses the shipped default.", vars: false },
  ] as const;
  let presetEditor = $state<null | {
    presetId: string | null; // null = new preset
    name: string;
    content: string;
    search: string; // "" = use default
    wiki: string;
    youtube: string;
    cite: string;
  }>(null);
  // Single-section editor, layered above the preset editor.
  let sectionEditor = $state<null | { key: SectionKey; value: string }>(null);
  function openSection(key: SectionKey) {
    if (!presetEditor) return;
    sectionEditor = { key, value: presetEditor[key] };
  }
  function saveSection() {
    if (!presetEditor || !sectionEditor) return;
    presetEditor[sectionEditor.key] = sectionEditor.value;
    sectionEditor = null;
  }
  function revertSection() {
    // content reverts to the shipped persona text; tool fields revert to blank
    // (which resolves to the shipped default at send time).
    if (!sectionEditor) return;
    sectionEditor.value = sectionEditor.key === "content" ? DEFAULT_BUILTIN_PROMPT : "";
  }
  function newPreset() {
    // Seed from the built-in default so users edit rather than start blank.
    presetEditor = { presetId: null, name: "", content: DEFAULT_BUILTIN_PROMPT, search: "", wiki: "", youtube: "", cite: "" };
  }
  function editPreset(p: SystemPreset) {
    presetEditor = { presetId: p.id, name: p.name, content: p.content, search: p.search ?? "", wiki: p.wiki ?? "", youtube: p.youtube ?? "", cite: p.cite ?? "" };
  }
  function savePreset() {
    if (!presetEditor) return;
    const e = presetEditor;
    const nn = (s: string) => (s.trim() === "" ? null : s); // blank tool field → default
    const fields = { name: e.name.trim() || "Untitled", content: e.content, search: nn(e.search), wiki: nn(e.wiki), youtube: nn(e.youtube), cite: nn(e.cite) };
    if (e.presetId === null) {
      const id = newChatId();
      systemPresetsStore.update((ps) => [...ps, { id, ...fields }]);
      activeSystemPresetStore.set(id); // apply the new preset immediately
    } else {
      systemPresetsStore.update((ps) => ps.map((p) => (p.id === e.presetId ? { ...p, ...fields } : p)));
    }
    presetEditor = null;
  }
  function deletePreset() {
    if (!presetEditor?.presetId) return;
    const id = presetEditor.presetId;
    systemPresetsStore.update((ps) => ps.filter((p) => p.id !== id));
    if (get(activeSystemPresetStore) === id) activeSystemPresetStore.set(null); // fall back to default
    presetEditor = null;
  }
  let showWiki = $state(false);
  let wikiArticleId = $state<string | null>(null);

  // A chat wiki-citation chip requested an article — open the Help modal to it,
  // then clear the signal so re-clicking the same chip (after close) re-triggers.
  $effect(() => {
    const id = $openWikiArticle;
    if (id) {
      wikiArticleId = id;
      showWiki = true;
      openWikiArticle.set(null);
    }
  });

  async function askLogout(): Promise<void> {
    if (await askConfirm({ title: `Log out ${$me}?`, confirmLabel: "Log out" })) void logout();
  }

  // Web-search provider chain. Local $state (not the store directly) so a
  // half-typed API key isn't PUT to the server on every keystroke; saveProviders
  // writes the whole list back. Seeded from the store once — prefs are hydrated
  // by PlaygroundApp before this component mounts.
  let providers = $state<SearchProviderCfg[]>(normalizeProviders(get(searchProvidersStore), get(searxngUrlStore)));
  let searchProbe = $state<Record<string, { state: "idle" | "testing" | "ok" | "fail"; msg: string }>>({});

  function providerMeta(id: SearchProviderId) {
    return SEARCH_PROVIDER_META.find((m) => m.id === id)!;
  }

  function saveProviders() {
    searchProvidersStore.set(providers.map((p) => ({ ...p })));
    // Keep the legacy standalone pref in step: it is what an older client and
    // the GET /api/websearch proxy still read.
    const searx = providers.find((p) => p.id === "searxng");
    if (searx?.baseUrl !== undefined) searxngUrlStore.set(searx.baseUrl);
  }

  // Order IS the failover order, so it has to be editable. Two arrow buttons
  // rather than drag-and-drop: five rows, and a drag target in a scrolling
  // settings pane is more fuss than it is worth.
  function moveProvider(i: number, dir: -1 | 1) {
    const j = i + dir;
    if (j < 0 || j >= providers.length) return;
    [providers[i], providers[j]] = [providers[j], providers[i]];
    searchProbe = {};
    saveProviders();
  }

  async function testProvider(p: SearchProviderCfg) {
    searchProbe = { ...searchProbe, [p.id]: { state: "testing", msg: "" } };
    try {
      // Test THIS row alone — a chain test would silently pass on the provider
      // below the one being configured.
      const { results } = await searchViaChain([{ ...p, enabled: true }], "test", 3);
      searchProbe = {
        ...searchProbe,
        [p.id]: { state: "ok", msg: `OK - ${results.length} result${results.length === 1 ? "" : "s"}` },
      };
    } catch (e) {
      const m = (e instanceof Error ? e.message : String(e)).trim();
      searchProbe = {
        ...searchProbe,
        [p.id]: { state: "fail", msg: /failed to fetch/i.test(m) ? "Failed - server unreachable" : m || "Failed" },
      };
    }
  }
</script>

<!-- overflow-hidden: the shell is exactly one viewport tall and every pane owns
     its own scroller, so anything that escapes (a popover, a dropdown) is a bug
     that would otherwise show up as document scrollbars on both axes. Tooltips
     and modals are `fixed` off <body>, so clipping here does not reach them. -->
<div class="relative flex h-screen overflow-hidden bg-background">
  <!-- Phones (below md): the menu is a sheet over the pane, opened by the menu
       button in each pane's header, closed by picking a row or the scrim. -->
  {#if $navOpenStore}
    <button
      class="fixed inset-0 z-40 cursor-default bg-black/50 md:hidden"
      aria-label="Close menu"
      tabindex="-1"
      onclick={() => navOpenStore.set(false)}
      transition:fade={{ duration: 150 }}
    ></button>
  {/if}
  <div
    class="shrink-0 max-md:fixed max-md:inset-y-0 max-md:left-0 max-md:z-50 max-md:transition-transform max-md:duration-200 {$navOpenStore
      ? 'max-md:translate-x-0 max-md:shadow-xl max-md:shadow-black/40'
      : 'max-md:-translate-x-full'}"
    inert={$narrowStore && !$navOpenStore}
  >
    <PlaygroundSidebar
      onHelp={() => {
        wikiArticleId = null;
        showWiki = true;
      }}
      onSettings={() => (showSettings = true)}
      onLogout={askLogout}
    />
  </div>

  <main class="relative flex min-w-0 flex-1 flex-col overflow-hidden bg-background">
    <!-- The window's top row: it draws the open tabs and its buttons here. -->
    {#if ownsWindowRow}<div class="h-11 shrink-0" use:windowDrag></div>{/if}
    <!-- Transcription and Decisions draw no PaneHeader, so on a phone they would
         have no way to reach the menu. Give them a bare band with the button. -->
    {#if $selectedTabStore === "audio" || $selectedTabStore === "decision"}
      <div class="flex h-10 shrink-0 items-center gap-2 px-2 md:hidden">
        <button class="icon-btn shrink-0" onclick={() => navOpenStore.set(true)} aria-label="Open menu">
          <Menu class="w-4 h-4" />
        </button>
        <span class="text-sm">{PLACES.find((t) => t.id === $selectedTabStore)?.label}</span>
      </div>
    {/if}
    <!-- Every pane stays mounted: a picture or a clip keeps rendering while you
         are elsewhere. -->
    <div class="relative min-h-0 flex-1">
      <div class="h-full" class:tab-hidden={$selectedTabStore !== "chat"}><ChatInterface /></div>
      <div class="h-full" class:tab-hidden={$selectedTabStore !== "images"}><ImageInterface /></div>
      <div class="h-full px-4 pb-4 max-md:px-2 max-md:pb-2" class:tab-hidden={$selectedTabStore !== "video"}><VideoInterface /></div>
      <div class="h-full px-4 pb-4 max-md:px-2 max-md:pb-2" class:tab-hidden={$selectedTabStore !== "3d"}><ThreeDInterface /></div>
      <div class="h-full" class:tab-hidden={$selectedTabStore !== "speech"}><SpeechInterface /></div>
      <div class="h-full" class:tab-hidden={$selectedTabStore !== "music"}><MusicInterface /></div>
      <div class="h-full px-4 pb-4 max-md:px-2 max-md:pb-2" class:tab-hidden={$selectedTabStore !== "audio"}><AudioInterface /></div>
      <div class="h-full px-4 pb-4 max-md:px-2 max-md:pb-2" class:tab-hidden={$selectedTabStore !== "decision"}><DecisionInterface /></div>
    </div>
  </main>
</div>

{#snippet memBox()}
  <div class="flex flex-col gap-2 rounded-2xl bg-field p-3">
    <textarea class="cfg-input min-h-20 w-full resize-y !bg-transparent !p-0" placeholder="Something worth remembering across conversations" aria-label="Memory" bind:value={memDraft}></textarea>
    <div class="flex justify-end gap-2">
      <button type="button" class="btn btn--sm" onclick={() => (memEditId = null)}>Cancel</button>
      <button type="button" class="btn btn--sm btn--primary" disabled={!memDraft.trim() || memBusy} onclick={commitMemory}>Save</button>
    </div>
  </div>
{/snippet}

{#snippet persona(on: boolean, name: string, note: string, pick: () => void, edit?: () => void)}
  <div class="flex items-center gap-1 rounded-xl pr-1.5 transition-colors {on ? 'bg-sel' : 'hover:bg-secondary'}">
    <button type="button" class="flex min-w-0 flex-1 items-center gap-3 px-3 py-2 text-left" role="radio" aria-checked={on} onclick={pick}>
      <span class="flex h-4 w-4 shrink-0 items-center justify-center rounded-full border {on ? 'border-primary' : 'border-control-border'}">{#if on}<span class="h-2 w-2 rounded-full bg-primary"></span>{/if}</span>
      <span class="min-w-0">
        <span class="block truncate">{name}</span>
        <span class="block truncate text-label text-txtsecondary">{note}</span>
      </span>
    </button>
    {#if edit}<button type="button" class="icon-btn shrink-0" onclick={edit} aria-label="Edit preset" use:tooltip={"Edit preset"}><Pencil size={15} /></button>{/if}
  </div>
{/snippet}

{#if showSettings}
  <Dialog title="Settings" width={52} height={33} tabs={settingsCats} bind:tab={settingsCat} onclose={() => (showSettings = false)}>
    <div class="cfg max-w-[34rem]">
      {#if settingsCat === "general"}
        <SettingRow as="div" label="Theme">
          <Select
            bind:value={$themeMode}
            ariaLabel="Theme"
            options={[
              { value: "system", label: "System" },
              { value: "light", label: "Light" },
              { value: "dark", label: "Dark" },
            ]}
          />
        </SettingRow>
        <SettingRow as="div" label="Interface size" help="Scales the whole interface. Ctrl+Plus, Ctrl+Minus and Ctrl+0 do the same anywhere.">
          <UIScaleControl />
        </SettingRow>
        <SettingRow label="Max tokens" flag="max_tokens" help="Cap on how long a single response can be.">
          <input type="number" min="1" class="cfg-input cfg-num tabular-nums" bind:value={$maxTokensStore} />
        </SettingRow>
        <SettingRow
          label="Thinking budget"
          off={hasEffortLadder}
          help={hasEffortLadder
            ? "Not used by this model: it has its own reasoning-effort levels, set in the chat composer. The budget cuts thinking off between rounds, which fights a level the template already sized."
            : "Max reasoning tokens before the model is forced to answer. Stops it overthinking. 0 = unlimited."}
        >
          {#if hasEffortLadder}<span class="text-label text-txtsecondary">not used by this model</span>{/if}
          <input type="number" min="0" step="500" class="cfg-input cfg-num tabular-nums" bind:value={$reasoningBudgetStore} disabled={hasEffortLadder} />
        </SettingRow>

        <!-- Hidden outright when no TTS model is installed. -->
        {#if $ttsModels.length > 0}
          <h3 class="cfg-head mt-4">Read aloud</h3>
          <!-- Bound to the EFFECTIVE model (auto-picked when nothing is chosen), so the
               row never reads "none" while the button works. -->
          <SettingRow as="div" wide label="Model" help="Speaks when you press the speaker under a reply. Loading it can evict the chat model: one GPU, one pool.">
            <Select value={$effectiveTtsModel} onchange={(v) => chatTtsModelStore.set(v)} ariaLabel="Read-aloud model" options={$ttsModels.map((m) => ({ value: m.id, label: modelTitle(m), detail: m.id }))} />
          </SettingRow>
          <SettingRow
            as="div"
            wide
            label="Voice"
            help="Remembered per model, and the same pick the Speech tab uses for that model. Refresh asks the model for the full list, including any cloned voices; on engines that keep their voices in a folder that costs nothing, on the rest it loads the model."
            foot={ttsVoices.length > 1 ? `${ttsVoices.length} voices known` : "Only this model's default voice is known: refresh to ask for the rest"}
          >
            <Select value={$chatTtsVoiceStore} onchange={(v) => setModelVoice($effectiveTtsModel, v)} ariaLabel="Voice" options={ttsVoices.map((v) => ({ value: v, label: voiceLabel(v) }))} />
            <button
              type="button"
              class="icon-btn shrink-0"
              aria-label={ttsTestAudio || ttsTestBusy ? "Stop" : "Hear this voice"}
              use:tooltip={ttsTestAudio || ttsTestBusy ? "Stop (or pick another voice to hear that one instead)" : `Hear this voice (loads the TTS model). Says: "${VOICE_TEST_LINE}"`}
              disabled={!$effectiveTtsModel}
              onclick={testVoice}
            >
              {#if ttsTestAudio || ttsTestBusy}<Square size={14} class={ttsTestBusy ? "animate-pulse" : ""} />{:else}<Volume2 size={16} />{/if}
            </button>
            <button type="button" class="icon-btn shrink-0" aria-label="Refresh voices" use:tooltip={ttsVoicesOffline ? "Refresh voices" : "Refresh voices (loads the TTS model)"} disabled={ttsVoicesLoading || !$effectiveTtsModel} onclick={refreshTtsVoices}>
              <RefreshCw size={15} class={ttsVoicesLoading ? "animate-spin" : ""} />
            </button>
          </SettingRow>
          {#if ttsTestError}<p class="cfg-note !text-error">{ttsTestError}</p>{/if}
          <!-- Without this, a substituted voice looks like a mislabelled one: the
               name stays on screen and someone else speaks. -->
          {#if voiceSwapNote}<p class="cfg-note !text-warning">{voiceSwapNote}</p>{/if}
        {/if}
      {:else if settingsCat === "memory"}
        <SettingRow label="Memory" help="Let the assistant remember lasting facts about you across conversations. It writes here when you tell it to remember something.">
          <Toggle size="sm" bind:checked={$memoryStore} />
        </SettingRow>
        <p class="cfg-note">These facts go into every chat: a short list keeps chats fast, and a wrong one is worth deleting.</p>
        {#if memError}<p class="cfg-note !text-error">{memError}</p>{/if}
        <div class="mt-2 flex flex-col gap-2">
          {#if memEditId === ""}
            {@render memBox()}
          {:else}
            <button type="button" class="btn btn--sm inline-flex items-center gap-1.5 self-start" onclick={startNewMemory}><Plus size={14} /> Add a memory</button>
          {/if}
          {#each $memories as m (m.id)}
            {#if memEditId === m.id}
              {@render memBox()}
            {:else}
              <div class="flex items-start gap-1 rounded-2xl bg-field py-2.5 pl-3.5 pr-2">
                <div class="min-w-0 flex-1">
                  <p class="whitespace-pre-wrap [overflow-wrap:anywhere]">{m.text}</p>
                  <p class="mt-0.5 text-label text-txtsecondary">{m.source === "assistant" ? "Remembered by the assistant" : "Added by you"}{memDate(m.updatedAt) ? `, ${memDate(m.updatedAt)}` : ""}</p>
                </div>
                <button type="button" class="icon-btn shrink-0" aria-label="Edit" use:tooltip={"Edit"} onclick={() => startEditMemory(m)}><Pencil size={15} /></button>
                <button type="button" class="icon-btn shrink-0 hover:!text-error" aria-label="Delete" use:tooltip={"Delete"} disabled={memBusy} onclick={() => removeMemory(m.id)}><Trash2 size={15} /></button>
              </div>
            {/if}
          {:else}
            <p class="text-label text-txtsecondary">Nothing remembered yet.</p>
          {/each}
        </div>
      {:else if settingsCat === "search"}
        <SettingRow label="Web search" help="Let the model search the web for fresh facts. Needs a model that can call tools.">
          <Toggle size="sm" bind:checked={$webSearchStore} />
        </SettingRow>
        {#if $webSearchStore}
          <SettingRow label="Max per turn" help="Cap on web searches per message. Once hit, the model must answer with what it found, which protects SearXNG from runaway agents. Shopping mode raises it to at least 12.">
            <input type="number" min="1" max="50" class="cfg-input cfg-num tabular-nums" bind:value={$searchMaxPerTurnStore} />
          </SettingRow>
          <SettingRow label="Throttle (ms)" help="Minimum gap between searches, so SearXNG's rate limiter doesn't trip. 0 = no delay.">
            <input type="number" min="0" max="10000" step="100" class="cfg-input cfg-num tabular-nums" bind:value={$searchThrottleMsStore} />
          </SettingRow>
          <SettingRow label="Dedupe queries" help="Reuse the result when the model repeats the same query within a turn, instead of searching again.">
            <Toggle size="sm" bind:checked={$searchDedupeStore} />
          </SettingRow>

          <h3
            class="cfg-head cfg-label has-tip mt-4 w-fit"
            use:tooltip={{ title: "Providers", text: "Searched in order, top first. If one times out or returns nothing, the next one is tried. Keyed providers only spend quota when the ones above them failed." }}
          >
            Providers
          </h3>
          {#if !providers.some(providerReady)}<p class="cfg-warn">No provider is set up: web search will fail on every call.</p>{/if}
          {#each providers as p, i (p.id)}
            {@const meta = providerMeta(p.id)}
            {@const probe = searchProbe[p.id]}
            {@const edited = () => (searchProbe = { ...searchProbe, [p.id]: { state: "idle", msg: "" } })}
            <div class="cfg-row">
              <Toggle size="sm" ariaLabel="Enable {meta.label}" bind:checked={p.enabled} onchange={saveProviders} />
              <span class="cfg-name ml-1">
                <span class="cfg-label has-tip {p.enabled ? '' : 'text-txtsecondary'}" use:tooltip={{ title: meta.label, text: meta.hint }}>{meta.label}</span>
                {#if p.enabled && !providerReady(p)}<span class="shrink-0 text-label text-warning" use:tooltip={"On but not set up: it is skipped, not tried."}>needs setup</span>{/if}
              </span>
              <button type="button" class="icon-btn shrink-0" onclick={() => moveProvider(i, -1)} disabled={i === 0} use:tooltip={"Try earlier"} aria-label="Move {meta.label} up"><ArrowUp size={15} /></button>
              <button type="button" class="icon-btn shrink-0" onclick={() => moveProvider(i, 1)} disabled={i === providers.length - 1} use:tooltip={"Try later"} aria-label="Move {meta.label} down"><ArrowDown size={15} /></button>
              {#if p.enabled}
                <div class="cfg-under flex flex-wrap items-center gap-1.5 pl-9">
                  {#if meta.needs === "url"}
                    <input type="text" class="cfg-input min-w-[10rem] flex-1 font-mono" placeholder="http://localhost:8888" aria-label="Address" bind:value={p.baseUrl} oninput={edited} onchange={saveProviders} />
                  {:else if meta.needs === "key" || meta.needs === "key+cx"}
                    <input type="password" autocomplete="off" class="cfg-input min-w-[10rem] flex-1" placeholder="API key" aria-label="API key" bind:value={p.key} oninput={edited} onchange={saveProviders} />
                  {/if}
                  {#if meta.needs === "key+cx"}
                    <input type="text" class="cfg-input min-w-[10rem] flex-1" placeholder="Search engine id (cx)" aria-label="Search engine id" bind:value={p.cx} oninput={edited} onchange={saveProviders} />
                  {/if}
                  <button type="button" class="btn btn--sm shrink-0" onclick={() => testProvider(p)} disabled={probe?.state === "testing" || !providerReady(p)} use:tooltip={"Run one query against this provider only"}>{probe?.state === "testing" ? "Testing…" : "Test"}</button>
                  {#if probe?.state === "ok"}
                    <span class="min-w-0 truncate text-label text-success">{probe.msg}</span>
                  {:else if probe?.state === "fail"}
                    <span class="min-w-0 truncate text-label text-error" use:tooltip={probe.msg}>{probe.msg}</span>
                  {:else if meta.signupUrl}
                    <a class="text-label text-txtsecondary underline hover:text-primary" href={meta.signupUrl} target="_blank" rel="noopener noreferrer">Get a key</a>
                  {/if}
                </div>
              {/if}
            </div>
          {/each}
        {/if}
      {:else if settingsCat === "prompt"}
        <h3
          class="cfg-head cfg-label has-tip w-fit"
          use:tooltip={{ title: "System prompt", text: "The standing persona at the start of every chat. Instructions for tools and citations are still added when search or help are on. Each preset has its own versions of those; the built-in ones stay as shipped." }}
        >
          System prompt
        </h3>
        <div class="mt-1 flex flex-col gap-0.5" role="radiogroup" aria-label="System prompt">
          {@render persona($activeSystemPresetStore === null, "Built-in default", "Quartermaster's shipped persona.", () => activeSystemPresetStore.set(null))}
          {#each $systemPresetsStore as p (p.id)}
            {@render persona($activeSystemPresetStore === p.id, p.name || "Untitled", p.content.trim() || "Empty: no system prompt.", () => activeSystemPresetStore.set(p.id), () => editPreset(p))}
          {/each}
          {@render persona($activeSystemPresetStore === "", "None", "No system prompt at all.", () => activeSystemPresetStore.set(""))}
        </div>
        <button type="button" class="btn btn--sm mt-3 inline-flex items-center gap-1.5" onclick={newPreset}><Plus size={14} /> New preset</button>
      {/if}
    </div>
  </Dialog>
{/if}

<!-- A preset: the persona and its tool instructions. A blank one uses the default. -->
{#if presetEditor}
  {@const ed = presetEditor}
  <Dialog title={ed.presetId === null ? "New preset" : "Edit preset"} width={42} onclose={() => (presetEditor = null)}>
    <input class="cfg-input min-h-9 w-full" placeholder="Name, e.g. Terse Rust expert" aria-label="Preset name" bind:value={presetEditor.name} />
    <p class="cfg-note mt-2">Instructions for a tool are added after the system prompt only while that tool is on.</p>
    <div class="flex flex-col gap-1.5">
      {#each PRESET_SECTIONS as sec (sec.key)}
        {@const val = ed[sec.key]}
        <button type="button" onclick={() => openSection(sec.key)} class="flex w-full items-center gap-3 rounded-xl bg-field px-3.5 py-2.5 text-left transition-colors hover:bg-secondary-hover">
          <span class="min-w-0 flex-1">
            <span class="font-medium" use:tooltip={sec.note}>{sec.label}</span>
            <span class="block truncate text-label text-txtsecondary">{val.trim() ? val : sec.blank}</span>
          </span>
          <Pencil size={15} class="shrink-0 text-txtsecondary" />
        </button>
      {/each}
    </div>
    {#snippet foot()}
      {#if ed.presetId !== null}<button class="btn btn--danger-hover mr-auto" onclick={deletePreset}>Delete</button>{/if}
      <button class="btn" onclick={() => (presetEditor = null)}>Cancel</button>
      <button class="btn btn--primary" onclick={savePreset}>Save</button>
    {/snippet}
  </Dialog>
{/if}

<!-- One section of a preset, in front of it. -->
{#if sectionEditor}
  {@const sec = PRESET_SECTIONS.find((s) => s.key === sectionEditor?.key)}
  <Dialog title={sec?.label ?? ""} width={48} height={40} bare onclose={() => (sectionEditor = null)}>
    <div class="flex min-h-0 flex-1 flex-col px-5">
      <p class="cfg-note !pt-0">{sec?.note}</p>
      <textarea
        class="cfg-input pretty-scroll min-h-0 w-full flex-1 resize-none !rounded-2xl !px-4 !py-3 !text-sm leading-relaxed"
        placeholder={sectionEditor.key === "content" ? "Leave empty for no system prompt" : "Default: " + (sec?.def ?? "")}
        aria-label={sec?.label}
        bind:value={sectionEditor.value}
      ></textarea>
      {#if sec?.vars}
        <p class="cfg-note">
          Replaced when the prompt is sent:
          {#each PROMPT_VARS as v, i (v)}<code class="text-txtmain">{v}</code>{i < PROMPT_VARS.length - 1 ? ", " : ""}{/each}
        </p>
      {/if}
    </div>
    {#snippet foot()}
      <button class="btn mr-auto" onclick={revertSection}>Revert to default</button>
      <button class="btn" onclick={() => (sectionEditor = null)}>Cancel</button>
      <button class="btn btn--primary" onclick={saveSection}>Save</button>
    {/snippet}
  </Dialog>
{/if}

<WikiModal bind:open={showWiki} articleId={wikiArticleId} />

<style>
  .tab-hidden {
    display: none;
  }
</style>
