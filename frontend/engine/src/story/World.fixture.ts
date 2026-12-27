import { readdirSync, readFileSync } from 'node:fs'
import type { Block, Blocks, Contract, ShipDesign, WorldPackage } from './World.ts'

// The world package beside the server, as the engine's tests read it
const root = new URL('../../../../backend/features/game/packages/world/', import.meta.url)
const read = <T>(path: string): T => JSON.parse(readFileSync(new URL(path, root), 'utf8')) as T
const all = <T extends { id: string }>(folder: string): Record<string, T> =>
  Object.fromEntries(readdirSync(new URL(`${folder}/`, root)).map((f) => read<T>(`${folder}/${f}`)).map((x) => [x.id, x]))

export const blocks: Blocks = all<Block>('blocks')
const designs = all<ShipDesign>('designs')
export const contracts = all<Contract>('contracts')
export const design = (id: string): ShipDesign | undefined => designs[id]
export const world: WorldPackage = { world: read<WorldPackage['world']>('world.json'), blocks, designs, contracts }
