# Nexus

The **Nexus library app** (forge 26d-3, [forge plan](../../forge/documentation/plans/archive/026d-3-NexusLibrary.md)) is native channels' data and logic: entity types, roles and row rules, command and query graphs, the unread projector, two triggers and the tools agents use. It has no pages. Forge's Messaging app (26d-4) draws it, and the bridges (26f-2) and agents in channels (26j) build on it.

## Where it lives

`backend/features/nexus`. The app is the files under `app/`, laid out as a Forge sample: `app.json`, `entities/` and `graphs/`. The graph JSON is the source of truth. Forge's `forge graph spec`/`forge graph gen` and `forge graph lint` edit and check it.
- `nexus.Files()` gives the files to Forge's starter, which seeds Nexus with the other library apps (`starter.LoadApps`, `forge seed`).
- `nexus.Document()` is the app as an export document. It passes `apps.CheckDocument`.
- `nexus.Seed(args, store, appservice, bus)` imports and installs it in a tenant once, as the service principal.

## Data

| Entity type | What it holds |
|---|---|
| `nexusChannel` | `name`, `topic`, `kind` (`channel` or `direct`), `private` (fixed once made), `archived`, `owner`, `peer` (a direct conversation's other person) |
| `nexusMember` | One person's membership, with id `<channel>-<user>`: `channel` (a relation), `user`, `role` (`admin` or `member`), `owner` (the channel's, copied), `private` (the channel's, copied), `seen` |
| `nexusMessage` | `channel`, `author`, `authorName` (for agents and outside authors), `text` (`markdown`, searchable), `parent` (a thread's first message), `mentions` (user ids), `files`, `private` (the channel's, copied), `edited`, `deleted`. Its id is the sender's browser's, so a message posted twice is one |
| `nexusReaction` | One person's reactions to one message, with id `<message>-<user>`: the emoji they reacted with |

Messages are kept forever in iteration 26 (question 13). The records fields they need copy the channel's privacy, so row rules need no lookup.

## Commands

All are graphs. Each command's plan reads what it needs, then refuses or writes:
- `nexus.channel.create`, `join` (not private, not archived), `leave`, `addMember` (a member adds people; never to a direct conversation), `archive` (its owner only), `markRead {count}`.
- `nexus.dm.open {user}`: its target is `dm-<lower id>-<higher id>`, and it makes the channel and both memberships once.
- `nexus.message.post` (members only, not in an archived channel; a second post with the same id changes nothing), `message.edit` and `message.delete` (by the author only; a deleted message keeps its place with no text).
- `nexus.reaction.toggle {emoji}`.

## Queries

- `nexus.channels` lists the caller's channels and direct conversations from their memberships.
- `nexus.unread {channel}` gives `{count, lastAt}` from the `unread` projector (`app.nexus.unread`, keyed by channel, counting messages that are not thread replies). A member's unread count is `count` less their `seen`. It gives nothing for a channel the caller cannot see.
- `nexus.messages {channel, parent?}` gives the latest messages. Pages show a channel with a reversed `mui.virtualList` over `nexusMessage` instead.

## Access

| Role | What it allows |
|---|---|
| *Nexus administrator* | The installer's role: everything |
| *Nexus user* | Granted to the tenant's people by an administrator: makes channels and direct conversations, joins and posts, and edits its own messages. Row rules hide a private channel and everything in it unless the person holds *Private channel member* on it, or owns it, or the record is their own membership |
| *Private channel member* | Granted on one private channel by the app's `onMember` trigger when someone joins it, and revoked when they leave |

The trigger grants the role only when whoever made the membership (`_createdBy`) is the channel's owner or already holds the role there. A membership an outsider forges for themselves therefore gives no access. Entity access rules keep a message's edits to its author, a membership's changes to its person, and a channel's changes to its owner.

The manifest declares one ephemeral topic, `typing`, keyed by a channel id and readable by whoever may see the channel (26d-1's *Publish* and `live.ephemeral`).

The `onMessage` trigger notifies the people a message mentions (`notify.send`, key `nexus:<message>:mention`). In a private channel it notifies only members, and never the author.

## Tools

The manifest gives four tools to chat and agents: `nexus.readChannel` and `nexus.search` (read), and `nexus.post` and `nexus.react` (write: asked in chat, decided by an agent's own roles).

## Changes it needed elsewhere

- **App queries reach an app's users.** An installed app's query whose spec says `record.read` used to be checked on the tenant, which no app role holds. It is now checked as the app's reach: `record.read` on any of the app's own entity types (`installs.reaches`). Its graph still reads only what row rules allow.
- **`notifications.Ensure` caches per projections**, so a test's fresh server is asked again.

## Changed in forge 26d-4

The Messaging app (Forge's starter library) is the pages over this app. For it:
- `channels` gives each direct conversation's `peerName`, the other person's name, so a list can show it without reading users.
- A query graph that reads an app projection with *Read projection* now runs again when the key changed between its read and its watch's start (Foundation `live/nodes`, `Read.Checked`/`Seq`). An app projector starts on its first read, so its first folds land right after that read, and `unread` used to stay at its first count.
- `TestChannels` follows `unread` live.

## Built in forge 26f-2: bridged channels

A channel may be bridged to a channel of an outside chat service through a `chat.messaging@1` connection (Slack, Discord and Teams in 26g to 26i, the Messaging test server today). Both sides then hold one conversation, with no echo (forge plan `026f-2-Bridges.md`; iteration question 8: an outside author is a name and avatar on the message).

- **Data.** *Channel* gained `bridgeConnection` (a `connection` field for `chat.messaging@1`, so the app may use the connection a channel holds, `connections.Held`) and `bridgeChannel` (the outside channel's id), indexed `by_bridge`. Its owner sets both with `record.update`; clearing them ends the bridge. *Message* gained `outsideId` (indexed `by_outside` with the channel), `outsideAuthor` (the outside member's id), `authorAvatar` (empty until a service gives a picture) and `outsideSynced` (`{text, deleted}`: what the outside service holds).
- **Out.** The `onBridgeOut` trigger (`nexus-onBridgeOut`) fires when a message of a bridged channel is posted, or its text changes or it is deleted, by anyone but the app. It enqueues `nexus-bridgePush`, one at a time per message.
  - A message with no outside id is posted with `message.post`, keyed by the message's id, in its parent's outside thread when the parent went out. Its outside id is then kept.
  - A message with an outside id is edited when its text differs from `outsideSynced`, or deleted once deleted here.
  - The app's own writes never fire the trigger (*On record changed* skips its own app's changes), so what the bridge brings in and its bookkeeping never go back out.
- **In.** `onBridgedPosted`, `onBridgedEdited` and `onBridgedDeleted` (*On connector event* on the contract's three message events) enqueue `nexus-bridgePull`, one at a time per outside message and once per notice. It finds the channel holding the connection and outside channel, then:
  - a message the channel holds by outside id is edited or deleted;
  - the echo of our own post (its `key` one of the channel's messages) only keeps its outside id;
  - any other message is created as the app, with no `author` but `authorName`, `outsideAuthor` and `authorAvatar`, in the thread of the message it replies to. Its id is `bx-<channel>-<outside id>` (with `.`, `:`, `@`, `/` and spaces made `_`), so a redelivered notice posts nothing.
- **Tests.** `TestBridge` bridges a channel to the test server's `#general` and checks the following:
  - a message posted outside appears once as its outside author;
  - one posted here goes out once and is not taken back;
  - a reply keeps its thread;
  - a redelivered notice changes nothing;
  - edits and deletes follow both ways.
  The nexus fixture now has the connector stack (`connections.ContributeTrigger`, the dispatcher, `msgtest` served by `serveChat`).

## Changed in forge 26j-1: catching up in the main chat

`nexus.readChannel` takes `since` and `until` (RFC 3339, on `_createdAt`) beside `limit`, and gives each message that is not deleted as a **passage**: the chat numbers it `[n]` like a Volume passage, and a citation opens `workbench:nexusChannel/<channel>?message=<id>`, the channel at that message (Forge's opener). It also gives a `summary` line for the call. So "catch me up on #design since Monday" in the main chat reads the channel as the person and cites the messages it summarizes; a channel they may not read gives an error and nothing to cite.

For it, an installed app's manifest tool may return citable passages (Foundation `apps/installs`, `Apps.md` › *Changed in forge 26j-1*).

## Changed in forge 28m: agents as channel members

Calendar's scheduler (forge 28m-2) answers in channels, so the app gained agents as members (forge plan `028m-SchedulerNexus.md`; the pieces 26j-2 builds on). An app may run only agents of its own entity types, and a trigger starts only on types its app may read, so the agent type and the mention trigger live here.

- **Agent type.** *Agent* (`nexusAgent`) is an agent principal (`principal` field): `name`, `description`, `instructions` (markdown), `tools` (tool names the agent may call), `level` (`fast`, `standard`, `deep`), `volumes`, `graph` (a graph run in place of `nexus-agentReply`, with its inputs and outputs) and `enabled`. Its creator changes and deletes it; the `user` role may create one. The `agentOptions` tool describes the type for a model.
- **Membership.** *Member* gained `agent` and `name`; `user` is no longer required. `channel.addAgent {agent}` (target the channel) adds an agent the caller created to a channel the caller belongs to (not a direct conversation, not archived), as membership `<channel>-<agent>`. `onMember` then grants the agent the new **Channel agent** role (`channelAgent`, with an `agentWarning`) on that channel, after checking again that the agent's creator added it and may add members there, and revokes it when the membership is deleted. The role reads the channel, its members and messages and creates messages, by the row rule `principal.hasRole('channelAgent', record._id | record.channel)`, so an agent reads only the channels it was added to.
- **Mentions.** The `onMention` trigger (`nexus-onMention`) enqueues `nexus-agentRun` once per mentioned agent member (job id `mention-<message>-<agent>`), never for a message an agent wrote. The job reads the message, its thread (up to 50 replies), the channel and its members, and runs `nexus-agentReply` **as the agent**, with its run's `reach` the channel (`{entity: nexusChannel, id}`) and the thread as `facts`. The reply graph builds the prompt from the agent's instructions with Go templates, runs the Agent node with the agent's tools and posts its answer with `nexus.post` in the thread, keyed `reply-<message>-<agent>`, so a retried job posts once. Mention notifications skip agent members.
- **Posting.** `message.post` takes an agent's message as `agent` and `authorName` with no `author`, and refuses an agent whose run's reach names other channels ("an agent posts only in the channel it was asked in"). `nexus.post` takes an optional `id`.
- **Access rules.** Rules that allowed every principal but a user (`principal.kind != 'user'`) now name `app` and `service`: an agent creates only its own messages (`record.agent == principal.agent`, no `author`) and edits only those, and never changes channels, reactions or others' memberships. Bridges still edit their copies as the app.
- **Tests.** `TestAgents`: only the agent's creator adds it; an agent reads only its channels; a mention gets one answer in the thread as the agent, with the thread and instructions in its prompt; other messages and its own run nothing; posting outside its reach, or where it is not a member, is refused; it cannot edit others' messages; it joins a private channel; removing it revokes the role. The fixture now has the tool nodes, a scripted model and `authz.SetAgents`.

## Changed in forge 28m-2: proposed times and votes

Calendar's scheduler (forge plan `028m-SchedulerNexus.md`, part 28m-2) proposes meeting times in a thread and books the one people agree on. Nexus holds the generic part, so any agent may post a vote:

- **Cards.** *Message* gained `card` (json): what an app's agent attaches to its message. Only `app`, `service` and agent principals set it (`message.post` drops a person's, and the `user` create rule refuses one), and the bridge never sends it outward (`nexus-onBridgeOut` posts text and files), so cards stay native. `nexus.post` passes an optional `card`. The one kind so far is `slots`: `{kind: "slots", hold, zone, slots: [{start, end, event?}], people (user ids asked), asker, agent, choose: {tool, args}, votes: {user: start}, chosen}`.
- **Votes.** *Vote* (`nexusVote`, id `<message>-<user>`: `message`, `channel`, `user`, `slot`, `private`) is one person's vote on a card. `message.vote {slot}` (target the message) refuses a message without a `slots` card, a voter the card does not ask, a time it did not propose and a card already chosen, and replaces the voter's earlier vote. The `user` role reads the votes of channels they read and changes only their own; members and channel agents read them.
- **Settling.** The `onVote` trigger (`nexus-onVote`) tallies a card's votes into `card.votes` (an expected-sequence update, retried on a conflict) and picks a slot when the person who asked votes, or when everyone asked agrees on one. It then enqueues `nexus-slotsSettle` (job id `settle-<message>`), which calls the card's `choose.tool` **as the card's agent** with its reach the channel (the generic `nexus-agentTool` agent graph), its args plus `slot` (the slot's `event`, else its start); on success it sets `card.chosen` and posts *Booked: …* in the thread as the agent, keyed `chosen-<message>`, so a retried job books and posts once. A refused tool leaves the card open.
- **Facts.** A mention's `facts` now also carry `text`, `mentions` and `asker` (the message's), for agent graphs such as the scheduler that read the request itself.
- **Tested** in Forge's `starter/calendar` `TestScheduler` (end to end with Calendar's scheduler) and here by `TestAgents` and `TestDocument`.

## Changed in forge 26j-2: citations and proposed replies

The Messaging app's channel agents (forge plan `026j-2-AgentsInChannels.md`) answer from Volumes and may wait for a person's approval:

- **Volumes.** A mention's `facts` carry the agent's `volumes` (ids) and `autonomy`. `nexus-agentReply` gives the Agent node a retrieval of the `library` source narrowed to those Volumes, so `kb.search` (among the agent's tools) searches only them, as the agent's maker may read them (`volume.read` is `AsMaker`).
- **Citations.** The reply graph reads the run's numbered passages (*Run passages*, whose segments now carry the location's `entity`, `recordId` and `link`) and posts those whose `[n]` the answer uses as the message's `sources` (json, the round segment shape). Only `app`, `service` and agent principals set `sources` (`message.post` drops a person's, and the `user` create rule refuses one). Chronicle passages are never posted.
- **Proposed replies.** *Agent* gained `autonomy` (`post`, the default, or `propose`). A proposing agent's reply is posted with `proposed: true`; the bridge does not send it outward. `message.approve {approve}` (target the message) lets a member of its channel (a person) approve or dismiss it once: it records a *Approval* (`nexusApproval`, id the message's: `message`, `channel`, `user`, `approve`, `private`), and the `onApproval` trigger, as the app, clears `proposed` and sets `approvedBy`, or deletes the message's text. A person cannot change an agent's message, hence the separate record and trigger. Members and channel agents read approvals.
- **Tested** by `TestAgentCitesAndProposes` (a scripted `kb.search` over a Volume: sources on the reply, a proposal, a refused approval from outside the channel, approve and dismiss), with the fixture's scripted model now able to call tools.
- **Not built.** An approved reply is not bridged outward afterwards (the bridge skips the app's own changes).
- **Fixed later (2026-11-29)**: an agent whose `volumes` held ids as text (as the Channel agents page keeps them) failed every run at `nexus-agentRun`'s plan; ids and `{id}` objects are both taken now, and `TestAgentCitesAndProposes` gives its agent Volumes as ids.

## Changed in forge 26j-3a: chat identities

A bot obeys only people of the tenant, so an outside chat account is linked to one (forge plan `026j-3-BotsInOutsideChannels.md`, slice 26j-3a):
- **Identity.** *Chat identity* (`nexusIdentity`, id `<connection>-<outside id>`: `connection`, `outsideId`, `nickname`, `user`, `verifiedBy`, `verifiedAt`) links an outside account to a person. Only the app makes or changes one; its person, or a Nexus administrator, removes it. People see only their own.
- **Asking.** The `onLinkAsked` trigger takes a `messagePosted` from a person (not a bot) that mentions the connection's bot (`botMentioned`) and says *link me*, and enqueues `nexus-linkAsk` once per message. The job makes a *Link code* (`nexusLinkCode`, its id a *Random token*, one per message, expiring after a day; only the app reads codes) and sends the link in a direct message with `dm.send`, keyed per message. The link is the app's `publicUrl` setting plus `linkPage` (default `/workbench?app=messaging&route=/link/`) plus the token.
- **Claiming.** `identity.link` (target the token, no args) records the signed-in person's *Link claim* (`nexusLinkClaim`, id the token, `status` `pending`); a token already claimed is refused. The `onLinkClaim` trigger, as the app, checks the code (one the bot sent, unused or already this person's, not expired), makes or moves the identity to the person, uses up the code and sets the claim `linked` with the `nickname`, or `refused` with a `reason`.
- **Heard only where held.** The app hears a connection's events only once a record of its own holds the connection (a bridged channel today, a bot binding in 26j-3b).
- **Settings.** The manifest's first settings: `publicUrl` and `linkPage`.
- **Tested** by `TestChatIdentities`: one direct message per *link me* (none for a message that does not mention the bot), a claimed link linking the account, a second claim refused, a made-up token refused with its reason, identities private to their person and removable by them alone.
- **Not built.** Prefilling the email the service verified and a tenant administrator's view of every identity (the admin role reads them).

## Changed in forge 26j-3b: bot mentions, plans and personal agents

A linked person's mention of the bot in a bound outside channel runs a chat mode as their own personal agent, plans first, and changes anything only once they confirm (forge plan `026j-3-BotsInOutsideChannels.md`, slice 26j-3b; Tony's decision of 2026-11-29: through a personal agent, never the app acting as the person):
- **Binding.** A channel bridged to an outside one (26f-2) is bound when its owner sets `botModes` (chat mode ids) on it, with `botDefaultMode` and an optional `botSubject`. The plan's separate *bot binding* record became these fields: a bound channel is always bridged, the channel's owner already sets the bridge, and the bridge's record is what makes the app hear the connection.
- **Personal agent.** A `nexusAgent` with `personal` on and `person` the person's user id (the type's rules let a person set only their own id). It holds only the roles its person grants it; `authz.AsAgent` already makes an app-started run of it act `onBehalfOf` its creator. Messaging's link page has *Make my agent*. When someone has several, the first made is used.
- **Mention.** `onBotMentioned` takes a `messagePosted` from a person that mentions the bot, other than *link me*, and enqueues `nexus-botMention` once per message. In a bound channel the job answers in the mention's thread. An unlinked author is told to link, once per channel (the post's key). A linked author without a personal agent is told to make one. Otherwise the mode is the one the text names (`research: …`) among `botModes`, else `botDefaultMode`, else the first. It runs `nexus-botRun` (an agent graph: Run mode with the mode, the agent's tools added) as the personal agent with `plan` on.
- **Plan.** With no held writes, the reply is posted at once. With some, the thread's *Bot run* (`nexusBotRun`, id `bot-<connection>-<thread>`: asker, agent, mode, request, `planFor`, the plan and its `planned` calls, `status`, `expiresAt` a day later) keeps it. The plan is posted with *Confirm* and *Cancel* (`confirm:<mention>`, `cancel:<mention>`). A later mention in the thread plans again, given the earlier plan, and only the newest plan's buttons count. Only the app writes runs; their asker reads them.
- **Confirm.** `onBotAction` enqueues `nexus-botConfirm` per press. Only the asker's press counts; others get *Only <name> can confirm or cancel this*, and a stale plan's press is told so. *Cancel*, expiry and a deleted or disabled agent close the run. *Confirm* claims the run with `record.update` `expect` (so a second press or a redelivered event runs nothing), runs the mode again as the agent without `plan`, given the plan, keeps the outcome, and posts it, keyed once.
- **Posting.** `nexus-botPost` posts through the bridged channel's connection with `message.post`, keyed.
- **Tested** by `TestBotMentions` on the Messaging test server: the link hint once, the personal agent hint, a person unable to make someone else's personal agent, a plan that changes nothing, a press by someone else refused, the confirmed run posting in `#notes` as the agent, a second press running nothing, and a question answered at once with no plan.
- **Not built.** Picking the mode with the pre-mode, `yes`/`go` replies where a service has no buttons, `@bot undo` and showing bot runs as chat rounds in the person's activity, and *Change…* as a button (a mention in the thread plans again). Records changed by tools are not ops, so a run's record writes cannot be undone by request yet.

## Changed in forge 26j-3c: agents hear outsiders with a grain of salt

Agents in a bridged channel weigh each message by who wrote it, and never act only because someone outside the team asked (forge plan `026j-3-BotsInOutsideChannels.md`, slice 26j-3c):
- **Standing.** `nexus-bridgePull` keeps a new bridged message's `standing`: `member`, with `linkedUser`, when its author's outside account is linked (`nexusIdentity`), else `outside` (`guest` with 26j-4). The message's `@<name>` of the channel's agents become its `mentions`, unless it mentions the bot (then it is the bot's, never an agent's). `onMention` now hears the app's own changes (`ownChanges`), so such a message runs the agent.
- **Facts and prompt.** `nexus-agentRun` gives every thread message its standing (`member`, `agent`, `guest` or `outside`), and the asking message's `standing`, `asker` (the linked person when there is one) and `askerName`. `nexus-agentReply` marks outsiders' and guests' words as unverified claims.
- **Waiting for a member.** When an outsider or guest asks, the run holds every write (`facts.plan`, the Agent node's new `plan` input). The reply is proposed (26j-2's proposal), and `agentRun` keeps the held writes on it (`planned`, `planFor`, written only by the app). Approving it (`message.approve` by a member) makes `onApproval` enqueue `nexus-agentRun` with `agreed`, once per reply. That run makes the writes as the agent and posts `done-<reply>`. Dismissing it deletes it, and nothing is made.
- **Rules.** A person may no longer set `agent`, `planned` or `proposed` on their own message, and an agent may not set `planned`, so only the app arranges what an approval runs.
- **Tested** by `TestAgentsHearOutsiders`:
  - an outsider's `@Support` runs the agent with the outsider marked, holds its write, and proposes;
  - nothing changes until Ana approves, and then the write is made once;
  - a linked member's request runs at once;
  - a message mentioning the bot runs no agent.
- **Not built.**
  - Where a proposal came from is shown only as `planFor`, not in Messaging.
  - Agents still answer only when named, not every message of the channel.
  - The approval runs the agent again with its plan; it does not replay the held calls.

## Changed in forge 26j-3e: listening agents

A channel agent can listen: it reads every message people write in its channels, not only the ones that mention it. Forge's Game Design scribe is the first, keeping a board in step with its channel.
- `nexusAgent` gains `listens` (off by default) and `listenSeconds` (the wait after a message, 60 when empty).
- The trigger **onHeard** (`nexus-onHeard`) runs on each new message, including what a bridge brings in. For each enabled listening agent in the channel, it enqueues `nexus-agentRun` with `heard`, as job `heard-<message>-<agent>`, after the agent's wait. Some messages start nothing:
  - agents' messages;
  - deleted messages;
  - proposed replies;
  - messages that mention the agent, since *onMention* runs it then.
- **A heard run** (`nexus-agentRun`) does nothing when a newer person's message has arrived in the channel since. So a burst of messages is one run, answered on its last message. Its thread is the channel's last 30 messages, oldest first. Its reply id is `heard-<message>-<agent>`. 26j-3c's rule still holds: an outsider's message holds its writes for a member.
- `nexus-agentReply` tells a heard run that nobody asked it (`facts.heard`). It posts nothing when the reply is `PASS` or empty. An agent's own blueprint receives `facts.heard` too.
- A channel agent's facts carry the channel's bot subject (`facts.channel.subject`, `{type, id, label, link}`), and its prompt names it (`About: <label> (<link>)`). The bot run's message to a chat mode ends with the subject's link too. So an agent or mode bound to a board knows which board.

`TestListeningAgents` covers:
- a quiet message read and nothing posted;
- a two-message burst read once and answered on its last message;
- a mention that runs the agent the usual way and is not also heard.

## Changed in forge 26j-4b: guests on outside chat

A guest (`MultiTenant.md` › *Changed in forge 26j-4a*) never signs in, so they cannot claim the bot's one-time link or make a personal agent. A Nexus administrator (the *Nexus administrator* role on the tenant, or the tenant's Owner) vouches for them instead:

- **`nexus.identity.vouch`** (`cmd-nexus-identity-vouch`, action `entity:nexusIdentity.create`; target `<connection>-<outside id>`, args `{connection, outsideId, user, nickname?, agentName?}`) links the outside account to the person with `verifiedBy: "admin:<administrator id>"`, and makes the person's personal agent (`personal`, `person` theirs, made by the administrator) when they have none, in one batch. It refuses a mismatched target and an account already linked. `nexusIdentity`'s create and update rules allow a user only for such a record, and only when they are the Owner or hold `admin` on the tenant; `nexusAgent`'s create rule lets them make a personal agent for someone else.
- The administrator grants that agent roles as for any agent (the Share dialog on its record); it holds nothing until then.
- **`nexus-botMention`** now finds a person's personal agent by `person` rather than its creator, so an agent an administrator made works for its guest.
- **A guest's requests an hour**: an account whose `verifiedBy` starts with `admin:` counts the requests the bot runs for it on its identity (`runsHour`, `runs`, written as the app) and, at the app setting `guestRunsPerHour` (20; 0 for no limit), is told to ask again next hour, once per hour, without a run.
- **Leaving the tenant unlinks**: `nexus-botMention`, `nexus-botConfirm` and `nexus-bridgePull` read an identity with its `user` expanded and take it only while that person is still a member or guest (the expansion names the tenant's people alone), so a removed guest's mention gets the link hint, their plan cannot be confirmed, and their outside messages are an outsider's.
- **The links go too** (forge 26j-4, later): the hourly `onPruneIdentities` trigger (`nexus-onPruneIdentities`, as the app) deletes every `nexusIdentity` whose `user` no longer expands, at most 500 a run, so a person who comes back links again. Their personal agent and its grants stay. `TestVouchedGuests` runs the tick (`stack.tick`).

## Changed in forge 26d-4: what the message list draws

So the Messaging app's list draws each row from the row alone, the app keeps on every message:
- `startsDay` (the first message of its day in its channel or thread, for a day divider) and `continues` (the same author, agent and outside author as the message before, within five minutes, for grouping), set by the `onMessageShape` trigger (`nexus-onMessageShape`, as the app, on every new message, the app's own too);
- for a reply, its parent's `replies` count and `lastReplyAt`, set by the same trigger;
- `reactions`, `[{emoji, count, users}]` from the `nexusReaction` records, kept by `onReactionCount` (`nexus-onReactionCount`) whenever someone's reactions change.

A person cannot create a message carrying `reactions` or `replies`. **Pins**: `nexus.message.pin {pinned?}` (`cmd-nexus-message-pin`, on the message, `record.read`) makes or removes `nexusPin` `pin-<message>` (`channel`, `message`, `by`, `author` (an agent's or outsider's name), `authorUser` (the person, a `user` relation), `text` cut at 280 characters, `private`); anyone who reads the message may pin or unpin it, and a private channel's pins are its members' alone (row rules as messages'). `TestMessageShape` covers it.

## Changed in forge 26f-2: reactions and files across a bridge

**Reactions** cross both ways. *Message* gained `reactionsSent` (the emoji names the bridge connection's account holds on the outside message) and `outsideReactions` (`{<emoji>: [outside member ids]}`), *Channel* `bridgeAccount` (the connection's own member id, kept from the first post's author by `nexus-bridgePush`, or learned from the echo of its first reaction). Out: `onBridgeReact` (`nexus-onBridgeReact`, on a person's `nexusReaction` change in a bridged channel) enqueues `nexus-bridgeReact` on the message's bridge key (`bridge-<message>`, so it follows the message's own post), which adds as the connection's account each emoji someone here holds and takes back each no one does, by its chat.messaging name, then keeps `reactionsSent`. In: `onBridgedReaction` (`nexus-onBridgedReaction`, on `reactionChanged`) enqueues `nexus-bridgeReactIn` on the outside message's key, which keeps the outside member under the emoji and counts the message's `reactions` again with them; `onReactionCount` counts `outsideReactions` too. The bridge's own echo is left out. Emoji map to names with literals in the graphs, which `TestBridgeEmojiMaps` checks against `messaging.EmojiOf`/`NameOf`.

**Files**: *Message*'s `files` is a list of `file` fields (it was `json`), so a message's files are checked as its sender's uploads and served to its readers. `nexus-bridgePush` uploads each with `file.upload` (its content read by Records' *File content*, at most 700 KB; a larger one is named in the text) and attaches them to the post. A message that came in keeps its files' names in `outsideFiles` (`[{name, size, contentType}]`); their content stays outside. A person cannot create a message carrying `outsideFiles` or `outsideReactions`. **Mentions**: a mention of an outside member whose account is linked to a person (`nexusIdentity` on the bridge's connection) comes in as a mention of that person, written `@<their name>` as the composer writes it (`nexus-bridgePull`), and `onMessage` now also notifies on the app's own messages, so they are told; a mention here of a person with a linked account goes out as `@<member id>` (`nexus-bridgePush`). What the bridge holds (`outsideSynced.text`) is the text as written here, so neither side edits the other back. **An outside delete before its post** (each has its own trigger) makes the message already deleted, under the id the post would make, so the late post finds it and adds nothing. **An approved proposal goes out**: `onApproval`, having made an agent's proposed reply a plain one as the app, enqueues `nexus-bridgePush` for it (the bridge never takes the app's own changes; a reply holding an outsider's plan stays, its agent's own message going out instead). `TestBridgeReactions`, `TestBridgeFiles`, `TestBridgeMentions`, `TestBridgeDeleteBeforePost` and `TestBridgeApprovedProposal` cover them.

## Changed in forge 26f-2: outside avatars

The `chat.messaging@1` contract's message author has an optional `avatar`: an https URL, or a data: image, of their picture when the service gives one. Slack gives the profile's `image_72` and Discord the avatar on its CDN; Teams gives none, since Graph's photos need a token. The Messaging test server draws an initial on a colour as an SVG data image. A bridged message keeps it as `authorAvatar`, which Messaging shows beside the outside author's name. `TestBridge` checks it.

## Changed in forge 26k-1: spaces and channel styles

**Styles**: *Channel* gained `style` (`chat`, the default and every older channel's, `posts` or `forum`), `space`, `spaceOpen` and `announcements` (only the space's owner, its moderators and the channel's admins start posts there; 26k-2 holds it). `nexus.channel.create` takes `style`, `space` and `announcements`; in a space only its owner or a moderator makes channels, and a channel of a private space is private (`private: true`) with `spaceOpen` set unless it is private to itself. `nexus.channel.setStyle {style}` (`cmd-nexus-channel-setStyle`) lets the channel's owner turn a chat into posts and refuses every other change with the code `style`. Direct conversations stay `chat`. The `channels` query gives each row's `style`, `space` and `announcements`.

**Spaces**: `nexusSpace` (name, description, icon, owner, private, `subject` `{type, id, label}` for an app's space per course or section, template, archived) holds channels; `nexusSpaceMember` (`<space>-<user>`, `role` member, moderator or owner, `private` and the space's `owner` copied for the row rule, so the owner reaches a new private space's memberships before the app's grants arrive) is one membership; `nexusSpaceTemplate` (name, description, `channels` `[{name, style, announcements, topic, private}]`) is a tenant's own template. Commands, each on the space: `nexus.space.create {name, description?, icon?, private?, template?, subject?}` makes the space, its owner's membership, its channels (ids `<space>-<name>`) and their admin memberships in one batch, from the built-in templates `team` (general, announcements), `class` (discussion, questions as a forum, announcements) and `community` (welcome, forum, off-topic) or a template record; `nexus.space.join` (not a private space), `nexus.space.addMember {user, role?}` (its owner or a moderator; only the owner makes moderators), `nexus.space.leave` (not its owner) and `nexus.space.removeMember {user}` (its owner or a moderator; only the owner removes a moderator; nobody removes the owner). The `channels` query also gives `spaces` (the caller's, with their `role`) and `others` (spaces not private that they may join).

**Access**: two app roles granted per space by the app, *Space member* (`spaceMember`: reads a private space and its members) and *Space moderator* (`spaceModerator`: also adds and removes its members). The `onSpaceMember` trigger (`nexus-onSpaceMember`), on a membership made or deleted, grants them when the membership is vouched for (made by the space's owner, a moderator, or the person themselves in a space that is not private), makes the person a member of the space's shared channels (not archived, and not private or `spaceOpen`) and gives them the channel `member` role on its `spaceOpen` ones; on leaving it deletes those channel memberships and revokes all of it. `onSpaceChannel` (`nexus-onSpaceChannel`) does the same for a channel the space's owner or a moderator makes later, for everyone holding *Space member*. Since a trigger does not see its own app's changes, these triggers grant and revoke the channel roles themselves rather than leave it to `onMember`. Messages, reactions and pins of a private space's channels are read by the channel `member` role as before.

**Deviation from the plan**: space members are their own entity type (`nexusSpaceMember`), not `nexusMember` rows with a `space`, so a channel's members list stays one per channel and leaving a space is one delete.

**Trigger records keep user ids**: *On record changed* (`records/nodes`) now decodes `record` and `old` keeping whole numbers past 2^53 as text, so `string(record._createdBy)` is the person's id; before, real (TSID) user ids lost their last digits, and a trigger comparing who made a record with a user id (`onSpaceMember`, `onMember`) never matched (`TestExactRecord`).

`TestChannelStyles`, `TestSpaces` and `TestPrivateSpaces` cover it.

## Changed in forge 26k-2: posts

**Posts**: a top-level message of a channel whose style is `posts` is a post. *Message* gained `subject` (searchable), `body` (`richText`, searchable: the article), `bodyText` (a formula, its plain text for a card's first lines), `versions` and `activityAt` (when a top-level message was posted or last replied to, RFC 3339; set by `onMessageShape`, which also sets it on a post when a reply arrives), with the index `by_activity` (`channel`, `activityAt`) that orders a posts channel. People may not set `activityAt` or `versions`. `nexus.message.post` takes `subject` and `body`: a post needs a subject (*a post needs a subject*), an agent's defaults to its text's first line, and its `text` is the subject when left out, so notifications, mentions, search and bridges keep working on `text`; a reply needs none. In a channel with `announcements` only the channel's admins and owner, the space's owner and moderators, and agents start posts (*only the channel's admins and the space's owners and moderators start posts here; reply to one instead*); everyone replies.

**Versions**: `nexus.message.edit` also takes `subject` and `body`; editing a post keeps what it replaced as a `nexusPostVersion` (`<post>-v<n>`: `post`, `channel`, `private`, `version`, `subject`, `body`, `text`, `by`, `writtenAt`; read as the post's channel is, written only through the command) and counts them in the post's `versions`.

**Following**: the `onPostReply` trigger (`nexus-onPostReply`) notifies a post's author and everyone who replied before of a new reply (*Notify*, kind `reply`, key `nexus:<post>:reply:<reply id>`, title *New reply to <subject>*, linking to the thread), leaving out the replier and anyone the reply mentions (who are notified of the mention).

**Agents**: the *Channel agent* role may ask for `nexusSpaceMember` (with a row rule that shows it none), since `message.post` reads the poster's space membership for announcements.

**Deviations from the plan**: the order is the `activityAt` field the app keeps, not an app projector, since an index serves a virtual list's window; following is implicit, with one notification per reply rather than a batch.

`TestPosts` and `TestAnnouncements` cover it.

## Changed in forge 26k-3a: forum boards and topics

**Boards**: a channel whose style is `forum` holds *Board*s (`nexusBoard`: `channel`, `name` (searchable), `description`, `parent` for a sub-board, `position`, `locked`, `private`, and the counts the app keeps: `topics`, `posts`, `activityAt`, `lastTopic`; index `by_channel`). `nexus.board.create` and `nexus.board.update` (name, description, parent, position, locked) are for the channel's admins and owner and the space's owner and moderators (*only the channel's owner and admins and its space's owners and moderators…*), only in a forum (*boards are only in a forum channel*); a parent must be a board of the same forum. A *Channel* has `tags`, the forum's tag list, set by `nexus.channel.create` (trimmed, without duplicates); the Class and Community templates give their forum one (homework, exams, labs; question, idea, bug).

**Topics**: a forum's top-level messages are topics. `nexus.message.post` needs a `subject` (*a topic needs a subject*) and a `board` of the forum (*choose a board of this forum for the topic*), keeps only the `tags` in the channel's list, and refuses a topic on a locked board (*the board is locked: only moderators start topics there*) and a reply in a locked topic (*the topic is locked: only moderators reply*) but from moderators. *Message* gained `board`, `tags`, `sticky`, `locked`, `solved`, `answer`, `number` and `quote` (index `by_board`: `board`, `activityAt`); people may not set the flags or the number. `onMessageShape` numbers each reply in order (`number`, 1 for the first), starts a topic with `replies: 0` (so *unanswered* is `replies == 0`) and keeps its board's counts and latest activity.

**Quotes**: a reply's `quote` names one post of its own topic (*a reply quotes only a post of its own topic*); the message keeps `{id, number, author, authorName, text}`, the text cut at 500 characters, so the quote stays as it was.

**Flags**: `nexus.topic.setFlags {sticky?, locked?, solved?, answer?}` lets a moderator pin and lock a topic and its author or a moderator mark it solved or accept a reply of it as the answer (which also marks it solved). A person cannot update another's message (the row rule), so the command writes a *Topic mark* (`nexusTopicMark`: `topic`, `channel`, `private`, `set`, `by`, `role`; made only by the command) and the `onTopicMark` trigger, running as the app, applies `set` to the topic: the approval pattern of `nexusApproval`. **A topic whose accepted answer is deleted is no longer solved** (forge 099-153): `nexus.message.delete` writes a mark (`role: answerer`) that clears `solved` and `answer`, `nexus.mod.apply` clears them as it removes the reply, and `nexus-bridgePull` does when the reply is deleted outside. A deleted reply cannot be accepted, and `onTopicMark` leaves out an answer deleted since. The hourly `onAnswerSweep` mends a topic still solved by a deleted reply. A topic marked solved without an answer stays solved. Whatever else comes to delete or hide a reply must clear the answer too.

**Agents**: the *Channel agent* role reads `nexusBoard` in its channels, since `message.post` reads the board.

**Deviations from the plan**: the board order is `position`, a number, not a rank; per-board moderators wait for 26k-3c; the flags go through `nexusTopicMark` rather than an update by the moderator. A record command (`record.create` of a board, `record.update` of a topic by its author) can still set what the commands check, as for posts: the commands are what Messaging uses.

`TestForums` covers it.

## Changed in forge 26k-3b: reading and watching a forum

**Read marks**: `nexus.forum.markRead` (target the forum channel; `topic` and `number`, or `board`) keeps a *Forum read mark* (`nexusTopicRead`, id `<topic or board>-<user>`: `subject`, `kind`, `channel`, `board`, `user`, `read`, `at`, `private`) for its caller only: a topic's last reply number read, which only moves forward, or when a board was last seen. Each person reads only their own marks (the user role's row rule). A forum shows a topic as *New* when it has no mark and *N new* when it has more replies than its mark, and a board with activity after its mark as having new posts.

**Watching**: `nexus.forum.watch` (target the forum; `topic`, `board` or neither for the whole forum; `on`, true by default) keeps a *Forum watch* (`nexusWatch`, id `<topic, board or channel>-<user>`, each person reading only their own). The `onForumWatch` trigger tells the watchers of a forum, of a topic's board and, for a reply, of the topic, of each new topic (key `nexus:<topic>:topic`, *New topic on <board>: <subject>*) and reply (key `nexus:<topic>:reply:<reply>`, the same key `onPostReply` uses, so someone who both follows and watches a topic is told once), leaving out the author and anyone mentioned.

**Helpful**: a message's `helpful` is its count of 👍 reactions, kept by `onReactionCount` (index `by_helpful`: `parent`, `helpful`); a topic's most helpful reply is the one with the most.

**Deviations from the plan**: helpful votes are the 👍 reaction rather than `nexusVote` (which holds a card's slot votes); the read mark is a record per person and topic, not the unread projector; watchers are told once per topic or reply, not in a batch.

`TestForumReadingWatching` covers it.

## Changed in forge 26k-3c-1: moderating a forum

**Who moderates**: a forum's moderators are the channel's owner and admins, its space's owner and moderators, and a board's own moderators (`nexusBoard.moderators`, user ids, named by `nexus.board.update {moderators}` only by the channel's and space's moderators). A board's moderators rename and lock it, make its topics sticky or locked, take replies in its locked topics, and move, merge, split, remove and note there.

**Moderation actions**: `nexus.topic.move {board}`, `nexus.topic.merge {into}`, `nexus.topic.split {posts, subject, board?}`, `nexus.message.remove {reason}` and `nexus.topic.note {text}` (each on its topic or post) check who may act and keep a *Moderation action* (`nexusModAction`: `action`, `channel`, `topic`, `message`, `board`, `into`, `posts`, `subject`, `text`, `by`, `applied`). The `onModAction` trigger sends `nexus.mod.apply` as the app, since a moderator may not change other people's messages, which applies the action in one batch:
- a **move** sets the topic's board and both boards' topic and post counts; its read marks and watches stay with it (they are keyed by the topic);
- a **merge** makes the topic and its replies replies of the other topic, every reply numbered again in the order written, moves its watchers' watches to the other topic and drops its read marks;
- a **split** makes the earliest chosen reply a new topic (`subject`, `board`) with the rest as its replies, and numbers both topics' replies again;
- a **removal** blanks the post like a deletion and keeps `removedReason` and `removedBy`; its author is told why (key `nexus:<message>:removed`);
- every action is added to the topic's `modNotes` (`[{action, text, by, at, board, into, subject, from}]`), the moderation history a topic shows.

An action is applied once (`applied`), and only an app or service principal runs `nexus.mod.apply`. `TestForumModeration` covers it.

## Changed in forge 26k-3c-2: reports

**Reporting**: `nexus.message.report {reason}` (on a forum topic or reply; a member of the channel, not on their own post) keeps a *Report* (`nexusReport`, id `<message>-r-<user>`: `message`, `topic`, `board`, `channel`, `reason`, `excerpt`, `author`, `by`, `mods`, `status` open, removed or dismissed, `resolvedBy`, `note`). `mods` copies the forum's moderators of the time (the channel's owner and admins, its space's owner and moderators, the board's own); a report is read only by its reporter and them, and the `onReport` trigger tells them (key `nexus:<message>:report:<reporter>`). A person has one report per post; reporting again after it was resolved reopens it.

**Resolving**: `nexus.report.resolve {action, note?}` by one of the forum's moderators resolves every open report of the post: `remove` keeps a `nexusModAction` removal (the note, else the report's reason, as its reason; *Changed in forge 26k-3c-1*), `dismiss` leaves the post.

**Deviations from the plan**: a report is seen by the moderators of the time it was made, not those named later; forum search needed nothing new in the Nexus (Messaging filters the records search by board and tag).

`TestForumReports` covers it.

## Changed in forge 26k-4a: posts and forums across bridges

A posts or forum channel bridges to an outside channel of the same style (`chat.messaging@1`'s `Channel.style`, *Connectors.md* › *Changed in forge 26k-4a*): a Teams channel is a posts channel, a Discord forum a forum channel; Slack has only chat.

- **Out** (`nexus-bridgePush`, started by `onBridgeOut`, which now also fires on a changed `subject`): a top-level message's `subject` and `tags` go out with `message.post`; a changed subject goes out with `message.edit` (`outsideSynced.subject`). Tags changed later stay here: the contract's edit has no tags.
- **In** (`nexus-bridgePull`): a new top-level message keeps its `subject` (else its first line, up to 120 characters, since a posts channel needs one) and, in a forum, the `tags` the channel's list has and the channel's **first board by position** (outside services have no boards); an edit changes subject and tags too.
- **Echo without a key**: Discord takes no nonce for a forum post, so our own topic comes back keyless as the bot's. While one of our messages of that subject in the channel has no outside id yet, the pull fails retryably and waits, and once the push has kept the outside id the echo is skipped as known.

**Decisions** (plan 026k-4 › *Decisions*): outside tags the channel lacks are dropped, not added; topics land on the first board.

`TestBridgeForum`, `TestBridgePosts` and the forum part of `TestBridgeDiscord` cover it.

## Changed in forge 26k-4b: agents in forums

A listening agent (`nexusAgent.listens`, forge 26j-3e-2a) in a forum channel answers topics, not every post.

- **What it hears** (`nexus-onHeard`): in a forum it hears only a new topic; replies are left to people, or to a mention.
- **When it answers** (`nexus-agentRun`): after its delay, a topic someone has already answered is skipped. Its reply goes under the topic (proposed when its autonomy says so), and its facts carry `newTopic` and `topic` (`{id, channel, style, subject, tags, solved, link}`); the thread it reads is the topic with its replies.
- **Duplicates**: the agent is given `nexus.similarTopics {channel, text, exclude?}` (a new tool: top-level messages of the channel with a subject, found by the records' search, the topic named in `exclude` left out) and the `nexus-agentReply` prompt asks it to point to an earlier topic that answers the question, else to answer, else PASS. A duplicate is a link in the reply, never a moderator's merge.
- **Reading a topic**: `nexus.readChannel` takes `topic` to read one topic with its replies; its messages carry `subject`, `board`, `tags`, `replies` and `solved`, and its title names the topic.

**Decisions** (plan 026k-4 › *Decisions*): agents answer forums by listening, not by a separate setting; a duplicate is a link, not a merge.

`TestForumAgents` covers it.

## Tests

- `TestForumAgents` (26k-4b): a listening tutor answers a new topic under it, hears no reply, skips a topic answered before it ran; `nexus.similarTopics` finds the earlier topic and leaves out the one named; `readChannel` reads one topic with its replies.
- `TestBridgeForum` and `TestBridgePosts` (26k-4a): a topic started outside lands on the first board with the forum's tags, its reply in its thread; a topic or post started here goes out with its subject and tags once; a subject changed here changes outside; an outside post without a subject takes its first line. `TestBridgeDiscord` adds a Discord forum, whose keyless echo is not posted twice.
- `TestForumReports` (26k-3c-2): one open report per person and post, refused outside a forum, for non-members and on one's own post; the moderators are told, not the reporter; resolving removes the post for the report's reason or dismisses it, and a resolved report may be made again.
- `TestForumModeration` (26k-3c-1): only moderators (a board's own among them) act; a move, a merge and a split leave every post in one topic numbered in order with the boards' counts, watches and read marks following; a removal keeps its reason and tells its author; notes record each action.
- `TestVouchedGuests` (26j-4b): only an administrator vouches; the guest's agent is made, answers a mention, and the request is counted; at the limit the guest is told to wait; once he leaves the tenant his mention gets the link hint.

`go test ./features/nexus`:
- `TestReadChannelTool` runs `nexus.readChannel` as the chat does: passages with their links, deleted messages left out, `since` and `until`, and a private channel refused.
- `TestChannels` covers posting, a live `unread` subscription, joining, retries, unread counts, mark read, editing, deleting, reactions, mentions and archiving.
- `TestChannelStyles`, `TestSpaces` and `TestPrivateSpaces` (forge 26k-1) cover styles, the Class template, joining, leaving and private spaces.
- `TestPosts` and `TestAnnouncements` (forge 26k-2) cover posts, versions and announcements; `TestForums` (forge 26k-3a) boards, tags, topics, numbering, quotes, flags and locks; `TestForumReadingWatching` (forge 26k-3b) read marks, watching and helpful counts.
- `TestPrivateChannels` covers hiding, adding, a forged membership, leaving and direct conversations.
- `TestDocument` checks the blueprints-only document.
- `TestAgents` covers agent members (forge 28m), and `TestAgentCitesAndProposes` citations and proposed replies (forge 26j-2). `TestChatIdentities` covers linking chat accounts (forge 26j-3a), `TestBotMentions` bot mentions with plans and confirmation (forge 26j-3b), and `TestAgentsHearOutsiders` outsiders' requests waiting for a member (forge 26j-3c). Cards, votes and settling are covered end to end by Forge's `starter/calendar` `TestScheduler` (forge 28m-2).

The fixture is the stack serve wires, with access control and a job runner for the triggers.

## Not built yet

- Mention counts per channel: mentions reach people as notifications instead.
- Removing someone else from a channel (a space's owner or moderator removes people from a space, forge 26k-1).
- Archiving a space, and editing a space template from the app.
- Retention settings and channel export.
- Bridges: a mention of an outside member whose account is not linked stays as written (`@<member id>`). An outside file's content stays outside (the contract has no download).
- A record command sent directly (`record.create` on `nexusMessage`) skips the command's checks: entity and row rules still hold, but such a message may claim `private: false` in a private channel.

## Changed in forge 30m: a message's link in the facts

A run's `facts` also carry `link`, the message's workbench link (`workbench:nexusChannel/<channel>?message=<message>`), so an agent with `tasks.create` can name it as the task's `source` (Tasks proposals from channel messages, forge 30m).

## Changed in forge 26l-2c

`nexus-agentReply` reads `people.availability` for the asker and the channel's members (quietly; nothing without People) and its prompt says who is around: `Who is around now: user:3 Away until Mon Jan 5, 9:00 AM (their time 18:20, Europe/Berlin); …`.

## Changed in forge 68a-1: space roles

A space's roles are **viewer, writer, moderator and owner** (`nexusSpaceMember.role`; `member`, from before, is read as writer everywhere and stored as writer when given). A viewer reads, reacts and replies in threads but never starts a message, post or topic (Tony, 2026-12-12); a writer posts; a moderator adds people as viewers or writers, moves them between those two, makes channels and moderates forums; the owner also makes and unmakes moderators. Nobody becomes owner by a command, so a guest is at most a moderator.

- `nexus.space.addMember {user, role?}` takes `viewer`, `writer` (the default) or `moderator` (owner only); `nexus.space.join` joins as a writer.
- `nexus.space.setRole {user, role}` (`cmd-nexus-space-setRole`, new) changes a member's role: the owner anyone's but their own, a moderator only between viewer and writer. `nexusSpaceMember` takes `access.commands` (only the space commands write it), so `record.update` cannot raise anyone; its update rule lets the space's owner and moderators through to the command.
- `onSpaceMember` also follows `updated`: a role raised to moderator by the owner grants *Space moderator*, one lowered takes it away.
- **Who posts in a channel**: `nexusChannel.postRole` (`moderator`, set by `nexus.channel.create {postRole}`) lets only the channel's admins and the space's owner and moderators post there at all; `announcements` keeps its meaning (only they start posts, everyone replies). The `channels` query gives each channel's `postRole` and each space's `role` as one of the four.

**Deviation from the plan**: no `nexus.space.migrateRoles` command and no *Space role* node: the library app is installed once per tenant and never upgraded in place, so old `member` rows are read as writer where roles are compared, and the role is read from the membership in each command's own decision, as the forum's moderator checks already did. 68a-2's audiences add the one shared decision.

`TestSpaceRoles` covers it.

## Changed in forge 68a-2: audiences

A space's owner lets people of the tenant in without adding them one by one: `nexusSpace.audiences` is a list of `{who, role}`, `who` being `members` (every member of the tenant, never a guest) or `role:<id>` (everyone holding that tenant role on the tenant itself: built-in, custom or contributed), `role` viewer, writer or moderator (an audience never makes an owner). Tony chose this on 2026-12-12: roles come from tenant roles because there are no RBAC groups yet, and they are **checked at each request**, not copied.

- `nexus.space.setAudiences {audiences}` (`cmd-nexus-space-setAudiences`, new; owner only, at most 20, each `who` once) is the only command that writes a space after it is made (`nexusSpace.access.commands`).
- A person's role in a space is the higher of their own and their audiences', worked out by every command that reads it (message, board, channel, topic and moderation commands, `space.addMember`, `setRole`, `removeMember`) and by the `channels` query, from the new *Tenant roles* node (`authz.tenantRoles`: the role ids as text and `member`).
- The user role's row rule shows a space, a private one too, to everyone its audiences reach (`principal.member`, `principal.holdsRole('role:<id>')`, new in row rules); `channels` offers it under `others`, and `nexus.space.join` joins it with the audience's role and `nexusSpaceMember.via = "audience"` (an open space joins as at least a writer). `onSpaceMember` vouches for such a membership by the person's tenant roles and makes an audience's moderators *Space moderator*; it now also follows the app's own changes (`ownChanges`).
- `onAudienceSweep` (`nexus-onAudienceSweep`, hourly, as the app) removes the memberships audiences gave that none reaches any more and gives the rest their audiences' current role; a role set by hand (`space.setRole` clears `via`) is left alone. Until the sweep runs, someone who lost the role still posts in channels they had joined, but no longer acts as a space moderator.
- Agents hold `entity:nexusSpace.read` with the row rule `false`, so commands they send read no space.

`TestSpaceAudiences` covers it.

## Changed in forge 49b-1: assignments in threads

A member asking a mentioned agent to take the work on (`/assign`, or *take this*, *take it*, *take on*, *take over*) makes `nexus-onMention` enqueue `nexus-takeOn` as that agent (`take-<message>-<agent>`) instead of `nexus-agentRun`: it makes the work an assignment of the Assignments app homed in the thread and posts `ack-tk-<message>-<agent>` with a card `{kind: assignment, assignment}` (`documentation/Assignments.md` › *Built in forge 49b-1*). An agent with an assignment card in a thread is not run by a mention there; the new `onAssignmentReply` trigger passes each reply in such a thread to its assignments (`nexus-assignmentHeard`, as the agent, sending `assignments.agent.heard`), and the assignment's turn reports are the agent's own messages in the thread, carrying the same card. Without the Assignments app installed, take-on answers that it could not take the work on.

## Changed in forge 68c-1: invites

A space's owner and moderators invite people (`nexusInvite`, new, written only by `nexus.invite.create|revoke`):

- **Personal** invites (`invite.create {email, role?, days?}`) are for one address, used once. The `onInvite` trigger (as the app) mails a join link, `https://<first guest host>/join/<token>`, with a fixed text naming the space, the tenant and who invited, through the tenant's sender (the app setting `inviteConnection`, a `mail.transport@1` connection, sent as the tenant's service principal) or the deployment's sender (`identity.mail`, 68b-1). An address of a member of the tenant is instead added to the space at once, with the invite's role and no mail. The invite's `status` then says `sent`, `added` (with `member`) or `failed` (with `error`).
- **The tenant's own sender** (forge 099-164): *Settings › Nexus › Invite sender* offers the tenant's own mail connections, never a person's. The invite is from the connection's first *Send as* address, or its mailbox's on Axiom's servers (`inviteFrom` in `wiring/nexusinvites.go`). One that is gone, a person's own, or without an address fails the invite with what to do about it.
- **Open** invites (`invite.create {kind: "open", maxUses?, domains?, approval?}`) are a link and an eight-letter `code` from a 31-letter alphabet without look-alikes. The code is unique in the deployment: the *Invite code* node (`nexus.inviteCode`, `features/nexus/invites`) reserves it in the services account's KV `nexus_invite_codes` (`code.<CODE>` → tenant and invite), and `invites.Lookup` finds an invite from a code as typed. 68c-2 joins with them.
- Defaults (Q9, as proposed): 30 days, 100 uses for an open invite, no domain limit, no approval. A moderator invites viewers and writers; only the owner invites a moderator, and only by email, never by link. `token` is `i<tenant>_` and 43 random characters (*Random token*).
- The space's moderators and whoever made an invite see it; `invite.revoke` (the same people) sets `revoked`.
- **Block this email** (`nexusBlock`, new, written only by `nexus.block.create|remove`): a moderator blocks an address in the whole tenant from a space they moderate. A personal invite to a blocked address is never mailed (`failed`, "blocked"), and 68c-2's join refuses it. The space's moderators see and remove the blocks made from it.
- A membership the app makes from an invite names it (`nexusSpaceMember.invite`), and `onSpaceMember` vouches for it because the app made it (`_createdBy` 0) with an invite, granting *Space moderator* for a moderator's invite.
- *Mail an invite* (`nexus.inviteMail`, trigger kind) and *Invite code* run only for the Nexus app; their dependencies are wired from `wiring/nexusinvites.go` (`identity.MemberByEmail`, `TenantName`, `UserName`, the guest hosts, the senders).

`TestInvites`, `TestJoinMember`, `TestBlock` and `TestInviteMailFails` cover it, and `features/nexus/invites`' `TestCodes` and `TestNodes` cover the codes and the nodes (the tenant's sender is tested at the node, given a connection, not through the app setting, which the Nexus test stack does not serve).

## Changed in forge 68c-2: joining and leaving

People join a space by invite on the guest host (`features/nexus/public`, wired as routes from `wiring/nexusinvites.go`):

- **Pages**: `/join` asks for an open invite's code and forwards `/join?code=` to `/join/<token>` (codes found with `invites.Lookup`); `/join/<token>` shows the space's name, icon, description and tenant and asks for the email address. They are plain server-rendered pages (a strict CSP, `noindex`, never cached) until the guest client draws them (68g-1), and they answer only on a guest host.
- **API**: `POST /api/v1/guest/join/<token>/code {email, stamp?, solution?}` checks the invite lets the address in and mails a six-digit code with 68b's `guest.IssueCode` (a blocked address is answered the same and mailed nothing); `POST /api/v1/guest/join/<token> {email, code, name?}` checks it with `guest.CheckCode`, adds the person as a **space guest** of the tenant (`tenantservice.AddGuest` with `Space`; a member of the tenant is answered `member: true` and added as themselves), and sends `nexus.invite.join` as the Nexus app; a guest's guest session starts on the same code (`guest.SignedIn`), answering `{status: joined|requested, space, tenant, member}`.
- **Limits**: joins an hour per invite and per tenant (the app setting `joinsPerHour`, 60), in the services account's KV `nexus_join_rates`; while an invite's bucket is below half, the code needs proof of work first (428 `challenge` with a signed `stamp` used once, `nexus_join_stamps`, difficulty from forms' `DifficultyFor`). Turnstile is not used here yet.
- **The space guests allowance** (Q8, Q18): space guests (`Membership.Via` `space`) count against the app setting `guestAllowance` (100), apart from other guests' cap; past it the join is refused with *This space is full* and the tenant's Owners are notified once a day (`authz.Owners`). Global spaces (tenant 2) have no allowance.
- **The join** (`nexus.invite.join`, sent only by the app or a service; `cmd-nexus-invite-join`): refuses a revoked, expired, used-up or blocked invite, a personal invite for another address and an open one outside its `domains`; counts the use in the same commit (expect `_seq`), so two joiners never take the last use; makes the `nexusSpaceMember` with the invite's role, `status: requested` when the invite needs approval. Someone already in the space uses nothing.
- **Approval**: `onJoinRequest` notifies the space's owner and moderators; `nexus.space.approve {user}` (a moderator) sets `status: active`, and only then `onSpaceMember` grants the space roles. `space.removeMember` turns them away.
- **Leaving**: `onSpaceLeft` runs *Leave tenant* (`nexus.leaveTenant`, the Nexus app only) when a person's last space membership in the tenant goes, which removes a space guest's membership of the tenant (`identity.SpaceGuest`, then `RemoveMember`); members and other guests stay.
- **Guests' standing**: a message a guest posts carries `standing: guest` (*Current user*'s new `guest` output), which the message's create rule allows only for a guest, and channel agents weigh it as an outsider's (26j-3c).
- *Space member*, *Space moderator* and *Private channel member* are `guests: true`, so the app grants them to guests; what else guests reach is 68d-1's allow list.

`TestJoins`, `TestGuestStanding` and `TestJoinPages` (two processes over one JetStream) cover it, with `tenantservice`'s `TestGuestAllowance`.

## Changed in forge 68d-1: what guests reach

- A manifest may mark **queries** and **pages** `guests: true`; an installed app's **command** is open to guests when a role with `guests: true` holds its action (`apps.Manifest.ForGuests`). Nothing else of an app reaches a guest, even where a row rule would let it.
- Nexus marks `nexus.channels`, `nexus.messages` and `nexus.unread`. Its commands open to guests follow its `guests: true` roles: *Space member*, *Space moderator*, *Private channel member* and the new **Channel guest** (`channelGuest`).
- **Channel guest** is held per channel: `onGuestMember` (on `nexusMember` created or deleted, its own changes too) grants it to a person who is not a member of the tenant (*Tenant roles*' `member`) when they join a channel and takes it back when they leave. It reads the channel and its members, messages, reactions, votes, pins, post versions, boards, topic marks and moderation actions, and makes messages, reactions, votes, topic reads, watches and reports, all by `principal.hasRole('channelGuest', record.channel)`.

`TestGuestChannelAccess` covers it, with `apps`' `TestForGuests`.


## Changed in forge 68e-1: global spaces

Global spaces are Nexus spaces in the global tenant (`features.GlobalTenantID`, 2; Q6, Tony 2026-12-12: as proposed), open to people from every tenant: Axiom's Support and Training spaces, a beta testers' community.

- **The global tenant is a hosting tenant**: `identity.EnsureGlobalTenant` makes its row once (named by the guest hosts' brand, else *Axiom*; renamed when that changes), and the `globalspaces` wiring seeds the Nexus app there at every start. It has no members: `tenantservice` refuses to add one or delete it (409 `global_tenant`) and leaves it out of the tenant list, so nobody's session starts there. People reach it only as its guests.
- **Global spaces administrator** (`authz.RoleGlobalSpacesAdmin`, 120, a contributed role): every permission in the global tenant, crossing app fences as an Owner does. Three new `authz.Role` fields hold it there: `Pinned` (granted and honoured only on `tenant:2`), `Fences` and `SuperOnly` (only a Super Administrator grants it, `Policy.MayGrant`; never a guest, `GuestMay`). When the global tenant is made, the root tenant's Owners get it, else the Super Administrators.
- **Acting there from one's own tenant**: a member's live connection runs a frame naming tenant `2` as a holder of the role there (a member principal of tenant 2), or as the member's guest there once they joined a space, and refuses it otherwise (403 `not_a_guest`; `liveservice.Global`, `nexusglobal.Reach`). Frames naming any other tenant still run in the member's own.
- **Every Axiom member** (deviation from the slice plan: no new `everyone` audience): in the global tenant, the `members` audience means every member of some tenant. `authz.IsMember` answers it there through `authz.SetMembersAnywhere` (`identity.MembersAnywhere`: an enabled, non-guest membership of another tenant, cached 15 seconds), so `principal.member`, *Tenant roles*' `member` and every audience check work unchanged. The Messaging app labels it *Every Axiom member* there (68f-2).
- **Joining**: `nexus.global.join {space}` (a live call; `nexusglobal.Join`) takes a member of a tenant into a global space whose audiences include `members`, with no emailed code, since their session proves who they are: it adds them as a space guest of the global tenant by their account's email (`AddGuest` with `Space`, so leaving the last space takes them out), then the Nexus app sends `nexus.space.joinEveryone {user}`, which writes their `nexusSpaceMember` with `via: audience` and the audience's role, a moderator audience joining as a writer. `onSpaceMember` grants roles for such a membership written by the app. A refused join takes the new guest out again.
- **Offered spaces**: `guest.home` on a member's session shows only the global tenant (the spaces they joined) and `offered`, the global spaces open to members that they have not joined.
- **Names there** (forge 099-064): `userservice.Names` names the global tenant's guests and also whoever holds a role on it, since a Global spaces administrator works there without joining; without it their messages and memberships showed their user id. In every other tenant only its members and guests are named (`TestNamesInTheGlobalTenant`).

`TestGlobalSpaces` (the role pinned and granted only by a Super Administrator, an administrator making spaces there, another tenant's Owner refused, `offered`, joining twice, the closed space hidden, the joined member's role and home) , `TestGlobalTenant` (the row, the role given to the root tenant's Owners, members anywhere) and `TestMemberFramesInTheGlobalTenant` cover it.

## Changed in forge 68r-1: space and channel documents

Every space and every chat or posts channel has a document, drawn first in it and folding to one pinned line (`doc.pinnedHeader`, `ServerUI.md` › *Changed in forge 68r-1*); a forum has a short blurb instead.

- **Fields**: `nexusSpace` and `nexusChannel` gain `doc` (`richText`), `docTitle` (empty reads *About <name>*), `docText` (its plain text, for agents and the pinned line), `docAt` and `docBy` (when and by whom it last changed); `nexusChannel` gains `blurb` (a forum's, Markdown, at most 500 characters). `nexusSpaceTemplate` gains `doc`, a template's starter document.
- **Editing together**: the collaboration kind `nexusDoc` (`features/nexus/spacedocs`, `{space}` or `{channel}`, opened with `doc.richText`'s `room` prop) lets in whoever reads the space or channel, and writes for its editors (`spacedocs.MayEdit`): the record's owner, the space's moderators (guests too, when made moderators), the Nexus administrators and the tenant's Owner (in the global tenant, its Global spaces administrators, now `authz.IsOwner` there). A forum has no room (400 `forum_blurb`). The writer's save is the app's `nexus.space.saveDoc` or `nexus.channel.saveDoc` `{content, text, by}`, which only the app sends, so the record keeps `docAt`, `docBy` and `docText` with the document.
- **Title and blurb**: `nexus.space.setDoc {title}` and `nexus.channel.setDoc {title}` or `{blurb}` (a forum's only), by the same editors. The two types' update rules now let a space's moderators, the Nexus administrators and the tenant's Owner (never a guest) write them; `nexusSpace` still takes only its listed commands.
- **Updated**: `nexusDocSeen` (`s-<space>-<user>` or `c-<channel>-<user>`, each person's own) holds the `docAt` a person saw, set by `nexus.space.docSeen` and `nexus.channel.docSeen` (guests too). The `nexus.doc {space}` or `{channel}` query (guests too) gives `{found, kind, id, name, forum, title, doc, blurb, text, empty, at, by, updated}`, where `updated` is true until the caller marks the latest version seen. A change notifies nobody.
- **Starter documents**: `nexus.space.create` gives a new space its template's document, or *Welcome*, *Rules* and *How to get help* from the built-in templates.
- **Agents**: `nexus-agentRun` passes the channel's document (a forum's blurb) and its space's as `facts.channel.document` and `facts.space`, and `nexus-agentReply`'s prompt shows them as untrusted data.

Deviation: the document is drawn above the transcript and folds when the transcript scrolls, rather than being the transcript's first row, since `mui.virtualList` windows its rows on the server.

`TestSpaceDocuments` covers it (the starter document, the room's writers and readers, saves by the app only, *Updated* per person, the title's editors, a forum's blurb, an agent given both documents).

## Changed in forge 49b-2: agents edit and pin their own messages

An agent edits its own messages (`nexus.message.edit`: the message's `agent` must be the sender's agent; the *Channel agent* role gained `nexusMessage.update`, which the type's update rule already kept to its own) and pins them (`nexus.message.pin`, `by` `agent:<id>`; the role gained `nexusPin.read|create`, the pin's row rule and `nexusPin`'s create rule an agent's own pin). Assignments keep their status message current this way (`Assignments.md` › *Built in forge 49b-2*).

## Changed in forge 68f-1: the Access tab's server side

What a space's Access tab (Forge's Messaging app) needs beyond 68a's and 68c's commands.

- **Access facts**: the `nexus.access {space}` query (guests too) gives the caller's role in the space (`viewer`, `writer`, `moderator` or `owner`, with its audiences) and `asked`; for the space's owner and moderators also `allowance` (the app setting `guestAllowance`), `guests` (guests who joined the tenant by a space), `members` (whom a members audience reaches), `roles` (`[{id, name, people}]`, the tenant roles an audience may name: built-in, contributed and the tenant's custom roles, never an app's, from `authz.TenantRoleChoices`), `sender` (`tenant` when the app setting `inviteConnection` is set, `deployment` when the deployment's `identity.mail` sender is, else `none`), `joinBase` (where invite links point, before the token), `guestUsers` (which of its people are guests) and `audiences`. The facts come from the node *Space access facts* (`nexus.accessFacts`, `nexus/invites`), only the Nexus app's graphs use it and a guest learns none of it.
- **Ask to write**: `nexus.space.askToWrite` (a viewer who joined, guests too) sets `askedAt` on their `nexusSpaceMember`, and the trigger `onAskToWrite` tells the space's owner and moderators (key `nexus:<space>:write:<user>:<askedAt>`, linking `workbench:nexusSpace/<space>`). `nexus.space.setRole` answers it: `writer` lets them write, `viewer` keeps them a viewer, and either clears `askedAt`. The `nexus.channels` query's spaces say `asked`. A person may now update their own membership, still only through the commands `nexusSpaceMember`'s `access.commands` lists.
- **Block a guest by name**: `nexus.block.create` takes `user` in place of `email`, blocking the address a guest of the tenant joined with (the node *Guest's email*, `nexus.guestEmail`); naming a member is refused.

Deviation: the slice asked that each gesture undo by request; the Access tab's gestures are record commands, which are not ops of the operation log, so each has its own way back (*Remove* and invite again, *Revoke*, the role select, *Remove* on an audience) rather than *Undo*.

`TestSpaceAccess` covers it (the owner's, a moderator's and a viewer's facts, the ask told to the moderators and cleared by either answer, blocking a guest's address and refusing a member's).

## Changed in forge 68f-2: templates, moderators' channels and documents in channels

What Messaging's Support and Training spaces, *New space*'s audiences and its channels' documents need.

- **Templates**: `nexus.space.create` has two more built-in templates. `support`: *announcements* (posts, only leads post), *questions* (a forum tagged `question`, `bug`, `how-to`, `account`) and *triage* (a private chat for the space's moderators). `training`: *announcements*, *lessons* (posts, only leads post) and *questions* (a forum tagged `lesson`, `exercise`, `setup`).
- **Audiences on create**: `nexus.space.create` takes `audiences` (`[{audience, role}]`, checked as `nexus.space.setAudiences` checks them), so a space is made with who reads it.
- **Moderators' channels**: `nexusChannel.moderators` (a template channel's `moderators: true`) is a channel holding only the space's owners and moderators. `nexus-onSpaceMember` adds a `nexusMember` row and the channel's `member` role when someone becomes a moderator or owner, and removes both when they stop being one or leave.
- **A channel shows its space's document**: `nexus.doc {channel, orSpace: true}` answers a chat or posts channel that has no document of its own with its space's (`kind: space`), so a channel can draw one pinned header either way.
- **Access without a space**: `nexus.access {}` answers `{found: false, role: "", manage: false, roles, members}`, the tenant roles an audience may name, for a *New space* dialog.
- **A global space's document from a member's connection**: a collaboration room remembers its tenant (the tenant `OpenDoc` opened it in), and `POST /collab/docs/open {tenant}` and `collab.join` act there through `liveservice.MemberArgs` (the member frames' rule, `Live.md` › *Changed in forge 68f-2*), so a Global spaces administrator edits tenant 2's documents from their own tenant's session (deferred from 68r-1).

`TestSupportAndTrainingSpaces`, `TestAccessWithoutASpace`, `TestChannelShowsItsSpacesDocument` (`nexus`) and `TestGlobalDocumentJoinedFromAMember` (`collabservice`) cover it.

## Changed in forge 49g-2: a person's conversation with their agent

`nexus.agent.open {agent}` (target `dma-<person>-<agent>`) makes a private channel named after the agent with the person (admin) and the agent as members, for an agent the person made or their personal agent; the `nexus.assign {agent, goal}` tool opens it and posts *@Agent take this: <goal>* there, which the take-on turns into an assignment homed in that thread ([Assignments.md › Built in forge 49g-2](Assignments.md#built-in-forge-49g-2)). Posting in a private channel the same batch makes fails the message's create rule, since the member role comes from the `onMember` trigger a moment later: post after, retrying while it is refused.

## Changed in forge 68g-1 to 68g-3: the guest client

The join page's data is JSON too (`GET /api/v1/guest/join/<token>` gives the space's card; `GET /api/v1/guest/join?code=` finds an invite by its code), drawn by the guest client. A space member may delete their own `nexusSpaceMember` (*Leave space*). `guest.home` reads a tenant again when it shows nothing (a join's roles reach the rules a moment after the membership lists the tenant): up to five times two seconds apart, then at its refresh, for guests and for a member's global tenant alike. `nexus-onGuestMember` gives the Channel guest role in the global tenant to members too, since every Axiom member counts as a member there yet holds no role: a member who joined a global space from the Axiom client's *Spaces* view reads its channels (`TestGlobalSpaces`).

## Changed in forge 68s-2: read-only Volumes in spaces

A space attaches Volumes of its tenant, read only: `nexusSpace.volumes` (Volume ids, a `tags` field) and `volumeTitles` (`{id: title}`), set only by `nexus.space.setVolumes {volumes: [{id, title?}]}` (at most 20, replacing the list). Only the space's owner or a tenant administrator (the tenant's Owner or Administrator, a Nexus administrator; in the global tenant its Global spaces administrators, who count as its Owner) sets them, never a guest and never a moderator by space role, and only with Volumes the setter reads by their own grants: the command reads them with *Readable Volumes* (`kb.readableVolumes`), which lists a tenant's Volumes by `authz.WithoutVouchers`, so another tenant's Volume, or one the setter reads only through a space, is refused.

Whoever holds a role in the space reads its attached Volumes: its owner, a space role granted to them (`spaceMember`, `spaceModerator`, guests included), an audience that holds them, or, for an agent, being a channel agent of one of its channels. A tenant member who only sees a public space reads none of them. `features/nexus/library` vouches `volume.read` (never write) for them through `authz.Vouch` (RBAC.md › *Changed in forge 68s-2*), so the kb tools and the `library` retrieval source let them read it (`kb.volumes` lists only what its caller reads by their own grants, since forge 68s-3); a Volume detached, or a reader who leaves, is refused at the next request. Two live queries marked for guests show them, reading the saved file and never the room, polled every 5 s:

- `nexus.space.library {space, volume?, path?}`: `{space, volumes: [{id, title, name}], volume, path, folders: [{name, path}], files: [{name, path, type}], refused}`, a folder's markdown and document files;
- `nexus.space.file {space, volume, path}`: `{name, type, text, outline: [{level, title, line}], modifiedAt, refused}`, a document's derived Markdown (`volumeservice.TextOf`), at most 2 MB.

A channel agent searches the Volumes its channel's space attaches beside its own (`nexus-agentRun` adds them to its facts' `volumes`). Tested by `TestSpaceLibrary`.

## Changed in forge 68s-3: the Library page

- `nexus.space.search {space, query, count?}` (for guests): `{space, query, hits: [{volume, path, title, heading, text, startLine, endLine}], refused}`, passages of the space's attached Volumes only. It checks the caller's role in the space as the library queries do, then retrieves as the tenant's Nexus service (`ServicePrincipalFor`) narrowed to those Volumes (`VolumeIDs`), since a guest holds no retrieval of their own; hits outside them are dropped, and paths are in the Volume. It answers once per query.
- `nexus.space.library` gives `attach` when the caller may attach Volumes (`library.MayAttach`: the space's owner, the tenant's Owner or an Administrator), so a page shows its attach controls only to them.
- `nexus.channels`' spaces and `guest.home`'s carry `library` when the space attaches a Volume, so clients offer its Library.

Forge's Messaging app draws them as the space's Library page (`/space/:id/library`, guests too). Tested by `TestSpaceLibrary`.

## Changed in forge 68j-1: communities

A **community** groups spaces of one tenant (or of the global tenant, for every Axiom member) under one name, drawn as one block; its spaces are its cohorts, such as each beta or batch run as its own space (Tony's decision, 2026-12-13: as proposed). It carries no access of its own: who reads a space is still the space's roles and audiences.

- `nexusCommunity` (`name`, `icon` an emoji, `description`, `spaces` in drawing order, at most 50, `owner`, `createdAt`), changed only by `nexus.community.create|update|setSpaces|move`. A tenant administrator makes communities and sets any space; the community's owner edits it and adds only spaces they own. `nexusSpace.community` marks the space's community (one at most, index `by_community`), set in the same commit as `setSpaces`, and cleared when a space leaves.
- `nexus.community.move {user, from, to, role?}` moves a person between two of the community's spaces in one commit (their membership of `from` goes, one of `to` is made or changed, `via: community`); only someone moderating both moves people, only `to`'s owner makes moderators, and nobody moves a space's owner. What they wrote stays where they wrote it.
- `nexus.invite.create` takes `spaces: [{space, role}]`, other spaces of the same community the joiner is placed in; the inviter must moderate each, and a guest's role there is viewer or writer. `nexus.invite.join` makes those memberships beside the invite's own.
- Members read a community; a space's members and moderators read the communities of their spaces (row rule over `spaces`), so guests see theirs.
- `nexus.channels` gives `communities: [{id, name, icon, description, spaces}]` (only the caller's spaces) and each space's `community`; `guest.home`'s tenants carry `communities` and spaces `community`, so clients draw a community's spaces as one block.

Forge's Messaging app draws them (the Communities and Community pages, community blocks in the sidebar, *Also place them in* on invites). Tested by `TestCommunities`.

## Changed in forge 68j-2: badges

A **badge** marks people, such as beta testers or staff, beside their names in a space or in every space of a community. Badges never give access (Tony's decision, 2026-12-13: as proposed).

- `nexusBadge` (`name` 1 to 30 characters, `icon` an emoji, `color` one of the theme's `primary`, `secondary`, `success`, `warning`, `info`, `error`, and exactly one of `space` or `community`, `by`, `createdAt`), changed only by `nexus.badge.save` (makes it, or changes its name, icon and color; its scope never changes) and `nexus.badge.delete`. Who manages a badge: a tenant administrator; for a space badge the space's owner or moderators; for a community badge the community's owner or anyone moderating one of its spaces.
- `nexusBadgeHolder` (id `<badge>-<user>`, `badge`, `user`, `space`, `community`, `by`, `createdAt`), written only by `nexus.badge.give|take {user}` and `nexus.invite.join`. A badge is given only to someone in its space, or in one of its community's spaces.
- `nexus.invite.create` takes `badges` (at most 10, the space's or its community's), and `nexus.invite.join` gives them to the joiner (not while the invite waits for approval).
- The live query `nexus.badges {space?, channel?}` (marked for guests) gives the space's and its community's badges with their holder counts, `holders` (user id → badge ids) and `manage` (whether the caller manages the space's badges); it reads as the app, since a holder's row is not every reader's, and is read again every few seconds.
- The `people.name` primitive takes `badges` (`[{name, icon, color}]`), drawn after the name as small chips, at most three then *+N*.

Forge's Messaging app draws them (names in channels, the Access tab's *Badges*, People filtered by a badge, badges on invites). Tested by `TestBadges`.

## Changed in forge 68i-1: a guest's request waits for the team

A guest's message in a space with a channel agent is an outsider's request, like a bridged outsider's (forge 26j-3c): the agent sees the guest's standing in its facts and prompt, searches only what the guest may read, and holds any write it plans on a proposed reply. `nexus.message.approve` now refuses a guest (`guest` from *Current user*), so only a member of the team approves the write a guest asked for; before, a guest writer could approve the proposal their own request held. `TestGuestAsksSpaceAgent` (`features/nexus/guestagent_test.go`) is the acceptance: the held proposal, the guest's approval refused, a member's approval making the write once, and nothing cited from a space the guest is not in.

## Changed in forge 68k-1: direct messages in spaces

People who share a space may write to each other directly, guests included (question 15, Tony 2026-12-15: guests may by default, and a moderator turns it off per space).

- **Starting one**: `nexus.dm.start {user, space}` (target `dm-<lower id>-<higher id>`, as `nexus.dm.open`'s) by someone in the space (a membership or an audience) with someone else in it (an active membership, or the space's owner). It writes a `nexusDmAsk` (new, only `dm.start` writes it), and the `onDmAsk` trigger makes the conversation as the app: the `direct` channel with `dmSpace` (new) naming the space, both memberships, and the *Private channel member* role for both; a guest's *Channel guest* follows from `onGuestMember`. So a guest, who may not make channels, starts one, and the conversation stays in the space's tenant. Asking again, or for one that exists, changes nothing. `nexus.dm.open` stays a member's way to write to anyone in the tenant.
- **Who may**: `nexusSpace.dms` (new: `everyone`, the default when empty; `members`, guests start none; `off`), set by `nexus.space.setDMs {dms}` (the space's owner and moderators, or a tenant administrator), and `nexusCommunity.dms` (`members` or `off`, set by `nexus.community.update {dms}`), which narrows every space of the community. `nexus.channels` gives each space's `dms` with its community's narrowing applied, and each direct conversation's `dmSpace`.
- **Blocking**: `nexus.user.block {user}` and `nexus.user.unblock {user}` (target `<by>-<user>`, `nexusUserBlock`, new, read by both people) block someone for the caller in the tenant: neither starts a conversation with the other (`dm.start`, `dm.open`), neither writes in one they share (`message.post`), and the blocker is not notified of the other's mentions (`onMessage`).
- **Reporting**: `nexus.message.report` takes a message in a direct conversation started in a space; its report names the space (`nexusReport.space`, new) and goes to the space's owner and moderators, never to the other person or the reporter. `nexus.report.resolve` lets them remove it or dismiss the report without reading the conversation (the removal, `nexusModAction.space`, new, is readable by the space's moderators), and `onReport` links the notice to the space.

Deviation: the plan named the moderators' *Report* as 26k-3's forum reports, which only forums had; direct messages use the same records, and the Access tab lists a space's open reports of direct messages (Forge's Messaging app).

`TestSpaceDirectMessages` covers it: who may start one by the space's and the community's setting, a guest's conversation made in the space's tenant, blocks stopping messages, new conversations and mentions, and a report resolved by the space's owner.

## Changed in forge 68t-1: quoting a library file

A message, a post, or a forum topic or reply may quote a passage of a file in a space's Library (question 22, Tony 2026-12-12: as proposed).

- **The quote**: `nexus.message.post` takes `docQuote {source, title, text, headingPath?, context?, version?}`, kept as `nexusMessage.docQuote` (new). `source` is `workbench:nexusLibrary/<space>?volume=<id>&path=<file>` (`library.QuoteSourceOf`; `nexus.space.file` now gives each file's `source`), `text` the passage as Markdown, at most 2 000 characters, and `context` the words around it when quoted. The passage is copied into the message, like a paste, so every reader of the message reads it; a message may be a quote alone, with no text of its own.
- **Finding it again**: the live query `nexus.quote {message}` (or `{source, text, headingPath, context}`; marked for guests) reads the file as the caller and finds the passage with `text.Resolve` (exactly, then normalized, then by its words): `{readable, refused, space, volume, path, found, changed, edited, line, passage, headingPath}`. `changed` is *Changed since quoted* (the passage is no longer there), `edited` that it was found with words changed. Only those who may read the file (whoever holds a role in its space, guests included) get `readable`; everyone else still reads the copied passage.
- **The warning**: given `channel`, `nexus.quote` sets `warn` when the channel is not in the source's space, so some of its readers will read the passage but cannot open the file.
- `mui.markdown` takes `highlight {text, line}`, marking that passage (its occurrence nearest the line) and scrolling to it, and maps a `select` event `{text, context}` with what the reader selects, as Markdown.

Deviations: the anchor is the passage with its heading path and nearby words (`text.Resolve`'s inputs), not head and tail anchors; quotes come only from a space's Library for now, not from Docs pages or a space's or channel's document, and a quote link pasted into the composer is not read yet.

`TestQuotes` covers it: the checks, a guest's quote with no text, quotes in forum topics and replies, the warning, a reader outside the space reading the passage without opening the file, and an edited and a rewritten file.

## Changed in forge 68p-1: changelog channels

A posts channel may follow a repository: `nexus.channel.setChangelog {connection, rule, publish}` (the channel's owner, its space's moderators or a tenant administrator; a posts channel only) sets `changelogConnection` (a `git.repo@1` connection, which also needs `git.review@1`), `changelogRule` (`tag`: a post per tag pushed; `merged`: a post per merged pull request) and `changelogPublish` (`hold`, the default, or `now`); an empty connection stops it. Since the channel holds the connection, the app's triggers hear its events:

- `onChangelogMerged` (`git.review@1` `pullRequestChanged` with state `merged`) enqueues `nexus-changelogMerged`, keyed `chlog-pr-<connection>-<number>`: a channel following by tag keeps the pull request as a `nexusChange` (`chg-<channel>-<number>`, app-only, `release` empty), a channel following merges drafts its own post.
- `onChangelogPush` (`git.repo@1` `pushed` for `refs/tags/<name>`) enqueues `nexus-changelogRelease`, keyed `chlog-tag-<connection>-<tag>`: each channel following by tag drafts the release's post from its `nexusChange`s with no release, then marks them with the tag.
- `nexus-changelogDraft` writes the post with **`nexus-changelogWrite`**, the editable writer (an *Ask model* call whose prompt keeps the pull requests' text as data), falling back to a list of the pull requests when the model fails, and posts it as the app with the id `chlog-<channel>-<release>` (characters outside `[A-Za-z0-9_-]` as `_`), so a redelivered event or a retried job posts once: `authorName` *Changelog*, `subject` (*Release <tag>*, or the pull request's title), Markdown `text`, `release`, `parent: ""`, and `proposed` unless the channel publishes at once.
- A draft is published or discarded only by **`nexus.changelog.publish {publish}`** (the same leads as above), which records a `nexusApproval` that the existing `onApproval` trigger applies; `nexus.message.approve` refuses a message with a `release`, and users may not create one.

The Git test server's `tag` control operation raises tag pushes (`GitConnector.md`). Tested by `TestChangelog` (`changelog_test.go`) against the Git test server. Not built: a label filter on merged pull requests (`git.review@1` has no labels), only pull requests into the default branch, and keeping drafts from readers (a draft shows to the channel's readers as a draft).


## Changed in forge 68u-1: consent topics on the join page

An invite may name the Go to market app's consent topics it asks about: `nexus.invite.create {topics}` (at most 10 `gtmTopic` ids) keeps them on `nexusInvite.topics`. The join page (`nexus/public`) reads them through `Deps.Topics` (`gtmjoin.Topics`, retired topics left out) and shows a checkbox each, unticked, in the code step (`Card.Topics`). The join request takes `visitor` and `page` (the `axv` and `axp` the tracking snippet put on the link; a visitor must match `[A-Za-z0-9_-]{16,64}`, a page is kept only as an `http(s)` address without query or fragment) and `consents` (only topics the invite asks about count). After a join or a request to join that came with a visitor or a ticked topic, the page calls `Deps.Joined` (`gtmjoin.Record`, `GTM.md` › *Changed in forge 68u-1*); a failure there never fails the join.

## Changed in forge 66g-1: client spaces, moderators' channels, quiet invites

- **`client` template**: `general` (chat), `approvals` and `reports` (posts with `announcements`), `team` (a moderators' channel) and a document saying where things are; the clients app makes client spaces from it (`Clients.md` › *Changed in forge 66g-1*).
- **`channel.create {moderators: true}`** makes a moderators' channel in a space (private, `moderators` set, as 68f-2's template channels are); `onSpaceChannel` makes the space's owner and moderators members with the member role on it, and nobody else. Later moderators join it through `onSpaceMember` as before.
- **Quiet invites**: `invite.create {quiet: true}` on a personal invite makes it with status `ready`, which `onInvite` does not mail; its inviter mails the link from their own mailbox. *Join link address* (`nexus.joinUrl`, any graph) gives `https://<first guest host>/join/<token>`, or a problem when no guest host is set.

## Changed in forge 66g-2: record cards

- A person's `nexus.message.post` may now carry a **record card** `{entity, id, view}` (ids of letters, digits, `-` and `_`; `view` names the query that draws it); any other card from a person is still dropped, and `nexusMessage`'s create rule allows a person's card only with those keys. A record card holds no data of its own, so it shows nothing a reader could not read.
- **`nexus.card {message}`** (guests may hold it) gives a message's card and whether the reader may read its record, as their own grants and row rules allow: `{found, shared, entity, id, view, title, record}`; `shared: false` is drawn as *Not shared with you*. The view's own query (the approvals app's `approvals.card`, forge 66g-2) gives the rest.

## Changed in forge 88e: groups as audiences

A space's audience may name a tenant's group or one of its roles (`role:<group id>`, `role:<group role id>`; `RBAC.md` › *Built in forge 88e*), so Finance's space is *Finance group: Manager* as moderator and *Finance group* as writer; the space commands are unchanged. `nexus.access`' `roles` lists them after the tenant roles, each with `group: true`. When who is in a group or what it gives changes, the groups' wiring runs `onAudienceSweep` at once (`jobs.Runner.Fire`, in about two seconds), so who leaves the group leaves the space without waiting for the hour. The live query `nexus.groupSpaces {tenant, who}` (`nexus/groupspaces`, `tenant.manageGroups`) lists the spaces that name some groups or group roles, for a group's *Access* tab; an administrator need not be in the space. `TestGroupAudiences` covers it.

## Changed in forge 170j-2: lessons channels

A channel's `style` may be **`lessons`** (`channel.create`): sections of ordered lessons, each lesson a post (Tony, 2026-12-19: a lesson's text lives in its post, not a Docs page), with the post's reply thread as its discussion.

- **Sections** are `nexusLessonSection` records (`channel`, `space`, `private`, `title`, `rank` scoped to the channel), changed only by `nexus.lessonSection.add {channel, title}` (at the end), `update {title}`, `move {after?, before?}` (`record.move`) and `remove` (only when it holds no lessons). Readers of the channel read them (row rules as for messages); the type's own rules let only the space's moderators and Nexus administrators write them.
- **Lessons** are top-level `nexusMessage`s with `lessonSection`, `lessonRank` (a rank scoped to the section), `lessonKind` (`text`, or `guided` for 170k), `lessonMinutes`, `lessonSpace` (the channel's space) and `draft`. `nexus.lesson.add {channel, section, title, body?, text?, kind?, minutes?}` makes one as a draft at the end of its section; `nexus.lesson.update` changes its title, article, kind or minutes, keeping the lesson as it was as a `nexusPostVersion` (`<id>-v<n>`) when its title or article changes; `nexus.lesson.move {section?, after?, before?}` moves it (`record.move` on `lessonRank`, setting `lessonSection` in the same event; a section alone puts it at the end); `nexus.lesson.publish {publish}` publishes it or takes it back to a draft. The channel's owner, its space's moderators and tenant administrators do all of it (the lesson's author may also update it); `nexusMessage`'s update rule lets a space's moderators change its lessons, whoever wrote them. `nexus.lesson.remove` takes it off the list (`deleted`), its thread kept.
- **Drafts** are read only by their author and their space's moderators: every Nexus role's `nexusMessage` row rule ands `!(record.draft ?? false) || author || principal.hasRole('spaceModerator', record.lessonSpace)`.
- `nexus.message.post` refuses a top-level message in a lessons channel; replies (a lesson's thread) are posts' replies, so `replies` and `onPostReply` work as for posts.
- **Done marks**: `nexus.lesson.done {done}` makes or removes the caller's own `nexusLessonDone` (`<lesson>-<user>`, read only by its owner, guests too), on a published lesson only. The `onLessonDone` trigger keeps the lesson's `doneCount` as the app; nobody reads who.
- **`nexus.lessons {channel}`** (guests too) is the channel kept current: `{found, lead, name, sections: [{id, title, lessons: [{id, title, kind, minutes, draft, done, replies, author, doneCount}], done, total}], done, total, next}`, drafts only for leads, `doneCount` only for leads (question 1), `next` the first published lesson the caller has not marked done.

Tested by `TestLessons` (`lessons_test.go`): leads and readers, drafts, a guest, done marks and counts, moves within and between sections, a moderator editing another's lesson. The Nexus app's version event passed NATS's 1 MiB default with these graphs, so every NATS server now takes 8 MiB messages (`natsd.MaxPayload`, `Live.md` › *Changed in forge 170j-2*). Not built: the clients (170j-3), guided lessons (170k-7).

## Changed in forge 170j-3

Guests' `channelGuest` role holds `entity:nexusMember.update`, so a guest's `nexus.channel.markRead` succeeds and a channel they read stops counting as unread in the guest client (the member type's own update rule still lets a person change only their own membership, and guests reach no `record.*` command). The lessons page itself is forge's (Messaging's `msgLessons`). Tested in `TestLessons`.

## Changed in forge 170j-5: the academy template

`nexus.space.create` has a built-in `academy` template: a `lessons` channel of the Lessons style, a `questions` forum (tags lesson, how-to, setup, idea) and a `webinars` announcements channel, with a welcome document of its own that points to the first lesson, the questions and the Library. A template's channels may now be of the `lessons` style too (the check allows chat, posts, forum or lessons), a tenant's own templates included. Forge seeds its *Learn Axiom* global space from it. In the browser, `AppHost` puts a tab of another tenant's page (an `AppEditorObject` with `tenant`, such as a global space's channel) under `LiveTenant`, so a renderer's own queries and commands there (`guide.lesson`, for a guided lesson in a global space) name that tenant rather than the member's own. Tested by `TestAcademySpace` (`templates_test.go`).

## Changed in forge 170j-7: writing a lesson's article

A lesson's article is written in a rich-text room and published when its leads say so, so readers never see half an edit. **Where**: `backend/features/nexus/spacedocs/lessons.go`, the `nexusLessonDraft` entity type, the graphs `cmd-nexus-lessonDraft-save`, `cmd-nexus-lesson-publishChanges`, `qry-nexus-lessonEdit`, and changes to `cmd-nexus-lesson-publish` and `qry-nexus-lessons`.

- **The room**: the `nexusDoc` collab kind takes `{lesson}` (beside `{space}` and `{channel}`). Only the lesson's leads may join it (its author, the channel's owner, a space moderator, a tenant Owner or Nexus administrator who is not a guest; `spacedocs.MayEditLesson`); anyone else, guests included, is refused with 403 `lesson_readers`. The room seeds from the working copy if there is one, else from the published article (`body`, or `text` read as Markdown).
- **The working copy** is one `nexusLessonDraft` per lesson (`body` rich text, `text` its Markdown, `changed`, `by`, `at`), written only by the app's internal `nexus.lessonDraft.save`, which the room's saves send. `changed` compares the saved Markdown with the published article's, so a working copy edited back to the published text has no changes. Its read rule keeps it to the lesson's leads; readers' queries never see it.
- **`nexus.lesson.publishChanges {lesson}`** (a lead) copies the working copy into the lesson's `body` and `text`, keeping a version (`nexusPostVersion`) as an edit does, unless the lesson is still a draft; refused with *there are no unpublished changes*. `nexus.lesson.publish` on a draft lesson takes the working copy too.
- **Discarding** puts the published article back into the room with the new *Restore document* node (`collab.restore`, below), so everyone in the room sees it at once, and the next save clears `changed`.
- **`nexus.lessonEdit {lesson}`** (guests too) gives `{found, lead, draft, changes, by, at}`; a reader gets `{found: true, lead: false}`. `nexus.lessons` gives each lesson `changes` for leads.

`collabservice.RestoreDoc` now restores a document of any kind (not only Volume document files): with no room open it saves through the kind's `Save`, else it goes through the room's writer as before; a kind's refusal is 409 `save_refused`. The *Restore document* node (`collab.restore`, `features/kb/nodes`; action, handler and function graphs) calls it as the run's principal with a document (`doc`) or Markdown (`markdown`). Static rich text (`doc.richText` read-only) now opens its links: `workbench:` links through the subject openers, web and mail links in a new tab.

Tested by `TestLessonArticles` (`lessonarticles_test.go`: two leads, a reader and a guest refused the room and the working copy, formatting kept through publishing, one version per publish, discarding, a title-only update keeping the article, a draft lesson published with its working copy), collabservice's `TestRestoreOtherDoc` and kb nodes' `TestRestoreDocument`.

## Changed in forge 099-021

- `channel.addAgent {agent}` adds **any agent**, not only a `nexusAgent`: a workflow's (`wfWorkflow`) or any record with a `principal` field. Whoever may run the agent adds it (*May use agent*: its creator, or whoever holds `agent.use` on its record), and the membership's `name` is the agent's (its record's title). `onMember` checks the same of whoever made the membership (*May use agent* with `user`, which only an app or the service may pass) before it grants *Channel agent*. *May use agent* (`authz.mayUseAgent`) gained the `user` input and the `name` output.

## Changed in forge 66c-4: record cards in bridged channels

A record card (66g-2) in a bridged channel goes out as what its app wrote for people who cannot open it.
- **`nexusCardOut`** (id the message's) holds the `text` and up to a few `actions` (`{id, label, style}`) sent outside in place of the message's own text. Only an app or a service writes one, before it posts the card; without one the card goes out as its message's text, as before. `nexus-bridgePush` sends it; the message here keeps its own text.
- **`nexusCardPress`**: a press outside whose action id is `card:<app>:…` becomes one record per event (`connection`, `thread`, `action`, the linked person as `user`, `name`, `status` `pending`). The app that owns the prefix handles it from its own trigger, acts as itself for `user` after checking what they may do, and sets `status: done` with a `reply`, which the bot posts in the card's thread once.
- An account nobody linked decides nothing: the bot says once per card and person how to link it (*link me*, 26j-3a).

An app that wants buttons outside declares Nexus in `requires.optionalApps`, lists the two types in `entities`, and gives its triggers `needs: ["nexus"]`; the approvals app is the model (`Approvals.md`). Tested by `TestCardsOutside`.

## Changed in forge 68x: permissions of a space

What a person may do in a space was a comparison of four ranks in some 35 command graphs. It is now a permission each, held through roles, so a tenant makes its own roles and a space's owner adjusts them. **Where**: `features/nexus/spaceaccess` (the `space` resource type, the roles, who holds them), `authz` (`RBAC.md` › *Changed in forge 68x*), every space command, `nexus.access` and `nexus.channels`.

| Role | Holds, with what the roles before it hold |
|---|---|
| Space viewer (130) | `react`, `reply` (in threads), `directMessage`, `openFiles` |
| Space writer (131) | `post` (messages, posts, topics), `attach` |
| Space moderator (132) | `pin` (since forge 68w-3; every role held it before), `announce` (where only moderators post), `moderatorChannels`, `invite`, `approve`, `manageMembers`, `block`, `makeChannels`, `editDocument`, `manageBoards`, `manageTopics`, `removePosts`, `readDrafts` (since forge 68z-3), `resolveReports`, `manageFeedback`, `manageLessons`, `manageChangelog`, `manageBadges`, `manageDirectMessages` |
| Space owner (133) | `manageRoles`, `manageAudiences`, `manageLibrary`; never a guest's, whatever their role (in the global tenant, never who is a member of no tenant: forge 099-094) |

- **A command asks `can.<permission>`** from the pure *Space permissions* node (`nexus.spacePermissions`), given the space and membership it read itself, so it decides on what it read. A row rule asks `principal.may('space.invite', record.space)`, Go `authz.Check` at `tenant:<t>/app:nexus/space:<id>`. A new thing to do in a space is a new row in `spaceaccess.permissions`, never a comparison of roles. A channel's owner and admins and a tenant administrator keep the ways in they had.
- **Roles a tenant makes**: a custom role holding a `space.*` permission may be given in a space as `role:<id>`, wherever `viewer`, `writer` or `moderator` may: `space.addMember|setRole|setAudiences`, `invite.create`. A person gives or takes only a role whose every permission they hold there, and one that *manages* (a moderator's or owner's permission) only with `manageRoles`.
- **Changes in one space**: `nexus.space.setPermissions {role, permissions: {post: false}, reset?}` (`manageRoles`) keeps what a role gains or loses there in `nexusSpace.rolePermissions`, for permissions the caller holds; the owner's role never changes. The `onSpacePermissions` trigger then gives or takes *Space moderator* and the moderators' channels for the members it touches.
- **`nexus.access {space}`** gives the caller's `can`, `roleName`, the `spaceRoles` that may be given and, for the Roles table, every permission with who holds it; **`nexus.channels`** gives `can` per space. A client shows what `can` says, never what a role is called.
- **What changed for people**: a *Super Administrator* and, in the global tenant, a *Global spaces administrator* hold every space permission. Someone who moderates through an audience now counts as a moderator for badges, communities and an invite's extra spaces too. Moving a person between cohorts also takes the right to take away their old role. Everyone else may do what they could before (`TestSpacePermissionMatrix`, each command by each role through a membership and an audience).

## Changed in forge 68w-3: pinning, and guests who moderate

- **`nexus.message.pin` asks `space.pin`**, which moderators and owners hold; a space's owner may give it to writers again in the Roles table. A channel's owner and its admins pin there too, and in a channel of no space and a direct conversation anyone in it does. An agent still pins its own message.
- **Guests who moderate a space can**: the `channelGuest` role gained the records the moderating commands write (`nexusPin`, `nexusBoard`, `nexusTopicMark`, `nexusModAction`, and updating a `nexusReport` that names them among its `mods`). Before, a guest moderator's pin, board, topic mark, removal and resolved report were all refused. Guests still send only the app's commands, which ask the space's permissions; `record.*` is closed to them (`TestGuestModerates`). A space's documents stay a member's to edit.
- **`records.get` with an empty `id`** reads as null rather than failing, so a page may bind the id to a selection that starts empty (`Records.md`).

## Changed in forge 68v-1: files in messages

People attach files to messages and open the ones others attached, guests too, and members in global spaces. **Where**: `features/nexus/files`, `features/wiring/nexusfiles.go`, `records/files/kind`, `records/data` `GuardFiles`.

- **Routes**, naming the tenant whose space it is: `POST /api/v1/guest/files/<tenant>/upload` (multipart `channel`, `file`) and `GET /api/v1/guest/files/<tenant>/<message>/<file>` for a guest's session, `/api/v1/nexus/files/…` for a member's (`own` for their own tenant; the global tenant for a global space). The bytes go straight into the tenant's object store `FILES_<tenant>` and never travel in a message.
- **Who**: attaching takes `space.attach` and being in the channel, opening `space.openFiles` and reading the message. In a channel of no space and a direct conversation, being in it decides. Whoever may not read gets 404 *no such file*, and a deleted message's files are gone for everyone at once.
- **What**: PNG, JPEG, GIF, WebP, MP4, WebM, MOV, PDF, text, CSV, Word, Excel and PowerPoint, by the file's **first bytes** (`kind.Of`, which forms' uploads use too); no archives, HTML or SVG. At most 25 MB each and 10 a message.
- **What guests may store**, settings of the Nexus app: `guestFilesPerHour` (30), `guestFilesMB` (250, each guest), `guestsFilesGB` (5, all guests); 0 an hour turns guests' uploads off. Counted by compare-and-set in KV `nexus_files_<tenant>` (`f.<file>`, `g.<user>`, `guests`, `sweep`), so every process shares them. Members are not counted.
- **The guard** (`files.Guard`) holds every way a message is written to the same rules: a file uploaded for a channel goes only on its uploader's message there, by someone who may still attach, and on no other record.
- **Removing the bytes**: a sweep every 15 minutes in every process, claimed once an hour per tenant, deletes a file no message took after a day, and a deleted or removed message's after seven. A guest's allowance comes back then.
- **Not covered**: a file a member uploads through the records' own route may still be attached, without the kind check or the sweep. iPhone HEIC pictures are refused (iPhones send JPEG when a web page asks for pictures). A message is still edited by its text only.

A backup must hold the `FILES_` object stores. Tested by `TestGuestFiles` (two processes), `TestGlobalSpaces` and `kind`'s tests.

## Changed in forge 68n-1: a post becomes a task

People who may (`space.manageFeedback`, moderators and owners) make a Tasks task from a message, post or topic, or link it to a task there is. Readers of the post see how the work stands, and its author is told once when it is done. **Where**: `features/nexus/feedback`, `features/wiring/nexusfeedback.go`, five commands and three entity types of the Nexus app, the Tasks app (`Tasks.md` › *Changed in forge 68n-1*), the browser's `src/feedback` (`ServerUI.md`).

- **Why a Go service**: a global space's posts are in the global tenant and its moderators' tasks in their own. An app acts in one tenant, so the member-only live calls cross between them, each side with its own check: the caller holds the permission in the post's space, and the task is made and changed **as the caller** in their own tenant, by what Tasks allows them. The task's tenant is always the caller's session's, never an argument. A space of one's own tenant goes the same way.

| Live call (`{tenant?, message, …}`) | Does |
|---|---|
| `nexus.feedback.look {words?}` | What the post became, the space's feedback board, the projects the caller may add to, and tasks like it (or like `words`) |
| `nexus.feedback.makeTask {project?, title?, kind?, priority?}` | Makes the task and links it. Its id comes from the post's, so a call that stopped halfway finishes the same task |
| `nexus.feedback.linkTask {item}`, `unlink {item}` | A task the caller may change; one in another tenant is unlinked only from there |
| `nexus.feedback.board {project?}` | Makes the space's feedback board, a Tasks project with `purpose: feedback` and the caller its admin, or takes one of their projects |

- **Records**, written only by the app (`nexus.feedback.link`, `unlink`, `setStatus`, `setBoard`, `keepItem`), read only by those with the permission: `nexusFeedback` (a post's link to one piece of work: `itemTenant`, `itemEntity`, `item`, `title`, `ref`, `kind`, `status`, `rev`), `nexusFeedbackBoard` (a space's project in one tenant) and `nexusFeedbackItem` (every task on that board, those added by hand too, so duplicates can be looked for without reading Tasks).
- **What everyone sees** is `nexusMessage.feedback` `{status, at}`: `open`, `doing`, `done` or `closed`, the least finished of all the post became. Never the task's title, project or tenant.
- **Kept in step** by the follower `nexus_feedback` of each tenant's `taskItem` events, shared by every process, waiting while work is held after a restore. The status is the task's status's category; an archived, dismissed or deleted task is `closed`. Each reading carries the task's version, so an older one arriving late changes nothing.
- **Telling the author**: the trigger `onFeedbackDone` notifies once, *Done: <subject>*, keyed `nexus:<message>:feedback:done` in the space's scope. A task opened again and finished again tells nobody twice; `closed` tells nobody; an author from a bridge has no account.
- **Guests** see the status and are offered nothing, moderators among them too: they have no tenant of their own to put work in.
- **Another kind of work** is another `itemEntity` on the same `nexusFeedback`, with its own follower, never a second field on the message, as a support ticket is (*Changed in forge 60d-2*).
- **Not covered**: renaming a status's category or a project's key reaches the posts only when the task next changes.

Tested by `TestFeedbackTask`, `TestFeedbackAccess`, `TestFeedbackStatus` (two processes), `TestFeedbackRetry` and `TestFeedbackBoard`.

## Changed in forge 68n-2: a post in the CRM

The same people log a message, post or topic as a note on its author's contact in their own tenant's CRM, when their role there may add contacts and activities. **Where**: `features/nexus/feedback/crm.go`, `src/feedback/CrmPanel.tsx`.

| Live call (`{tenant?, message, …}`) | Does |
|---|---|
| `nexus.feedback.crmLook` | The author's name and email, the contacts with that email whatever its case, each with its company and open deals and whether the caller may log on it, the post's first 500 characters, and the note when there is one. `crm: false` when the caller's tenant has no CRM |
| `nexus.feedback.addToCrm {contact?, deal?, note?, name?}` | Logs the note as the caller, on the contact given or the one with the author's email, and makes that contact when there is none |

- **The email is read only past both checks**: `space.manageFeedback` in the post's space, then `record.read` and `record.create` on contacts and `record.create` on activities in the caller's own tenant. It is the email of the author's account (`identity.UserEmail`), or of the person an outside author's account is linked to; an author with neither is `no_email`.
- **The note** is a `crmActivity` of type *note*, done, at the post's time: the post's subject, its first words as plain text in a quote, the caller's words, and the post's link as `source`. Its id is `fb<post's tenant>-<message>`, so one post is one note however often it is pressed; a deleted note may be made again.
- **An unknown author** becomes a contact only with the note, only on a press, owned by the caller, with the source *Feedback in <space>* and **no consent to marketing**. Its id is made from the author's account, so two presses at once make one contact.
- **Whose contact**: a colleague's contact the caller may not change is shown as theirs and refused, and no second contact is made beside it. Several with one address: the caller chooses (`several_contacts`).
- **The space learns nothing**: no `nexusFeedback` is written and the message is not changed, since a record in the space's tenant would tell its other moderators whose CRM the author is in. *In CRM* is read from the note itself, in the reader's own tenant.
- **Guests** are refused, moderators among them too.

Tested by `TestFeedbackCRM` and `TestFeedbackCRMAccess`.

## Changed in forge 68n-3: a triage agent

A space's **triage agent** reads each new forum topic once and proposes a task for it, saying which earlier reports it repeats. It makes nothing: a person accepts, in the panel of 68n-1 filled in, or dismisses. **Where**: `features/nexus/feedback/triage.go`, `src/feedback/TriagePart.tsx`, the graphs `nexus-onFeedbackTopic`, `nexus-triageRun` and `nexus-feedbackTriage`.

| Live call (`{tenant?, message, …}`) | Does |
|---|---|
| `nexus.feedback.look` | Also gives `triage` (`{on, tags, instructions, mayChange}`) and `proposal` |
| `nexus.feedback.check` | Has the agent read the message again, one older than the agent too, and waits for its answer, a minute at most (`still_checking`) |
| `nexus.feedback.dismiss` | Dismisses the proposal |
| `nexus.feedback.setTriage {on, tags?, instructions?}` | Turns the agent on or off and sets what it reads and should know. Needs `space.manageRoles`, which the space's owner holds |
| `nexus.feedback.makeTask {…, summary?, also?}` | `summary` becomes the task's description, `also` links up to three other posts to the same task |

- **The agent** is one `nexusAgent` per space with `triageSpace`, made the first time it is turned on. It is in no channel, holds no role, answers no mention and is offered no tools. Only the app writes one: an agent with `triageSpace` cannot be made, changed or deleted by a person's own command.
- **What starts it**: a forum topic made with one of its tags (*bug* and *idea* unless set; `bugs` and `ideas` count too), or given one later, in a channel everyone of the space is in. Topics agents write, and those that are a task already, are left alone. The job is keyed by the topic, so a topic is read once whatever is delivered twice.
- **What it is given**: the post; the titles, kinds and statuses of the space's own feedback board (`nexusFeedbackItem`, up to 400, done tasks too); up to 20 earlier posts that look like it, from channels everyone of the space is in, or its own channel. Nothing of anybody's Tasks or CRM: a stranger's post is part of its prompt, and it can give away only what it was given.
- **What it may say**: `nexus-feedbackTriage`, an editable prompt, gives a title, a kind, a priority, a summary, and at most three duplicates by a ref (`T1`, `P2`). The graph around it drops refs it was not given, and looks the rest up itself, so names and statuses are never the model's. A post that became a task is named by that task.
- **`nexusTriage`** (id the message's) keeps it: `checking`, `proposed`, `accepted` or `dismissed`. It is read only by those whose role in the space holds `space.manageFeedback`, by its row rule. Making or linking a task from the post accepts it.
- **In the panel** a duplicate that is an open task of the reader's own is linked by one press, a done one is said to be done, one in another member's Tasks is only named, and a topic that is the same and has no task is linked to the new task too, unless unticked.
- **A model that fails** is tried again by the job; without a model key the job ends dead in *Jobs* and the topic has no proposal. Each reading is one model call, counted in Usage as `nexus-triage`.

Tested by `TestFeedbackTriage` and `TestFeedbackTriageAccess`; the prompt by forge's `TestFeedbackTriagePrompt`.

## Changed in forge 77b-3: an article changed by command

`nexus.lesson.update {body}` changes a published lesson's article at once, the earlier one kept in its history, and is refused while someone has unpublished changes of it (`nexusLessonDraft`). A lesson whose article room had been opened before kept an older working copy, though, and the next person to open it saw the old article and could publish it over the new one. The room now loads the published article when the working copy holds nothing of its own (`behind` in `spacedocs/lessons.go`). Test: in `TestLessonArticles`.

## Changed in forge 68x-3: several owners

A space may have several owners, never fewer than one. **Where**: `spaceaccess/owners.go` (the *Space owners* node, `nexus.spaceOwners`), `cmd-nexus-space-setRole`, `-leave`, `-removeMember`, the `nexusSpace` and `nexusSpaceMember` rules.

- **An owner is a membership whose role is `owner`.** Permissions, row rules and the Role Editor follow from it, since `spaceaccess.Find` gives that role to such a membership. `nexusSpace.owner` stays as the *first owner*, for the places that name one person: it is always one of the owners, and the commit that ends the first owner's role names another there.
- **`nexus.space.setRole {user, role: "owner"}`** makes an owner of someone already in the space, never of a guest, an agent or somebody waiting to be let in. Owners may, whoever holds every permission may (a Super Administrator, in the global tenant a Global spaces administrator), and a tenant administrator may (`spaceaccess.Rescues`) in a space open to the tenant, and in a private one only once none of its owners is a member of the tenant any more; otherwise an administrator could let themselves into any private space. The same people lower an owner, and an owner may lower themselves.
- **The last owner stays**: lowering, removing or leaving is refused with *a space keeps at least one owner; make someone else an owner first*. `nexus.space.leave` and `removeMember` let an owner go while another remains; an administrator who is no owner takes the role away first, with `setRole`.
- **Races**: owners are counted over several records, so every command that makes or ends one also writes the space with the sequence it read (`nexusSpace.ownerChanges` counts them). Of two owners lowering each other at once, the second is decided again and refused.
- **Never by an invite, an audience or `addMember`**, which keep refusing the role. Moving someone between a community's spaces never moves an owner.
- **`nexusSpaceMember.owner`** was a copy of the space's one owner that the update rule trusted. The rule asks `principal.may('space.manageMembers', record.space)` instead, so a former owner holds nothing by it.
- **`space.manageChannels`** (new, the Owner role's, and like `manageRoles` never a guest's) archives a channel and changes its style, beside the channel's own owner: before, not even the space's owner archived a channel a moderator had made. The Library and a community's `setSpaces` ask the permission or any owner's membership too.
- **`nexus.access`** gives `owners` and whether the caller may make them.

No data changes: every space's owner already had a membership with the role. A community and a channel outside a space still have one owner.

Tested by `TestSpaceOwners` and its neighbours in `owners_test.go`, and by a second owner in `TestSpacePermissionMatrix`.

## Changed in forge 26m: every space of a person

**`nexus.mine`** (`features/nexus/mine`) is one live query over the caller's own tenant and the global one, for members; guests have `guest.home`, and the code that follows a tenant's queries is shared with it (`identity/guest/home/follow.go`). It gives `{global, tenant, spaces, channels, communities, unread}`:

- **`spaces`** holds each space once, in the first `section` that is true: `own`, `manage` (they may manage it or its people, joined or not), `member`, `waiting` (they asked to join) or `join` (they may). Each has `role`, `roleName`, `can` (its permissions, as `nexus.channels` gives them), `manage`, `join`, `leave` (its only owner may not, nor is a global space left from an app's page), its first channel and its unread count. `tenant` is `2` for a global space and empty for one of the caller's own, which is what a `workbench:` link names.
- **`channels`** are `nexus.channels`' rows with `tenant`, `spaceName`, `spaceIcon`, `unread` and `lastAt`.
- **What it may name**: it reads spaces as the tenant's service and decides with `spaceaccess` who the caller is to each, as every command does. A private space is named only to those in it, waiting for it or able to manage it.
- A join's roles reach the rules a moment after the membership, which reruns nothing, so `nexus.channels` is asked again while it lacks a space the caller is in.

***Join global space*** (`nexus.joinGlobal`, handlers and server actions) joins the person running a page to a global space, as the `nexus.global.join` call does, since an app's commands go to its own tenant. Tested by `TestMine` and `TestGlobalSpaces`.

## Changed in forge 099-069: writing to someone met in a global space

A name card opened in another tenant's page started the conversation with `nexus.dm.open` in the viewer's own tenant, where the other person is nobody: they never saw it on the guest host. The card now passes its page's tenant (`CardContext.tenant`), and an action that cannot reach the person there is not offered. **`nexus.dm.start`** no longer needs a `space`: without one it takes a space both people share whose settings let the caller write, and refuses when there is none. A refused card action says why on the card. Conversations opened the wrong way before stay where they were made.

## Changed in forge 26m-3: private conversations of several people

**Where**: `features/nexus/conversations` (the nodes *Conversation people*, `nexus.conversationPeople`, and *Copy conversation*, `nexus.copyConversation`), `files/copy.go`, `cmd-nexus-group-start`, `cmd-nexus-group-add`, `cmd-nexus-channel-rename`, the trigger graph `nexus-onGroupAsk`, the role `latecomer` and the `nexusMessage`, `nexusPin`, `nexusReaction`, `nexusChannel` and `nexusMember` rules.

- **What it is**: a `nexusChannel` of kind `direct` with `group: true`, id `dm-g-<id>`, private, with no `peer`; `dmSpace` when it was started in a space, `part` the stretch it is in now, and `people`, how many were let in, 0 while it is being made. It is listed with the direct conversations. Its `name` is empty until someone gives it one; `nexus.channels`, `nexus.mine` and `guest.home` label it with the other people's names.
- **`nexus.group.start {people, space?, from?, history?, name?}`** starts one with at least two others. Given `from`, a direct conversation of two the caller is in, it is started with that person and those named, and the conversation of two stays as it was: with `history: "all"` its messages are copied, oldest first, each under its author with the time it was written, its thread and its own copy of its files (reactions are not copied); with `new`, the default, it starts empty.
- **`nexus.group.add {channel, people, history?}`** is anyone's in it. **`nexus.channel.rename {name}`** (its target) renames such a conversation (anyone in it; an empty name goes back to the people's) or a channel (its owner or `space.manageChannels`), never a conversation of two. `nexus.channel.addMember` refuses these conversations.
- **Each writes a `nexusGroupAsk`**, which `onGroupAsk` carries out as the app, one at a time per conversation, in an order that never shows anybody more than was chosen: a copy is finished before anyone is let in, and what is hidden from someone is hidden before their membership is made. Every step has an id of its own and is skipped when done, so a retry finishes what was begun.
- **Who sees what**: a message, a pin and a reaction carry `part`, `<channel>-p<n>`. Adding with `new` raises the conversation's `part` and grants whoever was added the role `latecomer` on every stretch before it; the read rules refuse a stretch to its holder. So search, threads, quotes, links, files and the chat's `nexus.readChannel` refuse them too, with no code of their own. Adding with `all` shows exactly what the one who adds can read: a stretch hidden from them is hidden from those they add. Someone who left and is added again with `new` sees nothing from before, what they once read included.
- **A notice** (`nexusMessage.notice`, no author) says who added whom and what they see, or who renamed it.
- **Refused**: more than 50 people; an agent; anyone who blocked, or is blocked by, a person being added; outside a space, a guest or someone who is not in the tenant. With a guest, or in the global tenant, everyone must be in one space whose own and whose community's `dms` lets the caller write directly.
- **Leaving** is `nexus.channel.leave`. `people` is not lowered by it: it says only that the conversation is ready.
- **As for every private channel**, the tenant's Owner and administrators, and a Nexus administrator, may read one.

Tested by `TestConversationsOfSeveralPeople` and `TestConversationsWithGuests`.

## Changed in forge 26m-4: channels in an order, and what each row offers

**Where**: `cmd-nexus-channel-move`, `qry-nexus-channels`, `nexus/rowmenu`, `nexus/mine` (`send.go`: the node *Send in Messaging*, `nexus.send`), `identity/guest/home`.

- **The order of a space's channels** is `nexusChannel.rank` (a `rank` field, scope `space`), the same for everyone in the space. `nexus.channels` gives the channels with a rank first, by it, then the rest by name; `nexus.mine` and `guest.home` keep that order. So a space nobody has arranged stays alphabetical, and a new channel comes last in one that is.
- **`nexus.channel.move {after?, before?}`** (its target the channel) sets it, for holders of `space.manageChannels` alone, a channel's owner not being enough. It refuses a channel of no space, a direct conversation, an archived channel and a neighbour in another space. The first move in a space gives every unranked channel the mover sees a rank, in the order shown, in the same commit. A private channel the mover is not in is neither moved nor named, and keeps coming last for those who see it. Never set `rank` in any other way.
- **`actions`** on each channel and space row of `nexus.channels`: the ids of what its reader may do with it, worked out from the same permissions the commands check (`TestRowActions` sends each command as every kind of person and compares). **`rowmenu`** turns them into the menu's entries, with one table of labels, icons and order; `nexus.mine` and `guest.home` give them as `menu`. Add an action there and in the query, never in a client.
- **Guests** move, rename and archive nothing: `manageChannels` is a member's permission. In a global space an owner who is a member of some tenant does (forge 099-094).
- ***Send in Messaging*** (`nexus.send`) sends one of the Nexus app's own commands from an app's page as the person running it, in their tenant or, with `tenant: 2`, in the global one, where they are checked as `liveservice.MemberArgs` says they are there. It leaves by *Refused* with the reason.
- **A global space can be left** from any of these menus, since they send as the person is there; `nexus.mine`'s `leave` now says so (superseding *nor is a global space left from an app's page* above).
- `guest.home`'s channels carry `count` (read and unread), `move` and `menu`, and leave archived channels out.

Tested by `TestChannelOrder`, `TestRowActions` and `TestSpacePermissionMatrix`.

## Changed in forge 099-076: guests who manage a space

The `spaceModerator` role holds the records the Access page's commands write (`nexusSpace.update`, `nexusSpaceMember.update`, `nexusInvite.create|update`, `nexusBlock.create`, and badges and their holders), so a guest who moderates a space changes roles, invites, lets people in, blocks, gives badges and sets who may start direct messages, as 68w-3 did for a channel's own actions. Each command still asks the space's permission, these types are written only by their commands, and `record.*` stays closed to guests. Tested by `TestGuestRunsAccessPage`.

## Changed in forge 81n-1: books in messages

An `.epub` is a kind of file a message may hold (`kind.EPUB`, told by its bytes). `chat.attachments` draws it as a card with *Read*, whose pages are at `/api/v1/nexus/read/<message>/<file>` for members and `/api/v1/guest/read/<tenant>/<message>/<file>` for guests ([Reader.md](Reader.md)). Each request asks again who may read the message, as the file itself does, so a removed message or a guest taken out ends the reading at the next page. The file can still be downloaded. Tested by `TestReadBook`.

## Changed in forge 81n-2: a book shared in a channel

Built 2026-12-27 (`features/nexus/files/book.go`; the author's side is in [Manuscript.md](Manuscript.md) › *Built in forge 81n-2*). An author puts a book, or some of its chapters, in a channel, one of a global space too, and whoever reads the channel reads it there.

- **`nexusBook`** is the shared book in the channel's tenant: what its card says, its chapters, and the file it names. That file is a copy of the chapters shared and holds nothing else of the book. Its id is made from the author's tenant and own record (`files.BookID`), so nobody can aim it at another author's. Only the app writes it.
- **`files.ShareBook`** brings a channel in step with what its author wants, as that person in the channel's tenant. The card is posted first, which is what decides whether they may share there, and the copy follows. It may be run again and by several processes at once: each card is posted once.
- **The card** is a record card with the view `nexus.book`, drawn by the primitive `chat.book` from its own record: cover, title, author, *Chapters 1 to 3 of 31*, how far this reader is, and *Read* or *Go on reading*. A prefab that draws record cards names the views it draws, so a new view is added to each of them.
- **Reading** is the EPUB reader ([Reader.md](Reader.md)) at `/api/v1/nexus/read/…` and `/api/v1/guest/read/…`. `files.OpenBook` decides again for every page: the person reads the book's record and one of its cards, and their role in the space lets them open files. Taken back, an address answers 410.
- **The file itself** is given out only when its author switched that on.
- **A passage** a reader selects is posted under the card that gave its chapter, as a `docQuote` whose source is `workbench:nexusBook/…`; *Read it there* opens the book at those words, wherever they are in its text now.
- **`nexusBookOpen`** notes which chapters a person opened. The app alone reads it, and tells the author numbers only.

## Changed in forge 81n-3: a space for authors

Built 2026-12-27. A space may be one for **authors**: members share books there from the writing app, and everybody in it, guests too, reads them for nothing.

- **`nexusSpace`** has `authors`, `writeLink` (an `https` page saying how to begin) and `markAdult` (authors are asked to mark a book for adults). The **`authors` template** sets the first and the last, with the channels *new-chapters* and *books* (posts), *ask-a-reader* and *craft*, and a welcome page. **`nexus.space.setAuthors`** changes them, under the permission `space.manageAuthors`, which the owner and moderators hold.
- **Books come from the writing app only.** In such a space an EPUB attached to a message is refused (`books_from_app`), so nobody publishes around it; what the writing app checks is in [Manuscript.md](Manuscript.md) › *Built in forge 81n-3*. Everything else a guest may do in a space stays.
- **An author's page** is `nexus.author {id}`, the space's id, a dash and the person's: their name, a few words (`nexus.author.setAbout`, plain text, their own only) and the books of theirs the caller may read, from the channels the caller may open. A book taken back, or whose cards are all gone, is not on it.
- **`nexusBook.adult`** says a book is marked as for adults. Its card then shows no cover and asks before it opens; the reader's `/about` says it too.
- ***Take back shared book*** (`nexus.takeBackBook`) takes a book back from its card as its author, and asks nothing of the writing app: an author whose tenant no longer has it can still take back what they shared.
- `nexus.mine` and `guest.home` give each space's `authors` and `writeLink`, for *Start writing* beside its channels.

## Changed in forge 170j-11: pictures in a library's files

A file of a space's library shows the pictures beside it: `mui.markdown`'s `file` `{space, volume, path}` says which file the text is, and its relative pictures are read at `/api/v1/nexus/library/` or, on the guest host, `/api/v1/guest/library/` (`features/nexus/library/pictures.go`), by whoever may read the file.

## Changed in forge 170j-13: links between a library's files

A link in a library file to another file of its Volume opens that file in the Library, from its top or at the heading the link names. `mui.markdown` with a `file` reports it as `open {path}` (the path in the Volume, worked out as the workbench does by `linkedFile`), and the page's handler shows it; where nothing handles `open` such a link does nothing, as before. The file opened is read through the same query as one picked from the list, so a link reaches nothing the reader may not read.

## Changed in forge 68z-3: draft posts, and posts taken back

A post of a posts channel is written as a draft, edited after it is published, and taken back to a draft.

- **A draft is a record of its own**, `nexusPostDraft`, its id the post's (`{channel, space, private, author, owner, subject, body, files, mentions, published, hides, at}`). It is not a message until it is published, so everything that starts when a message is posted (notifications, pushes, unread counts, agents, bridges) starts then, and nothing that reads messages can show a draft by mistake.
- **Who reads one**: its author, the channel's owner, and whoever holds the space permission `space.readDrafts` (its owner and moderators by default; the space's owner changes it as any other). Nobody else, a Nexus administrator of the tenant included. Only the author changes, publishes or discards it.

| Command | What it does |
|---|---|
| `nexus.draft.save {channel, subject?, body?, files?, mentions?}` | Makes or changes the target's draft, where its author may start a post. For a post published already it holds the unpublished changes, and readers keep the published one |
| `nexus.message.post {channel, fromDraft: true}` | Publishes the target's draft, with every check a post passes: makes the post, or puts the changes in it and keeps what it was as a `nexusPostVersion`. One taken back is shown again, on top of the channel. The draft goes in the same commit, and sending it twice changes nothing |
| `nexus.message.unpublish` | Takes a published post back to a draft. Refused for a post already sent to an outside chat, for a lesson (which has `nexus.lesson.publish`) and for anything but a post |
| `nexus.draft.discard` | Throws the draft away. Changes to a published post go and the post stays; a post taken back is deleted with it |
| `nexus.message.edit {subject?, body?, files?}` | Now takes a post's files too, and replaces its unpublished changes |

- **A post taken back** keeps its record with `draft: true`, which the roles' row rules hide from everyone but its author. Its replies and earlier versions are hidden by the app's `onPostDraft` trigger, which reads the post as it is and sets each one's `draft` to match, so it may run twice; there is a moment between the two. Nobody replies to a hidden post.
- **Files** of a draft are named in it and given to the post when it is published; the sweep that deletes the bytes no message holds (`files/sweep.go`) keeps those a draft names.
- Notifications already sent for a post stay, and open nothing while it is a draft.
- **`chat.attach` takes `from`**, the files a form begins with, such as a draft's. It follows them until the person adds or removes one, and a file already uploaded is not uploaded again.

## Changed in forge 099-094: who may own a global space

Everyone who joins a global space is a guest of the global tenant, which has no members, so *never a guest* kept every person but a Global spaces administrator from owning one. What is never a guest's is now never an **outsider's** (`authz.IsOutsider`): in a tenant that is every guest, as before; in the global tenant only a guest who is a member of no tenant. It is asked at each request, so an owner who leaves their last tenant keeps the name of owner and loses what only owners do.

- **`nexus.space.setRole {role: owner}`** takes a member of any tenant in a global space, and refuses an outsider with *a guest is never a space's owner*.
- **The owner's permissions** (`manageChannels`, `manageRoles`, `manageAudiences`, `manageLibrary`) hold there for such a person, by an owner's role or by a role the space gives them to. `nexus.space.setVolumes` and `library.MayAttach` ask the same.
- **`nexus.access`** gives such a manager the tab's facts, which guests were not given, and `outsiders`: those of `guestUsers` who are never made owners.
- **The `channelGuest` role** holds `nexusChannel.update`, so a guest whose space role allows it sends `channel.rename`, `move`, `archive`, `setStyle`, `setDoc` and `setChangelog`, for a channel they are in. Each command asks the space's permission, and `record.*` stays closed to guests. A guest moderator's `channel.setDoc`, meant to work since 68r-1, was refused before.
- **`nexus.channel.create`** is theirs too, in that space: the `spaceModerator` role holds `nexusChannel.create`, ruled by `space.manageChannels` (an owner's, or whoever the space gives it to; never an outsider's), and `nexusMember.create` for the maker's own membership alone. Every other guest still makes none, and nobody who is a guest makes a channel outside a space.

Tested by `TestGlobalSpaces`, `TestIsOutsider` and, for guests of an ordinary tenant, `TestSpaceOwners` and `TestGuestRunsAccessPage`.

## Changed in forge 84c-3

A space's Library shows a PDF's pages and a Word file as they are (`doc.file`), in place of the text that was read, and a quote from either opens the file at the quoted words, marked. The pages, words and pictures come from `/api/v1/guest/library-files/` and `/api/v1/nexus/library-files/` (`library/files.go`), which ask for each request whether the reader is in the space and the space has the Volume. The original file is not given ([VolumeFiles.md](VolumeFiles.md#built-in-forge-84c-3-word-files-and-both-kinds-in-a-spaces-library)).

## Changed in forge 16e-4

An agent answers a mention in the workspace the mentioner's tab showed, and carries out what was approved in the approver's: `nexus-onMention`, `nexus-onHeard` and `nexus-onApproval` set `inWorkspace` ([Workspaces.md](Workspaces.md#changed-in-forge-16e-4)). Tested by `TestAMentionKeepsItsWorkspace`.
## Changed in forge 099-125: *Messages* in My day

`nexus.myDay` is the application's section of *My day* ([Apps.md](Apps.md#changed-in-forge-099-125-which-applications-are-in-my-day)): direct and group conversations with messages the person has not read, replies agents propose in their channels, open reports they moderate. `nexusMessage` has the index `by_proposed`, so that proposals are found without reading every message.

## Changed in forge 60d-2: a message becomes a ticket

People who may open tickets in their own tenant's Support make one from a message, reply, post or topic, and answer it on the ticket or in the conversation. **Where**: `features/nexus/feedback/tickets.go`, the followers in `follow.go`, `src/feedback/TicketPanel.tsx`.

| Live call (`{tenant?, message, …}`) | Does |
|---|---|
| `nexus.feedback.ticketLook` | Whether the caller may open tickets, who asked, the message's first words, the teams, and the ticket when there is one |
| `nexus.feedback.makeTicket {subject?, team?, priority?, mine?}` | Opens the ticket **as the caller** with `support.ticket.open` (channel `chat`, `source.kind` `nexus`) and links it |
| `nexus.feedback.unlink {item}` | Takes the ticket off the message: it stays in Support, and its replies no longer reach the conversation. *Make a ticket* links it again |

- **Which messages**: any the caller reads in a space where they hold `space.manageFeedback`, or in a channel without a space. A direct conversation is refused (`direct_message`).
- **One message, one ticket** of a tenant: its id is `fb<message's tenant>-<message>`, so pressing twice makes one. Once that is closed the next is `…-2` and follows it.
- **The link** is a `nexusFeedback` with `itemEntity` `supTicket` and `thread`, the message whose thread is the conversation. Readers see only its status: *open* while new or open, *in progress* while it waits on the customer or is on hold, *done* once solved or closed. The ticket's subject is never sent back to them.
- **A reply on the ticket** is posted in the thread by the follower `nexus_tickets` with `nexus.message.post` **as the person who wrote it**, so by what they may do in that channel. It is kept as a `supDelivery` (`out-<entry>`, channel `chat`), `sending` until it is posted, then `sent` or `failed` with the reason. *Try again* sends it again. The posted message's id is made from the delivery's, so it is posted once.
- **What is said in the thread** is taken in by the follower `nexus_ticket_replies`: a reply of the team when its author may change the ticket, else the customer's answer. Whoever asked is always the customer. Each has a delivery with the message's key, so it is taken once; what was said before the ticket was made comes with it. Agents' messages, notices and the desk's own replies are left out. On a closed ticket it opens a new one that follows it.
- **Files** stay in the conversation and are named in the text.
- **The author's email address** is on the ticket only when its maker may read and add CRM contacts, as in 68n-2.
- **A bridged channel** needs nothing of its own: a reply is a message there, which the bridge carries out, and an outsider's answer comes in as one.
- **Ways out**: unlink above; the ticket is closed in Support. A message deleted later stays on the ticket, which is the record of what was asked.
- **Guests** are refused: they have no tenant of their own.

Tested by `TestTicketConversation` (two processes) and `TestTicketFromChannel`.

## Changed in forge 099-152: a person's own posts are read

- **`nexus.message.post`** by a person, of a message that is no reply, raises their membership's `seen` by one in the same commit. A channel's unread number (`count` less `seen`) so leaves out their own messages and keeps those others wrote before. A topic they start gets its read mark in that commit too. Another command that adds a top-level message by a person must do the same.
- **`onMessageShape`** moves the author's read marks (`nexusTopicRead`) in a forum, as the app, before it counts the post on its board: the board's to the post's time when they had seen all its activity until then, or there was none; the topic's to their reply's number when they had read every reply before it. Otherwise the marks stay, since somebody else's post is still unread.
- Messages a bridge brings in, and lessons, still count for everyone.

Tested by `TestOwnPostsAreRead`.

## Changed in forge 60e-4: a ticket's reply with files
The follower attaches a reply's files in the channel as the person who wrote it (`feedback.Deps.Attach`, which is `nexusfiles.Deps.Upload`) and posts the message with them. A file a message does not take, or one that is gone, makes the delivery `failed` with the reason, and nothing is posted. A copy no message comes to hold is swept as any other. `nexusfiles.Refused(err)` tells a refusal from a failure to try again. Test: `TestTicketReplyFiles`.
