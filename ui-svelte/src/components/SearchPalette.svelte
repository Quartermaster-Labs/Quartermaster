<script lang="ts">
  // Ctrl K: go to any model or page by typing a few letters of its name.
  import { push } from "svelte-spa-router";
  import { Search } from "lucide-svelte";
  import { models } from "../stores/api";
  import { buildRows, filterRows, pickQuant, sortRows } from "../lib/modelTable";
  import { modelCategory } from "../lib/modelUtils";
  import { CATEGORY_ICON } from "../lib/categoryIcon";
  import { modelTitle } from "../lib/modelName";
  import { modelPath } from "../lib/nav";
  import { favorites } from "../stores/modelPrefs";

  interface Page {
    label: string;
    path?: string;
    run?: () => void;
    icon: typeof Search;
  }
  let { open = $bindable(false), pages }: { open?: boolean; pages: Page[] } = $props();

  let q = $state("");
  let at = $state(0);
  let input = $state<HTMLInputElement>();
  let list = $state<HTMLElement>();
  let from: Element | null = null;

  $effect(() => {
    if (!open) return;
    from = document.activeElement;
    q = "";
    at = 0;
    requestAnimationFrame(() => input?.focus());
  });

  interface Hit {
    key: string;
    label: string;
    note: string;
    icon: typeof Search;
    go: () => void;
  }
  const hits = $derived.by<Hit[]>(() => {
    if (!open) return [];
    const needle = q.trim();
    const p = pages
      .filter((x) => x.label.toLowerCase().includes(needle.toLowerCase()))
      .map((x) => ({ key: `p:${x.label}`, label: x.label, note: "", icon: x.icon, go: () => (x.path ? void push(x.path) : x.run?.()) }));
    // Dashes and spaces are the same thing to someone typing a name.
    const rows = buildRows($models.filter((m) => !m.peerID));
    const words = needle.toLowerCase().split(/[\s-]+/).filter(Boolean);
    const found = words.reduce((r, w) => filterRows(r, { search: w, state: "all", showUnlisted: true }), rows);
    const m = sortRows(found, "name", "asc", { favorites: new Set($favorites) })
      .slice(0, needle ? 30 : 6)
      .map((r) => {
        const base = pickQuant(r).base;
        return {
          key: `m:${r.key}`,
          label: modelTitle(base),
          note: r.live ? "Running" : pickQuant(r).quant,
          icon: CATEGORY_ICON[modelCategory(base)] as typeof Search,
          go: () => void push(modelPath(base.id)),
        };
      });
    return needle ? [...m, ...p] : [...p, ...m];
  });

  function close(): void {
    open = false;
    if (from instanceof HTMLElement) from.focus();
  }
  function pick(h: Hit | undefined): void {
    if (!h) return;
    open = false;
    h.go();
  }
  function onkeydown(e: KeyboardEvent): void {
    if (e.key === "Escape") close();
    else if (e.key === "Enter") pick(hits[at]);
    else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      const n = hits.length;
      if (n) at = (at + (e.key === "ArrowDown" ? 1 : n - 1)) % n;
      requestAnimationFrame(() => list?.children[at]?.scrollIntoView({ block: "nearest" }));
    } else return;
    e.preventDefault();
    e.stopPropagation();
  }
</script>

{#if open}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="fixed inset-0 z-50 bg-black/40" onclick={close}></div>
  <div
    class="fixed left-1/2 top-[12%] z-50 flex w-[35rem] max-w-[calc(100vw/var(--qm-scale)-2rem)] -translate-x-1/2 flex-col overflow-hidden rounded-xl bg-surface-2 shadow-2xl shadow-black/40"
    role="dialog"
    aria-modal="true"
    aria-label="Search"
  >
    <div class="flex items-center gap-3 border-b border-card-border-inner px-4">
      <Search size={17} class="shrink-0 text-txtsecondary" />
      <input
        bind:this={input}
        bind:value={q}
        oninput={() => (at = 0)}
        {onkeydown}
        placeholder="Find a model or a page"
        aria-label="Find a model or a page"
        role="combobox"
        aria-expanded="true"
        aria-controls="qm-search-list"
        aria-activedescendant={hits[at] ? `qm-hit-${at}` : undefined}
        class="h-13 w-full bg-transparent text-[0.9375rem] outline-none placeholder:text-txtsecondary"
      />
    </div>
    <div bind:this={list} id="qm-search-list" role="listbox" class="max-h-[calc(50vh/var(--qm-scale))] overflow-y-auto p-2 pretty-scroll">
      {#each hits as h, i (h.key)}
        <!-- svelte-ignore a11y_click_events_have_key_events -->
        <div
          id="qm-hit-{i}"
          role="option"
          tabindex="-1"
          aria-selected={i === at}
          class="flex h-9 cursor-pointer items-center gap-3 rounded-md px-3 text-sm {i === at ? 'bg-sel' : ''}"
          onpointermove={() => (at = i)}
          onclick={() => pick(h)}
        >
          <h.icon size={16} class="shrink-0 text-txtsecondary" />
          <span class="truncate">{h.label}</span>
          <span class="ml-auto shrink-0 text-label text-txtsecondary">{h.note}</span>
        </div>
      {:else}
        <p class="px-3 py-6 text-center text-sm text-txtsecondary">Nothing is called that.</p>
      {/each}
    </div>
  </div>
{/if}
