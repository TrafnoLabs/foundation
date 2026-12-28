import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { AppSubscription } from '../../services/AppCatalog.ts'
import { discountable, offLine, soldOf, subscribersOf, unitsLine } from './subscribers.ts'

const sub = (over: Partial<AppSubscription>): AppSubscription => ({
  subscription: 's', customer: 'Harbor', customerId: 'harbor', item: 'Shop', itemId: 'shop', app: 'shopbundle', tenantId: '10', status: 'active',
  paid: { with: 'Shop', standing: 'paid', ends: false }, quantity: 1, extra: false, people: 3, rate: '39.00', interval: 'month', monthly: 3900,
  discount: '', discountName: '', discountOff: 0, discountUntil: '', ...over,
})
const stopped = { with: 'Shop', standing: 'stopped' as const, ends: false }

test('subscribers are counted by tenant, with their extra people and what they pay', () => {
  const subscriptions = [
    sub({ subscription: 'a' }),
    sub({ subscription: 'b', item: 'Extra person', itemId: 'more', extra: true, quantity: 2, people: 0, monthly: 6200 }),
    sub({ subscription: 'c', tenantId: '11', customer: 'Mill', customerId: 'mill', status: 'trialing', monthly: 0 }),
    sub({ subscription: 'd', tenantId: '', customer: 'New Co', customerId: 'new' }),
    sub({ subscription: 'e', tenantId: '12', customer: 'Gone', status: 'canceled', paid: stopped, monthly: 0 }),
    sub({ subscription: 'f', tenantId: '13', status: 'incomplete', paid: { with: 'Shop', ends: false }, monthly: 0 }),
  ]
  const all = subscribersOf({ subscriptions, named: [{ tenantId: '10', app: 'x', name: 'X', named: 2, limit: 5 }] }, (id) => ({ 10: 'Harbor HQ', 11: 'Mill', 12: 'Gone' })[id])
  assert.deepEqual(all.map((s) => [s.name, s.extraPeople, s.monthly, s.paying, s.trying]), [
    ['Harbor HQ', 2, 10100, true, false],
    ['New Co', 0, 3900, true, false],
    ['Mill', 0, 0, false, true],
    ['Gone', 0, 0, false, false],
  ])
  assert.equal(all[0]!.named.length, 1)
  assert.deepEqual(soldOf(subscriptions).map((s) => [s.name, s.subscribers, s.units, s.monthly]), [
    ['Shop', 3, 3, 7800],
    ['Extra person', 1, 2, 6200],
  ])
  assert.equal(unitsLine(subscriptions[1]!), '2 more people')
})

test('only monthly subscriptions that go on take a discount, and only for what it is for', () => {
  assert.equal(discountable(sub({})), true)
  assert.equal(discountable(sub({ interval: 'year' })), false)
  assert.equal(discountable(sub({ status: 'canceled' })), false)
  assert.equal(discountable(sub({}), { items: ['ideas'] }), false)
  assert.equal(discountable(sub({}), { items: [] }), true)
  assert.equal(offLine({ percent: 100, months: 1 }), 'Free for 1 month')
})
