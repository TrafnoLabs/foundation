import { DUSK, FIRST_NIGHT, isDay, nightOf, type Clock } from './Clock.ts'
import { GREATER_PERIOD } from '../sky/Moons.ts'

// The new moon and the king's council (forge 375 S36). After the Steward
// (S35) the player waits in Aldermere: R at the door of the Lantern, an inn
// by the city's south edge, takes a room and lets the days pass to the
// evening of the greater moon's dark. That night the palace gate opens
// again and the clerk takes the player and Corran Vey up to the council.
// Placeholder people and lines.

type P = { x: number; z: number }

export const INN_REACH = 3 // metres from the inn's door

// The Lantern's door: the middle of the area's south edge, a few metres in
export function innSpot(width: number, depth: number, cell: number): P {
  return { x: (width * cell) / 2, z: depth * cell - 3 }
}

export function atInn(inn: P, p: P): boolean {
  return Math.hypot(inn.x - p.x, inn.z - p.z) <= INN_REACH
}

// Whether a calendar night is the greater moon's dark
export function newMoonNight(night: number): boolean {
  return ((night % GREATER_PERIOD) + GREATER_PERIOD) % GREATER_PERIOD === 0
}

// The clock after waiting at the inn: dusk on the next new-moon night, or
// unchanged when it is that night already (evening or the small hours)
export function waitForNewMoon(c: Clock): Clock {
  const tonight = nightOf(c)
  if (newMoonNight(tonight) && !isDay(c)) return c
  let n = tonight + 1
  if (newMoonNight(tonight) && c.hour < DUSK) n = tonight
  while (!newMoonNight(n)) n++
  return { day: n - FIRST_NIGHT, hour: DUSK }
}
