<script lang="ts">
  import { Cpu, HardDrive, Palette, Power, SlidersHorizontal } from "lucide-svelte";
  import Settings from "../routes/Settings.svelte";
  import Dialog from "./Dialog.svelte";

  let { open = $bindable(false) }: { open?: boolean } = $props();
  const tabs = [
    { id: "general", label: "Memory & Eviction", icon: SlidersHorizontal },
    { id: "kvcache", label: "KV Cache", icon: HardDrive },
    { id: "backends", label: "Backends", icon: Cpu },
    { id: "system", label: "System", icon: Power },
    { id: "appearance", label: "Appearance", icon: Palette },
  ];
  let tab = $state("general");
</script>

{#if open}
  <Dialog title="Settings" width={62} height={37} {tabs} bind:tab onclose={() => (open = false)}><Settings cat={tab} /></Dialog>
{/if}
