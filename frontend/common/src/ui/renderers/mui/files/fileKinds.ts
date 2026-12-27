// What mui.fileDrop takes and how mui.fileView shows a file, apart from
// React and the browser so it is tested with node --test (forge 55h-1).

// accepts tells whether a file is of one of the media types; a browser that
// does not know a file's type goes by its name's ending, and an ending in
// the list (.csv) is enough, since a file's type depends on what is
// installed: Windows with Excel calls a CSV file a spreadsheet (forge 55l-1).
const ENDINGS: Record<string, string> = { jpg: 'image/jpeg', jpeg: 'image/jpeg', png: 'image/png', webp: 'image/webp', gif: 'image/gif', pdf: 'application/pdf', txt: 'text/plain', csv: 'text/csv' }

export function typeOf(file: { name: string; type?: string }): string {
  return file.type || ENDINGS[file.name.toLowerCase().split('.').pop() ?? ''] || ''
}

export function accepts(accept: readonly string[], file: { name: string; type?: string }): boolean {
  if (accept.length === 0) return true
  const type = typeOf(file)
  return accept.some((a) => a === type || (a.startsWith('.') && file.name.toLowerCase().endsWith(a)) || (a.endsWith('/*') && type.startsWith(a.slice(0, -1))))
}

// sort splits what was picked into what is taken and why the rest is not.
export function sort<F extends { name: string; type?: string }>(picked: readonly F[], accept: readonly string[], multiple: boolean): { files: F[]; refused: string } {
  const files = picked.filter((f) => accepts(accept, f))
  const wrong = picked.filter((f) => !accepts(accept, f)).map((f) => f.name)
  const why = wrong.length === 0 ? [] : [`${wrong.join(', ')} ${wrong.length === 1 ? 'is' : 'are'} not a kind of file this takes.`]
  if (!multiple && files.length > 1) why.push('Only the first file was taken.')
  return { files: multiple ? files : files.slice(0, 1), refused: why.join(' ') }
}

export type View = 'none' | 'picture' | 'pdf' | 'text' | 'link'

export function viewOf(contentType: string | undefined, compact: boolean, small = false): View {
  const type = (contentType ?? '').split(';')[0].trim().toLowerCase()
  if (/^image\/(png|jpeg|gif|webp)$/.test(type)) return 'picture'
  if (type === 'application/pdf') return compact || small ? 'link' : 'pdf'
  if (type === 'text/plain') return small ? 'link' : 'text'
  return 'link'
}

// canOpen tells the files a browser shows by itself; the server serves any
// other as a download
export const canOpen = (contentType: string | undefined): boolean => viewOf(contentType, false) !== 'link'
