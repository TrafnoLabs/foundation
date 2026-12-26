// The hearth ward (forge 375 S24): the night the ward was tried (S23)
// taught that a hearthstone is a threshold too. The culvert gives five more
// river stones, and sage has seeded itself on the ditch bank now the water
// runs clean; laid on Hawk's Rest's hearthstone, they ward the hearth as
// the door is warded, and nothing comes up through it again.

export const SAGE_REACH = 1.6 // metres from the sage on the bank
export const HEARTH_REACH = 1.4 // metres from the hearthstone's middle

// What a ward still wants, worst first, or null when both are in hand
export function wardLacks(items: Readonly<Record<string, number>>): 'stones' | 'sage' | null {
  if (!items.riverstones) return 'stones'
  return items.sage ? null : 'sage'
}

// Where the sage grows: on the bank a little east of the culvert
export function bankSageSpot(ditch: { x: number; z: number }): { x: number; z: number } {
  return { x: ditch.x + 2.2, z: ditch.z + 0.6 }
}
