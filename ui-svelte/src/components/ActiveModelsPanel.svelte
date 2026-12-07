<script lang="ts">
  import { tip } from "../lib/tooltip";
  import { get } from "svelte/store";
  import { slide } from "svelte/transition";
  import { SvelteSet } from "svelte/reactivity";
  import { push } from "svelte-spa-router";
  import { models, unloadSingleModel, loadModel, getModelConfig, type ModelConfig } from "../stores/api";
  import { persistentStore } from "../stores/persistent";
  import { playgroundPort } from "../stores/playgroundAuth";
  import { isNative } from "../lib/native";
  import { openTab } from "../stores/appTabs";
  import { prettifyModelName, modelCategory, modelWeightGB, playgroundTarget, type ModelCategory } from "../lib/modelUtils";
  import { Settings, Square, Image, Film, MessageCircle, HelpCircle, ChevronRight, Copy, Check, AlertTriangle, RotateCw } from "lucide-svelte";
  import type { Model } from "../lib/types";
  import ModelConfigModal from "./ModelConfigModal.svelte";
  import InferenceFeedback from "./InferenceFeedback.svelte";

  // category "all" (dashboard) shows every live model; a specific category
  // (Models page) scopes to that tab. Staging (pre-load editing) is driven by the
  // page's card grid — this panel just renders whatever is live.
  let { category = "all" as ModelCategory | "all" }: { category?: ModelCategory | "all" } = $props();

  const showIdorNameStore = persistentStore<"id" | "name">("showIdorName", "name");

  // Per-model config editor (cogwheel) state.
  let configModelId = $state<string | null>(null);
  let configOpenFor = $state("");
  let configOpen = $state(false);
  // Rows of fires in the feedback box (InferenceFeedback binds it); 2+ grows the band.
  let fireRows = $state(1);
  function openConfig(family: string, openFor = ""): void {
    configModelId = family;
    configOpenFor = openFor || family;
    configOpen = true;
  }
  function closeConfig(): void {
    configOpen = false;
    configs = {}; // drop the id-keyed cache so edited params refetch
  }

  // The collapsed "Running arguments" section at the foot of each card expands
  // into the argv the process ACTUALLY spawned with (m.runningCmd; the config
  // cmd is the fallback until it reports ready), with a copy button. Parsed
  // fields above answer the common questions; this is for reading or pasting
  // the whole line.
  let copiedId = $state("");
  let copyTimer: ReturnType<typeof setTimeout> | null = null;
  async function copyArgs(id: string, cmd: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(cmd);
      copiedId = id;
      if (copyTimer) clearTimeout(copyTimer);
      copyTimer = setTimeout(() => (copiedId = ""), 1200);
    } catch {
      // clipboard blocked (insecure context) - nothing useful to show
    }
  }

  function isLive(m: Model): boolean {
    return m.state === "ready" || m.state === "starting" || m.state === "stopping";
  }

  // The live members shown up top (each gets a mini-settings block + feedback).
  const liveMembers = $derived(
    $models.filter(
      (m) => !m.peerID && isLive(m) && (category === "all" || modelCategory(m) === category),
    ),
  );

  // Two models fit in VRAM often enough (a small vision or embedding model beside
  // an LLM), and stacking both param blocks in one scrolling column buried the
  // second one. One at a time, selected by a tab strip - the same idiom the pages
  // use, on the same h-10 row unit.
  const ordered = $derived(
    liveMembers.slice().sort((a, b) => modelWeightGB(b) - modelWeightGB(a) || a.id.localeCompare(b.id)),
  );
  // Models mid-reload from the demotion warning. Unload blocks until the process
  // is gone, so the load that follows is placed against the freed VRAM and the
  // server's held-back amount (vramdemotion.go).
  const reloading = new SvelteSet<string>();
  async function reloadModel(id: string): Promise<void> {
    reloading.add(id);
    try {
      await unloadSingleModel(id);
      await loadModel(id);
    } catch {
      // Both helpers log; the card's state dot shows where it ended up.
    } finally {
      reloading.delete(id);
    }
  }

  let selId = $state("");
  const shown = $derived.by(() => {
    if (ordered.length <= 1) return ordered;
    // Falls back to the biggest whenever the selection is stale - the selected
    // model unloaded, or nothing has been picked yet.
    return [ordered.find((m) => m.id === selId) ?? ordered[0]];
  });

  // --- Active model launch params (fetched per member) ---
  let configs = $state<Record<string, ModelConfig>>({});
  $effect(() => {
    for (const m of liveMembers) {
      if (configs[m.id]) continue;
      getModelConfig(m.id)
        .then((c) => (configs = { ...configs, [m.id]: c }))
        .catch(() => {});
    }
  });

  // See playgroundTarget in modelUtils: category -> tab + button label, or null
  // for models with no interactive UI (embed/segment/3D/rerankers).
  function playable(m: Model): boolean {
    return playgroundTarget(m) !== null;
  }
  function playgroundTab(m: Model): string {
    return playgroundTarget(m)?.tab ?? "chat";
  }
  function playLabel(m: Model): string {
    return playgroundTarget(m)?.label ?? "Chat";
  }
  // Playground is a separate app on its own port — open it with model + tab.
  function chatWith(m: Model): void {
    const tab = playgroundTab(m);
    const port = get(playgroundPort);
    if (!port) {
      push("/test");
      return;
    }
    const u = `${window.location.protocol}//${window.location.hostname}:${port}/ui/?model=${encodeURIComponent(m.id)}&tab=${tab}`;
    // In the app window this is a tab, not a trip to the system browser --
    // window.open is routed to openExternal there (lib/native.ts).
    if (isNative) {
      openTab(u);
      return;
    }
    window.open(u, "_blank", "noopener");
  }

  // Pull effective launch flags straight off the run command.
  const FLAG_MAP: Record<string, string> = {
    "-c": "ctx",
    "--ctx-size": "ctx",
    "-ngl": "ngl",
    "--n-gpu-layers": "ngl",
    "--n-cpu-moe": "cpuMoe",
    "-ctk": "kvK",
    "--cache-type-k": "kvK",
    "-ctv": "kvV",
    "--cache-type-v": "kvV",
    "--spec-type": "spec",
    "--reasoning-format": "reasoningFmt",
    "--reasoning": "reasoning",
    "--steps": "steps",
    "--cfg-scale": "cfg",
    "--sampling-method": "sampler",
    "--width": "width",
    "--height": "height",
  };
  function parseFlags(cmd: string): Record<string, string> {
    const out: Record<string, string> = {};
    const toks = cmd.split(/\s+/).filter(Boolean);
    for (let i = 0; i < toks.length; i++) {
      const key = FLAG_MAP[toks[i]];
      if (key && i + 1 < toks.length) out[key] = toks[i + 1];
    }
    return out;
  }
  function specList(cmd: string): string {
    const toks = cmd.split(/\s+/).filter(Boolean);
    const specs: string[] = [];
    for (let i = 0; i < toks.length - 1; i++) {
      if (toks[i] === "--spec-type") specs.push(toks[i + 1]);
    }
    return specs.length ? specs.join(" + ") : "none";
  }
  function reasonDefault(f: Record<string, string>): string {
    return f.reasoning === "off" ? "off" : f.reasoningFmt || "auto";
  }
  function nglDisplay(ngl: string | undefined, blocks: number): string {
    if (ngl == null) return "-";
    const n = Number(ngl);
    if (!blocks || !Number.isFinite(n)) return ngl;
    return `${Math.min(n, blocks)}/${blocks}`;
  }

  function display(m: Model): string {
    return $showIdorNameStore === "id" ? m.id : prettifyModelName(m.name || m.id);
  }
  function dotClass(state: string): string {
    if (state === "ready") return "bg-success";
    if (state === "starting") return "bg-warning animate-pulse";
    if (state === "stopping") return "bg-error animate-pulse";
    return "bg-txtsecondary";
  }
</script>

{#snippet hint(text: string)}
  <!-- lucide glyph rather than a hand-drawn "?" bubble: the old one needed a
       sub-11px font to fit its circle, which no longer exists in the scale. -->
  <span class="inline-flex shrink-0 text-txtsecondary cursor-help hover:text-txtmain" use:tip={text} aria-label={text}>
    <HelpCircle size={12} />
  </span>
{/snippet}
{#snippet roField(label: string, value: string, help: string, cls = "")}
  <div class={cls}>
    <div class="text-txtsecondary uppercase tracking-wide flex items-center gap-1">{label} {@render hint(help)}</div>
    <div class="font-mono text-txtmain tabular-nums pt-1.5 break-all">{value}</div>
  </div>
{/snippet}

{#if liveMembers.length > 0}
  <!-- h-96 once the fires need a second row (7+ parallel slots): the extra
       height all goes to the fires, so each stays ~14 dot rows tall, room for
       its 3x5 slot digit. 1-6 slots keep the shorter band. -->
  <div class="shrink-0 min-h-[14rem] transition-[height] duration-300 {fireRows > 1 ? 'h-96' : 'h-72'}" transition:slide={{ duration: 250 }}>
    <!-- No card: this is a BAND on a full-bleed page, so it spans the width and
         is closed off by the next band's hairline rather than by its own border.
         Two parts, because staging params and live feedback are the same "what
         is running right now" surface - a divider between them, not a gap.
         40/60: the feedback side holds one fire per parallel slot, up to six
         across, and the card's fields fit two rows in 40% from xl up.
         minmax(0, …) so a long unbroken string cannot push the split. -->
    <div class="bg-surface h-full grid grid-cols-1 lg:grid-cols-[minmax(0,2fr)_minmax(0,3fr)] divide-y lg:divide-y-0 lg:divide-x divide-card-border-inner">
      <!-- Active model settings -->
      <div class="h-full min-h-0 flex flex-col">
        {#if ordered.length > 1}
          <div class="flex items-stretch gap-x-1 px-3 h-10 shrink-0 border-b border-card-border-inner overflow-x-auto pretty-scroll">
            {#each ordered as m (m.id)}
              {@const active = shown[0]?.id === m.id}
              <button
                class="inline-flex items-center gap-1.5 px-2 -mb-px shrink-0 border-b-2 font-mono text-micro transition-colors {active
                  ? 'border-primary text-txtmain'
                  : 'border-transparent text-txtsecondary hover:text-txtmain'}"
                onclick={() => (selId = m.id)}
                use:tip={m.id}
              >
                <span class="inline-block w-2 h-2 rounded-full shrink-0 {dotClass(m.state)}"></span>
                <span class="truncate max-w-[10rem]">{prettifyModelName(m.name || m.id)}</span>
              </button>
            {/each}
          </div>
        {/if}
        <div class="flex-1 min-h-0 overflow-auto pretty-scroll p-4">
        {#each shown as m (m.id)}
          {@const cfg = configs[m.id]}
          <!-- A running model keeps serving under the args it SPAWNED with, so show
               m.runningCmd (actual launched argv) rather than the pending config. -->
          {@const effCmd = m.runningCmd || cfg?.cmd || ""}
          {@const flags = effCmd ? parseFlags(effCmd) : {}}
          <div class="mb-3 last:mb-0">
            <div class="flex items-center gap-2">
              <span class="inline-block w-2.5 h-2.5 rounded-full {dotClass(m.state)}"></span>
              <span class="text-micro font-medium uppercase tracking-wide text-txtsecondary">{m.state}</span>
              <div class="ml-auto flex items-center gap-1.5">
                <button
                  class="inline-flex items-center justify-center p-1.5 rounded-md border border-card-border text-txtsecondary hover:text-txtmain hover:bg-background transition-colors"
                  onclick={() => openConfig(m.id)}
                  aria-label="Edit parameters"
                  use:tip={"Edit parameters / variants"}
                >
                  <Settings size={16} />
                </button>
                {#if playable(m)}
                  <button
                    class="btn btn--sm py-1.5 inline-flex items-center gap-1.5"
                    onclick={() => chatWith(m)}
                    use:tip={`Open this model in the ${playgroundTab(m)} playground`}
                  >
                    {#if playgroundTab(m) === "video"}
                      <Film size={13} class="shrink-0" />
                    {:else if playgroundTab(m) === "images"}
                      <Image size={13} class="shrink-0" />
                    {:else}
                      <MessageCircle size={13} class="shrink-0" />
                    {/if}
                    {playLabel(m)}
                  </button>
                {/if}
                <button
                  class="btn btn--sm btn--danger-hover py-1.5 inline-flex items-center gap-1.5"
                  onclick={() => unloadSingleModel(m.id)}
                  disabled={m.state === "stopping"}
                >
                  <Square size={12} class="shrink-0" fill="currentColor" />
                  Unload
                </button>
              </div>
            </div>
            <!-- The card's title. Was mono + uppercase + tracking-widest in a
                 secondary colour, i.e. the three least readable settings at once
                 on the one string that identifies what's running. -->
            <div class="mt-1.5 font-mono text-base font-medium text-txtmain break-words" use:tip={m.id}>{display(m)}</div>

            {#if m.demotedMB}
              <!-- Windows parked part of this load in system memory although VRAM
                   read free (server vramdemotion.go). Nothing else on the card
                   shows it: the model answers, just several times slower once the
                   context is long. The server already holds that much back for
                   the next load, so a reload is the fix. Except for a pinned
                   placement with a chosen context (demotedFixed): QM launched it
                   over the card as written, so a reload repeats it. -->
              <div class="mt-2 flex items-start gap-2 rounded-md border border-warning/40 bg-warning/10 px-2.5 py-2 text-label text-txtmain">
                <AlertTriangle size={14} class="shrink-0 mt-0.5 text-warning" />
                <span class="flex-1">
                  {(m.demotedMB / 1024).toFixed(1)} GB of this model loaded into system memory instead of VRAM, so long
                  prompts will decode several times slower.
                  {#if m.demotedFixed}
                    Its placement and context are both pinned and need more than the card has, so a reload spills the same
                    way. Lower the context or the parallel slots, or leave the placement to QM.
                  {:else}
                    Reloading places it with that much less VRAM.
                  {/if}
                </span>
                {#if !m.demotedFixed}
                  <button
                    class="btn btn--sm py-1 inline-flex items-center gap-1.5 shrink-0"
                    onclick={() => reloadModel(m.id)}
                    disabled={reloading.has(m.id)}
                  >
                    <RotateCw size={12} class="shrink-0 {reloading.has(m.id) ? 'animate-spin' : ''}" />
                    Reload
                  </button>
                {/if}
              </div>
            {/if}

            {#if cfg?.isImage}
              <div class="mt-2 grid grid-cols-3 gap-x-3 gap-y-2 text-label">
                {@render roField("Steps", flags.steps ?? "-", "Sampling steps per image (--steps). More = slower, usually higher quality. Distilled/Turbo models want few (4–8).")}
                {@render roField("CFG", flags.cfg ?? "-", "Classifier-free guidance scale (--cfg-scale). Turbo/distilled models REQUIRE 1.0 - higher blurs. Standard models use ~7.")}
                {@render roField("Sampler", flags.sampler ?? "-", "Sampling method (--sampling-method). euler / euler_a are safe defaults; lcm pairs with low-step distilled models.")}
                {@render roField("Width", flags.width ?? "-", "Default image width in px (--width). Per-request width still overrides this.")}
                {@render roField("Height", flags.height ?? "-", "Default image height in px (--height). Per-request height still overrides this.")}
                {@render roField("CPU offload", effCmd.includes("--offload-to-cpu") ? "on" : "off", "Page diffusion weights to RAM (--offload-to-cpu): saves VRAM, slower per step.")}
              </div>
            {:else if cfg}
              <!-- Four across on a wide half, KV pair side by side and Spec on two
                   cells: seven fields in two rows, so the band's fixed height holds
                   them and the launch-command toggle without a scrollbar, even
                   with the model tab strip on top. -->
              <div class="mt-2 grid grid-cols-3 xl:grid-cols-4 gap-x-3 gap-y-2 text-label">
                {@render roField("Ctx", flags.ctx ?? "-", "Context window (tokens) this model loaded with (-c), as sized by the autogen sizer to fit free VRAM.")}
                {@render roField("GPU layers", nglDisplay(flags.ngl, cfg.blockCount ?? 0), "Layers resident on the GPU (-ngl), as chosen by the sizer for the current plan.")}
                {@render roField("KV K", flags.kvK ?? "-", "Quantization of the attention key cache (-ctk). Lower bits = less VRAM, slightly less accuracy.")}
                {@render roField("KV V", flags.kvV ?? "-", "Quantization of the attention value cache (-ctv). Lower bits = less VRAM.")}
                {@render roField("CPU MoE", flags.cpuMoe ?? "-", "Expert layers offloaded to the CPU (--n-cpu-moe) for MoE models.")}
                {@render roField("Spec", specList(effCmd), "Speculative decoding chain (--spec-type), one entry per backend. none = disabled.", "xl:col-span-2")}
                {@render roField("Reasoning", reasonDefault(flags), "How the model's chain-of-thought is parsed (--reasoning-format). auto = llama.cpp detects it; off = reasoning disabled.")}
              </div>
            {/if}

            {#if effCmd}
              <!-- Collapsed by default: the parsed fields above answer the common
                   questions, this is for reading or pasting the whole line. The
                   label keeps the two sources apart - m.runningCmd is what the
                   process spawned with, the config cmd only stands in until it
                   reports ready. -->
              <details class="mt-2 group/args">
                <summary
                  class="inline-flex items-center gap-1.5 text-micro font-medium uppercase tracking-wide text-txtsecondary cursor-pointer select-none hover:text-txtmain transition-colors"
                >
                  <ChevronRight class="w-3 h-3 shrink-0 opacity-60 transition-transform group-open/args:rotate-90" />
                  {m.runningCmd ? "Running arguments" : "Configured command"}
                </summary>
                <div class="mt-1 relative">
                  <button
                    class="absolute right-2 top-2 inline-flex items-center justify-center p-1 rounded border border-card-border bg-background text-txtsecondary hover:text-txtmain hover:bg-surface transition-colors"
                    onclick={() => copyArgs(m.id, effCmd)}
                    aria-label="Copy running arguments"
                    use:tip={copiedId === m.id ? "Copied" : "Copy to clipboard"}
                  >
                    {#if copiedId === m.id}<Check size={13} class="text-success" />{:else}<Copy size={13} />{/if}
                  </button>
                  <pre class="well whitespace-pre-wrap break-all font-mono text-micro text-txtsecondary pr-9">{effCmd}</pre>
                </div>
              </details>
            {/if}
          </div>
        {/each}
        </div>
      </div>

      <!-- Live inference feedback -->
      <div class="h-full min-h-0 p-4">
        <InferenceFeedback models={liveMembers} bind:fireRows />
      </div>
    </div>
  </div>
{/if}

<ModelConfigModal modelId={configModelId} openForId={configOpenFor} open={configOpen} onclose={closeConfig} />
