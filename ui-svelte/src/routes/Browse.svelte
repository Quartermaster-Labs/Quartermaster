<script lang="ts">
  import { tip } from "../lib/tooltip";
  // Model browser: browse a hub, read the repo, pick a file, download it into
  // the models folder. On completion the server regenerates the config and
  // hot-reloads, so the model appears in the Models table without a restart.
  import { onMount, onDestroy, tick } from "svelte";
  import { AlertTriangle, Check, Download, Lock, RefreshCw, Search, SlidersHorizontal, X } from "lucide-svelte";
  import PageTabs from "../components/PageTabs.svelte";
  import PageTop from "../components/PageTop.svelte";
  import HubAvatar from "../components/HubAvatar.svelte";
  import AudioCppDetail from "../components/AudioCppDetail.svelte";
  import { hubJobs, refreshHubJobs, isRunningJob } from "../stores/hubJobs";
  import {
    getHubSources,
    searchHub,
    getHubModel,
    startHubDownload,
    getHubCompanions,
    groupFiles,
    verdictFor,
    estimateHubFiles,
    humanBytes,
    humanCount,
    humanCtx,
    revealFolder,
    MAX_PARAMS_B,
    TRENDY_DAYS,
    HubApiError,
    getAudioCppCatalog,
    type AudioCppFamily,
    type HubModel,
    type HubDetail,
    type FileOption,
    type FitVerdict,
    type HubEstimate,
    type HubCompanion,
    type HubCompanions,
  } from "../lib/hubApi";
  import Toggle from "../components/Toggle.svelte";
  import FolderBrowserModal from "../components/FolderBrowserModal.svelte";
  import LogSlider from "../components/LogSlider.svelte";
  import {
    SIZE_STOPS,
    DOWNLOAD_STOPS,
    AGE_STOPS,
    capValue,
    capStop,
    fmtParamsStop,
    fmtDownloadsStop,
    fmtAgeStop,
  } from "../lib/logScale";
  import { renderModelCard } from "../lib/hubMarkdown";
  import { MODEL_CATEGORIES, type ModelCategory } from "../lib/modelUtils";
  import { link } from "svelte-spa-router";
  import { bestFile, isHelper, repoTitle, shortFile } from "../lib/bestFile";
  import { gbText } from "../lib/cards";
  import { capital } from "../lib/when";
  import { getSettings } from "../stores/api";

  let query = $state("");
  let sort = $state("downloads");
  // Category tab, same ids as the Models page plus "any". "llm" is the default
  // because it is what the other kinds are a minority of.
  let kind = $state<BrowseCategory>("llm");
  let results = $state<HubModel[]>([]);
  let selected = $state<HubDetail | null>(null);
  let modelsRoot = $state("");
  // Whether the SERVER can open a file manager for this browser. False on a
  // headless host or from a remote machine, where the button browses the tree
  // in-app instead of shelling out into a void (issue #66).
  let canReveal = $state(true);
  let folderOpen = $state(false);
  let targetVramGB = $state(0);
  let available = $state(true);
  let searching = $state(false);
  let loadingModel = $state(false);
  let err = $state<string | null>(null);
  let searched = $state(false);
  let showFilters = $state(false);
  // Real header-derived sizings for the open repo, keyed by file group. Empty
  // until they land; a row falls back to the size-only verdict meanwhile.
  let estimates = $state<Record<string, HubEstimate>>({});
  // What an image DiT in the open repo needs beside itself (VAE, text encoder,
  // tokenizer), per the server's own resolveComponents run against what is on
  // disk. null = not an image repo, or not asked yet.
  let companions = $state<HubCompanions | null>(null);
  // The opt-out. On by default: a DiT without its encoder is a model that loads
  // and then fails every render, which nobody wants by accident. Sticky across
  // repos, like showAllFiles, because it is a way of working.
  let withCompanions = $state(true);

  // Two kinds of filter in one menu, and the difference matters. `maxParamsB`
  // and `trendy` are HUB-side (the search is re-run; see searchFilters/capParams
  // /capAge in internal/hub/hf.go) — narrowing locally would leave a page nearly
  // empty. `minDownloads`/`maxAgeDays` are applied to the page already fetched,
  // because the hub has no filter for either and re-asking would change nothing.
  interface HubFilters {
    maxParamsB: number; // 0 = no cap
    minDownloads: number;
    maxAgeDays: number; // 0 = any age
    // Trendy keeps only repos CREATED in the last TRENDY_DAYS. Judged on the
    // creation date, not the last edit: a two-year-old repo whose README moved
    // yesterday is not a new release, which is what `maxAgeDays` above answers.
    trendy: boolean;
  }
  // Only the size cap defaults ON, because an unfiltered top-downloads page is
  // mostly frontier-size repos this box can't run, which buries everything it
  // can. Trendy does NOT: it answers "what came out recently", which is a
  // question the user has to ask, and defaulting it on silently hid every
  // established model — the common case is searching for a specific repo by
  // name, and those are nearly always older than the window.
  const DEFAULT_FILTERS: HubFilters = { maxParamsB: MAX_PARAMS_B, minDownloads: 0, maxAgeDays: 0, trendy: false };
  let filters = $state<HubFilters>({ ...DEFAULT_FILTERS });

  // Page size, not a result cap: the list keeps loading as it is scrolled, so
  // this is only how much arrives per round trip. It is not a user-facing knob
  // for that reason — "show me 100" and "show me everything" are the same
  // request once scrolling loads more.
  const PAGE_SIZE = 30;
  // How many pages one scroll trigger may pull before giving up. A page can be
  // emptied entirely by the server-side caps or the local ones, which leaves the
  // list unchanged, fires no further scroll event, and would otherwise stall.
  const MAX_AUTO_PAGES = 3;

  let nextSkip = $state(0);
  let hasMore = $state(false);
  let loadingMore = $state(false);
  // Bumped by every fresh search, so a page still in flight from the previous
  // query cannot append its rows onto the new list.
  let searchSeq = 0;
  let resultsEl = $state<HTMLDivElement | null>(null);

  const filterCount = $derived(
    (Object.keys(DEFAULT_FILTERS) as (keyof HubFilters)[]).filter((k) => filters[k] !== DEFAULT_FILTERS[k]).length
  );

  // Hub-side fields need a re-search; the rest re-filter what is already here.
  function setFilter<K extends keyof HubFilters>(k: K, v: HubFilters[K]): void {
    if (filters[k] === v) return;
    filters = { ...filters, [k]: v };
    if (k === "maxParamsB" || k === "trendy") runSearch();
  }

  function resetFilters(): void {
    filters = { ...DEFAULT_FILTERS };
    runSearch();
  }

  // The locally-applied half of the filter menu. An unknown value is KEPT, the
  // same posture as the name-derived size cap: hiding a repo because its author
  // published no date is worse than showing one that may be stale.
  const shown = $derived(
    results.filter((m) => {
      if (filters.minDownloads && (m.downloads ?? 0) < filters.minDownloads) return false;
      if (filters.maxAgeDays) {
        const d = ageDays(m.updated);
        if (d !== null && d > filters.maxAgeDays) return false;
      }
      return true;
    })
  );

  // Every file the repo has, then the two halves of it. The server lists the
  // whole repo now (hub.MarkSelection): the loadable files are the picker, and
  // the rest is there so a repo whose sibling files this project doesn't know
  // about yet — an external VAE, a text encoder — can still be assembled
  // without leaving for a browser.
  const allFiles = $derived<FileOption[]>(selected ? groupFiles(selected.files) : []);
  const loadableFiles = $derived(allFiles.filter((o) => !o.aux));
  // Sticky across repos on purpose: it is a way of working ("I assemble these
  // by hand"), not a property of the repo that happens to be open.
  let showAllFiles = $state(false);
  // Models first; what only goes with one after them.
  const repoFiles = $derived(
    (showAllFiles ? allFiles : loadableFiles).slice().sort((a, b) => Number(a.aux) - Number(b.aux) || Number(a.projector || isHelper(a)) - Number(b.projector || isHelper(b))),
  );
  // The card is sanitized third-party HTML (see hubMarkdown.ts) and rendering
  // it is not free, so it is derived once per repo rather than per re-render.
  const cardHTML = $derived(selected?.readme ? renderModelCard(selected.readme, selected.id) : "");
  // Jobs are in a store, not local state: a pull outlives this page. This page
  // only asks what the open repo already has in flight — monitoring downloads is
  // the status rail's Downloads menu, which is the one place that draws them.
  //
  // Every path this repo is currently pulling. A second pick is no longer
  // refused (the manager queues it), so what a row needs to know is whether IT
  // is already on the way, not whether the repo is busy with something else.
  const inFlight = $derived(
    new Set(
      $hubJobs
        .filter((j) => isRunningJob(j) && j.repo === selected?.id)
        .flatMap((j) => j.files.map((f) => f.path))
    )
  );
  // A repo with a queue: the button still works, it just says where the pick
  // lands. Counted per repo, not globally — different repos run in parallel.
  const busyRepo = $derived($hubJobs.some((j) => isRunningJob(j) && j.repo === selected?.id));

  // The server's states, overlaid with what the job list has learned since:
  // a companion queued a moment ago is "downloading", and one whose job has
  // finished is "local", without re-asking the server on every poll.
  const companionRows = $derived<HubCompanion[]>(
    (companions?.companions ?? []).map((c) => {
      if (c.state === "local" || c.state === "unavailable") return c;
      const jobs = $hubJobs.filter((j) => j.repo === c.repo && j.files.some((f) => f.path === c.path));
      if (jobs.some((j) => j.phase === "done")) return { ...c, state: "local" };
      if (jobs.some((j) => isRunningJob(j) || j.phase === "paused")) return { ...c, state: "downloading" };
      return c;
    })
  );
  const companionsNeeded = $derived(companionRows.filter((c) => c.state === "needed"));
  const companionsNeededBytes = $derived(companionsNeeded.reduce((n, c) => n + (c.sizeBytes || 0), 0));

  // A finished pull changes what is on disk, and the "downloaded" badge is read
  // off disk — so the open repo has to be re-read once its job lands, or the row
  // that just finished keeps offering the download until the page is reopened.
  // Guarded by a signature rather than by the effect's own dependencies: the
  // re-read reassigns `selected`, which would otherwise re-trigger it forever.
  let lastDoneSig = "";
  $effect(() => {
    const id = selected?.id;
    const sig = $hubJobs
      .filter((j) => j.repo === id && j.phase === "done")
      .map((j) => j.id)
      .join(",");
    const key = id + "|" + sig;
    if (!id || key === lastDoneSig) return;
    const first = lastDoneSig === "" || !lastDoneSig.startsWith(id + "|");
    lastDoneSig = key;
    // Opening a repo that already had finished jobs is not a change: the detail
    // it was opened with already carries their files as local.
    if (!first && sig) void reloadSelected(id);
  });

  // Same idea for the audio.cpp rows, but keyed on the whole queue draining
  // rather than on one repo: every family shares a handful of repos, so "a job
  // for this repo finished" says nothing about which package it was.
  let audioRunning = $derived($hubJobs.filter(isRunningJob).length);
  let wasAudioRunning = $state(0);
  $effect(() => {
    const now = audioRunning;
    if (wasAudioRunning > 0 && now === 0 && audioFams.length) void loadAudioCpp();
    wasAudioRunning = now;
  });

  // The footer note is news about a pull that just landed, not a state: the
  // server keeps finished jobs in its list (the Downloads menu reads them as
  // history), so a bare "any done job" stayed true until twenty newer jobs
  // pushed it out — which pinned the note to the page. "News" has a shelf
  // life: the job's finished timestamp decides it. The flag arms one timer per
  // newly completed job (the signature re-keys it), which is what makes the
  // note leave on its own. The timer, not the derived, does the hiding: after
  // the last job lands the store stops polling, so a pure time check would
  // freeze mid-window and stick again.
  const DONE_REMINDER_MS = 15 * 60 * 1000;
  const freshDoneSig = $derived(
    $hubJobs
      .filter((j) => j.phase === "done" && j.finished && Date.now() - Date.parse(j.finished) < DONE_REMINDER_MS)
      .map((j) => j.id)
      .join(",")
  );
  let finishedVisible = $state(false);
  $effect(() => {
    const sig = freshDoneSig;
    if (!sig) {
      finishedVisible = false;
      return;
    }
    finishedVisible = true;
    const t = setTimeout(() => (finishedVisible = false), DONE_REMINDER_MS);
    return () => clearTimeout(t);
  });
  // The X means "seen it": the timer only re-arms when the signature changes,
  // i.e. when a NEW job completes, so dismissing doesn't hide the next
  // completion, and a dismissal isn't re-shown by the same news re-ticking.
  function dismissDone(): void {
    finishedVisible = false;
  }

  // Re-read the open repo in place: same id, no spinner, and the estimates the
  // sizer already filled in are kept.
  async function reloadSelected(id: string): Promise<void> {
    try {
      const det = await getHubModel(id, selected?.source);
      if (selected?.id === id) selected = det;
    } catch {
      // The row keeps the state it had; the next open re-reads anyway.
    }
  }

  // What the row's button does. "stale" outranks "local": the set is on disk,
  // but the repo has replaced it under the same name, so the row is actionable
  // rather than finished — that case used to render as a disabled tick and the
  // only way to get the new revision was to rename or delete the file by hand.
  // "local" still wins over "downloading": a set already on disk is done
  // regardless of what else is in flight.
  function rowState(opt: FileOption): "local" | "stale" | "downloading" | "ready" {
    if (opt.stale) return "stale";
    if (opt.local) return "local";
    if (opt.files.some((f) => inFlight.has(f.path))) return "downloading";
    return "ready";
  }

  // The Models page's categories plus "All". Most tabs pair `gguf` with one of
  // the hub's pipeline tags (see searchFilters in internal/hub/hf.go), so a repo
  // tagged with something else — or with nothing — is invisible in all of them;
  // "All" drops the filter entirely and is how you find it. The cost is honest:
  // it also lists repos carrying no file we can load, which open with "this repo
  // carries no loadable files". The 3D tab pairs no gguf tag at all: the models
  // it exists for are component sets (safetensors plus json manifests).
  type BrowseCategory = ModelCategory | "any";
  const BROWSE_CATEGORIES: { id: BrowseCategory; label: string }[] = [{ id: "any", label: "All" }, ...MODEL_CATEGORIES];

  const SORTS = [
    { id: "downloads", label: "Popular" },
    { id: "likes", label: "Liked" },
    { id: "modified", label: "Newest" },
  ];

  onMount(async () => {
    try {
      const s = await getHubSources();
      modelsRoot = s.modelsRoot;
      canReveal = s.canReveal !== false;
    } catch (e) {
      // 501 is the one case where the feature genuinely isn't in this build;
      // anything else is a fault the user needs to see rather than a blank tab.
      if (e instanceof HubApiError && e.status === 501) {
        available = false;
        return;
      }
      err = e instanceof Error ? e.message : String(e);
    }
    try {
      targetVramGB = (await getSettings()).targetVramGB || 0;
    } catch {
      // Without a VRAM target the picker simply shows no fit verdict.
    }
    await refreshHubJobs();
    // Not awaited: it is extra rows on two of the ten tabs, and the hub search
    // below should not wait on a local directory read of the installed backend.
    void loadAudioCpp();
    // Land on something to look at. An empty query is a valid search — the hub
    // answers it with its own top-by-downloads listing — so the page opens as a
    // browser rather than as an empty box demanding a query first.
    await runSearch();
  });

  // The shared half of every search — one page, whatever the current knobs say.
  function fetchPage(skip: number) {
    return searchHub({
      q: query.trim(),
      sort,
      kind,
      maxParamsB: filters.maxParamsB,
      maxAgeDays: filters.trendy ? TRENDY_DAYS : 0,
      limit: PAGE_SIZE,
      skip,
    });
  }

  // Every tab switch used to be a fresh round trip AND a page walk: runSearch
  // asks the hub, then fillViewport pages up to MAX_AUTO_PAGES more times to
  // overflow the pane, all sequential, all while the PREVIOUS tab's rows are
  // still on screen (the list is only replaced once the answer lands). On a
  // sparse category that is four hub requests before the page changes, which is
  // why moving between tabs felt like the page was catching up with the click.
  //
  // So a tab keeps what it found. The snapshot is the whole list the user had
  // scrolled up, not just its first page, plus where they were in it. Keyed by
  // everything that changes the answer, so a filter change is a different list
  // rather than a stale one.
  const SEARCH_CACHE_MS = 5 * 60_000;
  interface SearchSnapshot {
    models: HubModel[];
    nextSkip: number;
    hasMore: boolean;
    scrollTop: number;
    at: number;
  }
  const searchCache = new Map<string, SearchSnapshot>();

  function searchKey(): string {
    return [kind, query.trim(), sort, filters.maxParamsB, filters.trendy ? 1 : 0].join("|");
  }

  // Called after anything that changes the list, and before leaving a tab: the
  // scroll position is only knowable while the list is still mounted.
  function snapshot(): void {
    if (!searched) return;
    searchCache.set(searchKey(), {
      models: results,
      nextSkip,
      hasMore,
      scrollTop: resultsEl?.scrollTop ?? 0,
      at: searchCache.get(searchKey())?.at ?? Date.now(),
    });
  }

  // No "already searching, skip this one" guard: since the box searches as it is
  // typed, a search starting while one is in flight is the NORMAL case, and
  // dropping it would leave the list showing an older query's results. `searchSeq`
  // is what makes that safe — only the newest response is allowed to land, and
  // only it may clear the spinner.
  // force is the refresh button: the same question asked again on purpose.
  async function runSearch(force = false): Promise<void> {
    clearTimeout(typeTimer);
    lastSearched = query.trim();
    const key = searchKey();
    const hit = force ? undefined : searchCache.get(key);
    if (hit && Date.now() - hit.at < SEARCH_CACHE_MS) {
      // Bump the sequence so an older search still in flight cannot overwrite
      // the list we just restored.
      searchSeq++;
      results = hit.models;
      nextSkip = hit.nextSkip;
      hasMore = hit.hasMore;
      searched = true;
      searching = false;
      err = null;
      void tick().then(() => {
        if (resultsEl) resultsEl.scrollTop = hit.scrollTop;
      });
      return;
    }
    searching = true;
    err = null;
    const seq = ++searchSeq;
    try {
      const page = await fetchPage(0);
      if (seq !== searchSeq) return;
      results = page.models;
      nextSkip = page.nextSkip;
      hasMore = page.hasMore;
      searched = true;
      selected = null;
      if (resultsEl) resultsEl.scrollTop = 0;
      searchCache.set(key, { models: results, nextSkip, hasMore, scrollTop: 0, at: Date.now() });
      void fillViewport();
    } catch (e) {
      if (seq === searchSeq) err = e instanceof Error ? e.message : String(e);
    } finally {
      if (seq === searchSeq) searching = false;
    }
  }

  // Search as the box is typed. Debounced because every run is a round trip to
  // the hub and a per-keystroke one would be rate-limited long before it was
  // useful — 300ms is under the gap between words but over the gap between
  // letters, so a normal phrase costs one search rather than a dozen.
  const TYPE_DEBOUNCE_MS = 300;
  let typeTimer: ReturnType<typeof setTimeout> | undefined;
  // What the visible list is a search FOR. Guards the case where the typing
  // settles back on the text already searched — deleting a stray character and
  // retyping it should not re-ask the hub the same question.
  let lastSearched = "";

  function onQueryInput(): void {
    clearTimeout(typeTimer);
    if (query.trim() === lastSearched) return;
    typeTimer = setTimeout(runSearch, TYPE_DEBOUNCE_MS);
  }

  onDestroy(() => clearTimeout(typeTimer));

  // Load the next page and append it. Dedup by id because the hub's ordering is
  // not stable enough to guarantee a `skip` window never overlaps the last one,
  // and a duplicate id would break the keyed `{#each}`.
  async function loadMore(): Promise<void> {
    if (searching || loadingMore || !hasMore) return;
    loadingMore = true;
    const seq = searchSeq;
    try {
      for (let i = 0; i < MAX_AUTO_PAGES; i++) {
        const page = await fetchPage(nextSkip);
        if (seq !== searchSeq) return;
        nextSkip = page.nextSkip;
        hasMore = page.hasMore;
        const seen = new Set(results.map((m) => m.id));
        const fresh = page.models.filter((m) => !seen.has(m.id));
        if (fresh.length) {
          results = [...results, ...fresh];
          snapshot();
          break;
        }
        if (!hasMore) break;
      }
    } catch (e) {
      if (seq === searchSeq) err = e instanceof Error ? e.message : String(e);
    } finally {
      loadingMore = false;
    }
    if (seq === searchSeq) void fillViewport();
  }

  // A list too short to scroll can never ask for more, and the filters can make
  // one out of a full page — so top it up until it overflows its pane or the hub
  // runs out. Every round consumes hub rows, so this terminates.
  async function fillViewport(): Promise<void> {
    await tick();
    if (!hasMore || loadingMore || !resultsEl) return;
    if (resultsEl.scrollHeight <= resultsEl.clientHeight + 8) await loadMore();
  }

  function onResultsScroll(): void {
    if (!resultsEl) return;
    // Near the bottom, not at it: the next page should be arriving by the time
    // the last row is read.
    if (resultsEl.scrollHeight - resultsEl.scrollTop - resultsEl.clientHeight < 240) void loadMore();
  }

  // audio.cpp models live in the ordinary TTS and Transcribe tabs, not in a tab
  // of their own: it is one more place a speech model comes from, and splitting
  // the page by ENGINE would make the user know which engine a model is for
  // before they can look for it. They cannot be hub search results, though -
  // ~70 families are published into a handful of shared GGUF repos, so the hub
  // answers with hundreds of loose file names and nothing saying which family a
  // name belongs to. The server serves the catalog the installed backend ships
  // instead (GET /api/hub/audiocpp), and these rows are prepended to the list.
  let audioFams = $state<AudioCppFamily[]>([]);
  let selectedAudio = $state<AudioCppFamily | null>(null);

  // ---- The open model -------------------------------------------------------------
  let loadingId = $state("");
  let part = $state<"files" | "about">("files");
  const opened = $derived(!!selected || !!selectedAudio || loadingModel);
  const pickOf = $derived(selected ? bestFile(allFiles, estimates, targetVramGB, selected.name) : undefined);
  const best = $derived(pickOf?.file);
  // The bars leave room past the line for what does not fit, and no more: one huge
  // file would press the others flat.
  const barScale = $derived(Math.max(1, Math.min(targetVramGB * 1.5, Math.max(targetVramGB * 1.1, ...repoFiles.map((f) => f.sizeBytes / 2 ** 30)))));
  const sizeText = (bytes: number): string => (bytes >= 2 ** 30 / 20 ? gbText(bytes / 2 ** 30) : humanBytes(bytes));

  // Opening and closing change how many columns the list has, so the row that was
  // clicked would be somewhere else.
  function showOpen(): void {
    const key = selectedAudio ? `audio:${selectedAudio.family}` : loadingId || selected?.id;
    void tick().then(() => key && resultsEl?.querySelector(`[data-row="${CSS.escape(key)}"]`)?.scrollIntoView({ block: "center" }));
  }
  function closeOpen(): void {
    const key = selectedAudio ? `audio:${selectedAudio.family}` : selected?.id;
    selected = null;
    selectedAudio = null;
    loadingId = "";
    loadingModel = false;
    void tick().then(() => {
      if (key) resultsEl?.querySelector(`[data-row="${CSS.escape(key)}"]`)?.scrollIntoView({ block: "center" });
      void fillViewport();
    });
  }

  async function loadAudioCpp(): Promise<void> {
    try {
      const c = await getAudioCppCatalog();
      audioFams = c.families;
      // Keep the open family's package rows in step with what just landed on
      // disk; matching by id because the reload replaces every object.
      if (selectedAudio) selectedAudio = audioFams.find((f) => f.family === selectedAudio?.family) ?? null;
    } catch {
      // Not installed, too old to ship a catalog, or a build without the model
      // browser: all of them mean "no extra rows", and none of them is a reason
      // to put an error over a working hub search.
      audioFams = [];
    }
  }

  // The tab decides which task is on show. audio.cpp's own word for
  // transcription is "asr", which is also what the server annotates with.
  const audioTask = $derived(kind === "tts" ? "tts" : kind === "transcribe" ? "asr" : "");
  const audioShown = $derived(
    audioTask === ""
      ? []
      : audioFams.filter((f) => {
          if (f.task !== audioTask) return false;
          const q = query.trim().toLowerCase();
          if (!q) return true;
          return (
            f.displayName.toLowerCase().includes(q) ||
            f.family.toLowerCase().includes(q) ||
            (f.description ?? "").toLowerCase().includes(q) ||
            (f.languages ?? []).some((l) => l.toLowerCase() === q)
          );
        })
  );

  // A family is published by whoever owns the repo its files come from, which
  // is what makes the avatar and the author line work the same as every other
  // row: these are ordinary Hugging Face repos, just curated ones.
  function audioAuthor(f: AudioCppFamily): string {
    return (f.packages[0]?.repo ?? "").split("/")[0] ?? "";
  }

  // The size the row shows is the RECOMMENDED build's, the one the server sorts
  // first - the same promise the repo rows make, where the badge describes what
  // you would most likely take rather than every file in the repo.
  function audioSize(f: AudioCppFamily): number {
    return f.packages[0]?.sizeBytes ?? 0;
  }

  // One button, two meanings. On the box itself it hands the folder to the OS
  // file manager, which is what a local user wants; anywhere else that is a
  // no-op at best, so the same click opens the in-app listing. The 409 retry
  // covers the gap between the two: canReveal was read once at mount, and a
  // reverse proxy or a reload can move this session to the other side of it.
  async function openModelsFolder(): Promise<void> {
    err = null;
    if (!canReveal) {
      folderOpen = true;
      return;
    }
    try {
      await revealFolder();
    } catch (e) {
      if (e instanceof HubApiError && e.status === 409) {
        canReveal = false;
        folderOpen = true;
        return;
      }
      err = e instanceof Error ? e.message : String(e);
    }
  }

  function setSort(id: string): void {
    if (sort === id) return;
    sort = id;
    runSearch();
  }

  function setKind(id: BrowseCategory): void {
    if (kind === id) return;
    snapshot();
    kind = id;
    // The open repo belongs to the category that was showing, so drop it rather
    // than leave a TTS model docked beside a page of image repos.
    selected = null;
    selectedAudio = null;
    // A tab with nothing cached has to ASK, and that takes as long as it takes -
    // but the previous tab's rows must not sit under the new tab's heading while
    // it does. Dropping them turns a page that looks stuck into one that is
    // visibly loading. A cached tab never gets here: runSearch repaints it in
    // the same frame.
    if (!searchCache.has(searchKey())) {
      results = [];
      searched = false;
    }
    runSearch();
  }

  async function openModel(m: HubModel): Promise<void> {
    loadingModel = true;
    loadingId = m.id;
    part = "files";
    if (!opened || !selected) showOpen();
    err = null;
    estimates = {};
    companions = null;
    selectedAudio = null;
    try {
      const det = await getHubModel(m.id, m.source);
      // Another one was clicked, or it was closed, while this was on its way.
      if (loadingId !== m.id) return;
      selected = det;
      void sizeRepo(selected);
      void loadCompanions(selected);
    } catch (e) {
      if (loadingId !== m.id) return;
      err = e instanceof Error ? e.message : String(e);
      selected = null;
    } finally {
      if (loadingId === m.id) {
        loadingModel = false;
        loadingId = "";
      }
    }
  }

  // Size every candidate in the open repo by reading its GGUF header off the
  // hub (a Range request server-side, no download). This is the only way to say
  // "92k context" rather than "fits" — the window comes from KV geometry in the
  // header, which file size cannot imply.
  //
  // The whole repo goes in ONE request. Sizing used to run a pool of five
  // per-row requests, which was the wrong unit to parallelise in: a browser
  // allows six connections per origin, the /api/events stream permanently holds
  // one, and each row waits on a CDN round trip of several MB — so while a repo
  // was sizing the page had no socket left and clicking Download appeared to do
  // nothing. The server sizes the batch itself (its quants share a single header
  // fetch either way) and streams a row back as each resolves, so the table
  // still fills in progressively at the cost of one connection.
  async function sizeRepo(det: HubDetail): Promise<void> {
    // The planner is LLM-shaped (layers, KV, expert share). A diffusion or TTS
    // gguf has none of that, so asking would produce a confident wrong number.
    // Under "All" the tab says nothing about the repo, so the repo's own
    // pipeline tag decides — that is the only signal there is.
    if (kind !== "llm" && !(kind === "any" && isTextRepo(det))) return;
    // A projector is charged on top of whichever file is picked, so sizing it on
    // its own answers the wrong question — the row says "companion".
    // Aux rows are excluded for a blunter reason than projectors: a Range read
    // of tokenizer.json parses as no GGUF header at all.
    const queue = groupFiles(det.files).filter((o) => !o.projector && !o.aux && o.files[0]?.path);
    if (queue.length === 0) return;
    // Rows come back in completion order, so the row a result belongs to is
    // found by the path that was asked for, not by position.
    const byPath = new Map(queue.map((o) => [o.files[0].path, o.group]));
    try {
      await estimateHubFiles(det.id, [...byPath.keys()], det.source, (e) => {
        // The user may have moved on while this was in flight; a late answer
        // must not paint a number onto a different repo's table.
        if (selected?.id !== det.id) return;
        const group = byPath.get(e.path);
        if (!group) return;
        estimates = { ...estimates, [group]: e };
      });
    } catch {
      // Best-effort: the rows keep the size-only verdict they already had.
    }
  }

  // Ask what else an image model needs. One file is enough: every quant in a
  // repo is the same architecture, and the server reads only its header. Text
  // repos are skipped for the same reason sizeRepo skips image ones; anything
  // else (including "All" on an image repo) is the server's call, which answers
  // image=false for an LLM.
  async function loadCompanions(det: HubDetail): Promise<void> {
    if (kind === "llm" || isTextRepo(det)) return;
    const first = groupFiles(det.files).find(
      (o) => !o.projector && !o.aux && o.files[0]?.path?.toLowerCase().endsWith(".gguf")
    );
    if (!first) return;
    try {
      const c = await getHubCompanions(det.id, first.files[0].path, det.source);
      if (selected?.id !== det.id) return;
      companions = c.image ? c : null;
    } catch {
      // Best-effort: without it the picker is exactly what it was before.
    }
  }

  const ROLE_NAMES: Record<string, string> = {
    vae: "VAE",
    llm: "text encoder",
    tokenizer: "tokenizer",
    llm_vision: "vision projector",
    audio_vae: "audio VAE",
    clip_l: "CLIP-L encoder",
    clip_g: "CLIP-G encoder",
    t5xxl: "T5-XXL encoder",
  };
  function roleName(role: string): string {
    return ROLE_NAMES[role] ?? role;
  }

  // Which repos the LLM sizer is allowed to be pointed at when the category tab
  // no longer implies one. image-text-to-text is here because a VLM is an LLM
  // with a projector, and its weights are planned exactly like any other.
  function isTextRepo(det: HubDetail): boolean {
    return det.pipeline === "text-generation" || det.pipeline === "image-text-to-text";
  }

  // force is for a set the server cannot tell is out of date — a file replaced
  // outside quartermaster, or one that predates the download manifest. An
  // upstream replacement it CAN see (opt.stale) needs no flag: the job refetches
  // exactly the shards whose content id moved.
  async function download(opt: FileOption, force = false): Promise<void> {
    if (!selected) return;
    err = null;
    try {
      await startHubDownload(
        selected.id,
        opt.files.map((f) => f.path),
        opt.label,
        selected.source,
        force
      );
      // Companions ride along with the model itself, never with a projector or
      // an extra file, and never on a forced re-download (that is about THIS
      // file being wrong, not about what is missing beside it). One job per
      // companion repo: the manager runs repos in parallel and queues within one.
      if (withCompanions && !force && !opt.projector && !opt.aux && companionsNeeded.length) {
        const byRepo = new Map<string, HubCompanion[]>();
        for (const c of companionsNeeded) byRepo.set(c.repo, [...(byRepo.get(c.repo) ?? []), c]);
        for (const [repo, cs] of byRepo) {
          await startHubDownload(
            repo,
            cs.map((c) => c.path),
            `${cs.map((c) => c.label).join(", ")} (for ${opt.label})`,
            cs[0].source
          );
        }
      }
      await refreshHubJobs();
    } catch (e) {
      err = e instanceof Error ? e.message : String(e);
    }
  }

  // What the Estimate column says. A landed header sizing wins over the
  // size-only verdict, because it answers the question the verdict could only
  // gesture at: not whether the weights fit, but how much context is left over
  // once they do.
  function estimateLabel(opt: FileOption, v: FitVerdict): string {
    const e = estimates[opt.group];
    if (!e || e.err) return verdictLabel(v);
    if (!e.fits) return "too big";
    const ctx = e.atMax ? "full" : humanCtx(e.ctx);
    // "fits" with layers on the CPU is true and misleading on its own: it runs,
    // at a fraction of the speed. Say which one this is.
    return e.offload ? `partly, ${ctx} context` : `fits, ${ctx} context`;
  }

  function estimateClass(opt: FileOption, v: FitVerdict): string {
    const e = estimates[opt.group];
    if (!e || e.err) return verdictClass(v);
    if (!e.fits) return "text-error";
    return e.offload ? "text-warning" : "text-txtmain";
  }

  // The tooltip carries the numbers behind the label, so the column can stay one
  // short phrase without the estimate becoming unaccountable.
  function estimateTitle(opt: FileOption): string {
    const e = estimates[opt.group];
    if (!e) return "Sized from file size alone; reading this file's header…";
    if (e.err) return `Could not read this file's header (${e.err}); falling back to a size-only guess.`;
    const parts = [`≈${e.estVramGB.toFixed(1)} GB of your ${e.targetVramGB} GB target`];
    if (e.maxCtx) parts.push(`trained ceiling ${humanCtx(e.maxCtx)}`);
    if (e.offload) parts.push("part of the model runs from main memory");
    return `From this file's GGUF header: ${parts.join(", ")}.`;
  }

  function verdictLabel(v: FitVerdict): string {
    switch (v) {
      case "fits":
        return "fits";
      case "spills":
        return "partly";
      case "toobig":
        return "too big";
      default:
        return "";
    }
  }

  function verdictClass(v: FitVerdict): string {
    switch (v) {
      case "fits":
        return "text-txtmain";
      case "spills":
        return "text-warning";
      case "toobig":
        return "text-error";
      default:
        return "text-txtsecondary";
    }
  }

  function hubURL(id: string): string {
    return `https://huggingface.co/${id}`;
  }

  function paramsLabel(m: HubModel): string {
    if (!m.paramsB) return "";
    return m.paramsB >= 10 || Number.isInteger(m.paramsB) ? `${m.paramsB}B` : `${m.paramsB.toFixed(1)}B`;
  }

  // null, not 0, when the repo states no date: "unknown" and "touched today"
  // are opposite answers for the recency filter.
  function ageDays(iso?: string): number | null {
    if (!iso) return null;
    const then = new Date(iso).getTime();
    if (!then) return null;
    return Math.floor((Date.now() - then) / 86_400_000);
  }

  // "3 days ago" beats a timestamp here: what matters about a repo's date is
  // whether it is still maintained, not the exact day it was touched.
  function ago(iso?: string): string {
    const days = ageDays(iso);
    if (days === null) return "";
    if (days <= 0) return "today";
    if (days === 1) return "yesterday";
    if (days < 30) return `${days} days ago`;
    if (days < 365) return `${Math.floor(days / 30)} mo ago`;
    return `${Math.floor(days / 365)} y ago`;
  }

</script>

<div class="flex flex-col h-full">
  {#if !available}
    <div class="card m-4 text-sm text-txtsecondary">The model browser is unavailable in this build.</div>
  {:else}
    <PageTop title="Discover">
      {#snippet actions()}
        <!-- Where everything on this page ends up. -->
        <button class="btn" onclick={openModelsFolder} use:tip={modelsRoot || "Where downloads go"}>{canReveal ? "Open folder" : "See folder"}</button>
      {/snippet}
    </PageTop>
    <!-- The same kinds, in the same order, as the Models page. The narrowing is
         done hub-side (see searchFilters in internal/hub/hf.go): a 30-row page
         filtered here would leave most tabs empty. -->
    <PageTabs tabs={BROWSE_CATEGORIES} active={kind} onpick={setKind} label="Kind of model" />

    <div class="flex shrink-0 flex-wrap items-center gap-2 pb-3 pl-7 pr-5 pt-4 max-md:px-4">
      <div class="relative h-10 w-[30rem] max-w-full">
        <Search size={17} class="pointer-events-none absolute left-3.5 top-1/2 -translate-y-1/2 text-txtsecondary" />
        <input
          class="h-full w-full rounded-full bg-[var(--color-field)] pl-10 pr-9 text-[0.9375rem] placeholder:text-txtsecondary focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
          placeholder="Search Hugging Face"
          aria-label="Search Hugging Face"
          bind:value={query}
          oninput={onQueryInput}
          onkeydown={(e) => e.key === "Enter" && runSearch()}
        />
        {#if query}
          <!-- Clearing goes back to the hub's own listing, not to an empty box over old results. -->
          <button class="absolute right-3.5 top-1/2 -translate-y-1/2 text-txtsecondary hover:text-txtmain" aria-label="Clear the search" onclick={() => ((query = ""), void runSearch())}><X size={15} /></button>
        {/if}
      </div>
      <div class="seg" role="group" aria-label="Order">
        {#each SORTS as s (s.id)}<button type="button" aria-pressed={sort === s.id} onclick={() => setSort(s.id)}>{s.label}</button>{/each}
      </div>
      <div class="relative">
        <!-- The count keeps a narrowed list from looking like an empty hub. -->
        <button type="button" class="btn inline-flex items-center gap-1.5" aria-expanded={showFilters} onclick={() => (showFilters = !showFilters)}>
          <SlidersHorizontal size={15} />Filters{filterCount ? `, ${filterCount}` : ""}
        </button>
        {#if showFilters}
          <!-- Click-away backdrop: it swallows the closing click. -->
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
          <div class="fixed inset-0 z-40" onclick={() => (showFilters = false)}></div>
          <div class="absolute left-0 top-11 z-50 flex w-[21rem] flex-col gap-5 rounded-xl bg-surface-2 p-5 shadow-xl">
            <label class="flex items-center gap-3 text-sm">
              <span class="min-w-0 flex-1">New releases only<span class="block text-label text-txtsecondary">Published in the last {TRENDY_DAYS} days</span></span>
              <Toggle checked={filters.trendy} onchange={(on) => setFilter("trendy", on)} />
            </label>

            <!-- Sliders, not button rows: each of these spans orders of
                 magnitude, and the stops are geometric so the fine end (2B vs
                 4B, a day vs a week) gets as much travel as the coarse one. -->
            <div class="flex flex-col gap-1.5">
              <LogSlider
                label="Max size"
                stops={SIZE_STOPS}
                value={capStop(filters.maxParamsB)}
                format={fmtParamsStop}
                commit={(s) => setFilter("maxParamsB", capValue(s))}
              />
              <span class="text-label text-txtsecondary">Read from the name. A model that states no size is always shown.</span>
            </div>

            <LogSlider
              label="Min downloads"
              stops={DOWNLOAD_STOPS}
              value={filters.minDownloads}
              format={fmtDownloadsStop}
              commit={(s) => setFilter("minDownloads", s)}
            />

            <LogSlider
              label="Updated within"
              stops={AGE_STOPS}
              value={capStop(filters.maxAgeDays)}
              format={fmtAgeStop}
              commit={(s) => setFilter("maxAgeDays", capValue(s))}
            />

            <div class="flex items-center justify-between">
              <span class="text-label text-txtsecondary">{shown.length} of {results.length} shown</span>
              <button class="btn" disabled={!filterCount} onclick={resetFilters}>Reset</button>
            </div>
          </div>
        {/if}
      </div>
      <button class="icon-btn" onclick={() => runSearch(true)} disabled={searching} use:tip={"Ask again"} aria-label="Refresh"><RefreshCw size={16} class={searching ? "animate-spin" : ""} /></button>
      {#if finishedVisible}
        <!-- Only while a finished download is still news (see finishedVisible). -->
        <p class="ml-auto flex items-center gap-1 text-sm text-txtsecondary">
          <Check size={15} class="text-success" />Downloaded. <a class="underline hover:text-txtmain" href="/models" use:link>See your models</a>
          <button class="icon-btn" aria-label="Dismiss" onclick={dismissDone}><X size={14} /></button>
        </p>
      {/if}
    </div>

    {#if err}
      <div class="mx-7 mb-3 flex shrink-0 items-start gap-2 rounded-lg bg-error/10 px-4 py-3 text-sm text-error max-md:mx-4"><AlertTriangle size={16} class="mt-0.5 shrink-0" />{err}</div>
    {/if}

    <!-- A gallery until a model is open, then the same list as one column beside it:
         the columns are as many as fit, so nothing else changes. -->
    <div class="flex min-h-0 flex-1 {opened ? 'border-t border-border' : ''}">
      <div bind:this={resultsEl} onscroll={onResultsScroll} class="pretty-scroll min-h-0 overflow-y-auto pb-6 {opened ? 'w-[21rem] shrink-0 border-r border-border px-3 pt-3 max-lg:hidden' : 'flex-1 px-4 max-md:px-1'}">
        <div class="grid gap-1" style="grid-template-columns: repeat(auto-fill, minmax(min(100%, 19rem), 1fr))">
          <!-- audio.cpp's families lead, as ordinary rows: they are Hugging Face
               models too, only picked by hand. Downloads and likes belong to the
               repo they share, so those two are left out. -->
          {#each audioShown as f (f.family)}
            {@render card(`audio:${f.family}`, audioAuthor(f), "hf", f.displayName, selectedAudio?.family === f.family, () => ((selectedAudio = f), (selected = null), showOpen()), [
              audioSize(f) ? sizeText(audioSize(f)) : "",
              `${f.packages.length} ${f.packages.length === 1 ? "version" : "versions"}`,
              f.packages.some((p) => p.local) ? "Downloaded" : "",
            ], f.packages.some((p) => p.gated))}
          {/each}
          {#each shown as m (m.id)}
            {@render card(m.id, m.author, m.source, repoTitle(m.name), (loadingId || selected?.id) === m.id, () => openModel(m), [
              paramsLabel(m),
              `${humanCount(m.downloads)} downloads`,
              ago(m.updated),
            ], m.gated)}
          {/each}
        </div>
        {#if (searching || loadingMore) && !results.length}
          <!-- loadingMore counts: an empty first page is followed by more, and
               "nothing matched" in between would be wrong. -->
          <p class="px-3 py-3 text-sm text-txtsecondary">Reading Hugging Face</p>
        {:else if !searched}
          <p class="px-3 py-3 text-sm text-txtsecondary">Search to get started.</p>
        {:else if !results.length && filters.trendy}
          <p class="px-3 py-3 text-sm text-txtsecondary">Nothing published in the last {TRENDY_DAYS} days matched. <button class="underline hover:text-txtmain" onclick={() => setFilter("trendy", false)}>Search everything</button></p>
        {:else if !results.length}
          <p class="px-3 py-3 text-sm text-txtsecondary">No model matched that search.</p>
        {:else if !shown.length}
          <p class="px-3 py-3 text-sm text-txtsecondary">Your filters hide all {results.length} results. <button class="underline hover:text-txtmain" onclick={resetFilters}>Reset them</button></p>
        {:else if loadingMore}
          <p class="px-3 py-3 text-sm text-txtsecondary">Loading more</p>
        {:else if hasMore}
          <button class="btn m-3" onclick={loadMore}>Load more</button>
        {/if}
      </div>

      {#if opened}
        <div class="pretty-scroll min-w-0 flex-1 overflow-y-auto px-7 pb-10 pt-6 max-md:px-4">
          {#if selectedAudio}
            <AudioCppDetail family={selectedAudio} onclose={closeOpen} />
          {:else if loadingModel || !selected}
            <p class="text-sm text-txtsecondary">Reading the model page</p>
          {:else}
            <div class="flex items-start gap-4">
              <HubAvatar author={selected.author} source={selected.source} size="w-12 h-12" />
              <div class="min-w-0 flex-1">
                <h2 class="truncate" use:tip={selected.id}>{repoTitle(selected.name)}</h2>
                <p class="mt-0.5 flex flex-wrap gap-x-3 text-sm text-txtsecondary">
                  <span>{selected.author}</span>
                  {#if paramsLabel(selected)}<span>{paramsLabel(selected)}</span>{/if}
                  <span>{humanCount(selected.downloads)} downloads</span>
                  <span>{humanCount(selected.likes)} likes</span>
                  {#if ago(selected.updated)}<span>{ago(selected.updated)}</span>{/if}
                </p>
                {#if selected.gated}<p class="mt-1 text-sm text-warning">Its makers ask you to accept their terms on Hugging Face first.</p>{/if}
              </div>
              <a class="btn shrink-0" href={hubURL(selected.id)} target="_blank" rel="noreferrer">Hugging Face</a>
              <button class="icon-btn shrink-0" aria-label="Close" onclick={closeOpen}><X size={18} /></button>
            </div>

            {#if best}
              {@const st = rowState(best)}
              <section class="mt-6 flex flex-wrap items-center gap-x-6 gap-y-4 rounded-xl bg-surface px-6 py-5">
                <div class="min-w-0 flex-1 basis-72">
                  <p class="text-sm text-txtsecondary">{pickOf?.whole ? "Best for this machine" : "Best for this machine, though it is larger than the card"}</p>
                  <p class="mt-0.5 truncate text-lg font-semibold" use:tip={best.label}>{shortFile(best.label, selected.name)}</p>
                  <p class="mt-0.5 text-sm text-txtsecondary">{sizeText(best.sizeBytes)}. {pickOf?.whole ? capital(estimateLabel(best, verdictFor(best.sizeBytes, targetVramGB))) : "Part of it runs from main memory, which is slower"}.</p>
                </div>
                {#if st === "local"}<span class="flex items-center gap-1.5 text-sm"><Check size={16} class="text-success" />Downloaded</span>
                {:else}<button class="btn btn--primary" disabled={st === "downloading"} onclick={() => best && download(best)}>{st === "downloading" ? "Downloading" : st === "stale" ? "Get the new version" : busyRepo ? "Download next" : "Download"}</button>{/if}
              </section>
            {/if}

            {#if companions && (companionRows.length || companions.unsourced.length || companions.have?.length)}
              {@const needsMore = companionRows.length > 0 || companions.unsourced.length > 0}
              <!-- What a picture model needs beside itself. Listed with sizes and an
                   opt-out, also when the disk has it already: which encoder it will
                   use would be invisible otherwise. -->
              <section class="mt-7">
                <h3 class="text-base">{needsMore ? "It also needs" : "Everything else it needs is here already"}</h3>
                <ul class="mt-2 text-sm">
                  {#each companionRows as c (c.role)}
                    <li class="flex h-9 items-center gap-3">
                      <span class="truncate">{c.label}</span><span class="shrink-0 text-txtsecondary">{roleName(c.role)}</span>
                      <span class="ml-auto shrink-0 text-txtsecondary">
                        {#if c.state === "local"}Downloaded{:else if c.state === "downloading"}Downloading{:else if c.state === "unavailable"}<span class="text-error" use:tip={`${c.repo} no longer lists ${c.path}`}>Not available</span>{:else}{sizeText(c.sizeBytes)}{/if}
                      </span>
                    </li>
                  {/each}
                  {#each companions.have ?? [] as h (h.role)}
                    <li class="flex h-9 items-center gap-3"><span class="min-w-0 truncate" use:tip={h.path}>{h.path.split(/[\\/]/).pop()}</span><span class="shrink-0 text-txtsecondary">{roleName(h.role)}</span><span class="ml-auto shrink-0 text-txtsecondary">On disk</span></li>
                  {/each}
                  {#each companions.unsourced as role (role)}
                    <li class="flex items-start gap-2 py-2 text-warning"><AlertTriangle size={15} class="mt-0.5 shrink-0" />A {roleName(role)} that Quartermaster cannot download. Put one in your models folder by hand.</li>
                  {/each}
                </ul>
                {#if companionsNeeded.length}
                  <label class="mt-1 flex items-center gap-3 text-sm"><Toggle bind:checked={withCompanions} />Download {companionsNeeded.length === 1 ? "it" : "them"} with the model, {sizeText(companionsNeededBytes)} more</label>
                {/if}
              </section>
            {/if}

            <div class="seg mt-7 w-fit" role="group" aria-label="What to show">
              <button aria-pressed={part === "files"} onclick={() => (part = "files")}>Files</button>
              {#if cardHTML}<button aria-pressed={part === "about"} onclick={() => (part = "about")}>From its makers</button>{/if}
            </div>

            {#if part === "about" && cardHTML}
              <!-- Third-party HTML: sanitized in hubMarkdown.ts, pictures through the server's proxy. -->
              <div class="hub-card mt-4 text-sm">
                <!-- eslint-disable-next-line svelte/no-at-html-tags -->
                {@html cardHTML}
              </div>
            {:else if !repoFiles.length}
              <p class="mt-4 text-sm text-txtsecondary">Nothing here that Quartermaster can load. {#if allFiles.length}<button class="underline hover:text-txtmain" onclick={() => (showAllFiles = true)}>Show all {allFiles.length} files anyway</button>{/if}</p>
            {:else}
              <div class="mt-3">
                {#each repoFiles as q (q.group)}
                  {@const st = rowState(q)}
                  {@const sizable = !q.projector && !q.aux && !isHelper(q)}
                  <div class="grid min-h-11 grid-cols-[minmax(0,13rem)_minmax(4rem,1fr)_4.5rem_minmax(0,13rem)_4.5rem] items-center gap-4 border-b border-border/60 text-sm last:border-b-0 max-md:grid-cols-[minmax(0,1fr)_4.5rem_4.5rem]">
                    <span class="truncate {q === best ? 'font-medium' : ''}" use:tip={q.label}>{shortFile(q.label, selected.name)}</span>
                    <span class="max-md:hidden">
                      {#if sizable && targetVramGB}
                        {@const gb = q.sizeBytes / 2 ** 30}
                        <span class="relative block h-1.5 rounded-full bg-sel" role="img" aria-label="{sizeText(q.sizeBytes)} of the {targetVramGB} GB it may use">
                          <span class="absolute inset-y-0 left-0 rounded-full {gb > targetVramGB ? 'bg-error' : 'bg-primary'}" style="width:{Math.min(100, (gb / barScale) * 100)}%"></span>
                          <span class="absolute -inset-y-1 w-0.5 bg-txtmain" style="left:{(targetVramGB / barScale) * 100}%"></span>
                        </span>
                      {/if}
                    </span>
                    <span class="text-right tabular-nums">{sizeText(q.sizeBytes)}</span>
                    <span class="truncate max-md:hidden {sizable ? estimateClass(q, verdictFor(q.sizeBytes, targetVramGB)) : 'text-txtsecondary'}" use:tip={sizable ? estimateTitle(q) : q.projector ? "Lets the model see pictures or hear. Download it together with a model file, not instead of one." : isHelper(q) ? "Goes with a model file to make it faster. Not a model by itself." : "Not a model by itself."}>
                      {q.aux ? "Extra file" : q.projector ? "For pictures" : isHelper(q) ? "Helper file" : capital(estimateLabel(q, verdictFor(q.sizeBytes, targetVramGB)))}
                    </span>
                    <span class="flex justify-end">
                      {#if st === "local"}
                        <!-- Again: for a file replaced outside Quartermaster, which the server cannot see. -->
                        <button class="icon-btn" use:tip={"Download it again, over your copy"} aria-label="Download {q.label} again" onclick={() => download(q, true)}><RefreshCw size={15} /></button>
                        <span class="grid h-8 w-8 place-items-center" use:tip={"In your models folder"}><Check size={16} class="text-success" /></span>
                      {:else}
                        <button class="icon-btn {st === 'stale' ? 'text-warning' : ''}" disabled={st === "downloading"} use:tip={st === "stale" ? "Its makers replaced this file. Get the new one, over your copy" : st === "downloading" ? "Downloading" : busyRepo ? "Download after the one that is running" : "Download"} aria-label="{st === 'stale' ? 'Update' : 'Download'} {q.label}" onclick={() => download(q)}><Download size={16} /></button>
                      {/if}
                    </span>
                  </div>
                {/each}
              </div>
              <p class="mt-3 text-sm text-txtsecondary">
                {targetVramGB ? `The line marks the ${targetVramGB} GB a model may use here.` : ""}
                {#if allFiles.length > loadableFiles.length}<button class="underline hover:text-txtmain" onclick={() => (showAllFiles = !showAllFiles)}>{showAllFiles ? "Show only what can be loaded" : `Show all ${allFiles.length} files`}</button>{/if}
              </p>
            {/if}
          {/if}
        </div>
      {/if}
    </div>
  {/if}
</div>

{#snippet card(key: string, author: string, source: string, title: string, on: boolean, open: () => void, facts: string[], gated: boolean)}
  <button data-row={key} aria-pressed={on} class="flex w-full items-center gap-3.5 rounded-xl px-3 py-3 text-left transition-colors {on ? 'bg-surface' : 'hover:bg-surface/70'}" onclick={open}>
    <HubAvatar {author} {source} size="w-10 h-10" />
    <span class="min-w-0 flex-1">
      <span class="flex items-center gap-1.5"><span class="truncate text-[0.9375rem] font-medium" use:tip={title}>{title}</span>{#if gated}<Lock size={13} class="shrink-0 text-warning" />{/if}</span>
      <span class="block truncate text-sm text-txtsecondary">{author}</span>
      <span class="block truncate text-label text-txtsecondary">{facts.filter(Boolean).join("  ·  ")}</span>
    </span>
  </button>
{/snippet}

<!-- The headless half of the folder button: a read-only listing of the models
     tree, for when there is no file manager on the other end of it. -->
<FolderBrowserModal bind:open={folderOpen} />

<style>
  /* Model cards are written for a full-width page on the hub; these scoped
     rules keep one from blowing out the pane (giant headings, tables wider than
     the column, full-bleed banner images) without touching chat markdown.
     Plain CSS against the theme variables rather than @apply: Tailwind v4 needs
     a @reference to resolve utilities inside a component <style>, and nothing
     else in this app does it. */
  .hub-card :global(h1),
  .hub-card :global(h2) {
    font-size: 1.0625rem;
    color: var(--color-txtmain);
    margin: 1rem 0 0.5rem;
  }
  .hub-card :global(h3),
  .hub-card :global(h4) {
    font-size: 0.9375rem;
    color: var(--color-txtmain);
    margin: 0.75rem 0 0.35rem;
  }
  .hub-card :global(p) {
    margin: 0.5rem 0;
    line-height: 1.6;
  }
  .hub-card :global(ul),
  .hub-card :global(ol) {
    margin: 0.5rem 0;
    padding-left: 1.25rem;
    list-style: disc;
  }
  .hub-card :global(ol) {
    list-style: decimal;
  }
  .hub-card :global(li) {
    margin: 0.15rem 0;
    line-height: 1.6;
  }
  .hub-card :global(a) {
    color: var(--color-primary);
    text-decoration: underline;
    text-underline-offset: 2px;
  }
  /* Images are the reason for rendering a card, and also the thing most likely
     to wreck it: cards are written for a full-width hub page and open with a
     banner plus a row of badges, all at their natural size. Cap BOTH axes and
     let the aspect ratio follow — `height: auto` also neutralises a card that
     sets height alone, which otherwise renders a squashed image. */
  .hub-card :global(img) {
    display: inline-block;
    max-width: 100%;
    max-height: 14rem;
    height: auto;
    object-fit: contain;
    border-radius: 0.375rem;
    margin: 0.3rem 0.25rem;
    vertical-align: middle;
  }
  /* A paragraph that is nothing but images is the badge row / hero shot. Laying
     it out as a centered wrap keeps a five-badge row from becoming five lines
     with a text baseline gap between them. */
  .hub-card :global(p:has(> img):not(:has(> :not(img):not(a):not(br)))) {
    display: flex;
    flex-wrap: wrap;
    gap: 0.25rem;
    align-items: center;
    justify-content: center;
  }
  /* Cards centre their header with `<div align="center">` / `<p align="center">`;
     the attribute survives sanitising but does nothing on its own in a modern
     document, so it is honoured here. */
  .hub-card :global([align="center"]) {
    text-align: center;
  }
  .hub-card :global([align="right"]) {
    text-align: right;
  }
  /* Nothing in a card may be wider than the pane. A stray inline width, or a
     long unbroken URL in a heading, otherwise scrolls the entire column
     sideways — and the results list next to it goes with it. */
  .hub-card {
    max-width: 46rem;
    overflow-wrap: anywhere;
  }
  .hub-card :global(*) {
    max-width: 100%;
  }
  .hub-card :global(pre) {
    background: var(--color-surface);
    border-radius: 0.75rem;
    padding: 0.75rem 1rem;
    margin: 0.5rem 0;
    overflow-x: auto;
    font-size: 0.8125rem;
  }
  .hub-card :global(code) {
    font-family: var(--font-mono, ui-monospace, monospace);
    font-size: 0.8125rem;
  }
  .hub-card :global(:not(pre) > code) {
    background: var(--color-secondary);
    border-radius: 0.25rem;
    padding: 0.05rem 0.25rem;
  }
  /* A markdown table is the one element that reliably overflows; giving it its
     own scroller keeps the pane from scrolling sideways as a whole. */
  .hub-card :global(table) {
    display: block;
    width: 100%;
    overflow-x: auto;
    margin: 0.5rem 0;
    font-size: 0.8125rem;
    border-collapse: collapse;
  }
  .hub-card :global(th),
  .hub-card :global(td) {
    border: 1px solid var(--color-card-border-inner);
    padding: 0.25rem 0.5rem;
    text-align: left;
    white-space: nowrap;
  }
  .hub-card :global(blockquote) {
    border-left: 1px solid var(--color-card-border);
    padding-left: 0.75rem;
    margin: 0.5rem 0;
    color: var(--color-txtsecondary);
  }
  .hub-card :global(hr) {
    margin: 0.75rem 0;
    border: 0;
    border-top: 1px solid var(--color-card-border);
  }
</style>
