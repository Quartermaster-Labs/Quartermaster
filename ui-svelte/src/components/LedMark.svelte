<script lang="ts">
  // The app's mark in dots. Once when it appears and then every half a minute, a
  // light runs over it. For an empty place: nothing loaded, a new chat.
  import { onMount } from "svelte";
  import mark from "../assets/mark.png";
  import { drawDots, ledCanvas, ledGrid, LED, type LedGrid } from "../lib/ledCanvas";
  import { isDarkMode } from "../stores/theme";

  let { pitch = 6, class: cls = "" }: { pitch?: number; class?: string } = $props();

  let canvas: HTMLCanvasElement;
  const img = new Image();
  let grid: LedGrid | null = null;
  let cells: [number, number][] = [];
  const EVERY = 30; // seconds from one light to the next
  const SPEED = 0.3; // of the mark per second
  const PAST = 1.3; // the light has left the far corner
  let t = 0;

  function sample(): void {
    cells = [];
    if (!grid || !img.naturalWidth) return;
    const n = Math.min(grid.rows, grid.cols);
    const K = 4; // samples per dot, each way
    const c = document.createElement("canvas");
    c.width = c.height = n * K;
    const x = c.getContext("2d", { willReadFrequently: true });
    if (!x) return;
    x.drawImage(img, 0, 0, n * K, n * K);
    const px = x.getImageData(0, 0, n * K, n * K).data;
    const c0 = Math.round((grid.cols - n) / 2);
    for (let r = 0; r < n; r++) {
      for (let q = 0; q < n; q++) {
        let a = 0;
        for (let i = 0; i < K * K; i++) a += px[((r * K + Math.floor(i / K)) * n * K + q * K + (i % K)) * 4 + 3];
        if (a / (K * K) > 118) cells.push([c0 + q, r]);
      }
    }
  }

  onMount(() => {
    img.onload = sample;
    img.src = mark;
    return ledCanvas(canvas, {
      hz: () => (t * SPEED > PAST ? 2 : 30), // nothing moves in between
      size: (w, h) => {
        grid = ledGrid(w, h, pitch);
        sample();
      },
      draw: (ctx, w, h, dt, still) => {
        ctx.clearRect(0, 0, w, h);
        if (!grid) return;
        if (!still) t = (t + dt) % EVERY;
        const n = Math.min(grid.rows, grid.cols);
        const c0 = Math.round((grid.cols - n) / 2);
        const layers: [number, number][][] = [[], [], []];
        for (const cell of cells) {
          const d = still ? 1 : Math.abs((cell[0] - c0 + cell[1]) / (2 * n) - (t * SPEED - 0.3));
          layers[d < 0.07 ? 2 : d < 0.16 ? 1 : 0].push(cell);
        }
        const ink = $isDarkMode ? LED.dark : LED.light;
        drawDots(ctx, grid, layers[0], pitch * 0.33, ink.warm);
        drawDots(ctx, grid, layers[1], pitch * 0.38, ink.hot);
        drawDots(ctx, grid, layers[2], pitch * 0.42, ink.flash);
      },
    });
  });
</script>

<canvas bind:this={canvas} class="block {cls}" aria-hidden="true"></canvas>
