<script lang="ts">
  // A light running round a small ring of dots: something is still being written.
  import { onMount } from "svelte";
  import { ledCanvas } from "../lib/ledCanvas";
  import { sceneColor } from "../lib/ledScenes";
  import { isDarkMode } from "../stores/theme";
  let { class: cls = "h-[18px] w-[18px]" }: { class?: string } = $props();
  // The ring, clockwise from the top left of a 4x4 grid.
  const RING = [[0, 0], [1, 0], [2, 0], [3, 0], [3, 1], [3, 2], [3, 3], [2, 3], [1, 3], [0, 3], [0, 2], [0, 1]];
  let canvas: HTMLCanvasElement;
  let t = 0;
  onMount(() =>
    ledCanvas(canvas, {
      hz: () => 30,
      draw: (ctx, w, h, dt, still) => {
        if (!still) t += dt * 14;
        const pitch = Math.min(w, h) / 4;
        ctx.clearRect(0, 0, w, h);
        RING.forEach(([c, r], i) => {
          const behind = (((t - i) % RING.length) + RING.length) % RING.length;
          const v = Math.max(0.12, 1 - behind / 7);
          ctx.fillStyle = sceneColor(v, $isDarkMode);
          ctx.beginPath();
          ctx.arc((c + 0.5) * pitch, (r + 0.5) * pitch, pitch * (0.24 + 0.16 * v), 0, 7);
          ctx.fill();
        });
      },
    }),
  );
</script>

<canvas bind:this={canvas} class="block {cls}" aria-hidden="true"></canvas>
