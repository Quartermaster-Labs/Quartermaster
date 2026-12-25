<script lang="ts">
  import { tip } from "../../lib/tooltip";
  import type { Snippet } from "svelte";
  import type { ToolIcon } from "./chatHelpers";
  import { ArrowUp, Square, X } from "lucide-svelte";
  import ModelSelector from "./ModelSelector.svelte";
  import type { ModelCategory } from "../../lib/modelUtils";

  // The box one writes in: what mode it is in, the text, and a row with the
  // tools on the left and the model and Send on the right.
  interface Props {
    value?: string;
    placeholder?: string;
    textareaEl?: HTMLTextAreaElement;
    onKeydown?: (e: KeyboardEvent) => void;
    onPaste?: (e: ClipboardEvent) => void;
    // Ranges of `value` to underline (character offsets). A native <textarea>
    // cannot style a substring, so a transparent mirror of the text is laid out
    // behind it and the ranges are decorated there. `pending` is dotted and
    // muted (still being checked), `valid` is solid in the primary colour.
    underlines?: { start: number; end: number; state: "pending" | "valid" }[];
    busy?: boolean;
    canSend?: boolean;
    onSend: () => void;
    onStop?: () => void;
    modelValue?: string;
    // Fired only on an explicit pick in the dropdown (not on programmatic changes
    // to modelValue): chat uses it to bind the model to the open conversation.
    onModelChange?: (value: string) => void;
    category: ModelCategory;
    // The mode the composer is in, if any; closing it goes back to plain chat.
    tag?: { label: string; icon: ToolIcon; image?: string; onClose: () => void };
    topExtra?: Snippet;
    leftButtons?: Snippet;
  }
  let {
    value = $bindable(""),
    placeholder = "",
    textareaEl = $bindable(undefined),
    onKeydown,
    onPaste,
    underlines,
    busy = false,
    canSend = true,
    onSend,
    onStop,
    modelValue = $bindable(""),
    onModelChange,
    category,
    tag,
    topExtra,
    leftButtons,
  }: Props = $props();

  // The mirror's content: `value` cut into plain and underlined runs. Ranges are
  // clamped and overlaps skipped, so a stale range (the text changed a frame
  // before the caller recomputed) can never throw or repeat text.
  const mirror = $derived.by(() => {
    if (!underlines) return null;
    const out: { text: string; state: "pending" | "valid" | null }[] = [];
    let at = 0;
    for (const u of [...underlines].sort((a, b) => a.start - b.start)) {
      const start = Math.max(u.start, at);
      const end = Math.min(u.end, value.length);
      if (end <= start) continue;
      if (start > at) out.push({ text: value.slice(at, start), state: null });
      out.push({ text: value.slice(start, end), state: u.state });
      at = end;
    }
    if (at < value.length) out.push({ text: value.slice(at), state: null });
    return out;
  });

  let mirrorEl = $state<HTMLDivElement>();
  function syncMirror() {
    if (mirrorEl && textareaEl) mirrorEl.scrollTop = textareaEl.scrollTop;
  }
  // After every DOM update: typing can move the textarea's scroll position
  // (caret following) without a scroll event the mirror would have heard first.
  $effect(() => {
    value;
    mirror;
    mirrorEl;
    syncMirror();
  });
</script>

<div class="composer-shell">
  {#if tag}
    {@const Icon = tag.icon}
    <span class="-ml-1.5 inline-flex max-w-full items-center gap-2 self-start rounded-full bg-primary/20 py-1 pl-2.5 pr-1 text-label font-medium text-txtmain">
      {#if tag.image}
        <img src={tag.image} alt="" class="-ml-1 h-6 w-6 rounded-full object-cover" />
      {:else}
        <Icon class="h-4 w-4 shrink-0" />
      {/if}
      <span class="truncate">{tag.label}</span>
      <button type="button" class="grid h-6 w-6 place-items-center rounded-full text-txtsecondary hover:text-txtmain" onclick={tag.onClose} aria-label="Leave {tag.label}">
        <X class="h-3.5 w-3.5" />
      </button>
    </span>
  {/if}
  {@render topExtra?.()}
  <div class="relative">
    {#if mirror}
      <!-- The mirror sits behind the textarea (the textarea is `relative` and
           later in the DOM, so it paints on top; its background is transparent).
           It is sized by `inset-0` against this wrapper, which is exactly as tall
           as the textarea, so it follows the textarea's auto-grow with no JS.
           NO whitespace between the tags below: it is pre-wrap, so any template
           indentation would become text and shift every run. The trailing
           zero-width space gives a final empty line (value ends in a newline)
           a line box, which pre-wrap would otherwise collapse. No coordinates are
           measured anywhere, so the interface `zoom` scales both layers alike. -->
      <div bind:this={mirrorEl} class="composer-mirror" aria-hidden="true">{#each mirror as seg}{#if seg.state}<span class="composer-ul composer-ul--{seg.state}">{seg.text}</span>{:else}{seg.text}{/if}{/each}{value.endsWith("\n") ? "\u200b" : ""}</div>
    {/if}
    <textarea
      bind:this={textareaEl}
      class="composer-textarea pretty-scroll relative block min-h-[2.25rem] max-h-[30rem]"
      rows="1"
      {placeholder}
      aria-label={placeholder}
      bind:value
      onkeydown={onKeydown}
      onpaste={onPaste}
      onscroll={syncMirror}
    ></textarea>
  </div>

  <div class="flex items-center gap-2">
    <div class="-ml-2 flex shrink-0 items-center gap-0.5">
      {@render leftButtons?.()}
    </div>
    <div class="ml-auto flex min-w-0 items-center gap-3">
      <ModelSelector bind:value={modelValue} disabled={busy} {category} onChange={onModelChange} ghost dropUp alignRight />
      <!-- While something runs, Stop takes Send's place; Enter still queues. -->
      {#if busy}
        <button type="button" class="composer-send" onclick={onStop} aria-label="Stop" use:tip={"Stop"}>
          <Square class="h-4 w-4" fill="currentColor" />
        </button>
      {:else}
        <button type="button" class="composer-send" onclick={onSend} disabled={!canSend} aria-label="Send" use:tip={"Send"}>
          <ArrowUp class="h-5 w-5" />
        </button>
      {/if}
    </div>
  </div>
</div>
