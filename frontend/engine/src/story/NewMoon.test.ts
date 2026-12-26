import { test } from 'node:test'
import assert from 'node:assert/strict'
import { atInn, innSpot, newMoonNight, waitForNewMoon } from './NewMoon.ts'
import { nightOf } from './Clock.ts'
import { rules } from './Package.fixture.ts'

const first = rules.clock.firstNight

test('the inn stands at the south edge in the middle (S36)', () => {
  const inn = innSpot(20, 16, 2)
  assert.deepEqual(inn, { x: 20, z: 29 })
  assert.ok(atInn(inn, { x: 21, z: 28 }))
  assert.ok(!atInn(inn, { x: 20, z: 20 }))
})

test('waiting at the inn passes to dusk on the next new-moon night (S36)', () => {
  assert.ok(newMoonNight(30, rules) && newMoonNight(60, rules) && !newMoonNight(31, rules))
  const c = waitForNewMoon({ day: 5, hour: 12 }, rules)
  assert.equal(nightOf(c, rules), 30)
  assert.equal(c.hour, 19)
  assert.deepEqual(waitForNewMoon(c, rules), c) // already that night
  // the day of a new-moon night waits only for its evening
  assert.deepEqual(waitForNewMoon({ day: 30 - first, hour: 10 }, rules), { day: 30 - first, hour: 19 })
  // the morning after waits a whole month
  assert.equal(nightOf(waitForNewMoon({ day: 31 - first, hour: 9 }, rules), rules), 60)
})
