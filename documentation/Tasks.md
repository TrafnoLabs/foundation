# Tasks

Tasks and boards, forge's iteration 30 (`forge/documentation/plans/archive/030-Tasks.md`). Foundation holds the backend: `features/tasks` (the `tasks` library app, from part 30c), the `tasks.tracker@1` contract, its suite, the Tasks test server and the tracker connector types. Ordered positions (part 30a, the `rank` field type and `record.move`) are the records' own: [Records.md](Records.md) › *Built in forge 30a*.

## Built in forge 30c

The task model: the **`tasks` library app** (forge's 5g sample, once `tasks` too, is `tasksdemo` since then, so the two never meet in a tenant), one *Task* every app puts its to-dos in (Mail, the Nexus, the CRM; Forge's Tasks app of 30e holds the pages and requires it). Its parts are embedded in `features/tasks/app` (`app.json`, `entities/`, `graphs/`) and are blueprints only.

- **Seeding**: `tasks.Document()` is the app as an export document (its node types listed as primitives) and `tasks.SeedApp(args, tenant, store, appService, bus)` imports and installs it in a tenant once, as its service principal, as `controlplane.SeedApp` seeds `infrastructure`. Not yet called from `serve.go` (wired through `features/wiring` once that lands).
- **Entity types** (owner `app:tasks`): *Project* `tasksProject` (`name`, `description` markdown, `key` for task numbers, `admins`/`members`/`guests` users, `defaultView`, `connection` to a `tasks.tracker@1` connection, `archived`); *Status* `tasksStatus` (`project`, `name`, `category` todo/doing/done, `color`, `rank` scoped by `project`); *Task* `taskItem` (`title`, `number` autoNumber, `description` richText, `project`, `status`, `rank` scoped by `status`, `assignees`, `due`, `start`, `priority`, `labels`, `parent`, `attachments`, `source {link, title, kind}`, `state` proposed/active/archived, `proposedBy`, `outside {id, version, updatedAt}` for 30h, `completedAt`, `createdAt`; a large table, `storage.projection: sql`, indexed by project, status and rank, by assignee and due, by state and assignee); *Checklist item* `taskCheck` (`task`, `project`, `text`, `done`, `rank` scoped by `task`); *Comment* `taskComment` (`task`, `project`, `body` markdown, `mentions`, `createdAt`, `author`); *Label* `taskLabel`.
- **Access**: roles *Tasks manager* (installer, everything), *Tasks user* (makes projects and sees those whose `admins`, `members` or `guests` name them, by a row rule on the fields themselves), and *Project admin*, *Member* and *Guest*, each granted **on one project record** by the app; their row rules on the other types are `principal.hasRole('<role>', record.project)`, so a guest sees one project and nothing else. The trigger `onProjectPeople` enqueues the job `tasks-syncAccess` (keyed per project) whenever a project's people change or it is deleted, which grants and revokes to match, as Requirements' grant job does.
- **Commands** (`tasks.<type>` installed): `project.create {name, key?, description?, members?, guests?}` (its maker the admin and a member; the key made from the name), `project.setup` (the app's only, from the trigger `onProject`: To do, Doing, Review, Done with ranks), `task.create {project, title, status?, description?, assignees?, due?, start?, priority?, labels?, parent?, source?}` (last in its status, by *Rank between* after the column's last task; plain text becomes a richText doc; made by an agent whose record's `autonomy` is `suggest` or unset it is `proposed`, with `draft` `active`, and `proposedBy` is `agent:<id>`), `task.update` (only the fields given; a new status moves it there, last), `task.move {status, after?, before?}` (the new node *Move record*; a done status sets `completedAt`, any other clears it; another project's status is refused), `task.complete` (last into the first done status), `task.accept`/`task.dismiss` for proposals.
- **Queries**: `projectTasks {project}` (the project, statuses in order, active tasks in rank order with their `KEY-n` reference, labels and proposals) and `myDay {today?}` (the viewer's unfinished tasks due by today, the others, and the proposals for them).
- **Tools** (manifest `tools`, so chat and agents get them): `tasks.create`, `tasks.update`, `tasks.list` (by project, assignee `me`, state; with the caller's projects and their statuses) and `tasks.comment`. `update` and `comment` keep to an agent run's `reach` (the task itself, or a project it holds). The Agents app's `agentOptions` tool comes with Forge's Tasks app (30e), since the Agents app is Forge's.
- **New node *Move record*** (`records.move`, command graphs): `record.move` decided as *Update record* is, `after`/`before`/`set` pins.
- **Import fix**: an app import that first brings an entity type without its relations (one relating to a type not imported yet) also leaves out a `rank` scoped by one of them, until the second pass (`appservice` `Import.go`).
- **List fields in queries**: `where` on a many relation wants a whole list; filter for one item with `{field, op: "contains", value}` (the graphs here do).
- Test with `go test ./features/tasks/`: seeding twice; Alice (member of *Website relaunch*) and Gus (guest of *Billing*) see only their projects; a move to Done sets `completedAt` and back clears it; removing Alice from the project revokes her grant; `myDay`, `projectTasks` and `tasks.list`; an agent with autonomy `suggest` proposes and `draft` makes a task, a run confined to one task changes no other; `TestTenThousandTasks` filters tasks by assignee in SQL: 1 000 by default, `TASKS_N=10000` for the acceptance (21 ms reading 101 rows; making them takes about five minutes, each create taking the task number counter).

## Changed in forge 30f
For action items from mail (Forge's Mail triage agent proposing tasks):

- *Task* has a new text field `sourceLink`, indexed by `bySource`. `task.create` sets it to `source.link`.
- **An agent proposes one task per source.** A `task.create` sent by an agent whose `source.link` matches a task it can read (in any state, including dismissed, which archives) is refused: *a task from this source was already proposed*. A person may make more than one task from the same source.
- The read nodes now check `record.read` (foundation#32), so the 30c known gap is closed.

## Built in forge 30g

One connector contract for outside task trackers, so the two-way sync of 30h is the same for Trello, Asana, Linear and Jira, and an in-memory test server, so sync is built and tested with no outside account (the pattern of `infra.compute@1` and `infratest`, [Infrastructure.md](Infrastructure.md)).

### `tasks.tracker@1` (`features/tasks/tracker`)

- **Operations**: `board.list {archived?}`, `board.get {id}` (the board with its `lists` in order, `labels` and `members`), `card.list {board, cursor?, limit?, archived?}` (pages of at most `limit`, 100 by default; the pages together hold every card once, the last with an empty `cursor`), `card.get {id}`, `card.create {key, board, list, position?, title, …}` (keyed by our task id: a create with a key already made gives that card), `card.update {id, version?, set}` and `card.move {id, list, position?, version?}` (given `version`, refused with `conflict` once the card moved on), `card.archive {id}`, `comment.list {card}`, `comment.create {key, card, text}` (keyed), `member.list {board}` and `check`.
- **A card** (`tracker.Card`): `id`, `key` (ours, when we made it), `board`, `list`, `title`, `description` (Markdown), `assignees` (member ids), `due`, `start`, `labels` (label ids), `checklist` (`[{id, text, done}]`), `position` (a number sorting its list), `archived`, the tracker's `version` (changed by every change) and `updatedAt` by its clock, `url`. `tracker.CardFields` are the fields `card.update` sets.
- **Events** (delivery `watch`): `card.changed {id, card, board, change: created|updated|moved|archived, version, updatedAt, fields}` and `comment.created {id, card, board, comment, version, createdAt}`; each carries the card's version after the change, so a sync drops the echo of its own change.
- Errors as connectors' (`rateLimited`, `unavailable` retryable; `conflict` for a stale update or move). It passes `connectors.CheckContract`; its tool shapes are golden files in `tasks/tracker/testdata/golden` (`go test ./features/tasks/tracker -update` after a deliberate change).

### The contract suite (`tasks/tracker/trackertest`)

`trackertest.Run(t, call, Options{Board, KeyPrefix, Events})` is what every tracker type passes, against a board with two lists or more: `check`; `board.list` and `board.get`, `notFound` for no board; `card.create` keyed; seven cards listed three to a page, each once; `card.update` against the version shown gives a new version, a stale `card.update` or `card.move` is a `conflict`; `card.move` changes the list; `comment.create` keyed and listed; `card.archive` hides a card from `card.list`; given `Events`, the last event for a card carries its current version.

### The Tasks test server (`tasks/tracker/trackerfake`)

- The builtin type **`tasks.fake`** implements `tasks.tracker@1` over boards and cards kept in memory per tenant and connection (in the process serving the type: give it one adapter instance; `trackerfake.Default`, served by `serve.go`'s `connectorImpls`). Card ids are `c1`, `c2`… in the order made; a seeded board's lists are `<board>-l1`…, labels `<board>-lb1`…, members `<board>-m1`…. Its `Watch` reports every event from a cursor (the last event's sequence).
- **`tasks.fake.control@1`**: `seed {board {id, name, lists, labels, members}, cards, count}` (a board with its cards, `count` more made up as *Card 1*…, spread over the lists; seeding raises no event; 500 for the iteration's acceptance test), `change {card, set, comment?}` (an outside edit of the `card.update` fields plus `list`, `position` and `archived`, with a new version and `card.changed`; a comment raises `comment.created`), `fail {operation, times, kind}`, `slow {operation, ms}` and `state` (boards with card counts, events raised, faults pending).
- The live call **`tasks.fake.control {connection, operation, args}`** runs a control operation on a connection through the dispatcher, as the caller (who must be able to use the connection), ending with one `result` event; Forge's `forge trackertest` uses it.
- Test with `go test ./features/tasks/...`: the suite on the fake with its events, the type and control contract checks, 500 seeded cards listed by pages, an outside change's events and conflict, injected failures, the control call.

## Built in forge 30h
Two-way sync between a project and one board of a `tasks.tracker@1` tracker. It is built and tested on the Tasks test server (`tasks.fake`, 30g). Every part is a blueprint of the `tasks` library app, and runs as the app's principal.

- **Connecting.** A project admin sets the project's `connection` (a tracker connection they may use) and `board` (the outside board's id) with `record.update`. Setting them, or setting `sync.state` to `retry`, starts an import through the trigger `onConnect` (`tasks-onConnect`). The app's own writes never start one. Clearing the connection stops syncing and keeps the tasks.
- **Import** (`tasks-syncImport`, a job keyed `sync-<project>`):
  - Its first run maps the board's open lists to the project's statuses. A status matches a list by its `outsideList`, or else by name. Each list with no match gets a new status, placed after the last one, with a category guessed from its name. The run then marks `sync` `importing`.
  - Each later run imports one page of `card.list` (100 cards) through `tasks.task.create`, passing `outside`. Cards already imported (`outsideId`) are skipped.
  - The last page marks `sync` `ok`, with the count passed from page to page as `imported`.
  - A non-retryable tracker error marks `sync` `failed` with its message. A retryable error fails the run, so the job retries.
- **Push** (`tasks-onTaskChanged` → `tasks-syncPush`, keyed `task-<id>`):
  - It fires when a task of a connected project is made, or its title, description, due date, status or state changes, by anyone but the app. So pulled changes never echo back.
  - A task with no card gets `card.create`, keyed by the task's id, in its status's list.
  - A task with a card gets `card.update` with the version last seen. When its status's list differs from the card's, it also gets `card.move`.
  - The card's new version is kept on the task (`outside`), and the push is skipped when the task's last change was the app's own.
  - A `conflict` enqueues the card's pull. Any other refusal writes a *Sync log* entry.
- **Pull** (`tasks-onCardChanged` on `card.changed` → `tasks-syncPull`, keyed `card-<id>`):
  - An event whose version the task already holds is the echo of our own push, and is dropped.
  - A card with no task, on a board a project of that connection is connected to, becomes a task.
  - Otherwise the job reads the card (`card.get`) and takes its title, description, due date, list (as status) and archiving.
- **Conflicts.** "Changed here since the sync" means the task's last writer is not the app (`_updatedBy` is not 0).
  - When both sides changed, the later change wins (`_updatedAt` against the card's `updatedAt`), field by field.
  - The losing values go to a `taskSyncLog` record: `kind: conflict`, `fields`, `kept` (`ours` or `theirs`), `lost` as JSON, and both times.
  - When ours wins, the task is pushed again with `force`.
- **Labels** (built after 30h, `label_sync_test.go`):
  - The import reads the board's `labels` (`board.get`) once: a project label whose `outsideId` is the board label's id is renamed to match, and each board label with none gets a new `taskLabel` holding that `outsideId`. The cards of every imported page then get the project's labels for their label ids.
  - A pulled card's labels become the task's, and a pushed task's labels become the card's, by `outsideId`. A task's label that has no `outsideId` yet is not sent. Labels count in the same conflict check and in `synced` as the title and the other fields.
  - A card label the project has none for is ignored until the next import reads the board again.
- **Members** (matched by hand; `TestMemberSync`):
  - The import lists the board's members as `tasksOutsider` records (`project`, `outsideId`, `name`, `user`), once each. A project admin chooses the person each one is on Project settings; nothing is matched by name or email.
  - A card's assignees that are mapped become the task's `assignees`, and a task's mapped assignees become the card's, in the same conflict check and `synced` snapshot as labels. A push sends assignees only when they changed here since the sync.
  - A card's assignees nobody is mapped to are kept in `outside.extra` and sent back with every push, so assigning someone here never takes them off the card. Mapping a member later takes effect on the card's next change; it does not re-read cards already imported.
- **New fields:**
  - *Project*: `board`, and `sync {state, lastSync, imported, error}`.
  - *Status*: `outsideList`.
  - *Task*: `outsideId` (index `byOutside`), and `list` inside `outside`.
  - *Label*: `outsideId`.
  - *Tracker member* `tasksOutsider` (new entity, on the roles like labels), and `extra` inside a task's `outside`.
- **New type** *Sync log entry* `taskSyncLog`. Project admins and members read it on their projects. Managers may change it.
- `task.create` takes `outside` from the app's own principal only.
- **Not built yet:**
  - mapping members by email (cards import unassigned);
  - labels, the checklist and comments;
  - removing a status's list;
  - archiving a card when its task is deleted;
  - the browser walk;
  - two runners in two simulated processes;
  - the 500-card import's timing at scale.
- Test with `go test ./features/tasks/ -run TestTwoWaySync`, on the test server:
  - 500 cards import once, and a list with no status gets one;
  - an outside change arrives once and is not pushed back;
  - our change reaches the card once, and its echo is dropped;
  - both sides changed, ours later: ours is kept and pushed back, and theirs logged;
  - both sides changed, theirs later: theirs is kept, ours logged, and the retried push sends nothing;
  - a task made here gets a card in its status's list.

## Built in forge 30i

The Trello adapter, `tasks.trello` (`features/tasks/tracker/trello`): `tasks.tracker@1` on Trello's REST API v1 with an API key and token (secrets, no OAuth yet), polling for changes.
- **Mapping:**
  - Board → board, list → status, card → task.
  - A card's members, labels, due and start map directly; its first checklist (named *Checklist*) holds the checklist items.
  - Comments are `commentCard` actions.
  - `pos` is the card's position.
- **What Trello lacks, the type makes:**
  - A card's *version* and `updatedAt` are its `dateLastActivity`. A write given a version reads the card first and refuses with `conflict` when it moved on (a read then a write, not atomic).
  - `card.create` and `comment.create` keys are kept in the text as a hidden Markdown reference line (`[axiom-task]: #<key>`, `[axiom-comment]: #<key>`) which a create looks for first; reads strip it and give it back as `key`.
  - Paging uses Trello's `limit` and `before` (card ids sort by creation), so the pages hold every card once.
- **Changes:** `Watch` polls each open board's actions since its last seen action id (`filter` on card, comment and checklist actions), at the settings' `pollSeconds` (20). The event id is the action id, the version the action's date. A board seen first starts at its newest action. Webhooks replace polling with 26b.
- **Errors:** 401 and 403 are `auth`, a malformed id (`invalid id`) and 404 `notFound`, 429 `rateLimited` with `retryAfter` (10 s, Trello's window, or Retry-After).
- **Tests:**
  - `go test ./features/tasks/tracker/trello` passes the suite against `testdata/contract.json`, a cassette written from Trello's API reference through `trellosim` (a small in-memory Trello, in `trello/trellosim`; `TRELLO_CASSETTE=write` writes it again, byte for byte the same).
  - It also checks `Watch` with the suite's events and a move made in Trello, the errors, and the checklist and key lookup from a second session.
  - `go test ./features/tasks -run TestTrelloSync` is the two-way sync of 30h with a 20-card board: the import, a card moved and renamed in Trello, a task moved and renamed here.
- **Sync fix** (found by this test): a push skipped a task whose last writer was the sync, so a rename then a move before the first push wrote back lost the move. The sync now keeps `outside.synced {title, description, due, list}`, what both sides held when it last wrote, and a push or pull tells a change here by what differs from it. `TestTwoWaySync` has the case.
- **Deferred until Dec 15:** recording the cassette from a real board (`TRACKER_RECORD=1` with `TRELLO_KEY`, `TRELLO_TOKEN`, `TRELLO_BOARD`).
- **Not built yet:** OAuth sign-in (26a), webhooks (26b), mapping Trello members to users by email (as the sync's open gap), labels and comments in the sync.


## Built in forge 30j

The Asana adapter, `tasks.asana` (`features/tasks/tracker/asana`): `tasks.tracker@1` on Asana's REST API 1.0 with a personal access token (a secret; the optional `workspace` setting names the workspace, else the token's first), polling for changes.
- **Mapping:**
  - Project → board, section → list, task → card, tag → label (the workspace's tags).
  - The checklist is the task's **subtasks** (the plan said "subtasks → parent task"; the contract has no parent, so subtasks are the checklist and are not cards of their own).
  - Only the **first assignee** syncs (Asana has one); extra assignees here are dropped on push.
  - Descriptions are plain `notes`; due and start are dates (`due_on`, `start_on`), so a time of day is dropped.
  - Archived is *completed*: `card.list` leaves completed tasks out unless `archived` is asked for, and `card.archive` completes the task.
  - A position is the task's place in the project's order times 1024; `card.move` with a position puts the task before the section's first task past it (`sections/<gid>/addTask` with `insert_before` or `insert_after`).
- **What Asana lacks, the type makes:**
  - A card's *version* and `updatedAt` are the task's `modified_at`; a write given a version reads the task first and refuses with `conflict` when it moved on.
  - A card's key is the task's `external.gid`, set at creation; a create looks through the project's tasks (completed too) for it before making another.
  - A comment's key is a last line of its text, `[axiom-comment]: #<key>`, which Asana **shows** (it has no hidden text); reads strip it. System stories are not comments.
  - Paging is Asana's `limit` and `offset`; `card.list`'s cursor is `<index>:<offset>` so positions run on across pages.
- **Changes:** `Watch` reads each open project's `/events` stream; the cursor holds each project's sync token. A project seen first starts from now. A token Asana no longer knows (412, which carries a new one) is a **resync**: every task is reported as `card.changed` with the id `rs-<gid>-<version>`, so nothing missed stays missed. Event ids (`ev-<token>-<n>`) hold only letters, digits, `-` and `_`, since they become job ids and subjects. Only the last event of a batch carries the new token as its cursor.
- **Errors:** 401 and 403 are `auth`, `Not a recognized ID` (a 400) and 404 `notFound`, 429 `rateLimited` with Asana's `Retry-After` (30 s when missing).
- **Tests:**
  - `go test ./features/tasks/tracker/asana` passes the suite against `testdata/contract.json`, a cassette written from Asana's API reference through `asanasim` (`asana/asanasim`; `ASANA_CASSETTE=write` writes it again, byte for byte the same).
  - It also checks `Watch` with the suite's events, a change made in Asana and the resync after `Expire()`, the errors, and subtasks, tags, assignee, dates, positions and key lookup from a second session.
  - `go test ./features/tasks -run TestAsanaSync` is the two-way sync of 30h with a 20-task project.
- **Deferred until Dec 15:** recording the cassette from a real project (`TRACKER_RECORD=1` with `ASANA_TOKEN`, `ASANA_PROJECT`).
- **Not built yet:** OAuth sign-in (26a), webhooks (26b), mapping Asana users to users by email, labels and comments in the sync, rich-text notes, custom fields.

## Built in forge 30o (Linear)

The Linear adapter, `tasks.linear` (`features/tasks/tracker/linear`): `tasks.tracker@1` on Linear's GraphQL API with a personal API key (a secret), polling for changes. Jira is the other half of 30o (next section).
- **Mapping:** team → board, workflow state → list, issue → card, team label → label, comment → comment. A position is the issue's `sortOrder`. Archived is `archivedAt`: `card.list` leaves archived issues out unless asked for them.
- **What Linear lacks:** it has no start date and no checklist on an issue, so both are dropped (a checklist is returned empty and ignored on write); only the first assignee syncs; the due date is a date (a time of day is dropped).
- **What Linear lets us make:**
  - A client may choose an entity's id on create, so `card.create` and `comment.create` use a UUID derived from the key (`uuidFor`): a retry, or a second session, finds the entity it made. The key is also kept in the text as a hidden Markdown reference line (`[axiom-task]: #<key>`, `[axiom-comment]: #<key>`) so reads give it back.
  - A card's version and `updatedAt` are the issue's `updatedAt`; a versioned write reads the issue first and refuses with `conflict` when it moved on.
- **Changes:** `Watch` reads each team's issues updated since the cursor (`updatedAt` filter, archived included) and its comments created since, and reports them oldest first; the cursor holds both newest stamps per team. A team seen first starts at its newest issue and comment. Event ids are `is-<issue>-<updatedAt>` and `cm-<comment>` (letters, digits, `-`, `_`). Webhooks replace polling with 26b.
- **Errors:** Linear answers errors in a `{errors}` body (HTTP 200, 400 or 429) with `extensions.type`: authentication is `auth`, rate limiting `rateLimited` (60 s, or Retry-After), "not found" and an id that is not a UUID `notFound`, "already exists" `conflict`.
- **Tests:**
  - `go test ./features/tasks/tracker/linear` passes the suite against `testdata/contract.json`, a cassette written through `linearsim` (`linear/linearsim`; `LINEAR_CASSETTE=write` writes it again, byte for byte the same). The simulator dispatches on the request's `operationName` and variables and does not parse the query text, so a malformed query is found only by a real recording.
  - It also checks `Watch` with the suite's events and a change made in Linear, the errors, and assignee, labels, due date and key lookup from a second session.
  - `go test ./features/tasks -run TestLinearSync` is the two-way sync of 30h with a 20-issue team.
- **Deferred until Dec 15:** recording the cassette from a real workspace (`TRACKER_RECORD=1` with `LINEAR_API_KEY`, `LINEAR_TEAM`).
- **Not built yet:** OAuth sign-in (26a), webhooks (26b), mapping Linear users to users by email, checklists as sub-issues, labels and comments in the sync.

## Built in forge 30o (Jira)

The Jira adapter, `tasks.jira` (`features/tasks/tracker/jira`): `tasks.tracker@1` on Jira Cloud's REST API v2 with an account email and an API token (a secret, Basic auth), polling with JQL. Settings: `site`, `email`, `apiToken`, optional `issueType` (Task) and `pollSeconds` (20).
- **Mapping:** project (by key) → board, workflow status → list (the union of the project's statuses, position by their order), issue → card (id is Jira's numeric id), label → label (without our `axiom-` labels), assignable user → member, comment → comment. A card's version and `updatedAt` are the issue's `updated`, as RFC 3339 UTC.
- **Moves go through transitions:** Jira has no "set status". `card.update` and `card.archive` look up the issue's transitions and use the one that reaches the list (archived is the first reaching a Done-category status); none available is `invalid`. A create makes the issue and then transitions it. Positions are ignored (Jira ranks are not part of v2), and the card list leaves Done-category issues out unless archived is asked for.
- **Keys:** the key is kept as the label `axiom-<key>` on the issue, so a create looks `labels = "axiom-<key>"` up first and a retry or another session finds it. Comments carry a visible `[axiom-comment]: #<key>` last line.
- **What Jira lacks:** no start date or checklist (dropped); only the first assignee syncs; due is a date.
- **Changes:** `Watch` runs `updated >= <cursor − 24 h>` per project (JQL has minute resolution) and filters client-side against the cursor; event ids are `is-<id>-<updated>` and `cm-<comment>`.
- **Errors:** 401/403 `auth`, 404 `notFound`, 400 `invalid`, 409 `conflict`, 429 `rateLimited` with Retry-After (30 s when missing). Jira's `errorMessages` and `errors` bodies are folded into the message.
- **Tests:** `go test ./features/tasks/tracker/jira` passes the suite against `testdata/contract.json`, a cassette written through `jirasim` (written from Jira's REST reference; `JIRA_CASSETTE=write` regenerates it identically), plus `Watch`, errors and fields, and key lookup from a second session. `go test ./features/tasks -run TestJiraSync` is the 30h sync.
- **Deferred until Dec 15:** recording from a real site (`TRACKER_RECORD=1` with `JIRA_SITE`, `JIRA_EMAIL`, `JIRA_API_TOKEN`, `JIRA_PROJECT`).
- **Not built yet:** OAuth (26a), webhooks (26b), sprints and boards of Jira Software, issue types per list, mapping users by email.

## Built in forge 30k (repeating tasks)

A task repeats from an RFC 5545 rule. Calendar view (the tasks shown by due date) is Forge's (`TaskboardApp.md`).
- **Fields:** `taskItem` has `recurrence` (the RRULE, set by `tasks.task.create` and `tasks.task.update`) and `series` (the first task of the series, set only by the app when it makes the next one).
- **Completing makes the next:** the trigger `tasks-onCompleted` enqueues the job `tasks-nextOccurrence` when a task with a rule gets a completion time it did not have, one at a time per series. The job expands the rule from the completed task's due date (or start date) with *Expand recurrence* over three years, takes the first date after it and makes the next task with `tasks.task.create` as the app: the same title, description (as plain text), assignees, priority, labels and parent, in the project's first to-do status, with a start date kept as far before its due date as before.
- **Once:** the new task's id is `rc<series>x<yyyymmdd>`, so a second job for the same completion, or completing the task again, is refused as "already a task" and makes nothing.
- **Rules:** the rule is expanded from each completed task's date, so a monthly rule on the 31st goes from January to March. `COUNT` is one fewer on each next task and ends the series at 0; `UNTIL` ends it when no later date remains.
- **Tests:** `go test ./features/tasks -run TestRecurrence`: a weekly task makes next week's once (also when completed twice), the 31st skips February, a count of two makes one more.
- **Not built yet:** moving a series' later tasks when one is changed ("this and following"), exceptions and extra dates, a time of day or time zone (a task's dates are days).

## Built in forge 30l (notifications)

People are told through the notification centre (26e) by two triggers of the `tasks` app, which send as the app with *Notify* and a key, so a retried or edited record notifies once:
- `tasks-onComment` (a `taskComment` made): each person in `mentions` but its author, key `tasks:<comment>:mention`, linking `workbench:taskItem/<task>`.
- `tasks-onAssigned` (a `taskItem` made or changed): each person newly in `assignees` except whoever made the change, key `tasks:<task>:assigned`; for a task an agent proposed (`state` proposed), the title says a proposed task is waiting and the body names the proposer, key `tasks:<task>:proposal`.
- **Tests:** `go test ./features/tasks -run TestNotify`: a mention and an assignment notify once; a later edit of the comment and of the task notifies nobody again; the maker is never told of their own change.
- **Not built yet:** each person's choice of which of these they want (a trigger runs as the app and cannot read another person's user-scope setting), the due-today reminder (needs a schedule), and notifying an agent's assignment by the agent's name beyond the proposal body.

## Changed in forge 30f (accept into another project)
`tasks.task.accept {project?}`: with a `project`, the accepted proposal moves there, into its first to-do status, last (through *Move record*, since a position is only set by moving), with its labels cleared (they belong to the old project); without it, it stays in its project as before. A project the person may not see is refused. Later parts: an accept card that offers a choice of projects passes `project`; the person needs the Tasks role on both projects.

## Built in forge 46a (what the planner needs)
Built 2026-12-08, the first part of the AI planner (forge iteration 46). `taskItem` gains `estimateMinutes`, `minChunkMinutes` (the shortest block; 30 when left out, 0 keeps it whole), `deadlineKind` (`soft`, the default, or `hard`, against `due`), `autoSchedule` (`project`, the default, `on` or `off`: `project` follows the project's `autoSchedule`, so a project's switch reaches only tasks that left it to the project), `hours` (`work` when left out, `any`, or a named window of the assignee's planner profile), `blockedBy` (tasks that must be done first, indexed `byBlocker`) and `spentMinutes` (for time tracking, taken off the estimate); `tasksProject` gains `autoSchedule` and `priorityWeight` (1 to 5, 3 when left out). A task with `start` is not planned before it.

Commands: `tasks.task.setPlanning` (only the fields given; null clears one), `tasks.task.block {by}` (refused with `blocked_cycle`, naming each task of the cycle, when `by` already waits for the target directly or through others; a blocker the caller may not read is no task to them; blocking by one already listed changes nothing) and `tasks.task.unblock {by}`, and `tasks.project.setPlanning {autoSchedule, priorityWeight}` (the project's administrators). The cycle check is Foundation's *Follow relation* node (`records.follow`, `Records.md` › *Changed in forge 46a*). Tools: `tasks.setPlanning` (with `clear`, giving back the fields as they were so the chat can put them back: record commands are not ops, so a chat round's *Undo changes* does not reach them) and `tasks.block` (with `unblock`). Test: `go test ./features/tasks -run TestPlanningFields`.

## Changed in forge 46e (estimates)
Built 2026-12-08. `fn-tasks-estimate` (tool `tasks.estimate {task}`) asks the model, through *Ask model* with a JSON schema, for a task's `estimateMinutes`, `minChunkMinutes` and priority with a one-line why, from its title, description, checklist and the project's finished tasks; minutes are rounded to 15 and kept between 15 and 2400. The tenant setting `estimates` (`off`, the default; `suggest`; `accept`) decides what the trigger `onEstimate` does when a task is made without an estimate: `suggest` stores the answer in the task's `suggestedPlanning` (`{estimateMinutes, minChunkMinutes, priority, why, at}`), which `tasks.task.answerEstimate {accept}` sets on the task (priority only when it has none) or dismisses, clearing it either way; `accept` sets it with `tasks.task.setPlanning` at once. Tasks proposed from mail or a channel (30f) get one the same way once accepted. Test: `go test ./features/tasks` and forge's `go test ./features/starter/calendar -run TestEstimates`.

## Changed in forge 46f (asking someone to take a task)
Built 2026-12-08. Nobody is assigned a task without saying yes: `tasks.task.proposeAssignee {user, from?, why?}` (anyone who may change the task) keeps the ask on the task as `proposedAssignee` (`{user, by, from, why, at}`) and `proposedTo` (the user id, for finding one's asks), refusing someone already assigned, a `from` who is not, or a done task; `tasks.task.answerAssignee {accept}`, only by the person asked, makes them an assignee in place of `from` (or beside the others) or declines, clearing the ask either way. The trigger `onAssigneeProposed` notifies the person asked once per ask (kind `assignProposal`, key `tasks:<task>:<person>:asked:<at>`), and the tool `tasks.proposeAssignee` sends the command. Test: forge's `go test ./features/starter/calendar -run TestTeamPlanning`.

## Changed in forge 47b (rescheduling and milestones)
`taskItem.milestone` (bool, set by `tasks.task.update`) marks a milestone, drawn as a diamond at its due date. `tasks.task.reschedule {start?, due?, alone?}` (`cmd-tasks-task-reschedule`) is what a timeline drag sends. It moves the task, then shifts every task waiting on it later by the same number of working days. "Waiting on it" means blocked by it through `blockedBy`, directly or through other tasks, up to 30 steps. All the writes commit in one batch. Moving a task earlier moves only that task, and `alone` moves only that task too. If a task with a hard deadline would get a new due date, the command is refused with `deadline_conflict`, naming each such task. Test: `go test ./features/tasks -run TestReschedule`.

## Changed in forge 47b-2 (the critical path and the portfolio)
- **`tasks.criticalPath {project}`** (live query, `qry-tasks-criticalPath`): the chain of tasks that sets when the project's latest milestone finishes (its latest task when it has no milestone). From that goal it walks back through `blockedBy`, each step to the blocker that ends last, and gives `{target, end, tasks, titles}` with the goal first. Tasks without a start or due are left out, and a loop in the blockers stops the walk. It is a query rather than a function graph, so the Timeline tab follows it as tasks move (a Query graph cannot call another graph).
- **`tasks.portfolio`** (live query): every project the viewer may read as timeline rows. Each project has a bar `project_<id>` from its first task's start to its last task's due, plus its milestones, all with `group` set to the project's name. It also gives `projects`, with each project's task and done counts.
- Both queries take no `record.read` action and read with *Query*'s `quiet`. A page that holds them, such as a project's page, still opens for someone who may not read tasks (they get an empty answer). An app query marked `record.read` refuses such a person outright through the app's reach.
- The server-driven UI's icons gain `view_timeline`.
- Test: `go test ./features/tasks -run TestCriticalPathAndPortfolio`.

## Changed in forge 47e (the reschedule tool)
Built 2026-12-09. The `tasks.reschedule {task, start?, due?, alone?}` tool (graph `fn-tasks-reschedule`, write) sends `tasks.task.reschedule` as the caller, so a chat or agent moves a task and shifts the tasks waiting on it by the same working days in one change; it keeps to an agent run's `reach`, as `tasks.block` does, and a hard deadline's refusal comes back as the tool's error. Test: forge's golden test `timeline-workload-timer`.

## Changed in forge 68n-1 (feedback)
Built 2026-12-22, for posts of a Nexus space that become tasks (`Nexus.md` › *Changed in forge 68n-1*). `tasksProject.purpose` is `work` (the default) or `feedback`, taken by `tasks.project.create`. `taskItem` gains `kind` (`bug`, `idea`, `question`; empty for other tasks), taken by `tasks.task.create` and `tasks.task.update`, and `posts` (`[{link, title, at}]`) with `reports`, how many there are. Those two change only by `tasks.task.linkPost {link, title}` and `tasks.task.unlinkPost {link}`, which only the app sends, after checking that the person may change the task; linking the same post again changes nothing.

**Tickets are linked the same way** (forge 60e-3, 2026-12-31): a person who may change the task sends `linkPost` and `unlinkPost` themselves when the link is a support ticket's (`workbench:supTicket/…`); every other link stays the app's. So `reports` counts posts and tickets, and whatever shows `posts` looks at the link to say which one it is.

## Changed in forge 099-094, 099-095 and 099-096: guests, the person's day, milestones
- **A guest changes a task's status and nothing else of it**: the `guest` role's row rule on `taskItem` lets `status`, `rank` and `completedAt` change (`Records.md` › *Changed in forge 099-094*). It holds for every command and for `record.update`, so a new command needs no check of its own.
- **`tasks.myDay`** works out today in the zone of the person's profile (`peopleProfile`, UTC without one) and runs again at their midnight.
- **The `tasks.update` tool** takes `milestone`.

## Changed in forge 099-098: planning, parts and clearing a field
- **`tasks.task.update`** also takes `estimateMinutes` (whole minutes, 0 to 100000), `deadlineKind` (`hard` or `soft`), `attachments` (files the caller uploaded) and `parent`. A parent is another task of the same project that the caller may read, never the task itself or one of its parts, directly or through others (*Follow relation* over `parent`).
- **`null` clears** `due`, `start`, `kind`, `recurrence`, `parent`, `estimateMinutes` and `deadlineKind`. Before, it was left out as if the field had not been named, so a due date taken away on a page came back.
- **The `tasks.update` tool** takes `parent`; estimates and deadlines stay with `tasks.setPlanning`.
- **`tasksProject.defaultView`** may be `timeline`.

**Two field names** (2026-12-28): `parent` is named *Part of* and `estimateMinutes` *Estimate (minutes)*, the words the task's page already used, so a form or a table that takes a field's name says the same. The ids are unchanged.

## Changed in forge 61d: done is not out
A task that is done may not have reached the people it is for: a fix is finished, and released a week later. `taskItem` has `outAt` (*Out since*) and `outIn` (*Out in*, such as 0.5.3, at most 60 characters).
- **`tasks.task.markOut {version?}`** marks a done task as out, and marking it again says it went out again, now. **`tasks.task.markNotOut`** takes that back; the task stays done.
- **`tasks.project.markOut {tasks?, version?}`** marks many of a project's in one commit, 500 at most: those named, or all that are done and not out. **`tasks.project.markNotOut {tasks}`** takes marks off, which a page's *Undo* sends. Their action is `entity:taskItem.update` and each task is checked by the row rules, so members may and guests may not.
- **Opening a task again takes the mark off** (`task.move`, `task.update`), a guest's doing so too: their row rule lets `outAt` and `outIn` change only together with `completedAt`.
- Follow-up plans go on by it ([FollowUps.md](FollowUps.md)). A connected board is told nothing of it.

Test: `TestTasksAreOut`.

**`tasks.list`** (forge 61e) says of each task whether it is `done`, and `outAt` and `outIn`.

## Changed in forge 57a: a project's own fields

A task takes fields people add to its project ([Records.md › Fields people add](Records.md#built-in-forge-57a-fields-people-add)), up to 60 in each. A project's admins add, change and remove them, and a Tasks manager in every project (`entity:tasksProject.define`). Members fill them in; a guest, who may change only a task's status, reads them. One field may be used in several projects. Nobody is told of the fields of a project they cannot see. Test: `TestAProjectsOwnFields`.

## Built in forge 30p: putting away, copies, templates, imports and many at once

**Putting away.** Fields: `tasksProject.archived`, `archivedAt`, `deleting`; `taskItem.archivedAt`, `stateBefore`, `withProject`. A task that is archived has the `state` `archived`, which every list, plan and reminder already leaves out.
- `tasks.project.archiveTasks {tasks}` and `restoreTasks {tasks}` (up to 500, whoever may change tasks), `deleteTasks {tasks}` (up to 100, the project's administrators). A restored task has the state it had before.
- `tasks.project.archive`, `restore` and `delete` are the project administrators'. The project changes at once, and its tasks follow in the job `tasks-sweepProject` (trigger `onProjectPutAway`), which sends the app's own `tasks.project.sweep` until none is left. `withProject` marks the tasks archived with their project, so restoring it leaves those archived before as they are. A task cannot be made in an archived project.
- `tasks.status.remove {to}` moves a status's tasks to another and removes it. The last status that is done and the last that is not are refused, since completing and reopening a task look for them.

**What deleting does.** A task goes with its comments, checklist and links; a task that was part of it or waited for it stays, without the link. A project goes with its tasks, statuses, labels and members. **Time logged stays**, since somebody may be paid for it, and so do cards in a connected tracker, which are not Axiom's to delete.

**Many tasks at once.** `tasks.project.changeTasks {tasks, set}` sets status, assignees, due, start, priority, milestone and labels on up to 500 tasks in one command, one entry in Activity; a `null` clears a date.

**Copies and templates.** `tasks.project.copy {name, from | starter, description, start, template, people, assignees}`, sent to a new project's id, makes the project with `copying` set; the job `tasks-fillProject` fills it, a hundred tasks a time, by `tasks.project.fill`, with ids made of the new project's and the old task's, so a repeated job makes nothing twice. A copy starts in the first status, without comments, files or logged time; its dates move by whole days from the first date to `start`. `starter` is `launch`, `client`, `event` or `campaign`, written in the command's graph. A template is a project with `template` set and its tasks in the state `template`; it is renamed, changed and deleted like any project.

**Importing.** `tasks.project.importTasks {batch, rows}` makes up to 200 tasks with the ids `<batch>-<n>`, so sending the rows again changes nothing. A status the project lacks is made if the sender administers the project, and else its tasks go in the first one; labels are made. Nobody is notified. Reading the file is *Parse CSV*, which takes Excel files ([Records.md](Records.md)).

Tests: `go test ./features/tasks -run 'WayOut|Many|Copied|Imported'`.

## Changed in forge 57d: a project's own columns

`taskItem` takes fields that a project's administrators add (`own: {by: "project"}`, [Records.md](Records.md)). `tasks.task.update` and `tasks.project.changeTasks` take them by their ids (`own_…`, as `entity.own` lists them) beside the other fields, and a null clears one. An id that no column has is refused by the record. One of another project's is kept and shown nowhere: the commands do not read the entity type.

## Changed in forge 57e: own columns at work

- `tasks.task.create` and `tasks.project.importTasks` take `own_…` keys too, as the update does.
- **A copy, and a project made from a template**, has the source's columns (`tasks-fillProject` sends `entity.own.useFields` before the first tasks) and what was filled in: dates move with the others, people come along only when the copy takes the people, and a removed column stays behind.
- **A deleted project** gives up its columns first (`tasks-sweepProject`). One that no other project uses is then removed, with its values kept.
- **The chat's tools** go by the names people see. `tasks.list` gives each project's `columns` (name, type, description, choices) and each task's, by name; `tasks.create` and `tasks.update` take `columns: {name: value}`, a choice by its name and null to empty one. `fn-tasks-columnValues` turns names into ids, and a name or choice that does not exist is refused with those that do.
- Tests: `tasks/own_test.go` (`TestAProjectsOwnFields`, `TestAProjectsOwnFieldsAreCopied`).

## Changed in forge 77h-3: pictures in a comment

`taskComment.pictures` is a list of files shown under the comment. Whoever may read the comment may open them, as with any record's files. `liveclient.Client.Upload` keeps a file for an entity type's file fields and gives the reference a command then sets.

## Changed in forge 77i: a task a program works on
`taskItem` has `shownBy` (the connected program that shows its work in the task, such as Claude), `shownState` (what it last said of it) and `shownAt` (when), with the index `byShown`. The tool that shows the work sets them each time, so a page can list what programs are doing now and say how long each has been quiet. Empty for every other task.

## Changed in forge 77j: only administrators start tasks

- **`tasksProject.adminsStart`** (*Only admins start tasks*, off by default): only the project's administrators, and a Tasks manager, take a task out of a status of the category To do. For everybody else `tasks.task.move`, `.update`, `.complete` and `.create`, `tasks.project.changeTasks` and `.importTasks` are refused, with the reason. An agent never may, whatever its role. The app itself may, so that a tracker stays in step. So may another application with the right to change tasks, which need not be able to read projects: these commands read the project quietly. What is started goes on as before, and may be put back. `tasks.project.copy` keeps it.
- **It is a rule of these commands**, not of the record: `record.update` by someone who may change the task still sets its status. A new command that changes a task's status must ask the same (the node `held` in each).
- **`tasks.project.addPlanning`** (the target a project) adds the statuses *Planning* and *Planned*, both To do, before the first status that is not to do, and leaves out one that is there. `tasks.status.remove` takes one away.
- Test: `start_test.go`.

## Changed in forge 77h-5: work that goes quiet

**`tasksProject.quietAfter`** (*Say when work goes quiet, after minutes*, empty by default) is after how many minutes without a change a task in a status of the category Doing counts as quiet. It is a wish a view keeps to: the library sends nothing and changes nothing. A change is one of the task, its steps or its comments. `tasks.project.copy` keeps it. Tasks' board shows it (Forge `TaskboardApp.md`).

## Changed in forge 099-169: statuses in another order

**`tasks.status.move {after?, before?}`** (the target a status) puts it right after another of its project, or, with `after` empty, right before one. The one on its other side is found by the command, so whatever was added there meanwhile stays outside. It needs `entity:tasksStatus.update`, which a project's administrators and a Tasks manager have. The order is the board's columns'; it also says which status is the first that is to do, where a new task goes, and the first that is done, where a completed one does. Test: `TestStatusesAreReordered`.
