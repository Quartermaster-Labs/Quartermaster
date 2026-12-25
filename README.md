<p align="center">
  <picture>
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/header-light.svg">
    <img alt="Quartermaster" src="docs/assets/header.svg" width="720">
  </picture>
</p>

<p align="center">
  <b>Run any model without tuning a single flag.</b><br>
  Chat, images, video, voice and music, all on one machine.
</p>

<!-- The ?cacheSeconds= suffix is not decoration. GitHub serves every external
image through camo.githubusercontent.com, which caches by SOURCE URL: while this
repo was private, shields.io got a 404 from the GitHub API and rendered "-", and
camo kept serving those. Changing the URL is the only way to evict them, so if
a badge is ever stuck on stale data, bump this number rather than waiting. -->

<p align="center">
  <a href="https://github.com/Quartermaster-Labs/Quartermaster/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/Quartermaster-Labs/Quartermaster?style=for-the-badge&amp;labelColor=242425&amp;color=ff6a2b&amp;label=Release&amp;cacheSeconds=3600&amp;logo=github&amp;logoColor=ff6a2b"></a>
  <a href="#installation"><img alt="Runs on Windows, Linux and macOS" src="https://img.shields.io/badge/Runs%20on-Windows%20%7C%20Linux%20%7C%20macOS-ff6a2b?style=for-the-badge&amp;labelColor=242425"></a>
  <a href="#load-planning"><img alt="GPU: NVIDIA, AMD or Intel" src="https://img.shields.io/badge/GPU-NVIDIA%20%7C%20AMD%20%7C%20Intel-ff6a2b?style=for-the-badge&amp;labelColor=242425"></a>
</p>

<p align="center">
  <a href="#api-surface"><img alt="OpenAI and Anthropic API" src="https://img.shields.io/badge/API-OpenAI%20%2B%20Anthropic-ff6a2b?style=for-the-badge&amp;labelColor=242425"></a>
  <a href="#automatic-configuration"><img alt="Launch flags are computed" src="https://img.shields.io/badge/Flags-Computed-ff6a2b?style=for-the-badge&amp;labelColor=242425"></a>
  <a href="#faq"><img alt="No telemetry" src="https://img.shields.io/badge/Telemetry-None-ff6a2b?style=for-the-badge&amp;labelColor=242425"></a>
  <a href="LICENSE.md"><img alt="MIT license" src="https://img.shields.io/badge/License-MIT-ff6a2b?style=for-the-badge&amp;labelColor=242425"></a>
</p>

<p align="center">
  <a href="https://quartermaster-labs.github.io/Quartermaster/">Website</a> &nbsp;·&nbsp;
  <a href="docs/">User guide</a> &nbsp;·&nbsp;
  <a href="https://github.com/Quartermaster-Labs/Quartermaster/releases">Releases</a> &nbsp;·&nbsp;
  <a href="#installation">Installation</a> &nbsp;·&nbsp;
  <a href="#faq">FAQ</a>
</p>

<p>
<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/dashboard-light.webp">
  <img alt="The Quartermaster dashboard: a 27B model generating, its share of the graphics card, and the last requests" src="docs/assets/dashboard.webp">
</picture>
</p>

Quartermaster runs AI models on your own computer. Point it at your models folder: it works out what
fits in your VRAM, launches each model with computed flags, and swaps between them on demand behind
one OpenAI- and Anthropic-compatible API.

It also ships with a chat app of its own, which makes it a private ChatGPT for the household: web
search, image generation and voice, with a login per person, reachable from any phone or laptop on
your network.

It is a single Go binary and one YAML file. It does not run models itself: it orchestrates the
inference servers you already trust (llama-server, Strata, stable-diffusion.cpp, whisper.cpp,
audio.cpp, vLLM, TabbyAPI and anything else that speaks HTTP), and stops them when they are idle.

## Quick start

Take the setup program for your platform from the
**[latest release](https://github.com/Quartermaster-Labs/Quartermaster/releases/latest)** and run
it. It asks where to install, where your models live and which compute backend you need, fetches
that backend, and launches Quartermaster. The built-in browser downloads models from there, marking
which ones fit your GPU.

- **Windows:** `quartermaster-setup-windows-amd64.exe`
- **Linux and macOS:** `chmod +x` the `quartermaster-setup-` file for your platform, then run it

Docker, the bare server binary and building from source are under
[Installation](#installation).

The [user guide](docs/) is the same help the app ships with, readable before you install anything.

## Why this exists

Every model meant another hand-written block of config: how much context, how many layers on the
GPU, how big the KV cache, whether the experts go on the CPU. Then a new quant lands and you do it
again. Sometimes you want a configuration with high context, other times you want a very lean model
load so something else can share the GPU. That is what the variants system solves.

It started as a fork of [llama-swap](https://github.com/mostlygeek/llama-swap), which had the
swapping right, and grew in the obvious direction from there: read the GGUF header, measure the VRAM
that is actually free, and compute the numbers instead of typing them. Once that worked the rest
followed. Image and audio backends in the same catalog, several ports sharing one scheduler, a
KV-cache that survives being evicted, and a UI that shows what the box is doing rather than a log you
have to tail.

It is its own thing now. It does not track upstream and there is no plan to merge back.

## Automatic configuration

*Config that writes itself, then hands you the pen.*

<p>
<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/model-config-light.webp">
  <img alt="The Parameters tab of a model: its variants, what it takes of VRAM and RAM, and every launch setting" src="docs/assets/model-config.webp">
</picture>
</p>

Point it at a folder. Every GGUF is identified from its own header, and context length, GPU offload,
CPU-MoE split and KV-cache sizing are computed per model and per architecture. There is no
hand-written config block per model, and no second block when a new quant lands.

What that means in practice:

- **Per-architecture KV math.** A model's cache cost is not one formula. Gemma's sliding-window
  attention, the recurrent and hybrid layers in Qwen3.5/3.6, LFM2, grouped-query layouts and
  full-attention intervals are each priced the way that architecture actually allocates, rather than
  with a single average that is wrong at both ends.
- **MoE-aware placement.** Expert tensors are the cheapest thing to push to system RAM and the most
  expensive thing to get wrong. The generator derives the expert byte fraction from the model itself
  and picks an `--n-cpu-moe` split from it, instead of you guessing a layer count.
- **Checkpoint and context reservations.** Context checkpoints, the compute buffer and the slot count
  are all part of the budget before a decision is made, not discovered when the driver kills the
  process.
- **Every computed number is an editable field**, not a wall you have to work around. The full
  command line is right there too, and edits to it fold back into the fields above. Flags
  Quartermaster does not model are preserved verbatim: the UI is a layer over the flags, not a
  replacement for them.
- **Named variants.** Save a tuned set and run it alongside the default: a long-context one for
  documents, a lean one for quick calls. Variants of one GGUF group together in the list instead of
  flooding it.
- **Reset anything.** One field, or the whole model, back to what the generator computed.

<p>
<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/model-config-args-light.webp">
  <img alt="Custom launch arguments and the final command line" src="docs/assets/model-config-args.webp">
</picture>
</p>

Regenerate at any time with `-generate`, or leave `-watch-models` on and have the folder watched:
models added or removed are picked up and configured without a restart.

## Load planning

*It knows what will fit before it loads it.*

<p>
<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/vram-gauge-light.webp">
  <img alt="What a load takes: weights, KV cache, compute buffer and other programs, in VRAM and RAM" src="docs/assets/vram-gauge.webp">
</picture>
</p>

Free VRAM is sampled at startup and every model is sized against what is actually left, not against
the number on the box. Two bars break a load down the way the machine sees it, one for VRAM and one
for RAM, so a load that is about to go wrong shows before you press the button rather than after the
driver kills the process.

- Weights, KV cache and compute buffer are accounted separately, per architecture.
- The compute buffer is the one large-vocab models silently spill on. It is priced in, including the
  vision tower of a multimodal projector, which is charged at the largest image it can be handed.
- System usage is part of the budget, so the number is what is free for you, not what is free in
  theory.
- VRAM is read live from the platform's own interface: D3DKMT and PDH on Windows (NVIDIA, AMD and
  Intel alike), and the native equivalents on Linux and macOS. Nothing is inferred from a vendor tool
  you have to install first.

## The playground

*A playground, not just a proxy.*

<p>
<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/pg-chat-light.webp">
  <img alt="A conversation in the chat app" src="docs/assets/pg-chat.webp">
</picture>
</p>

A model is not just reachable the moment it is discovered, it is useful, with nothing else installed
in front of it. The playground is a chat app with a room for each kind of model, on its own port,
with a login and a history per person.

- **An everyday helper.** A shopping mode that browses, compares prices and lists the options with
  sources attached. Ask what the weather does tomorrow. Rewrite a piece of text to an instruction and
  read the result as a word-level diff against the original.
- **Web search and tool calling are wired in**, so an answer is not limited to what the weights
  happen to remember. `web_search` and `fetch_page` are proxied server-side, which keeps API keys out
  of the browser and sidesteps CORS entirely. Providers are an ordered failover chain: your own
  [SearXNG](https://github.com/searxng/searxng) instance first (keyless and local), then Brave,
  Tavily, DuckDuckGo or Google behind it. See the [web search guide](docs/web-search.md).
- **Reasoning stays out of the answer.** Thinking models stream into a collapsible block with its own
  timing, and you can hide it entirely.
- **It can explain Quartermaster itself.** The help articles are one of the assistant's tools, so
  "why did my model get evicted?" is a question you can ask in the chat and have answered with your
  setup in front of it.
- **Pictures.** Generate and edit in one thread, LoRAs and reference images included.
- **Video, rendered as a job.** Short clips from a prompt or from a starting image, on the same
  diffusion backend. The render outlives the request that started it, so the model stays pinned
  until the clip lands and closing the tab does not kill it; chain a clip's last frame into the
  next to get past what one render can fit in VRAM.
- **3D, from one picture.** Drop in an image and get an orbitable textured mesh back (TRELLIS.2),
  which you can turn around in the app and download as a GLB.
- **Speech.** Text to speech against your local voices (qwentts, TTS.cpp or
  audio.cpp), and transcription back the other way, with word timestamps when you ask for them.
- **Music.** Songs from a description and lyrics (ACE-Step, MiniMax Music 3, YuE2), edits that
  repaint one stretch of a take or cover it in another style, and HTDemucs to split any take into
  vocals, drums, bass and the rest. Every take records the seed it was made with, so it can be made
  again.
- **Decision models.** A room for models that answer with probabilities instead of prose: give one a
  state and a question (pick an option, rate on a scale, true or false) and see how sure it is of
  each answer, before wiring the same request into your own code via `/v1/systemone`.
- **History lives on the server, per user**, so it follows the login rather than the browser.

| | |
|---|---|
| <picture><source media="(prefers-color-scheme: light)" srcset="docs/assets/pg-tools-light.webp"><img alt="A shopping answer with product cards and its sources" src="docs/assets/pg-tools.webp"></picture> | <picture><source media="(prefers-color-scheme: light)" srcset="docs/assets/pg-image-light.webp"><img alt="An edited picture in the image room" src="docs/assets/pg-image.webp"></picture> |
| Web search, with the sources it read | A picture, then an edit of it |
| <picture><source media="(prefers-color-scheme: light)" srcset="docs/assets/pg-music-light.webp"><img alt="A song with its four stems" src="docs/assets/pg-music.webp"></picture> | <picture><source media="(prefers-color-scheme: light)" srcset="docs/assets/pg-decision-light.webp"><img alt="The answer of a decision model" src="docs/assets/pg-decision.webp"></picture> |
| A song, a repainted chorus and its four stems | A decision model's answer, as probabilities |
| <picture><source media="(prefers-color-scheme: light)" srcset="docs/assets/pg-speech-light.webp"><img alt="Two spoken takes and the list of voices" src="docs/assets/pg-speech.webp"></picture> | <picture><source media="(prefers-color-scheme: light)" srcset="docs/assets/images-light.webp"><img alt="The image models in the model list" src="docs/assets/images.webp"></picture> |
| Text to speech, take by take | Image models in the same list as the rest |

## Finding and keeping models

*Find a model, download it, run it.*

<p>
<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/browse-light.webp">
  <img alt="Discover: a model with each of its files marked as fitting this graphics card or not" src="docs/assets/browse.webp">
</picture>
</p>

Search Hugging Face from inside the app, compare quants against the VRAM you actually have, and
download into your models folder with the transfer resumable if it breaks. What lands is picked up
and configured without a restart.

- Quants are listed with the fit already worked out, so the pick is not a guess.
- Text, image and audio models share one list, each with a bar for what it takes of your card.

<p>
<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/models-light.webp">
  <img alt="The model list, with what each one takes of the card" src="docs/assets/models.webp">
</picture>
</p>

## Bring your own backend

*Any inference server you have, and any repo you follow.*

<p>
<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/backends-light.webp">
  <img alt="Settings, Backends: installed engines and their versions" src="docs/assets/backends.webp">
</picture>
</p>

The backends Quartermaster ships with install themselves from their upstream GitHub releases, but
nothing is hard-wired to them. Point a row at a binary you built yourself and it joins the same
registry: picked per model class, launched with the flags the config generates, no different from a
managed install.

- **Track any repo.** Pick one real asset from one real release and the match pattern is derived from
  it: build numbers and dates become wildcards, so next week's build of the same flavour still
  resolves. There is no regex to write.
- **Versioned side by side.** Builds are installed next to each other. Switch which one a backend
  runs, or roll back to the last one that worked, without reinstalling anything.
- **Locally compiled binaries coexist with managed ones**, and an install never quietly steals the
  default from a backend you set up yourself.
- **When a backend will not start**, Quartermaster walks the binary's import table and names the DLL
  that is missing, so a silent `0xC0000135` exit becomes "needs the AMD ROCm/HIP runtime".

## Strata for MoE models bigger than your GPU

*Long contexts on one card, with the experts streamed from RAM.*

[Strata](https://github.com/Niko1221/Strata) runs mixture-of-experts models that do not fit in VRAM.
It keeps the rest of the model on the GPU, fills the free VRAM with a cache of the experts in use,
and reads the others from RAM or disk. Quartermaster runs it as a built-in backend: every model
Strata's setup prepares appears in the catalog, swaps with your other models under the one
scheduler, and gets the same Parameters tab, where each setting is shown as VRAM moved between
the expert cache and the context.

- **Strata's own scheduling is switched off**, so it never fights Quartermaster for the card, and its
  speed shortcuts that change the answer are forced off.
- **Defaults measured, not guessed.** MTP drafting, the prompt chunk and the RAM floor start from
  values benchmarked on Qwen4-35B-A3B, which runs a 256K context on a 24 GB card at about 100-130
  tokens/s.
- **Batch slots, KV streaming, variants and the slot cache** all work on Strata models.

Setup and every setting are in the [Strata guide](docs/strata.md).

## And much more

| | |
|---|---|
| **On-demand model swapping** | One endpoint, every model. A request naming a model that is not loaded swaps it in, evicting whatever no longer fits, and holds a group together when several models have to coexist. |
| **KV-cache that survives eviction** | Snapshots a slot's KV-cache to disk before the model is evicted and restores it when the conversation comes back, so a long chat is not re-prefilled because a throwaway request borrowed the GPU. New conversations can also be seeded from a cached system+tools preamble. |
| **Multi-port catalogs** | Bind several listeners on one shared scheduler, each with its own `/v1/models` view. Loading on one port can evict on another: one process, one GPU accounting. |
| **Concurrent models** | A `matrix` DSL describes which models may run together, so a small always-on model and a large on-demand one can share the card on purpose rather than by luck. |
| **Observe what it is doing** | Activity, streaming logs, per-model performance and context use on one page, so a slow request is something you can look at rather than guess about. |
| **Safe to put on your LAN** | API keys can be scoped to individual models. Bind the API to your tailnet and the dashboard and config endpoints answer to localhost only unless you widen them yourself. |
| **Drivable from the outside** | Prometheus metrics, a log stream you can pipe, ops endpoints to load and unload on demand, and a config file that hot-reloads when you edit it. No plugin system to learn: the surface is HTTP and YAML. |
| **Native app window** | On Windows and Linux the app is a window of its own rather than a browser tab, with tabs for your chats and an icon in the tray. Closing it leaves the server running. |
| **Peers** | Declare other OpenAI-compatible servers under `peers:` and their models are merged into your catalog and proxied through the same endpoint, with per-peer API key, model list and filters. |
| **Multi-GPU placement** | On a box with more than one eligible GPU, the generator pools them into one budget and splits a model across the cards (`-sm layer`, `--main-gpu`, `--tensor-split`). On by default, and `multiGpu: false` pins everything to one card. |
| **Files from chat** | The assistant can write a file for you with its `create_file` tool: Markdown, HTML, PDF, CSV or JSON, saved in your data folder and offered as a download. |
| **Self-updating** | Release builds poll GitHub, swap the binary in place and relaunch themselves. Local and development builds never phone home. |

## Installation

Windows, Linux, macOS and Docker, from the same single binary. The setup program and the Docker
image bring the inference backends with them; take the bare binary instead and you install them from
Settings on first run, or point at ones you already have.

### Setup program (recommended)

Download the one for your machine from the
[releases page](https://github.com/Quartermaster-Labs/Quartermaster/releases) and run it:
`quartermaster-setup-windows-amd64-vX.Y.Z.exe` on Windows,
`quartermaster-setup-linux-amd64-vX.Y.Z`, `-linux-arm64-` or `-darwin-arm64-` elsewhere (`chmod +x`
it first).

It is a per-user install, so no admin rights, and no UAC prompt on Windows. The wizard:

- asks where to install and fetches the server binary itself, verified against the release checksum,
- downloads the inference backends (`llama-server`, `sd-server`) for your chosen acceleration
  (vulkan, cuda or cpu), so you do not have to hunt them down,
- asks for your models folder and generates a config from what is in it,
- optionally adds menu, desktop and login-start shortcuts on Windows and Linux,
- and on Linux first offers to install WebKitGTK from your distribution if it is missing, which gives the
  wizard and the app their own window. That one step asks for your password; skip it and both open in
  your browser.

On Windows and Linux the wizard is a native window. On macOS, and with `-browser` anywhere, the same
wizard opens in your default browser on a loopback port. Every step is identical either way.

The wizard *is* that server, so the terminal you started it from stays busy until you finish: that
is the wizard waiting for you, not a hang. It prints the address it is serving on; open that
yourself if no browser appeared. On macOS the setup program is quarantined like any unsigned
download, so `xattr -d com.apple.quarantine ./quartermaster-setup-darwin-arm64-vX.Y.Z` first, or
right-click and Open.

<details>
<summary><b>Docker</b></summary>

One image, and it serves the moment it starts: the server, the dashboard, and
working backends. `llama-server` and `sd-server` are baked in, downloaded at
build time from the same upstream releases a desktop install uses, so a
container and a laptop run identical binaries. They are the Vulkan builds,
which cover NVIDIA, AMD and Intel and fall back to CPU when no GPU is visible.

```shell
docker run -d --name quartermaster \
  -p 127.0.0.1:1250:8080 \
  -v quartermaster-data:/data \
  -v /path/to/models:/data/models \
  ghcr.io/quartermaster-labs/quartermaster:latest
```

Your models and the generated config live under `/data`, and the named volume
above is what carries them across an update: the image declares `/data` as a
volume, so a run without that flag gets an anonymous one, orphaned the moment
you recreate the container. The backends sit on an image path, not on that
volume, so a run with no volume at all still works; to keep extra backends you
install from Settings, mount a *named* volume at
`/opt/quartermaster/backends`. Add `--gpus all` for NVIDIA, or
`--device /dev/dri -v /usr/share/vulkan/icd.d:/usr/share/vulkan/icd.d:ro` for
AMD and Intel; the image carries the Vulkan loader, the driver comes from the
host.

The port is published on loopback because the container starts with
`-admin-open`: Docker NATs every request through the bridge gateway, so the
"this host only" check the desktop build uses cannot tell your browser from the
network and would fail closed on `/ui/`. Publish on `0.0.0.0` when you mean to
share the dashboard. To build it yourself instead:

```shell
docker buildx build -f docker/app/Dockerfile -t quartermaster:local .
```

That builds from your working tree, not from a git ref. Both images are
`linux/amd64` and `linux/arm64`; arm64 carries `llama-server` only, because
stable-diffusion.cpp publishes no Linux arm64 build.

`:latest` is the newest release, `:vX.Y.Z` pins one, and `:edge` is the current
build of `main`. See [`docker/app/README.md`](docker/app/README.md) for the rest.

</details>

<details>
<summary><b>Linux and macOS binaries</b></summary>

The setup program above is the easy path. If you would rather skip it, the server is one static
binary with nothing to install: amd64 and arm64 for Linux, Apple silicon for macOS. Download
`quartermaster-linux-amd64`, `quartermaster-linux-arm64` or `quartermaster-darwin-arm64` from the
[releases page](https://github.com/Quartermaster-Labs/Quartermaster/releases), `chmod +x` it, point
it at your models folder, and install the backends you want from Settings. Verify any download,
wizard included, against the `SHA256SUMS` published beside it. For a headless box, the systemd unit
in [`packaging/systemd`](packaging/systemd) needs only its paths filled in.

Run with no flags at all and it configures itself: with no `-config`, the binary uses your
platform's per-user config directory (`$XDG_CONFIG_HOME/quartermaster` on Linux, honouring the
variable and falling back to `~/.config`; `~/Library/Application Support/quartermaster` on macOS;
`%AppData%\quartermaster` on Windows), seeds a control file there on first launch, generates a
config from it and serves the dashboard, where you point it at a models folder and install
backends. The binary itself stays wherever you put it, and it never writes beside itself: on Linux
downloaded backends go to `$XDG_DATA_HOME/quartermaster` (else `~/.local/share`) and the slot-KV
snapshots to `$XDG_CACHE_HOME/quartermaster` (else `~/.cache`), so the binary can live on a
read-only or root-owned path like `/usr/local/bin`. macOS and Windows use their own per-user
directories. `QM_BACKENDS_DIR` still overrides the backend location, which is how the container
image points it at a volume. Add `-models-dir /path/to/models` to skip the first dashboard visit.

An install made by the setup program is unchanged: it keeps config, backends and cache inside the
install directory, so deleting that folder is still a complete uninstall.

Naming a path opts out, and it opts out of both halves: `-config mine.yaml` on its own is loaded
as written and never regenerated, because `-generate` names the control file that `-config` is
generated **from** and defaulting one next to a config you wrote would overwrite it on the next
boot. To autogen into paths you choose, give both: `-config mine.yaml -generate mine-generate.yaml`.
`-no-generate` keeps the defaulted paths but makes the config file read-only to the server: no
startup regen, no `-watch-models` regen, and no config editing in the dashboard, since that editor
works by regenerating and hot-reloading.

These builds are not code-signed, so macOS quarantines them on first run: clear it with
`xattr -d com.apple.quarantine ./quartermaster-darwin-arm64`, or right-click and Open. A binary you
compiled yourself is not quarantined.

</details>

<details>
<summary><b>Building from source</b></summary>

[![Tests](https://img.shields.io/github/actions/workflow/status/Quartermaster-Labs/Quartermaster/go-ci.yml?branch=main&label=tests&cacheSeconds=3600)](https://github.com/Quartermaster-Labs/Quartermaster/actions/workflows/go-ci.yml)

Requires Go 1.26+ (see `go.mod`) and Node.js 24 for the UI.

```shell
git clone https://github.com/Quartermaster-Labs/Quartermaster.git
cd quartermaster
make windows        # or: make mac, make linux
```

Each target builds the UI first and leaves the binary in `build/`. For a runnable bundle (binary,
example configs, launcher and service files), use `make package-windows`, `make package-linux` or
`make package-mac`. The Linux and Mac targets also write a `.tar.gz`; on Windows the archive is
opt-in with `make package-windows ZIP=1`, because the bundle directory doubles as a live install and
accumulates gigabytes of downloaded backends that the archive has to exclude.

</details>

## Configuration

The smallest config that works:

```yaml
models:
  model1:
    cmd: llama-server --port ${PORT} --model /path/to/model.gguf
```

1. `models` holds all model configurations.
2. `model1` is the ID used in API calls.
3. `cmd` is the command that starts the server.
4. `${PORT}` is a port assigned automatically at launch.

Most setups never write that by hand: `-generate` produces it. Everything else is optional and can be
added one piece at a time.

**Per model**

| Key | What it does |
|---|---|
| `ttl` | Unload the model after N seconds idle |
| `aliases` | Answer to familiar names, for example `gpt-4o-mini` |
| `env` | Extra environment variables for the upstream server |
| `cmdStop` | Graceful stop, which is how Docker and Podman containers want to be shut down |
| `useModelName` | Override the model name sent upstream |
| `filters` | Rewrite requests before they are forwarded: `stripParams`, `setParams`, `setParamsByID` |

**Across models**

| Key | What it does |
|---|---|
| `matrix` | Which models may run concurrently, as a small swap-logic DSL |
| `hooks` | Run things at startup, for example preloading a model |
| `macros` | Reusable snippets, so a shared flag set is written once |
| `listeners` | Several ports on one scheduler, each with its own model catalog |

Every option is documented inline in [`config.example.yaml`](config.example.yaml), which the
installer drops next to your runtime config. Edits hot-reload: the running server swaps its config
and handler in place, without dropping SSE connections, resetting metrics or evicting what is loaded.

## How it works

When a request hits an OpenAI- or Anthropic-compatible endpoint, Quartermaster reads the `model`
value and makes sure the right upstream server is running. If the wrong one is up, it is replaced.
That is the swap. Upstreams are spawned on demand and torn down on their `ttl`, so only what you are
using holds VRAM.

With `-generate`, the config behind that is produced rather than written. Quartermaster discovers
your GGUFs at startup, reads each model's metadata, estimates its VRAM footprint, and computes a
context length, GPU/CPU layer split and KV-cache sizing that fit your hardware. You can tune any of
it afterwards, per model or as named variants, from the web UI or by editing
`quartermaster-generate.yaml`.

In the simplest configuration Quartermaster runs one model at a time. Beyond that, a `matrix` lets
models run concurrently, and multiple listeners give each port a scoped catalog while a single shared
scheduler keeps VRAM accounting honest across all of them.

> **One process, N listeners.** Multi-listener setups and cross-port eviction depend on a single
> shared router and scheduler. Two Quartermaster instances means two schedulers, no shared VRAM
> accounting, and a collision the moment both decide there is room. Run one process with several
> listeners, never several processes.

## API surface

| Family | Endpoints |
|---|---|
| **OpenAI** | `chat/completions`, `responses`, `embeddings`, `models`, audio (`speech`, `transcriptions`, `voices`), images (`generations`, `edits`) |
| **Anthropic** | `messages`, `count_tokens` |
| **llama-server** | `rerank`, `infill`, `completion` |
| **Stable Diffusion** | SDAPI `txt2img`, `img2img`, LoRAs |
| **Video** | `/sdcpp/v1/vid_gen` starts an async render, `/sdcpp/v1/jobs/{id}` polls it, `/sdcpp/v1/jobs/{id}/cancel` stops it |
| **Music** | `/v1/music/generations`, `/v1/music/edits`, `/v1/audio/separations` (stems), `/v1/music/transcriptions` |
| **3D** | `/v1/3d/generations` (image in, GLB mesh out) |
| **Quartermaster** | `/v1/segment`, `/v1/images/upscale`, `/v1/tools/*` (search, YouTube, `/v1/tools/media/audio` for a page's audio track) |
| **Ops** | `/upstream/:model`, `/running`, unload, `/logs[/stream]`, `/health`, `/metrics` (Prometheus) |

Any OpenAI-compatible server works as a backend: llama.cpp, ik_llama.cpp, vLLM, TabbyAPI,
stable-diffusion.cpp, whisper.cpp and others. Upgrade them whenever you like, nothing here is pinned
to a build.

## Operations

<details>
<summary><b>Streaming logs from the CLI</b></summary>

```sh
curl http://host/logs                          # up to the last 10KB
curl -Ns http://host/logs/stream               # combined stream
curl -Ns http://host/logs/stream/proxy         # Quartermaster's own status logs
curl -Ns http://host/logs/stream/upstream      # only the processes it launched
curl -Ns http://host/logs/stream/{model_id}    # only one model
curl -Ns http://host/logs/stream | grep 'eval time'
curl -Ns 'http://host/logs/stream?no-history'  # skip the buffered history
```

</details>

<details>
<summary><b>Behind nginx</b></summary>

nginx buffers responses by default, which breaks server-sent events and streaming completions. Turn
buffering off for the streaming routes:

```nginx
location /api/events {
    proxy_pass http://your-quartermaster-backend;
    proxy_buffering off;
    proxy_cache off;
}

location /v1/chat/completions {
    proxy_pass http://your-quartermaster-backend;
    proxy_buffering off;
    proxy_cache off;
}
```

Quartermaster also sets `X-Accel-Buffering: no` on SSE responses as a safeguard, but setting
`proxy_buffering off` explicitly is still the reliable fix.

</details>

<details>
<summary><b>Exposing it on a LAN or tailnet</b></summary>

Bind the API to `0.0.0.0` or a tailnet address and the dashboard, ops and config-editor endpoints
answer to the local host only. Those endpoints are deliberately key-free, so a bad API key can never
lock you out of your own UI, which is exactly why they are host-gated instead. Widen the gate with
`-admin-allow 100.64.0.0/10`, or drop it entirely with `-admin-open`.

</details>

## FAQ

**Do I have to use llama-server?**
No. Any OpenAI-compatible server works. Quartermaster was originally built around llama-server and
that is the best supported path, but nothing requires it.

**How should I run Python backends like vLLM or TabbyAPI?**
Through Docker or Podman. That gives you clean environment isolation, and containers respond properly
to `SIGTERM`, which matters because Quartermaster stops what it starts.

**Does it phone home?**
No telemetry. Release builds check GitHub for updates, and that is the only outbound call it makes on
its own. Development builds do not even do that.

**Where is the documentation?**
In [`docs/`](docs/), on the [website](https://quartermaster-labs.github.io/Quartermaster/), and
inside the app behind the Help button. All three are generated from the same corpus, and the
playground assistant searches it as a tool.

## License and origins

MIT. Quartermaster started as a fork of [llama-swap](https://github.com/mostlygeek/llama-swap) (MIT)
and has since diverged into its own project: it does not track upstream and has no plan to merge
back.

## Star history

> [!NOTE]
> Thank you to everyone who has given this project a star.

<a href="https://www.star-history.com/#Quartermaster-Labs/Quartermaster&amp;Date">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=Quartermaster-Labs/Quartermaster&amp;type=Date&amp;theme=dark">
  <img alt="Star history chart" src="https://api.star-history.com/svg?repos=Quartermaster-Labs/Quartermaster&amp;type=Date">
</picture>
</a>
