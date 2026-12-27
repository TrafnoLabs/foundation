// A message between its Markdown and the formatted editor's document (forge
// 68z-1). The Markdown is read by messageTree, which also draws messages, so
// the editor shows what readers will see; what is written back is read again
// to check it says the same, and characters are escaped only when it does
// not. A table or picture, which the editor has no buttons for, is kept as
// it is. Plain JSON, so yarn test runs it.

import { safeHref } from './links.ts'
import { messageTree, type Block, type Inline, type Item } from './messageTree.ts'

export interface DocNode {
  type: string
  attrs?: Record<string, unknown>
  content?: DocNode[]
  text?: string
  marks?: { type: string; attrs?: Record<string, unknown> }[]
}

type Style = 'href' | 'b' | 'i' | 's' | 'code'

// Run is a stretch of text of one look; '\n' alone is a new line, and kept
// is Markdown that goes back as it came
interface Run {
  text: string
  href?: string
  b?: true
  i?: true
  s?: true
  code?: true
  kept?: true
}

const styles: Style[] = ['href', 'b', 'i', 's', 'code']
const markNames: Record<string, Style> = { bold: 'b', italic: 'i', strike: 's', code: 'code', link: 'href' }
const wraps = { b: '**', i: '*', s: '~~' } as const

// ---- Markdown to document

export function docOf(markdown: string): DocNode {
  const content = messageTree(markdown).map(nodeOf)
  return { type: 'doc', content: content.length > 0 ? content : [{ type: 'paragraph' }] }
}

function nodeOf(b: Block): DocNode {
  switch (b.t) {
    case 'p':
      return textblock('paragraph', b.c)
    case 'h':
      return textblock('heading', b.c, { level: b.level })
    case 'quote':
      return { type: 'blockquote', content: b.b.length > 0 ? b.b.map(nodeOf) : [{ type: 'paragraph' }] }
    case 'ul':
      return { type: 'bulletList', content: b.items.map(itemOf) }
    case 'ol':
      return { type: 'orderedList', attrs: { start: b.start }, content: b.items.map(itemOf) }
    case 'code':
      return { type: 'codeBlock', attrs: { language: b.lang || null }, ...(b.text ? { content: [{ type: 'text', text: b.text }] } : {}) }
    case 'hr':
      return { type: 'horizontalRule' }
    case 'table':
      return { type: 'keptBlock', attrs: { markdown: tableText(b) } }
  }
}

function itemOf(item: Item): DocNode {
  const content = item.b.map(nodeOf)
  if (content[0]?.type !== 'paragraph') content.unshift({ type: 'paragraph' })
  if (item.checked !== undefined) content[0] = { ...content[0], content: [{ type: 'text', text: item.checked ? '[x] ' : '[ ] ' }, ...(content[0].content ?? [])] }
  return { type: 'listItem', content }
}

function textblock(type: string, c: Inline[], attrs?: Record<string, unknown>): DocNode {
  const content = runsOf(c).map((r): DocNode => {
    if (r.kept) return { type: 'keptInline', attrs: { markdown: r.text } }
    if (r.text === '\n' && !r.code) return { type: 'hardBreak' }
    const marks = Object.entries(markNames).filter(([, k]) => r[k]).map(([name, k]) => (k === 'href' ? { type: name, attrs: { href: r.href } } : { type: name }))
    return { type: 'text', text: r.text, ...(marks.length > 0 ? { marks } : {}) }
  })
  return { type, ...(attrs ? { attrs } : {}), ...(content.length > 0 ? { content } : {}) }
}

function runsOf(c: Inline[], look: Omit<Run, 'text'> = {}): Run[] {
  return c.flatMap((x): Run[] => {
    if (typeof x === 'string') return x ? [{ ...look, text: x }] : []
    if (x.t === 'br') return [{ text: '\n' }]
    if (x.t === 'code') return [{ ...look, code: true, text: x.text }]
    if (x.t === 'img') return [{ kept: true, text: `![${x.alt}](${target(x.src)})` }]
    if (x.t === 'a') return runsOf(x.c, { ...look, href: x.href })
    return runsOf(x.c, { ...look, [x.t]: true })
  })
}

// postDoc is a post's Markdown as the rich text document its body is kept
// as, with that editor's tables and check lists; undefined when it says
// nothing. A picture is a link to it, as in a message.
export function postDoc(markdown: string): DocNode | undefined {
  const tree = messageTree(markdown)
  return tree.length > 0 ? { type: 'doc', content: tree.map(postNode) } : undefined
}

function postNode(b: Block): DocNode {
  if (b.t === 'quote') return { type: 'blockquote', content: b.b.length > 0 ? b.b.map(postNode) : [{ type: 'paragraph' }] }
  if (b.t === 'ul' || b.t === 'ol') {
    const tasks = b.t === 'ul' && b.items.every((i) => i.checked !== undefined)
    const items = b.items.map((item): DocNode => {
      const plain = itemOf(tasks ? { b: item.b } : item).content![0]
      const rest = item.b.slice(item.b[0]?.t === 'p' ? 1 : 0).map(postNode)
      return { type: tasks ? 'taskItem' : 'listItem', ...(tasks ? { attrs: { checked: item.checked } } : {}), content: [postText(plain), ...rest] }
    })
    return b.t === 'ol' ? { type: 'orderedList', attrs: { start: b.start }, content: items } : { type: tasks ? 'taskList' : 'bulletList', content: items }
  }
  if (b.t === 'table') {
    const row = (cells: Inline[][], type: string): DocNode => ({ type: 'tableRow', content: b.head.map((_, i) => ({ type, content: [postText(textblock('paragraph', cells[i] ?? []))] })) })
    return { type: 'table', content: [row(b.head, 'tableHeader'), ...b.rows.map((r) => row(r, 'tableCell'))] }
  }
  return postText(nodeOf(b))
}

// The rich text editor knows no kept Markdown, and its code is only code
function postText(n: DocNode): DocNode {
  return !n.content ? n : { ...n, content: n.content.map((c): DocNode => {
    const code = c.marks?.filter((m) => m.type === 'code')
    if (code && code.length > 0) return { ...c, marks: code }
    const [, alt, src] = c.type === 'keptInline' ? /^!\[([^]*)\]\(<?([^]*?)>?\)$/.exec(String(c.attrs?.markdown)) ?? [] : []
    return src ? { type: 'text', text: alt || src, marks: [{ type: 'link', attrs: { href: src } }] } : c
  }) }
}

// ---- Document to Markdown

// markdownOf writes a message's document, and a post's too, with that
// editor's tables and check lists (forge 099-083); colours and the like,
// which Markdown has no words for, are left out
export function markdownOf(doc: DocNode): string {
  return blocksText(doc.content ?? [])
}

function blocksText(nodes: DocNode[], tight = false): string {
  let out = ''
  let before: DocNode | undefined
  let bullet = '-'
  for (const n of nodes) {
    // Two lists in a row stay two by a bullet of their own
    bullet = before?.type === n.type && bullet === '-' ? '*' : '-'
    const text = blockText(n, bullet)
    if (!text && n.type !== 'listItem') continue
    const list = n.type === 'bulletList' || n.type === 'taskList' || (n.type === 'orderedList' && (n.attrs?.start ?? 1) === 1)
    out += (before ? (tight && list && before.type === 'paragraph' ? '\n' : '\n\n') : '') + text
    before = n
  }
  return out
}

function blockText(n: DocNode, bullet: string): string {
  const inside = n.content ?? []
  switch (n.type) {
    case 'heading':
      return inlineText(inside, '#'.repeat(Number(n.attrs?.level ?? 1)) + ' ')
    case 'blockquote':
      return blocksText(inside).split('\n').map((l) => (l ? '> ' + l : '>')).join('\n')
    case 'bulletList':
      return inside.map((item) => itemText(item, bullet + ' ')).join('\n')
    case 'orderedList': {
      const start = Number(n.attrs?.start ?? 1)
      return inside.map((item, i) => itemText(item, `${start + i}${bullet === '-' ? '.' : ')'} `)).join('\n')
    }
    case 'codeBlock': {
      const code = inside.map((c) => c.text ?? '').join('')
      const longest = Math.max(2, ...[...code.matchAll(/`+/g)].map((m) => m[0].length))
      const fence = '`'.repeat(longest + 1)
      return fence + String(n.attrs?.language ?? '') + '\n' + code + (code ? '\n' : '') + fence
    }
    case 'horizontalRule':
      return '---'
    case 'keptBlock':
      return String(n.attrs?.markdown ?? '')
    case 'taskList':
      return inside.map((item) => itemText(item, bullet + ' ', item.attrs?.checked ? '[x] ' : '[ ] ')).join('\n')
    case 'table':
      return tableOf(n)
    default:
      // A block this editor does not know is what is in it
      return inside.some((c) => c.content || c.type === 'paragraph') ? blocksText(inside) : inlineText(inside)
  }
}

function itemText(item: DocNode, mark: string, box = ''): string {
  const text = box + blocksText(item.content ?? [], true)
  return (mark + text.split('\n').join('\n' + ' '.repeat(mark.length))).replace(/ +$/gm, '')
}

function runsIn(nodes: DocNode[], oneLine: boolean): Run[] {
  return nodes.map((n): Run => {
    if (n.type === 'hardBreak') return { text: oneLine ? ' ' : '\n' } // a heading is one line
    if (n.type === 'keptInline') return { kept: true, text: String(n.attrs?.markdown ?? '') }
    const r: Run = { text: n.text ?? '' }
    for (const m of n.marks ?? []) {
      const k = markNames[m.type]
      if (k === 'href') r.href = safeHref(String(m.attrs?.href ?? ''))
      else if (k) r[k] = true
    }
    return r
  })
}

function inlineText(nodes: DocNode[], prefix = ''): string {
  const runs = tidy(runsIn(nodes, prefix !== ''))
  if (runs.length === 0) return ''
  // Markdown has no way to end bold after a stop with a letter against it
  // (**Note:**this): the stop is left plain then, or at worst all of it
  for (const [i, wanted] of [runs, tidy(runs, true), tidy(runs.map((r) => (r.kept || r.code ? r : { text: r.text, href: r.href })))].entries()) {
    for (const careful of [false, true]) {
      const text = prefix + write(wanted, careful)
      if (says(text, wanted) || (i === 2 && careful)) return text
    }
  }
  return ''
}

// tableText writes a table back, each row on its line
const tableText = (b: Extract<Block, { t: 'table' }>) => tableRows([b.head, ...b.rows].map((row) => row.map((c) => runsOf(c))))

// tableOf writes an editor's table; what is in a cell becomes one line
const tableOf = (n: DocNode) => tableRows((n.content ?? []).map((row) => (row.content ?? []).map((cell) => (cell.content ?? []).flatMap((b, i) => [...(i > 0 ? [{ text: ' ' }] : []), ...wordsIn(b)]))))

const wordsIn = (b: DocNode): Run[] => ((b.content ?? []).some((c) => c.content) ? b.content!.flatMap((c, i) => [...(i > 0 ? [{ text: ' ' }] : []), ...wordsIn(c)]) : runsIn(b.content ?? [], true))

function tableRows(rows: Run[][][]): string {
  const width = Math.max(1, ...rows.map((r) => r.length))
  const row = (cells: Run[][]) => '| ' + Array.from({ length: width }, (_, i) => write(tidy(cells[i] ?? []), true).replace(/\n/g, ' ')).join(' | ') + ' |'
  return [row(rows[0] ?? []), '|' + ' --- |'.repeat(width), ...rows.slice(1).map(row)].join('\n')
}

// tidy joins what looks the same, keeps the spaces at the edge of what is
// marked out of the marks (** bold ** is not bold) and drops those at the
// ends of a line. With stops, punctuation at the edges is kept out too.
function tidy(runs: Run[], stops = false): Run[] {
  const edges = stops ? /(\n)|(^(?:(?!\n)[\s\p{P}\p{S}])+)|((?:(?!\n)[\s\p{P}\p{S}])+$)/u : /(\n)|(^[^\S\n]+)|([^\S\n]+$)/
  const edge = stops ? /^[\s\p{P}\p{S}]*$/u : /^\s*$/
  const parts: Run[] = runs.flatMap((r) => {
    if (r.kept || r.code || r.text === '\n') return [r]
    return r.text.split(edges).filter(Boolean).map((text) => (text === '\n' ? { text } : { ...r, text }))
  })
  const blank = (r: Run | undefined) => !!r && !r.kept && !r.code && r.text !== '\n' && edge.test(r.text)
  const out: Run[] = []
  parts.forEach((r, i) => {
    if (blank(r)) {
      let next = i + 1
      while (blank(parts[next])) next++
      const a = out[out.length - 1]
      const z = parts[next]
      const space = !r.text.trim()
      if (space && (!a || !z || a.text === '\n' || z.text === '\n')) return
      const both: Run = { text: r.text }
      if (!space) both.href = r.href
      else if (a.href && a.href === z.href) both.href = a.href
      for (const k of ['b', 'i', 's'] as const) if (a?.[k] && z?.[k]) both[k] = true
      r = both
    }
    const last = out[out.length - 1]
    if (last && r.text !== '\n' && last.text !== '\n' && same(last, r)) out[out.length - 1] = { ...last, text: last.text + r.text }
    else if (r.text) out.push(r)
  })
  while (out[out.length - 1]?.text === '\n') out.pop()
  while (out[0]?.text === '\n') out.shift()
  return out
}

const same = (a: Run, b: Run) => !a.kept && !b.kept && styles.every((k) => a[k] === b[k])

// says tells whether Markdown reads as these runs and nothing else
function says(markdown: string, runs: Run[]): boolean {
  const tree = messageTree(markdown)
  if (tree.length !== 1 || (tree[0].t !== 'p' && tree[0].t !== 'h')) return false
  if ((tree[0].t === 'h') !== /^#{1,6} /.test(markdown)) return false
  return JSON.stringify(sorted(tidy(runsOf(tree[0].c)))) === JSON.stringify(sorted(linkify(runs)))
}

const sorted = (runs: Run[]) => runs.map((r) => [r.text, r.kept, ...styles.map((k) => r[k])])

// linkify reads the bare addresses in text as messageTree does, since a
// reader sees a link whether or not the editor had made it one yet
function linkify(runs: Run[]): Run[] {
  return tidy(runs.flatMap((r) => {
    if (r.kept || r.code || r.href || !/https?:|www\.|@/i.test(r.text)) return [r]
    const read = messageTree(escaped(r.text, false))
    if (read.length !== 1 || read[0].t !== 'p') return [r]
    const found = runsOf(read[0].c)
    if (found.map((f) => f.text).join('') !== r.text) return [r]
    return found.map((f) => ({ ...r, text: f.text, ...(f.href ? { href: f.href } : {}) }))
  }))
}

function write(runs: Run[], careful: boolean): string {
  let out = ''
  for (let i = 0; i < runs.length; ) {
    const r = runs[i]
    // The style that lasts longest from here goes outermost
    let style: Exclude<Style, 'code'> | undefined
    let end = i + 1
    for (const k of ['b', 'i', 's', 'href'] as const) {
      if (!r[k]) continue
      let j = i + 1
      while (j < runs.length && runs[j][k] === r[k]) j++
      if (!style || j > end) [style, end] = [k, j]
    }
    if (!style) {
      out += r.kept || r.text === '\n' ? r.text : r.code ? codeText(r.text) : careful ? escaped(r.text, out === '' || out.endsWith('\n')) : r.text
      i++
      continue
    }
    const inside = runs.slice(i, end).map((x) => ({ ...x, [style]: undefined }))
    if (style === 'href') out += linkText(inside, r.href!, careful)
    else out += wraps[style] + write(inside, careful) + wraps[style]
    i = end
  }
  return out
}

function linkText(inside: Run[], href: string, careful: boolean): string {
  const text = inside.map((r) => r.text).join('')
  const bare = inside.length === 1 && !inside[0].code && !inside[0].b && !inside[0].i && !inside[0].s
  if (bare) {
    const read = messageTree(text)
    const only = read.length === 1 && read[0].t === 'p' && read[0].c.length === 1 ? read[0].c[0] : undefined
    if (typeof only === 'object' && only.t === 'a' && only.href === href) return careful && text === href ? `<${href}>` : text
  }
  return `[${write(inside, careful)}](${target(href)})`
}

const target = (href: string) => (/[()\\]/.test(href) ? `<${href}>` : href)

function codeText(text: string): string {
  const longest = Math.max(0, ...[...text.matchAll(/`+/g)].map((m) => m[0].length))
  const mark = '`'.repeat(longest + 1)
  const room = /^`|`$|^ .*[^ ].* $/.test(text) ? ' ' : ''
  return mark + room + text + room + mark
}

function escaped(text: string, lineStart: boolean): string {
  const out = text.replace(/[\\`*_~[\]<|!]/g, '\\$&')
  return lineStart ? out.replace(/^([#>+-])/, '\\$1').replace(/^(\d+)([.)])/, '$1\\$2') : out
}
