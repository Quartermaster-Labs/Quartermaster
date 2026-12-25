<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# The Models page

**Models** in the side menu lists every model you have. This article covers the page itself. For how models load and swap see **Loading and swapping models**; for changing a model's settings see **Per-model configuration**. What is running now is on **Home**.

## The list

- The tabs along the top split the models by kind: **Text** (Chat, Embeddings, Decisions), **Visual** (Image, Video, 3D, Cut-outs) and **Audio** (Music, Voices, Transcription), each with its count. A second row picks the kind inside the tab when there is more than one.
- **All / Running / Not loaded** narrows the list.
- **Find a model** filters by name. Press `/` to jump to it, Escape to clear it.
- Each row has the name, the file type and how many files and variants there are, a bar with how much of your VRAM it takes, the size of the file, and the memory it needs once loaded. A model that is running has a small fire above its bar.
- Click **Name**, **File** or **Loaded** to sort, again to turn the order round, and once more to go back to the usual order. The choice is remembered. Pinned models stay at the top, then the running ones.
- An empty value means it is not known, not that it is zero. The estimates are written when the config is generated, so a file you just added can lack one until the next scan.

Quartermaster reads the header of each file to decide which files are the same model, so all quantizations of one model are one row. Finetunes of one base model are different weights and get their own rows, listed together under the name of their family.

## The panel at the right

Click a row to see it at the right. Double-click it to open the model's own page. In a narrow window there is no panel and one click opens the page.

- **Load** / **Unload** (or **Cancel** while it loads), and **Adjust**, which opens its **Parameters** tab.
- A line saying what loading will do: how much it takes, and what has to make room.
- The VRAM divided into **Weights**, **KV cache**, **Compute buffer** and **Other**, and the **RAM** it takes.
- **Variants**: other profiles of the same file (more context, a vision twin). Pick one and the buttons act on it.
- **Files**: the quantizations you have. Pick one to see and load that one.

The three-dots button holds the rest: **Load and chat** (or **Load and use** for pictures, voices and so on), **Pin to the side menu**, **Copy its id** (the name apps send as `model`) and **Delete from disk**.

**Delete from disk** first lists what will happen: the files and their size, the entries that disappear with them, models it will unload, other models that use this one (for example to guess ahead) and lose it, and files it will keep. Companion files nothing else uses are offered as a tick box. Nothing is removed until you confirm, and it cannot be undone. Only files inside the models folder can be deleted from here.

## Folders and view

The three-dots menu at the top of the page:

- **Models folder**: where models of this kind are looked for. Without one of its own, a kind uses the shared models folder; **Use the shared models folder** goes back to it.
- **LoRA folder** (chat, pictures and video): where adapters are read from. For pictures and video each request picks from it. For text models it is only where bare adapter file names in a model's parameters are looked up.
- **Show ids** / **Show names** switches every list between friendly names and the ids that apps use.
- **Hide unlisted models** / **Show unlisted models**: unlisted models work when asked for by id but are left out of the `/v1/models` list that apps see. Quartermaster marks the variants it makes itself that way.

**Add a model** opens **Discover**, see **Model browser (Hugging Face)**.

## Models on other servers

If the config lists peers, their models are at the end of the list under the name of each server. They cannot be loaded or adjusted from here. See **Peers (remote servers in your catalog)**.
