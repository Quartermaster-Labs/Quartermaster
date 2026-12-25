<script lang="ts">
  // One model as a tall row: what it is, how much it takes, one action.
  import type { Snippet } from "svelte";
  import { link } from "svelte-spa-router";
  import type { Model } from "../lib/types";
  import { CATEGORY_ICON } from "../lib/categoryIcon";
  import { modelCategory } from "../lib/modelUtils";
  import { modelTitle } from "../lib/modelName";
  import { modelPath } from "../lib/nav";
  import { showIdorName } from "../stores/modelPrefs";
  import { tip } from "../lib/tooltip";
  let { model, note = "", children, lit = false }: { model: Model; note?: string; lit?: boolean; children?: Snippet } = $props();
  const Icon = $derived(CATEGORY_ICON[modelCategory(model)]);
  const name = $derived($showIdorName === "id" ? model.id : modelTitle(model));
</script>

<div class="flex min-h-[3.875rem] items-center gap-3.5">
  <a href={modelPath(model.id)} use:link class="group flex min-w-0 flex-[0_1_15rem] items-center gap-3.5" use:tip={model.id}>
    <span class="grid h-10 w-10 shrink-0 place-items-center rounded-lg bg-surface {lit ? 'text-primary' : 'text-txtsecondary'}"><Icon size={18} /></span>
    <span class="min-w-0 leading-[1.1875rem]">
      <span class="block truncate font-medium group-hover:underline">{name}</span>
      <span class="block truncate text-label text-txtsecondary">{note}</span>
    </span>
  </a>
  {@render children?.()}
</div>
