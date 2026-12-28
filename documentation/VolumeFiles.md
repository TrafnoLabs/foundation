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

They are not searched or read by the chat yet: `kb.read`, the index and a space's Library leave them out (forge 84b-3).
