<div align="center">

# Madoumaki

A low-code bot framework for Telegram groups

[简体中文](README.md) · English · [Docs (Chinese)](https://madoumaki-docs.madousho.ai)

</div>

Most of what you'd want a group bot to do, like welcoming newcomers, reviewing join requests or deleting ads, you can put together as a blueprint in the web panel. No code needed. Each group also comes with a KV database that blueprints can store things in, so simple commands like `/warn` can be blueprints too: an admin replies to a message with `/warn`, the sender gets a strike, and on the third strike they're muted.

> [!TIP]
> **TL;DR: ask an AI.** Give <https://madoumaki-docs.madousho.ai/llms.txt> to the AI you use and say "Read these docs, then tell me how to do … with Madoumaki". It follows the links and reads the whole documentation before answering, and can answer in English even though the docs are in Chinese. If your AI can't open links, paste the contents of <https://madoumaki-docs.madousho.ai/llms-full.txt> instead.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/blueprint-dark.webp">
  <img alt="The Madoumaki blueprint editor" src="docs/images/blueprint-light.webp">
</picture>

## Features at a glance

- Blueprint editor: 16 node kinds, handling messages, members joining and join requests
- Decision node: an LLM answers yes/no or multiple-choice questions, and the blueprint branches on the answer
- Material enrichment: references in bios, personal channels, buttons, forward origins and sticker packs get resolved, and what they point to goes to the model too
- Group KV store: counters, sets and hashes, enough for commands like `/warn`
- Dry runs, execution records and version history, so you can find which step got it wrong
- Blueprints can be downloaded and imported, and there are official presets
- One instance serves many groups, and a group can bring its own bot

## Blueprints

Each blueprint handles one kind of group event: a message, a member joining, or a join request. When the event comes in, the bot starts at the event source and follows the wires node by node. It checks what needs checking, takes a branch, and finally deletes a message, sends one, mutes someone or approves a request. The wiring works much like Unreal Engine's Blueprints: exec lines set the order, data ports say whose value to read.

A group can have many blueprints, kept in blueprint folders, and events pass through them in order.

There are 16 node kinds:

| Category | Nodes |
|---|---|
| Start | Event source |
| Decide | Decision node (asks an LLM), condition node (evaluates an expression) |
| Act | Send message, DM admins, delete message, mute, kick, ban, approve join request, decline join request |
| Data | Read KV, write KV |
| Other | Add labels, record node, stop node |

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/nodes-dark.webp">
  <img alt="All 16 node kinds" src="docs/images/nodes-light.webp">
</picture>

## Letting an LLM decide

A decision node sends the message and the material around it to the LLM upstream you picked, and asks the questions you wrote, such as "Is this message a question?", "Does the applicant look like a real person?" or "Is this an ad?". They can be yes/no or multiple choice. The answers go to a condition node, and the blueprint decides whether to reply, tell the admins, delete or let it through.

### One use case: spotting ads

Spotting ads is the most common use, and the one that shows best what material enrichment is for, so here it is as an example.

The message text alone usually isn't enough. Spam accounts rarely put their contact details in the message. They hide them in the bio, the display name, a personal channel, the forward origin, buttons or a sticker pack title, or they post nothing but an @username or a t.me link. So Madoumaki goes through all of those, resolves the references it finds, looks up what they point to and sends that to the model along with the message. We call this material enrichment. It can add:

- the sender's bio and display name, and their personal channel's title, description and latest post
- the users, groups or channels behind any @username or link in the text, captions, buttons, file names, forward origin or via bot
- the content of t.me public pages
- the titles of sticker packs, custom emoji packs and the sender's emoji status pack
- images, if the LLM upstream can read them

It also recognises the odd ways links get written, such as `tg://resolve`, `name.t.me`, `telegram.dog`, a fullwidth ＠, or zero-width characters slipped in between. Each of these can be switched on or off on the event source, and Root decides which groups may turn them on.

For ads, what we're after is a blueprint that stops them whatever trick they try next. The same material also helps when reviewing join requests or judging whether a newcomer is a marketing account.

## Group KV store

Every group has its own key-value store, shared by the group's blueprints and invisible to other groups. The read KV and write KV nodes handle strings, counters, sets and hashes, and keys can expire.

This lets a blueprint remember what happened before. You can count warnings per person and mute on the third, count how many messages someone sent today with a key that expires the next day, or remember who has already been approved so the model doesn't get asked again.

Together with a condition node, it's enough for simple commands. Take `/warn` from above: the condition node checks that the message starts with `/warn` and that the sender is a group admin. If so, a write KV node adds one to the replied-to person's count and returns the new total, and the blueprint sends a reminder below three or mutes at three.

## Sharing blueprints

You can download a single blueprint or a whole blueprint folder as a file and import it into another group. Settings tied to the group, such as the chosen LLM upstream or the DM recipient list, are cleared on download; fill them in after importing and it's ready.

Official preset blueprints live in the [`docs/examples/`](docs/examples/) directory of this repository. Download one and import it.

## Dry run first

In the editor you can run an unsaved blueprint against an execution record or a sample you write. Decision nodes really ask the model; action nodes only tell you what they would have done.

Once a blueprint is live, every run that reaches a record node is kept as an execution record: the message, the material that was looked up, what was sent to the model, how it answered, and each node's inputs and outputs. When it gets something wrong, you can go back and see which step did it. Every save also keeps a version, and each execution record shows which version ran.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/trace-dark.webp">
  <img alt="An execution record: the event snapshot, the material enrichment looked up, the decision node's answers and every step" src="docs/images/trace-light.webp" width="640">
</picture>

## Design considerations

Madoumaki is built for one person running an instance that many groups share. With many groups, you have to guard against abuse, and one group's trouble shouldn't take down the others. A few things were settled early for that reason.

**Groups use their own resources.** On the LLM side, a group can enter its own key and create a group LLM upstream, which spends the group's own quota rather than the platform's. On the bot side, a group can register a bot it created in BotFather to run its blueprints. Under Telegram's developer terms, when a bot posts something that breaks the rules, it's that bot and the account that created it that get banned. If every group shared the instance bot, one group's blueprint sending bad messages could get the instance bot banned and stop every group at once. With their own bots, each group carries its own risk.

**Groups can't enter their own request addresses.** A group's own key can only be sent to an LLM upstream template that Root has set up, and a template holds just a name, a protocol and a base URL. If anyone in a group could type any address, they could point it at their own server and learn the instance's IP, or use the instance to reach its internal network. Root decides which services can be used.

**Sending is kept in check.** Each group can send only so many messages per minute. Send message and DM admins nodes that a group admin adds or changes are held, by default, until the group owner enables them. Platform LLM upstreams have a per-group quota, counted in requests or tokens and reset weekly or monthly.

**Groups are kept apart.** Each group's blueprints, KV store, LLM upstreams, quota and execution records belong to that group alone. The group owner decides what group admins can change, and Root runs the whole instance.

You log in to the admin panel with Telegram, with no password, and the interface comes in Chinese and English.

## Tech stack

The backend is Go, and the admin panel (Vue 3 + Naive UI + Vue Flow) is built into the same binary. It uses SQLite or PostgreSQL, plus Valkey.

## License

[MIT](LICENSE)
