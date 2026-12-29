import assert from 'node:assert/strict'
import { test } from 'node:test'
import { goalsOf } from '../objectives/Goals.ts'
import type { StoryState } from './Condition.ts'
import { Lore, worldKnowledge } from './Lore.ts'
import { at, sample } from './Package.fixture.ts'
import type { LoreDef, StoryPackage } from './Package.ts'
import { making, world } from './World.fixture.ts'

const ids = (l: Lore) => l.known.map((x) => x.id).sort().join(' ')
const by = (...all: Partial<LoreDef>[]) => ({ lore: Object.fromEntries(all.map((l) => [l.id, { kind: 'person', text: 'x', title: l.id, ...l } as LoreDef])) })

// What is known after each step of a way through the sample
function played(steps: [step: string, more?: Partial<StoryState>][], pack: Partial<StoryPackage> = sample): string[] {
  const lore = new Lore(pack)
  let done = ''
  return steps.map(([step, more]) => {
    done += ` ${step}`
    lore.learn(at(done, more))
    return ids(lore)
  })
}

test('each way through a story tells what it told by then, and no more', () => {
  const full = { dark: true, greater: 0.95 }
  assert.deepEqual(played([['arrive', full], ['miller'], ['fight', full], ['road'], ['fortune', { items: { pin: 1 } }], ['wheel']]), [
    '',
    'tamsin',
    'full-moon tamsin',
    'full-moon spare-room tamsin',
    'full-moon pin spare-room tamsin',
    'full-moon pin spare-room tamsin', // the pin is spent and the moon has waned
  ])
  // the room first, and never a full moon
  assert.deepEqual(played([['road'], ['fortune', { items: { pin: 1 } }], ['wheel'], ['miller', { dark: true }]]), ['spare-room', 'pin spare-room', 'pin spare-room', 'pin spare-room tamsin'])
})

test('what was learned is saved once, and stays after a pause', () => {
  const lore = new Lore(sample)
  lore.be('mill')
  lore.be('mill')
  lore.be(undefined)
  assert.ok(lore.learn(at('miller', { dark: true, greater: 1 })))
  assert.ok(!lore.learn(at('miller')))
  assert.ok(lore.waiting)
  assert.deepEqual(lore.toSave(), { lore: ['full-moon', 'tamsin'], areas: ['mill'], way: ['mill'] })
  assert.equal(lore.toSave(), undefined)
  assert.ok(!lore.waiting)
  const later = new Lore(sample, { lore: { 'full-moon': true, tamsin: true, gone: true }, areas: { mill: true } })
  assert.ok(!later.learn(at('miller')))
  assert.equal(ids(later), 'full-moon tamsin') // what the game no longer has is not shown
})

test('what is new is marked until the page is opened', () => {
  const lore = new Lore(sample)
  lore.learn(at('miller'))
  assert.deepEqual(lore.fresh, ['tamsin'])
  lore.look()
  assert.deepEqual(lore.fresh, [])
  assert.deepEqual(lore.toSave(), { lore: ['tamsin'], read: ['tamsin'] })
  lore.learn(at('miller road'))
  assert.deepEqual(lore.fresh, ['spare-room'])
  assert.deepEqual(new Lore(sample, { lore: { tamsin: true }, read: { tamsin: true } }).fresh, [])
})

test('a name is pressed once it is known, and is only words before', () => {
  const lore = new Lore(sample)
  const text = 'Tamsin Reed says the spare room is dry.'
  lore.learn(at(''))
  assert.deepEqual(lore.pieces(text), [{ text }])
  lore.learn(at('miller'))
  assert.deepEqual(lore.pieces(text), [{ text: 'Tamsin Reed', lore: 'tamsin' }, { text: ' says the spare room is dry.' }])
  lore.learn(at('miller road'))
  assert.deepEqual(lore.pieces(text, 'tamsin'), [{ text: 'Tamsin Reed says the ' }, { text: 'spare room', lore: 'spare-room' }, { text: ' is dry.' }])
  assert.deepEqual(lore.search('scraping sleep').flatMap((k) => k.lore.map((l) => l.id)), [])
  assert.deepEqual(lore.search('scraping slept').flatMap((k) => k.lore.map((l) => l.id)), ['tamsin'])
  assert.deepEqual(lore.search('wooden pin'), []) // not even that it is not known
  assert.equal(lore.get('pin'), null)
})

test('names are whole words, the longer first, and a single one keeps its capital', () => {
  const lore = new Lore(by({ id: 'will', title: 'Will' }, { id: 'ferry', title: 'The Old Ferry' }, { id: 'old', title: 'Old' }, { id: 'odd', title: 'A.B. (the elder)' }, { id: 'silent', title: 'Silent', text: '' }))
  lore.learn(at(''))
  const named = (t: string) => lore.pieces(t).flatMap((p) => (p.lore ? [`${p.lore}:${p.text}`] : []))
  assert.deepEqual(named('Will will not sail the old ferry. Willow, Will.'), ['will:Will', 'ferry:old ferry', 'will:Will'])
  assert.deepEqual(named('Old Will and A.B. (the elder), Silent'), ['old:Old', 'will:Will', 'odd:A.B. (the elder)'])
  assert.equal(lore.pieces('Will will.').map((p) => p.text).join(''), 'Will will.')
})

test('where something is waits until the player has been there', () => {
  const lore = new Lore(sample)
  lore.learn(at('miller road fortune', { items: { pin: 1 } }))
  const where = (id: string) => lore.where(lore.get(id)!)
  assert.deepEqual([where('tamsin'), where('pin'), where('spare-room')], [[], [], []])
  lore.be('mill')
  lore.be('spare')
  assert.deepEqual([where('tamsin'), where('pin'), where('spare-room')], [['The mill'], ['The mill'], []]) // the room is where it says it is
})

test("a world's lore waits for its goals", () => {
  const lore = new Lore(world)
  const gnat = world.designs!.gnat
  const goals = (placed: number) =>
    goalsOf(world, making, { walked: true, flown: false, pack: null, progress: null, ships: [{ design: 'gnat', placed: gnat.blocks.slice(0, placed).map((_, i) => i) }] as never }).steps
  lore.learn(worldKnowledge(goals(1)))
  assert.equal(ids(lore), 'salt-moon')
  lore.learn(worldKnowledge(goals(gnat.blocks.length)))
  assert.equal(ids(lore), 'gnat salt-moon')
})
