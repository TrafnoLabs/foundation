// Where a thing on an app's page came from (forge 97c-1). While a page is
// inspected the server gives each node its places as its src, innermost
// first and separated by spaces: <prefab>@<version>:<key path> (no version
// for a draft) and page:<route>. This part is pure.

import type { UiNode } from '../types.ts'

// placesAt are the places of the node at path and of everything around it,
// going outwards, each once
export function placesAt(tree: UiNode, path: string[]): string[] {
  const nodes = [tree]
  for (const key of path) {
    const at = nodes[nodes.length - 1]
    const next = at.children?.find((c) => c.key === key) ?? Object.values(at.slots ?? {}).flat().find((c) => c.key === key)
    if (!next) break
    nodes.push(next)
  }
  const out = nodes.reverse().flatMap((n) => (n.src ?? '').split(' ').filter(Boolean))
  return [...new Set(out)]
}
