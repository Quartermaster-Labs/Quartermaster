<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Speculative decoding (MTP, dflash, n-gram)

Speculative decoding makes a model generate faster without changing what it says. A cheap "drafter" guesses the next few tokens, the real model checks all the guesses in one pass, and the ones that match are kept. Every guess is verified by the real model, so this changes speed, not the answer. It helps decoding (the part where text streams out), not the prompt-reading phase.

## What Quartermaster picks for you

With **Auto** on (the default), Quartermaster decides per model:

- A model that ships a built-in **MTP head** (multi-token prediction), or has an MTP file beside it, gets **draft-mtp + ngram-mod**.
- Every other model gets **ngram-mod**.
- **DFlash** is never picked automatically (see below).

For reference, the project's own benchmark of MTP at draft depth 2 on a dense 27B model measured about 1.59x faster generation (58 tokens per second). The 1.6x figure on the Quartermaster site comes from the same measurement. Your speed-up depends on your model, hardware and what you are generating (code and quoting repeat more, so they draft better).

## The methods

- **draft-mtp**: uses the model's own built-in draft head. It is only offered for models that have one. It costs extra VRAM: a second context at your full context length (its cache grows with the window) plus its own working memory. Setting the draft cache types to match the main model's roughly halves that cache.
- **draft-dflash**: a separate small drafter model paired with the main model, for model families that publish one (DSpark is the same idea). It is only offered when a paired drafter is found. It needs its own weights on the GPU plus extra attention buffers, and was measured to cost about 1.4 GB on a dense 27B. In the project's measurements it only tied MTP on decode and cut prompt speed by about half, and in long sessions its extra memory pushed things into a slowdown, which is why Auto does not choose it. Use it deliberately if you have measured a gain.
- **ngram-mod**: needs no extra model and no extra VRAM. It looks for text that already appeared (code you pasted, quoted context, tool output being repeated) and proposes it again. It fills the gaps MTP misses, which is why it is paired with MTP.
- **ngram-map-k4v**: a hand-picked variant of the n-gram approach with its own tuning knobs, for experimenting.

draft-mtp and draft-dflash cannot be combined, because they share the single draft-model slot. The n-gram methods can be added to either.

## Changing it

Open a model's cogwheel and find the **Speculative** row under Launch parameters (on the Default tab and per variant). **Auto** hands the choice to Quartermaster. Turn it off to pick the chips yourself: **draft-mtp**, **draft-dflash**, **ngram-mod**, **ngram-map-k4v**. With no chip picked the row reads "none (speculation off)". When Auto is on and a DFlash drafter was found, a **Use DFlash/DSpark drafter** button lets you opt in.

- **Draft n-max** is how many tokens the drafter guesses per step. Defaults are 2 for MTP, 5 for DFlash and 2 for DSpark.
- Under **Advanced**: **Draft KV-K** and **Draft KV-V** (cache types for the draft context; empty matches the main model) and **Spec draft n-min**.
- The VRAM estimate bar has a **Draft** segment, so you can see what the drafter costs before loading.

## When it hurts

- **More guesses is not better.** Past the default, extra draft tokens are mostly wasted: on one measured model, depths 2, 3, 4 and 5 gave 1.14x, 1.09x, 1.01x and 0.94x. Leave Draft n-max alone unless you are benchmarking.
- **A model that only just fits.** If the drafter's memory would push part of a mixture-of-experts model off the GPU, Auto drops the drafter. On one measured MoE, MTP with some experts moved to the CPU cost about 23% of prompt speed. This only applies to Auto with an unpinned placement; if you pin the placement or the speculative setting yourself, your choice is respected.
- **Saved KV caches.** A KV cache saved to disk (see the Slot KV cache article) with MTP on cannot be restored by a launch with a different speculative setting; the saved file is discarded and the prompt is read again. Change the setting rarely if you rely on the cache.
- **Strata** (the Strata backend article) has its own MTP drafting; batched Strata slots do not draft.
