<script lang="ts">
  // Conversations kept on the disk when their model leaves the card, so the next
  // message does not make it read everything again.
  import { fetchCanon, fetchKvCache, models, type CanonStats, type KvCacheFile, type KvCacheStats } from "../stores/api";
  import { clock } from "../stores/inflight";
  import { showIdorName } from "../stores/modelPrefs";
  import { observeTab } from "../stores/observe";
  import { settingsOpen } from "../stores/route";
  import Facts from "../components/Facts.svelte";
  import Split from "../components/Split.svelte";
  import { modelTitle } from "../lib/modelName";
  import { fullness, happened, size, type Tone } from "../lib/savedChats";
  import { tip } from "../lib/tooltip";
  import { ago, capital } from "../lib/when";

  let stats = $state<KvCacheStats | null>(null);
  let canon = $state<CanonStats | null>(null);
  async function read(): Promise<void> {
    const [kv, c] = await Promise.all([fetchKvCache(), fetchCanon()]);
    if (kv) stats = kv;
    if (c) canon = c;
  }
  // The page stays mounted behind the other tabs, and asks only while it is in front.
  $effect(() => {
    if ($observeTab !== "context") return;
    void read();
    const timer = setInterval(() => void read(), 3000);
    return () => clearInterval(timer);
  });

  const byId = $derived(new Map($models.map((m) => [m.id, m])));
  function nameOf(id: string): string {
    const m = byId.get(id);
    return !m || $showIdorName === "id" ? id : modelTitle(m);
  }
  const when = (t: string) => capital(ago(Date.parse(t), $clock));
  const n = (x: number | undefined) => (x ?? 0).toLocaleString();

  const files = $derived([...(stats?.files ?? [])].sort((a, b) => Date.parse(b.modAt) - Date.parse(a.modAt)));
  const starts = $derived([...(stats?.preambleFiles ?? [])].sort((a, b) => Date.parse(b.modAt) - Date.parse(a.modAt)));
  const open = $derived(stats?.slots ?? []);
  const events = $derived(stats?.events ?? []);
  const biggest = $derived(Math.max(1, ...files.map((f) => f.bytes), ...starts.map((f) => f.bytes)));
  const room = $derived(stats ? fullness(stats) : { share: 0, full: false });

  const c = $derived(stats?.counters);
  const tried = $derived((c?.confirmedReuses ?? 0) + (c?.confirmedMisses ?? 0));
  const sums = $derived.by((): [string, string][] => [
    ["Restores reused", tried ? `${n(c?.confirmedReuses)} of ${n(tried)}` : "-"],
    ["Cached tokens", c?.cachedTokensSeen ? n(c.cachedTokensSeen) : "-"],
    ["Saves", n(c?.saves)],
    ["Misses", n(c?.misses)],
    ["Errors", n(c?.errors)],
  ]);

  const TONE: Record<Tone, string> = { good: "text-success", bad: "text-error", wait: "text-warning", plain: "" };
  const GRID = "grid grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)_6rem_9rem] items-center gap-4 snug:grid-cols-[minmax(0,1fr)_5rem_5rem]";
</script>

{#snippet table(rows: KvCacheFile[], what: string)}
  <div class="{GRID} h-8 text-label text-txtsecondary">
    <span>{what}</span>
    <span class="snug:hidden">Model</span>
    <span>Saved</span>
    <span class="text-right">Size</span>
  </div>
  {#each rows as f (f.model + f.key)}
    <div class="{GRID} h-10 text-sm">
      <span class="truncate" use:tip={f.preamble || f.key}>{f.preamble || `${what} ${f.key.slice(0, 6)}`}</span>
      <span class="truncate snug:hidden" use:tip={f.model}>{nameOf(f.model)}</span>
      <span class="truncate text-txtsecondary" use:tip={new Date(f.modAt).toLocaleString()}>{when(f.modAt)}</span>
      <span class="flex items-center justify-end gap-2.5">
        <span class="h-1.5 w-14 overflow-hidden rounded-full bg-sel snug:hidden"><span class="block h-full rounded-full bg-[var(--color-seg-talk)]" style="width:{(f.bytes / biggest) * 100}%"></span></span>
        <span class="w-16 whitespace-nowrap text-right tabular-nums">{size(f.bytes)}</span>
      </span>
    </div>
  {/each}
{/snippet}

{#if !stats}
  <p class="px-7 py-6 text-sm text-txtsecondary snug:px-4">Reading the folder</p>
{:else}
  <div class="flex h-full flex-col">
    <Split>
      {#if !stats.enabled}
        <h2 class="text-base">The slot cache is off</h2>
        <p class="mt-1.5 max-w-[60ch] text-sm text-txtsecondary">
          When a model is unloaded, or another chat takes its slot, the KV cache is lost and the next message processes the whole prompt again. The slot cache saves it to disk and restores it instead.
        </p>
        <button class="btn mt-4" onclick={() => settingsOpen.set(true)}>Open settings</button>
      {:else}
        {#if files.length}
          {@render table(files, "Slot")}
        {:else}
          <h2 class="text-base">Nothing saved yet</h2>
          <p class="mt-1.5 max-w-[60ch] text-sm text-txtsecondary">The KV cache of a long chat is saved here when its model is unloaded.</p>
        {/if}

        {#if starts.length}
          <h2 class="mt-9 text-base">Preamble cache</h2>
          <p class="mb-2 mt-1 max-w-[65ch] text-sm text-txtsecondary">The system prompt and tools an app sends first in every chat, processed once and restored for all of them.</p>
          {@render table(starts, "Preamble")}
        {/if}

        {#if open.length}
          <h2 class="mb-2 mt-9 text-base">Live slots</h2>
          {#each open as s (s.model + "#" + s.slot)}
            <div class="{GRID} h-10 text-sm">
              <span class="truncate" use:tip={s.preamble || s.key}>{s.preamble || `Slot ${s.key.slice(0, 6)}`}</span>
              <span class="truncate snug:hidden" use:tip={s.model}>{nameOf(s.model)}</span>
              <span class="truncate text-txtsecondary">{when(s.lastUsed)}</span>
              <span class="text-right {s.dirty ? '' : 'text-txtsecondary'}">{s.dirty ? "Not saved yet" : "Saved"}</span>
            </div>
          {/each}
        {/if}

        <h2 class="mb-2 mt-9 text-base">Events</h2>
        {#each events as e (e.seq ?? e.time + e.op + e.key)}
          {@const did = happened(e)}
          <div class="{GRID} h-10 text-sm">
            <span class="truncate {TONE[did.tone]}" use:tip={[did.text, e.detail].filter(Boolean).join(": ")}>{did.text}</span>
            <span class="truncate snug:hidden" use:tip={e.model}>{nameOf(e.model)}</span>
            <span class="truncate text-txtsecondary" use:tip={new Date(e.time).toLocaleTimeString()}>{when(e.time)}</span>
            <span class="truncate text-right tabular-nums text-txtsecondary">{e.tokens ? `${n(e.tokens)} tokens` : e.bytes ? size(e.bytes) : ""}</span>
          </div>
        {:else}
          <p class="text-sm text-txtsecondary">Nothing since the server started.</p>
        {/each}
      {/if}

      {#snippet side()}
        {#if stats?.enabled}
          <h2 class="text-base">Disk usage</h2>
          <div class="mt-2 text-[1.6875rem] font-semibold leading-[2.125rem] tracking-[-0.02em]">{size(stats.diskBytes)}</div>
          <p class="text-sm text-txtsecondary">of {size(stats.maxBytes)} allowed</p>
          <div class="mt-4 h-3 overflow-hidden rounded-full bg-sel" role="img" aria-label="Space taken"><div class="h-full rounded-full bg-[var(--color-seg-talk)]" style="width:{room.share * 100}%"></div></div>
          <p class="mt-2 text-sm text-txtsecondary">{files.length} of {stats.maxFiles} files.{room.full ? " The next save evicts the oldest." : ""}</p>
          <h3 class="mb-3 mt-8 text-sm font-medium">Since the server started</h3>
          <Facts rows={sums} />
        {/if}
        <h3 class="mt-8 text-sm font-medium">Timestamps in system prompts</h3>
        <p class="mb-3 mt-1 text-sm text-txtsecondary">An app that writes the time of day into its system prompt changes the prefix on every request, so the whole prompt is processed again. Quartermaster keeps the date and removes the time.</p>
        <Facts rows={[["Rewritten", canon?.counters?.seen ? `${n(canon.counters.rewritten)} of ${n(canon.counters.seen)} requests` : "-"]]} />
      {/snippet}
    </Split>
  </div>
{/if}
