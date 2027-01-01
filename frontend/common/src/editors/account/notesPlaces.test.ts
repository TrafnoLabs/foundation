import assert from 'node:assert/strict'
import test from 'node:test'
import type { Entry } from '../../services/Chronicle.ts'
import { placesFor } from './notesPlaces.ts'

const entry = (id: string, more: Partial<Entry> = {}) => ({ id, title: id, ownerId: 'me', status: 'active', ...more }) as Entry

test('offers what is the person’s own, and what the program had before', () => {
  const entries = [entry('b'), entry('a'), entry('theirs', { ownerId: 'you' }), entry('shared', { shared: 'tenant' }), entry('story', { scope: 'project:1' }), entry('under', { parentId: 'a' }), entry('waits', { status: 'proposed' })]
  const volumes = [{ id: '1', name: 'Plans', path: 'Plans', writes: true }, { id: '2', name: 'Help', path: 'managed/help', global: true }, { id: '3', name: 'Mirror', path: 'Mirror' }]
  const first = placesFor('Claude’s notes', 'me', entries, volumes)
  assert.deepEqual(first.chronicles.map((e) => e.id), ['a', 'b'])
  assert.deepEqual(first.libraries.map((v) => v.id), ['1'])
  assert.deepEqual([first.chronicle, first.library], ['', ''])
  const again = placesFor('Claude’s notes', 'me', [...entries, entry('n', { title: 'Claude’s notes' })], [...volumes, { id: '4', name: 'Claude’s notes', path: 'Claude’s notes', writes: true }])
  assert.deepEqual([again.chronicle, again.library], ['n', '4'])
})
