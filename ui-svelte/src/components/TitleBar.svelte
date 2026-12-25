<script lang="ts">
  // The app window's title bar. The window has no caption of its own
  // (internal/nativewin strips it), so this strip IS the caption: the whole
  // width drags, double-click maximises (counted in `titleBarMouseDown` -- a
  // native drag swallows the click a dblclick event would need), and the
  // buttons on the right are the real system verbs.
  //
  // It is a strip of its own because it has to outlive every page: loading, the
  // sign-in and a tab in front are all states the window can be closed from. It
  // is the page's own tone and says nothing; the name lives in the side menu.
  import * as native from "../lib/native";
  import { isDarkMode } from "../stores/theme";
  import WindowControls from "./WindowControls.svelte";
  import TabStrip from "./TabStrip.svelte";
  import { playgroundPort } from "../stores/playgroundAuth";
  import { playgroundURL } from "../lib/nav";

  // Only the dashboard has tabs to show.
  let { home = false }: { home?: boolean } = $props();

  // The window's two top corners belong to DWM, not to this bar: the rounded
  // mask leaves a stub of window frame there that the page cannot paint over,
  // and in the default frame colour it reads as a small white dot in each
  // corner. Handing the frame this bar's own rendered colour hides both.
  //
  // Read from the element rather than from a token, so it stays right whatever
  // `bg-chrome` resolves to, and re-read on every theme flip. The rAF is not
  // decoration: `data-theme` is set by an effect of its own, and reading the
  // computed style in the same tick can catch the colour the bar is leaving.
  let bar = $state<HTMLElement | null>(null);
  $effect(() => {
    void $isDarkMode;
    const el = bar;
    if (!el) return;
    const id = requestAnimationFrame(() =>
      native.setCaptionColor(getComputedStyle(el).backgroundColor),
    );
    return () => cancelAnimationFrame(id);
  });
</script>

<!-- Nothing at all in a browser tab. The whole component is behind the feature
     test rather than just the buttons, or a browser would get an empty 2rem
     strip above the app and lose 2rem of viewport to it. -->
{#if native.isNative}
  <header
    bind:this={bar}
    class="titlebar flex h-8 shrink-0 items-center gap-2 bg-chrome pl-2"
    onmousedown={native.titleBarMouseDown}
    role="presentation"
  >
    {#if home}
      <TabStrip playgroundURL={playgroundURL($playgroundPort)} />
    {/if}
    <!-- Grows to fill, so the empty bar is all drag handle. -->
    <div class="flex-1"></div>
    <WindowControls />
  </header>
{/if}

<style>
  /* Dragging a frameless window is a mousedown that never becomes a click: the
     window manager takes the mouse mid-gesture. Without this the pointer sweeps
     a text selection across the bar on the way, and it stays highlighted after
     the drag ends. */
  .titlebar {
    user-select: none;
    -webkit-user-select: none;
  }
</style>
