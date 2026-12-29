import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { CopyLook } from '../services/CopyTo.ts'
import { placeFirst, ready, targetFirst, thingOf } from './thing.ts'

test('what a page shows is copied when it is of a kind that is', () => {
  assert.deepEqual(thingOf('record_docsPage.123'), { kind: 'page', id: '123' })
  assert.deepEqual(thingOf('record_calEvent.a-b'), { kind: 'event', id: 'a-b' })
  for (const o of [undefined, 'record_tasksProject.1', 'app_docsapp.home', 'record_constructor.1', 'record_idea.']) assert.equal(thingOf(o), undefined)
})

test('what is the only choice is chosen', () => {
  const look: CopyLook = { kind: 'task', title: 'x', goes: [], stays: [], where: 'Project', tenants: [
    { id: '1', name: 'A', problem: 'Tasks is not installed there.', places: [] },
    { id: '2', name: 'B', places: [{ id: 'p', name: 'P' }] },
  ] }
  assert.equal(targetFirst(look), '2')
  assert.equal(placeFirst(look.tenants[1]), 'p')
  assert.ok(ready(look, look.tenants[1], 'p'))
  assert.ok(!ready(look, look.tenants[1], ''))
  assert.ok(!ready(look, look.tenants[0], 'p'))
  assert.ok(ready({ ...look, where: undefined }, { id: '3', name: 'C', places: [] }, ''))
  assert.equal(targetFirst({ ...look, tenants: [look.tenants[1], look.tenants[1]] }), '')
})
