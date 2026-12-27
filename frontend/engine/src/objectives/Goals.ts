import { goal } from '../story/Condition.ts'
import type { WorldPackage } from '../story/World.ts'
import type { Making, PackLike } from '../craft/Making.ts'
import type { Progress } from '../outpost/Outpost.ts'
import type { ShipState } from '../ship/Ship.ts'
import { inOrder, type Step } from './Steps.ts'

// The goals of a world: the line of steps its game shows, each reached when
// its own condition holds of what the server already keeps (the pack, the
// world's ships, the player's progress) and what this window saw (walking,
// flying). Nothing of it is stored.

export interface GoalsInput {
  walked: boolean
  flown: boolean
  pack: (PackLike & { food?: number }) | null
  ships: readonly ShipState[]
  progress: Progress | null
}

export function goalsOf(p: WorldPackage | null, making: Making, i: GoalsInput): { title: string; steps: Step[] } {
  const line = p?.lines?.[p.world?.goals ?? '']
  if (!line) return { title: '', steps: [] }
  const laid: Record<string, boolean> = {}
  const built: Record<string, boolean> = {}
  for (const s of i.ships) {
    laid[s.design] = true
    built[s.design] ||= s.placed.length >= (p?.designs?.[s.design]?.blocks.length ?? Infinity)
  }
  const pack: Record<string, number> = {}
  const hold: Record<string, number> = {}
  for (const id of Object.keys(p?.materials ?? {})) {
    pack[id] = making.held(i.pack, id)
    hold[id] = i.ships.reduce((sum, s) => sum + (s.cargo?.[id] ?? 0), 0)
  }
  const state = { walked: i.walked, flown: i.flown, laid, built, handedIn: i.progress?.done ?? {}, pack, hold, food: i.pack?.food ?? 0 }
  const steps = line.steps.flatMap((id) => {
    const s = p?.steps?.[id]
    return s ? [{ id, title: s.title, how: s.how, done: goal(s.reached ?? 'false')(state) }] : []
  })
  return { title: line.title, steps: inOrder(steps) }
}
