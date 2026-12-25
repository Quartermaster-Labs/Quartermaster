<script lang="ts">
  // One model's past as lit dots: low while it read, tall while it wrote (taller is
  // faster). A click finds the request that lit the spot.
  import { onMount } from "svelte";
  import { drawDots, ledCanvas, ledGrid, LED, type LedGrid } from "../lib/ledCanvas";
  import { nearest, type Cell, type Doing } from "../lib/timeline";
  import { isDarkMode } from "../stores/theme";

  interface Props {
    cells: readonly Cell[];
    pitch?: number;
    /** The request that is open: its dots stay, the others step back. */
    picked?: number;
    /** Working right now: the newest column flickers. */
    live?: boolean;
    cols?: number;
    onpick: (id: number) => void;
  }
  let { cells, pitch = 5, picked = -1, live = false, cols = $bindable(0), onpick }: Props = $props();

  let canvas: HTMLCanvasElement;
  let grid: LedGrid = { cols: 1, rows: 1, ox: 0, oy: 0, pitch: 5 };
  let flick = 0;
  const ink = $derived($isDarkMode ? LED.dark : LED.light);
  const colour = (d: Doing, dim: boolean): string => (dim ? ink.off : d === "failed" ? ink.flash : d === "read" ? ink.low : ink.hot);

  onMount(() =>
    ledCanvas(canvas, {
      hz: () => (live ? 12 : 4),
      size: (w, h) => {
        grid = ledGrid(w, h, pitch, 2);
        cols = grid.cols;
      },
      draw: (ctx, w, h, _dt, still) => {
        ctx.clearRect(0, 0, w, h);
        const by = new Map<string, [number, number][]>();
        const put = (c: string, x: number, y: number) => {
          const l = by.get(c);
          if (l) l.push([x, y]);
          else by.set(c, [[x, y]]);
        };
        cells.forEach((cell, x) => {
          if (!cell.doing || x >= grid.cols) return;
          const n = Math.max(1, Math.round(cell.level * grid.rows));
          const c = colour(cell.doing, picked >= 0 && cell.id !== picked);
          // The lit top edge carries the reading; what is under it steps back.
          for (let i = 0; i < n; i++) put(i < n - 1 && c === ink.hot ? ink.warm : c, x, grid.rows - 1 - i);
        });
        if (live) {
          if (!still) flick = Math.random();
          const n = Math.max(1, Math.round((0.35 + 0.65 * flick) * grid.rows));
          for (let i = 0; i < n; i++) put(ink.hot, grid.cols - 1, grid.rows - 1 - i);
        }
        for (const [c, dots] of by) drawDots(ctx, grid, dots, pitch * 0.33, c);
      },
    }),
  );

  function pick(e: MouseEvent): void {
    const r = canvas.getBoundingClientRect();
    const id = nearest(cells, Math.floor(((e.clientX - r.left) / r.width) * grid.cols));
    if (id >= 0) onpick(id);
  }
</script>

<!-- The list under it holds the same requests, for the keyboard. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<canvas bind:this={canvas} class="h-9 w-full cursor-pointer" aria-hidden="true" onclick={pick}></canvas>
