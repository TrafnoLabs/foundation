import { test } from 'node:test'
import assert from 'node:assert/strict'
import { afterJourney, isAldermere } from './Journey.ts'

test('the road to Aldermere takes four days (S34)', () => {
  assert.ok(isAldermere('Aldermere gate'))
  assert.ok(!isAldermere("Hawk's Rest"))
  assert.deepEqual(afterJourney({ day: 23, hour: 8 }), { day: 27, hour: 12 })
})
