<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Peers (remote servers in your catalog)

A **peer** is another server that speaks the OpenAI API: a second Quartermaster on your network, a hosted service such as OpenRouter, or any compatible endpoint. List its models in the config and they show up in your own catalog. A request for one is forwarded to the peer, so your apps and the playground use one address for everything.

**For your own computers, use Connected machines instead**: a code connects them, no config file is involved, and each one can show the other's dashboard. Peers are for hosted services and other software.

Peers are only a pass-through. Quartermaster does not load, size, queue or unload anything on a peer: the remote side owns all of that.

## Where they are set

Peers are configured by hand in the `peers:` section of the config file. There is no editor for them in the dashboard. With config editing on (`-generate`, which a packaged install uses) Quartermaster writes the config file itself, and the generator has no place for a `peers:` block, so one added by hand would be lost the next time the file is regenerated. Peers therefore fit a hand-written config started with `-config` and no `-generate`. Peers are also read once at start, so adding or changing one needs a restart; the in-place reload does not touch them.

```
peers:
  office-box:
    proxy: http://192.168.1.23:1250
    models:
      - qwen3-27b
      - embeddings/bge-m3
  openrouter:
    proxy: https://openrouter.ai/api
    apiKey: ${env.OPENROUTER_API_KEY}
    models:
      - deepseek/deepseek-v3.2
```

The name under `peers:` (`office-box`) is the peer's id. Each peer has:

- `proxy` (required): the base URL. The path of the incoming request is added to the end of it, so use the server root (`http://host:1250`) and not a URL that already ends in `/v1`.
- `models` (required, at least one): the model ids the peer serves. This is the exact string clients send as `model`. Quartermaster does not ask the peer what it has, so a model missing from the list is not routed, and a listed model the peer does not have fails at the peer.
- `apiKey`: sent to the peer on every request, as both `Authorization: Bearer <key>` and `x-api-key`. It can use a macro such as `${env.NAME}` to read an environment variable, which keeps the key out of the file.
- `filters`: `stripParams` (a comma list of request fields to remove, `model` can never be removed) and `setParams` (fields to set, including nested objects), the same as model filters. Useful for dropping a parameter the peer rejects or for provider settings. There is no model-name rewrite for peers.
- `timeouts`: connect 30, keepalive 30, responseHeader 60, tlsHandshake 10, idleConn 90 (seconds; 0 disables one). Raise `responseHeader` for a peer that may take longer than a minute before it answers, for instance one that has to load a model first. Otherwise the call ends in a 502.

## How peer models appear

- In `/v1/models` a peer model is listed with its own id and the name `<peer>: <model>`, plus a `peerID` field in its metadata, so clients and the UI can tell it is remote.
- In the playground the model pickers include peer models next to local ones, whatever their kind.
- On the **Models** page they are listed under **Peer models**, grouped by peer, as read-only tags with no Load, config or delete buttons. The Dashboard's live list and the API keys picker leave them out.

## Routing and clashes

- A request is checked against local models first, then peers. If a local model and a peer model have the same id, the local one wins.
- If two peers list the same id, the one whose name sorts first wins and a warning is logged.
- Unloading from the dashboard or the `/unload` routes only affects local models. Peer requests are not part of VRAM accounting.
- Quartermaster's own `/upstream/<model>/...` passthrough works for peer models too.

## Keys and restrictions

- Clients still authenticate to **your** Quartermaster as usual. If API keys are on, a client needs a valid one, and a key that is limited to certain models (`apiKeyModels`) is refused a peer model it is not allowed, with a 403.
- The peer's own `apiKey` is separate: it is what Quartermaster presents to the peer. If you leave it blank, the client's own `Authorization` header is passed through unchanged, which on a peer that is another Quartermaster usually means the client's key has to be valid there too.
- A listener restricted to a set of models (the multi-listener setup) and a key-scoped `/v1/models` do not show peer models, and a restricted listener does not route to them.

## Limits

- No automatic discovery, health checks or failover. A peer that is down returns a 502 with the error text.
- Quartermaster adds none of its own features to a peer request. The reasoning-effort translation, per-request context sizes (`?ctx=`), the `X-QM-Backend` override and seed handling for images are local-model features. A peer renders its own chat template.
- Peer models carry no capability information here, so they appear in every playground model picker regardless of what they really are.
