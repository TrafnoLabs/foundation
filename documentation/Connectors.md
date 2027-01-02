# Connectors

Services outside the tenant (a mail server, an HTTP API, a SaaS), described by metadata and called from blueprints. A **contract** is a named, versioned API of operations and events. A **connector type** implements contracts. Every call is a NATS request/reply message on the **connector bus**, answered by a **connector adapter** that may run in the server's process or in another process on another machine. Built as Forge's part 7b ([forge 007b-ConnectorRegistry.md](../../forge/documentation/plans/archive/007b-ConnectorRegistry.md)), slice 46. Connections (settings and secrets, sessions, event sources) come with 7c, and scripted connectors with 7d.

## Built in slice 46

### Packages

| Package | What it holds |
|---|---|
| `features/connectors` | The metadata (`Contract`, `Operation`, `EventDef`, `CallbackDef`, `Type`, `SurfaceInfo`, `Meta`), typed errors, subjects and headers, the metadata check, the tool mappings, announcements and discovered contracts in KV, the `Registry`, the `Dispatcher`, the `connector` resource type and the `connectors.*` queries |
| `features/connectors/adapter` | The adapter runtime: `Serve(ctx, nc, Options)`, `Impl`, `Session`, `Context`, `Connection`, and the interfaces declared for later parts (`Watcher`, `Describer`, `Receiver`, `Registrar`, `Surface`, `Gateway`) |
| `features/connectors/nodes` | *Call connector* (`connector.call`) and *On connector event* (`connector.on`) |
| `features/connectors/connectorstest` | The test contract `test.echo@1` and the builtin test types `test.echo` (no connection) and `test.secure` (a connection with a secret password), with their adapter options. Test code only. |

### Contracts and types

- **A contract** (`Contract{ID, Version, Meta, Operations, Events}`) is referenced as `id@version` (`Ref`, `ParseRef`). An incompatible change is a new version beside the old (07b question 2). A node names its version, and a type implements one version of each contract.
- **An operation** has `id`, `title`, `description`, `args` and `result` (JSON Schemas, type object), `examples` (args with their result), `effect` (`read`, `write` or `send`), `destructive` (07b question 8), `key` (the arg that makes it idempotent: a top-level field or a dotted path to a nested one, such as `mail.transport` `send`'s `message.messageId`, read by `KeyOf`; added with Forge's 7e), `errors` (the codes it may return), `callbacks` (events that answer it later, each with a `correlate {result, event}` pair of field paths) and `remote` (a discovered operation's outside name).
- **An event** has `id`, `title`, `description`, `payload` (a JSON Schema, type object), `example`, `idFields` (the payload fields that make it unique, its future `Nats-Msg-Id`), `delivery` (`watch`, `callback` or both) and `subscription` (the service's own name for it).
- **A type** (`Type`) has `id`, `contracts` (refs with versions), `meta`, `settings` (Configuration's schema language; fields of type `secret` go to `SecretStore` with 7c), `noConnection`, `source` (`builtin` or `scripted`), `discovers` (its contract comes from each connection) and `receives` (a callback scheme: `stripe`, `github`, `standard-webhooks`, `hmac-sha256`).
- **Builtin contracts and types** are contributions to the `connector.contract` and `connector.type` points (`BuiltinContract`, `BuiltinType`), registered with `connectors.ContributeBuiltins(reg, source, contracts, types)` from a feature's `Contribute`. `serve.go` declares both points. Foundation's server has no builtin types; Forge's contributes the mail contracts and `mail.mime` (Forge [MailConnectors.md](../../forge/documentation/MailConnectors.md#built-in-part-7e)).
- **Errors** (`*connectors.Error{code, message, retryable, retryAfter}`) use the codes `auth`, `notFound`, `conflict`, `invalid`, `rateLimited`, `unavailable`, `notSupported` and `refused` (forge 35f-7). `Errorf` makes `unavailable` and `rateLimited` retryable. The error has `Retryable()` and `RetryAfter()`, so `jobs.Classify` retries a job that fails with a retryable one. `AsError` turns any other error into a non-retryable `unavailable`.

### The metadata check

`CheckContract`, `CheckType` and `CheckSurface` return problems at paths such as `operations.echo.args.properties.text`. They check:

- **Metadata everywhere:** a title, a description for a model and tags on the contract and type; a title and description on each operation and event; a description on each top-level field of args, result and payload.
- **Ids:** dotted words of letters, digits and `-`, never `_` (subject tokens map `.` to `_`). A type may not be called `surface`.
- **The tool shape:** `<contract>.<operation>` is at most 64 characters. Args and result are objects at the top, with no `oneOf`/`anyOf`/`allOf`/`not` there, and no `$ref`, `$defs`, `definitions`, `patternProperties` or `$dynamicRef` anywhere.
- **Examples:** at least one per operation, whose args and result pass their schemas (`tools.CheckArgs`); each event's example passes its payload.
- **Names that must exist:** a `key` names an arg; `idFields` name payload fields; a callback names a declared event, and its correlation names a field of the result and of the event's payload.
- **Types:** they name contracts with versions, never two versions of one contract, contracts that exist (when given a lookup), a settings schema that parses, and a known callback scheme.

`apps/tools`' `TestMetadata` runs the check over every builtin contract and type, and `TestMetadataRefusesBadConnectors` shows it failing. The registry runs the same check on every announcement.

### Tool-shaped metadata

These pure functions of the metadata each have golden files in `connectors/testdata/golden` (rewrite them with `go test ./features/connectors -update`):

- `ToolSpec(contract, op)`: a `tools.Spec` named `<contract>.<operation>`, with source `connector` and the effect mapped (`ToolEffect`: `read`→`read`, `write`→`write`, `send`→`external`).
- `MCPTool(contract, op)`: an MCP `Tool` of revision `MCPRevision` (2025-11-25). It has the wire name (`.`→`_`), `inputSchema` and `outputSchema`, and `annotations`: `readOnlyHint` for read, `destructiveHint` for a destructive write, `idempotentHint` for a keyed or read operation, `openWorldHint` for send. Each test operation's tool validates against the MCP schema's `#/$defs/Tool` (`testdata/mcp-2025-11-25.schema.json`). `MCPError` gives a typed error as a failed tool result (`isError`).
- `FunctionSpec(contract, op, vendor)`: Gemini's `functionDeclarations` entry, Claude's tool (`input_schema`) and OpenAI's function tool, for `gemini`, `anthropic` and `openai`.
- `OpenAPI(contract)`: an OpenAPI 3.1 document. Each operation is `POST /<operation>`, its args the request body, its result the 200 and a typed `Error` the default response. Its callbacks are operation `callbacks`, keyed by `{$request.header.Cx-Hook-Url}`. The contract's events are top-level `webhooks`. `x-effect`, `x-destructive`, `x-idempotency-key`, `x-errors`, `x-delivery`, `x-id-fields`, `x-subscription`, `x-correlate`, `x-contract` and `x-tags` keep what OpenAPI has no word for, so 75e can read the document back. The test contract's document validates against the OpenAPI 3.1 schema (`testdata/openapi-3.1.schema.json`).

### The connector bus: protocol

The bus is plain NATS with JSON bodies, so an adapter could be written in any language (07b question 5). This is the protocol in full; iteration 75 adds the `cx.in` subjects to it.

**Tokens.** An id in a subject is its token: `.` replaced by `_` (`mail.imap` → `mail_imap`).

**Subjects:**

| Subject | Kind | What |
|---|---|---|
| `cx.call.<tenant>.<type>.<connection>.<operation>` | request/reply | A call. `_` is the connection of a type that needs none. |
| `cx.event.<tenant>.<connection>.<contract>.<event>` | JetStream, `CX_<tenant>` | A connector event (7c), pushed or polled alike |
| `cx.changed.<tenant>.<connection>` | plain | Drop the connection's sessions. Adapters obey it, but Foundation does not send it: a changed connection is told by `Cx-Revision` |
| `cx.discovered.<tenant>.<connection>` | plain | A connection's discovered contract changed |
| `cx.in.<tenant>.<exposure>.<method>`, `cx.in.notify.<session>` | reserved | The inbound gateway (75a). Nothing subscribes to `cx.in.>` yet. |

**Queue groups.** Every instance serving a type subscribes to `cx.call.*.<type>.>` in the queue group `cx.<type>`, so NATS gives each call to one instance. An adapter serving some tenants subscribes to `cx.call.<tenant>.<type>.>` instead.

**Request headers:**

| Header | Value |
|---|---|
| `Cx-Call` | The call id, a TSID |
| `Cx-Contract` | `id@version` (or `conn.<connection>` for a discovered contract) |
| `Cx-Principal` | The caller as `features.PrincipalRef` JSON (`{kind, userId, app}`); the tenant is the subject's |
| `Cx-Meta` | `features.Meta` as JSON, for usage attribution |
| `Cx-Trace` | The trace id |
| `Cx-Deadline` | RFC 3339 with nanoseconds. An adapter drops a request past it unanswered. |
| `Cx-Key` | The idempotency key, when the operation has one |
| `Cx-Revision` | What the connection's settings and secrets are now. A session opened with others is opened again (forge 099-101). |

The request body is the operation's args, a JSON object.

**Reply.** `{"result": {...}}` or `{"error": {"code", "message", "retryable", "retryAfter"}}` (`retryAfter` in milliseconds). Secrets never appear in a request or a reply.

**Announcements.** Each instance writes one value per type to KV `cx_adapters`, keyed `<type>.<instance>`, and one per surface, keyed `surface.<surface>.<instance>`. The value is `connectors.Announcement`: `{adapter, instance, type + contracts | surface, tenants?, at, expiresAt}`. Since forge 099-045 an instance writes them when it starts and every `ReannounceEvery` (200 s, so the bucket keeps them), and every `AnnounceEvery` (5 s) only its **heartbeat**: one announcement with neither type nor surface, keyed `_.<instance>`, whose `expiresAt` (`TTL`, three times that) holds for all the instance's values. `Books.Announcements` and the registry apply it; an adapter that still refreshes each value works as before. A graceful stop deletes them all; a killed process's values just expire. The bucket keeps an unrefreshed value for 10 minutes.

**Discovered contracts.** KV `cx_discovered_<tenant>` maps `<connection>` to `{contract, problems, at}`. The adapter writes it through `Context.PutDiscovered`, which leaves out the operations and events failing the check (listing them as `problems`) and publishes `cx.discovered.<tenant>.<connection>`. The contract's id is `conn.<connection>`.

**Callbacks.** KV `cx_hooks` (26b) maps `<hookId>` to `connectors.Hook{tenant, connection, type}`; only its shape is fixed here.

Slice 47 adds `cx.resolve`, `cx.status`, the ledger, locks, event sources and `CX_<tenant>` to the protocol: see [Built in slice 47 › Protocol additions](#protocol-additions).

### The registry

`connectors.NewRegistry(reg, js)` merges, per tenant:

- the builtin contracts and types;
- the types and surfaces announced in `cx_adapters`, each listed as `announced`;
- discovered contracts, read on demand.

Each process keeps a cache of `cx_adapters`, kept current by a KV watch: a cache of JetStream state, the same in every process. A ticker (1 s) notices announcements expiring.

- **Online.** A type is online while an announcement of it serves the tenant and has not expired. A builtin type with no adapter running is listed offline. A contract is online when one of its types is. `NeedsConnection` is set when some type implementing a contract needs a connection.
- **Refusals.** An announcement that cannot be read, or whose contracts, type or surface fail the check, is left out and logged once per revision with code `announcement_refused`, naming each problem.
- **`Catalog(ctx, tenant)`** lists contracts (with their source, types, online and needs-connection), types (with their source, direction `outbound`, online and instances) and surfaces (direction `inbound`).
- **`Contract(ctx, tenant, ref)`** takes `id@version`, `id` alone (its latest version) or `conn.<connection>`.
- **`Describe(ctx, tenant, ref)`** takes `contract:`, `connector:`, `surface:` or `connection:` refs.
- **`Changes(ctx)`** signals every change.

**Queries** (action `connector.read`, class read, on the tenant). Each sends the whole value again when the registry or a discovered contract changes it:

- `connectors.contracts {search?}`
- `connectors.types {contract?, search?, direction?}`
- `connectors.describe {ref}`

**The catalog.** `forge.catalog {area: "connectors"}` lists `contract:<id@version>` and `connector:<type>` items, tagged `offline` when they are. `forge.describe` takes those refs. With no registry (tests), it lists the builtins, offline. `ForgeDeps.Connectors` is the registry.

### The dispatcher

`connectors.Dispatcher{NC, Registry, Connections, Timeout}` is the caller's side. It holds no state, and any process may call any connector. `Call(args, Call{Contract, Operation, Connection, Args})`:

1. finds the contract and operation (a missing one is `notSupported`) and checks the args against the operation's schema (`invalid`);
2. resolves the type:
   - a connection's type comes from `Connections.TypeOf` (7c; until then it is given, and `notSupported` without it), and must implement the contract;
   - a discovered contract names its connection;
   - otherwise it takes a type implementing the contract that needs no connection, an online one first;
3. sends the request with the headers above and a deadline (`Timeout`, default 30 s, or the context's earlier one);
4. returns the reply.

A call no adapter serves gets NATS's *no responders* at once and returns retryable `unavailable`; so does a timeout. The dispatcher never retries: a job does. The ledger for keyed operations, `use` on the connection, and the connection status change on `auth` come with 7c.

### The adapter runtime

`adapter.Serve(ctx, nc, Options{Name, Types, Contracts, Impls, Surfaces, Tenants, Resolve, AnnounceEvery, TTL, MaxConcurrent})` serves until `ctx` ends. The same code runs in-process, on the server's own NATS connection (07b question 3: always through NATS), and in an external binary.

- It refuses options where a described type has no `Impl`, or an `Impl` has no type.
- It subscribes to each type's calls in its queue group and runs up to `MaxConcurrent` (64) calls at once.
- It refuses a call for a contract the type does not implement (`notSupported`), and drops one past its deadline.
- **Sessions.** It opens one session per tenant, type and connection with `Impl.Open(ctx, conn)` and keeps it until a call carries another `Cx-Revision`, `cx.changed` names the connection or the adapter stops. `Options.Resolve` gives the connection's settings, secrets included; 7c's `cx.resolve` replaces it (07b question 4). `Connection.Settings` is never marshalled, and nothing logs it.
- **Calls.** `Session.Call(ctx, op, args)` runs one. A `*connectors.Error` is replied as it is; any other error, or a panic, is `unavailable`.
- **`adapter.Context`** carries the caller's `ServiceArgs` (principal in the subject's tenant, Meta), the call id, contract, operation and key, and a logger carrying the trace. The tenant's file store and the ledger writer join it with 7c.
- **Announcements** are written at once, then kept online by the instance's heartbeat every `AnnounceEvery`. A stop unsubscribes, waits for running calls, deletes its announcements and closes its sessions.
- **Surfaces.** `Surfaces` are announced, and each `Listen` runs with a `Gateway` that refuses every request (`notSupported`) until 75a. `Watcher` is run by 7c, `Describer` by 75c, and `Receiver`/`Registrar` by 26b; they are declared only.

`serve.go` (Foundation's and Forge's) makes the registry and dispatcher. It starts an in-process adapter from `connectorImpls()` when that lists implementations: none in Foundation's; Forge's lists `mail.mime` (7e).

### Answering a callback

A carrier type whose vendor asks by callback what to do next, as Twilio does while somebody waits on the phone, implements `adapter.Replier`: `Reply(ctx, conn, callback) *Answer`, asked only after `Verify` accepted the callback, and beside its events, not in their place. The hook endpoint sends the answer as `text/xml`, and nothing else, under a content policy that runs nothing. Anything else, or a type without it, is the empty 200 as before (forge 63c-6a).

### Nodes

- **Call connector** (`connector.call`, *Connectors*, `Effects`, `External`). Its config is `{contract, operation, catchRetryable?}`, and `Normalize` completes it from the registry when the node is added, changed or imported:
  - `contract` becomes `id@version`;
  - `inputs` is one pin per top-level arg, typed `string`, `number`, `bool` or `json`, optional unless required (a nested object is one `json` pin, 07b question 1);
  - `outputs` is one pin per result field;
  - `connection` is set when some type needs a connection (not for a discovered contract, whose connection is in its id);
  - `effect`, `title`, and `sample` (the first example's result).

  Its pins are exec in, an optional `connection` input, the args, exec out, the exec *Error* (`failed`), the result fields and `error` (the typed error). It sends the call through the dispatcher as the run's principal. A typed error leaves by *Error*, except a retryable one, which fails the run so a job retries it, unless `catchRetryable`. `NodeType.SampleFor` (new) gives a stubbed run the operation's result example, so `forge.test` and `bp.test` stub it with no adapter.
- **On connector event** (`connector.on`, an `app.trigger` event node, allowed in the trigger kind). Its config is `{contract, event, connection?}`; its outputs are `connection`, `event` and the payload's fields, from `Normalize`. The job runner runs it from `CX_<tenant>` with 7c.
- **`bp.import`** now normalizes each node it can. A config that cannot be normalized, such as a *Call graph* whose callee is imported later, is kept as exported.

### Decisions

Answered before building (2026-11-11), each with its proposal: questions 1 (nested objects as one pin), 2 (versions side by side), 4 (`cx.resolve` in 7c), 5 (the protocol written here, the Go runtime only), 6 (the bidirectional shapes here, the gateway and adapters in 55), 7 (claiming declared contracts in 75c), 8 (`destructive`), 9 (no durable wait for a callback) and 10 (callback metadata and interfaces here, the endpoint in 26b). Question 3 (always through NATS) was the user's direction.

Decided while building:

1. **Online by `expiresAt`, not KV TTL.** A KV entry that expires sends no watch event, so each announcement carries its own `expiresAt` and the registry checks it on a ticker. The bucket's 10-minute TTL only clears entries out.
2. **`Announcement` carries its contracts.** An external adapter's contracts reach the registry with its type, and the registry checks them together.
3. **The dispatcher picks a type for connectionless calls**, an online one first. With connections (7c) the connection decides.
4. **The Error exec pin is `failed`**, since the data output `error` takes that id.
5. **A retryable error fails the run** unless *Catch retryable* is on, so a job retries it with backoff without wiring.
6. **Pins come from `Normalize`** (like *Call graph*): the config carries them, so a graph resolves without the registry, and a contract change shows when the node is next normalized.
7. **The `connector.contract`/`connector.type` contributions wrap the metadata** (`BuiltinContract`, `BuiltinType`), since contributions embed `extensions.Descriptor`.
8. **A test JSON Schema validator** (`santhosh-tekuri/jsonschema/v6`, test-only) checks the MCP tool and OpenAPI document against the published schemas, kept in `testdata`.

### Decisions to review after seeing it

- The *Connectors* palette, and how a call node with many pins reads (07b ★).
- Whether a discovered contract's operations read well beside declared ones (first seen with 75c).
- Retryable errors failing the run by default (decision 5).

### Verification

`go test ./features/connectors/...`:

- the test contract and types pass the check; the check refuses a 70-character name, a `$ref`, non-object args, a top-level `oneOf`, an undescribed operation or field, a bad correlation on either side, an id with `_`, a bad example, a bad delivery, a key naming no arg, a type without a version and a type with two versions;
- each test operation's `ToolSpec`, `MCPTool` and three `FunctionSpec`s match their golden files, and the MCP tool validates against the MCP schema, which refuses a string input. The OpenAPI document matches its golden file and validates as OpenAPI 3.1, with `webhooks` and `callbacks`;
- **in-process:**
  - `describe` gives the contract with both types (offline, then online);
  - `echo` returns its result;
  - `fail` returns `notFound` (not retryable) and `rateLimited` (retryable);
  - bad args are `invalid`, and an unknown contract is `notSupported`;
- **no adapter:** `unavailable` at once and retryable; after an adapter starts, the call succeeds;
- **two instances:** 40 calls are shared between them. With 60 concurrent calls and one instance stopped after 20, every call is served after retries;
- **external process:** the test binary run again as a helper, connected over TCP. Its type is announced and online, and calls reach it. Killed with no goodbye, the type goes offline when its announcement expires, and calls are `unavailable`;
- **secrets:** a tap on `>` and the logs at debug, during calls on a connection whose settings hold a secret (including a failed call and an unknown connection), never see it;
- **refusals:** a bad announcement (an undescribed operation) is refused and logged with its path; a good one beside it is listed;
- **queries and both directions:**
  - a stub surface (its `Listen` blocking until canceled, the gateway refusing) is listed by `connectors.types {direction: inbound}`;
  - `connectors.contracts` turns online when an adapter starts;
  - `connectors.describe {ref: connection:42}` gives the discovered contract without its 70-character operation, listed under `problems`, and follows a rediscovery;
  - nothing is sent on `cx.in.>`.

`go test ./features/connectors/nodes`, on the live core, drafts, engine and a job runner:

- *Call connector*'s pins follow the schemas (`then connection? text repeat? options:json?` in, `then failed text length by error` out); an unknown operation is refused by `bp.setConfig`;
- in a job, with no adapter, the job retries; once an adapter starts, it is done with the result;
- a `notFound` takes *Error* once and the job is done; a `rateLimited` retries;
- `forge.test` stubs the node with `hihi`, the example's result, with no adapter;
- a discovered `conn.77` gives pins without a connection input.

`apps/tools`' `TestMetadata` checks the builtin contracts and types, and `TestCatalog` the `connectors` area and `forge.describe` of `contract:` and `connector:` refs.

In Forge, the Blueprint Editor was checked in headless Chromium. The setup was a scratch program running a NATS server with a listener and the test adapter, with `serve --nats-url` pointed at it, the way an external adapter runs. On a server-action graph:

- the Palette's *Connectors* category listed *Test echo: Echo*, *Fail* and *Start a job*; *On … Finished* is left out, since that kind allows no trigger node;
- double-clicking *Echo* and dragging *Fail* onto the canvas drew their pins from the schemas, required inputs marked until connected;
- the details panel showed the contract and operation.

### Not built

- ~~Connections, `cx.resolve`, `use` checks, the ledger, status on `auth`, event sources, `CX_<tenant>` and *On connector event* starting triggers~~: built in [slice 47](#built-in-slice-47). The *Connection* picker in *Call connector*'s details panel is still to build.
- ~~Scripted types in the registry (7d)~~: built in slice 48. ~~The mail contracts (7e)~~: built in Forge ([MailConnectors.md](../../forge/documentation/MailConnectors.md#built-in-part-7e)); the SMTP, IMAP and POP3 types are 7f to 7h.
- `bp.check` re-normalizing nodes when an announced contract changes, and the editor redrawing pins at once. A change shows when the node's config is next set or the graph is imported.
- A *Call connector* in a chat tool asking for approval by its operation's effect (graph tools ask by their own `asks`).
- The gateway, exposures, MCP and tool adapters, discovery, the hook endpoint and registration (iteration 75).
- Authorization between processes (per-adapter NATS users).

## Built in slice 47

Forge's part [7c](../../forge/documentation/plans/archive/007c-Connections.md): connections, sessions and event sources. Packages: `features/connectors/connections` (the connections themselves, Foundation's side of the bus and of event sources), additions to `features/connectors` (`State.go`: subjects, buckets, the ledger, locks, the event stream) and `connectors/adapter` (`sources.go`: leases and `Watch`), the `connection` field type in `records`, the `connection.form` primitive, and in the live core the commands' `Seal` and `NoTool` and the trigger events' `Stream` and `Accept`.

### Connections

A connection is one configured use of a connector type, a **definition** on the `def` stream (target type `connection`, projection `connectors.connection`, keyed `connection.<id>`): `{id, name, type, owner (tenant or user:<id>), settings, secrets (field → version), status (ok, error, disabled), lastError, checkedAt, options {pollInterval, since, paused}, createdAt, createdBy, updatedAt}`.

- **Commands**, every one an op of the operation log with its inverse: `connection.create {type, name, owner? (me, the default, or tenant), settings?, secrets?, options?}` (its inverse a delete), `connection.update {settings? (a merge, null removes), secrets? (a value replaces, "" keeps, null clears), options?}` (clears an error status; its inverse restores each changed setting, secret reference and the options), `connection.rename`, `connection.disable`/`connection.enable` (each the other's inverse), `connection.delete` (irreversible: its secrets are forgotten) and the internal `connection.setStatus {status, error}`. Each create and update is checked whole against the type's settings schema (`connections.FieldsOf`: Configuration's schema language, the top-level `secret` fields being the secrets).
- **Secrets are sealed by the bus.** `live.Command.Seal` runs after the authz and argument checks and before the command is decided or logged: each secret value goes to the `config.SecretStore` under a new version (`SecretRef{tenant/<t>, connections/<id>, <field>/<version>}`), its placeholder into KV `cx_secrets_<tenant>` at `<connection>.<field>.<version>`, and the arguments keep `{"$ref": <version>}`. So events, ops, `forge.apply` batches and undo carry only references; old versions stay (an undo restores one) until a delete purges them. Seal checks `manage` first, so a refused command stores nothing; in a dry run it stores nothing. `connection.create` and `connection.update` have no tool (`live.Command.NoTool`): a tool call records its arguments.
- **Access**: the resource type `connection` (`read`, `use`, `manage`; `Owned`, fenced by `user`). A user's own connection is at `tenant:<t>/user:<u>/connection:<id>`: used and managed by that user alone (`connections.CheckAccess`; an administrator sees that it exists). A tenant connection is at `tenant:<t>/connection:<id>`, made by holders of `connection.manage` on the tenant (class `admin`: *Owner*, *Administrator*), used with `use` (class `execute`). An app role may be granted either on one connection.
- **Queries**: `connections.list {type?, contract?}` and `connections.describe {id}` give `connections.View` (each secret only `{set: true}`), checked for `read`. `connection.test {id}` (a call ending with one `result` event, and a tool) sends the type's `check` operation as the caller and records the status.
- **The `connection` field type** holds a connection's id, optionally only of types implementing `contract` (id@version); reading the record never reads a secret. An app's export leaves its values out of the seed, and an import clears them for the tenant to fill.

### Calls on a connection

- The dispatcher's `Connections` is `connections.Connections`: `TypeOf` checks `use` as the run's principal (agents included) and refuses a disabled or errored connection (`unavailable`, not retryable; `connection.test` may call an errored one). Adapters trust this check.
- **The ledger**: for an operation with a `key`, the dispatcher reads KV `cx_ledger_<tenant>` (`<connection>.<operation>.<sha256 of the key>`, TTL 30 days) before sending; a hit returns the stored result with no request. The adapter writes the entry through `Context.Accepted(result)` the moment the outside service accepts the request, and the runtime writes it after a successful call if the type did not.
- **Status**: `Dispatcher.Failed` is told of each typed error a reply carries. `auth` commits the connection's `error` status (which stops its event source until it is updated); `unavailable` and `rateLimited` are kept as its last error. Only a change is committed.
- **Sessions** live in the adapter instance that receives the call: one per connection, opened on demand with the settings from `cx.resolve` (or `Options.Resolve`), closed when idle (`Options.IdleTimeout`, 5 minutes) or when the connection was changed (`Cx-Revision`).
- **Exclusive types** (`Type.Exclusive`, POP3 in 7h) run each call under the connection's lock in KV `cx_locks_<tenant>` (created only if absent, released by revision, gone after 2 minutes if its holder dies), on a session opened for it and closed after. A waiter wakes on the lock's release (a KV watch), else retries every 250 ms; one that cannot take it before its deadline is `unavailable`.

### Event sources

- **Which sources run.** KV `cx_sources`, keyed `<tenant>.<connection>`: `{tenant, connection, type, contracts, pollInterval, since, revision, at}`, for each connection that is ok, not paused, of a type implementing a contract an installed trigger's *On connector event* names (unfiltered, or filtered to it), and that the trigger's app may use. `connections.Reconcile` computes it from the installs and connections projections and writes only what differs; every server process runs it (`connections.Start`) from a follower on connection and install events (`connectors.sources`, one durable consumer shared by all) and once a minute. The same follower purges a deleted connection's secrets. `revision` hashes the settings, secret references and options, so a change restarts the source.
- **Who runs it.** Each adapter instance serving a type with watched events watches `cx_sources` and contends for a lease in KV `cx_leases` (`<tenant>.<connection>`, created only if absent, refreshed with the revision it holds every `LeaseEvery`, TTL 15 s): `{adapter, instance, host, since, lastError, lastErrorAt}`. It takes a new lease only while it holds fewer than its share, sources of the type ÷ its live instances in `cx_adapters`, plus one; running sources are never handed over. A holder that has not refreshed for TTL − `LeaseEvery` stops its `Watch`, so two never run; a stopped instance deletes its leases at once.
- **Running it.** The holder opens its own session (under the lock for an exclusive type) as the tenant's service principal and calls `Watch(ctx, cursor, emit)` with the cursor from KV `cx_cursors` (`{cursor, at, lastEvent}`) and `Context.Since` from the connection's window. A push connector's `Watch` runs until cancelled; a poll connector's returns and is called again after the poll interval (1 minute by default). An error backs off from 1 s to the interval; an `auth` error is sent on `cx.status` for Foundation to commit.
- **Once and in order.** Each emitted event is published to `CX_<tenant>` with `<connection>:<event>:<id>` as its message id (a hash of its payload when it has no id), then its cursor is stored. A new holder resumes from the stored cursor; an event emitted again after a crash between the two is dropped by JetStream within the stream's duplicate window (2 minutes, `connectors.EventDuplicates`). The stream keeps events 30 days.
- **Triggers.** *On connector event* is a trigger event with its own stream (`livenodes.TriggerEvent.Stream`, CX_<tenant>): a trigger's durable consumer filters `cx.event.<tenant>.<connection or *>.<contract>.<event>`. A trigger filtered to a connection its app may not use is refused, with the reason in the runner's warning, and does not run; an unfiltered one skips (`TriggerEvent.Accept`) the events of connections its app may not use. Its outputs are the payload's fields, `connection` and `event {contract, name, id, payload, at}`. A message in `CX_<tenant>` is a `live.Event` (type the event, target `{cx, <contract token>, <connection>}`, data the payload, `commandId` the event's id), so the job runner's trigger code serves it unchanged.
- The live `connectors.sources` query (`job.manage`) lists them with their holder, cursor age, last event and last error, and whether an adapter serves the type; Administration › Jobs shows it under *Event sources*.

### Protocol additions

| Subject or bucket | Kind | What |
|---|---|---|
| `cx.resolve.<tenant>.<connection>` | request/reply, queue `cx.foundation` | An adapter asks for a connection's settings: body `{type}`, reply `{type, settings}` with the secrets in place, or `{error}`. Answered only for a connection of the type asked. Until authorization between processes is built, this channel is as trusted as the cluster. |
| `cx.status.<tenant>.<connection>` | request/reply, queue `cx.foundation` | An event source's error: body `{error {code, message}}`; an `auth` one marks the connection errored |
| `cx.event.<tenant>.<connection>.<contract>.<event>` | JetStream `CX_<tenant>` | An event as a `live.Event`; header `Cx-Contract: id@version`; `Nats-Msg-Id` `<connection>:<event>:<id>` |
| `cx_sources` | KV | `<tenant>.<connection>` → the source (Foundation writes) |
| `cx_leases` | KV, TTL 15 s | `<tenant>.<connection>` → its holder (adapters write) |
| `cx_cursors` | KV | `<tenant>.<connection>` → where it resumes (adapters write) |
| `cx_ledger_<tenant>` | KV, TTL 30 days | `<connection>.<operation>.<key hash>` → `{result, at, callId}` |
| `cx_locks_<tenant>` | KV, TTL 2 min | `<connection>` → the holder of an exclusive connection |
| `cx_secrets_<tenant>` | KV | `<connection>.<field>.<version>` → the SecretStore's placeholder, never a value |

Every connector type that needs a connection should implement a contract with a `check` operation (a sign-in and a no-op): `connection.test` sends it, and is `notSupported` without one. The test contract has one.

### The Connection form

The primitive `connection.form` (`frontend/common/src/ui/renderers/connectors/ConnectionForm.tsx`; props `connection`, `contract`, `exclude` (types the page connects in a way of its own, forge 099-050), `owner`, `saveLabel`, `disabled`; events `saved {id}`, `tested {ok, error}`) picks a connector type implementing the contract (an offline one marked), draws its plain settings with Configuration's `SchemaField`, its secrets as write-only password fields (a stored one is *Set: leave empty to keep it*), and has *Test* and *Save*, then goes on editing a connection it made. It sends `connection.create`/`connection.update` with `{secret: true}`, which records the frame in DevTools' Live tab with each secret as `•••`. A `connection` field's editor picks among `connections.list {contract}`. Forge's starter library wraps the primitive as the *Connection form* prefab. `start` (forge 393g) is what a new connection begins with: a type, a name and settings.

### Decisions

Answered before building (the user, 2026-11-11), each as proposed: question 1 (connections are definitions on the `def` stream), 2 (tenant connections made by holders of `connection.manage`; an app role may be granted it on one connection), 3 (an instance takes leases up to its share plus one, no rebalancing).

Decided while building:

1. **Secrets sealed by the bus** (`Command.Seal`), versioned, so no event, op or undo ever carries a value and a refused or failed command leaves at most an unreferenced version.
2. **Sources, leases and cursors in single buckets keyed `<tenant>.<connection>`**, not one per tenant as the plan had: an adapter instance watches every tenant's sources, and a KV watch cannot span buckets. The ledger, locks and secrets stay per tenant.
3. **A user's own connection is theirs alone for `use` and `manage`**, even for an administrator, who sees that it exists (the iteration's question 7 proposal for mail accounts).
4. **"Refused at install"** for a trigger on a connection its app may not use means the trigger does not run and the runner warns why, as for *On record changed* on a type the app may not read; `app.install` itself is not refused.
5. **`connection.update` clears an error status**, so fixing a password restarts the source; `connection.enable` clears one too.
6. **Status commits only on a change**, so a flaky service does not fill the `def` stream; `checkedAt` is set by each status commit and by `connection.test`.
7. **Connector events are `live.Event`s** in `CX_<tenant>`, so the job runner's trigger consumers needed only a stream opener and an accept hook (`TriggerEvent.Stream`, `Accept`), and job ids stay `<app>-<trigger>-<seq>`.
8. **A source's session is its own**, apart from the call pool, since a push `Watch` holds its connection open.

### Decisions to review after seeing it

- ★ The Connection form for a type with many settings (seen with the test type's six fields: each `SchemaField` row keeps room for its source badge, which a connection never has).
- Whether an event re-emitted more than 2 minutes after its first publish (a cursor lost for longer) should be deduplicated further than the stream's window.

### Verification

`go test ./features/connectors/connections` (all seven three times in a row), on the live core, drafts, installs, a job runner and adapters on their own NATS connections:

- **secrets:** a connection made with a secret, echoed through, updated with an empty secret (kept) and a new one (replaced): the secret is in no command result, event or op on the `def` stream, query result (`connections.list`/`describe` say `{set: true}`), log line at debug, `connection.test` tool result, or message on the bus but the replies to `cx.resolve`; a delete purges every version from the store;
- **use:** with a policy installed, a user's own connection is refused to another *Editor* and to an *Administrator*; an *Editor* cannot make a tenant connection, an *Administrator* can and an *Editor* uses it; *On connector event* filtered to another's connection is refused for the app, an unfiltered one gives `cx.event.1.*.test_echo.finished` and skips that connection's events;
- **event source:** an installed trigger on `test.echo@1 finished`, a tenant connection with three events whose third stores no cursor, polled every second: the trigger runs three times though event 3 is emitted on every pass; the holder (adapter *a*) shown by `connectors.sources` is stopped and an adapter in another connection takes the lease and resumes from the cursor, still three; raised to five events, each of the five reaches the trigger once; paused, the source is gone;
- **exclusive:** ten concurrent calls on a `test.exclusive` connection served by two instances: all succeed, never two sessions open at once;
- **ledger:** `start {id: k1}` is served once; the same call from another process's dispatcher returns `j-k1` with no message on `cx.call.>`; another key is served;
- **auth:** a refused password on a call marks the connection `error`, after which calls are refused (not retryable) and an installed trigger lists no source; an update clears it, the source's own `auth` failure (sent on `cx.status`) marks it again and removes the source; another update restores it; `connection.test` records ok;
- **undo:** each of six commands (settings, a secret, options, rename, disable, enable) undone by its inverse restores the connection exactly, and done again gives the same state; delete is irreversible.

`go test ./features/connectors/...`, `./features/jobs`, `./features/live/...`, `./features/apps/...` and `./features/records/...` pass (records/search builds only with `build.sh`); `apps/tools`' `TestMetadata` checks the connection commands, queries, tool and the `connection.form` primitive.

In Forge, in headless Chromium, with a scratch NATS server running the test adapter and `serve --nats-url` against it: the *Connection form* prefab's Canvas (Interact) listed the three test types, drew *Test secure echo*'s settings and its *Password* field, saved a new connection (`connections.list`: `"secrets":{"password":{"set":true}}`), then showed it with its status, the password as *Set: leave empty to keep it*, and *Test* answered *The connection works* through the external adapter, settings resolved over `cx.resolve` from the cipher store. The secret was in neither the server's log nor any file under the data directories.

### Not built

- The *Connection* picker in *Call connector*'s details panel, and a *Connections* administration view (apps embed the form).
- Pushed events at a hook URL, registration with the service and backfill after a gap (26b).
- Several sessions per connection in one instance (one session serves concurrent calls).
- Authorization between processes, which `cx.resolve` waits for.

## Built in slice 48

Forge's part [7d](../../forge/documentation/plans/archive/007d-ScriptedConnectors.md): scripted connectors, connector types an app declares in its manifest and implements in blueprints. Packages: `features/connectors/scripted` (the `connector.op` kind, its nodes, *Emit connector event* and the scripted adapter), additions to `apps` (the manifest's `connectors`, their check, the version's pinned graphs), `apps/manifests` (the keyed list, publishing their graphs, lint), `apps/installs` (`app.installs` lists them), `connectors` (`EventID`, `PublishEvent`, the registry's `scripted` source) and `connectors/connections` (disabling the connections of removed types).

### The manifest's `connectors`

A keyed list by `name` (`app.addConnector`, `app.updateConnector`, `app.removeConnector`, each an op with its inverse): `{name, title?, description, icon?, contracts: [id@version], settings? (Configuration's schema language; a field of type `secret` is sealed into the SecretStore like any connection's), operations: {<operation id>: <graph>}, watch?}`. `operations` merges per key (`null` removes one). Installed, the type is `<appId>.<name>` with source `scripted`, tags `scripted` and the app's id.

`apps.CheckManifest` (with the contracts in `apps.Env.Contract`, `apps.BuiltinContracts(reg)`: the `connector.contract` contributions, the contracts defined in Go):
- the name is letters, digits and `-`, and the type id passes `connectors.ValidID` (an app id with `_` cannot have connectors);
- the type passes `connectors.CheckType`, so the registry never refuses its announcement: a description, known contracts, one version of each, a settings schema that parses;
- every operation named is one of its contracts', answered by a `connector.op` graph owned by the app whose *Operation called* names that operation, and whose every *Return* gives only the result's fields and all of its required ones;
- `watch` names a `connector.op` graph whose entry is the watch entry.

An operation of its contracts with no graph is a **warning** of `forge.check` (`apps.ConnectorWarnings`): calling it answers `notSupported`. `app.publish` copies the operation and watch graphs into the version (`Manifest.ConnectorGraphs`, `Version.ConnectorGraph`, `Version.WatchGraph`), so an export carries them (question 2), and an import under another id renames `op-<app>-…` graphs as it does `cmd-` and `qry-`.

### The `connector.op` graph kind

- **Operation called** (`connector.operation`, config `{contract, operation}` or `{watch: true}`): outputs one pin per top-level field of the operation's args (from `Normalize`, as *Call connector*'s; a field named `settings`, `connection`, `caller`, `cursor` or `args` is read from `args`), `args` whole, `settings` (secrets included: the graph runs on the server), `connection` and `caller` (`{kind, tenant, user?, app?}`). The watch entry gives `cursor` in place of the args.
- **Return** (`flow.return`) gives the result's fields; **Return error** (`connector.returnError`, `{code, message, retryable?, retryAfter? (seconds)}`) ends the run with a typed error, retryable by its code's default unless the input says otherwise.
- It runs as **the app's principal** (`features.AppPrincipal`), so it reads and writes the app's records by commands; *Enqueue job*, *Cancel job* and *Upload file* allow the kind too (`livenodes.KindConnectorOp`).

### Raising events

**Emit connector event** (`connector.emit`, config `{contract, event}`, inputs `connection`, `payload`; output `id`), in `server.action`, `app.trigger` and `connector.op` graphs: only in a graph owned by an installed app that declares a type implementing the contract, for a connection of that type. The payload is checked against the event's schema; its id is the id fields' values joined by `|` (`connectors.EventID`, else a hash); it is published by `connectors.PublishEvent`, the code a builtin `Watch`'s events go through, so the message id `<connection>:<event>:<id>` keeps an event raised twice once. In a watch graph's run its events are held and published by the event source after the run, the returned cursor stored with the last (or alone when there are none).

### The scripted adapter

`scripted.Serve(ctx, nc, deps, tenants, Options)` runs in every process (`serve.go`, beside `connections.Start`). Per tenant it watches `apps.install` and, when the scripted types the installs declare change (`scripted.Types`), starts an `adapter.Serve` for that tenant alone (`Tenants: [t]`) over those types and their contracts, then stops the old one a second later, so no call meets *no responders*. Being an ordinary adapter, it **announces** the types in `cx_adapters` (which is how they reach the registry: `connectors.types` lists them with source `scripted` and they leave it at uninstall, the registry's subscribers told of both), answers calls in their queue groups (`cx.<type>`, shared by every process), resolves settings on `cx.resolve`, writes the ledger after a keyed call, and contends for their event sources' leases. A session reads the install at each call, so an upgrade's graphs answer the next call; it runs the operation's pinned graph through the engine (`TraceFailures`), `Trigger` `connector:<appId>.<name>`, and replies with its outputs or its typed error; a failed run is `unavailable` naming the run. A type without a watch graph has a source that only waits: its events come from the app's triggers.

**Uninstalling** an app, or an upgrade dropping one of its connectors, disables the connections of the removed types (`connection.disable` as the tenant's service principal, from the connections follower on install events); enabling one again is the user's choice once the type is back.

### Decisions

Answered before building (the user, 2026-11-11), each as proposed: question 1 (no scripted contracts here; 050-Workflows adds them) and 2 (the types travel with the manifest in an export).

Decided while building:

1. **Installed types reach the registry by announcement**, not by the registry reading installs: the scripted adapter is an adapter like any other, so online state, subscriptions, queue groups, the ledger and event sources needed nothing new, and `connectors` still does not import `apps`.
2. **One adapter per tenant**, since two tenants may install different versions of one app with one type id; announcements are per instance.
3. **The graphs run as the app's principal**, the caller given as `caller` (the plan said both: "as the call's principal" and "as the app's install principal"; the app's own records need the second).
4. **Only contracts defined in Go** (`connector.contract` contributions) may be implemented, not announced ones: an app's check must not depend on an external adapter being online.
5. **A secret setting is a field of type `secret`**, Configuration's schema language, as the builtin types' are (the plan wrote `"secret": true`).
6. **One graph per operation id**: an operation two of the connector's contracts declare (`check`) is answered by the same graph.
7. **Removed types' connections are disabled** by the connections follower that already follows install events, reading the old version for an upgrade.

### Decisions to review after seeing it

- ★ The Applications editor's Connectors tab (Forge [ApplicationsEditor.md](../../forge/documentation/ApplicationsEditor.md#built-in-part-7d)), once there are contracts defined in Go (7e).
- Whether a failed run should be `unavailable` (retried by a job) or not retryable: a bug in a graph is retried until the job dies.

### Verification

`go test ./features/connectors/...` (three times in a row), `./features/apps/...`, `./features/jobs/...`, `./features/live/...`, `./features/cognition/...`. In `connectors/connections`' `scripted_test.go`, the Stub app implements `test.echo@1` in blueprints as `stub.echo`, served by two scripted adapters on their own NATS connections beside the builtin `test.secure`:

- **same answers:** `echo` with and without `repeat` and `options.upper` gives the builtin's text and length through a connection to each type; `fail` with `notFound`, `conflict`, `rateLimited` and `invalid` gives the same code, message and retryability; `connectors.types` lists `stub.echo` as `scripted` with two instances;
- **ledger:** `start {id: k1}` three times runs its graph once; **check:** `connection.test` runs the check graph;
- **left out:** with only `echo` and `check`, `forge.check` warns of `operations.fail` and calling `fail` is `notSupported`, not retryable;
- **events:** an action of the Stub app emitting `finished` starts the Watcher app's trigger; the same event id twice starts it once; emitting on a `test.secure` connection is refused;
- **install:** the type is absent before install, listed after, gone after uninstall, the registry's subscribers told each time; its connection is disabled and a call on it refused;
- **refused:** `app.addConnector` naming a missing graph, a graph answering another operation, a graph of another kind or an operation no contract has is refused at `connectors[echo].operations.<op>` with a fix; a Return without the required `text` is refused.

In Chromium against Forge's server, the Applications editor's Connectors tab renders beside Commands and Queries with no console errors; the server defines no Go contracts until 7e, so the tab says so and a connector cannot be made from it yet.

## Built in slice 49

Built with Forge's part [7f](../../forge/documentation/MailConnectors.md#built-in-part-7f), for its mail domains (the user's direction, 2026-11-12: a tenant's mail domains are set at the tenant level, mail administrators add the tenant's accounts, and users' own accounts stay off those domains). Four generic additions, none of which knows about mail:

### Connector groups

- `Type.Group` names an access group shared by several types (Forge's `mail`: SMTP now, IMAP and POP3 next). `CheckType` takes one word, and refuses a group on a type that needs no connection.
- A **tenant** connection of a grouped type records the group when it is made (`Connection.Group`) and lives at `tenant:<t>/connectors:<group>/connection:<id>` (`connections.Resource(tenant, owner, group, id)`). `connection.manage` to make one is checked on `connections.Parent(...)`, `tenant:<t>/connectors:<group>`, both in `Seal` and in the decision. A user's own connection is unchanged, at `tenant:<t>/user:<u>/connection:<id>`.
- The `connectors` resource type (no actions) names the segment for grants and the Role Editor. *Owner* and *Administrator*, granted on the tenant, reach every group by inheritance; a role scoped to `connectors:<group>` reaches that group's connections and no others.

### Contributed built-in roles

`authz.ContributedRoles` (`authz.role`) lets a feature contribute a tenant role with fixed permissions, usually scoped (`config:mail/config.write`, `connectors:mail/connection.manage`): `authz.ContributedRole{Descriptor, Role}`, its id reserved in `FirstContributedRole`–`LastContributedRole` (100–999; one outside is left out with a warning). `Builtins` appends them as built-in tenant roles, so `IsBuiltin` covers them (neither edited nor deleted) and grants name them like any role. See [RBAC.md › Since slice 49](RBAC.md#since-slice-49).

### Connection validators

`connections.Validators` (`connection.validator`): `Validator{Descriptor, Types, Validate(args, Proposed) []FieldProblem}` checks what a settings schema cannot. `connection.create` and `connection.update` run the validators for the connection's type in their decision, after the schema check, on the connection as it would be (`Proposed{ID, Type, Owner, Group, Settings, Secrets}`: settings without secrets, and which secrets are set); problems refuse the command at their paths.

### Ref settings resolved for adapters

A type's settings field may carry Configuration's `ref` (`"<section>#<arrayPath>"`): its value is the key of an item of another section's list, the array schema's `key` (or `id`). The Connection form draws it with `SchemaField`'s `RefSelect`, a picker of the section's items. `cx.resolve` puts the item itself in the key's place (`connections.Settings` → `resolveRefs`, reading the section as the tenant's service principal through `Deps.Config` and `Deps.Extensions`), so an adapter in any process gets whole settings and never reads configuration. A key no item has any more fails the resolve (`ref_not_found`). `connections.RefItem(ctx, reader, reg, tenant, ref, key)` is the lookup, for validators too.

### Decisions

1. **Groups as a path segment**, not a permission per type: authz's scoped permissions and grant inheritance already give "this role manages these connections and no others", and a user's own connections are untouched.
2. **A contributed role is granted beside a member's role.** The connection commands' bus check (`connection.read` on the tenant) is held by every member's tenant role, so a role scoped to a group only adds; Forge's Mail administrator says so in its description.
3. **Refs are resolved by Foundation on `cx.resolve`**, the one place an adapter gets settings, rather than each adapter reading configuration: adapters may run outside the server.
4. **Validators run inside the decision**, so a refused command stores nothing (its secrets were sealed already, as for any refusal after `Seal`) and every client and tool gets the same problems.

### Decisions to review after seeing it

- The Connection form for a grouped type: the domain picker beside the server fields a tenant account leaves empty (the form shows every field to both kinds of owner).
- Whether connections listed to a Mail administrator should also show the users' own mail connections' existence, as an *Administrator* sees them.
- A domain removed from its section while accounts name it: their sessions fail to resolve (`ref_not_found`, refused as unavailable) rather than the change being refused.

### Verification

`go test ./features/connectors/...`, `./features/authz/...`, `./features/config/...`, `./features/apps/...` and `./features/jobs/...` pass. `TestGroupsRolesValidatorsRefs` (`connections/groups_test.go`), with the policy installed: a grouped test type `test.grouped` (group `grp`, a `ref` to a test section keyed `name`), a validator and a contributed role (id 100) scoped to `connectors:grp`:

- the role's holder (also a *Viewer*) makes a tenant `test.grouped` connection (recorded with group `grp`) and updates it, but cannot make a tenant `test.secure` one; an *Editor* and a *Viewer* cannot make a tenant grouped one; an *Administrator* can;
- the validator refuses a personal connection naming a profile, at `settings.profile`, and accepts one without;
- a call reaches an adapter in its own NATS connection with the profile's item in place of its key, the secret and the updated setting beside it; with the item gone, resolving fails with `not in test.profiles`.

### Not built

- Refs nested below the top level of a type's settings.
- Refusing a section change that leaves connections naming a missing item.

## Built in slice 50

Built with Forge's part [7i](../../forge/documentation/MailTestServer.md), the Mail test server, the first app made of scripted connectors over its own records. It needed three generic additions, none of which knows about mail (the user's answers before building, 2026-11-20: 7i questions 2 and 4), and one fix found while testing it.

### Connections of type

*Connections of type* (`connector.connections`, `scripted.NodeConnections`, config `{connector?}`, input `connector`; outputs `connections` and `count`) lists the connections of the scripted types the running graph's own app declares, each `scripted.ConnectionItem {id, name, type, owner, status, settings}`, by name, with settings and never secrets. Disabled and failed connections are listed with their status. It refuses a graph no app owns, an app that is not installed and running, and a connector name the app does not declare. It is the rule *Emit connector event* already follows: an app raising events on its own types' connections must be able to find them, and its principal is granted no connection (an app's triggers run as the app, which holds only its own roles). A pure, volatile node, allowed in every kind. `connections.All(ctx, store, tenant)` is the unchecked read it uses (`List` checks `read` per connection).

### Wait

*Wait* (`flow.wait`, `cognitionnodes.Wait`, config `{seconds}`, input `seconds`) pauses the run, at most `MaxWait` (5 minutes), then continues by *Then*; ending the run (a call's deadline, a cancelled job) ends the wait and the run. It has `Effects`, so pure kinds (command, query) refuse it. The user asked whether it should be promise-shaped (a `Promise<type>` output with *Then* and *Catch*). It is an ordinary exec node instead: every node already resolves before its *Then* fires, and a typed failure leaves by an exit of its own, as *Call connector*'s *Error* does, so there is no pin type to add. A pin type for work started and awaited later is worth adding only when something runs in parallel.

### Own changes in *On record changed*

A trigger skips the events its own app committed, so a trigger that changes what it watches does not run forever. *On record changed* now takes `ownChanges` (*Own changes too*, off by default): set, it starts on the app's own changes as well. `livenodes.TriggerEvent.Own(config)` says so for any trigger event, and the runner's skip honours it. The Mail test server needs it because its connector operations run as the app: a message appended or moved through a test IMAP connection must still raise `messageArrived`. Nothing its triggers do writes records, so they cannot loop.

### Fix: a trigger's record as of its change

*On record changed*'s `record` was read from the projection when the job started, which can be before the projector folds the event: `record` came out `nil` for a new record, or as it was before an update. It now settles the records projection first (`Projections.Settle`), so the record read holds the change. The event's stream sequence is not in the job's inputs (`live.Event.Seq` is `json:"-"`), so waiting for that one sequence was not possible. The Mail test server's scenario failed about one run in four without it, and none in twelve with it.

### Decisions to review after seeing it

- Whether *Connections of type* should also be allowed to list, read-only, connections of other types an app is granted `use` on (not needed yet).
- `ownChanges` on the other trigger events (*On event* is already the app's own events; schedules have no actor).
- Settling the whole records projection before each record trigger's run costs a consumer-info round trip or two; a sequence carried in the job's inputs would make it one read.

### Verification

`go test ./features/connectors/... ./features/jobs/... ./features/cognition/... ./features/records/nodes/... ./features/live/... ./features/apps/... ./features/ui/...` pass (`records/search` builds only with `build.sh`):

- `connections/scripted_test.go` `TestConnectionsOfTypeListsTheAppsOwnTypes`: the Stub app's action lists its two `stub.echo` connections (a user's own and a tenant one) by name, settings in, the secret out, and not the `test.secure` one; named `echo` it gives two, a connector it lacks and a graph no app owns are refused;
- `cognition/nodes/wait_test.go` `TestWait`: the config's seconds, the input over the config, a negative wait, text refused, a cancelled context ending a 60 s wait at once;
- `jobs/triggers_test.go` `TestTriggerOnItsAppsOwnChanges`: a note made by the app and one by a user start the `ownChanges` trigger twice and the other once, with the user's note;
- `apps/tools` `TestMetadata` checks both new nodes;
- the fix, in Forge: `TestIMAPAndPOP3` twelve times in a row and the Mail test server's package three times with `-race`.

## Built in slice 55

Built with Forge's part [7n](../../forge/documentation/MailApp.md), the Mail app's sync and sending. The app's triggers and jobs run as its own principal against connections people put on its account records, and its outbox attaches files people uploaded to drafts. Two rules, answered by the user before building (forge 07n questions 3 and 4, 2026-11-21), make that possible without making the app a service principal.

### Connections held by an app's records

A connection set in a `connection` field of one of an installed app's own entity types may be used by that app's principal (`connections.Held`, `Deps.CheckUse`), a user's own connection included, until no record of those types holds it.

- **Who lends it.** A record command that sets a connection field checks that its sender may use the connection (`data.Deps.UseConnection`, wired to `connections.UseConnection`; refused `forbidden` on `args.values.<field>`). So only someone who may use a connection lends it to the app: a user lends their own, and a holder of `connection.use` a tenant one.
- **Where it counts.** Every `use` check that may concern an app goes through `CheckUse`: `Connections.TypeOf` (each call), `connection.test`, a trigger filtered to a connection (`Subjects`), an unfiltered trigger's `Accept`, and `Reconcile`, which starts the event source of a connection an app's record holds (memoizing `Held` per app for the pass).
- **When it changes.** `connections.Start` adds a follower, `connectors.holders` (`FollowNew` on the `rec` stream, so only changes from its first start; the minute's pass covers the rest), that runs `Reconcile` after a change to a record of a type with a connection field (`HoldsConnections`), once the projection has it: a new account's POP3 source starts in about a second, and one whose field is cleared stops.
- **How it reads.** `Held` reads the install's entity types with connection fields and scans their records in the KV projection each time. Accounts are few; a type with many holding records would want an index (TODO below).

### Files held by a record the caller may read

The connector dispatcher vouches for files: `Dispatcher.Files` (wired in `serve.go` to `data.HeldFiles(recordDeps)`) walks a call's args for file references that name their holder, `{id, …, heldBy: {entity, record, field}}`, and keeps those whose record the caller may read (`record.read` on its type, its row rule, and the field holding the file id). Their ids travel in the call's `Cx-Files` header (`CallHeaders.Files`), reach the adapter as `adapter.Context.Files`, and `Context.Vouched(id)` reports one. Forge's `mail.mime` `FileOpener` (compose's attachments, for the codec and `mail.smtp`) accepts a vouched file as one the caller uploaded. A reference whose holder does not check out is left out, so the adapter refuses the file as before.

Record commands do not take `heldBy` yet: setting a file someone else uploaded on a record is still refused (TODO).

### Decisions to review after seeing it

- An app may use a held connection for anything the connection's type does, not only what the record's purpose suggests; narrowing it (per field, per operation) was not asked for.
- `Held` scans on every check; fine for accounts, not for a type with thousands of holders.
- Adapters trust the dispatcher's vouching as they trust its principal: an adapter in another process must be one the tenant trusts, as before.

### Verification

`go test ./features/connectors/... ./features/records/... ./features/apps/... ./features/jobs/...` pass, except `records/data`'s known flaky failure ([forge 099-Cleanup.md](../../forge/documentation/plans/099-Cleanup.md#foundation-recordsdata-the-package-fails-about-half-its-runs), seen again in `TestARecordFieldIsEditedInARoom`):

- `connections/held_test.go` `TestAppUsesTheConnectionsItsRecordsHold`: the Holder app may not use user 1's own connection until a record of its type holds it; user 2 may not set it on a record, user 1 may; then the app calls it, its trigger's `Accept` takes its events and not another's, its event source starts within seconds and its events reach the trigger; cleared, the app may use it no more and the source stops;
- `records/data/richer_test.go` `TestFilesAreServedToReadersOnly`: `HeldFiles` vouches for a file to the record's reader, not to a user the row rule hides it from, nor one without a grant, nor through a field that holds no file; once the record is shared, to user 6 too, and never for a file the record does not hold;
- end to end in Forge (`features/starter/mail`): the Mail app ingests through a user's own POP3 connection its account holds, and composes a draft's attachment uploaded by a user only when the reference names the draft.

## Built in forge 26b-1

**The hook endpoint**: signed callbacks a service pushes for one connection become connector events (forge plan `026b-1-HookEndpoint.md`).

- **Hooks** (`features/connectors/hooks`): a hook is one connection's endpoint, `POST /hooks/cx/<hookId>`, served outside `/api/v1` and its session (a service proves itself by the signature). KV `cx_hooks` (services account) holds `hook.<id>` → `{id, tenant, connection, type, createdAt}` and `conn.<tenant>.<connection>` → the id; ids are 128 random bits as hex. `hooks.Ensure` makes a connection's hook once (two processes racing keep one: the loser deletes its own), `hooks.Of` reads it, `hooks.Drop` removes it, `Hook.URL(base)` gives its URL. `connections.Reconcile` ensures the hook of every connection whose type has `receives` while an installed trigger listens to a contract of it with a `callback` event, and the connections follower drops it when the connection is deleted. `connections.describe` gives it as `hook {id, path}` to those who may manage the connection.
- **A request** (`hooks.Server`, an `http.Handler`): anything but `POST` is 405; a body over the limit 413 (before any signature is read); an unknown hook 404, counted in `Server.Unknown` and logged at info without its body; past the hook's rate 429 with `Retry-After`; then the callback (`adapter.Callback {method, path, header, body, receivedAt}`) is asked of the type's adapter on **`cx.receive.<tenant>.<type>.<connection>`** (request/reply in the adapter's queue group `cx.<type>`, like calls, so an external adapter verifies too and the connection's secrets stay with whoever resolves them). The adapter resolves the connection, runs the type's `adapter.Receiver`, refuses an event of a contract the type does not implement, publishes each event to `CX_<tenant>` through its books (its id in `Nats-Msg-Id`, so a delivery sent again is kept once), and only then replies `{events}`. A refusal (`invalid`, `auth`, `notSupported`) is 400, `rateLimited` 429, a failed publish, no adapter or a timeout 503, so the service sends it again; success is 200 only once JetStream has every event.
- **Verifying** (`hooks/verify`): `verify.Verify(scheme, secret, header, body, now)` for each of `connectors.Receivers` (`stripe`: `Stripe-Signature` `t=…,v1=…`; `github`: `X-Hub-Signature-256`, no time; `standard-webhooks`: `Webhook-Id`/`Webhook-Timestamp`/`Webhook-Signature`, a `whsec_` base64 key; `hmac-sha256`: `X-Signature-256` over `<timestamp>.<body>` with `X-Signature-Timestamp`), timestamps within `verify.Tolerance` (5 minutes), compared in constant time; `verify.Sign` makes the headers, for tests and the test types. A type's `Receive` calls it with the secret from its connection's settings.
- **Limits**: the `connectors.hooks` section (System › Connectors, app scope): `maxBodyKB` (1024), and a token bucket per hook, `ratePerSecond` (20) and `burst` (100), kept in KV `cx_hook_rates` by compare-and-set so every process shares it (a bucket that cannot be read lets the request through).
- **Adapters**: `adapter.Serve` answers `cx.receive` for each `Impl` with a `Receive`; `connectors.AdapterPermissions` lets a fenced adapter subscribe to `cx.receive.*.<type>.*` for a type with `receives`. `test.secure` (`connectorstest`) now receives `hmac-sha256` callbacks signed with its password (`connectorstest.Receiver`).
- **Not yet**: registering the hook with the service (`adapter.Registrar`, 26b-2), showing a hook's URL in the connection form (26b-2), and serving it from a split service set's gateway (21g).
- **Tests**: `go test ./features/connectors/hooks/...` (each scheme accepted once and refused for a bad signature or an old timestamp, unknown, dropped and oversized hooks, a failed publish answering 503 and its retry kept once, ten repeats and two at once one event, the rate limit) and `connections`' `TestCallbacks` (the hook made for a listening trigger, deliveries repeated and sent to two adapter processes reaching the trigger once, dropped on delete).

## Built in forge 26a-1

**OAuth sign-in for connections**, built once for every connector type (forge plan `026a-1-OAuthCore.md`).

- **Metadata** (`connectors/OAuth.go`): `Type.OAuth {provider, scopes, extra}` names a provider and the scopes the type needs, with `extra` authorize parameters (`access_type=offline`). A provider is a `connectors.OAuthProvider` on the `connector.oauthProvider` point (`connectors.ContributeOAuthProvider`, `OAuthProviderOf`): `title` (*Sign in with …*), `authorizeURL`, `tokenURL`, `revokeURL`, `pkce`, `scopeSeparator`, `scopes` (each with what it allows), `userInfoURL` and `accountField` (who signed in: that field of the userinfo answer, else of the token answer) and `register` (where an administrator registers the app). `CheckOAuthProvider` checks a provider and `CheckOAuth` a type against it (an unknown provider or an undeclared scope); the registry refuses announcements failing it, and `apps/tools`' `TestMetadata` runs both over every builtin.
- **App registrations**: the `connectors.oauth` section (System › Connectors › *OAuth apps*, scopes `app` and `tenant`), one object per provider registered when `oauth.ContributeSettings` runs (so after the providers): `clientId`, `clientSecret` (a secret setting) and `redirectBase`. A tenant's own wins over the app scope's default; personal connections use them too (no client id of a person's own). Without one, sign-in fails with `oauth_not_registered`, naming where to register.
- **Starting** (`connectors/oauth`): the live call `connection.signIn {id, return?}` (never a tool) checks `manage` on the connection, makes a single-use state in KV `cx_oauth_<tenant>` (10 minutes: the connection, the person, the provider, the PKCE verifier, the redirect and the route to return to) and ends with `result {url}`, the authorize URL with an S256 challenge. The redirect is `<redirectBase or serve --public-url / $FOUNDATION_PUBLIC_URL>/api/v1/connectors/oauth/callback`.
- **The callback** (`oauth.Register` on the signed-in `/api/v1` group, so it runs as the person who started it): `oauth.Finish` refuses a state another person started (`oauth_state_other`, leaving it for its owner), spends it by a delete at the revision it read (a second tab gets `oauth_state_unknown`), trades the code with the verifier and the registration's credentials, reads the account, and commits the internal **`connection.setTokens {secrets: {oauth}, account}`** as that person: the tokens (`connections.Tokens`: access and refresh token, type, scope, expiry, provider) become the connection's `oauth` secret through `live.Command.Seal`, `Connection.account` records who signed in, and an error status is cleared. The page it answers posts `{type: "connector.oauth", connection, account, error, message}` to its opener and closes; opened without a popup it returns to the route with `?oauth=done` or the error code.
- **Refresh** (`oauth.Tokens`, `connections.Deps.Tokens`): `cx.resolve` gives an adapter only `accessToken` and `expiresAt` (never the refresh token or the client secret). Within 5 minutes of expiry the token is refreshed under the lock `oauth.<connection>` in `cx_locks_<tenant>`; a process that waited for it takes the tokens the other kept (the projection is waited for before the lock is released), so a rotating refresh token is spent once. An `invalid_grant` sets the connection's status `error` with `connections.SignInAgain` and answers `auth`; signing in again clears it. A type with OAuth has the `oauth` secret field (`Fields.WithOAuth`) beside its own.
- **The form**: `connection.form` shows *Sign in with <provider>* (`connections.describe` now gives `oauth {provider, title}`), *Signed in as …* and *Sign in again*, opens the provider in a popup opened in the click (the page itself when popups are blocked), and emits `signedIn {ok, account, error}`.
- **Testing**: `connectors/oauth/oauthtest` is an in-process provider (`Consent` stands in for the person's approval; the token endpoint checks PKCE, rotates refresh tokens and answers `invalid_grant`; userinfo; revoke; `Refreshes`, `Delay`, `Invalidate`) with the `test.oauth` type. `connections`' `TestOAuthSignIn` and `TestOAuthRefresh` cover tokens kept as a secret shown only as set, spent, unknown and another person's states, a refused verifier, a refused consent, `cx.resolve`'s settings, two processes refreshing once, and `invalid_grant` marking the connection.
- **Not yet**: revoking at the provider when a connection is deleted, the real providers and `XOAUTH2` (26a-2), and a `forge oauth` tool over the test provider (with 26a-2, which brings a server a provider to sign in with).

## Built in forge 26b-2

**Hook registration and backfill** (forge plan `026b-2-HookRegistration.md`).

- **Registering**: `connections.Reconcile` (every process, on each connection or install event and every minute) works out, for each usable connection whose type has `receives`, the callback events triggers listen to (their `subscription` names, else ids, sorted) and makes its registration match (`connections/Hooks.go`): under the lock `hook.<connection>` in `cx_locks_<tenant>`, after reading the connection again, it asks the type's adapter on **`cx.register.<tenant>.<type>.<connection>`** (`connectors.RegisterRequest {op: register|update|unregister, url, events, registration}`, reply `{registration, secret}`), answered by `adapter.Serve` for each `Impl.Register` (`adapter.Registrar`: `Register` and `Update` give the registration and the signing secret the service chose, `Unregister`). The outcome is committed by the internal **`connection.setHook {hook, secrets: {hook}}`** as the service principal: `Connection.hook {url, events, registered, manual, error, at}`, and the registration with its signing secret as the connection's `hook` secret. A type with no Registrar (`notSupported`) gets `manual`: the form shows the URL to paste into the service. The adapter runtime answers for every type that receives callbacks, with a Registrar or without (until forge 099-081 it left the ones without unanswered, so Amazon SES and Slack connections showed an error in place of the URL). A failure is kept as `error` and tried again on the next pass; when no trigger listens any more the registration is removed (`unregister`) and the state cleared. Removing a deleted connection's registration at the service is not done.
- **The URL** is `<publicBaseUrl>/hooks/cx/<hookId>`: the `connectors.hooks` section's `publicBaseUrl`, else `serve --public-url` (`connections.Deps.PublicBase`); without either the state's `error` says so and nothing is registered (in development, `stripe listen` or `gh webhook forward` reach a local server).
- **Secrets**: `oauth` and `hook` are `connections.SystemSecrets`, kept only by the server (`connection.create`/`update` naming them are refused, and they are not checked against the type's schema); `cx.resolve` gives the hook's signing secret as `hookSecret` (`test.secure` verifies with it when set, else its password).
- **Backfill** needs nothing new: an event with `delivery: [watch, callback]` keeps its leased `Watch`, which publishes with the same ids, so a callback that arrives late is dropped by `CX_<tenant>`'s duplicate window and reaches a trigger once.
- **Not yet**: *On connector event*'s `correlate` filter (a callback's correlation key matched against the record that started its operation).
- **Tests**: `connections`' `TestHookRegistration` (three processes reconciling at once register once with the fake service `connectorstest.Hooks`, the signing secret resolved and verifying a callback, unregistered when the app is uninstalled) and `TestBackfillThenLateCallbacks` (three events watched, their callbacks then posted, three trigger runs).

## Built in forge 26f-1

`chat.messaging@1` is the one contract for outside chat services (Slack, Discord, Teams), and `msgtest.chat` is the Messaging test server that implements it with no outside service (forge's part 26f-1, [026f-1-MessagingContract.md](../../forge/documentation/plans/archive/026f-1-MessagingContract.md)).

- **The contract** (`features/messaging`, `messaging.Contract()`, a builtin that passes `CheckContract`). Its shapes are `messaging.Channel` (`kind`: `channel`, `private`, `direct` or `group`), `Member` and `Message`. A message has its `thread`, its `key` when it was posted through the contract, `author`, Markdown `text` with mentions as `@<member id>`, `mentions`, `files`, `reactions` per emoji, `replies`, `posted` and `edited`.
  - Operations:
    - `channels.list` and `members.list {channel?}`.
    - `messages.list {channel, thread?, since?, limit?}`: the latest messages oldest first, or with `since` the messages posted or edited after that cursor plus the ids `deleted`, always with the next `cursor`. An expired cursor is `invalid` with `cursor_expired` (`messaging.CodeCursorExpired`).
    - `message.post {channel, key, text, thread?, files?}`, keyed, effect `send`.
    - `message.edit` and `message.delete`, refused as `invalid` on someone else's message. Deleting a message that is gone answers `deleted: false`.
    - `reaction.add` and `reaction.remove`, both idempotent.
    - `file.upload {channel, name, contentType, data}`, with base64 `data`.
    - `check`.
  - Events: `messagePosted` and `messageEdited` (with the whole message), `messageDeleted`, `reactionChanged {message, emoji, user, added}` and `channelChanged`. Each is keyed by its notice `id` and delivered by `watch` or `callback`, so Slack and Teams use 26b's hooks and Discord its gateway.
  - A connection's own posts are raised too. A bridge knows them by `key`.
- **The test server** (`messaging/msgtest`) has the Calendar test server's form (question 28.6): a Go builtin over in-memory workspaces, scripted through `msgtest.control@1`. It is not a scripted sample app, so every Foundation package tests against it without installing anything.
  - Connections whose settings name the same `workspace` share it, as two people in one Slack do. `user` is the account's member id.
  - A workspace starts with `#general` and `#random` and the members `u-dana` and `u-lee`. A private channel is seen only by its members.
  - Control operations:
    - the outside world: `post` (as another member), `edit`, `delete`, `react` and `addChannel`;
    - faults: `fail` (the next calls of an operation), `expireCursor` and `dropNotifications` (the change stays in `messages.list`);
    - `state`.
  - `Watch` raises every change in the workspace on each connection's session, with notice ids `<connection>-<seq>`.
  - The `msgtest.call` live call runs one operation as the caller, which `forge msgtest` uses.
  - The live `msgtest.state {connection}` query (`msgtest.StateQuery`, `connection.read`) is the control `state` of the caller's connection's workspace, sent again when it changes (polled each second), for forge's *Messaging test server* page.
  - Wired in `features/wiring/messaging.go`. Give the type one adapter instance, since its state lives in that process.
- **The suite** (`messaging/contracttest.Run`) is what every `chat.messaging@1` type passes. It checks that:
  - a post is keyed;
  - replies are listed under their thread only;
  - lists are oldest first;
  - a cursor gives only the changes since, with deletions;
  - edits are reported;
  - reactions count once;
  - files attach;
  - delete is idempotent;
  - an expired cursor is `cursor_expired`.
- **Tests**:
  - `go test ./features/messaging/...`: the suite against the test server, the checks, the golden tool shapes of every operation (`msgtest/testdata/golden`, `-update` after a deliberate change), and faults and private channels.
  - `TestWatchBothWays`: two connections in one workspace each get every notice in order, and a dropped notice is still listed.
- **Not yet**: the two-way fixture through *Call connector* and *On connector event* comes with 26f-2's bridges, whose blueprints it tests.

## Built in forge 26a-2

The first OAuth providers (forge's plan `026a-2-OAuthProviders.md`).

- **`connectors/oauth/providers`** (wired in `features/wiring/oauthproviders.go`, before serve registers the `connectors.oauth` section): **Google** (PKCE, `access_type=offline`, `prompt=consent`, default scopes `openid email`, account `id_token.email`, Gmail's `https://mail.google.com/` and the calendar scopes), **Microsoft** (the identity platform v2.0 under `login.microsoftonline.com/{tenant}/…`, PKCE, default scopes `openid profile offline_access`, account `id_token.preferred_username`, the outlook.office.com IMAP, POP and SMTP scopes and Graph's calendar, mail and Teams scopes; one token is for one resource, so a type asks for Outlook or Graph scopes, never both) and **Slack** (OAuth v2 bot tokens, no PKCE, scopes joined by `,`, account `{team.id}/{authed_user.id}`, the chat scopes).
- **`OAuthProvider`** gained `Extra` (authorize parameters every sign-in sends), `DefaultScopes` (asked before the type's, each declared), `TenantSegment` (the URLs hold `{tenant}`, filled from the registration's `tenant`, `common` when empty; the section shows a *Directory* field for such a provider) and `TokenAuth` (`post`, the default, or `basic`). `AccountField` is a dotted path (`team.id`), a claim of the token response's `id_token` (`id_token.email`, read without checking the signature: it came straight from the provider over TLS) or a template of those (`{team.id}/{authed_user.id}`), read by `oauth.ReadAccount`.
- **A connection may choose its sign-in**: `OAuth.Field` names a settings field holding one of `OAuth.Choices` (`{provider, scopes, extra}`), and `OAuth.For(settings)` is the choice a connection made; a connection that chose none signs in another way (a password), `connection.signIn` refuses it with `oauth_not_chosen`, and `connections.describe` names a provider only for a connection that chose one. `CheckOAuth` checks every choice and that the field is a settings property.
- `oauth.AuthorizeURL`, `oauth.TokenRequest` and `Deps.Exchange` are the pure pieces of the flow, for golden tests.

### Decisions to review after seeing it

- Slack signs in for a bot token (`scope`), not a user token (`user_scope`): the bridge of 26g posts as the app. A type wanting a user token would add `user_scope` through `Extra`.
- Revoking at the provider when a connection is deleted is still not done (the providers' `revokeURL`s are declared for it).

### Verification

- `go test ./features/connectors/oauth/providers`: the providers pass `CheckOAuthProvider`; golden authorize URLs and token requests per provider (`testdata/golden`, `-update`); token, refresh and error answers per provider from cassettes written from the providers' documentation (`testdata/cassettes`), Slack's error coming with 200; each account read from its token answer.
- `go test ./features/connectors/connections -run OAuth`: `TestOAuthChoice` (a password connection cannot start OAuth; a choosing one asks for its choice's scopes and signs in).
- Signing in to the real providers waits for app registrations (deferred until Dec 15).

## Changed in forge 099-155

- **A sign-in without a permission its type needs is refused at once** (`oauth_scope_missing`), naming what was left out, and nothing of it is kept: the connection's earlier sign-in stays. It holds for a provider with `Unticks`, whose person may leave boxes unticked and whose token response says in `scope` what was given (`OAuthProvider.Missing`); Google is the only one. A response without `scope` is kept.
- Tests: `TestOAuthUnticked`, with `oauthtest`'s `UntickProvider` and `Grants`.

## Built in forge 35f-7
AI image generation as a connector (forge [035f-7](../../forge/documentation/plans/archive/035f-7-ImageGeneration.md)), in `features/ai/images`, wired from `features/wiring/images.go`.
- **A new error code, `refused`** (`connectors.CodeRefused`, not retryable): the service declined on its own policy, such as an image model's safety refusal, shown to the user as such.
- **`image.generate@1`** (`images.Contract`): `generate {prompt, aspectRatio?, count? (1 to 4), style?, reference? ([file refs])}` returns `{images: [{file, prompt, model}], model, text?}`, each image a file in the tenant's file store uploaded by the caller (so a record command accepts it on a file field); `check`. Errors `invalid`, `rateLimited`, `refused`, `auth`, `unavailable`. A reference must be a file the caller uploaded or one the dispatcher vouches for.
- **`image.google`** (`images.Type`, `NoConnection`, in-process through `images.Impl`): Gemini's native image model (`gemini.DefaultImageModel`, `gemini-2.5-flash-image`) through the new `providers.Images` interface (`gemini.Provider.GenerateImages`: one `generateContent` call per image with image output, references inline; a blocked prompt or a safety finish without an image is a refusal). It uses chat's key selection, since the provider is the same one, wrapped by `usage.ImageProvider` so each call is a usage record of feature `image`, priced by its tokens (an image bills as output) from the `ai.models` entry of kind `image` added to the defaults. `serve` sets `wiring.Env.Images`.
- ***Generate image*** (`ai.generateImage`, `External` and `Model`, so a sandbox gives its sample) and the **`image.generate`** tool (effect `write`, so a chat asks before it spends) call the contract through the connector bus (`images.Generate`), never the provider.
- Tested against a stand-in Gemini server answering from cassettes shaped as the API reference documents (`testdata/generate.json`, `refused.json`); a real recording waits for a key with image access (question 3). Imagen as a second model, and the Docs app's *Insert generated image* dialog (35b-3), are not built.

## Changed in forge 28j

Three changes the Google Calendar type (`Calendar.md` › *Built in forge 28j*) needed, for every type:

- **Registrations that expire are renewed.** `connectors.HookRegistration` has `expiresAt`, which a Registrar sets when the service drops the hook unless it is renewed (Google's push channels last up to a week). `Connection.hook` keeps it as `expires`. `connections.Reconcile`'s check treats a registration within `connections.RenewBefore` (24 hours) of expiring as not done, so the next pass asks the adapter for an `update` under the same `hook.<connection>` lock and after the same second look. A renewal is made once however many processes reconcile, and a failed one is tried again on the next pass while the old registration still works. No job is needed.
- **Sessions are opened again before their access token expires.** `adapter.Serve` keeps the `expiresAt` an OAuth connection resolved with. A call within `adapter.TokenMargin` (4 minutes) of it opens a new session, whose resolve refreshes the token (Foundation refreshes within 5 minutes of expiry). The old session is closed once its calls end. Before this, a session kept busy past an hour kept its first token. Event sources (`Watch`) still hold the session they opened.
- **The `google-channel` callback scheme** (`verify.GoogleChannel`, in `connectors.Receivers`): a Google push channel's ping carries no body to sign, only the token given when the channel was opened, in `X-Goog-Channel-Token`. It is compared in constant time with the connection's `hookSecret`, and no timestamp is checked.
- **Tests**: `connections`' `TestHookRenewal` (a registration two hours from expiry is renewed by one `update` when three processes reconcile at once, keeping the signing secret, then left alone), `adapter`'s `TestSessionReopenedBeforeTokenExpires`, and `verify`'s `TestGoogleChannel`.

## Changed in forge 28k

What Microsoft Graph's change notifications (`Calendar.md` › *Built in forge 28k*) needed, for every type:

- **A hook can answer a service's check of its URL.** `adapter.Impl.Challenge` is an `adapter.Challenger`: given the callback, it says whether it is such a check and gives the `adapter.Answer` (`text/plain`, at most `adapter.MaxAnswer` bytes). The runtime asks it first, before resolving the connection, and replies `adapter.Received{Answer}`; the hook endpoint then writes exactly that body as `text/plain` with `X-Content-Type-Options: nosniff`, and publishes no event. Graph's `POST <url>?validationToken=…` before it makes a subscription is the first. A check carries no signature, so an answer gives back only what the caller sent.
- **`adapter.Callback.Query`** is the request's raw query string, so a type can put what a notification leaves out in its hook URL (Graph's calendar).
- **The `graph-client-state` callback scheme** (`verify.GraphClientState`, in `connectors.Receivers`): Graph signs nothing; each notification in the body's `value` list carries the `clientState` given when the subscription was made. Every one must equal the connection's `hookSecret` (constant time); an empty list refuses. `verify.GraphBody` makes such a body for tests.
- **`when.Windows`** gives the Windows zone name for an IANA zone, from the CLDR table `when.IANA` reads.
- **Tests**: `hooks`' `TestChallenge` and the scheme in `TestSchemes`, `verify`'s `TestGraphClientState`, `when`'s `TestWindows`.

## Built in forge 26g

`chat.slack` is the first outside chat service behind `chat.messaging@1` (forge's part 26g, [026g-Slack.md](../../forge/documentation/plans/archive/026g-Slack.md)), in `features/messaging/slack`, wired from `features/wiring/messaging.go`. The Nexus bridge of 26f-2 runs over it unchanged.

- **The type**: signed in with Slack (`OAuth: slack`, a bot token with the chat scopes of 26a-2), one setting, the Slack app's `signingSecret` (a secret), and `Receives: slack`. Every call is a Web API method posted form-encoded with the bot token.
  - `channels.list` is `conversations.list` (public, private, group and direct conversations; a direct one named after the other person). `members.list` is `conversations.members` named from `users.list`, read once per session.
  - `messages.list` is `conversations.history`, or `conversations.replies` for a thread, with the thread's first message left out, oldest first. Slack gives no changes since a point, so the cursor is a **digest cursor** (below), read again from its oldest message. A thread start deleted under its replies stays at Slack as a tombstone and is reported deleted. A cursor older than a week (`slack.CursorAge`) is `cursor_expired`.
  - `message.post` is `chat.postMessage`, carrying our key in the message's metadata (event type `axiom_post`). The channel's or thread's latest messages are searched for the key first, so a retry posts once. With files, the upload is completed into the channel (`files.completeUploadExternal`, the text as its comment), and the message it made is found by its file and given the key with `chat.update`.
  - `message.edit` and `message.delete` are `chat.update` and `chat.delete`. `message_not_found` on a delete is `deleted: false`. `reaction.add|remove` take `already_reacted` and `no_reaction` as done. `file.upload` is `files.getUploadURLExternal` and the upload.
  - Text is Slack's escaping, `<@U…>` as `@U…`, `<url|text>` as a Markdown link, `<#C…|name>` as `#name` and `<!here>` as `@here`, both ways where Markdown has them (`slack.FromSlack`, `ToSlack`).
  - Errors: Slack's `ok: false` codes map to connector codes (`channel_not_found` and the like `notFound`; `invalid_auth`, `missing_scope` and the like `auth`; `internal_error` and the like `unavailable`; `not_in_channel` `invalid`, naming the fix). A 429 is `rateLimited` with its `Retry-After` as `RetryAfterMs`.
- **Events**: the Events API pushes to the connection's hook. Slack has no API to register one, so there is no `Registrar`; the hook URL (`connections.describe`) is pasted into the Slack app's *Event Subscriptions*.
  - `Challenge` answers Slack's `url_verification` with its challenge.
  - `Receive` verifies with the new **`verify.Slack`** scheme: `X-Slack-Signature: v0=` plus the hex HMAC-SHA256 of `v0:<timestamp>:<body>`, with `X-Slack-Request-Timestamp` within five minutes. `slack` joined `connectors.Receivers`.
  - Event mapping:
    - `message` (plain, `thread_broadcast`, `file_share`, `bot_message`, `me_message`) is `messagePosted`;
    - `message_changed` is `messageEdited` (or `messageDeleted` for a tombstone; an unfurl that changes nothing is dropped);
    - `message_deleted` is `messageDeleted`;
    - `reaction_added|removed` on a message is `reactionChanged`;
    - channel, group and membership events, and topic or name changes, are `channelChanged`.
  - The notice id is Slack's `event_id`, so Slack's retries publish once. The author's name is read with `users.info`, best effort, since events carry none.
- **The digest cursor** (`messaging.DigestCursor`, `NewDigestCursor`, `ParseDigestCursor`, `Changes`) is for any service that cannot list changes since a point: Discord and Teams after Slack. It records a window of up to 200 messages as a short hash per message of its text, edit time, files and reactions, its oldest id and when it was made. Listing from that oldest message again gives what is new or changed and the ids gone. Edits to messages older than the window are not seen by a cursor; the events carry those.
- **The pretend workspace** (`messaging/slack/slacksim`) is an `http.Handler` with Slack's method and payload shapes: the team, the bot `U0BOT`, Dana and Lee, `#general`, `#random`, a private `#secret` and a direct message. It covers metadata, threads and tombstones, the upload v2 flow, `Fail(method, times, error, retryAfter)` (a 429 for `ratelimited`), and someone outside posting, editing, deleting or reacting (`Post`, `Edit`, `Delete`, `React`). Each change is pushed as a signed `event_callback` to the hook set with `SetHook`; `Envelope` and `Deliver` build and send one.
- **Tests**:
  - `go test ./features/messaging/slack`: the `chat.messaging` suite over the pretend workspace (the cursor expiring by its clock), `CheckType`, listing (names, mentions, links, a deleted thread start), the error mapping, signed event fixtures for every event kind (another secret or a stale signature refused, an unknown event dropped), `url_verification`, and the text both ways.
  - `go test ./features/messaging`: `TestDigestCursor`.
  - `go test ./features/connectors/hooks/verify`: Slack's scheme and its documented recipe.
  - `go test ./features/nexus -run TestBridgeSlack`: the 26f-2 bridge over `chat.slack`, with events coming through the real hook server. Dana's message appears once, named, and Lee's reply keeps its thread. Ana's post goes out once, keyed in its metadata, and is not taken back in. Edits and deletes follow both ways.
- **Not yet**:
  - Recording against a real workspace (cassettes), deferred until Dec 15 with the Slack app's registration.
  - Authors' pictures (`authorAvatar`): the contract has no field for them yet.
  - Reading a file's content (`url_private` needs the token).
  - Slack's other text marks (`*bold*`, `_italic_`), passed through unchanged.

## Built in forge 26h

`chat.discord` is the Discord bot behind `chat.messaging@1` (forge's part 26h, [026h-Discord.md](../../forge/documentation/plans/archive/026h-Discord.md)), in `features/messaging/discord`, wired from `features/wiring/messaging.go`. The Nexus bridge of 26f-2 runs over it unchanged.

- **The type**: settings `botToken` (a secret) and `guild` (the server's id). There is no OAuth and no hook: events come over the Gateway, which the leased event source of 07c holds in one process at a time. Calls use REST v10 with `Authorization: Bot <token>`.
  - `channels.list`: the guild's text and announcement channels; one that `@everyone` may not view is `private`. A bot sees no direct messages here.
  - `members.list`: the guild's members, under their nicknames (the Server Members intent).
  - `messages.list` reads a channel oldest first. A thread is the channel Discord makes from its first message, sharing its id, so a reply's `thread` is that message's id and listing a thread reads that channel. Thread notices (types 18 and 21) are left out. The cursor is the shared `messaging.DigestCursor`, read again from `after` its oldest id less one, and expires after a week.
  - `message.post` sends our key as the message's `nonce` with `enforce_nonce`, so a retry within Discord's few minutes gives back the first message. The Gateway's `MESSAGE_CREATE` returns the nonce as `key`. A key over 25 characters goes as a hash (`discord.Nonce`). A reply whose thread does not exist yet starts it from the first message, named after its text.
  - Files: `file.upload` asks for an upload URL (`POST /channels/{id}/attachments`) and puts the bytes there. Its file id is the uploaded file name, which the post attaches.
  - Reactions take emoji names (`thumbsup`) as Unicode and back (`EmojiOf`, `NameOf`); a custom emoji is `name:id`. Text maps `<@id>` to `@id` both ways.
  - Editing or deleting is done in the thread's channel when the message is a reply (`where`).
  - Errors: 401 is `auth`, 404 `notFound` (unknown message `10008` on a delete is `deleted: false`), 403 `50001` `auth`, other 4xx `invalid`, 5xx `unavailable`.
  - Rate limits: every route's bucket is followed from `X-RateLimit-Bucket`, `-Remaining` and `-Reset-After`. An exhausted bucket waits when its reset is within `MaxWait` (2 s); otherwise it is `rateLimited` without sending. A 429 is `rateLimited` with its `retry_after`.
- **The Gateway** (`Watch`, `gateway.go`):
  - It sends Identify with the guild, member, message, reaction and message content intents (`discord.Intents`), heartbeats with the last sequence, and treats a missed ACK as a zombie connection to drop.
  - The cursor stored after each event is `{session, seq, url}`. A dropped connection, or a restarted watch on another process, Resumes from it, so nothing is lost or doubled. Op 7 reconnects. Op 9, or close code 4007 or 4009, identifies afresh; the next `messages.list` finds anything missed. Close code 4004 is a bad token and 4014 a missing intent, both `auth`.
  - Event mapping: `MESSAGE_CREATE` is `messagePosted`. `MESSAGE_UPDATE` with an edit time is `messageEdited`; an embed or pin update is dropped. `MESSAGE_DELETE` is `messageDeleted`, `MESSAGE_REACTION_ADD|REMOVE` is `reactionChanged`, and `CHANNEL_*` on text channels is `channelChanged`. A thread's message is named by its parent channel, with the thread from `GUILD_CREATE`, `THREAD_CREATE` or asked of REST.
  - Event ids come from what happened (`p-<id>`, `e-<id>-<edit time in Unix ns>`, `d-<id>`), so an event seen on two sessions publishes once. A reaction or channel event uses `<session>-<seq>`.
  - **Every event id is one subject token**: the bridge makes job ids from it, and an id holding `.` or `:` never ran its job. That is a pitfall for every type.
- **The pretend guild** (`messaging/discord/discordsim`) covers REST and the Gateway (`github.com/coder/websocket`) in Discord's shapes:
  - snowflakes, `{code, message}` errors, nonces, threads, the attachment upload flow, and `Fail` and `Limit` per route;
  - the Gateway with Hello, Identify and READY, `GUILD_CREATE` with threads, heartbeat ACKs, dispatches with sequences, Resume replaying what was missed, and Invalid Session;
  - `Drop` and `Invalidate`, and `Stats` (the most connections open at once, Identify and Resume counts);
  - someone else's `Post` (a reply starts a thread), `Edit`, `Delete` and `React`.
- **Tests**:
  - `go test ./features/messaging/discord`: the `chat.messaging` suite over the pretend guild, `CheckType`, errors, rate limits (a 429, and an exhausted bucket refused without sending), private channels and names.
  - `TestGateway`: events with threads named by their parent. A drop resumes with the edit and reaction made while down. A watch restarted from its cursor gets the delete once. An invalidated session identifies again. One connection at a time, no event twice, every id one token.
  - `go test ./features/nexus -run TestBridgeDiscord`: the bridge over `chat.discord` served by two adapter instances. The lease keeps one Gateway connection, Dana's message and Lee's thread reply come in once, and Ana's post goes out once with its key as the nonce. An edit made while the Gateway was dropped arrives after the resume, and deletes follow both ways.
- **Not yet**:
  - Recording against a real guild, deferred until Dec 15.
  - Direct messages.
  - Sharding: one shard, enough until a bot is in 2,500 guilds.
  - A retry later than Discord's nonce window posts again.
  - Authors' pictures.

## Built in forge 26i

`chat.teams` is Microsoft Teams behind `chat.messaging@1` (forge's part 26i, [026i-Teams.md](../../forge/documentation/plans/archive/026i-Teams.md)), in `features/messaging/teams`, wired from `features/wiring/messaging.go`. The Nexus bridge of 26f-2 runs over it unchanged.

- **The type**: signed in with Microsoft (`OAuth {microsoft, Scopes}`, delegated Graph permissions: User.Read, Team.ReadBasic.All, Channel.ReadBasic.All, ChannelMember.Read.All, ChannelMessage.Read.All, ChannelMessage.Send, ChannelMessage.ReadWrite, Chat.ReadWrite, Files.ReadWrite.All, added to the Microsoft provider's scopes), so it posts as the person who signed in. The setting `team` names the team whose channels it sees; empty means chats only. `Receives` is `graph-client-state`, with a Registrar.
  - `channels.list`: the team's channels (standard ones `channel`, private and shared ones `private`) and the person's chats (`/me/chats?$expand=members`: one on one `direct`, named after the other person; group and meeting chats `group`). A channel id is Graph's own. A team channel's ends in `@thread.tacv2` (or `@thread.skype`), which is how the type tells it from a chat (`teams.TeamChannel`).
  - `members.list`: the channel's or chat's members, or the team's with no channel, by their user ids.
  - `messages.list`: a team channel's top-level messages, a thread's replies, or a chat's messages. Graph lists newest first in pages of 50; they are given oldest first, with soft-deleted and system messages left out. A reply's id is `<thread>_<reply>` (`teams.SplitID`), since Graph reaches a reply only through its thread, and record ids allow only `[A-Za-z0-9_-]`. Chats have no threads. The cursor is the shared `messaging.DigestCursor`, read again until the window's oldest id (Teams ids are the milliseconds they were made at); it expires after a week.
  - `message.post`: Graph takes no client key, so the key rides in the HTML body as an empty `<span data-axiom-key>`. It is looked up first among the person's own latest 50 messages there, so a retry posts once. Mentions `@<user id>` go out as `<at id="n">` with Graph's `mentions`, named from the members. Links become `<a>`, and new lines `<br>`.
  - Files: `file.upload` puts the bytes in the team channel's files folder (`filesFolder`), or for a chat in the person's OneDrive under *Microsoft Teams Chat Files*. Its file id is the upload's GUID from its eTag, which Teams attaches by. The post finds the upload again among the folder's latest 200 files and sends a `reference` attachment with its `<attachment>` tag.
  - `message.edit` reads the message first, keeps its key and attachments, and PATCHes the body. `message.delete` is `softDelete`, and gives `deleted: false` for a message already gone or missing. Either refuses someone else's message as `invalid` before Graph's 403, which would read as a failed sign-in.
  - Reactions are `setReaction`/`unsetReaction` with the Unicode emoji. Graph's older names (`like`, `heart`, `laugh`, `surprised`, `sad`, `angry`) are read as chat.messaging's names. The emoji names moved to `messaging.EmojiOf`/`NameOf`, shared with Discord.
  - Errors: 401 and 403 are `auth`, 404 and 410 `notFound`, 409 and 412 `conflict`, 429 (and a 503 with `Retry-After`) `rateLimited` with its wait, 5xx `unavailable`, other 4xx `invalid`.
- **Push** (`push.go`):
  - The Registrar subscribes when a trigger listens to a message event. It subscribes to each of the team's unarchived channels (`/teams/{team}/channels/{channel}/messages`, replies included) and to the person's chats (`/users/{id}/chats/getAllMessages`). When one listens to `channelChanged`, it also subscribes to `/teams/{team}/channels`.
  - Each subscription goes to the hook URL with one `clientState`, the hook's secret, and to a lifecycle URL: the hook URL with `?lifecycle=` and itself (`teams.LifecycleURL`). Graph checks both URLs first with `?validationToken=`, which the Challenger echoes.
  - Subscriptions are asked to last 55 minutes, under Graph's hour for chat messages.
  - **Renewal**: the registration's new `RenewAt` (`connectors.HookRegistration.RenewAt`, kept as `HookState.Renew`) asks Reconcile for an Update 15 minutes before the first subscription ends. Before this, every registration was renewed `connections.RenewBefore` (a day) ahead of its expiry, so an hour-long one would have renewed on every pass. A registration without `RenewAt` keeps the old rule.
  - Update finds the subscriptions by what Graph lists for the hook URL, not by kept ids. It renews each in place (PATCH `expirationDateTime`), makes the missing ones and removes doubles and those no longer wanted. A subscription Graph dropped is therefore made again once. With no kept secret, it makes them all again under a new one.
  - **Notifications** carry no resource data (encryption is off). Receive checks every `clientState`, reads the message from Graph, and gives:
    - `created`: `messagePosted`.
    - An update whose edit time is the change's (within 2 s): `messageEdited`.
    - Any other update: the message's reactions as `reactionChanged` with `added`. A reaction taken back is seen by the next `messages.list`; the bridge does not carry reactions.
    - `deleted`, or a message read back deleted or missing: `messageDeleted`.
    - A channel's change: `channelChanged`.
  - Event ids are `p-`, `e-` (with the edit time in Unix ns) and `d-`, followed by the channel's short hash and the message id. Reactions and channel changes use a hash of what happened. Every id is one subject token, and a notification Graph sends again is one event.
  - **Lifecycle notifications**: `reauthorizationRequired` reauthorizes the subscription. `subscriptionRemoved` makes it again at the hook URL its lifecycle URL carries, unless Graph lists one already. `missed` is left to the bridge's next pull.
- **The pretend Graph** (`messaging/teams/teamssim`) is written from Graph's v1.0 reference. It holds one team with General, Random and the private Secret, a one on one chat with Dana, and a group chat. It covers:
  - members, and messages with replies, newest first in `$top` pages with `nextLink`;
  - soft deletes that keep `deletedDateTime`, edits by the sender only, and `setReaction`/`unsetReaction`;
  - files folders, uploads by PUT and folder listings;
  - subscriptions validated over HTTP before they are made, refused past an hour, renewed, listed, removed and reauthorized;
  - a notification POSTed to every matching subscription on each change, and lifecycle notifications on demand (`Remove`, `Lifecycle`, `Drop`);
  - bearer tokens, and `FailNext`.
- **Tests**:
  - `go test ./features/messaging/teams`: the `chat.messaging` suite, `CheckType`, channels and chats by kind, mentions and links both ways, no threads in chats, someone else's message refused as `invalid`, and a 429 with its wait.
  - `TestPush`: five subscriptions validated and expiring in 55 minutes, renewing 15 minutes earlier. A post, a reply, an edit, a reaction, a chat message and a delete come through the hook as events, the same notification twice giving one event. A renewal 45 minutes on extends the same subscriptions without making any. A silently dropped subscription is made again by the next renewal, and a removed one by its lifecycle notification. Reauthorization is asked, and a new channel gives `channelChanged` and a subscription at the next renewal. Unregister removes them all; a subscription asked to last two hours is refused, leaving none.
  - `go test ./features/connectors/connections -run TestRenewDue`: the renew time.
  - `go test ./features/nexus -run TestBridgeTeams`: the bridge over `chat.teams`, with the subscriptions made by Reconcile through the Registrar on the real hook server. Dana's message and Lee's thread reply come in once, named. Ana's post goes out once, keyed in its HTML. Edits and deletes follow both ways, and nothing echoes.
- **Not yet**:
  - Recording against a real Microsoft 365 tenant, deferred until Dec 15. To check there: whether Teams keeps the key's `<span data-axiom-key>` (if not, the lookup needs another place), and whether `/users/{id}/chats/getAllMessages` takes a delegated subscription.
  - Application permissions for channels a tenant admin consents to (`/teams/{id}/channels/getAllMessages`).
  - Encrypted resource data.
  - Authors' pictures.
  - Hosted contents (inline images).

## Changed in forge 26j-3a

`chat.messaging@1` gained a bot's parts, still version 1 (forge's part 26j-3a, [026j-3-BotsInOutsideChannels.md](../../forge/documentation/plans/archive/026j-3-BotsInOutsideChannels.md)):
- `bot.install` gives how an administrator installs the connection's bot: `{kind: link|package|none, url?, fileName?, data? (base64), instructions}` (`messaging.Install`).
- `channel.join {channel}` joins a public channel; a private one is refused as `invalid` (someone there invites the bot).
- `dm.send {member, key, text}` sends a keyed direct message.
- `message.post` takes `actions` (`[{id, label, style?}]`, `messaging.Action`): buttons, or the text alone where a service has none, so the text says what to reply instead. A message carries its `actions` and `botMentioned` (it mentions the connection's own account, by the service's flag).
- The event `actionChosen {id, channel, message, action, user, thread?}` is a button press.

The Messaging test server implements them all (its control contract's `press` presses a button; direct conversations are `d-<a>-<b>`, made on first use). Slack, Discord and Teams answer the three new operations with `notSupported` and post the text of a message with actions; their own parts are 26j-3d. `go test ./features/messaging/msgtest -run TestBot`.

## Built in forge 26j-3d

Slack, Discord and Teams implement the bot's parts of `chat.messaging@1` (forge's part 26j-3d, [026j-3-BotsInOutsideChannels.md](../../forge/documentation/plans/archive/026j-3-BotsInOutsideChannels.md)), each against its fake service (`slacksim`, `discordsim`, `teamssim` with the new `botsim`), each passing `contracttest.RunBot` (install kind and instructions, joining a public channel twice and refusing a private one, a keyed direct message, buttons read back) and its own press and mention checks.

- **Resolved settings carry the hook**: a connection with a hook reaches its adapter with `hookUrl` beside `hookSecret` (`connections.Settings`), so a bot's install link or package can name it. A connection has a hook once a trigger listens to it (a bridge); before that, Slack's and Teams' `bot.install` answer `invalid` saying so.
- **Slack** (`slack/bot.go`): `bot.install` is a link making the Axiom Slack app from its manifest (`slack.Manifest(hook)`: the bot scopes, the events `app_mention`, `message.channels|groups|im|mpim`, reactions and channel changes, and the hook as both the event and the interactivity request URL; golden file `slack/testdata/manifest.json`), with the manifest also as `data`. The sign-in asks four more scopes (`app_mentions:read`, `channels:join`, `im:write`, `chat:write.customize`, declared on the Slack OAuth provider). `channel.join` is `conversations.join` (`method_not_supported_for_channel_type` is `invalid`); `dm.send` is `conversations.open` and the keyed post; `actions` are a Block Kit `actions` block (`block_id` `axiom_actions`, each button's `action_id` our id), read back from a message's blocks. A press is Slack's form-encoded `block_actions` interaction, signed like an event and sent to the same hook: `actionChosen` with id `a-<message ts>-<user>-<action ts>` (one subject token), so a redelivery is one event. `botMentioned` comes from the event's `authorizations[0].user_id` (the bot), and from `auth.test` in a list; `app_mention` stays ignored, since the manifest's `message.*` events carry every mention once.
- **Discord** (`discord/bot.go`): `bot.install` is the invite link (`discord.InviteURL(app, guild)`, the application from `GET /applications/@me`, scope `bot applications.commands`, permissions `discord.Permissions`: add reactions, view channels, send messages, attach files, read history, create public threads, send in threads; golden file `discord/testdata/invite.txt`). Bots join nothing: `channel.join` checks the bot's role may view the channel (`50001` is `invalid`). `dm.send` is `POST /users/@me/channels` and the post by nonce. `actions` are one action row of buttons (at most five; `custom_id` our id, primary 1, secondary 2, danger 4). A press arrives over the Gateway as `INTERACTION_CREATE` (no endpoint URL needed), is acknowledged with a deferred update (type 6) and raised as `actionChosen` with id `i-<interaction id>`. `botMentioned` when the message's `mentions` hold the bot (its id from `READY` or `/users/@me`).
- **Teams** (`teams/bot.go`, `teams/botframework`): Graph cannot receive a bot's mentions, so a Teams connection may also name an **Azure Bot**: settings `botAppId`, `botAppPassword` (secret) and `botTenant` (a single-tenant bot's). Without one, the bot's operations answer `notSupported`. `bot.install` is the **Teams app package** (`teams.Package`: `manifest.json` with the bot in the team, group chat and personal scopes and the resource-specific permissions `ChannelMessage.Read.Group` and `ChatMessage.Read.Chat`, so every channel message reaches it, plus two generated icons; zipped with fixed times, so it is the same each time; golden file `teams/testdata/manifest.json`), with instructions to set the Azure Bot's messaging endpoint to the hook. `channel.join` succeeds for a standard channel of the team and refuses a private or shared one and a chat. Bot Framework activities reach the hook beside Graph's notifications, told apart by their `Authorization: Bearer` header, and are verified by `botframework.Verifier` (RS256 with a key from the OpenID metadata's JWKS, kept a day and read again for an unknown key id; issuer `https://api.botframework.com`, audience the bot's app id, five minutes' leeway, the `serviceurl` claim equal to the activity's `serviceUrl`). A message is `messagePosted` with `botMentioned` from its `mention` entities, its id the one Graph's notification of the same message gives (`p-<channel hash>-<id>`), so the two are one event. Posts with `actions` are the bot's **Adaptive Cards** (`teams.Card`: a TextBlock and an `Action.Submit` per action, data `{axiomAction: id}`, the key as `axiomKey`) through the Connector API (`botframework.Client`: the client-credentials token, `POST /v3/conversations/{id}/activities`, a thread's reply chain `<channel>;messageid=<root>`); a Submit comes back as a message activity with `value`, raised as `actionChosen` (`a-<channel hash>-<activity id>`), so no invoke answer is needed. `dm.send` makes the bot's one on one conversation (`POST /v3/conversations`) and sends into it. Plain posts stay the signed-in person's, through Graph. The bot's keyed posts are found again within a session; across processes the connector ledger keeps them (both operations are keyed).

### Decisions to review after seeing it
- ★ Slack's bot is the tenant's own Slack app made from the manifest (as 26g's events already needed), not one Axiom app distributed to every workspace.
- ★ Teams: Axiom's multi-tenant bot registration (question 4) is not wired as a default yet; each connection names its Azure Bot. Creating the one on one conversation with a member's Entra object id as the member id, and the global service URL `https://smba.trafficmanager.net/teams/` for proactive posts, are to verify with a real tenant on Dec 15.
- ★ Discord's acknowledgement is a deferred update, so the pressed message stays as it is; the plan's confirmation is posted by the run.

### Verification
`go test ./features/messaging/...` (`TestBot` in `slack`, `discord` and `teams`, `TestBotFrameworkJWT` in `teams`: valid, expired, wrong audience, unpublished key, another service URL, not a token); `go test ./features/connectors/connections -run TestHookRegistration` (the resolved `hookUrl`); `scripts/build.sh --test ./features/apps/tools -run TestMetadata`. Golden files are rewritten with `-golden`.

## Changed in forge 26a and 26b: a deleted connection is cleaned up at its service

Deleting a connection now removes what it left at its service before its secrets are forgotten (`connections/Deleted.go`). The connections follower reads the connection's last state from its events (`Projections.History`), marks it deleting in its secrets bucket so that `cx.resolve` still answers for it, then:

1. asks its type's registrar to unregister a hook it registered;
2. revokes its OAuth sign-in at the provider (`connections.TokenRevoker`, implemented by `oauth.Tokens.Revoke`: RFC 7009, the refresh token else the access token, with the registration's client credentials; a provider with no `RevokeURL` is left alone);
3. purges the secrets, the mark with them.

Each step is tried once, and a service that cannot be reached is logged. Tested by `TestDeletedConnectionUnregistersItsHook` and `TestDeletedConnectionRevokesItsSignIn`. `TestRenewDue` no longer depends on the day it runs.

## Changed in forge 26b-2: correlated callbacks

*On connector event* takes `correlate {entity, field}` for an event that is an operation's declared callback. Normalizing finds the payload field that holds the correlation key (`CallbackDef.Correlate.Event`, saved as `correlateKey`), and refuses an event that is no operation's callback. The trigger then starts only when a record of `entity` whose `field` equals the key exists, read as the trigger's principal (`connections.Deps.Correlate`, which `serve.go` sets to `recordsdata.FindBy`), and it gives that record as its `record` output: the invoice whose Checkout session the payment names. Without `correlate` nothing changes. Tested by `TestCorrelatedCallbacks`.

## Changed in forge 26k-4a: channel styles in chat.messaging@1

`chat.messaging@1` gained, as additions only (the version stays):

- `Channel.style` (`chat`, `posts`, `forum`; empty is chat) and a forum's `Channel.tags` (by name) in `channels.list`;
- `Message.subject` (a top-level message's title in a posts or forum channel) and `Message.tags` (a forum topic's, by name);
- `message.post`'s `subject` and `tags` (a forum topic needs a subject; tags the forum lacks are left out; a reply and a chat channel ignore both) and `message.edit`'s `subject` (kept when left out).

`messaging.DigestHash` counts a subject and tags only when a message has them, so cursors given before keep their hashes. `contracttest.RunStyles(t, call, StyleOptions{Posts, Forum, Tag})` checks a type's styled channels: the style in the list, the subject and kept tags on the post and in the list, none on a reply, an edit keeping or changing the subject, a topic without a subject refused.

- **Messaging test server**: `msgtest.control@1`'s `addChannel` takes `style` and a forum's `tags`, and `post` a `subject` and `tags`.
- **Teams** (`chat.teams`): a team channel is a posts channel; Graph's `subject` of a channel's top-level message is the subject both ways (posts and edits; a bot's Adaptive Card posts without one). `teamssim` keeps it (`PostTopic`).
- **Discord** (`chat.discord`, `discord/forum.go`): a forum channel (type 15) is a forum channel with its `available_tags` by name. Its topics are its threads' first messages (which share the thread's id): `messages.list` reads the active and archived public threads and their first messages, the thread's name the subject, its applied tags the tags and its `message_count` the replies; listing a topic's thread leaves out that first message. Posting a topic makes the thread (`POST /channels/{forum}/threads` with its tags by id); since Discord takes no nonce there, a topic the bot already started with that subject and text is given back instead of a second. Editing a topic's subject renames the thread, and a thread renamed or retagged at Discord (`THREAD_UPDATE`) raises `messageEdited` of its topic. `discordsim` has the forum `Forum` with the tags `biology` and `maths` (`PostTopic`, `Thread`).
- **Slack** has no styles: its channels list as chat.

`TestStyledChannels` (msgtest), `TestPostsSubjects` (Teams) and `TestForums` (Discord) run `RunStyles`.

## Changed in forge 66d-2: long-lived tokens by exchange, and Meta

A provider whose code gives a short-lived token and no refresh token sets `OAuthProvider.Exchange` (`connectors.OAuthExchange{Grant, Param}`): the sign-in trades the code's token for a long-lived one at the token endpoint (`grant_type=<Grant>&<Param>=<token>` with the client's id and secret), and `Tokens` exchanges the stored token again within `oauth.ExchangeBefore` (7 days) of its expiry when it holds no refresh token, once across processes as a refresh is. A token endpoint answering with an `error` object (Meta's) is read: code 190 is `invalid_grant`, which marks the connection `error`, other codes `oauth_exception`. `oauthtest` has `ExchangeProvider()`/`ExchangeType()` (provider `testx`, counting `Exchanges`).

`providers.MetaProvider()` (`meta`, Facebook Login on Graph `v21.0`, PKCE, scopes joined by `,`, the account named by `/me?fields=id,name`) exchanges with `fb_exchange_token`; its tokens last about 60 days and a Page token read with one does not expire. `social.meta` signs in with it ([Social.md](Social.md) › *Built in forge 66d-2*).

## Changed in forge 66d-4a: hand-off sign-ins

A connection may be signed in by someone with no session in the tenant, such as a client on their review page. `oauth.StartHandoff(ctx, d, tenant, id, returnTo, nonce)` begins it: the caller has already checked who may sign this connection in, the connection must be the tenant's (`oauth_handoff_owner` for a person's, 403), and the state is kept as the tenant's service principal under a key `h<tenant>_<random>` (`HandoffPrefix`, read back by `HandoffTenant`), since no session names the tenant at the callback. The state holds only a digest of `nonce` (at least 16 characters), which the starting page sets in the browser with `oauth.SetHandoffCookie` (`axiom_oauth_handoff`, HttpOnly, SameSite Lax, on the callback's path only); the callback (`oauth.Register`, now on the public route group, since a hand-off has no session; a person's sign-in still needs theirs) sends an `h…` state to `FinishHandoff`, which refuses a browser without the matching nonce before it spends the state, keeps the tokens by `connection.setTokens` as the service principal and clears the cookie. `wiring.Env.OAuthDeps()` gives a feature the sign-in's dependencies. Tested by `connections` `TestOAuthHandoff`.

## Changed in forge 62h-3a: LinkedIn and X sign-ins

`connectors/oauth/providers` gains `linkedin` (Sign In with LinkedIn using OpenID Connect plus Share on LinkedIn: `https://www.linkedin.com/oauth/v2/authorization` and `/accessToken`, the client secret in the token form and no PKCE, which LinkedIn takes only from native apps; the account the name from `https://api.linkedin.com/v2/userinfo`; ordinary apps get no refresh token, so a 60-day token ends in a new sign-in) and `x` (forge 62h-3b: `https://x.com/i/oauth2/authorize` and `https://api.x.com/2/oauth2/token` with PKCE and HTTP Basic for the client, `offline.access` for a refresh token, the account `data.username` from `/2/users/me`). Their request shapes are golden files and their answers cassettes in `providers/testdata`, written from each provider's documentation. `social.linkedin` and `social.x` sign in with them ([Social.md](Social.md) › *Built in forge 62h-3a*, *62h-3b*).

## Changed in forge 099-066: fetch now
*Fetch now* (`connector.fetchNow`, config `{entity}`, input `id`; `ui.handler`, `server.action` and trigger graphs) makes the connections a record holds look for new events at once, in place of at their next turn. The caller needs only to read the record: nothing is given back, and what comes starts *On connector event* as always. It leaves by *Not fetching*, with a message, when no source answers.

It asks on `cx.fetch.<tenant>.<connection>`, to which every adapter instance that watches listens; the one holding the source's lease answers and ends the pass that is running, and the next starts at once from the stored cursor, whether `Watch` polls or follows. An adapter needs nothing for it but to end when its context does. Asked again within five seconds, a source answers and does nothing more.

## Built in forge 393e: GitHub sign-ins, and when work began

**GitHub** (`providers.GitHubProvider()`, id `github`) signs in through a **GitHub App**: `https://github.com/login/oauth/authorize` and `/access_token` with PKCE, the account the `login` of `/user`. An access token lasts eight hours and is renewed as every other; a refresh token lasts six months, works once and is replaced by each renewal. A GitHub App has no scopes: what it may do is set when it is registered and what it reaches is chosen by each account that installs it. Our scope `offline_access` only says that we mean to renew. The App must be registered with *Expire user authorization tokens* on. GitHub has no revocation in the form other providers use (RFC 7009), so deleting a connection forgets its tokens here and leaves the App listed at GitHub until the person removes it there; its access token ends by itself within eight hours.

Two things a provider may now say (`connectors.OAuthProvider`):

- `Expired`: its own error codes for a refresh token that no longer works, beside `invalid_grant` (GitHub's `bad_refresh_token`). They mark the connection to be signed in again rather than being tried again.
- `AppPage`: where an account lets the registered app reach more, with `{app}` for the app's name in the provider's addresses. The registration in `connectors.oauth` has a field for that name (*App name*). Adapters get the page as `appPage` beside the access token, `connections.describe` gives it as `oauth.appPage`, and the connection form shows it to a person who has signed in as *Choose what GitHub shares*.

**When work began** (`adapter.Context.Began()`, `Books.LedgerBegin`): the time the first call with this key, in any process, was about to begin its work, kept beside the ledger's entries. It is for an adapter whose service cannot be asked about a key: note it before asking the service to make something, and after a lost answer compare it with when the thing was made. It says nothing of a result; `Accepted` still does that.

Tested by `connections` `TestOAuthSignIn`, `TestOAuthRefresh` (a provider's own word for an expired sign-in) and `TestLedgerBegin`; GitHub's request shapes are golden files and its answers cassettes in `providers/testdata`, written from its documentation.

## Changed in forge 393f: what only a person may do

`Operation.Person` marks an operation that only a person may ask for, at the moment they ask, such as merging a pull request. The dispatcher refuses it (`invalid`) to an agent, an app, a service, an anonymous principal and a guest, in a chat round or conversation, and in a job, even one that runs as a person: `jobs` marks its context with `connectors.Unattended(ctx)`. So a person's press runs it straight from the handler, never through *Enqueue job*. The mark is `x-person` in the OpenAPI document and `person` in a described contract. Other work that starts by itself and runs as a person marks its context the same way.

It is a rule about who decides, beside `destructive`, which says what the operation does. Tested by `TestPersonOperations`.

## Changed in forge 88l-4: connections that hold a secret

`connection.create` with secrets, any change to the settings or secrets of a connection that holds one, and `connection.signIn` need the person's account to have two-factor sign-in, else they are refused with `second_factor_needed` (`MultiTenant.md` › *Needed to keep passwords and keys*). Options alone, disabling, renaming and deleting do not, nor does `connection.setTokens`, `connection.setHook` or a client's hand-off sign-in. `Connection.SecretBy` is who gave the secret, when that is not whoever made the connection. A new connector type needs no code for it.

## Built in forge 83b-1: signing in on a service's own page

Some services do not speak OAuth but make a page for one person and one sign-in when asked with the connection's own keys, and are asked afterwards how it went (Plaid's hosted page). A type says so with **`Type.Link`** (`{title, note, leaving}`: what the button signs in to, what to know before, and what to know before deleting), in place of `OAuth`; it has one or the other, never both.

- **The adapter's part** is `adapter.Impl.Link`, a `Linker`: `Start` gives the page's address and what a finish needs, `Finish` the token and the account in words (`notFound` while the person is not done), `Unlink` tells the service to forget it. They are asked over NATS, `cx.link.<tenant>.<type>.<connection>`, never called.
- **Foundation's part** is what it does for OAuth: `connection.signIn` answers with the address, the person comes back to the same callback page, the token is the connection's `oauth` secret, kept by `connection.setTokens` alone, and an adapter gets it as `accessToken`. Two-factor sign-in is asked for before the browser leaves (*Changed in forge 88l-4*). Where a renewed sign-in keeps its token, starting again passes the old one.
- **Deleting** a connection unlinks it first, once, then forgets its secrets.
- **`connection.create {secretsFrom}`** takes the keys of another connection of the same type that is the sender's own, never its sign-in: a second bank needs no key typed again.
- **`connection.form`'s `brief`** (`ServerUI.md`) is the form for a page of an app: only what is still missing, and one button that saves and opens the sign-in. Keep it mounted until its `signedIn` event (which names the connection's `id`), or the answer of its window is lost.

A server needs `--public-url` for anyone to come back to it. Test a linked type with `connections/link_test.go`'s type as the model.

## Built in forge 83b-3: a sign-in brought as a code

Some services open no page for Axiom but give the person something to paste (SimpleFIN's setup token). Their type's `Link` has a **`Code`** (`{title, note, page}`: the field's name, how to get one, and where, over https).

- **The adapter's part** is `adapter.Impl.Claim`, which trades the code for the token and the account in words, in place of `Start` and `Finish`.
- **`connection.signIn {id, secrets: {code}}`** answers `{account}` and opens nothing. Two-factor sign-in is asked for as for any secret, and only a person may do it. **The code is stored nowhere**: not in the connection, a log, or DevTools (`live.call` with `secret`), since one that was not spent would still open the door.
- `connection.form` draws it (`ServerUI.md`). Test one with `connections/link_test.go`'s `TestLinkWithCode`.

## Changed in forge 099-100: coming back from a provider's page

The session's cookies are `SameSite=Strict`, so a browser leaves them out when another site's page (a consent page, or one that sends people on) opens the callback. The callback therefore answers a request without a session with a small page that loads the same address once more, marked `again=1`; that second load starts from this site and carries the session. Nothing is spent or decided on the first. A browser with no session at all is refused on the second. A plain 302 from the provider keeps the session, so test a sign-in with a provider whose own page leads back (a link or a `meta refresh`), on another host name than the server's.

`connection.form` also takes a refusal that names no connection from the window it opened, and lets go when that window is closed without an answer. `OAuthProvider.AppPageFor` takes the app's whole address as well as its name.

Tested by `TestOAuthCallbackFromAnotherSite` and `TestAppPageForAnAddress`.

## Changed in forge 099-101: a changed connection takes effect at once

An adapter keeps a connection's session open between calls. Nothing told it that the connection had been changed, so a save took effect only once the connection had been left alone for five minutes, and *Test* answered from the old settings too. Each call now carries `Cx-Revision`, a hash of the connection's type, settings and secret versions (never a secret). `cx.resolve` answers with the one its settings were read at, and the adapter opens a session again when a call's differs from its session's. The old session closes once its running calls are done. The comparison is made on every call, so it holds with several processes and needs no message to arrive in time. Settings that name an item of the server's configuration (`ref`) are not part of it: a change to such an item still waits for the session to go idle.

Tested by `TestAChangedConnectionTakesEffectAtOnce`.

## Built in forge 099-102: how to register, where one signs in

`OAuthProvider.Guide` names the page of the documentation that says how Axiom is registered with the provider (`administration/sign-in-with-google`: a path in the documentation's managed Volume, without an extension). `connection.form` shows it as a link under the sign-in, and reads it in a dialog over the form, so that a page's own dialog and what is typed there stay.

- The live query **`connectors.signInGuide {provider}`** gives `{guide: {title, text}}`, or `{guide: null}` where the provider names none or the server carries no such page; the form then shows nothing.
- Connectors do not know where the pages are kept: they ask the point `connector.guideReader`, which `wiring/oauthproviders.go` answers with `volumeservice.PageOf`, as the caller. So a guest reads none.
- Give another provider its guide by writing the page in the website's documentation and naming it in `Guide`. Google is the only one so far.

Tested by `TestSignInGuide`, `TestGuideOf` and `TestShipManaged`.

## Changed in forge 099-184: one client for connections that name their server

A connector type whose settings name the server connects through `features/web/Connect.go`, as calendars do since 099-183:

- **`web.ConnectionClient(timeout)`** is an HTTP client, and **`web.ConnectionDial(ctx, timeout, network, address)`** a TCP connection for a protocol of its own. Both go to public addresses, on any port, and to the servers the operator names. Each connection is checked as it is dialled, so a redirect, or an address a service hands out (Git LFS), is held to the same. Neither uses a proxy.
- **`FOUNDATION_CONNECTIONS_ALLOW_HOSTS`**, in the server's environment, names servers on the operator's own network: a comma-separated list of `host` or `host:port`, written as in the connection. It is one list for every type.
- **`web.RefusedError(what, err)`** turns the refusal into a `refused` error that is not tried again, and is nil for any other failure.

They are used by `calendar.ics` and `calendar.caldav` (through `providers.HTTPClient`), `git.https` with its LFS client, `git.ssh`, `git.github` with an address of its own, `social.mastodon`, `social.bluesky` with another server than Bluesky's, `tasks.jira`, `speech.azure` with an `endpoint`, and Forge's mail types. A type whose address is fixed in the code keeps a plain client, and so do LXD and the model providers, whose addresses are the operator's or the tenant's administrators' and are often private.

go-git's clients are global: `git/https` installs the HTTP one, and `git/ssh` one whose dialer is given to go-git as a proxy's, the only place it takes one.

**Testing a new type**: `web/connecttest`. `Connects(t, call)` checks that an address of this machine is refused, by number and by name, and reached once listed. `Local()`, in the test package's `init`, lets its stand-ins on this machine be reached.
