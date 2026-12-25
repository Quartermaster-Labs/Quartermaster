<script lang="ts">
  // Names and values, one row each. A value too long to sit beside its name takes the line under
  // it: cut off, it would be the one thing here nobody can read, and squeezed, a tall column.
  let { rows, class: cls = "" }: { rows: readonly (readonly [string, string])[]; class?: string } = $props();
</script>

<dl class="flex flex-col gap-3 text-sm {cls}">
  {#each rows as [k, v] (k)}
    <div class="flex flex-wrap justify-between gap-x-4">
      <dt class="text-txtsecondary">{k}</dt>
      <dd class="ml-auto min-w-0 text-right [overflow-wrap:anywhere]">{v}</dd>
    </div>
  {/each}
</dl>
