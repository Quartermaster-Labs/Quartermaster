<script lang="ts">
  import { ArrowUp, Copy, File, Folder } from "lucide-svelte";
  import Dialog from "./Dialog.svelte";
  import { listHubFolder, humanBytes, type HubFolder, type HubFileEntry } from "../lib/hubApi";

  // Read-only view of the models folder: a headless box has no file manager to open.
  let { open = $bindable(false), startPath = '' }: { open?: boolean; startPath?: string } = $props();

  let path = $state(""); // "" = models root
  let folder = $state<HubFolder | null>(null);
  let loading = $state(false);
  let error = $state("");
  let copied = $state("");

  // Each open starts at startPath; after that the user's clicks own `path`.
  $effect(() => {
    if (open) {
      path = startPath;
      copied = "";
    }
  });

  // Re-fetch on every path change; `stale` drops a slow reply for a folder the
  // user has already navigated away from (or closed the modal on).
  $effect(() => {
    if (!open) return;
    const target = path;
    let stale = false;
    loading = true;
    error = "";
    listHubFolder(target)
      .then((f) => {
        if (stale) return;
        folder = f;
        loading = false;
      })
      .catch((e: unknown) => {
        if (stale) return;
        folder = null;
        error = e instanceof Error ? e.message : String(e);
        loading = false;
      });
    return () => {
      stale = true;
    };
  });

  // rel is the slash path under the root; every prefix of it is a crumb.
  let crumbs = $derived(
    (folder?.rel ?? "")
      .split("/")
      .filter(Boolean)
      .map((label, i, all) => ({ label, path: all.slice(0, i + 1).join("/") })),
  );

  // Dirs report a size on some filesystems; ISO timestamps carry more than a row shows.
  const sizeLabel = (e: HubFileEntry) => (e.dir ? "" : humanBytes(e.size));
  const asDate = (s: string) => s.slice(0, 10);

  function navigate(target: string) {
    path = target;
    copied = "";
  }

  function copy(text: string) {
    // Clipboard access is denied outside a secure context; flash Copied anyway so
    // the click is never silently dead.
    navigator.clipboard?.writeText(text).catch(() => {});
    copied = text;
    setTimeout(() => (copied = copied === text ? "" : copied), 1500);
  }
</script>

{#if open}
  <Dialog title="Models folder" width={48} height={38} bare onclose={() => (open = false)}>
    {#snippet head()}<span class="truncate text-label text-txtsecondary">{folder?.path ?? startPath}</span>{/snippet}
      <div class="flex min-w-0 items-center gap-1 px-4 pb-1.5 text-label">
        <button
          class="px-1.5 py-0.5 rounded-lg transition-colors {crumbs.length
            ? 'text-txtsecondary hover:text-txtmain hover:bg-secondary'
            : 'text-txtmain'}"
          onclick={() => navigate("")}
        >
          models
        </button>
        {#each crumbs as c (c.path)}
          <span class="text-txtsecondary/50">/</span>
          <button
            class="px-1.5 py-0.5 rounded-lg max-w-40 truncate transition-colors {c.path === folder?.rel
              ? 'text-txtmain'
              : 'text-txtsecondary hover:text-txtmain hover:bg-secondary'}"
            onclick={() => navigate(c.path)}
          >
            {c.label}
          </button>
        {/each}
        <div class="flex-1"></div>
        <button
          class="flex items-center gap-1 px-1.5 py-0.5 rounded-lg transition-colors disabled:opacity-40 disabled:cursor-not-allowed {copied === folder?.path
            ? 'text-primary'
            : 'text-txtsecondary hover:text-txtmain hover:bg-secondary'}"
          onclick={() => folder && copy(folder.path)}
          disabled={!folder}
          aria-label="Copy folder path"
        >
          <Copy size={13} />
          {copied === folder?.path ? "Copied" : ""}
        </button>
        <button
          class="px-1.5 py-0.5 rounded-lg text-txtsecondary hover:text-txtmain hover:bg-secondary transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
          onclick={() => folder && navigate(folder.parent)}
          disabled={!folder?.parent}
          aria-label="Up one level"
        >
          <ArrowUp size={16} />
        </button>
      </div>

      <div class="flex-1 min-h-0 overflow-y-auto pretty-scroll px-1.5 pb-2">
        {#if loading}
          <p class="px-4 py-3 text-label text-txtsecondary">Loading...</p>
        {:else if error}
          <p class="px-4 py-3 text-label text-error">{error}</p>
        {:else if folder && folder.entries.length === 0}
          <p class="px-4 py-3 text-label text-txtsecondary">This folder is empty.</p>
        {:else if folder}
          <div class="p-1.5 flex flex-col gap-0.5">
            {#each folder.entries as e (e.path)}
              <div class="flex min-h-9 items-center gap-3 pl-3 pr-1.5 rounded-xl {e.dir ? 'hover:bg-secondary' : ''}">
                <!-- A file is not a destination, so its label button is disabled
                     rather than clickable-looking. -->
                <button
                  class="flex items-center gap-3 self-stretch flex-1 min-w-0 text-left disabled:cursor-default"
                  disabled={!e.dir}
                  onclick={() => navigate(e.path)}
                >
                  {#if e.dir}
                    <Folder size={16} class="shrink-0 text-txtsecondary" fill="currentColor" />
                  {:else}
                    <File size={16} class="shrink-0 text-txtsecondary" />
                  {/if}
                  <span class="flex-1 min-w-0 truncate text-sm text-txtmain">{e.name}</span>
                </button>
                {#if e.modified}
                  <span class="shrink-0 text-label text-txtsecondary">{asDate(e.modified)}</span>
                {/if}
                <span class="shrink-0 w-20 text-right text-label text-txtsecondary tabular-nums">{sizeLabel(e)}</span>
                <button
                  class="shrink-0 flex items-center gap-1 px-1 py-0.5 rounded-lg text-label transition-colors {copied === e.path
                    ? 'text-primary'
                    : 'text-txtsecondary hover:text-txtmain'}"
                  onclick={() => copy(e.path)}
                  aria-label="Copy path"
                >
                  <Copy size={13} />
                  {copied === e.path ? "Copied" : ""}
                </button>
              </div>
            {/each}
          </div>
        {/if}
      </div>

      {#if folder?.truncated}
        <p class="px-5 pb-3 text-label text-txtsecondary">Showing the first 4000 entries.</p>
      {/if}
  </Dialog>
{/if}
