<script lang="ts">
  import { nextScrolledUp } from "../../lib/followScroll";
  import { cssZoom } from "../../lib/uiZoom";
  import { tip as tooltip } from "../../lib/tooltip";
  import { get } from "svelte/store";
  import { models, backendMetrics, loadModel } from "../../stores/api";
  import { summarizeConversation, summarizeInPlace, compactInPlacePrompt, estimateKeptTokens, titleInPlace, TITLE_PROMPT, TitleError, COMPACT_AT, KEEP_RECENT } from "../../lib/chatCompact";
  import {
    selectedModelStore,
    selectedTabStore,
    activeSystemPresetStore,
    systemPresetsStore,
    temperatureStore,
    maxTokensStore,
    reasoningBudgetStore,
    webSearchStore,
    qmToolsStore,
    reasoningEffortStore,
    searxngUrlStore,
    searchProvidersStore,
    searchMaxPerTurnStore,
    SHOPPING_MIN_SEARCHES,
    searchThrottleMsStore,
    searchDedupeStore,
    rewriteStore,
    rewriteInstructionStore,
    shoppingStore,
    shoppingPrefsStore,
    extraToolsStore,
    memoryStore,
    effectiveTtsModel,
    chatTtsModelStore,
    chatPictureModelStore,
    chatTtsRateStore,
    ttsModels,
    voiceByModelStore,
    legacyVoiceStore,
    narrowStore,
  } from "../../stores/playground";
  import { memories, loadMemories } from "../../stores/memories";
  import {
    chatSessions,
    activeChatId,
    generatingChatId,
    saveChatsNow,
    newChatId,
    deriveTitle,
    type ChatSession,
  } from "../../stores/chatHistory";
  import { WEB_SEARCH_TOOL, normalizeProviders, providerReady } from "../../lib/webSearch";
  import { WIKI_TOOL } from "../../lib/wiki";
  import { QM_INSPECT_TOOL, QM_CONFIGURE_TOOL } from "../../lib/qmTools";
  import { YOUTUBE_TOOL, YOUTUBE_SEARCH_TOOL, YOUTUBE_COMMENTS_TOOL, extractYouTubeIds, findYouTubeLinks, fetchYouTubeMeta, removeYouTubeLinks } from "../../lib/youtube";
  import { tick, untrack } from "svelte";
  import { FETCH_PAGE_TOOL } from "../../lib/fetchPage";
  import { CONVERT_CURRENCY_TOOL } from "../../lib/currency";
  import { ALWAYS_TOOLS, EXTRA_TOOLS } from "../../lib/assistantTools";
  import { CREATE_FILE_TOOL } from "../../lib/files";
  import {
    CREATE_PICTURE_TOOL, READ_ALOUD_TOOL, SHAPES, directCall, lastPicture, modelName, pickModel, pictureModels, pictureSetup, voiceName,
    type Make, type Shape,
  } from "../../lib/makeTools";
  import { cachedVoices, fetchVoices, pickedVoice, safeVoice } from "../../lib/voices";
  import { MEMORY_TOOLS, memoryBlock } from "../../lib/memoryTools";
  import { playgroundStores } from "../../stores/playgroundActivity";
  import { getTextContent, getImageUrls, forModel } from "../../lib/types";
  import { buildBasePrompt } from "../../lib/systemPrompt";
  import type { ChatMessage, ContentPart } from "../../lib/types";
  import { Check, Plus, Globe, Image as ImageIcon, ImagePlus, AudioLines, Mic, Paperclip, MessagesSquare, X, Search, Brain, Clock, PenLine, Sparkles, HelpCircle, Wrench, Reply, Quote, ShoppingCart, CloudSun, BrainCircuit, FileText, Loader2, AlertTriangle, SlidersHorizontal } from "lucide-svelte";
  import {
    acceptAttr,
    buildFileBlock,
    classifyAttachment,
    estimateTokens,
    extractDocxText,
    extractPdfText,
    oversizeError,
    pickTranscribeModel,
    splitFileBlocks,
    readTextFile,
    MAX_DOCS_PER_MESSAGE,
    MAX_DOC_BYTES,
    type AttachedDoc,
  } from "../../lib/attachments";
  import { transcribeAudio } from "../../lib/audioApi";
  import ChatMessageComponent from "./ChatMessage.svelte";
  import Composer from "./Composer.svelte";
  import YouTubeEmbed from "./YouTubeEmbed.svelte";
  import PaneHeader from "./PaneHeader.svelte";
  import { newChat } from "../../lib/playgroundThreads";
  import { slide } from "svelte/transition";
  import LedMark from "../LedMark.svelte";
  import LiveLine from "../LiveLine.svelte";
  import { modelCategory } from "../../lib/modelUtils";
  import { EFFORT_OFF, effortOptions, resolveEffort, requestEffort } from "../../lib/effort";
  import { scrollFade } from "../../lib/scrollFade";
  import { dropZone } from "../../lib/dropZone";
  import Select from "../Select.svelte";
  import Toggle from "../Toggle.svelte";
  import { quotePrefix, fmtTokens, TEMP_STEPS, TEMP_LABELS, nearestTempIdx, dateLineFor, dateChangeNote, localDay, REWRITE_SYSTEM, MAX_IMAGES_PER_MESSAGE, validateImageFile, fileToDataUrl, type PaintState, type ToolItem } from "./chatHelpers";

  // Modes are per-conversation: switching chats drops back to a plain chat rather
  // than silently carrying rewrite/shopping into the new one. (They already reset
  // on reload — the stores are session-local, not persisted.)
  let lastModeChatId = "";
  $effect(() => {
    const id = $activeChatId;
    if (id === lastModeChatId) return;
    lastModeChatId = id;
    leaveModes();
  });
  function leaveModes() {
    rewriteStore.set(false);
    shoppingStore.set(false);
    mode = null;
    changeFrom = "";
  }

  // Picture and Read aloud: the next message goes straight to that model, without
  // the chat model. One message each, then the composer is a chat again: a mode
  // that stayed on would paint "thanks, now write a poem".
  let mode = $state<Make["kind"] | null>(null);
  let changeFrom = $state(""); // the earlier picture this one starts from
  let shape = $state<Shape>("square");
  const pictures = $derived(pictureModels($models));
  const pictureModel = $derived(pickModel(pictures, $chatPictureModelStore)?.id ?? "");
  const speechModel = $derived($ttsModels.find((m) => m.id === $effectiveTtsModel));
  const transcriber = $derived(pickTranscribeModel($models));
  const voices = $derived.by(() => {
    void $voiceByModelStore;
    return cachedVoices($effectiveTtsModel);
  });
  const voice = $derived(pickedVoice($voiceByModelStore, $effectiveTtsModel, $legacyVoiceStore));
  function startMode(kind: Make["kind"], from = "") {
    leaveModes();
    mode = kind;
    changeFrom = from;
    // Asking for the voice list must not load a model (voices.ts).
    if (kind === "speech" && speechModel && (speechModel.state === "ready" || speechModel.capabilities?.voice_list_offline)) {
      void fetchVoices(speechModel.id).then(() => voiceByModelStore.update((m) => ({ ...m })));
    }
    // The mode remounts the composer ({#key mode}): focus the new box, not the old.
    void tick().then(() => inputEl?.focus());
  }

  // The models behind create_picture and read_aloud, for a turn of any kind.
  function makeSetup(id: string, make?: Make, own?: string) {
    const pic = pickModel(pictures, make?.kind === "picture" ? make.model : "", $chatPictureModelStore);
    const from = make ? make.from || own : lastPicture(sessionById(id)?.messages ?? []);
    const speaker = make?.kind === "speech" ? make.model : $effectiveTtsModel;
    const tts = $ttsModels.find((m) => m.id === speaker) ?? speechModel;
    return {
      picture: pic ? pictureSetup(pic, from) : undefined,
      speech: tts
        ? { model: tts.id, name: modelName(tts), voice: safeVoice(tts.id, make?.voice ?? pickedVoice($voiceByModelStore, tts.id, $legacyVoiceStore)) }
        : undefined,
    };
  }

  // Composer tool menu: agent MODES only — each one rewires how the assistant
  // answers, and the menu button wears the active mode's icon. Plain capability
  // flags (reasoning, web search, qm tools) belong in the Chat settings panel.
  const modeItems = $derived<ToolItem[]>([
    ...(pictures.length
      ? [{
          key: "picture",
          label: "Picture",
          description: "Describe a picture and get it, without the chat model.",
          icon: ImageIcon,
          active: mode === "picture",
          onToggle: () => (mode === "picture" ? leaveModes() : startMode("picture")),
        }]
      : []),
    ...(speechModel
      ? [{
          key: "speech",
          label: "Read aloud",
          description: "Hear a text or a file spoken.",
          icon: AudioLines,
          active: mode === "speech",
          onToggle: () => (mode === "speech" ? leaveModes() : startMode("speech")),
        }]
      : []),
    {
      key: "rewrite",
      label: "Rewrite",
      description: "Edit pasted text to an instruction, side by side with the original.",
      icon: PenLine,
      active: $rewriteStore,
      onToggle: () => {
        const on = !$rewriteStore;
        // Modes are exclusive: rewrite is a single-shot text edit with no tool
        // loop, so it can't co-exist with the shopping assistant's research.
        leaveModes();
        rewriteStore.set(on);
      },
    },
    {
      key: "shopping",
      label: "Shopping assistant",
      description: "Buying help: pins down the brief, reads real shop pages, returns a compared shortlist.",
      icon: ShoppingCart,
      active: $shoppingStore,
      onToggle: () => {
        const on = !$shoppingStore;
        leaveModes();
        shoppingStore.set(on);
      },
    },
  ]);
  const activeMode = $derived(modeItems.find((i) => i.active));

  // Ensure a valid active conversation exists, migrating the legacy single-chat
  // store the first time. The store (chatSessions) is the single source of truth
  // for messages — the working view below is derived from it, and generation
  // writes back into it by session id, so a turn survives switching chats.
  function initChats() {
    let sessions = get(chatSessions);
    if (sessions.length === 0) {
      try {
        const legacy = localStorage.getItem("playground-messages");
        const msgs = legacy ? JSON.parse(legacy) : [];
        if (Array.isArray(msgs) && msgs.length > 0) {
          const s: ChatSession = { id: newChatId(), title: deriveTitle(msgs), messages: msgs, updatedAt: Date.now() };
          sessions = [s];
          chatSessions.set(sessions);
          activeChatId.set(s.id);
        }
        localStorage.removeItem("playground-messages");
      } catch {}
    }
    let id = get(activeChatId);
    if (!sessions.some((s) => s.id === id)) {
      // Persisted active chat is gone (or first run) → open the most recently
      // used one, matching the sidebar's top-of-list, not raw array order.
      const recent = sessions.reduce<ChatSession | null>(
        (best, s) => (!best || s.updatedAt > best.updatedAt ? s : best),
        null,
      );
      id = recent ? recent.id : "";
      if (!id) {
        const s: ChatSession = { id: newChatId(), title: "New chat", messages: [], updatedAt: Date.now() };
        chatSessions.set([s]);
        id = s.id;
      }
      activeChatId.set(id);
    }
  }
  initChats();

  // Session the generation loop is writing to (null = idle). One turn at a time;
  // it keeps running when the user switches to another chat. Mirrored to the
  // store so the rail can flag the generating row.
  let genId = $state<string | null>(null);
  $effect(() => {
    generatingChatId.set(genId);
  });

  // Reconnect to a turn the server is still running (tab was closed mid-answer).
  attachIfGenerating();

  // --- store helpers: messages live in chatSessions, keyed by session id ---
  function sessionById(id: string): ChatSession | undefined {
    return get(chatSessions).find((s) => s.id === id);
  }
  // Patch one session. `bump` stamps updatedAt so the rail sorts the row to the
  // top — only on real message activity (send / regenerate), NOT on streaming
  // chunks, title or metadata writes, so a chat never jumps while you read it.
  function patchSession(id: string, fields: Partial<ChatSession>, bump = false) {
    chatSessions.update((ss) => {
      const i = ss.findIndex((s) => s.id === id);
      if (i === -1) return ss; // session deleted — don't resurrect it
      const copy = [...ss];
      copy[i] = { ...copy[i], ...fields, ...(bump ? { updatedAt: Date.now() } : {}) };
      return copy;
    });
  }

  // The header's rename. A cleared title goes back to the automatic one. It
  // bumps updatedAt: other open tabs only take a strictly newer copy, so an
  // unbumped rename would be reverted by the next sync.
  function renameThread(title: string) {
    const s = activeSession;
    if (!s) return;
    patchSession(s.id, title ? { title, titled: true } : { title: deriveTitle(s.messages), titled: false }, true);
  }
  function appendMessage(id: string, msg: ChatMessage) {
    const cur = sessionById(id);
    if (!cur) return;
    const title = cur.titled ? cur.title : deriveTitle([...cur.messages, msg]);
    patchSession(id, { messages: [...cur.messages, msg], title }, true);
  }
  // Patch the streaming last bubble. No updatedAt bump (chunk-rate writes).
  function patchLast(id: string, fn: (m: ChatMessage) => ChatMessage) {
    const cur = sessionById(id);
    if (!cur) return;
    patchSession(id, { messages: cur.messages.map((m, i, a) => (i === a.length - 1 ? fn(m) : m)) });
  }

  // The active conversation, derived from the store (single source of truth).
  let activeSession = $derived($chatSessions.find((s) => s.id === $activeChatId));
  let messages = $derived(activeSession?.messages ?? []);
  let compactedCount = $derived(activeSession?.compactedCount ?? 0);
  // Where the compaction marker goes, and how many kept messages sit above it.
  // Chats compacted before compactedAt existed fall back to the boundary itself.
  let compactMarkAt = $derived(Math.min(activeSession?.compactedAt ?? compactedCount, messages.length));
  let compactKept = $derived(Math.max(0, compactMarkAt - compactedCount));
  // Id of the chat currently being compacted, or "" — an id rather than a bool
  // so the banner shows for a manual /compact too, which has no turn (and so no
  // genId) to hang off.
  let compactingId = $state("");
  // Why the last compaction failed, for the manual toast. A bare "Compaction
  // failed" sent the user hunting through the browser console for what is
  // usually one sentence (model returned 503, produced only reasoning, ...).
  let compactError = "";

  // Live context-window usage for the selected model (from backend KV metrics).
  // The bar fills with kv_cache_usage_ratio; it stays neutral until there is
  // something to say, then steps to warning and error as it nears COMPACT_AT (the
  // auto-compaction threshold). Theme tokens, so both themes get their own tones.
  //
  // Right after a compaction the live reading is stale in the one way that
  // matters: the KV still holds the whole pre-fold conversation until the next
  // turn replaces it with summary + kept tail. pendingCtx carries an estimate of
  // that next prompt for the chat it was computed for; the next turn clears it
  // and the live reading takes over again.
  let pendingCtx = $state<{ chatId: string; model: string; tokens: number } | null>(null);
  let ctxMetrics = $derived($backendMetrics[$selectedModelStore]);
  let ctxN = $derived(ctxMetrics?.n_ctx ?? 0);
  let ctxEstimate = $derived(
    pendingCtx && pendingCtx.chatId === $activeChatId && pendingCtx.model === $selectedModelStore ? pendingCtx.tokens : null,
  );
  let ctxUsed = $derived(ctxEstimate ?? ctxMetrics?.kv_cache_tokens ?? 0);
  let ctxRatio = $derived(
    ctxN ? Math.min(1, ctxEstimate != null ? ctxEstimate / ctxN : ctxMetrics!.kv_cache_usage_ratio) : 0,
  );
  let ctxColor = $derived(
    ctxRatio >= COMPACT_AT
      ? "var(--color-error)"
      : ctxRatio >= 0.6
        ? "var(--color-warning)"
        : "var(--color-txtsecondary)",
  );

  let userInput = $state("");
  // Messages composed while a turn is streaming, sent one-by-one once it drains.
  // The whole message is built at queue time (documents inlined, images attached,
  // reply quote prepended) rather than just the text: the composer is cleared
  // when the message is queued, so anything left behind would be lost or, worse,
  // silently ride along with whatever is typed next. `preview` is the chip label.
  type QueuedMsg = { content: string | ContentPart[]; preview: string; make?: Make };
  let queued = $state<QueuedMsg[]>([]);

  // Reply target: a past assistant message the next send quotes. The whole
  // conversation is already resent to the model, so the quote is just a short
  // pointer telling it WHICH message the user is answering. Cleared on send or
  // chat switch.
  let replyingTo = $state<string | null>(null);
  function replyTo(idx: number) {
    replyingTo = getTextContent(messages[idx].content).replace(/\s+/g, " ").trim();
  }
  $effect(() => {
    $activeChatId;
    replyingTo = null;
  });

  // Highlight-to-reply: selecting text inside an assistant bubble pops a small
  // Reply button anchored at the selection, which quotes exactly that span.
  let selReply = $state<{ text: string; x: number; y: number } | null>(null);
  function onSelection() {
    const sel = window.getSelection();
    if (!sel || sel.isCollapsed) return; // keep popup on button mousedown collapse
    const text = sel.toString().replace(/\s+/g, " ").trim();
    if (!text) {
      selReply = null;
      return;
    }
    // Both ends must sit inside the same assistant message.
    const owner = (n: Node | null) =>
      (n instanceof Element ? n : n?.parentElement)?.closest('[data-role="assistant"]') ?? null;
    const a = owner(sel.anchorNode);
    if (!a || a !== owner(sel.focusNode)) {
      selReply = null;
      return;
    }
    // getBoundingClientRect spans the whole selection (rightmost = widest line);
    // the LAST client rect is the end of the final selected line — anchor there so
    // the button lands by the cursor, not the far edge of the paragraph.
    const range = sel.getRangeAt(0);
    const rects = range.getClientRects();
    const rect = rects[rects.length - 1] ?? range.getBoundingClientRect();
    // The button is `fixed`, so its coordinates are local pixels that the
    // interface zoom scales again - convert out of the rect's visual ones.
    const z = cssZoom(document.body);
    selReply = { text, x: rect.right / z, y: rect.bottom / z };
  }
  // A touch selection is made by long-press and dragged handles, which end in no
  // pointerup on the thread, so on touch follow the selection itself. Settled for
  // a beat, so the button does not chase every handle move.
  let lastPointer = "mouse";
  $effect(() => {
    let t: ReturnType<typeof setTimeout> | undefined;
    const onChange = () => {
      if (lastPointer !== "touch") return;
      clearTimeout(t);
      t = setTimeout(onSelection, 250);
    };
    document.addEventListener("selectionchange", onChange);
    return () => {
      clearTimeout(t);
      document.removeEventListener("selectionchange", onChange);
    };
  });
  function replyToSelection() {
    if (!selReply) return;
    replyingTo = selReply.text;
    selReply = null;
    window.getSelection()?.removeAllRanges();
    inputEl?.focus();
  }

  // Transient toast shown just above the composer (e.g. toggling reasoning/search).
  let toast = $state("");
  let toastTimer: ReturnType<typeof setTimeout> | undefined;
  // `ms` is for the outcome of something slow (a manual compaction runs for tens
  // of seconds): a toggle echo can blink, a result the user waited for cannot.
  function showToast(msg: string, ms = 1500) {
    toast = msg;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => (toast = ""), ms);
  }
  let isStreaming = $derived(genId !== null);
  const fresh = $derived(messages.length === 0);
  // The prose of the live turn is final, but the turn itself hasn't ended: the
  // server is still running its end-of-turn title mop-up (up to ~2.5s of CPU
  // model) before it sends `done`. Everything the bubble holds back until the
  // reply stops moving keys off THIS, not off isStreaming, so the footer,
  // Sources and the diagram/SVG cards land with the last token. The composer
  // stays locked on isStreaming: the server still owns one turn per user.
  let answerDone = $state(false);
  let isReasoning = $state(false);
  // What the server says the turn is doing right now ("Searching for …"). A tool
  // call only produces a search card once it FINISHES, so this is the only signal
  // during the seconds it runs. Server-driven: the turn loop owns the tools.
  let busyLabel = $state("");
  // Prompt-processing progress from the server's `prefill` delta (llama-server's
  // prompt_progress). Null when nothing is being prefilled.
  let prefill = $state<{ done: number; total: number } | null>(null);
  // The picture being made right now, from the `paint` delta.
  let paint = $state<PaintState | null>(null);
  let isSearching = $derived(busyLabel !== "");
  let reasoningStartTime = $state<number>(0);
  let abortController = $state<AbortController | null>(null);
  let messagesContainer: HTMLDivElement | undefined = $state();
  // Inner content wrapper — the thing that actually changes height (a collapsed
  // tool box, a streamed token); the scroll container itself never resizes.
  let messagesInner: HTMLDivElement | undefined = $state();
  let inputEl: HTMLTextAreaElement | undefined = $state();
  let rewriteFocused = $state(false);
  let rewriteEl: HTMLTextAreaElement | undefined = $state();
  let showSettings = $state(false);
  // Per-chat instructions editor: edit a draft, commit to the active session on Save.
  let showSysPrompt = $state(false);
  let sysPromptDraft = $state("");
  function openSysPrompt() {
    sysPromptDraft = sessionById($activeChatId)?.instructions ?? "";
    showSysPrompt = true;
  }
  function saveSysPrompt() {
    patchSession($activeChatId, { instructions: sysPromptDraft });
    showSysPrompt = false;
  }
  // A native modal <dialog> brings Esc, the focus trap and focus return for
  // free. It mounts only while open, so opening is the one thing to drive; the
  // caret goes straight into the text, which is why the editor was opened.
  let sysPromptEl = $state<HTMLDialogElement | null>(null);
  let sysPromptArea = $state<HTMLTextAreaElement | null>(null);
  $effect(() => {
    if (showSysPrompt && sysPromptEl && !sysPromptEl.open) {
      sysPromptEl.showModal();
      sysPromptArea?.focus();
    }
  });
  let attachedImages = $state<string[]>([]);
  // Documents (text/code, PDF, DOCX, transcribed audio). Unlike images these
  // become TEXT in the user's message, so they need no vision model and no
  // server support — see lib/attachments.ts.
  let attachedDocs = $state<AttachedDoc[]>([]);
  let fileInput = $state<HTMLInputElement | null>(null);
  let imageError = $state<string | null>(null);
  // Painted by the dropZone action while an OS file drag hovers the pane.
  let dropActive = $state(false);

  let hasModels = $derived($models.some((m) => !m.unlisted));
  // Image input needs a vision-capable model; without one the backend 500s
  // ("image input is not supported"). Two ways a model can take images:
  //  - it natively reports vision (single-file multimodal gguf), or
  //  - it has an mmproj "-vision" twin (same family, unlisted): autogen pairs a
  //    sibling mmproj projector into a vision variant. Attaching swaps to it so
  //    the projector loads, then lets the user pick a file.
  let selectedModel = $derived($models.find((m) => m.id === $selectedModelStore));
  let selectedModelVision = $derived(selectedModel?.capabilities?.vision ?? false);
  // Reasoning effort: the ladder this model's template accepts (empty = no
  // ladder, so the control is a plain on/off), the resolved pick for it, and
  // what that means on the wire. See lib/effort.ts.
  let effortLadder = $derived(selectedModel?.capabilities?.reasoning_effort ?? []);
  let effortChoices = $derived(effortOptions(effortLadder));
  let effort = $derived(resolveEffort($reasoningEffortStore, effortLadder));
  // The vision twin shares the base model's family (= same gguf path) and is the
  // sibling that carries vision caps. Family is precise here (one gguf → one
  // family); caps.vision disambiguates from ctx-tier siblings on the same gguf.
  let visionTwin = $derived(
    selectedModelVision
      ? undefined
      : $models.find(
          (m) =>
            !!m.family &&
            m.family === selectedModel?.family &&
            m.id !== selectedModel?.id &&
            m.capabilities?.vision
        )
  );
  let canAttach = $derived(selectedModelVision || !!visionTwin);
  // Budget context for document attachments: the live n_ctx of the loaded
  // backend when there is one, else the model's configured -c from the catalog —
  // files are normally picked before the model has ever been loaded.
  let docCtx = $derived(ctxN > 0 ? ctxN : (selectedModel?.ctx ?? 0));
  let docTokens = $derived(attachedDocs.reduce((n, d) => n + d.tokens, 0));

  // The paperclip is never dead: documents are read into text client-side, so
  // any model can take one. Only IMAGES need vision, and that is decided when a
  // file is actually picked (swapToVision), not when the picker opens — opening
  // it used to swap the model even if the user then chose a PDF.
  function openAttach(accept = "") {
    if (!fileInput) return;
    fileInput.accept = accept || acceptAttr(canAttach);
    fileInput.click();
  }

  // The suggestions under an empty chat. Each puts the composer in the state for
  // that job; only what this machine has a model for is offered.
  const searchReady = $derived(normalizeProviders($searchProvidersStore, $searxngUrlStore).some(providerReady));
  let askFor = $state(""); // placeholder of the picked suggestion
  function withFile(text: string, accept = "") {
    leaveModes();
    userInput = text;
    openAttach(accept);
  }
  const suggestions = $derived([
    ...(pictures.length ? [{ label: "Make a picture", icon: ImageIcon, run: () => startMode("picture") }] : []),
    ...(speechModel ? [{ label: "Read aloud", icon: AudioLines, run: () => startMode("speech") }] : []),
    ...(transcriber ? [{ label: "Write down a recording", icon: Mic, run: () => withFile("Write down what is said in this recording, in clean paragraphs.", "audio/*") }] : []),
    ...(searchReady
      ? [{
          label: "Look something up",
          icon: Globe,
          run: () => {
            webSearchStore.set(true);
            askFor = "What should I look up?";
            inputEl?.focus();
          },
        }]
      : []),
    { label: "Summarise a file", icon: FileText, run: () => withFile("Summarise this file.") },
  ]);
  const EXAMPLES = [
    { label: "A cat on a windowsill", text: "An orange cat sitting on a wooden windowsill between two basil plants, warm morning light, photo" },
    { label: "A birthday card", text: "A birthday card with the words \"Happy birthday\", hand painted flowers in a ring, soft watercolour" },
    { label: "A logo for a bakery", text: "A simple logo for a bakery called \"Crumb\", one loaf drawn in thick lines, dark brown on cream" },
  ];
  $effect(() => {
    void $activeChatId;
    askFor = "";
  });

  // Attaching an image IS the vision switch: swap to the twin (loading its mmproj
  // projector). Going back to the text-only build is the model picker's job — no
  // separate vision toggle.
  function swapToVision() {
    if (!visionTwin) return;
    selectedModelStore.set(visionTwin.id);
    void loadModel(visionTwin.id).catch(() => {});
    showToast("Switched to the vision variant");
  }
  // Loaded → an empty stream means the model is generating, not swapping in.
  // Use the authoritative catalog state (what the dashboard shows), not just the
  // presence of a metrics row — a stale/early metrics entry made this read true
  // while the model was still loading, mislabeling the wait as "Processing image".
  let modelReady = $derived(
    ($models.find((m) => m.id === $selectedModelStore)?.state) === "ready"
  );
  let userScrolledUp = $state(false);

  // Keep a valid model selected so the composer is never stuck disabled.
  // Only correct the selection when it isn't a listed model; otherwise leave it
  // alone — the chosen model is what loads (swaps in) on the next message, even
  // if it isn't currently loaded. Don't snap to whatever happens to be ready.
  $effect(() => {
    // Only chat-capable models (peers stay; drop non-llm + rerankers) so the
    // default never lands on an image/audio model. Mirrors ModelSelector's filter.
    const chatable = $models.filter(
      (m) => m.peerID || (modelCategory(m) === "llm" && !m.capabilities?.reranker)
    );
    // Default picks from listed models only; but an already-selected unlisted
    // chat model (e.g. the vision twin we just swapped to via attach) is valid —
    // don't snap away from it.
    const listed = chatable.filter((m) => !m.unlisted);
    if (listed.length === 0) return;
    if (!chatable.some((m) => m.id === $selectedModelStore)) {
      const ready = listed.find((m) => m.state === "ready");
      selectedModelStore.set((ready ?? listed[0]).id);
    }
  });

  // Per-chat model memory. Switching conversations re-selects the model that chat
  // last ran on, so a thread stays on the model it was built with. Only fires on an
  // actual chat switch (guarded by lastAppliedChat) — inside a chat the user's own
  // pick wins, and rememberModel() writes it back. A chat with no recorded model
  // (fresh, or created before this existed) keeps the current selection.
  let lastAppliedChat = "";
  $effect(() => {
    const id = $activeChatId;
    if (id === lastAppliedChat) return;
    lastAppliedChat = id;
    const want = get(chatSessions).find((s) => s.id === id)?.model;
    // Don't validate against $models here: the catalog may not have arrived yet,
    // and the default-correction effect above already snaps away from a model that
    // turns out to be gone.
    if (want && want !== get(selectedModelStore)) selectedModelStore.set(want);
  });

  // Bind the current model to the open chat. Called on an explicit pick in the
  // composer's selector and at the start of every turn (which also captures the
  // vision-twin swap and any model the user changed to mid-thread).
  function rememberModel(modelId: string) {
    const id = $activeChatId;
    if (!modelId || !id) return;
    lastAppliedChat = id; // this selection IS the chat's model — don't re-apply over it
    if (sessionById(id)?.model !== modelId) patchSession(id, { model: modelId });
  }

  // Warm-start the selected model while the user is still typing, so the first
  // token doesn't wait on a cold load/swap. Fires once per model, ~500 ms after the
  // composer stops being empty. A ready/starting model is skipped; the request is
  // the same idempotent GET /upstream/<id>/ the dashboard's load button uses.
  let preloadedModel = "";
  $effect(() => {
    const typing = userInput.trim().length > 0;
    const id = $selectedModelStore;
    const state = $models.find((m) => m.id === id)?.state;
    // A picture or a voice needs the card itself: do not fill it with a chat model.
    if (!typing || !id || mode || genId !== null || preloadedModel === id) return;
    if (state === "ready" || state === "starting") return;
    const t = setTimeout(() => {
      preloadedModel = id;
      void loadModel(id).catch(() => {
        preloadedModel = ""; // failed load → let the next keystroke retry
      });
    }, 500);
    return () => clearTimeout(t);
  });

  $effect(() => {
    playgroundStores.chatStreaming.set(isStreaming);
  });

  // Drop pending attachments if the user switches to a model that can't take
  // images at all (no native vision and no vision twin), so a stale image can't
  // be sent into a backend that will reject it.
  $effect(() => {
    if (!canAttach && mode !== "picture" && attachedImages.length > 0) {
      attachedImages = [];
      imageError = null;
    }
  });

  // Auto-grow the composer textarea by content only — sized on focus/blur made
  // it visibly jump on click even with no text, which read as a layout glitch.
  // Tracks userInput so it also shrinks back after a send clears the value.
  // Guard scrollHeight === 0 (tab is display:none at mount) — otherwise the
  // height locks at 0px and never recovers when the tab is shown, leaving an
  // invisible, untypeable textarea. CSS min-h-[3rem] on the textarea keeps it
  // from ever measuring smaller than the resting size.
  $effect(() => {
    userInput;
    $selectedTabStore; // re-run when this tab becomes visible again
    if (inputEl) {
      inputEl.style.height = "auto";
      if (inputEl.scrollHeight > 0) {
        inputEl.style.height = Math.min(inputEl.scrollHeight, 480) + "px";
      }
    }
  });

  // YouTube links in the composer: a preview card per distinct video above the
  // input, and an underline under each link inside it. The ids that drive the
  // lookups follow the text through a 250 ms debounce so typing does not thrash
  // the cards; ids that are already shown (a removal, a send) apply at once.
  let ytIds = $state<string[]>([]);
  $effect(() => {
    const next = extractYouTubeIds(userInput);
    const shown = untrack(() => ytIds);
    if (next.every((id) => shown.includes(id))) {
      if (next.length !== shown.length) ytIds = next;
      return;
    }
    const t = setTimeout(() => (ytIds = next), 250);
    return () => clearTimeout(t);
  });
  // Absent = lookup in flight. "failed" (private, deleted, offline) hides both the
  // card and the underline: a link must NOT look valid on the strength of its
  // shape alone, so validity is only ever granted by a resolved meta lookup.
  const ytState = $state<Record<string, "valid" | "failed">>({});
  const ytAsked = new Set<string>();
  $effect(() => {
    for (const id of ytIds) {
      if (ytAsked.has(id)) continue;
      ytAsked.add(id);
      void fetchYouTubeMeta(id).then((m) => (ytState[id] = m ? "valid" : "failed"));
    }
  });
  // Computed from the LIVE text so the ranges always match what the textarea
  // holds; only the lookup state is debounced. Links past the card cap are not
  // looked up, so they are not underlined either.
  const ytUnderlines = $derived.by(() => {
    const capped = new Set(extractYouTubeIds(userInput));
    return findYouTubeLinks(userInput).flatMap((l) => {
      if (!capped.has(l.id) || ytState[l.id] === "failed") return [];
      return [{ start: l.start, end: l.end, state: ytState[l.id] === "valid" ? ("valid" as const) : ("pending" as const) }];
    });
  });
  function removeYtLink(id: string) {
    userInput = removeYouTubeLinks(userInput, id);
    inputEl?.focus();
  }

  // Auto-grow the rewrite-instruction bar the same way (rewrite mode only),
  // collapsing back to one row when the user clicks away.
  $effect(() => {
    $rewriteInstructionStore;
    rewriteFocused;
    $selectedTabStore;
    if (rewriteEl) {
      if (!rewriteFocused) {
        rewriteEl.style.height = "1.5rem";
        return;
      }
      rewriteEl.style.height = "auto";
      if (rewriteEl.scrollHeight > 0) {
        rewriteEl.style.height = Math.min(rewriteEl.scrollHeight, 240) + "px";
      }
    }
  });

  // Where the list sat at the last scroll event, so the handler can tell which
  // way it moved. Only ever read by `handleMessagesScroll`.
  let lastScrollTop = 0;

  // Every scroll event re-derives the follow state from the live position — no
  // flag marking our own programmatic scrolls. A one-shot flag was worse than
  // nothing here: assigning scrollTop to where it already is fires NO event, so
  // the flag leaked and swallowed the user's next real scroll. The pin below is
  // instant (never smooth), so there are no intermediate positions to misread.
  // `nextScrolledUp` (lib/followScroll.ts) owns the rule and why it needs the
  // previous position rather than distance alone.
  function handleMessagesScroll() {
    selReply = null; // rects go stale once the list scrolls
    if (!messagesContainer) return;
    userScrolledUp = nextScrolledUp(userScrolledUp, lastScrollTop, messagesContainer);
    lastScrollTop = messagesContainer.scrollTop;
  }

  // Pin the view to the newest content unless the user has scrolled away.
  function pinToBottom() {
    if (!messagesContainer || userScrolledUp) return;
    messagesContainer.scrollTop = messagesContainer.scrollHeight;
  }

  // Auto-scroll when messages change — skip if user scrolled up
  $effect(() => {
    if (messages.length > 0 && messagesContainer && !userScrolledUp) pinToBottom();
  });

  // Re-pin on content height changes only while this chat's assistant is
  // generating: a streamed token grows the content, and without the pin the
  // reply scrolls out of view. Same for a reasoning/tool box toggled mid-stream
  // — it resizes the list without touching `messages`, and with
  // `overflow-anchor: none` on the container the pin is the only way back down.
  // Outside a stream the list is static and height changes (late image loads,
  // lazy mermaid/katex renders, a box the user toggles) must not yank a reader
  // sitting at the old bottom to a moved one: the user owns the scroll
  // position then.
  $effect(() => {
    if (!messagesInner) return;
    const ro = new ResizeObserver(() => {
      if (genId === $activeChatId) pinToBottom();
    });
    ro.observe(messagesInner);
    return () => ro.disconnect();
  });

  // Follow the bottom again when switching conversations. The direction
  // baseline goes with it: the incoming chat restores a different scroll
  // position, and comparing against the outgoing one reads as a jump.
  $effect(() => {
    $activeChatId;
    userScrolledUp = false;
    lastScrollTop = 0;
  });

  // Rewrite mode: prose (userInput) + a "how to help" instruction. The user
  // message carries the instruction; content is the original prose so the
  // assistant turn can render a side-by-side diff against its rewrite.
  async function sendRewrite() {
    const prose = userInput.trim();
    if (!prose || !$selectedModelStore) return;
    // Rewrites aren't queueable: the diff view pairs one instruction with one
    // answer, so say why instead of swallowing the Enter.
    if (isStreaming) {
      showToast("Wait for the current response to finish");
      return;
    }
    const id = $activeChatId;
    userScrolledUp = false;
    appendMessage(id, { role: "user", content: prose, rewriteInstruction: $rewriteInstructionStore.trim() });
    userInput = "";
    await regenerateFromIndex(id, sessionById(id)!.messages.length - 1);
  }

  async function sendMessage() {
    // Composer command, not a message: fold the older turns into the summary on
    // demand. Only an exact "/compact" with nothing attached is intercepted — a
    // message that merely starts with a slash is still a message. Ahead of the
    // rewrite branch, so the command works in rewrite mode too.
    if (/^\/compact$/i.test(userInput.trim()) && attachedImages.length === 0 && attachedDocs.length === 0) {
      userInput = "";
      await runManualCompact($activeChatId);
      return;
    }
    if ($rewriteStore) {
      await sendRewrite();
      return;
    }
    const trimmedInput = userInput.trim();
    const readyDocs = attachedDocs.filter((d) => d.status === "ready");
    if ((!trimmedInput && attachedImages.length === 0 && readyDocs.length === 0) || (!mode && !$selectedModelStore)) return;
    if (mode === "picture" && !trimmedInput) {
      showToast(attachedImages.length || changeFrom ? "Say what to change" : "Describe the picture you want");
      return;
    }
    // Don't send half of an attachment set: a file still extracting would silently
    // be dropped from the message the model answers.
    if (attachedDocs.some((d) => d.status === "loading")) {
      showToast("Still reading the attached file");
      return;
    }
    const id = $activeChatId;

    // Another chat is generating in the background. The backend serves one turn
    // at a time and this message belongs to a different thread, so there is
    // nothing sane to queue it behind — tell the user to wait.
    if (isStreaming && genId !== id) {
      showToast("Wait for the current response to finish");
      return;
    }

    userScrolledUp = false;

    // Reply to a past message → prepend a quote snippet so the model knows which
    // one this answers (the full thread is already resent as history).
    const quoted = replyingTo ? quotePrefix(replyingTo) + trimmedInput : trimmedInput;
    replyingTo = null;

    // Documents are inlined as <file> blocks AHEAD of the user's own words: the
    // model reads the material first, and the transcript keeps the full text so
    // history, replay and compaction all see exactly what the model saw. The UI
    // parses the blocks back out (ChatMessage) and shows chips, not a wall of
    // text.
    const blocks = readyDocs.map((d) => buildFileBlock(d.name, d.text, d.note)).join("\n\n");
    const text = blocks ? (quoted ? `${blocks}\n\n${quoted}` : blocks) : quoted;

    // Build message content (multimodal if images attached)
    let content: string | ContentPart[];
    if (attachedImages.length > 0) {
      const parts: ContentPart[] = [];
      if (text) {
        parts.push({ type: "text", text });
      }
      for (const url of attachedImages) {
        parts.push({ type: "image_url", image_url: { url } });
      }
      content = parts;
    } else {
      content = text;
    }

    // Label for the queue chip, read before the composer is cleared: a message
    // can be pure attachment, and an empty chip says nothing about what is
    // waiting.
    const nImages = attachedImages.length;
    const make: Make | undefined =
      mode === "picture"
        ? { kind: "picture", model: pictureModel, shape, ...(changeFrom && !nImages ? { from: changeFrom } : {}) }
        : mode === "speech"
          ? { kind: "speech", model: $effectiveTtsModel, voice }
          : undefined;
    const preview =
      trimmedInput ||
      readyDocs.map((d) => d.name).join(", ") ||
      (nImages ? `${nImages} image${nImages > 1 ? "s" : ""}` : "");
    userInput = "";
    attachedImages = [];
    attachedDocs = [];
    imageError = null;
    if (make) leaveModes();

    // This chat is mid-turn: park the finished message and let the turn's own
    // drain send it. Everything it carries (images, documents, quote) is already
    // folded into `content`, so the composer is free for the next one.
    if (isStreaming) {
      queued = [...queued, { content, preview, make }];
      return;
    }

    appendMessage(id, { role: "user", content, ...(make ? { make } : {}) });
    await regenerateFromIndex(id, sessionById(id)!.messages.length - 1);
  }

  // "Another one" under a picture: the same words again, as a new message, so
  // both pictures stay.
  async function anotherPicture(file: { shape?: string; model?: string }, prompt: string, idx: number) {
    if (genId !== null) return;
    const id = $activeChatId;
    const before = messages[idx - 1];
    const make: Make = before?.make ?? { kind: "picture", model: file.model ?? pictureModel, shape: (file.shape || "square") as Shape };
    appendMessage(id, { role: "user", content: before?.make ? before.content : prompt, make });
    userScrolledUp = false;
    await regenerateFromIndex(id, sessionById(id)!.messages.length - 1);
  }

  // Stop. Aborting the local fetch only detaches this VIEWER — the turn runs
  // server-side (that is the whole point: a closed tab doesn't kill it), so the
  // backend kept generating and the next send came back 409 "already
  // generating". Tell the server too. Abort first so the UI stops instantly,
  // then cancel the turn; the DELETE carries no signal of its own so the abort
  // above cannot cancel the cancel.
  async function cancelStreaming() {
    const id = genId ?? $activeChatId;
    abortController?.abort();
    if (!id) return;
    try {
      await fetch(`/api/chats/turn?chatId=${encodeURIComponent(id)}`, { method: "DELETE" });
    } catch {
      showToast("Could not stop the generation on the server");
    }
  }

  // Accept/deny a pending qm config change — unblocks the server-side turn, which
  // then applies (or skips) the change and continues generating.
  async function respondApproval(id: string, accept: boolean) {
    const chatId = $activeChatId;
    // Dismiss the card on click, don't wait for the server's resolved delta —
    // that delta is best-effort (dropped for a slow/re-attached subscriber) and
    // a card that outlives the decision still offers buttons for a change the
    // server already applied. The outcome shows up in the tool step instead.
    patchLast(chatId, (m) => (m.approval?.id === id ? { ...m, approval: { ...m.approval, status: accept ? "applied" : "denied" } } : m));
    try {
      await fetch("/api/chats/turn/approve", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ chatId, id, accept }),
      });
    } catch {
      showToast("Could not send the decision");
    }
  }

  // Web search runs as OpenAI tool-calling, which only the chat/completions
  // endpoint speaks. Other endpoints just chat without the tool.

  // Built-in system prompt prepended ahead of the user's own. Grounds the model
  // with basic honesty/tool guidance. Always on. The date line is deliberately NOT
  // here: it is the chat's frozen ChatSession.dateLine, appended at the END of the
  // system block (see dateLineFor in chatHelpers.ts and stampDate below).
  function basePrompt(
    searchAvailable: boolean,
    wikiAvailable: boolean,
    qmAvailable: boolean,
    youtubeAvailable: boolean,
    modelId: string,
    fetchAvailable = false,
    shoppingPrefs: string | false = false,
    assistantAvailable = false,
    extrasAvailable = false,
    memoryAvailable = false,
  ): string {
    // Persona + tool sub-prompts, all from the active system-prompt selection
    // (built-in default, a named preset, or none). A preset bundles its own tool
    // prompts; fixed options use the shipped defaults. Tool directives are only
    // appended when the matching tool is on, so the choice never breaks them.
    return buildBasePrompt(get(activeSystemPresetStore), get(systemPresetsStore), {
      search: searchAvailable,
      wiki: wikiAvailable,
      qm: qmAvailable,
      youtube: youtubeAvailable,
      fetch: fetchAvailable,
      shopping: shoppingPrefs,
      assistant: assistantAvailable,
      extras: extrasAvailable,
      memory: memoryAvailable,
      // The chat pane renders ```mermaid / ```chart blocks (lib/diagrams.ts), so
      // the model is always told it can draw. Rewrite mode never gets here — it
      // ships REWRITE_SYSTEM instead.
      diagrams: true,
      model: modelId,
    });
  }


  // The per-turn prompt head: the advertised tool set and the system prompt.
  // Shared by the turn itself and by compaction, which must send these exact
  // bytes so its request continues the chat's resident KV instead of evicting
  // it (see compactNow). Anything that differs here is a full re-prefill.
  function turnSetup(id: string, modelId: string, isRewrite: boolean, curSummary: string) {
    // No tools during a rewrite — it's a self-contained text transform.
    // Web search is opt-in (needs SearXNG); the local help wiki is always on so
    // models can answer quartermaster questions.
    const webEnabled = !isRewrite && $webSearchStore;
    const wikiEnabled = !isRewrite;
    // Quartermaster tools (inspect/configure the running instance). Default on.
    const qmEnabled = !isRewrite && $qmToolsStore;
    // Transcript fetching is always available: it needs no config of its own
    // (yt-dlp is resolved server-side) and only fires when the user actually
    // brings up a video. A missing yt-dlp comes back as a clear tool error.
    const ytEnabled = !isRewrite;
    // Finding videos and reading comments are web lookups the user did not bring
    // up, so they ride the web-search toggle instead of costing prefix in every
    // chat. The transcript tool above stays: it fires on a link the user pasted.
    const ytSearchEnabled = ytEnabled && webEnabled;
    // Reading a page pairs with searching: search finds the URL, fetch_page reads
    // the real thing off it. On its own (no search) the model has no way to find
    // a URL, so it rides the same toggle. Shopping mode needs it outright — a
    // price from a snippet is not a price.
    const fetchEnabled = !isRewrite && (webEnabled || $shoppingStore);
    // Clock / calculator / unit converter: local, instant, and correcting a
    // failure mode (confident wrong dates and arithmetic) that shows up in
    // ordinary conversation, so they ride along with the wiki as always-on.
    const assistantEnabled = !isRewrite;
    // Weather + feeds hit the network and only matter to some chats — own toggle.
    const extrasEnabled = !isRewrite && $extraToolsStore;
    // Cross-conversation memory. Opt-in: it writes a store the user has to
    // police, and the remembered facts sit in the system prompt of every chat.
    const memoryEnabled = !isRewrite && $memoryStore;
    // Shopping mode: staged buying helper. Carries the standing prefs line.
    const shoppingPrefs: string | false = !isRewrite && $shoppingStore ? $shoppingPrefsStore : false;
    // Stable per-turn tool set the client advertises; the server dispatches them
    // and enforces the per-turn caps (wiki lookups, web-search rate limits).
    const turnTools = [
      ...(webEnabled ? [WEB_SEARCH_TOOL] : []),
      ...(fetchEnabled ? [FETCH_PAGE_TOOL] : []),
      // Shopping only: outside it, converting money is a rare aside a search can
      // answer, and every advertised tool is prefix the KV cache has to carry.
      ...(!isRewrite && $shoppingStore ? [CONVERT_CURRENCY_TOOL] : []),
      ...(assistantEnabled ? ALWAYS_TOOLS : []),
      ...(assistantEnabled ? [CREATE_FILE_TOOL] : []),
      ...(assistantEnabled && pictures.length ? [CREATE_PICTURE_TOOL] : []),
      ...(assistantEnabled && speechModel ? [READ_ALOUD_TOOL] : []),
      ...(extrasEnabled ? EXTRA_TOOLS : []),
      ...(memoryEnabled ? MEMORY_TOOLS : []),
      ...(wikiEnabled ? [WIKI_TOOL] : []),
      ...(qmEnabled ? [QM_INSPECT_TOOL, QM_CONFIGURE_TOOL] : []),
      ...(ytEnabled ? [YOUTUBE_TOOL] : []),
      ...(ytSearchEnabled ? [YOUTUBE_SEARCH_TOOL, YOUTUBE_COMMENTS_TOOL] : []),
    ];

    const sys = [
      basePrompt(webEnabled, wikiEnabled, qmEnabled, ytEnabled, modelId, fetchEnabled, shoppingPrefs, assistantEnabled, extrasEnabled, memoryEnabled),
      sessionById(id)?.instructions?.trim(),
      // The remembered facts themselves. Below the persona so a memory can never
      // displace the instructions, and above the volatile date line. Every save
      // changes this block and so invalidates the KV prefix of every chat — the
      // price of recall the model does not have to ask for.
      memoryEnabled && memoryBlock($memories),
      curSummary && `Summary of earlier conversation:\n${curSummary}`,
      // Rewrite turns keep the full conversation for context (setting, characters,
      // goals discussed earlier) but add the transform-tool directive on top.
      isRewrite && REWRITE_SYSTEM,
      // The date LAST, and frozen at the chat's first turn (stampDate): a later day
      // is told on the user message instead, so the KV prefix survives midnight.
      // The fallback only covers a side ask on a chat that never ran a turn.
      sessionById(id)?.dateLine ?? dateLineFor(new Date()),
    ]
      .filter(Boolean)
      .join("\n\n");
    return { sys, turnTools, webEnabled, shoppingPrefs };
  }

  // Freeze the chat's date line at its first turn. On a later calendar day, tell
  // the model on the user message that opens this turn (its dateNote, stored so
  // every later request repeats the same bytes) rather than re-rendering the
  // line near the top of the prompt, which would void the chat's KV cache.
  function stampDate(id: string, idx: number) {
    const s = sessionById(id);
    if (!s) return;
    const now = new Date();
    const day = localDay(now);
    if (!s.dateLine) {
      patchSession(id, { dateLine: dateLineFor(now), dateDay: day });
      return;
    }
    if (s.dateDay === day) return;
    const m = s.messages[idx];
    if (m?.role !== "user" || m.dateNote) return;
    const messages = [...s.messages];
    messages[idx] = { ...m, dateNote: dateChangeNote(now) };
    patchSession(id, { messages, dateDay: day });
  }

  // What a mode works on. For reading aloud that is the attached files too, not
  // their wrapping.
  function makeText(make: Make, content: string | ContentPart[]): string {
    const { files, rest } = splitFileBlocks(getTextContent(content));
    return (make.kind === "speech" ? [...files.map((f) => f.text), rest] : [rest]).filter((t) => t.trim()).join("\n\n").trim();
  }

  async function regenerateFromIndex(id: string, idx: number) {
    // Only one turn in flight at a time. Without this, the "Generate response"
    // pill / edit-save (which call here directly, bypassing send()'s isStreaming
    // guard) could fire while a turn is already streaming — overwriting genId and
    // abortController while the old stream keeps running on its captured signal,
    // so two requests hit the backend at once (slot collision, non-consecutive
    // token positions). Refuse instead.
    if (genId !== null) {
      showToast("Wait for the current response to finish");
      return;
    }
    // Capture the model now — the user may switch chats/models while this turn
    // streams in the background; the turn must stay on the model it started on.
    const make = sessionById(id)?.messages[idx]?.make;
    const modelId = make?.model || $selectedModelStore;
    if (!modelId || !sessionById(id)) return;
    // The chat now belongs to this model — reopening it re-selects it.
    if (!make) rememberModel(modelId);

    // Editing/regenerating inside the already-summarized region would make the
    // summary describe messages that no longer match — drop compaction and resend
    // the full history from the start in that case.
    let curSummary = sessionById(id)!.summary ?? "";
    let curCompacted = sessionById(id)!.compactedCount ?? 0;
    if (idx < curCompacted) {
      curSummary = "";
      curCompacted = 0;
      patchSession(id, { summary: undefined, compactedCount: undefined, compactedAt: undefined });
    }
    // This turn measures the real prompt; the post-compaction estimate is done.
    if (pendingCtx?.chatId === id) pendingCtx = null;
    // Remove all messages after the edited user message
    patchSession(id, { messages: sessionById(id)!.messages.slice(0, idx + 1) });
    if (!make) stampDate(id, idx);

    // Rewrite turn? The user message at idx carries the rewrite instruction;
    // its content is the original prose to diff the model's output against.
    const reqUser = sessionById(id)!.messages[idx];
    const rwInstr = reqUser?.rewriteInstruction;
    const isRewrite = typeof rwInstr === "string";
    const original = isRewrite ? getTextContent(reqUser.content) : "";

    genId = id;
    answerDone = false;
    isReasoning = false;
    busyLabel = "";
    prefill = null;
    paint = null;
    reasoningStartTime = 0;
    abortController = new AbortController();
    const signal = abortController.signal;

    // Thinking budget: soft cumulative-thinking cap so models can't loop forever
    // before answering. 0 = off. Enforced server-side at round boundaries — once
    // total thinking passes the budget, thinking is turned off for later rounds
    // (never a mid-generation hard close, which derails a tool-using model
    // mid-search). Rewrites think too: the transform is the hard part of the turn
    // (tone, register, what to keep), and a no-reasoning rewrite is visibly worse.
    const reasoningBudget = $reasoningBudgetStore;
    // One assistant bubble holds the whole turn: reasoning, any web searches
    // (as collapsible sections), and the final reply. The server writes into
    // this bubble (last message) as it streams; the tool plumbing it sends to
    // the model stays server-side and is never shown here.
    appendMessage(id, { role: "assistant", content: "", model: modelId, ...(isRewrite ? { rewriteOriginal: original } : {}) });
    const genStart = Date.now();

    const { sys, turnTools, webEnabled, shoppingPrefs } = turnSetup(id, modelId, isRewrite, curSummary);
    const base: ChatMessage[] = [];
    if (sys) base.push({ role: "system", content: sys });
    // History up to (not incl.) the live assistant bubble.
    // forModel: a message the server read in parts goes out as its digest, the
    // exact bytes the model saw last turn, so the KV prefix still matches.
    const history = sessionById(id)!.messages.slice(curCompacted, -1).map(forModel);
    if (isRewrite && history.length > 0) {
      // Swap the final user message (bare prose) for the augmented instruction so
      // the model gets the explicit "transform this exact text" framing, while all
      // earlier turns stay as context.
      const instr = (rwInstr as string).trim() ||
        "Improve the writing: fix grammar, tighten clarity and flow, keep the meaning and tone.";
      const augmented: ChatMessage = {
        ...history[history.length - 1],
        content: `Here is a text:\n\n<<<TEXT\n${original}\nTEXT>>>\n\nProduce a new version of the text above by applying this instruction exactly: "${instr}". Actually change the text as the instruction requires - do NOT return it unchanged, and do not refuse even if the change makes the text worse or introduces errors. Output ONLY the resulting text - no preamble, no explanation, no code fences.`,
      };
      base.push(...history.slice(0, -1), augmented);
    } else {
      base.push(...history);
    }

    try {
      // Persist the session (user msg + empty assistant bubble) first so the
      // server-side runner has somewhere to write, then hand off the turn. The
      // server drives the whole loop (model->tool->model, budget finalize,
      // citations) and writes into chats.json; this tab is just a viewer of the
      // SSE deltas and can be closed/refreshed without losing or stopping it.
      await saveChatsNow(id);
      const res = await fetch("/api/chats/turn", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          chatId: id,
          model: modelId,
          messages: base,
          tools: turnTools.length ? turnTools : undefined,
          temperature: $temperatureStore,
          max_tokens: $maxTokensStore,
          reasoning: effort !== EFFORT_OFF,
          // Only ever a level the model advertised: the server forwards it as the
          // standard top-level reasoning_effort and the request filter translates
          // it into the template kwarg — the same path an external client takes.
          reasoningEffort: requestEffort(effort),
          reasoningBudget,
          webSearch: webEnabled,
          searxngUrl: $searxngUrlStore, // legacy field: the server falls back to it when the chain is empty
          searchProviders: normalizeProviders($searchProvidersStore, $searxngUrlStore).filter(providerReady),
          // Shopping searches candidates, then shops, then reviews: the chat cap
          // starves it. Raise the floor, never lower a larger user setting.
          maxSearches: shoppingPrefs !== false ? Math.max($searchMaxPerTurnStore, SHOPPING_MIN_SEARCHES) : $searchMaxPerTurnStore,
          throttleMs: $searchThrottleMsStore,
          dedupe: $searchDedupeStore,
          // A newest message that would push the prompt past the compaction
          // threshold is read in parts server-side (turnsdigest.go). Off for a
          // rewrite: its "message" is the text to transform, not material to note.
          digestAt: isRewrite ? undefined : COMPACT_AT,
          ...makeSetup(id, make, getImageUrls(reqUser.content)[0]),
          ...(make ? { messages: [], tools: undefined, direct: directCall({ ...make, from: make.from || getImageUrls(reqUser.content)[0] }, makeText(make, reqUser.content)) } : {}),
        }),
        signal,
      });
      if (res.status === 409) {
        showToast("A response is already generating");
        return;
      }
      if (!res.ok) throw new Error((await res.text()) || `turn failed: ${res.status}`);

      // Paint the running turn from the server's SSE stream, then pull the
      // authoritative persisted copy (the server owns reasoning/gen time,
      // searches and citations) so the local view matches disk exactly.
      await viewServerTurn(id, signal);
      await syncSessionFromServer(id);
      // Naming or folding the chat would load the chat model for nothing.
      if (make) return;
      // Turn complete — fold older turns into the summary if near the ctx limit.
      await maybeCompact(id, modelId, signal);
      // First exchange done → let the model name the chat. Awaited (not fired
      // and forgotten) so genId stays held until it finishes: a fire-and-forget
      // title request would still be streaming on the same backend after the
      // finally resets genId, and the user's next turn would then hit the model
      // concurrently — two requests, one slot, non-consecutive token positions.
      await maybeTitle(id, modelId, signal);
    } catch (error) {
      if (error instanceof Error && error.name === "AbortError") {
        // User cancelled, keep partial response
        // If we were still reasoning, record the time
        if (isReasoning && reasoningStartTime > 0) {
          const reasoningTimeMs = Date.now() - reasoningStartTime;
          patchLast(id, (m) => ({ ...m, reasoningTimeMs }));
        }
        // Empty-bubble cleanup happens in finally (covers aborts that end the
        // stream gracefully, with no throw to catch).
      } else {
        // Show error in the assistant message
        const errorMessage = error instanceof Error ? error.message : "An error occurred";
        patchLast(id, (m) => ({ ...m, content: m.content + `\n\n**Error:** ${errorMessage}` }));
      }
    } finally {
      const genTimeMs = Date.now() - genStart;
      patchLast(id, (m) => (m.role === "assistant" ? { ...m, genTimeMs } : m));
      // Cancelled/failed/returned before producing anything → drop the blank
      // assistant turn so the chat never keeps an empty bubble (incl. cancelling
      // during model load, which can end the stream without throwing).
      const last = sessionById(id)?.messages.at(-1);
      if (
        last?.role === "assistant" &&
        typeof last.content === "string" &&
        last.content.trim() === "" &&
        !(last.reasoning_content || "").trim() &&
        !(last.searches && last.searches.length)
      ) {
        patchSession(id, { messages: sessionById(id)!.messages.slice(0, -1) });
      }
      genId = null;
      answerDone = false;
      isReasoning = false;
      busyLabel = "";
      prefill = null;
      paint = null;
      abortController = null;
    }

    // Drain a message queued while this turn was streaming. Recurses through
    // regenerateFromIndex, so a backlog sends sequentially. Skip if the user
    // cancelled (aborted) — leftover queue is theirs to resend or clear.
    if (queued.length > 0 && !signal.aborted) {
      const [next, ...rest] = queued;
      queued = rest;
      appendMessage(id, { role: "user", content: next.content, ...(next.make ? { make: next.make } : {}) });
      await regenerateFromIndex(id, sessionById(id)!.messages.length - 1);
    }
  }

  // View a server-side turn: stream its SSE deltas onto the assistant bubble
  // until the server signals done/error. Reconnect-safe — on (re)subscribe the
  // server first replays a full snapshot (replace=true) then live deltas, so a
  // refreshed tab syncs and tails. 204 = that chat is no longer generating (the
  // finished answer already lives in chats.json).
  async function viewServerTurn(id: string, signal: AbortSignal) {
    const res = await fetch(`/api/chats/turn/stream?chatId=${encodeURIComponent(id)}`, { signal });
    if (res.status === 204 || !res.body) return;
    if (!res.ok) throw new Error(`stream failed: ${res.status}`);
    // A turn is running on the folded prompt: the live KV reading is real again.
    if (pendingCtx?.chatId === id) pendingCtx = null;
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buf = "";
    try {
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        buf += decoder.decode(value, { stream: true });
        let nl: number;
        while ((nl = buf.indexOf("\n\n")) >= 0) {
          const frame = buf.slice(0, nl);
          buf = buf.slice(nl + 2);
          const line = frame.split("\n").find((l) => l.startsWith("data:"));
          if (!line) continue;
          let d: any;
          try {
            d = JSON.parse(line.slice(5).trim());
          } catch {
            continue;
          }
          applyServerDelta(id, d);
          if (d.kind === "done" || d.kind === "error") return;
        }
      }
    } finally {
      try {
        await reader.cancel();
      } catch {}
    }
  }

  // Apply one SSE delta to the live assistant bubble. replace=true carries a full
  // snapshot (sent once on subscribe); otherwise it's an incremental append.
  function applyServerDelta(id: string, d: any) {
    switch (d.kind) {
      case "reasoning":
        if (!isReasoning) {
          isReasoning = true;
          reasoningStartTime = Date.now();
        }
        patchLast(id, (m) => ({
          ...m,
          reasoning_content: d.replace ? d.text || "" : (m.reasoning_content || "") + (d.text || ""),
        }));
        break;
      case "content":
        if (isReasoning) {
          const reasoningTimeMs = Date.now() - reasoningStartTime;
          isReasoning = false;
          patchLast(id, (m) => ({ ...m, reasoningTimeMs }));
        }
        patchLast(id, (m) => ({
          ...m,
          content: d.replace ? d.text || "" : (m.content || "") + (d.text || ""),
        }));
        break;
      case "thinkMs":
        // Duration of one closed inline <think> span (replace=true carries the
        // whole array as a snapshot on subscribe).
        patchLast(id, (m) => ({
          ...m,
          thinkMs: d.replace ? (d.data ?? []) : [...(m.thinkMs ?? []), d.genMs],
        }));
        break;
      case "titles":
        // Reasoning-box titles from the CPU title model, always a full snapshot
        // (computed once at end of turn).
        patchLast(id, (m) => ({
          ...m,
          reasoningTitle: d.data?.reasoningTitle ?? "",
          thinkTitles: d.data?.thinkTitles ?? [],
        }));
        break;
      case "search": {
        const search = d.data?.search;
        const citations = d.data?.citations;
        if (search) {
          patchLast(id, (m) => ({
            ...m,
            ...(citations ? { citations } : {}),
            searches: [...(m.searches ?? []), search],
          }));
          // The model just wrote to the memory store server-side; re-read it so
          // Settings → Memory (and the next turn's injected block) reflect the
          // change without a page reload.
          if (search.kind === "memory") void loadMemories();
        }
        break;
      }
      case "busy":
        // "" = nothing running; the label is shown verbatim.
        busyLabel = d.text || "";
        break;
      case "prefill":
        // total 0 = prefill over (first token, or the round ended).
        prefill = d.total > 0 ? { done: d.done || 0, total: d.total } : null;
        break;
      case "paint":
        paint = d.data ?? null;
        break;
      case "approval":
        // A qm config change awaiting accept/deny (or its resolved outcome).
        // Lives on the bubble only for the turn; the post-turn sync drops it.
        if (d.data) patchLast(id, (m) => ({ ...m, approval: d.data }));
        break;
      case "answer":
        // Prose is final; the stream stays open for the `titles` snapshot and
        // `done`. Carries genMs so the footer's timing is right immediately.
        busyLabel = "";
        prefill = null;
        paint = null;
        answerDone = true;
        if (d.genMs) patchLast(id, (m) => (m.role === "assistant" ? { ...m, genTimeMs: d.genMs } : m));
        break;
      case "done":
        busyLabel = "";
        prefill = null;
        paint = null;
        answerDone = true;
        if (d.genMs) patchLast(id, (m) => (m.role === "assistant" ? { ...m, genTimeMs: d.genMs } : m));
        break;
      case "error":
        patchLast(id, (m) => ({ ...m, content: (m.content || "") + `\n\n**Error:** ${d.msg || "error"}` }));
        break;
    }
  }

  // Replace one session's messages with the server's authoritative copy after a
  // turn finishes — the server-owned fields (searches, citations, reasoning/gen
  // time, compaction boundary) are the truth; the delta view is best-effort.
  async function syncSessionFromServer(id: string) {
    try {
      const r = await fetch("/api/chats");
      if (!r.ok) return;
      const arr = await r.json();
      const sess = Array.isArray(arr) ? arr.find((s: any) => s.id === id) : null;
      if (sess) patchSession(id, { messages: sess.messages, summary: sess.summary, compactedCount: sess.compactedCount, compactedAt: sess.compactedAt });
    } catch {}
  }

  // On (re)mount, reattach to a turn the server is still running for this user —
  // e.g. the tab was closed/refreshed mid-generation. The turn keeps running
  // server-side regardless; this just resumes viewing + the post-turn steps.
  async function attachIfGenerating() {
    if (genId !== null) return; // this tab already owns a turn
    let id = "";
    try {
      const r = await fetch("/api/chats/turn/state");
      if (!r.ok) return;
      const st = await r.json();
      if (!st.running || !st.chatId) return;
      id = st.chatId;
    } catch {
      return;
    }
    genId = id;
    answerDone = false;
    isReasoning = false;
    busyLabel = "";
    prefill = null;
    paint = null;
    reasoningStartTime = 0;
    abortController = new AbortController();
    const signal = abortController.signal;
    const modelId = $selectedModelStore;
    try {
      await viewServerTurn(id, signal);
      await syncSessionFromServer(id);
      if (!signal.aborted && modelId) {
        await maybeCompact(id, modelId, signal);
        await maybeTitle(id, modelId, signal);
      }
    } catch {
      // ignore — partial answer is persisted server-side
    } finally {
      genId = null;
      answerDone = false;
      isReasoning = false;
      busyLabel = "";
      prefill = null;
      paint = null;
      abortController = null;
    }
  }

  // Name the chat once, asked in place on the conversation the model holds
  // (titleInPlace). Best-effort, and it is tried ONCE: a failure or an empty
  // reply still sets `titled`, leaving the first-message heuristic title, so a
  // model that cannot title does not pay a request after every turn. Only an
  // abort or a 409 (a turn already running) leaves it for the next turn.
  async function maybeTitle(id: string, modelId: string, signal: AbortSignal) {
    const session = sessionById(id);
    if (!session || session.titled) return;
    if (!session.messages.some((m) => m.role === "assistant" && typeof m.content === "string" && m.content.trim())) return;
    let title = "";
    try {
      title = await titleInPlace(liveTurn(id, modelId, TITLE_PROMPT), signal);
    } catch (e) {
      if (signal.aborted || (e instanceof Error && e.name === "AbortError")) return;
      if (e instanceof TitleError && e.status === 409) return;
      console.warn("chat title failed, keeping the heuristic title:", e);
    }
    // The user may have renamed the chat while the model was thinking.
    if (sessionById(id)?.titled) return;
    // no bump: a late title should not reorder the rail
    patchSession(id, title ? { title, titled: true } : { titled: true });
  }

  // The body the next turn would send (system prompt, the uncompacted history,
  // tools), with `instruction` as one more user message. Sent to
  // /api/chats/compact it is a continuation of the resident KV, so a side ask
  // (a summary, a title) neither evicts the chat nor prefills it cold.
  function liveTurn(id: string, modelId: string, instruction: string): Record<string, unknown> {
    const s = sessionById(id)!;
    const { sys, turnTools } = turnSetup(id, modelId, false, s.summary ?? "");
    const messages: ChatMessage[] = [];
    if (sys) messages.push({ role: "system", content: sys });
    messages.push(...(s.messages.slice(s.compactedCount ?? 0) as ChatMessage[]).map(forModel));
    messages.push({ role: "user", content: instruction });
    return { chatId: id, model: modelId, messages, tools: turnTools.length ? turnTools : undefined };
  }

  // Auto-compact: once the live server KV usage crosses COMPACT_AT, fold every
  // message up to the last KEEP_RECENT into the running summary by advancing the
  // compaction boundary. The messages stay in the list (UI keeps showing them);
  // they just stop being resent to the model. Best-effort: any failure leaves
  // the conversation untouched.
  async function maybeCompact(id: string, modelId: string, signal: AbortSignal) {
    const bm = get(backendMetrics)[modelId];
    if (!bm || !bm.n_ctx || bm.kv_cache_usage_ratio < COMPACT_AT) return;
    await compactNow(id, modelId, signal);
  }

  // The compaction itself, shared by the automatic path and the manual
  // /compact command. Returns how many messages the boundary moved by (0 =
  // nothing to fold), or -1 if the summary call failed — the manual path needs
  // to tell the user which of the three happened, the auto path ignores it.
  async function compactNow(id: string, modelId: string, signal: AbortSignal): Promise<number> {
    const s = sessionById(id);
    if (!s) return 0;
    const msgs = s.messages;
    const curCompacted = s.compactedCount ?? 0;

    // Snap the boundary forward to a user message so the kept slice starts a
    // clean turn (never an orphaned assistant/tool reply whose tool_calls were
    // summarized away).
    let boundary = msgs.length - KEEP_RECENT;
    while (boundary < msgs.length && msgs[boundary].role !== "user") boundary++;
    if (boundary <= curCompacted) return 0; // nothing new to summarize

    compactingId = id;
    try {
      const { text, heldTokens, heldChars } = await summarizeLive(id, modelId, boundary, signal);
      if (signal.aborted) return 0;
      const len = sessionById(id)?.messages.length ?? msgs.length;
      patchSession(id, { summary: text, compactedCount: boundary, compactedAt: len });
      const kept = promptChars(id, modelId, text, msgs.slice(boundary));
      pendingCtx = { chatId: id, model: modelId, tokens: estimateKeptTokens(heldTokens, heldChars, kept) };
      return boundary - curCompacted;
    } catch (e) {
      if (e instanceof Error && e.name === "AbortError") throw e;
      console.error("compact failed:", e);
      compactError = e instanceof Error ? e.message : String(e);
      return -1;
    } finally {
      compactingId = "";
    }
  }

  // The summary as one more user turn on the conversation the model already
  // holds: the same system prompt, tools and history the next turn would send,
  // under the same chat id, so the slot's KV is reused instead of evicted (and,
  // on a hybrid model, a multi-GB snapshot is not written for it). A rewrite turn
  // sent different bytes for its last message, so after one the reuse is partial;
  // that costs prefill, not correctness.
  //
  // Falls back to the standalone summary request if this fails: that one evicts
  // the chat, but it still compacts, and a chat that cannot compact overflows.
  //
  // Also returns the exchange's measured size (heldTokens over heldChars) for
  // the context-bar estimate; the fallback measures nothing the next turn will
  // resemble, so it returns 0 tokens and the estimate uses a flat ratio.
  async function summarizeLive(
    id: string,
    modelId: string,
    boundary: number,
    signal: AbortSignal,
  ): Promise<{ text: string; heldTokens: number; heldChars: number }> {
    const s = sessionById(id)!;
    const summary = s.summary ?? "";
    const curCompacted = s.compactedCount ?? 0;
    // `?.`: a tail with no user message in it snaps the boundary to the end.
    const turn = liveTurn(id, modelId, compactInPlacePrompt(!!summary, getTextContent(s.messages[boundary]?.content ?? "")));
    try {
      const r = await summarizeInPlace(turn, signal);
      const heldChars =
        JSON.stringify(turn.tools ?? []).length + textChars(turn.messages as ChatMessage[]) + r.text.length;
      return { text: r.text, heldTokens: r.tokens, heldChars };
    } catch (e) {
      if (e instanceof Error && e.name === "AbortError") throw e;
      console.warn("in-place compaction failed, falling back:", e);
      // Summarize only the newly-folded slice; `summary` already covers the prefix.
      const text = await summarizeConversation(modelId, (s.messages.slice(curCompacted, boundary) as ChatMessage[]).map(forModel), summary, signal);
      return { text, heldTokens: 0, heldChars: 0 };
    }
  }

  // Characters of what a message list puts in front of the model: text plus
  // tool-call arguments. Only ever compared against another count made the same
  // way, so the template's own framing tokens cancel out of the ratio.
  function textChars(messages: ChatMessage[]): number {
    let n = 0;
    for (const m of messages) {
      n += getTextContent(forModel(m).content ?? "").length;
      if (m.tool_calls?.length) n += JSON.stringify(m.tool_calls).length;
    }
    return n;
  }

  // Characters of the prompt the next turn sends after a fold: the system prompt
  // rebuilt around the new summary, the tools, and the kept tail.
  function promptChars(id: string, modelId: string, summary: string, kept: ChatMessage[]): number {
    const { sys, turnTools } = turnSetup(id, modelId, false, summary);
    return (sys?.length ?? 0) + JSON.stringify(turnTools).length + textChars(kept);
  }

  // Manual compaction: "/compact" typed into the composer. Same fold as the
  // automatic one, minus the KV-usage threshold — the point of asking for it by
  // hand is to compact BEFORE the window is nearly full (e.g. right before a
  // long tool-heavy turn), so a "not full enough yet" refusal would defeat it.
  async function runManualCompact(id: string) {
    const modelId = $selectedModelStore;
    if (!modelId) {
      showToast("Select a model first");
      return;
    }
    if (isStreaming) {
      showToast("Wait for the current response to finish");
      return;
    }
    if (compactingId) {
      showToast("Already compacting");
      return;
    }
    compactError = "";
    const moved = await compactNow(id, modelId, new AbortController().signal);
    if (moved > 0) {
      showToast(`Compacted ${moved} message${moved === 1 ? "" : "s"}`, 5000);
    } else if (moved === 0) {
      showToast(`Nothing to compact; the last ${KEEP_RECENT} messages always stay verbatim`, 5000);
    } else {
      showToast(`Compaction failed: ${compactError || "the conversation is unchanged"}`, 5000);
    }
  }

  async function editMessage(idx: number, newContent: string, images: string[] = []) {
    if (isStreaming) return;
    const id = $activeChatId;
    // Rebuild the content the same way sendMessage does: multimodal parts while
    // any attachment survived the edit, a plain string once they are all gone,
    // so a message whose last image was removed stops being a vision turn.
    let content: string | ContentPart[] = newContent;
    if (images.length > 0) {
      const parts: ContentPart[] = [];
      if (newContent) parts.push({ type: "text", text: newContent });
      for (const url of images) parts.push({ type: "image_url", image_url: { url } });
      content = parts;
    }
    // Update the user message at the specified index
    patchSession(id, {
      // The digest described the OLD text: drop it so the edit is read afresh.
      messages: sessionById(id)!.messages.map((msg, i) => {
        if (i !== idx) return msg;
        const { digest: _d, digestInfo: _di, ...rest } = msg;
        return { ...rest, content };
      }),
    });
    // Trigger a new chat request with the updated messages
    await regenerateFromIndex(id, idx);
  }

  function handleKeyDown(event: KeyboardEvent) {
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      sendMessage();
    } else if (event.key === "Escape" && isStreaming) {
      event.preventDefault();
      cancelStreaming();
    }
  }


  async function processImageFiles(files: File[]): Promise<void> {
    if (attachedImages.length + files.length > MAX_IMAGES_PER_MESSAGE) {
      imageError = `Maximum ${MAX_IMAGES_PER_MESSAGE} images per message`;
      return;
    }

    for (const file of files) {
      const error = validateImageFile(file);
      if (error) {
        imageError = error;
        return;
      }
    }

    try {
      const dataUrls = await Promise.all(files.map(fileToDataUrl));
      attachedImages = [...attachedImages, ...dataUrls];
    } catch (error) {
      imageError = error instanceof Error ? error.message : "Failed to process images";
    }
  }

  let docSeq = 0;
  function patchDoc(id: string, patch: Partial<AttachedDoc>) {
    attachedDocs = attachedDocs.map((d) => (d.id === id ? { ...d, ...patch } : d));
  }

  // Read one document into the text the model will actually see.
  async function extractDoc(file: File): Promise<{ text: string; note?: string }> {
    if (file.size > MAX_DOC_BYTES) {
      throw new Error(`"${file.name}" is ${(file.size / 1024 / 1024).toFixed(0)}MB, too large to read.`);
    }
    const kind = classifyAttachment(file);
    if (kind === "pdf") {
      const { text, pages } = await extractPdfText(file);
      return { text, note: `${pages} page${pages === 1 ? "" : "s"}` };
    }
    if (kind === "docx") return { text: await extractDocxText(file), note: "Word document" };
    if (kind === "audio") {
      // The only attachment that costs a model load: transcription runs on the
      // ASR backend, which shares the one GPU pool with the chat model.
      const asr = pickTranscribeModel($models);
      if (!asr) throw new Error("No transcription model is installed, so audio can't be attached.");
      if (asr.state !== "ready") showToast(`Loading ${asr.name} to transcribe; this swaps out the chat model`);
      const res = await transcribeAudio(asr.id, file);
      const text = (res.text ?? "").trim();
      if (!text) throw new Error(`Nothing was transcribed from "${file.name}".`);
      return { text, note: `transcribed by ${asr.name}` };
    }
    return { text: await readTextFile(file) };
  }

  // Extraction is async and can be slow (a big PDF, a model swap for audio), so
  // each file gets its chip immediately and fills in when it lands.
  async function processDocFiles(files: File[]): Promise<void> {
    if (attachedDocs.length + files.length > MAX_DOCS_PER_MESSAGE) {
      imageError = `Maximum ${MAX_DOCS_PER_MESSAGE} files per message`;
      return;
    }
    for (const file of files) {
      const id = `d${docSeq++}`;
      const kind = classifyAttachment(file);
      attachedDocs = [
        ...attachedDocs,
        { id, name: file.name, kind: kind === "image" || !kind ? "text" : kind, text: "", tokens: 0, status: "loading" },
      ];
      try {
        const { text, note } = await extractDoc(file);
        const tokens = estimateTokens(text);
        // Budget against what the OTHER attachments claim — not this one's own
        // zero-token placeholder, which is still in the list.
        const used = attachedDocs.filter((d) => d.id !== id).reduce((n, d) => n + d.tokens, 0);
        const tooBig = oversizeError(file.name, tokens, docCtx, used);
        if (tooBig) throw new Error(tooBig);
        patchDoc(id, { text, tokens, note, status: "ready" });
      } catch (e) {
        const msg = e instanceof Error ? e.message : "Could not read this file";
        patchDoc(id, { status: "error", error: msg });
        imageError = msg;
      }
    }
  }

  // One entry point for the picker, drag-drop and paste: sort what arrived, then
  // let each path complain for itself.
  async function processFiles(files: File[]): Promise<void> {
    imageError = null;
    const images: File[] = [];
    const docs: File[] = [];
    const rejected: string[] = [];
    for (const f of files) {
      const kind = classifyAttachment(f);
      if (kind === "image") images.push(f);
      else if (kind) docs.push(f);
      else rejected.push(f.name);
    }
    if (images.length > 0) {
      if (mode === "picture") {
        changeFrom = "";
        attachedImages = [];
        await processImageFiles(images.slice(0, 1));
      } else if (!canAttach) {
        imageError = "This model can't read images. Pick a vision model, or attach a document instead.";
      } else {
        swapToVision();
        await processImageFiles(images);
      }
    }
    if (docs.length > 0) await processDocFiles(docs);
    if (rejected.length > 0 && !imageError) {
      imageError = `Can't read ${rejected.join(", ")}: unsupported file type.`;
    }
  }

  function handleFileSelect(event: Event) {
    const input = event.target as HTMLInputElement;
    if (input.files && input.files.length > 0) {
      void processFiles(Array.from(input.files));
    }
    // Reset the input so the same file can be selected again
    input.value = "";
  }

  function removeImage(idx: number) {
    attachedImages = attachedImages.filter((_, i) => i !== idx);
    imageError = null;
  }

  function removeDoc(id: string) {
    attachedDocs = attachedDocs.filter((d) => d.id !== id);
    imageError = null;
  }

  // Paste a screenshot or a copied file straight into the composer. Only acts on
  // FILE clipboard items — pasted text falls through to the default handler.
  async function handlePaste(event: ClipboardEvent) {
    const items = event.clipboardData?.items;
    if (!items) return;
    const files: File[] = [];
    for (const it of items) {
      if (it.kind !== "file") continue;
      const f = it.getAsFile();
      if (f) files.push(f);
    }
    if (files.length === 0) return; // plain text → let the browser handle it
    event.preventDefault();
    await processFiles(files);
  }

  // Drop anywhere in the chat pane, not just on the composer: the transcript is
  // most of the surface, and aiming at a 2rem-tall textarea is the kind of
  // precision a drag shouldn't need.
  async function handleDrop(files: File[], skipped: string[]) {
    if (files.length > 0) await processFiles(files);
    else imageError = null;
    // processFiles clears imageError first, so a folder can only be reported
    // once the file half has had its say.
    if (skipped.length > 0 && !imageError) {
      imageError = `Can't attach ${skipped.join(", ")}: drop the files, not the folder.`;
    }
  }
</script>

{#snippet cfgTip(text: string)}
  <span class="inline-flex shrink-0 cursor-help text-txtsecondary/70 hover:text-txtsecondary" use:tooltip={text}>
    <HelpCircle class="w-3.5 h-3.5" />
  </span>
{/snippet}

{#snippet toolRow(id: string, Icon: typeof Search, name: string, desc: string, help: string, checked: boolean, set: (v: boolean) => void)}
  <label class="grid grid-cols-[1rem_1fr_auto] gap-2.5 items-start py-2 cursor-pointer" for={id}>
    <Icon class="w-4 h-4 mt-0.5 text-txtsecondary" />
    <span class="min-w-0">
      <span class="flex items-center gap-1.5 text-[0.8125rem] text-txtmain">{name} {@render cfgTip(help)}</span>
      <span class="block text-micro leading-snug text-txtsecondary mt-0.5">{desc}</span>
    </span>
    <Toggle {id} {checked} onchange={set} />
  </label>
{/snippet}

<!-- Config sidebar: the chat's per-user knobs, docked right of the thread. It
     pushes the column rather than floating over it, so the last message and the
     composer stay readable while a knob is being turned. -->
{#snippet chatSettingsPanel()}
  <aside class="w-[18.75rem] h-full flex flex-col min-h-0 bg-rail border-l border-card-border-inner">
    <div class="flex items-center gap-2 pl-4 pr-2 h-10 border-b border-card-border-inner shrink-0">
      <SlidersHorizontal class="w-3.5 h-3.5 text-txtsecondary" />
      <span class="text-micro font-medium text-txtsecondary">Chat settings</span>
      <button class="icon-btn ml-auto" onclick={() => (showSettings = false)} use:tooltip={"Close"} aria-label="Close chat settings">
        <X class="w-4 h-4" />
      </button>
    </div>

    <div class="flex-1 min-h-0 overflow-y-auto pretty-scroll">
      <!-- What the message box does. One at a time; picking the lit one again goes
           back to plain chat, as does the X on the box itself. -->
      <div class="px-2 pb-2 pt-3 border-b border-card-border-inner">
        <div class="mb-1 px-2 text-micro font-medium text-txtsecondary">What to do</div>
        {#each modeItems as item (item.key)}
          {@const Icon = item.icon}
          <button
            type="button"
            class="grid w-full grid-cols-[1rem_1fr_auto] items-start gap-2.5 rounded-md px-2 py-1.5 text-left transition-colors {item.active ? 'bg-sel' : 'hover:bg-surface'}"
            aria-pressed={item.active}
            onclick={() => {
              item.onToggle();
              // The sheet covers the box it just changed.
              if ($narrowStore) showSettings = false;
            }}
          >
            <Icon class="mt-0.5 h-4 w-4 {item.active ? 'text-primary' : 'text-txtsecondary'}" />
            <span class="min-w-0">
              <span class="block text-[0.8125rem] text-txtmain">{item.label}</span>
              <span class="block text-micro leading-snug text-txtsecondary">{item.description}</span>
            </span>
            {#if item.active}<Check class="mt-0.5 h-4 w-4 text-primary" />{/if}
          </button>
        {/each}
      </div>

      <div class="px-4 py-3.5 border-b border-card-border-inner">
        <label class="flex items-center gap-1.5 mb-2.5 text-micro font-medium text-txtsecondary" for="temperature">
          Temperature {@render cfgTip("Higher gives the model more freedom to be creative and varied; lower keeps it focused and predictable.")}
          <span class="ml-auto normal-case tracking-normal text-xs font-medium text-txtmain">{TEMP_LABELS[nearestTempIdx($temperatureStore)]}</span>
        </label>
        <input
          id="temperature"
          type="range"
          min="0"
          max={TEMP_STEPS.length - 1}
          step="1"
          class="w-full accent-primary"
          value={nearestTempIdx($temperatureStore)}
          oninput={(e) => temperatureStore.set(TEMP_STEPS[+e.currentTarget.value])}
        />
        <!-- One tick per stop: the slider is a 5-way choice, not a continuum. -->
        <div class="flex justify-between px-[0.4rem] -mt-0.5" aria-hidden="true">
          {#each TEMP_STEPS as _, i (i)}
            <span class="w-1 h-1 rounded-full {i <= nearestTempIdx($temperatureStore) ? 'bg-primary' : 'bg-txtsecondary/50'}"></span>
          {/each}
        </div>
        <div class="flex justify-between mt-1.5 text-micro text-txtsecondary">
          <span>{TEMP_LABELS[0]}</span>
          <span>{TEMP_LABELS[TEMP_LABELS.length - 1]}</span>
        </div>
      </div>

      <div class="px-4 py-3.5 border-b border-card-border-inner">
        <div class="flex items-center gap-1.5 mb-2.5 text-micro font-medium text-txtsecondary">
          <Brain class="w-3.5 h-3.5" /> Reasoning {@render cfgTip(
            effortLadder.length > 0
              ? "How hard this model thinks before answering. The levels come from the model's own chat template. Changing it rewrites the top of the system prompt, so it re-reads the conversation, so pick one and stay on it. Thinking Budget does not apply at these levels."
              : "Let the model think before answering (for reasoning-capable models). This model's template has no effort levels, so it is on or off.",
          )}
        </div>
        <!-- A segmented row reads at a glance; past five rungs the labels stop
             fitting 300px, so a long ladder falls back to the dropdown. -->
        {#if effortChoices.length <= 5}
          <div class="seg w-full" role="group" aria-label="Reasoning effort">
            {#each effortChoices as opt (opt.value)}
              <button class="flex-1" aria-pressed={effort === opt.value} onclick={() => reasoningEffortStore.set(opt.value)}>{opt.label}</button>
            {/each}
          </div>
        {:else}
          <Select
            value={effort}
            onchange={(v) => reasoningEffortStore.set(v)}
            ariaLabel="Reasoning effort"
            class="w-full normal-case"
            options={effortChoices.map((opt) => ({ value: opt.value, label: opt.label }))}
          />
        {/if}
      </div>

      <div class="px-4 py-2.5 border-b border-card-border-inner">
        <div class="mt-1 mb-0.5 text-micro font-medium text-txtsecondary">Tools</div>
        {@render toolRow("chat-websearch", Search, "Web search", "Search the web for fresh facts.", "Let the model search the web (via SearXNG) for fresh facts. Needs a tool-calling model. URL + rate limits are in the side-rail Settings.", $webSearchStore, (v) => webSearchStore.set(v))}
        {@render toolRow("chat-extratools", CloudSun, "Weather & feeds", "Live weather and any RSS/Atom feed.", "Let the model read the live weather (Open-Meteo) and any RSS/Atom feed.", $extraToolsStore, (v) => extraToolsStore.set(v))}
        {@render toolRow("chat-memory", BrainCircuit, "Memory", "Remember lasting facts about you across chats.", "Let the model remember lasting facts about you across conversations. Remembered facts are added to every chat's system prompt; read, edit and delete them in Settings → Memory.", $memoryStore, (v) => memoryStore.set(v))}
        {@render toolRow("chat-qmtools", Wrench, "QM tools", "Inspect and tune this Quartermaster.", "Let the model inspect and tune this Quartermaster instance - list installed models, read live VRAM/config, and change settings (hot-reloads, no eviction). Needs a tool-calling model. Requires -generate for edits.", $qmToolsStore, (v) => qmToolsStore.set(v))}
      </div>

      <div class="px-4 py-3.5 border-b border-card-border-inner">
        <div class="flex items-center gap-1.5 mb-2.5 text-micro font-medium text-txtsecondary">
          Instructions {@render cfgTip("Standing instructions for THIS chat only, layered on top of the built-in prompt. Saved with the conversation.")}
        </div>
        <button
          type="button"
          class="w-full text-left px-3 py-2.5 rounded-lg border border-dashed border-btn-border text-xs leading-snug hover:border-primary transition-colors {activeSession?.instructions?.trim() ? 'text-txtmain' : 'text-txtsecondary'}"
          onclick={openSysPrompt}
        >
          <span class="line-clamp-3">{activeSession?.instructions?.trim() || "Add instructions for this chat…"}</span>
        </button>
      </div>

      {#if $shoppingStore}
        <div class="px-4 py-3.5 border-b border-card-border-inner">
          <label class="flex items-center gap-1.5 mb-2.5 text-micro font-medium text-txtsecondary" for="chat-shopping-prefs">
            <ShoppingCart class="w-3.5 h-3.5" /> Shopping preferences
            {@render cfgTip("Where you buy: country, currency and the shops you prefer. Standing setting - the assistant searches these first instead of asking every time.")}
          </label>
          <input
            id="chat-shopping-prefs"
            type="text"
            class="w-full px-2.5 py-1.5 rounded-md border border-card-border bg-background focus:outline-none focus:border-primary text-xs"
            placeholder="e.g. Romania, RON, prefer emag.ro and altex.ro"
            bind:value={$shoppingPrefsStore}
          />
        </div>
      {/if}
    </div>
  </aside>
{/snippet}

<!-- Drawn where the chat ended when it was compacted, so a fresh /compact shows
     up as the newest line instead of somewhere far up the scrollback. -->
{#snippet compactMarker()}
  <div
    class="flex items-center gap-2 my-3 text-micro text-txtsecondary"
    use:tooltip={`The first ${compactedCount} messages are summarized for the model; they're still shown here but not resent.`}
  >
    <span class="flex-1 h-px bg-card-border"></span>
    <span class="inline-flex items-center gap-1">
      <Brain class="w-3 h-3" /> Compacted - model sees a summary{compactKept > 0 ? ` + the last ${compactKept} message${compactKept === 1 ? "" : "s"}` : ""}
    </span>
    <span class="flex-1 h-px bg-card-border"></span>
  </div>
{/snippet}

{#snippet chatHeaderRight()}
  <!-- Context-window usage (yellow → orange → red) with the used/max readout.
       Clicking compacts on demand, the same as typing /compact. -->
  {#if ctxN > 0 && !fresh}
    <button
      type="button"
      class="flex items-center gap-2 px-1.5 h-7 rounded hover:bg-secondary transition-colors"
      onclick={() => runManualCompact($activeChatId)}
      use:tooltip={ctxEstimate != null
        ? `Context ~${fmtTokens(ctxUsed)} / ${fmtTokens(ctxN)} tokens (~${Math.round(ctxRatio * 100)}%), estimated for the next message after compaction · click to compact now`
        : `Context ${fmtTokens(ctxUsed)} / ${fmtTokens(ctxN)} tokens (${Math.round(ctxRatio * 100)}%) · click to compact now`}
    >
      <span class="text-label text-txtsecondary max-md:hidden">Context</span>
      <span class="h-1 w-16 rounded-full bg-secondary overflow-hidden">
        <span class="block h-full rounded-full transition-all" style="width: {Math.max(ctxRatio * 100, 3)}%; background: {ctxColor};"></span>
      </span>
      <span class="text-label tabular-nums text-txtsecondary">{ctxEstimate != null ? "~" : ""}{fmtTokens(ctxUsed)} of {fmtTokens(ctxN)}</span>
    </button>
  {/if}
  {#if hasModels}
    <button
      type="button"
      class="icon-btn {showSettings ? 'bg-secondary text-txtmain' : ''}"
      onclick={() => (showSettings = !showSettings)}
      aria-pressed={showSettings}
      aria-label="Chat settings"
      use:tooltip={"Chat settings: what to do, web search, tools, reasoning"}
    >
      <SlidersHorizontal class="h-[1.0625rem] w-[1.0625rem]" />
    </button>
  {/if}
{/snippet}

<div
  class="relative flex flex-col h-full"
  use:dropZone={{ onFiles: handleDrop, onActive: (v) => (dropActive = v), enabled: hasModels }}
>
  <!-- Drop overlay. `pointer-events-none` is load-bearing: an overlay that took
       pointer events would itself become the drag target the moment it appeared,
       firing dragleave on the pane underneath and flickering itself back off. -->
  {#if dropActive}
    <div class="pointer-events-none absolute inset-2 z-30 flex flex-col items-center justify-center gap-2 rounded-xl border-2 border-dashed border-primary bg-surface/85 backdrop-blur-[2px]">
      <Paperclip class="w-7 h-7 text-primary" />
      <span class="text-sm font-medium text-txtmain">Drop to attach</span>
      <span class="text-xs text-txtsecondary">
        {canAttach ? "Images, text, code, PDF, Word or audio" : "Text, code, PDF, Word or audio - this model can't read images"}
      </span>
    </div>
  {/if}

  <PaneHeader
    title={messages.length ? activeSession?.title || "New chat" : ""}
    onRename={messages.length ? renameThread : undefined}
    updatedAt={messages.length ? activeSession?.updatedAt : undefined}
    newLabel="New chat"
    onNew={newChat}
    newInMenu
    right={chatHeaderRight}
  />

  <!-- Empty state for no models configured -->
  {#if !hasModels}
    <div class="flex-1 flex flex-col items-center justify-center gap-3 text-txtsecondary">
      <MessagesSquare class="w-10 h-10 opacity-40" strokeWidth={1.5} />
      <p>No models configured. Add models to your configuration to start chatting.</p>
    </div>
  {:else}
    <!-- Highlight-to-reply popup, anchored above the current text selection. -->
    {#if selReply}
      <button
        class="fixed z-30 inline-flex items-center justify-center rounded-lg bg-cite-bg text-cite-text p-1.5 [@media(pointer:coarse)]:p-3 shadow-lg hover:opacity-90 transition-opacity"
        style="left: {selReply.x + 4}px; top: {selReply.y + 4}px"
        use:tooltip={"Reply to selection"}
        onmousedown={(e) => e.preventDefault()}
        onclick={replyToSelection}
      >
        <Quote class="w-3.5 h-3.5" />
      </button>
    {/if}
    <div class="flex-1 min-h-0 flex">
    <!-- Chat column — full-width so the whole pane scrolls; the message list and
         composer are width-constrained and centered inside. -->
    <div class="flex-1 flex flex-col min-w-0 min-h-0 px-4 {fresh ? 'justify-center pb-[12vh]' : 'pb-5'}">
    <!-- Messages area — scrolls across the full width; content centered within. -->
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div
      class="{fresh ? 'shrink-0' : 'flex-1 min-h-0 overflow-y-auto scroll-fade-b'} [overflow-anchor:none] pretty-scroll"
      bind:this={messagesContainer}
      onscroll={handleMessagesScroll}
      onpointerdown={(e) => {
        lastPointer = e.pointerType;
        selReply = null;
      }}
      onpointerup={onSelection}
      use:scrollFade
    >
      <div class="w-full max-w-[45rem] mx-auto {fresh ? 'pb-6' : 'pt-4 pb-2'}" bind:this={messagesInner}>
      {#if fresh}
        <div class="flex flex-col items-center gap-6">
          <LedMark pitch={5} class="h-28 w-28" />
          <h1 class="text-center text-[1.75rem] font-semibold leading-tight tracking-[-0.015em] text-txtmain text-balance">What can I help you with?</h1>
        </div>
      {:else}
        {#each messages as message, idx (idx)}
          {#if idx === compactMarkAt && compactedCount > 0}
            {@render compactMarker()}
          {/if}
          <div data-role={message.role}>
          <ChatMessageComponent
            role={message.role}
            content={message.content}
            model={message.model}
            reasoning_content={message.reasoning_content}
            reasoningTimeMs={message.reasoningTimeMs}
            thinkMs={message.thinkMs}
            reasoningTitle={message.reasoningTitle}
            thinkTitles={message.thinkTitles}
            genTimeMs={message.genTimeMs}
            searches={message.searches}
            citations={message.citations}
            approval={message.approval}
            onApprove={respondApproval}
            rewriteInstruction={message.rewriteInstruction}
            rewriteOriginal={message.rewriteOriginal}
            digestInfo={message.role === "user" ? message.digestInfo : undefined}
            isStreaming={genId === $activeChatId && !answerDone && idx === messages.length - 1 && message.role === "assistant"}
            isReasoning={isReasoning && genId === $activeChatId && idx === messages.length - 1 && message.role === "assistant"}
            isSearching={isSearching && genId === $activeChatId && idx === messages.length - 1 && message.role === "assistant"}
            {busyLabel}
            prefillPct={prefill && genId === $activeChatId && idx === messages.length - 1 && message.role === "assistant" ? Math.min(100, Math.floor((prefill.done * 100) / prefill.total)) : -1}
            modelReady={modelReady}
            paint={genId === $activeChatId && idx === messages.length - 1 ? paint : null}
            making={!!messages[idx - 1]?.make}
            onChangePicture={genId === null ? (f) => startMode("picture", f.url) : undefined}
            onAnotherPicture={genId === null ? (f, prompt) => anotherPicture(f, prompt, idx) : undefined}
            hasVisionInput={message.role === "assistant" && idx > 0 && getImageUrls(messages[idx - 1].content).length > 0}
            onEdit={message.role === "user" && message.rewriteInstruction == null ? (newContent, images) => editMessage(idx, newContent, images) : undefined}
            onRegenerate={message.role === "assistant" && idx > 0 && messages[idx - 1].role === "user"
              ? () => regenerateFromIndex($activeChatId, idx - 1)
              : undefined}
            onReply={message.role === "assistant" ? () => { replyTo(idx); inputEl?.focus(); } : undefined}
            onAskAnswer={message.role === "assistant" && idx === messages.length - 1 && (genId !== $activeChatId || answerDone)
              ? (text) => { userInput = text; void sendMessage(); }
              : undefined}
          />
          </div>
        {/each}
        {#if compactMarkAt === messages.length && compactedCount > 0}
          {@render compactMarker()}
        {/if}
      {/if}
      <!-- Compaction status. Inside the scrolled column and after the last
           message, not a strip at the top of the pane: it is the same kind of
           "the assistant is busy" line as busyLabel, and reading it means
           reading it where the conversation ended. It cannot ride ChatMessage's
           busyLabel prop, because a compaction (manual especially) runs with no
           assistant message in flight to hang the label on. -->
      <!-- The live region stays mounted: screen readers announce a change inside
           an existing one, not a region that appears already filled. -->
      <div role="status" aria-live="polite">
        {#if compactingId === $activeChatId}
          <div class="mb-4"><LiveLine label="Summarising the conversation so far" /></div>
        {/if}
      </div>
      </div>
    </div>

    <!-- Input area — narrower than the message column, taller composer. -->
    <div class="shrink-0 relative w-full max-w-[47.5rem] mx-auto">
      <!-- Unanswered user turn (e.g. cancelled during load) → offer to generate. -->
      {#if genId === null && messages.length > 0 && messages[messages.length - 1].role === "user" && messages[messages.length - 1].rewriteInstruction == null}
        <div class="absolute bottom-full left-1/2 -translate-x-1/2 mb-3 z-20">
          <button
            onclick={() => regenerateFromIndex($activeChatId, messages.length - 1)}
            class="inline-flex items-center gap-1.5 rounded-full bg-primary text-btn-primary-text px-3.5 py-1.5 text-xs font-medium shadow-lg hover:bg-primary-hover transition-colors"
            use:tooltip={"Generate a response for the last message"}
          >
            <Sparkles class="w-3.5 h-3.5" />
            Generate response
          </button>
        </div>
      {/if}

      <!-- Transient toggle toast -->
      <div role="status" aria-live="polite" class="pointer-events-none absolute bottom-full left-1/2 -translate-x-1/2 mb-3 z-20">
        {#if toast}
          <div class="rounded-full bg-txtmain text-surface px-3 py-1 text-xs font-medium shadow-lg whitespace-nowrap">
            {toast}
          </div>
        {/if}
      </div>

      <!-- System-prompt editor: roomier modal to write/save the standing prompt. -->
      {#if showSysPrompt}
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
        <dialog
          bind:this={sysPromptEl}
          class="bg-surface text-txtmain rounded-lg border border-card-border shadow-xl w-full max-w-xl p-0 backdrop:bg-black/40 m-auto"
          aria-labelledby="sysprompt-title"
          oncancel={(e) => {
            e.preventDefault();
            showSysPrompt = false;
          }}
          onclick={(e) => e.target === sysPromptEl && (showSysPrompt = false)}
        >
          <div class="flex flex-col gap-3 p-4">
            <div class="flex items-center justify-between">
              <span id="sysprompt-title" class="font-medium">Instructions</span>
              <button class="icon-btn" onclick={() => (showSysPrompt = false)} use:tooltip={"Close"}>
                <X class="w-4 h-4" />
              </button>
            </div>
            <p class="text-xs text-txtsecondary">Standing instructions for this chat only, layered on top of the built-in prompt.</p>
            <textarea
              bind:this={sysPromptArea}
              class="w-full h-64 px-3 py-2 rounded-md border border-card-border bg-surface focus:outline-none focus:border-primary resize-none text-sm"
              aria-labelledby="sysprompt-title"
              placeholder="e.g. Answer as a senior Rust engineer. Be terse."
              bind:value={sysPromptDraft}
            ></textarea>
            <div class="flex justify-end gap-2">
              <button class="btn" onclick={() => (showSysPrompt = false)}>Cancel</button>
              <button class="btn btn--primary" onclick={saveSysPrompt}>Save</button>
            </div>
          </div>
        </dialog>
      {/if}

      <!-- Image preview strip -->
      {#if attachedImages.length > 0}
        <div class="mb-2 flex flex-wrap gap-2">
          {#each attachedImages as imageUrl, idx (idx)}
            <div class="group relative h-16 w-16 overflow-hidden rounded-lg border border-card-border bg-surface shadow-sm">
              <img
                src={imageUrl}
                alt="Attachment {idx + 1}"
                class="h-full w-full object-cover"
              />
              <button
                class="absolute right-1 top-1 inline-flex h-5 w-5 [@media(pointer:coarse)]:h-7 [@media(pointer:coarse)]:w-7 items-center justify-center rounded-full bg-black/55 text-white backdrop-blur-sm opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100 [@media(hover:none)]:opacity-100 hover:bg-black/75"
                onclick={() => removeImage(idx)}
                use:tooltip={"Remove image"}
              >
                <X class="h-3 w-3" />
              </button>
            </div>
          {/each}
        </div>
      {/if}

      <!-- Document attachment chips. A file is text by the time it gets here, so
           the chip carries its size in tokens: the one number that decides
           whether it fits. -->
      {#if attachedDocs.length > 0}
        <div class="mb-2 flex flex-wrap gap-2">
          {#each attachedDocs as doc (doc.id)}
            <div
              class="group flex items-center gap-2 rounded-lg border px-2.5 py-1.5 text-[0.8125rem] max-w-[18rem] {doc.status === 'error'
                ? 'border-error/50 bg-error/10 text-error'
                : 'border-card-border bg-surface text-txtsecondary'}"
              use:tooltip={doc.status === "error" ? doc.error : `${doc.name}${doc.note ? ` · ${doc.note}` : ""}`}
            >
              {#if doc.status === "loading"}
                <Loader2 class="w-3.5 h-3.5 shrink-0 animate-spin text-primary" />
              {:else if doc.status === "error"}
                <AlertTriangle class="w-3.5 h-3.5 shrink-0" />
              {:else}
                <FileText class="w-3.5 h-3.5 shrink-0 text-primary" />
              {/if}
              <span class="truncate">{doc.name}</span>
              {#if doc.status === "ready"}
                <span class="shrink-0 text-txtsecondary/70">{fmtTokens(doc.tokens)} tok</span>
              {:else if doc.status === "loading"}
                <span class="shrink-0 text-txtsecondary/70">reading…</span>
              {/if}
              <button
                class="shrink-0 p-1.5 -m-1 rounded-full hover:bg-secondary transition-colors"
                onclick={() => removeDoc(doc.id)}
                use:tooltip={"Remove file"}
              >
                <X class="w-3.5 h-3.5" />
              </button>
            </div>
          {/each}
          {#if docTokens > 0 && docCtx > 0}
            <span class="self-center text-[0.75rem] text-txtsecondary/70">
              {fmtTokens(docTokens)} of {fmtTokens(docCtx)} context
            </span>
          {/if}
        </div>
      {/if}

      <!-- YouTube link previews: one card per distinct video id typed or pasted
           into the composer. A lookup that failed renders no card (and no
           underline); the X cuts the link's text out of the input. -->
      {#if ytIds.length > 0}
        <div class="mb-2 flex flex-wrap gap-2">
          {#each ytIds as id (id)}
            {#if ytState[id] !== "failed"}
              <div class="group relative w-full max-w-sm">
                <YouTubeEmbed {id} flush />
                <button
                  class="absolute right-1 top-1 z-10 inline-flex h-5 w-5 [@media(pointer:coarse)]:h-7 [@media(pointer:coarse)]:w-7 items-center justify-center rounded-full bg-black/55 text-white backdrop-blur-sm opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100 [@media(hover:none)]:opacity-100 hover:bg-black/75"
                  onclick={(e) => {
                    e.preventDefault();
                    e.stopPropagation();
                    removeYtLink(id);
                  }}
                  use:tooltip={"Remove link"}
                >
                  <X class="h-3 w-3" />
                </button>
              </div>
            {/if}
          {/each}
        </div>
      {/if}

      <!-- Error message -->
      {#if imageError}
        <div class="mb-2 p-2 bg-error/10 text-error rounded text-sm">
          {imageError}
        </div>
      {/if}

      <!-- Hidden file input -->
      <input
        type="file"
        multiple
        class="hidden"
        bind:this={fileInput}
        onchange={handleFileSelect}
      />

      <!-- Queued messages (typed while a turn is streaming) -->
      {#if queued.length > 0 && genId === $activeChatId}
        <div class="flex flex-col gap-1 mb-2">
          {#each queued as q, qi (qi)}
            <div class="flex items-center gap-2 self-end max-w-[80%] rounded-2xl bg-secondary/60 border border-card-border px-3 py-1.5 text-[0.8125rem]">
              <Clock class="w-3.5 h-3.5 shrink-0 text-txtsecondary" />
              {#if getImageUrls(q.content).length > 0}
                <Paperclip class="w-3.5 h-3.5 shrink-0 text-txtsecondary" />
              {/if}
              <span class="truncate" use:tooltip={q.preview}>{q.preview}</span>
              <button
                class="shrink-0 p-1.5 -m-1 rounded-full text-txtsecondary hover:text-txtmain hover:bg-secondary transition-colors"
                onclick={() => (queued = queued.filter((_, i) => i !== qi))}
                use:tooltip={"Remove from queue"}
              >
                <X class="w-3.5 h-3.5" />
              </button>
            </div>
          {/each}
        </div>
      {/if}

      <!-- Reply target chip: the past message the next send quotes. -->
      {#if replyingTo}
        <div class="flex items-center gap-2 mb-2 self-start max-w-full rounded-2xl bg-secondary/60 border border-card-border px-3 py-1.5 text-[0.8125rem]">
          <Reply class="w-3.5 h-3.5 shrink-0 text-primary" />
          <span class="truncate text-txtsecondary" use:tooltip={replyingTo}>Replying to: {replyingTo}</span>
          <button
            class="shrink-0 p-1.5 -m-1 rounded-full text-txtsecondary hover:text-txtmain hover:bg-secondary transition-colors"
            onclick={() => (replyingTo = null)}
            use:tooltip={"Cancel reply"}
          >
            <X class="w-3.5 h-3.5" />
          </button>
        </div>
      {/if}

      <!-- Composer -->
      {#snippet chatTopExtra()}
        {#if $rewriteStore}
          <div class="flex items-start gap-2 pb-2 border-b border-card-border-inner">
            <textarea
              bind:this={rewriteEl}
              class="w-full bg-transparent text-[0.9375rem] leading-relaxed resize-none focus:outline-none placeholder:text-txtsecondary min-h-[1.5rem] max-h-60 pretty-scroll"
              rows="1"
              placeholder="How should I help? e.g. make it more concise and formal"
              bind:value={$rewriteInstructionStore}
              onfocus={() => (rewriteFocused = true)}
              onblur={() => (rewriteFocused = false)}
              onkeydown={handleKeyDown}
            ></textarea>
          </div>
        {/if}
      {/snippet}

      {#snippet chatLeftButtons()}
        {#if mode === "picture"}
          <button type="button" class="composer-chip" onclick={() => openAttach("image/*")}>
            <ImagePlus class="h-4 w-4 shrink-0" /><span class="max-sm:hidden">Start from a photo</span>
          </button>
          {#if !changeFrom && attachedImages.length === 0}
            <Select
              bare
              value={shape}
              options={SHAPES.map((x) => ({ value: x.id, label: x.label }))}
              ariaLabel="Shape"
              onchange={(v) => (shape = v as Shape)}
            />
          {/if}
        {:else}
          <!-- Always shown so the row doesn't reshuffle per model. Documents are
               read into text in the browser, so every model can take one; only the
               image half of the accept list depends on the model. -->
          <button
            type="button"
            class="composer-icon-btn"
            onclick={() => openAttach()}
            aria-label="Add a file"
            use:tooltip={mode === "speech"
              ? "Add a file to read aloud"
              : canAttach
                ? visionTwin
                  ? "Add a file or picture (a picture loads the model's image reader)"
                  : "Add a file or picture"
                : "Add a file (text, PDF, Word, audio); this model can't read pictures"}
          >
            <Plus class="h-5 w-5" />
          </button>
        {/if}
        {#if mode === "speech"}
          <Select
            bare
            value={voice}
            options={voices.map((v) => ({ value: v, label: voiceName(v) }))}
            placeholder={voiceName(voice)}
            ariaLabel="Voice"
            onchange={(v) => voiceByModelStore.update((m) => ({ ...m, [$effectiveTtsModel]: v }))}
          />
          <Select
            bare
            class="max-sm:hidden"
            value={String($chatTtsRateStore)}
            options={[0.75, 1, 1.25, 1.5].map((x) => ({ value: String(x), label: x === 1 ? "Normal speed" : `${x}x speed` }))}
            placeholder={`${$chatTtsRateStore}x speed`}
            ariaLabel="Speed"
            onchange={(v) => chatTtsRateStore.set(Number(v))}
          />
        {/if}
      {/snippet}

      {#key mode}
        <Composer
          bind:value={userInput}
          placeholder={mode === "picture"
            ? changeFrom || attachedImages.length ? "What should be different?" : "Describe the picture you want"
            : mode === "speech"
              ? "Paste some text, or add a file"
              : $rewriteStore
                ? "Paste the text to rewrite"
                : isStreaming
                  ? "Write the next message"
                  : askFor || (fresh ? "Ask anything" : "Ask a follow-up")}
          bind:textareaEl={inputEl}
          onKeydown={handleKeyDown}
          onPaste={handlePaste}
          underlines={ytUnderlines}
          bind:modelValue={
            () => (mode === "picture" ? pictureModel : mode === "speech" ? $effectiveTtsModel : $selectedModelStore),
            (v) => (mode === "picture" ? chatPictureModelStore : mode === "speech" ? chatTtsModelStore : selectedModelStore).set(v)
          }
          onModelChange={mode ? undefined : rememberModel}
          category={mode === "picture" ? "image" : mode === "speech" ? "tts" : "llm"}
          busy={isStreaming}
          canSend={!!userInput.trim() || attachedImages.length > 0 || attachedDocs.length > 0}
          onSend={sendMessage}
          onStop={cancelStreaming}
          tag={activeMode
            ? {
                label: changeFrom ? "Change this picture" : activeMode.label,
                icon: activeMode.icon,
                image: changeFrom || undefined,
                onClose: leaveModes,
              }
            : undefined}
          topExtra={chatTopExtra}
          leftButtons={chatLeftButtons}
        />
      {/key}
      {#if fresh}
        <div class="mt-4 flex min-h-20 flex-wrap content-start justify-center gap-2 lg:-mx-16">
          {#if mode === "picture"}
            {#each EXAMPLES as ex (ex.label)}
              <button type="button" class="composer-suggestion" onclick={() => ((userInput = ex.text), inputEl?.focus())}>{ex.label}</button>
            {/each}
          {:else if !activeMode}
            {#each suggestions as sg (sg.label)}
              {@const Icon = sg.icon}
              <button type="button" class="composer-suggestion" onclick={sg.run}><Icon class="h-4 w-4 text-txtsecondary" />{sg.label}</button>
            {/each}
          {/if}
        </div>
      {/if}
    </div>
    </div>
    <!-- Docked beside the thread from md up. Below that there is no room to push
         the column, so it floats over the thread as a sheet from the right edge,
         with a scrim that closes it. -->
    {#if showSettings}
      <button
        class="md:hidden fixed inset-0 z-40 bg-black/40 cursor-default"
        aria-label="Close chat settings"
        tabindex="-1"
        onclick={() => (showSettings = false)}
      ></button>
      <div
        class="shrink-0 h-full overflow-hidden max-md:fixed max-md:inset-y-0 max-md:right-0 max-md:z-40 max-md:max-w-full max-md:shadow-xl"
        transition:slide={{ axis: "x", duration: 200 }}
      >
        {@render chatSettingsPanel()}
      </div>
    {/if}
    </div>
  {/if}
</div>
