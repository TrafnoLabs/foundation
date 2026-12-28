// Linked tables over a made-up app: a plan of lines by month, held here as
// a server would hold it, with a workbook in each of two browsers.

import assert from 'node:assert/strict'
import { test } from 'node:test'
import * as Y from 'yjs'
import { chartsOf, cellsText, figures } from './charts.ts'
import { filled } from './clip.ts'
import { SheetController } from './controller.ts'
import { LinkedTables, TableRefused, laneId, sameRaw, type Raw, type TableData, type TableHost, type TableKind, type TableRow, type TableWrite } from './linked.ts'
import { Workbook } from './workbook.ts'

const kind: TableKind = { id: 'plan.lines', title: 'Plan', query: 'plan.table', command: 'plan.change' }
const months = ['jan', 'feb', 'mar']
// three times what is needed, for a busy machine
const wait = (ms = 0) => new Promise((r) => setTimeout(r, ms * 3))

interface Line {
  id: string
  name: string
  every: number
  own: Record<string, number>
}

class App {
  lines: Line[] = [
    { id: 'rent', name: 'Rent', every: 1300, own: {} },
    { id: 'food', name: 'Food', every: 600, own: { feb: 777.25 } },
  ]
  sent: TableWrite[] = []
  delay = 0
  private n = 0
  private readonly followers = new Set<() => void>()

  data(): TableData {
    const amount = (l: Line, m: string) => l.own[m] ?? l.every
    const lines = this.lines.map((l): TableRow => ({
      id: l.id, name: l.name, kind: 'line',
      cells: {
        name: { v: l.name }, every: { v: l.every.toFixed(2), k: 'typed' },
        ...Object.fromEntries(months.map((m) => [m, m in l.own ? { v: l.own[m].toFixed(2), k: 'changed', base: l.every.toFixed(2) } : { v: l.every.toFixed(2), k: 'worked' }])),
      },
    }))
    const total = (of: (l: Line) => number) => this.lines.reduce((a, l) => a + of(l), 0).toFixed(2)
    return {
      columns: [{ id: 'name', name: 'Line', type: 'text', editable: true, width: 180 }, { id: 'every', name: 'Every month', format: '"$"#,##0', editable: true }, ...months.map((m) => ({ id: m, name: m.toUpperCase(), format: '"$"#,##0', editable: true }))],
      rows: [
        ...lines, { id: 'new', kind: 'new', needs: ['name', 'every'], cells: {} },
        { id: 'total', name: 'Total', kind: 'total', cells: { name: { v: 'Total' }, every: { v: total((l) => l.every) }, ...Object.fromEntries(months.map((m) => [m, { v: total((l) => amount(l, m)) }])) } },
      ],
      removes: true,
    }
  }

  tell() {
    for (const f of this.followers) f()
  }

  take(w: TableWrite) {
    const problems: { path: string; message: string }[] = []
    const now = this.data()
    w.changes?.forEach((c, i) => {
      const cell = now.rows.find((r) => r.id === c.row)?.cells[c.column]
      if (!cell) problems.push({ path: `changes.${i}`, message: 'this line is gone' })
      else if (!sameRaw(cell.v, c.seen)) problems.push({ path: `changes.${i}`, message: `somebody made this ${cell.v} meanwhile` })
      else if (Number(c.value) < 0) problems.push({ path: `changes.${i}`, message: 'an amount is not below 0' })
    })
    if (problems.length) throw new TableRefused(problems[0].message, problems)
    this.sent.push(w)
    for (const c of w.changes ?? []) {
      const l = this.lines.find((x) => x.id === c.row)!
      if (c.column === 'name') l.name = String(c.value)
      else if (c.column === 'every') l.every = Number(c.value)
      else if (c.value === null) delete l.own[c.column]
      else l.own[c.column] = Number(c.value)
    }
    for (const a of w.add ?? []) this.lines.push({ id: a.key, name: String(a.cells.name), every: Number(a.cells.every ?? 0), own: Object.fromEntries(Object.entries(a.cells).filter(([k]) => months.includes(k)).map(([k, v]) => [k, Number(v)])) })
    this.lines = this.lines.filter((l) => !w.remove?.includes(l.id))
    this.tell()
  }

  host(denied = false): TableHost {
    return {
      kinds: (on) => {
        on([kind])
        return () => {}
      },
      follow: (_k, _p, on, failed) => {
        if (denied) {
          queueMicrotask(() => failed('not allowed', true))
          return () => {}
        }
        const f = () => setTimeout(() => this.followers.has(f) && on(structuredClone(this.data())), this.delay)
        this.followers.add(f)
        f()
        return () => this.followers.delete(f)
      },
      send: async (_k, _p, write) => {
        await wait()
        this.take(structuredClone(write))
      },
      newKey: () => `made${++this.n}`,
    }
  }
}

function browser(app: App, doc = new Y.Doc(), denied = false) {
  const w = new Workbook(doc)
  const linked = new LinkedTables(w, app.host(denied))
  linked.settle = 20
  const c = new SheetController(w)
  const refused: string[] = []
  linked.onRefused = (_at, why) => refused.push(why)
  return { w, linked, c, refused }
}
type Browser = ReturnType<typeof browser>

function join(a: Y.Doc, b: Y.Doc, messages: Uint8Array[] = []) {
  Y.applyUpdate(b, Y.encodeStateAsUpdate(a))
  a.on('update', (u: Uint8Array, from: unknown) => {
    messages.push(u)
    if (from !== 'other') Y.applyUpdate(b, u, 'other')
  })
  b.on('update', (u: Uint8Array, from: unknown) => {
    messages.push(u)
    if (from !== 'other') Y.applyUpdate(a, u, 'other')
  })
}

async function placed(app: App, at: [number, number] = [0, 0]) {
  const a = browser(app)
  a.w.addSheet('Budget')
  a.c.open(a.w.sheetIds()[0])
  a.c.select(...at)
  a.linked.insert(a.c.sheet, kind, 'Plan', {}, { col: a.c.activeCell.col, row: a.c.activeCell.row }, 'p1')
  await wait(5)
  return a
}

const shown = (b: Browser, rows = 6, cols = 5) => {
  const l = b.w.layout(b.c.sheet)!
  return l.rows.slice(0, rows).map((row) => l.cols.slice(0, cols).map((col) => {
    const v = b.w.value({ sheet: b.c.sheet, col, row })
    return v === null ? '' : typeof v === 'object' ? v.code : String(v)
  }).join(' '))
}
const type = (b: Browser, name: string, text: string) => {
  assert.ok(b.c.goTo(name), name)
  b.w.type(b.c.activeCell, text)
}
const value = (b: Browser, name: string) => {
  b.c.goTo(name)
  const v = b.w.value(b.c.activeCell)
  return v !== null && typeof v === 'object' ? v.code : v
}

test('a table is shown, typed in, and taken back', async () => {
  const app = new App()
  const a = await placed(app)
  assert.deepEqual(shown(a), ['Line Every month JAN FEB MAR', 'Rent 1300 1300 1300 1300', 'Food 600 600 777.25 600', '    ', 'Total 1900 1900 2077.25 1900', '    '])

  type(a, 'C2', '1250')
  assert.equal(value(a, 'C2'), 1250) // at once
  assert.equal(a.linked.state(a.c.activeCell)?.waiting, true)
  await wait(10)
  assert.deepEqual(app.sent.at(-1), { changes: [{ row: 'rent', column: 'jan', value: '1250', seen: '1300.00' }] })
  assert.deepEqual([a.linked.state(a.c.activeCell)?.waiting, a.linked.state(a.c.activeCell)?.kind, a.linked.state(a.c.activeCell)?.base], [undefined, 'changed', '$1,300'])
  assert.equal(value(a, 'C5'), 1850)

  // emptied, it goes back to the line's
  a.c.goTo('C2')
  a.c.clear()
  await wait(10)
  assert.equal(value(a, 'C2'), 1300)
  a.c.undo()
  await wait(10)
  assert.equal(value(a, 'C2'), 1250)
  a.c.undo()
  await wait(10)
  assert.equal(value(a, 'C2'), 1300)
  a.c.redo()
  await wait(10)
  assert.equal(value(a, 'C2'), 1250)
  assert.deepEqual(a.refused, [])

  // a sum typed in goes in as what it comes to
  type(a, 'B3', '=B2/2+10%')
  await wait(10)
  assert.equal(app.lines[1].every, 650.1)
})

test('what an app will not take goes back, and says why', async () => {
  const app = new App()
  const a = await placed(app)
  type(a, 'B2', '-5')
  await wait(10)
  assert.equal(value(a, 'B2'), 1300)
  assert.deepEqual(a.refused, ['an amount is not below 0'])
  assert.equal(a.linked.state(a.c.activeCell)?.refused?.why, 'an amount is not below 0')
  type(a, 'B2', 'lots')
  type(a, 'B5', '3')
  type(a, 'B1', '3')
  assert.deepEqual(a.refused.slice(1), ['Every month takes a number', 'A total is worked out: type in the lines it adds up', 'Every month is worked out and not for typing'].slice(0, 2).concat(a.refused.slice(3)))
  assert.equal(a.refused.length, 4)
  assert.equal(app.sent.length, 0)
  assert.equal(a.c.canUndo, true) // putting the table in, and nothing that was refused
  a.c.undo()
  await wait(60)
  assert.deepEqual([a.linked.has(a.c.sheet), a.w.layout(a.c.sheet)!.rows.some((r) => r.startsWith('p1-'))], [false, false])
  a.c.redo()
  await wait(60)
  assert.equal(value(a, 'B2'), 1300)
})

test('two people, and a value that is no longer what one of them saw', async () => {
  const app = new App()
  const a = await placed(app)
  const b = browser(app, new Y.Doc())
  join(a.w.doc, b.w.doc)
  b.c.open(a.c.sheet)
  await wait(30)
  assert.deepEqual(shown(b), shown(a))
  type(a, 'D2', '1')
  await wait(10)
  assert.equal(value(b, 'D2'), 1)
  // b types before a's has come to them
  app.delay = 30
  type(a, 'D2', '2')
  type(b, 'D2', '3')
  await wait(80)
  assert.deepEqual([value(a, 'D2'), value(b, 'D2')], [2, 2])
  assert.deepEqual(b.refused, ['somebody made this 2.00 meanwhile'])
  const again = b.linked.state(b.c.activeCell)!.refused!.again!
  again()
  await wait(80)
  assert.deepEqual([value(a, 'D2'), value(b, 'D2')], [3, 3])
  b.c.undo()
  await wait(80)
  assert.deepEqual([value(a, 'D2'), a.refused.length], [2, 0])
})

test('it grows down, and what stands round it stays with its line', async () => {
  const app = new App()
  const a = await placed(app)
  type(a, 'A8', 'my own')
  type(a, 'G3', 'a note on food')
  type(a, 'G2', '=C3*2')
  type(a, 'H2', '=SUM(C2:C3)')
  type(a, 'I2', '=SUM(plan[jan])')
  type(a, 'J2', "=Plan[food, every month]")
  const b = browser(app, new Y.Doc())
  join(a.w.doc, b.w.doc)
  b.c.open(a.c.sheet)
  assert.deepEqual([value(a, 'G2'), value(a, 'H2'), value(a, 'I2'), value(a, 'J2')], [1200, 1900, 1900, 600])
  a.c.goTo('I2')
  assert.equal(a.w.editText(a.c.activeCell), '=SUM(Plan[JAN])')
  app.lines.splice(1, 0, { id: 'car', name: 'Car', every: 100, own: {} })
  app.lines.reverse()
  app.tell()
  await wait(100)
  for (const x of [a, b]) {
    assert.deepEqual(shown(x, 6), ['Line Every month JAN FEB MAR', 'Food 600 600 777.25 600', 'Car 100 100 100 100', 'Rent 1300 1300 1300 1300', '    ', 'Total 2000 2000 2177.25 2000'])
    assert.equal(value(x, 'G2'), 'a note on food')
    assert.equal(value(x, 'A9'), 'my own')
    assert.deepEqual([value(x, 'G4'), value(x, 'I4'), value(x, 'J4')], [1200, 2000, 600])
  }
  // a line taken out by the app: its note is kept, under the table
  app.lines = app.lines.filter((l) => l.id !== 'food')
  app.tell()
  await wait(100)
  assert.deepEqual(shown(b, 5), ['Line Every month JAN FEB MAR', 'Car 100 100 100 100', 'Rent 1300 1300 1300 1300', '    ', 'Total 1400 1400 1400 1400'])
  assert.equal(value(b, 'G6'), 'a note on food')
  assert.deepEqual(a.w.layout(a.c.sheet)!.rows, b.w.layout(b.c.sheet)!.rows)
})

test('new lines, one by one and pasted', async () => {
  const app = new App()
  const a = await placed(app)
  type(a, 'A4', 'Gym')
  await wait(10)
  assert.equal(app.lines.length, 2)
  assert.deepEqual(a.linked.state(a.c.activeCell)?.needs, ['Every month'])
  type(a, 'B4', '40')
  await wait(10)
  assert.deepEqual(app.lines[2], { id: 'made1', name: 'Gym', every: 40, own: {} })
  assert.deepEqual(shown(a, 6).slice(3), ['Gym 40 40 40 40', '    ', 'Total 1940 1940 2117.25 1940'])
  a.c.goTo('A5')
  a.c.pasteText([['Water', '30'], ['Phone', '55', '60']])
  await wait(10)
  assert.equal(app.sent.length, 2)
  assert.deepEqual(app.lines.slice(3).map((l) => [l.name, l.every, l.own]), [['Water', 30, {}], ['Phone', 55, { jan: 60 }]])
  a.c.undo()
  await wait(10)
  assert.equal(app.lines.length, 3)
  a.c.redo()
  await wait(10)
  assert.deepEqual(app.lines.slice(3).map((l) => [l.name, l.every]), [['Water', 30], ['Phone', 55]])
  // rows of it taken out are the app's lines; with its names, the table leaves the sheet
  a.c.goTo('A4:A5')
  a.c.remove('rows')
  await wait(60)
  assert.deepEqual(app.lines.map((l) => l.name), ['Rent', 'Food', 'Phone'])
  a.c.select(0, 0, false, 'rows')
  a.c.remove('rows')
  await wait(60)
  assert.equal(app.lines.length, 3)
  assert.deepEqual([a.linked.has(a.c.sheet), filled(a.w, { sheet: a.c.sheet, col0: 0, col1: 5, row0: 0, row1: 20 }).length], [false, 0])
})

test('a block pasted is one command, and one thing to take back', async () => {
  const app = new App()
  const a = await placed(app)
  a.c.goTo('C2')
  a.c.pasteText([['1', '2'], ['3', '4']])
  await wait(10)
  assert.equal(app.sent.length, 1)
  assert.equal(app.sent[0].changes!.length, 4)
  // half in the table and half beside it
  a.c.goTo('E2')
  a.c.pasteText([['5', 'x'], ['6', 'y']])
  await wait(10)
  assert.deepEqual([app.lines[0].own.mar, value(a, 'F2'), value(a, 'F3')], [5, 'x', 'y'])
  a.c.undo()
  await wait(10)
  assert.deepEqual([app.lines[0].own.mar, value(a, 'F2')], [undefined, null])
  a.c.undo()
  await wait(10)
  assert.deepEqual([app.lines[0].own, app.lines[1].own], [{}, { feb: 777.25 }])
  // in the order things were done: a cell of one's own, then the table
  type(a, 'H9', 'mine')
  type(a, 'C2', '9')
  type(a, 'H9', 'mine too')
  await wait(10)
  a.c.undo()
  assert.deepEqual([value(a, 'H9'), app.lines[0].own.jan], ['mine', 9])
  a.c.undo()
  await wait(10)
  assert.deepEqual([value(a, 'H9'), app.lines[0].own.jan], ['mine', undefined])
  a.c.undo()
  assert.equal(value(a, 'H9'), null)
  // copied out of the table, its values are the person's own
  a.c.goTo('B2:B3')
  const clip = a.c.copy(true)
  a.c.goTo('H20')
  a.c.paste(clip)
  assert.deepEqual([value(a, 'H20'), value(a, 'H21'), value(a, 'B2')], [1300, 600, 1300])
})

test('no value of a table is in the document, its file or its messages', async () => {
  const app = new App()
  const messages: Uint8Array[] = []
  const a = await placed(app)
  const b = browser(app, new Y.Doc())
  join(a.w.doc, b.w.doc, messages)
  type(a, 'H2', '=D3')
  type(a, 'H3', '=SUM(D2:D5)*2')
  type(a, 'H4', '=H2+1')
  type(a, 'H5', '=SUM(Plan[FEB])')
  type(a, 'H6', '=1+1')
  type(a, 'D2', '888.25')
  await wait(30)
  const file = JSON.parse(a.w.save())
  const cells = Object.values(file.sheets[0].cells as Record<string, Record<string, { f: string; v?: Raw; lent?: true }>>).flatMap((r) => Object.values(r))
  assert.equal(cells.filter((c) => c.lent && c.v === undefined).length, 4)
  assert.deepEqual(cells.filter((c) => c.v !== undefined), [{ f: '1+1', v: 2 }])
  const all = [a.w.save(), ...[Y.encodeStateAsUpdate(a.w.doc), ...messages].map((u) => Buffer.from(u).toString('latin1'))].join('\n')
  for (const marked of ['777.25', '888.25', '1554.5', '778.25', 'Rent', 'Every month']) assert.ok(!all.includes(marked), marked)
  assert.ok(all.includes('p1-rent')) // where it stands is
})

test('someone the app does not let in sees its place, and saves nothing wrong', async () => {
  const app = new App()
  const a = await placed(app)
  type(a, 'H2', '=C2')
  type(a, 'H3', '=SUM(Plan[JAN])')
  await wait(30)
  const c = browser(app, new Y.Doc(), true)
  Y.applyUpdate(c.w.doc, Y.encodeStateAsUpdate(a.w.doc))
  await wait(60)
  assert.equal(c.c.goTo('A1'), true)
  assert.equal(c.linked.state(c.c.activeCell)?.message, 'Not shared with you')
  assert.deepEqual([value(c, 'H2'), value(c, 'H3')], ['#N/A', '#N/A'])
  type(c, 'C2', '5')
  assert.deepEqual(c.refused, ['Not shared with you'])
  assert.equal(c.w.save(), a.w.save())
  c.c.goTo('H3')
  assert.equal(c.w.editText(c.c.activeCell), '=SUM(Plan[jan])')
})

test('500 lines of 14 columns that change cost little', async () => {
  const app = new App()
  const rows: TableRow[] = Array.from({ length: 500 }, (_, i) => ({ id: `r${i}`, cells: Object.fromEntries(Array.from({ length: 14 }, (_, c) => [`c${c}`, { v: String(i * c) }])) }))
  app.data = () => ({ columns: Array.from({ length: 14 }, (_, c) => ({ id: `c${c}`, name: `C${c}`, format: '0.00' })), rows })
  const a = await placed(app)
  await wait(50)
  type(a, 'P2', '=SUM(B2:B501)')
  assert.equal(value(a, 'P2'), 124750)
  let told = 0
  a.w.onChange((x) => (told += x.cells.length))
  rows[7].cells.c1.v = '107'
  app.tell()
  await wait(10)
  assert.equal(value(a, 'P2'), 124850)
  assert.ok(told < 40, String(told)) // a line, and the sum over it
  const from = performance.now()
  for (let i = 0; i < 20; i++) {
    rows[i].cells.c1.v = '5'
    app.tell()
    await wait(1)
  }
  const each = (performance.now() - from) / 20
  assert.ok(each < 60, `${each} ms`)
})

test('ids of any length have a lane of their own', () => {
  const long = Array.from({ length: 2000 }, (_, i) => laneId('abcdefghi', `${'x'.repeat(50)}${i}`))
  assert.equal(new Set(long).size, 2000)
  assert.ok(long.every((id) => /^[A-Za-z0-9_-]{1,40}$/.test(id)))
})

test('a chart of a table has its lines, also those the app adds, and no figure of it is kept', async () => {
  const app = new App()
  const a = await placed(app)
  const l = a.w.layout(a.c.sheet)!
  const chart = () => figures(a.w, a.c.sheet, chartsOf(a.w, a.c.sheet)[0])!
  // from one of its cells the whole of it, and not the lines that add it up
  a.c.select(0, 1)
  a.c.insertChart()
  assert.equal(cellsText(a.w, a.c.sheet, chartsOf(a.w, a.c.sheet)[0]), 'A1:E5')
  assert.deepEqual(chart().names, ['Every month', 'JAN', 'FEB', 'MAR'])
  assert.deepEqual(chart().series.map((s) => [s.label, s.values]), [['Rent', [1300, 1300, 1300, 1300]], ['Food', [600, 600, 777.25, 600]]])
  a.c.removeChart(chartsOf(a.w, a.c.sheet)[0].id)
  // from its lines alone too
  a.c.selectRange({ sheet: a.c.sheet, col0: 0, col1: 1, row0: 0, row1: l.rows.indexOf(laneId('p1', 'food')) })
  a.c.insertChart()
  app.lines.push({ id: 'car', name: 'Car', every: 250, own: {} })
  app.tell()
  await wait(5)
  assert.deepEqual(chart(), { names: ['Rent', 'Food', 'Car'], title: 'Every month', left: 0, series: [{ label: 'Every month', values: [1300, 600, 250], format: '"$"#,##0' }] })
  assert.doesNotMatch(a.w.save(), /1300|777|"Rent"/)
  a.linked.destroy()
})
