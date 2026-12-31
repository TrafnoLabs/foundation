# RBAC: resource-based access control, roles and the Role Editor

## Context
[MultiTenant.md](MultiTenant.md) defines tenants, users and memberships, and gives every request a principal, carried as a JWT in `ServiceArgs`. This document defines **what that principal may do**. Access is fine-grained and **resource based**:
- a permission names a resource type and an action;
- a role is a named set of permissions;
- a role is granted on a **resource**, not globally, and applies to that resource and everything under it.

Some examples:
- A user is granted *Editor* on tenant A. They can write in tenant A and cannot see tenant B at all.
- A user is granted *Tenant Administrator* on the application. They can create and delete tenants.
- A user is granted *Viewer* on one Volume in tenant A, without being a member of anything else there.

Built: the `authz.Check` seam (slice 1), interim admin-only rules (slice 10), and in slice 11 the real check over role grants, the built-in and custom tenant roles, `authzservice`, the Role Editor, the Share dialog and tenant and user scopes in Settings; slice 12 checks `secret.*`; forge 88c adds [groups](#built-in-forge-88c-groups). `authz.Filter`, the audit viewer, shares on files and graphs, and the rest are in [plans/RBAC.md](plans/RBAC.md).

## Decisions
1. **Who may edit settings** (asked before slice 11): the app scope needs `config.write` on `app` (*Super Administrator*); a tenant scope needs `config.write` on `tenant:<id>` (*Owner* and *Administrator*); every user writes their own user scope. Secret fields also need `config.writeSecrets` on the scope's resource (and, at the app scope since slice 12, `secret.write` on `app` instead).
2. **Deny rules** (asked before slice 11): allow-only. Narrow access by granting on a smaller resource instead.
5. **Tenant Administrator and content** (asked before slice 11): no content. *Tenant Administrator* manages tenants and their memberships; reading a tenant's content needs a grant in that tenant. *Super Administrator* still sees everything.
7. **The `Admin` flag** (asked before slice 11): a one-time migration grants *Super Administrator* on `app` to every user with the flag, and the flag goes. *Application Administrator* is a separate, secrets-only built-in role, which *Super Administrator* includes (Secrets 5). New members get *Editor* on their tenant by default, and a tenant's creator gets *Owner*.

Question 3 (groups) is answered by [forge 88c](#built-in-forge-88c-groups). Questions 4 (custom system roles) and 6 (time-limited grants) wait for a decision after seeing slice 11; see [plans/RBAC.md](plans/RBAC.md).

## Resources
Resources form a tree, and each resource has a path:

```
app
├── tenant:<id>
│   ├── volume:<id>
│   │   └── file:<id>
│   ├── chronicle:<id>        (owned by a user; see "Ownership")
│   ├── conversation:<id>
│   ├── graph:<id>            (Cognition graphs)
│   ├── prompt:<id>
│   ├── nexus:<id>
│   ├── tool:<name>
│   └── config:<section>
└── config:<section>          (app scope)
```

- **Inheritance**: a grant on a resource applies to everything under it. *Editor* on `tenant:A` covers every Volume in A.
- The tree shows the resource types the design names; `graph`, `prompt`, `nexus` and `tool` are not declared yet.
- **Resource types are an extension point** ([Contributors.md](Contributors.md)). Each feature declares its resource types and their actions on `authz.ResourceType`:
  ```go
  type ResourceType interface {
      Name() string       // "volume"
      Parent() string     // "tenant"
      Actions() []Action  // read, write, create, delete, share, …
  }
  ```
  The Role Editor builds its permission matrix from these contributions, so a new feature's permissions show up with no editor changes.

## Permissions and actions
A permission is `<resourceType>.<action>`, for example `volume.write` or `tenant.create`.

**Common actions** (a type declares the ones that apply to it):

| Action | Meaning |
|---|---|
| `read` | see and open it |
| `write` | change its content |
| `create` | create children of this type under the parent |
| `delete` | delete it |
| `share` | grant others access to it |
| `moderate` | approve or reject shares and flagged content |
| `execute` | run it (Cognition graphs, tools) |
| `admin` | change its settings and the grants on it |

**Type-specific actions**, for example:
- `tenant.create`, `tenant.delete` (held on `app`);
- `tenant.manageMembers`;
- `chronicle.shareGlobal`;
- `graph.publish`;
- `tool.approveWrite` (approving `write`/`external` tool calls; see [Tools.md](Tools.md));
- `usage.viewAll` (other users' usage);
- `config.writeSecrets`;
- `logs.read` (your tenant's logs), `logs.readAll` (every tenant's), `logs.ingest` (forwarding your browser's records; every user needs it) and `logs.setUserLevel` (full logging for one user, held on `app`); see [Logging.md](Logging.md).

## Built in slice 1
- **`features/authz`**: `authz.Check(ctx, principal, action, resource) Decision` allows everything, with the reason "access control is not enabled". `Decision.Err(action, resource)` is nil when allowed, and otherwise an `access_denied` error to fail with `authz.Status` (403):
  ```go
  if err := authz.Check(args.Context(), args.Principal, action, resource).Err(action, resource); err != nil {
      return Response{Common: *args.Fail(authz.Status, err)}
  }
  ```
- Resource paths are strings built with `authz.Resource("volume", id)` and `authz.Tenant(principal)`, for example `tenant:1/volume:42`.
- `extensionsservice.ListPoints` is the first operation to check (`extensions.read` on `app`). Operations written before slice 1 do not check yet; each gains its check when its resource type is declared on `authz.ResourceType`.

## Built in slice 10
Identity made multi-user use possible before RBAC, so `authz.Check` gained interim rules (MultiTenant.md question 5). Slice 11 replaced them with real grants (see [Built in slice 11](#built-in-slice-11)).
- An **anonymous** principal (no session once accounts exist) may only do `session.*`: status, setup, sign-in, refresh and sign-out.
- A **service** principal (background work) may do anything.
- **Admin-only** (`authz.AdminOnly`), for a principal whose `Admin` flag is set (the user's app-level flag; `LocalPrincipal` has it):
  - `tenant.*` and `user.*`;
  - `logs.setUserLevel` and `logs.readAll`;
  - `config.write` at the app scope.

  Everything else stays allowed. The last three were added beyond the question's answer, because without them every member could read every tenant's logs and change the app's settings, including its secrets. They are decisions to review after seeing it, and the app-scope `config.write` rule anticipates question 1.
- The user's own actions are `account.update` and `account.switchTenant`.

## Built in slice 11
What was decided while building, beyond the answers to questions 1, 2, 5 and 7 (and Secrets 5).

**The check** (`features/authz`)
- `authz.Check` keeps its signature. `serve.go` installs a `Policy` (`authz.Install`) once the registry is complete, and `Check` evaluates against it. Before a policy is installed (tests of other features), every principal but an anonymous one is allowed.
- **Evaluation**, in order:
  - an anonymous principal may only use `session.*`;
  - a service principal may do anything;
  - an action of the `self` class needs no grant;
  - an action on a user-owned type (`ResourceType.Owned`) is allowed when the resource path names the principal (`…/user:<id>/…`): the implied *Owner*;
  - otherwise a grant must cover the path (the grant's path is the resource or an ancestor; `app` covers everything) with a role holding the action, and must not have expired.
  - An undeclared action is denied, with one warning logged.
- **Resource types are a point**: `authz.ResourceTypes` (`authz.resourceType`). Each feature declares its types in a `ContributeAccess(reg)` (`identity`, `config`, `logs`, `usage`, `conversation`, `chronicle`, `retrieval`, `cognition`, `kbservice`; `authz` declares `role`, `grant`, `secret` and `extensions`).
  - An `Action` has a `Class` (`read`, `write`, `create`, `delete`, `share`, `moderate`, `execute`, `admin`, or `self`) and `On` (`app` or `tenant`, the default): where its grant must be held.
- **Built-in roles are defined by classes**, so a new feature's actions join them with no role changes. They have reserved IDs 1 to 9, which grants name like custom roles:

  | Role | On | Holds |
  |---|---|---|
  | *Super Administrator* | `app` | `*`: every permission |
  | *Tenant Administrator* | `app` | every `tenant.*` and `user.*` action |
  | *Application Administrator* | `app` | `secret.list`, `secret.write` |
  | *Global Moderator* | `app` | app-held `moderate` actions (`chronicle.moderateGlobal`) |
  | *Owner* | tenant | every tenant-held action |
  | *Administrator* | tenant | every tenant-held action but the `delete` class |
  | *Moderator* | tenant | `read`, `moderate` |
  | *Editor* | tenant | `read`, `write`, `create`, `execute` |
  | *Viewer* | tenant | `read` |

  *Administrator* holds `write` and the rest because of the no-escalation rule below: without them it could not grant *Editor*.
- **Grants** (`RoleGrant`: user, role, resource path, granted by, optional expiry), **custom roles** (`CustomRole`, per tenant) and **`AccessAudit`** live in the application database. Every grant, revoke and denied check of a changing action (any class but `read` and `self`) is audited. There is no audit viewer yet.
- **No escalation**: granting or revoking a role on a resource needs `grant.write` there *and* every permission of the role there (`Policy.MayGrant`). A custom role may hold only tenant permissions, and only ones its author holds. Permissions of a type pinned to another tenant (`typ.Tenant`, as the root tenant's infrastructure types are) are not asked for, since nobody can hold them there (forge 88a, `Pinned_test.go`).
- **Scope rules**: an app role is granted only on `app`, a tenant role only on a tenant or below, and a custom role only in its own tenant. Only members of a tenant are given roles in it. Grants are managed from within the principal's tenant (or on `app`), so a tenant's roles are changed while working in it.
- **Caching**: the policy caches each user's grants and every role, and drops the cache on any change (one server). The token's `PolicyVersion` is not checked yet.

**The administrator flag becomes grants** (question 7)
- `identity.MigrateRoles` runs at start. While the `users.admin` column exists, it grants *Super Administrator* to each flagged user, *Editor* to every member (*Owner* to user 1 on the default tenant), and drops the column.
- While no user exists, the reserved user 1 holds *Super Administrator* and *Owner* of tenant 1 (`identity.Bootstrap`). That is single-user mode's implicit principal, and setup's first user inherits it.
- `Principal.Admin` and the token's `adm` claim are gone. `User.SuperAdmin` is read from the grants, and the DTOs' `admin` became `superAdmin`.
- A new member gets *Editor* (`identity.DefaultMemberRole`). A tenant's creator becomes its first member and *Owner* (`identity.CreatorRole`). Leaving a tenant, or its deletion, revokes the grants in it.
- One *Super Administrator* always remains, and an enabled one at that (`409 last_admin`).

**Where checks moved**
- **Settings**: `config.read` is `self`. `config.write` is `admin`-class on the scope's path (`app/config:<id>`, `tenant:<id>/config:<id>`, `user:<id>/config:<id>`); `config` is user-owned, so everyone writes their own user scope. A patch touching a `secret` field also needs `config.writeSecrets`.
- **Volumes**: kb operations check `volume.read`/`volume.write` on the Volume holding the folder (`volumeservice.Resource`: `tenant:<id>/volume:<marker id>`), else `kb.read`/`kb.write` on `tenant:<id>/kb`.
  - Collaboration opens a file with `volume.read`. Without `volume.write` the file opens read-only: the room drops the connection's updates (but a read-only writer's seed), ignores its saves, never sends it tool edits, and hands the writer role to a writable connection that joins.
  - The `library` source drops chunks of Volumes the caller may not read.
  - The kb tools check the Volume of the file.
- **Personal resources**: `conversation.*`, `chronicle.read|write|share`, `account.*` and `logs.ingest` are `self`; their services already scope to the owner.
- **`logs.read`** is now `admin`-class, so the Log Explorer is for a tenant's *Owner* and *Administrator*. Before, every member could read it.
- `tenantservice.List` without `tenant.list` returns the principal's current tenant when they may add members there, so a tenant's *Owner* or *Administrator* sees the Tenants editor. Adding members still needs `user.list` (*Tenant Administrator* or *Super Administrator*).

**`authzservice`** (`/authz`: `GET me|resource-types|roles`, `POST roles/save|roles/delete|grants|grant|revoke|explain`) and `src/services/Authz.ts`. `me` returns the principal's grants with their roles' permissions (`*` expanded), the `self` actions and the owned types. `src/session/permissions.ts` mirrors the check in the browser: `useCan()` and `canIn(ctx, …)` for a command's `when`. The Editors view now passes `{ can, tenantId }` in place of `{ admin, tenantId }`.

**The Role Editor** (Administration › Roles, `src/editors/roles/`, shown with `role.read`)
- **Roles** lists the application, tenant and custom roles. A role shows its **permission matrix**: a row per resource type grouped by feature, a column per action class, a checkbox per declared action, with row and column toggles and a filter by type, by what an action does or by permission name (forge 099-053). Tenant roles leave out app-held actions.
- *Duplicate* makes a custom role from a tenant role (keeping only what the author holds). Custom roles are saved with a revision (409 `role_conflict`) and deleted with their grants.
- **Grants** lists who holds the role and where, and grants it with the resource picker (`ResourcePicker`: this tenant, its folders outside Volumes, or a typed path) and an optional expiry.
- **Access checker**: a person, an action and a resource, answered with the decision's reason (for example "Editor granted on tenant:1/volume:42 by user 1 on 2026-10-23").

**The Share dialog** (`src/components/share/ShareDialog.tsx`) lists and edits the grants on one resource, and lists the grants that apply from above, read-only. It is used from the Volumes editor (*Share volume*) and the Tenants editor (*Roles…*, current tenant only). The Tenants editor's members show their roles.

**Settings scopes**: the App, Tenant and User toggles are live. Settings opens at App for those who may write it, else at User. A section the user may not write at a scope shows *Read-only*, with every control disabled. The browser now reads settings at the user scope by default (`useConfig`, `useSetting`), so tenant and user overrides apply.

**Chronicle sharing and moderation**: see [MultiTenant.md › Built in slice 11](MultiTenant.md#built-in-slice-11).

**Verified**:
- Go tests: the policy (inheritance, expiry, tenant isolation, *Tenant Administrator* without content, owned settings, no escalation, the last *Super Administrator*, leaving a tenant), the migration and bootstrap, the entries table's shared rows, and the whole sharing flow.
- A curl walkthrough on a fresh data directory: setup, users, an *Editor* refused app settings but allowed their own, a *Viewer* refused a folder, granted *Editor* on one Volume and then allowed there but not outside it, a non-member refused a role, and the Access checker's reason.
- Headless Chromium, light theme only: the Role Editor (matrix, grants, a custom role saved, the Access checker), the Tenants editor's *Roles…* dialog, a Volume's Share dialog, Settings at App (read-only for an *Editor*) and User, a Chronicle shared globally from the entry editor, the moderation queue, and a *Viewer*'s Markdown file opened read-only (typing changes nothing).

### Decisions to review after seeing it
- *Administrator* holds every tenant permission but the `delete` class (not only `read`, `admin` and `share`), so that it can grant *Editor* under the no-escalation rule.
- Built-in roles are defined by action classes; a resource type's actions choose their class.
- Personal resources (conversations, your own Chronicles, your account, settings reads) need no grant, only membership.
- `logs.read` needs *Administrator* or *Owner*.
- Grants are managed only from within the tenant (or on `app`), and only members are given roles.
- A Volume grant only adds: browsing the folders still needs `kb.read` on the tenant.
- A read-only file is enforced by the room dropping updates; the views open read-only.
- Granting and revoking need every permission of the role (no escalation).
- Denied checks of changing actions are audited on every call, with no rate limit.
- The browser reads settings at the user scope.
- The DTO field `admin` became `superAdmin`.

## Built in slice 12
- **`secret.list` and `secret.write` are checked** on `app` by `secretsservice` ([Secrets.md › Built in slice 12](Secrets.md#built-in-slice-12)). The *Application Administrator* role holds only them, and *Super Administrator* includes them.
- **Secrets in Settings**: a patch touching a `secret` field at the app scope needs `secret.write` on `app`, *in place of* `config.write` and `config.writeSecrets`, so an *Application Administrator* sets the app's keys without being able to change any other app setting. At a tenant or user scope it needs `config.writeSecrets` there, as in slice 11; plain fields always need `config.write`.
- The bootstrap routes (`/bootstrap/status`, `/bootstrap/unseal`) need no session and no check: only an operator who may make SecretIDs for the server's AppRole in Vault can make a token the server accepts, and each token works once.

## Since slice 33
Forge 05c ([Apps.md › Built in slice 33](Apps.md#built-in-slice-33)): an installed app's roles are custom roles of the tenant marked with their app (`CustomRole.AppID`, `AppRole`, `Rules`), made and removed by the system with the install, and read-only in `roles/save|delete` (409 `app_role`) and the Role Editor (*App roles*). Their permissions are **scoped**, `<scope>/<type>.<action>` (`app:tasks/entity:task/record.read`), held only on that path below the tenant (`Role.HoldsOn`), and `MayGrant` checks each on its own path. A resource type may have a **fence** (`ResourceType.Fence`; `record` has `app`): a grant above a segment of that kind reaches past it only through the Super Administrator, *Owner*, *Administrator* and that app's own roles. `authz.RowRules` gives the row rules the roles allowing an action put on a resource. `GET /authz/me` carries `fences` and each grant's `app` and `crossesFences`, which `can` mirrors.

## Since slice 49

Features may contribute built-in tenant roles (`authz.ContributedRoles`, point `authz.role`; [Connectors.md › Built in slice 49](Connectors.md#contributed-built-in-roles)): fixed permissions, usually scoped (`<scope>/<type>.<action>`, held only on that path by `Role.HoldsOn`, as app roles' are), ids reserved from 100 to 999, listed with the built-in roles and neither edited nor deleted. Forge's *Mail administrator* (id 100) is the first: `config:mail/config.write` and `connection.read|use|manage` under `connectors:mail`. Such a role is granted beside a member's role, which holds the tenant-wide checks every command passes first. *Game author* (id 140, forge 393i-3) holds `game.read`, `game.write` and `game.play`, for an agent or a person who only works on games.

## Built in slice 51
Forge 07j, agent principals and roles granted on a record ([forge 007j-AgentPrincipals.md](../../forge/documentation/plans/archive/007j-AgentPrincipals.md); questions 1 and 2 answered with their proposals before building, 2026-11-20).

### Agent principals
- **A principal kind `agent`** (`features.PrincipalAgent`, `features.AgentPrincipal(tenant, agent, onBehalfOf)`; `Principal.AgentID`, `OnBehalfOf`, carried by `PrincipalRef` too, `String()` `agent:<id>`). It cannot sign in (`session.*` is refused) and has no password or session.
- **An agent is its record.** The records feature answers for agents (`authz.Agents`, set by `serve.go` with `authz.SetAgents(recordsdata.Agents{…})`): an agent is a record of an entity type with a **`principal` field** (computed, `kind: agent`, at most one per type; its value the record's own id, written by the create's decision). Its id is the record's, its name the record's title (renamed with it), its creator the record's `_createdBy`, and it is **retired when the record is deleted**: every check of a retired or unknown agent is denied. Nothing is minted or copied, so every process answers alike from the projections (`authz.FindAgent`, `authz.ListAgents`, `authz.AgentInfo{ID, TenantID, Name, Entity, App, CreatedBy, Resource}`).
- **Agents hold roles as users do**: `RoleGrant.AgentID` (with `UserID` 0; `AccessAudit.AgentID` too), `GrantArgs.AgentID`, `Policy.GrantsOfAgent`; `Check`, `RowRules`, `EffectiveFor` and `HasRole` read an agent's own grants. Grants are re-read after every change (`Changed()`), so **a revoked grant fails the agent's next check**.
- **Using an agent** (`agent.use`, the resource type `agent` fenced by `app`, checked on the agent's record path): its creator may, the service principal may, and anyone holding `agent.use` on the record (`authz.MayUseAgent`). `authz.AsAgent(ctx, p, id)` is the principal p runs work as: the agent, `OnBehalfOf` p's user (an agent's own `OnBehalfOf`, or the creator for the service and app principals).
- **Runs as the agent**: *Enqueue job*'s `As agent` pin and `jobs.Request.As` of kind `agent` (`job.enqueue` accepts it when the enqueuer may use the agent and `onBehalfOf` is theirs), and *Call graph*'s `As agent` pin (`cognition.ExecHooks.CallAs`, `cognitionnodes.AsAgentPin`). Every command, query, connector call (`connections.CheckAccess`) and tool call in such a run is checked against the agent's grants, never its creator's.
- **Audit and presence**: an agent's events carry `agentId` and `onBehalfOf` (`live.Event`, `UserID` 0) and the actor `agent:<id>`; the operation log records the op as its user's (`ops.Entry.Principal` = `onBehalfOf`) with that actor. `presence.SetAs` with an agent principal shows it for its user as an actor with its own name and colour (`Entry.AgentName`, `AgentColor`; `PresenceAvatars` draws the robot in the agent's colour, named "<agent>, for <user>").
- **An agent never holds more than its granter could give**: granting goes through `Policy.MayGrant` as the granter, whoever made the agent.

### Roles granted on a record
- A grant's resource may be one record: `tenant:<t>/app:<appId>/entity:<type>/record:<id>` (`authz.RecordResource`, `authz.RecordOf`). An app role granted there (`GrantableOn` already allowed it) applies, for `record.*` actions only, to its scope's entity types: **its own type, restricted to that record** (`record._id == "<id>"`, or-ed with the role's rule for the type), and **each type the role has a row rule for, restricted by that rule**; a type with neither gets nothing from it. Such a grant is always restricted in `RowRules`.
- **`principal.hasRole(role, record)`** in row rules (`authz.HasRole`): whether the principal holds the app role (its id in the manifest) on that record, or on the tenant or the role's app; `record` is an id as text or number, a relation's value `{id}`, or a list of them: `principal.hasRole('mailSender', record.account)`. **In an application's own rules and graphs a role's name is that application's role**, when it has one by that name (forge 099-144); another application's is named with it, `principal.hasRole('billing:owner', 'tenant')` (forge 55m-1), and a name the application has no role for is still looked for in every application. A rule is compiled as its application means it (`authz.RuleOf`) and shown to people as it was written. Row rules also see `principal.agent` and `principal.onBehalfOf` (ids as text), and `principal.kind` `agent`.

### Granting
- **`authzservice`**: `POST /authz/grant {agentId}` grants to an agent of the tenant in place of a member (400 `not_member` for an unknown or retired agent, `invalid_grant` with both), `POST /authz/agents {resource?}` lists the tenant's agents by name (`grant.read` on the resource), `POST /authz/explain {agentId}` explains for an agent (`grant.read`); grants carry `agentId`.
- **Nodes** (`features/authz/nodes`, `authznodes.Contribute`, category *Access*, in actions, triggers, handlers, function and agent graphs): *Grant role* (`authz.grantRole`) and *Revoke role* (`authz.revokeRole`) take an agent, a role (an app role's manifest id, the running graph's app's first, or a role id) and a record (`entity` + `record`) or `resource` (the tenant by default), as the run's principal through `MayGrant`; they leave by *Failed* with the reason. They write to the application database outside the event stream, so they are External (a sandboxed run stubs them).
- **The Share dialog and the Role Editor** offer agents beside people (`agentsFor`, ids `agent:<id>` in `grants.ts`, `granteeOf`, `granteeRequest`), with a robot icon; the Access checker explains for an agent too. A page's *Share* button opens the dialog on one record: the `share` UI action (`ui.Handle.Share(resource, title)`, the *Share* node `ui.share` with `entity` + `record`), handled by `AppHost`.

### Verification of slice 51
- `authz` `TestAgentGrants`: an agent's grant on one account gives it that account (`record._id`) and its messages (through `hasRole`'s rule), nothing on other types or apps; a grant on one connection gives `connection.use` there and not on another; a revoke fails the next check; the creator may use the agent and an Editor behind the fence may not; a retired agent may nothing.
- `apps/installs` `TestAgentPrincipals` (the Tasks app installed with an agent entity type, a *Sender* role and two tools): the agent record makes the agent (a command cannot set the principal field; renaming the record renames it); before a grant the agent reads nothing; with *Sender* granted on one task through `authzservice`, the agent sees only that task (`records.find`), changes it and is refused another (`record.update`), and the app's tools do the same as the agent while running as the owner for the owner; Eve cannot use or grant to the agent; the Share dialog's list has it; *Run in sandbox* as the agent decides the change and commits nothing; a revoke fails the next command; deleting the record retires the agent.
- `tools` `TestLoopLetsAnAgentWrite`; `records` `TestRuleHasRole`.

### Decisions to review after seeing it
- **Agents are read from their records, not minted** into a table: one source of truth and nothing to keep in step across processes. A deleted agent's grants stay, inert (its id is never reused); they are not revoked.
- **A record grant reaches other types only through the role's row rules**, never by the record type alone, and gives only `record.*` actions.
- **An agent's writes run without asking** (`tools.ApprovalAgent`; the Agent node offers an agent its write tools): its roles are the control (iteration question 5).
- **The grant nodes grant to agents only**; people are granted roles in the Share dialog and the Role Editor.
- **`agent.use` is checked when work is started** (a job enqueued, a graph called), not again when a delayed job runs; the agent's own grants are checked at every step.

## Changed in slice 54
Forge 7m ([Apps.md › Changed in slice 54](Apps.md#changed-in-slice-54)): an app principal may use the agents its own entity types define (`MayUseAgent`, by `AgentInfo.App`), and holds every action marked `Action.Apps` in its own tenant with no grant (`job.create`, so its triggers enqueue jobs).

## Changed in slice 56
Forge 7o ([forge MailApp.md](../../forge/documentation/MailApp.md#built-in-part-7o)): what the mail client's privacy and members needed.
- **`principal.owner`** in row rules: whether the principal holds the tenant's *Owner* role on the tenant, or is the Super Administrator (`authz.IsOwner`, from the cached grants). An app's type-level access rule can let Owners read what Administrators may not: an Administrator's grants are not restricted by app roles' row rules, so only the type's own rule (which everyone is held to) can hide records from them.
- **An app grants its own roles on its own records**: `Policy.MayGrant` allows an app's principal a role of that app (`Role.App`, its tenant) on a resource under `tenant:<t>/app:<appId>/…`, and nothing else (another app's role, a tenant role, the tenant itself, another tenant). The app's blueprints decide whom, after a command its roles allowed (Mail's trigger keeps an account's members' grants).
- ***Grant role* and *Revoke role* take a `user`** (a user id, or `user:<id>`) in place of an `agent`; revoking matches the grant's user and agent both.
- **The *Has role* node** (`authz.hasRole`, config or input `role`, input `record`, output `has`), in command and query graphs as well as actions, triggers, handlers, prefab logic (since forge 099-121), function and agent graphs: whether the run's principal holds an app role on a record or above it, as `principal.hasRole` tells in a rule. A command refuses what only a role allows with it (Mail's `draft.send` and *Mail sender*).
- Tests: `authz` `TestAppGrantsItsOwnRolesAndOwner`; Forge's `starter/mail` `TestPrivacyAndMembers` and `TestMailSender` over the nodes and rules.

## Changed in forge 7p-3
**An agent run's reach**: what an agent's run is about, so a host's tools can keep its writes there even where the agent's roles reach further (an agent holding *Member* on a shared mailbox may change any of its threads; a run on one thread should change only that one). Forge's Mail uses it ([forge MailApp.md › Built in part 7p-3](../../forge/documentation/MailApp.md#built-in-part-7p-3)).
- **`features.Principal.Reach`**: the run's subjects as record keys `<entity>:<id>`, separated by spaces (comparable, so the principal stays a value type); `ReachKeys()` splits them. Empty means not confined: a person, an app, or an agent run started without one. It **grants nothing**: access is still the agent's grants alone. `PrincipalRef` carries it as `reach`, so work an agent enqueues as itself keeps it.
- **Set by *Call graph***: an optional input `reach` (json: a subject `{entity, id}`, a list of them, or keys), read only with `As agent` (`cognitionnodes.ReachOf`). A malformed reach fails the call (through *Failed* with `catch`).
- **Never widened**: `authz.AsAgent` copies an agent caller's reach onto the agent it runs as, and *Call graph* refuses a different reach for a run that has one (*an agent's run cannot change its reach*).
- ***Current user*** (`live.currentUser`) also gives `kind` (`user`, `app`, `agent`, `service`, `anonymous`), `agent` (the agent's id as text) and `reach` (`[{entity, id}]`, an empty list when not confined). A host's tool graph reads `reach` and refuses a write outside it; what counts as inside (the subject itself, several selected threads, threads from the same senders) is the host's choice, made in its graph.
- Row rules do not see the reach yet: a host that wants the store itself to refuse writes outside the run could add it to `principal` in the rule environment.
- Tests: `features` `TestPrincipalReach`, `cognition/nodes` `TestReachOf`, `cognition/drafts` (Call graph's pins); end to end, Forge's `starter/mail` `TestTriageOnArrival` (an injected message's writes to another thread refused).

## Changed in forge 7p-4
Found while building Forge's Mail drafting and sending ([forge MailApp.md › Built in part 7p-4](../../forge/documentation/MailApp.md#built-in-part-7p-4)); question 1 of 7p-4 decided by the user (2026-11-22).
- **An agent may always know its own definition.** *Current user* (`live.currentUser`) also gives **`agentRecord`**: when an agent runs the graph, the record that defines it (its fields by id, with `_id` and `_entity`), read whatever the agent's own grants allow; `null` otherwise. A host's tool reads a setting of the agent from it (Mail's `mail.draftReply` reads `autonomy`). It comes from `authz.AgentInfo.Record`, which the records feature's agent directory (`recordsdata.Agents`) fills with the record's values; the field is never sent in `/authz/agents` listings (`json:"-"`).
- **A role's caution for agents.** A manifest role may carry **`agentWarning`** (`apps.Role.AgentWarning`), kept on the app role (`AppRole`, `CustomRole.AgentWarning` column, `Role.AgentWarning`, the roles API's `agentWarning`). The Share dialog shows it as a warning when that role is about to be granted to an agent (Mail: *Member* and *Mail sender*).
- **The Share dialog loads people and agents apart**: a failed people lookup (a single-user server has no tenant members) still lists the agents, and its error still shows.
- Tests: `authz` `TestAppRoles` (the warning kept with its role), `apps/installs` `TestAgentPrincipals` (the agent's record values with it); end to end, Forge's `starter/mail` `TestDraftsAndSending` (an agent whose autonomy is `suggest` refused, one whose autonomy is `draft` drafting).

## Changed in forge 15a
Agents search Volumes and memory ([ContextRetrieval.md › Changed in forge 15a](ContextRetrieval.md#changed-in-forge-15a)).
- **`authz.Action.Agents`**: an action every agent principal holds in its own tenant with no grant, as `Apps` is for apps. `retrieval.read` has it, so an agent can search at all; what it finds stays held to its other checks.
- **`authz.Action.AsMaker`**: an action decided for an agent by the grants of the person its run acts for (`Principal.OnBehalfOf`), never its own; a run acting for no one is refused. `volume.read` has it, so an agent never reads a Volume its maker could not, even when granted one itself. The plan named `authz.ContributeAgents` as the place; the flags on the actions were simpler and keep each feature's actions its own.
- **`features.Principal.MemoryOf`**: the person whose Chronicle memory an agent's run may search. It grants nothing else. `PrincipalRef` carries it as `memoryOf`, so work an agent enqueues keeps it. **Set only by *Call graph*'s `memoryOf`** input with `As agent`, checked by **`authz.MayRemember(caller, user)`**: a person may name only themselves, an agent's run only its own (never widened), and an app or the service any person (a host naming its subject's owner). `authz.AsAgent` copies an agent caller's `MemoryOf` with its reach.
- ***Current user*** also gives **`memoryOf`** (an agent run's, as text; empty otherwise) and **`owner`** (whether the user is the tenant's Owner, as row rules' `principal.owner`), so a command graph can keep a setting to Owners (Forge's Mail: a shared account's primary owner).
- Tests: `authz` `TestAgentRetrievalAccess`, `TestMemoryOfNeverWidens`; `cognition/drafts` (Call graph's pins).

## Changed in forge 15b
- ***May*** (`authz.can`, `authznodes`): whether the run's principal holds an action on a resource (the tenant by default), as `authz.Check` decides. For a page to show a control only to those who may use it (Forge's agent editor's *Customize*, which needs `cognition.write` and `cognition.publish`); every command is still checked.
- ***May on record*** (`records.can`, `recordsnodes`, forge 099-017): whether the run's principal may read, update or delete one record as the record commands decide: `record.<action>` on its entity type, then the row rules (the type's own and its allowing app roles') on the record as it is now; false for a record it cannot read. *May* checks grants only, so where every member holds a role whose row rule narrows it (the Dashboards maker's `record.update` on its own dashboards), a page asks *May on record* to hide controls from those the rule refuses (Forge's dashboard viewers).
- **`retrieval.vote`** (class write, `Apps`): voting on segments, which a host app's trigger does for a reviewer's outcome ([Tools.md › Changed in forge 15b](Tools.md#changed-in-forge-15b)).

## Changed in forge 18a
- ***Grants*** (`authz.grants`, `authz/nodes`) lists the role grants on one record, or on every record of an entity type, as `[{grant, user, agent, role, app, record}]`, where `role` is an app role's manifest id. An app's principal reads only its own roles' grants on its own records; anyone else needs `grant.read` there. A graph that keeps grants in step with records (Forge's Requirements app, which turns access rules into per-board grants) uses it to revoke what no rule gives any more, beside *Grant role* and *Revoke role*. It is tested through Forge's `starter/requirements` (`TestAccessRules`).

## Changed in forge 26j-4a: guests

- `Policy.Grant` refuses a guest of the resource's tenant a role `authz.GuestMay` rejects (`ErrGuestRole`): any role on `app`, *Owner*, *Administrator*, and an app's role whose manifest role lacks `guests: true` (`apps.Role.Guests`, kept as `CustomRole.Guests`/`Role.Guests`; the roles DTO gives `guests` for every role a guest may hold). A guest may hold the tenant's other roles like anyone, and gets none by default.
- `features.Principal.Guest` marks a user principal who is a guest in its tenant. A session's principal never is one. `authz.MarkGuest` sets it on a principal made without a session, and the jobs runner does so for every job's `as`. Row rules read it as `principal.guest`. It grants nothing.
- Who is a guest is identity's to say: `authz.SetGuests(identity.GuestFinder(appDB))`; with none set, nobody is a guest.

- The Share dialog marks guests (*· guest*) and offers a guest only the roles a guest may hold (`Role.guests` in `authzservice`'s roles) (forge 26j-4c).

## Changed in forge 26l-2a: roles every member holds

An app's manifest role may say `members: true` (`apps.Role.Members`, kept as `CustomRole.Members`/`Role.Members`): every member of the role's tenant holds it on the tenant without a grant, as an app's principal holds its roles (`authz.MemberGrants`, added to a user principal's grants in `Policy.grantsFor`, so `Check`, `RowRules` and `GET /authz/me` all see it). A guest holds it only when the role also says `guests: true`; agents and apps never do. Use it for what everyone in a tenant should read behind an app's fence, such as the People app's profiles (`People.md`); a type's own access rules still decide writes. `TestMemberRoles` covers it.

## Changed in forge 26l-5: roles every app holds

An app's manifest role may say `apps: true` (`apps.Role.Apps`, kept as `CustomRole.Apps`/`Role.Apps`): every app installed in the tenant holds it on the tenant without a grant (`sharedAppGrants` in `Policy.grantsFor`), so its jobs, triggers and public pages, which run as the app, read what the role covers. Keep it to reading what every member may read. Nobody else holds it by this, it cannot be granted, and `principal.hasRole` does not see it. The People app's *Reader* is the first. Tests: `authz/AppGrants_test.go`.

## Changed in forge 26l-2c

An agent of the tenant holds the app roles with `members: true` as a member does (`authz.MemberGrants` in `grantsFor`; never one without `members`), so channel agents and the Scheduler read People's profiles and away periods.

## Changed in forge 62m-2a

`authz.HasRole` (row rules' `principal.hasRole`) gives false for a retired agent, as `Check` already refused one: an agent whose record is deleted holds no role, whatever grants remain (a page keeper's, `documentation/Docs.md` › *Built in forge 62m-2a*).

## Changed in forge 49e-3

An app manifest's role may set `appRuns` (`apps.Role.AppRuns`, kept as `CustomRole.AppRuns` and `Role.AppRuns`): the app's own principal (its triggers and jobs) may then run, through `MayUseAgent` and `AsAgent`, any agent that holds a grant of that role, and no other agent. The run is still the agent held to its own grants, acting for the agent's creator. The Assignments app marks `assignee` so, to wake a parent's agent when a sub-assignment on another agent ends. Mark a role `appRuns` only when the app hands that role to an agent to do work the app must resume.

## Changed in forge 68e-1

A role may be `Pinned` to one tenant (granted only on `tenant:<id>`, `GrantableOn`, and ignored on any other path), `Fences` (crosses app fences as an Owner does) and `SuperOnly` (only a Super Administrator grants it, and never to a guest). The *Global spaces administrator* (120) is all three, pinned to the global tenant. `IsMember` in the global tenant asks `SetMembersAnywhere` whether the user is a member of some tenant (`Nexus.md` › *Changed in forge 68e-1*).

## Changed in forge 68s-2

A feature may **vouch** for one action that the grants deny: `authz.Vouch(action, id, voucher)` registers a `Voucher(ctx, p, resource) (reason, ok)` that `Check` asks only after the policy denied, for that action alone (a nil voucher removes it). The Nexus spaces vouch `volume.read` on the Volumes a space attaches for those holding a role in it (`Nexus.md` › *Changed in forge 68s-2*). A check that must stand on the principal's own grants (attaching a Volume) runs on `authz.WithoutVouchers(ctx)`, which vouchers' own checks run on too. Vouch only read actions, and keep a voucher cheap: it runs on every denied check of its action.

## Built in forge 88c: groups

A tenant's **groups** give people roles together instead of one at a time. A group has a few roles of its own (*Manager*, *Member* and *Reader* to begin with); each person or agent in it holds one; and its **access** maps each of its roles to at most one role per app and one tenant role. The Finance group's Manager might give Billing's manager and its Reader Billing's viewer, so a CFO is put in Finance as Manager and a CEO as Reader.

- **Where**: `authz/Groups.go` holds the tables (`TenantGroup`, `GroupRole`, `GroupMember`, `GroupAccess`, in the application database with the grants) and `authz/services/groupservice` the operations. `wiring/groups.go` wires them.
- **Evaluation**: nobody is granted anything. When a principal's grants are read (`dbSource.Grants`), `groupGrants` adds what their groups give as grants on the tenant (`RoleGrant` with ID 0 and `GroupID`, `Group`, `GroupRole`), so `Check`, row rules, `HasRole`, `GET /authz/me` and other processes see them with no change of their own, and each names the group it comes from. Access adds up across groups and direct grants: no group takes away what another gives.
- **An app's role is kept by the app's and the role's ids**, not by a role row, so access survives the app being uninstalled and gives its role again when it is installed again. A tenant role is kept by its id, and leaves every group when it is deleted (`ForgetRole`).
- **What a group may give** (`Policy.GroupMay`): a built-in tenant role, the tenant's custom roles and its apps' roles; not a role held on the application, one pinned to another tenant, one only a Super Administrator gives, or one whose every permission is held only in another tenant (the root tenant's infrastructure). An app's role whose manifest says `byApp` is left out too (`Apps.md` › *Changed in forge 88c*).
- **Who may**: every operation needs `tenant.manageGroups` on the tenant (Owners and Administrators). Putting someone in a group, taking them out, changing the role they hold or what a role gives also needs `MayGrant` for every role that would be given or taken, so an Administrator cannot make an Owner through a group.
- **New members**: a group may name one of its roles for every new member of the tenant (`JoinRoleID`; `identity`'s `AddMember` calls `Policy.JoinGroups`). Those already members are not added. Someone who leaves the tenant leaves its groups, and a deleted tenant's groups are deleted (`RevokeUnder`).
- **Not in groups**: guests, apps and other groups.
- **A copy of a group** (forge 88i): see *Changed in forge 88i*.
- **REST** `/api/v1/authz/groups/{list,save,delete,members,set-members,set-access,choices,person}`; live queries `groups.list`, `groups.members`, `groups.choices` and `groups.person`, sent again on authz's change announcement. Every change is audited (`AuditGroup`, on `tenant:<t>/group:<g>`); like grants, groups are outside the operation log and have no undo.
- **Tests**: `groupservice/impl/impl_test.go` (`TestGroupsGiveRoles`, `TestGroupsDoNotEscalate`, `TestGroupsSaveAndJoin`).
- **Who holds a role**: `Policy.HoldersOn(tenant)` is the grants on a tenant and what its groups give, and `GroupGrantsOn` the second alone; a lookup of a tenant role's holders asks those, not `GrantsOn` (`authz.Owners`, the members list's roles and `POST /authz/grants` do, so the Share dialog and the Role Editor show access through a group, read only).

## Built in forge 88d: the Groups screens

Administration › Tenants has a *Groups* tab (`editors/tenants/groups/`) for who holds `tenant.manageGroups`: the list, then one group with *People* (add several at once, change a role, take out) and *Access* (a row per application, a column per group role, each cell saved when it is chosen; adding an application starts each role with the app's role that fits its name, `suggest.ts`, and leaves a Reader empty where nothing only reads; adding a bundle adds its applications). *Access* on a person, in *Members*, in a group and in Administration › Users, opens `PersonAccess`: their groups with a role in each, changed there as on the group, and every role they hold with what gives it. Both are live queries, so a change on one shows on the other.

## Built in forge 88e: groups as audiences

`authz.TenantRoles` gives, beside a person's tenant roles, the ids of the groups they are in and of their role in each (their ids are unique among role ids), so `HoldsRole`, the *Tenant roles* node and row rules' `principal.holdsRole('role:<id>')` take a group or a group role wherever they take a tenant role. A group with no access counts too: the source gives each membership as a grant with no role (`RoleID` 0), which only `groupsOf` reads. `TenantRoleChoices` lists the groups after the roles, with `group: true`. What follows groups by a copy is told by `groupimpl.Deps.Changed` (`Nexus.md` › *Changed in forge 88e*).

## Built in forge 88f: open pages follow access

Being added to a group changes no record, so an open page used to keep what it had until it was reloaded. Now every live subscription runs again, with a fresh snapshot, when what its reader may do changes, and ends with the refusal when they may no longer read it (`live/subscribe`; before, a revoked grant left an open query running).

- `authz.WatchAccess(ctx, principal)` (`authz/Watch.go`) signals when that principal's grants, groups or a role they hold differ from before. It compares after every announced change (100 ms after the first, so one gesture is one signal), and a change to somebody else's access signals nothing. Service principals are never signalled, and neither is a grant running out by its date.
- `authz.me {}` is `GET /authz/me` as a live query; the browser's `permissions` (`useCan`, the side bar's apps) follow it.
- A subscription that ended with a refusal does not start again by itself if the access comes back; the page is reopened.
- A read of someone's grants that began before a change is no longer kept after it.

`TestAccessChangesRunQueriesAgain` covers a change of group role, of what the group gives, somebody else's change and losing access.

## Changed in forge 23e-5c

*Role holders* (`authz.roleHolders`, `authz/nodes/holders.go`) gives the people holding any of some roles on the tenant itself, by a grant or through a group, as user ids in text, sorted and each once; expired grants and agents are left out. A role is named by its id as text (`5` is Owner), an app role as `<app>:<role>` (`infrastructure:administrator`), or the running app's own role by its manifest id. An app's principal or the service may list them; a person needs `grant.read` on the tenant. It is for a trigger or job that tells people something (*Notify*'s recipients), never for deciding access: check access with `authz.Check`, *May* or *Has role*.

## Changed in forge 099-022

A person passes an app role they hold on to an agent they made, without `grant.write`: `Policy.MayGrantAgent(ctx, p, role, resource, agent)` allows a user to grant (or revoke) an app role of their own tenant to the agent whose record they created (`AgentInfo.CreatedBy`) when they hold every permission of the role on that resource themselves; otherwise it is `MayGrant`. *Grant role* and *Revoke role* decide with it, so a Marketer publishing a workflow (`fn-workflows-publish`) gives its agent `gtm:marketer` and, when she is a Tasks user, `tasks:user`, and the publisher's own roles bound what the workflow may do. Tenant roles, a role only a Super Administrator gives, another person's agent and granting a person still need `MayGrant`.

## Changed in forge 68w-1: a refusal reads as a sentence

`authz.Refusal(action)` is what a person is told when a check refuses them: *You may not see this here* for `record.read`, *You may not do that here* for `record.create`, `record.update` and `record.delete`, else *You may not `<action>` here*. `Decision.Err` gives it as its public text and a refused record write as its problem's `message`; the action a model needs is in the problem's `fix` (*it needs a role holding record.create on nexusPin records*), and the resource only in the log. Test: `TestARefusedWriteReadsAsASentence`.

## Changed in forge 68x: roles that come from the resource

For Nexus spaces (`Nexus.md` › *Changed in forge 68x*), usable by any feature whose resources say who holds what on them.
- **`authz.DeriveRoles(type, deriver)`**: a feature answers which roles a principal holds on one of its resources, from the resource's own records. `Check` asks it when no grant allows, `Explain` names the role and the resource. Nothing is copied into grants, so taking a membership away ends its permissions at the next check. A deriver must not check the same resource. It answers for users and agents, in their own tenant.
- **`Action.Named`**: only a role that names the action holds it; the built-in tenant roles, which take actions by class, do not, so a tenant's *Editor* does not moderate every space. Whoever may write roles may put a Named action in a custom role without holding it, since no tenant role would.
- **`ResourceType.Under`** says where a type's resources live below the tenant (`app:nexus`), `authz.ResourceOf(p, type, id)` builds the path, and **`principal.may('<type>.<action>', id)`** asks it in a row rule (`authz.May`).
- **`authz.HeldWith`** lists every action of a type held on a resource through the grants and roles the caller found itself, for a command that must decide on the records it read.
- A role of Named permissions alone (*Space moderator*) is not offered as an audience: holding it on the tenant says nothing about who someone is there.

## Changed in forge 77b-3: who administers the global tenant's role

*Global spaces administrator* could be granted only from a session in the global tenant, which nobody can have, so whoever got it when that tenant was made was the only one who ever could.

- **A Super Administrator grants, lists and revokes it from their own tenant**: `authzservice` lets them act on exactly `tenant:2` (`service.reaches`), and on nothing below it or in any other tenant. Everyone else still gets 404.
- **Only a role `Pinned` to the global tenant** is granted there (`invalid_grant`), and only to a member of some tenant, never a guest (`authz.IsMember` in place of a membership of the tenant, which has none).
- A role's DTO carries `pinned`. **Administration › Roles** offers the role on that tenant alone, and lists who holds it; asked by anyone but a Super Administrator the list is empty.

Test: `TestGlobalSpacesAdministrator`.

## Changed in forge 77b-4: someone helping a tenant

- **The contributed role *Support*** (`authz.RoleSupport`, 121, on a tenant) is for finding the cause of a defect. It holds `tenant.read`, `role.read`, `logs.read`, `job.read`, `job.readAll`, `connector.read`, `connection.read` (settings, never secrets), and the reads of definitions: `app`, `cognition`, `prefabs`, `records`, `ui`, `guide`. It writes nothing and opens no records, Volumes, conversations or usage. What an app holds is opened by a role of that app beside it.
- **`RoleGrant.Helping`** marks the grants of someone who helps a tenant for a while ([MultiTenant.md](MultiTenant.md#changed-in-forge-77b-4-help-in-a-tenant)). `authz.Helping(p)` tells whether they do, and such a person is **not a member**: `authz.IsMember` is false for them, and they hold no app role that every member holds (`members: true`). An expired grant still counts for this until it is taken away, so nobody turns into a member between the end of the help and its clearing.
- `authz.HoldsAppRole(p, app)` tells whether a person was given a role of an app.

## Changed in forge 15l: debugging a chat round
`conversation.debug` (class `admin`: a tenant's *Administrator* and *Owner*, or a custom role) opens what one's own chat rounds did, with the instructions a mode's author wrote. It is checked on `tenant:<id>`, not on the person's own `user:<id>` path, where the type being `Owned` would allow everyone. It gives no way into another person's conversation.

## Changed in forge 88i: a new group as a copy of another
`POST /authz/groups/save` for a new group takes `clone`, a group of the same tenant, and `clonePeople`. Each role in `roles` names the role it is a copy `from`; without `roles` the whole list is copied. In the save's own transaction (`groupservice/impl/Clone.go`) each copied role is given that role's access and, with `clonePeople`, its people and agents.

- The caller must be able to give every role the copy gives (`MayGrant`), with or without people, or nothing is made. Leaving a role out leaves out its access and its people.
- Access to an app that is not installed is copied and gives its role once the app is installed; a role a group may no longer be given (`byApp` since) is left out.
- `JoinRoleID` is not copied, so that a copy never quietly takes every new member, nor are the audiences that name the group.
- Audited as made *a copy of* the group, then each role given and each person added, as if done by hand.

Test: `TestGroupsClone`.


## Changed in forge 394a: resource types that belong to an app

A resource type may name the application it belongs to (`authz.ResourceType.App`), when it is not one of that app's entity types: `game` belongs to `gamebuilder`. Its actions then hold in a tenant only while the app is installed there, for people (a Super Administrator included), agents and apps. Background work is not held.

- `authz.SetApps` says where installs are looked up: `installs.Gate`, set by the application catalog's wiring, which answers from the installs each process watches. Without it, or when the deployment has no package for the app, the type is held back from nobody.
- Granting a role with such a permission is decided as if the app were installed, so a tenant without it can still grant *Editor*, and nobody grants what they lack.
- `authz/me` and `resource-types` leave the type out in a tenant without the app. Installing or uninstalling it runs `authz.me` again for those it changes (`authz.AppsChanged`), so a menu shown with `canIn` follows at once.
- `tools.Tool.App` does the same for a tool: `tools.Available` leaves it out. A command's tool takes it from the command's action.

Tests: `TestTypeOfAnApp`; Forge's `TestGameBuilder`.

## Changed in forge 83b-1: shown only after a second step

A row rule may ask **`principal.secondStep()`**: whether this person signs in with a second step (`MultiTenant.md` › *Two-factor sign-in*), for what is too private for a password alone, such as the lines of a bank account. It asks the rule about keeping secrets (`identity.MayKeepSecrets`), so a deployment that turned that rule off asks nobody for one. It is true of every principal that is no person (an app's jobs), and false when it cannot be read. It is always false for a guest (forge 83d-1), also where the rule is turned off, since a guest signs in with a code sent by mail and nothing more. An answer may be five seconds old. *Current user* gives the same as `secondStep`, for a page to say what is missing and where to set it up, rather than show an empty list.

## Changed in forge 88j-5: actions that need a seat

An action may ask for a seat of an application besides a grant (`authz.Action.Seat`): the actions that make and change applications ask for one of `appbuilder`, held only by the people a tenant names for it. It is decided after the grants and only ever refuses (`needs_seat`), for a Super Administrator too. `authz/me` leaves out what somebody lacks a seat for. The rules are in [Apps.md](Apps.md) › *Built in forge 88j-5*.

## Changed in forge 79a-1: roles in a personal tenant

`authz.SetTenantGuard` installs a check that runs inside every grant and every revoke of a role on a tenant. Identity's (`identity.PersonalGuard`) refuses a role in a [personal tenant](MultiTenant.md#built-in-forge-79a-1-a-tenant-that-is-a-persons-own) to anybody who is not in it, and taking *Owner* from the person whose it is. The refusal says so in its own words: read them with `authz.Refused(err)` and answer 409.

`account.personal` is a `self` action: having a personal tenant, answering what one is asked, and leaving a tenant.

## Changed in forge 79a-2: a person's own tenant

A grant on `app` reaches every tenant but a [personal one](MultiTenant.md#changed-in-forge-79a-2-a-personal-tenant-is-closed-to-staff). `authz.SetOwnTenants` gives the policy their ids, kept until grants change; `Policy.allowing` skips a grant with an empty path when `Policy.Closed(ctx, tenant)`, and so do `IsOwner` and row rules, which build on it. When the ids cannot be read, every tenant counts as closed to such a grant.

- `GET /authz/me` gives `closed`, the paths a grant on `app` does not reach, to who has one; `useCan` leaves them out too.
- **An action held on the server itself** (`On: OnApp`) is not under any tenant, so the check cannot stop what it shows. `TestPersonalTenantsStayClosed` (`apps/tools`) lists them all and fails for a new one until somebody has looked: it may show figures of a personal tenant, never its people, its content or its name. Code that reads across tenants with no check of each asks `authz.AllOwnTenants`.
- The same test tries every action of every resource type under a personal tenant as somebody holding every server-wide role.

## Changed in forge 77g-2: held to one tenant

`Principal.WithinTenant` leaves a person's grants on `app` out of every decision, for a connected program its person did not give those roles (`MultiTenant.md` › *Changed in forge 77g-2*). It only ever narrows. `Policy.userGrants` is the one place where a person's own grants are read.
