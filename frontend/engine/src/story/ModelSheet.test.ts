import assert from 'node:assert/strict'
import { test } from 'node:test'
import { sides, sizeOf } from './ModelSheet.ts'

test('a model is seen from four sides, and its size is said in plain numbers', () => {
  assert.deepEqual(sides.map((s) => s.name), ['Front', 'Left side', 'Back', 'Above'])
  assert.equal(sizeOf({ x: 0.456, y: 1.82, z: 12 }), '0.46 m wide, 1.8 m high, 12 m deep')
})
