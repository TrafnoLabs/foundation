# The EPUB reader

`features/reader` shows an EPUB book in a browser, on pages of its own that the server draws, and `features/text/epub` opens the file. It was built for a person with an iPhone 8 who cannot open an `.epub` file, so it must work where the clients of Axiom do not.

## Built in forge 81n-1

Built 2026-12-27.

### Opening a book (`features/text/epub`)
- **`epub.Open(raw)`** gives an `Opened`: title, author, language, contents (the navigation document, else the NCX, else the headings), pictures, styles, and the text as `Pages` of HTML. A **page** is a file of the book, or a piece of a long one: it is cut before a heading past 40 KB and before any paragraph past 180 KB, inside the elements that held it. Each paragraph, heading, list item and the like is a **block** with the id `b<n>` on its page; its words are in `Blocks`.
- **A server opens a book only in a child process** (`epub.ChildReader`, `FOUNDATION_EPUB_CHILD`, checked first in `cli/main.go`, Forge's too): 30 seconds, 768 MB of heap, two at a time. Limits: 64 MB a file, 20,000 files in it, 16 MB a document and 96 MB for all, 12 MB a picture and 96 MB for all, 200 elements deep.
- **What is kept is written anew from a short list** of elements and attributes; nothing of the file is copied through. Scripts, forms, frames, sound, video, drawings and anything with an address on the internet are left out, and `Warnings` says so. A picture is told by its bytes, never by what the book says it is. Links go to a page of the book (`page:<n>#<id>`), to `http(s)` in a new tab, or nowhere.
- **Of its styles only the shape of the text is kept** (`Styles.go`): centring, indents, margins, small capitals, italics and the like, with lengths in `em`. Colours, fonts, sizes in points and justified lines are the reader's own. A book's class `x` is `c-x`, so it is never one of the page's.
- `ErrLocked` (encrypted by a shop; fonts hidden in the two usual ways are not a lock), `ErrFixed` (fixed layout), `ErrTooLarge` and `ErrNotBook` have the words the person reads.

### The pages (`features/reader`)
- **A feature that has books mounts them** with `Server.Mount(group, find)`: `find` answers, **for every request**, whether this person may read this book, as a `Visit` (its address, whose settings and place, the tenant, the file, how to open it, where the session is renewed) or a `Refusal`. The reader itself decides nothing about access. Messages do it in `features/nexus/files/read.go`.
- Under a book's address: nothing (goes to one's place), `p/<n>`, `i/<image>`, `cover`, `about` (JSON for a card), `book.css`, `contents`, `search?q=`, and `POST look` and `place`. The script, styles and fonts are the same for everybody, at `/api/v1/reader/<build>/`.
- **Everything works with no script**: contents, search, *Next*, the settings (a form). `assets/reader.js` adds pages to turn (columns as wide as the screen; tap, swipe, keys), settings that change as they are touched, and a place kept to the paragraph.
- **Nothing is newer than Safari 12**: the script is ES5 without `fetch`, the styles have no `gap`, `clamp`, `:focus-visible` and so on. `TestOldPhones` looks for them; add to its list what you learn of. A chapter with a font is about 60 KB, and pages are sent packed.
- **The look** (`Look`) is the person's, for every book, tenant and device, and never the theme: five fonts, nine sizes, bold, space between lines, margins, lines even on the left or both sides, five pairs of colours or two of one's own with a word when they are too close (under 4.5 to 1), pages or scrolling. The bars stay readable whatever two colours are chosen.
- **Fonts** are Literata, Atkinson Hyperlegible and OpenDyslexic, from Fontsource 6.0.0, unchanged, each with its Open Font License beside it in `fonts/`; a browser fetches only the one chosen. OpenDyslexic's name is reserved: never ship a changed copy under it.
- **Places and looks** are in JetStream KV: `reader_<tenant>` holds `place.<reader>.<book>` (the book is the hash of its file, so the same file elsewhere keeps the place), and the global tenant's bucket holds `look.<reader>`. No query, tool or page shows one person's to another.
- **Security headers**: `script-src 'self'` (this build's one script), pictures only from Axiom, framed only by Axiom, `no-store`. A session shorter than a chapter is renewed by the script at `Visit.Refresh`.
- Opened books are kept in memory, 192 MB a process, as a cache alone.

### In messages
An `.epub` may be attached to a message (`kind.EPUB`), and `chat.attachments` draws it as `BookCard`: cover, title, author, how much is read, *Read* or *Go on reading*, and a download. A computer shows the pages in a frame over the client; a phone opens them by themselves.

### Tests
`go test ./features/text/epub ./features/reader`, `./features/nexus -run TestReadBook`. Hostile books are in `TestHostileBook` and `TestBooksThatDoNotOpen`; a novel of 190,000 words opens in the child in about 0.2 s.

## Changed in forge 81n-4: links, and a text that is replaced

- **`Server.Welcome(find)`** is the first page of a link: title, author, who it is for and from, one large *Start reading*, how to put the page on a phone's home screen (in the words of that phone), and that the sender sees how far the reader is. Once there is a place it goes straight there. It keeps nothing itself, since message apps open links to draw a preview.
- **`Visit.Book`** names what is read when its file may change, so the place outlives a new text: `Place` keeps the first words of its paragraph and how far it was (`Of`, `Text`, `Percent`), and `opened.moved` finds the same paragraph in the new file, the nearest of those that begin alike, else the point as far in.
- `Visit.Moved(percent)` tells the feature how far its reader is, `Note` and `Download` add a line and a link to the contents page.
- A page tells its own place shortly after it opens, since the page before may still be telling where it was left.
- One server of the reader per process (`wiring`'s `books`), shared by messages and links.

## Changed in forge 81n-5: a place kept by the browser

- **`Visit.Browser`** (`reader.InBrowser(c, bookPath, lookPath)`) keeps place and look in the cookies `reader_place` and `reader_look` in place of JetStream, for a book that anybody with its address reads. They are set by the server, `HttpOnly`, for 400 days from the last page read, and hold the same JSON, so a place still outlives a new text. What comes back in one is checked as any input: a page out of range begins the book again, and a look is made only of what is offered.
- **`Visit.Last`** is said under the last page of the book. `Welcome.Many` is a first page that names no reader.
- A reader still at the cover stays there when the text is replaced.

## Changed in forge 81n-2: talking about a passage

- A `reader.Visit` may take **`Quote`**: *Talk about this* appears when words are selected, and a page of its own takes the passage and what the reader says, so it works with no script too. The words are found in the page before they are posted, never taken as the browser sent them.
- **`…/at?q=<words>`** opens a book at words quoted from it and marks them; `…/at?part=<n>` opens it where that file of it begins. When the words have changed, it opens at the page they were on.
- `epub.Chapter.ID` and `epub.Written.Chapters` say which file each chapter of a written book went to, and `epub.Page.Part` which one a page is of.

## Changed in forge 81n-3: books for adults

A `reader.Visit` may say **`Adult`**, which `/about` gives as `adult`, so whatever opens the book can ask first. The reader itself does not ask: its pages are reached from a card or a link that did.
