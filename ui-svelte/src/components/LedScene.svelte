<script lang="ts">
  // The little films beside "Thinking". Decoration: the words next to it say
  // what is happening.
  import { onMount } from "svelte";
  import { ledCanvas } from "../lib/ledCanvas";
  import { SCENE_COLS, SCENE_ROWS, sceneColor, ScenePlayer } from "../lib/ledScenes";
  import { isDarkMode } from "../stores/theme";

  let { class: cls = "h-[42px] w-[66px]" }: { class?: string } = $props();
  let canvas: HTMLCanvasElement;

  onMount(() => {
    const player = new ScenePlayer();
    player.step(1);
    return ledCanvas(canvas, {
      hz: () => 30,
      draw: (ctx, w, h, dt, still) => {
        if (!still) player.step(dt);
        const pitch = Math.min(w / SCENE_COLS, h / SCENE_ROWS);
        const ox = (w - (SCENE_COLS - 1) * pitch) / 2;
        const oy = (h - (SCENE_ROWS - 1) * pitch) / 2;
        ctx.clearRect(0, 0, w, h);
        for (let i = 0; i < SCENE_COLS * SCENE_ROWS; i++) {
          const v = player.light(i);
          if (v < 0.05) continue;
          ctx.fillStyle = sceneColor(v, $isDarkMode);
          ctx.beginPath();
          ctx.arc(ox + (i % SCENE_COLS) * pitch, oy + Math.floor(i / SCENE_COLS) * pitch, pitch * (0.26 + 0.17 * Math.sqrt(v)), 0, 7);
          ctx.fill();
        }
      },
    });
  });
</script>

<canvas bind:this={canvas} class="block shrink-0 {cls}" aria-hidden="true"></canvas>
