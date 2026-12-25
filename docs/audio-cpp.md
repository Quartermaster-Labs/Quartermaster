<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# audio.cpp (speech, transcription and music models)

**audio.cpp** is one engine that runs speech synthesis (TTS), transcription (ASR), music generation, stem separation and music-to-score reading. Quartermaster ships support for it as a backend, so a single install gives you many model families instead of one engine per model type. It is an open-source project (`audio.cpp`); Quartermaster launches its `audiocpp_server` binary.

**Which tabs use it.** The playground's **Speech**, **Transcription** and **Music** tabs. A speech or transcription model from audio.cpp appears next to the other engines' models in the same pickers; the **Music** tab runs only on audio.cpp (ACE-Step, MiniMax Music 3, YuE2, HTDemucs, SheetSage2). See *Speech and transcription* and *Music (create, edit, stems, scores)*.

**Installing the engine.** Open **Settings -> Backends** and look under the **Audio** tab of the managed catalog. The catalog has Vulkan, CUDA, Metal and CPU builds, and Quartermaster matches one to your system like it does for other backends. Pick one, then **Install latest** or pick an older release. Updating, switching the active build and rolling back work like every other managed backend (see *Backends*). Link downloads in **Music** also need **yt-dlp**, a separate tool in the **Tools** tab.

**Getting models.** The engine ships with a `model_specs` catalog describing every model family it knows. Quartermaster reads that catalog from the **installed** copy, so the list always matches the build you have, and an install without audio.cpp simply shows nothing extra. It is much bigger than most backends: dozens of families (the v0.9.3 release describes over a hundred downloadable model packages), of which Quartermaster currently knows how to run about 70.
- In the **Models** page, **Audio** group, the **TTS** and **Transcribe** categories list the audio.cpp families in the same rows as Hugging Face results. Open one to see its package: a family is downloaded as a set, including side files such as a vocabulary or a forced aligner, so you never end up with a half model.
- Music models (ACE-Step, YuE2 and the rest) come from the **Music** category, which searches Hugging Face.
- A family this build cannot serve yet still appears with a reason line instead of being hidden.
- Once a model is downloaded it appears in the playground pickers; regenerate the config if it does not.

This catalog lookup, like the rest of the model browser's config editing, needs `-generate` mode.

**What it can do, in practice.**
- **Speech:** many voices and languages. Some families can **clone** a voice from a short sample (Qwen3-TTS Base, for example); see *Speech and transcription*.
- **Transcription:** speech to text, with word or segment timestamps through the API.
- **Music:** generation, edits, stems and scores (see *Music (create, edit, stems, scores)*).
- Not everything audio.cpp can do is wired: voice conversion, codecs, stand-alone forced alignment (an aligner is only used as a companion for transcription timestamps), diarization and speech-to-speech families are in its catalog but Quartermaster does not serve them yet.

**Good to know.**
- Each audio.cpp model runs in its own process, one model at a time, so loading it can evict other models like any swap does. Quartermaster keeps its single scheduler and does not use the engine's own multi-model mode.
- Quartermaster writes the engine's JSON config itself when the model starts, so there is nothing to hand-edit.
- The engine's raw task endpoint reads file paths off the server, so Quartermaster never exposes it. The music routes take audio inline instead and stage it in a private temp folder that is cleaned up afterwards.

**Troubleshooting.** If **Voices** or **Transcription** on **Discover** shows no audio.cpp rows, check that the backend is installed under **Settings -> Backends -> Audio** and that Quartermaster runs with `-generate`. A model that downloads but does not load usually needs a companion file; the model's detail view lists the whole package.
