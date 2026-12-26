// The user's connected machines, kept fresh while somebody is looking.
import { get, writable } from "svelte/store";
import { listMachines, type MachineList } from "../lib/machines";
import { setViewed, viewed, type ViewedMachine } from "../lib/machineView";
import { askConfirm } from "../lib/confirm";
import { appTabs, keepTabs } from "./appTabs";

/** null until the first answer, and on a server that cannot connect machines. */
export const machines = writable<MachineList | null>(null);
export const machinesError = writable("");
/** The "Add a machine" dialog of the Machines page is open. */
export const addingMachine = writable(false);

export async function refreshMachines(): Promise<void> {
  try {
    machines.set(await listMachines());
    machinesError.set("");
  } catch (e) {
    machinesError.set(e instanceof Error ? e.message : String(e));
  }
}

// Every watcher brings the pace it needs; the fastest one sets it.
const paces: number[] = [];
let timer: ReturnType<typeof setTimeout> | undefined;
function tick(): void {
  clearTimeout(timer);
  if (!paces.length) return;
  const next = () => (timer = setTimeout(tick, Math.min(...paces)));
  if (document.hidden) next();
  else void refreshMachines().finally(next);
}
export function watchMachines(everyMs: number): () => void {
  paces.push(everyMs);
  tick();
  return () => {
    paces.splice(paces.indexOf(everyMs), 1);
  };
}

/** Shows another machine's dashboard in this window, or this one's again (null). */
export async function showMachine(m: ViewedMachine | null): Promise<void> {
  if ((m?.id ?? "") === (viewed?.id ?? "")) return;
  // The page reloads, and the chat tabs in it with it. A chat's answer is written
  // by the server and goes on; a picture or a song being made is not.
  if (get(appTabs).some((t) => t.busy)) {
    const ok = await askConfirm({
      title: `Switch to ${m?.name ?? "this machine"} now?`,
      body: "An open tab is still working. A chat answer carries on, but a picture, video or song being made there stops.",
      confirmLabel: "Switch",
    });
    if (!ok) return;
  }
  keepTabs();
  setViewed(m);
  location.hash = "#/";
  location.reload();
}
