import assert from 'node:assert/strict'
import { test } from 'node:test'
import { after } from './Clock.ts'
import { isAldermere } from './Journey.ts'
import { story } from './Package.fixture.ts'

test('the road to Aldermere takes four days (S34)', () => {
  assert.ok(isAldermere('Aldermere gate'))
  assert.ok(!isAldermere("Hawk's Rest"))
  assert.deepEqual(after({ day: 23, hour: 8 }, story.captions('journey').passes!), { day: 27, hour: 12 })
})
