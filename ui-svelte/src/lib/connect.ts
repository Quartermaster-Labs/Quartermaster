// "Connect an app": what another program needs to use a model here. The server
// has the facts and the settings (internal/server/connect.go).
import { isPrivate, isTailscale } from "./machines";
import { hereFetch, viewed } from "./machineView";
import type { ApiKey } from "./types";

export interface ConnectCode {
  /** "macOS, Linux" / "Windows", or a version of the app; none when there is one only. */
  name?: string;
  lang: string;
  code: string;
}
export interface ConnectStep {
  text: string;
  file?: string;
  codes: ConnectCode[];
}
export interface ConnectApp {
  id: string;
  name: string;
  note?: string;
  steps: ConnectStep[];
}
export interface Connect {
  /** What goes in the `model` field. */
  model: string;
  /** Its id in the catalog. */
  id: string;
  name: string;
  kind: { id: string; label: string; endpoint: string };
  ctx?: number;
  slots?: number;
  state: string;
  base: string;
  root: string;
  needsKey: boolean;
  keyPlaceholder: string;
  elsewhere?: { url: string; via?: string }[];
  own?: string;
  test?: ConnectStep;
  apps: ConnectApp[];
}

export async function getConnect(id: string): Promise<Connect> {
  const res = await fetch(`/api/connect?model=${encodeURIComponent(id)}`);
  if (res.ok) return res.json();
  if (viewed && res.status === 404) throw new Error(`${viewed.name} runs an older Quartermaster. Update it to see this.`);
  throw new Error(`Could not read how to reach this model (${res.status}).`);
}

/** The keys that open this model at the address shown. They are this machine's,
 * also for a model on another one, where a key limited to some models is refused. */
export async function getKeys(id: string): Promise<ApiKey[]> {
  const res = await hereFetch("/api/apikeys");
  if (!res.ok) return []; // kept in a config file, which this page does not show
  return usableKeys((await res.json()) ?? [], id, !!viewed);
}

export function usableKeys(keys: ApiKey[], id: string, elsewhere: boolean): ApiKey[] {
  return keys.filter((k) => !k.builtin && (!k.models?.length || (!elsewhere && k.models.includes(id))));
}

/** What kind of network an address is on. 25.x and 26.x look public and are not:
 * Hamachi and Radmin VPN use them. */
export function networkOf(url: string): string {
  const host = url.replace(/^https?:\/\//, "");
  if (isTailscale(host)) return "Tailscale";
  if (isPrivate(host)) return "Your network";
  return /^2[56]\./.test(host) ? "VPN" : "Public address";
}

/** Enough of a key to tell it from another. */
export const maskKey = (key: string): string => `${key.slice(0, 6)}${"•".repeat(8)}`;

/** Which of several codes to show first: the ones for this system. */
export function pickCode(codes: ConnectCode[], windows: boolean): number {
  const i = codes.findIndex((c) => c.name === (windows ? "Windows" : "macOS, Linux"));
  return Math.max(0, i);
}
