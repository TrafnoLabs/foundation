// The well (forge 375 S26): with both hearths warded, the Hollowed cannot
// come up through Hawk's Rest's or Wenlan's hearthstone. The morning after
// Wenlan's ward is laid, the well in the yard is frost-cold at noon and
// breathes cold air up its shaft, with fingernail grooves on the inner
// stones: the Hollowed use wells and drains as roads (the play design's
// lairs and routes), and the well is the threshold nobody warded.

export const WELL_REACH = 2.6 // metres from the well's middle

// Where the well stands: in the yard piece, 7 m west and 6 m north of its
// middle (Models.ts draws it there)
export function wellSpot(pieces: readonly { piece: string; x: number; z: number }[], cell: number): { x: number; z: number } | null {
  const yard = pieces.find((p) => p.piece === 'yard')
  return yard ? { x: (yard.x + 1.5) * cell - 7, z: (yard.z + 1.5) * cell - 6 } : null
}

export const WELL_SENSE = 'Frost, at noon, and a breath of cold air'
