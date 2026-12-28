// Changes somebody proposes to a sheet, the chat most often (80b-3): each
// cell's is an extra of its sheet's of its own, so two people may take two at
// one moment, and nothing of the cell itself changes until a person takes it.
//
//   "~<col>.<row>": {to, n, was, by, ask}
//
// The server cannot read a formula, so what it puts in is still as typed
// ({text, from}); the first browser that has it makes it a proposal.

import { cellName } from './address.ts'
import { Engine, type CellId, type Content } from './engine.ts'
import { moved } from './formula.ts'
import type { Value } from './values.ts'
import type { Workbook } from './workbook.ts'

export interface Proposal {
  at: CellId
  to?: Content // none empties the cell
  n?: string // how it is shown
  was?: Content // what the cell held when it was proposed
  by: string
  ask: string // those of one answer have one
  fresh: boolean // the cell still holds that
}

// As the server sends it: sheet, then extra, then the proposal as typed
export interface Asked {
  version: string
  sheets: Record<string, Record<string, unknown>>
}

interface Typed {
  text: string
  from: [col: string, row: string] // the cell its formula was written for
  n?: string
  by: string
  ask: string
}

const mark = '~'
const keyOf = (at: CellId) => `${mark}${at.col}.${at.row}`

const same = (a: Content | undefined, b: Content | undefined) => JSON.stringify(a ?? null) === JSON.stringify(b ?? null)

const isTyped = (e: Record<string, unknown>) => typeof e.text === 'string' && Array.isArray(e.from)

function cellOf(sheet: string, key: string): CellId | undefined {
  const dot = key.indexOf('.')
  return key.startsWith(mark) && dot > 1 ? { sheet, col: key.slice(1, dot), row: key.slice(dot + 1) } : undefined
}

// The proposal for a cell
export function proposalAt(w: Workbook, at: CellId): Proposal | undefined {
  const e = w.extra(at.sheet, keyOf(at))
  if (!e || isTyped(e) || typeof e.by !== 'string') return undefined
  const { to, n, was } = e as { to?: Content; n?: string; was?: Content }
  return { at, ...(to === undefined ? {} : { to }), ...(n ? { n } : {}), ...(was === undefined ? {} : { was }), by: e.by, ask: String(e.ask ?? ''), fresh: same(was, w.content(at)) }
}

// Those of a sheet, or of all of them, whose cells are there: by row, then
// column
export function proposals(w: Workbook, sheet?: string): Proposal[] {
  const out: Proposal[] = []
  for (const id of sheet === undefined ? w.sheetIds() : [sheet]) {
    const l = w.layout(id)
    if (!l) continue
    const here: Proposal[] = []
    for (const [key] of w.extras(id)) {
      const at = cellOf(id, key)
      const p = at && l.colAt.has(at.col) && l.rowAt.has(at.row) ? proposalAt(w, at) : undefined
      if (p) here.push(p)
    }
    out.push(...here.sort((a, b) => l.rowAt.get(a.at.row)! - l.rowAt.get(b.at.row)! || l.colAt.get(a.at.col)! - l.colAt.get(b.at.col)!))
  }
  return out
}

// Which rows and columns stand where, in short: a place read in one version
// may be another cell in the next. The server's is features/text/sheet's.
export function versionOf(w: Workbook): string {
  let h = 0x811c9dc5
  const add = (text: string) => {
    for (let i = 0; i < text.length; i++) h = Math.imul(h ^ text.charCodeAt(i), 0x01000193)
    h = Math.imul(h ^ 10, 0x01000193)
  }
  for (const id of w.sheetIds()) {
    const l = w.layout(id)!
    add(`#${id}`)
    l.cols.forEach(add)
    add('|')
    l.rows.forEach(add)
  }
  return (h >>> 0).toString(16).padStart(8, '0')
}

// Puts in what a tool asked for, nobody's to undo: why not, when it cannot
export function ask(w: Workbook, asked: Asked): string | undefined {
  if (asked.version !== versionOf(w)) return 'rows, columns or sheets were put in, moved or taken out since the spreadsheet was read; read it again'
  for (const [sheet, extras] of Object.entries(asked.sheets)) {
    const l = w.layout(sheet)
    if (!l) return 'the sheet is gone; read the spreadsheet again'
    for (const key of Object.keys(extras)) {
      const at = cellOf(sheet, key)
      if (!at || !l.colAt.has(at.col) || !l.rowAt.has(at.row)) return 'a cell is gone; read the spreadsheet again'
      if (w.lent?.(at.sheet, at.col, at.row) !== undefined) return `${cellName(l.colAt.get(at.col)!, l.rowAt.get(at.row)!)} belongs to an application's table and is changed there`
    }
  }
  w.doc.transact(() => {
    for (const [sheet, extras] of Object.entries(asked.sheets)) for (const [key, e] of Object.entries(extras)) w.setExtra(sheet, key, e as Record<string, unknown>)
    settle(w)
  }, 'tool')
  return undefined
}

// Makes proposals of what the server put in as typed
export function settle(w: Workbook) {
  const todo = w.sheetIds().flatMap((sheet) => w.extras(sheet).flatMap(([key, e]) => {
    const at = cellOf(sheet, key)
    return at && isTyped(e) ? [{ at, key, e: e as unknown as Typed }] : []
  }))
  if (!todo.length) return
  w.doc.transact(() => {
    for (const { at, key, e } of todo) {
      const l = w.layout(at.sheet)!
      const from = { sheet: at.sheet, col: e.from[0], row: e.from[1] }
      const [x, y, x0, y0] = [l.colAt.get(at.col), l.rowAt.get(at.row), l.colAt.get(from.col), l.rowAt.get(from.row)]
      if (x === undefined || y === undefined || x0 === undefined || y0 === undefined) {
        w.setExtra(at.sheet, key, undefined)
        continue
      }
      const typed = w.read(from, e.text)
      const to = typeof typed.content === 'object' ? { f: moved(typed.content.f, at.sheet, x - x0, y - y0, w) } : typed.content
      const n = e.n || w.formatFor(at, { ...typed, content: to })
      const was = w.content(at)
      // what is so already is no change
      if (same(to, was) && !e.n) w.setExtra(at.sheet, key, undefined)
      else w.setExtra(at.sheet, key, { ...(to === undefined ? {} : { to }), ...(n ? { n } : {}), ...(was === undefined ? {} : { was }), by: e.by, ask: e.ask })
    }
  }, 'load')
}

// Types them in, as one thing to undo
export function take(w: Workbook, which: readonly Proposal[]) {
  if (!which.length) return
  w.change(() => {
    for (const p of which) {
      w.setContent(p.at, p.to)
      if (p.n) w.setLook([p.at], { n: p.n })
      w.setExtra(p.at.sheet, keyOf(p.at), undefined)
    }
  })
}

// Takes them away, and leaves the cells as they are
export function leave(w: Workbook, which: readonly Proposal[]) {
  if (which.length) w.change(() => which.forEach((p) => w.setExtra(p.at.sheet, keyOf(p.at), undefined)))
}

// What the cells would come to if all that is still fresh were taken
export function preview(w: Workbook, all: readonly Proposal[]): (at: CellId) => Value {
  const over = new Map<string, Map<string, Map<string, Content | undefined>>>()
  for (const p of all) {
    if (!p.fresh) continue
    let cols = over.get(p.at.sheet)
    if (!cols) over.set(p.at.sheet, (cols = new Map()))
    let rows = cols.get(p.at.col)
    if (!rows) cols.set(p.at.col, (rows = new Map()))
    rows.set(p.at.row, p.to)
  }
  const merged = new Map<string, Map<string, ReadonlyMap<string, Content>>>()
  for (const [sheet, cols] of over) {
    const out = new Map<string, ReadonlyMap<string, Content>>(w.columns(sheet))
    for (const [col, rows] of cols) {
      const cells = new Map(out.get(col))
      for (const [row, to] of rows) {
        if (to === undefined) cells.delete(row)
        else cells.set(row, to)
      }
      out.set(col, cells)
    }
    merged.set(sheet, out)
  }
  const engine = new Engine({
    sheetIds: () => w.sheetIds(), layout: (s) => w.layout(s),
    column: (s, c) => (merged.get(s) ?? undefined)?.get(c) ?? (merged.has(s) ? undefined : w.column(s, c)),
    columns: (s) => merged.get(s) ?? w.columns(s),
    table: w.table, lent: w.lent, lends: w.lends, extent: w.extent,
    sheetId: (n) => w.sheetId(n), sheetName: (id) => w.sheetName(id), colId: w.colId, rowId: w.rowId, colCount: w.colCount, rowCount: w.rowCount,
  })
  engine.rebuild()
  return (at) => engine.value(at.sheet, at.col, at.row)
}
