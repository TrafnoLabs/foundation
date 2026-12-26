// The hedge-witch's cache (forge 375 S19; the design's places: Hawk's Rest,
// "a hedge-witch's one-room cottage between two birches. Hidden floor
// cache, overgrown herb garden, moon-calendar stones on the sill"). After
// the Nine Sisters, the cottage lets its guest find what its last keeper
// hid: a loose board by the box bed, which the senses catch as a draught.
// Under it, her notes on hedge-craft, which teach the yarrow poultice: C at
// a hearth turns a handful of yarrow into a poultice that closes a wound
// (the dream's ache at once) and takes the cold out of the body.

export const CACHE_REACH = 2.2 // metres from the bed's middle

// The cache's place: by the box bed of a cottage, or null without one
export function cacheSpot(pieces: readonly { piece: string; x: number; z: number }[], cell: number): { x: number; z: number } | null {
  const bed = pieces.find((p) => p.piece === 'bed')
  return bed ? { x: (bed.x + 0.5) * cell, z: (bed.z + 0.5) * cell } : null
}
