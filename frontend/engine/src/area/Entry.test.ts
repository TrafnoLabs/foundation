import assert from 'node:assert/strict'
import { test } from 'node:test'
import { entryOf } from './Entry.ts'

test('a picture of an area is from a door that leads somewhere, else from where play begins', () => {
  const spawn = { x: 40, z: 40 }
  assert.deepEqual(entryOf([{ id: 'a', link: '', at: { x: 0, z: 0 } }], spawn, 80, 80), { x: 40, z: 40, to: { x: 40, z: 30 } })
  const by = entryOf([{ id: 'b', link: 'inn', at: { x: 40, z: 80 } }, { id: 'a', link: 'mill', at: { x: 0, z: 40 } }], spawn, 80, 80)
  assert.deepEqual(by, { x: 1.5, z: 40, to: { x: 40, z: 40 } })
})
