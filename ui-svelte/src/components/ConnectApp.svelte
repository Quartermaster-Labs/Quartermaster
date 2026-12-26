<script lang="ts">
  // How another program uses this model: the address, the name, the key, and
  // settings to paste for the usual coding agents.
  import { Check, Copy } from "lucide-svelte";
  import { push } from "svelte-spa-router";
  import { getConnect, getKeys, maskKey, pickCode, type Connect, type ConnectCode, type ConnectStep } from "../lib/connect";
  import { copyText } from "../lib/copy";
  import { isPrivate, isTailscale } from "../lib/machines";
  import { tip } from "../lib/tooltip";
  import type { ApiKey } from "../lib/types";
  import Dialog from "./Dialog.svelte";
  import Select from "./Select.svelte";

  let { model, onclose }: { model: string; onclose: () => void } = $props();

  let info = $state<Connect | undefined>();
  let failed = $state("");
  let keys = $state<ApiKey[] | undefined>();
  let keyName = $state("");
  $effect(() => {
    getConnect(model).then((c) => {
      info = c;
      if (c.needsKey) void getKeys(c.id).then((k) => ((keys = k), (keyName = k[0]?.name ?? "")), () => (keys = []));
    }, (e: Error) => (failed = e.message));
  });
  const key = $derived(keys?.find((k) => k.name === keyName)?.key ?? "");

  const ANY = "any";
  let tab = $state(ANY);
  const app = $derived(info?.apps.find((a) => a.id === tab));
  const tabs = $derived(info?.apps.length ? [{ id: ANY, label: "Any app" }, ...info.apps.map((a) => ({ id: a.id, label: a.name }))] : undefined);

  const windows = /Win/.test(navigator.userAgent);
  let picked = $state<Record<string, number>>({});
  const codeOf = (s: ConnectStep, at: string): number => picked[at] ?? pickCode(s.codes, windows);

  // On screen the key is masked; what is copied has it whole.
  const shown = (t: string): string => (key && info ? t.replaceAll(info.keyPlaceholder, maskKey(key)) : t);
  const whole = (t: string): string => (key && info ? t.replaceAll(info.keyPlaceholder, key) : t);

  let copied = $state("");
  async function copy(text: string, what: string): Promise<void> {
    if (!(await copyText(whole(text)))) return;
    copied = what;
    setTimeout(() => copied === what && (copied = ""), 1400);
  }
  function newKey(): void {
    onclose();
    void push("/api-keys");
  }
</script>

{#snippet copyButton(text: string, what: string)}
  <button type="button" class="icon-btn shrink-0" aria-label={`Copy ${what}`} use:tip={copied === what ? "Copied" : "Copy"} onclick={() => void copy(text, what)}>
    {#if copied === what}<Check size={16} class="text-primary" />{:else}<Copy size={16} />{/if}
  </button>
{/snippet}

{#snippet line(label: string, value: string, note = "")}
  <div class="flex min-h-9 items-center gap-3 tight:flex-wrap tight:gap-y-0">
    <span class="w-28 shrink-0 text-txtsecondary tight:w-full">{label}</span>
    <span class="min-w-0 break-all font-mono text-[0.8125rem]">{value}{#if note}<span class="ml-2 break-normal font-sans text-txtsecondary">{note}</span>{/if}</span>
    <span class="ml-auto shrink-0">{@render copyButton(value, label.toLowerCase())}</span>
  </div>
{/snippet}

{#snippet keyLine()}
  {#if info?.needsKey}
    <div class="flex min-h-9 items-center gap-3 tight:flex-wrap tight:gap-y-0">
      <span class="w-28 shrink-0 text-txtsecondary tight:w-full">API key</span>
      {#if keys?.length}
        <Select class="w-44" value={keyName} options={keys.map((k) => ({ value: k.name, label: k.name }))} ariaLabel="API key" onchange={(v) => (keyName = v)} />
        <span class="min-w-0 truncate font-mono text-[0.8125rem] text-txtsecondary">{maskKey(key)}</span>
        <span class="ml-auto shrink-0">{@render copyButton(info.keyPlaceholder, "the key")}</span>
      {:else if keys}
        <span class="min-w-0">You need one that may use this model. <button type="button" class="text-primary hover:underline" onclick={newKey}>API keys</button></span>
      {/if}
    </div>
  {/if}
{/snippet}

{#snippet block(c: ConnectCode, what: string)}
  <div class="flex items-start rounded-xl bg-field">
    <pre class="pretty-scroll max-h-[24rem] min-w-0 flex-1 overflow-y-auto whitespace-pre-wrap py-3 pl-4 font-mono text-xs leading-5 [overflow-wrap:anywhere]">{shown(c.code)}</pre>
    <div class="p-1.5">{@render copyButton(c.code, what)}</div>
  </div>
{/snippet}

{#snippet step(s: ConnectStep, at: string)}
  {@const n = codeOf(s, at)}
  <div class="mt-4">
    {#if s.file}<p>{s.text}</p>{/if}
    {#if s.file || s.codes.length > 1}
      <div class="mt-1.5 flex min-h-8 flex-wrap items-center gap-x-3 gap-y-1">
        {#if s.file}<span class="font-mono text-[0.8125rem] text-txtsecondary">{s.file}</span>{:else}<p class="min-w-60 flex-1">{s.text}</p>{/if}
        {#if s.codes.length > 1}
          <div class="seg ml-auto !bg-field" role="group" aria-label="Which one">
            {#each s.codes as c, i (c.name)}<button type="button" aria-pressed={i === n} onclick={() => (picked[at] = i)}>{c.name}</button>{/each}
          </div>
        {/if}
      </div>
    {/if}
    {#if !s.file && s.codes.length < 2}<p>{s.text}</p>{/if}
    <div class="mt-1.5">{@render block(s.codes[n], `${at} code`)}</div>
  </div>
{/snippet}

<Dialog title="Connect an app" {onclose} width={info?.apps.length ? 54 : 40} height={info?.apps.length ? 40 : undefined} {tabs} bind:tab sideWidth={11}>
  {#if failed}
    <p class="text-txtsecondary">{failed}</p>
  {:else if !info}
    <p class="min-h-40 text-txtsecondary">Reading the address</p>
  {:else if app}
    <h2 class="qm-dlg-title mb-2">{app.name}</h2>
    {#if app.note}<p class="cfg-warn">{app.note}</p>{/if}
    {@render keyLine()}
    {#each app.steps as s, i (i)}{@render step(s, `${app.id} ${i + 1}`)}{/each}
  {:else}
    {#if tabs}<h2 class="qm-dlg-title mb-2">Any app</h2>{/if}
    <p class="mb-2">
      {#if info.kind.id === "chat"}Works with every app that takes an OpenAI-compatible server. Paste these into its settings.{:else}This model does {info.kind.label}. It answers at one address:{/if}
    </p>
    {#if info.kind.id === "chat"}
      {@render line("Base URL", info.base)}
    {:else}
      {@render line("Address", info.root + info.kind.endpoint)}
    {/if}
    {@render line("Model", info.model)}
    {@render keyLine()}
    {#if info.ctx}{@render line("Context size", String(info.ctx), info.slots ? `tokens, for each of ${info.slots} conversations at once` : "tokens")}{/if}
    {#if info.kind.id === "chat"}{@render line("Anthropic API", info.root, "for apps that ask for an Anthropic address")}{/if}
    {#if info.own}{@render line("Its own address", info.own, "serves this model alone")}{/if}
    {#if !info.needsKey}<p class="mt-1.5 text-txtsecondary">No API key is needed. If the app insists on one, type anything.</p>{/if}

    {#if info.elsewhere?.length}
      <h3 class="mt-5 font-semibold">From another computer</h3>
      {#each info.elsewhere as a (a)}
        {@const host = a.replace(/^https?:\/\//, "")}
        {@render line(isTailscale(host) ? "Tailscale" : isPrivate(host) ? "Your network" : "Other network", a)}
      {/each}
    {/if}

    {#if info.test}
      <h3 class="mt-5 font-semibold">Test</h3>
      <div class="-mt-3">{@render step(info.test, "test")}</div>
    {/if}

    <h3 class="mt-5 font-semibold">Let an agent set itself up</h3>
    <p class="mb-1.5 mt-1">Paste this to it. The page there tells it all of the above, with settings for the usual apps.</p>
    {@render block({ lang: "text", code: `Read ${info.root}/llms.txt?model=${encodeURIComponent(info.id)} and set yourself up to use that model.` }, "the request")}
  {/if}
</Dialog>
