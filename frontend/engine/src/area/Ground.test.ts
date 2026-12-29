import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { cutOff, groundOf } from './Ground.ts'
import { fitted, shape } from './Land.ts'
import type { AreaDef, PieceSet } from './PieceSet.ts'

const set = JSON.parse(readFileSync(new URL('../../../../backend/features/game/piecesets/farmland.json', import.meta.url), 'utf8')) as PieceSet
const area: AreaDef = {
  id: 'a',
  name: 'A hill',
  pieceSet: 'farmland',
  width: 10,
  depth: 6,
  version: 1,
  pieces: { house: { id: 'house', piece: 'farmhouse', x: 0, z: 0, rot: 0 } },
  npcs: { ann: { id: 'ann', name: 'Ann', x: 25, z: 45 }, bo: { id: 'bo', name: 'Bo', x: 95, z: 5 } },
}

test('a flat area has no ground of its own, and all is reached', () => {
  assert.equal(groundOf(area, set), null)
  assert.deepEqual(cutOff(area, set), [])
})

test('gentle hills are walked, and who stands past a cliff is named', () => {
  const land = fitted(undefined, area.width, area.depth)
  shape(land, { tool: 'raise', at: [[5, 3]], reach: 5, by: 8 })
  assert.deepEqual(cutOff({ ...area, land }, set), [])
  const { d } = groundOf({ ...area, land }, set)!
  for (let z = 0; z <= d; z++) for (let x = 8; x <= 10; x++) land.heights[z][x] = 300
  assert.deepEqual(cutOff({ ...area, land }, set), [{ id: 'bo', what: 'person', title: 'Bo' }])
})
