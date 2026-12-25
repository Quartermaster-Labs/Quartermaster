// What each model was doing over a stretch of time, cut into columns for the LED
// strips on the Activity page.
import type { ActivityLogEntry } from "./types";

export type Doing = "" | "read" | "write" | "work" | "failed";
export interface Cell {
  doing: Doing;
  /** 0..1, how tall it is lit. */
  level: number;
  /** The request that lit it. */
  id: number;
}
export interface Lane {
  model: string;
  cells: Cell[];
  busyMs: number;
  count: number;
}

/** When a request ran. The log keeps the moment it ended. */
export function times(m: ActivityLogEntry): { start: number; firstWord: number; end: number } {
  const end = Date.parse(m.timestamp);
  const start = end - Math.max(0, m.duration_ms);
  const writing = m.tokens.output_tokens > 0 && m.tokens.tokens_per_second > 0 ? (m.tokens.output_tokens / m.tokens.tokens_per_second) * 1000 : 0;
  // Without tokens (a picture, a song) there is no reading and writing to tell apart.
  return { start, end, firstWord: writing > 0 ? Math.max(start, end - writing) : end };
}

const READ_LEVEL = 0.3;
const WORK_LEVEL = 0.65;
const RANK: Record<Doing, number> = { "": 0, read: 1, work: 2, write: 3, failed: 4 };

export function timeline(rows: readonly ActivityLogEntry[], from: number, to: number, cols: number): Lane[] {
  const lanes = new Map<string, Lane>();
  if (to <= from || cols < 1) return [];
  const top = Math.max(1, ...rows.map((m) => m.tokens.tokens_per_second));
  const colOf = (t: number) => Math.min(cols - 1, Math.max(0, Math.floor(((t - from) / (to - from)) * cols)));
  for (const m of rows) {
    const t = times(m);
    if (t.end < from || t.start > to) continue;
    let lane = lanes.get(m.model);
    if (!lane) lanes.set(m.model, (lane = { model: m.model, cells: Array.from({ length: cols }, () => ({ doing: "", level: 0, id: -1 })), busyMs: 0, count: 0 }));
    lane.busyMs += Math.min(t.end, to) - Math.max(t.start, from);
    lane.count++;
    const light = (a: number, b: number, doing: Doing, level: number) => {
      // Shorter than a column still lights one: a request must not vanish.
      for (let c = colOf(a); c <= colOf(b); c++) {
        const at = lane.cells[c];
        if (RANK[doing] > RANK[at.doing] || (doing === at.doing && level > at.level)) lane.cells[c] = { doing, level, id: m.id };
      }
    };
    if (m.resp_status_code >= 400) light(t.start, t.end, "failed", READ_LEVEL);
    else if (m.tokens.output_tokens > 0 && m.tokens.tokens_per_second > 0) {
      light(t.start, t.firstWord, "read", READ_LEVEL);
      light(t.firstWord, t.end, "write", 0.35 + 0.65 * (m.tokens.tokens_per_second / top));
    } else light(t.start, t.end, "work", WORK_LEVEL);
  }
  return [...lanes.values()].sort((a, b) => b.busyMs - a.busyMs || a.model.localeCompare(b.model));
}

/** The lit cell nearest a column, -1 when none is close. */
export function nearest(cells: readonly Cell[], col: number, reach = 3): number {
  for (let d = 0; d <= reach; d++) for (const c of [col - d, col + d]) if (cells[c]?.doing) return cells[c].id;
  return -1;
}

export interface Totals {
  requests: number;
  failed: number;
  read: number;
  remembered: number;
  written: number;
  /** Middle values, 0 = none measured. */
  readSpeed: number;
  writeSpeed: number;
}
function middle(xs: number[]): number {
  const s = xs.filter((x) => x > 0).sort((a, b) => a - b);
  const i = s.length >> 1;
  return s.length === 0 ? 0 : s.length % 2 ? s[i] : (s[i - 1] + s[i]) / 2;
}
export function totals(rows: readonly ActivityLogEntry[]): Totals {
  const sum = (f: (m: ActivityLogEntry) => number) => rows.reduce((a, m) => a + Math.max(0, f(m)), 0);
  return {
    requests: rows.length,
    failed: rows.filter((m) => m.resp_status_code >= 400).length,
    read: sum((m) => m.tokens.input_tokens),
    remembered: sum((m) => m.tokens.cache_tokens),
    written: sum((m) => m.tokens.output_tokens),
    readSpeed: middle(rows.map((m) => m.tokens.prompt_per_second)),
    writeSpeed: middle(rows.map((m) => m.tokens.tokens_per_second)),
  };
}
