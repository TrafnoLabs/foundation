// A workbook several people edit at once: a Yjs document in which every
// cell, every cell's look, and every row's and column's place is an entry
// of its own, under ids that never change. So two people in two cells never
// meet, in one cell the later one stands whole, and a row put in or taken
// out moves nothing. A row taken out is marked and not erased: undoing it
// brings it back with what somebody typed there meanwhile, and a sum that
// ended at it still knows where it ended.
//
// The file (<name>.sheet.json) is written and read here too. The server
// relays the document's changes and never reads them.

import * as Y from 'yjs'
import { Engine, type CellId, type Change, type Content, type Layout, type Source, type TableValues } from './engine.ts'
import { keep, readKept, rewrite, shown, tokens, type Extent, type Places, type Ref } from './formula.ts'
import { isDatePattern, show } from './format.ts'
import type { LinkedTables } from './linked.ts'
import { byRank, run } from './rank.ts'
import { dateOf, isError, numberText, readNumber, type Value } from './values.ts'

export interface Look {
  n?: string // how numbers are shown: an Excel pattern
  b?: true // bold
  i?: true
  u?: true
  s?: true // struck through
  c?: string // the text's colour, #rrggbb
  bg?: string // the fill
  al?: 'left' | 'center' | 'right'
  wrap?: true
  line?: string // sides with a border: any of t r b l
}

export interface SheetInfo {
  id: string
  name: string
  freezeRows: number
  freezeCols: number
}

export interface Lane {
  size?: number // pixels, the sheet's usual when none
  hidden?: boolean
  look?: Look // for the whole row or column
}

export interface Typed {
  content?: Content // none empties the cell
  format?: string // how it was typed
}

export const limits = { sheets: 200, rows: 100_000, cols: 2_000, cells: 500_000, text: 32_767 }

const defaults = { rows: 200, cols: 26 }

type Lanes = 'rows' | 'cols'

interface Sheet {
  id: string
  rows: Y.Map<unknown>
  cols: Y.Map<unknown>
  cells: Y.Map<unknown>
  looks: Y.Map<unknown>
  extras: Y.Map<unknown> // linked tables, charts and proposals, by id
  // the cells as the engine reads them: column, then row
  columns: Map<string, Map<string, Content>>
  layout?: Layout & { rowRanks: string[]; colRanks: string[] }
}

export interface Changed {
  cells: CellId[] // whose content, value or look may be another
  layout: Set<string> // sheets whose rows, columns or their sizes are others
  sheets: boolean // which sheets there are, or their names
  extras: Set<string>
}

const letters = '0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz'
export function newId(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(9))
  let out = ''
  for (const b of bytes) out += letters[b % 62]
  return out
}

const idOk = /^[A-Za-z0-9_-]{1,40}$/

export class Workbook implements Source, Places {
  readonly doc: Y.Doc
  readonly engine: Engine
  readonly undo: Y.UndoManager
  // What this person's own changes carry, so undo takes back only them
  readonly own = { own: true }
  lent?: (sheet: string, col: string, row: string) => Value | undefined
  // The apps' tables that stand in it (80b-1), when something reads them
  linked?: LinkedTables
  table = (id: string): TableValues | undefined => this.linked?.values(id)
  tableRef = (name: string, inside: string) => this.linked?.ref(name, inside)
  tableName = (table: string, col?: string, row?: string) => this.linked?.name(table, col, row)
  lends = (sheet: string) => this.linked?.has(sheet) ?? false

  private readonly sheetMap: Y.Map<unknown>
  private readonly open = new Map<string, Sheet>()
  private order?: SheetInfo[]
  private depth = 0
  private readonly listeners = new Set<(c: Changed) => void>()

  constructor(doc: Y.Doc = new Y.Doc()) {
    this.doc = doc
    this.sheetMap = doc.getMap('sheets')
    this.engine = new Engine(this)
    this.undo = new Y.UndoManager(doc, { trackedOrigins: new Set([this.own]), captureTimeout: 0, captureTransaction: (t) => t.changed.size > 0 })
    for (const id of this.sheetIds()) this.opened(id)
    this.engine.rebuild()
    doc.on('afterTransaction', this.onTransaction)
  }

  destroy() {
    this.doc.off('afterTransaction', this.onTransaction)
    this.undo.destroy()
  }

  onChange(f: (c: Changed) => void): () => void {
    this.listeners.add(f)
    return () => this.listeners.delete(f)
  }

  // Reading

  sheets(): readonly SheetInfo[] {
    if (this.order) return this.order
    const out: (SheetInfo & { rank: string })[] = []
    for (const [key, rank] of this.sheetMap.entries()) {
      if (key.includes('/') || typeof rank !== 'string' || this.sheetMap.get(`${key}/x`)) continue
      out.push({
        id: key, rank, name: String(this.sheetMap.get(`${key}/name`) ?? 'Sheet'),
        freezeRows: Number(this.sheetMap.get(`${key}/freezeRows`) ?? 0), freezeCols: Number(this.sheetMap.get(`${key}/freezeCols`) ?? 0),
      })
    }
    out.sort(byRank)
    // two people may name two sheets alike at one moment: the later in the
    // row of tabs is shown with a number, or a formula could mean either
    const seen = new Set<string>()
    for (const s of out) {
      const name = s.name
      for (let i = 2; seen.has(s.name.toLowerCase()); i++) s.name = `${name} (${i})`
      seen.add(s.name.toLowerCase())
    }
    return (this.order = out)
  }

  sheetIds(): string[] {
    return this.sheets().map((s) => s.id)
  }

  sheetId(name: string): string | undefined {
    return this.sheets().find((s) => s.name.toLowerCase() === name.toLowerCase())?.id
  }

  sheetName(id: string): string | undefined {
    return this.sheets().find((s) => s.id === id)?.name
  }

  layout(sheet: string): (Layout & { rowRanks: string[]; colRanks: string[] }) | undefined {
    const s = this.open.get(sheet)
    if (!s) return undefined
    if (!s.layout) {
      const [rows, rowRanks] = this.inOrder(s.rows)
      const [cols, colRanks] = this.inOrder(s.cols)
      s.layout = { rows, cols, rowRanks, colRanks, rowAt: new Map(rows.map((r, i) => [r, i])), colAt: new Map(cols.map((c, i) => [c, i])) }
    }
    return s.layout
  }

  private inOrder(map: Y.Map<unknown>): [string[], string[]] {
    const out: { id: string; rank: string }[] = []
    for (const [id, rank] of map.entries()) if (typeof rank === 'string' && !id.includes('/') && !map.get(`${id}/x`)) out.push({ id, rank })
    out.sort(byRank)
    return [out.map((o) => o.id), out.map((o) => o.rank)]
  }

  column(sheet: string, col: string): ReadonlyMap<string, Content> | undefined {
    return this.open.get(sheet)?.columns.get(col)
  }

  columns(sheet: string): Iterable<[string, ReadonlyMap<string, Content>]> {
    return this.open.get(sheet)?.columns ?? []
  }

  content(at: CellId): Content | undefined {
    return this.column(at.sheet, at.col)?.get(at.row)
  }

  // What a cell holds as it would be copied: a linked table's value too
  held(at: CellId): Content | undefined {
    const v = this.lent?.(at.sheet, at.col, at.row)
    return v === undefined ? this.content(at) : v === null || isError(v) ? undefined : v
  }

  display = (v: Value, format?: string) => show(v, format).text

  value(at: CellId): Value {
    return this.engine.value(at.sheet, at.col, at.row)
  }

  // A cell's look: its own over its row's over its column's
  look(at: CellId): Look {
    const s = this.open.get(at.sheet)
    if (!s) return {}
    const [c, r, own] = [s.cols.get(`${at.col}/look`), s.rows.get(`${at.row}/look`), s.looks.get(`${at.col}.${at.row}`)] as (Look | undefined)[]
    const lent = this.linked?.look(at)
    return c || r || lent ? without({ ...lent, ...c, ...r, ...own }) : (own ?? {})
  }

  // Cells that have a look of their own
  ownLooks(sheet: string): CellId[] {
    return [...(this.open.get(sheet)?.looks.keys() ?? [])].map((key) => ({ sheet, col: key.slice(0, key.indexOf('.')), row: key.slice(key.indexOf('.') + 1) }))
  }

  lane(sheet: string, kind: Lanes, id: string): Lane {
    const map = this.open.get(sheet)?.[kind]
    const size = map?.get(`${id}/size`)
    const look = map?.get(`${id}/look`) as Look | undefined
    return { ...(typeof size === 'number' ? { size } : {}), ...(map?.get(`${id}/hidden`) ? { hidden: true } : {}), ...(look ? { look } : {}) }
  }

  extras(sheet: string): [string, Record<string, unknown>][] {
    return [...(this.open.get(sheet)?.extras.entries() ?? [])].filter((e): e is [string, Record<string, unknown>] => !!e[1] && typeof e[1] === 'object').sort((a, b) => (a[0] < b[0] ? -1 : 1))
  }

  extra(sheet: string, id: string): Record<string, unknown> | undefined {
    return this.open.get(sheet)?.extras.get(id) as Record<string, unknown> | undefined
  }

  colId = (sheet: string, at: number) => this.layout(sheet)?.cols[at]
  rowId = (sheet: string, at: number) => this.layout(sheet)?.rows[at]
  colCount = (sheet: string) => this.layout(sheet)?.cols.length ?? 0
  rowCount = (sheet: string) => this.layout(sheet)?.rows.length ?? 0

  extent = (ref: Ref, own: string): Extent | undefined => {
    const sheet = ref.sheet ?? own
    const l = this.sheetName(sheet) === undefined ? undefined : this.layout(sheet)
    if (!l) return undefined
    const s = this.open.get(sheet)!
    if (!ref.to) {
      const [x, y] = [l.colAt.get(ref.from.col ?? ''), l.rowAt.get(ref.from.row ?? '')]
      return x === undefined || y === undefined ? undefined : { sheet, col0: x, col1: x, row0: y, row1: y }
    }
    const cols = this.reach(ref.from.col, ref.to.col, l.colAt, l.colRanks, s.cols)
    const rows = this.reach(ref.from.row, ref.to.row, l.rowAt, l.rowRanks, s.rows)
    return cols && rows && { sheet, col0: cols[0], col1: cols[1], row0: rows[0], row1: rows[1] }
  }

  // Where a row (or column) stands, or for one taken out the one that is now
  // in its place
  near(sheet: string, kind: Lanes, id: string): { i: number; here: boolean } | undefined {
    const [s, l] = [this.open.get(sheet), this.layout(sheet)]
    if (!s || !l) return undefined
    const i = (kind === 'rows' ? l.rowAt : l.colAt).get(id)
    if (i !== undefined) return { i, here: true }
    const rank = s[kind].get(id)
    if (typeof rank !== 'string') return undefined
    const next = (kind === 'rows' ? l.rowRanks : l.colRanks).findIndex((r) => r >= rank)
    return { i: next < 0 ? l[kind].length - 1 : next, here: false }
  }

  // From one row (or column) to another as they stand now. Where one is
  // gone, the block ends at the nearest that is left inside it.
  private reach(from: string | undefined, to: string | undefined, at: ReadonlyMap<string, number>, ranks: string[], map: Y.Map<unknown>): [number, number] | undefined {
    if (!from || !to) return ranks.length ? [0, ranks.length - 1] : undefined
    const place = (id: string, after: boolean): number | undefined => {
      const live = at.get(id)
      if (live !== undefined) return live
      const rank = map.get(id)
      if (typeof rank !== 'string') return undefined
      let [low, high] = [0, ranks.length]
      while (low < high) {
        const mid = (low + high) >> 1
        if (ranks[mid] < rank) low = mid + 1
        else high = mid
      }
      return after ? low : low - 1
    }
    const whole = at.has(from) && at.has(to)
    const [a, b] = [place(from, true), place(to, false)]
    if (a === undefined || b === undefined) return undefined
    if (a <= b) return [a, b]
    return whole ? [b, a] : undefined
  }

  // Changing. Everything one gesture does is one thing to undo.

  change(f: () => void) {
    const before = this.undo.undoStack.length
    this.depth++
    try {
      this.doc.transact(f, this.own)
    } finally {
      this.depth--
      if (this.depth === 0) this.linked?.changed(before)
    }
  }

  setContent(at: CellId, content: Content | undefined) {
    if (this.lent?.(at.sheet, at.col, at.row) !== undefined) {
      this.change(() => this.linked!.give(at, content))
      return
    }
    this.change(() => {
      const s = this.open.get(at.sheet)
      const key = `${at.col}.${at.row}`
      if (!s) return
      if (content === undefined || content === '') {
        if (s.cells.has(key)) s.cells.delete(key)
      } else if (JSON.stringify(s.cells.get(key)) !== JSON.stringify(content)) s.cells.set(key, content)
    })
  }

  // Reads what was typed: a formula, a number, a date, or text. An ' before
  // it keeps it text as it is.
  read(at: CellId, text: string): Typed {
    const format = this.look(at).n
    text = text.slice(0, limits.text)
    if (text === '') return {}
    if (text.startsWith("'")) return { content: text.slice(1) }
    if (format === '@') return { content: text }
    if (text.startsWith('=') && text.length > 1) return { content: { f: keep(text.slice(1).trim(), at.sheet, this) } }
    if (/^(true|false)$/i.test(text.trim())) return { content: /^t/i.test(text.trim()) }
    const n = readNumber(text)
    if (!n) return { content: text }
    if (!n.format && format?.includes('%')) return { content: Number((n.value / 100).toPrecision(15)) }
    return { content: n.value, ...(n.format ? { format: n.format } : {}) }
  }

  type(at: CellId, text: string) {
    const t = this.read(at, text)
    if (this.lent?.(at.sheet, at.col, at.row) !== undefined) return this.setContent(at, t.content)
    this.change(() => {
      this.setContent(at, t.content)
      const n = this.formatFor(at, t)
      if (n) this.setLook([at], { n })
    })
  }

  // How what was typed is to be shown in a cell that does not say: a formula
  // over dates or money as they are
  formatFor(at: CellId, t: Typed): string | undefined {
    if (this.look(at).n) return undefined
    return t.format ?? (typeof t.content === 'object' ? this.borrowed(at.sheet, t.content.f) : undefined)
  }

  private borrowed(sheet: string, f: string): string | undefined {
    if (/^\s*(TODAY|DATE|EDATE|EOMONTH|WORKDAY)\(/.test(f)) return 'm/d/yyyy'
    if (/^\s*NOW\(/.test(f)) return 'm/d/yyyy h:mm AM/PM'
    if (/\b(COUNT\w*|MATCH|ROWS?|COLUMNS?|LEN|YEAR|MONTH|DAYS?|WEEKDAY|DATEDIF|NETWORKDAYS|RANK)\(/.test(f)) return undefined
    const seen = new Set<string | undefined>()
    for (const k of tokens(f)) {
      if (k.t !== 'kept') continue
      const r = readKept(k.text)
      const at = r && !('table' in r) ? this.extent(r, sheet) : undefined
      if (!at) continue
      const l = this.layout(at.sheet)!
      seen.add(this.look({ sheet: at.sheet, col: l.cols[at.col0], row: l.rows[at.row0] }).n)
    }
    const formats = [...seen].filter((n) => n !== undefined)
    if (formats.length !== 1) return undefined
    // a date less a date is a number of days, and money by money a share
    if (isDatePattern(formats[0]) && /[-/*]/.test(f)) return undefined
    if (/[/*]/.test(f) && seen.size === 1 && tokens(f).filter((k) => k.t === 'kept').length > 1) return undefined
    return formats[0]
  }

  // A cell's content as a person would type it again
  editText(at: CellId): string {
    const c = this.held(at)
    if (c === undefined) return ''
    if (typeof c === 'object') return `=${shown(c.f, at.sheet, this)}`
    if (typeof c === 'boolean') return c ? 'TRUE' : 'FALSE'
    const format = this.look(at).n
    if (typeof c === 'string') return format !== '@' && (/^['=]/.test(c) || /^(true|false)$/i.test(c.trim()) || readNumber(c)) ? `'${c}` : c
    if (isDatePattern(format) && c >= 0) {
      const d = dateOf(c)
      const time = c % 1 ? `${d.getUTCHours()}:${String(d.getUTCMinutes()).padStart(2, '0')}${d.getUTCSeconds() ? `:${String(d.getUTCSeconds()).padStart(2, '0')}` : ''}` : ''
      if (c < 1) return time || '0'
      return `${d.getUTCMonth() + 1}/${d.getUTCDate()}/${d.getUTCFullYear()}${time ? ` ${time}` : ''}`
    }
    if (format?.includes('%')) return `${numberText(Number((c * 100).toPrecision(15)))}%`
    return numberText(c)
  }

  // Changes parts of the cells' looks; undefined takes a part away
  setLook(cells: Iterable<CellId>, patch: Partial<Record<keyof Look, unknown>>) {
    this.change(() => {
      for (const at of cells) {
        const s = this.open.get(at.sheet)
        if (!s) continue
        const key = `${at.col}.${at.row}`
        const under = { ...this.linked?.look(at), ...(s.cols.get(`${at.col}/look`) as Look | undefined), ...(s.rows.get(`${at.row}/look`) as Look | undefined) } as Record<string, unknown>
        const now = { ...(s.looks.get(key) as Record<string, unknown> | undefined) }
        for (const [k, v] of Object.entries(patch)) {
          if (v === undefined || v === false) {
            // over a row's or column's own look, plain is said
            if (under[k] !== undefined) now[k] = null
            else delete now[k]
          } else now[k] = v
        }
        if (Object.keys(now).length) s.looks.set(key, now)
        else if (s.looks.has(key)) s.looks.delete(key)
      }
    })
  }

  setLane(sheet: string, kind: Lanes, ids: Iterable<string>, patch: { size?: number | null; hidden?: boolean; look?: Look | null }) {
    const map = this.open.get(sheet)?.[kind]
    if (!map) return
    this.change(() => {
      for (const id of ids) {
        for (const [k, v] of Object.entries(patch)) {
          if (v === null || v === false || v === undefined) map.delete(`${id}/${k}`)
          else map.set(`${id}/${k}`, v)
        }
      }
    })
  }

  // Puts n rows or columns in before place at; their ids
  insert(sheet: string, kind: Lanes, at: number, n: number): string[] {
    const s = this.open.get(sheet)
    const l = this.layout(sheet)
    if (!s || !l) return []
    n = Math.min(n, limits[kind] - l[kind].length)
    if (n <= 0) return []
    const ranks = kind === 'rows' ? l.rowRanks : l.colRanks
    at = Math.max(0, Math.min(at, ranks.length))
    const ids = Array.from({ length: n }, newId)
    const places = this.room(s[kind], ranks, at, n)
    this.change(() => {
      ids.forEach((id, i) => s[kind].set(id, places[i]))
      s.layout = undefined // read anew by what else is in this change
    })
    return ids
  }

  // Puts rows or columns of these ids before place at, wherever they stood
  // or if they were taken out
  put(sheet: string, kind: Lanes, at: number, ids: readonly string[]) {
    const s = this.open.get(sheet)
    const l = this.layout(sheet)
    if (!s || !l || l[kind].length + ids.length > limits[kind]) return
    const places = this.room(s[kind], kind === 'rows' ? l.rowRanks : l.colRanks, Math.max(0, Math.min(at, l[kind].length)), ids.length)
    this.change(() => {
      ids.forEach((id, i) => {
        s[kind].set(id, places[i])
        if (s[kind].has(`${id}/x`)) s[kind].delete(`${id}/x`)
      })
      s.layout = undefined
    })
  }

  laneGone(sheet: string, kind: Lanes, id: string): boolean {
    return !!this.open.get(sheet)?.[kind].get(`${id}/x`)
  }

  // n places between two neighbours that are there now
  private room(map: Y.Map<unknown>, ranks: string[], at: number, n: number): string[] {
    let before = ranks[at - 1] ?? ''
    // two that stand at the very same place leave no room between them
    while (at < ranks.length && ranks[at] <= before) at++
    const next = ranks[at]
    // after those taken out here, so that a sum that ended at one of them
    // does not take in what comes after
    for (const [id, rank] of map.entries()) if (typeof rank === 'string' && !id.includes('/') && rank > before && (next === undefined || rank < next)) before = rank
    return run(n, before, next)
  }

  remove(sheet: string, kind: Lanes, ids: readonly string[]) {
    const s = this.open.get(sheet)
    const l = this.layout(sheet)
    if (!s || !l) return
    const gone = ids.filter((id) => (kind === 'rows' ? l.rowAt : l.colAt).has(id))
    // a sheet keeps one row and one column
    if (gone.length >= l[kind].length) gone.shift()
    this.change(() => {
      for (const id of gone) s[kind].set(`${id}/x`, 1)
      s.layout = undefined
    })
  }

  // Moves rows or columns to before place at
  move(sheet: string, kind: Lanes, ids: readonly string[], at: number) {
    const s = this.open.get(sheet)
    const l = this.layout(sheet)
    if (!s || !l) return
    const ranks = kind === 'rows' ? l.rowRanks : l.colRanks
    const where = kind === 'rows' ? l.rowAt : l.colAt
    const order = ids.filter((id) => where.has(id)).sort((a, b) => where.get(a)! - where.get(b)!)
    if (!order.length) return
    const places = this.room(s[kind], ranks, Math.max(0, Math.min(at, ranks.length)), order.length)
    this.change(() => {
      order.forEach((id, i) => s[kind].set(id, places[i]))
      s.layout = undefined
    })
  }

  addSheet(name?: string, at?: number, size = defaults): string {
    const now = this.sheets()
    if (now.length >= limits.sheets) return now[0].id
    const id = newId()
    const ranks = now.map((s) => String(this.sheetMap.get(s.id)))
    const place = Math.max(0, Math.min(at ?? now.length, now.length))
    let label = name?.trim()
    for (let i = now.length + 1; !label; i++) if (!this.sheetId(`Sheet${i}`)) label = `Sheet${i}`
    this.change(() => {
      this.sheetMap.set(`${id}/name`, this.freeName(label))
      const maps = this.mapsOf(id)
      run(size.rows, '').forEach((rank, i) => maps.rows.set(String(i + 1), rank))
      run(size.cols, '').forEach((rank, i) => maps.cols.set(String(i + 1), rank))
      this.sheetMap.set(id, this.room(this.sheetMap, ranks, place, 1)[0])
    })
    return id
  }

  private freeName(name: string, but?: string): string {
    return sheetLabel(name, (n) => {
      const id = this.sheetId(n)
      return !!id && id !== but
    })
  }

  renameSheet(id: string, name: string) {
    if (!name.trim()) return
    this.change(() => this.sheetMap.set(`${id}/name`, this.freeName(name, id)))
  }

  moveSheet(id: string, at: number) {
    const ranks = this.sheets().map((s) => String(this.sheetMap.get(s.id)))
    this.change(() => this.sheetMap.set(id, this.room(this.sheetMap, ranks, Math.max(0, Math.min(at, ranks.length)), 1)[0]))
  }

  removeSheet(id: string) {
    if (this.sheets().length > 1) this.change(() => this.sheetMap.set(`${id}/x`, 1))
  }

  freeze(id: string, rows: number, cols: number) {
    this.change(() => {
      for (const [k, v] of [['freezeRows', rows], ['freezeCols', cols]] as const) {
        if (v > 0) this.sheetMap.set(`${id}/${k}`, Math.min(v, 50))
        else this.sheetMap.delete(`${id}/${k}`)
      }
    })
  }

  setExtra(sheet: string, id: string, value: Record<string, unknown> | undefined) {
    const map = this.open.get(sheet)?.extras
    this.change(() => {
      if (value) map?.set(id, value)
      else map?.delete(id)
    })
  }

  // Following the shared document

  private mapsOf(id: string) {
    const map = (kind: string) => this.doc.getMap<unknown>(`${kind}:${id}`)
    return { rows: map('rows'), cols: map('cols'), cells: map('cells'), looks: map('looks'), extras: map('extras') }
  }

  private opened(id: string): Sheet {
    let s = this.open.get(id)
    if (s) return s
    s = { id, ...this.mapsOf(id), columns: new Map() }
    for (const [key, c] of s.cells.entries()) this.mirror(s, key, c)
    this.open.set(id, s)
    return s
  }

  private mirror(s: Sheet, key: string, c: unknown): CellId | undefined {
    const dot = key.indexOf('.')
    if (dot < 0) return undefined
    const [col, row] = [key.slice(0, dot), key.slice(dot + 1)]
    let rows = s.columns.get(col)
    if (isContent(c)) {
      if (!rows) s.columns.set(col, (rows = new Map()))
      rows.set(row, c)
    } else rows?.delete(row)
    return { sheet: s.id, col, row }
  }

  private readonly onTransaction = (t: Y.Transaction) => {
    if (t.changed.size === 0) return
    const change: Change & { cells: CellId[]; structure: Set<string> } = { cells: [], structure: new Set() }
    const seen: Changed = { cells: [], layout: new Set(), sheets: false, extras: new Set() }
    const known = new Set(this.open.keys())
    if (t.changed.has(this.sheetMap as never)) {
      const before = this.order?.map((s) => s.id).join()
      this.order = undefined
      for (const id of this.sheetIds()) this.opened(id)
      seen.sheets = true
      if (before !== this.sheetIds().join()) change.all = true
    }
    for (const s of this.open.values()) {
      if (!known.has(s.id)) continue // read whole when it was opened
      const keys = (m: Y.Map<unknown>) => t.changed.get(m as never) as Set<string | null> | undefined
      for (const key of keys(s.cells) ?? []) {
        const at = key === null ? undefined : this.mirror(s, key, s.cells.get(key))
        if (at) change.cells.push(at)
      }
      for (const key of keys(s.looks) ?? []) {
        const dot = key?.indexOf('.') ?? -1
        if (key && dot > 0) seen.cells.push({ sheet: s.id, col: key.slice(0, dot), row: key.slice(dot + 1) })
      }
      for (const m of [s.rows, s.cols]) {
        const changed = keys(m)
        if (!changed) continue
        seen.layout.add(s.id)
        // a height, a width or a look moves nothing
        if ([...changed].some((k) => k !== null && (!k.includes('/') || k.endsWith('/x')))) {
          s.layout = undefined
          change.structure.add(s.id)
        }
      }
      if (keys(s.extras)) seen.extras.add(s.id)
    }
    if (change.all || change.cells.length || change.structure.size) {
      const worked = this.engine.apply(change)
      for (const c of change.cells) seen.cells.push(c)
      for (const c of worked) seen.cells.push(c)
    }
    if (seen.cells.length || seen.layout.size || seen.sheets || seen.extras.size) this.tell(seen)
  }

  tell(c: Changed) {
    for (const f of this.listeners) f(c)
  }

  // Time has passed: what is worked out from the clock
  tick() {
    const cells = this.engine.tick()
    if (cells.length) this.tell({ cells, layout: new Set(), sheets: false, extras: new Set() })
  }

  // The file

  // Fills an empty document from a file's text. False when the text is no
  // workbook this can show whole.
  load(text: string): boolean {
    let file: SheetFile
    try {
      file = checkFile(text.trim() === '' ? emptyFile() : JSON.parse(text))
    } catch {
      return false
    }
    this.doc.transact(() => {
      const ranks = run(file.sheets.length, '')
      file.sheets.forEach((f, i) => this.putSheet(f, file.looks, f.name, ranks[i]))
    }, 'load')
    return true
  }

  // Puts a file's sheets in after those here, as one thing to undo. A
  // workbook with nothing in it becomes the file. Why not, when it cannot.
  addFile(raw: SheetFile): string | undefined {
    let file: SheetFile
    try {
      file = checkFile(raw)
    } catch (e) {
      return (e as Error).message
    }
    const now = this.sheets()
    const only = now.length === 1 && this.untouched(now[0].id) ? now[0].id : undefined
    if (now.length + file.sheets.length > limits.sheets) return `a workbook has at most ${limits.sheets} sheets`
    let cells = 0
    for (const s of this.open.values()) for (const rows of s.columns.values()) cells += rows.size
    for (const s of file.sheets) for (const row of Object.values(s.cells)) cells += Object.keys(row).length
    if (cells > limits.cells) return `a workbook has at most ${limits.cells.toLocaleString('en-US')} filled cells`
    if (file.sheets.some((s) => this.sheetMap.has(s.id))) return 'this file is in the workbook already'
    const ranks = this.room(this.sheetMap, now.map((s) => String(this.sheetMap.get(s.id))), now.length, file.sheets.length)
    const taken = new Set(now.filter((s) => s.id !== only).map((s) => s.name.toLowerCase()))
    this.change(() => {
      if (only) this.sheetMap.set(`${only}/x`, 1)
      file.sheets.forEach((f, i) => {
        const name = sheetLabel(f.name, (n) => taken.has(n.toLowerCase()))
        taken.add(name.toLowerCase())
        this.putSheet(f, file.looks, name, ranks[i])
      })
    })
    return undefined
  }

  private untouched(id: string): boolean {
    const s = this.open.get(id)!
    return !s.cells.size && !s.looks.size && !s.extras.size
  }

  private putSheet(f: FileSheet, looks: Look[] | undefined, name: string, rank: string) {
    const maps = this.mapsOf(f.id)
    for (const kind of ['rows', 'cols'] as const) {
      run(f[kind].length, '').forEach((r, n) => maps[kind].set(f[kind][n], r))
      for (const id of f.gone?.[kind] ?? []) maps[kind].set(`${id}/x`, 1)
      for (const [id, lane] of Object.entries(f.lanes?.[kind] ?? {})) {
        if (lane.size) maps[kind].set(`${id}/size`, lane.size)
        if (lane.hidden) maps[kind].set(`${id}/hidden`, true)
        if (lane.look !== undefined && looks?.[lane.look]) maps[kind].set(`${id}/look`, looks[lane.look])
      }
    }
    for (const [row, cells] of Object.entries(f.cells ?? {})) {
      for (const [col, c] of Object.entries(cells)) maps.cells.set(`${col}.${row}`, c !== null && typeof c === 'object' ? { f: c.f } : c)
    }
    for (const [row, cells] of Object.entries(f.cellLooks ?? {})) {
      for (const [col, n] of Object.entries(cells)) if (looks?.[n]) maps.looks.set(`${col}.${row}`, looks[n])
    }
    for (const [id, x] of Object.entries(f.extras ?? {})) maps.extras.set(id, x)
    this.sheetMap.set(`${f.id}/name`, name)
    if (f.freeze?.rows) this.sheetMap.set(`${f.id}/freezeRows`, f.freeze.rows)
    if (f.freeze?.cols) this.sheetMap.set(`${f.id}/freezeCols`, f.freeze.cols)
    this.sheetMap.set(f.id, rank)
  }

  // The workbook as its file's text: every formula with the value it came
  // to, but for one that reads a linked table, whose figures belong to an
  // app and are not to be found here
  save(): string {
    const looks: Look[] = []
    const lookAt = new Map<string, number>()
    const lookOf = (l: Look): number => {
      const key = JSON.stringify(Object.entries(l).sort((a, b) => (a[0] < b[0] ? -1 : 1)))
      let n = lookAt.get(key)
      if (n === undefined) {
        lookAt.set(key, (n = looks.length))
        looks.push(l)
      }
      return n
    }
    const used = this.goneButUsed()
    const sheets = this.sheets().map((info): FileSheet => {
      const s = this.open.get(info.id)!
      const l = this.layout(info.id)!
      // in the sheet's own order, so that everybody's copy is the same text
      const found = new Map<string, Record<string, FileCell>>()
      const foundLooks = new Map<string, Record<string, Look>>()
      for (const col of l.cols) {
        for (const [row, c] of s.columns.get(col) ?? []) {
          if (l.rowAt.has(row)) entry(found, row)[col] = typeof c === 'object' ? { f: c.f, ...this.lastValue(info.id, col, row) } : c
        }
      }
      for (const [key, look] of s.looks.entries()) {
        const [col, row] = key.split('.')
        if (l.colAt.has(col) && l.rowAt.has(row)) entry(foundLooks, row)[col] = look as Look
      }
      const cells: FileSheet['cells'] = {}
      const cellLooks: Record<string, Record<string, number>> = {}
      for (const row of l.rows) {
        const [has, looksHere] = [found.get(row), foundLooks.get(row)]
        if (has) cells[row] = has
        if (looksHere) for (const col of l.cols) if (looksHere[col]) (cellLooks[row] ??= {})[col] = lookOf(looksHere[col])
      }
      const lanes = { rows: {} as Record<string, FileLane>, cols: {} as Record<string, FileLane> }
      for (const kind of ['rows', 'cols'] as const) {
        for (const id of l[kind]) {
          const lane = this.lane(info.id, kind, id)
          if (Object.keys(lane).length) lanes[kind][id] = { ...(lane.size ? { size: lane.size } : {}), ...(lane.hidden ? { hidden: true } : {}), ...(lane.look ? { look: lookOf(lane.look) } : {}) }
        }
      }
      const withGone = (kind: Lanes): [string[], string[]] => {
        const gone = [...(used.get(`${info.id}/${kind}`) ?? [])]
        if (!gone.length) return [[...l[kind]], []]
        const all = [...l[kind], ...gone].map((id) => ({ id, rank: String(s[kind].get(id)) })).sort(byRank)
        return [all.map((a) => a.id), gone.sort()]
      }
      const [[rows, goneRows], [cols, goneCols]] = [withGone('rows'), withGone('cols')]
      // a proposal for a cell that is gone goes with it
      const extras = Object.fromEntries(this.extras(info.id).filter(([x]) => {
        const [col, row] = x.startsWith('~') ? x.slice(1).split('.') : []
        return col === undefined || (l.colAt.has(col) && l.rowAt.has(row))
      }))
      return {
        id: info.id, name: info.name,
        ...(info.freezeRows || info.freezeCols ? { freeze: { rows: info.freezeRows, cols: info.freezeCols } } : {}),
        cols, rows,
        ...(goneRows.length || goneCols.length ? { gone: { ...(goneRows.length ? { rows: goneRows } : {}), ...(goneCols.length ? { cols: goneCols } : {}) } } : {}),
        ...(Object.keys(lanes.rows).length || Object.keys(lanes.cols).length ? { lanes } : {}),
        cells,
        ...(Object.keys(cellLooks).length ? { cellLooks } : {}),
        ...(Object.keys(extras).length ? { extras } : {}),
      }
    })
    return JSON.stringify({ format: 1, sheets, ...(looks.length ? { looks } : {}) } satisfies SheetFile)
  }

  private lastValue(sheet: string, col: string, row: string): { v?: number | string | boolean; e?: string; lent?: true } {
    if (this.engine.isPrivate(sheet, col, row)) return { lent: true }
    const v = this.engine.value(sheet, col, row)
    return isError(v) ? { e: v.code } : v === null ? {} : { v }
  }

  // Rows and columns taken out that a block in a formula, or a chart's
  // cells, still end at, and those a chart lay on
  private goneButUsed(): Map<string, Set<string>> {
    const out = new Map<string, Set<string>>()
    const used = (on: string, kind: Lanes, id: string | undefined) => {
      const maps = this.open.get(on)
      const l = this.layout(on)
      if (!id || !l || !maps || (kind === 'rows' ? l.rowAt : l.colAt).has(id) || typeof maps[kind].get(id) !== 'string') return
      const key = `${on}/${kind}`
      const set = out.get(key)
      if (set) set.add(id)
      else out.set(key, new Set([id]))
    }
    const block = (text: string, sheet: string) =>
      rewrite(text, (ref) => {
        const on = ref.sheet ?? sheet
        if (!ref.to) return ''
        for (const corner of [ref.from, ref.to]) {
          used(on, 'cols', corner.col)
          used(on, 'rows', corner.row)
        }
        return ''
      })
    for (const [sheet, s] of this.open) {
      const here = this.layout(sheet)!
      for (const [col, rows] of s.columns) {
        if (!here.colAt.has(col)) continue
        for (const [row, c] of rows) if (typeof c === 'object' && here.rowAt.has(row) && c.f.includes(':')) block(c.f, sheet)
      }
      for (const [id, x] of s.extras.entries()) {
        const { of, to, col, row } = (x ?? {}) as Record<string, unknown>
        if (typeof of === 'string') block(of, sheet)
        // a formula proposed (80b-3)
        if (to && typeof to === 'object') block(String((to as { f?: unknown }).f ?? ''), sheet)
        if (!id.endsWith('/at')) continue
        if (typeof col === 'string') used(sheet, 'cols', col)
        if (typeof row === 'string') used(sheet, 'rows', row)
      }
    }
    return out
  }
}

function entry<T>(map: Map<string, Record<string, T>>, key: string): Record<string, T> {
  let v = map.get(key)
  if (!v) map.set(key, (v = {}))
  return v
}

// A sheet's name as Excel would take it too, with a number when it is taken
export function sheetLabel(name: string, taken: (name: string) => boolean): string {
  name = name.replace(/[[\]*?/\\:]/g, ' ').trim().slice(0, 31) || 'Sheet'
  let free = name
  for (let i = 2; taken(free); i++) free = `${name.slice(0, 26)} (${i})`
  return free
}

const without = (l: Record<string, unknown>): Look => Object.fromEntries(Object.entries(l).filter(([, v]) => v !== null)) as Look

function isContent(c: unknown): c is Content {
  if (typeof c === 'number') return Number.isFinite(c)
  return typeof c === 'string' || typeof c === 'boolean' || (typeof c === 'object' && c !== null && typeof (c as { f?: unknown }).f === 'string')
}

// The file's shape; the server's reader (backend features/text/sheet) is its twin

export type FileCell = number | string | boolean | { f: string; v?: number | string | boolean; e?: string; lent?: true }
interface FileLane {
  size?: number
  hidden?: true
  look?: number // in the file's looks
}

export interface FileSheet {
  id: string
  name: string
  freeze?: { rows?: number; cols?: number }
  cols: string[] // ids in order
  rows: string[]
  gone?: { rows?: string[]; cols?: string[] } // of those, the ones taken out that a formula still names
  lanes?: { rows?: Record<string, FileLane>; cols?: Record<string, FileLane> }
  cells: Record<string, Record<string, FileCell>> // by row, then column
  cellLooks?: Record<string, Record<string, number>>
  extras?: Record<string, Record<string, unknown>>
}

export interface SheetFile {
  format: 1
  sheets: FileSheet[]
  looks?: Look[]
}

export function emptyFile(name = 'Sheet1'): SheetFile {
  const ids = (n: number) => Array.from({ length: n }, (_, i) => String(i + 1))
  return { format: 1, sheets: [{ id: newId(), name, cols: ids(defaults.cols), rows: ids(defaults.rows), cells: {} }] }
}

function checkFile(raw: unknown): SheetFile {
  const file = raw as SheetFile
  const fail = (why: string): never => {
    throw new Error(why)
  }
  if (!file || file.format !== 1 || !Array.isArray(file.sheets) || !file.sheets.length) fail('this is no workbook')
  if (file.sheets.length > limits.sheets) fail('too many sheets')
  let cells = 0
  const sheets = new Set<string>()
  for (const s of file.sheets) {
    if (!s || !idOk.test(s.id) || sheets.has(s.id) || typeof s.name !== 'string') fail('a sheet is not whole')
    sheets.add(s.id)
    for (const kind of ['rows', 'cols'] as const) {
      const ids = s[kind]
      if (!Array.isArray(ids) || !ids.length || ids.length > limits[kind]) fail(`too many ${kind}, or none`)
      if (new Set(ids).size !== ids.length || ids.some((id) => typeof id !== 'string' || !idOk.test(id))) fail(`the ${kind} are not whole`)
      if ((s.gone?.[kind]?.length ?? 0) >= ids.length) fail(`there are no ${kind}`)
    }
    for (const row of Object.values(s.cells ?? {})) {
      for (const c of Object.values(row)) if (++cells > limits.cells || !isContent(c)) fail('a cell is not whole')
    }
  }
  return file
}
