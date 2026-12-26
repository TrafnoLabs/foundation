import assert from 'node:assert/strict'
import { test } from 'node:test'
import { findAt, spotsAlong, spotsAround } from './Finds.ts'
import { story } from './Package.fixture.ts'

test('what a step is about lies round the middle of its area, in its order', () => {
  const spots = spotsAround(story.finds('ashby'), 8, 12, 10)
  assert.deepEqual(spots.map((s) => s.model), ['door', 'table', 'shoe', 'furrows'])
  assert.deepEqual([spots[0].x, spots[0].z], [32, 54])
  assert.equal(findAt(spots, { x: 33, z: 55 })?.model, 'door')
  assert.equal(findAt(spots, { x: 40, z: 60 }), null)
})

test('the marks along a road run to its end, off it by their side', () => {
  const spots = spotsAlong(story.finds('northroad'), 48, 60, 2)
  assert.equal(spots.length, 4)
  for (let i = 1; i < spots.length; i++) assert.ok(spots[i].z < spots[i - 1].z)
  assert.equal(spots[0].x, 46)
  assert.ok(spots.at(-1)!.last && spots.at(-1)!.z > 2)
})

test('the story of the road: taken, not killed, and never under the ground', () => {
  assert.ok(story.finds('ashby').some((f) => /no blood|none/i.test(f.text)))
  assert.ok(story.finds('northroad').every((f) => !/under|cave|tunnel|dungeon/i.test(f.text)))
})
