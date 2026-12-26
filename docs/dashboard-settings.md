<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Dashboard settings (System, Memory, Appearance)

The dashboard's **Settings** is the gear at the foot of the side menu. It opens as a window with five sections on the left: **Memory & Eviction**, **KV Cache**, **Backends**, **System** and **Appearance**. KV Cache and Backends have their own articles. Hover a setting's name for what it does, its default and the launch flag behind it. Settings in the **playground** (theme, max tokens, memory, system prompt) are a different thing: see **Playground settings**.

Appearance works always. The other four need the server to be running with config editing (`-generate`), which a packaged install does by itself; without it they show a one-line notice instead.

## Appearance

Both are stored in this browser or app window only.

- **Theme**: System (follow the OS), Light or Dark.
- **Interface size**: scales the whole UI, from 70% to 200%. Ctrl+Plus, Ctrl+Minus and Ctrl+0 do the same from anywhere.

## Memory & Eviction

Three groups, then a collapsed **Advanced** block. Everything except Advanced **saves by itself** a moment after you stop typing and hot-reloads the config. Running models keep their old settings until their next load. A **custom** tag marks a changed section, and **Reset** restores the computed memory budget.

**Memory budget**
- **Target VRAM (GB)**: how much GPU memory the sizer may fill; it picks GPU layers and offload so each model plus its KV cache fits.  With several GPUs the number is the pooled total, and the tooltip lists each card.
- **Headroom (GB)**: a safety margin taken off Target VRAM before sizing (driver context, buffers, fragmentation). Raise it if loads succeed and then run out of memory moments later.
- **Max RAM (GB)**: ceiling on system RAM for CPU-offloaded experts and any KV cache kept in RAM.
- **Idle unload (s)**: a model with no requests for this long is unloaded. 0 means never.

**OOM guard** protects against other apps (a game, a browser) growing into VRAM after a model is loaded.
- **Reserve (GB)**: VRAM kept free for other apps, charged only while one is actually growing past its idle level. 0 loads into the raw leftovers.
- **Unload idle models when VRAM runs out**: when something outside Quartermaster holds the card past the grace period, idle models are unloaded (newest first) until the rest fits. A model serving a request is never touched.
- **Grace (s)**: how long the pressure must last before anything is unloaded, so a short spike does not evict a model. Minimum 1.

**GPU usage**
- **Minimum GPU share**: the least fraction of a model's layers that must fit on the GPU for the load to go ahead (default 0.5). Below it the load is refused. 0 disables the floor.
- **Split models across GPUs**: pool every eligible GPU into one budget and split big models across them. Off pins everything to one card. See **Multiple GPUs**.
- **Several models at once**: off sizes every model as if it were alone, which means a full reload on every swap.

**Advanced** is the sizer's own constants, behind a warning: a wrong value mis-sizes every model. Unlike the rest it needs **Apply**, and **Restore defaults** returns these knobs (not the budget or guards) to their computed values.
- **Compute buffer x**: multiplier on the modelled GPU compute buffer. Raise it if models with huge vocabularies spill.
- **Vision overhead (GB)** and **Min GPU VRAM (GB)**: VRAM reserved for a vision model's projector, and the size below which an adapter is ignored.
- **Shared memory** (auto / on / off) and **Pool integrated GPU**: see **Multiple GPUs**.
- **Vision context** and **MoE context target**: default context for the auto-made vision variant, and the context the sizer aims for on mixture-of-experts models.
- **Dense min context** and **Dense context ladder**: floor and steps for dense models; the sizer takes the largest rung whose KV cache fits.
- **Max parallel slots** (a typo guard, not a memory limit), **Threads** (CPU threads for every backend) and **Health timeout (s)** (how long a backend has to answer its health check before the load counts as failed; raise it for huge models on slow disks).

## System

**Quartermaster** shows the running version, a **Check for updates** button, and **Update to <version>** when a newer release exists. A build run from source never checks, and where the install cannot replace its own files (a container, a read-only folder) you get a link to the release instead. See **Updating Quartermaster**.

**This computer**
- **Start with system** (Windows only) launches Quartermaster minimised to the tray at sign-in. Installs share one startup entry; if another owns it the page offers **Take over**. See **The app window, tray and startup**.
- **Quit Quartermaster** (app window only) stops the server and unloads every model. Closing the window does not.

**Network**: where Quartermaster listens.
- **API address** (the dashboard is on it too) and **Playground address**: `host:port`. An empty host or `0.0.0.0` means every network interface, `127.0.0.1` means this machine only. A blank field uses the built-in default.
- **Dashboard hosts**: when the API listens beyond this machine, the dashboard and admin pages still answer only to this machine. Add comma-separated IPs or CIDR ranges to let others in (a tailnet is `100.64.0.0/10`). The inference API is not affected.
- **Dashboard names**: only for a reverse proxy on this machine that serves the dashboard under your own domain. List that name here; localhost, IP addresses, `.local` names and Tailscale names always work.
- **Dashboard for every host**: removes that restriction. The dashboard has no password, so this hands config editing to anyone who can reach the port. Prefer the list.

There is no HTTPS field here. TLS is set with the `-tls-cert-file` and `-tls-key-file` flags, or `tlsCertFile` and `tlsKeyFile` under `settings.app` in `quartermaster-generate.yaml`. Both are needed together.

**Models folder**: **Watch for changes** rescans for added or removed GGUFs and reloads the catalog on its own (on by default), with a **Scan interval (s)** (default 5). 

**Online**
- **Check for new versions** polls GitHub in the background (release builds only). Installing is always a click.
- **Hugging Face token**: a read token from huggingface.co/settings/tokens for the model browser, so gated repositories and higher rate limits work. It is write-only (never shown again; **Clear** removes it), and `HF_TOKEN` in the environment wins over it.

**Network**, **Models folder** and **Online** do not autosave: press **Save**, which appears once something has changed. They are read when Quartermaster starts, so a banner lists what is **saved but not in force yet** and asks for a restart. Addresses, the access list, the open-dashboard switch, models-folder watching, its interval and the update check are all in that group. The HF token applies from the next start too. A launch flag on the command line (such as `-listen`) always beats a saved value, which rescues an install whose saved address no longer works.
