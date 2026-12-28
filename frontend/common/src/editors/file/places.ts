// Where a file's viewer is to go: a page, or the passage a citation names.
// It waits here until the viewer has the file, even when the tab is new.

export interface Passage {
  lines: [number, number] // in the file's text, from 1
  starts?: string // how it begins
  claim?: string // what it was cited for
}

export interface Place {
  page?: number
  passage?: Passage
}

const waiting = new Map<string, Place>() // by the object's id
const listeners = new Set<() => void>()

export function goTo(file: string, place: Place) {
  waiting.set(file, place)
  for (const f of listeners) f()
}

export function takePlace(file: string): Place | undefined {
  const place = waiting.get(file)
  waiting.delete(file)
  return place
}

export function onPlace(f: () => void): () => void {
  listeners.add(f)
  return () => listeners.delete(f)
}
