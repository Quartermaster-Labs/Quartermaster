<script lang="ts" generics="T extends string">
  // Underlined tabs under a page's title.
  import type { Snippet } from "svelte";
  interface Props {
    tabs: readonly { id: T; label: string; count?: number }[];
    active: T;
    onpick: (id: T) => void;
    label?: string;
    children?: Snippet;
  }
  let { tabs, active, onpick, label = "Sections", children }: Props = $props();
</script>

<div class="flex h-10 shrink-0 items-stretch gap-6 border-b border-border pl-7 pr-5 max-md:gap-4 max-md:pl-4 max-md:pr-3">
  <div class="flex min-w-0 items-stretch gap-6 overflow-x-auto max-md:gap-4 [scrollbar-width:none]" role="tablist" aria-label={label}>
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
