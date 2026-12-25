<script lang="ts">
  // The inference fire on a canvas (lib/fireField.ts is the simulation). Three
  // sizes of the same thing: the model page's large one, a lane per parallel
  // request, and the strip beside a model's name in the side menu.
  import { onMount } from "svelte";
  import { FireField, renderFire, gridOrigin, glyphCells, bigCells, GLYPH_ROWS, BIG_ROWS, paletteRamp, GLOW_REACH, DARK_PALETTE, LIGHT_PALETTE, type FireMode } from "../lib/fireField";
  import { drawDots, ledCanvas, LED } from "../lib/ledCanvas";
  import { isDarkMode } from "../stores/theme";

  interface Props {
    mode: FireMode;
    progress?: number;
    tps?: number;
    tokens?: number;
    /** px between dot centres. */
    pitch?: number;
    /** Share of the width that burns: this model's part of the card. */
    fill?: number;
    /** A whole number in large dots, top left, with its unit beside it. */
    big?: string;
    bigUnit?: string;
    /** What to show while idle: 0..1 per column of time, oldest first. */
    history?: readonly number[];
    historyLabel?: string;
    /** Small corner caption: the slot number, then its reading ("48" "t/s"). */
    slot?: string;
    value?: string;
    unit?: string;
    readingLit?: boolean;
    class?: string;
  }
  let {
    mode, progress = -1, tps = 0, tokens = 0, pitch = 6, fill = 1, big = "", bigUnit = "",
    history, historyLabel = "", slot = "", value = "", unit = "", readingLit = false, class: cls = "",
  }: Props = $props();

  // Most of a cell, so a 3x5 digit reads as strokes and not as scattered dots.
  const GLYPH_DOT = $derived(pitch * 0.37);
  const PREFILL_ALPHA = 0.5; // slot digit strength while reading the prompt
  const ACTIVE_HZ = 30;
  const IDLE_HZ = 15;
  // A picture or a song reports no tokens; its fire still throws sparks.
  const QUIET_TPS = 24;
  let quiet = 0;

  let canvas: HTMLCanvasElement;
  const field = new FireField();
  const dot = $derived(pitch * 0.19);
  const palette = $derived($isDarkMode ? DARK_PALETTE : LIGHT_PALETTE);
  const ramp = $derived(paletteRamp(palette));
  const ink = $derived($isDarkMode ? LED.dark : LED.light);

  // Caption style comes from the canvas's own classes, so theme and type scale
  // stay CSS's business.
  let capFont = "";
  let capPx = 12;
  let capDim = "";
  let capLit = "";
  function readCaptionStyle(): void {
    if (!canvas) return;
    const cs = getComputedStyle(canvas);
    capFont = `${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
    capPx = parseFloat(cs.fontSize) || 12;
    capDim = cs.color;
    capLit = cs.getPropertyValue("--color-txtmain").trim() || cs.color;
  }
  $effect(() => {
    void $isDarkMode;
    // data-theme is set by an effect of its own; read the style after it.
    const id = requestAnimationFrame(readCaptionStyle);
    return () => cancelAnimationFrame(id);
  });

  // The caption snaps to the dot grid and the cells under it are not drawn, so no
  // dot or spark shows through. The slot number is a dot glyph; its reading starts
  // on the column after a blank one, and the unit goes first when the lane is narrow.
  // A fire too short for a glyph gets the number as text.
  const UNIT_SCALE = 0.85;
  function captionLayout(ctx: CanvasRenderingContext2D, w: number, h: number) {
    if (!slot) return null;
    const { ox, oy } = gridOrigin(field, w, h, pitch);
    const x0 = ox - dot;
    const glyph = field.rows >= GLYPH_ROWS + 5 ? glyphCells(slot) : null;
    ctx.font = capFont;
    const slotCols = glyph ? glyph.cols : Math.ceil(ctx.measureText(slot).width / pitch);
    const textRows = Math.max(1, Math.ceil(capPx / pitch));
    const readX = x0 + (slotCols + 1) * pitch;
    const vw = value ? ctx.measureText(value).width : 0;
    ctx.font = unitFont();
    const uw = unit ? ctx.measureText(unit).width : 0;
    const showUnit = !!unit && readX + vw + 2 + uw <= w - dot;
    const end = value ? readX + vw + (showUnit ? 2 + uw : 0) : x0 + slotCols * pitch;
    const textCols = Math.ceil((end - x0 + 3) / pitch);
    return {
      x0, ox, oy, glyph, readX, showUnit,
      baseline: oy + ((textRows - 1) * pitch) / 2 + capPx * 0.36,
      unitX: readX + vw + 2,
      holes: glyph ? [{ cols: slotCols + 1, rows: GLYPH_ROWS }, { cols: textCols, rows: textRows }] : [{ cols: textCols, rows: textRows }],
    };
  }
  function unitFont(): string {
    return capFont.replace(/[\d.]+px/, `${(capPx * UNIT_SCALE).toFixed(1)}px`);
  }

  /** Idle with a past: how busy it was, as columns. Never a blank panel. */
  function drawHistory(ctx: CanvasRenderingContext2D, w: number, h: number, hist: readonly number[]): void {
    ctx.clearRect(0, 0, w, h);
    const g = { ...gridOrigin(field, w, h, pitch), pitch };
    const { cols, rows } = field;
    const body: [number, number][] = [];
    const top: [number, number][] = [];
    const room = rows - (historyLabel ? 3 : 1);
    for (let c = 0; c < cols; c++) {
      const v = hist[Math.min(hist.length - 1, Math.floor((c / cols) * hist.length))] ?? 0;
      const n = Math.max(1, Math.round(v * room));
      for (let i = 0; i < n; i++) (v > 0 && i === n - 1 ? top : body).push([c, rows - 1 - i]);
    }
    drawDots(ctx, g, body, pitch * 0.24, ink.low);
    drawDots(ctx, g, top, pitch * 0.31, ink.hot);
    if (historyLabel) {
      ctx.font = capFont;
      ctx.fillStyle = capDim;
      ctx.textAlign = "left";
      ctx.textBaseline = "alphabetic";
      ctx.fillText(historyLabel, g.ox - dot, capPx);
    }
  }

  function draw(ctx: CanvasRenderingContext2D, w: number, h: number, dt: number, still: boolean): void {
    quiet = mode === "generating" && tokens === 0 ? quiet + QUIET_TPS * dt : 0;
    field.step({ mode, progress, tps: tps || (quiet ? 40 : 0), tokens: tokens || Math.floor(quiet), fill }, dt, !still);
    if (mode === "idle" && history?.length) return drawHistory(ctx, w, h, history);

    const cap = captionLayout(ctx, w, h);
    const bigN = big && field.rows >= BIG_ROWS + 4 ? bigCells(big) : null;
    const showBig = bigN && field.cols >= bigN.cols + 12 ? bigN : null;
    const holes = showBig ? [{ cols: showBig.cols + 3, rows: BIG_ROWS + 2 }, { cols: showBig.cols + 13, rows: 3 }] : cap?.holes;
    renderFire(ctx, field, w, h, { pitch, dot, palette, ramp, holes });

    ctx.textBaseline = "alphabetic";
    ctx.textAlign = "left";
    if (showBig) {
      const g = { ...gridOrigin(field, w, h, pitch), pitch };
      drawDots(ctx, g, showBig.cells.map(([c, r]) => [c + 1, r + 1] as const), pitch * 0.39, ink.text);
      ctx.font = capFont;
      ctx.fillStyle = capDim;
      ctx.fillText(bigUnit, g.ox + (showBig.cols + 2.2) * pitch, g.oy + pitch + capPx * 0.7);
      return;
    }
    if (!cap) return;
    // The slot digit is colour-coded by what the lane is doing.
    ctx.fillStyle = mode === "generating" || mode === "prefill" ? palette.accent : capDim;
    ctx.globalAlpha = mode === "prefill" ? PREFILL_ALPHA : 1;
    if (cap.glyph) drawDots(ctx, { ox: cap.ox, oy: cap.oy, pitch }, cap.glyph.cells, GLYPH_DOT, ctx.fillStyle as string);
    ctx.font = capFont;
    if (!cap.glyph) ctx.fillText(slot, cap.x0, cap.baseline);
    ctx.globalAlpha = 1;
    if (!value) return;
    ctx.fillStyle = readingLit ? capLit : capDim;
    ctx.fillText(value, cap.readX, cap.baseline);
    if (cap.showUnit) {
      ctx.font = unitFont();
      ctx.fillStyle = capDim;
      ctx.fillText(unit, cap.unitX, cap.baseline);
    }
  }

  onMount(() =>
    ledCanvas(canvas, {
      hz: () => (mode === "idle" ? IDLE_HZ : ACTIVE_HZ),
      size: (w, h) => {
        readCaptionStyle();
        // Inset by the halo's reach: one that overhangs the canvas is cut to a
        // hard straight edge.
        const inset = 2 * (pitch * GLOW_REACH + 1);
        field.resize(Math.max(1, Math.floor((w - inset) / pitch) + 1), Math.max(1, Math.floor((h - inset) / pitch) + 1));
      },
      draw,
    }),
  );
</script>

<canvas bind:this={canvas} class="block w-full text-label font-medium text-txtsecondary {cls}" aria-hidden="true"></canvas>
