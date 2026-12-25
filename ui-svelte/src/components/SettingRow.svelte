<script lang="ts">
  // One setting: its name, explained on hover, and its control on the same line.
  import type { Snippet } from "svelte";
  import { tip } from "../lib/tooltip";
  interface Props {
    label: string;
    help?: string;
    /** The launch flag or key it sets, and a last line such as its default. */
    flag?: string;
    foot?: string;
    /** The control takes the rest of the line (paths, addresses). */
    wide?: boolean;
    off?: boolean;
    /** "div" when the control is not a native input: a label would press it twice. */
    as?: "label" | "div";
    children?: Snippet;
    /** After the name. */
    extra?: Snippet;
    /** On lines of its own, below. */
    under?: Snippet;
  }
  let { label, help = "", flag, foot, wide = false, off = false, as = "label", children, extra, under }: Props = $props();
</script>

<svelte:element this={as} class="cfg-row {wide ? 'cfg-text cfg-lined' : ''} {off ? 'is-off' : ''}">
  <span class="cfg-name">
    <span class="cfg-label" class:has-tip={!!help} use:tip={help ? { title: label, flag, text: help, foot } : ""}>{label}</span>
    {@render extra?.()}
  </span>
  {#if wide}<span class="cfg-ctl">{@render children?.()}</span>{:else}{@render children?.()}{/if}
  {#if under}<div class="cfg-under">{@render under()}</div>{/if}
</svelte:element>
