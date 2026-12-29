// Which Chronicles a workspace's AI may use (forge 16e): an entry's own
// switch, else that of its nearest parent with one, else its story bible's,
// else on. The server decides it the same way (chronicle.OffIn), on the same
// cases (backend/features/chronicle/testdata/switches.json): change them
// together. Links between entries carry nothing. Kept free of React and the
// services so `node --test` runs its tests.
import type { Entry } from '../services/Chronicle.ts'
import type { Switch } from '../workspace/context.ts'

type Placed = Pick<Entry, 'id' | 'parentId' | 'scope'>

export const isProject = (scope?: string) => !!scope?.startsWith('project:')

// The entries by their places, and what is switched
export class Switches {
  private readonly byId: Map<string, Placed>
  private readonly children = new Map<string, string[]>()
  private readonly entries: readonly Placed[]
  private readonly said: Record<string, boolean>

  constructor(entries: readonly Placed[], said: Record<string, boolean> = {}) {
    this.entries = entries
    this.said = said
    this.byId = new Map(entries.map((e) => [e.id, e]))
    for (const e of entries) {
      if (!e.parentId) continue
      const kids = this.children.get(e.parentId)
      if (kids) kids.push(e.id)
      else this.children.set(e.parentId, [e.id])
    }
  }

  // What an entry is under, nearest first: its parents, then its story bible
  private above(id: string): string[] {
    const out: string[] = []
    for (let at = this.byId.get(id)?.parentId; at && at !== id && !out.includes(at); at = this.byId.get(at)?.parentId) out.push(at)
    const scope = this.byId.get(id)?.scope
    return isProject(scope) ? [...out, scope as string] : out
  }

  // What is under an entry or a story bible
  beneath(id: string): string[] {
    if (isProject(id)) return this.entries.filter((e) => e.scope === id).map((e) => e.id)
    const out = new Set<string>()
    const next = [...(this.children.get(id) ?? [])]
    for (let at = next.pop(); at !== undefined; at = next.pop()) {
      if (at === id || out.has(at)) continue
      out.add(at)
      next.push(...(this.children.get(at) ?? []))
    }
    return [...out]
  }

  isOn(id: string): boolean {
    const from = [id, ...this.above(id)].find((x) => this.said[x] !== undefined)
    return from === undefined ? true : this.said[from]
  }

  // Something beneath differs from it
  isMixed(id: string): boolean {
    const on = this.isOn(id)
    return this.beneath(id).some((x) => this.isOn(x) !== on)
  }

  // What setting it does: everything under it follows
  change(id: string, on: boolean): Switch {
    return { id, on, above: this.above(id), beneath: this.beneath(id) }
  }
}
