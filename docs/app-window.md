<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# The app window, tray and startup (Windows)

On Windows, Quartermaster can run as a desktop app: its own window instead of a browser tab, plus a system-tray icon that keeps the server alive when the window is closed. On Linux and macOS there is no window or tray; the dashboard opens in your browser.

## The window

The app window is the dashboard in a frameless window (it uses the WebView2 runtime that ships with current Windows). It draws its own title bar with the usual minimise, maximise and close buttons, and you drag it by the bar. It shows exactly what the browser would, served by the same running server, so the window holds no state of its own: closing it stops nothing.

The dashboard is the window itself, and the **Quartermaster** wordmark on the title bar always takes you back to it. Anything else opens as a **tab** next to it. Today that is the playground, which lives on its own port: opening it from the dashboard adds a tab instead of leaving the dashboard. Tabs keep running when you are not looking at them, so a chat that is still streaming carries on while you glance at the dashboard. Right-click a tab and choose **Open in browser** (or **Move to browser**) to take it out of the window.

If WebView2 is missing or the window cannot start, Quartermaster says so and opens the dashboard in your default browser instead. Nothing else changes.

## Starting it

- A packaged install (the installer build, which has `quartermaster-generate.yaml` beside the exe) opens the window when you double-click `Quartermaster.exe`. No flags are needed.
- `-app` opens the dashboard in the native window instead of a browser tab. It implies `-tray`. Windows only; elsewhere it falls back to the browser.
- `-tray` starts minimised to the tray: no window appears until you ask for one from the tray icon or by launching a second time. On Linux and macOS it does nothing.
- `-quit` asks a Quartermaster already running on that port to shut down, waits for it, and exits. The installer and uninstaller use it before touching the files, and you can run it yourself from a terminal.

The window is created lazily. A start that only ever sits in the tray (for example after logging in) never builds it, so it costs nothing until you open it.

## The tray icon

The tray icon appears whenever Quartermaster runs with `-tray` or `-app`. Its menu:

- **Open Quartermaster** brings the app window back (only shown when a window is available).
- **Open dashboard in browser** opens the dashboard in your default browser.
- **Exit** stops the server and quits, with the same graceful shutdown as closing it from a terminal.

## Closing versus quitting

Closing the window with the X hides it; the server, the loaded models and the tray icon keep running, so API clients and the playground are unaffected. Only **Exit** from the tray (or `-quit`) actually stops Quartermaster. To bring the window back, use the tray menu or launch Quartermaster again.

## One instance

Quartermaster does not start twice on the same port. Launching it a second time with `-app` (or by double-clicking it) finds the running instance, raises its window and exits. The first instance is found by asking the running server over loopback, so there is no lock file to go stale after a crash.

## Start with Windows

**Settings -> System -> Start with system** adds Quartermaster to your per-user Windows startup entry, so it launches at login straight into the tray (`-tray`), with no window in your face. The entry is shared by every Quartermaster install on the machine, so only one install can start with Windows. If another install owns it, the same control lets you take it over. See the Dashboard settings article for the rest of that page.

## Linux and macOS

There is no native window and no tray. Quartermaster opens the dashboard in your default browser (through `xdg-open` or `open`) and the server runs in the terminal or service you started it from. Everything else about it, including the playground port, is the same.
