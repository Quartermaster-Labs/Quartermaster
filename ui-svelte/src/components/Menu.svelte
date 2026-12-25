<script lang="ts" module>
  export interface MenuItem {
    label: string;
    /** Second line, small. */
    note?: string;
    danger?: boolean;
    disabled?: boolean;
    run: () => void;
  }
</script>

<script lang="ts">
  // A button with a short list of actions under it.
  import { Ellipsis } from "lucide-svelte";
  import { tip } from "../lib/tooltip";
  let { items, label = "More", class: cls = "icon-btn", icon: Icon = Ellipsis }: { items: readonly (MenuItem | null)[]; label?: string; class?: string; icon?: typeof Ellipsis } = $props();

  let open = $state(false);
  let root: HTMLElement;
  let list = $state<HTMLElement | undefined>();
  $effect(() => {
    if (!open) return;
    list?.querySelector<HTMLElement>("button")?.focus();
    const down = (e: PointerEvent) => {
      if (!root.contains(e.target as Node)) open = false;
    };
    window.addEventListener("pointerdown", down, true);
    return () => window.removeEventListener("pointerdown", down, true);
  });
  function onkeydown(e: KeyboardEvent): void {
    if (!open) return;
    if (e.key === "Escape") {
      e.stopPropagation();
      open = false;
      root.querySelector("button")?.focus();
    }
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    const all = [...(list?.querySelectorAll<HTMLElement>("button:not(:disabled)") ?? [])];
    const i = all.indexOf(document.activeElement as HTMLElement);
    all[(i + (e.key === "ArrowDown" ? 1 : -1) + all.length) % all.length]?.focus();
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div bind:this={root} class="relative inline-flex" {onkeydown}>
  <button type="button" class={cls} aria-haspopup="menu" aria-expanded={open} aria-label={label} use:tip={open ? "" : label} onclick={() => (open = !open)}>
    <Icon size={17} />
  </button>
  {#if open}
    <div bind:this={list} role="menu" class="absolute right-0 top-full z-40 mt-1.5 w-64 rounded-lg border border-border bg-background p-1.5 shadow-xl">
      {#each items as it, i (i)}
        {#if it}
          <button
            type="button"
            role="menuitem"
            disabled={it.disabled}
            class="block w-full rounded-md px-2.5 py-1.5 text-left text-sm transition-colors enabled:hover:bg-surface disabled:opacity-50 {it.danger ? 'text-error' : ''}"
            onclick={() => {
              open = false;
              it.run();
            }}
          >
            {it.label}
            {#if it.note}<span class="block truncate text-label text-txtsecondary">{it.note}</span>{/if}
          </button>
        {:else}
          <div class="mx-2.5 my-1.5 border-t border-border"></div>
        {/if}
      {/each}
    </div>
  {/if}
</div>
