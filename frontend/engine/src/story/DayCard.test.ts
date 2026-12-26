import assert from 'node:assert/strict'
import { test } from 'node:test'
import { aching, cookWith, drawCard, spendWith } from './DayCard.ts'
import { pack, rules, story } from './Package.fixture.ts'

test('the deck keeps its order, and the day decides the card', () => {
  assert.deepEqual(story.deck.map((c) => c.id), ['hearth', 'lantern', 'hare', 'frost', 'wren'])
  for (const c of story.deck) assert.ok(c.effect?.line)
  assert.equal(story.dayCard(5, 0), null)
  assert.equal(story.dayCard(5, 2)?.id, drawCard(story.deck, 7).id)
  assert.equal(new Set(Array.from({ length: 40 }, (_, i) => drawCard(story.deck, i).id)).size, story.deck.length)
})

test('the Frost chills more for a Hum; the Hearth makes food do more', () => {
  const b = { hum: 3, chill: 10, hunger: 50 }
  assert.equal(spendWith(b, { chill: 1 }, rules).chill, 50)
  assert.equal(spendWith(b, { chill: pack.cards.frost.effect!.chill! }, rules).chill, 70)
  assert.deepEqual(spendWith({ ...b, hum: 0 }, { chill: 1.5 }, rules), { ...b, hum: 0 })
  const d = pack.dishes.nettleSoup
  const cold = { hum: 0, chill: 80, hunger: 80 }
  const plain = cookWith(cold, d, { cook: 1 })
  const warm = cookWith(cold, d, { cook: pack.cards.hearth.effect!.cook! })
  assert.ok(warm.chill < plain.chill && warm.hunger <= plain.hunger)
})

test('an ache keeps a little of the Chill', () => {
  assert.equal(aching({ hum: 1, chill: 5, hunger: 10 }, 30).chill, 30)
  assert.equal(aching({ hum: 1, chill: 50, hunger: 10 }, 30).chill, 50)
})

test('days in a row draw varied cards', () => {
  for (const seed of [1, 77, 123456]) {
    const week = new Set(Array.from({ length: 7 }, (_, d) => story.dayCard(seed, d + 1)!.id))
    assert.ok(week.size >= 3, `seed ${seed}: ${[...week]}`)
  }
})
