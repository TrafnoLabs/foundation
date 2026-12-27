// The editor kinds of applications Axiom no longer has (forge 099-086): a
// workspace saved before the upgrade may still hold their tabs, which are
// closed rather than shown as an app that is not installed. The server
// hides what the apps left in the tenant (backend apps/retired).
// Kept free of React and the services so `node --test` runs its tests.

import { prune, rowToShow, tabsOf, type LayoutNode } from '../workspace/layout.ts'

const RETIRED = ['app:hello:main', 'app:hello:item', 'app:hello:tasks']

// The retired kinds the tenant has none of its own by: an application
// somebody made may have the same id
export function retiredKinds(installed: readonly { id: string }[]): string[] {
  return RETIRED.filter((id) => !installed.some((k) => k.id === id))
}

// row without the tabs of kinds, but for those of another tenant's app
export function withoutKinds(row: LayoutNode, kinds: readonly string[]): LayoutNode {
  const gone = (t: LayoutNode) => kinds.includes(t.component ?? '') && !(t.config as { object?: { tenant?: string } } | undefined)?.object?.tenant
  return tabsOf(row).some(gone) ? rowToShow(prune(row, (t) => !gone(t))) : row
}
