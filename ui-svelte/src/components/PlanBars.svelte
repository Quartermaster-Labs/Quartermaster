<script lang="ts">
  // What a model will take: a bar per card, then what it is made of.
  import { cards } from "../stores/cards";
  import { gbText, PART_COLOR, PART_KEYS, PART_LABEL, partsTotal, type Parts } from "../lib/cards";
  import MemoryBar from "./MemoryBar.svelte";
  interface Props {
    parts: Parts;
    placed: readonly Parts[];
    /** False = only the total is known. */
    detailed?: boolean;
    ramGB?: number;
    /** What the first part is, when it is more than the weights. */
    labels?: Partial<typeof PART_LABEL>;
    /** Cards side by side and the parts in one line, for the top of a page. */
    across?: boolean;
  }
  let { parts, placed, detailed = true, ramGB = 0, labels = {}, across = false }: Props = $props();
</script>

<div class={across ? "flex flex-wrap gap-x-6 gap-y-2" : ""}>
{#each $cards as c, i (c.id)}
  {@const p = placed[i]}
  {#if p}
    <div class={across ? "min-w-48" : ""} style={across ? `flex: ${c.totalGB} 1 0` : ""}>
    {#if $cards.length > 1}
      <div class="mb-1.5 flex gap-2 text-label {i || across ? '' : 'mt-3'}">
        <span class="truncate text-txtsecondary">{c.name}</span>
        <span class="ml-auto shrink-0">{partsTotal(p).toFixed(1)} of {gbText(c.totalGB)}</span>
      </div>
    {/if}
    <MemoryBar class={$cards.length > 1 && !across ? "mb-3.5" : ""} totalGB={c.totalGB} segments={PART_KEYS.map((k) => ({ gb: p[k], color: PART_COLOR[k], label: PART_LABEL[k] }))} />
    </div>
  {/if}
{/each}
</div>
{#if across}
  <dl class="mt-2 flex flex-wrap gap-x-5 gap-y-1 text-label">
    {#each detailed ? PART_KEYS.filter((k) => parts[k] > 0.05) : [] as k (k)}
      <div class="flex items-center gap-1.5"><i class="h-2 w-2 rounded-[3px]" style="background: {PART_COLOR[k]}"></i><dt class="text-txtsecondary">{labels[k] ?? PART_LABEL[k]}</dt><dd>{gbText(parts[k])}</dd></div>
    {/each}
    {#if ramGB > 0.05}<div class="flex gap-1.5"><dt class="text-txtsecondary">RAM</dt><dd>{gbText(ramGB)}</dd></div>{/if}
  </dl>
{:else}
<dl class="mt-3.5 grid grid-cols-[1fr_auto] gap-y-2 text-sm">
  {#if detailed}
    {#each PART_KEYS as k (k)}
      {#if parts[k] > 0.05}
        <dt class="flex items-center gap-[9px] text-txtsecondary"><i class="h-[9px] w-[9px] rounded-[3px]" style="background: {PART_COLOR[k]}"></i>{labels[k] ?? PART_LABEL[k]}</dt>
        <dd class="text-right">{gbText(parts[k])}</dd>
      {/if}
    {/each}
  {/if}
  {#if ramGB > 0.05}
    <dt class="text-txtsecondary">RAM</dt>
    <dd class="text-right">{gbText(ramGB)}</dd>
  {/if}
</dl>
{/if}
