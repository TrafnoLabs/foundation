import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { WORDS, wordsOf } from './Words.ts'

test("the server checks a game's words against the engine's own", () => {
  const file = new URL('../../../../backend/features/game/story/words.json', import.meta.url)
  assert.deepEqual(WORDS, JSON.parse(readFileSync(file, 'utf8')))
})

test("a game's words take the place of the engine's one by one", () => {
  const say = wordsOf('fight', () => ({ many: '{foes} wolves.' }))
  assert.equal(say('many', { foes: 3 }), '3 wolves.')
  assert.equal(say('wide'), WORDS.fight.wide)
  assert.equal(wordsOf('fight')('guarded', { damage: 4 }), 'Your guard takes most of it (-4).')
})
