<script lang="ts">
  // What was asked, newest first: requests still running on top, then the log. Any
  // row with a stored request opens it.
  import { fetchInflightRequest, getCapture, metrics, models } from "../stores/api";
  import { clock, flights } from "../stores/inflight";
  import { CATEGORY_ICON, requestKind } from "../lib/categoryIcon";
  import { modelTitle } from "../lib/modelName";
  import { showIdorName } from "../stores/modelPrefs";
  import { ago, capital, span } from "../lib/when";
  import { tip } from "../lib/tooltip";
  import type { ReqRespCapture } from "../lib/types";
  import CaptureDialog from "./CaptureDialog.svelte";

  let { modelId = "", limit = 5 }: { modelId?: string; limit?: number } = $props();

  const active = $derived($flights.filter((f) => !modelId || f.model === modelId));
  const done = $derived((modelId ? $metrics.filter((m) => m.model === modelId) : $metrics).slice(0, limit));

  const byId = $derived(new Map($models.map((m) => [m.id, m])));
  function nameOf(id: string): string {
    const m = byId.get(id);
    return !m || $showIdorName === "id" ? id : modelTitle(m);
  }
  let shown = $state<ReqRespCapture | null>(null);
  let pending = $state(false);
  let open = $state(false);
  async function openDone(id: number): Promise<void> {
    shown = await getCapture(id);
    pending = false;
    open = !!shown;
  }
  async function openFlight(id: number): Promise<void> {
    const d = await fetchInflightRequest(id);
    if (!d) return; // it just finished; its row moves down by itself
    shown = d.capture;
    pending = true;
    open = true;
  }
  const row = "-mx-3 flex h-[2.5625rem] w-[calc(100%+1.5rem)] items-center gap-3 rounded-md px-3 text-left text-sm transition-colors enabled:hover:bg-surface";
</script>

{#each active as f (f.id)}
  {@const k = requestKind(f.path)}
  {@const Icon = CATEGORY_ICON[k.cat]}
  <button class={row} disabled={!f.has_body} onclick={() => openFlight(f.id)}>
    <Icon size={16} class="shrink-0 text-primary" />
    <span class="w-20 shrink-0 truncate {modelId ? '' : 'snug:hidden'}">{k.label}</span>
    {#if !modelId}<span class="min-w-0 flex-1 truncate" use:tip={f.model}>{f.model ? nameOf(f.model) : ""}</span>{/if}
    <span class="w-24 shrink-0 text-txtsecondary">Running</span>
    <span class="min-w-0 {modelId ? 'flex-1' : 'w-28'} snug:hidden"></span>
    <span class="ml-auto w-28 shrink-0 text-right">{span(Math.max(0, $clock - Date.parse(f.started)))}</span>
  </button>
{/each}
{#each done as m (m.id)}
  {@const k = requestKind(m.req_path)}
  {@const Icon = CATEGORY_ICON[k.cat]}
  {@const bad = m.resp_status_code >= 400}
  <button class={row} disabled={!m.has_capture} onclick={() => openDone(m.id)}>
    <Icon size={16} class="shrink-0 text-txtsecondary" />
    <span class="w-20 shrink-0 truncate {modelId ? '' : 'snug:hidden'}" use:tip={m.req_path}>{k.label}</span>
    {#if !modelId}<span class="min-w-0 flex-1 truncate" use:tip={m.model}>{nameOf(m.model)}</span>{/if}
    <span class="w-24 shrink-0 text-txtsecondary" use:tip={new Date(m.timestamp).toLocaleString()}>{capital(ago(Date.parse(m.timestamp), $clock))}</span>
    <span class="min-w-0 {modelId ? 'flex-1' : 'w-28'} truncate snug:hidden">
      {#if bad}<span class="text-error">Failed, {m.resp_status_code}</span>
      {:else if m.tokens.output_tokens > 0}{m.tokens.output_tokens.toLocaleString()} <span class="text-txtsecondary">tokens</span>{/if}
    </span>
    <span class="ml-auto w-28 shrink-0 text-right">
      {#if m.tokens.tokens_per_second > 0}{m.tokens.tokens_per_second.toFixed(1)} <span class="text-txtsecondary">tokens/s</span>
      {:else}<span class="text-txtsecondary">{span(m.duration_ms)}</span>{/if}
    </span>
  </button>
{/each}
{#if !active.length && !done.length}
  <p class="py-2 text-sm text-txtsecondary">Nothing yet since the server started.</p>
{/if}

<CaptureDialog capture={shown} {open} {pending} onclose={() => (open = false)} />
