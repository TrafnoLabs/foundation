import assert from 'node:assert/strict'
import { test } from 'node:test'
import { making } from '../story/World.fixture.ts'
import { fabAction, recipeOf, type FabState } from './Fabricator.ts'

const recipe = (id: string) => recipeOf(making, id)!
const act = (f: FabState | null, holds: object, now: number, id = 'circuit', powered = true) => fabAction(making, f, { capacity: 4, ...holds }, powered, now, recipe(id))

test('the fabricator needs power, then iron and ore, then time', () => {
  assert.deepEqual(act(null, { iron: 1, ore: 1 }, 0, 'circuit', false), { kind: 'none', why: 'no power: place the solar panel on the roof' })
  assert.equal(act(null, { iron: 0.4, ore: 1 }, 0).kind, 'none')
  assert.deepEqual(act(null, { iron: 0.5, ore: 0.25 }, 0), { kind: 'make', recipe: recipe('circuit') })
  assert.deepEqual(act({ item: 'circuit', at: 1000 }, {}, 28_500), { kind: 'wait', seconds: 3 })
  assert.deepEqual(act({ item: 'circuit', at: 1000 }, {}, 31_000), { kind: 'take', recipe: recipe('circuit') })
  assert.deepEqual(act({ item: 'circuit', at: 0 }, { circuits: 20 }, 30_000), { kind: 'none', why: 'you can carry no more than 20 circuit boards' })
})

test('an ion thruster kit takes iron, two boards and a minute', () => {
  assert.equal(act(null, { iron: 1, circuits: 1 }, 0, 'ionKit').kind, 'none')
  assert.equal(act(null, { iron: 1, circuits: 2 }, 0, 'ionKit').kind, 'make')
  assert.equal(act({ item: 'ionKit', at: 0 }, {}, 30_000).kind, 'wait')
  assert.deepEqual(act({ item: 'ionKit', at: 0 }, { circuits: 20 }, 60_000), { kind: 'take', recipe: recipe('ionKit') })
})

test('a jump drive needs a jump coil, then iron, ore and boards, and takes the longest (V27)', () => {
  assert.match((act(null, { iron: 5, ore: 5, circuits: 5 }, 0, 'jumpDrive') as { why: string }).why, /a jump coil: salvage/)
  assert.equal(act(null, { coils: 1, iron: 1, ore: 0.5, circuits: 2 }, 0, 'jumpDrive').kind, 'none')
  assert.equal(act(null, { coils: 1, iron: 1, ore: 1, circuits: 2 }, 0, 'jumpDrive').kind, 'make')
  assert.deepEqual(act({ item: 'jumpDrive', at: 0 }, {}, 60_000), { kind: 'wait', seconds: 30 })
})

test('something its game no longer makes is not taken', () => {
  assert.equal(act({ item: 'gone', at: 0 }, {}, 1).kind, 'none')
})
