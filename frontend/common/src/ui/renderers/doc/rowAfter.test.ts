import assert from 'node:assert/strict'
import { test } from 'node:test'
import { after } from './rowAfter.ts'

test('the row below, else the one above, else none', () => {
  const ids = ['a', 'b', 'c', 'd']
  assert.equal(after(ids, new Set(['b'])), 'c')
  assert.equal(after(ids, new Set(['a', 'c'])), 'd')
  assert.equal(after(ids, new Set(['c', 'd'])), 'b')
  assert.equal(after(ids, new Set(ids)), '')
  assert.equal(after(ids, new Set(['z'])), '')
})
