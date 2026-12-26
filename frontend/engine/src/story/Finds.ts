import type { FindDef } from './Rules.ts'

// Things to look at in an area a step is about (forge 375 S29, S32): what
// is left of something that happened there, or the marks along a road.
// Seeing all of a step's reaches it.

type P = { x: number; z: number }

export const FIND_REACH = 2.6 // metres

// Round the middle of an area of the given size (cells of `cell` m)
export function spotsAround(finds: readonly FindDef[], width: number, depth: number, cell: number): (FindDef & P)[] {
  const cx = (width * cell) / 2
  const cz = (depth * cell) / 2
  return finds.map((f) => ({ ...f, x: cx + (f.x ?? 0), z: cz + (f.z ?? 0) }))
}

// Along a road running north from (x, fromZ) to z = toZ, off it by their side
export function spotsAlong(finds: readonly FindDef[], x: number, fromZ: number, toZ: number): (FindDef & P)[] {
  return finds.map((f) => ({ ...f, x: x + (f.side ?? 0), z: fromZ + (toZ - fromZ) * (f.along ?? 0) }))
}

// The one a character stands by, if any
export function findAt(spots: readonly (FindDef & P)[], p: P): (FindDef & P) | null {
  return spots.find((s) => Math.hypot(s.x - p.x, s.z - p.z) <= FIND_REACH) ?? null
}
