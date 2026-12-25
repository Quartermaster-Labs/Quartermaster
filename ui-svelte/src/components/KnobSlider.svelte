<script lang="ts">
  import type { Snippet } from "svelte";
  // A slider whose knob is the number. Above it: what fits, the way back to
  // automatic, and the end of the range. A tick marks where the card is full; past
  // it the track turns red.
  interface Props {
    label: string;
    /** Drawn at the start of the line above it, when nothing else names it. */
    name?: Snippet;
    min?: number;
    max: number;
    step?: number;
    value: number;
    onvalue: (v: number) => void;
    /** What the number on the knob says; it has room for about seven characters. */
    show?: (v: number) => string;
    /** Automatic picks the value; undefined = there is no automatic. */
    auto?: boolean;
    autoValue?: number;
    autoLabel?: string;
    onauto?: (on: boolean) => void;
    disabled?: boolean;
    /** Where the card is full. */
    limit?: number;
    /** A second tick, for a mark of another kind. */
    mark?: number;
    note?: string;
    end?: string;
  }
  let {
    label, name, min = 0, max, step = 1, value, onvalue, show = String, auto, autoValue, autoLabel = "Automatic", onauto,
    disabled = false, limit, mark, note = "", end,
  }: Props = $props();

  const shown = $derived(Math.min(max, Math.max(min, auto && autoValue !== undefined ? autoValue : Number(value) || min)));
  const at = (v: number): number => (max > min ? Math.min(1, Math.max(0, (v - min) / (max - min))) : 0);
  const over = $derived(limit !== undefined && shown > limit);

  function set(v: number): void {
    // Moving it is choosing a value by hand.
    if (auto) onauto?.(false);
    onvalue(v);
  }
  // The wheel turns it only while it is focused; otherwise the page scrolls.
  function wheel(node: HTMLInputElement) {
    const on = (e: WheelEvent) => {
      if (disabled || document.activeElement !== node) return;
      e.preventDefault();
      set(Math.min(max, Math.max(min, shown + (e.deltaY < 0 ? step : -step))));
    };
    node.addEventListener("wheel", on, { passive: false });
    return { destroy: () => node.removeEventListener("wheel", on) };
  }
</script>

<div class="min-w-0 {disabled ? 'opacity-45' : ''}">
  <!-- The note keeps a readable width: with less than that beside the rest, it gets a line of its own. -->
  <div class="mb-1.5 flex min-h-5 flex-wrap items-center gap-x-3 gap-y-1 text-label text-txtsecondary">
    {#if name}<span class="text-sm text-txtmain">{@render name()}</span>{/if}
    <span class="{name ? 'min-w-0 flex-[1_1_7rem] text-right' : 'flex-[1_1_9rem]'} empty:flex-none {over ? 'text-error' : ''}">{note}</span>
    <span class="ml-auto flex shrink-0 items-center gap-3">
    {#if auto !== undefined}
      <button
        type="button"
        class="rounded-full px-2 py-px transition-colors {auto ? 'bg-surface text-txtmain' : 'enabled:hover:bg-surface enabled:hover:text-txtmain'}"
        aria-pressed={auto}
        {disabled}
        onclick={() => onauto?.(!auto)}>{autoLabel}</button
      >
    {/if}
    <span class="shrink-0">{end ?? show(max)}</span>
    </span>
  </div>
  <div class="knob" class:over style="--v: {at(shown)}">
    <div class="track"><i></i></div>
    {#if limit !== undefined && limit < max && limit > min}<b style="--at: {at(limit)}"></b>{/if}
    {#if mark !== undefined && mark < max && mark > min}<b class="soft" style="--at: {at(mark)}"></b>{/if}
    <div class="num" class:auto>{show(shown)}</div>
    <input
      type="range"
      {min}
      {max}
      {step}
      value={shown}
      {disabled}
      aria-label={label}
      aria-valuetext={auto ? `${autoLabel}, ${show(shown)}` : show(shown)}
      oninput={(e) => set(Number(e.currentTarget.value))}
      use:wheel
    />
  </div>
</div>

<style>
  /* The native thumb is as wide as the drawn knob: a narrower one would stop the
     value short of both ends. */
  .knob {
    --w: 62px;
    position: relative;
    height: 30px;
    --ink: var(--color-primary);
  }
  .knob.over {
    --ink: var(--color-error);
  }
  .track {
    position: absolute;
    inset: 12px 0;
    border-radius: 3px;
    background: var(--color-sel);
    overflow: hidden;
  }
  .track i {
    position: absolute;
    inset: 0 auto 0 0;
    width: calc(var(--w) / 2 + (100% - var(--w)) * var(--v));
    background: var(--ink);
  }
  b {
    position: absolute;
    top: 7px;
    bottom: 7px;
    width: 2px;
    margin-left: -1px;
    border-radius: 1px;
    background: var(--color-txtmain);
    left: calc(var(--w) / 2 + (100% - var(--w)) * var(--at));
  }
  b.soft {
    background: var(--color-warning);
  }
  .num {
    position: absolute;
    top: 0;
    left: calc((100% - var(--w)) * var(--v));
    display: grid;
    place-items: center;
    width: var(--w);
    height: 30px;
    border-radius: 15px;
    background: var(--color-txtmain);
    color: var(--color-background);
    font-size: 0.84375rem;
    font-weight: 600;
    white-space: nowrap;
  }
  .num.auto {
    background: var(--color-sel);
    color: var(--color-txtmain);
  }
  input {
    position: absolute;
    inset: -4px 0;
    width: 100%;
    height: calc(100% + 8px);
    margin: 0;
    opacity: 0;
    cursor: pointer;
    appearance: none;
  }
  input:disabled {
    cursor: not-allowed;
  }
  input::-webkit-slider-thumb {
    appearance: none;
    width: 62px;
    height: 38px;
  }
  input::-moz-range-thumb {
    width: 62px;
    height: 38px;
    border: 0;
  }
  .num:has(+ input:focus-visible) {
    outline: 2px solid var(--color-primary);
    outline-offset: 2px;
  }
</style>
