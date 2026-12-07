<script lang="ts">
  // Canvas host for lib/fireField.ts. Owns sizing, the frame loop and the theme;
  // the simulation itself is pure and lives in the .ts.
  import { onMount } from "svelte";
  import { FireField, renderFire, gridOrigin, glyphCells, GLYPH_ROWS, paletteRamp, GLOW_REACH, DARK_PALETTE, LIGHT_PALETTE, type FireMode } from "../lib/fireField";
  import { pixelRatio } from "../stores/pixelRatio";
  import { isDarkMode } from "../stores/theme";
  import { cssZoom } from "../lib/uiZoom";

  interface Props {
    mode: FireMode;
    progress?: number;
    tps?: number;
    tokens?: number;
    /** Corner caption, drawn ON the grid: the slot number, then its reading
     *  as a value and a unit ("48" "t/s"). */
    slot?: string;
    value?: string;
    unit?: string;
    /** Draw the value in the main text colour (the lane is working). */
    readingLit?: boolean;
    class?: string;
  }
  let { mode, progress = -1, tps = 0, tokens = 0, slot = "", value = "", unit = "", readingLit = false, class: cls = "" }: Props = $props();

  const PITCH = 6; // CSS px between dot centres
  const DOT = 1.15; // CSS px, unlit dot radius
  // Slot-digit dots: most of a cell, so a 3x5 digit reads as strokes, not as
  // scattered dots (at 1.4x DOT a 2 or a 3 was noise).
  const GLYPH_DOT = 2.2;
  const PREFILL_ALPHA = 0.5; // slot digit strength while reading the prompt
  // Steps per second. The field is a propagation, so its speed IS the step rate:
  // brisk while working, a slow smoulder at idle (and a cheaper one). Divisors
  // of 60/120 Hz, so a step lands on a fixed frame count and the cadence is even.
  const ACTIVE_HZ = 30;
  const IDLE_HZ = 15;

  let canvas: HTMLCanvasElement;
  const field = new FireField();
  let w = 0;
  let h = 0;

  // Caption style comes from the canvas's own classes (font-mono text-micro
  // text-txtsecondary), so theme and type scale stay CSS's business.
  let capFont = "";
  let capPx = 11;
  let capDim = "";
  let capLit = "";
  function readCaptionStyle(): void {
    if (!canvas) return;
    const cs = getComputedStyle(canvas);
    capFont = `${cs.fontSize} ${cs.fontFamily}`;
    capPx = parseFloat(cs.fontSize) || 11;
    capDim = cs.color;
    capLit = cs.getPropertyValue("--color-txtmain").trim() || cs.color;
  }

  // The caption snaps to the dot grid and the cells under it (plus a one-gap
  // margin) are not drawn, so no dot or spark shows through it.
  //  - The slot number is a 3x5 dot-matrix glyph lit in the grid's own cells,
  //    in the text colour so it never reads as fire.
  //  - The reading starts on the dot column after a blank one, top-aligned to
  //    the glyph over the dot rows its height needs: a bright value and a small
  //    dim unit. The unit goes first when the lane is too narrow (two-digit
  //    slots at 6 lanes per row). Only those rows are dark under the text, so
  //    the grid fills back in below it, beside the rest of the digit.
  //  - A fire too short for a glyph beside room to burn gets the number as
  //    text instead, centred over the dot rows its height needs.
  // Returns the plan; paints nothing (renderFire needs the hole first).
  const UNIT_SCALE = 0.82;
  function captionLayout(ctx: CanvasRenderingContext2D) {
    if (!slot) return null;
    const { ox, oy } = gridOrigin(field, w, h, PITCH);
    const x0 = ox - DOT; // left edge of column 0's dots
    const useGlyph = field.rows >= GLYPH_ROWS + 5;
    const glyph = useGlyph ? glyphCells(slot) : null;
    ctx.font = capFont;
    const slotCols = glyph ? glyph.cols : Math.ceil(ctx.measureText(slot).width / PITCH);
    const textRows = Math.max(1, Math.ceil(capPx / PITCH));
    const readX = x0 + (slotCols + 1) * PITCH;
    const vw = value ? ctx.measureText(value).width : 0;
    ctx.font = unitFont();
    const uw = unit ? ctx.measureText(unit).width : 0;
    const right = w - DOT; // keep the text inside the canvas
    const showUnit = !!unit && readX + vw + 2 + uw <= right;
    const end = value ? readX + vw + (showUnit ? 2 + uw : 0) : x0 + slotCols * PITCH;
    const textCols = Math.ceil((end - x0 + 3) / PITCH);
    return {
      x0,
      ox,
      oy,
      glyph,
      // Text: centred over the top textRows dot rows, level with the glyph's top.
      baseline: oy + ((textRows - 1) * PITCH) / 2 + capPx * 0.36,
      readX,
      unitX: readX + vw + 2,
      showUnit,
      // The digit's block (plus its blank column) and the text's shorter one.
      holes: glyph ? [{ cols: slotCols + 1, rows: GLYPH_ROWS }, { cols: textCols, rows: textRows }] : [{ cols: textCols, rows: textRows }],
    };
  }
  function unitFont(): string {
    return capFont.replace(/^[\d.]+px/, `${(capPx * UNIT_SCALE).toFixed(1)}px`);
  }

  const palette = $derived($isDarkMode ? DARK_PALETTE : LIGHT_PALETTE);
  const ramp = $derived(paletteRamp(palette));

  // The backing store covers the interface zoom as well as the display ratio,
  // same rule as PerformanceChart - otherwise the dots are a blurry upscale at
  // any interface size above 100%.
  function resize(): void {
    if (!canvas) return;
    w = canvas.clientWidth;
    h = canvas.clientHeight;
    readCaptionStyle();
    const ratio = $pixelRatio * cssZoom(canvas);
    canvas.width = Math.max(1, Math.round(w * ratio));
    canvas.height = Math.max(1, Math.round(h * ratio));
    canvas.getContext("2d")?.setTransform(ratio, 0, 0, ratio, 0, 0);
    // Inset the grid by the halo reach (+1px of antialiasing): a halo on an
    // outer dot that overhangs the canvas is clipped to a hard straight edge.
    const inset = 2 * (PITCH * GLOW_REACH + 1);
    field.resize(Math.max(1, Math.floor((w - inset) / PITCH) + 1), Math.max(1, Math.floor((h - inset) / PITCH) + 1));
  }

  $effect(() => {
    void $pixelRatio;
    resize();
  });

  $effect(() => {
    void $isDarkMode;
    readCaptionStyle();
  });

  onMount(() => {
    const ro = new ResizeObserver(resize);
    ro.observe(canvas);
    const reduce = window.matchMedia("(prefers-reduced-motion: reduce)");

    let raf = 0;
    let last = performance.now();
    let acc = 0;
    const frame = (now: number) => {
      raf = requestAnimationFrame(frame);
      const dt = Math.min(0.25, (now - last) / 1000);
      last = now;
      // Hidden (display:none behind an app-window tab, or a collapsed layout):
      // nothing to paint, and no reason to burn the steps either.
      if (!w || !h || !canvas.offsetParent) return;
      const hz = reduce.matches ? 6 : mode === "idle" ? IDLE_HZ : ACTIVE_HZ;
      const period = 1 / hz;
      acc += dt;
      // A small epsilon: rAF timestamps jitter by a fraction of a ms, and a
      // step missed by 0.1 ms waits a whole extra frame.
      if (acc < period - 0.002) return;
      // Keep the remainder (resetting to 0 stretched every step to the next
      // frame boundary), but never bank more than one step: after a stall the
      // fire resumes rather than racing through the backlog.
      acc = Math.min(Math.max(0, acc - period), period);
      field.step({ mode, progress, tps, tokens }, period, !reduce.matches);
      const ctx = canvas.getContext("2d");
      if (!ctx) return;
      const cap = captionLayout(ctx);
      renderFire(ctx, field, w, h, { pitch: PITCH, dot: DOT, palette, ramp, idleBand: mode === "idle" && !reduce.matches, holes: cap?.holes });
      if (!cap) return;
      // The slot digit is colour-coded by what the lane is doing: the fire's
      // orange while decoding, the same at half strength while reading the
      // prompt, the text grey when idle or loading.
      ctx.fillStyle = mode === "generating" || mode === "prefill" ? palette.accent : capDim;
      ctx.globalAlpha = mode === "prefill" ? PREFILL_ALPHA : 1;
      if (cap.glyph) {
        for (const [c, r] of cap.glyph.cells) {
          ctx.beginPath();
          ctx.arc(cap.ox + c * PITCH, cap.oy + r * PITCH, GLYPH_DOT, 0, Math.PI * 2);
          ctx.fill();
        }
      }
      ctx.textBaseline = "alphabetic";
      ctx.textAlign = "left";
      ctx.font = capFont;
      if (!cap.glyph) ctx.fillText(slot, cap.x0, cap.baseline);
      ctx.globalAlpha = 1;
      if (value) {
        ctx.fillStyle = readingLit ? capLit : capDim;
        ctx.fillText(value, cap.readX, cap.baseline);
        if (cap.showUnit) {
          ctx.font = unitFont();
          ctx.fillStyle = capDim;
          ctx.fillText(unit, cap.unitX, cap.baseline);
        }
      }
    };
    raf = requestAnimationFrame(frame);
    return () => {
      cancelAnimationFrame(raf);
      ro.disconnect();
    };
  });
</script>

<canvas bind:this={canvas} class="block w-full font-mono text-micro text-txtsecondary {cls}" aria-hidden="true"></canvas>
