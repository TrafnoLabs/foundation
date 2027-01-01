import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { WORDS } from '../story/Words.ts'
import { ACTIONS, actionIds, codeOf, keyName, Keys, MOST_KEYS, takes, type KeyAction } from './Keys.ts'

const down = (...codes: string[]) => ({ isDown: (c: string) => codes.includes(c), isButtonDown: (n: number) => codes.includes(`Mouse${n}`) })

test('the server knows the same actions', () => {
  const file = new URL('../../../../backend/features/game/story/keys.json', import.meta.url)
  assert.deepEqual(JSON.parse(readFileSync(file, 'utf8')), actionIds)
})

test('every action comes with keys it may have, and none shares one within its context', () => {
  const had = new Map<string, string>()
  for (const id of actionIds) {
    const a: KeyAction = ACTIONS[id]
    assert.ok(a.keys.length >= 1 && a.keys.length <= MOST_KEYS, id)
    for (const k of a.keys) {
      assert.ok(takes(k), `${id}: ${k}`)
      assert.equal(had.get(a.in + k), undefined, `${id} and ${had.get(a.in + k)} are both ${k}`)
      had.set(a.in + k, id)
    }
  }
})

test('every key the words name is one', () => {
  const keys = new Keys()
  assert.doesNotMatch(keys.say(JSON.stringify(WORDS)), /\{key\./)
})

test('a key goes to the highest context that holds', () => {
  const keys = new Keys()
  assert.equal(keys.action('KeyW'), 'panForward')
  assert.equal(keys.action('KeyV'), null)
  keys.use('camera', 'play')
  assert.equal(keys.action('KeyW'), 'forward')
  assert.equal(keys.action('ArrowLeft'), 'left')
  assert.equal(keys.action('KeyQ'), 'turnLeft')
  keys.use('play', 'eyes', 'fight')
  assert.equal(keys.action('ArrowLeft'), 'lookLeft')
  assert.equal(keys.action('Digit1'), 'strike')
})

test('what is held reads as one way or the other', () => {
  const keys = new Keys({}, ['play'])
  assert.equal(keys.axis(down('KeyD'), 'left', 'right'), 1)
  assert.equal(keys.axis(down('KeyD', 'KeyA'), 'left', 'right'), 0)
  assert.equal(keys.axis(down('ArrowLeft'), 'left', 'right'), -1)
  keys.use('play', 'eyes')
  assert.equal(keys.axis(down('ArrowLeft'), 'left', 'right'), 0) // it looks left now
})

test('a key that is given is taken from whoever had it in the same context', () => {
  const keys = new Keys({}, ['play'])
  let kept: unknown
  keys.onChange = (own) => (kept = structuredClone(own))
  assert.equal(keys.give('herbal', 0, 'KeyM'), 'almanac')
  assert.equal(keys.action('KeyM'), 'herbal')
  assert.equal(keys.action('KeyK'), null)
  assert.deepEqual(kept, { herbal: ['KeyM'], almanac: [] })
  // another context may have it too
  assert.equal(keys.give('strike', 1, 'KeyM'), null)
  assert.deepEqual(keys.of('strike'), ['Digit1', 'KeyM'])
  // a side button of the mouse is a key
  keys.give('view', 1, 'Mouse3')
  assert.ok(keys.isDown(down('Mouse3'), 'view'))
  // back as they came, the one it took from too
  keys.reset('almanac')
  assert.equal(keys.action('KeyM'), 'almanac')
  assert.deepEqual(keys.of('herbal'), [])
  keys.reset()
  assert.deepEqual(kept, {})
  assert.equal(keys.action('KeyK'), 'herbal')
})

test('the same key in both places is had once, and a place can be emptied', () => {
  const keys = new Keys()
  keys.give('view', 1, 'KeyV')
  assert.deepEqual(keys.of('view'), ['KeyV'])
  keys.give('forward', 0, null)
  assert.deepEqual(keys.of('forward'), ['ArrowUp'])
})

test('what was kept and is no key or no action any more is passed over', () => {
  const keys = new Keys({ view: ['Escape', 'KeyX', 'Mouse0', 'KeyY', 'KeyZ'], gone: ['KeyA'], map: 'KeyL' } as never)
  assert.deepEqual(keys.mine, { view: ['KeyX', 'KeyY'] })
})

test('a text names the keys as the player has them', () => {
  const keys = new Keys({ herbal: ['F2'], cook: [] })
  assert.equal(keys.say('{key.herbal}, {key.map} or {key.cook}; {key.nothing} {day}'), 'F2, L or (no key); {key.nothing} {day}')
  assert.deepEqual(keys.sayAll({ a: ['Press {key.herbal}', 2, null], b: { c: true } }), { a: ['Press F2', 2, null], b: { c: true } })
  const same = { a: 'no key here' }
  assert.equal(keys.sayAll(same), same)
})

test('keys have names, and a press says its key', () => {
  assert.deepEqual(['KeyW', 'Digit3', 'Space', 'ArrowUp', 'Numpad5', 'Mouse3', 'F4'].map(keyName), ['W', '3', 'Space', '↑', 'Num 5', 'Mouse 4', 'F4'])
  assert.deepEqual([{ code: 'KeyQ', key: 'a' }, { code: '', key: 'k' }, { code: '', key: '2' }, { code: '', key: ' ' }].map(codeOf), ['KeyQ', 'KeyK', 'Digit2', 'Space'])
})
