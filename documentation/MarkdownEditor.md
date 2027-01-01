# Markdown Editor: three collaborative views of one file

## Context
Volumes can create `.md` files (`Volume.createFile`), but nothing can open or edit them. We want a **Markdown editor** tab in the workbench. It is a nested flexlayout (like `src/tabs/devtools/DevToolsTab.tsx`) with three tabs, each a different view of the **same** file:
1. **Live Preview**: Obsidian-style, CodeMirror 6.
2. **Source**: Monaco, editing the raw markdown.
3. **WYSIWYG**: Milkdown.

Editing is **multi-user and autosaved** with the common standard for shared text editing: a **Yjs CRDT** synced over **WebSocket** using the y-websocket wire protocol (y-protocols sync + awareness). All three views bind to one `Y.Text`, so edits in any view, in any browser, show up everywhere. Remote cursors come from Yjs awareness.

**Build order:** Common, then B (Monaco), then A (Live Preview), then C (WYSIWYG). Monaco has a native Yjs binding, so it proves the collab pipeline with the least code. Implement one section per session. When implementation starts, copy this plan to `documentation/MarkdownEditor.md`, which is the repo convention.

---

# COMMON (backend service, WebSocket, session, host editor)
**Status: done.**


## Design decisions
- **The Go server is a Yjs relay, not a CRDT engine.** No Go Yjs implementation is mature enough to depend on. The server understands the protocol *framing*, but it never decodes CRDT contents:
  - It stores each room's update log, a list of opaque `[]byte` updates.
  - It answers a client's `syncStep1` with `syncStep2`, which carries the first log entry or the empty update `[0,0]`, followed by the remaining entries as `update` messages. Yjs updates are idempotent, so duplicates are harmless.
  - On connect it sends `syncStep1` with an empty state vector `[0]`, so a reconnecting client pushes any offline edits.
  - It relays `update` and `awareness` messages to the other connections.
- **One elected writer per room** does the seeding and the saving. That avoids both the double-seed race and save conflicts.
  - Seeding: the first connection becomes `writer`. It gets a `role` control message with `seed` (the file's markdown), inserts it into `Y.Text`, and replies `seeded`. The server then broadcasts `ready`. Editors stay read-only until `ready`.
  - Autosave: the writer debounces 1s after any doc change, then sends `save {markdown}`. The server writes the file atomically: a temp file `.<name>.md.tmp` (dotted names are never listed), then a rename. It broadcasts `saved {code, message, at}` to everyone.
  - If the writer disconnects, the oldest remaining connection becomes writer. If the room is dirty it saves right away. If the writer leaves before seeding, seeding moves to the new writer.
  - When the last connection leaves, the room is dropped after a 30s grace period, so a page refresh does not lose it. The `.md` file stays the source of truth.
- **Compaction:** when the log has more than 500 entries or more than 1MB, the server sends `compact` to the writer. The writer replies with `Y.encodeStateAsUpdate(doc)`, which replaces the log up to where it was asked.
- **Awareness:** the server keeps the last awareness entry per client. A joiner receives them all. When a connection closes, the server broadcasts its clientIDs with state `null` and `clock+1`. This needs a small Go decoder for awareness updates: varUint count, then per client (clientID, clock, JSON string).
- **Out of scope for now:** detecting external changes to the file on disk (fsnotify later), auth/identity (awareness uses a local guest name), and capturing WebSocket traffic in DevTools (the provider logs through `log` instead).

## Wire protocol (binary, lib0 encoding)
| type | name | direction | payload |
|---|---|---|---|
| 0 | sync | both | varUint subtype (0 step1 / 1 step2 / 2 update) + varUint8Array |
| 1 | awareness | both | varUint8Array awareness update |
| 3 | queryAwareness | c→s | none |
| 100 | control | both | varString JSON: `role{writer,seed?,ready}`, `seeded`, `ready`, `save{markdown}`, `saved{code,message,at}`, `compact` |
| 101 | compacted | c→s | varUint8Array full-state update |

## Backend: new service `collabservice` in feature `kb` (follows the CLAUDE.md layout)
- **Shared helpers:** move the file-path logic out of the private methods in `backend/features/kb/services/volumeservice/impl/` (`resolve`, `statFolder`, `insideVolume`, `isVolume`, `rel`, `fail`, `ok`) into a new exported file `volumeservice/Files.go`. It would hold `ResolveFile(root, path, type)`, `InsideVolume(root, dir)`, `Rel(root, p)` and so on. The volumeservice impl then calls them, and its behaviour doesn't change.
- `backend/features/kb/services/collabservice/Service.go`
  - `Service { OpenFile(OpenFileArgs) OpenFileResponse; Collaborate(CollaborateArgs) CollaborateResponse }`
  - `OpenFileArgs{ServiceArgs, Path kbservice.VolumePath, Type string}` and `OpenFileResponse{Common, FileID uint64}`.
  - `Conn interface { Read(ctx) ([]byte, error); Write(ctx, []byte) error }`, so the service doesn't depend on a WebSocket library.
  - `CollaborateArgs{ServiceArgs, Ctx context.Context, FileID uint64, Conn Conn}` and `CollaborateResponse{Common}`.
- `collabservice/impl/`
  - `factory.go`: `CreateService(opts...)` as a singleton, with option `WithRoot`.
  - `service.go`: rooms are kept by id and by absolute path, behind a mutex.
  - `OpenFile.go`: validates the file the same way `CreateFile` does (inside a volume, of a known type, and it must exist, otherwise 404). It returns the existing room's id for that path, or a new one from `features.NewTSID()`, so every user lands in the same room.
  - `Collaborate.go`: looks up the room (404 if missing), joins it, runs the read loop until the connection closes, then leaves. All the logic lives here and in `room.go`.
  - `room.go`: the room's connections, log, awareness map, writer, `seeded`/`dirty` flags, writer election, save, compaction, and the grace-period teardown.
  - `protocol.go`: lib0 varUint/varString/varUint8Array encoding and decoding, the message constants, and the awareness decode/encode.
  - `protocol_test.go`: round-trip tests for the encoding, plus a room test with two fake `Conn`s that checks seed → relay → save → writer handover.
- **Handlers** `backend/features/kb/rest/collabhandlers/`
  - `register.go`: route group `/kb/collab`, with `POST /files/open` and `GET /files/:fileId`. The second is the WebSocket upgrade, served at `wss://…/api/v1/kb/collab/files/:fileId`.
  - `OpenFile.go`: the standard bind → service → respond pattern.
  - `Collaborate.go`: parses `fileId`, upgrades the connection with `github.com/coder/websocket` (`websocket.Accept`, same-origin by default), and adapts it to `collabservice.Conn` using binary messages. It calls `Collaborate`, which blocks, and closes with status `4000+Common.Code` and `Common.Message`. Handlers only translate.
- **DTOs** `backend/features/kb/rest/collabdto/`: `OpenFileRequest{tenant,path kbdto.VolumePath,type}` with `ToArgs()`, and `OpenFileResponse{message, fileId ,string}`.
- **Wiring** in `backend/cli/cmd/serve.go`: `collabimpl.CreateService(collabimpl.WithRoot(...))` with the `--kb-root` flag, and `collabhandlers.CollabHandler{}.Register(api, svc)`.
- **Dependency:** `go get github.com/coder/websocket`.

## Frontend: shared pieces (`frontend/common`)
- **Dependencies** (`yarn add`): `yjs`, `y-protocols`, `lib0`.
- **Vite:** in `vite.config.ts`, change the proxy entry to `'/api/v1/kb': { target: 'http://localhost:8080', ws: true }`.
- `src/services/Collab.ts`: the client for `collabservice`. It has DTOs that mirror `collabdto` (`fileId: string`) and `Collab.openFile(request)` through `http`. It also has `Collab.socketUrl(fileId)`, which builds a `ws(s)://` URL from `API_BASE` and `location`.
- `src/services/collab/CollabProvider.ts`: our own small y-websocket-compatible provider, about 150 lines, built on `y-protocols/sync` and `y-protocols/awareness`. We write our own rather than use `y-websocket`, so we own the control messages without relying on that library's internals.
  - It handles connect/reconnect with backoff, sync, awareness, and control-message callbacks (`onRole`, `onReady`, `onSaved`, `onCompact`).
  - It logs via `log.In('collab')`.
- **Editor** `src/editors/markdown/`
  - `MarkdownObject.ts`: `kind='markdown'`. It holds `id = markdown-<fileId>`, `fileId`, `path` (the folders plus the file name), `type`, `name = <file>.md` and `helpText = /a/b/<file>.md`.
  - `openMarkdown.ts`: the same shape as `editors/volume/openVolume.ts`. It calls `Collab.openFile` and then `registry.edit(new MarkdownObject(...))`.
  - `collab/CollabSession.ts`
    - It owns the `Y.Doc`, `ytext = doc.getText('markdown')`, the `Awareness` and the `CollabProvider`.
    - It keeps a store `{status: connecting|syncing|ready|offline, writer, saving, lastSavedAt, saveError, peers}` with `subscribe`/`snapshot`, matching `RingBuffer` in `src/logging/LogStore.ts`, so `useStore` (in `src/tabs/devtools/useStore.ts`) works on it.
    - Writer duties: seeding, debounced autosave, the compact reply, and a final save on `pagehide` or when the session is destroyed.
  - `collab/localUser.ts`: a guest name and colour kept in `localStorage`, wrapped in try/catch. It is set as the awareness `user` field.
  - `collab/useCollabSession.ts`: creates the session in an effect and destroys it on cleanup, which is safe under StrictMode.
  - `MarkdownEditor.tsx`
    - A **per-instance** `Model` (`useMemo(() => Model.fromJson(json))`) with one tabset holding tabs `live` "Live Preview", `source` "Source" and `wysiwyg` "WYSIWYG". `tabEnableClose` is false.
    - The factory passes `session` to each view. A view that isn't built yet renders a "Not implemented yet" placeholder.
    - Views show a spinner until the status is `ready`.
  - `MarkdownStatusBar.tsx`: a connection chip, Saving…/Saved hh:mm/error text, and peer avatars from awareness.
- **Registration**
  - `src/pages/workbench/EditorRegistry.ts`: add `MarkdownObject` to `EditableObject` and `markdown: 'Markdown'` to `editorNames`.
  - `src/pages/workbench/ComponentFactory.tsx`: add `case 'markdown'`.
  - `src/editors/volume/VolumeEditor.tsx`: double-clicking a `markdown` file calls `listing.run(() => openMarkdown(registry, [...path, entry.name], entry.type))`.
- **Docs:** update `CLAUDE.md` (collab service, WebSocket route, Markdown editor, and the double-click-to-open behaviour).

## Common verification
- `cd backend && go vet ./... && go test ./features/kb/...`, which runs the protocol and room tests.
- `cd frontend/example && yarn build && yarn lint`.
- Manual test:
  - Run `serve` and `yarn dev`, create a volume and a file, and double-click it. The Markdown tab should open with the status "ready".
  - Open the same file in a second browser window. Both should show two peers.
  - Kill the backend. The status should go to offline, then reconnect once the backend is back.

---

# SECTION A: Obsidian Live Preview (CodeMirror 6)
**Status: done.** Added `collab/cursorBridge.ts`: y-codemirror (`cursor`) and y-monaco (`selection`) use different awareness fields, so each client marks the current one in `cursorFrom` and the provider maps remote states. Links open on Ctrl/Cmd-click; wikilinks are styled only.

- **Dependencies:** `@codemirror/state`, `@codemirror/view`, `@codemirror/commands`, `@codemirror/language`, `@codemirror/lang-markdown`, `@codemirror/language-data`, `@lezer/markdown`, `y-codemirror.next`.
- `src/editors/markdown/live/LivePreviewView.tsx`
  - It creates an `EditorView` in a ref'd div with: `markdown({ base: markdownLanguage, codeLanguages: languages, extensions: [GFM, wikiLink, tag] })`, `yCollab(session.ytext, session.awareness, { undoManager: new Y.UndoManager(ytext) })`, `livePreview()`, `obsidianTheme(muiTheme)` and `EditorView.lineWrapping`.
  - It destroys the view on unmount.
- `live/livePreview.ts`: a `ViewPlugin` that builds `Decoration`s from `syntaxTree` over the visible ranges, and rebuilds on doc, selection or viewport changes.
  - It hides syntax marks (`HeaderMark`, `EmphasisMark`, `CodeMark`, `LinkMark`, `URL`, `QuoteMark`) on any line that doesn't hold the selection. This is Obsidian's "reveal on cursor" behaviour.
  - It adds line classes for headings (`cm-h1`…`cm-h6`), blockquotes and code blocks.
  - It replaces syntax with widgets: task checkboxes (clicking dispatches the `[ ]`/`[x]` toggle), `---` as an `<hr>`, and `![alt](src)` as an inline image.
- `live/obsidianSyntax.ts`: inline-parser extensions for `@lezer/markdown`:
  - `[[Target|alias]]` wikilinks, rendered as a link chip.
  - `#tag`, rendered as a pill.
  - `> [!note] Title` callouts, rendered as a styled block with a line decoration and the type's colour and icon.
  - Wikilinks are styled only. Navigating to the target is a follow-up.
- `live/obsidianTheme.ts`: `EditorView.theme` built from the MUI palette, with light and dark variants. It sets an Obsidian-like readable line width (about 750px, centred), heading sizes, muted mark colours, and remote cursor colours from awareness.
- **Verification:**
  - Type headings, emphasis, tasks, `[[link]]`, `#tag` and a callout. Marks should hide when the cursor leaves a line, and checkboxes should toggle.
  - The second window should show the edits and a remote cursor, and the Source tab should match.

# SECTION B: Source (Monaco)
**Status: done.** Monaco 0.57 required a Vite alias for y-monaco's `monaco-editor/esm/vs/editor/editor.api.js` import; SourceView is a lazy chunk.

- **Dependencies:** `monaco-editor`, `@monaco-editor/react`, `y-monaco`.
- `src/editors/markdown/source/monacoSetup.ts`
  - `loader.config({ monaco })` bundles Monaco locally, with no CDN.
  - `self.MonacoEnvironment = { getWorker: () => new EditorWorker() }`, using `import EditorWorker from 'monaco-editor/esm/vs/editor/editor.worker?worker'`.
  - In `vite.config.ts`, add `resolve.dedupe: ['monaco-editor', 'yjs']`, so `y-monaco` and the editor share one instance.
- `source/SourceView.tsx`
  - `<Editor language="markdown" path={`inmemory://markdown/${fileId}.md`} theme={mui dark ? 'vs-dark' : 'vs'} options={{ wordWrap: 'on', minimap: { enabled: false }, automaticLayout: true }} />`.
  - In `onMount`: `new MonacoBinding(session.ytext, editor.getModel(), new Set([editor]), session.awareness)`, destroyed on unmount.
  - The editor is read-only until the session status is `ready`.
- `source/remoteCursors.ts`: listens to awareness changes and injects per-client CSS rules for `.yRemoteSelection-<id>` and `.yRemoteSelectionHead-<id>` in the user's colour, with a name label via `::after`.
- **Verification:**
  - Edits in Source show up in the second window within about 100ms.
  - About 1s after typing stops, the `.md` file on disk matches.
  - The status bar shows "Saved".
  - Closing the writer's window hands writing over to the other window, and saving continues.

# SECTION C: WYSIWYG (Milkdown)
**Status: done.** Local edits are pushed from Milkdown's own debounced `markdownUpdated` (200ms) rather than an extra 300ms timer; a pending local edit is flushed before a remote reload. Remote reloads replace the document with `addToHistory: false` instead of `replaceAll`, so undo never reverts other people's edits. Milkdown has no task-list command, so the toolbar has none (typing `[ ] ` in a list item still makes one), and task checkboxes are display-only.

- **Dependencies:** `@milkdown/kit` (core, `preset-commonmark`, `preset-gfm`, `plugin-listener`, `plugin-history`), `@milkdown/react` and `diff-match-patch` (plus `@types/diff-match-patch`).
- **Why a bridge:** Milkdown's own collab plugin binds to a `Y.XmlFragment`, which would split the document away from the `Y.Text` the other two views share. So this view syncs with `Y.Text` through markdown text.
- `src/editors/markdown/wysiwyg/yTextBridge.ts`
  - **Remote → editor:** on `ytext.observe` where the transaction origin isn't the bridge, debounce 100ms. If the markdown differs from `lastApplied`, apply it with Milkdown's `replaceAll(markdown)`. Keep the selection as best we can by mapping the textblock index and offset. Then set `baseline = serialize(editor)`.
  - **Editor → remote:** on the `markdownUpdated` listener, debounce 300ms.
    1. Build `patches = dmp.patch_make(baseline, newMarkdown)`. These patches hold only the user's real edit, so the serializer's normalisation (for example `*` vs `-`) doesn't overwrite text it didn't touch.
    2. Apply them to the live text: `result = dmp.patch_apply(patches, ytext.toString())`.
    3. Write the minimal `dmp.diff_main(current, result)` into `ytext` as delete/insert ops in `doc.transact(…, BRIDGE_ORIGIN)`.
    4. `baseline = newMarkdown`.
- `wysiwyg/WysiwygView.tsx`: `<MilkdownProvider>` + `useEditor` with commonmark, gfm, history and listener. The editor is set up with `ytext.toString()` and the bridge is attached on mount. Styles come from MUI typography in an `sx` wrapper, with no Milkdown theme package.
- `wysiwyg/WysiwygToolbar.tsx`: `ToolbarAction` buttons (from `src/components/folders/ToolbarAction.tsx`) for bold, italic, inline code, H1–H3, bullet/ordered/task list, quote, link and table, each calling Milkdown's `callCommand(...)`.
- **Known limits:** this view shows no remote cursors, and the local cursor may shift when someone edits the same paragraph at the same moment.
- **Verification:**
  - Format text with the toolbar. The Source tab should show the right markdown, and untouched list markers and emphasis styles should stay unchanged.
  - Edit at the same time in two windows (one WYSIWYG, one Source). Both should converge, and the file on disk should match after autosave.

## Since slice 13
A room is no longer its own WebSocket. It is a channel on the live connection ([Live.md](Live.md)).
- **Joining**: the browser sends `collab.join {channel, fileId}`, and the room's y-websocket messages then travel as binary frames prefixed with the channel. `collab.leave` leaves it.
- **Ending**: the room ends a channel with `collab.closed {channel, code, message}`, where 4000 + an HTTP status means for good (4404: open the file again) and 1000 means join again.
- **The route**: `GET /kb/collab/files/:fileId` is gone. `collabhandlers.ContributeLive` adapts a channel to `collabservice.Conn`, and the default-tenant check moved there from `kbhandlers.InTenant`.
- **The provider**: `CollabProvider(fileId, doc, awareness, events)` rejoins on a new channel whenever the connection comes back. Its events are unchanged, so the editors did not change.

Two users edited one file this way in headless Chromium.

## Changed in slice 53
Forge's part 7l ([forge ContentComponents.md](../../forge/documentation/ContentComponents.md)): rooms edit text other than volume files, and a handed-over room no longer saves an empty document.
- **Documents of a kind.** `collabservice.Document` (`Key`, `Name`, `Load`, `Save`, `Access`) is text a room edits other than a file. A `collabservice.DocumentKind` on the `collab.document` point opens it from a reference. `Service.OpenDoc {kind, ref}` (`POST /collab/docs/open`, outside the Volumes' default-tenant fence) returns its room's id, joined as a file's is. The records' kind `record` ([Records.md](Records.md#changed-in-slice-53)) is the first. `collabimpl.WithDocumentKinds` gives the service the point (`serve.go`, Foundation's and Forge's).
- **A room's document** is `fileDoc` (the volume file, as before) or `otherDoc`. The room loads its seed as the new writer (`client.args`) and saves as the writer, so a record is changed by the person whose browser saves it. The default-tenant check moved from `collabhandlers.ContributeLive` into a file room's access check, so record rooms work in every tenant.
- **Saves run in order on the room's own goroutine** (`saveLoop`), so a slow save (a command) never holds up the relay. A save overtaken by a later one is skipped.
- **Fix: a seed no longer marks the room dirty** (`addUpdate`), and **a writer handed a dirty room saves once it has synced** (`CollabSession.saveWhenSynced`). Before, a writer that only seeded and left made the next writer save at once, before the room's log reached its document, which stored an empty text. File rooms had the same race. `TestASeedLeavesTheRoomClean` covers it.
- **Remote cursors** carry the signed-in user's display name and presence colour (`localUser`), not a guest's.

## Changed in forge 18a
- **A room sends its log to a joining client however long it is.** The log went through the client's send queue (256 messages), which drops a client that falls behind. The writer is asked to compact only past 500 updates, so in a room whose log held 257 to 500 updates every client that joined, or rejoined, was dropped at once, and its editor stayed offline. That is any shared markdown typed for a while, such as two people in one Requirements draft. The log now goes into the client's own backlog (`client.queueLog`), which its write loop drains apart from the queue. Yjs applies updates in any order. Test: `collabservice/impl` `TestALongLogReachesAJoiner`.

## Changed in forge 18c
Forge's part 18c ([forge RequirementsApp.md](../../forge/documentation/RequirementsApp.md#built-in-part-18c)): a server graph edits a record's markdown field through its room, and `doc.markdown` reports selections and draws highlights.
- **`collabservice.EditDoc {kind, ref, edits, each}`** (Go only; `impl/EditDoc.go`) is `EditFile` for a document of a kind:
  - It needs write access (`Document.Access` not read-only; 403 `read_only`).
  - While the room is open, its writer applies the edits to the shared text (`Live`); otherwise the document is loaded, changed and saved as the caller, holding the service's lock so no room opens meanwhile.
  - An edit is `{find, replace}`, or a range `{start, end, find?, replace}` in runes of the saved text. **`collabservice.Prepare`** decides the edits against the saved text in order, turning each range into the shortest find around it that occurs once (`Unique`), and reports per edit whether it applied and why not. With `each`, the edits that can apply still do; without it, one failure fails them all (409 `edit_failed`).
  - `impl.New` makes a service of its own for a test's stack.

  Tests: `collabservice` `TestPrepare` (a recurring range grown until unique, an insertion, runes, partial application), `impl` `TestEditDoc` (saved when closed, a failed batch changes nothing, `each`, a reader refused, the writer sent a unique find).
- **`doc.markdown` selections and highlights** (`renderers/doc/highlights.ts`, `highlightField.ts`):
  - `selected {quote, headingPath, context, range, ypos}` is raised once a selection settles (350 ms), and `{quote: ""}` when it is cleared. `ypos` holds the Yjs relative positions of the range while a room is open.
  - `highlights` (`[{id, range?, anchor?: {quote, headingPath, context, ypos}, kind, colour}]`) is placed by its positions while they resolve in this room, else by its range while that still holds its quote, else by finding the quote again (under its headings, exactly, then with spaces and case ignored, the context picking among several). The marks then move through every change, local or a peer's.
  - Clicking a mark raises `highlightClicked {id}`. `focus {id, n}` scrolls to a mark each time it changes.
  - With `value` and no record it shows that text read-only, with the same selection and highlights (a committed version).

  Test: `highlights.test.ts` (heading paths skipping fenced code, quotes found under headings, by context and loosely, a stale range dropped, and a highlight following two synced documents' concurrent typing). The two-browser check is forge's walk `walks/18c.json`.

## Built in forge 35a-1
Forge's part 35a-1 ([forge 035a-1-DocumentFiles.md](../../forge/documentation/plans/archive/035a-1-DocumentFiles.md)), the first part of Docs: a **document** is a Volume file type beside markdown, the format every later Docs part writes into. There is no editor for it yet; 35b-1 brings `doc.richText`.
- **The file type** `document` is `<name>.doc.json` (`kbservice` `typeExtensions`; `SplitFile` now prefers the longest known extension, so `notes.doc.json` is a document, not `json`). A file holds `{"format": 1, "doc": <ProseMirror doc>}`, the shape TipTap saves and `records.PlainText` reads. `volumeservice.FileTypes` lists it, `ListFolder` lists document files, and `CreateFile` makes one empty (`prosemirror.Empty()`) or from `Content`, a document file or a bare doc (`{"type": "doc", …}`), refusing anything else with 400 `invalid_document` and more than `volumeservice.MaxDocumentBytes` (5 MB) with 413 `document_too_large`. The browser's `fileTypes` mirror gains it with `editable: false`, so the *New file* dialog does not offer it until there is an editor.
- **Derived text** (`features/text/prosemirror`, pure): `Parse` reads a file or a bare doc, `Envelope` makes a file of either (a file unchanged, byte for byte), `PlainText` gives a line per block, and `Markdown` gives headings, paragraphs, bulleted, numbered (with `start`) and check lists, quotes, code blocks (a fence longer than any inside), rules and page breaks, tables (the first row as header, `|` escaped), images, links, equations (`$…$`, `$$…$$`), mentions (`@label`) and footnotes (`[^n]`, defined at the end). Bold, italic, strike and code become Markdown; marks it cannot hold (underline, colour, highlight, font, super- and subscript) leave the text plain; an unknown node gives its children. `Derive` also gives each top-level block's lines (`Block {index, id, type, startLine, endLine}`, `BlockAt(line)`), so a citation's lines name blocks: the editor will open a document at the block (35b-1). Golden files: `text/prosemirror/testdata/sop.*`.
- **Everything that reads a Volume file's text reads a document's derived Markdown** through `volumeservice.TextOf(type, content)` (`IsText` is markdown or document): the index chunks it by heading as it chunks a `.md` file (the sidecar `.<name>.doc.json.index.json` keeps the file's own hash; a file that is not a document is refused with 422), so the `library` source retrieves and cites it with no new source, and `kb.read` takes `…/name.doc.json` and returns lines of that Markdown. `kb.createNote` and `kb.edit` (and `collabservice.EditFile`) stay markdown only: a document is changed through its editor, or as suggestions (35b-5).
- **Document rooms**: `OpenFile {type: "document"}` opens a room as for markdown; the writer is seeded with the file as it is, and the browser binds the shared document with `y-prosemirror` (35b-1), the server still relaying opaque updates. The writer's `save` carries the ProseMirror JSON (a file or a bare doc) in the same field; the room stores it through `volumeservice.DocumentFile` and publishes the `FileEvent` as before. A refused save is told to the room as `saved` with the refusal's status, `message` and the new `errorCode` (`invalid_document`, `document_too_large`) and leaves the file as it was.
- **Changed from the plan**: the size limit is the constant `MaxDocumentBytes`, not a `kb` section setting (there is no `kb` section yet); and retrieval is tested through the index (`TestIndexDocument`) and `kb.read`, since `retrievaltest`'s library stands in for the index.

Tests: `text/prosemirror` (golden Markdown and plain text over a corpus with headings, nested lists, a check list, a table, a footnote, an image, code and an equation; blocks' lines; envelopes), `kbservice` `TestSplitFile`, `volumeservice/impl` `TestDocumentFiles`, `collabservice/impl` `TestDocumentRoom` (seeded with the file, an unchanged save byte for byte, a bare doc wrapped, a refusal with its code), `indexservice/impl` `TestIndexDocument` and `kb/tools` `TestReadDocument`.

## Built in forge 35b-1
Forge's part 35b-1 ([forge 035b-1-RichTextCore.md](../../forge/documentation/plans/archive/035b-1-RichTextCore.md)): the rich-text editor's core. A Volume's document file (35a-1) opens in it, and the `doc.richText` primitive edits a record's `richText` field with it.
- **Stack**: TipTap 2.27 (MIT core and extensions only, iteration 35's question 5) with `y-prosemirror` 1.3, in `@foundation/common`. One ProseMirror for TipTap, Milkdown and y-prosemirror: the workspace's `resolutions` pin `prosemirror-model` and `prosemirror-view`, and `foundation()` dedupes the `prosemirror-*` packages, since ProseMirror checks its classes with `instanceof` (an app's own workspace, such as Forge's, needs the same `resolutions`).
- **The room** (`editors/richtext/content.ts`): `CollabSession` now takes a `ContentFactory` (`markdownContent`, the default, a `Y.Text`; `richTextContent`, the fragment `prosemirror` of the room's `Y.Doc`). The writer seeds the fragment from the file's `{format: 1, doc}` (`prosemirrorJSONToYXmlFragment` with `richTextSchema()`) and saves `{format: 1, doc}` (`yXmlFragmentToProsemirrorJSON`) in the save's `markdown` field, which the room checks as 35a-1 built. A seed the schema refuses leaves the room unseeded and the editor read-only, so it never saves less than the file holds. A tool's find and replace edits (`kb.edit`) are refused with 409 in a document room, and cursors are not bridged (`CollabContent.edits`, `bridgeCursors`).
- **The schema** (`extensions.ts`, `nodes.ts`): StarterKit (history off: undo is the room's), underline, link (autolink, opened with Ctrl or ⌘ and click, any click when read-only; a `workbench:` link through the subject openers), tables (resizable, header rows, merge), images, task lists (nested), text alignment, multicolour highlight, text style and colour, super- and subscript, character count, plus `footnote`, `mathInline`, `mathBlock` (shown as LaTeX) and `mention`, so every node `text/prosemirror` reads loads.
- **The editor** (`RichTextView.tsx`): a toolbar (undo and redo, the paragraph style, bold, italic, underline, strike, super- and subscript, colour and highlight palettes, alignment, the three lists, link, image by address, table with its row, column, merge, header and delete actions, code block, rule, clear formatting), find and replace (`find.ts`, pure: case, whole words, matches never overlapping, each replaced exactly once, last first; marked by `findHighlight.ts`; Ctrl+F or Ctrl+H), the outline of headings, the word count, the status line and the authors' colours; remote cursors and selections are CollaborationCursor's, coloured as presence colours people (`localUser`). Modes: `page` (a centred page-wide column, the workbench's), `pageless` and `compact` (a record form's field, a smaller toolbar). Paragraph styles are named (`styles.ts`: Normal and Heading 1 to 4, overridden by id).
- **The workbench** (`RichTextObject`, kind `richtext`, `RichTextEditor`, `openDocument`): the Volume editor lists Document among the file types it creates and opens a `.doc.json` on double-click; `openMarkdownAt` (citations, `workbench.open`) opens a document file there too. Its subject is `document` with the selection's first top-level block as `node` and its heading as `part`.
- **`doc.richText`** (`ui/renderers/doc/DocRichText.tsx`, metadata in `ui/components`): props `entity`, `id`, `field`, `value` (a doc shown read-only), `mode`, `toolbar`, `outline`, `placeholder`, `minHeight`, `maxHeight`, `disabled`; events `saved {at}`, `linkClicked {href, text}` (not `workbench:` links, which open), `selection {text, blocks, heading}`. `record.fieldEditor` shows the compact editor for a saved record's `richText` field (`RichTextField`); an unsaved record's is still a plain text box.
- **Record rooms** (`records/data` `ContributeCollab`): the `record` document kind also takes a `richText` field; its room holds `{format: 1, doc}` and the writer saves with `record.setRichText`, which commits nothing for the document the record holds.
- **Not built yet**: named styles read from a `docs.styles` setting (overrides are passed in), Title, fonts and sizes from a list, line spacing, paint format, image upload as files of the page (images are by address), cell colour, special characters, KaTeX rendering, citations opening at a block, and the two-user browser walk with a 100-page document (forge's `walks/35b-1.json`).

Tests: `editors/richtext/find.test.ts` and `styles.test.ts` (`yarn test`), `records/data` `TestARichTextFieldIsEditedInARoom`, `ui/components` and `apps/tools`' `TestMetadata` for the component.

## Built in forge 35b-2
Forge's part 35b-2 ([forge 035b-2-PageView.md](../../forge/documentation/plans/archive/035b-2-PageView.md)): Google Docs' page view in the rich-text editor's `page` mode, built on the MIT core (no paid *Pages* extension).
- **Page setup in the document** (`editors/richtext/pages.ts`, `content.ts`): Letter, A4, Legal or a custom size in points, portrait or landscape, margins, a page colour, a different first page, and *pageless*. The file holds it in the doc node's attrs (`doc.attrs.page`, only what differs from Letter with 1-inch margins), with each header and footer as a small document of its own (`doc.attrs.header`, `footer`, `firstHeader`, `firstFooter`). y-prosemirror syncs no attrs of the doc node, so the room keeps them beside the body in the same `Y.Doc`: the Y.Map `page` (a key per field, so two people changing different fields both keep theirs) and a `Y.XmlFragment` per header and footer; the writer seeds them from the file and saves them back. `text/prosemirror` never reads attrs, so the derived Markdown and plain text ignore them.
- **Pagination** (`pagination.ts`, the `Pagination` extension): a plugin measures the rendered top-level blocks (their tops, leaving out its own widgets) and a table's rows, places them with `paginate` (pure, tested), and draws each page gap as decorations: the empty foot of the page, its footnotes, its footer, the band between pages and the next page's header; a table split between rows gets the gap as padding on the split row with its header rows drawn again above it. Rules: a block that does not fit starts a page, a heading keeps with what follows it (unless the two could never share a page), a block's footnotes go on its page (so a block whose footnote does not fit moves on), page and section breaks start a page, and a block taller than a page runs past it. Nothing enters the document or the room. It lays out again after a change, a resize, an image load, a page setup or header change, and stops when the layout no longer changes.
- **Nodes** (`pageNodes.ts`): `pageBreak` (Ctrl+Enter) and `sectionBreak` (both a rule in Markdown; every section has the document's setup until sections get their own), `tableOfContents` (rebuilt from the headings on every change, each with its page in page view, a click going to the heading; left out of Markdown), `pageNumber` (`kind` `page` or `pages`, the field of headers and footers; left out of Markdown), and indents (`indentLeft`, `indentRight`, `indentFirst` in points on paragraphs and headings, `setIndents`).
- **Footnotes** show as their number in document order (the text opens in place while the cursor is in it, a click on the number puts it there) and their text at the foot of the page they fall on; outside page view they are listed at the end.
- **Controls** (`PageView.tsx`): *Page setup* (dialog), *Headers and footers* (a dialog with an editor per header and footer, edited together in its fragment, with *Page number* and *Page count*; a double click on a page's header or footer opens it), the ruler above the page (margins, and handles for the selection's left, first-line and right indents in eighths of an inch), *Print*, and the toolbar's page break, section break, table of contents and footnote. The status line counts pages.
- **Print** (`printDocument`): the page view copied into a frame with the page's style rules (emotion's too, read from the CSS object model), `@page` sized to the paper with no margin, the bands hidden and each page's header starting a printed page (`@media print` in the page's styles), so the browser's print and *Save as PDF* match the screen.
- **Not built yet**: tab stops (CSS has no positioned tab stops), per-section page setup, keep-with-next for lines within a paragraph (a paragraph taller than the rest of a page moves whole), footnote heights measured rather than estimated from their length, a page break inside a table cell, editing a header in place on the page rather than in its dialog, and the PDF comparison of forge's `walks/35b-2.json` (the walk takes screenshots: the `forge` browser tools have no PDF op yet).

Tests: `editors/richtext/pages.test.ts` (`yarn test`: the paginator's rules over fixed heights, page setup and indents), `text/prosemirror` `TestPageViewNodes` (attrs, breaks, table of contents and page numbers in the derived text).

## Built in forge 35c-2
Forge's part 35c-2 ([forge 035c-2-BlockMode.md](../../forge/documentation/plans/archive/035c-2-BlockMode.md)): block mode, the Notion-style mode of the same document model, on the MIT core.
- **One schema, two modes** (iteration question 4): the rich-text editor's `blocks` mode shows the document with block chrome and without page view; `page` mode shows the same blocks as plain content (a toggle always open, a callout as a box). A document's page setup holds `blocks` (`doc.attrs.page.blocks`, the Y.Map `page` in the room): the workbench's document editor opens in block mode when it is set, and the toolbar's mode switch sets it for everyone.
- **Nodes** (`editors/richtext/blockNodes.ts`, in `richTextSchema()`): `toggle` (`open`, `level` for its heading form; a `toggleTitle` then blocks; a chevron node view opens and closes it, a change to the document so everyone sees it), `callout` (`icon`, `color` among `info`, `success`, `warning`, `error`, `neutral`; a click on the icon moves to the next colour), `columns` of two to four `column`s, and the cards `pageLink` (`page`, `title`: opens `workbench:docsPage/<page>`), `fileBlock` (`url`, `name`, `size`) and `embed` (`href`, `title`), whose click goes through the view's `onLink`. `text/prosemirror` derives Markdown: a toggle is a `<details>` element (its heading form a heading with its body), a callout a quote led by its icon, columns their contents in order, the cards links; plain text gives the cards' titles.
- **Slash menu** (`blockOps.ts`, pure, and `BlockChrome.tsx`): `/` at the start of a word opens it at the cursor, filtered as you type (titles starting with the query, then titles or keywords containing it), ↑↓, Enter or Tab, Esc. The built-in items are text, headings 1 to 3, bulleted, numbered and to-do lists, toggle, toggle heading, callout, two and three columns, quote, divider, code and table; an app's items (`items`) follow, one with a built-in id replacing it. An item inserts its `content` (a textblock without content changes the block in place), or with `command` raises `command {id, block}` for the page's handler graph (35c-3's database item).
- **Moving blocks**: a handle beside the block under the pointer drags it, or the selected blocks when it is among them, to the gap the drop line shows; Ctrl+Shift+↑/↓ moves the selected blocks; *+* adds an empty block below with the menu open. Every move is `moveBlocks`, one transaction, so one Yjs transaction and one undo step.
- **`doc.blocks`** (`ui/renderers/doc/DocBlocks.tsx`): `doc.richText` in `blocks` mode with its own metadata (`items`, event `command`); `doc.richText` takes `mode: blocks` too.
- **Not built yet**: the database block (35c-3), making a page link from the menu (an app item calling `docs.page.add`), choosing a callout's icon, uploading into a file block, a hover menu per block (turn into, duplicate, colour), and dragging into or out of columns.

Tests: `editors/richtext/blockOps.test.ts` (`yarn test`: moves of a block and a range, a drag as one undo step with `prosemirror-history`, the selected blocks, the slash query, filtering and an app's items), `text/prosemirror` `TestBlockModeNodes` (each block's derived Markdown and plain text).

## Changed in forge 35b-4

For Docs' version history and smart chips ([Docs.md](Docs.md) › *Built in forge 35b-4*):

- **Who edited a save**: a room notes the users of writable connections whose updates reach it after the seed, and names them on the save's `volumeservice.FileEvent` (`By`), cleared when a save is asked for and kept again when it fails.
- **`collabservice.RestoreDoc`** (Go only) puts a whole document back as a document kind's: through the open room's writer, by an `edit` control with `restore` (the document envelope), which the content's `restore` applies (`CollabContent.restore`; the rich-text content's `restore.ts` diffs it into the fragment and sets the page setup, headers and footers), answering `edited`; with no room open, into the file as a room would save it. A reader is refused (403), something that is not a document 400. Since forge 170j-7 it restores any document kind, not only Volume document files: with no room open it saves through the kind's `Save` (a refusal is 409 `save_refused`), and the *Restore document* node (`collab.restore`) calls it from a graph ([Nexus.md](Nexus.md) › *Changed in forge 170j-7*).
- **The `chip` node** (`chipNode.tsx`, in `baseExtensions`): an inline atom typed with `@` in `RichTextView` (`ChipMenu`, offering `comments.people`, the new `chips` prop and dates); `doc.richText` takes `chips` ([ServerUI.md](ServerUI.md) primitives). `prosemirror` derives it (`Chips.go`): a record as a `workbench:` link, a person as `@name`, a date as its ISO date; its plain text is its label.

## Changed in forge 35d-1

`doc.richText` and the rich-text editor offer *Print or save as PDF* in every mode, not only page mode: pageless and block documents print with the page setup's size and a 0.75 in margin (`printDocument`). It is how a page becomes a PDF ([Docs.md](Docs.md) › *Built in forge 35d-1*).

## Changed in forge 23e-4b

- **Record rooms for text fields** (`records/data` `ContributeCollab`): the `record` document kind also opens a `text` field, kept as plain text and saved by `record.update` as a markdown field's is, for `doc.code` ([ServerUI.md](ServerUI.md#changed-in-forge-23e-4b-code-editor)).

## Changed in forge 170j-9

- **Links in *Live Preview* stay in the workbench** (`editors/markdown/links.ts`): a relative link to another file of the Volume (`../crm.md`, `reference.md#roles`, `.doc.json` too) opens it in its editor, at its top, and a link to a heading of the same file (`#roles`) selects that heading. Where the file is read only a plain click follows any link; where it can be edited, Ctrl or Cmd with it, as before. Any other address opens in a browser tab.
- Test: `editors/markdown/links.test.ts` (`yarn test`).

## Changed in forge 81a-2: the word count

The rich-text editor's status bar always said *0 words*: `characterCount.words()` without a node counts the document of the editor its extensions were first made for, not of the one on the page. `StatusBar` gives it the document it shows.

## Changed in forge 81d-2: pictures

A picture in a rich-text document (`editors/richtext/pictureNode.ts`, `PictureDialog.tsx`) has what it shows (`alt`), a `caption` and a `place`: in the text, `left` or `right` beside it, or on a `page` of its own. The toolbar's *Picture* takes a file, as do pasting and dropping; clicking one edits it. A new one goes after the paragraph the cursor is in and never cuts it. A picture is made smaller in the browser when it is larger than a page needs (`pictures.ts`), and refused when the document would pass its limit. `caption` and `place` are `data-*` attributes in HTML; the derived Markdown gives the caption as a line below.

## Changed in forge 81e-1: who edited
`FileEvent.By` names whoever sent a change since the last save. A room cannot read Yjs updates, so everybody who joined counted: asked for their document, a browser answered with the text it had just been given. Now the room asks after it has sent its log (`sendLog`), the browser answers with an empty update when it has nothing the room lacks (`answerFor`, `services/collab/answer.ts`), and the room leaves that alone (`isEmpty`). What was written while the connection was down still arrives, and counts. Before, everybody who opened a file was among the next save's editors, and an open file nobody had typed in could be refused as `doc_changed`. `TestRestoreDoc` and `answer.test.ts` hold it.

## Changed in forge 170j-11: tables and pictures

- **Tables are drawn as tables** in *Live Preview* and wherever `MarkdownText` shows Markdown (`live/tables.ts`, its text read by `live/tableModel.ts`): inline formatting, links and column alignment, wide ones scrolling on their own. A table is one block decoration from a `StateField`, since CodeMirror takes no block that spans lines from a view plugin. In a file one may edit, a click in a cell shows its Markdown with the cursor there, and leaving it draws the table again. In read-only text nothing shows Markdown any more, a table or a heading.
- What marks text elsewhere works inside a table through two facets, since its cells are not the editor's lines: `tableMarks` (highlights of `doc.markdown` and `MarkdownText`) and `tableCitation` (chat's `[n]`); `tablePos` gives the text position of a selection made in one. A new decoration over read-only Markdown needs the same.
- **Pictures beside the file** (`live/pictures.ts`): a relative address in `![…](…)` is asked of the `picture` option, which says where it is read. `MarkdownEditor` gives the Volume's (`linkedPicture`, `MultiTenant.md` › *Changed in forge 170j-11*), also to *WYSIWYG*; `mui.markdown` a space library's, through its `file` prop. A title in the Markdown is the caption beneath, and a click opens the picture at full size in a tab of its own.
- Tests: `live/tableModel.test.ts`, `links.test.ts`, `ui/renderers/doc/attachments.test.ts`; forge's `walks/170j-11.cjs`.

## Changed in forge 170j-13: links in read-only text

- A link to a heading of the same text (`#the-main-ideas`) scrolls `MarkdownText` there.
- `MarkdownText`'s `start` hears each new text and gives the line it is shown from. `mui.markdown` uses it for a followed link (`ui/renderers/mui/followed.ts`), which waits in the module rather than in the component, since the component may be gone while the next file loads.
- Tests: `ui/renderers/mui/followed.test.ts`; forge's `walks/170j-11.cjs`.

## Changed in forge 97c-2: the words before a press

A room saves a second after the last key, so a button pressed at once read the text as it was before.

- `collabservice.SettleDoc {kind, ref, within}` waits until the document's room holds nothing unsaved, at once when nobody has it open, for `within` (5 s, at most 30) at the longest; `settled` false says somebody still writes. *Settle document* is its node.
- **The last words are kept.** Whoever closes a document sends its last save as they leave. That save is now stored whether or not their connection is still there, and what had arrived when a channel is left is read before it ends.

`TestSettleDoc` holds both.

## Changed in forge 83c-1: a room looks again

A room asks every five seconds whether each person in it may still be there (`keepLooking`, `collabservice/impl/Collaborate.go`). Somebody a document is shared with no more is put out of its room and gets nothing further of it, whatever their browser does. Somebody who may do more or less than when they came is put out too, and their editor opens the room again as they may now. When the answer cannot be had, they stay and it is asked again.

## Changed in forge 83d-1: a room a guest may enter

Rooms are closed to guests, but for a document that implements `collabservice.ForGuests` and whose `Access` lets them in; a record's spreadsheet field does (`records/data`), text fields and files never do. A guest opens it with the live call `collab.openDoc {kind, ref}`, since their session reaches none of the members' routes: a client for guests says `Collab.configure({ guest: true })` once at start. Anything else answers 403 `not_for_guests`. For the same reason `Sheets.configure({ guest: true })` leaves Excel files out of a spreadsheet's menu there; `.csv` files are read and written by the browser itself.

## Changed in forge 099-160: the rich-text toolbar stays in view
The toolbar, and the find bar under it, are pinned (`position: sticky`) to the top of whatever scrolls the text, which in Story Desk is the page round the editor. Nothing between them and that scroller may have an `overflow` of its own (`scrolls: false`, [ServerUI.md](ServerUI.md)). On a phone the toolbar is one row, swiped sideways, its buttons 44 px. While text runs under the bar, the caret is kept clear of it: ProseMirror's `scrollMargin` and `scrollThreshold` count the bar's height, and an arrow key's move, which the browser scrolls itself, is followed by the editor's own `scrollIntoView`. Another person's typing never moves the page. Forge's walk `documentation/walks/099-160.cjs`.

## Changed in forge 099-175: a document opens at its current text
- **What a room sends somebody who joins is applied as one change.** The room keeps its edits one by one and sends them all. `CollabProvider` applied each as it came and called the document synced at the first, so the editor drew every edit in turn: 440 texts and 12.8 seconds for a long page with 400 edits behind it. It now holds them (`held`) until the room asks for the browser's own document, which the room does once it has sent everything, and applies them in one transaction (`collab/applyTogether.ts`). Every editor of a room has it: Markdown, `doc.markdown`, `doc.richText` (Docs, Story Desk), code and spreadsheets.
- **`onSynced` means this browser has the whole document.** A `compact` or an `edit` that comes before is answered afterwards (`CollabSession.askedEarly`), since an answer made from part of the document would lose the rest.
- **The room's log is put together reliably.** An edit that arrives while the writer is compacting stays in the log after its answer (`compactUpTo`), and a new writer is asked again when the one before it left the asking open; before, such a room's log only grew.
- Tests: `collab/applyTogether.test.ts`, `collabservice/impl` `TestCompactionKeepsWhatCameMeanwhile` and `TestANewWriterIsAskedToCompact`, and forge's walk `documentation/walks/099-175.cjs`.

## Changed in forge 099-174: Ctrl-click goes where a link leads
`editors/richtext/followLink.ts` follows a link for every view that draws a document (`RichTextView`, the read-only document of `doc.richText`, the Markdown editor's *WYSIWYG*): `#opening-hours` brings that heading of the same document into view, with the cursor in it where it is typed in; `onLink` hears any other address first; the rest opens in a tab of its own, `acme.com` as a web page. A link that leads nowhere says so. An anchor is a heading's words as GitHub and Hugo write them, `-1` after a repeated one (`headingAnchors`, `headingAt` in `editors/markdown/links.ts`), for top-level headings. Where somebody types, it takes Ctrl or ⌘, and a pointer resting on a link says so (`LinkHint.tsx`). The toolbar's *Link* offers the headings and, with nothing selected, writes the link where the cursor is. In *Live Preview*, Ctrl-click also follows the address under the pointer on a line that shows its Markdown, and one written out. Forge's walk `documentation/walks/099-174.cjs`.
