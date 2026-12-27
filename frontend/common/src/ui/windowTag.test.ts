import assert from 'node:assert/strict'
import { test } from 'node:test'
import { WindowTag } from './windowTag.ts'

function storage(from?: Map<string, string>) {
  const values = new Map(from)
  return { values, getItem: (k: string) => values.get(k) ?? null, setItem: (k: string, v: string) => void values.set(k, v) }
}

test('a window keeps its tag over a reload, and two windows have two', () => {
  const s = storage()
  const tag = new WindowTag(() => s).get()
  assert.match(tag, /^[a-z0-9]+$/)
  assert.equal(new WindowTag(() => s).get(), tag)
  assert.notEqual(new WindowTag(() => storage()).get(), tag)
})

test('a window whose tag a duplicated tab took gets one new tag for all its sessions', () => {
  const s = storage()
  const window = new WindowTag(() => s)
  const tag = window.get()
  assert.equal(new WindowTag(() => storage(s.values)).get(), tag)
  const next = window.renew(tag)
  assert.notEqual(next, tag)
  assert.equal(window.renew(tag), next)
  assert.equal(new WindowTag(() => s).get(), next)
})

test('without storage the tag still holds', () => {
  const window = new WindowTag(() => {
    throw new Error('denied')
  })
  assert.equal(window.get(), window.get())
})
