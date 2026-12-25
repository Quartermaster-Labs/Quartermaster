// The site's one script, bundled by build.mjs into assets/site.js. Every part looks
// for its own markup and does nothing without it, so the docs pages load it too.
// The page reads the same with it switched off.
import { DARK_PALETTE, FireField, LIGHT_PALETTE, paletteRamp, renderFire, type FireMode } from "../src/lib/fireField";

const root = document.documentElement;
const isDark = (): boolean => root.dataset.theme !== "light";
const still = matchMedia("(prefers-reduced-motion: reduce)");
const all = <T extends Element = HTMLElement>(sel: string, from: ParentNode = document): T[] => [...from.querySelectorAll<T>(sel)];

// ── theme ──────────────────────────────────────────────────────────────────

const repaint = new Set<() => void>();
document.getElementById("theme")?.addEventListener("click", () => {
  root.dataset.theme = isDark() ? "light" : "dark";
  try {
    localStorage.setItem("qm-site-theme", root.dataset.theme);
  } catch {
    /* private mode: the choice lasts for this page */
  }
  repaint.forEach((f) => f());
});

// ── tabs ───────────────────────────────────────────────────────────────────

for (const set of all("[data-tabs]")) {
  const tabs = all<HTMLButtonElement>("[role=tab]", set);
  const panels = all("[role=tabpanel]", set);
  const show = (i: number, focus = false): void => {
    const at = (i + tabs.length) % tabs.length;
    tabs.forEach((t, j) => {
      t.setAttribute("aria-selected", String(j === at));
      t.tabIndex = j === at ? 0 : -1;
      panels[j].hidden = j !== at;
    });
    if (focus) tabs[at].focus();
  };
  tabs.forEach((t, i) => {
    t.addEventListener("click", () => show(i));
    t.addEventListener("keydown", (e) => {
      const to = { ArrowRight: i + 1, ArrowDown: i + 1, ArrowLeft: i - 1, ArrowUp: i - 1, Home: 0, End: tabs.length - 1 }[e.key];
      if (to === undefined) return;
      e.preventDefault();
      show(to, true);
    });
  });
  // The install tabs open on the visitor's system (data-os is set in the head).
  const mine = tabs.findIndex((t) => t.dataset.forOs?.split(" ").includes(root.dataset.os ?? ""));
  if (mine > 0) show(mine);
}

// ── copy ───────────────────────────────────────────────────────────────────

for (const btn of all<HTMLButtonElement>("[data-copy]")) {
  const label = btn.querySelector("b");
  btn.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(btn.dataset.copy ?? "");
      if (label) label.textContent = "Copied";
    } catch {
      // No clipboard on a plain http:// address: select the code instead.
      const code = btn.closest(".code")?.querySelector("code");
      if (code) getSelection()?.selectAllChildren(code);
      if (label) label.textContent = "Press Ctrl+C";
    }
    setTimeout(() => label && (label.textContent = "Copy"), 1600);
  });
}

// ── LED canvases ───────────────────────────────────────────────────────────

interface Led {
  hz: number;
  size: (w: number, h: number) => void;
  /** One step. dt = 0: only draw what is there. */
  draw: (ctx: CanvasRenderingContext2D, w: number, h: number, dt: number) => void;
  /** With reduced motion a canvas stands still, unless this says something the
   *  reader asked for is under way. Call wake() when it starts. */
  asked?: () => boolean;
}

/** A canvas that is sharp at any pixel ratio, and asleep while out of sight or still. */
function led(canvas: HTMLCanvasElement, host: Led): { wake: () => void } {
  let w = 0;
  let h = 0;
  let seen = false;
  let raf = 0;
  let last = 0;
  let acc = 0;
  const ctx = canvas.getContext("2d");
  const paint = (): void => {
    if (ctx && w && h) host.draw(ctx, w, h, 0);
  };
  const awake = (): boolean => seen && (!still.matches || !!host.asked?.());
  const frame = (now: number): void => {
    if (!awake()) return;
    raf = requestAnimationFrame(frame);
    acc += Math.min(0.25, (now - last) / 1000);
    last = now;
    const period = 1 / host.hz;
    if (acc < period - 0.002) return;
    acc = Math.min(Math.max(0, acc - period), period);
    if (ctx && w && h) host.draw(ctx, w, h, period);
  };
  const run = (): void => {
    cancelAnimationFrame(raf);
    last = performance.now();
    if (awake()) raf = requestAnimationFrame(frame);
  };
  new ResizeObserver(() => {
    w = canvas.clientWidth;
    h = canvas.clientHeight;
    canvas.width = Math.max(1, Math.round(w * devicePixelRatio));
    canvas.height = Math.max(1, Math.round(h * devicePixelRatio));
    ctx?.setTransform(devicePixelRatio, 0, 0, devicePixelRatio, 0, 0);
    host.size(w, h);
    paint();
  }).observe(canvas);
  new IntersectionObserver(([e]) => {
    seen = e.isIntersecting;
    run();
  }).observe(canvas);
  still.addEventListener("change", run);
  repaint.add(paint);
  return { wake: run };
}

// ── the stage: the window's width is a graphics card ───────────────────────

interface StageModel {
  id: string;
  name: string;
  gb: number;
  tps?: number;
  steps?: number;
  doing?: string;
  helper?: boolean;
}
interface Loaded {
  m: StageModel;
  /** GB of it on the card now. */
  gb: number;
  used: number;
  leaving: boolean;
  bar: HTMLElement;
}
type Phase = "evict" | "load" | "read" | "work" | "rest";

/** What it asks for by itself. Read aloud follows a chat, so it is seen staying beside it. */
const ROUND = ["chat", "picture", "song", "chat", "voice"];
const RAMPS = { dark: paletteRamp(DARK_PALETTE), light: paletteRamp(LIGHT_PALETTE) };

const stage = document.getElementById("stage");
if (stage) startStage(stage);

function startStage(el: HTMLElement): void {
  const cfg = JSON.parse(el.dataset.stage ?? "{}") as { card: number; usable: number; other: number; models: StageModel[] };
  const canvas = el.querySelector("canvas") as HTMLCanvasElement;
  const mem = el.querySelector(".mem") as HTMLElement;
  const legend = el.querySelector(".legend") as HTMLElement;
  const now = el.querySelector(".now") as HTMLElement;
  const chips = all<HTMLButtonElement>("[data-ask]", el);
  const pause = el.querySelector<HTMLButtonElement>(".pause");

  const field = new FireField();
  const on: Loaded[] = [];
  /** Conversations with a saved KV cache: a model that was evicted after it worked. */
  const saved = new Set<string>();
  let phase: Phase = "work";
  let t = 0; // seconds in this phase
  let clock = 0;
  let tokens = 0;
  let restored = false;
  let auto = true;
  let paused = false;
  let target: Loaded;
  let turn = 0;

  const gbText = (n: number): string => `${n.toFixed(1)} GB`;
  const room = cfg.usable - cfg.other;
  const sum = (): number => on.reduce((a, l) => a + l.gb, 0);

  const add = (m: StageModel, gb: number): Loaded => {
    const bar = document.createElement("i");
    bar.className = m.helper ? "seg-talk" : "seg-model";
    mem.insertBefore(bar, mem.lastElementChild);
    const l: Loaded = { m, gb, used: ++clock, leaving: false, bar };
    on.push(l);
    return l;
  };

  function ask(id: string): void {
    const m = cfg.models.find((x) => x.id === id);
    if (!m) return;
    // Pressed in the middle of a swap: that swap ends here and now.
    for (const l of [...on]) {
      if (l.leaving) drop(l);
      else l.gb = l.m.gb;
    }
    chips.forEach((c) => c.setAttribute("aria-pressed", String(c.dataset.ask === id)));
    t = 0;
    restored = false;
    const there = on.find((l) => l.m.id === id);
    if (there) {
      target = there;
      there.used = ++clock;
      phase = m.tps ? "read" : "work";
    } else {
      // The scheduler's rule: least recently used first, and only until it fits.
      let need = sum() + m.gb;
      for (const l of [...on].sort((a, b) => a.used - b.used)) {
        if (need <= room) break;
        l.leaving = true;
        need -= l.gb;
      }
      restored = saved.has(id);
      target = add(m, 0);
      phase = on.some((l) => l.leaving) ? "evict" : "load";
    }
    say();
    if (still.matches) fire.wake();
  }

  function drop(l: Loaded): void {
    if (l.m.tps) saved.add(l.m.id);
    l.bar.remove();
    on.splice(on.indexOf(l), 1);
  }

  const loadTime = (m: StageModel): number => 0.7 + m.gb / 16;

  function advance(dt: number): void {
    t += dt;
    if (phase === "evict") {
      for (const l of [...on]) {
        if (!l.leaving) continue;
        l.gb = Math.max(0, l.gb - (l.m.gb * dt) / 0.55);
        if (l.gb === 0) drop(l);
      }
      if (!on.some((l) => l.leaving)) go("load");
    } else if (phase === "load") {
      const k = Math.min(1, t / loadTime(target.m));
      target.gb = target.m.gb * k * k * (3 - 2 * k);
      if (k === 1) go(target.m.tps ? "read" : "work");
    } else if (phase === "read") {
      if (t > (restored ? 1.6 : 1.1)) go("work");
    } else if (phase === "work") {
      if (auto && t > 7) {
        ask(ROUND[(turn = (turn + 1) % ROUND.length)]);
      } else if (!auto && t > 20) go("rest");
    }
  }

  function go(p: Phase): void {
    phase = p;
    t = 0;
  }

  const MODE: Record<Phase, FireMode> = { evict: "idle", load: "loading", read: "prefill", work: "generating", rest: "idle" };
  function burn(dt: number): void {
    const tps = target.m.tps ?? 42;
    if (phase === "work") tokens += tps * dt * (target.m.tps ? 1 : 0.6);
    else tokens = 0;
    field.step(
      {
        mode: MODE[phase],
        progress: phase === "read" ? Math.min(1, t / 0.9) : 1,
        tps,
        tokens: Math.floor(tokens),
        fill: Math.max(0.01, sum() / cfg.card),
      },
      dt,
      !still.matches,
    );
  }

  /** The words and the bar. Written only when they change. */
  let was = "";
  function say(): void {
    for (const l of on) l.bar.style.width = `${(l.gb / cfg.card) * 100}%`;
    const m = target.m;
    const chat = on.some((l) => l.m.tps && l !== target);
    const doing =
      phase === "evict" ? "making room"
      : phase === "load" ? `loading, ${target.gb.toFixed(1)} of ${gbText(m.gb)}`
      : phase === "read" ? (restored ? "chat restored from disk in 0.35 s" : "reading the prompt")
      : phase === "rest" ? "loaded, waiting for the next request"
      : m.tps ? `${m.tps} tokens/s`
      : m.steps ? `step ${Math.min(m.steps, 1 + Math.floor(t * 1.7))} of ${m.steps}`
      : `${m.doing?.toLowerCase()}${chat ? ", beside the chat model" : ""}`;
    const items = [
      ...on.map((l) => [l.m.helper ? "seg-talk" : "seg-model", l.m.name, gbText(l.gb)]),
      ["seg-other", "Other programs", gbText(cfg.other)],
      ["seg-free", "Free", gbText(Math.max(0, cfg.card - cfg.other - sum()))],
    ];
    const key = doing + items.join();
    if (key === was) return;
    was = key;
    now.innerHTML = "";
    const b = document.createElement("b");
    b.textContent = m.name;
    now.append(b, ` ${doing}`);
    legend.replaceChildren(
      ...items.map(([cls, name, gb]) => {
        const li = document.createElement("li");
        const sw = document.createElement("i");
        const v = document.createElement("b");
        sw.className = cls;
        v.textContent = gb;
        li.append(sw, `${name} `, v);
        return li;
      }),
    );
  }

  // Take over from the markup, which shows the chat model loaded.
  mem.querySelector("i")?.remove();
  target = add(cfg.models[0], cfg.models[0].gb);

  let pitch = 9;
  let tick = 0;
  const fire = led(canvas, {
    hz: 30,
    // Reduced motion: nothing moves by itself. A press still shows the swap, that is
    // what it asks for, with a slower fire that then stands still again.
    asked: () => !auto && !(phase === "work" && t > 6.5),
    size: (w, h) => {
      pitch = w < 700 ? 7 : w > 1800 ? 11 : 9;
      field.resize(Math.floor(w / pitch), Math.floor((h - 4) / pitch));
      // Already burning when it is first seen, and lit again after a rotation.
      if (tokens === 0) for (let i = 0; i < 90; i++) burn(1 / 30);
    },
    draw: (ctx, w, h, dt) => {
      if (dt && !paused) {
        advance(dt);
        if (!still.matches || ++tick % 2 === 0) burn(dt);
        say();
      }
      const palette = isDark() ? DARK_PALETTE : LIGHT_PALETTE;
      renderFire(ctx, field, w, h, { pitch, dot: pitch * 0.19, palette, ramp: isDark() ? RAMPS.dark : RAMPS.light });
    },
  });

  for (const c of chips) {
    c.addEventListener("click", () => {
      auto = false;
      now.setAttribute("aria-live", "polite");
      if (paused) pause?.click();
      ask(c.dataset.ask ?? "");
    });
  }
  pause?.addEventListener("click", () => {
    paused = !paused;
    pause.setAttribute("aria-pressed", String(paused));
    pause.setAttribute("aria-label", paused ? "Play the animation" : "Pause the animation");
  });
  chips[0]?.setAttribute("aria-pressed", "true");
  say();
}

// ── the mark in dots ───────────────────────────────────────────────────────

const mark = document.querySelector<HTMLCanvasElement>("canvas[data-mark]");
const outline = document.querySelector(".brand svg path")?.getAttribute("d");
if (mark && outline) {
  const shape = new Path2D(outline);
  const INK = { dark: ["#a34a22", "#ff6a2b", "#ffd27a"], light: ["#d59a75", "#dc500b", "#ba2b0a"] };
  let cells: [number, number][] = [];
  let n = 1;
  let pitch = 7;
  let t = 0;
  led(mark, {
    hz: 30,
    size: (w, h) => {
      const side = Math.min(w, h);
      pitch = side < 260 ? 6 : 8;
      n = Math.floor(side / pitch);
      const probe = document.createElement("canvas").getContext("2d");
      cells = [];
      if (!probe) return;
      for (let r = 0; r < n; r++)
        for (let c = 0; c < n; c++) if (probe.isPointInPath(shape, ((c + 0.5) / n) * 256, ((r + 0.5) / n) * 256, "evenodd")) cells.push([c, r]);
    },
    draw: (ctx, w, h, dt) => {
      ctx.clearRect(0, 0, w, h);
      t = (t + dt) % 14; // a light runs over it, then it rests
      const x0 = (w - n * pitch) / 2;
      const y0 = (h - n * pitch) / 2;
      const ink = INK[isDark() ? "dark" : "light"];
      for (const [c, r] of cells) {
        const d = still.matches ? 1 : Math.abs((c + r) / (2 * n) - (t * 0.3 - 0.3));
        const lit = d < 0.07 ? 2 : d < 0.16 ? 1 : 0;
        ctx.fillStyle = ink[lit];
        ctx.beginPath();
        ctx.arc(x0 + (c + 0.5) * pitch, y0 + (r + 0.5) * pitch, pitch * [0.33, 0.38, 0.42][lit], 0, Math.PI * 2);
        ctx.fill();
      }
    },
  });
}
