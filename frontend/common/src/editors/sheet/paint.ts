// Draws the part of a sheet that is on the screen. Only what is seen is
// drawn, so a sheet of a hundred thousand rows costs what a small one does.

import type { Theme } from '@mui/material'
import { columnName } from '../../sheets/address.ts'
import type { Axis } from '../../sheets/axis.ts'
import type { SheetController } from '../../sheets/controller.ts'
import type { CellId } from '../../sheets/engine.ts'
import { show } from '../../sheets/format.ts'
import type { Extent } from '../../sheets/formula.ts'
import { isError, type Value } from '../../sheets/values.ts'
import type { Look } from '../../sheets/workbook.ts'
import { alphaOf, isHex, mix, readable, textOn } from '../../theme/color.ts'

export const headHeight = 24
export const headWidth = (rows: number) => 30 + 8 * Math.max(2, String(rows).length)
const pad = 5
const lineHeight = 18

// Where somebody else is
export interface PeerPlace {
  name: string
  colour: string
  range: Extent
  active: { c: number; r: number }
  text?: string // what they are typing
}

export interface Colours {
  paper: string
  text: string
  dim: string
  line: string
  head: string
  headOn: string
  accent: string
  proposed: string // under what somebody proposes
  proposedMark: string
  error: string
  series: string[] // for the cells a formula names
  family: string
}

export function coloursOf(theme: Theme): Colours {
  const p = theme.palette
  const paper = isHex(p.background.paper) ? p.background.paper : p.mode === 'dark' ? '#1e1e1e' : '#ffffff'
  const ink = p.mode === 'dark' ? '#ffffff' : '#000000'
  const accent = isHex(p.primary.main) ? p.primary.main : '#1a73e8'
  const wanted = [accent, '#d93025', '#9334e6', '#188038', '#e37400', '#00838f', '#c2185b']
  return {
    paper, accent, text: p.text.primary, dim: p.text.secondary,
    line: mix(paper, ink, p.mode === 'dark' ? 0.16 : 0.13), head: mix(paper, ink, 0.05), headOn: mix(paper, accent, 0.28), proposed: mix(paper, p.success.main, 0.2), proposedMark: p.success.main,
    error: p.error.main, series: wanted.map((c) => readable(c, [paper], 3) ?? c), family: String(theme.typography.fontFamily),
  }
}

export interface Shown {
  text: string
  look: Look
  colour?: string
  align: 'left' | 'center' | 'right'
  number: boolean
  error: boolean
  value?: Value // when it is not what the cell holds
  // Of a linked table's cell
  head?: boolean // the names of its columns
  dim?: 'waiting' | 'hint' | 'message'
  mark?: 'changed' | 'note' | 'refused'
  proposed?: 'new' | 'emptied' | 'old' // somebody proposes another content (80b-3): old, when the cell was changed since
}

const named: Record<string, string> = { red: '#d93025', blue: '#1a73e8', green: '#188038', black: '#000000', white: '#ffffff', yellow: '#b58900', cyan: '#00838f', magenta: '#c2185b' }

export function shownCell(c: SheetController, at: CellId): Shown {
  const look = c.w.look(at)
  const linked = c.w.linked?.state(at)
  const v = c.w.value(at)
  const { text, colour } = show(v, look.n)
  const number = typeof v === 'number'
  const error = isError(v)
  const shown: Shown = { text, look, number, error, colour: colour && named[colour], align: look.al ?? (number ? 'right' : typeof v === 'boolean' || error ? 'center' : 'left') }
  if (!linked) return shown
  // a table that cannot be read says so once, not in each of its cells
  if (linked.message !== undefined || (error && !linked.row)) return { ...shown, text: linked.message ?? '', error: false, align: 'left', dim: 'message' }
  if (linked.head) shown.head = true
  if (linked.waiting || linked.needs) shown.dim = 'waiting'
  if (linked.refused) shown.mark = 'refused'
  else if (linked.kind === 'changed') shown.mark = 'changed'
  else if (linked.note) shown.mark = 'note'
  if (linked.row === 'new' && linked.first && v === null && !linked.needs && !c.readOnly) return { ...shown, text: 'Add a line…', dim: 'hint', align: 'left' }
  return shown
}

// As the grid shows it: what is proposed for a cell stands in it, marked,
// until somebody takes or leaves it
export function cellWithProposal(c: SheetController, at: CellId): Shown {
  const now = shownCell(c, at)
  const p = c.proposal(at)
  if (!p) return now
  if (!p.fresh) return { ...now, proposed: 'old' }
  if (p.to === undefined) return { ...now, look: { ...now.look, s: true }, proposed: 'emptied' }
  const v = c.comesTo(at)
  const look = p.n ? { ...now.look, n: p.n } : now.look
  const { text, colour } = show(v, look.n)
  const [number, error] = [typeof v === 'number', isError(v)]
  return { text, look, number, error, colour: colour && named[colour], align: look.al ?? (number ? 'right' : typeof v === 'boolean' || error ? 'center' : 'left'), value: v, proposed: 'new' }
}

export const fontOf = (look: Look, colours: { family: string }) => `${look.i ? 'italic ' : ''}${look.b ? '700 ' : '400 '}13px ${colours.family}`

const widths = new Map<string, number>()
export function widthOf(ctx: CanvasRenderingContext2D, text: string): number {
  const key = `${ctx.font}|${text}`
  let w = widths.get(key)
  if (w === undefined) {
    if (widths.size > 20_000) widths.clear()
    widths.set(key, (w = ctx.measureText(text).width))
  }
  return w
}

// Text broken into lines so wide
export function wrap(ctx: CanvasRenderingContext2D, text: string, width: number): string[] {
  const out: string[] = []
  for (const line of text.split('\n')) {
    let now = ''
    for (const word of line.split(/(?<=\s)/)) {
      if (now && widthOf(ctx, (now + word).trimEnd()) > width) {
        out.push(now.trimEnd())
        now = ''
      }
      now += word
      // a word wider than the cell is cut where it ends
      while (widthOf(ctx, now.trimEnd()) > width && now.length > 1) {
        let n = now.length - 1
        while (n > 1 && widthOf(ctx, now.slice(0, n)) > width) n--
        out.push(now.slice(0, n))
        now = now.slice(n)
      }
    }
    out.push(now.trimEnd())
  }
  return out
}

export interface Scene {
  c: SheetController
  colours: Colours
  width: number
  height: number
  scrollX: number
  scrollY: number
  peers: PeerPlace[]
  cell(at: CellId): Shown
  // While something is dragged
  filling?: Extent
  drop?: { kind: 'rows' | 'cols'; at: number }
  sizing?: { kind: 'rows' | 'cols'; at: number } // pixels of the screen
  dash: number // of the marching line
  focused: boolean
}

interface Pane {
  cols: [number, number]
  rows: [number, number]
  x: number
  y: number
  w: number
  h: number
}

export function paint(ctx: CanvasRenderingContext2D, s: Scene) {
  const { c, colours } = s
  const { rows, cols } = c.axes()
  const hw = headWidth(rows.count)
  ctx.fillStyle = colours.head
  ctx.fillRect(0, 0, s.width, s.height)
  if (!rows.count || !cols.count) return
  const [vw, vh] = [s.width - hw, s.height - headHeight]
  const [fw, fh] = [Math.min(cols.frozenSize, vw), Math.min(rows.frozenSize, vh)]
  const seenCols = cols.seen(s.scrollX, vw)
  const seenRows = rows.seen(s.scrollY, vh)
  const panes: Pane[] = []
  const rest: Pane = { cols: seenCols, rows: seenRows, x: hw + fw, y: headHeight + fh, w: vw - fw, h: vh - fh }
  panes.push(rest)
  if (rows.frozen) panes.push({ ...rest, rows: [0, rows.frozen - 1], y: headHeight, h: fh })
  if (cols.frozen) panes.push({ ...rest, cols: [0, cols.frozen - 1], x: hw, w: fw })
  if (rows.frozen && cols.frozen) panes.push({ cols: [0, cols.frozen - 1], rows: [0, rows.frozen - 1], x: hw, y: headHeight, w: fw, h: fh })
  const X = (i: number) => hw + (i === cols.count ? cols.total - (cols.count > cols.frozen ? s.scrollX : 0) : cols.place(i, s.scrollX))
  const Y = (i: number) => headHeight + (i === rows.count ? rows.total - (rows.count > rows.frozen ? s.scrollY : 0) : rows.place(i, s.scrollY))
  for (const p of panes) if (p.w > 0 && p.h > 0) paintPane(ctx, s, p, X, Y, rows, cols)

  // Headers
  const e = c.range
  const on = (kind: 'rows' | 'cols', i: number) => (kind === 'rows' ? i >= e.row0 && i <= e.row1 : i >= e.col0 && i <= e.col1)
  ctx.textBaseline = 'middle'
  ctx.textAlign = 'center'
  ctx.font = `400 12px ${colours.family}`
  const head = (kind: 'rows' | 'cols', from: number, to: number, clip: [number, number, number, number]) => {
    ctx.save()
    ctx.beginPath()
    ctx.rect(...clip)
    ctx.clip()
    const a = kind === 'rows' ? rows : cols
    for (let i = from; i <= to; i++) {
      const size = a.size(i)
      if (!size) continue
      const [x, y, w, h] = kind === 'rows' ? [0, Y(i), hw, size] : [X(i), 0, size, headHeight]
      const lit = on(kind, i)
      ctx.fillStyle = lit ? colours.headOn : colours.head
      ctx.fillRect(x, y, w, h)
      ctx.fillStyle = lit ? textOn(colours.headOn) === '#ffffff' ? '#ffffff' : colours.text : colours.dim
      ctx.fillText(kind === 'rows' ? String(i + 1) : columnName(i), x + w / 2, y + h / 2 + 0.5)
      ctx.fillStyle = colours.line
      if (kind === 'rows') ctx.fillRect(x, y + h - 1, w, 1)
      else ctx.fillRect(x + w - 1, y, 1, h)
      // a double line says something here is hidden
      if (i > 0 && a.size(i - 1) === 0) {
        ctx.fillStyle = colours.dim
        if (kind === 'rows') ctx.fillRect(x + w - 14, y, 10, 2)
        else ctx.fillRect(x, y + h - 14, 2, 10)
      }
    }
    ctx.restore()
  }
  head('cols', ...seenCols, [hw + fw, 0, vw - fw, headHeight])
  if (cols.frozen) head('cols', 0, cols.frozen - 1, [hw, 0, fw, headHeight])
  head('rows', ...seenRows, [0, headHeight + fh, hw, vh - fh])
  if (rows.frozen) head('rows', 0, rows.frozen - 1, [0, headHeight, hw, fh])
  ctx.fillStyle = colours.head
  ctx.fillRect(0, 0, hw, headHeight)
  ctx.fillStyle = colours.line
  ctx.fillRect(hw - 1, 0, 1, Math.min(s.height, Y(rows.count)))
  ctx.fillRect(0, headHeight - 1, Math.min(s.width, X(cols.count)), 1)
  // What stays put is set apart from what moves
  ctx.fillStyle = colours.dim
  if (rows.frozen) ctx.fillRect(0, headHeight + fh - 1, Math.min(s.width, X(cols.count)), s.scrollY > 0 ? 2 : 1)
  if (cols.frozen) ctx.fillRect(hw + fw - 1, 0, s.scrollX > 0 ? 2 : 1, Math.min(s.height, Y(rows.count)))

  ctx.fillStyle = colours.accent
  if (s.drop) {
    if (s.drop.kind === 'rows') ctx.fillRect(0, Y(s.drop.at) - 2, s.width, 3)
    else ctx.fillRect(X(s.drop.at) - 2, 0, 3, s.height)
  }
  if (s.sizing) {
    if (s.sizing.kind === 'rows') ctx.fillRect(0, s.sizing.at - 1, s.width, 2)
    else ctx.fillRect(s.sizing.at - 1, 0, 2, s.height)
  }
}

function paintPane(ctx: CanvasRenderingContext2D, s: Scene, p: Pane, X: (i: number) => number, Y: (i: number) => number, rows: Axis, cols: Axis) {
  const { c, colours } = s
  const sheet = c.sheet
  const l = c.w.layout(sheet)!
  ctx.save()
  ctx.beginPath()
  ctx.rect(p.x, p.y, p.w, p.h)
  ctx.clip()
  const [c0, c1] = p.cols
  const [r0, r1] = p.rows
  const [left, top, right, bottom] = [X(c0), Y(r0), X(c1) + cols.size(c1), Y(r1) + rows.size(r1)]
  ctx.fillStyle = colours.paper
  ctx.fillRect(left, top, right - left, bottom - top)

  const at = (col: number, row: number): CellId => ({ sheet, col: l.cols[col], row: l.rows[row] })
  const cells: Shown[][] = []
  for (let r = r0; r <= r1; r++) {
    const line: Shown[] = []
    if (rows.size(r)) for (let k = c0; k <= c1; k++) line.push(s.cell(at(k, r)))
    cells.push(line)
  }
  const each = (f: (cell: Shown, col: number, row: number, x: number, y: number, w: number, h: number) => void) => {
    for (let r = r0; r <= r1; r++) {
      const h = rows.size(r)
      if (!h) continue
      const y = Y(r)
      for (let k = c0; k <= c1; k++) {
        const w = cols.size(k)
        if (w) f(cells[r - r0][k - c0], k, r, X(k), y, w, h)
      }
    }
  }
  each((cell, _c, _r, x, y, w, h) => {
    if (!cell.look.bg && !cell.head && !cell.proposed) return
    ctx.fillStyle = cell.proposed && cell.proposed !== 'old' ? colours.proposed : (cell.look.bg ?? (cell.head ? colours.head : colours.paper))
    ctx.fillRect(x, y, w, h)
  })
  ctx.fillStyle = colours.line
  for (let r = r0; r <= r1; r++) if (rows.size(r)) ctx.fillRect(left, Y(r) + rows.size(r) - 1, right - left, 1)
  for (let k = c0; k <= c1; k++) if (cols.size(k)) ctx.fillRect(X(k) + cols.size(k) - 1, top, 1, bottom - top)

  // Text
  ctx.textBaseline = 'middle'
  const text = (cell: Shown, col: number, row: number, x: number, y: number, w: number, h: number) => {
    if (cell.text === '') return
    const look = cell.look
    const waits = cell.proposed && cell.proposed !== 'old'
    ctx.font = fontOf(cell.dim ? { ...look, i: true } : look, colours)
    const under = waits ? colours.proposed : (look.bg ?? colours.paper)
    const own = look.c ?? cell.colour
    ctx.fillStyle = cell.error ? colours.error : cell.dim && !look.bg ? colours.dim : own && isHex(own) ? (readable(own, [under], 3) ?? own) : !waits && look.bg ? textOn(look.bg) : colours.text
    let said = cell.text
    let [cx, cw] = [x, w]
    if (look.wrap) {
      const lines = wrap(ctx, said, w - 2 * pad)
      ctx.save()
      ctx.beginPath()
      ctx.rect(x, y, w - 1, h - 1)
      ctx.clip()
      const all = lines.length * lineHeight
      let ty = y + Math.max(lineHeight / 2 + 2, (h - all) / 2 + lineHeight / 2)
      for (const line of lines) {
        if (ty - lineHeight / 2 > y + h) break
        put(ctx, cell, line, x, ty, w)
        ty += lineHeight
      }
      ctx.restore()
      return
    }
    said = said.replaceAll('\n', ' ')
    let wide = widthOf(ctx, said)
    if (wide > w - 2 * pad) {
      if (cell.number) {
        // a figure that does not fit is not shown cut off: it would be another
        said = look.n ? '' : shorter(ctx, (cell.value ?? c.w.value(at(col, row))) as number, w - 2 * pad)
        if (!said) said = '#'.repeat(Math.max(1, Math.floor((w - 2 * pad) / Math.max(1, widthOf(ctx, '#')))))
        wide = widthOf(ctx, said)
      } else {
        const free = (k: number) => k >= 0 && k < cols.count && (k >= c0 && k <= c1 ? cells[row - r0][k - c0] : s.cell(at(k, row))).text === ''
        const need = wide + 2 * pad
        const both = cell.align === 'center'
        if (cell.align !== 'right') for (let k = col + 1; cw < (both ? need / 2 + w / 2 : need) && free(k); k++) cw += cols.size(k)
        if (cell.align !== 'left') for (let k = col - 1; x + w - cx < (both ? need / 2 + w / 2 : need) && free(k); k--) {
          cx -= cols.size(k)
          cw += cols.size(k)
        }
        if (cw > w && !look.bg) {
          // the lines between the cells it runs over are not drawn through it
          const ink = ctx.fillStyle
          const [from, to] = cell.align === 'left' ? [x, Math.min(cx + cw, x + need)] : cell.align === 'right' ? [Math.max(cx, x + w - need), x + w] : [Math.max(cx, x + w / 2 - need / 2), Math.min(cx + cw, x + w / 2 + need / 2)]
          ctx.fillStyle = colours.line
          for (let k = c0 - 1; k <= c1; k++) {
            if (k < 0) continue
            const edge = X(k) + cols.size(k) - 1
            if (edge > from && edge < to - 1 && s.cell(at(k, row)).look.bg === undefined) {
              ctx.fillStyle = colours.paper
              ctx.fillRect(edge, y, 1, h - 1)
            }
          }
          ctx.fillStyle = ink
        }
      }
    }
    ctx.save()
    ctx.beginPath()
    ctx.rect(cx, y, cw - 1, h)
    ctx.clip()
    put(ctx, cell, said, x, y + h / 2 + 0.5, w, wide)
    ctx.restore()
  }
  // what runs in from cells just off the screen
  for (let r = r0; r <= r1; r++) {
    if (!rows.size(r)) continue
    if (c0 > 0 && cells[r - r0][0].text === '') {
      for (let k = c0 - 1; k >= Math.max(0, c0 - 15); k--) {
        const cell = s.cell(at(k, r))
        if (cell.text === '') continue
        if (!cell.number && cell.align === 'left' && !cell.look.wrap && cols.size(k)) text(cell, k, r, X(c0) - (cols.starts[c0] - cols.starts[k]), Y(r), cols.size(k), rows.size(r))
        break
      }
    }
  }
  each(text)

  // What was typed over, not taken, or has a note to it
  each((cell, _c, _r, x, y, w, h) => {
    if (!cell.mark && cell.proposed !== 'old') return
    const colour = cell.proposed ? colours.proposedMark : cell.mark === 'refused' ? colours.error : cell.mark === 'changed' ? colours.accent : colours.dim
    ctx.fillStyle = colour
    ctx.beginPath()
    ctx.moveTo(x + w - 8, y)
    ctx.lineTo(x + w - 1, y)
    ctx.lineTo(x + w - 1, y + 7)
    ctx.fill()
    if (cell.mark !== 'refused') return
    ctx.strokeStyle = colour
    ctx.lineWidth = 1
    ctx.strokeRect(x + 0.5, y + 0.5, w - 2, h - 2)
  })

  // Lines people drew
  each((cell, _c, _r, x, y, w, h) => {
    const line = cell.look.line
    if (!line) return
    ctx.fillStyle = colours.text
    if (line.includes('t')) ctx.fillRect(x - 1, y - 1, w + 1, 1)
    if (line.includes('b')) ctx.fillRect(x - 1, y + h - 1, w + 1, 1)
    if (line.includes('l')) ctx.fillRect(x - 1, y - 1, 1, h + 1)
    if (line.includes('r')) ctx.fillRect(x + w - 1, y - 1, 1, h + 1)
  })

  const box = (e: Extent): [number, number, number, number] | undefined => {
    if (e.sheet !== sheet || e.col0 > c1 || e.col1 < c0 || e.row0 > r1 || e.row1 < r0) return undefined
    // corners off this pane are drawn off its edge
    const x = e.col0 < c0 ? left - 10 : X(e.col0)
    const y = e.row0 < r0 ? top - 10 : Y(e.row0)
    const x1 = e.col1 > c1 ? right + 10 : X(e.col1) + cols.size(e.col1)
    const y1 = e.row1 > r1 ? bottom + 10 : Y(e.row1) + rows.size(e.row1)
    return [x, y, x1 - x, y1 - y]
  }
  const outline = (e: Extent, colour: string, width: number, fill?: string, dash?: number[]) => {
    const b = box(e)
    if (!b) return
    const [x, y, w, h] = b
    if (fill) {
      ctx.fillStyle = fill
      ctx.fillRect(x, y, w, h)
    }
    ctx.strokeStyle = colour
    ctx.lineWidth = width
    ctx.setLineDash(dash ?? [])
    ctx.lineDashOffset = -s.dash
    ctx.strokeRect(x - 0.5, y - 0.5, w, h)
    ctx.setLineDash([])
  }

  // Others, under oneself
  for (const o of s.peers) {
    outline(o.range, o.colour, o.range.col0 === o.range.col1 && o.range.row0 === o.range.row1 ? 2 : 1, isHex(o.colour) ? alphaOf(o.colour, 0.08) : undefined)
    const b = box({ sheet, col0: o.active.c, col1: o.active.c, row0: o.active.r, row1: o.active.r })
    if (!b || o.range.sheet !== sheet) continue
    const [x, y, w, h] = b
    if (o.text !== undefined) {
      ctx.font = `italic 400 13px ${colours.family}`
      const wide = Math.max(w, widthOf(ctx, o.text) + 2 * pad)
      ctx.fillStyle = colours.paper
      ctx.fillRect(x, y, wide - 1, h - 1)
      ctx.fillStyle = colours.text
      ctx.textAlign = 'left'
      ctx.fillText(o.text, x + pad, y + h / 2 + 0.5)
      outline({ sheet, col0: o.active.c, col1: o.active.c, row0: o.active.r, row1: o.active.r }, o.colour, 2)
    }
    ctx.font = `600 11px ${colours.family}`
    const label = o.text === undefined ? o.name : `${o.name} is typing`
    const tag = widthOf(ctx, label) + 8
    const ty = y - 15 < p.y ? y + h : y - 15
    ctx.fillStyle = o.colour
    ctx.fillRect(x - 1, ty, tag, 15)
    ctx.fillStyle = textOn(o.colour)
    ctx.textAlign = 'left'
    ctx.fillText(label, x + 3, ty + 8)
  }

  for (const r of c.refs()) if (r.at) outline(r.at, colours.series[r.colour % colours.series.length], 2, alphaOf(colours.series[r.colour % colours.series.length], 0.1))

  // The cells of the chart one is at
  const charted = c.charted
  if (charted) outline(charted, colours.series[0], 2, alphaOf(colours.series[0], 0.1))

  // Oneself
  const e = c.range
  const editing = c.editing
  if (!editing || editing.at.sheet !== sheet || !c.one) {
    const { active } = c.selection
    if (!c.one) {
      const b = box(e)
      if (b) {
        ctx.fillStyle = alphaOf(colours.accent, 0.12)
        const a = box({ sheet, col0: active.c, col1: active.c, row0: active.r, row1: active.r })
        ctx.beginPath()
        ctx.rect(...b)
        if (a) ctx.rect(a[0] + a[2], a[1], -a[2], a[3])
        ctx.fill('evenodd')
      }
      outline(e, colours.accent, 1)
    }
    if (!editing) outline({ sheet, col0: active.c, col1: active.c, row0: active.r, row1: active.r }, s.focused ? colours.accent : colours.dim, 2)
  }
  if (s.filling) outline(s.filling, colours.accent, 1, undefined, [4, 3])
  if (c.marching) outline(c.marching, colours.accent, 2, undefined, [5, 4])
  if (!editing && !c.readOnly && c.selection.how === 'cells' && e.col1 >= c0 && e.col1 <= c1 && e.row1 >= r0 && e.row1 <= r1) {
    const [hx, hy] = [X(e.col1) + cols.size(e.col1), Y(e.row1) + rows.size(e.row1)]
    ctx.fillStyle = colours.paper
    ctx.fillRect(hx - 5, hy - 5, 9, 9)
    ctx.fillStyle = colours.accent
    ctx.fillRect(hx - 4, hy - 4, 7, 7)
  }
  ctx.restore()
}

function put(ctx: CanvasRenderingContext2D, cell: Shown, text: string, x: number, y: number, w: number, wide = widthOf(ctx, text)) {
  const tx = cell.align === 'right' ? x + w - pad - wide : cell.align === 'center' ? x + (w - wide) / 2 : x + pad
  ctx.textAlign = 'left'
  ctx.fillText(text, tx, y)
  if (cell.look.u) ctx.fillRect(tx, y + 7, wide, 1)
  if (cell.look.s) ctx.fillRect(tx, y, wide, 1)
}

// A number without a format, to as many places as there is room for
function shorter(ctx: CanvasRenderingContext2D, v: number, room: number): string {
  const whole = Math.abs(Math.trunc(v)).toString().length
  for (let places = Math.min(12, 15 - whole); places >= 0; places--) {
    const text = String(Number(v.toFixed(places)))
    if (!text.includes('e') && widthOf(ctx, text) <= room) return text
  }
  return ''
}
