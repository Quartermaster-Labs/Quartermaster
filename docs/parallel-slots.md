<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Serving several users at once (parallel slots)

A **slot** is one conversation a llama.cpp model can hold at the same time. By default a model has one slot, so a second request waits for the first. Raising **Parallel slots** lets several users, agents or scripts talk to the same loaded model at once, each with its own context.

The Chat tab runs one turn per user at a time, so slots matter for API clients, agents and several people sharing one model (see the HTTP API article). It does not make a single chat faster.

## Setting it

Open a model's cogwheel and set **Parallel slots** in Launch parameters (on the Default tab, or on a variant to give just that variant its own). Empty means 1. The ceiling is **Max parallel slots** in Settings > **Memory & Eviction** > **Advanced** (collapsed), 16 by default. That is a guard against typos, not a memory limit: the VRAM estimate charges every slot, so your card decides how many really fit. Raise it for a fleet of many short-context agents.

## The context is per slot

The **Context** you set is the window **one** conversation gets. With N slots, Quartermaster reserves N times that window of KV cache, and the editor shows the context as "per-slot x slots". Consequences:

- On an auto-sized context, raising the slots shrinks the window each conversation gets, because the same VRAM is divided among them.
- A context you pin stays exactly as set. 13 slots pinned at 10,080 tokens each stays 13 x 10,080, which is a legitimate setup on a 24 GB card with a small model. Combined with a pinned placement this can exceed the card; the VRAM estimate shows a warning ("Lower the context or the parallel slots").
- Each slot also carries small fixed costs on some architectures (recurrent state, sliding-window cache), which the estimate includes.

Quartermaster runs the slots with separate caches, not a shared pool. In a measurement on ROCm with 4 slots on roughly 7k-token prompts, a shared pool gave about 15 tokens per second per user (30-40 aggregate) and separate caches about 55 each (around 180 aggregate), so separate is what you get.

## Slots and the disk KV cache

With the Slot KV cache feature (see its article), Quartermaster itself decides which slot serves which conversation: it prefers the slot that already holds that conversation, then any free slot, then the least recently used slot that is not mid-generation. Each chat gets its own saved file, and saving one slot does not block the others. A request that is not tied to a conversation runs in a throwaway slot and leaves it empty afterwards, so one-off calls do not evict anyone's context. Clients that send a conversation or session id get the best reuse.

## Strata

On Strata (see its article), **Parallel slots** runs several requests at once as well, but each slot is an extra session the size of the context window and its memory comes out of the expert cache. Batched Strata does not save slots to disk and does not draft with MTP. For many concurrent users, llama.cpp slots have measured better.

## Tips

- Pick slots from how many conversations are actually active at once, not how many users exist. Idle slots still hold reserved memory.
- Keep the per-slot context as small as your use needs. Short-context agents fit many more slots than long documents.
- Check the VRAM estimate bar after changing slots or context; the KV segment grows with each slot.
