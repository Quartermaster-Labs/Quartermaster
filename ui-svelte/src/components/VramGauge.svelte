<script lang="ts">
  import { tip } from "../lib/tooltip";
  // Horizontal VRAM usage bar. Two modes:
  //  - single (default): one fill from used/total. Color shifts flame → warning
  //    (>85%) → error (>95%, OOM risk).
  //  - segmented: pass `segments` to split the fill (e.g. System vs Model). Each
  //    segment is hoverable (native tooltip) and shown in a small legend.
  //    Segments sit 2px apart on the rounded track, so neighbours with close
  //    colours (weights / draft, both primary) still read as separate slices,
  //    and a floor width keeps a sliver like checkpoints from vanishing.
  //  - correction: an amount the segments over-state (QM's measured credit).
  //    Drawn hatched over the END of the fill rather than as one more slice,
  //    because it is taken off the parts, not added to them: the solid fill up
  //    to the hatch is what usedMb says the load will hold.
  interface Segment {
    label: string;
    mb: number;
    class: string;
    detail?: string;
  }

  let {
    usedMb,
    totalMb,
    height = "0.5rem",
    showLabel = true,
    segments,
    showLegend = true,
    correction,
  }: {
    usedMb: number;
    totalMb: number;
    height?: string;
    showLabel?: boolean;
    segments?: Segment[];
    showLegend?: boolean;
    correction?: Segment;
  } = $props();

  const pct = $derived(totalMb > 0 ? Math.min(100, (usedMb / totalMb) * 100) : 0);
  const gb = (mb: number): string => (mb / 1024).toFixed(1);
  const barColor = $derived(pct >= 95 ? "bg-error" : pct >= 85 ? "bg-warning" : "bg-primary");
  const corrMb = $derived(correction && correction.mb > 0 ? correction.mb : 0);
  const rawMb = $derived((segments ?? []).reduce((a, s) => a + Math.max(0, s.mb), 0));
  // With a correction the parts can sum past the track (a 22.6 GB raw estimate
  // on a 21.8 GB budget whose corrected 21.1 fits). Squeezing them into the
  // track would misplace the hatch, so the bar is scaled to the raw sum and a
  // tick marks where the budget ends.
  const scaleMb = $derived(corrMb > 0 ? Math.max(totalMb, rawMb) : totalMb);
  const segPct = (mb: number): number => (scaleMb > 0 ? Math.min(100, (mb / scaleMb) * 100) : 0);
  const budgetTick = $derived(scaleMb > totalMb && totalMb > 0 ? (totalMb / scaleMb) * 100 : 0);
  const shown = $derived((segments ?? []).filter((s) => s.mb > 0));
  // How much of each segment the correction covers, walking back from the end
  // of the fill. Drawn INSIDE each segment so the hatch follows the flex
  // layout (gaps, shrink) exactly instead of a %-positioned overlay drifting
  // past the fill's end.
  // Whether the fill reaches the track's rounded end, where the pill's clip
  // would shave the corners off a square hatch outline. Not a MB question:
  // the 2px gaps and the 2px floor are fixed pixels, so on a narrow gauge a
  // 96% fill already shrinks into the end. Mirrors the flex layout (basis =
  // segPct, floored at min-w, plus gaps) against the measured track width.
  // Computed, not read off the DOM: the segments animate their width.
  const GAP_PX = 2; // gap-0.5
  const MIN_SEG_PX = 2; // min-w-0.5
  let trackW = $state(0);
  const fillsTrack = $derived.by(() => {
    if (scaleMb <= 0) return false;
    if (rawMb >= scaleMb) return true;
    if (trackW <= 0) return false;
    const used = shown.reduce((a, s) => a + Math.max(MIN_SEG_PX, (segPct(s.mb) / 100) * trackW), 0);
    return used + GAP_PX * Math.max(0, shown.length - 1) >= trackW - 1;
  });
  const covered = $derived.by(() => {
    const out = new Array<number>(shown.length).fill(0);
    let left = corrMb;
    for (let i = shown.length - 1; i >= 0 && left > 0; i--) {
      out[i] = Math.min(shown[i].mb, left);
      left -= out[i];
    }
    return out;
  });
</script>

<div class="w-full">
  <div class="relative flex w-full gap-0.5 rounded-full bg-secondary overflow-hidden" style="height: {height}" bind:clientWidth={trackW}>
    {#if segments && segments.length}
      {#each shown as seg, i (seg.label)}
        <!-- flex-basis, shrinkable: the gaps come out of the segments instead of
             pushing the last one past the track's end. -->
        <div
          class="relative h-full min-w-0.5 {seg.class} transition-all duration-500"
          style="flex: 0 1 {segPct(seg.mb)}%"
          use:tip={`${seg.label}: ${gb(seg.mb)} GB - ${seg.detail ?? ''}`}
        >
          {#if correction && covered[i] > 0}
            <div
              class="vram-correction absolute inset-y-0 right-0"
              class:rounded-r-full={fillsTrack && i === shown.length - 1}
              class:rounded-l-full={i === 0 && covered[i] >= seg.mb}
              style="width: {(covered[i] / seg.mb) * 100}%"
              use:tip={`${correction.label}: -${gb(correction.mb)} GB - ${correction.detail ?? ''}`}
            ></div>
          {/if}
        </div>
      {/each}
    {:else}
      <div class="h-full {barColor} transition-all duration-500" style="width: {pct}%"></div>
    {/if}
    {#if budgetTick > 0}
      <div
        class="absolute inset-y-0 w-px bg-txtsecondary"
        style="left: {budgetTick}%"
        use:tip={`Budget: ${gb(totalMb)} GB`}
      ></div>
    {/if}
  </div>

  {#if showLabel}
    <div class="mt-1 flex justify-between font-mono text-xs text-txtsecondary tabular-nums">
      <span>{gb(usedMb)} / {gb(totalMb)} GB</span>
      <span>{pct.toFixed(0)}%</span>
    </div>
  {/if}

  {#if segments && segments.length && showLegend}
    <div class="mt-1.5 flex flex-wrap gap-x-4 gap-y-1 font-mono text-[0.65rem] text-txtsecondary">
      {#each segments as seg (seg.label)}
        <span class="flex items-center gap-1" use:tip={seg.detail}>
          <span class="inline-block w-1.5 h-1.5 rounded-sm {seg.class}"></span>
          <span class="lowercase">{seg.label}</span>
          <span class="text-txtmain tabular-nums">{gb(seg.mb)}G</span>
        </span>
      {/each}
      {#if correction && correction.mb > 0}
        <span class="flex items-center gap-1" use:tip={correction.detail}>
          <span class="vram-correction inline-block w-1.5 h-1.5 rounded-sm"></span>
          <span class="lowercase">{correction.label}</span>
          <span class="text-txtmain tabular-nums">-{gb(correction.mb)}G</span>
        </span>
      {/if}
    </div>
  {/if}
</div>

<style>
  /* The page colour striped over the slices it covers, so they show through cut
     up (--color-secondary is a 10% tint and vanished over the fill). Reads as
     "taken off" in both themes without a new token. */
  .vram-correction {
    background: repeating-linear-gradient(
      -45deg,
      var(--color-background) 0 2px,
      transparent 2px 4px
    );
    outline: 1px solid var(--color-txtsecondary);
    outline-offset: -1px;
  }
</style>
