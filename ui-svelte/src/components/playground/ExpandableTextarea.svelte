<script lang="ts">
  import { tip } from "../../lib/tooltip";
  import { untrack } from "svelte";
  import { Maximize2 } from "lucide-svelte";
  import Dialog from "../Dialog.svelte";

  interface Props {
    value: string;
    placeholder?: string;
    rows?: number;
    disabled?: boolean;
    onkeydown?: (event: KeyboardEvent) => void;
  }

  let {
    value = $bindable(),
    placeholder = "",
    rows = 3,
    disabled = false,
    onkeydown,
  }: Props = $props();

  let isExpanded = $state(false);
  let expandedValue = $state("");
  let expandedTextarea: HTMLTextAreaElement | undefined = $state();

  function openExpanded() {
    expandedValue = value;
    isExpanded = true;
  }

  function closeExpanded() {
    isExpanded = false;
  }

  function saveExpanded() {
    value = expandedValue;
    isExpanded = false;
  }

  function handleKeyDown(event: KeyboardEvent) {
    if (event.key === "Escape") {
      closeExpanded();
    }
  }

  // Focus the textarea when expanded view opens
  $effect(() => {
    if (isExpanded && expandedTextarea) {
      expandedTextarea.focus();
      const len = untrack(() => expandedValue.length);
      expandedTextarea.setSelectionRange(len, len);
    }
  });
</script>

<div class="flex-1 relative group flex items-stretch min-h-0">
  <textarea
    class="w-full px-3 py-2 pr-10 rounded border border-card-border bg-surface focus:outline-none focus:ring-2 focus:ring-inset focus:ring-primary resize-none"
    {placeholder}
    {rows}
    bind:value
    {onkeydown}
    {disabled}
  ></textarea>
  <button
    class="absolute top-2 right-2 p-1.5 rounded-lg opacity-60 md:opacity-0 group-hover:opacity-100 transition-opacity bg-surface/90 hover:bg-surface border border-card-border shadow-sm"
    onclick={openExpanded}
    use:tip={"Expand to edit"}
    type="button"
    {disabled}
  >
    <Maximize2 class="w-4 h-4" />
  </button>
</div>

{#if isExpanded}
  <Dialog title="Edit text" width={56} height={44} bare keep onclose={closeExpanded}>
    <div class="flex min-h-0 flex-1 px-5">
      <textarea
        bind:this={expandedTextarea}
        class="cfg-input pretty-scroll w-full resize-none !rounded-2xl !px-4 !py-3 !text-sm leading-relaxed"
        {placeholder}
        aria-label="Text"
        bind:value={expandedValue}
        onkeydown={handleKeyDown}
      ></textarea>
    </div>
    {#snippet foot()}
      <button class="btn" onclick={closeExpanded} type="button">Cancel</button>
      <button class="btn btn--primary" onclick={saveExpanded} type="button">Done</button>
    {/snippet}
  </Dialog>
{/if}
