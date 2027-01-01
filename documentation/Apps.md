# Apps

Applications built from blueprints: a **manifest** of pages, navigation, editor kinds, entity types, commands, queries, roles, settings and triggers, edited by several people at once, then published, installed into a tenant and run in the workbench. Built as Forge's iteration 5 ([forge 005-Applications.md](../../forge/documentation/plans/archive/005-Applications.md)), one part per slice. What remains is in the parts' TODOs in Forge's plans; part 5g, the Tasks app, is Forge's ([forge TasksApp.md](../../forge/documentation/TasksApp.md)).

## Built in slice 31
Forge's part 5a ([forge 005a-AppDrafts.md](../../forge/documentation/plans/archive/005a-AppDrafts.md)): what an app is, as a draft edited by commands. Nothing is published, installed or run yet.

### The manifest
`apps.Manifest` (`apps/Manifest.go`):
```json
{ "id": "tasks", "name": "Tasks", "icon": "checklist", "description": "...",
  "home": "/mine", "frame": "",
  "pages":   [ { "route": "/mine", "prefab": "myTasks", "title": "My tasks" },
               { "route": "/task/:id", "prefab": "taskDetail" } ],
  "nav":     [ { "title": "My tasks", "route": "/mine", "icon": "person" } ],
  "editorKinds": [ { "kind": "task", "page": "/task/:id", "title": "{record.title}",
                     "subject": { "type": "task", "label": "{record.title}" } } ],
  "entities": [ "task" ],
  "commands": [ { "type": "task.reassign", "graph": "cmd-task-reassign", "action": "entity:task.update" } ],
  "queries":  [ { "name": "myTasks", "graph": "qry-myTasks" } ],
  "roles":    [ { "id": "manager", "actions": [ "entity:task.*" ] },
                { "id": "member", "actions": [ "entity:task.read" ],
                  "rowRules": { "task": "record.assignee == principal.user" } } ],
  "settings": { "schema": { "type": "object", "properties": { "defaultDueDays": { "type": "integer" } } },
                "defaults": { "defaultDueDays": 7 } },
  "triggers": [ { "id": "taskDone", "title": "A task is done" } ],
  "requires": { "primitives": [ "mui" ], "apps": [] },
  "version": 0 }
```
- **Parts stay where they live.** Prefabs (`ui`), graphs (`cognition`) and entity types (`records`) are edited by their own commands, with the owner `app:<appId>` (`apps.Owner`). The manifest names them by id.
- **Ownership** (forge 05a question 2): a part may be the app's own, the tenant's (a tenant-library prefab, an entity type with owner `tenant` or none, a graph with no app owner), or another app's, which needs that app in `requires.apps`.
- **Frame** is `prefab.<id>`, or empty for the default frame (built in 5d). **Home** is a page's route without params, or empty for the first page.

`apps.CheckManifest(manifest, env)` (`apps/Check.go`) reports every problem at a path such as `pages[/mine].prefab` or `roles[member].rowRules.task`, each with a fix a model can act on. `apps.Env` gives the tenant's prefabs, graphs and entity types (draft, else published; graphs also built-in) and the primitive catalog; `manifests.Env` builds it from the projections. It checks:
- the id and name; the frame's prefab;
- **pages**: routes start with `/`, their segments are tokens or `:param`, unique; the prefab exists; each route param is a prop of the prefab, and every required prop without a default is a route param (`apps.RouteParams`);
- **home and nav** name a page's route without params; nav items have titles;
- **editor kinds**: unique tokens (not `main`, the app's own tab), on a page's route, with a title;
- **entities**: exist, are not deleted, listed once;
- **commands and queries**: unique dotted names (`apps.ValidName`); the graph exists, is a `command` or `data.query` graph, and its spec defines that command type or query name; an action, when given, is `<resource>.<action>`;
- **roles**: unique ids; actions shaped `<resource>.<action>` (`entity:task.*`); row rules only for entity types the app uses, compiled with `records.CompileRule`;
- **settings**: a schema of `type: object`, the defaults fitting it (`tools.CheckArgs`);
- **triggers**: unique ids; **requires**: primitives are component ids or families (`mui` covers `mui.*`), apps are tokens other than the app itself;
- the owner of every part it names.

### Backend
- **Drafts** (`apps/manifests`, following prefab drafts; forge 05a question 1): an aggregate on the `def` stream, target type `app`, folded into the `apps.app` projection (`manifests.Draft {manifest, rev, createdBy, updatedBy, updatedAt}`). **Every command applies its events to a copy of the draft and runs `apps.CheckManifest`**, rejecting with problems at `manifest.<path>`, so no draft holds a problem.
- **Commands** (`app.write`):
  - `app.create {name, icon?, description?}`: the id is the target, or made from the name (*Tasks* is `tasks`, *My tasks* `myTasks`, then `_2`).
  - `app.setInfo {name?, icon?, description?, home?, frame?, requires?}` (`requires` replaced whole); `app.setNav {nav}` (replaced whole, in order); `app.setSettingsSchema {schema, defaults?}`.
  - **Keyed lists** (forge 05a question 4), each item named by its key: pages by `route`, editor kinds by `kind`, commands by `type`, queries by `name`, roles by `id`, triggers by `id`. Each has `app.add<Item>` (the item's fields, `index?`), `app.update<Item>` (the key, the fields to change, `rename?`) and `app.remove<Item>` (the key): `app.addPage`, `app.updatePage`, `app.removePage`, `app.addEditorKind`, … `app.removeTrigger`. Entity types are `app.addEntity {entity}` and `app.removeEntity {entity}`. Events are `<item>Added {item, index}`, `<item>Updated {key, patch}` and `<item>Removed {key}` (`manifests.Lists`).
  - **An update is a merge**: the fields given are a JSON merge patch on the item (`manifests.Merge`, RFC 7386): a field given is set, `null` clears it, an object such as `rowRules` merges per key, a list such as `actions` is replaced. The decision drops fields that would not change, and an update that changes nothing commits nothing. So two authors on different items never clash, and two on different fields of one item both land, the bus deciding again on a conflict.
  - **Renaming a page's route** follows it in `home`, the nav and the editor kinds' pages, in the same event. Other renames are only of the item; what names it must change first.
- **Each command's tool reports** `{rev, problems, keys}`, `keys` being every list's item keys, so a model sees what is there (`manifests.Report`).
- **Queries** (`app.read`):
  - `app.describe {id}`: `{manifest, rev, createdBy, updatedBy, updatedAt, parts}` (`manifests.View`). `parts` are the prefabs, graphs and entity types the manifest names, then those the app owns without naming, each `{type, id, name, kind, owner, rev, published, changed, named, owned, builtin, missing}`. It watches the parts' draft projections as well as the app's, so renaming a page's prefab reaches its subscribers. Only the app's own changes send `reached` when nothing it shows changed.
  - `app.list {search?}`: summaries keyed `app.<id>`: `{id, name, icon, description, rev, pages, updatedAt}`. Who is editing an app is presence on `app.<id>`.
- **The tenant database** (forge 05a question 1): the follower `fol_apps_apps` (`manifests.Follow`, started by `app.create` before its event commits and by `app.list`) keeps `apps_apps` (`apps.AppRow`: tenant, app id, name, icon, description, who made it) in step with `created` and `infoSet` events. The manifest itself stays in KV; versions and installs (5b) will refer to the row. `apps.Models()` are migrated by `serve`.
- **Access** (forge 05a question 3): the resource type `app` (`apps.ContributeAccess`, *App definitions*) with `read`, `write` and `publish` (class write) and `install` (class admin), on `tenant:<id>/app:<appId>` (`apps.Resource`); `app.create` checks `app.write` on the tenant.
- **Tools**: every `app.*` command is a tool (`livetools`); `apptools.Contribute` (`apps/tools`) adds `app.describe` and `app.list`.
- **Wiring**: `serve.go`, in Foundation and in Forge, contributes `apps.ContributeAccess` with the other resource types, and `manifests` and `apptools` after the prefabs and before `livetools`.

### Browser
`src/services/Apps.ts` declares the manifest's types (`AppManifest`, `AppView` for `useQuery<AppView>('app.describe', {id})`, `AppSummary` for `app.list`). There is no REST client yet: drafts are read and changed on the live connection. Forge's Applications editor (part 5f) is the first user.

### Decisions
Made while building:
1. **The manifest and its check are in `apps`, the drafts in `apps/manifests`**, as entity types are in `records` and `records/entities`.
2. **Entity types have their own ops**, `app.addEntity` and `app.removeEntity`; the plan listed none.
3. **Update arguments are flat**: the item's key, the fields to change and `rename`, rather than a nested patch, so a model writes `{"id": "member", "title": "Member"}`. Underneath it is a merge patch on the item's JSON, which keeps one generic implementation for every list.
4. **A command's or query's graph must define the name the manifest gives it.** A `command` graph's id is fixed by its spec (`cmd-<type>`), and a published one is already a command of the tenant (`bus.Resolve`), so the manifest's `type` and the graph's `spec.command` must agree; likewise `qry-<name>`. How an app's command types are kept apart from other apps' is forge 05b question 3.
5. **Route params must be the prefab's props**, and the prefab's required props without a default must come from the route, so every page can render from its URL alone.
6. **Primitives in `requires` are component ids or families, without versions**: components carry none yet.
7. **Actions are checked only for their shape** (`<resource>.<action>`, with `*`). What `entity:task.update` grants is forge 05c's.
8. **`app.describe` follows its parts**, by watching the prefab, graph and entity type drafts of the tenant, so the Applications editor's lists stay current. It recomputes on any part's change and sends only real changes.
9. **The tenant database keeps the app's identity, not its draft.** The draft is in KV like prefab and entity type drafts; the published manifest will be copied with its version (5b).
10. **Problem paths name list items by key in brackets** (`commands[task.reassign].graph`), since routes hold `/` and command types `.`.

### Verification of slice 31
- `go test ./features/apps/...` (also with `-race`, three runs in a row), against embedded NATS and SQLite:
  - the Tasks manifest built by commands alone (its id from its name; an entity type, three pages, nav, home, an editor kind, a command, a query, two roles with one put first by `index`, settings with defaults, a trigger); a second subscriber to `app.describe` sees each change as it lands, and the rename of a page's prefab; `parts` lists the named parts and an owned graph the manifest does not name; merged role updates (a title, then clearing a row rule); an unchanged update commits nothing; renaming `/mine` follows it in home and nav, and `/task/:id` in the editor kind; removes; the app's row reaches `apps_apps` with its later icon;
  - two authors, five rounds at once, one adding a page while the other edits a role: both land each time; two edits of different fields of one role both land;
  - refusals with paths: a missing prefab, a duplicate route, a route not starting with `/`, a param the prefab lacks, a required prop the route does not give, another app's prefab and entity type without `requires`, nav to a missing route and to a route with params, removing the home page, a missing frame, an unknown primitive, a duplicate editor kind and one on a missing page, a graph of the wrong kind, a missing graph, a graph defining another command, a malformed action, a row rule for an entity the app does not use and one that does not compile, removing an entity a rule uses, defaults that do not fit the schema, a rename onto a taken route, an app requiring itself, a command on no app; none changes the draft; requiring the CRM then lets the app use its parts;
  - the tools a chat model gets (`app.create` without a target, `app.addEntity`, `app.addPage` with its report of keys, `app.describe`, `app.list`), run directly in Go, and every `app.*` command's example fitting its own schema.
- `go test` of `ui/prefabs`, `records/entities` and `live/...` still pass; Foundation's `serve` vets, Forge's builds, and the common frontend type-checks.
- Forge's server, run fresh: the extensions list the 24 `app.*` commands, `app.describe` and `app.list`; over the live socket, `app.create {name: "Smoke app"}` is acked as `smokeApp`, a subscription to `app.describe` takes its snapshot, a page on a missing prefab is refused with `manifest.pages[/x].prefab` and its fix, `app.setInfo` reaches the subscriber as a change, and `apps_apps` holds the row with the new description.

### Decisions to review after seeing it
In the Applications editor (forge 5f):
- Decision 3 (flat update arguments) and the merge's rule that lists are replaced whole (a role's `actions`), once two authors edit one role's actions.
- Decision 8 (`app.describe` watching every part draft of the tenant): its cost with many prefabs and graphs.

## Built in slice 32
Forge's part 5b ([forge 005b-PublishInstall.md](../../forge/documentation/plans/archive/005b-PublishInstall.md)): an app's lifecycle after its draft. A published **version** pins every part, an **install** puts the version's commands and queries on the live core, and **upgrade** and **uninstall** change it in place. Roles and settings (5c) and running pages in the workbench (5d) are not built yet.

Answered before building (2026-11-07), each with its proposal: forge iteration question 5, a publish takes the draft at the rev its publisher last saw, the others are told, and their later changes stay for the next version; 5b question 1, an installed app follows no part: a part published again reaches users only by a new app version and an upgrade; 2, one install per app per tenant, upgraded in place; 3, an app's commands and queries are `<appId>.<name>` on the live core and `<name>` inside the app; 4, triggers are recorded at install and none runs until forge iteration 35.

### Publishing
- **`app.publish {rev}`** (`apps/manifests/Publish.go`, action `app.publish`) publishes the manifest **as it was at `rev`**: the draft's own when `rev` is its last, else its events folded again up to `rev` (`Projections.History`, an ordered read of one target's events). Changes made since stay in the draft. `app.describe` gives `published`, `publishedRev` and `changed` (rev ≠ publishedRev), which is how the other authors are told and see what the next version will take.
- **Every part must be published**, and is checked as published: an unpublished prefab, graph or entity type is refused first, plainly (`parts.prefab[myTasks]`, code `app_unpublished`); then `apps.CheckManifest` runs against the published versions only, and `ui.CheckPrefab` runs on every prefab the version renders (left by forge 4a: the instances in its pages), with problems at `parts.prefab[<id>].<path>`.
- **The version** (`apps.Version`) holds the manifest and the pins: `prefabs` (the published version of every prefab its pages and frame render, and of those they render in turn), `entities` (each entity type's version), and `graphs`, **copies** of its command and query graphs and of those its prefabs name: a graph keeps only its last published version, so the app keeps its own.
- **Stored** as its own target, type `appVersion`, id `apps.VersionID` (`tasks-v3`), its `published` event committed in one batch with the draft's `published {version, rev}`; the `apps.version` projection keeps every version (`manifests.GetVersion`), and the follower `apps.versions` copies each into `apps_versions` (`apps.VersionRow`). Publishing starts the projection before it commits, and `GetVersion` waits for it to settle when the draft names a version it has not folded yet (after a restart).
- **`app.versions {id}`** (`app.read`): `{published, publishedRev, rev, versions: [{version, rev, publishedBy, publishedAt}]}`, live.

### Installing
- **`apps/installs`**: an app's install is an aggregate on the `def` stream, target type `appInstall`, id the app's (once per tenant), folded into `apps.install` as `apps.Install {app, status, version, installedBy, installedAt, updatedBy, updatedAt}`, holding the **whole version** it runs, so every reader sees one version or the next. The follower `apps.installs` keeps `apps_installs` (`apps.InstallRow`).
- **Commands** (action `app.install` on `tenant:<id>/app:<appId>`):
  - `app.install {version?}` (the last when left out): refused when installed already, when the app has no such version, and when the tenant lacks what it **requires** (`apps.Missing`: a primitive not in the catalog, an app not installed), each named at `requires.primitives[<id>]` or `requires.apps[<id>]` (code `app_requires`).
  - `app.upgrade {version?}`: only to a newer version, checked the same way.
  - `app.uninstall {}`: the commands and queries leave the live core; records stay, and installing again finds them.
- **`app.installs {}`** (`app.read`): every install keyed `app.<appId>`, `{app, name, icon, description, status, usable, version, commands, queries, editorKinds, triggers, …}`, each command and query by its live name with its args' schema and action: what the Apps section (5d) and the chat read. `usable` (forge 88f) tells that the app is installed and the reader may use it, by the rule that decides who sees the app. A page that shows another app's records tests `usable`, never `status`: with groups, a person often has no role in an app their tenant has.

### The app's commands and queries
- **On the live core** (forge 05b question 3): `installs.CommandFor` and `installs.QueryFor` wrap `livenodes.CommandFor`/`QueryFor` as the bus's and the subscriptions' `Resolve`. `<appId>.<name>` of an installed app is its command or query, built from the pinned graph's spec.
- **A command decides by its pinned graph** (`livenodes.Decide` with `RunArgs.Graph`), reading the install again when it is decided: one decided after an upgrade runs the new version's graph, and one the new version removed is refused (`app_command_removed`). Once the upgrade is projected, the scoped name no longer resolves (404).
- **A query** runs its pinned graph (`livenodes.RunQuery` with a `QueryRun{Graph, Watch}`) and runs again when the install changes: a fresh **snapshot** when the query's graph is another version, and the subscription ends, with a message saying why, when the query is removed or the app uninstalled.
- **Graph ids** (`cognition.Kind.IDFor(spec, owner)`): a graph owned by `app:<appId>` may have the app's id in its own, `cmd-<appId>-<type>` and `qry-<appId>-<name>` (`cmd-tasks-task-reassign` defines `task.reassign`), so two apps can define one command type; the plain id stays allowed. A prefab of an app may declare a query whose graph has that id.
- **A manifest app's graphs are live only through its install**: a published command or query graph owned by an app that has a draft (`apps.app`) is not a command or query by itself. Apps written in Go (the demo app) keep theirs live.
- **Tools**: an installed app's commands are sent by the chat with `live.command` and its queries read with `live.query`; `app.installs` lists them with their schemas.

### Wiring
`serve.go`, in Foundation and in Forge: `installs.Contribute` after `manifests.Contribute`, `installs.Deps{Projections, DB, Nodes: liveNodeDeps}`, and the bus's and subscriptions' `Resolve` set to `installs.CommandFor`/`QueryFor` around the graph resolvers. `apps.Models()` adds `apps_versions` and `apps_installs`. The browser's types (`AppView.published|publishedRev|changed`, `AppVersions`, `InstalledApp`) are in `src/services/Apps.ts`.

### Decisions
Made while building:
1. **No `appservice`.** As in slice 31, the lifecycle is commands and queries: publishing and versions in `apps/manifests`, installs and the runtime in `apps/installs`.
2. **The version copies its graphs** and names its prefab and entity type versions: prefab and entity type versions are kept, graph versions are not.
3. **A version is its own target** committed in the publish's batch, so the draft's projection stays small and every version is one read.
4. **Publishing at an earlier rev folds the draft's events again** (`Projections.History`) rather than keeping old drafts.
5. **Parts must be published before the app.** The publish does not publish them: what a part's author has not published is not frozen into an app.
6. **The install holds its whole version**, read again by every decision and every query run.
7. **Commands read the install as projected.** A command sent in the milliseconds between an upgrade's ack and its projection may be decided by the old version.
8. **Upgrades go only forward**; after an uninstall, any version may be installed.
9. **The manifest command's `action`** (`entity:task.update`) is not checked yet: the bus checks the graph spec's action. What app actions grant is 5c's.
10. **No per-app tools**: tools are registered once for every tenant, so the chat uses `live.command` and `app.installs`.
11. **Install creates no entity buckets**: every record is in the one `records.record` projection, so there is nothing to create.
12. **Editor kinds are registered by being installed**: `app.installs` lists them; opening them is 5d.

### Not built yet (in forge 5c and 5d)
- Roles made at install and the installer granted *manager*; the settings section (5c).
- Pages rendering the pinned prefab versions, and graphs named by prefabs run from the version's copies; removed pages closing their tabs and open sessions reloading at their next event (5d, ★ in forge 05b).
- Triggers running: built in slice 45 ([Jobs.md](Jobs.md#triggers)).

### Verification of slice 32
- `go test ./features/apps/...` (also with `-race`, three runs in a row), against embedded NATS and SQLite, with the record nodes:
  - a publish before the parts are published names each one; a rev past the draft's is refused; published, the version pins the prefabs, the entity type and copies of the two graphs, and `app.versions` lists it;
  - before installing, neither `tasks.task.reassign` nor `task.reassign` is a command; installed, `app.installs` lists the scoped command and query, the editor kind and the trigger; `tasks.task.reassign` sets a record's assignee through its graph's *Update record*, and a subscription to `tasks.myTasks` takes its snapshot;
  - the graphs published again change nothing installed; after publishing and upgrading, the command is decided by the new graph and the open subscription takes a fresh snapshot under the new query; an upgrade that removes the command refuses it (404) and one that removes the query ends its subscription with that reason;
  - uninstall keeps the record; installing version 2 again runs its graph; `apps_versions` and `apps_installs` follow;
  - publishing at the rev seen while another author added a trigger: the version lacks it, the draft keeps it with `changed`; publishing at the last rev leaves nothing waiting;
  - requires: an app requiring an app not installed is refused at `requires.apps[tasks]`, then installs once it is; a primitive the server lacks is named by `apps.Missing`;
  - a command graph owned by a manifest app is not a command by itself, while one owned by a Go app is; `cmd-crm-task-reassign` owned by `app:tasks` is refused, naming `cmd-tasks-task-reassign`.
- `go test` of `live/...`, `cognition/...`, `ui/...` (Hello, prefabs) and `records/nodes` still pass; Foundation's `serve` vets, Forge's builds, Forge's starter tests pass, and the common frontend type-checks.
- Forge's server, run fresh, over the live socket: `app.install` of an app with no version is refused naming it; `app.create`, `app.publish {rev: 1}` and `app.install` straight after are acked (the first run found the version projection started only by the install's read, so the install missed the version; publishing now starts it).

### Decisions to review after seeing it
- In the Applications editor's Versions tab (forge 5f): the notice to other authors as `changed` and `publishedRev`, and a publish refused until every part is published.
- Decision 7, once two people use an app while it is upgraded.


## Built in slice 33
Forge's part 5c ([forge 005c-AppAccessSettings.md](../../forge/documentation/plans/archive/005c-AppAccessSettings.md)): an installed app's **roles** become custom roles of the tenant, its own entity types' records move under its path, its roles' row rules filter what each user reaches, and its **settings** become a configuration section read by pages and graphs. Running pages in the workbench (5d) is not built yet.

Answered before building (2026-11-07), each with its proposal: forge 05c question 1, install needs `app.install`, and the app's roles are made by the system holding only actions on the app's own resources; 2, an app's roles are read-only in the Role Editor and change with the manifest and an upgrade, their grants managed like any role's; 3, an installed manifest app's own entity types move under its path, the tenant's and Go apps' (the demo app) stay; 4, row rules per role, a user's rule being the `or` of their roles' rules, the type's own rule still applying to everyone; and 5, found while preparing the build, the tenant's *Editor*, *Viewer* and *Moderator* do not reach an installed app's records: its roles and the tenant's *Owner* and *Administrator* do.

### Roles
- **Actions** (`apps/Roles.go`): a role's or command's action is `entity:<id>.<read|create|update|delete|*>` on one of the app's **own** entity types (`apps.EntityAction`; a role may also name `entity:<id>.use`, `agent.use` on an agent type's records, since forge 7p-2); `apps.CheckManifest` refuses any other, an entity type the app does not use or does not own, and a command action of `*`. A role may be marked `installer: true` (at most one).
- **Custom roles at install** (`authz/AppRoles.go`): `CustomRole` gains `AppID`, `AppRole` (the manifest's id) and `Rules` (its row rules, JSON). `apps.AppRoles(version)` turns each role's actions into **scoped permissions**, `app:<appId>/entity:<id>/record.<action>`, which `authz.Role.HoldsOn` holds only on that path below the tenant, so an app role reaches nothing beyond its app. `Policy.SyncAppRoles(ctx, tenant, app, roles)` makes them what the version says, as the system (no `MayGrant`): new roles made, changed ones saved with a new revision, those gone removed with their grants; `Policy.RemoveAppRoles` removes them all.
- **The follower `apps.access`** (`installs/Access.go`, started with the installs follower) runs it: `installed` and `upgraded` sync the roles, `installed` grants the installer the installer's role (the marked one, else the first) on the tenant, and `uninstalled` removes the roles and their grants.
- **Granting** an app role works as any custom role's (`Policy.Grant`, the Share dialog): on the tenant, or on the app's path and below (`GrantableOn`); `MayGrant` checks each scoped permission on its own path, so only someone who holds it there may give it.
- **Read-only**: `authzservice` refuses `roles/save` and `roles/delete` of an app's role with 409 `app_role`; the DTO carries `app`, `appRole` and `rules`.

### Records under the app
- **Resource paths** (forge 05c question 3): `records.Resource(p, entity)` is `tenant:<id>/app:<appId>/entity:<id>` for a type the version lists in `Version.Owned` (its own types, recorded at publish) while the app is installed, else `tenant:<id>/records/entity:<id>`. It asks `records.SetPlacement(installs.Placement(...))`, which `serve.go` sets: a per-tenant watch of `apps.install` held in memory (`installs.cacheOf`), so no check reads the projection.
- **The fence** (question 5): `authz.ResourceType.Fence` (`record` has `app`): a grant above a segment of that kind (`app:tasks` below a grant on the tenant) reaches past it only through the Super Administrator, *Owner*, *Administrator* (`Role.CrossesFences`) and that app's own roles. Other types, and the tenant's own entity types, are unchanged.
- **The installed command's action**: an app command whose manifest names an action is checked as `record.<action>` on that entity type's path (`installs.actionOf`), in place of its graph spec's action; `app.installs` shows it.

### Row rules per role
- `authz.RowRules(ctx, p, action, resource, key)` collects the grants giving the action (fence and scope applied): unrestricted when one of them has no rule for the key (a role without one, or any other role, such as *Owner*), else every role's rule.
- `records.EntityType.RuleFor(ctx, p, action)` is the type's own rule `&&` (`or` of those rules), compiled and cached by source. Every place that ran `e.Rule(...)` now runs `RuleFor`: queries (`records.find`, `records.list`, `records.get`, expansions, aggregates, search), so live subscriptions send only allowed rows; record commands and the record nodes (the record before and after the change, as type rules); `records.query` and the other tools through `recordservice`. A *Member* with `rowRules: {task: "record.assignee == principal.user"}` reads and changes only their own tasks, and cannot give one away.

### Settings
- **Sections per tenant** (`config.SectionSources`, point `config.sectionSource`, declared in `serve.go`): a source gives a tenant's sections; `configservice` finds sections per principal (`config.SectionsFor`), lists them in `GET /config/sections`, resolves, validates and stores them like registered ones, and does not cache their resolved values.
- **An installed app's section** (`installs/Settings.go`): `app.<appId>` (`installs.Section`), the version's settings schema and defaults, title the app's name, category *Apps › <name>*, scopes tenant and user, gone at uninstall. `apps.CheckManifest` checks the schema parses as a section's (`config.ParseSchema`) and its defaults fit it.
- **`app.settings {app}`** (live query, `config.read`): the settings as the reader resolves them, secret fields left out, replaced whole when the section changes (`configservice.Watch`) or the install does.
- **In pages**: a prefab's `app.settings.<key>` binding, and `app.settings` in `=` expressions, read the page's app's settings (`ui.Page.App`): the session holds `app.settings` as `__app.settings`, so a changed setting re-renders what reads it.
- **In graphs**: the *App setting* node (`apps.setting`, config `{app, key?}`) gives a setting, or all of them, as the run's user sees them.

### Browser
- `Authz.ts`: `Role.app|appRole|rules`, `ResourceType.fence`, `Held.app|crossesFences`, `MeResponse.fences`; `permissions.ts`' `can` mirrors scoped permissions and the fence; `grantable` lets an app's role be granted on the tenant or within its app.
- The Role Editor lists **App roles** in their own group, read-only (*App tasks* chip, a table of each permission's entity type and row rule in place of the matrix, *Duplicate* disabled), with their **Grants** tab as for any role.
- Settings shows an app's section under *Apps* once loaded (the server's sections are read when Settings loads).
- `Apps.ts`: `AppRole.installer`.

### Wiring
`serve.go`, in Foundation and in Forge: `config.SectionSources` declared with the other points; `installs.Deps{…, Roles: policy, Config: configService}`; `records.SetPlacement(installs.Placement(...))`. `configimpl.New` and `authzimpl.New` make services apart from the singletons, for tests.

### Decisions
Made while building:
1. **Scoped permissions** (`<scope>/<type>.<action>`) rather than one grant per entity type: a role is granted once, on the tenant, and holds different actions on different entity types of its app.
2. **The fence is a resource type's** (`Fence: "app"` on `record`), not a rule of the Role Editor, so `authz` stays unaware of apps but for an app role's `App`.
3. **The installer's role is granted on the tenant**, so it shows with the member's other roles in Tenants and the Share dialog; an app role may also be granted on the app's path.
4. **Roles are kept by a follower** of the install events, as the system, after the install commits; a user may wait milliseconds for a new role's grant.
5. **A row rule applies to every action the role gives** on that type: a *Member* updating a task must leave it theirs.
6. **Placement follows the install as projected**, through an in-memory watch per tenant: for milliseconds after an install a check may use the tenant's path (as 5b's decision 7).
7. **Records go back to the tenant's path at uninstall**, where the tenant's roles reach them again; while installed, authors of the app who are only *Editors* reach its records through its roles.
8. **Sections from a source are not cached** by `configservice`, so an upgrade's schema and defaults show at once.
9. **`app.settings` is a held query**, not a value read at render, so a setting changed in Settings reaches open pages.
10. **Command actions name one action** (`entity:task.update`), since a command is checked for one.

### Verification of slice 33
- `go test ./features/apps/...` (also with `-race`, three runs in a row), against embedded NATS and SQLite, with a policy installed (`installs/access_test.go`): the Tasks app with *Manager* (`entity:task.*`) and *Member* (`entity:task.read`, `entity:task.update`, a rule on `task`) and a `defaultDueDays` setting, published and installed by the tenant's *Owner*:
  - refusals: an action that is not one (`entity:task.purge`) and a command action of `*`;
  - before install the records are at the tenant's path; after, at `tenant:1/app:tasks/entity:task`; the roles are custom roles with scoped permissions and the rule, the installer holds *Manager*, the Role Editor's list (`authzservice.Roles`) has them, and saving or deleting one is refused (`app_role`); the *Owner* may grant *Member* and an *Editor* may not;
  - a query: Alice and Bob (*Member*) each see their own task, Mia (*Manager*) and the *Owner* both, Eve (only *Editor*) is refused (403);
  - a command: Alice cannot change Bob's task (it is not there), take it with `tasks.task.reassign`, or give hers away (`row_rule`), and may rename her own; Eve cannot send the app's command (403, the manifest's action on the app's path);
  - a subscription: Alice's open `records.find` gains Bob's task when it is given to her and loses it when it goes back, and nothing else;
  - a chat tool: `records.query` gives Alice only her task;
  - settings: `app.tasks` is in `GET /config/sections`; a page of the app bound to `="Due in " + string(app.settings.defaultDueDays) + " days"` shows 7, then 3 after a tenant override; `app.settings` and the *App setting* node give 3;
  - an upgrade that takes `update` from *Member* changes the role in place and Alice can no longer update; uninstall removes both roles and every grant of them and the section, and puts the records back at the tenant's path, where Eve sees them.
- `go test ./features/authz` (`AppRoles_test.go`): scoped permissions, the fence for each built-in role and an app role granted on the tenant and on the app, `RowRules` restricted and lifted by a second role, `MayGrant`, a grant outside the app refused, sync changing a role in place and removing another with its grants, removal.
- Every Foundation backend package (`scripts/build.sh --test ./...`), Foundation's `serve` and Forge's vet, Forge's starter tests pass; the common frontend type-checks and the example and Axiom apps build and lint.
- Forge's server, run fresh, in the browser: over the live socket an entity type, an app with *Manager*, *Member* and a setting, published and installed; `GET /authz/roles` lists both roles with their scoped permissions and rule, `GET /authz/me` shows the installer's *Manager* grant and the `record` fence, `GET /config/sections` has `app.tasks`, and saving the role is refused with 409. The Role Editor shows *App roles* read-only with the permissions table, and Settings shows *Apps › Tasks* with its default. The first run found the server crashing when a check asked where an entity type was before the installs' store was made (startup); the cache now answers none until then.

### Decisions to review after seeing it
- The Role Editor's *App roles* group and its permissions table; granting an app role from the Share dialog and Tenants (forge 5f, 5g).
- An app's section in Settings › Apps, and a setting changed there reaching an open page (5d).
- Decision 5 (a row rule on every action) and decision 7 (authors who are only *Editors* lose the records of an installed app), once the Tasks app is used (forge 5g).

## Built in slice 34
Forge's part 5d ([forge 005d-AppRuntime.md](../../forge/documentation/plans/archive/005d-AppRuntime.md)): an installed app runs in the workbench. It opens from the main menu's **Apps** section as its own tab, its frame around the page at the current route with the tab's own back and forward; its editor kinds open their own tabs, titled by the manifest's templates over the page's data; pages render the versions the install pinned; a deep link opens it at a route; an upgrade reaches open tabs. Every page is multi-user without the app doing anything: its queries are subscriptions, its writes commands, and its tab shows who else is on the same subject.

Answered before building (2026-11-07), each with its proposal: forge iteration question 1, a draft app runnable by its authors, built with forge 5f's Run tab, so this part runs only installed versions; 2, the app's own history, in its frame (the workbench owns the URL); forge 05d question 1, the demo app stays a Go app and the starter library's Records app becomes a manifest app that `cli seed` installs, the Apps section listing both kinds; 2, the default frame, *App frame*, is a Forge starter prefab, seeded with the others, used by an app that names no frame.

### The runtime
- **`ui.AppSources`** (point `ui.appSource`, `ui/Page.go`): where apps installed per tenant come from, beside the Go apps of `ui.Apps`, `ui.Pages` and `ui.EditorKinds`. A source gives a tenant's apps and editor kinds (`Apps`), resolves a page id (`Page`: not its own, a page, or an error when its app has no such page now) and says when they change (`Changed`). `uiservice.Open` resolves Go pages first, then the sources (404 `app_page_gone` when an app was uninstalled or an upgrade removed the page); `EditorKinds` adds the sources' apps and kinds.
- **`apps/installs/Pages.go`** is that source, from the in-memory installs cache (`cacheOf`), so resolving reads no projection:
  - **apps**: each installed app with its **reach**, what a user needs to use it, any one of them: `record.read` on one of its own entity types (`app:<appId>/entity:<id>`, so its roles and the tenant's *Owner* and *Administrator*, across the fence of slice 33), else `app.read` on the app;
  - **kinds**: `app:<appId>:main` (page `<appId>/main`) when the app has a page without params to open on (`Manifest.HomeRoute`: its home, else its first such page), and `app:<appId>:<kind>` (page `<appId>/<kind>`) per editor kind, titled by its page's title;
  - **pages**: `ui.Page`'s new fields carry the install: `Reach` (checked at open in place of `Action`: any one), `Pins` (the version's prefab versions; an instance naming no version renders the pinned one, nested ones too), `Graph` (the version's copies of its prefabs' graphs, which `uinodes` runs in place of the published ones), `AppCommands` and `AppQueries` (an app's own names → `<appId>.<name>`: a prefab's declared query, *Subscribe to records*, `Handle.Query` and `Handle.Command` use them, so `query:myTasks` reads `tasks.myTasks`), `Stale` (the install's version moved on), `Heading` and `Navigate` (below) and `Framed`.
- **The main tab** (`mainPage`) is `ui.AppPage`, a page whose root is a prefab instance its build function returns: the **frame** (the manifest's `frame`, else `apps.DefaultFrame`, `appFrame`, when the tenant has it published) with the page at the current route in its `page` slot (`apps.FrameSlot`; `apps.CheckManifest` refuses a frame without one). The frame gets, of `title`, `appName`, `nav` (`mui.list` items `{id: route, primary, icon}`), `selected` (empty when the navigation has no item for the route), `route` (the one shown, always; forge 7s-5), `subject` (the page's presence object), `canBack` and `canForward`, those it declares. Without a frame the page is the root alone, under the tab's own header.
  - **Routes**: the view state's `route`, set at open from the params' `route` (a deep link) or the home; `apps.MatchRoute`/`Manifest.FindPage` give the page and the route's params, which are the page prefab's props; an unknown route (one an upgrade removed) shows the home. The page instance is keyed by its path (`page_task_123`), so another task mounts afresh.
  - **History** (iteration question 2): the view state's `back` and `forward` lists (at most 50), kept with the session's record, so a reload keeps them. The page's Go handlers `app.navigate {route}`, `app.back` and `app.forward` move along them; navigation is the runtime's, not the app's logic.
  - **Events of the root**: a root instance's events (the frame's `navigate`, `back`, `forward`; a page prefab's `navigate {route}`, which the runtime maps too) now reach the page's Go handlers (`Handle.Raise` with no parent instance), where before they went nowhere.
  - **The *Navigate* node** (`ui.navigate`, route from its input or config): on an app's main tab, `Handle.Do` hands a `navigate` action to `Page.Navigate`, which goes there in the tab (an unknown route toasts); elsewhere it reaches the browser, which opens the app's tab at that route.
- **An editor kind's tab** (`kindPage`): its page's prefab alone, the route's params (from the tab's params) as props. The page holds the record the params name as `record` (`records.get`, the entity type being the kind's subject type when the app uses it, else the `:entity` param), with `_title` from the entity type's title field (`entity.describe`). The kind's `title` and `subject.label` templates (`{record.title}`) are filled over `params`, the root instance's `props` and its queries by name, and `record`, the page's own winning over a prefab query of that name; empty templates fall back to the page's title.
- **Heading**: `Page.Heading` gives the tab's title and subject from the page's data; the session sends it in the tree frame and, when it changes, in a patch frame's new `title` and `subject` (`PatchFrame.Title|Subject`). `Subject.Object` is the presence object: `record_<entity>.<id>` for a page showing a record (as the starter prefabs' presence bars have it, so the main tab on `/task/123` and the task's own tab share it), else `app_<appId>.<path>`. The main tab's title is the app's name.
- **Upgrades**: an event to a session whose app moved on is refused with 409 `page_changed` (`Session.stale`), and the browser opens the session again on the new version, its view state kept; a page an upgrade removed fails to open with `app_page_gone`.
- **`ui.editorKinds`** (live query, `ui.read`, in `uihandlers.ContributeLive`): `{apps, kinds}` as `GET /ui/editor-kinds` gives them, replaced whole when a source says its apps changed. The REST endpoint stays.
- **Primitives**: `mui.box` and `mui.stack` take `grow` (the rest of their row or column, scrolling what does not fit) and `mui.stack` `fill` (the height it is given), since `sx` takes only theme tokens and a frame needs a page beside its navigation. The icon map adds `arrow_back`, `arrow_forward`, `list`, `task` and `table_rows`.
- **Tests' helpers**: `ui.ApplyPatch` applies a patch as the browser does (it was internal to the session tests); `Render.Instance(kp)` gives a mounted instance's props and queries, for a heading.

### Browser
- **The Apps section** (`src/ui/editorKinds.ts`) follows `ui.editorKinds` (falling back to `GET /ui/editor-kinds` once when refused): a `workbench.editor` per kind, and a command per app with a main tab, shown by its reach through `canIn` (`tenant:<id>/<resource>`; none, as Go apps, is everyone). When the list drops a kind (an uninstall, an upgrade), `onKindsRemoved` tells `Workbench.tsx`, which closes its tabs.
- **`openApp(registry, app, route?)`** and `openAppAt(registry, appId, route)`: an open main tab goes to the route (`onNavigateRequest`, registered by its `AppHost`; a route asked for before the tab mounts waits), a new one opens there (params `{route}`).
- **Deep links**: `/workbench?app=<appId>&route=/task/123` (`openDeepLink`, run by `Workbench.tsx` as the Log Explorer's are).
- **`AppHost`**: a framed page (`UiSessionState.framed`) has no header of its own, only the connection chip when offline; the tab is renamed to the page's title as it changes; a `navigate` action from an editor kind's tab opens the app's main tab there; `app_page_gone` closes the tab. Presence is the subject's `object` (else the tab's own, as before), joined by the tab only when no `presence.avatars` in the tree joins it already, so a page's presence bar and its tab never join the same object twice from one window.
- **`UiSession`**: patch frames' `title` and `subject` update the state; `page_changed` reopens the session, as `session_not_open` does.
- `Ui.ts`: `AppInfo.reach` (`AppReach`); `types.ts`: `UiSubject.object`.

### Wiring
`serve.go`, in Foundation and in Forge, declares `ui.AppSources` with the UI points; `installs.Contribute` registers the source. Forge's `serve.go` no longer contributes the Go Records app.

### Decisions
Made while building:
1. **`ui` asks a point, `apps` answers.** `ui` cannot import `apps` (apps imports ui), so installed apps are a `ui.appSource` contribution, as config sections from a source are (slice 33).
2. **Navigation is in view state, run by Go handlers of the main page**: the route and history are the session's own, saved with it; they are the runtime's, so they are not graphs.
3. **A root instance's events reach the page's handlers.** Before, an event raised at the root went nowhere; now a frame and the page in its slot raise to the page, which is how the frame's buttons and a page's `navigate` work without the app writing a handler.
4. **The frame gets only the props it declares** of the runtime's seven, so an app's own frame declares what it shows.
5. **Without the default frame, no frame.** A Foundation server without Forge's starter library shows the page alone under the tab's header, rather than an error.
6. **Who may use an app is who may read its own records**, else who may read the app: the Apps section and opening agree, and a tenant *Editor* does not see an app whose records they cannot read.
7. **An editor kind's tab holds its record**, so `{record.title}` works whatever the prefab's queries are called; the page's `record` wins over a prefab query of that name (the starter Record detail has one, a `records.find` page).
8. **A page showing a record is present on `record_<entity>.<id>`**, the object the starter presence bars use, so the app's tab, a task's own tab and the Records app's tabs show the same people.
9. **An upgrade reopens a session at its next event** rather than pushing a new tree to every open session; the event is not run.
10. **The Records app has no main tab**: both its pages need params, so it is not in the Apps section and opens from the Data Designer, as before; its tab ids are now `app:records:<kind>:<record id>`.
11. **`grow` and `fill` as props**, not new `sx` keys: `sx` stays theme tokens only.

### Verification of slice 34
- `go test ./features/apps/...` (also with `-race`, three runs in a row; `pages_test.go`), against embedded NATS and SQLite: the Tasks app with *My tasks* (a heading and a button whose `ui.handler` graph navigates to `/task/t1`), *Task detail* and a frame declaring five of the seven props, published and installed:
  - the source lists the app with its reach (`record.read` on `app:tasks/entity:task`) and the kinds `app:tasks:main` and `app:tasks:task`; a page of an app never installed is not its own;
  - after the install, *My tasks* and the graph are published again: the main tab still shows the pinned version, and the button still goes to `t1` (the version's copy of the graph), the frame showing `My tasks` with the presence object `app_tasks.mine`, then `record_task.t1` with Back enabled;
  - back, forward, `app.navigate` to `/task/t9`, a route the app lacks (nothing changes), and back home; a deep link (`{route: "/task/t1"}`) opens on the task;
  - the editor kind's tab for `t1` is titled *Write docs*, its subject *Task Write docs* on `record_task.t1`; renaming the record sends the new title and label in a patch frame;
  - an upgrade removing the kind: the main tab's next event gets `page_changed`, the kind is gone from the list and its page fails with *no editor kind task since version 2*; after uninstalling, the list is empty and the main page fails as the source's own;
  - without *App frame* in the tenant, the main tab's root is the page itself.
- `go test` of every Foundation backend package (`scripts/build.sh --test ./...`); Foundation's and Forge's `serve` vet; the common frontend type-checks; the example and Axiom apps build and lint.
- Forge's tests (`go test ./features/starter`): seeding publishes nine prefabs and the Records app, seeding again changes nothing, a reset prefab republishes the app as version 2 and upgrades it, a removed kind is put back; `TestRecordsApp` opens `records/record` for a record: the Record detail, the tab titled by the record's title field and following its rename, present on `record_task.<id>`.
- **In headless Chromium**, Forge's server run fresh with Alice (*Super Administrator*, the tenant's *Owner*) and Bob (*Editor*), seeded with `cli seed`, and a Tasks app made over Alice's socket (an entity type, *My tasks* and *All tasks* over Record table, *Task detail* over Record detail, an *Open a task* handler graph, nav, an editor kind `task` titled `{record.title}`, *Manager* and *Member*), published and installed, with three tasks: Bob's Apps section lists only *the demo app*, Alice's *the demo app* and *Tasks*. Tasks opens in its frame on *My tasks* (the rail with *My tasks* selected, the three tasks); *All tasks*, Back, Forward and Back move through its history; double-clicking *Write the plan* opens a tab named *Write the plan* with the record; after a reload both tabs are back. A deep link to *Ship it* opens the app's tab on that task. Two of Alice's windows on *Write the plan*, one in the app's tab and one in the task's tab, each show the other's avatar. An upgrade removing the kind closes the task's tab in the first window, and the other window's next click reopens its session and navigates. The first run showed the frame's back, forward and *list* icons as clipped text: the icon map lacked them.

### Decisions to review after seeing it
- The Apps section once several apps are installed, and the frame, its navigation and back and forward ★ (forge 05d).
- A page with its own presence bar inside the frame shows two (the frame's and the page's), and the frame's title on a route with no page title is the app's name rather than the record's.
- Decision 6 for an app with no entity types of its own: everyone who may read the app sees it.
- Decision 10: the Records app not in the Apps section.


## Built in slice 35
Forge's part 5e ([forge 005e-ExportImport.md](../../forge/documentation/plans/archive/005e-ExportImport.md)): a published app is exported as one JSON document and imported into another tenant, and every export runs the **blueprints-only check** (forge Architecture rule 1).

Answered before building (2026-11-07): forge iteration question 3, sample records are opt-in (`seed: true`), carried by the version and created at install only into an entity type with no records of its own; 05e question 1, the app keeps its id when free, else import is refused unless a new id is given; asked again, since parts name each other deep in prefab props and graph configs, **every part keeps its id** and only the app's `cmd-<app>-…`/`qry-<app>-…` graphs follow a new app id; 2, the tenant's parts an app uses are copied into the document, kept apart from its own, and import asks before overwriting one the target has, showing both sides' versions and dates.

### The document
`apps.Document` (`apps/Document.go`, format `forge.app/1`):
```json
{ "format": "forge.app/1", "app": "tasks", "version": 3, "publishedAt": "…", "exportedAt": "…",
  "manifest":    { "id": "tasks", "pages": […], "roles": […], "settings": {…}, … },
  "parts":       { "prefabs":  [ { "id": "myTasks", "version": 2, "publishedAt": "…", "prefab": {…} } ],
                   "graphs":   [ { "id": "cmd-tasks-task-reassign", "version": 1, "publishedAt": "…", "graph": {…} } ],
                   "entities": [ { "id": "task", "version": 1, "publishedAt": "…", "entity": {…} } ] },
  "tenantParts": { "prefabs": [ { "id": "recordTable", … } ], "graphs": […], "entities": [ { "id": "customer", … } ] },
  "appParts":    { "prefabs": [], "graphs": [], "entities": [] },
  "primitives":  { "components": [ "mui.stack", "mui.text" ], "nodes": [ "data.expression", … ], "graphs": [] },
  "seed":        { "task": [ { "id": "t1", "values": { "title": "Write docs" } } ] } }
```
- **parts** are the app's own (owner `app:<id>`), **tenantParts** the tenant's it uses (a tenant-library prefab, an entity type with owner `tenant` or none, a graph of no app), **appParts** those of the apps it requires: carried so the document checks whole, never imported.
- Each part is the version the app version pinned: prefabs and entity types from their version tables, graphs from the version's copies (dated by the app version, since graphs keep no publication times). Built-in graphs the server provides are named in `primitives.graphs`, not copied.
- **The closure**: the entity types the parts name beyond the manifest's (a relation's target, a node's `entity` config, a prefab prop's `entity` or a literal `entity` prop on a template node) are added at their last published version.
- **Seed** (with `seed: true`): the records of the app's own entity types the exporter may read, with only what a command may set (no computed or `file` fields, no removed fields, no metadata), oldest first.

### The check
`apps.CheckDocument(doc, env)` (`apps.DocumentEnv`: the server's components, node types, built-in graphs and live queries) gives every problem at a path (`parts.prefab[myTasks].template.root/note.type`, `tenantParts.graph[x].graph.nodes.2.config.entity`, `primitives.components[mui.hologram]`, `manifest.pages[/mine].prefab`), each with a fix:
- the format, and the manifest being the document's app; each part where its owner says (an own part with another owner, a tenant part owned by an app, an app part of an app not in `requires.apps`), once;
- **primitives**: every component, node type and built-in graph the document names exists here; every component a template uses and node type a graph uses is among them;
- **references**: every prefab instance, prefab graph, query, entity type (props, relations, node configs, literal `entity` props) is in the document or a primitive; `ui.CheckPrefab` on every prefab against the document alone; an instance pinning a version (`prefab.x@3`) is refused, since another tenant numbers versions anew;
- `apps.CheckManifest` against the document's parts; sample records only of the app's own entity types, with valid ids.

`apps.Used` gives the primitives a document's parts use, which the export lists.

### appservice
`apps/services/appservice` (`/apps`), following the service → handler → DTO layout:
- **`Export {id, version?, seed?}`** (`POST /apps/export`, `app.read` on the app): the document, or 422 `app_check_failed` with the check's problems; 404 `app_version_not_found`.
- **`Check {document}`** (`POST /apps/check`, `app.read`): the problems against this server.
- **`Import {document, id?, overwrite?, keep?, dryRun?}`** (`POST /apps/import`, `app.write` on the tenant):
  1. the check, against this server (422);
  2. the app's id, the document's or `id`; refused 409 `app_import_exists` (path `id`) when the tenant has an app of that id. Under a new id, the app's own parts take its owner and its `cmd-<old>-`/`qry-<old>-` graphs are renamed, with what names them;
  3. **the plan**: each part of `parts` and `tenantParts` is `new`, `same` (the tenant's published definition equals the document's, versions aside: nothing to import) or `duplicate`, with `document` and `target` sides `{owner, version, publishedAt, updatedAt, changed}`. A duplicate needs a decision, `overwrite: ["prefab:note"]` or `keep: ["prefab:note"]`; any left undecided refuses the import with 409 `app_import_duplicate`, one problem per part saying both sides (*this tenant already has the prefab note (version 1, published 2026-11-07 21:10 UTC, changed …); the document has version 1, published …*) and the plan, and nothing is changed. A required app's part the tenant lacks is refused (`app_requires`). `dryRun` returns the plan;
  4. **the commands**, sent as the importer through the bus, each waited for: `app.create` first (so the app's command and query graphs are never live alone), the entity types (`entity.import`; one relating to a type not here yet first without its relations, computed fields, indexes and rules, then whole; each published after the types it relates to), the graphs (`bp.import`, `bp.publish`), the prefabs, each after those it uses (`prefab.import`, `prefab.publish`, breaking changes allowed when overwriting), then `app.setManifest`, `app.setSeed` and `app.publish`: version 1 here, ready for `app.install`. A refused command stops it there with that command's problems (422).
- **Tools** (`apptools.ContributeTransfer`): `app.export`, `app.check` and `app.import` (write), whose description tells the model to ask the user about each duplicate with both sides' versions and dates before calling again.
- **The browser**: `Apps.ts` has the document's and plan's types and `Apps.export|check|import`, resolving 409 and 422 with their problems and plan. The import dialog is the Applications editor's (forge 5f). The dev proxy routes `/api/v1/apps`.

### New commands
- **`entity.import {entity}`** (`records/entities`, event `imported`): replaces an entity type's whole draft or makes it, fields keeping their ids, so records keep their values; its published versions stay until it is published again.
- **`app.setManifest {manifest}`** (event `manifestSet`): replaces the whole manifest, checked whole.
- **`app.setSeed {seed}`** (event `seedSet`): the draft's sample records (`Draft.Seed`), of entity types the app uses; `app.publish` copies them, as the draft was at the rev published, into `Version.Seed`.

### Sample records at install
The follower `apps.seed` (`installs/Seed.go`, started with the installs follower) creates an installed or upgraded version's sample records as the tenant's service principal (`record.create` with the record's id), into each of the app's **own** entity types that has no records but those, so installing again or upgrading creates only the missing ones. A refused record is logged and left out.

### Wiring
`serve.go`, in Foundation and in Forge: `apptools.ContributeTransfer` after `apptools.Contribute`; `appimpl.CreateService(appimpl.WithDeps(...))` with the projections, the tenant database, the bus, the subscriptions and the registry, after the installs' deps; `apphandlers` registered on `api`. `ui.WalkTemplate` walks a template's nodes, children and slots.

### Decisions
Made while building:
1. **An `appservice` after all**: export and import are a file going out and coming in, not a live read or one command, so they follow the REST layout; slice 32's decision 1 still holds for the rest.
2. **Import is the author's commands**, sent as the importer and checked by each part's own command, rather than events written behind them: access, checks and projections are those of any edit.
3. **`same` parts are not asked about**: a part published here exactly as the document has it is left alone.
4. **Keep and overwrite are per part**, named `<type>:<id>`; an own part may be kept too, and the check at publish then says whether the tenant's version fits.
5. **Graphs are dated by their app version**: graphs keep no publication time of their own.
6. **Pinned instances (`prefab.x@3`) fail the check**: version numbers differ per tenant.
7. **File field values are not exported** as sample records: the files' content would have to travel too.
8. **A partial import stays** when a command is refused midway (the app's draft and the parts so far), named by the error; importing again under the same id is then refused until the draft is removed (`app.delete` is not built).
9. **The default frame is not exported**: an app naming no frame uses the target's *App frame*.
10. **Component and node versions**: the plan's "primitives by id and version" is by id only; primitives carry no versions yet (slice 31's decision 6).

### Verification of slice 35
- `go test ./features/apps/...` (also with `-race`, three runs in a row; `installs/transfer_test.go`), against embedded NATS and SQLite: Tasks in tenant 1 with its own entity type, two prefabs and two graphs, the tenant prefab *Note* that *My tasks* renders, the tenant entity type *Customer* a task relates to, two roles, a setting and two tasks:
  - the export: own and tenant parts apart, *Customer* found through the relation, *Note*'s version and date, the primitives `mui.stack` and `mui.text` and the graphs' node types, the two tasks as seed only when asked;
  - imported into tenant 3 (every part `new`; *Task* imported first without its relation to *Customer*), installed there and in tenant 1: the same pages, nav, roles, settings, editor kinds, commands, pinned prefabs and owned types; the two tasks created at install; the app's command decided by the imported graph;
  - the round trip: exported again from tenant 3, the same document but for its dates;
  - duplicates: with tenant 3's own *Note* and the same *Customer*, the import is refused once, at `tenantParts.prefab[note]`, its message giving both versions and dates and its fix the `overwrite` and `keep` arguments; the plan has *Note* `duplicate` with the target's date, *Customer* `same`, *My tasks* `new`; nothing was made; a dry run keeping *Note* plans; overwriting imports and publishes *Note* as version 2 with the document's definition; importing again is refused at `id`; under `tasks2` its command graph is `cmd-tasks2-task-reassign`, owned by `app:tasks2`;
  - the check: an export passes its own; a missing component (`primitives.components[mui.hologram]`), a node type not listed, the tenant prefab left out, a node config naming `invoice`, another app's owner on an own part and a pinned instance are each named at their path; exporting an app whose handler graph reads a never-published entity type is refused (422) naming it.
- `go test` of `records/entities`, `ui/...`, `live/...` and `cognition/drafts` still pass, and every `app.*` command's example still fits its schema; the full backend suite (`scripts/build.sh --test ./...`) passes but for `kb/services/collabservice/impl`'s `TestRoomSeedRelaySaveHandover`, which fails every run on its temp directory's cleanup (*directory not empty*: a file still written into the volume as the test ends), in code this slice does not touch; Foundation's and Forge's `serve` vet; Forge's starter tests pass; the common frontend type-checks.
- Forge's server, run fresh and seeded with `cli seed`: `POST /apps/export {id: "records"}` gives the Records app with the starter's five prefabs and four graphs as tenant parts and no problems; `POST /apps/check` passes it; importing it again is refused at `id`; a dry run as `records2` plans every part `same`; with *Empty state* changed in the document, the import is refused with 409 `app_import_duplicate` naming both sides' versions and dates; with `keep: ["prefab:emptyState"]` it imports `records2` as version 1. The server's extensions list `app.export`, `app.check`, `app.import`, `app.setManifest` and `app.setSeed`.

### Decisions to review after seeing it
- The export document, read as a person would ★ (forge 05e).
- Decisions 3 and 4, once the Applications editor's import dialog (forge 5f) asks about duplicates; and decision 8, a partial import, once `app.delete` exists. (`app.delete` exists since slice 39, but it hides the draft and keeps its id, so importing again under that id is still refused: import under another id.)

## Built in slice 36
Forge's part 5f ([forge 005f-ApplicationsEditor.md](../../forge/documentation/plans/archive/005f-ApplicationsEditor.md)), its Foundation side: an app's **draft run**. The Applications editor is Forge's ([forge ApplicationsEditor.md](../../forge/documentation/ApplicationsEditor.md)).

Answered before building (2026-11-07): forge iteration question 1, a draft app runs for its authors, sharing its data; forge 05f question 3, its shape: a live tab for the app's authors, the draft manifest with its prefabs and graphs in their drafts, its commands and queries sent for real on the app's records; records need published entity types, so the editor finds entity types with unpublished changes and publishes them alone, without the app.

### The draft run
- **`<appId>/draft`** (`apps/installs/Draft.go`, resolved by the `apps` app source before installed pages, `mine` when the tenant has the app's draft): the main tab as the draft has it, `mainPage` over a `manifestOf` that reads the draft manifest from the page's own `app.describe` query (`__draft`), so a page, a route, nav or the name changed in the draft renders the open session again; handlers (navigation) read the draft from the projection (`manifests.GetDraft`). Its reach is `app.write` on the app (the authors), its title `<name> (draft)`, its frame the draft's (or the published *App frame*). Nothing is installed, and the installed app, if any, is untouched.
- **`ui.Page.Drafts`**: the evaluator renders every prefab instance in its draft (`prefab.describe {id}`), and `uinodes` runs every handler and logic graph in its draft (`Handle.Drafts`, true on a dry page too), but unlike `Dry` the page's commands are sent.
- **`draft.<appId>.<name>`** (`apps.DraftScoped`, `DraftUnscoped`, `DraftPrefix`): the page maps the app's own command and query names to these (`AppCommands`, `AppQueries`), and `installs.CommandFor`/`QueryFor` resolve them before installed names: a command by the draft of the graph the draft manifest names for it, read again when it is decided; a query by its graph's draft, run again when that draft changes (`livenodes.QueryRun.Watch` on `cognition.graph`). Both need `app.write` on the app. A command the draft no longer names is not one (404).
- **What reopens a session**: its commands' and queries' names and its frame are fixed when it opens (`draftShape`); when they change, `Stale` makes the next event reopen it (`page_changed`), as an upgrade does. Every other change reaches the open session as it lands.
- `apps.CheckManifest` refuses the app id `draft`. `ui.AppPage`'s main page no longer captures one manifest: `mainPage(page, src, frame, declared)` serves installed versions (`fixed(m)`) and drafts alike; `frameOf` reads a draft frame for a draft run.

### Browser
`AppHost` names its app by its page (`<appId>/<page>`) when its kind is not `app:<appId>:<kind>`, so Forge's `forge-app-draft` tab hosts `<appId>/draft`.

### Decisions
Made while building:
1. **The draft run is a page of the `apps` source**, not an install: nothing is recorded, nothing is pinned, and the app's roles and settings section are not made. It runs as the author, so row rules of the draft's roles do not apply.
2. **Draft commands and queries need `app.write`**, in place of the manifest's entity actions, since no app role exists before an install. Their record nodes still check the author's access to the records, so an author who is only an *Editor* reaches an installed app's records only through its roles (slice 33's decision 7).
3. **The draft's records are the app's records**: the same entity types, under the app's path while it is installed; the authors share them with each other and with the installed app's users.
4. **The page follows the draft through its own `app.describe` subscription**, so a change re-renders the session; only a change to the command and query names or the frame reopens it, at its next event, since those are fixed when it opens.
5. **Editor kinds do not open their own tabs from a draft run**: their routes open inside the draft's main tab.
6. **`draft.` is a reserved prefix** rather than another separator, since live names are dotted and an app id is a token.

### Verification of slice 36
- `go test ./features/apps/installs` (`draft_test.go`, `TestDraftRun`), against embedded NATS and SQLite: the Tasks app with only its entity type published: `tasks/draft` shows *My tasks* from its draft, titled *Tasks (draft)*; a `prefab.updateNode` reaches the open page; a page added to the draft is navigated to in the same session, and a route with a param shows its prefab's draft; `draft.tasks.task.reassign` sets the record by the graph's draft, and after `bp.import` of a changed graph the next command runs the new draft; `tasks.task.reassign` is not a command (nothing installed); `draft.tasks.myTasks` answers from its draft, and from the new one after an import; a removed command answers 404; `app.create` with the id `draft` is refused at `manifest.id`.
- `go test -race` of `apps/...`, `ui/...`, `live/...`, `records/...` (but `records/search`, which needs `scripts/build.sh`) and `cognition/drafts` pass, but for one run of `ui/prefabs`' `TestAPrefabPageRendersPrimitives`, whose race is the test reading the session's tree (`ss.tree()`) while a later query patches it, in the test, not in this slice's code; it passed three runs in a row on its own. Foundation's `serve` vets; Forge's builds and its starter tests pass; the common frontend type-checks.
- In headless Chromium, with Forge's Applications editor: the draft run showed the draft of *My tasks*, and a `prefab.updateNode` sent over the socket reached the open tab (see forge [ApplicationsEditor.md](../../forge/documentation/ApplicationsEditor.md#verification)).

### Decisions to review after seeing it
- Decisions 1 and 2 (the draft run is the author's, no app roles), once the Tasks app is tried by two authors with different access (forge 5g).
- Decision 5: editor kinds inside the draft's main tab.

## Built in slice 37
Forge's part 5g ([forge 005g-TasksApp.md](../../forge/documentation/plans/archive/005g-TasksApp.md)), the iteration's demo: the Tasks app is Forge's, a sample of its starter library ([forge TasksApp.md](../../forge/documentation/TasksApp.md)). What it needed from Foundation:

- **An imported prefab reads its app's own queries.** `prefab.import` of a new prefab owned by `app:<appId>` checked its queries against the owner of the draft before the command (none), so a page prefab naming the app's `myTasks` was refused (*there is no query "myTasks"*). The check now takes the owner from the definition the command leaves (`decision.env(owner)` in `ui/prefabs/Commands.go`).
- **Icons** `open_in_new`, `swap_horiz` and `task_alt` in the browser's icon map (`ui/renderers/mui/iconMap.ts`).

### Decisions
1. **An editor kind's subject type is how the runtime finds the tab's record** (`entityOf`, slice 34): an app whose kind names another type than its entity type's id gets a tab titled by the page's title. Forge's Tasks names `tasksTask`; nothing checks it yet.

### Verification of slice 37
- `go test ./features/apps/installs` with `TestAnImportedPrefabReadsItsAppsQuery`: a new prefab owned by `app:tasks` reading `myTasks` imports, the same with no owner is refused at `prefab.queries.mine.query`; the test fails without the fix. `go test` of `ui/...`, `apps/...` and `live/...` pass; the common frontend type-checks.
- Forge's Tasks tests and its browser run of the demo: [forge TasksApp.md › Verification](../../forge/documentation/TasksApp.md#verification).

### Decisions to review after seeing it
- Decision 1: whether `apps.CheckManifest` should refuse an editor kind whose subject type is not one of the app's entity types when its page has an `:id`.

## Built in slice 38
Forge's part 6a ([forge 006a-OperationLog.md](../../forge/documentation/plans/archive/006a-OperationLog.md)), the first part of iteration 6: the **operation log**. Every definition command is an **op**: its first event carries its arguments, the request it belongs to, who sent it, the actor beside them and the ops that undo it. The `ops.log` projection keeps one entry per op, `ops.list` reads them by app, request and principal, and `ops.Replay` sends an app's ops into another tenant. Undo ([forge 06b](../../forge/documentation/plans/archive/006b-UndoByRequest.md)) and the chat's view of others' changes ([forge 06e](../../forge/documentation/plans/archive/006e-ApplyCheckPreview.md)) are built on it.

### Decisions
Answered before building, in [forge 006a-OperationLog.md](../../forge/documentation/plans/archive/006a-OperationLog.md#todo), each as proposed:
- **Request ids are set by the client** (question 1). A command carries `request`, and one sent without one is its own request (its command id). The chat's tools set it per round, so the model never does.
- **Inverse ops, computed when the op is decided** (question 2), from the state it was decided against. Undo is an ordinary request, and other authors' later changes to other items stay.
- **Definitions only** (question 3): every command on the `def` stream (`live.Command.Logged()`). Record commands are data and are not on the log.
- **An op on a part no app owns is logged under the app its request was made for** (question 4): the command's `app`, else none.

Decided while building:
1. **The op rides on its first event** (`live.Event.Op`, a `live.LoggedOp`): `{command, target, args, app, inverse, irreversible, decided}`. The log is a projection over the `def` stream, not a stream of its own. `live.Projector.KeyOf` lets a projector key an event other than by its target, and `ops.log` keys each op `<app>.<sequence of its first event>` (`_` for no app), so an app's ops are one key pattern.
2. **One app per op.** It is the target's app as decided: the owner `app:<appId>` of a graph, prefab or entity type (as the command leaves it, else as it found it), the app itself for `app.*` and installs, and the page's app for an overlay. Only when the target has none does the client's `app` count. An app's own parts and the parts its authors change for it are then one `ops.list {app}`.
3. **How each family inverts:**
   - **Graphs** (`cognition/drafts/Inverse.go`) by the difference between the draft before and after the events, one function for every `bp.*` command: `bp.remove` for what was added, `bp.paste` for removed nodes and edges, `bp.setConfig` per changed node, `bp.moveNodes`, the variables and `bp.setInfo`. The Graph Editor's client-side `inverse` (`editing.ts`) does the same per command and can move onto the log in 6b.
   - **Prefabs** (`ui/prefabs/Inverse.go`) per command, by key path: an insert is removed; a removed node comes back with its subtree at its parent, slot and index; an update sets back only the props, bindings, handlers, key and variant it changed (`null` for those it added); a move moves back; an unwrap is wrapped again. A wrap is an unwrap, and when the wrapped siblings were not side by side, each then goes to the end of its list and back to its old index, lowest first, which no later move shifts.
   - **Entity types** (`records/entities/Inverse.go`) per command: a field update is undone by a patch that sets every property the field had and clears those it gained; a removed field is restored and a restored one removed; the title field an added field took is set back before the field is removed.
   - **Apps** (`apps/manifests/Inverse.go`) per command: a removed list item comes back at its index (`app.add<Item> {…, index}`), an update is undone by the merge patch that takes the item back (`unmerge`: keys it gained are `null`, changed ones set back object by object) with `rename` to its old key, which the home, navigation and editor kinds follow again.
   - **Page overlays** (`ui.insertNode` ↔ `ui.removeNode`).
4. **What no op undoes is marked, with why** (`irreversible`): publishing (`bp.publish`, `prefab.publish`, `entity.publish`, `app.publish`), installs (`app.install`, `app.upgrade`, `app.uninstall`), `bp.delete`, and making a prefab or app (`prefab.create`, a new `prefab.import`, `app.create`), which have no delete until 6b's restorable deletes. A new graph is undone by `bp.delete` and a new entity type by `entity.delete` (hidden, its records kept), as is the tenant's first change to an editable built-in graph.
5. **Undoing a new field hides it**, as `entity.removeField` does: fields are never deleted, so the type shows as it did, with a hidden field more.
6. **Redo is undoing the undo**: the undo's own ops are logged with their inverses, which give the change again (`entity.delete` after `entity.create` is undone by `entity.restore`). 6b needs nothing more to redo.
7. **The chat's request and actor.** A command tool's command is logged under `round-<roundId>` with the actor `chat`, or `run-<runId>` with `agent` in a Cognition run, else the tool call alone. Forge 6g may name the actor the Builder.
8. **`ops.list`** (`app.read` on the app, or on the tenant's apps without one) gives `{requests: [{id, app, principal, actor, seq, time, ops: [entry]}]}`, newest request first; a new op is a list change on `requests`: `insert` at 0 for a new request, `move` to 0 with the request's new value for one that grew. Each op is also checked on its own: an app's needs `app.read` on that app, a library part's the part's read action (`cognition.read`, `prefabs.read`, `records.read`).
9. **Replay is a Go function**, `ops.Replay(from, store, app, into, bus)`, for tests rather than a tool. Each op goes into the other tenant under its own command type, target and args, in the request `replay-<request>`. Before an op that reads other parts' published versions (`app.publish`, `app.install`, `app.upgrade`) it waits until every definition projection has folded the stream, since those were changed by the op just before.
10. **A prefab command reads other parts through its decision** (`Decision.Read`), which waits for this process's last commit on them. The cycle check read another prefab's draft straight from the store and, under the log's extra projector, sometimes saw it a commit behind.
11. **The bus refuses an `app` that is not an id**, and the ack says which request the command was logged under (`request`).

### Backend
- `live`: `Op`, `OpInfo`, `LoggedOp`, `Decision.Op` with `Decision.Undo(app, ops…)` and `Decision.NoUndo(app, why)`, `OpOf`, `Command.Logged`, `Event.Actor`, `Event.Op`, `Projector.KeyOf` (honoured by `live/project`'s fold).
- `live/bus`: `Request.App`, `Request.Actor`, `RequestID` defaulting to the command id, `Result.RequestID`; a logged command's decision gets an `OpInfo`, and `commit` puts the op on the first event.
- `live/services/liveservice`: the command frame's `app` and `actor`, the ack's `request`. `live/tools`: `requestOf`, `actorOf`.
- Each family's `undo`, called by its `Decide` after the command's events are checked: `cognition/drafts/Inverse.go`, `ui/prefabs/Inverse.go`, `records/entities/Inverse.go`, `apps/manifests/Inverse.go`, `apps/installs` (all irreversible), `ui/Overlay.go`.
- **`apps/ops`** (`ops.Contribute`, wired in `serve.go` after `installs.Contribute`): the `ops.log` projector, `ops.Entry`, `ops.Request`, `ops.Log`, the `ops.list` query, `ops.Entries` and `ops.Replay`.

### Browser
- `live.command(command, target, args, {request?, app?})` (`CommandOptions`); the ack carries `request`.
- `OpEntry`, `OpRequest` and `OpLog` in `src/services/Apps.ts`, for `useQuery<OpLog>('ops.list', params)`.
- Forge's Applications editor sends its commands with `{app}`, and Forge's starter seed sends a whole seed run as one request, `seed-<run>`.

### Verification of slice 38
- `go test ./features/apps/ops` (`ops_test.go`):
  - **`TestEveryOpUndoes`**: 93 steps run every logged command against the states the steps before it left (the Tasks parts and manifest, then entity types, graphs, prefabs, apps and an overlay). For each, the log's last op is the step's; its inverse, sent, restores the target's definition exactly (leaving out revs, times, authors and the order of a graph's nodes, edges and variables and of an entity type's indexes); undoing the undo gives the step's state again. Irreversible ops must be the listed ones, and every logged command must be run by a step.
  - **`TestTheLogByAppRequestAndPrincipal`**: the Tasks parts (request `parts`, Ada) and manifest (request `manifest`, Bob) list by app newest first, by request and by principal; the tenant library's *Page header*, made for Tasks, is in Tasks' log, and CRM's prefab only in CRM's. A third request, sent as the chat would (`round-7`, actor `chat`), arrives at a subscriber as an `insert` and then a `move`; a command without a request is its own.
  - **`TestReplayRebuildsAnApp`**: the published Tasks app replayed into tenant 3 gives the same drafts of its manifest and parts.
  - Five runs in a row pass.
- Forge's `TestTasksAppReplay` (`features/starter/tasks_test.go`): the Tasks sample's 41 ops, seeded in one request, replayed into a tenant that has only the starter library, give an export identical to the original's (38 KB) but for who published it and when.
- `backend/scripts/build.sh --test ./features/...` passes but for `kb/services/collabservice/impl`'s `TestRoomSeedRelaySaveHandover`, which failed once under the full run's load, passes alone and does not use the live core. Forge's tests pass, and both `serve` binaries build. `common`'s `yarn build`, and `frontend/example`'s and Forge Axiom's `yarn build && yarn lint`, pass.
- Against Forge's `serve` over the live socket: `app.create` in request `gesture-1`, then a library prefab and `app.setInfo` in `round-9` with `app: contacts` and actor `chat`, arrive in `ops.list {app: contacts}` as an `insert` per request and a `move` as `round-9` grows, the prefab under Contacts, `app.setInfo`'s inverse `{icon: ""}`; each ack names its request, and `app: "not valid!"` is refused.

### Decisions to review after seeing it
- One app per op (decision 2), and the client's `app` counting only for parts no app owns.
- `ops.list` reads an app's whole log, or the tenant's, and filters by request and principal: fine at today's sizes; an index by request or principal can come when logs grow.
- The actors `chat` and `agent` (decision 7).
- Undoing a new field hides it (decision 5); making a prefab or app is irreversible until 6b.
- Graphs inverted by difference (decision 3), prefabs, entity types and apps per command.

## Built in slice 39
Forge's part 6b ([forge 006b-UndoByRequest.md](../../forge/documentation/plans/archive/006b-UndoByRequest.md)): **undo and redo by request**. `ops.undo` sends a request's inverses, newest op first, as one new request committed atomically; `ops.redo` undoes that undo. The caller's stacks in a scope are the live `ops.stack` query, so an editor's undo survives a reload and is shared by the user's windows, and undoing one's own request leaves what others changed meanwhile. Prefabs, graphs and apps got restorable deletes, so making a part is undone by deleting it. The browser has `live.gesture`, `useUndo(scope)` and the Undo and Redo buttons, which the Cognition Editor and Forge's editors use, and a chat round that changed definitions has *Undo changes* and *Redo changes*, previewed first.

### Decisions
Answered before building, in [forge 006b-UndoByRequest.md](../../forge/documentation/plans/archive/006b-UndoByRequest.md#todo), each as proposed: items as what an op addresses (question 1), a conflict refusing the undo unless forced (2), any request in the log with no limit (3), the editor's scope including the chat's requests for the caller (4), the stacks on the server per user and scope (5), undo after publishing changing the draft only (6), definitions only (7), with the user's addition of Undo and Redo on a chat round with a preview (8).

Decided while building:
1. **An undo is one transaction** (`bus.Transact(r, ops, dryRun)`): each inverse is decided against the state the ones before it left, though nothing is committed yet. The bus keeps an overlay of the area's projections: after each op its events are folded by every projector of the area (but those with `KeyOf`) over the overlay's value or the projected one, and the next op's `State` and `Decision.Read` read the overlay first. All the events then commit as one atomic batch, each target's first event expecting the sequence it was read at; a conflict decides the whole again. Each op's first event carries its `LoggedOp`, with `Events` (how many events it committed) so the log gives each op of the batch its own sequence. With `dryRun` nothing commits, and a refusal comes back with the op's index in its problems' paths (`ops.<i>`).
2. **Undoes.** An undo's ops carry `undoes: <request>` (`LoggedOp.Undoes`, `bus.Request.Undoes`, `Entry.Undoes`); its request is `undo-<tsid>`, a redo's `redo-<tsid>`. Redo is undoing the undo (slice 38 decision 6), and undoing a redo undoes the request again.
3. **The stacks** (`ops.StackOf`) walk the caller's requests in the scope, oldest first: a request is pushed on the undo list and empties the redo list; an undo moves what it undid to the redo list (as the undo); undoing an undo (a redo) moves it back; an undo of a request on neither (another author's, named) counts as a new request. A scope is `app:<id>` (every op logged under the app), `app:<id>/manifest`, `prefab:<id>`, `graph:<id>` or `entity:<id>`; a request is in it when one of its ops is, so a gesture that made a prefab and its page is in both stacks, and one Undo takes back the whole request. Each item has a summary, the first op's command title, target and item key and how many more (`Add a page (tasks /mine) and 1 more change`); a redo's names what it brings back.
4. **Items and conflicts** (`ops.Items`, `Item.Overlaps`): an op's items are read from its arguments and its inverse's, which name what it made (a new node's key path, a new field's id). A node holds its subtree; an op that makes, imports, replaces, deletes or restores a target holds the whole target; publishing has none. A later op by another request on an overlapping item is a conflict, except requests cancelled out (an undo and what it undid, while the undo stands), which are no one's change. Conflicts are per op: forced, an op with a conflicting item is skipped whole, and the rest undone. An edge does not hold its nodes, and a node whose key path a wrap or rename changed is not followed (forge 06b TODO).
5. **Irreversible ops are skipped and named** (`skipped`, with why): publishing and installs. Undoing after publishing changes the draft; the published version stays.
6. **Restorable deletes.** `bp.delete` keeps deleting the draft and published version (so nothing reads a deleted graph), but its event now carries both, which the `cognition.trash` projection keeps until `bp.restore` brings them back. Prefabs and apps are hidden instead (`Draft.deleted`, on `prefab.describe`/`prefab.list` and `app.describe`/`app.list`), refusing every command but their restore: `prefab.delete` is refused while a published prefab (its last version) or an app's last published version uses the prefab, naming them, and `app.delete` while the app is installed. A hidden prefab's published versions keep rendering where pinned. The inverses: `prefab.create` and a new `prefab.import` are undone by `prefab.delete`, `app.create` by `app.delete`, and each delete and restore by the other. Only publishing and installs are irreversible now.
7. **An app reads its parts through the decision** (`manifests` `env`), as prefabs have since slice 38, so `app.addPage` right after `prefab.create` in one gesture finds the prefab, and an undo's `app.removePage` sees the prefab its earlier op restored. It was a race before (`TestUndoCreation` found it).
8. **`ops.undo` and `ops.redo` are calls and tools** (`ops.ContributeUndo`, wired in `serve.go` after `ops.Contribute` with `ops.Deps{Bus, Store}`): `{scope?, request?, force?, dryRun?}`, ending with one `result` event, an `UndoResult` `{status, request, undoes, app, summary, ops, changes, conflicts, skipped, sent, seq}` (`changes`: each op taken back in words, which the previews list), status `done`, `preview`, `conflicts` (refused; its `ops` are empty, and a forced dry run gives what the rest would send) or `nothing`. A redo may name an undo or the request it undid. Before planning, the log is settled (`ops.Entries`), so the caller's commands acknowledged just before are in it. Undoing another author's request needs only naming it: each inverse is checked against its own command's action. The tools' actor is `chat`.
9. **`ops.status {request}`** gives `{request, ops, undoable, undone, undoneBy}`, for the chat's Undo and Redo on a round (`round-<roundId>`).
10. **Gestures in the browser.** `live.gesture(fn)` gives the commands `fn` sends before it returns one request (`g-…`); a gesture whose commands are sent after awaits (make a prefab, then name it in a page) passes its request in each command's options (`newId('g-')`). `live.settled()` resolves once every command in flight is acknowledged, and `useUndo` waits for it before undoing.

### Backend
- `live`: `LoggedOp.Undoes` and `LoggedOp.Events`; `live/bus`: `Request.Undoes`, `Transact` and `TransactResult`.
- `apps/ops`: `Entry.Undoes`, per-op sequences in a batch; `Items.go` (`Item`, `Items`); `Undo.go` (`Scope`, `ParseScope`, `StackOf`, `Requests`, `PlanUndo`, `Undo`, `StatusOf`, the `ops.stack` and `ops.status` queries, the `ops.undo` and `ops.redo` calls and tools, `ContributeUndo`, `Deps`).
- `cognition/drafts`: `bp.restore`, `Trash`, `TrashProjector` (`cognition.trash`), the `restored` event; `ui/prefabs`: `prefab.delete`, `prefab.restore`, `Draft.Deleted`; `apps/manifests`: `app.delete`, `app.restore`, `Draft.Deleted`, parts read through the decision.

### Browser
- `live.gesture`, `live.settled`, `CommandOptions` on `useCommand`'s `send`; `useUndo(scope)`, `undoKeys(state)` (Ctrl+Z, Ctrl+Shift+Z, Ctrl+Y, leaving text fields, Monaco and CodeMirror alone), `runUndo` and `withRest` in `src/live/useUndo.ts`.
- `src/components/undo/UndoButtons.tsx`: `UndoButtons` (tooltips with the summaries, the conflict dialog with *Undo the rest*, a failed undo's message), `UndoPlan`, `useUserNames`.
- The Cognition Editor's `useDraft`: its client-side stack (`inverse`) is gone; a gesture is `live.gesture`, and Undo and Redo are `useUndo('graph:<id>')` in the toolbar.
- The chat: `components/chat/RoundUndo.tsx` on a finished round that ran a write tool, by `ops.status`.
- Types in `src/services/Apps.ts`: `UndoStack`, `UndoItem`, `UndoArgs`, `UndoResult`, `UndoConflict`, `RequestStatus`; `deleted` on `PrefabView`, `PrefabSummary`, `AppView` and `AppSummary`.

### Verification of slice 39
- `go test ./features/apps/ops` (`undo_test.go`, beside slice 38's tests); six runs in a row pass:
  - **`TestUndoTwiceRedoOnce`**: the Tasks manifest in three requests, undone twice and redone once, equals the draft the second request left; the stacks follow (`m1` under the redo on the undo list, one item on the redo list); undoing the redo undoes `m2` again, and a new request empties the redo list.
  - **`TestUndoLeavesAnotherAuthorsChange`**: Ada's page and role go, Bob's field rename stays; Bob's stack holds only his request.
  - **`TestUndoConflict`**: Bob's change to Ada's role refuses her undo, naming the role, Bob and his request; the forced dry run changes nothing; forced, the page goes and the role stays as Bob left it.
  - **`TestUndoAfterPublishing`**: the draft's edit is undone, `prefab.publish` named as skipped, and the published version keeps the edit.
  - **`TestUndoCreation`**: undoing the making of an app, its prefab and page hides the app and the prefab; redo brings them back with the page; undoing the making of a prefab a published prefab uses is refused naming it, and changes nothing.
  - **`TestUndoScopes`**: a request on a prefab and the manifest is in both stacks and in the app's; after its undo, a new request on the prefab empties the prefab's redo list only.
  - **`TestStackQuery`**: `ops.stack` sends the new request, then the undo's move to the redo list, with their summaries. **`TestStatusOfARound`**: `round-7`'s status and preview (its change named, the publish skipped), undone by its undo and redone by naming the round.
  - **`TestEveryOpUndoes`** now runs `bp.restore`, `prefab.delete`, `prefab.restore`, `app.delete` and `app.restore`, and undoes and redoes `bp.delete`, `prefab.create`, a new `prefab.import` and `app.create`; only publishing and installs are irreversible.
- `backend/scripts/build.sh --test ./features/...` passes but for `kb/services/collabservice/impl`'s `TestRoomSeedRelaySaveHandover`, which fails on its temp folder's cleanup (a file still written as it ends), alone too; it depends on nothing this slice changed. In a last run of the touched packages, `apps/installs`' `TestCheckNamesWhatIsOutside` (an export and its check, whose fixture adds pages right after making their prefabs, which decision 7 changed) failed once, its message not kept; it passed in 18 runs since, alone, in its package and beside other packages' tests. Forge's tests pass, and both `serve` binaries build. `common`'s `yarn build`, and `frontend/example`'s and Forge Axiom's `yarn build && yarn lint`, pass.
- In headless Chromium against Forge's `serve` (fresh data, the starter library seeded), Ada (*Owner*) and Bob (*Editor*), 22 checks, no console errors; the editors' are in Forge's [PrefabEditor.md](../../forge/documentation/PrefabEditor.md#built-in-slice-39), [BlueprintEditor.md](../../forge/documentation/BlueprintEditor.md#built-in-slice-39), [ApplicationsEditor.md](../../forge/documentation/ApplicationsEditor.md#built-in-slice-39) and [DataDesigner.md](../../forge/documentation/DataDesigner.md#built-in-slice-39). The chat round ran against a local stand-in for the Gemini API (`GOOGLE_GEMINI_BASE_URL`) that calls `prefab.setInfo` once: after *Approve*, *Undo changes* previewed *It takes back: Describe a prefab (undoDemo description)* without changing anything, then took the description back; *Redo changes* brought it back; then Ctrl+Z in the Prefab Editor undid the chat's request.

### Decisions to review after seeing it
- Conflicts per op, and forcing skipping a conflicting op whole (decision 4).
- A deleted app's parts hidden by Forge's views only, and deleted prefabs and apps refusing every command but restore (decision 6).
- `ops.stack` and `ops.status` reading the tenant's whole log on every change: fine at today's sizes, as `ops.list` (slice 38).
- Undoing another author's request checked only by each inverse's own action (decision 8).
- The summaries' wording (decision 3).

## Changed with forge 6c
Forge's part 6c, the editors' **Activity** tabs ([forge Activity.md](../../forge/documentation/Activity.md)), is built in Forge; it needed two additions to `ops.list`:
- **`scope`**: an undo scope (`app:<id>`, `app:<id>/manifest`, `prefab:<id>`, `graph:<id>`, `entity:<id>`, read by `ParseScope`) keeps the ops in it (`Scope.Has`), as `app` keeps an app's. A request appears with only its ops in the scope. `app:<id>` and `app:<id>/manifest` are checked as `app.read` on the app, as `app` is.
- **A feature's own definitions** (forge 98c): a feature whose definitions are none of those kinds calls `ops.DeclareScopeKind(<targetType>)` when it is wired, and `<targetType>:<id>` is then an undo scope holding the ops on that target, for `ops.stack`, `ops.undo` and `ops.list`. A kind nobody declared is still refused, so a mistyped scope is an error and not an empty stack.
- **Summaries**: each request and op in the result has `summary`, in the words of the undo stacks (`describe`, `summarize`: `Add a page (tasks /mine) and 1 more change`). They are made when the query groups the ops, not kept in the `ops.log` projection; `storeTitles` names commands by the store's registry. A scoped request's summary counts only its ops in the scope.

In the browser, `OpEntry.summary` and `OpRequest.summary` in `src/services/Apps.ts`, and `UndoConflictDialog` takes any `{conflict, dismiss, force, busy}` (an Activity tab's *Undo request* as well as `useUndo`'s).

Verified by `go test ./features/apps/ops` (**`TestTheLogByScope`**: one prefab's ops, the manifest's and the app's, with their summaries) and Forge's walk in [Activity.md](../../forge/documentation/Activity.md#verification).

## Built in slice 40
Forge's part 6d ([forge 006d-CatalogMetadata.md](../../forge/documentation/plans/archive/006d-CatalogMetadata.md)): **the catalog, metadata and the read tools**. Every catalog item (UI primitive, node type, field type, prefab) carries a title, a description for a model, examples as JSON and tags; every command documents each of its fields and has an example its schema accepts; an app's pages gain a description, and `app.describe` gives each part's. Four read tools give a chat one view of what it builds with and of an app: `forge.catalog`, `forge.describe`, `forge.app` and `forge.read`.

### Decisions
Answered before building, in [forge 006d-CatalogMetadata.md](../../forge/documentation/plans/archive/006d-CatalogMetadata.md#todo): the `forge.*` tools sit **beside** the existing read tools, for every chat (question 1, the user's choice over the proposal of giving the Builder only the `forge.*` ones); part descriptions are optional, `forge.check` (6e) to warn of a missing one (2); the `connectors` area is accepted and empty (3); node types keep their prose example and gain a JSON one derived from their config schema's defaults, hand-written where a config has required fields, and tags derived from their category, source and kinds (4, a gap found while reading the plan).

Decided while building:
1. **Refs.** A catalog item is named `component:<id>`, `node:<type>`, `field:<type>` or `prefab:<id>` (`component:prefab.<id>` also names the prefab); a part `prefab:<id>`, `graph:<id>` or `entity:<id>`. `forge.catalog` gives each item's ref, and `forge.app`'s parts name theirs by type and id.
2. **The catalog's prefabs are the published ones** (not deleted), the starter library's among them, as `ui.listComponents` lists them: only a published prefab can be used in a tree. An app's drafts are read through `forge.app` and `forge.read`. `forge.describe` of a prefab describes its last published version (its draft if never published), as a component (`ui.PrefabComponent`: props schema, events, slots, examples from its preview data and variants) with its variants, owner and version.
3. **Search** keeps the items holding every word (in ref, title, category, description or tags), scored two per word in the title and one per word in the tags, then by area and ref; items carry their description's first sentence. `area` is optional.
4. **`forge.app`** is `app.describe` with the manifest's problems (`apps.CheckManifest` against `manifests.Env`, so the tool takes the projections, `ForgeDeps.Store`), the other users present in `app.<id>` (the caller's own connections left out) and the position (stream → sequence) the read was at. Parts carry their `description` (`manifests.Part.Description`).
5. **`forge.read`** reads a part's draft with its rev and position: `prefab.describe`, `cognition.graph` or `entity.describe`.
6. **Prefab tags** are a field of the definition (`ui.Prefab.Tags`), set by `prefab.create` and `prefab.setInfo` (undone with the rest of the info), listed and searched by `prefab.list`, and added to the owner in the component's tags.
7. **Field types' examples** are fields as `entity.addField` takes them; a formula's names `quantity` and `price` and a rollup's `lines`, fields of the entity type it would be in (the test puts them there).
8. **A field's description is checked one level down**: every top-level property of every non-internal command's args. Shared schema pieces given a description in place use `described()` (`cognition/drafts`); an app list's remove command takes its key's schema from the list's props (`List.keyProp`).

### Backend
- `apps/tools/forge.go`: `ContributeForge(reg, func() ForgeDeps)` (`forge.catalog`, `forge.describe`, `forge.app`, `forge.read`), `ForgeDeps{Subscriptions, Store}`, `Item`, `Areas`; wired in `serve.go` after `apptools.ContributeTransfer`, its deps set with the live tools'.
- `apps`: `Page.Description`; `apps/manifests`: the page's `description` in the list props, every list field described, `Part.Description`.
- `cognition`: `NodeType.Examples` and `Tags`, `ExamplesOf`, `TagsOf`, `ConfigExample`, `ConfigDefaults`, `ConfigRequired` (`Meta.go`); `bp.listNodeTypes` searches tags and `bp.describeNodeType` gives `examples` and `tags`.
- `records`: `FieldType.Title`, `Tags` and `Examples`.
- `ui`: `Prefab.Tags`; every primitive tagged; `prefab.list`'s summaries carry tags.
- Every command's fields described, and `demo.connect|disconnect|moveNode` given examples.

### Browser
- Types only: `tags` on `Prefab` and `PrefabSummary` (`src/services/Prefabs.ts`), `description` on `AppPage` and `AppPart` (`src/services/Apps.ts`).

### Verification of slice 40
- `go test ./features/apps/tools` (`metadata_test.go`, over a registry with every feature's contributions): **`TestMetadata`**: every component has a title, description, category, tags and example; every node type passes `MetaProblems`, has tags, and its JSON example is `{type, config}` with each required config field and a config its pins accept; every command describes each field and has an example `tools.CheckArgs` accepts. It found 26 untagged primitives, 123 undocumented fields, three commands without examples and 18 node types needing examples before passing. **`TestCatalog`**: the areas, the empty `connectors`, ranking (`money` finds the field type first), describing a component, node type and field type, and refusing unknown refs and areas.
- `go test ./features/records` (**`TestFieldTypesMetadata`**: every field type's example passes `records.Check` in an entity type), and `go test ./features/apps/ops` (`TestEveryOpUndoes` now sets and undoes a prefab's tags).
- Forge's `go test ./features/starter` (**`TestForgeTools`**, over the seeded starter library and Tasks sample): `forge.catalog {area: "prefabs", search: "table"}` finds *Record table* first; `forge.describe` gives its props and an example that `ui.Preview` renders without problems; `forge.app` on Tasks gives three pages, its parts with descriptions, no problems, Alice (not the caller) as present, and its position; `forge.read` reads `prefab:taskCard`, `graph:cmd-tasks-task-reassign` and `entity:tasksTask` with their revs and positions.
- The touched packages' tests pass (`cognition/...`, `records`, `records/entities`, `records/nodes`, `ui/...`, `apps/...`, `live/...`), as do all of Forge's `starter` tests; both `serve` binaries build with `backend/scripts/build.sh`, and `common`'s `yarn build` passes. No browser walk: the slice adds no UI.

### Decisions to review after seeing it
- Search's scoring and first-sentence descriptions (decision 3), once a model has used them.
- Only published prefabs in the catalog (decision 2).
- The derived node tags (category, source, kinds), which are coarse; hand-written `Tags` can be added per type.
- Whether the general chat should keep both sets of read tools (question 1), once 6g's Builder mode exists.

## Built in slice 41
Forge's part 6e ([forge 006e-ApplyCheckPreview.md](../../forge/documentation/plans/archive/006e-ApplyCheckPreview.md)): **applying, checking and previewing**. The chat changes an app by batches of ops committed as one, hears what other authors did since it read, checks the draft as it would be exported, previews a page as one of the app's roles, and undoes its own request: `forge.apply`, `forge.changes`, `forge.check`, `forge.preview` and `forge.undo`.

### Decisions
Answered before building (2026-11-08), each on its proposal: forge 06e question 1, the batch is **`bus.Transact`** (built for undo in slice 39), not a new `bus.SendBatch`, refused past `project.MaxBatch` with a fix to split it; 2, a batch over a stale view is **applied**, each op decided against the current state, and others' changes since `after` are reported beside its results; 3, `as` names a **manifest role**, whose actions and row rules are applied to the previewing user, on the draft run's records, else the page's preview data; forge iteration question 2, **drafts change without asking**: `forge.apply` asks only for a batch that publishes, installs or writes records, and `forge.undo` never asks.

Decided while building:
1. **New targets in a transaction.** `bus.Transact` gives an op with no target, of a command that makes its own (`NewTarget`, `NewTargetFor`), a new id, as `Execute` does, and its `Decided.Op` names it; so a batch can `prefab.create {name}` and then edit `contactList`. A batch past `MaxBatch` is refused with the code `batch_too_large`, for undo too.
2. **A tool decides per call whether it asks**: `tools.Tool.Asks func(args) bool`, read through `Tool.AsksFor`, in place of its effect's; `forge.apply` stays `write` (so its calls still run one at a time) and asks when any op is a `publish`, `app.install|upgrade|uninstall`, or in an area other than `def`. A batch is in one area, so record writes go in a batch of their own.
3. **A batch is logged under the round's request** (`round-<id>`, actor `chat`, the app named), as each command tool's is, so the round's *Undo changes* and `forge.undo` take back every batch of a round together. `livetools.RequestOf` and `ActorOf` are exported for it.
4. **A refused batch** returns its problems (paths `ops.<index>.…`, 0-based) as the tool's content and an error naming `ops.<i> (<command>, the op at index <i>)`, the message and the fix, ending *Nothing was committed*. An applied one returns `{status, request, seq, results: [{index, command, target, events}], problems}`: the app's manifest problems once every definition projection has folded the batch.
5. **`after` is where the reading began.** `forge.app`'s position counts only what its query read (a publish or an install after the draft's last change is past it), so `forge.app` also gives `after`, for `forge.apply` and `forge.changes`: the definition stream's last sequence before the drafts were read, every one of them folded up to it. Until forge 97h-1 it was the sequence of the app's last op in the operation log; but the log starts at its first reading in a tenant and then folds the whole history, so the first build there waited for it (20 seconds on a busy computer). For the same reason `forge.app`, `forge.check`, `forge.preview`, `forge.example` and `forge.apply` wait for the definitions' own projections only, never for the log or the deleted graphs; what reads the log (`forge.changes`, `forge.undo`, `forge.apply` given `after`) waits for it itself.
6. **Others' changes** are the app's ops after `after` (`ops.list {app, after}`, so read access applies) that are not the calling round's, oldest first: `{seq, request, command, target, summary, principal, actor, you}`, where `you` marks the caller's own ops from another round or by hand.
7. **`forge.check` checks a document made of the draft**: `manifests.DraftDocument` builds what `app.export` would write were the draft published (the draft manifest; the drafts, else last published versions, of every part it names or owns and every part those use, grouped by owner; built-in graphs as primitives; the primitives used), so `apps.CheckDocument` runs validation and the blueprints-only check unchanged. Its **errors** are those; its **warnings** (`manifests.Lint`, code `warning`) are parts of the app nothing reaches (from the manifest's names and triggers, through the parts that name them by id, `prefab.<id>` for prefabs), pages nothing reaches (not home, in the nav or an editor kind, and no reached part names the route up to its first param), and parts and pages with no description. `apps.DocumentEnvOf(reg)` is the check's environment, shared with `appservice`.
8. **`forge.preview` opens the draft run** (`<appId>/draft`, from the `apps` app source) at the route in a throwaway session (`ui.Open`, no store, no commander, Go handlers only) and keeps the page's subtree (`page_<route>`) without the frame. It needs `app.write`, as the draft run does. When none of the manifest's entity types is published, there can be no records, and it renders the page prefab's draft with its preview data (`ui.Preview`) instead; `data` says which.
9. **Previewing as a role is an authz override in the context**: `authz.WithAs(ctx, authz.As{Name, Covers, Rules})` decides what the role covers in `authz.Check` and `authz.RowRules`, for user principals, and leaves every other check to the user's grants. `apptools.AsRole(manifest, role, owned)` covers `record.<action>` on the app's own entity types: allowed when the role gives it, with the role's row rule. So the author's own access still opens the page and reads definitions, and only the records are the role's; `principal.user` stays the author's id, so a *Member* preview shows the author's own rows.
10. **The summarized tree** (`apptools.Summarize`) keeps each node's type, key, props, the event names it sends, the bindings left for the browser, children and slots; it drops styling props (`sx`, `spacing`, `variant`, `icon`, …), records' bookkeeping (every `_` field but `_id` and `_title`) and lists past 20 items.
11. **`forge.undo`** undoes the request named, else the newest request in the caller's `ops.stack` on `app:<appId>` whose actor is `chat`, through `ops.Undo`; a conflict is reported, and `force` is left to `ops.undo`, after asking the user.
12. **Fixes for a model**: a command naming a field an entity type does not have now says which it has, or that the field named so has another id (`fieldsFix` in `records/entities`).
13. **An entity type's relation targets are read through the decision**, so a batch may make a type and relate another to it (`known` in `records/entities` reads with `Decision.Read` when it has one).

### Backend
- `live/bus/transact.go`: new targets, `batch_too_large`. `tools`: `Tool.Asks`, `Tool.AsksFor`, used by the loop's gate. `live/tools`: `RequestOf`, `ActorOf`.
- `authz/As.go`: `As`, `WithAs`, consulted by `Check` and `RowRules`.
- `apps/DocumentEnv.go`: `DocumentEnvOf`. `apps/manifests/Check.go`: `DraftDocument`, `CheckDraft`, `Lint`.
- `apps/tools/apply.go`: `ContributeApply(reg, func() ForgeDeps)` (`forge.apply`, `forge.changes`, `forge.check`, `forge.preview`, `forge.undo`), `Change`, `OpResult`, `AsRole`, `Summarize`; `ForgeDeps` gains `Bus` and its `Store` is an `ops.Store`; `forge.app` gives `after`. Wired in `serve.go` after `ContributeForge`, with `Bus: liveBus`.

### Verification of slice 41
- Forge's `go test ./features/starter` (`apply_test.go`, over the seeded starter library and the Tasks sample): **`TestForgeApply`**: which batches ask; one batch (an entity type with a field added, `app.addEntity`, `prefab.create` with no target, a *Record table* inserted in it, `app.addPage`, `app.setNav`) commits with the entity type's, the prefab's and the app's projections all at sequences inside the batch's range and all seven ops logged in `round-7` as the chat; a second batch makes *Company* and relates *Contact* to it; a batch whose third op names a field `phone` on a type with `mobile` commits nothing (its first op's type does not exist) and names `ops.2` with the fix naming `"mobile"`; `forge.check` has no errors and warns of an unused prefab and of missing descriptions, not of the used prefab or the page in the nav, and of a page added outside the nav; with no entity type published, `forge.preview` uses preview data; `forge.undo` from the next round undoes `round-7` whole. **`TestForgeApplyAfterAnotherAuthor`**: Bob renames a Tasks field after the chat's `forge.app`; the chat's `forge.apply` with `after` lists exactly his rename, by him; `forge.changes` the same, and from the next round the chat's own op too, marked `you`. **`TestForgePreview`** (with access control, Tasks installed, a task for the owner and one for Bob): *All tasks* as *Member* shows only the owner's, as *Manager* and as the owner both, *My tasks* as *Member* the owner's; no `sx`, `_seq` or frame in the tree, no problems; an unknown route or role is refused naming the app's. `TestForgeTools` still passes. Also with `-race`.
- `go test ./features/authz` (**`TestAs`**: covered and allowed, covered and refused, not covered, the role's rule and none, a service principal untouched).
- The touched packages' tests pass (`live/...`, `apps/...`, `records/...` but `records/search`, which needs `scripts/build.sh`, `tools/...`, `authz`, `ui/...`, `cognition/drafts`; `live/bus`, `authz` and `apps/ops` with `-race`), and all of Forge's; both `serve` commands vet. `records/data`'s `TestFormulasAndMetadataFields` failed twice when many packages ran at once (the republished formula's recompute missing its five-second deadline) and passed five runs in a row alone; its type has no relations, so this slice's change does not reach it. No browser walk: the slice adds no UI; 6g's Builder mode is where it shows.

### Decisions to review after seeing it
- Drafts applied without asking (forge iteration question 2), once the Builder runs a real build.
- The preview's user (decision 9): a *Member* preview shows the author's own rows; a chosen user may be wanted.
- The warnings' heuristics (decision 7): reachability by ids named in parts' JSON, and a page reached by its route's text.
- What the summarized tree keeps (decision 10), once a model reads it.

## Built in slice 42
Forge's part 6f ([forge 006f-SandboxTests.md](../../forge/documentation/plans/archive/006f-SandboxTests.md)): **testing blueprints in a sandbox**. `forge.test {graph, inputs?, event?, as?}` runs a graph's draft once against the app's records with the run's own writes over them, and says what it would do: its outputs, the events its commands would commit, each command it decided with its problems, a trace of the nodes run, and the node it failed on with its inputs. Nothing reaches the stream or the projections, and the sandbox is dropped when the run ends.

### Decisions
Answered before building (2026-11-08), each on its proposal: forge 06f question 1, the sandbox **starts from the app's records** (the draft run's, which are the app's real records), and `inputs.records: [{entity, id?, values}]` seeds more for the run; 2, nodes with an **external effect are stubbed**: they give a sample output and are listed in the trace.

Decided while building:
1. **The sandbox is a dry run of the bus** (`live/bus/dry.go`). `bus.Overlay` holds projected values as events that are not committed yet leave them, by projector and key, folding each event through the projectors that keep its target (those keyed by target; their `Keep` is not run). `bus.Dry` decides commands as `Execute` does (resolution, authz, the args' schema, `Decide` with `Decision.Read`) against the projections with the overlay over them, folds each command's events into it, and keeps the events and a `DryCommand` per command (`{command, target, args, events, problems, error}`) in memory. A dry run waits for nothing, so it reads each target as projected now. Its writes have `_seq` 0, since no sequence is ever given to them.
2. **The context carries the dry run** (`bus.WithDry`, `bus.DryOf`). *Send command* sends to it (`busSender`), `uinodes.TestHost.Command` decides in it (so a handler continues by *OK* or *Rejected* as it would for real), *Read projection* reads through it, and the record nodes use `data.Deps.For(args)`, which swaps the projections for the **records' sandbox** (`records/data/Sandbox.go`: `Get`, `Watch` and `WaitFor` through the dry run). The sandbox's writes are not in the indexes, so its queries scan, up to the `records` section's `scanLimit`. *Run query*, live queries through the subscriptions, *Search records*, and the followers (rollups, recomputes, the search index) still read the real data.
3. **A command graph reads its own writes, for real too.** `livenodes.DecideObserved` wraps `Decision.Read` so it reads through an overlay of the events the graph's nodes have decided so far: a graph that creates a record and then updates it reads the record as created. The bus now checks a target's expected sequence on its **first event in a batch only**, so a later event on the same target is no longer refused as a conflict. Before this slice, such a graph could not be committed.
4. **External nodes.** `cognition.NodeType.External` marks a node that reaches outside the tenant's data, and `Sample` holds the outputs its stub gives. `engine.RunArgs.Stub` runs External nodes as stubs that give their sample (each data output left out gives nothing) and leave by their first exec output, including in the graphs a run calls. `Result.Stubbed` lists them. Marked so far: *Agent* (`llm.agent`), *Match context* and *Update memory* (model calls), and *Upload file* (the object store; its sample is a file reference with id `sample`, which a record command then refuses as not uploaded). Mail and webhooks get the mark when iteration 7 adds them.
5. **Each kind runs as its runtime runs it.**
   - `command`: `livenodes.CommandOf` builds the command from the draft's spec, decided by the draft itself, and `Dry.Decide` sends it to `inputs.target`, or to a new id.
   - `data.query`: run with a `QueryHost`, `inputs.params` given as the event's fields and as `params`; `result` is its output.
   - `server.action`: run with no host, so *Send command* goes to the dry run as the user.
   - `ui.handler` and `prefab.logic`: run with the kind's test host, from the On event's fields with `state` and `props`. The host's report (view-state changes, actions, raised events, subscriptions) comes back as `report`.
   - Other kinds (`mode`, `agent`, `function`, `app.trigger`) are refused with a pointer to `bp.test`.
6. **An app's graph runs as its draft run does.** `Dry.Names` maps the manifest's command types to `draft.<appId>.<type>`, so a handler that sends `task.reassign` decides the draft's command graph.
7. **Seeds** are made by `record.create` in the dry run as the user, before `as` applies, and are left out of the result's events and commands; `seeded` lists their ids. **`as`** names a role of the app that owns the graph, applied through `roleArgs` (shared with `forge.preview`, and `AsRole` underneath it).
8. **The trace.** `engine.RunArgs.Steps` keeps the run's steps in its `Result`, whether or not the trace is stored. `forge.test` gives the first 50, each with its node, type, title, loop context, inputs, outputs, exec pin, error and `stubbed`. A value over 800 bytes is cut to `{$cut, preview}`. `failed` is the last step with an error, with its inputs, else the run's failed node. A failed run's trace is stored as any failing run's is (`TraceFailures`), so it shows in the graph's Log Viewer.
9. **The tool** is `write` and never asks (forge iteration question 2), and needs `cognition.execute` on the graph, as `bp.test` does. It reads the graph's draft once the drafts projection has settled, else its published or built-in version. `ForgeDeps` gains `Engine`; `ContributeTest` is wired after `ContributeApply` in both `serve.go`s.

### Backend
- `live/bus/dry.go`: `Overlay`, `NewOverlay`, `Dry`, `DryCommand`, `WithDry`, `DryOf`. `live/bus/bus.go`: a target's expected sequence on its first event in a batch.
- `live/nodes`: `DecideObserved`, `Observer`, `CommandOf`; *Send command* and *Read projection* in a dry run. `ui/nodes`: `TestHost` decides in a dry run.
- `records/data/Sandbox.go`: the sandbox, `Deps.For`; `Find` scans in it. `records/nodes`: every node reads through `Deps.For`.
- `cognition`: `NodeType.External`, `Sample`; `engine.RunArgs.Stub`, `Steps`; `Result.Steps`, `Stubbed`.
- `apps/tools/test.go`: `ContributeTest`, `Test`, `TestArgs`, `TestResult`, `TestEvent`, `TraceStep`, `TestFailure`; `roleArgs` in `apply.go`.

### Verification of slice 42
- Forge's `go test ./features/starter` (`sandbox_test.go`, over the seeded starter library and the Tasks sample):
  - **`TestForgeTestReassign`**: `forge.test` of `cmd-tasks-task-reassign` on a real task returns one `updated` event on it with the new assignee, one decided command and a trace in which *Update record* got the assignee. The `rec` stream's last sequence and the task's projected record are unchanged. The *Task detail* handler `tasks-onReassign` decides `draft.tasks.task.reassign` with one event and a *Reassigned* toast in its report. As *Member*, the row rule refuses the command.
  - **`TestForgeTestSeesItsOwnWrites`**: a command graph that creates two notes and renames the first gives `created`, `created`, `updated` with no problems, and the stream does not move. Published and sent for real, the same graph commits, and the note reads *renamed*.
  - **`TestForgeTestFailure`**: a query graph whose expression fails on `"many"` names the node `boom` with its inputs `{count: "many"}`; with `"41"`, its result is 42.
  - **`TestForgeTestStubsExternalNodes`**: a server action with *Upload file* (the test stack has no file store) runs, the node stubbed and marked in the trace, the output the sample.
  - **`TestForgeTestRunsApart`**: two runs at once, each seeding six notes, see only their own seeds and the one real note; afterwards, a run sees only the real note.
  - Also run with `-race`.
- Foundation's tests pass but one: `kb/services/collabservice/impl` `TestRoomSeedRelaySaveHandover` fails with or without this slice's changes. `live/bus` also passes with `-race`. `apps/ops` `TestReplayRebuildsAnApp` read tenant 3's projections without waiting for them, and failed every time with this slice's timing. It now settles them first. All of Forge's tests pass, and both `serve` commands vet. No browser walk: the slice adds no UI. 6g's Builder mode is where it shows.

### Decisions to review after seeing it
- What the trace keeps (decision 8), once a model reads it: 50 steps, values cut at 800 bytes.
- What a sandbox does not reach (decision 2): live queries, search and the followers read the real data. A rollup or a search over the run's own writes is not seen.
- The stubs' samples (decision 4): a stubbed upload's reference is refused by a record command, which a model may misread.

## Changed in slice 43
For Forge's Builder mode ([ChatCompletion.md › Built in slice 43](ChatCompletion.md#built-in-slice-43), [forge BuilderMode.md](../../forge/documentation/BuilderMode.md)):
- **The Builder in presence** (forge 06g question 1, on its proposal). `forge.apply` in a chat round (`Meta.RoundID`, including an agent run inside one) puts the round's Builder (`presence.SetAs`, actor `builder`, connection `builder-<round>`, the user's name and colour) where each op worked, at the last op's place: always `app.<appId>` as `{tab, part}` (the Applications editor's tab ids: `pages`, `nav`, `kinds`, `data`, `commands`, `queries`, `roles`, `settings`, `blueprints`, `manifest`), and the part's own editor: `prefab.<id>` `{selected: <key path>}`, `graph.<id>` `{selected: [node ids]}`, `records.designer` `{entity, selected: [field]}` (`apptools.WhereOf`). The entries are refreshed every 10 seconds while the round lasts and cleared by the `chat.roundEnd` hook `forge.presence`. `ForgeDeps.Presence` is the store (`serve.go` gives it).
- Test: Forge's `TestBuilderPresence` (`features/starter/presence_test.go`).

### Decisions to review after seeing it
- **Presence follows applies only**: while the round reads (forge.app, forge.read) the Builder is not shown, so it appears with its first batch.
- **A prefab change also puts the Builder on the app's *Pages* tab**, and a graph change on *Blueprints*, whatever page uses them.

## Changed after slice 43
`apptools.PreviewPage(call, reg, deps, app, route, as)` is `forge.preview`'s page before its tree is summarized (`Previewed{Page, Params, Data, Tree, Problems}`), which `forge.preview` now builds on. Forge's golden tests (part 6h, [forge GoldenTests.md](../../forge/documentation/GoldenTests.md)) assert on its whole tree, since the summary leaves out styling such as a title's color.

## Changed in slice 46
`forge.catalog {area: "connectors"}` lists the connector registry's contracts (`contract:<id@version>`) and types (`connector:<type>`), tagged `offline` when no adapter serves them, and `forge.describe` gives either in full: a contract's operations with their schemas, examples and effect, its events and the types implementing it; a type's contracts and settings ([Connectors.md › The registry](Connectors.md#the-registry)). `ForgeDeps.Connectors` is the registry; without one, the builtin contracts and types are listed, offline. `TestMetadata` checks every builtin contract and type.

## Changed in slice 51
For forge 07j ([RBAC.md › Built in slice 51](RBAC.md#built-in-slice-51)): app tools and *Run in sandbox*.
- **App tools.** `Manifest.Tools` (`apps.Tool {name, graph, title, description, effect}`), a keyed list by name (`app.addTool|updateTool|removeTool`), checked by `CheckManifest`: a one-word name, a description, an effect of `none|read|write|external` (read when empty), and the app's own **function** graph, whose On call outputs are the arguments and whose Return inputs are the result. `app.publish` copies the tool graphs into the version (`Manifest.ToolGraphs`, `Version.Tool(name)`), and `app.describe` lists them as parts. Installed, each is the tool **`<appId>.<name>`** in the tenant (`installs.ContributeTools` on the new `tools.source` point, `tools.Sources`; `tools.Available(reg, args)` is the server's tools plus every source's, which chat rounds, *Tools* and the Agent node now offer). Its input schema comes from the graph's entry pins (`installs.InputSchema`); a call runs the installed version's graph as the **calling principal**: the user in the main chat (a write asks first, as every write tool does) or an agent in its run (no one asked; its roles decide). A refusal of the principal's rights reaches the model as `forbidden: …`. Mode and agent graphs select app tools by name or prefix (`mail.`).
- **Run in sandbox** (`sandbox.run`, a tool and a live call ending with one `result` event; `apptools.Sandbox`, `apptools.ContributeSandbox`): `forge.test`'s dry run for function, agent and trigger graphs too, `agent` running it as an agent the caller may use (`authz.AsAgent`), and `stub` choosing which External nodes give their sample: `all` (the default), `connectors` (model calls run for real: `NodeType.Model`, set on *Agent*, *Ask model*, *Stream reply* and Chronicle's model nodes; `engine.RealModels`) or `none` (the tool asks first then). The sandbox rides on the context (`engine.WithSandbox`/`SandboxOf`, `RunArgs.Real`), so a graph an app tool starts inside it is sandboxed too, and its commands stay in the dry run. An agent's *Test* panel ([forge 7m](../../forge/documentation/plans/archive/007m-AgentsApp.md)) uses `stub: connectors`.
- Tests: `apps/installs` `TestAgentPrincipals`; `apps/ops` `TestEveryOpUndoes` runs the tool commands; `TestMetadata` checks `sandbox.run` and the grant nodes.

## Changed in slice 54
For forge 7m, the Agents app ([forge AgentsApp.md](../../forge/documentation/AgentsApp.md)): what a library app's generic blueprints and an agent's run needed.
- **The Agent node** (`llm.agent`) takes a `level` input in place of its config's. Its `calls` carry each call's `args` and `result` (parsed from the stored JSON, cut as the `tools` section says). A new `usage` output gives `{steps, inputTokens, cachedTokens, outputTokens, thinkingTokens, costMicros, currency, level, model}`, priced from `ai.models` as conversation rounds are.
- ***Tools*** (`tools.select`) takes an `include` input in place of its config's; when joined, an empty list selects nothing (an agent with no tools gets none, not all).
- ***Call tool*** (`tools.call`, category Tools): calls one server tool by name with arguments, as the run's principal, and leaves by *Failed* with the error when there is no such tool, the arguments do not fit, or it fails. A tool that asks first is refused unless the run is an agent's, whose roles decide.
- ***Call graph*** takes `catch` (config): a failed call, including an *As agent* the caller may not use, leaves by *Failed* with `error` instead of failing the run. Without it nothing changes.
- ***Get record*** and ***Share*** (`ui.share`) take an `entity` input in place of their config's, for graphs that work on a host app's entity types.
- ***Run in sandbox*** (`apps.sandbox`, in `ui.handler`, `server.action` and `function` graphs; `apptools.SandboxNode`, contributed by `ContributeSandbox`) runs a graph in a sandbox as `sandbox.run` does, from a page's handler (an agent's test panel). It takes `graph` and `stub` in config and `inputs` and `agent` as inputs, and gives `outputs`, `events`, `commands` and, on *Failed*, `error`.
- **App principals and agents**: `authz.MayUseAgent` lets an app principal use the agents its own entity types define (`AgentInfo.App`), so a host app's triggers and jobs run its agents. The agent stays held to its own grants.
- **App principals and jobs**: an `authz.Action` marked `Apps` is held by every app principal in its own tenant with no grant. `job.create` is marked, so a trigger's *Enqueue job*, or a library graph it calls, enqueues jobs that run as the app. Before this, an app principal was refused `job.create`.
- **`apps.Used`** lists the primitives of a document's `appParts` too: `apps.CheckDocument` reads them, so an app requiring a library app whose graphs use other node types failed its own check.
- Tests: `tools/nodes` `TestAgentGivesArgumentsResultsAndUsage`, `TestToolsIncludePin`, `TestCallTool`; Forge's `features/starter/agents` exercises the rest over the Agents app.


## Changed in forge 7p-2
A manifest role may name **`entity:<id>.use`** (`apps.AgentUse`): `apps.AppRoles` makes it `agent.use` on that type's records (`app:<appId>/entity:<id>/agent.use`), so a role's holders may run work as the agents the type defines (*Call graph*'s and *Enqueue job*'s `As agent`, `authz.MayUseAgent`), not only each agent's creator. `entity:<id>.*` stays the four record actions, and `apps.CheckManifest` refuses `use` as a command's action. Forge's Mail gives it to its *Mailbox admin* and *Mail user* roles for `mailAgent` (forge `documentation/MailApp.md` › *Built in part 7p-2*). Tested by `apps` `TestAgentUseAction`.

## Changed in forge 7p-6
An editor kind's **subject `details`** (`apps.Subject.Details`, `{"name": "<template>"}`): more of what its tab shows, each a template like the subject's label over the page's data (`record`, `params`, the prefab's props and queries) and **the page prefab's own state** (`state.*`, the root instance's), filled by the kind page's heading (`installs.kindPage`) and sent again when they change. A detail that fills empty is left out. `apps.CheckManifest` refuses a name that is not a token (`editorKinds[<kind>].subject.details.<name>`). The heading carries them on **`ui.Subject.Details`** to the browser, where `AppHost` reports them with the workbench subject, and the chat's workspace context writes them after the subject ([WorkbenchContext.md › Changed in forge 7p-6](WorkbenchContext.md#changed-in-forge-7p-6)). Forge's Mail thread tab gives `{"thread": "{params.id}", "account": "{record.account}", "message": "{state.message}"}` ([forge MailApp.md › Built in part 7p-6](../../forge/documentation/MailApp.md#built-in-part-7p-6)); `pages_test.go` tests params, record and state details and the empty one left out.

## Changed in forge 18f
- **An editor kind's `params`**: more params a link may give its tab beyond its page's route's, passed to the page's prefab as props when given (`apps.EditorKind.Params`; `routeParams` in `installs/Pages.go`). `CheckManifest` refuses a name that is not a token or is already a route param (`editorKinds[<kind>].params`). Forge's Requirements Space tab takes `board` and `branch`, so a Blackboards citation opens it at a board. Test: `manifests` `TestBadChangesAreRefusedWithPaths`' editor kind cases.

## Built in forge 19a to 19e
App branches, commits, diffs, approvals and merges (forge's iteration 19, [plan](../../forge/documentation/plans/archive/019-AppBranches.md)); `features/apps/branches` and `features/apps/diff`. Decisions: drafts per branch as their own targets (question 1); a draft run per branch (3); a branch overlays only parts the app owns or makes (5); once an app has a commit only a `main` commit is published (6); Approver actions per part kind (7). Conflict discussions on parts (8) are not built: conflicts are resolved in the merge view.

- **Branches** (19a): a branch is a record on the `def` stream (target type `appBranch`, id `<app>_<name>`, projection `apps.branch`: `{app, name, title, base: {branch, commit}, status open|merged|abandoned, origin manual|builder|requirements|merge, requirements, head, commits, mergedInto}`), made by `app.branch.create {app, name, from?, title?, origin?}` (the first branch commits `main` as it is) and closed by `app.branch.abandon`. A part's draft on a branch is its own target `<id>__b_<app>_<branch>` (`live.BranchTargetID`, `live.BranchMark`), made by the first command on it with a `branched` event copying the base's state (`live.Branched{from, state}`); until then reads fall through to the base commit (`live.Branching.Base`, the `live.branching` point, contributed by `branches`), and a removed part is the tombstone `{"$removed":true}` (`live.Removed`). A family opts in with **`live.Projector.Branchable`**; its commands then run on a branch when the request names one (`bus.Request.Branch`, the command frame's `branch`, `live.command(…, {branch})` in the browser): `Decision.Branch` is set, `Target` stays the part's own id, `State` and `Read` are the branch's. `live.Command.NoBranch` (publishing, `live.MainOnly`) refuses a branch. Ops carry `branch` (`live.OpInfo.Branch`, `ops.Entry.Branch`), and an undo scope on a branch is `<kind>:<id>@<branch>` (`ops.Scope.Branch`). `live.WithBranch(ctx, b)`, `live.BranchOf(ctx)` and `live.StoreFor(ctx, store)` (19b) read definitions as a branch has them.
- **Commits** (19a, 19c): `app.commit {app, branch?, message, expectedHead?, merge?}` freezes the parts a branch changed since its head (`r.Changes`) into an immutable commit (target type `appCommit`, id `<app>-c<tsid>`, projection `apps.commit`: `{id, app, branch, parent, mergeParent, parts: [{type, id, target, seq, removed}], message, author, createdAt, structured, semantic, approvals, kinds, approved, waiting}`) and moves the head; a stale `expectedHead` is `app_head_moved`, no change `nothing_to_commit`. `app.discard {app, branch?, type, id}` puts one part back to its head. Queries: `app.branches {app}` (each branch with `changed`, what a commit would hold), `app.history {app, branch?}` (newest first) and `app.partAt {commit, type, id}` (a part as a commit froze it; `branches.PartAt` for Go). Tool `forge.history`.
- **Branch runs** (19b): `<appId>/draft@<branch>` is a branch's draft run (`ui.Page.Branch`, `Handle.Branch()`, `apps.DraftBranchScoped`: its commands and queries are `draft@<branch>.<appId>.<name>`); the evaluator reads prefab drafts on the branch (query `__prefab:<id>~draft~<app>_<branch>`), the design page takes a `branch` param, and `forge.preview {branch}`, `forge.test {branch, appId}`, `forge.app {branch}` and `bp.test {branch: "<app>:<name>"}` work on a branch.
- **Publishing a commit** (19c): `app.publish {commit}` publishes `main`'s head commit; once `main` has a head, `rev` is refused (`app_commit_required`), and so are another commit (`app_commit_not_head`, `app_commit_not_found`) and a `main` with uncommitted changes (`app_uncommitted`). `apps.Version.Commit` names it. Test: `installs` `TestPublishCommit`.
- **Structured diffs** (19d): `diff.Part(type, id, before, after)` gives `[{path, kind: added|removed|changed|moved, before, after}]` per part kind: entity types by field id (a rename is a change of `name`), graphs by node id (a position alone is `moved`) and edges by their ends, prefabs by template key path (a subtree under a new parent is one move; siblings inserted move nothing), manifests by their keyed lists. `app.commit` keeps each part's diff on the commit (`Commit.Structured`, `[]branches.PartDiff`), and the *Structured diff* node (`apps.diff`) gives a part's or a commit's changes, `trivial` (only names, titles, descriptions and moves) and `lines` for a prompt. Test: `diff` `diff_test.go`.
- **Semantic diffs** (19d): when the built-in graph **`app-semanticDiff`** is registered (Forge's builder) and `branches.Deps.Outbox` is set (`jobs.Runner.Outbox`, in `serve.go`), `app.commit` enqueues the job `app-diff-<commit>` running it as the committer, with `{commit, app, message, structured}`; it writes the meaning with `app.explain {commit, semantic}` (set once; an `{error}` may be replaced).
- **Approvals** (19d): the `app` resource type's actions `approve` (every kind) and `approveEntities`, `approvePages`, `approveAccess`, `approveGraphs` (class `moderate`). A commit touches kinds by its structured diff (`branches.KindsOf`: entity types; prefabs, pages, nav and editor kinds; roles, settings and entity access rules; graphs, commands, queries, triggers, tools and connectors); `app.approve {commit, comment}` approves the kinds the sender approves (`app_not_approver`, `already_approved`), and the fold keeps `kinds`, `approved` and `waiting`. Tool `forge.approvals {appId, branch?, pending?}`. Test: `branches` `TestBranchDrafts` (approvals by an `authz.WithAs` pages approver).
- **Merges** (19e): `diff.Merge3(type, id, base, ours, theirs, resolved)` merges two sides' changes structurally (keyed lists by id, key, route and edge ends; a graph node's position never conflicts, ours wins); a value set two ways or an item removed on one side and changed on the other is a `diff.Conflict{path, base, ours, theirs, absent}`, which takes ours until a `diff.Resolution{take: ours|theirs|base|value}` settles it; node *Structural three-way merge* (`apps.merge3`). A merge (target type `appMerge`, id `<app>-m<tsid>`, projection `apps.merge`) is prepared by `app.merge.request {app, source, target?, again?}` from the branches' common ancestor (both parents searched): parts the target did not change take the source's state, parts both changed are merged; `again` keeps an earlier merge's resolutions where they still conflict. `app.merge.resolve {merge, type, id, path, take, value?}`, `app.merge.approve {merge, comment}` (by kind, as commits), `app.merge.complete {merge}` (approved, no open conflict; one batch writing every candidate as the target's draft with `branched`; `merge_stale` when either head moved, `app_uncommitted`, and `merge_removes_on_main` for a part the merge would remove from `main`), then `app.commit {merge}` records the source's head as `mergeParent`, marks the merge `merged` and the source branch `merged`. `app.merges {app}` lists them newest first, with `stale`. Test: `branches` `TestMerge`, `diff` `TestMerge*`.
- **Other owners** (forge 393c-4): what has branches beside apps is a `branches.Owner` on the point `apps.branchOwner`, given its own commands and queries by `branches.ContributeOwner`; a game is one ([Game.md](Game.md) › *Branches of a game*). A decision on a branch carries it in its context, so `live.StoreFor(d.Context(), store)` reads as the branch has it, and `app.merge.complete` says `merge_stale` before anything about the parts. Since forge 393g an owner may also be asked before a commit or merge lands (`Keeps`), hear of a commit as it is decided (`Committed`) and of changes that left a branch for a new one (`Cleared`), and a commit holds what is the same elsewhere (`Commit.Kept`); a commit that ends a merge is made even when it changed nothing.
- **Not built yet**: the model-proposed resolutions (`app-mergePart`) and cross-part check (`app-mergeCheck`) of 19e, conflict threads, *Update from main* as its own action (a merge with `source: main` does it), the Data Designer on a branch, preview data and the sandbox for a branch's entity types.

A merge waits for approval of every part kind it changes or still has an open conflict in (`Merge.settle`), and `app.commit {merge}` copies the merge's approvals onto the merge commit, which is therefore approved as soon as it is made.

## Built in forge 97c-3 (replay)
**A change is done again on a newer version** by `features/apps/replay`: the operations a branch recorded are sent again, in order, on another open branch, or every one that no longer fits is named and nothing is written. It is a Go API with no command, node or tool of its own: whoever calls it decides what a change is, who may ask, and what to do with one that does not fit.

- **`replay.Capture(args, deps, branch)`** reads a change off its branch: its operations from the drafts' own events, with what each one touched, what was at each value it replaced whole, and what stood beside what it placed; and each part as the change found it and left it. A request undone whole, and what a discard put back, are left out. A `replay.Change` is JSON and is all a replay needs: the branch it came from may be gone. A part changed by something that keeps no operation (a merge into the branch, changes moved to it) says so in `unexplained`, and never fits.
- **`replay.Replay(args, deps, {change, onto, request, actor?, dryRun?})`** ends in `done`, `fits` (a dry run), `already` (all of it is there) or `misfits`. It commits every operation in one batch under `request`, so a second try of the same request is harmless and no reader sees half a change. A branch that changes meanwhile, by any process, is read and worked out again (five times, then 409 `conflict`). It writes to a branch only, never `main`.
- **It fits** when what the change touched is as the change found it (what others did beside it is kept), every operation is accepted by its command as always, and together they leave exactly what both sides say. A **misfit** names the operation, the part, the path as a merge's conflicts write it, and why: `changed_since` (with the value before, now and as the change had it), `gone`, `refused` (the command's own message and fix), `takes_back` (accepted, but it would take away something the newer version has, such as the edge into an input), `not_recorded`. All of them are given, not only the first.
- **What is brought to the newer version**: an index is worked out again from what stood beside the item; a value an operation replaces whole (a prefab's interface, the navigation, an enum's options, an import) is merged with what is there now; and a node whose key or number a command chose is given a fresh one when the newer version used the same for another (`renamed`), so three changes that each added a text to one page all land in any order.
- **On the careful side**: these do not fit though a person might say they do: moving, wrapping or removing a node the newer version changed, an item of which only part is there already, and one list put in two different orders.
- **In order**: `diff.MergeOrdered` is `diff.Merge3` with the lists in the order both sides gave them (Merge3 keeps ours'), and `diff.Touched` where two definitions of a part differ.
- **Changed with it**: a transaction (`Bus.Transact`, so undo too) on a branch's draft that a discard had put back was refused as `conflict` for ever, since it expected the sequence a published projection held the draft at; those are left out now.

Thirty changes over an update of forty parts take under a second (`TestReplayThirtyChangesOverAnUpdate`). Test it with `go test ./features/apps/replay ./features/apps/diff`.

## Built in forge 19f

Two generic pieces for Forge's part 19f (what each part serves, forge `RequirementsApp.md` › *Built in part 19f*):

- **Checks of other apps**: a manifest tool with `checks: true` (read effect only; `apps.Tool.Checks`, carried to `tools.Tool.Checks` by `installs`) is run by `forge.check` for every app checked, with `{appId, branch}`; its output's `warnings` (`[{path, message}]`) are added to the check's warnings, each path prefixed `<toolId>:` (`apptools.AppChecks`). A check that fails is skipped. This is how an installed app adds warnings about other apps without Go code.
- ***On app branch merged*** (`apps.onBranchMerged`, `branches.ContributeTrigger`): a trigger event on the def area's `appBranch` `merged` events, giving `app`, `branch`, `into` and `commit` (the merged event's data now carries `app` and `branch`). The trigger kind allows it. Test fixtures whose apps use it contribute it as `serve.go` does.
- `app.publish` works where app branches are not contributed (no `apps.branch` projector): no app has commits, a rev publishes as before 19c, and naming a commit is refused (foundation #12).

## Built in forge 26d-1

Two runtime pieces the Messaging Nexus needs and blueprints cannot provide (forge `plans/archive/026d-1-EphemeralAndAppProjectors.md`).

**App projectors.** A manifest's `projectors` (`apps.Projector {name, title, description, entities, key, graph}`, keyed list `app.addProjector|updateProjector|removeProjector`, every one an op) declare projections the installed app keeps from the record events of its own entity types. `graph` is one of the app's own graphs of the new pure kind **`projector`** (`livenodes.KindProjector`), started by *On fold* (`live.onFold`: `state`, `event` `{type, entity, id, data, user, time, seq}`, `record`, `key`) and returning the key's new state as Return's `value` (nothing deletes the key). `key` is an expr-lang expression over `event` and `record` (the record as projected at or after the event, read with `WaitFor`; nil once deleted), the record's id when left out; an empty result skips the event. `app.publish` copies the graph into the version (`Manifest.ProjectorGraphs`, `Version.Projector`).

The app's queries read it with *Read projection* as **`app.<appId>.<name>`** (`apps.ProjectorID`). `project.Projections.SetResolver` takes a `project.Resolver` for projectors outside the registry; `serve.go` sets `installs.ProjectorResolver`, which resolves the id, for a tenant where the app is installed, to the concrete projector `app.<appId>.<name>.<generation>`: area `rec`, its entity types as `Types`, `KeyOf` from the key and `Fold` running the version's copy of the graph as the app's principal (traced only when it fails). The generation (`Projector.Generation`) hashes the graph, key and entity types, so an upgrade that changes any of them starts a new bucket `PRJ_<tenant>_app_<appId>_<name>_<generation>` and a new durable consumer `prj_app_…_<generation>`, rebuilt from the stream's start, while an upgrade that changes none keeps the projection. Like every projector it starts on first read, is one durable consumer shared by every process (each event folded once), and resumes after a restart. `Bucket`, `Get`, `Settle` and `Folded` resolve through it. Not built yet: dropping a superseded generation's bucket.

**Ephemeral signals.** A manifest's `ephemeral` (`apps.Ephemeral {topic, title, description, read, write?}`, keyed list `app.addEphemeral|updateEphemeral|removeEphemeral`) declares topics of signals that are never stored, keyed by a record of the entity type its `read` (and `write`, defaulting to `read`) entity actions name (`entity:channel.read`). A signal goes on the core NATS subject `eph.<tenant>.<appId>.<topic>.<key>` of the tenant's account (`installs.EphemeralSubject`). *Publish* (`live.publish`, in `ui.handler`, `server.action` and `prefab.logic` graphs; `installs.PublishEphemeral`) sends `{from, value, expires}` (`ttl` 5 s by default, at most 60 s) as the run's principal, if it holds `record.<write>` on the type and the type's row rule for that action lets it see the record. The live query **`live.ephemeral {app, topic, key}`** (`installs.EphemeralQuery`), refused unless the subscriber may read that record, gives `{<sender>: {from, value, expires}}`, the latest signal per sender as `upsert`s and a `remove` once its time passes; a browser follows it with `useQuery`, and *Subscribe to signals* (`ui.subscribeEphemeral`, `prefab.logic`) keeps it at a path of a prefab instance's state (`Handle.Subscribe` with that query). A subscriber sees only what is sent after it opens.

Tests: `apps/installs` `TestAppProjector` (counts per key, an update folding, a second process sharing the consumer, a restart resuming, an upgrade rebuilding a new generation) and `TestEphemeral` (a reader sees a signal and loses it after its time, a non-reader can neither follow nor publish, an undeclared topic is refused); `apps/ops` `TestEveryOpUndoes` covers the six new list commands.

## Changed in forge 40g
**Optional requirements.** A manifest's `requires.optionalApps` names apps it works with when they are installed, without needing them. Forge's CRM sample (`sales`) uses it to log Nexus messages and Calendar meetings as activities, and Tasks' action items can use it too.
- **Naming parts.** Parts and roles may name an optional app's entity types and queries as they name a required app's (`Requires.Uses`). `Requires.Optional(app)` is true for an app that is only optional.
- **Installing.** `apps.Missing` checks only `requires.apps`, so the app installs while its optional apps are missing.
- **Triggers.** A trigger that reads an optional app's types runs only while that app is installed. `Version.TriggerNeeds(id)` gives the optional apps a trigger needs:
  - every app whose entity type a node config's `entity` names, in the trigger graph or in a graph it names;
  - plus the trigger's own `needs` (`apps.Trigger.Needs`, checked to be optional apps).

  The jobs runner skips such a trigger while a need is missing. It also notes the app as a dependent of each need, so installing, upgrading or uninstalling the optional app reconciles the dependent apps' triggers again (`jobs/Triggers.go` `missingNeed`, `watchInstalls`). A trigger consumer made again when the optional app comes back starts at that app's install, so events from while it was missing are not replayed.
- **Checks.** `apps.CheckManifest` and `apps.CheckDocument` treat an optional app like a required one. Publishing still needs the optional app's entity types published in the tenant, since references are checked against them, and an export carries them in `appParts`.

Not built yet:
- connector-event trigger sources (`connections/Sources.go`) do not consider needs;
- an import where the optional app is missing is refused like one missing a required app.

Test: `go test ./features/jobs -run TestOptionalAppTrigger` (installing without the optional app starts no consumer; installing it starts the trigger; uninstalling it stops it).

## Changed in forge 40f
**An app's roles may name a required app's entity types** (Tony's decision, 2026-11-28). Forge's CRM sample (`sales`) requires `mail`, and its `matcher` role names `entity:mailMessage.read`, so its matching job, which runs as the app, can read Mail's messages.
- `apps.CheckManifest` accepts an action on a type of an app in `requires.apps`.
- At publish, `Version.Required` records each such type's owning app.
- `apps.AppRoles` scopes the action under that app's path (`app:mail/entity:mailMessage/record.read`).
- The `app` fence lets such a permission through: `authz.Role.NamesOn(action, path, seg)` is true when a scoped permission of the role names that app segment and covers the path. The browser's `permissions.ts` mirrors this (`namesOn`).
- The required app's own rules still decide by row (Mail's types allow `principal.kind == 'app'`).

**`ui.openEditor` opens another app's kind.** A kind that starts with `app:` (`app:mail:thread`) is passed through unchanged, so a page can open a required app's tab.

**Export** adds the related types of a required app's types to the document's check (`missingEntities`), so a role naming `mailMessage` does not fail on `mailAccount`.

Tests:
- `go test ./features/authz -run TestAppRoleReachesRequiredApp`
- `go test ./features/apps -run TestRoleNamesRequiredType`
- Forge `go test ./features/starter/crm -run 'TestMailMatching|TestPagesExportImport'`

**App panels** (Tony's decision, 2026-11-28). An app can show a view inside another app's page without either app requiring the other. Each panel runs as its own page, in its own app's context.
- **In the manifest.** A manifest's `panels` (`apps.Panel {id, host, prefab, title, description, reach}`) is a keyed list, changed by `app.addPanel`, `app.updatePanel` and `app.removePanel`.
  - `host` names a slot as `<app>:<place>`, such as `mail:thread`.
  - `reach` lists entity actions, any one of which a viewer needs to see the panel. It may name a required app's types, such as `entity:crmContact.read`. When left out, the app's own reach applies.
  - `app.publish` pins the panels' prefabs.
- **As a page.** Once installed, a panel is the page `<appId>/panel:<id>` (`installs.panelPage`, `ui.HostedPage`). It has its own app's pins, graphs, commands and queries, and the panel's reach.
  - The host gives every panel the same params. Each panel's root prefab takes the ones it declares and drops the rest.
- **The `app.panels` query** (`installs.PanelsQuery`) lists a host's panels as `[{app, id, page, title}]`, keeping only those the viewer may reach.
- **The `app.panels` primitive** (`{host, params, direction}`) draws them. Its browser renderer, `renderers/apps/AppPanels.tsx`, opens each panel as its own UI session with the host's params. It hands the panel's client actions to the hosting page (`UiSession.perform`), and a panel that fails to open shows nothing.
- **Navigation.** A navigate action now carries `app` (`ui.Action.App`), so a panel's *Navigate* opens its own app's main tab rather than the host's.

Tests:
- `go test ./features/apps/installs -run TestPanelsFor`
- `go test ./features/apps/ops -run TestEveryOpUndoes`
- Forge `go test ./features/starter/crm -run TestMailPanel`

## Changed in forge 40e
A page may read a query of an app it requires by `<app>.<query>` (Forge's CRM sample reads `crm.timeline` and `crm.pipelineTotals` of the `crm` library app). The checks find such queries by their data.query graph, `qry-<app>-<query>`:
- `manifests.DraftDocument` adds the graph of every query a prefab reads that is not a registered query, so `forge.check` and `CheckDraft` see it.
- `appservice` export (`requiredQueries`) adds the required apps' query graphs the prefabs read to `appParts`, at their last published version, so an export passes the blueprints-only check and imports where the required app is installed.
- `apps.CheckDocument` looks up `qry-<app>-<query>` with the dots as dashes, as `livenodes.QueryGraphID` names it.

Test: Forge `go test ./features/starter/crm -run TestPages` (`TestPagesCheck`, `TestPagesExportImport`).

## Changed in forge 30e
Forge's Tasks app (`taskboard`, part 30e) shows another app's records: it requires the Tasks library app (`tasks`) and its pages read and change `taskItem` and `tasksProject` records through `tasks.*` commands and queries.

- **An editor kind's subject may be a required app's type.** `entityOf` (`apps/installs/Pages.go`) takes the editor kind's `subject.type` as the page's entity when the app uses that type or requires other apps. The tab is then present on `record_<type>.<id>`, and its `record` holds that record for the `{record.…}` templates. Before this change only the app's own types counted, so such a tab's subject was the page itself.
- **The document check accepts a required app's queries.** A prefab query named `<requiredApp>.<query>` (such as `tasks.myDay`) passes `apps.CheckDocument` when the app's `requires.apps` names that app. The install still checks that the query exists, through `requires`.

## Changed in forge 26j-1

**App tools may return citable passages.** A manifest tool's function graph may return two outputs that are read rather than passed to the model as they are (`installs.resultOf`):
- `passages`: a list of `{id, title, text, link, entity, recordId, key}` (`installs.Passage`). Each one with text becomes one of the result's `tools.Result.Segments`, with source `app:<appId>`, its `Key` defaulting to its id. A chat round numbers them `[n]` like any passage, and a citation opens its `link` (a `workbench:` link) through the subject openers. The content keeps `passages` only as their count.
- `summary`: text, the line the chat shows for the call (`tools.Result.Summary`).

Every other output is the content as before. `nexus.readChannel` is the first to use it (`Nexus.md` › *Changed in forge 26j-1*).

**An editor kind's extra params reach its templates.** The params an editor kind takes beside its route's (`EditorKind.Params`) were given to its page prefab but not to its title and subject `details` templates; now `{params.<name>}` reads them there too (`kindPage`'s heading). Forge's Messaging tabs give `openedAt` from `params.message`.

## Changed in forge 26d-1: superseded projector generations are dropped

Each app projector generation a process resolves is written down under the family `app.<appId>` (`project.Projections.NoteResolved`, KV `resolved_projectors_<tenant>`). After each install event the `apps.projectors` follower drops every generation the install no longer runs: all of them once it is uninstalled. Dropping removes the generation's consumer and bucket (`DropResolved`, `DropProjector`), and it is idempotent, so every process may do it. `TestAppProjector` checks that an upgrade leaves one bucket. Projections reached only through a services proxy do not drop generations yet.

## Changed in forge 26l-2b

An import no longer requires a tenant to have the `appParts` of an app the document names only in `requires.optionalApps`: the app imports and installs without them, and its graphs read those types quietly (Records.md › *Changed in forge 26l-2b*).

## Changed in forge 87a: the manifest's `phone` section

Built 2026-12-08 (forge part 87a). `apps.Manifest.Phone` (`apps/Phone.go`) says how the app is laid out on a phone: `nav`, up to five bottom tabs (`MaxPhoneTabs`; plain routes with titles), `home`, `pages` (a route's `prefab` or `variant` on a phone, `PhonePage`) and `frame`. It is set whole by `app.setPhone {phone}` (an op, undone by setting the previous section; `ops.Items` item `phone`), followed by route renames like `nav`, and checked by `apps.CheckManifest` (problems at `manifest.phone.nav[0].route`, `manifest.phone.pages[0].variant`…: a route that is no page, a prefab not the app's or wanting props the route does not give, a variant the page's prefab lacks, more than five tabs). Publishing pins the phone prefabs with the rest, and the linter counts a page reached by the phone nav or home as reached.

The app runtime (`installs/Pages.go`, `mainPage`) reads the session's form factor: on a phone it opens at `PhoneHome()`, passes `PhoneNav()` to the frame, draws a page through `OnPhone` (the override's prefab or the page's prefab in the override's variant) and uses the phone frame when one is set; every frame gets the prop `formFactor`. A page without an override renders its desktop prefab with the compact renderers. Forge's starter *App frame* takes `formFactor` and is a top bar with `mui.bottomNav` tabs on a phone. Test a page on a phone with `ui.Options.Client` (`installs/phone_test.go`, `openOn`).

## Changed in forge 62e-2

A manifest tool's graph that declares the On call input `callKey` (`installs.CallKeyInput`) gets the call's idempotency key there (`tools.Call.Key`: a workflow step's `<step>-<item>`, the same however often the step is tried; empty from a chat or an agent). The input is left out of the tool's schema and whatever a caller passes under that name is replaced, so a tool that writes can name what it writes by the key (the gtm app's `gtm.sequenceEmail`).

## Built in forge 88a and 88b: the application catalog

Which applications a deployment has, which tenants each is offered to, and installing and uninstalling them in a tenant one administers. `features/apps/catalog` holds the extension point and models, `appcatalogservice` the operations (proxied like every service), `features/wiring/appcatalog.go` the wiring.

- **Packages** (`apps.package`): an app's id, name, requirements, a digest of its definitions and an `Install` function. Kinds: `app`, `demo`, `bundle`, `library` (installed with the apps that need it, never offered) and `root` (the root tenant's). The consuming application contributes them.
- **Offers** are the system's data, in the application database: `app_offers` (audience `none`, `all` or `selected`; no row is none) and `app_offer_tenants`. Setting one needs `appCatalog.offer`, on the application, which only a Super Administrator holds. Withdrawing one uninstalls nothing. The first start with the catalog offers each tenant the apps it has (`app_catalog_marks` records that it did).
- **What a tenant has** stays in its own stream (`apps.install`) and is read from there.
- **Installing** needs `app.install` on the tenant, signed in to it or not. What the app needs goes first and needs no offer of its own. It runs as the tenant's service principal, is audited as the person, and gives a person who is a member the app's installer role. An app the tenant published before is installed again as the tenant left it; *Update* (shown when `app_copies`' digest is not the package's) takes it to the package's definitions. Installing and updating both take the libraries the app needs with it, those missing or behind their package, before it, and an app whose libraries alone are behind shows *Update* too (forge 099-080): new pages may name what only the newest library has. A library no installed app needs has an *Update* of its own.
- **Uninstalling** keeps the records and is refused, by the `app.uninstall` command too, while an installed app requires the app.
- **`app.install`** asks `installs.Deps.Offered` and refuses a package the tenant is not offered; apps a tenant made itself need no offer, and the service principal (seeding, the catalog) is not asked.
- **Bundles**: an app that requires apps and has no parts of its own (`Manifest.Bundle`). It has no page, so the workbench shows no icon for it; its apps have theirs. An offer of it is an offer of its apps (`OfferedWith`). Uninstalling it leaves them unless `WithApps`, which takes out those nothing else requires.
- **REST** `/api/v1/apps/catalog/{list,offers,set-offer,offer-tenant,install,uninstall}`; live queries `apps.tenant {tenant}` and `apps.offers`, sent again on `svc.appcatalog.changed` and on the tenant's installs.
- **Base apps of a new tenant**: a library app every tenant has is seeded by its feature's `SeedTenant` (`wiring.Feature`), not by looping over the tenants in `Seed`: `wiring.SeedAll` runs it for every tenant at the start and, following authz's change announcement (`wiring.GrantChanges`), for a tenant created later (`TestSeedsTenantsCreatedLater`). `Seed` stays for work done once per process.
- **Browser**: Administration › Tenants has *Members* and *Applications* tabs; Administration › *Application catalog* sets every app's offer.

Offers and installs of the catalog are audited (`offer`, `withdraw`, `install`, `update`, `uninstall`) but are outside the operation log, so they have no undo.

## Changed in forge 88c: who an app is shown to, and roles the app gives

- **Who an app is shown to** (`installs.reachOf`): whoever may read records of one of its own entity types, as before. An app that owns none, such as Messaging over the Nexus app, is now shown to whoever may read records of the first app it requires that has some; only where there is none is it shown to everyone who may read the app's definition. `TestReachOf` in `installs/reach_test.go` covers it.
- **`byApp` on a manifest role** (`apps.Role.ByApp`, kept as `CustomRole.ByApp` and `Role.ByApp`) says that the app gives the role itself, on one record (a project's *Project admin*, a mailbox's *Member*), or holds it for its own work. Groups do not offer such a role (`RBAC.md` › *Built in forge 88c*); the app's own grants and the Share dialog work as before. Set it on every role that means nothing on the whole tenant.
- An app installed before its manifest had the flag keeps the manifest it was installed with, so its per-record roles are still offered to groups until it is updated. The base apps every tenant has (Tasks, Assignments, Time tracking) are never updated in place, so this lasts in tenants made before forge 88c.

## Changed in forge 170j-8: an app's Documentation link

`installs.Deps.Documentation(args, app)` gives the Volume file that documents an app (`volumeservice.DocumentOf`, `MultiTenant.md` › *Changed in forge 170j-8*). The app's main tab then has the link `workbench:volumeFile/<path, escaped>`:

- The runtime adds it as the last item of the frame's `nav` (`Help`, `Documentation` until forge 89n; icon `menu_book`). A frame that declares the prop `documentation` gets the link there instead and draws it itself, sending it to `navigate`.
- `app.navigate` to the link tells the browser `openLink` and leaves the app where it was. The workbench's `volumeFile` subject opener opens the file in the Markdown editor, at `?line=` when given.
- None without a document the caller may read, for a guest, on a phone, in a draft run or in an editor kind's tab, which has no frame.
- Test: `apps/installs` `TestDocumentationLink`.

## Changed in forge 099-070: a tab's title reads the page's state

An editor kind's `title` and its subject's `label` read `{state.<name>}` of the page prefab, as its `details` have since forge 7p-6. It is for a name the record alone does not hold, such as the other person of a direct conversation, which the page works out for its viewer.

## Changed in forge 73d-1: which apps are here

The node *Installed apps* (`apps.installed`, output `apps`, ids in order) tells a graph which apps are installed in its tenant, so that an app with `requires.optionalApps` offers only what works. It says nothing of what the caller may do in them: ask *May* (`authz.can`) for that.

## Changed in forge 74d-1: what the chat is given in place of an id

An editor kind's `subject` takes an optional **`id`** (`apps.Subject.ID`), a template like its label over the page's data (`{record.number}`). The workbench, the chat and the person's recent subjects are then given that in place of the record's id, on the record's own tab and where the app's main tab shows the record's page. Set it where the id itself opens something: an order's id is the address of its buyer's page (`Store.md`). Presence still uses the record, and the template must give something a person would recognize, since the chat names the record by it.

## Built in forge 88j-2: selling applications by subscription

A deployment may sell its applications: a paid subscription in one tenant's [Billing](Billing.md) offers its application, most often a bundle, to the customer's tenant.

- **The seller** (`app_seller`) is the one tenant whose Billing sells. A subscription in another tenant's Billing opens nothing, whatever it says.
- **What an item sells** (`app_sales`): each of the seller's items billed again and again may be joined to one application. The price stays in Billing.
- **An entitlement** (`app_entitlements`) per subscription holds its status, what it is paid until, when it first paid and when it stopped, and the tenant it is for. Only the follower of the seller's `billingSubscription` events writes what it says (`apps/selling`, `Subscribed`), each event once and in order (`Seq`), whichever process takes it. One that never paid nor began a trial gives nothing.
- **Whose it is** is said once by a Super Administrator, never guessed from an address or a name. The customer's other subscriptions joined to none go with it, and so do those it makes later.
- **Beside offers made by hand.** A tenant is offered an application if a person offered it **or** a subscription includes it. The two are kept apart, so ending a subscription never takes back what was given.
- **`Includes(tenant, app)`** answers whether a tenant has the use of an application and by what. A feature that is there only for those who have an app asks `wiring.AppIncluded`, never what is installed: *Send share* of the writing app does (81n-3).
- **Who**: `Sales`, `SetSeller`, `SetSale` and `JoinSubscription` need `appCatalog.offer` on the application, and each change is audited. No command, tool or import of a tenant writes any of it.
- **Seats** are not checked: a subscription's quantity opens the same as one.
- **REST** `/api/v1/apps/catalog/{set-seller,set-sale,join-subscription,pay-link}`; live queries `apps.sales` and `apps.standing {tenant}`, read again every minute too, since standing changes with the clock alone.
- **Browser**: Administration › *Application catalog* has the tabs *Offers*, with how many tenants pay for each, and *Subscriptions*; a tenant's *Applications* say what is included in a subscription and until when.

## Built in forge 88j-3: when a subscription stops

- **Grace.** A payment that fails, or a subscription that ends, starts 14 days (`catalog.Grace`) in which nothing changes but the notice. The people who may install the tenant's applications (`selling.Owners`) are told when it begins, three days before it ends and when it has ended, once each (`Told`), with a link to its applications (`workbench:tenantApps/<tenant>`), where *Pay now* opens Stripe's portal, or a new subscription where the old one ended.
- **Then its applications are held**: those of it, and what they need, that no offer, other subscription or base set of the tenant includes. A held application opens, searches and exports; a change is refused with `app_held` and a sentence saying why. Paying lifts it, within a minute at most in every process.
- **Where it is held back** (`authz/Holds.go`): `authz.Check` refuses every action that is not a read on what is under the application's path or of a type that belongs to it, and the service principal, which keeps its data right, is never held back. What passes no such check asks `authz.HeldFor(ctx, p, app)`: record writes and *Take back*, forms, Docs' pages, public pages and the pages' handlers. Work an application does outside itself runs in `authz.InApp`, so a connector call that sends or changes something is held with it.
- **Jobs and triggers** of a held application wait and go on from where they were; none is lost or marked dead.
- **What is somebody else's to do** goes on (`authz.DespiteHolds`): taking back a consent, canceling one's own booking.
- **Never held**: managing the application itself (its access, uninstalling it), and nothing is deleted or uninstalled.
- **A public page** of a held application says it is not available now and gives no reason.
- **Known gap**: the file of a held Docs page can still be changed as a file of its Volume by whoever may write the Volume.
- **A notice** over each page of the application (`StandingNotice`) says how it stands, with *Pay now* for whoever may pay, and that an owner can for the others.
- `TestKeeper` (`apps/selling`) runs two processes over one JetStream; `Holds_test.go`, `sales_test.go` and `jobs/appheld_test.go` hold the rules.

## Changed in forge 099-090: the Hello app is gone
*Hello*, the first application, written in Go to try the live core and server-driven UI, is no longer part of Axiom (Tony, 2026-12-27: *"Completely remove the hello app from Axiom"*). Nothing registers its app, pages, commands, queries, graphs or its resource type `hello`.

- **The tests keep it as their demo app**, in `backend/features/ui/livetest`, which has test files alone: the end-to-end tests of the live core, blueprints, records and prefabs over live connections run on it. The sections of `ServerUI.md`, `Blueprints.md` and `Records.md` that call it *the demo app* describe that code.
- **What it left in a tenant is hidden**, not erased (`apps/retired`, run for every tenant at the start by `wiring/retired.go`): the prefabs, graphs and entity types owned by `app:hello`, which are *Task list*, *Task row* and *Task*, made when somebody first opened its task list, and whatever people added to them as Hello's. The tasks typed there stay with *Task*: *Restore* in the Data Designer brings both back.
  - It is done once. The commands go under the request `retire-hello` in the operation log, and a part named there is left alone from then on, so what a person restored stays.
  - A tenant whose own application has the id `hello` is left as it is, and so is a prefab or an entity type something else of the tenant uses.
  - The counter's and the graph's events stay in their stream (`app_hello`), which nothing reads.
- **Saved tabs of it close**: a workspace saved before the upgrade may hold them (`frontend/common/src/ui/retired.ts`).
- **A deleted prefab no longer keeps another from being deleted**: `prefab.delete` counted a hidden prefab as using what it renders. `prefab.delete` and `prefab.restore` no longer check the definition either, so a draft that is no longer valid, such as one whose query is gone, can be hidden and brought back.
- **To retire another application written in Go**, add its id to `retired.Apps` and its editor kinds to `ui/retired.ts`.
- **Going back a release**: an older server has Hello again, with its counter; its task list opens empty until *Task*, *Task row* and *Task list* are restored. Coming forward again hides nothing more.

## Built in forge 97a-1: an update keeps what a tenant changed
A tenant may change a packaged application as it likes and still take each release's version of it (Tony, 2026-12-27: *"users at the tenant level being able to customize the included apps, but not get behind on whatever new features Trafno adds"*). Before, *Update* wrote the package over the tenant's drafts and was then refused, and publishing a commit left its changed parts behind.

**Our versions are a branch** (`apps/branches/Vendor.go`), as version control has a vendor branch.
- The branch `axiom` (origin `vendor`) of an application is written only by the server, with `app.vendor.put` (stores the parts) and `app.vendor.commit` (freezes them at the sequences they were stored at). Commits are named by the package's digest, so two processes starting together make one. A tenant that already has a branch of that name keeps it, and ours takes another.
- It is made at the first update **after the tenant changed something**. An application nobody changed is installed from the package as before and has no such branch.
- Its first commit is what the tenant last took: the parts as the server last published them, read from their histories (`lastServed`).

**An update** (`apps/updates`):
- `Changed` tells whether the tenant has anything to keep: a change in a draft, a commit, or a part whose origin cannot be told.
- `ReviewOf` works out in words, writing nothing, what is theirs, what is new, and the clashes: places both changed. `diff.Say`, `Where` and `Value` (`apps/diff/Words.go`) name things, never paths, and a long text is shown from shortly before it differs.
- `Take` commits what the tenant left uncommitted to `main` as its own, commits the package to `axiom`, merges it into `main` with the three-way merge of 19e, commits, publishes and upgrades. Each step is made only while it is still needed, so an update that stopped goes on where it stopped, in any process.
- With a clash nobody chose in, it stops before anything is touched (`updates.ErrClashes`). An update is taken or left whole.
- With `reset`, everything is the package's, and what the tenant had stays in the application's history.
- The package's parts are worked out by the commands seeding sends, in a dry run over what the tenant last took (`catalog.Package.Shipped`), so they are exactly what an untouched tenant would have.
- What comes with an application but is none of its parts follows it in `catalog.Package.Took` (forge 97b-1), run as the server each time the tenant's copy has come to the package, installed anew or merged. It must be safe to run again: an update it fails in is made again. Forge brings an application's requirement boards this way.

**The catalog** (`appcatalogservice`): `ReviewUpdate` (`POST /apps/catalog/review-update {app, tenantId}`) answers the application's review and one for each library under it that the tenant changed. `Install` with `update` takes `picks` (`{app, type, id, path, yours}`) and `reset`, and refuses with 409 `update_clashes`, naming the first, while something is to be chosen.
- *Administration › Tenants › Applications* shows it: *Update* lists *Yours, kept* and *New in this version* and asks which stays where both changed one thing; *Reset to Axiom's version…* (⋮) says what goes.
- *Install all* and *Upgrade all* there (forge 099-142, `editors/tenants/everyApp.ts`) send these same requests one application after another, each after those it needs. On `update_clashes` they pick the tenant's side of every clash and list them at the end.
- **A library whose release is not known is taken too.** A server's start puts some libraries (People, Tasks, Time tracking) into a tenant without recording their digest, so they counted as current forever, and an application whose new pages read something new in one could not be updated: Tasks 0.5.2 over the People of 0.5.1. Under an application such a library now counts as behind until it is taken once.

**Publishing a commit publishes its parts** (`manifests/Parts.go`): `app.publish {commit}` publishes, in the same commit, every prefab, graph and entity type of the application that differs from its published version. A change that breaks another published prefab is refused by name before anything is written, unless that prefab is published with it.

**Open pages follow an upgrade**: a session is told `page_changed` when its install moves (`ui.Page.Upgraded`), not at its next event, and the browser opens the page again at the same route.

**An application's own copy of a shared prefab**: a prefab of the tenant's library is not changed on an application's branch, since every application shares it.
- The tool and live call `app.adopt {app, prefab, branch?}` makes `<app>_<prefab>` there, `from: {prefab, version}`, and points the application's prefabs, pages, panels and phone layout on that branch at it. It is one request, and one undo.
- A later version of the shared prefab is merged into the copy from the version it was made of, or last merged with.
- `prefab.updateNode` takes `type` for this. An export leaves `from` out.
- Only prefabs are copied so, not shared graphs.

**Known limits**: publishing cannot be undone, so an undo does not take a whole update back; *Update* is offered when the application or a library under it changed, not when only a shared starter part did.

`Projections.History` reads a target's events one by one, leaving no NATS consumer behind: comparing an application reads the histories of all its parts, and a server allows a limited number of consumers.

Tests: `apps/installs` `TestUpdateKeepsChanges` and those beside it, `TestPublishCommitPublishesParts`, `TestOpenPagesFollowAnUpgrade`; `appcatalogservice` `TestUpdateBringsLibraries`; Forge's `starter/keep_changes_test.go` over every package.

## Built in forge 97c-2: one change, used and taken back

A person or an agent changes an application by changing one sentence of its requirements (Forge `RequirementsApp.md` › *Built in part 97c-2*). Each change is made on an app branch of its own. `features/apps/changes` takes such a branch the rest of the way; no model runs in it, and every step is made only while it is still needed, so a run that stopped half way goes on where it stopped, in any process.

- **`Land`** merges the branch into `main`, commits, publishes and installs, as the person who pressed. When others' changes were used meanwhile, the change is done again over theirs first (`replay`). It ends as *used*, with the commit; as *does not fit*, with nothing changed and the places named; or as *failed*, with the reason, such as work somebody left on `main` that is not committed.
- **`TakeBack`** takes one commit of `main` back and publishes and installs the application without it. What came after stays. When a later change stands on it, nothing is changed and that one is named.
- **`Weigh`** says how large a change is: its parts and operations, whether it changes what is kept (an entity type, the sample records) or removes something (a page, a part, an item of the manifest). Those do not go the short way.

The nodes, in the *Apps* category, registered in `wiring/appchanges.go`: *Capture change* (`change.capture`), *Redo change* (`change.redo`), *Use change* (`change.land`) and *Take change back* (`change.takeBack`). The last three run as the run's person, who needs `app.write`, `app.approve`, `app.publish` and `app.install` as for doing each by hand; an agent is refused by *Use change* and *Take change back* whatever roles it holds.

**Two changes to a shared prefab.** Each begins with a copy of its own (`app.adopt`), made on its own branch. `replay` compares what each did to the copy (`Change.Copied`), so the second goes into the first's copy rather than being told that the copy is there already (`replay/Adopt.go`).

**`forge.read` of a prefab gives `uses`**: each other prefab in its template, with its description and its properties' descriptions, so that a builder sets real properties without a read for each.

`apps/installs/changes_test.go` holds these to a real installed application (`TestLandAndTakeBack`, `TestLandSameThing`, `TestLandAtOnce`, `TestLandLeavesOthersWork`, `TestLandTwoCopiesOfOneSharedPart`, `TestPreviewWritesNothing`).

## Changed in forge 97c-3: the same change from two processes

`changes.Land` is called by a job, which may run twice, in two processes. The second may find the change's branch, or the branch it is done again on, already merged and closed by the first. It then begins again from what is on `main` and answers with the commit that holds the change, so each change is in once and both callers are told so. The same goes for taking one back.

## Built in forge 97d-1: an update taken change by change

An update of a packaged application (*Built in forge 97a-1*) was one thing: all of it, or none. Now a tenant may take some of it. What a person takes or leaves is a **change**, a set of places (`updates.Change {id, places: [{type, id, path}]}`) that belong together, such as those behind one sentence of the application's requirements; which places those are is the caller's to say.

- **Places** (`apps/diff/Some.go`): `diff.Places` names everywhere two definitions of a part differ, a list in another order as its path with `#order`; `diff.Some` is one definition with the places given left as the other has them. An item of a list left out stays out, whatever is inside it.
- **What is left out is part of what was taken.** `Package.Without` makes the release as if it had never had those places, and the vendor branch gets that. So the three-way merge never brings one back, and the tenant's branch keeps the list (`Vendor.Left`, each with a hash of what was left). The next package leaves the same places out again as long as they are as they were when they were left, and offers one again when it changed.
- **What stands on it is left with it.** A page that shows a part cannot come without the part. `along` tries the application without what is declined, as the publishing check would (`app.update.check` in a dry run), and adds the changes without which it does not stand. When none helps it says what is wrong.
- **Looking first.** `Stage` puts the application as it would be on a branch whose name begins with `update-`: drafts to preview and nothing else. It is never committed or merged, and `app.update.stage` replaces it whole.
- **Taking an update back** (`Back`) is an update to what was taken before. It undoes what the update's merge did on `main`, so what a tenant gave up for it comes back, and what they changed since stays. Where that stands on the update it is a clash like any other.

The nodes ***Review update*** (`update.review`) and ***Take update*** (`update.take`) do this for a graph as the run's person, who needs `app.install`. *Review update* gives the places, what is new and what was changed here in words, the clashes, what is left along, and what lies outside every change (*Always*). *Take update* does nothing twice, and refuses anyone but a person. `appcatalogservice.ReviewUpdate` and `Install` take the same `Choice`. A package names what follows its update with `Took`, such as the requirements boards that came with it.

`apps/diff/some_test.go`, `apps/installs/leave_test.go` and `services/appcatalogservice/impl/update_test.go` hold this to real installed applications: leaving a change, leaving it again with the next version, leaving what stands on it, taking the update back with work done since.

## Built in forge 97d-2: a change made over an update nobody took yet

- **A work branch.** *Review update* with *To change* on puts the application as it would be on a **new** branch that may be edited (`app.update.stage {work: true}`), so a tenant's change that no longer fits is made again over the new version before anybody takes it. Once the update is in, *Use change* lands that change as any other (*Built in forge 97c-2*).
- **Examples decide, not a model.** An `apptools.Example {title, prefab, props, shows, hides}` is one thing a sentence says, small enough to look at: that prefab with these props shows some words and does not show others. `forge.example {appId, branch, examples}` draws each once from the branch's drafts and tells for each whether it holds and why not. It changes nothing.

## Changed in forge 97e-1: what an update moves is moved

`diff.Merge3` kept a list in the tenant's order and put what the other side added at its end. An update that only moved a section of a page was lost without a word where the tenant had changed anything else on that page. The merge now puts lists in the order both sides gave them (`diff.MergeOrdered`'s way, `apps/diff/Order.go`): what one side moved or added stands where it put it, beside what the other changed. Where both put one list in another order the tenant's stays, and it is no clash, since there is nothing to choose between in words. App branches and games merge the same way. `TestMergeOrder`.

## Changed in forge 97g-1: merges that follow moves, and lists of a branch read once

- **A merge follows what one side moved.** Where one side moves a node to another parent and the other changes it, or both move it, the merged page has it once, where it was moved, with the other side's change (`diff/Moves.go`). Before, it could stand in both places.
- **A clash of an update names every change** of the tenant's bound up with it: `Clash.Changes`, the changes that touched the place and those that share another clash with one of them. `Clash.Change` is the last of them. Whoever takes one side of a clash must ask after all of them.
- **Listing a branch's parts** asks the store once. `live.Branching.Bases` is `Base` for a whole list, given main's values as the list found them; before, a server with thousands of blueprints was asked for each, twice, so `forge.check` on a branch took seconds. A part unchanged since its commit comes from the projection, not from its events.

## Built in forge 88j-5: applications only named people use

*Built in forge 88j-2* sells an application to a whole tenant. Some are for a few of its people only: `appbuilder`, an application without pages, is the use of everything that makes and changes applications. A tenant installs it, by hand or in a bundle, and its administrator names who uses it.

- **An action asks for a seat** (`authz.Action.Seat`, the application's id; `authz.Builder` is `appbuilder`): `app.write`, `app.publish`, `cognition.write|publish`, `records.write|publish`, `prefabs.write|publish`, `ui.design`, and `app.design`, which everybody holds by role and which stands for writing an application's requirements. `authz.Check` first decides as before; an action that is allowed is then refused with a sentence that says why, the code `needs_seat`, unless the person has a seat. A role is still needed, so a seat gives nobody anything by itself.
- **What stays open**: `app.read` and `app.install`, so everybody opens applications and an administrator installs and updates them. Using what was built needs no seat, whoever stops paying for building.
- **Who is asked.** People, Super Administrators and the only user of a new server too. An agent has the seat of the person it acts for, else of whoever made it. Background work and applications need none, so seeding, updates and jobs of the server's own go on.
- **What needs none**, for things people make while using an application: the entity types a page defines (`authz.ResourceType.SeatFree`, ids `ud_…`), the graphs of a person's own chat modes (`authz.SetSeatFree(made.OwnGraphs(…))` in `serve`), and what a feature does itself for a person under `authz.WithoutSeat(ctx)`, which it uses only where it decides what is made.
- **Without the package.** A deployment that ships no `appbuilder`, and a test without an application catalog, asks for no seat.
- **In a graph**, *May* (`authz.can`) gives `reason`, the sentence to show, beside `allowed`. In the browser `useCan` and `canIn` follow, at once when somebody is named or taken off.

**Naming people** is `appcatalogservice.SetSeat` (`POST /apps/catalog/set-seat {app, tenantId, userId, given}`) with `app.install` on the tenant, in the browser *People…* beside the application (`PeopleDialog.tsx`), kept in `app_seats` of the application database and audited. Whoever installs it first is named by that. Leaving the tenant ends a seat.

**How many** is what the tenant pays for. A `Sale` (*What is sold*) has `Seats`, the people one subscription includes, and an item may be `Extra`: it opens nothing and adds one person for each it is taken for, to a subscription that is running. Naming one more than that is refused (`no_seat_left`). When a subscription shrinks, those named first keep their seat and the rest show as not covered, so nobody has to be taken off. An application offered by hand has no limit. When the subscription itself stops, *Built in forge 88j-3* applies: 14 days more, then nothing can be built or changed and everything built keeps running.

Every process answers from memory and follows changes through the application catalog's notices.

**A new action that makes or changes a definition sets `Seat: authz.Builder`**; never check for the application in a command, and never keep a list of who may build elsewhere.

Tests: `authz/Seats_test.go`, `conversation/made/seats_test.go`, `records/Seats_test.go`, `appcatalogservice/impl/sales_test.go`; Forge's `TestBoardsWithoutASeat`.

## Built in forge 88m: subscribers, and discounts

What is sold by subscription (*Built in forge 88j-2*) is seen and changed from the root tenant, for every tenant at once (`appcatalogservice/impl/Manage.go`, `apps/selling`).

- **`apps.sales`** also says, for each subscription, its quantity, whether it is of extra people, how many people it includes, its price, what it brings a month (`monthly`, in cents: a twelfth of a yearly price, less its discount while that lasts, 0 on a trial or when it is not paid) and its discount; the discounts made; and for each tenant and application only named people use, how many are named of how many (`named`).
- **Changes are Stripe's first.** `ChangeSubscription` (how many, ending when what is paid is over or not, a discount given or taken away), `SubscribeLink` (a page where the customer of a tenant that subscribes already takes something else), `SaveDiscount` and `StopDiscount` run Billing's own functions in the seller's tenant, as its Billing. What Billing keeps changes when Stripe's event arrives, never before, so a page says it is waiting.
- **Who**: `appCatalog.offer` on the application, as for the rest of what is sold; each change is audited. No tenant's role reaches them.
- **`manages`** is false while the seller's Billing is of a version without these functions: nothing can be changed until somebody presses *Update* on it there, and the page says so.
- **REST** `/api/v1/apps/catalog/{subscribe-link,change-subscription,save-discount,stop-discount}`. What Billing refuses comes back as it says it (409 `billing_refused`); anything else only as a failure, since it might name a key.
- **Browser** (`editors/tenants`): *Subscribers* above the tenants, and *Subscription* on each. `subscribers.ts` groups by tenant, or by customer where a subscription has no tenant yet.

Since forge 88m-3 `SaveDiscount` takes `Lasts` (`untilEnd`, `forever`, `months`) with `From` and `Until`, a subscription also says the discount planned for it (`nextDiscount`), and an empty `discountUntil` means it is kept while they subscribe.

`Billing.md` › *Built in forge 88m-2* and *Changed in forge 88m-3* have the discounts. Tests: `impl/manage_test.go`, `selling_test.go`, `subscribers.test.ts`; Forge's `TestBillingDiscounts` and walk `088m`.

## Changed in forge 97h-1: words that would stand twice

- **A merge that would say one thing in two places** is a conflict (`Conflict.Twice`): both sides added the same words to a page, each somewhere else. Whoever settles it keeps one side's. A review says *the same words, on …* (`diff/Twice.go`).
- `diff.Repeats(template)` gives the words that stand at more than one place of a page, and `forge.check` lists them as `twice`, beside its errors and warnings. They are no warning by themselves, since a page may show one or the other: whoever changed the page compares them with those from before the change.

## Changed in forge 099-120: sections of My day

A manifest query may be a section of *My day*: `{"name": "myDay", "graph": "qry-crm-myDay", "day": {"title": "Follow-ups"}}` (`apps.DaySection`; `app.addQuery`, `app.updateQuery {name, day}`, and `day: null` takes it out, each undone like any other change).

- **The query runs as the person**, so it reads only what they may, and must ask for only their own things. It is given those of `today`, `tomorrow` (dates) and `zone` that its spec names; publishing refuses one that requires anything else.
- **It returns** `{items: [{id, title, detail?, due?, link?}]}`. `due` is a date or an instant: what is before today is late, what is after tomorrow is dropped, and what has none stands last under today. `link` is a `workbench:` link; any other is dropped. At most 50 are shown for each tenant, with how many more there are.
- **It follows the installs** (`installs.FollowDaySections`): installing, upgrading or uninstalling an application changes everybody's day at once. A section the person may not read is left out.
- The CRM's `crm.myDay` is the example.

## Changed in forge 099-125: which applications are in My day

Every application in which something waits for a person has a section of *My day*, its query `<app>.myDay`:

| Application | Section | What it holds | Links |
|---|---|---|---|
| CRM | *Follow-ups* | the person's own, due by the end of tomorrow ([CRM.md](CRM.md)) | `crmContact`, `crmCompany`, `crmDeal` |
| Support | *Tickets to answer* | new and open tickets whose customer waits: the person's own and, for whoever answers tickets, those nobody has taken (of no team or of theirs); urgent first, then the longest waiting ([Support.md](Support.md)) | `supTicket` |
| Billing | *Billing* | for the Billing owner, bookkeepers and the tenant's Owner: invoices past their due date, quotes that expire today or tomorrow, and one row each with how many receipts, expenses, payments received and card payments are to be finished ([Billing.md](Billing.md)) | `billingInvoice`, `billingQuote`, `billing/<page>` |
| Approvals | *To approve* | requests that wait for the person's own decision, with when they are wanted ([Approvals.md](Approvals.md)) | `apprRequest` |
| Store | *Orders* | for whoever runs the shop, orders of the live shop: a payment the buyer's bank asks about (due when Stripe wants the answer), something to look at, things to send or get ready, services on their day ([Store.md](Store.md)) | `storeOrder` |
| Client work | *Clients* | of the person's own clients: reports made and not sent, social accounts that stopped working ([Clients.md](Clients.md)) | `cwClient` |
| Go to market | *Go to market* | the person's own content due by the end of tomorrow and still an idea or a draft, their posts held or failed, and sales emails that wait for their yes ([GTM.md](GTM.md)) | `gtmContentItem`, `gtmSequence` |
| Assignments | *Agents waiting for you* | questions agents ask the person, steps only they can do (not those that are a task already), changes held for their yes, and work stopped by its budget or time ([Assignments.md](Assignments.md)) | `asgAssignment` |
| Messaging | *Messages* | direct and group conversations with messages the person has not read, replies agents propose in their channels, open reports they moderate ([Nexus.md](Nexus.md)) | `nexusChannel` |
| Docs | *Comments for you* | comments assigned to the person and not resolved, on pages they may read ([Docs.md](Docs.md)) | `docsPage` |
| Time tracking | *Timesheets* | weeks of others that wait for a Time manager, and the person's own weeks that were sent back, with the note ([TimeTracking.md](TimeTracking.md)) | `taskboard/approvals`, `taskboard/time` |
| Budget | *Bills due* | bills that fall today or tomorrow in the budgets the person reads; the graph is private ([Budget.md](Budget.md)) | `budgetPlan` |

Forge's own applications add *Mail* and *Merges waiting* (Requirements); Calendar's events and Tasks' tasks are parts of the screen itself.

- **A section asks for the person's own things, or what only their role can settle**, never everything they may read: a tenant's Owner reads every ticket and mailbox, and is shown what is theirs to do.
- **Many small things are one row with their number** (*3 receipts to check*), which opens the page where they are done. Unread mail is one row for each inbox.
- **What tells people already is left out**: alerts, workflows, infrastructure. So is what is never due: Ideas and Story Desk remind nobody, on purpose.
- **A new application** with something that waits for a person has a section from the start. Its test shows it to who it is for, and shows somebody else nothing of theirs.
- The screen shows the first 5 of a section under each day, with *Show N more* (`shownOf` in `editors/myday/day.ts`).

Tested in Foundation by `TestComments` (docs) and `TestMyDay` (budget), and in forge by `TestMyDaySupport`, `TestMyDayBilling`, `TestMyDayApprovalsAndClients`, `TestMyDayGoToMarketAndStore`, `TestMyDayAssignments` (`starter/crm`), `TestMessagingMyDay` (`starter`), `TestPrivacyAndMembers` (`starter/mail`), `TestTimesheetsInMyDay` (`starter/taskboard`) and `TestMergesInMyDay` (`starter/requirements`).

## Built in forge 099-132: the check asks why a model is asked

`forge.check` (`manifests.CheckAll`) warns of each node of the app's own graphs that asks a model and has no *Why a model* (`ModelWarnings`): an app is logic wherever rules can decide. Where the reply's JSON schema holds only yes or no, numbers and choices from a list, the warning adds that logic often works that out. It is a warning, never an error, since whether a rule would do is a judgment. Chat modes are left out, being conversations with a model, and so are graphs of other apps and of the tenant. `TestShippedModelNodesSayWhy` holds the graphs Axiom ships to the same.

## Built in forge 97h-2: what was changed by hand

A person may change an app that came with Axiom in an editor or through the chat, without a requirement that says so. `changes.ByHand(args, deps, app, named)` (`features/apps/changes/Hand.go`), the node *Changed by hand* (`change.byHand`; handlers, queries, server actions, triggers and functions), tells that apart from what the app's changes did:

- It is **worked out each time, never kept**: every part of the app's `main` is compared with the version last taken from Axiom (`branches.AppOf`), and the places where they differ (`diff.Places`, the form merges and operations name places in) are left out where a change given as `named` touched them (`replay.Change.Touches`). `named` are the changes in use that have their sentence, `[{id, change}]`, which the caller keeps; Foundation keeps no list of them.
- What is left is grouped by **the thing changed**: a node of a page part, a field, an item of a keyed list, or all of a graph. Each is a `Hand`: `id` (the same for as long as the same thing differs), `hash` (new whenever what it holds changes), the part's `name` and the `thing` in words, `lines` (each difference in words, from `diff.Say`), `pointed` (a page part's node as pointing at it in the running app names it), `places`, who changed it last (`by` or `agent`, `actor`, `at`, read from the part's history; the server's own operations, such as seeding, are nobody's), `change` (its operations and the part before and after, as *Capture change* gives a change), and `data` and `removes`.
- Given a `change`, the node also gives `touched`: the things by hand that the change would change too, for asking before a build writes over one.
- An app **made here and taken from nowhere** has no version to compare with, so nothing of it is by hand. The node gives nothing, and `may` false, to somebody who may not read the app.

`replay.OnMain` gives a part's operations on `main` with who did each and when.

**Fixed with it**: *Review update*'s `Yours` (the changes without a sentence on an update's page) also listed changes to a page part's nodes that had a sentence, because it compared paths of two forms. It now leaves out by the same places as above.

Deleting: nothing is kept, so there is nothing to delete. What was changed by hand stops being listed when it is put back as it was, or when a change in use says it.

## Changed in forge 60d-3: who is offered an app
A manifest may say who is offered the app: **`reach`**, a list of entity actions (`entity:supAddress.read`), any one of which a person needs. Without it, the rule is as before: whoever may read records of one of the app's own entity types, or of the app it is built on. Support needed it: every member may read the tickets they asked for, and is still not one of its team.

- It decides who sees the app's entry and may open its pages, and gives nobody any access: records are guarded by roles as always.
- It is set by `app.setInfo {reach}`, undone as any other change, and checked like a panel's (`manifest.reach[n]`: an action of an entity type the app has or requires).
- An older server ignores it and offers the app by the usual rule.
- Code: `apps.ReachOf`, `installs.reachOf`. Tests: `installs` `TestReachOf`, `ops` `TestEveryOpUndoes`.

## Parts of other kinds (forge 98m-1)

An app's parts were prefabs, graphs and entity types. A feature can now register another kind of part, and an app that owns one publishes, exports and imports it with the rest. The three built-in kinds are as they were and are not registered.

- **The point** is `apps.PartKinds` (`features/apps/PartKinds.go`). A feature registers an `apps.PartKind` from its own wiring: its id (none of `prefab`, `graph`, `entity`), the name people read, and five functions.
- **Pin** is asked by `app.publish` (`manifests.pinKinds`) with the manifest and the graphs the version copies. It answers with the version of each part the app version holds, events for the publish's batch (each with its own target, so a part is published or kept in the same commit as the app) and problems that stop the publish, at `parts.<kind>.<path>`. What it pins is `apps.Version.Parts`, by kind and id. The graphs it is given are the version's own copies, so it may write a pinned version into a node's configuration there.
- **Read** gives a part at its pinned version as an `apps.OtherPart` (`id`, `version`, `name`, `owner`, `publishedAt`, `definition`, which is the kind's own JSON). The exporter puts it in the document's `parts`, `tenantParts` or `appParts` by its owner, under `other.<kind>`.
- **Check** is what is wrong with a document's part. The document check also names a part of a kind this server does not have, and one that is in the wrong group for its owner.
- **Have** says whether the tenant has a part of that id and whether it is the same, so an import's plan lists it as new, the same or a duplicate to overwrite or keep (`<kind>:<id>` in `overwrite` and `keep`).
- **Write** brings a part into the tenant by commands, before the document's graphs, which may name it. The app published at the end of the import pins what was written.
- A part takes its owner from `OtherPart.Owner`, never from its definition: an app imported under another id owns the parts of the document's app.
- `PartReader` is how a kind reads the tenant: the principal and a projected value by projector and key. At publish it reads what the publish itself is about to publish.

Not done here: the draft's part list (`app.describe`) names only the three built-in kinds, so a feature shows its own parts in its own place; deleting an app hides nothing of a registered kind, which its feature decides.

A server that does not know `Version.Parts` or a document's `other` ignores them, and a version or document without them is as before.

Tests: `go test ./features/apps/installs -run TestPartsOfARegisteredKind`, with a stand-in kind registered by the test.

### On a branch, and in an update (forge 98m-5, 98m-6)

A part of a feature's own kind is changed on a branch of its app, merged, taken back and updated as the app's other parts are, once its feature does two things:

- **Its projector is `Branchable`**, with `NoBranch` on the commands that are main's alone.
- **It calls `diff.Declare(type, diff.Kind{…})`** from its wiring (`features/apps/diff/Declare.go`). The type's state is then its definition, as a game's is, with its owner at the top (`owner: "app:<id>"`), and the kind says:
  - `Kept`: the fields that are only kept about a part. A diff leaves them out, and a merge, a discard and taking a commit back leave them as they are where the state lands (`branches.Rekept`).
  - `Keys`: the field each of its lists of objects is keyed by, so a merge joins two lists item by item.
  - `Strip` and `Landed`: what is kept inside the definition (a counter on each item of a list) is taken out of a diff, and put right in a state about to be written.
  - `Name` and `Say`: what a part is called, and one change of it in words, for a review of an update or a change.

What follows from a declaration, with no more code:

- A branch of the app may change the part, and no other app's (`branches.ownerOf` reads a top-level owner).
- Main has no uncommitted change when only what is kept about a part moved.
- An approval of a merge counts the part as logic, as a graph is.
- `app.merge.resolve`, `app.discard` and the commit queries take any part type.
- `updates.Take` merges a package's part with what the tenant changed. What the tenant took of it is what the server itself last did to it, since such a part is not published.
- `replay.DeclareSections(command, {argument: path})` lets a command's argument that replaces a value whole be merged with what is there when a change is done again.

Tests: `go test ./features/apps/diff -run TestDeclaredKind`, and `go test ./features/apps/installs -run 'TestPartOfARegisteredKindOnABranch|TestUpdateBringsAPartOfARegisteredKind'`.
