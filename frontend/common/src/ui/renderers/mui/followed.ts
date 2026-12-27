import { headingLine, linkedFile } from '../../../editors/markdown/links.ts'

// A link followed from one file of a library to another (forge 170j-13): kept
// here until the other's text is shown, since the page may draw its Markdown
// anew for it.
interface Followed {
  volume: string
  path: string
  anchor: string
  from: string // the text it was followed in, which is still shown for a moment
}

let followed: Followed | undefined

// follow notes a link in the file at path and gives the file of the Volume it
// leads to; undefined when it leads to none
export function follow(volume: string, path: string, text: string, href: string): string | undefined {
  const file = linkedFile(path.split('/'), href)
  if (!file || file === path) return undefined
  followed = { volume, path: file, anchor: href.split('#')[1] ?? '', from: text }
  return file
}

// arrive is the line (from 1) a file's text is shown from when a link led to
// it, once: the heading the link names, else the first
export function arrive(volume: string, path: string, text: string): number | undefined {
  if (!followed || !text || followed.volume !== volume || followed.path !== path || followed.from === text) return undefined
  const { anchor } = followed
  followed = undefined
  return (anchor && headingLine(text, anchor)) || 1
}
