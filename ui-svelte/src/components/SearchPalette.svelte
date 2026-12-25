<script lang="ts">
  // Ctrl K: go to any model or page by typing a few letters of its name.
  import { push } from "svelte-spa-router";
  import type { Search } from "lucide-svelte";
  import { models } from "../stores/api";
  import { buildRows, filterRows, pickQuant, sortRows } from "../lib/modelTable";
  import { modelCategory } from "../lib/modelUtils";
  import { CATEGORY_ICON } from "../lib/categoryIcon";
  import { modelTitle } from "../lib/modelName";
  import { modelPath } from "../lib/nav";
  import { favorites } from "../stores/modelPrefs";
  import Palette, { type Hit } from "./Palette.svelte";

  interface Page {
    label: string;
    path?: string;
    run?: () => void;
    icon: typeof Search;
  }
  let { open = $bindable(false), pages }: { open?: boolean; pages: Page[] } = $props();

  function find(needle: string): Hit[] {
    const p = pages
      .filter((x) => x.label.toLowerCase().includes(needle.toLowerCase()))
      .map((x) => ({ key: `p:${x.label}`, label: x.label, icon: x.icon, go: () => (x.path ? void push(x.path) : x.run?.()) }));
    // Dashes and spaces are the same thing to someone typing a name.
    const rows = buildRows($models.filter((m) => !m.peerID));
    const words = needle.toLowerCase().split(/[\s-]+/).filter(Boolean);
    const found = words.reduce((r, w) => filterRows(r, { search: w, state: "all", showUnlisted: true }), rows);
    const m = sortRows(found, "name", "asc", { favorites: new Set($favorites) })
      .slice(0, needle ? 30 : 6)
      .map((r) => {
        const base = pickQuant(r).base;
        return {
          key: `m:${r.key}`,
          label: modelTitle(base),
          note: r.live ? "Running" : pickQuant(r).quant,
          icon: CATEGORY_ICON[modelCategory(base)] as typeof Search,
          go: () => void push(modelPath(base.id)),
        };
      });
    return needle ? [...m, ...p] : [...p, ...m];
  }
</script>

<Palette bind:open {find} placeholder="Find a model or a page" nothing="Nothing is called that." />
