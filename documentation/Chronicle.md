# Chronicle memory system

## Context
**AI Assistant › Chat** ([ChatCompletion.md](ChatCompletion.md)) needs memory that outlives one context window. Feeding the model the whole chat history drifts and does not scale. Searching every past message by similarity alone is unpredictable, and the user cannot steer it.

Chronicle, the **Categorized Context Graph Memory (CCGM)** described in [Architecting the Chronicle Memory System](../../code-and-castles/www/content/code/20260908-chronicle-memory/index.md), replaces both with two things:
- structured memory entries, connected in a graph;
- a deterministic, multi-stage pipeline that decides which entries a turn needs. The user can see and override that choice.

This document records the design and what was built: entries, the Chronicles side view and entry editor, the `chronicle` retrieval source, stage 1 and the memory update (slice 6), run as the built-in *Personal* Cognition graph (slice 7), and sharing with the tenant and the global tenant (slice 11). Custom types, the graph view and the rest are in [plans/Chronicle.md](plans/Chronicle.md).

## The design (from the article)

### 1. Active conversation window
- Each turn sees a **window** of the last N rounds (user message + assistant reply). It defaults to **15** and the user can configure it. The window is used to read immediate intent without dragging in the whole history.
- Editing a past prompt and deleting a whole round are planned ([plans/Chronicle.md](plans/Chronicle.md)).
- Every round carries **feedback**. This was refined by the follow-up article, "Deterministic Context Control"; see [ContextRetrieval.md](ContextRetrieval.md).
  - **Neutral**: recorded normally, with no verdict.
  - 👍 **Correct** (a finished reply's verdict until its person gives another, since forge 15o; it has no button): the reply was grounded. The segments it used gain weight in future retrieval.
  - 👎 **Incorrect**: a retrieval or generation failure. The segments it used lose weight and are flagged for review. The round stays in the window, so the user can correct it in the next turn.
  - 🚫 **Ignore**: the pipeline **drops both its user message and its reply** from the sliding window and from the memory-update queue.

### 2. Two-stage pipeline (deterministic, not an autonomous agent)
Each stage is a fixed step with its own system prompt. No open-ended agent loop decides what happens next.

1. **Stage 1: context matching**
   - *Inputs:* the active window, the currently active entities, the entries adjacent to them in the graph, and the entries the user has checked.
   - *Goal:* decide whether the user is continuing the current topic or shifting focus, and select the **top k** relevant entries (configurable, default **5**).
2. **Stage 2: response generation**
   - *Inputs:* the user's prompt plus the top-k entries from stage 1.
   - *Goal:* answer from that knowledge.

### 3. Memory structure: the Categorized Context Graph (CCG)
Entries form a graph the user browses as a **tree** (hierarchy); a **network** (graph) view is planned.
- **Active checkboxes:** the user can check entries to make them active for the conversation.
- **Parent-child rule:** checking a child also includes its parents, which keeps the foundational context. Unchecked siblings and cross-linked nodes stay dormant unless stage 1 picks them.

**Anatomy of an entry**
- Common fields:
  - **Short summary**: 1–2 sentences, which is what stage 1 reads.
  - **Full summary**: the detailed core facts.
  - **Full context**: the raw, detailed payload.
  - **Linked conversation rounds**: the exact rounds that created or updated the entry.
- **Typed entries**. Predefined types:
  - General-purpose markdown
  - Karpathy-style wikis
  - **Entities:** people, places and things
  - **Timelines:** concrete (dated events) or ordinal-abstract (sequence only), across history, fiction and future planning

## Built in slice 6
**The feature** (`backend/features/chronicle`)
- **Tables** (all `db.Tenanted`; entries and links also `db.Owned`, private to their owner until RBAC):
  - `Entry`: `Type`, `Title`, `ShortSummary`, `FullSummary`, `FullContext`, `Fields` (JSON), `ParentID`, `Status` (`active` or `proposed`), `Review` and `IndexedHash`.
  - `EntryLink`: `related` links only, with no direction.
  - `EntryRound`: `created` or `updated`, with `Previous` (the summaries an update replaced, so it can be undone).
- **Differences from the first plan** (its data model and services are in [plans/Chronicle.md](plans/Chronicle.md#the-first-mapping-onto-foundation))
  - **Parents are a column, not a link.** `Entry.ParentID` makes the tree; `EntryLink` holds only `related` edges. One parent per entry keeps the tree view simple.
  - **Built-in types are code, not an `EntryType` table** (`chronicle.Types`): Entities (with a *kind*), Notes, Wikis, Timelines (dated or ordinal) and Events (a *date* or an *order*). Each has a `Fields` schema in the settings schema language. The table arrives with custom types and their summarizer graphs (Cognition).
  - **No `ActiveEntry` table.** The *checked* entries are the conversation's `chronicle` context settings (`checked`, a list of IDs), stored with the conversation like every control's settings. The *active* entries are those pinned in the window's last round (`RoundSegment`, source `chronicle`). So 🚫 on a round also drops what it made active.
  - **No `chronicleservice.Send`.** The pipeline runs inside `conversationservice.Send` (ChatCompletion.md's slice 4 decision): stage 1 is the `chronicle` context provider, and the memory update is the `chronicle` round follower.
  - **Titles.** Entries have a `Title`; there is no slug.
- **`chronicleservice`** (`/api/v1/chronicle`): `POST list|get|create|update|delete|link|reindex`, `GET types`. Actions are `chronicle.read` and `chronicle.write`.
  - `update` replaces what the user edits. `accept` makes a proposed entry active, and `reviewed` clears the flag.
  - `delete` moves the children up to the parent and removes the links and round records.
  - The parent must be the principal's own entry and never a descendant; unknown fields of a changed type are dropped.
- **The entries table** (`chronicle/store/entrystore`): LanceDB's `entries` table beside the index's `chunks`, with vector and BM25 search filtered to the owner.
  - Active entries are written after each change, in the background. Proposed entries are never indexed.
  - An entry that cannot be embedded (no API key) is stored with `embedded = false`: keyword search finds it, vector search skips it.
  - `Reindex` runs at start and whenever the AI settings change (with the Volumes since forge 099-073, `AIChatEmbed.md`), so those entries are embedded once a key is set.
- **The `chronicle` retrieval source** (`chronicle/source`), on the Chronicle side of the dial. A segment's ID and feedback key are the entry's ID, so 👍/👎 follow the entry through edits.

**The pipeline as step functions** (seam 3, `chronicle/steps`), each with typed inputs and outputs, shaped like the Cognition node it becomes:
1. **Window**: `conversationservice.Send` passes the rounds it sends as history to every provider (`GatherArgs.Window`). The `chat.historyRounds` default is now **15** (the plan's `WindowSize`), titled *Window*.
2. **`Candidates`**: the checked entries with their parents (the parent-inclusion rule), the entries retrieval's `chronicle` source ranks highest, the active entries, and one hop from the checked and active ones (parent, children, related links).
3. **`Match`** (stage 1): one `Complete` call at the `ai.chat.stages` `match` level (Fast), with a JSON schema for `{shift, entries: [{id, rank}]}`. It reads the window's last 6 rounds, the message and the candidates' short summaries.
   - The checked entries are always kept, first; stage 1 fills up to `topK` (5).
   - **When stage 1 fails** (no API key) or is switched off, the candidates are kept in their order (retrieved, active, linked), so the round still has memory.
4. **Reply** (stage 2): the chosen entries are **pinned** context items, put before every other item in the prompt, in the order chosen, each as its title, short summary and full summary (or the full context when there is no full summary).
5. **`Update`** (the memory update): after the reply and the title, one `Complete` call at the `memory` level (Fast) with a JSON schema.
   - It may rewrite the summaries of the entries the round injected, and nothing else.
   - It may **propose** up to 3 new entries. They wait in the Chronicles view as *Proposed* until the user accepts or dismisses them, and are never used before.
   - Every change is an `EntryRound`. The browser hears of it through a `followed` event.
- **🚫 Ignore** flags every entry the round made or changed for review (`Review`), through the follower's `Feedback` hook. Nothing is deleted.

**The settings**
- `chat.context.defaults.chronicle` (AI › Chat › Context): `enabled`, `topK` (5), `match` and `update`.
- `ai.chat.stages` (AI › Chat): `match` and `memory`, both Fast.
- RAG Search searches the `chronicle` source too (a new *Chronicles* switch), so the Chronicles ↔ Library dial now has an effect.

**Frontend**
- **`workbench.sideView`**: the left side bar is now vertical tabs, each a contribution. The hand-written `LeftMenuSidebar` is gone.
  - The **Editors** view lists every `workbench.command` with a section (the new point); each editor contributes its own launcher.
  - The **Chronicles** view (`src/chronicle/ChroniclesView.tsx`) shows a tree per type (by parent), a *Proposed* group with ✓ and ✕, a filter, *Only entries in use*, and + for a new entry.
    - Each entry has a checkbox for the **focused chat's** current conversation (`chatFocus.ts`, published by `ChatEditor`). Checking a child shows its parents checked and disabled.
    - Marks: a dot for *used in the last reply*, ✎ for *changed by the last memory update*, ⚑ for *flagged for review*.
- **The entry editor** (`src/editors/chronicle/`, kind `chronicle`): title, type, parent, the type's fields, the short summary, the full summary, the full context, related entries (link and unlink), and the conversation rounds that made or changed it.
  - An update's round has **Restore earlier summaries**, which puts the replaced summaries back in the form; saving keeps them.
  - *Accept*, *Mark reviewed*, *Delete* or *Dismiss*.
- **Chat**: a round lists its **Chronicle chips** (the pinned entries) above its Sources; a chip opens the entry. Under the reply, the memory update's summary is shown (*Memory: updated …; proposed …*). The Context inspector has a *Why* column (`checked`, `parent`, `stage 1 · retrieved`, …).
- **The Chronicles control** in ⚙: on/off, *Entries* (top-K), *Context matching* and *Update memory*.

**Verification of slice 6**
- **Backend tests** (`backend/scripts/build.sh --test ./...`, all passing):
  - `chronicleservice/impl`: editing, validation (types, fields, parents, cycles), indexing, reindexing after an embedding failure, links, deleting, owner isolation, accepting a proposal.
  - `chronicle/steps`: candidates (parents, active, linked, retrieved, never proposed), stage 1 (ranking, unknown IDs, the fallback, skipping) and the memory update (only used entries, deduplicated proposals, round records).
  - `chronicle/store/entrystore`: vector and keyword search, owner filtering, unembedded entries, replacing, deleting, another dimension's table.
  - `conversationservice/impl`: pinned items first and once, the window passed to providers, followers and the `followed` event, the feedback hook.
- **Against a stub Gemini** (as in slice 5): entries were created and indexed; `retrieve` ranked them with the axis multiplier; a round pinned *checked*, *parent* and *stage 1* entries in that order; the memory update updated the used entries and proposed one; 🚫 flagged them; accepting the proposal made it searchable.
- **Headless Chromium against `yarn dev`**: the Editors and Chronicles side views, a checkbox used in the next round, the Chronicle chips and the memory line, and a chip opening the entry editor with its rounds.

### Decisions to review after seeing it
1. The pipeline runs inside `conversationservice.Send`: stage 1 as the `chronicle` context provider, the memory update as the `chronicle` round follower (a new point, `chat.roundFollower`).
2. Checked entries are conversation settings, and active entries are the last round's pinned segments; there is no `ActiveEntry` table.
3. The memory update **proposes** new entries, which wait for the user, and **updates** used entries directly, keeping the old summaries to restore.
4. Without stage 1 (no key, or switched off), retrieval's order decides, rather than no memory.
5. RAG Search searches Chronicles too: entries stage 1 did not choose can still be injected, unpinned, when the dial favours memory.
6. One parent per entry (a column), built-in types in code, entry titles instead of slugs.
7. The window default drops from 50 to 15 rounds.
8. The side bar became vertical tabs (`workbench.sideView`) with an Editors view built from `workbench.command`s.

## Built in slice 7
- **The pipeline is now a Cognition graph** ([Cognition.md › Built in slice 7](Cognition.md#built-in-slice-7)). `chronicle/nodes` wraps `Candidates`, `Match` and `Update` as nodes and contributes the built-in **Personal** graph.
- **The steps are unchanged.** The `chronicle` context provider runs Personal's *On user message* event, and the round follower runs its *On reply* event; each run is traced and shown in the Cognition Editor.
- `chroniclenodes.Settings` replaces the provider's own settings type, and the memory update's `maxProposals` (3) is now the *Update memory* node's config.

## Built in slice 11
Sharing entries, with the global tenant and the moderation queue, is recorded in [MultiTenant.md › Built in slice 11](MultiTenant.md#built-in-slice-11). What it changed here:
- `Entry` gained `Shared` (`tenant`, or `global` on the global tenant's copy) and `SourceID`, and `ChronicleShare` is the global request. `Entry.Hash` covers whether it is shared, so a change of sharing rewrites its row.
- The entries table has a `shared` column. A search finds the user's entries and the tenant's shared ones; `chronicle.Owner.OthersOnly` leaves out the user's own (for the global table).
- `chronicle.Visible` is what a user may read. Stage 1 chooses from it (`Steps.visible`); the memory update and every write keep to `chronicle.Owned` (`Steps.entries`).
- The entry editor opens someone else's entry read-only, and has *Share…* for one's own. The Chronicles view lists shared entries under *Shared with you*.

## Built in slice 44
Forge 06i ([Cognition.md › Built in slice 44](Cognition.md#built-in-slice-44)): stage 1's and the memory update's prompts are Go templates, `chroniclesteps.MatchSystem`/`MatchPrompt` over `MatchData` (`topK`, `text`, `window`, `candidates`) and `UpdateSystem`/`UpdatePrompt` over `UpdateData` (`maxProposals`, `round`, `used`, `types`, `titles`), set per node in *Match context*'s and *Update memory*'s `system` and `prompt` config (empty uses the defaults; Personal holds them, checked by `TestPersonalSeedsTheDefaultPrompts`). *Memory changes* (`chronicle.changes`) indexes the entries the update changed and gives their titles and the follower's data. Personal runs the whole round, so the `chronicle` provider only holds the Chronicles settings and the follower only flags a 🚫 round's entries; `chroniclenodes.Contribute` takes `Deps{Steps, Entries}`.

## Changed in forge 15a
**An agent's run searches one person's memory**: the `chronicle` retrieval source answers an agent principal whose `Principal.MemoryOf` is set ([RBAC.md › Changed in forge 15a](RBAC.md#changed-in-forge-15a)) with that person's own entries and those shared with the tenant, **never the global tenant's**: an agent replying to a stranger should not quote platform-wide notes either. Any other agent, an app and the service get none; a person still searches their own, the tenant's shared and the global ones. The agent's prompt marks these passages as the person's private notes, to use and not quote, and Forge's Mail never lets an agent send a draft citing one. Test: `chronicle/source` `TestAgentMemory`.

## Changed in forge 16c
- **The entries always used are the workspace's**, not the conversation's ([Workspaces.md › Built in forge 16c](Workspaces.md#built-in-forge-16c)). `Send` puts the checked entries of the round's workspace in the `chronicle` settings' `checked`, in place of any the conversation kept. The *Chronicle settings* node reads them as before, and such entries are pinned with the reason `checked`.
- **The Chronicles side view is now the Context view** (`chronicle/ContextView.tsx`, id `context`), with a Volumes group above the entries. `chatFocus` carries only what the last reply chose and changed.

## Built in forge 35f-6
Typed entries for story bibles (forge [035f-6](../../forge/documentation/plans/archive/035f-6-ChronicleTypes.md)).
- **Entry types a tenant or project defines** (`chronicle.TypeDef`, `TypeDefs.go`): `{typeId, scope, title, icon, description, fields, parentTypes, starter}` in the tenant database, scope `tenant` or `project:<page>`. Their fields are the records' field catalog (`records.Field`), checked by `chronicle.CheckType` (with `records.Check`, a relation may point only to `chronicle`, another entry; computed types refused; problems at `fields.<id>.type`) and turned into the entry editor's form schema (`FormSchema`, an entry relation marked `entry`, `many`). The built-in types are unchanged. `EntryType` carries `RecordFields`, `ParentTypes`, `Scope` and `Custom`; resolve an entry's type with `chronicle.TypeFor(gdb, tenant, id, scope)` (built-in, its project's, the tenant's) and list them with `TypesIn`.
- **Starter sets** (`chronicle.Starters`, `Starters.go`): *fantasy* (Character, Place, Faction, Object, Magic rule, Story event) and *scifi* (the first four, Technology, Physical rule, Story event), copied into a scope and then edited as the scope's own.
- **Values** stay in `Entry.Fields`, checked for a custom type with `records.CheckValue` (`chronicle.CheckFields`; unknown fields dropped, required ones refused). An entry's **facts** (`Entry.Facts`, `chronicle.Facts`) are its field values by name (an option by name, a related entry by title) and its typed links as lines, written by `chronicle.RefreshFacts` after every create, update, link and memory update, and again for the entries naming one that changed (`Referrers`); `Entry.Text()` puts them after the short summary, so search and the model read *Home: Greyhaven*.
- **Typed links**: `EntryLink.Kind` beside `related`, such as *sister of*, read from `fromId` to `toId` and kept once per kind (`POST /chronicle/link {kind}`).
- **Project scope**: `Entry.Scope` is `""` (the owner's memory) or `project:<page>`, set through `EntryInput.Scope` only by someone who reads the project. Who reads a project is `chronicle.SetProjectAccess(fn)` (Docs' page grants set it in 35a-3; until then a project's entries are their owner's alone, as `ReadableProjects` gives users only). Reads use `chronicle.VisibleTo(gdb, p, ReadableProjects(ctx, p))`; the entries table has a `scope` column (`Row.Scope`, the table is rebuilt on the schema change and refilled by `Reindex`) and `chronicle.Owner.Projects` widens a search to those projects.
- **Service**: `chronicleservice.Types` also returns the tenant's and readable projects' types and the starters; `SaveType`, `DeleteType` (409 `type_in_use`) and `CopyStarter` (`POST /chronicle/types/save|delete|copy-starter`) need the new tenant action `chronicle.defineTypes` (class write) and, for a project, reading it. `Chronicle.ts` has `saveType`, `deleteType`, `copyStarter`; the entry editor picks related entries for entry relations and links with a kind.
- **Memory update**: `chronicle.Memory.Types`; the update's templates see each used entry's `facts` and `fields` and each type's `fields`, and its reply may set `fields` (a JSON object as a string) on an update or a proposal, merged and checked (`SummaryUpdate.Fields`, the earlier values kept in the `EntryRound`'s `Previous`); an update may change fields alone. Both prompts changed in `steps/Update.go` and the Personal graph's config.
- **Not built**: story calendars and a story-date field (question 2), the records projection for Docs views (question 3, with 35c-3), proposals of a project's types (the memory update writes the owner's memory, scope `""`), and a type editor in the browser (the writer modes, 35f-1).

## Changed in forge 81b-1
A writing project's entries are a **story bible** its writers share ([Manuscript.md](Manuscript.md) › *Built in forge 81b-1*).
- **They belong to the project, whoever made them.** Docs sets `chronicle.SetProjectAccess` (`docs.ProjectAccess`, wired in `wiring/docs.go`): whoever reads the project's page reads its entries, and whoever writes the page changes them. That holds by query, search, chat and tool alike, and includes the tenant's administrators, who may read and write every page. Agents, apps and guests read none. Check writes with `chronicle.WritableProjects`, never `Owned` alone.
- **Links in time** (`EntryLink`): `begins`, `ends`, `secret`, `revealed` (page ids of scenes) and `note`, on links between entries of one project.
- **Types**: *Societies* (real, based on a real one or fictional; where, part of, ruled by, customs, beliefs, speech and names) and *Rules of the world* (what becomes of the dead, who comes back and with what; a bible with none says the dead stay dead) are in every story starter; *Factions* is now called *Groups* (its id is unchanged). New starters: *fiction*, *mystery* (clues), *romance*, *historical* (sources). `CopyStarter` takes one type of a starter (`<starter>:<type>`), and starters may be copied into one scope together.
- **Aliases** are a field of people, places, societies, groups and objects, read by `Finder` and by search.
- **Service**, for Go and graphs: `Change` (some fields of an entry), `Bible` (a project's types, entries and links at once). Every change of a project's bible publishes `chronicle.Changed` (`chronicle.Changes`), naming the project and never the words, for those who have it open.
- **Nodes** (`chronicle/nodes/Bible.go`, `ContributeBible`): *Story bible*, *Save story bible entry*, *Delete story bible entry*, *Link story bible entries*, *Add story bible types*. They act as the caller.

## Changed in forge 81e-3: a project forgotten

`ForgetProject {scope}` (Go and service principals only) deletes everything a project scope holds, for a project that is gone for good: its entries with their links and rounds, their copies in the global tenant, and its entry types, and takes them out of search. The writing app calls it when a book or a series is deleted for good.

## Changed in forge 16e-1
A workspace may switch entries and story bibles off for its AI (2026-12-29, [Workspaces.md](Workspaces.md#changed-in-forge-16e-1)).

- **`chronicle.ActiveOnly(args, entries)`** is a list without those switched off in the workspace `args`' work was asked for in, and `SwitchedOff(args)` their ids. **Whatever gives an entry to a model asks it beside `OpenToAI`**, after who may read the entry is settled: it only takes away. An error means the switches cannot be read, and then no entry is given.
- **`OffIn`** works out what switches cover, by the parents of entries; `chronicleservice.MemoryOff` serves it, only to a service principal, since it answers for entries whoever they belong to.
- **What follows it**: the `chronicle` source (`Owner.Except`), a round's candidates, always used ones too, the memory update, `chronicle.getEntry` and `updateEntry`, an entry open in a tab, the *Story bible* node and `story.Load`, so the companion. The memory update does not propose an entry that is there but off.
- **People see everything they may read**, whatever is switched off.
- **A program a person connected** (forge 77g, joined with this in 0.7) works in no window, so it follows their *Default* workspace: `SwitchedOff` takes that one when the work is for a model outside (`dataclass.IsForModel`) and names none (`InWorkspace`). What is off there is not found, read, counted among what they know, or changed by it, and a story is read without it. The game queries `game.parts`, `game.files` and `game.package` leave out the lore and map parts of such entries for it, as the game tools do. Following another workspace is not built.
- **Known limit**: a story's text, an earlier reply and another entry's facts may still name an entry that is off.
- Tested by `TestOffIn`, `TestActiveOnly`, `TestSwitchedOff`, `TestSwitchedOffMemory`, `TestMemoryOff`, `TestSwitchedOffInAWorkspace`, `TestAbout`, `TestTakeAMap` and `TestTheCompanionKeepsToTheWorkspace`.

## Changed in forge 394g-1: entries a feature keeps
`Keep {key, parentKey, gone, …}` (Go and service principals only) writes an entry that a feature keeps from something of its own, found again by its key, and does nothing when it is so already. `chronicle.Kept` names such types: people and models read its entries, find them and switch them off, but `create`, `update`, `delete` and the memory update refuse them, saying where to change them. The first is `worldMap` ([Manuscript.md](Manuscript.md)). Since forge 394f-1 `looksLike` is another: how somebody or something looks, a child of its entry, which is deleted with it rather than moved up.

## Changed in forge 77g-6: entries made and changed by commands

An entry can be made and changed by a command, so a change can be previewed, applied and taken back ([Live.md](Live.md) › *Changed in forge 77g-6*). Axiom's own screens still use `chronicleservice`; both decide by the same code.

- **`chronicle.entry.create`** `{type, title, shortSummary, fullSummary?, fields?, related?, parent?, active?}`. The entry waits under *Proposed*, used by no chat, unless `active`. **`chronicle.entry.update`** `{entry, …}` changes only what is given; `related` and `unrelated` link and unlink, and `active` accepts one that waits. The full context is not among them: it is as long as a document, more than a preview can show a person, and is written in Axiom.
- **Only a person's own**: another's entry, one shared by somebody else and a project's (a story bible) are answered alike, *there is no such entry among this person's own Chronicles*. No command shares an entry. Agents and applications are refused.
- **How** (`features/chronicle/entries`): a command decides through `chronicleservice` with `DryRun`, and its event carries the entry as it was and as it becomes. The follower `chronicle.entries` writes it through the service as that person, so the search index, links and types follow as ever. Doing it again changes nothing, and it never writes over what somebody changed since.
- **Taking back** (`chronicle.entry.putBack`, never sent by a person) is refused where the entry was changed since, others were put under it, or it was shared or given full context. An entry accepted or linked to since may still be taken back.
- They are tools of Axiom's own chat too, which asks before each.
- Test: `go test ./features/chronicle/entries`.

## Changed in forge 77h-4: an entry deleted by a command

**`chronicle.entry.delete`** `{entry}` deletes one of the person's own entries, and can be taken back (`chronicle.entry.putBack`), which makes it again with its id, parent and links. It is refused where the entry is shared, has full context, has others under it, or is kept by an application: those are deleted in Axiom, where the person sees what goes with them. Test: `go test ./features/chronicle/entries`.

## Changed in forge 099-181: the entries beneath one, and lists that follow

An entry with many others under it showed only its own fields, and the **Context** view a list of cut-off titles that changed only with *Refresh*.

- **The entry editor shows what is beneath** (`frontend/common/src/chronicle/EntriesBeneath.tsx`, the tree in `beneath.ts`): above the fields, every entry under this one, as deep as it goes, each with its short summary. A click reads its full summary in place, as formatted Markdown; the button beside it opens the entry in a tab of its own. A search finds by title and summary and keeps the entries a match is under. *New entry here* starts one with this entry as its parent. An entry with nothing beneath looks as before. The tree scrolls by itself, so the fields stay within reach.
- **`chronicle.revision`** `{}` → `{revision}` is a live query whose answer changes when what this person may read in Chronicle does (`features/chronicle/entries/revision.go`). It holds a digest and no text, and is closed to models. The browser's store (`chronicleStore.ts`) follows it and loads the entries again, so an entry made in another window, by chat or by a connected program appears by itself. Changes close together are answered once, after 300 ms.
- **`chronicle.Changes` tells of a person's own memory too**, with an empty `Scope`. Whoever follows it for a project's entries asks `chronicle.IsProject(c.Scope)` first, as story bibles do. `chronicle.MemoryIn` takes the `Changes`, so that what a graph writes is heard as well.
- Tests: `go test ./features/chronicle/...`; `beneath.test.ts`. Walk: forge `documentation/walks/099-181.cjs`.
