<script lang="ts">
  // One running model's own output, streamed. The Activity page has everyone's.
  import LogPanel from "./LogPanel.svelte";
  let { modelId, up }: { modelId: string; up: boolean } = $props();

  const LIMIT = 200_000;
  let text = $state("");
  let failed = $state(false);

  $effect(() => {
    const url = `/logs/stream/${modelId.split("/").map(encodeURIComponent).join("/")}`;
    text = "";
    failed = false;
    if (!up) return;
    const stop = new AbortController();
    void (async () => {
      try {
        const r = await fetch(url, { signal: stop.signal });
        if (!r.ok || !r.body) throw new Error(String(r.status));
        const reader = r.body.pipeThrough(new TextDecoderStream()).getReader();
        // One update per frame at most: a chatty backend prints thousands of lines a second.
        let buf = "";
        let queued = false;
        for (;;) {
          const { done, value } = await reader.read();
          if (done) break;
          buf = (buf + value).slice(-LIMIT);
          if (queued) continue;
          queued = true;
          requestAnimationFrame(() => {
            queued = false;
            text = (text + buf).slice(-LIMIT);
            buf = "";
          });
        }
      } catch {
        if (!stop.signal.aborted) failed = true;
      }
    })();
    return () => stop.abort();
  });
</script>

{#if !up || failed}
  <p class="px-7 py-6 text-sm text-txtsecondary">
    {up ? "This model's log could not be read." : "The log starts when the model is loaded."}
  </p>
{:else}
  <LogPanel id="model" title="Output" logData={text} />
{/if}
