// What a person does in a sheet: where they are, what they have selected,
// what they are typing, and what each key does. It knows nothing of the
// page it is drawn on, so all of it is tested without one.

import { Axis } from './axis.ts'
import { cellName, columnName } from './address.ts'
import { border, cellsOf, clear, copy, fill, filled, paste, pasteText, stats, style, type Clip, type Lines, type PasteWhat, type Reach, type Stats } from './clip.ts'
import type { CellId } from './engine.ts'
import { boxOf, cellsFrom, changeChart, chartCells, chartOf, figures, guess, moveChart, putChart, removeChart, type Box, type SheetChart } from './charts.ts'
import { morePlaces } from './format.ts'
import { laneId, type TableKind } from './linked.ts'
import { leave, preview, proposals, take, type Proposal } from './proposals.ts'
import { keep, readKept, shownRef, tokens, writeKept, type Extent } from './formula.ts'
import type { Value } from './values.ts'
import { newId, type Changed, type Look, type Workbook } from './workbook.ts'

export const sizes = { row: 24, col: 104, maxRow: 800, maxCol: 1200, minCol: 24, minRow: 14 }

// A cell, by its ids and by where it stands now
export interface Spot {
  col: string
  row: string
  c: number
  r: number
}

export interface Selection {
  how: Reach
  active: Spot // the cell that is typed in
  anchor: Spot
  focus: Spot
}

export interface Pick {
  sheet: string
  start: number // of the text it stands for
  end: number
  how: Reach
  anchor: { c: number; r: number }
  focus: { c: number; r: number }
}

export interface Editing {
  at: CellId
  text: string
  caret: [number, number]
  // Begun by typing over the cell: an arrow leaves it, or picks a cell
  over: boolean
  where: 'cell' | 'bar'
  pick?: Pick // the cells last named with the mouse or the arrows
}

export interface Key {
  key: string
  shift?: boolean
  ctrl?: boolean // or the Mac's command key
  alt?: boolean
}

export interface RefShown {
  start: number
  end: number
  colour: number // the same for the same cells
  at?: Extent
}

const arrows: Record<string, [number, number]> = { ArrowUp: [0, -1], ArrowDown: [0, 1], ArrowLeft: [-1, 0], ArrowRight: [1, 0] }

export class SheetController {
  readonly w: Workbook
  readOnly = false
  sheet: string
  selection: Selection
  editing?: Editing
  clip?: Clip
  // Cells the block being cut or copied is drawn round, until it is pasted
  marching?: Extent
  // The chart one is at, in place of the cells
  chart?: string
  // What the screen shows, told by whoever draws it
  view = { rows: 20, width: 800, height: 480 }
  measure?: (text: string, look: Look) => number
  // Asked to bring a place into view
  onReveal?: (c?: number, r?: number) => void
  onSelect?: () => void

  private proposedNow?: Proposal[]
  private proposedAt?: Map<string, Proposal>
  previewed?: (at: CellId) => Value // another one each time it is worked out
  private previewCost = 0
  private previewLater?: ReturnType<typeof setTimeout>
  private stale = true
  private version = 0
  private readonly listeners = new Set<() => void>()
  private readonly axisCache = new Map<string, { rows: Axis; cols: Axis }>()
  private readonly left = new Map<string, Selection>() // where one was on each sheet
  private run?: { c: number; r: number } // where a run of Tabs began
  private readonly stop: () => void

  constructor(w: Workbook) {
    this.w = w
    this.sheet = w.sheets()[0]?.id ?? ''
    this.selection = this.at(0, 0)
    const added = (e: { stackItem: { meta: Map<unknown, unknown> } }) => {
      if (!e.stackItem.meta.has('place')) e.stackItem.meta.set('place', { sheet: this.sheet, selection: this.selection })
    }
    const popped = (e: { stackItem: { meta: Map<unknown, unknown> } }) => {
      const p = e.stackItem.meta.get('place') as { sheet: string; selection: Selection } | undefined
      if (!p || !w.sheetIds().includes(p.sheet)) return
      this.sheet = p.sheet
      this.selection = p.selection
      this.follow()
      // a change to the chart one is at leaves one at it
      const at = this.chart && w.extra(p.sheet, this.chart) ? this.chart : undefined
      this.selected(!at, at)
    }
    w.undo.on('stack-item-added', added)
    w.undo.on('stack-item-popped', popped)
    const off = w.onChange((c) => this.changed(c))
    this.stop = () => {
      w.undo.off('stack-item-added', added)
      w.undo.off('stack-item-popped', popped)
      off()
    }
  }

  destroy() {
    clearTimeout(this.previewLater)
    this.stop()
  }

  subscribe = (f: () => void) => {
    this.listeners.add(f)
    return () => {
      this.listeners.delete(f)
    }
  }
  snapshot = () => this.version

  touch() {
    this.version++
    for (const f of this.listeners) f()
  }

  private changed(c: Changed) {
    this.again()
    if (c.sheets) {
      this.axisCache.clear()
      if (!this.w.sheetIds().includes(this.sheet)) this.open(this.w.sheetIds()[0])
    }
    for (const id of c.layout) this.axisCache.delete(id)
    if (c.sheets || c.layout.has(this.sheet)) this.follow()
    if (this.chart && !this.w.extra(this.sheet, this.chart)) this.chart = undefined
    this.touch()
  }

  // The rows and columns as they stand on the screen
  axes(sheet = this.sheet): { rows: Axis; cols: Axis } {
    let a = this.axisCache.get(sheet)
    if (!a) {
      const l = this.w.layout(sheet) ?? { rows: [], cols: [] }
      const info = this.w.sheets().find((s) => s.id === sheet)
      const lane = (kind: 'rows' | 'cols', usual: number) => (i: number) => {
        const x = this.w.lane(sheet, kind, l[kind][i])
        return x.hidden ? 0 : (x.size ?? usual)
      }
      a = { rows: new Axis(l.rows.length, lane('rows', sizes.row), info?.freezeRows), cols: new Axis(l.cols.length, lane('cols', sizes.col), info?.freezeCols) }
      this.axisCache.set(sheet, a)
    }
    return a
  }

  spot(c: number, r: number): Spot {
    const l = this.w.layout(this.sheet)
    c = Math.max(0, Math.min(c, (l?.cols.length ?? 1) - 1))
    r = Math.max(0, Math.min(r, (l?.rows.length ?? 1) - 1))
    return { col: l?.cols[c] ?? '', row: l?.rows[r] ?? '', c, r }
  }

  private at(c: number, r: number): Selection {
    const s = this.spot(c, r)
    return { how: 'cells', active: s, anchor: s, focus: s }
  }

  // Keeps the selection on its cells as rows and columns come and go; one
  // that is gone gives way to what stands in its place
  private follow() {
    const l = this.w.layout(this.sheet)
    if (!l) return
    const now = (s: Spot) => this.spot(l.colAt.get(s.col) ?? s.c, l.rowAt.get(s.row) ?? s.r)
    const { how, active, anchor, focus } = this.selection
    this.selection = { how, active: now(active), anchor: now(anchor), focus: now(focus) }
  }

  // What is selected, whichever corner it was begun from
  get range(): Extent {
    const { anchor: a, focus: b, how } = this.selection
    const { rows, cols } = this.axes()
    return {
      sheet: this.sheet,
      col0: how === 'rows' ? 0 : Math.min(a.c, b.c), col1: how === 'rows' ? cols.count - 1 : Math.max(a.c, b.c),
      row0: how === 'cols' ? 0 : Math.min(a.r, b.r), row1: how === 'cols' ? rows.count - 1 : Math.max(a.r, b.r),
    }
  }

  get activeCell(): CellId {
    return { sheet: this.sheet, col: this.selection.active.col, row: this.selection.active.row }
  }

  get stats(): Stats {
    return stats(this.w, this.range)
  }

  get one(): boolean {
    const e = this.range
    return e.col0 === e.col1 && e.row0 === e.row1
  }

  private selected(reveal = true, chart?: string) {
    this.chart = chart
    const { how, focus } = this.selection
    if (reveal) this.onReveal?.(how === 'rows' ? undefined : focus.c, how === 'cols' ? undefined : focus.r)
    this.onSelect?.()
    this.touch()
  }

  open(sheet: string) {
    if (sheet === this.sheet || !this.w.sheetIds().includes(sheet)) return
    this.left.set(this.sheet, this.selection)
    this.sheet = sheet
    this.run = undefined
    this.selection = this.left.get(sheet) ?? this.at(0, 0)
    this.follow()
    this.selected(false)
  }

  select(c: number, r: number, extend = false, how: Reach = 'cells') {
    this.run = undefined
    const s = this.spot(c, r)
    this.selection = extend ? { ...this.selection, how: this.selection.how === 'cells' ? how : this.selection.how, focus: s } : { how, active: s, anchor: s, focus: s }
    this.selected()
  }

  selectRange(e: Extent) {
    this.run = undefined
    const a = this.spot(e.col0, e.row0)
    this.selection = { how: 'cells', active: a, anchor: a, focus: this.spot(e.col1, e.row1) }
    this.selected()
  }

  selectAll() {
    const { rows, cols } = this.axes()
    const active = this.selection.active
    this.selection = { how: 'cells', active, anchor: this.spot(0, 0), focus: this.spot(cols.count - 1, rows.count - 1) }
    this.onSelect?.()
    this.touch()
  }

  // Goes to a place written as people write it: B7, A1:C3, Costs!B2
  goTo(text: string): boolean {
    const [k, more] = tokens(text.trim())
    if (k?.t !== 'ref' || more) return false
    const ref = readKept(keep(text.trim(), this.sheet, this.w))
    const e = ref && !('table' in ref) ? this.w.extent(ref, this.sheet) : undefined
    if (!e) return false
    this.open(e.sheet)
    this.selectRange(e)
    return true
  }

  // Typing

  // Starts typing in the active cell: over what is there when text is given
  edit(text?: string, where: Editing['where'] = 'cell') {
    if (this.readOnly) return
    const at = this.activeCell
    const now = text ?? this.w.editText(at)
    this.editing = { at, text: now, caret: [now.length, now.length], over: text !== undefined, where }
    this.onReveal?.(this.selection.active.c, this.selection.active.r)
    this.touch()
  }

  // The text box changed
  typed(text: string, caret: [number, number]) {
    if (!this.editing) return this.edit(text)
    this.editing = { ...this.editing, text, caret, pick: text === this.editing.text && caret[0] === caret[1] && caret[0] === this.editing.pick?.end ? this.editing.pick : undefined }
    this.onSelect?.()
    this.touch()
  }

  commit() {
    const e = this.editing
    if (!e) return
    this.editing = undefined
    if (e.at.sheet !== this.sheet) this.open(e.at.sheet)
    if (e.text !== this.w.editText(e.at)) this.w.type(e.at, e.text)
    this.onSelect?.()
    this.touch()
  }

  cancel() {
    const e = this.editing
    this.editing = undefined
    if (e && e.at.sheet !== this.sheet) this.open(e.at.sheet)
    this.onSelect?.()
    this.touch()
  }

  // Whether a cell pressed now is named in the formula being typed
  get picks(): boolean {
    const e = this.editing
    if (!e || !e.text.startsWith('=')) return false
    if (e.pick) return true
    if (e.caret[0] !== e.caret[1]) return false
    const [before, after] = [e.text.slice(0, e.caret[0]).trimEnd(), e.text.slice(e.caret[0])]
    return /[=(,;+\-*/^&<>:]$/.test(before) && !/^[\w$'"]/.test(after) && !inQuotes(before)
  }

  pick(c: number, r: number, extend = false, how: Reach = 'cells') {
    const e = this.editing
    if (!e || !this.picks) return
    const { rows, cols } = this.axes()
    const spot = { c: Math.max(0, Math.min(c, cols.count - 1)), r: Math.max(0, Math.min(r, rows.count - 1)) }
    const old = e.pick
    const anchor = extend && old && old.sheet === this.sheet ? old.anchor : spot
    how = extend && old ? old.how : how
    const [c0, c1, r0, r1] = [Math.min(anchor.c, spot.c), Math.max(anchor.c, spot.c), Math.min(anchor.r, spot.r), Math.max(anchor.r, spot.r)]
    const [x, y] = [this.spot(c0, r0), this.spot(c1, r1)]
    const corner = (s: Spot) => ({ ...(how === 'rows' ? {} : { col: s.col }), ...(how === 'cols' ? {} : { row: s.row }) })
    const single = how === 'cells' && c0 === c1 && r0 === r1
    const name = shownRef({ ...(this.sheet === e.at.sheet ? {} : { sheet: this.sheet }), from: corner(x), ...(single ? {} : { to: corner(y) }) }, e.at.sheet, this.w)
    const [start, end] = old ? [old.start, old.end] : e.caret
    const text = e.text.slice(0, start) + name + e.text.slice(end)
    const caret = start + name.length
    this.editing = { ...e, text, caret: [caret, caret], pick: { sheet: this.sheet, start, end: caret, how, anchor, focus: spot } }
    this.onReveal?.(how === 'rows' ? undefined : spot.c, how === 'cols' ? undefined : spot.r)
    this.touch()
  }

  // The cells a formula being typed names, each with its colour
  refs(e = this.editing): RefShown[] {
    if (!e?.text.startsWith('=')) return []
    const out: RefShown[] = []
    const colours = new Map<string, number>()
    let i = 1
    for (const k of tokens(e.text.slice(1))) {
      if (k.t === 'ref') {
        const kept = keep(k.text, e.at.sheet, this.w)
        const ref = readKept(kept)
        const at = ref && !('table' in ref) ? this.w.extent(ref, e.at.sheet) : undefined
        const key = kept.replaceAll('$', '')
        if (!colours.has(key)) colours.set(key, colours.size)
        out.push({ start: i, end: i + k.text.length, colour: colours.get(key)!, ...(at ? { at } : {}) })
      }
      i += k.text.length
    }
    return out
  }

  // The function whose arguments the caret is in
  get inside(): string | undefined {
    const e = this.editing
    if (!e?.text.startsWith('=')) return undefined
    const open: (string | undefined)[] = []
    let last: string | undefined
    for (const k of tokens(e.text.slice(1, e.caret[0]))) {
      if (k.t === 'open') open.push(last)
      if (k.t === 'close') open.pop()
      if (k.t !== 'space') last = k.t === 'name' ? k.text.toUpperCase() : undefined
    }
    return open.findLast((n) => n !== undefined)
  }

  // The word a function's name is being typed as
  get word(): { start: number; text: string } | undefined {
    const e = this.editing
    if (!e?.text.startsWith('=') || e.pick || e.caret[0] !== e.caret[1]) return undefined
    const before = e.text.slice(0, e.caret[0])
    const m = /[A-Za-z][A-Za-z0-9.]*$/.exec(before)
    if (!m || m.index === 0 || /[$!'A-Za-z0-9_.]/.test(before[m.index - 1]) || inQuotes(before) || /^[\w(]/.test(e.text.slice(e.caret[0]))) return undefined
    return { start: m.index, text: m[0].toUpperCase() }
  }

  useFunction(name: string) {
    const e = this.editing
    const word = this.word
    if (!e || !word) return
    const text = `${e.text.slice(0, word.start)}${name}(${e.text.slice(e.caret[0])}`
    const caret = word.start + name.length + 1
    this.editing = { ...e, text, caret: [caret, caret] }
    this.touch()
  }

  // A1, $A$1, A$1, $A1 and round again
  private turnFixed() {
    const e = this.editing!
    const ref = this.refs(e).find((r) => r.start <= e.caret[0] && r.end >= e.caret[0])
    if (!ref) return
    const kept = readKept(keep(e.text.slice(ref.start, ref.end), e.at.sheet, this.w))
    if (!kept || 'table' in kept) return
    const { colFixed: c, rowFixed: r } = kept.from
    const [nc, nr] = c && r ? [false, true] : r ? [true, false] : c ? [false, false] : [true, true]
    for (const corner of [kept.from, kept.to]) {
      if (!corner) continue
      corner.colFixed = nc && !!corner.col
      corner.rowFixed = nr && !!corner.row
    }
    const own = readKept(writeKept(kept))
    if (!own || 'table' in own) return
    const name = shownRef(own, e.at.sheet, this.w)
    const text = e.text.slice(0, ref.start) + name + e.text.slice(ref.end)
    const caret = ref.start + name.length
    this.editing = { ...e, text, caret: [caret, caret], pick: undefined }
    this.touch()
  }

  // Keys. True when it was one of the sheet's.

  key(k: Key): boolean {
    return this.editing ? this.keyTyping(k) : this.keyMoving(k)
  }

  private keyTyping(k: Key): boolean {
    const e = this.editing!
    switch (k.key) {
      case 'Escape':
        this.cancel()
        return true
      case 'Enter':
        if (k.alt || k.ctrl) {
          const text = `${e.text.slice(0, e.caret[0])}\n${e.text.slice(e.caret[1])}`
          this.editing = { ...e, text, caret: [e.caret[0] + 1, e.caret[0] + 1], pick: undefined }
          this.touch()
          return true
        }
        this.commit()
        this.next(0, k.shift ? -1 : 1)
        return true
      case 'Tab':
        this.commit()
        this.next(k.shift ? -1 : 1, 0)
        return true
      case 'F2':
        this.editing = { ...e, over: !e.over }
        this.touch()
        return true
      case 'F4':
        this.turnFixed()
        return true
    }
    const by = arrows[k.key]
    if (!by || k.alt || !e.over || e.where === 'bar') return false
    if (this.picks) {
      const from = e.pick?.sheet === this.sheet ? e.pick.focus : { c: this.selection.active.c, r: this.selection.active.r }
      const to = k.ctrl ? this.edge(from.c, from.r, by) : this.stepped(from.c, from.r, by)
      this.pick(to.c, to.r, k.shift)
      return true
    }
    if (k.shift || k.ctrl) return false
    this.commit()
    this.next(...by, true)
    return true
  }

  private keyMoving(k: Key): boolean {
    const { focus, active } = this.selection
    const from = k.shift ? focus : active
    const by = arrows[k.key]
    if (by) {
      if (k.alt) return false
      const to = k.ctrl ? this.edge(from.c, from.r, by) : this.stepped(from.c, from.r, by)
      this.select(to.c, to.r, k.shift)
      return true
    }
    const { rows, cols } = this.axes()
    const last = () => {
      let [c, r] = [0, 0]
      const l = this.w.layout(this.sheet)!
      for (const at of filled(this.w, { sheet: this.sheet, col0: 0, row0: 0, col1: cols.count - 1, row1: rows.count - 1 })) {
        c = Math.max(c, l.colAt.get(at.col)!)
        r = Math.max(r, l.rowAt.get(at.row)!)
      }
      return { c, r }
    }
    if (k.ctrl && !k.alt) {
      switch (k.key.toLowerCase()) {
        case 'home':
          this.select(cols.shown(0), rows.shown(0), k.shift)
          return true
        case 'end':
          this.select(last().c, last().r, k.shift)
          return true
        case 'a':
          this.selectAll()
          return true
        case ' ':
          this.selection = { ...this.selection, how: 'cols' }
          this.selected(false)
          return true
        case 'z':
          if (k.shift) this.redo()
          else this.undo()
          return true
        case 'y':
          this.redo()
          return true
        case 'b':
          this.toggle('b')
          return true
        case 'i':
          this.toggle('i')
          return true
        case 'u':
          this.toggle('u')
          return true
        case 'd':
          this.fillFrom('down')
          return true
        case 'r':
          this.fillFrom('right')
          return true
        case ';': {
          const d = new Date()
          this.edit(`${d.getMonth() + 1}/${d.getDate()}/${d.getFullYear()}`)
          return true
        }
        case 'enter':
          this.edit()
          return true
      }
      return false
    }
    switch (k.key) {
      case 'Enter':
        this.next(0, k.shift ? -1 : 1)
        return true
      case 'Tab':
        this.next(k.shift ? -1 : 1, 0)
        return true
      case 'Home':
        this.select(cols.shown(0), from.r, k.shift)
        return true
      case 'End': {
        const row = this.w.layout(this.sheet)!.rows[from.r]
        const at = this.w.layout(this.sheet)!.cols.findLastIndex((col) => this.w.held({ sheet: this.sheet, col, row }) !== undefined)
        this.select(cols.shown(at < 0 ? 0 : at), from.r, k.shift)
        return true
      }
      case 'PageUp':
      case 'PageDown': {
        if (k.alt) return false
        const by = Math.max(1, this.view.rows - rows.frozen - 1) * (k.key === 'PageUp' ? -1 : 1)
        this.select(from.c, rows.shown(from.r + by), k.shift)
        return true
      }
      case 'F2':
        this.edit()
        return true
      case ' ':
        if (!k.shift) return false
        this.selection = { ...this.selection, how: 'rows' }
        this.selected(false)
        return true
      case 'Backspace':
      case 'Delete':
        this.clear()
        return true
      case 'Escape':
        if (!this.marching) return false
        this.marching = undefined
        this.clip = undefined
        this.touch()
        return true
    }
    return false
  }

  private stepped(c: number, r: number, [dc, dr]: [number, number]) {
    const { rows, cols } = this.axes()
    return { c: dc ? cols.step(c, dc as 1 | -1) : c, r: dr ? rows.step(r, dr as 1 | -1) : r }
  }

  // With Ctrl: to the end of what stands together, else to the next thing
  private edge(c: number, r: number, by: [number, number]) {
    const has = (p: { c: number; r: number }) => {
      const l = this.w.layout(this.sheet)!
      return this.w.held({ sheet: this.sheet, col: l.cols[p.c], row: l.rows[p.r] }) !== undefined
    }
    let at = { c, r }
    let next = this.stepped(c, r, by)
    const same = (a: typeof at, b: typeof at) => a.c === b.c && a.r === b.r
    const together = has(at) && !same(at, next) && has(next)
    while (!same(at, next)) {
      if (together && !has(next)) return at
      at = next
      if (!together && has(at)) return at
      next = this.stepped(at.c, at.r, by)
    }
    return at
  }

  // After Enter or Tab: on through what is selected, or one cell on. Enter
  // after a run of Tabs goes back under where the run began.
  private next(dc: number, dr: number, plain = false) {
    const e = this.range
    const { active } = this.selection
    if (!this.one && !plain && this.selection.how === 'cells') {
      const { rows, cols } = this.axes()
      let [c, r] = [active.c, active.r]
      do {
        c += dc
        r += dr
        if (c > e.col1) [c, r] = [e.col0, r + 1]
        if (c < e.col0) [c, r] = [e.col1, r - 1]
        if (r > e.row1) [c, r] = [dr ? c + 1 : c, e.row0]
        if (r < e.row0) [c, r] = [dr ? c - 1 : c, e.row1]
        if (c > e.col1) c = e.col0
        if (c < e.col0) c = e.col1
      } while ((cols.size(c) === 0 || rows.size(r) === 0) && (c !== active.c || r !== active.r))
      this.selection = { ...this.selection, active: this.spot(c, r) }
      this.onReveal?.(c, r)
      this.onSelect?.()
      this.touch()
      return
    }
    const run = this.run
    const c = dr > 0 && run && run.r === active.r && !plain ? run.c : active.c
    const to = this.stepped(c, active.r, [dc, dr])
    this.select(to.c, to.r)
    if (dc && !plain) this.run = run && run.r === active.r ? run : { c: active.c, r: active.r }
  }

  // Changing

  private may(): boolean {
    return !this.readOnly
  }

  clear() {
    if (this.may()) clear(this.w, this.range)
  }

  undo() {
    if (this.may()) this.back(() => (this.w.linked ? this.w.linked.undo() : void this.w.undo.undo()))
  }

  redo() {
    if (this.may()) this.back(() => (this.w.linked ? this.w.linked.redo() : void this.w.undo.redo()))
  }

  get canUndo(): boolean {
    return this.w.linked?.canUndo ?? this.w.undo.canUndo()
  }

  get canRedo(): boolean {
    return this.w.linked?.canRedo ?? this.w.undo.canRedo()
  }

  // Goes to the linked table's cell that was changed back
  private back(f: () => CellId | undefined) {
    if (!this.show(f())) this.touch()
  }

  // Goes to a cell, wherever it now is
  show(at: CellId | undefined): boolean {
    const l = at && this.w.layout(at.sheet)
    const [c, r] = [l?.colAt.get(at!.col), l?.rowAt.get(at!.row)]
    if (!at || c === undefined || r === undefined) return false
    this.open(at.sheet)
    this.select(c, r)
    return true
  }

  // Puts a linked table in at the selection
  insertTable(kind: TableKind, name: string, params: Record<string, unknown>) {
    const linked = this.w.linked
    if (!this.may() || !linked) return
    const x = newId()
    const { col, row } = this.activeCell
    linked.insert(this.sheet, kind, name, params, { col, row }, x)
    this.show({ sheet: this.sheet, col, row: laneId(x, '_head') })
  }

  // The linked table one is in, and taking the whole of it out of the sheet;
  // what is in it stays its app's
  get tableHere(): string | undefined {
    return this.w.linked?.state(this.activeCell)?.name
  }

  takeOutTable() {
    const s = this.w.linked?.state(this.activeCell)
    if (!this.may() || !s) return
    this.w.linked!.removeRows(this.sheet, [laneId(s.table, '_head')])
    const l = this.w.layout(this.sheet)!
    this.select(Math.min(this.selection.active.c, l.cols.length - 1), Math.min(this.selection.active.r, l.rows.length - 1))
  }

  // What is proposed (80b-3)

  // Every proposal of the workbook, in order
  get proposed(): readonly Proposal[] {
    return (this.proposedNow ??= proposals(this.w))
  }

  proposal(at: CellId): Proposal | undefined {
    if (!this.proposed.length) return undefined
    this.proposedAt ??= new Map(this.proposed.map((p) => [`${p.at.sheet}!${p.at.col}.${p.at.row}`, p]))
    return this.proposedAt.get(`${at.sheet}!${at.col}.${at.row}`)
  }

  // What a cell would come to with them. A large workbook's are worked out
  // once the changes pause.
  comesTo(at: CellId): Value {
    if (!this.previewed || (this.stale && this.previewCost < 10)) this.work()
    return this.previewed!(at)
  }

  private work() {
    clearTimeout(this.previewLater)
    this.previewLater = undefined
    const from = performance.now()
    this.previewed = preview(this.w, this.proposed)
    this.previewCost = performance.now() - from
    this.stale = false
  }

  private again() {
    this.proposedNow = this.proposedAt = undefined
    this.stale = true
    if (!this.proposed.length) {
      this.previewed = undefined
      return
    }
    if (this.previewCost < 10 || this.previewLater) return
    this.previewLater = setTimeout(() => {
      this.work()
      this.touch()
    }, Math.max(300, 5 * this.previewCost))
  }

  take(which: readonly Proposal[]) {
    if (this.may()) take(this.w, which)
  }

  leave(which: readonly Proposal[]) {
    if (this.may()) leave(this.w, which)
  }

  // Those of the cells selected
  get proposedHere(): readonly Proposal[] {
    if (!this.proposed.length) return []
    const [l, r] = [this.w.layout(this.sheet)!, this.range]
    return this.proposed.filter((p) => {
      const [x, y] = [l.colAt.get(p.at.col)!, l.rowAt.get(p.at.row)!]
      return p.at.sheet === this.sheet && x >= r.col0 && x <= r.col1 && y >= r.row0 && y <= r.row1
    })
  }

  // Goes to the next one, or the one before
  toProposal(back = false) {
    const all = this.proposed
    if (!all.length) return
    const sheets = this.w.sheetIds()
    const place = (at: CellId) => {
      const l = this.w.layout(at.sheet)!
      return [sheets.indexOf(at.sheet), l.rowAt.get(at.row)!, l.colAt.get(at.col)!]
    }
    const here = place(this.activeCell)
    const after = (at: CellId) => {
      const p = place(at)
      const i = p.findIndex((n, k) => n !== here[k])
      return i < 0 ? 0 : p[i] - here[i]
    }
    this.show((back ? (all.findLast((p) => after(p.at) < 0) ?? all.at(-1)!) : (all.find((p) => after(p.at) > 0) ?? all[0])).at)
  }

  // Charts

  // Puts in a chart of what is selected, or of the block one is in
  insertChart() {
    if (!this.may()) return
    this.commit()
    const axes = this.axes()
    const id = putChart(this.w, this.sheet, this.range, this.selection.how, axes, this.view)
    const b = boxOf(this.w, this.sheet, id, axes)
    this.onReveal?.(axes.cols.at(b.x + b.w), axes.rows.at(b.y + b.h))
    this.onReveal?.(axes.cols.at(b.x), axes.rows.at(b.y))
    this.pickChart(id)
  }

  pickChart(id: string | undefined) {
    if (this.chart === id) return
    if (id) this.commit()
    this.chart = id
    this.touch()
  }

  // The cells of the chart one is at, when they are on this sheet
  get charted(): Extent | undefined {
    const chart = this.chart ? chartOf(this.chart, this.w.extra(this.sheet, this.chart)) : undefined
    const e = chart && chartCells(this.w, this.sheet, chart)
    return e?.sheet === this.sheet ? e : undefined
  }

  changeChart(id: string, patch: Partial<Omit<SheetChart, 'id'>>) {
    if (this.may()) changeChart(this.w, this.sheet, id, patch)
  }

  // Other cells for it, as a person writes them. False when they are none.
  chartFrom(id: string, text: string): boolean {
    const of = cellsFrom(this.w, this.sheet, text)
    const now = chartOf(id, this.w.extra(this.sheet, id))
    if (!of || !now || !this.may()) return false
    // one that showed nothing is guessed anew
    const next = { ...now, of }
    changeChart(this.w, this.sheet, id, figures(this.w, this.sheet, now)?.series.length ? { of } : { of, ...guess(this.w, chartCells(this.w, this.sheet, next)!) })
    return true
  }

  moveChart(id: string, to: Box) {
    if (this.may()) moveChart(this.w, this.sheet, id, to, this.axes())
  }

  removeChart(id: string) {
    if (!this.may()) return
    removeChart(this.w, this.sheet, id)
    this.pickChart(undefined)
  }

  get look(): Look {
    return this.w.look(this.activeCell)
  }

  style(patch: Partial<Record<keyof Look, unknown>>) {
    if (this.may()) style(this.w, this.range, this.selection.how, patch)
  }

  toggle(k: 'b' | 'i' | 'u' | 's' | 'wrap') {
    this.style({ [k]: this.look[k] ? undefined : true })
    if (k === 'wrap') this.fitRows()
  }

  border(lines: Lines) {
    if (this.may() && this.selection.how === 'cells') border(this.w, this.range, lines)
  }

  places(by: 1 | -1) {
    this.style({ n: morePlaces(this.look.n, by, this.w.value(this.activeCell)) })
  }

  // Rows or columns put in take the look of the ones before them
  insert(kind: 'rows' | 'cols', after: boolean) {
    if (!this.may()) return
    const e = this.range
    const [first, last] = kind === 'rows' ? [e.row0, e.row1] : [e.col0, e.col1]
    const at = after ? last + 1 : first
    const w = this.w
    w.change(() => {
      const l = w.layout(this.sheet)!
      const like = l[kind][Math.max(0, at - 1)]
      const ids = w.insert(this.sheet, kind, at, Math.min(last - first + 1, 1000))
      const lane = w.lane(this.sheet, kind, like)
      if (lane.look) w.setLane(this.sheet, kind, ids, { look: lane.look })
      for (const o of w.ownLooks(this.sheet)) {
        if ((kind === 'rows' ? o.row : o.col) !== like || !(kind === 'rows' ? l.colAt.has(o.col) : l.rowAt.has(o.row))) continue
        const { line: _line, ...look } = w.look(o)
        w.setLook(ids.map((id) => (kind === 'rows' ? { ...o, row: id } : { ...o, col: id })), look)
      }
    })
    const s = this.w.layout(this.sheet)!
    const n = last - first
    if (kind === 'rows') this.selection = { how: 'rows', active: this.spot(0, at), anchor: this.spot(0, at), focus: this.spot(0, Math.min(at + n, s.rows.length - 1)) }
    else this.selection = { how: 'cols', active: this.spot(at, 0), anchor: this.spot(at, 0), focus: this.spot(Math.min(at + n, s.cols.length - 1), 0) }
    this.selected()
  }

  remove(kind: 'rows' | 'cols') {
    if (!this.may()) return
    const e = this.range
    const l = this.w.layout(this.sheet)!
    const ids = kind === 'rows' ? l.rows.slice(e.row0, e.row1 + 1) : l.cols.slice(e.col0, e.col1 + 1)
    this.w.remove(this.sheet, kind, kind === 'rows' && this.w.linked ? this.w.linked.removeRows(this.sheet, ids) : ids)
    this.select(kind === 'rows' ? this.selection.active.c : e.col0, kind === 'rows' ? e.row0 : this.selection.active.r)
  }

  hide(kind: 'rows' | 'cols', hidden: boolean) {
    if (!this.may()) return
    const e = this.range
    const l = this.w.layout(this.sheet)!
    const ids = kind === 'rows' ? l.rows.slice(e.row0, e.row1 + 1) : l.cols.slice(e.col0, e.col1 + 1)
    if (hidden && ids.length >= l[kind].length) return
    this.w.setLane(this.sheet, kind, ids, { hidden })
  }

  // Whether any of what is selected is hidden
  hides(kind: 'rows' | 'cols'): boolean {
    const e = this.range
    const a = this.axes()[kind]
    const [from, to] = kind === 'rows' ? [e.row0, e.row1] : [e.col0, e.col1]
    if (to - from > 5000) return false
    for (let i = from; i <= to; i++) if (a.size(i) === 0) return true
    return false
  }

  // Drags selected rows or columns to before another
  move(kind: 'rows' | 'cols', at: number) {
    if (!this.may()) return
    const e = this.range
    const l = this.w.layout(this.sheet)!
    const [from, to] = kind === 'rows' ? [e.row0, e.row1] : [e.col0, e.col1]
    if (at >= from && at <= to + 1) return
    if (kind === 'rows' && this.w.linked && !this.w.linked.movable(this.sheet, l.rows.slice(from, to + 1))) return this.w.linked.onRefused?.(this.activeCell, 'The app keeps this table’s lines in their order')
    this.w.move(this.sheet, kind, l[kind].slice(from, to + 1), at)
  }

  resize(kind: 'rows' | 'cols', i: number, size: number) {
    if (!this.may()) return
    const e = this.range
    const l = this.w.layout(this.sheet)!
    // one of several whole ones selected sizes them all
    const [from, to] = kind === 'rows' ? [e.row0, e.row1] : [e.col0, e.col1]
    const ids = this.selection.how === kind && i >= from && i <= to ? l[kind].slice(from, to + 1) : [l[kind][i]]
    const [min, max] = kind === 'rows' ? [sizes.minRow, sizes.maxRow] : [sizes.minCol, sizes.maxCol]
    this.w.setLane(this.sheet, kind, ids, { size: Math.round(Math.max(min, Math.min(max, size))) })
  }

  // As wide as the widest thing in it; each of several selected by its own
  fit(i: number) {
    const measure = this.measure
    if (!measure || !this.may()) return
    const l = this.w.layout(this.sheet)!
    const e = this.range
    const [from, to] = this.selection.how === 'cols' && i >= e.col0 && i <= e.col1 ? [e.col0, e.col1] : [i, i]
    this.w.change(() => {
      for (let c = from; c <= to; c++) {
        let width = 0
        for (const at of filled(this.w, { sheet: this.sheet, col0: c, col1: c, row0: 0, row1: l.rows.length - 1 }).slice(0, 5000)) width = Math.max(width, measure(this.shown(at), this.w.look(at)))
        this.w.setLane(this.sheet, 'cols', [l.cols[c]], { size: width ? Math.round(Math.max(sizes.minCol, Math.min(sizes.maxCol, width + 14))) : null })
      }
    })
  }

  shown: (at: CellId) => string = () => ''
  lines?: (at: CellId, width: number) => number

  // Rows as tall as their wrapped text asks for; never shorter than now
  fitRows() {
    if (!this.lines || !this.may()) return
    const { cols, rows } = this.axes()
    const l = this.w.layout(this.sheet)!
    const need = new Map<number, number>()
    const e = this.range
    if (e.row1 - e.row0 > 2000) return
    for (const at of filled(this.w, e)) {
      if (!this.w.look(at).wrap) continue
      const [c, r] = [l.colAt.get(at.col)!, l.rowAt.get(at.row)!]
      need.set(r, Math.max(need.get(r) ?? 0, this.lines(at, cols.size(c)) * 18 + 6))
    }
    this.w.change(() => {
      for (const [r, h] of need) if (h > rows.size(r)) this.w.setLane(this.sheet, 'rows', [l.rows[r]], { size: Math.min(h, sizes.maxRow) })
    })
  }

  // Rows above and columns before the active cell stay in view; none when
  // they already do
  freeze(rows: number, cols: number) {
    if (this.may()) this.w.freeze(this.sheet, rows, cols)
  }

  // Copying

  copy(cut = false): Clip {
    const id = newId()
    this.clip = copy(this.w, this.range, id, cut && !this.readOnly)
    this.marching = this.range
    this.touch()
    return this.clip
  }

  paste(clip: Clip, what: PasteWhat = 'all') {
    if (!this.may()) return
    const lines = what === 'looks' ? undefined : this.newLines()
    if (lines) {
      lines(clip.cells.map((r) => r.map((x) => (x.k === undefined ? x.v : { f: x.k || keep(x.t ?? '', this.sheet, this.w) }))))
      return
    }
    const own = clip.id === this.clip?.id ? this.clip : undefined
    // what was copied here may have moved or changed since; its ids say so
    const out = paste(this.w, own ?? clip, this.range, what, !!own)
    if (own?.cut) {
      this.clip = undefined
      this.marching = undefined
    }
    if (out) this.selectRange(out)
  }

  pasteText(rows: string[][]) {
    if (!this.may()) return
    const lines = this.newLines()
    if (lines) {
      const l = this.w.layout(this.sheet)!
      const { active } = this.selection
      lines(rows.map((r) => r.map((text, i) => this.w.read({ sheet: this.sheet, col: l.cols[active.c + i], row: active.row }, text).content)))
      return
    }
    const out = pasteText(this.w, rows, this.range)
    if (out) this.selectRange(out)
  }

  // Where a linked table takes new lines
  private newLines() {
    const l = this.w.layout(this.sheet)!
    const e = this.range
    return this.w.linked?.newLines({ sheet: this.sheet, col: l.cols[e.col0], row: l.rows[e.row0] })
  }

  // Fills what is selected on to a larger block
  fillTo(to: Extent) {
    if (!this.may()) return
    fill(this.w, this.range, to)
    this.selectRange(to)
  }

  // Ctrl+D and Ctrl+R: the first row or column over the rest, as copied
  fillFrom(way: 'down' | 'right') {
    if (!this.may()) return
    const e = this.range
    const down = way === 'down'
    const single = down ? e.row0 === e.row1 : e.col0 === e.col1
    // one row alone takes the row above it
    const from = down ? { ...e, row0: single ? e.row0 - 1 : e.row0, row1: single ? e.row0 - 1 : e.row0 } : { ...e, col0: single ? e.col0 - 1 : e.col0, col1: single ? e.col0 - 1 : e.col0 }
    if (from.row0 < 0 || from.col0 < 0) return
    const to = down ? { ...e, row0: from.row0 + 1 } : { ...e, col0: from.col0 + 1 }
    paste(this.w, copy(this.w, from, 'fill'), to)
    this.touch()
  }

  // Σ: the sum of the numbers above, else of those before; of each column
  // under what is selected
  sum() {
    if (!this.may()) return
    const l = this.w.layout(this.sheet)!
    const number = (c: number, r: number) => c >= 0 && r >= 0 && typeof this.w.value({ sheet: this.sheet, col: l.cols[c], row: l.rows[r] }) === 'number'
    const e = this.range
    if (!this.one && this.selection.how === 'cells') {
      const s = this.stats
      if (s.numbers) {
        // under the block, or in its last row when that is empty
        const free = e.row1 > e.row0 && cellsOf(this.w, { ...e, row0: e.row1 }).every((at) => this.w.held(at) === undefined && this.w.lent?.(at.sheet, at.col, at.row) === undefined)
        const row = free ? e.row1 : e.row1 + 1
        if (row >= l.rows.length) this.w.insert(this.sheet, 'rows', l.rows.length, 1)
        const rows = this.w.layout(this.sheet)!.rows
        this.w.change(() => {
          for (let c = e.col0; c <= e.col1; c++) {
            let any = false
            for (let r = e.row0; r < row; r++) any ||= number(c, r)
            if (any) this.w.type({ sheet: this.sheet, col: l.cols[c], row: rows[row] }, `=SUM(${cellName(c, e.row0)}:${cellName(c, row - 1)})`)
          }
        })
        this.selectRange({ ...e, row0: row, row1: row })
        return
      }
    }
    const { c, r } = this.selection.active
    let from = r
    while (number(c, from - 1)) from--
    if (from < r) return this.edit(`=SUM(${cellName(c, from)}:${cellName(c, r - 1)})`)
    from = c
    while (number(from - 1, r)) from--
    if (from < c) return this.edit(`=SUM(${cellName(from, r)}:${cellName(c - 1, r)})`)
    this.edit('=SUM(')
  }

  // Finding: the next cell that shows the text, on this sheet and then the others
  find(text: string, back = false): boolean {
    const want = text.toLowerCase()
    if (!want) return false
    const sheets = this.w.sheetIds()
    const now = this.selection.active
    const start = sheets.indexOf(this.sheet)
    for (let n = 0; n <= sheets.length; n++) {
      const sheet = sheets[(((start + (back ? -n : n)) % sheets.length) + sheets.length) % sheets.length]
      const l = this.w.layout(sheet)!
      const hits: { c: number; r: number }[] = []
      for (const at of filled(this.w, { sheet, col0: 0, row0: 0, col1: l.cols.length - 1, row1: l.rows.length - 1 })) {
        const c = this.w.content(at)
        if (this.shown(at).toLowerCase().includes(want) || (typeof c === 'string' && c.toLowerCase().includes(want))) hits.push({ c: l.colAt.get(at.col)!, r: l.rowAt.get(at.row)! })
      }
      hits.sort((a, b) => a.r - b.r || a.c - b.c)
      const past = (h: { c: number; r: number }) => h.r - now.r || h.c - now.c
      const found = n === 0 ? (back ? hits.findLast((h) => past(h) < 0) : hits.find((h) => past(h) > 0)) : back ? hits.at(-1) : hits[0]
      if (!found) continue
      this.open(sheet)
      this.select(found.c, found.r)
      return true
    }
    return false
  }

  // What a screen reader is told
  get said(): string {
    const { active, how } = this.selection
    const e = this.range
    if (how === 'rows') return `Rows ${e.row0 + 1} to ${e.row1 + 1}`
    if (how === 'cols') return `Columns ${columnName(e.col0)} to ${columnName(e.col1)}`
    const at = this.activeCell
    const c = this.w.content(at)
    const block = this.one ? '' : `, ${cellName(e.col0, e.row0)} to ${cellName(e.col1, e.row1)} selected`
    return `${cellName(active.c, active.r)}, ${this.shown(at) || 'empty'}${typeof c === 'object' ? `, formula ${this.w.editText(at)}` : ''}${block}`
  }
}

const inQuotes = (text: string) => (text.replaceAll('""', '').split('"').length - 1) % 2 === 1
