import assert from 'node:assert/strict'
import { test } from 'node:test'
import { leaveArrival, takeArrival } from './arrival.ts'

function storage() {
  const m = new Map<string, string>()
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k), size: () => m.size }
}

test('a link left for a tenant is taken there, once', () => {
  const s = storage()
  leaveArrival(s, { tenant: '5', link: 'workbench:taskItem/t1', read: 'n1' })
  assert.deepEqual(takeArrival(s, '5'), { tenant: '5', link: 'workbench:taskItem/t1', read: 'n1' })
  assert.equal(takeArrival(s, '5'), undefined)
})

test('a link left for another tenant is dropped', () => {
  const s = storage()
  leaveArrival(s, { tenant: '5', link: 'workbench:taskItem/t1' })
  assert.equal(takeArrival(s, '1'), undefined)
  assert.equal(s.size(), 0)
})
