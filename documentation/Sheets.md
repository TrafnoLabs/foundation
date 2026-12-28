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
