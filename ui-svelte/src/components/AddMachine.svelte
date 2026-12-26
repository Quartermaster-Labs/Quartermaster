<script lang="ts">
  // Connecting two machines. One shows a code, the other enters it; it does not
  // matter which is which.
  import { onMount } from "svelte";
  import Dialog from "./Dialog.svelte";
  import Select from "./Select.svelte";
  import CopyLine from "./CopyLine.svelte";
  import Toggle from "./Toggle.svelte";
  import { ACCESS, cancelCode, isPrivate, isTailscale, linkParts, listTailnet, makeCode, osLabel, pairMachine, setBorrow, type Access, type PairingCode, type TailnetPeer } from "../lib/machines";
  import { viewed } from "../lib/machineView";
  import { models } from "../stores/api";
  import { machines, refreshMachines, watchMachines } from "../stores/machines";

  let { onclose }: { onclose: () => void } = $props();

  // Nothing happens until a side is picked: making a code opens the link port, and
  // some systems then ask about the firewall.
  let side = $state<"show" | "enter" | null>(null);
  let access = $state<Access>("full");
  let error = $state("");
  let done = $state("");
  let doneId = $state("");

  // A computer without models is here for the other one's. Its apps then get them at
  // the address they would use anyway; the switch is on the last screen, to say so.
  const offersBorrow = $derived(!!doneId && !viewed && !$models.some((m) => !m.peerID));
  const borrows = $derived($machines?.borrow === doneId);
  async function finish(m: { id: string; name: string }): Promise<void> {
    done = m.name;
    doneId = m.id;
    await refreshMachines();
    if (offersBorrow && !$machines?.borrow) await borrow(true);
  }
  async function borrow(on: boolean): Promise<void> {
    try {
      await setBorrow(on ? doneId : "");
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
    await refreshMachines();
  }

  // Showing a code.
  let code = $state<PairingCode | null>(null);
  let seen = false; // the list has carried this code: its absence now means it was used
  let now = $state(Date.now());
  const left = $derived(code ? Math.max(0, Math.round((code.expires - now) / 1000)) : 0);
  const addresses = $derived(code ? linkParts(code.link).addresses : []);
  const overTailscale = $derived(addresses.some(isTailscale));
  const hostOf = (a: string): string => a.replace(/:1252$/, "");

  async function newCode(): Promise<void> {
    error = "";
    seen = false;
    try {
      code = await makeCode(access);
      await refreshMachines();
    } catch (e) {
      code = null;
      error = e instanceof Error ? e.message : String(e);
    }
  }
  $effect(() => {
    if (!code || done) return;
    if ($machines?.offer?.code === code.code) seen = true;
    else if (seen && left > 0) {
      const newest = [...($machines?.machines ?? [])].sort((a, b) => b.pairedAt.localeCompare(a.pairedAt))[0];
      if (newest) void finish(newest);
    }
  });

  // Entering one.
  let typed = $state("");
  let address = $state("");
  let peers = $state<TailnetPeer[]>([]);
  let working = $state(false);
  const typedLink = $derived(linkParts(typed));
  const ready = $derived(!!typedLink.code.trim() && (typedLink.addresses.length > 0 || !!address.trim()));
  async function connect(): Promise<void> {
    if (!ready || working) return;
    working = true;
    error = "";
    try {
      await finish(await pairMachine(typed, address, access));
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      working = false;
    }
  }

  function turn(to: "show" | "enter"): void {
    if (side === to) return;
    if (side === "show") {
      code = null;
      void cancelCode().catch(() => {});
    }
    side = to;
    error = "";
    if (to === "show") void newCode();
  }

  onMount(() => {
    void listTailnet().then((p) => (peers = p)).catch(() => {});
    const clock = setInterval(() => (now = Date.now()), 1000);
    const stop = watchMachines(1500);
    return () => {
      clearInterval(clock);
      stop();
      if (side === "show" && !done) void cancelCode().catch(() => {});
    };
  });

  const field = "h-10 w-full rounded-xl bg-field px-3 text-sm focus:outline-none focus-visible:ring-2 focus-visible:ring-primary";
</script>

<Dialog title="Add a machine" width={36} {onclose}>
  {#if done}
    <p class="text-sm">Connected to <strong>{done}</strong>.</p>
    <p class="mt-2 text-sm text-txtsecondary">It is in the list now, on both machines. Choose it from the name at the top left to see its dashboard. Its models are in the playground's model list, and the Machines page has its address for apps.</p>
    {#if offersBorrow}
      <label class="mt-4 flex items-start gap-3 rounded-xl bg-field p-4 text-sm">
        <Toggle size="sm" ariaLabel="Use its models at this computer's own address" checked={borrows} onchange={(on) => void borrow(on)} />
        <span>
          <span class="block font-medium">Use its models at this computer's own address</span>
          <span class="mt-1 block text-txtsecondary">This computer has no models. Apps here can ask <span class="font-mono">{location.origin.replace(/^http:\/\/localhost\b/, "http://127.0.0.1")}/v1</span> as if the models of {done} were on it.</span>
        </span>
      </label>
      {#if error}<p class="mt-3 text-sm text-error" role="alert">{error}</p>{/if}
    {/if}
  {:else if !side}
    <p class="text-sm">Quartermaster has to run on both machines. One shows a code, the other enters it. It does not matter which.</p>
    <div class="mt-4 grid grid-cols-2 gap-3 snug:grid-cols-1">
      <button type="button" class="rounded-xl bg-field p-4 text-left transition-colors hover:bg-sel" onclick={() => turn("show")}>
        <span class="block font-medium">Show a code</span>
        <span class="mt-1 block text-sm text-txtsecondary">Start here, then go to the other machine</span>
      </button>
      <button type="button" class="rounded-xl bg-field p-4 text-left transition-colors hover:bg-sel" onclick={() => turn("enter")}>
        <span class="block font-medium">Enter a code</span>
        <span class="mt-1 block text-sm text-txtsecondary">The other machine shows one already</span>
      </button>
    </div>
  {:else}
    <div class="seg mb-4" role="group" aria-label="This machine will">
      <button type="button" aria-pressed={side === "show"} onclick={() => turn("show")}>Show a code</button>
      <button type="button" aria-pressed={side === "enter"} onclick={() => turn("enter")}>Enter a code</button>
    </div>

    {#if side === "show"}
      <p class="text-sm">On the other machine, open <strong>Machines</strong>, <strong>Add a machine</strong>, <strong>Enter a code</strong>, and paste this:</p>
      <div class="mt-3 min-h-9">{#if code}<CopyLine text={code.link} label="Copy the code and the address" />{/if}</div>
      <p class="mt-4 text-label text-txtsecondary">Or type the code and one of the addresses</p>
      <div class="mt-1 font-mono text-2xl tracking-wide">{code?.code ?? "-"}</div>
      <ul class="mt-2 flex flex-col gap-0.5 text-sm">
        {#each addresses as a (a)}
          <li><span class="font-mono">{hostOf(a)}</span> <span class="text-txtsecondary">{isTailscale(a) ? "over Tailscale, from anywhere" : isPrivate(a) ? "on the same network" : "another network this machine is on"}</span></li>
        {/each}
      </ul>
      {#if code && !overTailscale}
        <p class="mt-2 text-sm text-txtsecondary">To connect from outside your home, install Tailscale on both machines and sign in with the same account. Its address then appears here.</p>
      {/if}
      <p class="mt-4 text-sm text-txtsecondary" role="status">
        {#if left > 0}Waiting for the other machine. The code works once, for another {Math.floor(left / 60)}:{String(left % 60).padStart(2, "0")}.{:else if code}The code has run out. <button type="button" class="text-primary hover:underline" onclick={() => void newCode()}>Make a new one</button>{:else}&nbsp;{/if}
      </p>
      <p class="mt-1 text-label text-txtsecondary">If the system asks whether Quartermaster may use the network, allow it.</p>
    {:else}
      <p class="mb-3 text-sm">On the other machine, open <strong>Machines</strong> and <strong>Add a machine</strong>. It shows a code.</p>
      <label class="block">
        <span class="mb-1 block text-label text-txtsecondary">Code, or the whole line starting with qm://</span>
        <!-- svelte-ignore a11y_autofocus -->
        <input class="{field} font-mono" autofocus autocomplete="off" spellcheck="false" placeholder="XXXX-XXXX-XXXX" bind:value={typed} onkeydown={(e) => e.key === "Enter" && void connect()} />
      </label>
      {#if typedLink.addresses.length === 0}
        <label class="mt-3 block">
          <span class="mb-1 block text-label text-txtsecondary">Address of the other machine</span>
          <input class="{field} font-mono" autocomplete="off" spellcheck="false" placeholder="100.101.102.103" bind:value={address} onkeydown={(e) => e.key === "Enter" && void connect()} />
        </label>
        {#if peers.length}
          <div class="mt-2 flex flex-wrap items-center gap-1.5">
            <span class="text-label text-txtsecondary">On your Tailscale:</span>
            {#each peers as p (p.address)}
              <button type="button" class="chip-toggle !bg-field aria-pressed:!bg-primary" aria-pressed={address === p.address} onclick={() => (address = p.address)}>{p.name}{p.os ? `, ${osLabel(p.os)}` : ""}</button>
            {/each}
          </div>
        {/if}
      {/if}
    {/if}

    <div class="mt-5 flex flex-wrap items-center gap-x-3 gap-y-2 border-t border-border pt-4">
      <span class="text-sm">On this machine, the other one gets</span>
      <Select
        class="w-44"
        ariaLabel="What the other machine may do here"
        value={access}
        options={ACCESS.filter((a) => a.value !== "none" || side === "enter")}
        onchange={(v) => {
          access = v as Access;
          if (side === "show") void newCode();
        }}
      />
    </div>
    <p class="mt-2 text-label text-txtsecondary">
      {access === "full" ? "Full access is for machines of your own: it includes launch commands, so whoever sits there can run programs here." : (ACCESS.find((a) => a.value === access)?.detail ?? "") + "."}
      You can change this later.
    </p>
    {#if error}<p class="mt-3 rounded-lg bg-error/10 px-3 py-2 text-sm text-error" role="alert">{error}</p>{/if}
  {/if}

  {#snippet foot()}
    {#if done}
      <button type="button" class="btn btn--primary" onclick={onclose}>Done</button>
    {:else}
      <button type="button" class="btn" onclick={onclose}>Cancel</button>
      {#if side === "enter"}<button type="button" class="btn btn--primary" disabled={!ready || working} onclick={() => void connect()}>{working ? "Connecting" : "Connect"}</button>{/if}
    {/if}
  {/snippet}
</Dialog>
