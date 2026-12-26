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

## Away from home: Tailscale

Install Tailscale on both machines and sign in with the same account. Nothing has to be set in Quartermaster: its code then carries the Tailscale address too, listed as "over Tailscale, from anywhere", and the connection moves between that and the home network by itself. When you enter a code by hand, the machines on your Tailscale are offered below the address field.

You still pair with a code. Being on the same Tailscale does not give a machine access.

## Who may do what

Each machine decides what the other may do on it, under **It can use here**:

- **Full access** (the default): its models and its dashboard, with settings and launch commands. Launch commands start programs, so this is for machines of your own.
- **Models only**: it can run models. The dashboard stays private.
- **No access**: nothing here. The other direction still works.

**Remove**, in the menu beside a machine, ends the connection for both at once, also for requests that are running. Do this when a machine is lost or sold.

## Use another machine's models in an app

Every machine has its own address on yours. **Machines** shows it with a copy button:

- `http://127.0.0.1:1250/v1` is always the machine you sit at.
- `http://127.0.0.1:1250/m/desktop/v1` is the machine called "desktop".

Put the second one in an app as its base URL and use a model name from that machine; `GET /m/desktop/v1/models` lists them. For ready settings, look at that machine's dashboard and press **Connect** beside a model. It carries the whole model API: chat, embeddings, images, speech and the rest. For apps that want an address without `/v1`, leave it off. Renaming a machine changes its address.

If this machine uses API keys, the app sends one of this machine's keys. The other machine needs none. Without API keys these addresses only answer computers that may open this dashboard, normally just this one, and a key that is limited to certain models cannot use them.

## See another machine's dashboard

Click the name at the top left and pick a machine. The whole dashboard is then about that one: its models, activity, logs and settings. The name turns orange, and **Back to** returns to your own. It needs full access over there. Looking at a machine does not change where requests go.

Some things stay with whoever sits at that machine: quitting Quartermaster and the system's own file dialogs.

## What is not shared

Models are not copied. Settings, API keys, and playground accounts and chats stay on their own machine. A request appears under **Activity** on the machine that ran it, so its owner can read it. A request passes on once: a machine you reach cannot lead you to a third one, so connect those two directly.

## When it does not work

- **Offline**: the other machine is off, asleep, or not on this network. Away from home, check that Tailscale is on at both ends.
- **It reaches this machine, but this one cannot reach it**: a firewall over there blocks Quartermaster. Allow it for private networks; the port is 1252 unless that was taken.
- **It removed this machine from its list**: add it again with a new code.
- **The code is refused**: it was used, ran out, or was replaced by a newer one. Make a new one.

Both machines use port 1252, open only while a code is shown or another machine has access. The start option `-link-port` picks another. Everything sent over it is encrypted, and each machine recognises the other by its key, not by its address.
