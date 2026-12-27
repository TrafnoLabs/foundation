import assert from 'node:assert/strict'
import { test } from 'node:test'
import { fitted, held, isAddress, placeOf, tries } from './pictures.ts'

test('a picture is made smaller, never larger', () => {
  assert.deepEqual(fitted(4000, 3000), { width: 1600, height: 1200 })
  assert.deepEqual(fitted(300, 200), { width: 300, height: 200 })
  assert.deepEqual(fitted(10000, 2), { width: 1600, height: 1 })
})

test('a drawing stays a PNG while it is small enough', () => {
  assert.equal(tries('image/png')[0].type, 'image/png')
  assert.ok(tries('image/webp').every((t) => t.type === 'image/jpeg'))
})

test('what a document holds of pictures', () => {
  const nodes = [{ type: { name: 'image' }, attrs: { src: 'data:abc' } }, { type: { name: 'paragraph' }, attrs: {} }]
  assert.equal(held({ descendants: (f) => nodes.forEach((n) => f(n)) }), 8)
  assert.equal(placeOf('nowhere'), '')
  assert.equal(isAddress('https://a.example/b.png'), true)
  assert.equal(isAddress('javascript:alert(1)'), false)
})
