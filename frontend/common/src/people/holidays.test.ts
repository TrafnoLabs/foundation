import assert from 'node:assert/strict'
import { test } from 'node:test'
import { easter, isDate, lastDay, listed, repeatChoices, repeatText, usFederal, type Holiday } from './holidays.ts'

test('Easter agrees with the server', () => {
  for (const d of ['2000-04-23', '2008-03-23', '2024-03-31', '2025-04-20', '2026-04-05', '2027-03-28', '2038-04-25']) assert.equal(easter(Number(d.slice(0, 4))), d)
})

test('a holiday says how it comes back', () => {
  assert.equal(repeatText('once', '2026-11-26'), 'Once')
  assert.equal(repeatText('yearly', '2026-12-25'), 'Every December 25')
  assert.equal(repeatText('weekday', '2026-11-26'), 'Every fourth Thursday of November')
  assert.equal(repeatText('weekday', '2027-01-29'), 'Every last Friday of January')
  assert.equal(repeatText('lastWeekday', '2026-05-25'), 'Every last Monday of May')
  assert.equal(repeatText('easter', '2026-04-03'), 'Every year, 2 days before Easter')
  assert.equal(repeatText('easter', '2026-04-06'), 'Every year, 1 day after Easter')
  assert.equal(repeatText('easter', '2026-04-05'), 'Every Easter Sunday')
})

test('only the ways that fit the date are offered', () => {
  assert.deepEqual(repeatChoices('2026-11-26'), ['once', 'yearly', 'weekday', 'lastWeekday'])
  assert.deepEqual(repeatChoices('2026-11-19'), ['once', 'yearly', 'weekday'])
  assert.deepEqual(repeatChoices('2027-01-29'), ['once', 'yearly', 'lastWeekday'])
  assert.deepEqual(repeatChoices('2026-04-03'), ['once', 'yearly', 'weekday', 'easter'])
  assert.deepEqual(repeatChoices(''), ['once'])
  assert.equal(isDate('2026-02-29'), false)
  assert.equal(isDate('2028-02-29'), true)
})

test('the US federal holidays of 2026', () => {
  assert.deepEqual(
    usFederal(2026).map((h) => h.date),
    ['2026-01-01', '2026-01-19', '2026-02-16', '2026-05-25', '2026-06-19', '2026-07-04', '2026-09-07', '2026-10-12', '2026-11-11', '2026-11-26', '2026-12-25'],
  )
})

test('the list goes by the next day off, what is over last', () => {
  const h = (id: string, date: string, days = 1): Holiday => ({ id, name: id, date, days, repeats: 'once', observed: 'same' })
  const out = listed([h('old', '2025-01-02'), h('older', '2024-01-02'), h('b', '2026-12-24', 3), h('a', '2026-07-01')], [
    { date: '2026-12-25', name: 'b', holiday: 'b' },
    { date: '2026-12-26', name: 'b', holiday: 'b' },
    { date: '2027-07-01', name: 'a', holiday: 'a' },
  ])
  assert.deepEqual(out.map((x) => [x.id, x.next?.date]), [['b', '2026-12-25'], ['a', '2027-07-01'], ['old', undefined], ['older', undefined]])
  assert.equal(lastDay(h('b', '2026-12-24', 9)), '2027-01-01')
})
