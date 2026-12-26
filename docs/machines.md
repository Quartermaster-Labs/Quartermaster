<!-- Generated from internal/server/wiki_articles.json by ui-svelte/scripts/wiki-docs.mjs. Edit the JSON, not this file. -->

# Connected machines

Connect your computers, and one can use the models of another. A laptop can run a chat on the desktop's graphics card, at home or away, as if the models were on the laptop.

Every machine runs its own Quartermaster and stays its own boss: it loads, queues and unloads its models itself. A single model is never spread over two machines.

## Connect two machines

1. Install Quartermaster on both and start it.
2. On one of them, open **Machines** in the side menu, choose **Add a machine**, then **Show a code**.
3. On the other, choose **Add a machine**, then **Enter a code**. Paste the whole line that starts with `qm://`, or type the code and one of the addresses under it.

It does not matter which one shows the code. A code works once and runs out after 10 minutes. Both machines list each other afterwards, and find each other again after a restart.

If the system asks whether Quartermaster may use the network, allow it. On Windows that question comes the first time a machine shows a code or gives another one access.

## A computer without models

A laptop with no graphics card worth using needs no models and no engines. In the setup program, under **Where should the models run?**, choose **On another computer of mine**. Afterwards **Home** offers the same choice: pick **On another computer of mine** and enter the code. This also works on a computer where Quartermaster is installed already and has no models.

From then on the playground there uses the other machine's models. Apps can too, at the address they would use anyway, `http://127.0.0.1:1250/v1`: when a computer without models is connected, this is switched on for you, and the last screen says so.

The setting is **Other models** on the **Machines** page, under this machine. It decides what happens when an app asks this machine for a model it does not have: **This machine only** answers "not found", **Use the ones on** a machine passes the request there. A model that is on this machine always runs on this machine. The setting is off on a computer that has models of its own, until you choose otherwise.

## Away from home: Tailscale

Install Tailscale on both machines and sign in with the same account. Nothing has to be set in Quartermaster: its code then carries the Tailscale address too, listed as "over Tailscale, from anywhere", and the connection moves between that and the home network by itself. When you enter a code by hand, the machines on your Tailscale are offered below the address field.

You still pair with a code. Being on the same Tailscale does not give a machine access.

## Who may do what

Each machine decides what the other may do on it, under **It can use here**:

- **Full access** (the default): its models and its dashboard, with settings and launch commands. Launch commands start programs, so this is for machines of your own.
- **Models only**: it can run models. The dashboard stays private.
- **No access**: nothing here. The other direction still works.

**Remove**, in the menu beside a machine, ends the connection for both at once, also for requests that are running. Do this when a machine is lost or sold.

## Use another machine's models in the playground

Open the model list. With a machine connected, it has a row at the top: **This machine**, then the name of each other one. Pick a machine, then a model. Its name stays beside the model, and every answer says where it came from.

This works for chats, pictures, video, voice, music, 3D, transcription and decisions. The chat itself is saved here. The other machine gets what the model has to read, as with any request.

If that machine goes offline, your choice stays and the next message says so. Nothing moves to another model by itself. Everyone with a playground account here can use the connected machines' models.

## Use another machine's models in an app

Every machine has its own address on yours. **Machines** shows it with a copy button:

- `http://127.0.0.1:1250/v1` is the machine you sit at. With **Other models** set, it also takes models that only the other machine has.
- `http://127.0.0.1:1250/m/desktop/v1` is the machine called "desktop".

Put the second one in an app as its base URL and use a model name from that machine; `GET /m/desktop/v1/models` lists them. For ready settings, look at that machine's dashboard and press **Connect** beside a model. It carries the whole model API: chat, embeddings, images, speech and the rest. For apps that want an address without `/v1`, leave it off. Renaming a machine changes its address.

If this machine uses API keys, the app sends one of this machine's keys. The other machine needs none. Without API keys these addresses only answer computers that may open this dashboard, normally just this one, and a key that is limited to certain models cannot use them.

## Auto: whichever machine is free

Auto is one more address, for all your machines together. It is off until you turn it on, under **Auto** on the **Machines** page:

- `http://127.0.0.1:1250/m/auto/v1` in an app, or **Auto** in the playground's model list.

The other addresses keep meaning one machine each.

For every request, Auto asks the machines that have the model and takes the first of these it finds:

1. The model is loaded and free.
2. It is loading already.
3. It can be loaded without unloading anything.
4. It can be loaded after unloading a model nobody is using.
5. The machine with the shortest queue.

Between equals, this machine goes first. If a machine cannot load the model or does not answer, Auto tries the next one.

**A conversation stays on its machine**, because its cache is there and reading a long chat again elsewhere takes time. It moves only when that machine is busy and another has the model loaded and free, or when it is gone.

The model needs the same name on each machine, as **Machines** or `GET /m/auto/v1/models` shows it. Its settings may differ: with another context size over there, a long chat fits on one machine and not on the other. Auto then tries the one where it fits.

Auto does not take video jobs or saved voices, because those stay on the machine that made them. To keep a machine out of it, turn off **Auto may choose it** under that machine. Every answer has a header `X-QM-Machine` that says who did the work: `this`, or the other machine's name as in its address.

## See another machine's dashboard

Click the name at the top left and pick a machine. The whole dashboard is then about that one: its models, activity, logs and settings. The name turns orange, and **Back to** returns to your own. It needs full access over there. Looking at a machine does not change where requests go.

Some things stay with whoever sits at that machine: quitting Quartermaster and the system's own file dialogs.

## What is not shared

Models are not copied. Settings, API keys, and playground accounts and chats stay on their own machine. A request appears under **Activity** on the machine that ran it, so its owner can read it. A request passes on once: a machine you reach cannot lead you to a third one, so connect those two directly.

## When it does not work

- **Offline**: the other machine is off, asleep, or not on this network. Away from home, check that Tailscale is on at both ends.
- **It reaches this machine, but this one cannot reach it**: a firewall over there blocks Quartermaster. Allow it for private networks; the port is 1252 unless that was taken.
- **It removed this machine from its list**: add it again with a new code.
- **Auto uses the wrong machine**: look at the model's name on both. `model-q4` and `model-q5` are two models to Auto.
- **The code is refused**: it was used, ran out, or was replaced by a newer one. Make a new one.

Both machines use port 1252, open only while a code is shown or another machine has access. The start option `-link-port` picks another. Everything sent over it is encrypted, and each machine recognises the other by its key, not by its address.
