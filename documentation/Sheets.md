# Spreadsheets

A spreadsheet in Axiom is a workbook several people type in at once. It is a file of a Volume (`<name>.sheet.json`), or a record's `sheet` field. The formulas, the grid and the editing together are our own (`frontend/common/src/sheets`, `frontend/common/src/editors/sheet`): HyperFormula has no free licence any more, and the open engines were not finished.

## Built in forge 80a-1 to 80a-3

Built 2026-12-28.

### The workbook (`src/sheets/workbook.ts`)
- **A `Workbook` is a Yjs document in which each cell is an entry of its own**, under the ids of its row and its column. Those ids never change. So two people in two cells never meet, in one cell the later typing stands whole, and a row put in moves nothing.
- **Rows, columns and sheets stand by a rank** (`rank.ts`), a text between their neighbours'. Runs that two people insert at one place both stay, one after the other.
- **A row taken out is marked, not erased.** Undoing it brings back what somebody else typed there meanwhile, and a sum that ended at it still knows where it ended.
- **The file** is `{format: 1, sheets: [{id, name, rows, cols, cells: {<row>: {<col>: cell}}, …}], looks}`. A cell holds what was typed or its formula, its look, and for a formula its last value. The writer of the room writes it, by `Workbook.save()`.
- Limits: 200 sheets, 100,000 rows and 2,000 columns a sheet, 500,000 cells; 5 MB for a file and 4 MB for a record's field.

### Formulas (`formula.ts`, `engine.ts`, `functions.ts`)
- **Typed and shown as names, kept as ids**: `=SUM(B2:B9)`, `=Costs!$B$7`. A row somebody inserts at the same moment cannot make a formula read the wrong cell, and a deleted cell gives `#REF!`.
- **122 functions**, answering as Excel's do. Every one is held to cases in `testdata/formulas.json`. One not known gives `#NAME?` and is kept as typed.
- **The engine works out only what a change reaches**, each formula once and after what it reads. A circle gives `#CIRC!`. `TODAY` and `NOW` go on each minute while somebody looks.
- **Numbers are the browser's**, shown to 15 digits. Money that must be exact is worked out by the application it belongs to, and only shown in a sheet.
- **How a number is shown** is Excel's own pattern (`format.ts`). *Jan 2027* typed is that month, a date, and fills on by months.

### The grid (`src/editors/sheet`)
- **`SheetController` (`src/sheets/controller.ts`) is everything a person does**: where they are, what they select, what they type and what each key does. It knows nothing of a page, so it is tested without one. `SheetGrid` draws it on a canvas, only the cells in view, in the theme's colours.
- Typing as in Excel and Google Sheets: Enter and Tab, F2, arrows with Shift and Ctrl, cells picked with the mouse while a formula is typed, names of functions offered with what they take. The fill handle, copy and paste to and from Excel and Google Sheets, find, formats, borders and colours, rows and columns put in, taken out, moved, resized, hidden and kept in view, several sheets, and what the selection adds up to.
- **Undo takes back one's own changes only.**
- On a phone the buttons are one row that scrolls, and a second tap types in a cell.
- A part beside the grid follows only what it shows (`useShown`), since drawing a toolbar takes longer than a key may.
- With 50,000 cells of which 10,000 are formulas, in a production build: 60 frames a second while scrolling, and 22 ms from a key to the picture at worst, while somebody else pastes 5,000 cells.

### Together
- **The room is the one Markdown and documents have**: `sheetContent` is its content (`CollabSession`), and the server relays it without reading it. The oldest connection writes the file a second after the typing pauses, five for a large one (`CollabContent.saveDelay`).
- **Each person's place** is in the room's awareness as `sheet`: what they have selected, by ids, and what they are typing, drawn in their colour with their name.
- What is typed while the connection is lost is kept, and joined when it is back.
- **Changed for every room**: a save's answer marks only what was sent as saved, and not what was typed since. A room's log is compacted once it has doubled; before, a document over 1 MB was sent whole at each change.

### On the server
- `features/text/sheet` reads the file: its cells' last values, and its text for search and for models. It works out no formula.
- **A Volume's file type `sheet`** opens in the grid, and is indexed and read as its text (`volumeservice.TextOf`). `kb.createNote` and `kb.edit` do not write one.
- **A record's `sheet` field** holds the same file, checked by `records.CheckValue`, and is edited in a room of the record's own (`doc.sheet {entity, id, field}`, `record.fieldEditor`), with the record's own access. Someone who may only read sees it read-only.

### Tested by
- `frontend/common/src/sheets/*.test.ts` (`yarn test`): the cases of every function, random edits against working everything out again, three people cut off from one another who end with one workbook, the keyboard, the clipboard, and 50,000 cells.
- `go test ./features/text/sheet ./features/records/... ./features/kb/...`.
- Forge's `documentation/walks/080a.cjs`: two people in two browsers.

### Not built
Rows that grow shorter again when their wrapped text is gone, sorting and filters, merged cells, conditional formats, a list to choose from in a cell, comments, version history, several separate selections, moving a sheet's tab with the mouse, copying a sheet, `RAND`, printing.

## Built in forge 80b-1: linked tables

Built 2026-12-28. A table in a sheet that is an application's records: typed in there and it is changed in the app, changed in the app and it is so in the sheet. The personal budget (83c-1) is the first to give one.

### For the application (`backend/features/sheets`)
- **Register a `sheets.Table`** on `sheets.Tables` from the app's own `wiring` file: a live query, a command, a query of the choices a person has (`Choices`), and the app it belongs to. `sheets.tables` tells the browser which there are for the tenant.
- **The query answers `sheets.Data`** for the params the sheet keeps, or null when there is no such thing for this person. Run `Data.Check` on it in the app's tests. It must answer the same to everyone who may read it, since each browser works out the sheet's formulas from it.
  - A column has an id, a name, and may have a type (`text`, `number`, `date`, `bool`), a number format and a width.
  - A row is a `line`, a `total`, or `new`: what is typed in a new row becomes a line once the columns it `needs` are there.
  - A cell is `typed`, `worked` (worked out), `changed` (worked out and typed over, with its `base`) or `fixed`, and may have a `note`.
  - Money and other exact numbers go as text, dates as `2027-01-31`. Ids are of letters, digits, `-` and `_`.
- **The command takes the params with a `sheets.Write` beside them**, everything one gesture did: `changes`, `add` (its `key` is the new line's id), `remove`, `restore`. Put `sheets.WriteSchema` in its schema. It keeps all of it or none, in one commit.
  - A change says what stood there as `seen`. Refuse it when `sheets.Same` says that something else does now: 1200 and 1200.00 are the same.
  - A null value empties a cell, and puts a changed one back to what is worked out.
  - Name a problem with `ChangePath`, `AddPath` or `RemovePath`, and the sheet shows it at the cell. Its message is read by the person who typed.
- **An app that makes a workbook of its own** puts only the table's entry in it: `extras: {"<x>": {table, name, params}}`, `<x>` of letters and digits. The table lays itself out when the workbook is opened.

### In the sheet (`src/sheets/linked.ts`)
- **`LinkedTables` lends the grid and the formulas the app's values.** They are never in the document, the room's messages or the file. A formula that reads one is saved without its last value, so search and models do not find it by that way either.
- **Each line has a row of its own whose id is made from the line's** (`laneId`). So a note or a formula beside a line goes with it when the app moves it, and two browsers that put in one new line's row put in the same one. A table grows downward and pushes what is under it. A line that goes leaves a note somebody wrote beside it under the table.
- **Read and typed in as the person looking.** One who may open the workbook and not the records sees the place with *Not shared with you*, and formulas over it give `#N/A` to them alone.
- **What is typed shows at once**, in italics until the app has it. A refusal says why, at the cell. Where somebody else's newer value stood in the way, *Use mine* sends it again over what is there now.
- **A block pasted is one command and one undo**, together with what the same gesture changed in the sheet. Undo sends the app the values from before, and is refused where somebody has typed since.
- **Formulas read it by name**: `=SUM(Plan[June])`, `=Plan[Rent, June]`, kept by ids. A column's name is its lines without its totals.

### On the screen
- *Put in a linked table* in the toolbar, where an app gives one. A table's menu takes the whole of it out of the sheet, and its records stay.
- Names of columns are shaded, totals bold, a cell typed over has a corner in the accent colour, a refused one is red, and the row for new lines says *Add a line…*.
- What there is to say of the cell one is on stands beside its text (under the grid on a phone): *Changed from 6,400.00* with *Put back*, *Worked out by …*, *Still needs Each month*.

### Tested by
- `src/sheets/linked.test.ts`: a made-up app with two browsers, one who is not let in, values looked for in the document, its messages and its file, and 500 lines by 14 columns changing live.
- `go test ./features/sheets`.
- Forge's `documentation/walks/080b-1.cjs`: two people and a phone, over an app the walk makes up.

### Not built
Any entity type as a table without an app giving it, sorting or filtering one in the sheet, choosing from a list in a cell.

## Built in forge 80a-4: Excel and .csv files

A file is brought in as sheets, and a spreadsheet is taken out as a file. What passes between the browser and the server is a **book** (`backend/features/text/xlsx/book.go`, `frontend/common/src/sheets/book.ts`): sheets of cells by place, with formulas as text. The server knows Excel's format and the browser knows what a formula means, and neither knows the other's part.

### On the server
- `features/text/xlsx` reads and writes `.xlsx` files with excelize (BSD-3-Clause), always in a child process (`xlsx.Child`, `FOUNDATION_XLSX_CHILD`, checked first in `cli/main.go`; forge's `cli` does the same). At most 10 MB, 160 MB unpacked and 45 seconds. A file it cannot read is an `ErrFile`, whose message is for the person.
- `POST /api/v1/sheets/excel/read` and `/write` (`features/sheets/excel.go`, `services/Sheets.ts`) take the one as the body and answer with the other. They need the permission reading any document needs, and keep nothing.
- What a book leaves out (`left`: charts, merged cells, notes, pivot tables, macros …) is named with its cells.

### In the browser (`src/sheets`)
- `fromBook` and `toBook`. A formula that cannot be worked out here keeps the value Excel last had, and is in `left`. Written out, each formula has its last value beside it, so that a program that works nothing out shows the figures too.
- `fromCsv` finds the file's letters (UTF-8, UTF-16, Windows), what stands between its cells, and for each column whether the day or the month comes first. **A cell that begins with `=` is a text**, and `toCsv` puts a `'` before a text another program would run.
- `Workbook.addFile` puts a file's sheets after those there, renamed where a name is taken (its formulas follow), as one change and so one undo.
- `placeOfLines` finds the cells that lines of the file's derived text come from, so a citation in the chat opens the sheet at them (`editors/sheet/arrivals.ts`).

### On the screen
- *Excel and .csv files* in the sheet's toolbar: *Download as an Excel file*, *Download this sheet as .csv*, *Add an Excel or .csv file…*. A reader has the two downloads. A file dropped on the sheet is added too.
- *Add PDF, Word, Excel and .csv files* in a Volume's toolbar, or files dropped on it: an Excel or .csv file becomes a spreadsheet of the folder and opens; none is written over.
- *Not everything in the file came through* says what did not, and where.

### Tested by
- `go test ./features/text/xlsx ./features/sheets`: a file made by openpyxl and the same saved again by LibreOffice, out and in again, damaged files, a file that unpacks to more than is allowed, and 500,000 cells. Where LibreOffice is installed, it opens what was written and must find the same figures.
- `src/sheets/files.test.ts`.
- Forge's `documentation/walks/080a-4.cjs`: two people, a reader and a phone.

### Not built
Charts (a sheet's own too, 80b-2), merged cells, notes, conditional colours and choices in a cell, in or out; the older `.xls`; linked tables as more than their figures in a file taken out.

## Built in forge 80b-2: charts

Built 2026-12-28. *Chart of the selected cells* in the toolbar makes a chart of what is selected, or of the block round the one cell one is in, and lays it over the sheet beside them.

### In the workbook (`src/sheets/charts.ts`)
- **A chart is two entries of its sheet's extras**: `<id>` says what it shows (`chart` its kind, `of` its cells by the ids of their rows and columns, `firstRow` and `firstCol` whether those are names, `by`, `title`), and `<id>/at` where it stands (the cell it hangs on, how far from it, its size). They are apart so that moving and renaming one at once keep both. The server keeps them as they are.
- **`figures` reads the cells when the chart is drawn**; no value is kept with it, so a linked table's figures never reach the file. Hidden and empty rows are left out, and so are a linked table's totals beside its lines. At most 500 points, and it is said when there are more.
- **It follows its cells** as a formula's range does: a row put in is in it, and a block whose edge is deleted ends at the next one. When all are gone the chart stays and says so. One that reaches a linked table's last line has later lines too.
- **Percents that stand after amounts are left out** of a chart made with one press, since on an axis of amounts they are a flat line at nothing; cells one selected are charted as selected. One put under its cells leaves a line free for their totals.
- `guess` says which row and column are names, which way it goes, and lines for dates. `drawingOf` makes seven and *Other* of more, and for a pie the first series, above zero.

### On the screen
- `editors/sheet/Charts.tsx` draws them in the grid's own pane, so they scroll with it. A chart is dragged and sized with the mouse, moved with the arrows (sized with Shift), deleted with Delete; a picked one's cells are outlined. Its title is typed in place, its kind is one press, the rest is in *Change what it shows*. On a phone it has one large corner to size it by.
- Its figures are a table for a screen reader.
- **`components/charts/ChartPicture.tsx` is the drawing**, for `mui.chart` and sheets alike. A legend now stands in the order the series were given, and a pie goes clockwise from the top.

### Tested by
- `src/sheets/charts.test.ts`, and a chart of a linked table in `linked.test.ts`.
- Forge's `documentation/walks/080b-2.cjs`: two people and a phone.

### Not built
Charts in an Excel file, which says *Without the charts*; charts of another sheet's cells or of several blocks; a chart's own colours and axis limits.

## Built in forge 80b-3: the chat on a sheet

Built 2026-12-28. A model reads a sheet's cells with the formulas behind them, and proposes changes that wait in the sheet until a person takes or leaves them. *These cells* in the chat are the ones selected in the open sheet.

### The tools (`features/kb/tools/Sheets.go`)
- **`sheets.read {path, cells?}`** gives what the cells show, as a table with column letters and row numbers, the formulas (one copied down is told once, for all its cells) and the workbook's `version`. At most 5,000 cells and 200 formulas at once; it says which cells to read for the rest. What it read is cited, and a citation opens the sheet at the cells.
- **`sheets.propose {path, version, changes: [{cells, value, format?}]}`**: a value is what a person would type, and a formula for a block is written for its first cell. At most 500 cells. It asks nothing first, since it changes nothing.
- Both take the path as the workbench context gives it, without `.sheet.json`. A Volume closed to AI is not read. They are found with `tools.find`, not always sent.
- **The server works out no formula**, so neither tool says what a proposal would come to; that is seen in the sheet.

### A proposal (`src/sheets/proposals.ts`, `features/text/sheet/linked.go`)
- **It is one extra of its sheet per cell** (`~<column>.<row>`): what is proposed, what the cell held then, who proposed it and in which ask. The cell keeps what it holds, and so does everything worked out from it.
- **It goes in through the sheet's room** (`collabservice.ProposeCells`), done by a browser that has the sheet open, or in the file when nobody has. `version` is a hash of the sheets, rows and columns, not of what cells hold: a row put in since refuses the whole proposal (*read it again*), a figure typed since does not.
- **A cell changed since is not written over**: *Take all* leaves it, and *Take anyway* takes it.
- `preview` works out what the cells would come to in a copy of the workbook. Taking is one change and so one undo, which puts the proposal back.

### An app's table and AI
**`sheets.Table.ForModel(args, params)`** gives a table's `sheets.Data` to a model that reads for the caller, or an error whose words tell a person why not. **Without it a model is told only that the table is there.** An app sets it to its own switch, and checks there what the caller may read, as its query does. A formula over an app's table shows as `?`, since its figure is worked out only in an open sheet. No cell of such a table can be proposed for.

### On the screen
- A cell with a proposal shows the new value on green, one that would be emptied is struck through, and one changed since has a corner. Beside its text (under the grid on a phone) stands *The chat proposes =B3/B2-1. Now empty*, with *Take* and *Leave*.
- A bar over the grid says how many there are, goes from one to the next, and has *Leave all* and *Take all*. A reader sees them and has no buttons.

### Tested by
- `src/sheets/proposals.test.ts` and `go test ./features/text/sheet ./features/kb/tools ./features/kb/services/collabservice/...`. Both sides read `testdata/names.json`, so that Go names cells and formulas as the browser does.
- Forge's `documentation/walks/080b-3.cjs`, with a scripted model: two people and a phone.
- The whole iteration at once: `documentation/walks/080-whole.cjs`, a chart, proposals, 50,000 cells typed in by two people, and out as an Excel file and in again with the same formulas and figures.

### Not built
A record's `sheet` field in these tools (Volume files only); making a new sheet, a chart or a format alone from the chat; proposals in a file taken out as Excel or .csv. What is typed in an open sheet is read once it is saved, a second or so later.

## Changed in forge 83c-1: the first application's tables

- **A gesture's command has a target of its own**, a new record id: an application's command must have one. Its params, not its target, say what the table is of.
- A column of type `date` without a format is shown as `2027-01-31`.
- **Refusals from a command graph reach their cells** through *Reject*'s **Problems** ([Live.md](Live.md)).
- **Compare `seen` with records read by id**, with *Get records* ([Records.md](Records.md)), never with a query's: a query may not have what somebody else typed a moment before, and the later of two people would be told nothing, or something that means nothing to them.
- Budget is the first application with tables ([Budget.md](Budget.md)); start from its `wiring/budget.go`, `budget/sheet` and the graphs `cmd-budget-sheet-plan` and `qry-budget-sheetPlan`.

## Changed in forge 89n

A spreadsheet is made, found, renamed and deleted from *Files* in the main menu ([VolumeFiles.md](VolumeFiles.md#built-in-forge-89n-files-and-renaming-and-deleting-what-is-made-here)).
