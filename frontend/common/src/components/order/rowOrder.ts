// The order of rows a person may drag (forge 26m-4), in pure functions
// tested by node --test: which rows are moved among each other, what a drop
// reports, and where a moved row is drawn until the server answers. Drawn by
// useRowOrder.

export interface OrderedRow {
  id: string
  // Rows of one group are moved among each other; a row without one stays
  // where it is
  group?: string
}

// A move as it is reported: the rows it lands between, '' at an end
export interface RowMove {
  id: string
  after: string
  before: string
}

// A move shown before the server's order has it
export interface RowHold extends RowMove {
  group: string
  // the group's order when it was moved: any change of it is an answer
  was: string
  at: number // when, in ms
}

// How long a moved row stays where it was put without an answer
export const ROW_HOLD_MS = 5000

const idsOf = (rows: readonly OrderedRow[], group: string) => rows.filter((r) => r.group === group).map((r) => r.id)

// A group's order in one string, to tell whether it changed
export function orderKey(rows: readonly OrderedRow[], group: string): string {
  return idsOf(rows, group).join('\n')
}

// The move that puts a row above or below another of its group, or
// undefined when it stays where it is or they are not in one group
export function dropMove(rows: readonly OrderedRow[], id: string, over: string, below: boolean): RowMove | undefined {
  const group = rows.find((r) => r.id === id)?.group
  if (!group || rows.find((r) => r.id === over)?.group !== group || id === over) return undefined
  const all = idsOf(rows, group)
  const rest = all.filter((x) => x !== id)
  const index = rest.indexOf(over) + (below ? 1 : 0)
  if (index === all.indexOf(id)) return undefined
  return { id, after: rest[index - 1] ?? '', before: rest[index] ?? '' }
}

// The move that takes a row one place up (-1) or down (1), or undefined at an end
export function stepMove(rows: readonly OrderedRow[], id: string, by: -1 | 1): RowMove | undefined {
  const group = rows.find((r) => r.id === id)?.group
  if (!group) return undefined
  const all = idsOf(rows, group)
  const next = all[all.indexOf(id) + by]
  return next === undefined ? undefined : dropMove(rows, id, next, by === 1)
}

// Whether a held move is still to be drawn: until its group's order changes
// (the move arrived, or somebody else's did, which then wins) or it expires
export function holds(rows: readonly OrderedRow[], hold: RowHold | undefined, now: number): boolean {
  return !!hold && now - hold.at < ROW_HOLD_MS && orderKey(rows, hold.group) === hold.was
}

// The rows as they are drawn: a held row stands beside its new neighbour,
// and everything else keeps its place
export function arrange<T extends OrderedRow>(rows: readonly T[], hold: RowHold | undefined): T[] {
  const moved = hold && rows.find((r) => r.id === hold.id)
  if (!moved) return [...rows]
  const rest = rows.filter((r) => r !== moved)
  const after = hold.after ? rest.findIndex((r) => r.id === hold.after) : -1
  const before = hold.before ? rest.findIndex((r) => r.id === hold.before) : -1
  const index = after >= 0 ? after + 1 : before
  if (index < 0) return [...rows]
  return [...rest.slice(0, index), moved, ...rest.slice(index)]
}
