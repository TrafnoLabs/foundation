# Manuscript: books, series and scenes

The `manuscript` library app (`backend/features/manuscript`, forge 81a-1) is the writing app for books: novels, story collections and series. It requires `docs`, and uses `people` when it is installed (a person's time zone). Forge's starter seeds it after both; Forge holds its pages. Its nodes are registered from `wiring/manuscript.go`.

## Built in forge 81a-1

Built 2026-12-26.

### A book is a Docs page

A book's parts, chapters and scenes are the pages under it, in Docs' own order. **Nothing about their order, nesting, titles or text is kept a second time.** The app keeps only what Docs does not know, in records with the pages' own ids. A series is a page with books under it, and carries the writing project (`docsProject`), so its books share a voice and reference pages; a book in no series has its own.

| Type | What it holds | Written by |
|---|---|---|
| `msSeries` | `genre`, `synopsis` | `manuscript.series.set` |
| `msBook` | `kind` (novel, novella, stories, other), `genre`, `author` as printed, `number` in the series, `settled` (the book the others are held to), `storyNumber` (when it happens in the series' story: a prequel's is not its number), `synopsis`, `status`, `target`, `due`, `cover` | `manuscript.book.set` |
| `msSection` | `book`, `kind` (part, chapter, scene, matter), `synopsis`, `status` (idea, drafted, revised, done), `pov`, `place`, `storyTime` in words, `storyRank` (order in the story, scoped by book), `target`, `export` (printed or left out), `splitFrom` and `seam` (from a split), `carried` (words a merge brought, not counted as written) | `manuscript.section.set`, `.place` |
| `msDay` | the words a person added to a book on a date in their own zone: `user`, `book`, `date`, `words`, and `seen`, the changes already counted. Id `<user>_<book>_<date>` | `manuscript.day.credit`, from the app only |

The first three also carry `volume`, `scope` (the page's id and its ancestors) and `trashed`, copied from the page for the access rules. Each type lists its commands in `access.commands`, so `record.*` changes none of them.

**Access is Docs' access to the page.** Whoever may read the page, by its Volume or by a page role on it or above it, reads what is said about it; whoever may change it may say it. The app grants nothing of its own: the *Writer* role is held by every member and reaches only what Docs already shows them.

### Reading a book

- `manuscript.outline {book}`: the book in reading order, each section with its depth, kind, number, words, total and whether it is printed. Null for someone who may not read it.
- `manuscript.books {volume?}`: series and books with their counts.
- `manuscript.days {book?, from?, to?}`: the caller's own words each day.

Totals are never stored. The *Book outlines* node (`manuscript.outline`, over `manuscript.Outlines`) works them out from the pages and sections. A section left out of the printed book takes everything under it with it; its words are counted under `outside`.

### Making and changing

| Tool | What it does |
|---|---|
| `manuscript.createSeries`, `createBook`, `createSection` | Make the page through Docs, then say what it is |
| `manuscript.splitSection {page, block, offset?, before?, title?}` | What follows the place becomes a page right after it, with its comments. Refused when `before` is not the text there |
| `manuscript.mergeSection {page}` | The next page's text, comments and synopsis go into this one, and the next one goes to the trash |

A split makes the new page before it cuts the old one, and a merge joins before it trashes, so **a step that fails halfway leaves text twice, never lost**. Both keep a version of what they change first. Splitting then merging gives the document back exactly: the cut keeps a `seam`, the text on both sides, and the two halves of a paragraph become one again only while the text still meets there. A page with pages under it is neither split nor merged. Both are refused while someone's typing in the page is not saved yet.

### Kept in step by the app

- **`onPage`** (a `docsPage` created, updated or deleted): a page added, moved, trashed or restored in Docs under a book gets or keeps its section, by sending `manuscript.section.set` with no arguments. A page moved out of every book keeps what was said about it. A page deleted for good loses its records.
- **`onBook`**: a page that becomes a book gives every page already under it a section. The first level are chapters, those under them scenes; under a part, chapters.
- **Words**: Docs' save puts `words` and `savedBy` on the page in one change. `onPage` credits the words added to those who edited, shared between them when there were several, on the date it is in each one's zone (`people` profile; UTC without one). Words taken out count for nothing. Each change is counted once, by its sequence. A merge's words are not counted.

### Not covered

- Putting an older version of a page back counts the words it has more than the page had.
- A page cannot stop being a book.
- Two people's edits in one save are shared evenly, not told apart.

### Tests

`go test ./features/manuscript/...` runs the app over Docs and People installed in a tenant: `TestBookTree`, `TestPagesBecomeABook`, `TestStoryOrder`, `TestSplitAndMerge`, `TestDays`, `TestAccessIsDocs`, `TestManyScenesMoved` (120 scenes moved by two people at once; the outline equals Docs' tree), `TestDocument`, and `TestOutlines` for the counting.
