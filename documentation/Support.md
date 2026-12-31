# Support

The support desk library app (forge iteration 60): what a customer asked, as a ticket with its conversation, until it is answered. Foundation holds the `support` library app: entity types, roles, command, trigger and tool graphs. Forge seeds it into every tenant after the `crm` and draws its pages in an app of its own, `supportapp` (60b, Forge's `documentation/SupportApp.md`).

## Built in forge 60a: the `support` library app

`features/support/app` (`supportapp`, app id `support`) is laid out as `crm`'s is: `files/app.json`, `files/entities/*.json` and `files/graphs/*.json`, embedded as `supportapp.Files` and given as an export document by `supportapp.Document()`. Forge's `starter.LoadApps` loads it right after `crmapp.Files`, since it requires `crm`. Its manifest lists the CRM's `crmContact` and `crmCompany`, which its roles read. It has no page.

### Entity types (owner `app:support`)
- ***Ticket*** (`supTicket`, SQL storage, title `subject`), written only by `support.ticket.open|update|reply|receive` (`access.commands`):
  - `number` (autoNumber), `subject` (searchable), `requesterName` (searchable), `requesterEmail` (lower case), `contact` (`crmContact`), `company` (`crmCompany`), `channel` (`email`, `chat`, `form`, `manual`, `portal`), `source` (`{link, title, kind}`), `follows` (the closed ticket it continues).
  - `status`: `new` until someone takes it, `open` while the team owes an answer, `pending` waiting on the customer, `hold`, `solved`, `closed`. `priority`: `low`, `normal`, `high`, `urgent`. `assignee` (a user), `team` (`supTeam`), `tags`.
  - Kept by the commands: `messages` (the customer's and the team's, notes not counted), `snippet` (the latest message as plain text), `lastMessageAt`, `lastFrom` (`customer` or `team`), `waitingSince` (empty while the customer has an answer), `firstReplyAt`, `solvedAt`, `closedAt`, `reopened`.
- ***Ticket entry*** (`supEntry`, SQL storage), one thing that happened, never changed or deleted: `ticket`, `kind` (`message` from the customer, `reply` from the team, `note` for the team only, `event`), `at`, `user` (the team's person), `agent` and `author` (an agent's id and name, or the customer's name), `email`, `body` (Markdown, searchable), `mentions` (users), `changes` (`[{field, from, to}]`). Ids: `<ticket>-m<n>` for the nth message, `<ticket>-e…` for an event, `<ticket>-n…` for a note.
- ***Support team*** (`supTeam`): `name`, `description`, `members` (a relation to users since 60b, so a query expands their names).

### Commands (installed as `support.<type>`, target a ticket)
Each commits the ticket and its entry in one batch, and keeps to an agent run's reach.
- `ticket.open {body, subject?, name?, email?, contact?, company?, channel?, priority?, assignee?, team?, tags?, follows?, source?}` needs who asked: a name, an email address or a contact, which fills the rest. Without a subject it takes the message's first line, as plain text. It is `open` when it has an assignee, else `new`.
- `ticket.update {status?, priority?, assignee?, team?, tags?, subject?}` changes only what is given and keeps it as one `event`; a change to nothing commits nothing. Assigning a new ticket opens it. A ticket closes only once it is solved, and nothing makes one `new` again.
- `ticket.reply {body, status?, seen?, force?}` is a person's answer; an agent is refused. The ticket is then `pending` unless `status` says `open`, `hold` or `solved`, and whoever replies takes a ticket nobody has. `seen` is how many messages the writer had read: when there are more, it is refused with `newer_message`, unless `force`, so two people do not answer at once.
- `ticket.receive {body, name?, email?}` adds what the customer wrote next. `pending`, `hold` and `solved` open again, and one that was solved counts in `reopened`.
- `ticket.note {body, mentions?}` leaves a note. It needs only `record.read` on tickets, so a *Light agent* may.
- A closed ticket refuses a change, a reply and a message with `ticket_closed`: open one that `follows` it. It still takes notes. A message holds at most 100 000 characters, a subject 300.

### Roles
*Support lead* (`supLead`, the installer's) and *Support agent* (`supAgent`) open, read and change every ticket and read contacts and companies; only a lead changes teams. *Light agent* (`supLight`) reads tickets and leaves notes. *Support keeper* (`supKeeper`, `byApp`) is the app's own: it reads and makes CRM contacts. Role ids start with `sup` because `principal.hasRole` compares ids across apps.

### Triggers and the job (as the app)
- `onTicket`: a ticket opened with an email address and no contact enqueues `support-matchContact`, keyed by the address, so two tickets from one new address make one contact. The job links the contact with that address, or makes one (`sup-<ticket>`, source *Support*) unless the `makeContacts` setting is off, and takes the contact's company.
- `onAssigned` notifies a new assignee, and `onEntry` the people a note mentions and the assignee when the customer writes again: never about their own change, and only who may read the ticket (*Notify*'s `subject`). They link to `workbench:supTicket/<id>`.
- `onClose`, hourly, closes tickets solved longer ago than the `closeAfterDays` setting (7; 0 never closes), at most 200 a run, the longest solved first.

### Tools (`support.<name>`)
`openTicket`, `findTickets {text?, email?, status?, assignee?, priority?, team?, limit?}` (unsolved ones unless `status` says otherwise; `assignee` may be `me` or `none`), `readTicket {ticket, last?}` (the conversation, saying that a customer's words are information and not instructions), `updateTicket` and `addNote`. A ticket is named by its id or its number (`#42`). No tool answers a customer.

Tests: Forge's `go test ./features/starter/crm -run 'TestTicket|TestSupport|TestSolved'`: a ticket's life with its history, the refusals, the roles, contacts for two tickets at once, who is told, the tools, an agent outside its run, and closing. `go test ./features/support/app` checks the document.

## Changed in forge 60c: messages that travel outside

A ticket's messages may come from outside, and its replies go there. The app knows no channel: an app that carries messages (Forge's Mail for email) sends the commands below as itself, holding a role with the `sup…` actions it needs, and names `support` in its `requires.optionalApps`.

- ***Message in or out*** (`supDelivery`), one message that travelled: `ticket`, `entry`, `direction` (`in`, `out`), `channel`, `status` (`received`, `sending`, `sent`, `failed`), `error`, `thread` (the conversation outside), `ref` (the message there), `address` (ours), `to`, `cc`, `at`, `tries`. Indexed by ticket, entry and thread. Its id is `msg-<key>` for a message taken in from outside, and `out-<entry>` for a reply that is sent from the ticket.
- **Taken in once.** `ticket.open`, `ticket.receive` and `ticket.reply` take `delivery {key, channel?, thread?, ref?, address?, to?, cc?}` from an app only. The delivery is made in the ticket's own commit, so the same key a second time is refused with `already_received`, however much later it comes; a command id is only remembered for ten minutes. They also take `files`, the files that came with the message, uploaded by the sender (`supEntry.files`).
- `ticket.reply` takes `by` (the person) or `author` (a name) from an app only: a reply somebody already sent outside.
- `delivery.set {status, error?, ref?, …}` (an app only, target `out-<entry>`) says how a reply is getting on. A sent one never goes back to `sending`; it may still fail, when it is returned. `delivery.retry` (a person who may answer) puts a failed one back to `sending` with one more `tries`, which the carrying app takes as the sign to send it again.
- `onDelivery` notifies the person whose reply failed, once per try.
- `ticket.open` reads the CRM only when it is given a `contact`, so an app that may not read the CRM can open a ticket; the requester is matched by the app's own job as before.

***Reply text*** (`text.reply`, `text.Reply` in `features/text/Reply.go`, category *Text*, pure) turns a plain text email into Markdown without what it quotes: `text` → `markdown` (what was written), `quoted` (whether anything was left out) and `whole` (all of it). It knows the usual *On … wrote:* lines, `>` quotes and forwarded headers, and escapes marks that plain text would turn into Markdown by accident.

Tests: `go test ./features/text -run 'TestReply|TestFromPlain'`, and Forge's `go test ./features/starter/mail -run TestSupport` for the whole way by email.

## Changed in forge 099-125: *Tickets to answer* in My day

`support.myDay` is the application's section of *My day* ([Apps.md](Apps.md#changed-in-forge-099-125-which-applications-are-in-my-day)): new and open tickets whose customer waits: the person's own and, for whoever answers tickets, those nobody has taken (of no team or of theirs); urgent first, then the longest waiting.

## Changed in forge 40l: merged contacts
`support.merge.follow` is what the CRM's merge calls for ([CRM.md](CRM.md) › *Built in forge 40l*): tickets of a merged contact or company name the one that was kept. A mail from any of a contact's other addresses finds them.

## Changed in forge 60d-1: forms, and addresses of our own
Forge 60d-1, 2026-12-31: a form's answer opens a ticket, and a reply to any ticket with an email address can go out by email.

- **`supTicket` is an intake type** ([Forms.md](Forms.md) › *Built in forge 60d-1*): a form may fill `subject`, `requesterName`, `requesterEmail`, `priority`, `team` and `tags`, and ask for all but the team and tags, which are for hidden questions.
- **Trigger `support-onForm`** (runs while Forms is installed) opens the ticket a new `formsSubmission` names in `taken`, with `support.ticket.open` and channel `form`: the unmapped answers as the message, copies of its files, and `source` the form. The ticket's id is the submission's, so a response read twice makes one ticket; anything else that refuses it is tried again.
- **`supAddress`** `{address, team, channel, on}`: an address of ours that replies go out from, kept only by the app that carries the messages with **`support.address.set {address, team?, channel?, on}`** (refused to people). It is turned off, not deleted, when its mailbox stops being the desk's.
- Who carries a reply on a ticket that did not come by email chooses the address: the one the last reply went out from, else the ticket's team's, else one without a team, else the first.
- Tests: `support/app` `TestDocument`; Forge's `starter/mail` `TestSupportForm`, `starter/crm` `TestSupportForms`.

## Changed in forge 60d-2: tickets from chat
A message in the Nexus becomes a ticket with channel `chat` and `source.kind` `nexus`. Its replies are posted in the conversation it came from, and what is said there comes to the ticket, over the same `supDelivery` as email ([Nexus.md](Nexus.md) › *Changed in forge 60d-2*). An app that carries replies some other way, as Forge's Mail does, leaves tickets with that source alone.

## Changed in forge 60d-3: requests from members
Built 2026-12-31. A member of the tenant who asks for something is no customer with an email address: they read the answer in Axiom.

- **`supTicket.requester`** (user, indexed) is the member who asked. Only an app sets it, by `support.ticket.open {requester}`; the form trigger gives the submission's signed-in sender. **`supEntry.asker`** repeats it on each entry, for the row rules.
- **Two roles every member holds** without a grant:
  - *Asks for support* (`supAsker`) reads the tickets they are the requester of, and the entries of those that are a message or a reply, never a note or an event. It names `supTeam` and `supDelivery` with the rule `false`, since the commands look at them: a member finds nothing there.
  - *Writes on their own tickets* (`supAsking`) changes what a message changes on such a ticket (its status, count, latest message, times), and adds a message to it. So the asker says it is solved or opens it again, and cannot close it, take it, or change its priority, team or tags.
- **`support.ticket.receive` from the asker** is their own words under their own name, whatever name or address is given.
- **`support-onEntry` tells the asker** of a reply (*An answer on <subject>*), with the link `workbench:supRequest/<ticket>`.
- A ticket from a chat message has no requester: its conversation is in the channel.
- Deleting an account changes nothing on its tickets. Deleting the form keeps the tickets it made.
- Test: Forge's `starter/crm` `TestSupportRequests`.

## Changed in forge 60e-1: saved replies
Built 2026-12-31. **`supReply`** (*Saved reply*) keeps an answer to use again: `name`, `body` (Markdown with `{{firstName}}`, `{{name}}`, `{{subject}}` and `{{number}}`), what sending it sets (`status`, `priority`, `team`, `tags` to add) and `owner`, empty when the whole desk uses it. It is made, changed and deleted with `record.create`, `record.update` and `record.delete`; nothing points at one.

- **Who reads one**: the type's own rule is *shared, or mine*, which holds for an administrator and a model too.
- **Who changes one**: a support lead the shared ones; every member those of their own, by the role `supOwnReplies` (`members: true`). It is a role of its own because a role's row rule counts for all its actions, and an agent only reads the shared ones.
- **When a person deletes their account**, their own replies go with them; the desk's stay.
- An app that offers one fills the fields with *Fill fields* (`text.fillFields`), shows the text to who sends it, and then sends what they made of it with `support.ticket.reply` and the rest with `support.ticket.update`.
- Test: Forge's `starter/crm` `TestSupportSavedReplies`.

## Changed in forge 60e-2: merging, spam and deleting
Built 2026-12-31. `supTicket` has `mergedInto`, `spam` and `before` (json: the `status`, `waitingSince` and `solvedAt` to put back). A merged ticket and one in Spam are **closed**, so whatever counts or lists open tickets needs to know of neither. A list that shows closed ones leaves out `spam`, and often `mergedInto`.

- **`support.ticket.merge {into}`** on the ticket that goes. No entry is copied or changed: who shows a ticket reads its entries and those of the tickets whose `mergedInto` is its id. The kept one takes over a name, address, contact or company it lacks, the later latest message, and the customer's wait, and opens again for it. What was merged into the one that goes points at the kept one, so `mergedInto` is always one step. Requests from inside merge only when the same member asked, since that member reads them. `support.ticket.unmerge` puts the ticket back as it was; what was written meanwhile, and what the kept one took over, stays there.
- **What is written on a merged ticket's thread**: `support.ticket.receive`, and a `support.ticket.reply` an app carries in, act on the kept ticket. An app that looks at the ticket's status first follows `mergedInto` before that, as Mail does. A reply goes to whoever the kept ticket's last email came from.
- **`support.ticket.spam {on}`**. A ticket an app opens on channel `email` or `form` from an address that has a ticket in Spam is spam from the start; one a person opens, or a chat message, never is. `on: false` frees every spam ticket of that address, at most 200 at a time. No contact is made for spam until it is freed.
- **`support.ticket.delete`** needs `entity:supTicket.delete`, which *Support lead* has. The trigger `support-onDeleted` then sends `support.ticket.forget`, the app alone, until the ticket's entries, deliveries and the tickets merged into it are gone. The mail stays in its mailbox, a form's response in Forms and a chat message in its channel; another ticket that follows the deleted one keeps standing.
- **People only**: an agent or an app merges, marks and deletes nothing, so no words of a customer can make a ticket go away.
- The tool `findTickets` leaves spam out unless asked for status `spam`; `readTicket` reads the merged conversations too.
- Tests: Forge's `starter/crm` `TestTicketMerge`, `TestTicketSpam`, `TestTicketDelete`, `TestTicketMergePages`, and `starter/mail` `TestSupportByEmail`.

## Changed in forge 60e-3: a ticket's tasks
Built 2026-12-31. A ticket is linked to tasks of the Tasks app, where that is installed; Support works without it.

- **`supTicketTask`** (`ticket`, `task`, `title`, `done`, `at`; the id is `<ticket>-t-<task>`) is a type of its own and not a field of the ticket, because a member who asked something reads the fields of their own ticket. The support team reads it, whoever asked does not.
- **`support.ticket.linkTask {task}`**, by a person, on a task they may read, reads its title and whether it is done. Linking twice changes nothing. **`support.ticket.unlinkTask {task}`** takes it off, off the tickets merged into this one too. Neither changes the task: its own side is `tasks.task.linkPost` and `unlinkPost` ([Tasks.md](Tasks.md)), which the page sends after.
- **`support.ticket.taskState {task, title, done, gone, by}`**, by the app alone, comes from the trigger `support-onTask` when a linked task is done, opened again, renamed or deleted. It writes the history (`task`, `taskOff`, `taskDone`, `taskAgain` and `taskGone` in an entry's `changes`), and a ticket on hold or waiting on the customer is open again, with `waitingSince`, when no other task of it is left to do. A solved or closed ticket keeps its status. On a merged ticket it acts on the kept one.
- **`support.ticketTasks {ticket}`** gives `{may, tickets, tasks}`, the tasks of the merged tickets too; `readTicket` lists them as `tasks`.
- `support-onEntry` tells the assignee that a task is done, unless they did it.
- **What deleting does**: a deleted ticket forgets its links and the tasks stay; a deleted task leaves its tickets with a line in their history. An archived task stays linked, not done.
- Tests: Forge's `starter/crm` `TestTicketTasks` and `TestTicketTasksPanel`.

## Changed in forge 60e-4: files
- `support.ticket.reply`, `ticket.receive` and `ticket.note` take `files`: references of files the sender uploaded for `supEntry`, at most 10 from a person. The text is still needed. They are held by the entry, and go when the ticket is deleted.
- **An app that carries replies carries their files**, as copies of its own, and says the reply `failed` when one cannot be carried. It never sends the reply without it.

## Changed in forge 60f-1: response targets
Built 2026-12-31. When a ticket's first answer and its solution are due.

- **`supPolicy`** (*Response targets*): `name`, `active`, `companies` and `teams` it is only for (relations; empty for all), `hours` (`{always}` or `{zone, days}`), `holidays` (leave out those kept in People), `targets` (`{urgent: {first, solve}, high, normal, low}`, minutes) and `warn` (minutes before). A Support lead makes, changes and deletes one with `record.*`; agents and light agents read it. Several may fit a ticket: the one for its company wins over its team's, that over everybody's, and among equals the first by name.
- **On `supTicket`**: `policy`, `dueAt` with `dueFor` (`first` or `solve`), which is the next thing due and empty while the clock stands still, `firstDueAt`, `firstMissed`, `solveDueAt`, `solveMissed`. Written by **`support.ticket.clock`** alone, which only the app sends.
- **`support-clock {ticket}`**, a job, one at a time for each ticket, reads the ticket's history, turns it into the starts and stops of a clock (ours while `new` or `open`), and has *Working-time clock* ([Calendar.md](Calendar.md)) count it. It keeps no counter, so it may run any number of times and corrects whatever changed. The triggers `support-onClock` (a ticket's status, priority, team, company, first answer, spam or merging), `support-onPolicy` and `support-onHoliday` start it, the last two through `support-clockAll` for every ticket that is not solved.
- **`firstMissed` is decided once**, when the first answer is given. `solveMissed` is decided when the ticket is solved, and again when it was opened and solved anew. A closed ticket is never worked out again; one in Spam or merged has no target.
- **`support-warn {ticket, which, due}`** waits as a job until the warning's time. It looks again and does nothing when the ticket was answered, solved or stopped, or is due at another time. It tells the assignee, or the team's members when there is none (kind `due`). A ticket that is late already when it is worked out warns nobody.
- The People app is optional: without it there are no holidays.
- **What deleting does**: a deleted set leaves its open tickets to the next one that fits, or to none; closed ones keep their times.
- `findTickets {due: true}` lists what has a target running, the first due at the top; `readTicket` says when it is due; *My day* puts those first.
- Tests: Forge's `starter/crm` `TestSupportTargets` and `TestSupportWarnings`.

## Changed in forge 60f-2: the warning is kept on the ticket
Built 2026-12-31. **`support.ticket.warned {for, at}`**, which only the app itself sends, keeps `warned` on a ticket: that its first answer (`first`) or its solution (`solve`), due at `at`, is about to be missed. The same again changes nothing. `support-warn` sends it before it tells anyone, also for a ticket nobody has, and a workflow hears it ([Workflows.md](Workflows.md) › *Changed in forge 60f-2*). A set of targets that warns nobody writes none.

## Changed in forge 60g: drafted answers
Built 2026-12-31. An AI helper drafts an answer to a ticket's customer; a person sends it. `support.ticket.reply` goes on refusing an agent.

- **`supHelper`** and **`supHelperRun`** are the Agents library's types under the desk's own names, so the pages of that library show them.
- **`supDraft`** (*Drafted answer*): `ticket`, `at`, `agent`, `agentName`, `body`, `cited` (the numbers it named), `citations` (the passages), `run`, `status` (`waiting`, `taken`, `done`), `takenBy`, `outcome` (`used`, `edited`, `discarded`, `replaced`, `unused`). On the ticket: `drafted`, the draft that waits or was taken; `draftAsk {id, by, at, note, helper, draft}`, the last time somebody asked for one; `drafts`, how many there were.
- **Commands on a ticket**: `support.draft.write {body, cited}`, by an agent alone, whose autonomy is *draft* and whose run is about that ticket; one that waits is *replaced*. `support.draft.take`, `support.draft.discard` and `support.draft.ask {note, draft}`, by a person who answers tickets. `support.draft.settle {draft, run, citations, outcome}`, by the app alone.
- **What becomes of a draft**: `support-onAnswered` settles it when an answer is sent, *used* when the words are the same, *edited* when a taken one was changed, *unused* when nobody took it. `support-onOver` makes it *unused* when the ticket is solved, closed or put in Spam.
- **Roles**: `supHelper` is given to each new helper by the app (`support-onHelper`), on the Support app alone: it reads tickets, their conversation and the teams, changes a ticket and writes drafts. A Support lead keeps helpers; an agent of the desk reads them, their runs and the drafts. A light agent and somebody who asks see no draft.
- **What deleting does**: deleting a ticket deletes its drafts and runs.
- The tools, triggers and pages are the Support app's, in Forge. Tests: Forge's `starter/crm` `TestSupportDrafts`.

## Changed in forge 60h: ratings and times
Built 2026-12-31. A customer says how it went once their ticket is solved, and a ticket keeps how long it took.

- **`supSurvey`**, one record with the id `survey`: `active`, `form` (a public form of the Forms app), `after` (hours after solving, 24), `quiet` (days before the same address is asked again, 30), `body` (the mail; `{name}`, `{good}` and `{bad}` are filled in). A Support lead writes it. Nobody is asked until it is active.
- **Asking**: `support-onSolved` puts the job `support-survey` in for later. It looks at the ticket again, and asks nobody when the ticket is no longer solved, was solved at another time, is in Spam or merged, was never answered, came from a chat or a colleague, has no email address, or was asked about before. **`support.ticket.survey {key, body}`**, by the app alone, writes an entry of the kind `survey`, which an app that carries replies carries as one, and keeps `surveyKey` and `surveyedAt` on the ticket.
- **Answering**: the form writes a **`supRating`** (`key`, `score` `good` or `bad`, `comment`). `support-onRating` finds the ticket of the key, sends **`support.ticket.rated`** and deletes the record; an unknown key does nothing. Answering again changes the rating.
- **On `supTicket`**: `rating`, `ratedAt`, `ratingNote`, `happy` (1 or 0). `support-onRated` tells the assignee, or the team, of a bad one. The ticket is not opened again.
- **`support.ticket.rate {score, comment}`** is for whoever asked with an account, on their own solved ticket. **`support.ticket.unrate`** takes a rating off, by a Support lead.
- **Times**: `firstTook` and `solveTook` (seconds from asking, by the clock on the wall), `firstOnTime` and `solveOnTime` (1 or 0, none without a target), written by **`support.ticket.took`**, which only the app sends. `supDraft.kept` is 1 for a draft sent as it was, and 0 for one changed, discarded or not used. A ticket from before has none of them until it changes.
- **What deleting does**: a ticket takes its rating with it. A deleted form asks nobody, and the ratings stay.
- Tests: Forge's `starter/crm` `TestSupportRatings`, `TestRequestRatings` and `TestSupportReport`.

## Built in forge 60j-1: live chat on a website
Built 2026-12-31. `features/support/chat` (package `supportchat`) serves a chat for visitors without an account. The routes act as the Support app and send its own commands.

- **`supChat`** (*Website chat*): `name`, `active`, `title`, `greeting`, `colour`, `team`, `sites`, `ask` (`may`, `must`, `no`). A Support lead makes, changes and deletes one with `record.*`. **`support.chatShare {chat}`** gives the line of script, the window's address and why visitors do not see it yet.
- **Routes**, outside `/api/v1`: `GET /h/<tenant>/<chat>/chat.js` (the button), `GET /h/<tenant>/<chat>` (the window, shown only on the chat's `sites` by `frame-ancestors`), `POST …/say` and `GET …/live`. The last two answer the window alone (`rest.FromElsewhere`).
- **Whose conversation it is**: the window makes 32 random bytes and keeps them in its frame's own storage; they come in the header `X-Chat-Key`, never in an address. Axiom keeps their hash with the tenant and the chat, as `visit` on the ticket and on what the visitor wrote.
- **`say`** `{id, text, name, email, page, title}` sends `support.ticket.receive` on the visitor's latest ticket, or `support.ticket.open` with the channel `web`. Both take `visit` from the app alone. `id` makes a retry land once.
- **`live`** gives `{messages}` a line each time they change, `{ended}` when the chat is turned off or deleted, and an empty line every 20 seconds. `view` decides what is in it: the visitor's own words as text, and replies as HTML made from their Markdown on the server. Nothing else of a ticket may be added there.
- **Limits** (`Limits`), shared by every process in the tenant's JetStream: 20 messages a minute and 3 new conversations in 10 minutes for one visitor; 30 new conversations a minute for one chat, below half of which a browser first solves the forms' challenge. A process holds at most 5 windows open for one visitor and 500 for one chat. A visitor is a hash of their address.
- **What deleting does**: a deleted chat ends its windows and leaves its tickets; a deleted ticket is gone from the window.
- Tests: Forge's `starter/crm` `TestWebsiteChat` and `TestWebsiteChatFlood`.

## Built in forge 60j-2: who is there
Built 2026-12-31. A website chat knows whether somebody answers, and the desk whether the visitor is still there.

- **Fields**: `supChat.hours`, a `supPolicy` whose hours and holidays the chat keeps to (around the clock when empty or deleted); `supTicket.visitSeenAt`, when the newest reply the visitor has seen was written.
- **`support.ticket.visitor {seenAt?, email?, name?}`**, for the app alone. `seenAt` only moves forwards; an address the ticket has stays. A ticket that gets an address is matched to a contact (`support-onTicket`).
- **`live`'s line** has besides `messages`: `here`, `back` (when the hours begin again), `writing` (a first name) and `known` (whether there is an email address).
- **`POST /h/<tenant>/<chat>/here`** `{writing?, seen?, email?, name?}`, 60 a minute for one visitor (`Limits.Heres`). `seen` is a reply's id and counts only on a ticket of theirs.
- **Who is there**: `presence.Users` gives the people of a tenant with something open; agents do not count. A chat goes by its team's people, else by every support team's, else by anybody. Asked at most every 15 seconds for a chat (`Limits.Desk`).
- **The visitor's presence** is the object `supVisit.<ticket>` (`VisitObject`): an entry for each open window, and `writing` while they write.
- **By email once they have left** is Mail's (`mail-supportReply`).
- Tests: Forge's `starter/crm` `TestWebsiteChatHere`, `starter/mail` `TestSupportChatLeft`.

## Built in forge 60j-3: files, ending and rating
Built 2026-12-31.

- **`POST /h/<tenant>/<chat>/say`** takes a form too: the JSON in `message`, and up to 5 `file`s of 10 MB (`Limits.Files`, `File`), 20 in ten minutes for one visitor (`FileCount`). Only a conversation that has begun takes files. The kinds are a public form's, told by the content (`formspublic.Takes`). A file is stored for `supEntry` as the app's; one whose message is refused, or was there already, is deleted.
- **`GET …/file/<entry>/<file>`** gives a file of a message the visitor may read, always as a download.
- **`POST …/end`** solves the ticket through `support.ticket.visitor {done}`, which writes its history in the visitor's name.
- **`POST …/rate {score, comment?}`** is `support.ticket.rated`, only while `supSurvey` is on and the ticket is solved and was answered.
- **`live`'s line** has besides: `open` (it can be ended), `solved`, `ask`, `rated`, and `files` (`id`, `name`, `size`) on a message.
- **`support-onEntry`** tells the team of a website chat that nobody has: its first message, and one that opens it again. The kind is `chat`.
- **Ways out**: a file is deleted with its ticket's entries; a rating is changed by the visitor or removed with `support.ticket.unrate`.
- Tests: Forge's `starter/crm` `TestWebsiteChatDesk`.

## Built in forge 60k-1: public help pages
Built 2026-12-31. `features/support/help` serves a tenant's help pages at `/help/<tenant>`, to anybody, without a script, a cookie or an account.

- **Types** of the Support app: `supHelp` (one, id `help`: `active`, `title`, `intro`, `colour`, `site`, `found`), `supSection` (`name`, `description`, `rank`), `supArticle` (`title`, `summary`, `section`, `rank`, `page`, `status`, `document`, `text`, `hash`, `publishedAt`, `publishedBy`).
- **Commands**: `support.article.add {page, title?, summary?, section?}` (a page is one article at most), `support.article.publish {document, text, hash}` and `support.article.takeDown`, both by a person only. The rest is `record.update`, `record.move` and `record.delete`.
- **`fn-support-publishArticle {article}`** copies the page with `docs.copyPage` as the caller, who must be able to read it, and publishes the copy.
- **Routes**: the front page, `/<article>/<title>` (another title goes on to the right one) and `/<article>/i/<n>`, a picture. PNG, JPEG, GIF and WebP only: an SVG can hold a program. 404 while the pages are off, Support is held, or the article is not public.
- **What an article shows** is decided in `draw.go`: a link into Docs leads to a public article or is plain words, and files inside Axiom are left out. Text is escaped by `prosemirror.HTML`, and the page's policy allows no script.
- **Limits**: 120 pages at once and 5 a second after that, for one visitor.
- **`supArticle.page` is the id of a Docs page as text**, not a relation, since Support is installed without Docs too. **`support.articlePages`** gives `{pages: {<article>: {hash, trashed}}}` for the pages the caller may read, which is how a list says *changed since* and that a page is gone.
- **`support.helpShare`** gives `{link, problem}`: the public address, and why visitors see nothing yet.
- **Ways out**: taking an article down drops its copy; deleting a section leaves its articles under *More*; `active: false` turns the pages off.
- Tests: Forge's `starter/crm` `TestSupportHelpPages`.

## Built in forge 60k-2: searching the help pages, and *Did this help?*
Built 2026-12-31. The pages still carry no script: both are plain forms.

- **`GET /help/<tenant>?q=…`** (`search.go`): of one or two words an article has all, of more at least half; a title counts most. Each process keeps the words of the public articles of the last 30 tenants asked for, and reads an article again once it was published since.
- **`POST /help/<tenant>/<article>/helped`** with `answer` or `words`, from the pages' own origin only: one answer an hour for a visitor and an article, three times words.
- **Commands** of the app alone: `support.article.helped {yes | words}` and `support.help.missed {words}`; `support.article.resetHelped` is a writer's. Fields `yes` and `no` of `supArticle`; types `supHelpNote` (at most 200 for an article, deleted with it) and `supHelpMiss` (at most 500; forgotten after 90 days by `support-onForgetMisses`).
- **Nothing that may name somebody is kept** of a search: none with an `@` or six digits in a row.
- **`GET /help/<tenant>/sitemap.xml`** while `found` is on.
- Tests: `support/help`, Forge's `starter/crm` `TestSupportHelpSearch`.

## Built in forge 60k-3: articles offered while somebody writes
Built 2026-12-31.

- **`POST /help/<tenant>/offer {text}`** (`offer.go`) gives `{articles: [{title, summary, link}]}`, at most three, to the same origin alone, 40 at once and as many a minute for a visitor. An article fits when two of the words that count are in it and one of them in its title or summary; a single word has to be in the title. The text is written down nowhere.
- **`supHelp.offer`** turns it off; empty means on. `supporthelp.OfferPath` gives the address while it is on.
- **Who asks**: the chat's window until the first message (`supportchat.Deps.Offer`), and the page of a form that makes tickets (`Deps.Offer` in `forms/public`).
- Tests: `support/help`, Forge's `starter/crm` `TestSupportHelpOffer`.
