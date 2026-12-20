<script lang="ts">
  // The update affordance: a split "What's new · vX | Install" pill while a
  // release is on offer, and a passive "New in vX" chip after one has been
  // installed, until its notes are opened. Nothing at all otherwise.
  //
  // Lives in the native title bar, and in a browser (which has no title bar)
  // at the right end of the status rail; the caller picks which by where it
  // mounts this. Never in playground mode: updating is an operator action and
  // the update routes are admin-only.
  //
  // Deliberately never auto-opens anything. The chip waits to be clicked, or
  // dismissed with its X.
  import { ArrowUpCircle, X } from "lucide-svelte";
  import { tip } from "../lib/tooltip";
  import { versionInfo } from "../stores/api";
  import { showInstalledChip } from "../lib/releaseNotes";
  import {
    applyUpdate,
    initNotesSeen,
    markNotesSeen,
    notesSeen,
    updateBusy,
    updateProgressLabel,
    updateStatus,
    whatsNewOpen,
  } from "../stores/update";

  // In the title bar, every control must swallow mousedown or the window drag
  // eats the click. Harmless in the status rail.
  function keepClickable(e: MouseEvent): void {
    e.stopPropagation();
  }

  const current = $derived($versionInfo.version);
  $effect(() => {
    if (current && current !== "unknown") initNotesSeen(current);
  });

  const available = $derived($versionInfo.update_available ?? false);
  const latest = $derived($updateStatus?.latest || $versionInfo.latest_version || "");
  const blocked = $derived($updateStatus?.blocked || $versionInfo.update_blocked || "");
  const manual = $derived(($updateStatus?.restart ?? $versionInfo.update_restart ?? "auto") === "manual");
  const chip = $derived(!available && showInstalledChip(current, $notesSeen));
  const installLabel = $derived(updateProgressLabel($updateStatus, $updateBusy, "Install"));

  const installTip = $derived(
    manual
      ? `Install ${latest} now; this install is supervised, so it switches over on the next service restart`
      : `Download and verify ${latest}, then restart into it. Loaded models are unloaded`,
  );
</script>

{#if available && latest}
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div class="flex h-6 shrink-0 items-stretch overflow-hidden rounded-md border border-primary/45 text-micro" onmousedown={keepClickable} role="group" aria-label="Update available">
    <button
      type="button"
      class="flex items-center gap-1.5 bg-primary/10 px-2 font-medium text-txtmain transition-colors hover:bg-primary/20"
      use:tip={`Read what changed since ${current}`}
      onclick={() => whatsNewOpen.set("pending")}
    >
      <ArrowUpCircle size={13} class="text-primary" />
      <span class="whitespace-nowrap">What's new · {latest}</span>
    </button>
    {#if !blocked}
      <button
        type="button"
        class="whitespace-nowrap bg-primary px-2.5 font-semibold uppercase tracking-wider text-btn-primary-text transition-colors hover:bg-primary-hover disabled:opacity-80 tabular-nums"
        disabled={$updateBusy}
        use:tip={installTip}
        onclick={() => applyUpdate()}
      >{installLabel}</button>
    {/if}
  </div>
{:else if chip}
  <!-- Two buttons in one pill: the label opens the notes, the X retires the
       chip without reading them. Both advance notesSeen, so neither comes back
       until the next update. -->
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div
    class="flex h-6 shrink-0 items-stretch overflow-hidden rounded-full border border-primary/35 bg-primary/10 text-micro text-primary"
    onmousedown={keepClickable}
    role="group"
    aria-label="Recently updated"
  >
    <button
      type="button"
      class="flex items-center gap-1.5 whitespace-nowrap pl-2.5 pr-1.5 transition-colors hover:bg-primary/20"
      use:tip={`Quartermaster was updated to ${current}. See what changed`}
      onclick={() => whatsNewOpen.set("installed")}
    >
      <ArrowUpCircle size={13} />
      New in {current}
    </button>
    <button
      type="button"
      class="flex w-6 items-center justify-center text-primary/70 transition-colors hover:bg-primary/20 hover:text-primary"
      aria-label="Dismiss"
      use:tip={"Dismiss"}
      onclick={() => markNotesSeen(current)}
    >
      <X size={12} />
    </button>
  </div>
{/if}
