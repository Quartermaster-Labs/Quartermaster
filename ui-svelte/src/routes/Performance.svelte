<script lang="ts">
  // How hard the machine worked: one row per reading, all on one time axis, so a
  // moment can be read across the card, its memory and the processor.
  import { onMount } from "svelte";
  import { fetchPerformance } from "../stores/api";
  import { cards } from "../stores/cards";
  import { observeWindowIdx, OBSERVE_WINDOWS } from "../stores/observe";
  import { buckets, paths, type Point } from "../lib/trace";
  import type { GpuStat, SysStat } from "../lib/types";

  const N = 240;
  const POLL_MS = 5000;
  const KEEP = 20_000;

  let sys = $state.raw<SysStat[]>([]);
  let gpu = $state.raw<GpuStat[]>([]);
  let now = $state(Date.now());
  let loaded = $state(false);

  async function load(): Promise<void> {
    if (document.hidden) return;
    const last = [sys.at(-1)?.timestamp, gpu.at(-1)?.timestamp].filter((t): t is string => !!t).sort()[0];
    const r = await fetchPerformance(last);
    now = Date.now();
    loaded = true;
    if (!r) return;
    const after = <T extends { timestamp: string }>(old: T[], more: T[] | undefined): T[] => {
      const end = old.at(-1)?.timestamp ?? "";
      const add = (more ?? []).filter((x) => x.timestamp > end);
      return add.length ? [...old, ...add].slice(-KEEP) : old;
    };
    sys = after(sys, r.sys_stats);
    gpu = after(gpu, r.gpu_stats);
  }
  onMount(() => {
    void load();
    const t = setInterval(() => void load(), POLL_MS);
    const back = () => void load();
    document.addEventListener("visibilitychange", back);
    return () => {
      clearInterval(t);
      document.removeEventListener("visibilitychange", back);
    };
  });

  const reach = $derived(OBSERVE_WINDOWS[$observeWindowIdx]?.ms ?? 0);
  const from = $derived(reach ? now - reach : Math.min(now - 60_000, ...[sys[0], gpu[0]].filter(Boolean).map((s) => Date.parse(s.timestamp))));

  interface Row {
    name: string;
    colour?: string;
    values: (number | null)[];
    max: number;
    show: (v: number) => string;
  }
  function row(name: string, points: Point[], show: (v: number) => string, max = 0, colour?: string): Row | null {
    const values = buckets(points, from, now, N);
    // Never reported, or always zero where zero is no reading (a sensor that is absent).
    const top = Math.max(0, ...values.map((v) => v ?? 0));
    if (!max && top <= 0) return null;
    return { name, values, show, colour, max: max || top * 1.15 };
  }
  const pct = (v: number) => `${Math.round(v)}%`;
  const mean = (xs: readonly number[]) => (xs.length ? xs.reduce((a, b) => a + b, 0) / xs.length : 0);

  const groups = $derived.by(() => {
    const out: { title: string; rows: Row[] }[] = [];
    const add = (title: string, rows: (Row | null)[]) => {
      const has = rows.filter((r): r is Row => !!r);
      if (has.length) out.push({ title, rows: has });
    };
    for (const c of $cards) {
      const mine = gpu.filter((g) => g.id === c.id);
      const of = (f: (g: GpuStat) => number): Point[] => mine.map((g) => ({ t: Date.parse(g.timestamp), v: f(g) }));
      const total = c.totalGB;
      add($cards.length > 1 ? c.name : "Graphics card", [
        row("Busy", of((g) => g.gpu_util_pct), pct, 100),
        row("Memory", of((g) => g.mem_used_mb / 1024), (v) => `${v.toFixed(1)} of ${total.toFixed(1)} GB`, total),
        row("Heat", of((g) => g.temp_c), (v) => `${Math.round(v)} °C`, mine.some((g) => g.temp_c > 0) ? 110 : 0, "var(--color-seg-work)"),
        row("Memory heat", of((g) => g.vram_temp_c), (v) => `${Math.round(v)} °C`, mine.some((g) => g.vram_temp_c > 0) ? 110 : 0, "var(--color-seg-work)"),
        row("Power", of((g) => g.power_draw_w), (v) => `${Math.round(v)} W`, 0, "var(--color-seg-work)"),
      ]);
    }
    const all = (f: (s: SysStat) => number): Point[] => sys.map((s) => ({ t: Date.parse(s.timestamp), v: f(s) }));
    const ram = (sys.at(-1)?.mem_total_mb ?? 0) / 1024;
    const swap = (sys.at(-1)?.swap_total_mb ?? 0) / 1024;
    add("Computer", [
      row("Processor", all((s) => mean(s.cpu_util_per_core ?? [])), pct, 100, "var(--color-seg-talk)"),
      row("Busiest core", all((s) => Math.max(0, ...(s.cpu_util_per_core ?? []))), pct, 100, "var(--color-seg-talk)"),
      ram ? row("Main memory", all((s) => s.mem_used_mb / 1024), (v) => `${v.toFixed(1)} of ${ram.toFixed(1)} GB`, ram, "var(--color-seg-talk)") : null,
      row("Swapped to disk", all((s) => s.swap_used_mb / 1024), (v) => `${v.toFixed(1)} GB`, sys.some((s) => s.swap_used_mb > 0) ? swap : 0, "var(--color-seg-work)"),
      row("Network in", rate((s) => s.bytes_recv), net, 0, "var(--color-seg-work)"),
      row("Network out", rate((s) => s.bytes_sent), net, 0, "var(--color-seg-work)"),
    ]);
    return out;
  });

  const net = (v: number) => (v >= 10 ? `${Math.round(v)} Mbit/s` : `${v.toFixed(1)} Mbit/s`);
  // Counters since boot, over all the adapters, to a rate.
  function rate(f: (n: SysStat["net_io"][number]) => number): Point[] {
    const out: Point[] = [];
    const total = (s: SysStat) => (s.net_io ?? []).reduce((a, n) => a + f(n), 0);
    for (let i = 1; i < sys.length; i++) {
      const t = Date.parse(sys[i].timestamp);
      const dt = (t - Date.parse(sys[i - 1].timestamp)) / 1000;
      // A counter that went back was reset, which is no traffic.
      if (dt > 0) out.push({ t, v: Math.max(0, (((total(sys[i]) - total(sys[i - 1])) / dt) * 8) / 1e6) });
    }
    return out;
  }

  // ---- The moment under the pointer, in every row ------------------------------------
  let at = $state(-1);
  function move(e: PointerEvent): void {
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    at = Math.min(N - 1, Math.max(0, Math.round(((e.clientX - r.left) / r.width) * (N - 1))));
  }
  function reading(r: Row): string {
    if (at >= 0) return r.values[at] == null ? "-" : r.show(r.values[at]!);
    const last = r.values.findLast((v) => v != null);
    return last == null ? "-" : r.show(last);
  }
  const clockAt = (t: number) => new Date(t).toLocaleTimeString(undefined, now - from > 3 * 3600_000 ? { hour: "2-digit", minute: "2-digit" } : { hour: "2-digit", minute: "2-digit", second: "2-digit" });
  const when = $derived(at >= 0 ? clockAt(from + ((now - from) * at) / (N - 1)) : "");
  const GRID = "grid grid-cols-[8.5rem_9rem_minmax(0,1fr)] items-center gap-4 max-md:grid-cols-[1fr_auto] max-md:gap-y-1";
</script>

<div class="px-7 pb-10 pt-3 max-md:px-4">
  {#each groups as g (g.title)}
    <h2 class="mb-1 mt-5 text-base">{g.title}</h2>
    {#each g.rows as r (r.name)}
      {@const p = paths(r.values, r.max)}
      <div class="{GRID} py-1.5">
        <span class="text-sm text-txtsecondary">{r.name}</span>
        <span class="text-[0.9375rem] font-medium tabular-nums">{reading(r)}</span>
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div class="relative h-14 cursor-crosshair max-md:col-span-2" style="color:{r.colour ?? 'var(--color-seg-model)'}" onpointermove={move} onpointerleave={() => (at = -1)}>
          <svg viewBox="0 0 {N - 1} 100" preserveAspectRatio="none" class="h-full w-full overflow-visible" role="img" aria-label="{r.name} over time, now {reading(r)}">
            <path d={p.area} fill="currentColor" opacity="0.14" />
            <path d={p.line} fill="none" stroke="currentColor" stroke-width="1.75" stroke-linejoin="round" vector-effect="non-scaling-stroke" />
            <line x1="0" x2={N - 1} y1="100" y2="100" stroke="var(--color-border)" vector-effect="non-scaling-stroke" />
          </svg>
          {#if at >= 0}<span class="pointer-events-none absolute -inset-y-1.5 w-px bg-txtsecondary" style="left:{(at / (N - 1)) * 100}%"></span>{/if}
        </div>
      </div>
    {/each}
  {/each}
  {#if groups.length}
    <div class="{GRID} pt-1 text-label text-txtsecondary">
      <span class="max-md:hidden"></span><span class="max-md:hidden"></span>
      <div class="relative flex justify-between max-md:col-span-2">
        <span class={at >= 0 ? "invisible" : ""}>{clockAt(from)}</span><span class={at >= 0 ? "invisible" : ""}>Now</span>
        {#if at >= 0}<span class="absolute -translate-x-1/2 text-txtmain" style="left:{Math.min(96, Math.max(4, (at / (N - 1)) * 100))}%">{when}</span>{/if}
      </div>
    </div>
  {:else}
    <p class="py-4 text-sm text-txtsecondary">{loaded ? "Nothing was measured yet." : "Reading the measurements"}</p>
  {/if}
</div>
