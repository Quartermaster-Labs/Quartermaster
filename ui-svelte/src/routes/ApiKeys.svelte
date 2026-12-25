<script lang="ts">
  import { tip } from "../lib/tooltip";
  import { onMount } from "svelte";
  import { Eye, EyeOff, Copy, Trash2, Check, X, SlidersHorizontal, HelpCircle } from "lucide-svelte";

  import PageTop from "../components/PageTop.svelte";
  import MultiCombobox, { type ComboOption } from "../components/MultiCombobox.svelte";

  import { models, listApiKeys, upsertApiKey, deleteApiKey } from "../stores/api";
  import { refreshInferenceKey } from "../lib/inferenceAuth";
  import { modelCategory, MODEL_CATEGORIES } from "../lib/modelUtils";
  import type { ApiKey } from "../lib/types";
  import { askConfirm } from "../lib/confirm";

  // Read once, then it is a paragraph you scroll past forever - so it lives
  // behind the ? in the toolbar rather than on top of the list. tooltip.ts
  // renders with white-space:pre-line, so the blank lines survive.
  const HELP = [
    "Apps reach your models over the OpenAI-compatible API.",
    "An unscoped key can call everything; a scoped one only sees the models you pick.",
    "The dashboard and Playground never need one.",
  ].join("\n\n");

  let keys = $state<ApiKey[]>([]);
  // The auto-managed Playground key is hidden from the list; it exists only so
  // the in-browser Playground can reach every model when user keys are scoped.
  const visibleKeys = $derived(keys.filter((k) => !k.builtin));
  let loadErr = $state<string | null>(null);
  let available = $state(false); // false => server not running with -generate

  // New-key form state.
  let newName = $state("");
  let newScope = $state<Set<string>>(new Set());
  let creating = $state(false); // the new-key form is a row of the list, not a permanent box
  let saving = $state(false);
  let formErr = $state<string | null>(null);

  // Per-row UI state (keyed by key name).
  let revealed = $state<Set<string>>(new Set());
  let copied = $state<string | null>(null);
  let editingScope = $state<string | null>(null);
  let editScope = $state<Set<string>>(new Set());

  // Listable models tagged with their category, in MODEL_CATEGORIES order.
  // Unlisted vision twins ARE included: they're callable model ids a scoped key must be
  // able to reach, even though they're hidden from the operator model picker.
  const scopeOptions = $derived.by((): ComboOption[] => {
    const listed = ($models || []).filter((m) => !m.peerID && (!m.unlisted || m.capabilities?.vision));
    return MODEL_CATEGORIES.flatMap((c) =>
      listed
        .filter((m) => modelCategory(m) === c.id)
        .map((m) => m.id)
        .sort()
        .map((id) => ({ value: id, group: c.label })),
    );
  });

  async function load(): Promise<void> {
    try {
      keys = await listApiKeys();
      available = true;
      refreshInferenceKey(); // keep the Playground's auto-key in sync after edits
    } catch (e) {
      // 501 => server without -generate; show a friendly notice rather than an error.
      const msg = e instanceof Error ? e.message : String(e);
      if (msg.includes("501")) available = false;
      else loadErr = msg;
    }
  }

  onMount(load);

  function toggle(set: Set<string>, id: string): Set<string> {
    const next = new Set(set);
    next.has(id) ? next.delete(id) : next.add(id);
    return next;
  }

  async function create(): Promise<void> {
    formErr = null;
    if (!newName.trim()) {
      formErr = "Name is required.";
      return;
    }
    if (keys.some((k) => k.name.toLowerCase() === newName.trim().toLowerCase())) {
      formErr = "A key with that name already exists.";
      return;
    }
    saving = true;
    try {
      await upsertApiKey(newName.trim(), [...newScope]);
      newName = "";
      newScope = new Set();
      creating = false;
      await load();
    } catch (e) {
      formErr = e instanceof Error ? e.message : String(e);
    } finally {
      saving = false;
    }
  }

  async function saveScope(name: string): Promise<void> {
    saving = true;
    try {
      await upsertApiKey(name, [...editScope]);
      editingScope = null;
      await load();
    } catch (e) {
      loadErr = e instanceof Error ? e.message : String(e);
    } finally {
      saving = false;
    }
  }

  async function remove(name: string): Promise<void> {
    const ok = await askConfirm({
      title: `Delete API key "${name}"?`,
      body: "Apps using it will lose access.",
      confirmLabel: "Delete",
      danger: true,
    });
    if (!ok) return;
    try {
      await deleteApiKey(name);
      await load();
    } catch (e) {
      loadErr = e instanceof Error ? e.message : String(e);
    }
  }

  async function copy(secret: string): Promise<void> {
    await navigator.clipboard.writeText(secret);
    copied = secret;
    setTimeout(() => (copied = copied === secret ? null : copied), 1200);
  }

  function startEdit(k: ApiKey): void {
    editingScope = k.name;
    editScope = new Set(k.models || []);
  }

  function startCreate(): void {
    creating = true;
    formErr = null;
    newName = "";
    newScope = new Set();
  }

  function scopeLabel(k: ApiKey): string {
    const n = k.models?.length ?? 0;
    return n ? `${n} model${n > 1 ? "s" : ""}` : "Full access";
  }

  function mask(s: string): string {
    return s.length <= 8 ? "•".repeat(s.length) : s.slice(0, 3) + "•".repeat(s.length - 6) + s.slice(-3);
  }
</script>

<div class="flex h-full flex-col">
  <PageTop title="API keys" sub="A key lets another app use your models">
    <button type="button" class="icon-btn -ml-1 shrink-0" use:tip={HELP} aria-label="What API keys are for"><HelpCircle size={16} /></button>
    {#snippet actions()}
      {#if available}
        <button class="btn btn--primary" onclick={startCreate} disabled={creating}>New key</button>
      {/if}
    {/snippet}
  </PageTop>

  {#if !available}
    <p class="px-7 py-4 text-sm text-txtsecondary">
      API-key management requires the server to run with <code class="font-mono">-generate</code>.
    </p>
  {:else}
    {#if loadErr}
      <p class="mx-7 mb-2 shrink-0 rounded-lg bg-error/10 px-4 py-3 text-sm text-error">{loadErr}</p>
    {/if}

    <!-- One surface spanning the page: the create form and every key are rows on
         it, hairline-separated, rather than a stack of floating boxes. -->
    <div class="min-h-0 flex-1 overflow-auto pretty-scroll divide-y divide-card-border-inner border-t border-border px-7 snug:px-4">
      {#if creating}
        <div class="py-4">
          <div class="mb-3 flex items-center gap-2">
            <h6 class="mb-0">New key</h6>
            <button class="icon-btn ml-auto" onclick={() => (creating = false)} use:tip={"Cancel"} aria-label="Cancel"><X size={16} /></button>
          </div>

          <div class="flex flex-wrap items-end gap-3">
            <label class="flex min-w-0 flex-col gap-1">
              <span class="text-label text-txtsecondary">Name</span>
              <input
                class="h-9 w-64 rounded-xl bg-field px-3 text-sm focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                placeholder="For example, my-app"
                bind:value={newName}
                onkeydown={(e) => e.key === "Enter" && create()}
              />
            </label>
            <button class="btn btn--primary ml-auto" onclick={create} disabled={saving}>
              Create
            </button>
          </div>

          {@render picker(newScope, (next) => (newScope = next))}
          {#if formErr}<p class="mt-2 text-xs text-error">{formErr}</p>{/if}
        </div>
      {/if}

      {#if visibleKeys.length === 0}
        <div class="flex flex-col items-center justify-center gap-2 px-4 py-14 text-center">
          <p class="text-sm text-txtsecondary">No API keys yet.</p>
          {#if !creating}
            <button class="btn" onclick={startCreate}>Create one</button>
          {/if}
        </div>
      {:else}
        {#each visibleKeys as k (k.name)}
          {@const scoped = !!(k.models && k.models.length)}
          <div class="py-4">
            <!-- Identity line: what it is called, how far it reaches, and the
                 secret itself - the three things you open this page for. -->
            <div class="flex flex-wrap items-center gap-2">
              <span class="font-medium text-txtmain">{k.name}</span>
              <span class="text-sm text-txtsecondary">{scopeLabel(k)}</span>

              <div class="ml-auto flex min-w-0 items-center gap-1">
                <code class="min-w-0 max-w-[22rem] flex-1 truncate rounded-full bg-surface px-3 py-1.5 font-mono text-xs text-txtsecondary">
                  {revealed.has(k.name) ? k.key : mask(k.key)}
                </code>
                <button class="icon-btn" onclick={() => (revealed = toggle(revealed, k.name))} use:tip={revealed.has(k.name) ? "Hide" : "Show"} aria-label="Reveal key">
                  {#if revealed.has(k.name)}<EyeOff size={16} />{:else}<Eye size={16} />{/if}
                </button>
                <button class="icon-btn" onclick={() => copy(k.key)} use:tip={"Copy"} aria-label="Copy key">
                  {#if copied === k.key}<Check size={16} class="text-primary" />{:else}<Copy size={16} />{/if}
                </button>
                <button
                  class="icon-btn"
                  aria-pressed={editingScope === k.name}
                  onclick={() => (editingScope === k.name ? (editingScope = null) : startEdit(k))}
                  use:tip={"Edit scope"}
                  aria-label="Edit scope"
                ><SlidersHorizontal size={16} /></button>
                <button class="icon-btn hover:text-error" onclick={() => remove(k.name)} use:tip={"Delete key"} aria-label="Delete key"><Trash2 size={16} /></button>
              </div>
            </div>

            <!-- Scope: chips at rest, the picker in place when editing. -->
            {#if editingScope === k.name}
              {@render picker(editScope, (next) => (editScope = next))}
              <div class="mt-3 flex gap-2">
                <button class="btn btn--primary" onclick={() => saveScope(k.name)} disabled={saving}>Save scope</button>
                <button class="btn" onclick={() => (editingScope = null)}>Cancel</button>
              </div>
            {:else if scoped}
              <div class="mt-2 flex flex-wrap items-center gap-1.5">
                {#each k.models ?? [] as m (m)}
                  <span class="rounded-full bg-surface px-2.5 py-1 text-label text-txtsecondary">{m}</span>
                {/each}
              </div>
            {/if}
          </div>
        {/each}
      {/if}
    </div>
  {/if}
</div>

<!-- Scope field: search-and-tick dropdown. `sel` is the current Set; `set` swaps in a new one. -->
{#snippet picker(sel: Set<string>, set: (next: Set<string>) => void)}
  <div class="mt-3 max-w-3xl">
    <p class="mb-1 text-label text-txtsecondary">
      Allowed models <span class="normal-case">({sel.size === 0 ? "none selected = full access" : `${sel.size} selected`})</span>
    </p>
    <MultiCombobox
      selected={sel}
      options={scopeOptions}
      onchange={set}
      ariaLabel="Allowed models"
      placeholder={scopeOptions.length ? "Search models, or leave empty for full access" : "No models in the catalog yet"}
    />
  </div>
{/snippet}
