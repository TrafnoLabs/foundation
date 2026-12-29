import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { PersonalPlan } from '../../services/AppCatalog.ts'
import { answered, cost, leaving, mayPay, standing } from './payText.ts'

const plan = (more: Partial<PersonalPlan> = {}): PersonalPlan => ({ tenantId: '10', covered: false, by: '', offers: false, people: [], answer: '', pays: 1, finishing: false, held: false, ...more })
const sub = { until: '2027-02-01', ends: false, unneeded: false, unpaid: false, people: 1, rate: '5.00', interval: 'month' }
const payer = { userId: '2', name: 'Bea', pays: true, ends: false }
const says = (more: Partial<PersonalPlan>) => standing(plan(more), 'usd', (at) => at)

test('a price is for all it pays for', () => {
  assert.equal(cost({ rate: '5.00', interval: 'month' }, 1, 'usd'), '$5.00 a month')
  assert.equal(cost({ rate: '50.00', interval: 'year' }, 3, 'usd'), '$150.00 a year for 3 people')
})

test('it says who pays, and until when', () => {
  assert.match(says({}), /^Nobody pays/)
  assert.equal(says({ covered: true }), 'You pay nothing now.')
  assert.equal(says({ by: 'self', subscription: { ...sub, people: 2 } }), 'You pay $10.00 a month for 2 people. The next bill is on 2027-02-01.')
  assert.equal(says({ by: 'self', subscription: { ...sub, ends: true } }), 'Your subscription ends on 2027-02-01.')
  assert.match(says({ by: 'self', subscription: { ...sub, ends: true, unneeded: true } }), /goes on by itself/)
  assert.match(says({ by: 'self', payer, answer: 'yes', subscription: { ...sub, ends: true } }), /Bea pays for you from then on/)
  assert.match(says({ by: 'self', subscription: { ...sub, unpaid: true } }), /not paid/)
  assert.equal(says({ by: 'other', payer }), 'Bea pays for you.')
  assert.match(says({ by: 'other', payer: { ...payer, ends: true, until: '2027-02-01' } }), /until 2027-02-01\. After that/)
  assert.match(says({ by: 'waits', payer }), /once they pay/)
  assert.match(says({ by: 'elsewhere' }), /covered elsewhere/)
})

test('it says until when everything works, and what comes after', () => {
  assert.match(says({ covered: true, freeUntil: '2027-04-01' }), /^Nobody pays for you\. Everything works until 2027-04-01\./)
  assert.match(says({ freeUntil: '2027-04-01', held: true }), /read and export.*, but not change it/)
  assert.equal(says({ by: 'other', payer }), 'Bea pays for you.')
  assert.match(leaving(plan({ held: true, goes: '2028-04-01' }), (at) => at), /deleted on 2028-04-01/)
  assert.equal(leaving(plan(), (at) => at), '')
})

test('who offers is told what each costs, never why', () => {
  const p = { userId: '3', name: 'Cal', billed: false }
  assert.equal(answered({ ...p, answer: 'yes' }, true), 'said yes, and costs you nothing now')
  assert.equal(answered({ ...p, answer: 'yes', billed: true }, true), 'on your bill')
  assert.equal(answered({ ...p, answer: '' }, true), 'has not answered yet')
})

test('prices are shown to whom nobody pays for', () => {
  assert.equal(mayPay(plan()), true)
  assert.equal(mayPay(plan({ by: 'elsewhere', pays: 0 })), false)
  assert.equal(mayPay(plan({ by: 'elsewhere', offers: true })), true, 'for the others')
  assert.equal(mayPay(plan({ by: 'waits' })), false)
  assert.equal(mayPay(plan({ by: 'self', subscription: sub })), false)
  assert.equal(mayPay(plan({ finishing: true })), false)
})
