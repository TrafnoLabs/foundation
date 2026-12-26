import { test } from 'node:test'
import assert from 'node:assert/strict'
import { atGate, gateSpot } from './Palace.ts'

test('the gate stands in the north wall (S35)', () => {
  const g = gateSpot(20, 2)
  assert.deepEqual(g, { x: 20, z: 3 })
  assert.ok(atGate(g, { x: 22, z: 5 }))
  assert.ok(!atGate(g, { x: 20, z: 12 }))
})
