<script lang="ts">
  // The graphics cards, each as wide as its share of the memory: a fire for what is
  // going on over a bar for how much is taken. For the whole machine (Home), or for
  // one model, where the fire burns over that model's part only.
  import type { Model } from "../lib/types";
  import type { FireMode } from "../lib/fireField";
  import { loadColumns, busyColumns, gbText, partsTotal, noParts, addParts, PART_COLOR, PART_KEYS, PART_LABEL, type CardUse, type Parts } from "../lib/cards";
  import { modelTitle } from "../lib/modelName";
  import { activity, running } from "../stores/activity";
  import { metrics } from "../stores/api";
  import { cardsInUse } from "../stores/cards";
  import { cardSamples, HISTORY_MS } from "../stores/perf";
  import { showIdorName } from "../stores/modelPrefs";
  import { takeOf } from "../stores/fit";
  import { wantPlan } from "../stores/plans";
  import FireField from "./FireField.svelte";
  import LedMark from "./LedMark.svelte";
  import MemoryBar, { type Seg } from "./MemoryBar.svelte";

  interface Props {
    /** Absent = everything on the machine. */
    model?: Model;
    /** Live tokens/s, for the large number. */
    tps?: number;
  }
  let { model, tps = 0 }: Props = $props();

  const COLS = 120;
  let now = $state(Date.now());
  $effect(() => {
    const t = setInterval(() => (now = Date.now()), 15_000);
    return () => clearInterval(t);
  });

  const cards = $derived($cardsInUse);
  const multi = $derived(cards.length > 1);
  const nameOf = (m: Model): string => ($showIdorName === "id" ? m.id : modelTitle(m));
  const up = $derived(!!model && model.state !== "stopped" && model.state !== "shutdown" && model.state !== "unknown");
  const act = $derived(model ? $activity[model.id] : undefined);

  // A model that is not up yet: its plan, placed the way it would be.
  $effect(() => {
    if (model && model.state !== "ready") wantPlan(model);
  });
  const take = $derived(model ? $takeOf(model) : undefined);
  const settled = $derived(model?.state === "ready");
  const own = (c: CardUse, i: number): Parts => (model ? (settled ? (c.models[model.id] ?? noParts()) : (take?.placed[i] ?? noParts())) : noParts());
  const usedByModels = (c: CardUse): number => Object.values(c.models).reduce((a, p) => a + partsTotal(p), 0);
  const empty = $derived(model ? !up : $running.length === 0);

  const history = $derived(model ? busyColumns($metrics.filter((m) => m.model === model.id), now, COLS, HISTORY_MS) : []);

  const RANK: FireMode[] = ["idle", "loading", "prefill", "generating"];
  function fire(c: CardUse, i: number): { mode: FireMode; progress: number; tps: number; tokens: number; fill: number; history: readonly number[] } {
    const on = model ? [model.id] : Object.keys(c.models).filter((id) => partsTotal(c.models[id]) > 0.05);
    let mode: FireMode = "idle";
    let progress = -1;
    let rate = 0;
    let tokens = 0;
    for (const id of on) {
      const a = $activity[id];
      if (!a) continue;
      if (RANK.indexOf(a.mode) > RANK.indexOf(mode)) {
        mode = a.mode;
        progress = a.progress;
      }
      rate += a.tps;
      tokens += a.tokens;
    }
    const share = model ? partsTotal(own(c, i)) : usedByModels(c);
    return {
      mode, progress, tokens,
      tps: rate,
      fill: Math.min(1, Math.max(0.04, share / c.totalGB)),
      history: model ? history : loadColumns($cardSamples[c.id] ?? [], now, COLS, HISTORY_MS),
    };
  }

  // The bar of a model that is not loaded shows its plan, so the number does too.
  const amount = (c: CardUse, i: number): number => (model && !up ? partsTotal(own(c, i)) : c.usedGB);

  const COLORS = ["var(--color-seg-model)", "var(--color-seg-talk)", "var(--color-seg-work)"];
  function segments(c: CardUse, i: number): Seg[] {
    if (!model) {
      return [
        ...$running.map((m, j) => ({ gb: partsTotal(c.models[m.id] ?? noParts()), color: COLORS[j % 3], label: nameOf(m) })),
        { gb: c.otherApps, color: "var(--color-seg-other)", label: "Other programs" },
      ];
    }
    const p = own(c, i);
    // Not loaded: what it would take, on its own. Whether it fits beside the others is said in words.
    if (!up) return PART_KEYS.map((k) => ({ gb: p[k], color: PART_COLOR[k], label: PART_LABEL[k] }));
    const others = $running.filter((m) => m.id !== model.id).map((m) => ({ gb: partsTotal(c.models[m.id] ?? noParts()), color: "", hatch: true, label: nameOf(m) }));
    const mine = settled
      ? PART_KEYS.map((k) => ({ gb: p[k], color: PART_COLOR[k], label: PART_LABEL[k] }))
      : up
        ? [{ gb: partsTotal(p) * Math.max(0, act?.progress ?? 0), color: PART_COLOR.model, label: "Loaded so far" }]
        : [];
    return [...mine, ...others, ...(settled ? [{ gb: c.otherApps, color: "var(--color-sel)", hatch: true, label: "Other programs" }] : [])];
  }

  const total = $derived(cards.reduce((a, c, i) => addParts(a, own(c, i)), noParts()));
  const others = $derived(model ? $running.filter((m) => m.id !== model.id) : []);
  const gbOf = (id: string): number => cards.reduce((a, c) => a + partsTotal(c.models[id] ?? noParts()), 0);
  const free = $derived(cards.reduce((a, c) => a + c.freeGB, 0));
  const need = $derived(take?.gb ?? 0);
  const big = $derived(tps > 0 ? String(Math.round(tps)) : "");
</script>

{#snippet swatch(color: string, hatch = false)}
  <i class="h-[9px] w-[9px] shrink-0 rounded-[3px] {hatch ? 'hatch' : ''}" style={hatch ? "" : `background: ${color}`}></i>
{/snippet}

{#if empty}
  <LedMark pitch={7} class="h-[222px] w-full" />
{/if}
<div class="flex {cards.length > 3 ? 'gap-3.5' : 'gap-6'} max-sm:flex-col">
  {#each cards as c, i (c.id)}
    <section class="min-w-0" style="flex: {c.totalGB} 1 0" aria-label={c.name}>
      {#if !empty}
        {@const f = fire(c, i)}
        <FireField
          mode={f.mode}
          progress={f.progress}
          tps={f.tps}
          tokens={f.tokens}
          fill={f.fill}
          history={f.history}
          historyLabel="Last 30 minutes"
          big={model && i === 0 && f.mode === "generating" ? big : ""}
          bigUnit="tokens/s"
          pitch={7}
          class="h-[222px]"
        />
      {/if}
      <MemoryBar class="mt-3" segments={segments(c, i)} totalGB={c.totalGB} label={`${c.name}: ${gbText(c.usedGB)} of ${gbText(c.totalGB)} used`} />
      {#if multi || !model}
        <div class="mt-2 flex gap-2 text-[0.84375rem]">
          <span class="truncate font-medium">{c.name}</span>
          <span class="ml-auto shrink-0 text-txtsecondary">{cards.length > 3 ? gbText(amount(c, i)) : `${amount(c, i).toFixed(1)} of ${gbText(c.totalGB)}`}</span>
        </div>
      {/if}
      {#if !model}
        <div class="mt-1 flex flex-wrap gap-x-5 gap-y-0.5 text-label text-txtsecondary">
          {#each $running as m, j (m.id)}
            {@const gb = partsTotal(c.models[m.id] ?? noParts())}
            {#if gb > 0.05}
              <span class="flex min-w-0 items-center gap-[7px]">{@render swatch(COLORS[j % 3])}<span class="truncate">{nameOf(m)}</span>{cards.length > 3 ? "" : gbText(gb)}</span>
            {/if}
          {/each}
          {#if c.otherApps > 0.05}
            <span class="flex items-center gap-[7px]">{@render swatch("var(--color-seg-other)")}Other programs {cards.length > 3 ? "" : gbText(c.otherApps)}</span>
          {/if}
        </div>
      {/if}
    </section>
  {:else}
    <p class="py-6 text-sm text-txtsecondary">No graphics card was found, so models run on the processor.</p>
  {/each}
</div>

{#if model && cards.length}
  <div class="mt-3 flex flex-wrap items-center gap-x-5 gap-y-1.5 text-[0.84375rem]">
    {#if settled || !up}
      {#each PART_KEYS as k (k)}
        {#if total[k] > 0.05}
          <span class="flex items-center gap-[7px]">{@render swatch(PART_COLOR[k])}<span class="text-txtsecondary">{PART_LABEL[k]}</span>{gbText(total[k])}</span>
        {/if}
      {/each}
      {#each up ? others : [] as m (m.id)}
        <span class="flex items-center gap-[7px]">{@render swatch("", true)}<span class="text-txtsecondary">{nameOf(m)}</span>{gbText(gbOf(m.id))}</span>
      {/each}
      {#if model.estRamGB}<span class="text-txtsecondary">and {gbText(model.estRamGB)} in main memory</span>{/if}
      <span class="ml-auto text-txtsecondary">{gbText(free)} free{up ? "" : " now"}</span>
    {:else if need > 0}
      <span>{gbText(need)} needed</span>
      {#if model.estRamGB}<span class="text-txtsecondary">and {gbText(model.estRamGB)} in main memory</span>{/if}
    {/if}
  </div>
{/if}
