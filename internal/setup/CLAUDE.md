# internal/setup — first-run wizard

## Purpose

The wizard a fresh machine sees before quartermaster exists on disk: **where to install, where the
models live, which compute backend to fetch** — then it does the work. It places the files (driving
the Inno installer silently on Windows), seeds `quartermaster-generate.yaml`, downloads the chosen
backends through `internal/backends`, registers them in the sidecar backend list, and launches the
result.

Three pieces, in different places on purpose:

| Piece | Where | What it is |
|---|---|---|
| The wizard itself | `internal/setup` | State machine + loopback HTTP API + embedded UI bundle. **Has never heard of a window.** |
| The program | `cmd/quartermaster-setup` | A second `main`: native WebView2 window, the embedded Inno installer, the platform `place`/`launch` hooks. |
| The UI | `ui-svelte/src/setup/` | A second Vite bundle (`vite.setup.config.ts`) → `internal/setup/ui_dist`, embedded by `api.go`. |

**Why a second binary and not `quartermaster -setup`:** linkage is per-`main`. A flag would put
WebView2 into the binary that runs headless in Docker and under systemd, and build tags do not help
because the import is still in the same program. See TODO.md "Desktop app - second binary".

**Why the platform work arrives as hooks:** `Options.Place` / `Options.Launch`. Placing files is the
one genuinely OS-shaped step, and keeping it in the command means this package builds identically
everywhere and the 20 MB installer blob stays in the binary that ships it.

## Key files

| File | Role |
|---|---|
| `setup.go` | Package doc, `Phase`, `Choices`, `Status`, `Options`, `Wizard` + the state mutators (`step`, `fail`, `warn`) and the run token. |
| `api.go` | `Handler()` (the five `/api/setup/*` endpoints), `guard` (token + loopback Host), `serveUI` (embedded bundle, token injected into `index.html`), `Listen()`. `//go:embed all:ui_dist`. |
| `run.go` | The install itself: `Start`, `run`, `ensureGenerate` (reports whether it created the file), `seedBudgets` (measures this box's VRAM/RAM into the freshly created generate file — first run only, never over a repair run), `installBackends`, `awaitJob`, `registerBackend`, `Finish`. |
| `probe.go` | Opening state: `GpuNames`, `NewProbe` (variant list from the llama-server catalog entry, `probeComponents`), and `Scan` — the real discovery walk over a candidate models folder. |
| `yaml.go` | `setSettingsKey` — line-level, comment-preserving edit of `settings.<key>` in the generate file. `setAppKey` — the same one level deeper, for the nested `settings.app.<key>` block. `readYamlLines`/`writeYamlLines` hold the shared line-ending handling. |
| `cmd/quartermaster-setup/headless.go` | `-headless`: `headlessChoices` (argv + `NewProbe` defaults) and `runHeadless` (poll `Status`, report to stderr, `Finish`). No window, no browser, no HTTP listener. |
| `ui_dist/` | The built wizard bundle. Holds a committed `.gitkeep` so the `//go:embed` compiles on a tree where the UI was never built. |
| `cmd/quartermaster-setup/main.go` | `runtime.LockOSThread`, flags (`-dir`, `-browser`, `-v`, `-headless` + its answers, and the process-level `-admin-allow`/`-admin-open`/`-tls-*`), `Listen` → `runWindow` → browser fallback, `defaultInstallDir`, `fatal`/`noDialog`. |
| `cmd/quartermaster-setup/window_windows.go` | `runWindow` — creates the webview, hands it to `nativewin.Attach`, navigates, and closes it when the wizard signals done. The window mechanics themselves live in `internal/nativewin`, shared with the app window. |
| `cmd/quartermaster-setup/place_windows.go` | `//go:embed inno/setup.exe`, `placeInno` (silent `/VERYSILENT /DIR= /TASKS= /LOG=`), `launch` — starts the installed exe with no arguments (it supplies its own; see `bundle.go`). |
| `cmd/quartermaster-setup/place_other.go`, `place_common.go` | Unix install: `placeCopy` when a binary sits beside the wizard, else `placeEmbedded` (the `payload/server` embed), else `update.FetchBinary`. `placeCopy` is also the dev-build stand-in on Windows when no installer is embedded. |
| `cmd/quartermaster-setup/shortcuts_linux.go`, `shortcuts_other.go` | Linux XDG desktop entries: application menu, desktop icon, `~/.config/autostart` (with `-tray`). No-op on darwin. |
| `cmd/quartermaster-setup/window_linux.go` | `offerWindow` asks for WebKitGTK in a plain GTK dialog; `runWindow` then shows the wizard through `internal/appwindow`. |
| `cmd/quartermaster-setup/window_other.go` | macOS: `runWindow` that always fails, so main falls back to the browser. |

## Important types & functions

- **`Choices`** — `Dir`, `ModelsRoot` (may be empty: "I'll pick later"), `Variant`, `Components`,
  `StartMenu`, `DesktopIcon`, `Autostart`. Crosses the HTTP boundary as JSON and is handed whole to
  `Place`, because the installer answers more than one question (the last three become an Inno
  `/TASKS=` list).
- **`Choices.Client`** — this computer only uses another one's models. `forClient` drops the models folder and
  every component except what the chat runs locally (yt-dlp), for the window and `-headless -client` alike.
  Nothing is stored: a computer without models IS a client, and the dashboard goes by that. Over an existing
  install the models folder is left as it is.
- **`Status`** — one struct, one endpoint. There is nothing to correlate by id: the wizard has a
  single linear job. `Warnings` accumulate and are shown on the final screen.
- **`Phase`** — `idle → placing → configuring → backends → done`, or `error`. The only thing the UI
  switches on; finer detail rides in `Step`/`Detail`.
- **`Start`** — refuses a second concurrent run (two of them would interleave writes to the same
  generate file), but a **finished or failed run can be restarted**, so a user who fixes a bad path
  and clicks again gets a retry rather than a dead window. Runs on `context.Background()`, not the
  request's: a page reload mid-download must not abort a job already writing to disk.
- **`run`** — the ordering. Only backend installs degrade to warnings; a missing binary or an
  unwritable generate file is fatal. `c.Dir` **and** a non-empty `c.ModelsRoot` are created, the
  latter as a warning rather than a fatal (the path may be on a drive that is not attached, which is
  a fine answer to "where will your models live").
- **`registerBackend`** — `(*server.Server).registerManagedBackend` minus the config regeneration
  (nothing is running yet, and the sidecar is folded into autogen's inputs hash, so first boot
  regenerates anyway). Same default rule as the server: **first backend of a class wins**, so a
  wizard run over an existing install cannot silently repoint a class the user had configured.
  A component with an empty `Kind` (yt-dlp) is installed but never registered as a backend.
- **`NewProbe`** — variant labels/notes come from the **llama-server catalog entry**, not retyped
  here, so the wizard and Settings → Backends cannot drift. It uses `DefaultVariant`, not
  `SuggestVariant`: an NVIDIA card suggests CUDA, but llama.cpp publishes no Linux CUDA asset, so on
  Linux the honest recommendation is Vulkan. A variant with no pattern for this GOOS is not offered.
- **`probeComponents`** — a deliberately SHORT list (llama-server, sd-server, yt-dlp), all three
  default-selected. Not `backends.Catalog()`: first run is not the place to explain vLLM's Python
  requirement or expose per-version pickers.
- **`Scan`** — runs `autogen.DiscoverGgufModels`, not a `*.gguf` count, so the number shown is the
  number of rows the dashboard will have (shards collapse, projectors and draft sidecars pair to
  their parent). The walk is detached and the caller's deadline wins; a slow network share answers
  "still scanning" instead of wedging the wizard.
- **`setSettingsKey`** — edits **lines**, never round-trips through yaml.v3, which discards comments
  on any node it rebuilds. Scoped to the top-level `settings:` block and stops at the next unindented
  line, so it cannot rewrite a same-named key inside `overrides:` (which the old PowerShell installer
  did).
- **`runWindow`** (Windows) — creates the webview, strips the caption, applies the icon, binds
  `qmDrag` / `qmMinimize` / `qmMaximize` / `qmClose` / `qmPickFolder`, then navigates.

### Headless installs and the admin gate

`-headless` exists because the interactive path needs three things a server does not have: a
display for the window, a browser for the fallback, and a local operator for the loopback-bound,
Host-checked API (`api.go`). It answers the same `Choices` from argv and runs the same
`Wizard.Start`, so there is one install path, not two.

`Options.App` (`autogen.AppSettings`) carries `-admin-allow`, `-admin-open` and the TLS files into
`settings.app` of the generate file, via `applyAppSettings` in `run.go`. This is not a convenience:
as soon as the API binds beyond loopback the admin surface answers only to the server itself, and
the dashboard, the other place to set `adminAllow`, sits behind that same gate. A remote install
without these flags comes up unreachable and has to be repaired over SSH.

It writes the **generate file, not the sidecar**. Precedence is
`argv > sidecar > settings.app > default`, so an installer-written value is a baseline the dashboard
can still override; writing the sidecar would let a repair run silently overrule the running
install's own settings.

## Gotchas / conventions

- **Loopback is not a trust boundary.** Any page in any background tab can POST to `127.0.0.1`, and
  this server runs an installer. Every mutating endpoint requires a per-run token in the
  **`X-QM-Setup-Token` header** — a custom header forces a CORS preflight, which is answered with no
  CORS headers at all — plus `isLoopbackHost` against DNS rebinding. The token is injected into
  `index.html` at serve time so it never appears in a URL a referrer could carry off-machine.
- **Off Windows the browser fallback is ordinary, and must say so out loud.** macOS always takes it,
  Linux when WebKitGTK is missing and was turned down or cannot be installed. `openBrowser` reports only
  whether the helper could be *started*: `open` and
  `xdg-open` exit non-zero long after `cmd.Start()` returned, and the `Wait` goroutine discards it.
  A silent failure therefore left the process blocking on `wiz.Done()` with no output whatsoever,
  which a macOS user reported as a hang. `announceURL` (unix only; a no-op on the `-H=windowsgui`
  Windows build) prints the loopback URL unconditionally before the browser is opened. Do not make
  it conditional on `-v`.
- **The window itself is not this package's problem.** Frameless setup, the `WM_NCCALCSIZE` top-edge
  fix, the drag/min/max/close bindings, the icon and the folder picker all live in
  [`internal/nativewin`](../nativewin/CLAUDE.md) — read that before touching anything that draws.
- **A `.syso` is linked by the `main` package beside it**, which is why
  `cmd/quartermaster-setup/resource_windows_amd64.syso` exists separately from the `cmd/quartermaster` one
  (`make versioninfo-setup`; both are committed, so a release build picks them up with no script
  change). That resource is the **file** icon Explorer shows; the taskbar/Alt-Tab icon is a separate
  job that `nativewin.ApplyIcon` does at runtime, and both are needed.
- **Inno `[Code]` runs even under `/VERYSILENT`**, and `/TASKS=` is passed unconditionally including
  empty: Inno's default when the switch is absent is "whatever the script marks checked", which would
  silently opt a user into a task they left unticked. Every task in the script (`startmenu`,
  `desktopicon`, `autostart`) is therefore marked `unchecked` and decided here — including the Start
  Menu group, which used to be unconditional. **Unticking removes**: Inno leaves icons from a
  previous install alone when their task is deselected, so `[InstallDelete]` deletes `{group}` and
  the desktop `.lnk` under `Tasks: not …`, which is what makes a second wizard run over an existing
  install able to take a shortcut away rather than only add one.
- **Every wizard carries its own payload.** Windows embeds the Inno package; unix embeds the server
  binary itself (`payload/server`, `//go:embed` in `place_other.go`), because the release publishes
  setup programs only and a wizard downloaded on its own would otherwise have nothing to install.
  `place` picks in three steps: a binary beside it (an unpacked tarball, a dev tree) via
  `placeCopy`, then `placeEmbedded`, then `update.FetchBinary` against the release digest. A sibling
  outranks the payload because a tarball's binary is the one the user chose to run;
  `hasSiblingBinary` matches `binaryGlobs` only, so a stray `LICENSE` in a Downloads folder cannot
  be read as a payload and send the install down a copy path with no binary in it. `placeEmbedded`
  writes `quartermaster-<GOOS>-<GOARCH>` (the name `installedBinary` globs for) via `.part` +
  rename, so an interrupted install leaves nothing runnable behind. The setup programs ship as
  `quartermaster-setup-{linux-amd64,linux-arm64,darwin-arm64}-vX.Y.Z`, built in `build-release.ps1`
  step 5b and hashed into `SHA256SUMS` with everything else. Every published name carries the
  platform and the version, Windows included; nothing resolves a setup program by a fixed name (the
  site reads the asset list at build time), so the names serve the Downloads folder instead.
- **The three shortcut options are not Windows-only any more.** `StartMenu`, `DesktopIcon` and
  `Autostart` map to Inno `/TASKS=` on Windows and to XDG desktop entries on Linux
  (`shortcuts_linux.go`), so `SetupApp.svelte` shows the block for both and relabels "Start Menu" as
  "application menu" on Linux. Three things there are load-bearing: the autostart entry passes
  `-tray`, because the packaged default is `-app`, which opens the window or a browser tab (at every
  login); `Path=` is set, because the server resolves config, models and backends
  against its own directory and a menu launch inherits the desktop's cwd; and `Exec=` is quoted per
  the desktop-entry spec, not the shell's, so an install path with a space still launches. Failures
  are logged, never fatal: the server is already on disk, and a read-only `~/.local` is not a reason
  to fail an install.
- **WebKitGTK is installed before the wizard, on Linux only** (`offerWindow`, `internal/webkitgtk`),
  because the wizard's own window needs it as much as the app's. The question comes when it is missing,
  there is a desktop session and the distribution is a known one. Closing that dialog quits setup;
  declining or failing leads to the browser wizard.
- **`Options.InstallWindow` is what is left for when nobody could be asked first**: the dialog could not
  open, or `-browser` or `-headless -native-window` was given. Then it is a checkbox and a step of the
  run, before the backend downloads because it waits for a password, and it can only ever produce a
  warning.
- **A Linux binary cannot carry its own icon.** There is no ELF equivalent of the Windows `.syso`
  resource, so a file manager draws the generic executable icon for the installed server and for the
  downloaded wizard. `setFileIcon` sets GVFS `metadata::custom-icon` on both, which Nautilus and the
  other GLib file managers honour; Dolphin and Thunar ignore it, and the attribute lives in the
  user's metadata database rather than in the file, so it does not travel with a copy. The desktop
  entry's `Icon=` is the mechanism that actually matters, and it takes a theme NAME, which is why
  `writeIcon` returns both a name and a path. That icon lives in `internal/appicon`: an update replaces
  only the server binary, so the server rewrites an outdated copy at start (`refreshMenuIcon`). macOS gets nothing yet (a `.app` bundle plus a LaunchAgent is a different
  shape of work) and the UI hides the block there.
- **A dev build embeds placeholders**, zero-byte files committed at `inno/setup.exe` and
  `payload/server`, so `place` size-checks both payloads (`minInstallerBytes`, `minServerBytes`)
  rather than executing a 0-byte exe or installing an empty file. `build-release.ps1` copies the
  real artifact over the placeholder, builds, and restores the zero-byte file in a `finally`, so a
  release build never leaves a multi-megabyte blob staged in git.
- **The UI is a second bundle, not a dashboard route.** It must render before anything is installed
  and must not carry chart.js/mermaid/katex to draw three steps. Build it with
  `npm run build:setup`; a binary built without it serves an explanatory string, not a blank window.
- **`native.isNative`** (`ui-svelte/src/lib/native.ts`) is the feature test for the whole native
  layer — the custom title bar and the Browse buttons render only when the bridge is present, so the
  browser fallback degrades to an ordinary page with no build flag.
- **The exe carries its own launch flags; there is no launcher script any more.** Every entry point
  the installer creates -- Start menu, post-install "Launch now", the `{userstartup}` shortcut, and
  `launch()` here -- runs the exe directly. `bundle.go` (`applyBundleDefaults`) fills in `-config`,
  `-generate`, both listeners, `-watch-config` and `-app` whenever it finds
  `config\quartermaster-generate.yaml` beside the executable, resolving every path against the exe
  directory and `chdir`-ing there, so the flag set lives in one place and a shortcut cannot get it
  wrong. Only the autostart shortcut differs: it passes `-tray`, which suppresses the `-app`
  default, because a window appearing unasked at every login is not what ticking "start with
  Windows" means. There is no launcher script: `start.cmd` was retired once the flags moved into
  `bundle.go`, and `installer.iss` deletes both the stale `{app}\start.cmd` and any `{userstartup}`
  shortcut still aimed at it.
- **The installed binary is `Quartermaster.exe`, the release asset is not.** CI still publishes
  `quartermaster-windows-amd64.exe` because `internal/update.assetName()` matches that name exactly;
  `build-release.ps1` stages a second copy under the capitalised name for the installer only, and
  `installer.iss` excludes the asset-named one from `{app}` plus deletes it on upgrade. `launch()`
  in `place_windows.go` tries both names, in that order, so a dev-tree `placeCopy` (which only has
  the build artifact) still starts. `filepath.Glob` is case-sensitive, hence the explicit
  `Quartermaster.exe` entry in `devCopyGlobs`.
- **An upgrade stops the running instance first, on every platform.** Windows does it in Inno's
  `PrepareToInstall` (`<app>\Quartermaster.exe -quit`); unix does it in `stopRunningInstall`
  (`place_other.go`), the first thing `place` runs, with the installed binary's own `-quit` from the
  install dir so the port comes from the install's stored settings. Skipping it on Linux was
  invisible: renaming over a running binary succeeds, then `launch()` started the new binary, whose
  packaged `-app` default handed off to the old instance still answering on the port (see below) and
  exited. The user saw the OLD version and had to find it with `ps`. Failure is logged, never fatal
  (first install, or a build too old to know `-quit`).
- **A second double-click raises the first window instead of failing.** `-app` probes
  `GET /api/app/show` on loopback before it touches the config, and exits if a running instance
  answers -- see `singleinstance.go`. Doing this later would be too late: the boot path in between
  runs `autogen.EnsureConfig`, which can rewrite the generated config the running instance is
  watching.

## Build

- `make setup-windows` — UI bundle + `-H=windowsgui` binary into `build/`.
- `make versioninfo-setup` — regenerate the icon/version resource after editing `versioninfo.json`.
- `npm run build:setup` (from `ui-svelte/`) — the UI bundle alone.
- `packaging/windows/build-release.ps1` copies the compiled Inno installer over
  `cmd/quartermaster-setup/inno/setup.exe` before building the release wizard.

## Connections

Depends on: `internal/autogen` (model discovery for `Scan`, sidecar backend list), `internal/backends`
(the download/install manager and the catalog the variant list is read from), `internal/perf` +
`internal/logmon` (the one-shot GPU probe), `internal/peimports` (the missing-DLL preflight hint).

Called by: `cmd/quartermaster-setup` only. Nothing in the server imports this package, and nothing
here imports the server.
