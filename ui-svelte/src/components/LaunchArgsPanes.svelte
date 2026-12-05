<script lang="ts">
  // The two launch-argument panes (ui-svelte/launch-args.md): the user's text
  // stored verbatim, and the composed command it produces. The text is never
  // parsed back into the form fields; the server composes the layers and says
  // which token came from where.
  import Toggle from "./Toggle.svelte";
  import { tip } from "../lib/tooltip";
  import { HelpCircle } from "lucide-svelte";
  import type { PreviewLayers } from "../stores/api";

  interface Props {
    /** The user's launch-argument text, stored verbatim. */
    customArgs: string;
    /** true = the text stays saved but is not applied. */
    customArgsOff: boolean;
    /** Composed command from /preview, with per-token provenance. */
    layers: PreviewLayers | null;
    /** Shown before the first preview arrives (the saved command). */
    fallback?: string;
    /** Variant pane: the model's text, shown as the placeholder. An empty box
     *  inherits it; the literal "none" runs the variant with none. */
    inherited?: string;
    /** Variant pane: inheritance note instead of the enable toggle. */
    variant?: boolean;
    /** Strata: the text is appended to `strata serve` and replaces nothing,
     *  since the engine's flags come from the knobs (no flag table, no check). */
    strata?: boolean;
  }
  let {
    customArgs = $bindable(),
    customArgsOff = $bindable(),
    layers,
    fallback = "",
    inherited = "",
    variant = false,
    strata = false,
  }: Props = $props();

  const toggleHint = $derived(
    strata
      ? "Flags written here are appended to the strata serve command as written; they replace nothing. Engine settings (KV, context, prefill, MTP) belong in the knobs above, which write them into the derived run config. Off keeps the text saved but does not apply it."
      : "Flags written here are appended to the generated command. A flag that sets something the generator also sets replaces the generated one. Off keeps the text saved but does not apply it.",
  );
  const placeholder = $derived(
    variant
      ? inherited
        ? `inherited: ${inherited}`
        : "empty = inherit this model's launch arguments"
      : strata
        ? "appended to strata serve, e.g. --log-level debug"
        : "e.g. --load-mode none -cram 2048",
  );
  const customCount = $derived((layers?.tokens ?? []).filter((t) => t.source === "custom").length);
  const suppressed = $derived((layers?.tokens ?? []).filter((t) => t.suppressed).length);
  // The flag check (table ∪ the backend's --help). An unknown flag only fails at
  // spawn, after a save that looks successful, so it is shown as an error here
  // and confirmed again on save; the other kinds are warnings.
  const issues = $derived(layers?.issues ?? []);
  const blocking = $derived(issues.some((i) => i.kind === "unknown"));
</script>

<details class="group">
  <summary class="cursor-pointer font-semibold text-sm uppercase tracking-wider text-txtsecondary hover:text-txtmain">
    Custom launch arguments {customArgs && !variant ? (customArgsOff ? "(saved, off)" : "(custom)") : ""}
    {#if issues.length}
      <span
        class="ml-2 rounded px-1.5 py-0.5 text-[0.6rem] normal-case {blocking
          ? 'bg-error/10 text-error'
          : 'bg-warning/10 text-warning'}"
      >{issues.length === 1 ? "1 issue" : `${issues.length} issues`}</span>
    {/if}
  </summary>
  {#if variant}
    <p class="text-xs text-txtsecondary mt-2">
      Empty = inherit the model's launch arguments; <code>none</code> = run this variant
      with none.
    </p>
  {:else}
    <label class="flex items-center gap-2 text-sm mt-2">
      <Toggle size="sm" checked={!customArgsOff} onchange={(on) => (customArgsOff = !on)} />
      <span class="text-txtsecondary flex items-center gap-1">
        Enable custom launch arguments
        <span class="inline-flex shrink-0 text-txtsecondary cursor-help hover:text-txtmain" use:tip={toggleHint} aria-label={toggleHint}>
          <HelpCircle size={12} />
        </span>
      </span>
    </label>
  {/if}
  <textarea
    bind:value={customArgs}
    spellcheck="false"
    rows="6"
    disabled={customArgsOff && !variant}
    placeholder={placeholder}
    class="mt-2 w-full bg-background rounded border {blocking
      ? 'border-error'
      : 'border-card-border'} p-3 text-xs font-mono whitespace-pre-wrap break-all resize-y text-txtmain {customArgsOff && !variant
      ? 'opacity-50'
      : ''}"
  ></textarea>
  {#if issues.length}
    <ul class="mt-2 space-y-1 text-xs">
      {#each issues as issue}
        <li class={issue.kind === "unknown" ? "text-error" : "text-warning"}>
          <span class="font-mono">{issue.token}</span>: {issue.message}{#if issue.suggestions?.length}; did you mean <span
              class="font-mono">{issue.suggestions.join(" or ")}</span
            >?{/if}
        </li>
      {/each}
    </ul>
  {/if}
</details>

<details class="group">
  <summary class="cursor-pointer font-semibold text-sm uppercase tracking-wider text-txtsecondary hover:text-txtmain">
    Final launch arguments
  </summary>
  {#if layers?.tokens?.length}
    <div class="mt-2 max-h-56 overflow-auto rounded border border-card-border bg-background p-3 text-xs font-mono leading-5 whitespace-pre-wrap break-all">
      {#each layers.tokens as t, i (i)}{#if t.section}<span class="block mt-2 text-txtsecondary"># {t.section}</span>{/if}<span
          class={t.suppressed
            ? "text-txtsecondary/50 line-through"
            : t.source === "custom"
              ? "text-success font-semibold"
              : t.source === "runconfig"
                ? "text-txtsecondary"
                : "text-txtmain"}
        >{t.text}</span>{#if i < layers.tokens.length - 1}{' '}{/if}{/each}
    </div>
    <p class="text-xs text-txtsecondary mt-1">
      {#if strata}
        {customCount ? "Green: your flags, on the serve line." : "No custom flags."} Grey: the run config's own engine flags; the rest is set by QM from the knobs above. The reserve shown is the floor: the spawn raises it to whatever is free beyond the budget.
      {:else if layers.ownedKnobs?.length}
        {layers.ownedKnobs.length} setting{layers.ownedKnobs.length === 1 ? "" : "s"} replaced by custom flags{#if suppressed}, {suppressed}
          generated token{suppressed === 1 ? "" : "s"} dropped{/if}.
      {:else}
        No custom flags; the generated command runs as-is.
      {/if}
    </p>
  {:else}
    <p class="text-xs font-mono break-all mt-2 text-txtsecondary">{fallback || "rendering…"}</p>
  {/if}
</details>
