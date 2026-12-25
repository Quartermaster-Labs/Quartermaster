import { describe, expect, it } from "vitest";
import { Dots, SCENE_COLS, SCENE_ROWS, SCENE_SECONDS, SCENES, sceneColor, ScenePlayer, type SceneName } from "./ledScenes";

function seeded(seed = 7): () => number {
  let s = seed;
  return () => (s = (s * 16807) % 2147483647) / 2147483647;
}
const lit = (b: Float32Array) => b.reduce((n, v) => n + (v > 0.05 ? 1 : 0), 0);

describe("ledScenes", () => {
  it.each(Object.keys(SCENES) as SceneName[])("%s stays in range and is never blank mid-run", (name) => {
    const scene = SCENES[name](seeded());
    const seen = new Set<string>();
    for (let f = 0; f < 90; f++) {
      const g = new Dots();
      scene.draw(g, (f / 30) * 1.5, f / 90);
      expect(Math.max(...g.b)).toBeLessThanOrEqual(1);
      if (f > 15 && f < 75) expect(lit(g.b)).toBeGreaterThan(5);
      seen.add(Array.from(g.b, (v) => v.toFixed(2)).join());
    }
    expect(seen.size).toBeGreaterThan(20); // it moves
  });

  it("shows every scene, and never the same one twice in a row", () => {
    const p = new ScenePlayer(seeded());
    const names = [p.name];
    for (let i = 0; i < 40; i++) {
      p.step(SCENE_SECONDS);
      names.push(p.name);
    }
    expect(new Set(names).size).toBe(Object.keys(SCENES).length);
    names.slice(1).forEach((n, i) => expect(n).not.toBe(names[i]));
  });

  it("changes scene every three seconds and dissolves instead of blinking", () => {
    const p = new ScenePlayer(seeded());
    const first = p.name;
    for (let i = 0; i < 89; i++) p.step(1 / 30);
    expect(p.name).toBe(first);
    p.step(1 / 30);
    p.step(1 / 30);
    expect(p.name).not.toBe(first);
    const n = Array.from({ length: SCENE_COLS * SCENE_ROWS }, (_, i) => p.light(i)).filter((v) => v > 0.05).length;
    expect(n).toBeGreaterThan(0);
  });

  it("has a colour for every brightness in both themes", () => {
    for (const v of [0, 0.3, 0.6, 1]) for (const d of [true, false]) expect(sceneColor(v, d)).toMatch(/^rgb\(\d+,\d+,\d+\)$/);
  });
});
