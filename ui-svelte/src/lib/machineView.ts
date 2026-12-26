// Looking at another machine's dashboard (internal/server/machines.go).
//
// The page stays this machine's; its requests go to the other one, through
// /api/machines/<id>/view. That happens here, under every caller, so no page or
// store has to know. Which machine it is belongs to the window, and changing it
// reloads the page: a store left over from the last machine could otherwise save
// one machine's settings on another.
//
// main.ts imports this before anything that could make a request.

export interface ViewedMachine {
  id: string;
  name: string;
}

const KEY = "qm-machine";

/** These stay on this machine whatever is shown. */
const LOCAL = /^\/(api\/(machines|mode|inference-key|imgproxy|app)|auth|ui)(?=[/?]|$)/;

/** Where a request for `path` goes while machine `id` is shown. */
export function viewPath(path: string, id: string): string {
  if (!path.startsWith("/") || path.startsWith("//") || LOCAL.test(path)) return path;
  return `/api/machines/${encodeURIComponent(id)}/view${path}`;
}

function read(): ViewedMachine | null {
  try {
    const v = JSON.parse(sessionStorage.getItem(KEY) ?? "null");
    return v && typeof v.id === "string" && typeof v.name === "string" ? v : null;
  } catch {
    return null;
  }
}

/** The machine this window shows; null is this one. Fixed for the life of the page. */
export const viewed: ViewedMachine | null = typeof sessionStorage === "undefined" ? null : read();

/** Remembers the choice for the reload that has to follow. */
export function setViewed(m: ViewedMachine | null): void {
  if (m) sessionStorage.setItem(KEY, JSON.stringify({ id: m.id, name: m.name }));
  else sessionStorage.removeItem(KEY);
}

/** For the few requests that are about this machine whatever is shown. */
export const hereFetch: typeof fetch = typeof window === "undefined" ? fetch : window.fetch.bind(window);

if (viewed) {
  const id = viewed.id;
  const move = (u: string): string => {
    const own = location.origin + "/";
    return viewPath(u.startsWith(own) ? u.slice(own.length - 1) : u, id);
  };
  const plainFetch = window.fetch.bind(window);
  window.fetch = (input, init) => {
    if (typeof input === "string") return plainFetch(move(input), init);
    if (input instanceof URL) return plainFetch(move(input.href), init);
    const to = move(input.url);
    return plainFetch(to === input.url ? input : new Request(to, input), init);
  };
  const PlainEventSource = window.EventSource;
  window.EventSource = class extends PlainEventSource {
    constructor(url: string | URL, init?: EventSourceInit) {
      super(move(String(url)), init);
    }
  };
}
