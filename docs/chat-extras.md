<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Chat: files, diagrams, questions and more

Features of the chat that sit around the basic conversation. Reasoning levels, tools, Rewrite mode, read-aloud, the queue and compaction are in the Chat article; this one covers the rest.

## Files the assistant creates

When you ask for a file or a standalone document ("make me a PDF of this", "give me that as a CSV"), the assistant uses its **create_file** tool and the result appears as a file card in the reply: an icon, the name, the format in capitals and the size. While it works the status line reads "Writing <name>", and afterwards the reasoning trail shows "Created: <name>".

- **Formats**: Markdown (md), HTML, PDF, plain text (txt), CSV and JSON. The assistant only creates a file when you ask for one; ordinary answers stay in the chat.
- **Limits**: 512 KB per file, up to 8 files per turn. File names are cleaned up (80 characters at most, the extension always matches the format).
- **PDF** is rendered from Markdown or HTML by a headless Microsoft Edge or Chromium on the machine running Quartermaster. If none is installed, the assistant is told so and writes an HTML or Markdown file instead.
- **Clicking the card**: in the Quartermaster app window it opens the file in your default Windows app (and falls back to a browser tab if that fails). In a normal browser it opens in a new tab, where PDF and HTML display directly and Markdown is shown rendered. HTML files are opened in a sandbox, so a script in a generated page cannot reach the rest of Quartermaster.
- **Copy**: a small button appears in the card's corner when you hover it (always visible on a phone). For text formats it is **Copy contents**. For a PDF in the app window it is **Copy file**, which puts the file itself on the clipboard so you can paste it into a chat app or a folder. In a plain browser a PDF offers **Download** instead.
- **App window only**: opening in the default app and copying the file work only on a Windows install, from the same machine. Everywhere else the browser behaviour above is used.
- **Lifetime**: created files belong to the chat and are kept as long as the chat references them. Copies made by Open or Copy are stored in your data folder and removed together with the original.

## The question wizard

Instead of a long list of questions in prose, the assistant can ask them as a small step-by-step form with clickable options. One question shows at a time; a single-choice question moves on when you click, a multiple-choice one needs **Next**, and **Skip** answers "no preference". An option such as "Other" reveals a **Type your answer...** field. The last step offers **Skip & send** or **Send answers**, and your picks go out as an ordinary message made of "Label: value" lines, so you can still read and quote them later. The wizard is only offered on the newest finished assistant message.

The Shopping assistant (see the Chat article) is the mode built to use it, for narrowing down a purchase (budget, size, brand and so on). Other models can produce one too if asked.

## Diagrams, charts and SVG

Ask for a diagram and the assistant writes it as text that Quartermaster draws; no tool or setting is needed.

- **Mermaid diagrams**: flowcharts, sequence, class, state and ER diagrams, Gantt charts, pie charts and mind maps.
- **Charts**: bar, line, pie, doughnut, radar and scatter charts.
- **SVG**: a complete SVG document, however it arrives, becomes a card with **Preview** and **Source** modes and a copy button. SVG is sanitised first: scripts, embedded foreign content and event handlers are stripped.
- **Math**: LaTeX math in a reply is typeset.

A drawn diagram or chart has a **Source** toggle to show the underlying text, and clicking the picture (or its expand button) opens a viewer with wheel or pinch zoom, drag to pan, **+**, **-** and **0** keys, **1** for actual size, and **Esc** to close. The same viewer works on SVG cards. If a diagram has an error and cannot be drawn, the code block stays visible with a short note, so nothing is lost. Read-aloud skips diagrams and charts.

## YouTube links

A YouTube link in a message is shown as a card with the thumbnail, title and channel; clicking opens the video in a new tab (at most three cards per message). In the message box, each distinct link you type or paste gets a preview card above the box, with an **X** on hover to remove that link from your message. The link is underlined in the text box: dotted while it is being looked up, solid once it is valid. A video that cannot be looked up (private, deleted, or you are offline) gets neither underline nor card. Reading a video's transcript is a separate feature, covered in the YouTube article.

## Attaching files

Use the plus button, paste, or drag files onto the chat pane. A dropped folder is rejected.

- **Documents**: text and code files (txt, md, csv, json, yaml, xml, html, log, sql, diff and most source-code extensions), PDF and DOCX. They are read in your browser and show as collapsible chips. Up to 5 documents per message, 32 MB each. A message with documents attached cannot be edited afterwards.
- **Images**: JPG, PNG, GIF and WebP (WebP, AVIF and HEIC are re-encoded to PNG when attached), up to 5 per message, 20 MB each.
- **Audio**: WAV, MP3, M4A, MP4, MPGA, OGG, OGA, Opus, FLAC and WebM are transcribed first and the transcript is sent as text.
- **Too big for the window**: an attachment is checked on the spot against roughly eight context windows. A message that is longer than the model's context is read in parts on the server and answered from notes; the reply is marked "read in N parts, answered from notes".

### Images and text-only models

The plus button is never disabled. If you attach an image while a text-only model is selected and that model has a vision variant, Quartermaster switches to the vision variant for you, starts loading it, and shows "Switched to the vision variant". The switch happens when you pick the file, so attaching a PDF does not change the model. To go back, pick the text model again in the model picker. If the model has no vision variant you get "This model can't read images. Pick a vision model, or attach a document instead."

## Chat titles

A new chat gets a short automatic title (six words at most) written by the chat model after its first answer; if that fails, a title is taken from your first message instead. To rename a chat, click its title in the header, type, and press Enter. Clear the field to go back to the automatic title. Finished thought boxes carry a short summary too, for example "Thought for 2s" or "Searched the web" followed by a gist.

## Smaller things worth knowing

- **Each chat remembers its model.** Opening an old chat selects the model it used, and the model starts loading while you type, so the first answer does not wait for a load. On the dashboard, **Load and chat** in a model's three-dots menu opens a fresh chat pinned to that model.
- **The date is fixed per chat**, so the start of the conversation stays unchanged for caching. If you come back on a later day, a date note is added for the model.
- **Live status** under the reply says what a tool is doing: "Searching for ...", "Reading <site>", "Reading the transcript", "Checking the exchange rate", "Remembering that".
- **Empty chats are not saved.** A chat that never produced an answer, or only errored, disappears when you leave it; one with its own instructions is kept.
- **Links** in a reply open in a new tab.
- **Compaction**: the toast says "Compacted N messages" or "Nothing to compact; the last 6 messages always stay verbatim". A divider marks where the summary ends, and hovering it explains that the earlier messages are still shown but not resent to the model.
