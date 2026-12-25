<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Strata (MoE models bigger than your GPU)

[Strata](https://github.com/Niko1221/Strata) is an inference engine for **mixture-of-experts (MoE) models that are bigger than your graphics card**. A MoE model uses only a few of its experts for each token, so Strata keeps the rest of the model on the GPU, fills the free VRAM with an **expert cache** of the experts in use, and reads the others from system RAM or straight from the model files. Quartermaster runs it as a built-in backend beside llama.cpp and vLLM: Strata models are listed in the catalog, load on the first request, swap with your other models, and are tuned in the same cogwheel editor.

## When to use it

- **A MoE model that does not fit your card**, or fits only with a short context. Where llama.cpp moves whole layers or experts to the CPU, Strata keeps every step on the GPU and trades the expert cache against the context.
- **Long contexts on one GPU.** On a 24 GB card (an RX 7900 XTX), Qwen4-35B-A3B at IQ4_XS runs a 256K context at about 100-130 tokens/s decode.
- **Stay on llama.cpp** when the whole model fits in VRAM anyway, and for a quant whose expert types Strata's engine has no GPU kernels for (it refuses to load and names the layer).

## Install

Quartermaster does not download Strata. Its engine comes from a signed update feed that only Strata's own updater checks, so Strata installs itself:

1. Install Strata with its own installer: the desktop app, or the Terminal zip followed by `strata update`.
2. Prepare a model with Strata's setup (`python setup.py`, or the app). Setup converts the model into Strata's format and writes a **run config**, `install\strata-<model>.json`, in the Strata folder.
3. In **Settings > Backends**, add `terminal\current\bin\strata.cmd` from the Strata folder as a **Strata** backend path. The Strata entry in the backend catalog shows the same steps.

Each run config then appears as a model named `strata-<model>`. Strata models come only from run configs: a `.gguf` in your models folder is never run by Strata, and adding a Strata backend never takes the default from llama.cpp.

## What Quartermaster changes

- **One scheduler.** Strata has its own (lazy loading, idle unload, a free-VRAM check). Quartermaster switches all of it off, so only one thing decides what is loaded.
- **Your run config is never edited.** Each launch writes a copy with your editor settings applied, and Strata runs from that copy.
- **The card is reserved for it.** A Strata model is given its whole VRAM target and other models are unloaded first. The expert cache grows into whatever the other settings leave.
- **No answer-changing shortcuts.** Strata's speed options that change what the model writes (answer room, tail skipping) are forced off. Drafting with the MTP head is kept: every draft is verified, so it changes speed, not the answer.

## The Strata editor

Open the **Parameters** tab of a Strata model. Nearly every setting moves VRAM between the expert cache and something else; the bar shows the split, and the total stays at the target. A blank field is **Auto**, Quartermaster's default (measured on Qwen4-35B-A3B), shown in the field itself.

| Setting | What it does |
|---|---|
| Context window | `--max-context`. The KV for the whole window is reserved up front, out of the expert cache. Up to the model's trained window (1M for Qwen4); prompt reading slows past about 320K. |
| Parallel slots | Serve several conversations at once (Strata's batch mode). Each slot reserves a full window of KV out of the cache, and saved conversations are off while it is above 1. |
| Target VRAM | The budget Strata fills. Auto is the global target. |
| KV cache type | `--kv`. Smaller types leave more expert slots. On Qwen4, int8 read prompts about 10% faster and fp16 decoded 10-15% faster. |
| Draft tokens, MTP draft head | `--spec` and `--mtp`. Auto is 3 tokens drafted by the model's MTP head. Turning the head off frees its weights and KV for experts, at the cost of decode speed. |
| Prompt chunk | `--prefill`. How much of a prompt each step reads; the chunk borrows its room from the expert cache while a prompt is read. Auto is `auto:32768`, and `auto:20480` once the context times the parallel slots passes 128K, where the KV has already taken much of the cache. |
| RAM to keep free (GiB) | `--ram-keep-gib`. Strata copies the experts into RAM only while this much stays free, and reads the rest from the model files. Auto keeps 8 GiB free. |
| N-gram table | Only for models with an n-gram (PLE) table, such as split Qwen4 builds. Auto lets the engine choose, Stream from disk always reads it from the file, Keep in RAM loads it whole and counts it against your RAM. |
| KV streaming | `--kv-resident`. Keeps a 20K, 32K or 64K window of each attention layer's KV in VRAM and the whole KV in pinned RAM; the VRAM it frees goes to experts. Helps only above the window, costs some decode speed, and the pinned RAM cannot be paged out. |
| Picture reader | Where an attached picture is read, using the projector from your models folder. In RAM (the default) uses no VRAM; On GPU takes about 1.5 GB from the cache and is faster. Hidden when setup already configured pictures. |
| Save KV cache to disk | See below. |

**Variants** work as on any other model: each is served as `<id>-<name>` from the same run config and inherits every setting it leaves blank, so a 256K variant and a lean 32K one can sit side by side.

**The estimate learns.** Strata reports nothing before it loads, so a model that has never loaded shows its whole budget as one block. After the first load Quartermaster reads the split from Strata's load log and the bar shows the real expert cache, KV and scratch.

## Saved conversations

Strata answers the same slot API as llama.cpp, so the KV-cache disk save works with it: turn on **Save KV cache to disk** in the model's editor (and the slot cache in settings). A conversation is saved when the model is swapped out and restored instead of reprocessed when it comes back, at about 1.2 GB per 63K tokens. Restores are exact only: a conversation comes back whole or is read again from the start. Not available while Parallel slots is above 1, because Strata refuses saves in batch mode. See **KV-cache disk save (survive eviction)**.

## Troubleshooting

- **The load fails with an odd one-line error.** Quartermaster quotes Strata's last error line, which is often a harmless "PCIe probe failed" warning. The real error is in the Strata folder's `install\strata-<model>.log`, or on the **Log** tab of the model's page.
- **"no ROCm-capable device is detected"** on a PC with an integrated GPU. Strata's setup counts display adapters, including the iGPU, while ROCm counts only the cards it supports. When ROCm lists exactly one card Quartermaster picks it by itself; otherwise set `strataHipOrdinal` under `settings` in `quartermaster-generate.yaml`.
- **"this engine has no GPU kernels for" a quant type.** The model's experts use a type (some IQ1/IQ2 quants) this Strata build cannot run. Use llama.cpp for that file, or a quant made of types Strata supports.
- **Loading takes a while.** A first load fills RAM with experts and can take a minute or more; Quartermaster waits up to 10 minutes.
- **One GPU only.** Strata runs on a single card.
