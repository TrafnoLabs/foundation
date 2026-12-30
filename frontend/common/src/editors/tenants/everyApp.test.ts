import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { TenantApp, UpdateClash, UpdatePick } from '../../services/AppCatalog.ts'
import { changeEvery, installable, upgradable, type EveryRun } from './everyApp.ts'

const app = (id: string, over: Partial<TenantApp> = {}): TenantApp => ({
  app: id, name: id.toUpperCase(), description: '', kind: 'app', state: 'installed', offered: true, offeredAll: false, contains: [], included: false, installs: [], neededBy: [],
  update: true, version: 1, grants: 0, byHand: true, ...over,
})
const refusal = (status: number, message: string, errorCode?: string) => Object.assign(new Error(message), { status, errorCode })
const ids = (apps: TenantApp[]) => apps.map((a) => a.app)

// A catalog that notes what it is asked for
function fake(answers: Record<string, () => string[]> = {}, clashes: UpdateClash[] = []) {
  const asked: string[] = []
  const picks: UpdatePick[] = []
  const answer = (id: string) => answers[id]?.() ?? [id]
  return {
    asked,
    picks,
    install: async (id: string) => (asked.push(id), { installed: answer(id) }),
    update: async (id: string, _tenant: string, o: { picks?: UpdatePick[] } = {}) => {
      asked.push(id)
      if (o.picks) picks.push(...o.picks)
      return { installed: o.picks ? [id] : answer(id) }
    },
    reviewUpdate: async (id: string) => ({ apps: [{ app: id, name: id, yours: [], new: [], clashes }] }),
  }
}

test('everything offered is installed, and nothing else', () => {
  const available = { state: 'available', update: false } as const
  assert.deepEqual(ids(installable([app('crm', available), app('own', { ...available, kind: 'tenant' }), app('shop', { ...available, state: 'notOffered', offered: false }), app('mail', { update: false }), app('bundle', { ...available, kind: 'bundle' })])), ['crm', 'bundle'])
})

test('an application is upgraded after those it needs', () => {
  const apps = [app('bundle', { kind: 'bundle' }), app('crm', { neededBy: ['BUNDLE', 'SALES'] }), app('mail', { neededBy: ['CRM', 'BUNDLE'] }), app('sales'), app('docs', { update: false, neededBy: ['BUNDLE'] })]
  assert.deepEqual(ids(upgradable(apps)), ['mail', 'crm', 'bundle', 'sales'])
  // two that need each other still both come
  assert.deepEqual(ids(upgradable([app('a', { neededBy: ['B'] }), app('b', { neededBy: ['A'] })])), ['a', 'b'])
})

test('what came with a bundle is not installed again', async () => {
  const catalog = fake({ bundle: () => ['crm', 'mail', 'bundle'] })
  const run = await changeEvery('install', '10', [app('bundle'), app('crm'), app('docs')], { tell: () => {}, catalog })
  assert.deepEqual(catalog.asked, ['bundle', 'docs'])
  assert.deepEqual([run.done.length, run.failed.length, run.left], [3, 0, 0])
})

test('where both changed one thing the tenant’s stays, and is named', async () => {
  const clash = { app: 'crm', type: 'prefab', id: 'p', path: '/title', part: 'Contact page', what: 'the title', before: '', yours: 'Clients', theirs: 'People' }
  const catalog = fake({ crm: () => { throw refusal(409, 'choose', 'update_clashes') } }, [clash])
  const told: EveryRun[] = []
  const run = await changeEvery('upgrade', '10', [app('crm'), app('mail')], { tell: (r) => told.push(r), catalog })
  assert.deepEqual(catalog.picks, [{ app: 'crm', type: 'prefab', id: 'p', path: '/title', yours: true }])
  assert.deepEqual(run.kept, [{ app: 'crm', name: 'CRM', what: ['Contact page: the title'] }])
  assert.deepEqual(told.map((r) => [r.now, r.at]), [['CRM', 0], ['MAIL', 1], [undefined, 2]])
})

test('one that fails does not hold the others up; no server does', async () => {
  let catalog = fake({ crm: () => { throw refusal(409, 'it broke') } })
  let run = await changeEvery('upgrade', '10', [app('crm'), app('mail')], { tell: () => {}, catalog })
  assert.deepEqual(run.failed, [{ app: 'crm', name: 'CRM', why: 'it broke' }])
  assert.deepEqual([run.done, run.left], [['MAIL'], 0])
  catalog = fake({ crm: () => { throw refusal(0, 'no answer') } })
  run = await changeEvery('upgrade', '10', [app('crm'), app('mail'), app('docs')], { tell: () => {}, catalog })
  assert.deepEqual([catalog.asked, run.failed.length, run.left], [['crm'], 1, 2])
})

test('stopping leaves the rest, and one another’s turn upgraded is not upgraded again', async () => {
  const catalog = fake()
  const run = await changeEvery('upgrade', '10', [app('crm'), app('mail'), app('docs')], { tell: () => {}, catalog, needed: (id) => id !== 'crm', stop: () => catalog.asked.length > 0 })
  assert.deepEqual([catalog.asked, run.done, run.left], [['mail'], ['CRM', 'MAIL'], 1])
})
