// The grid itself (forge 80a-2): a canvas that shows what is on the screen,
// over a scroller as large as the sheet, and one text box that always has
// the keyboard, so that typing, an input method, the clipboard and a screen
// reader work as in any text box.

import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type ClipboardEvent, type KeyboardEvent, type PointerEvent as ReactPointerEvent, type RefObject } from 'react'
import { Box, useTheme } from '@mui/material'
import { asHtml, asText, clipMark, readHtml, readText } from '../../sheets/clip.ts'
import type { SheetController } from '../../sheets/controller.ts'
import type { CellId } from '../../sheets/engine.ts'
import type { Extent } from '../../sheets/formula.ts'
import { useCompact } from '../../ui/compact.ts'
import { CellInput } from './CellInput.tsx'
import { SheetCharts } from './Charts.tsx'
import { coloursOf, fontOf, headHeight, headWidth, paint, cellWithProposal, shownCell, widthOf, wrap, type PeerPlace, type Scene, type Shown } from './paint.ts'

export interface GridMenu {
  kind: 'cells' | 'rows' | 'cols'
  x: number
  y: number
}

export interface SheetGridProps {
  c: SheetController
  input: RefObject<HTMLTextAreaElement | null>
  peers: PeerPlace[]
  onMenu(m: GridMenu): void
  onFind(): void
}

type Drag =
  | { what: 'select'; how: 'cells' | 'rows' | 'cols' }
  | { what: 'pick'; how: 'cells' | 'rows' | 'cols' }
  | { what: 'fill'; from: Extent }
  | { what: 'size'; kind: 'rows' | 'cols'; i: number; start: number; from: number; moved?: boolean }
  | { what: 'lanes'; kind: 'rows' | 'cols'; i: number; start: number; moved?: boolean }

type Place =
  | { on: 'corner' }
  | { on: 'cols' | 'rows'; i: number; edge?: number } // edge: the one whose size its line changes
  | { on: 'fill' }
  | { on: 'cell'; c: number; r: number }

export function SheetGrid({ c, input, peers, onMenu, onFind }: SheetGridProps) {
  useSyncExternalStore(c.subscribe, c.snapshot)
  const theme = useTheme()
  const compact = useCompact()
  const colours = useMemo(() => coloursOf(theme), [theme])
  const box = useRef<HTMLDivElement>(null)
  const scroller = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const [size, setSize] = useState({ width: 0, height: 0 })
  const [scroll, setScroll] = useState({ x: 0, y: 0 })
  const [focused, setFocused] = useState(false)
  const frame = useRef(0)
  const drag = useRef<Drag>(undefined)
  const dash = useRef(0)
  const extra = useRef<Pick<Scene, 'filling' | 'drop' | 'sizing'>>({})
  const cache = useRef(new Map<string, Shown>())
  const worked = useRef(c.previewed)
  const plain = useRef(false) // Ctrl+Shift+V: only what is written, not how it looks

  const { rows, cols } = c.axes()
  const hw = headWidth(rows.count)

  const cell = useCallback((at: CellId): Shown => {
    const key = `${at.sheet}|${at.col}|${at.row}`
    let s = cache.current.get(key)
    if (!s) cache.current.set(key, (s = cellWithProposal(c, at)))
    return s
  }, [c])

  // Drawing
  const draw = useRef(() => {})
  draw.current = () => {
    const el = canvas.current
    const s = scroller.current
    if (!el || !s || !size.width || !size.height) return
    const ratio = window.devicePixelRatio || 1
    const [w, h] = [Math.round(size.width * ratio), Math.round(size.height * ratio)]
    if (el.width !== w || el.height !== h) {
      el.width = w
      el.height = h
    }
    // what proposals come to is worked out a little later than the change
    if (worked.current !== c.previewed) cache.current.clear()
    const ctx = el.getContext('2d')!
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0)
    paint(ctx, { c, colours, width: size.width, height: size.height, scrollX: s.scrollLeft, scrollY: s.scrollTop, peers, cell, dash: dash.current, focused, ...extra.current })
    worked.current = c.previewed
  }
  const redraw = useCallback(() => {
    if (frame.current) return
    frame.current = requestAnimationFrame(() => {
      frame.current = 0
      draw.current()
    })
  }, [])
  useEffect(() => () => {
    cancelAnimationFrame(frame.current)
    frame.current = 0
  }, [])
  useEffect(redraw)
  useEffect(() => c.w.onChange(() => {
    cache.current.clear()
    redraw()
  }), [c, redraw])
  // Text is measured again once the font has come
  useEffect(() => {
    void document.fonts?.ready.then(redraw)
  }, [redraw])

  useLayoutEffect(() => {
    const el = scroller.current!
    const measure = () => setSize({ width: el.clientWidth, height: el.clientHeight })
    measure()
    const o = new ResizeObserver(measure)
    o.observe(el)
    return () => o.disconnect()
  }, [])
  c.view = { rows: Math.max(1, Math.floor((size.height - headHeight) / 24)), width: size.width - hw, height: size.height - headHeight }

  // The line round what was copied moves, unless motion is not wanted
  useEffect(() => {
    if (!c.marching || window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return
    const t = setInterval(() => {
      dash.current = (dash.current + 1) % 9
      redraw()
    }, 80)
    return () => clearInterval(t)
  }, [c, c.marching, redraw])

  // What the sheet asks of whoever draws it
  useEffect(() => {
    const pen = document.createElement('canvas').getContext('2d')!
    c.shown = (at) => shownCell(c, at).text
    c.measure = (text, look) => {
      pen.font = fontOf(look, colours)
      return widthOf(pen, text.replaceAll('\n', ' '))
    }
    c.lines = (at, width) => {
      const s = shownCell(c, at)
      pen.font = fontOf(s.look, colours)
      return wrap(pen, s.text, width - 10).length
    }
    c.onReveal = (col, row) => {
      const el = scroller.current
      if (!el) return
      const a = c.axes()
      if (col !== undefined) el.scrollLeft = a.cols.reveal(col, el.scrollLeft, el.clientWidth - headWidth(a.rows.count))
      if (row !== undefined) el.scrollTop = a.rows.reveal(row, el.scrollTop, el.clientHeight - headHeight)
    }
  }, [c, colours])

  // Each sheet is found where it was left
  const places = useRef(new Map<string, [number, number]>())
  const sheet = useRef(c.sheet)
  useLayoutEffect(() => {
    const el = scroller.current!
    if (sheet.current === c.sheet) return
    places.current.set(sheet.current, [scroll.x, scroll.y])
    sheet.current = c.sheet
    const [x, y] = places.current.get(c.sheet) ?? [0, 0]
    el.scrollLeft = x
    el.scrollTop = y
  })

  // Where the mouse is
  const placeOf = (px: number, py: number, touch: boolean): Place => {
    const el = scroller.current!
    const [sx, sy] = [el.scrollLeft, el.scrollTop]
    const [x, y] = [px - hw, py - headHeight]
    if (x < 0 && y < 0) return { on: 'corner' }
    const lane = (a: typeof rows, p: number, s: number) => {
      const i = a.under(p, s)
      if (touch) return { i }
      const start = a.place(i, s)
      if (p - start < 5 && i > 0) {
        // the line before one belongs to the last one shown before it
        const before = a.size(i - 1) === 0 ? i - 1 : a.step(i, -1)
        return { i, edge: before === i ? undefined : before }
      }
      return start + a.size(i) - p < 5 ? { i, edge: i } : { i }
    }
    if (y < 0) return { on: 'cols', ...lane(cols, x, sx) }
    if (x < 0) return { on: 'rows', ...lane(rows, y, sy) }
    if (!touch && !c.editing && !c.readOnly && c.selection.how === 'cells') {
      const e = c.range
      const [fx, fy] = [cols.place(e.col1, sx) + cols.size(e.col1), rows.place(e.row1, sy) + rows.size(e.row1)]
      if (Math.abs(x - fx) <= 6 && Math.abs(y - fy) <= 6) return { on: 'fill' }
    }
    return { on: 'cell', c: cols.under(x, sx), r: rows.under(y, sy) }
  }
  const local = (e: { clientX: number; clientY: number }) => {
    const b = scroller.current!.getBoundingClientRect()
    return [e.clientX - b.left, e.clientY - b.top] as const
  }
  const focus = () => input.current?.focus({ preventScroll: true })

  // How a block grows when its corner is dragged: along the way dragged further
  const filledTo = (from: Extent, col: number, row: number): Extent | undefined => {
    const dc = col > from.col1 ? col - from.col1 : col < from.col0 ? col - from.col0 : 0
    const dr = row > from.row1 ? row - from.row1 : row < from.row0 ? row - from.row0 : 0
    if (!dc && !dr) return undefined
    if (Math.abs(dr) >= Math.abs(dc)) return { ...from, row0: Math.min(from.row0, row), row1: Math.max(from.row1, row) }
    return { ...from, col0: Math.min(from.col0, col), col1: Math.max(from.col1, col) }
  }

  const last = useRef<{ clientX: number; clientY: number }>(undefined)
  const dragged = () => {
    const d = drag.current
    const at = last.current
    if (!d || !at) return
    const [px, py] = local(at)
    const el = scroller.current!
    if (d.what === 'size') {
      d.moved ||= Math.abs((d.kind === 'rows' ? py : px) - d.start) > 2
      if (d.moved) extra.current = { sizing: { kind: d.kind, at: d.kind === 'rows' ? py : px } }
      return redraw()
    }
    // held past an edge, the sheet goes on under it
    const over = (p: number, from: number, to: number) => (p < from ? p - from : p > to ? p - to : 0)
    const rowsOnly = (d.what === 'lanes' && d.kind === 'rows') || (d.what !== 'fill' && d.what !== 'lanes' && d.how === 'rows')
    const colsOnly = (d.what === 'lanes' && d.kind === 'cols') || (d.what !== 'fill' && d.what !== 'lanes' && d.how === 'cols')
    if (!rowsOnly) el.scrollLeft += over(px, hw, size.width) / 3
    if (!colsOnly) el.scrollTop += over(py, headHeight, size.height) / 3
    const x = Math.max(0, Math.min(px, size.width - 1) - hw)
    const y = Math.max(0, Math.min(py, size.height - 1) - headHeight)
    const col = cols.under(x, el.scrollLeft)
    const row = rows.under(y, el.scrollTop)
    if (d.what === 'lanes') {
      const a = d.kind === 'rows' ? rows : cols
      const [p, s, i] = d.kind === 'rows' ? [y, el.scrollTop, row] : [x, el.scrollLeft, col]
      d.moved ||= Math.abs((d.kind === 'rows' ? py : px) - d.start) > 4
      if (!d.moved) return
      const place = p - a.place(i, s) > a.size(i) / 2 ? i + 1 : i
      extra.current = { drop: { kind: d.kind, at: place } }
      return redraw()
    }
    if (d.what === 'fill') {
      extra.current = { filling: filledTo(d.from, col, row) }
      return redraw()
    }
    const target = [d.how === 'rows' ? 0 : col, d.how === 'cols' ? 0 : row] as const
    if (d.what === 'pick') return c.pick(...target, true)
    const f = c.selection.focus
    if (f.c !== target[0] || f.r !== target[1]) c.select(...target, true)
  }

  const begin = (e: ReactPointerEvent, d: Drag) => {
    drag.current = d
    last.current = e
    const move = (m: PointerEvent) => {
      last.current = m
      dragged()
    }
    const timer = setInterval(() => {
      const [x, y] = local(last.current!)
      if (x < hw || y < headHeight || x > size.width || y > size.height) dragged()
    }, 40)
    const stop = (m: PointerEvent) => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', stop)
      window.removeEventListener('pointercancel', stop)
      clearInterval(timer)
      const done = drag.current
      const { filling, drop } = extra.current
      drag.current = undefined
      extra.current = {}
      redraw()
      if (!done || m.type === 'pointercancel') return
      if (done.what === 'size' && done.moved) {
        const [x, y] = local(m)
        c.resize(done.kind, done.i, done.from + (done.kind === 'rows' ? y : x) - done.start)
      } else if (done.what === 'fill' && filling) c.fillTo(filling)
      else if (done.what === 'lanes') {
        if (done.moved && drop) c.move(done.kind, drop.at)
        else if (!done.moved) c.select(done.kind === 'cols' ? done.i : 0, done.kind === 'rows' ? done.i : 0, false, done.kind)
      }
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', stop)
    window.addEventListener('pointercancel', stop)
  }

  const leave = () => {
    if (c.editing) c.commit()
  }

  const press = (e: ReactPointerEvent) => {
    const el = scroller.current!
    const [x, y] = local(e)
    if (x >= el.clientWidth || y >= el.clientHeight) return // the scroll bars
    if (e.pointerType === 'touch') return // a tap comes as a click, a drag scrolls
    if (e.button !== 0) return
    // the text box keeps the keyboard
    e.preventDefault()
    const p = placeOf(x, y, false)
    if (p.on === 'corner') {
      leave()
      focus()
      return c.selectAll()
    }
    if (p.on === 'fill') return begin(e, { what: 'fill', from: c.range })
    if (p.on === 'cell') {
      if (c.picks) {
        c.pick(p.c, p.r, e.shiftKey)
        return begin(e, { what: 'pick', how: 'cells' })
      }
      leave()
      focus()
      c.select(p.c, p.r, e.shiftKey)
      return begin(e, { what: 'select', how: 'cells' })
    }
    const kind = p.on
    if (p.edge !== undefined && !c.readOnly) return begin(e, { what: 'size', kind, i: p.edge, start: kind === 'rows' ? y : x, from: (kind === 'rows' ? rows : cols).size(p.edge) })
    const [col, row] = kind === 'cols' ? [p.i, 0] : [0, p.i]
    if (c.picks) {
      c.pick(col, row, e.shiftKey, kind)
      return begin(e, { what: 'pick', how: kind })
    }
    leave()
    focus()
    const r = c.range
    const within = c.selection.how === kind && (kind === 'rows' ? p.i >= r.row0 && p.i <= r.row1 : p.i >= r.col0 && p.i <= r.col1)
    if (within && !e.shiftKey && !c.readOnly) return begin(e, { what: 'lanes', kind, i: p.i, start: kind === 'rows' ? y : x })
    c.select(col, row, e.shiftKey, kind)
    begin(e, { what: 'select', how: kind })
  }

  // A tap selects; a tap on what is selected types in it
  const tap = (x: number, y: number) => {
    const p = placeOf(x, y, true)
    if (p.on === 'corner') return c.selectAll()
    if (p.on === 'fill') return
    if (p.on === 'cell') {
      if (c.picks) return c.pick(p.c, p.r)
      const { active, how } = c.selection
      const again = !c.editing && how === 'cells' && c.one && active.c === p.c && active.r === p.r
      leave()
      if (again) {
        focus()
        return c.edit()
      }
      input.current?.blur()
      return c.select(p.c, p.r)
    }
    leave()
    c.select(p.on === 'cols' ? p.i : 0, p.on === 'rows' ? p.i : 0, false, p.on)
  }

  const kind = useRef('mouse')
  const doubled = (e: { clientX: number; clientY: number }) => {
    const p = placeOf(...local(e), kind.current === 'touch')
    if (p.on === 'cell' && !c.editing) {
      focus()
      return c.edit()
    }
    if (p.on === 'fill') {
      // down as far as the column beside it goes on
      const r = c.range
      const l = c.w.layout(c.sheet)!
      const has = (col: number, row: number) => col >= 0 && col < cols.count && row < rows.count && c.w.held({ sheet: c.sheet, col: l.cols[col], row: l.rows[row] }) !== undefined
      const beside = has(r.col0 - 1, r.row1 + 1) ? r.col0 - 1 : r.col1 + 1
      let to = r.row1
      while (has(beside, to + 1)) to++
      if (to > r.row1) c.fillTo({ ...r, row1: to })
      return
    }
    if ((p.on === 'cols' || p.on === 'rows') && p.edge !== undefined) {
      if (p.on === 'cols') c.fit(p.edge)
      else c.resize('rows', p.edge, 24)
    }
  }

  const [cursor, setCursor] = useState('cell')
  const hover = (e: ReactPointerEvent) => {
    if (e.pointerType === 'touch' || drag.current) return
    const el = scroller.current!
    const [x, y] = local(e)
    if (x >= el.clientWidth || y >= el.clientHeight) return setCursor('default')
    const p = placeOf(x, y, false)
    setCursor(p.on === 'fill' ? 'crosshair' : p.on === 'cell' || p.on === 'corner' ? 'cell' : p.edge !== undefined && !c.readOnly ? (p.on === 'cols' ? 'col-resize' : 'row-resize') : 'default')
  }

  const menu = (e: { clientX: number; clientY: number; preventDefault(): void }) => {
    e.preventDefault()
    const p = placeOf(...local(e), kind.current === 'touch')
    leave()
    focus()
    const r = c.range
    if (p.on === 'corner') c.selectAll()
    else if (p.on === 'cell' && (p.c < r.col0 || p.c > r.col1 || p.r < r.row0 || p.r > r.row1)) c.select(p.c, p.r)
    else if (p.on === 'cols' && !(c.selection.how === 'cols' && p.i >= r.col0 && p.i <= r.col1)) c.select(p.i, 0, false, 'cols')
    else if (p.on === 'rows' && !(c.selection.how === 'rows' && p.i >= r.row0 && p.i <= r.row1)) c.select(0, p.i, false, 'rows')
    onMenu({ kind: c.selection.how, x: e.clientX, y: e.clientY })
  }

  // The clipboard
  const taken = (e: ClipboardEvent, cut: boolean) => {
    if (c.editing) return
    e.preventDefault()
    const clip = c.copy(cut)
    e.clipboardData.setData('text/plain', asText(c.w, c.range))
    e.clipboardData.setData('text/html', asHtml(c.w, clip))
  }
  const given = (e: ClipboardEvent) => {
    if (c.editing) return
    e.preventDefault()
    const html = e.clipboardData.getData('text/html')
    const own = html.includes(clipMark) ? new DOMParser().parseFromString(html, 'text/html').querySelector(`[${clipMark}]`)?.getAttribute(clipMark) : undefined
    const clip = own ? readHtml(own) : undefined
    const only = plain.current
    plain.current = false
    if (clip) c.paste(clip, only ? 'values' : 'all')
    else c.pasteText(readText(e.clipboardData.getData('text/plain'), '\t'))
  }

  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>): boolean => {
    const ctrl = e.ctrlKey || e.metaKey
    if (ctrl && !e.altKey && e.key.toLowerCase() === 'v') {
      plain.current = e.shiftKey
      return true
    }
    if (ctrl && !e.altKey && e.key.toLowerCase() === 'f') {
      e.preventDefault()
      onFind()
      return true
    }
    // Safari copies only when something is selected in the box
    if (e.key === 'Meta' && !c.editing && input.current) {
      input.current.value = ' '
      input.current.select()
    }
    if (e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) {
      e.preventDefault()
      const b = scroller.current!.getBoundingClientRect()
      const a = c.selection.active
      onMenu({ kind: c.selection.how, x: b.left + hw + cols.place(a.c, scroll.x) + 10, y: b.top + headHeight + rows.place(a.r, scroll.y) + 20 })
      return true
    }
    return false
  }

  // Where the box that is typed in stands
  const e = c.editing
  const here = e && e.at.sheet === c.sheet && e.where === 'cell' ? e : undefined
  const spot = c.selection.active
  const [ax, ay, aw, ah] = [hw + cols.place(spot.c, scroll.x), headHeight + rows.place(spot.r, scroll.y), cols.size(spot.c), rows.size(spot.r)]
  const look = c.look
  const fontSize = compact ? 16 : 13
  const typedSize = useMemo(() => {
    if (!here) return { width: aw, height: ah }
    const pen = document.createElement('canvas').getContext('2d')!
    pen.font = `${look.i ? 'italic ' : ''}${look.b ? 700 : 400} ${fontSize}px ${colours.family}`
    const room = Math.max(aw, Math.min(size.width - ax - 8, 700))
    const lines = here.text.split('\n')
    const widest = Math.max(...lines.map((l) => pen.measureText(l).width)) + 16
    const width = Math.min(room, Math.max(aw + 1, widest))
    const n = widest <= width ? lines.length : wrap(pen, here.text, width - 14).length
    return { width, height: Math.max(ah + 1, n * (fontSize + 5) + 7) }
  }, [here, aw, ah, ax, size.width, look.b, look.i, fontSize, colours.family])
  const inView = (v: number, from: number, to: number) => Math.max(from, Math.min(v, Math.max(from, to)))
  const r = c.range
  const handle = compact && !c.editing && c.selection.how === 'cells' ? [hw + cols.place(r.col1, scroll.x) + cols.size(r.col1), headHeight + rows.place(r.row1, scroll.y) + rows.size(r.row1)] : undefined

  return (
    <Box ref={box} sx={{ position: 'relative', flex: 1, minHeight: 0, minWidth: 0, overflow: 'hidden' }}>
      <Box ref={scroller} data-sheet-grid data-guide="sheet.grid" sx={{ position: 'absolute', inset: 0, overflow: 'auto', cursor, touchAction: 'pan-x pan-y', overscrollBehavior: 'contain', userSelect: 'none', WebkitUserSelect: 'none', WebkitTouchCallout: 'none' }}
        onScroll={(ev) => {
          setScroll({ x: ev.currentTarget.scrollLeft, y: ev.currentTarget.scrollTop })
          redraw()
        }}
        onPointerDown={(ev) => {
          kind.current = ev.pointerType
          press(ev)
        }}
        onMouseDown={(ev) => ev.preventDefault()}
        onPointerMove={hover} onContextMenu={menu} onDoubleClick={(ev) => kind.current !== 'touch' && doubled(ev)}
        onClick={(ev) => kind.current === 'touch' && tap(...local(ev))}>
        <div style={{ position: 'relative', width: hw + cols.total + 60, height: headHeight + rows.total + 60 }}>
          <div style={{ position: 'sticky', left: 0, top: 0, width: size.width, height: size.height }}>
            <canvas ref={canvas} style={{ display: 'block', width: size.width, height: size.height }} />
            <SheetCharts c={c} scroll={scroll} size={size} left={hw} onLeave={focus} />
          </div>
        </div>
      </Box>
      <Box sx={{
        position: 'absolute', zIndex: 2, left: inView(ax - 1, hw - 1, size.width - 20), top: inView(ay - 1, headHeight - 1, size.height - 20),
        width: here ? typedSize.width + 1 : 1, height: here ? typedSize.height : 1,
        ...(here ? { bgcolor: look.bg ?? colours.paper, outline: `2px solid ${colours.accent}`, boxShadow: 6 } : { opacity: 0, pointerEvents: 'none' }),
      }}>
        <CellInput c={c} colours={colours} where="cell" input={input} text={here ? here.text : ''} typing={!!here} label={c.said}
          style={{ font: `${look.i ? 'italic ' : ''}${look.b ? 700 : 400} ${fontSize}px/${fontSize + 5}px ${colours.family}`, padding: '3px 5px', color: here?.over || !look.c || here?.text.startsWith('=') ? colours.text : look.c }}
          hints={ay + typedSize.height + 190 > size.height && ay > 190 ? { bottom: '100%', left: 0, mb: '4px' } as object : { top: '100%', left: 0, mt: '4px' } as object}
          onKey={onKey} onCopy={(ev) => taken(ev, false)} onCut={(ev) => taken(ev, true)} onPaste={given} onFocus={() => setFocused(true)} onBlur={() => setFocused(false)} />
      </Box>
      {handle && (
        // On a phone the corner is dragged to select more
        <Box aria-hidden sx={{ position: 'absolute', zIndex: 1, left: handle[0] - 22, top: handle[1] - 22, width: 44, height: 44, touchAction: 'none', display: handle[0] < hw || handle[1] < headHeight ? 'none' : 'grid', placeItems: 'center' }}
          onPointerDown={(ev) => {
            ev.preventDefault()
            begin(ev, { what: 'select', how: 'cells' })
          }}>
          <Box sx={{ width: 14, height: 14, borderRadius: '50%', bgcolor: colours.accent, border: 2, borderColor: colours.paper }} />
        </Box>
      )}
      <Box aria-live="polite" sx={{ position: 'absolute', width: 1, height: 1, overflow: 'hidden', clipPath: 'inset(50%)' }}>{focused && !c.editing ? c.said : ''}</Box>
    </Box>
  )
}
