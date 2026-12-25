<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Speech and transcription

Three rooms of the playground cover audio: **Voice** (text to speech), **Transcription** (speech to text) and **Music** (see *Music (create, edit, stems, scores)*). Speech and transcription models come from several engines: **qwentts.cpp** and **TTS.cpp** (Kokoro and others) for speech, **parakeet.cpp** for transcription, and **audio.cpp** for both (see *audio.cpp (speech, transcription and music models)*). The pickers list whatever you have installed, whichever engine it runs on.

**Speech (TTS)** is a small studio: type text on the left, pick a voice, and each generation becomes a waveform card in the clip library on the right. Cards can be played, edited (which regenerates), regenerated, downloaded (WAV), or deleted; a volume slider and Auto-play toggle sit pinned at the bottom, and clips are saved per user as threads.

How voices work depends on the model kind (auto-detected):
- **Base model** - one default voice, plus **voice cloning**: click *Clone a voice*, give it a name, and either read the on-screen passage aloud (the browser records your microphone) or upload a WAV/MP3 sample. Cloning works from the sample **and its transcript**: reading the on-screen passage supplies the transcript for you, and for an uploaded sample you type it in. Some models (Qwen3-TTS Base, for example) refuse a voice saved without one. Cloned voices are saved and reusable, and can be deleted. Cloning works with qwentts.cpp and with audio.cpp's clone-capable models; with audio.cpp a sample may be at most 5 MB.
- **Custom-voice model** - ships its own set of named speakers; pick one from the list (no default).
- **Voice-design model** - no fixed speakers. Instead you pick a **style preset** (a written description like "a calm elderly man with a slight rasp"). Several presets ship built-in, and you can *Design a voice* to save your own.

Use the refresh button by the voice list to reload the voices a model actually offers. For audio.cpp models the list is read from disk, so it works without loading the model first.

**Transcription (STT)** turns speech into text with a speech-recognition model. Pick the model at the bottom (**Select a transcription model...**), then use one of two modes:
- **Live mic** - press **Start listening** and speak. The text updates every few seconds as you talk and may revise itself while it settles; it fixes at each pause. **Stop** ends the run and saves the whole transcript to the library.
- **File** - drop or choose an audio file and get its transcript.

Transcripts collect in a library on the right, where each one can be copied or downloaded as a `.txt` file.

**Links.** The Transcription tab does not take a pasted link. The **Music** tab does (it fetches the audio with yt-dlp), and your own scripts can use `POST /v1/tools/media/audio` (see *Tools API*) to fetch a page's audio and send it on. For a YouTube video's own captions, see *YouTube*.

**Word timestamps (API only).** Ask for per-word or per-segment times by sending `response_format=verbose_json` with `timestamp_granularities[]=word` (or `segment`) to `POST /v1/audio/transcriptions`. This works with audio.cpp and parakeet models; with audio.cpp the upload must be a WAV file. Quartermaster converts the audio to 16 kHz mono itself, which is what keeps the times right. Plain requests skip the extra alignment pass, because it roughly doubles the work. Two things to know: Qwen3-ASR needs the **Qwen3-ForcedAligner-0.6B** GGUF in your models folder (the request fails with a message naming it if it is missing), and audio.cpp reads long audio in 15-second windows, so a word on a window edge can occasionally be dropped.

Both studios use the same on-demand loading as every other model - the first request loads the model.

**Pronunciation**: TTS quality depends on how the model turns text into sounds. Kokoro builds ship in two flavours - one that phonemizes with **espeak-ng** and one with a smaller rule set baked into the model file (usually marked `no_espeak`). The baked-in one mangles a whole class of everyday words ("messages" comes out as "messi"), so prefer the espeak build if you have the choice. It also matters for **non-English voices**: Kokoro ships packs for British English, Spanish, French, Hindi, Italian, Japanese, Portuguese and Mandarin, and only the espeak build can phonemize them - the baked-in rule set is English-only, so those voices read foreign text with an English accent.

Kokoro takes **no emotion or pause markup**. SSML tags, `<break>`, or bracketed stage directions are not commands to it - they get read out loud as words. Punctuation is the only control you have: commas and semicolons produce a real pause, and sentence-ending marks split the text into separate spoken chunks. For expressive speech you need a model built for it (a voice-design or style-prompt model) rather than markup.
