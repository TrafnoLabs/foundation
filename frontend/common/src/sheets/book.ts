// A workbook to and from what an Excel file holds (80a-4). The server reads
// and writes the .xlsx itself (backend features/text/xlsx), as a Book whose
// cells and formulas are named as Excel names them; what they mean here is
// worked out in this file, so there is one place that knows formulas.

import { cellName, columnIndex } from './address.ts'
import type { Content } from './engine.ts'
import { isDatePattern } from './format.ts'
import { keep, maxLength, parse, rewrite, shownRef, tokens, type Node, type Places } from './formula.ts'
import { functions } from './functions.ts'
import { isError } from './values.ts'
import { limits, newId, sheetLabel, type FileCell, type FileSheet, type Look, type SheetFile, type Workbook } from './workbook.ts'

export type BookCell = [row: number, col: number, look: number, value?: number | string | boolean | null | { e: string }, formula?: string]

export interface BookLane {
  from: number
  to: number
  size?: number // pixels
  hidden?: boolean
  look?: number
}

export interface BookSheet {
  name: string
  hidden?: boolean
  freezeRows?: number
  freezeCols?: number
  rows?: BookLane[]
  cols?: BookLane[]
  cells: BookCell[]
}

export interface Book {
  sheets: BookSheet[]
  looks?: Look[]
  names?: { name: string; means: string; sheet?: string }[]
  from1904?: boolean
  left?: Left[]
}

// Something of a file that did not come through, and where it was
export interface Left {
  what: 'macros' | 'chart' | 'picture' | 'pivot' | 'merged' | 'note' | 'rule' | 'choice' | 'chartSheet' | 'locked' | 'formula' | 'hiddenSheet'
  sheet?: string
  cells?: string[] // the first of them
  count?: number
}

const many = 20 // cells one Left names

// Excel marks the functions that came after 2007
const later = new Set(['CONCAT', 'DAYS', 'IFNA', 'IFS', 'MAXIFS', 'MINIFS', 'STDEV.P', 'STDEV.S', 'SWITCH', 'TEXTJOIN', 'VAR.P', 'VAR.S', 'XLOOKUP', 'XOR'])

const simpleRef = /^(?:(?:'(?:[^']|'')+'|[\p{L}_][\p{L}\p{N}_.]*)!)?\$?[A-Z]{1,3}\$?\d{1,7}(?::\$?[A-Z]{1,3}\$?\d{1,7})?$/iu

// The codes Excel knows too
const errors = /^#(REF!|NAME\?|VALUE!|DIV\/0!|N\/A|NUM!)$/

// Whether a formula says only what both programs can work out: Excel calls
// a file damaged by one that is not whole
function whole(n: Node): boolean {
  switch (n.t) {
    case 'value':
      return !isError(n.v) || (errors.test(n.v.code) && n.v.code !== '#NAME?')
    case 'ref':
      return true
    case 'table':
      return false
    case 'op':
      return whole(n.a) && whole(n.b)
    case 'call': {
      const fn = functions.get(n.name)
      return !!fn && n.args.length >= fn.min && n.args.length <= fn.max && n.args.every((a) => !a || whole(a))
    }
    default:
      return whole(n.a)
  }
}

// A workbook's file from an Excel file, and what could not be brought in
export function fromBook(book: Book): { file: SheetFile; left: Left[] } {
  const left: Left[] = [...(book.left ?? [])]
  const looks: Look[] = [...(book.looks ?? [])]
  const sheets = book.sheets.map((s) => ({ s, id: newId(), rows: 0, cols: 0 }))
  const byName = new Map(sheets.map((x) => [x.s.name.toLowerCase(), x]))

  // Excel's sheets have no end. One here goes as far as anything is, or as
  // a formula reads, with room to go on.
  const reach = (x: (typeof sheets)[number], row: number, col: number) => {
    if (row < limits.rows) x.rows = Math.max(x.rows, row + 1)
    if (col < limits.cols) x.cols = Math.max(x.cols, col + 1)
  }
  const names = new Map((book.names ?? []).filter((n) => simpleRef.test(n.means)).map((n) => [`${n.sheet?.toLowerCase() ?? ''}!${n.name.toLowerCase()}`, n.means]))
  const plain = (formula: string, sheet: string): string => {
    const all = tokens(formula)
    return all.map((k, i) => {
      if (k.t !== 'name') return k.text
      if (all[i + 1]?.t === 'open') return k.text.replace(/^(_xlfn\.|_xlws\.)+/i, '')
      const own = k.text.toLowerCase()
      return names.get(`${sheet.toLowerCase()}!${own}`) ?? names.get(`!${own}`) ?? k.text
    }).join('')
  }
  const formulas = new Map<BookCell, string>()
  for (const x of sheets) {
    for (const c of x.s.cells) {
      reach(x, c[0], c[1])
      if (!c[4]) continue
      const f = plain(c[4], x.s.name)
      formulas.set(c, f)
      for (const k of tokens(f)) {
        if (k.t !== 'ref' || k.text.includes(':')) continue
        const on = k.sheet === undefined ? x : byName.get(k.sheet.toLowerCase())
        const m = /\$?([A-Z]+)\$?(\d+)$/i.exec(k.text)
        if (on && m) reach(on, Number(m[2]) - 1, columnIndex(m[1]))
      }
    }
    for (const l of x.s.cols ?? []) if (l.to < 100) reach(x, 0, l.to)
    x.rows = Math.min(limits.rows, Math.max(200, x.rows + 20))
    x.cols = Math.min(limits.cols, Math.max(26, x.cols + 2))
  }

  const at = new Map(sheets.map((x) => [x.id, x]))
  const places: Places = {
    sheetId: (name) => byName.get(name.toLowerCase())?.id,
    sheetName: (id) => at.get(id)?.s.name,
    colId: (sheet, i) => (i >= 0 && i < at.get(sheet)!.cols ? String(i + 1) : undefined),
    rowId: (sheet, i) => (i >= 0 && i < at.get(sheet)!.rows ? String(i + 1) : undefined),
    colCount: (sheet) => at.get(sheet)!.cols,
    rowCount: (sheet) => at.get(sheet)!.rows,
    extent: () => undefined,
  }
  // A formula as it is kept here, or none when it says what cannot be said here
  const read = (f: string, sheet: string): string | undefined => {
    if (tokens(f).some((k) => k.t === 'other' || k.t === 'table' || k.t === 'kept')) return undefined
    const kept = keep(f, sheet, places)
    if (kept.includes('#REF!') && !f.includes('#REF!')) return undefined
    return whole(parse(kept)) ? kept : undefined
  }

  // Days that count from 1904 are 1462 further on
  const later1904 = (value: number, look: number) => (book.from1904 && isDatePattern(looks[look]?.n) ? value + 1462 : value)

  const known = new Map<string, number>(looks.map((l, i) => [JSON.stringify(l), i]))
  const lookOf = (l: Look): number => {
    const key = JSON.stringify(l)
    let i = known.get(key)
    if (i === undefined) {
      known.set(key, (i = looks.length))
      looks.push(l)
    }
    return i
  }

  const out = sheets.map(({ s, id, rows, cols }): FileSheet => {
    const lost: string[] = []
    let lostCount = 0
    const lanes = { rows: {} as Record<string, { size?: number; hidden?: true; look?: number }>, cols: {} as Record<string, { size?: number; hidden?: true; look?: number }> }
    for (const [kind, count] of [['rows', rows], ['cols', cols]] as const) {
      for (const l of s[kind] ?? []) {
        for (let i = l.from; i <= Math.min(l.to, count - 1); i++) {
          const lane = { ...(l.size ? { size: l.size } : {}), ...(l.hidden ? { hidden: true as const } : {}), ...(l.look !== undefined ? { look: l.look } : {}) }
          if (Object.keys(lane).length) lanes[kind][i + 1] = lane
        }
      }
    }
    const cells: FileSheet['cells'] = {}
    const cellLooks: Record<string, Record<string, number>> = {}
    for (const c of s.cells) {
      const [row, col, look, value] = c
      if (row >= rows || col >= cols) continue
      const [r, k] = [String(row + 1), String(col + 1)]
      const under = [lanes.cols[k]?.look, lanes.rows[r]?.look].filter((n) => n !== undefined).map((n) => looks[n])
      const own = look < 0 ? {} : looks[look]
      if (under.length) {
        // a cell of Excel's has all of its look itself; here its column's and
        // row's show through where it says nothing
        const plainer: Record<string, unknown> = { ...own }
        for (const l of under) for (const part of Object.keys(l)) if (!(part in own)) plainer[part] = null
        if (Object.keys(plainer).length) (cellLooks[r] ??= {})[k] = lookOf(plainer as Look)
      } else if (look >= 0) (cellLooks[r] ??= {})[k] = look

      const formula = formulas.get(c)
      const error = value !== null && typeof value === 'object' ? value.e : undefined
      const last = value === null || value === undefined || typeof value === 'object' ? undefined : typeof value === 'number' ? later1904(value, look) : typeof value === 'string' ? value.slice(0, limits.text) : value
      let content: FileCell | undefined = last
      if (formula) {
        const kept = read(formula, id)
        if (kept !== undefined) content = { f: kept, ...(error ? { e: error } : last !== undefined ? { v: last } : {}) }
        else {
          lostCount++
          if (lost.length < many) lost.push(cellName(col, row))
        }
      }
      if (error && !(content && typeof content === 'object')) content = { f: errors.test(error) ? error : '#VALUE!', e: error }
      if (content !== undefined && content !== '') (cells[r] ??= {})[k] = content
    }
    if (lostCount) left.push({ what: 'formula', sheet: s.name, cells: lost, count: lostCount })
    if (s.hidden) left.push({ what: 'hiddenSheet', sheet: s.name })
    const ids = (n: number) => Array.from({ length: n }, (_, i) => String(i + 1))
    const freeze = { rows: Math.min(s.freezeRows ?? 0, 50), cols: Math.min(s.freezeCols ?? 0, 50) }
    return {
      id, name: s.name, cols: ids(cols), rows: ids(rows), cells,
      ...(freeze.rows || freeze.cols ? { freeze } : {}),
      ...(Object.keys(lanes.rows).length || Object.keys(lanes.cols).length ? { lanes } : {}),
      ...(Object.keys(cellLooks).length ? { cellLooks } : {}),
    }
  })
  return { file: { format: 1, sheets: out, ...(looks.length ? { looks } : {}) }, left }
}

// A formula as Excel reads it, without its =; none where Excel would find
// the file damaged by it
function forExcel(kept: string, sheet: string, places: Places): string | undefined {
  if (!whole(parse(kept))) return undefined
  const all = tokens(rewrite(kept, (ref) => shownRef(ref, sheet, places)))
  const out = all.map((k, i) => {
    if (k.t === 'comma') return ','
    return k.t === 'name' && all[i + 1]?.t === 'open' && later.has(k.text) ? `_xlfn.${k.text}` : k.text
  }).join('')
  return out.length > maxLength ? undefined : out
}

// The workbook as an Excel file holds it. A figure of a linked table goes as
// it is now, and so does what is worked out from one.
export function toBook(w: Workbook): Book {
  const looks: Look[] = []
  const known = new Map<string, number>()
  const lookOf = (l: Look): number => {
    if (!Object.keys(l).length) return -1
    const key = JSON.stringify(Object.entries(l).sort((a, b) => (a[0] < b[0] ? -1 : 1)))
    let i = known.get(key)
    if (i === undefined) {
      known.set(key, (i = looks.length))
      looks.push(l)
    }
    return i
  }
  // Excel takes 31 letters for a sheet's name, some not at all, and no two alike
  const names = new Map<string, string>()
  const taken = new Set<string>()
  for (const s of w.sheets()) {
    const name = sheetLabel(s.name.replace(/^'+|'+$/g, ''), (n) => taken.has(n.toLowerCase()) || n.toLowerCase() === 'history')
    taken.add(name.toLowerCase())
    names.set(s.id, name)
  }
  const places: Places = { sheetId: w.sheetId.bind(w), sheetName: (id) => names.get(id), colId: w.colId, rowId: w.rowId, colCount: w.colCount, rowCount: w.rowCount, extent: w.extent }
  const sheets = w.sheets().map((s): BookSheet => {
    const l = w.layout(s.id)!
    const lanes = (kind: 'rows' | 'cols') => {
      const out: BookLane[] = []
      l[kind].forEach((id, i) => {
        const x = w.lane(s.id, kind, id)
        if (!x.size && !x.hidden && !x.look) return
        const lane = { from: i, to: i, ...(x.size ? { size: x.size } : {}), ...(x.hidden ? { hidden: true } : {}), ...(x.look && lookOf(x.look) >= 0 ? { look: lookOf(x.look) } : {}) }
        const last = out.at(-1)
        if (last && last.to === i - 1 && last.size === lane.size && last.hidden === lane.hidden && last.look === lane.look) last.to = i
        else out.push(lane)
      })
      return out
    }
    const [rows, cols] = [lanes('rows'), lanes('cols')]
    // which cells hold anything, or have a look, in the sheet's own order
    const here = new Map<number, Set<number>>()
    const mark = (r: number | undefined, c: number | undefined) => {
      if (r === undefined || c === undefined) return
      const set = here.get(r)
      if (set) set.add(c)
      else here.set(r, new Set([c]))
    }
    for (const [col, column] of w.columns(s.id)) for (const row of column.keys()) mark(l.rowAt.get(row), l.colAt.get(col))
    for (const at of w.ownLooks(s.id)) mark(l.rowAt.get(at.row), l.colAt.get(at.col))
    for (const at of w.linked?.cells(s.id) ?? []) mark(l.rowAt.get(at.row), l.colAt.get(at.col))
    const cells: BookCell[] = []
    for (const r of [...here.keys()].sort((a, b) => a - b)) {
      for (const c of [...here.get(r)!].sort((a, b) => a - b)) {
        const at = { sheet: s.id, col: l.cols[c], row: l.rows[r] }
        const held: Content | undefined = w.lent?.(at.sheet, at.col, at.row) === undefined ? w.content(at) : undefined
        const v = w.value(at)
        const value = !isError(v) ? v : errors.test(v.code) ? { e: v.code } : v.code // Excel has no word for a circle
        const look = lookOf(w.look(at))
        if (typeof held === 'object') {
          const f = forExcel(held.f, s.id, places)
          if (f !== undefined) cells.push([r, c, look, isError(v) ? null : v, f])
          // what only this sheet understands is given as what it comes to
          else if (value !== null) cells.push([r, c, look, value])
        } else if (value !== null) cells.push([r, c, look, value])
        else if (look >= 0) cells.push([r, c, look])
      }
    }
    return { name: names.get(s.id)!, ...(s.freezeRows ? { freezeRows: s.freezeRows } : {}), ...(s.freezeCols ? { freezeCols: s.freezeCols } : {}), rows, cols, cells }
  })
  return { sheets, ...(looks.length ? { looks } : {}) }
}
