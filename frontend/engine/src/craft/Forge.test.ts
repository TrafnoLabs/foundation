import { test } from 'node:test'
import assert from 'node:assert/strict'
import { components, forgeAction, forgeSpec, forging, given, storable, smeltLeft, taken } from './Forge.ts'
import type { PackLike } from './Making.ts'
import { design, making } from '../story/World.fixture.ts'

const load = (id: string) => forging(making, id)!
const holding = (over: object): PackLike => ({ dust: 0, rock: 0, ...over, capacity: 4 })

test('a forge takes a load, works on it for a while, and gives what it made', () => {
  const pack = holding({ ore: 3 })
  assert.deepEqual(forgeAction(making, null, pack, 0), { kind: 'smelt', recipe: load('ore'), load: 2 })
  assert.equal(forgeAction(making, null, holding({}), 0).kind, 'none')
  const f = { ore: 2, at: 1000 }
  assert.equal(smeltLeft(making, f, 1000), 4000)
  assert.deepEqual(forgeAction(making, f, pack, 3000), { kind: 'wait', seconds: 2 })
  assert.deepEqual(forgeAction(making, f, holding({ ore: 1 }), 5000), { kind: 'take', recipe: load('ore'), what: 'brass', count: 1.6 })
  assert.equal(forgeAction(making, f, holding({ ore: 3, rock: 1 }), 5000).kind, 'none') // no room for it
  assert.equal(given(making, load('ore'), 0.02).count, 0.016)
})

test('a forge makes parts of a mineral, the one held most first', () => {
  const p = holding({ minerals: { tin: 0.5, salt: 1.25 } })
  assert.deepEqual(forgeAction(making, null, p, 0), { kind: 'smelt', recipe: load('salt'), load: 1.25 })
  const f = { ore: 1.25, at: 0, kind: 'salt' }
  assert.equal(smeltLeft(making, f, 0), 2500)
  assert.deepEqual(forgeAction(making, f, p, 2500), { kind: 'take', recipe: load('salt'), what: 'glaze', count: 10 })
  assert.equal(given(making, load('tin'), 0.5).count, 4)
})

test('rock is fired with what else its recipe takes', () => {
  assert.deepEqual(forgeAction(making, null, holding({ rock: 1, parts: { glaze: 4 } }), 0), { kind: 'smelt', recipe: load('rock'), load: 1 })
  assert.equal(forgeAction(making, null, holding({ rock: 1 }), 0).kind, 'none')
  assert.equal(forgeAction(making, null, holding({ rock: 0.1, parts: { glaze: 4 } }), 0).kind, 'none')
  // one pot of glaze does for half a m³
  assert.deepEqual(forgeAction(making, null, holding({ rock: 3, parts: { glaze: 1 } }), 0), { kind: 'smelt', recipe: load('rock'), load: 0.5 })
  assert.equal(taken(making, load('rock'), 0.5).glaze, 1)
  assert.equal(taken(making, load('rock'), 1.2).glaze, 3)
})

test('fuel is burned with a load, which is done sooner', () => {
  const p = holding({ minerals: { salt: 1, peat: 2 } })
  assert.deepEqual(forgeAction(making, null, p, 0), { kind: 'smelt', recipe: load('salt'), load: 1, fuel: 'peat' })
  assert.equal(smeltLeft(making, { ore: 1, at: 0, kind: 'salt', rate: 2 }, 0), 1000)
})

test('a bigger forge takes bigger loads, and storage may feed it', () => {
  assert.equal(forgeSpec(design('hut')).rate, 1)
  const yard = forgeSpec(design('yard'))
  const p = holding({ minerals: { tin: 3 } })
  assert.deepEqual(forgeAction(making, null, p, 0), { kind: 'smelt', recipe: load('tin'), load: 2 })
  assert.deepEqual(forgeAction(making, null, p, 0, yard), { kind: 'smelt', recipe: load('tin'), load: 3 })
  assert.deepEqual(forgeAction(making, null, holding({ minerals: { peat: 0.2 } }), 0, yard, { tin: 12, rock: 30 }), { kind: 'smelt', recipe: load('tin'), load: 8, fuel: 'peat', fromStock: true })
  assert.deepEqual(storable(making, holding({ dust: 0.5, brass: 1, minerals: { peat: 0.2, tin: 0.5 }, parts: { bar: 3 } })), { brass: 1, tin: 0.5, bar: 3 })
  assert.deepEqual(components(making, { tin: 2, bar: 5, brass: 1 }), { bar: 5 })
})
