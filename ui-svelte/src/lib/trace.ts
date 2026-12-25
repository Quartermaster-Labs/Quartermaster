// Readings over time as a line: evened out to as many points as are drawn, with a
// gap where nothing was measured.
export interface Point {
  t: number;
  v: number;
}

/** Means per bucket over [from, to]; null where a bucket is empty and too far from its neighbours to be bridged. */
export function buckets(points: readonly Point[], from: number, to: number, n: number): (number | null)[] {
  const sum = new Array<number>(n).fill(0);
  const count = new Array<number>(n).fill(0);
  if (to <= from) return sum.map(() => null);
  let prev = -1;
  let steps = 0;
  let gaps = 0;
  for (const p of points) {
    if (p.t < from || p.t > to) continue;
    const i = Math.min(n - 1, Math.floor(((p.t - from) / (to - from)) * n));
    sum[i] += p.v;
    count[i]++;
    if (prev >= 0 && i > prev) {
      steps++;
      gaps += i - prev;
    }
    prev = i;
  }
  const out = sum.map((s, i) => (count[i] ? s / count[i] : null));
  // Readings further apart than a bucket leave holes that are no gaps.
  const reach = Math.max(2, Math.ceil((steps ? gaps / steps : 1) * 3));
  let last = -1;
  for (let i = 0; i < n; i++) {
    if (!count[i]) continue;
    if (last >= 0 && i - last > 1 && i - last <= reach) for (let k = last + 1; k < i; k++) out[k] = out[last]! + ((out[i]! - out[last]!) * (k - last)) / (i - last);
    last = i;
  }
  return out;
}

/** SVG paths in a 0..n-1 by 0..100 box: the line, and the area under it. */
export function paths(values: readonly (number | null)[], max: number): { line: string; area: string } {
  let line = "";
  let area = "";
  let start = -1;
  const y = (v: number) => (100 - (Math.min(max, Math.max(0, v)) / max) * 100).toFixed(2);
  for (let i = 0; i <= values.length; i++) {
    const v = values[i];
    if (v != null) {
      const at = `${i} ${y(v)}`;
      line += start < 0 ? `M${at}` : `L${at}`;
      area += start < 0 ? `M${i} 100L${at}` : `L${at}`;
      if (start < 0) start = i;
    } else if (start >= 0) {
      area += `L${i - 1} 100Z`;
      start = -1;
    }
  }
  return { line, area };
}
