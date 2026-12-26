import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { fit, type PieceSet } from '../area/PieceSet.ts'
import { farmstead, hawksRest, SIGNPOST } from '../area/Samples.ts'
import { dragMarks, drawCard, herbSpots, LESSER_DECK } from './FirstHourStory.ts'
import { story } from './Package.fixture.ts'

test('three herbs grow by the farmstead trees, one per tree, the same each time (S7)', () => {
  const pieces = Object.fromEntries(farmstead.pieces.map((p, i) => [`p${i}`, { ...p, id: `p${i}` }]))
  const herbs = story.gathered('trees')
  const a = herbSpots(pieces, 4, herbs)
  assert.equal(a.length, 3)
  assert.deepEqual(a.map((s) => s.herb.id), herbs.map((h) => h.id))
  assert.equal(new Set(a.map((s) => s.spot)).size, 3)
  assert.deepEqual(herbSpots(pieces, 4, herbs), a)
})

test('drag marks run from the signature toward the barn, and the same seed draws the same card', () => {
  const m = dragMarks({ x: 50, z: 40 }, { x: 20, z: 40 })
  assert.ok(m.length >= 15)
  assert.ok(m[0].x < 50 && m[m.length - 1].x > 20)
  assert.ok(m.every((p) => Math.abs(p.z - 40) < 0.5))
  assert.equal(drawCard(7).id, drawCard(7).id)
  assert.ok(new Set(Array.from({ length: 40 }, (_, i) => drawCard(i).id)).size === LESSER_DECK.length)
})

test("the signpost fits the farmstead where the road leaves, and Hawk's Rest fits the kitchen set", () => {
  const farmland = JSON.parse(readFileSync(new URL('../../../../backend/features/game/piecesets/farmland.json', import.meta.url), 'utf8')) as PieceSet
  const pieces = Object.fromEntries(farmstead.pieces.map((p, i) => [`p${i}`, { ...p, id: `p${i}` }]))
  assert.equal(fit(farmland, farmstead.width, farmstead.depth, pieces, { id: '', ...SIGNPOST }), '')
  const kitchen = JSON.parse(readFileSync(new URL('../../../../backend/features/game/piecesets/kitchen.json', import.meta.url), 'utf8')) as PieceSet
  const placed: Record<string, (typeof hawksRest.pieces)[number] & { id: string }> = {}
  for (const [i, p] of hawksRest.pieces.entries()) {
    const id = p.id ?? `h${i}`
    assert.equal(fit(kitchen, hawksRest.width, hawksRest.depth, placed, { ...p, id }), '', p.piece)
    placed[id] = { ...p, id }
  }
})
