<script lang="ts">
  // The first row of every page: its tabs or its own controls, then its actions.
  // No title: the side menu says where one is. `named` is for a page the menu does
  // not list, a model's own.
  // In the app window it sits under the tabs' row (TitleBar).
  import type { Snippet } from "svelte";
  import { isNative } from "../lib/native";
  interface Props {
    /** For screen readers, and shown when `named`. */
    title: string;
    named?: boolean;
    /** One quiet line about the page. */
    sub?: string;
    /** A line under the row; tabs in the row bring their own underline to it. */
    line?: boolean;
    children?: Snippet;
    actions?: Snippet;
  }
  let { title, named = false, sub = "", line = false, children, actions }: Props = $props();
</script>

<header
  class="flex shrink-0 items-center gap-x-3 pl-7 pr-5 snug:pl-4 snug:pr-3 {isNative ? 'h-12' : 'h-14'} {line ? 'border-b border-border' : ''}"
>
  <h2 class={named ? "min-w-0 truncate" : "sr-only"}>{title}</h2>
  {#if sub}<span class="min-w-0 truncate text-sm text-txtsecondary">{sub}</span>{/if}
  {@render children?.()}
  {#if actions}<div class="ml-auto flex shrink-0 items-center gap-2">{@render actions()}</div>{/if}
</header>
