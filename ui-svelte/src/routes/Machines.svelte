<script lang="ts">
  // The user's machines: this one, and the ones it is connected to. The list is
  // always this machine's own, also while another one's dashboard is shown.
  import { onMount } from "svelte";
  import { CircleQuestionMark } from "lucide-svelte";
  import AddMachine from "../components/AddMachine.svelte";
  import CopyLine from "../components/CopyLine.svelte";
  import Dialog from "../components/Dialog.svelte";
  import MemoryBar from "../components/MemoryBar.svelte";
  import Menu from "../components/Menu.svelte";
  import PageTop from "../components/PageTop.svelte";
  import Select from "../components/Select.svelte";
  import Toggle from "../components/Toggle.svelte";
  import { gbText } from "../lib/cards";
  import { askConfirm, notify } from "../lib/confirm";
  import { ACCESS, accessLabel, changeMachine, isTailscale, machineState, osLabel, removeMachine, setAuto, setBorrow, type Access, type Machine, type MachineInfo } from "../lib/machines";
  import { viewed } from "../lib/machineView";
  import { tip } from "../lib/tooltip";
  import { addingMachine, machines, machinesError, refreshMachines, showMachine, watchMachines } from "../stores/machines";
  import { openWikiArticle } from "../stores/wiki";

  onMount(() => watchMachines(3000));

  const DOT = { on: "bg-success", warn: "bg-warning", off: "bg-txtsecondary/50" };
  // The number, not "localhost": Windows tries that name over IPv6 first, which costs
  // an app 0.2 s per connection where only IPv4 answers.
  const apiOf = (path: string): string => `${location.origin.replace(/^http:\/\/localhost\b/, "http://127.0.0.1")}${path}/v1`;
  let now = $state(Date.now());
  $effect(() => {
    void $machines;
    now = Date.now();
  });

  async function change(m: Machine, to: { name?: string; access?: Access; auto?: boolean }): Promise<void> {
    try {
      await changeMachine(m.id, to);
    } catch (e) {
      void notify(`${m.name} was not changed`, e instanceof Error ? e.message : String(e));
    }
    await refreshMachines();
  }

  async function switchAuto(on: boolean): Promise<void> {
    try {
      await setAuto(on);
    } catch (e) {
      void notify("Auto was not changed", e instanceof Error ? e.message : String(e));
    }
    await refreshMachines();
  }

  async function borrowFrom(id: string): Promise<void> {
    try {
      await setBorrow(id);
    } catch (e) {
      void notify("The setting was not changed", e instanceof Error ? e.message : String(e));
    }
    await refreshMachines();
  }

  async function remove(m: Machine): Promise<void> {
    const ok = await askConfirm({
      title: `Remove ${m.name}?`,
      body: "Neither machine can use the other after that, and requests between them stop now. To connect again, add it with a new code.",
      confirmLabel: "Remove",
      danger: true,
    });
    if (!ok) return;
    try {
      await removeMachine(m.id);
    } catch (e) {
      void notify(`${m.name} was not removed`, e instanceof Error ? e.message : String(e));
    }
    if (viewed?.id === m.id) void showMachine(null);
    else await refreshMachines();
  }

  let renaming = $state<Machine | null>(null);
  let newName = $state("");
  async function rename(): Promise<void> {
    const m = renaming;
    if (!m || !newName.trim()) return;
    renaming = null;
    await change(m, { name: newName });
  }

  const facts = (o: { version?: string; os?: string }): string => [osLabel(o.os), o.version ? `Quartermaster ${o.version}` : ""].filter(Boolean).join(", ");
</script>

<div class="flex h-full flex-col">
  <PageTop title="Machines" sub="Use the models of your other computers from this one">
    <button type="button" class="icon-btn -ml-1 shrink-0" use:tip={"How connected machines work"} aria-label="How connected machines work" onclick={() => openWikiArticle.set("machines")}><CircleQuestionMark size={16} /></button>
    {#snippet actions()}
      {#if $machines}<button class="btn btn--primary" onclick={() => addingMachine.set(true)}>Add a machine</button>{/if}
    {/snippet}
  </PageTop>

  <div class="pretty-scroll min-h-0 flex-1 overflow-y-auto border-t border-border px-7 pb-8 snug:px-4">
    {#if $machinesError}<p class="mt-4 rounded-lg bg-error/10 px-4 py-3 text-sm text-error" role="alert">{$machinesError}</p>{/if}
    {#if $machines}
      {@const self = $machines.self}
      <div class="divide-y divide-card-border-inner">
        <section class="py-5" aria-label={self.name}>
          <div class="flex flex-wrap items-center gap-x-2.5 gap-y-1">
            <span class="h-2 w-2 shrink-0 rounded-full {DOT.on}"></span>
            <h3 class="mb-0 text-base font-semibold">{self.name}</h3>
            <span class="text-sm text-txtsecondary">This machine</span>
            {#if viewed}<button class="btn ml-auto" onclick={() => void showMachine(null)}>Open its dashboard</button>{/if}
          </div>
          {@render holds(self.info, facts(self))}
          {@render row("Address for apps", addr, apiOf(""))}
          {#if $machines.machines.length}
            <div class="mt-2.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
              <span class="w-36 shrink-0 text-txtsecondary" use:tip={"What happens when an app asks this address for a model this machine does not have. Models that are here always run here."}>Other models</span>
              <Select
                class="w-64"
                ariaLabel="Models this machine does not have"
                value={$machines.borrow}
                options={[{ value: "", label: "This machine only" }, ...$machines.machines.map((m) => ({ value: m.id, label: `Use the ones on ${m.name}` }))]}
                onchange={(v) => void borrowFrom(v)}
              />
            </div>
          {/if}
          {#if self.addresses.some(isTailscale)}{@render row("On Tailscale", plain, self.addresses.filter(isTailscale).join(", ").replaceAll(":1252", ""))}{/if}
          {#if self.error}<p class="mt-3 text-sm text-error">Other machines cannot connect to this one: {self.error}</p>{/if}
        </section>

        {#if $machines.machines.length}
          <section class="py-5" aria-label="Auto">
            <div class="flex items-center gap-3">
              <h3 class="mb-0 text-base font-semibold">Auto</h3>
              <Toggle size="sm" ariaLabel="Auto" checked={$machines.auto} onchange={(on) => void switchAuto(on)} />
            </div>
            <p class="mt-1.5 max-w-[42rem] text-sm text-txtsecondary">One more address, for all machines together. Each request goes to the one that can start on it first, and a conversation stays where it began. The other addresses keep meaning one machine.</p>
            {#if $machines.auto}{@render row("Address for apps", addr, apiOf("/m/auto"))}{/if}
          </section>
        {/if}

        {#each $machines.machines as m (m.id)}
          {@const st = machineState(m, now)}
          <section class="py-5" aria-label={m.name}>
            <div class="flex flex-wrap items-center gap-x-2.5 gap-y-1">
              <span class="h-2 w-2 shrink-0 rounded-full {DOT[st.tone]}"></span>
              <h3 class="mb-0 min-w-0 truncate text-base font-semibold">{m.name}</h3>
              <span class="min-w-0 text-sm {st.tone === 'warn' ? 'text-warning' : 'text-txtsecondary'}" use:tip={m.online ? "" : (m.error ?? "")}>{st.text}{st.use && m.latencyMs ? `, ${m.latencyMs} ms away` : ""}</span>
              <div class="ml-auto flex shrink-0 items-center gap-1">
                <!-- A disabled button takes no hover, so the reason sits around it. -->
                <span use:tip={st.view ? "" : st.use ? `${m.name} shares its models with this machine, not its dashboard` : st.text}>
                  <button class="btn" disabled={!st.view || viewed?.id === m.id} onclick={() => void showMachine(m)}>{viewed?.id === m.id ? "Showing now" : "Open its dashboard"}</button>
                </span>
                <Menu
                  label={`More for ${m.name}`}
                  items={[
                    { label: "Rename", run: () => ((renaming = m), (newName = m.name)) },
                    null,
                    { label: "Remove", danger: true, run: () => void remove(m) },
                  ]}
                />
              </div>
            </div>
            {#if st.use || m.info}{@render holds(m.info, facts(m), !m.online)}{/if}
            {@render row("Address for apps", addr, apiOf(`/m/${m.slug}`))}
            {@render row("You can use there", plain, m.online ? accessLabel(m.granted) : "-")}
            <div class="mt-2.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
              <span class="w-36 shrink-0 text-txtsecondary">It can use here</span>
              <Select class="w-44" ariaLabel={`What ${m.name} may do on this machine`} value={m.access} options={ACCESS} onchange={(v) => void change(m, { access: v as Access })} />
            </div>
            {#if $machines.auto}
              <div class="mt-2.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
                <span class="w-36 shrink-0 text-txtsecondary">Auto may choose it</span>
                <Toggle size="sm" ariaLabel={`Auto may choose ${m.name}`} checked={m.auto} onchange={(on) => void change(m, { auto: on })} />
              </div>
            {/if}
          </section>
        {:else}
          <section class="max-w-[42rem] py-6">
            <h3 class="mb-2 text-base font-semibold">Connect your other computers</h3>
            <p class="text-sm">Install Quartermaster on both, and a laptop can use the models on your desktop. Apps on the laptop get an address for each machine, so you always know which one does the work.</p>
            <ol class="mt-3 flex list-decimal flex-col gap-1.5 pl-5 text-sm">
              <li>On either machine, choose <strong>Add a machine</strong>. It shows a code.</li>
              <li>On the other one, choose <strong>Add a machine</strong>, then <strong>Enter a code</strong>.</li>
              <li>Pick the machine from the name at the top left to open its dashboard here.</li>
            </ol>
            <p class="mt-3 text-sm text-txtsecondary">Works on your home network, and from anywhere with Tailscale on both machines. Everything between them is encrypted.</p>
            <div class="mt-4 flex gap-2">
              <button class="btn btn--primary" onclick={() => addingMachine.set(true)}>Add a machine</button>
              <button class="btn" onclick={() => openWikiArticle.set("machines")}>Read more</button>
            </div>
          </section>
        {/each}
      </div>
    {/if}
  </div>
</div>

{#snippet plain(text: string)}<span class="min-w-0">{text}</span>{/snippet}
{#snippet addr(text: string)}<CopyLine {text} label="Copy the address" class="-ml-3" />{/snippet}
{#snippet row(label: string, value: typeof plain, text: string)}
  <div class="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
    <span class="w-36 shrink-0 text-txtsecondary">{label}</span>
    {@render value(text)}
  </div>
{/snippet}

<!-- What is in it and what it is doing. `old`: as it was when last seen. -->
{#snippet holds(info: MachineInfo | undefined, about: string, old = false)}
  <div class="mt-3 grid max-w-3xl grid-cols-2 gap-x-8 gap-y-3 snug:grid-cols-1 {old ? 'opacity-60' : ''}">
    {#each info?.gpus ?? [] as g, i (i)}{@render bar(g.name || "GPU", g.usedMB, g.totalMB)}{/each}
    {#if info?.ramTotalMB}{@render bar("RAM", info.ramUsedMB, info.ramTotalMB)}{/if}
  </div>
  <div class="mt-3">
    {#if about}{@render row("System", plain, about)}{/if}
    {#if info}{@render row("Running", plain, info.running.map((r) => r.name || r.id).join(", ") || "Nothing")}{/if}
  </div>
{/snippet}
{#snippet bar(name: string, usedMB: number, totalMB: number)}
  <div class="min-w-0 text-sm">
    <div class="mb-1.5 flex gap-3">
      <span class="min-w-0 truncate text-txtsecondary">{name}</span>
      <span class="ml-auto shrink-0">{(usedMB / 1024).toFixed(1)} of {gbText(totalMB / 1024)}</span>
    </div>
    <MemoryBar height={6} totalGB={totalMB / 1024} label={`${name}: ${gbText(usedMB / 1024)} of ${gbText(totalMB / 1024)} used`} segments={[{ gb: usedMB / 1024, color: "var(--color-seg-work)" }]} />
  </div>
{/snippet}

{#if $addingMachine}<AddMachine onclose={() => addingMachine.set(false)} />{/if}
{#if renaming}
  <Dialog title={`Rename ${renaming.name}`} width={26} onclose={() => (renaming = null)}>
    <!-- svelte-ignore a11y_autofocus -->
    <input autofocus maxlength="40" aria-label="Name" class="h-10 w-full rounded-xl bg-field px-3 text-sm focus:outline-none focus-visible:ring-2 focus-visible:ring-primary" bind:value={newName} onkeydown={(e) => e.key === "Enter" && void rename()} />
    <p class="mt-2 text-label text-txtsecondary">The name is part of its address for apps, so apps that use it need the new one. It changes on this machine only.</p>
    {#snippet foot()}
      <button type="button" class="btn" onclick={() => (renaming = null)}>Cancel</button>
      <button type="button" class="btn btn--primary" disabled={!newName.trim()} onclick={() => void rename()}>Rename</button>
    {/snippet}
  </Dialog>
{/if}
