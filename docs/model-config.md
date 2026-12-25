<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Per-model configuration (the Parameters tab)

Every model has its own page. On **Models**, pick a model and press **Adjust** (or double-click its row), or open it from the side menu while it runs. The **Parameters** tab lets you tune **every parameter the backend supports for that model**. What Quartermaster worked out by itself is the starting point, and anything you touch becomes a per-model override.

The panel at the right, **What it will take**, shows how much memory the model will need with the settings as they stand, split into **Model**, **Conversation**, **Working space** and **Other**. It is worked out again while you drag, before anything is saved.

The ones you will reach for first, under **Memory**:

- **Context**: how many tokens the model can keep in mind. More context needs more memory. The slider says up to where it still fits on the card, and its red part does not fit.
- **Expert layers in main memory** (mixture-of-experts models) or **Layers on the graphics card** (others): how the model is divided between the card and main memory (`--n-cpu-moe` / `-ngl`).
- **Memory it may use**: a budget (the target VRAM for this model); Quartermaster places the model to fit it. Lower means more in main memory, so slower, but it leaves room for a game or another model.

The number on a slider is its knob: drag it, or use the arrow keys. **Automatic** above a slider hands the choice back to Quartermaster.

Under **General** are the name shown in lists and the **Backend**, the program that runs the model (llama.cpp, vLLM, ...). Leave it on auto or pick one; see the Backends article. Settings are stored per backend.

The rest is grouped under **Speed**, **Behaviour**, **Files and lists** and a folded **Advanced**, and which ones appear depends on what kind of model it is (text, picture, speech, embedding...): the size of the conversation cache and whether it lives in main memory, flash attention, guessing ahead (speculative decoding), thinking and its limit, restore points (context checkpoints), processor threads, answers at the same time (parallel slots), prompt batch, sampling, LoRA adapters, a custom chat template, and more. The question mark beside a name explains it and gives the flag it sets. Speculative decoding and parallel slots each have their own article (**Speculative decoding**, **Serving several users at once**).

- **Custom launch arguments**: your own flags, for anything the page does not model. If the backend accepts it, you can set it here. A flag typed here wins over the control for the same thing, which is then dimmed and shows the flag. **Final launch arguments** shows the complete command.
- **Variant**: other profiles of the same model (for example a different context) that apps can pick per request. Choose one at the top to edit it. See **Config variants (normal vs fleet-wide)**.

**Save** applies the changes. A running model keeps answering with its old settings, and the new ones are used from its next load. **Reset** removes everything set by hand. Leaving with unsaved changes asks whether to save or discard them.

The other tabs of the page are **Now** (what the model is doing, its speed, how full its context is, and the command it was started with), **Requests** and **Log**.
