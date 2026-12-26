<script lang="ts" module>
  export interface MenuItem {
    label: string;
    /** Second line, small. */
    note?: string;
    danger?: boolean;
    /** A status dot in front: a background class. */
    dot?: string;
    /** The one of several that is chosen now. */
    on?: boolean;
    disabled?: boolean;
    run: () => void;
  }
</script>

<script lang="ts">
  // A button with a short list of actions under it.
  import type { Snippet } from "svelte";
  import { Check, Ellipsis } from "lucide-svelte";
  import { menuStyle } from "../lib/popupPlace";
  import { tip } from "../lib/tooltip";
  let { items, label = "More", class: cls = "icon-btn", icon: Icon = Ellipsis, trigger }: { items: readonly (MenuItem | null)[]; label?: string; class?: string; icon?: typeof Ellipsis; trigger?: Snippet } = $props();

  let open = $state(false);
  let root: HTMLElement;
  let list = $state<HTMLElement | undefined>();
  $effect(() => {
    if (!open || !list) return;
    const place = () => list?.setAttribute("style", menuStyle(root, list));
    place();
    list.querySelector<HTMLElement>("button")?.focus({ preventScroll: true });
    const down = (e: PointerEvent) => {
      if (!root.contains(e.target as Node)) open = false;
    };
    // It is fixed to the window, so it has to follow its button through a scroll itself, and
    // goes away with it.
    const scroll = (e: Event) => {
      const at = e.target as Node;
      if (!at.contains(root)) return;
      const r = root.getBoundingClientRect();
      const view = at instanceof Element ? at.getBoundingClientRect() : { left: 0, top: 0, right: innerWidth, bottom: innerHeight };
      if (r.right <= view.left || r.left >= view.right || r.bottom <= view.top || r.top >= view.bottom) open = false;
      else place();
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
<div bind:this={root} class="relative inline-flex min-w-0" {onkeydown}>
  <button type="button" class={cls} aria-haspopup="menu" aria-expanded={open} aria-label={label} use:tip={open ? "" : label} onclick={() => (open = !open)}>
    {#if trigger}{@render trigger()}{:else}<Icon size={17} />{/if}
  </button>
  {#if open}
    <div bind:this={list} role="menu" class="pretty-scroll fixed z-[60] w-64 overflow-y-auto rounded-lg border border-border bg-background p-1.5 shadow-xl">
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
            <span class="flex items-center gap-2">
              {#if it.dot}<span class="h-2 w-2 shrink-0 rounded-full {it.dot}"></span>{/if}
              <span class="min-w-0 truncate">{it.label}</span>
              {#if it.on}<Check size={15} class="ml-auto shrink-0" />{/if}
            </span>
            {#if it.note}<span class="block truncate text-label text-txtsecondary {it.dot ? 'pl-4' : ''}">{it.note}</span>{/if}
          </button>
        {:else}
          <div class="mx-2.5 my-1.5 border-t border-border"></div>
        {/if}
      {/each}
    </div>
  {/if}
</div>
