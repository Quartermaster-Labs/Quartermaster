<script lang="ts">
  // Launch environment for one model (or variant): NAME=VALUE per line, merged
  // over the backend row's env when the config is generated (the model wins on
  // a shared name). See internal/autogen/env.go for the layering.
  import { envTextIssues } from "../lib/envText";

  interface Props {
    /** The env text, stored verbatim. */
    env: string;
    /** Variant pane: the model's env, shown as the placeholder. An empty box
     *  inherits it; other lines are layered on top; "none" drops it. */
    inherited?: string;
    variant?: boolean;
  }
  let { env = $bindable(), inherited = "", variant = false }: Props = $props();

  const issues = $derived(envTextIssues(env));
  const count = $derived(
    env
      .split(/\r?\n/)
      .map((l) => l.trim())
      .filter((l) => l && !l.startsWith("#")).length,
  );
  const placeholder = $derived(
    variant
      ? inherited
        ? `inherited:\n${inherited}`
        : "empty = inherit this model's environment"
      : "e.g.\nGGML_CUDA_ZC=3\n# comments and blank lines are ignored",
  );
</script>

<details class="group">
  <summary class="cfg-fold">
    Environment variables {!variant && count ? `(${count})` : ""}
    {#if issues.length}
      <span class="rounded-full px-2 py-0.5 text-micro bg-error/10 text-error"
        >{issues.length === 1 ? "1 issue" : `${issues.length} issues`}</span
      >
    {/if}
  </summary>
  <p class="text-label text-txtsecondary mt-1">
    {#if variant}
      Empty = inherit the model's variables; lines here are added on top (same name wins);
      <code>none</code> = run this variant without the model's.
    {:else}
      One <code>NAME=VALUE</code> per line, set on the process at launch. Merged over the
      backend's variables (Settings, Backends); a name set here wins.
    {/if}
  </p>
  <textarea
    bind:value={env}
    spellcheck="false"
    rows="4"
    {placeholder}
    class="mt-2 w-full rounded-xl border bg-[var(--color-field)] {issues.length
      ? 'border-error'
      : 'border-transparent'} p-3 text-xs font-mono whitespace-pre-wrap break-all resize-y text-txtmain"
  ></textarea>
  {#if issues.length}
    <ul class="mt-1 space-y-1 text-xs text-error">
      {#each issues as issue}
        <li>{issue}</li>
      {/each}
    </ul>
  {/if}
</details>
