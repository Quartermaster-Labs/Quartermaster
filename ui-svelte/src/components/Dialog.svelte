<script lang="ts" module>
  import type { X } from "lucide-svelte";
  export interface DialogTab {
    id: string;
    label: string;
    icon?: typeof X;
  }
  // Escape is for the one in front.
  const stack: object[] = [];
</script>

<script lang="ts">
  // The one dialog frame: a title and a cross, or a column of tabs (or of anything) down the left side.
  import type { Snippet } from "svelte";
  import { X as Close } from "lucide-svelte";
  import { room } from "../lib/room";
  interface Props {
    title: string;
    onclose: () => void;
    /** rem */
    width?: number;
    /** rem; left out, it is as tall as what is in it. */
    height?: number;
    tabs?: readonly DialogTab[];
    tab?: string;
    /** A column down the side in place of tabs, under the title: a `.qm-side-list` of `.qm-side-row`s. */
    side?: Snippet;
    /** Of that column, rem. */
    sideWidth?: number;
    /** Beside the title. */
    head?: Snippet;
    foot?: Snippet;
    children: Snippet;
    /** The content brings its own padding and scrolling. */
    bare?: boolean;
    /** Only its own buttons close it: something in it would be lost. */
    keep?: boolean;
  }
  let { title, onclose, width = 32, height, tabs, tab = $bindable(""), side, sideWidth = 12.5, head, foot, children, bare = false, keep = false }: Props = $props();

  const me = {};
  function hold(node: HTMLElement) {
    const before = document.activeElement as HTMLElement | null;
    stack.push(me);
    node.focus({ preventScroll: true });
    return {
      destroy() {
        stack.splice(stack.indexOf(me), 1);
        before?.focus?.({ preventScroll: true });
      },
    };
  }

  function onkeydown(e: KeyboardEvent): void {
    // A list or a menu open in here takes the first Escape, a native dialog on top all of them.
    if (e.key !== "Escape" || e.defaultPrevented || stack.at(-1) !== me || document.querySelector("dialog[open]")) return;
    e.preventDefault();
    if (!keep) onclose();
  }

  function keepFocus(e: KeyboardEvent): void {
    if (e.key !== "Tab") return;
    const panel = e.currentTarget as HTMLElement;
    const all = [...panel.querySelectorAll<HTMLElement>("a[href], button, input, select, textarea, summary, [tabindex='0']")].filter((n) => !(n as HTMLButtonElement).disabled && n.offsetParent !== null);
    if (!all.length) return;
    const at = document.activeElement;
    if (e.shiftKey ? at === all[0] || at === panel : at === all.at(-1)) {
      e.preventDefault();
      (e.shiftKey ? all.at(-1) : all[0])?.focus();
    }
  }

  // Only a press that also began on the backdrop: not the end of a text selection.
  let pressed = false;
</script>

<svelte:window {onkeydown} />

<div
  class="back fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4"
  role="presentation"
  onpointerdown={(e) => (pressed = e.target === e.currentTarget)}
  onclick={(e) => !keep && pressed && e.target === e.currentTarget && onclose()}
>
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div
    class="qm-dlg w-full"
    class:has-side={!!(tabs || side)}
    style="max-width:{width}rem;{height ? `height:${height}rem;` : ''}"
    role="dialog"
    aria-modal="true"
    aria-label={title}
    tabindex="-1"
    use:hold
    use:room
    onkeydown={keepFocus}
  >
    {#if tabs || side}
      <nav class="qm-side" class:is-strip={!side} style="--side-w:{sideWidth}rem" aria-label={title}>
        <div class="qm-side-name">{title}{@render head?.()}</div>
        {#if side}{@render side()}{:else}
          <div class="qm-side-list pretty-scroll">
            <div>
              {#each tabs ?? [] as t (t.id)}
                <button type="button" class="qm-side-row" aria-current={t.id === tab ? "page" : undefined} onclick={() => (tab = t.id)}>{#if t.icon}<t.icon size={16} class="shrink-0" />{/if}{t.label}</button>
              {/each}
            </div>
          </div>
        {/if}
      </nav>
      <button type="button" class="icon-btn qm-dlg-cross" aria-label="Close" onclick={onclose}><Close size={17} /></button>
    {/if}
    <div class="qm-dlg-main">
      {#if !tabs && !side}
        <div class="qm-dlg-top">
          <h2 class="qm-dlg-title">{title}</h2>
          {@render head?.()}
          <button type="button" class="icon-btn ml-auto shrink-0" aria-label="Close" onclick={onclose}><Close size={17} /></button>
        </div>
      {/if}
      {#if bare}{@render children()}{:else}<div class="qm-dlg-body pretty-scroll">{@render children()}</div>{/if}
      {#if foot}<div class="qm-dlg-foot">{@render foot()}</div>{/if}
    </div>
  </div>
</div>

<style>
  /* Clear of the window's top row, which is drawn over a tab. */
  .back {
    padding-top: calc(1rem + var(--qm-row));
  }
  .qm-dlg {
    max-height: calc(100vh / var(--qm-scale) - 2rem - var(--qm-row));
  }
  .has-side .qm-dlg-body {
    padding: 0.875rem 3.25rem 1.5rem 1.5rem;
  }
  .has-side:global([data-room~="snug"]) .qm-dlg-body {
    padding: 0.75rem 1.25rem 1.25rem;
  }
</style>
