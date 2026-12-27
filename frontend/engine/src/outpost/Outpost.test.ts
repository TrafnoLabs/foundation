import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { ShipState } from '../ship/Ship.ts'
import { atOutpost, handInProblem, thrustFor } from './Outpost.ts'
import { contracts, design, making } from '../story/World.fixture.ts'

const ship = (over: Partial<ShipState>): ShipState => ({ id: 's1', design: 'skiff', x: 0, y: 110, z: 0, q: [0, 0, 0, 1], placed: [], seq: 1, ...over }) as ShipState

test('a ship counts at the outpost within 40 m of the beacon', () => {
  assert.ok(atOutpost(ship({ x: 30, y: 105 }), 100, 8))
  assert.ok(!atOutpost(ship({ x: 60, y: 90 }), 100, 8))
})

test('what keeps a contract from being handed in', () => {
  const all = Array.from({ length: 27 }, (_, i) => i)
  assert.match(handInProblem(making, contracts['first-flight'], null, null, design), /park a ship/)
  assert.match(handInProblem(making, contracts['first-flight'], ship({ placed: all.slice(0, 20) }), null, design), /7 blocks/)
  assert.equal(handInProblem(making, contracts['first-flight'], ship({ placed: all }), null, design), '')
  assert.match(handInProblem(making, contracts['beacon-iron'], ship({ cargo: { dust: 0, rock: 2, iron: 0.5 } }), null, design), /iron/)
  assert.equal(handInProblem(making, contracts['beacon-iron'], ship({ cargo: { dust: 0, rock: 0, iron: 1 } }), null, design), '')
  assert.equal(handInProblem(making, contracts['beacon-iron'], ship({}), { done: { 'beacon-iron': true }, xp: {}, levels: {} }, design), 'done')
})

test('a job of the job board is never done, needs its Trade level, and the hold to carry it (V11)', () => {
  const p = { done: { 'pad-rock': true }, xp: { trade: 40 }, levels: { trade: 1 }, jobs: { 'pad-rock': 1 } }
  assert.equal(handInProblem(making, contracts['pad-rock'], ship({ cargo: { dust: 0, rock: 3, iron: 0 } }), p, design), '')
  assert.match(handInProblem(making, contracts['pad-rock'], ship({ cargo: { dust: 0, rock: 1, iron: 0 } }), p, design), /rock/)
  assert.match(handInProblem(making, contracts['bulk-ore'], ship({ cargo: { dust: 0, rock: 0, iron: 0, ore: 40 } }), p, design), /Trade level 2/)
  assert.equal(handInProblem(making, contracts['bulk-ore'], ship({ cargo: { dust: 0, rock: 0, iron: 0, ore: 40 } }), { ...p, levels: { trade: 2 } }, design), '')
})

test('each piloting level past the first adds a tenth to thrust', () => {
  assert.equal(thrustFor(undefined), 1)
  assert.ok(Math.abs(thrustFor({ piloting: 3 }) - 1.2) < 1e-9)
})

test('the jump trial needs a jump drive fitted and iron in the hold (V28)', () => {
  const iron = { cargo: { dust: 0, rock: 0, iron: 2 } }
  assert.match(handInProblem(making, contracts['jump-trial'], ship({ design: 'prospector', ...iron }), null, design), /jump drive/)
  assert.match(handInProblem(making, contracts['jump-trial'], ship({ design: 'prospector', jump: true }), null, design), /iron/)
  assert.equal(handInProblem(making, contracts['jump-trial'], ship({ design: 'prospector', jump: true, ...iron }), null, design), '')
})
