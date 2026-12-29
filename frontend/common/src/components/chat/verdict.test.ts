import assert from 'node:assert/strict'
import { test } from 'node:test'
import { pressed, unmarked } from './verdict.ts'

const finished = { status: 200, reply: 'Yes.', feedback: 'up' as const }

test('a finished reply is 👍 while neither button is chosen', () => {
  assert.equal(unmarked(finished), 'up')
  assert.equal(pressed(finished, 'down'), 'down')
  assert.equal(pressed({ ...finished, feedback: 'down' }, 'down'), 'up')
  assert.equal(pressed({ ...finished, feedback: 'ignore' }, 'ignore'), 'up')
})

test('one button replaces the other', () => {
  assert.equal(pressed({ ...finished, feedback: 'down' }, 'ignore'), 'ignore')
  assert.equal(pressed({ ...finished, feedback: 'ignore' }, 'down'), 'down')
})

test('a stopped reply has no verdict of its own', () => {
  assert.equal(pressed({ status: 499, reply: 'Ye', feedback: 'down' }, 'down'), undefined)
})
