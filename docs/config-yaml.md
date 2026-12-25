<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Hand-editing config.yaml

You rarely need to touch `config.yaml`: Quartermaster builds it for you (see **Automatic config generation**), and per-model changes belong in the **Per-model configuration (the Parameters tab)**. This page is for when you want to write or adjust the file yourself.

## Where it lives

- **Packaged install (setup program):** the `config` folder inside the install folder.
- **Bare binary on Linux, macOS or Windows:** your per-user config folder (`~/.config/quartermaster` on Linux, `~/Library/Application Support/quartermaster` on macOS, `%AppData%\quartermaster` on Windows).
- **Docker:** `/data/config`.
- **Anywhere else:** wherever `-config` points. See **Command-line flags & environment variables**.

Next to `config.yaml` sit the files you actually own:

- `quartermaster-generate.yaml` is the control file: your settings (models folder, VRAM budget, extra folders, hand-written models and so on).
- `quartermaster-overrides.yaml` holds what you change in the dashboard: per-model overrides, the settings you edit there, API keys and the backend list.

## What gets overwritten

With the normal setup, **`config.yaml` is an output**. It is rebuilt from the control file, the overrides file and the model files whenever one of those changes (a model is added, you save a setting, a download finishes). A hand edit to `config.yaml` is kept only until the next rebuild, then lost. Put lasting changes in the places that survive:

- the **Parameters** tab or the control file, for anything about a model Quartermaster generates;
- `settings.extraModels` in the control file, for a server it has no engine for (see **Hand-written models (other engines)**).

If you would rather own the whole file, run with `-config` and no `-generate` (or `-no-generate`): the file is then loaded exactly as written and never regenerated, at the price of the **Parameters** tab and automatic discovery no longer writing it.

## The main ideas

- **models:** the model catalog. Each entry has a `cmd` to start an upstream server, usually with `${PORT}`, which Quartermaster fills with a free port. Also per model: `ttl` (idle seconds before unloading), `aliases`, `env`, `filters` (strip or set request parameters), `proxy` and `checkEndpoint` for servers not started by `cmd`.
- **macros:** reusable snippets such as a shared flag set, written once and used as `${name}` in commands. `${env.NAME}` pulls in an environment variable.
- **globalTTL:** the default idle time before any model is unloaded (0 = never).
- **startPort:** where automatic `${PORT}` numbering begins (default 5800).
- **healthCheckTimeout:** seconds to wait for a model to become ready (default 120, minimum 15). Raise it for huge models.
- **hooks:** run things at startup, for example `on_startup` with `preload` to load a model right away.
- **apiKeys:** keys accepted by the API (see **API keys and access**).
- **matrix:** which models may be loaded at the same time, written in a small rule language.
- **listeners:** extra ports, each with its own model catalog, all sharing one scheduler (see **Multiple ports & per-port model catalogs**).
- **peers:** other servers to forward requests to. The generator does not write this section, so it only lasts in a config you own (see **Peers (remote servers in your catalog)**).
- **logLevel**, **logToStdout**, **metricsMaxInMemory**, **captureBuffer:** logging and metrics.

## Reload

Edits to a loaded config apply in place: the running server swaps its config without dropping connections, resetting the metrics or unloading what is loaded. The file is checked every couple of seconds when `-watch-config` is on (always on in a packaged install). A change to the listen addresses, or to listeners and peers, still needs a restart.

## The full reference

Every key, with its default and what it does, is documented inline in `config.example.yaml`, which ships next to your config (and in the repository). Copy sections from it rather than writing from memory. The repository also has a `config-schema.json` that editors such as VS Code can use to validate the file as you type.
