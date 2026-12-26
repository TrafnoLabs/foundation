import assert from 'node:assert/strict'
import { test } from 'node:test'
import { moons } from '../sky/Moons.ts'
import { after, isDay, nightOf } from './Clock.ts'
import { waitForNewMoon } from './NewMoon.ts'
import { at, pack, rules, sample, story } from './Package.fixture.ts'
import { dialogueNow, fill, Story } from './Package.ts'
import { nextLesserFull, nextNoMoon } from './Rules.ts'

test('a later step done counts the earlier ones, and the next is the first left', () => {
  const ids = story.steps.map((s) => s.id)
  assert.equal(story.next({}), ids[0])
  // whichever step was reached last, the next is the one after it
  ids.forEach((id, i) => assert.equal(story.next({ [id]: true }), ids[i + 1] ?? null, id))
  assert.ok(
    story
      .progress({ fight: true })
      .slice(0, 5)
      .every((s) => s.done),
  )
})

// step, the steps done, what is held, whether it is ready
const READY: [string, string, Record<string, number>, boolean][] = [
  ['arrive', '', {}, true], // the first of its line waits for nothing
  ['miller', '', {}, false],
  ['miller', 'arrive', {}, true], // no condition: the one before it
  ['miller', 'arrive miller', {}, false], // once only
  ['wheel', 'cook dream', { pin: 1 }, false],
  ['wheel', 'fortune', {}, false],
  ['wheel', 'fortune', { pin: 1 }, true],
  ['sill', 'brew', { salt: 1 }, false],
  ['sill', 'brew', { salt: 1, twine: 1 }, true],
  ['sill', 'brew sill', { salt: 1, twine: 1 }, false],
  ['wheelhouse', 'brew', { salt: 1 }, false],
  ['wheelhouse', 'sill', { salt: 1 }, true],
  ['ford', 'wheelhouse', {}, false],
  ['ford', 'print', {}, true], // in a side line too
  ['foreseen', 'meeting', {}, false],
  ['foreseen', 'wheel', {}, true],
]

test('each step waits for what its file says', () => {
  for (const [step, done, items, ready] of READY) assert.equal(story.ready(step, at(done, { items })), ready, `${step} after ${done} with ${JSON.stringify(items)}`)
})

test('a step may wait for a moon, what is held and what is known', () => {
  const lit = (night: number) => ({ night, lesser: moons(night, rules.moons).lesser.lit, greater: moons(night, rules.moons).greater.lit })
  const full = nextLesserFull(3, rules)
  assert.ok(lit(full + 6).lesser < 0.5)
  const items = { recipe: 1, mint: 1, sorrel: 1 }
  assert.equal(story.ready('brew', at('', { items, ...lit(full) })), true)
  assert.equal(story.ready('brew', at('', { items, ...lit(full + 6) })), false)
  assert.equal(story.ready('brew', at('', { items: { ...items, sorrel: 0 }, ...lit(full) })), false)
  assert.equal(story.ready('brew', at('', { items: { mint: 1, sorrel: 1 }, ...lit(full) })), false)
  assert.equal(story.ready('brew', at('brew', { items, ...lit(full) })), false)
})

test('a step may wait for the dark the player waited out', () => {
  const on = (clock: { day: number; hour: number }) => {
    const night = nightOf(clock, rules)
    return { ...clock, night, dark: !isDay(clock, rules), greater: moons(night, rules.moons).greater.lit }
  }
  const night = on(waitForNewMoon({ day: 5, hour: 12 }, rules))
  assert.ok(story.ready('meeting', at('wait', night)))
  assert.ok(!story.ready('meeting', at('wait', on({ day: 5, hour: 12 }))))
  assert.ok(!story.ready('meeting', at('', night)))
  assert.ok(!story.ready('meeting', at('wait meeting', night)))
})

test('a step gives and spends what its file says', () => {
  for (const s of Object.values(pack.steps)) {
    const held = story.held(s.id, { ...s.spends, other: 1 })
    for (const id of Object.keys(s.spends ?? {})) assert.equal(held[id], s.gives?.[id] ?? 0, `${s.id} spends ${id}`)
    for (const [id, n] of Object.entries(s.gives ?? {})) assert.equal(held[id], n, `${s.id} gives ${id}`)
    assert.equal(held.other, 1)
  }
})

test('what a person says changes as the story goes', () => {
  const says = (done: string) => dialogueNow(pack.dialogues, 'miller', at(done))?.id
  assert.equal(says(''), 'miller')
  assert.equal(dialogueNow(pack.dialogues, 'miller', null)?.id, 'miller')
  assert.equal(dialogueNow(pack.dialogues, 'nobody', at('')), undefined)
  assert.equal(says('wheel'), 'miller-glad')
  assert.equal(says('wheel ford'), 'miller-ford')
  assert.equal(says('wheel ford told'), 'miller-glad')
})

test('the captions end in a step, after the time they say', () => {
  const c = story.captions('journey')
  assert.deepEqual([c.lines.length, story.step(c.step).id], [1, 'journey'])
  assert.deepEqual(after({ day: 23, hour: 8 }, c.passes!), { day: 27, hour: 12 })
})

test('a text is filled with what it is given', () => {
  assert.equal(fill('Day {day}: {card}, {card}. {other}', { day: 3, card: 'x' }), 'Day 3: x, x. {other}')
  assert.equal(story.words('light')('dawn'), 'Dawn.') // the engine's, where the game has none
  assert.throws(() => story.step('nothing'))
})

test('what is held changes the day beside its card', () => {
  const plain = story.effects(at(''), null)
  assert.deepEqual(plain, { speed: 1, chill: 1, cook: 1, hum: 0, reveal: false, ache: 0 })
  assert.equal(story.effects(at('', { items: { charm: 1 } }), pack.cards.draught).chill, 1.5 * 0.75)
  assert.equal(story.effects(at('', { items: { scratch: 1 } }), null).ache, 10)
  assert.equal(story.effects(at('', { items: { scratch: 0 } }), null).ache, 0)
  assert.equal(story.effects(at('', { items: { starlist: 1 }, lesser: 0.6 }), null).hum, 1)
  assert.equal(story.effects(at('', { items: { starlist: 1 }, lesser: 0.5 }), null).hum, 0)
})

test('a step may teach a skill, no further than 5', () => {
  const base = { blade: 2, polearm: 1, reading: 1 }
  assert.deepEqual(story.skills(base, {}), base)
  assert.deepEqual(story.skills(base, { dream: true }), { ...base, reading: 2 })
  assert.equal(story.skills({ ...base, reading: 5 }, { dream: true }).reading, 5)
})

test('a smell or sound is there while its step or its condition says', () => {
  const there = (id: string, done: string, more = {}) => !!story.sense(id, at(done, more))
  assert.ok(there('shed', 'noise') && !there('shed', 'noise shed'))
  assert.ok(there('straw', 'shed') && !there('straw', 'shed fight'))
  assert.ok(there('hush', 'shed', { dark: true }) && !there('hush', 'shed'))
  assert.equal(story.sense('nothing', at('')), null)
})

test('the notes tell the day of the next night with no moon', () => {
  assert.deepEqual(story.notes({ miller: true }).map((n) => n.id), ['tamsin'])
  assert.deepEqual(story.notes({ fortune: true, fight: true, road: true, miller: true }).map((n) => n.id), ['tamsin', 'room', 'straw', 'pin'])
  assert.equal(story.link('pin', 'straw', { day: 9 })?.step, 'foreseen')
  assert.match(story.link('straw', 'pin', { day: 9 })!.text, /on Day 9,/)
  assert.equal(story.link('room', 'tamsin', {})?.id, 'hers')
  assert.equal(story.link('tamsin', 'pin', {}), null)
  assert.equal(story.link('pin', 'pin', {}), null)
  const n = nextNoMoon(12, rules)
  const dark = (k: number) => moons(k, rules.moons).greater.lit < 0.04 && moons(k, rules.moons).lesser.lit < 0.25
  assert.ok(n > 12 && dark(n))
  for (let k = 13; k < n; k++) assert.ok(!dark(k))
})

test('a game may have a sky of its own', () => {
  const own = { ...rules, moons: { ...rules.moons, greater: { ...rules.moons.greater, period: 10 }, lesser: { ...rules.moons.lesser, period: 7, offset: 0 } } }
  assert.equal(nextLesserFull(0, own), 3)
  assert.equal(nightOf(waitForNewMoon({ day: 1, hour: 12 }, own), own), 10)
})

test('pages and a reading are what they are asked as', () => {
  assert.equal(story.pages('water').step, 'dream')
  assert.throws(() => story.pages('wheel'))
  assert.throws(() => story.reading('wheel'))
  assert.equal(story.companion?.dialogue, 'wright')
  assert.equal(new Story(sample).companion, null)
  assert.equal(story.readingWith('miller', at('dream')), 'fortune')
  assert.equal(story.readingWith('miller', at('dream fortune')), null)
})

test('wards are laid one after another, each once its time has come', () => {
  const next = (done: string) => story.nextWard(at(done))?.id ?? null
  assert.equal(next(''), null)
  assert.equal(next('brew'), 'sill')
  assert.equal(next('brew sill'), null)
  assert.equal(next('brew sill dream'), 'wheelhouse')
  assert.equal(next('brew sill dream wheelhouse'), null)
  assert.deepEqual(story.laid({ wheelhouse: true, sill: true }).map((w) => w.id), ['sill', 'wheelhouse'])
})
