# internal/router

## Purpose

The router is the request-routing and model-swapping core of quartermaster. It sits behind the HTTP listeners and, for every incoming request, decides whether the target model can serve now and, if not, what must be loaded or evicted first. The scheduler inside it is the single state owner that all listeners share — in this fork that shared ownership is what makes cross-port, VRAM-exclusive eviction possible (one scheduler accounting for one GPU; see Gotchas).

A deep developer tutorial lives in `design.md` (same directory) — read it for the full rationale. This file is the quick map.

## Key files

| File | Role |
|---|---|
| `router.go` | `Router` / `LocalRouter` interfaces; shared error aliases. The public surface the server consumes. |
| `base.go` | `baseRouter` — owns channels, the single `run()` loop, process lifecycle, shutdown/unload teardown, `ServeHTTP`. Implements `scheduler.Effects` so the scheduler can produce side-effects through it. |
| `group.go` | `Group` router + `groupSwapper` — eviction from static group config (`swap` / `exclusive` / `persistent`). |
| `matrix.go` | `Matrix` router + `matrixSwapper` — eviction via the cost-based set solver. |
| `matrix_solver.go` | `matrixSolver` — pure, lock-free set/cost solver (no process deps) used by `matrixSwapper`. |
| `peer.go` | `Peer` router — pure reverse proxy to remote hosts; no local processes, no scheduler. |
| `loading.go` | `loadingWriter` — streams an SSE "loading model…" placeholder to the client while a swap is in flight, as SSE **comment** frames (`: text`) so no conforming client can mistake it for model output. One of those comments, `: qm-status: …`, is machine-readable (see the wait-status frame below). |
| `loading_remarks.go` | Static list of whimsical loading-status remarks for `loadingWriter`. |
| `scheduler/scheduler.go` | The three interfaces (`Scheduler`, `Swapper`, `Effects`), the event types (`HandlerReq`, `HandlerResp`, `SwapDone`, `ServeDoneEvent`), and `New()` (selects scheduler by config; only `fifo` today). |
| `scheduler/fifo.go` | `FIFO` — the default and only `Scheduler`: queue, in-flight tracking, the request decision tree, and the idle-grace hold. |

## Important types & functions

- **`baseRouter`** (`base.go`) — the mechanism shared by `Group` and `Matrix` (both embed `*baseRouter`). Construction in `newBaseRouter` (`base.go`); the run loop in `run` (`base.go`); HTTP entry in `ServeHTTP` (`base.go`).
- **`doSwap`** (`base.go`) — the swap goroutine launched (fire-and-forget) by `StartSwap` (`base.go`). Stops the evict set in parallel, starts the target, waits for ready, then posts a `SwapDone` back into the run loop. This is the slow work kept off the run-loop goroutine.
- **`FIFO.OnRequest`** (`scheduler/fifo.go`) — the per-request decision tree: (1) unknown model → error, (2) join an in-flight swap for the same model, (3) fast-path serve if already ready and nothing to evict (queued instead if the model is at its `concurrencyLimit`: over-limit requests WAIT, they are never 429'd, and every released slot re-drains the queue. An unset limit is `max(10, slots)`, where slots is the cmd's `--parallel`/`-np` or `strata.parallel`, so a 13-slot server is not held to 10), (4) queue if it would collide with an in-flight swap, (5) queue if it would evict a still-busy process, (6) otherwise start a swap.
- **`FIFO.OnSwapDone` / `OnServeDone` / `OnUnload` / `OnShutdown`** (`scheduler/fifo.go`, `:202`, `:213`, `:261`) — the other run-loop event handlers; each re-drains the queue where appropriate.
- **`Swapper.EvictionFor`** (`scheduler/scheduler.go`) — the eviction policy: a pure function from `(target, running)` → models to stop. Implemented by `groupSwapper.EvictionFor` (`group.go`) and `matrixSwapper.EvictionFor` (`matrix.go`).
- **`Outlook`** (`scheduler/scheduler.go`, `FIFO.Outlook`, `baseRouter.Outlook`) — what a request for a model would meet right now: loaded, loading, how many ahead, what it would evict. Read only, and answered ON the run loop, so it sees one moment of the queue. It must follow `OnRequest`'s decision tree: a new reason to wait there belongs here too, or Auto (`internal/server/autoroute.go`) sends work to a machine that will queue it. The request header `X-QM-No-Loading-State` turns `loadingWriter` off, for a caller that must see a failure as a status code.
- **`scheduler.Effects`** (`scheduler/scheduler.go`) — the scheduler's only window onto the world (inspect state, start a swap, grant/error a caller, stop processes), implemented by `baseRouter`.

## Scheduling & eviction

A request enters `baseRouter.ServeHTTP`, which resolves the model ID, builds a `HandlerReq` with an **unbuffered** `Respond` channel, and hands it to the run loop. The single `run()` goroutine turns that into `Scheduler.OnRequest`, which walks the decision tree above. When a swap is needed, the scheduler records it as active, asks the `Swapper` for the evict set, and calls `Effects.StartSwap`, which launches `doSwap` in the background and returns immediately — so the run loop never blocks on a model load. When `doSwap` finishes it posts `SwapDone`; `OnSwapDone` then grants every waiter that joined that swap and re-drains the queue. In-flight requests are tracked via `trackedServe` (`base.go`), which posts a `ServeDoneEvent` when the handler returns; a swap that would evict a busy model is deferred until its in-flight count reaches zero.

**The idle-grace hold (fork).** An agent loop is a burst of requests separated by however long its
tool calls take, and *between rounds it is indistinguishable from a finished conversation*. So two
competing loops on different models used to trade the GPU every single round — one tool call each,
then a full reload — spending more on swaps than either spent generating. The hold fixes that with
two knobs that belong to opposite sides of the trade:

- **Hold window** (`holdWindowDefault`, 10s; `fifo.holdMs`, `X-QM-Hold-Ms`). When a model's last
  in-flight request drains, `OnServeDone` marks it un-evictable for one window. Sized to a *tool
  call*, not a model load: a window shorter than the real gap never fires at all, because the next
  round always arrives after it lapsed.
- **A hold does not block its own conversation** (`holdConv`, from `X-Conversation-Id`). A chat turn that
  makes a picture asks for another model while its own hold protects the chat model; without this it
  waited out its own hold. Someone else's hold, and any request still running, count as before. A hold
  armed by a second conversation, or by a lease, belongs to nobody and blocks everyone.
- **Waiter patience** (`patienceDefault`, 5min; `fifo.patienceMs`, `X-QM-Patience-Ms`). A hold is
  renewed by every round, so on its own it would let one loop keep the GPU forever. A queued request
  stops honouring holds once it has waited out its patience, preempts the incumbent, and becomes the
  incumbent itself. **Patience belongs to the waiter, not the incumbent** — only the waiter knows
  what the delay costs it, five minutes is right for a background agent and unbearable for someone
  watching a chat, and both can be queued for the same model at once. The playground stamps 60s on
  its own turns (`playgroundPatienceMs`); an unattended API client gets the 5-minute default.

Enforcement is one more queue predicate, step **(5b)** of `OnRequest` and the matching arm of
`drainQueue`, via `heldAgainst`. Requests granted per caller: `holdFor[model]` is recorded at grant
time, because `ServeDoneEvent` carries only a model ID while the window is a property of the
*request* that asked for it. Holds are released outright when the model actually stops
(`releaseHold` from `OnSwapDone`'s evict set and `OnUnload`) — protecting a process that no longer
exists would keep a queued request waiting for nothing.

**The wait-status frame.** A client waiting on a silent stream cannot tell *which* wait it is in:
its model is loading, or its model is fine and another model is holding the GPU. Only the scheduler
knows, so `loadingWriter.setStatus` publishes it as `: qm-status: waiting <pos>` / `: qm-status:
loading` — still an SSE comment, invisible to every client that does not opt in, and sent
immediately rather than through the narration ticker. The state comes from `PositionCh`: a 1-indexed
position means queued, and **0 means promoted out of the queue** (`notifyPosition`, sent from each of
`drainQueue`'s promotion paths). The playground reads it and shows "Waiting its turn"
(`streamSSE`/`streamRound` in `internal/server/turns.go`); it only appears when the loading
placeholder runs at all, so a request queued for a model that is *already resident* (concurrency
limit) still waits silently here. The playground covers the common case, a request queued inside
llama-server's own slots, from its side (`watchQueue`, `internal/server/playground.md`).

**`Effects.Wake` / `Scheduler.OnWake`.** A hold expiring is the only decision the scheduler makes on
a *wall clock* rather than on an event that arrives by itself. `Wake(d)` arms a timer on the
baseRouter that nudges a buffered-1 `wakeCh`; the run loop turns that into `OnWake`, which expires
lapsed holds and re-drains. Without it a held model would stay protected until something unrelated
happened to drain the queue. The wait requested is capped at the caller's *remaining patience*, so
the wake lands on whichever deadline comes first.

**Abandoned-swap abort.** When a request queues behind an in-flight swap whose waiters have all disconnected (`activeSwap.waiters` empty), `reapAbandonedSwaps` (`fifo.go`) calls `Effects.AbortSwap` to Stop that loading model now instead of letting it finish only to be evicted for the queued request. AbortSwap is best-effort/async (`base.go`): stopping a `StateStarting` process aborts its start, `doSwap`'s `WaitReady` returns the error, and the resulting `SwapDone` clears the swap and re-drains the queue. Reap runs from `OnRequest` (collision case), `OnCancel`, and end of `drainQueue`. Swaps with live waiters are never aborted — their caller wants that model (no priority preemption).

**VRAM-budget-aware multi-load (fork).** When `config.VramBudgetGB > 0`, `groupSwapper.EvictionFor` runs `budgetEviction` (`group.go`) *before* the static policy: the target is admitted whenever its `ModelConfig.EstVramGB` plus the resident set fits the budget, and only enough residents are evicted — least-recently-used first — to make it fit. That replaces "loading B evicts its whole exclusive group whether or not B would have fit". Four rules keep it safe: an **unknown target** estimate (0 — hand-written config, or a class the sizer doesn't model) returns `ok=false` and falls through to the legacy static policy, since admitting an unmeasured model against a budget is the case that OOMs the box; an **unknown resident** is always evicted (its footprint can't be accounted for); `persistent` groups are **charged but never evicted**; and eviction stops the moment the sum fits. The estimates come from autogen's emitted `estVramGB:` (see `internal/autogen/CLAUDE.md`), with synthetic `?ctx=` variants re-sized at mint time (`internal/server/variant.go`). Because ONE scheduler sees every group's residents, this accounting spans all listeners — the fork's cross-port eviction no longer rides on `exclusive`.

**Two pools: VRAM and RAM (fork).** `EvictionFor` first splits `running` by pool (`inRAMPool`: the model's group has `pool: ram`). A **ram-pool target** is admitted by `ramEviction` against `config.RamBudgetGB` and can only evict other ram-pool models, so loading a CPU model never touches a GPU one; without a RAM budget (or with an unknown `EstRamGB`) it falls back to `staticEviction` over the CPU residents alone. A **GPU target** runs the VRAM budget (or static policy) over the GPU residents only, so a CPU model's 0 `estVramGB` is never read as "unknown, evict"; then `ramEviction` runs on top, charging the target's offloaded RAM share and evicting ram-pool models LRU-first if RAM would overflow. RAM is charged for every resident (GPU offload spill included), but only non-persistent ram-pool members are victims. Tests: `group_ram_test.go`.

**The live VRAM ceiling (fork).** `groupSwapper.budgetEviction` no longer admits against the raw static budget: `effectiveBudgetGB` (`group.go`) tightens `vramBudgetGB` to a live VRAM ceiling supplied by the server via `LocalRouter.SetLiveVramBudget` (`router.LiveVramFn`, held in a `liveVramHolder` — a lock-free read, since this runs on every request and every queue drain). The ceiling is `vramBudgetGB − max(0, foreign − foreignFloor) − oomGuardReserveGB` — foreign *growth over an idle baseline*, not raw free VRAM, so a card legitimately full of our own well-planned models reads as healthy (`excess == 0` returns the static budget verbatim) while a game claiming 8 GB of a 24 GB card shrinks the admission budget to its true headroom instead of letting the router evict residents to make room that isn't there (where the spawn guard in `autogen.LiveOffloadArgs` would then refuse the load anyway — both models gone). The probe reports `ok=false` when no trustworthy reading exists (no telemetry, or per-process attribution that can't see our own children); a missing or untrustworthy reading is *not* a reason to fall back to the static group policy — it just leaves the static budget in force, the behaviour that shipped before the probe existed. `OnSwapStart` logs the tightening. See `internal/autogen/liveoffload.md` for the server-side guard (sampling, watchdog, refusal memo).

**LRU ordering is part of the `Swapper` contract.** `FIFO` stamps a monotonic `useTick` into `lastUse` on every grant and swap, and presents `running` to `EvictionFor` **least-recently-used first**, ties broken alphabetically (a never-served model sorts first — it is the coldest thing resident). A counter, not a clock, so tests are deterministic. Order-independent policies (the matrix solver, the legacy group policy) are unaffected; the budget policy just walks the slice front-to-back.

The **eviction policy** is decoupled from scheduling. `groupSwapper` (`group.go`) reads static group settings: same-group siblings are stopped when the group has `swap=true`; cross-group members are stopped only when the *target's* group is `exclusive`, and even then a running `persistent` group is left alone. (This deliberately preserves the legacy gotcha that loading a non-exclusive model does not evict exclusive groups.) `matrixSwapper` instead delegates to `matrixSolver.Solve` (`matrix_solver.go`), which picks the lowest-cost valid model set containing the target. For the fork's cross-port VRAM-exclusive behavior, model an `exclusive` group so loading any member evicts the others.

### Leases — work that outlives its request

`LocalRouter.Lease(modelID) (release func(), ok bool)` + `FIFO.OnLease`/`releaseInFlight`.

Everything above assumes "in flight" means "an HTTP request is open". Async video generation
(`internal/server/videojobs.go`) broke that: sd-server's job API answers the POST in milliseconds
and renders for minutes afterwards, so the model reads as idle while the GPU is fully committed,
and the next request for anything else evicts it mid-sample.

A lease is an in-flight count the caller holds explicitly. It goes through the run loop like every
other decision, increments the same counter `trackedServe` does, and is therefore honoured by
**every** rule already written against it: a swap that would evict the model is deferred, the idle
grace hold applies, and co-resident spawns see it as busy. `release` is idempotent and must be
called exactly once per successful lease; `ok` is false for a model this router does not handle
(peer-hosted) or a router that is shutting down, and the caller must not hold a release in that
case.

**A lease is also counted by `Inflight()`.** The scheduler's copy of the count gates eviction, but
it may only be read from the run loop, and everything that samples a model's business from outside
(`internal/server/vramguard.go`) calls `LocalRouter.Inflight`. That used to return the *process*
count of open `ServeHTTP` calls only, so a model three minutes into a render read as perfectly idle
and the VRAM watchdog shed it, killing the job and 404-ing the poll waiting on it. `baseRouter`
therefore mirrors lease counts in `leases` (guarded by `leaseMu`) and folds them into `Inflight()`.
Anything new that asks "may I disturb this model" should ask `Inflight()`, not the process.

**A lease does NOT refresh process TTL.** TTL lives in `internal/process` and only `p.ServeHTTP`
touches `lastUse`, so a lease alone would keep the scheduler happy while the process idled itself
out from under the render. The video watcher's real upstream poll is what keeps TTL away; anything
else taking a long lease needs its own keepalive.

## Gotchas / conventions

- **One scheduler, shared by all listeners.** The architectural invariant of this fork: there must be exactly one `run()` loop / scheduler instance, and every HTTP listener routes through it. Two scheduler instances = two independent VRAM accountings = collisions on the single GPU. Never instantiate per-listener routers. (See the fork goal in the repo `CLAUDE.md`.)
- **No locks in the scheduler.** Every `Scheduler` and `Effects` method runs on the single `run()` goroutine, serialized by the channel `select`. Scheduler state is plain maps/slices touched only from these callbacks — do **not** mutate scheduler state from a spawned goroutine. Slow work goes to `Effects.StartSwap` and comes back as a `SwapDone` event.
- **Live config reload (`ApplyConfig`).** `baseRouter.config` and `baseRouter.processes` are `atomic.Pointer`s (read lock-free via `cfg()`/`procs()`), NOT frozen at construction. `LocalRouter.ApplyConfig(newCfg)` funnels a config swap through the run loop (`applyConfigCh` → `handleApplyConfig`) so it serialises with every scheduling decision: it validates via the concrete router's `plan(cfg)` closure first (bad config = clean no-op), then diffs the process set (retunes kept models via `process.SetConfig` for their next spawn, `makeProcess`+`applyHooks` for added ones, async `Stop` for removed ones), swaps both pointers COW, and calls `Scheduler.ApplyConfig` (planner + per-model limits/image set, preserving in-flight state). Running upstreams are never torn down — a changed model's new launch args apply on its next load. This retires the old destructive `server.New`+`Shutdown` reload. Concrete routers (`Group`/`Matrix`) supply `plan` + `makeProcess` right after `newBaseRouter`.
- **The hold is currently granted per request, not per outcome.** Any request that drains grants
  its model a window, including the last round of a loop and a one-shot chat turn — so a model can
  sit protected for 10s after the work is genuinely over, and a user switching models in the UI can
  wait it out. The playground already suppresses it for turns that offer no tools
  (`X-QM-Hold-Ms: 0`, `streamSSE`), which cannot loop by construction. The general fix is to gate
  the hold on `finish_reason == "tool_calls"` from the response tee; not built yet.
- **`Swapper.EvictionFor` must be pure** — no logging, no mutation, called many times per request (once per request and again for every queued request on each drain). Log only in `OnSwapStart`, which fires exactly once per real swap.
- **The `GrantServe` boolean contract.** The caller's `Respond` channel is unbuffered, so a successful send proves the caller is still there and took the handler. Only increment `inFlight` when `GrantServe` returns true — a false return means the caller left, no `ServeDoneEvent` will arrive, and incrementing would strand the counter and permanently block future evictions.
- **Two contexts in `baseRouter`.** `shutdownCtx` governs request machinery (stop granting / reject callers); `procCtx` governs process lifetime and is cancelled only *after* graceful `Stop()` reaps children. Don't conflate them.
- **The loading placeholder must never emit `data:`.** It exists to hold the connection open
  while a model loads; SSE comments do that and every conforming parser drops them. It used to send
  synthetic `reasoning_content` deltas, which prepended fabricated reasoning to the assistant
  message and carried none of the chunk fields a strict client expects. Progress goes beside the
  stream, not inside it.
- **`ServeHTTP` snapshots residency before queuing.** `isModelReady` is read *before* the request
  goes to `handlerCh` — after that the run loop can load the model out from under the read. It
  feeds both the loading placeholder and the `X-QM-Model-Loaded` header, which report the state the
  request arrived to. `X-QM-Model`/`X-QM-Model-Loaded` are set before the placeholder flushes the
  header; `X-QM-Wait-Ms` is set at grant time, so it lands only when no placeholder ran.
- **`Peer` is the odd one out** — it has no scheduler, no processes, and no `run()` loop; it is a plain reverse proxy and only implements `Router`, not `LocalRouter`.

## Connections

- **Depends on** `internal/config` (router/scheduler/group/matrix settings, model configs), `internal/process` (the managed OS processes it starts/stops), `internal/logmon` (logging), and `internal/shared` (request context, errors). The live-VRAM data source (`internal/perf`) feeds the fork's offload calculations and informs eviction decisions.
- **Called by** `internal/server` — the server constructs the concrete router (`NewGroup` / `NewMatrix` / `NewPeer`) and dispatches every listener's requests into the shared router's `ServeHTTP`.
