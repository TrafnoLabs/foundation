import assert from 'node:assert/strict'
import { test } from 'node:test'
import { clarity, ditchSpot } from './Reading.ts'
import { rules, story } from './Package.fixture.ts'

test('a reading is cards and what may be told of them', () => {
  const r = story.reading('reading')
  assert.deepEqual(r.cards.map((c) => c.place), ['past', 'present', 'future'])
  assert.deepEqual(r.tells.map((t) => t.id), ['all', 'ditch'])
})

test('stillness makes every reading at least half clear', () => {
  for (let n = 0; n < 30; n++) {
    assert.ok(clarity(n, true, rules) >= rules.reading.clear)
    assert.ok(clarity(n, false, rules) <= 0.7)
  }
})

test('the bough lies at the low corner of the field furthest east', () => {
  const s = ditchSpot({ a: { piece: 'field', x: 8, z: 7 }, b: { piece: 'field', x: 10, z: 7 }, c: { piece: 'road', x: 12, z: 7 } }, 10)
  assert.deepEqual(s, { x: 109.4, z: 90.4, field: { x: 105, z: 80, w: 10, d: 20 } })
  assert.equal(ditchSpot({}, 10), null)
})
