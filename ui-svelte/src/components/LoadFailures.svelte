<script lang="ts">
  // Across the top of every dashboard page: a model that did not load, and why.
  import { TriangleAlert, X } from "lucide-svelte";
  import { models } from "../stores/api";
  import { clock } from "../stores/inflight";
  import { dismissFailure, failures } from "../stores/loadFailures";
  import { startLoad } from "../stores/loadJobs";
  import { showIdorName } from "../stores/modelPrefs";
  import { failureHint, type Failed } from "../lib/loadFailure";
  import { modelTitle } from "../lib/modelName";
  import { openModel } from "../lib/nav";
  import { ago } from "../lib/when";
  import { tip } from "../lib/tooltip";

  // A client that keeps asking for broken models must not push the page away.
  const MOST = 3;
  function title(f: Failed): string {
    const m = $models.find((x) => x.id === f.id);
    return !m || $showIdorName === "id" ? f.id : modelTitle(m);
  }
</script>

{#if $failures.length}
  <div class="flex shrink-0 flex-col gap-2 px-7 pb-2.5 pt-3 tight:px-4" role="alert">
    {#each $failures.slice(0, MOST) as f (f.id)}
      {@const hint = failureHint(f.reason)}
      <section class="flex items-start gap-3 rounded-xl bg-error/12 py-2.5 pl-4 pr-2.5" aria-label={`${title(f)} ${f.crashed ? "stopped" : "did not load"}`}>
        <TriangleAlert size={17} class="mt-1 shrink-0 text-error" />
        <div class="flex min-w-0 flex-1 flex-wrap items-center gap-x-4 gap-y-2">
          <div class="min-w-0 flex-[1_1_24rem]">
            <p class="text-sm"><span class="font-semibold">{title(f)}</span> {f.crashed ? "stopped on its own" : "did not load"}<span class="text-txtsecondary">, {ago(f.at, $clock)}</span></p>
            <p class="line-clamp-3 break-words font-mono text-label" use:tip={f.reason}>{f.reason || "The backend left no reason in its log."}</p>
            {#if hint}<p class="mt-0.5 text-label text-txtsecondary">{hint}</p>{/if}
          </div>
          <div class="flex shrink-0 items-center gap-2">
            <button class="btn" onclick={() => openModel(f.id, "log")}>Log</button>
            <button class="btn" onclick={() => openModel(f.id, "parameters")}>Parameters</button>
            <button class="btn" onclick={() => void startLoad(f.id)}>{f.crashed ? "Load" : "Try again"}</button>
          </div>
        </div>
        <button class="icon-btn shrink-0" aria-label="Dismiss" onclick={() => dismissFailure(f)}><X size={16} /></button>
      </section>
    {/each}
    {#if $failures.length > MOST}<p class="px-1 text-label text-txtsecondary">{$failures.length - MOST} more did not load.</p>{/if}
  </div>
{/if}
