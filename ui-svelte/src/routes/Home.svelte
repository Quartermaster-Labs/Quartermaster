<script lang="ts">
  // The whole machine at a glance: its cards, what runs, what waits, what was asked.
  import { push } from "svelte-spa-router";
  import { inFlightRequests, models, versionInfo } from "../stores/api";
  import { activity, lastRun, loads, running } from "../stores/activity";
  import { clock, waiting } from "../stores/inflight";
  import { cancelLoad, unload, unloading } from "../stores/loadJobs";
  import { appTitle } from "../stores/theme";
  import { cardsInUse } from "../stores/cards";
  import { gbText, noParts, partsTotal } from "../lib/cards";
  import type { Model } from "../lib/types";
  import { modelCategory } from "../lib/modelUtils";
  import { speeds } from "../lib/speeds";
  import { tip } from "../lib/tooltip";
  import { ago } from "../lib/when";
  import ConnectApp from "../components/ConnectApp.svelte";
  import CardStage from "../components/CardStage.svelte";
  import FireField from "../components/FireField.svelte";
  import MachineFacts from "../components/MachineFacts.svelte";
  import ModelPick from "../components/ModelPick.svelte";
  import QuickLoad from "../components/QuickLoad.svelte";
  import RequestList from "../components/RequestList.svelte";
  import Split from "../components/Split.svelte";
  import { HardDriveDownload, MonitorSmartphone } from "lucide-svelte";
  import { machineState, type Machine } from "../lib/machines";
  import { viewed } from "../lib/machineView";
  import { openPlayground } from "../lib/nav";
  import { addingMachine, machines, showMachine } from "../stores/machines";

  let connecting = $state("");
  const title = $derived($appTitle && $appTitle !== "Quartermaster" ? $appTitle : $versionInfo.host || "Home");
  // Measured, so it adds up with the bar above it; the plan only until there is a reading.
  function takes(m: Model): string {
    const gb = $cardsInUse.reduce((a, c) => a + partsTotal(c.models[m.id] ?? noParts()), 0) || m.estVramGB || m.sizeGB || 0;
    return gb ? gbText(gb) : "";
  }
  // Without models of its own, this computer is here for those of another one.
  const others = $derived(viewed || $models.length ? [] : ($machines?.machines ?? []));
  function doing(m: Machine): string {
    const st = machineState(m, Date.now());
    if (!st.use) return st.text;
    return m.info?.running.length ? `Running ${m.info.running.map((r) => r.name || r.id).join(", ")}` : "Nothing running";
  }
  function addMachine(): void {
    addingMachine.set(true);
    void push("/machines");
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
  <!-- No PageTop: nothing to pick or do up there, and the page says the rest. -->
  <h2 class="sr-only">{title}</h2>
  <Split line>
    {#if $running.length === 0}
      <p class="-mt-1 mb-4 text-sm text-txtsecondary">
        {$models.length ? "A model loads by itself when an app asks for one, or pick one below." : others.length ? "This computer has no models of its own. It uses the ones on your other machines." : "No models yet."}
      </p>
    {/if}
    <CardStage />

    {#if $running.length}
      <h2 class="mb-0.5 mt-7 text-base">Running</h2>
      {#each $running as m (m.id)}
        {@const a = $activity[m.id]}
        <ModelPick model={m} note={says(m.id)} lit={a?.mode !== "idle"}>
          <FireField mode={a?.mode ?? "idle"} progress={a?.progress} tps={a?.tps} tokens={a?.tokens} pitch={6} history={[0]} class="h-[34px] min-w-0 flex-1 snug:hidden" />
          <span class="w-20 shrink-0 text-right text-sm snug:ml-auto">{takes(m)}</span>
          <button class="btn shrink-0" use:tip={"The address, the model's name and ready settings for pi, OpenCode, Codex and others"} onclick={() => (connecting = m.id)}>Connect</button>
          {#if m.state === "starting"}
            <button class="btn w-20 shrink-0 justify-center" onclick={() => cancelLoad(m.id)}>Cancel</button>
          {:else}
            <button class="btn w-20 shrink-0 justify-center" disabled={unloading.has(m.id) || m.state === "stopping"} onclick={() => void unload(m.id)}>Unload</button>
          {/if}
        </ModelPick>
        {#if modelCategory(m) === "llm"}
          {@const s = speeds(a, $lastRun[m.id])}
          <!-- In line with the name above. -->
          <dl class="mb-3 ml-[3.375rem] mt-0.5 grid grid-cols-3 gap-x-4 whitespace-nowrap text-sm tabular-nums tight:ml-0 tight:grid-cols-[auto_auto_auto]">
            {#each [["Prompt processing", s.prompt], ["Generation", s.generation], ["First token", s.firstToken]] as [k, v] (k)}
              <div class="flex min-w-0 flex-col-reverse">
                <dt class="text-label text-txtsecondary">{k}</dt>
                <dd class="font-medium">{v}</dd>
              </div>
            {/each}
          </dl>
        {/if}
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
    {:else if others.length}
      <h2 class="mb-0.5 mt-7 text-base">Machines</h2>
      {#each others as m (m.id)}
        {@const st = machineState(m, Date.now())}
        <div class="flex min-h-[3.875rem] items-center gap-3.5">
          <span class="grid h-10 w-10 shrink-0 place-items-center rounded-lg bg-surface {st.use ? 'text-primary' : 'text-txtsecondary'}"><MonitorSmartphone size={18} /></span>
          <span class="min-w-0 flex-1 leading-[1.1875rem]">
            <span class="block truncate font-medium">{m.name}</span>
            <span class="block truncate text-label text-txtsecondary">{doing(m)}</span>
          </span>
          {#if st.view}<button class="btn shrink-0" onclick={() => void showMachine(m)}>Open its dashboard</button>{/if}
        </div>
      {/each}
      <div class="mt-3 flex flex-wrap gap-2">
        <button class="btn btn--primary" onclick={() => openPlayground()}>Open the playground</button>
        <button class="btn" onclick={() => push("/browse")}>Find a model for this computer</button>
      </div>
    {:else if !$models.length}
      <h2 class="mb-2.5 mt-7 text-base">Where should models run?</h2>
      <div class="grid max-w-[44rem] grid-cols-2 gap-3 snug:grid-cols-1">
        {@render way(HardDriveDownload, "On this computer", "Discover finds a model that fits it", () => void push("/browse"))}
        {#if !viewed}{@render way(MonitorSmartphone, "On another computer of mine", "Connect to it with a code. Nothing to download here", addMachine)}{/if}
      </div>
    {/if}

    <h2 class="mb-1 mt-6 text-base">Requests{#if $inFlightRequests > 1}<span class="ml-2 text-sm font-normal text-txtsecondary">{$inFlightRequests} now</span>{/if}</h2>
    <RequestList limit={8} />
    {#snippet side()}<MachineFacts />{/snippet}
  </Split>
</div>

{#snippet way(Icon: typeof HardDriveDownload, title: string, text: string, go: () => void)}
  <button type="button" class="flex items-start gap-3.5 rounded-xl bg-surface p-4 text-left transition-colors hover:bg-sel" onclick={go}>
    <Icon size={20} class="mt-0.5 shrink-0 text-primary" />
    <span class="min-w-0">
      <span class="block font-medium">{title}</span>
      <span class="mt-1 block text-sm text-txtsecondary">{text}</span>
    </span>
  </button>
{/snippet}
{#if connecting}<ConnectApp model={connecting} onclose={() => (connecting = "")} />{/if}
