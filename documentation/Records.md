# Records: entity types and their records

Applications get their own data. An **entity type** is a schema for records, such as *Task* or *Customer*: its fields, title field, indexes and row rules. Entity types are definitions on the live core ([Live.md](Live.md)). They change only by `entity.*` commands, so several people can edit one at once and each sees the others' changes as they commit, and they are read by queries that are subscriptions. **Records** of those types are aggregates on the live core too: the generic `record.*` commands change them, one projector keeps them in KV with their **index entries**, and the `records.get`, `records.list` and `records.find` queries read them, through a query planner that uses an index when one fits. `records.find` is a sorted page that stays current without running again. A query can expand relations, and `records.aggregate` keeps counts and sums current; both run again, debounced, when what they read changes. An entity type's row rules hide records from every query and check every command. Blueprints read and write records with the record nodes, and a page binds a record query to a component prop. Fields can also hold rich text, uploaded files and Volume files; computed fields (formulas, rollups, auto numbers and the record's own times and author) are written by the records' own events; and fields marked searchable are searched by keyword and meaning, by `records.search` and, when switched on, by chat's RAG Search.

It was designed in [forge 003-DataModel.md](../../forge/documentation/plans/archive/003-DataModel.md) and is built as Forge's iteration 3, in parts. Part 3a, entity types, is slice 16. Part 3b, records, is slice 17; Forge's Data Designer (part 3c, [forge DataDesigner.md](../../forge/documentation/DataDesigner.md)) was built with it. Part 3d, indexes and the query planner, is slice 18. Part 3e, live queries, is slice 19. Part 3f, expansions and aggregates, is slice 20. Part 3g, access and row rules, is slice 21. Part 3i, record nodes and the demo task list, is slice 23 (part 3h, atomic batches, was slice 22 in [Live.md](Live.md#built-in-slice-22)). Part 3j, richer fields and search, is slice 24.

## Built in slice 16

### Decisions
Answered before building, in [forge 003-DataModel.md › Open questions](../../forge/documentation/plans/archive/003-DataModel.md#open-questions):
- **Where definitions live** (question 5): drafts in KV, published versions in SQLite. An entity type's draft is the `records.entity` projection. `entity.publish` commits a version, and a follower copies each version into the tenant database (`records_entity_versions`), so definitions are exported and imported with the tenant's other tables.
- **How the iteration is recorded** (question 8): one Foundation slice per Foundation part, from slice 16.

Decided while building:
- **The commands live in `records/entities`**, beside `records` (the types and checks). This follows `cognition/drafts` rather than putting them in `services/entityservice`, as the plan had it. `entityservice` serves the published versions over REST.
- **Field ids are made from names** when a field is added without one (`Due date` becomes `due_date`, `due_date_2` when that is taken, hidden fields included). An id never changes. Records keep values by field id, so a rename never touches them.
- **Every command checks the whole definition.** A command applies its events to a copy of the draft and runs `records.Check`, so no draft is ever invalid. Problem paths are within the definition (`entity.fields.assignee.relation.entity`), each with a fix a model can act on.
- **A field's type cannot change** (`entity.updateField` refuses it, with the fix *add a new field*). What should happen to stored values when a type changes is decided with the records (forge 03b).
- **Removing a field hides it** (`hidden: true`), and `entity.restoreField` brings it back. A hidden field's name is free for a new field, so restoring it can clash, and the clash is refused. The title field cannot be removed, and neither can a field an index or a rollup uses.
- **The title field defaults to the first text field**, in `entity.create` and in `entity.addField` while there is none.
- **Relations may point to `user`**, the built-in entity type of the tenant's users. No entity type can take that id.
- **Commands the plan did not list**: `entity.setInfo` (name, description, owner, title field), `entity.restoreField`, `entity.removeIndex` (or an indexed field could never be removed) and `entity.publish`.
- **No `entity.delete` yet.** Deleting a type that records use is decided with the records (forge 03b).
- **Checking a relation reads another target's projection**, so an entity type created a moment ago may not be known yet to a command on another type. It is eventually consistent, like every read across targets. A command on the same target always reads its predecessor's state.
- **The versions follower** (`project.Projections.Follow`, the durable consumer `fol_records_entityVersions`) is started per tenant by `entity.publish` before its event commits, and by every `entityservice` read. After a restart it catches up on the first read. The copy is idempotent: a redelivered event finds its row.
- **Access**: the `records` resource type, with `read`, `write` (edit drafts) and `publish`. Paths are `tenant:<id>/records/entity:<entityId>`. Records will get their own `entity` resource type (forge 03g).

### Backend
- **`features/records`**:
  - `records.EntityType` has `{id, name, description, owner, titleField, fields, indexes, access, version}`;
  - `records.Field` has `{id, name, type, description, required, default, hidden}` plus what its type needs: `options` (enum, multiEnum), `relation {entity, many, inverse}`, `scale` and `currency` (decimal, money; scale 2 when left out), `items` (list), `fields` (object), `schema` (json), `formula` and `rollup {relation, field, aggregate}`;
  - `records.FieldTypes` is the catalog of every type in the plan's table, grouped basic, choices, references, structured and computed. A definition accepts all of them; which values are checked is up to the records;
  - `records.Index {id, fields, unique}` and `records.Access {read, create, update, delete}` (row rule expressions) are declared only. Forge's parts 3d and 3g build them;
  - `records.Check(e, known)` is every problem with a definition:
    - names, and duplicate field names (case-insensitive, among visible fields);
    - field and option ids;
    - unknown types;
    - choices without options;
    - relations to unknown types;
    - scales and currencies;
    - lists without items, objects without fields;
    - formulas without an expression;
    - rollups over a field that is not a relation;
    - the title field, and indexes over missing or hidden fields;
  - `records.Models()`: `EntityTypeVersion` (`records_entity_versions`: tenant, entity id, version, name, owner, the definition as JSON, who published it and when, and the event's stream and sequence).
- **`records/entities`**:
  - The target type is `entity` on the `def` stream. Events: `created`, `infoSet`, `fieldAdded`, `fieldUpdated` (the whole field), `fieldRemoved`, `fieldRestored`, `indexAdded`, `indexRemoved`, `accessSet` and `published`.
  - The projectors are `records.entity` (`Draft {entity, rev, published, publishedRev, updatedBy, updatedAt}`) and `records.entityPublished` (the last published `EntityType`).
  - The commands are `entity.create`, `setInfo`, `addField`, `updateField` (a merge: a property left out stays, `null` clears it), `removeField`, `restoreField`, `addIndex` (id `by_<fields>` when left out), `removeIndex`, `setAccess` and `publish {rev}`. They need `records.write`, and publish needs `records.publish`. Like `bp.publish`, `entity.publish` refuses a draft that moved since the publisher's rev. Each command's tool reports `{rev, published, fields}`.
  - The queries are `entity.describe {id, published?}` (the draft, or with `published` the last version: `{entity, rev, published, publishedRev, changed}`) and `entity.list {owner?}` (summaries keyed by `entity.<id>`). Both need `records.read`.
  - `entities.Follow(args, deps)` starts the versions follower.
- **`records/tools`** (`recordstools.Contribute`): `entity.describe`, `entity.list` and `entity.listFieldTypes`. The commands' own tools come from `livetools`.
- **`services/entityservice`**, **`rest/entityhandlers`** and **`rest/entitydto`** serve the published versions under `/records/entities`:
  - `GET /records/entities` gives each type's last version;
  - `POST /records/entities/get {id, version?}` gives one version's definition (the last when no version is named);
  - `POST /records/entities/versions {id}` lists the versions, newest first.
- **`live/project`**: `Projections.Follow(ctx, tenant, area, name, subjects, fn)` runs a side effect per event in order, as a durable consumer. An error retries the event a second later. See [Live.md › Changed in slice 16](Live.md#changed-in-slice-16).
- **Wiring**: `serve.go`, in Foundation and in Forge, migrates `records.Models()`, calls `records.ContributeAccess` and then `entities.Contribute` and `recordstools.Contribute` before `livetools`, and registers `entityhandlers` on `api`.

### Browser
- `src/services/Entities.ts` is the REST client: `listEntityTypes`, `getEntityType` and `listVersions`, with the `EntityType` and `EntityField` DTOs. `records` is in the `foundation()` plugin's routes.
- Editors read drafts with `useQuery('entity.describe', {id})` and change them with `useCommand()`. Forge's Data Designer (forge 03c) is the first editor.

### Verification of slice 16
- `go test ./features/records/...` passes, as do `cognition/drafts`, `live/...` and `ui/...`.
  - `records/entities`: *Task* is defined by commands (`title` text required, `done` bool, `due` date, `assignee` relation → user). `title` is renamed `summary`, and a second subscription to `entity.describe` receives the rename with the same field ids. `due` is removed (hidden) and restored. A stale publish is refused, version 1 is published, `entity.describe {published}` returns it, and its row reaches SQLite with the event's sequence.
  - The test also checks rejections, each with problems: a duplicate field name, a relation to an unknown entity type, a title field that does not exist, an enum without options, an unknown type, a type change, removing the title field or an indexed field, and restoring a field whose name was reused.
  - `records/tools`: the tools a chat model gets (`entity.create` and `entity.addField` from `livetools`, `entity.describe`, `entity.list`, `entity.listFieldTypes`) define *Task* and describe it. No model was in the loop: there is no Gemini key here.
- `serve` (`backend/scripts/build.sh`) with a WebSocket client and `curl`:
  - commands over `/api/v1/live` created *Task*;
  - an `entity.describe` subscription received the rename as a change;
  - a field named like the renamed one was rejected with its path and fix;
  - after `entity.publish`, `GET /records/entities`, `/versions` and `/get` returned version 1.
- Forge's `serve` builds with the same wiring. `cd frontend/common && yarn build` passes, and `frontend/example`'s `yarn lint` passes.

### Decisions to review after seeing it
- Field ids made from names, rather than opaque ids.
- Removing a field hides it, and a hidden field's name can be reused.
- A field's type is fixed once it is made.
- Published versions are copied by a follower, which catches up when the versions are first read after a restart.

## Built in slice 17

### Decisions
Answered before building:
- **One bucket per tenant** ([forge 003-DataModel](../../forge/documentation/plans/archive/003-DataModel.md#open-questions) question 7). The `records.record` projector folds the whole `rec` area into `PRJ_<tenant>_records_record`, keyed `<entityId>.<recordId>`, so a type's records are the keys `<entityId>.*`. It fits the live core as built: no projector per entity type.
- **A field's type can change** ([forge 003b-Records](../../forge/documentation/plans/archive/003b-Records.md#todo) question 1). When the change is published, the records' values are converted. A value that cannot be converted is cleared, with a problem on its record.
- **Deleting an entity type hides it** (03b question 2). `entity.delete` and `entity.restore` take effect at once, without publishing. The records are kept, and record commands on a deleted type are refused.

Decided while building:
- **The record package is `records/data`**, holding the projector, commands, queries and converter, as `records/entities` does for entity types. The plan had `records/store`, `records/commands` and `records/queries`.
- **Records follow the published version.** Record commands check values against the last published version, so a type must be published before it has records, and fields added to the draft take effect when it is published. A rename touches no record: values are kept by field id.
- **A command's target type can come from its args** (`live.Command.TypeOf`). The record commands serve every entity type, and their subject is `evt.<tenant>.rec.<entityId>.<recordId>.<event>`, so the bus reads the type from `args.entity`. See [Live.md › Changed in slice 17](Live.md#changed-in-slice-17).
- **New record ids.** A record's id is a TSID. Go code and tools leave the target out and the bus makes one (`live.Command.NewTarget`), returning it in the ack's `target`. The browser makes its own (`newRecordId()` in `Records.ts`), so a command resent after a reconnect is a duplicate rather than a second record.
- **Only changed fields are recorded.** `record.update` commits `updated` with the fields whose value changes and the values they replaced, so two people changing different fields both keep their change. A value equal to the stored one commits nothing.
- **Lists change by item.** `record.addTo` and `record.removeFrom` commit `added` and `removed` with the items that changed, for `multiEnum`, `tags`, `list` and to-many relations.
- **`expect` is the record's `_seq`.** A stale one is rejected with error code `record_changed` (`live.Problem.Code`, see Live.md).
- **Values are stored normalized.** A decimal is a string with the field's scale, money with a currency a decimal string and without one `{amount, currency}`, a `dateTime` in UTC, a duration in Go's form (`1h30m`), and an enum its option's id (a name is accepted when sent). `richText`, `file` and `volumeFile` are kept as sent until Forge's 3j. Computed fields cannot be set. A field's default is checked against its type when the field is defined.
- **Field ids cannot start with `_`.** A record keeps its own data under `_id`, `_entity`, `_seq`, `_createdAt`, `_updatedAt`, `_createdBy`, `_updatedBy` and `_problems`.
- **The converter is a follower** (`records.converter`) of published events, started like the versions follower: by `entity.publish` before its event commits (`entities.Deps.OnPublish`), and by record commands and `records.list` after a restart. A published version names the fields whose type changed since the last (`Publication.TypeChanges`). For each record holding a value of one, the converter sends the internal `record.convert` command as a service principal. Its id names the event, record and field, and a value that already fits is left alone, so redelivery changes nothing. A computed field's type cannot change, and a new type drops what the old one needed (options, relation, scale, default and the rest) unless the change gives them again.
- **Access**: the `record` resource type, with `read`, `create`, `update` and `delete` (classes read, create, write and delete), on the entity type's path (`tenant:<id>/records/entity:<entityId>`). Forge's 3g adds row rules and moves it under the owning app. It is named `record`, not the plan's `entity`, so that `entity.create` keeps meaning the command that makes an entity type. The built-in *Editor* role has no delete class, so editors cannot delete records.
- **`records.list` scans** up to the `records` section's `scanLimit` (10 000), and fails with `scan_limit` beyond it until indexes come (3d). It takes `where` (field id → value, equality) and keeps a filtered list current: a record that stops matching is removed. Sorting is the client's for now.
- **`records.import` sends one `record.create` per row**, `importConcurrency` (8) at a time. Command ids name the import and the row. A rejected row is reported with its problems (the first 20) and the rest are imported. The plan's "one command per batch" waits for a batch-creating command; atomic batches exist since slice 22 ([Live.md](Live.md#built-in-slice-22)).
- **REST** serves only reading and import (`/records/records/get|list|import`). Records change by commands on the live connection; `recordservice.Create`, `Update` and `Delete` are for Go only.
- **No per-entity event retention.** Events are kept forever on every stream (Live.md, 001-ServerUI question 6), so the setting the plan listed was not made.

### Backend
- **`features/records`**:
  - `records.CheckValue(field, value)` checks and normalizes a value, and `records.Convert(from, to, value)` converts one to a new type: kept if it fits, else read as text, a number or a list and checked again. `records.ItemOf` gives the field each item of a list-like field is.
  - `records.Check` also checks a field's default, and refuses field ids starting with `_`.
  - `EntityType.Hidden` marks a deleted entity type.
  - `records.ContributeRecordAccess` declares the `record` resource type, and `records.ContributeAccess` calls it.
- **`records/entities`**:
  - `entity.updateField` can change a field's type, except to or from a computed type.
  - `entity.delete` and `entity.restore` commit `deleted` and `restored`, which both projections fold at once. `entity.list` summaries carry `hidden`.
  - `entity.publish` records `typeChanges` and calls `Deps.OnPublish` first.
- **`records/data`** (`recordsdata.Contribute`):
  - The `records.record` projector over the `rec` area. Events are `created {values}`, `updated {values, old}`, `deleted {old}`, `added`/`removed {field, items}` and `converted {values, old, problems}`, each with the command, request and principal on the event.
  - The commands `record.create {entity, values}` (no target makes one), `record.update {entity, set, expect?}`, `record.delete {entity, expect?}`, `record.addTo` and `record.removeFrom {entity, field, items, expect?}`, and the internal `record.convert`. Problems are at `args.values.<field>`, `args.set.<field>` and so on.
  - The queries `records.get {entity, id}` and `records.list {entity, where?}`, both needing `record.read`. An empty `id` is null, so a page may bind it to a selection that starts empty (forge 68w-3).
  - `Follow(args, deps)` starts the converter, and `Entity(args, store, id)` reads the published version records follow.
- **`records/settings`** (`recordssettings.Contribute`): the `records` section (System › Records), with `scanLimit` and `importConcurrency`.
- **`services/recordservice`**, **`rest/recordhandlers`** and **`rest/recorddto`**:
  - `Get`, `List` (oldest first) and `Import`, served at `POST /records/records/get|list|import`;
  - `Create`, `Update` and `Delete`, for Go only.
- **`records/tools`**: `recordstools.ContributeRecords` adds `records.query` (a one-time read, 50 records by default) and `records.import`. The `record.*` commands are tools from `livetools`, and `record.create`'s tool takes no target and returns the one it made.
- **Wiring**: `serve.go`, in Foundation and in Forge, registers `recordssettings` and `recordsdata.Contribute` and `recordstools.ContributeRecords` after the entity types. It sets `entities.Deps.OnPublish` to start the converter, and registers `recordhandlers` on `api`.

### Browser
- `src/services/Records.ts` is the REST client (`get`, `list`, `import`), with the `RecordData` type, `newRecordId()` (a TSID made in the browser) and `compareRecordIds`.
- `EntityType` in `Entities.ts` has `hidden`. In `live/`, `Ack` has `target` and `Problem` has `code`.
- Editors read records with `useQuery('records.list', {entity, where?})` and change them with `record.*` commands. Forge's Data Designer is the first ([forge DataDesigner.md](../../forge/documentation/DataDesigner.md)).

### Verification of slice 17
- `go test ./features/records/... ./features/live/... ./features/ui/... ./features/cognition/drafts/... ./features/authz/...` passes, and `records/data` passed five runs in a row.
  - `records/data`, with *Task*:
    - Create, update, add to, remove from and delete each commit the event described above, with the replaced values.
    - Two connections, each with its own bus, toggle `done` at once: both commit, in turn, and the projection ends with the later one at its sequence.
    - Two connections change different fields at once, and both are kept.
    - Rejections, each with its problem: a stale `expect` (`record_changed`); a wrong type; a missing or cleared required field; an unknown field; an unpublished entity type; a deleted one (and accepted again after `entity.restore`).
    - Renaming a field writes no record event, and the records read the same.
    - `points` changes from text to number: `3` and `8` become numbers, and `five` is cleared with a problem.
    - **Acceptance**: the projection's bucket and consumer were deleted and rebuilt from the stream, and the 999 records equal the ones before.
    - Importing 1 000 rows (one invalid) creates 999 and reports row 7. A second subscriber to `records.list {where: {done: false}}` sees the 500 open ones arrive, and loses one when it is toggled done.
  - `records/entities`: a type change drops the enum's options, `entity.delete` and `restore`, a bad default, and a `_` field id.
  - `records/tools`: `record.create` without a target makes an id, `records.import` creates 2, and `records.query` with `where` finds 1.
- `serve` builds and runs (Forge's, `backend/scripts/build.sh`), and so does Foundation's. `cd frontend/common && yarn build` passes. Forge's Data Designer was seen with two users in headless Chromium ([forge DataDesigner.md](../../forge/documentation/DataDesigner.md#verification-of-part-3c)).

### Decisions to review after seeing it
- Records follow the published version, so a type must be published before it has records.
- A value that cannot be converted is cleared, with a problem on its record, and kept only in the record's history.
- Deleting an entity type takes effect at once, without publishing.
- The `record` resource type, and *Editors* not deleting records.
- Values stored normalized: a decimal as a string, an enum as its option's id.

## Built in slice 18

### Decisions
Answered before building, in [forge 003-DataModel.md](../../forge/documentation/plans/archive/003-DataModel.md#open-questions) and [forge 003d-Indexes.md](../../forge/documentation/plans/archive/003d-Indexes.md#todo):
- **Records and their index entries change in the same fold** (003-DataModel question 2). The `records.record` projector's `Keep` (Live.md › Changed in slice 18) writes a record's index entries before the record is written and the event acknowledged. An index is never behind the records, and both are rebuilt together. The planner checks every record it reads against the query, so a query never returns a record that does not match; at worst a record is missing for the moment between its entry and its value.
- **An index's order lives in memory** (03d question 1). NATS KV lists keys in write order and filters only whole tokens, so it cannot walk a range in order. The entries stay a KV projection, and each index a query uses is loaded into a B-tree (`google/btree`) on first use and kept current by watching its keys.

Decided while building:
- **One side bucket per tenant**, `PRJ_<tenant>_records_index`, beside the records' (003-DataModel question 7 left index buckets to 3d). An entry is the key `<entityId>.<indexId>.<token>….<length><recordId>`: a token per field, then the record id after its length in three digits, so ids sort as `compareRecordIds` does (a shorter TSID is an earlier one). The value is `1`. A record keeps the list of its entries in its projected value's `kept`, so a change deletes exactly the entries it no longer has.
- **Order-preserving tokens** (`records.SortTokens`). A value becomes bytes that compare as it does, written in base32hex, whose alphabet is in ASCII order, so one token is one key part. `.` sorts below every token character, so a shorter token sorts first.
  - No value is `0` and sorts first. Every value starts with `1`.
  - A number is its IEEE bits with the sign flipped (all bits, when negative).
  - A decimal or money is a sign, an exponent and its significant digits, which are flipped for a negative number and end in `0xFF`. Scale does not matter: `1.2` and `1.20` are the same token. Money without a fixed currency sorts by currency first.
  - A `dateTime` is its Unix seconds and nanoseconds, a `duration` its nanoseconds, a `date` its text.
  - An enum sorts by its option's position in the field, so *low, medium, high* sort as listed.
  - Text sorts by its first 120 bytes in lower case, then as written. Texts that agree that far sort by record id.
  - A list-like field (`tags`, `multiEnum`, a to-many relation, a list) is entered once per item.
  - `richText`, `json`, `object`, files and computed fields have no order. `records.Check` refuses an index over them, an index with more than one list-like field, and an index id starting with `_`.
- **Indexes follow the published version**, as records do. `entity.publish` names the indexes a version adds, removes or changes (`Publication.IndexChanges`: their fields, or how those fields sort). The **indexer** (`records.indexer`, a follower of published events started with the converter) rebuilds them with `Rekeep`, record by record. It makes two passes: the second, once the projector has settled, takes the records that changed during the first, since one folded while the version was being set may have kept the old entries.
- **Every entry is written on every fold**, and only those no longer wanted are deleted. A fold whose write was refused (`Rekeep` changed the record meanwhile) is folded again, and it cannot leave an entry missing. It can leave a stray one, which the planner skips: a record is read at an entry only when that entry is one of its current ones.
- **The query** (`data.Query`): `entity`, `where` (equality, as in slice 17), `filter` (`{field, op, value}` or `{and}`/`{or}` of filters), `sort` (`[{field, desc}]`), `limit`, `cursor` and `fields`. The ops are `eq`, `ne`, `lt`, `lte`, `gt`, `gte`, `in`, `prefix` and `contains`. A record without a value matches only `eq null` and `ne` a value. `prefix`, and `contains` on text, ignore case. `contains` on a list-like field is an item it holds. Ranges compare in sort order. `_id`, `_createdAt` and `_updatedAt` can be filtered and sorted by.
- **The order**: by the sort's tokens, then by record id in the last sort field's direction (ascending without a sort). A record without a value sorts first ascending and last descending. A scan sorts with the same tokens, so an index and a scan always agree.
- **The planner** scores each index by how many of its leading fields have an `eq`, `contains` (list-like) or `in` condition, plus one for a range or prefix on the next field. Only the top-level `and`'s conditions count.
  - When the sort is exactly the index's remaining fields, in one direction, the planner **walks** the index in order from the cursor and reads only the page (`ordered`). A query with no usable condition walks an index whose fields are the sort.
  - Otherwise it **looks up** the index's matches, then sorts them in memory. An `or` whose branches each have an index takes the union (`index: "a+b"`).
  - Otherwise it **scans** the type's records, up to the `records` section's `scanLimit`, and says so: `plan {scan, read, complete}`. A scan, or an ordered walk, that stops at the limit has `complete: false`.
- **The cursor** is the page's last row (its sort tokens and id) in base64url. An ordered walk seeks to it, and the other plans drop the rows up to it.
- **`records.list` stays a live, keyed list.** Its snapshot comes from the planner (`where` and `filter`, no sort or limit), and its changes from `Updates`, started before the snapshot is read. It still fails with `scan_limit` when a scan cannot read every record. Sorted pages that stay live (moves and windows) are Forge's 3e. One-time sorted pages are `recordservice.Find`, `POST /records/records/find` and the `records.query` tool.
- **Not built**: unique indexes are declared but not enforced. The plan has no answer yet for a check made while a concurrent create is still being folded.

### Backend
- **`features/records`**: `Order.go`, with `SortTokens`, `SortToken`, `PrefixRange`, `Token` and `NullToken`, and `Sortable` and `Indexable`. `records.Check` checks indexes as above.
- **`records/entities`**: `Publication.IndexChanges`, made by `entity.publish`.
- **`records/data`**:
  - `Index.go`: the projector's `Keep`, `IndexBucket`, `IndexKeys`, `EntryTokens`, `EntryID`, the in-memory trees and the indexer (`Follow` starts it before the converter). Published entity types are cached per set of projections, so a fold does not read them; the indexer refreshes them.
  - `Find.go`: `Query`, `Filter`, `Sort`, `Result {records, next, plan}`, `Plan {index, ordered, scan, read, complete}`, `Ops`, and `Find(args, deps, query)`.
  - `records.list` takes `filter`.
  - `Deps.Projections` also needs `Updates`, `Side`, `Rekeep`, `Settle` and `Context` (`project.Projections` has them), so `serve.go` is unchanged.
- **`services/recordservice`**: `Find(FindArgs{Query})` returns `FindResponse{Result}` (`record.read`). It is served at `POST /records/records/find` (`FindRecordsRequest`, `FindRecordsResponse`), and `List` takes `Filter`.
- **`records/tools`**: `records.query` reads a page through `Find`, with `filter`, `sort`, `limit` (50), `cursor` and `fields`, and reports `next` and the plan.
- The `records` section's `scanLimit` now bounds what a query reads without an index.

### Browser
- `Records.ts` has `find(request)`, with `RecordFilter`, `RecordSort`, `FindRecordsRequest`, `FindRecordsResponse` and `QueryPlan`, and `ListRecordsRequest.filter`.

### Verification of slice 18
- `go test ./features/records/... ./features/live/... ./features/ui/... ./features/cognition/drafts/... ./features/authz/...` passes, and `records/data` passed eleven runs in a row. Slice 17's type-change test stopped waiting once `five` had its problem, before the converter reached `8`, and failed about half the time once folds got slower. It now waits for all three.
  - `records`: the encodings sort as their values do, checked against exact rationals, times and durations. The cases cover negative and positive numbers, random decimals at scales 0, 2 and 4 (and money), dates and date-times from 1600 to 2400 with nanoseconds, durations, text in mixed case, enums and booleans. No value sorts first, and a prefix's range holds exactly the texts starting with it.
  - `records/data`, the **acceptance** test: two entity types, `item` with eight indexes (number, decimal, money, text, `done`+`due`, `dateTime`, enum, and `tags`+`n`) and `plain` with none, hold the same 300 random records, some values missing.
    - 300 random queries are read page by page from both: nested `and`/`or`, every operator, twelve sorts in both directions, and pages of 13 and 60 or all. Each gives the same records in the same order, with `plain` always scanned and most of `item`'s from an index.
    - After 150 random updates (fields cleared too) and deletes on both, 300 more agree.
  - An unindexed filter over 150 records with a scan limit of 100 reads 100 and says `scan, complete: false`. An indexed one reads only its matches.
  - An index added to a type with 60 records is built by the indexer. It then follows a create, an update that moves a record out and a delete, and the page reads only the matches. Removing the index removes its entries.
  - A cursor walks every page exactly once, ascending and descending, over an index's order and over a sort no index gives, with duplicate sort values and missing values. An ordered page reads at most one record more than it returns.
  - Bad queries are refused with their reason: an unknown field, a range or sort on a list, an unknown operator, a value of the wrong type, a bad cursor. So is an index with two list-like fields.
  - `records/tools`: `records.query` with `where` reads through `Find`.
- **Benchmark** (`BenchmarkQueries`, 100 000 records, two indexes, a 4-core AMD EPYC 7763 codespace):
  - Publishing the records as events takes 1.3 s. Projecting them with their index entries takes 25.7 s (about 3 900 records a second), and loading both indexes into memory 0.76 s.

  | Query | Reads | Time |
  |---|---|---|
  | `done` = false, sorted by `due`, page of 50 (ordered walk) | 51 | 3.5 ms |
  | sorted by `n` descending, page of 50 (ordered walk) | 51 | 3.4 ms |
  | `n` = 500 (lookup, 102 matches) | 102 | 7.1 ms |
  | 100 ≤ `n` < 110, page of 50 (lookup of 1 020, sorted by id) | 1 020 | 58 ms |
  | a `title` prefix, no index (scan) | 100 000 | 0.85 s |
  | sorted by `title`, no index (scan) | 100 000 | 1.13 s |

  A record read is a KV get of about 65 µs, which is most of an indexed query's time.
- `serve` builds and runs (Forge's and Foundation's, `backend/scripts/build.sh`). With a WebSocket client and `fetch` against Forge's:
  - *Task* was defined, its `done, due` index added, and an index over `tags` twice refused;
  - 40 rows were imported;
  - `POST /records/records/find` with `where {done: false}`, sorted by `due` with 5 a page, gave two pages from the index (`ordered`, reading 6 each);
  - a filter on `tags` scanned 40 and said so, and an unknown field was refused with `bad_filter`;
  - a `records.list` subscription with an `and` of `done` and a `due` range received its 6 records, and lost one when it was toggled done.
- `cd frontend/common && yarn build` passes, and so do Forge's `frontend/axiom` `yarn build` and `yarn lint`.

### Decisions to review after seeing it
- Text sorts ignoring case, then as written, by its first 120 bytes.
- Enums sort by their options' order in the field.
- A record without a value sorts first ascending.
- Ties are broken by record id in the last sort field's direction.
- `records.list` stays an unsorted keyed list; sorted live pages wait for 3e.
- Every index a query uses stays in memory for as long as the server runs (about 100 bytes an entry).

## Built in slice 19

### Decisions
Forge's [003e-LiveQueries.md](../../forge/documentation/plans/archive/003e-LiveQueries.md) had no open questions. Decided while building:
- **A new query, `records.find`**, is `Find` as a subscription. It takes the same parameters (`entity`, `where`, `filter`, `sort`, `limit`, `cursor`, `fields`) and gives the same `{records, next, plan}`. `records.list` stays the unsorted list keyed by record, which the Data Designer reads.
- **Ordered lists in the live core.** `live.Delta` has `list`, `index` and `from`. On the list `records`, the ops are:
  - `insert` (the value at `index`);
  - `update` (the value at `from`);
  - `move` (the row at `from` taken out, and the new value put at `index`);
  - `remove` (the row at `from`).

  `key` is the record's id. Indexes count the list as the changes before left it. `next` changes as an `upsert` or `remove` of the key `next`. See [Live.md › Changed in slice 19](Live.md#changed-in-slice-19).
- **One record change, one group of changes.** Rows that left the page are removed first. Then the changed record is moved or updated, then rows that entered are inserted, and then `next` changes. An update is sent only when the fields the query returns changed. An event the page already holds (its `_seq` is not newer) sends nothing.
- **`reached`.** A change that changes nothing tells the subscriber how far it has got. It is sent once the subscription has caught up, when the last event showed nothing, so a client sees its position reach the ack of a write the page does not show. `records.list` sends it too.
- **The snapshot's position is the projector's**, read before the page (`Projections.Folded`, the consumer's ack floor), not the highest sequence among the records read. Every write folded before the read is reported as reached. After that, the position moves only with the updates the subscription has applied.
- **Two ways to hold a page.**
  - **An ordered window.** An index gives the sort and there is a limit (an ordered walk). The view holds the window, and the matches after it that it has seen, up to 256 (*beyond*). It reads the index again only when those run out: the rows missing plus four. A removal from the window does not run the query again. A match read whose value is ahead of the updates the view has applied is left for its own update, so a record is never shown before the position reaches its write.
  - **Every match.** Otherwise (a lookup, a scan, or no limit), the view holds every match after the cursor in memory, with its sort tokens and record. The window is the first `limit` of them. A scan that cannot read every match fails with `scan_limit`, as `records.list` does.
- **A page after a cursor keeps its place.** The cursor is a position in the order (keyset), so a record entering above it changes nothing. A first page, with no cursor, takes a record entering at its top and drops its last row.
- **`next`** is there while matches past the window exist. It is the window's last row, so it changes with that row.
- **The planner reads rows, then pages them.** `Find`'s plans give their rows after the cursor in order (`read`), and `page` keeps the limit. The live view uses `read` for its snapshot and for reading past its window.

### Backend
- **`features/live`**:
  - `Delta` has `List`, `Index` and `From`, and `live.Reached` is the `reached` change;
  - `live.Apply(data, delta)` applies a change to a result held as decoded JSON. UI sessions use it, so a page bound to `records.find` keeps its rows, and a `reached` re-renders nothing;
  - `project.Projections.Folded(ctx, tenant, projector)` is the position the projector has folded.
- **`records/data`**:
  - `Live.go`: the `records.find` view (`runFind`), and `ListName` (`records`);
  - `records.list` sends `reached`, and its snapshot is at `Folded`;
  - `Find.go` is split into `read`, `order` and `page`;
  - `Deps.Projections` also needs `Folded`, which `project.Projections` has.

### Browser
- `Delta` in `LiveConnection.ts` has the list ops, `reached`, `list`, `index` and `from`. `applyDelta` applies them, and `useQuery` moves its `pos` on `reached` without changing its data.
- `Records.ts` has `RecordPage`, the result of `useQuery<RecordPage>('records.find', request)`.

### Verification of slice 19
- `go test ./features/records/... ./features/live/... ./features/ui/... ./features/cognition/drafts/... ./features/authz/...` passes. `records/data`'s live tests passed ten runs in a row and two under the race detector, and the acceptance test passed with six more seeds.
  - **Acceptance** (`TestLiveQueriesEndAsAFreshRead`): `item`, with slice 18's eight indexes, and `plain`, with none, hold 80 random records each.
    - There are 60 subscriptions to `records.find`: random filters, slice 18's twelve sorts, limits of none, 4, 9 and 20, a third of them after a cursor (a page of 5) and some with `fields`.
    - Three connections, each with its own bus, then send 120 random commands at once: creates, updates (some clearing fields) and deletes, on both types.
    - Every subscription ends equal to a fresh `Find`: the same records in the same order, each with the same values, and `next` when it has one.
    - Every subscription reaches the sequence of its type's last write. Every change named the row it applied to: the row at `from` was the key, and an insert was never a row already there.
    - Moves were seen, and more than five of the pages were ordered windows.
  - **Each change on its own**, over `done = false` sorted by `n`, a page of 3:
    - a record that stops matching is removed, and the next one is inserted at the end;
    - one that matches again is inserted;
    - changing `n` moves it, and changing `title` updates it;
    - a record moved past the window is removed.

    A page after a cursor sent nothing when a record entered above it.
  - **Position**: a page opened after four writes is at the last write's sequence, one of those writes not shown. Over 20 creates, half of them outside the filter, the position reached each ack, and every record shown was shown at or after its ack.
- Forge's `serve` (`backend/scripts/build.sh`) was checked with a WebSocket client.
  - *Task* was defined with a `done, due` index, and 12 tasks were created.
  - `records.find` over open tasks, sorted by `due` with 4 a page, sent a snapshot at sequence 12 from the index (`ordered`, 5 read), with `next`.
  - Marking the second task done sent `remove` (from 1), `insert` of the fifth (at 3) and a new `next`.
  - Moving the fourth task's `due` first sent `move` (from 2 to 0).
  - A task created done sent `reached` at its ack.
  - Deleting the first task sent `remove` and the next task's `insert`.
- `cd frontend/common && yarn build` passes, and so do Forge's `frontend/axiom` `yarn build` and `yarn lint`.

### Decisions to review after seeing it
- `records.find` is its own query, and `records.list` stays unsorted.
- A `move` carries the new value, and `next` changes as a key of the result.
- `reached` is sent after every burst of events on the type that shows nothing, to every subscription on it.
- Without an index giving the sort, a live page holds every match in memory, so a lookup with many matches and a small page holds them all.
- An ordered window remembers at most 256 matches past it.
- A first page takes records entering at its top.

## Built in slice 20

### Decisions
Forge's [003f-ExpansionsAggregates.md](../../forge/documentation/plans/archive/003f-ExpansionsAggregates.md) had no open questions. Two gaps found while reading it were asked before building (03f questions 1 and 2):
- **A relation to `user` expands from identity.** Users are rows in the application database and commit no events, so an expansion reads `{_id, username, displayName}` each time the query runs, and only for members of the principal's tenant. A change to a user does not run the query again.
- **Expansions are `expand` on a query, and aggregates are their own query.** `records.find`, `records.query` and `Find` take `expand: [fieldId]`. `records.aggregate` is a new live query, with `recordservice.Aggregate` and a tool beside it.

Decided while building:
- **Where expansions go.** Each record gets `_expanded.<field>`: the related record, or `null` when there is none or it is gone. A to-many relation gives a list in the field's order, leaving out records that are gone. The records are copies; the projection never holds `_expanded`. Expanded records are whole, whatever `fields` the query keeps, and the relation is read from the whole record even when `fields` leaves it out.
- **Expansions are checked when the query is prepared**: a visible relation field, named once, whose target is published (or `user`). Anything else is `bad_expand`.
- **What runs again.** A `records.find` with `expand` and every `records.aggregate` follow the records of each type they read (its own, and the types its expansions point to). After a change they wait the `records` section's `debounceMs` (100) for more, run once, and send the differences: list changes on `records` or `groups` (`remove` for rows that left, then each row moved, updated or inserted in turn), and `next` as a key. A run that changes nothing sends `reached`. A run's position is the projector's (`Folded`), as a snapshot's is. A `records.find` without `expand` still applies changes without running again (slice 19).
- **Aggregations.** `{entity, where, filter, groupBy?, aggregates: [{op, field?, as?}]}` gives `{groups: [{key, values}], plan}`.
  - `count` counts records, or with a field the records that have a value. `sum` and `avg` take a number, decimal, or money field with a currency. `min` and `max` take a field with an order, and not a list.
  - A value is named by `as`, else `op_field` (`count` without a field). Two with one name are refused.
  - A decimal's sum is exact, at the field's scale. Its average is rounded to two more digits, halves away from zero. A number's sum and average are numbers. A sum over no values is 0, and an average, min or max over none is `null`.
  - Groups are ordered by the key's sort token, so no value comes first and enums keep their order. A list-like `groupBy` puts a record in a group per item, and in the `null` group when it has none. Without `groupBy` there is one group, key `null`, even with no records.
  - Changes to groups are keyed by the key's JSON (`true`, `"red"`, `null`). An aggregation reads every record it keeps, from an index or a scan, and fails with `scan_limit` past the scan limit.
- **Rollup fields are not built here.** They are computed fields, which Forge's 3j builds; aggregates are a query.

### Backend
- **`records/data`**:
  - `Expand.go`: `Query.Expand`, `MetaExpanded`, and the expansion of a page's records;
  - `Aggregate.go`: `Aggregation`, `Aggregate`, `Summary`, `Group`, `GroupKey`, `AggregateOps` and `Summarize(args, deps, aggregation)`;
  - `Rerun.go`: the debounced re-run that sends differences, used by `records.find` with `expand` and by `records.aggregate`;
  - `Deps.Users(tenant, ids)` reads users for expansions (`data.User {Username, DisplayName}`). Without it, a relation to `user` expands to `null`.
- **`records/settings`**: `debounceMs` (Re-run delay, 100 ms by default).
- **`services/recordservice`**: `Aggregate(AggregateArgs{Aggregation})` returns `AggregateResponse{Summary}` (`record.read`), served at `POST /records/records/aggregate` (`AggregateRecordsRequest`, `AggregateRecordsResponse`). `bad_expand` and `bad_aggregate` are 400.
- **`records/tools`**: `records.aggregate`, and `expand` on `records.query`.
- **Wiring**: `serve.go`, in Foundation and in Forge, sets `Deps.Users` to read users joined with their membership of the tenant.

### Browser
- `Records.ts` has `FindRecordsRequest.expand`, `aggregate(request)`, `AggregateRecordsRequest`, `RecordGroup`, `AggregateRecordsResponse`, and `RecordGroups`, the result of `useQuery<RecordGroups>('records.aggregate', request)`.

### Verification of slice 20
- `go test ./features/records/... ./features/live/... ./features/ui/... ./features/cognition/drafts/... ./features/authz/...` passes. `records/data` passed four runs in a row before the expansion fix below, and two after it. Its new tests pass under the race detector, before and after that fix.
  - **Expansions** (`TestExpansionsFollowChanges`), with `person` and `job` (an owner, helpers and an assignee):
    - a job expands its owner, its helpers in the field's order (none is an empty list) and its assignee, read from a stand-in for identity, where an unknown user is `null`;
    - the projection holds no `_expanded`;
    - with `fields: [title]` the owner still expands;
    - a live page received a person's rename; after a person was deleted and a job created, it equals a fresh `Find`, with the deleted person gone from a helpers list and an owner;
    - expanding a text field or an unknown one is refused.
  - **Aggregates** (`TestAggregatesEqualAScans`):
    - `item`, with slice 18's eight indexes, and `plain`, with none, hold the same 150 random records.
    - Six aggregations are checked on both: `count` by `done`; `sum`, `avg` and `count` of a decimal; `sum` and `avg` of a number with no group; `count`, `min` and `max` of a date by `tags`; and two filtered.
    - Each equals the same aggregates computed by the test from a scan's records, with exact rationals, before and after 80 random updates (some clearing the decimal) and deletes.
    - A live subscription to each ends equal to a fresh one. Seven bad aggregations are refused.
  - **Debounce** (`TestABurstRunsAnAggregateOncePerWindow`): four connections sent 60 creates in 17 ms with a 400 ms window. The aggregate ran once, and ended equal to a fresh one.
- Forge's `serve` (`backend/scripts/build.sh`) was checked with a WebSocket client and `fetch`:
  - *Person* and *Task* (a decimal `n`, an `owner` relation) were defined and published, and six tasks created.
  - A `records.aggregate` by `done` (count, sum and avg of `n`) and a `records.find` page expanding `owner` with `fields: [title]` sent their snapshots.
  - Marking a task done and renaming the owner in the same window sent one run: the page's two rows updated with the new name, and the two groups updated.
  - `POST /records/records/aggregate` gave the same counts.
  - The first run showed `owner: null` with `fields`, the bug fixed above. The run after the fix showed the owner.
- `cd frontend/common && yarn build` passes, and so do Forge's `frontend/axiom` `yarn build` and `yarn lint`.

### Decisions to review after seeing it
- A relation to `user` expands from identity, and a change to a user does not run the query again.
- Expanded records are whole; `fields` applies only to the records of the query's own type.
- A query with `expand` runs again, debounced, rather than applying changes; 100 ms by default.
- A decimal's average has two digits more than the field.
- A list-like `groupBy` counts a record once per item.

## Built in slice 21

### Decisions
Forge's [003g-Access.md](../../forge/documentation/plans/archive/003g-Access.md) had no open questions. One gap was asked before building (03g question 1):
- **Row rules are `expr-lang/expr` expressions, and they apply to every user**, administrators included. Only service principals (the converter, background work) skip them. Create checks the new record, update checks the record before and after the change, and delete checks it before. An expanded record follows its own type's read rule.

Decided while building:
- **What a rule sees.** `record` is the record's values by field id and its own data (`_id`, `_createdBy`, `_updatedBy` and the rest). `principal` is `{user, tenant, kind}`. A user is named by their id as text, as a relation to `user` holds it, so `principal.user` and `_createdBy` are text and `record.assignee == principal.user` works. A rule must give a bool. `records.Check` refuses one that does not parse, names something other than `record` and `principal`, or is not a bool. A rule over untyped values (`record.n + 1`) cannot be refused there, and when it runs and does not give `true`, it allows nothing.
- **Rules follow the published version**, as fields and indexes do. `entity.setAccess` changes the draft, and `entity.publish` makes it take effect.
- **The read rule is a filter on every read.** The planner checks it with the filter on every record it reads (`planned.match`), so walks, lookups and scans all apply it, and a page fills past hidden records. `records.get` gives `null` for a hidden record, and changes to `null` when it becomes hidden. `records.list` and `records.find` remove a record that stops matching, as they do for a filter. An aggregation counts only what its principal can read, and an expansion leaves hidden records out (`null`, or missing from a list). An index cannot answer a rule, so a rule that hides most records still reads them.
- **Commands.** A record the read rule hides is not there for a command: update, delete, add to and remove from are refused with the same problem as a missing record, so a rule does not tell a principal that a record exists. A create, update or delete rule that refuses is rejected with code `row_rule` at `target`. Its message says what the person may not do (*you may not change this Contact*, and *in that way* when only the change is refused); the rule itself is code and stands only in the problem's `fix`, for a model or an application's builder (forge 099-154). The after-change check folds the command's events into a copy of the record with the projector's own `Apply`.
- **Open queries run afresh on a new version.** Every record query (`records.get`, `records.list`, `records.find`, `records.aggregate`) watches the published versions of the types it reads (its own and those it expands to). When one is published again or deleted, the query stops and starts again from a new snapshot, so a new rule takes effect on open pages at once. Fields and indexes do too.
- **Access stays `record` on `tenant:<id>/records/entity:<entityId>`.** The plan's `tenant:<id>/app:<appId>/entity:<entityId>` waits for apps: there is no `app` resource type yet. The built-in roles grant `record.*` by class, and an app's roles come with forge 05.

### Backend
- **`features/records`**:
  - `Rules.go`: `CompileRule(src)` (compiled once per source), `RuleEnv`, `Allows(rule, record, principal)` and `EntityType.Rule(action)`;
  - `records.Check` checks the rules, at `access.<action>`.
- **`records/data`**:
  - `planned.match` applies the read rule with the filter. `records.get` has its own feed (`runGet`), applying the read rule.
  - The record commands check the read rule on the target, then the action's rule (`decision.rules`).
  - `republished` restarts a record query when a type it reads gets a new published version.

### Verification of slice 21
- The tests above pass (the same runs as slice 20's).
  - **Acceptance** (`TestNoSubscriberReceivesAHiddenRecord`):
    - `doc` has the rules: see your own and shared docs, create only your own, change only what you created, delete only what you own. It starts with 40 docs by three users.
    - Each user holds six `records.find` pages (three sorts, page sizes of none, 3 and 7) and a `records.list`.
    - The three users then send 180 random commands at once, each on its own bus: creating docs owned by anyone, changing owners, sharing, and deleting. 43 were accepted and 137 refused.
    - No snapshot or change any page or list received shows a doc its user may not see. Every page ends equal to a fresh `Find` as its user, and every list holds what a fresh read gives.
    - Each user's `count` equals what they see, and is less than everyone's.
  - **Each rule on its own** (`TestRowRulesInCommandsAndQueries`):
    - creating another's doc is refused by the create rule;
    - updating or deleting a doc the user cannot see is refused as a missing record;
    - a shared doc can be seen, but its update and delete are refused by their rules, with code `row_rule`;
    - a service principal changes it anyway;
    - a doc reassigned away is removed from its old owner's open `records.find`, and their `records.get` turns `null`;
    - a note expanding the doc shows it to its new owner and `null` to the old one;
    - publishing the type without its read rule ran two open pages afresh, and both then showed both docs;
    - a rule that does not parse, gives a number, or names an unknown variable is refused.
  - **Grants** (`TestActionsNeedTheirGrant`, with a policy installed): a *Viewer* cannot create, an *Editor* can create their own doc but not delete it, and a user without a grant cannot open `records.find`.
- Forge's `serve`, with the same client: a read rule `record.assignee == principal.user` was set and published. The open aggregate and page ran afresh, showing only the three tasks assigned to user 1. A rule that does not parse was rejected at `entity.access.read` with its position.

### Decisions to review after seeing it
- Rules apply to administrators too; only service principals skip them.
- A command on a hidden record is refused as a missing record, not as denied.
- Users in rules are text ids, `_createdBy` included.
- A new published version restarts every open record query on its type, from a new snapshot.
- Access stays on `tenant:<id>/records/entity:<id>` until apps exist.

## Built in slice 23

Forge's part 3i ([forge 003i-TaskList.md](../../forge/documentation/plans/archive/003i-TaskList.md)): the Blueprint record nodes, page queries bound to view state, and the demo app's task list, the iteration's demo. The binding and the page are in [ServerUI.md](ServerUI.md#changed-in-slice-23) and [Blueprints.md](Blueprints.md#changed-in-slice-23).

### Decisions
Gaps found while reading the plan, asked before building ([forge 03i › TODO](../../forge/documentation/plans/archive/003i-TaskList.md#todo), questions 1-4):
- **The demo app seeds *Task*.** The first time a tenant opens the task list, the demo app defines and publishes *Task* (owner `app:demo`, fields `title`, `done`, `due`, `assignee`; indexes `by_due` and `by_done_due`) as the tenant's service principal. The Data Designer edits it like any other type afterwards.
- **The list is its own top-level tab**, `app:demo:tasks`, opened from *Open task list* on the demo app's main page. Since slice 28 its page is the *Task list* prefab rather than a Go render function with a table ([ServerUI.md › Built in slice 28](ServerUI.md#built-in-slice-28)).
- **Rows bind `records.find` directly**, with `where` and `sort` bound to view state, so rows arrive as list changes. The "N open" count is a `data.query` graph over the *Aggregate* node.
- **The chat acceptance runs through a real model** (Gemini), as well as through the same commands in a Go test. Columns come from *Task*'s published fields, so a published new field is a column at once.

Decided while building:
- **Write nodes decide as the record commands do.** *Create record*, *Update record*, *Delete record*, *Add to* and *Remove from* (command graphs only) call `data.Write`, which checks the principal may run the record command on the entity type, checks the args against its schema, reads the record with `Decision.Read` and runs the same decision `record.*` runs (values, defaults, required fields, `expect`, row rules). Their events name their record as `NewEvent.Target`, so a graph's writes and its own events commit as one atomic batch ([Live.md](Live.md#built-in-slice-22)). A refusal ends the run as *Reject* does: nothing commits, and the command is rejected with the record command's problems. A command graph that writes records has `area: rec`; its own target may be a record (`task.toggle`) or a name with no events of its own (`taskList.main` for `task.clearDone`).
- **Each write sees the record as committed**: two write nodes on one record in one command both decide on the state before the command, so a record created in a command cannot also be changed by it.
- **Read nodes work in every kind**: *Get record*, *Query* (records.find's request, from the config with a `query` input over it) and *Aggregate* (records.aggregate's, with a `request` input, and `values`, the first group's values, for a plain count). Each applies the read rule as the queries do.
- **A `data.query` graph that read records runs again when they change.** The read nodes note a key pattern (`<entity>.*`) and the entity type's published version; the graph runs again, debounced by 100 ms, when a matching record changes (an updates-only watch), and sends a `replace`. A change folded between the run's read and the watch starting is caught by the projector's folded position, taken before the read.
- ***Subscribe to records* is not built.** The plan lists it, but a node that keeps a subscription needs `prefab.logic` runs (forge 004-Prefabs); a page binds the query instead. *On record changed* is registered as an `app.trigger` event, with no runs until forge 007-Email.
- ***Current user*** (`live.currentUser`, every kind) gives the run's user id as text, as a relation to `user` holds it; a handler uses it to assign a task to whoever clicked.
- **`live.Apply` no longer changes the data it is given.** It copied nothing before, and a UI session's rendered props share the held query's data, so a list change applied in place left the bound prop equal to itself and no patch was sent: an updated row never reached the page. It now copies the list or map it changes.

### Backend
- **`records/data`**: `Write(decision, deps, command, id, args)` (the record commands' decision for another target, `decideRecord` shared with the commands) and `Get` (one record, once, with the read rule).
- **`records/nodes`** (`recordsnodes.Contribute(reg, deps)`, wired in `serve.go` after `recordsdata.Contribute`): the write nodes, *Get record*, *Query*, *Aggregate* and *On record changed*.
- **`live/nodes`**: `CommandHost.Decision`, `Read.Pattern`, the debounced rerun on a pattern, and *Current user*.

### Verification of slice 23
- **Go tests** (`records/nodes`, on embedded NATS with the engine and built-in graphs):
  - `TestWriteNodesCommitAsOneBatch`: one `task.plan` command graph creates two tasks (one with a default, one with tags), updates a third, adds to and removes from its tags and deletes a fourth; all six events are one batch. The same command naming a missing record, or a create without its required title, is refused with the record command's problem, and nothing commits.
  - `TestReadNodesInAHandler`: *Get record* (and a missing one), *Query* with `where` and a descending sort, and *Aggregate* grouped by `done`, in a `ui.handler`; a write node there is an error.
  - `TestAQueryGraphFollowsTheRecords`: a `data.query` graph over *Aggregate* sends a new count after a create, an update, and once after a burst of five creates.
- **Go tests** (`ui/livetest`, the demo through the live connection, two users): `TestTheTaskListWithTwoUsers` opens the list (seeding *Task*), adds tasks from the form (with *Assign to me*, expanded to the user's name), sorts them by due, refuses an empty title, filters Bob's list to open tasks while Ada ticks one done, sorts Bob's by title, toggles one task from both sessions at once (it ends open, two events on, and both sessions' rows show the same `_seq`), clears the done tasks, and adds and publishes a `priority` enum with `entity.*` commands, as the chat's tools send them: Bob's open page gains the column with its labels, and a new task gets `medium`. `TestTheGraphsAreValid` resolves all 20 the demo app graphs.
- **In headless Chromium**, Forge's `serve` and Axiom, with two accounts (Ada, owner; Bob, editor):
  - Opening the list from the demo app seeded *Task*; the columns came from its fields.
  - Ada's new task reached Bob's list in about 200 ms, with Ada as assignee; her tick reached her own row in about 250 ms and left Bob's open-only list at once, and both counts agreed.
  - Ada and Bob clicked one task's checkbox at the same moment: both screens showed it open again, and the counts agreed.
  - Bob sorted by title, descending, without changing Ada's order; *Clear done* removed the done task from Bob's list in about 190 ms.
- **The chat acceptance with a real model** (Gemini, from Ada's Chat, ⚡ Fast, `gemini-3.5-flash-lite`): "add a priority field with low, medium and high to tasks, default medium, and show it as a column" listed and described the entity types, sent `entity.addField` (enum, options low/medium/high, default medium) and `entity.publish {rev: 5}`, each approved in the chat, and the task list then had a *Priority* column. 💡 Standard was refused by Gemini as overloaded, and 🧪 Deep's configured `gemini-2.5-pro` is no longer offered (see [plans/Backlog.md](plans/Backlog.md)).
- **The whole suite** passes but for `records/data`, which fails about one run in five on HEAD as well: a race making a projection's bucket (`stream name already in use`) loses records in whichever test hits it (in [plans/Backlog.md](plans/Backlog.md)).

### Decisions to review after seeing it
- the demo app seeds *Task* as the tenant's service principal, the first time anyone opens the list.
- A record written twice in one command sees the committed state both times.
- A `data.query` graph over records sends its whole result again on every change (debounced), unlike `records.find`.
- *Subscribe to records* waits for prefab logic.
- A field's default applies to records created after it: existing tasks showed an empty *Priority*.
- From chat, the model added and published the field, then looked for a way to "show it as a column" (Volumes, queries) and stopped without a reply: it cannot know that the list's columns follow the published fields.

## Built in slice 24

Forge's part 3j ([forge 003j-RicherFields.md](../../forge/documentation/plans/archive/003j-RicherFields.md)): rich text, files, computed fields and search, the last part of iteration 3. Forge's Data Designer gained their settings ([forge DataDesigner.md](../../forge/documentation/DataDesigner.md#changed-in-slice-24)).

### Decisions
Asked before building:
- **Rich text is ProseMirror JSON** (forge 035-Docs question 1): a document `{type: "doc", content: [nodes]}` as TipTap and Milkdown save it. The records check its shape (every node has a type, a text node its text, `attrs` an object, `marks` a list of `{type}`, at most 64 deep), not a schema, which belongs to the editor; `records.PlainText` is its text, a line per block, for search and for a model.
- **Computed values are written by events** (forge 003-DataModel question 9). After a record command decides its change, the decision works out the record's computed fields as they will be and puts those that differ in the record's last event (`Change.Computed`), so they can be indexed and sorted, and a projection rebuilt from the stream equals the one it replaced. The internal `record.recompute` writes them again.
- **Records are a retrieval source, off by default** (forge 003-DataModel question 10): `records`, searched only when RAG Search's *Records* switch is on, with row rules applied.

Decided while building:
- **Formulas** are `expr-lang/expr` over the record's fields by id (`quantity * price`), reading only the fields above them (formulas and rollups included); decimals and money with a currency are numbers in them, rich text its text. A formula is type checked as it is defined: `records.Check` compiles it against the types of the fields above it, so `title * 2` or an unknown name is refused at `entity.fields.<id>.formula`. A field whose values may be anything (json, a rollup not yet published) is allowed by name, untyped. A formula that fails at run time, or reads a field without a value, has no value.
- **A formula's and a rollup's value type is worked out at publish** (`records.Resolve`, in `entity.publish`): `Field.Returns` is `number`, `text`, `bool` or `json` for a formula, and for a rollup `number` (count, and sums of numbers), `decimal` or `money` (sums and averages keep the field's scale, averages two digits more), or the related field's own type for min and max. `records.ValueField` reads a computed field as a field of that type, so `Sortable`, `Indexable` and the sort tokens treat it like one. A rollup over a field that cannot be summed, or over users other than counting, or over a type not yet published, refuses the publish.
- **Rollups are kept current by a follower**, `records.rollups`, on the `rec` stream: for every record event it finds the published types with a rollup over that record's type, finds the records whose relation field holds it (`eq`, or `contains` for a to-many relation, through the planner), and sends each `record.recompute` (id `rollup-<seq>-<entity>-<id>`, so a redelivery is a duplicate), after the projector has folded the event. A recompute that changes nothing commits nothing, so rollups over rollups settle. A record's own relation change recomputes it in its own decision. A rollup counts only related records that exist.
- **Publishing a changed computed field recomputes every record of the type**: `Publication.ComputedChanges` lists the computed fields added or changed, and the converter's follower sends `record.recompute` for each record.
- **`recomputed` events leave `_updatedAt` and `_updatedBy` alone**: a rollup that changed because a related record did does not make the record look edited.
- **createdAt, updatedAt and createdBy take the record's own data** as the event is folded (`Change.Meta`: field id → `_createdAt` …), so they equal it exactly; `createdBy` is the user id as text, as a `user` field holds it.
- **autoNumber takes the next number from a counter** per entity type, the target `_counter.<entityId>` in the `rec` area (folded by `records.record` as `{n}`; entity ids may no longer start with `_`). The create's `counted` event commits with its `created` event as one atomic batch, so concurrent creates get distinct numbers with no gaps. Records made before the field get none.
- **The bus holds a command's other targets when it names them** (`live.Command.Holds`): `record.create` on a type with an autoNumber names its counter, so one server's creates take numbers in turn instead of conflicting. Creates on two servers at once can still conflict on it, three times at most.
- **The bus sends a batch again when JetStream has too many in flight** (`project.IsBusy`, error 10210): nothing was stored, so it waits a few milliseconds and tries again, up to 50 times, instead of failing with 500. Sixty concurrent creates hit it.
- **Files are kept in a JetStream object store bucket per tenant**, `FILES_<tenant>`, each object named by a new TSID with its name, content type and uploader in its metadata. A `file` field holds `{id, name, size, contentType}`. Uploading needs `record.create` or `record.update` on the entity type and is bounded by the `records` section's new `maxFileMB` (25). A record command takes only a file its sender uploaded (or one the record already held): a file's id alone gives no one its content (`file_not_found`).
- **A file is served at `/api/v1/records/files/<entity>/<record>/<field>/<file>`** only to someone who can read the record (its row rule included) and only while that field holds it; to others it does not exist (404), or 403 without `record.read`. Images, audio, video, PDF and plain text show inline; everything else (HTML and SVG included) downloads, with `nosniff` and a sandboxing CSP, since uploads are served from the app's own origin.
- **A `volumeFile` holds `{volumeId, path}`**, a path inside the volume; it is checked, not served (opening it through its Volume is not built).
- **Search is a LanceDB table per tenant** (since forge 099-073 one per embedding model, `records_<dimensions>_<model>`, `AIChatEmbed.md`), beside the Chronicle entries: a row per record with searchable text (its searchable fields' text, a line each; options by name), its title, a text hash and, when it could be embedded, its vector. The `records.search` follower keeps it from the `rec` stream, after the projector has folded each event; `records.searchDefs` indexes a type's records again when a publication changes its searchable fields or title field (`Publication.SearchChanged`). A text whose hash is unchanged is not embedded again. Without a key, records are found by keyword only.
- **Searching fuses the keyword and vector rankings** with retrieval's `fuse`, weighted by the Lexical ↔ Semantic dial (`lexicalSemantic`, -5 … 5). At 0 or below, only records with a keyword match are found, the vectors only ordering them; above 0, records near in meaning join them. A vector search always returns its nearest rows, and a search box should not show records without the words.
- **`records.search` is a live query** run again, debounced, each time the search index changes (`rerunOn`, fed by the index's own change notifications rather than the records projection, which it lags). Without an entity it searches every type the user may read; each hit is read from the projection and kept only when the read rule allows.
- **Searchable fields** are text, longText, richText, enum, multiEnum and tags, and formulas giving text; marking another type is refused at `entity.fields.<id>.searchable`.
- **Converting** text to richText makes a paragraph per line; richText to text keeps its text; a file or volume file becomes its name or path as text.

### Backend
- **`records`**: `Field.Returns` and `Field.Searchable`; `Computed.go` (`IsComputed`, `MetaOf`, `ValueField`, `CompileFormula`, `Resolve`, `FormulaEnv`, `EvalFormula`, `SearchableType`); `RichText.go` (the rich text, file and volume file checks, `PlainText`, `DocFromText`, `FileRef`, `FilesOf`, `VolumeFileRef`, `SearchText`, `TitleOf`). `Unchecked` is gone: every field type's values are checked.
- **`records/entities`**: `entity.publish` resolves computed fields and records `ComputedChanges` and `SearchChanged`; entity ids may not start with `_`.
- **`records/data`**: `Change.Computed` and `Change.Meta`; the `recomputed` and `counted` events and the counter target `_counter`; `Computed.go` (the decisions' computation, rollups, file checks, `counterOf`); `record.setRichText` (a rich text field's whole document) and the internal `record.recompute`; `Rollups.go` (the `records.rollups` follower, `WaitFolded`, `RecordsOf`, `PublishedTypes`); `Search.go` (the `Searcher` interface, `SearchRecords`, `Visible`, the `records.search` query); `Files.go` (`Upload`, `ErrTooLarge`); `Deps.Files` and `Deps.Search`; `rerunOn` beside `rerun`.
- **`records/files`**: the tenants' object store buckets (`Put`, `Uploader`, `Open`, `URL`).
- **`records/search`**: the LanceDB store and `Index` (`data.Searcher`: the two followers, `Search`, `Changes`), and `Contribute`, the optional `records` retrieval source (segments keyed by record and `_seq`, titled `<entity> › <title>`, located by `entity` and `recordId`).
- **`records/nodes`**: *Upload file* (`server.action` and `ui.handler`: text or base64 content), *File URL* and *Search records* (every kind; a `data.query` graph runs again when the types it searches change).
- **`records/tools`**: `records.search`.
- **`recordservice`**: `Search` (`POST /records/records/search`), `Upload` (`POST /records/files/upload`, multipart `entity` and `file`) and `OpenFile` (`GET /records/files/:entity/:record/:field/:file`); `impl.WithFiles`.
- **`live`**: `Command.Holds`; in `live/bus`, the held targets and the busy retry; `project.IsBusy`. **`retrieval`**: `Source.Optional`, and `Location.Entity`/`RecordID`; RAG Search's `sources` default gains `records: false`.
- **Wiring**: `serve.go`, Foundation's and Forge's, makes the files store and the search index (`recordssearch.New(lanceRoot, current, embed, deps)`, embedding through `embedservice` with feature `records-search`), sets `Deps.Files` and `Deps.Search`, passes `WithFiles`, and contributes the retrieval source.

### Browser
- `Records.ts`: `search`, `upload(entity, file)`, `fileUrl(...)`, `plainText`, `docFromText`, and the `FileRef`, `RichTextDoc`, `SearchRecordsRequest` and `RecordSearch` types; `Entities.ts`: `returns` and `searchable`; `Conversation.ts`: a segment location's `entity` and `recordId`.
- RAG Search's control has a *Records* switch, off unless turned on.

### Verification of slice 24
- **Go tests** (`records/data`, on embedded NATS):
  - `TestRichText`: a document saved by `record.setRichText` reads back the same blocks, and its plain text is a line per block; saving it again commits nothing; a paragraph as a document, a text node without text, a text field and a string for `record.update` are refused; a text field turned rich text keeps its text.
  - `TestFormulasAndMetadataFields`: `quantity * price` and `total > 100` are computed on create, change when a field they read changes, and clear when it is cleared; `item * 2` and an unknown name are refused as they are defined, as is a searchable number; the formula is sortable as a number once published; republishing it changed recomputes the existing record without moving `updated`; `created`, `updated` and `author` equal the record's own data; setting a computed field is refused; `_counter` cannot be an entity type id.
  - `TestConcurrentAutoNumbersHaveNoGaps`: sixty concurrent creates through one bus get the numbers 1 to 60, and the list shows no counter.
  - `TestRollupsEqualAQuerysAggregate`: projects with sum, count, sum of decimals and max over a to-many relation, min over a to-one, and a formula over a rollup; 30 items and 8 projects, then 120 random item updates, adds, removes, creates and deletes. Every rollup settles (in under a second) on what `records.aggregate` gives over the same items, and the formula follows it.
  - `TestFilesAreServedToReadersOnly`: with grants installed, an upload by user 5 is set on their record and read back by them; user 6 (an editor the row rule hides it from) gets 404, a user without a grant 403 (for the upload too); a file the record does not hold is not served through it; user 6 cannot set user 5's file, nor anyone a missing one; once the record is shared, user 6 reads it.
- **Go tests** (`records/search`, with LanceDB and a stand-in embedder): `TestSearchFollowsTheRecords`: a word in a searchable field (rich text included) finds the record and a field not marked searchable is not searched; the row rule hides each user's pages from the other; a live `records.search` gets its snapshot, a `remove` when the word leaves the record (and a one-time search stops finding it), and an `insert` when another record gains it; a deleted record is not found; the `records` retrieval source is optional, finds the record for its owner and nothing for another user.
- **Go tests** (`records/nodes`): `TestFileNodes` runs *Upload file* (base64) and *File URL*, and checks the three nodes' descriptions; (`retrieval`) `TestOptionalSourcesAreSearchedWhenNamed`.
- **The suite** for `live`, `records`, `retrieval`, `ui`, `cognition` and `tools` passes.
- **In headless Chromium**, Forge's `serve` and Axiom (no Gemini key, so keyword search only): over the page's live connection, *Item* (searchable title and rich text notes, points, a file) and *Project* (items, an autoNumber, a sum rollup, a formula over it, createdAt) were defined and published; a project over two items read `total` 13 and `double` 26 after one item's points changed from 4 to 10, `no` 1 and `created` equal to `_createdAt`; a file uploaded through `POST /records/files/upload` and set on an item was served back; a search for "stripes" found the item by its rich text. The Data Designer showed the rollup's settings, the *Searchable* switch, and the records with rich text as text and the file as a link with *Upload*.

### Decisions to review after seeing it
- Rollups recompute through a follower and commands: a busy related type writes a `recomputed` event per related record per change.
- `recomputed` leaves `_updatedAt` as it was.
- A formula reads only the fields above it.
- At 0 or below on the dial, search shows only records containing the words.
- Records made before an autoNumber field have no number; creates on several servers at once can conflict on the counter.
- Uploads not set on any record are kept (purging waits for forge 003-DataModel question 6).
- Unsafe file types download rather than show.


## Since slice 33
Forge 05c ([Apps.md › Built in slice 33](Apps.md#built-in-slice-33)): `records.Resource` puts an installed manifest app's own entity types at `tenant:<id>/app:<appId>/entity:<id>` (`records.SetPlacement`, set by `serve.go` to `installs.Placement`), behind the `app` fence on the `record` type. Row rules are per principal: `EntityType.RuleFor(ctx, p, action)` is the type's rule `&&` the `or` of the app roles' rules for the type (`authz.RowRules`); every query, subscription, command, node and tool uses it in place of `Rule`. A new record read or write must call `RuleFor`, never `Rule`.

## Changed in slice 40
Forge's part 6d ([Apps.md](Apps.md#built-in-slice-40)): every field type has a `title`, `tags` and `examples` (fields as `entity.addField` takes them), checked by `TestFieldTypesMetadata`; `entity.listFieldTypes` and `forge.describe {ref: "field:<type>"}` give them. Every `entity.*` command's fields are described.

## Changed in slice 51
For forge 07j ([RBAC.md › Built in slice 51](RBAC.md#built-in-slice-51)):
- **The `principal` field type** (computed, `Field.Kind` `agent`, the default; at most one per entity type, at the top level): each record of the type defines an agent principal whose id is the record's own, written into the field by the create's decision (only for a numeric id); its name is the record's title and it is retired when the record is deleted. `recordsdata.Agents` is authz's directory of them (`records.PrincipalField`). Its value reads as `text`.
- **Row rules** see `principal.agent`, `principal.onBehalfOf` and `principal.hasRole(role, record)` (`authz.HasRole`), and `principal.kind` is `agent` in an agent's runs.

## Built in slice 52

Forge's part 7k ([forge 007k-RelationalProjection.md](../../forge/documentation/plans/archive/007k-RelationalProjection.md)): an entity type can keep its records in a table of the tenant database too, which the query planner reads, so a type of tens of thousands of records (a mailbox) lists, counts and sorts within budget. Forge's Data Designer shows it as *Large table* ([forge DataDesigner.md](../../forge/documentation/DataDesigner.md#changed-in-slice-52)).

### Decisions
Asked before building:
- **GORM and portable SQL; full-text search stays on LanceDB** (forge 07k question 1): the tables are made by GORM's `AutoMigrate` on a model built from the fields, and queried with SQL that SQLite and Postgres both take (quoted identifiers, row values, `LIMIT`, `EXISTS`). Full-text search stays behind an interface, `data.Searcher`, and its index is LanceDB's (`records/search`), not FTS5 or `tsvector`, which the user judged more efficient; so `records.search` over a large table is unchanged, and no FTS table is made.
- **One consumer per database** (forge 07k question 2, a gap found while reading): the database names itself (`records_db_instance`, a TSID made once), and the followers that write its tables are named after it, `records.tables.<instance>` (published types) and `records.sql.<instance>.<entity>` (a type's records). Each SQLite file, one per process, gets every row; a shared Postgres would have one consumer.

Decided while building:
- **`entity.setStorage {storage: {projection: "sql"}}`** sets it on the draft (`EntityType.Storage`, event `storageSet`, undone by setting the previous value); it takes effect when published. `{}` goes back to the KV projection alone, and publishing that drops the table.
- **The table is one more projection of the `rec` stream.** A row per record holds the record as the KV projection has it (`data`, folded by the same `data.Apply`), its id, `ord` (the id ordered as `compareIDs` orders it: length, then text), the last event's `seq`, and for each visible field `v<n>` (the value as compact JSON, as `same` compares values), `t<n>` (its sort token, for a field with an order) and `n<n>` (a number as `real`, or a decimal or money with a currency in units of its scale as `integer`, for sums); `_id`, `_createdAt` and `_updatedAt` have columns of their own. A list-like field (`multiEnum`, tags, to-many relations, lists) has a child table, `<table>_l<n>`, a row per item. Column numbers are given once per field id, so field ids never become SQL names. The plan's typed columns became value, token and number columns, so SQL orders and compares exactly as the KV indexes do.
- **Queries filter, sort and page in SQL, then check every row in Go.** `planned.read` hands a large type to `Tables.read`: the filter and the read rule compile to a `WHERE` that keeps at least every matching row (`clause.exact` says whether it keeps only them), `ORDER BY` the sort's token columns and `ord`, and a cursor becomes a keyset (a row value when every direction agrees, so an index answers it). Rows come in pages, each checked with `planned.match`, until the page is full, so the KV path and the table give the same records in the same order, and cursors are interchangeable. Pushed down: `eq`, `ne` and `in` on the value column, ranges and short prefixes on the token column, `contains` on a list through its child table; `contains` on text is checked in Go only.
- **Row rules compile to SQL as far as they can** (`ruleSQL`): `==`, `!=`, `in`, `and`, `or` and `not` over record fields, literals and `principal.user|tenant|kind|app|agent|onBehalfOf`, and ranges over number fields. A part that does not compile keeps every row, and the rule is applied in Go as always. `forge.check` warns about a large table's rule that does not compile in full (`data.RuleCompiles`, in `manifests.Lint`), the type's own and app roles' row rules.
- **Aggregates run in SQL when the filter and rule compile exactly** (`Tables.summarize`): counts, sums and averages (sums of decimals in integer units, then scaled), min and max by token with the value looked up after; grouped by the token column (or the child table, `LEFT JOIN`ed, so a record counts once per item), each group's key read after by one indexed lookup per group (one grouped read past 256 groups), so a count over an indexed field reads the index alone. Anything else reads the rows and aggregates in Go.
- **A read waits for its table** to hold every event of the type committed before it began (the subject's last sequence against the table's `Seq`, up to `Tables.CatchUp`, 5 s, then `table_behind`), so a read right after a command sees it, and the KV projector's position is still a true position for the result.
- **`records.find` over a large table runs again**, debounced, on its type's changes and sends the differences (`rerunFind`), as a page with expansions does; `records.list` takes its snapshot from the table and follows the KV projection's updates; `records.get` reads KV.
- **Making, migrating and rebuilding.** `Tables.ensure` brings a type's table to its published version: a new field adds columns (`AutoMigrate`), and a change to what a column holds (a field's value type, scale, options or their order, a restored field) rebuilds it. A rebuild replays the type's events (an ordered consumer up to the subject's last sequence) into a new table, `rec_<tenant>_<tsid>`, and swaps it for the old one in one transaction with the state row, so a read sees one or the other. Every write runs in a transaction with the type's `records_tables` row (`ProjectedTable`: table, version, columns, `Seq`), and an event at or below `Seq` is skipped, so redeliveries change nothing. Indexes follow the declared ones (their leading fields with an order, then `ord`), plus `ord` alone.
- **The published-types follower uses the publication in its event** when the published projection has not folded it yet, so a storage change is never missed.

### Backend
- **`records`**: `EntityType.Storage` (`Storage{Projection}`, `ProjectionSQL`, `Projections`, `EntityType.SQL()`), checked at `storage.projection`; `ProjectedTable` (`records_tables`) and `DatabaseInstance` (`records_db_instance`) in `Models()`.
- **`records/entities`**: `entity.setStorage`, `EventStorageSet` and its inverse.
- **`records/data`**: `Tables.go` (`Tables`, `NewTables(db, streams)`, `Follow`, `Rebuild`, the schema, model, writer, replay and followers), `TableQuery.go` (`clause`, `condSQL`, `nodeSQL`, `ruleSQL`, `RuleCompiles`, `ready`, `read`, `keyset`, `summarize`, `groupKeys`); `Deps.Tables`; `planned.ruleSrc`; `data.Follow` starts the tables' followers.
- **`apps/manifests`**: `Lint` warns about large tables' rules that do not compile.
- **Wiring**: `serve.go`, Foundation's and Forge's, makes `recordsdata.NewTables(gdb, projections)` and sets `Deps.Tables`.

### Browser
- `Entities.ts`: `EntityType.storage`.

### Verification of slice 52
- **Go tests** (`records/data`, on embedded NATS with a SQLite file):
  - `TestTableAgreesWithKV`: 600 records loaded into a large type and its KV twin; 120 random queries (filters with and, or, every operator; twelve sorts, mixed directions; pages of 3, 7, 50 or all) give the same records in the same order, page by page, every one read from the table.
  - `TestTableAggregatesAgreeWithKV`: count, count of a field, sums of numbers and money, an average of decimals, min and max, grouped by nothing, a bool, an enum, tags, text, a date and a number, unfiltered and under random filters, equal the KV path's.
  - `TestTableFollowsCommands`: an open `records.find` window over the table follows creates and updates; a read right after a command shows it; tags added by `record.addTo` are found by `contains`.
  - `TestTableRebuildsTheSame`: a table dropped and rebuilt from the stream (creates loaded, then updates and a delete by commands) has the same rows; an added field adds its column without a rebuild and is queried; reordered enum options rebuild the table, which sorts as KV does once KV's index is rebuilt; going back to the default drops it.
  - `TestTableRowRules`: four read rules (compiled, partly compiled, not compiled, with `not` and `in`), three users each, a page and a filter, and a grouped count and sum: the table shows each user what KV shows them.
  - `TestTableAtScale` (skipped with `-short`): 50 000 records; the table built in 13 s; a sorted page of 50 (an eq filter and a sort by an index) in 3.8 ms and a grouped count over an indexed enum in 8.4 ms, against budgets of 20 and 50 ms. The same count over a field without an index took 75 ms.
- `TestEveryOpUndoes` undoes `entity.setStorage`; `TestMetadata` passes; the suites of `records`, `records/entities`, `records/nodes`, `records/tools`, `records/search` and `apps/*` pass.
- Not run: `serve` in the browser (the Data Designer's switch was type-checked only), and the plan's full-text budget, which is LanceDB's.

### Decisions to review after seeing it
- Value, token and number columns rather than the plan's typed columns: exact agreement with KV, but the table is less readable by other SQL tools.
- A grouped count is fast only over a field with a declared index.
- A read waits up to 5 s for its table, then fails with `table_behind`.
- `contains` on text is checked in Go: a large table searched that way reads every row (use `records.search`).
- On Postgres, token columns need a `C` collation for SQL to order as KV does.

## Changed in slice 53
Forge's part 7l ([forge ContentComponents.md](../../forge/documentation/ContentComponents.md)).
- **The `markdown` field type**: formatted text as a Markdown string (`FieldTypes`), checked as text, searchable, filterable by `prefix` and `contains` like `longText`, converted from and to text. It has no order, so it is not sortable or indexable. Set whole with `record.update`. The user chose it over converting `richText`'s ProseMirror JSON to and from Markdown (forge 07l question 2).
- **The `record` document kind** (`data.ContributeCollab`, `records/data/Collab.go`): a collaboration room ([MarkdownEditor.md](MarkdownEditor.md#changed-in-slice-53)) over a record's markdown field, referenced by `{entity, id, field}` and keyed per tenant. Opening it checks `record.read` and the read rule; without `record.update` and the update rule, the room is read-only for that person. The seed is the field's value as the writer reads it. A save is `record.update {set: {field: text}}` as the writer, with a command id of its own; unchanged text commits nothing.
- **The browser**: `record.fieldEditor` (and `record.form`, which passes the record's id) edits a saved record's markdown field with `doc.markdown`, and an unsaved one as plain text. `record.fieldValue` renders it as Markdown. Forge's Data Designer offers the type.
- Tested by `TestARecordFieldIsEditedInARoom`.

## Changed in slice 56
Forge 7o: **`records.search` takes `filter`** (`data.SearchQuery.Filter`, the same `{field, op, value}` or `{and|or}` as `records.find`'s), which needs `entity` (400 `bad_filter` without it). It is applied to the hits after the read rule, and the index is asked for more of them (twenty times the limit, at most 1000) so a narrow filter still fills a page. The live query still runs again only when the search index changes, so a found record that stops matching the filter by a change to a field the index does not hold stays until then. Tested in `records/search` `TestSearchFollowsTheRecords`.

## Built in forge 30a

Ordered positions (forge's `documentation/plans/archive/030a-Ranks.md`): a card's place in a board column, a task's in a list, a checklist item's in a checklist.

- **Field type `rank`** (*Position*, `records/Rank.go`): a base62 fraction written with the digits `0-9A-Za-z` (in ASCII order, so ranks compare as text), never empty and never ending in `0`, at most `records.MaxRank` (256) characters; `Field.Scope` optionally names the field it orders within (a task's `status`), which `records.Check` requires to be another sortable field. Sortable and indexable everywhere: its sort token is its text, so KV indexes, scans and large tables agree (`TestRankOrderAgrees`). `records.RankBetween(after, before)` draws a rank at random from the middle half of the gap, written at a length where the gap holds at least 62² values, so two ranks computed between the same neighbours at once differ but about one time in two thousand (ties sort by record id); `records.RankAmong` forgives neighbours that moved since they were shown (swapped: still between them; equal: just after); `records.EvenRanks(n)` are n short ranks spread evenly. A `number` field converts to `rank` in its order.
- **`record.move {entity, field, after?, before?, set?, expect?}`** (action `record.update`, `records/data/Ranks.go`): `after` and `before` are the ids of the records it goes between (left out: the start or the end); the decision reads them (no expectation on them, so a neighbour moving meanwhile is no conflict) and sets the rank and the other values in `set` in one `updated` event, so a board drop changes `status` and position together. Two moves of one card end in the later commit's place; two cards dropped in one gap both stay there.
- **A rank is set only by moving**: `record.update` (and *Update record*) refuses a rank field with a fix naming `record.move`; `record.create` and import take a typed rank (the *Rank between* node's).
- **Rebalancing**: the follower `records.ranks` watches `updated` events and, for a rank longer than `records.RankRebalanceAt` (64), sends the internal `record.rebalance {entity, field, scope}` (id `rebalance-<seq>-<field>`), which rewrites that scope's ranks with `EvenRanks` in their order as one atomic batch (scopes over `data.MaxRebalance`, 900, are left as they are; their ranks still order them).
- **Node *Rank between*** (`records.rankBetween`, pure): two ranks in, one out, for graphs that make records in place (a new card at the top of its column). With `count` it gives that many in order, `ranks` (at most 500; forge 73c-1). Since forge 099-129 the ranks stay short however many are asked for.
- In the browser `record.fieldEditor` shows a rank read-only, as it does a computed field; `EntityField.scope` in `services/Entities.ts`.

## Built in forge 40c: CSV import and `record.upsert`

Forge's part 40c (plan `../forge/documentation/plans/archive/040c-CSVImport.md`) added importing rows from a CSV file into any entity type:

- **`record.upsert {entity, match?, rows | values}`** (`records/data/Upsert.go`): at most 500 rows (`data.MaxUpsertRows`) as **one command**, so the batch commits whole or not at all and a retried command id commits nothing twice. Without `match` every row is created; with `match` (a field id holding one value, not computed) a row whose normalized match value a record already holds updates that record with only the fields the row gives (the oldest record when several hold it; records the read rule hides are not matched), and rows with one match value are merged, the later winning. Each row is decided by `data.Write` as `record.create` or `record.update`, over an overlay holding the rows before it (so autoNumber counters advance; `Holds` the counter), and a refusal names every failing row as `args.rows.<n>.<field>` so a caller drops those and sends the rest. `values` alone is one row (form submissions, 45b). Match values are compared exactly as stored: normalize them first.
- ***Parse CSV*** (`records.parseCsv`, `records/nodes/csv.go`, every kind that is not a command): a file the run's principal uploaded (a file field's value or its id) or pasted text, delimiter and header detected unless given, `sample` rows returned while `total` counts them all; outputs `columns [{name, type, examples}]`, `rows` keyed by column name and typed, `delimiter`, `header`, `encoding`, `name`, `ok`, `error`. It never fails the run. It reaches the parse service only through `ParseDeps.Parse` (wired from `features/wiring/parse.go` with `parseproxy.Use`), and the records section's new **`importMaxRows`** (50 000) caps a file.
- ***Prepare rows*** (`records.prepareRows`, `records/nodes/prepare.go`): rows by field id checked as `record.create` checks them, without writing: values normalized by `records.CheckValue`, unknown, hidden and computed fields refused, required fields needed only by rows that will be created (`match` counts the rows a record already holds, `matched`). With `resolve`, a relation cell may hold the related records' titles (comma-separated for a to-many field): found ones (ignoring case, the oldest record when several) become ids, and the rest are listed in `missing [{field, entity, titleField, titles}]` for the graph to create first. Outputs `rows`, `ok`, `okIndex`, `problems [{row, field, message}]`, `failed`, `missing`, `matched`.
- The reader is `features/text/delimited` (pure Go, `encoding/csv` with limits: 64 MB, 500 columns, 64 KB a field, the row cap; UTF-8, UTF-16 with a byte order mark, else Windows-1252; types number (integers below 2^53 as numbers), decimal (as strings), date (day-first detected from the values), dateTime (UTC), bool, email, url, text); see `Services.md` › *Built in forge 40c* for the service around it.

Forge's starter **CSV import** prefab (`csvImport`) is the wizard over them: upload, map, check, import in batches of 500, report. Not built: offering the failed rows as a CSV download (no download primitive exists yet; the report lists them in a table).

## Built in forge 35c-1
Forge's part 35c-1 ([forge 035c-1-RuntimeEntityTypes.md](../../forge/documentation/plans/archive/035c-1-RuntimeEntityTypes.md)): a running app defines entity types for its users, so a Docs database's properties are real fields with real indexes (iteration 35's question 2).
- **User-defined types**: `EntityType.UserDefined` and `Parent {entity, id}`, the record that holds the type (a Docs *Database*). Such a type is owned by the app (`app:<appId>`) but made after install and **part of no app version**: `manifests.partOf` skips it, so `app.describe`, `forge.check`'s lint and `app.export` never list it and an upgrade leaves it alone (question 1: exports carry such types only as seed data, when that is asked; not built yet). It sits at the tenant's records path (`records.Resource`); 35c-3 decides where a database's rows are reached from.
- **`entity.createUserDefined {name, description?, owner, parent, titleField?, fields?}`** (`records/entities`, logged, undone by `entity.delete`, `NoBranch`): sent without a target, it makes `ud_<tsid>`. `owner` must be an app and `parent` given.
- **Access**: the `record` resource type gains `define` (class write): who may change the entity types a record holds, checked on that record (`records.ParentResource`, `…/entity:<parent type>/record:<id>`). A manifest role names it as `entity:<type>.define` (`apps.EntityDefine`, not part of `entity:<type>.*`, never a command's action), which an install turns into `record.define` on the app's own type, so a Docs *Member* role with `entity:database.define` may change a database's properties. Every `entity.*` command on a user-defined type checks `record.define` on its parent besides its own action (`decision.mayDefine`); `entity.import` neither makes one nor turns one into an app's own type, and `entity.setInfo` cannot move one to another owner.
- **Nodes** (`records/nodes/definitions.go`), in `server.action` and `ui.handler` graphs: *Create entity type* (`records.createEntityType`: name, parent, fields; gives the new id), *Add field*, *Update field* (a merge, `null` clears), *Remove field* and *Publish entity type*. Each refuses a type that is not user-defined or belongs to another app than the running graph's (`Exec.Owner`), sends the `entity.*` command as the run's principal through `livenodes.Send` (the host's sender, else the bus, or the run's sandbox), and publishes at once unless its *Publish* config is off (reading the draft's rev after `Settle`), so records convert and every open view shows the change (`republished`). They give `ok`/`rejected` with `problems` and `message`, as *Send command* does.
- **Changed from the plan**: the nodes are not allowed in `command` graphs, since a definition commits on the `def` stream, never in a record command's batch, and a command graph may be decided more than once; the indexes for *sortable* or *groupable* properties and the switch to `projection: sql` past 2 000 rows are left to 35c-3's property editor, which sends `entity.addIndex` and `entity.setStorage` the same way.

Tests: `records/nodes` `TestDefineEntityTypesAtRuntime` (a server action makes a type held by a database record and adds an enum field, both published; a record of it keeps the new field; another app's graph and an app's own type are refused; an import cannot make a user-defined type; an anonymous principal cannot change it), `apps` `TestEntityDefine`, and a step in `apps/ops` `TestEveryOpUndoes`; `apps/tools` `TestMetadata` covers the nodes.

## Changed in forge 30c (read nodes check the type's grant)

*Get record*, *Query* and *Aggregate* now check `record.read` on the entity type's resource (`records.Resource`) for the run's principal before reading, as the `records.get`, `records.find` and `records.aggregate` queries do when subscribed, and fail with `access_denied` otherwise. Before, `data.Get`, `data.Find` and `data.Summarize` applied only the row rules, so a person with no role on an installed app's type, or whose role was revoked, still read its records through a graph (found building the Tasks app, forge 30c). Service principals, and app principals on their own types, are allowed as before; a role a sandbox or preview runs as (`authz.WithAs`) decides the check. *Search records* already checked through `data.SearchRecords`. Tested in `records/nodes`' `TestReadNodesInAHandler`. With `quiet`, *Query* (forge 26l-2b) and *Get record* (forge 97b-1) give nothing in place of failing, for a graph that serves people with different access.

## Built in forge 40d: *Move record*
Forge's part 40d (the CRM's `deal.moveStage`) added ***Move record*** (`records.move`, `records/nodes/nodes.go`, `command` graphs only), a write node beside *Create record* and *Update record*. Config `{entity, field}` names the rank field. The inputs are `id`, `after`, `before` (neighbours' ids; both empty puts the record at a fresh first rank, so a graph wanting the end of a column passes the last record as `after`), `set` (other values changed with the move) and `expect`. It decides through `data.Write` exactly as `record.move` does, so its event commits with the command's other writes, such as a logged activity, or not at all. The Tasks library app (forge 30c) adds the same node, byte for byte, so either branch may merge first. Test: `records/nodes` `TestMoveNodeMovesWithTheCommand`.


## Changed in forge 28m-2: *Get record* in a command reads through the decision

In a command graph of the `rec` area, *Get record* now reads with the decision's `Read` (`data.GetFor`), as the record write nodes do: it waits for this process's last commit to that record, and the commit expects the record as read, so a change in between decides the command again. Before, two quick commands by one person (two votes, two reactions) could both see no record and the second create was refused with *there is already a record*.

## Built in forge 26f-2: *File content*

*File content* (`records.fileContent`, `records/nodes`, over `data.FileContent`) reads a file a record's file field holds, base64 encoded, as the run's principal, for a connector operation that takes a file's content (chat.messaging's `file.upload`): the principal must read the record (row rule included) and the field must hold the file. It reads at most `maxKB` (700 by default and at most, so the content fits in one bus message); a larger, missing or unheld file gives empty `data` and a `problem`. It is `External` (stubbed in a sandbox) and runs in `server.action`, `connector.op` and `ui.handler` graphs. The store must also read (`data.FileOpener`, which `records/files`' `Store` is). Nexus's bridge uses it to send a message's files out.

## Changed after forge 40h: user fields expand
A `user` field (and `createdBy`) may be named in a query's `expand`, as a relation to `user` may: `_expanded.<field>` holds the person's `username`, `displayName` and `_title`, read from identity through `Deps.Users`. The CRM's *Open amount by owner* names its owners this way (`crm.pipelineTotals` expands `owner`). Test: `records/data` `TestExpandUserField`.

## Changed in forge 26l-2b

*Query* (`records.query`) takes `quiet`: a type that does not exist or that the run's principal may not read gives no records and `readable: false` (a new output, true otherwise) instead of failing the run. Use it for another app's types a graph reads only when they are installed (`requires.optionalApps`).

## Built in forge 45e-1: *Format CSV*
- ***Format CSV*** (`records.formatCsv`, `records/nodes/formatcsv.go`, pure, every kind): `rows` (records or any objects) and optional `columns` (`[{id, title}]`, an id a field or a dotted path such as `answers.<field id>`, or plain paths; every key but `_` ones, sorted, when left out) to `text`, CSV with a header line, and `count`. Lists are joined by `"; "`, yes/no is *Yes*/*No*, a file or related record is its name or title, other objects JSON. A cell starting with `=`, `+`, `-`, `@`, a tab or a carriage return gets a leading `'`, so a spreadsheet runs no formula from it. The text goes to *Download* (`ui.download`), so an export needs no file in the store. `FormatCSV(rows, columns, delimiter)` is the same in Go; `TestFormatCSV` covers quoting and the escaping.

## Changed in forge 46a: *Follow relation*
*Follow relation* (`records.follow`, `records/nodes/follow.go`) follows a relation field from a record to the records of the same type it names, and on, breadth first, as the run's principal reads them (a hidden record is not followed), reading at most 500: every id reached, nearest first, and given `to`, whether it was reached with the shortest `path` and the records on it (`pathRecords`, to name them). In a records command it reads through the decision, as *Get record* does; in a query graph each record it read is a read. Use it to refuse a cycle (`tasks.task.block`) or to walk a chain of parents, never a loop of *Get record* nodes. `recordsnodes.Follow` and `RelationIDs` are its pure parts (`follow_test.go`).

## Changed in forge 48a-1: time buckets in aggregates
- `records.aggregate` (and `data.Summarize`, the *Aggregate* node, the `records.aggregate` tool, `recordservice.Aggregate`) takes `bucket {unit, zone?}` beside `groupBy` when that field is a `date` or `dateTime`: `unit` is `day`, `week` (starting Monday), `month`, `quarter` or `year`, `zone` an IANA zone (UTC when left out) in which a `dateTime` is cut. A group's key is the period's first day as `YYYY-MM-DD`, so keys sort by time and a chart reads them as dates; records without a value fall in the `null` group. A bucket without `groupBy`, or on another field type, is refused. Bucketed aggregates always run over the records in Go (never in a large table's SQL), applying the read rule as every aggregate does. `data.PeriodStart(t, unit)` is the same cut in Go; `TestBucketsCutTimesIntoPeriods` covers zones, weeks and quarters.

## Changed in forge 55a

- **Records written only by named commands**: `access.commands` (`records.Access.Commands`) lists the only commands that may create, update or delete a type's records: an installed app's `<appId>.<name>` (its draft run's `draft.<appId>.<name>` too). A write decided for any other command, a plain `record.create` included, is refused with `written_by`; the app's own principal and services are not held to it. A decision knows its command from `live.Decision.Command`. The billing ledger's types use it (`Billing.md`).

## Changed in forge 68v-1: guards on files

`data.GuardFiles(id, FileGuard)` (from a feature's wiring) holds files to a feature's rules wherever they are set or opened: `SetFiles` is asked for each record command that sets files, with those it adds (its refusal is the problem `file_refused`), and `OpenFile` before `recordservice.OpenFile` serves one. Nexus messages are the example. `records/files/kind` tells a file's kind by its first bytes; use it wherever a stranger uploads.

## Changed in forge 60a: filters on computed fields

A filter names a computed field (an autoNumber, a createdAt, a formula or a rollup) as it does any other: `{field: "number", op: "eq", value: 42}`. Its value is checked as the type the field's values have (`records.ValueField`); before, every value was refused with *is computed and cannot be set*. Tested by `TestFindByAutoNumber`.

## Changed in forge 77b-2: a record as it was

- **`data.WalkBack(now, events, later)`** (`records/data/PutBack.go`) is a record as it was before a request's events on it, given how it is now and what happened to it since. It puts back only the fields those events set and only the list items they added or removed, and gives a `Since` where someone changed the same since.
- **`record.putBack {entity, expect, exists?, values?, made?}`** commits that: it deletes a record, sets its fields, or makes a deleted one again under its id, with its number (`autoNumber`), who first made it and when (`Change.Made`). It raises the ordinary `created`, `updated` and `deleted` events, so indexes, search, rollups and triggers follow as always, and computed fields are worked out again. It is internal: only `change.apply` sends it, for a preview `change.takeBack` made.
- **It is held to the person's rights** as `record.*` is, row rules and types only certain commands may write (`written_by`, which names those commands) included. Files and connections are not asked about again, since they were the record's own values.

## Changed in forge 73a-1: what a hidden record's changes tell, and filtered search

- ***On record changed* no longer tells what is hidden.** Its `record` was already read as the trigger's app; `values` and `old` came from the event itself, so an app allowed to read a type learned what changed on records the type's read rule hides from it. They are now empty when the record is hidden. A record that is gone is judged as it was when it was deleted. A type without a rule is as before. `TestATriggerIsNotToldWhatIsHidden`.
- ***Search records* takes a `filter`**, as *Query* does and as `records.search` already did, with an entity type set.

## Changed in forge 7r-1: Copy files

A record takes only files its writer uploaded, so a file on one record cannot be named on another by someone else. *Copy files* (`records.copyFiles`, `data.CopyFiles`; kinds action, trigger and UI handler) copies them: given the record `id` of `entity` and the `files` of its `field`, it reads each as the run's principal may (the record's read rule and the file being there now), stores a copy as that principal's upload for the entity type `to`, and gives `files` to write, with `problems` for those it could not copy. A copy is a file of its own: deleting the first record leaves it.

## Changed in forge 73b-2: the records like one

*Search records* takes `like`, a record's id, with an entity type set (`data.SearchQuery.Like`): the records of its type nearest to it in meaning, itself left out, those hidden from the caller too. It compares the vector the search index already keeps, so nothing is embedded and no model is asked; a record kept without one is matched by the words of its title. Someone who may not read the record is told it does not exist. When the index is missing or cannot answer, nothing is near, rather than an error, since this is a suggestion beside something else.

## Changed in forge 73c-1: many records in one node

***Write records*** (`records.writeMany`, command graphs, config `entity`) makes, changes and deletes up to 500 records of one type in the order given: `writes` is a list of `{id?, values}`, `{id, set}` or `{id, delete: true}`, and `ids` comes out in the same order. Each write is checked as `record.create`, `record.update` or `record.delete` is, the first one refused refuses the command, and all of them are part of the command's one commit (at most 1000 events). Use it in place of *For each* around *Create record* when there may be more than a few dozen, since a command graph runs at most 200 nodes. Several places in an order come from one *Rank between* with `count`. Since forge 74b-1 a change or a deletion may give `expect`, the `_seq` the record was read at: when it has changed since, the whole command is refused with `record_changed`, which is how two buyers of the last one are told apart.

## Built in forge 55l-2: *Zip files*, and numbers in CSV

- ***Zip files*** (`records.zipFiles`) packs texts and files that records hold into a zip kept for an entity type's file fields. The run's principal must read each record whose file it takes. Over the `records` section's `maxFileMB` it makes several, in the order given. A file that is gone is left out and named in `problems`; two at one path are told apart by a number.
- ***Format CSV*** leaves a plain negative number, such as `-12.50`, as it is, so a spreadsheet adds it up; any other cell starting with `-` is still made safe.

## Built in forge 55l-1: CSV as text, and rows already there

- ***Parse CSV*** with `asText` gives every cell as it is written, so a graph decides itself what is a date or a number.
- ***Write records*** with `existing: skip` passes over a record whose id is there already, and `made` says which were made.
- ***Write records*** takes `{id, place, expect?}` too (forge 099-129): as `{id, set}`, but it may also give the record its position, from *Rank between*. It puts hundreds of records in another column in one commit, where *Move record* puts one. Outside a command graph a rank is still set only by `record.move`.

## Changed in forge 74c-1: large files

- **A `file` field may take larger files than the rest**: `maxMB` on the field, at most 2048, in place of the `records` section's `maxFileMB`. An upload for a type is bounded by the largest any of its fields takes, and the record command checks the field's own.
- **A file over one piece goes up in pieces of 8 MB**, each its own request, so a connection that drops costs one piece, and neither the server, the browser nor nginx holds the whole. `POST /api/v1/records/files/pieces/<upload>/<index>` keeps one and `…/pieces/<upload>` makes the file, checking that it is as long as was said. In the browser `Records.upload` does this by itself and sends a piece again that failed.
- A piece is kept under its sender's id, so nobody adds to somebody else's upload, and pieces nobody joins are gone after a day.
- Go code reaches them as `data.UploadPiece` and `data.JoinPieces`.

## Changed in forge 74g-2: Copy files of any size

*Copy files* takes files as large as the field it copies to allows (its `maxMB`), and streams them, so a copy of 2 GB is never in memory. A larger one is left out with a problem, as before. `TestCopyLargeFiles`.

## Changed in forge 099-086: web addresses

A `text` field may have `format: "url"`, for the address of a web page; no other type takes a format, and changing the type drops it. The value is any text, checked no further. An older release ignores the format, so it is an attribute and not a type.

## Built in forge 83b-1: erased for good

A deleted record is hidden, but its events stay in the stream, so what it held could be read again. ***Erase deleted records*** (`records.eraseDeleted`, `data.EraseDeleted`) removes every event of a type's deleted records, and their keys in the projection. Delete the records first, then run it; it may run again, or in several processes at once, and a record made again under the same id since is left alone.

- Only the installed app that defines the type may, and only for one that nothing else keeps a copy of: not one kept in a table (`storage: sql`), nor one with searchable fields.
- A copy of the server's data made before still holds what was erased, until that copy is itself deleted: say so where a person asks for something to be gone.
- What such a type's commands say must not hold what is to be erased either: give a job ids only, and keep its graphs `private`.

**With *Files*** (`files: true`, `data.EraseWithFiles`; forge 65d-1) every file a deleted record ever held is deleted from the store too, whoever uploaded it: the record's own events say which, so nothing else keeps a list. They otherwise stay. A record made again under the same id keeps its files. A file another record took from the same upload goes as well.

Only the app itself runs it, and a job a command queues runs as whoever sent the command. So the command makes a record that holds ids only, and the app's trigger on it erases and takes it out, as `staff-onPrivateWork` does.

## Built in forge 83b-4: a file that was only read

***Drop upload*** (`records.dropUpload`, `data.DropUpload`) deletes for good a file the run's person uploaded and set on no record, such as one that was only read. Somebody else's is refused, and one already gone is no error.

## Changed in forge 099-094: rules see what changes

A row rule sees **`record._changed`**: the ids of the fields a command changes. So a role can be given some fields of a record and not the rest: `all(record._changed ?? [], # in ['status', 'rank'])`.

- `_changed` holds only fields whose value is another after the command, and no computed ones. A field sent as it was is not in it.
- The rule must hold for the change on the record **as it was and as it will be**, so a value that would give someone more rights (moving a task to a project they are a member of) cannot bring along what they may not change now.
- It is **empty** when a record is read or deleted, and when it is only asked whether anything of the record may be changed (a page's *May on record* without a field). Write a rule so that an empty list passes: with `all(record._changed ?? [], …)` it does.
- When the record as a whole may be changed but not these fields, the command is refused with code `row_rule` at `args.set`: *you may not change the Title of this Task*.
- ***May on record*** (`records.can`) takes an optional **Field**, for a page to ask before it offers one.
- The room of a record's `markdown` or `richText` field asks for that field, so someone who may not change it reads it there.
- **It is under `record`, not beside it** (forge 099-097), and so is any name rules get later (or under `principal`): an older release refuses a whole app whose rule has a top-level name it does not know, and a server could not go back to it. There `record._changed` is nothing, so write `?? []`: the rule then lets through what the older release always did. Without it the rule fails, and hides the record from those it is for.

A rule in a role limits that role only: roles add up, so someone who holds another role that may change the field still may.

## Changed in forge 83c-1: Get records

***Get records*** (`records.getMany`, config `entity`, pin `ids`, at most 1000) reads several records by id and leaves out those that are not there or that a rule hides. In a command that writes records each is read as *Get record* reads it: it waits for what was just committed, and the command is decided again when one of them changes, or is made, before it commits. So a command that takes what its sender saw compares it with these, not with a *Query*, which reads an index that may be a moment behind. `budget.month.set` does so since.

## Changed in forge 97g-1: names for the fields a view shows

A query of records takes `titles`, the fields a view shows (`"*"` for all of them). Those that point to a record or a person are expanded as if `expand` named them, so their titles are under `_expanded.<field>`; other fields are ignored, and so is a relation to an entity type that is not published here, whose ids are shown as they are. It is for a view over any entity type, which knows what it shows but not which of it is a link: `expand` refuses a field that is none.

## Built in forge 88k-9: forgetting records

`data.Forget(ctx, deps, tenant, entity, ids)` deletes records for good when the person they belonged to deleted their account: the internal command `record.forget` deletes each whatever the type's rules say, then every follower has read that before the events are erased (`Projections.Passed`, `EraseTargets`). Records deleted earlier, whose events are still there, go the same way (`data.EveryRecord` gives both).

- **No app's trigger starts on it**, so that nothing outside is taken away with it, such as the events of the person's own calendar at another service.
- It is for the server alone, and may run again in any process.
- Which types it reaches is said by `records/personal` ([MultiTenant.md › Deleting an account](MultiTenant.md#deleting-an-account)).

## Changed in forge 099-123: rows as people's own lists have them

- ***Prepare rows***: a relation's cell is looked up as an id only when it could be one (`live.ValidToken`). A title with a space or an `&`, such as *Marsh & Sons*, made the whole run fail before. A title no record has is left out of the row and listed in `missing`; it no longer makes the row a problem, so a row is kept when its company cannot be found. Titles are compared without spaces around them.
- ***Parse CSV*** says what to do with an Excel workbook: *this is a workbook, not a CSV file: open it, save or download the sheet as CSV (.csv), and upload that*. Before, it was read as text. **Since forge 30p** an Excel workbook (`.xlsx`) is read instead: its first visible sheet, by `text/xlsx` `Book.Table`, in the limited child process; dates come as `YYYY-MM-DD`. A workbook of the old kind (`.xls`) is still refused.

## Changed in forge 099-126: not, and values from other records

A query's `filter` takes two more things, everywhere a filter is taken (finds, live queries, aggregates, large tables, search, the *Query* node, `records.query`):

- **`{not: filter}`**: whatever the filter does not match, records without a value included.
- **`among`** in place of `value` in an `in` condition: the values come from other records, read as the caller. `{field: "_id", op: "in", among: {entity: "crmGroupMember", field: "contact", filter: {field: "group", value: "<id>"}, about: {entity: "crmGroup", id: "<id>"}}}` is the contacts of a group.
  - `field` is whose values they are, `_id` when left out; a list field gives each item.
  - **`about`** names the record the condition is about. When it is gone, or the caller may not read it, the query finds **nothing** and says why in `plan.problem`. Always give it: without it, *not in* a deleted group is everybody.
  - **`saved`** `{entity, id, field?}` narrows the records read by that record's own `where` and `filter` as they are now (a saved view), or, with `field`, by those of the record that relation of it names (the view a group follows). Gone, it is as `about`.
  - Conditions that name each other in a circle, or more than 4 deep, find nothing and say so too.
- **A condition on a field people added that was since removed, or on a removed choice of one** (forge 57c), finds **nothing** and says so in `plan.problem`, at any depth, in `among` and in a saved view: left out, a view would list everything. Put back, it is answered again. A field the type never had is refused.
- **`plan.problem`** is empty when the query was answered. A page shows it beside an empty list, since *nobody* and *not looked for* are different answers.
- A live query with `among` is answered again when the values it takes change, debounced by `debounceMs`, and comes back by itself when a missing record does.
- An index serves the condition as any `in`; `not` is checked on each record read. The caller needs `record.read` on the types named, and row rules apply to them.
- A filter that is not one is refused with 400 `bad_filter`; over the live connection it was a 500.

Tests: `TestAmong` (both storages), and `TestIndexesAnswerAsAScanDoes` compares random filters with `not` against a type without indexes.

## Changed in forge 40j and 40k: rows and lists as files
- ***Prepare rows*** takes `within` (field id → values the related record must have, so a stage's name is looked up in one pipeline only) and `defaults` (field id → the value of a row that has none). `TestPrepareRowsWithin`.
- ***Format CSV***: a column takes `options` (`[{id, name}]`, a choice field's), and the cell is the choice's name.
- ***Query*** (`records.query`) gives `complete`, false when there were more records of the type than a query reads (`scanLimit`): such an answer has no next page and may still miss some.

## Built in forge 57a: fields people add

People add fields of their own to an application's records, such as *Region* on a contact, or *Budget* on the tasks of one project. The type says it takes them, as the application ships it:

| `own` on the entity type | Says |
|---|---|
| `{max: 100}` | People may add fields to its records, at most 100 shown at once |
| `{by: "project", max: 60}` | Each is kept to records of that relation: a task's column belongs to the projects it was added to, at most 60 in each |

`crmContact`, `crmCompany` and `crmDeal` take them, and `taskItem` by project. A type without `own` takes none.

**A field people added is an ordinary field**, so lists, sorting, conditions, large tables, imports and live pages need nothing of their own for it. It has `own: {in: [<record ids>]}`, its id begins with `own_`, which no field an application ships may, and it is never required and has no default, since the application's own commands know nothing of it. Its type is one of `text` (with format `url` for a link), `longText`, `number`, `money`, `date`, `bool`, `enum`, `multiEnum` and `user`.

**They are kept apart from the type** (`records/entities/Own.go`): the aggregate `ownFields` on the `def` stream, by the type's id, folded by `records.ownFields` into `{fields}`.

- `entity.publish` joins them after the type's own fields. The draft never has them, and `entity.import` leaves out any a document brings. So updating an application keeps them and their values, and nobody has to say so.
- Each change to them publishes the type again as it was last published, with them: one more version, which records, tables, the index and open pages follow as any. Its `Publication.Own` is set, and the draft keeps its rev, whether it is changed, and whose it is. An update therefore does not take the application for one its tenant changed.
- Comparing, committing, publishing and exporting an application leaves them out (`EntityType.Shipped`).
- When we ship a field of the same name, both stay: their ids differ.

| Command, on the entity type | Does |
|---|---|
| `entity.own.addField {name, type, description?, options?, currency?, format?, in?}` | Adds one. An option without an id gets one from its name |
| `entity.own.updateField {field, …, in?}` | Changes what is given; another type converts the values |
| `entity.own.moveField {field, after?, in?}` | Puts it after another, or first |
| `entity.own.useField {field, in}` | Uses it in one more project: the same field, with the same choices |
| `entity.own.useFields {fields, in}` | Makes a project's own fields exactly those named, at once: a copy gets its source's, a deleted project gives all of them up. Undoing it gives back the ones before |
| `entity.own.removeField {field, in?}` | With `in`, takes it out of that project. Without, or from the last, removes it everywhere. Values are kept |
| `entity.own.restoreField {field, in?}` | Puts it back with its values |

Every one undoes, and is an op of no application. At most 300 are kept on a type, removed ones included, since a table has up to three columns for each.

**Who may**: `record.define`, which a role names as `entity:<type>.define`, on the type, or with `by` on the record named by `in`. The *Sales manager* has it, the *Tasks manager*, and a *Project admin* on their project. A field used in several projects is changed, or without `in` moved, removed or put back, only by somebody who may in each of them. Filling one in is changing the record.

**Who is told of them**: a column's name may say what a private project is about, so `entity.describe` and `entity.own` leave out a field used only in records the reader may not read (`Deps.Sees`, `data.Sees`), and name in `in` only those they may. It is asked when the type is read or changes, not when somebody joins a project. A new way to read a type's fields must do the same.

**Whose field it is** (forge 57e): `own.made` is the project a field was first made in. Renaming it, its help text and adding a choice need the right there alone. What can lose what was filled in (another type, format or currency, or taking a choice away) needs the right in every project that uses it. `made` is left out for a reader who may not see that project. `own.in` is kept sorted, so its order means nothing.

An application's own jobs may read definitions in their tenant (`records.read` has `Apps: true`), which a job that copies own fields needs.

The query **`entity.own {entity, in?}`** is for a page that manages them: `{takes, by, max, fields, removed, others (used in other projects), types (what can be added), mayChange, version}`.

A command whose right depends on its arguments, as these do, sets `live.Command.ResourceOf` in place of `Resource`.

Tests: `records/entities/own_test.go`, `TestFieldsPeopleAddInALargeTable`, `TestAProjectsOwnFields`, and Forge's `TestUpdateKeepsFieldsPeopleAdded`.

## Built in forge 63c-5a: Drop files

***Drop files*** (`records.dropFiles`, `data.DropKept`; actions and triggers) deletes for good files that a record of the running app's own entity type held and holds no more. Deleting a record leaves its files in the store, so an app that keeps something private runs it on *On record changed* (deleted), with the old record's id and files, as the CRM does with a call's recording. Only the app that defines the type may; a file a person uploaded, and one the record still holds, are refused; one already gone is no error. `TestDropKept`.
