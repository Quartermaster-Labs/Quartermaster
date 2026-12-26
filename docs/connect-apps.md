<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Connect an app or coding agent

Any program that can talk to an OpenAI-compatible or Anthropic server can use your models: coding agents, chat apps, editors, scripts.

## The quick way

Press **Connect** beside a running model on **Home**, or at the top of any model's page. The window that opens has everything for that model, filled in and ready to copy:

- **Any app**: the base URL, the model's name, an API key if you use them, and the context size, for the settings of whatever you have.
- **pi, OpenCode, Hermes, Codex, Claude Code, Python**: the finished settings, and the file they go in.
- **Test**: one command that asks the model for a hello, so you know the address and the key are right before you blame the app.

An API key is shown shortened. Copying puts the whole key in.

## What goes where

- **Base URL**: `http://127.0.0.1:1250/v1` on this computer. It is the same for every model; the model's name picks one. Apps for Anthropic's API want it without `/v1`.
- **Model**: exactly as shown in **Connect**, or as `GET /v1/models` lists it.
- **API key**: only if you have created one under **API keys**. An app that insists on a key when you have none takes any text.
- **Context size**: write it into the app. Most assume 128,000 or 200,000 tokens for a model they do not know. Too much and long sessions fail, too little and they are cut short. With **Parallel slots**, it is the size of one conversation, which is what **Connect** shows.

A model does not have to be loaded: the first request loads it. That can take a minute, so give the app a long timeout.

## One model at a time

Many agents use a second, smaller model for titles and summaries. If they ask for another one here, Quartermaster may have to unload the first to make room, over and over. The settings from **Connect** name the same model for both jobs.

## From another computer

**Connect** lists the addresses other computers can use: over Tailscale, and on your network. None are listed when this server only listens on its own computer. If the other computer runs Quartermaster too, connect the two instead (see *Connected machines*): its apps then keep using their own address.

While you look at another machine's dashboard, **Connect** shows that machine's models under the address they have on this one.

## Let an agent do it

Agents need not guess. `http://127.0.0.1:1250/llms.txt` is a page written for them: the addresses, whether a key is needed, what is running with its real context size, every kind of endpoint, and how to avoid pushing out a model somebody is using. `/llms.txt?model=<model>` adds the ready settings for that model. Tell an agent to read it, or paste the sentence at the end of **Any app**.

When you use API keys, the page lists models only to this computer and to callers that send a key.
