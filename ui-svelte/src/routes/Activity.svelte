<script lang="ts">
  // The Requests tab of Activity: which model worked when, the requests themselves,
  // and beside them either the sums or the one that is open.
  import { Search, X } from "lucide-svelte";
  import { tick } from "svelte";
  import { metrics, models } from "../stores/api";
  import { clock, flights } from "../stores/inflight";
  import { observeWindowIdx, OBSERVE_WINDOWS } from "../stores/observe";
  import { showIdorName } from "../stores/modelPrefs";
  import { CATEGORY_ICON, requestKind } from "../lib/categoryIcon";
  import { modelTitle } from "../lib/modelName";
  import { timeline, times, totals } from "../lib/timeline";
  import { tip } from "../lib/tooltip";
  import { ago, capital, span } from "../lib/when";
  import BusyStrip from "../components/BusyStrip.svelte";
  import Facts from "../components/Facts.svelte";
  import RequestDetail from "../components/RequestDetail.svelte";
  import Split from "../components/Split.svelte";

  const MAX_LANES = 5;
  const PAGE = 100;

  const reach = $derived(OBSERVE_WINDOWS[$observeWindowIdx]?.ms ?? 0);
  // The strips move on in steps: a column is seconds wide, not one.
  const now = $derived(Math.ceil($clock / 5000) * 5000);
  const inReach = $derived([...$metrics].filter((m) => !reach || Date.parse(m.timestamp) >= now - reach).sort((a, b) => b.id - a.id));

  let search = $state("");
  let only = $state("");
  const kinds = $derived([...new Set(inReach.map((m) => requestKind(m.req_path).label))]);
  const failures = $derived(inReach.filter((m) => m.resp_status_code >= 400).length);
  const chips = $derived([
    { id: "", label: "All" },
    ...(kinds.length > 1 ? kinds.map((k) => ({ id: k, label: k })) : []),
    ...(failures ? [{ id: "!", label: `Failed ${failures}` }] : []),
  ]);
  // A chip that has gone (its requests left the time window) filters nothing.
  const chosen = $derived(chips.some((c) => c.id === only) ? only : "");
  const rows = $derived.by(() => {
    const q = search.trim().toLowerCase();
    return inReach.filter(
      (m) =>
        (!chosen || (chosen === "!" ? m.resp_status_code >= 400 : requestKind(m.req_path).label === chosen)) &&
        (!q || `${m.model} ${nameOf(m.model)} ${m.req_path} ${m.resp_status_code}`.toLowerCase().includes(q)),
    );
  });
  let limit = $state(PAGE);

  const byId = $derived(new Map($models.map((m) => [m.id, m])));
  function nameOf(id: string): string {
    const m = byId.get(id);
    return !m || $showIdorName === "id" ? id : modelTitle(m);
  }

  // ---- Which model worked when --------------------------------------------------
  let cols = $state(0);
  const from = $derived(reach ? now - reach : inReach.length ? Math.min(...inReach.map((m) => times(m).start)) : now - 60_000);
  const past = $derived(timeline(rows, from, now, cols || 120));
  const busyNow = $derived(new Set($flights.map((f) => f.model)));
  const lanes = $derived([
    ...past,
    ...[...busyNow].filter((id): id is string => !!id && !past.some((l) => l.model === id)).map((model) => ({ model, cells: [], busyMs: 0, count: 0 })),
  ]);
  const since = $derived(capital(ago(from, now)));

  // ---- The one that is open -------------------------------------------------------
  let picked = $state(-1);
  const entry = $derived(picked >= 0 ? $metrics.find((m) => m.id === picked) : undefined);
  let list: HTMLElement;
  let detail = $state<HTMLElement | undefined>();
  async function pick(id: number): Promise<void> {
    picked = picked === id ? -1 : id;
    if (picked < 0) return;
    const at = rows.findIndex((m) => m.id === id);
    if (at >= limit) limit = at + PAGE;
    await tick();
    list.querySelector(`[data-id="${id}"]`)?.scrollIntoView({ block: "nearest" });
    // Stacked (too little room for both): the details are under the list.
    if (detail && detail.getBoundingClientRect().left < list.getBoundingClientRect().right) detail.scrollIntoView({ block: "start" });
  }

  const sums = $derived(totals(rows));
  const n = (x: number) => x.toLocaleString();
  const sumRows = $derived.by((): [string, string][] => [
    ["Prompt tokens", sums.read ? `${n(sums.read)}` : "-"],
    ["Cached tokens", sums.remembered ? `${n(sums.remembered)}` : "-"],
    ["Generated tokens", sums.written ? `${n(sums.written)}` : "-"],
    ["Prompt processing", sums.readSpeed ? `${Math.round(sums.readSpeed).toLocaleString()} tokens/s` : "-"],
    ["Generation", sums.writeSpeed ? `${sums.writeSpeed.toFixed(1)} tokens/s` : "-"],
    ["Failed", String(sums.failed)],
  ]);
  const spared = $derived(sums.read + sums.remembered > 0 ? (sums.remembered / (sums.read + sums.remembered)) * 100 : 0);

  // The kind is on the icon too, so its word is the first thing to go.
  const GRID =
    "grid w-full grid-cols-[1rem_5rem_minmax(0,1fr)_6rem_4.5rem_4rem_5.5rem_4rem] items-center gap-3 px-3 narrow:grid-cols-[1rem_minmax(0,1fr)_5.5rem_4.5rem_4rem_5.5rem_4rem] snug:grid-cols-[1rem_minmax(0,1fr)_5.5rem_5.5rem_4rem] tight:grid-cols-[1rem_minmax(0,1fr)_5.5rem_4rem]";
</script>

<Split>
  {#if lanes.length}
    <div class="grid grid-cols-[minmax(6rem,11rem)_minmax(0,1fr)] items-center gap-x-5 gap-y-2.5">
      {#each lanes.slice(0, MAX_LANES) as l, i (l.model)}
        <button class="truncate text-left text-sm hover:underline" use:tip={l.model} onclick={() => (search = search === l.model ? "" : l.model)}>{nameOf(l.model)}</button>
        {#if i === 0}
          <BusyStrip cells={l.cells} {picked} live={busyNow.has(l.model)} bind:cols onpick={(id) => void pick(id)} />
        {:else}
          <BusyStrip cells={l.cells} {picked} live={busyNow.has(l.model)} onpick={(id) => void pick(id)} />
        {/if}
      {/each}
      <span class="text-label text-txtsecondary">{lanes.length > MAX_LANES ? `and ${lanes.length - MAX_LANES} more` : ""}</span>
      <div class="flex justify-between text-label text-txtsecondary"><span>{since}</span><span>Now</span></div>
    </div>
  {/if}

  <div class="mb-2 mt-7 flex flex-wrap items-center gap-1.5">
    {#if chips.length > 1}
      {#each chips as c (c.id)}
        <button class="h-8 rounded-full px-3 text-sm transition-colors {chosen === c.id ? 'bg-sel font-medium' : 'text-txtsecondary hover:text-txtmain'}" aria-pressed={chosen === c.id} onclick={() => (only = c.id)}>{c.label}</button>
      {/each}
    {/if}
    <div class="relative ml-auto min-w-48 max-w-60 flex-1">
      <Search size={15} class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-txtsecondary" />
      <input type="text" bind:value={search} placeholder="Model, address or code" aria-label="Find a request" class="h-9 w-full rounded-full bg-field pl-9 pr-8 text-sm placeholder:text-txtsecondary focus:outline-none focus-visible:ring-2 focus-visible:ring-primary" />
      {#if search}<button class="absolute right-3 top-1/2 -translate-y-1/2 text-txtsecondary hover:text-txtmain" aria-label="Clear" onclick={() => (search = "")}><X size={14} /></button>{/if}
    </div>
  </div>

  <div class="-mx-3" bind:this={list}>
    <div class="{GRID} h-8 text-label text-txtsecondary">
      <span class="col-span-3 narrow:col-span-2">Request</span>
      <span>When</span>
      <span class="text-right snug:hidden">Prompt</span>
      <span class="text-right snug:hidden">Generated</span>
      <span class="text-right tight:hidden">Speed</span>
      <span class="text-right">Duration</span>
    </div>
    {#if !chosen && !search}
      {#each $flights as f (f.id)}
        {@const k = requestKind(f.path)}
        {@const Icon = CATEGORY_ICON[k.cat]}
        <div class="{GRID} h-10 text-sm">
          <Icon size={16} class="text-primary" />
          <span class="truncate narrow:hidden">{k.label}</span>
          <span class="truncate">{f.model ? nameOf(f.model) : ""}</span>
          <span class="text-txtsecondary">Running</span>
          <span class="snug:hidden"></span><span class="snug:hidden"></span><span class="tight:hidden"></span>
          <span class="text-right">{span(Math.max(0, $clock - Date.parse(f.started)))}</span>
        </div>
      {/each}
    {/if}
    {#each rows.slice(0, limit) as m (m.id)}
      {@const k = requestKind(m.req_path)}
      {@const Icon = CATEGORY_ICON[k.cat]}
      <button data-id={m.id} aria-pressed={picked === m.id} class="{GRID} h-10 rounded-md text-left text-sm transition-colors {picked === m.id ? 'bg-surface' : 'hover:bg-surface/60'}" onclick={() => void pick(m.id)}>
        <span class="{m.resp_status_code >= 400 ? 'text-error' : 'text-txtsecondary'}" use:tip={k.label}><Icon size={16} /></span>
        <span class="truncate narrow:hidden">{k.label}</span>
        <span class="truncate" use:tip={m.model}>{nameOf(m.model)}</span>
        <span class="truncate text-txtsecondary">{capital(ago(Date.parse(m.timestamp), $clock))}</span>
        <span class="text-right tabular-nums snug:hidden">{m.tokens.input_tokens > 0 ? n(m.tokens.input_tokens) : ""}</span>
        <span class="text-right tabular-nums snug:hidden">{m.tokens.output_tokens > 0 ? n(m.tokens.output_tokens) : ""}</span>
        {#if m.resp_status_code >= 400}<span class="text-right text-error tight:hidden">Failed</span>
        {:else}<span class="whitespace-nowrap text-right tabular-nums tight:hidden">{#if m.tokens.tokens_per_second > 0}{m.tokens.tokens_per_second.toFixed(1)} <span class="text-txtsecondary">/s</span>{/if}</span>{/if}
        <span class="whitespace-nowrap text-right tabular-nums">{span(m.duration_ms)}</span>
      </button>
    {/each}
  </div>
  {#if rows.length > limit}
    <button class="btn mt-3" onclick={() => (limit += PAGE)}>Show more</button>
  {:else if !rows.length && !$flights.length}
    <p class="py-3 text-sm text-txtsecondary">
      {#if inReach.length}Nothing matches. <button class="underline hover:text-txtmain" onclick={() => ((search = ""), (only = ""))}>Show all requests</button>
      {:else if $metrics.length}Nothing was asked in this time. <button class="underline hover:text-txtmain" onclick={() => observeWindowIdx.set(OBSERVE_WINDOWS.length - 1)}>Show everything</button>
      {:else}Nothing was asked yet since the server started.{/if}
    </p>
  {/if}

  {#snippet side()}
    <div bind:this={detail}>
      {#if entry}
        <RequestDetail {entry} onclose={() => (picked = -1)} />
      {:else}
        <h2 class="text-base">{reach ? `The last ${OBSERVE_WINDOWS[$observeWindowIdx].label.replace("min", "minutes").replace("1 hr", "hour")}` : "Since the server started"}</h2>
        <div class="mt-2 text-[1.6875rem] font-semibold leading-[2.125rem] tracking-[-0.02em]">{n(sums.requests)}</div>
        <p class="text-sm text-txtsecondary">{sums.requests === 1 ? "request" : "requests"}{$flights.length ? `, ${$flights.length} running now` : ""}</p>
        {#if spared > 0}
          <div class="mt-5 h-3 overflow-hidden rounded-full bg-sel" role="img" aria-label="Share of the prompt tokens that came from the KV cache"><div class="h-full rounded-full bg-[var(--color-seg-talk)]" style="width:{spared}%"></div></div>
          <p class="mt-2 text-sm text-txtsecondary">{Math.round(spared)}% of the prompt tokens came from the KV cache and were not processed again.</p>
        {/if}
        <Facts rows={sumRows} class="mt-6" />
      {/if}
    </div>
  {/snippet}
</Split>
