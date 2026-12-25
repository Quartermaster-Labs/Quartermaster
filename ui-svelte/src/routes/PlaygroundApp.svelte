<script lang="ts">
  import { onMount } from "svelte";
  import { me, checkMe } from "../stores/playgroundAuth";
  import { loadChats, clearChats, startChat, chatSessions, activeChatId, generatingChatId } from "../stores/chatHistory";
  import { loadImageChats, clearImageChats, imageSessions, activeImageChatId, generatingImageChatId } from "../stores/imageHistory";
  import { loadVideoChats, clearVideoChats, videoSessions, activeVideoChatId, generatingVideoChatId } from "../stores/videoHistory";
  import { loadThreeDChats, clearThreeDChats, threeDSessions, activeThreeDChatId, generatingThreeDChatId } from "../stores/threeDHistory";
  import { loadSpeechChats, clearSpeechChats, speechSessions, activeSpeechChatId, generatingSpeechChatId } from "../stores/speechHistory";
  import { loadMusicChats, clearMusicChats, musicSessions, activeMusicChatId, generatingMusicChatId } from "../stores/musicHistory";
  import { loadScoreLibrary, clearScoreLibrary } from "../stores/scoreLibrary";
  import { loadPrefs, clearPrefs } from "../stores/prefs";
  import { migrateVoicesCache } from "../lib/voices";
  import { loadMemories, clearMemories } from "../stores/memories";
  import { selectedTabStore, selectedModelStore, type PlaygroundTab } from "../stores/playground";
  import { userPref } from "../stores/prefs";
  import { isEmbedded, embedTabId, postToShell } from "../lib/embed";
  import { noMenu } from "../lib/windowRow";
  import { guardWindowDrop } from "../lib/dropZone";
  import Login from "./Login.svelte";
  import PlaygroundShell from "./PlaygroundShell.svelte";

  // Every tab that picks its own model keeps that pick in its OWN pref, and the
  // key is not derivable from the tab name (the images tab stores
  // "playground-image-model"), so the mapping is written out. A tab MISSING from
  // this table falls through to the chat store, which is what sent Speak and
  // Transcribe to the wrong place: the dashboard's button opened the right tab
  // and then pinned the TTS model onto a new chat thread, leaving the Speech
  // tab on whatever it had before. Anything with a per-tab model store belongs
  // here.
  const TAB_MODEL_PREF: Record<string, string> = {
    images: "playground-image-model",
    video: "playground-video-model",
    "3d": "playground-3d-model",
    speech: "playground-speech-model",
    music: "playground-music-model",
    audio: "playground-audio-model",
    decision: "playground-decision-model",
  };

  // Launched from the dashboard's "Chat" button: ?model=<id>&tab=<tab>. Applied
  // after prefs load so it wins over the stored selection, then stripped from the
  // URL so a refresh doesn't re-pin. Each tab has its own model store — chat uses
  // the shared one, images its own per-user pref.
  function applyLaunchParams(): void {
    const p = new URLSearchParams(window.location.search);
    const model = p.get("model");
    const tab = p.get("tab") as PlaygroundTab | null;
    // Ignore a tab that no longer exists (an old dashboard link, e.g. ?tab=rerank)
    // — an unknown value renders no panel at all.
    if (tab && ["chat", "images", "video", "3d", "speech", "music", "audio", "decision"].includes(tab)) selectedTabStore.set(tab);
    if (model) {
      const pref = TAB_MODEL_PREF[tab ?? ""];
      if (pref) userPref<string>(pref, "").set(model);
      else {
        selectedModelStore.set(model);
        // Chat launches into a FRESH conversation pinned to this model, rather
        // than dropping the model onto whatever thread happened to be open (which
        // would silently switch that thread's model mid-history).
        startChat(model);
      }
    }
    // The window's "New chat" button: a tab of its own, on a chat of its own.
    const fresh = p.has("new");
    if (fresh) {
      selectedTabStore.set("chat");
      startChat(undefined, true);
    }
    // The embed params survive the strip: they are what makes this document a
    // tab, and a frame that reloads without them comes back as a stray copy of
    // the playground with a title bar of its own.
    if (model || tab || fresh) {
      const keep = new URLSearchParams();
      for (const k of ["qmtab", "qmshell"]) {
        const v = p.get(k);
        if (v) keep.set(k, v);
      }
      const q = keep.toString();
      history.replaceState(null, "", window.location.pathname + (q ? `?${q}` : "") + window.location.hash);
    }
  }

  let ready = $state(false); // initial /auth/me check done
  let chatsLoaded = $state(false);

  onMount(async () => {
    // A file dropped anywhere OUTSIDE a composer's drop zone would otherwise
    // navigate the page to it, discarding the open chat and any turn streaming
    // into it. Installed once for the whole playground, before login: a stray
    // drop on the sign-in screen is just as fatal.
    guardWindowDrop();
    await checkMe();
    ready = true;
  });

  // Hydrate chat history + settings from the server before showing the shell;
  // clear both on logout.
  $effect(() => {
    if ($me) {
      chatsLoaded = false;
      Promise.all([loadChats(), loadImageChats(), loadVideoChats(), loadThreeDChats(), loadSpeechChats(), loadMusicChats(), loadScoreLibrary(), loadPrefs(), loadMemories()]).then(() => {
        // The TTS voice lists used to live in localStorage; fold anything left
        // there into the now server-backed prefs blob. One-shot, post-hydration.
        migrateVoicesCache();
        applyLaunchParams();
        chatsLoaded = true;
      });
    } else {
      clearChats();
      clearImageChats();
      clearVideoChats();
      clearThreeDChats();
      clearSpeechChats();
      clearMusicChats();
      clearScoreLibrary();
      clearPrefs();
      clearMemories();
      chatsLoaded = false;
    }
  });

  // The playground's tab title: <state> <thread> - Quartermaster Playground.
  // Single writer for this app: App.svelte's connection-dot title is guarded to
  // dashboard mode, and onMount no longer touches it (an effect always wins over
  // a one-shot mount write anyway).
  //
  // No app icon in the string: the favicon IS the hat, and the browser draws it
  // immediately to the left of this text.

  // Any tab generating lights the bolt, not just the visible one -- the title is
  // read when the browser tab is in the background, where "which playground tab
  // was open" is exactly what you cannot see.
  const busy = $derived(!!($generatingChatId || $generatingImageChatId || $generatingVideoChatId || $generatingThreeDChatId || $generatingSpeechChatId || $generatingMusicChatId));

  // The thread name follows the OPEN tab. Each tab keeps its own sessions +
  // active id; the audio tab has no threads, so it contributes no name.
  const threadTitle = $derived.by(() => {
    let t = "";
    if ($selectedTabStore === "chat") t = $chatSessions.find((c) => c.id === $activeChatId)?.title ?? "";
    else if ($selectedTabStore === "images") t = $imageSessions.find((c) => c.id === $activeImageChatId)?.title ?? "";
    else if ($selectedTabStore === "video") t = $videoSessions.find((c) => c.id === $activeVideoChatId)?.title ?? "";
    else if ($selectedTabStore === "3d") t = $threeDSessions.find((c) => c.id === $activeThreeDChatId)?.title ?? "";
    else if ($selectedTabStore === "speech") t = $speechSessions.find((c) => c.id === $activeSpeechChatId)?.title ?? "";
    else if ($selectedTabStore === "music") t = $musicSessions.find((c) => c.id === $activeMusicChatId)?.title ?? "";
    t = t.trim();
    return t.length > 48 ? t.slice(0, 47) + "\u2026" : t;
  });

  // As an app-window tab the same two facts go up the postMessage wire instead
  // of into a title no tab strip can read. Same derivations, one more consumer:
  // the strip draws the label as text and the busy flag as its bolt.
  $effect(() => {
    if (!isEmbedded) return;
    postToShell({ type: "qm-tab-state", tab: embedTabId, label: threadTitle || "Playground", busy });
  });

  // Sign-in and loading have no side menu for the window's tabs to start beside.
  $effect(() => {
    if (!$me || !chatsLoaded) noMenu();
  });

  $effect(() => {
    const state = busy ? "\u26A1" : "\u2705";
    // Empty segments drop out, so the login screen and the audio tab get a clean
    // "<state> - Quartermaster Playground" with no dangling separator.
    document.title = [state, threadTitle, "Quartermaster Playground"].filter(Boolean).join(" — ");
  });
</script>

{#if !ready}
  <div class="h-screen bg-background"></div>
{:else if !$me}
  <Login />
{:else if !chatsLoaded}
  <div class="h-screen flex items-center justify-center bg-background text-sm text-txtsecondary">
    Reading your chats
  </div>
{:else}
  <PlaygroundShell />
{/if}
