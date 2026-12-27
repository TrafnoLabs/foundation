import assert from 'node:assert/strict'
import { test } from 'node:test'
import { making } from '../story/World.fixture.ts'
import { fabAction, recipeOf, type FabState } from './Fabricator.ts'

const recipe = (id: string) => recipeOf(making, id)!
const act = (f: FabState | null, holds: object, now: number, id = 'vanes', powered = true) => fabAction(making, f, { capacity: 4, ...holds }, powered, now, recipe(id))

test('the fabricator needs power, then what it takes, then time', () => {
  assert.deepEqual(act(null, { brass: 1, parts: { bar: 2 } }, 0, 'vanes', false), { kind: 'none', why: 'it has no power: place the power source' })
  assert.equal(act(null, { brass: 0.4, parts: { bar: 2 } }, 0).kind, 'none')
  assert.equal(act(null, { brass: 1, parts: { bar: 1 } }, 0).kind, 'none')
  assert.deepEqual(act(null, { brass: 0.5, parts: { bar: 2 } }, 0), { kind: 'make', recipe: recipe('vanes') })
  assert.deepEqual(act({ item: 'vanes', at: 1000 }, {}, 2500), { kind: 'wait', seconds: 1 })
  assert.deepEqual(act({ item: 'vanes', at: 1000 }, {}, 3000), { kind: 'take', recipe: recipe('vanes') })
  assert.deepEqual(act({ item: 'vanes', at: 0 }, { vanes: 4 }, 3000), { kind: 'none', why: 'you can carry no more than 4 pairs of vanes' })
})

test('what is only found is asked for first', () => {
  assert.match((act(null, { brass: 5 }, 0, 'leaper') as { why: string }).why, /a leaping spring: salvage/)
  assert.equal(act(null, { springs: 1, brass: 0.2 }, 0, 'leaper').kind, 'none')
  assert.equal(act(null, { springs: 1, brass: 0.5 }, 0, 'leaper').kind, 'make')
  assert.deepEqual(act({ item: 'leaper', at: 0 }, {}, 1000), { kind: 'wait', seconds: 2 })
})

test('something its game no longer makes is not taken', () => {
  assert.equal(act({ item: 'gone', at: 0 }, {}, 1).kind, 'none')
})
