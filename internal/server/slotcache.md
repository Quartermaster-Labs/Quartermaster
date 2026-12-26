# internal/server — slot KV cache (fork)

`slotcache*.go` + `kvcacheapi.go`. Persists a llama-server **slot's KV** to disk so an expensive
prefill isn't thrown away when a live slot is reused. A model serves `--parallel N` slots (N=1 by
default); any new request can evict a resident conversation. This subsystem snapshots the KV before
it's lost and restores it — instead of reprefilling — when that conversation, or one sharing its
preamble, returns.

| File | Role |
|---|---|
| `slotcache.go` | The state machine: `middleware`, `onSwitch`, `restoreOnLoad`, `saveOnEvict`, `ensurePreambleSeed`, `synthPrefill`, plus the `/slots` HTTP calls. |
| `slotcache_anchor.go` | How a request becomes a cache key: `sessionAnchor` (conversation id + stable system+tools preamble), `normalizeTimestamps`, `preambleHash`/`preambleKey`. |
| `slotcache_disk.go` | Snapshot-directory layout and the pruning passes: `fileName`/`splitFileName`, `expireIdle` (unused for `maxIdleDays`), `enforceCaps` (LRU by mtime), `prunePreambleFiles`, `dropStalePreambles`, `bestSeed`. Guarded by `diskMu`. |
| `slotcache_slots.go` | Multi-slot mechanics: `sk`/`modelOf`/`slotIndexOf` (bookkeeping keys), `slotCount` (reads `-np/--parallel` off the configured cmd), `slotStates` (one `GET /slots` scrape), `acquire` (conversation → slot assignment) and `pinSlot` (`id_slot` body injection). |
| `slotcache_stats.go` | Observability: `kvCounters`, the `kvEvent` ring (each event carries a `Seq` and, for loads, an `Outcome`), the pending-confirm queue (`pushAwait`/`confirmReuse`/`dropAwait`/`setOutcome`) pairing a restore with llama-server's reported reuse, and the `stats()` snapshot. Own `statsMu`. |
| `kvcacheapi.go` | `GET /api/kvcache` — the monitoring snapshot (counters, recent events, on-disk files) for the Observe → KV Cache tab. |

## When it's active

Two gates: `cfg.SlotCache.Enable` (global, emitted on unless Settings turned it off; `dir`/`minSaveTokens`/`maxDiskGB`/`maxSessions`/`maxIdleDays`) **and**
per-model `participates(model)`, true only when the model's cmd carries `--slot-save-path`.
Non-participating models are left alone; a disabled cache is a branchless no-op middleware.

**Strata participates too** (`mc.Strata.SlotSavePath`, written into its derived run config as
`slot_save_path`): its server speaks the same `/slots` API, single slot, and every Strata model is
treated as recurrent (exact restores only). See `internal/autogen/strata.md`, Saved conversations.
A batched Strata model (`strata.parallel` > 1) does NOT participate (`StrataConfig.SavesSlots`): the
engine 501s save/restore there, and since its cmd carries no `--parallel`, `slotSlots` would give it a
single gate and serialize every concurrent request.

**Per-model is OPT-IN.** autogen emits `--slot-save-path` only for `override.slotCache: true`
(`generate_cmd.go`). That one switch is enough: `settings.slotCache.enable` unset reads as on, and
an explicit off in Settings overrules every model (the editor then says so under the switch).
Per-model used to default on, which meant flipping one dashboard toggle started strewing
conversation snapshots and (worse, because they are minted unprompted and cap-exempt) preamble
caches across every model in the fleet.

**Preamble caches gate separately.** `preambleOK(model)` (wired in `server.go`, checked at the top
of `ensurePreambleSeed`) is `cfg.SlotCache.PreambleCaches` (fleet-wide, nil => on) AND the model's
`slotCachePreamble` config key (nil => on; autogen emits it only in the false case). Off means
neither mint nor restore of a preamble file, with conversation save/restore untouched. The split
exists because the two halves cost differently: a session snapshot is written only for a
conversation the user actually ran and is LRU-pruned by `enforceCaps`, while a preamble cache is
minted by a synthetic prefill on an agent's FIRST request and is exempt from that cap.

**Wiring.** `slotCache.middleware` sits in the model-dispatch chain. Cross-swap persistence also
needs two router process hooks: **pre-stop → `saveOnEvict`** and **post-start → `restoreOnLoad`**
(after Ready, before the triggering request is served). Without those hooks the cold path is dead —
if restore never fires, check they're called.

## Two file categories

1. **Conversation snapshots** — `model__<key>.bin` (+ a `.meta` preamble sidecar), one per chat.
   Keyed by `sessionAnchor`: the `X-Conversation-Id` header if sent (preferred — survives
   compaction, no opening collisions), else `sha256(firstSystem + firstUser)`. LRU-bounded by
   `enforceCaps`.
2. **Preamble caches** — `model__preamble_<hash>.bin`: one system+tools-only KV per
   `(model, preamble)`, i.e. per agent/environment, seeding *every* cold/warm load sharing that
   preamble. `hash = sha256("preamble\x00"+preamble)[:16]`,
   `preamble = system + "\x00tools\x00" + toolsJSON`. Differentiation is **purely content** —
   identical bytes share one file, whatever harness sent them.

## Save path (conversation snapshots)

- **WARM** (`onSwitch`, model loaded): a new conversation arrives → save the outgoing one if it's
  worth it, restore the incoming one if it's on disk.
- **COLD** (`saveOnEvict`): evicting A to load B kills A's process with no A request to trigger a
  save — the pre-stop hook snapshots it.

"Worth saving" = live KV ≥ `minSaveTokens`. **Cost is the only gate** on WHAT is saved, with no
turn-count gate: a single-turn chat with a long answer is still expensive to reprefill.

**WHEN it saves is gated separately** (`worthSavingOn`), on the `process.StopReason` the router
tags the teardown with. A snapshot is multi-gigabyte and sits on the critical path, so it only
runs for teardowns nobody is waiting through:

| Reason | Saves | Why |
|---|---|---|
| `StopTTL` | yes | The model went idle on its own; nobody is watching, and the next request for it is a cold load the snapshot turns into a restore. |
| `StopEvict` | yes | The model did not choose to leave. This is the **hand-off** case this cache exists for: two people sharing one GPU, each evicting the other's model between turns. Seconds of snapshot against a full cold reprefill on the way back. The VRAM guard's unload (`vramguard.go`) is tagged `StopEvict` too, via `UnloadWithReason`: other GPU apps pushed the model out, and its user never asked. |
| `StopShutdown` | yes | An app restart (update, rebuild) is the most routine way a loaded model dies, and every chat comes back after it. Runs inside the 30 s shutdown budget; a large snapshot takes ~15-25 s, so a restart with a long in-flight generation can run out of budget, and the next restore of that file fails with an `error` and reprefills. |
| `StopManual` | no | The operator pressed Unload and is watching the model refuse to go away. |
| `StopConfig` | no | The model is gone from the config; nothing will read the snapshot. |

The split is "will this model be wanted again without anyone asking". A swap, a TTL expiry, a VRAM
shed and a restart all end with the model coming back; an Unload and a config removal do not.

When a save is skipped the bookkeeping still runs: pending restores are resolved (`dropAwait`) and
the model's occupants are forgotten (`dropOccupants`), because the slots die with the process
either way. Every conversation lost that way, and every one under `minSaveTokens`, is recorded as a
`save-skip` event with the reason, so the next load's full prefill has a visible cause.

## Restore / seed path (preamble caches + Tier-1)

On a load with no exact conversation file, warm (`onSwitch`) and cold (`restoreOnLoad`) try, in
order:

1. **`ensurePreambleSeed`** — restore this agent's `preamble_<hash>.bin` (`preamble-hit`), else
   **mint** it: `synthPrefill` POSTs a system+tools-only `max_tokens:1` chat (llama-server can only
   save the *whole* live slot, so a clean preamble-only KV needs a synthetic prefill while the slot
   is safe to clobber), then saves the resident KV (`preamble-mint`). Gated on a non-empty system
   prompt **and** `len(preamble) ≥ seedMinPrefixBytes` (2 KB).
2. **`bestSeed`** (Tier-1 fallback) — a prior session sharing a ≥2 KB leading preamble prefix,
   chosen to **minimize over-restore**: tail-free preamble caches first, then longest shared prefix,
   then smallest `.bin`. Over-restore (a sibling conversation whose tail diverges) is wasted I/O on
   plain attention and *harmful* on hybrid/recurrent — un-rewindable layers emit `non-consecutive
   token position N after M` plus a full reprocess. Recurrent/hybrid models skip the cache entirely;
   see `seedSkip` below (their exact restore still runs).

After any restore, `awaitConfirm[model]` is set; the **next** request's upstream `cached_tokens`
(`confirmReuse`, from the metrics monitor) is the proof the KV was actually reused (`confirm` /
`confirm-miss`), not merely loaded.

**A load is not a hit.** Every op that reads KV off disk carries an `Outcome` on its ring event:
`pending` the moment it is queued for confirmation, then `reused` / `no-reuse` when the request
lands, or `unconfirmed` if the process died first (`dropAwait`, from the pre-stop hook — otherwise
the next process's first request would confirm the dead one's restore). The queue entries carry the
event `Seq`, so the confirmation resolves *the row the user is looking at*, not just a counter. The
KV Cache tab paints those rows by outcome — amber while pending, green only on `reused` — and the
proxy log spells it out (`restore-hit ... - awaiting reuse confirmation`, with `confirm` /
`confirm-miss` promoted to INFO so the log carries the whole story). This exists because upstream
can load a 3.5 GB state whose token list matches the request exactly (llama-server logging
`f_keep = 1.000`) and still reprefill all 97k tokens; a green "hit" recorded at read time claimed a
win that never happened, for the three minutes it took the prefill to finish.

## Pruning (four mechanisms)

mtime means **last use**: `save` writes it and `restore` touches it, so a chat restored daily never
looks old.

- **`expireIdle`** — deletes every `.bin` (preamble caches included) plus sidecars whose mtime is
  older than `maxIdleDays` (default 7). Runs at startup and at the top of every `enforceCaps`.
- **`enforceCaps`** — LRU by mtime within `maxDiskGB` / `maxSessions`. Preamble caches are
  **exempt** (sticky shared seeds).
- **`prunePreambleFiles`** — backstop: keep the newest `maxPreambleGenerations` (3) per model.
- **`dropStalePreambles`** — on mint, delete a prior preamble that is the **same agent apart from a
  small dynamic span** (`supersedesPreamble`: shared prefix + suffix, non-matching middle ≤
  `preambleDynDeltaMax` 512 B). Catches a daily date bump without nuking a different agent sharing
  identical tools. It needs the full preamble in `.meta`, so preamble sidecars are stored
  **uncapped** (conversation `.meta` stays capped at `metaMaxBytes`).

## Logging

Every `record()` event is mirrored into the proxy log by `logEvent` (`slotcache_stats.go`):
every op that decides whether a turn prefills in full is INFO: `save`, the loads (`restore-hit` /
`restore-seed` / `preamble-hit` / `preamble-mint`), the `confirm` / `confirm-miss` that settle them,
and the misses (`miss`, `save-skip`, `recurrent-skip-seed`, `recurrent-skip-shorter`, `preamble-warm`), each
suffixed with what it costs ("no saved KV, full prefill"). The warm path records a `miss` too when
it has neither a snapshot nor a preamble to seed; it used to record nothing. A load line is explicitly marked
`- awaiting reuse confirmation`: on its own it reports a file read, and the confirm line a few
seconds (or minutes) later is the one that says whether it was worth anything. `error` events are
skipped there — the call sites already Warn with the cause, so logging them twice would just
duplicate.

## Gotchas

- **A swap is paid before upstream answers, so a rejected request still costs one.** `onSwitch`
  saves the resident chat and restores the request's conversation before forwarding; if upstream
  then refuses the request (a 403, a bad body) the swap was pure waste, and the next turn swaps
  back. Seen 2026-11: llama-server's `--cors-origins localhost` 403'd every browser-direct request
  from a phone (the proxy forwarded its Origin, now stripped in `internal/process`), and the chat
  title was such a request, retried after every turn. Side asks about a chat (summary, title) go
  through `/api/chats/compact` under the chat's own conversation id for this reason
  (`turnscompact.go`). A per-chat value re-rendered near the top of the prompt (the playground's
  date line, now frozen per chat) voids reuse the same way, without any swap at all.

- **A request with no conversation anchor still runs in a slot.** A raw `/v1/completions` prompt
  (or a chat body with no user message) gets no key from `sessionAnchor`, but llama-server runs it
  in a slot all the same and overwrites that slot's KV. Passing it straight through left the
  occupant on record pointing at the chat the slot used to hold, so the next switch saved the slot
  under the chat's key. Seen 2026-12: a 21k-token benchmark prompt landed in a 7k-token playground
  chat's file. `serveUnanchored` now sends such requests (POSTs on a slot-running route, see
  `runsInSlot`) through `onSwitch` under a throwaway `anon:` key: the outgoing chat is saved first
  if it is worth it, the slot gate is held across the run, the request is pinned on multi-slot
  models, and `vacate` leaves the slot EMPTY afterwards so nothing saves or restores its contents.
  Cold requests pass through: the load they trigger starts with every slot empty.
- **A snapshot is readable only by a launch with the same memory layout.** llama-server rejects a
  restore (HTTP 400, `Unable to restore slot: ... invalid slot save file`) when the file came from
  a process with a different layout. Seen 2026-12 on Qwen4-35B-A3B: a file written with MTP on
  carries an appended draft-model section (`save_slot_dr: appended the draft state`), and a
  `--spec-type none` launch fails it with `state_read_data: mismatched layer count (0 instead of
  40)`. KV type and backend build changes do the same. `restore` deletes a file on a 400, since it
  fails identically on every load and each attempt reads the whole file first; transport errors
  and timeouts keep it.
- **We mutate the forwarded prompt (timestamp normalization).** `sessionAnchor` strips time-of-day
  from ISO datetimes in the **system prompt** (`normalizeTimestamps`/`isoTimeOfDay`) and rewrites
  the re-attached body, so upstream sees the date-only form. Otherwise an agent stamping the wall
  clock into its preamble re-mints a multi-hundred-MB preamble KV every run. **System prompt
  only** — user messages keep their timestamps, bare dates are untouched. Always on when the slot
  cache participates. This is *not* the same as `promptcanon.go`, which is always-on for every chat
  request regardless of participation (see [`http-core.md`](http-core.md)).
- **We own the slot mapping.** On a multi-slot model llama-server would otherwise pick the slot
  itself (longest common prefix) and never tell us, while our save/restore has to name one
  (`POST /slots/<id>?action=`). So `acquire` assigns the slot — sticky to the conversation, then any
  free slot, then LRU **skipping slots mid-generation**, then plain LRU — claims it under `stateMu`
  before any I/O, and `pinSlot` writes `id_slot` into the forwarded body so upstream honours it.
  Bookkeeping keys are `model` for slot 0 and `model#N` above it, so single-slot models key exactly
  as before. Caveat: a route that re-parses the body into fresh params (Anthropic `/v1/messages`)
  can drop `id_slot`, degrading the pin to a hint — visible as confirm-miss, never a wrong answer.
- **A restore is only worth what the next request does with it.** llama-server serves a slot's
  queue in arrival order, so a restore that isn't atomic with the request it was made for is simply
  overwritten by whatever else was already queued onto that slot — we pay the restore and still
  reprefill from zero (`restore-hit` immediately followed by `confirm-miss ... 0 reused`). With one
  slot and two conversations alternating on it that was a coin flip. So the slot gate is taken
  inside `onSwitch` and released by `middleware` only **after the forwarded request has been
  served**, moving the queueing from llama-server into the proxy. It is taken even when the
  conversation is already resident (`same`), because being resident is exactly what the next
  arrival would overwrite. Warm path only: on the cold path the forwarded request drives the load
  and its post-start hook (`restoreSlotOnLoad`) needs the same gate.
- **Three locks.** `stateMu` guards bookkeeping maps and is never held across I/O; `slotMu` is
  **per model slot** (`lockSlot`) so a multi-GB save on slot 0 can't block a request landing on
  slot 1; `diskMu` serializes
  directory-wide prune passes. Lock order `slotMu` → `stateMu`, `slotMu` → `diskMu`; `statsMu`
  nests into none. A single global lock here made a multi-GB save for model A block every other
  model — regression test `TestSlotCache_SaveDoesNotBlockOtherModels`.
- **The slot gate is a channel, not a mutex**, because every caller but one must be able to give
  up. `lockSlotCtx` (request path) abandons the wait when the client disconnects rather than being
  handed a slot nobody wants; `lockSlotWait` bounds BOTH process hooks — the pre-stop save and the
  post-start restore — at `hookLockWait` (10s). Both hooks run on the process's OWN event loop
  (`postStart` fires there before any `WaitReady` caller is woken), and the request holding the
  gate is usually waiting on that very loop, so an unbounded wait pins the two against each other
  and the model never becomes usable again. A skipped save/restore costs one reprefill (logged as
  `error: evict-save busy` / `load-restore busy`); a deadlock costs the model until restart.
- **Warm path means READY, not "not stopped".** `running()` is `Server.runningProxies`, which
  filters to `StateReady` on purpose. `RunningModels()` also reports `StateStarting`; treating a
  starting model as warm made the request take the gate and then wait for a ready signal that the
  post-start restore — blocked on that same gate — could never emit. A model that is still loading
  belongs on the cold path (`markPendingRestore` + `restoreOnLoad`).
- **Stats lock.** `record()` uses `statsMu` so it is callable inside any `stateMu`/`slotMu` section
  without reentrancy.
- **Cold mint template mismatch.** `synthPrefill` always mints via OpenAI `/v1/chat/completions`; a
  harness on a different upstream template (Anthropic `/v1/messages`) may tokenize differently →
  `confirm-miss`, no correctness harm. Upgrade path: mint via the request's own endpoint.
- **Anthropic system.** `sessionAnchor` falls back to the top-level `"system"` field when there is
  no system-role message.
- **Recurrent / hybrid: `seedSkip`** — save and **exact** conversation restore run normally; only
  the **partial-prefix** paths (preamble mint/seed, `bestSeed`) are skipped. Measured on
  Qwen3.8-27B (GatedDeltaNet/SSM hybrid, backend b10483): a cross-process exact restore after a
  process kill reused **19,757 of 19,782 tokens**, prefill **34,444 ms → 349 ms**. The reason the
  two cases differ: a rolling recurrent state is a running total, not a per-token list, so it can
  only be *continued forward* from the exact position it was saved at. Appending a new turn needs
  no rewind, so it works; any partial seed ends mid-conversation and would need a trim, which the
  state cannot do (it surfaces as `non-consecutive token position N after M` + a full reprocess —
  llama.cpp #21831). The earlier "recurrent reuses 0 tokens" measurement was an artifact of
  resending an *identical* prompt, which forces a one-token rewind to produce logits.
  Detection: `newSlotCache`'s `recurrent` predicate reads the gguf
  (`autogen.ReadGgufMetadataCached`) and treats `FullAttnInterval > 0` as recurrent. **SWA (Gemma)
  and plain attention are NOT gated at all.** The `slotCache.recurrentSeeds: true`
  config key re-enables the seed paths, to re-test them on a newer backend. Repro: `scripts/kvcache_probe.py append` (the correct test —
  turn 1 cold, turn 2 warm append, kill, turn 3 append after restore); `swap` resends an identical
  prompt and will always look like a miss on these archs. The *in-RAM same-process* checkpoint path
  is separate and already on (`internal/autogen/sizing.md`, `--ctx-checkpoints 2`).
- **Backwards conversations: `staleRestore`** — on a recurrent arch, a restore is skipped when the
  incoming request's forwarded body is **smaller** than the one that produced the snapshot
  (`recurrent-skip-shorter`). The saved state then runs past the incoming prompt, so serving it
  needs a rewind: 0 reuse, and we still pay a multi-hundred-MB read. Real conversations only grow,
  so this fires on history edits, rewinds, compaction, and probe re-runs. The comparison is
  **bytes, not tokens** — `save` writes the size to a `.len` sidecar beside the `.bin`/`.meta` (and
  `enforceCaps`/`prunePreambleFiles` delete it alongside). Bytes are exact for the question asked:
  for one conversation key the body length is monotonic, so shorter body ⇒ shorter prompt. A token
  *estimate* cannot do this — the case that motivated the check was a 40-token gap on a 32k prompt.
  Fails safe: `>=` always restores, and a missing/unparsable `.len` (files from an older build)
  restores. Plain attention is never gated — it trims happily and benefits from the partial hit.
  A skip also **deletes** the snapshot (`dropSnapshot`, warm and cold path alike): the conversation
  has gone backwards past it and only grows from there, so the file can never serve it again and
  would otherwise hold several GB of the byte cap until LRU reached it. The usual trigger is
  playground compaction, which replaces the history's head with a summary.
- **Warm-slot skip (`preamble-warm`).** `onSwitch` does NOT restore the disk preamble when the slot
  already holds that exact preamble live — that would clobber valid live state, and skipping lets
  upstream reuse the prefix natively. The disk preamble earns its keep on a genuinely cold load,
  **plain-attention models only** (`seedSkip`).
