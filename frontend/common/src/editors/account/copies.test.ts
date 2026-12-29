import { test } from 'node:test'
import assert from 'node:assert/strict'
import { copyState, copyTitle, moving } from './copies.ts'
import type { TenantExport } from '../../services/Tenants.ts'

const copy = (more: Partial<TenantExport> = {}): TenantExport => ({ id: '1', tenantId: '10', tenant: 'Books', state: 'waiting', askedAt: '2026-12-29T00:00:00Z', ...more })

test('a copy says whose things it holds and how it stands', () => {
  assert.equal(copyTitle(copy()), 'Everything in Books')
  assert.equal(copyTitle(copy({ mine: true, tenant: undefined })), 'What you made in a tenant')
  assert.equal(copyState(copy({ state: 'running', step: 'Records' })), 'Being made: Records')
  assert.equal(copyState(copy({ state: 'failed' })), 'It could not be made. Ask for it again.')
  assert.deepEqual((['waiting', 'running', 'ready', 'failed'] as const).map((state) => moving(copy({ state }))), [true, true, false, false])
})
