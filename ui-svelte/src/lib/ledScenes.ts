// The little films shown while a model thinks: 22 x 14 dots, a new one every
// three seconds. Pure drawing into a brightness buffer; LedScene.svelte paints it.

export const SCENE_COLS = 22;
export const SCENE_ROWS = 14;
/** Seconds one scene stays up. The tornado and the hourglass fit a whole run into it. */
export const SCENE_SECONDS = 3;
const SPEED = 1.5;
/** Seconds one scene takes to dissolve into the next. */
const FADE = 0.2;

const W = SCENE_COLS;
const H = SCENE_ROWS;
const TAU = Math.PI * 2;

const clamp = (v: number, lo = 0, hi = 1) => Math.max(lo, Math.min(hi, v));
const ease = (x: number) => x * x * (3 - 2 * x);
/** 0..1..0, back and forth. */
const pingpong = (x: number) => {
  const m = ((x % 2) + 2) % 2;
  return m < 1 ? m : 2 - m;
};
const mod = (x: number, n: number) => ((x % n) + n) % n;

/** Brightness 0..1 per dot, row by row. */
export class Dots {
  readonly b = new Float32Array(W * H);

  at(x: number, y: number): number {
    return this.b[y * W + x];
  }
  dot(x: number, y: number, v: number): void {
    const X = Math.round(x);
    const Y = Math.round(y);
    if (X < 0 || Y < 0 || X >= W || Y >= H) return;
    const i = Y * W + X;
    if (v > this.b[i]) this.b[i] = v;
  }
  /** A dot between dots: its light is shared by the four around it. */
  soft(x: number, y: number, v: number): void {
    const X = Math.floor(x);
    const Y = Math.floor(y);
    const a = x - X;
    const c = y - Y;
    this.dot(X, Y, v * (1 - a) * (1 - c));
    this.dot(X + 1, Y, v * a * (1 - c));
    this.dot(X, Y + 1, v * (1 - a) * c);
    this.dot(X + 1, Y + 1, v * a * c);
  }
  oval(cx: number, cy: number, rx: number, ry: number, v: number): void {
    for (let y = Math.floor(cy - ry - 1); y <= cy + ry + 1; y++) {
      for (let x = Math.floor(cx - rx - 1); x <= cx + rx + 1; x++) {
        const d = Math.hypot((x - cx) / rx, (y - cy) / ry);
        const e = clamp((1 - d) * Math.min(rx, ry) + 0.5);
        if (e > 0) this.dot(x, y, v * e);
      }
    }
  }
  fade(k: number): void {
    for (let i = 0; i < this.b.length; i++) this.b[i] *= k;
  }
}

interface Scene {
  /** How much of a frame survives one 30th of a second: the light trail. */
  trail: number;
  /** `t` seconds of play, `u` 0..1 through this showing. */
  draw: (g: Dots, t: number, u: number) => void;
}

function ball(): Scene {
  return {
    trail: 0.25,
    draw(g, t) {
      const p = (t * 1.25) % 1;
      const y = 4 * p * (1 - p);
      const squash = y < 0.16 ? 1 - (0.16 - y) * 2.4 : 1;
      const x = 3 + pingpong(t * 0.19) * (W - 7);
      const r = 2.1;
      for (let i = 0; i < W; i++) g.dot(i, H - 1, 0.16);
      g.oval(x, H - 1.6 - r * squash - y * (H - 6.6), r / Math.sqrt(squash), r * squash, 1);
      for (let i = -2; i <= 2; i++) g.dot(x + i, H - 1, 0.2 + 0.55 * (1 - y) * (1 - Math.abs(i) / 3));
    },
  };
}

function wheel(): Scene {
  return {
    trail: 0,
    draw(g, t) {
      const cx = 10.5;
      const cy = 6;
      const r = 5.5;
      const a = t * 2.1;
      const spoke = TAU / 5;
      for (let y = 0; y < H - 1; y++) {
        for (let x = 0; x < W; x++) {
          const d = Math.hypot(x - cx, y - cy);
          let v = clamp(1.05 - Math.abs(d - r) * 1.15);
          if (d < r - 0.4 && d > 1) {
            const th = Math.atan2(y - cy, x - cx) - a;
            const off = Math.abs(mod(th / spoke + 0.5, 1) - 0.5) * spoke * d;
            v = Math.max(v, clamp(0.95 - off * 1.25) * 0.8);
          }
          if (d < 1.1) v = 1;
          if (v > 0.06) g.dot(x, y, v);
        }
      }
      for (let i = 0; i < W; i++) g.dot(i, H - 1, mod(i + a * r, 7) < 4 ? 0.42 : 0.08);
    },
  };
}

function tornado(): Scene {
  return {
    trail: 0.35,
    draw(g, t, u) {
      // Reaches down, turns, and is gone again before its time is up.
      const f = ease(clamp(u / 0.3)) * (1 - ease(clamp((u - 0.86) / 0.14)));
      const n = (H - 1) * f;
      for (let r = 0; r < n; r++) {
        const h = r / (H - 1);
        const w = (0.55 + Math.pow(1 - h, 1.25) * 8.2) * (0.55 + 0.45 * f);
        const c = 10.5 + Math.sin(t * 1.9 + r * 0.3) * (0.5 + 1.9 * h) + Math.sin(t * 0.8) * 1.2;
        for (let x = Math.ceil(c - w); x <= c + w; x++) g.dot(x, r, 0.16);
        for (let k = 0; k < 3; k++) {
          const a = t * 6.5 - r * 0.75 + (k * TAU) / 3;
          g.soft(c + Math.cos(a) * w, r, 0.35 + 0.65 * (Math.sin(a) * 0.5 + 0.5));
        }
      }
      if (f <= 0.92) return;
      for (let k = 0; k < 5; k++) {
        const a = t * 4 + k * 1.3;
        const foot = 10.5 + Math.sin(t * 1.9 + 3.9) * 2.4 + Math.sin(t * 0.8) * 1.2;
        g.soft(foot + Math.cos(a) * (3 + k * 0.7), H - 1 - Math.abs(Math.sin(a * 1.3)) * 2.3, 0.6);
      }
    },
  };
}

function hourglass(): Scene {
  return {
    trail: 0,
    draw(g, t, u) {
      // Runs empty, then turns over, so the next showing starts full.
      const p = clamp(u / 0.74);
      const turn = ease(clamp((u - 0.78) / 0.2)) * Math.PI;
      const co = Math.cos(turn);
      const si = Math.sin(turn);
      for (let y = 0; y < H; y++) {
        for (let x = 0; x < W; x++) {
          const X = (x - 10.5) * co + (y - 6.5) * si;
          const Y = -(x - 10.5) * si + (y - 6.5) * co;
          const ay = Math.abs(Y);
          if (ay > 6.6 || Math.abs(X) > 5.6) continue;
          const w = 0.7 + Math.pow(ay / 6, 1.15) * 4.1;
          let v = 0;
          if (ay > 5.8) v = Math.abs(X) < 5.4 ? 0.95 : 0;
          else if (Math.abs(Math.abs(X) - w - 0.45) < 0.55) v = 0.5;
          else if (Math.abs(X) < w) {
            if (Y < 0) v = -Y < 5.6 * Math.pow(1 - p, 0.6) ? 0.85 : 0;
            else if (Y > 5.8 - 5 * Math.pow(p, 0.62) + Math.abs(X) * 0.35) v = 0.85;
            else if (p < 1 && turn === 0 && Math.abs(X) < 0.6) v = mod(Y - t * 9, 3) < 1.6 ? 0.9 : 0.25;
          }
          if (v) g.dot(x, y, v);
        }
      }
    },
  };
}

function juggling(): Scene {
  // A three-ball cascade: a ball is held HOLD, flies FLY, and 2 * (HOLD + FLY) = 3,
  // so three balls and two hands never meet in the same place.
  const HOLD = 0.6;
  const FLY = 0.9;
  const hand = (right: number, cycle: number): [number, number] => {
    const c = mod(cycle, 1);
    const outer = 3;
    const inner = 7.2;
    const held = c < HOLD;
    const k = held ? c / HOLD : (c - HOLD) / (1 - HOLD);
    const x = held ? outer + (inner - outer) * ease(k) : inner + (outer - inner) * ease(k);
    const y = held ? 10.6 + Math.sin(k * Math.PI) * 1.5 : 10.6 - Math.sin(k * Math.PI) * 0.5;
    return [right ? 21 - x : x, y];
  };
  return {
    trail: 0.3,
    draw(g, t) {
      const q = t * 0.9;
      for (const h of [0, 1]) {
        const [x, y] = hand(h, q - h * 0.5);
        for (let i = -2; i <= 2; i++) g.soft(x + i, y + (Math.abs(i) === 2 ? 0 : 1), 0.6);
      }
      for (let i = 0; i < 3; i++) {
        const w = q + i * 0.5 + 3;
        const n = Math.floor(w / 1.5);
        const s = w - n * 1.5;
        const h = (3 * n + i) % 2;
        let [x, y] = hand(h, s);
        if (s >= HOLD) {
          const k = (s - HOLD) / FLY;
          const from = hand(h, HOLD - 1e-6);
          const to = hand(1 - h, 0);
          x = from[0] + (to[0] - from[0]) * k;
          y = 10.6 - 4 * k * (1 - k) * 7.6;
        }
        g.oval(x, y - 1.2, 1.35, 1.35, 1);
      }
    },
  };
}

function snake(random: () => number): Scene {
  type Cell = [number, number];
  const same = (a: Cell, b: Cell) => a[0] === b[0] && a[1] === b[1];
  let body: Cell[] = [];
  let length = 5;
  let food: Cell = [0, 0];
  let last = -1;
  const place = () => {
    do food = [1 + Math.floor(random() * (W - 2)), 1 + Math.floor(random() * (H - 2))];
    while (body.some((c) => same(c, food)));
  };
  const restart = () => {
    body = [[6, 7], [5, 7], [4, 7], [3, 7]];
    length = 5;
    place();
  };
  restart();
  return {
    trail: 0,
    draw(g, t) {
      const step = Math.floor(t / 0.075);
      if (last < 0) last = step;
      for (; last < step; last++) {
        const [hx, hy] = body[0];
        const open = ([[hx + 1, hy], [hx - 1, hy], [hx, hy + 1], [hx, hy - 1]] as Cell[]).filter(
          (n) => n[0] >= 0 && n[1] >= 0 && n[0] < W && n[1] < H && !body.some((c) => same(c, n)),
        );
        if (!open.length || length > 26) {
          restart();
          continue;
        }
        const far = (c: Cell) => Math.abs(c[0] - food[0]) + Math.abs(c[1] - food[1]);
        open.sort((a, b) => far(a) - far(b));
        body.unshift(open[0]);
        if (same(open[0], food)) {
          length += 2;
          place();
        }
        body.length = Math.min(body.length, length);
      }
      body.forEach((c, i) => g.dot(c[0], c[1], i ? 0.8 - (i / body.length) * 0.5 : 1));
      g.dot(food[0], food[1], 0.55 + 0.45 * Math.sin(t * 9));
    },
  };
}

function boat(): Scene {
  return {
    trail: 0,
    draw(g, t) {
      const wave = (x: number) => 9.6 + Math.sin(x * 0.5 - t * 2.1) * 1.15 + Math.sin(x * 0.23 + t * 1.1) * 0.6;
      for (let x = 0; x < W; x++) {
        const y = wave(x);
        for (let r = Math.ceil(y); r < H; r++) g.dot(x, r, r - y < 1 ? 0.6 : 0.2);
      }
      const cx = 10;
      const by = Math.round(wave(cx + 0.5) - 0.7);
      const tilt = clamp((wave(cx + 3) - wave(cx - 2)) / 5, -0.4, 0.4);
      const hull = (dx: number, dy: number) => g.dot(cx + dx, by + dy + Math.round(dx * tilt), 1);
      const mast = (dx: number, dy: number, v: number) => g.dot(cx + dx + Math.round(-dy * tilt * 0.55), by + dy, v);
      for (let i = -4; i <= 5; i++) hull(i, -1);
      for (let i = -3; i <= 4; i++) hull(i, 0);
      for (let i = 2; i <= 9; i++) mast(0, -i, 0.6);
      for (let r = 0; r < 6; r++) for (let i = 1; i <= 1 + r * 0.8; i++) mast(i, -8 + r, 0.95);
    },
  };
}

export const SCENES = { ball, wheel, tornado, hourglass, juggling, snake, boat };
export type SceneName = keyof typeof SCENES;
const NAMES = Object.keys(SCENES) as SceneName[];

/** Plays one scene after another, in a random order that never repeats back to back. */
export class ScenePlayer {
  readonly dots = new Dots();
  name: SceneName;
  private scene: Scene;
  private t = 0;
  private order: SceneName[] = [];
  /** Per dot, when in a change it goes over: the scattered dissolve. */
  private readonly turn: Float32Array;
  private old: Float32Array | null = null;

  constructor(private readonly random: () => number = Math.random) {
    this.turn = Float32Array.from({ length: W * H }, () => random());
    this.name = this.next();
    this.scene = SCENES[this.name](random);
  }

  private next(): SceneName {
    if (!this.order.length) {
      this.order = NAMES.filter((n) => n !== this.name);
      for (let i = this.order.length - 1; i > 0; i--) {
        const j = Math.floor(this.random() * (i + 1));
        [this.order[i], this.order[j]] = [this.order[j], this.order[i]];
      }
    }
    return this.order.pop() ?? "ball";
  }

  step(dt: number): void {
    this.t += dt;
    if (this.t >= SCENE_SECONDS) {
      this.t %= SCENE_SECONDS;
      this.old = this.dots.b.slice();
      this.dots.fade(0);
      this.name = this.next();
      this.scene = SCENES[this.name](this.random);
    }
    const s = this.scene;
    this.dots.fade(s.trail ? Math.pow(s.trail, dt * SPEED * 30) : 0);
    s.draw(this.dots, this.t * SPEED, this.t / SCENE_SECONDS);
    if (this.t >= FADE) this.old = null;
  }

  /** What to light at a dot, the change between two scenes included. */
  light(i: number): number {
    return this.old && this.turn[i] > this.t / FADE ? this.old[i] : this.dots.b[i];
  }
}

const mix = (a: number[], b: number[], k: number) => `rgb(${a.map((v, i) => Math.round(v + (b[i] - v) * k)).join(",")})`;
const RAMP = { dark: [[74, 36, 20], [255, 106, 43], [255, 222, 178]], light: [[244, 214, 196], [220, 80, 11], [122, 34, 0]] };

export function sceneColor(v: number, dark: boolean): string {
  const [low, mid, high] = dark ? RAMP.dark : RAMP.light;
  return v < 0.6 ? mix(low, mid, v / 0.6) : mix(mid, high, Math.min(1, (v - 0.6) / 0.4));
}
