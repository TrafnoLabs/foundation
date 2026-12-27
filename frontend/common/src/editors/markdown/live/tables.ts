// Tables in rendered Markdown (forge 170j-11): each is drawn as a table in
// place of its lines, and shows its Markdown while the cursor is in it. A
// block that takes the place of several lines must come from a state field,
// not from a view plugin as the rest of Live Preview does.

import { syntaxTree } from '@codemirror/language'
import { type EditorState, type Extension, Facet, type Range, StateField } from '@codemirror/state'
import { Decoration, type DecorationSet, EditorView, ViewPlugin, WidgetType } from '@codemirror/view'
import { pictureElement, pictureSource, type PictureOf, refreshPictures } from './pictures.ts'
import { type Cell, type Inline, tableModel, type TableModel } from './tableModel.ts'

// Marks over the text (a quoted passage, a discussion's highlight) that are
// drawn on the words of a table too
export const tableMarks = Facet.define<(state: EditorState) => DecorationSet>()

// What a table shows of a citation token ⟦n⟧, when the text has citations
export const tableCitation = Facet.define<(n: number) => HTMLElement>()

interface Mark {
  from: number
  to: number
  className: string
  attributes: Record<string, string>
}

interface Look {
  marks: Mark[]
  editable: boolean
  picture?: PictureOf
}

// Where each text drawn in a table is, from the table's start
const places = new WeakMap<Node, number>()

class TableWidget extends WidgetType {
  readonly source: string
  readonly model: TableModel
  readonly look: Look
  readonly key: string

  constructor(source: string, model: TableModel, look: Look) {
    super()
    this.source = source
    this.model = model
    this.look = look
    this.key = JSON.stringify([look.marks, look.editable, picturesIn(model).map((url) => pictureSource(url, look.picture))])
  }

  eq(other: TableWidget) {
    return other.source === this.source && other.key === this.key
  }

  get estimatedHeight() {
    return 34 * (this.model.rows.length + 1)
  }

  toDOM(view: EditorView) {
    const { align, head, rows } = this.model
    const box = document.createElement('div')
    box.className = 'cm-lp-table'
    const table = document.createElement('table')
    const columns = Math.max(align.length, head.length, ...rows.map((r) => r.length))
    const addRow = (to: HTMLElement, cells: Cell[], tag: 'th' | 'td') => {
      const tr = document.createElement('tr')
      for (let i = 0; i < columns; i++) {
        const td = document.createElement(tag)
        if (tag === 'th') (td as HTMLTableCellElement).scope = 'col'
        const side = align[i]
        if (side) td.style.textAlign = side
        const cell = cells[i]
        if (cell) {
          places.set(td, cell.at)
          this.draw(view, td, cell.content)
        }
        tr.append(td)
      }
      to.append(tr)
    }
    if (head.some((c) => c.content.length > 0)) addRow(table.createTHead(), head, 'th')
    const body = table.createTBody()
    for (const row of rows) addRow(body, row, 'td')
    box.append(table)
    return box
  }

  private draw(view: EditorView, to: HTMLElement, content: Inline[]) {
    for (const c of content) {
      switch (c.kind) {
        case 'text':
          this.text(view, to, c.text, c.at)
          break
        case 'break':
          to.append(document.createElement('br'))
          break
        case 'picture':
          to.append(pictureElement(view, { src: pictureSource(c.url, this.look.picture), alt: c.alt, title: c.title, opens: !this.look.editable }))
          break
        case 'link': {
          const link = document.createElement('span')
          link.className = 'cm-lp-link'
          link.dataset.href = c.url
          link.setAttribute('role', 'link')
          this.draw(view, link, c.children)
          to.append(link)
          break
        }
        case 'mark': {
          const plain = c.mark === 'tag' || c.mark === 'wikilink'
          const el = document.createElement(plain ? 'span' : c.mark)
          if (plain) el.className = `cm-lp-${c.mark}`
          this.draw(view, el, c.children)
          to.append(el)
        }
      }
    }
  }

  // A text, cut where a mark begins or ends and around its citations
  private text(view: EditorView, to: HTMLElement, text: string, at: number) {
    const cuts = new Set([0, text.length])
    const cite = view.state.facet(tableCitation).at(0)
    const cited = new Map<number, number>()
    if (cite) {
      for (const m of text.matchAll(/⟦(\d{1,3})⟧/g)) {
        cuts.add(m.index).add(m.index + m[0].length)
        cited.set(m.index, Number(m[1]))
      }
    }
    for (const m of this.look.marks) for (const x of [m.from - at, m.to - at]) if (x > 0 && x < text.length) cuts.add(x)
    const sorted = [...cuts].sort((a, b) => a - b)
    for (let i = 0; i + 1 < sorted.length; i++) {
      const [a, b] = [sorted[i], sorted[i + 1]]
      const n = cited.get(a)
      if (cite && n !== undefined) {
        to.append(cite(n))
        continue
      }
      let node: Node = document.createTextNode(text.slice(a, b))
      places.set(node, at + a)
      for (const m of this.look.marks) {
        if (m.from > at + a || m.to < at + b) continue
        const span = document.createElement('span')
        span.className = m.className
        for (const [name, value] of Object.entries(m.attributes)) span.setAttribute(name, value)
        span.append(node)
        node = span
      }
      to.append(node)
    }
  }

  // Where nothing is edited its words are selected as in any page, and only
  // its links, citations and marks are the editor's
  ignoreEvent(event: Event) {
    const target = event.target
    if (event.type === 'click') return false
    if (event.type === 'mousedown' && target instanceof Element && target.closest('.cm-citation, .cm-lp-link')) return false
    return !this.look.editable
  }
}

function picturesIn(model: TableModel): string[] {
  const out: string[] = []
  const look = (content: Inline[]) => {
    for (const c of content) {
      if (c.kind === 'picture') out.push(c.url)
      else if ('children' in c) look(c.children)
    }
  }
  for (const row of [model.head, ...model.rows]) for (const cell of row) if (cell) look(cell.content)
  return out
}

interface Found {
  from: number // the start of its first line
  to: number // the end of its last
  start: number // where the table itself begins
  source: string
  model: TableModel
}

interface Tables {
  found: Found[]
  marks: DecorationSet[]
  deco: DecorationSet
}

// Blocks that hold no table
const leaves = /^(Paragraph|ATXHeading\d|SetextHeading\d|FencedCode|CodeBlock|HTMLBlock|LinkReference|HorizontalRule)$/

function find(state: EditorState, before: Found[]): Found[] {
  const { doc } = state
  const known = new Map(before.map((t) => [t.source, t.model]))
  const found: Found[] = []
  syntaxTree(state).iterate({
    enter(node) {
      if (leaves.test(node.name)) return false
      if (node.name !== 'Table') return true
      const first = doc.lineAt(node.from)
      // On the line of a list's bullet it keeps its Markdown
      if (/[^\s>]/.test(doc.sliceString(first.from, node.from))) return false
      const source = doc.sliceString(node.from, node.to)
      const model = known.get(source) ?? tableModel(node.node, (a, b) => doc.sliceString(a, b))
      found.push({ from: first.from, to: doc.lineAt(node.to).to, start: node.from, source, model })
      return false
    },
  })
  return found
}

export function tables({ reveals, picture }: { reveals: (state: EditorState) => boolean; picture?: PictureOf }): Extension {
  const marksOf = (state: EditorState) => state.facet(tableMarks).map((get) => get(state))

  const draw = (state: EditorState, found: Found[], marks: DecorationSet[]): DecorationSet => {
    const editable = reveals(state)
    const out: Range<Decoration>[] = []
    for (const t of found) {
      if (editable && state.selection.ranges.some((r) => r.from <= t.to && r.to >= t.from)) continue
      const over: Mark[] = []
      for (const set of marks) {
        set.between(t.from, t.to, (from, to, { spec }) => {
          over.push({ from: from - t.start, to: to - t.start, className: spec.class ?? '', attributes: spec.attributes ?? {} })
        })
      }
      out.push(Decoration.replace({ widget: new TableWidget(t.source, t.model, { marks: over, editable, picture }), block: true }).range(t.from, t.to))
    }
    return Decoration.set(out)
  }

  const field = StateField.define<Tables>({
    create(state) {
      const found = find(state, [])
      const marks = marksOf(state)
      return { found, marks, deco: draw(state, found, marks) }
    },
    update(value, tr) {
      const { state, startState } = tr
      const text = tr.docChanged || syntaxTree(startState) !== syntaxTree(state)
      const marks = marksOf(state)
      const marked = marks.some((m, i) => m !== value.marks[i])
      const refreshed = tr.effects.some((e) => e.is(refreshPictures))
      if (!text && !marked && !refreshed && !tr.selection && reveals(state) === reveals(startState)) return value
      const found = text ? find(state, value.found) : value.found
      return { found, marks, deco: draw(state, found, marks) }
    },
    provide: (f) => EditorView.decorations.from(f, (t) => t.deco),
  })

  return [
    field,
    // A click in a table that may be edited puts the cursor where it was made
    EditorView.domEventHandlers({
      mousedown(event, view) {
        const box = (event.target as HTMLElement).closest?.('.cm-lp-table')
        if (!box || !reveals(view.state) || event.button !== 0 || (event.target as HTMLElement).closest('.cm-lp-link, .cm-citation')) return false
        if (event.target === box) return true // its scrollbar
        // Firefox has no such function: the cursor then goes to the table's start
        const caret = (document as Partial<Document>).caretRangeFromPoint?.call(document, event.clientX, event.clientY)
        const at = caret ? tablePos(view, caret.startContainer, caret.startOffset) : undefined
        view.dispatch({ selection: { anchor: at ?? view.posAtDOM(box) } })
        view.focus()
        event.preventDefault()
        return true
      },
    }),
  ]
}

// The place in the document of a point in a drawn table; undefined for one
// anywhere else
export function tablePos(view: EditorView, node: Node, offset: number): number | undefined {
  const box = (node instanceof Element ? node : node.parentElement)?.closest('.cm-lp-table')
  if (!box || !view.dom.contains(box)) return undefined
  const from = view.posAtDOM(box)
  const table = view.state.doc.lineAt(from)
  // The table begins after a quote's marks
  const start = from + (/^[\s>]*/.exec(table.text)?.[0].length ?? 0)
  if (node instanceof Text) {
    const at = places.get(node)
    return at === undefined ? undefined : start + at + offset
  }
  // Between two nodes: the end of the text before, else the start of the next
  const texts = document.createTreeWalker(box, NodeFilter.SHOW_TEXT)
  const point = document.createRange()
  point.setStart(node, offset)
  let last: Text | undefined
  for (let t = texts.nextNode() as Text | null; t; t = texts.nextNode() as Text | null) {
    if (!places.has(t)) continue
    if (point.comparePoint(t, 0) >= 0) return last ? start + places.get(last)! + last.length : start + places.get(t)!
    last = t
  }
  return last && start + places.get(last)! + last.length
}

// What is selected inside one drawn table, which the editor does not know of
export function tableSelection(view: EditorView): { from: number; to: number } | undefined {
  const sel = window.getSelection()
  if (!sel || sel.isCollapsed || !sel.anchorNode || !sel.focusNode) return undefined
  const a = tablePos(view, sel.anchorNode, sel.anchorOffset)
  const b = tablePos(view, sel.focusNode, sel.focusOffset)
  if (a === undefined || b === undefined || a === b) return undefined
  return { from: Math.min(a, b), to: Math.max(a, b) }
}

// Hears a selection made inside a drawn table, for whoever follows the
// editor's own selection
export function onTableSelection(report: (from: number, to: number) => void): Extension {
  return ViewPlugin.define((view) => {
    const read = () => {
      const s = tableSelection(view)
      if (s) report(s.from, s.to)
    }
    view.dom.addEventListener('mouseup', read)
    return { destroy: () => view.dom.removeEventListener('mouseup', read) }
  })
}
