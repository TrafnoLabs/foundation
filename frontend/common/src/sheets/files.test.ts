// What comes in from Excel and .csv files, and goes out as them. The files
// themselves are read and written by the server (backend features/text/xlsx,
// whose tests open them in other programs).

import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { fromBook, toBook, type Book, type BookCell } from './book.ts'
import { display } from './clip.ts'
import { said } from './left.ts'
import { placeOfLines } from './lines.ts'
import { fromCsv, toCsv } from './csv.ts'
import { chance, randomFormula, small } from './testing.ts'
import { isError } from './values.ts'
import { emptyFile, Workbook, type SheetFile } from './workbook.ts'

function opened(file: SheetFile): Workbook {
  const w = new Workbook()
  assert.ok(w.load(JSON.stringify(file)))
  return w
}

const cell = (w: Workbook, name: string, sheet = 0) => {
  const m = /^([A-Z])(\d+)$/.exec(name)!
  const id = w.sheets()[sheet].id
  return { sheet: id, col: w.colId(id, m[1].charCodeAt(0) - 65)!, row: w.rowId(id, Number(m[2]) - 1)! }
}
const shows = (w: Workbook, name: string, sheet = 0) => display(w, cell(w, name, sheet))
const types = (w: Workbook, name: string, sheet = 0) => w.editText(cell(w, name, sheet))
const csv = (text: string, name = 'Data') => {
  const file = fromCsv(new TextEncoder().encode(text), name)
  assert.ok(typeof file !== 'string', String(file))
  return opened(file)
}

const book: Book = {
  looks: [{ n: '"$"#,##0.00' }, { b: true, bg: '#1f4e79' }, { n: 'm/d/yyyy' }, { b: true, n: '0%' }],
  names: [{ name: 'Rate', means: 'Assumptions!$B$1' }, { name: 'Rate', means: 'Budget!$A$9', sheet: 'Budget' }, { name: 'Tax', means: '0.0825' }],
  left: [{ what: 'chart', sheet: 'Budget', cells: ['H2'], count: 1 }],
  sheets: [
    {
      name: 'Budget', freezeRows: 1, freezeCols: 1,
      cols: [{ from: 0, to: 0, size: 180 }, { from: 3, to: 4, hidden: true }, { from: 5, to: 5, look: 1 }],
      rows: [{ from: 0, to: 0, size: 40 }],
      cells: [
        [0, 0, 1, 'Line'], [0, 1, 1, 'Jan'], [0, 5, 1, 'bold'], [1, 5, -1, 'plain'], [2, 5, 0, 3],
        [1, 0, -1, 'Rent'], [1, 1, 0, 1300], [2, 0, -1, 'Food'], [2, 1, 0, 612.4],
        [3, 1, 0, 1912.4, 'SUM(B2:B3)'], [4, 1, -1, null, 'Assumptions!$B$1*Rate'], [5, 1, 2, 46391],
        [6, 1, -1, 'Feb', '_xlfn.IFS(B2>9999,"Jan",TRUE,"Feb")'],
        [7, 1, -1, 44, 'SUMPRODUCT((B2:B3>700)*{1;1})'], [7, 2, -1, 7, 'WEBSERVICE("https://example.com")'], [7, 3, -1, 8, 'B2*Tax'], [7, 4, -1, 9, '[1]Other!A1+1'],
        [8, 0, -1, 2], [8, 1, -1, { e: '#N/A' }], [8, 2, -1, { e: '#DIV/0!' }, 'B2/0'], [8, 3, -1, 5, 'Table1[Amount]'],
        [9, 0, -1, 0, 'ZZ900+Later!AB300'], [9, 1, -1, 0, 'SUM(E:E)-SUM(E5:E10000)'],
      ],
    },
    { name: 'Assumptions', cells: [[0, 0, -1, 'Rate'], [0, 1, -1, 85]] },
    { name: 'Later', hidden: true, cells: [[0, 0, -1, true]] },
  ],
}

test('an Excel file comes in with its formulas, looks and sizes', () => {
  const { file, left } = fromBook(structuredClone(book))
  const w = opened(file)
  assert.deepEqual(w.sheets().map((s) => [s.name, s.freezeRows, s.freezeCols]), [['Budget', 1, 1], ['Assumptions', 0, 0], ['Later', 0, 0]])
  assert.equal(types(w, 'B4'), '=SUM(B2:B3)')
  assert.equal(shows(w, 'B4'), '$1,912.40')
  assert.equal(types(w, 'B5'), '=Assumptions!$B$1*Budget!$A$9') // the sheet's own Rate, before the workbook's
  assert.equal(shows(w, 'B5'), '170')
  assert.equal(shows(w, 'B6'), '1/4/2027')
  assert.equal(types(w, 'B7'), '=IFS(B2>9999,"Jan",TRUE,"Feb")')
  assert.equal(shows(w, 'C9'), '#DIV/0!')
  assert.equal(shows(w, 'B9'), '#N/A')
  assert.equal(shows(w, 'A10'), '0', 'a cell far past the last one is there')
  assert.equal(shows(w, 'B10'), '0', 'a block past the last row stops there')
  // what cannot be worked out here keeps what Excel had, and is told
  for (const [at, v] of [['B8', '44'], ['C8', '7'], ['D8', '8'], ['E8', '9'], ['D9', '5']]) assert.equal(types(w, at), v, at)
  assert.deepEqual(left, [
    { what: 'chart', sheet: 'Budget', cells: ['H2'], count: 1 },
    { what: 'formula', sheet: 'Budget', cells: ['B8', 'C8', 'D8', 'E8', 'D9'], count: 5 },
    { what: 'hiddenSheet', sheet: 'Later' },
  ])
  const id = w.sheets()[0].id
  assert.deepEqual(w.lane(id, 'cols', w.colId(id, 0)!), { size: 180 })
  assert.deepEqual(w.lane(id, 'cols', w.colId(id, 4)!), { hidden: true })
  assert.deepEqual(w.look(cell(w, 'F1')), book.looks![1])
  assert.deepEqual(w.look(cell(w, 'F2')), {}, 'plain in a bold column')
  assert.deepEqual(w.look(cell(w, 'F3')), book.looks![0])
  assert.deepEqual(w.look(cell(w, 'F9')), book.looks![1], 'an empty one takes the column’s')
})

test('days that count from 1904 are the same days here', () => {
  const w = opened(fromBook({ from1904: true, looks: [{ n: 'm/d/yyyy' }], sheets: [{ name: 'A', cells: [[0, 0, 0, 44929], [0, 1, -1, 44929]] }] }).file)
  assert.equal(shows(w, 'A1'), '1/4/2027')
  assert.equal(shows(w, 'B1'), '44929')
})

test('a workbook goes out as Excel names things', () => {
  const w = opened(emptyFile('Plan/2027'))
  const second = w.addSheet("It's 1")
  w.addSheet('History')
  w.type(cell(w, 'A1'), '1300')
  w.type(cell(w, 'A2'), '=A1*2')
  w.type(cell(w, 'A3'), "=XLOOKUP(1300;A1:A2;A1:A2)&'It''s 1'!A1")
  w.type(cell(w, 'A4'), '=A4+1') // round in a circle
  w.type(cell(w, 'A5'), '=NOSUCH(1)')
  w.type(cell(w, 'A6'), '=SUM(')
  w.type(cell(w, 'A7'), "'=text")
  w.type(cell(w, 'A8'), '=1/0')
  w.type(cell(w, 'A9'), '=ROUND()')
  w.type(cell(w, 'A1', 1), '1/4/2027')
  w.setLane(second, 'cols', [w.colId(second, 0)!, w.colId(second, 1)!], { size: 200, look: { b: true } })
  const b = toBook(w)
  assert.deepEqual(b.sheets.map((s) => s.name), ['Plan 2027', "It's 1", 'History (2)'])
  assert.deepEqual(b.sheets[0].cells, [
    [0, 0, -1, 1300], [1, 0, -1, 2600, 'A1*2'], [2, 0, -1, '130046391', "_xlfn.XLOOKUP(1300,A1:A2,A1:A2)&'It''s 1'!A1"],
    [3, 0, -1, null, 'A4+1'], [4, 0, -1, { e: '#NAME?' }], [5, 0, -1, '#ERROR!'], [6, 0, -1, '=text'], [7, 0, -1, null, '1/0'], [8, 0, -1, '#ERROR!'],
  ] satisfies BookCell[])
  assert.deepEqual(b.sheets[1].cols, [{ from: 0, to: 1, size: 200, look: b.looks!.findIndex((l) => l.b && !l.n) }])
  assert.deepEqual(b.looks![b.sheets[1].cells[0][2]], { b: true, n: 'm/d/yyyy' })
})

test('out and in again, everything is the same', () => {
  for (let seed = 1; seed <= 12; seed++) {
    const c = chance(seed)
    const w = small(20, 8)
    for (const s of w.sheets()) {
      for (let i = 0; i < 60; i++) {
        const at = { sheet: s.id, col: w.colId(s.id, c.below(8))!, row: w.rowId(s.id, c.below(20))! }
        w.type(at, c.pick([() => String(c.below(1000) / 4), () => 'word', () => '12.5%', () => '$1,200', () => '2/3/2027', () => 'TRUE', () => randomFormula(w, c, s.id)])())
        if (c.below(6) === 0) w.setLook([at], c.pick([{ b: true }, { bg: '#ffeecc' }, { al: 'center' }, { n: '0.000' }]))
      }
      w.setLane(s.id, c.pick(['rows', 'cols'] as const), ['2'], c.pick([{ size: 60 }, { hidden: true }, { look: { b: true, i: true } }]))
      w.freeze(s.id, c.below(3), c.below(3))
    }
    const { file, left } = fromBook(JSON.parse(JSON.stringify(toBook(w))) as Book)
    assert.deepEqual(left, [])
    const again = opened(file)
    w.sheets().forEach((s, n) => {
      assert.deepEqual({ ...again.sheets()[n], id: '', rank: '' }, { ...s, id: '', rank: '' })
      for (let row = 0; row < 20; row++) {
        for (let col = 0; col < 8; col++) {
          const [a, b] = [w, again].map((x) => ({ sheet: x.sheets()[n].id, col: x.colId(x.sheets()[n].id, col)!, row: x.rowId(x.sheets()[n].id, row)! }))
          const where = `seed ${seed}, sheet ${n}, row ${row}, column ${col}`
          assert.deepEqual(again.look(b), w.look(a), where)
          const v = w.value(a)
          // a circle has no words in Excel, and what reads one is as it was
          if (isError(v)) continue
          const text = w.editText(a)
          assert.equal(again.editText(b), text, where)
          if (!/SUM|COUNTA/.test(text) || !/:[A-Z]+\d+/.test(text)) assert.equal(display(again, b), display(w, a), where)
        }
      }
    })
  }
})

test('sheets brought in are one thing to undo, and an empty workbook becomes the file', () => {
  const { file } = fromBook(structuredClone(book))
  const w = opened(emptyFile())
  assert.equal(w.addFile(file), undefined)
  assert.deepEqual(w.sheets().map((s) => s.name), ['Budget', 'Assumptions', 'Later'])
  assert.equal(shows(w, 'B4'), '$1,912.40')
  assert.equal(typeof w.addFile(file), 'string', 'the very same sheets, not twice')
  assert.equal(w.addFile(fromBook(structuredClone(book)).file), undefined)
  assert.deepEqual(w.sheets().map((s) => s.name), ['Budget', 'Assumptions', 'Later', 'Budget (2)', 'Assumptions (2)', 'Later (2)'])
  w.type(cell(w, 'B2'), '1000')
  assert.equal(shows(w, 'B4'), '$1,612.40')
  assert.equal(shows(w, 'B4', 3), '$1,912.40', 'a copy reads its own sheets')
  assert.equal(types(w, 'B5', 3), "='Assumptions (2)'!$B$1*'Budget (2)'!$A$9")
  w.undo.undo()
  w.undo.undo()
  assert.deepEqual(w.sheets().map((s) => s.name), ['Budget', 'Assumptions', 'Later'])
  w.undo.undo()
  assert.deepEqual(w.sheets().map((s) => s.name), ['Sheet1'])
  w.undo.redo()
  assert.equal(shows(w, 'B4'), '$1,912.40')
  assert.equal(new Workbook().addFile({ format: 1, sheets: [] }), 'this is no workbook')
})

test('a .csv is read as its columns say', () => {
  const w = csv('Name,When,Amount,Zip,Card,Note\r\nRent,1/4/2027,"$1,300.00",02134,4111111111111111,"two\nlines, ""kept"""\r\nFood,12/30/2027,(612.40),10001,1,=1+1\r\nPart,3 Jan,12%,1E5,TRUE,\'-x\r\n')
  assert.deepEqual(['A2', 'B2', 'C2', 'D2', 'E2', 'F2'].map((a) => shows(w, a)), ['Rent', '1/4/2027', '$1,300.00', '02134', '4111111111111111', 'two\nlines, "kept"'])
  assert.equal(w.value(cell(w, 'B2')), 46391)
  assert.equal(w.value(cell(w, 'C3')), -612.4)
  assert.equal(w.value(cell(w, 'F3')), '=1+1', 'a formula in a .csv is only its words')
  assert.deepEqual(['B4', 'C4', 'D4', 'E4', 'F4'].map((a) => w.value(cell(w, a))), ['3 Jan', 0.12, '1E5', true, '-x'])
  assert.equal(w.sheets()[0].name, 'Data')
})

test('a .csv from elsewhere: other letters, other marks, the day first', () => {
  const w = csv('Quand;Combien\n31/01/2027;1.234,50\n4/2/2027;7,5\n')
  assert.equal(w.value(cell(w, 'B2')), 1234.5)
  assert.equal(w.value(cell(w, 'B3')), 7.5)
  assert.equal(shows(w, 'A3'), '4/2/2027')
  assert.equal(w.value(cell(w, 'A3')), 46391 + 31, 'the 4th of February')
  assert.equal(shows(csv('a\tb\n1\t2'), 'B2'), '2')
  assert.equal(shows(csv('a|b|c\n1,5|2|3'), 'B1'), 'b')
  assert.equal(shows(csv('just words\nand more, of them\n'), 'A1'), 'just words')
  assert.equal(shows(opened(fromCsv(new Uint8Array([0x63, 0x61, 0x66, 0xe9]), 'x') as SheetFile), 'A1'), 'café')
  assert.equal(shows(opened(fromCsv(new Uint8Array([0xff, 0xfe, 0x61, 0, 0x2c, 0, 0xe9, 0]), 'x') as SheetFile), 'B1'), 'é')
  assert.equal(fromCsv(new Uint8Array([0x50, 0x4b, 3, 4, 0, 0]), 'x'), 'This is not a text file')
  assert.match(fromCsv(new TextEncoder().encode('a\n'.repeat(100_001)), 'x') as string, /100,001 rows/)
})

test('a sheet goes out as a .csv as it is shown, and runs nothing', () => {
  const w = opened(emptyFile())
  w.type(cell(w, 'A1'), '$1,300.00')
  w.type(cell(w, 'B2'), "'=HYPERLINK(\"http://x\")")
  w.type(cell(w, 'C2'), '-5')
  w.type(cell(w, 'A3'), 'a "b", c')
  w.type(cell(w, 'B3'), "'-")
  w.type(cell(w, 'C3'), "'+15551234567")
  const out = toCsv(w, w.sheets()[0].id)
  assert.equal(out, '\ufeff"$1,300.00",,\r\n,"\'=HYPERLINK(""http://x"")",-5\r\n"a ""b"", c",-,+15551234567\r\n')
  const again = opened(fromCsv(new TextEncoder().encode(out), 'x') as SheetFile)
  assert.equal(again.value(cell(again, 'B2')), '=HYPERLINK("http://x")')
  assert.equal(again.value(cell(again, 'A1')), 1300)
})

// The lines are those the server's own test names (backend features/text/sheet)
test('a line of the workbook’s text is a row of it', () => {
  const w = new Workbook()
  assert.ok(w.load(readFileSync(new URL('../../../../backend/features/text/sheet/testdata/budget.sheet.json', import.meta.url), 'utf8')))
  const [costs, notes] = w.sheetIds()
  const at = (from: number, to?: number) => {
    const e = placeOfLines(w, from, to)
    return e && [e.sheet, e.row0 + 1, e.row1 + 1, e.col1]
  }
  assert.deepEqual(at(5), [costs, 1, 1, 2])
  assert.deepEqual(at(8), [costs, 5, 5, 2], 'the empty row 4 has no line')
  assert.deepEqual(at(6, 9), [costs, 2, 6, 2])
  assert.deepEqual(at(1), [costs, 1, 1, 0])
  assert.deepEqual(at(11), [notes, 1, 1, 0])
  assert.deepEqual(at(1, 11), [costs, 1, 6, 2])
  assert.equal(at(40), undefined)
})

test('what did not come through is said with where it was', () => {
  assert.deepEqual(said([
    { what: 'chart', sheet: 'Budget', cells: ['H2'], count: 1 }, { what: 'macros' }, { what: 'hiddenSheet', sheet: 'Later' },
    { what: 'formula', sheet: 'Budget', cells: ['A1', 'A2', 'A3', 'A4', 'A5', 'A6'], count: 1200 }, { what: 'chart', sheet: 'Two', cells: ['A1'], count: 1 },
  ]).map((s) => [s.what.split('.')[0], ...s.where]), [
    ['Formulas that cannot be worked out here', 'Budget: A1, A2, A3, A4, A5 and 1,195 more'], ['Macros'], ['Charts', 'Budget: H2', 'Two: A1'], ['Sheets that were hidden, and are shown here', 'Later'],
  ])
})
