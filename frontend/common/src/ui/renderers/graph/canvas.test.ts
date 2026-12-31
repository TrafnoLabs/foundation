import assert from 'node:assert/strict'
import { test } from 'node:test'
import { addAt, portsOf, selectionToSend } from './canvas.ts'

test('a port is named by its id, or has a label', () => {
  assert.deepEqual(portsOf(), { in: [{ id: 'in' }], out: [{ id: 'out' }] })
  assert.deepEqual(portsOf({ out: ['a', { id: '1', label: 'If false' }] }), { in: [], out: [{ id: 'a' }, { id: '1', label: 'If false' }] })
})

test('a line let go over nothing asks for a node there', () => {
  const from = { fromNode: { id: 'a' }, fromHandle: { id: '1', type: 'source' } }
  assert.deepEqual(addAt(from, { clientX: 5, clientY: 6 }), { source: 'a', sourceHandle: '1', point: { x: 5, y: 6 } })
  assert.deepEqual(addAt(from, { changedTouches: [{ clientX: 1, clientY: 2 }] })?.point, { x: 1, y: 2 })
  assert.equal(addAt({ ...from, toNode: {} }, { clientX: 5, clientY: 6 }), undefined)
  assert.equal(addAt({ ...from, isValid: true }, { clientX: 5, clientY: 6 }), undefined)
  assert.equal(addAt({ ...from, fromHandle: { id: 'in', type: 'target' } }, { clientX: 5, clientY: 6 }), undefined)
})

test('the same nodes are the same selection in any order', () => {
  assert.equal(selectionToSend([{ id: 'b' }, { id: 'a' }], []).key, selectionToSend([{ id: 'a' }, { id: 'b' }], []).key)
})
