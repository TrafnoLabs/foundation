import assert from 'node:assert/strict'
import { test } from 'node:test'
import { about } from '../story/World.fixture.ts'
import { countdown, dronesOf, SHOT_RANGE, shotHits, surgeAt, turretPick } from './Surge.ts'

const surge = about.surge!
const guard = about.turret!
const SURGE_PERIOD = surge.every * 1000
const SURGE_LENGTH = surge.lasts * 1000

test('a surge every period, on for its length, seen coming', () => {
  const t = 100 * SURGE_PERIOD
  assert.deepEqual(surgeAt(t + 1000, surge), { index: 100, active: true, startsIn: 0, into: 1000 })
  const later = surgeAt(t + SURGE_LENGTH + 1000, surge)
  assert.equal(later.active, false)
  assert.equal(later.startsIn, SURGE_PERIOD - SURGE_LENGTH - 1000)
  assert.equal(countdown(61_000), '1:01')
})

test("a surge's drones are everyone's, and wake while it lasts", () => {
  assert.deepEqual(dronesOf(7, surge), dronesOf(7, surge))
  assert.notDeepEqual(dronesOf(7, surge), dronesOf(8, surge))
  for (const d of dronesOf(7, surge)) assert.ok(d.wakes >= 0 && d.wakes < SURGE_LENGTH - 20_000)
})

test('a shot hits what is close to its line, ahead and in range', () => {
  const eye = { x: 0, y: 0, z: 0 }
  const dir = { x: 0, y: 0, z: -1 }
  assert.equal(shotHits(eye, dir, { x: 0.5, y: 0, z: -10 }), 10)
  assert.equal(shotHits(eye, dir, { x: 3, y: 0, z: -10 }), null)
  assert.equal(shotHits(eye, dir, { x: 0, y: 0, z: 10 }), null)
  assert.equal(shotHits(eye, dir, { x: 0, y: 0, z: -80 }), null)
})

test('a turret shoots the nearest awake drone within reach', () => {
  const t = { x: 0, y: 100, z: 0 }
  const drones = [
    { id: 0, at: { x: 0, y: 120, z: 0 }, gone: false },
    { id: 1, at: { x: 0, y: 110, z: 0 }, gone: true },
    { id: 2, at: null, gone: false },
    { id: 3, at: { x: 5, y: 112, z: 0 }, gone: false },
    { id: 4, at: { x: 0, y: 100, z: 40 }, gone: false },
  ]
  assert.equal(turretPick(t, guard, drones), 3)
  assert.equal(turretPick(t, guard, [drones[4]]), null)
  assert.ok(guard.range < SHOT_RANGE)
})
