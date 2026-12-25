# cmd/quartermaster-window: the Linux app window

A chrome-less GTK 3 window around the dashboard or the setup wizard, the counterpart of
`internal/nativewin`. The server reaches it through the same seam as on Windows: `appLauncher` calls
`startAppWindow`, and a failing `Ready()` opens the browser. The setup program uses `runWindow`, also as
on Windows, and shows the `-ask` dialog before it.

| File | Role |
|---|---|
| `main_linux.go` | The window: state, page messages, links, downloads, permissions, crash reload. |
| `ask_linux.go` | `-ask <package>`: the dialog that offers to install WebKitGTK. GTK only. |
| `corners_linux.go` | Round corners in the radius of the desktop's theme, square while maximized or tiled. |
| `gtk_linux.go` | GTK and WebKitGTK loaded with `purego` at run time, plus `onMain`. |
| `bridge.js` | The `qm*` functions `ui-svelte/src/lib/native.ts` looks for. |
| `internal/appwindow` | The parent's side: embeds, unpacks, starts, talks to and stops this program. |
| `cmd/quartermaster/appwindow_linux.go` | The app window on top of that: answers "hide or close?", reopens after a close. |
| `cmd/quartermaster/tray_linux.go` | The tray icon and its menu, over D-Bus. |
| `cmd/quartermaster-setup/window_linux.go` | The wizard window and the question before it. |
| `packaging/windowpayload` | Builds it into `internal/appwindow/linux.gz` before a Linux build. |
| `internal/webkitgtk` | Finds and installs the engine; used by the setup program. |

## Why it is built this way

- **Its own process.** Loading GTK makes a binary depend on glibc, and the server must stay static. A
  WebKit crash also cannot take a loaded model with it.
- **Embedded in the server, not shipped beside it.** The updater replaces exactly one file.
- **`purego`, not cgo.** Every release target is cross-compiled from one Windows machine.
- **WebKitGTK is the distribution's package.** It is a browser engine and needs security updates.

## Gotchas

- **`-ask` must not need WebKit.** It runs exactly when that is missing. Anything it calls belongs in
  `loadGTK`, not `loadWebKit`.
- **A page must call `signalAppReady()`** (`qmAppReady`), or it is taken for a failed load and reloaded
  after 12 seconds. In the wizard that would throw the answers away.
- **`-size` also means "remember nothing"**: the wizard opens the same way every time.
- **The committed payload is empty.** A plain `go build` gives a server that uses the browser. `make
  linux-amd64` and the release script fill it in and always empty it again. Never commit a filled one.
- **GTK calls only on the main thread.** Use `onMain` from anywhere else. Signal handlers already run there.
- **Variadic C functions cannot be called** through `purego`. That is why `newDataManager` goes through
  `g_object_new_with_properties`.
- **`os.Setenv` here does not reach C code** without cgo. Variables WebKit reads are set by the parent
  (`appwindow.environ`).
- **Storage lives in `-dir`, set explicitly** (`<cache>/window` for the app). WebKit's default is
  `~/.local/share/<program name>`, which is the packaged install's own directory.
- **The hidden custom title bar is deliberate.** It makes GTK draw the shadow and resize edges, which
  an undecorated window does not have.
- **The page cuts its own corners** (`data-rounded` in `ui-svelte/src/index.css`). GTK rounds only the
  shadow. `clip-path` there costs 16% of the scrolling frame rate on integrated graphics; `overflow` with
  `contain: paint` costs nothing. A clip in GTK would copy every frame out of the graphics card.
- **Test the look with the real desktop settings.** The theme comes from dconf, so with an empty
  `XDG_CONFIG_HOME` GTK falls back to Adwaita and the radius is wrong.
- **A drag starts on movement, not on mouse-down** (`bridge.js`). The window manager owns the pointer once
  a drag begins and would swallow the second half of a double-click. A chat tab is a frame and does that
  waiting itself, so for it the page calls `qmDragNow`, which starts at once.
- **Closing asks the server first** (`-ask-close`): `closing` goes out, `hide` or `close` comes back. It
  hides only while a tray icon is on screen (`trayVisible` in `cmd/quartermaster/tray_linux.go`), because
  GNOME has none and a hidden window there could never come back. No answer means close.
- **Raising a window on Wayland needs the desktop's token.** It arrives with the tray click
  (`ProvideXdgActivationToken`) and is passed along as `show <token>`.
- **`onLoad` checks every load stage.** A page in another web process only shows its address once it is
  committed, so it does run briefly; `onMessage` ignores it.
- The program name `quartermaster` has to match `quartermaster.desktop`, or Wayland desktops show a
  generic taskbar icon.
