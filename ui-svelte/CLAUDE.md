# ui-svelte — web UI

## Purpose

The single-page web app for quartermaster, served by the Go server under `/ui/`. **One bundle,
port-gated into two apps** (`App.svelte` `onMount` fetches `GET /api/mode`):

- **Operator dashboard** (main listen port): model catalog and loading, per-model config tuning,
  live activity/metrics/logs, GPU memory, API-key management.
- **Playground** (separate `-playground-port`): a login-gated, per-user interactive app (chat,
  images, video, 3D, speech, music, transcription, decision) with **server-backed** chat history + prefs. Rendered by
  `PlaygroundApp`, NOT mounted inside the dashboard.

## Which doc

| Doc | Covers |
|---|---|
| [`dashboard.md`](dashboard.md) | Every dashboard route: Home, Models, a model's own page (Now / Parameters / Requests / Log), Activity, API keys, the Downloads menu, Settings + managed backends, and the LED drawings |
| [`browse.md`](browse.md) | `/browse` — the Hugging Face model browser: filters, infinite scroll, model-card sanitization, the file table and the fit column |
| [`playground-chat.md`](playground-chat.md) | `ChatInterface` / `ChatMessage` — server-run turns, models of connected machines, reasoning headers, read-aloud, diagrams |
| [`playground-tools.md`](playground-tools.md) | Modes, tools and the KV-prefix rules: web search, assistant tools, memory, ask wizard, shopping, file attachments |
| [`playground-media.md`](playground-media.md) | The Image, Speech and Music studios + `MaskEditor` |
| [`playground-3d.md`](playground-3d.md) | The 3D tab: the promptless composer, the synchronous TRELLIS.2 route and the GLB viewer's disposal rules |
| [`launch-args.md`](launch-args.md) | Design note (not implemented): the two launch-argument panes, flag ownership and the flag-validation table |

## Tech stack & build

- **Svelte 5** (runes mode), **TypeScript**, built with **Vite 8**.
- **Tailwind CSS v4** (via `@tailwindcss/vite`) plus a hand-written `src/index.css` for theme tokens.
- Client-side routing with `svelte-spa-router` (hash routing); the router table lives in `App.svelte`.
- Notable deps: `chart.js` (performance charts + ```chart blocks), `mermaid` (```mermaid diagrams,
  lazy-imported), `highlight.js` + `unified`/`remark`/`rehype` + `katex` (markdown/math in chat),
  `lucide-svelte` (icons).

Build output goes to `../internal/server/ui_dist` (`vite.config.ts` `build.outDir`), which the **Go
server embeds** and serves, so its size is binary size. `scripts/compress-assets.mjs` runs after
`vite build` and **replaces** each compressible asset with its `.gz` (after checking that it unpacks
to the original), so do not expect a plain `.js` in there. `vite-plugin-woff2-only.ts` drops the
WOFF/TTF copies of every font; it must stay after `tailwindcss()` in both vite configs.
The app is mounted under `base: "/ui/"`.

| Script (from `ui-svelte/`) | Purpose |
|---|---|
| `npm start` | Vite dev server. Proxies `/api`, `/logs`, `/upstream`, `/unload`, `/v1`, `/sdapi` to the Go backend (`QUARTERMASTER_URL`, default `http://localhost:8080`). |
| `npm run build` | Production build into `ui_dist` (`--emptyOutDir`). |
| `npm run check` | `svelte-check` type checking. |
| `npm test` / `npm run test:watch` | Vitest unit tests. |
| `npm run docs` | Renders the help wiki (`internal/server/wiki_articles.json` + `src/lib/wiki-categories.json`) into the repo's `docs/` tree. `-- --check` fails instead of writing, for CI. Run it after editing an article; `docs/*.md` is generated and never hand-edited. |
| `npm run shots` | Screenshots a **running** instance into `.shots/<label>/` (gitignored), dark+light, for the site and for visual diffing. `-- --demo` fakes a loaded model and live metrics over the instance's *real* catalog; `-- --playground` also shoots the playground app on its own port, against canned threads and a route that **refuses every write** (its history stores PUT the whole list and the server GCs what vanishes — a leaked write would eat the user's chats). The one request it answers instead of refusing is `POST /v1/systemone`, with a canned decision so the Decision shot has an answer without loading a model. `-- --playground-image <file>` supplies the one thing that can't be synthesized. Host name, build number and cloned voices are replaced: the pictures are public. Nothing it does loads a model or sends an inference request. `-- --native` fakes the `qm*` bindings to shoot the app-window chrome. See `scripts/shots.mjs`. |
| `npm run readme-header` | Draws the README's header into `docs/assets/header.svg` + `-light`: mark, name (as outlines) and a recorded loop of the real `fireField.ts`. GitHub shows it in an `<img>`, where CSS animation runs but no script or font loads. |
| `npm run site` | Builds the public GitHub Pages site into `.site/` (gitignored) — landing page from `site/content.mjs`, `/docs/*` from the same wiki corpus. `-- --serve` previews it on :4321; `-- --adopt .shots/current` pulls fresh screenshots into `docs/assets/`. Deployed by `.github/workflows/pages.yml`; you never need to run it to publish. |

From the repo root, **`make test-ui`** runs `npm ci && npm run check && npm test`. Run it after
changing anything under `ui-svelte/`.

## Directory layout

| Dir / file | Role |
|---|---|
| `src/main.ts`, `src/App.svelte` | Entry point + root. `App.svelte` fetches `/api/mode` and renders either the dashboard shell (Sidebar + Router) **or** the standalone `PlaygroundApp`. |
| `src/routes/PlaygroundApp.svelte` | Playground root: gates the app behind login (`playgroundAuth` `me`), hydrates server-backed chats/prefs, then mounts `PlaygroundShell`. |
| `src/routes/PlaygroundShell.svelte` | Playground shell: `PlaygroundSidebar` (New chat, the rooms, then the saved threads of the room you are in; one component, folds to icons, a sheet on a phone), the open room, and the Settings dialog (**General / Memory / Web Search / System Prompt**). The threads of every kind go through `lib/playgroundThreads.ts`. See **Phone layout** under Conventions. |
| `src/routes/Login.svelte` | Playground username/password sign-in **and** sign-up (hashed; unknown users are rejected, not registered). Opens on the sign-up pane when `GET /auth/accounts` says no account exists yet. |
| `src/routes/` | Top-level pages mounted by the router. |
| `src/components/` | Reusable UI components (panels, modals, gauges, charts, tooltips). |
| `src/components/TitleBar.svelte`, `WindowControls.svelte`, `src/lib/windowRow.ts`, `src/lib/native.ts` | The app window's top row (tabs + window buttons, drawn over the page) + the `qm*` bridge. See **The window's top row**. Feature-tested, never build-flagged — see Conventions. |
| `src/components/UIScaleControl.svelte`, `src/stores/uiScale.ts` | Interface size (`--qm-scale` → `zoom`) as a snapped slider, plus Ctrl+Plus/Minus/0. In Settings → Appearance (with the theme dropdown) and the playground's General settings — not in the sidebar footer. |
| `src/components/SoftwareUpdate.svelte`, `src/stores/update.ts` | Which build is running, check for a newer one, apply it. Settings → System; shares its state with the sidebar's update button. |
| `src/components/UpdatePill.svelte`, `WhatsNewModal.svelte`, `src/lib/releaseNotes.ts` | The update offer in the side menu + the release-notes popup, and the passive post-update "New in vX" chip. Popup opened via the `whatsNewOpen` store, host mounted once in App. Notes render through `hubMarkdown.sanitizeHTML` (network content). Never auto-opens. |
| `src/components/TabStrip.svelte`, `src/stores/appTabs.ts` | The app window's browser-style tabs (shell side). |
| `src/lib/embed.ts`, `src/lib/tabScope.ts`, `src/lib/sessionSync.ts` | The frame side of a tab: embed detection + the postMessage wire, per-tab storage keys, cross-document history convergence. |
| `src/components/playground/` | The playground's per-mode interfaces and shared widgets. |
| `src/stores/` | Backend state, SSE wiring, persisted prefs, theme, routing. |
| `src/lib/` | Framework-agnostic helpers: API client modules, shared `types.ts`, markdown/histogram utilities, the `scrollFade` action. |
| `forms.css` | Settings rows (`.cfg-*`) and the dialog frame (`.qm-dlg*`). |
| `index.css` | Theme tokens, dark/light variables, shared component classes (`.btn`, `.seg`, `.card`, `.composer-*`, `.scroll-fade-y`). |
| `site/` | The public GitHub Pages site — `build.mjs` (generator), `content.mjs` (landing copy, the README's story in the README's order), `styles.css` (its own copy of the app's tokens), `site.ts` (the one script: theme, tabs, copy, the hero's graphics card with the real `fireField.ts`, the mark in dots), bundled by Vite into `assets/site.js`. No Svelte. Works without scripts and makes no outside request. Its `/docs` half is the same wiki corpus as the Help modal. |
| `vite.config.ts`, `svelte.config.js`, `tsconfig.json` | Build / compiler / TS configuration. |

## State / API

Backend communication is centralized in `src/stores/api.ts`, with shared types in `src/lib/types.ts`.

- **Live updates use SSE.** `enableAPIEvents()` opens an `EventSource` on `/api/events` with
  auto-reconnect (exponential backoff). The envelope `type` is dispatched to writable stores:
  `modelStatus` → `models`, `logData` → `proxyLogs`/`upstreamLogs`, `metrics` → `metrics`,
  `inflight` → `inFlightRequests`, `liveTokens` → `liveRequests` (one entry per in-flight request, by `request_id`), `backendMetrics` → KV-fill /
  throughput gauges. `connectionState` drives `ConnectionStatus`.
- **Polling** covers what SSE doesn't: `startPerfPolling()` (`stores/perf.ts`) calls
  `fetchPerformance()` against `/api/performance` (`stores/vram.ts` derives `vramBreakdown` —
  System / Weights / Draft / KV / Checkpoints / CUDA / Foreign — via `estimateSegments`), and both
  hub downloads and backend installs poll their `/jobs` endpoints only while a job runs.
- **REST:** model load/unload via `/upstream/<model>/` and `/api/models/unload[...]`; the config
  editor uses `/api/models/<id>/config`, `/override`, `/variant`, `/preview` and a live `/estimate`
  load-plan preview; global tuning `/api/settings`; Observe `/api/kvcache` + `/api/canon`; API keys
  `listApiKeys`/`upsertApiKey`/`deleteApiKey`; self-update `versionInfo` + `/api/update`. Playground
  interfaces call the OpenAI-compatible / SD endpoints through their own `lib/*Api.ts` modules
  (`chatApi`, `imageApi`, `audioApi`, `speechApi`, `musicApi`, `rerankApi`, `sdApi`, `decisionApi`).
- **Persistence:** `stores/persistent.ts` (`persistentStore`, localStorage) for dashboard prefs and
  tallies. Playground state is **server-backed**: `stores/chatHistory.ts`
  (`chatSessions`/`activeChatId`/`generatingChatId`, `loadChats` + debounced `PUT /api/chats`),
  `stores/prefs.ts` (`userPref()` bound to `/api/prefs`), `stores/playgroundAuth.ts`
  (`me`/`login`/`logout`/`checkMe` via `/auth/*`, `playgroundPort`). `stores/hubJobs.ts` holds
  download jobs, `stores/observe.ts` the Observe tab/window state, `stores/playgroundActivity.ts`
  the sidebar activity dot.
- **Self-update** lives in `stores/update.ts`, not in either component that shows it: the sidebar
  button and Settings → System (`SoftwareUpdate.svelte`) are two windows onto ONE server-side
  process, and component-local state gave each its own poller and its own idea of whether an
  update was running.

## Prompt enhancement (Images and Video tabs)

`lib/promptEnhance.ts` + the Enhance button in `playground/ImageInterface.svelte` and
`playground/VideoInterface.svelte`.

Both id fields (the Settings table, and the per-model picker in `ModelParameters.svelte`) are
**free text with a suggestion list, never a dropdown**. Nothing server-side validates
the id against the catalog: `promptEnhancerFor` resolves any id, row or no row, and the id is
passed straight through as `model` on the chat request. A closed list would be a rule the UI
invented and the server does not have, and it would block the ordinary case of naming a model you
are about to install.

The list is `Combobox.svelte`, not a native `<datalist>`. A datalist is drawn by the BROWSER, so it
reads none of the theme tokens and, worse, ignores `zoom` - which is how interface scale is
implemented here, so at any scale but 100% it painted at the wrong size beside the field it belongs
to. Combobox is `Select.svelte` with the list left open-ended: the two share the popup chrome
(`.qm-popup*` in `index.css`) and the placement rules (`lib/popupPlace.ts`, the fixed positioning,
the zoom division and the flip-up threshold) so they cannot drift into looking like two widgets.
What it does NOT share is the commit rule - nothing is highlighted when the list opens, and every
keystroke drops the highlight, so Enter commits what was TYPED unless the user has walked onto a
suggestion with an arrow key. The same component backs the LoRA adapter rows and the Settings
table's id field (`inputClass` swaps its chrome for that form's).

The picker's suggestions merge three sources into one grouped list, deduped case-insensitively and
in this order: the Settings entries, the ids `listDetectedPromptEnhancers` reads from
`GET /api/prompt-enhancers/detected` (`DetectedEnhancer` in `stores/api.ts`). Detection is keyed
on the same family the model table groups by (`baseKey` of the id with `_` and spaces folded to
`-`, matching the Go side), and a detected id whose name says no direction is offered for both
fields, and finally **every chat model in the catalog** (`modelCategory(m) === "llm"`, minus
rerankers - reused rather than re-derived, so it cannot drift from the bucketing the Models tab
sections by). That last group is what makes this field self-correcting: the id carries a quant, so
one typed from memory comes out truncated (`gemma-4-e2b-it-qat` for
`gemma-4-e2b-it-qat-ud-q4_k_xl`), saves clean, and 404s later at the Enhance button with nothing
on screen connecting the two. The config editor also warns outright when the typed id is in no
catalog model, offering the nearest prefix match as a one-click fix, and `enhanceHttpError` names
the id in the 404 and separates "no such model" from "a restricted listener does not expose it".
On an empty field whose family has a candidate, the candidate shows as the input's
placeholder with a "Don't use one" action that writes the `none` sentinel, because autogen would
otherwise fill the field again on every regen and leave no way to refuse (see
`internal/autogen/CLAUDE.md`). The old "no Settings row" warning now fires only when the id has
neither a row nor a per-model prompt; with a prompt it says which source will run instead.

**The enhancer row does NOT take an mmproj.** A vision enhancer is a VL model plus a projector,
but that pairing belongs to the model, not to the enhancer role: `generate.go` wires a discovered
(or override-named) projector onto EVERY profile of a model, `--no-mmproj-offload`, so the plain
id already accepts images. A second projector field here would be a competing place to wire one,
and the two would disagree. The `-vision` twin is the same pair with the projector GPU-resident.
The Settings row instead flags `vision` ticked on a catalog model whose `capabilities.vision` is
false, which is the failure that otherwise looks like it worked.

An image model can name a rewrite model in its config editor; the server resolves that id and
ships it as `Model.promptEnhancer` on `/v1/models`, so the button renders only for models that
have one (absent, not disabled: a model with no configured enhancer and none detected ships no
field).

It can name **two**, one per direction (`promptEnhancerEdit` for requests that carry a reference
image), because Qwen ships PE-T2I and PE-I2I and they are not interchangeable. Two fields rather
than a list: the direction is unambiguous at press time, so the composer picks for the user instead
of asking. Either half alone still covers both directions (an empty field is first filled by the
detected candidate for its direction, then the other half stands in), since hiding the button on a
model that plainly has an enhancer reads as a bug, and the rewrite is reviewable in the box either
way.

Each direction also has a **Prompt** button beside the id field, opening a dialog that edits this
image model's own system prompt (`promptEnhancerPrompt` / `promptEnhancerEditPrompt`). It is a
dialog rather than a textarea on the form because it is a multi-KB document written once and then
rarely looked at; the button carries a dot when the model has one. The prompt is saved byte for
byte (the server rejects only an all-whitespace one, since leading indentation and a trailing
newline are often part of a published PE prompt), and it outranks the Settings row's at serve
time; the status line under the id says so whenever it is set.

The rewrite runs **here, on the client**, and lands back in the prompt box rather than being
applied inside the image route. That is the whole design: these models fail by confidently
inventing details, and an invisible rewrite surfaces only as a picture that is subtly not what was
asked for, with nothing to point at. `preEnhance` keeps the pre-rewrite text for a one-click
revert, and an `$effect` drops the revert offer as soon as the prompt stops matching what the
enhancer produced, since after a manual edit "revert" would throw work away rather than undo a
machine edit.

`cleanEnhanced` strips the wrappers these models add (a leaked `<think>` block, a code fence, a
"Enhanced prompt:" label, wrapping quotes). The quote strip is deliberately conservative: it fires
only when the same quote character appears nowhere inside, because `"OPEN" on a shop sign` is a
prompt whose quotes are content. `lib/promptEnhance.test.ts` pins that case.

`parseEnhanced` runs first and is the layer that matters in practice. Qwen's official PE system
prompts mandate a JSON object (`{"rewritten_prompt", "wh_ratio", "ratio_follow"}`), and these
models **deliberate in plain prose, not `<think>` tags**, so neither
`chat_template_kwargs: {enable_thinking: false}` nor `--reasoning-format` can separate the
thinking from the answer: the trailing object is the only reliable cut point. So it scans for
balanced top-level objects (string- and escape-aware, since prose balances braces too) and takes
the **LAST** one with a usable prompt key, because a model quoting its own schema back during
deliberation puts an example object earlier in the stream. No object => fall through to
`cleanEnhanced` on the raw text, which is what an ordinary non-Qwen rewriter needs.

Two consequences of that deliberation being untaggable: `MAX_TOKENS` is 4096, not the 1024 this
started with (a rewrite that never reached its JSON is a rewrite that never happened), and
`finish_reason === "length"` with no structured object is reported as its own error naming the
budget, instead of pasting several thousand tokens of raw reasoning into the prompt box.

`wh_ratio` is applied, not just parsed: `ImageInterface.svelte` snaps it to the nearest entry in
`ASPECTS` and sets the aspect control, but only when `ratio_follow` is empty (an img2img turn
already matches its input) and only with a note above the box saying so, since a control that
moves silently is worse than one that does not move. `revertEnhance` puts the prompt and the
aspect back together; a manual edit to the prompt clears the offer for both, because editing the
rewrite is accepting it.

The enhancer is a normal catalog model, so on a single-GPU box it evicts the image model and the
image model swaps back in to render. Slow, but correct: the alternative is a second scheduler,
which the architecture forbids.

**The Video tab is the same code with one substitution.** `VideoInterface.svelte` picks the
direction off the **start frame** rather than an img2img base: a start frame present means the
edit enhancer (`promptEnhancerEdit`), absent means the text one, with the same fall back to
whichever is configured. The frames are what get attached as reference images, and only to a
vision enhancer. The swap is also a better trade here than on the Images tab, which is why the
button is offered at all: one rewrite ahead of a render measured in minutes, and LTX genuinely
needs it (it is trained on long single-paragraph audio-visual captions and degrades on a short
prompt, so a bare prompt is out of distribution rather than merely vague).

## Image attachment intake

`lib/imageNormalize.ts` is the one place an "image" the UI holds becomes bytes a backend can read.
Two different things break here, and they look identical on screen.

**1. A media ref is not an image.** An image in the playground has two representations. Fresh ones
(an attachment, a just-rendered result) are inline `data:` URLs. The moment a session syncs,
`playground.go extractMedia` splits every inline blob out to disk and rewrites it to
`/api/media/image/<hash>.png`, and the client's copy comes back holding that ref. An `<img>` renders
a ref perfectly, because the BROWSER resolves it, so nothing on screen distinguishes the two until
one is handed to a model: llama.cpp treats the string as bytes to decode and answers
`400 Failed to load image or audio file`, sd-server ignores it silently. The Chat tab never hits
this because the SERVER inlines refs on replay (`turns.go inlineMedia`) - exactly the step a
client-built request skips. `resolveImageDataUrl(url)` is the fix and the choke point: pass-through
for a `data:` URL, fetch-and-inline for anything else. Called inside `enhancePrompt` rather than at
its call sites, and by `ImageInterface.toB64` on the render path.

**2. The browser and the backends do not agree on what an image is.** `accept="image/*"` plus
Chromium's codecs let WebP, AVIF and HEIC in, and they render perfectly in the thumbnail.
llama.cpp decodes an attached image with **stb_image**, whose formats are PNG / JPEG / BMP / GIF /
PSD / PIC / PNM / TGA, so a WebP reaches a vision model as bytes it cannot parse and returns the
same 400, naming neither the file nor the format. WebP is what "Save image as" hands you for much
of the web, and `chatHelpers.ACCEPTED_IMAGE_FORMATS` even advertises WEBP.

So intake re-encodes anything that is not PNG or JPEG through a canvas, in `normalizeImageFile`,
called from `ImageInterface.attachFiles` and `chatHelpers.fileToDataUrl` - the only two places a
user's FILE becomes a data URL. The browser has already decoded it for the thumbnail, so the cost
is one draw. Target is PNG, not JPEG, because an attachment can carry alpha and flattening it onto
an invented background changes what the model is shown. `normalizeImageFile` NEVER rejects: a
failed transcode falls back to the original bytes, so a browser refusing its own attachment
surfaces as the backend's real error instead of the image being dropped here. `attachFiles` awaits
the batch with `Promise.all` rather than appending per reader callback, because `attached[0]` is
the edit target and completion order was choosing it.

`imageNormalize.test.ts` runs under `// @vitest-environment jsdom`: `toDataUrl` uses `FileReader`,
which node has no global for (it has `Blob`, which is why the failure reads as a surprise).

`enhanceHttpError` (`lib/promptEnhance.ts`) maps the backend body to something actionable: the raw
llama.cpp envelope in the UI made this exact, fixable cause read as an opaque 400.

## Chat compaction

`lib/chatCompact.ts` + `ChatInterface.svelte` `compactNow()`. Folding is a **boundary move**, not a
delete: `summary` + `compactedCount` say "resend the summary plus everything after index N"; the
full transcript stays on disk and on screen (a divider marks the boundary).

- **Automatic** — `maybeCompact()` after each turn, only once live KV usage crosses `COMPACT_AT`
  (0.8).
- **Manual** — `runManualCompact()`, from typing `/compact` in the composer (intercepted in
  `sendMessage()`, exact match only, no attachments) or clicking the context bar next to the model
  name. **No KV threshold**: asking for it by hand means compacting *before* the window fills, so a
  "not full enough" refusal would defeat the point. Toasts what it did.

**The summary is one more user turn on the live conversation** (`summarizeLive` ->
`summarizeInPlace` -> `POST /api/chats/compact`). It sends what the next turn would: `turnSetup()`'s
system prompt and tool list (the same function `regenerateFromIndex` builds them with, so the two
cannot drift), `messages.slice(compactedCount)`, then `compactInPlacePrompt` as a final user
message naming where the kept tail begins. The server keys it to the chat's own
`X-Conversation-Id`, so the slot's KV is reused. The old standalone request (older messages only,
no tools, no conversation id) was a different conversation to the slot cache: it evicted the chat
it was summarizing, a multi-GB snapshot save on a hybrid model. It survives only as the fallback
when the in-place call fails. A user message, not a system one: Qwen templates reject a system
message anywhere but first. The chat title is asked the same way (`liveTurn` + `titleInPlace`),
and the date line is frozen per chat: see [`playground-chat.md`](playground-chat.md).

The summary call runs with `enable_thinking: false` and strips any `<think>` block anyway: with
reasoning on, the model can spend the whole `max_tokens` budget thinking and return an empty
`content`, which used to surface as an intermittent "Compaction failed" on a healthy model. The
manual toast now carries the reason.

Both keep the last `KEEP_RECENT` (6) messages verbatim and snap the boundary forward to a `user`
message, so the kept slice never starts on an orphaned assistant/tool reply whose `tool_calls` were
summarized away.

That is why compaction can never shrink ONE message too big for the window: it is the newest, so
it is always kept. That case is handled server-side before round 1
(`internal/server/turnsdigest.go`, opted into per turn with `digestAt: COMPACT_AT`). The client's
only duties are to send a stored `digest` through `forModel()` and to drop it on edit; see
[`playground-chat.md`](playground-chat.md).

## Decision tab

`playground/DecisionInterface.svelte` + `lib/decisionApi.ts` (+ `decisionApi.test.ts`). A **decision
model** is a llama.cpp model served on `POST /v1/systemone` (TypeSafe System One): it is shown a
state and asked questions, and answers each with a probability distribution, not prose. The
catalog marks one with `capabilities.decisions` (and `decision_type`), which `modelCategory`
checks **before** embeddings and the llm fallback, so the category `decision` ("Decision" in
`MODEL_CATEGORIES`, mirrored by Go `autogen.CategoryOrder`, which a test pins) keeps these out of
every chat picker (those filter on `=== "llm"`). `playgroundTarget` opens them in the `decision`
tab; the Dashboard labels `/v1/systemone` requests "decision"; the HF browser filters on the
`decision` tag (`internal/hub/hf.go`).

The layout is a form, not a builder: a **Prompt** (the state), one **Question** with a 3-way
Choice / Score / True-false toggle, and the answers that type allows (options, levels, or what
true and false mean). The API takes many questions per request, the tab asks one, sent under the
fixed id `answer` (an older saved list keeps only its first entry). It renders the same with no
decision model on the box: the composer shows an empty "No decision model" slot and Run is
disabled, instead of a placeholder screen hiding what the tab does.

The tab is stateless: no history drawer (`hasHistory` excludes it), no per-run record. The prompt,
the question and the model are per-user prefs (`playground-decision-*`), so a tuned question
survives a reload and the answer does not. Request shaping is all in `decisionApi.ts`: the Prompt
box and each question's instructions are sent as JSON when they parse to an object or array and
as the typed string otherwise (a bare `42` stays prose); blank choice rows are dropped; an empty
state is `null`, and blank instructions are omitted. `validate` only stops the structurally
broken (no model, no question, a missing or duplicate id, fewer than 2 named options, an
undescribed score level). It never demands a state or instructions: lfm2-d1/-omni and vllm-d3 take
a null state and vllm-d3 questions without instructions, and llama-server is the one that knows
which model may; everything else is the server's 400, shown verbatim (`errorMessage`
unwraps llama-server's `{error:{message}}` and tolerates plain text, with a hint for 501).
Attachments follow `capabilities.vision` (a paired projector): the dashboard catalog has no
`architecture` block, and no audio-reading decision model is emitted yet. Without it the
control is hidden.

Before a run, and before any load (`stores/api.ts` `loadModel`), `lib/decisionBackend.ts` checks
`capabilities.decision_backend_outdated`: the server found no `systemone` in the model's
llama.cpp build (`internal/server/decisionsupport.go`). It asks once per model per session,
with "Load anyway" for a build the scan cannot read. Images go through `normalizeImageFile` like every other tab.

Answers render per type: choice as probability bars sorted descending with the winner filled,
score as a bar per level (labels from `legend`) under a scale strip carrying the expected-score
marker, noul as one false/true gauge.

## App-window tabs

The app window carries browser-style tabs in its top row. **The dashboard is not one of them** —
it is what the window *is* (`activeTabId === ""`), and the name at the top of a tab's side menu is the
way back to it (`qm-tab-window` with `act: "home"`). Tabs are what gets opened on top: today the
playground, which lives on its own port.

### The window's top row

The window has no caption. Its first `2.75rem` (`ROW_REM`, `h-11` / `pt-11`) hold the side menu's name,
the tabs, and the three window buttons. **It is the tabs' row on every page**, with or without a chat
open, so page content never starts in it and nothing moves when a tab opens. After the tabs comes the
one button for a new chat (a bubble that opens out to "New chat" on hover; `?new=1` gives the tab an
empty chat of its own). The side menu's own chat button is therefore for a browser only.

- **`TitleBar` is a `fixed` overlay, not a bar above the page.** A tab is a frame that fills the window,
  so its side menu can run to the top edge only if nothing sits above it. The dashboard's `<main>` pads
  itself, the playground leaves an empty `h-11`.
- **The tabs start where the side menu ends**, and only the page knows where that is: `use:menuEdge`
  publishes it, a frame posts it (`qm-tab-row`) together with its own width. The shell scales by the two
  widths, because Chromium enlarges a frame's content by the embedding page's `zoom`.
- **`use:windowDrag` makes a row move the window**, controls excepted. In a frame it waits for 4px of
  movement, so an element marked `data-drag` can be a button too (the name).
- **A full-window overlay in a frame keeps clear of the row** with `var(--qm-row)`: the shell draws over
  the frame.

### The tabs are frames

- **A tab is a cross-origin `<iframe>`, and it had to be.** Pointing the single WebView2 at the
  playground instead would tear down its JS context, and a turn in flight is a streaming `fetch`
  owned by that context — every glance at the dashboard would abort the generation. Frames stay
  mounted (`display:none` when not in front), so a background tab keeps streaming. The dashboard is
  hidden the same way rather than unmounted: it holds router state, the log stream and the metrics
  history.
- **Zero Go changes.** Nothing serves `X-Frame-Options`/`frame-ancestors`, and the playground cookie
  is `SameSite=Lax` — a port is not part of a *site*, so `:1250` → `:1251` is same-site and the frame
  stays logged in. Right-click → browser reuses `qmOpenExternal`.
- **Cross-origin means the shell can read nothing from the frame** — not `document.title`, not a
  store. The tab label and the generating bolt arrive as `postMessage` (`lib/embed.ts`, both ends),
  addressed to the exact shell origin passed in as `?qmshell=`, never `"*"`: the label is the user's
  chat title.
- **`isNative` is a feature test AND an embed check** (`lib/native.ts`). WebView2 runs its
  document-creation scripts in every frame, so an embedded playground *sees* `window.qmDrag`, while
  `chrome.webview` (what the bindings post through) is exposed only to the top document. Without the
  embed check the frame draws a second set of window buttons that all throw. `openExternal` in a
  frame asks the shell to make the call.
- **The frame needs `allow="microphone; clipboard-read; clipboard-write; autoplay"`.** A cross-origin
  frame is denied all of it by default, which would break speech/audio recording and every copy
  button — silently, and only inside the app.
- **Every control in the row must `stopPropagation` on `mousedown`**, or the window drag eats the click.
- **Per-tab state is opt-in, not automatic.** All tabs are frames on ONE origin, so they share one
  `localStorage`. `lib/tabScope.ts` suffixes only the three "which thread is open" pointers with the
  tab id; prefs and caches stay shared on purpose. Ids count up from zero each window session, so the
  first tab reopens on the thread it had.

### Cross-document history convergence

`lib/sessionSync.ts`. Each history store holds the **whole** list and PUTs the whole
list, so two documents are two owners of one blob and the last flush wins — create a chat in one and
the other's next PUT deletes it, taking its media (the server GCs a vanished session's files). This
predates tabs; two browser tabs on the playground port always had it. Tabs make it routine.

The fix is convergence, not locking: every document broadcasts its list (debounced 400 ms, because
`patchLast` rewrites it per token) and merges what it receives, so the racing PUTs carry the same
content. Merge order: the **locally generating session always wins** (it is being written a token at
a time; any remote copy is stale by definition), then higher `updatedAt`, then deletions. Deletions
travel explicitly *and* leave a 60 s **tombstone** — naming the deletion is not enough on its own,
because the other document's in-flight broadcast was composed before it heard and still carries the
corpse. Tested in `lib/sessionSync.test.ts`, including that race.

A merge takes a remote copy only when its `updatedAt` is **strictly** newer, so an edit that does
not bump is invisible to the other documents and is reverted by their next PUT. That is why the
header's rename (`PaneHeader` `onRename`, each tab's `renameThread`) bumps even though it moves the
thread to the top of the history. It sets `titled`, which every auto-title path already honours;
Chat's model-written title re-checks it after its request returns, since a rename can land while
the model is still thinking. A cleared title goes back to the tab's derived one (`titled: false`).

## Conventions

- **Svelte 5 runes** throughout — `$state`, `$derived`, `$effect`, `$props`; stores read with the
  `$store` auto-subscription. Components are mounted with `mount()` (`main.ts`), not the legacy
  constructor API.
- **Component organization:** generic widgets in `src/components/`; the playground's mode-specific
  interfaces and helpers under `src/components/playground/`. Pages in `src/routes/` stay thin,
  delegating to components and stores.
- **Splitting big components:** only *pure*, non-reactive helpers move out into a sibling `.ts`
  (`modelCmdForm.ts`, `playground/chatHelpers.ts`, `playground/imageGen.ts`). Anything reading
  `$state`/`$derived`/stores-as-component-state stays in the `.svelte` — moving a template section
  out means a props/`$bindable` rewrite across dozens of fields, which is a refactor, not a split.
- **Text from a model is untrusted HTML.** It has read web pages, and with connected machines it may come
  from another computer. `renderMarkdown` sanitizes its own output (`clean` in `lib/markdown.ts`), so
  `{@html renderMarkdown(...)}` is safe; any other `{@html}` or `innerHTML` needs `escapeHtml`,
  `sanitizeHTML` or `sanitizeSvg` first. The server also forbids scripts that are not part of the build
  (`uiPolicy` in `internal/server/ui.go`), which the Vite dev server does not: try new libraries that
  load workers or evaluate code in a real build.
- **Prompt lines and tool lists are KV-prefix surface.** Every advertised tool and every system-
  prompt line is carried on every turn of every chat, so a byte change invalidates the llama.cpp
  prefix cache. Keep them stable and gate a prompt line on the same flag as the tool it describes;
  see [`playground-tools.md`](playground-tools.md).
- **Styling:** Tailwind utilities plus theme tokens and shared classes in `src/index.css`
  (dark/light via the `data-theme` attribute set in `App.svelte`). The `scrollFade` action
  (`lib/scrollFade.ts`) backs `.scroll-fade-y`. **Don't name a custom class after a Tailwind
  utility** — a `.collapse` of our own inherited `visibility: collapse` and hid the chat boxes.
  Boolean settings use the `Toggle.svelte` switch (`size="sm"` in dense config grids), not a raw
  `<input type="checkbox">`; tick boxes are only for multi-select lists (pick N of M).
- **Buttons are `.btn` plus modifiers (`index.css`), never hand-rolled hover/case utilities.**
  A button is a filled pill with no outline, in sentence case. `.btn--icon` for glyph-only buttons.
  Colour: `--primary` (filled), `--primary-outline`, `--ghost`, `--quiet` (the `.seg` look:
  muted label, neutral hover; for per-row actions in a long list). Destructive has three weights:
  `--danger` (filled red) only for an irreversible confirm, `--danger-outline` for a globally
  reachable destructive action (Unload all), `--danger-hover` for removing one row item. Variant
  hovers are written `:hover:not(:disabled)` so they tie `.btn`'s own hover on specificity and win
  by source order; a bare `:hover` loses to it. Use `error`, never
  Tailwind's `red-*`/`rose-*`: the token is re-tuned per theme, the palette is not.
- **The frame is the page's own tone.** `--color-chrome`, `--color-rail` and `--color-background` are
  one colour, so there is no seam to draw: the dashboard has one hairline beside its side menu, the
  playground none. Structure comes from `surface` blocks and space. Before adding a border, check
  whether a gap already says it.
- **A component's own `<style>` beats anything in a Tailwind layer**, whatever the specificity. So a
  `.composer-row button` rule in `index.css` cannot restyle `Select`: give the component a prop
  (`bare`) instead.
- **LED drawings share `lib/ledCanvas.ts`**: sharp at any interface scale, one fixed-rate loop, asleep
  while hidden, 6 Hz and `still` under `prefers-reduced-motion`. Draw lit dots only, no backplate.
  `LiveLine` is the one "please wait" line. See the table in `DESIGN.md`.
- **Phone layout (playground only).** Below Tailwind's `md` (768px) the playground is one column.
  `stores/playground.ts` `narrowStore` is the same breakpoint as a matchMedia, for the few things CSS
  cannot do; everything else is `max-md:` classes so script and CSS cannot disagree.
  - The side menu (rooms and threads together) is a sheet with a scrim (`navOpenStore`, not
    persisted) opened by the `md:hidden` menu button in `PaneHeader`, and by a bare band the shell
    draws for the two rooms with no PaneHeader (Transcription, Decisions). `inert` while closed, so
    its off-screen rows are not tab stops. Picking anything closes it. Between 768 and 900px it
    folds to icons by itself.
  - Studio tabs (Speech, Music, Images, Video, 3D) stack: the side panel goes on top, `max-md:w-full`
    and capped at `max-h-[45%]` (Speech 35%: the voice list matters less than the takes), and the
    panel's own inner scroller takes the overflow. The Images/Video prompt lives IN that panel, so it
    cannot become a hidden sheet the way the history does.
  - Anything revealed only on hover (row delete, attachment remove) also carries
    `[@media(hover:none)]:opacity-100`; a phone has no hover, so without it those buttons do not
    exist there. Write new hover-revealed controls the same way.
  - `lib/tooltip.ts` ignores an enter/focus arriving within 800ms of a touch `pointerdown`. Phones
    fire compatibility `mouseenter` on a tap and never a `mouseleave`, so every tapped button left
    its tip stuck on screen.
  - `h-screen` is `100dvh` (with a `100vh` line first as the fallback): a phone browser's `100vh` is
    the height with its address bar hidden, which put the composer below the fold.
  - Anything that floats OUTSIDE its box (`absolute left-full`, the chat's reply button) has no
    gutter to sit in once the box is full width, and the whole message list then scrolls sideways.
    Move such an action into the box below `sm` rather than clipping the scroller.
  Verify with `npm run shots -- --playground ... --widths 360 --height 595` (the owner's phone is
  360 CSS px, 595 tall with the browser bars, narrower than the usual 390 test width).
  **On the real phone** (Android over USB, Chromium browser): `adb forward tcp:9222
  localabstract:chrome_devtools_remote`, `adb reverse tcp:5179 tcp:5179`, run the Vite dev server on
  5179, then `chromium.connectOverCDP("http://127.0.0.1:9222")`, open a NEW page and pass that page
  (it has the same `route` method) to `installPlayground`. Route the page, NEVER the context: the
  context is the user's whole browser, and a context route would hijack their real, logged-in tab.
  The `localhost:5179` origin also has no login cookie, so a write that escaped would be refused
  anyway. `tap()` is refused on a CDP-attached page; `click()` works and still lands as touch.
  Measure overflow with `scrollWidth > clientWidth` on `overflow-x:auto` elements plus any element
  whose rect passes the viewport's right edge.
- **A page is `PageTop` + optional `PageTabs` + `Split`** (main column, details at the right). `PageTop`
  has no title: the side menu says where one is (`title` is for screen readers, `named` shows it on a
  model's own page). Put tabs or a search in that row rather than under an empty one.
- **Lay out by the column's width, never the window's.** Side menu, panel and interface size take their
  share first, so `md:`/`lg:` guess wrong and a table ends up scrolling sideways. `use:room`
  (`lib/room.ts`) marks a column `data-room="narrow snug tight"` (under 52 / 40 / 28rem) and `index.css`
  has the variants `narrow:`, `snug:`, `tight:`. Not CSS container queries: their layout containment
  moves `position: fixed` dropdowns in older engines.
- **A popup is `position: fixed`, placed by `lib/popupPlace.ts`.** An `absolute` one is cut by the first
  scrolling panel around it, sideways too: `overflow-y: auto` clips both ways.
  A panel wider than its button (the model list) uses `placePanel` from the same file.
- **One dialog frame: `components/Dialog.svelte`.** It owns Escape (front one only), focus, the backdrop
  and the column down the side: `tabs`, or a `side` snippet (Help). Its look is `.qm-side*` in
  `forms.css`: a tone of its own, and rows of fixed width so a scrollbar never covers them (WebKitGTK
  floats it over the content, Windows gives it space). Too narrow, it goes on top. `keep` is for one holding typed text: only its own buttons
  close it. Confirm, WebPicker, WhatsNew and Capture stay native `showModal()` because they must paint
  over every other layer; they borrow the look from the `.qm-dlg*` classes.
- **Settings are `SettingRow`s in a `SettingGroup`**, styled by `forms.css`. That file is outside any
  Tailwind layer, so a utility needs `!` to override it.
- **Text beside a control needs a floor or a wrap.** A shrinking flex child turns a sentence into a
  one-word column (`KnobSlider`'s note did).
- **Names come from the engine, explanations go in a tooltip.** Launch settings are all in
  `lib/params.ts`; `use:tip` takes `{ title, flag, text, foot }` for them. See principle 4 in `DESIGN.md`.
- **Table headers:** the global `table th` rule adds `p-2` on top of whatever the cell's content pads with, so a header whose cells hold padded buttons
  needs `p-0` on the `th`.
- **The native window is a feature test, never a build flag.** `src/lib/native.ts` reports
  `isNative` from the presence of the `qm*` functions `internal/nativewin` injects before it
  navigates. The same bundle serves the browser and `quartermaster -app`; nothing is conditionally
  compiled and nothing sniffs a user agent. Guard the WHOLE component on it, not just the buttons —
  window buttons in a browser tab would do nothing.
- **UI scale is `zoom` on `:root`, and viewport units must be divided by it.** The app window has no
  browser chrome, and WebView2 gives it no zoom the user can reach: the built-in Ctrl+Plus does not
  reach the page (measured), and go-webview2's `WebView` interface does not expose the controller's
  `ZoomFactor`. So `stores/uiScale.ts` sets `--qm-scale` and `index.css` feeds it to `zoom` — which
  scales layout, unlike a transform, so text stays crisp and clicks land where they look. **`zoom`
  does not scale `vh`/`vw`**: at scale 1.25 a `100vh` box measures 1.25× the viewport (measured: 561
  → 701). Every viewport unit in the app is therefore written
  `calc(90vh/var(--qm-scale))`, never bare `90vh`. `position: fixed` and `inset-0` need no
  correction — they already scale correctly. A coordinate you *compute* for a fixed element does,
  though; see the next bullet.
- **The three caption buttons are the one thing exempt from the UI scale.** `WindowControls`'
  wrapper carries `zoom: calc(1 / var(--qm-scale, 1))`, and `zoom` compounds down the tree, so the
  reciprocal multiplies back to 1 and minimise/maximise/close stay the 46x34 Windows itself draws at
  100%. The row around them still scales - that is the app's own chrome - but these are system
  verbs reached for by muscle memory, and they are in the corner every other window puts them in.
  They fill the row's height (`--winbtn-h`, screen pixels). The fallback `1` matters: the wizard shares
  this component and never sets `--qm-scale`.
- **A control that changes the zoom must commit on release, not on input.** `UIScaleControl`'s
  slider resizes itself: applying every intermediate `input` value re-lays-out its own track and
  thumb under the cursor mid-drag, so the pointer lands on a different fraction of the track than a
  frame earlier, which feeds the next value — the slider fights the hand and runs to an end stop.
  It writes the store from `change` (pointer release / keyboard commit) and keeps a local `preview`
  for the `%` label, leaving the `<input>` uncontrolled during the drag so the browser moves the
  thumb natively. Same rule for anything else that ever drives `--qm-scale`.
- **Anything anchored to a `getBoundingClientRect()` must divide by the zoom.** Rects, `innerWidth`
  /`innerHeight` and `clientX`/`clientY` are VISUAL pixels (they already include the zoom), but a
  `left`/`top` written into a style is in the element's LOCAL pixels, which the browser then
  multiplies by that same zoom again. `el.style.left = rect.left + "px"` therefore lands at
  `rect.left * scale` — right at 100%, and drifting further from the target the further it sits from
  the top-left corner. That is what untethered every tooltip and popup at any other interface size.
  `lib/uiZoom.ts` (`cssZoom`, `toLocalPx`) is the correction; `lib/tooltip.ts`, `lib/popupPlace.ts` (`Select`,
  `Combobox`, `Menu`) and the chat reply anchors all go through it. Ratio math like
  `(e.clientX - r.left) / r.width` is already zoom-safe — both operands are visual — and needs none
  of this.
- **`h-screen` is `100vh / var(--qm-scale)`** (`index.css`), so a full-height root fits at any scale. Nothing
  is subtracted for the window's top row: it is drawn over the page.
- **Tests:** pure-logic helpers carry colocated `*.test.ts` Vitest specs — mostly `src/lib/`, plus
  extracted component helpers (`playground/imageGen.test.ts`). Keep new utilities testable and add
  specs beside them.
