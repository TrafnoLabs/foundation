import { moons } from '../sky/Moons.ts'
import { dayOf, isDay, nightOf, type Clock } from './Clock.ts'
import type { Rules } from './Rules.ts'

// Waiting for the greater moon's dark (forge 375 S36)

// Whether a calendar night is the greater moon's dark
export function newMoonNight(night: number, r: Rules): boolean {
  return moons(night, r.moons).greater.phase === 0
}

// The clock after waiting at the inn: dusk on the next new-moon night, or
// unchanged when it is that night already (evening or the small hours)
export function waitForNewMoon(c: Clock, r: Rules): Clock {
  const tonight = nightOf(c, r)
  if (newMoonNight(tonight, r) && !isDay(c, r)) return c
  let n = tonight + 1
  if (newMoonNight(tonight, r) && c.hour < r.clock.dusk) n = tonight
  while (!newMoonNight(n, r)) n++
  return { day: dayOf(n, r), hour: r.clock.dusk }
}
