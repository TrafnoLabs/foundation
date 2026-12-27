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

// The line (from 1) of the heading an anchor names, as GitHub and Hugo make
// anchors: lower case, spaces as dashes, punctuation left out
export function headingLine(text: string, anchor: string): number | undefined {
  let fenced = false
  const lines = text.split('\n')
  for (let i = 0; i < lines.length; i++) {
    if (/^\s*(```|~~~)/.test(lines[i])) fenced = !fenced
    const heading = fenced ? undefined : /^#{1,6}\s+(.*?)\s*#*$/.exec(lines[i])?.[1]
    if (heading !== undefined && slug(heading) === anchor.toLowerCase()) return i + 1
  }
  return undefined
}

const slug = (heading: string) =>
  heading
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s_-]/gu, '')
    .replace(/\s/g, '-')
