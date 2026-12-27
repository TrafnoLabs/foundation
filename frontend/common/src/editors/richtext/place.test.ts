import { test } from 'node:test'
import assert from 'node:assert/strict'
import { schema } from 'prosemirror-schema-basic'
import { Node } from 'prosemirror-model'
import { keepPlace, placeIn, placeOf, positionOf } from './place.ts'

const doc = (...texts: string[]) => Node.fromJSON(schema, { type: 'doc', content: texts.map((t) => ({ type: 'paragraph', content: t ? [{ type: 'text', text: t }] : [] })) })

const memory = () => {
  const kept = new Map<string, string>()
  return { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v) }
}

test('a place is found again, also after others wrote above it', () => {
  const was = doc('It was dawn.', 'She counted the boats.')
  const place = placeOf(was, 1 + 12 + 1 + 1 + 4) // after "She "
  assert.deepEqual(place, { block: 1, offset: 4, start: 'She counted the boats.' })
  assert.equal(positionOf(was, place!), 19)
  const now = doc('A bell.', 'It was dawn.', 'She counted the boats.')
  assert.equal(now.textBetween(positionOf(now, place!)!, now.content.size), 'counted the boats.')
})

test('a paragraph written anew is found by its number, and never past the end', () => {
  const place = { block: 1, offset: 40, start: 'What is there no more' }
  const now = doc('One.', 'Two.')
  assert.equal(positionOf(now, place), now.content.size - 1)
  assert.equal(positionOf(doc('One.'), { ...place, block: 9 }), 5)
})

test('of two that begin alike it is the nearest', () => {
  const now = doc('The sea.', 'x', 'y', 'The sea.')
  assert.equal(positionOf(now, { block: 2, offset: 0, start: 'The sea.' }), now.content.size - 9)
})

test('places are kept for the pages written in last', () => {
  const store = memory()
  for (let i = 0; i < 230; i++) keepPlace('p' + i, { block: i, offset: 0, start: '' }, i, store)
  assert.equal(placeIn('p0', store), undefined)
  assert.equal(placeIn('p229', store)?.block, 229)
  assert.equal(placeIn('nowhere', store), undefined)
  assert.equal(placeIn('p1', { getItem: () => 'not json', setItem: () => {} }), undefined)
})
