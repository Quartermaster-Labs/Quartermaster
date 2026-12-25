<script lang="ts">
  // Names and values, two columns. A long value takes a second line: cut off, it
  // would be the one thing here nobody can read.
  let { rows, class: cls = "" }: { rows: readonly (readonly [string, string])[]; class?: string } = $props();
</script>

<dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-3 text-sm {cls}">
  {#each rows as [k, v] (k)}
    <dt class="text-txtsecondary">{k}</dt>
    <dd class="text-right [overflow-wrap:anywhere] {/\s/.test(v) ? '' : 'break-all'}">{v}</dd>
  {/each}
</dl>
