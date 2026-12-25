<script lang="ts">
  // What the assistant is doing before there is anything to read: a little film
  // and a few words. One look for every wait in the chat.
  import { onMount } from "svelte";
  import LedScene from "./LedScene.svelte";
  interface Props {
    label: string;
    /** 0-100, below 0 = unknown. */
    pct?: number;
    /** Show how long this line has been up. */
    clock?: boolean;
  }
  let { label, pct = -1, clock = false }: Props = $props();
  let seconds = $state(0);
  onMount(() => {
    const id = setInterval(() => seconds++, 1000);
    return () => clearInterval(id);
  });
</script>

<span class="not-prose inline-flex max-w-full items-center gap-4 text-left text-[0.9375rem]" data-burn-skip>
  <LedScene />
  <span class="min-w-0 truncate font-medium text-txtmain">{label}</span>
  {#if pct >= 0}
    <span class="shrink-0 tabular-nums text-txtsecondary">{pct}%</span>
  {:else if clock && seconds > 0}
    <span class="shrink-0 tabular-nums text-txtsecondary">{seconds} s</span>
  {/if}
</span>
