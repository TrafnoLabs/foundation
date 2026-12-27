import type { Making, PackLike } from '../craft/Making.ts'
import type { Amounts, Blocks } from '../story/World.ts'

// Blueprints from design chips (forge 360 V31; ships from blocks, the user,
// 2026-11-27, who chose blueprints first): a design earned as a chip lays
// its outline out as a ghost, and each block costs materials from the pack
// as it is placed. The server decides (game.placeBlock, each block's cost
// in the game's package); this module says what a block costs and what is
// short. Older designs' blocks stay free until free building replaces them.

export type Cost = Amounts

// What a block of a ship costs: nothing unless the ship keeps chip types
// (V37: or nothing when the pack carries that block finished)
export function blockCost(blocks: Blocks, types: readonly string[] | undefined, index: number, pack?: PackLike | null): { type: string; cost: Cost; finished?: boolean } | null {
  const type = types?.[index]
  if (!type) return null
  return (pack?.blocks?.[type] ?? 0) >= 1 ? { type, cost: {}, finished: true } : { type, cost: blocks[type]?.cost ?? {} }
}

// A cost in words, the plainest first: "3 steel plates, 2 copper wire"
export function costLine(m: Making, cost: Cost): string {
  return m.each(cost).join(', ')
}

// The whole bill for a chip ship's blocks still to place
export function billFor(blocks: Blocks, types: readonly string[] | undefined, placed: readonly number[]): Cost {
  const bill: Record<string, number> = {}
  const done = new Set(placed)
  types?.forEach((t, i) => {
    if (done.has(i)) return
    for (const [k, n] of Object.entries(blocks[t]?.cost ?? {})) bill[k] = (bill[k] ?? 0) + n
  })
  return bill
}
