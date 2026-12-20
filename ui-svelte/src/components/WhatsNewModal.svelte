<script lang="ts">
  // The What's new popup. Mounted once in App's dashboard branch; opened by
  // setting `whatsNewOpen` from anywhere (UpdatePill, Settings -> System).
  //
  // Two windows onto one list of release notes:
  //   pending   - every release newer than the running build, newest first,
  //               not just the latest: someone two releases behind who is shown
  //               only a patch's notes is told the update is smaller than it is.
  //               The footer says what Install will do, so it IS the confirm.
  //   installed - every release since the last notes this browser was offered,
  //               up to the running one.
  //
  // Native <dialog>+showModal, like ConfirmHost, so it stacks above any other
  // top-layer dialog. Opening it advances `notesSeen`, which is what retires the
  // post-update chip.
  import { ExternalLink, X } from "lucide-svelte";
  import { models, versionInfo } from "../stores/api";
  import {
    applyUpdate,
    fetchReleaseNotes,
    markNotesSeen,
    notesSeen,
    updateBusy,
    updateStatus,
    whatsNewOpen,
  } from "../stores/update";
  import { notesBetween, renderReleaseNote, type ReleaseNote } from "../lib/releaseNotes";

  let dialogEl = $state<HTMLDialogElement | null>(null);
  let all = $state<ReleaseNote[] | null>(null);
  let error = $state("");
  // The `seen` mark at the moment the popup opened. Opening advances the live
  // store, and the installed window must not shrink to nothing under the reader.
  let seenAtOpen = $state<string | null>(null);

  const mode = $derived($whatsNewOpen);
  const current = $derived($versionInfo.version);
  const latest = $derived($updateStatus?.latest || $versionInfo.latest_version || "");
  const available = $derived($versionInfo.update_available ?? false);
  const blocked = $derived($updateStatus?.blocked || $versionInfo.update_blocked || "");
  const manual = $derived(($updateStatus?.restart ?? $versionInfo.update_restart ?? "auto") === "manual");
  const releaseURL = $derived($updateStatus?.release_url || $versionInfo.release_url || "");
  const loaded = $derived($models.filter((m) => m.state === "ready" || m.state === "starting"));

  const shown = $derived.by((): ReleaseNote[] => {
    if (!all || !mode) return [];
    if (mode === "pending") return notesBetween(all, current, latest || undefined);
    // installed: since the last-seen mark; if that is missing or not older,
    // fall back to just the running release.
    const since = notesBetween(all, seenAtOpen ?? "", current);
    return since.length ? since : all.filter((n) => n.version === current);
  });

  const rendered = $derived(shown.map((n) => ({ note: n, html: renderReleaseNote(n) })));

  function dateLabel(iso: string): string {
    const t = Date.parse(iso);
    return Number.isFinite(t) ? new Date(t).toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" }) : "";
  }

  // Open/close follows the store; loading starts on open.
  $effect(() => {
    const el = dialogEl;
    if (!el) return;
    if (mode) {
      if (!el.open) {
        seenAtOpen = $notesSeen;
        el.showModal();
        void load();
      }
    } else if (el.open) {
      el.close();
    }
  });

  async function load(): Promise<void> {
    error = "";
    try {
      all = await fetchReleaseNotes();
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
    markNotesSeen(mode === "pending" ? latest : current);
  }

  function close(): void {
    whatsNewOpen.set(null);
  }

  function install(): void {
    close();
    void applyUpdate({ confirm: false });
  }

  const installNote = $derived.by(() => {
    if (blocked) return `Can't install from here: ${blocked}.`;
    if (manual) return "Installs in the background. Restart the service to switch over.";
    if (loaded.length === 1) return `Unloads ${loaded[0].name || loaded[0].id} and restarts Quartermaster.`;
    if (loaded.length > 1) return `Unloads ${loaded.length} models and restarts Quartermaster.`;
    return "Downloads, verifies and restarts Quartermaster.";
  });
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog
  bind:this={dialogEl}
  class="m-auto flex max-h-[min(80vh,44rem)] w-full max-w-xl flex-col overflow-hidden rounded-lg border border-card-border bg-surface p-0 text-txtmain shadow-xl backdrop:bg-black/50 [&:not([open])]:hidden"
  aria-label="What's new"
  oncancel={(e) => {
    e.preventDefault();
    close();
  }}
  onclick={(e) => e.target === dialogEl && close()}
>
  <header class="flex items-baseline gap-2 border-b border-card-border-inner px-4 py-3">
    <h3 class="text-sm font-semibold">{mode === "installed" ? `Updated to ${current}` : "What's new"}</h3>
    <span class="font-mono text-micro text-txtsecondary">
      {#if mode === "pending"}
        {current} → {latest}{shown.length > 1 ? ` · ${shown.length} releases` : ""}
      {:else if shown.length > 1}
        {shown.length} releases since {seenAtOpen}
      {/if}
    </span>
    <button type="button" class="btn btn--icon btn--ghost ml-auto self-center" aria-label="Close" onclick={close}>
      <X size={14} />
    </button>
  </header>

  <div class="min-h-24 flex-1 overflow-y-auto px-4 py-2 pretty-scroll">
    {#if error}
      <p class="py-4 text-label text-error">{error}</p>
    {:else if !all}
      <p class="py-4 text-label text-txtsecondary">Loading release notes…</p>
    {:else if rendered.length === 0}
      <p class="py-4 text-label text-txtsecondary">No release notes were published for this version.</p>
    {:else}
      {#each rendered as r (r.note.version)}
        <section class="border-b border-card-border-inner py-3 last:border-b-0">
          <div class="flex items-baseline gap-2">
            <a
              href={r.note.html_url}
              target="_blank"
              rel="noreferrer"
              class="font-mono text-xs font-semibold text-primary hover:underline">{r.note.version}</a
            >
            <span class="text-micro text-txtsecondary">{dateLabel(r.note.published_at)}</span>
          </div>
          {#if r.html}
            <div class="release-notes text-xs text-txtmain">
              <!-- eslint-disable-next-line svelte/no-at-html-tags -->
              {@html r.html}
            </div>
          {:else}
            <p class="mt-1 text-micro text-txtsecondary">No notes.</p>
          {/if}
        </section>
      {/each}
    {/if}
  </div>

  <footer class="flex items-center gap-2 border-t border-card-border-inner px-4 py-3">
    {#if mode === "pending" && available}
      <span class="min-w-0 flex-1 text-micro text-txtsecondary">{installNote}</span>
      {#if releaseURL}
        <a href={releaseURL} target="_blank" rel="noreferrer" class="btn btn--sm inline-flex items-center gap-1">
          <ExternalLink size={12} /> GitHub
        </a>
      {/if}
      {#if !blocked}
        <button type="button" class="btn btn--sm btn--primary" disabled={$updateBusy} onclick={install}>Install {latest}</button>
      {/if}
    {:else}
      <span class="flex-1"></span>
      <button type="button" class="btn btn--sm btn--primary" onclick={close}>Got it</button>
    {/if}
  </footer>
</dialog>

<style>
  /* Release bodies are our own markdown, but rendered through the model-card
     sanitizer; these rules size them for a popup rather than a page. */
  .release-notes :global(h1),
  .release-notes :global(h2),
  .release-notes :global(h3) {
    font-size: 0.78rem;
    font-weight: 600;
    margin: 0.6rem 0 0.25rem;
  }
  .release-notes :global(p) {
    margin: 0.4rem 0;
    line-height: 1.55;
  }
  .release-notes :global(ul),
  .release-notes :global(ol) {
    margin: 0.4rem 0;
    padding-left: 1.25rem;
    list-style: disc;
  }
  .release-notes :global(li) {
    margin: 0.1rem 0;
    line-height: 1.5;
  }
  .release-notes :global(a) {
    color: var(--color-primary);
    text-decoration: underline;
    text-underline-offset: 2px;
  }
  .release-notes :global(code) {
    font-family: var(--font-mono, ui-monospace, monospace);
    font-size: 0.7rem;
    background: var(--color-secondary);
    border-radius: 0.25rem;
    padding: 0.05rem 0.25rem;
  }
  .release-notes :global(details) {
    margin: 0.4rem 0;
    color: var(--color-txtsecondary);
  }
  .release-notes :global(summary) {
    cursor: pointer;
    font-size: 0.7rem;
  }
  .release-notes :global(img) {
    max-width: 100%;
    height: auto;
    border-radius: 0.375rem;
  }
  .release-notes {
    overflow-wrap: anywhere;
  }
</style>
