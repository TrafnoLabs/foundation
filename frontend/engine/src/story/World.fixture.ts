import { readdirSync, readFileSync } from 'node:fs'
import { Making } from '../craft/Making.ts'
import { groundOf } from '../voxel/Bodies.ts'
import type { LineDef, LoreDef, SceneDef, StoryStepDef } from './Package.ts'
import type { Block, Blocks, Contract, Material, Recipe, ShipDesign, Tool, WorldPackage } from './World.ts'

// The world package beside the server, as the engine's tests read it
const root = new URL('../../../../backend/features/game/packages/salt/', import.meta.url)
const read = <T>(path: string): T => JSON.parse(readFileSync(new URL(path, root), 'utf8')) as T
const all = <T extends { id: string }>(folder: string): Record<string, T> =>
  Object.fromEntries(readdirSync(new URL(`${folder}/`, root)).map((f) => read<T>(`${folder}/${f}`)).map((x) => [x.id, x]))

export const blocks: Blocks = all<Block>('blocks')
const designs = all<ShipDesign>('designs')
export const contracts = all<Contract>('contracts')
export const design = (id: string): ShipDesign | undefined => designs[id]
export const world: WorldPackage = { world: read<WorldPackage['world']>('world.json'), blocks, designs, contracts, materials: all<Material>('materials'), recipes: all<Recipe>('recipes'), tools: all<Tool>('tools'), scenes: all<SceneDef>('story/scenes'), lines: all<LineDef>('story/lines'), steps: all<StoryStepDef>('story/steps'), lore: all<LoreDef>('lore') }
export const making = new Making(world)
export const about = world.world!
export const ground = groundOf(world, making.veins)
