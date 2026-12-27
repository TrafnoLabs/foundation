import { test } from 'node:test'
import assert from 'node:assert/strict'
import { billFor, blockCost, costLine } from './Blueprint.ts'
import { blocks, making } from '../story/World.fixture.ts'

test("V31: a chip ship's blocks cost components; others are free", () => {
  assert.equal(blockCost(blocks, undefined, 0), null)
  const b = blockCost(blocks, ['cockpit', 'thruster'], 1)
  assert.deepEqual(b, { type: 'thruster', cost: { nozzle: 1, plate: 1, wire: 1 } })
  assert.deepEqual(making.short({ parts: { plate: 3, wire: 0 }, capacity: 4 }, b!.cost), ['wire', 'nozzle'])
  assert.deepEqual(making.short({ parts: { plate: 1, wire: 1, nozzle: 1 }, capacity: 4 }, b!.cost), [])
  assert.equal(costLine(making, { plate: 3, wire: 2 }), '3 steel plates, 2 copper wire')
  assert.deepEqual(making.without({ parts: { plate: 3, wire: 2 }, capacity: 4 }, { plate: 3, wire: 1 }).parts, { plate: 0, wire: 1 })
  assert.deepEqual(billFor(blocks, ['armor', 'armor', 'light'], [0]), { plate: 2, wire: 1 })
})
