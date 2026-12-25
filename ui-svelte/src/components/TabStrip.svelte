<script lang="ts">
  // The app window's tabs, in its top row (TitleBar draws them there). The way back
  // to the dashboard is not here: it is the name at the top of a tab's side menu.
  import { Zap, X, Plus, ExternalLink, MessageCircle } from "lucide-svelte";
  import { appTabs, activeTabId, focusTab, closeTab } from "../stores/appTabs";
  import * as native from "../lib/native";
  import { newChatTab } from "../lib/nav";
  import { tip } from "../lib/tooltip";
  import { playgroundPort } from "../stores/playgroundAuth";

  // The whole bar is a drag handle, and a drag is a mousedown the window manager
  // steals -- the click never arrives. Every control up here has to opt out of
  // that, or it looks clickable and does nothing (see TitleBar's keepClickable).
  function keepClickable(e: MouseEvent): void {
    e.stopPropagation();
  }

  let menu = $state<{ id: string; x: number; y: number } | null>(null);

  // Anchored to the TAB, not to the cursor: a browser hangs a tab menu off the
  // tab itself, and right-clicking near a pill's edge should not fling the menu
  // to wherever the pointer happened to be.
  function openMenu(e: MouseEvent, id: string): void {
    e.preventDefault(); // WebView2 would otherwise show Chromium's own menu
    e.stopPropagation();
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    menu = { id, x: r.left, y: r.bottom + 4 };
  }

  function sendToBrowser(id: string, alsoClose: boolean): void {
    const tab = $appTabs.find((t) => t.id === id);
    menu = null;
    if (!tab) return;
    // The browser gets the PLAIN url: the embed params turn a page into a frame
    // that reports to a shell which, in a real browser tab, is not there.
    native.openExternal(tab.externalURL);
    if (alsoClose) closeTab(id);
  }

  // Middle-click closes, as everywhere else that has tabs. auxclick rather than
  // mousedown so it cannot fire mid-drag.
  function onAux(e: MouseEvent, id: string): void {
    if (e.button !== 1) return;
    e.preventDefault();
    closeTab(id);
  }

  $effect(() => {
    if (!menu) return;
    const close = () => (menu = null);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") close();
    };
    // Capture, so a click on anything -- including another tab -- dismisses the
    // menu before that thing handles it.
    window.addEventListener("mousedown", close, true);
    window.addEventListener("keydown", onKey);
    window.addEventListener("blur", close);
    return () => {
      window.removeEventListener("mousedown", close, true);
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("blur", close);
    };
  });
</script>

<!-- min-w-0 so long labels truncate inside the strip instead of pushing the
     window buttons off the right edge. -->
<div class="flex min-w-0 items-center gap-1" role="tablist">
  {#each $appTabs as tab (tab.id)}
    {@const active = $activeTabId === tab.id}
    <div
      class="group/tab flex h-8 min-w-0 max-w-[14rem] shrink items-center gap-1.5 rounded-md pl-3 pr-1.5 text-label transition-colors {active
        ? 'bg-surface text-txtmain'
        : 'text-txtsecondary hover:bg-surface hover:text-txtmain'}"
      onmousedown={keepClickable}
      ondblclick={keepClickable}
      oncontextmenu={(e) => openMenu(e, tab.id)}
      onauxclick={(e) => onAux(e, tab.id)}
      role="presentation"
    >
      <button
        type="button"
        class="flex min-w-0 flex-1 cursor-pointer items-center gap-1.5 truncate text-left"
        role="tab"
        aria-selected={active}
        use:tip={tab.label}
        onclick={() => focusTab(tab.id)}
      >
        {#if tab.busy}
          <!-- Same signal as the browser tab title's bolt, for a window that has
               no browser tab to carry it. -->
          <Zap size={13} class="shrink-0 text-primary" strokeWidth={2.4} />
        {/if}
        <span class="truncate">{tab.label}</span>
      </button>
      <button
        type="button"
        class="shrink-0 cursor-pointer rounded p-0.5 text-txtsecondary opacity-0 transition-opacity hover:bg-secondary hover:text-txtmain group-hover/tab:opacity-100 {active ? 'opacity-70' : ''}"
        use:tip={"Close tab"}
        aria-label="Close tab"
        onclick={() => closeTab(tab.id)}
      >
        <X size={13} />
      </button>
    </div>
  {/each}

  {#if $playgroundPort}
    <!-- One button: a chat bubble at rest, "New chat" under the pointer. The words
         open out of zero width, so an idle row stays quiet. -->
    <button
      type="button"
      class="group/new flex h-8 min-w-8 shrink-0 cursor-pointer items-center justify-center rounded-md px-2 text-label text-txtsecondary transition-colors hover:bg-surface hover:text-txtmain focus-visible:bg-surface focus-visible:text-txtmain"
      aria-label="New chat"
      onmousedown={keepClickable}
      ondblclick={keepClickable}
      onclick={newChatTab}
    >
      <span class="relative grid h-4 w-4 shrink-0 place-items-center">
        <MessageCircle size={16} class="absolute transition-opacity group-hover/new:opacity-0 group-focus-visible/new:opacity-0" />
        <Plus size={16} class="absolute opacity-0 transition-opacity group-hover/new:opacity-100 group-focus-visible/new:opacity-100" />
      </span>
      <span class="grid grid-cols-[0fr] transition-[grid-template-columns] duration-150 ease-out group-hover/new:grid-cols-[1fr] group-focus-visible/new:grid-cols-[1fr] motion-reduce:transition-none">
        <span class="overflow-hidden whitespace-nowrap"><span class="pl-1.5 pr-1">New chat</span></span>
      </span>
    </button>
  {/if}
</div>

{#if menu}
  <!-- Fixed to the viewport, under the tab: the strip itself is inside a low
       bar with overflow of its own, so a menu positioned within it would be
       clipped to a sliver.

       Every coordinate is divided by --qm-scale. :root carries `zoom`, and the
       rect this was measured from is in unzoomed viewport pixels while a fixed
       box inside the zoomed document is laid out in zoomed ones -- so at scale
       1.25 an undivided `left` put the menu 25% of the way across the window
       from the tab it belongs to. Same correction as the vh rules in index.css.

       The min() keeps a menu opened on a far-right tab inside the window; 11rem
       is the min-width above, and 100vw needs the same division. -->
  <div
    class="fixed z-[100] min-w-[11rem] overflow-hidden rounded-md border border-border bg-surface py-1 text-sm shadow-xl shadow-black/30"
    style="left: min({menu.x}px / var(--qm-scale), 100vw / var(--qm-scale) - 11rem); top: calc({menu.y}px / var(--qm-scale))"
    role="menu"
    tabindex="-1"
    onmousedown={(e) => e.stopPropagation()}
  >
    <button
      type="button"
      role="menuitem"
      class="flex w-full cursor-pointer items-center gap-2 px-3 py-1.5 text-left text-txtmain hover:bg-secondary/60"
      onclick={() => sendToBrowser(menu!.id, false)}
    >
      <ExternalLink size={13} strokeWidth={1.8} />
      Open in browser
    </button>
    <button
      type="button"
      role="menuitem"
      class="flex w-full cursor-pointer items-center gap-2 px-3 py-1.5 text-left text-txtmain hover:bg-secondary/60"
      onclick={() => sendToBrowser(menu!.id, true)}
    >
      <ExternalLink size={13} strokeWidth={1.8} />
      Move to browser
    </button>
    <div class="my-1 border-t border-border"></div>
    <button
      type="button"
      role="menuitem"
      class="flex w-full cursor-pointer items-center gap-2 px-3 py-1.5 text-left text-txtmain hover:bg-secondary/60"
      onclick={() => {
        const id = menu!.id;
        menu = null;
        closeTab(id);
      }}
    >
      <X size={13} strokeWidth={1.8} />
      Close tab
    </button>
  </div>
{/if}
