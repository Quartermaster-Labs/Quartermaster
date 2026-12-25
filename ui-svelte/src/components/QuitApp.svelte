<script lang="ts">
  // The way out for a desktop without a tray (a standard GNOME), where closing the
  // window leaves the server running and there is no icon to exit from.
  import { askConfirm } from "../lib/confirm";
  import { isNative } from "../lib/native";
  import SettingRow from "./SettingRow.svelte";

  let quitting = $state(false);
  let error = $state("");

  async function quit(): Promise<void> {
    const ok = await askConfirm({
      title: "Quit Quartermaster?",
      body: "Stops the server and unloads every model. Apps that use it lose their connection.",
      confirmLabel: "Quit",
      danger: true,
    });
    if (!ok) return;
    quitting = true;
    error = "";
    try {
      const r = await fetch("/api/app/quit", { method: "POST", headers: { "X-Quartermaster-Quit": "1" } });
      if (!r.ok) throw new Error((await r.text()).trim() || `HTTP ${r.status}`);
      // The window closes by itself once the server is gone.
    } catch (e) {
      quitting = false;
      error = e instanceof Error ? e.message : String(e);
    }
  }
</script>

<!-- The app window only: a browser may be on another machine, which the server
     refuses. -->
{#if isNative}
  <SettingRow as="div" label="Quit Quartermaster" help="Closing the window keeps Quartermaster running. This stops the server and unloads every model.">
    <button class="btn btn--sm btn--danger-outline shrink-0" disabled={quitting} onclick={quit}>{quitting ? "Quitting…" : "Quit"}</button>
  </SettingRow>
  {#if error}<p class="cfg-note !text-error">{error}</p>{/if}
{/if}
