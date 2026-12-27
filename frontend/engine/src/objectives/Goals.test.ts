import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { ShipState } from '../ship/Ship.ts'
import { making, world } from '../story/World.fixture.ts'
import { goalsOf, type GoalsInput } from './Goals.ts'

const blocks = { skiff: 27, prospector: 32, hauler: 58 }
const ship = (design: string, placed: number, cargo?: ShipState['cargo']) =>
  ({ id: design, world: 'w', design, blocks: blocks[design as 'skiff'], placed: Array.from({ length: placed }, (_, i) => i), x: 0, y: 0, z: 0, q: [0, 0, 0, 1], v: [0, 0, 0], pilot: '', cargo, seq: 1 }) as ShipState
const none: GoalsInput = { walked: false, flown: false, pack: null, ships: [], progress: null }
const pack = (holds: object) => ({ capacity: 1, ...holds }) as GoalsInput['pack']
const done = (i: GoalsInput) => goalsOf(world, making, i).steps.filter((s) => s.done).map((s) => s.id)

test('a new player has every step ahead', () => {
  assert.deepEqual(done(none), [])
})

test('steps follow what the server keeps', () => {
  assert.deepEqual(done({ ...none, walked: true, pack: pack({ dust: 0.3, rock: 0 }), ships: [ship('skiff', 10)] }), ['walk', 'dig', 'skiff'])
  assert.deepEqual(done({ ...none, walked: true, pack: pack({ dust: 0, rock: 0 }), ships: [ship('skiff', 27)] }), ['walk', 'dig', 'skiff', 'build'])
})

test('a later step done counts the earlier ones', () => {
  const p = { done: { 'first-flight': true }, xp: {}, levels: {} }
  assert.deepEqual(done({ ...none, progress: p }), ['walk', 'dig', 'skiff', 'build', 'fly', 'firstFlight'])
  assert.equal(done({ ...none, ships: [ship('prospector', 32, { dust: 0, rock: 0, iron: 0.5 })] }).at(-1), 'iron')
})

test('food from a fish or a hunt does not finish the first hour', () => {
  assert.deepEqual(done({ ...none, walked: true, pack: pack({ dust: 0, rock: 0, food: 3 }) }), ['walk'])
  assert.equal(done({ ...none, pack: pack({ dust: 0, rock: 0, food: 1 }), ships: [ship('hauler', 58)] }).length, 13)
})

test('a world without goals shows none', () => {
  assert.deepEqual(goalsOf(null, making, none), { title: '', steps: [] })
  assert.deepEqual(goalsOf({ ...world, world: {} }, making, none).steps, [])
})
