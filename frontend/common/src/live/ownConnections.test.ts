import assert from 'node:assert/strict'
import { test } from 'node:test'
import { OwnConnections } from './ownConnections.ts'

function storage(from?: Map<string, string>) {
  const values = new Map(from)
  return {
    values,
    getItem: (k: string) => values.get(k) ?? null,
    setItem: (k: string, v: string) => void values.set(k, v),
    removeItem: (k: string) => void values.delete(k),
  }
}

test('a page loaded again knows the connections of the pages before it', () => {
  const s = storage()
  const first = new OwnConnections(() => s)
  first.add('c1')
  first.add('c2')
  first.leave()
  const second = new OwnConnections(() => s)
  second.add('c3')
  second.leave()
  const third = new OwnConnections(() => s)
  for (const id of ['c1', 'c2', 'c3']) assert.ok(third.has(id), id)
  assert.ok(!third.has('c4'))
  assert.ok(!third.has(undefined))
})

test('a duplicated tab does not take the first one for itself', () => {
  const s = storage()
  const first = new OwnConnections(() => s)
  first.leave()
  const reloaded = new OwnConnections(() => s)
  reloaded.add('c1')
  assert.ok(!new OwnConnections(() => storage(s.values)).has('c1'))
})

test('a page put aside and shown again takes back what it left', () => {
  const s = storage()
  const page = new OwnConnections(() => s)
  page.add('c1')
  page.leave()
  page.take()
  assert.ok(page.has('c1'))
  assert.ok(!new OwnConnections(() => storage(s.values)).has('c1'))
})

test('only the latest connections are kept, and spoiled storage is no trouble', () => {
  const s = storage()
  const page = new OwnConnections(() => s)
  for (let i = 0; i < 30; i++) page.add(`c${i}`)
  assert.ok(!page.has('c0'))
  assert.ok(page.has('c29'))
  s.setItem('axiom.live.left', '{')
  assert.ok(!new OwnConnections(() => s).has('c1'))
  const none = new OwnConnections(() => {
    throw new Error('denied')
  })
  none.add('c1')
  none.leave()
  assert.ok(none.has('c1'))
})
