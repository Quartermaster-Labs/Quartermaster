<script lang="ts">
  // The app window's first row: the tabs, from the side menu's edge on, and the
  // three window buttons. The window has no caption (internal/nativewin strips it).
  //
  // The row is the tabs' alone, with or without a chat open: every page starts one
  // row lower, so nothing moves when a tab opens or closes. It is drawn over the
  // page because a tab in front is a frame that fills the window: the frame leaves
  // the same row empty and says where its side menu ends (lib/windowRow.ts).
  import * as native from "../lib/native";
  import { cssZoom } from "../lib/uiZoom";
  import { rowEdge, defaultEdge, windowDrag } from "../lib/windowRow";
  import { isDarkMode } from "../stores/theme";
  import { uiScale } from "../stores/uiScale";
  import { activeTabId, appTabs } from "../stores/appTabs";
  import WindowControls from "./WindowControls.svelte";
  import TabStrip from "./TabStrip.svelte";
  import { playgroundPort } from "../stores/playgroundAuth";
  import { playgroundURL } from "../lib/nav";

  // Only the dashboard has tabs.
  let { home = false }: { home?: boolean } = $props();

  const front = $derived($appTabs.find((t) => t.id === $activeTabId));
  const own = $derived($rowEdge.height ? $rowEdge : (void $uiScale, defaultEdge()));
  const edge = $derived(front?.row ?? own);
  // Screen pixels to this document's.
  const zoom = $derived((void $uiScale, void edge, cssZoom(document.documentElement)));

  // The window's two top corners belong to DWM, not to the page: the rounded
  // mask leaves a stub of window frame there that the page cannot paint over,
  // and in the default frame colour it reads as a small white dot in each
  // corner. Handing the frame the page's own colour hides both.
  //
  // Read from an element rather than from a token, so it stays right whatever
  // `bg-chrome` resolves to, and re-read on every theme flip. The rAF is not
  // decoration: `data-theme` is set by an effect of its own, and reading the
  // computed style in the same tick can catch the colour the page is leaving.
  let swatch = $state<HTMLElement | null>(null);
  $effect(() => {
    void $isDarkMode;
    const el = swatch;
    if (!el) return;
    const id = requestAnimationFrame(() => native.setCaptionColor(getComputedStyle(el).backgroundColor));
    return () => cancelAnimationFrame(id);
  });
</script>

{#if native.isNative}
  <header
    class="pointer-events-none fixed inset-x-0 top-0 z-30 flex"
    style="height: {edge.height / zoom}px; padding-left: {edge.left / zoom}px; --winbtn-h: {edge.height}px"
  >
    <span bind:this={swatch} class="hidden bg-chrome"></span>
    <div class="pointer-events-auto flex min-w-0 flex-1 items-center px-3" use:windowDrag>
      {#if home}<TabStrip playgroundURL={playgroundURL($playgroundPort)} />{/if}
    </div>
    <div class="pointer-events-auto"><WindowControls /></div>
  </header>
{/if}
