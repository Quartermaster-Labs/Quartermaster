<script lang="ts">
  // Names and values, two columns.
  import { tip } from "../lib/tooltip";
  let { rows, class: cls = "" }: { rows: readonly (readonly [string, string])[]; class?: string } = $props();
</script>

<dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-3 text-sm {cls}">
  {#each rows as [k, v] (k)}
    <dt class="text-txtsecondary">{k}</dt>
    <dd class="truncate text-right" use:tip={v}>{v}</dd>
  {/each}
</dl>
