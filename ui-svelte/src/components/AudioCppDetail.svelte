<script lang="ts">
  /**
   * The Browse page's detail pane for one audio.cpp family.
   *
   * Deliberately the SAME pane as a repo page, down to the file table: an
   * audio.cpp family is an ordinary Hugging Face repo with a curated file list,
   * and a second visual language for it would make the user learn which engine
   * a model belongs to before they could read its page. What it cannot mirror
   * is the repo-wide half (README, downloads, likes): ~70 families share a
   * handful of GGUF repos, so those describe the repo and not this model. The
   * catalog itself is served from the model_specs/ the INSTALLED backend ships
   * (GET /api/hub/audiocpp).
   *
   * The download is the ordinary one too: a package's files go to
   * startHubDownload, so resume, pause and the Downloads rail work unchanged.
   */
  import { AlertTriangle, Check, Download, X } from "lucide-svelte";
  import HubAvatar from "./HubAvatar.svelte";
  import { gbText } from "../lib/cards";
  import { startHubDownload, type AudioCppFamily, type AudioCppPackage } from "../lib/hubApi";
  import { hubJobs, refreshHubJobs, isRunningJob } from "../stores/hubJobs";
  import { tip } from "../lib/tooltip";

  let { family, onclose }: { family: AudioCppFamily; onclose: () => void } = $props();

  let err = $state<string | null>(null);

  const author = $derived((family.packages[0]?.repo ?? "").split("/")[0] ?? "");

  // Keyed by FILE path, not by repo: one repo holds every family, so "is this
  // repo busy" would mark all 200-odd packages in the catalog as downloading.
  const inFlight = $derived(new Set($hubJobs.filter(isRunningJob).flatMap((j) => j.files.map((f) => f.path))));

  function pkgState(p: AudioCppPackage): "local" | "downloading" | "ready" {
    if (p.files.some((f) => inFlight.has(f))) return "downloading";
    if (p.local) return "local";
    return "ready";
  }

  async function download(p: AudioCppPackage): Promise<void> {
    err = null;
    try {
      // The whole file set as one job: a package's sidecar (an f5_tts vocab.txt)
      // is not an alternative to the gguf, it is part of it.
      await startHubDownload(p.repo, p.files, `${family.displayName} ${p.displayName}`);
      await refreshHubJobs();
    } catch (e) {
      err = e instanceof Error ? e.message : String(e);
    }
  }
</script>

<div class="flex items-start gap-4">
  <HubAvatar {author} source="hf" size="w-12 h-12" />
  <div class="min-w-0 flex-1">
    <h2 class="truncate">{family.displayName}</h2>
    <p class="mt-0.5 flex flex-wrap gap-x-3 text-sm text-txtsecondary">
      <span>{author}</span>
      {#if family.languages?.length}<span class="truncate">{family.languages.join(", ")}</span>{/if}
      <!-- Upstream's own confidence in the family, word for word. -->
      {#if family.status && family.status !== "supported"}<span class="text-warning">{family.status}</span>{/if}
    </p>
    {#if family.packages.some((p) => p.gated)}<p class="mt-1 text-sm text-warning">Its makers ask you to accept their terms on Hugging Face first.</p>{/if}
  </div>
  {#if family.packages[0]?.repo}<a class="btn shrink-0" href={`https://huggingface.co/${family.packages[0].repo}`} target="_blank" rel="noreferrer">Hugging Face</a>{/if}
  <button class="icon-btn shrink-0" aria-label="Close" onclick={onclose}><X size={18} /></button>
</div>
{#if family.description}<p class="mt-5 max-w-[46rem] text-sm text-txtsecondary">{family.description}</p>{/if}
<!-- Listed rather than hidden: "the engine runs this, the app cannot serve it yet" is
     information, and the two causes need different fixes. -->
{#if !family.supported}<p class="mt-3 flex items-start gap-2 text-sm text-warning"><AlertTriangle size={16} class="mt-0.5 shrink-0" />{family.reason}</p>{/if}
{#if err}<p class="mt-4 rounded-lg bg-error/10 px-4 py-3 text-sm text-error">{err}</p>{/if}

<!-- No fit column: the planner behind it is made for chat models. -->
<h3 class="mt-7 text-base">Files</h3>
<div class="mt-1">
  {#each family.packages as p (p.id)}
    {@const st = pkgState(p)}
    <div class="grid min-h-11 grid-cols-[minmax(0,1fr)_auto_5rem_2.5rem] items-center gap-4 border-b border-border/60 text-sm last:border-b-0">
      <span class="truncate" use:tip={p.files.join("\n")}>{p.displayName}</span>
      <span class="text-txtsecondary">{p.default ? "Recommended" : ""}</span>
      <span class="text-right tabular-nums">{p.sizeBytes ? gbText(p.sizeBytes / 2 ** 30) : "-"}</span>
      <span class="flex justify-end">
        {#if st === "local"}<span class="grid h-8 w-8 place-items-center" use:tip={"In your models folder"}><Check size={16} class="text-success" /></span>
        {:else}<button class="icon-btn" disabled={st === "downloading"} use:tip={st === "downloading" ? "Downloading" : "Download"} aria-label={`Download ${p.displayName}`} onclick={() => download(p)}><Download size={16} /></button>{/if}
      </span>
    </div>
  {/each}
</div>
