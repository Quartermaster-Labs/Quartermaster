<script lang="ts">
  import { onMount } from "svelte";
  import Router from "svelte-spa-router";
  import LoadFailures from "./components/LoadFailures.svelte";
  import Sidebar from "./components/Sidebar.svelte";
  import ConfirmHost from "./components/ConfirmHost.svelte";
  import WhatsNewModal from "./components/WhatsNewModal.svelte";
  import WebPickerHost from "./components/WebPickerHost.svelte";
  import TitleBar from "./components/TitleBar.svelte";
  import Home from "./routes/Home.svelte";
  import ModelPage from "./routes/ModelPage.svelte";
  import Models from "./routes/Models.svelte";
  import Browse from "./routes/Browse.svelte";
  import Observe from "./routes/Observe.svelte";
  import PlaygroundStub from "./routes/PlaygroundStub.svelte";
  import PlaygroundApp from "./routes/PlaygroundApp.svelte";
  import ApiKeys from "./routes/ApiKeys.svelte";
  import Machines from "./routes/Machines.svelte";
  import { enableAPIEvents } from "./stores/api";
  import { refreshInferenceKey } from "./lib/inferenceAuth";
  import { startPerfPolling } from "./stores/perf";
  import { initScreenWidth, initSystemThemeListener, isDarkMode, appTitle, connectionState } from "./stores/theme";
  import { room } from "./lib/room";
  import { currentRoute } from "./stores/route";
  import { playgroundPort } from "./stores/playgroundAuth";
  import { get } from "svelte/store";
  import { appTabs, activeTabId, setTabRow, setTabState, showDashboard } from "./stores/appTabs";
  import { dragWindowNow, isNative, openExternal, toggleMaximize } from "./lib/native";

  // The playground is now a separate app served on its own port. /api/mode tells
  // us which one to render: the operator dashboard or the standalone playground.
  let mode = $state<"loading" | "dashboard" | "playground">("loading");

  // Playground moved to its own port; the dashboard /test route is just a stub
  // that points users to it (the sidebar links out directly).
  const routes = {
    "/": Home,
    "/model/:id": ModelPage,
    "/model/:id/:tab": ModelPage,
    "/models": Models,
    "/models/:category": Models,
    "/browse": Browse,
    "/observe": Observe,
    "/logs": Observe,
    "/activity": Observe,
    "/performance": Observe,
    "/test": PlaygroundStub,
    "/api-keys": ApiKeys,
    "/machines": Machines,
    "*": Home,
  };

  function handleRouteLoaded(event: { detail: { route: string | RegExp } }) {
    const route = event.detail.route;
    currentRoute.set(typeof route === "string" ? route : "/");
  }

  $effect(() => {
    document.documentElement.setAttribute("data-theme", $isDarkMode ? "dark" : "light");
  });

  // Dashboard only: the playground owns its own tab title (see PlaygroundApp).
  // This effect re-runs on every connection change, so without the mode guard it
  // would overwrite the playground's title a moment after mount, as soon as the
  // event stream connected. While mode is still "loading" nobody writes, so a
  // playground tab never flashes the dashboard title.
  $effect(() => {
    if (mode !== "dashboard") return;
    const icon = $connectionState === "connecting" ? "\u{1F7E1}" : $connectionState === "connected" ? "\u{1F7E2}" : "\u{1F534}";
    document.title = `${icon} ${$appTitle}`;
  });

  // The origin every tab frame lives on. Used to authenticate their messages:
  // a postMessage carries whatever the sender chose, and one of the two things
  // they can ask for -- open this URL in the system browser -- is a shell
  // execution path. (The Go side validates the scheme too; this is the first of
  // the two gates, not the only one.)
  const playgroundOrigin = $derived(
    $playgroundPort ? `${window.location.protocol}//${window.location.hostname}:${$playgroundPort}` : "",
  );

  // The tab frames' half of this wire is lib/embed.ts. They report a label and a
  // busy flag because cross-origin means the strip can read neither from them.
  $effect(() => {
    const origin = playgroundOrigin;
    if (!origin) return;
    const onMessage = (e: MessageEvent) => {
      if (e.origin !== origin) return;
      const d = e.data as { type?: string; tab?: string; label?: string; busy?: boolean; url?: string; left?: number; height?: number; width?: number; act?: string } | null;
      if (!d || typeof d !== "object" || typeof d.tab !== "string") return;
      // A message naming a tab we do not have is stale (a frame unloading after
      // its close) or forged; either way there is nothing to apply it to.
      // get(), not $appTabs: reading the store here would make the effect depend
      // on it, so every label and busy flip would tear the listener down and
      // re-add it -- and a message landing in that gap would be lost.
      if (!get(appTabs).some((t) => t.id === d.tab)) return;
      if (d.type === "qm-tab-state") setTabState(d.tab, String(d.label ?? ""), !!d.busy);
      else if (d.type === "qm-tab-external" && typeof d.url === "string") openExternal(d.url);
      else if (d.type === "qm-tab-row" && Number.isFinite(d.left) && Number.isFinite(d.height) && d.width! > 0) {
        // A frame fills the window, so the two widths say how much larger its
        // pixels are here. Chromium enlarges a frame by this page's `zoom`; asking
        // the widths instead of assuming it holds in any engine.
        const k = window.innerWidth / d.width!;
        setTabRow(d.tab, { left: d.left! * k, height: d.height! * k });
      }
      else if (d.type === "qm-tab-window") {
        if (d.act === "home") showDashboard();
        else if (d.act === "maximize") toggleMaximize();
        else if (d.act === "drag") dragWindowNow();
      }
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  });

  onMount(() => {
    const cleanupScreenWidth = initScreenWidth();
    const cleanupSystemTheme = initSystemThemeListener();
    enableAPIEvents(true);
    refreshInferenceKey(); // auto-attach a key to Playground inference when keys are on
    // Perf polling starts once /api/mode says "dashboard" (see below), never
    // before: /api/performance is admin-only, so a playground opened from
    // another machine got a 403 and a WARN log line every 2 seconds.
    let cleanupPerf = () => {};
    let disposed = false;

    // Decide which app this port serves.
    (async () => {
      try {
        // Timed out rather than left open-ended: this fetch is the only thing
        // standing between "loading" and a rendered page, and "loading" draws
        // nothing but the title bar. A request that hangs -- a server still
        // busy with its first-run scan, a listener that accepted and then
        // stalled -- would otherwise leave a permanently blank window. The
        // catch below already has the right answer for not knowing.
        const r = await fetch("/api/mode", { signal: AbortSignal.timeout(8000) });
        const j = await r.json();
        playgroundPort.set(j.playgroundPort ?? "");
        mode = j.playground ? "playground" : "dashboard";
      } catch {
        mode = "dashboard";
      }
      if (mode === "dashboard" && !disposed) cleanupPerf = startPerfPolling();
    })();

    return () => {
      cleanupScreenWidth();
      cleanupSystemTheme();
      enableAPIEvents(false);
      disposed = true;
      cleanupPerf();
    };
  });
</script>

<!-- One dialog host per app root; askConfirm() from anywhere renders here. -->
<ConfirmHost />
<!-- Browse buttons fall back here when no native dialog can reach this browser. -->
<WebPickerHost />

<!-- Drawn OVER the window's first row, and outside the mode switch: loading, the
     playground login and the playground shell are all states the window can be
     closed from. It renders nothing in a browser tab. -->
<TitleBar home={mode === "dashboard"} />

{#if mode === "playground"}
  <PlaygroundApp />
{:else if mode === "dashboard"}
  <!-- Release notes popup; opened via the whatsNewOpen store. -->
  <WhatsNewModal />
  <!-- Hidden rather than unmounted while a tab is in front: the dashboard holds
       router state, the open log stream and the metrics history, and rebuilding
       all of it on every tab switch would make the strip feel like navigation
       instead of like tabs. -->
  <div class="flex h-screen bg-background" style:display={$activeTabId ? "none" : null}>
    <Sidebar />
    <!-- Each page brings its own header and scrolls its own content. -->
    <main use:room class="flex min-w-0 flex-1 flex-col overflow-hidden border-l border-border {isNative ? 'pt-11' : ''}">
      <LoadFailures />
      <div class="min-h-0 flex-1"><Router {routes} on:routeLoaded={handleRouteLoaded} /></div>
    </main>
  </div>
{:else}
  <div class="h-screen bg-background"></div>
{/if}

<!-- Tab frames. Kept MOUNTED whichever one is in front, which is the whole
     reason a tab is a frame and not a route: a turn in flight is a streaming
     fetch owned by that document, so unmounting the background tab -- or
     navigating the single webview away from it -- would abort the generation.
     Outside the mode switch so a frame survives anything the shell does.

     `allow` is not optional. A cross-origin frame is denied microphone and
     clipboard by default, which would break recording in the speech and audio
     tabs and every copy button in chat, silently and only inside the app.

     `bg-background` is on the FRAME ELEMENT, not just inside the frame: a fresh
     iframe paints the UA white until its document has content, so without this
     opening a tab flashes white before the playground's own canvas appears.
     The document's half of the same problem is handled inline in index.html. -->
{#each $appTabs as tab (tab.id)}
  <iframe
    src={tab.url}
    title={tab.label}
    class="block h-screen w-full border-0 bg-background"
    allow="microphone; clipboard-read; clipboard-write; autoplay"
    style:display={$activeTabId === tab.id ? null : "none"}
  ></iframe>
{/each}
