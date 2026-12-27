import type { Recipe } from '../story/World.ts'
import { missing } from './Crafting.ts'
import type { Making, PackLike } from './Making.ts'
import { wordsOf, type Say } from '../story/Words.ts'

// A building's fabricator (forge 360 V23): powered, it makes one thing at a
// time from what the pack holds, and takes a while over it. The server
// decides (game.fabricate, game.takeFabricated); this only tells the
// player where the fabricator stands.

// The keys that start what a fabricator makes, in its recipes' order
export const FAB_KEYS = ['U', 'I', 'M'] as const

export interface FabState {
  item: string // a recipe's id
  at: number // Unix ms the work began
}

// Milliseconds left until it is done, 0 when it is
export function fabLeft(m: Making, f: FabState, now: number): number {
  return Math.max(0, (recipeOf(m, f.item)?.seconds ?? 0) * 1000 - (now - f.at))
}

export function recipeOf(m: Making, item: string): Recipe | undefined {
  return m.at('fabricator').find((r) => r.id === item)
}

export type FabAction =
  | { kind: 'make'; recipe: Recipe }
  | { kind: 'wait'; seconds: number }
  | { kind: 'take'; recipe: Recipe }
  | { kind: 'none'; why: string }

// What a recipe's key does at a fabricator now
export function fabAction(m: Making, f: FabState | null | undefined, pack: PackLike | null, powered: boolean, now: number, r: Recipe, say: Say<'making'> = wordsOf('making'), power = 'power source'): FabAction {
  if (f) {
    const left = fabLeft(m, f, now)
    if (left > 0) return { kind: 'wait', seconds: Math.ceil(left / 1000) }
    const done = recipeOf(m, f.item)
    if (!done) return { kind: 'none', why: say('fabricatorUnknown') }
    const full = Object.entries(done.gives ?? {}).find(([id, n]) => m.materials[id]?.most && m.held(pack, id) + n > m.materials[id].most)
    if (full) return { kind: 'none', why: say('most', { most: m.amount(full[0], m.materials[full[0]].most!) }) }
    return { kind: 'take', recipe: done }
  }
  if (!powered) return { kind: 'none', why: say('noPower', { power }) }
  const why = missing(m, r, pack, say)
  return why ? { kind: 'none', why } : { kind: 'make', recipe: r }
}
