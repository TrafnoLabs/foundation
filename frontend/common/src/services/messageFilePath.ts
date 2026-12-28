import { linkedPicture } from '../editors/markdown/links.ts'

// A message file's path under the API (forge 68v), apart so it is tested
// without a browser. A member's tab naming no tenant means their own.
export function filePath(guest: boolean, tenant: string | undefined, ...parts: string[]): string {
  return [guest ? '/guest/files' : '/nexus/files', tenant || 'own', ...parts].map((x, i) => (i === 0 ? x : encodeURIComponent(x))).join('/')
}

// Where a picture beside a file of a space's library is read (forge
// 170j-11): file and href as the library's page and its text give them.
export function libraryPicturePath(guest: boolean, tenant: string | undefined, at: { space: string; volume: string; path: string }, href: string): string | undefined {
  const picture = linkedPicture(at.path.split('/'), href)
  return picture && [guest ? '/guest/library' : '/nexus/library', tenant || 'own', at.space, at.volume, ...picture.split('/')].map((x, i) => (i === 0 ? x : encodeURIComponent(x))).join('/')
}

// What a PDF or Word file of a space's library is shown from (forge 84c-3):
// the file itself is named in each request.
export function libraryFilesPath(guest: boolean, tenant: string | undefined, space: string, volume: string): string {
  return [guest ? '/guest/library-files' : '/nexus/library-files', tenant || 'own', space, volume].map((x, i) => (i === 0 ? x : encodeURIComponent(x))).join('/')
}

// Where an EPUB file of a message is read (forge 81n-1).
export function readPath(guest: boolean, tenant: string | undefined, message: string, file: string): string {
  return filePath(guest, tenant, message, file).replace('/files/', '/read/')
}

// A passage quoted from a book shared in a channel (forge 81n-2), as a
// message's docQuote names it; undefined for any other source.
export interface BookPassage {
  book: string
  page: number
  at: number
}

export function bookPassage(source: string): BookPassage | undefined {
  const m = /^workbench:nexusBook\/([A-Za-z0-9_-]+)\?page=(\d+)&at=(\d+)$/.exec(source)
  return m ? { book: m[1], page: Number(m[2]), at: Number(m[3]) } : undefined
}

// Where in the book it is: by its words, which are looked for in the text as
// it is now, and by its place when they are gone.
export function passageQuery(p: BookPassage, words: string): string {
  return `/at?page=${p.page}&at=${p.at}&q=${encodeURIComponent(words.slice(0, 300))}`
}
