// What the tests of a workbook share: chance that can be repeated, and
// everything that can be done to one
import * as Y from 'yjs'
import { cellName } from './address.ts'
import { Workbook } from './workbook.ts'

export function chance(seed: number) {
  const next = () => {
    seed = (seed + 0x6d2b79f5) | 0
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
  return { next, below: (n: number) => Math.floor(next() * n), pick: <T,>(l: readonly T[]): T => l[Math.floor(next() * l.length)] }
}
export type Chance = ReturnType<typeof chance>

export function small(rows = 12, cols = 6): Workbook {
  const w = new Workbook()
  w.addSheet('One', 0, { rows, cols })
  w.addSheet('Two', 1, { rows, cols })
  w.undo.clear()
  return w
}

export function randomFormula(w: Workbook, c: Chance, sheet: string): string {
  const [cols, rows] = [w.colCount(sheet), w.rowCount(sheet)]
  const cell = () => cellName(c.below(cols), c.below(rows))
  const other = c.below(5) === 0 ? "Two!" : ''
  return c.pick([
    () => `=${other}${cell()}+1`,
    () => `=SUM(${other}${cell()}:${cell()})`,
    () => `=IF(${cell()}>3,${cell()},${cell()}&"x")`,
    () => `=COUNTA(${cell()}:${cell()})*${cell()}`,
    () => `=IFERROR(${cell()}/${cell()},-1)`,
    () => `=ROW()+COLUMN(${cell()})`,
  ])()
}

// One thing somebody might do
export function act(w: Workbook, c: Chance) {
  const sheet = c.pick(w.sheets()).id
  const at = () => ({ sheet, col: w.colId(sheet, c.below(w.colCount(sheet)))!, row: w.rowId(sheet, c.below(w.rowCount(sheet)))! })
  const kind = c.pick(['rows', 'cols'] as const)
  const ids = w.layout(sheet)![kind]
  const n = c.below(20)
  if (n < 7) w.type(at(), String(c.below(100)))
  else if (n < 12) w.type(at(), randomFormula(w, c, sheet))
  else if (n < 13) w.type(at(), '')
  else if (n < 15) w.insert(sheet, kind, c.below(ids.length + 1), 1 + c.below(3))
  else if (n < 16 && ids.length > 3) w.remove(sheet, kind, [c.pick(ids)])
  else if (n < 17) w.move(sheet, kind, [c.pick(ids), c.pick(ids)], c.below(ids.length + 1))
  else if (n < 18) w.setLook([at()], c.pick([{ b: true }, { n: '0.00' }, { b: undefined }]))
  else if (n < 19) c.pick([() => w.undo.undo(), () => w.undo.redo()])()
  else if (c.below(4) === 0) w.renameSheet(sheet, c.pick(['Costs', 'One', "It's", 'Two']))
}

export function join(books: Workbook[]) {
  for (const a of books) for (const b of books) if (a !== b) Y.applyUpdate(b.doc, Y.encodeStateAsUpdate(a.doc, Y.encodeStateVector(b.doc)), 'remote')
}
