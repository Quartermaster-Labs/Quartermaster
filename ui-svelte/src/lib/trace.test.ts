import { describe, expect, it } from "vitest";
import { buckets, paths } from "./trace";

describe("buckets", () => {
  it("averages what falls together", () => {
    expect(buckets([{ t: 0, v: 10 }, { t: 1, v: 30 }, { t: 6, v: 50 }], 0, 10, 2)).toEqual([20, 50]);
  });
  it("bridges sparse readings but keeps a real gap", () => {
    const pts = [0, 2, 4, 6, 40, 42].map((t) => ({ t, v: 10 }));
    const b = buckets(pts, 0, 50, 50);
    expect(b.slice(0, 7)).toEqual([10, 10, 10, 10, 10, 10, 10]);
    expect(b[20]).toBeNull();
    expect(b[41]).toBe(10);
    expect(b[49]).toBeNull();
  });
  it("has nothing to say outside its time", () => {
    expect(buckets([{ t: 99, v: 1 }], 0, 10, 3)).toEqual([null, null, null]);
    expect(buckets([], 5, 5, 2)).toEqual([null, null]);
  });
});

it("draws separate pieces around a gap, clipped to the top", () => {
  const p = paths([0, 200, null, 50], 100);
  expect(p.line).toBe("M0 100.00L1 0.00M3 50.00");
  expect(p.area).toBe("M0 100L0 100.00L1 0.00L1 100ZM3 100L3 50.00L3 100Z");
});
