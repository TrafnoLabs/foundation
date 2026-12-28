// What can be done to a block of cells at once: copied, cut, pasted, filled
// on, cleared and given a look. Each is one change, so one thing to undo.

import { cellName } from './address.ts'
import type { CellId, Content } from './engine.ts'
import { isDatePattern, isMonthPattern, show } from './format.ts'
import { keep, moved, rewrite, shown, writeKept, type Corner, type Extent, type Ref } from './formula.ts'
import { dateOf, dateSerial, isError, type Value } from './values.ts'
import { limits, type Look, type Workbook } from './workbook.ts'

// A block of cells copied, as another window can read it too
export interface Clip {
  id: string
  // where it was copied from, for the formulas that move with it
  at: { col: number; row: number; sheet: string }
  cut?: { sheet: string; cols: string[]; rows: string[] }
  // a cell as it would be typed (a formula by its names), and its look
  cells: { t?: string; k?: string; v?: number | string | boolean; l?: Look }[][]
}

export type Reach = 'cells' | 'rows' | 'cols' // whole rows, whole columns

export function cellsOf(w: Workbook, e: Extent): CellId[] {
  const l = w.layout(e.sheet)
  const out: CellId[] = []
  if (l) for (let r = e.row0; r <= e.row1; r++) for (let c = e.col0; c <= e.col1; c++) out.push({ sheet: e.sheet, col: l.cols[c], row: l.rows[r] })
  return out
}

// The cells of a block that hold something or have a look, however large it is
export function filled(w: Workbook, e: Extent): CellId[] {
  const l = w.layout(e.sheet)
  const out: CellId[] = []
  if (!l) return out
  for (let c = e.col0; c <= e.col1; c++) {
    for (const row of w.column(e.sheet, l.cols[c])?.keys() ?? []) {
      const at = l.rowAt.get(row)
      if (at !== undefined && at >= e.row0 && at <= e.row1) out.push({ sheet: e.sheet, col: l.cols[c], row })
    }
  }
  for (const at of w.linked?.cells(e.sheet) ?? []) {
    const [c, r] = [l.colAt.get(at.col), l.rowAt.get(at.row)]
    if (c !== undefined && r !== undefined && c >= e.col0 && c <= e.col1 && r >= e.row0 && r <= e.row1) out.push(at)
  }
  return out
}

// The block as far as anything is in it: a whole column ends at its last cell
export function trimmed(w: Workbook, e: Extent): Extent {
  if (e.row1 - e.row0 < 1000 && e.col1 - e.col0 < 100) return e
  const l = w.layout(e.sheet)!
  let [row, col] = [e.row0, e.col0]
  for (const at of filled(w, e)) {
    row = Math.max(row, l.rowAt.get(at.row)!)
    col = Math.max(col, l.colAt.get(at.col)!)
  }
  return { ...e, row1: Math.min(e.row1, row), col1: Math.min(e.col1, col) }
}

export function display(w: Workbook, at: CellId): string {
  return show(w.value(at), w.look(at).n).text
}

export interface Stats {
  count: number // cells that hold something
  numbers: number
  sum: number
  average?: number
  min?: number
  max?: number
  format?: string // the first number's
}

export function stats(w: Workbook, e: Extent): Stats {
  const s: Stats = { count: 0, numbers: 0, sum: 0 }
  const all: number[] = []
  const see = (at: CellId) => {
    const v = w.value(at)
    if (v === null || v === '') return
    s.count++
    if (typeof v !== 'number') return
    s.numbers++
    all.push(v)
    s.format ??= w.look(at).n
    s.min = Math.min(s.min ?? v, v)
    s.max = Math.max(s.max ?? v, v)
  }
  for (const at of filled(w, e)) see(at)
  // as SUM adds: without the crumbs of adding in twos
  s.sum = Number(all.reduce((a, b) => a + b, 0).toPrecision(15))
  if (all.length) s.average = Number((s.sum / all.length).toPrecision(15))
  return s
}

// Whether any of a block is a linked table's
export function lends(w: Workbook, e: Extent): boolean {
  if (!w.lent || !w.lends(e.sheet)) return false
  return cellsOf(w, trimmed(w, e)).some((at) => w.lent!(at.sheet, at.col, at.row) !== undefined)
}

// Copying

export function copy(w: Workbook, e: Extent, id: string, cut = false): Clip {
  e = trimmed(w, e)
  // an app's table is copied and never moved out of its app
  if (lends(w, e)) cut = false
  const l = w.layout(e.sheet)!
  const cells: Clip['cells'] = []
  for (let r = e.row0; r <= e.row1; r++) {
    cells.push(l.cols.slice(e.col0, e.col1 + 1).map((col) => {
      const at = { sheet: e.sheet, col, row: l.rows[r] }
      const c = w.held(at)
      const look = w.look(at)
      return {
        ...(typeof c === 'object' ? { k: c.f, t: shown(c.f, e.sheet, w) } : c === undefined ? {} : { v: c }),
        ...(Object.keys(look).length ? { l: look } : {}),
      }
    }))
  }
  return {
    id, at: { sheet: e.sheet, col: e.col0, row: e.row0 }, cells,
    ...(cut ? { cut: { sheet: e.sheet, cols: l.cols.slice(e.col0, e.col1 + 1), rows: l.rows.slice(e.row0, e.row1 + 1) } } : {}),
  }
}

// The block as text, as Excel and Google Sheets give and take it: tabs
// between cells, a line for each row, quotes round what holds either
export function asText(w: Workbook, e: Extent): string {
  e = trimmed(w, e)
  const l = w.layout(e.sheet)!
  const lines: string[] = []
  for (let r = e.row0; r <= e.row1; r++) {
    lines.push(l.cols.slice(e.col0, e.col1 + 1).map((col) => quoted(display(w, { sheet: e.sheet, col, row: l.rows[r] }), '\t')).join('\t'))
  }
  return lines.join('\n')
}

export function quoted(text: string, between: string): string {
  return text.includes(between) || /["\r\n]/.test(text) ? `"${text.replaceAll('"', '""')}"` : text
}

const escape = (s: string) => s.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;')
const mark = 'data-axiom-cells'

// The same as a page's table, which carries the clip for another window
export function asHtml(w: Workbook, clip: Clip): string {
  const text = (c: number, r: number) => display(w, { sheet: clip.at.sheet, col: w.colId(clip.at.sheet, clip.at.col + c)!, row: w.rowId(clip.at.sheet, clip.at.row + r)! })
  const rows = clip.cells.map((row, i) => `<tr>${row.map((c, j) => {
    const l = c.l ?? {}
    const style = [l.b && 'font-weight:bold', l.i && 'font-style:italic', l.c && `color:${l.c}`, l.bg && `background:${l.bg}`, l.al && `text-align:${l.al}`].filter(Boolean).join(';')
    return `<td${style ? ` style="${style}"` : ''}>${escape(text(j, i))}</td>`
  }).join('')}</tr>`)
  return `<table ${mark}="${escape(JSON.stringify({ ...clip, cut: undefined }))}">${rows.join('')}</table>`
}

// The clip another window's copy carries. It is read as anything a stranger
// sends is: only what a cell can hold is taken.
export function readHtml(raw: string): Clip | undefined {
  try {
    const c = JSON.parse(raw) as Clip
    if (typeof c.id !== 'string' || !Array.isArray(c.cells) || !c.cells.length || !Number.isInteger(c.at?.col) || !Number.isInteger(c.at?.row)) return undefined
    const width = c.cells[0].length
    if (c.cells.some((r) => !Array.isArray(r) || r.length !== width)) return undefined
    return {
      id: c.id, at: { sheet: String(c.at.sheet), col: c.at.col, row: c.at.row },
      cells: c.cells.map((r) => r.map((x) => ({
        ...(typeof x.t === 'string' ? { k: '', t: x.t } : ['number', 'string', 'boolean'].includes(typeof x.v) ? { v: x.v } : {}),
        ...(x.l && typeof x.l === 'object' ? { l: cleanLook(x.l) } : {}),
      }))),
    }
  } catch {
    return undefined
  }
}

function cleanLook(l: Look): Look {
  const out: Record<string, unknown> = {}
  if (typeof l.n === 'string' && l.n.length < 200) out.n = l.n
  for (const k of ['b', 'i', 'u', 's', 'wrap'] as const) if (l[k]) out[k] = true
  for (const k of ['c', 'bg'] as const) if (/^#[0-9a-f]{6}$/i.test(String(l[k]))) out[k] = l[k]
  if (['left', 'center', 'right'].includes(String(l.al))) out.al = l.al
  if (/^[trbl]{1,4}$/.test(String(l.line))) out.line = l.line
  return out as Look
}

export const clipMark = mark

// Text from a clipboard or a .csv, as rows of cells
export function readText(text: string, between = '\t'): string[][] {
  const rows: string[][] = []
  let row: string[] = []
  let cell = ''
  let i = 0
  text = text.replace(/\r\n?/g, '\n').replace(/^\ufeff/, '')
  // one last line end is how both write the end, not an empty row
  if (text.endsWith('\n')) text = text.slice(0, -1)
  for (;;) {
    if (cell === '' && text[i] === '"') {
      const close = closing(text, i + 1)
      const after = text[close + 1]
      if (close > 0 && (after === undefined || after === between || after === '\n')) {
        cell = text.slice(i + 1, close).replaceAll('""', '"')
        i = close + 1
      }
    }
    while (i < text.length && text[i] !== between && text[i] !== '\n') cell += text[i++]
    row.push(cell)
    cell = ''
    if (i >= text.length) break
    if (text[i] === '\n') {
      rows.push(row)
      row = []
    }
    i++
  }
  rows.push(row)
  return rows
}

function closing(text: string, from: number): number {
  for (let i = from; i < text.length; i++) {
    if (text[i] !== '"') continue
    if (text[i + 1] === '"') i++
    else return i
  }
  return -1
}

// Pasting

// Makes sure the sheet reaches so far; false when it may not
function reach(w: Workbook, sheet: string, col: number, row: number): boolean {
  if (col >= limits.cols || row >= limits.rows) return false
  const l = w.layout(sheet)!
  if (col >= l.cols.length) w.insert(sheet, 'cols', l.cols.length, col + 1 - l.cols.length)
  if (row >= l.rows.length) w.insert(sheet, 'rows', l.rows.length, row + 1 - l.rows.length)
  return true
}

// How many times what is pasted goes into what is selected, each way
function times(to: Extent, rows: number, cols: number): [number, number] {
  const [h, v] = [to.row1 - to.row0 + 1, to.col1 - to.col0 + 1]
  return h % rows === 0 && v % cols === 0 ? [h / rows, v / cols] : [1, 1]
}

export type PasteWhat = 'all' | 'values' | 'looks'

// Puts a clip in at a block's first cell, over the whole block when it goes
// into it evenly. What it now covers; undefined when it does not fit.
export function paste(w: Workbook, clip: Clip, to: Extent, what: PasteWhat = 'all', sameBook = true): Extent | undefined {
  const [rows, cols] = [clip.cells.length, clip.cells[0]?.length ?? 0]
  if (!rows || !cols) return undefined
  if (clip.cut && sameBook) {
    const out = { sheet: to.sheet, col0: to.col0, row0: to.row0, col1: to.col0 + cols - 1, row1: to.row0 + rows - 1 }
    let ok = false
    if (!lends(w, out)) {
      w.change(() => (ok = reach(w, to.sheet, out.col1, out.row1) && moveCells(w, clip.cut!, out)))
      return ok ? out : undefined
    }
  }
  const [down, across] = times(trimmedTo(to, rows, cols), rows, cols)
  const out = { sheet: to.sheet, col0: to.col0, row0: to.row0, col1: to.col0 + cols * across - 1, row1: to.row0 + rows * down - 1 }
  let ok = false
  w.change(() => {
    if (!(ok = reach(w, to.sheet, out.col1, out.row1))) return
    const l = w.layout(to.sheet)!
    const values = clip.cells
    // read before any is written: a block may be pasted over its own part
    const worked = what === 'values' && sameBook ? values.map((r, i) => r.map((c, j) => (c.k === undefined ? undefined : valueAt(w, clip.at.sheet, clip.at.col + j, clip.at.row + i)))) : undefined
    for (let r = out.row0; r <= out.row1; r++) {
      for (let c = out.col0; c <= out.col1; c++) {
        const [i, j] = [(r - out.row0) % rows, (c - out.col0) % cols]
        const from = values[i][j]
        const at = { sheet: to.sheet, col: l.cols[c], row: l.rows[r] }
        if (what !== 'looks') {
          let content: Content | undefined = from.v
          if (from.k !== undefined) {
            const [dc, dr] = [c - (clip.at.col + j), r - (clip.at.row + i)]
            if (worked) content = plain(worked[i][j] ?? null)
            else if (sameBook) content = { f: moved(from.k, clip.at.sheet, dc, dr, w, to.sheet) }
            else content = { f: moved(keep(from.t ?? '', to.sheet, w), to.sheet, dc, dr, w) }
          }
          w.setContent(at, content)
        }
        if (what !== 'values') wear(w, at, from.l ?? {})
      }
    }
  })
  return ok ? out : undefined
}

// A selection of whole rows or columns takes one copy each way it is whole
const trimmedTo = (to: Extent, rows: number, cols: number): Extent => (to.row1 - to.row0 > 5000 || to.col1 - to.col0 > 500 ? { ...to, row1: to.row0 + rows - 1, col1: to.col0 + cols - 1 } : to)

const valueAt = (w: Workbook, sheet: string, col: number, row: number): Value => {
  const [c, r] = [w.colId(sheet, col), w.rowId(sheet, row)]
  return c && r ? w.value({ sheet, col: c, row: r }) : null
}
const plain = (v: Value): Content | undefined => (v === null ? undefined : isError(v) ? v.code : v)

const lookParts = ['n', 'b', 'i', 'u', 's', 'c', 'bg', 'al', 'wrap', 'line'] as const

// Gives a cell exactly this look
function wear(w: Workbook, at: CellId, look: Look) {
  const now = w.look(at) as Record<string, unknown>
  const patch: Record<string, unknown> = {}
  for (const k of lookParts) if (now[k] !== look[k]) patch[k] = look[k]
  if (Object.keys(patch).length) w.setLook([at], patch)
}

// Puts text in as if each cell of it were typed
export function pasteText(w: Workbook, rows: string[][], to: Extent, asTyped = true): Extent | undefined {
  const cols = Math.max(...rows.map((r) => r.length))
  const [down, across] = times(trimmedTo(to, rows.length, cols), rows.length, cols)
  const out = { sheet: to.sheet, col0: to.col0, row0: to.row0, col1: to.col0 + cols * across - 1, row1: to.row0 + rows.length * down - 1 }
  let ok = false
  w.change(() => {
    if (!(ok = reach(w, to.sheet, out.col1, out.row1))) return
    const l = w.layout(to.sheet)!
    for (let r = out.row0; r <= out.row1; r++) {
      for (let c = out.col0; c <= out.col1; c++) {
        const text = rows[(r - out.row0) % rows.length][(c - out.col0) % cols] ?? ''
        const at = { sheet: to.sheet, col: l.cols[c], row: l.rows[r] }
        // from a file, what begins with = is text: a stranger's formula is not run
        if (!asTyped && text.startsWith('=')) w.setContent(at, text)
        else w.type(at, text)
      }
    }
  })
  return ok ? out : undefined
}

// Moves cells to another place. What reads them reads them there.
export function moveCells(w: Workbook, from: { sheet: string; cols: string[]; rows: string[] }, to: Extent): boolean {
  const l = w.layout(to.sheet)
  const was = w.layout(from.sheet)
  if (!l || !was) return false
  // rows and columns somebody took out since are left behind
  const cols = new Map(from.cols.map((c, i) => [c, l.cols[to.col0 + i]]))
  const rows = new Map(from.rows.map((r, i) => [r, l.rows[to.row0 + i]]))
  const held: { at: CellId; content?: Content; look: Look }[] = []
  const [c0, r0] = [was.colAt.get(from.cols[0]), was.rowAt.get(from.rows[0])]
  if (c0 === to.col0 && r0 === to.row0 && from.sheet === to.sheet) return true // where they are
  for (const [row, r] of rows) for (const [col, c] of cols) if (c && r && was.colAt.has(col) && was.rowAt.has(row)) held.push({ at: { sheet: to.sheet, col: c, row: r }, content: w.content({ sheet: from.sheet, col, row }), look: w.look({ sheet: from.sheet, col, row }) })

  const inside = (e: Extent) => e.sheet === from.sheet && c0 !== undefined && r0 !== undefined && e.col0 >= c0 && e.row0 >= r0 && e.col1 < c0 + from.cols.length && e.row1 < r0 + from.rows.length
  // a formula in cells taken to another sheet goes on reading the sheet it was on
  const follow = (f: string, own: string, target: string) => rewrite(f, (ref) => {
    const at = w.extent(ref, own)
    const goes = at && ref.from.col && ref.from.row && inside(at)
    const sheet = goes ? to.sheet : (ref.sheet ?? own)
    const corner = (c: Corner): Corner => (goes ? { ...c, col: cols.get(c.col!) ?? c.col, row: rows.get(c.row!) ?? c.row } : c)
    const out: Ref = { from: corner(ref.from), ...(ref.to ? { to: corner(ref.to) } : {}), ...(sheet !== target || (ref.sheet && !goes) ? { sheet } : {}) }
    return writeKept(out)
  })
  const others: { at: CellId; f: string }[] = []
  for (const sheet of w.sheetIds()) {
    for (const [col, column] of w.columns(sheet)) {
      for (const [row, c] of column) {
        if (typeof c !== 'object' || (sheet === from.sheet && cols.has(col) && rows.has(row))) continue
        const f = follow(c.f, sheet, sheet)
        if (f !== c.f) others.push({ at: { sheet, col, row }, f })
      }
    }
  }
  const moving = held.map((h) => ({ ...h, content: typeof h.content === 'object' ? { f: follow(h.content.f, from.sheet, to.sheet) } : h.content }))
  w.change(() => {
    for (const [row] of rows) {
      for (const [col] of cols) {
        w.setContent({ sheet: from.sheet, col, row }, undefined)
        wear(w, { sheet: from.sheet, col, row }, {})
      }
    }
    for (const o of others) w.setContent(o.at, { f: o.f })
    for (const m of moving) {
      w.setContent(m.at, m.content)
      wear(w, m.at, m.look)
    }
  })
  return true
}

// Filling on

const names = [
  ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'],
  ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'],
  ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'],
  ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'],
]

const mod = (a: number, n: number) => ((a % n) + n) % n

// What comes n places after the last of these (before the first, when n is
// below 0): numbers and dates go on by their step, Week 1 to Week 2,
// Monday to Tuesday, and anything else begins again
export function goOn(from: readonly (Content | undefined)[], date: boolean, monthly = false): (n: number) => Content | undefined {
  const count = from.length
  const again = (n: number) => from[mod(n > 0 ? n - 1 : n, count)]
  if (from.every((c): c is number => typeof c === 'number')) {
    if (count === 1 && !monthly) return date ? (n) => from[0] + n : again
    const months = date ? from.map((v) => dateOf(v)) : undefined
    if (months) {
      const at = months.map((d) => d.getUTCFullYear() * 12 + d.getUTCMonth())
      const step = count === 1 ? 1 : at[1] - at[0]
      const last = (d: Date) => new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + 1, 0)).getUTCDate() === d.getUTCDate()
      const ends = months.every(last)
      if (step && at.every((m, i) => i === 0 || m - at[i - 1] === step) && (ends || months.every((d) => d.getUTCDate() === months[0].getUTCDate()))) {
        return (n) => {
          const m = (n > 0 ? at[count - 1] : at[0]) + step * n
          const end = new Date(Date.UTC(Math.floor(m / 12), mod(m, 12) + 1, 0)).getUTCDate()
          return dateSerial(Math.floor(m / 12), mod(m, 12) + 1, ends ? end : Math.min(end, months[0].getUTCDate()))
        }
      }
    }
    // the straight line that comes nearest to them, which goes through even steps
    const mean = from.reduce((a, b) => a + b, 0) / count
    const middle = (count - 1) / 2
    let [up, along] = [0, 0]
    from.forEach((v, i) => {
      up += (i - middle) * (v - mean)
      along += (i - middle) ** 2
    })
    const step = up / along
    return (n) => Number((mean + step * ((n > 0 ? count - 1 + n : n) - middle)).toPrecision(12))
  }
  if (from.every((c): c is string => typeof c === 'string')) {
    for (const list of names) {
      const at = from.map((c) => list.findIndex((name) => name.toLowerCase() === c.toLowerCase()))
      if (at.includes(-1)) continue
      const step = count === 1 ? 1 : at[1] - at[0]
      if (at.every((v, i) => i === 0 || mod(v - at[i - 1], list.length) === mod(step, list.length))) return (n) => list[mod((n > 0 ? at[count - 1] : at[0]) + step * n, list.length)]
    }
    const ends = from.map((c) => /^(.*?)(\d+)$/s.exec(c))
    if (ends.every((m) => m && m[1] === ends[0]![1] && m[2].length < 10)) {
      const at = ends.map((m) => Number(m![2]))
      const step = count === 1 ? 1 : at[1] - at[0]
      if (at.every((v, i) => i === 0 || v - at[i - 1] === step)) {
        return (n) => ends[0]![1] + String(Math.abs((n > 0 ? at[count - 1] : at[0]) + step * n)).padStart(ends[0]![2].startsWith('0') ? ends[0]![2].length : 0, '0')
      }
    }
  }
  return again
}

// Fills a block on into a larger one that holds it, one way
export function fill(w: Workbook, from: Extent, to: Extent) {
  const sheet = from.sheet
  const l = w.layout(sheet)!
  const down = to.col0 === from.col0 && to.col1 === from.col1
  const [a0, a1, b0, b1] = down ? [from.row0, from.row1, to.row0, to.row1] : [from.col0, from.col1, to.col0, to.col1]
  const size = a1 - a0 + 1
  const id = (along: number, across: number): CellId => (down ? { sheet, col: l.cols[across], row: l.rows[along] } : { sheet, col: l.cols[along], row: l.rows[across] })
  w.change(() => {
    for (let x = down ? from.col0 : from.row0; x <= (down ? from.col1 : from.row1); x++) {
      const source = Array.from({ length: size }, (_, i) => id(a0 + i, x))
      const contents = source.map((at) => w.held(at))
      const looks = source.map((at) => w.look(at))
      const next = goOn(contents, isDatePattern(looks[0].n), isMonthPattern(looks[0].n))
      for (let i = b0; i <= b1; i++) {
        if (i >= a0 && i <= a1) continue
        const like = mod(i - a0, size)
        const c = contents[like]
        const by = i - (a0 + like)
        const at = id(i, x)
        w.setContent(at, typeof c === 'object' ? { f: moved(c.f, sheet, down ? 0 : by, down ? by : 0, w) } : next(i > a1 ? i - a1 : i - a0))
        wear(w, at, looks[like])
      }
    }
  })
}

export function clear(w: Workbook, e: Extent) {
  const cells = filled(w, e)
  w.change(() => {
    for (const at of cells) w.setContent(at, undefined)
  })
}

// Gives a block a look: whole rows and columns wear it themselves, so what
// is typed in them later wears it too
export function style(w: Workbook, e: Extent, how: Reach, patch: Partial<Record<keyof Look, unknown>>) {
  const l = w.layout(e.sheet)!
  if (how === 'cells') return w.setLook(cellsOf(w, e), patch)
  const ids = how === 'rows' ? l.rows.slice(e.row0, e.row1 + 1) : l.cols.slice(e.col0, e.col1 + 1)
  const merged = (look: Look | undefined): Look | null => {
    const out = { ...(look as Record<string, unknown> | undefined) }
    for (const [k, v] of Object.entries(patch)) {
      if (v === undefined || v === false) delete out[k]
      else out[k] = v
    }
    return Object.keys(out).length ? (out as Look) : null
  }
  w.change(() => {
    for (const id of ids) w.setLane(e.sheet, how, [id], { look: merged(w.lane(e.sheet, how, id).look) })
    // what a cell in them says itself would win: it is told the same
    const own = w.ownLooks(e.sheet).filter((at) => {
      const [c, r] = [l.colAt.get(at.col), l.rowAt.get(at.row)]
      return c !== undefined && r !== undefined && c >= e.col0 && c <= e.col1 && r >= e.row0 && r <= e.row1
    })
    w.setLook(own, patch)
    // and so would a row's look over a column's, or a column's under a plain row
    const across = how === 'cols' ? 'rows' : 'cols'
    const cross = l[across].filter((id) => {
      const look = w.lane(e.sheet, across, id).look as Record<string, unknown> | undefined
      return look && Object.keys(patch).some((k) => look[k] !== undefined)
    })
    if (cross.length) w.setLook(cross.flatMap((x) => ids.map((id) => (how === 'cols' ? { sheet: e.sheet, col: id, row: x } : { sheet: e.sheet, col: x, row: id }))), patch)
  })
}

// Lines round, inside or away from a block
export type Lines = 'all' | 'outer' | 'none' | 'top' | 'bottom'

export function border(w: Workbook, e: Extent, lines: Lines) {
  const l = w.layout(e.sheet)!
  w.change(() => {
    for (let r = e.row0; r <= e.row1; r++) {
      for (let c = e.col0; c <= e.col1; c++) {
        const at = { sheet: e.sheet, col: l.cols[c], row: l.rows[r] }
        const sides = new Set(lines === 'none' || lines === 'all' ? [] : (w.look(at).line ?? '').split(''))
        if (lines === 'all') for (const s of 'trbl') sides.add(s)
        if ((lines === 'outer' || lines === 'top') && r === e.row0) sides.add('t')
        if ((lines === 'outer' || lines === 'bottom') && r === e.row1) sides.add('b')
        if (lines === 'outer' && c === e.col0) sides.add('l')
        if (lines === 'outer' && c === e.col1) sides.add('r')
        const line = [...'trbl'].filter((s) => sides.has(s)).join('')
        w.setLook([at], { line: line || undefined })
      }
    }
  })
}

export function nameOf(e: Extent, how: Reach = 'cells'): string {
  if (how === 'rows') return `${e.row0 + 1}:${e.row1 + 1}`
  const [a, b] = [cellName(e.col0, e.row0), cellName(e.col1, e.row1)]
  if (how === 'cols') return `${a.replace(/\d+/, '')}:${b.replace(/\d+/, '')}`
  return a === b ? a : `${a}:${b}`
}
