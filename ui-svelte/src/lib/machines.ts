// Connected machines: the API and what a machine's state means in words.

export type Access = "none" | "models" | "full";

export interface MachineInfo {
  gpus: { name: string; usedMB: number; totalMB: number }[];
  ramUsedMB: number;
  ramTotalMB: number;
  running: { id: string; name?: string; state: string }[];
}

export interface Machine {
  id: string;
  name: string;
  /** Its address here: /m/<slug>/v1 */
  slug: string;
  addresses: string[];
  /** What it may do on this machine. */
  access: Access;
  /** What this machine may do there. */
  granted: Access;
  /** Auto may choose it. */
  auto: boolean;
  pairedAt: string;
  online: boolean;
  /** This machine can connect to it, not only the other way round. */
  reachable: boolean;
  /** It answers, and no longer knows this machine. */
  removed?: boolean;
  error?: string;
  latencyMs?: number;
  lastSeen?: number;
  host?: string;
  version?: string;
  os?: string;
  info?: MachineInfo;
}

export interface PairingCode {
  code: string;
  link: string;
  access: Access;
  expires: number;
}

export interface MachineList {
  self: { id: string; name: string; version: string; os: string; addresses: string[]; listening: boolean; error?: string; info: MachineInfo };
  machines: Machine[];
  /** The Auto address is on. */
  auto: boolean;
  /** Who answers for models this machine does not have, "" for nobody. */
  borrow: string;
  offer?: PairingCode;
}

export interface TailnetPeer {
  name: string;
  address: string;
  os: string;
}

export const ACCESS: { value: Access; label: string; detail: string }[] = [
  { value: "full", label: "Full access", detail: "Models, settings and launch commands, as if sitting here" },
  { value: "models", label: "Models only", detail: "Runs models. The dashboard stays private" },
  { value: "none", label: "No access", detail: "Nothing here. The other way round still works" },
];
export const accessLabel = (a: Access): string => ACCESS.find((x) => x.value === a)?.label ?? a;

const OS: Record<string, string> = { windows: "Windows", linux: "Linux", darwin: "macOS" };
export const osLabel = (os = ""): string => OS[os.toLowerCase()] ?? os;

export interface MachineState {
  tone: "on" | "warn" | "off";
  text: string;
  /** Its dashboard can be opened. */
  view: boolean;
  /** Its models can be used. */
  use: boolean;
}

function ago(ms: number): string {
  const units: [number, string][] = [[86400_000, "day"], [3600_000, "hour"], [60_000, "minute"]];
  for (const [size, name] of units) {
    const n = Math.floor(ms / size);
    if (n >= 1) return `${n} ${name}${n > 1 ? "s" : ""} ago`;
  }
  return "just now";
}

export function machineState(m: Machine, now: number): MachineState {
  const no = { view: false, use: false };
  if (m.removed) return { ...no, tone: "warn", text: "It removed this machine from its list. Add it again to reconnect" };
  if (!m.online) return { ...no, tone: "off", text: m.lastSeen ? `Offline, last seen ${ago(now - m.lastSeen)}` : "Offline" };
  if (m.granted === "none") return { ...no, tone: "on", text: "Online. It gives this machine no access" };
  if (!m.reachable) return { ...no, tone: "warn", text: "It reaches this machine, but this one cannot reach it. A firewall over there may block Quartermaster" };
  return { tone: "on", text: "Online", view: m.granted === "full", use: true };
}

/** 100.64.0.0/10, the range Tailscale hands out. */
export function isTailscale(address: string): boolean {
  const [a, b] = address.split(".").map(Number);
  return a === 100 && b >= 64 && b < 128;
}

/** A home or office network. */
export const isPrivate = (address: string): boolean => /^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(address);

export function linkParts(link: string): { code: string; addresses: string[] } {
  const [code, tail = ""] = link.trim().replace(/^qm:\/\//i, "").split("@");
  return { code, addresses: tail.split(",").map((a) => a.trim()).filter(Boolean) };
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(`/api/machines${path}`, {
    method,
    headers: { Accept: "application/json", ...(body ? { "Content-Type": "application/json" } : {}) },
    body: body ? JSON.stringify(body) : undefined,
  });
  const text = await res.text();
  if (!res.ok) {
    let why = text.trim();
    try {
      why = JSON.parse(text).error ?? why;
    } catch {
      // It was the message itself.
    }
    throw Object.assign(new Error(why || `HTTP ${res.status}`), { status: res.status });
  }
  return (text ? JSON.parse(text) : undefined) as T;
}

export const listMachines = (): Promise<MachineList> => call("GET", "");
export const listTailnet = (): Promise<TailnetPeer[]> => call("GET", "/tailnet");
export const makeCode = (access: Access): Promise<PairingCode> => call("POST", "/offer", { access });
export const cancelCode = (): Promise<void> => call("DELETE", "/offer");
export const pairMachine = (code: string, address: string, access: Access): Promise<Machine> => call("POST", "/pair", { code, address, access });
export const changeMachine = (id: string, change: { name?: string; access?: Access; auto?: boolean }): Promise<void> => call("PATCH", `/${id}`, change);
export const setAuto = (on: boolean): Promise<void> => call("PUT", "/auto", { on });
export const setBorrow = (machine: string): Promise<void> => call("PUT", "/borrow", { machine });
export const removeMachine = (id: string): Promise<void> => call("DELETE", `/${id}`);
