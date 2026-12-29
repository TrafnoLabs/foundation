// Where somebody comes into an area for a picture of it, and what they look
// at: from a door that leads elsewhere into the room or the yard, else from
// where play begins to the north
interface P {
  x: number
  z: number
}

export function entryOf(doors: readonly { id: string; link: string; at: P }[], spawn: P, wide: number, deep: number): P & { to: P } {
  const middle = { x: wide / 2, z: deep / 2 }
  const door = doors.filter((d) => d.link).sort((a, b) => (a.id < b.id ? -1 : 1))[0]
  const at = door?.at ?? spawn
  const [dx, dz] = [middle.x - at.x, middle.z - at.z]
  const far = Math.hypot(dx, dz)
  if (far < 3) return { ...at, to: { x: at.x, z: at.z - 10 } }
  // out of the doorway, and never past the middle
  const step = door ? Math.min(1.5, far / 2) : 0
  return { x: at.x + (dx / far) * step, z: at.z + (dz / far) * step, to: middle }
}
