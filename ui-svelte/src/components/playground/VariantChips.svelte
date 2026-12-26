<script lang="ts">
  // A model's variants on one line. Those that do not fit are behind "+2", which opens a second one.
  import type { ChoiceVariant } from "../../lib/modelChoices";
  import { fitChips } from "../../lib/modelChoices";
  import { splitFar } from "../../lib/farModels";
  import { tip } from "../../lib/tooltip";

  interface Props {
    variants: ChoiceVariant[];
    value: string;
    /** Where the arrow keys are. */
    active: string;
    opened: boolean;
    onselect: (id: string) => void;
    onopen: () => void;
  }
  let { variants, value, active, opened, onselect, onopen }: Props = $props();

  let box = $state<HTMLElement | undefined>();
  let room = $state(0);
  let widths = $state<number[]>([]);
  let gap = $state(0);
  /** Width of "+N" itself. */
  let more = $state(0);

  // The box takes what the name leaves and never grows with its chips, and a chip left out keeps
  // its size (it is only invisible), so one reading holds until the panel or the chips change.
  $effect(() => {
    if (!box || opened) return;
    void variants;
    const el = box;
    const read = () => {
      room = el.clientWidth;
      gap = parseFloat(getComputedStyle(el).columnGap) || 0;
      widths = [...el.querySelectorAll<HTMLElement>("[data-id]")].map((c) => c.offsetWidth);
      more = el.querySelector<HTMLElement>(".more")?.offsetWidth ?? 0;
    };
    read();
    const watch = new ResizeObserver(read);
    watch.observe(el);
    return () => watch.disconnect();
  });

  const first = $derived([active, value, ...variants.filter((v) => v.live).map((v) => v.id)].map((id) => variants.findIndex((v) => v.id === id)).filter((i) => i >= 0));
  const shown = $derived(opened ? new Set(variants.keys()) : fitChips(widths, room, gap, more, first));
  const left = $derived(variants.filter((_, i) => !shown.has(i)));
</script>

<div bind:this={box} class="chips" class:has-one={variants.some((v) => v.id === active || v.id === value)} class:is-opened={opened}>
  {#each variants as v, i (v.id)}
    <button type="button" class="chip" class:is-out={!shown.has(i)} class:is-on={v.id === value} class:is-active={v.id === active} role="option" aria-selected={v.id === value} data-id={v.id} use:tip={v.live ? `${splitFar(v.id).model}\nLoaded` : splitFar(v.id).model} onclick={() => onselect(v.id)}>
      {#if v.live}<span class="live"></span>{/if}{v.label}
    </button>
  {/each}
  {#if !opened}
    <button type="button" class="chip more" class:is-out={!left.length} class:is-on={left.some((v) => v.id === value)} class:is-active={left.some((v) => v.id === active)} aria-label="{left.length} more variants" use:tip={left.map((v) => v.label).join(", ")} onclick={onopen}>+{left.length || 1}</button>
  {/if}
</div>

<style>
  .chips {
    position: relative;
    display: flex;
    flex: 1 1 0;
    justify-content: flex-end;
    gap: 0.25rem 0.375rem;
    min-width: 2.5rem;
  }
  /* The name gives way for the one in use. */
  .chips.has-one {
    min-width: 8.5rem;
  }
  .chips.is-opened {
    flex-basis: 100%;
    flex-wrap: wrap;
    justify-content: flex-start;
    padding-bottom: 0.25rem;
  }
  .chip {
    position: relative;
    z-index: 1;
    display: inline-flex;
    flex: none;
    align-items: center;
    gap: 0.3125rem;
    height: 1.5rem;
    padding: 0 0.5625rem;
    border-radius: 999px;
    background: var(--color-field);
    font-size: 0.8125rem;
    color: var(--color-txtsecondary);
    white-space: nowrap;
  }
  .chip.is-out {
    position: absolute;
    right: 0;
    visibility: hidden;
  }
  .chip:hover,
  .chip.is-active {
    background: var(--color-secondary-active);
    color: var(--color-txtmain);
  }
  .chip.is-on {
    background: var(--color-primary);
    color: var(--color-btn-primary-text);
  }
  .live {
    flex: none;
    width: 0.4375rem;
    height: 0.4375rem;
    border-radius: 50%;
    background: var(--color-success);
  }
  .is-on .live {
    background: currentColor;
  }
</style>
