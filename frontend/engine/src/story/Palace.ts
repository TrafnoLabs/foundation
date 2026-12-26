// The letter is read (forge 375 S35). In Aldermere (S34) the palace gate
// stands at the area's north edge, in the middle. Walking up to it with the
// reeve's letter plays the scene a caption at a time: the gate guard, a
// clerk, and the King's Steward, who reads it and has seen two like it this
// month. The king's council will hear it; until then the player waits in the
// city. Placeholder people and lines.

type P = { x: number; z: number }

export const GATE_REACH = 4 // metres from the gate

// The palace gate: the middle of the area's north edge, a few metres in
export function gateSpot(width: number, cell: number): P {
  return { x: (width * cell) / 2, z: 3 }
}

export function atGate(gate: P, p: P): boolean {
  return Math.hypot(gate.x - p.x, gate.z - p.z) <= GATE_REACH
}
