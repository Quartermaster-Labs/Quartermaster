<script lang="ts">
  import { viewed } from "../lib/machineView";
  import { models, versionInfo } from "../stores/api";
  import { cards } from "../stores/cards";
  import { latestSys } from "../stores/perf";
  import { gbText } from "../lib/cards";
  import { buildRows } from "../lib/modelTable";
  import { getHubDiskUsage } from "../lib/hubApi";
  import Facts from "./Facts.svelte";

  let disk = $state("");
  // 501 without a models folder: then there is nothing to say about its size.
  getHubDiskUsage().then((d) => (disk = gbText(d.bytes / 2 ** 30)), () => {});

  const busy = (pct: number, c: number): string => `${Math.round(pct)}% busy${c > 0 ? `, ${Math.round(c)} °C` : ""}`;
  const rows = $derived.by(() => {
    const out: [string, string][] = $cards.map((c) => [c.name, busy(c.utilPct, c.tempC)]);
    if ($latestSys) {
      const cores = $latestSys.cpu_util_per_core ?? [];
      if (cores.length) out.push(["CPU", `${Math.round(cores.reduce((a, b) => a + b, 0) / cores.length)}% busy`]);
      out.push(["RAM", `${($latestSys.mem_used_mb / 1024).toFixed(1)} of ${gbText($latestSys.mem_total_mb / 1024)}`]);
    }
    const n = buildRows($models.filter((m) => !m.peerID)).length;
    out.push(["Models", disk ? `${n}, ${disk} on disk` : String(n)]);
    if ($versionInfo.version) out.push(["Quartermaster", $versionInfo.version]);
    return out;
  });
</script>

<h2 class="mb-3 text-base">{viewed?.name ?? "This machine"}</h2>
<Facts {rows} />
