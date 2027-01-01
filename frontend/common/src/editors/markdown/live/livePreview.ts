// Obsidian's Live Preview: markdown syntax is hidden and rendered in place on
// every line the selection is not on, and revealed for editing on the lines
// it is on.

import { syntaxTree } from '@codemirror/language'
import type { EditorState, Extension, Range } from '@codemirror/state'
import {
  Decoration,
  type DecorationSet,
  EditorView,
  ViewPlugin,
  type ViewUpdate,
  WidgetType,
} from '@codemirror/view'
import type { SyntaxNode, SyntaxNodeRef } from '@lezer/common'
import { loweredRanges } from '../../../components/markdown/headingCase.ts'
import { openOutside } from '../../../components/markdown/links.ts'
import { pictureSource, type PictureOf, PictureWidget, refreshPictures } from './pictures.ts'
import { titleOf } from './tableModel.ts'
import { tables } from './tables.ts'

const hidden = Decoration.replace({})
const lowered = Decoration.mark({ class: 'cm-lp-lowered' })

// What a heading shows of its line: code, addresses and marks are blanked, so
// that every letter keeps its place
const notWords = new Set(['HeaderMark', 'InlineCode', 'URL', 'Autolink', 'Image', 'LinkTitle', 'Tag'])
function headingWords(state: EditorState, node: SyntaxNodeRef): string {
  let text = state.sliceDoc(node.from, node.to)
  node.node.cursor().iterate((n) => {
    if (!notWords.has(n.name)) return
    text = text.slice(0, n.from - node.from) + ' '.repeat(n.to - n.from) + text.slice(n.to - node.from)
    return false
  })
  return text
}

class CheckboxWidget extends WidgetType {
  readonly checked: boolean

  constructor(checked: boolean) {
    super()
    this.checked = checked
  }

  eq(other: CheckboxWidget) {
    return other.checked === this.checked
  }

  toDOM(view: EditorView) {
    const input = document.createElement('input')
    input.type = 'checkbox'
    input.className = 'cm-lp-checkbox'
    input.checked = this.checked
    input.onmousedown = (event) => event.preventDefault()
    input.onclick = () => {
      // The marker is "[ ]" or "[x]"; toggle the character inside it
      const pos = view.posAtDOM(input) + 1
      view.dispatch({ changes: { from: pos, to: pos + 1, insert: this.checked ? ' ' : 'x' } })
    }
    return input
  }

  ignoreEvent() {
    return true
  }
}

class TextWidget extends WidgetType {
  readonly text: string
  readonly className: string

  constructor(text: string, className: string) {
    super()
    this.text = text
    this.className = className
  }

  eq(other: TextWidget) {
    return other.text === this.text && other.className === this.className
  }

  toDOM() {
    const span = document.createElement('span')
    span.className = this.className
    span.textContent = this.text
    return span
  }
}

class HorizontalRuleWidget extends WidgetType {
  eq() {
    return true
  }

  toDOM() {
    const hr = document.createElement('hr')
    hr.className = 'cm-lp-hr'
    return hr
  }
}

const calloutIcons: Record<string, string> = {
  note: '✎',
  info: 'ℹ',
  tip: '💡',
  success: '✔',
  question: '?',
  warning: '⚠',
  danger: '⚡',
  error: '✖',
  bug: '🐞',
  example: '☰',
  quote: '❝',
}

const calloutPattern = /^(\s*>\s*)\[!(\w+)\][+-]?(\s*)(.*)$/

// The line numbers the selection touches
function activeLines(state: EditorState): Set<number> {
  const lines = new Set<number>()
  for (const range of state.selection.ranges) {
    const last = state.doc.lineAt(range.to).number
    for (let n = state.doc.lineAt(range.from).number; n <= last; n++) lines.add(n)
  }
  return lines
}

function buildDecorations(view: EditorView, revealSelection: boolean, picture?: PictureOf): DecorationSet {
  const { state } = view
  const doc = state.doc
  const active = revealSelection ? activeLines(state) : new Set<number>()
  const isActive = (pos: number) => active.has(doc.lineAt(pos).number)
  const decorations: Range<Decoration>[] = []

  const lineClass = (from: number, to: number, className: string) => {
    for (let n = doc.lineAt(from).number, last = doc.lineAt(to).number; n <= last; n++) {
      decorations.push(Decoration.line({ class: className }).range(doc.line(n).from))
    }
  }

  // Hides a mark and, for block marks like "# " and "> ", the space after it
  const hide = (from: number, to: number, withSpace = false) => {
    if (withSpace && doc.sliceString(to, to + 1) === ' ') to++
    if (from < to) decorations.push(hidden.range(from, to))
  }

  const enter = (node: SyntaxNodeRef): boolean | void => {
    const name = node.name
    const heading = /^ATXHeading(\d)$/.exec(name)
    if (heading) {
      lineClass(node.from, node.from, `cm-lp-h${heading[1]}`)
      // Typed in capitals, it reads in mixed case (forge 099-141)
      if (!isActive(node.from)) for (const r of loweredRanges(headingWords(state, node))) decorations.push(lowered.range(node.from + r.from, node.from + r.to))
      return
    }

    switch (name) {
      case 'HeaderMark':
        if (!isActive(node.from)) hide(node.from, node.to, true)
        return
      case 'EmphasisMark':
      case 'StrikethroughMark':
      case 'WikiLinkMark':
        if (!isActive(node.from)) hide(node.from, node.to)
        return
      case 'CodeMark':
        // Inline code backticks only; fences stay visible
        if (node.node.parent?.name === 'InlineCode' && !isActive(node.from)) hide(node.from, node.to)
        return
      case 'QuoteMark':
        if (!isActive(node.from)) hide(node.from, node.to, true)
        return
      case 'Blockquote': {
        const first = doc.lineAt(node.from)
        const callout = calloutPattern.exec(first.text)
        if (!callout) {
          lineClass(node.from, node.to, 'cm-lp-quote')
          return
        }
        const type = callout[2].toLowerCase()
        lineClass(node.from, node.to, `cm-lp-callout cm-lp-callout-${type}`)
        lineClass(first.from, first.from, 'cm-lp-callout-title')
        if (!isActive(first.from)) {
          // Replace "> [!type] " with the callout's icon, and its type when there is no title
          const start = first.from + callout[1].length
          const end = first.from + first.text.length - callout[4].length
          const label = `${calloutIcons[type] ?? calloutIcons.note} ${callout[4] ? '' : type[0].toUpperCase() + type.slice(1)}`
          decorations.push(Decoration.replace({ widget: new TextWidget(label, 'cm-lp-callout-label') }).range(start, end))
          hide(first.from, start)
        }
        return
      }
      case 'FencedCode':
        lineClass(node.from, node.to, 'cm-lp-codeblock')
        return
      case 'Link': {
        if (isActive(node.from)) return
        const marks = node.node.getChildren('LinkMark')
        if (marks.length < 2) return
        // [text](url "title"): hide everything but the text
        decorations.push(Decoration.mark({ class: 'cm-lp-link' }).range(marks[0].to, marks[1].from))
        hide(marks[0].from, marks[0].to)
        hide(marks[1].from, node.to)
        return false
      }
      case 'WikiLink': {
        if (isActive(node.from)) return
        // [[Target|alias]] shows only the alias
        const inner = doc.sliceString(node.from + 2, node.to - 2)
        const bar = inner.indexOf('|')
        if (bar >= 0) hide(node.from + 2, node.from + 3 + bar)
        decorations.push(Decoration.mark({ class: 'cm-lp-wikilink' }).range(node.from, node.to))
        return
      }
      case 'Tag':
        decorations.push(Decoration.mark({ class: 'cm-lp-tag' }).range(node.from, node.to))
        return
      case 'Image': {
        if (isActive(node.from)) return
        const url = node.node.getChild('URL')
        const marks = node.node.getChildren('LinkMark')
        if (!url || marks.length < 2) return
        const alt = doc.sliceString(marks[0].to, marks[1].from)
        const widget = new PictureWidget({
          src: pictureSource(doc.sliceString(url.from, url.to), picture),
          alt,
          title: titleOf(node.node, (from, to) => doc.sliceString(from, to)),
          opens: !revealSelection,
        })
        decorations.push(Decoration.replace({ widget }).range(node.from, node.to))
        return false
      }
      case 'Table':
        // Drawn by tables.ts while the selection is not in it
        if (revealSelection && state.selection.ranges.some((r) => r.from <= doc.lineAt(node.to).to && r.to >= doc.lineAt(node.from).from)) return
        return false
      case 'HorizontalRule':
        if (!isActive(node.from)) {
          decorations.push(Decoration.replace({ widget: new HorizontalRuleWidget() }).range(node.from, node.to))
        }
        return
      case 'ListMark': {
        const item = node.node.parent
        if (item?.parent?.name !== 'BulletList' || isActive(node.from)) return
        if (item.getChild('Task')) hide(node.from, node.to, true)
        else decorations.push(Decoration.replace({ widget: new TextWidget('•', 'cm-lp-bullet') }).range(node.from, node.to))
        return
      }
      case 'TaskMarker':
        if (!isActive(node.from)) {
          const checked = doc.sliceString(node.from + 1, node.from + 2).toLowerCase() === 'x'
          decorations.push(Decoration.replace({ widget: new CheckboxWidget(checked) }).range(node.from, node.to))
          if (checked) {
            const line = doc.lineAt(node.to)
            if (node.to + 1 < line.to) {
              decorations.push(Decoration.mark({ class: 'cm-lp-task-done' }).range(node.to + 1, line.to))
            }
          }
        }
        return
    }
  }

  for (const { from, to } of view.visibleRanges) {
    syntaxTree(state).iterate({ from, to, enter })
  }
  return Decoration.set(decorations, true)
}

// revealSelection: false renders every line, for read-only text such as
// chat replies; so is a text that cannot be edited now
// onLink, when given, hears a plain click on a rendered link first; true
// means it followed it (the chat's workbench: links, forge 06g)
// picture says where a relative picture is loaded from (forge 170j-11)
export function livePreview({ revealSelection = true, onLink, picture }: {
  revealSelection?: boolean
  onLink?: (url: string, modified: boolean) => boolean
  picture?: PictureOf
} = {}): Extension {
  const reveals = (state: EditorState) => revealSelection && !state.readOnly
  const plugin = ViewPlugin.fromClass(
    class {
      decorations: DecorationSet

      constructor(view: EditorView) {
        this.decorations = buildDecorations(view, reveals(view.state), picture)
      }

      update(update: ViewUpdate) {
        if (
          update.docChanged ||
          update.selectionSet ||
          update.viewportChanged ||
          syntaxTree(update.startState) !== syntaxTree(update.state) ||
          reveals(update.startState) !== reveals(update.state) ||
          update.transactions.some((tr) => tr.effects.some((e) => e.is(refreshPictures)))
        ) {
          this.decorations = buildDecorations(update.view, reveals(update.state), picture)
        }
      }
    },
    {
      decorations: (plugin) => plugin.decorations,
      eventHandlers: {
        // Ctrl/Cmd-click follows a rendered link, and a plain click where
        // nothing is edited; onLink may take a plain one. Only an address
        // that is safe to open is (forge 68z-1)
        mousedown(event, view) {
          const link = (event.target as HTMLElement).closest<HTMLElement>('.cm-lp-link')
          const modified = event.ctrlKey || event.metaKey
          if (!modified && (!link || (!onLink && reveals(view.state)))) return false
          const href = link ? link.dataset.href ?? linkAt(view, link) : addressAt(view, event)
          if (!href) return false
          if (onLink?.(href, modified)) {
            event.preventDefault()
            return true
          }
          if (!modified && reveals(view.state)) return false
          if (openOutside(href)) event.preventDefault()
          return true
        },
      },
    },
  )
  return [plugin, tables({ reveals, picture })]
}

// The address under the pointer where the text shows its Markdown, or an
// address written out (forge 099-174)
function addressAt(view: EditorView, event: MouseEvent): string | undefined {
  const pos = view.posAtCoords({ x: event.clientX, y: event.clientY })
  if (pos === null) return undefined
  for (let node: SyntaxNode | null = syntaxTree(view.state).resolveInner(pos, 1); node; node = node.parent) {
    if (node.name !== 'Link' && node.name !== 'URL') continue
    const url = node.name === 'URL' ? node : node.getChild('URL')
    return url ? view.state.sliceDoc(url.from, url.to) : undefined
  }
  return undefined
}

// The address of a link the text shows
function linkAt(view: EditorView, link: HTMLElement): string | undefined {
  let node = syntaxTree(view.state).resolveInner(view.posAtDOM(link), 1)
  while (node.name !== 'Link' && node.parent) node = node.parent
  const url = node.getChild('URL')
  return url ? view.state.sliceDoc(url.from, url.to) : undefined
}
