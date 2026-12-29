import type { ContractList, Progress } from '../outpost/Outpost.ts'
import type { LineDef, LoreDef, SceneDef, StoryStepDef } from './Package.ts'
import type { AssetDef, ModelDef } from './Props.ts'

// A world of a game (backend/features/game/story/World.go): what its ships
// and buildings are made of and can do, and the jobs its outpost gives, as
// the game.package query gives them. The server has checked it. The engine
// asks what a design can do and what a block does, never which it is.
export interface WorldPackage {
  world?: World
  blocks?: Blocks
  designs?: Readonly<Record<string, ShipDesign>>
  contracts?: Readonly<Record<string, Contract>>
  materials?: Readonly<Record<string, Material>>
  recipes?: Readonly<Record<string, Recipe>>
  tools?: Readonly<Record<string, Tool>>
  // what the world says in its own words, and the steps it leads players through
  scenes?: Readonly<Record<string, SceneDef>>
  lines?: Readonly<Record<string, LineDef>>
  steps?: Readonly<Record<string, StoryStepDef>>
  // what a player may learn of it, and what that looks like
  lore?: Readonly<Record<string, LoreDef>>
  models?: Readonly<Record<string, ModelDef>>
  assets?: Readonly<Record<string, AssetDef>>
}

// How the world is made beside its moon, and what there is in it (the server's
// story/Land.go says what each number is). What is left out is not there.
export interface World {
  goals?: string // the line whose steps it shows
  outpost?: { name: string; title: string; line?: string; contracts?: readonly string[] }
  planet?: Planet
  asteroids?: Asteroids
  wrecks?: Wrecks
  crop?: Crop
  herd?: Herd
  fish?: { title: string; food: number }
  surge?: Surge
  turret?: Turret
  body?: Body
  jump?: Jump
  landing?: Landing
}

// A planet with air: metres, its centre from the moon's
export interface Planet {
  at: readonly [number, number, number]
  radius: number
  hills: number
  soil: number
  air: number
  color: string
  sea?: number // how far below its mean ground the water stands
}

export interface Asteroids {
  least: number // m, the smallest one's radius
  most: number
  from: number // m above the moon's highest ground
  to: number
  ore: number // the share of their rock that is ore
  pull: number // m/s², at the least
}

export interface Wrecks {
  design: string
  count: number
  near: number // degrees from the moon's pole
  far: number
  work: number // seconds to tear a block off by hand
  gives: Amounts
  finds?: readonly { block: number; gives?: Amounts; manual?: string; says: string }[]
}

export interface Crop {
  title: string
  ripe: number // seconds
  apart: number // m
  food: number // rations
}

export interface Herd {
  title: string
  groups: number
  each: number
  food: number // rations
  back: number // seconds until one taken is there again
}

export interface Surge {
  title: string
  every: number // seconds
  lasts: number // seconds
  drones: number
  hit: number // health
  gives: Amounts
}

export interface Turret {
  range: number // m
  every: number // seconds between shots
}

// What a player's body needs: air, food and health are each from 0 to 100
export interface Body {
  air: number // seconds a full suit lasts
  refill: number // a second, where there is air
  fed: number // minutes from full to empty
  ration: number
  choke: number // health a second without air
  starve: number // health a second without food
  recover: number // health a second
}

export interface Jump {
  charge: number // the share of a battery it takes
  height: number // m above the other body's top
}

export interface Landing {
  height: number // m
  seconds: number
}

// How much of each material, by its id: m³ of what is measured, a count of the rest
export type Amounts = Readonly<Record<string, number>>

// What is dug, refined or made
export interface Material {
  id: string
  title: string // one of it, or some: spring, brass
  many?: string // several of it; else its title
  // the ground, a vein through the rock and what is made in bulk are m³ and
  // take room; a part, which blocks are made of and a store keeps, and a
  // thing are counted and take none
  kind: 'ground' | 'vein' | 'bulk' | 'part' | 'thing'
  order: number // its place in a list; of a vein, also the pattern it runs by
  color?: string // of a vein, in the ground
  found?: Readonly<Partial<Record<BodyKind, number>>> // of a vein: its share of the rock
  most?: number // how many can be carried
  how?: string // how to come by it, told to who has none
  fuel?: { takes: number; rate: number } // burns under a forge's load: m³ of it, times as fast
  fits?: { thrust?: number; most?: number; jump?: boolean } // what one does fitted to a ship
}
export type BodyKind = 'moon' | 'asteroid' | 'planet'

// What is made of what, and where
export interface Recipe {
  id: string
  title: string
  at: 'bench' | 'forge' | 'fabricator' | 'refinery'
  order: number // its place among those made there
  takes: Amounts // for one; at a forge and a refinery, for a m³
  gives?: Amounts
  tool?: string // what a bench makes
  seconds?: number // how long one takes, at a forge a m³
  load?: string // what is put in a forge for it
  plain?: boolean // what a forge makes when it is not said
  least?: number // m³ worth putting in a forge
  manual?: string // the manual that teaches it
  after?: string // the tool it is made from
  // what the player is told; {load} and {gives} are the amounts, and {<material>} what it takes of another
  starts?: string
  made?: string
}

// What having a tool changes
export interface Tool {
  id: string
  title: string
  line: string // what it does, after "it"
  digs?: { bite: number; every: number; power: number } // m at the widest, seconds between bites, times bare hands
  air?: number // seconds of air a suit holds with it
  scans?: { range: number } // m its pulse reaches
  guards?: boolean // set down, it shoots what comes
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
  static?: boolean // a building, never flown; the walker cannot pass its blocks but for doors
  lift?: number // the share of its holds its stock thrusters lift (kits add their boost), up to full
  crew?: number
  chip?: boolean // laid out from an earned design chip; each block costs components (ship/Blueprint.ts)
  needsBay?: boolean // laid out on a finished bay floor
  launchesFrom?: string // tower, launched only through an open port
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
  burns?: Amounts // of a tower: what opening a port burns, from storage near
}

export interface Contract {
  id: string
  title: string
  description: string
  skill: string
  xp: number
  // what the ship must bring, the design the job needs, the design it unlocks
  needs?: { complete?: boolean; jump?: boolean; hold?: Amounts; pack?: Amounts } // jump, a jump drive fitted; hold and pack, what the ship and the player bring
  design?: string
  unlocks?: string
  // a job of the job board, done again and again, and the level of its skill it needs
  job?: boolean
  level?: number
}

// The designs of the world being played, by id
export type Designs = (id: string) => ShipDesign | undefined

// What a design is called in a sentence
export function nameOf(designs: Designs, id: string): string {
  return designs(id)?.title.toLowerCase() ?? id
}

// A name with its article: a raft, an old boat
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
