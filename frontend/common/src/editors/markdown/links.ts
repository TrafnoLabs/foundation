// Links inside a Volume's Markdown files (forge 170j-9)

// The file a relative link in the file at path (folders from the knowledge
// base root, then its name) leads to, as a path from the root with its
// extension; undefined for an address, a heading or anything that is no file
// of a Volume.
export function linkedFile(path: readonly string[], href: string): string | undefined {
  return beside(path, href, /\.(md|doc\.json)$/)
}

// The picture a relative address in the file at path leads to, as a path
// from the root (forge 170j-11)
export function linkedPicture(path: readonly string[], href: string): string | undefined {
  return beside(path, href, /\.(png|jpe?g|gif|webp)$/i)
}

// The same path as an address's end, each folder and name escaped
export const addressOf = (path: string) => path.split('/').map(encodeURIComponent).join('/')

function beside(path: readonly string[], href: string, kinds: RegExp): string | undefined {
  if (/^([a-z][a-z0-9+.-]*:|[/#?])/i.test(href)) return undefined
  let target = href.split(/[#?]/, 1)[0]
  try {
    target = decodeURIComponent(target)
  } catch {
    return undefined
  }
  if (!kinds.test(target)) return undefined
  const out = path.slice(0, -1)
  for (const part of target.split('/')) {
    if (part === '' || part === '.') continue
    if (part !== '..') out.push(part)
    else if (out.pop() === undefined) return undefined
  }
  return out.join('/')
}

// The anchor of each heading, in order, as GitHub and Hugo make them: lower
// case, spaces as dashes, punctuation left out, and -1, -2, … after a repeated one
export function headingAnchors(headings: readonly string[]): string[] {
  const seen = new Map<string, number>()
  return headings.map((h) => {
    const anchor = slug(h.trim())
    const n = seen.get(anchor) ?? 0
    seen.set(anchor, n + 1)
    return n ? `${anchor}-${n}` : anchor
  })
}

// Which of the headings a link such as #opening-hours names
export function headingAt(headings: readonly string[], href: string): number | undefined {
  let anchor = href.replace(/^#/, '')
  try {
    anchor = decodeURIComponent(anchor)
  } catch {
    // as it was written
  }
  const at = anchor ? headingAnchors(headings).indexOf(anchor.toLowerCase()) : -1
  return at < 0 ? undefined : at
}

// The line (from 1) of the heading an anchor names
export function headingLine(text: string, anchor: string): number | undefined {
  let fenced = false
  const at: number[] = []
  const found: string[] = []
  const lines = text.split('\n')
  for (let i = 0; i < lines.length; i++) {
    if (/^\s*(```|~~~)/.test(lines[i])) fenced = !fenced
    const heading = fenced ? undefined : /^#{1,6}\s+(.*?)\s*#*$/.exec(lines[i])?.[1]
    if (heading === undefined) continue
    at.push(i + 1)
    found.push(heading)
  }
  const n = headingAt(found, anchor)
  return n === undefined ? undefined : at[n]
}

const slug = (heading: string) =>
  heading
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s_-]/gu, '')
    .replace(/\s/g, '-')
