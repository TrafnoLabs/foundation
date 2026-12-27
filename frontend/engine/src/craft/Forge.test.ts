import { test } from 'node:test'
import assert from 'node:assert/strict'
import { components, forgeAction, forgeSpec, forging, given, storable, smeltLeft, taken } from './Forge.ts'
import type { PackLike } from './Making.ts'
import { design, making } from '../story/World.fixture.ts'

const load = (id: string) => forging(making, id)!
const holding = (over: object): PackLike => ({ dust: 0, rock: 0, ...{ ore: 3, iron: 0 }, ...over, capacity: 4 })
const pack = holding({})

test('the forge takes up to 2 m³ of ore, then smelts for 45 s a m³', () => {
  assert.deepEqual(forgeAction(making, null, pack, 0), { kind: 'smelt', recipe: load('ore'), load: 2 })
  assert.equal(forgeAction(making, null, holding({ ore: 0 }), 0).kind, 'none')
  const f = { ore: 2, at: 1000 }
  assert.equal(smeltLeft(making, f, 1000), 90_000)
  assert.deepEqual(forgeAction(making, f, pack, 46_000), { kind: 'wait', seconds: 45 })
  assert.deepEqual(forgeAction(making, f, holding({ ore: 1 }), 91_000), { kind: 'take', recipe: load('ore'), what: 'iron', count: 1.6 })
  assert.equal(forgeAction(making, f, { ...pack, rock: 3 }, 91_000).kind, 'none')
  assert.equal(given(making, load('ore'), 0.02).count, 0.016)
})

test('V30: the forge refines a mineral into components, and rock into cement', () => {
  const p = { dust: 0, rock: 1, ore: 0, iron: 0, minerals: { ferrite: 0.5, silica: 1.2, ice: 3 }, capacity: 4 }
  // ice is not refined; silica is the mineral held most
  assert.deepEqual(forgeAction(making, null, p, 0), { kind: 'smelt', recipe: load('silica'), load: 1.2 })
  assert.deepEqual(forgeAction(making, null, { ...p, minerals: {}, parts: { lime: 2 } }, 0), { kind: 'smelt', recipe: load('rock'), load: 1 })
  assert.equal(forgeAction(making, null, { ...p, minerals: {} }, 0).kind, 'none') // V33: no lime, no cement
  assert.equal(forgeAction(making, null, { ...p, rock: 0.1, minerals: {} }, 0).kind, 'none')
  const f = { ore: 1.2, at: 0, kind: 'silica' }
  assert.equal(smeltLeft(making, f, 0), 72_000)
  assert.deepEqual(forgeAction(making, f, p, 72_000), { kind: 'take', recipe: load('silica'), what: 'solarCell', count: 4 })
  assert.equal(given(making, load('ferrite'), 0.5).count, 4)
  assert.equal(given(making, load('rock'), 1).count, 6)
})

test('V33: limestone burns into lime, cement takes lime, and coal fuels the forge', () => {
  const p = { dust: 0, rock: 3, ore: 0, iron: 0, minerals: { limestone: 1, coal: 0.3 }, parts: { lime: 1 }, capacity: 4 }
  // coal is fuel, not a load; limestone is the mineral to burn
  assert.deepEqual(forgeAction(making, null, p, 0), { kind: 'smelt', recipe: load('limestone'), load: 1, fuel: 'coal' })
  assert.equal(given(making, load('limestone'), 1).count, 6)
  // one sack of lime makes cement of half a m³ of rock
  assert.deepEqual(forgeAction(making, null, { ...p, minerals: {} }, 0), { kind: 'smelt', recipe: load('rock'), load: 0.5 })
  assert.equal(taken(making, load('rock'), 0.5).lime, 1)
  assert.equal(taken(making, load('rock'), 1.2).lime, 3)
  // a fuelled load is done twice as fast
  assert.equal(smeltLeft(making, { ore: 1, at: 0, kind: 'limestone', rate: 2 }, 0), 15_000)
})

test('a refinery takes loads of up to 8 m³ (V35)', () => {
  const p = { dust: 0, rock: 0, minerals: { ferrite: 3 }, capacity: 4 }
  assert.deepEqual(forgeAction(making, null, p, 0), { kind: 'smelt', recipe: load('ferrite'), load: 2 })
  assert.deepEqual(forgeAction(making, null, p, 0, forgeSpec(design('refinehouse'))), { kind: 'smelt', recipe: load('ferrite'), load: 3 })
  assert.equal(forgeSpec(design('cabin')).rate, 1)
})

test('storage feeds a refinery and holds the pack (V36)', () => {
  const p = { dust: 0.5, rock: 0, iron: 1, minerals: { coal: 0.2, ferrite: 0.5 }, parts: { plate: 3 }, capacity: 4 }
  assert.deepEqual(storable(making, p), { iron: 1, ferrite: 0.5, plate: 3 })
  const empty = { dust: 0, rock: 0, minerals: { coal: 0.2 }, capacity: 4 }
  assert.deepEqual(forgeAction(making, null, empty, 0, forgeSpec(design('refinehouse')), { ferrite: 12, rock: 30 }), { kind: 'smelt', recipe: load('ferrite'), load: 8, fuel: 'coal', fromStock: true })
  assert.deepEqual(components(making, { ferrite: 2, plate: 5, iron: 1 }), { plate: 5 })
})
