// Charts in a sheet: what is guessed from the cells, what is drawn of them,
// and where one lies while the sheet and its people change

import assert from 'node:assert/strict'
import { test } from 'node:test'
import * as Y from 'yjs'
import { around, boxOf, cellsText, chartCells, chartNumber, chartsOf, drawingOf, figures, guess } from './charts.ts'
import { SheetController } from './controller.ts'
import type { Extent } from './formula.ts'
import { join } from './testing.ts'
import { Workbook } from './workbook.ts'

function book(rows: string[][], more = { rows: 40, cols: 12 }): SheetController {
  const w = new Workbook()
  const id = w.addSheet('Year', 0, more)
  w.addSheet('Other', 1, more)
  const c = new SheetController(w)
  c.view = { rows: 30, width: 1100, height: 720 }
  c.open(id)
  rows.forEach((r, y) => r.forEach((t, x) => t && w.type({ sheet: id, col: w.colId(id, x)!, row: w.rowId(id, y)! }, t)))
  return c
}
const block = (c: SheetController, col0: number, row0: number, col1: number, row1: number): Extent => ({ sheet: c.sheet, col0, row0, col1, row1 })
const type = (c: SheetController, x: number, y: number, t: string) => c.w.type({ sheet: c.sheet, col: c.w.colId(c.sheet, x)!, row: c.w.rowId(c.sheet, y)! }, t)
const only = (c: SheetController) => chartsOf(c.w, c.sheet)[0]
const drawn = (c: SheetController) => figures(c.w, c.sheet, only(c))!

const year = [['Month', 'In', 'Out'], ['Jan 2027', '$4,200.00', '$3,100.00'], ['Feb 2027', '$3,900.00', '$3,300.00'], ['Mar 2027', '$4,400.00', '$2,950.00']]

test('names, series and kind are guessed', () => {
  const g = (rows: string[][]) => {
    const c = book(rows)
    return guess(c.w, block(c, 0, 0, rows[0].length - 1, rows.length - 1))
  }
  assert.deepEqual(g(year), { kind: 'line', firstRow: true, firstCol: true, by: 'cols' })
  assert.deepEqual(g([['Rent', '1300'], ['Food', '600'], ['Car', '250']]), { kind: 'bar', firstRow: false, firstCol: true, by: 'cols' })
  assert.deepEqual(g([['1', '2'], ['3', '4'], ['5', '6']]), { kind: 'bar', firstRow: false, firstCol: false, by: 'cols' })
  // years are numbers, and an empty corner says they are names
  assert.deepEqual(g([['', '2025', '2026', '2027'], ['Rent', '1', '2', '3'], ['Food', '4', '5', '6']]), { kind: 'bar', firstRow: true, firstCol: true, by: 'rows' })
  assert.deepEqual(g([['', 'Jan 2027', 'Feb 2027', 'Mar 2027'], ['Rent', '1', '2', '3']]), { kind: 'line', firstRow: true, firstCol: true, by: 'rows' })
  assert.deepEqual(g([['Amount'], ['1'], ['2'], ['3']]), { kind: 'bar', firstRow: true, firstCol: false, by: 'cols' })
  assert.deepEqual(g([['7']]), { kind: 'bar', firstRow: false, firstCol: false, by: 'cols' })
})

test('from one cell the block round it, without its total', () => {
  const c = book([['', ''], ['', 'Rent', '1300'], ['', 'Food', '600'], ['', 'Total', '1900'], [], ['', 'Apart', '1']])
  assert.deepEqual(around(c.w, block(c, 2, 2, 2, 2)), block(c, 1, 1, 2, 2))
  assert.deepEqual(around(c.w, block(c, 0, 1, 0, 1)), block(c, 1, 1, 2, 2))
  assert.deepEqual(around(c.w, block(c, 9, 20, 9, 20)), block(c, 9, 20, 9, 20))
})

test('a chart is read from its cells, and a row put in is in it', () => {
  const c = book(year)
  c.select(1, 1)
  c.insertChart()
  assert.equal(cellsText(c.w, c.sheet, only(c)), 'A1:C4')
  assert.equal(c.chart, only(c).id)
  assert.deepEqual(drawn(c), {
    names: ['Jan 2027', 'Feb 2027', 'Mar 2027'], title: '', left: 0,
    series: [{ label: 'In', values: [4200, 3900, 4400], format: '"$"#,##0.00' }, { label: 'Out', values: [3100, 3300, 2950], format: '"$"#,##0.00' }],
  })
  c.w.insert(c.sheet, 'rows', 2, 1)
  assert.equal(drawn(c).names.length, 3) // an empty row is no point
  type(c, 0, 2, 'Extra')
  type(c, 1, 2, '=B2*2')
  assert.deepEqual(drawn(c).names, ['Jan 2027', 'Extra', 'Feb 2027', 'Mar 2027'])
  assert.deepEqual(drawn(c).series.map((s) => s.values), [[4200, 8400, 3900, 4400], [3100, null, 3300, 2950]])
  // what is hidden, and what is no number, is not drawn
  c.w.setLane(c.sheet, 'rows', [c.w.rowId(c.sheet, 2)!], { hidden: true })
  type(c, 1, 3, 'none')
  assert.deepEqual(drawn(c).series[0].values, [4200, null, 4400])
})

test('swapped, renamed and given other cells', () => {
  const c = book(year)
  c.selectRange(block(c, 0, 0, 1, 3))
  c.insertChart()
  const { id } = only(c)
  assert.equal(drawn(c).title, 'In')
  c.changeChart(id, { title: '  Money in ' })
  assert.equal(drawn(c).title, 'Money in')
  c.changeChart(id, { title: '' })
  assert.equal(drawn(c).title, 'In')
  assert.equal(c.chartFrom(id, 'nonsense'), false)
  assert.equal(c.chartFrom(id, 'a1:c4'), true)
  c.changeChart(id, { by: 'rows' })
  assert.deepEqual(drawn(c).names, ['In', 'Out'])
  assert.deepEqual(drawn(c).series.map((s) => s.label), ['Jan 2027', 'Feb 2027', 'Mar 2027'])
  assert.equal(c.chartFrom(id, 'Other!A1:B2'), true)
  assert.equal(cellsText(c.w, c.sheet, only(c)), 'Other!A1:B2')
  assert.deepEqual(drawn(c).series, [])
  assert.equal(c.charted, undefined)
  // it showed nothing, so what these are is guessed anew
  assert.equal(c.chartFrom(id, 'A1:B4'), true)
  assert.deepEqual([only(c).kind, only(c).by, drawn(c).title], ['line', 'cols', 'In'])
})

test('whole columns take in what is written under them', () => {
  const c = book(year)
  c.select(0, 0, false, 'cols')
  c.select(1, 0, true, 'cols')
  c.insertChart()
  assert.equal(cellsText(c.w, c.sheet, only(c)), 'A:B')
  type(c, 0, 4, 'Apr 2027')
  type(c, 1, 4, '5')
  assert.equal(drawn(c).names.at(-1), 'Apr 2027')
  assert.ok(boxOf(c.w, c.sheet, only(c).id, c.axes()).y < 100)
})

test('deleted cells leave a chart that says so, also once the file is read again', () => {
  const c = book(year)
  c.selectRange(block(c, 0, 0, 2, 3))
  c.insertChart()
  const { rows } = c.w.layout(c.sheet)!
  c.w.remove(c.sheet, 'rows', [rows[3]])
  const again = new Workbook()
  assert.ok(again.load(c.w.save()))
  assert.equal(again.save(), c.w.save())
  assert.deepEqual(figures(again, c.sheet, chartsOf(again, c.sheet)[0])!.names, ['Jan 2027', 'Feb 2027'])
  c.w.remove(c.sheet, 'rows', rows.slice(0, 3))
  assert.equal(figures(c.w, c.sheet, only(c)), undefined)
  assert.equal(chartCells(c.w, c.sheet, only(c)), undefined)
  assert.ok(boxOf(c.w, c.sheet, only(c).id, c.axes()).y >= 0)
  c.undo()
  assert.equal(drawn(c).names.length, 2)
})

test('it moves with its cell, stays on the sheet, and is one thing to undo', () => {
  const c = book(year)
  c.w.undo.clear()
  c.selectRange(block(c, 0, 0, 2, 3))
  c.insertChart()
  const { id } = only(c)
  const box = () => boxOf(c.w, c.sheet, id, c.axes())
  const first = box()
  assert.deepEqual([first.w, first.h], [480, 300])
  assert.ok(first.x >= 3 * 104 && first.x + first.w <= c.axes().cols.total)
  c.w.insert(c.sheet, 'rows', 0, 2)
  assert.equal(box().y, first.y + 48)
  c.moveChart(id, { x: 250, y: 130, w: 300, h: 200 })
  assert.deepEqual(box(), { x: 250, y: 130, w: 300, h: 200 })
  c.moveChart(id, { x: -50, y: 1e6, w: 10, h: 10 })
  assert.deepEqual(box(), { x: 0, y: 40 * 24 + 48 - 140, w: 200, h: 140 })
  c.undo()
  assert.deepEqual(box(), { x: 250, y: 130, w: 300, h: 200 })
  assert.equal(c.chart, id)
  c.undo()
  c.undo()
  c.undo()
  assert.equal(chartsOf(c.w, c.sheet).length, 0)
  assert.equal(c.w.extras(c.sheet).length, 0)
  c.redo()
  c.removeChart(id)
  assert.equal(c.chart, undefined)
  assert.equal(c.w.extras(c.sheet).length, 0)
})

test('a second one does not cover the first', () => {
  const c = book(year, { rows: 60, cols: 12 })
  for (let i = 0; i < 3; i++) {
    c.selectRange(block(c, 0, 0, 2, 3))
    c.insertChart()
  }
  const [a, b, d] = chartsOf(c.w, c.sheet).map((x) => boxOf(c.w, c.sheet, x.id, c.axes())).sort((x, y) => x.y - y.y)
  assert.ok(b.y >= a.y + a.h && d.y >= b.y + b.h)
})

test('two people at one chart end with one', () => {
  const c = book(year)
  c.selectRange(block(c, 0, 0, 2, 3))
  c.insertChart()
  const { id } = only(c)
  const w = new Workbook()
  Y.applyUpdate(w.doc, Y.encodeStateAsUpdate(c.w.doc), 'remote')
  const d = new SheetController(w)
  d.open(c.sheet)
  // moved by both, and renamed by one meanwhile
  c.moveChart(id, { x: 10, y: 10, w: 300, h: 200 })
  d.moveChart(id, { x: 400, y: 300, w: 500, h: 250 })
  d.changeChart(id, { title: 'Ours' })
  join([c.w, d.w])
  const [mine, theirs] = [c, d].map((x) => boxOf(x.w, x.sheet, id, x.axes()))
  assert.deepEqual(mine, theirs)
  assert.ok(mine.x === 10 || mine.x === 400)
  assert.equal(only(c).title, 'Ours')
  // deleted by one while the other moves it
  c.removeChart(id)
  d.moveChart(id, { x: 60, y: 60, w: 300, h: 200 })
  join([c.w, d.w])
  assert.deepEqual([chartsOf(c.w, c.sheet), chartsOf(d.w, d.sheet)], [[], []])
  assert.equal(c.w.save(), d.w.save())
})

test('what is drawn', () => {
  const f = { names: ['A', 'B', 'A'], title: '', left: 0, series: Array.from({ length: 10 }, (_, i) => ({ label: `S${i}`, values: [i, i === 0 ? null : 1, -1] })) }
  const bars = drawingOf(f, 'bar')
  assert.deepEqual(bars.series.map((s) => s.label), ['S3', 'S4', 'S5', 'S6', 'S7', 'S8', 'S9', 'Other'])
  assert.deepEqual(bars.data.map((r) => [r.x, r.s0, r.s7]), [['0', 3, 3], ['1', 1, 2], ['2', -1, -3]])
  assert.equal(drawingOf({ ...f, series: f.series.slice(0, 8) }, 'bar').series.length, 8)
  const pie = drawingOf({ ...f, series: [{ label: 'S', values: [5, null, -1] }] }, 'pie')
  assert.deepEqual([pie.slices, pie.below], [[{ x: '0', y: 5 }], 1])
  assert.equal(drawingOf({ names: Array(12).fill('x'), title: '', left: 0, series: [{ label: 'S', values: Array.from({ length: 12 }, (_, i) => i + 1) }] }, 'pie').slices.at(-1)!.y, 15)
  assert.equal(chartNumber(1500, '"$"#,##0.00'), '$1,500.00')
  assert.equal(chartNumber(1500, '"$"#,##0.00', true), '$1,500')
  assert.equal(chartNumber(0.5, '0.0%', true), '50.0%')
  assert.equal(chartNumber(1500.5, undefined), (1500.5).toLocaleString())
})

test('shares after amounts are left out, and a line of totals has room under the block', () => {
  const c = book(year.map((r, y) => [...r, ['Change', '', '-7.1%', '12.8%'][y]]))
  c.view = { rows: 30, width: 500, height: 720 }
  c.select(1, 2)
  c.insertChart()
  assert.equal(cellsText(c.w, c.sheet, only(c)), 'A1:C4')
  assert.ok(boxOf(c.w, c.sheet, only(c).id, c.axes()).y >= c.axes().rows.starts[5])
  // shares alone are drawn
  const d = book([['Month', 'Change'], ['Jan 2027', '3%'], ['Feb 2027', '4%'], ['Mar 2027', '5%']])
  d.select(1, 2)
  d.insertChart()
  assert.equal(cellsText(d.w, d.sheet, only(d)), 'A1:B4')
})
