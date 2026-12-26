# internal/process

## Purpose

Manages the lifecycle of a single upstream llama.cpp subprocess: spawning it with the configured command, health-checking it to readiness, reverse-proxying HTTP traffic to it, and tearing it down (on idle TTL, explicit stop, or app shutdown). Each model instance is backed by one `ProcessCommand`.

## Key files

| File | Role |
|---|---|
| `process.go` | `Process` interface and `ProcessState` enum (the public contract). |
| `process_command.go` | `ProcessCommand` implementation — the single-writer state machine, spawn, health check, reverse proxy, stop/kill, TTL. |
| `runtime_unix.go` | (`//go:build !windows`) Per-process teardown via process-group signals (`Setpgid`, SIGTERM/SIGKILL to `-pid`). |
| `runtime_windows.go` | (`//go:build windows`) Per-process teardown via `taskkill /t` (and `/f`); sets `CREATE_NO_WINDOW`. |
| `libpath_unix.go` / `libpath_windows.go` | (`!windows` / `windows`) `exeLibEnv` — puts the backend exe's own dir on `LD_LIBRARY_PATH` at spawn so self-contained bundles' transitive .so deps resolve (no-op on Windows, whose loader already searches the exe's dir). |
| `treecleanup_other.go` | (`//go:build !windows`) `SetupTreeCleanup` no-op — orphan cleanup handled by process groups. |
| `treecleanup_windows.go` | (`//go:build windows`) `SetupTreeCleanup` assigns the process to a Job Object with `KILL_ON_JOB_CLOSE` (plus `BREAKAWAY_OK`) so children die with quartermaster. |

## Important types & functions

- **`Process` interface** (`process.go`) — `Run`, `WaitReady`, `Stop`, `State`, `ServeHTTP`, `Logger`. `ProcessState` values: `Stopped`, `Starting`, `Ready`, `Stopping`, `Shutdown` (`process.go`).
- **`ProcessCommand` struct** (`process_command.go`) — holds `id`, `config config.ModelConfig`, `parentCtx`, loggers, request channels, and atomics: `state`, `handler` (reverse-proxy handler), `lastUse`, `inflight`.
- **`New`** (`process_command.go`) — constructs a `ProcessCommand` and launches the `run()` goroutine.
- **`run`** (`process_command.go`) — the single-writer goroutine owning all mutable lifecycle state. Every public method is a thin client that sends on `runCh`/`stopCh`/`waitReadyCh` and waits for a response, serializing all transitions through one point. Handles parent-context shutdown, unexpected upstream exit (`cmdDone`), WaitReady queueing, Run/start, and Stop.
- **`doStart`** (`process_command.go`) — builds the argv via `SanitizedCommand`, constructs the reverse proxy + transport, execs the command (`exec.CommandContext`, `process_command.go`), then polls the health endpoint until ready. Returns a `startResult`. Runs in its own goroutine so an in-flight start can be aborted by a Stop or `parentCtx` cancellation.
- **Health check** (`process_command.go`) — if `CheckEndpoint == "none"`, skips checking; otherwise waits 250ms, then polls `CheckEndpoint` through the reverse proxy once per second until HTTP 200 or `healthCheckTimeout` deadline. Early-exits on start-context cancel (`ErrStartAborted`) or premature upstream exit.
- **TTL handling** (`process_command.go`) — when `config.UnloadAfter > 0`, a goroutine started on entry to `StateReady` ticks every second and calls `Stop` once the process has been idle (zero `inflight`, `lastUse` older than the TTL) for `UnloadAfter` seconds. Self-terminates when state leaves `StateReady`.
- **`sendStopSignal`** (`process_command.go`) — runs the configured `CmdStop` (with `${PID}` substituted) if set, else calls `terminateProcessTree` (SIGTERM group / `taskkill /t`).
- **`killProcess`** (`process_command.go`) — sends the graceful stop signal directly (not via context cancel, to avoid capping the grace period at `cmd.WaitDelay`), waits up to `gracefulTimeout`, then escalates to `killProcessTree` (SIGKILL group / `taskkill /f /t`), and finally waits on `cmdDone`.
- **`ServeHTTP`** (`process_command.go`) — atomically loads the handler (503 `quartermaster-error` if not ready), increments `inflight`, forwards, and records `lastUse` for TTL.

## Lifecycle

1. **Spawn** — `Run(timeout)` triggers `run()` (only valid from `StateStopped`) → `StateStarting`. `doStart` sanitizes the command into argv, sets up the reverse proxy, and `cmd.Start()`s the upstream with platform proc attributes.
2. **Health** — `doStart` polls `CheckEndpoint` until 200 (or skips when `"none"`). Success latches `cmd`/`handler`, transitions to `StateReady`, and wakes any `WaitReady` callers. Failure or abort returns to `StateStopped`.
3. **Serve** — while `StateReady`, `ServeHTTP` proxies requests to the upstream and tracks `inflight`/`lastUse`.
4. **TTL / evict** — the optional TTL goroutine calls `Stop` after idle timeout; the router/scheduler may also call `Stop` to evict for another model. An unexpected upstream exit (`cmdDone`) drops back to `StateStopped` and unblocks the parked `Run` caller.
5. **Stop / cleanup** — `Stop` → `StateStopping` → `killProcess` (graceful signal, grace period, force-kill the tree, wait for `cmdDone`) → `StateStopped`. `parentCtx` cancellation forces `StateShutdown` and a permanent goroutine exit.

## Gotchas / conventions

- **Build tags.** `runtime_unix.go`/`treecleanup_other.go` are `!windows`; `runtime_windows.go`/`treecleanup_windows.go` are `windows`. `setProcAttributes`, `terminateProcessTree`, `killProcessTree`, `SetupTreeCleanup`, and `exeLibEnv` each have one definition per platform — keep the signatures identical across both.
- **Backend .so resolution (unix).** Self-contained bundles (llama.cpp Vulkan/ROCm tarballs) use `RUNPATH=$ORIGIN`, which covers only DIRECT deps; transitive ones (e.g. `libllama-server-impl.so` → `libllama-common.so.0`) fail with "error while loading shared libraries" unless a system ldconfig entry exists. `doStart` therefore prepends the resolved exe's directory to `LD_LIBRARY_PATH` (`DYLD_LIBRARY_PATH` on darwin) via `exeLibEnv`, skipping the loader's default dirs (`/usr/bin`, `/usr/lib`, ...) so system-installed backends keep their current resolution. This is the in-app twin of the Windows `peimports` early-exit hint — both exist because a missing runtime dependency is the #1 backend-install failure and the default error message blames nothing.
- **Process-tree cleanup differs by OS.** Unix puts the child in its own process group (`Setpgid`) and signals `-pid` to reap forked grandchildren. Windows has no process groups, so it shells out to `taskkill /t` (graceful) / `taskkill /f /t` (force). Additionally, `SetupTreeCleanup` on Windows uses a Job Object (`KILL_ON_JOB_CLOSE`) as a parent-side backstop so all children die if quartermaster crashes; on Unix it is a no-op.
- **The job is `BREAKAWAY_OK`, and the self-updater is why.** Job membership is inherited, and `KILL_ON_JOB_CLOSE` does not care that a child is a whole new quartermaster: the updater's relaunch (`internal/update`, `Spawn`) joined this job and was killed the instant the outgoing process exited, so an update looked exactly like the app quitting. `BREAKAWAY_OK` changes nothing about a normal spawn (a backend still lands in the job and is still reaped): it only makes `CREATE_BREAKAWAY_FROM_JOB` legal for the caller that asks for it.
- **`cmd.WaitDelay`** (default `cmdWaitDelay` = 10s) is the backstop that force-closes inherited stdout/stderr pipes after the process exits, so `cmd.Wait()` returns even when a forked grandchild holds the pipes open (the "v219 hang" bug). `killProcess` deliberately signals directly rather than cancelling the context so this delay is measured from process exit, not from the stop request.
- **Command sanitization.** Argv comes from `config.ModelConfig.SanitizedCommand()` → shlex split → `[]string` argv (no shell). `CmdStop` is sanitized the same way via `config.SanitizeCommand` after `${PID}` substitution.
- **Health check polling** waits 250ms before the first probe, then probes once per second through the reverse proxy until 200 or the deadline. `CheckEndpoint == "none"` disables it entirely.
- **Single-writer invariant.** Only `run()` mutates lifecycle state. `state` and `handler` are atomics solely so `State()`/`ServeHTTP` can read them concurrently without taking the writer's path. Don't mutate them elsewhere.

## Connections

- **Depends on `internal/config`** — a `ProcessCommand` is built from a `config.ModelConfig` (`Proxy`, `Cmd`/`SanitizedCommand`, `CmdStop`, `CheckEndpoint`, `Timeouts`, `Env`, `UnloadAfter`). Uses `logmon.Monitor` for process and proxy logging and emits `shared.ProcessStateChangeEvent` on transitions.
- **Called by the router/scheduler** (`internal/router`, `internal/router/scheduler`) — the scheduler owns the set of `Process` instances and drives `Run`/`WaitReady`/`Stop`/`ServeHTTP`, including eviction.

## Fork notes (quartermaster)

**Live config swap + launched-args readout.** `config` is an `atomic.Pointer[ModelConfig]` (`liveConfig`), read once per use via `p.cfg()`. `SetConfig` swaps it for a hot reload; a running upstream keeps serving under the config it spawned with, and the new command/flags take effect on the next `doStart`. `LaunchedCmd()` returns the ACTUAL argv the live process spawned with (`launchedArgs`, set on `StateReady`, cleared on teardown) — what it's really serving under, which differs from `cfg()` after a `SetConfig` or a spawn-time offload rewrite. Surfaced up through `router.LaunchedCmd` → `modelStatus.runningCmd` so the UI shows the running args, not the pending config.

**A premature exit names the missing DLL.** On Windows a backend whose import
graph is incomplete exits with STATUS_DLL_NOT_FOUND before running any of its own
code — no stdout, no stderr, nothing in the process log — so `upstream command
exited prematurely` was the entire diagnosis, and it blamed the model rather than
the packaging. `prematureExit` now runs `peimports.Hint` on the resolved argv[0]
and appends what is missing ("needs the AMD ROCm/HIP runtime next to the
executable or on PATH"). It costs one header walk on a path that has already
failed, and returns "" for a healthy binary, a non-PE (every Linux backend), or a
process that died for any other reason — so an OOM or a bad flag still reads the
way it did before.

**`LastFailure()`** keeps the last failed load or crash until the next start, for
the dashboard's banner. Written by `run()` BEFORE the state change it explains, so
a "stopped" listener can already read it. A stop or a cancelled load is never one.
A crash takes the NEWEST error line (`lastReason`), a failed load the first.

**...and otherwise the backend's own error line** (`exittail.go`). Each launch
tees stdout/stderr into a fresh 16 KiB `exitTail`; when no DLL/missing-component
hint applies, `prematureExit` appends `tail.reason()`: the FIRST error-looking
line in the tail (failures cascade, so the last line is the least specific),
else the last line. Per-launch on purpose: `processLogger` survives restarts, so
its history would report an earlier run's error as this one's. Reason: the line
otherwise lived only in the upstream log, an admin route a remote dashboard gets
403 on, so a nonexistent `--chat-template-file` surfaced as "unspecific error:
upstream command exited prematurely" on every request. The line reaches the
client's 500 body, same as the existing hints.

**Voices path rewrite is engine-specific.** The proxy `Director` maps `/v1/audio/voices[/{name}]` → `/v1/voices[/{name}]` for qwentts.cpp, whose tts-server hosts voices there. `rewritesVoicesPath(args)` suppresses it when argv carries `--model-path` (mmwillet/TTS.cpp) — that engine ships a binary with the *same name* but serves `/v1/audio/voices` itself, so the rewrite 404s and the Speech tab silently shows only the default speaker. The model flag is the only discriminator; the exe name is not.

**Spawn-time argv rewrite (`SetSpawnArgs`).** `doStart` rewrites the argv after `SanitizedCommand()` and before exec via the optional `spawnArgs` hook (atomic, mirrors `SetPreStop`/`SetPostStart`; fanned out per-model by `baseRouter.SetSpawnArgs`). A returned error **aborts the start** (→ `startResult{err}` → `StateStopped`, refused not crashed). The live consumer is `server.WireDynamicOffload` → `autogen.LiveOffloadArgs`, which recomputes `-ngl`/`--n-cpu-moe` from free VRAM so a stale baked plan can't OOM (see `internal/autogen/CLAUDE.md`). This is the realized form of the old "resolve `${NGL}/${NCPUMOE}` at spawn" goal — done by editing the concrete flags, not macros (config rejects unresolved `${...}` at load). Context size is still baked per-profile.

**The proxy strips Origin and Referer** (`stripBrowserOrigin`, called from the
`Director`). autogen launches every llama-server with `--cors-origins localhost`,
and the reverse proxy used to forward the browser's headers, so a dashboard
opened from another device (phone over Tailscale) sent `Origin: http://100.x...`
and got a 403 "Cross-origin request not allowed". Worse, the 403 landed AFTER the
slot cache had already saved the live chat and restored the request's
conversation, so every rejected request still cost a multi-GB swap. The
upstream only ever talks to quartermaster, which does its own auth, so the
headers carry nothing it needs; the lockdown on the upstream port is unchanged.
