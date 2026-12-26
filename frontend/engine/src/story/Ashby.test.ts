import assert from 'node:assert/strict'
import { test } from 'node:test'
import { trackPrints } from './Ashby.ts'

test('frost prints run from the well to the signpost (S28)', () => {
  const prints = trackPrints({ x: 0, z: 0 }, { x: 10, z: 0 })
  assert.ok(prints.length >= 4)
  assert.ok(prints.every((p) => p.x > 1 && p.x < 9 && Math.abs(p.z) < 0.5))
  assert.deepEqual(trackPrints({ x: 1, z: 1 }, { x: 1, z: 1 }), [])
})
