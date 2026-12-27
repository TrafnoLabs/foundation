import assert from 'node:assert/strict'
import { test } from 'node:test'
import { making } from '../story/World.fixture.ts'
import { listed, Making, told } from './Making.ts'

test('amounts are said as their materials are called', () => {
  assert.deepEqual(making.each({ plate: 3, ore: 2 }), ['3 steel plates', '2 m³ of ore'])
  assert.deepEqual(making.each({ coils: 1 }), ['a jump coil'])
  assert.equal(making.amount('ore', 0.25, ''), '0.25 m³ ore')
  assert.equal(making.several('block:gyro'), 'finished gyro')
  assert.equal(listed(['a', 'b', 'c'], 'or'), 'a, b or c')
  assert.equal(told('{load} m³ of {what}', { load: 2 }), '2 m³ of {what}')
})

test('a pack keeps each material where the server does', () => {
  const pack = { dust: 1, rock: 1, minerals: { ice: 0.5 }, parts: { plate: 2 }, blocks: { gyro: 1 }, capacity: 4 }
  const next = making.changed(pack, { ice: 0.25, plate: 1, iron: 0.5, kits: 1, 'block:gyro': -1 })
  assert.deepEqual(next, { ...pack, minerals: { ice: 0.75 }, parts: { plate: 3 }, blocks: { gyro: 0 }, iron: 0.5, kits: 1 })
  // things, parts and finished blocks take no room
  assert.equal(making.used(next), 3.25)
  assert.deepEqual(making.short(next, { plate: 3, wire: 1, rock: 2 }).sort(), ['rock', 'wire'])
  assert.equal(making.without(pack, { rock: 5 }).rock, 0)
})

test('what is held is told, dust and rock always', () => {
  assert.deepEqual(making.holdings((id) => ({ ore: 1, plate: 2 })[id] ?? 0), ['dust 0.00', 'rock 0.00', 'ore 1.00', 'steel plates 2'])
})

test('tools and fittings are known by what they do', () => {
  assert.equal(making.digger({ drill: true, powerDrill: true })?.id, 'powerDrill')
  assert.equal(making.scanner({ scanner: true })?.scans.range, 36)
  assert.equal(making.guard({ drill: true }), undefined)
  assert.equal(making.fitting({ kits: 1, capacity: 4 } as never, 'thrust')?.id, 'kits')
  assert.equal(making.fitting({ kits: 1, capacity: 4 } as never, 'jump'), undefined)
})

test('a game with nothing to make offers nothing', () => {
  const none = new Making()
  assert.deepEqual([none.veins, none.at('bench'), none.used({ rock: 2, capacity: 4 })], [[], [], 0])
})
