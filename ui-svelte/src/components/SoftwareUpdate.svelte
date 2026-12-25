<script lang="ts">
  // The Quartermaster build itself, as one of the Settings groups: what is installed, what is available, one button to move
  // between them.
  //
  // The sidebar already carries an update button, but it only exists WHEN an
  // update exists — so there was nowhere to answer "am I current?", and no way
  // to ask before the server's six-hour poll came round. This is that place.
  // The state machine is shared with the sidebar (stores/update), so an update
  // started here shows its progress there and vice versa.
  import { onMount } from "svelte";
  import { ArrowUpCircle, RefreshCw, ExternalLink } from "lucide-svelte";
  import SettingGroup from "./SettingGroup.svelte";
  import { tip } from "../lib/tooltip";
  import { versionInfo } from "../stores/api";
  import {
    updateStatus,
    updateBusy,
    updateChecking,
    updateCheckError,
    fetchUpdateStatus,
    checkForUpdates,
    applyUpdate,
    resumePolling,
    updateProgressLabel,
    updatePercent,
    whatsNewOpen,
  } from "../stores/update";

  onMount(async () => {
    const st = await fetchUpdateStatus();
    // An apply that was started elsewhere (the sidebar, another tab) and is
    // still running: adopt it rather than showing an idle card with a button.
    resumePolling(st?.phase);
  });

  // The status is authoritative once read; /api/version is the fallback for the
  // first paint, before the fetch lands.
  let latest = $derived($updateStatus?.latest || $versionInfo.latest_version || "");
  let available = $derived($updateStatus?.available ?? $versionInfo.update_available ?? false);
  let blocked = $derived($updateStatus?.blocked || $versionInfo.update_blocked || "");
  let releaseURL = $derived($updateStatus?.release_url || $versionInfo.release_url || "");
  // undefined until the status arrives — treated as "assume it checks", so the
  // card does not flash "development build" at a release install on every open.
  let checks = $derived($updateStatus?.enabled ?? true);
  let manualRestart = $derived(($updateStatus?.restart ?? $versionInfo.update_restart ?? "auto") === "manual");

  let label = $derived(updateProgressLabel($updateStatus, $updateBusy));
  let pct = $derived(updatePercent($updateStatus));

  // Relative, because the absolute time answers a question nobody asked: what
  // matters is whether the answer on screen is minutes or days old.
  function agoLabel(iso: string | undefined): string {
    if (!iso) return "";
    const t = Date.parse(iso);
    if (!Number.isFinite(t)) return "";
    const secs = Math.max(0, Math.round((Date.now() - t) / 1000));
    if (secs < 60) return "just now";
    if (secs < 3600) return `${Math.floor(secs / 60)} min ago`;
    if (secs < 86400) return `${Math.floor(secs / 3600)} h ago`;
    return `${Math.floor(secs / 86400)} d ago`;
  }
  // Year 1 is Go's empty time: a development build never checks.
  let checkedAgo = $derived($updateStatus?.checked_at?.startsWith("0001") ? "" : agoLabel($updateStatus?.checked_at));
</script>

<SettingGroup title="Quartermaster" help="An update swaps the running program in place, without an installer. The previous one is kept beside it until the next start, so a bad update can be rolled back. Release builds check at the start and every six hours; a build from source has no release to compare with, so it never does.">
  <div class="cfg-row">
    <span class="cfg-name">
      <span use:tip={[`Commit ${$versionInfo.commit?.substring(0, 7) ?? "unknown"}`, $versionInfo.build_date && $versionInfo.build_date !== "unknown" ? `Built ${$versionInfo.build_date}` : ""].filter(Boolean).join("\n")}>{$versionInfo.version}</span>
      <span class="text-label {available ? 'text-primary' : 'text-txtsecondary'}">
        {#if !checks}development build{:else if available}{latest} is available{:else if $updateStatus?.checked_at}up to date{/if}
      </span>
    </span>
    {#if releaseURL}
      <a href={releaseURL} target="_blank" rel="noreferrer" class="icon-btn shrink-0" use:tip={"Release notes on GitHub"} aria-label="Open the release notes"><ExternalLink size={15} /></a>
    {/if}
  </div>

  {#if checks}
    <div class="flex flex-wrap items-center gap-2 py-1">
      {#if available && !blocked}
        <button
          type="button"
          class="btn btn--sm btn--primary inline-flex items-center gap-1.5"
          disabled={$updateBusy}
          use:tip={manualRestart ? "Install it now; this install is supervised, so it switches over on the next service restart" : "Download, verify and swap in the new program, then restart"}
          onclick={() => applyUpdate()}><ArrowUpCircle size={13} /> {$updateBusy ? label : `Update to ${latest}`}</button
        >
      {/if}
      <button type="button" class="btn btn--sm inline-flex items-center gap-1.5" disabled={$updateChecking} use:tip={checkedAgo ? `Checked ${checkedAgo}` : "Ask GitHub now"} onclick={() => checkForUpdates()}>
        <RefreshCw size={13} class={$updateChecking ? "animate-spin" : ""} />
        {$updateChecking ? "Checking…" : "Check for updates"}
      </button>
      <!-- What an offered update brings, or what the running version changed. -->
      <button type="button" class="btn btn--sm" onclick={() => whatsNewOpen.set(available ? "pending" : "installed")}>{available ? "What's new" : "Release notes"}</button>
    </div>
  {/if}

  {#if $updateBusy}
    <div class="flex flex-col gap-1 py-1">
      <div class="h-1.5 overflow-hidden rounded-full bg-field"><div class="h-full rounded-full bg-primary transition-[width]" style={`width:${pct}%`}></div></div>
      <span class="text-label text-txtsecondary">{label}{manualRestart ? ". Restart the service afterwards to switch over" : ""}</span>
    </div>
  {/if}
  {#if $updateCheckError}<p class="cfg-note !text-error">{$updateCheckError}</p>{/if}

  <!-- A release exists but this install cannot replace its own binary: a container
       image, or a folder this process cannot write. Not an error: the update has to
       come from wherever this copy was installed from. -->
  {#if available && blocked}
    <p class="cfg-warn">
      {latest} cannot be installed from here: {blocked}.
      {#if releaseURL}<a href={releaseURL} target="_blank" rel="noreferrer" class="underline hover:text-primary">Get it manually</a>.{/if}
    </p>
  {/if}
</SettingGroup>
