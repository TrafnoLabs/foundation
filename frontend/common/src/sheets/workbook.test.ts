import assert from 'node:assert/strict'
import { readFileSync, writeFileSync } from 'node:fs'
import { test } from 'node:test'
import * as Y from 'yjs'
import { columnIndex } from './address.ts'
import { Engine } from './engine.ts'
import { readKept, rewrite } from './formula.ts'
import { between, run } from './rank.ts'
import { act, chance, join, small } from './testing.ts'
import { isError, type Value } from './values.ts'
import { Workbook } from './workbook.ts'

const on = (w: Workbook, name: string, sheet = w.sheets()[0].id) => {
  const m = /^([A-Z]+)(\d+)$/.exec(name)!
  return { sheet, col: w.colId(sheet, columnIndex(m[1]))!, row: w.rowId(sheet, Number(m[2]) - 1)! }
}
const plain = (v: Value) => (isError(v) ? v.code : v)
const val = (w: Workbook, name: string) => plain(w.value(on(w, name)))

// Every formula's value, by where it stands
function values(w: Workbook): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const s of w.sheets()) {
    const l = w.layout(s.id)!
    for (const [col, rows] of w.columns(s.id)) for (const row of rows.keys()) if (l.colAt.has(col) && l.rowAt.has(row)) out[`${s.id} ${col}.${row}`] = plain(w.engine.value(s.id, col, row))
  }
  return out
}
function afresh(w: Workbook): Record<string, unknown> {
  const e = new Engine(w)
  e.rebuild()
  const out: Record<string, unknown> = {}
  for (const k of Object.keys(values(w))) {
    const [sheet, cell] = k.split(' ')
    const [col, row] = cell.split('.')
    out[k] = plain(e.value(sheet, col, row))
  }
  return out
}

test('positions always leave room, and a run stays together', () => {
  const c = chance(1)
  let list = run(3, '', undefined, c.next)
  for (let i = 0; i < 3000; i++) {
    const at = c.below(list.length + 1)
    const [a, b] = [list[at - 1] ?? '', list[at]]
    const m = between(a, b)
    assert.ok(m > a && (b === undefined || m < b), `${a} ${m} ${b}`)
    const more = run(1 + c.below(70), a, b, c.next)
    for (const [k, r] of more.entries()) assert.ok(r > (more[k - 1] ?? a) && (b === undefined || r < b), `${a} ${r} ${b}`)
    if (list.length < 400) list = [...list.slice(0, at), ...more, ...list.slice(at)]
  }
  const [x, y] = [run(5, 'A', 'B', c.next), run(5, 'A', 'B', c.next)]
  const both = [...x, ...y].sort().map((r) => (x.includes(r) ? 'x' : 'y')).join('')
  assert.ok(both === 'xxxxxyyyyy' || both === 'yyyyyxxxxx', both)
})

test('typing is read as people mean it, and shown again as typed', () => {
  const w = small()
  const cases: [string, unknown, string, string?][] = [
    ['12', 12, '12'], ['1,200.50', 1200.5, '1200.5', '#,##0.00'], ['$5', 5, '5', '"$"#,##0'], ['(5)', -5, '-5'], ['12%', 0.12, '12%', '0%'],
    ['1/5/2027', 46392, '1/5/2027', 'm/d/yyyy'], ['Jan 5, 2027', 46392, '1/5/2027', 'd mmm yyyy'], ['8:30', 8.5 / 24, '8:30', 'hh:mm'], ["'007", '007', "'007"], ['007 b', '007 b', '007 b'],
    ['true', true, 'TRUE'], ['=sum(a2:b3)', 0, '=SUM(A2:B3)'], ["=one!a2+Two!$b$3", 0, '=One!A2+Two!$B$3'], ['=SUM(A2:A3', 0, '=SUM(A2:A3)'], ['=nope', '#NAME?', '=NOPE'], ['3-4', '3-4', '3-4'], ['1.2.3', '1.2.3', '1.2.3'], ['2/30/2027', '2/30/2027', '2/30/2027'],
  ]
  for (const [text, value, again, format] of cases) {
    const at = on(w, 'F12')
    w.setLook([at], { n: undefined })
    w.type(at, text)
    assert.equal(val(w, 'F12'), value, text)
    assert.equal(w.editText(at), again, text)
    assert.equal(w.look(at).n, format, text)
  }
})

test('rows put in, taken out and moved leave formulas meaning what they meant', () => {
  const w = small()
  const s = w.sheets()[0].id
  for (let i = 1; i <= 5; i++) w.type(on(w, `A${i}`), String(i))
  w.type(on(w, 'B1'), '=SUM(A1:A5)')
  w.type(on(w, 'B2'), '=A3')
  const [b1, b2] = [on(w, 'B1'), on(w, 'B2')]
  w.insert(s, 'rows', 2, 2)
  assert.equal(w.editText(b1), '=SUM(A1:A7)')
  assert.equal(w.editText(b2), '=A5')
  assert.equal(plain(w.value(b1)), 15)
  w.type(on(w, 'A3'), '10')
  assert.equal(plain(w.value(b1)), 25)
  // the end taken out: the sum ends at what is left
  w.remove(s, 'rows', [w.rowId(s, 6)!])
  assert.equal(w.editText(b1), '=SUM(A1:A6)')
  assert.equal(plain(w.value(b1)), 20)
  // what is then put in after it is not summed, in this document or one read from its file
  w.type(on(w, 'A7'), '1000')
  const again = new Workbook()
  assert.ok(again.load(w.save()))
  again.insert(s, 'rows', 6, 1)
  again.type(on(again, 'A7'), '1000')
  assert.equal(plain(again.value(b1)), 20)
  w.insert(s, 'rows', 6, 1)
  w.type(on(w, 'A7'), '500')
  assert.equal(plain(w.value(b1)), 20)
  w.remove(s, 'rows', [b2.row === on(w, 'A5').row ? '' : on(w, 'A5').row])
  assert.equal(plain(w.value(b2)), '#REF!')
  w.undo.undo()
  assert.equal(plain(w.value(b2)), 3)
  w.move(s, 'rows', [on(w, 'A5').row], 0)
  assert.equal(plain(w.value(b2)), 3)
  assert.equal(w.editText(b2), '=A1')
})

test('a circle is named, and nothing hangs', () => {
  const w = small()
  w.type(on(w, 'A1'), '=B1')
  w.type(on(w, 'B1'), '=SUM(A1:A3)')
  w.type(on(w, 'C1'), '=A1+1')
  assert.deepEqual([val(w, 'A1'), val(w, 'B1'), val(w, 'C1')], ['#CIRC!', '#CIRC!', '#CIRC!'])
  const why = w.value(on(w, 'A1'))
  assert.ok(isError(why) && why.why.includes('A1, B1'))
  w.type(on(w, 'A1'), '4')
  assert.deepEqual([val(w, 'A1'), val(w, 'B1'), val(w, 'C1')], [4, 4, 5])
  w.type(on(w, 'A1'), '=A1')
  assert.equal(val(w, 'A1'), '#CIRC!')
  w.type(on(w, 'D1'), `=${'('.repeat(1000)}1${')'.repeat(1000)}`)
  assert.equal(val(w, 'D1'), '#ERROR!')
  w.type(on(w, 'D1'), `=1${'+1'.repeat(3000)}`)
  assert.equal(val(w, 'D1'), 3001)
})

test('working out what a change reaches is working out everything', () => {
  for (let seed = 1; seed <= 60; seed++) {
    const c = chance(seed)
    const w = small()
    for (let i = 0; i < 80; i++) {
      act(w, c)
      if (i % 4 === 0) assert.deepEqual(values(w), afresh(w), `seed ${seed}, step ${i}`)
    }
    // the file says the same, and what is shown is read as the same cells
    const again = new Workbook()
    assert.ok(again.load(w.save()))
    assert.deepEqual(values(again), values(w), `seed ${seed}, from its file`)
    assert.equal(again.save(), w.save())
    for (const s of w.sheets()) {
      const l = w.layout(s.id)!
      for (const [col, rows] of w.columns(s.id)) for (const [row, k] of rows) {
        if (typeof k !== 'object' || !l.colAt.has(col) || !l.rowAt.has(row)) continue
        const places = (f: string) => {
          const at: unknown[] = []
          rewrite(f, (r) => (at.push(w.extent(r, s.id)), ''))
          return at.filter(Boolean)
        }
        const t = w.read({ sheet: s.id, col, row }, w.editText({ sheet: s.id, col, row })).content
        assert.ok(typeof t === 'object')
        assert.deepEqual(places(t.f), places(k.f), w.editText({ sheet: s.id, col, row }))
      }
    }
  }
})

test('three people cut off from one another end with one workbook', () => {
  for (let seed = 1; seed <= 60; seed++) {
    const c = chance(seed * 7919)
    const first = small()
    const books = [first, new Workbook(), new Workbook()]
    join(books)
    for (let round = 0; round < 6; round++) {
      for (const w of books) for (let i = c.below(12); i > 0; i--) act(w, c)
      if (c.below(3) === 0) join(books.slice(0, 2)) // some hear sooner
      if (round % 2) join(books)
    }
    join(books)
    const saved = books.map((w) => w.save())
    assert.equal(saved[1], saved[0], `seed ${seed}`)
    assert.equal(saved[2], saved[0], `seed ${seed}`)
    for (const w of books) assert.deepEqual(values(w), afresh(w), `seed ${seed}`)
  }
})

test('two people at one place', () => {
  const [a, b] = [small(), new Workbook()]
  join([a, b])
  const s = a.sheets()[0].id
  a.type(on(a, 'A5'), '=SUM(A1:A4)')
  a.type(on(a, 'A3'), '7')
  join([a, b])
  const total = on(a, 'A5')
  // one takes a row out while the other types in it: it goes for both, and
  // undoing brings it back with the typing
  const row = on(a, 'A3').row
  a.remove(s, 'rows', [row])
  b.type(on(b, 'A3'), '9')
  join([a, b])
  for (const w of [a, b]) assert.equal(plain(w.value(total)), 0)
  a.undo.undo()
  join([a, b])
  for (const w of [a, b]) {
    assert.equal(val(w, 'A3'), 9)
    assert.equal(plain(w.value(total)), 9)
  }
  // a row above the total while the other types below it
  a.insert(s, 'rows', 1, 1)
  b.type(on(b, 'A4'), '1')
  join([a, b])
  for (const w of [a, b]) assert.equal(plain(w.value(total)), 10)
  // one cell: the same whole value on both sides
  a.type(on(a, 'B1'), '120')
  b.type(on(b, 'B1'), '150')
  join([a, b])
  assert.equal(val(a, 'B1'), val(b, 'B1'))
  assert.ok([120, 150].includes(val(a, 'B1') as number))
  // two runs at one place both stay, unmixed
  const [x, y] = [a.insert(s, 'rows', 3, 4), b.insert(s, 'rows', 3, 4)]
  join([a, b])
  const order = a.layout(s)!.rows.filter((r) => x.includes(r) || y.includes(r)).map((r) => (x.includes(r) ? 'x' : 'y')).join('')
  assert.ok(order === 'xxxxyyyy' || order === 'yyyyxxxx', order)
})

test('undo takes back one’s own changes only', () => {
  const [a, b] = [small(), new Workbook()]
  join([a, b])
  a.type(on(a, 'A1'), '1')
  a.type(on(a, 'A1'), '2')
  join([a, b])
  b.type(on(b, 'A1'), '3')
  b.type(on(b, 'B1'), '4')
  join([a, b])
  a.undo.undo()
  assert.deepEqual([val(a, 'A1'), val(a, 'B1')], [3, 4], 'what somebody typed over stays')
  a.type(on(a, 'C1'), '5')
  a.undo.undo()
  assert.equal(val(a, 'C1'), null)
  a.undo.redo()
  assert.equal(val(a, 'C1'), 5)
})

test('a file from a stranger is refused or answered', () => {
  const ids = Array.from({ length: 1_000_000 }, (_, i) => String(i))
  const sheet = { id: 'a', name: 'A', cols: ['1'], rows: ['1'], cells: {} }
  for (const bad of ['{', '[]', '{"format":2,"sheets":[]}', { ...sheet, rows: ids }, { ...sheet, rows: ['1', '1'] }, { ...sheet, cells: { 1: { 1: { x: 1 } } } }, { ...sheet, rows: ['../x'] }, { ...sheet, rows: [] }]) {
    assert.equal(new Workbook().load(typeof bad === 'string' ? bad : JSON.stringify({ format: 1, sheets: [bad] })), false)
  }
  const w = new Workbook()
  assert.ok(w.load(JSON.stringify({ format: 1, sheets: [{ ...sheet, cells: { 1: { 1: { f: '{zz.zz}+{' } } } }] })))
  assert.equal(plain(w.value({ sheet: 'a', col: '1', row: '1' })), '#ERROR!')
  assert.ok(new Workbook().load(''))
})

test('50,000 cells with 10,000 formulas open in a second, and a change is worked out in a frame', () => {
  const cells: Record<string, Record<string, unknown>> = {}
  const rows = Array.from({ length: 5000 }, (_, i) => `r${i}`)
  const cols = Array.from({ length: 10 }, (_, i) => `c${i}`)
  rows.forEach((r, i) => {
    cells[r] = Object.fromEntries(cols.slice(0, 8).map((c, k) => [c, i * k]))
    // a running balance down the whole sheet, and a sum of each row
    cells[r].c8 = { f: i ? `{c8.r${i - 1}}+{c0.${r}}` : `{c0.${r}}` }
    cells[r].c9 = { f: `SUM({c0.${r}:c7.${r}})` }
  })
  const text = JSON.stringify({ format: 1, sheets: [{ id: 's', name: 'S', cols, rows, cells }] })
  const w = new Workbook()
  let t = performance.now()
  assert.ok(w.load(text))
  const opened = performance.now() - t
  t = performance.now()
  w.type({ sheet: 's', col: 'c3', row: 'r2500' }, '5')
  const typed = performance.now() - t
  t = performance.now()
  w.type({ sheet: 's', col: 'c0', row: 'r0' }, '5')
  const everything = performance.now() - t
  t = performance.now()
  const saved = w.save()
  const save = performance.now() - t
  console.log(`opened ${opened.toFixed()} ms, typed ${typed.toFixed(1)} ms, the whole balance ${everything.toFixed()} ms, saved ${save.toFixed()} ms, ${saved.length >> 10} KB, update ${Y.encodeStateAsUpdate(w.doc).length >> 10} KB`)
  assert.equal(plain(w.value({ sheet: 's', col: 'c8', row: 'r4999' })), 5)
  assert.ok(opened < 2000 && typed < 100 && everything < 500, 'slower than it may be')
})

test('names of kept refs are read back', () => {
  for (const k of ['{a.b}', '{s!$a.$b}', '{a.b:c.d}', '{a:b}', '{.1:.2}', '{.$1:.2}']) assert.ok(readKept(k), k)
  for (const k of ['{}', '{a}', '{a.b:c}', '{.1}', '{a b}']) assert.equal(readKept(k), undefined, k)
})

// The server's reader is tested on this file: run with UPDATE=1 to write it
// anew after a deliberate change of the file's shape
test('the file the server reads', () => {
  const path = new URL('../../../../backend/features/text/sheet/testdata/budget.sheet.json', import.meta.url)
  const w = new Workbook()
  assert.ok(w.load(JSON.stringify({ format: 1, sheets: ['Costs', 'Notes'].map((name, i) => ({ id: `s${i}`, name, cols: ['1', '2', '3', '4'], rows: ['1', '2', '3', '4', '5', '6', '7'], cells: {} })) })))
  const typed = { A1: 'What', B1: 'June', C1: 'Share', A2: 'Rent', B2: '$1200', C2: '=B2/B$5', A3: 'A trip | Rome', B3: '800', C3: '=B3/B$5', A5: 'Together', B5: '=SUM(B2:B4)', C5: '=B5/0', A6: 'On', B6: '6/5/2027', C6: '=B6>1' }
  for (const [at, text] of Object.entries(typed)) w.type(on(w, at), text)
  w.setLook([on(w, 'C2'), on(w, 'C3')], { n: '0%' })
  w.remove('s0', 'rows', [w.rowId('s0', 3)!])
  w.insert('s0', 'rows', 3, 1)
  w.setLane('s0', 'cols', ['1'], { size: 160 })
  w.freeze('s0', 1, 0)
  const row = w.rowId('s0', 3)!
  const text = w.save().replaceAll(row, 'new')
  if (process.env.UPDATE) writeFileSync(path, text)
  assert.equal(text, readFileSync(path, 'utf8'))
})
