// A message's Markdown as a small tree to draw (forge 68z-1). Unlike a
// document's, a new line is a new line, indented text is not code, a line of
// dashes makes no heading of the one before, and HTML and entities are the
// characters typed. What is not Markdown stays as it was written. Kept free
// of React, so yarn test runs it.

import { GFM, parser } from '@lezer/markdown'
import type { SyntaxNode } from '@lezer/common'
import { mixedCase } from './headingCase.ts'
import { safeHref } from './links.ts'

export type Inline =
  | string
  | { t: 'b' | 'i' | 's'; c: Inline[] }
  | { t: 'a'; href: string; c: Inline[] }
  | { t: 'img'; src: string; alt: string }
  | { t: 'code'; text: string }
  | { t: 'br' }

export interface Item {
  checked?: boolean
  b: Block[]
}

export type Block =
  | { t: 'p'; c: Inline[] }
  | { t: 'h'; level: number; c: Inline[] }
  | { t: 'quote'; b: Block[] }
  | { t: 'ul'; items: Item[] }
  | { t: 'ol'; start: number; items: Item[] }
  | { t: 'code'; lang: string; text: string }
  | { t: 'hr' }
  | { t: 'table'; head: Inline[][]; rows: Inline[][][] }

const messageParser = parser.configure([GFM, { remove: ['IndentedCode', 'SetextHeading', 'LinkReference', 'HTMLBlock', 'Entity'] }])

const marks: Record<string, 'b' | 'i' | 's'> = { StrongEmphasis: 'b', Emphasis: 'i', Strikethrough: 's' }
const dropped = new Set(['EmphasisMark', 'StrikethroughMark', 'QuoteMark', 'HeaderMark', 'TaskMarker'])

export function messageTree(text: string): Block[] {
  const src = text.replace(/\r\n?/g, '\n')
  return blocks(messageParser.parse(src).topNode, src)
}

function* children(node: SyntaxNode): Generator<SyntaxNode> {
  for (let n = node.firstChild; n; n = n.nextSibling) yield n
}

function blocks(node: SyntaxNode, src: string): Block[] {
  const out: Block[] = []
  for (const n of children(node)) {
    const heading = /^ATXHeading(\d)$/.exec(n.name)
    if (heading) out.push({ t: 'h', level: Number(heading[1]), c: trimmed(inline(n, src)) })
    else if (n.name === 'Paragraph' || n.name === 'Task') out.push({ t: 'p', c: trimmed(inline(n, src)) })
    else if (n.name === 'Blockquote') out.push({ t: 'quote', b: blocks(n, src) })
    else if (n.name === 'BulletList') out.push({ t: 'ul', items: items(n, src) })
    else if (n.name === 'OrderedList') {
      const mark = n.getChild('ListItem')?.getChild('ListMark')
      out.push({ t: 'ol', start: mark ? parseInt(src.slice(mark.from, mark.to), 10) : 1, items: items(n, src) })
    } else if (n.name === 'FencedCode') {
      const info = n.getChild('CodeInfo')
      const code = n.getChildren('CodeText').map((c) => src.slice(c.from, c.to)).join('')
      out.push({ t: 'code', lang: info ? src.slice(info.from, info.to).trim().split(/\s/)[0] : '', text: code })
    } else if (n.name === 'HorizontalRule') out.push({ t: 'hr' })
    else if (n.name === 'Table') {
      const cells = (row: SyntaxNode) => cellsOf(row, src)
      const header = n.getChild('TableHeader')
      out.push({ t: 'table', head: header ? cells(header) : [], rows: n.getChildren('TableRow').map(cells) })
    }
  }
  return out
}

// A row's cells, an empty one between two bars included (the parser gives
// it no node)
function cellsOf(row: SyntaxNode, src: string): Inline[][] {
  const out: Inline[][] = []
  let cell: Inline[] | undefined
  let bars = 0
  for (const n of children(row)) {
    if (n.name === 'TableCell') cell = trimmed(inline(n, src))
    else if (n.name === 'TableDelimiter') {
      if (cell || bars > 0) out.push(cell ?? [])
      cell = undefined
      bars++
    }
  }
  if (cell) out.push(cell)
  return out
}

function items(list: SyntaxNode, src: string): Item[] {
  return list.getChildren('ListItem').map((item) => {
    const task = item.getChild('Task')?.getChild('TaskMarker')
    return { ...(task ? { checked: /x/i.test(src.slice(task.from, task.to)) } : {}), b: blocks(item, src) }
  })
}

// push adds text, its new lines as breaks without the spaces around them
function push(out: Inline[], text: string) {
  text.split('\n').forEach((line, i) => {
    let s = line
    if (i > 0) {
      const last = out[out.length - 1]
      if (typeof last === 'string') out[out.length - 1] = last.trimEnd()
      out.push({ t: 'br' })
    }
    const before = out[out.length - 1]
    if (typeof before === 'object' && before.t === 'br') s = s.trimStart()
    if (!s) return
    if (typeof out[out.length - 1] === 'string') out[out.length - 1] += s
    else out.push(s)
  })
}

function inline(node: SyntaxNode, src: string): Inline[] {
  const out: Inline[] = []
  let at = node.from
  for (const n of children(node)) {
    push(out, src.slice(at, n.from))
    at = n.to
    const raw = src.slice(n.from, n.to)
    const mark = marks[n.name]
    if (mark) out.push({ t: mark, c: inline(n, src) })
    else if (dropped.has(n.name)) continue
    else if (n.name === 'InlineCode') out.push({ t: 'code', text: codeOf(n, src) })
    else if (n.name === 'Escape') push(out, raw.slice(1))
    else if (n.name === 'HardBreak') push(out, '\n')
    else if (n.name === 'Link' || n.name === 'Image') linked(out, n, src)
    else if (n.name === 'Autolink' || n.name === 'URL') {
      const shown = n.name === 'Autolink' ? raw.slice(1, -1) : raw
      const href = safeHref(/^[\w+.-]+:/.test(shown) ? shown : shown.includes('@') && !shown.includes('/') ? 'mailto:' + shown : 'https://' + shown)
      if (href) out.push({ t: 'a', href, c: [shown] })
      else push(out, raw)
    } else push(out, raw)
  }
  push(out, src.slice(at, node.to))
  return out
}

function linked(out: Inline[], n: SyntaxNode, src: string) {
  const raw = src.slice(n.from, n.to)
  const url = n.getChild('URL')
  const [open, close] = n.getChildren('LinkMark')
  const href = url && safeHref(src.slice(url.from, url.to).replace(/^<|>$/g, '').replace(/\\([!-/:-@[-`{-~])/g, '$1'))
  if (!href || !close) {
    push(out, raw) // [1], [ ] and an address nothing should open
    return
  }
  if (n.name === 'Image') {
    out.push({ t: 'img', src: href, alt: src.slice(open.to, close.from) })
    return
  }
  const label: Inline[] = []
  let at = open.to
  for (const c of children(n)) {
    if (c.from < open.to || c.to > close.from) continue
    push(label, src.slice(at, c.from))
    at = c.to
    const mark = marks[c.name]
    if (mark) label.push({ t: mark, c: inline(c, src) })
    else if (c.name === 'InlineCode') label.push({ t: 'code', text: codeOf(c, src) })
    else push(label, c.name === 'Escape' ? src.slice(c.from + 1, c.to) : src.slice(c.from, c.to))
  }
  push(label, src.slice(at, close.from))
  out.push({ t: 'a', href, c: label.length > 0 ? label : [href] })
}

function codeOf(n: SyntaxNode, src: string): string {
  const [open, close] = n.getChildren('CodeMark')
  const text = src.slice(open.to, close.from).replace(/\n/g, ' ')
  return /^ .*[^ ].* $/.test(text) ? text.slice(1, -1) : text // `` ` `` is a backtick
}

// A heading typed in capitals reads in mixed case, its code and the addresses
// in it excepted. For drawing only: the message editor writes the tree back
export function headingCase(c: Inline[]): Inline[] {
  const plain = (x: Inline): x is string => typeof x === 'string'
  const pieces: string[] = []
  const collect = (list: Inline[]) => {
    for (const x of list) {
      if (plain(x)) pieces.push(x)
      else if (x.t === 'br') pieces.push(' ')
      else if ('c' in x && !address(x)) collect(x.c)
    }
  }
  collect(c)
  const shown = mixedCase(pieces)
  let at = 0
  const put = (list: Inline[]): Inline[] => list.map((x) => {
    if (plain(x)) return shown[at++]
    if (x.t === 'br') at++
    else if ('c' in x && !address(x)) return { ...x, c: put(x.c) }
    return x
  })
  return put(c)
}

const address = (x: Inline) => typeof x === 'object' && x.t === 'a' && x.c.length === 1 && typeof x.c[0] === 'string' && x.href.endsWith(x.c[0])

function trimmed(c: Inline[]): Inline[] {
  const out = [...c]
  while (out.length > 0) {
    const first = out[0]
    if (typeof first !== 'string') break
    out[0] = first.trimStart()
    if (out[0]) break
    out.shift()
  }
  const last = out[out.length - 1]
  if (typeof last === 'string') out[out.length - 1] = last.trimEnd()
  return out
}
