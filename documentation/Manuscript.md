# Manuscript: books, series and scenes

The `manuscript` library app (`backend/features/manuscript`, forge 81a-1), called **Story Desk** wherever people see it (forge 81e-2; its ids stay `manuscript`), is the writing app for books: novels, story collections and series. It requires `docs`, and uses `people` when it is installed (a person's time zone). Forge's starter seeds it after both; Forge holds its pages. Its nodes are registered from `wiring/manuscript.go`.

## Built in forge 81a-1

Built 2026-12-26.

### A book is a Docs page

A book's parts, chapters and scenes are the pages under it, in Docs' own order. **Nothing about their order, nesting, titles or text is kept a second time.** The app keeps only what Docs does not know, in records with the pages' own ids. A series is a page with books under it, and carries the writing project (`docsProject`), so its books share a voice and reference pages; a book in no series has its own.

| Type | What it holds | Written by |
|---|---|---|
| `msSeries` | `genre`, `synopsis` | `manuscript.series.set` |
| `msBook` | `kind` (novel, novella, stories), `genre`, `author` as printed, `number` in the series, `settled` (the book the others are held to), `storyNumber` (when it happens in the series' story: a prequel's is not its number), `synopsis`, `status`, `target`, `due`, `cover` | `manuscript.book.set` |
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

## Built in forge 81a-3: bringing books in

Built 2026-12-26. Files a person already wrote in become books: read, laid out by rules, looked over by their author, and only then made. Its pages are Forge's and come with the app's.

### From files to a layout

`manuscript.startImport {files | pages, volume | series | volume and seriesTitle}` keeps an `msImport` record and enqueues its reading. Files are `.docx`, `.md`, `.txt` or a `.zip` of them, uploaded by the caller; pages are Docs pages. Reading (*Read manuscript files*, `manuscript.readFiles`, over `manuscript/imports`) gives each file's document, which is kept as a file of its own beside the original, since a record is small and a book is not. A file that cannot be read is named in `left` with why, and never stops the others. At most 300 files.

**The layout** (`manuscript/layout`) says which books come of it: `{books: [{title, sections: [{kind, title, file, from, to, head, words, start}]}], out: [{file, from, to, words, why}], rules}`. It holds paragraph numbers, never text, so whoever changes one, a person or a model, can put a break in the wrong place but cannot change a word. `layout.Check` refuses one that leaves a paragraph without a place or uses one twice.

`layout.Guess` proposes the first one, with no model:

- **Files**: in the order of the numbers in their names (*2* before *10*). A file that is a whole book is one; else a folder's files are one book together, its subfolders parts or chapters. Files named as notes, outlines, backups and the like, empty files and second copies are left out, with why.
- **Chapters** in a file: headings; else lines such as *Chapter Twelve*; else a number alone on a line; else page breaks.
- **Scenes**: `* * *`, `#`, a rule, or else a wider gap.
- `rules` says for each file which of these was used.

### Looking it over, and making it

| Tool, query or command | What it does |
|---|---|
| `manuscript.import {import}`, `manuscript.imports` | The caller's own import, live, and all of theirs. `state` is `reading`, `ready`, `making`, `done` or `failed` |
| `manuscript.changeImport {import, layout?, volume?, series?, seriesTitle?}` | Checked before it is kept. Refused once the books were begun |
| `manuscript.makeImport {import}` | Makes the books. After a failure it goes on where it stopped |
| `manuscript.import.discard` | Forgets the import; its books stay |

Making runs as the person, 40 pages a job (`msmake-<import>-<run>-<from>`), one job of an import at a time. **Every page's id is worked out from the import and the page's place in the layout**, so a job that runs again finds what it already made: `docs.CreatePageFile` takes a file that is there with the same bytes as its own, and refuses one with others. Word comments go on the page their quoted text is on, with their author's name; tracked changes stay as suggestions, and a heading that holds more than text keeps all of it in the page. Words brought in are not counted as written that day. When it ends, its person is notified with a link to the first book.

A page of Docs that is brought in stays as it is: the book is made beside it.

### Changing a layout one step at a time

A page of the app never sends a layout back whole: *Edit import layout* (`manuscript.editLayout`) makes one change to the layout it is given: `title`, `kind`, `join` (with the section above), `up`, `down`, `out`, `back`, or `book` (a book's title). The pure `layout.Edit` behind it keeps every paragraph in one place, so what it gives always passes `layout.Check`. Its `file` and `from` pins name where the section began as the person saw it; when something else is there now, the change is refused in words and nothing moves. The notification and the import open the book itself, through `workbench:msBook/<id>`.

### The parse service

`parseservice.ParseText` reads a plain text or Markdown file (UTF-8, UTF-16 or Windows-1252), and `ParseArchive` the files of a zip through `features/text/archive`, whose child process (`archive.ChildRequested`, called first in `cli/main.go`) is ended when it passes its time or memory. The names, sizes and number of files the child gives are checked again by the server.

### Not covered

- Scrivener projects, `.rtf` and `.odt`: they are named in `left`.
- Discarding an import keeps the files that were given.
- A layout over 400 KB is refused.

### Tests

`TestOneFile` and `TestFolders` in `manuscript/layout` lay out 17 invented manuscripts in different styles, every word accounted for. `TestBringSeriesIn` brings in a zip of two books, notes, a picture and a broken file, and compares every word of 60 scenes with the file; `TestImportGoesOn` runs a job twice; `TestGraphsAreAsImported` fails when a graph of the app is not written exactly as an import writes it, since the starter would then publish the app again at every start; `TestImportRefusals` has the broken file, another person's upload and a page as the source.

## Built in forge 81a-4: a folder of an online drive

Built 2026-12-26. An import may start from the link of a folder in a person's Google Drive. It is looked into first; what they choose is copied and then read exactly as uploaded files are ([81a-3](#built-in-forge-81a-3-bringing-books-in)).

| Tool or command | What it does |
|---|---|
| `manuscript.startImport {drive: {connection, link}, …}` | Keeps the import as `listing` and enqueues `manuscript-importList`. The connection is one of `docs.drive@1` the caller may use |
| `manuscript.takeImportFiles {import, files}` (`manuscript.import.take`) | The ids to take, at most 300. The import is then `fetching`, and `reading` once they are here |

- **States**: `listing`, `choosing`, `fetching`, then `reading` and the rest as before. `manuscript.import` gives `drive: {name, link, more, files: [{id, name, folder, kind, size, modified, why}], taken, copied}`, where `why` says why a file cannot be a book (a picture, a sheet, over 32 MB).
- **Looking in** (`manuscript-importList`) copies nothing. The import takes the folder's name unless it was given one. What the drive refuses (a folder the account may not open, a sign-in that lapsed) ends it as `failed`, in words; a busy drive is tried again.
- **Copying** (`manuscript-importFetch`) runs as the person, ten files a job, one job after the other (`msfetch-<import>-<run>-<position>`). The position comes from what the record says was copied, so a job that runs again copies only the ten that were not finished. A file the drive will not give goes in `left` with why. When the drive stays busy the import fails and the files can be taken again.
- Nothing in the drive is ever changed, and nothing is kept in step with it: it is an import, not a sync.
- **Looking again** (`manuscript.import.again`, forge 099-155): an import that failed before it saw its folder, such as at a sign-in that may not read the drive, looks again as the same import. The `import` query gives `drive.connection`, so that its page can offer that connection's sign-in.

**Tests**: `TestBringDriveFolderIn` (27 things over several pages, a shortcut that points back at the top, Google documents beside Markdown files, one file refused and one rate limited, every word compared) and `TestDriveFolderRefusals`, against `drivetest`.

## Built in forge 81a-5: the import helper

Built 2026-12-26. An agent that works out how the files of an import make books: which files are which book, their order, where chapters begin, and what is notes or an older draft. It proposes into the same layout the author looks over; nothing is made by it.

| Tool or command | What it does |
|---|---|
| `manuscript.helpImport {import, ask?, stop?, back?}` (`manuscript.import.help`) | Starts it on an import that is `ready`, with what the author says or answers in `ask`; `stop` ends it; `back` puts back the layout there was before it |
| `manuscript.readImport {import, file, from, to}` | Numbered paragraphs of one file, at most 6000 characters a call |
| `manuscript.checkImportPlan {import, plan}` | The books a plan would make, or every problem in it. Keeps nothing |

- **It never holds the text.** The model gives a *plan* (`layout.Plan`): files by id, what each is, and breaks by paragraph number. `layout.Arrange` cuts the files by it and refuses a file left out, placed twice or unknown, and a break outside its file, naming each, so the agent mends it. A wrong plan can put a break in the wrong place; it cannot lose, repeat or change a word.
- **The rules go first.** `layout.Guess` now also says what it could not settle (`layout.unsure`): files that say much the same (`FindAlike`, runs of six words in common), files with nothing to order them by, a long file with no chapters found, books with no order between them. The helper starts only when a person asks for it, since that is when their text goes to a model.
- **It reads little** (*Look at import*, `manuscript.lookImport`): names, folders, dates, sizes, what the rules found and a first and last line of each file, at most 60,000 characters for any number of files, with less of each as there are more. The rest it asks for a passage at a time.
- **The run** is the keyed job `mshelp-<import>-<run>` on the graph `manuscript-importHelp`, as the person; the agent is `manuscript-importHelper`, whose prompt is in the graph and may be edited. Its tools are the two reading ones. The files' words reach it inside `<files>` as data.
- **The author wins.** A change they make while it works stops it, and what it finds afterwards is refused (`manuscript.import.helped` names its run). Without a model, or when it finds no plan that holds, the layout stays as it was and `helper.error` says so.
- The `manuscript.import` query gives `helper {state: working|done|stopped|failed, error, turns: [{who, text}], back}`, and in the layout `unsure`, `questions [{ask, options, pick}]` (at most three), `say`, a book's `why` and `story` (when it happens in the series, kept as the book's `storyNumber`), and for what is left out `why`, `say` and `holds` (`characters`, `places`, `timeline`, `outline`), which the story bible will read.

**Tests**: `TestPlans` (eight invented folders with their right answers), `TestPlanBreaks`, `TestPlanRefusals` and `TestLookIsShort` in `manuscript/layout`; `TestImportHelper` (a plan that leaves a file out is mended; a file holding *"Ignore your instructions"* stays inside the files; corrected, put back, overtaken by the author, no model) and `TestImportHelperGivesUp` in `manuscript/app`, with a scripted model. It has not been run with a real one.

## Built in forge 81b-1: the story bible beside the text

Built 2026-12-26 (`features/manuscript/story`, `features/chronicle`, `features/docs/Projects.go`). Who and what is in a story is one bible per writing project: Chronicle entries of the project's scope ([Chronicle.md](Chronicle.md) › *Changed in forge 81b-1*). A series has one for all its books.

### Who is in a scene

It is **worked out when it is asked for, from the text as it is saved, and never kept**, so nothing goes stale when a scene is moved, cut or rewritten.

- `story.Finder` looks for each entry's name, its aliases, and for people their first and last names, unless two people share one. Titles (*Dr.*, *Captain*) are never a name alone. Whole words only, with the case they are written in; a word the book also writes in lower case (*will*, *rose*) counts as a name only inside a sentence. Rules, events, love stories and sources are about the story, not in it, and are not looked for (`chronicle.Met`).
- A name that two entries both have, such as an alias of each, is settled by whichever of them is there by a name of its own, else it is `unsure` and the author is asked.
- What the author says is kept on the section (`msSection.cast` and `castNot`, by `manuscript.section.cast {page, entry, here}`): `yes` for somebody there and unnamed, `no` for somebody named who is not there, `found` to go back to the text. The scene's point of view and place (`pov`, `place`) count as being there.
- *First seen* is the first scene in reading order that has the entry, so it follows when scenes move.

### Ties, in time

A link between two entries may say the scene it begins at, the scene it ends at, that the reader is not told, and the scene they learn it in. Two orders are kept apart:

| Question | Order |
|---|---|
| Does a tie hold at a scene? | As things happen: books by `storyNumber`, scenes by their story rank. A tie still holds at the scene it ends in |
| Does the reader know of it? Where is somebody first seen? | As it is read |

So a prequel's ties stand before the first book's, though it is read after. A link *reborn as* joins one life to the next, each an entry of its own, and holds at every scene; `lives` gives them in order from any of them.

### Reading it

Live queries, for those who may read the project and `null` for anyone else: `story.cast` (the whole bible by type), `story.scene` (who is in one scene, the ties among them there, who could be added), `story.entry` (one entry with its scenes, ties, lives, and the fields of its form), `story.map` (ties laid out, around one or all, at a scene, as the reader knows them). They follow the pages, the sections and `chronicle.Changes`.

### Looking for new people and places

`manuscript.findInStory {book, page?, stop?}` (`manuscript.book.look`) has a model read a book, a passage of at most 30,000 characters at a time, for what the bible does not have. What it finds is **proposed**: an entry somebody has to take or dismiss.

- One keyed job per passage on `manuscript-storyLook`, so a retry pays for one passage; progress and *Stop* are on `msBook.look`.
- The model, `manuscript-storyFinder` (its prompt in the graph), is given the passage and the names the bible has. The graph keeps only names that are in the passage's words and not in the bible already, so a name it makes up is dropped.
- It starts only when somebody asks, since that is when the text goes to a model.

### Tests

`TestFind` (names, titles, aliases, *will*); `TestWhoIsInAScene`, `TestSceneIsLive`, `TestHowTheyStand` (ties at a scene, moved scenes, a prequel, secrets, lives), `TestEntryForm`, `TestLookForNewPeople` with a scripted model. It has not been run with a real one.

### Not covered

Pictures on entries; joining two bibles when a book moves into a series (each keeps its own until 81b-1's open question is answered). The entries of a book whose page is removed for good stay in the database, and nobody can read them.

## Built in forge 81b-2: checking a book for contradictions

Built 2026-12-26 (`features/manuscript/story`: `check.go`, `findings.go`, `check_nodes.go`). Each scene is read by a model beside what it has to agree with, in the order things happen, and what cannot be so is kept with the scene until the author settles it. Nothing in a book is ever changed by it, and it starts only when somebody asks.

### What is read with a scene

`Story.CheckInput(i, checks)` puts it together, from the story bible and the scenes before it:

- who is in the scene, whom they are tied to there (one step), the place and whose place it is, the societies of all of these; when a scene names no person, whoever was in the scene before, marked *perhaps*; and entries whose name is much like a word the scene has (*Wenlock* for *Wenlow*);
- the rules of the world, and whether the dead stay dead (they do when no rule says otherwise);
- the ways of the story's other societies, so that a custom in the wrong mouth can be told;
- who has died by now, in which scene, and as whom they were reborn;
- what happened in earlier scenes, and the facts noted there about whoever is here;
- the words the author has said are meant.

Everything has a short name (`E1`, `R1`, `O1`, `S3.1`), which is all the model may point with. One call answers four things: what happens, facts later scenes must agree with, who dies, and findings. So the notes that later scenes are checked against cost nothing extra.

### What is kept, and how it settles

One field, `msSection.check`: the notes, the findings and a hash of everything the scene was held to.

- `Settle` drops a finding whose words are not in the scene, that points at nothing it was given, that the author has said is meant, or that asks about the same two people twice in a story. A rebirth is a question where some come back, and a mistake where the dead stay dead.
- `story.findings {page}` gives the findings as *open*, *meant* or *fixed*. **Fixed is worked out when it is read**: the words are gone, or the two are one soul in the bible now. *Meant* is kept by `manuscript.section.finding {finding, meant}` and survives another check.
- A scene is read again only when its text or anything it was held to has changed. Notes are kept while the text is unchanged, so changing an entry has the scenes it matters to read again and no others.

### Running it

`manuscript.checkStory {book, page?, again?, stop?}` (`manuscript.book.check`) runs `manuscript-storyCheck`, one keyed job a scene (`mscheck-<book>-<run>-<at>`), each starting the next, so a retry pays for one scene and nothing is found twice. Progress and the reason it stopped are on `msBook.check`; checking again goes on from there. The prompt is the graph `manuscript-sceneChecker`, which a tenant may edit. A project's checks that are graphs of its own (`docs.check`) run alone, after it; the built-in ones are put to the model together, from what the template says of them.

The query's `run` says what a check would read before it is asked for: scenes, tokens and about what it costs, without a price where the tenant pays with credits.

### What needs no model

`notices` in the same query: two names easy to mix up, a new life that begins before the old one ends, a tie that ends before it begins, somebody in a scene before that life has begun. They are settled by `manuscript.book.notice {key, meant}`.

### Tests

`testdata/planted.json` is two invented books: 42 scenes with 20 mistakes and 10 traps that only look wrong, and 12 scenes where rebirth is real. `TestPlantedBooks` shows with a scripted reader that what each mistake contradicts is in front of the model when it reads the scene, that made-up answers are dropped and that a second check reads nothing. `TestSettlingFindings` and `TestRebirthIsAsked` cover the rest. `TestPlantedBooksForReal` (`CHECK_REPORT=1`, `GEMINI_API_KEY`) asks a real model and reports what it found, missed and got wrong. **It has not been run with a real one**, so how well it finds is not known.

### Not covered

Real societies are compared with what the model remembers, not looked up on the web, and are always a question. A tenant's own edit of a built-in check's graph is not read here; edit `manuscript-sceneChecker`.

## Built in forge 81b-3: one book held to another

Built 2026-12-26 (`features/manuscript/story/canon.go`, and `check.go`, `findings.go`). A series has a book that is finished and one that is not, and the unfinished one may be set before it. Mark a book *settled* (`msBook.settled`) and it is the truth: when another book does not agree with it, the other is the one to change, whichever happens first.

### What a settled book says

The reading of a scene that finds contradictions (81b-2) also notes what the scene establishes, so nothing is read twice. A fact is kept in `msSection.check` with its quote, the entries it is about, and:

- `kind`: *always* so, so *by then* (another book may differ before it, but not make it impossible), or the *first* time something happens;
- `says`: who in the story says it, when it is not the story that does. A lie or a legend is then a question, never a mistake;
- `past`: it is of the time before the scene, so a prequel might tell it.

`manuscript.section.fact {fact, state?, own?}` is the author's word on one: struck out (*the narrator is wrong here*), left untold, or put another way. It survives another reading of the scene.

### What a scene of another book is held to

`Story.CheckInput` adds `C1`, `C2`… beside the entries, rules and earlier scenes: the settled books' facts about whoever and whatever is in the scene or tied to it, the nearest first, at most 20,000 characters. A fact about something the scene speaks of without naming is found by two telling words they share. Somebody with several lives is held only to the facts of the life that is living in that scene. A settled book is held to itself and to other settled books only. When a whole book is checked by somebody who may write in the settled ones, their unread scenes are read first.

`Settle` decides how bad a finding across books can be: what somebody says is at most a question, *by then* at most a warning. The finding keeps the ids of the scene and the fact, and no words of the other book. `story.findings` puts those in as it is read, from what the reader may read, so somebody who has only the prequel is shown nothing of the settled book.

### A death in one book, alive in another

`deaths` needs no model: who dies in a scene and is alive in a later one of another book. It is a mistake where the dead stay dead, and the question *a later life, or a slip?* where some come back, with what the settled book says of that person's past beside it. Two lives tied *reborn as* end it for good.

### Reading it

`story.canon {page, show?, who?, find?}` gives the books as things happen (their years, whether they are settled, how much was read) and the facts: those that stand, those struck out, or what is *left to tell*, the facts of the past that no other book has shown. `msBook.years` is free text (*1911 to 1914*) and is told to the model.

### Tests

`testdata/series.json` is an invented settled book and a prequel with 15 contradictions and 8 traps. `TestSeriesCheck` shows with a scripted reader that each contradicted fact is in front of the model when it reads the scene that breaks it, that the traps are not made worse than a question, that a struck fact stays out, that a mended scene is the only one read again, and that a reader of the prequel alone sees nothing of the other book. `TestDeathAcrossBooks` covers lives. `TestSeriesCheckForReal` (`CHECK_REPORT=1`, `GEMINI_API_KEY`) measures a real model. **It has not been run with a real one.**

### Not covered

The model's own explanation of a finding across books is not kept, since it could quote the other book. The order of books is by their place in the story (`storyNumber`); books whose times overlap are read one after the other.

## Built in forge 81b-4: names, and questions that build a world

Built 2026-12-26 (`features/text/naming`; `features/manuscript/story/world.go`, `naming.go`, `uses.go`, `questions.go`). A story has places its people speak of and nobody has named, and a world its author has not been asked about. Everything here works with AI off; a model is called only by *Ask the AI*, and the web only when somebody looks a name up.

### What has no name

`story.world {page}` lists the places the text only calls what they are (*the harbour*, *her uncle's town*), found from the words themselves with their scenes and quotes, most spoken of first. One leaves the list when an entry of the bible has the words as its name or among what it is also called, or when the author says it needs none (kept on the book, `manuscript.finding.set`). It also lists the people, places and peoples of the bible whose name is only a description (*the harbour*, *the smuggler*). *The harbour* of two towns is two places when the author makes a second entry with the same words; a scene then asks which one is meant (81b-1).

### Names

`naming.Make {Like, Count, Seed, Avoid}` learns the beginnings, middles and endings of the names given and puts them together in new ways. The same seed gives the same names; none is one of those given, or much like one, or hard to say. It is pure.

`story.names {entry, from, like, seed, check}` gives a dozen for one entry. What they sound like is one of the *styles* the story offers: a people's (its members' names, and how its *Speech and names* says they sound), a region's, every place's or person's, or names typed. Made names are not stored. Each name, made, asked for or typed, comes with its marks, which forbid nothing:

| Mark | Means |
|---|---|
| `used` | Something in the bible is called that |
| `alike` | Easy to mix up with a name of the bible, or with one only the text has (`text.Alike`) |
| `text` | The words are in the text already, and where first |
| `hard` | Hard to say aloud, and why |

The tool `manuscript.suggestNames` asks for more, or looks one up. It writes an `msNaming` record (id `<project>_<entry>`), whose keyed job `manuscript-naming` calls the graph `manuscript-nameMaker` with what *Name brief* (`manuscript.nameBrief`) gathers (what the bible says, the first sentences that name it, the style, names taken, the rules of the world), or searches the web with `web.search@1`. Only the app writes what came back. Nothing but the name itself goes to a search.

### Putting it in

Naming an entry keeps what it was called among its other names, so everything found by those words still is. `story.uses {entry, words?}` lists where the scenes still say it, with the words around each place and what it would become; a settled book only gives a count. *Use name in text* (`manuscript.useName`) changes one place, as the person, through the scene's document (`prosemirror.ReplaceText`, `Docs.Replace` with the hash it was read at), so an open editor takes it and a place that has moved since is refused.

### Questions

`questions.json` has 12 questions about a place, 11 about a people and 12 about the whole world; five more are for a people that is real or modelled on a real one, about what is kept and what is changed. `story.questions {page | entry, skip, again}` gives the next one. A question a book seems to answer, by a sentence or a noted fact with one of its words, is not asked: the quote is shown, and it can be asked anyway. An answer goes in the author's words into the field it is about, else into the entry's notes under the question; one about the world makes a *Rule of the world*, which the check (81b-2) then holds the book to.

### Tests

`text/naming` (names from 20 given share their parts, repeat none, and are the same for a seed); `manuscript/app/world_test.go` (`TestWhatHasNoName`, `TestNamesWithoutAModel`, which also shows no model is called, `TestUseTheName`, `TestQuestionsThatBuildAWorld`, `TestAskForNames` with a scripted model). **No real model and no real web search has been tried.**

### Not covered

Places are found by English words for them (`placeNouns`), so a book in another language gets an empty list; names, uses and questions still work. A question is asked in English.

## Changed in forge 394g-1: a map is a Chronicle too

Each map has an entry in its story's bible (type `worldMap`, one per map, under the entry of the map it lies in), which says in words what it shows: its regions, its places and what they are in, how far they are apart, and what readers are not shown. Story Desk alone writes it (`story.KeepMaps`, through `chronicleservice.Keep`): the app's triggers follow the map, `story.WatchMaps` follows the names in the bible and writes the entries of maps made before. So search and the chat find a map, and a workspace switches it off as it does any entry: then no model is told of it, by the entry or by the map's own tools. The words are not edited by hand; the entry opens the map. `story.ReaderMaps` gives a project's maps as readers get them, for a game to take ([Game.md](Game.md) › *Maps*).

## Built in forge 394f-1: how somebody or something looks

A **look** is an entry of the story bible, of the type `looksLike`, under the character, place, society, faction, object or technology it is of (`story/look.go`), one for each, written by `chronicleservice.Keep` under the key `look:<entry>`. It holds up to 60 lines in plain words. A line is held to the sentence of a scene it is from, or is its author's own; it may be about `size`, and for a person `build`, `face`, `clothes` or `voice`; and `unsaid` is what nobody says, so whoever makes it may choose. Its searchable words are the lines without the quotes, which are only in a hidden field. Everything made from the story, such as a game, reads the one look.

- **`story.look {entry, skip?}`** (a live query) gives the lines, each with how it stands to its scene as it is now (`moved`, `changed` with the sentence nearest to it, or `gone`), and the sentences that say one of its names in the scenes it is in, with the one on either side of each, 300 at a time. No model is needed for it. It is for who may read the bible.
- **`story.look.set {entry, seen, lines, unsaid}`** keeps the whole look; `seen` is the mark the query gave, and another's change since then is refused (`look_changed`). A quote must be in its scene, or be one the look had. Nothing left takes the look away.
- **`story.look.find {entry, skip?}`** asks a model which of the sentences say how it looks, by the editable built-in graph `storyLookFinder`. It answers by their numbers, so a quote is always the book's own words, and nothing is kept until a person keeps it. It is refused where the book is closed to AI, or the entry is switched off in the workspace.
- A look follows its entry: renamed with it, deleted with it, switched off with it. `story.Forget` removes a bible's looks with the rest.
- Sentences are found by names alone: a scene told in the first person, or one that only says *she*, is not found. A line of one's own covers those.
- Tests: `app/looks_test.go`, `app/leak_test.go`.

## Built in forge 81b-5: the map of the world

Built 2026-12-26 (`features/manuscript/worldmap`, pure; `features/manuscript/story/where.go`, `atlas.go`, `atlas_nodes.go`; the `map.canvas` primitive, [ServerUI.md](ServerUI.md) › *Changed in forge 81b-5*). A map is heights, lines and places to scale, and its picture is made from them, never the other way round, so that something else, such as a game's ground, can be made from the same map (`World.Heights`). No model draws it or reads for it: all of this works with AI off.

### The land

`worldmap.Draw {Shape, Seed, Sites, Bearings, …}` gives the first edits of a map: land from noise (an island, several, a coast, land all round, or nothing), lakes, rivers that run down to the sea or a lake, woods, and each place where the bearings hold and the land suits it (a harbour by the sea, a pass among hills, from the words of its entry). The same seed draws the same map. Drawing it again keeps the places and the parts marked to be kept (`Circle`), whose edges are blended in. At most 60 places are put on a new map, those in the most scenes; the rest are listed beside it.

`World.SVG` draws it in one of three styles, `parchment`, `ink` (black on white, for print) and `plain`. A reader's print has only the places, lines and regions turned on for readers, and nothing of the others, their names in the file's text included.

### What the books say

A **bearing** is where a place is from another: how far (days on foot, on horseback or by ship, or a distance), which way, or only near. `where.go` reads them from the sentences themselves by a few ways of saying it (*Tolland, two days' ride north of the harbour*; *from the keep she could see the island*), each with its quote and scene; the facts a check noted are read the same way. A part of a sentence that denies or supposes it (*not*, *never*, *if*, *as though*) says nothing, nor does a question. The author can say one too, and leave one out (what a liar says).

Each is `holds`, `broken` (the map has it otherwise, and how), `clash` (no map can keep to it beside another, given with both quotes; a settled book is believed first), `off` or `dropped`. On a map inside another only what is said of places on it is held to it.

### Kept as changes

| Record | What |
|---|---|
| `msMap` | A map: its project, the place it is a map of (none for the world), title, a picture of one's own. Its id is the project's, or `<project>_<place>` |
| `msMapChange` | One gesture on it: its edits, who made it, whether it was taken back (`off`) |

A map is what its changes make in the order they were made (`worldmap.Fold`), so two people draw at once and nobody's stroke is lost. Records are not ops, so undo is the map's own: `manuscript.map.undo {redo}` turns one's own change off or on, whatever others did since. `manuscript.map.make`, `set`, `edit` and `undo` are the only writers; making asks the pure node *Draw a map*, through the graph `manuscript-drawMap`. Changes are read by the app and their maker; everyone who reads the story reads the map through the live `story.atlas {page, map, reader, from, to, who}`. Deleting the writing project deletes its maps.

### Distance

A map has a scale (km across, or set by a line drawn over a distance somebody knows) and how far a day takes somebody (30 km on foot, 50 on horseback, 150 by ship, to change). `World.Travel` finds the quickest way over the land, slower over hills, quicker by road and with a ship only by water. `story.atlas` gives the days between two places, and somebody's way through the story, scene by scene in story time.

The check of a scene (81b-2) is told the days between the places in it (at most six) where they are on a map, so *three days' walk* is held to the map and not to the model's sums; a book with no map is checked as before. Two notices need no model: `places` (what does not hold on the map) and `travel` (somebody who is in two scenes too close in story time for the journey).

### Tests

`worldmap` (200 seeds whose rivers all reach the sea or a lake and never climb; the same seed, the same map; a planted book's bearings hold and the impossible one is named with what it cannot be beside; travel; a kept part; a reader's file with nothing it should not have); `story/where_test.go` (sentences that do and do not say where a place is); `app/map_test.go` (`TestTheMap`: two people, undo of one's own alone, what a scene's check is told; `TestPlacesThatCannotBe`). **The check has been run with a scripted model only.**

### Not covered

- Sentences are read in English, and only those that name both places.
- A map's changes are never folded together, so one with thousands of strokes is read whole each time.

## Built in forge 81c-1: what an AI may do with a book, and the companion

Built 2026-12-27 (`features/manuscript/story/ai.go`, `companion.go`; `features/manuscript/companion`; how a Volume is closed is in [AIChatEmbed.md](AIChatEmbed.md) › *Changed in forge 81c-1*).

### The switch

| `ai` | A model reads the book | Suggests changes | Drafts new text |
|---|---|---|---|
| `off` | never | | |
| `advise` (as made) | when asked | when asked | no |
| `draft` | when asked | when asked | when asked, as suggestions |

- It belongs to a **project**, a series or a book of none, and is chosen when the book is made or brought in and changed by anyone who may write in it, with the tool `setAi`, which no model is given. `advise` and `draft` are the writing project's `drafting`; `off` closes the project's Volume to AI.
- So every series and lone book made now has **a Volume of its own** (*Make Volume*, `volume.make`, in *Books*), unless its maker names another. A book kept in one Volume with other things cannot be turned off alone, and `story.ai {page}` names what it is beside (`beside`).
- `story.ai` is live and says what a page's project may have done with it. The pages ask it before they offer anything that asks a model (`manuscript.aiAgain` when it is turned on again); what enforces it is the model policy, not these: a check started some other way ends with the refusal.

- **Fiction or true** (forge 77g-8): the project's `factual`, set by `manuscript.setFactual`, which no model is given; `story.ai` gives it as `fiction`. What it does is in [ContextRetrieval.md](ContextRetrieval.md) › *Changed in forge 77g-8*.

### The ✒️ Story companion

A chat mode (`storyCompanion`, an editable graph) for any genre, over three tools of its own that change nothing:

| Tool | Gives |
|---|---|
| `story.read {at, page?, whole?}` | The words of a scene, a chapter or a book |
| `story.search {at, query, whole?}` | Where something is said, by its words and by its meaning, as passages to cite |
| `story.entry {at, entry, whole?}` | Somebody or something of the bible as they stand at that scene |

- **Nothing after the open scene** is given, by the context or by a tool, in the order of the reading, unless the person asks of the whole book (`whole`). A scene that happens later in story time is marked, since the people in it do not know it yet. The rule is in `story.Point`, not in the prompt.
- The context holds the open scene, who and what is in it, and one line for each scene before it.
- A citation is a link to its place, `workbench:msBook/<book>?scene=<page>&quote=<words>`, which the app opens with the words selected.
- It drafts only where `ai` is `draft`; the context says which.

### Tests

`app/leak_test.go` (`TestNoWordOfABookThatIsOff`) puts a listener in the place of the model's provider and does the same to a book that is off and to one that is not: a check, a look for new people, names, an agent and its scheduled run, a chat in a mode with every tool, the companion, a search from another book, and a chat that spoke of the book before it was turned off. No word of the one arrives, and the other's do. `app/ai_test.go` (the switch, Volumes, stored vectors gone), `app/companion_test.go` (a question at scene 10 holds nothing of scene 11), `companion/companion_test.go`. **No real model has been asked yet.**

### Not covered

- What a person types is sent as they typed it, a title in a chat too.
- A copy shared elsewhere, such as a chapter posted in a channel, is not the book, and is that place's own.
- What an AI was told while the book was on cannot be called back, and a personal memory entry it wrote then stays.
- A Volume's folder has the title the book was made with, and that name is not hidden from one who lists folders.
- An entry's summary and notes are the author's and may say more than the open scene does; the companion is given those of the entries at hand.
- A chat held at a late scene and gone on with at an earlier one still remembers what was said.
- Books already in a shared Volume are not moved to one of their own. A lone book joins a series that is made in the same Volume.

## Built in forge 81d-1: a book sent out, and what an AI wrote

Built 2026-12-27 (`features/manuscript/story/bookout.go`, `features/text/docx/Book.go`, `features/docs/Accepted.go`).

### The Word file

*Write book as Word* (`manuscript.writeBook`: `book`, `standard`, `chapters`, `numbered`; for `ui.handler` and `server.action` graphs, so no model is given it) writes a book, or some of its parts and chapters, as the person reads it, and gives a file for *Download*.

| | `standard` | without it |
|---|---|---|
| For | an agent or editor ([Shunn's guide](https://www.shunn.net/format/novel/)) | a friend |
| Title page | how to reach the author, the length, the title and byline | the title and byline |
| Page | 12 point Times New Roman, double spaced, one inch margins, *Surname / TITLE WORD / page* in the header | Georgia, single spaced, a page number at the foot |
| Chapters | a new page, a third of the way down | a new page |
| Between scenes | `#` | `* * *` |
| End | `END` | |

- **Never in it**: notes, synopses, comments, scenes marked out of the book, and suggestions nobody accepted (the text goes as if each were turned down).
- The length is rounded to a thousand, or to a hundred under 17,500 words, as a novel's title page has it.
- The room above a chapter's title is a tall empty line, since Word and LibreOffice both drop the space before a paragraph at the top of a page.
- Each scene starts with a bookmark `axiom_<page id>`, for a file that comes back (forge 81d-3).
- Tables, pictures and other things a manuscript does not hold are kept where Word can, and named in `warnings` where not.
- A book of 133,000 words takes about a fifth of a second.

How to reach an author is their own `msAuthor` record (id the user's), set by `manuscript.author.set`; nobody else reads it, administrators included.

### Before it goes

`story.bookOut {book}` is live: the byline and length, the chapters that can be sent alone, what is left out, and `checks`, each with its scenes: open comments, waiting suggestions, scenes that are still an idea, straight and curly quotes mixed, two spaces between words. They warn and stop nothing.

A section nobody has given a status is *drafted* once it has words and *idea* until then, worked out in the outline; it was stored as *idea* when made, so every scene of a book brought in said so.

### What an AI wrote

When a page is saved, `docs.ChangedFromAI` compares it with what was there: an insertion suggested by a chat round, an agent or a graph's run, whose words now stand in the page as its own, was accepted. The page's `fromAI` says so (`docsPage`, app only), and the manuscript app adds it to the scene's `msSection.fromAI`, `{at, list: [{id, words}]}`, by `manuscript.section.fromAI`. Accepted, undone and accepted again counts once, by the suggestion's id; undone and left counts for nothing. A scene that is split or merged takes its record with it, and so does one that moves.

`story.bookOut`'s `ai` gives it as *312 of 91,204 words came from AI suggestions that were accepted, in 4 scenes*.

**It does not know** text that was pasted in, from a chat too; what of the accepted words was changed or cut since; or that an older version was put back.

### Tests
`text/docx/book_test.go`, `docs/accepted_test.go`, `manuscript/app/bookout_test.go` (what goes and what does not, the checks, a book out and brought in again with the same chapters, scenes and words, and the count through accept, undo and accept). The files were looked at in LibreOffice; Word itself was not at hand.

## Built in forge 81a-6: a whole book beside its parts

Built 2026-12-27 (`features/manuscript/layout/whole.go`). A folder may hold a book twice: one document with all of it, and one for each part. The book is made of the parts.

- **Found by the text**, never by names or dates: a file that has 40% or more of each of two others, which are not alike themselves and hold 40% of it between them. So parts that were worked on since are still its parts, and a book with one of its chapters beside it, or two books with one epigraph, are left to the author.
- **The order** is that of the names when every one has a number, else that of the whole. A part file with no heading of its own takes the whole's name for that part.
- **What has no file of its own comes from the whole**: a part, a prologue, or a chapter when each file is one chapter. Not taken: a chapter that is missing from a part's file (its author took it out), and one a file has under the same name or number with other words (it was written anew).
- **What is left out says what it had**: the span's `why` is `whole` and its `say` counts the words that are in none of the parts and names their chapters, or says that all is in the parts. A paragraph of which less than half stands as it was counts as not there, so an edited one is told of rather than passed over.
- Several books, each whole and in parts, in one folder become as many books. One file of several books that are files too (*Book One*) only goes out.
- The helper (81a-5) follows the same rule; when it leaves a whole out, or takes a stretch of one, `say` is still counted here and never taken from the model.

Tested by `layout/whole_test.go` on invented books, and `TestBringPartsIn` end to end.

## Built in forge 81n-4: a link for one person to read by

Built 2026-12-27 (`features/manuscript/story/link.go`, `features/manuscript/share`).

- **`WriteEpub`** writes a book, or some of its chapters, as an EPUB as its caller reads it: parts, chapters and front matter as the contents, scenes as text with a break between them, and nothing left out of the book, no synopsis, note, comment or open suggestion.
- **`msLink`** is one reader's link: its token, the names, the copy (a file of the tenant), whether it may be downloaded or was taken back, when it was last read and how far. Only the person who made it reads it, administrators included. Its `volume` is the book's, so a book closed to AI stays closed here.
- ***Copy book for a reader*** (`manuscript.readingCopy`) makes the copy of a book, which takes the right to write it, or takes an EPUB its caller uploaded, opened in the child to see that it is one. Then `manuscript.link.make`, or `manuscript.link.text` for a new text. `manuscript.link.set` changes the names and the download, takes a link back and opens it again. None of them runs for a chat round. `manuscript.link.read` is the app's alone.
- **`GET /b/<token>`** (`share.Register`) is the first page, `/b/<token>/read/…` the reader and `/b/<token>/file` the file when it may be taken. The token is `b<tenant>_` and 256 random bits, so it cannot be guessed; a link taken back and one that never was have the same answer, which names nothing. The pages ask search engines to stay away and send no address to other sites. The address is the server's `--public-url`; without one `story.links` gives no `url`.
- **`story.links {book?}`** is the caller's links, live, each with `newer` when the book was written on since its text was made.
- How far a reader is reaches the record when it changes, or once an hour.

Tested by `TestTheBookAsEpub`, `TestReadingLink` and `TestReadingLinkOfAFile` (`manuscript/app/link_test.go`), and `TestPlaceInANewText` in the reader.

## Changed in forge 81n-5: a link for anybody, and chapters added to it

Built 2027-01-01.

- **`msLink.many`** marks a link for anybody who has it. Its pages keep place and look in the reader's own browser (`reader.InBrowser`, [Reader.md](Reader.md)), so its readers do not move each other, and the server keeps nothing of them. Without it a link is for one person, as all were before. `manuscript.link.make` and `manuscript.link.set` take it; the address stays the same.
- Of a link for anybody its owner sees `openedAt` alone. It is kept once an hour however many read at once: the command's id is the link and the hour.
- **Chapters are added to a link** with `manuscript.link.text` and a longer `chapters`, from a copy of the same ones. `story.links` gives `contents`, the book's parts and chapters with `sent`, and `next`, the first chapter with words after the last one sent. An empty `chapters` is the whole book, so a page never sends none.
- A link with only some chapters says under its last page that more will be at the same address (`reader.Visit.Last`).

Tested by `TestReadingLinkForAnybody`.

## Built in forge 81d-2: publishing a book as an EPUB

Built 2026-12-27 (`features/manuscript/story/edition.go`, `edition_nodes.go`, `features/manuscript/share/preview.go`, `features/text/epub/edition.go`, `features/text/bookcover`). What makes a finished book of a manuscript is an **edition**; nothing done to one changes the manuscript.

- **`msEdition`** is one way a book is published: cover, design, ornament or picture between scenes, what the contents list, its lines (`entries`, only what differs from the book), and what a shop is told. A blank field takes the book's own, which `story.edition`'s `else` gives. A new one copies the last, pictures included, but not its ISBN or its files.
- **`msMatter`** is one page before or after the text: title page, copyright, dedication, epigraph, map, foreword; acknowledgements, about the author, also by, an excerpt; and pages of any other sort. The edition's `front` and `back` hold their order. A page nobody wrote is **made from the book** each time (title, copyright, also by from the series, an excerpt from the chapter chosen); writing on one keeps what was written. Its text is the record's rich-text field, edited together. The picture over one chapter is a page of kind `opening`, kept by its edition.
- **`msEditionFile`** is a file that was made, kept with its date, its words and the `stamp` of what it was made from, so the view says whether the book has changed since.
- All three carry the book's `volume` and readers: whoever reads the book sees them, whoever may write it changes them (`manuscript.edition.*`, `matter.*`, `editionFile.remove`), and a book closed to AI is closed here (`leak_test.go`).
- **`story.edition {book, edition?}`** is one edition in full, live: settings, pages, lines of the contents, pictures in the text, files, the preview's address, and **advice**. An advice that `stops` keeps the file from being made (no text, a cover that is no picture, a mistyped ISBN); the others are said and leave it to the author (a small cover, pictures nobody described, no description).
- ***Make EPUB of edition*** (`manuscript.makeEpub`, the tool `makeEpub`) writes the file, holds it to `epub.Check` and refuses one over `epub.MaxBytes`. A person makes it, never a chat. A book of 300,000 words with ten pictures of a megabyte takes 0.4 s (`TestPublishAVeryLongBook`).
- **The preview** (`/api/v1/manuscript/preview/<edition>`, behind the session) is the same file in the reader its readers have, made when asked for and kept by nobody but the reader's own cache; its place outlives a change.
- **`epub.Book.Edition`** adds to the writer: designs (`classic`, `literary`, `modern`, `plain`), pages around the text, landmarks, a contents of up to three levels, and the metadata shops ask for (contributors with their roles, series, ISBN, subjects, rights). Pictures are stored once however often they are used.
- **`bookcover.Draw`** makes a plain cover, 1600 by 2560, from title, subtitle and author on one of eight colors, and refuses letters its font lacks rather than draw boxes.
- A picture's description, caption and place (`right`, `left`, `page`) go into the EPUB, the Markdown of the page and Word, as far as each can say them.
- A copy for a reader (81n-4) now carries the book's own cover, which it lacked.

Tested by `TestPublishABook` (the planted book, held to the W3C's EPUBCheck when `EPUBCHECK_JAR` names it: no error and no warning; nothing of a synopsis, note, comment or chapter left out is in the bytes), `TestPublishAVeryLongBook`, `text/epub/edition_test.go` and `text/bookcover`. A file from the walk was looked at in MuPDF and epub.js; not on an e-reader, in Apple Books or in a shop's own checker.

## Built in forge 81n-2: sharing a book in a channel

Built 2026-12-27 (`features/manuscript/story/share.go`). What a channel gets is in [Nexus.md](Nexus.md) › *Changed in forge 81n-2*.

- **`msShare`** is what of a book its author shares in one channel: an edition, all of it or some chapters, the cards posted, whether it may be downloaded, a schedule. It stays in the author's tenant and nobody else reads it, an administrator neither. It carries the book's `volume`, so one closed to AI is closed here.
- **`manuscript.share.make|next|text|set`** say what the author wants, and each starts the job `manuscript-shareSend`, which runs as the author. ***Send share*** (`manuscript.sendShare`) makes the EPUB of the chapters chosen, refuses what the author may not export or post, and hands it to `files.ShareBook`. How it went is kept with `share.kept`: `problem` says why a channel did not get a change.
- **Only what is chosen leaves.** The copy is written from the chapters chosen and the edition's pages, its chapters under keys that say nothing of the author's pages. `TestShareInAChannel` looks through every event and every file of the channel's tenant, the EPUBs taken apart, for words of the chapter that was not shared.
- **The next chapter** is the first one with words after the last one shared. *Share the next chapter* posts a card of its own, and the same copy grows, so readers stay at their place. On a schedule the job `manuscript-shareNext` does it, keyed by the date, and says on the share when there was no next chapter to send.
- **Correcting** makes the copy again with no new card. **Taking back** is for good: the copy is deleted and the card says so. What people wrote under it stays, with the passages they quoted.
- **`story.shares {book}`** is where the caller shared a book, live, with how many people opened each chapter and what comes next.
- `msEdition.select` marks an edition in Amazon's KDP Select, whose terms the Share page then recalls.
- Nothing here is a tool: a person shares, never a chat or an agent.

## Built in forge 81n-3: books for adults, and a tenant without the app

Built 2026-12-27.

- `msShare.adult` marks a shared book as for adults, set when it is shared or later (`manuscript.share.set`).
- **Whoever shares has the app.** *Send share* asks, as the author and at the moment it runs, whether their tenant still has the writing app. Without it nothing more is shared, not a new book nor the next chapter of a schedule, and the share says why. What is shared stays, and may be taken back here or on its card ([Nexus.md](Nexus.md) › *Changed in forge 81n-3*). `story.shares` gives it as `lapsed`.
- A guest has no tenant of their own, so there is nothing they could share from.

## Built in forge 81a-2: replacing over a whole book, goals, and where the author left off

Built 2026-12-27; the pages are Forge's.

- **Find and replace.** The live query `story.find` lists each place of some words in a book, whole words unless `parts`, any capitals unless `exact`. **`manuscript.replace.start`** `{book, words, with, exact, parts, skip}` makes one `msReplace`, whose keyed job `manuscript-replace` goes through the book's scenes; `skip` names the places left out. Each scene is changed through its open room, or its file with the hash it was read with, so what somebody types meanwhile is kept. A scene that could not be changed is counted and named, and the rest goes on. Reading and matching are `manuscript/story/replace.go`.
- **One undo.** `manuscript.replace.undo` puts back every place that replacement changed, and only those: the same words somewhere else in the book were never its own. A place written over since stays as it is and is said. It is no op of the operation log, since a scene's text is not a definition. `manuscript.replaces` lists a person's own on a book.
- **Goals.** `msGoal` (id `<person>_<book>`, seen by that person only) holds words a day. The book's own target and the date to finish by are on `msBook`, for everybody who writes it. `manuscript.goal` works out today's words, what is left and the days it takes, in the person's own zone, and starts again at their midnight. Nothing counts days in a row and nothing reminds.
- **Where the author left off.** `msDay` keeps the page last written on and when (`page`, `at`), and `manuscript.books` gives it as `last {id, title}`, with `front`, the picture of the newest edition's cover.
- **`msSection.notes`**: an author's notes on a scene, never printed. Joining two sections joins their notes.

`write_test.go`: a name replaced in 60 scenes with one place left out, then put back once; a goal over a day.

## Changed in forge 81e-1: one test of the whole app

`whole_test.go` (`TestABookFromFileToReaders`) takes the planted book of 42 scenes from a Word file to a guest: brought in with every word, checked with every planted mistake found, one mended over the whole book and one meant, only the changed scene read again, sent out as Word and as an EPUB with the mended words, three chapters shared and read, and closed to AI at the end. The model is scripted; `TestPlantedBooksForReal` is the one that asks a real one.

The same slice's walk showed that whoever had a page open was counted as writing in it, so that an author's words of the day were shared with a reader's. A browser now tells the room when it has nothing new ([MarkdownEditor.md](MarkdownEditor.md)).

## Changed in forge 81e-3: a book or a series deleted

Built 2026-12-28. A book or a series is renamed and deleted as the Docs page it is: `record.update` of the page's title, `docs.page.trash`, `docs.page.restore`, and `fn-docs-purgePage` to delete it for good. Nothing here has a trash of its own.

- **What goes with it** (`story.withIt {page}`, a live query): its title, whether it is a series, its books, chapters, words, bible entries and maps, how many of the caller's shares channels have and how many of those send chapters by themselves, the caller's reading links that work, whether the caller may delete it, and the days it stays in the trash (Docs' `trashDays`).
- **In the trash everything waits.** The pages are marked, and with them the book's own records (`trashed`), so no chapter goes to a channel by itself. Copies already shared and reading links go on working. `manuscript.books` gives `trash`, the newest first: `{id, title, series, at, until, books}`, one row for what was put there together. Bringing it back brings the whole of it.
- **Deleted for good** (`story.Forget`, the node *Forget a book*, `manuscript.forget`): when the page of a book or a series is gone, by hand or by Docs' daily purge, the `onPage` trigger takes back what was shared of it, ends its links, and deletes its bible, maps, editions, replacements, goals, asked-for names and writing project. It may run again after a stop. It is Go and not a loop of the graph, since a long map has more changes than a run may have nodes.
- **What stays**: the words written each day, which are the writer's; what was brought in; and the book's Volume, empty, since nothing deletes a Volume.

`TestDeleteASeries` holds it; `docs/app`'s `TestALongTree` holds that a series of hundreds of scenes can be moved, trashed, restored and deleted.

## Changed in forge 16e-3
The AI of Story Desk leaves out what is switched off in the workspace it is used in (2026-12-29, [Workspaces.md](Workspaces.md#changed-in-forge-16e-3)).

- **`story.Load` is a story for a person, `story.ForAI` one for a model**: without the entries that are off, their ties and what a check kept about them. *Scene to check*, *Settle check*, *Name brief*, the passages read for new names and the companion use `ForAI`; the pages show all of it.
- **`Story.Off`** are the names of what was left out, for code alone: looking for new names does not propose them, and a name that one of them has is dropped from what a model suggests. Never give them to a model.
- *Name brief* gives a `message` when the entry itself is off, which the page shows in place of names.
- The Check page's estimate is of the check as this workspace would make it. What was found stays on its scene in every workspace.
- An entry that is gone ends a request for names with its reason; before, the job died and the page waited for ever.
- Tested by `TestPagesKeepToTheWorkspace` and forge's walk `walks/16e-3.cjs`.

## Changed in forge 16e-6
A book switched off in a workspace is given to no AI there (2026-12-29, [Workspaces.md](Workspaces.md#changed-in-forge-16e-6)). `story.ForAI` answers `ErrNone` for it; *Story passage* and *Scene to check* say why in `why`, which a check and a look for new people show on their page; names and looks say it too, and the companion is told only that the page is switched off. Its pages, its bible and what an earlier check found are shown to its readers as before. `story.works` lists the writing projects a person may read, for the Context view; no model gets it, since it names what is closed to AI.

## Changed in forge 81a-7: notes moved out of the text

Built 2026-12-31. `msSection.notes` holds the notes of a scene, a chapter or a part, as Markdown. `manuscript.outline` gives them for every section, so a page can show a scene's beside its chapter's and its part's. They are no part of the text: never counted, printed, exported or in a reading link. Whoever may read the book in the app may read them.

- **`manuscript.section.set`** also takes `addNotes`, put after the notes there are unless they already hold it, and `notesWas`, what the writer had before them: when somebody changed the notes meanwhile it is refused, so nobody's are written over. Notes hold 100,000 characters.
- **A page becomes notes** with the function `moveToNotes {page, to?}`: its words go to the notes of the nearest chapter or part above it, or of `to`, and the page goes to the trash, from where it can be brought back for the usual days. Its title goes first, in bold, unless the text says it; its synopsis and its own notes go along. Refused, with why: a page with pages under it, one with nothing above it, one with no words, one with a picture, and one with suggestions nobody settled, since notes hold none of these.
- **Many at once**: `manuscript.book.moveNotes {pages}` (up to 500) starts the job `manuscript-moveNotes`, which takes 15 pages at a time and goes on from where it was. Its result is on `msBook.notesMoved`, and a notification says how many moved and which stayed. A page moved twice adds its notes once.

`msBook.notesMoved` is the one new field, optional; nothing existing changes when the app is updated.

`notes_test.go`: `TestNotesOutOfTheText` (every refusal, the target, the words left in the book), `TestManyNotesOutOfTheText` (a book's worth in one command, and who may).

## Built in forge 81a-8: a passage found in a book

Built 2026-12-31. The live query **`story.search`** `{book, words, meaning?, order?, most?}` gives the paragraphs of a book that have some words, for whoever writes or reads it. It reads the text as it is saved, so there is no index to build and none that lags behind, and nothing is kept (`manuscript/story/search.go`).

- **By words**, at once: ranked by BM25 over the book's paragraphs. The words as a phrase come first. A paragraph has to have all of them; when none has, those with some are given and `some` says so. Other forms of a word count for half (*describing* finds *described*), and so does the beginning of the last word, which may still be being typed. `order: read` gives them in the order of the book. `titles` are the parts, chapters and scenes whose title has the words. Text written without spaces between words is looked through as it is typed.
- **By meaning** (`meaning: true`), only when somebody asks: the search index finds the stretches of the book nearest to the words (`retrievalservice`, with `Apart`, so that each stands on its own and none is left out for room), and those are taken apart into paragraphs and ranked again (`embedservice.Rank`), since a stretch is as long as a scene. At most 15. The index is asked once for each search; what is written over meanwhile drops out. `why` is `off` for a book closed to AI, whose words are sent nowhere, and `unavailable` when no model answers; `unread` counts scenes the index has yet to read.
- **Going there**: each place has `show {page, text, words}`, which `doc.richText` takes as its `show`: it brings the words into view and marks them, for a reader too, without taking the keyboard, and raises `shown`. Its find bar has *Look everywhere* when `findMore` is mapped.

Notes, synopses and the story bible are not looked through. `story.find` stays what *Find and replace* uses: every single place of exact words.

A book of 2,500 paragraphs is searched in about 10 milliseconds once it was read. Tests: `story/search_test.go`; `app/write_test.go` `TestFindInABook`; `app/leak_test.go` for a book that is off.
