<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Music (create, edit, stems, scores)

The playground's **Music** tab makes songs, reworks them, splits them into instrument stems and reads melodies into written scores. It runs on the **audio.cpp** engine (see *audio.cpp (speech, transcription and music models)*). The tab only lists the models you have installed; with none it says "No music models" and points you at the model browser.

**Modes.** A switch at the top of the left panel picks one of four modes, and each mode remembers its own model:

- **Create** - text to music. Describe the song in the box at the bottom (genre, mood, instruments, vocals) and press Enter. Models: **ACE-Step**, **MiniMax Music 3** and **YuE2**.
- **Edit** - rework an existing clip. Choose **Repaint** (regenerate a time window and keep the rest), **Complete** (continue or finish the clip) or **Cover** (restyle the whole clip at the same length). Model: **ACE-Step** only.
- **Stems** - split a clip into stems. No prompt is needed: pick a source and press play. Model: **HTDemucs**.
- **Scores** - your score library (see below). Needs no model, so it is always available.

A mode with no installed model is hidden.

**Source clip (Edit and Stems).** Use a take's **More** menu (**Edit this take**, **Split into stems**), **Upload a clip**, or paste a link (YouTube, SoundCloud and similar) and press **Fetch**. A link's audio is downloaded with **yt-dlp**, so that tool must be installed (see *Backends*). Links are capped at 15 minutes. For **Repaint**, drag the window across the clip or type **Start (s)** and **End (s)**; **Blend** (Conse, Balan or Aggre) and **Strength** tune how hard it rewrites. **Cover** has **Source strength**, which sets how much of the original structure it keeps.

**Lyrics and options.** The **Lyrics** box takes tags such as `[verse]` and `[chorus]`. **MiniMax Music 3 requires lyrics** and will not run without them. **Length (s)** is left on auto by default (YuE2 has no length setting: its song is as long as its lyrics). **Seed** is random unless you pin it; the seed actually used is saved with each take, so **Reuse settings** or **New take, new seed** reproduces or varies it. **Advanced** adds Steps, Guidance scale, Language, and for ACE-Step BPM, Key, Time signature and a negative prompt. Blank fields use the model's own defaults. YuE2 has a **Planning** choice: full plans the whole song first, melody plans only the tune, off goes straight to audio.

**Scores (reading a melody, singing over one).** **SheetSage2** reads a song's melody into an ABC score; **YuE2** can sing over a score. Use the **+** button in the box at the bottom to add a reference song (**Upload a song** or a link) or pick **From the library...**; the song is read in the background with no Run press. The score appears as a chip you can open, edit, or drop with X. When a read finishes, YuE2's Planning moves from off to melody (a score needs it). The **+** only appears while a score-taking model such as YuE2 is selected. The **Scores** mode lists every score you have read or uploaded (**Upload** accepts `.abc` files, 64 KiB each), shows it as notation with playback, copies or downloads it as `.abc`, `.mid` or `.musicxml`, and **Use in Create** sends it to YuE2.

**Takes and history.** Every result is a take card with a player, **Download** (WAV), and a **References** button showing what went into it (style, source clip, lyrics, score, settings). Stems come as separate players, each downloadable. Takes are saved per user as threads, so a reload keeps them. The **Auto-play** toggle and one **Volume** slider sit above the takes.

**Limits.**
- A render is one request: it runs to the end, and **Stop** cancels it by stopping the model process, so the model reloads next time.
- Uploaded audio must be WAV (the playground converts MP3, FLAC and OGG to WAV in the browser) and under 256 MB.
- ACE-Step edits longer than about 24 seconds fail on AMD Vulkan cards (a 2 GB buffer limit), and the server says so.
- A score is ignored by YuE2 if Planning is off, so the server rejects that combination.
- SheetSage2 and YuE2 are released for non-commercial use only, and a score read from a recording is that song's melody, so anything made from it is a derivative of someone else's work. The info icon on the score chip says so.

**Where do the models come from?** In **Models**, open the **Audio** group and its **Music** category. Search results there come from Hugging Face; install ACE-Step, MiniMax Music 3, YuE2, HTDemucs or SheetSage2 and regenerate the config (see *Model browser*).

**HTTP routes** (all take a `model`; full request fields are in *HTTP API reference*):
- `POST /v1/music/generations` - text to music, returns a WAV.
- `POST /v1/music/edits` - repaint, complete or cover a clip.
- `POST /v1/audio/separations` - split a clip into stems.
- `POST /v1/music/transcriptions` - read a clip into an ABC score.
