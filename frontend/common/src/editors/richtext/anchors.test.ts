import { test } from 'node:test'
import assert from 'node:assert/strict'
import * as Y from 'yjs'
import { schema } from 'prosemirror-schema-basic'
import { prosemirrorJSONToYXmlFragment, yXmlFragmentToProsemirrorJSON } from 'y-prosemirror'
import { Node } from 'prosemirror-model'
import { decodeAnchor, encodeAnchor, findPassage, findQuote } from './anchors.ts'

const docJSON = (...texts: string[]) => ({ type: 'doc', content: texts.map((t) => ({ type: 'paragraph', content: t ? [{ type: 'text', text: t }] : [] })) })

// Two peers sharing one fragment, kept in step by hand
function peers(...texts: string[]) {
  const a = new Y.Doc()
  const b = new Y.Doc()
  prosemirrorJSONToYXmlFragment(schema, docJSON(...texts), a.getXmlFragment('prosemirror'))
  Y.applyUpdate(b, Y.encodeStateAsUpdate(a))
  const sync = () => {
    Y.applyUpdate(a, Y.encodeStateAsUpdate(b, Y.encodeStateVector(a)))
    Y.applyUpdate(b, Y.encodeStateAsUpdate(a, Y.encodeStateVector(b)))
  }
  return { a, b, sync, fa: a.getXmlFragment('prosemirror'), fb: b.getXmlFragment('prosemirror') }
}

const pmDoc = (f: Y.XmlFragment) => Node.fromJSON(schema, yXmlFragmentToProsemirrorJSON(f))
// The text of the paragraph a peer's n-th child holds
const textOf = (f: Y.XmlFragment, n: number) => ((f.get(n) as Y.XmlElement).get(0) as Y.XmlText)

test('an anchor reads back as its range', () => {
  const { fa } = peers('The quick fox', 'jumps')
  const doc = pmDoc(fa)
  // "quick" is 5..10, "jumps" starts after the first paragraph (15) + 1
  const anchor = encodeAnchor(schema, fa, { from: 5, to: 10 })!
  assert.deepEqual(decodeAnchor(schema, fa, anchor), { from: 5, to: 10 })
  assert.equal(doc.textBetween(5, 10), 'quick')
  const second = encodeAnchor(schema, fa, { from: 16, to: 21 })!
  assert.equal(doc.textBetween(...Object.values(decodeAnchor(schema, fa, second)!) as [number, number]), 'jumps')
})

test('an anchor follows concurrent inserts before and inside its range', () => {
  const { fa, fb, sync } = peers('The quick fox', 'jumps')
  const anchor = encodeAnchor(schema, fa, { from: 5, to: 10 })!
  // Elsewhere, at once: a word before the range, a word inside it, a
  // paragraph above, and text typed right at both edges
  textOf(fb, 0).insert(0, 'Oh, ')
  textOf(fa, 0).insert(6, 'uuu')
  fb.insert(0, [new Y.XmlElement('paragraph')])
  textOf(fa, 0).insert(4, '>')
  textOf(fa, 0).insert(13, '<')
  sync()
  for (const f of [fa, fb]) {
    const r = decodeAnchor(schema, f, anchor)!
    assert.ok(r, 'the anchor is found')
    assert.equal(pmDoc(f).textBetween(r.from, r.to), 'quuuuick')
  }
})

test('an anchor whose text is deleted is detached', () => {
  const { fa, fb, sync } = peers('The quick fox')
  const anchor = encodeAnchor(schema, fa, { from: 5, to: 10 })!
  textOf(fb, 0).delete(4, 6)
  sync()
  assert.equal(decodeAnchor(schema, fa, anchor), undefined)
  assert.equal(decodeAnchor(schema, fa, 'nonsense'), undefined)
})

test('a quote is found again in text new to the room, when it is there once', () => {
  const doc = Node.fromJSON(schema, docJSON('The quick fox', '', 'jumps over the quay', 'and the quay again'))
  const all = doc.textBetween(0, doc.content.size, ' ')
  for (const quote of ['quick', 'jumps over', 'over the quay', 'The quick fox', 'again', 'quay and the', all]) {
    const r = findQuote(doc, quote)
    assert.ok(r, quote)
    assert.equal(doc.textBetween(r.from, r.to, ' '), quote)
  }
  // twice, not there, or too short to say anything
  for (const quote of ['quay', 'slow', 'x', '', '  ']) assert.equal(findQuote(doc, quote), undefined, quote)
})

test('a cited passage is found by its first words', () => {
  const doc = pmDoc(peers('The gate was shut. The gate was open.', 'Marta climbed the wall before dawn.').fa)
  const said = (words: string) => {
    const r = findPassage(doc, words)
    return r && doc.textBetween(r.from, r.to, ' ')
  }
  assert.equal(said('The gate was'), 'The gate was') // the first of two
  assert.equal(said('Marta *climbed* the  wall'), 'Marta climbed the wall') // its Markdown's marks and spaces
  assert.equal(said('was open. Marta climbed'), 'was open. Marta climbed') // over a paragraph's end
  assert.equal(said('Marta climbed the wall at midnight'), 'Marta climbed the wall') // changed since
  for (const words of ['Marta fell off the wall', '', ' ', '*']) assert.equal(said(words), undefined, words)
})
