import { mock, test } from 'node:test'
import assert from 'node:assert/strict'
import { stampText } from './format.ts'

test('a stamp first shown hours after the last one reads the clock again (forge 099-110)', async () => {
  mock.timers.enable({ apis: ['Date', 'setInterval'], now: new Date('2026-12-28T16:00:00Z') })
  const { minuteNow, subscribeMinute } = await import('./minute.ts')
  const start = minuteNow()
  assert.equal(start, Date.now())

  // while something shows a time it moves once a minute, and holds still between
  let told = 0
  const stop = subscribeMinute(() => told++)
  mock.timers.tick(59_000)
  assert.equal(minuteNow(), start)
  mock.timers.tick(1_000)
  assert.equal(told, 1)
  assert.equal(minuteNow(), start + 60_000)
  stop()

  // nothing shows a time for 13 hours; then an idea is caught and shown
  mock.timers.tick(13 * 3600_000)
  assert.equal(told, 1)
  const caught = new Date().toISOString()
  assert.equal(stampText(caught, 'relative', { now: new Date(minuteNow()), locale: 'en-US' }), 'Now')
  mock.timers.reset()
})
