// What a message's files take (forge 68v), apart from React and the
// browser so it is tested with node --test. The server decides again.

export const MAX_FILE = 25 * 1024 * 1024
export const MAX_FILES = 10
export const PHOTO_EDGE = 2560

// What the file picker offers
export const ACCEPT = 'image/png,image/jpeg,image/gif,image/webp,video/mp4,video/webm,video/quicktime,application/pdf,.txt,.log,.md,.csv,.json,.docx,.xlsx,.pptx,.epub,application/epub+zip'

export interface Picked {
  name: string
  size: number
}

// take is which of the picked files join the held ones, and why the rest
// do not.
export function take<F extends Picked>(picked: readonly F[], held: number): { files: F[]; refused: string } {
  const files: F[] = []
  const large: string[] = []
  let over = 0
  for (const f of picked) {
    if (f.size > MAX_FILE) large.push(f.name)
    else if (held + files.length >= MAX_FILES) over++
    else files.push(f)
  }
  const why: string[] = []
  if (large.length > 0) why.push(`${large.join(', ')} ${large.length === 1 ? 'is' : 'are'} larger than 25 MB.`)
  if (over > 0) why.push(`A message takes at most ${MAX_FILES} files.`)
  return { files, refused: why.join(' ') }
}

// photoSize is what a photo is redrawn to: at most edge on its longer
// side, never larger than it was.
export function photoSize(width: number, height: number, edge = PHOTO_EDGE): { width: number; height: number } {
  const scale = Math.min(1, edge / Math.max(width, height, 1))
  return { width: Math.max(1, Math.round(width * scale)), height: Math.max(1, Math.round(height * scale)) }
}

// pastedName names a pasted screenshot, which browsers all call image.png.
export function pastedName(name: string, now: Date): string {
  const m = /^image\.(\w+)$/.exec(name)
  if (!m) return name
  const two = (n: number) => String(n).padStart(2, '0')
  return `Screenshot ${now.getFullYear()}-${two(now.getMonth() + 1)}-${two(now.getDate())} ${two(now.getHours())}.${two(now.getMinutes())}.${two(now.getSeconds())}.${m[1]}`
}

export function isPicture(contentType: string | undefined): boolean {
  return /^image\/(png|jpeg|gif|webp)$/.test(contentType ?? '')
}

// isBook tells an EPUB, which is read in Axiom rather than downloaded
// (forge 81n-1).
export function isBook(contentType: string | undefined): boolean {
  return contentType === 'application/epub+zip'
}

export function sizeText(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1).replace(/\.0$/, '')} MB`
}
