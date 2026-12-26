<script lang="ts">
  // The model to use: its name with a chevron, and a list to search.
  import { ChevronDown, Search, Star, X } from "lucide-svelte";
  import { farModels, models } from "../../stores/api";
  import { machineOf } from "../../stores/farModels";
  import { AUTO, splitFar } from "../../lib/farModels";
  import { showIdorName } from "../../stores/modelPrefs";
  import { userPref } from "../../stores/prefs";
  import { modelChoices } from "../../lib/modelChoices";
  import { modelTitle } from "../../lib/modelName";
  import { quantOf } from "../../lib/modelTable";
  import { matchesCapabilities, modelCategory, type ModelCategory } from "../../lib/modelUtils";
  import { panelStyle } from "../../lib/popupPlace";
  import { tip } from "../../lib/tooltip";
  import VariantChips from "./VariantChips.svelte";

  interface Props {
    value: string;
    placeholder?: string;
    disabled?: boolean;
    capabilities?: string[];
    matchAny?: boolean;
    /** Models of this kind only. A peer's are not sorted into kinds, so they stay. */
    category?: ModelCategory;
    /** The list keeps the button's right edge instead of its left one. */
    alignRight?: boolean;
    onChange?: (value: string) => void;
  }
  let { value = $bindable(), placeholder = "Select a model", disabled = false, capabilities, matchAny = false, category, alignRight = false, onChange }: Props = $props();

  // Kept on the server with the other playground choices, by the plain entry's id.
  const pins = userPref<string[]>("modelFavorites", []);
  function togglePin(id: string): void {
    pins.update((f) => (f.includes(id) ? f.filter((k) => k !== id) : [...f, id]));
    // The row moves, and a moved button drops the focus the keys need.
    search?.focus({ preventScroll: true });
  }

  // Rerankers count as chat models but cannot chat.
  const usable = $derived(
    $models.filter(
      (m) =>
        m.peerID ||
        (category
          ? modelCategory(m) === category && !(category === "llm" && m.capabilities?.reranker)
          : !capabilities?.length || matchesCapabilities(m, capabilities, matchAny)),
    ),
  );
  let query = $state("");
  // One machine's models at a time: this one's, a connected one's, or what Auto can choose from.
  const places = $derived.by(() => {
    const has = new Set(usable.filter((m) => !m.unlisted).map((m) => m.machine?.id ?? ""));
    const out = $farModels.machines.filter((m) => has.has(m.id)).map((m) => ({ id: m.id, name: m.name }));
    if (has.has("")) out.unshift({ id: "", name: "This machine" });
    if (has.has(AUTO)) out.push({ id: AUTO, name: "Auto" });
    // The machine of the current pick keeps its place while it is away, or the list would not say why it is gone.
    if (away && !out.some((p) => p.id === splitFar(value).machine)) out.push({ id: splitFar(value).machine, name: where });
    return out;
  });
  let picked = $state("");
  const place = $derived(places.some((p) => p.id === picked) ? picked : (places[0]?.id ?? ""));
  const there = $derived(usable.filter((m) => (m.machine?.id ?? "") === place));
  const all = $derived(modelChoices(there, $pins, "", $showIdorName));
  const groups = $derived(query.trim() ? modelChoices(there, $pins, query, $showIdorName) : all);
  /** Every id in the order it is on screen, for the arrow keys. */
  const flat = $derived(groups.flatMap((g) => g.items.flatMap((c) => [c.id, ...c.variants.map((v) => v.id)])));

  const chosen = $derived($models.find((m) => m.id === value));
  const label = $derived(!value ? placeholder : chosen && !chosen.peerID && $showIdorName !== "id" ? modelTitle(chosen) : splitFar(value).model);
  const where = $derived($machineOf(value));
  // The pick stays while its machine is away: the next message must not quietly run elsewhere.
  const away = $derived(!!where && !chosen);

  let open = $state(false);
  let active = $state("");
  /** The entry whose variants are all shown. */
  let opened = $state("");
  let style = $state("");
  let root = $state<HTMLElement | undefined>();
  let list = $state<HTMLElement | undefined>();
  let search = $state<HTMLInputElement | undefined>();

  function show(): void {
    query = "";
    opened = "";
    active = value;
    picked = splitFar(value).machine;
    open = true;
  }
  function hide(): void {
    open = false;
    root?.querySelector("button")?.focus();
  }
  function select(id: string): void {
    value = id;
    hide();
    onChange?.(id);
  }

  $effect(() => {
    if (!open || !root) return;
    const at = root;
    const place = () => (style = panelStyle(at, { width: 38, height: 31 }, alignRight ? "right" : "left"));
    place();
    const down = (e: PointerEvent) => {
      if (!at.contains(e.target as Node)) open = false;
    };
    const scroll = (e: Event) => {
      if ((e.target as Node).contains(at)) place();
    };
    window.addEventListener("pointerdown", down, true);
    window.addEventListener("scroll", scroll, true);
    window.addEventListener("resize", place);
    return () => {
      window.removeEventListener("pointerdown", down, true);
      window.removeEventListener("scroll", scroll, true);
      window.removeEventListener("resize", place);
    };
  });
  $effect(() => {
    if (open) search?.focus({ preventScroll: true });
  });
  $effect(() => {
    if (open && active) list?.querySelector(`[data-id="${CSS.escape(active)}"]`)?.scrollIntoView({ block: "nearest" });
  });

  $effect(() => {
    if (opened) list?.querySelector(".row.is-opened")?.scrollIntoView({ block: "nearest" });
  });

  function onkeydown(e: KeyboardEvent): void {
    if (!open) return;
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      if (query) query = "";
      else hide();
    } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (!flat.length) return;
      const i = flat.indexOf(active);
      const step = e.key === "ArrowDown" ? 1 : -1;
      active = i < 0 ? flat[step > 0 ? 0 : flat.length - 1] : flat[(i + step + flat.length) % flat.length];
    } else if (e.key === "Enter" && e.target === search) {
      e.preventDefault();
      const id = flat.includes(active) ? active : flat[0];
      if (id) select(id);
    }
  }
</script>

{#if usable.length || away}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div bind:this={root} class="min-w-0 max-w-full" {onkeydown}>
    <button type="button" class="pick" class:is-open={open} {disabled} aria-haspopup="listbox" aria-expanded={open} aria-label="Model: {label}{where ? ` on ${where}` : ''}" use:tip={open ? "" : away ? `${where} is not available now` : splitFar(value).model || placeholder} onclick={() => (open ? hide() : show())}>
      <span class="truncate">{label}</span>
      {#if chosen && !chosen.peerID && $showIdorName !== "id" && quantOf(chosen)}<span class="shrink-0 font-normal opacity-70 max-sm:hidden">{quantOf(chosen)}</span>{/if}
      {#if where}<span class="max-w-32 shrink-0 truncate font-normal {away ? 'text-warning' : 'text-primary'}">{where}</span>{/if}
      <ChevronDown size={14} class="shrink-0 transition-transform {open ? 'rotate-180' : ''}" />
    </button>

    {#if open}
      <div class="panel" {style}>
        <div class="search">
          <Search size={15} class="shrink-0 text-txtsecondary" />
          <input
            bind:this={search}
            value={query}
            oninput={(e) => {
              query = e.currentTarget.value;
              active = "";
            }}
            type="text"
            spellcheck="false"
            autocomplete="off"
            placeholder="Search models"
            aria-label="Search models"
          />
          {#if query}
            <button type="button" class="clear" aria-label="Clear search" onclick={() => ((query = ""), search?.focus())}><X size={14} /></button>
          {/if}
        </div>
        {#if places.length > 1}
          <div class="places" role="group" aria-label="Machine">
            {#each places as p (p.id)}
              <button type="button" class="place" aria-pressed={p.id === place} onclick={() => ((picked = p.id), (opened = ""), (active = ""), search?.focus({ preventScroll: true }))}>{p.name}</button>
            {/each}
          </div>
          {#if place === AUTO}<p class="px-4 pb-2 text-label text-txtsecondary">Runs on the machine that can start first. A chat stays where it began.</p>{/if}
        {/if}
        <div bind:this={list} class="list pretty-scroll" role="listbox" aria-label="Models">
          {#each groups as g (`${place}/${g.peer}`)}
            {#if g.peer}<div class="px-3 pb-1 pt-3 text-label font-medium text-txtsecondary">{g.peer}</div>{/if}
            {#each g.items as c (c.id)}
              <div class="row" class:is-opened={opened === c.id} class:is-on={c.id === value} class:is-active={c.id === active}>
                <button type="button" class="star" class:is-pinned={c.pinned} aria-label={c.pinned ? "Unpin" : "Pin to the top"} aria-pressed={c.pinned} use:tip={c.pinned ? "Unpin" : "Pin to the top"} onclick={() => togglePin(c.id)}>
                  <Star size={14} fill={c.pinned ? "currentColor" : "none"} />
                </button>
                <div class="what">
                  <!-- Covers the whole row, so a press beside the name counts too. -->
                  <button type="button" class="name" role="option" aria-selected={c.id === value} data-id={c.id} use:tip={splitFar(c.id).model} onclick={() => select(c.id)}>
                    <span class="truncate">{c.title}</span>
                    {#if c.quant}<span class="quant">{c.quant}</span>{/if}
                    {#if c.baseLive}<span class="live" role="img" aria-label="Loaded" use:tip={"Loaded"}></span>{/if}
                  </button>
                  {#if c.variants.length}<VariantChips variants={c.variants} {value} {active} opened={opened === c.id} onselect={select} onopen={() => ((opened = c.id), search?.focus({ preventScroll: true }))} />{/if}
                </div>
                {#if c.gb}<span class="size">{c.gb.toFixed(1)} GB</span>{/if}
              </div>
            {/each}
          {:else}
            <p class="px-3 py-6 text-center text-label text-txtsecondary">{away && place === splitFar(value).machine && !there.length ? `${where} is not available now. Your choice stays, or pick a model elsewhere.` : "No model matches."}</p>
          {/each}
        </div>
      </div>
    {/if}
  </div>
{/if}

<style>
  .pick {
    display: flex;
    align-items: center;
    gap: 0.375rem;
    max-width: 100%;
    min-height: 2rem;
    padding: 0 0.625rem;
    border-radius: 999px;
    font-size: var(--text-label);
    font-weight: 500;
    color: var(--color-txtsecondary);
    transition: background-color 150ms;
  }
  .pick:hover:not(:disabled),
  .pick.is-open {
    background: var(--color-secondary);
    color: var(--color-txtmain);
  }
  .pick:disabled {
    opacity: 0.5;
  }
  .panel {
    position: fixed;
    z-index: 60;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    border: 1px solid var(--color-card-border);
    border-radius: 1.125rem;
    background: var(--color-surface-2);
    font-size: 0.875rem;
    box-shadow: 0 16px 48px rgba(0, 0, 0, 0.32);
  }
  .search {
    display: flex;
    flex: none;
    align-items: center;
    gap: 0.625rem;
    padding: 0.75rem 1rem 0.625rem;
  }
  .search input {
    flex: 1;
    min-width: 0;
    background: transparent;
    outline: none;
  }
  .search input::placeholder {
    color: var(--color-txtsecondary);
  }
  .clear {
    color: var(--color-txtsecondary);
  }
  .clear:hover {
    color: var(--color-txtmain);
  }
  .places {
    display: flex;
    flex: none;
    gap: 0.125rem;
    overflow-x: auto;
    padding: 0 0.75rem 0.5rem;
    scrollbar-width: none;
  }
  .place {
    flex: none;
    max-width: 12rem;
    overflow: hidden;
    padding: 0.25rem 0.75rem;
    border-radius: 999px;
    font-size: var(--text-label);
    font-weight: 500;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--color-txtsecondary);
  }
  .place:hover {
    color: var(--color-txtmain);
  }
  .place[aria-pressed="true"] {
    background: var(--color-sel);
    color: var(--color-txtmain);
  }
  .list {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 0 0.375rem 0.375rem;
  }
  .row {
    position: relative;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    min-height: 2.25rem;
    padding: 0.125rem 0.75rem 0.25rem 0.375rem;
    border-radius: 0.75rem;
  }
  .row:hover,
  .row.is-active {
    background: var(--color-secondary);
  }
  .row.is-on {
    background: var(--color-sel);
  }
  .star {
    position: relative;
    z-index: 1;
    display: grid;
    flex: none;
    place-items: center;
    width: 1.5rem;
    height: 1.5rem;
    border-radius: 50%;
    color: var(--color-txtsecondary);
    opacity: 0.35;
  }
  .row:hover .star,
  .star:focus-visible {
    opacity: 1;
  }
  .star.is-pinned {
    color: var(--color-warning);
    opacity: 1;
  }
  .what {
    display: flex;
    flex: 1;
    align-items: center;
    gap: 0.25rem 0.75rem;
    min-width: 0;
  }
  .row.is-opened {
    align-items: flex-start;
    padding-block: 0.375rem;
  }
  .is-opened > .size {
    line-height: 1.5rem;
  }
  .is-opened > .what {
    flex-wrap: wrap;
  }
  .name {
    display: flex;
    align-items: center;
    gap: 0.4375rem;
    min-width: 0;
    text-align: left;
    line-height: 1.1875rem;
  }
  .name::before {
    content: "";
    position: absolute;
    inset: 0;
    border-radius: 0.75rem;
  }
  .is-on > .what > .name {
    font-weight: 600;
  }
  .quant {
    flex: none;
    font-size: 0.8125rem;
    font-weight: 400;
    color: var(--color-txtsecondary);
    white-space: nowrap;
  }
  .live {
    position: relative;
    z-index: 1;
    flex: none;
    width: 0.4375rem;
    height: 0.4375rem;
    border-radius: 50%;
    background: var(--color-success);
  }
  .size {
    flex: none;
    min-width: 3.75rem;
    font-size: 0.8125rem;
    font-variant-numeric: tabular-nums;
    text-align: right;
    color: var(--color-txtsecondary);
  }
</style>
