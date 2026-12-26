<script lang="ts">
  // The Models page's right side: the picked model, what it would take, its other
  // variants and files.
  import { getModelConfig, metrics, type ModelConfig } from "../stores/api";
  import { activity, isUp } from "../stores/activity";
  import { cardsInUse } from "../stores/cards";
  import { takeOf } from "../stores/fit";
  import { clock } from "../stores/inflight";
  import { cancelLoad, pendingLoads, startLoad, unload, unloading } from "../stores/loadJobs";
  import { favorites, showIdorName, toggleFavorite } from "../stores/modelPrefs";
  import { wantPlan } from "../stores/plans";
  import { gbText, noParts, addParts } from "../lib/cards";
  import { viewed } from "../lib/machineView";
  import { deleteModel } from "../lib/deleteModel";
  import { backendName } from "../lib/launchSummary";
  import { nameParts, tokensK, variantLabel } from "../lib/modelName";
  import type { ModelRow, QuantEntry } from "../lib/modelTable";
  import { modelCategory, playgroundTarget } from "../lib/modelUtils";
  import { openModel, useModel } from "../lib/nav";
  import { tip } from "../lib/tooltip";
  import type { Model } from "../lib/types";
  import { ago } from "../lib/when";
  import Facts from "./Facts.svelte";
  import Menu from "./Menu.svelte";
  import PlanBars from "./PlanBars.svelte";

  interface Props {
    row: ModelRow;
    entry: QuantEntry;
    model: Model;
    onpick: (id: string) => void;
  }
  let { row, entry, model, onpick }: Props = $props();

  $effect(() => wantPlan(model));
  const up = $derived(isUp(model));
  const take = $derived($takeOf(model));
  // Running: what it really holds, card by card.
  const held = $derived($cardsInUse.map((c) => c.models[model.id] ?? noParts()));
  const parts = $derived(up ? held.reduce(addParts, noParts()) : take.parts);
  const isText = $derived(modelCategory(model) === "llm");
  const pinned = $derived($favorites.includes(row.key));

  const KIND: Record<string, string> = {
    llm: "Text", image: "Makes pictures", video: "Makes video", "3d": "Turns a picture into a 3D model", segment: "Cuts things out of pictures",
    music: "Makes music", tts: "Reads aloud", transcribe: "Writes down speech", embed: "Compares texts", decision: "Answers with probabilities",
  };
  const does = $derived.by(() => {
    const out = [KIND[modelCategory(model)] ?? "Text"];
    if (isText && (model.capabilities?.vision || entry.variants.some((v) => v.model.capabilities?.vision))) out.push("sees pictures");
    if (model.ctx) out.push(`${tokensK(model.ctx)} context`);
    return out.join(", ");
  });

  let cfg = $state<ModelConfig | undefined>();
  $effect(() => {
    const want = model.id;
    // A moment's wait, so walking the list with the arrow keys asks once.
    const t = setTimeout(() => getModelConfig(want).then((c) => want === model.id && (cfg = c), () => {}), 150);
    return () => clearTimeout(t);
  });
  const facts = $derived.by(() => {
    const out: [string, string][] = [];
    const file = [model.sizeGB ? gbText(model.sizeGB) : "", entry.quant].filter(Boolean).join(", ");
    if (file) out.push(["File", file]);
    if (cfg?.id === model.id) {
      const b = backendName(model.runningCmd || cfg.cmd, cfg);
      if (b) out.push(["Backend", b]);
    }
    const last = $metrics.find((m) => m.model === model.id);
    if (last) out.push(["Last used", ago(Date.parse(last.timestamp), $clock)]);
    return out;
  });
</script>

{#snippet option(m: Model, label: string, gb: number | undefined, on: boolean)}
  <button
    type="button"
    aria-pressed={on}
    use:tip={m.id}
    class="-mx-[0.6875rem] flex h-9 w-[calc(100%+1.375rem)] items-center gap-3 rounded-md px-[0.6875rem] text-left text-sm transition-colors {on ? 'bg-surface font-medium' : 'hover:bg-surface'}"
    onclick={() => onpick(m.id)}
  >
    <span class="truncate">{label}</span>
    <span class="ml-auto shrink-0 text-label font-normal text-txtsecondary">{isUp(m) ? "Running" : gb ? gbText(gb) : ""}</span>
  </button>
{/snippet}

<h2 class="truncate text-[1.1875rem]" use:tip={model.id}>{$showIdorName === "id" ? model.id : nameParts(entry.base).title}</h2>
<p class="mb-4 mt-0.5 text-sm text-txtsecondary">{does}</p>
<div class="flex items-center gap-2">
  {#if model.state === "starting" || $pendingLoads[model.id]}
    <button class="btn flex-1 justify-center" onclick={() => cancelLoad(model.id)}>Cancel</button>
  {:else if up}
    <button class="btn flex-1 justify-center" disabled={unloading.has(model.id) || model.state === "stopping"} onclick={() => void unload(model.id)}>Unload</button>
  {:else}
    <button class="btn btn--primary flex-1 justify-center" onclick={() => void startLoad(model.id)}>Load</button>
  {/if}
  <button class="btn" onclick={() => openModel(model.id, "parameters")}>Adjust</button>
  <Menu
    class="btn btn--icon"
    items={[
      { label: "Open its page", run: () => openModel(model.id) },
      ...(playgroundTarget(model) && !viewed ? [{ label: isText ? "Load and chat" : "Load and use", run: () => useModel(model) }] : []),
      { label: pinned ? "Unpin from the side menu" : "Pin to the side menu", run: () => toggleFavorite(row.key) },
      { label: "Copy its id", note: model.id, run: () => void navigator.clipboard.writeText(model.id) },
      null,
      { label: "Delete from disk", danger: true, run: () => void deleteModel(entry.base) },
    ]}
  />
</div>
<p class="mb-4 mt-3 min-h-10 text-sm text-txtsecondary">
  {up ? `${$activity[model.id]?.label ?? "Running"}. Holds ${gbText(parts.model + parts.talk + parts.work + parts.other)}.` : take.text}
</p>
<PlanBars {parts} placed={up ? held : take.placed} detailed={up || take.detailed} ramGB={take.ramGB} />

{#if entry.variants.length}
  <h3 class="mb-2 mt-7 text-base">Variants</h3>
  {@render option(entry.base, "Default", entry.base.estVramGB, model.id === entry.base.id)}
  {#each entry.variants as v (v.model.id)}
    {@render option(v.model, variantLabel(v.label), v.model.estVramGB, model.id === v.model.id)}
  {/each}
{/if}
{#if row.quants.length > 1}
  <h3 class="mb-2 mt-7 text-base">Files</h3>
  {#each row.quants as q (q.key)}
    {@render option(q.base, q.quant || q.base.id, q.base.sizeGB, q === entry)}
  {/each}
{/if}
{#if facts.length}
  <h3 class="mb-3 mt-7 text-base">Details</h3>
  <Facts rows={facts} />
{/if}
