<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Multiple ports & per-port model catalogs

Quartermaster can expose **several listen ports** from one process, each showing a different subset of models - e.g. an 'assistant' port and a separate 'tools/judge' port.

**To give a model a port of its own**, type it in **Port** on the model's **Parameters** tab, under **Access and requests**, and save. The port opens right away, no restart. An app pointed at it sees only the models that name that port. Models can share one, a variant can have another than Default, and all of them stay reachable on the main address too. A port that is already in use is refused when you save.

- **Per-port catalogs**: a request to a listener only sees (and can load) the models assigned to that port; `/v1/models` is filtered per port.
- **One shared GPU budget**: all listeners share ONE scheduler and VRAM accounting, so loading a model on one port can still evict a model loaded via another - there is a single GPU, not one per port. That shared accounting is the whole reason to use ports instead of running separate instances.
- **By hand in the config**: `listenPort:` on a model is what the **Port** box writes. The older `listeners:` block maps a bind address to swap groups instead (groups are auto-derived from model-name globs at autogen time) and requires the group router. It replaces the main address, so list that one too.
- **Access**: an API key can be scoped to specific models, which intersects with a port's catalog - see the api-keys article.

Changing an address in the `listeners:` block needs a restart; its model scoping updates live on config save.
