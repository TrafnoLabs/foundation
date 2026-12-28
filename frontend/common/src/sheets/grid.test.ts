// The keyboard, the clipboard, filling on and moving cells, without a page
import assert from 'node:assert/strict'
import { test } from 'node:test'
import * as Y from 'yjs'
import { cellName } from './address.ts'
import { Axis } from './axis.ts'
import { asHtml, asText, border, clipMark, copy, display, fill, goOn, moveCells, nameOf, paste, pasteText, readHtml, readText, stats, style } from './clip.ts'
import { SheetController, type Key } from './controller.ts'
import { dateSerial } from './values.ts'
import { small } from './testing.ts'
import { Workbook } from './workbook.ts'

function book(cells: Record<string, string>, rows = 12, cols = 6) {
  const w = small(rows, cols)
  const c = new SheetController(w)
  c.shown = (at) => String(w.value(at) ?? '')
  for (const [name, text] of Object.entries(cells)) w.type(cell(w, name), text)
  w.undo.clear()
  return { w, c }
}
function cell(w: Workbook, name: string, sheet = w.sheetIds()[0]) {
  const m = /^([A-Z])(\d+)$/.exec(name)!
  return { sheet, col: w.colId(sheet, m[1].charCodeAt(0) - 65)!, row: w.rowId(sheet, Number(m[2]) - 1)! }
}
const block = (w: Workbook, a: string, b = a, sheet = w.sheetIds()[0]) => {
  const at = (n: string) => [n.charCodeAt(0) - 65, Number(n.slice(1)) - 1]
  return { sheet, col0: at(a)[0], row0: at(a)[1], col1: at(b)[0], row1: at(b)[1] }
}
const press = (c: SheetController, ...keys: (string | Key)[]) => {
  for (const k of keys) c.key(typeof k === 'string' ? { key: k } : k)
}
const where = (c: SheetController) => nameOf(c.range, c.selection.how)
const here = (c: SheetController) => cellName(c.selection.active.c, c.selection.active.r)
const text = (w: Workbook, name: string, sheet?: string) => w.editText(cell(w, name, sheet))

test('where each key leads', () => {
  const cells = { A1: 'x', B1: 'x', C1: 'x', E1: 'x', A2: 'x', A3: 'x', A7: 'x', D9: 'x' }
  const table: [string, (string | Key)[], string][] = [
    ['B2', ['ArrowDown'], 'B3'], ['B2', ['ArrowUp', 'ArrowUp'], 'B1'], ['B2', ['ArrowLeft', 'ArrowLeft'], 'A2'], ['B2', ['ArrowRight'], 'C2'],
    ['F12', ['ArrowDown', 'ArrowRight'], 'F12'],
    ['B2', [{ key: 'ArrowDown', shift: true }, { key: 'ArrowRight', shift: true }], 'B2:C3'],
    ['B2', [{ key: 'ArrowUp', shift: true }, { key: 'ArrowLeft', shift: true }], 'A1:B2'],
    ['A1', [{ key: 'ArrowDown', ctrl: true }], 'A3'], ['A3', [{ key: 'ArrowDown', ctrl: true }], 'A7'], ['A7', [{ key: 'ArrowDown', ctrl: true }], 'A12'],
    ['A12', [{ key: 'ArrowUp', ctrl: true }], 'A7'], ['A1', [{ key: 'ArrowRight', ctrl: true }], 'C1'], ['C1', [{ key: 'ArrowRight', ctrl: true }], 'E1'],
    ['A1', [{ key: 'ArrowDown', ctrl: true, shift: true }], 'A1:A3'],
    ['D5', ['Home'], 'A5'], ['B1', ['End'], 'E1'], ['D5', [{ key: 'Home', ctrl: true }], 'A1'], ['A1', [{ key: 'End', ctrl: true }], 'E9'],
    ['B2', ['Tab'], 'C2'], ['B2', [{ key: 'Tab', shift: true }], 'A2'], ['B2', ['Enter'], 'B3'], ['B2', [{ key: 'Enter', shift: true }], 'B1'],
    ['B2', ['Tab', 'Tab', 'Enter'], 'B3'], // back under where the Tabs began
    ['B2', ['Tab', 'ArrowDown', 'Enter'], 'C4'],
    ['A1', ['PageDown'], 'A8'], ['A12', ['PageUp'], 'A5'],
    ['B2', [{ key: 'a', ctrl: true }], 'A1:F12'], ['B2', [{ key: ' ', ctrl: true }], 'B:B'], ['B2', [{ key: ' ', shift: true }], '2:2'],
  ]
  for (const [from, keys, to] of table) {
    const { w, c } = book(cells)
    c.view = { rows: 8, width: 0, height: 0 }
    c.selectRange(block(w, from))
    press(c, ...keys)
    assert.equal(where(c), to, `${from} ${JSON.stringify(keys)}`)
  }
})

test('Enter and Tab go round inside what is selected, and pass over what is hidden', () => {
  const { w, c } = book({})
  c.selectRange(block(w, 'B2', 'C3'))
  const seen = () => (press(c, 'Tab'), here(c))
  assert.deepEqual([seen(), seen(), seen(), seen()], ['C2', 'B3', 'C3', 'B2'])
  press(c, 'Enter')
  assert.equal(here(c), 'B3')
  press(c, 'Enter')
  assert.equal(here(c), 'C2')
  assert.equal(where(c), 'B2:C3')
  w.setLane(c.sheet, 'rows', [w.rowId(c.sheet, 2)!], { hidden: true })
  c.selectRange(block(w, 'A2'))
  press(c, 'ArrowDown')
  assert.equal(where(c), 'A4')
})

test('typing, leaving and changing a cell', () => {
  const { w, c } = book({ A1: '5' })
  c.typed('1', [1, 1])
  c.typed('12', [2, 2])
  assert.ok(c.editing?.over)
  press(c, 'ArrowDown') // typed over: an arrow leaves it
  assert.equal(text(w, 'A1'), '12')
  assert.equal(where(c), 'A2')
  press(c, 'ArrowUp', 'F2')
  assert.equal(c.editing?.text, '12')
  assert.equal(c.key({ key: 'ArrowLeft' }), false) // changing it: the arrow is the text's
  c.typed('123', [3, 3])
  press(c, 'Escape')
  assert.equal(text(w, 'A1'), '12')
  press(c, 'F2')
  c.typed('two', [3, 3])
  press(c, { key: 'Enter', alt: true })
  assert.equal(c.editing?.text, 'two\n')
  press(c, 'Tab')
  assert.equal(where(c), 'B1')
  press(c, 'ArrowLeft', 'Delete')
  assert.equal(text(w, 'A1'), '')
  press(c, { key: 'z', ctrl: true })
  assert.equal(text(w, 'A1'), 'two\n')
  assert.equal(where(c), 'A1')
  c.readOnly = true
  press(c, 'Delete', 'F2', { key: 'b', ctrl: true })
  assert.equal(c.editing, undefined)
  assert.equal(text(w, 'A1'), 'two\n')
})

test('naming cells in a formula with the mouse and the arrows', () => {
  const { w, c } = book({ A1: '2', A2: '3', B1: '4' })
  const two = w.sheetIds()[1]
  c.selectRange(block(w, 'C3'))
  c.typed('=', [1, 1])
  assert.ok(c.picks)
  press(c, 'ArrowUp')
  assert.equal(c.editing?.text, '=C2')
  press(c, 'ArrowUp', 'ArrowLeft')
  assert.equal(c.editing?.text, '=B1')
  c.typed('=B1+SUM(', [8, 8])
  c.pick(0, 0)
  c.pick(0, 1, true)
  assert.equal(c.editing?.text, '=B1+SUM(A1:A2')
  assert.deepEqual(c.refs().map((r) => [r.start, r.end, r.colour]), [[1, 3, 0], [8, 13, 1]])
  assert.equal(c.inside, 'SUM')
  press(c, 'F4')
  assert.equal(c.editing?.text, '=B1+SUM($A$1:$A$2')
  press(c, 'Enter')
  assert.equal(text(w, 'C3'), '=B1+SUM($A$1:$A$2)')
  assert.equal(w.value(cell(w, 'C3')), 9)
  // on another sheet, and back when done
  c.typed('=1+', [3, 3])
  c.open(two)
  c.pick(1, 1)
  c.pick(1, 0, false, 'cols')
  assert.equal(c.editing?.text, '=1+Two!B:B')
  press(c, 'Enter')
  assert.equal(c.sheet, w.sheetIds()[0])
  // not in the middle of a word or a text
  c.typed('="a,', [4, 4])
  assert.equal(c.picks, false)
  c.typed('=SU', [3, 3])
  assert.equal(c.picks, false)
  assert.deepEqual(c.word, { start: 1, text: 'SU' })
  c.useFunction('SUM')
  assert.equal(c.editing?.text, '=SUM(')
  press(c, 'Escape')
})

test('what Excel and Google Sheets put on the clipboard', () => {
  assert.deepEqual(readText('Item\tCost\r\nRent\t$1,200.00\r\n'), [['Item', 'Cost'], ['Rent', '$1,200.00']])
  assert.deepEqual(readText('"two\nlines"\t"say ""hi"""\nplain "quote"\t'), [['two\nlines', 'say "hi"'], ['plain "quote"', '']])
  assert.deepEqual(readText('a,"b,c"\n', ','), [['a', 'b,c']])
  assert.deepEqual(readText('"unclosed\tx'), [['"unclosed', 'x']])
  const { w, c } = book({}, 3, 2)
  c.selectRange(block(w, 'B3'))
  c.pasteText(readText('Rent\t$1,200.00\t5%\nFood\t(80.50)\t=C3*2'))
  assert.equal(where(c), 'B3:D4') // the sheet grew
  assert.equal(w.value(cell(w, 'C3')), 1200)
  assert.equal(w.look(cell(w, 'C3')).n, '"$"#,##0.00')
  assert.equal(w.value(cell(w, 'C4')), -80.5)
  assert.equal(w.value(cell(w, 'D3')), 0.05)
  assert.equal(w.value(cell(w, 'D4')), 2400)
  assert.equal(asText(w, block(w, 'B3', 'D4')), 'Rent\t$1,200.00\t5%\nFood\t(80.50)\t$2,400.00'.replace('(80.50)', String(show(w, 'C4'))))
  press(c, { key: 'z', ctrl: true })
  assert.equal(text(w, 'B3'), '')
})
const show = (w: Workbook, name: string) => asText(w, block(w, name))

test('copying keeps what a formula means, and cutting takes its readers along', () => {
  const { w, c } = book({ A1: '1', A2: '2', B1: '=A1*10', D1: '=SUM(A1:A2)', E1: '=A1', F1: '=$A$1' })
  c.selectRange(block(w, 'B1'))
  const clip = c.copy()
  c.selectRange(block(w, 'B2', 'B3'))
  c.paste(clip)
  assert.deepEqual([text(w, 'B2'), text(w, 'B3')], ['=A2*10', '=A3*10'])
  c.selectRange(block(w, 'C2'))
  c.paste(clip, 'values')
  assert.equal(text(w, 'C2'), '10')
  // cut A1:B1 to A5: the cells that read them follow
  c.selectRange(block(w, 'A1', 'B1'))
  const cut = c.copy(true)
  c.selectRange(block(w, 'A5'))
  c.paste(cut)
  assert.deepEqual(['A1', 'A5', 'B5', 'E1', 'F1', 'D1'].map((n) => text(w, n)), ['', '1', '=A5*10', '=A5', '=$A$5', '=SUM(A1:A2)'])
  press(c, { key: 'z', ctrl: true })
  assert.deepEqual(['A1', 'A5', 'B1', 'E1'].map((n) => text(w, n)), ['1', '', '=A1*10', '=A1'])
  // over its own part, and to another sheet
  moveCells(w, copy(w, block(w, 'A1', 'A2'), 'x', true).cut!, block(w, 'A2', 'A3'))
  assert.deepEqual(['A1', 'A2', 'A3', 'D1', 'B1'].map((n) => text(w, n)), ['', '1', '2', '=SUM(A2:A3)', '=A2*10'])
  const two = w.sheetIds()[1]
  moveCells(w, copy(w, block(w, 'B1'), 'x', true).cut!, block(w, 'C3', 'C3', two))
  assert.equal(text(w, 'C3', two), '=One!A2*10')
  assert.equal(w.value(cell(w, 'C3', two)), 10)
  moveCells(w, copy(w, block(w, 'A2', 'A3'), 'x', true).cut!, block(w, 'A1', 'A2', two))
  assert.equal(text(w, 'D1'), '=SUM(Two!A1:A2)')
  assert.equal(text(w, 'C3', two), '=A1*10')
  assert.equal(w.value(cell(w, 'D1')), 3)
})

test('a copy from another window brings its formulas and looks, and nothing else', () => {
  const { w } = book({ B2: '=A2+1', C2: '3' })
  style(w, block(w, 'C2'), 'cells', { b: true, bg: '#ffee00' })
  const html = asHtml(w, copy(w, block(w, 'B2', 'C2'), 'here'))
  const raw = new RegExp(`${clipMark}="([^"]*)"`).exec(html)![1].replaceAll('&quot;', '"').replaceAll('&lt;', '<').replaceAll('&gt;', '>').replaceAll('&amp;', '&')
  const other = book({}).w
  paste(other, readHtml(raw)!, block(other, 'C4'), 'all', false)
  assert.equal(text(other, 'C4'), '=B4+1')
  assert.deepEqual([other.value(cell(other, 'D4')), other.look(cell(other, 'D4'))], [3, { b: true, bg: '#ffee00' }])
  assert.equal(readHtml('{"id":"x"}'), undefined)
  const bad = readHtml(JSON.stringify({ id: 'x', at: { sheet: 's', col: 0, row: 0 }, cells: [[{ v: { f: 1 }, l: { bg: 'url(x)', n: 5, b: 1 } }]] }))
  assert.deepEqual(bad!.cells, [[{ l: { b: true } }]])
})

test('filling on', () => {
  const next = (from: (number | string)[], date = false) => [1, 2, 3].map(goOn(from, date))
  assert.deepEqual(next([5]), [5, 5, 5])
  assert.deepEqual(next([1, 2]), [3, 4, 5])
  assert.deepEqual(next([0.1, 0.2]), [0.3, 0.4, 0.5])
  assert.deepEqual(next(['Week 1']), ['Week 2', 'Week 3', 'Week 4'])
  assert.deepEqual(next(['Q08', 'Q09']), ['Q10', 'Q11', 'Q12'])
  assert.deepEqual(next(['Nov']), ['Dec', 'Jan', 'Feb'])
  assert.deepEqual(next(['monday', 'Wednesday']), ['Friday', 'Sunday', 'Tuesday'])
  assert.deepEqual(next(['a', 'b']), ['a', 'b', 'a'])
  assert.deepEqual([-1, -2].map(goOn([3, 5], false)), [1, -1])
  // a month typed as Jan 2027 goes on by months, and is shown as it was typed
  const own = new Workbook()
  own.load('')
  const at = new SheetController(own)
  at.edit('Jan 2027')
  at.key({ key: 'Enter' })
  at.select(0, 0)
  at.fillTo({ ...at.range, row1: 13 })
  assert.deepEqual([0, 1, 12, 13].map((r) => display(own, { ...at.activeCell, row: own.rowId(at.sheet, r)! })), ['Jan 2027', 'Feb 2027', 'Jan 2028', 'Feb 2028'])
  const d = (m: number, day: number) => dateSerial(2027, m, day)
  assert.deepEqual(next([d(1, 5)], true), [d(1, 6), d(1, 7), d(1, 8)])
  assert.deepEqual(next([d(1, 1), d(1, 15)], true), [d(1, 29), d(2, 12), d(2, 26)])
  assert.deepEqual(next([d(1, 15), d(2, 15)], true), [d(3, 15), d(4, 15), d(5, 15)])
  assert.deepEqual(next([d(1, 31), d(2, 28)], true), [d(3, 31), d(4, 30), d(5, 31)])
  const { w, c } = book({ A1: '1', B1: '=A1*2', A2: '2' })
  fill(w, block(w, 'B1'), block(w, 'B1', 'B3'))
  assert.equal(text(w, 'B3'), '=A3*2')
  fill(w, block(w, 'A1', 'A2'), block(w, 'A1', 'A5'))
  assert.equal(text(w, 'A5'), '5')
  c.selectRange(block(w, 'C1', 'C3'))
  c.fillFrom('right')
  assert.deepEqual([text(w, 'C1'), text(w, 'C3')], ['=B1*2', '=B3*2'])
})

test('looks of cells, rows and columns, and lines', () => {
  const { w, c } = book({ A1: '1', B2: '2' })
  style(w, block(w, 'A1'), 'cells', { b: true })
  c.select(0, 0, false, 'cols')
  c.style({ b: undefined, i: true })
  assert.deepEqual(w.look(cell(w, 'A1')), { i: true })
  assert.deepEqual(w.look(cell(w, 'A9')), { i: true })
  c.select(0, 8, false, 'rows')
  c.style({ i: undefined, bg: '#ff0000' })
  assert.deepEqual([w.look(cell(w, 'A9')), w.look(cell(w, 'C9'))], [{ bg: '#ff0000' }, { bg: '#ff0000' }])
  c.select(2, 0, false, 'cols')
  c.style({ bg: '#00ff00' })
  assert.equal(w.look(cell(w, 'C9')).bg, '#00ff00')
  border(w, block(w, 'B2', 'C3'), 'outer')
  assert.deepEqual(['B2', 'C3', 'B3'].map((n) => w.look(cell(w, n)).line), ['tl', 'rb', 'bl'])
})

test('rows put in look like the one above, and the selection stays on its cells', () => {
  const { w, c } = book({ A3: 'three', B3: '=1' })
  style(w, block(w, 'A3'), 'cells', { b: true })
  c.selectRange(block(w, 'A3'))
  c.insert('rows', true)
  assert.equal(where(c), '4:4')
  assert.deepEqual(w.look(cell(w, 'A4')), { b: true })
  assert.equal(w.look(cell(w, 'A5')).b, undefined)
  c.selectRange(block(w, 'A3'))
  // somebody else puts a row in above
  const other = new Y.Doc()
  Y.applyUpdate(other, Y.encodeStateAsUpdate(w.doc))
  const theirs = new Workbook(other)
  theirs.insert(c.sheet, 'rows', 0, 2)
  Y.applyUpdate(w.doc, Y.encodeStateAsUpdate(other))
  assert.equal(where(c), 'A5')
  theirs.remove(c.sheet, 'rows', [w.rowId(c.sheet, 4)!])
  Y.applyUpdate(w.doc, Y.encodeStateAsUpdate(other))
  assert.equal(where(c), 'A5')
  assert.equal(text(w, 'A5'), '')
})

test('typing in a row somebody takes out is there when it comes back', () => {
  const { w, c } = book({ A2: 'old' })
  c.selectRange(block(w, 'A2'))
  c.typed('new', [3, 3])
  const doc = new Y.Doc()
  Y.applyUpdate(doc, Y.encodeStateAsUpdate(w.doc))
  const theirs = new Workbook(doc)
  theirs.remove(c.sheet, 'rows', [theirs.rowId(c.sheet, 1)!])
  Y.applyUpdate(w.doc, Y.encodeStateAsUpdate(doc))
  press(c, 'Enter')
  assert.equal(w.rowCount(c.sheet), 11)
  Y.applyUpdate(doc, Y.encodeStateAsUpdate(w.doc))
  theirs.undo.undo()
  Y.applyUpdate(w.doc, Y.encodeStateAsUpdate(doc))
  assert.equal(text(w, 'A2'), 'new')
  assert.equal(text(theirs, 'A2'), 'new')
})

test('sums of what is selected, and finding', () => {
  const { w, c } = book({ A1: '0.1', A2: '0.2', A3: 'x', B1: '7', B2: '8' })
  assert.deepEqual([stats(w, block(w, 'A1', 'A3')).sum, stats(w, block(w, 'A1', 'A3')).count], [0.3, 3])
  c.selectRange(block(w, 'A4'))
  c.sum()
  assert.equal(c.editing?.text, '=SUM(')
  press(c, 'Escape')
  c.selectRange(block(w, 'B3'))
  c.sum()
  assert.equal(c.editing?.text, '=SUM(B1:B2)')
  press(c, 'Escape')
  c.selectRange(block(w, 'A1', 'B2'))
  c.sum()
  assert.equal(where(c), 'A3:B3')
  assert.equal(w.value(cell(w, 'B3')), 15)
  w.type(cell(w, 'B2', w.sheetIds()[1]), 'needle')
  assert.ok(c.find('NEED'))
  assert.equal(c.sheet, w.sheetIds()[1])
  assert.equal(where(c), 'B2')
  assert.equal(c.find('nowhere'), false)
  assert.ok(c.goTo('One!B2:C3'))
  assert.equal(where(c), 'B2:C3')
})

test('where rows stand on a screen', () => {
  const a = new Axis(10, (i) => (i === 4 ? 0 : 20), 2)
  assert.deepEqual([a.total, a.frozenSize, a.at(85), a.under(10, 60), a.under(45, 60)], [180, 40, 5, 0, 6])
  assert.deepEqual(a.seen(60, 100), [6, 8])
  assert.deepEqual([a.reveal(3, 60, 100), a.reveal(9, 0, 100), a.reveal(0, 60, 100)], [20, 80, 60])
  assert.equal(a.step(3, 1), 5)
})

test('50,000 cells: typing and selecting a column answer at once', () => {
  const w = new Workbook()
  w.addSheet('Big', 0, { rows: 5000, cols: 10 })
  const id = w.sheetIds()[0]
  const c = new SheetController(w)
  pasteText(w, Array.from({ length: 5000 }, (_, r) => Array.from({ length: 10 }, (_, k) => (k === 9 ? `=A${r + 1}*2` : String(r * k)))), { sheet: id, col0: 0, row0: 0, col1: 0, row1: 0 })
  const time = (f: () => void) => {
    const t = performance.now()
    f()
    return performance.now() - t
  }
  c.select(0, 0)
  const typing = time(() => {
    c.typed('5', [1, 1])
    press(c, 'Enter')
  })
  const column = time(() => {
    c.select(3, 0, false, 'cols')
    void c.stats
  })
  console.log(`typing ${typing.toFixed(1)} ms, a column's sum ${column.toFixed(1)} ms`)
  assert.ok(typing < 50, `${typing} ms`)
  assert.ok(column < 100, `${column} ms`)
})
