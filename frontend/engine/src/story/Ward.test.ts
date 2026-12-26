import assert from 'node:assert/strict'
import { test } from 'node:test'
import { thresholdSpot, wardedNight } from './Ward.ts'

test('the threshold is the door cell, and a warded night clears the Chill', () => {
  assert.deepEqual(thresholdSpot([{ piece: 'door', x: 2, z: 3 }], 2), { x: 5, z: 7 })
  assert.equal(thresholdSpot([], 2), null)
  assert.deepEqual(wardedNight({ hum: 1, chill: 70, hunger: 40 }), { hum: 1, chill: 0, hunger: 40 })
})
