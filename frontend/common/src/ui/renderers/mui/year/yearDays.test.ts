// node --test src/**/*.test.ts (yarn test in frontend/common)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { addMonths, dayName, daysFrom, monthsOf, runOf, step, weekdayNames } from './yearDays.ts'

test('a year is twelve months of whole weeks', () => {
  const months = monthsOf(2028, 0, 'en-US')
  assert.equal(months.length, 12)
  assert.equal(months[1].name, 'February')
  assert.equal(months.flatMap((m) => m.weeks.flat()).filter(Boolean).length, 366)
  assert.ok(months.every((m) => m.weeks.every((w) => w.length === 7)))
  // 1 January 2028 is a Saturday
  assert.deepEqual(months[0].weeks[0], [null, null, null, null, null, null, '2028-01-01'])
  assert.equal(monthsOf(2028, 1, 'en-GB')[0].weeks[0].indexOf('2028-01-01'), 5)
  assert.equal(weekdayNames(1, 'en-GB')[0].long, 'Monday')
})

test('days are read by date, and what is none is left out', () => {
  const days = daysFrom([{ date: '2027-07-05', kind: 'paid', title: 'Independence Day' }, { date: '2027-02-30' }, { date: '2027-07-06', kind: 'odd' }, null])
  assert.deepEqual([...days.keys()], ['2027-07-05', '2027-07-06'])
  assert.equal(days.get('2027-07-06')?.kind, 'taken')
  const words = { taken: 'not paid', paid: 'paid', offered: 'a holiday' }
  assert.equal(dayName('2027-07-05', days.get('2027-07-05'), words, 'en-US'), 'Monday, July 5, Independence Day, paid')
})

test('a drag covers a run either way, and keys stay in the year', () => {
  assert.deepEqual(runOf('2027-07-09', '2027-07-05'), { from: '2027-07-05', to: '2027-07-09' })
  assert.equal(step('2027-01-31', 'ArrowRight', 2027), '2027-02-01')
  assert.equal(step('2027-01-01', 'ArrowUp', 2027), '2027-01-01')
  assert.equal(step('2027-01-01', 'a', 2027), undefined)
  assert.equal(addMonths('2027-01-31', 1), '2027-02-28')
  assert.equal(addMonths('2027-01-31', -1), '2026-12-31')
})
