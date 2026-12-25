<script lang="ts">
  // A page's body: the main column, and beside it a panel of details. With too little
  // room for both, the panel goes under the column and the two scroll as one. The
  // parent must be a column (`flex flex-col`) of known height: this fills it.
  import type { Snippet } from "svelte";
  import { room } from "../lib/room";
  let { children, side, line = false }: { children: Snippet; side?: Snippet; line?: boolean } = $props();
</script>

<div class="flex min-h-0 flex-1 overflow-hidden snug:block snug:overflow-y-auto {line ? 'border-t border-border' : ''}">
  <div class="pretty-scroll min-w-0 flex-1 overflow-y-auto snug:overflow-visible">
    <div use:room><div class="px-7 pb-10 pt-[1.375rem] snug:px-4">{@render children()}</div></div>
  </div>
  {#if side}
    <aside class="pretty-scroll w-[clamp(16rem,32%,20.625rem)] shrink-0 overflow-y-auto border-l border-border px-6 pb-10 pt-[1.375rem] snug:w-full snug:overflow-visible snug:border-l-0 snug:border-t narrow:px-5 snug:px-4">
      {@render side()}
    </aside>
  {/if}
</div>
