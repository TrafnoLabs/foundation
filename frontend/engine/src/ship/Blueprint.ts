// Blueprints from design chips (forge 360 V31; ships from blocks, the user,
// 2026-11-27, who chose blueprints first): a design earned as a chip (the
// cutter, from the quartermaster's cutter-chip contract) lays its outline
// out as a ghost, and each block costs components refined at a forge (V30),
// taken from the pack as it is placed. The server decides (game.placeBlock,
// each block's cost in the game's package); this module says what a block costs and what is short.
// Older designs' blocks stay free until free building replaces them.

import type { Part } from '../craft/Forge.ts'
import type { Blocks } from '../story/World.ts'
import { PART_NAMES } from '../craft/Forge.ts'

export type Cost = Partial<Record<Part, number>>

// What a block of a ship costs: nothing unless the ship keeps chip types
// (V37: or nothing when the pack carries that block finished)
export function blockCost(blocks: Blocks, types: readonly string[] | undefined, index: number, pack?: Partial<Record<string, number>>): { type: string; cost: Cost; finished?: boolean } | null {
  const type = types?.[index]
  if (!type) return null
  return (pack?.[type] ?? 0) >= 1 ? { type, cost: {}, finished: true } : { type, cost: blocks[type]?.cost ?? {} }
}

// The parts a pack is short of for a cost, by name
export function shortOf(parts: Partial<Record<Part, number>> | undefined, cost: Cost): Part[] {
  return (Object.keys(cost) as Part[]).filter((k) => (parts?.[k] ?? 0) < (cost[k] ?? 0)).sort()
}

// A cost in words, the plainest parts first: "3 steel plates, 2 copper wire"
export function costLine(cost: Cost): string {
  return (Object.keys(PART_NAMES) as Part[]).filter((k) => cost[k]).map((k) => `${cost[k]} ${PART_NAMES[k]}`).join(', ')
}

// The parts a pack keeps once a cost is paid
export function pay(parts: Partial<Record<Part, number>> | undefined, cost: Cost): Partial<Record<Part, number>> {
  const out = { ...parts }
  for (const [k, n] of Object.entries(cost) as [Part, number][]) out[k] = Math.max(0, (out[k] ?? 0) - n)
  return out
}

// The whole bill for a chip ship's blocks still to place
export function billFor(blocks: Blocks, types: readonly string[] | undefined, placed: readonly number[]): Cost {
  const bill: Cost = {}
  const done = new Set(placed)
  types?.forEach((t, i) => {
    if (done.has(i)) return
    for (const [k, n] of Object.entries(blocks[t]?.cost ?? {}) as [Part, number][]) bill[k] = (bill[k] ?? 0) + n
  })
  return bill
}
