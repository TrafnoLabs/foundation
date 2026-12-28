// node --test src/**/*.test.ts (yarn test in frontend/common)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { dateLabel, dayTicks, foldOther, formatValue, otherKey, placeMarks, seriesFrom, slicesOf, tableOf, xsOf, type Series } from './chartData.ts'

test('rows from records.aggregate become one series by dotted paths', () => {
  const groups = [
    { key: { stage: 'lead' }, values: { amount: '1200.50' } },
    { key: { stage: 'won' }, values: { amount: 300 } },
    { key: { stage: 'lead' }, values: { amount: 100 } },
  ]
  const s = seriesFrom({ rows: { groups }, xField: 'key.stage', yField: 'values.amount', labels: { lead: 'Lead' } })
  assert.equal(s.length, 1)
  assert.equal(s[0].label, 'amount')
  assert.deepEqual(s[0].points, [
    { x: 'lead', y: 1300.5 },
    { x: 'won', y: 300 },
  ])
})

test('a series field splits rows into labelled series; expanded records read by id', () => {
  const rows = [
    { key: { stage: { _id: 's1', _title: 'Lead' }, owner: '7' }, values: { n: 2 } },
    { key: { stage: { _id: 's2' }, owner: '8' }, values: { n: 1 } },
    { key: { stage: { _id: 's1' }, owner: '8' }, values: { n: 4 } },
  ]
  const s = seriesFrom({ rows, xField: 'key.stage', yField: 'values.n', seriesField: 'key.owner', labels: { '7': 'Ada' } })
  assert.deepEqual(s.map((x) => [x.key, x.label]), [['7', 'Ada'], ['8', '8']])
  assert.deepEqual(xsOf(s, ['s2', 'missing', 's1']), ['s2', 's1'])
  assert.deepEqual(xsOf(s, ['s2', 'missing', 's1'], true), ['s2', 'missing', 's1'])
  assert.deepEqual(tableOf(s, ['s1', 's2']), [
    { x: 's1', s0: 2, s1: 4 },
    { x: 's2', s0: 0, s1: 1 },
  ])
})

test('the series prop is taken as given', () => {
  const s = seriesFrom({ series: [{ key: 'a.b', label: 'A', points: [{ x: 1, y: 2 }] }] })
  assert.deepEqual(s, [{ key: 'a.b', label: 'A', points: [{ x: '1', y: 2 }] }])
})

test('more than seven series fold the smallest into Other', () => {
  const series: Series[] = Array.from({ length: 10 }, (_, i) => ({ key: `k${i}`, label: `K${i}`, points: [{ x: 'a', y: i + 1 }] }))
  const f = foldOther(series)
  assert.equal(f.length, 8)
  assert.deepEqual(f.slice(0, 7).map((s) => s.key), ['k3', 'k4', 'k5', 'k6', 'k7', 'k8', 'k9'])
  assert.equal(f[7].key, otherKey)
  assert.equal(f[7].other, true)
  assert.deepEqual(f[7].points, [{ x: 'a', y: 1 + 2 + 3 }])
  assert.equal(foldOther(series.slice(0, 7)).length, 7)
})

test('a pie folds small slices; a funnel keeps every stage in order', () => {
  const s: Series[] = [{ key: 'v', label: 'v', points: Array.from({ length: 9 }, (_, i) => ({ x: `x${i}`, y: 9 - i })) }]
  const xs = xsOf(s)
  const pie = slicesOf(s, xs, 'pie')
  assert.equal(pie.length, 8)
  assert.deepEqual(pie[7], { x: otherKey, y: 2 + 1, other: true })
  assert.equal(slicesOf(s, xs, 'funnel').length, 9)
})

test('formats', () => {
  assert.equal(formatValue(1234.5, 'number', 'USD', 'en-US'), '1,234.5')
  assert.equal(formatValue(1234.5, 'money', 'USD', 'en-US'), '$1,235')
  assert.equal(formatValue(5599.99, 'amount', 'USD', 'en-US'), '$5,599.99')
  assert.equal(formatValue(12.5, 'money', 'EUR', 'en-US'), '€12.50')
  assert.equal(formatValue(0.255, 'percent', 'USD', 'en-US'), '25.5%')
  assert.equal(formatValue(3725, 'duration'), '1h 2m')
  assert.equal(formatValue(90000, 'duration'), '1d 1h')
  assert.equal(formatValue(60, 'duration'), '1m')
})

test('the change from a compare value', async () => {
  const { deltaOf } = await import('./chartData.ts')
  assert.deepEqual(deltaOf('150.00', 100), { fraction: 0.5, direction: 'up' })
  assert.deepEqual(deltaOf(50, 100), { fraction: -0.5, direction: 'down' })
  assert.deepEqual(deltaOf(5, 0), { fraction: null, direction: 'up' })
  assert.equal(deltaOf(5, undefined), null)
})

test('days and months are written as the reader writes them', () => {
  assert.equal(dateLabel('2027-07-05', 'day', false, 'en-US'), 'Jul 5')
  assert.equal(dateLabel('2027-07-05', 'day', true, 'en-US'), 'Mon, Jul 5, 2027')
  assert.equal(dateLabel('2027-07', 'month', false, 'en-US'), 'Jul')
  assert.equal(dateLabel('2028-01', 'month', false, 'en-US'), '2028') // its year, no wider than the others
  assert.equal(dateLabel('2028-01', 'month', true, 'en-US'), 'January 2028')
  assert.equal(dateLabel('soon', 'day'), 'soon')
  const days = Array.from({ length: 90 }, (_, i) => new Date(Date.UTC(2027, 0, 5 + i)).toISOString().slice(0, 10))
  assert.deepEqual(dayTicks(days), ['2027-02-01', '2027-03-01', '2027-04-01'])
  assert.equal(dayTicks(days.slice(0, 7)), undefined)
})

test('marks say their words one above the other when close, and inwards at the ends', () => {
  const xs = Array.from({ length: 101 }, (_, i) => String(i))
  const at = (...marks: [string, string][]) => placeMarks(marks.map(([x, label]) => ({ x, label })), xs, Number).map((m) => [m.label, m.lift, m.anchor])
  assert.deepEqual(at(['12', 'Lowest'], ['8', 'Today']), [['Lowest', 1, 'start'], ['Today', 0, 'start']])
  assert.deepEqual(at(['50', 'a'], ['99', 'b'], ['none', 'c']), [['a', 0, 'middle'], ['b', 0, 'end']])
})
