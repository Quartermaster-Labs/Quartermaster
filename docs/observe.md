<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Activity: requests, log, load and saved conversations

**Activity** in the side menu has four tabs. **Requests** and **Load on the machine** share a time window at the top right (5 min / 15 min / 1 hr / All).

- **Requests**: what was asked of your models. At the top, one line per model shows when it was busy. Below it is the list: the kind of request, the model, when, how many tokens it read and wrote, the speed and how long it took. Filter by kind, or search for a model, an address or a status code. Click a request for its details: how the time was divided between waiting, reading and writing, what was asked, and the complete request and answer when it was kept. With nothing selected the panel at the right sums up the time window: requests, tokens read and written, speeds, failures, and how much of the text was **remembered** from before and did not have to be read again (the prompt cache).
- **Log**: live logs, as **Both**, **Quartermaster** (its own log) or **Models** (the raw output of the backends). Each can be filtered by a pattern, wrapped and copied. The **Log** tab on a model's own page shows only that model.
- **Load on the machine**: graphics cards, processor and memory over time, one row each with its current value; point at a row to read an earlier moment. Temperature and power appear where the card reports them.
- **Saved conversations**: the conversations kept on the disk so a model does not have to read them again (see the KV-cache article), what is in memory now, what happened recently, and how much of the allowed space is taken. **Clocks in instructions** counts the requests where Quartermaster took a changing time out of the text so the cache kept working (prompt canonicalization).

**Home** is the short version: how full each graphics card is, what is running and how fast, and the latest requests. Everything updates live while a model works.
