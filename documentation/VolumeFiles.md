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

**What a person sees.** Each PDF and Word file says how it stands: *Waiting*, *Reading*, *Ready*, *Partly read* (hover for the pages that were not), *Scanned, not searchable yet*, *No text*, *Locked with a password* or *Could not be read*. *Try again* is offered where it may help. A file that is *Ready* is found by chat and by agents. An answer cites *Harbor contract.pdf, page 14*, or *pages 14 to 15*, and a click opens the PDF there in the browser's viewer. A Word file has no fixed pages, so its heading is named, and a click downloads it.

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

**A space's Library** shows these files as the text that was read, to guests too.

**Tests**: `kb/reading` (`TestFindAndCite` goes from a PDF with a fact on page 14 through the reader, the index and `kb.search` to its citation; the states; a server restarted; two servers at once; a file replaced or deleted while it is read), `volumeservice/impl/files_test.go`, `indexservice/impl/pages_test.go`, `nexus` `TestSpaceLibrary`, and the PDF in `manuscript/app/leak_test.go`, which no model is given when its Volume is closed to AI.
