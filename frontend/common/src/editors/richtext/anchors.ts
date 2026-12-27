// Comment anchors (forge 35b-3): a range of a document room's text kept as
// two Yjs relative positions, so it follows everyone's edits; the comment
// record holds it encoded, never the document. The positions are made from
// the room's Y.XmlFragment directly (the shape y-prosemirror keeps: an
// element per node, a Y.XmlText per run of text), so they need no editor
// and `yarn test` runs them.

import * as Y from 'yjs'
import type { Node, Schema } from 'prosemirror-model'

export interface Range {
  from: number
  to: number
}

// A position inside one of the fragment's types: the type and the index in it
interface Place {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  type: Y.AbstractType<any>
  index: number
}

function isLeaf(schema: Schema, el: Y.XmlElement): boolean {
  return !!schema.nodes[el.nodeName]?.isLeaf
}

function sizeOf(schema: Schema, item: Y.XmlElement | Y.XmlText): number {
  if (item instanceof Y.XmlText) return item.length
  if (isLeaf(schema, item)) return 1
  let size = 2
  for (const c of item.toArray()) size += sizeOf(schema, c as Y.XmlElement | Y.XmlText)
  return size
}

// The type and index a document position falls in: inside a run of text
// when it is there, else between a parent's children
function placeOf(schema: Schema, parent: Y.XmlFragment | Y.XmlElement, pos: number): Place | undefined {
  const children = parent.toArray() as (Y.XmlElement | Y.XmlText)[]
  for (let i = 0; i < children.length; i++) {
    const c = children[i]
    if (c instanceof Y.XmlText) {
      if (pos <= c.length) return { type: c, index: pos }
      pos -= c.length
      continue
    }
    if (pos === 0) return { type: parent, index: i }
    const size = sizeOf(schema, c)
    if (pos < size && !isLeaf(schema, c)) return placeOf(schema, c, pos - 1)
    pos -= size
  }
  return pos === 0 ? { type: parent, index: children.length } : undefined
}

// The document position of a type's index, or undefined when the type is
// no longer in the fragment
function positionOf(schema: Schema, parent: Y.XmlFragment | Y.XmlElement, target: Place, base: number): number | undefined {
  if (parent === target.type) {
    let pos = base
    const children = parent.toArray() as (Y.XmlElement | Y.XmlText)[]
    for (let i = 0; i < target.index && i < children.length; i++) pos += sizeOf(schema, children[i])
    return pos
  }
  let pos = base
  for (const c of parent.toArray() as (Y.XmlElement | Y.XmlText)[]) {
    if (c instanceof Y.XmlText) {
      if (c === target.type) return pos + Math.min(target.index, c.length)
    } else if (!isLeaf(schema, c)) {
      const found = positionOf(schema, c, target, pos + 1)
      if (found !== undefined) return found
    }
    pos += sizeOf(schema, c)
  }
  return undefined
}

const toBase64 = (b: Uint8Array) => btoa(String.fromCharCode(...b))
const fromBase64 = (s: string) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0))

// encodeAnchor keeps a range of the fragment's document as text for a
// comment's anchor: its start sticks to the text after it and its end to
// the text before it, so typing at either edge stays outside
export function encodeAnchor(schema: Schema, fragment: Y.XmlFragment, range: Range): string | undefined {
  const a = placeOf(schema, fragment, range.from)
  const b = placeOf(schema, fragment, range.to)
  if (!a || !b) return undefined
  const ra = Y.createRelativePositionFromTypeIndex(a.type, a.index, 0)
  const rb = Y.createRelativePositionFromTypeIndex(b.type, b.index, -1)
  return `${toBase64(Y.encodeRelativePosition(ra))}.${toBase64(Y.encodeRelativePosition(rb))}`
}

// decodeAnchor is where an anchor's range is now; undefined when its text
// is gone (the comment is detached) or it is not an anchor
export function decodeAnchor(schema: Schema, fragment: Y.XmlFragment, anchor: string): Range | undefined {
  const doc = fragment.doc
  const [a, b] = anchor.split('.')
  if (!doc || !a || !b) return undefined
  try {
    const pa = Y.createAbsolutePositionFromRelativePosition(Y.decodeRelativePosition(fromBase64(a)), doc)
    const pb = Y.createAbsolutePositionFromRelativePosition(Y.decodeRelativePosition(fromBase64(b)), doc)
    if (!pa || !pb) return undefined
    const from = positionOf(schema, fragment, { type: pa.type, index: pa.index }, 0)
    const to = positionOf(schema, fragment, { type: pb.type, index: pb.index }, 0)
    if (from === undefined || to === undefined || to <= from) return undefined
    return { from, to }
  } catch {
    return undefined
  }
}

// findQuote is where a comment's quote is in a document whose anchor no
// longer says (forge 81a-1): the page was split or joined, or an old version
// put back, so its text is new to the room. Only a quote found exactly once
// is taken; the text between blocks is a space, as the quote was made.
export function findQuote(doc: Node, quote: string): Range | undefined {
  if (quote.trim().length < 3) return undefined
  const { text, at } = lineOf(doc)
  const i = text.indexOf(quote)
  if (i < 0 || text.indexOf(quote, i + 1) >= 0) return undefined
  return { from: at[i], to: at[i + quote.length - 1] + 1 }
}

// findPassage is where the first words of a cited passage are (forge 81c-1):
// the first place that has them, the marks its Markdown carried left out, and
// fewer of them where the text has changed since; undefined when even its
// first few are gone.
export function findPassage(doc: Node, words: string): Range | undefined {
  const plain = words.replace(/[*_\\`]/g, '').split(/\s+/).filter(Boolean)
  const { text, at } = lineOf(doc)
  for (let n = plain.length; n >= Math.min(4, plain.length) && n > 0; n--) {
    const quote = plain.slice(0, n).join(' ')
    const i = quote.length < 3 ? -1 : text.indexOf(quote)
    if (i >= 0) return { from: at[i], to: at[i + quote.length - 1] + 1 }
  }
  return undefined
}

// A document's text on one line, a space between its blocks, with each
// character's position
function lineOf(doc: Node): { text: string; at: number[] } {
  let text = ''
  const at: number[] = []
  doc.descendants((node, pos) => {
    if (node.isText && node.text) {
      for (let i = 0; i < node.text.length; i++) at.push(pos + i)
      text += node.text
    } else if (node.isTextblock && text) {
      at.push(pos)
      text += ' '
    }
  })
  return { text, at }
}
