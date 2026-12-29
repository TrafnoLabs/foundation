// node --test src/**/*.test.ts (yarn test in frontend/common)
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { kindChronicleActive, withSwitch, type WorkspaceContext } from '../workspace/context.ts'
import { Switches } from './switches.ts'

interface Table {
  entries: { id: string; parent?: string; scope?: string; tenant?: number }[]
  cases: { name: string; switches: Record<string, boolean>; off: string[] }[]
}
const table = JSON.parse(readFileSync(new URL('../../../../backend/features/chronicle/testdata/switches.json', import.meta.url), 'utf8')) as Table
const entries = table.entries.filter((e) => e.tenant !== 9).map((e) => ({ id: e.id, parentId: e.parent, scope: e.scope }))

test('the nearest switch decides, as on the server', () => {
  for (const c of table.cases) {
    const s = new Switches(entries, c.switches)
    assert.deepEqual(entries.filter((e) => !s.isOn(e.id)).map((e) => e.id), c.off, c.name)
  }
})

// Ticks one after the other, as the Context view makes them
function ticks(...steps: [string, boolean][]) {
  let ctx: WorkspaceContext = {}
  for (const [id, on] of steps) ctx = withSwitch(ctx, new Switches(entries, ctx[kindChronicleActive]).change(id, on))
  return { ctx, s: new Switches(entries, ctx[kindChronicleActive]) }
}

test('a tick covers what is under it and forgets the switches there', () => {
  const some = ticks(['1', false], ['3', true])
  assert.deepEqual(some.ctx, { chronicleActive: { '1': false, '3': true } })
  assert.ok(some.s.isMixed('1') && some.s.isMixed('2') && !some.s.isMixed('3'))
  assert.deepEqual(ticks(['1', false], ['3', true], ['1', true]).ctx, {})
  assert.deepEqual(ticks(['1', false], ['3', true], ['2', false]).ctx, { chronicleActive: { '1': false } })
})

test('a story bible is ticked whole, and one of it on again', () => {
  const { ctx, s } = ticks(['11', false], ['project:novel', false], ['10', true])
  assert.deepEqual(ctx, { chronicleActive: { 'project:novel': false, '10': true } })
  assert.ok(s.isOn('11') && !s.isOn('12') && s.isOn('13') && s.isMixed('project:novel'))
})

test('a novel nobody chose is used when it is named, and then on, off and back', () => {
  const novels = new Set(['project:novel'])
  let ctx: WorkspaceContext = {}
  const now = () => new Switches(entries, ctx[kindChronicleActive], novels)
  const click = (id: string) => (ctx = withSwitch(ctx, now().next(id)))
  assert.ok(now().whenNamed('project:novel') && now().whenNamed('11') && !now().isOn('11') && now().isOn('13') && now().isOn('1'))
  assert.ok(!now().isMixed('project:novel'))
  click('project:novel')
  assert.deepEqual(ctx, { chronicleActive: { 'project:novel': true } })
  assert.ok(now().isOn('11') && !now().whenNamed('11'))
  click('project:novel')
  assert.deepEqual(ctx, { chronicleActive: { 'project:novel': false } })
  assert.ok(!now().isOn('11') && !now().whenNamed('11'))
  click('project:novel')
  assert.deepEqual(ctx, {})
  // somebody of it alone, and forgotten again
  click('12')
  assert.deepEqual(ctx, { chronicleActive: { '12': true } })
  assert.ok(now().isOn('12') && now().isMixed('project:novel') && now().whenNamed('11'))
  click('12')
  assert.deepEqual(ctx, {})
})

test('a book that is no novel goes on and off, and keeps what was set', () => {
  assert.deepEqual(ticks(['project:other', false]).ctx, { chronicleActive: { 'project:other': false } })
  assert.deepEqual(ticks(['project:other', false], ['project:other', true]).ctx, { chronicleActive: { 'project:other': true } })
})
