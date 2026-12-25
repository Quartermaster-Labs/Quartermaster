<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Updating Quartermaster

Quartermaster updates **itself, in place**. There is no installer to run and no wizard to click through: it downloads the new executable from the GitHub release, verifies its checksum, swaps it in over the running one, and restarts. Your config, models, backends and settings live outside the executable, so none of them are touched.

**Where it is.** Open **Settings -> System**. The **Quartermaster** card at the top shows the running **Version** and has a **Check for updates** button (it asks GitHub right now, instead of waiting for the automatic check). When a newer release exists the card shows the new version, a release-notes link, and an **Update to vX.Y.Z** button. A dot on the **Settings** button at the foot of the side menu also tells you an update is waiting. Released builds check on start and then every six hours.

**What happens when you click Update**

- On a normal desktop run (tray icon, shortcut, a terminal) Quartermaster downloads, verifies, swaps, shuts down and relaunches itself with the same arguments. Any loaded model is unloaded, and the dashboard and playground drop for a moment: reload the page once it is back.
- Under a service manager (systemd, or a Windows service wrapper) it installs the new binary but does **not** restart itself, because a relaunch behind the manager's back would leave an orphan process. The card says to restart the service afterwards to switch over, for example `systemctl restart quartermaster`. systemd is detected automatically, the shipped systemd unit and Windows service definitions set `QM_SUPERVISED=1`, and you can set that variable yourself under any other supervisor.
- The previous binary is kept next to the new one until the next start, so a failed swap rolls back and the install is left as it was.

**Where it works.** Windows (amd64), Linux (amd64 and arm64) and macOS (Apple silicon). The update is refused, with the reason shown on the card, when:

- **it runs in a container.** The card shows the new version with a warning and a **Get it manually** link. The image is the unit of update: pull a newer image instead (see **Installing Quartermaster**). The dashboard still tells you a release exists.
- **the install folder is not writable** by the user running it (for example a root-owned `/usr/local/bin`). Update with your package manager, or reinstall. Under a hardened systemd unit the folder holding the binary must be listed in `ReadWritePaths`.

The download is verified against its published checksum before the swap.

**Builds that never check.** A build from source or a development build reports a local version rather than a release number, so it never polls and is never told it is out of date. You can also switch checking off on a release build: turn off **Check for new Quartermaster versions** (Settings -> System, under **Quartermaster updates**), start with `-no-update-check`, or set the `LQ_NO_UPDATE_CHECK` environment variable to any value.

**Backends are separate.** This only updates the Quartermaster app. The inference engines (llama.cpp, stable-diffusion.cpp and the rest) update from **Settings -> Backends**; see **Backends**. The setup program is only for the first install: re-running it is not how you update.
