// Formulas. A person types and sees A1 names (=SUM(B2:B9), Costs!$B$7); a
// workbook keeps the ids of the rows and columns they name, in braces:
//
//   {c.r}          a cell                {s!c.r}   one on another sheet
//   {c.r:c.r}      a block of cells      {c:c} {.r:.r}   whole columns, rows
//   {$c.$r}        the $ of an absolute name, which matters only in copying
//
// so a row somebody else puts in at the same moment changes no formula. The
// text between the names is kept as it was typed.

import { columnIndex, columnName, sheetPrefix } from './address.ts'
import { CellError, type ErrorCode } from './values.ts'

export interface Corner {
  col?: string // none in whole rows
  row?: string // none in whole columns
  colFixed?: boolean
  rowFixed?: boolean
}

export interface Ref {
  sheet?: string // the formula's own when left out
  from: Corner
  to?: Corner // a block's other corner
}

export type Node =
  | { t: 'value'; v: number | string | boolean | CellError }
  | { t: 'ref'; ref: Ref }
  | { t: 'table'; table: string; row?: string; col?: string }
  | { t: 'minus' | 'percent' | 'plus'; a: Node }
  | { t: 'op'; op: string; a: Node; b: Node }
  | { t: 'call'; name: string; args: (Node | null)[] }

export const maxLength = 8192
const maxDepth = 100

export type Token =
  | { t: 'space' | 'op' | 'open' | 'close' | 'comma' | 'name' | 'error' | 'other'; text: string }
  | { t: 'number' | 'string'; text: string }
  | { t: 'ref'; text: string; sheet?: string } // A1 names, as typed
  | { t: 'table'; text: string; table: string; inside: string } // Plan[June]
  | { t: 'kept'; text: string } // {…}, as kept

const id = '[A-Za-z0-9_-]+'
const patterns: [Token['t'], RegExp][] = [
  ['space', /\s+/y],
  ['kept', /\{[^{}"]*\}/y],
  ['string', /"(?:[^"]|"")*"/y],
  ['error', /#(?:REF!|NAME\?|VALUE!|DIV\/0!|N\/A|NUM!|CIRC!|ERROR!)/y],
  ['ref', /(?:('(?:[^']|'')+'|[\p{L}_][\p{L}\p{N}_.]*)!)?(?:\$?[A-Za-z]{1,3}\$?[1-9]\d{0,6}(?::\$?[A-Za-z]{1,3}\$?[1-9]\d{0,6})?|\$?[A-Za-z]{1,3}:\$?[A-Za-z]{1,3}|\$?[1-9]\d{0,6}:\$?[1-9]\d{0,6})(?![\p{L}\p{N}_(.[!])/uy],
  ['table', /([\p{L}_][\p{L}\p{N}_]*|'(?:[^']|'')+')\[([^\]]*)\]/uy],
  ['number', /(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?/y],
  ['name', /[\p{L}_][\p{L}\p{N}_.]*/uy],
  ['op', /<=|>=|<>|[-+*/^&=<>%]/y],
  ['open', /\(/y],
  ['close', /\)/y],
  ['comma', /[,;]/y],
]

const unquote = (name: string) => (name.startsWith("'") ? name.slice(1, -1).replaceAll("''", "'") : name)

// The words of a formula, without its =; every character is in one of them
export function tokens(text: string): Token[] {
  const out: Token[] = []
  for (let i = 0; i < text.length; ) {
    let found: Token | undefined
    for (const [t, re] of patterns) {
      re.lastIndex = i
      const m = re.exec(text)
      if (!m) continue
      if (t === 'ref') found = { t, text: m[0], ...(m[1] ? { sheet: unquote(m[1]) } : {}) }
      else if (t === 'table') found = { t, text: m[0], table: unquote(m[1]), inside: m[2] }
      else found = { t, text: m[0] } as Token
      break
    }
    found ??= { t: 'other', text: text[i] }
    out.push(found)
    i += found.text.length
  }
  return out
}

const keptRef = new RegExp(`^\\{(?:(${id})!)?(\\$?)(${id})?(?:\\.(\\$?)(${id}))?(?::(\\$?)(${id})?(?:\\.(\\$?)(${id}))?)?\\}$`)
const keptTable = new RegExp(`^\\{#(${id})(?:\\|((?:${id})?))?(?:\\|(${id}))?\\}$`)

export function readKept(text: string): Ref | { table: string; row?: string; col?: string } | undefined {
  const table = keptTable.exec(text)
  if (table) return { table: table[1], ...(table[2] ? { col: table[2] } : {}), ...(table[3] ? { row: table[3] } : {}) }
  const m = keptRef.exec(text)
  if (!m) return undefined
  const corner = (cf: string | undefined, c: string | undefined, rf: string | undefined, r: string | undefined): Corner => ({
    ...(c ? { col: c } : {}),
    ...(r ? { row: r } : {}),
    ...(cf ? { colFixed: true } : {}),
    ...(rf ? { rowFixed: true } : {}),
  })
  const from = corner(m[2], m[3], m[4], m[5])
  const to = text.includes(':') ? corner(m[6], m[7], m[8], m[9]) : undefined
  if (!from.col && !from.row) return undefined
  if (!to && (!from.col || !from.row)) return undefined
  if (to && (!to.col !== !from.col || !to.row !== !from.row)) return undefined
  return { ...(m[1] ? { sheet: m[1] } : {}), from, ...(to ? { to } : {}) }
}

export function writeKept(ref: Ref): string {
  const corner = (c: Corner) => (c.col ? (c.colFixed ? '$' : '') + c.col : '') + (c.row ? `.${c.rowFixed ? '$' : ''}${c.row}` : '')
  return `{${ref.sheet ? `${ref.sheet}!` : ''}${corner(ref.from)}${ref.to ? `:${corner(ref.to)}` : ''}}`
}

// What the names in formulas mean in a workbook now
export interface Places {
  sheetId(name: string): string | undefined
  sheetName(id: string): string | undefined
  colId(sheet: string, at: number): string | undefined
  rowId(sheet: string, at: number): string | undefined
  colCount(sheet: string): number
  rowCount(sheet: string): number
  // Where the ref's cells stand now; undefined when they are gone
  extent(ref: Ref, own: string): Extent | undefined
  // A linked table's name and its columns' and rows' (80b-1)
  tableRef?(name: string, inside: string): string | undefined
  tableName?(table: string, col?: string, row?: string): string | undefined
}

export interface Extent {
  sheet: string
  col0: number
  row0: number
  col1: number
  row1: number
}

const a1 = /^(\$?)([A-Za-z]{1,3})?(\$?)(\d+)?$/

function readCorner(text: string): { col?: number; row?: number; colFixed: boolean; rowFixed: boolean } {
  const m = a1.exec(text)!
  // $5 alone is a fixed row
  const lone = !m[2] && m[1] === '$'
  return { ...(m[2] ? { col: columnIndex(m[2]) } : {}), ...(m[4] ? { row: Number(m[4]) - 1 } : {}), colFixed: !lone && m[1] === '$', rowFixed: lone || m[3] === '$' }
}

// A formula as typed (without its =) as it is kept
export function keep(text: string, own: string, places: Places): string {
  const all = tokens(text)
  let open = 0
  const out = all.map((k) => {
    if (k.t === 'open') open++
    if (k.t === 'close') open--
    if (k.t === 'name') return k.text.toUpperCase()
    if (k.t === 'kept') return '#REF!' // braces mean nothing when typed
    if (k.t === 'table') return places.tableRef?.(k.table, k.inside) ?? k.text
    if (k.t !== 'ref') return k.text
    const sheet = k.sheet === undefined ? own : places.sheetId(k.sheet)
    if (!sheet) return '#REF!'
    const [first, second] = k.text.slice(k.text.lastIndexOf('!') + 1).split(':').map(readCorner)
    const [lastCol, lastRow] = [places.colCount(sheet) - 1, places.rowCount(sheet) - 1]
    let [x, y] = [first, second]
    if (y) {
      // whichever corner is named first, from is the upper left; a block
      // that goes past the sheet's edge stops there
      const swap = <T,>(on: boolean, a: T, b: T): [T, T] => (on ? [b, a] : [a, b])
      const cols = swap((x.col ?? 0) > (y.col ?? 0), { at: x.col, f: x.colFixed }, { at: y.col, f: y.colFixed })
      const rows = swap((x.row ?? 0) > (y.row ?? 0), { at: x.row, f: x.rowFixed }, { at: y.row, f: y.rowFixed })
      const min = (at: number | undefined, last: number) => (at === undefined ? undefined : Math.min(at, last))
      x = { col: cols[0].at, colFixed: cols[0].f, row: rows[0].at, rowFixed: rows[0].f }
      y = { col: min(cols[1].at, lastCol), colFixed: cols[1].f, row: min(rows[1].at, lastRow), rowFixed: rows[1].f }
    }
    const corner = (c: typeof first): Corner | undefined => {
      const col = c.col === undefined ? undefined : places.colId(sheet, c.col)
      const row = c.row === undefined ? undefined : places.rowId(sheet, c.row)
      if ((c.col !== undefined && !col) || (c.row !== undefined && !row)) return undefined
      return { ...(col ? { col } : {}), ...(row ? { row } : {}), ...(c.colFixed ? { colFixed: true } : {}), ...(c.rowFixed ? { rowFixed: true } : {}) }
    }
    const from = corner(x)
    const to = y && corner(y)
    if (!from || (y && !to)) return '#REF!'
    return writeKept({ ...(k.sheet === undefined ? {} : { sheet }), from, ...(to ? { to } : {}) })
  })
  return out.join('') + ')'.repeat(Math.max(0, open))
}

// A kept formula as a person reads it (without its =)
export function shown(kept: string, own: string, places: Places): string {
  return rewrite(kept, (ref) => shownRef(ref, own, places), (t) => places.tableName?.(t.table, t.col, t.row) ?? '#REF!')
}

export function shownRef(ref: Ref, own: string, places: Places): string {
  const at = places.extent(ref, own)
  if (!at) return '#REF!'
  const corner = (c: Corner, col: number, row: number) => (c.col ? (c.colFixed ? '$' : '') + columnName(col) : '') + (c.row ? (c.rowFixed ? '$' : '') + (row + 1) : '')
  const sheet = ref.sheet === undefined ? '' : sheetPrefix(places.sheetName(ref.sheet) ?? '')
  return sheet + corner(ref.from, at.col0, at.row0) + (ref.to ? `:${corner(ref.to, at.col1, at.row1)}` : '')
}

// A kept formula with each ref written anew
export function rewrite(kept: string, ref: (r: Ref) => string, table?: (t: { table: string; col?: string; row?: string }) => string): string {
  if (!kept.includes('{')) return kept
  return tokens(kept)
    .map((k) => {
      if (k.t !== 'kept') return k.text
      const r = readKept(k.text)
      if (!r) return '#REF!'
      return 'table' in r ? (table ? table(r) : k.text) : ref(r)
    })
    .join('')
}

// A kept formula copied so many columns and rows away: what is not fixed
// with $ moves as far; what falls off the sheet is #REF!
export function moved(kept: string, own: string, cols: number, rows: number, places: Places, target = own): string {
  if (cols === 0 && rows === 0 && own === target) return kept
  return rewrite(kept, (ref) => {
    const at = places.extent(ref, own)
    if (!at) return '#REF!'
    const sheet = ref.sheet ?? target
    const corner = (c: Corner, col: number, row: number): Corner | undefined => {
      const x = c.col === undefined ? undefined : places.colId(sheet, c.colFixed ? col : col + cols)
      const y = c.row === undefined ? undefined : places.rowId(sheet, c.rowFixed ? row : row + rows)
      return (c.col && !x) || (c.row && !y) ? undefined : { ...c, ...(x ? { col: x } : {}), ...(y ? { row: y } : {}) }
    }
    const from = corner(ref.from, at.col0, at.row0)
    const to = ref.to && corner(ref.to, at.col1, at.row1)
    return !from || (ref.to && !to) ? '#REF!' : writeKept({ ...ref, from, ...(to ? { to } : {}) })
  })
}

const bad = (why: string): Node => ({ t: 'value', v: new CellError('#ERROR!', why) })

const binding: Record<string, number> = { '=': 1, '<>': 1, '<': 1, '>': 1, '<=': 1, '>=': 1, '&': 2, '+': 3, '-': 3, '*': 4, '/': 4, '^': 5 }

class Unreadable extends Error {}

// Reads a kept formula. One that cannot be read gives #ERROR! with why.
export function parse(kept: string): Node {
  if (kept.length > maxLength * 4) return bad('this formula is too long')
  const all = tokens(kept).filter((k) => k.t !== 'space')
  let i = 0
  let depth = 0

  const operand = (): Node => {
    if (++depth > maxDepth) throw new Unreadable('this formula has too many brackets inside one another')
    try {
      const k = all[i++]
      if (!k) throw new Unreadable('this formula stops short')
      if (k.t === 'op' && (k.text === '-' || k.text === '+')) return { t: k.text === '-' ? 'minus' : 'plus', a: operand() }
      return after(simple(k))
    } finally {
      depth--
    }
  }
  const after = (a: Node): Node => {
    while (all[i]?.t === 'op' && all[i].text === '%') {
      i++
      a = { t: 'percent', a }
    }
    return a
  }
  const simple = (k: Token): Node => {
    switch (k.t) {
      case 'number':
        return { t: 'value', v: Number(k.text) }
      case 'string':
        return { t: 'value', v: k.text.slice(1, -1).replaceAll('""', '"') }
      case 'error':
        return { t: 'value', v: new CellError(k.text as ErrorCode, k.text === '#REF!' ? 'a cell this formula used is gone' : '') }
      case 'kept': {
        const r = readKept(k.text)
        if (!r) return { t: 'value', v: new CellError('#REF!') }
        return 'table' in r ? { t: 'table', ...r } : { t: 'ref', ref: r }
      }
      case 'open': {
        const inside = expression(0)
        if (all[i]?.t !== 'close') throw new Unreadable('a bracket is not closed')
        i++
        return inside
      }
      case 'name': {
        const name = k.text.toUpperCase()
        if (all[i]?.t !== 'open') {
          if (name === 'TRUE' || name === 'FALSE') return { t: 'value', v: name === 'TRUE' }
          return { t: 'value', v: new CellError('#NAME?', `there is nothing called ${k.text}`) }
        }
        i++
        const args: (Node | null)[] = []
        if (all[i]?.t === 'close') {
          i++
          return { t: 'call', name, args }
        }
        for (;;) {
          args.push(all[i]?.t === 'comma' || all[i]?.t === 'close' ? null : expression(0))
          const next = all[i++]
          if (next?.t === 'close') return { t: 'call', name, args }
          if (next?.t !== 'comma') throw new Unreadable(`${name} is not closed, or a comma is missing in it`)
        }
      }
      case 'table':
      case 'ref':
        return { t: 'value', v: new CellError('#REF!', `there is no ${k.text}`) }
      default:
        throw new Unreadable(`“${k.text}” was not expected here`)
    }
  }
  const expression = (least: number): Node => {
    let a = operand()
    for (;;) {
      const k = all[i]
      const power = k?.t === 'op' ? binding[k.text] : undefined
      if (power === undefined || power <= least) return a
      i++
      a = { t: 'op', op: k.text, a, b: expression(power) }
    }
  }

  try {
    const node = expression(0)
    if (i < all.length) throw new Unreadable(`“${all[i].text}” was not expected here`)
    return node
  } catch (e) {
    if (e instanceof Unreadable) return bad(e.message)
    throw e
  }
}

// The refs a formula reads, and the functions it calls
export function reads(node: Node): { refs: Ref[]; tables: string[]; names: Set<string> } {
  const refs: Ref[] = []
  const tables: string[] = []
  const names = new Set<string>()
  const todo: Node[] = [node]
  for (let n = todo.pop(); n; n = todo.pop()) {
    if (n.t === 'ref') refs.push(n.ref)
    else if (n.t === 'table') tables.push(n.table)
    else if (n.t === 'op') todo.push(n.a, n.b)
    else if (n.t === 'call') {
      names.add(n.name)
      for (const a of n.args) if (a) todo.push(a)
    } else if (n.t !== 'value') todo.push(n.a)
  }
  return { refs, tables, names }
}
