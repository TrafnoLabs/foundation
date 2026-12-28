// node --test src/**/*.test.ts (yarn test in frontend/common)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { retiredKinds, withoutKinds } from './retired.ts'
import { tabsOf, type LayoutNode } from '../workspace/layout.ts'

const tab = (kind: string, tenant?: string): LayoutNode => ({ type: 'tab', id: `${kind}:x`, component: kind, config: { object: { kind, id: 'x', tenant } } })
const row = (...tabs: LayoutNode[]): LayoutNode => ({ type: 'row', children: [{ type: 'tabset', selected: 0, children: tabs }] })

test('a retired app’s saved tabs are left out, the others stay', () => {
  const out = withoutKinds(row(tab('app:hello:tasks'), tab('app:tasks:main'), tab('app:hello:main')), retiredKinds([]))
  assert.deepEqual(tabsOf(out).map((t) => t.component), ['app:tasks:main'])
})

test('a layout of nothing else still has somewhere to open an editor', () => {
  const out = withoutKinds(row(tab('app:hello:main')), retiredKinds([]))
  assert.equal(out.children?.[0].type, 'tabset')
  assert.deepEqual(tabsOf(out), [])
})

test('an app of the tenant’s own with the same id keeps its tabs, and so does another tenant’s', () => {
  const own = row(tab('app:hello:main'))
  assert.equal(withoutKinds(own, retiredKinds([{ id: 'app:hello:main' }])), own)
  const other = row(tab('app:hello:main', '7'))
  assert.equal(withoutKinds(other, retiredKinds([])), other)
})
