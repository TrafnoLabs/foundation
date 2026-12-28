// node --test src/**/*.test.ts (yarn test in frontend/common)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { arrive, cellsOf, clean, isBlock, keyOf, moved, paste, rowsFrom, setCell, typedOf, type GridColumn, type GridRow } from './gridRows.ts'

const cols: GridColumn[] = [
  { field: 'item', type: 'select', options: [{ value: 'i1', label: 'Consulting', fill: { description: 'An hour', rate: '150.00' } }] },
  { field: 'description' },
  { field: 'quantity', type: 'decimal' },
  { field: 'rate', type: 'decimal' },
  { field: 'amount', type: 'decimal', readOnly: true },
]
let n = 0
const fresh = (): GridRow => ({ id: `n${++n}`, quantity: '1' })

test('decimals keep the text typed, and take what spreadsheets write', () => {
  const d: GridColumn = { field: 'x', type: 'decimal' }
  for (const [raw, want] of [['0.333', '0.333'], ['$1,240.50', '1240.50'], ['1.240,50', '1240.50'], ['12,5', '12.5'], ['1,240', '1240'], ['(5.00)', '-5.00'], ['-3', '-3'], ['', ''], ['abc', ''], ['2.', '2'], ['.5', '0.5'], ['1.2.3', '1.23'], ['-', '']])
    assert.equal(clean(d, raw), want, raw)
})

test('dates and yes or no', () => {
  assert.equal(clean({ field: 'd', type: 'date' }, '3/7/2026'), '2026-03-07')
  assert.equal(clean({ field: 'd', type: 'date' }, '2026-03-07'), '2026-03-07')
  assert.equal(clean({ field: 'b', type: 'bool' }, 'Yes'), true)
})

test('copied cells, quoted ones with tabs and new lines in them', () => {
  assert.deepEqual(cellsOf('a\tb\r\nc\td\r\n'), [['a', 'b'], ['c', 'd']])
  assert.deepEqual(cellsOf('"two\nlines"\t"say ""hi"""\nx\t'), [['two\nlines', 'say "hi"'], ['x', '']])
  assert.deepEqual(cellsOf('5" pipe\t2'), [['5" pipe', '2']])
  assert.equal(isBlock(cellsOf('one')), false)
  assert.equal(isBlock(cellsOf('one\ttwo')), true)
})

test('a choice fills its other cells', () => {
  assert.deepEqual(setCell({ id: 'a', quantity: '2' }, cols[0], 'i1'), { id: 'a', quantity: '2', description: 'An hour', rate: '150.00', item: 'i1' })
})

test('fifty rows pasted from the description on', () => {
  const block = cellsOf(Array.from({ length: 50 }, (_, i) => `Part ${i}\t0.333\t$14.99`).join('\n'))
  const { rows, left } = paste([{ id: 'a', item: '' }], cols, { row: 0, field: 'description' }, block, fresh, 200)
  assert.equal(rows.length, 50)
  assert.equal(left, 0)
  assert.equal(rows[0].id, 'a')
  assert.deepEqual([rows[49].description, rows[49].quantity, rows[49].rate], ['Part 49', '0.333', '14.99'])
  assert.equal(new Set(rows.map((r) => r.id)).size, 50)
  // past the last column nothing is lost into another, and past max it says
  const few = paste([], cols, { row: 0, field: 'rate' }, cellsOf('1\t2\n3\t4\n5\t6'), fresh, 2)
  assert.deepEqual(few.rows.map((r) => [r.rate, r.amount]), [['1', undefined], ['3', undefined]])
  assert.equal(few.left, 1)
})

test('a pasted item is found by its name', () => {
  const { rows } = paste([], cols, { row: 0, field: 'item' }, cellsOf('consulting\tMy words\t3'), fresh, 9)
  assert.deepEqual([rows[0].item, rows[0].description, rows[0].quantity, rows[0].rate], ['i1', 'My words', '3', '150.00'])
})

test('own edits coming back keep what is typed since, and bring the amounts', () => {
  const first: GridRow[] = [{ id: 'a', quantity: '2', rate: '10' }]
  const own: GridRow[] = [{ id: 'a', quantity: '23', rate: '10' }]
  const back = arrive(own, [{ id: 'a', quantity: '2', rate: '10', amount: '20.00' }], cols, [keyOf(first, cols)])
  assert.deepEqual([back.rows, back.echo], [[{ id: 'a', quantity: '23', rate: '10', amount: '20.00' }], true])
  // rows nobody here sent are the page's own change
  const other: GridRow[] = [{ id: 'z', quantity: '9' }]
  assert.deepEqual(arrive(own, other, cols, [keyOf(first, cols)]), { rows: other, echo: false, sent: other })
})

test("the page's own change never takes what is typed since", () => {
  const a = (rate: string, more = {}): GridRow => ({ id: 'a', description: 'Rent', rate, ...more })
  const known = (page: GridRow[], sent: GridRow[], waiting = false) => ({ page, sent, waiting })
  // 150 is kept as 150.00 while the next row is typed in, which the page has as it was added
  const b: GridRow = { id: 'b', description: '' }
  const typing: GridRow = { id: 'b', description: 'Car in' }
  let got = arrive([a('150'), typing], [a('150.00'), b], cols, [], known([a('150'), b], [a('150'), b]))
  assert.deepEqual(got.rows, [a('150.00'), typing])
  assert.deepEqual(got.sent, [a('150.00'), b])
  // or does not have at all yet
  got = arrive([a('150'), typing], [a('150.00')], cols, [], known([a('150')], [a('150'), b], true))
  assert.deepEqual(got.rows, [a('150.00'), typing])
  // a row sent long ago that the page left out is gone, and so is one it removed
  assert.deepEqual(arrive([a('150'), b], [a('150.00')], cols, [], known([a('150')], [a('150'), b])).rows, [a('150.00')])
  assert.deepEqual(arrive([a('150'), b], [a('150.00')], cols, [], known([a('150'), b], [a('150'), b], true)).rows, [a('150.00')])
  // one removed here stays removed, and another person's comes in where it is
  const c: GridRow = { id: 'c', description: 'Phone' }
  got = arrive([a('150')], [c, a('150'), b], cols, [], known([a('150'), b], [a('150'), b]))
  assert.deepEqual(got.rows.map((r) => r.id), ['c', 'a'])
  // the first the page shows of a row is its answer, but for cells it lacks
  got = arrive([a('150'), typing], [a('150.00', { description: '' }), typing], cols, [], known([typing], [a('150'), typing], true))
  assert.deepEqual(got.rows, [a('150.00'), typing])
  // somebody else's change of another cell, before the page has this one's
  got = arrive([a('160')], [a('150', { description: 'Rent, flat' })], cols, [], known([a('150')], [a('160')], true))
  assert.deepEqual(got.rows, [a('160', { description: 'Rent, flat' })])
  // the page's answer to what was sent wins: an amount it cut
  assert.deepEqual(arrive([a('900')], [a('500')], cols, [], known([a('150')], [a('900')], true)).rows, [a('500')])
  // rows moved here keep their places until the page has them
  got = arrive([c, a('150')], [a('150.00'), c], cols, [], known([a('150'), c], [c, a('150')], true))
  assert.deepEqual(got.rows.map((r) => r.id), ['c', 'a'])
})

test('what is sent leaves the worked out cells to the page', () => {
  assert.deepEqual(typedOf([{ id: 'a', rate: '1', amount: '1.00' }], cols), [{ id: 'a', rate: '1' }])
})

test('rows without an id get one, and rows move', () => {
  assert.deepEqual(rowsFrom([{ x: 1 }, { id: 'b' }]).map((r) => r.id), ['row0', 'b'])
  const r = rowsFrom([{ id: 'a' }, { id: 'b' }])
  assert.deepEqual(moved(r, 1, -1).map((x) => x.id), ['b', 'a'])
  assert.equal(moved(r, 0, -1), r)
})
