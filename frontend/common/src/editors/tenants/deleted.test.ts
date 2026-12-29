import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { TenantRemoval } from '../../services/Tenants.ts'
import { deletedText, isDue, sameName } from './deleted.ts'

const now = new Date('2027-03-01T00:00:00Z')
const r = (more: Partial<TenantRemoval>): TenantRemoval => ({ tenantId: '9', state: 'closed', deletedAt: '2027-01-01T00:00:00Z', removeAt: '2027-03-02T00:00:00Z', ...more })

test('a deleted tenant is due once its time passed and nobody ordered it yet', () => {
  assert.equal(isDue(r({}), now), false)
  assert.equal(isDue(r({ removeAt: '2027-03-01T00:00:00Z' }), now), true)
  assert.equal(isDue(r({ removeAt: undefined }), now), true)
  assert.equal(isDue(r({ removeAt: undefined, ordered: true }), now), false)
  assert.equal(isDue(r({ state: 'done', removeAt: undefined }), now), false)
})

test('the entry says what waits for somebody first', () => {
  assert.equal(deletedText([r({}), r({ removeAt: undefined }), r({ state: 'running' }), r({ state: 'running', problem: 'x' })], now), '1 not removed yet, 1 waits to be removed, 1 being removed, 1 kept for now')
  assert.equal(deletedText([r({ removeAt: undefined }), r({ removeAt: undefined })], now), '2 wait to be removed')
  assert.equal(deletedText([r({ state: 'done' })], now), '1 removed')
})

test('a name is typed as it is read, however it is spaced', () => {
  assert.equal(sameName(' bright  bakery ', 'Bright Bakery'), true)
  assert.equal(sameName('Bright', 'Bright Bakery'), false)
  assert.equal(sameName('', ''), false)
})
