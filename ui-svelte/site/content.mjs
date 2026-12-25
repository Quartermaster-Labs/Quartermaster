// Landing-page copy and data. Split from build.mjs so editing a headline never
// means reading render code.
//
// The docs half of the site is NOT here: those pages come from
// internal/server/wiki_articles.json, the same corpus the app's Help and the
// `wiki_search` tool read. Anything a user might also need while the app is open
// belongs in an article, not on this page. The README tells the same story in the
// same order: change a claim in one, change it in the other.

export const REPO = "https://github.com/Quartermaster-Labs/Quartermaster";
export const UPSTREAM = "https://github.com/mostlygeek/llama-swap";

/** The model the code examples name. */
const MODEL_ID = "qwen3.8-27b-ud3-iq4_xs";

export const HERO = {
  title: "Run any model without tuning a single flag.",
  lede:
    "Chat, pictures, video, voice and music on your own computer. Quartermaster works out what fits " +
    "your graphics card, starts each model with settings computed for it, and swaps them as they are " +
    "asked for.",
};

// The hero's demonstration (site/site.ts): the window's width is a graphics card.
// Sizes and rates are measured, not invented:
//   - card: 24 GB with 23.9 usable; `other` is what the desktop itself holds.
//   - chat: the 27B at 100k context, 58 tokens/s with its MTP draft head.
//   - picture: Ideogram 4.6 Q8, 12 steps. song: ACE-Step 1.5 turbo. voice: Qwen TTS.
// What gets evicted is not written down here. site.ts applies the scheduler's own
// rule: the least recently used model goes, and only until the next one fits.
export const STAGE = {
  card: 24,
  usable: 23.9,
  other: 1.3,
  models: [
    { id: "chat", ask: "a chat", name: "Qwen3.8 27B", gb: 19.3, tps: 58 },
    { id: "picture", ask: "a picture", name: "Ideogram 4.6", gb: 21.3, steps: 12 },
    { id: "song", ask: "a song", name: "ACE-Step 1.5", gb: 10.4, doing: "Composing" },
    { id: "voice", ask: "read aloud", name: "Qwen TTS", gb: 2.0, doing: "Reading aloud", helper: true },
  ],
  note: "Sizes and speeds are from a real 24 GB card. The loading is sped up.",
};

export const HARDWARE =
  "Runs on NVIDIA (CUDA), AMD (ROCm or Vulkan), Intel Arc (Vulkan) and Apple Silicon (Metal). Without a GPU it works too, only slower.";

// The two kinds of visitor, each with the way into their half of the page.
export const PATHS = [
  {
    title: "For your tools",
    body: "One OpenAI- and Anthropic-compatible API in front of every model you have. Claude Code, Open WebUI and the SDKs connect to it unchanged.",
    href: "#api",
    link: "Connect something",
  },
  {
    title: "For everyone at home",
    body: "A chat app with web search, pictures and voice, on any phone or laptop in your network. Everyone has a login and a history of their own.",
    href: "#home",
    link: "Look around the chat app",
  },
];

// Each entry in `shots` is a file in docs/assets/. One that is missing is dropped
// at build time with a warning, so a section falls back to its words.
export const SETTINGS = {
  title: "It does the VRAM math for you",
  body:
    "Every GGUF file describes its own architecture. Quartermaster reads that, measures the VRAM that " +
    "is free, and computes the context size, the GPU layers, the KV cache and what goes to RAM instead. " +
    "On a 24 GB card a 27B model gets 100k tokens of context, and nobody typed a number.",
  shots: [
    { file: "model-config.webp", label: "Parameters", alt: "The Parameters tab of a model: its variants, what it takes of VRAM and RAM, and every launch setting" },
    { file: "model-config-args.webp", label: "Full command", alt: "The generated llama-server command line of a model, with a field for flags of your own" },
  ],
  points: [
    ["Seen before it loads", "Two bars show what a load takes of your VRAM and RAM: weights, KV cache, compute buffer, and what other programs already hold."],
    ["Nothing is locked", "Every computed value is a field you can change, and reset. Flags Quartermaster does not know are passed on as you typed them."],
    ["Sized per architecture", "Sliding-window, hybrid and grouped-query models each get their own KV cache math. For MoE models it picks how many expert layers move to RAM."],
    ["Variants", "Keep several tuned sets of one model: a long context for documents, a lean one that leaves room for something else."],
    ["Faster where it can be", "Speculative decoding goes on when a model ships a draft head. On a 27B that was 1.6 times the speed."],
    ["More than one GPU", "All cards count as one budget, and a model is split across them."],
  ],
};

export const API = {
  title: "All your models, behind one API",
  body:
    "The model in a request picks the model. If it is not loaded it gets loaded, and only what no longer " +
    "fits is evicted. Anything with a base URL setting connects.",
  // Exact KV restore after an eviction, 27B hybrid, 19.7k of 19.8k tokens reused:
  // 34.4 s of prefill against a 0.35 s restore. Update the value and this line together.
  resume: {
    title: "Long chats survive the swap",
    body: "A conversation's KV cache is saved to disk before its model goes. This is how long a 20k-token chat took to come back.",
    rows: [
      { label: "Reading it all again", value: 34, text: "34 s" },
      { label: "Restored from disk", value: 0.35, text: "0.35 s", ours: true },
    ],
  },
  points: [
    ["Side by side, on purpose", "A few lines of config say which models may run together, so a small one stays loaded next to a big one."],
    ["Several ports, one scheduler", "Each port can offer its own list of models while all of them share one VRAM budget."],
    ["Other machines", "Models from another OpenAI-compatible server can join your list as peers."],
    ["Safe on your network", "API keys can be limited to certain models. The dashboard answers only on the machine itself until you open it up."],
  ],
  link: { href: "docs/http-api.html", label: "Every endpoint, with a request to paste" },
};

// The chat app, for someone who has never heard of a GGUF. Rooms are named as in
// the app's side menu (PlaygroundSidebar.svelte PLACES), with its icons.
export const HOME = {
  title: "Your own private AI chat",
  body:
    "A chat app for everyone at home, each with their own login. It runs on your computer, so the " +
    "conversations stay there and nobody charges for them by the month.",
  rooms: [
    { file: "pg-chat.webp", icon: "chats", label: "Chats", text: "Ask anything, and have files written for you as PDF, HTML, Markdown or CSV. It has read the manual, so ask it how Quartermaster works too." },
    { file: "pg-tools.webp", icon: "search", label: "Web search", text: "Looks things up in the middle of a chat and shows the pages it read. Shopping mode compares prices across stores." },
    { file: "pg-image.webp", icon: "image", label: "Pictures", text: "Make one from a description, then keep editing it in the same thread. Takes LoRAs and reference images." },
    { file: "pg-speech.webp", icon: "voice", label: "Voice", text: "Text read aloud by local voices, or by one you clone." },
    { file: "pg-music.webp", icon: "music", label: "Music", text: "Songs from a description and lyrics. Redo one stretch, or split a take into its stems." },
    { file: "pg-decision.webp", icon: "split", label: "Decisions", text: "Models that answer with probabilities instead of prose: which queue a ticket belongs in, and how sure it is." },
  ],
  // Rooms with no picture of their own.
  also: [
    ["Video", "Short clips from a prompt or a first frame. They keep rendering when you close the page."],
    ["3D", "A textured model from a single picture, saved as GLB."],
    ["Transcription", "Speech to text, with word timestamps."],
  ],
};

export const ENGINES = {
  title: "Any model, any engine",
  body:
    "The models run in the engines you already know. Quartermaster starts them when they are needed and " +
    "stops them when they are idle.",
  parts: [
    {
      title: "Find one that fits",
      body: "Every file on Hugging Face is listed with whether it fits your card. A download that breaks off continues where it stopped, and the model is ready without a restart.",
      shot: { file: "browse.webp", alt: "Discover: a model with each of its files marked as fitting this graphics card or not" },
    },
    {
      title: "Engines you can update, and roll back",
      body: "They install from their own GitHub releases, versions side by side, so you can go back. Point to one you compiled yourself, or follow any repository's releases.",
      shot: { file: "backends.webp", alt: "Settings, Backends: the installed engines, their versions and where each one comes from" },
    },
  ],
  list: ["llama.cpp", "Strata", "vLLM", "stable-diffusion.cpp", "audio.cpp", "whisper.cpp"],
  listEnd: "any server that speaks HTTP",
  strata: {
    title: "MoE models bigger than your card",
    body: "Strata keeps the experts in RAM and the busiest ones on the GPU. Qwen4-35B-A3B runs with a 256K context on a 24 GB card at about 100-130 tokens/s.",
    link: { href: "docs/strata.html", label: "The Strata guide" },
  },
};

export const HEADS = {
  compare: {
    title: "Why not Ollama, LM Studio or Unsloth?",
    body:
      "Ollama and LM Studio are good at getting one model running, and Unsloth Studio at training your " +
      "own. Quartermaster is built for the machine that runs several, of different kinds, on a fixed " +
      "amount of VRAM. Checked in December 2026; tell us if something has gone stale.",
  },
  install: {
    title: "Get it running",
    body: "One program and one config file, which it writes itself. The setup program fetches the engines for your graphics card and asks where your models are.",
  },
  faq: { title: "Before you download" },
  docs: {
    title: "Stuck? Ask the app",
    body: "The manual ships inside it, and the chat can search it. Ask why your model was evicted or what a flag does. Or read the same text here.",
  },
};

// First person, on purpose: the one place on the site with a voice. This is also
// the only place in the body copy that names llama-swap (renderStory links it);
// the footer carries the attribution on every page.
export const STORY = {
  title: "I got tired of writing config files",
  paragraphs: [
    "Every model meant another hand-written block of config: how much context, how many layers on the " +
      "GPU, whether the experts go on the CPU. Then a new quant landed and I did it again. Sometimes I " +
      "wanted a long context, other times a lean load that left room for something else on my GPU. That " +
      "became the variants.",
    "It started as a fork of llama-swap, which had the swapping right, and grew from there: read the " +
      "file's header, measure the VRAM that is really free, and compute the numbers instead of typing " +
      "them. It is its own thing now.",
  ],
};

// Lucide (ISC) path data, inlined so the page makes no third-party request. The
// app's own icon set: a room here carries the icon it has in the side menu.
export const ICONS = {
  chats: '<path d="M16 10a2 2 0 0 1-2 2H6.828a2 2 0 0 0-1.414.586l-2.202 2.202A.71.71 0 0 1 2 14.286V4a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2z"/><path d="M20 9a2 2 0 0 1 2 2v10.286a.71.71 0 0 1-1.212.502l-2.202-2.202A2 2 0 0 0 17.172 19H10a2 2 0 0 1-2-2v-1"/>',
  search: '<path d="m21 21-4.34-4.34"/><circle cx="11" cy="11" r="8"/>',
  image: '<rect width="18" height="18" x="3" y="3" rx="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21"/>',
  voice: '<path d="M2 10v3"/><path d="M6 6v11"/><path d="M10 3v18"/><path d="M14 8v7"/><path d="M18 5v13"/><path d="M22 10v3"/>',
  music: '<path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/>',
  split: '<path d="M16 3h5v5"/><path d="M8 3H3v5"/><path d="M12 22v-8.3a4 4 0 0 0-1.172-2.872L3 3"/><path d="m15 9 6-6"/>',
  copy: '<rect width="14" height="14" x="8" y="8" rx="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>',
  arrow: '<path d="M5 12h14"/><path d="m12 5 7 7-7 7"/>',
  plus: '<path d="M5 12h14"/><path d="M12 5v14"/>',
  pause: '<rect x="14" y="4" width="4" height="16" rx="1"/><rect x="6" y="4" width="4" height="16" rx="1"/>',
  play: '<path d="M5 5a2 2 0 0 1 3.008-1.728l11.997 6.998a2 2 0 0 1 .003 3.458l-12 7A2 2 0 0 1 5 19z"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M6.3 17.7l-1.4 1.4M19.1 4.9l-1.4 1.4"/>',
  moon: '<path d="M20.985 12.486a9 9 0 1 1-9.473-9.472c.405-.022.617.46.402.803a6 6 0 0 0 8.268 8.268c.344-.215.825-.004.803.401"/>',
};

// Platform marks. These are FILLED closed paths, not stroke outlines, so
// build.mjs renders anything named here with `fill` instead of `stroke`: the
// two cannot share one <svg> element's attributes.
//
// linux/apple/docker are Simple Icons (CC0). `windows` is our own four-pane
// mark on purpose: Simple Icons carries no Microsoft glyph (they were removed
// at Microsoft's request), and the vendors' marks are used here only to label
// which build a download is.
export const BRAND_ICONS = {
  windows: '<path d="M3 5.5 10 4.5v7H3z"/><path d="M11.5 4.3 21 3v8.5h-9.5z"/><path d="M3 12.5h7v7L3 18.5z"/><path d="M11.5 12.5H21V21l-9.5-1.3z"/>',
  linux: '<path d="M12.504 0c-.155 0-.315.008-.48.021-4.226.333-3.105 4.807-3.17 6.298-.076 1.092-.3 1.953-1.05 3.02-.885 1.051-2.127 2.75-2.716 4.521-.278.832-.41 1.684-.287 2.489a.424.424 0 00-.11.135c-.26.268-.45.6-.663.839-.199.199-.485.267-.797.4-.313.136-.658.269-.864.68-.09.189-.136.394-.132.602 0 .199.027.4.055.536.058.399.116.728.04.97-.249.68-.28 1.145-.106 1.484.174.334.535.47.94.601.81.2 1.91.135 2.774.6.926.466 1.866.67 2.616.47.526-.116.97-.464 1.208-.946.587-.003 1.23-.269 2.26-.334.699-.058 1.574.267 2.577.2.025.134.063.198.114.333l.003.003c.391.778 1.113 1.132 1.884 1.071.771-.06 1.592-.536 2.257-1.306.631-.765 1.683-1.084 2.378-1.503.348-.199.629-.469.649-.853.023-.4-.2-.811-.714-1.376v-.097l-.003-.003c-.17-.2-.25-.535-.338-.926-.085-.401-.182-.786-.492-1.046h-.003c-.059-.054-.123-.067-.188-.135a.357.357 0 00-.19-.064c.431-1.278.264-2.55-.173-3.694-.533-1.41-1.465-2.638-2.175-3.483-.796-1.005-1.576-1.957-1.56-3.368.026-2.152.236-6.133-3.544-6.139zm.529 3.405h.013c.213 0 .396.062.584.198.19.135.33.332.438.533.105.259.158.459.166.724 0-.02.006-.04.006-.06v.105a.086.086 0 01-.004-.021l-.004-.024a1.807 1.807 0 01-.15.706.953.953 0 01-.213.335.71.71 0 00-.088-.042c-.104-.045-.198-.064-.284-.133a1.312 1.312 0 00-.22-.066c.05-.06.146-.133.183-.198.053-.128.082-.264.088-.402v-.02a1.21 1.21 0 00-.061-.4c-.045-.134-.101-.2-.183-.333-.084-.066-.167-.132-.267-.132h-.016c-.093 0-.176.03-.262.132a.8.8 0 00-.205.334 1.18 1.18 0 00-.09.4v.019c.002.089.008.179.02.267-.193-.067-.438-.135-.607-.202a1.635 1.635 0 01-.018-.2v-.02a1.772 1.772 0 01.15-.768c.082-.22.232-.406.43-.533a.985.985 0 01.594-.2zm-2.962.059h.036c.142 0 .27.048.399.135.146.129.264.288.344.465.09.199.14.4.153.667v.004c.007.134.006.2-.002.266v.08c-.03.007-.056.018-.083.024-.152.055-.274.135-.393.2.012-.09.013-.18.003-.267v-.015c-.012-.133-.04-.2-.082-.333a.613.613 0 00-.166-.267.248.248 0 00-.183-.064h-.021c-.071.006-.13.04-.186.132a.552.552 0 00-.12.27.944.944 0 00-.023.33v.015c.012.135.037.2.08.334.046.134.098.2.166.268.01.009.02.018.034.024-.07.057-.117.07-.176.136a.304.304 0 01-.131.068 2.62 2.62 0 01-.275-.402 1.772 1.772 0 01-.155-.667 1.759 1.759 0 01.08-.668 1.43 1.43 0 01.283-.535c.128-.133.26-.2.418-.2zm1.37 1.706c.332 0 .733.065 1.216.399.293.2.523.269 1.052.468h.003c.255.136.405.266.478.399v-.131a.571.571 0 01.016.47c-.123.31-.516.643-1.063.842v.002c-.268.135-.501.333-.775.465-.276.135-.588.292-1.012.267a1.139 1.139 0 01-.448-.067 3.566 3.566 0 01-.322-.198c-.195-.135-.363-.332-.612-.465v-.005h-.005c-.4-.246-.616-.512-.686-.71-.07-.268-.005-.47.193-.6.224-.135.38-.271.483-.336.104-.074.143-.102.176-.131h.002v-.003c.169-.202.436-.47.839-.601.139-.036.294-.065.466-.065zm2.8 2.142c.358 1.417 1.196 3.475 1.735 4.473.286.534.855 1.659 1.102 3.024.156-.005.33.018.513.064.646-1.671-.546-3.467-1.089-3.966-.22-.2-.232-.335-.123-.335.59.534 1.365 1.572 1.646 2.757.13.535.16 1.104.021 1.67.067.028.135.06.205.067 1.032.534 1.413.938 1.23 1.537v-.043c-.06-.003-.12 0-.18 0h-.016c.151-.467-.182-.825-1.065-1.224-.915-.4-1.646-.336-1.77.465-.008.043-.013.066-.018.135-.068.023-.139.053-.209.064-.43.268-.662.669-.793 1.187-.13.533-.17 1.156-.205 1.869v.003c-.02.334-.17.838-.319 1.35-1.5 1.072-3.58 1.538-5.348.334a2.645 2.645 0 00-.402-.533 1.45 1.45 0 00-.275-.333c.182 0 .338-.03.465-.067a.615.615 0 00.314-.334c.108-.267 0-.697-.345-1.163-.345-.467-.931-.995-1.788-1.521-.63-.4-.986-.87-1.15-1.396-.165-.534-.143-1.085-.015-1.645.245-1.07.873-2.11 1.274-2.763.107-.065.037.135-.408.974-.396.751-1.14 2.497-.122 3.854a8.123 8.123 0 01.647-2.876c.564-1.278 1.743-3.504 1.836-5.268.048.036.217.135.289.202.218.133.38.333.59.465.21.201.477.335.876.335.039.003.075.006.11.006.412 0 .73-.134.997-.268.29-.134.52-.334.74-.4h.005c.467-.135.835-.402 1.044-.7zm2.185 8.958c.037.6.343 1.245.882 1.377.588.134 1.434-.333 1.791-.765l.211-.01c.315-.007.577.01.847.268l.003.003c.208.199.305.53.391.876.085.4.154.78.409 1.066.486.527.645.906.636 1.14l.003-.007v.018l-.003-.012c-.015.262-.185.396-.498.595-.63.401-1.746.712-2.457 1.57-.618.737-1.37 1.14-2.036 1.191-.664.053-1.237-.2-1.574-.898l-.005-.003c-.21-.4-.12-1.025.056-1.69.176-.668.428-1.344.463-1.897.037-.714.076-1.335.195-1.814.12-.465.308-.797.641-.984l.045-.022zm-10.814.049h.01c.053 0 .105.005.157.014.376.055.706.333 1.023.752l.91 1.664.003.003c.243.533.754 1.064 1.189 1.637.434.598.77 1.131.729 1.57v.006c-.057.744-.48 1.148-1.125 1.294-.645.135-1.52.002-2.395-.464-.968-.536-2.118-.469-2.857-.602-.369-.066-.61-.2-.723-.4-.11-.2-.113-.602.123-1.23v-.004l.002-.003c.117-.334.03-.752-.027-1.118-.055-.401-.083-.71.043-.94.16-.334.396-.4.69-.533.294-.135.64-.202.915-.47h.002v-.002c.256-.268.445-.601.668-.838.19-.201.38-.336.663-.336zm7.159-9.074c-.435.201-.945.535-1.488.535-.542 0-.97-.267-1.28-.466-.154-.134-.28-.268-.373-.335-.164-.134-.144-.333-.074-.333.109.016.129.134.199.2.096.066.215.2.36.333.292.2.68.467 1.167.467.485 0 1.053-.267 1.398-.466.195-.135.445-.334.648-.467.156-.136.149-.267.279-.267.128.016.034.134-.147.332a8.097 8.097 0 01-.69.468zm-1.082-1.583V5.64c-.006-.02.013-.042.029-.05.074-.043.18-.027.26.004.063 0 .16.067.15.135-.006.049-.085.066-.135.066-.055 0-.092-.043-.141-.068-.052-.018-.146-.008-.163-.065zm-.551 0c-.02.058-.113.049-.166.066-.047.025-.086.068-.14.068-.05 0-.13-.02-.136-.068-.01-.066.088-.133.15-.133.08-.031.184-.047.259-.005.019.009.036.03.03.05v.02h.003z"/>',
  apple: '<path d="M12.152 6.896c-.948 0-2.415-1.078-3.96-1.04-2.04.027-3.91 1.183-4.961 3.014-2.117 3.675-.546 9.103 1.519 12.09 1.013 1.454 2.208 3.09 3.792 3.039 1.52-.065 2.09-.987 3.935-.987 1.831 0 2.35.987 3.96.948 1.637-.026 2.676-1.48 3.676-2.948 1.156-1.688 1.636-3.325 1.662-3.415-.039-.013-3.182-1.221-3.22-4.857-.026-3.04 2.48-4.494 2.597-4.559-1.429-2.09-3.623-2.324-4.39-2.376-2-.156-3.675 1.09-4.61 1.09zM15.53 3.83c.843-1.012 1.4-2.427 1.245-3.83-1.207.052-2.662.805-3.532 1.818-.78.896-1.454 2.338-1.273 3.714 1.338.104 2.715-.688 3.559-1.701"/>',
  docker: '<path d="M13.983 11.078h2.119a.186.186 0 00.186-.185V9.006a.186.186 0 00-.186-.186h-2.119a.185.185 0 00-.185.185v1.888c0 .102.083.185.185.185m-2.954-5.43h2.118a.186.186 0 00.186-.186V3.574a.186.186 0 00-.186-.185h-2.118a.185.185 0 00-.185.185v1.888c0 .102.082.185.185.185m0 2.716h2.118a.187.187 0 00.186-.186V6.29a.186.186 0 00-.186-.185h-2.118a.185.185 0 00-.185.185v1.887c0 .102.082.185.185.186m-2.93 0h2.12a.186.186 0 00.184-.186V6.29a.185.185 0 00-.185-.185H8.1a.185.185 0 00-.185.185v1.887c0 .102.083.185.185.186m-2.964 0h2.119a.186.186 0 00.185-.186V6.29a.185.185 0 00-.185-.185H5.136a.186.186 0 00-.186.185v1.887c0 .102.084.185.186.186m5.893 2.715h2.118a.186.186 0 00.186-.185V9.006a.186.186 0 00-.186-.186h-2.118a.185.185 0 00-.185.185v1.888c0 .102.082.185.185.185m-2.93 0h2.12a.185.185 0 00.184-.185V9.006a.185.185 0 00-.184-.186h-2.12a.185.185 0 00-.184.185v1.888c0 .102.083.185.185.185m-2.964 0h2.119a.185.185 0 00.185-.185V9.006a.185.185 0 00-.184-.186h-2.12a.186.186 0 00-.186.186v1.887c0 .102.084.185.186.185m-2.92 0h2.12a.185.185 0 00.184-.185V9.006a.185.185 0 00-.184-.186h-2.12a.185.185 0 00-.184.185v1.888c0 .102.082.185.185.185M23.763 9.89c-.065-.051-.672-.51-1.954-.51-.338.001-.676.03-1.01.087-.248-1.7-1.653-2.53-1.716-2.566l-.344-.199-.226.327c-.284.438-.49.922-.612 1.43-.23.97-.09 1.882.403 2.661-.595.332-1.55.413-1.744.42H.751a.751.751 0 00-.75.748 11.376 11.376 0 00.692 4.062c.545 1.428 1.355 2.48 2.41 3.124 1.18.723 3.1 1.137 5.275 1.137.983.003 1.963-.086 2.93-.266a12.248 12.248 0 003.823-1.389c.98-.567 1.86-1.288 2.61-2.136 1.252-1.418 1.998-2.997 2.553-4.4h.221c1.372 0 2.215-.549 2.68-1.009.309-.293.55-.65.707-1.046l.098-.288Z"/>',
};

// Copy-paste starting points, one per kind of client. 1250 is the default port
// of a desktop install (the Docker line in INSTALL maps the same one). `plain`
// drops the shell prompt glyph for code that is not a shell session.
export const CLIENTS = [
  {
    tab: "Claude Code",
    title: "Claude Code on your own GPU",
    body:
      "Claude Code talks to the Anthropic API, and so does Quartermaster. Set the base URL and name a " +
      "local model for both of its slots, so its background calls do not ask for a Claude model you " +
      "do not have. The token is only checked if you have created API keys.",
    label: "shell",
    code:
      "export ANTHROPIC_BASE_URL=http://127.0.0.1:1250\n" +
      "export ANTHROPIC_AUTH_TOKEN=qm-...  # any value if you have no keys\n" +
      `export ANTHROPIC_MODEL=${MODEL_ID}\n` +
      `export ANTHROPIC_DEFAULT_HAIKU_MODEL=${MODEL_ID}\n` +
      "claude",
  },
  {
    tab: "OpenAI SDK",
    title: "Any OpenAI client",
    body:
      "Scripts, notebooks and agent frameworks built on the OpenAI SDK need two changes: the base URL " +
      "and the model name. The same holds for Open WebUI, Continue, Cline and SillyTavern, where it is " +
      "a field in their connection settings.",
    label: "python",
    plain: true,
    code:
      "from openai import OpenAI\n" +
      "\n" +
      'client = OpenAI(base_url="http://127.0.0.1:1250/v1", api_key="qm-...")\n' +
      "reply = client.chat.completions.create(\n" +
      `    model="${MODEL_ID}",\n` +
      '    messages=[{"role": "user", "content": "Hello"}],\n' +
      ")",
  },
  {
    tab: "curl",
    title: "Images and audio too",
    body:
      "It is the same port for everything in the catalog. Image generation, speech, music, transcription, " +
      "embeddings and rerank sit on their usual OpenAI paths, so a request for an image model swaps " +
      "it in the same way a chat request does. Video renders and 3D meshes have routes of their own " +
      "on the same port.",
    label: "shell",
    code:
      "curl http://127.0.0.1:1250/v1/images/generations \\\n" +
      '  -H "Content-Type: application/json" \\\n' +
      "  -d '{\"model\": \"z-image-turbo\", \"prompt\": \"a lighthouse at dusk\"}'",
  },
];

// The objections that stop a download, answered where the decision is made
// (right before Install). Plain words: this is read by both halves of the
// audience. Every answer is a claim about the product, so keep them checkable:
//   - models folder: autogen/discover.go walks the folder recursively for .gguf;
//     Ollama's store keeps them as extensionless blobs, which it will not see.
//   - outbound: internal/update (release builds only), the hub, the backend
//     installer, the titlegen asset, and the chat tools (search, fetchpage,
//     youtube, weather via open-meteo, currency via frankfurter/er-api).
export const FAQ = [
  {
    q: "Is it free?",
    a:
      "Yes. It is open source under the MIT license, with no account, no subscription and no paid " +
      "tier. The models are free to download too.",
  },
  {
    q: "Does it send my data anywhere?",
    a:
      "Your chats, pictures and recordings stay on your computer, and there is no telemetry. It goes " +
      "online to check for a newer version of itself and to download the models and components you " +
      "pick. In a chat, the web tools make outside requests when the model uses them: a web search, " +
      "a page it opens, a news feed, the weather or an exchange rate. Only the lookup goes out, " +
      "never the conversation.",
  },
  {
    q: "Will it be as good as ChatGPT?",
    a:
      "Not quite, and it is better to know that up front. The models that fit on a home graphics card " +
      "are smaller than the ones behind ChatGPT or Claude. On a 24 GB card they handle everyday " +
      "questions, writing, summaries and coding help well; on an 8 GB card expect something closer to " +
      "a capable assistant than an expert. What you get in return is privacy and no monthly bill.",
  },
  {
    q: "I already use Ollama or LM Studio. Do I start over?",
    a:
      "Not with LM Studio: its models folder is plain GGUF files, so point Quartermaster at it and " +
      "they show up. Ollama keeps its models renamed inside its own store, so those need downloading " +
      "again, which the built-in browser does in a few clicks. Both can stay installed; just don't " +
      "run them at the same time, since they would be sharing one graphics card.",
  },
  {
    q: "What happens if a model is too big for my graphics card?",
    a:
      "It still runs: the part that does not fit goes to your regular memory and processor, which " +
      "is slower. The model browser marks what fits your card before you download, so this is " +
      "usually a choice rather than a surprise.",
  },
  {
    q: "Can other people in my house use it?",
    a:
      "Yes. The chat app has its own address on your home network, and each person signs up with " +
      "their own login and gets their own history. It runs on the one computer with the graphics " +
      "card; everyone else just opens it in a browser.",
  },
];

// Closes the FAQ. Links rather than a form: a form on a static site means a
// third-party service, and the page promises no outside requests.
export const FEEDBACK = {
  text: "Question not here, or something broken?",
  links: [
    { href: REPO + "/discussions", label: "Ask or suggest in Discussions" },
    { href: REPO + "/issues/new/choose", label: "Report a bug" },
  ],
};

export const INSTALL = [
  {
    icon: "windows",
    // Which visitor platforms this tab is preselected for (OS_SCRIPT).
    os: "windows",
    tab: "Windows",
    title: "Windows installer",
    body:
      "A per-user install, no admin rights needed. The first-run wizard fetches the inference backends, " +
      "asks for your models folder, and generates a config before the window opens.",
    // Filled in by build.mjs from the latest GitHub release.
    download: true,
  },
  {
    icons: ["linux", "apple"],
    os: "linux mac",
    tab: "Linux and macOS",
    title: "Linux and macOS",
    body:
      "The same wizard, in your browser: it fetches a verified binary, the backends for your GPU, and " +
      "a config built from your models folder. It prints the address it serves on and holds the terminal " +
      "until you finish, so open that address if no browser appears. On macOS clear the quarantine flag " +
      "first. Or take the bare static binary instead, amd64 and arm64 for Linux and Apple silicon for " +
      "macOS, and install the backends later from Settings.",
    code:
      "chmod +x quartermaster-setup-darwin-arm64-*\n" +
      "xattr -d com.apple.quarantine quartermaster-setup-darwin-arm64-*\n" +
      "./quartermaster-setup-darwin-arm64-*",
    link: { href: REPO + "/releases/latest", label: "Downloads on the releases page" },
  },
  {
    icon: "docker",
    tab: "Docker",
    title: "Docker",
    body:
      "One image, for linux/amd64 and linux/arm64, and it serves the moment it starts: llama-server " +
      "and sd-server ship inside it, the same upstream Vulkan builds a desktop install downloads. " +
      "Point it at your models folder and open the dashboard.",
    code:
      "docker run -p 127.0.0.1:1250:8080 -v quartermaster-data:/data \\\n" +
      "  -v ./models:/data/models ghcr.io/quartermaster-labs/quartermaster:latest",
  },
];

// Building from source is the fourth way in, but it is a fourth AUDIENCE only in
// the sense that it is the same people who already read the README. It lives as
// a line under the cards rather than a card of its own: the grid fits three
// across at this width, and a lone fourth on its own row reads as an omission.
export const INSTALL_NOTE = {
  before: "Prefer to build it yourself? ",
  href: REPO + "#building-from-source",
  link: "Building from source",
  after: " takes Go 1.26+ and Node 24 for the UI, one binary out the other end.",
};

// Fact-checked 2026-12-25 against Ollama v0.40.26, LM Studio 0.4.32 and Unsloth
// Studio v0.1.941-beta, from their own docs and changelogs (docs.ollama.com/faq,
// /context-length, /api/openai-compatibility, ollama v0.32.6 and v0.40.22
// release notes; lmstudio.ai/docs ttl-and-auto-evict, anthropic-compat,
// changelog; unsloth.ai/docs/new/studio, /basics/api, /new/changelog). Two
// Unsloth cells come from its source, the docs being silent: loading by request
// is off by default (utils/openai_auto_switch_settings.py), and the chat's KV is
// saved on a model swap (core/inference/chat_swap_kv.py).
// Re-check before touching a cell: a stale "No" against a
// competitor is the fastest way to lose a reader's trust. The rows where they
// win stay in on purpose, for the same reason.
//
// Each cell is [mark, note]; mark is yes | part | no. The first cell is ours.
export const COMPARE = {
  cols: ["Quartermaster", "Ollama", "LM Studio", "Unsloth Studio"],
  rows: [
    {
      label: "Context length fitted to your VRAM, per model",
      cells: [
        ["yes", "Computed from the GGUF and what is free"],
        ["part", "One default by total VRAM: 4k under 24 GB"],
        ["no", "Set by hand"],
        ["yes", null],
      ],
    },
    {
      label: "KV cache and MoE experts placed for you",
      cells: [
        ["yes", null],
        ["no", "KV type is an env var, for every model"],
        ["no", "Both are manual toggles"],
        ["part", "Experts yes, KV type by hand"],
      ],
    },
    {
      label: "Several models, swapped in by the request",
      cells: [
        ["yes", "Evicts only what no longer fits"],
        ["yes", null],
        ["part", "One on-demand model at a time"],
        ["part", "Off until you turn it on"],
      ],
    },
    {
      label: "A long chat survives its model being swapped out",
      cells: [
        ["yes", "KV cache saved to disk and restored"],
        ["part", "On its MLX engine only"],
        ["no", "Not in their docs"],
        ["yes", null],
      ],
    },
    {
      label: "Image generation, speech and transcription",
      cells: [
        ["yes", "Same catalog, same API"],
        ["part", "Speech and transcription, no images"],
        ["no", null],
        ["yes", null],
      ],
    },
    {
      label: "Uses your GGUF files where they already are",
      cells: [
        ["yes", null],
        ["no", "Imported into its own store"],
        ["part", "Expects its own folder layout"],
        ["yes", null],
      ],
    },
    {
      label: "Chat UI for the rest of the house, with logins",
      cells: [
        ["yes", "Web search, images and voice included"],
        ["no", "API only over the network"],
        ["no", "API only over the network"],
        ["yes", null],
      ],
    },
    {
      label: "Run your own llama.cpp build",
      cells: [
        ["yes", "Or follow any GitHub repo's releases"],
        ["no", "Engine is bundled"],
        ["part", "Choose among its runtime versions"],
        ["yes", null],
      ],
    },
    {
      label: "OpenAI and Anthropic APIs",
      cells: [["yes", null], ["yes", null], ["yes", null], ["yes", null]],
    },
    {
      label: "Speculative decoding",
      cells: [
        ["yes", "MTP picked automatically"],
        ["yes", null],
        ["yes", null],
        ["yes", null],
      ],
    },
    {
      label: "Curated model library, one click to pull",
      cells: [
        ["part", "Hugging Face search, no curated list"],
        ["yes", null],
        ["yes", null],
        ["yes", null],
      ],
    },
    {
      label: "MLX engine on Apple Silicon",
      cells: [
        ["no", "llama.cpp with Metal"],
        ["yes", null],
        ["yes", null],
        ["yes", null],
      ],
    },
    {
      label: "Train and fine-tune models",
      cells: [
        ["no", null],
        ["no", null],
        ["no", null],
        ["yes", "What Unsloth is known for"],
      ],
    },
    {
      label: "Open source",
      cells: [
        ["yes", "MIT"],
        ["yes", "MIT"],
        ["part", "App is closed, SDKs are MIT"],
        ["yes", "AGPL-3.0 and Apache 2.0"],
      ],
    },
  ],
};
