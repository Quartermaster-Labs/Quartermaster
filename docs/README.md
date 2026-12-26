<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Quartermaster user guide

The same help wiki the app ships with, reachable in-app from **Help** in the sidebar,
and searchable by the playground assistant itself via its `wiki_search` tool.

Looking for how quartermaster works *inside*? That lives beside the code it
describes: see the subsystem table in [`CLAUDE.md`](../CLAUDE.md).

## Getting started

- [What is Quartermaster](overview.md)
- [Installing Quartermaster](installing.md)
- [Updating Quartermaster](updating.md)
- [The app window, tray and startup](app-window.md)
- [Dashboard settings (System, Memory, Appearance)](dashboard-settings.md)
- [Command-line flags & environment variables](cli-and-env.md)

## Models & config

- [Loading and swapping models](loading-models.md)
- [The Models page](models-page.md)
- [Model browser (Hugging Face)](model-browser.md)
- [Per-model configuration (the Parameters tab)](model-config.md)
- [Config variants (normal vs fleet-wide)](config-variants.md)
- [Hand-editing config.yaml](config-yaml.md)
- [Automatic config generation](autogen.md)
- [Speculative decoding (MTP, dflash, n-gram)](speculative-decoding.md)
- [Serving several users at once (parallel slots)](parallel-slots.md)
- [Backends (install, update, pick an engine)](backends.md)
- [Strata (MoE models bigger than your GPU)](strata.md)
- [audio.cpp (speech, transcription and music models)](audio-cpp.md)
- [Hand-written models (other engines)](extra-models.md)
- [3D generation (TRELLIS.2)](three-d-generation.md)
- [Multiple ports & per-port model catalogs](multi-listener.md)
- [Multiple GPUs](multi-gpu.md)
- [Peers (remote servers in your catalog)](peers.md)

## Playground

- [Chat playground](playground-chat.md)
- [Chat: files, diagrams, questions and more](chat-extras.md)
- [Playground accounts](playground-login.md)
- [Web search](web-search.md)
- [Video & audio transcripts (YouTube and beyond)](youtube.md)
- [Quartermaster tools (assistant self-service)](qm-tools.md)
- [Image generation](images.md)
- [Video generation](video.md)
- [Upscaling images](upscale.md)
- [Image segmentation (SAM)](segmentation.md)
- [Speech and transcription](speech-audio.md)
- [Music (create, edit, stems, scores)](music.md)
- [Decision models (System One)](decision-models.md)
- [Rerank and embeddings](rerank-embed.md)
- [Playground settings](settings.md)

## Monitoring & VRAM

- [Activity: requests, log, load and saved conversations](observe.md)
- [GPU memory / VRAM](gpu-memory.md)
- [Slot cache (survive eviction)](slot-kv-cache.md)

## API & other machines

- [Connect an app or coding agent](connect-apps.md)
- [Connected machines](machines.md)
- [HTTP API reference](http-api.md)
- [API keys and access](api-keys.md)
- [Tools API (search & YouTube for your own apps)](tools-api.md)

## Troubleshooting

- [Troubleshooting common issues](troubleshooting.md)
- [Known issues & hardware limits](known-issues.md)
