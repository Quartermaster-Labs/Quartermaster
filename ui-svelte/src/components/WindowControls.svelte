<script lang="ts">
  // The three system verbs for a frameless window, in the corner Windows always
  // puts them. Shared by the wizard's header and the app's title bar so the two
  // windows cannot drift into having different close buttons.
  //
  // Renders nothing outside the native window: in a browser tab these would be
  // three buttons that either lie (there is no window to minimise) or destroy
  // the user's tab.
  import { Minus, Square, X } from "lucide-svelte";
  import * as native from "../lib/native";
</script>

{#if native.isNative}
  <!-- stopPropagation on mousedown, or the drag region underneath swallows the
       press before it can ever become a click. -->
  <div class="winbtns flex shrink-0 self-start" onmousedown={(e) => e.stopPropagation()} role="presentation">
    <button class="winbtn" aria-label="Minimize" onclick={native.minimizeWindow}>
      <Minus size={14} />
    </button>
    <button class="winbtn" aria-label="Maximize" onclick={native.toggleMaximize}>
      <Square size={12} />
    </button>
    <button class="winbtn winbtn--close" aria-label="Close" onclick={native.closeWindow}>
      <X size={14} />
    </button>
  </div>
{/if}

<style>
  /* Immune to the interface size. :root carries `zoom: var(--qm-scale)` (see
     stores/uiScale.ts) and zoom compounds down the tree, so the reciprocal here
     multiplies back to exactly 1: these are SYSTEM verbs, reached for by muscle
     memory, and keep the size and corner every other window has them in.
     Fallback 1 because the wizard shares this component and never sets it. */
  .winbtns {
    zoom: calc(1 / var(--qm-scale, 1));
  }

  /* Sized and coloured like the real Windows caption buttons rather than like
     the app's own .btn. 46 wide is what Windows 11 draws at 100%. As tall as the
     row they sit in (--winbtn-h, screen pixels, from TitleBar); 32 in the wizard. */
  .winbtn {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 46px;
    height: var(--winbtn-h, 32px);
    color: var(--color-txtsecondary);
    background: transparent;
    border: none;
    border-radius: 0;
    cursor: pointer;
  }
  .winbtn:hover {
    background: var(--color-secondary);
    color: var(--color-txtmain);
  }
  /* Close is the one button Windows colours, and the accent red is the same in
     both themes because it is the system's, not ours. */
  .winbtn--close:hover {
    background: #c42b1c;
    color: #fff;
  }
</style>
