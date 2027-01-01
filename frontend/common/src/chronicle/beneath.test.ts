import assert from 'node:assert/strict'
import { test } from 'node:test'
import { beneath, withParents } from './beneath.ts'

const entries = [
  { id: 'notes' }, { id: 'a', parentId: 'notes' }, { id: 'b', parentId: 'notes' }, { id: 'a1', parentId: 'a' }, { id: 'other' }, { id: 'o1', parentId: 'other' },
  { id: 'x', parentId: 'y' }, { id: 'y', parentId: 'x' },
]
const ids = (m: Map<string, { id: string }[]>) => Object.fromEntries([...m].map(([k, v]) => [k, v.map((e) => e.id).join()]))

test('the entries beneath one, to any depth and in their order', () => {
  assert.deepEqual(ids(beneath(entries, 'notes')), { notes: 'a,b', a: 'a1' })
  assert.deepEqual(ids(beneath(entries, 'a1')), {})
})

test('entries that are each under the other end', () => {
  assert.deepEqual(ids(beneath(entries, 'x')), { x: 'y' })
})

test('what a search finds keeps those it is under', () => {
  assert.deepEqual([...withParents(beneath(entries, 'notes'), new Set(['a1']))].sort(), ['a', 'a1', 'notes'])
})
