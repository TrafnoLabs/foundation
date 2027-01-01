import type { Entry } from '../../services/Chronicle.ts'

// A Library as kb.volumes lists it
export interface Library {
  id: string
  name: string
  path: string
  global?: boolean
  writes?: boolean
}

// Where a program's notes can go: the person's own Chronicles that nobody else
// reads and that have none above them, and the Libraries they may write in.
// Those named for the program, from when it kept notes before, are chosen
// already; '' is a new one.
export function placesFor(name: string, person: string | undefined, entries: Entry[], volumes: Library[]) {
  const chronicles = entries
    .filter((e) => e.ownerId === person && !e.scope && !e.shared && !e.parentId && e.status === 'active')
    .sort((a, b) => a.title.localeCompare(b.title))
  const libraries = volumes.filter((v) => v.writes && !v.global)
  return {
    chronicles,
    libraries,
    chronicle: chronicles.find((e) => e.title === name)?.id ?? '',
    library: libraries.find((v) => v.name === name)?.id ?? '',
  }
}
