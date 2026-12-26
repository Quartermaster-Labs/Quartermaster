<script lang="ts">
  // The one place for going somewhere and for what the machine is doing: pages,
  // running models, pinned models, memory. Pages repeat none of it.
  import { link, location, push } from "svelte-spa-router";
  import { Activity, Compass, House, KeyRound, Layers, MessageCircle, ChevronsUpDown, CircleQuestionMark, MonitorSmartphone, PanelLeft, Settings, Undo2 } from "lucide-svelte";
  import mark from "../assets/mark.png";
  import { tip } from "../lib/tooltip";
  import { cssZoom } from "../lib/uiZoom";
  import { gbText } from "../lib/cards";
  import { modelTitle } from "../lib/modelName";
  import { modelPath, openPlayground, playgroundURL } from "../lib/nav";
  import { buildRows, pickQuant } from "../lib/modelTable";
  import { modelCategory } from "../lib/modelUtils";
  import { CATEGORY_ICON } from "../lib/categoryIcon";
  import { isNative } from "../lib/native";
  import { menuEdge, ownsWindowRow, windowDrag } from "../lib/windowRow";
  import { inFlightRequests, loadCounts, models, unloadAllModels, versionInfo } from "../stores/api";
  import { activity, running } from "../stores/activity";
  import { cardsInUse } from "../stores/cards";
  import { favorites, showIdorName } from "../stores/modelPrefs";
  import { latestSys } from "../stores/perf";
  import { persistentStore } from "../stores/persistent";
  import { playgroundActivity } from "../stores/playgroundActivity";
  import { playgroundPort } from "../stores/playgroundAuth";
  import { appTitle, connectionState } from "../stores/theme";
  import { resumePolling, updateBusy, updateProgressLabel, updateStatus } from "../stores/update";
  import { machineState } from "../lib/machines";
  import { viewed } from "../lib/machineView";
  import { addingMachine, machines, showMachine, watchMachines } from "../stores/machines";
  import { openWikiArticle } from "../stores/wiki";
  import Menu, { type MenuItem } from "./Menu.svelte";
  import DownloadsMenu from "./DownloadsMenu.svelte";
  import FireField from "./FireField.svelte";
  import MemoryBar from "./MemoryBar.svelte";
  import SettingsModal from "./SettingsModal.svelte";
  import { settingsOpen } from "../stores/route";
  import UpdatePill from "./UpdatePill.svelte";
  import VersionStamp from "./VersionStamp.svelte";
  import WikiModal from "./WikiModal.svelte";

  let showWiki = $state(false);
  let wikiArticle = $state<string | null>(null);
  $effect(() => {
    if (!$openWikiArticle) return;
    wikiArticle = $openWikiArticle;
    showWiki = true;
    openWikiArticle.set(null);
  });

  $effect(() => watchMachines(10_000));
  const DOT = { on: "bg-success", warn: "bg-warning", off: "bg-txtsecondary/50" };
  const machineItems = $derived.by((): (MenuItem | null)[] => {
    const list = $machines;
    if (!list) return [];
    return [
      { label: list.self.name, note: "This machine", dot: DOT.on, on: !viewed, run: () => void showMachine(null) },
      ...list.machines.map((m) => {
        const st = machineState(m, Date.now());
        const note = st.view ? st.text : st.use ? "Online, models only" : st.text;
        return { label: m.name, note, dot: DOT[st.tone], on: viewed?.id === m.id, disabled: !st.view, run: () => void showMachine(m) };
      }),
      null,
      { label: "All machines", run: () => void push("/machines") },
      { label: "Add a machine", run: () => { void push("/machines"); addingMachine.set(true); } },
    ];
  });

  // Narrow windows get the icon strip whatever the user chose; the choice itself
  // is kept for when there is room again.
  const NARROW = 900;
  const collapsedPref = persistentStore<boolean>("sidebar-collapsed", false);
  let narrow = $state(false);
  function measure(): void {
    narrow = window.innerWidth / cssZoom(document.documentElement) < NARROW;
  }
  measure();
  const small = $derived(narrow || $collapsedPref);

  // Named after the machine, unless its owner gave the app a name of their own.
  const title = $derived(viewed ? viewed.name : $appTitle && $appTitle !== "Quartermaster" ? $appTitle : $versionInfo.host || "Quartermaster");
  const markState = $derived(
    $connectionState === "connected"
      ? { cls: "", text: "Connected" }
      : $connectionState === "connecting"
        ? { cls: "saturate-50 opacity-70 animate-pulse", text: "Connecting" }
        : { cls: "grayscale opacity-60", text: "Not connected. Trying again." },
  );

  const modelCount = $derived(buildRows($models.filter((m) => !m.peerID)).length);
  const pages = $derived([
    { path: "/", label: "Home", icon: House, note: "", match: (p: string) => p === "/" },
    { path: "/models", label: "Models", icon: Layers, note: modelCount ? String(modelCount) : "", match: (p: string) => p.startsWith("/models") },
    { path: "/browse", label: "Discover", icon: Compass, note: "", match: (p: string) => p.startsWith("/browse") },
    { path: "/activity", label: "Activity", icon: Activity, note: $inFlightRequests ? `${$inFlightRequests} now` : "", match: (p: string) => /^\/(activity|observe|logs|performance)/.test(p) },
    { path: "/machines", label: "Machines", icon: MonitorSmartphone, note: $machines?.machines.length ? `${$machines.machines.filter((m) => m.online).length} online` : "", match: (p: string) => p.startsWith("/machines") },
    { path: "/api-keys", label: "API keys", icon: KeyRound, note: "", match: (p: string) => p.startsWith("/api-keys") },
  ]);
  const here = $derived($location);
  const onModel = $derived.by(() => {
    const m = here.match(/^\/model\/([^/]+)/);
    return m ? decodeURIComponent(m[1]) : "";
  });

  const nameOf = (m: (typeof $models)[number]): string => ($showIdorName === "id" ? m.id : modelTitle(m));
  function reading(id: string): string {
    const a = $activity[id];
    if (!a) return "";
    if (a.mode === "generating" && a.tps > 0) return `${a.tps.toFixed(0)} tokens/s`;
    if (a.progress >= 0) return `${a.label} ${Math.round(a.progress * 100)}%`;
    return a.label;
  }

  // Pinned models; until something is pinned, the ones loaded most often.
  const shortcuts = $derived.by(() => {
    const rows = buildRows($models.filter((m) => !m.peerID)).filter((r) => !r.live);
    const pinned = $favorites.map((k) => rows.find((r) => r.key === k)).filter((r) => !!r);
    if ($favorites.length) return { label: "Pinned", rows: pinned.slice(0, 8) };
    const count = (r: (typeof rows)[number]) =>
      r.quants.reduce((a, q) => a + [q.base, ...q.variants.map((v) => v.model)].reduce((b, m) => b + ($loadCounts[m.id] ?? 0), 0), 0);
    const used = rows.map((r) => ({ r, n: count(r) })).filter((x) => x.n > 0).sort((a, b) => b.n - a.n);
    return { label: "Most used", rows: used.slice(0, 4).map((x) => x.r) };
  });

  let unloadingAll = $state(false);
  async function unloadAll(): Promise<void> {
    unloadingAll = true;
    try {
      await unloadAllModels();
    } catch {
      // The rows show what is still up.
    } finally {
      unloadingAll = false;
    }
  }

  const RUN_COLORS = ["var(--color-seg-model)", "var(--color-seg-talk)", "var(--color-seg-work)"];
  const sum = (p: { model: number; talk: number; work: number; other: number }) => p.model + p.talk + p.work + p.other;
  // Running main memory out takes the whole machine down, so its number warns.
  const ramShare = $derived($latestSys ? $latestSys.mem_used_mb / $latestSys.mem_total_mb : 0);
  const ramTone = $derived(ramShare >= 0.95 ? "text-error" : ramShare >= 0.85 ? "text-warning" : "");

  const settingsTip = $derived(
    $versionInfo.update_available ? `${updateProgressLabel($updateStatus, $updateBusy)}: ${$versionInfo.latest_version} is available` : "Settings",
  );
  // An update runs on the server, so a reload in the middle does not stop it. Pick
  // the progress back up.
  $effect(() => resumePolling($versionInfo.update_phase));

  const row = "flex h-[2.1875rem] w-full shrink-0 items-center gap-[0.6875rem] rounded-md text-sm transition-colors";
  const tone = (on: boolean) => (on ? "bg-surface font-medium text-txtmain" : "text-txtmain hover:bg-surface");
</script>

<svelte:window onresize={measure} />

<aside use:menuEdge class="flex h-full shrink-0 flex-col bg-chrome {small ? 'w-14 px-2' : 'w-64 px-3'} pb-2">
  <!-- In the app window this is the left end of the window's top row. -->
  <div use:windowDrag class="flex shrink-0 items-center gap-2.5 {small ? 'justify-center' : 'pl-2.5 pr-1'} mb-2 {ownsWindowRow ? 'h-11' : 'mt-3.5 h-9'}">
    {#if small && !narrow}
      <button class="icon-btn" onclick={() => collapsedPref.set(false)} aria-label="Show the side menu" use:tip={`${title}. ${markState.text}`}>
        <img src={mark} alt="" class="h-6 w-6 object-contain {markState.cls}" draggable="false" />
      </button>
    {:else}
      <img src={mark} alt="" class="h-6 w-6 shrink-0 object-contain {markState.cls}" draggable="false" use:tip={markState.text} />
    {/if}
    {#if !small}
      <!-- The button is as wide as the name: the rest of the row still moves the window. -->
      <div class="flex min-w-0 flex-1">
        {#if machineItems.length}
          <Menu items={machineItems} label="Choose which machine to look at" class="-ml-1.5 flex min-w-0 items-center gap-1 rounded-md px-1.5 py-1 transition-colors hover:bg-surface">
            {#snippet trigger()}
              <span class="min-w-0 truncate text-[0.96875rem] font-semibold {viewed ? 'text-primary' : ''}">{title}</span>
              <ChevronsUpDown size={14} class="shrink-0 text-txtsecondary" />
            {/snippet}
          </Menu>
        {:else}
          <span class="min-w-0 truncate text-[0.96875rem] font-semibold {viewed ? 'text-primary' : ''}" use:tip={title}>{title}</span>
        {/if}
      </div>
      <button class="icon-btn shrink-0" onclick={() => collapsedPref.set(true)} aria-label="Hide the side menu" use:tip={"Hide the side menu"}>
        <PanelLeft size={17} />
      </button>
    {/if}
  </div>
  {#if viewed}
    <button
      class="mb-2 flex shrink-0 items-center gap-2 rounded-md bg-primary/12 text-left text-label text-primary transition-colors hover:bg-primary/20 {small ? 'h-9 justify-center' : 'px-2.5 py-1.5'}"
      aria-label="Back to this machine"
      use:tip={small ? `You are looking at ${viewed.name}. Back to this machine` : ""}
      onclick={() => void showMachine(null)}
    >
      <Undo2 size={15} class="shrink-0" />
      {#if !small}<span class="min-w-0"><span class="block truncate">You are looking at {viewed.name}</span><span class="block truncate font-medium">Back to {$machines?.self.name ?? "this machine"}</span></span>{/if}
    </button>
  {/if}
  {#if $connectionState === "disconnected" && !small}
    <p class="mb-2 rounded-md bg-error/12 px-2.5 py-1.5 text-label text-error" role="status">{markState.text}</p>
  {/if}

  <div class="flex min-h-0 flex-1 flex-col gap-[3px] overflow-y-auto overflow-x-hidden [scrollbar-width:none]">
    <nav class="flex flex-col gap-[3px]" aria-label="Pages">
      {#each pages as p (p.path)}
        {@const on = p.match(here)}
        <a
          href={p.path}
          use:link
          aria-current={on ? "page" : undefined}
          aria-label={p.label}
          class="{row} {tone(on)} {small ? 'justify-center' : 'px-[0.6875rem]'}"
          use:tip={small ? p.label : ""}
        >
          <p.icon size={17} class="shrink-0 {on ? '' : 'text-txtsecondary'}" />
          {#if !small}<span class="truncate">{p.label}</span><span class="ml-auto text-label font-normal text-txtsecondary">{p.note}</span>{/if}
        </a>
      {/each}
    </nav>

    {#if small}
      <div class="mx-2 my-2 border-t border-border"></div>
      {#each $running as m (m.id)}
        {@const Icon = CATEGORY_ICON[modelCategory(m)]}
        <a href={modelPath(m.id)} use:link class="{row} {tone(onModel === m.id)} justify-center" aria-label={nameOf(m)} use:tip={`${nameOf(m)}. ${reading(m.id)}`}>
          <Icon size={17} class="shrink-0 {$activity[m.id]?.mode === 'idle' ? 'text-txtsecondary' : 'text-primary'}" />
        </a>
      {/each}
    {:else}
      <div class="flex items-center px-[0.6875rem] pb-1 pt-4 text-label text-txtsecondary">
        <span>Running</span>
        {#if $running.length > 1}
          <button class="ml-auto rounded px-1 hover:text-error disabled:opacity-50" onclick={unloadAll} disabled={unloadingAll}>
            {unloadingAll ? "Unloading" : "Unload all"}
          </button>
        {/if}
      </div>
      {#each $running as m (m.id)}
        {@const a = $activity[m.id]}
        <a href={modelPath(m.id)} use:link aria-current={onModel === m.id ? "page" : undefined} class="block shrink-0 rounded-md px-[0.6875rem] pb-2.5 pt-2 text-sm transition-colors {tone(onModel === m.id)}">
          <span class="flex items-baseline gap-2">
            <span class="min-w-0 truncate font-medium" use:tip={m.id}>{nameOf(m)}</span>
            <span class="ml-auto shrink-0 text-label font-normal text-txtsecondary">{reading(m.id)}</span>
          </span>
          <FireField mode={a?.mode ?? "idle"} progress={a?.progress} tps={a?.tps} tokens={a?.tokens} pitch={5} history={[0]} class="mt-1.5 h-[27px]" />
        </a>
      {:else}
        <p class="px-[0.6875rem] py-1.5 text-sm text-txtsecondary">Nothing</p>
      {/each}

      {#if shortcuts.rows.length}
        <div class="px-[0.6875rem] pb-1 pt-4 text-label text-txtsecondary">{shortcuts.label}</div>
        {#each shortcuts.rows as r (r.key)}
          {@const m = pickQuant(r).base}
          {@const Icon = CATEGORY_ICON[modelCategory(m)]}
          <a href={modelPath(m.id)} use:link aria-current={onModel === m.id ? "page" : undefined} class="{row} {tone(onModel === m.id)} px-[0.6875rem]" use:tip={m.id}>
            <Icon size={17} class="shrink-0 text-txtsecondary" />
            <span class="truncate">{nameOf(m)}</span>
            <span class="ml-auto shrink-0 text-label font-normal text-txtsecondary">{m.estVramGB || m.sizeGB ? gbText(m.estVramGB || m.sizeGB || 0) : ""}</span>
          </a>
        {/each}
      {/if}
    {/if}
  </div>

  {#if !small}
    <div class="shrink-0 px-[0.6875rem] pb-2 pt-4 text-label">
      {#each $cardsInUse as c (c.id)}
        <div class="flex gap-2">
          <span class="truncate text-txtsecondary" use:tip={c.name}>{$cardsInUse.length > 1 ? c.name : "VRAM"}</span>
          <span class="ml-auto shrink-0">{$cardsInUse.length > 3 ? gbText(c.usedGB) : `${c.usedGB.toFixed(1)} of ${gbText(c.totalGB)}`}</span>
        </div>
        <MemoryBar
          class="{$cardsInUse.length > 3 ? 'mb-2' : 'mb-3'} mt-1.5"
          height={6}
          totalGB={c.totalGB}
          label={`${c.name}: ${gbText(c.usedGB)} of ${gbText(c.totalGB)} used`}
          segments={[
            ...$running.map((m, i) => ({ gb: sum(c.models[m.id] ?? { model: 0, talk: 0, work: 0, other: 0 }), color: RUN_COLORS[i % 3], label: nameOf(m) })),
            { gb: c.otherApps, color: "var(--color-seg-other)", label: "Other programs" },
          ]}
        />
      {/each}
      <div class="flex gap-2">
        <span class="text-txtsecondary">RAM</span>
        <span class="ml-auto {ramTone}">{$latestSys ? `${($latestSys.mem_used_mb / 1024).toFixed(1)} of ${gbText($latestSys.mem_total_mb / 1024)}` : "-"}</span>
      </div>
      <MemoryBar
        class="mt-1.5"
        height={6}
        totalGB={($latestSys?.mem_total_mb ?? 0) / 1024}
        segments={[{ gb: ($latestSys?.mem_used_mb ?? 0) / 1024, color: "var(--color-seg-work)" }]}
        label="RAM"
      />
    </div>
    <div class="flex shrink-0 justify-center empty:hidden [&>*]:mb-1.5"><UpdatePill /></div>
  {/if}

  <div class="flex shrink-0 items-center {small ? 'flex-col gap-1' : 'gap-0.5 px-0.5'}">
    <!-- The app window has this in its top row (TabStrip). -->
    {#if !isNative}
      <!-- data-qm-inapp keeps the external-link handler off it: that one listens in the
           capture phase and would send this to the system browser first. -->
      <a
        href={playgroundURL($playgroundPort) || "#/test"}
        target={$playgroundPort ? "_blank" : undefined}
        rel="noopener"
        data-qm-inapp
        class="icon-btn relative"
        aria-label="Chat"
        use:tip={"Chat, pictures, voice and music"}
        onclick={(e) => {
          e.preventDefault();
          openPlayground();
        }}
      >
        <MessageCircle size={17} />
        {#if $playgroundActivity}<span class="absolute right-1 top-1 h-1.5 w-1.5 rounded-full bg-primary"></span>{/if}
      </a>
    {/if}
    {#if !small}<span class="mx-auto min-w-0 truncate"><VersionStamp /></span>{/if}
    <DownloadsMenu />
    <button class="icon-btn" onclick={() => { wikiArticle = null; showWiki = true; }} aria-label="Help" use:tip={"Help"}><CircleQuestionMark size={17} /></button>
    <button class="icon-btn relative" onclick={() => settingsOpen.set(true)} aria-label="Settings" use:tip={settingsTip}>
      <Settings size={17} />
      {#if $versionInfo.update_available}<span class="absolute right-1 top-1 h-1.5 w-1.5 rounded-full bg-primary"></span>{/if}
    </button>
  </div>
</aside>

<WikiModal bind:open={showWiki} articleId={wikiArticle} />
<SettingsModal bind:open={$settingsOpen} />
