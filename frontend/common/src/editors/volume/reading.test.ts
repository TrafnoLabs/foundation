import assert from 'node:assert/strict'
import { test } from 'node:test'
import { readingSaid } from './reading.ts'

test('a row says how reading its file stands', () => {
  assert.equal(readingSaid({ state: 'ready', pages: 20 }).hint, 'Chat can find and quote it, all 20 pages.')
  assert.equal(readingSaid({ state: 'ready', pages: 1 }).hint, 'Chat can find and quote it, all of its one page.')
  assert.equal(readingSaid({ state: 'ready' }).hint, 'Chat can find and quote it.')
  assert.match(readingSaid({ state: 'partly', pages: 9, unread: '3, 7 to 9' }).hint, /on page 3, 7 to 9\.$/)
  const scan = { active: true, of: 40, done: 12 }
  assert.equal(readingSaid({ state: 'scan', scan }).label, 'Reading page 13 of 40')
  assert.equal(readingSaid({ state: 'partly', scan: { ...scan, done: 40 } }).label, 'Reading page 40 of 40')
  assert.match(readingSaid({ state: 'scan', scan: { ...scan, active: false, message: 'the model did not answer' } }).hint, /ended early: the model did not answer\.$/)
  assert.equal(readingSaid({ state: 'failed', message: 'it is damaged' }).hint, 'Chat cannot find it: it is damaged.')
  assert.deepEqual((['waiting', 'scan', 'locked', 'partly', 'failed'] as const).map((state) => !!readingSaid({ state }).again), [false, false, false, true, true])
})
