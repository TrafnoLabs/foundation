import type { ProgramTenant } from '../../services/Programs.ts'

// Where a connected program may search (forge 099-165). A connection works in
// every tenant of its person, so it may search when any of them lets programs,
// whichever it starts in.
export function searchesIn(tenants: ProgramTenant[], startsIn: string): { any: boolean; text: string } {
  const start = tenants.find((t) => t.id === startsIn)
  const names = tenants.filter((t) => t.knowledge).map((t) => t.name)
  if (names.length === 0) {
    const who = tenants.length > 1 ? 'None of your tenants lets programs search. Someone who administers one' : `${start?.name ?? 'This tenant'} does not let programs search. Someone who administers it`
    return { any: false, text: `${who} can allow it in Settings › AI › Connected programs.` }
  }
  const list = names.length === 1 ? names[0] : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`
  const elsewhere = start && !start.knowledge ? ` ${start.name}, where it starts, does not let programs search, so name the tenant when you ask.` : ''
  return { any: true, text: `It may search in ${list}.${elsewhere}` }
}
