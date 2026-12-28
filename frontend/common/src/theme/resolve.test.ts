import assert from 'node:assert/strict'
import { test } from 'node:test'
import { choiceIn, choiceOf, defaultChoice, resolveThemes } from './resolve.ts'

const app = [{ id: 'light', tokens: { mode: 'light' as const } }, { id: 'dark', tokens: { mode: 'dark' as const } }, { id: 'morgan', tokens: { mode: 'light' as const } }, { id: 'night', tokens: { mode: 'dark' as const } }]
const surfaces = [{ id: 'light' }, { id: 'dark' }, { id: 'morgan' }]
const have = { app, layout: surfaces, flow: surfaces }
const ids = (choice: Partial<typeof defaultChoice>, system: 'light' | 'dark' = 'light') => {
  const r = resolveThemes({ ...defaultChoice, ...choice }, have, system)
  return [r.app.id, r.layout.id, r.flow.id]
}

test('system follows the computer, and the surfaces follow the app', () => {
  assert.deepEqual(ids({}), ['light', 'light', 'light'])
  assert.deepEqual(ids({}, 'dark'), ['dark', 'dark', 'dark'])
  assert.deepEqual(ids({ app: 'morgan' }, 'dark'), ['morgan', 'morgan', 'morgan'])
})

test('each surface is chosen by itself', () => {
  assert.deepEqual(ids({ app: 'morgan', layout: 'dark', flow: 'light' }), ['morgan', 'dark', 'light'])
})

test('a theme without surfaces of its own takes its mode’s', () => {
  assert.deepEqual(ids({ app: 'night' }), ['night', 'dark', 'dark'])
})

test('an unknown theme is the default', () => {
  assert.deepEqual(ids({ app: 'custom:9' }, 'dark'), ['dark', 'dark', 'dark'])
  assert.deepEqual(ids({ app: 'morgan', layout: 'custom:9' }), ['morgan', 'morgan', 'morgan'])
})

test('any setting is a choice', () => {
  assert.deepEqual(choiceOf(undefined), defaultChoice)
  assert.deepEqual(choiceOf({ app: 7, layout: '', flow: 'dark' }), { ...defaultChoice, flow: 'dark' })
})

test('a workspace’s own themes win over the person’s, field by field', () => {
  const mine = { app: 'dark', layout: 'light', flow: 'match' }
  assert.deepEqual(choiceIn(mine, undefined), mine)
  assert.deepEqual(choiceIn(mine, { app: 'morgan' }), { ...mine, app: 'morgan' })
  assert.deepEqual(choiceIn(undefined, { app: 'system', flow: 'dark' }), { ...defaultChoice, flow: 'dark' })
})
