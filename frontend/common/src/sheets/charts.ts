// Charts in a sheet (forge 80b-2): which cells one shows, where it lies and
// what it draws. The workbook keeps only that, by the ids of the rows and
// columns, never a figure: a chart is read from its cells whenever it is
// drawn, so it follows them, and a linked table's figures stay its app's.
//
// Two entries of the sheet's extras are one chart: <id> says what it shows,
// and <id>/at where it lies, so that one person moving it and another
// changing it do not undo each other.

import { formatValue, otherKey } from '../components/charts/chartData.ts'
import { maxSeries as drawn } from '../components/charts/palette.ts'
import type { Axis } from './axis.ts'
import type { CellId } from './engine.ts'
import { isDatePattern, show } from './format.ts'
import { keep, readKept, shownRef, writeKept, type Extent, type Ref } from './formula.ts'
import { display, trimmed, type Reach } from './clip.ts'
import { newId, type Workbook } from './workbook.ts'

export const chartKinds = ['bar', 'stackedBar', 'line', 'area', 'pie'] as const
export type ChartKind = (typeof chartKinds)[number]

export interface SheetChart {
  id: string
  kind: ChartKind
  of: string // its cells, as a formula keeps them
  title?: string // else what is guessed from its names
  firstRow: boolean // the first row is names
  firstCol: boolean
  by: 'cols' | 'rows' // each column is a series, or each row
}

export interface Box {
  x: number
  y: number
  w: number
  h: number
}

interface Place {
  col: string // the cell its corner is in, and how far in
  row: string
  dx: number
  dy: number
  w: number
  h: number
}

type Axes = { rows: Axis; cols: Axis }

export const chartSize = { w: 480, h: 300, minW: 200, minH: 140 }
const maxPoints = 500 // more would be thinner than a pixel each
const maxSeries = 200 // the drawing folds the smallest into one

export function chartOf(id: string, e: Record<string, unknown> | undefined): SheetChart | undefined {
  if (!e || typeof e.of !== 'string' || !chartKinds.includes(e.chart as ChartKind)) return undefined
  return {
    id, kind: e.chart as ChartKind, of: e.of, firstRow: e.firstRow === true, firstCol: e.firstCol === true, by: e.by === 'rows' ? 'rows' : 'cols',
    ...(typeof e.title === 'string' && e.title ? { title: e.title } : {}),
  }
}

export function chartsOf(w: Workbook, sheet: string): SheetChart[] {
  return w.extras(sheet).map(([id, e]) => chartOf(id, e)).filter((c) => c !== undefined)
}

const refOf = (text: string): Ref | undefined => {
  const ref = readKept(text)
  return ref && !('table' in ref) ? ref : undefined
}

// Where its cells stand now; undefined when they are gone
export function chartCells(w: Workbook, sheet: string, chart: SheetChart): Extent | undefined {
  const ref = refOf(chart.of)
  return ref && w.extent(ref, sheet)
}

// Its cells as a person writes them, and what they wrote as it is kept
export function cellsText(w: Workbook, sheet: string, chart: SheetChart): string {
  const ref = refOf(chart.of)
  return ref ? shownRef(ref, sheet, w) : ''
}

export function cellsFrom(w: Workbook, sheet: string, text: string): string | undefined {
  const kept = keep(text.trim(), sheet, w)
  const ref = refOf(kept)
  return ref && w.extent(ref, sheet) ? kept : undefined
}

function keptOf(w: Workbook, e: Extent, how: Reach, own: string): string {
  const l = w.layout(e.sheet)!
  const corner = (c: number, r: number) => ({ ...(how === 'rows' ? {} : { col: l.cols[c] }), ...(how === 'cols' ? {} : { row: l.rows[r] }) })
  return writeKept({ ...(e.sheet === own ? {} : { sheet: e.sheet }), from: corner(e.col0, e.row0), to: corner(e.col1, e.row1) })
}

// The block of filled cells round one, without the line that adds it up
export function around(w: Workbook, at: Extent): Extent {
  const l = w.layout(at.sheet)!
  const has = (c: number, r: number) => {
    const v = w.value({ sheet: at.sheet, col: l.cols[c], row: l.rows[r] })
    return v !== null && v !== ''
  }
  const some = (n0: number, n1: number, f: (n: number) => boolean) => {
    for (let n = n0; n <= n1; n++) if (f(n)) return true
    return false
  }
  const e = { ...at }
  for (let grown = true; grown; ) {
    grown = false
    const [r0, r1, c0, c1] = [Math.max(0, e.row0 - 1), Math.min(l.rows.length - 1, e.row1 + 1), Math.max(0, e.col0 - 1), Math.min(l.cols.length - 1, e.col1 + 1)]
    if (e.row0 > 0 && some(c0, c1, (c) => has(c, r0))) [e.row0, grown] = [r0, true]
    if (e.row1 < r1 && e.row1 - e.row0 < 5000 && some(c0, c1, (c) => has(c, r1))) [e.row1, grown] = [r1, true]
    if (e.col0 > 0 && some(r0, r1, (r) => has(c0, r))) [e.col0, grown] = [c0, true]
    if (e.col1 < c1 && some(r0, r1, (r) => has(c1, r))) [e.col1, grown] = [c1, true]
  }
  // it was one empty cell beside others
  const empty = (r0: number, r1: number, c0: number, c1: number) => !some(r0, r1, (r) => some(c0, c1, (c) => has(c, r)))
  while (e.row0 < e.row1 && empty(e.row0, e.row0, e.col0, e.col1)) e.row0++
  while (e.row1 > e.row0 && empty(e.row1, e.row1, e.col0, e.col1)) e.row1--
  while (e.col0 < e.col1 && empty(e.row0, e.row1, e.col0, e.col0)) e.col0++
  while (e.col1 > e.col0 && empty(e.row0, e.row1, e.col1, e.col1)) e.col1--
  const first = (r: number) => w.value({ sheet: e.sheet, col: l.cols[e.col0], row: l.rows[r] })
  if (e.row1 - e.row0 > 1 && isTotal(first(e.row1)) && !w.linked?.state({ sheet: e.sheet, col: l.cols[e.col0], row: l.rows[e.row1] })) e.row1--
  return e
}

// Without the shares that stand after amounts: a percent drawn on an axis of
// amounts is a flat line at nothing
function alike(w: Workbook, e: Extent): Extent {
  if (guess(w, e).by !== 'cols') return e
  const l = w.layout(e.sheet)!
  const share = (c: number) => {
    let [shares, amounts] = [0, 0]
    for (let r = e.row0; r <= Math.min(e.row1, e.row0 + 100); r++) {
      const id = { sheet: e.sheet, col: l.cols[c], row: l.rows[r] }
      const n = w.look(id).n
      if (typeof w.value(id) !== 'number' || isDatePattern(n)) continue
      if (n?.includes('%')) shares++
      else amounts++
    }
    return shares > amounts ? true : amounts ? false : undefined
  }
  let to = e.col1
  while (to > e.col0 && share(to)) to--
  for (let c = e.col0; c <= to; c++) if (share(c) === false) return { ...e, col1: to }
  return e
}

const isTotal = (v: unknown) => typeof v === 'string' && /^(grand )?totals?:?$/i.test(v.trim())

// A block that ends at a linked table's last line reaches on to what stands
// under its lines, so that a line the app adds is in the chart
function withNewLines(w: Workbook, e: Extent): Extent {
  const l = w.layout(e.sheet)!
  const kind = (r: number) => {
    const s = r < l.rows.length ? w.linked?.state({ sheet: e.sheet, col: l.cols[e.col0], row: l.rows[r] }) : undefined
    return s && { table: s.table, row: s.row }
  }
  const last = kind(e.row1)
  if (last?.row !== 'line') return e
  let to = e.row1
  for (let k = kind(to + 1); k && k.table === last.table && k.row !== 'line' && k.row; k = kind(to + 1)) to++
  return kind(to + 1)?.table === last.table ? e : { ...e, row1: to }
}

// What a chart of these cells is, as far as can be told from them
export function guess(w: Workbook, e: Extent): Pick<SheetChart, 'kind' | 'firstRow' | 'firstCol' | 'by'> {
  e = trimmed(w, e)
  const l = w.layout(e.sheet)!
  const at = (c: number, r: number): CellId => ({ sheet: e.sheet, col: l.cols[c], row: l.rows[r] })
  // an amount, and not a date, which is a name
  const amount = (c: number, r: number) => typeof w.value(at(c, r)) === 'number' && !isDatePattern(w.look(at(c, r)).n)
  const empty = (c: number, r: number) => [null, ''].includes(w.value(at(c, r)) as null | '')
  const [rows, cols] = [e.row1 - e.row0 + 1, e.col1 - e.col0 + 1]
  const corner = rows > 1 && cols > 1 && empty(e.col0, e.row0)
  // a look at the first hundred tells
  const [r1, c1] = [Math.min(e.row1, e.row0 + 100), Math.min(e.col1, e.col0 + 100)]
  const names = (n0: number, n1: number, is: (n: number) => boolean, none: (n: number) => boolean) => {
    let [amounts, others] = [0, 0]
    for (let n = n0; n <= n1; n++) {
      if (is(n)) amounts++
      else if (!none(n)) others++
    }
    return others > 0 && others >= amounts
  }
  const firstCol = cols > 1 && (corner || names(e.row0 + (rows > 1 ? 1 : 0), r1, (r) => amount(e.col0, r), (r) => empty(e.col0, r)))
  const firstRow = rows > 1 && (corner || names(e.col0 + (firstCol ? 1 : 0), c1, (c) => amount(c, e.row0), (c) => empty(c, e.row0)))
  const [points, series] = [rows - (firstRow ? 1 : 0), cols - (firstCol ? 1 : 0)]
  const by = series <= points ? 'cols' : 'rows'
  // over days or months a line, else bars
  let [dates, seen] = [0, 0]
  const see = (id: CellId) => {
    if (w.value(id) === null) return
    seen++
    if (typeof w.value(id) === 'number' && isDatePattern(w.look(id).n)) dates++
  }
  if (by === 'cols' && firstCol) for (let r = e.row0 + (firstRow ? 1 : 0); r <= r1; r++) see(at(e.col0, r))
  if (by === 'rows' && firstRow) for (let c = e.col0 + (firstCol ? 1 : 0); c <= c1; c++) see(at(c, e.row0))
  return { kind: dates > 2 && dates === seen ? 'line' : 'bar', firstRow, firstCol, by }
}

// Puts one in over the sheet, in the first place beside or under its cells
// that no other chart has
export function putChart(w: Workbook, sheet: string, cells: Extent, how: Reach, axes: Axes, view: { width: number }): string {
  const one = cells.col0 === cells.col1 && cells.row0 === cells.row1
  const block = one ? around(w, cells) : cells
  const e = one ? alike(w, block) : cells
  const of = keptOf(w, how === 'cells' ? withNewLines(w, e) : e, how, sheet)
  const seen = trimmed(w, block)
  const { rows, cols } = axes
  const [width, h] = [Math.max(chartSize.minW, Math.min(chartSize.w, view.width - 24)), chartSize.h]
  const right = cols.starts[seen.col1 + 1] + 16
  const beside = right + width <= Math.max(view.width, cols.starts[seen.col0] + view.width)
  const box: Box = beside ? { x: right, y: rows.starts[seen.row0] + 8, w: width, h } : { x: cols.starts[seen.col0] + 8, y: rows.starts[Math.min(seen.row1 + 2, rows.starts.length - 1)] + 8, w: width, h } // a line of totals fits between
  const others = chartsOf(w, sheet).map((c) => boxOf(w, sheet, c.id, axes))
  for (let hit = true; hit; ) {
    const o = others.find((b) => box.x < b.x + b.w && b.x < box.x + box.w && box.y < b.y + b.h && b.y < box.y + box.h)
    hit = !!o
    if (o) box.y = o.y + o.h + 16
  }
  const id = newId()
  const g = guess(w, e)
  w.change(() => {
    w.setExtra(sheet, id, { chart: g.kind, of, firstRow: g.firstRow, firstCol: g.firstCol, by: g.by })
    w.setExtra(sheet, `${id}/at`, placeOf(w, sheet, within(box, axes), axes) as unknown as Record<string, unknown>)
  })
  return id
}

export function changeChart(w: Workbook, sheet: string, id: string, patch: Partial<Omit<SheetChart, 'id'>>) {
  const now = chartOf(id, w.extra(sheet, id))
  if (!now) return
  const { kind, title, ...rest } = { ...now, ...patch, id: undefined }
  delete rest.id
  w.setExtra(sheet, id, { chart: kind, ...rest, ...(title?.trim() ? { title: title.trim().slice(0, 200) } : {}) })
}

export function removeChart(w: Workbook, sheet: string, id: string) {
  w.change(() => {
    w.setExtra(sheet, id, undefined)
    w.setExtra(sheet, `${id}/at`, undefined)
  })
}

// Keeps one on the sheet
export function within(b: Box, { rows, cols }: Axes): Box {
  const w = Math.max(chartSize.minW, Math.min(b.w, 4000))
  const h = Math.max(chartSize.minH, Math.min(b.h, 4000))
  return { x: Math.max(0, Math.min(b.x, cols.total - w)), y: Math.max(0, Math.min(b.y, rows.total - h)), w, h }
}

function placeOf(w: Workbook, sheet: string, b: Box, { rows, cols }: Axes): Place {
  const [c, r] = [cols.at(b.x), rows.at(b.y)]
  return { col: w.colId(sheet, c)!, row: w.rowId(sheet, r)!, dx: Math.round(b.x - cols.starts[c]), dy: Math.round(b.y - rows.starts[r]), w: Math.round(b.w), h: Math.round(b.h) }
}

export function moveChart(w: Workbook, sheet: string, id: string, b: Box, axes: Axes) {
  if (w.extra(sheet, id)) w.setExtra(sheet, `${id}/at`, placeOf(w, sheet, within(b, axes), axes) as unknown as Record<string, unknown>)
}

// Where it lies on the sheet, in pixels from the first cell. It moves with
// the cell its corner is in; when that is taken out, it stays at its place.
export function boxOf(w: Workbook, sheet: string, id: string, { rows, cols }: Axes): Box {
  const p = (w.extra(sheet, `${id}/at`) ?? {}) as Partial<Place>
  const n = (v: unknown, or: number) => (typeof v === 'number' && Number.isFinite(v) ? v : or)
  const one = (a: Axis, kind: 'rows' | 'cols', lane: unknown, d: unknown) => {
    const at = typeof lane === 'string' ? w.near(sheet, kind, lane) : undefined
    if (!at) return 0
    return a.starts[at.i] + (at.here ? Math.max(0, Math.min(n(d, 0), a.size(at.i))) : 0)
  }
  return { x: one(cols, 'cols', p.col, p.dx), y: one(rows, 'rows', p.row, p.dy), w: Math.max(chartSize.minW, Math.min(n(p.w, chartSize.w), 4000)), h: Math.max(chartSize.minH, Math.min(n(p.h, chartSize.h), 4000)) }
}

export interface ChartSeries {
  label: string
  values: (number | null)[] // null: nothing there, or no number
  format?: string // the first number's
}

export interface ChartFigures {
  names: string[] // of the points
  series: ChartSeries[]
  title: string // its own, or the only series' name
  left: number // points there was no room for
}

// What it draws, read from its cells; undefined when they are gone. Hidden
// rows and columns are left out, as are empty ones, and of a linked table
// the lines that add up the others.
export function figures(w: Workbook, sheet: string, chart: SheetChart): ChartFigures | undefined {
  const cells = chartCells(w, sheet, chart)
  if (!cells) return undefined
  const e = trimmed(w, cells)
  const l = w.layout(e.sheet)!
  const lanes = (kind: 'rows' | 'cols', from: number, to: number) => {
    const out: string[] = []
    for (let i = from; i <= to; i++) if (!w.lane(e.sheet, kind, l[kind][i]).hidden) out.push(l[kind][i])
    return out
  }
  let rows = lanes('rows', e.row0 + (chart.firstRow ? 1 : 0), e.row1)
  const cols = lanes('cols', e.col0 + (chart.firstCol ? 1 : 0), e.col1)
  const [top, side] = [l.rows[e.row0], l.cols[e.col0]]
  if (w.linked?.has(e.sheet)) {
    const kinds = rows.map((row) => {
      for (const col of [side, ...cols]) {
        const s = w.linked!.state({ sheet: e.sheet, col, row })
        if (s) return s.head ? 'head' : s.row
      }
      return undefined
    })
    if (kinds.includes('line')) rows = rows.filter((_, i) => kinds[i] === 'line' || kinds[i] === undefined)
  }
  const down = chart.by === 'cols'
  const at = (point: string, series: string): CellId => (down ? { sheet: e.sheet, col: series, row: point } : { sheet: e.sheet, col: point, row: series })
  const said = (id: CellId) => display(w, id).trim()
  const nameOf = (lane: string, isRow: boolean): string => {
    if (isRow ? chart.firstCol : chart.firstRow) return said(isRow ? { sheet: e.sheet, col: side, row: lane } : { sheet: e.sheet, col: lane, row: top })
    return ''
  }
  const number = (id: CellId): number | null => {
    const v = w.value(id)
    return typeof v === 'number' && Number.isFinite(v) ? v : null
  }
  let points = down ? rows : cols
  const lines = (down ? cols : rows).slice(0, maxSeries)
  points = points.filter((p) => nameOf(p, down) || lines.some((s) => number(at(p, s)) !== null))
  const left = Math.max(0, points.length - maxPoints)
  points = points.slice(0, maxPoints)
  const series = lines.map((s): ChartSeries => {
    const values = points.map((p) => number(at(p, s)))
    const first = values.findIndex((v) => v !== null)
    const format = first < 0 ? undefined : w.look(at(points[first], s)).n
    return { label: nameOf(s, !down), values, ...(format ? { format } : {}) }
  }).filter((s) => s.values.some((v) => v !== null))
  series.forEach((s, i) => (s.label ||= series.length > 1 ? `Series ${i + 1}` : ''))
  return { names: points.map((p, i) => nameOf(p, down) || String(i + 1)), series, title: chart.title ?? (series.length === 1 ? series[0].label : ''), left }
}

export interface ChartDrawing {
  series: { key: string; label: string; other?: boolean; format?: string }[]
  data: Record<string, string | number | null>[] // a row per point, with s0, s1…
  slices: { x: string; y: number; other?: boolean }[]
  below: number // slices left out of a pie, since they are not above 0
}

// The figures as they are drawn. A point is known by its place, since two
// may have one name. The smallest of too many series, and of too many slices, are one.
export function drawingOf(f: ChartFigures, kind: ChartKind): ChartDrawing {
  if (kind === 'pie') {
    // a whole and its parts: of one series, the first
    const all = (f.series[0]?.values ?? []).map((y, i) => ({ x: String(i), y: y ?? 0 }))
    const some = all.filter((s) => s.y > 0)
    const [kept, rest] = largest(some, (s) => s.y)
    return {
      series: f.series.slice(0, 1).map((s, i) => ({ key: String(i), label: s.label, format: s.format })), data: [], below: all.filter((s) => s.y < 0).length,
      slices: rest.length ? [...kept, { x: otherKey, y: rest.reduce((a, s) => a + s.y, 0), other: true }] : kept,
    }
  }
  const [kept, rest] = largest(f.series.map((s, i) => ({ ...s, key: String(i) })), (s) => s.values.reduce<number>((a, v) => a + Math.abs(v ?? 0), 0))
  const series = kept.map(({ key, label, format }): ChartDrawing['series'][number] => ({ key, label, format }))
  if (rest.length) series.push({ key: otherKey, label: 'Other', other: true, format: rest[0].format })
  const data = f.names.map((_, i) => {
    const row: Record<string, string | number | null> = { x: String(i) }
    kept.forEach((s, n) => (row[`s${n}`] = s.values[i]))
    if (rest.length) {
      const there = rest.map((s) => s.values[i]).filter((v) => v !== null)
      row[`s${kept.length}`] = there.length ? there.reduce((a, v) => a + v, 0) : null
    }
    return row
  })
  return { series, data, slices: [], below: 0 }
}

// The largest there are colours for, in their order, and the others
function largest<T>(all: T[], size: (x: T) => number): [T[], T[]] {
  if (all.length <= drawn + 1) return [all, []]
  const keep = new Set([...all].sort((a, b) => size(b) - size(a)).slice(0, drawn))
  return [all.filter((x) => keep.has(x)), all.filter((x) => !keep.has(x))]
}

// A figure as its cells show it; on the axis without the cents of whole ones
export function chartNumber(v: number, format: string | undefined, axis = false): string {
  if (!format || /^(general|@)$/i.test(format)) return formatValue(v)
  return show(v, axis && Number.isInteger(v) ? format.replace(/\.[0#]+/g, '') : format).text.trim()
}
