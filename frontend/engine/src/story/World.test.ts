import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Progress } from '../outpost/Outpost.ts'
import { contractList, finished, nameOf, opened, type ShipDesign } from './World.ts'
import { design, world } from './World.fixture.ts'

const player = (over: Partial<Progress> = {}): Progress => ({ done: {}, xp: {}, levels: {}, ...over })
const made = (over: Partial<ShipDesign>): ShipDesign => ({ id: 'raft', title: 'Mud raft', description: '', blockSize: 1, blocks: [], ...over })

test('a design opens by itself, by another, or by a skill', () => {
  assert.ok(opened(made({}), null))
  const locked = made({ opens: { with: ['punt'], skill: 'rowing', level: 3, says: 'no' } })
  assert.ok(!opened(locked, null))
  assert.ok(!opened(locked, player({ levels: { rowing: 2 } })))
  assert.ok(opened(locked, player({ levels: { rowing: 3 } })))
  assert.ok(opened(locked, player({ unlocked: { punt: true } })))
  assert.ok(opened(locked, player({ unlocked: { raft: true } })))
  assert.ok(!opened(made({ opens: { with: ['punt'], says: 'no' } }), player()))
})

test('a building does what its design says once all of it stands', () => {
  const hut = made({ id: 'hut', can: { bed: { at: 'mat' } } })
  const designs = (id: string) => (id === 'hut' ? hut : undefined)
  assert.ok(finished('bed', { design: 'hut', placed: [0, 1], blocks: 2 }, designs))
  assert.ok(!finished('bed', { design: 'hut', placed: [0], blocks: 2 }, designs))
  assert.ok(!finished('forge', { design: 'hut', placed: [0, 1], blocks: 2 }, designs))
  assert.ok(!finished('bed', { design: 'gone', placed: [], blocks: 0 }, designs))
  assert.equal(nameOf(() => made({}), 'raft'), 'mud raft')
  assert.equal(nameOf(designs, 'gone'), 'gone')
})

test('the outpost offers its contracts in its own order', () => {
  const list = contractList(world)
  assert.deepEqual(list?.contracts.map((c) => c.id), world.world?.outpost?.contracts)
  assert.equal(contractList({ designs: {} }), null)
  assert.equal(contractList(null), null)
  assert.ok(design('skiff'))
})
