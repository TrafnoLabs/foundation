import { test } from 'node:test'
import assert from 'node:assert/strict'
import { affordable, finishedBlocks, nextAssembly, wantedBlocks } from './Assembly.ts'
import { blockCost } from './Blueprint.ts'
import { blocks, design } from '../story/World.fixture.ts'

test('the assembler makes what the blueprints want and storage pays for', () => {
  assert.equal(affordable({ bar: 5 }, { bar: 2 }), 2)
  assert.equal(affordable({ bar: 5 }, { bar: 2, glaze: 1 }), 0)
  const only = { jar: blocks.jar, plank: blocks.plank, stone: blocks.stone, seat: blocks.seat }
  assert.deepEqual(nextAssembly(only, { bar: 7, glaze: 2 }, { plank: 2, jar: 1 }), { block: 'plank', count: 2 })
  assert.deepEqual(nextAssembly(only, { brick: 4 }, { plank: 2 }), { block: 'stone', count: 4 })
  assert.deepEqual(nextAssembly(only, { bar: 40 }), { block: 'plank', count: 10 })
  assert.equal(nextAssembly(only, { tin: 3 }), null)
  assert.deepEqual(wantedBlocks([{ types: ['plank', 'plank', 'lamp'], placed: [0] }, { placed: [] }]), { plank: 1, lamp: 1 })
  assert.deepEqual(finishedBlocks({ bar: 2, 'block:plank': 3, 'block:top': 0 }), { 'block:plank': 3 })
})

test('a finished block costs nothing to place', () => {
  assert.deepEqual(blockCost(blocks, ['plank'], 0, { blocks: { plank: 1 }, capacity: 4 }), { type: 'plank', cost: {}, finished: true })
  assert.deepEqual(blockCost(blocks, ['plank'], 0, { capacity: 4 }), { type: 'plank', cost: { bar: 1 } })
})

test('the arms of a yard place what storage holds, in block order', async () => {
  const { armPicks, yardShip } = await import('./Assembly.ts')
  const ship = { types: ['seat', 'lamp', 'plank', 'plank', 'plank'], placed: [3] }
  assert.deepEqual(armPicks(ship, { 'block:plank': 5, 'block:lamp': 1, bar: 9 }), [1, 2, 4])
  assert.deepEqual(armPicks(ship, { 'block:plank': 1 }), [2])
  assert.deepEqual(armPicks({ types: Array(12).fill('plank'), placed: [] }, { 'block:plank': 20 }).length, 8)
  const s = (id: string, design: string, z: number, placed: number[] = []) => ({ id, design, placed, blocks: 2, x: 0, y: 0, z })
  assert.equal(yardShip({ x: 0, y: 0, z: 0 }, [s('a', 'gnat', 1), s('b', 'ferry', 30), s('c', 'ferry', 10), s('d', 'ferry', 2, [0, 1])], design)?.id, 'c')
})
