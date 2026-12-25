<script lang="ts">
  // Settings that belong together: a heading, how the last save went, the rows.
  import type { Snippet } from "svelte";
  import { tip } from "../lib/tooltip";
  interface Props {
    title: string;
    help?: string;
    saving?: boolean;
    saved?: boolean;
    error?: string | null;
    /** Beside the heading: a count, "custom". */
    note?: string;
    /** At the right end of the heading. */
    action?: Snippet;
    children: Snippet;
  }
  let { title, help = "", saving = false, saved = false, error = "", note = "", action, children }: Props = $props();
</script>

<section>
  <div class="flex min-h-8 items-center gap-2">
    <h3 class="cfg-head cfg-label !mb-0" class:has-tip={!!help} use:tip={help ? { title, text: help } : ""}>{title}</h3>
    {#if note}<span class="text-label text-txtsecondary">{note}</span>{/if}
    <span class="ml-auto text-label text-txtsecondary" role="status">{saving ? "Saving…" : saved ? "Saved" : ""}</span>
    {@render action?.()}
  </div>
  {@render children()}
  {#if error}<p class="cfg-note !text-error [overflow-wrap:anywhere]">{error}</p>{/if}
</section>
