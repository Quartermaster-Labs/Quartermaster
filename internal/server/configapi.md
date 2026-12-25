# internal/server — the `-generate` config editor (fork)

The endpoints behind the dashboard's cogwheel, Settings modal and Backends tab. **Every handler
here 501s when `s.autogen == nil`** — they are the `-generate` surface. Route list in
[`routes.md`](routes.md); the gate itself is `AutogenAdmin`/`SetAutogenAdmin` (`configapi.go`).

| File | Role |
|---|---|
| `configapi.go` | Per-model override editor, named variants, display-name rename, cmd preview. Shared helpers live here: `resolveModelGguf`, `findSidecarOverride`, `regenAndReload`, `writeJSON`. |
| `configapi_dto.go` | Wire types (`variantDTO`, `overrideDTO`, `modelConfigResp`) + conversions to/from `autogen.Override`/`VariantSpec` (`applyOverrideDTO`, `applyVariantPatch`). **Sparse by design: a zero field means "keep auto-computing".** |
| `configapi_settings.go` | Global settings editor: the GPU-memory card (VRAM target / headroom / max-RAM + `ttlSec` idle eviction, `0` = never), the backend registry, slot-cache knobs, and the native folder/file pickers. |
| `configapi_globals.go` | The remaining global sections, each owning a **disjoint** slice of `SettingsPatch` and PUTting only its own fields (that is what `autogen.MergeSettingsPatch` is for): the OOM guard + GPU-usage admission (`/api/settings/guards`), the advanced sizer knobs behind the warning disclosure (`/api/settings/advanced`, with a DELETE that restores defaults), and the process-level block (`/api/settings/app`). |
| `configapi_estimate.go` | Load-plan estimate: rebuilds an `autogen.EstimateInput` from a *rendered launch command* (`estimateInputFromCmd`, `forcedOffloadFromCmd`) so the UI's VRAM/KV breakdown reflects what is actually configured. The seeded window is marked `CtxExact` and `-c` is decoded across `--parallel`: a live `-c 5000` sizes 5000, not the ladder's 4096. `actual=true` seeds from the loaded command for surfaces that describe what is loaded right now (the dashboard band); the config editor's panel is candidate-only and sends form params alone. Without `actual`, a model holding a demotion penalty (`vramdemotion.go` `heldBack`, a peek that never retires it) is previewed through `autogen.EstimateUnderLiveCap` at the free reading of its demoted load minus the penalty, the same budget the spawn guard places it against, so the editor shows the trimmed window the next launch gets; `heldBackGB`/`plannedCtx`/`plannedVramGB` carry the uncapped plan for the warning. `credit` is the model's stored measured credit (any key, `current` says whether it matches the entry's `calibrationKey`); editor previews are sized without it, so the client takes it off the headline and draws it as a hatched "measured correction" with the evidence on hover. `liveShortGB`/`liveFreeGB`/`otherProcs` (`fillFit`) flag a plan that fits the card but not what is free right now (another session's llama-server, or the vramGuard's excess over the desktop baseline); our own loaded models are not charged, a load evicts them. `overCardGB`/`cardRoomGB` (`fillFit`) flag a plan that runs past the card itself: estimate less headroom and the model's stored credit (any key) against total VRAM less the idle floor (`systemVramMB`), with 0.25 GB slack. Not against `targetVramGB`: the healthy Qwen4-35B-A3B 1 x 128k is 1.6 GB over that and runs clean. Only a pinned window on a pinned placement gets past the card (the sizer places everything else under its budget); 2 x 128k on the pinned `--n-cpu-moe 0` did, by ~1.2 GB, and spilled 3 GB with no word from the editor. |
| `ramuse.go` | The estimate's `ram` block, what a loaded model takes from system RAM: offloaded weights, KV kept off the card, an mmproj kept in RAM, and the host buffers (`autogen.PinnedHostGB`, an upper bound, or the value learned from an earlier load, `hostMeasured`). The prompt cache (`-cram`) is a limit that fills with use, so the UI names it beside the figure and it is never added in. Absent for Strata, which has its own RAM report. |
| `configapi_strata.go` | The editor's Strata model support, reached from the config GET, preview and estimate handlers when the entry carries a `strata:` block. `strataModelConfig` is the GET payload: `maxCtx` is the profile's trained window, and `strata` (`strataInfoDTO`) holds the run config's own values plus what each knob launches with on Auto. `strataCmdPreview` (`strataPreviewOf`) returns the llama preview's shape minus `issues`/`ownedKnobs`: the serve line is the saved command's generated part (through `--port <n>`) plus the FORM's custom text, then the derived run config's engine args, one `--flag value` token each via `engineArgLines`, tagged `runconfig` when the source run config already had that exact pair and `generated` (knob = the flag) when QM set it. It parses the body with `applyStrataOverrideDTO`, as does the override PUT for a Strata model: Strata's custom text owns no knob. `strataEstimate` answers `/estimate` with `autogen.StrataEstimate`: `actual=true` describes the loaded block, otherwise the query's `ctx`/`vram`/`strataKv`/`strataMtp`/`strataSpec`/`strataPrefill`, priced at `autogen.StrataFillGB` (what the engine will really fill: `min(budget, newest load's free at spawn - reserve floor)`) while `TargetVramGB` keeps the budget, so the bar shows the gap. Both go through `s.strataModelOf`, which attaches the model's recorded loads so the estimate uses the learned profile; `strataInfoDTO.fit` (`autogen.StrataFit`) says where the profile came from and how the last load compared with its prediction. |
| `strataloads.go` | Records each Strata load for the learned profile: `noteStrataSpawn` (QM's free VRAM at spawn, called from `strataSpawnArgs`), `watchStrataLoads` (Ready event -> recorder, only for spawns QM noted) and `recordStrataLoad` (re-reads the process log until the end-free line, files it via `autogen.RecordStrataLoad`). Reads logs only, never loads. See `internal/autogen/strata.md` Learned profiles. |
| `configapi_adhoc.go` | Ad-hoc launch commands: `renderAdhocCmd` (a sparse patch over the effective override → a fully sized cmd with `${PORT}`) plus the load/unload endpoints that inject one into the live router **without persisting anything**. Also used by `ensureCtxVariant`. |
| `configapi_extramodels.go` | The "Add model manually" table (`GET`/`PUT /api/extra-models`): hand-declared sd-server image models from explicit paths. `GET` lists the effective rows tagged `source: "ui"` (sidecar) or `"file"` (generate file, read-only in the UI but deletable). `PUT` takes the table AS SHOWN: `ui` rows are stored, `file` rows are a presence check only, and a generate-file name missing from the body goes on the sidecar's `removedExtraImageModels` list (read from the raw file via `autogen.FileExtraImageModelNames`, so trashing a UI row that shadows a file row removes both). The generate file is never rewritten. Bad rows are refused on the SAVE (400 for a missing file / unknown model flag, 409 for a name a discovered model already serves) because the emitter's only answer is a `# SKIPPED` comment nobody reads. Tuning is not here: an extra is a normal catalog entry edited through the model config editor. The `weights` file-picker kind (`pickfile_spec.go`) backs its Browse buttons. |
| `configapi_enhancers.go` | The settings-wide prompt-enhancer table (`GET`/`PUT /api/prompt-enhancers`). Whole-list replace rather than per-row upsert/delete: unlike an API key an enhancer holds no server-minted secret, so there is nothing to preserve across a write. `GET` reads the EFFECTIVE list through `autogen.LoadGenerateFile`, so it shows what is actually in force, not just what the sidecar carries. |
| `configapi_apikeys.go` | The local admin API-key manager over the sidecar's managed keys (`autogen.{Load,Upsert,Delete}SidecarAPIKey`). Listing also reaps scope ids whose model left the catalog — never to empty (an empty scope means full access). |
| `backendsapi.go` | Managed backend installs — the `/api/backends/*` surface over `internal/backends` (catalog, upstream releases, install job start + poll, activate/rollback, uninstall) plus the registry write-back `registerManagedBackend`. |
| `backendsources.go` | Tracked custom backend repos — `/api/backends/sources*` (list, one release's assets, save, delete) plus `/api/backends/{component}/resolve`. Converts `autogen.BackendSource` rows into `backends.Component`s via the `Manager.Sources` hook, and **derives every asset pattern server-side** from the asset the user picked. |
| `pickfolder_{windows,linux,other}.go` | Native folder-picker dialog (`pickFolder()` — WinForms / zenity / unsupported) backing `POST /api/pick-folder` and `POST /api/settings/root/pick`. |
| `pickfile_spec.go` | `pickSpecs`, the **server-side whitelist** of open-file dialog kinds (`backend`, `template`, `mmproj`) with their Windows/zenity filter strings and the `Exts` the web picker filters by. |
| `pickbrowse.go` | The web picker: `GET /api/pick/browse` lists one folder under the picker roots (models folder, per-category scan folders, backends install root), plus `runNativePick` / `runFolderPick`, the shared front half of every native pick handler. |

## Gotchas

- **A model's gguf comes from `modelGguf`, not from the command alone.** Every editor route starts
  at `resolveModelGguf`, which keys the sidecar override by the gguf the model loads. That is the
  `-m`/`--model`/`--model-path`/`--diffusion-model` value for every backend but one: audiocpp_server
  has no model flag at all (the model is named only in the `--config` JSON the spawn hook writes),
  so its path is read off the model entry's `audiocpp:` block. Without the fallback the whole editor
  400s with "model has no gguf path to override" on an audio.cpp model, which also means the
  response carries no backend registry: audio.cpp was missing from the backend picker on exactly the
  models it runs.

- **A Strata model has no gguf either, and is keyed by its run config.** The GET, the override
  PUT/DELETE, the preview and the estimate resolve through `resolveModelOverrideKey`, which falls back
  to the entry's `strata.source` (the path the emitter matches overrides on). It is deliberately a
  separate helper and NOT folded into `modelGguf`: `modelGguf` also names the weights file the
  model-delete route removes, and must never name a run config. Every other editor route
  (variants, rename's cascade, LoRA listing) still uses `resolveModelGguf` and 400s for a Strata
  model, which is right because none of them apply. The PUT runs `autogen.StrataKnobErr` before it
  writes, since every Strata field lands in the engine argv.

- **`/api/settings/app` is the one settings route that does NOT regen or reload.** Ports, the
  dashboard access policy, update polling and the HF token are read by `main()` at startup
  (`internal/autogen/appsettings.go`), long before a `Server` exists — a bound socket cannot be
  moved under a live server. So the handler writes the sidecar and says "restart to apply", and
  `Server.SetRunningApp` records what the process actually resolved so the GET can report
  saved-vs-running and the UI can name the fields still waiting. The HF token is **write-only**: a
  GET returns only `hfTokenSet`, and an empty `hfToken` on a PUT means "keep the stored one"
  (clearing is the explicit `hfTokenClear`).
- **Clearing a field needs a replace, not a merge.** `MergeSettingsPatch` can only ever *set*, so
  "restore this section to defaults" is inexpressible through `UpsertSidecarSettings`. The advanced
  reset therefore read-modify-writes: nil out only its own twelve fields, then
  `autogen.ReplaceSidecarSettings` stores the result verbatim.
- **The device-policy knobs are VALIDATED, not just typed.** `sharedMemory` is whitelisted to
  `auto|on|off` (an unknown pin would silently fall back to auto inside `SharedMemoryMode`), and
  the GET reports the EFFECTIVE mode so the UI never shows a blank. Both knobs reach the sizer as
  an `autogen.GpuPolicy` — see the device-policy bullet in [`../autogen/CLAUDE.md`](../autogen/CLAUDE.md),
  and `GET /api/settings`'s `gpu.devices[]` for the per-adapter `integrated`/`sharedTotalGB`
  the Values tab shows.
- **Advanced knobs map 0/blank → nil on the way in.** `Settings.applyDefaults()` runs *before* the
  patch is overlaid (`LoadGenerateFile`), so a stored `0` is never re-defaulted — it reaches the
  sizer as zero (a zero-byte compute buffer, `-t 0`). The guard section is the deliberate opposite:
  0 and negative are documented opt-outs there and are stored as typed.
- **A save is a regen + hot reload.** A successful edit upserts the sidecar override/settings, calls
  `autogen.EnsureConfig`, then hot-reloads (the SIGHUP path). That is slow — it re-reads gguf
  metadata — and acceptable only because it is a settings save. The reload itself is in-place; see
  `Server.ApplyConfig` in [`http-core.md`](http-core.md).
- **A spec must never be built from request data.** The platform `pickFile` implementations
  interpolate `pickSpecs` entries into a shell/PowerShell command line, so `/api/pick-file` rejects
  any kind not in that map.
- **A native dialog is only opened for a loopback browser on a box with a desktop.** Otherwise it
  pops on a screen nobody is looking at (dashboard open from another machine) or fails outright
  (headless, no zenity; zenity with no display exits like a cancel). `runNativePick` answers 501
  up front instead, and the UI (`stores/api.ts`) opens the web picker on any 501. The two
  persisting folder routes (`root/pick`, `loradir/pick`) then take the chosen folder as `{path}`,
  validated absolute and on disk.
- **The web picker never browses outside its roots.** The dashboard has no login, so a whole-disk
  listing would be one for whoever reaches the admin listener. `GET /api/pick/browse` resolves
  through `revealTarget` (real-path containment, so `..` and symlinks cannot escape) and filters
  files by the kind's `Exts`, never by a client-supplied pattern. A path outside the roots stays a
  typed one: the dialog has a path field for that.
- **Managed and manual backends share ONE registry.** `registerManagedBackend` upserts a normal
  `autogen.BackendEntry` row (`id: managed-<component>`) flagged `Managed` with
  `Component`/`Version`/`Variant`, so per-model pinning, the ★ class default and `deriveBackendExes`
  are untouched. Two consequences:
  1. The row's **id is kept** across updates, so a per-model `Override.Backend` survives a version
     bump.
  2. `PUT /api/settings/backends` (the manual editor, which sends the whole list) **restores managed
     provenance from the stored row by id** rather than trusting the client — a manual save can't
     strip `Managed` or repoint the path away from the active build.
  3. Beside that row the manager keeps one **derived `Build` row per installed build**
     (`id: build-<component>-<version>-<variant>`, `Build: true`, written by `syncBuildRows` on
     install, activate and startup adoption). Those are what the model editor's **Backend**
     dropdown lists, so a model can pin, say, the ROCm build of sd-server while the class default
     is the Vulkan one. The settings editor never renders them, so `mergeBackendList` re-attaches
     the stored ones on every PUT — otherwise one save from the Backends tab would unpin every
     model that named a build. `managedEntry` skips them, so activate / ★ / update keep
     addressing the single row the manager owns.
  4. **`Env` is the one user field a managed row takes from the body** (launch env, see
     `internal/autogen/env.go`). The installer's activate and startup adoption rebuild the row from
     scratch, so both copy the stored row's `Env` across like the id and ★; a new rebuild site
     must too, or an update wipes the user's build env. Env text is validated (`envErr`) on the
     backends PUT, the override PUT (model + every variant), the variant PUT and the default
     variants PUT; ad-hoc patches are not, generation drops a bad line.

  The model editor receives the full row through `backendEntryToDTO` (one mapping shared with the
  settings list: id, kind, name, path, default, managed, component, version, variant, build), and
  labels each option by variant with the version on its second line (`lib/backends.ts`
  `backendOptionLabel`/`backendOptionDetail`).

  Managed rows render read-only in the manual editor, and a managed row becomes the ★ class default
  only when its class is empty. `backendsapi.go` sits **alongside** the hand-entered rows, never
  replacing them: several backends have no installable upstream release.
- **`GET /api/backends/catalog` is local-only and never calls GitHub**, so the Backends tab opens
  offline; releases are fetched lazily per component.
- **`active` and `isDefault` are different questions; the UI must not answer them with one word.**
  Every installed component has its own managed row pointing at one of its builds, so `active` is
  true on *every* such card — it means "the build this backend would launch". Only the component
  whose row wins its class is what actually launches. `classDefault` computes that with
  `resolveBackend`'s precedence, **★ row of the class else first row of the class**, and returns
  `defaultImplicit` when the win came from list order, so a card can say "runs because it was
  registered first" rather than the card set claiming no default exists while one of them quietly
  runs. Tracked repos made this visible: several user repos of one kind previously all painted their
  build "in use".
- **A tracked repo is just another catalog row.** `s.trackedSources` (`backendsources.go`) is wired
  into `Manager.Sources` in `server.New`, so `m.Catalog()`/`m.Find()` return the user's repos merged
  after the built-ins and every downstream path — install, activate, ★ default, rollback, the
  registry write-back — works on them unchanged. Consequences worth knowing:
  1. **The catalog handler must call `m.Catalog()`, not the package-level `backends.Catalog()`.**
     The package function only knows the static table, so a custom card silently disappears.
     `registerManagedBackend` and the releases handler have the same requirement (`m.Find`).
  2. **A tracked id can never shadow a built-in.** New ids are minted as `custom-<repo-slug>` and
     checked against `backends.Find`, and `Manager.Catalog` drops a colliding source as a second
     line of defence — otherwise a user-controlled repo would take over a built-in's install
     directory *and* its registry row.
  3. **The repo string reaches an api.github.com URL path**, so `backends.ValidateRepo`/`ParseRepo`
     bound it to `owner/name` before any request is built. Never skip that on a new entry point.
- **The user never writes an asset regex, and no endpoint accepts one.** `POST /api/backends/sources`
  takes the asset *names* the user ticked plus the tag they came from, and derives the patterns with
  `backends.DeriveUnique` against that release's full asset list — which is also what pins
  llama.cpp-style side-by-side CUDA builds instead of matching both. An asset the client claims but
  the release doesn't have is a 400; an unresolvable derivation falls back to the literal file name,
  so a future release fails closed ("re-pick") rather than installing the wrong binary.
- **`GET /api/backends/{component}/resolve` is what the UI shows instead of the pattern.** It reports
  the file an install would download right now, and on a miss the closest asset by name similarity —
  a rename upstream then reads as "closest is X, re-pick" rather than a bare failure.
- **Stopping tracking is refused while builds are installed** (409). The registry may point at one of
  them, and untracking must not orphan an install directory or silently swap out a running backend's
  executable.
