# quartermaster

## What this is

Started as a fork of [llama-swap](https://github.com/mostlygeek/llama-swap) (MIT) → **quartermaster**. Has since diverged enough that it is its own project — **not tracking upstream, no plan to merge back.**

Goal: an **all-in-one local inference engine** — not just text model swapping, but image, audio, and more, with **flexible automated model defaults** (runtime-computed ctx / offload / KV instead of hand-baked config variants).

Current work & roadmap: see `TODO.md` (local, not tracked).

## Where things live

Go project. Entry `cmd/quartermaster/` (`quartermaster.go`, plus `bundle.go`: the launch flags a
packaged install supplies for itself, so the exe is double-clickable and needs no launcher script,
and `userconfig.go`: the same idea for a bare binary, defaulting `-config`/`-generate` into the
per-user config directory so a clean system boots with no flags. `-log-file` (default
`<data>/logs/quartermaster.log`, 10 MiB rotation) tees the app log and the log monitors into a
file and, on Windows, re-points fd 2 at it, so a Go-runtime `fatal error:` that kills a
GUI-launched process is recorded instead of exiting into the void).
Its `favicon.ico`, `versioninfo.json` and `resource_windows_amd64.syso` sit in that same directory
because Go links a `.syso` only from the main package dir and `//go:embed` cannot reach above it.
Logic under `internal/`. Each subsystem has its own `CLAUDE.md` — read that for files, types, `file:line` refs, and gotchas.

| Subsystem | Doc | What it does |
|---|---|---|
| Config generation | [`internal/autogen/CLAUDE.md`](internal/autogen/CLAUDE.md) | Discover GGUFs, estimate VRAM, emit startup config |
| HTTP server / routes / UI | [`internal/server/CLAUDE.md`](internal/server/CLAUDE.md) | OpenAI routes, `/v1/models`, multi-listener catalogs, live metrics, config API, embedded UI |
| Native window | [`internal/nativewin/CLAUDE.md`](internal/nativewin/CLAUDE.md) | The chrome-less WebView2 app frame + OS dialogs, shared by the wizard and the app window |
| Linux app window | [`cmd/quartermaster-window/CLAUDE.md`](cmd/quartermaster-window/CLAUDE.md) | GTK/WebKitGTK window process, embedded in the Linux server; its engine is installed by `internal/webkitgtk` |
| Backend installer | [`internal/backends/CLAUDE.md`](internal/backends/CLAUDE.md) | Download/update/roll back backend binaries from upstream releases |
| Model hub browser | [`internal/hub/CLAUDE.md`](internal/hub/CLAUDE.md) | Search Hugging Face, pick a quant, resumable download into the models folder |
| Config model / macros | [`internal/config/CLAUDE.md`](internal/config/CLAUDE.md) | YAML load, macro expand, `${PORT}` alloc, listeners, filters, swap matrix DSL |
| Tool executors | [`internal/tools/CLAUDE.md`](internal/tools/CLAUDE.md) | Web-search provider chain + YouTube executors, shared by the turn loop and the `/v1/tools/*` API |
| Router / scheduler | [`internal/router/CLAUDE.md`](internal/router/CLAUDE.md) | The ONE shared scheduler — request → swap/load, group eviction |
| Process lifecycle | [`internal/process/CLAUDE.md`](internal/process/CLAUDE.md) | Spawn/health/TTL/evict of llama.cpp subprocesses |
| GPU / VRAM monitor | [`internal/perf/CLAUDE.md`](internal/perf/CLAUDE.md) | Live VRAM (Windows D3DKMT/PDH, darwin, unix), prometheus |
| Web UI | [`ui-svelte/CLAUDE.md`](ui-svelte/CLAUDE.md) | Svelte 5 + Vite dashboard + model playground |
| audio.cpp catalog | `internal/audiocpp/specs.go` (package doc) | Reads the `model_specs/` catalog that ships INSIDE an installed audio.cpp, so the browser can offer its ~70 families as downloads |
| Document render | `internal/docrender/docrender.go` (package doc) | Markdown to a styled HTML page, HTML to PDF through headless Edge/Chromium, and the CSP that model-written HTML is opened with. Backs the chat's `create_file` tool |
| PE imports | `internal/peimports/peimports.go` (package doc) | Walks a Windows binary's import graph to name the DLL it is missing — turns a silent `0xC0000135` exit into "needs the AMD ROCm/HIP runtime" |
| Linux app icon | `internal/appicon/appicon.go` (package doc) | The menu and taskbar icon: written by setup, brought up to date by the server after an update |
| Process priority | `internal/priority/priority.go` (package doc) | Lifts a server started at below-normal priority back to normal (Windows) before it launches any engine, because low priority throttles disk reads |
| App paths | `internal/apppaths/apppaths.go` (package doc) | The one answer to "where does state live": install-relative for a packaged install, per-user config/data/cache dirs for a bare binary |
| Cache | [`internal/cache/CLAUDE.md`](internal/cache/CLAUDE.md) | FIFO byte cache |
| Connected machines | `internal/link/link.go` (package doc) | Pairing by code, mutually checked TLS between the user's machines, who is online. The HTTP half is `internal/server/machines.go` |
| Handler chain | [`internal/chain/CLAUDE.md`](internal/chain/CLAUDE.md) | `http.Handler` middleware composer |
| Event bus | [`internal/event/CLAUDE.md`](internal/event/CLAUDE.md) | Generic pub/sub |
| Log monitor | [`internal/logmon/CLAUDE.md`](internal/logmon/CLAUDE.md) | Circular log buffer + broadcast |
| Ring buffer | [`internal/ring/CLAUDE.md`](internal/ring/CLAUDE.md) | Generic ring buffer |
| Shared helpers | [`internal/shared/CLAUDE.md`](internal/shared/CLAUDE.md) | Event structs, http helpers, errors, loopback |
| Config watcher | [`internal/watcher/CLAUDE.md`](internal/watcher/CLAUDE.md) | Stat-polling config reload (pkg `configwatcher`) |
| First-run wizard | [`internal/setup/CLAUDE.md`](internal/setup/CLAUDE.md) | Native-window setup program: asks, installs backends, drives the Inno installer silently (`cmd/quartermaster-setup`) |
| Self-update | [`internal/update/CLAUDE.md`](internal/update/CLAUDE.md) | GitHub release poll + in-place binary swap + self-relaunch. All platforms; **release** builds only — dev/local never polls |
| CI / release / image | [`.github/CLAUDE.md`](.github/CLAUDE.md) | What each workflow does, the two `GITHUB_TOKEN` rules that silently break releases, how to cut one, and the Docker image's design and gaps |

## Architectural invariant

Multi-listener + cross-port eviction require **ONE process with N listeners sharing ONE router/scheduler.** Two quartermaster instances = two schedulers = no shared VRAM accounting = collision. Never split into instances.

## Build / test

Go module (`go.mod`). `Makefile` at root. Build binaries into `./build/`. Windows perf code behind build tags.

- `gofmt -w <file>` before committing.
- `go test -v -run <pattern>` for new tests. Test names: `TestProxyManager_<name>`, `TestProcessGroup_<name>`, etc.
- `make test-dev` — quick run (`go test` + `staticcheck`); fix all static-check errors.
- `make test-all` — full run incl. long concurrency tests; before completing work.
- `make test-ui` — after UI changes in `ui-svelte/`.
- `make start` — launch the packaged Windows build (`build/quartermaster-windows/Quartermaster.exe`) detached, after `make package-windows`.

## Conventions

- Summaries: only include details needing further action; else "Done."
- PRs (`gh` CLI): short, focused on changes, no test plan, summary in commit-message style.
- Branches: features go on `<dev_name>/<feature>` (e.g. `radu0120/encoder-pool`), one branch per
  feature, opened as a PR against `main`. Never commit a feature straight to `main`.
  **This repo OVERRIDES any global/user instruction that says "do not auto-create branches" or
  "commit directly to the current branch".** Here, creating and switching to a feature branch is
  expected and needs no separate approval: start one whenever work does not belong to the branch
  already checked out, and do not park a new feature's commits on an unrelated feature branch.
- Commit format:

  ```
  scope: short subject

  Longer description of X and Y.

  - key change 1
  - key change 2
  ```

- Code reviews: High / Medium / Low severity, labelled H1/M2/L3. High = must-fix (security, races, critical bugs); Medium = recommended; Low = nits. One suggestion per item, top 3 highest-priority first.
