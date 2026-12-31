// What the graph canvas works out of its props and React Flow's events,
// apart from drawing (forge 50c-2).

// A way into or out of a node. An app names one by its id alone, or gives
// it a label, drawn beside it, and a state's colour.
export interface Port {
  id: string
  label?: string
  tone?: string
}

export interface Ports {
  in: Port[]
  out: Port[]
}

const port = (p: string | Port): Port => (typeof p === 'string' ? { id: p } : p)

// A node's ways in and out: one of each when it names none
export function portsOf(given?: { in?: (string | Port)[]; out?: (string | Port)[] }): Ports {
  if (!given) return { in: [{ id: 'in' }], out: [{ id: 'out' }] }
  return { in: (given.in ?? []).map(port), out: (given.out ?? []).map(port) }
}

// A line drawn from a way out and let go over nothing: where, or nothing
// when it reached a node, or was drawn backwards from a way in
export function addAt(
  c: { fromNode?: { id: string } | null; fromHandle?: { id?: string | null; type: string } | null; toNode?: unknown; isValid?: boolean | null },
  e: { clientX?: number; clientY?: number; changedTouches?: ArrayLike<{ clientX: number; clientY: number }> },
): { source: string; sourceHandle?: string; point: { x: number; y: number } } | undefined {
  if (c.isValid || c.toNode || !c.fromNode || c.fromHandle?.type !== 'source') return undefined
  const at = e.changedTouches?.[0] ?? e
  if (at.clientX === undefined || at.clientY === undefined) return undefined
  return { source: c.fromNode.id, sourceHandle: c.fromHandle.id ?? undefined, point: { x: at.clientX, y: at.clientY } }
}

// The selection as the page is told of it, in one order, so the same nodes
// are the same selection however they were picked
export function selectionToSend(nodes: { id: string }[], edges: { id: string }[]) {
  const ids = nodes.map((n) => n.id).sort()
  const selection = { nodes: ids, edges: edges.map((e) => e.id).sort() }
  return { ids, selection, key: JSON.stringify(selection) }
}
