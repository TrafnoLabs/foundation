# Docs

The docs library app: pages, each a document file in a Volume, in a tree per Volume. Forge's iteration 35 builds it in parts; the editor itself is the rich-text editor of [MarkdownEditor.md](MarkdownEditor.md) (35b), and the plans are forge's `documentation/plans/archive/035-Docs.md` and its parts.

## Built in forge 35a-2

**Where**: `backend/features/docs` (the Go side: nodes and the save hook), `backend/features/docs/app` (`docsapp`: the library app as JSON under `files/`, laid out as a sample app, with `Files` and `Document()`), `backend/features/wiring/docs.go`. Forge's starter seeds it into every tenant beside the calendar app (`starter.LoadApps`).

### Pages and files
- A page is a `docsPage` record and a **flat file**: its document is `pages/<pageId>.doc.json` in its Volume (35a-1's document file). The tree lives only in the records, so moving a page never renames a file and two people moving pages never race on the file system (35a-2 question 1). Plain files elsewhere in the Volume stay as they are.
- `docsPage` fields: `title`, `icon` (an emoji) and `iconFile`, `cover`, `volume` (the Volume's id), `file` (`volumeFile`), `parent` (a page id, as text: a rank's scope must have an order, which a relation has not), `ancestors` (the ids above it, the top first), `childCount` (subpages outside the trash, for the tree's expand arrow), `rank` (scoped by `parent`), `template`, `database` (35c-3), `trashedAt`, `trashedWith`, `lastSavedAt`, `hash`. It is stored with `projection: sql` and indexed by volume, parent and rank, by ancestor, by trash and by `trashedWith`.
- `docsFavourite` (`user`, `page`, `rank` scoped by user) is each person's own by its row rules.

### Commands, tools and queries (graphs)
- `docs.page.add` (command, `cmd-docs-page-add`): the record of a page whose file was just made, at the end of its parent's subpages (*Rank between* after the last), with its ancestors, counted on its parent, in one batch. It checks the file is the page's own.
- `createPage` (tool, `fn-docs-createPage`): *Create page file* (empty, or a copy of a template page's document, whose title it also takes), then *Send command* `docs.page.add`; when the record is refused the file is removed again (*Remove page file*). A command decides purely and cannot write files, so making a page is a function graph, one request for the caller.
- `docs.page.move` (`cmd-docs-page-move`): *Move record* (`records.move`, new in Foundation's record nodes: `record.move` inside a command graph) sets parent, ancestors and rank; every subpage's ancestors follow and both parents' counts change, in one batch. A new parent that is the page or one of its subpages (in its `ancestors`) is refused. **Two moves at once cannot make a cycle**: a move that changes parent writes the new parent's count with its expected sequence, and a move of any of that parent's ancestors rewrites the parent's ancestors, so the two batches share a target; the later conflicts, is decided again and refused (`TestConcurrentMoves`). A subtree past about 1 000 pages is refused as one batch too large (`project.MaxBatch`).
- `docs.page.trash` / `docs.page.restore`: the page and its subpages not yet trashed get `trashedAt` and `trashedWith` (the page trashed) in one batch, and leave their parent's count; restoring brings back those trashed with it, to where it was, or to the top of its Volume (*Move record*, ancestors cut) when its parent is in the trash or gone.
- `purgePage` (tool, `fn-docs-purgePage`): deletes a trashed page and those trashed with it for good, file then record. The `onPurge` trigger (`docs-onPurge`, daily, as the app) does the same for pages trashed longer than the app setting `trashDays` (30); a file already gone is no error, so a run cut short is finished by the next.
- `page.saved`: `docs.FollowSaves` (the feature's `Start`) watches the Volumes' file events and, for a written `pages/<id>.doc.json`, sends `record.update {lastSavedAt, hash}` (SHA-256 of the file) as the local tenant's service principal; a file of no page is refused quietly.
- Queries: `docs.tree {volume, parent?}` (one level in rank order, outside the trash; lazy, a subscription per open node), `docs.favourites` (the caller's, with each page's title and icon, leaving out trashed or deleted pages), `docs.trash {volume}` (the pages trashed themselves, newest first, each with how many went with it).

### Access
A Volume's grants are the floor: *May use Volume* (`docs.mayUseVolume`, pure, allowed in commands and queries) checks `volume.read`/`volume.write` on `tenant:<t>/volume:<id>`; every page command refuses without write and the queries give nothing without read. *Create page file* and *Remove page file* check the same as the run's principal through the volume service, and allow the docs app's own principal (the purge trigger). The app's roles (`admin`, the installer's; `user`) hold the record actions; per-page sharing is 35a-3's. Raw `record.*` commands on `docsPage` are still allowed to holders of those roles and do not keep `ancestors` or `childCount`: change pages through the commands above.

### Wiring
- `wiring.Feature.Start(ctx, env)` (new): background work started by `wiring.StartAll` once serve's services are made (foundation's and forge's `serve.go` call it after `connections.Serve`). `wiring.Env` gained `KB` (`kbtools.Deps`: the knowledge base root and services) and `FileEvents`.
- `volumeimpl.New` makes a volume service that is not the singleton, for tests with their own root.

### Tests
`go test ./features/docs/...`: `TestVolumeFloor` (a policy installed: a Volume viewer reads but does not change its pages, no grant neither, the docs app both), and over embedded NATS and SQLite with the app imported and installed (`docs/app/stack_test.go`): `TestCreatePages` (file and record in one request, order, counts, a template copied, a refused record's file removed), `TestMove` (subtree, counts, order, refusals into its own subtree), `TestConcurrentMoves`, `TestTrashAndRestore` (subtree, counts, the trash query, restore home and to the top, purge), `TestSaved`, `TestManyPages` (1 000 pages listed per parent within two seconds).

## Built in forge 35a-3

Sharing per page, backlinks, built-in templates and the agent tools. **Where**: `backend/features/docs` (`docs.go`: the page roles and `MayPage`; `Templates.go`; `Collab.go`: the page document kind), `docs/nodes`, `docs/tools` (`docstools`), `docs/app/files` (roles, graphs), `text/prosemirror/FromMarkdown.go`, `kb/services/collabservice` (`FileDocument`).

### Sharing
- Three app roles are granted on **one page** (`authz.RecordResource(records.Resource(p, "docsPage"), page)`) and reach its subpages: *Member* (`pageMember`: reads, adds subpages, changes and moves pages within what is shared), *Commenter* (`pageCommenter`: reads; comments come with 35b-3) and *Guest* (`pageGuest`: reads). Their row rules on `docsPage` are `principal.hasRole('<role>', concat([record._id ?? ""], record.ancestors ?? []))`, so a role on a page or any ancestor counts and the `ancestors` list the page commands keep is the whole inheritance (iteration question 1: no grants copied to subpages). Moving a page out of a shared subtree takes the access away at once; a role on the page itself stays with it. The ids are not *Member*/*Guest* because `authz.HasRole` matches a role by name in any app.
- `docs.MayPage(ctx, p, volume, page, access)` (`read`, `comment`, `write`) is the one decision: the Volume's grants (the floor, `MayUse`; `comment` is `read` there), else a page role on the page's id or its ancestors (`docs.RolesFor`); `docs.PageAccess` gives the most a principal may do, `docs.SharedAccess` what a role on the page itself gives. A page of another Volume never lends its roles.
- *May use Volume* takes an optional `page` (a page record) and `comment`: the page commands pass the page (`trash`, `restore`, `move`) or the parent (`add`), and `docs.page.move` also checks the new parent (*May add pages where it goes*; the Volume's top level needs `volume.write`). *Create page file* takes `parent`: a *Member* of it makes the subpage's file as the docs service (`ServicePrincipalFor(tenant, "docs")`), and the page command still decides.
- *Visible pages* (`docs.visiblePages`, pure) keeps the records a principal may read and adds each one's `access`; with `own`, only those shared on the page itself. `docs.tree` now lists a level through it (every page with `volume.read`, else the shared ones), and the new `docs.shared` lists the tops of what is shared with the caller.
- **Room access follows the page**: the collaboration document kind `docsPage` (`{page}`, `docs.ContributeCollab`) is a `collabservice.FileDocument`, new in collabservice: a document that is a Volume file opened another way. `OpenDoc` gives it the **file's room** (one room whether opened as a file or a page) and adds its `Access` to the room's; a room now holds several ways in and lets a joiner in when any lets them (`room.check`: writable if any says so). The page's `Access` reads the record as the docs service and decides with `PageAccess` on every join: *Member* writes, *Commenter* and *Guest* read.

### Backlinks
- Each save keeps the page's **`links`** (a list of page ids, indexed `by_link`) from its document: `pageLink` blocks and links to `workbench:docsPage/<id>` (`docs.Links`), set whole by `page.saved` (`docs.MarkSaved`), so a retry or a second process changes nothing. This replaces the plan's `docsLink` records: a list on the page needs no diff against earlier links and no follower of its own.
- `docs.backlinks {page}` lists the pages whose `links` contain it, outside the trash, through *Visible pages*.

### Templates
- The built-in templates *Standard operating procedure*, *Meeting notes*, *Project brief* and *Policy* are Markdown files embedded in `features/docs/templates`, read into documents when used (`docs.BuiltinTemplate`), not pages in a hidden Volume: Volumes are per tenant and folder, and a template that is code needs no seeding. `createPage` takes `template: "builtin:<name>"` (*Built-in templates*, `docs.templates`, lists them) beside a template page's id, and takes `markdown`.
- `docs.templates {volume}` lists the built-in ones, then the Volume's pages marked `template` the caller may read.
- `prosemirror.FromMarkdown` reads Markdown into a document (headings, paragraphs, nested bulleted, numbered and check lists, quotes, fenced code, rules; bold, italic, strike, code, links, hard breaks): what `Markdown` writes reads back the same. It is a small reader; 35d-1 brings the full import.

### Agent tools
- `docs.search {query, count?}` (`docstools`, a Go tool, so its passages are citations): the `library` source only, narrowed by the run's retrieval options (15a: `VolumeIDs`, and nothing when the run's sources leave out the library) and the workspace's scope (16c), never by the model; it keeps the passages from page documents and names each one's page and Volume.
- `docs.read {page}`: the page's title, access and derived Markdown with its blocks (`prosemirror.Derive`), for whom `PageAccess` lets read; a page hidden from the caller is "no page".
- Making a page is the app's `docs.createPage` (now with `markdown` and built-in templates), so there is no separate `docs.create`.

### Tests
`go test ./features/docs/...`: `TestGuestSharing` (a guest on A1 reads it and its subpages but not its siblings or parent, sees it under *Shared*; shared on A, A1 leaves with a move), `TestMemberSharing` (a member adds subpages and moves within the shared page, not to the top or elsewhere, and leaves no file behind when refused), `TestBacklinks`, `TestTemplates`, `TestPageRoom` (the page's room is its file's; guest read-only, member writes, a stranger refused, and the guest refused once the page moves out), `TestReadTool`, `docs/tools`' `TestSearchKeepsToTheRun`; `prosemirror`'s `TestFromMarkdownRoundTrip`; collabservice's `TestFileDocumentSharesTheFileRoom`. The stack now installs a policy, the local user being the tenant's Owner.

## Built in forge 35b-3

Comments and suggesting mode. **Where**: `backend/features/docs` (`Collab.go`: a Commenter suggests), `docs/app/files` (the `docsComment` entity type, its commands, queries and triggers, the page roles' comment actions), `text/prosemirror/Suggestions.go`, `kb/services/collabservice` (`Suggester`, suggest-only connections), and in `frontend/common/src/editors/richtext/` `suggestions.ts`, `suggestMarks.ts`, `SuggestionsPanel.tsx`, `anchors.ts`, `commentHighlights.ts`, `CommentsPanel.tsx`, with `doc.richText`'s `page` prop (`ui/renderers/doc/DocRichText.tsx`).

### Comments
- A comment is a `docsComment` record: `page`, `volume`, `scope` (the page's id and its ancestors'), `thread` (the thread's first comment; empty for a first comment), `author`, `body` (Markdown), `mentions` (user ids), `assignee` and `assignedBy`, `resolved`, `anchor` and `quote`. Change comments only through the commands:
  - `docs.comment.add {page, body, thread?, anchor?, quote?, mentions?, assignee?}` (target: the new comment's id, `newRecordId()` in the browser): who may comment on the page (*May use Volume* with `comment` and the page), not in the trash, a reply only to a first comment of the same page.
  - `docs.comment.update {body?, mentions?, resolved?, assignee?}`: body and mentions by the author alone (`author`, set from *Current user*, never `_createdBy`, whose big ids lose digits as numbers); resolve and assign a thread's first comment, by anyone who may comment.
  - `docs.comment.delete`: the author, or who may change the page; a first comment goes with its replies in one batch.
- **Access**: the page roles reach comments by `scope` (`principal.hasRole('<role>', record.scope ?? [])`): *Member* and *Commenter* hold `entity:docsComment.*`, *Guest* only `read`. `docs.comments {page}` returns `{access, comments}` through *Visible pages* on the page, so the Volume's floor holds too and a caller who may not read the page gets nothing. `docs.assigned` lists the caller's open assigned threads on pages they may read, with the page's title.
- **Moves**: the trigger `onPageMoved` (on a page update whose `ancestors` changed) rescopes that page's comments as the app, so roles on the new ancestors reach them and the old ones no longer do. This replaces changing `page.move`, which would have to touch the comments of every page of the moved subtree in its batch.
- **Notifications**: the trigger `onComment` calls *Notify* (26e-1) for the comment's mentions (key `docs:<comment>:mention`, never its author) and a newly assigned person (key `docs:<comment>:assigned`, not when they assigned themselves); keys are per recipient, so an edit adding a mention notifies only the new person. The link is `workbench:docsPage/<page>?comment=<id>`.
- **Anchors** are two Yjs relative positions, base64 and joined by `.` (`anchors.ts`), made from the room's `Y.XmlFragment` directly (an element per node, a `Y.XmlText` per run of text, as y-prosemirror keeps it), so they need no editor binding: the start sticks to the text after it and the end to the text before it, so typing at either edge stays outside. Text deleted under an anchor detaches the comment, shown with its quote.

### Suggesting mode
- Edits are kept as `insertion` and `deletion` marks `{author, name, time, id}` (`suggestMarks.ts`, in `baseExtensions`, so in the schema). The `Suggesting` plugin's `filterTransaction` drops a person's transaction and dispatches `suggestEdit`'s rewrite in its place (`suggestions.ts`): inserted text marked, removed text marked and kept, one's own suggested text removed for real, typing on extending one suggestion; formatting, splitting or joining blocks and multi-step changes are not suggestions and are dropped. Transactions from the room (`ySyncPluginKey`) and its own (`suggestedMeta`) pass.
- Accept and reject (`resolveSuggestions`) per change, per author or all, as one ordinary edit; the suggestions panel lists them by author. A Commenter rejects only their own.
- **The room keeps a Commenter to suggestions** (iteration question 1): `pageDoc` is a `collabservice.Suggester`, so a Commenter's connection is suggest-only (`OpenFileResponse.SuggestOnly`, the editor stays in suggesting mode): its updates are relayed, and a save holding **only** suggest-only connections' edits since the last save must pass `prosemirror.SuggestionsOnly` against the file (the same with every suggestion rejected, and nothing beside the doc changed); a save that does not is refused, the room is reset (`forgetRoom`) and the suggesters are dropped with 403 `suggestions_only`, everyone else with 404 so their editors open the file again. The server stays CRDT-blind, so a save that also holds a writer's edits is not checked; writers take the writer role first (writable, then suggest-only, then read-only).
- The derived Markdown and plain text read the document with every suggestion rejected (`prosemirror.RejectSuggestions` in `Derive` and `PlainText`), so search, `docs.read` and the model never see unaccepted text.
- `doc.richText` takes `page` (and `people`, whom mentions and assignment offer) to edit a docs page's document with the comments sidebar and suggesting mode.

### Not built
- Enter (splitting a paragraph) and formatting in suggesting mode; a directory of people for mentions when the page gives none; finding anchors again by quote after a version restore (35b-4).

### Tests
`go test ./features/docs/...`: `TestComments` (a Commenter on A comments on A1, a guest of B sees none of A1's comments until A1 moves under B, the author alone edits, assignment and mentions notify once, a moved page's comments are rescoped, *Assigned to me* lists open threads on readable pages, a thread is deleted with its replies). `prosemirror`'s `TestDerivedTextRejectsSuggestions` and `TestSuggestionsOnly`; collabservice's `TestSuggestOnlySaves`. `yarn test`: `suggestions.test.ts` (typing, deleting, Backspace and Delete, overlapping suggestions by two authors accepted and rejected per author and per change) and `anchors.test.ts` (anchors across concurrent inserts before, inside and at the edges of the range, and detached when deleted).

## Built in forge 35b-5

AI in the editor and `docs.suggest`. **Where**: `backend/features/docs/tools` (`docs.suggest`, the ✍️ Writer mode and its graph `writer.json`), `text/prosemirror/Suggest.go` (and tables in `FromMarkdown`), `kb/services/collabservice` (`SuggestDoc`), and in `frontend/common/src/editors/richtext/` `suggestApply.ts`, `aiActions.ts`, `AiMenu.tsx`, with `editors/chat/requests.ts`.

- **`docs.suggest {page, edits}`** (effect `write`, but it never asks: nothing changes until a person accepts) puts edits into a page as the call's suggestions. Each edit is `{find, replace}` (text of one block as `docs.read` shows it without Markdown syntax, found exactly once among the text as it reads with suggestions rejected, never across an inline atom; `replace` empty suggests removing it) or `{after, markdown}` (blocks written in Markdown, tables included, added after the top-level block holding `after`, at the end when it is empty). All or none.
- **Whose**: the marks carry the run's actor: a user's id and name, an agent's `agent:<id>` and name, an app's `app:<id>`. Their id is the chat round's (`round-<id>`) or the run's (`run-<id>`) with the edit's number, `<id>.<n>`, so each edit is accepted alone and a round's are found by prefix.
- **Blocks suggested whole**: blocks added by an edit carry the insertion mark with `block: true` on every text; rejecting removes such blocks whole (`prosemirror.RejectSuggestions`, `rejectedText`, `resolveSuggestions`), so the derived text, search and `SuggestionsOnly` never see them. Blocks without text are left out of an addition.
- **Where they are applied**: `collabservice.SuggestDoc` (Go only) opens the document kind (it must be a `FileDocument` of type `document`), lets in a writer or someone who may suggest (`Suggester`), then, while the file's room is open, sends its writer an `edit` control with `suggestions` and `by`, which `suggestApply.ts` applies straight to the room's `Y.XmlFragment` (no editor needed; a suggest-only writer may apply them too) and answers `edited`; else it applies them to the file with `prosemirror.Suggest`, keeping what the file holds beside its doc, and saves it as a room would (`FileEvents`). `Suggest.go` and `suggestApply.ts` are twins: keep their rules in step.
- **The ✍️ Writer** (`docsWriter`, a `chat.mode` and an editable built-in graph from the made-mode template): chosen on `richtext` tabs and the docs app's (`app:docs:*`), offered everywhere; its tools are `docs.read`, `docs.suggest` and `docs.search`, and its instructions say to read first and suggest small changes, never rewrite. The specific writer modes (35f) start from it.
- **In the editor**: the toolbar's ✨ menu (`AiMenu`) offers *Ask AI…*, *Summarize*, *Rewrite* and *Make a table*; each sends the chat a message quoting the selection and naming the page (`aiActions.ts`), in the Writer mode, through `askChat` (`editors/chat/requests.ts`: opens the chat tab, which sends it as if typed there, choosing the mode). The document editor gives its subject `details.page` when its file is a page's (`pages/<id>`); `doc.richText` with `page` offers the menu too. The suggestions panel shows a change's runs (a table's cells) in one row.

### Not built
- *Undo changes* on a round that suggested: reject the round's suggestions in the panel for now (their ids share the round's prefix). The selection's own floating menu (the actions are in the toolbar).

### Tests
`go test ./features/docs/...`: `TestWriterSuggests` (a scripted round in Writer mode suggests a rewrite of one paragraph and leaves the derived Markdown unchanged; an agent holding *Commenter* suggests a table after the heading, as `agent:77` with its name). `prosemirror`'s `TestSuggestReplace`, `TestSuggestFindRules`, `TestSuggestBlocks`; collabservice's `TestSuggestDoc` (into the file while closed, keeping page setup; all or none; a stranger refused; to the writer while open). `yarn test`: `suggestApply.test.ts` (the server's cases on a Y fragment, and a suggested block rejected whole) and `aiActions.test.ts`.

## Changed in forge 35a-4

For forge's Docs app ([forge `DocsApp.md`](../../forge/documentation/DocsApp.md)), which draws each Volume as a page tree:

- **`docs.tree` takes `open`**, a list of page ids: given it, the query answers the Volume's top level with the subpages of every open page, each naming its `parent`, so one query per Volume keeps a whole tree with its open pages live, rather than a query per open page. The tree's open pages are the prefab's state, bound to the query's `open`, so opening a page subscribes again. Without `open` the query answers one level as before. `TestTreeOpen` (`app/stack_test.go`) covers it, with trashing an open page.
- **`docs.search` gives each page a `snippet`** (`retrieval.Snippet`, 240 characters) beside its title and lines, for a list of hits that shows what matched.
- The tree is drawn by the new `mui.tree` primitive ([ServerUI.md](ServerUI.md) › *Changed in forge 35a-4*).

## Built in forge 35b-4

Version history and smart chips. **Where**: `backend/features/docs` (`Versions.go`, `Saved.go`, the version nodes in `nodes/`), `docs/app/files` (the `docsVersion` entity type, `docs.version.add|name`, `docs.versions` and `docs.pages`, the `onSaved` trigger, the `versionMinutes` setting), `kb/services/collabservice` (`RestoreDoc`, who edited a save), `text/prosemirror/Chips.go`, and in `frontend/common/src/editors/richtext/` `restore.ts`, `chips.ts`, `chipNode.tsx` and `ChipMenu.tsx`.

### Versions
- **Who edited**: a room counts the writable people whose updates reach it after its seed and names them on the save's `volumeservice.FileEvent` (`By`, kept again when the save fails); `FollowSaves` passes them on, and `MarkSaved` adds them to the page's `editors` before it stores the save.
- **A copy for something else** (forge 60k-1): `docs.copyPage` keeps a page as it is now as a file of the caller's, suggestions left out, with its title, words and hash. A public help article is one.
- **Kept**: the trigger `onSaved` (a page update whose `hash` changed) keeps a version when the page's newest is older than the app setting `versionMinutes` (10): *Snapshot page* (`docs.snapshotPage`) copies the document file into the tenant's file bucket (`FILES_<tenant>`, keyed `page-<id>-<hash>.doc.json`; question 1), then `docs.version.add {page, snapshot, hash, name?}` records it as a `docsVersion` (`page`, `volume`, `scope` like comments', `name`, `authors`: the page's `editors`, which are then cleared, `hash`, `snapshot`). A refused add removes its snapshot.
- **Thinned**: after each add, *Thin versions* (`docs.thinVersions`, `docs.Thin`) drops unnamed versions as they age: all of the last day, the newest of each hour for a week, of each day for ninety days, of each week after that; named versions and the newest always stay. Each drop removes its snapshot (*Remove snapshot*) and its record.
- **Read**: `docs.versions {page}` answers `{access, versions}`, the versions only for who may change the page. `docs.version.name {name}` names one (empty clears it).
- **Compared**: *Version diff* (`docs.versionDiff`, `Deps.Diff`) is Foundation's *Text diff* by lines over the version's derived Markdown and the page's now, both with suggestions rejected.
- **Restored**: *Restore version* (`docs.restoreVersion`, `Deps.Restore`) calls `collabservice.RestoreDoc` (Go only) as the person, who must be able to change the page: while the page's room is open it sends its writer an `edit` control with `restore`, which `restore.ts` applies to the room's fragment as a diff (y-prosemirror's `prosemirrorToYXmlFragment`), with the page setup, headers and footers, so others see it at once and edits made meanwhile elsewhere in the text stay; with no room it saves the version's file as the page's. A restore is one edit, so the editor's undo takes it back. Forge's Docs app keeps the page as it is first, as a version named *Before restoring*.

### Smart chips
- A **chip** is an inline atom `{kind: user|date|record, entity, id, label, date}` in the document schema (`chipNode.tsx`). Typing `@` offers people (the `people` given), records (`doc.richText`'s new `chips` prop, such as the Volume's pages from `docs.pages`) and dates (today, tomorrow, weekdays, a typed date) through `ChipMenu`; `chips.ts` holds the matching and labels.
- A record chip shows its record's live title (and `status` when it has one) through its own `records.get` subscription while drawn; the stored `label` is what the derived Markdown and a reader who may not see the record get.
- The derived Markdown writes a record chip as `[label](workbench:<entity>/<id>)` (`prosemirror.ChipMarkdown`), a person as `@name`, a date as its ISO date, so the model can follow it; a chip to a `docsPage` is a backlink (`docs.Links`). A click opens the record through the subject openers.

### Not built
- File chips (`kind: file`); a directory of people for `@` when the page gives none (the `people` prop, as for comments); a version's own authors from the room when a save names nobody (file writes outside a room).

### Tests
`go test ./features/docs/...`: `TestThin`, `TestDiffDocuments`, `TestChipLinks`; `app`'s `TestVersions` (a save names its editor; a version is kept with them as authors and the page's editors cleared; no second version within `versionMinutes`; naming; the diff; a restore with no room; a stranger refused) and `TestPagesQuery`. collabservice's `TestRestoreDoc` (into the file while closed, a reader refused, not a document refused, to the writer while open, a save naming who edited); `prosemirror`'s `TestChips`. `yarn test`: `restore.test.ts` (a restore keeps a concurrent edit elsewhere, and the page setup) and `chips.test.ts`.

## Built in forge 35d-1

Word documents in and out, Markdown and EPUB out, PDF through print ([forge plan 035d-1](../../forge/documentation/plans/archive/035d-1-DocxPdfMarkdown.md)).

### The Word codec (`features/text/docx`)
- **`docx.Read(raw)`** reads WordprocessingML over `archive/zip` and `encoding/xml` (no dependency, question 2) into a document file `{format: 1, doc}`, the title from `docProps/core.xml`, the comments `[{id, author, date, text, quote, thread}]` and warnings (what was dropped, each once). It maps styles (by name, outline level and `basedOn`) to headings, quotes and code blocks; numbering (paragraph or style `numPr`, `numbering.xml`'s formats) to nested bullet and ordered lists, ☐/☑ prefixes to task lists; run properties to marks (bold, italic, underline, strike, sub/superscript, colour, highlight, monospace as code); hyperlinks (`http`, `https`, `mailto` only); `w:ins`/`w:del` to `insertion`/`deletion` marks whose author is `docx:<name>`; footnotes to `footnote` nodes; drawings to image blocks with data URLs (at most 4 MB each, 16 MB in all); tables with `gridSpan`/`vMerge` to colspan/rowspan and header rows to `tableHeader` cells; the section's page size and margins, headers and footers to the doc's `page`, `header`/`footer`/`firstHeader`/`firstFooter` attrs. Limits: 32 MB in, 128 MB unzipped, 2 000 000 elements, depth 512 (`ErrTooLarge`, `ErrNotDocx`).
- **`docx.Write(file, Options{Title, Author, Comments, Image, Now})`** writes the same mapping back from the trusted JSON, suggestions as tracked changes, comments anchored where their quote is found.
- **The child**: a DOCX comes from strangers, so a server reads it only through `docx.ChildReader(exe)`: the same binary started with `FOUNDATION_DOCX_CHILD=1` (checked first in `cli/main.go`, Foundation's and Forge's), stdin the bytes, stdout the JSON answer (capped), an empty environment, 20 s, a 512 MB heap and two children at a time. `docx.InProcess` is the tests' reader.
- **The corpus** `testdata/docx/` (made by `make.py` with pandoc, python-docx and LibreOffice; one file with tracked changes and comments) is read, written and read again, compared as canonical JSON.

### The parse service
`parseservice.ParseDocx {file | content}` (Go only, question 3) reads an upload the principal made (as `ParseCSV` does) with the child (`parseimpl.WithDocx`, default `ChildReader(os.Executable())`): 400 `docx_unreadable`, 413 `file_too_large`.

### EPUB and XHTML (`features/text/epub`, `prosemirror.HTML`)
`prosemirror.HTML(doc)` is a document as well-formed XHTML with suggestions rejected (footnotes as `noteref` links to an aside, safe links only, tables with spans). `epub.Write(Book{Title, Author, Language, ID, Cover, Chapters, Modified})` writes an EPUB 3 book: a chapter per page, data-URL pictures as files of the book (remote ones left out with a warning), heading ids and a navigation document of the chapters and their first two heading levels. `epub.Check(raw)` holds the EPUBCheck rules the books must pass (mimetype first and stored, container, package 3.0 metadata with `dcterms:modified`, every file in the manifest, one nav with a toc, a spine of XHTML, well-formed XHTML, links and images within the book).

### Import and export in the docs app
- ***Read Word document*** (`docs.readWord`, effects graphs) reads an upload through `parseservice`; ***Create page file*** takes a `document` (a document file or bare doc); `fn-docs-importFile` (the tool **`importFile`**) reads the file, makes the page with `createPage` and adds each Word comment with `docs.comment.add` (the body naming its Word author, the quote what it was on), giving the page's id and the warnings.
- ***Export page*** (`docs.exportPage`, effects graphs and handlers; `docs.Deps.Export`) writes a page as the caller reads it: `docx` (with the page's open comment threads, replies after their thread), `markdown` (the derived Markdown) or `epub` (the page, and with `subpages` every readable subpage out of the trash, depth first by rank), at most 24 MB, as a data URL for *Download*.
- **PDF** is the browser's print (question 1): `doc.richText` offers *Print or save as PDF* in every mode (MarkdownEditor.md › *Changed in forge 35d-1*). A server-side PDF waits for a workflow that needs one without a person.

### Not built
- Comments imported are anchored by their quote alone (no comment mark in the document), so they show as the page's comments rather than highlights; Word's comment replies arrive as separate comments. Pictures by URL are left out of exports (the server fetches nothing). Styles beyond headings, quote and code, columns, text boxes, fields and equations are dropped with a warning (lossless is iteration 210).

### Tests
`go test ./features/text/docx/ ./features/text/epub/ ./features/text/services/parseservice/... ./features/docs/...`: the corpus round trip, reading details, writing details, refusals (a zip bomb, too many elements), the child reader; an EPUB that passes `Check` and broken ones that do not; `TestParseDocx` in process and over NATS; `app`'s `TestWordImportAndExport` (an import with suggestions and comments, Word export reading back with the comments, Markdown, an EPUB with a subpage, no export without access).

## Built in forge 35d-2

Google Docs import ([forge plan 035d-2](../../forge/documentation/plans/archive/035d-2-GoogleDocsImport.md)).

- **`docs.drive@1`** (`features/docs/drive`): `list {query?, cursor?, limit?}` gives the account's documents `{id, name, modified}`, the most recently changed first, a page at a time; `exportDocx {fileId}` exports one as a Word file into the tenant's file store as a file the caller uploaded (at most 10 MB, Drive's limit), with its title and when it changed; `check` names the account.
- **`docs.google`**: the type on the Drive API v3 (`files.list` limited to Google documents not in the trash, `files.get`, `files.export` as DOCX, `about.get`), signed in with Google's provider for the scope `drive.readonly` (`oauthproviders.GoogleDriveReadonly`). Errors map to the contract's: 401 `auth`, 404 `notFound`, rate limits `rateLimited` (retryable), a file that is not a Google document or exports too large `invalid`, 5xx `unavailable`. Wired in `wiring/docs.go`, its exports kept in the records' file store.
- **The import** (docs app graphs): the tools `listGoogleDocs` (`fn-docs-listGoogleDocs`) and `importGoogleDocs` (`fn-docs-importGoogleDocs`, which runs the server action `docs-importGoogle`). It queues one job per document (`docs-importGoogleDoc`) whose id names the connection, the document and when it last changed, so a version is imported once however often it is asked for. Each job exports the document, makes the page with `importFile` (so the Word file is read in the limited child as any upload is) and notifies the person who asked with what the page could not keep, or why it failed. A retryable export failure runs the job again.
- **`drivetest`**: an in-memory Drive API written from Drive's API reference (paging, the query, export, errors) and the test type `docs.drivetest`, whose access token is a plain setting, for app tests without a Google sign-in.

**Changed in forge 81a-4** (for the writing app's import, [Manuscript.md](Manuscript.md#built-in-forge-81a-4-a-folder-of-an-online-drive)): `docs.drive@1` also has `listFolder {folder}`, the folder's link or id, which gives its files and those of every folder in it, each with its `folder` as a path and its `kind` (`document`, `file`, `other`), at most 1000 with `more` set; and `download {fileId}`, which copies one into the tenant's file store as the caller's upload, a Google document as Word (10 MB, Drive's limit), any other file as it is (64 MB). A shortcut is followed once, after the real places, so a loop ends; a link's resource key is sent along; shared drives are read as *My Drive* is. `drivetest` has folders, shortcuts, resource keys and downloads.

### Not built
- Signing in with a real Google account and recording a cassette (deferred until Dec 15). Until then the type is tested against `drivetest`.
- Importing a document again when it changes in Drive (each import is a new page), and Sheets or Slides.

### Tests
`go test ./features/docs/drive` (paging, the query, an export as the caller's upload, the errors, the metadata check) and `go test ./features/docs/app -run TestGoogleDocsImport`: two pages listed one at a time; a document asked for twice with its first export rate limited becomes one page from one export, and its importer is notified.

## Built in forge 35c-3

Databases in pages, their rows pages ([forge plan 035c-3](../../forge/documentation/plans/archive/035c-3-Databases.md)).

- ***Database*** (`docsDatabase {page, volume, scope, name, entity, titleField}`, index `by_page`) and ***View*** (`docsView {database, scope, name, type (table, board, list, gallery, calendar), filter, sort, group, visible, rank}`, index `by_database`, ranked within its database) are the docs app's own types; `scope` is the page's ancestors with the page, so the page roles' row rules reach them as they reach pages.
- A database's rows are records of its own **user-defined type** (35c-1, `entity.createUserDefined` with the database record as `Parent`, owned by the docs app) with a `name` (its title field) and a `page` property; each row's page is a `docsPage` with `database` set, under the database's page, not counted in its `childCount` and left out of `docs.tree` (`database: nil`).
- Commands: `docs.database.add {page, name, entity, titleField}`, `docs.database.rename {name}`, `docs.view.add {database, name?, type, group?, filter?, sort?, visible?}` (ranked last), `docs.view.update` (only the fields given; `filter: null` clears), `docs.view.remove` (the last view is kept); `docs.page.add` takes `database` (a row page must be under the database's page). The live query `docs.databases {page}` gives `{access, databases: [{_id, name, entity, titleField, views}]}` for whoever may read the page.
- `server.action` graphs over 35c-1's definition nodes, each checking the caller may write the page: `docs-createDatabase {page, name}` (the type with *Name* and *Page*, the record, a Table view showing Name), `docs-addRow {database, title, values}` (`createPage` with the database, then `record.create` on its type; gives `id` and `page`), `docs-addProperty {database, property}`, `docs-updateProperty {database, field, changes}`, `docs-removeProperty {database, field}` (Name and Page cannot be removed). `fn-docs-createPage` takes `database`.
- Roles: Administrator and User hold `docsDatabase.*`, `docsView.*` and `docsDatabase.define`; *Page member* reads, creates, updates and defines them under its page, *Page commenter* and *Page guest* read them.

### Not built
- A row is a record at the tenant's records path (a user-defined type is not an installed version's), so the tenant's members reach rows by their tenant role and page guests do not see rows yet. A database whose `docs.database.add` is refused leaves its new type behind. Changing a property's type is not offered (only its name and a Select's options).

### Tests
`go test ./features/docs/app -run 'TestDatabases|TestDocument'`: a database made on a page with its Table view, a Select property, a row with its page, views added, changed and the last one kept, a person without write refused, and the server actions counted as used by the app's document.

## Built in forge 35f-1

The writer modes' common pieces ([forge plan 035f-1](../../forge/documentation/plans/archive/035f-1-WriterModesCommon.md)).

- **Writing projects** (`docsProject {page, volume, scope, name, kind (technical, fantasy, scifi, poetry, general), mode, draft, audience, voice, tense, pointOfView, spelling (us, uk), avoid, prefer, styleNote, examples, glossary [{term, avoid}], reference}`, index `by_page`): a page and its subpages. `docs.project.set` makes one on a page or changes only the fields given (refused unless the sender may change the page, in the trash, or with a `reference` outside the project), `docs.project.remove` stops it, and the live query `docs.project {page}` gives `{access, project, own}`, the nearest project up the page's ancestors. Page roles reach projects as they reach pages (`scope`).
- `docs.Deps.WritingContext(args, page)` gives the nearest project and its reference pages (the `reference` subpage and its subpages, depth first, each checked with `MayPage`, at most `MaxReferenceBytes`); `Project.Profile()` is the style profile as prompt text, saying not to draft new prose when `draft` is false.
- The **`docsProject` context provider** (`docs/tools/writing.go`) gathers, for the workbench subject's page (focused, else previous), the profile first and then the reference pages; `conversation.CallHost` now carries `Workbench`, so *Run mode* rounds gather it too.
- **Tools**: `docs.comment {page, quote, body}` (a write that does not ask, like `docs.suggest`: a comment anchored to a quote, authored by the round's principal, sent as `docs.comment.add`) and `docs.check {page}` (read: readability, repetition and the project's glossary, at most 60 findings with quotes).
- **Checks** (`features/text/Style.go`, pure): `ReadabilityOf` (sentences, words per sentence, Flesch reading ease, a passive estimate, long-sentence and passive findings), `Repetitions` (repeated words and openings within a window) and `GlossaryCheck` (a term's forms the glossary says to avoid), with the nodes *Readability* (`text.readability`), *Repetition* (`text.repetition`) and *Glossary check* (`text.glossary`).
- **`writerModeTemplate`**, an editable built-in mode graph: a copy of the ✍️ Writer gathering `workbench`, `docsProject` and `rag`, with `docs.read`, `docs.suggest`, `docs.comment`, `docs.check` and `docs.search`, and instructions to follow the project's profile and reference, draft only when the project allows, and critique as comments. The general Writer (`docsWriter`) now gathers and offers the same.
- **`chat.mode.copy {mode, label, icon?, purpose?}`** (`conversation/made`): copies any mode the person sees, its graph whole and its focus, into a made mode of theirs, as `chat.mode.create` does with `from`.
- **Hugo page bundles** (`features/text/hugo`): `hugo.Write(doc, Meta)` gives the folder `YYYYMMDD-slug` with `index.md` (YAML front matter: title, author, date with its offset, description, tags, `draft: true`) and the document's pictures beside it (data URLs as files, other sites' as links, the server's left out with a warning), `Bundle.Zip()` and `Bundle.Changes(root)` (Commit files' changes). *Export page* takes `hugo` (a zip), with `description` and `root` inputs and `changes` and `folder` outputs; the docs app's `publishHugo` tool (`fn-docs-publishHugo`, effect `external`) commits the bundle under `root` to its own branch (`docs/<folder>` unless given) through a git connection and opens a draft pull request: the post stays a draft until the person takes it out by hand.
- **Writing actions** (common's `aiActions.ts`): *Continue*, *Rewrite in my voice*, *Critique* (as comments), *Tighten* and *Expand*, beside 35b-5's.

### Not built
- The style profile is fields on `docsProject`, not a separate `docsProfile`, and the writer does not propose changes to it yet.
- A page in a project does not choose the project's mode on its own; the writing actions use the Writer, which reads the project.
- The writer modes run at the round's level, not Deep by default; retrieval is not narrowed to the project, and the reference pages are context, not citable segments.
- No *Copy mode* menu entry or `/mode copy` yet: the `chat.mode.copy` tool only.

### Tests
`go test ./features/docs/app -run 'TestWritingProject|TestPublishHugo|TestWordImportAndExport'`, `go test ./features/text/... ./features/conversation/made`: a project set, refused and read, its writing context, a template round reading the profile and the reference and commenting through `docs.check`; a page committed to the Git test server as a draft bundle with a draft pull request; the checks over fixed texts; a copied mode.

## Built in forge 35f-2

The 📘 Technical writer ([forge plan 035f-2](../../forge/documentation/plans/archive/035f-2-TechnicalWriter.md)).

- **Genre writer modes** (`docs/tools/genres.go`): `GenreModes` lists the writer modes made from `writerModeTemplate`, each an editable built-in graph with the template's instructions followed by its own (`docs/tools/modes/<kind>.md`), the template's tools plus its own, and a `chat.mode` offered wherever the Writer is (`OfferOnly`, chosen by its purpose); `ModeForKind(kind)` is the mode a project kind uses. The first is `docsTechWriter` (📘, kind `technical`, adding `kb.search`).
- **Page kinds**: `docsPage.docKind` (`tutorial`, `howto`, `reference`, `explanation`, `sop`, `releaseNotes`, `adr`), set by `record.update` or by `createPage` from a built-in template's `Kind`; the built-in templates add *Tutorial*, *How-to guide*, *Reference*, *Explanation*, *Release notes*, *Decision record* and *House style*, and *Templates* gives each one's `kind`. `docs.read` gives a page's `docKind`.
- **Checks** (`features/text/Technical.go`, pure): `TechnicalStyle` (headings in sentence case, the reader as you, the present tense, one idea per numbered step; fenced code skipped) and `KindCheck` (the sections a kind expects, a how-to's and an SOP's numbered steps, no long background before a how-to's steps), with the nodes *Technical style* (`text.technicalStyle`) and *Page kind check* (`text.kindCheck`). `docs.check` runs them in a technical project or when asked (`technical`), and for a page with a kind (`kind`).
- **House style**: `docsProject.styleGuide` names a page holding the house style; a technical project without one follows the built-in `docs.HouseStyle()`. `docs.Deps.StyleGuide` gives it, and the `docsProject` context provider adds it after the profile.
- **Docs as code**: *Export page* takes `folder` (the page as `<slug>/index.md`, or `<slug>.md` with no subpages or pictures, each readable subpage the same in its parent's folder, depth first in rank order; `hugo.Markdown` writes each page with its pictures beside it), and the docs app's `publishFolder` tool (`fn-docs-publishFolder`) commits them under `root` to `docs/<slug>` and opens a draft pull request.
- **Mermaid**: a code block whose language is `mermaid` shows its diagram below it in the rich-text editor (`editors/richtext/mermaid.ts`, a decoration drawn by mermaid 11, MIT, loaded on first use, `securityLevel: strict`); nothing about the diagram is saved.
- **Actions**: *Turn into steps*, *Write the reference from this code*, *Check against the glossary* and *Summarize for release notes* in the editor's AI menu ask the Technical writer (`modeOf`).

### Not built
- The mode cites its sources in comments by instruction only: nothing refuses a claim without a citation. Repository sources are the git mirror's Volumes (24e), searched with `kb.search` as any Volume.
- Generated images for technical pages are 35f-7's *Generate image*, not offered by the mode's tools yet.

### Tests
`go test ./features/docs/app -run 'TestTechnicalWriter|TestPublishFolder|TestTemplates'`, `go test ./features/text -run 'TestTechnical|TestKind'`, and common's `yarn test` (`aiActions.test.ts`): a how-to in a technical project checked for its missing steps, tense and person in a 📘 round reading the house style, a page made from the how-to template having its kind, and a manual with nested subpages committed as folders to the Git test server.

## Built in forge 35f-3

The 🐉 Fantasy writer ([forge plan 035f-3](../../forge/documentation/plans/archive/035f-3-FantasyWriter.md)).

- **Continuity checks as blueprints** (`docs/tools/continuity.go`): a graph kind `docs.check` (from On call with `chapter`, the page's Markdown, `bible`, the story bible entries it touches, and `project`; returning `findings` `[{quote, entry, message, severity}]`). The editable built-in `docsCheckTemplate` asks the model once with a JSON schema; the built-ins *Physical traits* (`docsCheckTraits`), *Who knows what* (`docsCheckKnowledge`), *Timeline* (`docsCheckTimeline`), *Magic rules* (`docsCheckMagic`), *Dead and absent characters* (`docsCheckAbsent`) and *Names and spellings* (`docsCheckNames`) are copies with their own instructions (`docstools.ContinuityChecks`). Copy one to make a check of your own and name it in `docsProject.checks` (every built-in when empty; `docs.project.set` takes `checks`).
- ***Check continuity*** (`docs.checkContinuity {page, checks?, comment?}`, a model node in function, agent, action, trigger and handler graphs): reads the page as the run's principal, finds the bible with a `chronicle` retrieval over the chapter's text (`docstools.Bible`: the caller's entries, the tenant's shared ones and the project's), runs each check with *Call graph* in turn, marks whether each quote is in the page, and with `comment` adds a `docs.comment.add` comment on each found quote (**Continuity (*check*)**: message, and the bible entry). The docs app's tool `checkContinuity` (`fn-docs-checkContinuity`) runs it with comments on.
- **Bible proposals**: the `chronicle.proposeEntry` tool (`chronicleservice.CreateArgs.Proposed`, Go only) makes a proposed entry, in a project's bible with `scope: project:<page>`, which waits unindexed in the person's Proposed list until accepted; it never asks first.
- ***Similar names*** (`text.similarNames`, over `text.SimilarNames`): names a letter apart (two from seven letters), or one beginning the other, ignoring case and accents.
- **The mode**: `docsFantasyWriter` (🐉, kind `fantasy`, `modes/fantasy.md`), adding `chronicle.search`, `chronicle.getEntry`, `chronicle.proposeEntry` and `docs.checkContinuity` to the template's tools. The editor's AI menu adds *Check continuity*, *What does this character know here?*, *Name a place or person* and *Summarize the chapter for the bible*, which ask it, and the chat's `/continuity` sends *Check continuity* in it (`ChatCommandContext.send`, a message in a mode).

### Not built
- The checks run one after another, not in parallel, and only when asked: nothing runs them when a chapter is marked *draft done*.
- The name generator is the mode's instructions over the bible, not a per-culture phonology; a sample novel project, the manuscript view and the Shunn manuscript DOCX template are not built.

### Tests
`go test ./features/docs/app -run TestContinuity`, `go test ./features/text -run TestSimilarNames`, `go test ./features/chronicle/services/chronicleservice/impl -run TestCreateProposed`, and common's `yarn test`: a chapter giving a character grey eyes against a bible's green, and working a blood binding without blood, gets two comments while a quote not in the page gets none; a project's checks narrow it to one model call; a 🐉 round's prompt has the mode's instructions.

## Built in forge 35f-4

The 🚀 Sci-fi writer ([forge plan 035f-4](../../forge/documentation/plans/archive/035f-4-SciFiWriter.md)).

- **Science, without a model** (`features/text/Science.go`): `LightYears` (ly, pc, au, km, mi, ls, lm, lh), a small catalogue of nearby and well-known stars (`Stars`, `StarNamed`, `Between`, which gives a range between two stars other than the Sun, since it keeps no directions), `Cruise` (constant speed) and `Burn` (constant g with a midpoint flip, relativistic) as a `Trip` in outside, ship and light days, `LightDelay`, `Duration`, and `Plausible`: a chapter's claims (`Claim`: a journey or a message, its distance or stars, its days, the drive's top speed and what the bible says of faster-than-light) checked at a hardness (`soft` only the book's own rules, `medium` also light's speed where the book is silent, `hard` everything unless the bible allows faster). The nodes are *Travel time* (`text.travelTime`), *Light delay* (`text.lightDelay`) and *Plausibility* (`text.plausibility`); the tools `science.travelTime` and `science.lightDelay` (`docs/tools/science.go`, effect none) give the model the numbers.
- **Checks by kind**: a built-in check names the project kinds it runs in (`ContinuityCheck.Kinds`), and `CheckIDs` gives a project without its own `checks` the built-ins for its kind: a sci-fi project runs *Physical traits*, *Who knows what*, *Timeline*, *Dead and absent characters*, *Names and spellings*, *Technology* (`docsCheckTech`, a template copy) and *Physics and distances* (`docsCheckPhysics`, a graph of its own: the model extracts the claims with a JSON schema, *Plausibility* works out the times at the project's hardness, so no arithmetic is the model's); every other kind runs fantasy's, *Magic rules* among them. A check may be a graph of its own (`ContinuityCheck.Own`).
- **Hardness**: `docsProject.hardness` (`soft`, `medium`, `hard`; soft when empty), set by `docs.project.set` and given to every check in `project`.
- **The mode**: `docsSciFiWriter` (🚀, kind `scifi`, `modes/scifi.md`), with the fantasy writer's tools and the two science tools. The editor's AI menu adds *Is this plausible?*, *Check the timeline* and *Explain this technology as a character would*.

### Not built
- Web lookups of real astronomy for the hard setting (built-in constants and the catalogue only); the catalogue has no positions, so distances between two stars other than the Sun are ranges.
- Bible panels for technology and the star map; a sample science fiction project.

### Tests
`go test ./features/docs/app -run TestSciFiWriter`, `go test ./features/text -run TestScience`, and common's `yarn test`: a sci-fi chapter runs seven checks, the physics check comments that a week to Proxima is 4.2 years at light's speed in a setting without faster-than-light travel, a hard project also flags Mars answering at once, and a 🚀 round's prompt has the mode's instructions.

## Built in forge 35f-5

The 🪶 Poetry writer ([forge plan 035f-5](../../forge/documentation/plans/archive/035f-5-PoetryWriter.md)).

- **Prosody, without a model** (`features/text/prosody`): syllables and stresses from the bundled CMU Pronouncing Dictionary (`cmudict.dict.gz`, BSD licence in `CMUDICT-LICENSE`), with rules for words it lacks (`WordOf`, `Syllables`); `ScanLine` picks among a word's pronunciations the ones that fit a meter best and gives the line's best fitting meter (iambic, trochaic, anapestic, dactylic, with its feet and a confidence, allowing headless lines, feminine endings, catalexis and anacrusis); `Scan` gives each stanza's rhyme scheme (identical, perfect and eye rhymes; `RhymeKind` also names slant rhymes); `Rhymes` and `WithStress` find words (acronyms and spellings left out, spellings like the word's first); `Check` checks a poem against one of 12 fixed forms (`Forms`: Shakespearean and Petrarchan sonnets, villanelle, sestina, ghazal, haiku, tanka, limerick, ballad stanza, terza rima, blank verse, free verse) by lines, stanzas, syllables, meter, scheme and refrains, giving each departure with its line. English only.
- **Nodes and tools**: *Scan poem* (`text.scan`), *Rhymes* (`text.rhymes`) and *Check poem form* (`text.formCheck`); the tools `prosody.scan`, `prosody.rhymes` and `prosody.checkForm` (`docs/tools/poetry.go`, effect none), so the model never counts.
- **Pages**: `docsPage.poemForm` (one of the forms' ids), read by `docs.read`; the rich-text editor's `poem` block (`blockNodes.ts`, the slash menu's *Poem*) keeps line breaks and stanzas, and the derived Markdown, HTML and Word export keep it as lines.
- **The mode**: `docsPoetryWriter` (🪶, kind `poetry`, `modes/poetry.md`) with the three prosody tools; the editor's AI menu adds *Scan the meter*, *Check against the form*, *Offer alternative lines* and *Find rhymes*.

### Not built
- Languages other than English; word frequencies (rhymes are sorted by spelling and length); forms beyond the twelve.

### Tests
`go test ./features/text/prosody`, `go test ./features/text/prosemirror -run TestPoem`, `go test ./features/docs/app -run TestPoetryWriter` and common's `yarn test`: Sonnet 18 scans as iambic pentameter rhyming abab … gg, a limerick rhymes aabba, a haiku short of syllables on line 2 is a departure there, and a 🪶 round's prompt has the mode's instructions.


## Built in forge 35e

The golden test's needs (forge's `docs-wiki` golden test, `plans/archive/035e-GoldenTest.md`): chat and agents can make a whole database, and a page they read is a passage they can cite.

- **`createDatabase`** (a docs app tool, `fn-docs-createDatabase`, write): a database in a page in one call: `docs-createDatabase` (the Name property and the first Table view), each property of `properties` through `docs-addProperty` (as `entity.addField` takes a field, so an `id` makes a board's `group` predictable: an `enum` with options, a `relation` to `user` for a person, a `date`), then each view of `views` (`{type, group?}`, through `docs.view.add`). It gives `{database, entity, problems}`, a property or view it could not add named in `problems` while the rest is made; a caller who may not change the page gets an `error` and nothing is made.
- **`docs.read` cites the page**: its result carries the page as one segment (`docstools.PageSegment`: the derived Markdown at its document file's lines, `entity` `docsPage`, `recordId`, and `link` `workbench:docsPage/<id>`, so the citation opens the page's tab), numbered `[n]` with the round's other passages.
- **Call graph keeps a callee's error** (Cognition.md › *Changed in forge 35e*): with *Catch failures* on, a callee that returns its own `error` output keeps it; until now every caught call read `error` as `""` on success, so a caller's check of the callee's error (the docs app's import and database graphs, forge's handlers) never saw it.
- **A page's people are the tenant's members** (found by forge's 35e walk): `doc.richText` with a `page` and no `people` prop offers the tenant's members (`useUserNames`, when the person may list them) to assign a comment to and as `@` person chips; until now the Docs app's page offered only *Me*.

### Tests
`go test ./features/docs/app -run 'TestCreateDatabaseTool|TestReadTool'` and `go test ./features/cognition/engine -run TestCallGraphCatchKeepsTheCalleesError`: Projects with Status (Planned, Active, Done), Owner and Due date, a Table and a Board grouped by status, takes a row with all three; an unknown field type and a chart view are named in `problems`; a stranger makes nothing; the page `docs.read` gives is a passage linking to its tab; a caught callee's error reaches its caller.

## Changed in forge 62a-2: go-to-market templates

Five built-in templates join `docs.Templates` (files in `features/docs/templates/`): *Positioning* (`builtin:positioning`), *Messaging* (`builtin:messaging`), *Battlecard* (`builtin:battlecard`), *Ideal customer profile* (`builtin:icp`) and *Social media strategy* (`builtin:social-media-strategy`). A go-to-market plan's pages (Foundation `GTM.md`) start from them, so agents cite the same sections in every tenant.

## Built in forge 62m-1a: bound blocks

A page may hold **bound blocks**, live views of records: a `boundTable` (rows of an entity type) or a `boundFigure` (one aggregate, alone or by group). A block's `binding` attribute (`docs.Binding`) names the entity type with a `where`, `filter`, `sort`, `columns` (field ids; the title field by default), `limit` (20 by default, at most 200) and an enum `status` for a table, or a `groupBy` and `aggregates` (count by default) for a figure; never free SQL. Its `written` attribute (`prosemirror.BoundWritten`) holds the values last written: the columns and rows as text, `more` when more records match, or the figure's `value` or `groups`, and `at`.

- **Checking and running.** `docs.CheckBinding(args, deps, type, binding)` checks a binding as the caller (the type published, `record.read` on it, its fields present, the status an enum, the aggregates known) and fills its defaults; `docs.Written` runs it once as the caller through `data.Find` (relations expanded to their titles) or `data.Summarize`, writing each cell with `docs.CellText` (option names, Yes/No, money with its currency, related titles).
- **Text.** A bound block holds its caption as inline content, so it takes suggestion marks like any block: rejecting a suggested one removes it whole. The derived Markdown shows the caption in bold and then the written table (`*No rows*`, `*More rows match.*`) or the figure (`**caption**: value`, or a table of groups), so search, citations and exports read the values the block last wrote; HTML export writes a `<figure>` with a `<figcaption>`.
- **`docs.bind`** (`docstools.Bind`) suggests one into a page after a block, as the call's suggestion (`prosemirror.SuggestedNode`), with its first written values; it asks nothing, as `docs.suggest` does. No chat mode offers it until the editor draws bound blocks (forge 62m-1b).
- Tests: `features/docs` (`TestWrittenValues`, `TestCheckBinding`, over `docs/docstest.Campaigns`), `docs/tools` (`TestBindSuggestsABoundBlock`) and `text/prosemirror` (`TestBoundBlocks`, `TestBoundBlockSuggested`).

## Built in forge 62m-1b: bound blocks in the editor

The rich-text editor draws `boundTable` and `boundFigure` (`frontend/common/src/editors/richtext/boundNodes.tsx`, pure logic in `bound.ts`, the twin of `docs.Written` and `docs.CellText`, tested by `bound.test.ts`):

- **Live as the reader.** A block runs its binding through the live `records.find` or `records.aggregate` query as whoever has the document open. A reader who may not read the entity type sees the written values with a *Restricted* chip.
- **Written back.** An editor who may edit the document (not one who may only suggest) writes the live values into the block's `written` attribute when they differ, 1.2 s after they settle, outside the undo history and past suggesting mode, so the saved file and its derived Markdown follow the records. Readers never write.
- **Status chips.** A table's `status` column is an enum select; a change sends `record.update` with the row's `_seq`, and a toast offers *Undo*, which sends the previous value back.
- **Authoring.** Block mode's slash menu has *Live table* and *Live figure*; an unconnected block shows its source picker (records of a published type, an optional enum filter, columns, status chips, sort and rows, or an aggregate of a field by a group). ⚙ beside the caption changes it. A block without a caption takes the type's name.
- **Word export** writes a bound block as its caption in bold and a table of its written values (`prosemirror.BoundBlocks`).
- The ✍️ Writer mode's `toolList` now has `docs.bind` and `entity.describe`.
- **Fixed on the way:** React node views (smart chips too) rendered empty once the editor became editable, because `EditorContent` moved in the tree (the chip menu wrapped it only when unlocked) and TipTap kept drawing its old store of node views. The editor now sits in one place (`BlockChrome` with `enabled`, `ChipMenu` with `disabled`), and `StableEditorContent` renders it again whenever the editor's store is not the one drawn.

## Built in forge 62m-2a: page keepers

A **page keeper** is an agent that keeps a page current: it owns some of the page's sections by heading and rewrites them; people edit the rest, and its sections too.

- **The record.** `docsKeeper` (one a page: its id is the page's) holds the page, its `scope` (the page and its ancestors, which page roles reach it by), `name`, the `principal` field that makes the record the agent, the `sections` it owns by heading, its `sources` (read from 62m-2b), `mode` (`suggest`, the default, or `edit`), `schedule` (`off`, `daily`, `weekdays`) at `hour` in `zone`, `instructions`, `level`, `enabled`, `setBy`, and what it last wrote: `written` (the hash of each section's text, by heading), `lastRunAt` and `report`.
- **Commands.** `docs.keep` (target the page) sets or changes one; only a person who may change the page sends it, and the `onKeeper` trigger makes its agent *Page member* of the page, once. `docs.keeper.remove` deletes it (who may change the page, or who set it); deleting the record retires the agent, and **a retired agent holds no role** (`authz.HasRole` now checks the agent is live, as `Check` already did), so its grants need no revoking. `docs.keeper.wrote` records `written` and `report` and is refused from anyone but the keeper itself.
- **Sections.** `prosemirror.Sections(doc)` are a document's sections: a top-level heading to the next of its level or higher, their text read with every suggestion rejected (`SectionText`), hashed by `HashText`, found by `FindSection`. A `SuggestEdit` with `Section` and `Blocks` suggests replacing that section's body: its text marked deleted, the blocks added at its end (Go and the browser's `suggestApply.ts`, twins).
- **Direct edits.** `collabservice.SuggestDocArgs.Direct` applies a call's own suggestions at once (`prosemirror.AcceptSuggestions` with `SuggestionsBy`) when nobody has the document open and the caller may change it; with a room open it stays a suggestion. The response's `Direct` says which.
- **Tools.** `docs.keeper.describe {page}` gives the keeper and the page's sections, each marked owned and, when owned, changed (its text differs from the hash the keeper wrote, or a section it never wrote holds text). `docs.keeper.write {page, section, markdown}` is for the keeper's own run (the agent whose id is the page's): it replaces an owned section's body, directly in `edit` mode when nobody changed the section since it last wrote it, else as its suggestion, and records the new hash with `docs.keeper.wrote` either way, so an accepted suggestion makes the section the keeper's again.
- Tests: `text/prosemirror` (`TestSections`, `TestSuggestSection`, `TestAcceptSuggestions`), `collabservice/impl` (`TestSuggestDocDirect`), `docs/app` (`TestPageKeeper`), common `suggestApply.test.ts`.
- ★ A keeper in `suggest` mode that runs again before its last suggestion is accepted adds a second one beside it; 62m-2b's run should first read `docs.keeper.describe` and skip a section whose pending suggestion it already made.

## Built in forge 62m-2b: page keepers' runs

- **The run.** `docs-keeperRun` (a `server.action` job, as the app) reads the keeper and its page (a keeper turned off or removed, or a page in the trash, does nothing) and, when a comment woke it, the comment with its thread, then calls `docs-keeperAgent` **as the keeper**, its reach the page alone.
- **The agent graph.** `docs-keeperAgent` (kind `agent`, the docs app's, editable like Nexus's `nexus-agentReply`; the plan's `docsKeeperTemplate`) prompts the Agent node at the keeper's level with its instructions, sections, sources, mode, last report and the comment as untrusted data, offering `docs.keeper.describe`, `docs.keeper.write`, `docs.read`, `docs.search`, `records.query`, `records.aggregate` and `entity.describe`. Woken by a comment, it posts its answer in the comment's thread as `docs.comment.add` with the id `keeper-<comment>` (a retried job answers once); either way it records its last words as its report with `docs.keeper.wrote`.
- **When it runs.** `docs.keeper.run` (who may change the page, or who set the keeper) stamps the keeper's `runAsked`, which `onKeeperAsked` turns into one job (`keeper-<page>-ask-<stamp>`); `onKeeperHour` runs every hour and enqueues the keepers due daily or on weekdays at their hour in their zone (`keeper-<page>-<local date>T<hour>`, so an hour runs once); `onKeeperMentioned` runs the keeper when a person's comment on its page has its id (or `agent:<id>`) in its mentions or `@<its name>` in its text (`keeper-comment-<comment>`); the keeper's own answers wake nothing. `docs.keep` refuses a zone that does not exist and defaults it to UTC.
- **Pending suggestions.** `docs.keeper.describe` marks an owned section `pending` while it holds the keeper's own earlier suggestion (`prosemirror.HasSuggestionsBy`), and `docs.keeper.write` refuses to write it again until a person accepts or rejects that one.
- Tests: `docs/app` `TestKeeperRuns` (on demand, a comment, the hour, with a scripted model).

## Built in forge 62m-2c: keeper chips and bound fences

- **Keeper chips.** `doc.richText` takes a `keeper` prop (`{name, sections, mode}`); the rich-text editor (`editors/richtext/keeperChips.ts`, `keepers.ts`) puts a *🤖 <name>* chip after each top-level heading whose text is one of the keeper's sections, its tooltip saying whether the keeper suggests or rewrites. It is a decoration, never part of the document. Forge's Docs page binds it while the page has a keeper that is on.
- **Bound fences.** `docs.MarkdownDocument` (templates, and `docs.createPageFile`'s Markdown) turns a top-level fenced block whose language is `boundTable` or `boundFigure` and whose text is `{"binding": …, "title": …}` into that bound block (`docs.BoundFences`), so a graph can make a page with live tables from Markdown. The binding is checked when the block is first run, as the reader, like any other.
- Tests: `docs` `TestBoundFences`; common `keepers.test.ts`.

## Changed in forge 66e-1: pages made with their bound values

- *Create page file* takes `written`: each top-level bound table and figure in the new document is run once as the run's principal (`docs.WriteBound`, over `docs.Written`) and keeps its values in the file, so a page a graph makes (the clients app's monthly report) holds its numbers before anyone opens it; the node gives the blocks whose binding failed as `problems`.

## Changed in forge 66e-2: pages made with suggestions

- *Create page file* takes `suggest` (`[{section, markdown}]` filling the body of the section under that top-level heading, or `[{after, markdown}]` adding blocks after a block) and `suggestedBy`: the new page starts with that text as the run's suggestions (`prosemirror.Suggest`, ids `made-<page>.<n>`), under the name given (else the person's), which its people accept or reject like any other; an item that cannot be placed is named in `problems`.

## Changed in forge 66e-3: reading a page's document

- *Read page document* (`docs.readPage`, function, agent, action, trigger and handler graphs) reads a page's document as it is now as the run's principal, who must be able to read the page (`docs.MayPage`; a page role reads the file as the docs service): its ProseMirror `doc`, its `markdown` with suggestions rejected, and `suggestions`, whether it holds any nobody accepted or rejected. A graph that freezes or sends a page (Clients' `clients.sendReport`) reads it here, never the file.

## Changed in forge 81a-1: splitting, joining and counting pages

- **Four nodes**, each one step, so a graph decides their order: *Split document* (`docs.splitDocument`, both halves, the comment threads whose quote is in the second, and a `seam`), *Join documents* (`docs.joinDocuments`), *Replace document* (`docs.replaceDocument`, only while the page's file is the one expected) and *Move comments* (`docs.moveComments`). They run as the caller, who must be able to change the page. They live in `docs/Split.go` and `docs/nodes/split.go`.
- **`docsPage.words` and `savedBy`**: each save writes how many words the document holds, suggestions left out, and whose edits it held, with `lastSavedAt` and `hash` in one change. *Create page file* gives the words a new page starts with. Words are counted by `text.CountWords`; a page from before this has no count until its next save.
- **`collabservice.RestoreDoc` takes `Expect`**, the SHA-256 of the file the document was made from: 409 `doc_changed` when the file is another by now or its room holds unsaved changes. With `Expect` and no document it only checks.
- **A comment whose anchor is gone is found by its quote** when the quote is in the page exactly once (`anchors.ts` `findQuote`), so a comment stays on its text after a split, a merge or a restored version.
- *Move record* (`records.move`) takes any JSON object as its `set`, as *Update record* does; one made with `fromPairs` was left out in silence.

## Changed in forge 81d-1

A `volumeservice.FileEvent` of a save carries what the file held before (`Was`), and a `docsPage` says in `fromAI` (`{at, took: [{id, words}], back: [id]}`) which suggestions of an AI its last save accepted, and which it took back out. An app that wants to count them listens to the page's change; [Manuscript.md](Manuscript.md) › *What an AI wrote* does.

## Changed in forge 81e-3: a page with hundreds under it

A page with more than about 40 pages under it could not be moved, put in the trash or brought back: `docs.page.move`, `trash` and `restore` wrote each page in a loop, and a command graph runs at most 200 nodes. They now write with *Write records* (`records.writeMany`), up to 990 pages under one in one commit; beyond that they say to take the pages in it first. Deleting for good (`fn-docs-purgePage` and the daily purge) removes up to 500 files in one *Remove page file* (`files`) and then their records with the new command `docs.page.purge {pages}`, which refuses a page that is not in the trash; the page itself goes last, so a run that stopped can be run again. `TestALongTree` does it all with 640 pages.

`purgePage` deletes in parts of 500, the page itself in the last one. When a part is refused (by a time limit on a busy server, say) it stops there and gives `error`, never `deleted`: the page is still in the trash, and deleting it again finishes (`TestPurgeStopped`).

## Changed in forge 84a-1

Chat and agents that search Volumes cite a page as a page (`docs.ContributeSearch`, [ContextRetrieval.md › Changed in forge 84a-1](ContextRetrieval.md#changed-in-forge-84a-1-files-that-are-a-features-own)):

- A passage has the page's title, its `docsPage` record and the link `workbench:docsPage/<id>?quote=…`, which opens the page with the passage selected. Before, it had the document file's path and opened that file.
- A page in the trash is not found, however well it matches. It stays in the index, so one restored is found again at once.
- Somebody given a page by a page role, but not its Volume, finds that page and the pages under it, and nothing else of the Volume. Which pages those are is asked at each search that leaves a Volume out, from the person's own grants (`authz.HeldRecords`, the records of a type on which a person holds an app role), so it costs the same however many pages the Volume holds.
- `docs.PageOfPath`, `docs.PageLink` and `docs.PageTitle` are what everything that cites a page uses.

## Changed in forge 099-125: *Comments for you* in My day

`docs.myDay` is the application's section of *My day* ([Apps.md](Apps.md#changed-in-forge-099-125-which-applications-are-in-my-day)): comments assigned to the person and not resolved, on pages they may read.
