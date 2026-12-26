import type { Herb } from './Package.ts'

// The hedge-witch's bundles and the moon-calendar stones (forge 375 S20;
// the design's Hawk's Rest: "overgrown herb garden, moon-calendar stones on
// the sill", and its herbs: "lavender, mugwort, yarrow, valerian, feverfew,
// borage, sage: gardens and dried bundles"). Once her notes are found, the
// bundles drying over the cottage's shelves can be read for what they are:
// four herbs from her garden, each taken by walking up to it. Her notes
// teach two more things to make at the hearth. The pebbles on the window
// sill are her moon calendar: standing by them tells how far off the next
// full moons are, the lesser's being the night the Nine Sisters wake.

export const BUNDLE_REACH = 1.6 // metres
export const SILL_REACH = 1.8

type Placed = { id: string; piece: string; x: number; z: number }

// Where the bundles hang: spread along the cottage's shelves, two to a
// shelf, west to east; none without a shelf. Spot ids stay with the herb.
export function bundleSpots(pieces: readonly Placed[], cell: number, herbs: readonly Herb[]): { spot: string; herb: Herb; x: number; z: number }[] {
  const shelves = pieces.filter((p) => p.piece === 'shelf').sort((a, b) => a.x - b.x || a.z - b.z)
  if (!shelves.length) return []
  const per = Math.ceil(herbs.length / shelves.length)
  return herbs.map((herb, i) => {
    const s = shelves[Math.floor(i / per)]
    const k = i % per
    return { spot: `bundle-${herb.id}`, herb, x: (s.x + (k + 0.5) / per) * cell, z: (s.z + 0.5) * cell }
  })
}

// The sill's pebbles: at the cottage's window, or null without one
export function sillSpot(pieces: readonly Placed[], cell: number): { x: number; z: number } | null {
  const w = pieces.find((p) => p.piece === 'window')
  return w ? { x: (w.x + 0.5) * cell, z: (w.z + 0.5) * cell } : null
}
