<script lang="ts">
  // An amount of memory, as a segmented bar. Bars say how much; the LED drawings
  // say what is happening. The two never swap jobs.
  import { tip } from "../lib/tooltip";
  import { gbText } from "../lib/cards";

  export interface Seg {
    gb: number;
    color: string;
    label?: string;
    /** Another model's share, on a page about this one. */
    hatch?: boolean;
  }
  interface Props {
    segments: readonly Seg[];
    totalGB: number;
    height?: number;
    class?: string;
    label?: string;
  }
  let { segments, totalGB, height = 12, class: cls = "", label = "" }: Props = $props();

  const sum = $derived(segments.reduce((a, s) => a + Math.max(0, s.gb), 0));
  // Past the card's size the bar is scaled to what is asked for, and the part
  // that does not fit is striped red over its end.
  const scale = $derived(Math.max(totalGB, sum, 0.001));
  const over = $derived(Math.max(0, sum - totalGB));
  const shown = $derived(segments.filter((s) => s.gb > 0.02));
</script>

<div
  class="relative flex gap-[2px] overflow-hidden rounded-full bg-sel {cls}"
  style="height: {height}px"
  role="img"
  aria-label={label || `${gbText(sum)} of ${gbText(totalGB)}`}
>
  {#each shown as s, i (i)}
    <i
      class="block h-full min-w-[2px] shrink-0 transition-[width] duration-150 {s.hatch ? 'hatch' : ''}"
      style="width: {(s.gb / scale) * 100}%; {s.hatch ? '' : `background-color: ${s.color}`}"
      use:tip={s.label ? `${s.label}: ${gbText(s.gb)}` : undefined}
    ></i>
  {/each}
  {#if over > 0.05}
    <i class="hatch-over absolute inset-y-0 right-0 block" style="width: {Math.max(4, (over / scale) * 100)}%" use:tip={`${gbText(over)} too much`}></i>
  {/if}
</div>
