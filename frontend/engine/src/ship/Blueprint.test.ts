import { test } from 'node:test'
import assert from 'node:assert/strict'
import { billFor, blockCost, costLine } from './Blueprint.ts'
import { blocks, making } from '../story/World.fixture.ts'

test('the blocks of a design built from parts cost them; others are free', () => {
  assert.equal(blockCost(blocks, undefined, 0), null)
  const b = blockCost(blocks, ['seat', 'jar'], 1)
  assert.deepEqual(b, { type: 'jar', cost: { bar: 1, glaze: 1 } })
  assert.deepEqual(making.short({ parts: { bar: 3, glaze: 0 }, capacity: 4 }, b!.cost), ['glaze'])
  assert.deepEqual(making.short({ parts: { bar: 1, glaze: 1 }, capacity: 4 }, b!.cost), [])
  assert.equal(costLine(making, { bar: 3, glaze: 2 }), '3 tin bars, 2 pots of glaze')
  assert.deepEqual(making.without({ parts: { bar: 3, glaze: 2 }, capacity: 4 }, { bar: 3, glaze: 1 }).parts, { bar: 0, glaze: 1 })
  assert.deepEqual(billFor(blocks, ['crate', 'crate', 'lamp'], [0]), { bar: 2, glaze: 1 })
})
