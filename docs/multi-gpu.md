<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Multiple GPUs

On a machine with more than one usable GPU, Quartermaster pools them into one VRAM budget and splits a model that is too big for one card across all of them. It is on by default and needs no setup. On a single-GPU machine none of it does anything.

## What happens automatically

1. **Eligible cards are found.** Quartermaster reads each adapter's memory live. A card smaller than **Min GPU VRAM** (3 GB by default) is ignored.
2. **One pooled budget.** The sizer plans against the sum of the cards' free memory, not the single biggest card. Every card past the first is charged a fixed overhead for its own runtime, and the card with the most capacity is treated as the main one because some costs (the output layer, the runtime context) live on one card only. This is what keeps a two-card plan from running out on the smaller card while the total looks comfortable.
3. **The split is written into the launch command** of llama.cpp models: `-sm layer` (whole layers go to each card), `--tensor-split` with the ratio between the cards, and a `--device` list naming the cards. The ratio is worked out from what each card can really hold after its fixed costs, so every card fills up at the same moment.
4. **The ratio is re-tuned at launch.** The config is planned from a quiet reading, but when a model actually starts Quartermaster re-reads each card's live free memory and rewrites the ratio, so layers do not go to a card another model is sitting on.
5. **Single-GPU backends are pinned.** Image, speech, transcription and embedding servers have no split of their own. On a multi-GPU machine each is pinned to the main card, so it lands where the budget said it would.

Layer split is chosen deliberately over row split: row split needs a fast link between the cards, which ordinary desktop pairs do not have.

## Settings (dashboard Settings, Memory & Eviction)

Under **GPU usage**:

- **Split models across GPUs**: the master switch (`multiGpu`, on by default). Off pins every model to the one card with the most free memory, budgeted as a single GPU. A note beside **Target VRAM** shows each card's size when there are several, for example 24 + 12.

Under **Advanced** (explicit **Apply**):

- **Min GPU VRAM (GB)**: the smallest adapter that counts. Raise it above a card's size to keep that card out of the budget entirely.
- **Shared memory** (`sharedMemory`: auto, on, off): whether system memory a GPU can address counts toward its budget. Auto counts it only for an integrated GPU, whose real memory is exactly that. A discrete card's aperture onto system RAM is much slower than its own VRAM, so it is never budget unless you force **on**. Use **off** if auto wrongly treats a card as integrated.
- **Pool integrated GPU** (`poolIntegratedGpu`, off by default): let an integrated GPU take part in a split beside a real card.

These live in the `settings` section of the generate file (`multiGpu`, `minGpuVramGB`, `sharedMemory`, `poolIntegratedGpu`) if you prefer to edit by hand.

## Integrated GPUs

- A machine whose **only** GPU is integrated (a laptop or APU) uses it with the whole budget, shared system memory included.
- A machine with a real card **and** an integrated GPU does not split onto the integrated one by default, because layers on it run slower than the ones it would take from RAM. Turn on **Pool integrated GPU** only if you have measured that it helps.
- Whether a device is integrated comes from the driver where it can say so (on Linux, the kernel's own answer), then from its name (Ryzen, Radeon Graphics, a Radeon M or S model number), then from a memory-shape guess. The integrated adapter's small dedicated memory on Windows is expected to show up in the list and is simply left out of the split.

## Per model (the Parameters tab)

On a llama.cpp model's **Parameters** tab, **Graphics cards** takes your own per-card ratio, and **Advanced** has:

- **Split mode** (`-sm`): auto, none, layer, row or tensor.
- **Graphics cards** / **Tensor split** (`-ts`): the ratio, such as `3,1`. Empty means the ratio Quartermaster worked out.
- **Main GPU** (`-mg`): the primary card. Only used with split mode none or row; the default layer split ignores it.

Setting your own **Tensor split** means you own the numbers: Quartermaster then stops naming the devices, because your ratio is positional against the list the backend would enumerate itself.

**Runs on** on the same tab is not a GPU picker. It only chooses **GPU** or **CPU only**, which launches with no GPU at all (the model and its cache sit in RAM, and it is admitted against the RAM budget instead of VRAM). For audio.cpp models there is a separate **GPU device** field, the adapter number within the backend it was built for; auto picks the first discrete GPU.

## Device names

The numbers in the launch command are the backend's own, not the operating system's. llama.cpp names devices by backend and position, such as `CUDA0`, `Vulkan1` or `ROCm0`, and the order can differ from what Windows, nvidia-smi or rocm-smi show. Quartermaster asks the backend itself for its list (`--list-devices`) and matches by adapter name, and it runs that probe in PCI-bus order for CUDA so the numbers match the launch. A build with several backends (for example ROCm and Vulkan) lists each card once per backend; Quartermaster draws the whole mapping from one of them.

## Limits worth knowing

- If a card cannot be matched to a backend device, Quartermaster falls back to an unnamed split. If it can see the backend would list a different number of devices than it planned for, it omits the split flags entirely rather than guess. Check the composed command in the editor when a multi-GPU launch behaves oddly.
- There is no "run this model on GPU 2" picker. You can approximate one with split mode none plus **Main GPU**, or launch arguments, but the sizer still budgets the whole pool.
- Speed with a split is limited by the slower card and the link between them. Two mismatched cards are not twice as fast as one; the point is fitting a model that would not fit.
- Image, video, speech and embedding models run on a single card. The split is built for llama.cpp models.
