// Rows carried from one list onto an item of another (forge 7s-5), such as
// conversations onto a folder. What is carried is kept here, in the page: the
// browser's own drag holds only the word, since any other page can read it,
// and a drag from another page is nothing to a list of this one.

export interface Carried {
  // what the rows are, such as mail:<account>; '' when they are of several
  // kinds, which nothing takes
  as: string
  ids: string[]
  // the row to go to once they have left their list
  next: string
  // tells the list they come from that they were taken
  taken?: () => void
}

let carried: Carried | undefined

export const pickUp = (c: Carried) => {
  carried = c
}
export const putDown = () => {
  carried = undefined
}

// What an item that accepts the word may take now
export function takes(accepts: string | undefined): Carried | undefined {
  return accepts && carried?.as === accepts && carried.ids.length > 0 ? carried : undefined
}

// The word for the rows carried: theirs when all known ones have the same.
// words holds the window's rows, so a row far away in the selection has none:
// what takes the rows checks them again.
export function wordOf(ids: readonly string[], words: ReadonlyMap<string, string>): string {
  const known = new Set(ids.map((id) => words.get(id)).filter((w) => w !== undefined))
  return known.size === 1 ? ([...known][0] ?? '') : ''
}

// What the pointer shows: 1 conversation, 3 conversations
export function carriedLabel(n: number, noun?: { one?: string; many?: string }): string {
  const word = n === 1 ? (noun?.one ?? 'item') : (noun?.many ?? 'items')
  return `${n} ${word}`
}
