<script lang="ts">
  // A page's body: the main column, and beside it a panel of details. With too little
  // room for both, the panel goes under the column and the two scroll as one.
  import type { Snippet } from "svelte";
  let { children, side, line = false }: { children: Snippet; side?: Snippet; line?: boolean } = $props();
</script>

<div class="flex min-h-0 flex-1 overflow-hidden max-lg:block max-lg:overflow-y-auto {line ? 'border-t border-border' : ''}">
  <div class="pretty-scroll min-w-0 flex-1 px-7 pb-10 pt-[1.375rem] lg:overflow-y-auto max-md:px-4">{@render children()}</div>
  {#if side}
    <aside class="pretty-scroll w-[330px] shrink-0 border-border px-6 pb-10 pt-[1.375rem] max-lg:w-full max-lg:border-t lg:overflow-y-auto lg:border-l max-md:px-4">
      {@render side()}
    </aside>
  {/if}
</div>
