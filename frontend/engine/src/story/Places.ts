import type { Air } from '../area/Air.ts'
import type { Land } from '../area/Land.ts'
import type { AreaDef, Npc, PieceSet, Placement, Thing } from '../area/PieceSet.ts'
import { pieceOf, turned } from '../area/PieceSet.ts'
import { hearthOf } from '../defence/HearthNight.ts'
import type { Herb } from './Package.ts'

// Where a story happens (forge 393b-3). An area of the story is known by
// what is true of it, and a place in it by the pieces that stand there, so
// an author may lay the ground out as they like. What happens at a place,
// and what is seen there, is the story's (places/, props/); how a place is
// found is here.

export interface P {
  x: number
  z: number
}

// One of the story's areas: everything it says of itself holds
export interface StoryArea {
  id: string
  title: string
  start?: boolean // where the story begins
  inside?: boolean // the rooms of a house
  empty?: boolean // nobody stands in it
  with?: string // somebody with this dialogue stands in it
  called?: string // its name holds this, whatever the case
  blessed?: boolean // sleeping here brings a dream, and a ward's healing
  layout?: Layout
}

// How an area is laid out, for one made anew
export interface Layout {
  pieceSet: string
  width: number
  depth: number
  pieces: readonly (Omit<Placement, 'id' | 'rot' | 'link'> & { id?: string; rot?: number; leads?: string })[]
  people?: readonly Omit<Npc, 'id'>[]
  things?: readonly (Omit<Thing, 'id' | 'link'> & { id?: string; leads?: string })[] // the game's own models
  land?: Land // flat without it
  air?: readonly Air[]
}

export interface At {
  // by a piece: a corner's cell and metres from there, or its door
  piece?: string
  which?: 'southeast' // of several, the farthest east and then south; else the first
  cell?: readonly [number, number]
  by?: readonly [number, number]
  door?: boolean
  // by each piece of these kinds, north to south; or, shared, what is
  // gathered here spread over them west to east
  each?: readonly string[]
  shared?: boolean
  hearth?: boolean // before the hearth
  hearthstone?: boolean // on its stone
  edge?: 'north' | 'south' // the middle of the area's edge
  in?: number // metres from it
  middle?: boolean // the area's middle
  to?: { edge: 'north'; in: number } // a road from there straight north
  open?: number // the middle of the free cells, so many each way,
  near?: string // nearest this piece
  all?: boolean // anywhere in the area
}

export interface PlaceDef {
  id: string
  area: string
  at: At
  reach?: number // metres
  when?: string // while there is anything here
  does?: readonly Deed[]
  says?: readonly Saying[]
  gather?: Gathering
}

// What coming here (or resting here) does, once the step it is for can be reached
export interface Deed {
  step?: string // the step it reaches
  scene?: string // or the captions or pages it shows, which end in theirs
  by?: 'rest'
  when?: string
  waits?: 'greaterDark' // the days pass until then
  again?: boolean // though the step is reached
  hint?: string
}

// What is said on coming here, or anywhere in the area when it begins to be so
export interface Saying {
  on: 'enter' | 'begins'
  when?: string
  text: string // {lesser} and {greater}: how long until each moon is full,
  nights?: { tonight: string; tomorrow: string; later: string } // in these words
}

// The items gathered here (items' gathered.at), each spot once
export interface Gathering {
  step: string // reached when all are
  says: string
  model: string
  hidden?: boolean
  spot?: string // spots are known by this and the item, else by the piece
}

export interface World {
  area: AreaDef
  set: PieceSet
  start: string // the area the story began in
  foes: Readonly<Record<string, unknown>> // the kinds of creature
  doors: () => readonly { id: string; at: P }[]
}

export interface Spot extends P {
  spot: string
  herb: Herb
}

export function isArea(a: StoryArea, w: { area: AreaDef; set: Pick<PieceSet, 'interior'>; start: string; foes: World['foes'] }): boolean {
  if (w.area.part) return a.id === w.area.part // its author says which it is
  const people = Object.values(w.area.npcs ?? {}).filter((n) => !w.foes[n.kind ?? '']) // whatever came in the night does not live here
  return (
    !!a.start === (w.area.id === w.start) &&
    (a.start || !!a.inside === !!w.set.interior) &&
    (!a.empty || !people.length) &&
    (!a.with || people.some((n) => n.dialogue === a.with)) &&
    (!a.called || w.area.name.toLowerCase().includes(a.called))
  )
}

// Where a place is, or null when the area lacks what it is known by
export function spotOf(at: At, w: World): P | null {
  const { area, set } = w
  const c = set.cell
  const by = (p: P): P => ({ x: p.x + (at.by?.[0] ?? 0), z: p.z + (at.by?.[1] ?? 0) })
  const pieces = Object.values(area.pieces)
  if (at.piece) {
    const those = pieces.filter((p) => p.piece === at.piece)
    if (!those.length) return null
    const p = at.which === 'southeast' ? those.reduce((a, b) => (b.x > a.x || (b.x === a.x && b.z > a.z) ? b : a)) : those[0]
    const door = at.door ? w.doors().find((d) => d.id === p.id)?.at : null
    const [i, j] = at.cell ?? [0.5, 0.5]
    return by(door ?? { x: (p.x + i) * c, z: (p.z + j) * c })
  }
  if (at.hearth) {
    const h = pieces.find((p) => p.piece === 'hearth')
    return h ? { x: (h.x + 1) * c, z: (h.z + 0.5) * c } : null
  }
  if (at.hearthstone) return hearthOf(area, c)?.stone ?? null
  if (at.edge) return { x: (area.width * c) / 2, z: at.edge === 'north' ? (at.in ?? 0) : area.depth * c - (at.in ?? 0) }
  if (at.middle) return by({ x: (area.width * c) / 2, z: (area.depth * c) / 2 })
  if (at.open) return openSpot(at.open, pieces.find((p) => p.piece === at.near) ?? { x: 0, z: 0 }, w)
  return null
}

// The middle of the free n × n cells nearest a cell, or null without any
function openSpot(n: number, near: P, { area, set }: World): P | null {
  const used = new Set<string>()
  for (const p of Object.values(area.pieces)) {
    const piece = pieceOf(set, p.piece)
    const { w, d } = piece ? turned(piece, p.rot) : { w: 1, d: 1 }
    for (let i = 0; i < w; i++) for (let j = 0; j < d; j++) used.add(`${p.x + i},${p.z + j}`)
  }
  let best: P | null = null
  let bestD = Infinity
  for (let x = 0; x + n <= area.width; x++)
    for (let z = 0; z + n <= area.depth; z++) {
      const d = Math.hypot(x + (n - 1) / 2 - near.x, z + (n - 1) / 2 - near.z)
      if (d >= bestD) continue
      let free = true
      for (let i = 0; i < n && free; i++) for (let j = 0; j < n && free; j++) free = !used.has(`${x + i},${z + j}`)
      if (!free) continue
      bestD = d
      best = { x: (x + n / 2) * set.cell, z: (z + n / 2) * set.cell }
    }
  return best
}

// Where each thing gathered at a place is. Its spot stays the same while
// the pieces do, since a player's place remembers which they took.
export function spotsOf(place: PlaceDef, w: World, herbs: readonly Herb[]): Spot[] {
  const { each, shared, cell = [0.5, 0.5], by = [0, 0] } = place.at
  const c = w.set.cell
  const name = (herb: Herb, piece: string) => (place.gather?.spot !== undefined ? place.gather.spot + herb.id : piece)
  const those = Object.values(w.area.pieces).filter((p) => each?.includes(p.piece))
  if (shared) {
    if (!those.length) return []
    those.sort((a, b) => a.x - b.x || a.z - b.z)
    const per = Math.ceil(herbs.length / those.length)
    return herbs.map((herb, i) => {
      const s = those[Math.floor(i / per)]
      return { spot: name(herb, s.id), herb, x: (s.x + ((i % per) + 0.5) / per) * c, z: (s.z + cell[1]) * c }
    })
  }
  those.sort((a, b) => a.z - b.z || a.x - b.x)
  return those.slice(0, herbs.length).map((t, i) => ({ spot: name(herbs[i], t.id), herb: herbs[i], x: (t.x + cell[0]) * c + by[0], z: (t.z + cell[1]) * c + by[1] }))
}

// A point of a place that is a road: how far along, and metres to its side
export function alongOf(at: At, w: World, along: number, side = 0): P | null {
  const from = spotOf(at, w)
  return from && { x: from.x + side, z: from.z + ((at.to?.in ?? from.z) - from.z) * along }
}
