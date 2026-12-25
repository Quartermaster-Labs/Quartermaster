// Requests the server is working on or holding back, re-read each second while there
// are any: the event stream only carries their number. Shared, so two lists on one
// page ask once.
import { derived, readable } from "svelte/store";
import { fetchInflight, inFlightRequests, models, type InflightRequest } from "./api";

export const flights = readable<InflightRequest[]>([], (set) => {
  let timer: ReturnType<typeof setInterval> | null = null;
  let gone = false;
  const tick = async () => {
    const f = await fetchInflight();
    if (!gone && timer) set(f);
  };
  const stop = inFlightRequests.subscribe((n) => {
    if (n > 0 && !timer) {
      timer = setInterval(() => void tick(), 1000);
      void tick();
    } else if (n === 0 && timer) {
      clearInterval(timer);
      timer = null;
      set([]);
    }
  });
  return () => {
    gone = true;
    stop();
    if (timer) clearInterval(timer);
  };
});

/** Now, once a second: for "18 s ago". */
export const clock = readable(Date.now(), (set) => {
  set(Date.now());
  const t = setInterval(() => set(Date.now()), 1000);
  return () => clearInterval(t);
});

/** Models that were asked for and are not up: something else has to finish first. */
export const waiting = derived([flights, models], ([$f, $m]) => {
  const first = new Map<string, { since: number; count: number }>();
  for (const f of $f) {
    if (!f.model) continue;
    const at = Date.parse(f.started);
    const w = first.get(f.model);
    if (w) {
      w.count++;
      w.since = Math.min(w.since, at);
    } else first.set(f.model, { since: at, count: 1 });
  }
  return $m.filter((m) => !m.peerID && m.state === "stopped" && first.has(m.id)).map((model) => ({ model, ...first.get(model.id)! }));
});
