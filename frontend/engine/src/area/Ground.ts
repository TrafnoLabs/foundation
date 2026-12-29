// The ground of an area as it lies: its land with what stands level on it,
// and what of it nobody can walk to. The server's twin is AreaLand.go.
import { LandGround, type Land } from './Land.ts'
import { pieceOf, turned, type AreaDef, type PieceSet } from './PieceSet.ts'

// What stands level, in cells
export function levelled(area: AreaDef, set: PieceSet): { x: number; z: number; w: number; d: number }[] {
  return Object.values(area.pieces ?? {}).flatMap((pl) => {
    const p = pieceOf(set, pl.piece)
    if (!p?.level) return []
    const { w, d } = turned(p, pl.rot)
    return [{ x: pl.x, z: pl.z, w, d }]
  })
}

// The ground under an area, or null where it is flat
export function groundOf(area: AreaDef, set: PieceSet, land: Land | undefined = area.land): LandGround | null {
  return land && !set.interior ? new LandGround(land, area.width, area.depth, set.cell, levelled(area, set)) : null
}

export interface Unreached {
  id: string
  what: 'door' | 'person'
  title: string
}

// The doors and people too steep or too wet a way from the rest of them
export function cutOff(area: AreaDef, set: PieceSet): Unreached[] {
  const ground = groundOf(area, set)
  if (!ground) return []
  const all: (Unreached & { x: number; z: number })[] = []
  const inOrder = <T extends { id: string }>(of: Record<string, T> | undefined) => Object.values(of ?? {}).sort((a, b) => (a.id < b.id ? -1 : 1))
  for (const pl of inOrder(area.pieces)) {
    const p = pieceOf(set, pl.piece)
    if (!p?.door) continue
    const { w, d } = turned(p, pl.rot)
    all.push({ id: pl.id, what: 'door', title: p.title, x: (pl.x + w / 2) * set.cell, z: (pl.z + d / 2) * set.cell })
  }
  for (const n of inOrder(area.npcs)) all.push({ id: n.id, what: 'person', title: n.name, x: n.x, z: n.z })
  return ground.apart(all).map((i) => ({ id: all[i].id, what: all[i].what, title: all[i].title }))
}
