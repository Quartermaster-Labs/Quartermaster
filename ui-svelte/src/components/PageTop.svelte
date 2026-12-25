<script lang="ts">
  // The first row of every page: its name, one quiet line about it, its actions.
  import type { Snippet } from "svelte";
  interface Props {
    title: string;
    sub?: string;
    /** Between the title and the actions. */
    children?: Snippet;
    actions?: Snippet;
  }
  let { title, sub = "", children, actions }: Props = $props();
</script>

<header class="flex min-h-14 shrink-0 flex-wrap items-center gap-x-3 gap-y-2 py-2 pl-7 pr-5 max-md:pl-4 max-md:pr-3">
  <h2 class="min-w-0 truncate">{title}</h2>
  {#if sub}<span class="min-w-0 truncate text-sm text-txtsecondary">{sub}</span>{/if}
  {@render children?.()}
  {#if actions}<div class="ml-auto flex items-center gap-2">{@render actions()}</div>{/if}
</header>
