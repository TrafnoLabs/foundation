import assert from 'node:assert/strict'
import { test } from 'node:test'
import { clarity } from './Reading.ts'
import { rules, story } from './Package.fixture.ts'

test('a reading is cards and what may be told of them', () => {
  const r = story.reading('fortune')
  assert.deepEqual(r.cards.map((c) => c.place), ['past', 'now'])
  assert.deepEqual(r.tells.map((t) => t.id), ['pin', 'little'])
})

test('stillness makes every reading at least half clear', () => {
  for (let n = 0; n < 30; n++) {
    assert.ok(clarity(n, true, rules) >= rules.reading.clear)
    assert.ok(clarity(n, false, rules) <= 0.7)
  }
})
