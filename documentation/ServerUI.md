# Server-driven UI

Applications are rendered mostly on the server. A page is a render function. Given one viewer's **UI session** (its view state) and the data of the queries it holds, the function returns a **component tree**. The browser draws the tree with registered renderers in three families: MUI, flexlayout and React Flow. Component events go to the server's handlers, which change view state and send commands. The server answers with **patches**, and pushes patches whenever a query the page holds changes. Everything travels over the live connection ([Live.md](Live.md)). An application may also declare **editor kinds**, pages that open as their own top-level workbench tab.

It was designed in [forge 001-ServerUI.md](../../forge/documentation/plans/archive/001-ServerUI.md) and built as Forge's iteration 1. From [forge 002-Blueprints](../../forge/documentation/plans/archive/002-Blueprints.md) on, handlers become blueprints; from [004-Prefabs](../../forge/documentation/plans/archive/004-Prefabs.md) on, render functions become prefab templates.

## Built in slice 13

### Decisions
Answered before building ([forge 001-ServerUI.md › TODO](../../forge/documentation/plans/archive/001-ServerUI.md#todo)):
- **Binding tracking**, not whole-subtree diffing (question 1).
  - Bound props (`state.*`, `query:<name>[.<path>]`) are resolved on the server. When one's source changes, only a `props` patch for that node is sent, with no rendering.
  - A render function reads view state and query data through `ui.Render`, which records what each `r.Region(key, fn)` read. A change renders again only the regions that read it, outermost first, and diffs each against its old subtree by key. Reads outside any region belong to the root.
- **Sessions in NATS KV** (question 2).
  - A session's record (id, user, tenant, page, params, view state, revision) lives in `ui_sessions_<tenant>`. Records last 10 minutes and are stored again every 3 minutes while open.
  - The browser picks the session id and keeps it in its tab (since forge 099-071 with the window's own tag after it), so a reload, a reconnect or a server restart resumes the view state.
  - The rendered tree and the region index are a cache in memory, rebuilt by rendering.
- **A user's own flexlayout arrangement** is kept per user and page (question 3), in the `ui.layouts` section at the user scope. Each entry is `{id: "<page>/<layout key path>", model}`, and the section is shown as Workbench › Application layouts.
- **No plain route** for pages outside the workbench (question 4).

Decided while building:
- **A stale event.** An event's frame names the key path of the node it came from. When the server no longer has that node, the event runs nothing and the browser gets the whole tree (`ui.tree` with `stale`). Otherwise the event runs even if patches crossed it on the wire, so a click while another user's change arrives is not lost. The plan judged staleness by revision.
- **Validation in the tree.** Every node is validated as it is rendered. A node with an unknown type or invalid props is replaced by a `ui.error` node, which the browser shows as an inline error box. A bound prop counts as present, but its value is not type-checked.
- **Registration needs metadata.** `ui.RegisterComponent` refuses a component without a title, description, category, props schema or example, and `serve` fails to start if a primitive does.
- **Events sent while offline** are queued by the browser's session and sent once it has reopened, so a click while the connection was down applies once.
- **Restorable tabs.** The workbench had not kept its tabs across a reload. A `workbench.editor` contribution may now set `restorable`; app editor kinds always are.
  - Their tabs, with their objects, are saved in this browser's storage for each tenant and user, together with the selected tab, and reopen after a reload.
  - Other editors are not restored, because their objects are not plain data.

### The tree
`ui.Node {type, key, props, bind, on, children, slots}` (`features/ui/Node.go`), built in Go with `ui.N(type, key).P(…).B(prop, path).E(event, handler, payload…).C(children…)`.
- `bind` reads a prop from `state.<path>`, `query:<name>[.<path>]` or `local.<path>`.
- `on` maps an event to `{handler, payload}`. String payload values `local.<path>` and `event.<field>` are filled in by the browser.

Patches (`ui.Patch`, `Diff.go`) address nodes by key path: `replace {path, node}`, `insert {path, index, node}`, `remove {path}`, `move {path, key, index}` and `props {path, props}` (null removes a prop). They are produced by `ui.Diff`, which matches children by key, and applied in order by the browser's `applyPatch` (`src/ui/types.ts`), which copies only the nodes on the path.

Client actions (`ui.Action`) that are built: `toast`, `openEditor`, `rename`, `copy`, `download` and `confirm` (its answer is posted to `handler` as `{confirmed}`). `navigate` and `focus` are logged as not supported yet.

### Backend
- **`features/ui`**:
  - the points `ui.component` (`ui.Component`: title, description, category, tags, props schema, events, slots, children, examples), `ui.app`, `ui.page` and `ui.editorKind`;
  - `ui.Page`: `Queries(params)` (named `QueryRef`s), `Subject(params)` (what its tab reports to the workbench), `OnOpen`, `Render(*ui.Render)` and `Handlers`;
  - `ui.Handle`: `State`, `Set`, `Command(type, target, args)` (decided on the bus as the session's user), `Toast`, `OpenEditor(kind, id, name, helpText, params)` and `Do(action)`;
  - `ui.Session`, the session runtime;
  - `ui.KVSessions`, the session store;
  - `ui.Validate` and `ui.ErrorNode`;
  - `ui.ContributeAccess`, which declares `ui.read`.
- **`ui/components`** (`uicomponents.Contribute`) registers the primitives:
  - **MUI**: `mui.stack`, `grid`, `box`, `card`, `divider`, `text`, `heading`, `markdown`, `icon`, `avatar`, `chip`, `badge`, `textField`, `number`, `select`, `checkbox`, `switch`, `date`, `autocomplete`, `button`, `iconButton`, `menu`, `list`, `table`, `tabs`, `dialog`, `drawer`, `progress`, `alert`, `tooltip` and `empty`;
  - **`layout.flex`**;
  - **`graph.canvas`**;
  - **`ui.error`**.

  Each example validates (`components_test.go`).
- **`services/uiservice`** has `Components` and `EditorKinds` (REST), and the Go-only `Open`, `Event` and `Close`.
  - A session open on another connection moves to the new one, and that one is told (`session_moved`, forge 099-071).
  - A stored record of another user is refused (`session_taken`).
  - A record is resumed only for the same page and params.
- **`rest/uihandlers`**:
  - `GET /api/v1/ui/components` and `GET /api/v1/ui/editor-kinds`;
  - `ContributeLive`, the `ui` live extension (`ui.open`, `ui.event`, `ui.close`). Opening runs on its own goroutine, because it waits up to 3 seconds for the page's queries' first snapshots. A connection's sessions close with it, and their records stay.
- **`ui/tools`**: `ui.listComponents`, `ui.describeComponent` and `ui.previewTree` (a tree's problems with their key paths).
- **`ui/settings`**: `ui.layouts`.
- **`ui/livetest`**, the demo app, written in Go as the plan asks (it was an application of Axiom's, *Hello*, until [forge 099-090](Apps.md#changed-in-forge-099-090-the-hello-app-is-gone); now only the tests have it, with the ids `demo` in place of `hello`):
  - **Data**: the aggregates `demo.counter` (command `demo.increment`, event `incremented`) and `demo.graph` (`demo.connect`, `demo.disconnect`, `demo.moveNode`), each with its projector and query, on the `app_demo` stream;
  - **Pages**: `demo/main` (a shared counter, a greeting kept in view state from a text field bound to local state, and docked sub-tabs with the shared graph and a list of items) and `demo/item`;
  - **Editor kinds**: `app:demo:main` and `app:demo:item`;
  - **Access**: the resource type `hello` (`read`, `write`).

### Browser
- **`src/ui/`**:
  - `UiSession.ts`: one session's tree, revision, title, subject, error and status. It also holds `LocalState`, the page's local state. `emit(path, on, data)` sends an event, and the session reopens with the same id after a reconnect.
  - `UiRenderer.tsx`: renders a tree with the `ui.renderer` contributions (`src/ui/points.ts`; a renderer gets `props`, `emit`, `handles`, `setLocal`, `children`, `renderChild(key)` and `slot(name)`). A node re-renders only when its subtree or the local paths it binds change. Unknown types and renderer failures show `ErrorBox`.
  - `renderers/mui/`: the MUI family. An input bound to local state keeps typing in the browser, and its change events still go to the server when the tree maps them. Icons are a fixed map of Material icons (`iconMap.ts`); other names fall back to the icon font.
  - `renderers/flexlayout/FlexLayout.tsx`: `layout.flex`. The model is rebuilt only when the set of tabs changes, and the server's selected tabs are applied. Selecting, closing and moving tabs are events. A user's own arrangement is saved to `ui.layouts` (debounced) and used while its tabs match the server's.
  - `renderers/graph/GraphCanvas.tsx`: `graph.canvas` on `@xyflow/react`. Positions stay in the browser while dragging and are sent on drag end. Node bodies are the children keyed by node id. Selections go to the server and into presence (`{selected}`), and other users' selections are outlined in their colour.
  - `AppHost.tsx`: the editor of every app kind.
    - **The tab**: the page's title, `Offline` / `Reconnecting…`, and `PresenceAvatars` of the others in `app_<appId>_<kind>.<id>`.
    - **Its contents**: the tree, an inline alert for a handler's error, and toasts.
    - **Workbench**: it reports the page's subject, and performs the client actions.
    - **Sessions**: they are shared by id across remounts, and close (forgetting their record when the tab was closed) a moment after the last unmount.
  - `AppEditorObject.ts`: kind `app:<appId>:<kind>`, with id, name, help text, params and the session id.
  - `editorKinds.ts`: once there is a session, it loads `GET /ui/editor-kinds`. It then contributes a restorable `workbench.editor` per kind (`AppHost` on the kind's page) and an **Apps** command per app opening its main tab. `useInstalledApps()` and `openApp()` serve Forge's Applications editor. Since slice 34 it follows the live `ui.editorKinds` query, with installed manifest apps too ([Apps.md › Built in slice 34](Apps.md#built-in-slice-34)).
- **`src/services/Ui.ts`**: the REST client.
- **`vite.ts`**: the dev proxy routes `live` (with WebSocket) and `ui`.

### Verification of slice 13
See [Live.md › Verification of slice 13](Live.md#verification-of-slice-13). For the UI in particular:
- `ui` tests check that a bound prop patches alone without rendering, that only the region that read a change renders again, that a stale event gets the tree, and that `Diff` patches turn one tree into another.
- In headless Chromium, the demo app's MUI cards, docked sub-tabs and React Flow graph drew in Foundation's example app and in Axiom.
  - A greeting typed into local state appeared after *Greet*.
  - An item opened as its own top-level tab.
  - After a reload, both tabs came back with the selected one, and the demo tab resumed its view state (greeting and sub-tab) from NATS KV.

### Decisions to review after seeing it
- The look of the primitives in a workbench tab. The app's dark workbench and light MUI surfaces show cards as white panels on black, and secondary text is hard to read: the known dark-preference issue from slice 7.
- How responsive a round trip per click feels; local state covers typing.
- How other users' avatars and selection outlines look.
- Restorable tabs live in this browser's storage, not in the user's settings.

## Changed in slice 15
For blueprints ([Blueprints.md](Blueprints.md)):
- A handler a page has no Go handler for runs as the published `ui.handler` graph with that id (`ui.HandlerRunner`, `ui.Options.Graphs`, `uiimpl.WithGraphs`); `Handle.Value(path)` reads the payload and `Handle.Page()` the page.
- **Tree overlays**: `ui.insertNode` and `ui.removeNode` add nodes to a page's tree by command (action `ui.design`); every session holds its page's `ui.overlay` query.
- The demo app's handlers, its counter's command and query are graphs.

## Changed in slice 23
For the demo task list (forge 03i, [Records.md › Built in slice 23](Records.md#built-in-slice-23)):
- **Query params bound to view state.** `QueryRef.Bind` maps a param to `state.<path>` (`{"where": "state.where", "sort": "state.sort"}`). When a handler changes that state, the session subscribes again with the new params; the old data stays shown until the new snapshot replaces it, and results from the replaced subscription are dropped. A nil state value leaves the param as `Params` has it.
- **A new session's `OnOpen` runs before its queries open**, so bound queries open with its view state.
- **`Page.Setup`** runs every time a session opens, before its queries: for what the page needs to exist (the demo app seeds *Task* there). A failure fails the opening.
- **`Handle.Query(query, params)`** reads a query once, as the handle's principal.
- **`mui.table` columns** take a `type` (`text`, `number`, `bool`, `date`, `dateTime`, `enum`), `editable` (a `bool` cell's checkbox sends the new `edit` event, `{key, field, value}`), `options` (an `enum` column's labels) and `sortField` (what `sort` names when `field` is a path). `field` is a dotted path, so a column can show `_expanded.assignee.displayName`.
- **A row updated in place reaches the page.** `live.Apply` changed the held data in place, and the rendered props shared it, so the bound prop never looked changed; it now copies (see Records.md).
- **The demo app** has the task list: the page `demo/tasks`, the editor kind `app:demo:tasks` (icon `checklist`, added to the icon map) and an *Open task list* button on its main page.

## Built in slice 25
Forge's part 4a ([forge 004-Prefabs.md](../../forge/documentation/plans/archive/004-Prefabs.md)): what a **prefab** is, as a definition edited by several people at once. Nothing renders a prefab yet; part 4b (the template evaluator) does.

### The definition
`ui.Prefab` (`ui/Prefab.go`) is a reusable component:
```json
{ "id": "taskRow", "name": "Task row", "description": "One task with a checkbox", "owner": "app:demo",
  "props":  { "task": { "type": "record", "entity": "task", "required": true } },
  "state":  { "editing": { "type": "bool", "default": false } },
  "events": { "toggled": { "payload": { "id": "string", "done": "bool" } } },
  "slots":  { "actions": { "description": "Buttons at the row's end" } },
  "queries": { },
  "template": { "type": "mui.stack", "key": "root", "props": { "direction": "row" }, "children": [
      { "type": "mui.checkbox", "key": "checkbox", "bind": { "checked": "props.task.done" },
        "on": { "change": { "handler": "onToggle" } } },
      { "type": "mui.text", "key": "title", "bind": { "text": "props.task.title" } },
      { "type": "slot", "key": "actions", "props": { "name": "actions" } } ] },
  "graphs": { "onToggle": "taskRow-onToggle", "logic": "taskRow-logic" },
  "preview": { "props": { } }, "version": 0 }
```
- **Owner**: `app:<appId>`, or none for the tenant's library (forge 04 question 3). Any prefab of the tenant can use any other.
- **Types** of props, state and payload fields are `ui.PrefabTypes`: `string`, `number`, `integer`, `bool`, `date`, `dateTime`, `enum` (with `options`), `json`, `record` and `records` (with `entity`).
- **The template** is a tree of `ui.Node`s. A node's type is a primitive, `slot` (`props.name` names a declared slot) or `prefab.<id>`, an instance of another prefab (its props, events and slots are that prefab's interface; content goes in its slots, never as children). Nodes are found by **key paths** from the root, joined with `/` (`root/row/title`), so a path stays valid while other nodes move.
- **Graphs** map a name the template's handlers use (`on: {change: {handler: "onToggle"}}`) to a graph id. A graph an event names must be a `ui.handler` graph; the others are `ui.handler` or `prefab.logic` (lifecycle; runs come with part 4b).
- **Preview** holds sample props for the Prefab Editor; it is part of the draft, not of the interface.

`ui.CheckPrefab(prefab, env)` is every problem with a definition, each at a path within it (`template.root/title.props.variant`, `props.task.entity`, `graphs.onToggle`) with a fix a model can act on. `ui.PrefabEnv` gives what it is checked against: the catalog, other prefabs (their last published version, else their draft), the prefabs each one uses (draft and published, to find a prefab that contains itself), entity types, queries (registered, or a `data.query` graph) and graph kinds. It checks names; keys (valid, unique among a node's children and slot content); every node's type; props against the component's schema, prop by prop (a bound prop counts as present, as in `ui.Validate`); required props; events a component emits; children and slots it takes; instances against the other prefab's interface; `bind` paths reading only `props.*`, `state.*`, `slots.*`, `query:<name>` of declared ones, or `local.*`; `on` handlers naming a key in `graphs`; graph kinds; declared types, entity types and query names; defaults and preview values fitting their types. `ui.PrefabsUsed(template)` lists the prefabs a template uses.

### Backend
- **Drafts** (`ui/prefabs`, following entity types): an aggregate on the `def` stream, target type `prefab`. The `ui.prefab` projection is the draft (`prefabs.Draft {prefab, rev, published, publishedRev, updatedBy, updatedAt}`) and `ui.prefabPublished` the last published version. **Every command applies its events to a copy of the draft and runs `ui.CheckPrefab`**, rejecting with problems at `prefab.<path>`, so no draft is ever invalid.
- **Commands** (`prefabs.write`; `prefab.publish` needs `prefabs.publish`):
  - `prefab.create {name, description?, owner?}`: its id is the target, or made from the name when none is sent (*Task row* is `taskRow`, then `taskRow_2`), through the new `live.Command.NewTargetFor`.
  - `prefab.setInfo {name?, description?, owner?}`; `prefab.setInterface {props?, events?, slots?, state?, queries?}`, each section given replacing that section.
  - `prefab.insertNode {parentPath?, slot?, index?, node}` (no `parentPath`: the root of an empty tree; no `index`: the end; a node without a key gets one from its type, `checkbox`, `checkbox_2`, new in the whole template), `prefab.updateNode {path, props?, bind?, on?, key?}` (a merge: each prop, binding and handler given is set, `null` clears it, one left out stays; forge 04a question 2), `prefab.moveNode {path, parentPath, slot?, index?}`, `prefab.removeNode {path}`, `prefab.wrapNodes {paths, wrapper}` (siblings, in their order, into a wrapper that takes the first one's place; wrapping the root alone makes a new root) and `prefab.unwrapNode {path}`.
  - `prefab.attachGraph {name, graph}` and `prefab.detachGraph {name}`; `prefab.setPreview {props}`.
  - `prefab.publish {rev, allowBreaking?}`.
- **Each command's tool reports** `{rev, published, problems, nodes}`, `nodes` being every node's path, so a model sees the key a new node got (`prefabs.Report`).
- **Queries** (`prefabs.read`): `prefab.describe {id, published?, version?}` (the draft, the last published version, or a version from the tenant database, which never changes) and `prefab.list {owner?, search?}` (summaries keyed `prefab.<id>`: id, name, description, owner, rev, published, changed; `owner: "tenant"` is the tenant library; `search` matches name and description). Who is editing a prefab is presence on its topic, read by the editor (part 4c).
- **Publishing**: `prefab.publish` refuses a draft that moved since `rev`, as `bp.publish` and `entity.publish` do, and a draft with problems. **Breaking changes** (`prefabs.Breaking`): removing a prop, event or slot, or changing a prop's type or entity, since the last version. Publish reads every published prefab and lists those whose instances use the changed part (`{change, path, usedBy: [{prefab, path}]}`): it is refused with `prefab_breaking`, a problem per change naming them, unless `allowBreaking: true` (forge 04a question 4); the publication records the breaks it went through with.
- **Versions** (forge 04a question 3): the follower `fol_ui.prefabVersions` (`prefabs.Follow`, started by `prefab.publish` before its event commits and by reads of versions) copies each version into the tenant database, `ui_prefab_versions` (`ui.PrefabVersion`: tenant, prefab id, version, name, owner, the definition as JSON, who published it and when, the event's stream and sequence) and `ui_prefabs` (`ui.PrefabRow`, each prefab's last version), in one transaction. `ui.Models()` are migrated by `serve`.
- **REST** (`prefabservice`, `/ui/prefabs`): `GET /ui/prefabs` (each prefab's last published version), `POST /ui/prefabs/get {id, version?}` (404 `prefab_not_found`) and `POST /ui/prefabs/versions {id}`.
- **Access** (forge 04a question 1): the resource type `prefabs` (`ui.ContributePrefabAccess`) with `read`, `write` and `publish`, on `tenant:<id>/ui/prefab:<prefabId>` (`ui.PrefabResource`); app-owned prefabs follow their app's roles once apps exist.
- **Tools**: every `prefab.*` command is a tool (`livetools`); `uitools.ContributePrefabs` adds `prefab.describe`, `prefab.list` and `prefab.listTypes`.
- **Wiring**: `serve.go`, in Foundation and in Forge, contributes `prefabs` after `records` and before `livetools`, and registers the handler.

### Browser
`src/services/Prefabs.ts` is the REST client and declares the definition's types (`Prefab`, `PropDecl`, `PrefabView` for `useQuery<PrefabView>('prefab.describe', …)`, `PrefabSummary` for `prefab.list`). The Prefab Editor (Forge part 4c) is the first user.

### Decisions
Made while building:
1. **The definition and its check are in `ui`**, not `ui/prefabs`, so the template evaluator (4b, in `ui`) uses them without an import cycle.
2. **The target is the prefab.** The plan's `prefab.insertNode {prefab, …}` names it in the args; like every command, it is the target. `insertNode` and `moveNode` take `slot` for a slot's content, and a left-out `index` is the end.
3. **`live.Command.NewTargetFor`** makes a target's id from the arguments, so `prefab.create` makes the id from the name. `NewTarget` takes no arguments.
4. **Generated keys are new in the whole template**, not only among siblings, so the path a model reads back is unambiguous.
5. **Bindings are only what 4a can check**: `props.*`, `state.*`, `slots.*`, `query:<name>` and `local.*`. `app.*`, `user.*`, `=` expressions, `repeat`, `when` and the `sx` token rule are part 4b's and are refused or unchecked until then.
6. **Instances are checked against the other prefab's last published version**, else its draft, since instances render published versions; a prefab containing itself is found through drafts and published versions both.
7. **A breaking change is refused only when a published prefab uses the changed part** (sets or binds the prop, handles the event, fills the slot). One that breaks nothing publishes without `allowBreaking`.
8. **A command is refused when the draft it leaves has any problem**, whatever caused it. So an interface change is made in steps: add the new prop, rebind the nodes, then remove the old one.

### Verification of slice 25
- `go test ./features/ui/prefabs` (also with `-race`, and three runs in a row), against embedded NATS and SQLite:
  - *Task row* built by commands alone (its id made from its name, keys from types, a slot, graphs attached); a second subscription to `prefab.describe` receives each change as it lands; wrap, move, unwrap, a merged update clearing one prop, preview data and remove by key paths.
  - Two designers: one moves a node while the other updates another node's props, five rounds at once, and both changes land each time; two updates of different props of one node both land.
  - Rejections with problems and paths: an unknown component, an invalid prop value, an unknown prop, a duplicate key, a bind to an undeclared prop and to `user.*`, a handler with no graph, a lifecycle graph as a handler, a graph of another kind, a missing graph, detaching a graph a handler uses, an undeclared slot, an unknown entity type, removing a prop still bound, preview data for no prop, a bad owner, a prefab containing itself directly and through another, an instance missing a required prop, moving the root, a path with no node; none changes the draft.
  - A stale publish is refused; version 1 reaches `ui_prefab_versions` with its sequence, and `ui_prefabs`; `prefab.describe {version: 1}` reads it; removing a prop *Task list* sets is refused at publish with `prefab_breaking`, naming *Task list* at `template.root/row`, and goes through with `allowBreaking`; removing an unused slot publishes.
  - `prefab.list` by owner, the tenant library and search.
  - The tools a chat model gets (`prefab.create` without a target, `setInterface`, `attachGraph`, `insertNode` with its report of node paths, `prefab.describe`, `prefab.list`), run directly in Go.
- `go test` of `live/...`, `ui/...`, `records/entities`, `records/tools` and `cognition/drafts` still pass; Foundation's and Forge's `serve` vet, and the common frontend type-checks.
- Forge's server, run fresh: `GET /api/v1/ui/prefabs` answers `{"prefabs":[]}`, `POST /ui/prefabs/get` a 404 `prefab_not_found`, and the extensions and resource types list the prefab commands, queries, projectors, tools and the `prefabs` type.

### Decisions to review after seeing it
- Decision 7 (a breaking change that breaks no published prefab publishes without the flag); pages are checked once they exist (forge 005-Applications).
- Decision 8 (interface changes in steps), once the Prefab Editor's Interface tab (4c) shows how it feels.

## Built in slice 26
Forge's part 4b ([forge 004-Prefabs.md](../../forge/documentation/plans/archive/004-Prefabs.md)): prefabs render. The **template evaluator** expands a prefab instance's template, props and state into primitives on the server, inside a session's render, so the browser only ever receives primitives. Instances have their own state, raise events their user handles, and run their `prefab.logic` graphs. A page can be a prefab.

### Template constructs
A template's nodes are primitives, `slot`, `prefab.<id>` and two constructs, which are nodes like any other (`ui/Template.go`), so `prefab.*` commands edit them by key paths:
- **`repeat`**: `{"type": "repeat", "key": "rows", "props": {"each": "query:tasks", "as": "task", "key": "task._id"}, "children": [template]}`. Its one child is drawn once per row, keyed `<repeat key>_<row key>` (characters other than letters, digits, `-` and `_` become `_`), in place of the repeat among its parent's children. `each` is any binding of a list; a records query's page (`{records, next}`) repeats its records. The row's name is readable in the row's bindings and expressions. A repeat with no child yet repeats nothing.
- **`when`**: `{"type": "when", "key": "editing", "props": {"test": "state.editing"}, "slots": {"then": [node], "else": [node]}}`. The branch the test picks (truthy: not null, false, 0, "" or empty) is drawn in place; an empty branch draws nothing.
- **`slot`**: the content the instance's user passes in that slot, evaluated in the user's scope, inside a `mui.box` keyed by the slot node.
- **A prefab instance**: `prefab.<id>` follows the last published version, `prefab.<id>@<n>` pins version `n` (forge 04b question 2). `ui.InstanceOf(type)` splits it.
- **Bindings** (`bind`, `each`, `test`): `props.*`, `state.*`, `local.*`, `query:<name>`, `slots.<slot>` (whether the user passed content), `app.*` (`{id, page}` until app settings exist), `user.*` (`{id, tenant, kind}`, ids as text), a repeat's row name, or an **expression**: a value starting with `=` is an `expr-lang/expr` expression over `props`, `state`, `queries` (`queries.<name>`), `app`, `user`, `slots` and the rows (question 5). It cannot read `local`, which only the browser has. An `on` payload value starting with `=` is evaluated too.

`ui.CheckPrefab` checks all of these: the constructs' props and children, row names, binding roots, expressions compiled against the names they may read (and the `props.`/`state.`/`queries.` members they read), pinned versions against that version (`PrefabEnv.Version`), and the **sx rule** below.

### How it renders
- **`ui.PrefabPage(prefab, props)`** (question 1) is a `ui.Page` whose render evaluates a published prefab as the instance at the root (key `root`); the page's params, an object, add to its props. Set its `Descriptor`, `App` and `Title`. It has no tree overlay.
- **Instances are regions.** Each instance renders inside `r.Region(<its key>, …)`, so a change to its state or queries renders only it again. Its props are read in its user's scope, so a change there renders the user, and the instance with it.
- **Bindings stay bindings where they can.** In the evaluated tree, an instance's `state.x` becomes `state.instances.<key path>.x`, `query:q` becomes `query:<key path>#q` and `local.x` becomes `local.instances.<key path>.x`, so a state or query change still patches a bound prop alone, without rendering. Props, rows, `app`, `user`, `slots` and expressions are read at render, and tracked by what they read.
- **Key paths.** An instance is known by its key path from the root, joined with `/` (`root/rows_7310…`). Its view state lives at `instances.<key path>` of the session's (`state.*` in the instance), and so does its local state in the browser (question 6). A prefab whose template's root is another prefab names the inner one `<key path>/<its key>`.
- **Definitions are queries.** A session holds `prefab.describe {id, published: true}` (or `{id, version}` for a pinned one) as `__prefab:<id>` (`__prefab:<id>@<n>`) for each prefab it renders, so a publish renders its instances again at once, while a pinned instance stays. Opening a page waits, up to 3 seconds in all, for the definitions and instance queries rendering holds, and renders again; an instance whose definition has not arrived draws an empty `mui.box` until it does.
- **Problems are `ui.error` nodes in place**: an unknown or unpublished prefab, a missing required prop, a prop of the wrong type or one the prefab does not declare, a binding to nothing, an expression that fails, and an instance beyond the session's cap.
- **Queries per instance.** Each mounted instance holds its declared queries (`QueryDecl`: params bound to props are read at render; params bound to state follow it as `QueryRef.Bind` does), subscribed again when their params change. A session holds at most `ui.MaxSubscriptions` (200) queries (question 4); an instance beyond the cap shows a problem with the fix "pass records down as props". `Session.Queries()` lists the names held.
- **Handlers.** An instance's template's events send `prefab:<key path>#<graph name>` (`ui.InstanceHandler`). `Session.Event` runs that graph of the instance's prefab with a handle scoped to the instance: `State`/`Set` are its own state, `Prop` its props, `Held` its queries' data.

### Events and lifecycle
- **Raising events** (question 3). `Handle.Raise(event, payload)` raises one of the prefab's declared events: the handler its user's `on` maps it to runs at once, in the user's scope, with the user's mapped payload under the raised one, and its client actions join the event's. An event nobody handles, or one raised by the page's root, does nothing. Raises nest at most 16 deep.
- **Lifecycle** (question 7). `prefab.logic` graphs run through `ui.LogicRunner` (`uinodes.Runner.RunLogic`): *On mount* after the instance is first drawn, *On props changed* when its props differ after its user rendered again, *On query changed* when one of its declared queries changes (also once the state it is bound to made it another query: until forge 97b-1 it never ran again after that), and *On unmount* when it is no longer drawn. Each gets `props`. Runs are queued while rendering and run, in order, after the tree or the patches are sent; what they change is sent in turn (8 rounds at most). One session's runs are one at a time, as all its work is.
- **Unmounting** ends the instance's queries and subscriptions and removes its state; its unmount run reads the state it had, cannot change it and shows nothing (its client actions are dropped).
- **Subscriptions.** `Handle.Subscribe(path, query, params)` keeps a query's data at a path of the instance's state while it is mounted, so bindings read it as `state.<path>`; subscribing the same path again with other params replaces it.

### Nodes (`ui/nodes`)
- *Raise event* (`ui.raiseEvent`; `ui.handler` and `prefab.logic`): config `event` and `inputs` (payload fields, each a pin), plus a `payload` pin. It is not the command graphs' *Emit event*.
- *Subscribe to records* (`ui.subscribe`; `prefab.logic`): config `path` and `query` (`records.find` when empty), pin `params`.
- *Get prop* (`ui.getProp`) and *Get query data* (`ui.getQuery`).
- *On mount*, *On props changed*, *On query changed* and *On unmount* now run.
- These need a `uinodes.PrefabHost` (`Host` with `Prop`, `Held`, `Raise`, `Subscribe`), which `*ui.Handle` and the test host are; other hosts are unchanged. A `prefab.logic` graph's *Test* runs on the test host, which reports `raised` and `subscriptions` too.

### Styling
`sx` takes only theme tokens (`ui.CheckSx`, `ui.SxTokens`): spacing (`m`, `mt`, `mr`, `mb`, `ml`, `mx`, `my`, `p`…, `gap`, `rowGap`, `columnGap`) as theme units from 0 to 16 in halves, or `auto` for margins; `color`, `bgcolor` and `borderColor` as palette roles (`primary.main`, `text.secondary`, `background.paper`, `action.hover`, `divider`, …); `typography` as a variant. `ui.CheckPrefab` and `ui.Validate` refuse anything else, with the tokens as the fix. Go render functions are not checked, since they predate the rule.

### Preview, tools and REST
- **`ui.Preview(args, options, prefab, props, draft)`** evaluates a prefab once in a throwaway session (its draft, or its last published version; with no props, its preview data): its queries are read once and no logic runs. It returns the tree and its problems at their key paths (`ui.TreeProblems`).
- **Tools**: `prefab.preview {prefab, props?, draft?}`. `ui.listComponents` lists the published prefabs as `prefab.<id>` (category *Prefabs*), and `ui.describeComponent` and `ui.previewTree` read them as components (`ui.PrefabComponent`: its props as the props schema, its events and slots, no children). `uitools.Contribute` takes the subscriptions for this.
- **REST**: `POST /ui/prefabs/preview {prefab, props?, draft?}` → `{tree, problems}` (`prefabservice.Preview`, needing `prefabs.read`; `prefabimpl.WithRegistry` and `WithSubscriptions`), and `Prefabs.preview` in `Prefabs.ts`.

### Decisions
Answered before building ([forge 004b-TemplateEvaluator.md › TODO](../../forge/documentation/plans/archive/004b-TemplateEvaluator.md#todo)), each with its proposal: 1, `ui.PrefabPage`; 2, `prefab.<id>` follows the last published version and `prefab.<id>@<n>` pins; 3, *Raise event* (`ui.raiseEvent`); 4, queries per instance, capped at 200 per session; 5, `=` expressions; 6, `local.*` scoped per instance; 7, what a `prefab.logic` run can do.

Made while building:
1. **`repeat` and `when` are nodes** with their settings as props and their content as a child and slots, not the plan's `{repeat, template}` and `{when, then, else}` fields, so every `prefab.*` command, key path and check works on them unchanged. An empty repeat is allowed, since no command may leave a problem and a repeat is inserted before its row's template.
2. **Rows and branches take their place** among their parent's children (a row keyed `<repeat>_<row key>`), so a list's items are its children; slot content is wrapped in a `mui.box` keyed by the slot node.
3. **`state.*`, `query:` and `local.*` stay bindings**, rewritten to the instance's scope, so the props-only patch of slice 13 holds inside prefabs; everything else is read at render.
4. **An instance is known by its key path**, which is where its state lives; a row's key comes from its record id, so a row keeps its state while the list reorders.
5. **Definitions are held as queries** by every session that renders them; an unknown or unpublished prefab is a problem in place, not an error frame.
6. **Unmounting removes the instance's state**, as React does, and its unmount run reads a copy.
7. **Expressions read queries as `queries.<name>`** and cannot read `local`; `app` is `{id, page}` until applications have settings.
8. ***Get prop* and *Get query data*** were added, since handlers see their instance's props and queries; *Raise event* takes its payload as declared input pins.
9. **`uinodes.PrefabHost`** is a separate interface, so hosts that only run handlers need nothing new.
10. **The sx rule exempts Go render functions** (the demo app's pages use `height`, `flex` and `minHeight`); the token set is strict (no sizes, flex or borders) until forge 04 question 4 is answered.
11. **`prefab.preview` is a throwaway session**, so it renders exactly as a page does.

### Verification of slice 26
- `go test ./features/ui/prefabs` (`render_test.go`; also with `-race`, three runs in a row), against embedded NATS and SQLite, with graphs published by `bp.import`/`bp.publish` and prefabs by `prefab.*` commands, and a session opened with `ui.Open` on `ui.PrefabPage("taskList", …)`:
  - the page renders only primitives: *Task list*'s heading from its page props, a pinned *Badge*, and a row per task from a `records.find` repeat, in order and keyed by record id, each a *Task row* with a nested *Badge* labelled by an expression, a `when` showing nothing, and the list's slot content reading the list's props; the checkbox's handler names the instance's graph;
  - another user renaming a task patches only that row's instance, and a state change (*Edit*) only its own;
  - a row's toggle raises `toggled` with the task's id, the list's handler gets the payload and sends `record.update`, and the row shows it done;
  - republishing *Badge* draws every row's badge again, while the pinned one stays;
  - *On mount* runs for each row and *Subscribe to records* fills its state (its count shows 2); a record change runs the list's *On query changed* and the row's *On props changed*; deleting the task runs its *On unmount* with its last props, and its subscription and queries are no longer held;
  - an `sx` with a raw colour and a width is refused with the tokens as the fix, and `ui.Validate` refuses one; `ui.Preview` of a draft uses its preview data, and reports an instance of a prefab that is only drafted, and a required prop bound to nothing, at their key paths.
- The rest of `go test ./features/ui/...`, `live/...`, `records/...`, `cognition/...` and `tools/...` pass; 4a's test now expects `user.*` to be a binding. Foundation's and Forge's `serve` vet, and the common frontend type-checks.
- Forge's server, run fresh: `POST /api/v1/ui/prefabs/preview {prefab: "nope"}` answers a `ui.error` tree with the problem at `["root"]`, and the extension points list `prefab.preview`, `ui.raiseEvent` and `ui.subscribe`.

### Decisions to review after seeing it
In the Prefab Editor's canvas ([forge 4c](../../forge/documentation/plans/archive/004c-PrefabEditor.md)) and with the demo app's task page as *Task list* ([forge 4d](../../forge/documentation/plans/archive/004d-TaskListPrefabs.md)):
- rows in place and slot content in a box (decision 2), and how they lay out;
- an instance's state removed when it is no longer drawn (decision 6);
- the strict sx token set (decision 10, forge 04 question 4).

## Built in slice 27
Forge's part 4c ([forge 004c-PrefabEditor.md](../../forge/documentation/plans/archive/004c-PrefabEditor.md)) builds the Prefab Editor in Forge ([forge PrefabEditor.md](../../forge/documentation/PrefabEditor.md)). What it needs from Foundation is a page that draws a prefab's draft for design, a renderer that can select instead of click, and dry runs.

### The design page
- **`ui.DesignPage()`** (`ui/Design.go`, page `prefabs/design`, `ui.DesignPageID`, registered by `prefabs.Contribute`, needing `prefabs.read`) draws a prefab's **draft** with params `{prefab}`: the root instance reads the draft (`__prefab:<id>~draft`), nested prefabs their published versions, and its props are the draft's **preview data** (`prefab.setPreview`, shared by everyone editing it; forge 04c question 2). Every command on the draft or its preview draws it again, as any query change does.
- **`Node.Src`** (`src` on the wire): in a design session each evaluated node carries the key path of the template node it was drawn from (`root/row/title`), so the browser can select it. A repeat's rows carry their template child's path, a `when`'s branch its branch's, slot content its own, and a nested prefab's nodes nothing but its root, which carries the instance's path. Only design sessions set it; `Diff` replaces a node whose `src` changes.
- **Dry pages.** `Page.Dry` runs a page's handlers and logic as dry runs (forge 04c question 1): `Handle.Command` sends nothing and adds a `dryRun` client action (`name` the command, `id` its target, `params` its args) instead, and `uinodes.Runner` runs **drafts** of the graphs (`Handle.Dry()`, `engine.Draft`, which reads `drafts.Source.Draft` when the source is an `engine.DraftSource`, else the published graph). The design page is dry, so its *On mount* logic and, with *Interact*, its handlers run without committing anything. Queries are read as usual.

### Browser
- **`UiRenderer`'s `design` mode** (`'select' | 'interact'`): every node with a `src` is wrapped in `<div data-src style="display: contents">`, which takes no part in layout, so the host can find the node under the pointer (`closest('[data-src]')`) and outline it (a `Range` over the wrapper's contents gives its box). In `'select'` the nodes' events are not sent; in `'interact'` they are.
- `UiNode.src` and the `dryRun` action in `ui/types.ts`.

### Fixed while building
1. **A patch at the root had `"path": null`** (a nil slice), which the browser's `applyPatch` could not read; `Diff` now sends `[]`, and `applyPatch` reads a missing path as the root. No page had patched its root's own children before.
2. **A move or insert to index 0 sent no index** (`omitempty`), so the browser put the node last. `Patch.Index` is always sent.
3. **A prefab whose template's root is another prefab**, made while the page was open, stayed an empty box: the outer instance's region and the inner one's share a node, and the outer one replaced the inner one's entry, losing what it read (the inner prefab's definition). `Render.Region` and `Session.update` now give the outer region what the inner one reads.

### Decisions
Answered before building ([forge 004c-PrefabEditor.md › TODO](../../forge/documentation/plans/archive/004c-PrefabEditor.md#todo)), each with its proposal: 1, the Canvas is a dry preview session over the draft, a click selects and *Interact* runs handlers dry; 2, preview data is shared, in the draft; 3, no undo in this part.

Made while building:
1. **A registered page, not a new frame**: the Canvas is an ordinary UI session on `prefabs/design`, so it resumes, patches and shows problems as every page does.
2. **Template paths travel on nodes** (`src`) rather than as a side map, so a patch carries them with the nodes it replaces.
3. **The whole design page is dry**, not only with *Interact*: logic runs on mount in its draft, so the Canvas shows what an instance's logic does, and nothing it sends is committed.
4. **Dry runs read graph drafts** of every graph the page runs, nested prefabs' too.
5. **Wrappers use `display: contents`** so the renderers and their layout are untouched; the Canvas measures contents, not the wrapper.

### Verification of slice 27
- `go test ./features/ui/prefabs` (`render_test.go`): `TestTheDesignPageDrawsTheDraftDry` opens `ui.DesignPage()` over *Task list*'s draft: the nodes carry their template paths (the root, the heading, the pinned badge, a repeat's rows as `root/rows/row`, slot content as `root/rows/row/by`, a nested prefab's inner nodes none), the shared preview data are its props and a `prefab.setPreview` patches the heading, and a row's toggle raises `toggled`, whose handler's `record.update` comes back as a `dryRun` action while the record stays unchanged. `TestARootInstanceAddedLaterIsDrawn` inserts a published *Badge* as an empty prefab's root while its design page is open, and the chip is patched in.
- `go test ./features/ui`: root patches have the path `[]`, and a move or insert to the first place sends index 0.
- The rest of `go test ./features/ui/...` and `./features/cognition/...` pass; `go vet` passes; the common frontend type-checks.
- In Forge's Axiom in headless Chromium, against Forge's server: see [forge PrefabEditor.md › Verification](../../forge/documentation/PrefabEditor.md#verification).

### Decisions to review after seeing it
- Logic running dry on the Canvas, and *Interact*'s dry-run log (decisions 3 and 4).

## Built in slice 28
Forge's part 4d ([forge 004d-TaskListPrefabs.md](../../forge/documentation/plans/archive/004d-TaskListPrefabs.md)), the iteration's demo: the demo app's task page is the *Task list* prefab, which repeats *Task row*, and both are made only by `prefab.*` commands. Its Go render function is gone.

### The prefabs
- ***Task row*** (`taskRow`, owner `app:demo`): prop `task` (a record of *Task*); events `toggled {id, done}` and `renamed {id, title}`; slot `actions`. Its template is a row of a checkbox bound to `props.task.done` (`change` → `onToggle`), the title in a text field (`blur` and `submit` → `onRename`), a `when` drawing the due chip (`mui.chip`, colour `primary`, outlined) when the task has a due date, a `when` drawing the assignee's name from `_expanded.assignee`, and the `actions` slot. `onToggle` (`taskRow-onToggle`) raises `toggled` with the task's id and the opposite of its `done`; `onRename` (`taskRow-onRename`) raises `renamed` with the trimmed title when it is not empty and differs.
- ***Task list*** (`taskList`, owner `app:demo`): prop `heading` (`Tasks`); state `show`, `where`, `sort` and `sortShown`; queries `tasks` (`records.find` on *Task*, expanding `assignee`, `where` and `sort` bound to its state) and `open` (the `demo.openTasks` graph). Its template is the heading with the open count, the add form (*New task*, *Due*, *Assign to me*, *Add*, its values in local state), the tools (*Show*; *Sort by* Due, Title or Created and a direction button whose label, icon and payload are `=` expressions over `state.sortShown`; *Clear done*), and a `repeat` of *Task row* over `query:tasks`, with a `when` showing an empty state when there are none. Its handlers are the demo app's graphs: `onAdd` (`demo-onAddTask`), `onShow` (`demo-onFilterTasks`), `onSort` (`demo-onSortTasks`), `onClearDone` (`demo-onClearDone`), and, for its rows' events, `onToggled` (`demo-onTaskToggled`, sending `task.toggle`) and `onRenamed` (`demo-onTaskRenamed`, sending `record.update`).

### How the demo app gets them
- **Seeded by commands** (forge 04d question 1). The page `demo/tasks` is `ui.PrefabPage("taskList", nil)`; its `Setup` seeds *Task* and then the prefabs (`livetest/prefabs_test.go`): when a prefab has no published version, the demo app sends its `prefab.*` commands as the tenant's service principal (a draft left unpublished is published as it is), then publishes *Task row* and *Task list* in that order and waits until they can be read. The Prefab Editor edits them like any other prefab afterwards, and a published edit reaches every open list.
- **No overlay** (forge 04d question 2): a prefab page holds no `ui.overlay` query; tree overlays stay for the demo app's Go pages (main and item).
- **A new field is shown by prefab ops**: with the table gone, a field added to *Task* no longer becomes a column by itself; `prefab.insertNode` puts it in *Task row* (the test adds a `priority` chip).

### Changed while building
- **A prefab page takes only the params its prefab declares.** `ui.PrefabPage` added every page param to the root's props, and a tab's params always hold its `id` (`AppEditorObject`), so opening *Task list* as the `app:demo:tasks` tab drew "Task list has no prop id". The root now takes a param only as a prop it declares and was not given (`evaluator.params`); others are left out.
- **Prefabs can use built-in graphs.** A prefab's check found graphs only among drafts and published graphs, so it refused the demo app's built-in ones; `graphKind` (`ui/prefabs`) now also finds built-in graphs (`cognition.Graphs`), and so does the query check for `data.query` graphs such as `demo.openTasks`.
- **An input given a value by the server can be typed in.** A text field, number, date or select whose `value` came from the server rather than a binding (a prefab's prop is read at render, so *Task row*'s title arrives as a plain value) showed that value and ignored typing; it now holds the typed value, starting from the server's and following it when the server's changes (`useValue` in `renderers/mui/components.tsx`).
- **`ui.Open` holds its queries under the session's lock.** A query held first could deliver its snapshot, which reads the session's queries, while the next was being held: a data race the race detector found once the task page held more queries.
- **Seeding reads a just-made draft again.** Right after `entity.create` (or `prefab.create`) the draft's projection may not show it yet; the publish loop (`publishDraft`, shared by *Task* and the prefabs) now reads it again rather than failing the page's opening.
- The icons `arrow_upward` and `arrow_downward` are in the icon map.
- the demo app's graphs: `demo-onEditTask` (the table's cell edits) is gone; `taskRow-onToggle`, `taskRow-onRename`, `demo-onTaskToggled` and `demo-onTaskRenamed` are new; 23 in all.

### Decisions
Answered before building ([forge 004d-TaskListPrefabs.md › TODO](../../forge/documentation/plans/archive/004d-TaskListPrefabs.md#todo)): 1, the demo app's `Setup` sends the prefabs' commands as the service principal on first open; 2, overlays stay for Go pages only; 3, *Sort by* (Due, Title, Created) and a direction toggle; 4, everything the Go page had carries over, the title edited in its row, raising `renamed`.

Made while building:
1. **The prefabs' graphs are the demo app's built-in graphs**, like all of the demo app's (editable, a tenant's published version replacing them), rather than graphs the demo app makes with `bp.*` commands on first open. Question 1's "`prefab.*` and `bp.*` commands" is met by the prefabs alone; the graphs are edited by `bp.*` as before.
2. **Events are handled by `ui.handler` graphs** named in the row's `on`, as 4b built them; the plan's "its `prefab.logic` graph handles `toggled`" is that handler.
3. **The existing handlers are reused** (`demo-onAddTask`, `-onFilterTasks`, `-onSortTasks`, `-onClearDone`): in an instance they read and set the instance's own state, so they needed no change. The sort controls send `-onSortTasks`'s `{field, direction}`, the direction button's computed by expressions at render.
4. **The due chip's colour is a fixed palette role** (`primary`); the demo changes it by `prefab.updateNode` on `root/hasDue/due`.
5. **A page param the prefab does not declare is left out**, not a problem, since every tab sends `{id}`; a prefab that wants the id declares a prop `id`.

### Verification of slice 28
- `go test ./features/ui/livetest` (`TestTheTaskListPrefabsWithTwoUsers`, two users over the live connection, the page opened with a tab's `{id}` params): opening the list seeds *Task* and publishes *Task row* and *Task list* (owner `app:demo`), with no `ui.error` and no table, an empty state while there are no tasks; Ada adds a task with *Assign to me* and a due date and Bob's rows show it with her name and the `primary` due chip, and the count `1 open`; rows sort by due; an empty title toasts; Bob shows open tasks while Ada ticks one done; Bob sorts by title, then flips the direction (the button's label, icon and payload come from expressions), while Ada's order stays; Ada renames a task in its row and Bob sees it (an empty title changes nothing); both toggle one task at once and it ends open, two events on; *Clear done*; `prefab.updateNode` of the due chip's colour and a publish reach both open lists; a `priority` field added to *Task* and shown by `prefab.insertNode` of a `when` and chip into *Task row*, published, shows `medium` on a new task and nothing on an old one. Without the params fix it fails with "Task list has no prop id". `TestTheGraphsAreValid` resolves all 23 graphs. Three runs in a row pass, and with `-race` 100 runs had one failure, a timeout in the older counter test that fails the same way without these changes (see below).
- `go test ./features/ui/...`, `live/...`, `cognition/...`, `records/...` (but `records/search`, which needs the CGO build) and `tools/...` pass; `go vet` passes; Forge's Axiom builds and lints.
- **The race in `ui.Open`**: before the fix, `-race` runs of the two older the demo app tests failed 14 times in 100, 12 of them data races; the two timeouts (a counter patch not arriving within 5 s) remain, about one run in a hundred, and predate this slice.
- **In headless Chromium**, Forge's server and Axiom run fresh, two users: Ada opened *the demo app › Open task list* (2.4 s the first time, seeding *Task* and both prefabs), Bob opened it too; Ada's new task reached Bob in about 330 ms and the count followed; Bob's tick reached Ada in about 150 ms (`1 open`); Ada's rename in the row reached Bob; Bob's *Sort by Title* and *Descending* changed his order alone; then Ada opened *Forge › Prefabs › Task row*, selected the due chip on the Canvas, set its colour to *secondary* in the Inspector and published: Bob's open list showed the secondary chip by the time the click returned, and Ada's own *Tasks* tab too.

### Decisions to review after seeing it
- The prefabs' graphs as the demo app's built-ins rather than made by `bp.*` on first open (decision 1).
- A new *Task* field shown only once *Task row* is changed to show it, where the table showed it as a column at once.
- The rows' layout (a row of a checkbox, a text field, the chip and the assignee, rather than a table with headers), and *Sort by* with a direction button in place of sortable headers.

## Built in slice 29
Forge's part 4e, the starter library ([forge 004e-StarterLibrary.md](../../forge/documentation/plans/archive/004e-StarterLibrary.md)): Foundation gets what the starter prefabs need, and Forge keeps and seeds the prefabs themselves ([forge StarterLibrary.md](../../forge/documentation/StarterLibrary.md)).

### Importing a prefab
`prefab.import {prefab}` (`ui/prefabs`, event `imported`) replaces a prefab's whole draft with a definition as `prefab.describe` gives it, or makes it (its id from the definition's name when no target is sent). It is checked whole like every other command; an import identical to the draft commits nothing; the draft keeps its published versions until it is published again. Seeding a tenant with ready-made prefabs uses it.

### Bindings
- **`presence:<binding>`** reads who is in an object: the binding after the prefix (`props.object`, a row, an `=` expression) gives `"<type>.<id>"`, and the instance holds the `live.presence` query of that object under `<key path>#presence:<type>~<id>` (no `.` in a query's name). On a primitive it stays a `query:` binding, so a change patches that prop alone; on a prefab instance it is read at render. `ui.CheckPrefab` checks the inner binding (`ui.PresencePrefix`). Being *in* an object is the browser's: `presence.avatars`'s `join`.
- **A query param may be an `=` expression over the props** (`bind: {where: "={_id: props.id}"}`), read when the instance's props change; `ui.CheckPrefab` refuses one that reads anything but `props`.

### Primitives
- **`record.fieldEditor`** (`field`, `value`, `problem`, `label`, `entity`, `disabled`; event `change {value}`): the input for a field by its type, values in the record's format: text, long text and rich text (a plain-text editor making a ProseMirror document), number, decimal and money (with or without a fixed currency), bool, date, date and time (local, sent in UTC), duration, enum and multi-enum, tags, relation (a picker over the target type's records, named by its title field, live from `records.find`; a relation to `user` takes ids), user (an id), file (upload through `Records.upload`), and JSON for json, list, object and volume file; a computed field shows its value read-only. On its own, a text-like field sends `change` on blur or Enter, the rest at once. A relation field's own `where` in `field.relation` narrows which records it offers (forge 30p).
- **`record.fieldValue`** (`field`, `value`, `expanded`, `entity`, `record`): a value shown by its type (dates, money with its currency, an enum's option as a chip, related records by their titles, a file as a link, rich text as text, JSON as a block); a formula or rollup is shown as what it returns.
- **`record.form`**, the form-merge primitive (forge 04e question 2): a field editor per visible field with Save and Cancel. It keeps what this user typed per field until saved (`renderers/record/formMerge.ts`): a field they have not touched follows the `record` prop, so others' changes land in place; a touched field another change moves becomes a conflict showing the other value and who made it (*Use theirs* / *Keep mine*; Save waits until each is chosen); an edit the record comes to hold is dropped (the save landed). `save {set, seq}` carries only the fields this user changed; `problems` (field id → message) shows under each field. The name is that of the user whose change moved the field (question 3), from `users` (presence entries) matched to the record's `_updatedBy` at that change.
- **`presence.avatars`** (`users`, `join`, `max`, `self`): who is in an object, one avatar per user in their colour, this window left out unless `self`; with `join`, this window is present in that object while the node is shown.
- **`mui.breadcrumbs`** (`items: [{label, id}]`, event `navigate {id, index}`).
- `mui.textField` takes `debounce` (ms) for its `change`; `mui.table` columns take `recordField` (cells drawn as `record.fieldValue` draws them) and `type: "actions"` with `actions: [{id, label, icon}]`, each button sending `action {key, action}`. A column's `format` (`number`, `money`, `percent`, `duration`, as `mui.chart`'s) and `currency` show a number formatted (*$109,000*), as Forge's Dashboards table widget does for its measures (counts plain; forge 099-019).

### Elsewhere
- **Expanded records carry `_title`** (`records/data`, `data.MetaTitle`): the related type's title field, or a user's display name, so a view names a related record without knowing its type.
- **Administration › Tenants takes actions**: the browser point `tenants.action` (`editors/tenants/points.ts`: `{title, confirm: {title, text, label?}, run(tenant)}`) adds a button above the selected tenant's members, confirmed in a dialog, its result shown as an alert. Forge's *Seed prefabs* is one.
- **`foundation(backend, more)`**: an app with backend routes of its own names them (Forge: `forge`), and the dev server proxies them too.

### Decisions
Answered before building ([forge 04e › TODO](../../forge/documentation/plans/archive/004e-StarterLibrary.md#todo)): 1, the library is seeded into tenants by Forge (`cli seed` and the Tenants editor's *Seed prefabs*), not built into Foundation; 2, the plan's primitives plus a form-merge primitive (`record.form`); 3, the name of the user whose change moved the field.

Made while building:
1. **Seeding is by commands, whole definitions at a time**: `prefab.import` was added rather than replaying `prefab.insertNode` and friends, so re-seeding resets a changed prefab in one event.
2. **Presence bindings read; the browser joins.** The server cannot keep a connection present (that is the live connection's refresh loop), so `presence.avatars`'s `join` sets the window's presence, and `presence:` only reads.
3. **Who is named for a conflict is resolved in the browser from presence**, since records hold user ids only. A user who changed a field and left before the change arrived shows as *Someone*. User ids in records are JSON numbers, which lose digits past 2^53 in the browser; they are matched to presence's string ids as numbers, which round alike.
4. **Save sends no `expect`.** `record.update` records only the fields that change, and conflicts are settled in the form before Save, so a change to another field never refuses the save.
5. **Rich text is edited as plain text in the form** (a paragraph per line); formatting is kept only for fields the user does not touch.

### Verification of slice 29
- `go test ./features/ui/prefabs` (`TestImportReplacesTheDraft`): an import makes a prefab with its id from the name, an identical import commits nothing, a changed one replaces the draft, a `presence:` binding of an undeclared prop and a param expression reading state are refused at their paths. `go test ./features/ui/...` and `./features/records/...` (but `records/search`, which needs the CGO build) pass.
- Forge's `go test ./features/starter` seeds the library and renders the Record table, form and detail for every entity type with only `entity` and `id` (see [forge StarterLibrary.md](../../forge/documentation/StarterLibrary.md#verification)); `presence:` bindings and param expressions are exercised there, and in headless Chromium two users edit one record in `record.form`.

### Decisions to review after seeing it
- The conflict's look (an alert under the field with *Use theirs* / *Keep mine*) and Save waiting until each conflict is settled.
- Rich text as plain text in the form (decision 5); a relation to `user`, and a `user` field, edited as ids.

## Built in slice 30
Forge's part 4f, variants and the chat acceptance ([forge 004f-VariantsAndChat.md](../../forge/documentation/plans/archive/004f-VariantsAndChat.md)), finishing iteration 4 but for the acceptance's run with a real model. The Prefab Editor's side is in [forge PrefabEditor.md](../../forge/documentation/PrefabEditor.md#variants-built-with-slice-30).

### Variants
- **`ui.Prefab.Variants`** (`variants`, left out when there are none): `name → ui.VariantDecl {description?, props}`, named presets of the prefab's props, set whole by **`prefab.setVariants {variants}`** (event `variantsSet`). `ui.CheckPrefab` refuses a variant name that is not a valid name, a preset of an undeclared prop (`variants.<name>.props.<prop>`) and a value that does not fit its prop's type.
- **An instance picks one with its node's `variant`** (`ui.Node.Variant`, forge 04f question 2), beside `key`, `props` and `bind`: `{"type": "prefab.tag", "variant": "loud"}`. `prefab.insertNode` takes it on the node, and `prefab.updateNode {variant}` sets it (`null` or `""` clears it; the event carries `""`). `ui.CheckPrefab` refuses a variant the instanced prefab does not declare (at `template.<path>.variant`, the fix listing its variants) and one on any node that is not a prefab instance; a required prop the variant presets needs no value of its own.
- **Rendering**: an instance's props are its prop defaults, under its variant's presets, under its own props and bindings (`mount` in `Evaluate.go`; a bound prop that is `null` falls back to the variant's). An unknown variant at render time is a `ui.error` naming the prefab's. **`ui.PrefabPage(prefab, variant, props)`** takes a variant for the page's root (`""` for none; the demo app's and Forge's pages pass `""`), and so do **`ui.Preview`**, the `prefab.preview` tool and `POST /ui/prefabs/preview` (`variant`).
- **Removing a variant a published prefab's instance uses is a breaking change** (`prefabs.Breaking`: `removing variant <name>` at `variants.<name>`), refused with `prefab_breaking` unless `allowBreaking`, like a removed prop. Changing a variant's presets is not breaking.
- `ui.PrefabComponent` gives an example per variant (`{type, key, variant, props}`), so `ui.describeComponent` shows a model each one.

### For the chat
Found while running the acceptance with a real model (see *Verification*), and fixed:
- **A failed tool's content reaches the model** (`tools.Loop`): the result is the tool's content with `error` beside it, where it was `{error}` alone. A refused command's tool returns its `problems`, so the model now sees each problem's path and fix (`ui.CheckPrefab`'s fixes were written for it, and never reached it).
- **A command tool refuses arguments put beside `args`** (`live/tools`): `{target, parentPath, args: {node}}` used to run the command without `parentPath` (here inserting a second root); now it fails with "parentPath belong inside args: call prefab.insertNode with {target, args: {parentPath, ...}}".
- **"There is no node at …" lists the template's node paths** (up to 40) in its fix, or says the tree is empty. Models assume the root's key is `root`; a root inserted without a key is named from its type (`card`).
- **`prefab.publish`'s report waits for the published projection** as well as the draft, so a `prefab.preview` sent right after renders the new version instead of "there is no published prefab".

### Decisions
Answered before building ([forge 04f › TODO](../../forge/documentation/plans/archive/004f-VariantsAndChat.md#todo)): 1, the acceptance runs through Gemini from the Chat, plus a Go test of the same commands; 2, an instance names its variant in a node field, not a prop.

Made while building:
1. **`prefab.setVariants` replaces them all**, like a section of `prefab.setInterface`; it is its own command, since variants are not part of what an instance's props are checked against.
2. **Variants are left out of the JSON when there are none** (`omitempty`), so prefabs without them, the starter library's among them, are unchanged.
3. **A dropped variant instance starts without the preview values its variant presets** (the Palette, in Forge), so the variant's presets show rather than the preview data's.

### Verification of slice 30
- `go test ./features/ui/prefabs` (`TestVariants`): a variant presetting an undeclared prop, or a value of the wrong type, is refused at its path; instances pick variants, one presetting a required prop needs no label, an unknown variant and a variant on a primitive are refused; `updateNode` sets, clears (`null`) and sets again; rendered, the variant's props show under the instance's own (*mine* keeps its own colour over *loud*'s); a page and a preview take a variant, an unknown one is a problem; the component has an example per variant; removing a variant two published instances use is refused naming both, and publishes once it is back.
- `go test ./features/ui/prefabs` (`TestTheChatBuildsAContactCard`), the acceptance's commands through their tools as a model calls them: `prefab.list`, `prefab.listTypes`, a *Contact* entity type created and published, `prefab.create` (*Contact card* → `contactCard`), its interface (a required `contact` record prop, the `edit` event with `id`), a card with the name and email bound, a `ui.handler` graph built by `bp.create`/`bp.addNode`/`bp.connect` (*Get prop* `contact._id` into *Raise event* `edit`) and published, attached, an Edit button in the card's `actions` slot, preview data, `prefab.preview` of the draft with no problems and the name, email and Edit in its tree, published, and previewed published with no problems. Arguments put beside `args` are refused. Three runs in a row pass.
- `go test` of `./features/tools`, `./features/ui/...`, `./features/live/...` and `./features/conversation/...` pass; Forge's `./features/starter` passes; the common frontend type-checks and Axiom builds and lints.
- **In headless Chromium**, Forge's `serve` and Axiom: *Tag* (with *loud* and *done*) imported and published, and *Tags* holding a plain and a *loud* instance: on the Canvas the *loud* chip is primary beside the default one, the Inspector shows *Variant: loud* with its description, and the Components tab lists *done* and *loud* under *Tag*.
- **The chat acceptance with a real model is not finished.** Gemini answered from Forge's Chat only at ⚡ Fast (`gemini-3.5-flash-lite`); 💡 Standard was refused as overloaded on every try but one, which failed midway. Over several rounds the model listed the prefabs and components, made `contactCard` with `name` and `email` string props (not a contact record) and the `edit` event, inserted a card, a stack and the two texts, and, once the fixes reached it, made a `ui.handler` graph for the button. Every round ended early: at first after the `tools` section's 8 steps per round (raised to 40 for the run), then by Gemini's 429s, which were the free quota running out. It never published. Its mistakes, each refused with a fix: paths starting with `root/`, `h6` for `mui.text`, `children` for a button's label, a handler before its graph, and arguments beside `args`.

### Decisions to review after seeing it
- Variants as a node field, presets under the instance's props, and a dropped variant leaving out the preview values it presets.
- Whether `prefab.preview`'s problems are enough to fix layout without a screenshot (forge 04 question 2): not yet seen, since the model never reached a preview.

## Changed in slice 40
Forge's part 6d ([Apps.md](Apps.md#built-in-slice-40)): every primitive has tags (checked by `apps/tools`' `TestMetadata`). A prefab has `tags` (`ui.Prefab.Tags`), set by `prefab.create` and `prefab.setInfo`, kept on `prefab.list`'s summaries and searched by it, and added to the owner in its component's tags. Every `prefab.*` command's fields are described.

## Built in slice 53
Forge's part 7l ([forge 007l-ContentComponents.md](../../forge/documentation/plans/archive/007l-ContentComponents.md), [forge ContentComponents.md](../../forge/documentation/ContentComponents.md)): five primitives a mail client needs, none named for mail. Each is registered with its metadata in `ui/components` and drawn by a renderer in `frontend/common/src/ui/renderers/doc/`.

### Decisions
Asked before building (the user, 2026-11-21): the `markdown` field type and `doc.markdown` as its field editor (forge 07l questions 1 and 2, [Records.md](Records.md#changed-in-slice-53)), rows held by the server in a window about three screens tall (question 3), and two row implementations, server-rendered rows and JSON rows (question 4).

Decided while building:
- **Windowed collections live in the template evaluator** (`ui/Window.go`). `mui.virtualList` and `mui.virtualGrid` are evaluated like `repeat`, as regions of their own, inside a prefab only. From the template node's `entity`, `where`, `filter`, `sort`, `fields` and `expand` (values or bindings), `evaluator.windowed` holds `records.find` pages of `pageSize` records (50 by default, at most 500), named `<list key path>#page:<k>`. Page *k* is after the cursor page *k − 1*'s `next` gave. The window covers the rows shown, `{first, last}`, plus as many above and below. Cursors learned stay in the list's state, `instances.<kp>._window_<key>`, with the rows shown and the query they belong to (a new query starts over at the top). A page outside the window is dropped and held again by its cursor on return. A page past the cursors known is reached by a skip query (`#skip`: record ids only, up to 5 000 rows a step) whose `next` becomes that page's cursor. The total is a `records.aggregate` count (`#count`). Window queries are `heldQuery.quiet`, so their changes run no *On query changed* logic.
- **The window event.** The server sets the node's `on.window` to the handler `window:<state path>` with the payload `{first: event.first, last: event.last}`. `Session.Event` handles it itself (`windowEvent`): it keeps the rows shown and re-renders the list's region, so the diff sends only the rows that entered or left.
- **What reaches the browser**: `count`, `offset` (the index of the window's first row), `ids` (the window's record ids), `loading` and `pageSize`, with `where`, `filter`, `fields` and `expand` removed (`entity` and `sort` stay, for a grid's headers). A virtualList's children are its one template child evaluated per record under `as` (`row` by default), keyed `<key>_<record id>` as a repeat's rows are. A virtualGrid has no children: its `rows` are the records, and the browser draws the `columns` (as `mui.table`'s, through the exported `TableCellValue`).
- **The browser** (`Windowed.tsx`): `@tanstack/react-virtual` over `count` rows of a fixed `rowHeight`. The window's rows show in place and the others as placeholders. `window {first, last}` is sent at most every 100 ms, and only on first sight or when the rows shown come within half a screen of the window's edge. Selection is single or multiple, with Ctrl for one, Shift for a range of the window's rows, ↑ ↓ PgUp PgDn Home End, Space, Ctrl+A and Enter (`open`); `endReached` fires once per count. A row's position is an inline style, not `sx`: a transform in `sx` made Emotion insert a class per row per frame.
- **`mui.htmlView`** (`HtmlView.tsx`, `htmlSanitize.ts`): the HTML is parsed inert with `DOMParser` and sanitized. It drops scripts, frames, objects, forms (their content kept), inputs, `meta`, `base`, `link`, media, every `on*` attribute, URL attributes other than an image's `src` and a link's `href`, links other than http, mailto, tel and `#`, `@import`, `@font-face`, expressions, bindings and fixed positioning. A remote image waits in `data-src`, and a remote CSS `url()` becomes `none`, until `allowRemote`. It is written into an `iframe` `srcdoc` with `sandbox="allow-same-origin"` (no scripts, forms, popups or navigation: same-origin only so the page can size it, fold quotes and catch clicks) and a Content-Security-Policy meta allowing images from `data:` and `/api/v1/records/files/` only (and `http:`/`https:` once allowed), inline styles, `data:` fonts, and nothing else. Quotes (top-level `blockquote`, `.gmail_quote`, Outlook's `#divRplyFwdMsg`/`#appendonsend` and what follows) fold behind a *…* toggle. A link click opens a new window (`noopener,noreferrer`) and sends `link {href, text, mismatched}`, after a warning dialog when the text names another site than the target (`mismatched`). *Show images* sends `allowRemote`, or allows them itself when no handler maps the event. The frame grows to its content up to `maxHeight`. Given `width` (pixels, forge 62d-3), the frame is drawn at that width, centred and never wider than its box, so an email can be previewed as a phone shows it.
- **`doc.markdown`** (`DocMarkdown.tsx`): `Collab.openDoc({kind: 'record', ref: {entity, id, field}})`, then the room's `CollabSession` and Live Preview (CodeMirror 6, `y-codemirror.next`) with a toolbar (bold, italic, heading, list, quote, code, link), a status line (connecting, saving, saved, read-only, offline) and the other authors' colours. A dropped room is opened again. `change {value}` is sent a second after typing pauses. `MarkdownField` is the same editor for `record.fieldEditor`, lazily loaded.
- **`mui.chipsInput`** (`ChipsInput.tsx`): values as chips. Enter, Tab, `,` and `;` make one; a paste is split on commas, semicolons and line breaks, outside quotes and angle brackets (`splitList`); Backspace on empty removes the last. `suggestions` (strings or `{value, label, secondary}`, usually bound to a query) are narrowed by the typed text, which is also sent, debounced, as `text {text}` for a handler to keep in the state that query binds. A free value must match `pattern` (`free: false` allows suggestions only); a refused one sends `invalid {text}` and stays typed under *Not valid*. With `free: false` the suggestions show as soon as the field is clicked, before anything is typed, and are put away after a choice (forge 60g).
- **Paper surfaces**: these components set `background.paper` and `text.primary` on themselves, since app pages draw MUI's light palette on the dark app frame.
- **Event payloads**: as for every primitive, a handler receives only what `on.<event>.payload` maps (`"event.<name>"`); the descriptions name each event's data.

### Verification of slice 53
- `ui/prefabs`: `TestAVirtualListHoldsOnlyItsWindow` (300 records, pages of 20: the first window, a far window reached by skipping, a row patched in place, the top again by its cursors, the pages held each time) and `TestAVirtualGridSendsRecordsAsRows`. `ui/components` and `apps/tools` `TestMetadata` pass.
- In headless Chromium on Forge with 50 003 records of a large table: see [forge ContentComponents.md › Verification](../../forge/documentation/ContentComponents.md#verification) (the hostile message, two authors, 60 fps in a production build, the grid's in-place update, chips).

### Decisions to review after seeing it
In [forge ContentComponents.md](../../forge/documentation/ContentComponents.md#decisions-to-review-after-seeing-it).

## Changed in slice 56
Forge 7o ([forge MailApp.md](../../forge/documentation/MailApp.md#built-in-part-7o)): what the mail client's pages needed.
- **A toast with an action**: *Toast* (`ui.toast`) takes `action` (a button's label, *Undo*), `handler` (the running prefab's own handler by its graphs' name, made `prefab:<kp>#<name>` by `Handle.HandlerName`, else a graph id), a `payload` input (what the handler gets) and `duration` (milliseconds, 6000 when there is an action). `ui.Action` carries `label`, `payload` and `duration`; `AppHost` shows the button and runs the handler while the toast is shown.
- **Presence with state**: `presence.avatars` takes `state`, what this window is doing in the object it joins (others read it in each entry's `state`); `doc.markdown` takes `typingIn` (an object this window is present in while the editor is shown) and `typingState` (its state there while this window typed in the last four seconds; `{typing: true}` when left out). In the browser several parts of a page can hold one object's presence (`live.holdPresence(object, state)` → `{update, release}`): their states are merged, and the window leaves the object when the last is released. `usePresence` uses it too. Mail's thread view reads the others' `state.editing` from a `live.presence` query to say *Ana is replying*.
- **Slot boxes**: the evaluator puts a slot's content in a `mui.box`; the `slot` node's other props (`fill`, `grow`, `sx`; checked by `ui.CheckPrefab`) now style that box, and `mui.box` takes `fill` (the height it is given). A frame's page slot with `fill` lets a page's `layout.flex` take the frame's height.
- **`mui.list`** items take `count` (a trailing number; the item bold while it is above 0) and `header` (a section title, not selectable).
- **`record.fieldEditor` on a list of files** (`type: list`, `items.type: file`): the files as chips with remove, and *Attach…* uploading one or more, each change sent at once.

## Changed in forge 7p-5
Forge 7p-5 ([forge MailApp.md](../../forge/documentation/MailApp.md#built-in-part-7p-5)): **`mui.list`** items take `indent` (0-3), nesting an item under the one above (Mail's queue for each agent under *Needs review*).

## Changed in forge 7p-6
**`layout.flex` waits per tab**: each tab's content renders inside its own `Suspense` (no fallback). A lazily loaded renderer in a tab (a `doc.markdown` editor's chunk, the first time) suspended to `AppHost`'s boundary, which hid the whole layout; flexlayout then never drew its tabs again, and the page stayed blank with no error (Forge's Mail thread tab and inbox reading pane holding a draft's composer, found in forge 7p-6's walk). `ui.Subject` gains `Details` ([Apps.md › Changed in forge 7p-6](Apps.md#changed-in-forge-7p-6)), and the browser's `UiSubject` `details`.

## Changed in forge 15b
- **`chat.sources`** (`ui/renderers/doc/ChatSources.tsx`): a segment list drawn as a chat round's Sources row: `[n]`, title, lines and snippet; `collapsible` shows it as a *Sources (n)* button. A click opens the passage at its lines or the Chronicle entry, through the shared `components/chat/openSegment.ts` (which chat's `ChatEditor` now uses too), and raises `open`. A memory entry with a `location.owner` other than the viewer shows its title only, without link or text.
- **`ui.openLink`** (*Open link*, an effect node in handlers and prefab logic) sends the `openLink` action with a `workbench:<type>/<id>?<where>` link; `AppHost` opens it through the subject openers (`openWorkbenchLink`) and toasts when nothing opens it.
- **`UiHost.registry`**: the tab's editor registry, for a renderer that opens an editor.
- **`SchemaField`'s slider** (`Schema.widget: "slider"`, also on the server's `config.Schema`): an integer or number with `min` and `max` shows as a slider with marks, *Inherited* while unset, and *Clear*. Forge's node settings form uses it for the retrieval dials.

## Changed in forge 15c
- **One gesture is one request.** `Session.Event` makes the request id before it runs the handler: a page's Go handler, a graph, or a prefab instance's graph. Every command the handler sends goes under that id, now as a `ui.CommandRequest {ID, Type, Target, Request, App, Args}` with the page's app. `Commander.Execute(args, CommandRequest)` replaces the positional form.
- **`Options.Recorder`** (`ui.Recorder`, `uiimpl.WithRecorder`) hears each person's event on a page that is not dry, as a `ui.Gesture`:
  - request, page, app, the tab's title and subject;
  - the handler, and the component event naming it on the node;
  - the node's key path and type;
  - `ui.VisibleLabel` (its `label`, `text`, `title`, `primary`, `tooltip`, `header`, `placeholder` or `name` prop, else a descendant's).

  It never hears the payload, nor `window:` events. The activity feature records them ([Activity.md](Activity.md#built-in-forge-15c)).
- **The graph renderer** (`renderers/graph/GraphCanvas.tsx`) sends `select` only when the selection changes. React Flow reported an empty selection each time the canvas mounted or showed again.

## Changed in forge 18a
- **`ui.Diff` replaces a node whose children share a key** (in the old tree or the new) instead of patching them one by one. Children are addressed by key, and the move bookkeeping overran its list on duplicates. The panic, in a query's goroutine, stopped the whole server. Test: `ui` `TestDiffDuplicateKeys`.
- **A *when* hands a key given from above to its branch**: when it is a repeat's row template, its branch now takes the row's key (`rows_<key>`), where it kept its own, the same in every row (the source of the duplicates above). Test: `ui/prefabs` `TestAWhenInARepeatKeepsRowsApart`.
- **The relation field editor offers people** for a relation to users: the tenant's members by name (`useUserNames`, from `Tenants.members`), still taking a typed id when the person may not list members (the helper text then says *User ids*). Since forge 099-016 the list (which holds the tenant's guests too) is read again once when the editor or `record.fieldValue` holds an id it does not name, such as a client's approver invited as a guest after the page loaded, so the guest shows by name rather than as a number.

## Changed in forge 18c
- `doc.markdown` takes `value`, `highlights` and `focus`, raises `selected` and `highlightClicked`, and no longer requires `entity`, `id` and `field` ([MarkdownEditor.md › Changed in forge 18c](MarkdownEditor.md#changed-in-forge-18c)).
- `mui.textField` takes **`clearOnSubmit`**: once Enter has sent `submit` (its payload read first), the field is emptied, as a message box is. A prefab's `local.*` values are per instance, so a handler cannot empty one.
- `mui.box` takes **`size`**, its width in a `mui.grid`'s 12 columns (the grid's renderer reads its children's `size`, which only a box may now declare).

## Changed in forge 18e

Forge's part 18e (meeting import, [forge RequirementsApp.md](../../forge/documentation/RequirementsApp.md#built-in-part-18e)):
- **`record.fieldEditor` keeps a value bound to `local.*`**, as `mui.textField` and `mui.select` do. A file uploaded or people picked in it are then sent by a button's payload (`"file": "local.file"`). Forge's *Import meeting* dialog needs it. Before, it only raised `change`.
- Common's icon map gains `record_voice_over` and `upload_file`.

Verification: forge's walk `documentation/walks/18e.json` uploads nothing but picks people in the dialog and sends them; `yarn build` in common type-checks.

## Built in forge 30b

`mui.kanban` (forge's part 30b, [030b-Kanban.md](../../forge/documentation/plans/archive/030b-Kanban.md)) is a board: columns of cards dragged between and within columns. The blueprints decide what a drop means; the board only reports it.

- **Metadata**: `ui/components/kanban.go`. Its props are `cards` (records; a `records.find` page is taken as its records), `columns` (`{id, title, color, count, limit}`), `columnField` (`status` when left out), `titleField`, `as` (`card`), `cardHeight`, `columnWidth`, `height`, `readOnly`, `collapsed`, `addable`, `reorderColumns`, `busy` (`cardId → [{name}]`, from presence) and `sx`. It takes one child, the **card template**. Its events are:
  - `move {id, from, to, index, after, before}`, where `after` and `before` are the cards above and below the drop, as `record.move` takes them;
  - `open {id}`;
  - `add {column}`;
  - `columnMove {id, index}`;
  - `lift {id}`, where an empty `id` means the card was put down. Use it to set presence state such as `{dragging: id}`.
- **Evaluation** (`ui/Kanban.go`): inside a prefab the board is a region of its own. The evaluator reads `cards` and renders the template once per card under `as`, as a repeat's row is rendered, keyed `<board>_<id>`. It sends `placed` (`{id, column, version, key}`, where `version` is the record's `_seq`) in place of the cards, so the records themselves never travel. A card id seen twice is shown once. `ui.CheckPrefab` knows that the template reads its card under `as`.
- **Renderer** (`frontend/common/src/ui/renderers/mui/kanban/`):
  - The pure logic is in `kanbanHold.ts` and is tested by `kanbanHold.test.ts`. It covers placing cards from `placed` or from `cards`, holding drops, finding the cards a drop falls between, and keyboard steps.
  - A drop is **held** where it fell until the card's server `version` changes, or until 5 s pass, after which the card goes back. Someone else's later move changes the version too, so the later move wins on every screen.
  - Pointer drags start past 4 px. The drag shows a floating copy of the card and opens a gap where the card will fall. Escape cancels a drag.
  - Each column is windowed with `@tanstack/react-virtual`. Cards are positioned by an inline `transform`, with a transition, so a card moved by someone else slides into place.
  - Keyboard: Space lifts a card, the arrow keys move it (the card is drawn where it would drop, and the focus follows it), Space drops it and Escape puts it back. An ARIA live region announces each step. Enter or a click sends `open`.
- **Without a prefab** (a Go-rendered page), the browser places `cards` by `columnField` and draws a card from its title field.

Verification:
- `go test ./features/ui/...`, including `prefabs/kanban_test.go`, which evaluates a card template and checks the prefab check.
- `go test ./features/apps/tools -run TestMetadata`.
- `yarn build && yarn test` in common.
- A scratch page with 2 000 cards over four columns, in a dark theme, driven by Playwright:
  - a drag sent one `move` with the right neighbours and the card held its place;
  - a keyboard move sent the right `move`;
  - a drop with no server change went back after 5 s;
  - scrolling a column ran at about 50 frames a second on the headless development build.
- The two-session browser walk comes with forge 30d's Board view.

## Built in forge 26d-2

Forge's part 26d-2 (chat primitives, [forge plan](../../forge/documentation/plans/archive/026d-2-ChatPrimitives.md)):
- **`mui.virtualList` takes `reverse`**: a chat's message list. The first record (the newest, with a descending sort) is drawn at the bottom, and rows are as tall as their content (measured by `@tanstack/react-virtual`, keyed by record id, `rowHeight` their least). The list opens at the bottom and follows new records only while scrolled there; otherwise a *New messages* button shows. `endReached` is sent when the oldest record scrolls into view at the top. The `window` event, selection and `open` still speak in record indexes, so `ui/Window.go` is unchanged: the server holds the same window over `records.find`, and older records are reached by scrolling up. Up and Down move toward older and newer rows.
- **`chat.composer`** (`renderers/doc/Composer.tsx`, its text logic in `composerText.ts` with `yarn test` unit tests) is a Markdown message box. `@` suggests people and agents from `mentions` (`{id, name, label, kind}`, bound to a query), `:` suggests emoji by name (*Changed in forge 68y-1*), and files attach by button or paste, uploaded as record files of `entity` (`Records.upload`). Enter sends and Shift+Enter adds a line. It emits `send {text, mentions, files}`, where `mentions` are the ids of the `@name`s it holds (once each, in order; an unknown name stays text), and `typing {}` at most every three seconds while the text changes. Since forge 26l-3d it shows the away banner over the box for the people its draft mentions who are away or on Do not disturb, but for those in `awayExcept` (`People.md` › *Built in forge 26l-3d*).

Verification: `yarn build` and `yarn test` in common; `go test ./features/ui/... ./features/apps/tools` (TestMetadata). The 50 000-message frame-rate check on a production build is run with the Messaging app (26d-4), the first page to use both.

## Changed in forge 30d
`mui.table` columns take `type: "editor"` with a `recordField`: the cell shows the value with `record.fieldValue`'s display and, on a click or Enter, edits it in place with the field's own editor (`FieldInput` of `renderers/record/FieldEditor.tsx`; computed fields stay read-only). Text-like fields commit on Enter or blur, the rest at once, Escape cancels. The cell sends `edit {key, field, value, expect}`, `expect` being the row's `_seq` when editing began, for a handler to pass to `record.update`; when the row changes while the cell is open it says *Changed by <name>*. Forge's starter *Record table* uses it in its `editable` variant (forge `StarterLibrary.md` › *Built in part 30d*).

*Send command* (`live.sendCommand`) also takes an optional `command` input, which replaces the config's command when it is not empty, for a generic view that sends a command its page names in a prop (the Board view's `moveCommand`, such as `tasks.task.move`).

## Built in forge 40a and 40b: charts, stat values and the relation picker

Forge's parts 40a and 40b (plans `../forge/documentation/plans/archive/040a-Charts.md`, `040b-RelationPicker.md`) added three primitives, whole, to Foundation:

- **`mui.chart`** (`ui/components/chart.go`; renderer `frontend/common/src/ui/renderers/mui/chart/Chart.tsx`, Recharts 3, lazy-loaded with the renderer): `kind` `bar`, `stackedBar`, `line`, `area`, `pie` or `funnel`; data as `series` (`[{key, label, points: [{x, y}]}]`) or as `rows` with `xField`, `yField` and `seriesField` (dotted paths), so a `records.aggregate` result (`{groups}`) or a `records.find` page (`{records}`) binds directly; `labels` (x value → label, such as stage ids to names), `order` (the x values in order; a funnel shows every one of them, empty stages too), `format` (`number`, `money` with `currency`, `percent`, `duration` in seconds), `stacked`, `legend`, `height`, `title`. At most seven series plus a grey *Other* (pie slices fold the same way; a funnel never folds), in the dashboard palette, which moved to `components/charts/palette.ts`. Event `select {series, x}` on a bar, point or slice. The conversion is `components/charts/chartData.ts`, pure and unit-tested (`yarn test`).
- **`mui.metric`** (`Metric.tsx`): one number formatted as the chart's are, with an optional `compare` value shown as a delta arrow (`upIsBad` turns its colours), tweened when it changes.
- **`mui.relationPicker`** (`ui/components/relationpicker.go`; `renderers/mui/relation/RelationPicker.tsx`, helpers in `picker.ts`, unit-tested): search as you type over an entity type's records, `multiple` or single, narrowed by `where`, through `records.search` when the type has searchable fields (and `searchable` is not false) and the text has two characters, else a prefix scan of the title field through `records.find`; a one-off read per keystroke, debounced 250 ms, an older answer dropped. The chosen records show by title, each kept live by its own `records.get` subscription; `display` names fields shown under each option; `create` adds a *Create "…"* row. Events `change {value}` (an id, a list of ids, or null) and `create {text}`. `record.fieldEditor` uses it (exported `RelationPicker`) for every relation field but those to `user`, which keep the people select.

Forge's starter library builds on them: *Stat tile* (`statTile`, a live aggregate with an optional compare aggregate) and *Stage funnel* (`stageFunnel`, records grouped by a stage relation ordered by the stages' own rank field).

## Changed in forge 30d
`mui.table` columns take `type: "editor"` with a `recordField`: the cell shows the value with `record.fieldValue`'s display and, on a click or Enter, edits it in place with the field's own editor (`FieldInput` of `renderers/record/FieldEditor.tsx`; computed fields stay read-only). Text-like fields commit on Enter or blur, the rest at once, Escape cancels. The cell sends `edit {key, field, value, expect}`, `expect` being the row's `_seq` when editing began, for a handler to pass to `record.update`; when the row changes while the cell is open it says *Changed by <name>*. Forge's starter *Record table* uses it in its `editable` variant (forge `StarterLibrary.md` › *Built in part 30d*).

*Send command* (`live.sendCommand`) also takes an optional `command` input, which replaces the config's command when it is not empty, for a generic view that sends a command its page names in a prop (the Board view's `moveCommand`, such as `todos.task.move`).

## Changed in forge 26j-3e
- *Open link* (`ui.openLink`) also takes an `https://` link, which the browser opens in a new tab (`window.open` with `noopener`), so a page can send a person to an outside install page (Messaging's *Chat bots*). Since forge 63l-3 it takes `http://` too (a researched company's page may be plain HTTP, as the Web test site is). Any other scheme is refused.
- *Focus field* (`ui.focus`, forge 099-051) puts the person's cursor at the start of a record's markdown field once a `doc.markdown` editor of it is on the page, for ten seconds after the handler asked (`src/ui/focusField.ts`); only in the browser that sent the event. Use it after a handler makes the record to write in, never a focus prop, which would take everyone's cursor.
- *Download* (`ui.download`) takes an optional `url` (a `data:` or `https:` URL of the file, saved in place of the text, such as `data:application/zip;base64,…` for a Teams app package) and `fileName` as inputs. The browser saves a download without a URL from its text (a `Blob`); before, it read only the URL, so the text was never saved.
- Since forge 66g-4 *Open link* and *Download* also take a path of the site the page is on (`/api/v1/guest/…`, never `//host/…`): a guest's report download and connect page. `AppHost` opens such a path in a new tab; the guest client (`ChannelView`) goes there, since the sign-in it starts comes back to the guest client.
- Since forge 099-124 *Open link* takes `tel:` and `mailto:` too, for calling or writing to a person; `AppHost` hands those to the device without opening a tab.

## Changed in forge 26j-1: scrolling a windowed list to a record

`mui.virtualList` and `mui.virtualGrid` take `scrollTo`, a record id (usually bound, such as `props.message`). The window (`ui/Window.go` › `locate`) finds its index by walking a `records.find` of ids from the top, 5000 at a time (`#locate`), moves itself so the record is in its middle, and sends `scrollIndex` and `scrollKey`; the browser scrolls there once per id, centres the row and focuses it, leaving a reverse list's bottom. A record the query does not hold is ignored. The window also keeps the rows on screen at its state's `shown` (`{first, last, firstRow, lastRow}`, each row its `_id` and sort fields), which the page's subject details may read (`{state._window_<key>.shown.lastRow.createdAt}`), so the chat knows what is on screen. Tested by `TestAVirtualListScrollsToARecord`.

`scrollToIndex` does the same for an index (once per value; below 0 nothing), and a `mui.virtualList`'s `indexAs` names the row's index in the query's order in its row template, beside `as` (forge 26d-4: Messaging's *New messages* line above the oldest unread message). Tested by `TestAVirtualListScrollsToAnIndex`.

**50 000 records** (forge 26d-4's acceptance): opening a page no longer waits for a windowed list's count (`heldQuery.lazy`), which reads every matching record (about 2.6 s for 50 000); the window opens with the rows and a provisional count, and the count follows. `TestAReverseListOpensFiftyThousandAtTheLatest` (run with `FOUNDATION_LARGE=1`) seeds 50 000 records behind an index as Messaging's are and opens at the latest in about 15 ms. A count kept by the index alone is not built.

A reversed list measures its rows, so the first scroll to `scrollIndex` may land on estimated heights; the browser scrolls again as the list's height changes for 1.5 seconds after (forge 26d-4's walk opened at the oldest message about one time in three).

## Changed after forge 40h: times, people and funnels in the browser
- **`mui.text` takes a `time`** (RFC 3339) shown before its `text` in the viewer's own zone and language, `timeFormat` `relative` (*3 hours ago*, *in 2 days*), `dateTime` (the default), `date` or `time`, with the exact time on hover. A value that is only a date (`2026-11-20`) is the same day in every zone and has no time of day (forge 099-038). The formatting is `renderers/mui/timeText.ts`, tested by `yarn test`. The server cannot know the viewer's zone, so show a time this way rather than formatting it in an `=` expression.
- **A `user` field** is picked among the tenant's members by name in `record.fieldEditor` and `record.form` (it was a text box of ids), and `record.fieldValue` names the person when the value is not expanded.
- **`mui.chart`'s funnel** draws each stage as its own band, centred and as wide as its value, so a stage with nothing in it is an empty row under its name rather than a pinch between its neighbours (Recharts' funnel narrowed each stage toward the next one's value). Chart data never has a field named `fill`: Recharts paints every bar of the entry with it.

## Changed in forge 30e
- `mui.textField` takes `mentions` (`[{value, label}]`): typing an `@` after whitespace opens a menu of them, narrowed by what follows, moved with the arrow keys, picked with Enter, Tab or a click (Escape closes it), and the pick puts `@<value> ` in the text. The Tasks app gives it the project's members, whose user ids are what a comment's mention carries. The text logic is `renderers/mui/mentions.ts`, tested by `yarn test`.

## Changed in forge 35a-4

**`mui.tree`** (`ui/components/tree.go`, renderer `renderers/mui/tree/`): a tree of items given flat, `{id, parent, title, icon, childCount}`, each under its parent while the parent's id is in `expanded`; an item whose parent is not in the list is at the top. It holds nothing itself: `selected` and `expanded` come from the server, and it sends `toggle {id, open}` (the page loads the children it then needs), `select {id}`, `action {id, action}` from each row's menu (the hover *More* button or a right click, with the node's `actions`, `{id, label, icon}`), and, with `draggable` and a `move` handler, `move {id, parent, after, before}` when a row is dropped before, after or into another (the top and bottom quarters of a row are before and after). A drop into the dragged item's own subtree, or where it already is, sends nothing. `childCount` above 0 shows a chevron before the children are loaded; `icon` is a Material name or an emoji; `width` (pixels) fixes a side bar's width; `empty` is what an empty tree says. The rows and what a drop means are `treeRows.ts`, pure and tested (`yarn test`). Forge's Docs app draws each Volume's pages with it over `docs.tree`'s `open` ([Docs.md](Docs.md) › *Changed in forge 35a-4*).

## Changed in forge 26l-1: times in the viewer's zone
- **`time.stamp`** (`ui/components`, renderer `renderers/doc/TimeStampView.tsx` over `src/time/TimeStamp.tsx`, which React code uses directly): `value` (RFC 3339, or only a date such as `2026-11-20`, the same day in every zone and shown without a time, forge 099-038), `format` `auto` (the default: *4:32 PM* today, *Yesterday 4:32 PM*, *Tue 4:32 PM* within the week, *Nov 28, 4:32 PM* this year, *Nov 28, 2025* before), `time`, `date`, `dateTime` or `relative` (refreshed once a minute by one shared ticker); `zone` (the viewer's when left out), `variant`, `color`, `reveal: "hover"` (shown only while its list row is hovered or has focus, a continued chat message's gutter time), `more` (a second tooltip line), `prefix`/`suffix`. Its tooltip is the full date and time with the zone and offset (*Tuesday, December 1, 2026 at 4:32:10 PM CST (UTC−6)*). The formatting is `src/time/format.ts` (`stampText`, `stampTitle`, `dayKey`, `dayLabel`, `offsetMinutes`), tested by `yarn test` across daylight saving changes and zones east and west of UTC.
- **The viewer's zone** is `src/time/zone.ts`: `useViewerZone()`, the browser's until `setViewerZone` (a profile's, 26l-2) replaces it.
- **`mui.virtualList`'s `dayDivider: {field}`**: the server sends each window row's value of the field as `days`, and the browser draws a day chip (*Today*, *Yesterday*, *Tuesday*, *November 28*) above a row whose local date differs from the row above it, keeping the top row's day pinned while scrolled; days split at the viewer's midnight, not UTC's, so a template never compares dates in `=` expressions.
- **AI chat**: a round shows when its message was sent and when its reply finished (*Answered in 4.2 s* in the tooltip), a streaming reply *now*; the transcript draws a day divider when the local date changes between rounds of a conversation, and a conversation's divider shows when it started.

## Changed in forge 26l-3b: people's names and cards

- **`people.name`** (renderer `renderers/doc/PeopleViews.tsx` over `src/people/PeopleName.tsx`): `user`, `name`, `agent`, `agentEntity`, `variant`, `color`, `bold`, `dot`; a person's name with their status dot that opens their card. **`people.card`** draws the card in place (`src/people/PeopleCard.tsx`). [People.md](People.md) › *Built in forge 26l-3b* has what the card shows and its `people.cardAction` point.
- **`presence.avatars`** and `PresenceAvatars` open a person's card on a click.
- **`people.away`** (forge 26l-3c, `src/people/AwayBanner.tsx`): `people` `[{user, name}]`; a line for each who is away or on Do not disturb, nothing otherwise.

## Built in forge 45e-2: *QR code*
- ***QR code*** (`ui.qrCode`, `ui/nodes/qrcode.go`, pure; handler, prefab logic, function, agent, server action and trigger graphs): `text` (a link, at most what the level holds) and the config `level` (`L`, `M` the default, `Q`, `H`) to `svg` (black modules on white with a quiet zone of four, one `path`, `shape-rendering="crispEdges"`), `url` (the same as a `data:image/svg+xml;base64,` URL an `mui.image`/`img` shows and *Download* saves) and `size` (modules per side). It never fails the run: a text too long for the level gives `error` and empty outputs. Encoded by `rsc.io/qr`, in process (the text is the graph's own). The encoder is `features/ui/qrcode` (`SVG(text, level)`, `DataURL(svg)`); `TestSVG` covers the size, the finder pattern and the overflow. Forge's Forms app draws a form's link with it in its Share dialog.
- ***Image*** (`mui.image`, renderer `MuiImage`): `src`, `alt`, `width`, `height`, `rounded`. It shows only a base64 `data:` image (png, jpeg, gif, webp, svg+xml), an `https:` address or a path on this server (`imageSrc.ts`, tested by `yarn test`); anything else draws nothing. An SVG in an `<img>` runs no script, so the QR code node's `url` is safe to show.
- `mui.textField` takes `fullWidth`; `mui.dialog`'s content has room above its first field's label (it was clipped under a title); a `copy` action the browser refuses (no clipboard permission) is logged as a warning, never an unhandled page error.

## Changed in forge 45f: events from slots, and file columns
- A node in a primitive's slot (a `mui.dialog`'s `actions`, any slot a renderer draws with `p.slot(name)`) is found by its key path as a child is (`Node.Child` looks in the slots, by slot name, after the children), since the browser names it by the same path. Before, `Session.Event` did not find it, sent the tree again and ran no handler, so a dialog's action buttons did nothing. `TestEventsFromSlots`.
- `mui.table` columns take `type: "file"`: the cell shows an uploaded file's `{id, name, size, contentType}` as `name (size)`, a list of them joined, as a file field or a form's answer holds them (`renderers/mui/fileText.ts`, tested by `yarn test`). Forms' Responses tab uses it for file questions.

## Built in forge 87a: the form factor and compact renderers

Built 2026-12-08 (forge part 87a, phone layouts). A UI session knows the browser's **form factor**, `phone`, `tablet` or `desktop` (`ui.Client{FormFactor}`, `ui/Client.go`): `UiSession` measures the window (`ui/formFactorRule.ts`: up to 600 px wide is a phone, up to 1024 px or a coarse pointer a tablet) and sends it on `ui.open` (`client: {formFactor}`, `uiservice.OpenArgs.Client`) and, when the window crosses a threshold, as the `ui.client {session, client}` frame (`Session.SetClient`), which re-renders only what reads it. It lives in the session's view state under `__client`; a render function reads it with `r.FormFactor()` (`r.Client(path)`), a handler with `h.FormFactor()`, a prefab binding as `client.formFactor` and an `=` expression as `client.formFactor`. A session opened without one is `desktop`. `AppHost`'s `formFactor` fixes it for a framed preview (Forge's phone preview), in place of the window's.

**Compact renderers** (`useCompact()` in `ui/compact.ts`, true on a phone): `mui.table` draws its rows as virtualized cards (the first column the title, the rest label and value, actions at the foot; `data-compact="table"`), `layout.flex` as stacked scrollable tabs (`data-compact="layout"`), `mui.kanban` one column at a time with scroll snapping and the next column peeking (`data-compact="kanban"`), `mui.calendar` offers only the day and agenda views (`viewOn`, `PHONE_VIEWS`), dialogs and drawers take the whole screen, tabs scroll, and buttons, icon buttons and list items are at least 44 px tall. The new primitive `mui.bottomNav` (`items` up to five `{id, primary, icon, count}`, `selected`, event `select {id}`) is a phone's bottom tabs.

**The workbench on a phone** (`pages/workbench/PhoneShell.tsx`): a top bar with the main menu in a drawer (*Menu*), the front editor's title, *Chat* and the open editors' menu; the chat opens first, every open editor stays mounted and only the front one shows. A chat reply's Sources and Context open in a bottom sheet. The page is `100dvh` tall and the viewport `interactive-widget=resizes-content`, so the composer stays above the keyboard. Nothing on a phone page may be wider than the screen: an element sized `width: 1` in `sx` is 100%, not one pixel (the kanban's live region did this).

## Built in forge 47a-1: `mui.timeline`

`mui.timeline` (forge's part 47a-1, [047a-TimelinePrimitive.md](../../forge/documentation/plans/archive/047a-TimelinePrimitive.md)) is a Gantt chart: records as bars on a time scale. Like `mui.kanban` it only reports drags; the blueprints decide what they mean.

- **Metadata**: `ui/components/timeline.go`. `startField` is required. The other props are:
  - `rows` (records; a `records.find` page is taken as its records);
  - `endField` (a date-only end is inclusive) or `durationField` (minutes);
  - `milestoneField` (a bool; a dated milestone sits at the end of its day);
  - `groupField` (collapsible lanes) and `labelField`;
  - `colorField` (a palette name or a CSS colour);
  - `links` (`[{from, to, kind: fs, lagDays}]`) or `linkField` (a relation naming the rows a row follows);
  - `zoom` (`day|week|month|quarter`), `today` and `workingDays` (shaded days);
  - `collapsed`, `labelWidth`, `height`, `readOnly`, `label` and `sx`.
- **Events**:
  - `move {id, start, end, alt}`;
  - `resize {id, end}`;
  - `link {from, to}`, drawn from the dot at a bar's end onto another bar;
  - `unlink {from, to}`, Delete on a selected arrow;
  - `open {id}` and `zoom {zoom}`.

  Dates go back as dates, and times as RFC 3339 times in UTC.
- **Renderer**: `src/ui/renderers/mui/timeline/`. The pure logic is in `timelineLogic.ts`, tested by `yarn test`. It covers days and pixels at each zoom, lanes, links, arrow routes, and holds. A dropped bar is held where it fell until its record's `_seq` changes or 5 s pass, as on the board. Rows are windowed and positioned by inline style. Arrows are one SVG over the rows in view, and an arrow whose target starts before its source ends is red.
- **Windows** (47a-2): see *Changed in forge 47a-2* below.

## Changed in forge 47a-2: timeline windows

Built 2026-12-09 (forge part 47a-2). Inside a prefab, a `mui.timeline` given `entity` (a prop or a binding) is windowed like `mui.virtualGrid` (`ui.WindowedNode`, `ui/Window.go`). The props it reads are `entity`, `where`, `filter`, `sort`, `expand` and `pageSize`.

- **The query**: the server holds `records.find` pages after cursors in a window about three screens tall. The default sort is the group field, then the start field, then `_id`, so the rows of a lane are together.
- **The count**: one `records.aggregate`, grouped by the group field, gives each lane's count and the whole span (the earliest start and the latest start and end). The renderer gets `lanes` (`[{key, count}]`), `count`, `offset`, `spanFrom`, `spanTo` and the records as `rows`, so its scale and scroll height are right before every row has loaded.
- **The browser** (`windowRows`, `recordRange` in `timelineLogic.ts`) lays out the lanes' headers and a slot per record not yet loaded (drawn as `…`), and sends `window {first, last}` near the window's edge, at most every 100 ms. A collapsed lane takes no rows.
- **Events**: `move` also carries `milestone` and `seq`, and `resize` carries `seq`, so a graph needs no other read of the record. The props `highlight` (record ids) and `highlightColor` colour bars over `colorField`.
- **Limits**: lanes come in the order of their group keys (a relation's ids, not its order); arrows join only records that have loaded; a windowed group field holds one value.
- **Frame rate**: 2,000 tasks in 4 lanes, on a production build (`vite build` and `vite preview`), scrolled at 10 and 60 rows a second: 60 and 59 fps, 95th percentile frame 16.7 and 16.8 ms, no frame showing a slot not yet loaded; jumping to the end loads in about 220 ms (forge `walks/47a.json`).
- Test: `go test ./features/ui/prefabs -run TestATimelineWindowsItsRecords` and `yarn test` in `frontend/common`.

## Changed in forge 62g-4: person columns

- `mui.table` columns take `type: "person"`: the cell shows a user id as the member's name (`PeopleName`, which opens their card), read from the tenant's members (`useMembers`), or the id when the viewer may not list members. The Go to market app's booking tabs use it for reps.
- `mui.tabs` draws the child whose key is the selected tab's value: key each panel by its tab's value.

## Changed in forge 50b-1: variable input

- **`mui.variableInput`** (`VariableInput.tsx`, logic in `variableText.ts`, tested by `yarn test`) is a text field whose value may hold `{{ expressions }}`.
  - Its button lists `variables` (paths, or `{path, label, group, sample}`), grouped and searchable, with a sample value each. Picking one inserts `{{ path }}` at the caret, over the selection, or in place of the expression the caret is in.
  - The expressions the value holds show as chips below it.
  - Typing stays in the browser and goes out as `change {value}` after `debounce` ms (400), and at once on blur.
  - `multiline`, `placeholder`, `helperText` and `disabled` work as on `mui.textField`.
  - The workflows' step settings use it, with the variables of `workflows.chain`.

## Changed in forge 68d-1: pages for guests

`ui.Page.Guests` marks a page a guest may open; `uiservice.Open` refuses a guest any other page with 403 `not_for_guests`. On a guest's live connection `ui.open` names its `tenant` and the session runs as the guest there, its handlers and queries too. An installed app's page is for guests when its manifest page says `guests: true` (an editor kind's page follows its route's page). `TestGuestPages` covers it. The pieces a page draws with beyond its own queries (prefab definitions, `ui.overlay`, `app.settings`, `people.name`) are opened to guests with the guest client (68g).

## Changed in forge 68r-1: the pinned document

`doc.pinnedHeader` (renderer `renderers/doc/PinnedHeader.tsx`) draws a document in full above what follows it (a channel's transcript), folding to one line pinned at the top when that scrolls or *Collapse* is pressed: `title`, the first line of `summary`, and *Updated* while `updated`; it opens at first while `updated` or `open`, a click opens it again, and on a phone (`useCompact`) it opens as a full-screen sheet with 44 px controls. Its children are the document and its `actions` slot holds buttons; it sends `expand` (once when first shown open, and on each click: mark the document seen there) and `collapse`. With `empty` and no children it draws nothing. `doc.richText` takes `room` `{kind, ref}` to edit another kind of document room, such as a Nexus space's (`{kind: nexusDoc, ref: {space}}`, `Nexus.md` › *Changed in forge 68r-1*).

## Changed in forge 68g-2: guests' pages

A guest's session opens a page marked `Guests` without the member `reach` check (`uiservice.Open`: the page's own queries and the guest's roles decide). A prefab's or page's query may be `members` (`QueryDecl.Members`, `QueryRef.Members`): a guest's session never holds it, and an instance reads it as empty (the Messaging channel's `installs`, the assignment card's `card`, an editor kind's `__entity`, `ui.overlay`). Prefab definitions (`prefab.describe`) for a guest on a guest page are held as the tenant's service principal (`QueryRef.Service`), since a guest may read no definitions; `user.guest` is true in a guest's `=` expressions. `records.get`, `records.find`, `records.search` and `live.ephemeral` are marked `Guests`: the guest's own roles and row rules decide them. Notifications' *Mark all read* sends a guest's updates as the tenant's service principal, for their own notifications only.

In the browser, a tab of a guest's or another tenant's channel names its tenant on every frame: `LiveConnection.configure(endpoint)` (the guest client's `/api/v1/guest/live`), `useQuery(…, {tenant})` and the `LiveTenant` context (`useLiveTenant`), which `useCommand`, `setPresence`/`holdPresence` (`presence.avatars`) and `call(…, tenant)` follow. `configStore.unavailable()` makes settings read as defaults where there is no Config REST (the guest client); flexlayout then saves no layouts. People's availability is not read in another tenant's pages. On a phone, a page's `layout.flex` shows the right-most tab set's selected tab (a thread opened beside its channel).

## Changed in forge 23e-5b: bus diagram and collapse

`mui.busDiagram` (`components/busdiagram.go`; browser `renderers/mui/diagram/BusDiagram.tsx`, its pure part `busDiagramLogic.ts`, tested by `yarn test`) draws a frame (a machine: `title`, `caption`, `tone`, `active`) holding boxes joined to one line (`line`, such as the bridge its containers share): `nodes` `[{id, label, caption, tone, progress, active, icon}]`, left to right, each tinted by its `tone` (`default`, `info`, `success`, `warning`, `error`, the theme's colours), with a progress bar along its foot and a pulse while `active` (none under *reduce motion*); a click sends `select {id}`. It keeps nothing: bind `nodes` to an expression over records. `mui.collapse` folds its children, and an optional `text` drawn preformatted in a monospace block (output lines), behind a `summary` line the reader opens; open or closed is the reader's own (`toggle {open}` reports it). The icon map gains `system_update_alt`, `refresh`, `restart_alt`, `play_circle` and `settings_suggest`.

## Changed in forge 23e-4b: code editor

`doc.code` (`components/code.go`; browser `renderers/doc/code/DocCode.tsx`, its pure part `codeMarkers.ts`, tested by `yarn test`) is a record's `text` (or `markdown`) field as code in Monaco, edited together: given `entity`, `id` and `field` it joins the field's record room as `doc.markdown` does and binds it with `y-monaco`, as the Markdown editor's Source view does, so everyone's cursors show in their colour and the room's writer saves the field. `language` is Monaco's (`shell` when left out). `markers` `[{line, column, endLine, endColumn, severity, message, code}]` are drawn as Monaco markers (squiggles, the margin, the problems hover), such as a linter's findings; bind them to a query rather than storing them. Given `diffWith`, it shows a read-only side-by-side diff of that text (left) against the field's (right) in place of the editor. `replace {text, n}` replaces the room's whole text once each time `n` changes, as one change (a *Reset to built-in*); bind it to view state a handler sets, so only the window that asked does it. Record rooms now take `text` fields too ([MarkdownEditor.md](MarkdownEditor.md#changed-in-forge-23e-4b)).

## Changed in forge 66c-4: text that keeps its lines

`mui.text` takes `lines`: line breaks in the text are kept (and long words wrapped), for a post or a note shown as its author typed it.

## Changed in forge 68v-2: files in messages

- **`chat.attachments`** `{message, files}` draws a message's files: pictures as thumbnails in a box of fixed height, so a list does not jump while they load, opening full size over the page (arrow keys, *Download*); other files as chips with name and size. **`chat.attach`** `{channel}` with `value` and `waiting` bound to `local` is the paper clip for a form, such as a new topic.
- **`chat.composer`** takes `channel` and `attach` (false hides the clip). Both take files by the clip, a paste or a drop, up to 10, each with its progress, the server's reason when refused, and *Try again*. Sending waits until each file is uploaded or removed. A pasted picture is named *Screenshot* and the time. A JPEG is redrawn in the browser, at most 2560 px, which drops its location; PNG goes as it is.
- **Addresses** come from `MessageFiles` (`services/MessageFiles.ts`): the tab's tenant (`LiveTenant`) and the client's routes, `MessageFiles.configure({ guest: true })` in the guest client. A prefab never builds one.

## Changed in forge 72c-1: thin luminous lines, and figures over time
Five primitives for pages that watch something, in `backend/features/ui/components/monitoring.go` and `frontend/common/src/ui/renderers/neon/`. They take the theme's own background and are drawn for the dark theme first; the light theme has the same outlines without glow, and `prefers-reduced-motion` stops what moves.

- **`mui.panel`** `{title, icon, caption, state, word, size}` with slot `actions` and event `open`: an outline with cut corners, brighter brackets and the title set into its top edge. `state` (`fine`, `slow`, `down`, `noNews`) colours it and is always said in a word too.
- **`mui.gauge`** `{label, value, max, limit, text, caption}`: a ring of segments with its limit marked and the number in the middle.
- **`mui.busMap`** `{bus, nodes, links, height}`, event `select {id}`: a deployment as it is joined, its bus a glowing line, pulses at the rate measured, what is down dark with a red outline. Narrow, it is one column beside the bus. `monitoring.health` gives all three props.
- **`chart.states`** `{states, height, label}`: how something was, a bar per moment; worse is taller as well as another colour.
- **`chart.timeSeries`** `{series, from, to, step, unit, stacked, limit, marks, problem, away}`, event `zoom {range}`: up to 50 lines on a canvas, times in the viewer's zone, a gap wherever figures are missing, one crosshair over all charts of a page, *Table* for the figures as text. The first seven lines have colours checked for contrast and colour blindness on both backgrounds (`series.ts`); later ones are grey until pointed at (since forge 72c-2 the seven are the highest). Since forge 72c-2 `before` with `beforeLabel` draws the same lines from earlier, dashed, and `figures.question` asks what a chart draws (`Monitoring.md` › *Built in forge 72c-2*). `mui.chart` stays the one for groups and shares.
- `mui.grid` takes `minWidth` (as many columns as fit, for a row of cards that must work on a phone), and a `mui.table` column `align`.
- `mui.table` measures its rows, so a table whose cells take several lines scrolls and comes to rest as one of single lines does (forge 81a-4).
- A `workbench:logs/…` link opens the Log Explorer on a query and a stretch of time.
- Nothing is drawn while its tab is hidden or it is scrolled out of sight. Give a new piece of this look its colours and glow from `neon/look.ts`, never its own.

## Changed in forge 68w-2: a page on a small screen

- **`mui.actions`** holds the buttons for what can be done with a thing (a message, a page's header) as its children, and the most used ones in its `quick` slot. On a tablet or desktop they are a row; on a phone they are behind one ⋮ (named by `title`) that opens them as a sheet from the bottom, `quick` in a row on top, any press closing it. The buttons are the same nodes either way, so an action added to one is on both. `corner` puts the ⋮ in the bottom right corner of the virtual list row it is in, taking no line of its own: leave the row 36 px on the right (`pr: 4.5`) and the list a `rowHeight` of at least 44.
- **`mui.text`** takes `oneLine`: one line ending in `…`, a press showing the whole text and another folding it.
- **`mui.drawer`** takes `beside`: a panel beside the page on a desktop, a page of its own over it on a phone.
- **`layout.flex`** on a phone draws its tab strip only when there are two tabs or more (`renderers/flexlayout/stacked.ts`).

A page asks which screen it is on with `client.formFactor` (87a); prefer these, which decide for themselves, to two trees under a `when`.

## Changed in forge 68n-1: feedback on a post

- **`feedback.action`** `{message, status}`: *Make a task* on a post, *Tasks…* once it became one. A press opens the one feedback panel the workbench mounts (`src/feedback/FeedbackPanel.tsx`), which speaks to the `nexus.feedback.*` calls about the post in the tenant its page is of. A client that mounts no panel, as the guest client, draws nothing.
- **`feedback.status`** `{message, status, can}`: the chip *Open*, *In progress*, *Done* or *Closed*; pressing it opens the panel for those who `can`.
- **`feedback.crm`** `{message, quiet}` (forge 68n-2): *Add to CRM* on a post, for a reader whose role in their own tenant's CRM may add contacts and activities; nothing for others and in the guest client. Once the post is a note there it says *In CRM* and opens the contact. `quiet` keeps it from following the note, for a button on every row of a long list.
- **`feedback.triage`** `{message, proposal}` (forge 68n-3): what the space's triage agent proposes for a post, from its `nexusTriage` record: title, kind, priority, summary and what it repeats, with *Accept…*, which opens the panel filled in, and *Dismiss*. Nothing once settled and in the guest client. Read the record in a query marked `members`.
- **`feedback.ticket`** `{message}` (forge 60d-2): *Make a ticket* on a message, for a reader who may open tickets in their own tenant's Support; nothing for others, in the guest client and where Support is not installed. A press opens the panel for the subject, team, priority and *Give it to me*, or, once it is a ticket, shows the ticket with *Unlink* and *Open ticket*.

## Changed in forge 60b: lists that open on a click
A `mui.virtualList` or `mui.virtualGrid` whose `selection` is `none` sends `open` on a click: with nothing to select, a click has nothing else to do, and a phone has no double click. A press on a button, link or field in the row stays that control's. With a selection a click still selects and a double click opens. Within a list's row (`PressedRow`, `src/ui/rowContext.ts`; not in a `reverse` message list) `mui.text`'s `oneLine` is only cut, with the whole text as its title: its own press would take the row's.

## Changed in forge 60c: a list of files

`record.fieldValue` shows a list field of files (`{type: "list", items: {type: "file"}}`), given `entity` and `record`, as a link per file. It was shown as JSON, on a mail message's attachments too.

## Changed in forge 72f-1: citations in Markdown
`mui.markdown` takes `citations`, a reply's segments: each `[n]` is a chip with the source's title that opens it, as in chat. `chat.sources` opens a segment's `location.link` too (`renderers/doc/sources.ts` reads both).

## Changed in forge 68y-1: emoji
`frontend/common/src/emoji/` is the one place for emoji: the list (`emojiData.ts`, a chunk of its own), search and the `:shortcode:` rules (`emoji.ts`), the picker (`EmojiPicker`, `EmojiField`, `EmojiButton`), and typing in text boxes (`useShortcodes`) and CodeMirror (`codemirror.ts`); the rich-text editor's is `editors/richtext/emojiTyping.tsx`. `:gr` offers a menu and `:grin:` becomes 😁 at its last colon, never in code, a time or an address. The text keeps the emoji, not its name.

- **`mui.emojiPicker`** `{value, label, placeholder, variant}`, emitting `change {value}` (`""` when cleared): a `field` holding one emoji, or a `button` that opens the picker, as for a reaction. In a `mui.actions` sheet the sheet stays under the picker and closes once one is picked (`src/ui/sheetContext.ts`).
- **`mui.textField`** takes `emoji: true`: shortcodes, and on a desktop a smiley. `chat.composer`, `doc.markdown`, a record's `markdown` and `richText` fields, Live Preview and the AI chat's box have shortcodes always. A pasted `:tada:` is turned as a chat message is sent.
- **The list** is generated: `node scripts/emoji-data.mjs <unpacked emojibase-data>` in `frontend/common` writes it and `backend/features/messaging/emoji_names.txt`, so a name means the same in the browser and to `messaging.ShortNameOf|ReactionOf|ExpandShortcodes` (`Connectors.md`).

## Changed in forge 099-056: tabs that show nothing
`mui.tabs` draws the child whose key is the selected tab's value. `ui.LostTabs(root)` lists the children no tab shows, at their key paths, and `manifests.Lint` (so `forge.check`) warns of them; tabs whose list is bound are not checked. `mui.alert` takes `markdown: true` to draw its text as Markdown.

## Changed in forge 099-063: tabs of another tenant's app
A tab whose object names a `tenant` (a global space's) opens the page `<appId>/<kind>` there (`src/ui/pageElsewhere.ts`), whether or not the person's own tenant has the app: `ui.editorKinds` lists only their own. It stays open when their own tenant loses the app. A tab of an app that is not installed says so.

## Changed in forge 68z-1: messages with formatting
`src/components/markdown/` draws and `src/components/message/` takes the Markdown people write to each other.

- **`chat.text`** `{text, images}` draws a message from a small tree (`messageTree.ts`), as React elements and never as HTML: bold, italic, strikethrough, code, coloured blocks of code, links, lists, quotes. HTML is shown as the text it is; a link is one only if `safeHref` allows it (`http`, `https`, `mailto`, `workbench:`); a picture is a link unless `images`, which is for text only trusted people write.
- **`chat.textField`** `{label, value, placeholder, debounce, …}`, emitting `change|submit|blur {value}`: the message box as a field. Its local `doc` binding holds the text as a rich-text document, for a handler that writes a `richText` field.
- **The box** (`MessageBox.tsx`), which `chat.composer` uses too: Ctrl-B and Ctrl-I, Enter for a line inside an open ``` block, and ⤢ for the formatting editor (`RichMessageBox.tsx`, TipTap, loaded when first opened; Ctrl-Enter sends). `messageDoc.ts` turns Markdown into the editor's document and back.
- **Links elsewhere**: Live Preview and `doc.markdown` open links only through `openOutside` (`links.ts`).
- **On the server** a `richText` value loses the links and embeds whose address would run code (`javascript:`, `vbscript:`, `data:`), their text kept, when it is saved (`records/RichText.go`). A renderer still allows only the links it knows; unknown nodes are kept, since the schema is the editor's.
- **`fill`** on `mui.stack` and `mui.box` counts the padding within the height, so a padded page no longer runs 16 px past its tab. A `mui.virtualList` or grid leaves a key pressed in a row's own field to that field; before, Home or an arrow scrolled a message being edited out of the list.

Tests: `yarn test` (`messageTree`, `messageDoc`, `markdownKeys`); Forge's walk `068z.cjs`.

## Changed in forge 099-065: things in a filled row scroll by themselves
A `mui.stack` with `direction: "row"` and `fill`, such as an app's frame, is as tall as its tab, and so is each thing in it. A child taller than that now scrolls by itself, so a long side menu keeps its background behind every entry and does not scroll the page beside it. It has no more weight than a default: a child with `grow`, `width` or its own rule decides for itself. A frame needs nothing for this.

## Changed in forge 099-066: a list's menus and buttons
A `mui.list` item takes `menu` (`[{id, label, icon}]`), opened by a right-click, the keyboard's menu key or a long press, and `action` (`{id, label, icon}`), one button after its name; a header takes a `menu` too. Choosing from either sends `action {id, action}` with the item's id and what was chosen, never `select`. Put the button's action in the menu as well, since the menu is how a keyboard or a screen reader finds it. An item without a `menu` leaves a right-click to the browser.

## Changed in forge 099-067
A `layout.flex` arrangement a person keeps (`ui.layouts`) says only where the tabs are. What each tab is, its `name` and `closable`, is always read from the server's layout (`renderers/flexlayout/arranged.ts`), since flexlayout's JSON leaves out properties it does not know: a kept tab had lost its x.

## Changed in forge 26m: a row's space

`mui.stack`'s `spacing` is a gap between its children, no longer a margin on each. A child that carries a guide's name is wrapped in an element that draws no box, so its margin was lost and two buttons in a row touched.

## Changed in forge 26m-4: list rows dragged into order, and menus with favorites

- **`mui.list` items take `drag`**, the name of a group. Rows of one group are dragged among themselves, with a line where the row will land; Alt+↑ and Alt+↓ move the focused one. The list sends `move {id, after, before}` (the neighbours' ids) and keeps the row where it was dropped until the server's order changes or 5 s pass. Escape cancels. On a touch screen a long press opens the menu, so give such rows the menu actions `up` and `down`: they send the same `move`. The logic is `components/order` (`rowOrder.ts`, tested; `useRowOrder`), for React lists too.
- **Items take `favorite {link, title, icon}`**: the browser adds *Add to favorites* (or *Remove*) and *Copy link* after the first group of the item's menu, since the server knows neither. `menu` entries take `divider`, a line above.
- An item with a menu shows ⋮ under the pointer and in focus; a touch screen has the long press instead. `useItemMenu` (`itemMenu.tsx`) gives a React list the same menu.
- **`workbench.overlay`** (`Contributors.md`) mounts a component once over the workbench, on a phone too, for dialogs a link opens.

## Changed in forge 73a-2: cards of pictures

- `mui.card` with a `click` event is pressed as a whole, by the keyboard too, and is called by its `label`; its `media` slot goes to the card's edges, above what it says. Its actions stay buttons of their own.
- `mui.image` `cover` fills its place and cuts what does not fit.
- `mui.grid` with `minWidth` and `even` keeps every child as wide as the others, a last row left short. Use it for cards; without `even` a last lonely child takes the whole row, which suits charts.
- **Cards in a row of a `mui.grid` are as tall as each other** (forge 099-138): a `mui.card` alone in its place, or alone in a `mui.box` there, fills the row's height, and its `actions` sit at the bottom. The grid tells it through `ui/placeContext.ts`; a stack in the place, or a card's own content, ends it. Nothing is to be set, and `sx` cannot set a height.
- **A `mui.number` is at least as wide as its label** (forge 099-147), up to 280 px. A browser sizes a number field by its `max`, which cut the label off. A label too long for that stays above the field when it is empty.
- `mui.list` and a text `mui.button` take `flush`: their rows or label start where the text above them does, in place of after their own padding. Use it for a list or a link under a card's title.
- `mui.button` `plain` writes its label as it is, not in capitals, for a name that opens what it names; with `size` `large` it is as big as a heading.

## Changed in forge 81a-2: quiet text

`doc.richText` takes `quiet`, for a page that is about the text and not about the document: the comments panel shows only while there is a comment or a suggestion in it, and a `disabled` quiet text is drawn alone, without the status bar. The writing app's scene and its read-through use it.

## Changed in forge 81b-1
`graph.canvas` has a third `mode`, `map`: a picture of things and the lines between them, to look at and not to edit. Nodes are rounded labels (`strong` marks the one it is about), edges are straight with their `label`, `dashed` when asked, and nothing can be connected or deleted; a double-click sends `open {id}`. The server lays the nodes out; dragging one moves it only in that browser.

## Changed in forge 73b-1: a recording's player

`mui.audio {src, label}` plays a sound with the browser's own controls, from a path on this server (a record file's) or an https address, as `mui.image` shows a picture.

## Changed in forge 7r-1: Focus field puts text in

*Focus field* (`ui.focus`) takes an optional `insert`: text put where the person's cursor is in the record's `doc.markdown` editor (at the end when they never put it there), with the cursor after it, such as a field chosen from a menu or a template's text. A block of several lines gets a line of its own. The browser writes it through the open room, as typing does; a `record.update` of a markdown field somebody has open loses to the room, so never put text into an open draft that way. The rules are `insertion` in `src/ui/focusField.ts`.

## Changed in forge 73b-3

`mui.textField` with `multiline` takes `maxRows`, the lines it grows to before it scrolls. Without it a field grows with its text, so a pasted list of hundreds of lines pushes the buttons under it off the page.

## Changed in forge 55g-2: an editable grid

- **`mui.editableGrid`** (`renderers/mui/grid/`): rows typed straight into cells. Tab goes to the next cell, Enter to the row below (adding one after the last), the arrows between rows; cells copied from a spreadsheet are pasted across rows and columns, `$1,240.50` becoming `1240.50`. A click in a number selects it, so typing replaces it; a second click puts the caret in it. The browser holds the rows and sends `change {rows}` a moment after typing stops or when the cell is left: keep them in the page's state and bind `rows` to it. A `readOnly` column is worked out by the page and follows the server's answer without disturbing what is being typed. A select option's `fill` sets other cells of the row. Rows have ids of their own, `newRow` is what one starts with, `maxRows` is said when pasted rows pass it, and `problems` shows what is wrong under a row. On a phone each row is a card. The logic without React is `gridRows.ts`, tested by `yarn test`. It is for lines a page keeps; records themselves are `record.form` or `mui.table`.
- A table column's `format` may be **`amount`**: money with its cents, where `money` rounds 1,000 and more.

## Changed in forge 7r-3: rows chosen by checkboxes

`mui.table` with `selection: multiple` has a checkbox on each row and one in the header for every row shown, each change sending `select {selected}` with all the chosen keys. A click on a row no longer chooses it, so a cell may be edited and a double click still opens the row. On a phone each card has its checkbox and a tap opens it.

## Changed in forge 55h-1: files on a page

- **`mui.fileDrop`** (`renderers/mui/files/`) takes files for a page to do something with, such as receipts to be read: dropped, chosen or, with `camera` on a phone, photographed. Each is uploaded for `entity`'s file fields and sent on its own with `upload {file}`. The browser shows only what is under way or failed; what became of a file is the page's to show. A photo is drawn again at most 2560 px large, which also drops where it was taken.
- **`mui.fileView`** shows a record's file beside a form: a picture that opens larger, a PDF in the browser's own reader (on a phone, or when `small`, a button), or a text. It uses the records' file route, so only a reader of the record sees it.
- For one file field of a saved record there is still `record.fieldEditor`.

## Changed in forge 81b-5: a map to draw on

`map.canvas` (`frontend/common/src/ui/renderers/mui/map/`, its rules in `mapLogic.ts`) shows a map the server drew (`svg`) with its places, lines and names to take hold of. With `editable` it has a row of tools (move places; raise land, cut in the sea, hills, flat ground, woods; rivers, roads, borders; names of regions; measure and set the scale; mark parts to keep), each gesture sent as one `edit {edits}` for a command to keep, and shown at once until the picture that has it comes. `put` names a place the next press puts on it, `path` and `stops` draw a journey, and `download` saves it as SVG or PNG in the browser. It keeps nothing: bind it to a live query, as `story.atlas` is in the Manuscript app.

## Changed in forge 81c-1

- `mui.select` shows the label of an option whose value is empty (*None*), where the field looked unfilled.
- `doc.richText` takes `page` and `ai`: the page it shows, for links to open it at their words (`reveal.ts`), and `ai: false` for a text closed to AI, which offers none of the selection's AI actions.

## Changed in forge 81d-2: a book preview, and files to download

- **`book.preview`** (`url`, `version`, `device`, `height`, `title`) shows an EPUB reader's pages in a frame of a phone, a tablet or a computer; a new `version` draws it again at the reader's place.
- **`mui.fileView`** offers *Download*, by the file's name, for a kind of file no browser shows, where it said *Open*.
- `mui.icon` knows `tablet`, `computer` and `image`.

## Changed in forge 81n-2: a book's card

**`chat.book`** (`book`, a `nexusBook`'s id, with what its card says) draws a shared book in a message, and opens the reader over the workbench, or in a tab of its own in the guest client.

## Changed in forge 82g-3: a page's look, and queries a reader may lack

- **`theme.pageLook`** (`look`, `value`, `from`, `label`, `disabled`; `change {theme, from}`) is how something a customer sees looks: a button that opens its colours, each with whether it can be read and a fix, its font and corners, and *Use a theme you made*. Keep both values `change` sends. When the theme has changed since the copy, it offers the new colours (`Themes.md` › *Themes on public pages*).
- **A prefab query with `optional: true`** reads as nothing when the viewer is refused it, where a refusal fails the whole prefab. Use it for what only enriches a page: another app's records, which a person may have no role to read. Any other failure still shows.

## Changed in forge 81n-3: rows of any height

- **`mui.virtualList`** takes **`tall`**: rows whose heights differ by much, such as posts with a card in them, are measured, and `rowHeight` is only the first guess. Without it a row taller than `rowHeight` is cut off.
- **`chat.book`** takes `adult` (the book is marked as for adults: no cover, and a question before it opens, remembered in the browser for that book) and `mine` (the viewer is its author), and sends `author` and `takeBack`.

## Changed in forge 81a-2: to write with nothing else on the screen

- **`mui.dialog`** takes **`fullScreen`**: the whole window, in the page's own background.
- **`doc.richText`** takes **`keepPlace`** (the browser remembers where the caret and the scroll were in each document, and goes back there), **`pick`** (a read-only text whose paragraphs can be pressed: it sends `pick {block}` with the paragraph's number and its first words) and **`bare`** (with `toolbar` false: only the text, larger, and its word count).

## Changed in forge 74c-1: files as they are, and words typed last

- **`mui.fileDrop` takes `original`**: a photo is sent as it is, not drawn again smaller, for files somebody sells. Large files go up in pieces and show how far they are ([Records.md](Records.md) › *Changed in forge 74c-1*).
- **`mui.textField` with `debounce` sends what was typed at once when the field is left or Enter is pressed.** Before, a button pressed within the debounce time ran before the words arrived, so it saved without them. A handler still reads the page's state.

## Changed in forge 74g-3: the corner of a page

`mui.corner` keeps its children in the lower right corner of the tab, over the page and in place while it scrolls: a mark that says where somebody is, or a button that must always be at hand. `label` is what it is to a screen reader. On a phone it stands above the app's bottom bar. A page has one, and leaves room at its end so that nothing stays hidden behind it; in a preview, where there is no tab, it is drawn in place. It is drawn into an element of `AppHost` (`UiHost.corner`), beside what scrolls, so a renderer never positions anything against the window.

## Changed in forge 74g-3: what is asked while a session opens

The browser has a session's tree a moment before the server has finished opening it. What came in that moment (an event, a new form factor, a close) was refused with `session_not_open`, or passed over: a link to a page, such as `/workbench?app=storeapp&route=/products` or one in a notification, sometimes left the page seen last, in every app, and more often on a busy server. It now waits for the session and runs in its order (`uihandlers/Live.go`). A session whose connection ends while it opens is closed. `TestAskedAsItOpens`, `TestEndsAsItOpens`.

**Since forge 099-133** a close that waits is dropped when the same session is opened again before it was open. A panel in another app's page (`app.panels`) opens, closes and opens its session as it is first drawn, and the waiting close ended the second one, so the first press in the panel did nothing. `TestOpenedAgainAsItOpens`.

## Changed in forge 7s-3: a list's rows have a menu

- **`mui.virtualList` takes `menu`**, the same entries for every row, opened by a right-click, the menu key on the focused row, or a long press. It sends `action {id, action, selected, next}`: `selected` is the whole selection when the row is part of it, else that row alone, and the selection stays as it is. The menu closes when its row leaves the list. It is `mui.list`'s menu (`itemMenu.tsx`).
- **`select` and `action` give `next`**, the row to go to once the chosen ones have left the list: the one below, else the one above, else empty. A page that moves or archives rows selects it.
- **`mui.textField` and `mui.list` take `autoFocus`**, for the first field of a dialog and for a list to choose from: the cursor is in the list's search, Enter takes what was found first, and the down arrow goes into the list.
- **A shift-click and a double click no longer mark the text of `mui.virtualList`'s and `mui.virtualGrid`'s rows** (forge 099-081): the browser's own text selection is refused for them, and the list keeps the focus its keys need. Text in a field of a row can still be marked.
- **The focus after an item's menu** goes back to where it was only when nothing took it meanwhile, so a dialog the menu opened keeps the cursor in its first field.

## Changed in forge 7s-5: rows dragged onto an item of another list

- **`mui.virtualList` takes `dragAs`**, a word for what its rows are, and `dragBy`, a field whose value is added to it row by row: `mail` by `account` makes a row `mail:<account>`. A row can then be dragged, the whole selection with it when it is part of it, with `dragNoun`'s words under the pointer (*3 conversations*).
- **An item of `mui.list` takes them with `accepts`**, the same word. It is outlined under them, and a drop sends `drop {id, dropped, next}`; the list they come from gets `taken {ids, next}`, to go to the next row. Rows of several words dragged together are taken by nothing. A row of the selection outside the list's window has no word yet, so what handles `drop` checks the rows, as it checks anything a person sends.
- **The two lists are on one page.** What is carried is kept in the page (`components/order/carry.ts`); the browser's drag holds the word alone, since any page a drag passes over can read it.
- **Not on a phone**, where a drag scrolls: offer the same in the rows' `menu`. `mui.list`'s own dragging into another order (`drag`) works beside it.

## Changed in forge 68w-4: smaller actions

**`mui.actions` takes `size`**: `small` draws the row with `0.75rem` words and `1rem` icons, for actions repeated under every item of a list, such as each message's. Its buttons stay 24 px high or more. On a phone nothing changes: the sheet keeps its touch targets.

## Changed in forge 099-083: pasted formatting, and a page that closes its tab

- **Pasted text keeps its formatting** in `chat.composer` and `chat.textField`, plain box and formatting editor alike: the clipboard's HTML becomes the Markdown a message is written in (`components/markdown/pastedHtml.ts`): headings, bold, italics, links, lists, tables, quotes and code. HTML that adds nothing, such as code copied from an editor, is pasted as plain text, and so is anything inside a code block. Pictures are left out.
- **`chat.textField` with `rows`** has a *Text style* menu, *Text* and *Heading 1* to *3*, and grows to 60% of the window before it scrolls.
- **`chat.textField` takes `from`**, a rich-text document to begin from. Once something is typed it is not read again, so clearing the field does not bring it back.
- **`mui.box` takes `upTo`**, a percentage: as tall as its content up to that share of its parent, then it scrolls.
- **`mui.textField` with `debounce`** knows its own words when they come back from the server, and no longer replaces newer typing with them. Bind such a field's `value` with an expression (`=state.subject`): a plain `state.subject` binding shows the server's value alone, so typing is lost until it returns.
- ***Close tab*** (`ui.closeTab`) closes the tab the page is open in, never an app's main tab. It does not ask. Open what should be in front before it.

## Changed in forge 099-071: each window has its own session

A person with the same workspace in two windows ran one session in both, since the workspace keeps the tab's id: the newer window took it and the older one's presses were never answered. In every app.

- **A session is a window's.** Its id is the tab's id and the window's tag (`ui/windowTag.ts`, in `sessionStorage`), so a reload or a lost connection resumes it, and another window runs its own. Pages, other apps' panels and the guest client's channels all get it from `UiSession`.
- **A window begins where the tab was last used.** `ui.open` also carries `tab`, the id the windows share. After each event the view state is stored under it too, and a session with no record of its own begins from that one: an app open on a laptop opens on a phone at the same page, and from there each goes its own way. A tab closed for good forgets both records.
- **A session taken by another connection says so.** A duplicated browser tab starts with a copy of its original's tag, so it opens the same session. The original gets `ui.error` `session_moved`, takes a new tag and goes on in a session of its own, where it was. What is asked of a session that was taken is refused (`session_not_open`), never ignored.
- **A page loaded before the upgrade** still shares its session until it is reloaded; it now shows *This page is open in another window*, and its next press takes the session back.
- Each process knows only its own sessions, so with several a duplicated tab's original is not told; both then run, each answering its own window, and share the stored record until one reloads.

`TestTwoWindowsOfOnePerson` and `TestADuplicatedWindow` (`ui/livetest`), `windowTag.test.ts`, and forge's walk `documentation/walks/099-071.cjs`.

## Changed in forge 099-084: what pasting still lost

`pastedHtml.ts` reads four more shapes of copied text:

- **Two line breaks in a row** begin a new paragraph. A message has no empty line inside a paragraph, so the whole paragraph's bold and links used to be dropped.
- **Text shown with its line ends** (`white-space: pre-wrap`, `pre-line` and the like, as in many chats) keeps them; they used to become spaces.
- **Code whose lines are elements of their own** keeps its lines, whether or not a line end is written between them.
- **Word's lists**, paragraphs marked `mso-list` with their bullet or number as text, become lists, a deeper level inside the item before it. Letters and Roman numerals become numbers, which are all Markdown has.

## Changed in forge 099-085

A `mui.table` `actions` column with `menu` draws its actions behind one ⋮ on each row, kept at the right edge of a table wider than its place, and in the corner of a card on a phone. Use it for more than one action; the starter's Record table has it as `actionsMenu`.

## Changed in forge 099-086

- **A field with the format `url`** (`Records.md`) has, in `record.fieldEditor` and `record.form`, a button that opens it in a new tab, there also when the field is read-only; `record.fieldValue` and a table's cell show it as a link. Its address is `webAddress(value)` (`components/markdown/links.ts`): http and https alone, `https://` put before a bare `acme.com/about`, nothing for anything else.
- **`record.form` takes `columns`**, the most columns its fields are laid out in. It measures its own width, so a phone or a narrow tab gets fewer, and long text takes the whole width.

## Changed in forge 099-088

`mui.tabs` takes `keep`: a tab shown once stays, hidden, while another is shown, so what somebody typed in a form there and did not save is not lost. Set it whenever a tab holds a form; without it, only the chosen tab's content exists in the browser.

## Changed in forge 81e-3

`mui.menu` takes `title`: the tooltip and accessible name of a menu that shows only an icon (a ⋮ on a card), so that several on one page can be told apart (*More for The Weir*).

## Changed in forge 099-091: a document reads as it was written

- **`doc.richText` given a `value`** (a post, a lesson, a committed version) is drawn with the editor's own content styles, `contentSx` in `editors/richtext/contentSx.ts`. Before, it had none and fell back on the page's `h1` and `h2` from `index.css`. Change how a document's content looks there, never in one of the two views.
- **The first block alone goes without space above it** (`firstBlockIn`), in a document, a callout and a column. The rule was `:first-of-type`, which also took the space from the first heading of each level, wherever it was.
- **A heading in `chat.text`** and in the message editor stands 1.1 of its own size from what it follows, in place of the half line between paragraphs.

## Changed in forge 83a-2

For the Budget app, and for any page like it:

- **`mui.yearCalendar`** (new) is a year as twelve small months, for picking days rather than times. `days` marks them (`{date, kind, title}`, the kinds `taken`, `paid` and `offered` told apart by shape as well as colour, called what `words` says). A press or a drag over a run of days, even past a month's end, sends one `select {from, to, one, date}`; the arrow keys move and Shift takes a run. Without a `select` handler it is only shown.
- **`mui.chart`**: `x: "day"` or `"month"` places dates in time and writes them as the reader does; `step` draws what stays the same until it changes, such as a balance; `marks` points at moments of a line, those close together one above the other (forge 83e-1); `table` offers the same figures as a table, for whoever cannot read the drawing.
- **`mui.editableGrid`**: `fixed` rows are the page's: their cells are typed in, but none is added, removed or moved. **Rows that arrive are merged cell by cell** (`arrive` in `gridRows.ts`): a cell typed in since the last send keeps what was typed; one just sent keeps it until the page answers, for 2 seconds at most; everything else, another person's cell or row too, is taken as it comes. Before, any change by somebody else replaced the whole list and took letters with it. A new row takes the cursor at once, so nothing typed after Enter is lost.
- **`client.zone`**, beside `client.formFactor`, is the reader's time zone (an IANA name), for a page that must know which day it is for them before anything is saved. Read it in a prefab or with `Render.Client("zone")`; it is nothing when the browser did not say.

## Changed in forge 83b-1

- **`mui.metric`'s `amount` format** always shows the cents: what is in an account to the cent. `money` still leaves them out of a large figure.
- **`connection.form`'s `brief`**: a new connection asks only for what its `start` does not give, with one button that saves it and opens its sign-in; one that exists shows only its sign-in. `signedIn` carries the connection's `id`.

## Changed in forge 83b-3

`connection.form` draws a type whose sign-in is a code to paste (`Connectors.md` › *Built in forge 83b-3*) with a field and a link to where one is made, on the brief form of a new connection too. Why a sign-in was refused is said by whichever form shows that connection next, since a page often draws another as soon as the connection exists.

## Changed in forge 83b-2

An `editor` column of `mui.table` over a field with one choice (`enum`) shows its choices at the first press, where it took two; closing them without choosing leaves the value as it was.

## Changed in forge 099-094: locked fields in a form
`record.form` takes **`locked`**, the ids of fields it shows without letting them be changed, for a role that may change some fields of a record. The server's rules decide all the same (`Records.md` › *Changed in forge 099-094*).

## Built in forge 97c-1: pointing at a thing in an app

*Change this app*, in the ⋮ menu of an app's header, lets a person press anything in the app and be told what it is for. The page keeps its session, its state and what was typed; a press does nothing but tell.

- **`Src` in a running page.** While a session is inspected, each node carries the places it came from, innermost first, separated by a space: `<prefab>@<version>:<key path in its template>` (no version for a draft), then where the instance it belongs to was put, outwards, and `page:<route> <prefab>:` for an app's page, its route as the manifest writes it. An ordinary session sends none of it. A repeated row has its template's path, not its own key.
- **Asking.** The frame `ui.inspect {session, on}` begins and ends it; `ui.open` takes `inspect` so that a session opened again stays inspected. The service asks for `app.write` on the page's app each time (403 `access_denied`), and `ui.tree`'s `mayInspect` says whether the browser may offer it. It shows, never decides.
- **The menu.** The `app.menu` primitive draws ⋮ (guide anchor `app-menu`) with what the browser offers for an app, and nothing when that is nothing. A frame of your own puts it in its header, after the title, as `appFrame` does.
- **The pointing** is `startPointing` of `src/guides/pointer.ts`, shared with the Lesson editor's *Pick*: an outline on what is under the pointer, every press taken, Escape to end. `src/ui/inspect/drawn.ts` finds the node that drew an element through React's fragment references, so no wrapper is added and nothing is drawn anew when the mode begins or ends.
- **What stands beside the app** is the first `ui.inspector` contribution whose `app` the viewer can open: a component given `{app, name, places, label, n}`, beside the app on a desktop and a sheet on a phone. Without one, *Change this app* is not offered. Forge's is the Requirements board.

## Built in forge 97c-2: an app beside how it will be

`app.preview {app, branch, route?}` in a page that stands beside an application (an inspector's) shows one of the application's branches next to it, at the same page, following it as the person moves (`Subject.Route`). It is `<app>/preview@<branch>`, a **dry page**: it reads the same records, and nothing pressed in it is saved. Its graphs run in a dry run of the bus and in a sandbox, so a graph that would send, call a connector or enqueue a job does not (`uinodes.Deps.Bus`). Free text in it is shown and not joined, so nobody seems to write there. On a phone it covers the page.

The app menu (`app.menu`) gains *Your changes*, which opens the inspector with nothing pressed. An open tab is drawn on as it is when any application gets a new version: its editor's component is one per page (`editorKinds.ts`), where each version used to mount every open application's tab anew and close what stood beside it.

## Changed in forge 099-098: a saved file is not a conflict
`record.form` compares values without regard to the order of an object's keys (`same` in `renderers/record/fields.ts`). The server gives an uploaded file back with its keys in another order, and the form took its own save for somebody else's change and locked *Save*. `formMerge.test.ts`.

## Changed in forge 84c-3

- **`doc.file`** `{file: {space, volume, path}, highlight: {text, line}, height}` shows a PDF or Word file of a space's Library as the file viewer does, with contents, find and zoom, opened at `highlight` and marking it. It asks the Library's own routes, which check the reader's access each time. Event `select {text, context}` when words are selected, for a quote ([VolumeFiles.md](VolumeFiles.md#built-in-forge-84c-3-word-files-and-both-kinds-in-a-spaces-library)).

## Changed in forge 97h-1: dates in a list, and a field while it is typed in

- A `mui.list` item takes `date`, a day or an instant, and `dateLabel`, the word before it. The browser writes it as its reader writes dates, before `secondary`, or as the title when `primary` is left out. Never put a stored date into an item's text.
- A text field with a `debounce` keeps what is being typed when a value comes from the server meanwhile. What was typed goes up as before.

## Changed in forge 099-113: whether a page is seen
A session goes on while its tab is behind another, so logic that marks something read did so with nobody there. The browser now says so: `client.away` (`ui.open` and `ui.client`) is true while the page is out of sight or its window hidden or minimized (`useSeen(session, element)`, called by `AppHost`; a client that draws a session itself calls it too). A window covered by another program's still counts as seen.

- ***Page seen*** (`ui.seen`, output `seen`) reads it in a `prefab.logic` graph. It is no view state, so hiding a tab draws nothing again. A browser that says nothing is seen.
- ***On seen*** (`ui.onSeen`) runs in every mounted instance's logic when the page is looked at again.

`TestPageSeen` in `ui/prefabs`.

## Built in forge 099-123: Go on

A page's handler has 3 seconds, so work on a few thousand rows could not be done from a page that shows how far it is. ***Go on*** (`ui.goOn`, config `handler`, pin `payload`, in `ui.handler` graphs of a prefab) runs one of the instance's own handlers once this one is done, by itself.

- Each step is a run of its own with its own time; what it changed is drawn before the next one begins, and what the person clicks meanwhile, such as *Stop*, runs in between. So a step reads the page's state again rather than carrying it in `payload`.
- All steps belong to the request of the event that began them.
- It ends when the graph does not go on, when a step fails, when the instance or the page is closed, or after 2000 steps in a row (`ui/Later.go`). **Work that must be finished whatever happens to the page is a job.**
- On a design canvas or in a preview nothing goes on. `forge.test` does one step and gives the next in `goesOn`.

Forge's `csvImport` is the example. Test: `TestAHandlerGoesOn` in `ui/prefabs`.

## Changed in forge 099-130: a button under a field of a form
`record.form` takes **`fieldActions [{field, label, saveLabel?, icon?}]`**, a button under a field for something to do with what was written there. It sends **`fieldAction {field, text}`**, `text` being what is selected in the field, else the lines just added, else its last paragraph (`renderers/record/fieldWords.ts`). While the field has unsaved words the button reads `saveLabel` and sends `save` for that field first, alone. Forge's CRM uses it under a contact's Notes.

## Changed in forge 099-146: a saved amount is not a conflict
`record.form` knows its own save however the server writes an amount: `12000` is kept as `12000.00`, which it took for a change made in another window and locked *Save*. `holds` in `renderers/record/formMerge.ts` leaves out the zeros that say nothing, comparing digits as text. `formMerge.test.ts`.

## Changed in forge 63c-3: a phone call on a page

**`voice.line`** is a browser window's end of a phone call: the microphone, how long they have talked and *Mute*. Its props and events are in [Voice.md](Voice.md).

## `graph.canvas` for steps with several ways out (forge 50c)
- It gained, for every page that uses it: a node's `icon`, `subtitle`, `tone` (primary, success, error, warning, info), `badge`, `problem` and `fixed` (it cannot be deleted); ways out as `{id, label, tone}`; a line's `tone`; `readOnly`, `selected` (the page selects), `minimap`, `tall` (as high as the window leaves, with a frame); and the events `moved` (every node one drag moved), `add` (a + on a way out nothing follows, a + on a line, or a line let go over nothing, with its place), `arrange` and `undo` (Ctrl+Z on the canvas). Deleting a node no longer names its own lines.
- It opens showing the whole graph. A `tall` one never opens smaller than half size: a wide workflow then starts at its first step, or at the step that was selected. When settings open beside it, the selected step stays in view.
- `readable` opens it no smaller than half size in a canvas of a fixed `height`, as `tall` does.
- A selection is told to others also on pages whose own list of who is there joins the same object.

## Changed in forge 099-151: a link in a document opens once
A document that nobody may type in (a post's article, a lesson, a page being read, a Word file) is ordinary text to the browser, which followed a pressed link itself, in place of Axiom, beside the tab the document opened for it. `editors/richtext/linkPress.ts` (`LinkPress`, one of `baseExtensions`) keeps the browser from following any link in a document; the view that draws it opens the link. So **a view made with `baseExtensions` must open its links itself**, by `pressedLink(event.target)` in `handleClick` and, where it is read-only, `enteredLink(event)` in a `click` handler for Enter. `linkPress.test.ts`, and forge's walk `documentation/walks/099-151.cjs`.

## Changed in forge 60f-1: a time something is due
`time.stamp` takes `soonColor`, its color in the hour before the instant, and `pastColor`, its color from then on. It changes them by itself each minute, as a relative time changes its words, so no page is drawn again for it.

## Changed in forge 099-160: growing without scrolling
`mui.stack` and `mui.box` take `scrolls: false` with `grow`: it takes the rest of the row or column but leaves the scrolling to what is round it. Use it round a `doc.richText` in a page that scrolls as a whole. A box that could scroll, even one that never does, is what the editor's pinned toolbar would be pinned in, so the bar would go out of sight with the page.

## Changed in forge 77i: how long something has been quiet
`time.stamp` takes `quietAfter`, in minutes: once that long has passed since `value`, when something last moved, it reads *Quiet for 45 minutes* in `quietColor`. It changes by itself each minute. Leave `quietAfter` out while nothing is expected to move. `mui.image` with a `height` and no `cover` now keeps the picture's proportions in its box; a wide one was stretched.

## Changed in forge 099-169: a table's rows put in another order
`mui.table` takes `reorder`, for rows that have an order of their own, such as by a rank field. Each row, and each card on a phone, gets a handle to drag it by. Pressed, the handle offers *Move up* and *Move down*, and Alt+Up and Alt+Down on it do the same. The table sends `move {id, after, before}`, the keys of the rows it is now between, as `mui.list` does, and keeps the row there for up to five seconds until the rows come back in the new order. There is no handle while `sort` is set or a search is on. Read the rows sorted by their rank, and send a command that moves the record.
