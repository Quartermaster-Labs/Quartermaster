<script lang="ts">
  // A picture being made: the fire burns down and leaves the settled dots of the
  // finished part behind it, so its height is the progress.
  import { onMount } from "svelte";
  import { FireField, renderFire, gridOrigin, paletteRamp, GLOW_REACH, DARK_PALETTE, LIGHT_PALETTE } from "../../lib/fireField";
  import { drawDots, ledCanvas } from "../../lib/ledCanvas";
  import { isDarkMode } from "../../stores/theme";
  import { aboutLeft } from "../../lib/makeTools";

  interface Props {
    width: number;
    height: number;
    done: number;
    total: number;
    /** Seconds, 0 = unknown. */
    left?: number;
    label?: string;
  }
  let { width, height, done, total, left = 0, label = "Painting" }: Props = $props();

  const PITCH = 7;
  // The glow needs room around the outer dots: let it hang over the edge, so the
  // dots themselves line up with the text.
  const REACH = PITCH * GLOW_REACH + 1;
  const SETTLED = { dark: ["#5b2a17", "#7d3a1d", "#a94c22"], light: ["#e3bfa4", "#dda27c", "#d68656"] };
  const box = $derived(width >= height ? { w: 400, r: width / height } : { w: Math.round((400 * width) / height), r: width / height });
  const share = $derived(total > 0 ? Math.min(1, done / total) : 0);

  let canvas: HTMLCanvasElement;
  const field = new FireField();
  let cols = 1;
  let rows = 1;
  let shade: Uint8Array = new Uint8Array(1);
  let shown = 0;
  let sparks = 0;

  onMount(() => {
    shown = share; // a reopened chat joins where the picture is
    return ledCanvas(canvas, {
      hz: () => 30,
      size: (w, h) => {
        const inset = 2 * REACH;
        cols = Math.max(1, Math.floor((w - inset) / PITCH) + 1);
        rows = Math.max(1, Math.floor((h - inset) / PITCH) + 1);
        shade = Uint8Array.from({ length: cols * rows }, () => Math.floor(Math.random() * 3));
      },
      draw: (ctx, w, h, dt, still) => {
        // One step can be a tenth of the picture: glide, do not jump.
        shown += (share - shown) * Math.min(1, dt * 1.5);
        const settled = Math.min(rows - 1, Math.round(rows * shown));
        const burning = rows - settled;
        if (field.cols !== cols || field.rows !== burning) field.resize(cols, burning);
        sparks += 24 * dt;
        field.step({ mode: "generating", progress: -1, tps: 40, tokens: Math.floor(sparks), fill: 1 }, dt, !still);
        const palette = $isDarkMode ? DARK_PALETTE : LIGHT_PALETTE;
        // The fire is drawn in the part it still has, on the grid of the whole.
        const oy = (h - (rows - 1) * PITCH) / 2;
        const fireH = (burning - 1) * PITCH + 2 * oy;
        ctx.clearRect(0, 0, w, h);
        ctx.save();
        ctx.beginPath();
        ctx.rect(0, 0, w, oy + (burning - 0.4) * PITCH);
        ctx.clip();
        renderFire(ctx, field, w, fireH, { pitch: PITCH, dot: PITCH * 0.19, palette, ramp: paletteRamp(palette) });
        ctx.restore();
        const g = { ox: gridOrigin(field, w, fireH, PITCH).ox, oy, pitch: PITCH };
        const cells: [number, number][][] = [[], [], []];
        for (let r = burning; r < rows; r++) for (let c = 0; c < cols; c++) cells[shade[r * cols + c]].push([c, r]);
        const colors = $isDarkMode ? SETTLED.dark : SETTLED.light;
        cells.forEach((cs, l) => drawDots(ctx, g, cs, 1.7 + l * 0.35, colors[l]));
      },
    });
  });
</script>

<div class="not-prose max-w-full" style="width: {box.w}px" role="status">
  <canvas bind:this={canvas} class="block max-w-none" style="aspect-ratio: {box.r}; width: calc(100% + {2 * REACH}px); margin: -{REACH}px" aria-hidden="true"></canvas>
  <div class="mt-2.5 flex items-baseline justify-between gap-4 text-[0.9375rem] tabular-nums">
    <span class="font-medium text-txtmain">{label}</span>
    <span class="text-txtsecondary">{share >= 1 ? "almost done" : aboutLeft(left)}</span>
  </div>
</div>
