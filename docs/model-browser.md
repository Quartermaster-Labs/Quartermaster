<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Model browser (Hugging Face)

**Browse** in the left rail searches Hugging Face, shows how each file would run on your GPU, and downloads the one you pick straight into your models folder. Nothing else is needed: when a download finishes the model appears in **Models** by itself (the config regenerates, see **Automatic config generation**).

## Finding a model

- It opens already showing the most downloaded repos. Type in the box and the list narrows as you type; **Enter** searches at once and the refresh button next to the box re-runs the current list.
- The **category tabs** along the top are the same as on the **Models** page (**LLM**, **Image**, **Video**, **3D**, **Segment**, **Music**, **TTS**, **Transcribe**, **Embed**, **Decision**), so what you browse and what you own use one vocabulary. Each tab searches only that kind of model.
- The list keeps loading as you scroll. Switching tabs and back restores where you were for a few minutes.
- A lock icon on a repo means it is gated: accept its license on Hugging Face first (and add a token, below).

**Filters** (a button that shows how many are off their default):

- **Sort:** Popular, Liked or Newest.
- **Trendy:** only repos first published in the last 14 days. Off by default; turn it on to see new releases rather than the all-time chart.
- **Max size:** hides repos whose name states a size above the cap (120B by default). A repo that does not state its size is shown, not hidden.
- **Min downloads** and **Updated within** (these two narrow what was already fetched).

If filters hide everything you see "all N results are hidden" with a **Reset**, rather than an empty list.

## Picking a file

Click a repo to open its page: description, then a table of its files (**File**, **Size**, **Estimate**). Quantizations of one model are grouped, and a split model is one row. Files you already have are marked as downloaded; one that changed upstream shows an update button. **Show all N files in this repo** reveals the non-loadable ones.

The **Estimate** column answers "will this run on my card". For text models it reads the file's header from the hub without downloading it and plans it against your VRAM target (**Target VRAM (GB)** in **Settings**), then says one of:

- **fits, 32k context** (green): fits fully on the GPU, with how much context is left over (or **max**).
- **partly on CPU, 8k context** (amber): runs, but some layers sit on the CPU, so it is slower.
- **too big** (red).

Hover a row for the numbers behind it. Until the header has been read, or for non-text models, you get a plain size-based verdict (**fits on GPU**, **spills to CPU**, **too big**) that is a hint rather than the real sizer.

## Companions and projectors

- **Vision/audio projectors** (mmproj) show as a **projector** badge. Download one alongside the model you use it with.
- **Image and video models** need files beside the main weights (VAE, text encoders). A box titled **This model also needs** lists them with sizes. Parts you already have show as **on disk**. A toggle, **Download them with the model**, lets you skip them if you would rather supply your own.
- Speech models from the audio.cpp catalog appear in the **TTS** and **Transcribe** tabs as ready-made packages and download as one job, side files included.

## Downloading, pausing, resuming

Click the download icon on a row. Quartermaster checks there is enough free disk, then downloads with automatic retry. A second pick for the same repo (another quant, or a projector) is queued rather than refused.

The **Downloads** icon in the status bar at the bottom of the window shows a live count. Its menu lists active jobs with a progress bar, speed and time remaining:

- **Pause** keeps every byte; **Resume** continues from where it stopped. A download interrupted by a restart or a dropped connection comes back as a paused job.
- **Cancel** deletes what was downloaded so far (it asks first).
- The last few finished jobs show where they landed; click the path to open that folder. **Open models folder** is at the bottom, and **Clear** dismisses finished rows without deleting anything.

A half-finished file is kept under a temporary name until it completes, so an unfinished download is never loaded as a model. Leftovers untouched for 14 days are cleaned up at startup.

## Where files land

In your models folder (set in **Settings**), one folder per repo under its publisher: `<models folder>/<publisher>/<repo>/`. Image-model companions go beside the weights so the config generator finds them together.

## Hugging Face token

Public repos need no account, but a token (read access is enough) unlocks gated repos such as Llama and Gemma and raises the rate limit. Create one at huggingface.co/settings/tokens and paste it under **Settings -> System -> Hugging Face token**. It is stored next to your config and never shown again; the model browser uses it from the next restart. If `HF_TOKEN` is already set in the environment, that one wins and the saved token is ignored (a warning appears under the field).
