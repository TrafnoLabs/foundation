import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { cleanName, OLD_WORD, OTHER_KIND, refusal, taken } from './adding.ts'

const table = JSON.parse(readFileSync(new URL('../../../../../backend/features/kb/services/volumeservice/testdata/names.json', import.meta.url), 'utf8')) as { name: string; base?: string; type?: string }[]

test('a file is called what the server will call it', () => {
  for (const c of table) assert.deepEqual(cleanName(c.name), c.base ? { name: c.base, type: c.type } : undefined, JSON.stringify(c.name))
})

test('a name that is taken is known before the file is sent', () => {
  const listed = [{ name: 'Plan v1-2', type: 'pdf' }, { name: 'Notes', type: 'markdown' }]
  assert.equal(taken('Plan v1.2.PDF', listed), true)
  assert.equal(taken('Plan v1.2.docx', listed), false)
  assert.equal(taken('Notes.pdf', listed), false)
})

test('what is refused says what to do', () => {
  const max = 50 << 20
  assert.equal(refusal({ name: 'a.pdf', size: 10 }, max), undefined)
  assert.equal(refusal({ name: 'a.doc', size: 10 }, max), OLD_WORD)
  assert.equal(refusal({ name: 'a.xlsx', size: 10 }, max), OTHER_KIND)
  assert.match(refusal({ name: 'a.pdf', size: max + 1 }, max) ?? '', /50 MB/)
  assert.match(refusal({ name: 'a.pdf', size: 0 }, max) ?? '', /empty/)
})
