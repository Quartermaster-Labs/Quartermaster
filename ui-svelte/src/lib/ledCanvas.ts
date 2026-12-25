// The host every LED drawing shares: a canvas sharp at any interface scale, one
// frame loop at a fixed step rate, asleep while hidden.
import { get } from "svelte/store";
import { pixelRatio } from "../stores/pixelRatio";
import { cssZoom } from "./uiZoom";

export interface LedHost {
  /** Steps per second. Divisors of 60, so the cadence stays even. */
  hz: () => number;
  /** The canvas got a new size, CSS px. */
  size?: (w: number, h: number) => void;
  /** One step. `still` = the user asked for reduced motion. */
  draw: (ctx: CanvasRenderingContext2D, w: number, h: number, dt: number, still: boolean) => void;
}

const REDUCED_HZ = 6;

export function ledCanvas(canvas: HTMLCanvasElement, host: LedHost): () => void {
  let w = 0;
  let h = 0;
  let acc = 1;
  const resize = () => {
    w = canvas.clientWidth;
    h = canvas.clientHeight;
    // The backing store covers the interface zoom as well as the display ratio,
    // or the dots are a blurry upscale at any size above 100%.
    const ratio = get(pixelRatio) * cssZoom(canvas);
    canvas.width = Math.max(1, Math.round(w * ratio));
    canvas.height = Math.max(1, Math.round(h * ratio));
    canvas.getContext("2d")?.setTransform(ratio, 0, 0, ratio, 0, 0);
    host.size?.(w, h);
    acc = 1; // a new size is an empty canvas: draw at the next frame
  };
  const unsub = pixelRatio.subscribe(resize);
  const ro = new ResizeObserver(resize);
  ro.observe(canvas);
  const reduce = window.matchMedia("(prefers-reduced-motion: reduce)");

  let raf = 0;
  let last = performance.now();
  const frame = (now: number) => {
    raf = requestAnimationFrame(frame);
    const dt = Math.min(0.25, (now - last) / 1000);
    last = now;
    if (!w || !h || !canvas.offsetParent) return;
    const period = 1 / (reduce.matches ? Math.min(REDUCED_HZ, host.hz()) : host.hz());
    acc += dt;
    // Epsilon: frame timestamps jitter, and a step missed by 0.1 ms waits a whole frame.
    if (acc < period - 0.002) return;
    // Keep the remainder, never bank more than one step: after a stall the
    // drawing resumes instead of racing through the backlog.
    acc = Math.min(Math.max(0, acc - period), period);
    const ctx = canvas.getContext("2d");
    if (ctx) host.draw(ctx, w, h, period, reduce.matches);
  };
  raf = requestAnimationFrame(frame);
  return () => {
    cancelAnimationFrame(raf);
    ro.disconnect();
    unsub();
  };
}

export interface LedGrid {
  cols: number;
  rows: number;
  /** Centre of cell (0, 0). */
  ox: number;
  oy: number;
  pitch: number;
}

/** The dot grid that fits w x h, centred, `inset` px clear of every edge. */
export function ledGrid(w: number, h: number, pitch: number, inset = 3): LedGrid {
  const cols = Math.max(1, Math.floor((w - 2 * inset) / pitch) + 1);
  const rows = Math.max(1, Math.floor((h - 2 * inset) / pitch) + 1);
  return { cols, rows, pitch, ox: (w - (cols - 1) * pitch) / 2, oy: (h - (rows - 1) * pitch) / 2 };
}

/** Dots of one colour, as one path. */
export function drawDots(ctx: CanvasRenderingContext2D, g: Pick<LedGrid, "ox" | "oy" | "pitch">, cells: readonly (readonly [number, number])[], r: number, color: string): void {
  if (!cells.length) return;
  ctx.fillStyle = color;
  ctx.beginPath();
  for (const [c, row] of cells) {
    const x = g.ox + c * g.pitch;
    const y = g.oy + row * g.pitch;
    ctx.moveTo(x + r, y);
    ctx.arc(x, y, r, 0, Math.PI * 2);
  }
  ctx.fill();
}

/** Colours of the LED drawings that are not fire. */
export const LED = {
  dark: { hot: "#ff6a2b", warm: "#a34a22", low: "#8f4322", flash: "#ffd27a", text: "#f3f1ee", off: "#4b4a4e" },
  light: { hot: "#dc500b", warm: "#d59a75", low: "#dba37d", flash: "#ba2b0a", text: "#1f1e1c", off: "#cfcac3" },
};
