import assert from 'node:assert/strict'
import { test } from 'node:test'
import { arrange, dropMove, holds, orderKey, ROW_HOLD_MS, stepMove, type RowHold } from './rowOrder.ts'

const rows = [{ id: 'head' }, { id: 'a', group: 's' }, { id: 'b', group: 's' }, { id: 'c', group: 's' }, { id: 'x', group: 't' }, { id: 'tail' }]
const ids = (r: { id: string }[]) => r.map((x) => x.id).join(' ')

test('a drop reports the rows it lands between', () => {
  assert.deepEqual(dropMove(rows, 'c', 'a', false), { id: 'c', after: '', before: 'a' })
  assert.deepEqual(dropMove(rows, 'c', 'a', true), { id: 'c', after: 'a', before: 'b' })
  assert.deepEqual(dropMove(rows, 'a', 'c', true), { id: 'a', after: 'c', before: '' })
})

test('a drop on its own place, another group or a fixed row moves nothing', () => {
  assert.equal(dropMove(rows, 'b', 'b', true), undefined)
  assert.equal(dropMove(rows, 'b', 'a', true), undefined)
  assert.equal(dropMove(rows, 'b', 'c', false), undefined)
  assert.equal(dropMove(rows, 'b', 'x', false), undefined)
  assert.equal(dropMove(rows, 'b', 'head', true), undefined)
  assert.equal(dropMove(rows, 'head', 'a', true), undefined)
})

test('a step moves one place and stops at the ends', () => {
  assert.deepEqual(stepMove(rows, 'b', -1), { id: 'b', after: '', before: 'a' })
  assert.deepEqual(stepMove(rows, 'b', 1), { id: 'b', after: 'c', before: '' })
  assert.equal(stepMove(rows, 'a', -1), undefined)
  assert.equal(stepMove(rows, 'c', 1), undefined)
  assert.equal(stepMove(rows, 'x', 1), undefined)
  assert.equal(stepMove(rows, 'tail', -1), undefined)
})

test('a moved row is drawn at its new place until the order changes or it expires', () => {
  const hold: RowHold = { ...dropMove(rows, 'c', 'a', false)!, group: 's', was: orderKey(rows, 's'), at: 100 }
  assert.equal(ids(arrange(rows, hold)), 'head c a b x tail')
  assert.ok(holds(rows, hold, 200))
  assert.ok(!holds(rows, hold, 100 + ROW_HOLD_MS))
  assert.ok(!holds([rows[0], rows[3], rows[1], rows[2]], hold, 200))
  // another group's change is no answer
  assert.ok(holds([...rows, { id: 'y', group: 't' }], hold, 200))
  assert.equal(ids(arrange(rows, { ...hold, after: 'c-gone', before: '' })), ids(rows))
  assert.equal(ids(arrange(rows, { ...hold, id: 'gone' })), ids(rows))
  assert.equal(ids(arrange(rows, { ...hold, id: 'a', after: 'c', before: '' })), 'head b c a x tail')
})
