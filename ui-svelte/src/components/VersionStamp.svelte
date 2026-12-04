<script lang="ts">
  import { tip } from "../lib/tooltip";
  import { versionInfo } from "../stores/api";

  // The running build, as a dim monospaced stamp with commit and build date on
  // hover. One component because it appears in three places (the native title
  // bar, the browser status rail, the Help header), and the version is the
  // first thing a bug report needs: it should read the same everywhere.
  let { class: cls = "" }: { class?: string } = $props();

  // The version only becomes known once the event stream connects, and the
  // store's placeholder until then is the literal string "unknown" -- which is
  // worse than nothing next to a name, so render nothing instead of it.
  const version = $derived($versionInfo.version === "unknown" ? "" : $versionInfo.version);
</script>

{#if version}
  <span
    class="shrink-0 font-mono text-micro tabular-nums text-txtsecondary/60 {cls}"
    use:tip={`Version: ${version}
Commit: ${$versionInfo.commit?.substring(0, 7) ?? "unknown"}
Build date: ${$versionInfo.build_date ?? "unknown"}`}
  >
    {version}
  </span>
{/if}
