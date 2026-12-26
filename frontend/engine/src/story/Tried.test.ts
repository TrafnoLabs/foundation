import assert from 'node:assert/strict'
import { test } from 'node:test'
import { TRIED_NIGHT } from './Tried.ts'

test('one comes the night the ward is tried, and it is a short one (S23)', () => {
  assert.equal(TRIED_NIGHT.raiders, 1)
  assert.ok(TRIED_NIGHT.length < 180)
})
