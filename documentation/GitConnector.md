# Git connector

Repositories as connector contracts (forge iteration 24, planned in Forge's `documentation/plans/archive/024-GitConnector.md`): reading a repository's refs, trees and files, committing changes to a branch, opening pull requests, and noticing pushes. Docs publishes to Hugo sites and `docs/` folders through it, and agents read and change code through it. Everything at runtime is in `backend/features/connectors/git`; Forge holds the Git test server's page and `forge gittest`.

## Built in forge 24a: the contracts and the Git test server

### `git.repo@1`

`git.RepoContract()`. Every operation is `read` except `commit` (`write`, `destructive`, keyed by `key`).

| Operation | Args | Result |
|---|---|---|
| `check` | — | `{ok, defaultBranch, canWrite}` |
| `listRefs` | `{prefix?}` | `{refs: [{name, sha}], defaultBranch}`, names full (`refs/heads/main`) |
| `readTree` | `{ref, path?, recursive?, cursor?, limit?}` | `{sha, entries: [{path, kind: file\|dir, size, sha}], next}`: a page (at most 1000) sorted by path; `next` is the last path, the cursor of the next page |
| `readFile` | `{ref, path}` | `{path, sha, size, encoding: text\|base64, content}`, or `{…, file}` over 1 MB: stored in the tenant's file store **as the caller** |
| `compare` | `{base, head}` | `{base, head, changes: [{path, status: added\|modified\|deleted}]}` |
| `commit` | `{branch, base?, expectHead?, message, author?, changes: [{path, content \| file \| delete, encoding?}], key?}` | `{sha, branch, before, created, unchanged, url}` |

A ref is a branch name, a full ref or a commit sha. Paths are from the repository's root (`git.CleanPath`: no leading `/`, no `.`/`..` segments, never `.git`), branch names follow `git check-ref-format`'s main rules (`git.BranchName`).

**Commit** writes every change as one commit. A missing branch is created from `base` (the default branch when left out). `expectHead` refuses with `conflict` when the branch moved. Changes that leave every file as it was make no commit (`unchanged`, `sha` the head). A change's `file` is a file of the tenant's file store the caller may use, by the record commands' rule (`git.ReadFile`: one it uploaded, any for a service principal, one the dispatcher vouches for through `heldBy`); to anyone else it does not exist (`notFound`). Errors: `conflict`, `notFound`, `invalid` (a bad path or branch, a protected branch: never `auth`, which would mark the connection failed), `auth`, `rateLimited`, `unavailable`.

**Idempotency** is double. The ledger (forge 07c) answers a retried call with the same key from any process; and a type also adds the key to the commit message as a trailer, `Axiom-Key: <key>` (`git.WithKey`), and looks for it in the branch's last 50 commits (`git.HasKey`, `git.KeyDepth`) before committing, so a crash between the push and the ledger write still makes one commit.

**Event** `pushed {ref, before, after, paths}` (`git.Pushed`), ids `ref|after`, delivery `watch` and `callback`: a type polls under a leased `Watch` now; the hook endpoint comes with 26b-2. Every move of a branch is a push, Axiom's own commits too (a host polled by heads cannot tell them apart; the mirror of 24e needs them).

### `git.review@1`

`git.ReviewContract()`: `openPullRequest {head, base?, title, body?, draft?, key?}` (keyed; an open pull request from head into base is given instead of a second), `getPullRequest {number}`, `listPullRequests {state?: open|closed|merged|all, head?, base?}` (newest first), the operations and events of 393f (below) and the event `pullRequestChanged` (the pull request, ids `number|state|headSha|updatedAt`). GitHub implements it; plain git hosts do not.

`git.Contribute(reg)` registers both contracts (source `git`); the types register themselves. Shared helpers for the types: `git.Decode` (a commit's args checked and its changes read), `git.FileResult` (readFile's result, inline or stored), `git.Diff`, `git.List` (a readTree page from a snapshot) and the result types.

### The Git test server

`gittest.repo` (`git/gittest`) implements `git.repo@1`, `git.review@1` and its own `gittest.control@1` over a repository in memory per connection (the `infratest` pattern): a fresh repository has one commit, *Initial commit* with `README.md`, on its default branch (the connection's `defaultBranch`, `main`). Blob shas are git's; commit shas are made the same way from the tree, parents, author, time and message. Its state lives in the process that serves it (`gittest.Default`, served by `serve.go`'s in-process adapter, given the record files' store with `SetFiles`): give it one adapter instance.

`gittest.control@1`:
- `push {branch?, message?, changes?}` commits as someone outside (`pushes/<n>.md` without changes), raising `pushed`;
- `fail {operation, kind?, times?}` fails the next calls of a `git.repo` or `git.review` operation;
- `protect {branch, protected?}` refuses commits to a branch (`invalid`);
- `tag {name, ref?}` points a tag at a commit (the default branch's head when `ref` is left out), raising `pushed` for `refs/tags/<name>`; `listRefs` lists tags under `refs/tags/` and every ref names them (forge 68p-1);
- `merge {number}` merges an open pull request: a merge commit on the base holding the head's changes since it forked, raising `pullRequestChanged` and `pushed`;
- `log {branch?, limit?}` gives the branches, the branch's commits newest first with the paths each changed, the pull requests and the pending faults.

`gittest.ContributeLive` adds the call `gittest.control {connection, operation, args}` (one control operation through the dispatcher, as the caller; one `result` event) and the query `gittest.log {connection, branch?, limit?}` (the log, polled each second and sent again when it changes), for Forge's page and `forge gittest`.

### The suite

`git/contracttest.Run(t, call, Options{Prefix, Push, Watch, Review, Run})` is what every `git.repo@1` type passes: a commit creates a branch and `readFile` gives back text and binary content; a path outside the repository is `invalid`; `readTree` lists children, recursively, and one entry per page; `compare` names what a second commit modified and deleted; a stale `expectHead` is `conflict`; a retried keyed commit makes one commit; `listRefs` finds the branch; changes that change nothing make no commit; with `Push` and `Watch`, an outside push arrives once as `pushed` with its paths; with `Review`, `openPullRequest` twice opens one, and it reads and lists. `Run` names a run's branches apart on a real host. `go test ./features/connectors/git/...` runs it on the test server.

## Built in forge 24b: `git.github`

`git/github` implements `git.repo@1` and `git.review@1` against GitHub's REST API (version 2022-11-28), served by `serve.go`'s in-process adapter with the record files' store (`git.ServerFiles`, a `git.LazyFiles` set once the store exists).

**Settings**: `owner`, `repo`, `token` (a secret: a fine-grained personal access token with *Contents* and *Pull requests* read and write on the chosen repositories), `baseUrl` (`https://api.github.com`, or `https://<host>/api/v3` for GitHub Enterprise Server), `pollSeconds` (60, at least 15) and `allowDefaultBranch` (read by 24d's tools and nodes). *Sign in with GitHub* and a connection for several repositories came with 393e (below).

**Reads**: `check` is `GET /repos/{o}/{r}` (the default branch, `permissions.push` as `canWrite`); `listRefs` pages `git/matching-refs`; a ref resolves through `GET commits/{ref}`; `readTree` reads the commit's tree recursively once and pages it with `git.List` (a truncated tree is `invalid`); `readFile` reads `contents/{path}?ref=`, and the blob (`git/blobs/{sha}`) when GitHub gives no content (over 1 MB); `compare` diffs the two commits' trees exactly, not from their merge base as GitHub's compare endpoint does.

**Commit without cloning** (the Git Data API): read the branch's head (`git/ref/heads/{b}`); with a key, look for it in the head's last 50 commits; check `expectHead`; make a blob only for binary content (text goes inline in the tree); `POST git/trees` on the parent's tree (a `null` sha deletes a path); a tree equal to the parent's is `unchanged`; `POST git/commits`; then `PATCH git/refs/heads/{b}` with `force: false`, or `POST git/refs` for a new branch. A racing push makes that refusal (`not a fast forward`, `already exists`) a `conflict`.

**Pull requests**: `openPullRequest` first lists open ones from `owner:head` into base and gives the first; `state` is `merged` for a closed pull request with `merged_at`; `listPullRequests {state: merged}` lists closed ones and keeps the merged.

**Errors**: 429, or 403 with `X-RateLimit-Remaining: 0` or a rate-limit message, is `rateLimited`, retryable, after `Retry-After` or `X-RateLimit-Reset`; a protected branch is `invalid`; other 401 and 403 are `auth`; 404 `notFound` (GitHub answers 404 for a repository the token cannot see); 409 and the fast-forward refusals `conflict`; other 422 `invalid`; 5xx and no answer `unavailable`, retryable.

**Events** are polled every `pollSeconds`: the branch heads (`matching-refs/heads/`) against the cursor's (a moved or new branch is `pushed`, its paths from comparing the trees; a new branch's from its last commit), and the 30 pull requests updated last against the newest `updated_at` seen (`pullRequestChanged`). The first look only notes where things are; the cursor is stored with an event. Webhooks come with 26b-2.

**Tests**: `githubtest` is a stand-in for the endpoints above over one repository in memory, behind an `httptest` server (token check, outside pushes, protected branches, injected failures, request counts); the suite runs against it, as do the error mapping and the batch shape of a commit. `TestRealRepository` runs the suite against a real repository when `GIT_GITHUB_REPO=owner/repo` and `GIT_GITHUB_TOKEN` are set; its branches start `suite/` and end with the run's time.

## Built in forge 24c: `git.https`

`git/https` implements `git.repo@1` against any host that speaks git's smart HTTP(S) protocol (Gitea, GitLab, Bitbucket, a self-hosted server), through go-git (`github.com/go-git/go-git/v5`, pinned in `go.mod`), entirely in memory: nothing is cloned to disk. Served by `serve.go`'s in-process adapter with the record files' store (`git.ServerFiles`). It has no `git.review@1`: pull requests are each host's own API (use `git.github` on GitHub).

**Settings**: `url` (the HTTPS clone URL; `http://` is refused unless `Options.AllowHTTP`, tests only), `username` (`git` when left out with a token), `token` (a secret: an access token or password), `pollSeconds` (60, at least 15) and `allowDefaultBranch`. HTTPS only: SSH keys are not supported (question 4 of the plan).

**Limits** are the adapter's `Options.Limits` (`MaxBytes` 200 MB of objects one fetch brings, `MaxFiles` 20000 files in a tree), not a configuration section, since adapters never read configuration; a repository over either is `invalid`.

**Reads**: every call lists the remote's refs (`ls-remote`; the default branch from `HEAD`'s symbolic target, else `main` or `master`), then fetches what it needs into a fresh in-memory repository: a branch or tag one commit deep; a commit sha (or a prefix of at least 7) by fetching every branch `git.KeyDepth` (50) deep and finding it there, else `notFound`. `readTree` pages the commit's flattened tree with `git.List`; `readFile` reads the blob; `compare` diffs the two trees exactly. `check`'s `canWrite` is whether a token is set, since only a push tells.

**Commit**: with a key, the branch's last 50 commits are fetched and searched for its `Axiom-Key` trailer; `expectHead` is checked against the advertised head; the parent is fetched one deep, the blobs and nested trees are written in memory (git's entry order, existing file modes kept), and the commit is pushed **without force**, with go-git's `RequireRemoteRefs` naming the head it was built on, so a branch that moved meanwhile is a `conflict` (as is a racing push's `non-fast-forward`). Changes that change nothing are `unchanged`; a protected branch or a declined pre-receive hook is `invalid`.

**Events**: `pushed` by polling the advertised heads every `pollSeconds` (the first look only notes them), each move's paths from comparing the two commits' trees (the new head's parent when the old one is out of reach). Webhooks come with 26b-2.

**Errors**: refused credentials are `auth`; an unknown repository `notFound`; timeouts and every other transport failure `unavailable`, retryable.

**Tests**: the suite runs against a bare repository in `t.TempDir()` served by git's own `git-http-backend` through `net/http/cgi` behind a basic-auth check (skipped where `git-http-backend` is not installed), with outside pushes made by the `git` command; also wrong tokens, plain http refused, a stale head, a commit on a shallow history checked with `git fsck --strict`, and a sha ref. The plan had the suite run over `gittest` served by smart HTTP; git's own server is used instead, which is also what real hosts run.

## Built in forge 24d: nodes and tools

`git/nodes` (`gitnodes`) gives graphs and the chat the repository operations, calling `git.repo@1` and `git.review@1` through the dispatcher **as their caller** (so a connection's `use` and a user's own connections apply as for *Call connector*). `gitnodes.Deps{Call, Repositories}`: `Call` is the dispatcher's `Call`; `Repositories` lists the connections implementing `git.repo@1` the caller may read (`connections.List`, wired in `serve.go`).

**Nodes** (category *Git*; each `Effects` and `External` with a `Sample`, so sandboxed runs stub them; a typed error leaves by *Error* with `error`, a retryable one fails the run so a job retries it):
- *List repository tree* (`git.tree`): connection, ref, path, recursive → entries, sha, truncated (pages gathered, at most `MaxTreeEntries`, 10000).
- *Read repository file* (`git.readFile`): connection, ref, path → content, encoding, file (over 1 MB), sha, size, path.
- *Commit files* (`git.commit`): connection, branch, message, changes (`[{path, content, encoding} | {path, file} | {path, delete}]`), base, expectHead, author, key → sha, branch, before, created, unchanged, url.
- *Open pull request* (`git.pullRequest`): connection, head, title, base, body, draft → number, url, state, pullRequest.

**Tools**: `git.repositories` (read; the connections to pass as `connection`), `git.tree` (read, at most 2000 entries), `git.read` (read, text cut at 100 KB), `git.commit` and `git.pullRequest` (`write`: they ask in the chat; an agent's run is decided by its roles, slice 51).

**Keys**: a write is keyed by `gitnodes.Key`: the job's id inside a job (so it is stable across a job's retries, whose runs differ), else the run and round; the node (`Meta.NodeID`) or tool call id; and what is written (connection, branch, message, changes; for a pull request its head and base), so a loop writing different things writes each once and a retry writes nothing new. *Commit files* takes `key` to override it.

**The default branch** (question 5): before a commit the nodes and tools call `check`, whose result now carries the connection's `allowDefaultBranch` (every type reports its setting; the Git test server has the setting too), and refuse a commit to the default branch without it as `invalid`, naming the way out (another branch and a pull request). Direct *Call connector* calls of `commit` are not refused: the rule is the tools' and nodes'.

**Tests**: `go test ./features/connectors/git/nodes` runs the nodes and tools against the Git test server behind a `Caller` (retried commits by run and by job, the default branch with and without the setting, trees, files, a pull request opened once, a retryable failure failing the run); `apps/tools`' `TestMetadata` covers their metadata.

## Built in forge 24e: repository mirrors

A **mirrored Volume** is a Volume under `<kb root>/mirrors/<name>` whose marker carries `mirror {connection, ref, path}` (`volumeservice.Marker.Mirror`). It is **read-only to everyone**: `volumeservice.Check` and `May` refuse every `write` inside one (403 `volume_read_only`), so the kb operations, collaboration rooms (opened read-only), `kb.edit` and the editors leave it alone, whatever a person's roles. Only `volumeservice.Mirrors{Root, Events}` writes it, and only for a service or app principal of the default tenant: `Ensure` (makes the Volume, or gives the one already mirroring the same thing; another Volume or another mirror's name is refused), `Write` (atomic, unchanged content skipped), `Remove` (with its index sidecar and emptied folders) and `Files`. Every write and removal is announced on the file events bus, so the index chunks and embeds it (or forgets a removed file) as it does any Volume file. Paths with dotted names, or a folder holding a `.`, are not mirrorable (`volumeservice.Mirrorable`), since dotted entries are a Volume's own.

*Sync repository mirror* (`git.mirror`, `gitnodes.Deps.Sync`): connection, ref, volume, path, from, ignore → sha, volumeId, written, removed, skipped, full. With `from` (the commit last synced) it copies only what `compare` names under the folder and removes deleted files; without it, or when `from` is no longer known (a force push), it copies every file and removes the Volume's others. It skips files over 256 KB (`MaxMirrorFile`, question 6), and vendored or generated folders anywhere in the tree (`DefaultIgnore`: node_modules, vendor, dist, build, public, resources, target, out; `ignore` replaces them). Rerunning it is harmless. `serve.go` gives it `volumeservice.Mirrors` over the kb root and the file events.

**The Repository mirrors app** is Forge's sample `gitmirror` (`starter/samples/gitmirror`): the entity type `gitMirror` (name, connection (`git.repo@1`), ref, path, volume; lastSha, status, lastError, syncedAt and volumeId set by the sync), the triggers `onPushed` (*On connector event* `pushed`: a sync job per mirror following the pushed branch, keyed by the mirror, its id the new head) and `onSaved` (a person adds a mirror or changes what it mirrors: a full sync), and the job graph `gitmirror-sync` (as the app: *Sync repository mirror* from the record's last synced commit, then `record.update` with the commit or the error). Its roles are *Mirror administrator* and *Mirror viewer*. It has no pages yet: mirrors are edited in the Data editor's records.

**Indexing code**: the index still chunks only Markdown. Mirrored code and other text files are kept in the Volume but not yet indexed as plain text (question 6's proposal); that needs the index to accept a mirrored Volume's text files and the citation openers to open them, and is left for a later part.

**Tests**: `go test ./features/connectors/git/nodes` (`TestMirror`: a first full sync, an increment, an idle sync, a lost `from`, people refused, a Volume name reused refused; `TestMirrorNode`); Forge's `go test ./features/starter/gitmirror` (`TestSeedsAndChecks`; `TestMirror`: a mirror record syncs, an outside push on the Git test server reaches the Volume through `pushed`, a job and the record).

## Built in forge 24f: `git.ssh` and keys that are never stored

Tony's G4 (2026-11-27): SSH keys as an option, protected by a passphrase the app remembers only briefly in memory and never stores. Plan: forge `documentation/plans/archive/024f-GitSSH.md`.

- **`git.ssh`** (`features/connectors/git/ssh`) implements `git.repo@1` and `git.key@1` over go-git's SSH transport. It shares `git.https`' in-memory fetch, commit and watch code: `https.NewWith(settings, https.Transport{TypeID, Auth, CanWrite}, options)`, where `Auth` gives the sign-in per request and its error fails the call. Settings: `url` (`ssh://user@host[:port]/path` or `user@host:path`), `privateKey` (a secret, the OpenSSH key as `ssh-keygen` writes it, encrypted or not), `knownHosts` (lines as `ssh-keyscan` prints them, or bare `type key` lines trusted for the URL's host; hashed names and markers are refused, and nothing is trusted on first use), `pollSeconds`, `allowDefaultBranch`.
- **`git.key@1`** (`git.KeyContract`, registered by `git.Contribute`): `unlock {passphrase, minutes?}` (15 by default, at most 60), `lock {}`, `keyStatus {}`, each giving `{unlocked, expiresAt?, encrypted}`. A key without a passphrase is always unlocked.
- **The passphrase is never stored.** `unlock` is a **Secret operation** (`connectors.Operation.Secret`): the dispatcher refuses it unless the context is marked by `connectors.WithSecretCall`, which only `connections.SecretCall` sets. So *Call connector* (refused when configured too), tools, scripts and jobs, whose args reach traces, can never send it, and `connectors.OpenAPI` leaves it out. `CheckContract` refuses a Secret operation with a key or callbacks. The browser sends it through the live call **`connection.secretCall {connection, contract, operation, args}`** (needs `use` on the connection; ends with one `result` event `{result}` or `{error}`), with `{secret: true}` so DevTools records `•••`. A refused secret call never echoes its args.
- **Unlocked keys live in a `gitssh.Keyring`**, in the process's memory only (`gitssh.Keys`, or `Options.Keys` in tests), keyed by tenant, connection and the stored key's hash, so a new key is locked at once. They outlive the adapter's sessions, which close after five idle minutes. Expired keys are dropped on every read.
- **Locked calls** fail with `auth`, detail `locked` (`connectors.Error.Detail`, `connectors.Locked`, `DetailLocked`). `connections.Connections.Failed` skips them, so a locked key never marks its connection failed; an unknown host key or a refused key is plain `auth` and does. A locked connection's watch finds nothing, and once it is unlocked it reports the pushes made meanwhile from its cursor.
- **Tests**: `git/ssh/sshtest` is an in-process SSH server (`golang.org/x/crypto/ssh`) running `git-upload-pack` and `git-receive-pack` on bare repositories, with `sshtest.Key(t, passphrase)`. `ssh_test.go` runs the suite (`contracttest.Run`), locking, expiry, host keys and settings. `connections`' `TestKeyNeverStored` unlocks through `connection.secretCall` against a served adapter, then scans every stream and KV bucket, the secret store, the log records and a query for the passphrase, and checks it crossed the bus only in the one unlock call.
- **Wiring**: every git type, the nodes and the tools are wired from `features/wiring/git.go` (since foundation#28's per-feature wiring); `wiring.Env.Mirrors` (`Env.VolumeMirrors()`) hands the nodes the mirrored Volumes' writer.
- **Not built yet**: the Forge *Unlock* form; routing calls across processes to the instance holding the unlock (today each process is unlocked on its own; see the plan's question 2).

## Built in forge 393e: signing in with GitHub, and several repositories

### Signing in

`git.github` works from either credential, chosen by its `signIn` setting: `token` (or nothing, as before: a pasted fine-grained token) or `github`, *Sign in with GitHub* ([Connectors.md](Connectors.md) › *Built in forge 393e*). A signed-in connection is a GitHub App's user token: it reaches the accounts that installed the App and, in each, the repositories that account chose, never more than the person themselves may. A sign-in works on github.com only; GitHub Enterprise Server keeps to a token.

A sign-in GitHub refuses (401) is `auth`, which marks the connection until its owner signs in again. What GitHub forbids in one repository (403) is `invalid` on a connection for several, since `auth` would stop the work in all the others.

### One connection, several repositories

`owner` and `repo` are now optional, both or neither. With them the connection is for that repository alone, as before. Without them it is for every one it reaches, and each call of `git.repo@1` and `git.review@1` names its own in the optional argument `repository` (`owner/name`, checked by `git.SplitRepository`).

- A connection for one repository refuses another's name; naming its own is allowed. `git.https` and `git.ssh` are always for one and refuse a name (`git.OnlyOne`).
- A connection for several refuses a call that names none, but for `check`, which then gives the signed-in `account` instead of a branch.
- A repository GitHub does not show is `notFound`, and the message says what to do: that its access may have been taken away, with the page where the account gives it back.
- It polls nothing: with no repository of its own there is nothing to watch. `pushed` and `pullRequestChanged` still come from a connection for one repository, which is what a repository mirror and a changelog channel need.

### `git.hosting@1`

`git.HostingContract()`: the accounts and repositories a connection reaches at a host, and making one. Implemented by `git.github` (a connection for several only) and by the Git test server.

| Operation | Args | Result |
|---|---|---|
| `listAccounts` | none | `{accounts: [{login, kind: person\|organization, canCreate, why?, chosen?, manageUrl?}], connectUrl?}`: the person's own first; `why` says what stops a repository being made there and who can change it |
| `listRepositories` | `{account?, search?, cursor?}` | `{repositories, next}`, at most 100 a page; a page of a search may be empty and still have a `next` |
| `getRepository` | `{repository}` | one repository: `{repository, account, name, private, defaultBranch, description, url, canWrite, createdAt, updatedAt, size}`, `size` what its history holds in bytes without Git LFS, left out when the host does not say (forge 393j-3) |
| `createRepository` | `{account, name, description?, key}` | the repository made, with a first commit so its default branch exists |

**Always private.** `createRepository` has no option for a public repository. What was made is read back, and one that anyone can read is an error (`git.PublicRepository`) naming its page: nothing is ever put in it.

**One repository for a key.** Nothing at GitHub remembers our key, so the adapter notes when work with a key first began (`Context.Began`) before it asks. When GitHub then says the name is taken, the repository is this call's own if it was made since (an answer that was lost, or a crash), and somebody else's if it is older, which is a `conflict` asking for another name. Two minutes are allowed for the difference between the clocks.

**Accounts that share only chosen repositories.** A repository just made is not among them, so the adapter adds it (`PUT /user/installations/{id}/repositories/{repo}`) and, where GitHub does not allow that, says where the person adds it.

### Tests

`contracttest.RunHosting` is the suite of a hosting type, and `Options.Repository` runs the older suites naming a repository in each call. `githubtest` now stands in for accounts, installations and several repositories (`Install`, `Add`, `Hide`, `LoseNext`: an answer lost after the work was done; `PublicNext`). Both credentials pass every suite. `TestRealHosting` runs the hosting suite at GitHub when `GIT_GITHUB_USER_TOKEN` and `GIT_GITHUB_ACCOUNTS` are set (and `GIT_GITHUB_APP_PAGE` for the page's address); it makes repositories, so give it an account kept for tests. It has not been run yet: GitHub's answers in the tests are written from its documentation.

## Built in forge 393f: history, reviews, checks and merging

### What the contracts gained

A type whose host has none of one answers `notSupported`: `git.https` and `git.ssh` do for `log`, `mergeBase`, `deleteBranch` and merge commits, and have no `git.review@1`. `git.github` and the Git test server have all of it.

| Contract | Operation or event | Notes |
|---|---|---|
| `git.repo@1` | `log {ref, path?, cursor?, limit?}` | The commits a ref holds, newest first, at most 50 a page: message, author's name, time, parents. An author's email address is never given |
| | `mergeBase {a, b}` | The newest commit both hold, which a three-way merge compares each side with; `notFound` when there is none |
| | `commit` with `parents` | A merge commit: two at most, the first the branch's head. The changes are what the merge comes to, over the first parent |
| | `deleteBranch {branch, expectHead}` | Refused when the branch moved; never the default branch; one already gone is no error |
| `git.review@1` | `getPullRequest` also gives | `mergeable` (`yes`, `conflict`, `blocked`, `unknown`), `checks` (`{state, runs}`) and `review` (`approved`, `changesRequested`, `none`) |
| | `updatePullRequest`, `closePullRequest`, `markReady` | Title, description and base; close without merging; a draft made ready |
| | `listReviews`, `comment`, `review` | Comments may be about a file, a line of it, or answer one; `review` with `expectHead` is refused when there are commits its reviewer has not seen |
| | `mergePullRequest {number, expectHead, method?, title?, message?, key?}` | `merge`, `squash` or `rebase`. `{state: merged, sha}`, or `queued` when the host merges in a queue of its own |
| | event `reviewed` | A review or a comment somebody gave |
| | event `checked` | A check that began or ended, with the pull requests it is about |

`mergeable: unknown` means that the host is still working it out: ask again in a moment, from a page's own timer or a scheduled job, never in a held call. `checks.state` is `unknown` when the connection may not read them, which is no reason to refuse the pull request.

Shared by the types: `git.ChecksOf` sums checks up, `git.ReviewState` sums reviews up (each person's last verdict counts), `git.Moved` is the refusal of a change to a branch that moved, with the titles of the commits new since. `git.MergeTrees(from, ours, theirs)` merges two snapshots file by file and names the paths both changed.

### Merging is a person's own press

`mergePullRequest` and `deleteBranch` are `Destructive` and `Person` ([Connectors.md](Connectors.md) › *Changed in forge 393f*): the dispatcher refuses them to agents, apps, services and guests, in a chat round, and in a job, whoever it runs as. No git tool merges or deletes a branch. The node *Merge pull request* (`git.mergePullRequest`) is for a handler a person's button runs: every failure, one worth trying again too, leaves by *Error*, so the page says what happened instead of a job trying again by itself.

`expectHead` is the commit the person was looking at. When the branch has moved the merge is a `conflict` that names what is new, and nothing is merged. Pressing twice, or two people pressing at once, merges once: the second is told that it is merged.

### `git.github`

- **`log`** pages `GET /commits`. Its cursor holds the commit the first page began at, so commits pushed meanwhile do not shift the pages.
- **`mergeBase`** is `GET /compare/{a}...{b}`.
- **`deleteBranch`** uses GraphQL's `updateRefs` with the old commit named, since REST deletes whatever the branch is at. **`markReady`** is GraphQL too; REST has neither.
- **Checks** are the check runs of the head commit together with its commit statuses, the newest of each name.
- **Merging** uses `PUT /pulls/{n}/merge-async`: GitHub merges in the background. The call looks for about three seconds; then it fails as `unavailable`, to be made again, which finds the same merge. A GitHub Enterprise Server without that endpoint is asked the older way. In a stack of pull requests GitHub merges the open ones below it as well.
- **A comment or review is written once for a key**: GitHub remembers no key, so a retry after a lost answer looks for the same text by the same author since the work with the key began (`Context.Began`).

The token or App needs *Contents* and *Pull requests* read and write, as before, and *Checks* and *Commit statuses* read-only to show checks, *Webhooks* read and write to be told of changes at once. Without the last three everything else works.

### Webhooks

A connection to one repository whose events somebody listens to makes a webhook there by itself, through the hooks of [Connectors.md](Connectors.md) (`Registrar`, `Receiver`): `push`, `pull_request`, reviews and comments, check runs and statuses. Each delivery is checked against the webhook's secret (`X-Hub-Signature-256`) before it is read. A webhook gives the same events with the same ids as polling, so what both tell of arrives once.

- **Polling goes on beside it**, at most 100 seconds apart: GitHub does not send again what it could not deliver. Where GitHub cannot reach the server, or the connection may not make webhooks, polling alone tells, as before.
- A webhook deleted at GitHub is made again when the connection is next registered; deleting the connection deletes it.
- **A connection for several repositories has none**, and polls nothing: what needs a repository's changes from such a connection has to look for itself for now.
- `reviewed` and `checked` come from webhooks and from the Git test server; polling does not look for them.

### The Git test server and the suite

`gittest.control@1` gained `conflict` (a pull request from outside whose branch and the default branch changed the same file), `check {number or ref, name?, state?}` and `review {number, verdict?, body?, path?, line?}`; its `log` gives each pull request's draft, mergeable, checks and review. Forge's page has a button for each, and `forge gittest` a word. Forge 393g added `reset {branch, to?}` (a forced push, or the branch deleted) and `setRepository {private?, gone?}` (its owner makes it public or deletes it).

`contracttest.Options{Merging, Check}`: a type with `Merging` runs the suite's second half (history over pages, a merge base after a merge, a merge commit, a conflict told and then settled, reviews, comments on lines, a stale head refused, a merge made once by two calls, a branch deleted only where it was); one without it must answer `notSupported`. `githubtest` learned the same, with slow merges, a merge queue, an older server, missing permissions and signed deliveries. `TestRealRepository` and `TestRealHosting` have not been run: GitHub's answers in the tests are written from its documentation and its OpenAPI description.

## Built in forge 393j-2: Git LFS
Large files go in and out through [Git LFS](https://git-lfs.com) (`git/lfs.go`), whose server is the repository's own `<clone URL>/info/lfs`.

- **Writing**: a `commit` change with `lfs: true` has its bytes sent to the LFS server first, and the commit holds their pointer. A server that refuses (no room, too large, no LFS) makes the call `invalid` with its words, and there is no commit. Naming the path in `.gitattributes` is the caller's: `git.ReadAttributes` reads the file, says what it gives to LFS, and adds or takes away a path (`KeepLFS`, `Forget`), leaving what people wrote.
- **Reading**: `readFile` gives the file and not its pointer, with `lfs {sha256, size}` beside it. `pointer: true` gives only that, without a download, which counts against the owner's monthly allowance. A file whose content was never sent is `notFound`, saying so.
- **Size**: a file is at most `git.MaxFileBytes` (95 MB) either way. Give a call that moves one a longer `connectors.Call.Timeout` (`git.MovingFiles`).
- **Types**: `git.github` and `git.https` (a clone reads pointers, so the client answers for them); `git.ssh` has no way to sign in to the LFS server and answers `notSupported`. The test server keeps its own, with `push {encoding, lfs, unsent}` and `setRepository {lfsFull, size}`.

Tests: `git/lfstest` is a stand-in LFS server; `contracttest.Options.LFS` runs the suite's large file; `TestLargeFileInAClone` (`git/https`) sends 60 MB out to a real `git clone` with git-lfs and back. It has not run against GitHub itself.
