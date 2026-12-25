<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# What is Quartermaster

Quartermaster is an all-in-one **local inference engine**. It runs open models entirely on your own machine: weights, prompts and conversations stay local, and everything is served through one OpenAI-compatible API.

It finds the model files you have on disk, works out sensible settings for each (context length, GPU offload, KV cache), and **hot-swaps** models in and out of VRAM on demand: asking for a model that is not loaded loads it, evicting others if needed.

**Engines it drives**: llama.cpp (text, vision, embeddings), stable-diffusion.cpp (images and video), audio.cpp and other speech engines (speech, music, transcription), SAM (segmentation), Real-ESRGAN (upscaling), TRELLIS.2 (3D), Strata (large MoE models), vLLM, and your own servers. See **Backends**.

**Two web UIs**, plus a desktop window on Windows and Linux (the dashboard in its own app window, with a tray icon):

- The **dashboard** on the main port: Home, Models, Discover, Activity, API keys and Settings, in a menu at the left. **Search** (Ctrl+K) jumps to any page or model.
- The **playground** on its own port: **Chats**, **Pictures**, **Video**, **Voice**, **Music**, **3D**, **Transcription** and **Decisions**.

**Where to go next**

- **Installing Quartermaster** and **Updating Quartermaster**
- **Model browser (Hugging Face)** to download models
- **Automatic config generation** and **Per-model configuration (the Parameters tab)**
- **Backends (install, update, pick an engine)**
- **Chat playground**, **Image generation**, **Speech and transcription**
- **HTTP API reference** and **API keys and access**
- **Hand-editing config.yaml** and **Command-line flags & environment variables**
- **Troubleshooting common issues**
