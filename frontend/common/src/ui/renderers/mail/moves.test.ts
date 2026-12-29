import assert from 'node:assert/strict'
import { test } from 'node:test'
import { confirms, counted, inWords, isOver, type Move } from './moves.ts'

const move = (m: Partial<Move>): Move => ({ account: 'a', address: 'ana@example.com', from: '1', to: '2', toName: 'Home', state: 'moving', done: 0, total: 0, ...m })

test('the address typed confirms, whatever its case and the spaces around it', () => {
  assert.ok(confirms(' Ana@Example.com ', 'ana@example.com'))
  assert.ok(!confirms('ana@example.co', 'ana@example.com'))
  assert.ok(!confirms('', ''))
})

test('a move is said as the person in each tenant sees it', () => {
  assert.equal(inWords(move({ step: 'copy' })), 'Moving ana@example.com to Home: copying its mail.')
  assert.equal(inWords(move({ step: 'remove' })), 'ana@example.com is in Home now. Deleting it here.')
  assert.equal(inWords(move({ state: 'moved' })), 'ana@example.com was moved to Home.')
  assert.equal(inWords(move({ state: 'moved' }), true), 'ana@example.com was moved here.')
  assert.equal(inWords(move({ state: 'stopped', to: undefined, toName: '' })), 'ana@example.com was not removed: you stopped it.')
})

test('what is over, and counts', () => {
  assert.ok(isOver(move({ state: 'removed' })))
  assert.ok(!isOver(move({ state: 'back' })))
  assert.equal(counted(1, 'message'), '1 message')
  assert.equal(counted(12000, 'message'), '12,000 messages')
})
