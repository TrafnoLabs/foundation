import assert from 'node:assert/strict'
import { test } from 'node:test'
import * as Y from 'yjs'
import { applyTogether } from './applyTogether.ts'

test('a long history reaches an editor as one change, of the origin it came from', () => {
  const doc = new Y.Doc()
  const updates: Uint8Array[] = []
  doc.on('update', (u: Uint8Array) => updates.push(u))
  for (const c of 'The river was high that spring.') doc.getText('t').insert(doc.getText('t').length, c)
  doc.getText('t').delete(0, 4)

  const reader = new Y.Doc()
  const room = {}
  let drawn = 0
  const sent: unknown[] = []
  reader.getText('t').observe((_, tr) => {
    drawn++
    assert.equal(tr.local, false)
  })
  reader.on('update', (_: Uint8Array, origin: unknown) => sent.push(origin))
  // what somebody writes meanwhile may come before older updates
  applyTogether(reader, [updates.at(-1)!, ...updates.slice(0, -1)], room, assert.fail)
  assert.equal(reader.getText('t').toString(), 'river was high that spring.')
  assert.equal(drawn, 1)
  assert.deepEqual(sent, [room])
})

test('an update that cannot be read does not keep the others out', () => {
  const doc = new Y.Doc()
  doc.getText('t').insert(0, 'kept')
  const reader = new Y.Doc()
  const unreadable: unknown[] = []
  applyTogether(reader, [new Uint8Array([1, 9]), Y.encodeStateAsUpdate(doc)], {}, (err) => unreadable.push(err))
  assert.equal(unreadable.length, 1)
  assert.equal(reader.getText('t').toString(), 'kept')
})
