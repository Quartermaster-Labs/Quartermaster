# internal/server

## Purpose

Owns the HTTP layer: it builds the mux, applies cross-cutting middleware (auth, CORS, request
context, request-body filters, in-flight counting, metrics/captures), and dispatches model-routed
requests between the local router and remote peers. It also serves the OpenAI-compatible catalog,
the operations/UI JSON API, the embedded Svelte UI, and — fork additions — per-listener catalog
scoping, live token streaming, the `-generate` config-editor endpoints, the model hub browser, the
slot KV cache, the standalone playground app, and the `/v1/tools/*` tool-execution API
that external AI projects use to run the web-search / YouTube tools here instead of
re-implementing them.

## Which doc

| Doc | Covers |
|---|---|
| [`routes.md`](routes.md) | The full route table: what is registered where, and on which middleware chain |
| [`http-core.md`](http-core.md) | The mux, chains and dispatch — `Server`/`New`/`localPeerHandler`, auth + admin gating, per-listener scoping, metrics teeing, in-place reload, synthetic `?ctx=`/backend variants, VRAM protection, reasoning-effort translation, prompt canonicalization, the embedded UI |
| [`configapi.md`](configapi.md) | The `-generate` config editor + managed backend installs (`configapi*.go`, `backendsapi.go`, the pickers) |
| [`hubapi.md`](hubapi.md) | `/api/hub/*` — search, download jobs, the pre-download context sizer, reveal-folder, the in-app models-folder listing |
| [`slotcache.md`](slotcache.md) | Slot KV-cache persistence: preamble seeding, save/restore paths, pruning, the recurrent-arch seed skip |
| `videojobs.go` (package comment) | Async video renders: the job registry, the scheduler lease, the watcher goroutine |
| [`playground.md`](playground.md) | The playground app + the **server-owned turn runner**: tool loop, reasoning-box titles, tool-call replay, the quartermaster MCP, assistant memory |
| [`tools.md`](tools.md) | The chat tools' fetch paths (executors in `internal/tools`): web-search chain, `fetch_page`/SSRF guard, YouTube, calc/units/datetime, weather, currency, feeds, imgproxy — and the `/v1/tools/*` execution API (`toolsapi.go`) |

Also here: `turns_design.md` — the turn runner's design notes.

## Invariants worth knowing before you touch this package

- **One `Server`, N listeners, ONE router/scheduler.** Multi-listener operation and cross-port
  eviction depend on it; per-listener restriction lives in the *request context*, never in a
  handler. See `../../CLAUDE.md`.
- **A new `/api/*` ops or editor route goes on `adminChain`, not `apiChain`.** API keys gate the
  inference API only — they never cover the admin surface, which is gated by remote address.
  Getting this wrong publishes the config editor to whatever the port is bound to.
- **A prompt enhancer is resolved, never executed, server-side.** `promptEnhancerFor`
  (`apigroup.go`) turns a model's `promptEnhancer` / `promptEnhancerEdit` ids into the payloads
  shipped on `/v1/models` as `apiModel.promptEnhancer` and `.promptEnhancerEdit` (the same helper,
  called twice); the rewrite request itself is made by the CLIENT
  (`ui-svelte/src/lib/promptEnhance.ts`). Rewriting inside the image route would hide the rewrite:
  these models fail by confidently inventing details, and the only symptom would be a picture that
  is subtly not what was asked for. A blank id, or `autogen.PEDisabled` (`"none"`), yields `nil`
  and hides the button; every other id resolves: to its settings row when there is one (canonical
  casing, name, system prompt, `vision`) and to itself when there is not. The system prompt ranks
  the image model's own `promptEnhancerPrompt` / `promptEnhancerEditPrompt` (`ModelConfig`) above
  the row's, because one rewriter serves checkpoints that want very different output, and a
  row-less id whose NAME says `i2i` (`autogen.PromptEnhancerID`) is sent the reference image
  (`vision: true`); a row's explicit `vision: false` is a deliberate statement and is left alone.
- **Name-detected candidates are served from the loaded catalog.**
  `GET /api/prompt-enhancers/detected` (`configapi_enhancers.go`, adminChain) reports every
  `cfg.Models` id `autogen.PromptEnhancerID` recognises as `{model, direction, imageModel}`,
  stable-sorted because map iteration is not. It reads the LOADED config rather than rescanning
  disk, so it can only suggest ids that actually resolve, and it needs no `-generate` (the table's
  own GET/PUT do). Suggestions only: the model editor's fields stay free text, because no
  classifier covers every publisher's naming.
- **Reload is in-place.** `Server.ApplyConfig` swaps the config pointer and the handler on the one
  long-lived `Server`; SSE streams, metrics history, saved KV and running processes survive. An
  invalid config touches nothing.
- **Ask a launch command questions via `config.ParseCmd`**, never `strings.Contains` — substring
  tests break on line-wrapped flags and match prefixes of longer flags.
- **Prompt bytes are cache state.** Tool descriptions, system-prompt lines and reasoning-effort
  levels sit in the KV-stable prefix; changing them invalidates every conversation. Anything
  volatile (today's date) belongs in the tool *result*, not the tool *description*.
- **Every tool argument is model text.** URLs get the `fetch_page` SSRF guard, currency codes and
  video ids are validated or rebuilt before reaching a URL or argv, and `calculate` is a closed
  grammar rather than an evaluator.
- **A video render OUTLIVES its request, and that breaks two router assumptions.** sd-server's
  job API answers `POST /sdcpp/v1/vid_gen` in milliseconds and samples for minutes afterwards, so
  (1) the model looks idle the instant the reply lands and gets evicted or TTL'd out from under the
  render, and (2) `GET /sdcpp/v1/jobs/{id}` names no model and is unroutable. `videojobs.go` fixes
  both with a scheduler **lease** held for the life of the job plus a job-id -> model-id registry,
  and a watcher goroutine that polls to completion. **We poll, not the client**: a closed browser
  tab would otherwise pin the model forever, and the watcher's poll doubles as the TTL keepalive
  (only a real request through the process refreshes its `lastUse`). Terminal documents are served
  from the watcher's cache for `videoJobGrace` because the lease is already gone by then.
- **audio.cpp's `--config` is written at SPAWN, not at generate** (`audiocppconfig.go`).
- **Strata's `--config` is written at spawn too** (`strataconfig.go`, composed with audio.cpp's in `materializeSpawnArgs`, the one `SetSpawnArgs` slot). It derives a copy of the user's run config with Strata's own scheduler forced off (QM keeps ONE scheduler) and never edits the original. Design and facts: `internal/autogen/strata.md`. Its command names no weights, so the catalog groups a Strata model's variants on its run config (`catalogFamily`, `family.go`); `modelGguf` stays "" for it, because the delete route removes whatever that names.
  `audiocpp_server` has no `--model` flag, so the model is named only inside a JSON file. The
  generated YAML carries a typed `audiocpp:` block and the spawn hook materializes it under
  `<CacheDir>/audiocpp/`, which keeps one source of truth and leaves no stale generated files
  behind. It shares the process layer's ONE `SetSpawnArgs` slot with the live-VRAM placement
  guard (`WireDynamicOffload`) and runs first, because it only ever appends. The file is
  rewritten per spawn and deliberately not deleted on stop.
- **An audio.cpp voice IS a wav in `--voice-dir`** (`audiocppvoices.go`). audio.cpp serves GET
  `/v1/audio/voices` by scanning that directory live and has no POST route, so quartermaster
  answers the playground's clone POST itself: it writes `<voice-dir>/<name>.wav` plus a
  `<name>|<transcript>` line in `prompt_text`, WITHOUT starting the model (the scan is per
  request). Without this the clone-only packages, Qwen3-TTS Base among them, can be loaded but
  never spoken with. Requests for every other speech engine pass straight through.
  The GET is **answered**, not forwarded: for our models the list is two directories on disk
  (`--voice-dir` wavs and `<model path>/embeddings`), because we generate audio.cpp's config
  and never emit `voice_presets`. That buys two things. Each name gets the `kind` qwentts.cpp
  reports and audio.cpp does not, which the playground reads to tell a base model from a fixed
  speaker pack (unannotated, the first clone flipped a clone-only model into "fixed pack" and
  removed the Clone and delete buttons). And listing voices no longer loads the model, which is
  surfaced as the `voice_list_offline` capability so the playground stops waiting for a running
  model before it refreshes.
- **`/v1/tasks/run` is never exposed; the music routes are its only door** (`musicapi.go`).
  audio.cpp's task body takes FILE PATHS (`request.audio`, and options such as `noise_file`,
  `source_audio`), opened relative to the binary's directory. Proxied raw, that is an arbitrary
  file read on the server. The typed routes take audio INLINE only (base64 or multipart),
  validate it as WAV, write it to `<CacheDir>/audiocpp-tmp/in-<random>.wav` (0600, removed after
  the request, anything older than an hour swept), and pass audio.cpp an absolute path it built
  itself. Options go through a per-family whitelist (`musicFamilyOptions`) that names no path
  option; an unknown key is a 400. YuE2 takes its prompt as the `style` option and reads lyrics
  from the task's `text` when the `lyrics` option is absent, and audio.cpp's `find_option`
  counts an EMPTY option as absent, so the route sends YuE2 **no `text` at all** (an empty
  `lyrics` beside the prompt as text sang the style tags). No lyrics is then an empty [Lyrics]
  section, which is NOT instrumental: YuE2 has no such mode and may still sing. It also 400s a
  `duration`. A written score is the typed `score`
  field, INLINE text only (64 KiB cap, generation only), mapped onto the family's own option by
  `autogen.AudioCppMusicScore`; the option itself (`abc`) is off the whitelist so there is one
  door, and a score with the family's skip mode (`cot=off`) is a 400 rather than silently dropped.
  `abc_file` stays excluded: it is a path. `/v1/music/transcriptions` is the reverse direction
  (SheetSage2, task `midi`): audio in, the ABC artifact out as `{score, format}`, and it sends no
  prompt, seed or text, only staged audio and `max_tokens`. The seed
  is always sent explicitly (a random u32 when the caller gave none) and echoed in `X-Seed`, so
  every result is reproducible. Input passes through
  byte for byte unless the family has a hard rate (HTDemucs: 44.1 kHz, `musicFamilyInputRate`),
  which is the only case `musicwav.go` resamples; ACE-Step resamples its own input, and re-encoding
  it here would make an edit differ from the CLI fed the same file.
- **Word timestamps go through audio.cpp's `/details` route, never its multipart one**
  (`transcribe.go`). The multipart transcription handler reads file/model/language/prompt and
  nothing else, and timestamps are the per-request option `return_timestamps`, so a
  verbose_json request with `timestamp_granularities` is staged like a music input and sent as
  JSON with `options`. Requests without them are forwarded as sent, because the aligner pass
  costs real time and `return_timestamps` is deliberately not a session default. The audio is
  always sent at **16 kHz mono**, and that is correctness, not thrift: audio.cpp rescales
  chunked word spans to the model's 16 kHz but reports the INPUT rate as `sample_rate`, so a
  48 kHz upload would read back every time at a third of its value. The request also pins
  `audio_chunk_mode: fixed`: with `return_timestamps` audio.cpp's `auto` mode chunks by Silero
  VAD, which is a speech detector and dropped most of a song (11 of 113 words). Fixed 15 s
  windows keep it all, but audio.cpp gives each window only 1 s of overlap, so a word on a
  window edge can still go missing (upstream; 30 s windows just move the losses). parakeet-server gets the
  same normalization (a 48 kHz stereo song was a 502 with an empty body there), and its
  verbose_json, which is one segment for the whole file, has its segments rebuilt from words.
- **`stableToolPrefix` keeps the prompt prefix byte-stable when an agent grows `tools` mid-session**
  (`stabletools.go`, hooked in `filters.go`; per-model, default OFF, opt-in). The chat template
  renders `tools` at the top, so a harness that adds a tool at turn N makes llama-server
  reprocess the whole conversation (61k tokens took 78 s with pi). With it on, the filter
  remembers each session's BASE tool set, keeps those tools first and untouched, marks every later
  tool `function.defer_loading=true` and declares it in a synthetic
  `{"role":"system","content":[{"type":"tool_reference","name":...}]}` message inserted at the
  ANCHOR: after the newest message of the request that added the tools, so the model reads its
  tool_search call, the result naming the tools, then their definitions (inserting it before the
  result would split a call from its result, which the model never saw in training). The same
  batch is re-inserted at the same original index on every later request, so each request's
  prefix is the previous one's. **Trade-off, accepted by the owner:** late tools
  appear mid-conversation instead of in the system block, which is not the model's training
  format; hence opt-in.
  - Session identity: `session_id`, then `X-Session-Affinity` (pi sends both). No header, no
    feature. `x-client-request-id` is deliberately ignored (per-request). State is in memory
    (`defaultStableToolStore`, survives reload; 256 sessions, 2 h TTL, oldest evicted), keyed
    `realModel NUL sessionID`; a restart just loses it. The response carries
    `X-Stable-Tool-Prefix: base|rewrite|reset` to check it from outside.
  - Fail-open: a removed or edited base/late tool, a changed message before the last anchor
    (compaction), no usable anchor, client-supplied `defer_loading`, duplicate or non-function
    tools all RESET: the request becomes the new base and goes through untouched (one full
    reprocess, same as without the feature).
  - **Needs a patched template.** `templates/muse-glimmer-stable-tools.jinja` (marker
    `qm:stable-tool-prefix`) is the stock Muse Glimmer template with two changes: tools with
    `defer_loading` are left out of the system block, and `tool_reference` parts render as a
    late schema block via the same `fn_line`. Byte-identical to stock when nothing is deferred
    (checked with Python jinja2). It is embedded in the binary and written at startup, before
    autogen runs, to `<DataDir>/templates/muse-glimmer-stable-tools.jinja`
    (`InstallChatTemplates`, `chattemplates.go`), overwritten whenever it differs from the
    embedded copy so it always matches this binary's rewrite: customize a copy under another
    name. Enable per model in the generate file with `chatTemplateFile: <that path>` and
    `stableToolPrefix: true`; autogen emits the flag only
    when the template file carries the marker (`stableToolPrefixOn`), so a stock template silently
    ignores it. It is deliberately not in the config-editor DTO, so UI saves leave it alone.
  - Why this mechanism (llama.cpp r563, `common/`): an UNLISTED tool cannot be called, because the
    grammar/parser are built from `inputs.tools` (`parsers/parsers.cpp:5-14`,
    `muse-spark.cpp:93-126`, `muse-glimmer.cpp:85-117`; Glimmer's template also trips the Muse
    Spark detection first, `chat.cpp:2168-2177`), so `tools` must stay the FULL list. Extra
    tool fields are dropped on re-serialization except `defer_loading` (`chat.cpp:679-750`).
    Extra message fields reach the template only on the DeepSeek V4.1 path (`chat.cpp:629-662`),
    not Glimmer (`615-626`). `defer_loading` and `tool_reference` content parts are llama.cpp's
    own deferred-tool mechanism (`chat.h:229-233`, `chat.cpp:200-205,446-448`;
    `server-common.cpp:1513`). A message holding media is flattened to a string and drops
    `tool_reference` parts (`chat.cpp:174-198`), so the declaration lives in its own message,
    never on an existing one. The template takes only `messages[0]` as instructions; a later
    system message renders as its own `<|start|>system<|message|>...<|eot|>` block.
  - The filter runs before `promptCanon` and the slot cache, so both see the rewritten body (the
    preamble key in `slotcache_anchor.go` covers system + tools, so late-tool marks change it).
  - Not verified live (no inference was run): llama-server's own jinja runtime rendering the
    patched template, and typed-content caps detection for it.
- **The config editor is `-generate`-only** — every handler 501s when `s.autogen == nil`.

## Connections

Depends on:

- `internal/router` — local (`NewGroup`/`NewMatrix`) and peer routers; the scheduler/state owner
  this package dispatches into.
- `internal/config` — `Config`, model/capability/filter config, `RealModelName`,
  `SanitizeCommand`, `ListenerModelSets`.
- `internal/shared` — `FetchContext`/`SetContext`/`ReadContext`, error/response helpers, event
  payload types (`LiveTokensEvent`, `InFlightRequestsEvent`, `ProcessStateChangeEvent`, …).
- `internal/event` — the pub/sub bus behind the SSE stream and the inflight/metrics/live-token
  emitters.
- `internal/chain` — middleware composition.
- `internal/logmon` — proxy/upstream/mux log monitors backing `/logs`.
- `internal/perf` — system/GPU stats for `/api/performance` and `/metrics`.
- `internal/autogen` — sidecar override/settings I/O, gguf metadata, load-plan estimation.
- `internal/hub` — Hugging Face search + resumable downloads behind `/api/hub/*`.
- `internal/backends` — managed backend installs behind `/api/backends/*`.
- `internal/tools` — the web-search provider chain and YouTube executors, shared by the turn loop
  (via the aliases in `toolsbridge.go`) and the `/v1/tools/*` API (`toolsapi.go`).
- `internal/cache`, `internal/ring` — the capture cache and the metrics ring buffer.

Called by: `cmd/quartermaster/quartermaster.go` (the entry point) constructs the `Server` via `New`, wires `NewLoggers` and
`SetAutogenAdmin`, and drives each listen address through `ServeListener`.
