import assert from 'node:assert/strict'
import { test } from 'node:test'
import { making } from '../story/World.fixture.ts'
import { listed, Making, told } from './Making.ts'

test('amounts are said as their materials are called', () => {
  assert.deepEqual(making.each({ bar: 3, ore: 2 }), ['3 tin bars', '2 m³ of ore'])
  assert.deepEqual(making.each({ springs: 1 }), ['a leaping spring'])
  assert.equal(making.amount('ore', 0.25, ''), '0.25 m³ ore')
  assert.equal(making.several('block:top'), 'finished top')
  assert.equal(listed(['a', 'b', 'c'], 'or'), 'a, b or c')
  assert.equal(told('{load} m³ of {what}', { load: 2 }), '2 m³ of {what}')
})

test('a pack keeps each material where the server does', () => {
  const pack = { dust: 1, rock: 1, minerals: { salt: 0.5 }, parts: { bar: 2 }, blocks: { top: 1 }, capacity: 4 }
  const next = making.changed(pack, { salt: 0.25, bar: 1, brass: 0.5, vanes: 1, 'block:top': -1 })
  assert.deepEqual(next, { ...pack, minerals: { salt: 0.75 }, parts: { bar: 3 }, blocks: { top: 0 }, brass: 0.5, vanes: 1 })
  // things, parts and finished blocks take no room
  assert.equal(making.used(next), 3.25)
  assert.deepEqual(making.short(next, { bar: 3, glaze: 1, rock: 2 }).sort(), ['glaze', 'rock'])
  assert.equal(making.without(pack, { rock: 5 }).rock, 0)
})

test('what is held is told, dust and rock always', () => {
  assert.deepEqual(making.holdings((id) => ({ ore: 1, bar: 2 })[id] ?? 0), ['dust 0.00', 'rock 0.00', 'ore 1.00', 'tin bars 2'])
})

test('tools and fittings are known by what they do', () => {
  assert.equal(making.digger({ pick: true, ram: true })?.id, 'ram')
  assert.equal(making.scanner({ rod: true })?.scans.range, 30)
  assert.equal(making.guard({ pick: true }), undefined)
  assert.equal(making.fitting({ vanes: 1, capacity: 4 } as never, 'thrust')?.id, 'vanes')
  assert.equal(making.fitting({ vanes: 1, capacity: 4 } as never, 'jump'), undefined)
})

test('a game with nothing to make offers nothing', () => {
  const none = new Making()
  assert.deepEqual([none.veins, none.at('bench'), none.used({ rock: 2, capacity: 4 })], [[], [], 0])
})
