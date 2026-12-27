import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { ShipState } from '../ship/Ship.ts'
import { making, world } from '../story/World.fixture.ts'
import { goalsOf, type GoalsInput } from './Goals.ts'

const blocks = { gnat: 24 }
const ship = (design: string, placed: number, cargo?: ShipState['cargo']) =>
  ({ id: design, world: 'w', design, blocks: blocks[design as 'gnat'], placed: Array.from({ length: placed }, (_, i) => i), x: 0, y: 0, z: 0, q: [0, 0, 0, 1], v: [0, 0, 0], pilot: '', cargo, seq: 1 }) as ShipState
const none: GoalsInput = { walked: false, flown: false, pack: null, ships: [], progress: null }
const pack = (holds: object) => ({ capacity: 1, ...holds }) as GoalsInput['pack']
const done = (i: GoalsInput) => goalsOf(world, making, i).steps.filter((s) => s.done).map((s) => s.id)

test('a new player has every step ahead', () => {
  assert.deepEqual(done(none), [])
})

test('steps follow what the server keeps', () => {
  assert.deepEqual(done({ ...none, walked: true, pack: pack({ dust: 0.3, rock: 0 }), ships: [ship('gnat', 10)] }), ['walk', 'dig', 'gnat'])
  assert.deepEqual(done({ ...none, walked: true, pack: pack({ dust: 0, rock: 0 }), ships: [ship('gnat', 24)] }), ['walk', 'dig', 'gnat', 'build'])
})

test('a later step done counts the earlier ones', () => {
  const p = { done: { 'whole-gnat': true }, xp: {}, levels: {} }
  assert.deepEqual(done({ ...none, progress: p }), ['walk', 'dig', 'gnat', 'build', 'fly', 'whole'])
  assert.equal(done({ ...none, ships: [ship('gnat', 1, { rock: 0.5 })] }).at(-1), 'gnat')
})

test('food counts for the last step only once a gnat was built', () => {
  assert.deepEqual(done({ ...none, walked: true, pack: pack({ dust: 0, rock: 0, food: 3 }) }), ['walk'])
  assert.equal(done({ ...none, pack: pack({ dust: 0, rock: 0, food: 1 }), ships: [ship('gnat', 24)] }).length, 7)
})

test('a world without goals shows none', () => {
  assert.deepEqual(goalsOf(null, making, none), { title: '', steps: [] })
  assert.deepEqual(goalsOf({ ...world, world: {} }, making, none).steps, [])
})
