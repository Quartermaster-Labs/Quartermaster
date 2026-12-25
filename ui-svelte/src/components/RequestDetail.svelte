<script lang="ts">
  // One finished request, beside the list: where its time went, and its words.
  import { link } from "svelte-spa-router";
  import { X } from "lucide-svelte";
  import { getCapture, models } from "../stores/api";
  import { requestKind } from "../lib/categoryIcon";
  import { answered, asked } from "../lib/captureText";
  import { modelTitle } from "../lib/modelName";
  import { modelPath } from "../lib/nav";
  import { times } from "../lib/timeline";
  import { span } from "../lib/when";
  import type { ActivityLogEntry, ReqRespCapture } from "../lib/types";
  import CaptureDialog from "./CaptureDialog.svelte";
  import Facts from "./Facts.svelte";

  let { entry, onclose }: { entry: ActivityLogEntry; onclose: () => void } = $props();

  const kind = $derived(requestKind(entry.req_path));
  const model = $derived($models.find((m) => m.id === entry.model));
  const failed = $derived(entry.resp_status_code >= 400);

  // Reading, writing, and what is left: waiting for its turn or for the model to load.
  const parts = $derived.by(() => {
    const t = times(entry);
    const total = Math.max(1, t.end - t.start);
    const writing = t.end - t.firstWord;
    const k = entry.tokens;
    const reading = k.prompt_ms > 0 ? Math.min(k.prompt_ms, total - writing) : k.prompt_per_second > 0 && k.input_tokens > 0 ? Math.min((k.input_tokens / k.prompt_per_second) * 1000, total - writing) : 0;
    const rest = total - writing - reading;
    if (writing <= 0 && reading <= 0) return [];
    return [
      { label: "Queued and loading", ms: rest, colour: "var(--color-seg-other)" },
      { label: "Prompt processing", ms: reading, colour: "var(--color-seg-talk)" },
      { label: "Generation", ms: writing, colour: "var(--color-seg-model)" },
    ].map((p) => ({ ...p, share: (p.ms / total) * 100 }));
  });

  const n = (x: number) => x.toLocaleString();
  const facts = $derived.by(() => {
    const k = entry.tokens;
    const out: [string, string][] = [];
    if (k.input_tokens > 0) out.push(["Prompt tokens", n(k.input_tokens)]);
    if (k.cache_tokens > 0) out.push(["Cached tokens", n(k.cache_tokens)]);
    if (k.output_tokens > 0) out.push(["Generated tokens", n(k.output_tokens)]);
    if (k.prompt_per_second > 0) out.push(["Prompt processing", `${Math.round(k.prompt_per_second).toLocaleString()} tokens/s`]);
    if (k.tokens_per_second > 0) out.push(["Generation", `${k.tokens_per_second.toFixed(1)} tokens/s`]);
    if (k.time_to_first_ms > 0) out.push(["Time to first token", span(k.time_to_first_ms)]);
    out.push(["Status", entry.resp_status_code ? String(entry.resp_status_code) : "-"], ["Endpoint", entry.req_path || "-"], ["Request", String(entry.id + 1)]);
    for (const [key, v] of Object.entries(entry.metadata ?? {})) out.push([key, v]);
    return out;
  });

  let capture = $state<ReqRespCapture | null>(null);
  let reading = $state(false);
  let open = $state(false);
  $effect(() => {
    const { id, has_capture } = entry;
    capture = null;
    reading = has_capture;
    if (has_capture)
      void getCapture(id).then((c) => {
        if (id !== entry.id) return;
        capture = c;
        reading = false;
      });
  });
  const question = $derived(capture ? asked(capture) : "");
  const reply = $derived(capture ? answered(capture) : "");
</script>

<div class="flex items-start gap-2">
  <div class="min-w-0 flex-1">
    <h2 class="text-base">{kind.label}{failed ? ", failed" : ""}</h2>
    <a href={modelPath(entry.model)} use:link class="block truncate text-sm text-txtsecondary hover:text-txtmain">{model ? modelTitle(model) : entry.model}</a>
    <p class="text-sm text-txtsecondary">{new Date(entry.timestamp).toLocaleTimeString()}</p>
  </div>
  <button class="icon-btn -mr-2 -mt-1" aria-label="Close" onclick={onclose}><X size={16} /></button>
</div>

<div class="mt-4 text-[1.6875rem] font-semibold leading-[2.125rem] tracking-[-0.02em]">{span(entry.duration_ms)}</div>
{#if parts.length}
  <div class="mt-3 flex h-3 gap-0.5 overflow-hidden rounded-full" role="img" aria-label={parts.map((p) => `${p.label} ${span(p.ms)}`).join(", ")}>
    {#each parts as p (p.label)}{#if p.share > 0.5}<div style="width:{p.share}%;background:{p.colour}"></div>{/if}{/each}
  </div>
  <dl class="mt-3 grid grid-cols-[auto_1fr_auto] items-center gap-x-2.5 gap-y-1.5 text-sm">
    {#each parts as p (p.label)}
      <span class="h-2.5 w-2.5 rounded-[3px]" style="background:{p.colour}"></span>
      <dt>{p.label}</dt>
      <dd>{span(Math.max(0, p.ms))}</dd>
    {/each}
  </dl>
{/if}

<Facts rows={facts} class="mt-6" />

{#if capture}
  {#if question}
    <h3 class="mb-1.5 mt-7 text-sm font-medium">Prompt</h3>
    <p class="line-clamp-6 whitespace-pre-wrap break-words text-sm text-txtsecondary">{question.slice(0, 1200)}</p>
  {/if}
  {#if capture.resp_thumbs?.length}
    <div class="mt-4 grid grid-cols-2 gap-2">
      {#each capture.resp_thumbs as t, i (i)}<img src={`data:${t.mime};base64,${t.data}`} alt="Result {i + 1}" class="w-full rounded-md" />{/each}
    </div>
  {/if}
  {#if reply}
    <h3 class="mb-1.5 mt-5 text-sm font-medium">{failed ? "Error" : "Response"}</h3>
    <p class="line-clamp-[8] whitespace-pre-wrap break-words text-sm text-txtsecondary">{reply.slice(0, 1600)}</p>
  {/if}
  <button class="btn mt-5" onclick={() => (open = true)}>Show all of it</button>
{:else}
  <p class="mt-6 text-sm text-txtsecondary">{reading ? "Reading what was said" : "What was said is no longer kept."}</p>
{/if}

<CaptureDialog {capture} {open} onclose={() => (open = false)} />
