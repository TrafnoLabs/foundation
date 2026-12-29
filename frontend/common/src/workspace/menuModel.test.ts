import assert from 'node:assert/strict'
import { test } from 'node:test'
import { changed, isOpen, newsOf, readSeen, releaseOf } from './menuModel.ts'

test('the menu starts with only Favorites and What\'s New open', () => {
  assert.equal(isOpen({}, '0.5.3', 'Favorites'), true)
  assert.equal(isOpen({}, '0.5.3', "What's New"), true)
  for (const id of ['Advanced', 'Apps', 'Files and Notes', 'Administration']) assert.equal(isOpen({}, '0.5.3', id), false)
})

test('what was opened stays for the release and is folded after an upgrade', () => {
  const m = changed(changed({}, '0.5.3', { open: { Advanced: true } }), '0.5.3', { open: { Apps: true, Favorites: false } })
  assert.deepEqual(m, { open: { Advanced: true, Apps: true, Favorites: false }, release: '0.5.3' })
  assert.equal(isOpen(m, '0.5.3', 'Apps'), true)
  assert.equal(isOpen(m, '0.5.4', 'Apps'), false)
  assert.equal(isOpen(m, '0.5.4', 'Favorites'), true)
  assert.deepEqual(changed(m, '0.5.4', { open: { Advanced: true } }), { open: { Advanced: true }, release: '0.5.4' })
})

test('what an older release kept is folded too, and the width is kept', () => {
  const m = { collapsed: true, open: { Apps: true } }
  assert.equal(isOpen(m, '0.5.3', 'Apps'), false)
  assert.equal(changed(m, '0.5.3', { open: { Advanced: true } }).collapsed, true)
})

test('a page outside a release keeps what is open', () => {
  assert.equal(isOpen({ open: { Apps: true }, release: '0.5.3' }, '', 'Apps'), true)
  assert.equal(releaseOf({ querySelector: () => null }), '')
})

const now = Date.parse('2026-12-29T12:00:00Z')
const at = (days: number) => new Date(now - days * 86_400_000).toISOString()

test('an app is new or updated until its version is seen or two weeks pass', () => {
  const began = now - 100 * 86_400_000
  const fresh = { id: 'sales', version: 3, installedAt: at(2), updatedAt: at(2) }
  assert.equal(newsOf(fresh, {}, began, now), 'new')
  assert.equal(newsOf({ ...fresh, version: 4, updatedAt: at(1) }, {}, began, now), 'new')
  assert.equal(newsOf({ ...fresh, version: 4, updatedAt: at(1) }, { sales: 3 }, began, now), 'updated')
  assert.equal(newsOf({ ...fresh, installedAt: at(60) }, {}, began, now), 'updated')
  assert.equal(newsOf(fresh, { sales: 3 }, began, now), undefined)
  assert.equal(newsOf({ ...fresh, installedAt: at(60), updatedAt: at(15) }, {}, began, now), undefined)
})

test('nothing is new of what a person started with, nor of an app without versions', () => {
  assert.equal(newsOf({ id: 'sales', version: 3, installedAt: at(2), updatedAt: at(2) }, {}, now - 2 * 86_400_000, now), undefined)
  assert.equal(newsOf({ id: 'go' }, {}, 0, now), undefined)
})

test('a malformed store reads as nothing seen', () => {
  assert.deepEqual(readSeen(null), {})
  assert.deepEqual(readSeen({ a: 2, b: 'x' }), { a: 2 })
})
