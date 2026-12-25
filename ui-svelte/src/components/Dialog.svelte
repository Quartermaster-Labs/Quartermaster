<script lang="ts" module>
  import type { X } from "lucide-svelte";
  export interface DialogTab {
    id: string;
    label: string;
    icon: typeof X;
  }
  // Escape is for the one in front.
  const stack: object[] = [];
</script>

<script lang="ts">
  // The one dialog frame: a title and a cross, or a list of tabs down the left side.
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
    /** Beside the title. */
    head?: Snippet;
    foot?: Snippet;
    children: Snippet;
    /** The content brings its own padding and scrolling. */
    bare?: boolean;
    /** Only its own buttons close it: something in it would be lost. */
    keep?: boolean;
  }
  let { title, onclose, width = 32, height, tabs, tab = $bindable(""), head, foot, children, bare = false, keep = false }: Props = $props();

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
    class:has-tabs={!!tabs}
    style="max-width:{width}rem;{height ? `height:${height}rem;` : ''}"
    role="dialog"
    aria-modal="true"
    aria-label={title}
    tabindex="-1"
    use:hold
    use:room
    onkeydown={keepFocus}
  >
    {#if tabs}
      <nav aria-label={title}>
        <div class="name">{title}</div>
        {#each tabs as t (t.id)}
          <button type="button" aria-current={t.id === tab ? "page" : undefined} onclick={() => (tab = t.id)}><t.icon size={16} class="shrink-0" />{t.label}</button>
        {/each}
      </nav>
      <button type="button" class="icon-btn cross" aria-label="Close" onclick={onclose}><Close size={17} /></button>
    {/if}
    <div class="qm-dlg-main">
      {#if !tabs}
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
  nav {
    display: flex;
    flex: none;
    flex-direction: column;
    gap: 0.125rem;
    width: 12.5rem;
    padding: 0.875rem 0.75rem;
  }
  .name {
    padding: 0.1875rem 0.75rem 0.625rem;
    font-size: 0.9375rem;
    font-weight: 600;
  }
  nav button {
    display: flex;
    flex: none;
    align-items: center;
    gap: 0.625rem;
    min-height: 2.25rem;
    padding: 0 0.75rem;
    border-radius: 0.75rem;
    color: var(--color-txtsecondary);
    white-space: nowrap;
    text-align: left;
    transition: background-color 150ms;
  }
  nav button:hover {
    background: var(--color-secondary);
    color: var(--color-txtmain);
  }
  nav button[aria-current] {
    background: var(--color-sel);
    color: var(--color-txtmain);
    font-weight: 500;
  }
  .cross {
    position: absolute;
    top: 0.75rem;
    right: 0.75rem;
    z-index: 1;
  }
  .has-tabs .qm-dlg-body {
    padding: 0.875rem 3.25rem 1.5rem 1.25rem;
  }
  /* Too narrow for a column of tabs: a strip on top. */
  .has-tabs:global([data-room~="snug"]) {
    flex-direction: column;
  }
  .has-tabs:global([data-room~="snug"]) nav {
    flex-direction: row;
    width: auto;
    overflow-x: auto;
    padding: 0.75rem 3rem 0.375rem 0.75rem;
  }
  .has-tabs:global([data-room~="snug"]) .name {
    display: none;
  }
  .has-tabs:global([data-room~="snug"]) .qm-dlg-body {
    padding: 0.5rem 1.25rem 1.25rem;
  }
</style>
