import assert from 'node:assert/strict'
import { test } from 'node:test'
import { making } from '../story/World.fixture.ts'
import { digLimits, missing, moreToLearn, nextRecipe } from './Crafting.ts'

const recipe = (id: string) => making.at('bench').find((r) => r.id === id)!
const pack = (holds: object) => ({ capacity: 4, ...holds })

test('a drill takes ore and rock', () => {
  assert.match(missing(making, recipe('drill'), pack({ ore: 1, rock: 3 })), /2 m³ of ore and 1 m³ of rock/)
  assert.equal(missing(making, recipe('drill'), pack({ ore: 2, rock: 1 })), '')
  assert.deepEqual(making.without(pack({ ore: 2.5, rock: 1.2, dust: 0.3 }), recipe('drill').takes), pack({ ore: 0.5, rock: 0.2, dust: 0.3 }))
})

test('the drill digs wider and faster than hands', () => {
  const hand = digLimits(making, {})
  const d = digLimits(making, { drill: true })
  assert.ok(d.maxBrush > hand.maxBrush * 2)
  assert.ok(d.repeat < hand.repeat / 2)
})

test('the bench offers the drill, then the turret, then nothing', () => {
  assert.equal(nextRecipe(making, undefined)?.id, 'drill')
  assert.equal(nextRecipe(making, { drill: true })?.id, 'turret')
  assert.equal(nextRecipe(making, { drill: true, turret: true })?.id, 'scanner')
  assert.equal(nextRecipe(making, { drill: true, turret: true, scanner: true })?.id, 'airTank')
  assert.equal(nextRecipe(making, { drill: true, turret: true, scanner: true, airTank: true }), null)
  assert.match(missing(making, recipe('turret'), pack({ ore: 2, rock: 1 })), /1\.5 m³ of rock/)
})

test('a manual from a wreck teaches the powered drill, built on the hand drill', () => {
  const all = { drill: true, turret: true, scanner: true, airTank: true }
  assert.equal(nextRecipe(making, all, {}), null)
  assert.ok(moreToLearn(making, {}))
  assert.ok(!moreToLearn(making, { powerDrill: true }))
  assert.equal(nextRecipe(making, { drill: true, turret: true }, { powerDrill: true })?.id, 'powerDrill')
  assert.equal(nextRecipe(making, { turret: true }, { powerDrill: true })?.id, 'drill')
  assert.deepEqual(digLimits(making, { drill: true, powerDrill: true }), { maxBrush: 6, repeat: 0.07, name: 'powered drill' })
})

test('the scanner and the air tank take iron from the forge', () => {
  assert.equal(missing(making, recipe('scanner'), pack({ ore: 3, rock: 3 })), 'an ore scanner takes 1 m³ of iron and 0.5 m³ of ore from your pack')
  assert.equal(missing(making, recipe('scanner'), pack({ ore: 0.5, iron: 1 })), '')
  assert.equal(missing(making, recipe('airTank'), pack({ iron: 1 })), 'an iron air tank takes 1.5 m³ of iron and 0.5 m³ of rock from your pack')
})
