<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Per-model configuration (the Parameters tab)

Every model has its own page. On **Models**, pick a model and press **Adjust** (or double-click its row), or open it from the side menu while it runs. The **Parameters** tab lets you tune **every parameter the backend supports for that model**. What Quartermaster worked out by itself is the starting point, and anything you touch becomes a per-model override.

The list at the left holds the model's **variants**: **Default**, which the others follow, and other profiles of the same model that apps can pick per request. Each shows its size and what sets it apart. Pick one to edit it, or press **+** to add one. On a variant, the parameters it sets itself are marked with an orange dot and have an arrow back to Default; **Only its own** hides the rest. See **Config variants (normal vs fleet-wide)**.

The two bars at the top show what the model will take with the settings as they stand. They are worked out again while you edit, before anything is saved.

- **VRAM**: **Weights**, **KV cache**, **Compute buffer** and **Other** (drafter, projector and a safety margin).
- **RAM**: layers or experts that run on the CPU, a KV cache or projector kept in RAM, and llama.cpp's own **host buffers**, which every load has. Host buffers are measured once the model has been loaded, and an upper bound before that. **Prompt cache** is not counted: it starts empty and grows up to its limit (`--cache-ram`, 8 GB unless you set it).

Parameters have the names their engine uses. Point at a name for the flag it sets, what it does, and what happens when it is left empty. The ones you will reach for first:

- **Context size** (`-c`): how many tokens one conversation can hold. More context needs more memory. The slider says up to where it still fits on the card, and its red part does not fit.
- **CPU MoE layers** (`--n-cpu-moe`, mixture-of-experts models) or **GPU layers** (`-ngl`, others): how the model is divided between VRAM and RAM.
- **Target VRAM**: a budget for this model; Quartermaster places the model to fit it. Lower means more in RAM, so slower, but it leaves room for a game or another model.

The number on a slider is its knob: drag it, or use the arrow keys. **Automatic** above a slider hands the choice back to Quartermaster.

All of them are on one page, in sections: **Basic** (what you change most), **Prompt cache and sessions**, **Reasoning and sampling**, **Speed**, **Memory and devices**, **Files**, **RoPE and SWA**, **Access and requests** (name, port, request limit, visibility, and rules for what apps send) and **Launch** (your own arguments and the final command). Which ones appear depends on the kind of model and its **Backend**, the program that runs it (llama.cpp, vLLM, ...). Settings are stored per backend. Speculative decoding and parallel slots each have their own article (**Speculative decoding**, **Serving several users at once**).

- **Custom launch arguments**: your own flags, for anything the page does not model. If the backend accepts it, you can set it here. A flag typed here wins over the control for the same thing, which is then dimmed and shows the flag. **Final launch arguments** shows the complete command.

**Save** applies the changes. A running model keeps answering with its old settings, and the new ones are used from its next load. **Reset** removes everything set by hand. Leaving with unsaved changes asks whether to save or discard them.

## Changing what apps send

Two parameters under **Access and requests** edit every JSON request before the model sees it (a form with an uploaded file is passed on as it is). They need no reload of the model:

- **Strip params**: request fields to remove, separated by commas. `temperature, top_p` makes the model use its own sampling whatever the app asks for.
- **Set params**: fields to set, one per line, over what the app sent. Nested fields work too:

```
top_k: 20
chat_template_kwargs:
  enable_thinking: false
```

`model` can be neither removed nor set. On a variant, **Set params** is added to Default's and **Strip params** replaces Default's (`none` strips nothing).

The other tabs of the page are **Now** (what the model is doing, its speed, how full its context is, and the command it was started with), **Requests** and **Log**.
