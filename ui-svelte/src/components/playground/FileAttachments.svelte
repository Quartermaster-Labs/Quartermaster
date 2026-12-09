<script lang="ts">
  // The row of files an assistant turn created (create_file). Clicking a card
  // opens the file; the corner button copies it (text formats as text, a PDF as
  // a file in the app) or, for a PDF in a plain browser, downloads it.
  import { Copy, Check, Download, ExternalLink, FileText, FileCode, FileSpreadsheet, FileBraces, FileType } from "lucide-svelte";
  import { tip } from "../../lib/tooltip";
  import { type CreatedFile, inApp, copiesAsText, openCreatedFile, copyCreatedFile, downloadUrl, formatSize } from "../../lib/files";

  let { files }: { files: CreatedFile[] } = $props();

  // url -> "ok" | "fail", for the brief confirmation on the corner button.
  let copied = $state<Record<string, "ok" | "fail">>({});

  async function copy(e: MouseEvent, f: CreatedFile) {
    e.stopPropagation();
    const ok = await copyCreatedFile(f);
    copied[f.url] = ok ? "ok" : "fail";
    setTimeout(() => delete copied[f.url], 1500);
  }

  function copyTip(f: CreatedFile): string {
    if (copied[f.url] === "fail") return "Could not copy";
    return copiesAsText(f) ? "Copy contents" : "Copy file";
  }
</script>

<div class="not-prose flex flex-wrap gap-2">
  {#each files as f (f.url)}
    <div class="group/file relative">
      <button
        type="button"
        class="flex w-56 max-w-full items-center gap-2.5 rounded-lg border border-card-border bg-surface/60 py-2 pl-2.5 pr-9 text-left transition-colors hover:border-primary/60 hover:bg-secondary/60"
        onclick={() => openCreatedFile(f)}
        use:tip={inApp ? "Open" : "Open in a new tab"}
      >
        <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-md bg-secondary text-txtsecondary group-hover/file:text-primary">
          {#if f.format === "html"}
            <FileCode class="h-4 w-4" />
          {:else if f.format === "csv"}
            <FileSpreadsheet class="h-4 w-4" />
          {:else if f.format === "json"}
            <FileBraces class="h-4 w-4" />
          {:else if f.format === "pdf"}
            <FileType class="h-4 w-4" />
          {:else}
            <FileText class="h-4 w-4" />
          {/if}
        </span>
        <span class="flex min-w-0 flex-col">
          <span class="truncate text-[0.8125rem] font-medium text-txtmain">{f.name}</span>
          <span class="flex items-center gap-1 text-[0.6875rem] text-txtsecondary">
            {f.format.toUpperCase()} · {formatSize(f.size)}
            <ExternalLink class="h-3 w-3 opacity-0 transition-opacity group-hover/file:opacity-70" />
          </span>
        </span>
      </button>
      <!-- Corner action. Hover-revealed, so also shown outright where there is
           no hover (a phone), or it would not exist there. -->
      {#if copiesAsText(f) || inApp}
        <button
          type="button"
          class="btn btn--icon btn--quiet absolute right-1 top-1 h-7 w-7 opacity-0 transition-opacity group-hover/file:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100 {copied[f.url] === 'fail' ? 'text-error' : ''}"
          onclick={(e) => copy(e, f)}
          use:tip={copyTip(f)}
          aria-label={copyTip(f)}
        >
          {#if copied[f.url] === "ok"}
            <Check class="h-3.5 w-3.5 text-primary" />
          {:else}
            <Copy class="h-3.5 w-3.5" />
          {/if}
        </button>
      {:else}
        <a
          class="btn btn--icon btn--quiet absolute right-1 top-1 h-7 w-7 opacity-0 transition-opacity group-hover/file:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100"
          href={downloadUrl(f)}
          download={f.name}
          use:tip={"Download"}
          aria-label="Download"
        >
          <Download class="h-3.5 w-3.5" />
        </a>
      {/if}
    </div>
  {/each}
</div>
