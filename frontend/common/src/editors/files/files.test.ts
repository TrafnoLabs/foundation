import assert from 'node:assert/strict'
import { test } from 'node:test'
import { isPage, pathOf, readUsed, splitUsed, startOf, whereOf, type LibraryFile } from './files.ts'

const file = (path: string, more: Partial<LibraryFile> = {}): LibraryFile => {
  const [library, ...rest] = path.split('/')
  const name = rest.pop()!
  return { path, name: name.split('.')[0], type: 'sheet', library, folder: rest.join('/') || undefined, size: 1, modified: '', ...more }
}
const a = file('home/a.sheet.json'), b = file('home/money/b.sheet.json', { writes: true }), c = file('work/c.sheet.json', { writes: true })

test('the files opened last stand above the others, in that order', () => {
  assert.deepEqual(splitUsed([a, b, c], ['work/c.sheet.json', 'home/gone.md', 'home/a.sheet.json']), { recent: [c, a], others: [b] })
  assert.deepEqual(splitUsed([a, b, c], ['work/c.sheet.json', 'home/a.sheet.json'], 1), { recent: [c], others: [a, b] })
  assert.deepEqual(readUsed(['x', 1, null]), ['x'])
  assert.deepEqual(readUsed(undefined), [])
})

test('a file is opened by its folders and name', () => {
  assert.deepEqual(pathOf(b), ['home', 'money', 'b'])
  assert.equal(whereOf(b), 'home › money')
  assert.equal(whereOf(a), 'home')
})

test('a new file goes beside the last one that may be changed', () => {
  assert.deepEqual(startOf([a, b, c], ['home/a.sheet.json', 'work/c.sheet.json'], []), { library: ['work'], folders: [] })
  assert.deepEqual(startOf([a, b], [], []), { library: ['home'], folders: ['money'] })
  assert.deepEqual(startOf([a], [], [{ path: 'read' }, { path: 'my/own', writes: true }]), { library: ['my', 'own'], folders: [] })
  assert.deepEqual(startOf([], [], [{ path: 'x', writes: true }, { path: 'y', writes: true }]), { library: [], folders: [] })
})

test('a page of Docs is known by its place and name', () => {
  assert.equal(isPage(['home', 'pages', '123'], 'document'), true)
  assert.equal(isPage(['home', 'pages', 'Notes'], 'document'), false)
  assert.equal(isPage(['home', 'pages', '123'], 'sheet'), false)
})
