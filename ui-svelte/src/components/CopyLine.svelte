<script lang="ts">
  // Something to paste elsewhere, with the button that copies it.
  import { Check, Copy } from "lucide-svelte";
  import { copyText } from "../lib/copy";
  import { tip } from "../lib/tooltip";
  let { text, label = "Copy", class: cls = "" }: { text: string; label?: string; class?: string } = $props();
  let copied = $state(false);
  async function copy(): Promise<void> {
    if (!(await copyText(text))) return;
    copied = true;
    setTimeout(() => (copied = false), 1400);
  }
</script>

<span class="inline-flex min-w-0 max-w-full items-center gap-1 {cls}">
  <code class="min-w-0 truncate rounded-full bg-surface px-3 py-1.5 font-mono text-xs">{text}</code>
  <button type="button" class="icon-btn shrink-0" aria-label={label} use:tip={copied ? "Copied" : label} onclick={() => void copy()}>
    {#if copied}<Check size={16} class="text-primary" />{:else}<Copy size={16} />{/if}
  </button>
</span>
