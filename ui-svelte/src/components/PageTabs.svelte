<script lang="ts" generics="T extends string">
  // Underlined tabs: a row of their own, or `bare` inside a PageTop.
  import type { Snippet } from "svelte";
  interface Props {
    tabs: readonly { id: T; label: string; count?: number }[];
    active: T;
    onpick: (id: T) => void;
    label?: string;
    bare?: boolean;
    children?: Snippet;
  }
  let { tabs, active, onpick, label = "Sections", bare = false, children }: Props = $props();
</script>

<div class="flex items-stretch gap-6 narrow:gap-4 {bare ? 'min-w-0 self-stretch' : 'h-10 shrink-0 border-b border-border pl-7 pr-5 snug:pl-4 snug:pr-3'}">
  <div class="flex min-w-0 items-stretch gap-6 overflow-x-auto narrow:gap-4 [scrollbar-width:none]" role="tablist" aria-label={label}>
    {#each tabs as t (t.id)}
      <button
        type="button"
        role="tab"
        aria-selected={active === t.id}
        class="-mb-px flex shrink-0 items-center gap-1.5 border-b-2 text-sm transition-colors {active === t.id
          ? 'border-txtmain font-medium text-txtmain'
          : 'border-transparent text-txtsecondary hover:text-txtmain'}"
        onclick={() => onpick(t.id)}
      >
        {t.label}
        {#if t.count !== undefined}<span class="font-normal text-txtsecondary">{t.count}</span>{/if}
      </button>
    {/each}
  </div>
  {#if children}<div class="ml-auto flex shrink-0 items-center gap-2">{@render children()}</div>{/if}
</div>
