<script lang="ts">
  import { observeTab, observeWindowIdx, OBSERVE_WINDOWS, type ObserveTab } from "../stores/observe";
  import { currentRoute } from "../stores/route";
  import PageTabs from "../components/PageTabs.svelte";
  import PageTop from "../components/PageTop.svelte";
  import Activity from "./Activity.svelte";
  import LogViewer from "./LogViewer.svelte";
  import Performance from "./Performance.svelte";
  import Context from "./Context.svelte";

  const tabs: { id: ObserveTab; label: string }[] = [
    { id: "activity", label: "Requests" },
    { id: "logs", label: "Log" },
    { id: "performance", label: "Machine load" },
    { id: "context", label: "Saved conversations" },
  ];

  // Legacy deep-links (/activity, /logs, /performance) select the matching tab.
  const legacy: Record<string, ObserveTab> = {
    "/activity": "activity",
    "/logs": "logs",
    "/performance": "performance",
  };

  // Seed from the hash, NOT from `currentRoute`: that store is written by
  // App's `routeLoaded` handler, which svelte-spa-router fires only AFTER this
  // component has mounted. A cold load of #/performance would read the store's
  // "/" default, match nothing, and leave the persisted tab in place.
  const seed = legacy[location.hash.replace(/^#/, "").split("?")[0]];
  if (seed) observeTab.set(seed);

  // ...and keep following the route afterwards, for navigation between the
  // legacy hashes while Observe stays mounted (the router reuses the same
  // component, so onMount never runs a second time).
  $effect(() => {
    const t = legacy[$currentRoute];
    if (t) observeTab.set(t);
  });

  // The time window only applies to Activity (row filter) and Performance (chart
  // cutoff). Logs and Context ignore it, so hide the selector there.
  const showWindow = $derived($observeTab === "activity" || $observeTab === "performance");
</script>

<div class="flex h-full flex-col">
  <PageTop title="Activity" line>
    <PageTabs bare {tabs} active={$observeTab} onpick={(t) => observeTab.set(t)} label="What to look at" />
    {#snippet actions()}
      {#if showWindow}
        <div class="seg narrow:[&>button]:px-2" role="group" aria-label="How far back">
          {#each OBSERVE_WINDOWS as win, i (win.label)}
            <button aria-pressed={$observeWindowIdx === i} onclick={() => observeWindowIdx.set(i)}>{win.label}</button>
          {/each}
        </div>
      {/if}
    {/snippet}
  </PageTop>

  <!-- Panels stay mounted so their polling/scroll state survives tab switches. -->
  <div class="flex-1 overflow-auto min-h-0 pretty-scroll">
    <!-- A column of its own height, so the page inside fills it and scrolls itself. -->
    <div class={$observeTab === "activity" ? "flex h-full flex-col" : "hidden"}>
      <Activity />
    </div>
    <div class="h-full" class:hidden={$observeTab !== "logs"}>
      <LogViewer />
    </div>
    <div class="h-full" class:hidden={$observeTab !== "performance"}>
      <Performance />
    </div>
    <div class="h-full" class:hidden={$observeTab !== "context"}>
      <Context />
    </div>
  </div>
</div>
