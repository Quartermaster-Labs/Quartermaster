<script lang="ts" module>
  import { AudioLines, Box, Clapperboard, Image, MessagesSquare, Mic, Music, Split } from "lucide-svelte";
  import type { PlaygroundTab } from "../../stores/playground";

  /** The rooms of the playground. `hint` says what one is for. */
  export const PLACES: { id: PlaygroundTab; label: string; hint: string; icon: typeof Box }[] = [
    { id: "chat", label: "Chats", hint: "Talk to a model that can search, read files and make things", icon: MessagesSquare },
    { id: "images", label: "Pictures", hint: "Make, change, cut out and enlarge pictures", icon: Image },
    { id: "video", label: "Video", hint: "Short clips from a description or a photo", icon: Clapperboard },
    { id: "speech", label: "Voice", hint: "Have text read aloud, in a voice you pick or copy", icon: AudioLines },
    { id: "music", label: "Music", hint: "Songs, covers and separate instruments", icon: Music },
    { id: "3d", label: "3D", hint: "Turn a photo into a 3D model", icon: Box },
    { id: "audio", label: "Transcription", hint: "Turn a recording into text", icon: Mic },
    { id: "decision", label: "Decisions", hint: "Ask a model to choose and see how sure it is", icon: Split },
  ];
</script>

<script lang="ts">
  // The playground's one place for going somewhere: its rooms, then the saved
  // threads of the room you are in. The dashboard's Sidebar is its sibling;
  // sizes and tones match on purpose.
  import { CircleQuestionMark, LogOut, PanelLeft, Settings, SquarePen, Trash2 } from "lucide-svelte";
  import mark from "../../assets/mark.png";
  import { tip } from "../../lib/tooltip";
  import { cssZoom } from "../../lib/uiZoom";
  import { embedTabId, isEmbedded, postToShell } from "../../lib/embed";
  import { menuEdge, ownsWindowRow, windowDrag } from "../../lib/windowRow";
  import { askConfirm } from "../../lib/confirm";
  import { byDay, chatsSaying, isThreadKind, newChat, THREADS, threadThumb, type ThreadKind } from "../../lib/playgroundThreads";
  import { narrowStore, navOpenStore, selectedTabStore } from "../../stores/playground";
  import { persistentStore } from "../../stores/persistent";
  import { me } from "../../stores/playgroundAuth";
  import { appTitle } from "../../stores/theme";
  import { chatSessions, generatingChatId } from "../../stores/chatHistory";
  import { generatingImageChatId, imageSessions } from "../../stores/imageHistory";
  import { generatingVideoChatId, videoSessions } from "../../stores/videoHistory";
  import { generatingThreeDChatId, threeDSessions } from "../../stores/threeDHistory";
  import { generatingSpeechChatId, speechSessions } from "../../stores/speechHistory";
  import { generatingMusicChatId, musicSessions } from "../../stores/musicHistory";
  import Palette, { type Hit } from "../Palette.svelte";

  let { onHelp, onSettings, onLogout }: { onHelp: () => void; onSettings: () => void; onLogout: () => void } = $props();

  // Between a phone and this width the strip leaves the thread its room.
  const NARROW = 900;
  const collapsedPref = persistentStore<boolean>("playground-menu-collapsed", false);
  let narrow = $state(false);
  function measure(): void {
    narrow = window.innerWidth / cssZoom(document.documentElement) < NARROW;
  }
  measure();
  const small = $derived(!$narrowStore && (narrow || $collapsedPref));

  const working = $derived<Partial<Record<PlaygroundTab, string | null>>>({
    chat: $generatingChatId,
    images: $generatingImageChatId,
    video: $generatingVideoChatId,
    "3d": $generatingThreeDChatId,
    speech: $generatingSpeechChatId,
    music: $generatingMusicChatId,
  });

  const room = $derived($selectedTabStore);
  const kind = $derived<ThreadKind | null>(isThreadKind(room) ? room : null);
  const all = $derived<Record<ThreadKind, readonly { id: string; title: string; updatedAt: number }[]>>({
    chat: $chatSessions,
    images: $imageSessions,
    video: $videoSessions,
    "3d": $threeDSessions,
    speech: $speechSessions,
    music: $musicSessions,
  });
  // Re-grouped once a minute, so "Today" turns into "Yesterday" by itself.
  let now = $state(Date.now());
  $effect(() => {
    const t = setInterval(() => (now = Date.now()), 60_000);
    return () => clearInterval(t);
  });
  const blank = $derived(kind ? THREADS[kind].blank : null);
  const groups = $derived(kind && blank && !small ? byDay(all[kind].filter((s) => !$blank!.has(s.id)), now) : []);
  const active = $derived(kind ? THREADS[kind].active : null);
  const activeId = $derived(active ? $active : "");
  // An empty chat has no row of its own: it is the New chat button's page.
  const onNewChat = $derived(kind === "chat" && !!$blank?.has(activeId as string));

  function done(): void {
    navOpenStore.set(false);
  }
  function goto(id: PlaygroundTab): void {
    selectedTabStore.set(id);
    done();
  }
  function startChat(): void {
    newChat();
    goto("chat");
  }
  function open(k: ThreadKind, id: string): void {
    THREADS[k].active.set(id);
    goto(k);
  }
  async function remove(k: ThreadKind, id: string, title: string): Promise<void> {
    const ok = await askConfirm({ title: `Delete this ${THREADS[k].noun}?`, body: `"${title}" and everything in it. This cannot be undone.`, confirmLabel: "Delete", danger: true });
    if (ok) THREADS[k].remove(id);
  }

  // Ctrl K only: the one way to find an old chat by what was said in it.
  let searching = $state(false);
  function find(q: string): Hit[] {
    const needle = q.toLowerCase();
    const hits: (Hit & { at: number })[] = [];
    for (const p of PLACES) {
      if (!isThreadKind(p.id)) continue;
      const k = p.id;
      for (const s of all[k]) {
        if (!s.title.toLowerCase().includes(needle)) continue;
        hits.push({ key: `${k}:${s.id}`, label: s.title, note: p.label, icon: p.icon, at: s.updatedAt, go: () => open(k, s.id) });
      }
    }
    hits.sort((a, b) => b.at - a.at);
    const said = chatsSaying(q).map((c) => ({ key: `said:${c.id}`, label: c.title, note: c.around, icon: MessagesSquare, go: () => open("chat", c.id) }));
    return [...hits.slice(0, q ? 30 : 10), ...said];
  }

  function onkeydown(e: KeyboardEvent): void {
    if ((e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "k") {
      e.preventDefault();
      searching = !searching;
    }
  }
  const toDashboard = () => postToShell({ type: "qm-tab-window", tab: embedTabId, act: "home" });
  const row = "flex h-[2.1875rem] max-md:h-11 w-full shrink-0 items-center gap-[0.6875rem] rounded-md text-sm transition-colors";
  const tone = (on: boolean) => (on ? "bg-surface font-medium" : "hover:bg-surface");
</script>

<svelte:window onresize={measure} {onkeydown} />

<aside
  use:menuEdge
  class="flex h-full shrink-0 flex-col bg-chrome pb-2 max-md:w-72 max-md:pb-[max(0.5rem,env(safe-area-inset-bottom))] {small ? 'w-14 px-2' : 'w-64 px-3'}"
>
  <!-- In the app window this is the left end of the window's top row. -->
  <div use:windowDrag class="mb-2 flex shrink-0 items-center gap-2.5 {small ? 'justify-center' : 'pl-2.5 pr-1'} {ownsWindowRow ? 'h-11' : 'mt-3.5 h-9'}">
    {#if isEmbedded}
      <!-- A tab of the app window: the name is the way back to the dashboard. -->
      <button data-drag class="flex min-w-0 cursor-pointer items-center gap-2.5 text-left {small ? 'icon-btn' : 'flex-1'}" onclick={toDashboard} aria-label="Back to the dashboard" use:tip={"Back to the dashboard"}>
        <img src={mark} alt="" class="h-6 w-6 shrink-0 object-contain" draggable="false" />
        {#if !small}<span class="truncate text-[0.96875rem] font-semibold">{$appTitle || "Quartermaster"}</span>{/if}
      </button>
    {:else if small && !narrow}
      <button class="icon-btn" onclick={() => collapsedPref.set(false)} aria-label="Show the side menu" use:tip={"Show the side menu"}>
        <img src={mark} alt="" class="h-6 w-6 object-contain" draggable="false" />
      </button>
    {:else}
      <img src={mark} alt="" class="h-6 w-6 shrink-0 object-contain" draggable="false" />
    {/if}
    {#if !small}
      {#if !isEmbedded}<span class="min-w-0 flex-1 truncate text-[0.96875rem] font-semibold">{$appTitle || "Quartermaster"}</span>{/if}
      <button class="icon-btn shrink-0 max-md:hidden" onclick={() => collapsedPref.set(true)} aria-label="Hide the side menu" use:tip={"Hide the side menu"}>
        <PanelLeft size={17} />
      </button>
    {/if}
  </div>

  <div class="flex min-h-0 flex-1 flex-col gap-[3px] overflow-y-auto overflow-x-hidden [scrollbar-width:none]">
    {#if isEmbedded && small && !narrow}
      <button class="{row} {tone(false)} justify-center" onclick={() => collapsedPref.set(false)} aria-label="Show the side menu" use:tip={"Show the side menu"}>
        <PanelLeft size={17} class="shrink-0 text-txtsecondary" />
      </button>
    {/if}
    <button class="{row} {tone(onNewChat)} {small ? 'justify-center' : 'px-[0.6875rem]'}" onclick={startChat} aria-current={onNewChat ? "page" : undefined} aria-label="New chat" use:tip={small ? "New chat" : ""}>
      <SquarePen size={17} class="shrink-0 text-txtsecondary" />
      {#if !small}<span>New chat</span>{/if}
    </button>

    <nav class="flex flex-col gap-[3px] pt-3" aria-label="Playground">
      {#each PLACES as p (p.id)}
        {@const on = room === p.id && !(p.id === "chat" && onNewChat)}
        <button
          class="{row} {tone(on)} {small ? 'justify-center' : 'px-[0.6875rem]'}"
          aria-current={on ? "page" : undefined}
          aria-label={p.label}
          onclick={() => goto(p.id)}
          use:tip={small ? p.label : p.hint}
        >
          <p.icon size={17} class="shrink-0 {working[p.id] ? 'text-primary' : on ? '' : 'text-txtsecondary'}" />
          {#if !small}
            <span class="truncate">{p.label}</span>
            {#if working[p.id]}<span class="ml-auto text-label font-normal text-primary">Working</span>{/if}
          {/if}
        </button>
      {/each}
    </nav>

    {#if kind}
      {#each groups as g (g.label)}
        <h2 class="px-[0.6875rem] pb-1 pt-4 text-label font-normal text-txtsecondary">{g.label}</h2>
        {#each g.rows as s (s.id)}
          {@const on = s.id === activeId}
          {@const thumb = threadThumb(kind, s.id)}
          <div class="group/row relative shrink-0">
            <button class="{row} {tone(on)} px-[0.6875rem] text-left" aria-current={on ? "true" : undefined} onclick={() => open(kind, s.id)}>
              {#if thumb}<img src={thumb} alt="" class="-ml-1 h-6 w-6 shrink-0 rounded object-cover" loading="lazy" />{/if}
              <span class="min-w-0 flex-1 truncate group-hover/row:pr-6 [@media(hover:none)]:pr-6">{s.title}</span>
              {#if s.id === working[kind]}<span class="h-1.5 w-1.5 shrink-0 rounded-full bg-primary"><span class="sr-only">Working</span></span>{/if}
            </button>
            <button
              class="absolute right-1 top-1/2 inline-flex h-7 w-7 -translate-y-1/2 items-center justify-center rounded text-txtsecondary opacity-0 transition-opacity hover:text-error focus-visible:opacity-100 group-hover/row:opacity-100 [@media(hover:none)]:opacity-100"
              onclick={() => remove(kind, s.id, s.title)}
              aria-label={`Delete ${s.title}`}
            >
              <Trash2 size={15} />
            </button>
          </div>
        {/each}
      {/each}
    {/if}
  </div>

  <div class="flex shrink-0 items-center pt-2 {small ? 'flex-col gap-1' : 'gap-0.5'}">
    <span
      class="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-secondary text-sm font-semibold uppercase {small ? 'order-last' : 'mr-2'}"
      use:tip={small ? $me ?? "" : ""}
      aria-hidden="true">{($me ?? "?").slice(0, 1)}</span
    >
    {#if !small}<span class="min-w-0 flex-1 truncate text-sm font-medium">{$me}</span>{/if}
    <button class="icon-btn" onclick={() => (done(), onHelp())} aria-label="Help" use:tip={"Help"}><CircleQuestionMark size={17} /></button>
    <button class="icon-btn" onclick={() => (done(), onSettings())} aria-label="Settings" use:tip={"Settings"}><Settings size={17} /></button>
    <button class="icon-btn" onclick={() => (done(), onLogout())} aria-label="Log out" use:tip={"Log out"}><LogOut size={17} /></button>
  </div>
</aside>

<Palette bind:open={searching} {find} placeholder="Find a chat, a picture or a track" nothing="Nothing mentions that." />
