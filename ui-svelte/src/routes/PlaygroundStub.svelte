<script lang="ts">
  import { playgroundPort } from "../stores/playgroundAuth";
  import LedMark from "../components/LedMark.svelte";
  import { isNative } from "../lib/native";
  import { openTab } from "../stores/appTabs";

  // See Sidebar: in the app window this opens a tab rather than leaving for the
  // browser. The href stays real so the browser case is an ordinary link.
  function openPlayground(e: MouseEvent): void {
    if (!isNative) return;
    e.preventDefault();
    openTab(url);
  }

  const url = $derived(
    $playgroundPort ? `${location.protocol}//${location.hostname}:${$playgroundPort}/ui/` : ""
  );
</script>

<div class="h-full flex flex-col items-center justify-center gap-3 text-txtsecondary">
  <LedMark />
  {#if url}
    <p>Chat, pictures and speech live in the playground.</p>
    <!-- data-qm-inapp: same capture-phase problem as the sidebar's entry --
         without it the document-level external link handler wins and this opens
         in the system browser instead of a tab. -->
    <a href={url} target="_blank" rel="noopener" data-qm-inapp onclick={openPlayground} class="btn btn--primary">
      Open the playground
    </a>
  {:else}
    <p>The playground is not enabled. Start the server with <code>-playground-port</code>.</p>
  {/if}
</div>
