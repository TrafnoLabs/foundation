import assert from 'node:assert/strict'
import { test } from 'node:test'
import { accepts, sort, viewOf, canOpen } from './fileKinds.ts'

const RECEIPT = ['image/jpeg', 'application/pdf']

test('a file is taken by its type, or by its name when the browser gives none', () => {
  assert.equal(accepts(RECEIPT, { name: 'a.jpg', type: 'image/jpeg' }), true)
  assert.equal(accepts(RECEIPT, { name: 'B.PDF', type: '' }), true)
  assert.equal(accepts(RECEIPT, { name: 'a.pdf', type: 'text/html' }), false)
  assert.equal(accepts(['image/*'], { name: 'a', type: 'image/webp' }), true)
  assert.equal(accepts(['text/csv', '.csv'], { name: 'Nov.CSV', type: 'application/vnd.ms-excel' }), true)
  assert.equal(accepts(['.csv'], { name: 'book.xls', type: 'application/vnd.ms-excel' }), false)
  assert.equal(accepts([], { name: 'anything' }), true)
})

test('the rest are named', () => {
  const files = [{ name: 'a.jpg', type: 'image/jpeg' }, { name: 'b.exe', type: '' }, { name: 'c.pdf', type: 'application/pdf' }]
  assert.deepEqual(sort(files, RECEIPT, true).files.map((f) => f.name), ['a.jpg', 'c.pdf'])
  assert.match(sort(files, RECEIPT, true).refused, /^b\.exe is not/)
  assert.deepEqual(sort(files, RECEIPT, false).files.map((f) => f.name), ['a.jpg'])
  assert.match(sort(files, RECEIPT, false).refused, /Only the first/)
})

test('how a file is shown', () => {
  assert.equal(viewOf('image/png', true), 'picture')
  assert.equal(viewOf('image/svg+xml', false), 'link')
  assert.equal(viewOf('application/pdf', false), 'pdf')
  assert.equal(viewOf('application/pdf', true), 'link')
  assert.equal(viewOf('application/pdf', false, true), 'link')
  assert.equal(viewOf('text/plain; charset=utf-8', false), 'text')
  assert.equal(viewOf('text/html', false), 'link')
  assert.equal(viewOf(undefined, false), 'link')
  assert.equal(canOpen('application/pdf'), true)
  assert.equal(canOpen('application/epub+zip'), false)
})
