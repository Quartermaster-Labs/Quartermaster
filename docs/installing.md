<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Installing Quartermaster

Quartermaster is one program with nothing else to install. Pick the route that fits your machine, then see **Model browser (Hugging Face)** to get models and **Backends (install, update, pick an engine)** for the inference engines.

## Setup program (recommended)

Download the setup program for your machine from the project's GitHub releases page and run it: `quartermaster-setup-windows-amd64-vX.Y.Z.exe` on Windows, or `quartermaster-setup-linux-amd64-`, `-linux-arm64-` or `-darwin-arm64-` followed by the version elsewhere (run `chmod +x` on it first). It is a **per-user install**: no administrator rights and no UAC prompt.

The wizard asks where to install, fetches the server itself (checked against the release checksum), downloads the inference backends for the acceleration you choose (Vulkan, CUDA, ROCm, Metal or CPU, with the one recommended for your machine preselected), asks where your models live and generates a config from what is there. If this computer should only use the models of another one, choose **On another computer of mine** when it asks where the models should run: then no models folder and no backends are needed (see **Connected machines**). On Windows and Linux it can also add menu, desktop and start-at-login shortcuts.

- **Where it goes.** By default `%LocalAppData%\Programs\quartermaster` on Windows, `~/Applications/quartermaster` on macOS and `~/.local/share/quartermaster` on Linux. Config, backends and cache all stay inside that folder, so deleting it is a complete uninstall.
- **The window.** On Windows the wizard is a native window, and so is the app afterwards (the dashboard in its own chrome-less window with a tray icon). On Linux both use WebKitGTK: if it is missing, setup first asks to install it, and if you decline, both open in your browser. On macOS both use the browser. The terminal you launched it from stays busy until you finish: that is the wizard waiting, not a hang.
- **Checking a download.** Every release has a `SHA256SUMS` file next to its downloads.
- **macOS** quarantines unsigned downloads: run `xattr -d com.apple.quarantine <file>` or right-click and Open.
- **Headless.** On a server with no display, run the setup program with `-headless` and answer through flags: `-dir`, `-models-dir`, `-variant`, `-components` (a comma list, or `none`), `-client` (this computer uses the models of another one), `-native-window` (Linux: also install WebKitGTK), `-no-launch`, plus `-admin-allow`, `-admin-open` and `-tls-cert-file` / `-tls-key-file` for a box you will administer from elsewhere.

Updating later is not done by re-running it: see **Updating Quartermaster**.

## Docker

One image that serves the moment it starts, with `llama-server` and `sd-server` already baked in (Vulkan builds, which cover NVIDIA, AMD and Intel and fall back to CPU):

```
docker run -d --name quartermaster \
  -p 127.0.0.1:1250:8080 \
  -v quartermaster-data:/data \
  -v /path/to/models:/data/models \
  ghcr.io/quartermaster-labs/quartermaster:latest
```

Then open `http://localhost:1250`. Mount a **named** volume on `/data` (config and generated files live there) or an update loses them. Add `--gpus all` for NVIDIA, or `--device /dev/dri` plus the host's Vulkan ICD folder for AMD and Intel. To keep backends you install from Settings across container recreates, mount a named volume on `/opt/quartermaster/backends`.

The port is published on loopback on purpose: inside a container every request looks like it comes from the network, so the image starts with `-admin-open`. Publish on `0.0.0.0` only when you mean to share the dashboard. Tags: `:latest` is the newest release, `:vX.Y.Z` pins one, `:edge` follows the main branch. The arm64 image has `llama-server` only. A container cannot update itself: pull a newer image.

## Linux and macOS: the bare binary

Download `quartermaster-linux-amd64`, `quartermaster-linux-arm64` or `quartermaster-darwin-arm64` from the releases page, `chmod +x` it and run it. With no flags at all it configures itself in your per-user folders and never writes beside the binary, so it can sit in `/usr/local/bin`:

- **Config:** `$XDG_CONFIG_HOME/quartermaster` (else `~/.config/quartermaster`) on Linux, `~/Library/Application Support/quartermaster` on macOS, `%AppData%\quartermaster` on Windows.
- **Backends and other data:** `$XDG_DATA_HOME/quartermaster` (else `~/.local/share/quartermaster`) on Linux, the same Application Support folder on macOS and Windows.
- **Caches** (KV snapshots): `$XDG_CACHE_HOME/quartermaster` (else `~/.cache/quartermaster`) on Linux, the platform cache folder elsewhere.

On first start it seeds a control file in the config folder, generates a config, and serves the dashboard on the default port. Open **Settings** to point it at a models folder (or start with `-models-dir /path/to/models`) and install backends from **Settings -> Backends**. `QM_BACKENDS_DIR` moves the backend folder. Naming `-config` yourself opts out of all of this: see **Hand-editing config.yaml** and **Command-line flags & environment variables**.

## Running as a service

- **Linux (systemd):** the repository ships a unit file in `packaging/systemd`. Fill in the paths and user, install it under `/etc/systemd/system/`, then `systemctl enable --now quartermaster`. Keep `TimeoutStartSec` generous: the first start reads every GGUF header.
- **Windows:** the binary is a plain program, not a native service, so use a wrapper. The repository ships an NSSM installer script and a WinSW definition in `packaging/windows`. Both set `QM_SUPERVISED=1` so the app updates without restarting itself.

## Building from source

You need Go 1.26 or newer and Node.js 24 (the UI is built first). Clone the repository, then run `make windows`, `make mac` or `make linux`; the binary lands in `build/`. For a ready-to-run folder with example configs use `make package-windows`, `make package-linux` or `make package-mac`. A build from source reports a development version, so it never checks for updates.
