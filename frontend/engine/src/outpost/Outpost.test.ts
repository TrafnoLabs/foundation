import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { ShipState } from '../ship/Ship.ts'
import { atOutpost, handInProblem, thrustFor } from './Outpost.ts'
import { contracts, design, making } from '../story/World.fixture.ts'

const ship = (over: Partial<ShipState>): ShipState => ({ id: 's1', design: 'gnat', x: 0, y: 110, z: 0, q: [0, 0, 0, 1], placed: [], seq: 1, ...over }) as ShipState

test('a ship counts at the outpost within 40 m of the beacon', () => {
  assert.ok(atOutpost(ship({ x: 30, y: 105 }), 100, 8))
  assert.ok(!atOutpost(ship({ x: 60, y: 90 }), 100, 8))
})

test('what keeps a contract from being handed in', () => {
  const all = Array.from({ length: 24 }, (_, i) => i)
  assert.match(handInProblem(making, contracts['whole-gnat'], null, null, design), /park a ship/)
  assert.match(handInProblem(making, contracts['whole-gnat'], ship({ placed: all.slice(0, 17) }), null, design), /7 blocks/)
  assert.equal(handInProblem(making, contracts['whole-gnat'], ship({ placed: all }), null, design), '')
  assert.match(handInProblem(making, contracts['yard-plan'], ship({}), null, design), /tin bars/)
  assert.equal(handInProblem(making, contracts['whole-gnat'], ship({}), { done: { 'whole-gnat': true }, xp: {}, levels: {} }, design), 'done')
})

test('a job is never done, may need a level, and the hold to carry it', () => {
  const p = { done: { 'stone-run': true }, xp: { trade: 40 }, levels: { trade: 1 }, jobs: { 'stone-run': 1 } }
  assert.equal(handInProblem(making, contracts['stone-run'], ship({ cargo: { rock: 3 } }), p, design), '')
  assert.match(handInProblem(making, contracts['stone-run'], ship({ cargo: { rock: 1 } }), p, design), /rock/)
  const ferry = ship({ design: 'ferry', cargo: { ore: 40 } })
  assert.match(handInProblem(making, contracts['ore-run'], ferry, p, design), /Trade level 2/)
  assert.equal(handInProblem(making, contracts['ore-run'], ferry, { ...p, levels: { trade: 2 } }, design), '')
})

test('each piloting level past the first adds a tenth to thrust', () => {
  assert.equal(thrustFor(undefined), 1)
  assert.ok(Math.abs(thrustFor({ piloting: 3 }) - 1.2) < 1e-9)
})

test('a job may ask for a ship that can jump', () => {
  const brass = { cargo: { brass: 2 } }
  assert.match(handInProblem(making, contracts.leap, ship(brass), null, design), /can jump/)
  assert.match(handInProblem(making, contracts.leap, ship({ jump: true }), null, design), /brass/)
  assert.equal(handInProblem(making, contracts.leap, ship({ jump: true, ...brass }), null, design), '')
})
