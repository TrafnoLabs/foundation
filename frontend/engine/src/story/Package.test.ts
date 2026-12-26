import assert from 'node:assert/strict'
import { test } from 'node:test'
import { moons } from '../sky/Moons.ts'
import { condition } from './Condition.ts'
import { after, nightOf } from './Clock.ts'
import { waitForNewMoon } from './NewMoon.ts'
import { at, pack, rules, story } from './Package.fixture.ts'
import { dialogueNow, fill } from './Package.ts'
import { nextLesserFull, nextNoMoon } from './Rules.ts'

test('a later step done counts the earlier ones, and the next is the first left', () => {
  const ids = story.steps.map((s) => s.id)
  assert.equal(story.next({}), ids[0])
  // whichever step was reached last, the next is the one after it
  ids.forEach((id, i) => assert.equal(story.next({ [id]: true }), ids[i + 1] ?? null, id))
  assert.ok(
    story
      .progress({ fight: true })
      .slice(0, 6)
      .every((s) => s.done),
  )
})

// step, the steps done, what is held, whether it is ready
const READY: [string, string, Record<string, number>, boolean][] = [
  ['cache', 'companion', {}, false],
  ['cache', 'stones', {}, true],
  ['cache', 'stones cache', {}, false],
  ['bundles', 'stones', {}, false],
  ['bundles', 'cache', {}, true],
  ['bundles', 'cache bundles', {}, false],
  ['dream', 'defended', {}, false],
  ['dream', 'thanked', {}, true],
  ['dream', 'thanked dream', {}, false],
  ['ward', 'truedream', { riverstones: 1 }, false],
  ['ward', 'truedream', { riverstones: 1, sage: 1 }, true],
  ['ward', 'truedream ward', { riverstones: 1, sage: 1 }, false],
  ['tried', 'truedream', {}, false],
  ['tried', 'ward', {}, true],
  ['tried', 'ward tried', {}, false],
  ['hearthward', 'tried', { riverstones: 1 }, false],
  ['hearthward', 'tried', { riverstones: 1, sage: 1 }, true],
  ['farmward', 'tried', { riverstones: 1, sage: 1 }, false],
  ['farmward', 'tried hearthward', { riverstones: 1, sage: 1 }, true],
  ['hearthward', 'tried hearthward', { riverstones: 1, sage: 1 }, false],
  ['well', 'hearthward', {}, false],
  ['well', 'hearthward farmward', {}, true],
  ['well', 'hearthward farmward well', {}, false],
  ['wellward', 'tried hearthward farmward well', {}, false],
  ['wellward', 'tried hearthward farmward well', { riverstones: 1, sage: 1 }, true],
  ['track', 'well', {}, false],
  ['track', 'wellward', {}, true],
  ['ashby', 'wellward', {}, false],
  ['ashby', 'track', {}, true],
  ['council', 'ashby', {}, false],
  ['council', 'told', {}, true],
  ['council', 'told council', {}, false],
  ['northroad', 'told', {}, false],
  ['northroad', 'council', {}, true],
  ['reeve', 'council', {}, false],
  ['reeve', 'northroad', {}, true],
  ['aldermere', 'northroad', {}, false],
  ['aldermere', 'reeve', {}, true],
  ['steward', 'reeve', {}, false],
  ['steward', 'aldermere', {}, true],
]

test('each step waits for what its file says', () => {
  for (const [step, done, items, ready] of READY) assert.equal(story.ready(step, at(done, { items })), ready, `${step} after ${done} with ${JSON.stringify(items)}`)
})

test('the tincture is made only at the lesser full moon, with both herbs and the notes', () => {
  const lit = (night: number) => ({ night, lesser: moons(night).lesser.lit, greater: moons(night).greater.lit })
  const full = nextLesserFull(3, rules)
  assert.ok(moons(full + 6).lesser.lit < 0.5)
  const items = { hedgecraft: 1, mugwort: 1, lavender: 1 }
  assert.equal(story.ready('truedream', at('', { items, ...lit(full) })), true)
  assert.equal(story.ready('truedream', at('', { items, ...lit(full + 6) })), false)
  assert.equal(story.ready('truedream', at('', { items: { ...items, lavender: 0 }, ...lit(full) })), false)
  assert.equal(story.ready('truedream', at('', { items: { mugwort: 1, lavender: 1 }, ...lit(full) })), false)
  assert.equal(story.ready('truedream', at('truedream', { items, ...lit(full) })), false)
})

test('the council sits on the new-moon night once the player waited (S36)', () => {
  const on = (clock: { day: number; hour: number }) => ({ ...clock, night: nightOf(clock, rules), dark: clock.hour >= 18 })
  const night = on(waitForNewMoon({ day: 5, hour: 12 }, rules))
  assert.ok(story.ready('kingscouncil', at('waited', night)))
  assert.ok(!story.ready('kingscouncil', at('waited', on({ day: 5, hour: 12 }))))
  assert.ok(!story.ready('kingscouncil', at('', night)))
  assert.ok(!story.ready('kingscouncil', at('waited kingscouncil', night)))
})

test('a step gives and spends what its file says', () => {
  for (const s of story.steps) {
    const held = story.held(s.id, { ...s.spends, other: 1 })
    for (const id of Object.keys(s.spends ?? {})) assert.equal(held[id], s.gives?.[id] ?? 0, `${s.id} spends ${id}`)
    for (const [id, n] of Object.entries(s.gives ?? {})) assert.equal(held[id], n, `${s.id} gives ${id}`)
    assert.equal(held.other, 1)
  }
})

test('what a person says changes as the story goes', () => {
  const says = (done: string) => dialogueNow(pack.dialogues, 'farmer', at(done))?.id
  assert.equal(says(''), 'farmer')
  assert.equal(dialogueNow(pack.dialogues, 'farmer', null)?.id, 'farmer')
  assert.equal(dialogueNow(pack.dialogues, 'nobody', at('')), undefined)
  // each that takes the place of another has a time it is said
  for (const d of Object.values(pack.dialogues)) if (d.for) assert.ok(pack.dialogues[d.for] && condition(d.when!), d.id)
  assert.equal(says('defended'), 'farmer-thanks')
  assert.equal(says('defended thanked ashby'), 'farmer-ashby')
  assert.equal(says('defended thanked ashby told'), 'farmer-thanks')
})

test('the captions end in a step, and nothing told on the road is under the ground', () => {
  for (const id of ['council', 'reeve', 'journey', 'palace', 'kingscouncil']) {
    const c = story.captions(id)
    assert.ok(c.lines.length && story.step(c.step))
    assert.ok(c.lines.every((l) => !/under the ground|cave|tunnel|dungeon/i.test(l)), id)
  }
})

test('a text is filled with what it is given', () => {
  assert.equal(fill('Day {day}: {card}, {card}. {other}', { day: 3, card: 'x' }), 'Day 3: x, x. {other}')
  assert.throws(() => story.text('light', 'noon'))
  assert.throws(() => story.step('nothing'))
})

test('what is held changes the day beside its card (S15, S16, S18)', () => {
  const plain = story.effects(at(''), null)
  assert.deepEqual(plain, { speed: 1, chill: 1, cook: 1, hum: 0, reveal: false, ache: 0 })
  assert.equal(story.effects(at('', { items: { knot: 1 } }), pack.cards.frost).chill, 1.5 * 0.75)
  assert.equal(story.effects(at('', { items: { wound: 1 } }), null).ache, 30)
  assert.equal(story.effects(at('', { items: { wound: 0 } }), null).ache, 0)
  assert.equal(story.effects(at('', { items: { starlore: 1 }, lesser: 0.6 }), null).hum, 1)
  assert.equal(story.effects(at('', { items: { starlore: 1 }, lesser: 0.5 }), null).hum, 0)
})

test('a step may teach a skill, no further than 5 (S16)', () => {
  const base = { blade: 2, polearm: 1, reading: 1 }
  assert.deepEqual(story.skills(base, {}), base)
  assert.deepEqual(story.skills(base, { dream: true }), { ...base, polearm: 2 })
  assert.equal(story.skills({ ...base, polearm: 5 }, { dream: true }).polearm, 5)
})

test('a smell or sound is there while its step or its condition says', () => {
  const there = (id: string, done: string, more = {}) => !!story.sense(id, at(done, more))
  assert.ok(there('ditch', 'reading') && !there('ditch', 'reading ditch'))
  assert.ok(there('hollowed', 'signature') && !there('hollowed', 'signature fight'))
  assert.ok(there('owls', 'signature', { dark: true }) && !there('owls', 'signature'))
  assert.equal(story.sense('nothing', at('')), null)
})

test('the notes tell the day of the next night with no moon (S13)', () => {
  assert.deepEqual(story.notes({ farmer: true }).map((n) => n.id), ['wenlan'])
  assert.deepEqual(story.notes({ farmer: true, road: true, signature: true, fight: true, almanac: true, reading: true }).map((n) => n.id), ['wenlan', 'hawks-rest', 'signature', 'eyes', 'almanac', 'ash'])
  assert.equal(story.link('almanac', 'ash', { day: 9 })?.step, 'foretold')
  assert.match(story.link('ash', 'almanac', { day: 9 })!.text, /on Day 9,/)
  assert.equal(story.link('signature', 'eyes', {})?.id, 'raiders')
  assert.equal(story.link('wenlan', 'ash', {}), null)
  assert.equal(story.link('ash', 'ash', {}), null)
  const n = nextNoMoon(12, rules)
  const dark = (k: number) => moons(k).greater.lit < 0.04 && moons(k).lesser.lit < 0.25
  assert.ok(n > 12 && dark(n))
  for (let k = 13; k < n; k++) assert.ok(!dark(k))
})

test('a game may have a sky of its own', () => {
  const own = { ...rules, moons: { ...rules.moons, greater: { ...rules.moons.greater, period: 10 }, lesser: { ...rules.moons.lesser, period: 7, offset: 0 } } }
  assert.equal(nextLesserFull(0, own), 3)
  assert.equal(nightOf(waitForNewMoon({ day: 1, hour: 12 }, own), own), 20)
})

test('pages, a reading and the nights are what they are asked as', () => {
  for (const id of ['ford', 'truedream', 'cache', 'stones']) assert.ok(story.pages(id).lines.length && story.step(story.pages(id).step))
  assert.throws(() => story.pages('council'))
  assert.throws(() => story.reading('council'))
  assert.throws(() => story.night('nothing'))
  assert.equal(story.companion?.dialogue, 'veteran')
  assert.equal(story.readingWith('farmer', at('sleep')), 'reading')
  assert.equal(story.readingWith('farmer', at('sleep reading')), null)
})

test('the wards are laid one after another: the door, the hearths, the well once looked into', () => {
  const next = (done: string) => story.nextWard(at(done))?.id ?? null
  assert.equal(next(''), null)
  assert.equal(next('truedream'), 'ward')
  assert.equal(next('truedream ward'), null)
  assert.equal(next('truedream ward tried'), 'hearthward')
  assert.equal(next('truedream ward tried hearthward'), 'farmward')
  assert.equal(next('truedream ward tried hearthward farmward'), null)
  assert.equal(next('truedream ward tried hearthward farmward well'), 'wellward')
  assert.equal(next('truedream ward tried hearthward farmward well wellward'), null)
  assert.deepEqual(story.laid({ hearthward: true, ward: true }).map((w) => w.id), ['ward', 'hearthward'])
})

test('the road to the capital takes four days (S34)', () => {
  assert.deepEqual(after({ day: 23, hour: 8 }, story.captions('journey').passes!), { day: 27, hour: 12 })
})
