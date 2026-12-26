<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Command-line flags & environment variables

Most people never type a flag: a packaged install fills in everything itself, and most of these are also settings in the dashboard. This is the complete list for when you run the program from a terminal, a service file or a shortcut.

**Which value wins.** A flag on the command line beats a value saved in **Settings** (listen addresses, update checking and so on), which beats the packaged-install defaults, which beat the per-user-folder defaults of a bare binary.

## Flags: config and models

- `-config <file>`: the config file to load. Required unless a packaged install or the bare-binary defaults supply it. A config you name yourself is loaded exactly as written and never regenerated, unless you also give `-generate`.
- `-generate <file>`: the control file the config is built from (settings plus per-model overrides). With it, `-config` is generated from your model folder on startup, only when something changed. See **Automatic config generation**.
- `-no-generate`: never regenerate; load whatever config is on disk. This also turns off config editing in the dashboard, since that works by regenerating.
- `-models-dir <folder>`: the models folder for `-generate`. Overrides the folder in the control file.
- `-watch-config`: reload the config when the file changes (off by default; on in a packaged install).
- `-watch-models`: re-scan the models folder and reload when files are added or removed. On by default (needs `-generate`); pass `-watch-models=false` to turn it off.
- `-watch-models-interval <duration>`: how often to scan. Default `5s`.

## Flags: network and access

- `-listen <addr>`: the API address, for example `0.0.0.0:1250`. Default `:8080`, or `:8443` when TLS is on. A packaged install uses `0.0.0.0:1250`.
- `-playground-port <addr>`: also serve the standalone playground (per-user login and chat history) on this address, for example `:8081`. A packaged install uses `0.0.0.0:8081`. Off otherwise.
- `-tls-cert-file <file>` and `-tls-key-file <file>`: serve HTTPS. Give both.
- `-link-port <port>`: the port your other machines connect to (see **Connected machines**). Default 1252, or the next free one. It is open only while a pairing code is shown or a machine has access.
- `-admin-allow <list>`: extra IPs or CIDRs, comma separated, allowed to reach the dashboard and admin endpoints when you listen beyond loopback, for example `100.64.0.0/10` for a tailnet. By default only the machine itself can open the dashboard; the inference API is open to whoever can reach the port (see **API keys and access**).
- `-admin-host <list>`: extra host names the dashboard may be opened under, comma separated, for a reverse proxy on the same machine, for example `qm.example.com`. localhost, IP addresses, `.local` names and Tailscale names always work.
- `-admin-open`: serve the dashboard and admin endpoints to every remote host. Only for a trusted network or a container where the port is published on loopback.

## Flags: windows and background

- `-app`: open the dashboard in a native desktop window instead of a browser tab (implies `-tray`). Windows and Linux; on macOS it falls back to the browser. A packaged install does this by default.
- `-tray`: start minimised to the system tray, with no window until you click the tray icon or launch a second copy. Windows only; no effect elsewhere.
- `-quit`: ask the Quartermaster already running on this port to shut down, wait for it, and exit. The installer uses it before replacing files.

## Flags: housekeeping

- `-log-file <path>`: where the persistent log goes (the app log, the proxy and upstream logs, and a crash dump on Windows). Default `logs/quartermaster.log` in the data folder, rotated at 10 MiB. Pass an empty string to turn it off.
- `-no-update-check`: never ask GitHub for new releases. A build from source never does anyway. See **Updating Quartermaster**.
- `-version`: print the version and exit.

## The setup program's flags

`quartermaster-setup` takes `-dir`, `-browser`, `-v` and the headless set `-headless`, `-models-dir`, `-variant`, `-components`, `-client`, `-no-launch`, `-admin-allow`, `-admin-open`, `-tls-cert-file`, `-tls-key-file`. See **Installing Quartermaster**.

## Environment variables

- `HF_TOKEN` (also `HUGGING_FACE_HUB_TOKEN` or `HUGGINGFACE_TOKEN`): Hugging Face access token for the model browser. If set, it wins over a token saved in **Settings**. See **Model browser (Hugging Face)**.
- `GITHUB_TOKEN`: used when installing or checking backends, to avoid GitHub's anonymous rate limit.
- `QM_BACKENDS_DIR`: where backends are installed and looked up, instead of the default data folder. The Docker image points this at a volume.
- `LQ_NO_UPDATE_CHECK`: any value turns off update checks, like `-no-update-check`.
- `QM_SUPERVISED`: any value tells the updater a service manager restarts the program, so it installs an update but leaves the restart to you. systemd is detected without it.
- `QM_TITLEGEN_MODEL`: path to a GGUF used to name new chats, instead of the small one Quartermaster downloads itself.
- `XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `XDG_CACHE_HOME`: move the per-user config, data and cache folders on Linux. See **Installing Quartermaster**.
- `${env.NAME}` inside `config.yaml` is replaced by the environment variable `NAME`; see **Hand-editing config.yaml**.

Debug only: `QM_APP_DEBUG` and `QM_SETUP_DEBUG` open the web inspector in the app window and the setup wizard.
