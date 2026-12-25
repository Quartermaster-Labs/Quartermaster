<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# The app window, tray and startup

On Windows and Linux, Quartermaster can run as a desktop app in its own window instead of a browser tab. Both have a system-tray icon. On macOS the dashboard opens in your browser.

## The window

The app window is the dashboard in a frameless window. It uses the WebView2 runtime that ships with current Windows, or WebKitGTK on Linux. Its top row holds the open chats and the usual minimise, maximise and close buttons, and you drag the window by any empty part of it. It shows exactly what the browser would, served by the same running server, so the window holds no state of its own: closing it stops nothing.

The dashboard is the window itself. The playground lives on its own port and opens as a **tab** in the top row instead of leaving the dashboard: the chat bubble there starts a new chat, each in a tab of its own. Inside a tab, click the logo or the name at the top of the side menu to go back to the dashboard. Tabs keep running when you are not looking at them, so a chat that is still streaming carries on while you glance at the dashboard. Right-click a tab and choose **Open in browser** (or **Move to browser**) to take it out of the window.

If WebView2 or WebKitGTK is missing or the window cannot start, Quartermaster says so and opens the dashboard in your default browser instead. Nothing else changes.

## Starting it

- A packaged install (the installer build, which has `quartermaster-generate.yaml` beside the exe) opens the window when you double-click `Quartermaster.exe`. No flags are needed.
- `-app` opens the dashboard in the native window instead of a browser tab. It implies `-tray`. Windows and Linux; on macOS it falls back to the browser.
- `-tray` starts minimised to the tray: no window appears until you ask for one from the tray icon or by launching a second time. On macOS it does nothing.
- `-quit` asks a Quartermaster already running on that port to shut down, waits for it, and exits. The installer and uninstaller use it before touching the files, and you can run it yourself from a terminal.

The window is created lazily. A start that only ever sits in the tray (for example after logging in) never builds it, so it costs nothing until you open it.

## The tray icon

The tray icon appears whenever Quartermaster runs with `-tray` or `-app`. Its menu:

- **Open Quartermaster** brings the app window back (only shown when a window is available).
- **Open dashboard in browser** opens the dashboard in your default browser.
- **Exit** stops the server and quits, with the same graceful shutdown as closing it from a terminal.

## Closing versus quitting

Closing the window with the X hides it; the server, the loaded models and the tray icon keep running, so API clients and the playground are unaffected. Only **Exit** from the tray, **Quit Quartermaster** under Settings -> System (or `-quit`) actually stops Quartermaster. To bring the window back, use the tray menu or launch Quartermaster again.

## One instance

Quartermaster does not start twice on the same port. Launching it a second time with `-app` (or by double-clicking it) finds the running instance, raises its window and exits. The first instance is found by asking the running server over loopback, so there is no lock file to go stale after a crash.

## Start with Windows

**Settings -> System -> Start with system** adds Quartermaster to your per-user Windows startup entry, so it launches at login straight into the tray (`-tray`), with no window in your face. The entry is shared by every Quartermaster install on the machine, so only one install can start with Windows. If another install owns it, the same control lets you take it over. See the Dashboard settings article for the rest of that page.

## Linux

The window needs **WebKitGTK 4.1**, which comes from your distribution. If it is missing, the setup program asks to install it before anything else on Fedora, Debian, Ubuntu, Arch, openSUSE and systems based on them, and asks for your password to do so. On anything else, install the package that provides `libwebkit2gtk-4.1.so.0` yourself and restart Quartermaster.

The tray icon works on KDE, Xfce, Cinnamon and other desktops that show tray icons. A left click opens the window, a right click opens the menu. A standard **GNOME** shows none unless you add an extension such as *AppIndicator Support*. There, closing the window ends it instead of hiding it, while the server and your models keep running: launch Quartermaster again to get a window back, or use **Settings -> System -> Quit Quartermaster** to stop it.

## macOS

There is no native window and no tray. Quartermaster opens the dashboard in your default browser and the server runs in the terminal or service you started it from. Everything else about it, including the playground port, is the same.
