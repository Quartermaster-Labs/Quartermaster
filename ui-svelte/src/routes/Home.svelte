<script lang="ts">
  // The whole machine at a glance: its cards, what runs, what waits, what was asked.
  import { push } from "svelte-spa-router";
  import { inFlightRequests, models, versionInfo } from "../stores/api";
  import { activity, loads, running } from "../stores/activity";
  import { clock, waiting } from "../stores/inflight";
  import { cancelLoad, unload, unloading } from "../stores/loadJobs";
  import { appTitle } from "../stores/theme";
  import { cardsInUse } from "../stores/cards";
  import { gbText, noParts, partsTotal } from "../lib/cards";
  import type { Model } from "../lib/types";
  import { ago } from "../lib/when";
  import CardStage from "../components/CardStage.svelte";
  import FireField from "../components/FireField.svelte";
  import MachineFacts from "../components/MachineFacts.svelte";
  import ModelPick from "../components/ModelPick.svelte";
  import PageTop from "../components/PageTop.svelte";
  import QuickLoad from "../components/QuickLoad.svelte";
  import RequestList from "../components/RequestList.svelte";
  import Split from "../components/Split.svelte";

  const title = $derived($appTitle && $appTitle !== "Quartermaster" ? $appTitle : $versionInfo.host || "Home");
  const sub = $derived($running.length === 0 ? "Nothing is running" : $running.length === 1 ? "1 model running" : `${$running.length} models running`);
  // Measured, so it adds up with the bar above it; the plan only until there is a reading.
  function takes(m: Model): string {
    const gb = $cardsInUse.reduce((a, c) => a + partsTotal(c.models[m.id] ?? noParts()), 0) || m.estVramGB || m.sizeGB || 0;
    return gb ? gbText(gb) : "";
  }
  function says(id: string): string {
    const a = $activity[id];
    if (!a) return "";
    if (a.mode === "loading") return ($loads[id]?.left ?? -1) > 0 ? `Loading, about ${$loads[id].left} s left` : "Loading";
    if (a.progress >= 0) return `${a.label}, ${Math.round(a.progress * 100)}%`;
    return a.requests > 1 ? `${a.label}, ${a.requests} at once` : a.label;
  }
</script>

<div class="flex h-full flex-col">
  <PageTop {title} {sub} />
  <Split line>
    {#if $running.length === 0}
      <p class="-mt-1 mb-4 text-sm text-txtsecondary">
        {$models.length ? "A model loads by itself when an app asks for one, or pick one below." : "No models yet. Discover finds one that fits this machine."}
      </p>
    {/if}
    <CardStage />

    {#if $running.length}
      <h2 class="mb-0.5 mt-7 text-base">Running</h2>
      {#each $running as m (m.id)}
        {@const a = $activity[m.id]}
        <ModelPick model={m} note={says(m.id)} lit={a?.mode !== "idle"}>
          <FireField mode={a?.mode ?? "idle"} progress={a?.progress} tps={a?.tps} tokens={a?.tokens} pitch={6} history={[0]} class="h-[34px] min-w-0 flex-1 max-sm:hidden" />
          <span class="w-24 shrink-0 text-right text-sm max-sm:hidden">
            {#if a?.mode === "generating" && a.tps > 0}{a.tps.toFixed(0)} <span class="text-txtsecondary">tokens/s</span>{/if}
          </span>
          <span class="w-20 shrink-0 text-right text-sm max-sm:ml-auto">{takes(m)}</span>
          {#if m.state === "starting"}
            <button class="btn w-20 shrink-0 justify-center" onclick={() => cancelLoad(m.id)}>Cancel</button>
          {:else}
            <button class="btn w-20 shrink-0 justify-center" disabled={unloading.has(m.id) || m.state === "stopping"} onclick={() => void unload(m.id)}>Unload</button>
          {/if}
        </ModelPick>
      {/each}
    {/if}

    {#if $waiting.length}
      <h2 class="mb-0.5 mt-5 text-base">Waiting</h2>
      {#each $waiting as w (w.model.id)}
        <ModelPick model={w.model} note={`Asked for ${ago(w.since, $clock)}`}>
          <span class="min-w-0 flex-1 truncate text-sm text-txtsecondary">
            Loads when there is room for it{w.count > 1 ? `, ${w.count} requests` : ""}
          </span>
        </ModelPick>
      {/each}
    {/if}

    {#if $running.length === 0 && $models.length}
      <QuickLoad />
    {:else if !$models.length}
      <button class="btn btn--primary mt-5" onclick={() => push("/browse")}>Find a model</button>
    {/if}

    <h2 class="mb-1 mt-6 text-base">Requests{#if $inFlightRequests > 1}<span class="ml-2 text-sm font-normal text-txtsecondary">{$inFlightRequests} now</span>{/if}</h2>
    <RequestList limit={8} />
    {#snippet side()}<MachineFacts />{/snippet}
  </Split>
</div>
