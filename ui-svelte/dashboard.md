# ui-svelte — the operator dashboard

Everything served on the main listen port. The model browser has its own doc
([`browse.md`](browse.md)); the playground is on its own port
([`playground-chat.md`](playground-chat.md)).

Routing is hash-based (`svelte-spa-router`); the router table lives in `App.svelte`.

## The frame

`components/Sidebar.svelte`: Home, Models, Discover, Activity, API keys, then the running models with a small fire each, then the memory bars (one per graphics card,
plus RAM), then chat, version, downloads, help, settings. It folds to icons, by hand or
under 900px. There is no status strip across the top any more: everything it said is here.

A page starts with `PageTop` (its tabs or search, then its actions; no title, and Home has none at all),
then `Split`: the main column with a panel of details at the right. `Split` fills the page's height and
stacks when its own column is too narrow for both (`lib/room.ts`).

**Bars show amounts, LEDs show activity.** Amounts: `MemoryBar`, `PlanBars`. Activity: `FireField`,
`BusyStrip`. `CardStage` puts one over the other.

## Memory, card by card (`lib/cards.ts`, `stores/cards.ts`)

Pure in `lib`, live in `stores`. What is measured is each card's TOTAL use. How one model divides
over several cards is reported by nothing, so it is worked out from the split it was launched with
(`--tensor-split`), the same way `internal/autogen/gpuset.go` plans it: weights and conversation
follow the split, working buffers sit on the main card, every further card pays `EXTRA_CARD_GB`.
A model's `Parts` are model / talk / work / other, drawn with `--color-seg-*` everywhere.

With one card nothing says "card"; with several, each bar carries the card's name. A model that will
not fit is said in words ("There is no room for it beside ..., so that is unloaded first").

## `/` — Home (`routes/Home.svelte`)

`CardStage` (each card as wide as its share of the memory: a full-width fire over its bar: how much is taken is the bar's to say), the running models
with Unload and, for a text model, its speeds (`lib/speeds.ts`: live, else the last request's), the latest requests (`RequestList`), and `MachineFacts` at the right. With nothing
running it offers `QuickLoad`: one entry per **`modelKey`**, the most-loaded variant of it.

A request's kind is read from its path, not from its model's category (an LLM can answer an
embeddings call).

**Category colours** `--color-cat-*` sit in a plain `:root` rule, **not** in `@theme`: Tailwind v4 only
emits `@theme` variables some utility class uses, and these are read through `var()`, so under
`@theme` they silently vanished in light mode. `--color-field` needs both (a `bg-field` utility AND
reads through `var()` in the setup program's bundle), hence its own `@theme static`.

### What a model is doing (`stores/activity.ts`, `lib/inference.svelte.ts`) and the fire field

`stores/activity.ts` is the one-line version for lists; `lib/inference.svelte.ts` is the detailed one
behind a model's Now tab: a lane per parallel request, the live rates, the last run's figures.

The fire is `components/FireField.svelte` over `lib/fireField.ts` (pure simulation + renderer, tested
in `fireField.test.ts`), hosted by `lib/ledCanvas.ts`: Doom-style fire propagation on a dot grid.
`loading` lights the base up to the learned load % (a sweeping patch when there is no estimate),
`prefill` does the same from the parsed prompt progress, `generating` burns full width with heat and
wind scaled by live tok/s, and every new output token throws a spark. A request's live state arrives
every ~200 ms (`liveEmitInterval`), so a burst of tokens is released over the next interval rather
than on one frame, and a token count that goes backwards (new request) drops the backlog.

**One fire per slot.** A model running `--parallel N` gets N lanes, each its own `FireField`
(own canvas, own frame loop), laid out by `lib/slotLanes.ts` `gridShape`: side by side up to 6,
then rows of 6. For Strata (no `/props`) the lane count is the peak seen, so the grid can grow once mid-burst.
With more than one lane, each fire carries a corner caption drawn ON the canvas, not as an HTML
overlay, and `renderFire` skips the cells under it (`holes`: one rectangle for the digit, one
for the reading, both anchored top-left), so no dot or spark shows through:
- the slot number is a 3x5 dot-matrix digit (`glyphCells`) lit in the grid's own cells in the
  text colour, with big dots (`GLYPH_DOT`) so it reads as strokes. 3x4 is too small: no room
  for three bars with gaps, so 0/8 and 5/6/9 collide. A fire under ~10 rows gets it as text.
  Colour-coded by the lane: the fire palette's `accent` while decoding, the same at half
  strength in prefill, text grey when idle. `accent`, not `--color-primary`: the light
  theme's accent is brown and a decoding digit was indistinguishable from an idle grey one;
- the reading (`laneReading`) starts on the dot column after a blank one, TOP-aligned to the
  digit, and its hole is only as tall as the text, so dots fill back in under it (one hole
  spanning the digit's full height left a dead block): a bright value and a small dim unit
  ("48" "t/s"); the unit drops first when the lane is too narrow (two-digit slots at 1280 px).
The aggregate readouts sit ABOVE the fires.

- **A lane is a request, not a llama-server slot.** `/slots` posts a task onto llama-server's
  inference queue (`backendmetrics.go` skips it while anything is in flight), so polling it live
  slows the work being drawn. Instead every metered request emits a start event and a final
  `done` event under one `request_id` (`metrics_middleware.go`, `finishLive` in a `defer` because
  `httputil.ReverseProxy` panics `ErrAbortHandler` on a client abort). `stores/api.ts`
  `liveRequests` is a map by id; a done entry lingers 3 s so the burst gets its final counts,
  and the map is swept 1.5 s after in-flight drops to 0 in case a done event was lost.
- **Lane count** is `/props` `total_slots` of the ready models (read between requests, so it is
  free), else the most requests seen at once this window (Strata has no `/props`).
  `assignLanes` is sticky: a request keeps its lane until it ends, free lanes go to the oldest
  waiting ids, the rest are `queued` (shown on the KV bar while busy, since llama-server's own
  `requests_deferred` is only scraped between requests). The one mismatch: a request slotcache
  pins with `id_slot` to a busy slot waits inside llama-server while a lane looks free; it shows
  as reading the prompt with no progress.
- **Aggregates.** Decode and prefill rates are the SUM over the lanes (total throughput is what
  `--parallel` is sized for), held at the last non-zero value within a window so they do not
  flash to "-" between requests. TTFT is the mean over the window's requests; in/out are sums.
  `BurstStats` accumulates the window ("burst"); at its end the idle readout freezes the burst's
  mean rates, with counts and TTFT from the activity-log entries it produced (they cover
  non-streamed requests). A burst of ONE request keeps the old readout, the backend's own final
  numbers from the newest activity entry.
- **The log-line parsers only drive a lone lane.** A request with no stream data (not streamed,
  or no progress frames) falls back to llama-server's timing lines / Strata's progress line only
  when it is the single request running: the lines name a task, not a request, and two parallel
  tasks interleave them.

- **The live prefill rate comes from llama-server's `prompt_progress` frames**, one per batch,
  relayed on the request's live event as `prompt_total/cache/processed/ms`; the rate is
  `(processed - cache) / ms`. The proxy asks for them on every streaming chat request to a
  llama-server model (`applyReturnProgress`, `livemetrics.go`), and the playground's turn runner
  asks itself. The log-line parsers are fallbacks only: llama-server's "prompt processing" line
  comes at irregular points and often not at all (an 8.7k-token prefill at ~4000 t/s logged none,
  so the readout sat on "-" and jumped at the end), and Strata's "reading the prompt: N of M
  tokens, S s so far" is in whole seconds. A non-streamed request still only has those.
- **Strata's progress line counts a reused prefix as already read** (`server.py _progress`,
  #29), so `done / s` on a 70k-token prompt with 69k restored read as "71011 tok/s". The rate is
  the delta between two lines of the SAME prompt (`strataFirst` in `inference.svelte.ts`, reset
  when `total` changes or the counters go backwards), and stays 0 until a second of it exists.
- The backing store is `clientWidth × $pixelRatio × cssZoom` (`ledCanvas.ts`), or the
  dots are a blurry upscale at any interface size above 100%.
- The loop skips when the canvas has no `offsetParent` (a hidden app-window tab), and steps at
  15 Hz idle / 30 Hz active. `prefers-reduced-motion` drops it to 6 Hz with no sparks. Both rates
  divide 60 and 120 Hz evenly, and the accumulator keeps its remainder (clamped to one period)
  and steps by exactly one period: 32 Hz on a 60 Hz display alternated 1- and 2-frame gaps,
  and stepping by the raw elapsed time made the motion itself uneven. That judder, the per-dot
  `fill()` (below) and a resize that reset the field were the "sometimes laggy" fire.
- **`renderFire` batches.** A dot is a `moveTo` + `arc` subpath on a `Path2D` per colour bucket
  (8 alpha steps for unlit band dots, one per heat level for cores and halos), then one `fill`
  per bucket: a few dozen draw calls a frame instead of one per dot, times six lanes. The
  `moveTo` matters: without it consecutive arcs join into one shape.
- **`FireField.resize` carries the field over**, bottom-aligned (heat rows, the source row,
  sparks shifted by the row delta and culled outside the new grid). A lane appearing, a caption
  changing width or the window resizing used to blank the fire and regrow it from embers.
- Dark draws with additive `lighter` glow; light uses `source-over` with a saturated red-orange
  ramp, since additive blending onto cream washes out to white.

## Downloads menu (`components/DownloadsMenu.svelte`, state in `stores/hubJobs.ts`)

**Not a route**: one icon at the foot of the side menu with a live count, opening a panel, the way a
browser does it. Monitoring a download is a glance, not a destination; it was a page and a
sidebar row before that (both deleted), which cost permanent nav real estate for something
idle almost always.

The panel lists active jobs with a bar, a rate and an ETA, plus the last 8 finished/failed/
canceled with where they landed — each finished job's path is a **button** that opens that folder
(`revealFolder(j.dir)` → `POST /api/hub/reveal`), and the panel foots with an **Open models
folder** link. Both replaced printed paths and a "finished downloads are in the config already —
see the Models page" line: a path you can't click is a string to retype, and the sentence
restated what the Models page already shows.

- **Pause and Cancel are different operations and are drawn as such.** Pause keeps every byte
  (`paused` is a **non-terminal** phase — `isUnfinishedJob` keeps the row in the active section
  and in the icon's badge, while `isRunningJob` excludes it so the poller stops rather than
  ticking against a job that isn't moving). Cancel **deletes what was downloaded**, so it arms
  an **inline confirmation naming the amount about to be discarded** — inline rather than
  `window.confirm()` because the byte count is the fact the decision turns on, and a native
  dialog can't show it (and can be suppressed by the browser). Escape backs out of the armed
  confirm before it closes the panel.
- **Clear dismisses history and deletes nothing.** The footer's `Clear N finished`
  (`POST /api/hub/clear`) drops the done/failed/canceled rows from the job list, which before
  this could only be emptied by restarting quartermaster: a canceled download sat in the panel
  forever. It is deliberately NOT a bulk cancel, so it is not confirmed — no bytes are touched,
  and an errored job keeps its `.part` and its journal record, which means it returns as a
  resumable **paused** row after the next restart rather than being quietly destroyed by a
  tidy-up button. The count is of **every** finished job, not the 8 the list shows.
- **A download interrupted by a restart comes back as a paused row.** The server journals
  unfinished jobs beside the bytes (`internal/hub`), so reopening quartermaster lists what was
  in flight with its progress reconstructed from the `.part` files — Resume is the same button,
  and nothing restarts on its own. No UI code is involved: the restored job is an ordinary
  `paused` job, which is exactly the state the row already renders.
- Every verb refreshes the store immediately: after a pause nothing is polling, so the row
  proving it worked would otherwise never arrive.
- Jobs live in a **store, not in the component**, because a 40 GB pull outlives whatever page
  started it — otherwise the menu and Browse would be two pollers of one list.
- Progress is **polled from `/api/hub/jobs` at 1.5 s only while a job runs**, exactly like
  `ManagedBackends.svelte` — no new SSE type, and an idle dashboard makes no requests. The menu
  fires one refresh on mount so a pull started before a reload still shows a count without
  anyone opening it, and polling stops itself when nothing is running.
- The **rate is computed client-side** (the server sends a byte counter) and smoothed
  `0.7·last + 0.3·instant`: a raw between-polls delta on a chunked transfer gives an ETA
  swinging between 4 and 40 minutes — worse than none, which is also why it is blank until the
  samples land.
- The panel is `position: fixed`, not absolute: the side menu would clip it.
- There is no "clear history" — the list is in the server process and empties on restart.

## Settings (`components/SettingsModal.svelte` wrapping `routes/Settings.svelte`)

**Not a route**: a `Dialog` opened from the Sidebar (same pattern as Help/`WikiModal`), whose tabs
pick the category `Settings.svelte` draws (`cat`): **Memory & Eviction** (memory budget with idle
unload, GPU usage, the OOM guard, the Advanced fold), **KV Cache** (KV type for every model + the slot
cache), **Backends** (managed installs, the registry, **prompt enhancers**, LoRA folder), **System**
(update, startup and quit, network, models folder, online) and **Appearance**. All but Appearance are
501-gated on `-generate`.

Every setting is a `SettingRow` in a `SettingGroup` (name, control, one line; styles in `forms.css`,
shared with `ModelParameters`). What it does, its default (`foot`) and its flag go in the row's tooltip;
only warnings are written out on the page.

Three save shapes, and the difference is worth knowing before adding a knob:

- **Autosave (debounced ~900 ms)** — memory, guards. Cheap to get wrong, instantly visible.
- **Explicit Apply** — the Advanced sizer knobs, behind a "don't touch this" warning with a
  *Restore defaults* button (`DELETE /api/settings/advanced`). A debounced regen fired on a
  half-typed context ladder is exactly the failure the warning is about. It also holds the
  **device-policy** knobs (`minGpuVramGB`, `sharedMemory`, `poolIntegratedGpu`), which are what
  make an integrated GPU visible to the sizer at all — see `internal/autogen/CLAUDE.md`.
- **Explicit Save, no reload** — the System tab's network/updates/token block
  (`GET`/`PUT /api/settings/app`). These are read by the process at startup, not by the config
  generator: the page diffs the saved values against `running` (what the process actually bound)
  and names the fields still waiting on a restart. The HF token is write-only — the GET reports
  only that one is stored — and the page warns when `HF_TOKEN` in the environment is shadowing it.

The first two regenerate the config + hot-reload; the third cannot, because a bound socket cannot
be moved under a live server.

Each backend registry row has a **launch env** box (the `Variable` icon; opens by itself when the
row has env): `NAME=VALUE` lines set on every model launched with that build. Saved with the
registry's autosave on blur. The model editor has the per-model twin (`LaunchEnvPane.svelte`,
under the custom launch arguments on every class's form; variants layer their lines on top of
the model's). Both flag bad lines live with `lib/envText.ts`, a mirror of the server's rule.

**Prompt enhancers** (Backends tab, `GET`/`PUT /api/prompt-enhancers`) is a fourth shape: an
explicit whole-table Save. Each row is a chat model that rewrites an image prompt, plus the fixed
system prompt it needs and a `vision` flag for whether it is shown the reference images. A model
opts in from its own config editor. The table is whole-list replace because an enhancer, unlike an
API key, holds no server-minted secret to preserve; a blank model id is dropped server-side. The
system prompt is a multi-KB document, which is why it can live here once rather than per model.

A row is **optional** in both directions now. The model editor's two enhancer fields (txt2img /
img2img) are free text and accept any catalog model id, their suggestion lists merge these rows
with what `GET /api/prompt-enhancers/detected` found by name (`Qwen-Image-2.1-PE-I2I` and friends),
and each field has a **Prompt** button that stores a system prompt on THAT image model, overriding
the row's. Per model because one rewriter is reused across checkpoints that want very different
output. An empty field is filled at generate time with the enhancer detected beside the model, so
`none` (not blank) is how you say no: blank means "use what was found".

**Don't re-group the OOM guard.** *Reserve (GB)* sits above the "Unload idle models" toggle and
is never disabled by it, because the two are read by different halves of `vramGuard`: the toggle
gates the post-load watchdog alone, while the reserve is subtracted in `ceilingGB()` — the
**admission** ceiling, consulted on every spawn regardless. *Grace (s)* is the watchdog-only knob
and is correctly gated. Reserve is also not a second Headroom: headroom pads Quartermaster's own
size estimate and is charged always, at generate time; the reserve is held back for *other* apps
and only while one is growing past its idle baseline. See `internal/server/http-core.md`.

### Managed backend installs (`components/ManagedBackends.svelte`)

Rendered above the manual registry in Settings → Backends. Downloads a backend build from its
upstream GitHub release via `/api/backends/*` (`getBackendCatalog`/`getBackendReleases`/
`installBackend`/`getBackendJobs`/`activateBackend`/`uninstallBackend` in `stores/api.ts`).

Tabbed by registry **class** (`lib/backends.ts` `backendClass`) — Text / Image / Upscale / … /
Tools — so llama.cpp and vLLM share one tab, exactly the set competing for one ★ default;
unknown kinds land in "Other", helper binaries (`kind: ""`) in "Tools", so a new catalog entry
needs no UI change. A component flagged `manual` (vLLM — Python wheels, no executable) renders
its `setup` text instead of install controls. GPU flavour preselected from the server's
`suggested`, overridable; releases load lazily (the catalog call never hits GitHub, so the tab
opens offline); progress **polls `/api/backends/jobs` only while a job runs**. Installed versions
kept side by side with Use (rollback) / Remove.

Does **not** replace the manual rows below it — tts-server / sam3-server / a ROCm sd-server have
no installable release; managed rows appear there read-only, tagged "installed".

**Track a repo** (`components/TrackRepoModal.svelte`) adds a GitHub repo the built-in catalog
doesn't know about — a llama.cpp fork, an in-house engine — and it then renders as an ordinary
card, tagged "tracked", with edit / stop-tracking, sorted to the **top** of its group (the server
appends sources after the built-ins so a custom id can't shadow one, but these are the rows the user
came here to manage). The hard constraint is that **the user never
writes an asset pattern**: the modal fetches a real release (`getBackendSourceAssets`), the user
ticks the build they want, and the server derives the matching rule from that example
(`internal/backends/derive.go`). So every field here is a picker over fetched data, which is also
why the form cannot be filled in offline. Two consequences for anyone editing it:

- **Never add a pattern/regex input.** If matching is wrong the fix is re-picking an asset, not
  hand-editing a rule. The card shows `resolveBackendAsset`'s answer — the file name an install
  would fetch right now, and the closest asset when nothing matches — because a file name is
  something a user can judge and a derived regex is not.
- `suggestLabel` mirrors `backends.SuggestLabel` only so a freshly ticked row is named without a
  round trip; the server re-derives it, so drift is cosmetic. Companion files (llama.cpp's cudart
  zips) are picked per build from the same asset list.

## `/models`, `/models/:category` — Models

`routes/Models.svelte` → `components/ModelsPanel.svelte`: the catalog as ONE list, beside it
`ModelDetail.svelte` for the picked model (what it takes, load / adjust, its variants, its files,
where it lives). Arrow keys walk the list; Enter opens the model's page.

Categories are grouped by modality: **Text** (Chat, Embeddings, Decisions), **Visual** (Image,
Video, 3D, Cut-outs), **Audio** (Music, Voices, Transcription), with chips for the categories of the
open group. `tab` is still the LEAF category (deep links, folder pickers, `LORA_TABS` read it); the
group is derived. Empty groups and chips are hidden, except the active one, and all show on an empty
catalog. `MODEL_GROUPS` must cover every category exactly once (`modelUtils.test.ts`).

`:category` is the **initial** tab only (deep link / old bookmark); switching afterwards is page state,
not navigation. The scan folder, LoRA folder, unlisted models and pinning are in the `...` menu.
Models of other machines (peers) stay a read-only list below.

### Two grouping axes, one row per model

**The server decides who is who.** Every model in the payload carries `modelKey` (one model = one
row) and `familyKey` (finetunes of one base), read out of the gguf's own header — the publisher's
`general.basename`/`size_label`/`finetune`, which survive any rename — with the id rules as the
fallback for the ~1/3 of files that carry no identity KVs. `buildRows` uses them verbatim and only
falls back to `baseKey`/`familyOf` when they are absent. **Do not re-derive them here.** Guessing
where a name ends and a quant begins was a losing game: every publisher spells a quant differently,
and one that no pattern reads (`Qwen3.8-27B-mix-q-k-mtp`) put one model on five rows.

The key groups the row; the **label** is still id-derived, because a header key is built to compare
and not to read (`qwen2.5-vl-instruct-7b-instruct`). Same for `familyLabel` vs `family`.

The id-derived rules below are therefore the FALLBACK path, not the primary one — they still run
for every headerless file, so they still have to be right.

`lib/modelTable.ts` (pure, spec'd in `modelTable.test.ts`) does the rest. `quantOf` + `baseKey`
collapse every **quant** of a model onto one row, and within a quant the shortest id is the base
while its longer siblings become **variant** pills. (The playground's `ModelSelector` does the same with chips under the chosen row; its grouping is `lib/modelChoices.ts`.)

`baseKey` truncates the id **at** the quant rather than splicing it out, because ctx tiers come
after it (`…-Q4_K_M-32k`) and splicing would give every tier its own row. Quant pills switch which
numbers the row shows; the ▸ expander lists one sub-row per quant so Size/Est VRAM/Est RAM are
comparable side by side.

Both `quantOf`/`baseKey` take the **first** quant-shaped part, not the last (mirrors the Go
`quantFromPath`), and fold a `UD`/`i1` recipe marker into the quant — or `-UD-` and a duplicated
trailing quant leak into the displayed name.

**A hand-mixed quant is a RUN of parts, not one token.** A gguf quantized per-tensor has no named
recipe, only its author's label — `Qwen3.8-27B-mix-q-k-mtp` — so `MIX_PATTERN`/`CRUMB_PATTERN`
(mirrored from `internal/quant`, and checked by the same Go mirror test) match the marker plus the
fragments after it and stop at the build tag: quant `MIX-Q-K`, base key `qwen3.8-27b`, i.e. another
pill on the model's own row next to `Q8_0` and `BF16`. A *bare* `-mix-` is deliberately not a quant
— it is also an ordinary word in a model name (`openhermes-mix-2.5`), and only `mix` followed by a
fragment cannot be anything else.

**Variants group on the gguf, not on the id.** `clusterModels` buckets the catalog by `family` —
the `-m` path the server already ships (`internal/server/family.go`) — and only then reads a quant
off the cluster's shortest id. That is the backstop for whatever the token rules never learn
(`q4km-clone`, `v3-control`): `baseKey` finds nothing to cut at and returns the whole id, so
without it every ctx tier and vision twin of one file stands alone (20 rows for 3 models in a real
catalog). The path says they are one file, and a row is one file. Two clusters merge into one quant entry only when they agree on a REAL token, so
two unparsed builds stay two entries under one family heading rather than being fused because
neither parsed. `QuantEntry.key` (quant, else the gguf) is what the pills key on — `quant` is `""`
for those and cannot be an identity.

**A pill may SHOW more than it may MERGE on.** The server also sends `quantLabel`, the weight type
read off the file's tensors (`IQ4_XS mix`) — honest, but computed, so `quantMergeKey` ignores it
and only `quantOf` falls back to it. A blank pill becomes a real answer; two unrelated hand-built
quants that happen to compute the same label still stay two entries, because a computed string is
not two files agreeing on a name.

### A third axis: family

`familyOf` is the finetune detector — it reduces a base key to `<model><param count>`, so
`thinkingcap-qwen3.6-27b` and `qwen3.6-27b-uncensored-heretic-v2` cluster under one `qwen3.6-27b`
heading. Keyed on the parameter count because it is the one token a tuner never rewrites.

**Finetunes keep their own rows**: they carry different weights, sizes and behaviour, and folding
them together would let "load Qwen3.6-27B" quietly start an uncensored tune. `groupFamilies`
clusters already-sorted rows **without reordering** — a family takes the position of its
best-ranked member.

`stripQuantCrumbs` cleans the display name for the same reason `quantOf` takes the first match:
autogen scrubs the id but not the `name`, and prettifying `…-Q4_K_M-MTP` splits the leftovers into
words ("Thinkingcap Qwen3.6 27b K M"). Trailing crumbs only, never down to an empty string.

### Rows

Name and one quiet line (type, variants, what is offloaded to RAM), a bar of the card, file size,
loaded size. **Loaded models float** above whatever sort is active, in both directions, under
**pinned** ones (keyed by ROW, not by model id, so a pin survives switching quant or variant). Header
clicks cycle **asc → desc → none** (`nextSort`): "none" is a real state returning the catalog's own
order. Sort, pins and the display toggles are `persistentStore` prefs.

Deleting fetches `GET /api/models/{id}/delete-plan` and shows it in `askConfirm` (files + size, the ids
that vanish with the file, what gets unloaded, other models naming it as a draft, the companion
files left behind) before `DELETE /api/models/{id}/files` (`lib/deleteModel.ts`). Plan and delete share
one server function, so the dialog cannot describe a different set than it removes.

### Where the numbers come from

Quant, Size and Est RAM are **server-side additions**: `internal/server/modelmeta.go` derives quant
+ on-disk size (shard-aware, `sync.Map`-cached since `modelStatus` re-renders on every SSE tick)
from the model's gguf path, and `estRamGB` is emitted per model by autogen beside `estVramGB` — so
it only appears after a config regen.

## `/model/:id/:tab` — one model (`routes/ModelPage.svelte`)

- **Now**: `CardStage` for this model alone (its part of each card burns), a lane per parallel request,
  live rates, the last run. Not loaded, the bar shows its plan.
- **Parameters**: `ModelParameters.svelte`, below. It stays mounted once opened, so a look at another
  tab does not lose edits; leaving the page with edits asks.
- **Requests**: `RequestList` + `RequestDetail`, this model only.
- **Log**: `ModelLog.svelte`, its own output.

## `/observe`, `/logs`, `/activity`, `/performance` — Activity

`routes/Observe.svelte`, four tabs: **Requests** (`Activity.svelte`), **Log** (`LogViewer.svelte`), **Load on
the machine** (`Performance.svelte`), **Slot cache** (`Context.svelte`: the slot cache on disk and
prompt tidying). The old addresses preselect their tab.

Requests is a strip per model (`BusyStrip` over `lib/timeline.ts`: which model worked when, low while it
read, tall while it wrote), then the list, and beside it either the sums of the window or the
request that is open. The strips move on in steps, since a column is seconds wide.

## Machines (`routes/Machines.svelte`)

The connected machines, pairing (`AddMachine.svelte`) and what each may do. State in words comes from
`machineState` (`lib/machines.ts`), used by the page and the side menu alike.

**Looking at another machine** is `lib/machineView.ts`: with a machine chosen (sessionStorage, per
window) it wraps `fetch` and `EventSource` before anything runs, and dashboard requests go through
`/api/machines/<id>/view`. Pages need to know nothing. Two rules: a new endpoint that is about THIS
machine goes into its `LOCAL` pattern, and nothing may reach the server past those two (an `<img src>`
or a link to `/api/...` shows this machine's). Switching reloads the page, because stores kept from
one machine could be saved to another; `keepTabs`/`restoreTabs` carry the app window's tabs over.
**Auto** is a switch with an address, and per machine "Auto may choose it" while it is on. Off by default: with
the other addresses one knows where a request runs.
**Without models of its own** (`$models` empty) Home asks where they should run, or lists the connected machines.
`AddMachine` then also turns on "Other models" (`borrow`), and says so on its last screen with the switch beside it.
A code is only made once "Show a code" is pressed: that opens the port, and Windows asks about it.

## Connecting an app (`components/ConnectApp.svelte`, `lib/connect.ts`)

"Connect" on a running model's row on Home and on a model's page. Everything it shows comes from
`GET /api/connect` (`internal/server/connect.go`), so a new app or a changed format is a template there and
nothing here. The snippets carry a placeholder for the API key: the page shows the chosen key masked and
copies it whole. The keys are always THIS machine's (`hereFetch`), also while another one is looked at,
because the address shown is this machine's.

## `/api-keys` — API Keys (`routes/ApiKeys.svelte`)

Create / scope / reveal / delete inference API keys. Only when the server runs with `-generate`.

Scope is picked with `components/MultiCombobox.svelte`: a tag-input field (selected ids as
removable chips) over the shared `.qm-popup` list, with tick rows grouped by `MODEL_CATEGORIES`.
Toggling keeps the list open and the query intact, so one search can take several models. A group
header toggles only the rows the current filter shows ("type qwen, click LLM"). Selected ids the
catalog no longer lists still render as chips, since hiding them would hide a live grant. Past 12
chips the field collapses to "+N more".

## `/test` — Playground stub (`routes/PlaygroundStub.svelte`)

The dashboard no longer hosts the playground; this page links out to the standalone playground app
on `playgroundPort`.

## Fork-specific dashboard UI

Added on top of upstream: the per-model editor, live metrics and activity, the memory bars, the
request/response inspector (`CaptureDialog.svelte`), the Settings modal and the API-key page.

**`ModelParameters.svelte`** (the Parameters tab) does dynamic ctx / VRAM-target / variant tuning. The
variants are a list at the left (a strip above when narrow), always in view; the rest is one column with
the live `/estimate` across the top, then full-width sections one under the other, each laying its
one-line rows out in as many columns as fit (CSS `columns`; rows that belong together sit in a
`break-inside-avoid` block).

- **Nothing is folded, by the owner's choice.** A section is `.cfg-sec` with a `.cfg-title` (the pixel
  streak is its `::after`), ordered by how often its rows are changed: Basic first, Launch last. One
  with no row on this variant hides itself in CSS (`forms.css`), and so does one with nothing of its
  own under "Only its own".
- **Plain rows come from `KNOBS`, by key**: `{@render knobs(["threadsBatch", "prio"])}`. Moving one to
  another section is moving its key.

- **What a row is called and says lives in `lib/params.ts`**, one table per engine: name, flag, help, what
  unset does, the generator's knob names (a custom launch argument that sets one owns the control) and the
  variant fields it edits. A new setting is an entry there plus one `numRow` / `selRow` / `togRow` /
  `textRow`. The same table gives the variant's dot, its way back and its line in the list.
- **`vf(key)` edits a variant, `plainField` / `af` Default.** Emptying a field means "not set": `null` for the
  fields where 0 or off is a value (`NULLABLE`), else 0 or "".
- **Context size, Target VRAM, GPU layers and context checkpoints do not come from Default** on a llama
  variant: unset is automatic (`generate.go`). Switches are ORed, so a variant can only turn them on
  (`addRow`). Image and Strata variants inherit everything. The preview must send the same.
- **A variant's served id is `servedTag(v)`, not its name**: the server slugifies ("game_chat" is
  `...-game-chat`). Comparing the raw name found neither its command nor its plan.
- **No estimate before the form is filled** (`loading`): a plan of the empty form was drawn, and reported as
  a wrong preview, until the next one came.
- **RAM is `estimate.ram`** (`internal/server/ramuse.go`), not `estRamGB`, which is only what the sizer moved
  off the card. The prompt cache is a limit, so it is shown beside the total and not in it.

Its **Backend**
dropdown lists every installed build of the model's class, labelled by variant with the version on
the second line (the registry carries a derived row per build, not just the activated one);
`hideDuplicateBuildRows` (`lib/backends.ts`) drops the derived row of a build another row already
points at, while never dropping the row this model pins. Sliders are `KnobSlider` (the number is the
knob; a tick marks where the card is full). The context slider's
ceiling is the model's **trained** length, lifted to 4× by **RoPE extension**
(`toggleRope` sets `adv.ropeScaling = "yarn"`; the Go sizer derives `--rope-scale` from the ctx
picked). Turning it off pulls ctx back under the ceiling instead
of letting the server silently clamp it. Its pure launch-command↔form helpers live in
`modelCmdForm.ts`: `parseCmdFields`/`parseImageCmdFields`, the flag sets the form owns,
`specHas`/`specToggle`, `fmtCtx`/`nglDisplay`/`parseCtx`. Anything that reads component state stays
in the `.svelte`.

**A Strata model gets its own form** (`strataMode`, set when the config GET carries `strata`). It has
no llama knobs. The backend row is shown but DISABLED, holding the one Strata install whose data
dir owns the run config (`config.strata.backend`, else the first Strata row): a run config belongs
to exactly one install, and autogen refuses a llama pin on it, so there is nothing to pick. The
knobs are window (max = `StrataTrainedCtx`, 1M for Qwen4), parallel slots (`--batch`, 1 to
`config.strata.maxParallel`, placeholder = the run config's own count), target VRAM, KV type,
draft tokens, the MTP head toggle (shown only when the model has a head), prompt chunk and RAM to
keep free, plus env, unlisted and skip. **Variants** use the same list; a variant edits a `ModelVariant` whose blank fields inherit
the default tab, served as `<id>-<name>`, and both the estimate and `variantToOverride`'s Strata
branch send the RESOLVED values (variant, else default). A variant's MTP select can only say
inherit or off. The CTX readout never multiplies by slots (`estSlots` is 1): Strata's slots are
separate full-window sessions, not a shared `-c` pool, and the KV segment's detail names them
("solo + N batch slots"). The form also has the same two launch-args panes llama gets
(`LaunchArgsPanes` with `strata`). Each Auto label reads `config.strata`, the
value QM launches with today. The draft-token Auto follows the MTP toggle, because the MTP default
(3) replaces the run config's own `--spec`. The estimate sends only the Strata params. The preview
returns tokens tagged `generated` / `custom` / `runconfig` (an engine flag the run config already
had, drawn grey), with a `section` heading on the first engine token, but no `issues` and no
`ownedKnobs`: there is no Strata flag table, and the custom text goes on the `strata serve` line,
where it replaces nothing. The `strata` prop rewords the toggle hint, placeholder and footer to say
so; `customArgsOff` works as for llama. The sticky header swaps
GPU/MoE for **Slots** (expert cache slots) and **KV** type, and an unprofiled model says why its bar
is one block and that its first load will measure one. A profiled model instead names the profile's
source (`config.strata.fit`: fitted from N loads of engine X, or built-in) and the last load's
slots beside what QM predicted for it, so a drifting profile is visible without reading logs.

**The bar's Strata segments** come from `estimateSegments` in `stores/vram.ts`. The
**Expert cache** (`bg-speak`) and **Prompt chunk** (`bg-speak/45`) slices are cut out of Weights and
sit right after it. KV, Draft (the MTP head) and Compute (the engine's unreported scratch) reuse the
llama segments. An unprofiled model keeps the single Weights block, whose tooltip says QM has no VRAM
model for it. The side menu and Home get the same split without extra code:
Strata counts as `llamaSized`, so `activeEstimates` asks `/estimate?actual=true`, and the server's
Strata branch answers it.

**Checkboxes over tri-state overrides write a DELTA, never a value.** `mmap` (`"" | "on" | "off"`)
and `preserveThinking` (`null | false`) both have a generator default the user usually agrees
with — mmap follows the sizer's placement (on only where weights sit on the CPU, `--load-mode
none` otherwise), preserve-thinking is on wherever reasoning is. A binary checkbox that saves
`mmapOn ? "on" : "off"` stamps that default into the sidecar as an explicit pin, so the model
stops tracking its own placement the first time the form is opened and saved for any unrelated
reason — which is exactly how a fleet ends up mmap-on while fully GPU-resident. So the save
compares against the inherited value (`mmapInheritOn` / `variantMmapInherit`, both read from the
launch args via `noNoMmap`) and writes `""`/`null` on agreement. Two consequences: read the
inherit state through `noNoMmap`, which understands `--load-mode`, never by grepping the retired
`--no-mmap`; and keep `variantFromDefault`'s mapping keyed on `=== false`, since `null` is now a
legitimate stored value that a truthiness test would flip to `false`.
