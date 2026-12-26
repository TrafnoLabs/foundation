// The Hollowed's road and the village they emptied (forge 375 S28, S29).
// The village's people were taken, not killed; the player sees only the
// remnants of a raid in an abandoned village.
//
// S28: the morning after the well is warded, a frost track leads from the
// well's rim across the farmstead to the signpost where the road leaves:
// what came up the well went back along the road. At the signpost the
// player learns where it leads: Ashby, whose folk stopped coming to market.
// S29: through the signpost, in the area it leads to, the remnants of a
// raid (Finds.ts).

type P = { x: number; z: number }

export const TRACK_REACH = 3 // metres from the signpost

// The frost prints from the well to the signpost, one every `step` metres,
// each a little off the line as a dragging gait would leave them
export function trackPrints(from: P, to: P, step = 1.6): P[] {
  const len = Math.hypot(to.x - from.x, to.z - from.z)
  if (len < 1e-6) return []
  const ux = (to.x - from.x) / len
  const uz = (to.z - from.z) / len
  const out: P[] = []
  for (let d = 2, i = 0; d < len - 1; d += step, i++) {
    const side = (i % 2 === 0 ? 1 : -1) * 0.35
    out.push({ x: from.x + ux * d - uz * side, z: from.z + uz * d + ux * side })
  }
  return out
}

// The area the road leads to is Ashby when its name says so (an author
// makes an area named Ashby and links a signpost to it)
export function isAshby(name: string): boolean {
  return /ashby/i.test(name)
}
