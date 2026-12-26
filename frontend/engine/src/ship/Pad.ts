// The landing pad (forge 360 V33): a static grid of concrete laid out from
// its blueprint. A ship resting on a finished pad, within PAD_REACH of its
// middle and barely moving, has its battery charged at PAD_RATE a second
// from the pad's mains; the pilot's next flight update carries the charge.

import { finished, type Designs } from '../story/World.ts'
import type { ShipState } from './Ship.ts'

export const PAD_REACH = 4 // metres from the pad's middle, across and above
export const PAD_RATE = 0.05 // battery share a second
export const PAD_STILL = 0.5 // m/s: slower than this counts as resting

type V = { x: number; y: number; z: number }

// The finished pad a ship rests on, if any
export function padUnder(at: V, speed: number, ships: readonly ShipState[], designs: Designs): ShipState | null {
  if (speed > PAD_STILL) return null
  return ships.find((s) => finished('pad', s, designs) && Math.hypot(at.x - s.x, at.y - s.y, at.z - s.z) <= PAD_REACH) ?? null
}

// The battery after dt seconds on a pad (V39: `rate` times faster on an
// open spaceport's pad)
export function padCharge(charge: number, dt: number, rate = 1): number {
  return Math.min(1, charge + PAD_RATE * rate * dt)
}

// V39: the spaceport (forge 360 V39): a finished tower opens a port over its
// landing pads within PORT_REACH once storage within 30 m holds PORT_ICE m³
// of ice for fuel (game.openPort); an open port's pads charge PORT_RATE times
// as fast
export const PORT_REACH = 40
export const PORT_ICE = 10
export const PORT_RATE = 3

// The open tower a pad belongs to, if any
export function portOf(pad: ShipState, ships: readonly ShipState[], designs: Designs): ShipState | null {
  return ships.find((s) => designs(s.design)?.can?.tower && (s.port ?? []).includes(pad.id)) ?? null
}

// The pads a tower would open over: up to two finished pads within reach, nearest first
export function portPads(tower: V, ships: readonly ShipState[], designs: Designs): ShipState[] {
  const d = (s: V) => Math.hypot(s.x - tower.x, s.y - tower.y, s.z - tower.z)
  return ships
    .filter((s) => finished('pad', s, designs) && d(s) <= PORT_REACH)
    .sort((a, b) => d(a) - d(b))
    .slice(0, 2)
}
