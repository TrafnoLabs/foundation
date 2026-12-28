import assert from 'node:assert/strict'
import { test } from 'node:test'
import { edit, follow } from './formMerge.ts'

// Forge 099-098: a form that attached a file took its own save for somebody
// else's change, because the server gives the file's keys in another order.
test('a saved file is not a conflict', () => {
  const before = { _seq: 1, attachments: null }
  const mine = edit({}, before, 'attachments', [{ id: '7', name: 'plan.pdf', size: 3, contentType: 'application/pdf' }])
  const saved = { _seq: 2, _updatedBy: '1', attachments: [{ contentType: 'application/pdf', id: '7', name: 'plan.pdf', size: 3 }] }
  assert.deepEqual(follow(mine, before, saved, () => 'Maya'), {})
})

test("somebody else's file is one", () => {
  const before = { _seq: 1, attachments: null }
  const mine = edit({}, before, 'attachments', [{ id: '7', name: 'plan.pdf' }])
  const theirs = [{ name: 'other.pdf', id: '8' }]
  assert.deepEqual(follow(mine, before, { _seq: 2, attachments: theirs }, () => 'Jonas').attachments.conflict, { value: theirs, by: 'Jonas' })
})
