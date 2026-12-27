import assert from 'node:assert/strict'
import { test } from 'node:test'
import * as Y from 'yjs'
import { answerFor } from './answer.ts'

const empty = new Uint8Array([0])

function written() {
  const doc = new Y.Doc()
  const updates: Uint8Array[] = []
  doc.on('update', (u: Uint8Array) => updates.push(u))
  doc.getText('t').insert(0, 'The river was high.')
  doc.getText('t').delete(0, 4)
  return { doc, updates }
}

test('a browser with nothing, or only what the room gave it, answers with nothing', () => {
  assert.deepEqual([...answerFor(new Y.Doc(), empty, [])], [0, 0])
  const { doc, updates } = written()
  const reader = new Y.Doc()
  for (const u of updates) Y.applyUpdate(reader, u)
  assert.deepEqual([...answerFor(reader, empty, updates)], [0, 0])
  // the room keeps a long log as one update
  assert.deepEqual([...answerFor(reader, empty, [Y.encodeStateAsUpdate(doc)])], [0, 0])
})

test('what was written, or taken out, while the connection was down goes to the room', () => {
  const { doc, updates } = written()
  const known = [...updates]
  doc.getText('t').delete(0, 5)
  const room = new Y.Doc()
  for (const u of [...known, answerFor(doc, empty, known)]) Y.applyUpdate(room, u)
  assert.equal(room.getText('t').toString(), doc.getText('t').toString())
  doc.getText('t').insert(0, 'Low now: ')
  Y.applyUpdate(room, answerFor(doc, empty, known))
  assert.equal(room.getText('t').toString(), doc.getText('t').toString())
})
