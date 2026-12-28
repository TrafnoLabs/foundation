// Works out a workbook's formulas. It keeps which cell reads which, so a
// change works out only what it reaches, each formula once and after what
// it reads. A block that many formulas read is gathered once for them all.

import { cellName, sheetPrefix } from './address.ts'
import { Area, call, callLazy, functions, type Arg, type Result } from './functions.ts'
import { parse, reads, writeKept, type Extent, type Node, type Places, type Ref } from './formula.ts'
import { CellError, compare, isError, toNumber, toText, type Value } from './values.ts'

export type Content = number | string | boolean | { f: string } // f: a kept formula, without its =

export interface Layout {
  cols: readonly string[] // the ids there are now, in order
  rows: readonly string[]
  colAt: ReadonlyMap<string, number>
  rowAt: ReadonlyMap<string, number>
}

// A linked table (80b-1): what an app gives, read by name
export interface TableValues {
  cell(col: string, row: string): Value | undefined
  column(col: string): Value[] | undefined
}

export interface Source extends Places {
  sheetIds(): Iterable<string>
  layout(sheet: string): Layout | undefined
  column(sheet: string, col: string): ReadonlyMap<string, Content> | undefined
  columns(sheet: string): Iterable<[string, ReadonlyMap<string, Content>]>
  table?(id: string): TableValues | undefined
  // A value a cell shows that is not the workbook's own: a linked table's
  lent?: (sheet: string, col: string, row: string) => Value | undefined
  lends?(sheet: string): boolean // whether a sheet has any
}

export interface CellId {
  sheet: string
  col: string
  row: string
}

export interface Change {
  cells?: Iterable<CellId>
  structure?: Iterable<string> // sheets whose rows or columns came, went or moved
  tables?: Iterable<string> // linked tables whose values changed
  all?: boolean // sheets came or went
}

interface Formula extends CellId {
  kind: 'formula'
  text: string
  node: Node
  refs: Ref[]
  blocks: Block[]
  tables: string[]
  changes: boolean // with the clock
  value: Value
  private: boolean // reads a linked table, itself or through others
  // for one working out
  mark: number
  index: number
  low: number
  on: boolean
}

interface Block {
  kind: 'block'
  key: string
  ref: Ref // its sheet always given
  at?: Extent
  area?: Area
  readers: Set<Formula>
  mark: number
  index: number
  low: number
  on: boolean
}

type Vertex = Formula | Block

const nothing = new CellError('#REF!', 'a cell this formula used is gone')

export class Engine {
  private readonly source: Source
  private formulas = new Map<string, Map<string, Map<string, Formula>>>() // sheet, column, row
  private readers = new Map<string, Set<Formula>>() // of one cell
  private blocks = new Map<string, Block>()
  private bySheet = new Map<string, Set<Block>>()
  private byColumn = new Map<string, Block[][]>() // a sheet's blocks at each column, made when asked for
  private round = 0

  constructor(source: Source) {
    this.source = source
  }

  value(sheet: string, col: string, row: string): Value {
    const lent = this.source.lent?.(sheet, col, row)
    if (lent !== undefined) return lent
    const c = this.source.column(sheet, col)?.get(row)
    if (c === undefined) return null
    if (typeof c !== 'object') return c
    return this.formulas.get(sheet)?.get(col)?.get(row)?.value ?? null
  }

  // Whether a cell's value comes from a linked table, so that it is not to
  // be kept in the file
  isPrivate(sheet: string, col: string, row: string): boolean {
    return this.formulas.get(sheet)?.get(col)?.get(row)?.private ?? false
  }

  // Works out everything anew
  rebuild(): void {
    this.formulas = new Map()
    this.readers = new Map()
    this.blocks = new Map()
    this.bySheet = new Map()
    this.byColumn = new Map()
    const dirty: Formula[] = []
    for (const sheet of this.source.sheetIds()) {
      for (const [col, cells] of this.source.columns(sheet)) {
        for (const [row, c] of cells) if (typeof c === 'object') dirty.push(this.add({ sheet, col, row }, c.f))
      }
    }
    this.work(new Set(dirty), new Set(this.blocks.values()))
  }

  // Works out what a change reaches; the formulas worked out again
  apply(change: Change): CellId[] {
    if (change.all) {
      this.rebuild()
      return this.every()
    }
    const dirty = new Set<Formula>()
    const blocks = new Set<Block>()
    const moved = new Set(change.structure ?? [])
    for (const sheet of moved) this.byColumn.delete(sheet)
    const cells = [...(change.cells ?? [])]
    for (const c of cells) {
      const old = this.formulas.get(c.sheet)?.get(c.col)?.get(c.row)
      const now = this.source.column(c.sheet, c.col)?.get(c.row)
      if (old && (typeof now !== 'object' || now.f !== old.text)) this.drop(old)
      if (typeof now === 'object' && now.f !== old?.text) dirty.add(this.add(c, now.f))
    }
    if (moved.size) {
      for (const f of this.each()) {
        if (moved.has(f.sheet) || f.refs.some((r) => moved.has(r.sheet ?? f.sheet))) dirty.add(f)
      }
      for (const b of this.blocks.values()) if (moved.has(b.ref.sheet!)) blocks.add(b)
    }
    const tables = new Set(change.tables ?? [])
    if (tables.size) for (const f of this.each()) if (f.tables.some((t) => tables.has(t))) dirty.add(f)
    // what reads a changed cell, and what reads that
    const todo: CellId[] = [...cells, ...dirty]
    const late = (f: Formula) => {
      if (dirty.has(f)) return
      dirty.add(f)
      todo.push(f)
    }
    for (const b of blocks) for (const f of b.readers) late(f)
    for (let c = todo.pop(); c; c = todo.pop()) {
      for (const f of this.readers.get(cellKey(c)) ?? []) late(f)
      for (const b of this.over(c)) {
        if (blocks.has(b)) continue
        blocks.add(b)
        for (const f of b.readers) late(f)
      }
    }
    this.work(dirty, blocks)
    return [...dirty].map(({ sheet, col, row }) => ({ sheet, col, row }))
  }

  // What a formula comes to on a sheet now, kept nowhere
  once(sheet: string, text: string): Value {
    const f = this.add({ sheet, col: '~', row: '~' }, text)
    this.work(new Set([f]), new Set(f.blocks.filter((b) => !b.area)))
    this.drop(f)
    return f.value
  }

  // Works out again what changes with the clock
  tick(): CellId[] {
    const cells = [...this.each()].filter((f) => f.changes)
    if (!cells.length) return []
    const before = cells.map((f) => f.value)
    this.work(new Set(cells), new Set())
    const changed = cells.filter((f, i) => f.value !== before[i])
    return changed.length ? [...changed, ...this.apply({ cells: changed })] : []
  }

  private *each(): Iterable<Formula> {
    for (const cols of this.formulas.values()) for (const rows of cols.values()) yield* rows.values()
  }

  private every(): CellId[] {
    return [...this.each()].map(({ sheet, col, row }) => ({ sheet, col, row }))
  }

  private add(at: CellId, text: string): Formula {
    const node = parse(text)
    const { refs, tables, names } = reads(node)
    const f: Formula = {
      kind: 'formula', sheet: at.sheet, col: at.col, row: at.row, text, node, refs, tables, blocks: [],
      changes: [...names].some((n) => functions.get(n)?.changes), value: null, private: tables.length > 0, mark: 0, index: 0, low: 0, on: false,
    }
    let cols = this.formulas.get(at.sheet)
    if (!cols) this.formulas.set(at.sheet, (cols = new Map()))
    let rows = cols.get(at.col)
    if (!rows) cols.set(at.col, (rows = new Map()))
    rows.set(at.row, f)
    for (const ref of refs) {
      if (ref.to) {
        const b = this.block({ ...ref, sheet: ref.sheet ?? at.sheet })
        b.readers.add(f)
        f.blocks.push(b)
      } else {
        const key = cellKey({ sheet: ref.sheet ?? at.sheet, col: ref.from.col!, row: ref.from.row! })
        const set = this.readers.get(key)
        if (set) set.add(f)
        else this.readers.set(key, new Set([f]))
      }
    }
    return f
  }

  private drop(f: Formula) {
    this.formulas.get(f.sheet)?.get(f.col)?.delete(f.row)
    for (const b of f.blocks) {
      b.readers.delete(f)
      if (b.readers.size === 0) {
        this.blocks.delete(b.key)
        this.bySheet.get(b.ref.sheet!)?.delete(b)
        this.byColumn.delete(b.ref.sheet!)
      }
    }
    for (const ref of f.refs) {
      if (ref.to) continue
      const key = cellKey({ sheet: ref.sheet ?? f.sheet, col: ref.from.col!, row: ref.from.row! })
      const set = this.readers.get(key)
      set?.delete(f)
      if (set?.size === 0) this.readers.delete(key)
    }
  }

  private block(ref: Ref): Block {
    const plain: Ref = { sheet: ref.sheet, from: { col: ref.from.col, row: ref.from.row }, to: { col: ref.to!.col, row: ref.to!.row } }
    const key = writeKept(plain)
    let b = this.blocks.get(key)
    if (!b) {
      b = { kind: 'block', key, ref: plain, readers: new Set(), mark: 0, index: 0, low: 0, on: false }
      b.at = this.source.extent(plain, plain.sheet!)
      this.blocks.set(key, b)
      let set = this.bySheet.get(plain.sheet!)
      if (!set) this.bySheet.set(plain.sheet!, (set = new Set()))
      set.add(b)
      this.byColumn.delete(plain.sheet!)
    }
    return b
  }

  // The blocks a cell is in
  private *over(c: CellId): Iterable<Block> {
    const set = this.bySheet.get(c.sheet)
    if (!set?.size) return
    const layout = this.source.layout(c.sheet)
    const [x, y] = [layout?.colAt.get(c.col), layout?.rowAt.get(c.row)]
    if (x === undefined || y === undefined) return
    let columns = this.byColumn.get(c.sheet)
    if (!columns) {
      columns = []
      for (const b of set) {
        b.at = this.source.extent(b.ref, c.sheet)
        if (b.at) for (let i = b.at.col0; i <= b.at.col1; i++) (columns[i] ??= []).push(b)
      }
      this.byColumn.set(c.sheet, columns)
    }
    for (const b of columns[x] ?? []) if (b.at!.row0 <= y && y <= b.at!.row1) yield b
  }

  // Works out the formulas in dirty, each after those it reads. What goes
  // round in a circle is found as Tarjan does, without calling itself, so a
  // running balance down 50,000 rows does not exhaust the stack.
  private work(dirty: Set<Formula>, blocks: Set<Block>) {
    for (const b of blocks) {
      b.area = undefined
      b.at = this.source.extent(b.ref, b.ref.sheet!)
    }
    const round = ++this.round
    let index = 0
    const stack: Vertex[] = []
    const bySheet = new Map<string, Formula[]>()
    for (const f of dirty) {
      const list = bySheet.get(f.sheet)
      if (list) list.push(f)
      else bySheet.set(f.sheet, [f])
    }
    const next = (v: Vertex): Vertex[] => {
      if (v.kind === 'block') return v.area ? [] : this.inside(v, dirty, bySheet.get(v.ref.sheet!) ?? [])
      const out: Vertex[] = []
      for (const r of v.refs) {
        if (r.to) continue
        const f = this.formulas.get(r.sheet ?? v.sheet)?.get(r.from.col!)?.get(r.from.row!)
        if (f && dirty.has(f)) out.push(f)
      }
      for (const b of v.blocks) out.push(b)
      return out
    }
    for (const start of dirty) {
      if (start.mark === round) continue
      const path: { v: Vertex; next: Vertex[]; i: number }[] = []
      const enter = (v: Vertex) => {
        v.mark = round
        v.index = v.low = index++
        v.on = true
        stack.push(v)
        path.push({ v, next: next(v), i: 0 })
      }
      enter(start)
      while (path.length) {
        const top = path[path.length - 1]
        if (top.i < top.next.length) {
          const w = top.next[top.i++]
          if (w.mark !== round) enter(w)
          else if (w.on) top.v.low = Math.min(top.v.low, w.index)
          continue
        }
        path.pop()
        const v = top.v
        const parent = path[path.length - 1]?.v
        if (parent) parent.low = Math.min(parent.low, v.low)
        if (v.low !== v.index) continue
        const group: Vertex[] = []
        for (;;) {
          const w = stack.pop()!
          w.on = false
          group.push(w)
          if (w === v) break
        }
        if (group.length > 1 || top.next.includes(v)) this.circle(group)
        else if (v.kind === 'formula') this.answer(v)
      }
    }
  }

  // The formulas to be worked out that a block holds, looked for whichever
  // way is shorter
  private inside(b: Block, dirty: Set<Formula>, here: Formula[]): Formula[] {
    if (!b.at || !here.length) return []
    const { col0, col1, row0, row1, sheet } = b.at
    const layout = this.source.layout(sheet)!
    if (here.length < (col1 - col0 + 1) * (row1 - row0 + 1)) {
      return here.filter((f) => {
        const [x, y] = [layout.colAt.get(f.col), layout.rowAt.get(f.row)]
        return x !== undefined && y !== undefined && x >= col0 && x <= col1 && y >= row0 && y <= row1
      })
    }
    const out: Formula[] = []
    for (let x = col0; x <= col1; x++) {
      const rows = this.formulas.get(sheet)?.get(layout.cols[x])
      if (!rows?.size) continue
      for (let y = row0; y <= row1; y++) {
        const f = rows.get(layout.rows[y])
        if (f && dirty.has(f)) out.push(f)
      }
    }
    return out
  }

  private circle(group: Vertex[]) {
    const cells = group.filter((v): v is Formula => v.kind === 'formula')
    const names = cells
      .map((f) => {
        const l = this.source.layout(f.sheet)
        return `${cells.some((g) => g.sheet !== f.sheet) ? sheetPrefix(this.source.sheetName(f.sheet) ?? '') : ''}${cellName(l?.colAt.get(f.col) ?? 0, l?.rowAt.get(f.row) ?? 0)}`
      })
      .sort((a, b) => a.length - b.length || (a < b ? -1 : 1))
    const why = cells.length === 1 ? 'this cell reads itself' : `these cells read one another: ${names.slice(0, 6).join(', ')}${names.length > 6 ? '…' : ''}`
    const error = new CellError('#CIRC!', why)
    const lent = group.some((v) => v.kind === 'formula' && v.tables.length > 0)
    for (const f of cells) {
      f.value = error
      f.private = lent
    }
  }

  private answer(f: Formula) {
    f.private = f.tables.length > 0 || this.readsPrivate(f)
    const v = this.evaluate(f.node, f)
    if (v instanceof Area) f.value = v.values.length === 1 ? (v.values[0] ?? 0) : new CellError('#VALUE!', 'this comes to several values, and a cell holds one')
    else f.value = v ?? 0
    if (typeof f.value === 'number' && !Number.isFinite(f.value)) f.value = new CellError('#NUM!', 'the answer is too large, or is not a number')
  }

  private readsPrivate(f: Formula): boolean {
    for (const r of f.refs) {
      if (r.to) continue
      const s = r.sheet ?? f.sheet
      if (this.isPrivate(s, r.from.col!, r.from.row!) || this.source.lent?.(s, r.from.col!, r.from.row!) !== undefined) return true
    }
    for (const b of f.blocks) if (this.gather(b) && b.at && this.lentArea.get(b.area!)) return true
    return false
  }

  // Whether a gathered block holds a linked table's values, kept beside it
  private readonly lentArea = new WeakMap<Area, boolean>()

  private gather(b: Block): Area | undefined {
    if (!b.at) return undefined
    if (b.area) return b.area
    const { sheet, col0, col1, row0, row1 } = b.at
    const layout = this.source.layout(sheet)!
    const [cols, rows] = [col1 - col0 + 1, row1 - row0 + 1]
    const values = new Array<Value>(cols * rows).fill(null)
    const lends = !!this.source.lent && (this.source.lends?.(sheet) ?? true)
    let lent = false
    for (let x = 0; x < cols; x++) {
      const col = layout.cols[col0 + x]
      const cells = this.source.column(sheet, col)
      const formulas = this.formulas.get(sheet)?.get(col)
      if (!cells?.size && !lends) continue
      for (let y = 0; y < rows; y++) {
        const row = layout.rows[row0 + y]
        const theirs = lends ? this.source.lent!(sheet, col, row) : undefined
        if (theirs !== undefined) {
          values[y * cols + x] = theirs
          lent = true
          continue
        }
        const c = cells?.get(row)
        if (c === undefined) continue
        if (typeof c === 'object') {
          const f = formulas?.get(row)
          values[y * cols + x] = f?.value ?? null
          if (f?.private) lent = true
        } else values[y * cols + x] = c
      }
    }
    b.area = new Area(rows, cols, values, true)
    this.lentArea.set(b.area, lent)
    return b.area
  }

  private evaluate(n: Node, f: Formula): Result {
    switch (n.t) {
      case 'value':
        return n.v
      case 'ref': {
        if (n.ref.to) {
          const key = writeKept({ sheet: n.ref.sheet ?? f.sheet, from: { col: n.ref.from.col, row: n.ref.from.row }, to: { col: n.ref.to.col, row: n.ref.to.row } })
          return this.gather(this.blocks.get(key)!) ?? nothing
        }
        const sheet = n.ref.sheet ?? f.sheet
        if (!this.source.extent(n.ref, f.sheet)) return nothing
        return this.value(sheet, n.ref.from.col!, n.ref.from.row!)
      }
      case 'table': {
        const t = this.source.table?.(n.table)
        if (!t) return new CellError('#REF!', 'this table is not here, or is not shared with you')
        if (n.col && n.row) return t.cell(n.col, n.row) ?? nothing
        const all = n.col ? t.column(n.col) : undefined
        return all ? new Area(all.length, 1, all, true) : nothing
      }
      case 'plus':
        return this.evaluate(n.a, f)
      case 'minus':
        return each(this.evaluate(n.a, f), (v) => {
          const x = toNumber(v)
          return isError(x) ? x : -x || 0
        })
      case 'percent':
        return each(this.evaluate(n.a, f), (v) => {
          const x = toNumber(v)
          return isError(x) ? x : x / 100
        })
      case 'op': {
        // a long chain of the same kind (a+b+c+…) is read without calling itself for each
        const chain = [n]
        let a = n.a
        while (a.t === 'op') {
          chain.push(a)
          a = a.a
        }
        let v = this.evaluate(a, f)
        for (let i = chain.length - 1; i >= 0; i--) v = pair(v, this.evaluate(chain[i].b, f), chain[i].op)
        return v
      }
      case 'call':
        return this.function(n, f)
    }
  }

  private function(n: Extract<Node, { t: 'call' }>, f: Formula): Result {
    const fn = functions.get(n.name)
    if (!fn) return new CellError('#NAME?', `there is no function called ${n.name}`)
    if (n.args.length < fn.min || n.args.length > fn.max) return new CellError('#ERROR!', `${n.name} takes ${fn.about}`)
    const arg = (i: number): Result => {
      const a = n.args[i]
      return a ? this.evaluate(a, f) : null
    }
    if (!fn.lazy) return call(fn, n.args.map((a, i): Arg => (a ? arg(i) : null)))
    const here = () => {
      const l = this.source.layout(f.sheet)
      return { row: l?.rowAt.get(f.row) ?? 0, col: l?.colAt.get(f.col) ?? 0 }
    }
    return callLazy(fn, {
      arg, here, count: n.args.length, has: (i) => !!n.args[i],
      block: (i) => {
        const a = n.args[i]
        const at = a?.t === 'ref' ? this.source.extent(a.ref, f.sheet) : undefined
        return at && { row: at.row0, col: at.col0, rows: at.row1 - at.row0 + 1, cols: at.col1 - at.col0 + 1 }
      },
    })
  }
}

const cellKey = (c: CellId) => `${c.sheet}!${c.col}.${c.row}`

function each(a: Result, f: (v: Value) => Value): Result {
  return a instanceof Area ? new Area(a.rows, a.cols, a.values.map(f)) : f(a)
}

// Two values or blocks, place by place; one row, column or value goes with all
function pair(a: Result, b: Result, op: string): Result {
  if (!(a instanceof Area) && !(b instanceof Area)) return operate(a, b, op)
  const [x, y] = [a, b].map((v) => (v instanceof Area ? v : new Area(1, 1, [v])))
  const rows = Math.max(x.rows, y.rows)
  const cols = Math.max(x.cols, y.cols)
  const pick = (v: Area, r: number, c: number): Value => {
    const [i, k] = [v.rows === 1 ? 0 : r, v.cols === 1 ? 0 : c]
    return i < v.rows && k < v.cols ? v.at(i, k) : new CellError('#N/A', 'the blocks are not the same size')
  }
  const out: Value[] = []
  for (let r = 0; r < rows; r++) for (let c = 0; c < cols; c++) out.push(operate(pick(x, r, c), pick(y, r, c), op))
  return new Area(rows, cols, out)
}

function operate(a: Value, b: Value, op: string): Value {
  if (isError(a)) return a
  if (isError(b)) return b
  switch (op) {
    case '&':
      return (toText(a) as string) + (toText(b) as string)
    case '=':
      return compare(a, b) === 0
    case '<>':
      return compare(a, b) !== 0
    case '<':
      return compare(a, b) < 0
    case '>':
      return compare(a, b) > 0
    case '<=':
      return compare(a, b) <= 0
    case '>=':
      return compare(a, b) >= 0
  }
  const x = toNumber(a)
  if (isError(x)) return x
  const y = toNumber(b)
  if (isError(y)) return y
  switch (op) {
    case '+':
      return near(x + y, x, y)
    case '-':
      return near(x - y, x, y)
    case '*':
      return x * y
    case '/':
      return y === 0 ? new CellError('#DIV/0!', 'this divides by nothing') : x / y
    default: {
      if (x === 0 && y < 0) return new CellError('#DIV/0!', 'this divides by nothing')
      const p = x ** y
      return Number.isFinite(p) ? p : new CellError('#NUM!', 'the answer is too large, or is not a number')
    }
  }
}

// What is left of a sum that should be nought, such as 0.3-0.2-0.1, is nought
const near = (s: number, x: number, y: number) => (s !== 0 && Math.abs(s) < Math.max(Math.abs(x), Math.abs(y)) * 1e-15 ? 0 : s)
