// Tables of an app's records that stand in a sheet (forge 80b-1). The
// workbook keeps where one stands, its columns' widths and how it looks;
// what is in it comes from the app's live query, read as the person who
// looks, and what is typed in it goes to the app as one command. No value of
// one is ever in the document, its file or the room's messages.
//
// Every line of a table has a row of the sheet of its own, whose id is made
// from the line's. So a formula or a note beside a line stays with it when
// the app moves it, and two browsers that put in a new line's row at once
// put in the same one.

import type { CellId, Content, TableValues } from './engine.ts'
import { isDatePattern } from './format.ts'
import { CellError, dateOf, dateSerial, isError, numberText, type Value } from './values.ts'
import type { Look, Workbook } from './workbook.ts'

// What an app's query answers (backend features/sheets is its twin). Ids
// are of letters, digits, - and _.
export interface TableColumn {
  id: string
  name: string
  type?: 'text' | 'number' | 'date' | 'bool'
  format?: string
  editable?: boolean
  width?: number
}

export type Raw = string | number | boolean | null // money and other exact numbers as text, a date as 2027-01-31

export interface TableCell {
  v: Raw
  k?: 'typed' | 'worked' | 'changed' | 'fixed'
  base?: Raw // what a changed cell goes back to when it is emptied
  note?: string
}

export interface TableRow {
  id: string
  name?: string
  kind?: 'line' | 'total' | 'new' // new: what is typed in it is a new line
  needs?: string[] // of a new row: the columns it must have before it is one
  cells: Record<string, TableCell>
}

export interface TableData {
  title?: string
  columns: TableColumn[]
  rows: TableRow[]
  removes?: boolean // lines may be taken out here
  restores?: boolean // and one taken out be brought back by its id
}

export interface TableChange {
  row: string
  column: string
  value: Raw // null: empty, or back to what is worked out
  seen: Raw // what stood there when it was typed
}

export interface TableWrite {
  changes?: TableChange[]
  add?: { key: string; row: string; cells: Record<string, Raw> }[] // key: the new line's id; row: the new row it was typed in
  remove?: string[]
  restore?: string[]
}

// A table an app gives
export interface TableKind {
  id: string
  title: string
  description?: string
  query: string
  command?: string // none: it is only read
  choices?: string // a query that lists which there are, {tables: [{name, params}]}
}

// Which it is of the app's, and where it stands: the sheet's own entry
export interface Placed {
  table: string // the kind
  name: string // as formulas call it
  params?: Record<string, unknown>
  before?: string // the row it goes in before, until its own are there
  col?: string // its first column, until all have theirs
  // The sheet's column of each of the table's. Where the browsers put them
  // is an entry beside this one, <id>/cols, so that putting the table in can
  // be taken back.
  cols?: Record<string, string>
}

export interface TableProblem {
  path?: string // changes.0, add.1, remove.0
  message: string
}

export class TableRefused extends Error {
  readonly problems: TableProblem[]
  constructor(message: string, problems: TableProblem[] = []) {
    super(message)
    this.problems = problems
  }
}

// How tables reach their apps: the live connection, or a test
export interface TableHost {
  // The kinds there are, now and as they change
  kinds(on: (kinds: TableKind[]) => void): () => void
  follow(kind: TableKind, params: Record<string, unknown>, on: (data: TableData) => void, failed: (why: string, denied: boolean) => void): () => void
  // Resolves once the app has taken it; TableRefused when it does not
  send(kind: TableKind, params: Record<string, unknown>, write: TableWrite): Promise<void>
  newKey(): string
}

export interface LentState {
  table: string
  name: string
  head?: boolean
  first?: boolean // of the table's columns
  row?: TableRow['kind']
  kind?: TableCell['k']
  base?: string // as shown
  note?: string
  editable: boolean
  waiting?: boolean
  needs?: string[] // names of what a new line still lacks
  refused?: { why: string; again?: () => void }
  message?: string // in the table's first cell when it cannot be read
}

interface Pending {
  value: Raw
  waiting: boolean // sent, and not yet in what the app says
  held?: boolean // typed in a new row that is not a line yet; only here
  refused?: string
  tried?: TableWrite // what was refused
  drop?: ReturnType<typeof setTimeout>
}

interface Step {
  table: string
  write: TableWrite // what to send next, the other way
  at?: { row: string; column: string }
}

interface Entry {
  depth: number // of the document's own stack, once this was done
  both: boolean // the same gesture changed the sheet too
  steps: Step[]
}

interface Table {
  x: string
  sheet: string
  placed: Placed
  key: string // what is followed
  stop?: () => void
  state: 'loading' | 'ready' | 'denied' | 'failed'
  why: string
  data?: TableData
  columns: Map<string, TableColumn> // by the sheet's column
  first?: string // the sheet's column of the first that is shown
  rows: Map<string, TableRow> // by the sheet's row
  values: Map<string, Map<string, Value>> // by the table's row, then column
  pending: Map<string, Pending> // by row and column
  gone: Set<string> // rows seen to go
  timer?: ReturnType<typeof setTimeout>
}

const head = '_head'
const idOk = /^[A-Za-z0-9_-]{1,80}$/

// The sheet's row (or column) of a table's
export function laneId(x: string, id: string): string {
  const plain = `${x}-${id}`
  if (plain.length <= 40) return plain
  // two streams of FNV: 64 bits for the few hundred lines of a table
  let [a, b] = [0x811c9dc5, 0xc9dc5118]
  for (let i = 0; i < id.length; i++) {
    a = Math.imul(a ^ id.charCodeAt(i), 0x01000193)
    b = Math.imul(b ^ id.charCodeAt(id.length - 1 - i), 0x01000193)
  }
  return `${x}-_${(a >>> 0).toString(36)}_${(b >>> 0).toString(36)}`
}

const cellId = (row: string, column: string) => `${row}|${column}`

export class LinkedTables {
  // Something a person typed was not taken: whoever draws the sheet says so
  onRefused?: (at: CellId | undefined, why: string) => void
  // How long after another's change this browser puts in what still lacks
  settle = 1500

  private readonly w: Workbook
  private readonly host: TableHost
  private readonly tables = new Map<string, Table>()
  private known?: TableKind[]
  private batch: { at: CellId; content: Content | undefined }[] = []
  private readonly undos: Entry[] = []
  private redos: Entry[] = []
  private stepping = false
  private readonly stops: (() => void)[] = []

  constructor(w: Workbook, host: TableHost) {
    this.w = w
    this.host = host
    w.linked = this
    this.stops.push(
      w.onChange((c) => {
        if (c.extras.size || c.sheets) this.refresh()
        for (const sheet of c.layout) for (const t of this.tables.values()) if (t.sheet === sheet) this.later(t)
      }),
      host.kinds((kinds) => {
        this.known = kinds
        for (const t of this.tables.values()) this.follow(t)
      }),
    )
    this.refresh()
    w.engine.rebuild()
  }

  destroy() {
    for (const f of this.stops) f()
    for (const t of this.tables.values()) this.close(t)
    this.tables.clear()
    if (this.w.linked === this) {
      this.w.linked = undefined
      this.w.lent = undefined
    }
  }

  get kinds(): readonly TableKind[] {
    return this.known ?? []
  }

  // Reading

  // The table a row is one of, if it is one's
  private at(sheet: string, row: string): Table | undefined {
    const dash = row.indexOf('-')
    const t = dash > 0 ? this.tables.get(row.slice(0, dash)) : undefined
    return t?.sheet === sheet ? t : undefined
  }

  lent(sheet: string, col: string, row: string): Value | undefined {
    const t = this.tables.size ? this.at(sheet, row) : undefined
    if (!t) return undefined
    const c = t.columns.get(col)
    if (!c) return undefined
    if (t.state !== 'ready') return this.unread(t)
    if (row === laneId(t.x, head)) return c.name
    const r = t.rows.get(row)
    if (!r) return null
    const p = t.pending.get(cellId(r.id, c.id))
    return p?.waiting || p?.held ? this.read(c, p.value) : (t.values.get(r.id)?.get(c.id) ?? null)
  }

  private unread(t: Table): CellError {
    return new CellError('#N/A', t.state === 'loading' ? 'this table is still being read' : t.why)
  }

  private read(c: TableColumn, raw: Raw | undefined): Value {
    if (raw === undefined || raw === null || raw === '') return null
    const type = this.typeOf(c)
    if (typeof raw !== 'string') return raw
    if (type === 'number') {
      const n = Number(raw)
      return Number.isFinite(n) ? n : raw
    }
    const d = type === 'date' ? /^(\d{4})-(\d\d)-(\d\d)/.exec(raw) : null
    return d ? dateSerial(Number(d[1]), Number(d[2]), Number(d[3])) : raw
  }

  private typeOf(c: TableColumn): TableColumn['type'] {
    return c.type ?? (!c.format ? undefined : c.format === '@' ? 'text' : isDatePattern(c.format) ? 'date' : 'number')
  }

  // What was typed, as the app takes it; a string that says why it cannot
  private write(c: TableColumn, content: Content | undefined, at: CellId): { raw: Raw } | { why: string } {
    let v: Value = content === undefined ? null : typeof content === 'object' ? this.w.engine.once(at.sheet, content.f) : content
    if (isError(v)) return { why: `This comes to ${v.code}${v.why ? `: ${v.why}` : ''}` }
    if (v === null || v === '') return { raw: null }
    const type = this.typeOf(c)
    if (type === 'number') return typeof v === 'number' ? { raw: plain(v) } : { why: `${c.name} takes a number` }
    if (type === 'bool') return typeof v === 'boolean' ? { raw: v } : { why: `${c.name} takes TRUE or FALSE` }
    if (type === 'date') {
      if (typeof v !== 'number' || v < 1) return { why: `${c.name} takes a date` }
      return { raw: dateOf(Math.floor(v)).toISOString().slice(0, 10) }
    }
    if (type === 'text' && typeof v !== 'string') v = typeof v === 'number' ? numberText(v) : v ? 'TRUE' : 'FALSE'
    return { raw: v }
  }

  look(at: CellId): Look | undefined {
    const t = this.tables.size ? this.at(at.sheet, at.row) : undefined
    const c = t?.columns.get(at.col)
    if (!t || !c || t.state !== 'ready') return undefined
    if (at.row === laneId(t.x, head)) return { b: true, ...(['number', 'date'].includes(this.typeOf(c) ?? '') ? { al: 'right' as const } : {}) }
    return { ...(c.format ? { n: c.format } : c.type === 'date' ? { n: 'yyyy-mm-dd' } : {}), ...(t.rows.get(at.row)?.kind === 'total' ? { b: true as const } : {}) }
  }

  state(at: CellId): LentState | undefined {
    const t = this.tables.size ? this.at(at.sheet, at.row) : undefined
    const c = t?.columns.get(at.col)
    if (!t || !c) return undefined
    const [table, name] = [t.x, t.placed.name]
    if (t.state !== 'ready') return { table, name, editable: false, ...(at.row === laneId(t.x, head) && at.col === t.first ? { message: t.state === 'loading' ? 'Reading…' : t.why } : {}) }
    if (at.row === laneId(t.x, head)) return { table, name, head: true, editable: false }
    const r = t.rows.get(at.row)
    if (!r) return { table, name, editable: false }
    const cell = r.cells[c.id]
    const p = t.pending.get(cellId(r.id, c.id))
    const base = this.read(c, cell?.base)
    return {
      table, name, row: r.kind ?? 'line', editable: this.takes(t, r, c), ...(at.col === t.first ? { first: true } : {}),
      ...(cell?.k ? { kind: cell.k } : {}), ...(cell?.note ? { note: cell.note } : {}),
      ...(cell?.k === 'changed' && base !== null && !isError(base) ? { base: this.w.display(base, c.format) } : {}),
      ...(p?.waiting ? { waiting: true } : {}), ...(p?.held ? { needs: this.lacks(t, r) } : {}), ...(p?.refused ? { refused: { why: p.refused, again: this.again(t, r.id, c.id, p.tried) } } : {}),
    }
  }

  // The names of the columns a new row still needs something in
  private lacks(t: Table, r: TableRow, cells: Record<string, Raw> = this.held(t, r)): string[] {
    return (r.needs ?? []).filter((id) => cells[id] === undefined).map((id) => t.data?.columns.find((c) => c.id === id)?.name ?? id)
  }

  private held(t: Table, r: TableRow): Record<string, Raw> {
    const out: Record<string, Raw> = {}
    for (const c of t.data?.columns ?? []) {
      const p = t.pending.get(cellId(r.id, c.id))
      if (p?.held) out[c.id] = p.value
    }
    return out
  }

  private takes(t: Table, r: TableRow, c: TableColumn): boolean {
    if (!this.kind(t)?.command || r.kind === 'total' || r.cells[c.id]?.k === 'fixed') return false
    return c.editable !== false
  }

  // The cells of a sheet that hold something of a table's
  *cells(sheet: string): Iterable<CellId> {
    for (const t of this.tables.values()) {
      if (t.sheet !== sheet) continue
      for (const col of t.columns.keys()) for (const row of [laneId(t.x, head), ...t.rows.keys()]) if (this.lent(sheet, col, row) !== null) yield { sheet, col, row }
    }
  }

  has(sheet: string): boolean {
    for (const t of this.tables.values()) if (t.sheet === sheet) return true
    return false
  }

  // By name, for formulas

  values(id: string): TableValues | undefined {
    const t = this.tables.get(id)
    if (!t) return undefined
    if (t.state !== 'ready') return { cell: () => this.unread(t), column: () => [this.unread(t)] }
    const known = (col: string) => t.data!.columns.some((c) => c.id === col)
    const value = (r: TableRow, col: string): Value => {
      const p = t.pending.get(cellId(r.id, col))
      return p?.waiting ? this.read(t.data!.columns.find((c) => c.id === col)!, p.value) : (t.values.get(r.id)?.get(col) ?? null)
    }
    return {
      cell: (col, row) => {
        const r = known(col) ? t.data!.rows.find((x) => x.id === row) : undefined
        return r && value(r, col)
      },
      // its lines, not its totals: a sum of them would count each twice
      column: (col) => (known(col) ? t.data!.rows.filter((r) => (r.kind ?? 'line') === 'line').map((r) => value(r, col)) : undefined),
    }
  }

  private nameOf(t: Table, r: TableRow): string {
    if (r.name) return r.name
    const c = t.data?.columns[0]
    const v = c && r.cells[c.id]?.v
    return typeof v === 'string' ? v : ''
  }

  ref(name: string, inside: string): string | undefined {
    const t = [...this.tables.values()].find((x) => x.placed.name.toLowerCase() === name.trim().toLowerCase())
    if (!t?.data) return undefined
    const same = (a: string, b: string) => a.trim().toLowerCase() === b.trim().toLowerCase()
    const column = (text: string) => (t.data!.columns.find((c) => same(c.name, text)) ?? t.data!.columns.find((c) => c.id === text.trim()))?.id
    const row = (text: string) => (t.data!.rows.find((r) => same(this.nameOf(t, r), text)) ?? t.data!.rows.find((r) => r.id === text.trim()))?.id
    const whole = column(inside)
    if (whole) return `{#${t.x}|${whole}}`
    for (let i = inside.indexOf(','); i >= 0; i = inside.indexOf(',', i + 1)) {
      const [r, c] = [row(inside.slice(0, i)), column(inside.slice(i + 1))]
      if (r && c) return `{#${t.x}|${c}|${r}}`
    }
    return undefined
  }

  // As a person reads it. What this person is not shown is named by its id,
  // so that a formula they change still reads what it read.
  name(id: string, col?: string, row?: string): string | undefined {
    const t = this.tables.get(id)
    if (!t) return undefined
    const own = (text: string, all: string[], fallback: string) => (text && !/[\]{}"]/.test(text) && all.filter((x) => x.toLowerCase() === text.toLowerCase()).length === 1 ? text : fallback)
    const columns = t.data?.columns ?? []
    const c = columns.find((x) => x.id === col)
    const r = t.data?.rows.find((x) => x.id === row)
    const inside = [
      ...(row ? [r ? own(this.nameOf(t, r), t.data!.rows.map((x) => this.nameOf(t, x)), row) : row] : []),
      ...(col ? [c ? own(c.name, columns.map((x) => x.name), col) : col] : []),
    ].join(', ')
    const table = t.placed.name
    return `${/^[\p{L}_][\p{L}\p{N}_]*$/u.test(table) ? table : `'${table.replaceAll("'", "''")}'`}[${inside}]`
  }

  // Following

  private kind(t: Table): TableKind | undefined {
    return this.known?.find((k) => k.id === t.placed.table)
  }

  private refresh() {
    const there = new Map<string, [string, Placed]>()
    for (const { id: sheet } of this.w.sheets()) {
      for (const [x, e] of this.w.extras(sheet)) if (typeof e.table === 'string' && typeof e.name === 'string' && /^[A-Za-z0-9]+$/.test(x)) there.set(x, [sheet, { ...(e as unknown as Placed), cols: { ...(e as unknown as Placed).cols, ...(this.w.extra(sheet, `${x}/cols`) as Record<string, string> | undefined) } }])
    }
    for (const [x, t] of this.tables) {
      if (there.has(x)) continue
      this.close(t)
      this.tables.delete(x)
      this.told(t, this.every(t))
      this.sweep(t)
    }
    this.w.lent = there.size ? (sheet, col, row) => this.lent(sheet, col, row) : undefined
    for (const [x, [sheet, placed]] of there) {
      let t = this.tables.get(x)
      const key = JSON.stringify([placed.table, placed.params ?? {}])
      if (t && t.key !== key) {
        this.close(t)
        t = undefined
      }
      if (!t) {
        t = { x, sheet, placed, key, state: 'loading', why: '', columns: new Map(), rows: new Map(), values: new Map(), pending: new Map(), gone: new Set() }
        this.tables.set(x, t)
        this.mapped(t)
        this.told(t, this.every(t))
        this.follow(t)
      } else if (JSON.stringify(t.placed) !== JSON.stringify(placed)) {
        const before = this.every(t)
        t.placed = placed
        t.sheet = sheet
        this.mapped(t)
        this.told(t, [...before, ...this.every(t)])
        this.later(t)
      }
    }
  }

  // The rows of a table whose putting in was taken back
  private sweep(t: Table) {
    setTimeout(() => {
      const { w } = this
      if (this.tables.has(t.x) || w.linked !== this) return
      const rows = w.layout(t.sheet)?.rows.filter((id) => id.startsWith(`${t.x}-`) && ![...w.columns(t.sheet)].some(([, cells]) => cells.has(id))) ?? []
      if (rows.length) w.doc.transact(() => w.remove(t.sheet, 'rows', rows), 'linked')
    }, this.settle)
  }

  private close(t: Table) {
    t.stop?.()
    t.stop = undefined
    clearTimeout(t.timer)
    t.timer = undefined
    for (const p of t.pending.values()) clearTimeout(p.drop)
  }

  private follow(t: Table) {
    if (!this.known) return
    const kind = this.kind(t)
    if (!kind) {
      t.stop?.()
      t.stop = undefined
      return this.failed(t, 'This table’s app is not here', false)
    }
    t.stop ??= this.host.follow(kind, t.placed.params ?? {}, (data) => this.came(t, data), (why, denied) => this.failed(t, denied ? 'Not shared with you' : why, denied))
  }

  private failed(t: Table, why: string, denied: boolean) {
    if (this.tables.get(t.x) !== t) return
    const before = this.every(t)
    t.state = denied ? 'denied' : 'failed'
    t.why = why
    t.data = undefined
    t.values = new Map()
    t.pending.clear()
    this.mapped(t)
    this.told(t, [...before, ...this.every(t)])
  }

  private came(t: Table, data: TableData) {
    if (this.tables.get(t.x) !== t) return
    if (!Array.isArray(data?.columns) || !Array.isArray(data.rows)) return this.failed(t, 'This table could not be read', false)
    data = { ...data, columns: data.columns.filter((c) => idOk.test(c.id)), rows: data.rows.filter((r) => idOk.test(r.id)) }
    const was = { state: t.state, rows: t.rows, columns: t.columns, values: t.values, data: t.data }
    const first = t.state !== 'ready'
    for (const r of was.data?.rows ?? []) if (!data.rows.some((x) => x.id === r.id)) t.gone.add(laneId(t.x, r.id))
    for (const r of data.rows) t.gone.delete(laneId(t.x, r.id))
    t.state = 'ready'
    t.why = ''
    t.data = data
    t.values = new Map(data.rows.map((r) => [r.id, new Map(data.columns.map((c) => [c.id, this.read(c, r.cells?.[c.id]?.v)]))]))
    const waiting = [...t.pending]
    for (const [key, p] of waiting) {
      // what the app has taken is in what it now says
      if (p.waiting && p.drop) {
        clearTimeout(p.drop)
        t.pending.delete(key)
      }
    }
    this.mapped(t)
    let cells: CellId[]
    if (first || JSON.stringify(was.data?.columns) !== JSON.stringify(data.columns)) cells = this.every(t)
    else {
      // only what is another now, so that a line that changes costs a line
      cells = []
      for (const [row, r] of t.rows) {
        const old = was.rows.get(row)
        if (old && JSON.stringify(old) === JSON.stringify(r)) continue
        for (const col of t.columns.keys()) cells.push({ sheet: t.sheet, col, row })
      }
      for (const row of was.rows.keys()) if (!t.rows.has(row)) for (const col of t.columns.keys()) cells.push({ sheet: t.sheet, col, row })
      for (const [key] of waiting) if (!t.pending.has(key)) cells.push(...this.cellAt(t, key))
    }
    this.told(t, cells)
    this.sync(t, false)
    this.later(t)
  }

  private mapped(t: Table) {
    const cols = t.placed.cols ?? {}
    const here = this.w.layout(t.sheet)?.colAt
    t.columns = new Map()
    // before it has come, its place is known by the columns the sheet has for it
    const columns = t.data?.columns ?? Object.keys(cols).map((id) => ({ id, name: '' }))
    for (const c of columns) if (cols[c.id]) t.columns.set(cols[c.id], c)
    t.first = [...t.columns.keys()].filter((c) => here?.has(c)).sort((a, b) => here!.get(a)! - here!.get(b)!)[0]
    t.rows = new Map((t.data?.rows ?? []).map((r) => [laneId(t.x, r.id), r]))
  }

  private every(t: Table): CellId[] {
    const rows = this.w.layout(t.sheet)?.rows.filter((r) => r.startsWith(`${t.x}-`)) ?? []
    return rows.flatMap((row) => [...t.columns.keys()].map((col) => ({ sheet: t.sheet, col, row })))
  }

  private cellAt(t: Table, key: string): CellId[] {
    const [row, column] = key.split('|')
    const col = [...t.columns].find(([, c]) => c.id === column)?.[0]
    return col ? [{ sheet: t.sheet, col, row: laneId(t.x, row) }] : []
  }

  private told(t: Table, cells: CellId[]) {
    const worked = this.w.engine.apply({ cells, tables: [t.x] })
    this.w.tell({ cells: [...cells, ...worked], layout: new Set(), sheets: false, extras: new Set() })
  }

  // The sheet's rows and columns for the table's

  private later(t: Table) {
    if (t.state !== 'ready' || t.timer !== undefined) return
    // long enough that what another browser has already put in, or what this
    // one has not yet been told, has come
    t.timer = setTimeout(() => {
      t.timer = undefined
      if (this.tables.get(t.x) === t) this.sync(t, true)
    }, this.settle)
  }

  private sync(t: Table, settled: boolean) {
    const { w } = this
    const data = t.data
    if (t.state !== 'ready' || !data || !w.layout(t.sheet)) return
    if (w.laneGone(t.sheet, 'rows', laneId(t.x, head))) return // taken out of the sheet
    // not one of a person's own changes: their undo does not reach it
    w.doc.transact(() => {
      this.syncColumns(t, data)
      this.syncRows(t, data, settled)
    }, 'linked')
  }

  private syncColumns(t: Table, data: TableData) {
    const { w } = this
    const cols = { ...t.placed.cols }
    const made = Object.keys(cols).length === 0
    const free = (col: string) => made || !(w.column(t.sheet, col)?.size || [...this.tables.values()].some((o) => o.sheet === t.sheet && [...o.columns.keys()].includes(col)))
    data.columns.forEach((c, i) => {
      if (cols[c.id]) return
      const l = w.layout(t.sheet)!
      const before = i ? l.colAt.get(cols[data.columns[i - 1].id]) : undefined
      const place = before === undefined ? (i || !made ? l.cols.length : (l.colAt.get(t.placed.col ?? '') ?? 0)) : before + 1
      const last = data.columns.slice(i + 1).every((o) => !cols[o.id])
      let col: string | undefined = last ? l.cols[place] : undefined
      if (!col || !free(col)) w.put(t.sheet, 'cols', place, [(col = laneId(t.x, c.id))])
      cols[c.id] = col
      if (c.width && w.lane(t.sheet, 'cols', col).size === undefined) w.setLane(t.sheet, 'cols', [col], { size: Math.max(24, Math.min(1200, c.width)) })
    })
    // a column the app no longer has is the sheet's again
    for (const id of Object.keys(cols)) if (!data.columns.some((c) => c.id === id)) delete cols[id]
    if (JSON.stringify(cols) !== JSON.stringify(t.placed.cols ?? {})) {
      w.setExtra(t.sheet, `${t.x}/cols`, cols)
      t.placed = { ...t.placed, cols }
      this.mapped(t)
    }
  }

  private syncRows(t: Table, data: TableData, settled: boolean) {
    const { w } = this
    const top = laneId(t.x, head)
    if (!w.layout(t.sheet)!.rowAt.has(top)) w.put(t.sheet, 'rows', w.layout(t.sheet)!.rowAt.get(t.placed.before ?? '') ?? 0, [top])
    const want = data.rows.map((r) => laneId(t.x, r.id))
    // new lines go in after the ones they follow, a run of them at once
    for (let i = 0; i < want.length; ) {
      const { rowAt } = w.layout(t.sheet)!
      if (rowAt.has(want[i])) {
        i++
        continue
      }
      let n = 1
      while (i + n < want.length && !rowAt.has(want[i + n])) n++
      w.put(t.sheet, 'rows', rowAt.get(want[i - 1] ?? top)! + 1, want.slice(i, i + n))
      i += n
    }
    const at = () => w.layout(t.sheet)!.rowAt
    const inOrder = () => [top, ...want].every((id, i, all) => i === 0 || at().get(all[i - 1])! < at().get(id)!)
    if (settled && !inOrder()) w.put(t.sheet, 'rows', at().get(top)! + 1, want)
    const wanted = new Set([top, ...want])
    const old = w.layout(t.sheet)!.rows.filter((id) => id.startsWith(`${t.x}-`) && !wanted.has(id) && (settled || t.gone.has(id)))
    for (const id of old) {
      const own = [...w.columns(t.sheet)].some(([col, cells]) => !t.columns.has(col) && cells.has(id))
      const end = at().get(want.at(-1) ?? top)!
      // a note somebody wrote beside a line outlives it, under the table
      if (!own) w.remove(t.sheet, 'rows', [id])
      else if (at().get(id)! < end) w.put(t.sheet, 'rows', end + 1, [id])
    }
  }

  // Putting one in, and taking it out

  insert(sheet: string, kind: TableKind, name: string, params: Record<string, unknown>, at: { col: string; row: string }, x: string) {
    const names = new Set([...this.tables.values()].map((t) => t.placed.name.toLowerCase()))
    let free = name.trim().slice(0, 60) || kind.title
    for (let i = 2; names.has(free.toLowerCase()); i++) free = `${name.trim().slice(0, 55)} ${i}`
    const l = this.w.layout(sheet)!
    // inside another table it would cut that one in two: it goes under it
    let row = l.rowAt.get(at.row) ?? 0
    const inside = this.at(sheet, at.row)
    if (inside) while (row < l.rows.length && this.at(sheet, l.rows[row]) === inside) row++
    this.w.change(() => {
      if (inside) row = l.rowAt.get(this.w.insert(sheet, 'rows', row, 1)[0]) ?? row + 1
      const now = this.w.layout(sheet)!
      if (row >= now.rows.length) this.w.insert(sheet, 'rows', now.rows.length, 1)
      this.w.put(sheet, 'rows', row, [laneId(x, head)])
      this.w.setExtra(sheet, x, { table: kind.id, name: free, params, col: at.col })
    })
  }

  // What taking these rows out means: whole tables leave the sheet, and
  // lines are the app's to take out. The rows left are the sheet's own.
  removeRows(sheet: string, rows: string[]): string[] {
    const heads = new Set(rows.flatMap((r) => {
      const t = this.at(sheet, r)
      return t && r === laneId(t.x, head) ? [t.x] : []
    }))
    const lines = new Map<Table, string[]>()
    const left: string[] = []
    for (const row of rows) {
      const t = this.at(sheet, row)
      if (!t || heads.has(t.x)) {
        if (!t) left.push(row)
        continue
      }
      const r = t.rows.get(row)
      if (r) entry(lines, t).push(r.id)
      else if (t.state === 'ready') left.push(row)
    }
    const l = this.w.layout(sheet)!
    this.w.change(() => {
      for (const x of heads) {
        this.w.remove(sheet, 'rows', l.rows.filter((r) => r.startsWith(`${x}-`)))
        this.w.setExtra(sheet, x, undefined)
        this.w.setExtra(sheet, `${x}/cols`, undefined)
      }
    })
    for (const [t, ids] of lines) {
      const may = ids.filter((id) => (t.data!.rows.find((r) => r.id === id)!.kind ?? 'line') === 'line')
      const row = laneId(t.x, ids[0])
      const at = t.first ? { sheet, col: t.first, row } : undefined
      if (!t.data?.removes || !this.kind(t)?.command) this.onRefused?.(at, 'Lines of this table are taken out in its app')
      else if (!may.length) this.onRefused?.(at, 'A total cannot be taken out')
      else this.send(t, { remove: may }, t.data.restores ? { depth: this.w.undo.undoStack.length, both: false, steps: [{ table: t.x, write: { restore: may } }] } : undefined)
    }
    return left
  }

  // Whether these rows may be moved: a table's order is its app's, but the
  // whole of one may stand elsewhere
  movable(sheet: string, rows: string[]): boolean {
    const set = new Set(rows)
    return rows.every((row) => {
      const t = this.at(sheet, row)
      return !t || this.w.layout(sheet)!.rows.every((r) => !r.startsWith(`${t.x}-`) || set.has(r))
    })
  }

  // Typing

  give(at: CellId, content: Content | undefined) {
    this.batch.push({ at, content })
  }

  // Lines pasted from a new row on are each a new line, however many
  newLines(at: CellId): ((lines: (Content | undefined)[][]) => void) | undefined {
    const t = this.at(at.sheet, at.row)
    const r = t?.rows.get(at.row)
    if (!t || r?.kind !== 'new' || !t.columns.has(at.col)) return undefined
    const { cols, colAt } = this.w.layout(at.sheet)!
    const from = colAt.get(at.col)!
    return (lines) => {
      const add: NonNullable<TableWrite['add']> = []
      for (const line of lines) {
        const cells: Record<string, Raw> = {}
        for (let i = 0; i < line.length; i++) {
          const c = t.columns.get(cols[from + i])
          if (!c || line[i] === undefined || line[i] === '') continue
          if (!this.takes(t, r, c)) continue
          const v = this.write(c, line[i], at)
          if ('why' in v) return this.onRefused?.(at, v.why)
          cells[c.id] = v.raw
        }
        if (Object.keys(cells).length) add.push({ key: this.host.newKey(), row: r.id, cells })
      }
      if (add.length) this.send(t, { add }, { depth: this.w.undo.undoStack.length, both: false, steps: [{ table: t.x, write: { remove: add.map((a) => a.key) } }] })
    }
  }

  // The end of one gesture: what it typed in each table is one command, and
  // all of it one thing to take back
  changed(before: number) {
    const now = this.w.undo.undoStack.length
    const batch = this.batch
    this.batch = []
    if (this.stepping) return
    if (now > before) this.redos = []
    if (!batch.length) return
    const byTable = new Map<Table, Map<string, { at: CellId; r: TableRow; c: TableColumn; content: Content | undefined }>>()
    for (const { at, content } of batch) {
      const t = this.at(at.sheet, at.row)
      const [r, c] = [t?.rows.get(at.row), t?.columns.get(at.col)]
      if (t && r && c) entryMap(byTable, t).set(cellId(r.id, c.id), { at, r, c, content })
      else if (content !== undefined) this.onRefused?.(at, t && t.state !== 'ready' ? (t.state === 'loading' ? 'This table is still being read' : t.why) : 'This is the name the app gives the column')
    }
    const steps: Step[] = []
    const sends: [Table, TableWrite][] = []
    for (const [t, cells] of byTable) {
      const changes: TableChange[] = []
      const back: TableChange[] = []
      const add = new Map<string, Record<string, Raw>>()
      let refused = false
      for (const { at, r, c, content } of cells.values()) {
        const old = r.cells[c.id]
        const seen = t.pending.get(cellId(r.id, c.id))?.waiting ? t.pending.get(cellId(r.id, c.id))!.value : (old?.v ?? null)
        if (!this.takes(t, r, c)) {
          // emptying a block passes over what is not for typing
          if (content !== undefined || cells.size === 1) {
            this.onRefused?.(at, old?.note || (r.kind === 'total' ? 'A total is worked out: type in the lines it adds up' : `${c.name} is worked out and not for typing`))
            refused = true
          }
          continue
        }
        const v = this.write(c, content, at)
        if ('why' in v) {
          this.onRefused?.(at, v.why)
          refused = true
          break
        }
        if (r.kind === 'new') {
          if (!add.has(r.id)) add.set(r.id, this.held(t, r))
          if (v.raw === null) delete add.get(r.id)![c.id]
          else add.get(r.id)![c.id] = v.raw
          continue
        }
        const same = sameRaw(v.raw, seen)
        if (same && (v.raw === null || (old?.k !== 'worked'))) continue
        if (v.raw === null && old?.k === 'worked') continue
        changes.push({ row: r.id, column: c.id, value: v.raw, seen })
        back.push({ row: r.id, column: c.id, value: old?.k === 'worked' ? null : seen, seen: v.raw })
      }
      if (refused) continue
      const added: NonNullable<TableWrite['add']> = []
      for (const [row, cells] of add) {
        const r = t.data!.rows.find((x) => x.id === row)!
        const whole = Object.keys(cells).length > 0 && !this.lacks(t, r, cells).length
        for (const c of t.data!.columns) t.pending.delete(cellId(row, c.id))
        if (whole) added.push({ key: this.host.newKey(), row, cells })
        else for (const [column, value] of Object.entries(cells)) t.pending.set(cellId(row, column), { value, waiting: false, held: true })
        if (!whole) this.told(t, t.data!.columns.flatMap((c) => this.cellAt(t, cellId(row, c.id))))
      }
      if (!changes.length && !added.length) continue
      sends.push([t, { ...(changes.length ? { changes } : {}), ...(added.length ? { add: added } : {}) }])
      steps.push({ table: t.x, write: { ...(back.length ? { changes: back } : {}), ...(added.length ? { remove: added.map((a) => a.key) } : {}) }, at: { row: added.length ? added[0].row : changes[0].row, column: added.length ? Object.keys(added[0].cells)[0] : changes[0].column } })
    }
    if (!sends.length) return
    const e: Entry = { depth: now, both: now > before, steps }
    this.undos.push(e)
    this.redos = []
    this.w.undo.clear(false, true)
    for (const [t, write] of sends) this.send(t, write, e, false)
  }

  private send(t: Table, write: TableWrite, e?: Entry, push = true) {
    const kind = this.kind(t)
    if (!kind) return
    if (e && push) {
      this.undos.push(e)
      this.redos = []
      this.w.undo.clear(false, true)
    }
    const keys: string[] = []
    // what an earlier try left in red goes with the next
    for (const [key, p] of [...t.pending]) {
      if (!p.refused || p.held) continue
      t.pending.delete(key)
      keys.push(key)
    }
    const mine: [string, Pending][] = []
    const show = (row: string, column: string, value: Raw) => {
      const key = cellId(row, column)
      const old = t.pending.get(key)
      clearTimeout(old?.drop)
      const p: Pending = { value, waiting: true }
      // emptied, it goes back to what is worked out, which the app will say
      const base = t.data?.rows.find((r) => r.id === row)?.cells[column]
      if (value === null && base?.k === 'changed' && base.base !== undefined) p.value = base.base
      t.pending.set(key, p)
      mine.push([key, p])
      keys.push(key)
    }
    for (const c of write.changes ?? []) show(c.row, c.column, c.value)
    for (const a of write.add ?? []) for (const [column, v] of Object.entries(a.cells)) show(a.row, column, v)
    this.told(t, keys.flatMap((k) => this.cellAt(t, k)))
    const forget = (key: string, p: Pending) => {
      if (t.pending.get(key) !== p) return false
      clearTimeout(p.drop)
      t.pending.delete(key)
      return true
    }
    this.host.send(kind, t.placed.params ?? {}, write).then(
      () => {
        const done: string[] = []
        for (const [key, p] of mine) {
          if (t.pending.get(key) !== p) continue
          const [row, column] = key.split('|')
          const now = t.data?.rows.find((r) => r.id === row)
          // the app's answer may have come before its word that it took it
          if (now && now.kind !== 'new' && sameRaw(now.cells[column]?.v ?? null, p.value)) {
            forget(key, p)
            done.push(key)
          } else {
            p.drop = setTimeout(() => {
              if (forget(key, p)) this.told(t, this.cellAt(t, key))
            }, 3000)
          }
        }
        if (done.length) this.told(t, done.flatMap((k) => this.cellAt(t, k)))
      },
      (error: Error) => {
        if (e) {
          for (const list of [this.undos, this.redos]) if (list.includes(e)) list.splice(list.indexOf(e), 1)
        }
        const problems = error instanceof TableRefused ? error.problems : []
        const told = new Map<string, string>()
        for (const p of problems) {
          const m = /^(changes|add)\.(\d+)(?:\.cells\.([\w-]+))?/.exec(p.path ?? '')
          const change = m?.[1] === 'changes' ? write.changes?.[Number(m[2])] : undefined
          const add = m?.[1] === 'add' ? write.add?.[Number(m[2])] : undefined
          if (change) told.set(cellId(change.row, change.column), p.message)
          else if (add) told.set(cellId(add.row, m?.[3] ?? Object.keys(add.cells)[0]), p.message)
        }
        const why = [...told.values()][0] ?? problems[0]?.message ?? error.message
        if (!told.size && mine.length) told.set(mine[0][0], why)
        for (const [key, p] of mine) {
          if (!forget(key, p)) continue
          const row = key.slice(0, key.indexOf('|'))
          // what was typed in a new row stays there to be put right
          if (write.add?.some((a) => a.row === row)) {
            t.pending.set(key, { value: p.value, waiting: false, held: true, ...(told.has(key) ? { refused: told.get(key)! } : {}) })
            continue
          }
          if (!told.has(key)) continue
          t.pending.set(key, { value: null, waiting: false, refused: told.get(key)!, tried: write })
        }
        this.told(t, keys.flatMap((k) => this.cellAt(t, k)))
        this.onRefused?.(this.cellAt(t, [...told.keys()][0] ?? '|')[0], why)
      },
    )
  }

  // Where somebody's newer value stood in the way: sends it again over what
  // is there now, which the person has now seen
  private again(t: Table, row: string, column: string, write?: TableWrite): (() => void) | undefined {
    const now = (c: { row: string; column: string }) => t.data?.rows.find((r) => r.id === c.row)?.cells[c.column]
    const mine = write?.changes?.find((c) => c.row === row && c.column === column)
    if (!write || !mine || sameRaw(mine.seen, now(mine)?.v ?? null)) return undefined
    return () => this.resend(t, write, now)
  }

  private resend(t: Table, write: TableWrite, now: (c: TableChange) => TableCell | undefined) {
    const changes = write.changes!.map((c) => ({ ...c, seen: now(c)?.v ?? null }))
    const back = changes.map((c) => ({ ...c, value: now(c)?.k === 'worked' ? null : c.seen, seen: c.value }))
    this.send(t, { ...write, changes }, { depth: this.w.undo.undoStack.length, both: false, steps: [{ table: t.x, write: { changes: back }, at: changes[0] }] })
  }

  // Leaves a refusal behind
  dismiss(at: CellId) {
    const t = this.at(at.sheet, at.row)
    const [r, c] = [t?.rows.get(at.row), t?.columns.get(at.col)]
    const p = t && r && c && t.pending.get(cellId(r.id, c.id))
    if (!t || !r || !c || !p?.refused) return
    if (p.held) p.refused = undefined
    else t.pending.delete(cellId(r.id, c.id))
    this.told(t, [at])
  }

  // Taking back, in the order things were done, whether the document keeps
  // them or an app does

  get canUndo(): boolean {
    return this.undos.length > 0 || this.w.undo.canUndo()
  }

  get canRedo(): boolean {
    return this.redos.length > 0 || this.w.undo.canRedo()
  }

  undo(): CellId | undefined {
    return this.step(this.undos, this.redos, () => this.w.undo.undo(), () => this.w.undo.undoStack.length, () => this.w.undo.redoStack.length)
  }

  redo(): CellId | undefined {
    return this.step(this.redos, this.undos, () => this.w.undo.redo(), () => this.w.undo.redoStack.length, () => this.w.undo.undoStack.length)
  }

  private step(from: Entry[], to: Entry[], own: () => unknown, depth: () => number, other: () => number): CellId | undefined {
    const last = from.at(-1)
    this.stepping = true
    try {
      if (!last || depth() > last.depth) {
        own()
        return undefined
      }
      from.pop()
      if (last.both) own()
    } finally {
      this.stepping = false
    }
    const next: Entry = { depth: other(), both: last.both, steps: [] }
    to.push(next)
    let shown: CellId | undefined
    for (const s of last.steps) {
      const t = this.tables.get(s.table)
      if (!t) continue
      const [write, back] = this.turned(t, s.write)
      next.steps.push({ table: s.table, write: back, at: s.at })
      if (s.at) shown ??= this.cellAt(t, cellId(s.at.row, s.at.column))[0]
      this.send(t, write, next, false)
    }
    return shown
  }

  // What to send, and what would take that back in turn
  private turned(t: Table, write: TableWrite): [TableWrite, TableWrite] {
    const back: TableWrite = {}
    let out = write
    if (write.changes) {
      back.changes = write.changes.map((c) => {
        const now = t.data?.rows.find((r) => r.id === c.row)?.cells[c.column]
        return { ...c, value: c.seen, seen: c.value ?? now?.base ?? null }
      })
      // a cell given back to the app holds whatever it works out: what the
      // person then sees is what stands there
      out = { ...out, changes: write.changes.map((c) => (c.seen === null ? { ...c, seen: t.data?.rows.find((r) => r.id === c.row)?.cells[c.column]?.v ?? null } : c)) }
    }
    if (write.remove) {
      // the line as it stands, for putting in again
      const lines = write.remove.map((id) => t.data?.rows.find((r) => r.id === id))
      if (t.data?.restores) back.restore = write.remove
      else {
        const fresh = t.data?.rows.find((r) => r.kind === 'new')?.id ?? ''
        back.add = lines.flatMap((r) => (r ? [{ key: r.id, row: fresh, cells: Object.fromEntries(Object.entries(r.cells).filter(([id, c]) => c.v !== null && c.k !== 'worked' && c.k !== 'fixed' && t.data!.columns.some((x) => x.id === id && x.editable !== false)).map(([id, c]) => [id, c.v])) }] : []))
      }
    }
    if (write.add) {
      // an id is used once: a line put in again is a new one
      const add = write.add.map((a) => ({ ...a, key: this.host.newKey() }))
      out = { ...out, add }
      back.remove = add.map((a) => a.key)
    }
    if (write.restore) back.remove = write.restore
    return [out, back]
  }
}

// To the same place, however each is written: 1200 is 1200.00
export function sameRaw(a: Raw, b: Raw): boolean {
  if (a === b) return true
  if ((a === null || a === '') && (b === null || b === '')) return true
  if (a === null || b === null || typeof a === 'boolean' || typeof b === 'boolean' || a === '' || b === '') return false
  const [x, y] = [Number(a), Number(b)]
  return Number.isFinite(x) && x === y
}

// A number as exact text, never as 1E+21
const plain = (n: number): string => {
  const s = numberText(n)
  if (!s.includes('E')) return s
  return n.toLocaleString('en-US', { useGrouping: false, maximumFractionDigits: 20 })
}

function entry<K, V>(map: Map<K, V[]>, key: K): V[] {
  let v = map.get(key)
  if (!v) map.set(key, (v = []))
  return v
}

function entryMap<K, V>(map: Map<K, Map<string, V>>, key: K): Map<string, V> {
  let v = map.get(key)
  if (!v) map.set(key, (v = new Map()))
  return v
}
