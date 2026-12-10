<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# The Models page

The **Models** page (the Models entry in the left rail) lists every model in the catalog as one table. This article covers the page itself. For how models load and swap see **Loading and swapping models**; for what the cogwheel editor changes see **Per-model configuration**. Live models, their VRAM and request counts are on the Dashboard, not here.

## Finding a model

- **Group tabs** along the top split the catalog by kind: **Text** (LLM, Embed, Decision), **Visual** (Image, Video, 3D, Segment) and **Audio** (Music, TTS, Transcribe). Each shows how many models it holds. Under them a row of pills picks the category inside the group. Empty groups and categories are hidden. Coming back to a group reopens the category you last used in it.
- **All / Loaded / Idle** at the right narrows the table to everything, models that are running now, or models that are not.
- **Search**: the magnifier in the **Model** column header opens a filter box (or press `/`). Escape clears it. It stays open while it has text in it, so an active filter cannot hide behind an icon. If nothing matches the table says so and offers **Clear filter**.
- On a narrow window the buttons at the right fold into a three-dots menu called **Table options**. It holds the same things.

## Names, ids and unlisted models

- **Name / ID** flips every row between the friendly display name and the raw model id (the string API clients send as `model`). The button shows what you are currently looking at. The folded menu calls it **Show ids** / **Show names**.
- **Hide unlisted / Show unlisted** controls models marked `unlisted` in the config: they still work when asked for by id, but are left out of the `/v1/models` catalog that apps see. Quartermaster marks the variants it makes itself (context tiers, vision twins) that way. They are shown by default, dimmed. Hiding them gives a tidier table; the setting is remembered in this browser.

## One row per model

Quartermaster reads the model's own file header to decide which files are the same model, so every quantisation of one model is one row, not several.

- The **Quant** pills on a row switch which quantisation the row shows. **Size** (weights on disk), **VRAM** (estimated at the model's configured context) and **RAM** (the part that will not fit in VRAM) follow the pill. The arrow next to the name expands one sub-row per quantisation so you can compare them side by side.
- Other pills are **variants** of the same file: a **Default** plus any profiles made in the config editor (a longer context, a vision twin). Pick one before pressing Load or Chat to act on that variant.
- A model whose quantisation cannot be read gets a pill showing the weight type found in the file, or a note that the type is unrecognised.
- **Finetunes** of one base model (say several tunes of the same 27B) get their own rows, because they are different weights, but sit together under a tinted vertical strip on the left carrying the family name. Hover it for a reminder.
- A dash in **Size**, **VRAM** or **RAM** means the value is not known or not modelled for that kind of model (it does not mean zero). The estimates are written when the config is generated, so a freshly added file can show a dash until the next rescan.

## Ordering

- Click a column header to sort: ascending, then descending, then off (the catalog's own order). Sort order is remembered.
- The **star** column pins a model to the top. A pin belongs to the model, so it survives switching quantisation or variant.
- Loaded models always float above the sort (but below the pins), and their row is lit: green when ready, amber while loading or unloading.

## Row buttons

Each row has up to four buttons.

- **Chat** (its label depends on the kind: **Generate** for images, video and 3D, **Speak** for TTS, **Compose** for music, **Transcribe**, **Decide**): loads the model and opens the playground on the right tab with it selected. In the app window it opens a tab. It is absent for kinds the playground has no tab for (embeddings, segmentation).
- The **cogwheel** opens the config editor.
- **Load** starts the model now; while it loads the button becomes **Cancel**.
- The **trash can** deletes the selected quantisation's weights from disk. Quartermaster first lists what will happen: the files and their total size, the catalog entries that disappear with them, models it will unload first, other models that name this one (for example as a draft model) and will lose it, and files it will keep. Companion files nothing else uses (such as a vision projector) are offered as a tick box. Nothing is removed until you confirm, and it cannot be undone. Only files inside the models folder can be deleted from here, and a model with no weights file cannot be; delete anything else by hand.

## Folders

- The **folder** button sets where this category's models are looked for. Without one, the category uses the shared models folder. A small **x** appears when the category has its own folder, to go back to the shared one. Changing it rescans and reloads the config.
- On the **LLM**, **Image** and **Video** categories a **LoRA** button sets the folder adapters are read from. For image and video it is handed to the backend, and each request picks from it. For text models it is only where bare adapter filenames in a model's config are looked up. An **x** returns to the default folder.

## Peer models

If the config lists peers, their models appear below the table under **Peer models**, grouped by peer, as plain read-only tags. They have no buttons here. See **Peers (remote servers in your catalog)**.
