import { test } from 'node:test'
import assert from 'node:assert/strict'
import { clockOf, phaseOf, textOf, type Notice } from './notice.ts'

const notice: Notice = { id: 'a', reason: 'backup', startsAt: '2026-12-22T18:17:00Z', expectedSeconds: 10 }
const start = Date.parse(notice.startsAt)

test('a notice goes from soon to its last minute, its start and its end', () => {
  assert.equal(phaseOf(null, start, false), 'none')
  assert.equal(phaseOf(notice, start - 300_000, false), 'soon')
  assert.equal(phaseOf(notice, start - 60_000, false), 'final')
  assert.equal(phaseOf(notice, start, false), 'started')
  assert.equal(phaseOf(notice, start + 3000, true), 'away')
  // a machine that went away without clearing it
  assert.equal(phaseOf(notice, start + 10_000 + 300_001, true), 'none')
  assert.equal(phaseOf({ ...notice, startsAt: 'soon' }, start, true), 'none')
})

test('a server silent before the pause is not put down to it', () => {
  assert.equal(phaseOf(notice, start - 30_000, true), 'final')
})

test('the words name the time in the viewer zone, then count down', () => {
  const clock = clockOf(notice.startsAt, 'America/Chicago', 'en-US').replace(/\u202f/g, ' ')
  assert.equal(clock, '12:17 PM')
  assert.equal(textOf(notice, 'soon', start - 300_000, clock), 'Axiom goes down for maintenance at 12:17 PM, for a few seconds.')
  assert.equal(textOf({ ...notice, expectedSeconds: 120 }, 'final', start - 41_500, clock), 'Axiom goes down for maintenance in 42 seconds, for a few minutes.')
  assert.equal(textOf(notice, 'final', start - 200, clock), 'Axiom goes down for maintenance in 1 second, for a few seconds.')
  assert.equal(textOf({ ...notice, message: 'Thank you.' }, 'started', start, clock), 'Axiom is going down for maintenance for a few seconds. Thank you.')
})
