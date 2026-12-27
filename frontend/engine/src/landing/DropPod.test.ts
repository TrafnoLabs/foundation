import assert from 'node:assert/strict'
import { test } from 'node:test'
import { about } from '../story/World.fixture.ts'
import { dropHeight } from './DropPod.ts'

const by = about.landing!

test('the pod falls from its height to the ground, slowing at the end', () => {
  assert.equal(dropHeight(0, by), by.height)
  assert.equal(dropHeight(by.seconds, by), 0)
  const late = dropHeight(by.seconds - 0.5, by) - dropHeight(by.seconds, by)
  const early = dropHeight(0, by) - dropHeight(0.5, by)
  assert.ok(late < early / 10, `brakes: ${early} then ${late}`)
})
