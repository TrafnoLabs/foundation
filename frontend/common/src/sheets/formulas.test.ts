import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { columnIndex } from './address.ts'
import { functions } from './functions.ts'
import { isError, type Value } from './values.ts'
import { Workbook } from './workbook.ts'

const file = JSON.parse(readFileSync(new URL('./testdata/formulas.json', import.meta.url), 'utf8')) as { groups: { cells: Record<string, number | string | boolean>; cases: [string, number | string | boolean][] }[] }

const plain = (v: Value) => (isError(v) ? v.code : v)

test('every function answers as its documentation says', () => {
  const used = new Set<string>()
  const wrong: string[] = []
  for (const g of file.groups) {
    const w = new Workbook()
    const sheet = w.addSheet('Data')
    const at = (name: string) => {
      const m = /^([A-Z]+)(\d+)$/.exec(name)!
      return { sheet, col: w.colId(sheet, columnIndex(m[1]))!, row: w.rowId(sheet, Number(m[2]) - 1)! }
    }
    for (const [name, v] of Object.entries(g.cells)) {
      if (typeof v === 'string') w.type(at(name), v)
      else w.setContent(at(name), v)
    }
    const come = (f: string) => {
      w.type(at('Z50'), f)
      return plain(w.value(at('Z50')))
    }
    for (const [f, want] of g.cases) {
      for (const m of f.matchAll(/([A-Z][A-Z0-9.]*)\(/g)) used.add(m[1])
      const got = come(f)
      const answer = typeof want === 'string' && want.startsWith('=') ? come(want) : want
      const same = typeof got === 'number' && typeof answer === 'number' ? Math.abs(got - answer) <= Math.abs(answer) * 1e-12 : got === answer
      if (!same) wrong.push(`${f} is ${JSON.stringify(got)}, not ${JSON.stringify(answer)}`)
    }
  }
  assert.deepEqual(wrong, [])
  assert.deepEqual([...functions.keys()].filter((n) => !used.has(n)), [], 'functions without a case')
})
