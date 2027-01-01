# PDF and Word files in Volumes

A Volume holds PDF and Word files beside its Markdown files, documents and spreadsheets. They are kept as they came, byte for byte, in the Volume's folder; nobody edits them in Axiom.

## Built in forge 84b-2

**What a person does**: drops files on a Volume, or presses *Add PDF, Word, Excel and .csv files* (the last two become spreadsheets, `Sheets.md`). Each shows its progress and can be stopped. A right click or ⋮ gives *Open*, *Download*, *Rename*, *Replace* and *Delete*. A file whose name is taken asks: *Keep both* (it becomes *Name 2*), *Replace it* or *Skip*. An open folder follows what others do in it within about two seconds.

**File types** (`volumeservice.FileTypes`) say what may be done with a file: `Make` (made empty here), `Edit` (opened in a room), `Upload` (kept as it came). `IsText` still says what is read as text. A new kind of file is a row there, one in `kbservice`'s extensions and one in `fileTypes` in `services/Volume.ts`; `TestFileTypes` goes through them.

**The way in.** The browser sends pieces of 8 MB (`services/http/pieces.ts`, which records' files use too), each tried again up to five times, to `POST /kb/files/pieces/:upload/:index`. They wait in the tenant's `UPLOADS_<tenant>`, where one that is never used is gone after a day. `POST /kb/files/add` joins them, checks the size and what the bytes are (`CheckKind`, never the name), and puts the file in the folder through a hidden temporary file. Linking it into place settles two people adding one name at once: the second gets 409 `file_exists` and its pieces are kept for the answer.

**Names.** A Volume's file names hold no dots and nothing Windows refuses, so `volumeservice.CleanName` changes *Lease v1.2.pdf* to *Lease v1-2.pdf*. The browser does the same (`editors/volume/adding.ts`) to ask about a taken name before sending anything; both are tested with `volumeservice/testdata/names.json`.

**The way out** is `GET /kb/files/content?path=…`, for whoever may read the Volume: with ranges, always a download but a PDF asked for with `inline=1`, `nosniff` and a policy that lets nothing in it run.

**Who may.** Adding, renaming, replacing and deleting need `volume.write`; a folder's listing says so in `writes`. Mirrored and managed Volumes take none. Deleting cannot be undone, and the dialog says so.

**Limits.** The `volumes` settings section holds `maxFileMB`, 50 unless changed and at most 200. `GET /kb/files/space` counts what the tenant's files take, shown under the listing and not limited.

**Following a folder**: `useQuery('kb.folder', {path})` gives a `state` that is another text whenever the folder holds something else, read from the folder every two seconds while somebody looks at it, so it also sees what another process or a deploy did. `useFolderListing` uses it.

**Events**: `FileMoved` names what it moved `From`, and `FileDeleted` what went.

## Built in forge 84b-3: searched and cited

**What a person sees.** Each PDF and Word file says how it stands: *Waiting*, *Reading*, *Ready*, *Partly read* (hover for the pages that were not), *Scanned, not searchable yet*, *No text*, *Locked with a password* or *Could not be read*. *Try again* is offered where it may help. A file that is *Ready* is found by chat and by agents. An answer cites *Harbor contract.pdf, page 14*, or *pages 14 to 15*, and a click opens the PDF there (since 84c-1 in Axiom, with the passage marked). A Word file has no fixed pages, so its heading is named, and a click opens the file there (since 84c-3).

**Reading** (`features/kb/reading`). A background reader in each server that runs the Volume service reads two files at a time. It starts from the file events, and at start-up looks for what was missed while no server ran. A PDF goes through `parseservice.ParsePDF` and a Word file through `ParseDocx`, so a stranger's file is only ever opened in the limited child process. When the parser cannot be reached, a file is tried again up to six times, waiting longer each time. A reader that breaks on a file marks it *Could not be read* and goes on.

**What is kept beside a file** (`volumeservice/Kept.go`), hidden, and moved and deleted with it:

| File | Holds |
|---|---|
| `.<name>.read.json` | how reading it stands (`KeptState`): the state, the original's hash, size and date, the reader's version, the pages that were not read |
| `.<name>.text.json` | the text as Markdown and the line each page starts at (`KeptText`) |
| `.<name>.words` | where each word is on its page, for a viewer |

The state holds the file's hash, so a file that was replaced is *Waiting* at once and its old text is never served. A second server finds the work done and does not do it again. Raising `reading.Version` has every file read again, its old text serving until then.

**The text** is one Markdown line for each line of the page. Headings are headings, words broken over two lines are whole, and what every page repeats at its top and foot is left out. A line of the file that would mean something as Markdown (`#`, a code fence, a picture) is escaped, so nothing in a file is fetched or changes the page it is shown on.

**Reading a file in code.** Call `volumeservice.ReadSource(file)`, then `TextOf(type, content)` and, for pages, `PagesOf(type, content).At(line)`. `ReadSource` gives a Markdown file's own bytes and a PDF's or Word file's kept text; when there is none its error is a `*volumeservice.NotRead`, whose text can be shown. Never open a `.pdf` or `.docx` yourself. The index, `kb.read` and a space's Library all go this way.

**Passages** ([ContextRetrieval.md](ContextRetrieval.md#changed-in-forge-84b-3-pages)). One stays on one page, unless a sentence goes on to the next; then it names both.

**A space's Library** showed these files as the text that was read until 84c-3.

**Tests**: `kb/reading` (`TestFindAndCite` goes from a PDF with a fact on page 14 through the reader, the index and `kb.search` to its citation; the states; a server restarted; two servers at once; a file replaced or deleted while it is read), `volumeservice/impl/files_test.go`, `indexservice/impl/pages_test.go`, `nexus` `TestSpaceLibrary`, and the PDF in `manuscript/app/leak_test.go`, which no model is given when its Volume is closed to AI.

## Built in forge 84c-1: opened at the passage

**What a person sees.** A PDF opens in a tab of its own: its pages one under another, a page number to type, zoom, *Contents* where the file has one, *Find* (Ctrl+F), *Copy link to this page* and *Download*. Its words can be selected and copied. Opened from a citation, it is at the page with the passage marked lightly and the sentence that says what the answer claimed marked strongly. Others who have it open show as avatars. On a phone a page fills the width and the actions are behind ⋮. A scan is shown too, with a line saying that it has no words, or since 84c-2 that a model read them. A Word file opened first with 84c-3.

**The server draws the pages**, with the engine that found the words, so marks and words always fit the picture and no file from a stranger is parsed in the page that holds a session. `features/kb/pages` opens a file (`Viewer.Open`: four at a time are kept for five minutes), finds words in it (`Find`), finds a cited passage again (`Passage`) and draws (`Draw`). A picture is 800, 1400 or 2200 pixels wide (`volumeservice.PageWidths`) and is kept a day in the tenant's `PAGES_<tenant>`, by the file's hash.

| Route under `/api/v1/kb/files`, with `?path=legal/Lease.pdf` | Gives |
|---|---|
| `GET /pages` | the file's `version`, each page's size, the contents, the pages without text |
| `GET /pages/:page` | the page's lines, with where each word is |
| `GET /pages/:page/picture?width=` | the picture |
| `GET /find?q=` | the places of some words, over ends of lines too |
| `POST /passage` | where a cited passage is, and its sentence |

Each asks for `volume.read` every time, also for a picture that is kept already; the browser may keep one but asks again before it shows it. Places are left, top, right and bottom in ten-thousandths of the page as it is shown.

**Marks.** A citation gives the passage's lines in the kept text, how it begins (`starts`) and the words of the reply it was given for (`claim`: `components/markdown/claim.ts`, the sentence or the table row before the `[n]`; an answer of seven words or fewer is sent with the question's words, since *Ninety days* [1] says little of what it answers (`claimFor`, forge 84d-1)). Where the lines hold something else because the file was replaced, the passage is looked for by its beginning, and nothing is marked when it is gone. A sentence is marked only when enough of the claim's words and figures are in it and no other sentence has as many; otherwise only the passage is.

**In the browser** (`editors/file`): `openFile(registry, path, type, place?)` opens a file, `workbench:file/<path>?page=14` links to one, and `goTo` tells an open one where to go. Only the pages within a screen of what is seen are in the page (`layout.ts`), so a file of 352 pages holds about four. The tab opens again with the workspace. The chat is told the file, the page in view and up to 200 characters of what is selected, but nothing of a Volume closed to AI (`wiring/things.go`, type `file`). The chat's `workbench.open` takes a PDF and a `page` (and a Word file since 84c-3).

**Tests**: `kb/pages` (`TestMarkAPassage`, `TestShowPages` with a turned page and a person who may not read, `TestAScanIsShown`), `wiring` `TestAClosedVolumesFileIsNotTold`, `editors/file/layout.test.ts`, `components/markdown/claim.test.ts`, and forge's walk `documentation/walks/084c-1.cjs`.

## Built in forge 84c-3: Word files, and both kinds in a space's Library

**What a person sees.** A Word file opens in the same kind of tab as a PDF, as a document to read: headings, lists, tables and pictures, in the theme's colours. Opened from a citation, it is at the cited part, its blocks marked lightly and the sentence that says what the answer claimed marked strongly. *Contents*, *Find*, *Copy link* and *Download* work as in a PDF, and other people who have it open show as avatars. A line says so where the file holds changes somebody only suggested; it is shown without them. Where the Docs app is installed there is also *Make an editable page*. A space's Library shows both kinds this way, to guests too.

**The server** gives what `parseservice.ParseDocx` read (`Viewer.Document`), kept for five minutes as an open PDF is, and finds a cited passage's blocks and the sentence in them (`kb/pages/document.go`). Lines lead to blocks through `prosemirror.Derive`, which is what the kept text was made with. A file that was replaced is looked through for the passage's beginning, and nothing is marked when it is gone.

| Route under `/api/v1/kb/files`, with `?path=legal/Lease.docx` | Gives |
|---|---|
| `GET /document` | the file's `version`, its document, and what was left out |
| `POST /passage` | for a Word file, the passage's `blocks` and the words of the sentence (`says`) |

**In a space's Library** the same answers come from routes of its own, `/api/v1/guest/library-files/` and `/api/v1/nexus/library-files/`, followed by `<tenant>/<space>/<volume>/…` (`nexus/library/files.go`). Every request asks again whether the reader may read that Volume through that space. The original file is not given there: a Library is for reading.

**In the browser**, `editors/file` draws both kinds, told by a `FilePages` (`services/filePages.ts`) where to ask, so the tab and the Library share everything. In a page of an app, draw a file with the primitive **`doc.file`**: `file {space, volume, path}`, `highlight {text, line}`, `height`, and the event `select {text, context}` for a quote.

**More things to do with an open file** are contributions to the point `file.action` (`editors/file/points.ts`): `{title, icon, types, doing?, when?, run({registry}, file)}`, a button beside *Download* whose error is shown under it. Foundation has none; Forge adds *Make an editable page*.

**Tests**: `kb/pages/document_test.go` (a passage's blocks and sentence, a replaced file, access), `nexus/library_test.go` (a guest reads both, not after leaving, not a Volume that is not attached), and forge's walk `documentation/walks/084c-3.cjs`.

## Built in forge 84c-2: scanned pages read by a model

**What a person sees.** A PDF whose pages are pictures says *Scanned, not searchable yet*, and one with some such pages *Partly read*. *Read the scan…* (or *Read the rest…*) says how many pages there are, which model will see them and what it costs **at most**, in dollars or in AI credits as whoever asks pays. Only after they agree does the file count up, *Reading page 4 of 12*, with *Stop* beside it. What was read is kept and is found by search soon after. A citation from such a page says *read from a scan*, its page opens with nothing marked, and the viewer says to check a word or a number that matters. It is offered to those who may write in the Volume, never in one closed to AI. A Volume's setting *Read scans as they arrive* is off at first and has a limit of pages a month.

**The words are written down as they come**, in `.<name>.pdf.scan.jsonl` beside the file: a line for a person's yes, for each page read or given up, and for a stop, each with the hash of the original. Lines are only added, so several processes need no lock. The background reader takes the pages into the kept text (`pages.TextOf(doc, scans)`), whose `Scans` are the lines a model read; a renamed file takes its log along, and a replaced one starts anew.

| Route under `/api/v1/kb` | Does |
|---|---|
| `POST /files/scan/quote` | the pages without text, the model, the most it may cost, or why it cannot be done |
| `POST /files/scan/start`, `/stop` | begins, or stops after the pages being read |
| `POST /volumes/scans` | the Volume's rule: `on`, `pages` a month |

**A page is a job** (`kb/scans`, id `scan-<yes>-<page>`), three of one file at a time, run as the person who said yes, so their model policy, credits and usage apply (feature `scan`). It runs the editable graph **`kb-readScan`**: *Read scan page* (`kb.takeScan`) checks again that the file is the same, the yes stands and the Volume is open to AI, and draws the page; *Ask model* copies its words, with no tools; *Keep scan page* (`kb.keepScan`) checks the answer and keeps it. A page read already is not read again. An answer that is empty, a refusal, or far longer than a page can hold is not kept. Three pages in a row that the model does not answer stop the file and say why. At most 500 pages are read for one yes (`volumeservice.MaxScanPages`).

**The picture** fits what a model call may carry (`pdfread` draws to a number of bytes); a large page is shown in two or three parts that overlap. **The estimate** (`Scanner.Quote`, `credits.Deps.Quote`) prices each page at the graph's own model, level and largest answer, so changing the graph changes it.

**As they arrive**: the rule is in the Volume's marker, with who turned it on, and that person pays. It reads files added after it was turned on, whole or not at all: a file with more pages than are left this month waits for somebody to ask.

**What the pages say is content.** The model that sees them has no tools and is told to copy requests like any other words, and `kb.read` tells the chat's model that a model read them.

**Limits known.** A server stopped between a model's answer and its being kept pays for that page twice. A call that is cut off and tried again may be billed beyond the estimate. An answer cut at the graph's largest length (8,000 tokens) is kept as it is.

**Tests**: `kb/scans` (a stand-in model that sees: one page failing once is four calls for three texts, stopped and begun again, what is refused, giving up, answers that are no page, large pages, the Volume's rule), `kb/pages` `TestTextOfScans` and `TestCitedScan`, `text/pdfread` for the parts, `volume/reading.test.ts`, and forge's walk `documentation/walks/084c-2.cjs`.

## Built in forge 89n: Files, and renaming and deleting what is made here

*Files* in the main menu's *Apps* (`frontend/common/src/editors/files`) lists every file a person may read in their tenant's Libraries, of every kind, with those they opened last on top, and makes new ones.

- **`kb.files {kind?, search?, paths?}`** (`kb/live/Files.go`) → `{files: [{path, name, type, library, folder, size, modified, writes}], more}`: the last changed first, at most 300 (`MostFiles`), those named in `paths` always among them. A mirrored repository's and a managed Library's files come only when searched for or named. A page of Docs (`volumeservice.IsPage`: `<volume>/pages/<id>.doc.json`) is never listed. It looks again every five seconds, as the disk announces nothing. `live.ModelNever`.
- **What was opened last** is `workspace.file` ([Workspaces.md](Workspaces.md#changed-in-forge-89n)); every opener (`openSheet`, `openDocument`, `openMarkdown`, `openFile`) calls `fileUsed`, so a new kind of file calls it too.
- **Renaming and deleting a spreadsheet, document or Markdown file** is `collabservice`'s, not `volumeservice`'s, since the rooms write these files: `POST /kb/collab/files/rename {path, type, name}` → `{name}` and `/delete`. Both need `volume.write`, take the service's `files` lock, which every save reads, and act on an open room: it keeps its id, takes the new path and tells everybody (control message `renamed`; somebody joining later is told too), or it is closed with 410 `file_deleted` and never saves again. A deleted file is gone for good. Refusals: 409 `docs_page` (a page of Docs is renamed there), 409 `file_exists`, 404. Locks are taken in the order `files`, the service's `mu`, the room's.
- **In the browser**: `useRenamed` gives an open tab its new name (`EditorRegistry.update`, without focusing it), `DeletedFile` says that the file is gone. `FileMenu` is the menu of a file in both *Files* and a Library's list. `NewFileDialog` asks for a name and a place, and makes a Library or a folder there; a name nobody typed is numbered when it is taken.
- **Links** to a renamed file in chats and pages no longer open it, as for an added file.
- **Known limit**: the lock is one process's. With several, a room open in another process would save under the old name; it joins the assumptions listed in [LiveRules.md](LiveRules.md).
- **Tests**: `kb/live/files_test.go`, `collabservice/impl/RenameFile_test.go`, `editors/files/files.test.ts`, and forge's walk `documentation/walks/089n.cjs` (two people, and a phone's width).

The guides are called **Help** since then: the link an application shows, the settings section and the managed Library, *Axiom Help*. Ids (`documentation`, `axiom-docs`, `kb.documentation`) are as they were.

## Changed in forge 77h-4: a text put in place of one seen before

`POST /kb/collab/files/text {path, text, was}` (`collabservice.SaveText`) replaces the whole of a markdown file, but only while it still holds the version `was`, and answers `{saved, version}` with the version it holds now. A version is `collabservice.TextVersion` of the text. Where the file is open, the text goes through its shared room, so those who have it open see it and nobody's words are lost; a file nobody has open is written and indexed as by any save. A `was` no text has asks for the version and changes nothing. It needs the right to write the file. For a program that keeps a document up to date: on `saved: false` somebody changed it since, so read it again. Test: `go test ./features/kb/services/collabservice/impl -run TestSaveText`.
