<script lang="ts">
  // The catalog: a list of every model, and beside it the one you picked.
  import { push } from "svelte-spa-router";
  import { ChevronDown, ChevronUp, Plus, Search, X } from "lucide-svelte";
  import { getSettings, models, pickLoraFolder, pickModelsFolder } from "../stores/api";
  import { activity, isUp } from "../stores/activity";
  import { cards } from "../stores/cards";
  import { favorites, showIdorName, showUnlisted } from "../stores/modelPrefs";
  import { persistentStore } from "../stores/persistent";
  import { gbText } from "../lib/cards";
  import { nameParts, niceName } from "../lib/modelName";
  import {
    buildRows, filterRows, groupFamilies, nextSort, pickQuant, sortRows,
    type ModelRow, type QuantEntry, type SortDir, type SortKey, type StateFilter,
  } from "../lib/modelTable";
  import { CATEGORY_LABEL, MODEL_CATEGORIES, MODEL_GROUPS, modelCategory, modelGroupOf, type ModelCategory, type ModelGroup } from "../lib/modelUtils";
  import { modelPath, openModel } from "../lib/nav";
  import { tip } from "../lib/tooltip";
  import type { Model } from "../lib/types";
  import FireField from "./FireField.svelte";
  import MemoryBar from "./MemoryBar.svelte";
  import Menu from "./Menu.svelte";
  import ModelDetail from "./ModelDetail.svelte";
  import PageTabs from "./PageTabs.svelte";
  import PageTop from "./PageTop.svelte";
  import Split from "./Split.svelte";

  // The route's category is the INITIAL tab only: switching tabs from here is
  // page-local state, so it doesn't push a history entry per click.
  let { category = "llm" as ModelCategory }: { category?: ModelCategory } = $props();
  let tab = $state<ModelCategory>("llm");
  let lastRouteCategory = $state<ModelCategory>("llm");
  $effect(() => {
    // Follow the route only when it actually changed, never over the user's own pick.
    if (category !== lastRouteCategory) {
      lastRouteCategory = category;
      tab = category;
    }
  });

  const sortKey = persistentStore<SortKey>("modelsSortKey", "name");
  const sortDir = persistentStore<SortDir>("modelsSortDir", "asc");
  function onSort(key: SortKey): void {
    const next = nextSort($sortKey, $sortDir, key);
    sortKey.set(next.key);
    sortDir.set(next.dir);
  }
  let search = $state("");
  let stateFilter = $state<StateFilter>("all");

  // Per-category scan folder, and beside it the per-category LoRA folder. Both are model-LOCATION questions and both are
  // per-category, so they belong together here rather than one here and one
  // buried in Settings -> Backends, which is a page about executables.
  let folderPath = $state("");
  // Whether THIS tab owns a folder, as opposed to inheriting the shared root.
  // folderPath alone cannot say: it is filled with the effective path either way.
  let folderOwn = $state(false);
  let loraPath = $state("");
  let picking = $state(false);
  // The three categories with a LoRA concept. The folder means two different
  // things across them:
  //   image/video - sd-server's --lora-model-dir, a whole directory handed to
  //     the backend, which lists it and lets each REQUEST pick from it.
  //   llm - a base path only. llama.cpp has no directory flag; each adapter is
  //     named at launch, per model, in the config editor. Setting this folder
  //     emits nothing on its own - it is what those per-model entries resolve
  //     bare filenames against, and what the editor's picker lists.
  // Every other tab's backend has no LoRA concept at all, so the control would
  // be a setting that reaches nothing.
  const LORA_TABS: ModelCategory[] = ["llm", "image", "video"];
  const hasLora = $derived(LORA_TABS.includes(tab));
  async function refreshFolder(): Promise<void> {
    try {
      const s = await getSettings();
      folderPath = s.categoryRoots?.[tab] || s.modelsRoot || "";
      folderOwn = Boolean(s.categoryRoots?.[tab]);
      loraPath = s.loraDirs?.[tab] || "";
    } catch {
      folderPath = "";
      folderOwn = false;
      loraPath = "";
    }
  }
  $effect(() => {
    tab; // re-run when the tab changes
    refreshFolder();
  });
  // clear=true skips the dialog and drops back to the shared models folder.
  // Re-picking can only ever REPLACE a path, so without this an inherited
  // default is unreachable once a folder has been chosen once.
  async function pickFolder(clear = false): Promise<void> {
    if (picking) return;
    picking = true;
    try {
      const path = await pickModelsFolder(tab, clear);
      // null => user cancelled; regen+reload already ran. A clear returns "",
      // so re-read rather than assign: the effective path becomes the shared root.
      if (path !== null) await refreshFolder();
    } catch (e) {
      console.error(e);
    } finally {
      picking = false;
    }
  }

  // clear=true skips the dialog and drops back to the fleet-wide LoRA folder.
  // Re-picking can only ever REPLACE a path, so without this an inherited
  // default is unreachable once a folder has been chosen once.
  async function pickLora(clear = false): Promise<void> {
    if (picking) return;
    picking = true;
    try {
      const path = await pickLoraFolder(tab, clear, loraPath);
      if (path !== null) loraPath = path; // null => user cancelled
    } catch (e) {
      console.error(e);
    } finally {
      picking = false;
    }
  }

  // ---- Tabs ----------------------------------------------------------------
  const local = $derived($models.filter((m) => !m.peerID));
  const inTab = $derived(local.filter((m) => modelCategory(m) === tab));
  const peers = $derived($models.filter((m) => m.peerID));
  // Rows, not ids: a model's variants and files are one line in the list.
  const counts = $derived.by(() => {
    const out: Partial<Record<ModelCategory, number>> = {};
    for (const c of MODEL_CATEGORIES) {
      out[c.id] = buildRows(local.filter((m) => modelCategory(m) === c.id)).filter((r) => $showUnlisted || !r.unlisted).length;
    }
    return out;
  });
  const tabCount = (id: ModelCategory): number => counts[id] ?? 0;

  // Two levels: a group tab (Text / Visual / Audio) over a chip row of its
  // categories. `tab` stays the leaf category, so deep links, the folder pickers
  // and LORA_TABS are untouched; the group is derived from it. Empty groups and
  // chips are hidden, except the one the user is on (a deep link to an empty
  // category must still say where it is), and with no models anywhere every
  // group shows, since a bar of nothing explains nothing.
  const group = $derived(modelGroupOf(tab));
  const anyModels = $derived(MODEL_CATEGORIES.some((c) => tabCount(c.id) > 0));
  const groupCount = (g: (typeof MODEL_GROUPS)[number]) => g.categories.reduce((n, c) => n + tabCount(c), 0);
  const visibleGroups = $derived(MODEL_GROUPS.filter((g) => !anyModels || g.id === group || groupCount(g) > 0));
  const visibleChips = $derived(
    (MODEL_GROUPS.find((g) => g.id === group)?.categories ?? []).filter((c) => !anyModels || c === tab || tabCount(c) > 0),
  );
  // Coming back to a group returns to the category last used in it.
  const lastInGroup: Partial<Record<ModelGroup, ModelCategory>> = {};
  $effect(() => {
    lastInGroup[modelGroupOf(tab)] = tab;
  });
  function pickGroup(g: (typeof MODEL_GROUPS)[number]): void {
    if (g.id === group) return;
    const last = lastInGroup[g.id];
    tab = last && tabCount(last) > 0 ? last : (g.categories.find((c) => tabCount(c) > 0) ?? g.categories[0]);
  }

  // ---- The list ---------------------------------------------------------------
  const rows = $derived(
    sortRows(filterRows(buildRows(inTab), { search, state: stateFilter, showUnlisted: $showUnlisted }), $sortKey, $sortDir, {
      favorites: new Set($favorites),
    }),
  );
  // Finetunes of one base stay their own rows under a shared heading: folding them
  // into one row would let "load Qwen3.6 27B" quietly start a different tune.
  const families = $derived(groupFamilies(rows));

  // The variant or file last picked in each row, and the row the panel shows.
  let picked = $state<Record<string, string>>({});
  let current = $state("");
  const allOf = (r: ModelRow): { entry: QuantEntry; model: Model }[] =>
    r.quants.flatMap((entry) => [{ entry, model: entry.base }, ...entry.variants.map((v) => ({ entry, model: v.model }))]);
  function shown(r: ModelRow): { entry: QuantEntry; model: Model } {
    const all = allOf(r);
    const q = pickQuant(r);
    return all.find((x) => x.model.id === picked[r.key]) ?? all.find((x) => isUp(x.model)) ?? { entry: q, model: q.base };
  }
  const selected = $derived(rows.find((r) => r.key === current) ?? rows.find((r) => r.live) ?? rows[0]);

  // With no room for the panel beside the list, a row opens the model's page.
  let wide = $state(true);
  let root: HTMLElement;
  $effect(() => {
    // Where Split would put the panel under the list instead.
    const on = () => root.offsetWidth && (wide = root.offsetWidth >= 40 * 16);
    on();
    const ro = new ResizeObserver(on);
    ro.observe(root);
    return () => ro.disconnect();
  });
  function pickRow(r: ModelRow): void {
    if (wide) current = r.key;
    else openModel(shown(r).model.id);
  }
  function onkeydown(e: KeyboardEvent): void {
    const t = e.target as HTMLElement | null;
    if (e.key === "/" && t?.tagName !== "INPUT" && t?.tagName !== "TEXTAREA") {
      e.preventDefault();
      root.querySelector<HTMLInputElement>("[data-search]")?.focus();
    }
  }
  function walk(e: KeyboardEvent): void {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    const all = [...root.querySelectorAll<HTMLElement>("[data-row]")];
    const next = all[all.indexOf(e.currentTarget as HTMLElement) + (e.key === "ArrowDown" ? 1 : -1)];
    if (!next) return;
    e.preventDefault();
    next.focus();
    if (wide) next.click();
  }

  const cardGB = $derived($cards.reduce((a, c) => a + c.totalGB, 0));
  function under(r: ModelRow, m: Model, q: QuantEntry): string {
    const out: string[] = [];
    if (isUp(m)) out.push($activity[m.id]?.label === "Loading" ? "Loading" : "Running");
    if (q.quant) out.push(q.quant);
    if (r.quants.length > 1) out.push(`${r.quants.length} files`);
    if (q.variants.length) out.push(`${q.variants.length} ${q.variants.length === 1 ? "variant" : "variants"}`);
    if (m.estRamGB) out.push(`${gbText(m.estRamGB)} offloaded to RAM`);
    if (r.unlisted) out.push("unlisted");
    return out.join(", ");
  }
  const peerNames = $derived([...new Set(peers.map((m) => m.peerID))].sort());
</script>

<svelte:window {onkeydown} />

{#snippet head(key: SortKey, label: string, cls: string)}
  <button type="button" class="flex items-center gap-1 {cls} hover:text-txtmain {$sortKey === key ? 'text-txtmain' : ''}" onclick={() => onSort(key)} aria-label={`Sort by ${label}`}>
    {label}
    {#if $sortKey === key}{#if $sortDir === "asc"}<ChevronUp size={13} />{:else}<ChevronDown size={13} />{/if}{/if}
  </button>
{/snippet}

<div bind:this={root} class="flex h-full flex-col">
  <PageTop title="Models" line>
    <PageTabs
      bare
      tabs={visibleGroups.map((g) => ({ id: g.id, label: g.label, count: groupCount(g) }))}
      active={group}
      onpick={(id) => pickGroup(MODEL_GROUPS.find((g) => g.id === id)!)}
      label="Kinds of model"
    />
    {#snippet actions()}
      <label class="flex h-[2.1875rem] w-60 items-center gap-2 rounded-full bg-surface px-3.5 focus-within:ring-2 focus-within:ring-primary narrow:w-36">
        <Search size={15} class="shrink-0 text-txtsecondary" />
        <input
          data-search
          bind:value={search}
          placeholder="Find a model"
          aria-label="Find a model"
          class="w-full min-w-0 bg-transparent text-sm outline-none placeholder:text-txtsecondary"
          onkeydown={(e) => e.key === "Escape" && (search = "")}
        />
        {#if search}<button type="button" class="text-txtsecondary hover:text-txtmain" aria-label="Clear" onclick={() => (search = "")}><X size={14} /></button>{/if}
      </label>
      <Menu
        label="Folders and view"
        items={[
          { label: "Models folder", note: folderPath || "Not set", disabled: picking, run: () => void pickFolder() },
          ...(folderOwn ? [{ label: "Use the shared models folder", disabled: picking, run: () => void pickFolder(true) }] : []),
          ...(hasLora ? [{ label: "LoRA folder", note: loraPath || "The default one", disabled: picking, run: () => void pickLora() }] : []),
          ...(hasLora && loraPath ? [{ label: "Use the default LoRA folder", disabled: picking, run: () => void pickLora(true) }] : []),
          null,
          { label: $showIdorName === "id" ? "Show names" : "Show ids", run: () => showIdorName.update((p) => (p === "name" ? "id" : "name")) },
          { label: $showUnlisted ? "Hide unlisted models" : "Show unlisted models", run: () => showUnlisted.update((p) => !p) },
        ]}
      />
      <button class="btn btn--primary" onclick={() => push("/browse")}><Plus size={15} />Add<span class="-ml-1 narrow:sr-only">a model</span></button>
    {/snippet}
  </PageTop>
  <Split side={selected && wide ? side : undefined}>
    <div class="-mx-3.5 -mt-1.5">
      <div class="mb-3 flex flex-wrap items-center gap-x-4 gap-y-2 px-2">
      {#if visibleChips.length > 1}
        <div class="flex flex-wrap gap-1" role="group" aria-label="What they do">
          {#each visibleChips as c (c)}
            <button
              class="h-8 rounded-full px-3 text-sm transition-colors {tab === c ? 'bg-sel font-medium' : 'text-txtsecondary hover:text-txtmain'}"
              aria-pressed={tab === c}
              onclick={() => (tab = c)}>{CATEGORY_LABEL[c]} <span class="font-normal text-txtsecondary">{tabCount(c)}</span></button
            >
          {/each}
        </div>
      {/if}
        <div class="seg ml-auto" role="group" aria-label="Which models">
          {#each [["all", "All"], ["loaded", "Running"], ["idle", "Not loaded"]] as const as [id, label] (id)}
            <button aria-pressed={stateFilter === id} onclick={() => (stateFilter = id)}>{label}</button>
          {/each}
        </div>
      </div>
      <div class="flex h-7 items-center px-3.5 text-label text-txtsecondary">
        {@render head("name", "Name", "min-w-0 flex-1")}
        <span class="mr-4 w-[10.625rem] snug:hidden">{cardGB ? `Of ${gbText(cardGB)}` : ""}</span>
        {@render head("size", "File", "w-[4.5rem] justify-end tight:hidden")}
        {@render head("vram", "Loaded", "w-[5.25rem] justify-end")}
      </div>
      {#each families as f (f.key)}
        {#if f.rows.length > 1}
          <div class="px-3.5 pb-1 pt-4 text-label text-txtsecondary">{niceName(f.rows[0].familyLabel || f.label)}, {f.rows.length} versions</div>
        {/if}
        {#each f.rows as r (r.key)}
          {@const s = shown(r)}
          {@const m = s.model}
          {@const a = $activity[m.id]}
          {@const gb = m.estVramGB || m.sizeGB || 0}
          <button
            type="button"
            data-row
            aria-pressed={wide ? r === selected : undefined}
            class="flex h-[4.1875rem] w-full items-center rounded-lg px-3.5 text-left transition-colors {wide && r === selected ? 'bg-surface' : 'hover:bg-surface/60'}"
            onclick={() => pickRow(r)}
            ondblclick={() => openModel(m.id)}
            onkeydown={walk}
          >
            <span class="min-w-0 flex-1 pr-4 leading-[1.1875rem]">
              <span class="block truncate text-sm font-medium {r.unlisted ? 'text-txtsecondary' : ''}" use:tip={m.id}>{$showIdorName === "id" ? r.label : nameParts(s.entry.base).title}</span>
              <span class="block truncate text-label text-txtsecondary">{under(r, m, s.entry)}</span>
            </span>
            <span class="mr-4 w-[10.625rem] shrink-0 snug:hidden">
              {#if isUp(m)}<FireField mode={a?.mode ?? "idle"} progress={a?.progress} tps={a?.tps} tokens={a?.tokens} pitch={5} history={[0]} class="mb-1 h-[26px]" />{/if}
              {#if cardGB}<MemoryBar height={6} totalGB={cardGB} segments={[{ gb: Math.min(gb, cardGB), color: isUp(m) ? "var(--color-seg-model)" : "var(--color-seg-work)" }]} label={`${gbText(gb)} of ${gbText(cardGB)}`} />{/if}
            </span>
            <span class="w-[4.5rem] shrink-0 text-right text-sm text-txtsecondary tight:hidden">{m.sizeGB ? gbText(m.sizeGB) : ""}</span>
            <span class="w-[5.25rem] shrink-0 text-right text-sm">{gb ? gbText(gb) : ""}</span>
          </button>
        {/each}
      {:else}
        <div class="px-3.5 py-14 text-center text-sm">
          {#if search}
            <p>No {CATEGORY_LABEL[tab].toLowerCase()} model matches "{search}".</p>
            <button class="btn mt-3" onclick={() => (search = "")}>Clear the search</button>
          {:else if stateFilter !== "all"}
            <p>{stateFilter === "loaded" ? "None of these are running." : "All of these are running."}</p>
            <button class="btn mt-3" onclick={() => (stateFilter = "all")}>Show all</button>
          {:else}
            <p>No models of this kind yet.</p>
            <button class="btn mt-3" onclick={() => push("/browse")}>Find one</button>
          {/if}
        </div>
      {/each}

      {#each peerNames as p (p)}
        <h3 class="px-3.5 pb-1 pt-7 text-base">On {p}</h3>
        {#each peers.filter((m) => m.peerID === p && modelCategory(m) === tab) as m (m.id)}
          <a href={`#${modelPath(m.id)}`} class="flex h-10 items-center rounded-lg px-3.5 text-sm transition-colors hover:bg-surface/60 {m.unlisted ? 'text-txtsecondary' : ''}">{m.name || m.id}</a>
        {:else}
          <p class="px-3.5 text-sm text-txtsecondary">Nothing of this kind.</p>
        {/each}
      {/each}
    </div>
  </Split>
</div>

{#snippet side()}
  {@const s = shown(selected)}
  <ModelDetail row={selected} entry={s.entry} model={s.model} onpick={(id) => (picked[selected.key] = id)} />
{/snippet}
