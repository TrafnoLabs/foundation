import { test } from 'node:test'
import assert from 'node:assert/strict'
import { tenantRows } from './everywhere.ts'

const account = { tenantId: '1', tenants: [{ id: '2', name: 'Acme' }, { id: '1', name: 'Brightside' }] }
const own = [{ id: 'default', name: 'Default', isDefault: true, position: 0, version: 1 }, { id: 'w1', name: 'Support', position: 1, version: 1 }]

test('the tenants show at once, their workspaces when they have been read', () => {
  const rows = tenantRows(account, own, undefined)
  assert.deepEqual(rows.map((r) => [r.name, r.current, r.workspaces?.map((w) => w.name)]), [
    ['Acme', false, undefined],
    ['Brightside', true, ['Default', 'Support']],
  ])
})

test('the query knows a tenant joined since the page loaded', () => {
  const read = { tenants: [...account.tenants, { id: '3', name: 'Cedar' }].map((t) => ({ ...t, workspaces: [{ id: 'w9', name: `${t.name}'s` }] })) }
  const rows = tenantRows(account, own, read)
  assert.deepEqual(rows.map((r) => r.workspaces?.map((w) => w.name).join()), ["Acme's", 'Default,Support', "Cedar's"])
})

test('a tenant whose workspaces cannot be read still opens at Default', () => {
  assert.deepEqual(tenantRows(account, own, undefined, true)[0].workspaces?.map((w) => w.id), ['default'])
})

test('a personal tenant is marked in both', () => {
  const mine = { tenantId: '1', tenants: [{ id: '1', name: 'Brightside' }, { id: '4', name: 'Books', personal: true }] }
  const read = { tenants: mine.tenants.map((t) => ({ ...t, workspaces: [] })) }
  for (const rows of [tenantRows(mine, own, undefined), tenantRows(mine, own, read)]) assert.deepEqual(rows.map((r) => !!r.personal), [false, true])
})

test('with no accounts there is no tenant to switch to', () => {
  assert.deepEqual(tenantRows(undefined, own, undefined), [])
})
