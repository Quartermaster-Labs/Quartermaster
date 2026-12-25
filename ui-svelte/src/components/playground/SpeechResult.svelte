<script lang="ts">
  // Something the chat read aloud.
  import { Download, UserRound } from "lucide-svelte";
  import type { CreatedFile } from "../../lib/types";
  import { voiceName } from "../../lib/makeTools";
  import { chatTtsRateStore, chatTtsVolumeStore } from "../../stores/playground";
  import AudioPlayer from "./AudioPlayer.svelte";
  let { file, autoplay = false }: { file: CreatedFile; autoplay?: boolean } = $props();
</script>

<div class="not-prose w-full max-w-[36rem]">
  <AudioPlayer src={file.url} volume={$chatTtsVolumeStore} rate={$chatTtsRateStore} wide {autoplay} />
  <div class="-ml-3 mt-1.5 flex flex-wrap items-center">
    <a class="btn btn--quiet btn--sm gap-1.5" href={file.url} download={file.name}><Download size={15} />Save</a>
    <span class="flex items-center gap-1.5 px-2 text-label text-txtsecondary"><UserRound size={15} />{voiceName(file.voice)}</span>
  </div>
</div>
