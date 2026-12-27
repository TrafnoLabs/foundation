// What was copied from a web page or a document, as Markdown (forge
// 099-083). Copied from the page it is drawn on, a text comes with its
// formatting as HTML beside its bare words; this reads the HTML, so that
// what is pasted into a message or a post looks as it did. Only what a
// message may hold is taken: no HTML of the page's is kept, and a link only
// if safeHref lets it through. Works on any tree of nodes shaped as the
// DOM's, so yarn test runs it.

import { safeHref } from './links.ts'
import { markdownOf, type DocNode } from './messageDoc.ts'

export interface HtmlNode {
  readonly nodeType: number // 1 an element, 3 a text
  readonly nodeName: string
  readonly nodeValue: string | null
  readonly childNodes: ArrayLike<HtmlNode>
  getAttribute?(name: string): string | null
}

type Mark = NonNullable<DocNode['marks']>[number]

const skipped = new Set(['HEAD', 'TITLE', 'STYLE', 'SCRIPT', 'NOSCRIPT', 'TEMPLATE', 'BUTTON', 'SELECT', 'TEXTAREA', 'SVG', 'IFRAME', 'OBJECT'])
const lines = new Set(['P', 'DIV', 'SECTION', 'ARTICLE', 'MAIN', 'HEADER', 'FOOTER', 'NAV', 'ASIDE', 'FIGURE', 'FIGCAPTION', 'ADDRESS', 'DETAILS', 'SUMMARY', 'DL', 'DT', 'DD', 'LI', 'TR', 'TD', 'TH', 'CAPTION'])
const markOf: Record<string, string> = { B: 'bold', STRONG: 'bold', I: 'italic', EM: 'italic', S: 'strike', DEL: 'strike', STRIKE: 'strike', CODE: 'code', KBD: 'code', SAMP: 'code', TT: 'code' }

// markdownOfHtml gives the Markdown, or undefined where the HTML says no
// more than its bare words do: coloured source copied from a code editor,
// or a piece of a block of code, is taken as the text it is
export function markdownOfHtml(root: HtmlNode): string | undefined {
  const reader = new Reader(has(root, (n) => attr(n, 'id').startsWith('docs-internal-guid')))
  const content = reader.blocks(root)
  const formatted = content.some((n) => n.type !== 'codeBlock' && says(n))
  if (!formatted) return undefined
  return markdownOf({ type: 'doc', content }) || undefined
}

const says = (n: DocNode): boolean => (n.type !== 'paragraph' && n.type !== 'text' && n.type !== 'hardBreak') || (n.marks?.length ?? 0) > 0 || (n.content ?? []).some(says)

const kids = (n: HtmlNode) => Array.from(n.childNodes)
const nameOf = (n: HtmlNode) => n.nodeName.toUpperCase()
const attr = (n: HtmlNode, name: string) => n.getAttribute?.(name) ?? ''
const has = (n: HtmlNode, test: (n: HtmlNode) => boolean): boolean => test(n) || kids(n).some((c) => has(c, test))
const textOf = (n: HtmlNode): string => (n.nodeType === 3 ? n.nodeValue ?? '' : nameOf(n) === 'BR' ? '\n' : skipped.has(nameOf(n)) ? '' : kids(n).map(textOf).join(''))

class Reader {
  // Google Docs writes its bold and italics as styles, round a <b> that is not bold
  private readonly styled: boolean
  constructor(styled: boolean) {
    this.styled = styled
  }

  blocks(node: HtmlNode, marks: Mark[] = []): DocNode[] {
    const out: DocNode[] = []
    let line: DocNode[] = []
    const flush = () => {
      const p = lineOf(line)
      if (p.length > 0) out.push({ type: 'paragraph', content: p })
      line = []
    }
    const block = (n: DocNode | undefined) => {
      flush()
      if (n) out.push(n)
    }
    const read = (n: HtmlNode, marks: Mark[]) => {
      if (n.nodeType === 3) {
        const text = (n.nodeValue ?? '').replace(/[\s\u00a0]+/g, ' ')
        if (text) line.push({ type: 'text', text, ...(marks.length > 0 ? { marks } : {}) })
        return
      }
      const name = nameOf(n)
      if (n.nodeType !== 1 && kids(n).length === 0) return
      if (skipped.has(name)) return
      if (n.getAttribute && attr(n, 'data-kept') === '' && n.getAttribute('data-kept') !== null) {
        // A table or a picture copied out of the formatting editor is its Markdown
        if (name === 'PRE') block({ type: 'keptBlock', attrs: { markdown: textOf(n) } })
        else line.push({ type: 'keptInline', attrs: { markdown: textOf(n) } })
        return
      }
      if (name === 'BR') return void line.push({ type: 'hardBreak' })
      if (name === 'HR') return block({ type: 'horizontalRule' })
      if (name === 'IMG') {
        const alt = attr(n, 'alt')
        if (/^\p{Extended_Pictographic}/u.test(alt) && alt.length < 16) line.push({ type: 'text', text: alt })
        return
      }
      if (name === 'INPUT') {
        if (attr(n, 'type') === 'checkbox') line.push({ type: 'text', text: n.getAttribute?.('checked') != null ? '[x] ' : '[ ] ' })
        return
      }
      const heading = /^H([1-6])$/.exec(name)
      if (heading) {
        const words = lineOf(this.headingLine(n))
        return block(words.length > 0 ? { type: 'heading', attrs: { level: Number(heading[1]) }, content: words } : undefined)
      }
      if (name === 'PRE') return block(this.code(n))
      if (name === 'UL' || name === 'OL') return block(this.list(n, marks))
      if (name === 'BLOCKQUOTE') {
        const inside = this.blocks(n, marks)
        return block(inside.length > 0 ? { type: 'blockquote', content: inside } : undefined)
      }
      if (name === 'TABLE') {
        const table = this.table(n)
        if (table) return block(table)
      }
      const own = lines.has(name)
      if (own) flush()
      const next = this.marked(n, name, marks)
      for (const c of kids(n)) read(c, next)
      if (own) flush()
    }
    for (const c of kids(node)) read(c, marks)
    flush()
    return out
  }

  // A heading's words, which are bold already
  private headingLine(n: HtmlNode): DocNode[] {
    return this.blocks(n).flatMap((b, i) => [...(i > 0 ? [{ type: 'text', text: ' ' }] : []), ...(b.content ?? [])]).map((r) => {
      const marks = r.marks?.filter((m) => m.type !== 'bold')
      return r.type === 'hardBreak' ? { type: 'text', text: ' ' } : { ...r, marks: marks && marks.length > 0 ? marks : undefined }
    })
  }

  private marked(n: HtmlNode, name: string, marks: Mark[]): Mark[] {
    const style = attr(n, 'style').toLowerCase()
    const add = (type: string, attrs?: Record<string, unknown>) => {
      if (!marks.some((m) => m.type === type)) marks = [...marks, { type, ...(attrs ? { attrs } : {}) }]
    }
    if (name === 'A') {
      const href = safeHref(attr(n, 'href'))
      if (href) add('link', { href })
    } else if (markOf[name] && !(markOf[name] === 'bold' && /font-weight:\s*(normal|[1-4]00)\b/.test(style))) add(markOf[name])
    if (this.styled && name === 'SPAN') {
      if (/font-weight:\s*(bold|[6-9]00)\b/.test(style)) add('bold')
      if (/font-style:\s*italic/.test(style)) add('italic')
      if (/text-decoration[^;]*line-through/.test(style)) add('strike')
    }
    return marks
  }

  private code(n: HtmlNode): DocNode | undefined {
    const text = textOf(n).replace(/\r\n?/g, '\n').replace(/\n$/, '')
    if (!text.trim()) return undefined
    let language = ''
    has(n, (c) => {
      language ||= /(?:^|\s)lang(?:uage)?-([\w+#-]+)/.exec(attr(c, 'class'))?.[1] ?? ''
      return language !== ''
    })
    return { type: 'codeBlock', attrs: { language: language || null }, content: [{ type: 'text', text }] }
  }

  private list(n: HtmlNode, marks: Mark[]): DocNode | undefined {
    const items: DocNode[] = []
    for (const c of kids(n)) {
      const name = nameOf(c)
      if (name === 'UL' || name === 'OL') {
        // A list right inside a list, as Google Docs nests them, is of the item before
        const inner = this.list(c, marks)
        if (!inner) continue
        const last = items[items.length - 1]
        if (last) last.content!.push(inner)
        else items.push(...inner.content!)
      } else if (c.nodeType === 1) {
        const content = this.blocks(c, marks)
        if (content.length > 0) items.push({ type: 'listItem', content: content[0].type === 'paragraph' ? content : [{ type: 'paragraph' }, ...content] })
      }
    }
    if (items.length === 0) return undefined
    if (nameOf(n) === 'UL') return { type: 'bulletList', content: items }
    const start = parseInt(attr(n, 'start'), 10)
    return { type: 'orderedList', attrs: { start: start >= 0 ? start : 1 }, content: items }
  }

  // A table of one column only lays a page out, and is read as what is in it
  private table(n: HtmlNode): DocNode | undefined {
    const rows: HtmlNode[] = []
    const find = (x: HtmlNode) => {
      for (const c of kids(x)) {
        if (nameOf(c) === 'TR') rows.push(c)
        else if (/^(THEAD|TBODY|TFOOT)$/.test(nameOf(c))) find(c)
      }
    }
    find(n)
    const cells = rows.map((r) => kids(r).filter((c) => /^T[DH]$/.test(nameOf(c))).map((c): DocNode => ({ type: 'tableCell', content: this.blocks(c) })))
    if (Math.max(0, ...cells.map((r) => r.length)) < 2) return undefined
    return { type: 'table', content: cells.filter((r) => r.length > 0).map((content) => ({ type: 'tableRow', content })) }
  }
}

// lineOf is a line's words with the spaces HTML does not show taken out
function lineOf(line: DocNode[]): DocNode[] {
  const out: DocNode[] = []
  for (const n of line) {
    const last = out[out.length - 1]
    if (n.type !== 'text') {
      out.push(n)
      continue
    }
    const open = !last || last.type === 'hardBreak' || (last.type === 'text' && last.text!.endsWith(' '))
    const text = open ? n.text!.trimStart() : n.text!
    if (text) out.push({ ...n, text })
  }
  while (out.length > 0) {
    const last = out[out.length - 1]
    if (last.type === 'hardBreak') out.pop()
    else if (last.type === 'text' && !last.text!.trim()) out.pop()
    else break
  }
  while (out[0]?.type === 'hardBreak') out.shift()
  return out
}
