import assert from 'node:assert/strict'
import { test } from 'node:test'
import { breathe, humPool, spendHum, stepBody } from './Hum.ts'
import { cookWith } from './DayCard.ts'
import { at, pack, rules, story } from './Package.fixture.ts'

test('the sky sets the pool: small in the greater moon\'s dark, larger when it is full (S8)', () => {
  const pools = Array.from({ length: 30 }, (_, n) => humPool(n, rules))
  assert.equal(humPool(0, rules), 1) // greater new
  assert.ok(Math.max(...pools) >= 4 && Math.max(...pools) <= 5)
  assert.ok(pools.every((p) => p >= 1))
})

test('stillness fills the Hum a breath at a time, up to the pool; spending it chills and starves', () => {
  let b = rules.body
  for (let i = 0; i < 6; i++) b = breathe(b, 3)
  assert.equal(b.hum, 3)
  const s = spendHum(b, rules)
  assert.equal(s.hum, 2)
  assert.ok(s.chill >= 40 && s.hunger > b.hunger)
  assert.deepEqual(spendHum({ ...b, hum: 0 }, rules), { ...b, hum: 0 })
  // chilled, hunger grows faster
  const warm = stepBody({ hum: 0, chill: 0, hunger: 20 }, 60, rules)
  const cold = stepBody({ hum: 0, chill: 100, hunger: 20 }, 60, rules)
  assert.ok(cold.hunger - 20 > 2 * (warm.hunger - 20))
  assert.ok(cold.chill < 100)
})

test('hot food clears it: thyme milk the Chill, nettle soup the Hunger, from the herbal\'s herbs', () => {
  const b = { hum: 1, chill: 80, hunger: 70 }
  const milk = cookWith(b, pack.dishes.thymeMilk, { cook: 1 })
  assert.equal(milk.chill, 0)
  const soup = cookWith(b, pack.dishes.nettleSoup, { cook: 1 })
  assert.ok(soup.hunger <= 10)
})

test('what can be cooked grows with what the player learns', () => {
  const offered = (steps: string, more: object = {}) => story.dishes(at(steps, more)).map((d) => d.id)
  assert.deepEqual(offered(''), ['thymeMilk', 'nettleSoup'])
  assert.deepEqual(offered('', { items: { hedgecraft: 1 } }), ['thymeMilk', 'nettleSoup', 'poultice', 'valerianTea', 'sageBroth'])
  const items = { hedgecraft: 1, mugwort: 1, lavender: 1 }
  assert.ok(offered('', { items, lesser: 1 }).includes('tincture'))
  assert.ok(!offered('', { items, lesser: 0.5 }).includes('tincture'))
  assert.ok(!offered('truedream', { items, lesser: 1 }).includes('tincture'))
})
