// The Nine Sisters† (forge 375 S18; the design's places: "ring of nine
// lichened standing stones crowned with pines. The ground remembers.
// Moon-activated ritual site", and the play design: the moons set "when
// the Nine Sisters wake"). The ring stands on open ground of the story's
// area, the free 3 × 3 cells nearest the signpost up the road to Hawk's
// Rest. On a night of the lesser full moon the stones wake: stand at the
// ring's heart and the ground gives up a memory, the queen of the First
// Flight naming the winter stars. The character keeps the star lore: on
// nights the lesser moon is more than half lit, the Hum holds one more.

export const RING_CELLS = 3
export const RING_RADIUS = 4.2 // metres from the heart to the stones
export const HEART = 1.8 // how near the heart the memory comes

interface Placed {
  piece: string
  x: number
  z: number
  rot: number
}

// The ring's heart in metres: the centre of the free 3 × 3 cells nearest
// the given cell (the signpost's), or null when the area has none
export function ringSpot(pieces: readonly Placed[], sizeOf: (p: Placed) => { w: number; d: number }, width: number, depth: number, cell: number, near: { x: number; z: number }): { x: number; z: number } | null {
  const used = new Set<string>()
  for (const p of pieces) {
    const { w, d } = sizeOf(p)
    for (let i = 0; i < w; i++) for (let j = 0; j < d; j++) used.add(`${p.x + i},${p.z + j}`)
  }
  let best: { x: number; z: number } | null = null
  let bestD = Infinity
  for (let x = 0; x + RING_CELLS <= width; x++)
    for (let z = 0; z + RING_CELLS <= depth; z++) {
      let free = true
      for (let i = 0; i < RING_CELLS && free; i++) for (let j = 0; j < RING_CELLS && free; j++) free = !used.has(`${x + i},${z + j}`)
      if (!free) continue
      const d = Math.hypot(x + 1 - near.x, z + 1 - near.z)
      if (d < bestD) {
        bestD = d
        best = { x: (x + RING_CELLS / 2) * cell, z: (z + RING_CELLS / 2) * cell }
      }
    }
  return best
}

// Where each of the nine stones stands around the heart
export function stonePoints(heart: { x: number; z: number }): { x: number; z: number; tilt: number }[] {
  return Array.from({ length: 9 }, (_, i) => {
    const a = (i / 9) * Math.PI * 2
    return { x: heart.x + Math.cos(a) * RING_RADIUS, z: heart.z + Math.sin(a) * RING_RADIUS, tilt: ((i * 37) % 7) / 40 - 0.08 }
  })
}
