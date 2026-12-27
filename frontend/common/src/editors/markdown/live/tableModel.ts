// A GitHub Markdown table read from the syntax tree (forge 170j-11): its
// columns' alignment and its cells as what is drawn in them. Positions are
// from the table's start, so that a table which only moved in its file is
// the same table.

import type { SyntaxNode } from '@lezer/common'

export type Align = 'left' | 'center' | 'right' | undefined

export type Inline =
  | { kind: 'text'; at: number; text: string }
  | { kind: 'break' }
  | { kind: 'mark'; mark: 'strong' | 'em' | 'del' | 'code' | 'tag' | 'wikilink'; children: Inline[] }
  | { kind: 'link'; url: string; children: Inline[] }
  | { kind: 'picture'; url: string; alt: string; title: string }

export interface Cell {
  at: number
  content: Inline[]
}

export interface TableModel {
  align: Align[]
  head: Cell[]
  rows: Cell[][]
}

type Slice = (from: number, to: number) => string

// What the marks of a formatted node are called, which are not drawn
const marks = new Set(['EmphasisMark', 'StrikethroughMark', 'CodeMark', 'LinkMark', 'WikiLinkMark', 'QuoteMark'])
const formats = { StrongEmphasis: 'strong', Emphasis: 'em', Strikethrough: 'del', InlineCode: 'code', Tag: 'tag' } as const

export function tableModel(table: SyntaxNode, slice: Slice): TableModel {
  const model: TableModel = { align: [], head: [], rows: [] }
  for (let node = table.firstChild; node; node = node.nextSibling) {
    if (node.name === 'TableDelimiter') model.align = alignment(slice(node.from, node.to))
    else if (node.name === 'TableHeader') model.head = cellsOf(node, table.from, slice)
    else if (node.name === 'TableRow') model.rows.push(cellsOf(node, table.from, slice))
  }
  return model
}

function alignment(row: string): Align[] {
  return row
    .replace(/^\s*\|/, '')
    .replace(/\|\s*$/, '')
    .split('|')
    .map((c) => {
      const s = c.trim()
      const right = s.endsWith(':')
      return s.startsWith(':') ? (right ? 'center' : 'left') : right ? 'right' : undefined
    })
}

// The parser leaves an empty cell out, so columns are counted by their pipes
function cellsOf(row: SyntaxNode, base: number, slice: Slice): Cell[] {
  const cells: Cell[] = []
  let column = 0
  for (let node = row.firstChild; node; node = node.nextSibling) {
    if (node.name === 'TableDelimiter') {
      if (node.from === row.from) continue // the pipe a row begins with
      cells[column] ??= { at: node.from - base, content: [] }
      column++
    } else if (node.name === 'TableCell') {
      cells[column] = { at: node.from - base, content: inline(node, node.from, node.to, base, slice) }
    }
  }
  return cells
}

function inline(parent: SyntaxNode, from: number, to: number, base: number, slice: Slice): Inline[] {
  const out: Inline[] = []
  // In a table a pipe is escaped even inside code
  const text = (a: number, b: number) => {
    const all = slice(a, b)
    let start = 0
    for (let i = all.indexOf('\\|'); i >= 0; i = all.indexOf('\\|', i + 2)) {
      if (i > start) out.push({ kind: 'text', at: a + start - base, text: all.slice(start, i) })
      start = i + 1
    }
    if (start < all.length) out.push({ kind: 'text', at: a + start - base, text: all.slice(start) })
  }
  const within = (node: SyntaxNode, a = node.from, b = node.to) => inline(node, a, b, base, slice)
  let at = from
  for (let node = parent.firstChild; node; node = node.nextSibling) {
    if (node.to <= from) continue
    if (node.from >= to) break
    if (node.from > at) text(at, node.from)
    at = node.to
    const linkMarks = node.name === 'Link' || node.name === 'Image' ? node.getChildren('LinkMark') : []
    const url = node.getChild('URL')
    if (marks.has(node.name)) continue
    if (node.name in formats) {
      out.push({ kind: 'mark', mark: formats[node.name as keyof typeof formats], children: within(node) })
    } else if (node.name === 'Link' && url && linkMarks.length > 1) {
      out.push({ kind: 'link', url: slice(url.from, url.to), children: within(node, linkMarks[0].to, linkMarks[1].from) })
    } else if (node.name === 'Image' && url && linkMarks.length > 1) {
      out.push({ kind: 'picture', url: slice(url.from, url.to), alt: slice(linkMarks[0].to, linkMarks[1].from), title: titleOf(node, slice) })
    } else if (node.name === 'WikiLink') {
      // [[Target|alias]] shows only the alias, its pipe escaped in a table
      const inner = slice(node.from + 2, node.to - 2)
      const bar = inner.lastIndexOf('|')
      out.push({ kind: 'mark', mark: 'wikilink', children: [{ kind: 'text', at: node.from + 3 + bar - base, text: inner.slice(bar + 1) }] })
    } else if (node.name === 'Autolink' && url) {
      out.push({ kind: 'link', url: slice(url.from, url.to), children: [{ kind: 'text', at: url.from - base, text: slice(url.from, url.to) }] })
    } else if (node.name === 'URL') {
      out.push({ kind: 'link', url: slice(node.from, node.to), children: [{ kind: 'text', at: node.from - base, text: slice(node.from, node.to) }] })
    } else if (node.name === 'Escape') {
      out.push({ kind: 'text', at: node.from + 1 - base, text: slice(node.from + 1, node.to) })
    } else if (node.name === 'HTMLTag' && /^<br\s*\/?>$/i.test(slice(node.from, node.to))) {
      out.push({ kind: 'break' })
    } else {
      text(node.from, node.to)
    }
  }
  if (at < to) text(at, to)
  return out
}

// A link's or picture's title, without its quotes
export function titleOf(node: SyntaxNode, slice: Slice): string {
  const title = node.getChild('LinkTitle')
  return title ? slice(title.from + 1, title.to - 1).replace(/\\([\\"'()])/g, '$1') : ''
}
