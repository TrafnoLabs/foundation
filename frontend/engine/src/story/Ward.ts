// The threshold ward (forge 375 S22; the design's hedge-craft: "Wards.
// Arrangements of herbs and stones on a threshold so nothing unwelcome
// crosses", and its blessed places: "Sleep there is dreamless and
// healing"). The true dream (S21) taught the pattern: sage along the sill
// of the door and five river stones in their order. The stones come from
// the culvert Wenlan's ditch runs through, washed pale once the willow
// bough was cleared; with them and a sage, walking to Hawk's Rest's door
// lays the ward. A night slept in a warded place is dreamless and healing:
// the Chill gone by morning and a dream's wound closed, warm food or not.

export const STONES_REACH = 2.2 // metres from the culvert
export const WARD_REACH = 1.8 // metres from the door's cell

// Whether the river stones wait at the culvert: the pattern known, not yet taken
export function riverStonesReady(done: Readonly<Record<string, boolean>>, items: Readonly<Record<string, number>>): boolean {
  return !!done.truedream && !items.riverstones && !done.ward
}

// The threshold: the middle of the door's cell, inside the cottage
export function thresholdSpot(pieces: readonly { piece: string; x: number; z: number }[], cell: number): { x: number; z: number } | null {
  const d = pieces.find((p) => p.piece === 'door')
  return d ? { x: (d.x + 0.5) * cell, z: (d.z + 0.5) * cell } : null
}

// A warded night: no Chill by morning, and the wound closed
export function wardedNight<T extends { chill: number }>(b: T): T {
  return { ...b, chill: 0 }
}
