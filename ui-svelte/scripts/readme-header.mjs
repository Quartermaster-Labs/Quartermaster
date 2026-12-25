// Draws the README's header: `npm run readme-header`.
//
// The mark, the name and a strip of the app's own inference fire, as
// docs/assets/header.svg (dark) and header-light.svg. GitHub shows it in an
// <img>: no script and no font loads in there, but CSS animation runs. So the
// fire is the real simulation (src/lib/fireField.ts), recorded into frames, and
// the name is outlines.
import { readFile, writeFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { FireField, paletteRamp, DARK_PALETTE, LIGHT_PALETTE } from "../src/lib/fireField.ts";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");

// "Quartermaster" in Figtree Bold at 100px, baseline 0 (fontTools, SVGPathPen).
const NAME_WIDTH = 665.4;
const NAME = "M65.8 4.2 58.1 -3.7Q54.2 -1.3 49.5 -0Q44.8 1.2 39.6 1.2Q29 1.2 20.9 -3.4Q12.7 -8.1 8.1 -16.2Q3.5 -24.4 3.5 -34.9Q3.5 -42.9 6.2 -49.6Q8.8 -56.2 13.6 -61.1Q18.4 -65.9 24.9 -68.6Q31.4 -71.2 39.3 -71.2Q49.9 -71.2 58 -66.6Q66 -61.9 70.6 -53.7Q75.2 -45.5 75.2 -34.9Q75.2 -28 73.2 -22Q71.1 -16 67.4 -11.4L74.4 -4.3ZM39.6 -11.3Q42.1 -11.3 44.2 -12Q46.3 -12.6 48.3 -13.7L40 -22L48.8 -30.3L57.5 -21.4Q59.3 -24.2 60.2 -27.6Q61.2 -31 61.2 -34.9Q61.2 -41.9 58.4 -47.2Q55.6 -52.6 50.7 -55.7Q45.8 -58.7 39.3 -58.7Q33 -58.7 28.1 -55.7Q23.1 -52.6 20.3 -47.2Q17.5 -41.9 17.5 -34.9Q17.5 -28 20.3 -22.7Q23.1 -17.4 28.1 -14.4Q33.1 -11.3 39.6 -11.3ZM101.2 1.2Q95.2 1.2 91.1 -1.2Q86.9 -3.6 84.7 -8.7Q82.5 -13.7 82.5 -21.7V-50H95.7V-24.4Q95.7 -19.4 96.8 -16.6Q98 -13.7 100.2 -12.5Q102.3 -11.2 105 -11.2Q110.2 -11.1 112.9 -14.4Q115.6 -17.6 115.6 -23.8V-50H128.8V0H116.4L115.9 -6.8Q113.4 -3 109.7 -0.9Q105.9 1.2 101.2 1.2ZM155.2 1.2Q146.2 1.2 141.2 -2.8Q136.3 -6.8 136.3 -14.1Q136.3 -22.1 141.7 -26.2Q147 -30.2 156.7 -30.2H168.5Q167.8 -34.8 165.6 -37.2Q163.4 -39.7 159.3 -39.7Q156.1 -39.7 153.5 -38.3Q150.9 -36.9 149.1 -34L137.5 -38Q138.9 -41.2 141.6 -44.2Q144.3 -47.3 148.7 -49.2Q153 -51.2 159.3 -51.2Q166.9 -51.2 171.9 -48.3Q177 -45.4 179.4 -40.2Q181.9 -34.9 181.8 -27.7L181.5 0H169.2L169 -5.8Q167.1 -2.4 163.7 -0.6Q160.2 1.2 155.2 1.2ZM157.4 -9.8Q160.6 -9.8 163.2 -11.3Q165.8 -12.8 167.3 -15.2Q168.8 -17.6 168.8 -20.2V-20.4H161.3Q154.8 -20.4 152.3 -18.9Q149.8 -17.3 149.8 -14.5Q149.8 -12.3 151.8 -11.1Q153.8 -9.8 157.4 -9.8ZM191.1 0V-50H204.3V-40.8Q207.4 -45.5 212.2 -47.9Q216.9 -50.2 222 -50.2V-37.4Q217.4 -37.4 213.4 -36.3Q209.3 -35.2 206.8 -32.7Q204.3 -30.2 204.3 -26.3V0ZM248.4 1.2Q240.1 1.2 235.8 -2.9Q231.6 -7 231.6 -14.6V-38.8H223.5V-50H231.6V-65.6H244.8V-50H257.3V-38.8H244.8V-17.5Q244.8 -14.3 246.2 -12.7Q247.6 -11 250.3 -11Q251.3 -11 252.5 -11.4Q253.7 -11.9 255 -12.8L259.6 -2.9Q257.2 -1.1 254.2 0.1Q251.3 1.2 248.4 1.2ZM289.4 1.2Q282 1.2 276.3 -2.1Q270.6 -5.5 267.4 -11.4Q264.1 -17.3 264.1 -25Q264.1 -32.7 267.5 -38.6Q270.8 -44.5 276.6 -47.9Q282.5 -51.2 290.1 -51.2Q296.7 -51.2 302.2 -47.8Q307.8 -44.3 311.1 -37.7Q314.5 -31 314.5 -21.5H277.9Q278.4 -16.5 282.2 -13.6Q286 -10.6 290.8 -10.6Q294.9 -10.6 297.5 -12.4Q300.1 -14.1 301.5 -16.9L313.3 -12.3Q311.2 -8.1 307.9 -5Q304.5 -2 299.9 -0.4Q295.3 1.2 289.4 1.2ZM278.6 -31.3H300.2Q299.9 -34.4 298.2 -36.3Q296.5 -38.2 294.2 -39.1Q291.9 -40 289.7 -40Q287.6 -40 285.2 -39.2Q282.7 -38.3 280.9 -36.4Q279 -34.5 278.6 -31.3ZM321 0V-50H334.2V-40.8Q337.3 -45.5 342.1 -47.9Q346.8 -50.2 351.9 -50.2V-37.4Q347.3 -37.4 343.2 -36.3Q339.2 -35.2 336.7 -32.7Q334.2 -30.2 334.2 -26.3V0ZM357.7 0V-50H370.1L370.7 -43.5Q373 -47.3 376.6 -49.2Q380.2 -51.2 384.6 -51.2Q390.7 -51.2 394.9 -48.6Q399 -46 400.9 -40.6Q403.1 -45.7 407.1 -48.5Q411.1 -51.2 416.4 -51.2Q425.2 -51.2 429.8 -45.7Q434.4 -40.1 434.4 -28.6V0H421.2V-25.6Q421.2 -30.7 420.1 -33.5Q419 -36.3 417.1 -37.6Q415.2 -38.8 412.6 -38.8Q407.8 -38.9 405.2 -35.7Q402.6 -32.5 402.6 -26.2V0H389.4V-25.6Q389.4 -30.7 388.4 -33.5Q387.3 -36.3 385.4 -37.6Q383.4 -38.8 380.8 -38.8Q376 -38.9 373.4 -35.7Q370.9 -32.5 370.9 -26.2V0ZM459.9 1.2Q450.9 1.2 445.9 -2.8Q441 -6.8 441 -14.1Q441 -22.1 446.4 -26.2Q451.7 -30.2 461.4 -30.2H473.2Q472.5 -34.8 470.3 -37.2Q468.1 -39.7 464 -39.7Q460.8 -39.7 458.2 -38.3Q455.6 -36.9 453.8 -34L442.2 -38Q443.6 -41.2 446.3 -44.2Q449 -47.3 453.4 -49.2Q457.7 -51.2 464 -51.2Q471.6 -51.2 476.6 -48.3Q481.7 -45.4 484.1 -40.2Q486.6 -34.9 486.5 -27.7L486.2 0H473.9L473.7 -5.8Q471.8 -2.4 468.4 -0.6Q464.9 1.2 459.9 1.2ZM462.1 -9.8Q465.3 -9.8 467.9 -11.3Q470.5 -12.8 472 -15.2Q473.5 -17.6 473.5 -20.2V-20.4H466Q459.5 -20.4 457 -18.9Q454.5 -17.3 454.5 -14.5Q454.5 -12.3 456.5 -11.1Q458.5 -9.8 462.1 -9.8ZM514.5 1.2Q509.7 1.2 505.5 -0.2Q501.3 -1.7 498.1 -4.5Q494.9 -7.2 493.1 -11.2L504.4 -16.4Q505.9 -14 508.5 -12.2Q511.1 -10.5 514.5 -10.5Q517.8 -10.5 519.6 -11.4Q521.4 -12.4 521.4 -14.2Q521.4 -16 520 -16.9Q518.5 -17.7 516 -18.3L511.4 -19.5Q504.2 -21.4 500.1 -25.6Q495.9 -29.7 495.9 -35.1Q495.9 -42.8 500.9 -47Q505.8 -51.2 514.9 -51.2Q519.6 -51.2 523.7 -49.8Q527.7 -48.4 530.6 -45.9Q533.5 -43.4 534.6 -40.1L523.7 -35.1Q523 -37.1 520.3 -38.4Q517.6 -39.6 514.9 -39.6Q512.2 -39.6 510.8 -38.5Q509.3 -37.3 509.3 -35.3Q509.3 -34 510.7 -33.2Q512.1 -32.3 514.7 -31.7L521.2 -30.1Q526.1 -28.9 529 -26.2Q532 -23.6 533.4 -20.4Q534.7 -17.1 534.7 -14Q534.7 -9.5 532 -6Q529.4 -2.6 524.9 -0.7Q520.3 1.2 514.5 1.2ZM561.8 1.2Q553.5 1.2 549.2 -2.9Q545 -7 545 -14.6V-38.8H536.9V-50H545V-65.6H558.2V-50H570.7V-38.8H558.2V-17.5Q558.2 -14.3 559.6 -12.7Q561 -11 563.7 -11Q564.7 -11 565.9 -11.4Q567.1 -11.9 568.4 -12.8L573 -2.9Q570.6 -1.1 567.7 0.1Q564.7 1.2 561.8 1.2ZM602.8 1.2Q595.4 1.2 589.7 -2.1Q584 -5.5 580.8 -11.4Q577.5 -17.3 577.5 -25Q577.5 -32.7 580.9 -38.6Q584.2 -44.5 590 -47.9Q595.9 -51.2 603.5 -51.2Q610.1 -51.2 615.7 -47.8Q621.2 -44.3 624.5 -37.7Q627.9 -31 627.9 -21.5H591.3Q591.8 -16.5 595.6 -13.6Q599.4 -10.6 604.2 -10.6Q608.3 -10.6 610.9 -12.4Q613.5 -14.1 614.9 -16.9L626.7 -12.3Q624.6 -8.1 621.2 -5Q617.9 -2 613.3 -0.4Q608.7 1.2 602.8 1.2ZM592 -31.3H613.6Q613.3 -34.4 611.6 -36.3Q609.9 -38.2 607.6 -39.1Q605.3 -40 603.1 -40Q601 -40 598.5 -39.2Q596.1 -38.3 594.2 -36.4Q592.4 -34.5 592 -31.3ZM634.4 0V-50H647.6V-40.8Q650.7 -45.5 655.5 -47.9Q660.2 -50.2 665.3 -50.2V-37.4Q660.7 -37.4 656.7 -36.3Q652.6 -35.2 650.1 -32.7Q647.6 -30.2 647.6 -26.3V0Z";

const W = 960;
const H = 226;
const MARK = 92;
const GAP = 24;
const NAME_SCALE = 0.98;

const PITCH = 7;
const ROWS = 13;
const COLS = 129;
const HZ = 12;
const FRAMES = 36; // 3 s
const LEVELS = 9; // colours, out of the app's 48

/** The same fire on every run. */
function seeded(a) {
  return () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

function record() {
  const f = new FireField(seeded(7));
  f.resize(COLS, ROWS);
  const frames = [];
  const warmup = 80;
  let tokens = 0;
  for (let i = 0; i < warmup + FRAMES; i++) {
    tokens += 2;
    f.step({ mode: "generating", progress: -1, tps: 46, tokens }, 1 / HZ);
    // Burns out toward both ends and below the top row, so the strip has no cut edge.
    for (let r = 0; r <= ROWS; r++) {
      for (let c = 0; c < COLS; c++) {
        const edge = Math.min(1, Math.min(c, COLS - 1 - c) / (COLS * 0.42));
        const k = r * COLS + c;
        f.heat[k] = Math.max(0, f.heat[k] - 0.012 - (1 - edge) ** 2 * 0.3);
      }
    }
    if (i < warmup) continue;
    const levels = Array.from({ length: LEVELS }, () => []);
    for (let r = 0; r < ROWS; r++) {
      for (let c = 0; c < COLS; c++) {
        const h = f.at(c, r);
        if (h >= 0.06) levels[Math.min(LEVELS - 1, Math.floor(h * LEVELS))].push([c, r]);
      }
    }
    for (const s of f.sparks) {
      const c = Math.round(s.x);
      const r = Math.round(s.y);
      if (r >= 0 && r < ROWS && c > COLS * 0.15 && c < COLS * 0.85 && f.at(c, r) < 0.06) levels[Math.min(LEVELS - 1, 6)].push([c, r]);
    }
    frames.push(levels);
  }
  return frames;
}

/** Zero-length strokes with round ends are dots; relative moves keep them short. */
function dots(cells) {
  let d = "";
  let x = 0;
  let y = 0;
  for (const [c, r] of cells) {
    d += d ? `m${c - x} ${r - y}h0` : `M${c} ${r}h0`;
    x = c;
    y = r;
  }
  return d;
}

function svg(frames, rope, { ink, palette }) {
  const ramp = paletteRamp(palette);
  const colour = (l) => ramp[Math.round(((l + 0.5) / LEVELS) * (ramp.length - 1))];
  const left = (W - (MARK + GAP + NAME_WIDTH * NAME_SCALE)) / 2;
  const css = [
    `.f{opacity:0;animation:f ${FRAMES / HZ}s step-end infinite}`,
    `@keyframes f{0%{opacity:1}${(100 / FRAMES).toFixed(3)}%{opacity:0}}`,
    `path.d{fill:none;stroke-linecap:round}`,
    ...Array.from({ length: LEVELS }, (_, l) => `.l${l}{stroke:${colour(l)};stroke-width:${(0.4 + (l / LEVELS) * 0.26).toFixed(2)}}`),
    `@media (prefers-reduced-motion:reduce){.f{animation:none}.f0{opacity:1}}`,
  ].join("");
  const body = frames
    .map((levels, i) => {
      const paths = levels.map((cells, l) => (cells.length ? `<path class="d l${l}" d="${dots(cells)}"/>` : "")).join("");
      return `<g class="f f${i}" style="animation-delay:${(i / HZ - FRAMES / HZ).toFixed(3)}s">${paths}</g>`;
    })
    .join("\n");
  const ox = (W - (COLS - 1) * PITCH) / 2;
  const oy = H - 6 - (ROWS - 1) * PITCH;
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}" width="${W}" height="${H}" role="img" aria-label="Quartermaster">
<style>${css}</style>
<g transform="translate(${left.toFixed(1)} 14) scale(${MARK / 256})">${rope}</g>
<path transform="translate(${(left + MARK + GAP).toFixed(1)} ${14 + MARK * 0.79}) scale(${NAME_SCALE})" fill="${ink}" d="${NAME}"/>
<g transform="translate(${ox} ${oy}) scale(${PITCH})">
${body}
</g>
</svg>
`;
}

const mark = await readFile(path.join(ROOT, "packaging/icons/mark.svg"), "utf8");
const rope = mark.replace(/^[\s\S]*?<svg[^>]*>/, "").replace("</svg>", "").trim();
const frames = record();
for (const [file, look] of [
  ["header.svg", { ink: "#f0efed", palette: DARK_PALETTE }],
  ["header-light.svg", { ink: "#1f1f20", palette: LIGHT_PALETTE }],
]) {
  const out = svg(frames, rope, look);
  await writeFile(path.join(ROOT, "docs/assets", file), out);
  console.log(`docs/assets/${file}  ${(out.length / 1024).toFixed(0)} KB`);
}
