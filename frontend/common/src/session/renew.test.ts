import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Account } from '../services/Identity.ts'
import type { SessionState } from './session.ts'
import { renew } from './renew.ts'

const account = { tenantId: '1', user: { id: '7' } } as Account

async function run(now: SessionState, read: SessionState = { status: 'signedOut' }) {
  const did: string[] = []
  const ok = await renew(
    now,
    async () => (did.push('load'), read),
    async () => (did.push('rotate'), true),
  )
  return [ok, ...did]
}

test('a session whose person is known is renewed', async () => {
  assert.deepEqual(await run({ status: 'signedIn', account }), [true, 'rotate'])
})

test('one whose person is not known yet is read whole', async () => {
  assert.deepEqual(await run({ status: 'loading' }, { status: 'signedIn', account }), [true, 'load'])
  assert.deepEqual(await run({ status: 'signedIn' }, { status: 'signedIn', account }), [true, 'load'])
})

test('without a session the request is not sent again', async () => {
  assert.deepEqual(await run({ status: 'loading' }), [false, 'load'])
  assert.deepEqual(await run({ status: 'signedOut' }), [false, 'load'])
})

test('single-user mode has nothing to renew', async () => {
  assert.deepEqual(await run({ status: 'singleUser' }), [false])
})
