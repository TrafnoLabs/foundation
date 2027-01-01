// The entries beneath another, as the tree its editor shows (forge 099-181).

export interface Node {
  id: string
  parentId?: string
}

// The entries under root by their parent's id, in the order given, leaving out
// those that lead back to themselves
export function beneath<T extends Node>(entries: readonly T[], root: string): Map<string, T[]> {
  const byParent = new Map<string, T[]>()
  for (const e of entries) if (e.parentId) byParent.set(e.parentId, [...(byParent.get(e.parentId) ?? []), e])
  const out = new Map<string, T[]>()
  const seen = new Set([root])
  const todo = [root]
  for (let id = todo.pop(); id !== undefined; id = todo.pop()) {
    const kids = (byParent.get(id) ?? []).filter((e) => !seen.has(e.id))
    if (kids.length) out.set(id, kids)
    for (const k of kids) {
      seen.add(k.id)
      todo.push(k.id)
    }
  }
  return out
}

// The entries kept, with every one they are under
export function withParents(tree: ReadonlyMap<string, readonly Node[]>, kept: ReadonlySet<string>): Set<string> {
  const parent = new Map([...tree].flatMap(([id, kids]) => kids.map((k) => [k.id, id] as const)))
  const out = new Set<string>()
  for (const id of kept) for (let at: string | undefined = id; at !== undefined && !out.has(at); at = parent.get(at)) out.add(at)
  return out
}
