<script lang="ts">
  // A few models to start with: pinned first, then the ones loaded most.
  import { buildRows, pickQuant } from "../lib/modelTable";
  import { gbText } from "../lib/cards";
  import { loadCounts, models } from "../stores/api";
  import { favorites } from "../stores/modelPrefs";
  import { pendingLoads, startLoad } from "../stores/loadJobs";
  import ModelPick from "./ModelPick.svelte";
  let { title = "Load a model", count = 6 }: { title?: string; count?: number } = $props();

  const picks = $derived.by(() => {
    const rows = buildRows($models.filter((m) => !m.peerID)).filter((r) => !r.live && !r.unlisted);
    const n = (r: (typeof rows)[number]) =>
      ($favorites.includes(r.key) ? 1e9 : 0) + r.quants.reduce((a, q) => a + [q.base, ...q.variants.map((v) => v.model)].reduce((b, m) => b + ($loadCounts[m.id] ?? 0), 0), 0);
    return rows.map((r) => ({ m: pickQuant(r).base, n: n(r) })).sort((a, b) => b.n - a.n).slice(0, count).map((x) => x.m);
  });
</script>

{#if picks.length}
  <h2 class="mb-1.5 mt-7 text-base">{title}</h2>
  <div class="grid grid-cols-2 gap-x-9 max-md:grid-cols-1">
    {#each picks as m (m.id)}
      <ModelPick model={m} note={m.estVramGB || m.sizeGB ? gbText(m.estVramGB || m.sizeGB || 0) : ""}>
        <button class="btn btn--quiet ml-auto shrink-0" disabled={$pendingLoads[m.id]} onclick={() => void startLoad(m.id)}>{$pendingLoads[m.id] ? "Loading" : "Load"}</button>
      </ModelPick>
    {/each}
  </div>
{/if}
