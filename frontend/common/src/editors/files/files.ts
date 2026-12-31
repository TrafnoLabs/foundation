// What the Files tab lists (forge 89n), in pure functions tested by node --test.

// A file as the kb.files query sends it (backend features/kb/live/Files.go)
export interface LibraryFile {
  path: string // from the knowledge base root, with its extension
  name: string // without it
  type: string
  library: string // its Library's path
  folder?: string // from the Library down
  size: number
  modified: string
  writes?: boolean // the person may change, rename and delete it
}

export interface Place {
  library: string[] // the folders down to the Library; empty before one is chosen
  folders: string[] // from the Library down, or from the root when there is none
}

// How many of the last opened files stand above the others
export const shownUsed = 15

// The stored paths of the files opened last, dropping what is malformed
export function readUsed(items: unknown): string[] {
  return Array.isArray(items) ? items.filter((p): p is string => typeof p === 'string') : []
}

// The files opened last, the last first, and the others as they came
export function splitUsed(files: readonly LibraryFile[], used: readonly string[], most = shownUsed): { recent: LibraryFile[]; others: LibraryFile[] } {
  const by = new Map(files.map((f) => [f.path, f]))
  const recent = used.flatMap((p) => by.get(p) ?? []).slice(0, most)
  const above = new Set(recent)
  return { recent, others: files.filter((f) => !above.has(f)) }
}

const parts = (path: string | undefined) => (path ? path.split('/') : [])

// The folders down to a file, then its name, as the editors open it
export const pathOf = (f: LibraryFile) => [...parts(f.library), ...parts(f.folder), f.name]
export const placeOf = (f: LibraryFile): Place => ({ library: parts(f.library), folders: parts(f.folder) })
export const whereOf = (f: LibraryFile) => [...parts(f.library), ...parts(f.folder)].join(' › ')

// Where a new file goes unless another place is chosen: beside the file
// opened last that the person may change, else in the only Library they may
// write
export function startOf(files: readonly LibraryFile[], used: readonly string[], libraries: readonly { path: string; writes?: boolean }[]): Place {
  const { recent, others } = splitUsed(files, used)
  const beside = [...recent, ...others].find((f) => f.writes)
  if (beside) return placeOf(beside)
  const writable = libraries.filter((l) => l.writes)
  return { library: writable.length === 1 ? parts(writable[0].path) : [], folders: [] }
}

// Whether a file is a page of Docs, renamed and deleted there: its name is
// the page's id (backend volumeservice.IsPage)
export function isPage(path: readonly string[], type: string): boolean {
  return type === 'document' && path.at(-2) === 'pages' && /^\d+$/.test(path.at(-1) ?? '')
}
