# The PDF reader

`features/text/pdfread` is the one thing in Axiom that opens a PDF somebody else made: receipts (`features/text/receipt`), the text of mail attachments (Forge's `connectors/mail/mime`), and `parseservice`. To *make* a PDF, see `pdfdoc` ([Billing.md](Billing.md)).

## Built in forge 84b-1

**The engine** is PDFium, the one inside Chrome, compiled to WebAssembly and run by wazero (`github.com/klippa-app/go-pdfium`, pinned in `go.mod`; no cgo, no program to install). It took the place of `github.com/ledongthuc/pdf`, which found no words at all in some ordinary files. The engine is given an empty file system, no output and at most 512 MB; **always pass `webassembly.Config.FSConfig`**, since without one the library shows it every file on the machine.

**A server reads only in a child process**: `pdfread.Child(exe)`, a `Reader` with `Read(ctx, raw, Options{Pages})` and `Draw(ctx, raw, Drawing{Page, Width, JPEG})`. The program calls `pdfread.ChildRequested` and `ServeChild` first thing in `main`, and a test binary in `TestMain`. The child writes each page as it is read. When a page hangs it (10 s) or crashes it, the page is `failed`, another child goes on after it, up to five times, and the rest is read. A file has 60 s, 2,000 pages and 200 MB at most; callers have lower limits of their own. `pdfread.InProcess` is for tests, and for a child started for something else, as the receipts' is.

**What it gives**, a `Doc`: the title, the number of pages, the file's own list of contents (`Outline`), and the pages.
- A page's `Kind` is `text`, `scan` (a picture with next to no text), `unreadable`, `empty` or `failed`. An unreadable page looks right, but its fonts do not say which letters they show, so what is taken from it is nonsense: more than a fifth of its characters are private, unassigned or control ones, or almost none are in words. Its text is dropped, so nobody is given it.
- A page's `Lines` are in reading order, columns kept apart. Each has its words' places (`Word`: where it starts in the line, then its box), in ten-thousandths of the page **as it is shown**, turned and cropped, from the top left. Letters outside the page are left out.
- A word broken over two lines is two parts, each with its place; `Line.Joins` says so, and `Doc.Text()` makes it whole.
- `Line.Heading` is 1 to 6 from the file's contents, or, where those say little, from lines clearly larger than the text (or larger and bold). When unsure there are none.
- A running title and page numbers at the top or bottom of a third of the pages are left out. A number counts as a page's only when it goes up with the pages, so a sum at the foot of each page stays.
- `Page.Rows()` is the text by the rows a reader sees, with a total beside its amount, as receipts need.
- `Doc.Pack()` and `Unpack` make it small to keep or send.

**Over the locator**: `parseservice.ParsePDF {file | content, pages?}` (its `Doc()` unpacks) and `DrawPDF {file | content, drawing}`, for a file the caller uploaded. Errors: `pdf_locked`, `not_a_pdf`, `pdf_unreadable`, `pdf_too_long`, `file_too_large`, `pdf_no_page`, each with words for a person.

**Starting fast**: compiling the engine takes about 4 s. wazero keeps the result (21 MB) in `<cache>/pdfium`, where `<cache>` is `$LANCEDB_C_CACHE_DIR`, which the serve units already set, or `axiom` in the user's cache directory; from there a child starts and reads a small file in 0.11 s. It holds code the program runs, so a directory others may write is not used. `pdfread.Prepare(ctx, exe)` fills it, once a process and outside any file's time; whatever reads PDFs in a child of its own calls it first and gives that child `pdfread.Env()`. The program grew by 11 MB, and a child takes about 200 MB while it runs, two at a time.

**Pictures** are PNG, or JPEG for scans and for a model: Go has no WebP encoder among our dependencies.

**Tests**: files are drawn by the tests; `testdata/corpus.txt` lists ten from the wild by address and hash, read by `TestCorpus` when `FOUNDATION_TEST_PDFS` names the directory they are in. The licences of PDFium, go-pdfium and wazero are in `licenses/`.
