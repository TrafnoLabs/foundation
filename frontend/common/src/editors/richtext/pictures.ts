// What a document may hold of pictures (forge 81d-2), apart from the
// browser so it is tested with node --test. A picture's bytes are in the
// document itself, so it goes wherever the document does: into a book, a
// version, a Word file.

// The longest side kept, in pixels, and the bytes one picture may have
export const LONGEST = 1600
export const MOST = 900_000

// The most a document may hold of pictures, as they are written in it; a
// document file is refused above 5 MB (volumeservice.MaxDocumentBytes)
export const MOST_IN_ALL = 4_400_000

export type Place = '' | 'page' | 'left' | 'right'

export const PLACES: { id: Place; name: string }[] = [
  { id: '', name: 'Where it stands in the text' },
  { id: 'page', name: 'On a page of its own' },
  { id: 'left', name: 'At the left, with the text around it' },
  { id: 'right', name: 'At the right, with the text around it' },
]

export const placeOf = (v: unknown): Place => (v === 'page' || v === 'left' || v === 'right' ? v : '')

// fitted is a picture's size, at most longest on its longer side
export function fitted(width: number, height: number, longest = LONGEST): { width: number; height: number } {
  const by = Math.min(1, longest / Math.max(width, height, 1))
  return { width: Math.max(1, Math.round(width * by)), height: Math.max(1, Math.round(height * by)) }
}

// tries are the ways a picture is drawn, the best first, until one is small
// enough. A PNG that stays small is kept as one, sharp, and with what is
// clear in it clear.
export function tries(type: string): { type: 'image/png' | 'image/jpeg'; longest: number; quality: number }[] {
  const jpeg = [
    { longest: LONGEST, quality: 0.86 }, { longest: LONGEST, quality: 0.72 }, { longest: 1200, quality: 0.72 }, { longest: 800, quality: 0.7 },
  ].map((t) => ({ type: 'image/jpeg' as const, ...t }))
  return type === 'image/png' ? [{ type: 'image/png', longest: LONGEST, quality: 1 }, ...jpeg] : jpeg
}

interface Walked { descendants(f: (n: { type: { name: string }; attrs: Record<string, unknown> }) => void): void }

// held is how much of a document is pictures
export function held(doc: Walked): number {
  let n = 0
  doc.descendants((node) => {
    if (node.type.name === 'image') n += String(node.attrs.src ?? '').length
  })
  return n
}

// isAddress tells an address a picture may be shown from
export const isAddress = (s: string) => /^https?:\/\/\S+$/i.test(s.trim())
