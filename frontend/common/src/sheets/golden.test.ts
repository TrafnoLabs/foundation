// A made-up year of a budget (backend/features/budget/testdata/year) in a
// spreadsheet: its linked tables, formulas beside them, and what is given to
// be written as an Excel file, all to the cent of figures worked out apart
// from Axiom's code by year.py. GOLDEN=write writes book.json again, which
// the server's test writes as a file and reads back.

import assert from 'node:assert/strict'
import { readFileSync, writeFileSync } from 'node:fs'
import { test } from 'node:test'
import * as Y from 'yjs'
import { toBook } from './book.ts'
import { SheetController } from './controller.ts'
import { LinkedTables, type TableData, type TableKind } from './linked.ts'
import { Workbook } from './workbook.ts'

const at = new URL('../../../../backend/features/budget/testdata/year/', import.meta.url)
const read = <T>(name: string) => JSON.parse(readFileSync(new URL(name, at), 'utf8')) as T

interface Figures {
  months: { month: string; in: string; closing: string; lines: Record<string, string> }[]
  paydays: { amount: string }[]
  in: string
  out: string
  saved: string
  closing: string
}

test('a budget of a year is the same in a sheet, its formulas and its Excel file', async () => {
  const want = read<Figures>('figures.json')
  const tables = read<Record<'plan' | 'paydays', TableData>>('tables.json')
  const kinds: TableKind[] = [
    { id: 'budget.plan', title: 'Plan', query: 'plan', command: 'x' },
    { id: 'budget.paydays', title: 'Paydays', query: 'paydays', command: 'x' },
  ]
  const w = new Workbook(new Y.Doc())
  const linked = new LinkedTables(w, {
    kinds: (on) => (on(kinds), () => {}),
    follow: (k, _p, on) => (on(tables[k.query as 'plan' | 'paydays']), () => {}),
    send: () => Promise.reject(new Error('nothing is typed here')),
    newKey: () => 'never',
  })
  const c = new SheetController(w)
  for (const [i, k] of kinds.entries()) {
    w.addSheet(k.title)
    c.open(w.sheetIds()[i])
    c.select(0, 0)
    linked.insert(c.sheet, k, k.title, {}, { col: c.activeCell.col, row: c.activeCell.row }, `p${i}`)
  }
  await new Promise((r) => setTimeout(r, 50))

  const [plan, paydays] = w.sheetIds()
  const cell = (sheet: string, row: number, col: number) => {
    const l = w.layout(sheet)!
    return { sheet, col: l.cols[col], row: l.rows[row] }
  }
  const named = (sheet: string, name: string) => w.layout(sheet)!.rows.findIndex((_, r) => w.value(cell(sheet, r, 0)) === name)
  const cents = (v: unknown) => (typeof v === 'number' ? v.toFixed(2) : String(v))
  for (const [i, m] of want.months.entries()) {
    assert.equal(cents(w.value(cell(plan, named(plan, 'In'), 2 + i))), m.in, m.month)
    assert.equal(cents(w.value(cell(plan, named(plan, "In the account at month's end"), 2 + i))), m.closing, m.month)
    assert.equal(cents(w.value(cell(plan, named(plan, 'Groceries'), 2 + i))), m.lines.food, m.month)
  }

  const letter = (n: number): string => (n < 26 ? '' : letter(Math.floor(n / 26) - 1)) + String.fromCharCode(65 + (n % 26))
  const row = (name: string) => named(plan, name) + 1
  const across = (name: string) => `Plan!${letter(2)}${row(name)}:${letter(13)}${row(name)}`
  // Somebody's own formulas, beside the paydays
  const own: [string, string][] = [
    [`=SUM(${across('In')})`, want.in],
    [`=SUM(${across('Out')})`, want.out],
    [`=SUM(${across('Put aside')})`, want.saved],
    [`=4210.35+SUM(${across('Left')})`, want.closing],
  ]
  c.open(paydays)
  own.forEach(([formula, gives], i) => {
    const to = cell(paydays, 1 + i, 11)
    w.type(to, formula)
    assert.equal(cents(w.value(to)), gives, formula)
  })

  const book = JSON.stringify(toBook(w), null, 1) + '\n'
  const file = new URL('book.json', at)
  if (process.env.GOLDEN === 'write') writeFileSync(file, book)
  assert.equal(book, readFileSync(file, 'utf8'), 'what is given to be written as an Excel file has changed: run again with GOLDEN=write, then go test ./features/budget/sheet')
  linked.destroy()
})
