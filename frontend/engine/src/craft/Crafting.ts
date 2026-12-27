import { aName, type Recipe } from '../story/World.ts'
import type { Held, Making, PackLike } from './Making.ts'
import { listed } from './Making.ts'
import { wordsOf, type Say } from '../story/Words.ts'

// Crafting at a field bench (forge 360 V14): a bench makes tools, one after
// another, from what the pack holds. The server decides (game.craft); this
// says what comes next and what is short.

// What the bench offers next: the first not made yet, or null (one whose
// manual is not found yet is not offered)
export function nextRecipe(m: Making, tools: Held, manuals?: Held): Recipe | null {
  return m.at('bench').find((r) => !tools?.[r.tool ?? ''] && (!r.manual || manuals?.[r.manual]) && (!r.after || tools?.[r.after])) ?? null
}

// Whether a manual still to be found would teach the bench more
export function moreToLearn(m: Making, manuals?: Held): boolean {
  return m.at('bench').some((r) => r.manual && !manuals?.[r.manual])
}

// Why a recipe cannot be made from a pack yet, or '' when it can. What
// nobody finds lying about says how to come by it
export function missing(m: Making, r: Recipe, pack: PackLike | null | undefined, say: Say<'making'> = wordsOf('making')): string {
  const short = m.short(pack, r.takes)
  if (!short.length) return ''
  const rare = short.find((id) => m.materials[id]?.how && m.held(pack, id) === 0)
  if (rare) return say('rare', { what: aName(r.title), part: m.amount(rare, r.takes[rare]), how: m.materials[rare].how! })
  return say('takes', { what: aName(r.title), takes: listed(m.each(r.takes)) })
}

// How digging on foot goes with the tools held: the largest brush (m) and
// the seconds between bites while the button is held
export interface DigLimits {
  maxBrush: number
  repeat: number
  name: string
}

export function digLimits(m: Making, tools: Held, say: Say<'world'> = wordsOf('world')): DigLimits {
  const t = m.digger(tools)
  return t ? { maxBrush: t.digs.bite, repeat: t.digs.every, name: t.title } : { maxBrush: 1.25, repeat: 0.35, name: say('byHand') }
}
