import assert from 'node:assert/strict'
import { test } from 'node:test'
import { carriedLabel, pickUp, putDown, takes, wordOf } from './carry.ts'

test('an item takes only what it accepts, until it is put down', () => {
  assert.equal(takes('mail:1'), undefined)
  pickUp({ as: 'mail:1', ids: ['a', 'b'], next: 'c' })
  assert.deepEqual(takes('mail:1')?.ids, ['a', 'b'])
  assert.equal(takes('mail:2'), undefined)
  assert.equal(takes(undefined), undefined)
  putDown()
  assert.equal(takes('mail:1'), undefined)
})

test('rows of several kinds are taken by nothing', () => {
  const words = new Map([['a', 'mail:1'], ['b', 'mail:1'], ['c', 'mail:2']])
  assert.equal(wordOf(['a', 'b'], words), 'mail:1')
  assert.equal(wordOf(['a', 'c'], words), '')
  assert.equal(wordOf(['a', 'far'], words), 'mail:1')
  assert.equal(wordOf(['far'], words), '')
  pickUp({ as: '', ids: ['a', 'c'], next: '' })
  assert.equal(takes(''), undefined)
  putDown()
})

test('the pointer says how many', () => {
  const noun = { one: 'conversation', many: 'conversations' }
  assert.equal(carriedLabel(1, noun), '1 conversation')
  assert.equal(carriedLabel(3, noun), '3 conversations')
  assert.equal(carriedLabel(2), '2 items')
})
