<script lang="ts" module>
  import type { Search as Icon } from "lucide-svelte";
  export interface Hit {
    key: string;
    label: string;
    note?: string;
    icon: typeof Icon;
    go: () => void;
  }
</script>

<script lang="ts">
  // Type a few letters, go somewhere. The window behind Ctrl K in both apps;
  // what it finds is the caller's.
  import { Search } from "lucide-svelte";
  let {
    open = $bindable(false),
    find,
    placeholder,
    nothing,
  }: { open?: boolean; find: (q: string) => Hit[]; placeholder: string; nothing: string } = $props();

  let q = $state("");
  let at = $state(0);
  let input = $state<HTMLInputElement>();
  let list = $state<HTMLElement>();
  let from: Element | null = null;
  const hits = $derived(open ? find(q.trim()) : []);

  $effect(() => {
    if (!open) return;
    from = document.activeElement;
    q = "";
    at = 0;
    requestAnimationFrame(() => input?.focus());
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
        {placeholder}
        aria-label={placeholder}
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
          <span class="ml-auto shrink-0 text-label text-txtsecondary">{h.note ?? ""}</span>
        </div>
      {:else}
        <p class="px-3 py-6 text-center text-sm text-txtsecondary">{nothing}</p>
      {/each}
    </div>
  </div>
{/if}
