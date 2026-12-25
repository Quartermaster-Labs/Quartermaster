<script lang="ts">
  // A picture the chat made, and what one does with it next.
  import { Download, Pencil, RefreshCw } from "lucide-svelte";
  import type { CreatedFile } from "../../lib/types";
  interface Props {
    file: CreatedFile;
    prompt: string;
    onOpen: (url: string) => void;
    /** Absent while something is running. */
    onChange?: () => void;
    onAgain?: () => void;
  }
  let { file, prompt, onOpen, onChange, onAgain }: Props = $props();
  const w = $derived(file.width || 1);
  const h = $derived(file.height || 1);
  const box = $derived(w >= h ? 400 : Math.round((400 * w) / h));
</script>

<figure class="not-prose m-0 max-w-full" style="width: {box}px">
  <button type="button" class="block w-full overflow-hidden rounded-[22px]" onclick={() => onOpen(file.url)} aria-label="Open the picture">
    <img src={file.url} alt={prompt} width={w} height={h} class="block h-auto w-full" />
  </button>
  <figcaption class="-ml-3 mt-1.5 flex flex-wrap items-center">
    <a class="btn btn--quiet btn--sm gap-1.5" href={file.url} download={file.name}><Download size={15} />Save</a>
    {#if onChange}
      <button type="button" class="btn btn--quiet btn--sm gap-1.5" onclick={onChange}><Pencil size={15} />Change</button>
    {/if}
    {#if onAgain}
      <button type="button" class="btn btn--quiet btn--sm gap-1.5" onclick={onAgain}><RefreshCw size={15} />Another one</button>
    {/if}
  </figcaption>
</figure>
