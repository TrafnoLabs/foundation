import assert from 'node:assert/strict'
import { test } from 'node:test'
import { wordsOf } from './fieldWords.ts'

test('what a field button acts on', () => {
  const saved = 'Met at the fair.\n\nLikes blue.'
  assert.equal(wordsOf(saved, saved, ''), 'Likes blue.')
  assert.equal(wordsOf(saved, saved, ' the fair '), 'the fair')
  assert.equal(wordsOf(saved, `${saved}\n\nWants a call.\n- Send prices`, ''), 'Wants a call.\n- Send prices')
  assert.equal(wordsOf(saved, `Wants a call.\n${saved}`, ''), 'Wants a call.')
  assert.equal(wordsOf(saved, `${saved}\nLikes blue.`, ''), 'Likes blue.')
  assert.equal(wordsOf('', 'First note', ''), 'First note')
  assert.equal(wordsOf('', '', ''), '')
})
