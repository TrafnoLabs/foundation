# Live: the multi-user CQRS core

The live core is what every multi-user editor and application stands on. Objects change only by **commands**, which commit **events** to NATS JetStream. **Projectors** fold the events into KV buckets, and **queries** read those buckets. Every query is a **subscription**: it sends a snapshot, then changes. **Presence** shows who is in an object. A browser window holds **one WebSocket**, `/api/v1/live`, and everything above is multiplexed over it, along with UI sessions ([ServerUI.md](ServerUI.md)), collaboration rooms ([MarkdownEditor.md](MarkdownEditor.md)), chat's streams and configuration's change events.

It was designed in Forge's plans ([forge/documentation/plans/Architecture.md › Multi-user and CQRS](../../forge/documentation/plans/Architecture.md#multi-user-and-cqrs)) and built as Forge's iteration 1.

## Built in slice 13

### Decisions
Answered before building, in [forge 001-ServerUI.md](../../forge/documentation/plans/archive/001-ServerUI.md#todo):
- **A stream per area** (question 5). The streams are `EVT_<tenant>_def` (definitions), `EVT_<tenant>_rec` (records) and `EVT_<tenant>_app_<appId>` (an app's own aggregates). Each is made the first time its area is used.
- **Events are kept forever**, on every stream (question 6). Retention comes once real volumes are known.
- **Yjs rooms ride the live connection** (question 8): a room is a channel on it, and its own WebSocket route is gone.
- **Chat and configuration moved off SSE** (question 9): chat's two streams are live **calls**, and configuration's change events are the `config.changes` query. The Log Explorer's tail stays on SSE.

Decided while building:
- **Sequences are per stream.** A position is a map from stream to sequence (`live.Position`), and an ack names its stream. A subscription resumed with `after` gets a fresh snapshot, not a replay of changes.
- **Commands on one target are decided one at a time in each process.** Before deciding, the bus waits up to 2 seconds for the projection to reflect the target's last commit, so a command reads its predecessor's state. Committing still uses JetStream's *expected last subject sequence* over the target's subjects (`evt.<t>.<area>.<type>.<id>.*`). On a conflict (another instance, or a projection behind after a restart) it waits for the projection to catch up and decides again, three times at most, then fails with `409 conflict`.
- **Duplicates are dropped by command id** (`Nats-Msg-Id`, a 10-minute window). A resent command that was already committed is acknowledged with its original sequence and `duplicate: true`. A resent command whose Decide finds nothing to change commits nothing and is acknowledged with the current sequence.
- **A command's several events are chained, not atomic.** Each expects the previous one's sequence. *Replaced in slice 22* by atomic batches ([Built in slice 22](#built-in-slice-22)).
- **Projections are idempotent.** Each value is stored as `{stream, seq, value}`, and an event whose sequence is not above the stored one is skipped. A deleted value keeps its sequence. Projectors run as durable consumers with `MaxAckPending: 1`, so events fold strictly in order. A projector starts the first time its bucket is used in a tenant. One that nothing reads as its events come falls behind after a restart until someone does, so the operation log (`ops.log`) is started with the server in every tenant that has one (`Projections.Resume`, wired in `features/wiring/opslog.go`, forge 099-060).
- **Who is present comes from a query**, `live.presence`, not from a dedicated `presence {object, users}` frame as the plan drew it, so it resumes like every other subscription. Expired keys send no update, so the query also prunes entries older than the time to live.
- **Calls** are the one transport for request-and-stream work: `call {id, call, args}` → `event {id, event, data}`… → `end {id, code}`, and `cancel {id}`. Chat's `ai.chat.stream` and `conversation.send` are calls.
- **Extensions** own their frames. A `live.extension` contribution names frame types and gets each connection's frames of those types. UI sessions (`ui.*`) and collaboration rooms (`collab.*`) are extensions, so `live` depends on neither.
- **The handshake.** The route sits under `rest.RequireUser`, so a browser whose session expired gets 401 and cannot open the socket. A refused handshake looks like a server that is down, so the browser makes one authenticated REST request (`GET /authz/me`). A 401 there refreshes the session through the shared client, and a server that is down leaves the session alone.

### Backend
- **`features/live`** holds the types and points:
  - `live.command`: `live.Command`, with `Decide(Decision) → events | problems`, its args schema, its area, target type and projection, and its authz action;
  - `live.projector`: `live.Projector`, which folds `live.Fold{Key, State, Event}`;
  - `live.query`: `live.Query`, run as `Run(live.Feed)`. The helpers `live.ValueOf` (one key) and `live.ListOf` (the keys matching a pattern) build most queries;
  - `live.call` and `live.extension`.

  Subjects are `evt.<tenant>.<area>.<type>.<id>.<event>`, and a target's projection key is `<type>.<id>`. The `live.Store` interface (`Get`, `Watch`) is what queries read.
- **`live/natsd`** starts the embedded server: JetStream in `<data-dir>/nats`, no listener (or `Listen` for other processes), and an in-process connection. `--nats-url` (or `$FOUNDATION_NATS_URL`) uses an external server instead. `natsd.StartTest(t)` gives a test its own server in a temporary directory. `serve` starts NATS after the databases, and drains it after the HTTP server has shut down. Starting it may take up to `natsd.StartLimit` (5 minutes), since NATS builds its indexes again after an unclean stop; when NATS gives up, `Start` fails at once with NATS's own reason.
- **`live/project`** (`project.Projections`) does the following:
  - makes streams (`Duplicates` 10 minutes, `AllowDirect`, no age limit) and buckets (`PRJ_<tenant>_<projector>`);
  - runs the projectors;
  - implements `live.Store`: `Watch` sends the current values, then `nil`, then each change;
  - provides `WaitFor(key, seq, timeout)`, which waits until a value reflects a sequence (read-your-writes for the bus).
- **`live/bus`** (`bus.Bus.Execute`): finds the command, checks its id, target and `authz` action, checks its args with `tools.CheckArgs`, then decides and commits as above. A rejection is 422 `command_rejected` with `problems [{path, message, fix}]`.
- **`live/subscribe`** (`subscribe.Subscriptions`): `Open` checks the query's action and params and runs its feed until the context ends, and `Once` is a one-time read.
- **`live/presence`**: the `presence_<tenant>` bucket (memory storage, keys live 30 seconds; NATS loses it when it restarts, so each process looks for the bucket every 10 seconds, makes it again and moves its open watches to the new one, forge 099-036), `Set` and `Clear`, and the `live.presence` query (`{object: "<type>.<id>"}`). It returns a list of `{connection, userId, name, color, state, at}`, and a user's colour is picked by their id.
- **`services/liveservice`** and **`rest/livehandlers`**: `GET /api/v1/live` upgrades with `coder/websocket`, and `Serve` runs one connection.
  - Text frames are JSON with a `type`; binary frames are a 4-byte channel and a payload.
  - Commands from one connection are decided in order, by a goroutine of their own.
  - Presence is refreshed every 10 seconds and cleared first when the connection ends, before its extensions close; a refresh under way never puts back what was cleared (forge 099-061).
  - The server pings each connection every 20 seconds and ends one that has not answered within a minute, so a computer that went to sleep or lost its network is present for about 80 seconds more, not for as long as a proxy keeps its socket (forge 099-061). A `liveservice.Socket` that can ask is a `Pinger`.
  - A client too slow for its 4096-frame queue is dropped and reconnects.
  - Each frame that causes work may carry a `trace`, which its work logs under.
- **`live/settings`**: the `live` section (System › Live connection) holds `maxSubscriptions` per connection (500).
- **`live/tools`** (`livetools.Contribute`, after every feature's commands): `live.listCommands`, `live.listQueries`, `live.query` (a one-time read), and one tool per command with effect `write`, input `{target, args}`.

### The frames
| Direction | Frame |
|---|---|
| ← | `hello {connection, userId, color}` first |
| → | `command {id, command, target, args, request, trace}` |
| ← | `ack {id, stream, seq, duplicate?}` / `rejected {id, code, message, errorCode, problems}` |
| → | `subscribe {sub, query, params, after?}` / `unsubscribe {sub}` |
| ← | `snapshot {sub, pos, data}` / `change {sub, pos, delta {op: replace\|upsert\|remove, key, value}}` / `subError {sub, code, message}` |
| → | `presence {object, state}` or `{object, leave: true}` |
| → | `call {id, call, args}` / `cancel {id}` |
| ← | `event {id, event, data}` / `end {id, code, message?, errorCode?}` |
| ↔ | `ping` / `pong` (the browser pings every 20 s and reconnects after 30 s without an answer) |
| → | `ui.open`, `ui.event`, `ui.close` ([ServerUI.md](ServerUI.md)) |
| ← | `ui.tree`, `ui.patch`, `ui.error` |
| → | `collab.join {channel, fileId}`, `collab.leave {channel}`; binary frames on the channel ([MarkdownEditor.md](MarkdownEditor.md)) |
| ← | `collab.closed {channel, code, message}` |

### Browser
- **`src/live/LiveConnection.ts`**: `live`, the window's connection, opened on first use.
  - It reconnects with backoff (0.5 to 15 seconds, at once when the browser comes back online). It then resends unacknowledged commands, resubscribes each query `after` its position, sends its presence again, and calls `onReopen` listeners (UI sessions, rooms).
  - Its API:
    - `isMine(connection)`: whether a connection in a presence list is this window's, now or before a reload (`ownConnections.ts`: the page leaves its connections' ids in `sessionStorage` as it goes and the next one takes them out at once, so a duplicated tab gets none; forge 099-061);
    - `command(command, target, args)` → `Promise<Ack>`, rejecting with `CommandRejected` (a `ServiceError` with `problems`);
    - `subscribe(query, params, handlers)` → unsubscribe;
    - `setPresence(object, state | undefined)`;
    - `call(call, args, onEvent, signal)`;
    - `on(type, listener)` for extension frames;
    - `openChannel(onMessage)` for binary channels;
    - `send(frame)`;
    - `getStatus`, `onStatus` and `getHello`.
- **Hooks** (`src/live/index.ts`):
  - `useQuery(query, params)` → `{data, pos, loading, error}`;
  - `useCommand()` → `{send, pending(pos)}`, the commands not yet reflected at a position, to lay over a query's data;
  - `usePresence(object, state)` → `{all, others, me}`;
  - `PresenceAvatars` (one avatar per user in their colour, a count of their windows in the tooltip).
- **Clients moved onto it**:
  - `Chat.stream` and `Conversation.send` are live calls, with the same signatures as before;
  - `Config.events(onChange, onResync)` follows `config.changes`. After a reconnect it calls `onResync`, and `configStore` refetches every section it holds;
  - `CollabProvider` takes the file id and joins the room on a channel.
- **DevTools › Live** (`tabs/devtools/live/LiveViewer.tsx`): the connection's status and its last 500 frames (`src/live/frames.ts`), newest first, with a filter, pause and clear, and the selected frame as JSON. Pings are not recorded, and binary frames show only their size.

### Verification of slice 13
- `backend/scripts/build.sh --test ./features/...` passes.
  - `live/bus`: 100 concurrent increments from two goroutines leave the counter at exactly 100, and a resent command is a duplicate with its first sequence.
  - `ui/livetest`: two users on in-memory live connections see each other's increments as `props` patches. It also covers acks, duplicates, rejections with problems, a presence change, and a session's view state resumed on a new connection.
- `cd frontend/common && yarn build` passes. `yarn lint` gives one warning, React Compiler's `incompatible-library` on `useVirtualizer` in `mui.table`. `frontend/example`'s `yarn build && yarn lint` pass.
- Seen in headless Chromium against `serve` and the Vite dev server:
  - Two users, Ada and Bob, each see the other's increments, avatars and selections. Bob's selected node is outlined in his colour on Ada's canvas.
  - An edge Ada connects and a node she moves appear for Bob. Over ten increments, Bob saw Ada's click after a median of 75 ms (slowest 138 ms), Playwright's overhead included.
  - Two users edited one markdown file over the live connection's channels.
  - A setting changed elsewhere reached an open window as a `config.changes` change.
  - With no model key, a chat message failed visibly ("AI provider is not configured") through the call's `end`.
  - With `serve` stopped under two open windows, a click made while it was down applied exactly once after it restarted. Subscriptions and sessions resumed without a reload, and no console errors appeared.

### Decisions to review after seeing it
- The browser resumes a subscription with a fresh snapshot rather than the changes since its position.
- One stream per area. An app's aggregates go to its own `app_<appId>` stream, while its records will go to `rec`.
- Commands on one target are serialized in-process, and the bus waits for the projection before deciding.
- Presence is a query, and selections travel in presence `state` (`{selected: [...]}`).

## Changed in slice 15
For blueprints ([Blueprints.md](Blueprints.md)):
- `bus.Bus.Resolve` and `subscribe.Subscriptions.Resolve` find commands and queries no feature registered: a tenant's published command and query graphs (`livenodes.CommandFor`, `QueryFor`). `Bus.CommandFor(args, type)` looks in both.
- `live.Command.Report`: what a command's tool returns after a commit, besides the sequence (a graph draft's problems).
- The tool `live.command {command, target, args}` sends any command, including graph-defined ones.
- `presence.Presence.Here(object)`: whether anyone is in an object, e.g. a graph open in an editor.

## Changed in slice 16
For entity types ([Records.md](Records.md)):
- `project.Projections.Follow(ctx, tenant, area, name, subjects, fn)` runs a side effect on each matching event of a tenant's area, in order, as the durable consumer `fol_<name>`: work outside the projections, such as copying a published entity type into SQLite. `fn` must be idempotent, and an error retries the event a second later. Like a projector, a follower starts the first time it is asked for in a tenant and catches up from where it stopped.

## Changed in slice 17
For records ([Records.md](Records.md#built-in-slice-17)):
- `live.Command.TypeOf(args)` reads the target's type from the arguments, for a command that serves many types: the `record.*` commands take it from `entity`. `Command.TargetFor(id, args)` gives the target either way.
- `live.Command.NewTarget()` makes the target's id when a command is sent without one. The result's `Target` and the ack frame's `target` carry it. A browser makes its own ids, so a resend stays a duplicate.
- `live.Command.Internal` marks a command only the server sends (`record.convert`): it gets no tool.
- `live.Problem.Code`, when set on the first problem, is the rejection's error code in place of `command_rejected` (`record_changed`).

## Changed in slice 18
For record indexes ([Records.md](Records.md#built-in-slice-18)):
- `live.Projector.Keep(live.Keep)` keeps keys outside the projection in step with each value, in the same fold: it runs after `Fold` and before the value is written, given the keys it kept for the old value, and returns those it keeps for the new one. `live.Projected.Kept` stores them with the value. An error retries the event. The records' index entries are kept this way.
- **A fold writes with the revision it read** (`Create` for a new key, `Update` otherwise). A value changed meanwhile (by `Rekeep`) fails the write, and the event is folded again from the new value.
- `project.Projections`:
  - `Rekeep(ctx, tenant, projector, key, fn)` runs a Keep again for one key outside a fold, when what values keep has changed (an index added). Its write expects the revision too, and `fn` runs again on a conflict.
  - `Side(ctx, tenant, name)` is a bucket beside the projections (`PRJ_<tenant>_<name>`), made on first use, for a Keep's keys.
  - `Updates(ctx, tenant, projector, pattern)` watches changes from now on, without the keys as they are, for a query that reads its snapshot another way.
  - `Settle(ctx, tenant, projector)` waits until the projector has folded every event its stream held when called.
  - `Context()` ends when the projections close.
- A follower's function reports work in progress every 10 seconds while it runs, so long work (rebuilding an index) is not redelivered.

## Changed in slice 19
For live record queries ([Records.md](Records.md#built-in-slice-19)):
- **Ordered lists.** `live.Delta` has `List`, `Index` and `From`. With `List`, a change applies to the ordered list at that key of the result: `insert` (the value at `Index`), `update` (the value at `From`), `move` (the item at `From` taken out, and the value put at `Index`) or `remove` (the item at `From`). Each index counts the list as the changes before it left it.
- **`reached`** (`live.Reached`) changes nothing: the subscription has reached the change's position. A query sends it when an event it followed showed nothing, so a client sees its own write applied.
- `live.Apply(data, delta)` applies a change to a result held as decoded JSON. UI sessions keep their queries with it.
- `project.Projections.Folded(ctx, tenant, projector)` is the position the projector has folded, its consumer's ack floor. A snapshot read after it reflects at least that position.
- In the browser, `Delta` has the same ops and fields, `applyDelta` applies list changes, and `useQuery` moves its `pos` on `reached` without changing its data.

## Built in slice 22
Forge's part 3h ([forge 003h-Transactions.md](../../forge/documentation/plans/archive/003h-Transactions.md)): a command's several events commit as one **atomic batch**, on its own target and on other targets it read, so a command can change several records together or not at all.

### Decisions
The plan had no open questions before building (its question 4, whether a batch is enough for a ledger, waits for forge's QuickBooks iteration). Decided while building:
- **One event is published alone, several as a batch.** A commit of one event is atomic already, and keeps the plain publish with its duplicate ack. Two or more use JetStream's atomic batch publish (NATS 2.12 and later; the embedded server is 2.15.2): all are stored, one after another, or none is.
- **nats.go has no batch API yet**, so `project.PublishBatch(ctx, conn, msgs)` sends the `Nats-Batch-Id`, `Nats-Batch-Sequence` and `Nats-Batch-Commit` headers itself, one request per message, and returns a refusal as a `*jetstream.APIError`. A batch holds at most 1000 messages (`project.MaxBatch`, the server's limit); a command deciding more is rejected with a problem.
- **Events may name other targets in the command's area** (`live.NewEvent.Target`); a batch is one stream, so another area is refused. `live.Decision.Read(projection, target)` reads another target's state, waiting like the command's own target for this process's last commit on it.
- **Every event carries its target's expected sequence**: the sequence its state was read at, or for a target the decision did not read, the target's last event in the stream when committing. If any check fails, nothing is stored and the command is decided again, after each target's projection has caught up with its actual last event.
- **A retry after a conflict holds every target the batch changes.** The first decision locks only the command's own target, as before. After a conflict the bus locks all its targets, in key order (all again when one more is needed), so commands crossing each other (a transfer from A to B against one from B to A) are decided one at a time in this process instead of failing with `409 conflict` after three tries. A command holding one lock never waits for another, so this cannot deadlock.
- **A resent batch is a duplicate.** Every event keeps its message id (`<command id>`, then `#1`, `#2`…), and JetStream refuses a batch that holds a stored id (error 10201) without saying where it was stored. The ack is then `duplicate: true` with the last sequence of the batch's targets, which a client waiting for its write reaches no earlier than the original.
- **Each event of a batch says so**: `live.Event.Batch {index, count}`. The events are stored in one run, so `Batch.Range(seq)` is the batch's first and last sequence.
- **Projectors write a batch at once.** When a projector folds a batch's first event it reads the rest of the batch it folds from the stream (`stream.GetMsg`, skipping types it does not fold), folds them in order, runs `Keep` for each key, and writes every changed key in one atomic batch on the bucket's stream, each expecting the revision it read. A read never sees half a batch, and a crash cannot leave one half written; the batch's later events are then skipped as already folded. Each value keeps the sequence of its own last event, so a command's expected sequence still matches the stream. A batch that spans two projectors is written atomically by each, not across them.
- **Streams and buckets allow atomic batches**: `Stream` makes event streams with `AllowAtomicPublish`, and `Bucket` turns it on for a projection's `KV_` stream, upgrading those made before.

### Backend
- `live`: `NewEvent.Target`, `Decision.Read`, `Event.Batch` and `Batch.Range`.
- `live/project`: `PublishBatch`, `BatchAck`, `MaxBatch`, `IsConflict` (wrong last sequence, also the constant form), the error codes `ErrCodeBatchDuplicate` and `ErrCodeAtomicDisabled`; the batch fold.
- `live/bus`: `commit` builds the messages with their headers and publishes one alone or all as a batch; `hold`/`release` lock targets in key order; conflicts read each target's last event with `GetLastMsgForSubject`.

### Verification of slice 22
- `backend/scripts/build.sh --test ./features/...` passes, so every existing live core, blueprint (drafts commit several events when editing a built-in) and records test passes over batch commits. Forge's `backend/scripts/build.sh` builds.
- `live/bus/batch_test.go`, over a bank of accounts whose `bank.transfer` debits its target and credits another it reads:
  - a transfer commits two events marked `batch {1, 2}` and `{2, 2}`, the ack names the second, both balances move, and a resent transfer is a duplicate that stores nothing;
  - **acceptance**: while a transfer is decided, another command deposits into the account it credits; the batch fails its sequence check and nothing of it is stored, then it is decided again and committed whole (the stream holds the deposit, then both events of the transfer);
  - a batch whose second message expects a stale sequence stores neither message;
  - a subscriber watching both accounts during 60 concurrent transfers in both directions sees each transfer's two changes together, and when the first arrives the other account already shows it. With the projector writing a batch's values one by one instead, this fails in 5 runs of 5;
  - a stream and bucket made without atomic batches are upgraded on first use.

### Decisions to review after seeing it
- A subscription's changes for a batch's records go out as separate `change` frames, one after another with nothing between. A browser could render between two of them; grouping a batch's changes into one frame waits until a page shows it matters (the task list, forge 3i).
- A resent batch's ack names its targets' last sequence rather than its own.
- A retry locks all of a command's targets; the first decision still locks only its own.
- A batch spanning two projectors is atomic within each, not across them.

## Changed in slice 23
- **`live.Apply` copies** the list or map it changes and leaves the data it was given as it was. A UI session's rendered props share its held query's data, so a row updated in place left the bound prop equal to itself and no patch went out ([Records.md › Built in slice 23](Records.md#built-in-slice-23)).
- **A command graph's host carries its `Decision`** (`livenodes.CommandHost.Decision`), so the record nodes read and write other records in the command's area, and **a `data.query` graph can watch a key pattern** (`livenodes.Read.Pattern`), run again, debounced, when any matching key changes.

## Changed in slice 24
For autoNumber fields ([Records.md](Records.md#built-in-slice-24)):
- **`Command.Holds`** names other targets a command's events always change, such as a counter every create takes a number from. The bus locks them with the command's own target before the first decision, so this process's commands on them take turns instead of conflicting. Commands on several servers can still conflict, three tries at most.
- **A batch refused as one too many in flight is sent again.** JetStream limits the atomic batches in flight on a stream (error 10210, `project.IsBusy`); nothing was stored, so the bus waits a few milliseconds and decides again, up to 50 times, before failing. These waits do not count among the three tries.


## Changed in slice 25
For prefabs ([ServerUI.md › Built in slice 25](ServerUI.md#built-in-slice-25)):
- **`Command.NewTargetFor(args, cmdArgs)`** makes a target's id from the arguments for a command sent without one, as `prefab.create` makes `taskRow` from *Task row*. `NewTarget`, which takes none, is tried first. The command's tool then describes its target as optional, made from the name.

## Changed in slice 38
For the operation log ([Apps.md › Built in slice 38](Apps.md#built-in-slice-38), forge 06a):
- **Every definition command is an op.** `Command.Logged()` is true on the `def` area; the bus gives such a decision a `Decision.Op`, which `Decide` fills with `d.Undo(app, ops…)` (the ops that undo it, read from the state it decided against) or `d.NoUndo(app, why)`. The first event of the commit carries it as `Event.Op` (`LoggedOp`), with the command, its args, its app and the sequence its target was read at. A new definition command must set one or the other.
- **Requests and actors.** `bus.Request.RequestID` defaults to the command id; `Request.App` is the app the request was made for (refused unless an id); `Request.Actor`, and `Event.Actor`, is who sent it for the principal (`chat`). The command frame takes `app` and `actor`, and the ack names its `request`. Command tools log under the chat round (`round-<id>`) or Cognition run (`run-<id>`).
- **`Projector.KeyOf`** keys an event other than by its target, or skips it with `""`.


## Changed in slice 39
For undo by request ([Apps.md › Built in slice 39](Apps.md#built-in-slice-39), forge 06b):
- **Transactions of several commands.** `bus.Transact(r, ops, dryRun)` decides ops one after another, each against the state the ones before it left (an overlay of the area's projections, folded by their own `Fold`s), and commits every event as one atomic batch in `r`'s request, or nothing; a conflict decides the whole again. With `dryRun` it only decides. Each op's first event carries its `LoggedOp` with `Events`, the number of events it committed, and each target's first event in the batch carries the expected sequence. Undo is its one user.
- **`LoggedOp.Undoes`** and **`bus.Request.Undoes`**: the request an undo undoes, on each of its ops.
- **In the browser**: `live.gesture(fn)` sends the commands `fn` sends before it returns as one request; `live.settled()` resolves once every command in flight is acknowledged; `useCommand`'s `send` takes `CommandOptions`; `useUndo(scope)` and `undoKeys` (`src/live/useUndo.ts`).

## Changed in slice 43
For Forge's Builder in presence ([Apps.md › Changed in slice 43](Apps.md#changed-in-slice-43), forge 06g question 1):
- **`presence.Entry.Actor`**: who is there for the user when not them by hand, `builder` for a chat round. `Presence.SetAs(ctx, principal, object, conn, actor, state)` sets such an entry under the actor's own connection id (`builder-<round>`); `Set` is `SetAs` with no actor.
- **In the browser**: `PresentUser.actor`; `PresenceAvatars` shows an actor as its own avatar (a robot, outlined in the user's colour, badged with their initials, tooltip *Builder, for Ada*), grouping by user and actor; `presentName(u)` names a connection so, for the editors' own selection markers.

## Changed in slice 46
`natsd.Server.Connect(name)` opens another connection to the same server, as another process would (in-process to the embedded server, else to the external URL), and `ClientURL()` is where another process connects; `natsd.StartTestListening(t)` starts a test server with a TCP listener on a free port. The connector tests use them for adapters on their own connections and in another process ([Connectors.md](Connectors.md#verification)).

## Changed in forge 15c
Every committed event carries **`command`**, the command type that committed it as the bus knew it (an installed app's `<appId>.<name>`), and **`app`**, the app the request was made for (`live.Event.Command`, `App`), from `bus.Execute`, `bus.Transact` and dry runs. A person's recent activity names them ([Activity.md](Activity.md#built-in-forge-15c)).

## Changed in forge 16a
- **`live.Command.TypeFor(principal)`** makes a command's target type from the principal, for state kept per person. Workspaces use `ws_<userId>` ([Workspaces.md](Workspaces.md#built-in-forge-16a)), so one person's keys are a pattern of their own and no id reaches another's. `Command.TargetFor` now takes the principal: `TargetFor(p, id, args)`.
- **Streams and buckets made at the same moment**: `project.Projections.Stream` and `Bucket` try again (up to five times) when `CreateOrUpdate` fails with *stream name already in use*, which happens when another process or goroutine made the stream in between. The first concurrent read of a fresh projection used to fail with a 500.

## Changed in forge 16b
- **Presence a person owns**: `presence.Owned(prefix)` makes objects of type `<prefix>_<userId>` private to that user. `Set` (the `presence` frame) and the `live.presence` query refuse anyone else with `forbidden`, an agent too. `presence.Allowed(principal, object)` is the check. Workspaces register `ws`, so which windows show a workspace (`ws_<userId>.<id>`) is that person's alone ([Workspaces.md › Built in forge 16b](Workspaces.md#built-in-forge-16b)).

## Changed in forge 18a
- ***Reject*** takes an optional `code` config, the rejection's error code in place of `command_rejected` (`live.Problem.Code`), for a caller to test, such as Forge's `requirements.commit` refusing with `head_moved`.

## Built in forge 20a-1: Deployed NATS

The first part of the Control Plane (forge `documentation/plans/archive/020a-1-DeployedNATS.md`): `serve` runs against an external, clustered JetStream as its deployed mode. Embedded NATS stays the default for development (forge 20, question 10).

- **Connecting**: `--nats-url` takes a cluster's URLs comma separated; `--nats-creds` (a credentials file) and `--nats-ca` (the deployment's CA for TLS) join it, each defaulting to `$FOUNDATION_NATS_URL`, `$FOUNDATION_NATS_CREDS`, `$FOUNDATION_NATS_CA` (`natsd.Options{URL, Creds, CA}.WithEnv()`). `Server.Connect` opens further connections with the same options.
- **Replicas in one place**: `natsd.Placement{Replicas, Cluster, Tags}` is the process's placement (`natsd.SetDefault`, from `--nats-replicas` or `$FOUNDATION_NATS_REPLICAS`, else 1). Every stream, KV bucket and object store config passes through `natsd.Stream`, `natsd.KV` or `natsd.Object`, which fill replicas and placement the config leaves unset; `TestNoRawStreamConfig` fails on a config made without them. An existing event stream keeps its replica count on first use; `cli nats replicas --set 3` (`natsd.SetReplicas`) raises every stream, bucket and object store when a deployment grows into a cluster.
- **One maker per stream**: `Projections.Stream` lets one goroutine make a stream while others wait, since on a cluster each create is a round of the meta group and a hundred at once time out.
- **Losing a node** needed no other change: commits retried on a timeout are settled by expected sequences and `Nats-Msg-Id`, and every consumer reconnects.
- **Tests**: `natsd.StartTestCluster(t, n)` starts an in-process cluster on loopback ports, with `Stop(i)`/`Restart(i)` per node; `TestClusterSurvivesANode` commits with expected sequences while the stream leader and then another node are down. Any package's tests run against a three-node cluster with `FOUNDATION_TEST_NATS_CLUSTER=3 go test ./…`, which makes `natsd.StartTest` connect to a fresh cluster with three replicas (the live core's bus suite passes that way).

## Changed in game V36 (forge 360)

*Emit event* (`live.emit`) takes an optional `target` pin, another target of the command target's type and area, with a `projection` config naming the projection its state is read from: the node calls `Decision.Read` on it, so the commit expects it unchanged, and the event (`NewEvent.Target`) commits in the command's batch. The game's `game.smelt {from}` and `game.takeIngots {into}` use it to change a storage building with the forge.

## Changed in forge 26d-4

A query graph's *Read projection* keeps the sequence it read (`livenodes.Read.Checked`, `Seq`, never serialized). If the key's first entry in the watch that follows the run is at another sequence (made, changed or deleted in between), the query runs again. Before this, a change folded between the read and the watch's start was missed until the next one. That happened every time with an app projector, which starts on its first read (`Nexus.md` › *Changed in forge 26d-4*).

The first read also waits for what the projector had to fold: *Read projection* calls `Projections.SettleOnce` (at most 5 seconds, once per tenant and projector generation in each process) before its first read, so it never reads a projector part way through its stream. A query ran again as the value changed, but a page that acts once on the first value (Messaging's *New messages* line, which keeps the unread count it first saw) acted on a count short by the messages not yet folded. Later reads do not wait (`TestFirstReadSettlesAColdProjector`).

Also: the browser's `applyPatch` replaces a child already under an inserted node's key instead of adding a second one, so a patch the tree already holds never draws a node twice.

## Changed in forge 40d
A projector folds an atomic batch from its first event, reading the rest from the stream, and writes the batch's keys in one KV batch. Before this, each later event of the batch read the rest of the batch again before finding itself folded, which made a batch of n events cost about n²/2 stream reads. A 500-row `record.upsert` took minutes to project, and a second import read records that were not projected yet. Now `Projections.fold` first asks whether the event's own key already holds it or a later event (`folded`), and acks it at once when it does. Test: `records/data` `TestUpsertFullBatches` (two full 500-row batches back to back, both projected).

## Changed in forge 26l-2b

*Rerun at* (`live.rerunAt`, `data.query` graphs only) passes its `value` through and names instants (`at`, one RFC 3339 string or a list; empty and past ones but the earliest are ignored) when the query's answer changes with the clock alone. `livenodes.RunQuery` keeps the earliest on `QueryHost.RerunAt` and runs the graph again then (at least a second later), as it does when a record it read changes. Use it for any answer that reads the time (statuses that end, working hours), never a polling job.

*Run query* (`live.runQuery`) takes `quiet` (forge 26l-2c): a query that is missing or refuses the run's principal gives `data` null and `ok` false instead of failing, for another app's query used only when that app is installed.

## Changed in forge 55a

- `live.Decision.Command` is the command being decided (an installed app's `<appId>.<name>`), set by `bus.Execute`, `Transact` and dry runs.
- **A stale read is decided again**: when a decision reads a target through `Decision.Read` twice and the second read finds it changed since the first, the bus decides again (waiting for that change and locking the target), as it does after a conflict; the last try keeps what it decided. Without it a command graph that read a record early (a posting's period) and wrote it later found nothing to change at the write's own read, so the commit held no event on it, nothing checked the first read, and an increment was lost. Test: `bus` `TestStaleReadIsDecidedAgain`.

## Changed in forge 68d-1: guest connections

A guest (68b's guest session, which has no tenant) holds **one live connection across every tenant they are a guest of**, at `GET /api/v1/guest/live` on a guest host (`livehandlers.Guest`, wired in `wiring/guest.go` with `guest.Authenticate`):

- `liveservice.ServeArgs.Guests` (a `liveservice.Guests`, `identity.IsGuest` in the server) makes it a guest's connection; `hello` says `guest: true`.
- Every `command`, `subscribe`, `presence` and `call` frame names its `tenant`, and runs as `{user, tenant, Guest: true}` there (`Conn.ArgsFor`), only while the user is a guest of that tenant: membership is read again for each frame, so a removed guest is refused at their next frame with 403 `not_a_guest`. A member's connection ignores `tenant`.
- **The allow list**: a guest reaches only what is marked for guests: `live.Command.Guests`, `live.Query.Guests`, `live.Call.Guests` and `live.Extension.Guests` (the `ui` extension is). Anything else is refused with 403 `not_for_guests` (`live.NotForGuests`), by the bus, `subscribe.Open` and the connection, whatever its row rules say. Marked today: `live.presence` (on Nexus objects only, `presence.GuestObject`), `notifications.mine`, `notifications.count`, `notifications.readAll`, and an installed app's commands and queries as its manifest says (`Nexus.md` › *Changed in forge 68d-1*).
- Presence is held per tenant on a guest's connection. Collaboration rooms and files are not open to guests, but for the documents below.
- Since forge 83d-1 a guest is present in, and sees who else is in, the records of a type opened with `presence.ForGuests(entity, may)`, for those `may` says they read. The `collab` extension and the call `collab.openDoc` are open to guests, but only for a document that says so (`collabservice.ForGuests`, `MarkdownEditor.md` › *Changed in forge 83d-1*). `bus.Request.GuestMay` is for Go code that let a guest in itself for just the command it sends, as such a room does to save; never set it from what a request says.

`TestGuestFrames` (two tenants on one connection, each seeing only its own data; a tenant they are no guest of, an unmarked command or query, and a membership removed mid-connection all refused) and `TestMemberFramesIgnoreTenant` cover it.

`live.Query.Tenantless` (forge 68d-2) marks a query a guest's subscription with no `tenant` may open, running as the guest session (tenant 0): only `guest.home` (`MultiTenant.md` › *Changed in forge 68d-2*). `subscribe.Open` refuses a tenantless guest any other query with 403 `not_a_guest`, before resolving it.


## Changed in forge 68f-2: acting in another tenant from a member's connection

`liveservice.MemberArgs(args, tenant)` is the one rule by which a member's request names another tenant (today the global tenant, for its Global spaces administrators): it gives the principal there, or refuses. The live connection's frames use it, and so do `POST /collab/docs/open {tenant}` and a room opened there. In the browser, an app tab opened with `AppEditorObject.tenant` sends that tenant in `ui.open` and on its document rooms (`useUiHost().tenant`). Never let a request name a tenant any other way.

## Changed in forge 88f: a subscription follows its reader's access

`subscribe.Open` runs a query again, with a fresh snapshot, when what its reader may do changes, and ends it with the refusal when they no longer hold its action (`RBAC.md` › *Built in forge 88f*). A query's `Run` must therefore end soon after its feed's context does: the next run waits for it. A one-time read (`Once`) follows nothing.

## Changed in forge 170j-2: 8 MiB messages

An app version's event carries copies of all its graphs, and the Nexus app's passed NATS's default 1 MiB limit. Every NATS server Foundation runs or configures now takes messages of up to `natsd.MaxPayload` (8 MiB): the embedded server and test clusters set it, the control plane's `nats-server.conf` (`agent.RenderNats`) and the secure test server write `max_payload: 8MB`, and so do forge's deploy scripts. Connecting to an external server that takes less logs a warning at start; give such a server `max_payload: 8MB`.

## Changed in forge 72f-2: what twenty people at once cost

A load test (forge's `documentation/LoadTests.md`) with twenty people at work took all four processors, and a third of that was spent decoding JSON that had not changed. Since then:

- **Large projected values are decoded once** (`live/project/values.go`). `Projections.Get` keeps the values of 2 KB and more it read last, up to 32 MB as stored. The bucket is still asked each time, and a kept value is given only at the revision asked for, so no reader sees an older one. `live.Decode[T](v)` gives such a value as a `T`, decoded once and **shared by all its readers: never change what it gives**. `installs.Get` and `Running` use it: every command and query of an installed app reads the whole app. Use it wherever a large value is read often.
- **A query graph keeps its watches from run to run** (`livenodes.RunQuery`, `watcher`). Before, each run opened a NATS consumer for everything it had read, and it ran again whenever anything in the area had been written meanwhile, such as another app's record. Now only a change to what it reads runs it again, also one that comes while it runs. A run whose answer is the same sends `reached`, not the whole answer again. A query slow to answer waits as long as it took before it runs again (100 ms to 2 s), so many of them on a busy server fall behind instead of filling it.
- **A process follows each projection once** (`live/project/shared.go`). Every watch was a NATS consumer of its own, and an open page has dozens: at about seventy people NATS refused more (`maximum consumers limit reached`) and pages stopped opening. Now one consumer per bucket and process passes each change on to those whose keys it matches, and ends a minute after the last of them left. A listener that is slow holds nobody up: of a key it has not read yet it keeps only the last change. `Watch`, `Updates` and `WaitFor` work as before. Follow projections only through them, never with a KV watch of your own.
- **A read right after a command sees what it changed** (`live/project/committed.go`). A projection folds an event a moment after it is committed, and opening a watch used to be slow enough to hide that. The bus now notes what this process committed (`Projections.Committed`), and a `Get`, or a watch opened, within two seconds first waits for the latest of those commits on its keys. It does not wait for a projector with a `KeyOf`, nor for another process's commits. What keeps a projection in memory waits too, through `Projections.CatchUp`: a record index until it holds this process's last record's entries, and the installed apps until they hold one just installed (its people were refused its types for a moment).
- **After a conflict a command waits only for what changed** (`bus.waitChanged`). It waited for a later version of every record it had read, up to two seconds each, also of those nobody had changed: a renewal's payment in Billing ran out of time.
- **A page others keep changing draws those changes together** (`ui.Session.draw`): at once when it has rested four times as long as its last draw took, else when it has, at most a second later. What the person does is answered at once, with whatever was waiting. Before, a message in a channel forty people had open was marked as read by each of them, and every mark drew every page again. A page therefore takes at most a fifth of a processor; a patch may hold several changes, so never count patches.
- **A record query runs again only for a record that concerns its answer** (`records/data/Concerns.go`): one it shows or expands, or one that matches its filter now. Before, one person's read mark had the channel list of everyone else in the channel worked out again. `records.find` with expansions and the *Query* node in query graphs do this (`livenodes.Read.Concerns`); an answer cut short by its limit, aggregates and *Get record* run again as before. What a change does is judged by the last answer once it is there, so none is missed while a query runs, and one that does not matter is told as `reached`.
- **A record query that runs again waits twice as long as it took** (`records/data/Rerun.go`), at least the setting `debounceMs` and at most two seconds.
- **What a binding reads and a command's argument schema are read once** (`ui.expressionReads`, `tools.CheckArgs`), and values made of JSON's own types are copied rather than written and read (`ui.normalize`).
- **Bindings' expressions are compiled once** (`ui/Template.go`, `programs`), kept by their text and the types of what they read.
- **A process opens at most 32 connections to a PostgreSQL database** and keeps them (`db.maxConnections`): with no limit twenty people took all of the server's 100, and with Go's own two idle ones nearly every query opened a new connection. Never make a query on another connection while a transaction is open: with all in use it would wait for itself.

**`liveclient` stays connected** (`features/live/liveclient`, for tools and tests): `Watch` follows a query, `OpenPage` a page, `JoinRoom` writes in a document as a browser does (Yjs updates, checked byte for byte against yjs 13; it appends only, and refuses a room holding another editor's changes), and `Guest` with `Tenant` signs in as a guest.

**The last try reads each target once.** A command whose second read of a target shows a later change is decided again. The last of its three tries reads each target once instead, so what it decides agrees with itself and the commit's expected sequences refuse it when a target it changes moved on. Before, it could commit without a change that its second read made look done. `bus.Transact` reads each target once on every try.

## Changed in forge 77a-1: a client that stays signed in

`features/live/liveclient` was made for short tools on one machine. It may now run for days against a server elsewhere:

- **It renews its session** a minute before the access token ends, and once when a request is answered 401. With a username and password it signs in again when it must, into the tenant it was in. A client whose session is kept outside it (`Client.Kept`, a `Keeper`) has no password: the keeper runs each renewal alone among all who share the session, since a refresh token used twice ends it, and an ended one is `ErrSignedOut`. `Login(ctx, tenant)` makes the `Session` to keep and `SignOut` ends it.
- **It opens a dropped connection again.** `Send` sends the command again under the same id, at most twice, which commits once (`Nats-Msg-Id`). When it cannot be told whether it was carried out (no answer, or refused the second time) it gives `ErrUnknown` with the command's id. `Snapshot` reads again once.
- **A refused request is a `*StatusError`** with its status and error code.

**A command sent again names what it made.** The bus decides a command sent again before NATS drops the event as a duplicate, so a command that makes its own target (`NewTarget`, `NewTargetFor`) used to be acknowledged with a new id nothing was stored under. The acknowledgement now has `duplicate` and the target first made, read from the stored event; empty when several events were committed as one batch.

A connection keeps its principal while it is open, whatever happens to its session. Roles are checked at each command, and since forge 77a-2 it ends when its account's access does (below).

## Changed in forge 77a-2: a connection ends with its user's access

- **An account switched off, or taken out of the tenant, is cut off within 10 seconds.** Its connections close with the reason (`this account is switched off`, `this account is no longer in this tenant`), and no other opens, though its access token may read well for 15 minutes more. Until then a removed member with a page open could go on reading what every member may read, such as the People app's profiles, since such roles need no grant. `liveservice.SetBarred` is given who decides (`identity.AccessEnded`, wired in `features/wiring/cutoff.go`).
- **`Client.Actor`** names a program working as the user, such as `claude-code`, in the history of each command that names none itself.
- **`Client.InTenant(ctx, tenant)`** gives a new session in another of the account's tenants and leaves the client in its own, so one account works in several tenants at once.

## Changed in forge 77b-1: see a change, then apply exactly that

`features/live/changes` lets a client show someone what commands would do, and then do that and nothing else. It is built for a program working as a person (Claude Code through forge's `preview` and `apply`), but it is any client's. Three live calls, each ending with one `result` event:

| Call | What it does |
|---|---|
| `change.commands {command?, search?}` | The commands a preview may hold, with one's arguments and examples when it is named |
| `change.preview {title, commands: [{command, target?, args}], irreversible?}` | Decides the commands in turn, each seeing what the ones before it did, and commits nothing. Gives what each thing would be made, changed or deleted, by name with before and after; what starts by itself; a summary line beginning with the tenant; and an id |
| `change.apply {preview, summary}` | Commits it as one request, `chg-<id>`. Takes no commands, only the id and the summary word for word |

- **The bus's part.** `Bus.Plan` decides a batch as `Transact` does and returns the events, what was read with its position, and each projection before and after. `Bus.TransactIf` is `Transact` with a check of the plan just before the commit, inside the locks. `Bus.FindCommit` finds a request's commit on the stream.
- **Apply decides again.** It compares what it is about to commit with what was shown: the same events on the same targets, over the same positions, else `preview_stale` and nothing is written. Ids and times made while deciding differ by nature, so an id made during the preview stands for one made now, one to one, and a time moves with the clock. A command that decides something else each time is refused at the preview (`different_each_time`).
- **Once.** A second apply, also from another process at the same moment, answers with the first commit (`already`). A message id JetStream has seen is `409 already_committed`, no longer a 500.
- **Kept** compressed in the tenant's KV bucket `change_previews_<tenant>`, under the caller's own key, for 30 minutes, up to 512 KB. Only who made it can apply it, only in that tenant.
- **Named by the server.** Names shown in the summary are quoted, and whatever the caller may not read is shown as hidden.
- **What starts by itself** (`follows`): installed apps' triggers on these events and jobs the commands enqueue, with what their graphs, and the graphs and jobs those name, may send out, look up outside, notify or ask a model. It says what they *can* do. The events that this work commits in turn are not followed.
- **Refused in a preview**: the root tenant (`root_tenant`), a mix of definitions and records (`mixed_areas`), internal commands (`internal_command`), commands with secrets (`carries_secrets`, before anything is decided, since deciding one would store the secret), what cannot be taken back unless `irreversible` is true (`cannot_be_taken_back`, and then the summary says so).
- **A command naming no target makes something new.** An app's command that takes a new record's id as its target, such as `forms.form.create`, gets one here, as the app's page would give it.

A new effect node that can send something out of Axiom without a connector belongs in `Follow`'s list (`follow.go`, `reach`), or previews will not mention it.

## Changed in forge 77b-2: taking a change back

Whoever applied a change can take it back. Two more live calls beside `change.preview` and `change.apply`, over `features/live/changes/takeback.go`:

| Call | What it does |
|---|---|
| `change.list {limit?}` | What the caller applied in this tenant in the last 30 days, newest first: title, summary, time, request, and which change took it back |
| `change.takeBack {request}` | A preview, as `change.preview` gives, of putting back what that change did. `change.apply` commits it like any other |

- **Kept** in the tenant's KV bucket `changes_made_<tenant>` for 30 days (`changes.Remember`), noted before the commit and again after it. One whose process stopped in between is looked for on the stream (`Bus.FindCommit`), and is not listed when it was never committed.
- **Records** are put back from the change's own events, read again from the stream (`Bus.Commit`, `Bus.Since`) and walked backwards by `data.WalkBack` (`Records.md` › *Changed in forge 77b-2*). **Definitions** go through `ops.PlanUndo`, the undo the editors have.
- **Refused as `changed_since`**, naming the thing, the field and who, where someone changed the same thing after it. Nothing forces it. Another field changed since stays as they left it. What an *app* did by itself to a record the change made goes with the record; what a person or an agent did refuses. A change and what took it back cancel out, and count for nobody.
- **A change is taken back once** (`already_taken_back`); to have it again, take back the change that took it back.
- **What stays is said**, in the preview's `staysDone` and in its summary where records are left pointing to what is deleted: what may have been sent out, records that point to what is deleted, and things already gone. What apps made by themselves in answer to the change is not undone.
- **Only one's own**: another account's change is `change_not_found`. The permissions, row rules and `written_by` types hold as for any command.

## Changed in forge 77b-3: a program names the global tenant

`liveclient.Naming(ctx, tenant)` makes the client's frames under that context name a tenant, as the browser's `LiveTenant` does; only the global tenant (`2`) may be named from another, by an account holding *Global spaces administrator* there or a guest of one of its spaces. `change.preview` and `change.apply` run there like anywhere else, and their summary begins *In Axiom's global space, seen by every tenant*. A preview belongs to the tenant it was made in: `apply` must name the same one. Tests: `TestNaming`, `TestGlobal`.

## Changed in forge 77c-1: an applied change is read with its commands

`change.read {request}` gives one change the caller applied from a preview, for as long as it is listed: title, summary, time, tenant, and its commands in order, each with its target and the type, id and first event of everything it touched (`features/live/changes/read.go`). The commands are kept beside the change in `changes_made_<tenant>`, compressed, under `<account>.<preview>.ops`; what each touched is read from the stream. A change that takes another back has none, since they would carry the old values. Another account's change is `change_not_found`, one applied before this `commands_not_kept`, and an account that is in the tenant only to help it is refused (`helping`): what it changed there is the tenant's. Test: `TestReadChange`.

## Changed in forge 74b-2: commands sent together

*Send commands together* (`live.sendCommands`, in `server.action` graphs) sends a list of `{command, target, args}` through `bus.Transact` as the run's principal: one commit, all of them or none, each decided on what the ones before it leave, across apps as long as they are of one area. Its *Rejected* exit names the command that refused (`refused`). Use it where two records must agree, such as an order and its entry in the books. In a sandboxed run they are decided in turn. Tested by `go test ./features/jobs -run TestCommandsSentTogether`.

## Changed in forge 83b-1: targets erased for good

`Projections.EraseDeleted` removes the events of a type's deleted targets from the tenant's stream (`Records.md` › *Built in forge 83b-1*). So a stream no longer holds every event it ever had, and a reader that meets a sequence with no message passes over it.

A target erased and then made again has nothing to wait for: `WaitFor` and the read before a decision answer at once when the projector had already folded past the position asked for (`foldedTo`, noted by `Settle`), in place of waiting for an event that never comes. A batch over keys that were erased is written again with their revisions read afresh (`overPurged`).

## Changed in forge 97c-1: a session that says where things came from

`ui.inspect {session, on}` asks a UI session to send each node's places, or to stop; the whole tree follows as `ui.tree`. `ui.open` takes `inspect`, and `ui.tree` says `mayInspect`. A person without `app.write` on the page's app gets `ui.error` with `access_denied` and the page stays as it was (`ServerUI.md` › *Built in forge 97c-1*).

## Changed in forge 83c-1: several problems from a graph

*Reject* takes an optional **Problems**, a list of `{path, message, fix?, code?}`, in place of its one message, so a command graph can say what is wrong with each part of what it was sent, such as each cell of a pasted block.

## Changed in forge 79c-1: a query for a person's own connection only

A `live.Query` with `Direct` is opened only by a subscription frame of somebody's live connection (`subscribe.OpenArgs.Direct`, set by `liveservice.Serve` alone). A page, a graph, a tool or another service that opens it gets 403 `direct_only`. Set it on a query whose answer belongs to the person and not to the tenant they are in, such as `myday.mine` (`MultiTenant.md` › *Built in forge 79c-1*), so that nothing a tenant builds can read it.

## Changed in forge 394i-1
**Going back a release and forward again.** An older release that folds an event into a value it does not wholly know writes it back without what it does not know: after an area was renamed on 0.5.2, its land, weather and things were gone on 0.7, though every event was still there. So `live.Projector.Format` numbers what a value holds:

- A value is stored with the format it was folded with from its first event on (`live.Projected.Format`). An older release leaves that out, as it does everything new to it.
- Before a projector goes on in a process, `project.refold` folds each value with a lower format again from its own events, up to the event it stands at. What was changed on the older release is in those events and stays. A start with nothing to do reads the values once and folds none.
- **Raise `Format` when a projector's values gain something** that an older release's struct would drop, and only for one whose key is its target and that keeps no other keys (`KeyOf`, `Keep`). A projector whose values are kept whole as JSON needs none.
- What an older release copied out of such a value (a branch begun there) lacks it for good.

`live/project/refold_test.go` runs a newer release, an older one and the newer again over one stream.

## Changed in forge 77g-1: programs that read for a model

A program connected to Axiom, such as Claude, is held to the AI switch as Axiom's own chat is ([AIChatEmbed.md](AIChatEmbed.md) › *Changed in forge 81c-1*). The server that serves such programs marks the context of their requests with `dataclass.ForModel(ctx)`; nothing a client sends sets or lifts it.

- **A query or a call says whether a model may have its answer**: `Model: live.ModelMay` or `live.ModelNever`. One that says neither is refused with `not_for_models` (403), and `TestQueriesSayWhetherModelsMayRead` lists such queries. `ModelNever` is for what is a person's alone, or the screen's: their recent activity, presence, workspaces, push settings, reading links. An installed application's queries are `ModelMay`, since they read through the record nodes.
- **Reads of records leave out what is closed** (`records/data/Closed.go`): pages, live queries, aggregates, searches and expanded relations. The plan of an answer that left something out has `someClosedToAi`, so a program can say so. A filter, a sort or a cursor sees only what is left.
- **One gate at the way out** (`live/subscribe`): each query runs with a `dataclass.Holder` of its own, and when what it read holds `closed`, its answer, or the failure that would describe it, is `closed_to_ai` (403) with one sentence and no name. So a query that reads anything a person may have closed, in a way of its own, notes it with `data.NoteRead` or `dataclass.Note`. A Go call answers for itself in the same way (`liveservice`).
- **A subscription gives one answer** and follows nothing; plain commands and connection extensions are refused (`not_for_models`), so what a program changes goes through `change.preview` and `change.apply`.
- **A decision sees everything** (`dataclass.Deciding`): a command is decided over all records, so its rules hold, what is closed is noted, and a preview, an apply, a change read again or one taken back that met any of it is refused whole. `change.made` leaves such changes out.
- **A job says whether its runs read anything closed** (`jobs.Run.Open`): `jobs.list` and `jobs.trace` tell a model what a job was given, gave and failed with only when they did not. Runs from before this say nothing, and count as if they had.

A new way for a program to read something, or a new query, starts from `ModelMay` only when its author has thought of what is closed. Tested by `go test ./features/records/data ./features/live/... ./features/jobs -run 'Model|Closed'`, and by `manuscript/app`'s `TestNoWordOfABookThatIsOff`, which asks every query there is about a book that is off.

## Changed in forge 77g-6: state kept outside the projections

- **An area's events may age out**: `Area.Kept()` is how long; nothing says forever. `AreaMemory` (`mem`, the changes to people's Chronicles) keeps 31 days, a day more than a change may be taken back in. A command on such an area must not decide by folding its events.
- **A command may name no `Projection`**: its state is then empty, and it reads what it decides on itself, from the service that keeps it. The commit still expects the target's last event, so give each change a target of its own, or one that is safe to repeat.
- **`change.*` over such an area** (`changes.Deps.Areas`): `Items` says what the events make and change, for the preview; `Made` waits until a commit is carried out, for which `Projections.Followed(ctx, tenant, area, name, seq)` waits on a follower; `Back` gives the commands that take it back, or the reason it cannot be. An `Item` with `Named` is named in the summary when it is made too, where the name is what a person approves. `change.list` says in `changes` what each changed.

## Changed in forge 97h-1: a query's run that takes too long is tried again

A `data.query` graph may take ten seconds (two before), and a run that ends for time is tried again up to six times, further apart each time, while its page stays as it is. Before, one slow moment of the server left the error on the page until somebody opened it again.

## Changed in forge 099-172: a query that comes with an update

A window that is open while an app is installed or updated gets the app's new queries by itself. The browser keeps a subscription the server refused as `unknown_query`, or with a 403, and asks for it again when the installed apps or the person's access change (`live.askAgain()`, called by `ui/editorKinds.ts` and `session/permissions.ts`), and after a reconnect as any other. `useQuery` shows the error until then, and the data once it is there; a refusal is logged once. Any other failure ends the subscription as before.

## Changed in forge 099-178

A projector or a follower starts in a process when somebody first needs it. After a restart, events it has not seen therefore waited for that somebody. An upgrade changes applications' definitions just then, and the copy of the applications' names (`apps.apps`) was needed only by those who create applications or list them to build on. In a tenant where nobody did, its events waited through one upgrade after another, and *Events wait to be handled* stayed open.

- **`wiring.Resume(ctx, projections, tenants, follow...)`** runs in the background of each `serve` once its services are made (and its work is not held). In every tenant and the global one it resumes the projectors, then calls the `Follow` functions it is given: those of applications' drafts, versions and installs, entity types, prefabs and records. A tenant that fails is tried again a minute later.
- **`Projections.ResumeAll(ctx, tenant)`** resumes every projector of the registry and every installed application's that has a durable consumer in the tenant.
- **`project.Resuming(ctx)`** is a context under which `Follow` and `FollowNew` start only a follower that has run in the tenant before. One that never ran is left for its first use: made then, it would read the tenant's whole history for work nobody has asked for.
- **Several processes**: each resumes what was there when it started. What one process begins later is shared by another only when that one needs it or starts.
- **Nothing was lost before this**: what waits stays in the stream, and is handled in order by the first server that has this, at its start.
