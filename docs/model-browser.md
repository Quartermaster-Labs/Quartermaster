<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Model browser (Hugging Face)

**Discover** in the side menu searches Hugging Face, shows how each file would run on your GPU, and downloads the one you pick straight into your models folder. Nothing else is needed: when a download finishes the model appears in **Models** by itself (the config regenerates, see **Automatic config generation**).

## Finding a model

- It opens already showing the most downloaded repos. Type in the box and the list narrows as you type; **Enter** searches at once and the refresh button next to the box re-runs the current list.
- The tabs along the top are the kinds from the **Models** page (**Chat**, **Pictures**, **Video**, **3D**, **Cut-outs**, **Music**, **Voices**, **Transcription**, **Embeddings**, **Decisions**), plus **All**. Each searches only that kind of model.
- **Popular / Liked / Newest** beside the box sets the order.
- The list keeps loading as you scroll. Switching tabs and back restores where you were for a few minutes.
- Some models ask you to accept their terms first. Their page says so: do that on Hugging Face, and add a token (below).

**Filters** (a button that shows how many are off their default):

- **New releases only:** published in the last 14 days. Off by default.
- **Max size:** hides repos whose name states a size above the cap (120B by default). A repo that does not state its size is shown, not hidden.
- **Min downloads** and **Updated within** (these two narrow what was already fetched).

If your filters hide everything, the page says so and offers to reset them.

## Picking a file

Click a model to open it over the list. At the top is the file that is **best for this machine**, with one button to download it. Usually that is all you need.

Under **Files** is every version, with its size, a bar against the memory you allow, and whether it runs on your card. **From its makers** is their own description. Versions of one model are grouped, and a split model is one row. A tick means you have it; if its makers replaced the file since, the row offers the new one. Files that cannot be loaded are hidden until you ask for them.

For text models the answer to "will this run on my card" comes from the file's own header, read without downloading it and planned against **Target VRAM (GB)** in **Settings**:

- **Fits**, with how much context there is room for.
- **Partly on CPU**: runs, but part of it sits in main memory, so it is slower.
- **Too big**.

Point at a row for the numbers behind it. For other kinds, and until the header has been read, the answer goes by size alone and is only a hint.

## Companions and projectors

- **Vision/audio projectors** (mmproj) are marked **For pictures**. Download one alongside the model you use it with.
- **Image and video models** need files beside the main weights (VAE, text encoders). **It also needs** lists them with sizes, and the ones you already have say so. A toggle, **Download them with the model**, lets you skip them if you would rather supply your own.
- Speech models from the audio.cpp catalog appear under **Voices** and **Transcription** as ready-made packages and download as one job, side files included.

## Downloading, pausing, resuming

Click the download icon on a row. Quartermaster checks there is enough free disk, then downloads with automatic retry. A second pick for the same repo (another quant, or a projector) is queued rather than refused.

The **Downloads** button at the foot of the side menu shows a live count. Its menu lists active jobs with a progress bar, speed and time remaining:

- **Pause** keeps every byte; **Resume** continues from where it stopped. A download interrupted by a restart or a dropped connection comes back as a paused job.
- **Cancel** deletes what was downloaded so far (it asks first).
- The last few finished jobs show where they landed; click the path to open that folder. **Open models folder** is at the bottom, and **Clear** dismisses finished rows without deleting anything.

A half-finished file is kept under a temporary name until it completes, so an unfinished download is never loaded as a model. Leftovers untouched for 14 days are cleaned up at startup.

## Where files land

In your models folder (set in **Settings**), one folder per repo under its publisher: `<models folder>/<publisher>/<repo>/`. Image-model companions go beside the weights so the config generator finds them together.

## Hugging Face token

Public repos need no account, but a token (read access is enough) unlocks gated repos such as Llama and Gemma and raises the rate limit. Create one at huggingface.co/settings/tokens and paste it under **Settings -> System -> Hugging Face token**. It is stored next to your config and never shown again; the model browser uses it from the next restart. If `HF_TOKEN` is already set in the environment, that one wins and the saved token is ignored (a warning appears under the field).
