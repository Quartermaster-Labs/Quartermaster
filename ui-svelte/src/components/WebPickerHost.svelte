<script lang="ts">
  import { ArrowUp, File, Folder, X } from "lucide-svelte";
  import { humanBytes } from "../lib/hubApi";
  import { pendingPick, listPickFolder, type PickListing } from "../lib/webPicker";

  // Renders whatever openWebPicker() put in the store (see lib/webPicker.ts).
  // Mounted once at the dashboard root.
  //
  // Native <dialog>+showModal for the same reason as ConfirmHost: Browse buttons
  // also live inside top-layer dialogs, and nothing but a
  // later showModal can paint above it.
  let dialogEl = $state<HTMLDialogElement | null>(null);

  let root = $state("");
  let path = $state("");
  let showAll = $state(false);
  let listing = $state<PickListing | null>(null);
  let loading = $state(false);
  let error = $state("");
  // The path Select will return. Clicking a file fills it; navigating a folder
  // fills it too when picking folders. Editable, so a path outside the browsable
  // roots can still be pasted.
  let chosen = $state("");

  let folderMode = $derived(($pendingPick?.kind ?? "folder") === "folder");

  function settle(p: string | null): void {
    const req = $pendingPick;
    pendingPick.set(null);
    req?.resolve(p);
  }

  // A new request starts from its own start path, on whichever root holds it.
  $effect(() => {
    const req = $pendingPick;
    if (!req) return;
    root = "";
    path = req.start?.trim() ?? "";
    showAll = false;
    chosen = req.start?.trim() ?? "";
  });

  $effect(() => {
    const el = dialogEl;
    if (!el) return;
    if ($pendingPick) {
      if (!el.open) el.showModal();
    } else if (el.open) {
      el.close();
    }
  });

  // Re-fetch whenever the location or filter changes; `stale` drops a slow
  // reply for a folder the user already left.
  $effect(() => {
    const req = $pendingPick;
    if (!req) return;
    const opts = { kind: req.kind, root, path, all: showAll };
    let stale = false;
    loading = true;
    error = "";
    listPickFolder(opts)
      .then((l) => {
        if (stale) return;
        listing = l;
        loading = false;
        if (folderMode) chosen = l.path;
      })
      .catch((e: unknown) => {
        if (stale) return;
        // A start path outside every root (a typed backend path, say) is not an
        // error worth showing: fall back to the first root and keep the field.
        if (path && !root) {
          path = "";
          return;
        }
        listing = null;
        error = e instanceof Error ? e.message : String(e);
        loading = false;
      });
    return () => {
      stale = true;
    };
  });

  let crumbs = $derived(
    (listing?.rel ?? "")
      .split("/")
      .filter(Boolean)
      .map((label, i, all) => ({ label, path: all.slice(0, i + 1).join("/") })),
  );
  let rootLabel = $derived(listing?.roots.find((r) => r.id === listing?.root)?.label ?? "");

  function go(nextRoot: string, nextPath: string): void {
    root = nextRoot;
    path = nextPath;
  }
</script>

{#if $pendingPick}
  {@const req = $pendingPick}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
  <dialog
    bind:this={dialogEl}
    class="qm-dlg m-auto !block h-[calc(80vh/var(--qm-scale))] max-h-[42rem] w-full max-w-[52rem] p-0 backdrop:bg-black/50"
    aria-label={req.title}
    oncancel={(e) => {
      e.preventDefault();
      settle(null);
    }}
    onclick={(e) => e.target === dialogEl && settle(null)}
  >
    <div class="flex flex-col h-full">
      <div class="qm-dlg-top">
        <h2 class="qm-dlg-title">{req.title}</h2>
        <button class="icon-btn ml-auto shrink-0" onclick={() => settle(null)} aria-label="Close"><X size={17} /></button>
      </div>

      <div class="flex flex-1 min-h-0">
        <!-- Roots: the only places this picker can go. -->
        <div class="w-44 shrink-0 px-2.5 pb-2 flex flex-col gap-0.5 overflow-y-auto pretty-scroll">
          {#each listing?.roots ?? [] as r (r.id)}
            <button
              class="rounded-xl px-3 py-1.5 text-left text-sm truncate transition-colors {r.id === listing?.root
                ? 'bg-sel text-txtmain'
                : 'text-txtsecondary hover:text-txtmain hover:bg-secondary'}"
              title={r.path}
              onclick={() => go(r.id, "")}
            >
              {r.label}
            </button>
          {/each}
        </div>

        <div class="flex-1 min-w-0 flex flex-col">
          <div class="flex items-center gap-1 px-2 pb-1.5 text-label min-w-0">
            <button
              class="px-1.5 py-0.5 rounded-lg transition-colors {crumbs.length
                ? 'text-txtsecondary hover:text-txtmain hover:bg-secondary'
                : 'text-txtmain'}"
              onclick={() => listing && go(listing.root, "")}
            >
              {rootLabel || "..."}
            </button>
            {#each crumbs as c (c.path)}
              <span class="text-txtsecondary/50">/</span>
              <button
                class="px-1.5 py-0.5 rounded-lg max-w-40 truncate transition-colors {c.path === listing?.rel
                  ? 'text-txtmain'
                  : 'text-txtsecondary hover:text-txtmain hover:bg-secondary'}"
                onclick={() => listing && go(listing.root, c.path)}
              >
                {c.label}
              </button>
            {/each}
            <div class="flex-1"></div>
            {#if !folderMode && (listing?.filtered || showAll)}
              <label class="flex items-center gap-1 px-1.5 text-txtsecondary cursor-pointer select-none">
                <input type="checkbox" bind:checked={showAll} />
                All files
              </label>
            {/if}
            <button
              class="px-1.5 py-0.5 rounded-lg text-txtsecondary hover:text-txtmain hover:bg-secondary transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
              onclick={() => listing && go(listing.root, listing.parent)}
              disabled={!listing?.parent}
              aria-label="Up one level"
            >
              <ArrowUp size={16} />
            </button>
          </div>

          <div class="flex-1 min-h-0 overflow-y-auto pretty-scroll">
            {#if loading}
              <p class="px-4 py-3 text-xs text-txtsecondary">Loading...</p>
            {:else if error}
              <p class="px-4 py-3 text-xs text-error">{error}</p>
            {:else if listing && listing.entries.length === 0}
              <p class="px-4 py-3 text-xs text-txtsecondary">
                {folderMode ? "No subfolders here." : "Nothing to pick here."}
              </p>
            {:else if listing}
              <div class="p-1.5 flex flex-col gap-0.5">
                {#each listing.entries as e (e.path)}
                  <button
                    class="flex min-h-9 items-center gap-3 rounded-xl pl-3 pr-3 text-left transition-colors {chosen === e.path
                      ? 'bg-sel'
                      : 'hover:bg-secondary'}"
                    onclick={() => (e.dir ? listing && go(listing.root, e.path) : (chosen = e.path))}
                    ondblclick={() => !e.dir && settle(e.path)}
                  >
                    {#if e.dir}
                      <Folder size={16} class="shrink-0 text-txtsecondary" fill="currentColor" />
                    {:else}
                      <File size={16} class="shrink-0 text-txtsecondary" />
                    {/if}
                    <span class="flex-1 min-w-0 truncate text-sm text-txtmain">{e.name}</span>
                    <span class="shrink-0 w-20 text-right text-label text-txtsecondary tabular-nums">
                      {e.dir ? "" : humanBytes(e.size)}
                    </span>
                  </button>
                {/each}
              </div>
            {/if}
          </div>
          {#if listing?.truncated}
            <div class="px-4 py-2 text-label text-txtsecondary">
              Showing the first 4000 entries.
            </div>
          {/if}
        </div>
      </div>

      <div class="qm-dlg-foot">
        <input
          type="text"
          spellcheck="false"
          class="cfg-input min-h-9 min-w-0 flex-1 font-mono"
          bind:value={chosen}
          placeholder={folderMode ? "Folder path" : "File path"}
          aria-label="Selected path"
          onkeydown={(e) => e.key === "Enter" && chosen.trim() && settle(chosen.trim())}
        />
        <button class="btn" onclick={() => settle(null)}>Cancel</button>
        <button class="btn btn--primary" disabled={!chosen.trim()} onclick={() => settle(chosen.trim())}>
          {folderMode ? "Use this folder" : "Select"}
        </button>
      </div>
    </div>
  </dialog>
{/if}
