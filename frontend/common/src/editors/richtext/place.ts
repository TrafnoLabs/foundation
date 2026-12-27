// Where a person left the text of a page (forge 81a-2), so that opening it
// again goes on from there. It is kept in this browser alone, for the pages
// written in last, and nothing else of them than how the paragraph began.
import type { Node } from '@tiptap/pm/model'

export interface Place {
  block: number // which of the document's paragraphs, headings and the like
  offset: number // how far into it, in positions
  start: string // how it began, to find it again after others wrote above it
}

const KEY = 'axiom.doc.places'
const MOST = 200
const START = 40

type Kept = Record<string, Place & { at: number }>
type Store = Pick<Storage, 'getItem' | 'setItem'>

// placeOf is where a position is
export function placeOf(doc: Node, pos: number): Place | undefined {
  let n = -1
  let found: Place | undefined
  doc.descendants((node, at) => {
    if (found) return false
    if (!node.isTextblock) return true
    n++
    if (pos > at && pos <= at + node.nodeSize - 1) found = { block: n, offset: pos - at - 1, start: node.textContent.slice(0, START) }
    return false
  })
  return found
}

// positionOf is where a place is now: in the paragraph that begins as it
// did, the nearest when there are several, else in the one at its number
export function positionOf(doc: Node, place: Place): number | undefined {
  const blocks: { at: number; node: Node }[] = []
  doc.descendants((node, at) => {
    if (!node.isTextblock) return true
    blocks.push({ at, node })
    return false
  })
  if (blocks.length === 0) return undefined
  const alike = blocks.map((b, i) => ({ i, same: b.node.textContent.slice(0, START) === place.start }))
    .filter((b) => b.same).sort((a, b) => Math.abs(a.i - place.block) - Math.abs(b.i - place.block))
  const block = blocks[alike[0]?.i ?? Math.min(place.block, blocks.length - 1)]
  return block.at + 1 + Math.min(place.offset, block.node.content.size)
}

function read(store: Store): Kept {
  try {
    const kept = JSON.parse(store.getItem(KEY) ?? '{}') as unknown
    return kept && typeof kept === 'object' ? (kept as Kept) : {}
  } catch {
    return {}
  }
}

export function keepPlace(page: string, place: Place, now = Date.now(), store: Store = localStorage) {
  const all = { ...read(store), [page]: { ...place, at: now } }
  const last = Object.entries(all).sort((a, b) => b[1].at - a[1].at).slice(0, MOST)
  try {
    store.setItem(KEY, JSON.stringify(Object.fromEntries(last)))
  } catch {
    // A full or closed store only means it opens at the top
  }
}

export function placeIn(page: string, store: Store = localStorage): Place | undefined {
  const p = read(store)[page]
  return p && Number.isInteger(p.block) && Number.isInteger(p.offset) && typeof p.start === 'string' ? p : undefined
}
