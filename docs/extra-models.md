<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Hand-written models (other engines)

Quartermaster generates a model entry for every file it finds, but only for engines it knows (llama.cpp, vLLM, stable-diffusion.cpp and the other built-in backends). To serve a model through **any other OpenAI-compatible server**, write its entry by hand under `settings.extraModels` in `quartermaster-generate.yaml` (in the config folder). Each entry is copied into the generated config on every regeneration, so it survives restarts and model-folder changes, and it behaves like any other model: it shows in the catalog and the playground, loads on the first request, and swaps with your other models.

These entries can only be written in the file, never from the dashboard. An entry is a command line Quartermaster runs on your machine, so it belongs to whoever can edit that file.

## The rules

- An entry is a normal config model block: `cmd`, `proxy`, `checkEndpoint`, `env`, `ttl`, `healthCheckTimeout`, `capabilities` and the rest. Use `${PORT}` and Quartermaster fills in a free port.
- `cmd` is required, and so is **`estVramGB`** (or `estRamGB` for a server that runs on the CPU only). Quartermaster cannot measure a foreign engine, and this number is what makes it unload your other models to make room.
- An entry with a mistyped key, no `cmd`, no estimate, or a name another model already uses is left out. The reason is written into the generated `config.yaml` as `# SKIPPED extra model "name": ...`, so check there if a model does not appear.
- `cmd` is **not run through a shell**: `cd`, `&&` and pipes do not work. Write the program and every file it is given as absolute paths.

## Example

```yaml
settings:
  extraModels:
    my-server:
      cmd: >
        C:/Tools/my-server/server.exe --model C:/Models/my-model
        --host 127.0.0.1 --port ${PORT}
      proxy: http://127.0.0.1:${PORT}
      checkEndpoint: /health
      healthCheckTimeout: 300
      estVramGB: 12
      ttl: 1800
      # a model that reads pictures? let the playground offer attachments:
      # capabilities: { in: [text, image], out: [text] }
```

Save the file and `my-server` appears in the model list within a few seconds: Quartermaster watches the file and reloads on its own, no restart needed.

- **`healthCheckTimeout`** is how long Quartermaster waits for `checkEndpoint` to answer before it gives up on a load. Give a slow-loading server room.
- **Use the server's own idle unload sparingly.** Quartermaster's `ttl` already unloads an idle model, and a server that answers its health check before the model is in memory makes the first request wait inside it instead.
- **`estVramGB` decides what gets unloaded.** Set it to what the server really uses, or to the whole card if it sizes itself to whatever is free.

Strata used to be set up this way. It is a built-in backend now: see **Strata (MoE models bigger than your GPU)**.
