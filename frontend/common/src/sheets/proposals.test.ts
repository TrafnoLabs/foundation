// Changes proposed to a sheet: taken all, some or none, by one or by two at
// one moment, and never over what a person typed since

import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { SheetController } from './controller.ts'
import { ask, leave, preview, proposals, settle, take, versionOf, type Asked } from './proposals.ts'
import { join } from './testing.ts'
import { Workbook } from './workbook.ts'

const lines = [['Month', 'Total'], ['Jan', '$100.00'], ['Feb', '$150.00'], ['Mar', '$120.00']]

function book() {
  const w = new Workbook()
  const id = w.addSheet('Year', 0, { rows: 8, cols: 4 })
  lines.forEach((r, y) => r.forEach((t, x) => w.type(at(w, x, y), t)))
  w.undo.clear()
  return { w, id }
}
const at = (w: Workbook, x: number, y: number, sheet = w.sheetIds()[0]) => ({ sheet, col: w.colId(sheet, x)!, row: w.rowId(sheet, y)! })

// As the server asks: a formula filled down from one cell
function asked(w: Workbook, cells: [x: number, y: number, text: string, fromY?: number, n?: string][], id = 'a1'): Asked {
  const sheet = w.sheetIds()[0]
  return {
    version: versionOf(w),
    sheets: { [sheet]: Object.fromEntries(cells.map(([x, y, text, from = y, n]) => {
      const [c, f] = [at(w, x, y), at(w, x, from)]
      return [`~${c.col}.${c.row}`, { text, from: [f.col, f.row], ...(n ? { n } : {}), by: 'Chat', ask: id }]
    })) },
  }
}
const change = (w: Workbook) => asked(w, [[2, 0, 'Change'], [2, 2, '=B3/B2-1', 2, '0%'], [2, 3, '=B3/B2-1', 2, '0%']])

test('a column proposed is formulas, and changes nothing until it is taken', () => {
  const { w } = book()
  assert.equal(ask(w, change(w)), undefined)
  const all = proposals(w)
  assert.equal(all.length, 3)
  assert.ok(all.every((p) => p.fresh && p.by === 'Chat' && p.ask === 'a1'))
  assert.equal(w.value(at(w, 2, 2)), null)
  const seen = preview(w, all)
  assert.equal(seen(at(w, 2, 2)), 0.5)
  assert.ok(Math.abs((seen(at(w, 2, 3)) as number) + 0.2) < 1e-9)
  assert.equal(w.undo.undoStack.length, 0) // a tool's doing is nobody's to undo

  take(w, all)
  assert.equal(proposals(w).length, 0)
  assert.equal(w.editText(at(w, 2, 3)), '=B4/B3-1')
  assert.equal(w.look(at(w, 2, 3)).n, '0%')
  w.undo.undo() // one undo, and they are proposed again
  assert.equal(w.content(at(w, 2, 0)), undefined)
  assert.equal(proposals(w).length, 3)
  leave(w, proposals(w))
  assert.equal(proposals(w).length, 0)
  assert.equal(w.content(at(w, 2, 0)), undefined)
})

test('a cell somebody changed since is not written over', () => {
  const { w } = book()
  ask(w, asked(w, [[1, 1, '200'], [1, 2, '300']]))
  w.type(at(w, 1, 1), '111')
  assert.deepEqual(proposals(w).map((p) => p.fresh), [false, true])
  // what is seen of all of them leaves it out too
  assert.equal(preview(w, proposals(w))(at(w, 1, 1)), 111)
  take(w, proposals(w).filter((p) => p.fresh))
  assert.equal(w.value(at(w, 1, 1)), 111)
  assert.equal(w.value(at(w, 1, 2)), 300)
  assert.equal(proposals(w).length, 1)
  // and is taken all the same by who says so
  take(w, proposals(w))
  assert.equal(w.value(at(w, 1, 1)), 200)
})

test('a proposal to empty a cell, and one that changes nothing', () => {
  const { w } = book()
  ask(w, asked(w, [[1, 1, ''], [0, 1, 'Jan']]))
  const all = proposals(w)
  assert.equal(all.length, 1)
  assert.equal(all[0].to, undefined)
  assert.equal(preview(w, all)(at(w, 1, 1)), null)
  take(w, all)
  assert.equal(w.content(at(w, 1, 1)), undefined)
})

test('two people take different cells at one moment', () => {
  const { w: a } = book()
  ask(a, change(a))
  const b = new Workbook()
  join([a, b])
  take(a, proposals(a).slice(0, 1))
  take(b, proposals(b).slice(1, 2))
  join([a, b])
  for (const w of [a, b]) {
    assert.equal(w.value(at(w, 2, 0)), 'Change')
    assert.equal(w.value(at(w, 2, 2)), 0.5)
    assert.equal(proposals(w).length, 1)
  }
})

test('places read before rows moved are refused', () => {
  const { w, id } = book()
  const before = change(w)
  w.type(at(w, 0, 5), 'typing moves nothing')
  assert.equal(versionOf(w), before.version)
  w.insert(id, 'rows', 1, 1)
  assert.match(ask(w, before)!, /read it again/)
  assert.equal(proposals(w).length, 0)
  // but what was proposed goes with its cells
  ask(w, asked(w, [[2, 3, '=B4*2']]))
  w.insert(id, 'rows', 0, 2)
  take(w, proposals(w))
  assert.equal(w.editText(at(w, 2, 5)), '=B6*2')
})

test('they are kept in the file, those of the server too, and go with their row', () => {
  const { w, id } = book()
  const file = JSON.parse(w.save())
  file.sheets[0].extras = { ...file.sheets[0].extras, ...change(w).sheets[id] }
  const again = new Workbook()
  assert.ok(again.load(JSON.stringify(file)))
  assert.equal(proposals(again).length, 0) // as typed yet
  settle(again)
  assert.equal(proposals(again).length, 3)
  const third = new Workbook()
  third.load(again.save())
  assert.equal(proposals(third).length, 3)
  third.remove(id, 'rows', [third.rowId(id, 3)!])
  assert.equal(proposals(third).length, 2)
  assert.equal(Object.keys(JSON.parse(third.save()).sheets[0].extras).filter((k) => k.startsWith('~')).length, 2)
})

test('the controller goes from one to the next and says what a cell would come to', () => {
  const { w, id } = book()
  const c = new SheetController(w)
  c.view = { rows: 30, width: 900, height: 700 }
  c.open(id)
  assert.equal(c.proposed.length, 0)
  ask(w, change(w))
  assert.equal(c.proposed.length, 3)
  c.toProposal()
  assert.deepEqual(c.activeCell, at(w, 2, 0))
  c.toProposal()
  assert.deepEqual(c.activeCell, at(w, 2, 2))
  c.toProposal(true)
  c.toProposal(true)
  assert.deepEqual(c.activeCell, at(w, 2, 3))
  assert.equal(c.comesTo(at(w, 2, 2)), 0.5)
  w.type(at(w, 1, 1), '$75.00')
  assert.equal(c.comesTo(at(w, 2, 2)), 1)
  c.readOnly = true
  c.take(c.proposed)
  assert.equal(c.proposed.length, 3)
  c.readOnly = false
  c.take(c.proposed)
  assert.equal(c.proposed.length, 0)
  c.destroy()
})

// The server tells the same workbook alike: text/sheet/names_test.go
test('the names and the version the server gives', () => {
  const read = (name: string) => readFileSync(new URL(`../../../../backend/features/text/sheet/testdata/${name}`, import.meta.url), 'utf8')
  const w = new Workbook()
  assert.ok(w.load(read('names.sheet.json')))
  const { version, formulas } = JSON.parse(read('names.json')) as { version: string; formulas: Record<string, string> }
  assert.equal(versionOf(w), version)
  for (const [name, formula] of Object.entries(formulas)) {
    const [, sheet, x, y] = /^(.+)!([A-Z])(\d+)$/.exec(name)!
    assert.equal(w.editText(at(w, x.charCodeAt(0) - 65, Number(y) - 1, w.sheetId(sheet))), formula, name)
  }
})
