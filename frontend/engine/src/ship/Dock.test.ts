import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { ShipState } from './Ship.ts'
import { bayFree, docked, freeBayNear, launchPlan, launchTower, parkPlan } from './Dock.ts'
import { design as salt } from '../story/World.fixture.ts'

// a ship built in a slip that needs no mast to leave it
const design = (id: string) => (id === 'dinghy' ? { ...salt('ferry')!, id, launchesFrom: undefined } : salt(id))

const mk = (id: string, design: string, z: number, more: Partial<ShipState> = {}): ShipState => ({
  id, world: 'w', design, blocks: 2, placed: [0, 1], x: 0, y: 0, z, q: [0, 0, 0, 1], v: [0, 0, 0], pilot: '', seq: 1, ...more,
})

test('a ship launches from its bay once finished', () => {
  const k = mk('k', 'dinghy', 0, { bay: 'b' })
  assert.equal(docked(k), true)
  assert.deepEqual(launchPlan(k, [k], design), { ok: true })
  assert.equal(launchPlan({ ...k, placed: [0] }, [k], design).ok, false)
  assert.equal(launchPlan(mk('s', 'gnat', 0), [], design).ok, false)
})

test('a heavy ship needs an open tower within reach', () => {
  const f = mk('f', 'ferry', 0, { bay: 'b' })
  const shut = mk('t1', 'mast', 10)
  const far = mk('t2', 'mast', 60, { port: ['p'] })
  const open = mk('t3', 'mast', 30, { port: ['p'] })
  assert.equal(launchPlan(f, [f, shut, far], design).ok, false)
  assert.equal(launchTower(f, [shut, far, open], design)?.id, 't3')
  assert.deepEqual(launchPlan(f, [f, shut, far, open], design), { ok: true, tower: 't3' })
})

test('a bay floor holds one ship', () => {
  assert.equal(bayFree(mk('b', 'slip', 0)), true)
  assert.equal(bayFree(mk('b', 'slip', 0, { holds: 'k' })), false)
})

test('a flown ship parks slowly on a free bay floor', () => {
  const k = mk('k', 'dinghy', 0)
  const full = mk('b1', 'slip', 2, { holds: 'x' })
  const free = mk('b2', 'slip', 8)
  const half = mk('b3', 'slip', 1, { placed: [0] })
  const at = { x: 0, y: 0, z: 0 }
  assert.equal(freeBayNear(at, 'w', [full, half, free], design)?.id, 'b2')
  assert.deepEqual(parkPlan(k, at, 1, [k, full, free], design), { ok: true, bay: 'b2' })
  assert.equal(parkPlan(k, at, 3, [k, free], design).ok, false)
  assert.equal(parkPlan(k, { x: 0, y: 0, z: 40 }, 0, [k, free], design).ok, false)
  assert.equal(parkPlan({ ...k, bay: 'b2' }, at, 0, [free], design).ok, false)
  assert.equal(parkPlan(mk('s', 'gnat', 0), at, 0, [free], design).ok, false)
  assert.equal(freeBayNear(at, 'other', [free], design), null)
})
