<script lang="ts">
  // One model: what it is doing, its parameters, its requests, its log.
  import { room } from "../lib/room";
  import { viewed } from "../lib/machineView";
  import { link } from "svelte-spa-router";
  import { ChevronRight, Pin, PinOff } from "lucide-svelte";
  import { getModelConfig, metrics, models, type ModelConfig } from "../stores/api";
  import { isUp, loads, running } from "../stores/activity";
  import { clock, waiting } from "../stores/inflight";
  import { cancelLoad, pendingLoads, reload, startLoad, unload, unloading } from "../stores/loadJobs";
  import { favorites, showIdorName, toggleFavorite } from "../stores/modelPrefs";
  import { takeOf } from "../stores/fit";
  import { gbText } from "../lib/cards";
  import { useInference } from "../lib/inference.svelte";
  import { launchSummary } from "../lib/launchSummary";
  import { modelTitle, nameParts, tokensK, variantLabel } from "../lib/modelName";
  import { buildRows } from "../lib/modelTable";
  import { modelCategory, playgroundTarget } from "../lib/modelUtils";
  import { modelPath, openModel, useModel, type ModelTab } from "../lib/nav";
  import { tip } from "../lib/tooltip";
  import { ago } from "../lib/when";
  import ConnectApp from "../components/ConnectApp.svelte";
  import CardStage from "../components/CardStage.svelte";
  import Facts from "../components/Facts.svelte";
  import FireField from "../components/FireField.svelte";
  import MachineFacts from "../components/MachineFacts.svelte";
  import ModelParameters from "../components/ModelParameters.svelte";
  import ModelLog from "../components/ModelLog.svelte";
  import PageTabs from "../components/PageTabs.svelte";
  import PageTop from "../components/PageTop.svelte";
  import QuickLoad from "../components/QuickLoad.svelte";
  import RequestList from "../components/RequestList.svelte";
  import Split from "../components/Split.svelte";

  const FLAT = [0];
  let { params = {} }: { params?: { id?: string; tab?: string } } = $props();
  const id = $derived(params.id ?? "");
  const model = $derived($models.find((m) => m.id === id));
  const local = $derived(!!model && !model.peerID);
  const TABS = $derived([
    { id: "now" as const, label: "Now" },
    ...(local ? [{ id: "parameters" as const, label: "Parameters" }] : []),
    { id: "requests" as const, label: "Requests" },
    ...(local ? [{ id: "log" as const, label: "Log" }] : []),
  ]);
  const tab = $derived<ModelTab>(TABS.find((t) => t.id === params.tab)?.id ?? "now");

  const name = $derived(model ? nameParts(model) : { title: id, quant: "", variant: "" });
  const title = $derived(model ? ($showIdorName === "id" ? model.id : modelTitle(model)) : id);
  const live = useInference(() => model);
  const up = $derived(!!model && isUp(model));
  const isText = $derived(!!model && modelCategory(model) === "llm");
  const lastAt = $derived(live.last ? Date.parse(live.last.at) : 0);
  const asked = $derived($waiting.find((w) => w.model.id === id));

  const status = $derived.by(() => {
    if (!model) return "";
    if (model.peerID) return `On ${model.peerID}`;
    if (model.state === "stopping" || unloading.has(id)) return "Unloading";
    if (live.loading) {
      const left = $loads[id]?.left ?? -1;
      return left > 0 ? `Loading, about ${left} ${left === 1 ? "second" : "seconds"} left` : "Loading";
    }
    if (live.busy) {
      const n = live.lanes.filter((l) => l.mode !== "idle").length;
      const reading = n > 0 && live.lanes.every((l) => l.mode === "idle" || l.mode === "prefill");
      const word = !isText ? "Working" : reading ? "Processing prompt" : "Generating";
      return `${word}${n > 1 ? ` ${n} at once` : ""}${live.queued ? `, ${live.queued} waiting` : ""}`;
    }
    const used = lastAt ? `, last used ${ago(lastAt, $clock)}` : "";
    if (up) return `Ready${used}`;
    return asked ? "Waiting for room" : `Not loaded${used}`;
  });

  // ---- Its row in the catalog: pinning, other weight types, variants ---------
  const row = $derived(local ? buildRows($models.filter((m) => !m.peerID)).find((r) => r.quants.some((q) => q.base.id === id || q.variants.some((v) => v.model.id === id))) : undefined);
  const entry = $derived(row?.quants.find((q) => q.base.id === id || q.variants.some((v) => v.model.id === id)));
  const siblings = $derived(entry && entry.variants.length ? [{ model: entry.base, label: "" }, ...entry.variants] : []);
  const pinned = $derived(!!row && $favorites.includes(row.key));

  // ---- Launch settings --------------------------------------------------------
  let cfg = $state<ModelConfig | undefined>();
  let configTick = $state(0);
  $effect(() => {
    void configTick;
    const want = id;
    if (!local) return;
    getModelConfig(want).then((c) => id === want && (cfg = c), () => {});
  });
  const config = $derived(cfg?.id === id ? cfg : undefined);
  const cmd = $derived(model?.runningCmd || config?.cmd || "");
  const summary = $derived(model && cmd ? launchSummary(model, cmd, config) : []);
  let copied = $state(false);
  async function copyCmd(): Promise<void> {
    await navigator.clipboard.writeText(cmd);
    copied = true;
    setTimeout(() => (copied = false), 1500);
  }

  const take = $derived(model && local ? $takeOf(model) : undefined);
  const verdict = $derived(up ? "" : (take?.text ?? ""));

  // The editor stays once opened, so looking at another tab does not lose edits.
  let opened = $state("");
  $effect(() => {
    if (tab === "parameters") opened = id;
  });
  let connecting = $state(false);
  let slot = $state<HTMLElement | undefined>();
</script>

{#snippet fact(value: string, label: string)}
  <div class="min-w-0">
    <div class="truncate text-[1.1875rem] font-semibold leading-[1.5625rem]">{value}</div>
    <div class="text-[0.84375rem] text-txtsecondary">{label}</div>
  </div>
{/snippet}

<div class="flex h-full flex-col">
  <PageTop {title} named>
    {#if name.quant && $showIdorName !== "id"}<span class="shrink-0 text-sm text-txtsecondary">{name.quant}</span>{/if}
    <span class="min-w-0 shrink-[1000] truncate text-sm text-txtsecondary">{status}</span>
    {#snippet actions()}
      <div class="contents" bind:this={slot}></div>
      {#if model && tab !== "parameters"}
        {#if row}
          <button class="icon-btn" aria-pressed={pinned} aria-label={pinned ? "Unpin" : "Pin"} use:tip={pinned ? "Remove from the side menu" : "Pin to the side menu"} onclick={() => row && toggleFavorite(row.key)}>
            {#if pinned}<PinOff size={17} />{:else}<Pin size={17} />{/if}
          </button>
        {/if}
        {#if local}<button class="btn" use:tip={"The address, the model's name and ready settings for pi, OpenCode, Codex and others"} onclick={() => (connecting = true)}>Connect</button>{/if}
        {#if live.loading || $pendingLoads[id]}
          <button class="btn" onclick={() => cancelLoad(id)}>Cancel</button>
        {:else if up}
          <button class="btn" disabled={unloading.has(id) || model.state === "stopping"} onclick={() => void unload(id)}>Unload</button>
        {:else if local}
          <button class="btn {playgroundTarget(model) && !viewed ? '' : 'btn--primary'}" onclick={() => void startLoad(id)}>Load</button>
        {/if}
        {#if playgroundTarget(model) && !viewed}
          <button class="btn btn--primary" onclick={() => model && useModel(model)}>{isText ? "Chat" : "Use"}</button>
        {/if}
      {/if}
    {/snippet}
  </PageTop>

  {#if !model}
    <div class="px-7 py-6 text-sm">
      {#if $models.length}
        <p>There is no model called {id}.</p>
        <p class="mt-1 text-txtsecondary">It may have been renamed or deleted. <a class="underline hover:text-txtmain" href="/models" use:link>See all models</a></p>
      {:else}
        <p class="text-txtsecondary">Reading the model list</p>
      {/if}
    </div>
  {:else}
    <PageTabs tabs={TABS} active={tab} onpick={(t) => openModel(id, t)} label="About this model" />
    {#if tab === "requests"}
      <div class="pretty-scroll min-h-0 flex-1 overflow-y-auto px-7 py-4 snug:px-4"><div use:room><RequestList modelId={id} limit={200} /></div></div>
    {:else if tab === "log"}
      <div class="min-h-0 flex-1"><ModelLog modelId={id} {up} /></div>
    {:else if tab === "now"}
      <Split>
        {#if verdict}<p class="-mt-1 mb-4 text-sm text-txtsecondary">{verdict}</p>{/if}
        {#if model.demotedMB}
          <div class="mb-5 flex items-center gap-4 rounded-lg bg-warning/12 px-4 py-3 text-sm" role="status">
            <p class="min-w-0 flex-1">
              Windows moved {gbText(model.demotedMB / 1024)} of this model to RAM, so it is slower than it could be.
              {model.demotedFixed ? "Its context and placement are set by hand and do not fit. A smaller context helps." : "Loading it again puts it back."}
            </p>
            {#if model.demotedFixed}
              <button class="btn shrink-0" onclick={() => openModel(id, "parameters")}>Adjust</button>
            {:else}
              <button class="btn shrink-0" disabled={unloading.has(id) || live.busy} onclick={() => void reload(id)}>Load again</button>
            {/if}
          </div>
        {/if}
        {#if local}<CardStage {model} tps={live.tps} />{/if}

        {#if live.lanes.length > 1 && up && !live.loading}
          <h2 class="mb-2 mt-7 text-base">Parallel slots</h2>
          <div class="grid gap-x-6 gap-y-4" style="grid-template-columns: repeat(auto-fill, minmax(11rem, 1fr))">
            {#each live.lanes as l, i (i)}
              <div class="min-w-0">
                <FireField mode={l.mode} progress={l.progress} tps={l.tps} tokens={l.tokens} pitch={5} history={FLAT} class="h-[42px]" />
                <div class="mt-1.5 flex gap-2 text-label text-txtsecondary">
                  <span>{l.mode === "idle" ? "Idle" : l.mode === "prefill" ? "Processing prompt" : "Generating"}</span>
                  <span class="ml-auto">{l.mode === "generating" && l.tps > 0 ? `${l.tps.toFixed(0)} tokens/s` : l.mode === "prefill" && l.progress >= 0 ? `${Math.round(l.progress * 100)}%` : ""}</span>
                </div>
              </div>
            {/each}
          </div>
        {/if}

        {#if up && !live.loading && isText}
          <div class="mt-6 grid grid-cols-[8.5rem_11rem_minmax(0,1fr)] gap-y-4 snug:grid-cols-2">
            {@render fact(live.ttftMs > 0 ? `${(live.ttftMs / 1000).toFixed(2)} s` : "-", "time to first token")}
            {@render fact(live.promptTps > 0 ? `${Math.round(live.promptTps).toLocaleString()} tokens/s` : "-", "prompt processing")}
            {#if live.ctxMax > 0}
              <div class="snug:col-span-2">
                <div class="flex gap-2 text-sm leading-[1.5625rem]"><span class="text-txtsecondary">Context</span><span class="ml-auto">{tokensK(live.ctxUsed)} of {tokensK(live.ctxMax)}</span></div>
                <div class="mt-2 h-2 overflow-hidden rounded-full bg-sel" role="img" aria-label="How full the context is">
                  <div class="h-full rounded-full bg-primary transition-[width] duration-300" style="width: {Math.min(100, (live.ctxUsed / live.ctxMax) * 100)}%"></div>
                </div>
              </div>
            {:else if model.ctx}
              {@render fact(tokensK(model.ctx), "context")}
            {/if}
          </div>
        {/if}

        {#if up || $metrics.some((m) => m.model === id)}
          <div class="mb-1 mt-7 flex items-baseline">
            <h2 class="text-base">Requests</h2>
            <button class="ml-auto text-sm text-txtsecondary hover:text-txtmain" onclick={() => openModel(id, "requests")}>All</button>
          </div>
          <RequestList modelId={id} limit={5} />
        {/if}
        {#if !up && local && $running.length === 0}<QuickLoad title="Or load something else" count={4} />{/if}

        {#snippet side()}
          {#if local}
            <div class="mb-4 flex items-baseline">
              <h2 class="text-base">Parameters</h2>
              <button class="ml-auto text-sm text-txtsecondary hover:text-txtmain" onclick={() => openModel(id, "parameters")}>Adjust</button>
            </div>
            <Facts rows={summary} />
            {#if cmd}
              <details class="group mt-4 text-sm">
                <summary class="flex cursor-pointer list-none items-center gap-1.5 text-txtsecondary hover:text-txtmain">
                  <ChevronRight size={15} class="transition-transform group-open:rotate-90" />Launch command
                </summary>
                <pre class="mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-all rounded-md bg-surface p-3 font-mono text-label pretty-scroll">{cmd}</pre>
                <button class="btn btn--quiet mt-1" onclick={() => void copyCmd()}>{copied ? "Copied" : "Copy"}</button>
              </details>
            {/if}
            {#if siblings.length}
              <h2 class="mb-2 mt-8 text-base">Variants</h2>
              {#each siblings as v (v.model.id)}
                {@render sibling(v.model.id, variantLabel(v.label), v.model.id === id && take?.detailed ? take.gb : v.model.estVramGB)}
              {/each}
            {/if}
            {#if row && row.quants.length > 1}
              <h2 class="mb-2 mt-8 text-base">Files</h2>
              {#each row.quants as q (q.key)}
                {@render sibling(q.base.id, q.quant || q.base.id, q.base.sizeGB, q === entry)}
              {/each}
            {/if}
          {:else}
            <MachineFacts />
          {/if}
        {/snippet}
      </Split>
    {/if}
    {#if local && entry && slot && (tab === "parameters" || opened === id)}
      {#key id}
        <div class={tab === "parameters" ? "flex min-h-0 flex-1 flex-col" : "hidden"}>
          <ModelParameters modelId={entry.base.id} openForId={id} actions={slot} actionsShown={tab === "parameters"} onchanged={() => configTick++} />
        </div>
      {/key}
    {/if}
  {/if}
</div>

{#if connecting}<ConnectApp model={id} onclose={() => (connecting = false)} />{/if}

{#snippet sibling(to: string, label: string, gb: number | undefined, on = to === id)}
  {@const m = $models.find((x) => x.id === to)}
  <a href={modelPath(to)} use:link aria-current={on ? "page" : undefined} use:tip={to} class="-mx-[0.6875rem] flex h-9 items-center gap-3 rounded-md px-[0.6875rem] text-sm transition-colors {on ? 'bg-surface font-medium' : 'hover:bg-surface'}">
    <span class="truncate">{label}</span>
    <span class="ml-auto shrink-0 text-label font-normal text-txtsecondary">{m && isUp(m) ? "Running" : gb ? gbText(gb) : ""}</span>
  </a>
{/snippet}
