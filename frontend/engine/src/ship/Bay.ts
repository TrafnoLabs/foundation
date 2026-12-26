// The bay floor (forge 360 V34; the user, 2026-11-27): a static deck round
// a docking clamp, an early building blueprint. Ships laid out from a
// design chip are hand-built only on a finished bay floor (startShip names
// it as `bay`), and a ship resting on one with its helm idle is held by the
// clamp, so ships need no wheels.

import { finished, type Designs } from '../story/World.ts'
import type { Helm, ShipState } from './Ship.ts'

export const BAY_REACH = 12 // metres from the bay's middle (cmd-game-startShip agrees)
export const CLAMP_REACH = 4 // metres from the clamp a resting ship is held
export const CLAMP_STILL = 0.5 // m/s: slower than this counts as resting
export const BAY_TOP = 0.5 // metres from the bay's origin to its deck's top

type V = { x: number; y: number; z: number }

// The nearest finished bay floor within reach of a point, if any
export function bayNear(at: V, ships: readonly ShipState[], designs: Designs, reach = BAY_REACH): ShipState | null {
  let best: ShipState | null = null
  let bestD = reach
  for (const s of ships) {
    if (!finished('bay', s, designs)) continue
    const d = Math.hypot(at.x - s.x, at.y - s.y, at.z - s.z)
    if (d <= bestD) {
      best = s
      bestD = d
    }
  }
  return best
}

// Whether the clamp holds a flown ship: on a finished bay, resting, and not
// being pushed off it
export function clamped(at: V, speed: number, helm: Helm, ships: readonly ShipState[], designs: Designs): ShipState | null {
  if (speed > CLAMP_STILL) return null
  if (helm.forward !== 0 || helm.right !== 0 || helm.up !== 0) return null
  return bayNear(at, ships, designs, CLAMP_REACH)
}
