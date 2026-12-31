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

// Forge 099-146: an amount typed as 12000 is kept as 12000.00, which a form
// took for a change made in another window.
test('a saved amount is not a conflict', () => {
  for (const [typed, kept] of [['12000', '12000.00'], ['12000.5', '12000.50'], ['0', '0.00'], ['-7.', '-7.00'], ['007', '7.00'], ['100', '100'], [{ amount: '5', currency: 'EUR' }, { amount: '5.00', currency: 'EUR' }]]) {
    const before = { _seq: 1, budget: null }
    assert.deepEqual(follow(edit({}, before, 'budget', typed), before, { _seq: 2, budget: kept }, () => 'Maya'), {}, JSON.stringify(typed))
  }
})

test("somebody else's amount is one", () => {
  for (const [typed, kept] of [['12000', '1200.00'], ['100', '1.00'], ['5', '5.01'], [{ amount: '5', currency: 'EUR' }, { amount: '5.00', currency: 'USD' }]]) {
    const before = { _seq: 1, budget: null }
    assert.ok(follow(edit({}, before, 'budget', typed), before, { _seq: 2, budget: kept }, () => 'Jonas').budget.conflict, JSON.stringify(typed))
  }
})
