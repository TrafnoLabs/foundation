// Where the lines of a workbook's text are in it. The server gives search
// and the chat a workbook as text (backend features/text/sheet, Markdown),
// and a citation names lines of that; this counts them as it does.

import type { Extent } from './formula.ts'
import type { Workbook } from './workbook.ts'

// The rows that lines from…to (from 1) tell of, on the first sheet they
// touch; its first cell when they only name it
export function placeOfLines(w: Workbook, from: number, to = from): Extent | undefined {
  let line = 0
  for (const s of w.sheets()) {
    if (line > 0) line++ // the empty line between two sheets
    const heading = ++line
    const l = w.layout(s.id)!
    const rows = new Set<number>()
    let last = -1
    for (const [col, cells] of w.columns(s.id)) {
      const c = l.colAt.get(col)
      if (c === undefined) continue
      for (const row of cells.keys()) {
        const r = l.rowAt.get(row)
        if (r === undefined || w.engine.isPrivate(s.id, col, row)) continue
        const v = w.value({ sheet: s.id, col, row })
        if (v === null || (typeof v === 'string' && v.trim() === '')) continue
        rows.add(r)
        last = Math.max(last, c)
      }
    }
    if (rows.size) line += 3 // an empty line, the letters and the rule under them
    const hit: number[] = []
    for (const r of [...rows].sort((a, b) => a - b)) if (++line >= from && line <= to) hit.push(r)
    if (hit.length) return { sheet: s.id, col0: 0, col1: last, row0: hit[0], row1: hit.at(-1)! }
    if (line >= from && to >= heading) return { sheet: s.id, col0: 0, col1: 0, row0: 0, row1: 0 }
  }
  return undefined
}
