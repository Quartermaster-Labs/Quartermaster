// The inference animation: a dot-matrix fire, in the lineage of the Doom PSX
// fire. Every column of the bottom (hidden) row is a heat source; each step,
// every cell takes the heat of a jittered cell below it minus a random cooling,
// so heat climbs, flickers and dies out on its own. Nothing is keyframed - the
// look falls out of what the sources are doing, which is why the four states
// blend into each other instead of cutting between animations:
//
//   idle        no source; the odd stray ember rises and dies
//   loading     a low, red ember bed, lit up to the load-progress fraction
//   prefill     the fire catches left to right as the prompt is processed
//   generating  full fire; height and wind follow tokens/sec, and every token
//               that arrives throws a spark
//
// Pure: no DOM beyond the CanvasRenderingContext2D handed to render(), so the
// simulation is unit-testable (fireField.test.ts).

export type FireMode = "idle" | "loading" | "prefill" | "generating";

export interface FireInput {
  mode: FireMode;
  /** 0..1 determinate progress (load or prefill); < 0 = unknown. */
  progress: number;
  /** Live decode rate, tokens/sec. */
  tps: number;
  /** Cumulative output tokens of the request in flight (drives sparks). */
  tokens: number;
  /** Share of the width that may burn, from the left (default 1). */
  fill?: number;
}

interface Spark {
  x: number; // column, fractional
  y: number; // row, fractional (0 = top)
  vx: number;
  vy: number; // rows per second, negative = up
  life: number; // seconds left
  max: number;
}

// Decode rate at which the fire reaches full height. Above it the fire does not
// grow; the sparks keep scaling with the real token count.
const TPS_FULL = 80;
// Sources ease toward their target instead of snapping, so a request starting or
// ending reads as the fire catching or dying down.
const IGNITE = 0.12;
const DOUSE = 0.05;

export class FireField {
  cols = 0;
  rows = 0;
  /** rows+1 rows; the last is the hidden source row. Row 0 is the top. */
  heat = new Float32Array(0);
  private source = new Float32Array(0);
  sparks: Spark[] = [];
  private pendingSparks = 0;
  private lastTokens = 0;
  private windPhase = 0;
  /** Seconds of simulated time, for the sweep. */
  t = 0;
  private rand: () => number;

  constructor(rand: () => number = Math.random) {
    this.rand = rand;
  }

  resize(cols: number, rows: number): void {
    cols = Math.max(1, Math.floor(cols));
    rows = Math.max(1, Math.floor(rows));
    if (cols === this.cols && rows === this.rows) return;
    // Carry the fire over instead of starting cold: the canvas resizes mid-burst
    // (the band growing for a second row, a lane joining), and a reset there
    // read as the fire stuttering out. Bottom-aligned, since it burns upward.
    const heat = new Float32Array(cols * (rows + 1));
    const source = new Float32Array(cols);
    const keepC = Math.min(cols, this.cols);
    const keepR = Math.min(rows, this.rows) + 1; // + the source row
    for (let i = 1; i <= keepR; i++) {
      const from = (this.rows + 1 - i) * this.cols;
      const to = (rows + 1 - i) * cols;
      heat.set(this.heat.subarray(from, from + keepC), to);
    }
    source.set(this.source.subarray(0, keepC));
    const dy = rows - this.rows;
    for (const s of this.sparks) s.y += dy;
    this.sparks = this.sparks.filter((s) => s.x < cols && s.y >= 0);
    this.cols = cols;
    this.rows = rows;
    this.heat = heat;
    this.source = source;
  }

  /** Fraction of the columns that act as a source, and how hot, for a mode. */
  private target(inp: FireInput, c: number): number {
    const fill = inp.fill ?? 1;
    const x = (c + 0.5) / this.cols / fill;
    if (x > 1) return 0;
    switch (inp.mode) {
      case "idle":
        return 0;
      case "loading": {
        if (inp.progress >= 0) return x <= inp.progress ? 0.5 : 0;
        // No learned load time: an ember patch sweeping back and forth.
        const pos = (Math.sin(this.t * 1.4) + 1) / 2;
        return Math.abs(x - pos) < 0.12 ? 0.5 : 0;
      }
      case "prefill": {
        if (inp.progress >= 0) return x <= inp.progress ? 0.82 : 0.08;
        const pos = (Math.sin(this.t * 1.8) + 1) / 2;
        return Math.abs(x - pos) < 0.18 ? 0.82 : 0.08;
      }
      case "generating":
        return 0.72 + 0.28 * Math.min(1, Math.max(0, inp.tps) / TPS_FULL);
    }
  }

  /** Advance the simulation by dt seconds (one propagation pass). */
  step(inp: FireInput, dt: number, sparks = true): void {
    const { cols, rows, heat, source } = this;
    if (!cols) return;
    this.t += dt;

    // Sources.
    const base = rows * cols;
    for (let c = 0; c < cols; c++) {
      const tgt = this.target(inp, c);
      const k = tgt > source[c] ? IGNITE : DOUSE;
      source[c] += (tgt - source[c]) * k;
      // Flicker lives on the source row, so a steady target still dances.
      heat[base + c] = source[c] > 0.01 ? source[c] * (0.8 + 0.2 * this.rand()) : 0;
    }
    // Idle embers: the fire is out, not gone.
    const lit = Math.max(1, Math.round(cols * Math.min(1, inp.fill ?? 1)));
    if (inp.mode === "idle" && this.rand() < 0.18) {
      heat[base + Math.floor(this.rand() * lit)] = 0.32 + 0.12 * this.rand();
    }

    // Wind: a slow gust, harder the faster tokens are flowing. Leftward bias -
    // the old braille stream flowed left, and so does this.
    const gen = inp.mode === "generating" ? Math.min(1, inp.tps / TPS_FULL) : 0;
    this.windPhase += dt * (0.6 + gen * 1.6);
    const wind = -0.25 - gen * 0.35 + Math.sin(this.windPhase) * 0.45;

    // Cooling per row scales with height, so the fire reaches the same share of
    // the field whatever its size.
    const cool = 1.55 / rows;
    for (let r = 0; r < rows; r++) {
      const below = (r + 1) * cols;
      const row = r * cols;
      for (let c = 0; c < cols; c++) {
        const jitter = Math.round(this.rand() * 2 - 1 + wind);
        // Clamped, not wrapped: a lit left edge must not glow on the right.
        const src = Math.min(cols - 1, Math.max(0, c - jitter));
        const h = heat[below + src] - this.rand() * cool;
        heat[row + c] = h > 0 ? h : 0;
      }
    }

    // Sparks: one per token. The server batches token counts every ~200ms, so a
    // burst is released over the next interval rather than all on one frame.
    if (inp.tokens < this.lastTokens || inp.mode !== "generating") {
      this.lastTokens = inp.mode === "generating" ? inp.tokens : 0;
      this.pendingSparks = 0;
    } else if (inp.tokens > this.lastTokens) {
      this.pendingSparks += inp.tokens - this.lastTokens;
      this.lastTokens = inp.tokens;
    }
    if (sparks && this.pendingSparks > 0) {
      const n = Math.min(this.pendingSparks, Math.max(1, Math.ceil(this.pendingSparks * dt * 5)), 6);
      this.pendingSparks -= n;
      for (let i = 0; i < n; i++) {
        const life = 0.5 + this.rand() * 0.6;
        this.sparks.push({
          x: this.rand() * lit,
          y: rows - 0.5,
          vx: wind * 4 + (this.rand() - 0.5) * 3,
          vy: -(rows * (1.3 + this.rand() * 0.9)),
          life,
          max: life,
        });
      }
    } else if (!sparks) {
      this.pendingSparks = 0;
    }
    for (const s of this.sparks) {
      s.x += s.vx * dt;
      s.y += s.vy * dt;
      s.vx += (this.rand() - 0.5) * 6 * dt;
      s.life -= dt;
    }
    this.sparks = this.sparks.filter((s) => s.life > 0 && s.y > -1 && s.x <= lit);
    if (this.sparks.length > 160) this.sparks.splice(0, this.sparks.length - 160);
  }

  /** Visible heat at a cell, 0..1. */
  at(c: number, r: number): number {
    return this.heat[r * this.cols + c];
  }
}

// ---------------------------------------------------------------------------
// Rendering

export interface FirePalette {
  /** Heat stops, ascending; colours as [r, g, b]. */
  stops: [number, [number, number, number]][];
  /** Composite for the glow halo: additive on dark, plain on light. */
  glow: GlobalCompositeOperation;
  glowAlpha: number;
  /** Working lane's slot digit: the fire's own orange. Light needs its own,
   *  a little lighter than the theme's accent, which is tuned for text. */
  accent: string;
}

export const DARK_PALETTE: FirePalette = {
  stops: [
    [0.0, [74, 20, 8]],
    [0.18, [138, 31, 10]],
    [0.38, [210, 64, 15]],
    [0.58, [255, 106, 43]],
    [0.76, [255, 160, 64]],
    [0.9, [255, 210, 122]],
    [1.0, [255, 244, 214]],
  ],
  glow: "lighter",
  glowAlpha: 0.22,
  accent: "rgb(255, 106, 43)",
};

// On the light theme a white-hot core would vanish into the page, so heat
// climbs toward a saturated red-orange instead of toward white.
export const LIGHT_PALETTE: FirePalette = {
  stops: [
    [0.0, [228, 196, 160]],
    [0.2, [226, 160, 104]],
    [0.45, [222, 118, 44]],
    [0.7, [214, 80, 22]],
    [1.0, [186, 36, 10]],
  ],
  glow: "source-over",
  glowAlpha: 0.1,
  accent: "rgb(214, 80, 22)",
};

const LEVELS = 48;

/** Glow halo radius, in pitches. The host must keep the outer dots at least this
 *  far from the canvas edge, or the halos are cut off square by its bounds. */
export const GLOW_REACH = 0.95;

function lerpStops(p: FirePalette, h: number): [number, number, number] {
  const s = p.stops;
  if (h <= s[0][0]) return s[0][1];
  for (let i = 1; i < s.length; i++) {
    if (h <= s[i][0]) {
      const [h0, c0] = s[i - 1];
      const [h1, c1] = s[i];
      const f = (h - h0) / (h1 - h0);
      return [0, 1, 2].map((k) => Math.round(c0[k] + (c1[k] - c0[k]) * f)) as [number, number, number];
    }
  }
  return s[s.length - 1][1];
}

/** Precomputed per-heat-level colours for one palette. */
export function paletteRamp(p: FirePalette): string[] {
  const out: string[] = [];
  for (let i = 0; i < LEVELS; i++) {
    const [r, g, b] = lerpStops(p, i / (LEVELS - 1));
    out.push(`rgb(${r},${g},${b})`);
  }
  return out;
}

export interface RenderOpts {
  pitch: number; // CSS px between dot centres
  dot: number; // CSS px, radius of the coolest lit dot
  palette: FirePalette;
  ramp: string[];
  /** Top-left-anchored blocks of cells left dark so a caption can sit there
   *  (the slot digit's block and the shorter one under its reading). */
  holes?: readonly { cols: number; rows: number }[];
}

/** Grid origin: the centre of cell (0, 0), with the grid centred in w x h. */
export function gridOrigin(f: FireField, w: number, h: number, pitch: number): { ox: number; oy: number } {
  return { ox: (w - (f.cols - 1) * pitch) / 2, oy: (h - (f.rows - 1) * pitch) / 2 };
}

/**
 * Draw the field: lit dots only, on whatever is behind the canvas. ctx is expected
 * to be transformed to CSS px already.
 *
 * Dots are batched: every dot of one colour and alpha goes into one path and
 * is filled once. A fill per dot was ~8k fill calls and as many fresh colour
 * strings a step on a wide band, which ran frames long and made the GC stall
 * the fire. Heat is quantized to the ramp's LEVELS for the batching, which the
 * ramp already did for colour.
 */
export function renderFire(ctx: CanvasRenderingContext2D, f: FireField, w: number, h: number, o: RenderOpts): void {
  const { cols, rows } = f;
  const { pitch, dot, palette, ramp } = o;
  ctx.clearRect(0, 0, w, h);
  const { ox, oy } = gridOrigin(f, w, h, pitch);
  const holes = o.holes ?? [];
  const inHole = (c: number, r: number) => {
    for (const hb of holes) if (c < hb.cols && r < hb.rows) return true;
    return false;
  };

  const cores: (Path2D | undefined)[] = [];
  const halos: (Path2D | undefined)[] = [];
  const dotAt = (bucket: (Path2D | undefined)[], i: number, x: number, y: number, rad: number) => {
    const p = (bucket[i] ??= new Path2D());
    p.moveTo(x + rad, y);
    p.arc(x, y, rad, 0, Math.PI * 2);
  };
  const lvHeat = (lv: number) => (lv + 0.5) / (LEVELS - 1);

  for (let r = 0; r < rows; r++) {
    for (let c = 0; c < cols; c++) {
      if (inHole(c, r)) continue;
      const heat = f.at(c, r);
      if (heat < 0.05) continue;
      const x = ox + c * pitch;
      const y = oy + r * pitch;
      const lv = Math.min(LEVELS - 1, Math.floor(heat * (LEVELS - 1)));
      dotAt(cores, lv, x, y, dot * (1 + lvHeat(lv) * 0.6));
      if (heat >= 0.5) dotAt(halos, lv, x, y, pitch * GLOW_REACH);
    }
  }

  // Pass 1: lit cores.
  for (let lv = 0; lv < LEVELS; lv++) {
    const p = cores[lv];
    if (!p) continue;
    ctx.fillStyle = ramp[lv];
    ctx.globalAlpha = Math.min(1, 0.35 + lvHeat(lv) * 1.1);
    ctx.fill(p);
  }
  ctx.globalAlpha = 1;

  // Pass 2: glow halos on the hot cells, composited as light.
  ctx.globalCompositeOperation = palette.glow;
  for (let lv = 0; lv < LEVELS; lv++) {
    const p = halos[lv];
    if (!p) continue;
    ctx.fillStyle = ramp[lv];
    ctx.globalAlpha = palette.glowAlpha * (lvHeat(lv) - 0.4);
    ctx.fill(p);
  }

  // Sparks: snapped to the grid so they read as LEDs, with a two-cell trail.
  for (const s of f.sparks) {
    const k = s.life / s.max;
    for (let t = 0; t < 3; t++) {
      const c = Math.round(s.x - (s.vx / Math.abs(s.vy || 1)) * t);
      const r = Math.round(s.y + t);
      if (c < 0 || c >= cols || r < 0 || r >= rows || inHole(c, r)) continue;
      const heat = Math.min(1, 0.55 + 0.45 * k) * (1 - t * 0.35);
      const lv = Math.min(LEVELS - 1, Math.floor(heat * (LEVELS - 1)));
      ctx.fillStyle = ramp[lv];
      ctx.globalAlpha = heat;
      ctx.beginPath();
      ctx.arc(ox + c * pitch, oy + r * pitch, t === 0 ? pitch * 0.55 : pitch * 0.35, 0, Math.PI * 2);
      ctx.fill();
    }
  }
  ctx.globalAlpha = 1;
  ctx.globalCompositeOperation = "source-over";

  // Hot cores on top of their own halos (additive halos wash them out).
  for (const s of f.sparks) {
    const c = Math.round(s.x);
    const r = Math.round(s.y);
    if (c < 0 || c >= cols || r < 0 || r >= rows || inHole(c, r)) continue;
    ctx.fillStyle = ramp[LEVELS - 1];
    ctx.globalAlpha = Math.min(1, 0.4 + s.life / s.max);
    ctx.beginPath();
    ctx.arc(ox + c * pitch, oy + r * pitch, dot * 1.3, 0, Math.PI * 2);
    ctx.fill();
  }
  ctx.globalAlpha = 1;
}

// 3x5 dot-matrix digits for the slot number, drawn in the grid's own cells.
// 3x5 is the smallest that keeps every digit apart: 3x4 has no room for a
// top, middle and bottom bar with gaps, so 0/8 and 5/6/9 collide.
const DIGITS: Record<string, string[]> = {
  "0": ["###", "#.#", "#.#", "#.#", "###"],
  "1": [".#.", "##.", ".#.", ".#.", "###"],
  "2": ["###", "..#", "###", "#..", "###"],
  "3": ["###", "..#", ".##", "..#", "###"],
  "4": ["#.#", "#.#", "###", "..#", "..#"],
  "5": ["###", "#..", "###", "..#", "###"],
  "6": ["###", "#..", "###", "#.#", "###"],
  "7": ["###", "..#", ".#.", ".#.", ".#."],
  "8": ["###", "#.#", "###", "#.#", "###"],
  "9": ["###", "#.#", "###", "..#", "###"],
};
export const GLYPH_ROWS = 5;

/** Lit cells of a number in DIGITS, one blank column between digits; cols = its width. */
export function glyphCells(text: string): { cells: [number, number][]; cols: number } {
  const cells: [number, number][] = [];
  let x = 0;
  for (const ch of text) {
    const g = DIGITS[ch];
    if (!g) continue;
    g.forEach((row, r) => [...row].forEach((px, c) => px === "#" && cells.push([x + c, r])));
    x += 4;
  }
  return { cells, cols: Math.max(0, x - 1) };
}

// 5x7 digits for the one large number a fire can carry (tokens/s).
const BIG: Record<string, string> = {
  "0": "01110100011001110101110011000101110", "1": "00100011000010000100001000010001110", "2": "01110100010000100010001000100011111",
  "3": "11111000100010000010000011000101110", "4": "00010001100101010010111110001000010", "5": "11111100001111000001000011000101110",
  "6": "00110010001000011110100011000101110", "7": "11111000010001000100010000100001000", "8": "01110100011000101110100011000101110",
  "9": "01110100011000101111000010001001100",
};
export const BIG_ROWS = 7;

/** Lit cells of a number in the large digits, one blank column between digits. */
export function bigCells(text: string): { cells: [number, number][]; cols: number } {
  const cells: [number, number][] = [];
  let x = 0;
  for (const ch of text) {
    const g = BIG[ch];
    if (!g) continue;
    for (let i = 0; i < 35; i++) if (g[i] === "1") cells.push([x + (i % 5), Math.floor(i / 5)]);
    x += 6;
  }
  return { cells, cols: Math.max(0, x - 1) };
}
