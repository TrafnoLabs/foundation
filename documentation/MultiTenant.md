# Multi-tenancy, identity and scoping

## Context
Tenants and users scope configuration ([Configuration.md](Configuration.md)), Chronicle ownership and sharing ([Chronicle.md](Chronicle.md)), feedback weights ([ContextRetrieval.md](ContextRetrieval.md)), graphs, tool policies and budgets. This document collects the decisions in one place.

Built: the seams (slice 1); local accounts, sessions, tenants, the application database, per-tenant LanceDB directories and the Account, Tenant and User editors (slice 10); the global tenant and Chronicle sharing (slice 11). Per-tenant Volumes since forge 68s-1 (below). OIDC, the `db.ForTenant` resolver and the rest are in [plans/MultiTenant.md](plans/MultiTenant.md).

## Decisions
- **JWT lifetime and revocation** (MultiTenant 2): a 15-minute access JWT in an HTTP-only cookie, plus a refresh token stored server-side (hashed, rotated on each use). Logging out, removing a membership or disabling a user revokes the refresh tokens. The signing key is sealed by `config.Cipher`, whose key is Vault's `server/db-key` with Vault (slice 12).
- **Bootstrap and single-user mode** (MultiTenant 3): auth is opt-in. While the database has no users, the server stays in single-user mode. A one-time `/setup` page creates the first user as user 1 in tenant 1 (the reserved IDs, so existing rows stay theirs). After that, login is required.
- **OIDC** (MultiTenant 4): deferred until the local flow has been seen. Slice 10 built local accounts only.
- **Administration before RBAC** (MultiTenant 5): slice 10 gave users an app-level `Admin` flag; slice 11 replaced it with role grants (the flag became *Super Administrator*; see [RBAC.md](RBAC.md#decisions) question 7).

## Model
- **`Tenant`**: an organisation or workspace (`db.Model` TSID, name, plan, settings scope).
  - The **global tenant** is a built-in tenant for content shared across all tenants, such as Chronicle entries promoted for everyone (see [Sharing Chronicles](#sharing-chronicles)).
- **`User`**: an identity (TSID, display name, email, auth subject).
- **`Membership`**: links a user to a tenant. What the user may do there comes from **role grants**, defined in [RBAC.md](RBAC.md): for example *Owner*, *Administrator*, *Moderator*, *Editor* and *Viewer* on the tenant. A *Moderator* of the global tenant is a **global moderator**.
- **Several tenants per user**: a user can belong to several tenants and switch between them in the UI. The active tenant is part of the session token, and switching tenants issues a new token.
- **Login**: local accounts (username and password, hashed with argon2id), with the session as a JWT in an HTTP-only cookie; see [Built in slice 10](#built-in-slice-10). OIDC is planned.
- **Request context**: every request carries a `Principal` (user and tenant) in `ServiceArgs`, filled by auth middleware from the token. Services never trust IDs from request bodies.

## What gets scoped

| Resource | Scope | Notes |
|---|---|---|
| Configuration | app → tenant → user layers | Who writes each scope is an [RBAC.md](RBAC.md) question. |
| Volumes (KB) | tenant, optionally user | Each tenant's own root, `<kb-root>/tenants/<id>` (forge 68s-1). |
| Index (LanceDB) | tenant | One LanceDB directory per tenant, `<data-dir>/lancedb/<tenantId>/`. |
| Chronicles | user, shareable to the tenant or the global tenant | See [Sharing Chronicles](#sharing-chronicles). |
| Conversations | user | |
| Feedback (`SegmentFeedback`) | tenant | Built on the proposal in slice 5, to decide after seeing ([plans/MultiTenant.md](plans/MultiTenant.md)). |
| Cognition runs | tenant, owned by the user | Built-in graphs are global and read-only. |
| Usage | tenant | Dashboard totals per tenant. |
| Secrets | app, tenant or user | A tenant or a user may bring their own provider keys ([Secrets.md](Secrets.md)). |

### Sharing Chronicles
Chronicle entries belong to the user who made them. The owner can share an entry:
- **with their tenant**: other members of the same tenant can use it right away;
- **with the global tenant**: the share needs two approvals before other tenants can use it:
  1. a moderator of the owner's tenant;
  2. a global moderator.

A `ChronicleShare` record tracks each request: the entry, the target, a status (`pending` | `tenantApproved` | `approved` | `rejected`), the approvers and timestamps. Retrieval sees a globally shared entry only once its status is `approved`.

## Built in slice 1
- **`features.Principal`**: `{Kind, UserID, TenantID}`, where `Kind` is `user` or `service`. `ServiceArgs.Principal` replaces `ServiceArgs.Tenant`, and request DTOs no longer have a `tenant` field: the principal comes only from the request middleware. `VolumePath`'s optional tenant and user segments are untouched.
- **Single-user mode**: `rest.Middleware` gives every request `features.LocalPrincipal()`. Its IDs are reserved, `LocalTenantID = 1` and `LocalUserID = 1`, so the default tenant and the first user keep them when identity arrives, and rows written until then already belong to them.
- **Background work** (the index worker and the startup reindex) runs as `features.ServicePrincipal(LocalTenantID)`, through `features.BackgroundArgs(ctx)`.
- **The table convention** (`features/db/Tenancy.go`): a tenant-owned table embeds `db.Tenanted` (`TenantID`, indexed) after `db.Model`, and a user-owned one `db.Owned` (`OwnerID`) too. Services fill them from the principal (`db.TenantOf(p)`, `db.OwnedBy(p)`) and filter with the scope `db.InTenant(id)`. The scope is named so that `db.ForTenant`, the resolver of the tenant database, stays free. No table uses them yet.

## Built in slice 10
What was decided while building, beyond the answers to questions 2 to 5.

**Backend: the `identity` feature** (`backend/features/identity`)
- **Tables** in the application database (`identity.Models()`): `Tenant`, `User` (lower-case `Username`, argon2id `PasswordHash` in PHC form, `Admin`, `Disabled`, `LastTenantID`, `PolicyVersion`), `Membership` (unique per tenant and user), `RefreshToken` (stored as SHA-256 only, with a `Family`, `RevokedAt` and `ReplacedAt`) and `SigningKey` (one row, sealed by `config.Cipher`).
- **Two databases.** `serve --app-db` (default `<data-dir>/app.db`) is the application database. The existing `foundation.db` (`--db`) is the tenant database, shared by every tenant and filtered by `TenantID` as before. The `db.ForTenant` resolver was not built: services still get one handle. App-scope configuration and secrets stay in the tenant database until Vault (slice 12).
- **Sessions** (`identity.Sessions`, `identity.Signer`): a 15-minute HS256 access JWT (`sub`, `tid`, `adm`, `pv`) in the `foundation_access` cookie (path `/api`), and a 30-day refresh token in `foundation_refresh` (path `/api/v1/identity`). Both are HTTP-only and `SameSite=Strict`, and `Secure` over HTTPS. Each refresh rotates the token.
  - A replaced token used again within 30 seconds (two browser tabs refreshing at once) gets an access token only.
  - Used again later, it is taken as stolen, and its whole family is revoked.
  - Refreshing also fails when the user is disabled or no longer a member of the token's tenant.
  - A user with no tenant cannot sign in (`403 no_tenant`).
- **Authentication** (`identity.Authenticator`, passed to `rest.Middleware` with `rest.WithAuthenticate`): while no user exists, every request is `features.LocalPrincipal()`, as before. Afterwards a request without a valid token is `features.AnonymousPrincipal()`. `rest.RequireUser()` refuses it with 401: `session_expired` when the token has expired, else `unauthenticated`. Only `/api/v1/identity/*` is outside `RequireUser`.
- **`Principal.Admin`** carries the user's flag, and `LocalPrincipal` is an administrator.
- **Services**:
  - `identityservice` (`/identity`): `GET status`; `POST setup|login|refresh|logout|switch-tenant|account`.
  - `tenantservice` (`/identity/tenants`): `POST list|create|rename|delete|members|add-member|remove-member`.
  - `userservice` (`/identity/users`): `POST list|create|update`.
  - Handlers set and clear the cookies; responses carry only `expiresAt` and the `account`.
- **Setup** makes tenant 1 and user 1 (the reserved IDs) in one transaction, and works only while no user exists (`409 setup_done`).
- **Sign-in failures**: a wrong username and a wrong password fail alike (`401 bad_credentials`), and an unknown username still spends a password check.
- **Changing what a user may do** ends their sessions (`Sessions.RevokeUser`) and raises their `PolicyVersion`. That covers removing a membership, deleting a tenant, changing `Admin` or `Disabled`, and a new password. Their access token lives on for at most 15 minutes.
- **An administrator disables users and never deletes them** (since forge 88k-9 people delete their own accounts, [below](#deleting-an-account)). An administrator cannot take away their own flag or disable themselves, and one enabled administrator always remains (`409 last_admin`).
- **Deleting a tenant** removes its memberships and sessions. Tenant 1 cannot be deleted. (Superseded by forge 88k-10, [below](#deleting-a-tenant).)

**Per-tenant LanceDB directories** (seam 7)
- `db.TenantDir(root, tenant)` is `<data-dir>/lancedb/<tenantId>`. At start, `db.MoveToTenantDir` moves the single-tenant layout's tables into tenant 1's directory, once.
- Chronicle entries use `entrystore.Tenants`, one entries table per tenant, opened when first used.
- **Volumes stayed the default tenant's** until forge 68s-1, which gave every tenant its own root (see *Changed in forge 68s-1* below). Before it, the Volumes, their index (one `lancestore` in `lancedb/1`) and collaboration belonged to tenant 1:
  - `kbhandlers.InTenant()` refuses the `/kb` and `/index` routes elsewhere (`403 volumes_unavailable`);
  - the `library` source finds nothing there, and the kb tools fail;
  - the Volumes command is hidden.

**Frontend**
- `src/session/session.ts` keeps the session. It refreshes a minute before expiry and when a tab wakes, and the http client's `setUnauthorizedHandler` refreshes once on a 401 and retries. Renewing does not say whose the session is, so a 401 that comes before the browser knows (a request made while the page opens) has the whole session read instead (`renew.ts`, forge 099-179); only what the server calls single-user mode is shown as that.
- `RequireSession` guards `/workbench`, sending the browser to `/login?next=…`, and starts log forwarding once there is a session.
- `/login` signs in, and `/setup` (or `/login` while there are no accounts) sets up. Both load the next page afresh.
- The **account menu** at the foot of the side bar shows who is signed in. It holds *Account…*, *Theme*, *About Axiom…* and *Sign out*; tenants are switched from the workspace menu above it since forge 89j ([Workspaces.md](Workspaces.md#changed-in-forge-89j)). In single-user mode it offers *Set up accounts…*. ***About Axiom…*** (`src/about/`, forge 89m) shows the version, the day it was released, the server and who develops Axiom; it offers a reload when the server has another build than the page, and *Copy details* copies what helps with a problem and nothing about the person. Outside a release it says *Development version*.
- **Editors**: Account (tabs *Profile*, *Working time*, *Security*, *Tenants* and *AI* since forge 250b-2), and Administration › Tenants and Users, shown only to administrators (`when` sees `{ admin, tenantId }`). The Users editor also turns on full logging for one user. In Tenants, *Add a user…* offers the accounts that are not in the tenant yet; when there are none the page says so, and ***New user…*** makes an account that joins the tenant at once (forge 099-038).

**Verified**: Go tests for passwords, tokens, rotation and reuse, ending a session, leaving a tenant, `TenantFor`, the interim `authz` rules, the LanceDB move and per-user log levels; a curl walkthrough of every route; and headless Chromium for setup, Tenants, Users, a second user signing in (wrong password first) and seeing no admin commands or Volumes, the Account page, and signing out.

### Decisions to review after seeing it
- The access token lasts 15 minutes and the refresh token 30 days, with a 30-second grace for concurrent refreshes.
- Auth is opt-in: single-user mode lasts until `/setup`.
- The tenant database is today's `foundation.db`, and app-scope settings stay there.
- Volumes, their index and collaboration were the default tenant's only (every tenant has its own since forge 68s-1).
- Switching tenants reloads the page.
- The Account page is a workbench editor, not a route.
- An administrator only disables users; a person's own deletion removes what was theirs since forge 88k-9 ([below](#deleting-an-account)). A deleted tenant's content is removed since forge 88k-10 ([below](#deleting-a-tenant)).
- Passwords need at least 8 characters, and usernames are 3 to 64 of `a-z 0-9 . _ -`.
- `logs.readAll` and app-scope `config.write` are admin-only too (see [RBAC.md › Built in slice 10](RBAC.md#built-in-slice-10)).

## Built in slice 11
Roles replaced the administrator flag (see [RBAC.md › Built in slice 11](RBAC.md#built-in-slice-11)). What slice 11 decided about the global tenant and sharing Chronicles:

**The global tenant**
- `features.GlobalTenantID` is the reserved ID 2. It has no `Tenant` row and no members: nobody signs in to it. It holds the copies of approved global shares, in the tenant database (`TenantID = 2`) and in its own LanceDB directory (`lancedb/2`).

**Sharing an entry** (`chronicleservice.Share`, `POST /chronicle/share {id, target, note}`)
- **With the tenant** (`target: "tenant"`) takes effect at once: `Entry.Shared = "tenant"`.
  - The entries table has a `shared` column, so the tenant's other members find the entry by search and stage 1 can choose it.
  - The table's schema changed, so its old rows are dropped and every entry is embedded again on the first start.
- **Globally** (`target: "global"`) makes a `ChronicleShare` request in the tenant database. It is a snapshot of the entry's type, title and summaries (not its full context), the owner's name and an optional note.
  - A moderator of the owner's tenant (`chronicle.moderate`) moves it from `pending` to `tenantApproved`.
  - A global moderator (`chronicle.moderateGlobal`, on `app`) then approves it, which creates the global copy: an `Entry` in tenant 2 with `Shared = "global"` and `SourceID`, owned by the original owner.
  - Either stage may reject it, with a reason.
  - Nobody moderates their own request, and the global approval must come from someone other than the tenant's approver. A tenant that wants global sharing therefore needs two moderators.
- **Stopping** (`target: ""`) unshares from the tenant, withdraws an open request, and deletes the global copy. Deleting the entry does the same.
- **Reading**: `chronicle.Visible` is the principal's entries, those shared with their tenant, and the global tenant's except copies of their own.
  - `List` appends the active shared entries after the principal's own; `Get` reads any visible entry, but returns links and rounds only for one's own.
  - Stage 1's candidates come from `Visible`. The memory update and every write still load only the principal's own entries (`Owned`), so nobody changes another's entry.
  - The `chronicle` retrieval source searches the principal's tenant table (theirs and the tenant's shared rows), then the global table without their own copies, and interleaves the two rankings.
- `POST /chronicle/shares {queue}` lists the principal's own requests, or the queue they may moderate: their tenant's `pending` requests, and every tenant's `tenantApproved` ones for a global moderator. It never lists their own. `POST /chronicle/moderate {shareId, approve, note}` decides.

**Frontend**
- The entry editor has *Share…* for one's own active entries (`ShareChronicleDialog`): a switch for the tenant, and the global request with its status.
- Someone else's entry opens read-only, marked *Shared with you* or *Shared with every tenant*.
- The Chronicles view lists shared entries apart, under *Shared with you*. They can be checked for a conversation.
- **Administration › Moderation** (`src/editors/moderation/`, shown with either moderate permission) is the queue: each request with its owner, note and summaries, and *Approve* or *Reject* with a reason.

**Verified**: a Go test of the whole flow (tenant sharing, read-only for colleagues, both approvals in order, no self-moderation, one moderator not approving twice, another tenant seeing only the copy, stopping), a curl walkthrough across two tenants (including the copy found by retrieval in tenant 2), and headless Chromium for the share dialog and the queue.

### Decisions to review after seeing it
- The global tenant is a reserved ID with no row and no members.
- The global copy is a snapshot of title and summaries, without the full context. Changing the entry later does not change the copy: share again to update it.
- The two approvals must come from two different people, so a tenant needs two moderators to share globally.
- Sharing with the tenant needs no approval.
- Stopping the tenant share also stops the global one; the dialog shares with the tenant again when only the global share is stopped.
- Shared entries are listed apart, not in your tree, and their parents are not shared with them.

## Changed in forge 26j-4a: guests

A **guest** is a person a tenant adds by email who never signs in there, yet holds roles and grants and is the principal of the bot runs they start (forge's plan `026j-4-Guests.md`).
- `Membership.Kind` is empty for a member and `guest` for a guest (`identity.KindGuest`). `TenantFor`, refreshing a session and the account's tenant list skip guest memberships, so a person who is a member elsewhere never lands in, or switches to, a tenant where they are a guest. A person who is only a guest has no tenant to sign in to.
- `tenantservice.AddGuest {tenantId, email, name}` (`POST /identity/tenants/add-guest`, action `tenant.addGuest`, class `share`) reuses the user with that email or username, else makes one with no usable password, and adds a guest membership with **no role**. Adding a guest again does nothing. Adding a member of the tenant is refused (409 `already_member`), and so is one guest past the cap (409 `too_many_guests`; `tenantimpl.WithMaxGuests`, 20 until iteration 55's plans set it). `members` marks guests (`guest`). `AddMember` on a guest makes them a member with the default role, keeping their grants. Removing a guest is `remove-member`, which revokes their grants there.
- `identity.GuestFinder(appDB)` answers `authz.IsGuest` (wired with `authz.SetGuests` in `serve.go`).
- Since forge 66c-1 a graph adds a guest with *Add guest* (`identity.addGuest`, `features/identity/nodes`, wired by `wiring/identity.go` over the locator's tenant service): `tenantservice.AddGuest` in the run's tenant as the run's principal, giving the guest's user id or leaving by *Failed* with the service's message; a fixture that opens its own application database makes its service with `tenantimpl.New` (the singleton keeps the first database).
- Administration › Tenants has **Add guest…** (email and full name, shown with `tenant.addGuest` on the tenant) and marks guests among the members (*guest · no role*) (forge 26j-4c).

## Changed in forge 68b-1 and 68b-2: guests sign in

A person with a guest membership somewhere signs in on a **guest host** with a code mailed by the deployment, into a **guest session** that has no tenant (`features/identity/guest`, wired by `wiring/guest.go`).

- **Settings** (app scope only): `identity.mail` is the deployment's mail sender: `connection`, a `mail.transport@1` connection in the root tenant, plus `from`, `fromName` and `replyTo`. Mail goes out as the root tenant's service principal over the connector bus. Changed in forge 23k-1: `cli infra mail-sender` sets it from a script and tests it, and the live call `identity.mail.test {to}` (for who may write the setting) sends a test with fixed words and answers `{ok, error}`, the error being the mail server's own. `identity.guest` holds `hosts`, the guest hosts (the default is `$FOUNDATION_GUEST_HOST`, else `chat.trafnoai.com` since forge 68h-1; the first is where links point) and `brand` (`name`, `logo`).
- **Hosts**: `identity.OnGuestHost(r)` reads `X-Forwarded-Host`, else `Host`, without the port. Guest routes answer 403 `wrong_host` anywhere but a guest host. An invite's pages (`/join`, `/join/<token>`) opened on another host are redirected (302) to the same address on the first guest host (forge 68h-1), so a link pasted with the workbench's host still works. `identity/login` and `identity/setup` answer 403 `wrong_host` on a guest host, so each host has one kind of session.
- **Routes** (`/api/v1/guest/`, outside the member session's groups):
  - `GET status`: whether this is a guest host, the brand, whether mail is set up, and the signed-in guest's `account`.
  - `POST code {email}`: mails a six-digit code (ten minutes, used once) only to an enabled user with a guest membership. It answers the same 200 `{sent, expiresAt}` for any address, and keeps a code for every address so `verify` answers the same too. Limits: 3 codes per email in ten minutes and 20 per client address in an hour (429 `too_many_codes`). It answers 503 `mail_not_configured` without a sender.
  - `POST verify {email, code}`: five wrong codes lock the address for an hour (429 `locked`). The right code starts the guest session.
  - `POST refresh` and `POST logout`.
- **Storage**: codes, the key the codes are signed with, and the rate buckets live in the services account's KV (`identity_guest_codes`, `identity_guest_keys`, `identity_guest_rates`), so any process verifies a code another sent.
- **The guest session**: `Signer.Issue` with tenant 0 makes a token of kind `guest` (claim `knd`), which only `Signer.VerifyGuest` accepts. `Verify`, and so the member `Authenticator` and every route behind `rest.RequireUser()`, refuses it. Its cookies are `axiom_guest_access` (path `/api`) and `axiom_guest_refresh` (path `/api/v1/guest`): HTTP-only, `SameSite=Strict` and host-only. `guest.Authenticate(r, signer)` gives the principal: the user, `TenantID` 0, `Guest` true. `Sessions.StartGuest`/`RotateGuest` keep its refresh tokens as rows with tenant 0. Refreshing re-reads the guest memberships, and with the last one gone the session ends (401 `session_ended`). Member and guest refresh tokens are never accepted the other way round.
- **Password or codes** (forge 68b-2): `User.SignInMethod` (empty, `code` or `password`), `CodeSignIns` and `AskMethodAfter`. After the second sign-in by code, `verify`, `login` and `status` answer `askMethod: true`, once. `POST method {method, password?}` takes the answer on the guest session: `code`, `later` (asked again in 30 days) or `password` (the account's password, checked as members' are; setting it ends the person's other sessions and starts a new one). `POST login {email, password}` signs a guest in (401 `bad_login` alike for a wrong password and an address that is no guest's; 10 tries an hour per address, then 429 `too_many_tries`). An email code always works too, so a forgotten password needs no reset of its own.
- **Deviation from the plan**: the tests use a stand-in for the deployment's sender (`guest.Deps.Send`) rather than a stand-in `mail.transport@1` type. The wiring's sender is a small adapter over the connector bus, as review codes' is (66c-2).

`TestGuestCodes` (two processes), `TestGuestHosts`, `TestGuestSessionKind` and `TestGuestPassword` cover it.

## Changed in forge 68c-2: space guests

A guest who joined a Nexus space has `Membership.Via` `space` (`identity.ViaSpace`): `tenantservice.AddGuest {Space: true, Allowance}` adds them, counting only space guests against `Allowance` (409 `space_full`, *This space is full*; 0 is unlimited) and other guests against the tenant's cap, and answers a member of the tenant with `Member: true`, adding nothing. `identity.SpaceGuest` tells whether a user is in the tenant only that way, so leaving their last space removes them (`Nexus.md` › *Changed in forge 68c-2*). `authz.Owners(tenant)` lists the tenant's Owners.

## Changed in forge 83d-1: a guest something is shared with

`tenantservice.AddGuest` with `Share` (*Add guest*'s *To share with*) adds somebody an app shares a thing with: their membership is `via` `share`, they count against the cap on guests, and a member of the tenant is given back (`Member`) rather than refused. They are a guest for as long as they hold a role of any app there; an app that takes the last thing back calls `leaveShared` (`wiring/nexusinvites.go`, for Budget through *Leave when nothing is shared*). One who joins a space becomes that space's guest, and one who leaves their last space while something is still shared stays, as the share's. `guest.home` lists what is shared with a guest in each tenant as `shared` (today the budgets, from `budget.plans`), beside the spaces.

## Changed in forge 68d-2: a guest's home, account and digest

- **`guest.home`** (`features/identity/guest/home`, a live query marked `Guests` and `Tenantless`): a guest's connection subscribes to it with no `tenant`, the only query a tenantless guest subscription may open (`live.Query.Tenantless`; any other answers 403 `not_a_guest`). It lists every tenant the caller is a guest of (`identity.GuestTenants`), and in each the Nexus spaces with the caller's role, their channels and direct conversations with unread counts (`nexus.channels` and `nexus.unread`), and the tenant's unread notifications (`notifications.count`), each run as the guest in that tenant through `wiring.Env.Subscriptions` and kept current. It sums `notifications` (the guest client's bell) and `unread` across tenants. The tenants are read again after any change in a tenant's channels and every 30 seconds, so a guest who leaves their last space there loses the tenant at once. Global spaces (tenant 2, 68e) come first, marked `global`.
- **Account** (Q10, as proposed; Tony, 2026-12-12): `User.Avatar` (a PNG, JPEG or WebP data URL of at most 64 KB, its bytes checked), `User.Zone` (from the browser) and the name are the same in every tenant; guests have no People profile. `POST /api/v1/guest/account {name?, avatar?, zone?, digest?, digestDay?}` sets them on the guest session, and `status` returns them in `account`.
- **Mention digest** (Q11, Tony 2026-12-12: on by default): `User.Digest` is `hourly`, `daily` (the default), `weekly` (on `DigestDay`, 0 Sunday to 6 Saturday) or `off`. Every process sweeps every 15 minutes (`guest.SendDigests`, started by `wiring/guest.go`); when a guest's period is due in their zone (every hour; daily from 08:00; weekly from 08:00 on their day), the period's key `<user>.<hour|date|week>` is created in the services account's KV `identity_guest_digests` by one process only, which mails the guest's unread notifications of that period across their tenants (`notifications.UnreadSince`, read as the guest there) through the deployment's sender. A period with nothing new sends nothing.
- **The digest's link**: every digest ends with *Click here to disable or change the frequency of these digests*, a link to `https://<guest host>/digest/<token>` (`guest.DigestToken`: the user's id and a MAC with the deployment's guest key), a small server-rendered page on the guest host that opens without signing in and saves the frequency and day, or turns the digest off.

`TestGuestHome` (two tenants with Nexus, unread counts followed, a tenant dropped on leaving), `TestGuestDigest` (daily before and after eight in the guest's zone with two processes at once, hourly, weekly on its day, off), `TestGuestAccount` and `TestDigestLink` cover it.

## Changed in forge 68e-1: the global tenant's row

The global tenant (2) now has a row, made by `identity.EnsureGlobalTenant` at start, and hosts the global spaces. It has no members: it is refused as a target of `add-member` and `delete` (409 `global_tenant`) and left out of `tenants/list`; people are in it only as guests, joined through `nexus.global.join` (`Nexus.md` › *Changed in forge 68e-1*).

## Changed in forge 68s-1

**Every tenant has its own Volumes.** The knowledge base root (`--kb-root`) now holds one root per tenant, `<kb-root>/tenants/<id>/` (`kbservice.TenantRoot`). Services keep the configured root and resolve every path through the principal's tenant (`kbservice.RootFor`), or a file's tenant from its path (`kbservice.TenantOfFile`), so paths a person or a model names stay relative to their own tenant's root and never reach another's.

- **The move**: at start `kbservice.MoveToTenants` moves the single-tenant layout (Volumes in the root itself) into tenant 1's root once, leaving a `.tenants` marker; a move cut short is finished at the next start, and a new root only gets the marker.
- **The index** keeps each tenant's chunks in its own LanceDB directory (`lancestore.Tenants`, `lancedb/<id>`); `indexservice` indexes a file into the store of the tenant whose root holds it, `Reindex` walks every tenant's root, and `Find` and the `library` source search only the caller's tenant's store (a call naming no principal is the default tenant's). Volume ids are TSIDs, unique across tenants.
- **Collaboration**: a file room admits only principals whose own root holds the file, whatever grants they hold in their tenant.
- **Removed**: `kbhandlers.InTenant()`, `kbservice.InTenant` and the 403 `volumes_unavailable`; the kb tools and `kb.volumes` serve every tenant, and the Volumes command shows in every tenant. Docs pages find their Volume in the caller's tenant only (`docs.VolumeDir(base, principal, id)`) and mark saves as that tenant's service principal.
- **Not yet per tenant**: repository mirrors (forge 24e) stay in the default tenant's root (`mirrors_unavailable` elsewhere).
- Tests: `kbservice` (the move, cut short, a new root), `volumeservice/impl` `TestVolumesPerTenant`, `collabservice/impl` `TestRoomsStayInTheirTenant`, `indexservice/impl` `TestIndexPerTenant`.


## Changed in forge 170j-6: managed Volumes and the global documentation vault

A **managed Volume** is a Volume only a deploy writes, at `<tenant root>/managed/<name>` (`volumeservice.ManagedFolder`); its marker carries `managed {name, title, global, version, deployedAt, files}` beside 24e's `mirror`. It is read-only to everyone, as a repository mirror is: `volumeservice.Check` refuses every write with 403 `volume_read_only`, `May` answers no, so rooms open read only and `kb.edit` and the editors leave it alone.

- **Deploying**: `volumeservice.Deploy` (`POST /api/v1/kb/volumes/deploy {name, title?, global?, class?, files: [{path, text}], dryRun?}`, the client's `Volume.deploy`) needs `volume.deploy` on `app` (a Super Administrator). `volumeservice.DeployManaged` makes the Volume hold exactly the files sent: markdown files (`.md`) in folders without `.`, at most 2000 of 2 MB each; changed files written atomically, unchanged ones skipped, the rest removed with their index sidecars and emptied folders, each change announced on the file events so the index follows; the marker is written last with the bundle's hash as `version`, so a deploy cut short is finished by the next and the same bundle again changes nothing. It answers `{volumeId, version, written, removed, unchanged}`; `dryRun` answers the same without writing. A folder there that is no managed Volume of that name is never taken over. The request names no tenant: `global` deploys into the global tenant (2), else into the caller's.
- **Global managed Volumes** are read by every member of every tenant (`volumeservice.MayReadGlobal`: users, agents, apps and service principals; never guests, anonymous visitors or submitters), with no grant: `Check` and `May` allow `read` in one. Other tenants name their files by the same path as the global tenant, `managed/<name>/…`, and `volumeservice.Locate(base, principal, path)` finds the root holding it (the caller's own, unless that holds no such Volume and the global tenant holds a global one). So `kb.read` reads them, collaboration rooms open them read only for any member (`volumeservice.GlobalFile` lets them join the one room), the `library` retrieval source searches the global tenant's store narrowed to them beside the caller's own (taking the two rankings in turn; a filter's `VolumeIDs` and `ExceptVolumeIDs` apply), and `kb.volumes` lists them after the caller's own with `global: true`, named by title, so a workspace can leave one out. A guest reads one only through a Nexus space that attaches it (68s-2's voucher).
- **The first** is forge's documentation, the *Axiom Help* (`axiom-docs`, class `public`), deployed by `forge docs deploy` from an allow list in forge.
- Tests: `volumeservice/impl` `TestDeployManagedVolume`, `index/source` `TestGlobalVolumesSearched`, `collabservice/impl` `TestGlobalVolumeRooms`.

### Changed in forge 170j-8: what a release carries, and apps' documents
- `volumeservice.ShipManaged(base, tenant, events, deploy, class)` puts a managed Volume a server was built with in place at its start, into the global tenant when it is `Global`, else into `tenant`. `managed.shipped` stamps its files, title, reach, apps and class: the same content is left alone, so a deploy made by hand since stays until a release carries something else.
- A deploy's `apps` (`{appId: file}`, kept as `managed.apps`) names the file that documents an application; one naming a file outside the deploy is refused. `volumeservice.DocumentOf(args, base, app)` finds it, in the caller's own tenant's managed Volumes first, then the global ones, for a caller who may read it, never a guest.
- Setting an AI provider's key indexes the Volumes' files that are not indexed yet, as a new embedding model does, rather than at the next start.
- Test: `volumeservice/impl` `TestShipManaged`.

### Changed in forge 170j-10: global managed Volumes in the Volumes editor
- `ListFolder` and `OpenVolume` find a path with `volumeservice.Locate`, so any member lists and opens a global managed Volume's folders by `managed/<name>/…`, as `kb.read` already did. Before, opening one from the Context view failed outside the global tenant. A guest still gets 404.
- The Volumes editor lists them at the root, from `kb.volumes`, as *Volume for everyone, read only*, with *Active in this workspace*. `ListFolder` answers `readOnly` in a mirrored or managed Volume, where the Volume editor's *New folder* and *New file* are disabled.
- `volumeservice.RetireManaged(base, tenant, events, name)` removes a managed Volume a release put in place and no longer carries; one only ever deployed by hand is kept.
- Tests: `volumeservice/impl` `TestGlobalVolumeListed`.

### Changed in forge 170j-12: the guides of installed applications
The global documentation holds a guide for every application there is, and a tenant has some of them. A reader is shown, and finds, the guides of the applications they have and those about Axiom in general; the rest when they ask for every guide.

- **Which guide is about what** is in the Volume's marker: `Managed.Guides` (`guides` in `POST /kb/volumes/deploy` and `Deploy`), a guide's path without its extension → application ids. A guide is a page and the folder beside it (`crm.md` and `crm/`). One that is not named, or a Volume deployed without `guides`, is everyone's. `CheckDeploy` refuses a guide that is not in the deploy or names no application.
- **`volumeservice.Guides`** decides for a principal (made by `wiring.DocumentationGuides` over the installs): their tenant's installs; in the global tenant, where nobody is a member, those of any tenant they are a member of; and every guide for whoever has no tenant there, a guest or an agent of a global space.
- **It is what is offered, never access.** A link, a citation, an app's *Documentation* and `kb.read` open any guide, so nothing that worked stops working. Never use it to keep something from a reader.
- **Searches** leave them out in the store itself (`indexservice.Filter.ExceptPaths`: files, and folders ending in `/`), so the passages that are left still fill the answer: the `library` source for chat, agents and `kb.search`, and `nexus.space.search`.
- **Every guide** is the setting `documentation.everyApp` (*Settings › Files and Notes › Documentation*; app, tenant or user), which the switch *Show all guides* in the Volumes editor and on the index page sets for the person. The live query `kb.documentation` gives the guides left out (`{left}`), whatever the setting, and follows installs within 15 seconds.
- **The index page** loses the list items that lead to those guides, only as it is drawn: Live Preview hides the lines (`editors/markdown/guides.ts`, `live/hiddenLines.ts`; *Source* shows the whole file), and `nexus.space.file` leaves them out (`volumeservice.WithoutGuides`, the same rule).
- **A space's library** (Nexus) takes `all` on `nexus.space.library`, `nexus.space.file` and `nexus.space.search`, and `left` in the listing is how many guides are left out, for a page to offer them.

### Changed in forge 170j-11: pictures in Volumes
- **A Volume may hold pictures beside its pages** (`volumeservice.IsPicture`: `.jpg`, `.jpeg`, `.png`, `.gif`, `.webp`), which a page shows with `![what it shows](picture.jpg)`: a managed Volume's come with its deploy, a repository mirror's from the repository. They are no file type of their own: listings, the index and `CreateFile` leave them out.
- **Read** at `GET /api/v1/kb/volumes/pictures/<path>` (`volumeservice.ReadPicture`, by whoever may read the Volume, global ones through `Locate`), and for a file of a Nexus space's library under `/api/v1/nexus/library/` and, for guests, `/api/v1/guest/library/` (`<tenant>/<space>/<volume>/<path>`, checked as the file's text is). `PictureAt` serves only what its bytes say is a JPEG, PNG, GIF or WebP, never an SVG, up to 6 MB; the answer is sandboxed, `nosniff`, and asked for again each time (`ETag`), so one a reader may no longer see is gone at once.
- **Deployed**: a file of `volumeservice.Deploy` is a page (`text`) or a picture, by its bytes (`data`, base64) or by the `hash` of one the Volume holds. A hash it does not hold is refused with 409 `pictures_missing`; a dry run lists it under `written`. `add: true` only adds files, removing nothing and leaving the version, title and apps alone, for sending many pictures ahead in small requests.
- Tests: `volumeservice/impl` `deploy_test.go`, `nexus` `TestSpaceLibrary`.

## Built in forge 88g: inviting people to a tenant of their own
Administration › Users has **Invite someone** and an **Invitations** tab for who holds `user.invite`, `tenant.create` and `appCatalog.offer` on `app` (today a *Super Administrator*). Not in single-user mode (409 `no_accounts`), which a first invited person would end.

**Creating** (`invitationservice.Create`) makes, in one transaction in the application database, the tenant, the person (or finds them by email), their membership and *Owner* grant, and an `Invitation` with its `Plan {install, offer, pins}`. A person made for it has the password hash `!invited` (`identity.NoPasswordInvited`), as a guest has `!guest`: neither signs in with a password (`identity.HasPassword`).

**Setting up** runs in the background, in whichever process takes the row's lease (5 minutes, renewed at each step); every process sweeps for due ones each 20 s. The applications are offered as the inviter and installed as the person, so they get each application's installer role; the pins become favorites of their *Default* workspace; last the link is mailed by the deployment's sender (`identity.mail`). A failure is tried again after 5, 15, 45 and 120 s, then waits for *Try again*. An install that fails is first tried again at once (`wiring.installApp`), because the server seeds its library applications in a new tenant at the same time.

**The link** is `<workbench>/invite#<token>`. The token is the invitation's id and an HMAC by the session signer over the id and the row's nonce, so it is stored nowhere. It lasts 14 days, `Send` starts them again, and it is accepted once. A person with a password accepts with it and the link alone never opens their account; anyone else chooses a username and password. Copying the link of someone who was a guest already also needs `user.update`, since it sets their password. The public `look` and `accept` answer 403 `wrong_host` on a guest host.

**Cancelling** ends the link and deletes the tenant unless someone else is in it, and disables an account made for the invitation and never used; inviting them again enables it.

| Route (`/api/v1/identity/…`) | Operation |
|---|---|
| `POST invitations/options`, `create`, `list`, `link`, `send`, `retry`, `cancel` | the inviter's |
| `POST invitation/look`, `invitation/accept` | public, by token; `accept` sets the session cookies |

**Presets** are contributed on the point `identity.invitePreset` (`invitationservice.Preset {ID, Title, Description, Install, Offer, Pins, FirstStep}`); applications the deployment lacks are left out. Foundation has none of its own.

In the browser: `services/Invitations.ts`, `editors/users/InviteDialog.tsx` and `InvitationsTab.tsx`, with the plan's rules in `invitePlan.ts`, and `pages/Invite.tsx`, which an app routes at `/invite`.

### Changed in forge 88h: starting an invitation from elsewhere
`askToInvite(registry, {email, name, preset?, onInvited?})` (`editors/users/askToInvite.ts`) opens Users with the dialog filled in for someone an app already knows. `onInvited` runs only once the invitation is made, so an app marks them invited there; closing the dialog calls nothing. A person who may not invite is told so in Users.

## Changed in forge 77b-4: help in a tenant

An account is let into a tenant for a while to find the cause of a defect: ***Help this tenant…*** on **Administration › Tenants › Members**, with the account, how long (3 days unless changed, 14 at most) and which roles of the tenant's apps, if any.

- **Who may**: `tenant.help` on `app`, and to be allowed to grant *Support* and each chosen role there. In practice a Super Administrator.
- **What it gives**: a membership of the kind `identity.KindHelper`, the role *Support* and the chosen app roles ([RBAC.md](RBAC.md#changed-in-forge-77b-4-someone-helping-a-tenant)), every grant expiring when the time is up. The account signs in to the tenant and moves to it as to any other, but is not one of its members: no *Editor*, no groups, not counted, not offered applications.
- **It ends by itself.** The grants stop at that moment whatever happens. Every process also asks every 20 seconds what is over (`tenantservice.SweepHelp`, `wiring/help.go`) and takes the membership away, which ends its sessions and closes its open connections, in that tenant alone. Work held after a restore does not hold this back.
- ***End now*** in the members list does the same at once. The tenant's own administrators have it too (`tenant.removeMember`).
- **The tenant's Owners are told** by a notification: who, what they see or which roles they hold, until when, and where to end it. It is sent once, by key, and tried again while it fails. The members list says *helping until*.
- **Refused**: an account that is in the tenant already, as a member, guest or helper (give a member *Support* in Roles instead), a disabled account, the root tenant and the global tenant. Someone helping is made a member only after the help is ended.
- **What stays** is the row in `helps` (`identity.Help`, application database): who was let in by whom, with which roles, and when and by whom it was ended.

REST: `POST /identity/tenants/help {tenantId, userId, roleIds, hours}`, `end-help {tenantId, userId}`, `helping {tenantId}` (who helps now, and for who may start help the roles to give). `members` gives `helpingUntil`.

New code that asks who is in a tenant decides which it means: `kind <> guest` is who may sign in there, `kind = member` is who belongs to it.

## Changed in forge 88l-1: limits on signing in

`features/identity/limits` counts wrong passwords in JetStream (the services account), so every process counts together. Each password checked for a member asks it first: signing in, the current password when changing it, and the password of an account that accepts an invitation.

| Counted by | Wrong passwords let through | Setting of `identity.limits` |
|---|---|---|
| account and address | 10 in 15 minutes | `accountTries`, `minutes` |
| address, whatever the account | 50 in 15 minutes | `addressTries`, `minutes` |
| account, from all addresses unfamiliar to it | 100 in an hour | `elsewhereTries` |

- **They come back one by one**: with 10 in 15 minutes, one every minute and a half.
- **An address is familiar** to an account for 30 days after it last signed in or renewed its session there. The third count leaves familiar addresses alone, so strangers guessing at an account do not keep its owner out.
- **Over a limit** the answer is 429 `too_many_attempts`, whose message says how long to wait and whose `Retry-After` header has the seconds. The password is not looked at, not even a right one.
- **An attempt counts before the password is looked at**, so many sent at once are counted too. The right password takes its own count back and clears the account's at that address; it does not clear the address's.
- A username that does not exist is counted and answered as one that does.
- The address is `rest.Visitor(c)`, given to the service as `Visitor`, never a header the visitor wrote.
- When JetStream cannot answer within 2 seconds, the attempt goes on uncounted and an error is logged: a fault must not lock everybody out.
- Names and addresses are kept only as hashes. The metric `axiom_signin_limited_total` says which count was full, and refusals count in the alert *Many sign-ins are refused*.

The settings are under Settings › System › Sign-in, for whoever may change the server's. New code that checks a member's password calls `limits.Installed().Try(ctx, username, visitor)`, returns its `Refusal` if there is one, and calls `Right` when the password was right. The guest pages' own limits use the same counter (`limits.Take`).

## Two-factor sign-in

Built in forge 88l-2 to 88l-6. An account may have a **second step**: an authenticator app, passkeys and security keys, and ten recovery codes beside them. Nobody has to have one until they give Axiom a password or a key of another service to keep, or a tenant of theirs asks for it.

**The rule everything else stands on**: an account with a method in use has only sessions that passed the second step. So other code asks about the *account* (`identity.MethodsOf`), never about how strong a session is.

### Signing in

`identityservice.Login` with the right password of an account with a method answers `{step: {id, methods, expiresAt}}` and sets no cookie. `POST /identity/step {id, method, code}` (or a passkey's answer) gives the session.

- A step (`SignInStep`, found by the SHA-256 of its id) lasts 5 minutes, works once and ends after 5 wrong codes.
- **Every session of a member starts through `identity.Sessions`' `Begin`, `Proved`, `Continue` or `Passed`**: `Begin` gives a session or a step, and a new way to sign in calls it. `TestWhoBeginsSessions` fails when another file starts one.
- A step with `setUp` asks for a method to be set up before there is a session: after an administrator's reset, and where one of the rules below asks for it.
- `forge login` asks for the code on the terminal. `liveclient` with a username and password alone fails with `ErrSecondStep` unless its `SecondStep` can ask somebody.
- **A passkey alone** (`/identity/passkeys/sign-in`) signs in without the password when the device checked the person (`userVerification`); one that did not is a second step only.

### Methods

| Method | How |
|---|---|
| Authenticator app | `identity/totp`: RFC 6238, SHA-1, six digits, 30 seconds, the step before and after accepted; a code works once. The key is sealed with `config.Cipher`, and `cli secrets rekey` seals it again |
| Passkey, security key | `identity/passkey` over `go-webauthn`. The host is the server's public address (`--public-url`), never the request's; `localhost` when it has none, and none on a bare IP address. **Moving a server to another host ends its passkeys** |
| Recovery codes | Ten of 80 bits, shown once, kept hashed, each works once |

`identity/factors` (`Keeper`) is the only code that reads or changes them. The routes are `/identity/factors/list|begin|confirm|rename|remove|recovery-codes` and `/identity/passkeys/ask|add`; each but `list` needs the session to have confirmed who it is lately (`POST /identity/confirm`, or having just signed in).

- **Turning on the first method signs the account out everywhere else** (`Sessions.SignOutEverywhere`), Claude Code's sign-in included, as a new password, a disabled account and a reset do. Live connections end with it: `User.SignedOutBefore` is compared with when each one's token was made (`identity.AccessEnded`).
- The person is told by mail and in the bell when a method is added or removed, a recovery code is used, a method is reset, or five wrong codes were given after the right password. After 50 in a row, app codes stop until a recovery code, a passkey or a reset.
- **An administrator's reset** (`userservice.ResetFactors`) is a *Super Administrator*'s, never a tenant's Owner's, since the account is the person's in every tenant. For the last administrator: `cli identity reset-second-step <username>` on the server's own machine.

### Needed to keep passwords and keys

Whatever keeps a password, key or token of another service for a person first asks `identity.MayKeepSecrets(ctx, principal)`. It refuses with `second_factor_needed` a person whose account has no method. It asks nothing of apps, services and agents, nor while a server has no accounts.

- It is asked by `connection.create` and `connection.update` (with secrets, or of a connection that holds one), `connection.signIn`, `configservice.Set` of a `secret` field, `secretsservice.Put` and `mailbox.addPassword`. A guard test fails when another package puts something in the `config.SecretStore`: ask there too, and add it.
- In the browser, wrap the work in `withSecondStep(work, why?)`: on that refusal it opens the dialog over the page and does the work again, with nothing typed twice.
- The last method cannot be removed while Axiom keeps something of the person's (409 `second_factor_kept_for`). What that is comes from `identity.KeptBy`, worked out when it is asked; a feature that keeps secrets of its own is added to `keptSecrets` (`wiring/keepsecrets.go`).
- **People who had such things before** go on as they were, and nothing of theirs stops. They are told, and after 14 days setting up a method is part of signing in. `$FOUNDATION_SECOND_FACTOR_NOTICE_DAYS` changes the days.
- `$FOUNDATION_SECOND_FACTOR_FOR_SECRETS=off` switches the rule off for a server that is only a test. There is no page for it.

### A tenant that asks for it

A tenant's Owner may ask it of its administrators or of all members (`Tenant.SecondFactor`; `POST /identity/tenants/second-factor`; Administration › Tenants › Members), once they have a method themselves. People without one are told and have the same 14 days. After that they set one up when they enter that tenant; their other tenants stay open to them. Guests are never asked, and a guest's session asks for no second step, since it reaches only the spaces they are a guest of; but a guest whose account has two-factor sign-in changes its password in Axiom alone (409 `second_step_on` on the guest page). While a tenant asks, the last method cannot be removed.

### Getting back in

Somebody who has lost every method and code presses *I have lost all of these* after their password. A link is mailed to the account's address; opening it and pressing the button begins **a wait of 3 days**. Every day of it they are told by mail, in the bell and wherever they are signed in, each with a way to stop it. After it, a last mailed link lets them set up a new method.

- The address must have been the account's for 30 days, and the server needs `identity.mail` and a public address; else 409 `no_way_back`, and an administrator's reset is the way.
- Stopped once, nobody can ask again until the password changes. Giving the second step ends the wait.
- The waits are `LostFactor` rows, swept every minute from `wiring/accountnotices.go`; `LostUntil` is in the account the browser reads.

## The license agreement

Built in forge 88n. A program built on Foundation may have a license agreement that whoever signs in accepts before they do anything else, once for each version. Foundation itself has none, and asks nobody.

- **The words come with the program**: it calls `identity.InstallAgreement` with a version, a title and Markdown (`identity.ParseAgreement` reads a file with a front matter of `version` and `title`). So an upgrade that raises the version asks everybody again, and one that does not asks nobody who accepted before. Version 0 is none.
- **The yes** is an `AgreementAcceptance` in the application database: who, which version, its title, the SHA-256 of the words and when. It is never changed, cannot be taken back, and stays by number when the account is deleted, as proof (`removal.PersonStays`). A yes to a later version counts for an earlier one, so a server that goes back a release asks nobody again.
- **Until then the server refuses the person**, not only the page: `rest.RequireUser` asks `rest.SetHeld` (`wiring/agreement.go`) and answers 403 `agreement_needed` to everything but `/identity`, the live connection included. A connected program gets `ErrNeedsAgreement`, and `forge` the same words; the connection stays and works once the person has agreed. What runs by itself, such as a person's jobs, goes on.
- **In the browser**, `Account.agreement` is what is due. `AgreementGate`, in `RequireSession`, shows it: after signing in nothing else is drawn; a page that was open during an upgrade stays beneath it with what was typed, since its connection is refused when the server is back, which has the account read again. *Sign out* is the other way on.
- **To read again**: *About Axiom* in the account menu opens it (`AgreementDialog`, from `GET /identity/agreement`), with when the person accepted it.
- `POST /identity/agreement/accept {version, hash}` accepts exactly the words shown; 409 `agreement_changed` when the server has others by now.
- `$FOUNDATION_AGREEMENT` is `off` for a server that is only a test, or the path of a file to ask for instead.
- **Guests** of spaces, who sign in elsewhere with a code, are not asked. Neither is a server without accounts.

Tests: `identityservice/impl/agreement_test.go`, `identity`'s `TestProgramsAndAgreement`, `rest`'s `TestHeld`; forge's walk 88n.

## Changed in forge 077e-1: connected programs

A person may let a program, such as Claude, work in Axiom as them, with nothing installed and without giving it their password. `features/identity/programs` is an OAuth 2.1 authorization server (authorization code with PKCE, S256) for the few programs it knows, and `identity.Programs` keeps the connections in the application database (`ConnectedProgram`, `ConnectedProgramToken`; codes and refresh tokens as SHA-256 only).

- **Off until turned on**: *Connected programs* in Settings › System › Sign-in (`identity.programs`, `enabled`), by whoever may change the server's settings. Turned off, every route answers 404 and every connection stops at once; turned on again, those not disconnected go on.
- **Where programs work** is said by the feature that serves them, with `programs.Offer(programs.Resource{Path, Name})`. Foundation itself offers nothing, so there is nothing to connect to until one does. That feature checks each request with `env.Programs().Bearer(w, r)`, which answers for itself when the token is not good.
- **Connecting**: the program is refused with a 401 naming `/.well-known/oauth-protected-resource<path>`, reads `/.well-known/oauth-authorization-server`, and sends the person to `/connect`. That is a page of the workbench rather than of the server, since the session's cookies are sent only to `/api` and never along with a visit from another site. Signed out, they sign in first, as anywhere. The page says which account it would work as, and asks where it starts, whether it may change things or only look, which is chosen unless they say otherwise, and what is under *Changed in forge 77g-2* below.
- **Known programs** are in `known.go`: Claude (claude.ai) and Claude Code, by the client ids and return addresses their maker publishes. Any other is refused, and no address a stranger names is fetched. A new one is an entry there. A return address on the person's own computer matches whatever its port.
- **Tokens**: an access token lasts 15 minutes and is good for one address of the server only; it opens no session, and a session's token is not taken in its place. The connection is read at every use, so taking it away works at once. A refresh token lasts 30 days from its last use and is replaced each time; one used again 2 minutes after it was replaced, or a code used twice, ends the connection.
- **It is the person**: the feature works with `Programs.Access`, a member's access token in one of their tenants, so every check, row rule and history entry is theirs. Never give that token to the program. No program works in the root tenant, nor in one that asks for two-factor sign-in of a person who has not set it up: connecting offers to, and a connection from before stops when the tenant's notice runs out.
- **What ends it**: *Disconnect* in Account › Security, the program itself (`/oauth/revoke`), and whatever ends the person's sessions (`Sessions.RevokeUser`: a new password, turning two-factor sign-in on or off, a reset, a disabled account, being taken out of the tenant it starts in).

REST, for the signed-in person: `POST /identity/programs/look|approve` (what a program asked with; `approve` gives where to go next), `list`, `disconnect {id}`. For programs, outside `/api/v1`: `POST /oauth/token`, `/oauth/revoke` and the two `/.well-known/` documents. A server behind a proxy must be sent those paths, and told its own address with `--public-url`.

## Built in forge 79a-1: a tenant that is a person's own

A tenant may be **a person's own** (`Tenant.Kind` `personal`, `PersonalOf` whose it is; every other tenant's `Kind` is empty). People see it as a *personal tenant*. It is a tenant like any other, with the same applications, roles and Volumes; what differs is who gets in.

### The rule

- **At most three people** (`identity.MaxPersonalPeople`), each there because they said yes, and at most ten guests. A question that waits takes a place, so a third and a fourth cannot both say yes.
- **Each person has at most one** of their own, held by a unique index over `personal_of`. They may be in others'.
- **Every way in asks `identity.Admit`**, inside its transaction: a `Membership`'s own `BeforeCreate` calls it, so a new way to add somebody cannot forget; a guest made a member calls it too. Only `identity.Agreed(tx)` lets a member in, used where a question was answered or where what was there is brought back. `LockTenant` holds the tenant's row, so two servers take turns.
- **Roles stay with those who are in it**: `authz.SetTenantGuard(identity.PersonalGuard(appDB))` in `serve.go` refuses a role in it to anyone else, and taking *Owner* from the person whose tenant it is. A refusal is 409 with words for a person (`authz.Refused` reads them).
- Somebody is let in to help (`KindHelper`) only by the yes of the person whose it is (forge 79a-2, below).

### Questions

A `PersonalAsk` (application database) is a question to one person: `turn` (a tenant they are in would become somebody's personal one), `join` (to come in) or `own` (to take it over). It waits 14 days, and after a no the same person is not asked again for 30 days.

- Somebody is asked in by their username, or by email since forge 79a-3 (below), and the answer is the same whether or not anybody has it.
- The person asked sees it in the account menu and in *Account › Tenants* (`Account.asks` counts them). No notification is written, since the bell belongs to one tenant and a business must not learn of it.

### Making one

`tenantservice.MakePersonal` makes a new one, or turns one the caller owns into one **where it stands**: the same id, with everything in it and every role as it was. If others are in it they are asked first, and it changes when the last says yes. **It cannot be turned back.** What stands in the way is told all at once, in words: more than three people, an open invitation, somebody who holds a role without being in it, a helper, one of the server's own tenants, or having one already; and what other features say through `identity.SetPersonalBlocker` (`wiring/personal.go`: a paid subscription, selling subscriptions to others, an open shop).

A new one needs `tenant.create` for now; who may have one, and who pays, is forge 79b.

### Handing over and leaving

- `HandOver` asks somebody who is in it; when they say yes it is theirs, and both keep the roles they had, the new one as *Owner* too.
- `Leave` takes the caller out of any tenant, a business's included, with their roles and sessions there. It refuses the person whose personal tenant it is, a tenant's only Owner, and somebody's only tenant. What they made stays.

REST, under `/identity/tenants`: `GET mine`; `POST make-personal {tenantId?, name?}`, `ask {tenantId, username}`, `hand-over {tenantId, userId}`, `answer {questionId, yes}`, `withdraw {questionId}`, `leave {tenantId}`. All need only `account.personal`, an action everybody has. A tenant's DTO carries `personal`.

In the browser: *Account › Tenants* (`editors/account/MyTenants.tsx`) does all of it, and `PersonalMark` marks a personal tenant in the workspace menu, *Switch Tenant…* and Administration › Tenants, which offers no adding of members there.

## Suspending a tenant
Built in forge 88k-5a: closing a tenant whose people do harm, at once and with a way back. *Administration › Tenants › Suspend tenant*, which needs `tenant.suspend` on `app` (a *Super Administrator*).

| | |
|---|---|
| Stops, within 5 seconds in every process | Signing in and switching to it (403 `tenant_suspended`, saying why), open windows and connected programs, its public pages (404, *This page is not available.*), hooks (503, so that they are sent again), jobs, triggers, event sources, mailboxes and bulk mail |
| Stays | Everything in it, its people, their roles and sessions, and its **subscription, which is charged until somebody ends it** |

- **`tenantservice.Suspend` and `Lift`** (`POST /identity/tenants/suspend`, `lift`, `{tenantId, why}`). A reason is needed to suspend, at most 300 characters, and its Owners are mailed it. Refused with `cannot_suspend`: tenants 1 to 3, the one that sells the deployment's applications, the caller's own.
- **Each is kept** as an `identity.Suspension` (`suspensions`, application database) with who and why, and shown on the tenant's page, those that are over too. The database allows one open suspension a tenant.
- **It is a closed tenant** ([Deleting a tenant](#deleting-a-tenant)): `tenancy.Closed` is true for both, so work that asks it needs nothing more. `tenancy.Suspended` tells them apart where a person is told something. One that is deleted too says *deleted*.
- **Sessions are refused, not revoked**, so nobody has to sign in again after *Lift*, unless their window asked for a new session meanwhile and went to the sign-in page. An open window shows no notice; it only stops answering until then.
- **What was due meanwhile is not sent in a burst**: `tenancy.OpenSince` is the time it was lifted, and what is timed goes on from there.
- **A personal tenant** can be suspended like any other. The administrator still sees neither its name nor whose it is, and only its person is told, at their private address.
- Whoever is a member of other tenants signs in to one of those.

Sign-ups for the whole server are stopped in [SignUp.md › Stopping sign-ups](SignUp.md#stopping-sign-ups).

## Deleting a tenant

Built in forge 88k-10. Until then a deleted tenant's content was kept, unreachable, for good.

| When | What |
|---|---|
| At once | It is **closed**. Nobody can open it, nothing runs in it, its public pages answer 404. All of it is still there |
| For 60 days (`identity.KeepDeleted`) | Whoever owned it, or deleted it, can bring it back as it was, with the same people and roles. A Super Administrator can too |
| Then | Its data is **removed for good**, once a Super Administrator says so, or by itself if they switched that on (Settings › System › Tenants, `identity.removal`, off at first). Its owner may also choose *Remove now* |
| Afterwards | One row is left: its number and the two dates. Backups hold it until they run out |

### Closing
- `tenantservice.Delete` needs `tenant.delete` (the *Owner*, or a *Super Administrator*). It refuses tenants 1 to 3, the tenant that sells the deployment's applications (`tenant_sells`), and one whose subscription would be charged again (`tenant_paid`). Only a service gives `RemoveAt`, the day its data may go, for people it told long before (forge 88k-4b).
- In one transaction its row, members, grants and groups go into an `identity.Removal` (table `removals`, application database), whose `Snapshot` is what bringing back writes again. Helpers and open questions of a personal tenant are not kept.
- `features/tenancy` is what a process knows about deleted tenants: `Closed`, `Gone` (its data is being removed) and `OpenSince`. The process that deletes hears at once, every other within 5 seconds.
- A closed tenant is refused by `authz.Check` whoever asks, a service too; its jobs, triggers and event sources wait; its public addresses answer 404 (`wiring.RoutesAll` looks for a closed tenant's number in the path), hooks 503, so the service outside sends them again; its mailboxes and bulk mail stop.
- Work that came due while it was closed runs when it is back; times that repeat go on from then.

### Bringing back
`Restore` puts the snapshot's rows back, but for people who are no longer there. It is refused once removing has begun (`removal_begun`). Whoever deleted their account while the tenant was closed is removed from it then (`identity.RemoveAgain`).

**A personal tenant is its person's alone**: only they bring it back, and not beside another of theirs (`has_one`). A Super Administrator sees that one waits and until when, never its name or whose it is, and may remove it only once its time is over.

### Removing
`identity/removal` does it. Each process sweeps every 5 seconds; one at a time works on a tenant, under a lease, and every step can be run again, so a stopped server goes on where it was.

1. The row becomes `running` and its snapshot is cleared: from here there is no way back. `Gone` stops anything from making a stream or bucket of the tenant again.
2. Every **part** removes what it keeps, then every part is asked what is left. Two looks in a row must find nothing.
3. What is left or failed is tried again, later each time, and shown to a Super Administrator in words.

Most of what a tenant has is found by its id, so **a new table with a `tenant_id`, a stream, bucket or object store named after a tenant, and a shared bucket's key with a tenant in it need nothing more**. What is elsewhere contributes a `removal.Part` (`identity.removal`):

| Part | What |
|---|---|
| `database` | Every row with its `tenant_id` in both databases, tables of its own (`rec_<id>_…`), and grants, groups, tokens and settings, which are found by scope |
| `streams` | Its streams, buckets and object stores, in its own NATS account too |
| `shared` | Its keys in buckets all tenants share |
| `folders` | Its Volumes and LanceDB folders; each process removes its own |
| `workers`, `mail`, `bulkmail`, `account` | The containers its agents work in, its mail and its identities at the bulk mail provider, its NATS account's record |
| `secrets` | Its secrets in Vault, every version (`metadata` delete, which `scripts/secrets/init.sh` now allows) |

Stays on purpose: `app_entitlements` and the AI credits' accounts, which are the seller's bookkeeping, and the numbers of its containers in the root tenant's history.

Tenants deleted **before** this was built are looked for once at each start (`removal.Leftovers`) and listed as *Deleted before*: they have no snapshot, so they cannot come back, and are only removed when somebody says so, never by themselves.

A server restored from a backup (`serve --hold-work`) removes nothing until its work is released, and closes again what was deleted since ([After a restore](#after-a-restore)).

### REST and browser
`POST /identity/removals/list|restore|now`; `now` asks for the caller's password again, or a second step. Administration › Tenants has *Delete tenant…*, where its name is typed, and *Deleted tenants*, with how far each is; the people who owned one find it in *Account › Tenants* as well (`editors/tenants/DeletedTenants.tsx`).

## Taking your things with you

Built in forge 88k-11. A person takes what is in a tenant with them as one zip that opens without Axiom.

| Kind | What is in it | Who may |
|---|---|---|
| *What I made* | Records they made, files they uploaded, documents they started, their own chats and Chronicle entries | Anybody in the tenant, and they can still download it after leaving |
| *Everything* | Every record, document, file and Volume they may read, whoever made it | An *Owner*, once a day, and only while they are one |

- **Asking**: `tenantservice.Export` (`POST /identity/exports/ask`), after confirming who they are. One at a time for a person and tenant (`export_running`), five a day (`identity.MaxExports`, `export_too_soon`). *Account › Tenants* asks and lists them, *Leave…* and *Delete tenant…* offer it first.
- **Making**: `features/takeout`. Each process sweeps every 5 seconds; one makes it, under a lease, and another starts it again if that one stops, three times at most. It is written straight into the object store `EXPORTS_<tenant>`, never kept in memory, so its size does not matter.
- **Read as the person**: every part runs with their principal, so roles and row rules decide. What is private to somebody else is left out, for an Owner too.
- **Kept 7 days** (`identity.KeepExport`), for the person who asked alone. It goes with the tenant when that is deleted. The bell tells when it is ready (`workbench:account/tenants`).
- **In it**: records as CSV and JSON lines, a folder for each app; files as they came; documents as Markdown beside the original; chats and Chronicle entries as Markdown; `Your account.json`; and `Read me first.md`, which says what is where and what could not be put in.

A feature that keeps something a person made outside the records, Docs, Volumes and chats contributes a `takeout.Part` (`identity.takeout`), which writes through `Job.Create` and says with `Job.Warn` what it left out. To read all records of a type as somebody, use `data.Walk`, which holds one at a time.

Volume files name no author, so they are only in *Everything*.

## Deleting an account

Built in forge 88k-9. A person deletes their own account, a member or a guest. Nobody else can do it for them: a Super Administrator can only have them asked.

| When | What |
|---|---|
| At once | It is **closed**. They are signed out everywhere, nobody is let in as them, and no agent, job or connection works as them |
| For 7 days (`leaving.Wait`) | They bring it back by signing in, or by the link in the letter they got |
| Then | What was theirs is **removed for good**, by itself, after a last letter |
| Afterwards | Their `User` row is left with its number, named *Deleted person* (`identity.DeletedName`), and the two dates. Their username and address are free again. Backups hold the rest until they run out |

**What goes, and what stays**: what identifies them and what only they could see goes. What they wrote for others stays with the tenant, by *Deleted person*.

### Closing
- `identity/leaving` does it: `Look` says what to settle first, `Close` closes, `Undo` brings back. *Settle first* (409 `settle_first`): the last *Super Administrator* cannot go, and each tenant they alone own is given to somebody else or named in `with`, to be deleted along with the account. If one of those cannot be deleted, such as one still subscribed, nothing is.
- A tenant they are the last in without owning it is not theirs to delete, so it does not stop them.
- It asks who they are again (`identity.ConfirmedFor`, 403 `confirm_needed`); a guest gets a code by mail.
- **Being asked**: *Users › Ask to delete…* mails a link, for somebody who wrote in and cannot sign in. Nothing happens until it is opened and confirmed there. Opening a link changes nothing by itself, since mail programs open links too.
- **Letters** go to every address of theirs. The one that asks goes to the private address alone if there is one, since its page names a personal tenant. Nobody else is shown that address, errors included.
- A guest who is also a member deletes the account in the workbench. A guest's sign-in code offers nothing first: it brings the account back.
- `features/tenancy` tells every process within 5 seconds who is closed (`tenancy.PersonClosed`).

### Removing what was theirs
`identity/removal` sweeps as it does for tenants, and each **part** (`removal.PersonPart`, point `identity.personal`) removes what it keeps and then says what is left, until two looks find nothing.

| Part | What |
|---|---|
| `connections` | Accounts they connected, first, so that nothing is fetched or sent for them again |
| `modes`, `workspaces`, `activity`, `push` | Their own chat modes, workspaces, recent activity, and the browsers they get notifications in |
| `records` | Records that were theirs alone, with their files, search entries and **every event** ([Records.md](Records.md#built-in-forge-88k-9-forgetting-records)) |
| `trials` | Their name and address on a place in the free trial; one that runs keeps its place |
| `downloads`, `chronicle`, `tenants` | Copies they asked for; chats, Chronicle entries they did not share, settings |
| `secrets` | Their secrets in Vault |
| `account` | Memberships, roles, sessions, factors, and last of all the name and addresses in the row |

**Which records are somebody's own** is said for each shipped entity type that points at a person, by a `personal.Kind` (`records/personal/shipped.go`; an app's repository adds its own with `personal.Add`): `Goes` with a rule, `Under` another type, or `Stay` and why. A type that says nothing fails `personaltest.Check`. A type a tenant made itself stays with the tenant.

**A table** that says whose a row is, or how somebody is reached, is named in `removal.AppPersonRows` or `TenantPersonRows` (what goes), or in `PersonStays` with why. `TestEveryPersonColumn` fails for a new column until it is.

A **sign-up** that came to nothing goes. One a workspace came of holds their yes to being charged, with who gave it, and stays as proof as long as `signup.Purge` keeps it. Whose a subscription or purchase was stays too, by number.

Not removed: names inside texts others wrote, a file uploaded and never put on a record, a mailbox on Axiom's own servers (the tenant's), old versions in LanceDB until it is compacted, the bytes of erased messages in NATS's own files until it rewrites them (no request reads them), and log lines until they run out.

### After a restore
A backup from before would bring back whoever was deleted since. The restore script leaves the list of deletions the replaced server and the newest backup had, without names, in the table `removals_since`. `removal.ApplySince` reads it at the start, before anybody is let in and while work is still held: it closes again what was closed, brings back what was brought back, and what had been removed is removed once work is released. A line it cannot apply stays for the next start and is logged.

If the machine itself is lost, what was asked after the newest backup is lost with it.

### REST and browser
`/identity`: `GET leaving` (what to settle), `POST leave {with}`, `POST leaving/link {token, do, with}` (what a letter's link does, and doing it), and `POST come-back {username, password}`; `/identity/users`: `GET leavers`, `POST ask-to-leave`. *Account › Profile* has *Delete my account…* (`editors/account/DeleteAccount.tsx`), `/leaving` is where letters lead, and *Users* lists *Deleted accounts*.

## Changed in forge 79a-2: a personal tenant is closed to staff

### Closed to whoever looks after the server

**A role held on the whole server ends at a personal tenant.** `authz.SetOwnTenants(identity.OwnTenants(appDB))` in `serve.go` tells the policy which tenants are personal, and the access check leaves out every grant on `app` for a path under one ([RBAC.md](RBAC.md#changed-in-forge-79a-2-a-persons-own-tenant)). So no feature has to remember it, and somebody in it, a Super Administrator or not, holds there what was granted there.

What is left to whoever looks after the server is what they hold on the server itself: that the tenant exists, how many are in it, its subscription, AI credits and bulk mail, and switching off an account.

- **Its name is not shown to them.** Lists for staff call `identity.HidePersonal`, `StaffTenants` or `StaffTenantName`, which say *Personal tenant of ana* to everybody who is not in it. The list of users leaves out memberships of somebody else's personal tenant.
- **Logs**: a reader of every tenant's logs (`logs.readAll`) does not get those of personal tenants (`logsservice.Without`), nor do alerts quote them. One that was deleted stays closed too (`Removal.Personal`), since its logs outlive it. While it cannot be read which tenants are personal, nothing is shown.
- **The account is no way round.** When an administrator sets a new password or email address for somebody, or takes away their second steps, everybody in that person's personal tenants is told in the bell (`identity.ByAdministrator`, `wiring/personal.go`).

What this does not change: whoever runs the machines can read the disks and the database. It is a rule of the application, not encryption.

### Help, with a yes

`tenantservice.Help` ([above](#changed-in-forge-77b-4-help-in-a-tenant)) lets nobody into a personal tenant. It asks the person whose it is: a `PersonalAsk` of the kind `help`, with who would come in, for how long and why in the asker's words, one at a time. The person is told in the bell and answers in *Account › Tenants*. With their yes, and only if whoever asked still may, the account comes in with the role *Support* and nothing else, until the time is up. No role in an application can be asked for with it.

Everybody in the tenant sees who was let in, from when to when, also afterwards, and any of them can end it. Handing the tenant over takes the question back.

### Switched on by whoever runs the server

The setting **`identity.personal`** (*Settings › System › Sign-in › Personal tenants*, for the whole server) is **off** at first, since a business's own server has no use for them. Off, nobody makes one (`personal_off`); those there are stay as they are.

## Built in forge 79a-3: a private address, and asking in by email

### The private address

An account has one address that its businesses know (`User.Email`). A person may give a second one, the **private address**, which nobody but they is ever shown. It is a table of its own (`PrivateAddress`, application database), so that whatever reads a `User` cannot give it away. Never add it to a DTO about somebody else, a log or an error (`factors.Keeper.Send` names no address when mail fails).

- **Confirmed with a code** mailed to it: six digits, 15 minutes, five tries, five codes an hour. Giving or changing one needs the person to have confirmed who they are; the address before it is told. It can be changed, not taken away.
- **The account's own address** is refused (`same_address`) unless the person says that nobody else reads it.
- **A personal tenant asks for one** (`identity.NeedsAddress`, 409 `needs_address`): making one, turning one, joining one and taking one over. In the browser `usePrivateAddress().run(fn)` (`session/PrivateAddress.tsx`) asks for it where it is missing and then does `fn` again.
- Code that has another proof that somebody reads an address, such as a link they opened, keeps it with `factors.SetAddress(tx, user, address, now)`.

### What is mailed there

Who came into or left a personal tenant (`TellJoined`, `TellLeft`, `TellRemoved`), a question to let somebody help and what came of it, an administrator who changed how somebody in it signs in, every notice about the account's security, and the first time a personal tenant is opened with a new browser (`KnownDevice`, the hash of a cookie; the first browser is not told). `Keeper.TellPrivately` and `TellSide` mail without waiting, and only those who have an address.

### Getting back in

| | |
|---|---|
| *Forgot your password?* on the sign-in page | Asks for the username and says the same whoever it is. A link that works once, for an hour, goes to the private address only, one in ten minutes at most. It sets a password, ends every session, and a second step is still asked |
| A lost second step (`Lost.go`) | The letter goes to the private address once it has been there for 30 days, or when the account has no other; before that to the account's own, so that whoever is briefly in an account cannot take it over by giving an address |

**Whoever changes how somebody signs in does not get into their personal tenant.** When an administrator sets a password or takes away second steps, or the way back went to the address a business reads, `identity.ProveAddress(tx, user)` marks the account, and its next sign-in asks for a code from the private address (`SecondStep.Address`, method `address`) after everything else. A mark goes when the code is given, or when a new password is chosen with the link mailed there. It holds for the whole account, since one sign-in opens every tenant of a person. Somebody who has lost that mailbox too cannot get in: nobody else may decide it for them.

### Asking somebody in by email

*Ask* takes a username or an email address. An address gets a link (`/invite#…`) that works once, for 14 days, and takes one of the three places until it is answered; ten are mailed a day at most. The answer to the person who asks is the same whether or not the address has an account.

- **Without an account**, the person chooses a username and a password and is in. The address becomes their private one, and `User.Email` stays empty.
- **With one**, they sign in first and say yes as that account, having confirmed who they are. The address becomes their private one unless they have one.
- *No, thanks* answers no. A link that was used, taken back or ran out says which.

These are `PersonalAsk`s with an email address, answered through `invitationservice` (`Look` and `Accept`), and `identity.JoinTenant` puts somebody into a tenant for both kinds of invitation.

REST: `GET /identity/private-address`, `POST /identity/private-address/give {address, mine}` and `/confirm {code}`; `POST /identity/step/mail {id}` mails the code of a sign-in again; `POST /identity/password/forgot {username}` and `/password/new {token, password}`; `/identity/tenants/ask` takes `email` in place of `username`.

Going back to 0.5.x keeps the addresses, but that release does not ask for the code.

**Since forge 88k-12** the $5 plan bought alone on the website makes one too, with an account that has only a private address ([SignUp.md](SignUp.md) › *A plan alone*). `identity.HasAccount(tx, address)` tells the server, never a page, whether any account has an address, own or private.

## Built in forge 79c-1: *My day*, over all of a person's tenants

`myday.mine {today, zone}` (`features/myday`) is a live query that gives today's and tomorrow's events, the tasks due by tomorrow and the unread notifications of **every tenant the caller belongs to**, joined for their own connection:

- **Each tenant is asked as the person is there**, on a context of its own (trace, log context, access watch), and only what its own applications answer: `records.find` of `calCalendar` and `calOccurrence`, `tasks.myDay` and `notifications.mine`. A tenant's access rules, app roles and closing decide as ever.
- **Whose tenants**: `identity.DayTenants`, the person's memberships as a member. One they are let into to help, and one that was deleted, are left out. One that asks for two-factor sign-in they have not set up is named (`asks`) and nothing of it is read.
- **Which calendars**: the person's own, those shared with them and the team's. Not rooms, not the planner's blocks, and not other people's, though an Owner may read them.
- **Each part is `ready`, `waiting`, `none`** (the application is not there, or not for them) **or `silent`** (it did not answer within ten seconds, and is asked again). One tenant that is silent does not hold up the rest.
- **It follows**: a change shows as each query's own does; the list of tenants is read again every ten seconds and whenever the person's access in one of them changes, so a membership that ends takes its part away at once.
- **Nothing of one tenant is kept in another.** The joined answer is only in memory and on that connection. The query is `Direct` (`Live.md` › *Changed in forge 79c-1*), so no page, graph or tool can read it. The editor reports no subject, so neither the activity history nor a chat hears more than that *My day* is open.

In the browser it is `editors/myday/` (kind `myday`, AgentOS › *My day*, offered to everybody since forge 099-120). A press opens the thing's `workbench:` link: here when this tab is in that tenant, else through `workspaces.switchTenant({tenant, open: {link, read}})`, which asks about unsaved work, leaves the link in the tab's session storage (`workbench/arrival.ts`, once, and only for that tenant) and opens it on arrival. A notification opened that way is read there. `markRead` (`notifications/markRead.ts`) is the one way to mark one read.

Tests: `go test ./features/myday ./features/identity -run 'Day'`, `yarn test` (`day.test.ts`, `arrival.test.ts`); over the real applications, with words looked for in everything the other tenant keeps, Forge's `go test ./features/starter/calendar -run TestMyDay`.

## Built in forge 79b-1: seats for a tenant's members

**A tenant's seats** are what its subscriptions hold for its members:

- **A sold item says so**: `catalog.Sale.Members` (*Its people are the tenant's members: each takes a seat*, off at first), set in *Application catalog › Subscriptions* beside `Seats`. A subscription to it holds `Sale.Holds(quantity)`: its `Seats` (one when left blank) for each bought, or one for each bought of an item that only adds people. Such an item may open no application at all, being only a seat. It cannot be each person's own plan (`Plan`, 400 `bad_sale`).
- **Limited or not**: `SeatsOf` (`appcatalogservice/impl`) adds up the tenant's subscriptions that are paid, or late and still in their days of grace. A tenant that never had one is not limited: those made by hand, those from before, and all of them until somebody marks an item. One whose subscription stopped is limited to what is left, which may be none. A free trial's seats count, but not as paid.
- **Who has one is worked out, never kept**: the members, in the order they came in, up to the number of seats (`identity.Seated`). Someone past the last seat stays, with everything they could do; the tenant only takes in nobody new until it fits.
- **Taking one**: every way into a tenant passes `identity.Admit`, which locks the tenant's row, so two people added at once cannot both take the last seat: the second is refused with 409 `no_seat_left`. A guest made a member comes in anew, and takes one.
- **Guests take none**: a limited tenant has up to five for each seat (`identity.GuestsPerSeat`) in place of the 20 of the others; guests of a space keep the space's own allowance.
- **`identity.HasPaidSeat(tx, tenant, user)`** is the one answer to whether a business pays for somebody. A trial's seat does not count.

**One more seat** (`appcatalogservice.SeatPrice`, `AddSeat`; `POST /apps/catalog/seat-price|add-seat`, for whoever holds `app.install` on the tenant):

- It goes on a subscription each of whose number is one seat, the one that costs least a month, through the seller's Billing (`fn-billing-changeSubscription`), which charges the rest of the month with the next bill. The seat is there at once, without waiting for Stripe's event.
- With no such subscription yet, it is one of its own: `AddSeat` gives the address of Stripe's page, and the seat is there once it is paid.
- `AddSeat` is sent the number of seats its price was read with, and is refused (409 `seats_changed`) when that is another by now, so two presses do not buy two.
- With an unpaid subscription and none to add to, it says so and names it, for the *Pay* button.
- `apps.seats {tenant}` is the same as a live query, by which an open list of members follows a seat bought elsewhere.

In the browser, *Members* of Administration › Tenants says how many seats are taken and offers *Add a seat…*. Adding somebody who finds none opens the same dialog, with the price first; one press then adds the seat and the person (`SeatDialog.tsx`, its words in `seatText.ts`).

Tests: `go test ./features/identity/services/tenantservice/impl -run TestSeats`, `./features/apps/services/appcatalogservice/impl -run TestTenantSeats`, `yarn test` (`seatText.test.ts`).

## Built in forge 79a-4: leaving a personal tenant with one's things, and closing one

**Going out of a personal tenant** (`identity/Parting.go`). Whoever leaves one, is taken out of it, or is still in it when it closes gets a copy of what they made there, without asking:

- It is an `identity.Export` with `Parting`: made at that moment by *Taking your things*, kept 14 days (`KeepParting`) rather than 7, listed in Account › Tenants under *Your copies*, and told of by a letter to the private address. It does not count toward the copies a person may ask for in a day.
- It holds what they made and nothing else, as every copy with `Mine` does.
- They are out before it is written, so it is read by what they held: `Export.Kept` has their grants (`authz.GrantsIn`, read before the transaction that ends their membership), and `authz.WithKept` puts them on the context of that work alone. Kept grants let a person **read**, never change anything, and only that person in that tenant.
- A copy that fails is tried again for days, with longer waits; what they made is still in the tenant meanwhile.
- A business's tenant gives no such copy: *Take your things…* is there before leaving, and what an employee made is the business's.

**Closing one** (`tenantservice.ClosePersonal`, `KeepPersonal`; `POST /identity/tenants/close-personal|keep-personal`), for the person whose it is:

- **Alone in it**, it closes at once: it is a deleted tenant like any other, brought back for 60 days in Account › Tenants.
- **With others in it**, it closes 14 days later (`CloseNotice`, `Tenant.ClosesAt`). They are told at their private address and see the date. Meanwhile everything works, they may leave or be handed the tenant (which ends the closing), nobody new is asked in, and *Keep it* takes the closing back.
- **On its day** `SweepPersonal` (run in every process by `wiring/help.go`, the row locked) first has the others' copies made and closes it only once they are there. It does not close, and its person is told why, when it has become their only tenant or has a subscription that would be charged again. A suspended one waits until it is lifted.
- **Afterwards** the others' copies are still theirs to fetch, though the tenant is closed. Its data cannot be removed for good before those days are over (409 `parting`).
- `tenantservice.Delete` refuses a personal tenant with others in it (409 `personal_people`), and deleting an account asks to close or hand it over first.

Tests: `go test ./features/identity/services/tenantservice/impl -run 'TestClosePersonal|TestNotClosed|TestDeletePersonal'`, `./features/takeout -run TestParting`, `./features/authz -run TestKept`.

## Built in forge 79b-2: a personal tenant while a business pays

**Who may have one for nothing** (`identity/Sponsor.go`): `identity.Sponsored(tx, user)` is true while the person is a member of at least one tenant that pays a seat for them (`HasPaidSeat`, forge 79b-1), or of one whose `Tenant.Sponsors` is set. It is worked out whenever it is asked and kept nowhere. A guest, a helper, a free trial, a personal tenant and an application given by hand sponsor nobody.

- **A tenant that is given away** has no seats that anybody pays, so a Super Administrator says that its members count as if it had: *Its members may have a personal tenant for nothing*, in Administration › Tenants › Subscription (`tenantservice.Sponsor`, `POST /identity/tenants/sponsor`, action `tenant.sponsor` on `app`). Its own Owner neither sets nor sees it.
- **Making one**: `MakePersonal` with no tenant is allowed to whoever is sponsored, as to whoever may make tenants.
- **Told once** (`OfferPersonal`, `User.PersonalOfferedAt`): `GET /identity/tenants/mine` has `offer` until the person makes one or answers *Not now* (`later-personal`), and the account menu its dot. Only they are told: no notification is written, since those are records of a business's tenant.

**What the Personal plan holds** is the bundle `personalbundle` (`catalog.PersonalPlan`), a package like any other, so its contents are data. It is open to a personal tenant while `identity.PersonalCovered` says that somebody in it is sponsored (`appcatalogservice.Deps.Covered`; an item's `by` is `personal`). Nobody else is offered it for that reason. What is offered to a tenant by hand stays as it was. When nobody covers it any longer the plan is no longer offered; what becomes of what is installed is said under *Built in forge 79b-4*. A sale of the plan (forge 79b-3) names this bundle as its application.

The browser installs the bundle once the tenant is made, and tries again (three times) when the server's own library applications were being put into the new tenant at that moment (as `installApp` in `wiring/invitations.go` does).

**What a business is told**: beside its seats, that each paid one includes a personal tenant (`seats.personal`, a yes or no about the plan). Never who has one, how many do, or that anybody does: a new query, tool, export or page that a business reads must not ask `Sponsored`, `PersonalCovered` or `PersonalTenant` about its members.

Tests: `go test ./features/identity/services/tenantservice/impl -run TestSponsored`, `./features/apps/services/appcatalogservice/impl -run TestPersonalPlan`.

## Built in forge 79b-3: paying for a personal tenant

Whoever no business pays for may pay for the Personal plan themselves, in Account › Tenants (`editors/account/WhoPays.tsx`, its words in `payText.ts`). Each person pays for themselves; or one pays for everybody in the tenant who says yes to it.

**What is sold** are the items of the seller's Billing whose sale (`catalog.Sale`) is marked `Plan` (each person's own plan) with the bundle `personalbundle` as its application: one billed by the month, one by the year if there is one. The price is that item's rate and stands nowhere else. Where nothing is marked so, nothing of this is shown.

**What is kept** is only what people said (`catalog.PersonalBill`, table `app_personal_bills`, a row per tenant and person): that they offer to pay for all (`PaysAll`, unique, so one person at a time does), whose offer they took or did not want, and whether their subscription ends because nobody needed it (`Idle`). Who is on which bill is worked out from it, from the subscriptions (`catalog.Entitlement` with `UserID`) and from `identity.Sponsored` each time it is asked. `identity.PersonalCovered` now also says yes for somebody who pays (`identity.SetPaysPersonal`).

**Paying** (`appcatalogservice.PayPersonal`, `POST /apps/catalog/pay-personal {tenantId, item}`) follows [what sign-up does](SignUp.md#from-a-card-to-a-workspace-forge-88k-3): a `catalog.Purchase` is written before Stripe is asked, for the tenant, or for none yet; Stripe's page is open for 32 minutes; and once Stripe says it is paid, the purchase is joined to that tenant once (`JoinPurchase`), or the tenant is made (`identity.NewPersonal`) and its applications installed. What may not be used after all (the tenant is gone, they have another by now, somebody else paid) is canceled and paid back, and the person is told. It goes on when the browser is closed: `KeepPersonal`, run by `selling` on every process beside its other work, finishes what was paid.

**Who pays** (`SetPersonalBill`, `POST /apps/catalog/personal-bill {tenantId, do, from}`): `all` offers to pay for everybody, `mine` goes back to oneself, `yes` and `no` answer an offer, `stop` ends the caller's subscription when what is paid is over, `keep` takes that back. `KeepPersonal` keeps each subscription in step:

- the quantity is the people it is for: whoever pays, if no business pays for them, and each who said yes whom nothing else covers. Stripe puts the difference on the next bill;
- whoever says yes to another's offer keeps their own until the end of what they paid, and is on the other's bill from that day, so no day is paid twice;
- one that nobody needs ends when its period does, and goes on by itself if somebody needs it before that. One that a person ended is never started again for them;
- whoever leaves, or whose tenant is gone, stops paying.

**What each is shown** (`PersonalPlans`, `GET /apps/catalog/personal`): their own subscription; who offers to pay for them; and, to whoever offers, each person's answer and whether they are on the bill. Never another's price, date or late bill, and to nobody why a person costs nothing.

**A change right after another.** Billing hears of a change only when Stripe tells it, so the Billing graph `fn-billing-changeSubscription` takes `once`, an id of that change alone: with it, what is asked goes to Stripe even when Billing's record says it is so already. Without that, *Keep it* pressed within a second of *Stop* was dropped. Give it wherever people can press twice.

Tests: `go test ./features/apps/services/appcatalogservice/impl -run TestPersonal`.

## Built in forge 79b-4: when nobody pays any more

**Whether somebody is paid for** is asked as in 79b-3: they or a business elsewhere, their own subscription, or that of whoever's offer they took. Nothing keeps the answer. What is kept, in their row of `app_personal_bills`, is who paid last (`Paid`), since when nobody does (`LapsedAt`), until when everything goes on all the same (`FreeUntil`) and the last mail about it (`Told`). `KeepPersonal` writes them, each change once whichever process comes first; it looks each minute at the tenants somebody said or paid something in, or came into in the last two hours without having been seen (forge 79e-1: a business that stopped within the hour left them no days), and once an hour at every personal tenant.

**How long everything goes on**, for that person alone:

| Who paid last | Free from then |
|---|---|
| A business, or they elsewhere; or nobody yet, in a tenant that has the plan | 60 days |
| They themselves | 14 days from when the subscription stopped, as after any other (88j-3) |
| Somebody else in it | 14 days |

**Then they read and export only.** `Holds` works out from the above, each time, what is held: the applications of the Personal plan that nothing else gives the tenant (another subscription, or a person's offer), as a `Hold` with the person's `UserID`. `selling.Keeper` hands those to `authz.SetPersonHolds`, so that `authz.Check` and `HeldFor` refuse that person, and an agent that works for them, and nobody else. When it is so of everybody in the tenant the hold is the tenant's (`UserID` 0), and stops its own work too, as 88j-3 does. The tenant's subscriptions to a person's own plan therefore hold nothing by themselves any more, and what 88j-3 told in the tenant about them is not told there. While somebody has free days left the plan stays the tenant's (`stillFree`).

**Paying, being taken onto a bill or a business paying again** takes the dates away, and since a hold is worked out and not kept, it is open as soon as that is seen: at once for a payment, within a minute for a business.

**Told privately** (at the private address, forge 79a-3): when it stops, a week before the free days end (three and a half days, when there are 14), and when they are over. To that person alone, that nobody pays and never why or who. A mail that could not go out is tried again five minutes later, so one that falls into a restart is not lost. Nothing goes to the business or to the others.

**Deleted a year later.** Once nobody in it can change anything, for 365 days, and nothing else keeps it (a subscription that is paid or in its days of grace, a payment under way, an offer by a person, being suspended, closing already, or the plan no longer being sold), its people are told 90, 30 and 7 days before (`app_personal_ends`: the day, and how many warnings). A warning that went out late moves the day, so there are always at least 88, 28 and 5 days after them; one that reached nobody does not count, is logged, and is tried again each hour, so nothing is deleted that nobody could be told of. Then what each of the others made is put together for them (79a-4), and the tenant is deleted as any other (88k-10), so its person can bring it back for 60 days more. A trial's personal workspace in which somebody has been paid for goes by this rule and not by 88k-4's.

**Held to nothing**: a personal tenant in which nobody was ever paid for, and every one of them where the Personal plan is not sold.

Tests: `go test ./features/apps/services/appcatalogservice/impl -run TestUnpaid`, `TestHeldForOne` in `authz`, `TestUnpaidPersonal` in `tenantservice`.

**The month's AI** (forge 79b-5): whoever is paid for, or is in the free days after that, has some AI credits each month for themselves ([Usage.md](Usage.md) › *Built in forge 79b-5*). `appcatalogservice.Covers` tells who.

## Built in forge 79c-3: copying something into another tenant

Somebody in more than one tenant may copy one thing from the one they are in to another: a Docs page, a task, an idea, an event or a Volume file. `features/copyto` does it, by three live calls that answer only a person signed in. **None is a tool**: no agent, app, job, service or guest copies between tenants, and a new road that did would undo what personal tenants are for.

| Call | |
|---|---|
| `copyTo.look {kind, id}` | What would go and what would stay, in words; the caller's other tenants, each with the places a copy may go or the `problem` that keeps it out |
| `copyTo.copy {kind, id, to, place}` | Makes the copy, and gives the link that opens it there and what could not come along |
| `copyTo.rule {tenant, forbid?}` | Whether a business forbids copying out of it; only its Owner changes that (`Tenant.KeepsIn`) |

**Read as the person here, written as the person there.** Each side has its own `features.Principal`; no work ever holds rights in both, and everything is checked again when the copy is made. It is written with the commands of the app that keeps such things, in one commit, so the rules, history and triggers there are the usual ones. The side it goes to has a trace of its own, and nothing kept or logged in either names the other. `TestCopyTo` in Forge's `features/starter` holds all five kinds to that, both ways.

**A copy, not a link.** `cleaner` takes out whatever names something around the original:

| In | Out, or in its place |
|---|---|
| A link or chip to a thing in Axiom | Its words |
| Comments, suggestions nobody accepted, ids of blocks | Nothing |
| A live table or figure | Its numbers as they last were |
| A picture or file kept beside the text | Its caption or name; a picture in the text itself comes along |
| An app's table in a sheet, and the cells that read it | Nothing |

People, labels, statuses, comments, history, shelves and guests of an event stay. Files on a record (a task's, an idea's, a page's cover) are copied as files of the other tenant, by `data.CopyFilesTo`. A PDF or Word file goes as it is, with whatever is in it, and `look` says so.

**A new kind** is an entry in `kinds`: `read` gives the thing cleaned, with the lines a person sees, `places` where they may put one, and `write` makes it. A new block or mark of documents that names something is handled in `clean.go`, with a line in `TestDocument`.

In the browser, `copyTo(kind, id)` of `src/copyto` opens the window. An application's ⋮ (`app.menu`) offers it by itself on a tab that shows such a record, and a Volume's files have it in their menu. The places are searched by words only: a search by meaning would hand one tenant's names to the other's model.

## Built in forge 79e-1: what a business's log says

A business's administrators read its log, and a record belongs to the tenant the session is in. So somebody making a personal tenant from *Account › Tenants* while at work left *a personal tenant was made* and its id in the business's log. Now:

- **A request about somebody's own account or personal tenant is logged for no tenant** (`logging.OfPerson`, asked by `rest.Middleware` and by `logsservice.Ingest` for what a browser forwards): only who may read every tenant's logs sees it. A new route of that kind is a line there; `TestPersonsRoutes` lists them.
- **What becomes of a personal tenant, and a sign-in, are logged for that tenant** (`log.Tenant(id)`), not for the one the session came from.

Anything that writes about one tenant while it runs in another says whose record it is with `log.Tenant`.

`forge kept` in Forge searches everything a stopped server keeps for a word, tenant by tenant, which is how it was found.

## Changed in forge 77g-2: connecting as yourself

A person may connect a program to their own account, not only to one made for it. So a connection says two more things, each asked with a tick that starts off (`ConnectedProgram`, in columns an older release leaves alone):

- **`Knowledge`**: it may search the person's Volumes and Chronicles. It also needs the tenant's own switch, `programs.knowledge` `enabled` (*Settings › AI › Connected programs*, tenant scope, off until turned on). A feature that searches for a program asks `Deps.MaySearch(ctx, principal, tenant)` **at every call**, which reads both and refuses with `ErrSearchOff` or `ErrSearchNotAllowed`, so turning either off counts at once. `ConnectedProgram.Search` is where a connection's own search settings go.
- **`WithinTenant`**: it goes without the roles the person holds on `app`, such as *Super Administrator*. The page asks only somebody who has such a role (*Use my Super Administrator role too*). A connection made before this keeps every role, since that is what its person was told, so the column says what is held back rather than what is given.

**`features.Principal.WithinTenant`** is how the second is kept. A program's access token carries it (claim `wtn`), only `Programs.Access` sets it, and the policy then counts only the person's grants on that tenant and under it: in `Check`, `RowRules`, an application's roles, *Owner*, what an agent does by its maker's rights, and in the global tenant, which such a principal does not reach. `PrincipalRef` keeps it, so a job somebody's program starts is held as the program was. New code that reads a person's grants goes through `Policy.userGrants`, never the list itself.

In Account › Security each connection shows what it may do, with the search as a switch. `POST /identity/programs/update {id, knowledge}` changes it; turning it **on** asks a person with a second step to confirm that it is them (`confirm_needed`), turning it off never does. `look` gives each tenant's `knowledge` and the person's `wideRoles`; `approve` takes `knowledge` and `wideRoles`.

What was done through a program is said beside the person's name in Activity and Undo (*through Claude*, `components/undo/through.ts`).

## Changed in forge 099-165: where a connection may search

A connection works in every tenant of its person, so its search switch belongs to all of them: it can be turned on, in Account › Security and on the Connect page, when **any** of them lets programs search, not only the one it starts in. `list` gives `tenants` with each one's `knowledge`, as `look` does (and no more `knowledgeOff`), and the pages name those that allow it (`editors/account/searchesIn.ts`). `Deps.MaySearch` still asks the tenant that is searched, at every call.

## Changed in forge 77g-5: a connection's search settings

`POST /identity/programs/search {id, search}` keeps how one connection of the caller's searches, checked by `Deps.KeepSearch`; `search: null` follows their chat again. `look` gives each connection's `search`. In Account › Security it is *Search settings*, under the search switch and shown while that is on: *Same as my chat*, or controls of its own, kept as they are moved. A program may set its own through `Programs.SetSearch`, and nothing else about its connection.

## Changed in forge 77h-1: a project a program may write in

A connection that may change things can be given one project of Tasks where it shows its own work without asking each time. `ConnectedProgram.Work` keeps it, `{"tenantId", "project"}`, empty until chosen; `programs.ParseWork` reads it. `POST /identity/programs/work {id, work}` sets it, `null` ends it: the tenant must be one of the person's, and choosing asks a person with a second step to confirm that it is them. `list` gives each connection's `work`, and Account › Security has the switch (`editors/account/ProgramWorkBoard.tsx`).

Identity only keeps the choice. The live connection still refuses a program any command but through `change.preview` and `change.apply`, so whatever writes there goes that way, takes the project from the connection and never from an argument, and looks whether it is still there.

## Changed in forge 77h-4: a place for a program's notes

A connection that may change things can also be given a place for what it learns and writes, without asking each time: one Chronicle its own entries go under, and one Library for its documents. `ConnectedProgram.Notes` keeps it, `{"tenantId", "chronicle", "library"}`; `programs.ParseNotes` reads it. `POST /identity/programs/notes {id, notes}` sets it and `null` ends it, by the same rules as `work`. Account › Security offers a new Chronicle and a new Library named for the program, or those of that name, or others of the person's own (`editors/account/ProgramNotesPlace.tsx`).

**What the program made** is remembered in `identity.ProgramNote` (`UserID`, `TenantID`, `Place`, such as `library:<id>`, the program's own `Name`, `Ref`, and `Hash`, the version it last wrote). It belongs to the person and the place, not the connection, so a program connected again finds its notes. Whatever writes there asks `Programs.Note`, and changes only what is noted and still has that version.

## Changed in forge 099-120: My day

**My day** (at the top of the main menu) is one screen of today and tomorrow for everybody: events, tasks due, what other applications add and unread notifications. Somebody in several tenants sees all of them together, each thing with its tenant's color and name, and a press opens it in its tenant, asking first about unsaved work.

- **`myday.mine {today, zone?}`** (`features/myday`) asks each tenant its own queries, as the person there, and joins the answers for the person's own live connection alone (`live.Query.Direct`, *Live.md*). Nothing of one tenant is kept in another: not in a session, the activity history, a log or a chat. Never give a page, a graph or a tool this query.
- **Which tenants**: `identity.DayTenants`, those the person is a member of; never one where they are a guest or were let in to help. One that asks for two-factor sign-in they have not set up is named, and nothing of it is read. While nobody has an account it is the default tenant.
- **Each part has a state**: `waiting`, `ready`, `none` (no such application, or not for them) or `silent` (no answer within 10 s), so a tenant that is slow holds up no other. Being taken out of a tenant takes its part away at once.
- **Applications add sections** by marking a query with `day` (*Apps.md* › *Changed in forge 099-120*).
- In the browser, `editors/myday`. A switch of tenant loads the page again, so what to open waits in the tab's own storage (`workbench/arrival.ts`).
