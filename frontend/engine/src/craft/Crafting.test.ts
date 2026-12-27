import assert from 'node:assert/strict'
import { test } from 'node:test'
import { making } from '../story/World.fixture.ts'
import { digLimits, missing, moreToLearn, nextRecipe } from './Crafting.ts'

const recipe = (id: string) => making.at('bench').find((r) => r.id === id)!
const pack = (holds: object) => ({ capacity: 4, ...holds })

test('a tool takes what its recipe says', () => {
  assert.match(missing(making, recipe('pick'), pack({ ore: 0.5, rock: 3 })), /1 m³ of ore and 0\.5 m³ of rock/)
  assert.equal(missing(making, recipe('pick'), pack({ ore: 1, rock: 0.5 })), '')
  assert.deepEqual(making.without(pack({ ore: 1.5, rock: 0.75, dust: 0.3 }), recipe('pick').takes), pack({ ore: 0.5, rock: 0.25, dust: 0.3 }))
  assert.equal(missing(making, recipe('rod'), pack({ ore: 3 })), 'a finding rod takes 0.5 m³ of brass from your pack')
})

test('a digging tool digs wider and faster than hands', () => {
  const hand = digLimits(making, {})
  const pick = digLimits(making, { pick: true })
  assert.ok(pick.maxBrush > hand.maxBrush && pick.repeat < hand.repeat)
  assert.deepEqual(digLimits(making, { pick: true, ram: true }), { maxBrush: 5, repeat: 0.08, name: 'ram' })
})

test('the bench offers what is not made yet, in order, then nothing', () => {
  assert.equal(nextRecipe(making, undefined)?.id, 'pick')
  assert.equal(nextRecipe(making, { pick: true })?.id, 'scarecrow')
  assert.equal(nextRecipe(making, { pick: true, scarecrow: true })?.id, 'rod')
  assert.equal(nextRecipe(making, { pick: true, scarecrow: true, rod: true, bottle: true }), null)
})

test('a manual teaches a tool that is built on another', () => {
  const all = { pick: true, scarecrow: true, rod: true, bottle: true }
  assert.equal(nextRecipe(making, all, {}), null)
  assert.ok(moreToLearn(making, {}))
  assert.ok(!moreToLearn(making, { ram: true }))
  assert.equal(nextRecipe(making, all, { ram: true })?.id, 'ram')
  assert.equal(nextRecipe(making, { scarecrow: true }, { ram: true })?.id, 'pick')
})
