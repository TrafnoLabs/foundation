import type { ContractList, Progress } from '../outpost/Outpost.ts'

// A world of a game (backend/features/game/story/World.go): what its ships
// and buildings are made of and can do, and the jobs its outpost gives, as
// the game.package query gives them. The server has checked it. The engine
// asks what a design can do and what a block does, never which it is.
export interface WorldPackage {
  world?: { outpost?: { name: string; title: string; line?: string; contracts?: readonly string[] } }
  blocks?: Blocks
  designs?: Readonly<Record<string, ShipDesign>>
  contracts?: Readonly<Record<string, Contract>>
}

// A type of block
export interface Block {
  id: string
  title: string
  mass: number // kg
  color: string
  glow?: string
  shape?: 'slab' | 'glass' | 'frame' | 'bed' | 'bench' | 'furnace' | 'desk' // left out, a box
  does?: 'seat' | 'thrust' | 'turn' | 'store' | 'power' | 'hold' | 'refine' // left out, nothing
  cost?: Readonly<Record<string, number>> // the components one takes in a chip design
  assembled?: boolean // whether an assembler makes it
}
export type Blocks = Readonly<Record<string, Block>>

export interface DesignBlock {
  type: string // a block's id
  at: [number, number, number]
  push?: 'up' | 'down' | 'forward' | 'back' | 'left' | 'right'
}

export interface ShipDesign {
  id: string
  title: string
  description: string
  blockSize: number
  blocks: DesignBlock[]
  static?: boolean // V13: a building, never flown; the walker cannot pass its blocks but for doors
  lift?: number // V25: the share of its holds its stock thrusters lift (kits add their boost), up to full
  crew?: number
  chip?: boolean // V31: laid out from an earned design chip; each block costs components (ship/Blueprint.ts)
  needsBay?: boolean // V34: laid out on a finished bay floor
  launchesFrom?: string // V40: tower, launched only through an open spaceport
  ground?: string // air, for a building that stands where there is air
  opens?: { with?: readonly string[]; skill?: string; level?: number; says: string } // when a player may build it; left out, always
  can?: Readonly<Partial<Record<UseName, Use>>>
}

// What a building can do for people
export type UseName = 'bed' | 'bench' | 'forge' | 'fabricator' | 'store' | 'assembler' | 'arms' | 'bay' | 'pad' | 'tower'
export interface Use {
  at?: string // the block it is done at
  alone?: boolean // needs that block alone; else the whole building
  power?: string // a block it runs on
  load?: number // of a forge: m³ at a time
  rate?: number // of a forge: how many times as fast
  fed?: boolean // of a forge: takes its load from storage near
}

export interface Contract {
  id: string
  title: string
  description: string
  skill: string
  xp: number
  // V8: what the ship must bring, the design the job needs, the design it unlocks
  needs?: { complete?: boolean; iron?: number; ore?: number; rock?: number; jump?: boolean; parts?: Record<string, number> } // V28: jump, a jump drive fitted; V31: parts, components from the pack
  design?: string
  unlocks?: string
  // V11: a job of the job board, done again and again, and the level of its skill it needs
  job?: boolean
  level?: number
}

// The designs of the world being played, by id
export type Designs = (id: string) => ShipDesign | undefined

// What a design is called in a sentence: the ore barge
export function nameOf(designs: Designs, id: string): string {
  return designs(id)?.title.toLowerCase() ?? id
}

// A name with its article: a skiff, an ore barge
export const aName = (name: string): string => `${/^[aeiou]/i.test(name) ? 'an' : 'a'} ${name}`

// Whether a ship's or building's design can do something, and all of it stands
export function finished(use: UseName, s: { design: string; placed: readonly number[]; blocks: number }, designs: Designs): boolean {
  return !!designs(s.design)?.can?.[use] && s.placed.length >= s.blocks
}

// Whether a player may build a design yet, as game.startShip decides it
export function opened(d: ShipDesign, p: Progress | null | undefined): boolean {
  const o = d.opens
  if (!o) return true
  if ([d.id, ...(o.with ?? [])].some((id) => p?.unlocked?.[id])) return true
  return !!o.skill && !!p && (p.levels?.[o.skill] ?? 1) >= (o.level ?? 1)
}

// The outpost's giver and their contracts, in the order they offer them
export function contractList(p: WorldPackage | null | undefined): ContractList | null {
  const o = p?.world?.outpost
  if (!o) return null
  return { giver: { name: o.name, title: o.title, line: o.line ?? '' }, contracts: (o.contracts ?? []).flatMap((id) => p.contracts?.[id] ?? []) }
}
