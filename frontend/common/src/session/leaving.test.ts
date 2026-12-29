import assert from 'node:assert/strict'
import { test } from 'node:test'
import { inTheWay, settled } from './leaving.ts'

const tenant = { id: '1', name: 'Bakery', people: 0 }

test('an account goes once everything is settled', () => {
  assert.equal(settled({ tenants: [] }, []), true)
  assert.equal(settled({ lastAdmin: true, tenants: [] }, []), false)
  assert.equal(settled({ tenants: [tenant] }, []), false)
  assert.equal(settled({ tenants: [tenant] }, ['1']), true)
  assert.equal(settled({ tenants: [{ ...tenant, paid: true }] }, ['1']), false)
  assert.match(inTheWay({ ...tenant, stays: true, paid: true }) ?? '', /cannot be deleted/)
  assert.match(inTheWay({ ...tenant, stays: true, personal: true }) ?? '', /Others are in Bakery/)
})
