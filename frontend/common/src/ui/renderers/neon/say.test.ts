import assert from 'node:assert/strict'
import { test } from 'node:test'
import { axis, say, sayTick, ticksOf, type Unit } from './say.ts'

test('figures are said as the server says them', () => {
  const said: [number, Unit, string][] = [
    [1234, 'count', '1,234'], [12345, 'count', '12.3K'], [2.5e6, 'count', '2.5M'], [0.04, 'rate', '<0.1/s'], [14.25, 'rate', '14.3/s'],
    [0.00004, 'seconds', '<0.1 ms'], [0.0004, 'seconds', '0.4 ms'], [0.0023, 'seconds', '2.3 ms'], [0.0421, 'seconds', '42 ms'], [1.5, 'seconds', '1.5 s'], [3600 * 5.4, 'seconds', '5 hours'],
    [3 * 1024 ** 3, 'bytes', '3 GB'], [1536, 'bytesRate', '1.5 KB/s'], [0.034, 'share', '3.4%'], [0.62, 'share', '62%'], [0.004, 'usd', '<$0.01'], [1234.5, 'usd', '$1,234.50'], [-3, 'seconds', '-3 s'],
  ]
  for (const [v, unit, want] of said) assert.equal(say(v, unit), want)
})

test('an axis has a few round values that hold the highest, each said differently', () => {
  for (const unit of ['count', 'rate', 'seconds', 'bytes', 'bytesRate', 'share', 'usd'] as Unit[]) {
    for (const max of [0.0007, 0.013, 0.4, 1, 3.3, 47, 980, 5400, 86400, 7.7e6, 9e9]) {
      const t = ticksOf(max, unit)
      assert.equal(t[0], 0)
      assert.ok(t[t.length - 1] >= max * 0.9999, `${unit} ${max}: ${t}`)
      assert.ok(t.length >= 3 && t.length <= 7, `${unit} ${max}: ${t}`)
    }
  }
  const words = (max: number, unit: Unit) => ticksOf(max, unit).map((v, _, all) => sayTick(v, unit, all[1]))
  assert.deepEqual(words(3 * 1024 ** 3, 'bytes'), ['0', '1 GB', '2 GB', '3 GB'])
  assert.deepEqual(words(1, 'share'), ['0%', '25%', '50%', '75%', '100%'])
  for (const [max, unit] of [[0.013, 'rate'], [0.3, 'count'], [0.0021, 'seconds'], [0.02, 'usd'], [5400, 'seconds']] as [number, Unit][]) {
    const all = words(max, unit)
    assert.equal(new Set(all).size, all.length, all.join(' '))
  }
  assert.deepEqual(ticksOf(0, 'count'), [0, 1])
})

test('figures below nothing have an axis with nothing on it', () => {
  assert.deepEqual(axis(0, 4, 'count'), ticksOf(4, 'count'))
  assert.deepEqual(axis(-3, 0, 'seconds'), [-3, -2, -1, 0])
  const t = axis(-12, 40, 'count')
  assert.ok(t[0] <= -12 && t[t.length - 1] >= 40 && t.includes(0) && t.length <= 9, String(t))
})
