<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# GPU memory / VRAM

Quartermaster tracks GPU memory live; the bars at the foot of the side menu and on **Home** show how full each card is, and the VRAM budget already accounts for what the system and other apps hold, so its estimates target *free* VRAM.

**What the colours mean.** Each running model has its own part of the bar, with its size written beside it, and **Other programs** is what the system and other apps hold. On a model's own page and in the panel on **Models**, the model's part is divided further:

- **Weights**: the model itself.
- **KV cache**: the memory of the conversation, which grows with the context you allow.
- **Compute buffer**: scratch memory needed while computing.
- **Other**: the drafter and the vision projector, if it has them, and the safety margin.

With several cards there is one bar per card, named after it. A model split over cards shows its share on each; that division is worked out from the split it was started with, because the driver only reports a total.

- Llama-server or sd-server processes that Quartermaster did not start (a stray llama.cpp) count as other programs too, so it won't overcommit.
- If a model won't load or crashes on load, the usual cause is **not enough free VRAM**. Lower that model's **Target VRAM** (which moves more of it to RAM) or its **Context size** on its **Parameters** tab, or unload other models. The server-wide **Target VRAM** and **Headroom** live in dashboard Settings - raise Headroom if loads succeed but OOM moments later.

With more than one GPU, the budget is pooled across the cards: see **Multiple GPUs**.
