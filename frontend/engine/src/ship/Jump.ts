import { wordsOf, type Say } from '../story/Words.ts'
import type { Jump } from '../story/World.ts'
import type { Globe } from '../voxel/Bodies.ts'

// The jump drive (forge 360 V27; the play design's road off the moon: jump
// drives need what the moon alone does not give). A ship fitted with one
// (game.fitDrive, Ship.jump) jumps from its cockpit between the moon and the
// planet with air, spending some of its battery: it comes out some way
// above the other body's top, where the outpost and the cabin stand, and the
// pilot saves the new place with game.flyShip as any flight does.

export interface Vec3 {
  x: number
  y: number
  z: number
}

// Where a ship at p comes out: over the planet when it is nearer the moon,
// over the moon when nearer the planet
export function jumpTarget(p: Vec3, moonRadius: number, planet: Globe, jump: Jump): { at: Vec3; to: 'planet' | 'moon' } {
  const toMoon = Math.hypot(p.x, p.y, p.z)
  const toPlanet = Math.hypot(p.x - planet.x, p.y - planet.y, p.z - planet.z)
  if (toMoon <= toPlanet) return { at: { x: planet.x + 6, y: planet.y + planet.radius + jump.height, z: planet.z + 6 }, to: 'planet' }
  return { at: { x: 6, y: moonRadius + jump.height, z: 6 }, to: 'moon' }
}

export type JumpCheck = { ok: true } | { ok: false; why: string }

// Whether a ship may jump now: a drive fitted and enough charge
export function canJump(s: { jump?: boolean } | null | undefined, charge: number, jump: Jump | undefined, say: Say<'ships'> = wordsOf('ships')): JumpCheck {
  if (!s?.jump) return { ok: false, why: say('noDrive') }
  if (!jump) return { ok: false, why: say('nowhere') }
  if (charge < jump.charge - 1e-9) return { ok: false, why: say('noCharge', { percent: Math.round(jump.charge * 100) }) }
  return { ok: true }
}
