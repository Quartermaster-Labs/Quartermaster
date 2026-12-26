# internal/server — HTTP core

The mux, the middleware chains, model dispatch, the catalog, and the cross-cutting fork additions
(auth scope, admin gating, per-listener catalogs, synthetic variants, VRAM protection). Routes are
listed in [`routes.md`](routes.md).

## Key files

| File | Role |
|---|---|
| `server.go` | `Server` struct, `New`, the route table (`routes`), local/peer dispatch (`localPeerHandler`), version-prefix stripping, preload kickoff, graceful shutdown. |
| `api.go` | `/v1/models` listing + capability rendering, `/running`, `/unload`, `/metrics` (Prometheus), `/upstream/...` passthrough, model-in-path resolution, preload machinery. |
| `apigroup.go` | UI-facing `/api/*` JSON endpoints: the SSE event stream, unload, metrics/performance/version/capture, and the `modelStatus` payload (fork: tags each model with `family`, `group`, `listeners`, plus the Models-table columns `quant`/`sizeGB`/`estVramGB`/`estRamGB`). |
| `modelmeta.go` | Model file facts for the Models table. `quantFromPath` reads the **first** quant-shaped `-`-part of the gguf name (what follows is a build tag (`-MTP`, `-00001-of-000NN`), and autogen only strips the quant when it ends the filename, so an id can carry it twice; a preceding `UD`/`i1` recipe marker is folded in, `UD-Q4_K_XL`). `modelKeys` adds the table's grouping axes from the gguf HEADER (`autogen.IdentityOf`) with the id rules as fallback — see the gotcha below. `fileSizeGB` is shard-set aware via the `-00001-of-000NN` glob. All feed `modelStatus`, which re-renders on every SSE tick, so sizes AND identities are cached in a `sync.Map` — one stat per path per process. |
| `auth.go` | Auth, request-context and CORS middleware; `Access-Control-Request-Headers` sanitization. |
| `crosssite.go` | Fork: refuses requests other websites make through a local browser (`createSiteGuardMiddleware`, `openToSites`) and admin access under a public host name (`trustedAdminHost`, `ParseAdminHosts`). |
| `admin.go` | Fork: the remote-address gate for the unauthenticated admin surface (`adminChain`). `SetAdminAccess(localOnly, allow)` + `ParseAdminAllow`. |
| `apikeyscope.go` | Fork: per-key model scoping — `buildKeyScopes` (`cfg.APIKeyModels` → key ⇒ allowed-model set, dropping empty lists as unrestricted), `withKeyScope`, `apiKeyModelSet` (`ok=false` = unrestricted). Read by the auth middleware, `handleListModels` and `localPeerHandler`. |
| `listener.go` | Fork: per-listener catalog scoping. `ServeListener` stores a listen address's allowed model set in request context; `listenerModelSet` reads it back. |
| `filters.go` | Request-body filter middleware (model-name rewrite, strip/set params) for JSON and multipart form requests. `resolveFilters` also hands back the model's `capabilities.reasoningEffort` ladder, and the JSON path runs `applyReasoningEffort` **after** `applyFilters` so a `setParams`/`stripParams` rule still has the last word. |
| `imageseed.go` | Fork: sd-server's `/v1/images/generations` ignores a top-level `seed` (OpenAI's schema has none) and samples every request at the launch `-s` (default 42), so one prompt always gave one image. `applyImageSeed` moves the seed into the `<sd_cpp_extra_args>{...}</sd_cpp_extra_args>` prompt block sd-server does read, defaulting to `-1` (random) when none was sent; a seed already in the block wins. Runs last in the JSON filter path, and only for local models whose exe is `sd-server` (a peer may be real OpenAI, where the block would just be prompt text). |
| `imagealpha.go` | Fork: transparent-background mode is prompt WORDING, not a flag (Qwen-Image 2.1's RGBA VAE only fires on the model card's verbatim caption). One table, two consumers: published on the catalog as `apiModel.alphaPrompt` (the playground expands client-side so the stored turn holds the real prompt), and expanded server-side for API callers that send `"transparent": true` on `/sdapi/v1/{txt2img,img2img}`. Gated on sd-server like the seed rewrite, because the qwen-image-2.1 PE rewrite models share the id prefix. `true` on a model with no such mode is a 400, not a silently opaque PNG; already-wrapped prompts are not wrapped twice. |
| `reasoning_effort.go` | Fork: translates OpenAI's `reasoning_effort` into the `chat_template_kwargs.reasoning_effort` the jinja actually reads — see below. |
| `family.go` | `modelFamily` — derives a stable grouping key (the gguf `-m`/`--model` path, via `config.ParseCmd`) so the UI groups variants of one model. |
| `variant.go` | Fork: **synthetic per-request model variants** — see below. |
| `inflight.go` | Atomic in-flight request counter + middleware emitting `InFlightRequestsEvent`. |
| `log.go` | Logger construction (`NewLoggers`), `/logs` + `/logs/stream` handlers, access-log middleware, `statusRecorder` (status/size capture + Flush/Hijack passthrough). |
| `metrics.go` | `metricsMonitor` (token-usage parsing, bounded ring buffer, capture storage) and `responseBodyCopier` (tees the upstream response for metrics while streaming to the client). |
| `metrics_middleware.go` | Middleware that resolves the model, buffers request body/headers for capture, restricts `Accept-Encoding`, tees the response, and records metrics after dispatch. |
| `usagedetails.go` | Fork: fills the standard OpenAI usage detail fields llama-server only reports in its own `timings` (`prompt_tokens_details.cached_tokens`) or not at all (`completion_tokens_details.reasoning_tokens`, estimated — see below). |
| `captures.go` | Request/response capture storage: per-route field masks, zstd+CBOR (de)compression, header redaction. |
| `livemetrics.go` | Fork: `liveTokenCounter` — scans streaming SSE chunks and emits throttled `LiveTokensEvent`s for a live tokens/sec readout, plus llama-server's per-batch `prompt_progress` (emitted unthrottled) for a live prefill rate. `applyReturnProgress` (called from `filters.go` for streaming `/v1/chat/completions` to a llama-server model only) asks for those frames; each is an ordinary role-only chunk plus one extra field, and an explicit `return_progress` is left alone. Every metered request also gets a start event (`emitLiveStart`, from `metrics_middleware.go`) and a final one with `Done` set (`responseBodyCopier.finishLive`, deferred so a client abort's `ErrAbortHandler` panic still frees the lane), all under one `RequestID` (`nextLiveRequestID`): the dashboard draws one fire per parallel request from them. |
| `backendmetrics.go` | Fork: `backendMetricsMonitor` — polls each running llama-server's `/metrics`+`/slots` on a 2s ticker for KV-fill / slot-saturation / throughput gauges, **skipped while busy** (both share llama-server's inference task queue; `RequestsProcessing` comes from quartermaster's own in-flight counter instead). `/props` (n_ctx, total_slots) is read on every idle tick: it describes the current load, and a model keeps its port across a reload, so caching it per base URL showed the previous load's window (`5k` while `/props` said `118784`). Caches per-model, emits `BackendMetricsEvent` over SSE; `GET /api/backend-metrics` snapshot. |
| `promptcanon.go` | Fork: **always-on** prompt-canonicalization middleware — see below. |
| `ui.go` | Embedded SPA serving from `ui_dist` (`//go:embed`), single-copy gzip assets (unpacked for clients without gzip), SPA index.html fallback, favicon. |
| `flagcheck.go` | Fork: boot check for the launch-arguments redesign (see `ui-svelte/launch-args.md`). `launchFlagWarnings` walks every llama-server command in the running config, probes the binary's `--help` (`autogen.BackendFlags`, memoised) and reports flags that make the spawn fail: one the emitter writes that this build no longer lists, or one neither the table nor the binary knows. Non-llama commands (sd-server, tts-server, ...) are skipped, a failed probe stays silent, and the lines are logged as WARN so the dashboard log shows them. |
| `upscale.go` | Fork: `POST /v1/images/upscale` — standalone ESRGAN upscale. **Exec-per-request, NOT a loaded/swapped model**: shells out to `realesrgan-ncnn-vulkan` (`kind:upscale` registry entry) per call, mutex-serialized, tile-capped VRAM. `{image,model?,scale?}` → `{image,model,scale}`; model files (`<name>.param`/`.bin`) discovered in `<exeDir>/models`. `hidewindow_{windows,other}.go` = `hideConsole(cmd)` so no console window pops. |
| `toolsapi.go` | Fork: `POST /v1/tools/search`, `/v1/tools/youtube/transcript`, `/v1/tools/youtube/search`, `/v1/tools/youtube/comments` — tool **execution** for external AI projects (executors in `internal/tools`). On `discoveryChain` = same API-key credential as the inference routes; responses are the model-ready shapes the turn loop feeds a model; errors OpenAI-shaped (`400` bad args / `ErrNoProviders`, `502` upstream, `503` `ErrDlpMissing`). Stateless per call — provider config rides in the body, never persisted. |
| `toolsbridge.go` | Fork: thin aliases re-exporting the `internal/tools` executors under the names `turns.go` already uses, plus the per-turn tool budgets (`maxYouTube`, `ytTurnTokens`, `ytMinTranscript`, `maxYtBrowse`, `maxYtComments`) — turn-layer policy, deliberately not in `internal/tools`. |
| `loras.go` | Fork: `filterLorasResponse` — buffers the `/sdapi/v1/loras` response and drops non-LoRA rows. sd-server lists every weight file under `--lora-model-dir`, which autogen points at the model gguf's own folder (zero-config drop-in), so checkpoints and encoders showed up in the picker as guaranteed failures. Filtered **by file identity, not guesswork**: any row resolving to a path some model launches with (`-m`, `--diffusion-model`, `--vae`, `--clip_l`, …) is removed, since a real LoRA is never a launch argument. `bufferedResponse` is for this one-shot JSON only — never reuse it on a streaming route. |
| `appwindow.go` | Fork: `GET /api/app/show` — raises the native desktop window (`-app`); `showAppWindow` hook + `SetShowAppHook`. Loopback-checked against `r.RemoteAddr` ONLY (never the forwarded-for headers) and 404 when there is no window, so a LAN/tailnet host can neither pop a window nor learn one exists. The `{"app":"quartermaster"}` marker in the body is what a second launch verifies before deciding the port is ours and exiting — see `cmd/quartermaster/singleinstance.go`. Also `POST /api/app/quit` — graceful shutdown for the installer, gated on loopback + POST + an `X-Quartermaster-Quit` header (the header forces a CORS preflight, so no page can reach it cross-origin); replies with the pid, runs `shutdownHook` in a goroutine so the reply is written first. Client: `cmd/quartermaster/quit.go` (`-quit`). |
| `update.go` | Fork: `POST /api/update` — downloads + launches the release installer then shuts down gracefully (Windows release builds only); `updater` field + `SetShutdownHook`, status surfaced in `handleAPIVersion`. |
| `autostart{,_windows,_other}.go` | Fork: `GET`/`PUT /api/autostart` over the per-user Windows Run key (`HKCU\…\CurrentVersion\Run`); works without `-generate`. Every install writes the SAME value name `Quartermaster`, so at most one can autostart: a `PUT` whose stored entry points at a *different* exe returns **409 + the status** instead of clobbering it (the dashboard offers Take over → re-`PUT` with `takeover:true`). The written command is this process's own argv, relative paths absolutised, `-tray` forced on. Non-Windows: `supported:false`. |

## Important types & functions

- `Server` (`server.go`) — owns mux/handler, local `router.LocalRouter` + peer `router.Router`,
  `metricsMonitor`, `inflightCounter`, `perf.Monitor`, `listenerModels`, optional `autogen` admin.
- `New(...)` — constructs routers (group or matrix per `cfg.Routing.Router.Use`) + peer, builds
  routes, fires preload.
- `localPeerHandler` — resolves the model once via `shared.FetchContext`, enforces per-listener
  scoping, routes local or peer.
- `routes` — assembles the middleware chains and registers every route; wraps the mux with
  request-log + CORS.
- `Shutdown` / `CloseStreams` — idempotent parallel router teardown; `CloseStreams` cancels SSE so
  the HTTP drain doesn't block.
- `handleListModels` / `renderCapabilities` (`api.go`) — `/v1/models` with capability rendering +
  per-listener filtering.
- `modelStatus` / `groupIndex` / `handleAPIEvents` (`apigroup.go`) — the per-model UI payload + the
  SSE multiplexer (modelStatus, logData, metrics, inflight, liveTokens, backendMetrics).
- Middleware constructors: `CreateAuthMiddleware`, `CreateRequestContextMiddleware`,
  `CreateCORSMiddleware` (`auth.go`), `CreateFilterMiddleware`/`CreateFormFilterMiddleware`
  (`filters.go`), `CreateInflightMiddleware` (`inflight.go`), `CreateMetricsMiddleware`
  (`metrics_middleware.go`), `CreateRequestLogMiddleware` (`log.go`).
- `ServeListener` (`listener.go`) — the per-listener entry point for multi-listener startup.

## Auth, admin and scoping (fork)

**Requests from paired machines** (`machines.go`) enter through `ServeLinked` on the link port, never
through a listener. It marks the context, and `adminRefusal` and the API-key check go by that mark
FIRST: `full` access passes both, `models` reaches `inferencePath` only, and neither the address nor
`-admin-open` can widen it. It also replaces `RemoteAddr` with a constant (`linkedAddr`), so every
loopback-only route (quit, native dialogs, open a file, a search engine on this network) refuses them,
whatever forwards the port. Never put the machine's name there: it picks its own, and one called
`127.0.0.1` would pass for this computer. A linked request is never forwarded
again (`forwardTo`). Outgoing, `forwardTo` drops cookies, keys and browser marks, and answers carry
`Content-Security-Policy: sandbox`, since another machine's page would otherwise run with this
origin's rights. That header does nothing for DATA the page fetches and shows (a chat, a log): there the
markdown sanitizer and the page's own policy are the guard, see below. `/m/{machine}` without API keys
answers whoever may open the dashboard, normally this computer only: the other machine let in this
one, not its neighbours. A new model route with no `/v1/` prefix must be in the route lists that
feed `siteExact`, or `/m/` will not carry it.

**Auto** (`autoroute.go`, opt-in) is a chooser in front of `forwardTo`, not a second scheduler: it asks
each machine what the request would meet there (`scheduler.Outlook`), forwards, and every machine still
decides for itself. A wrong guess costs a wait. What is easy to break:
- `autoRouter.take` chooses AND counts under one lock. Two requests at once would otherwise both see the
  last free slot.
- `triedWriter` holds a refusal back so the next machine can be tried, which only works while nothing has
  gone out. The router's "loading" comments go out first, hence `X-QM-No-Loading-State` on Auto's requests.
- Conversations are kept by `sessionAnchor`, the slot cache's own key. Another key would move chats whose
  cache is warm.
- `autoPaths` takes routes that name a model and are finished when answered. A new route that leaves
  something behind on the machine (a job, a stored voice) must stay out.

**Borrowing** (`borrow.go`) is why a computer without models can still serve `/v1`: a request for a model
that is not here goes to the one machine chosen for that. It must stay a last resort. `borrowMiddleware` asks
`Handles` first, so a model that is here never leaves, and it sits before the filters, metrics and slot cache,
which are about models of this machine. `lender` holds the conditions: one hop only, and whoever may not use
`/m/` (`machineDoor`) gets the plain 404 rather than a way around it. A route that answers from local state
without naming a model (the video job routes, the catalog) has to ask `lender` itself.

**Models of other machines in the playground** are called `@<machine id>/<model>` (`@auto/<model>`). The name
is kept in chats and preferences, so it holds the id, never the slug, which a rename changes. It becomes an
address only where a request is made: `selfTarget` for loopback calls here, `target` in
`ui-svelte/src/lib/farModels.ts` for the browser's own. A new loopback call that takes a model from the
playground must go through `selfTarget`, or it 404s on this machine.

- **Page script policy.** `handleUI` sends `script-src 'self'` plus the hash of index.html's one inline
  script (`uiPolicy`, computed from the embedded file). The page shows text written by models, web
  pages and other machines, on an origin that can change launch commands. A second inline script is
  picked up by itself; an inline `on...=` handler, a `javascript:` link or a CDN script will not run.
- **Auth scope.** API keys gate the **external inference API only** — model-dispatch routes
  (`modelChain`) plus discovery (`/v1/models`, `discoveryChain`). Dashboard / admin / ops / SSE /
  `/ui/` (`apiChain`) are **open**, so enabling keys never locks the operator out of their own UI.
  `CreateAuthMiddleware` is a pass-through with no configured keys; keys are accepted via
  `Authorization: Bearer`, `Authorization: Basic` (password field), or `x-api-key`. A key may be
  **model-scoped** via `cfg.APIKeyModels`: the middleware attaches the allowed set to the request
  context (`apikeyscope.go`), and `handleListModels` + `localPeerHandler` intersect it with the
  listener scope. Empty/absent scope = full access. Keys + scopes are emitted into the generated
  config by autogen and managed via `/api/apikeys`.
- **The admin surface is gated by REMOTE address, not by listener.** API keys never cover
  `apiChain`, so publishing the API to the LAN/tailnet (`-listen 0.0.0.0:1250`) would otherwise
  expose the dashboard, `/upstream/*`, captures, unload and the config editor to every host that can
  reach the port — and since API + dashboard share one port, the split can't be per-listener.
  `adminChain` (`s.requireAdmin`, `admin.go`) 403s any admin route whose `r.RemoteAddr` isn't
  loopback or inside an `-admin-allow` CIDR (e.g. `100.64.0.0/10` for a tailnet). It is on for every
  bind address (a loopback API shares this mux with a playground that may not be on loopback);
  `-admin-open` restores the wide-open behaviour. Ungated: `/v1/*` (the keys' job), `/health`, `/api/version`, `/metrics`,
  `/favicon.ico`, and every playground route (own port + login; `isPlaygroundRequest` exempt).
  **Adding a new `/api/*` ops or editor route means wiring it to `adminChain`, not `apiChain`.**
- **Loopback is not proof of the operator: a browser there runs other people's pages.** `crosssite.go`
  wraps the whole mux and 403s any request marked `Sec-Fetch-Site: cross-site` or `same-site` (or,
  without that header, carrying a foreign `Origin`), except on the paths `openToSites` names (the
  inference API, the UI bundle, health). CORS preflight answers on those same paths only. Address trust
  also needs a `Host` a website cannot own (`trustedAdminHost`; `-admin-host` adds names), against DNS
  rebinding. Tests must set `r.Host`: httptest defaults to `example.com`, which is refused.
- **Per-model ports** (`listenPort`, `cmd/quartermaster/modelports.go`) are opened and closed on every
  reload, unlike the main addresses. A dropped port is closed BEFORE the new config goes live: an
  address the config does not name is unrestricted, so a socket outliving its entry would serve every
  model. `modelports.go` here refuses a port on save that is ours, a model process's, or in use.
- **Per-listener catalog filtering** lives in the request context, not the handler. `ServeListener`
  injects the address's allowed model set; `handleListModels` and `localPeerHandler` read it via
  `listenerModelSet`. `ok=false` = unrestricted (legacy single `--listen`). Peer models are omitted
  from restricted listeners. All listeners share one `Server` — one router/scheduler — which is the
  invariant making cross-listener VRAM accounting and eviction correct.

## Dispatch and config gotchas

- **The Models table groups on what the GGUF says it is, not on its name.** `modelKeys`
  (`modelmeta.go`) stamps `modelKey` (one model = one row, a pill per quant) and `familyKey`
  (finetunes of one base) into every `/api/events` model, reading `autogen.IdentityOf` - the
  header's `general.basename`/`size_label`/`finetune` - and falling back to `autogen.ModelBaseKey`/
  `FamilyKey` for the ~1/3 of files that carry no identity KVs. **The UI must not re-derive
  either from the id**; guessing where a name ends and a quant begins is what put one model on
  five rows (`Qwen3.8-27B-mix-q-k-mtp`). The two key spaces are deliberately un-namespaced: a
  header key and an id key that spell the same string ARE the same model.
- **`quant` and `quantLabel` are not interchangeable, and only `quant` may merge.** `quant` stays
  the token in the FILENAME, because the table also fuses two folders' copies of a model on it and
  that fusion must rest on a name both files agreed on. `quantLabel` is the tensor-derived truth
  (`Metadata.QuantLabel`), sent only when the filename named nothing, and is display-only - two
  unrelated hand-built quants can both compute `Q3_K mix` without being one download.

- **Metrics teeing.** `CreateMetricsMiddleware` resolves the model up front (priming
  `shared.FetchContext`'s fast path), restricts `Accept-Encoding` to gzip/deflate so the buffered
  body stays parseable, and wraps the writer in `responseBodyCopier`. Both `responseBodyCopier` and
  `statusRecorder` forward `Flush`/`Hijack` so SSE and websocket upgrades keep working. Captures are
  off unless `CaptureBuffer > 0`.
- **Usage-detail enrichment only ever adds.** `CreateUsageDetailsMiddleware` sits inside the
  metrics tee and rewrites the outgoing usage object: `cached_tokens` from `timings.cache_n` (real)
  and `reasoning_tokens` from the output-token count split by reasoning-vs-content text length
  (an estimate, always written with a `reasoning_tokens_estimated: true` sibling — never emit one
  without the other). A field the upstream already reported is left alone. Everything else degrades
  to a byte-identical passthrough: non-200, compressed, non-JSON/SSE, unparseable. Single-shot JSON
  is withheld until the handler returns so `Content-Length` can be corrected; SSE is rewritten
  frame by frame (the usage chunk is last, so the text split is complete by then).
- **`X-QM-*` response headers** (`router/base.go`): `X-QM-Model`, `X-QM-Model-Loaded` (did this
  request pay for a load), `X-QM-Wait-Ms` (queue + load before dispatch). Set before the upstream
  writes its header; invisible to OpenAI clients. Cross-origin browsers cannot read them without an
  `Access-Control-Expose-Headers`, which is deliberately not set.
- **Reload is in-place (`Server.ApplyConfig`).** The ONE long-lived `Server` (SSE streams, metrics
  history, slotCache saved KV, goroutines, running processes) survives a config change — only the
  config pointer and the cfg-derived handler swap. `s.cfg`/`s.listenerModels` are `atomic.Pointer`s
  (read via `s.config()`); `s.handler` is `atomic.Pointer[http.Handler]`. `ApplyConfig(newCfg)`
  validates and applies to the shared router first (`s.local.ApplyConfig` — add/remove/retune in
  place, no eviction; new launch args apply on the model's NEXT load), then swaps `s.cfg`, refreshes
  `s.listenerModels`, and calls `s.routes()` to rebuild and atomically swap the handler without
  dropping in-flight requests or SSE. **Invalid config = nothing touched.** `main.reload` just calls
  `activeSrv.ApplyConfig`, and every save path (cogwheel, SIGHUP, `-watch-config`, `-watch-models`)
  flows through it, then emits one `ConfigFileChangedEvent`. NOT live-swapped: bound listen sockets
  (main warns via `listenerAddrsChanged`; per-listener *scoping* does refresh) and peer targets —
  both need a restart.
- `failure` = `LastFailure`: why the last load failed or the backend quit (`loadFailures.ts` draws the
  banner). `hideFailures` strips it for non-admin callers: the text names files on this machine.
- **`RunningCmd` in `modelStatus`** = the actual argv the process spawned with
  (`s.local.LaunchedCmd(id)`), set only while running. It differs from the config command after a
  live settings edit or a spawn-time offload rewrite, so the UI staging card shows what is REALLY
  loaded.
- **Ask a command questions via `config.ParseCmd`, not `strings.Contains`.** Every consumer needing
  a fact out of a rendered launch command (`modelFamily`, `slotParticipates`/`slotRecurrent` in
  `server.go`, `cmdArgv` in `configapi_estimate.go`, `portFromCmd` in `configapi_adhoc.go`, the
  image/audio/MTP sniffs in `configapi.go`, `loras.go`) goes through the shared memoized `CmdInfo`.
  Substring tests break on line-wrapped flags and match prefixes of longer flags.
- **Family / group tagging.** `modelFamily` keys models by gguf path so the UI collapses
  ctx/game/judge variants; `modelStatus` also tags each model with its swap group and exposing
  listeners. It is a thin memoized wrapper over `config.ParseCmd(cmd).ModelPath` (it runs per SSE
  status build and per slot-cache request).
  The header-derived `modelKey` from `modelKeys` is the Models table's row axis, and
  `engineScopedKey` (`modelmeta.go`) narrows it by ENGINE: audio.cpp's gguf of a model and
  another engine's conversion of the same weights report the SAME header identity, and fusing
  them onto one row left the audio.cpp packaging with no reachable config editor, since a row
  has one editor and its backend picker is partitioned by weight format. `familyKey` stays
  shared so the two rows still sit under one family heading.
- **Embedded UI.** `ui_dist` is `//go:embed`-ed; the Makefile `ui` target copies the Svelte build
  in, and a placeholder keeps the embed valid before any build. Each asset is embedded **once**, as
  `<name>.gz` if it compresses and as `<name>` if not, because every copy is binary size. So a
  missing plain file is normal: `serveCompressedFile` tries the `.gz` first and unpacks it when the
  client does not accept gzip. No brotli: browsers offer it only over https/localhost, and the
  standard library cannot unpack it. Extensionless misses fall back to `index.html` for SPA routing.
  `uiMimeTypes`/`setUIContentType` **pin the Content-Type of every extension the build emits**
  instead of letting `http.ServeContent` fall through to `mime.TypeByExtension`, which on Windows is
  driven by the registry: there is no `.mjs` row, so the pdf.js worker was served as `text/plain`
  and the browser refused to start it. `.js` is registry-provided too, so the same failure was one
  machine away for the whole bundle.
- **Access-log skips.** `/wol-health`, `/api/performance`, `/metrics` are excluded (poll traffic).
  The path is captured *before* `next` runs, because `/upstream` rewrites the URL in place.
- **Versionless routes.** `/v/...` is rewritten to `/...` by `stripVersionPrefix` before forwarding
  (issue #728).

## Synthetic per-request variants (fork — `variant.go`)

`X-QM-Backend: <id>` and `?ctx=<N>`/`X-QM-Ctx` do NOT parameterize the running process — they
**mint a new model id** (`realID@<backend>`, `realID@ctx<N>`).

`ensureCtxVariant(realID, ctx)` mints on first use: a base-model copy whose cmd is re-rendered by
`renderAdhocCmd` for the requested context (`-ngl`/`--n-cpu-moe`/KV types **re-derived, not
inherited**). `requestedCtx` reads the size off the `?ctx=` suffix or `X-QM-Ctx`.
`ensureBackendVariant` does the `X-QM-Backend` exe swap; both share the COW `addVariantToConfig`.

- The variant is `Unlisted`, reuses the base's allocated `${PORT}`, and joins **every group the base
  is in** — that shared exclusive group is what makes port reuse and VRAM accounting correct, since
  base and variant can never be resident together.
- Minting is a read-modify-`ApplyConfig` cycle over the whole config, serialized on
  `Server.variantMu`. **Never mutate the live config's maps or a group's `Members` slice in place.**
- A ctx variant's `EstVramGB` is **re-sized from its own rendered cmd** (`estVramForCmd` →
  `EstimatePlan`), not inherited: a smaller ctx is a smaller KV reserve, and that field is what the
  router admits against under a VRAM budget. A backend variant does inherit it, since only argv[0]
  changes.
- Ctx variants are capped per base (`maxCtxVariants`) so a client sweeping `?ctx=` can't grow the
  config unbounded; they last until the next file reload.
- **The `?ctx=` suffix resolves to the REAL model id.** `config.RealModelName` strips it
  (`config.SplitCtxRequest`), so listener scoping, key scoping, filters and metrics labels see the
  base model. `localPeerHandler` reads the requested ctx **after** both scope checks — moving it
  earlier would let a client reach an unscoped model by appending a suffix. Malformed or
  out-of-range values are not clamped; they fail to resolve.

## OOM / VRAM protection (fork)

Five pieces, the first four surfaced through `/api/performance`:

- **Foreign VRAM** — `foreignGPU`/`foreignVram`/`isInferenceProc` (`apigroup.go`) tally GPU memory
  held by `llama-server`/`sd-server` processes this instance did NOT spawn
  (`perf.QueryComputeApps` minus `router.RunningPIDs()`), returned as `"foreign"` so the sizer knows
  about VRAM it can't reclaim.
- **Idle floor** — `trackSystemVram` (`server.go`) keeps the minimum idle used-VRAM on the largest
  GPU while no model runs (`"system_mb"`), the baseline the budget must reserve. Stray inference
  servers (the foreign tally above) are subtracted from each idle reading: an outside llama-server
  holding 21 GB once pushed the floor to 22.4 GB and the editor's over-card warning told a fitting
  model it was 19 GB over.
- **Dynamic offload guard** — `WireDynamicOffload`/`freeVramGB` (`server.go`), the spawn-time argv
  rewriter wired into `autogen.LiveOffloadArgs`: it re-derives GPU/CPU layer placement from live
  free VRAM and **refuses** a spawn that can't fit (see `internal/autogen/liveoffload.md`).
  `offloadWithReclaim` decides when a reading is trustworthy: a probe taken while the driver is
  still releasing an evicted process's VRAM reads low, and **a low reading that *fits* is the
  dangerous case** — no error, just a layer or two more on CPU, so the same config lands `-ngl 65`
  cold and `-ngl 64` after a swap. It therefore keeps probing until either the baked plan fits
  untouched or free VRAM stops climbing (`vramReclaimEpsilonGB`, reclaim finished). Costs one extra
  probe (~0.7 s) on a genuinely tight load.
  **Unchanged args are not proof of fit.** A pinned placement (`placementPinned`) launches as
  written whatever the reading, so the guard also reports `over` (estimate > the reading it placed
  against) and that keeps the probe loop running too. Without it a pinned Qwen4-35B-A3B spawned at
  free=16.9 GB while an evicted Strata was still releasing; ~0.4 GB lost the race and was demoted to
  system memory, and it was the prefill compute buffer: 496 t/s prefill vs 3985 clean. The demotion
  tracker's 512 MB floor called that load "resident as planned", so a small demotion can still be a
  ruinous one.

- **Post-load watchdog** — `vramGuard` (`vramguard.go`) sheds IDLE residents when foreign VRAM
  grows into their footprint. It publishes **two** ceilings, and the difference is load-bearing:
  `ceilingGB` (admission, fed to the router as `LiveVramFn`) charges the foreign excess *and*
  `oomGuardReserveGB`; `shedCeilingGB` (the watchdog) charges the excess **only**. Charging the
  reserve on both sides made the halves disagree about one model — a 21.8 GB resident under a
  22.8 GB budget went over the shed ceiling the moment a browser tab took 0.2 GB, and the spawn
  guard (which sizes against live *free* VRAM) reloaded it unchanged on the next request: an
  endless unload/reload cycle that reads like a too-short `ttl`. The resident side is **measured**,
  not estimated: `chargeGB` bills a ready model the VRAM its pid actually holds (the same
  per-process reading that splits off the foreign share, keyed by `RunningPIDs()`'s model→pid map),
  a starting model the larger of that and `estVramGB` (it is still allocating), and falls back to
  `estVramGB` only with no reading. Charging the estimate against a live ceiling shed a model
  planned at 22.2 GB but holding 20.1 GB while 2.3 GB of the card sat free. Two further brakes:
  shedding needs the overshoot to clear `vramGuardShedSlackGB`, and after a shed the guard sits out
  `cooldown()` (2× grace, ≥1 min) before shedding again.
  The foreign baseline (`foreignFloorMB`) is the low-water mark of foreign usage, and it may only
  drop on a **sustained** reading: the max of `floorSettleSamples` consecutive samples taken with no
  model starting or stopping (`trackFloor`). Foreign is the adapter total (sampled earlier by the
  perf monitor) minus our per-process usage (queried now), so mid-load it reads low by whatever the
  loading model allocated in between. Taking the raw minimum, and re-seeding it on every trust loss
  (every spawn, since the new pid isn't visible yet), let one such reading set a 0.4 GB baseline
  under a 2.2 GB desktop on 2026-12-06: the shed ceiling fell from 21.0 to 19.2 GB and an idle
  20.9 GB model was unloaded. A trust loss now marks the floor for replacement by the next settled
  run instead of re-seeding from whatever the next sample says.

- **Demotion check** (`vramdemotion.go`). A load can pass the spawn guard and still not land in
  VRAM: on Windows, an allocation past what WDDM keeps resident does not fail, it is placed in system
  memory and stays there, so the model answers but decodes several times slower at long context
  (2026-11-19: 4.75 t/s at 64k instead of ~55, 1.8 GB of llama-server in system RAM while the
  adapter read 3 GB free). **No pre-load number predicts it**: free VRAM read 20.6 GB against a
  19.5 GB estimate, and DXGI's per-process `Budget` is a near-fixed ~91% slice of the card that does
  not net out other processes (measured 22.3 GB with 19.8 GB already held). So the spawn hook
  records the estimate it placed against (`autogen.LiveOffloadPlan`), and 2 s after the process's
  FIRST GENERATING REQUEST (first streamed token or first completed request, whichever comes first)
  its own PDH counters (`perf.ProcessGpuMemory`) are compared with it. Not at `ready`: with
  `--no-warmup` the graph has not run yet and ~0.75 GB of the 27B is uncommitted (19032 MB at
  ready+3 s, 19789 MB after a 16-token reply), which read as a false 0.8 GB demotion. Demoted =
  `min(estimate - dedicated, shared - estRam - pinned)`: the shortfall alone over-reports when the
  estimate is high (mmproj priced at max image size), shared alone over-reports the host memory
  llama.cpp pins on every placement (`autogen.PinnedHostGB`: token_embd, the host-side attention
  masks at the per-slot ctx x ub, a ~128 MB remainder; 1 to 2 GB, computed per load from the gguf and the argv,
  not a per-machine constant), and a PARTIAL placement's CPU layers are pinned host buffers too, so
  the plan's own `EstRamGB` is netted out of shared. The formula runs high on some models (Qwen4-35B-A3B
  pins ~368 MB at every window, against 1.2 to 2.5 GB charged), which hid a 0.5 GB spill that cost 7x
  prefill (2026-12-06, 2 x 64k). So a WHOLE-GPU load uses a learned baseline once the model has one
  (`autogen/pinnedbaseline.go`, `pinned-baseline.json` beside the generate file, keyed to the server
  binary and model file): the minimum shared MB of unflagged loads, indexed by the formula's figure,
  which is monotone in ctx and ub, so a load at or below an observed figure is excused no more than
  that reading and one above it at most the reading plus the formula's growth. With a learned
  baseline the floor is 256 MB instead of 512. A flagged load is never recorded. Before the pinned share was netted out, five of
  six flags between 2026-11-23 and 11-28 were healthy whole-model loads. Without that every partial load read as demoted and
  the check fed itself (2026-11-20: shared was exactly the baseline plus the 9/15/13 CPU layers; the
  hold-back climbed 2.0 -> 3.8 -> 5.7 GB and a reload with 20.9 GB free placed 15 GB). ≥512 MB is logged as a warning, shown on the model's card as `demotedMB` with a
  Reload button, and held back from free VRAM on that model's next placement, cumulatively. The
  penalty retires itself once the raw free reading rises by its size (whatever pinned the hidden
  VRAM left), and a restart forgets it. A FIXED plan (`autogen.PlacedEstimate.Fixed`: a pinned
  placement with a chosen window, launched as written even over budget) earns no penalty: the guard
  could not act on one, a reload spills the same way, so the warning and the card
  (`demotedFixed`, no Reload button) name the knobs instead (2026-12-06, Qwen4 pinned 2 x 128k). Windows only; `ProcessGpuMemory` is `ok=false` elsewhere.
  The same reading also feeds the estimate back (`recordVramCredit`): when the entry carries a
  `calibrationKey`, `autogen.UpdateVramCredit` files `uncredited estimate` vs dedicated MB (the
  spawn hook attached key, credit and headroom with `demotionTracker.calibrate`), and a changed
  credit triggers a background `regenReload`. A demoted load wipes the credit. Design:
  `internal/autogen/sizing.md`, "Measured VRAM credit".

## Reasoning effort: advertised, then translated (fork)

`renderCapabilities` publishes the model's levels as `capabilities.reasoning_effort` (plus
`reasoning_effort` in `supported_parameters`) on `/v1/models`, so a client can discover the ladder
rather than guess it; `filters.go` → `reasoning_effort.go` then translates the field on the way
through. Both read one source — the autogen-emitted `capabilities.reasoningEffort`, which is
non-empty only when the model's own baked chat template declares its levels AND no
`--chat-template-file` replaces it. **Peers advertise and translate nothing**: a peer renders its
own template, so effort is its business.

`reasoning_effort.go` exists because effort is a **chat-template feature, not a sampler knob** — the
level is a sentence injected at the top of the system block. Two things make plain pass-through
insufficient: llama-server 9886 ignores the top-level field entirely (native support landed
2026-08-14), and newer builds forward it **verbatim**, so an OpenAI-ladder value the template
doesn't know (`minimal`) hits its raise-on-unknown guard and returns a 500.

`normalizeReasoningEffort` therefore snaps the request onto a level the model's own template
declares (`effortRank` puts both ladders on one scale; ties go to the **richer** level, matching
Qwen's own `high`→`xhigh` alias), maps `none`/`off` to `enable_thinking:false`, and **refuses
anything unrankable** — an unrecognised value, or a model advertising no ladder, leaves the body
byte-identical. An explicit `chat_template_kwargs.reasoning_effort` always wins; the top-level field
is deleted once translated, so exactly one mechanism carries the value whatever the build.

**Cost worth stating to users: switching effort mid-conversation invalidates the whole KV prefix**
(the level sits in the stable prefix). It is a per-session setting, not a per-request dial.

## Prompt canonicalization (fork — `promptcanon.go`)

`promptCanon.middleware` is **always on** and runs *before* slotcache/upstream for every chat
request, regardless of slot-cache participation: it strips sub-day timestamps from the system prompt
so the stable prefix stays byte-identical turn to turn, giving KV reuse for ANY client/model rather
than only slotcache participants. Date granularity is kept, and it is idempotent. `GET /api/canon`
is the snapshot for Observe → Context.

It sits on the model chain, so it also sees every music and image upload. It reads the body through
`peekBody` (`peekbody.go`, 32 MB), which leaves the WHOLE body in place and reports whether it saw
all of it; a larger body passes through untouched. The slot cache's `sessionAnchor` and `pinSlot`
use the same helper. Restoring only the peeked prefix, as all three once did, cut a full song's
base64 off at 32 MB and failed it as "unexpected end of JSON input".

Not the same as the slotcache's own `normalizeTimestamps`, which is scoped to participating models'
anchoring — see [`slotcache.md`](slotcache.md).
