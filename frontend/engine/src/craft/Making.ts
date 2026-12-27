import { aName, type Amounts, type Material, type Recipe, type Tool, type WorldPackage } from '../story/World.ts'
import type { Vein } from '../voxel/Types.ts'

// What a world gives and what is made of it: its game's materials, recipes
// and tools (backend/features/game/story/Making.go). The server decides
// every one of them; what is here tells the player where they stand.

// What a player carries, as the server keeps it: veins under minerals,
// parts under parts, finished blocks by type, everything else by its id
export interface PackLike {
  dust?: number
  rock?: number
  minerals?: Amounts
  parts?: Amounts
  blocks?: Amounts
  capacity: number
}

export type Held = Readonly<Record<string, boolean>> | undefined

export const round3 = (n: number): number => Math.round(n * 1000) / 1000

const BLOCK = 'block:'

export class Making {
  readonly materials: Readonly<Record<string, Material>>
  readonly tools: Readonly<Record<string, Tool>>
  readonly veins: readonly Vein[]
  private readonly recipes: readonly Recipe[]

  constructor(p?: WorldPackage | null) {
    this.materials = p?.materials ?? {}
    this.tools = p?.tools ?? {}
    this.recipes = Object.values(p?.recipes ?? {}).sort((a, b) => a.order - b.order || a.id.localeCompare(b.id))
    this.veins = Object.values(this.materials)
      .filter((m) => m.kind === 'vein')
      .sort((a, b) => a.order - b.order)
      .map((m) => ({ id: m.id, order: m.order, tint: linear(m.color ?? '#ffffff'), found: m.found ?? {} }))
  }

  // What is made somewhere, in its order
  at(where: Recipe['at']): readonly Recipe[] {
    return this.recipes.filter((r) => r.at === where)
  }

  // Whether it is measured in m³ and takes room
  room(id: string): boolean {
    const kind = this.materials[id]?.kind
    return kind === 'ground' || kind === 'vein' || kind === 'bulk'
  }

  // The ids of amounts, by their materials' order
  inOrder(of: Readonly<Record<string, unknown>>): string[] {
    return Object.keys(of).sort((a, b) => (this.materials[a]?.order ?? 0) - (this.materials[b]?.order ?? 0) || a.localeCompare(b))
  }

  // What several of a material, or of a finished block, are called
  several(id: string): string {
    if (id.startsWith(BLOCK)) return `finished ${id.slice(BLOCK.length)}`
    return this.materials[id]?.many ?? this.materials[id]?.title ?? id
  }

  // So much of a material in words: 2 m³ of ore, a jump coil, 3 steel plates
  amount(id: string, n: number, of = ' of'): string {
    if (this.room(id)) return `${round3(n)} m³${of} ${this.several(id)}`
    return n === 1 && this.materials[id] ? aName(this.materials[id].title) : `${round3(n)} ${this.several(id)}`
  }

  // Amounts in words, in their order
  each(of: Amounts, short = false): string[] {
    return this.inOrder(of).map((id) => this.amount(id, of[id], short ? '' : ' of'))
  }

  // How much a pack holds of a material or a finished block
  held(pack: PackLike | null | undefined, id: string): number {
    if (!pack) return 0
    if (id.startsWith(BLOCK)) return pack.blocks?.[id.slice(BLOCK.length)] ?? 0
    const kind = this.materials[id]?.kind
    const of = (kind === 'vein' ? pack.minerals : kind === 'part' ? pack.parts : pack) as Amounts | undefined
    return of?.[id] ?? 0
  }

  // A pack with some more, or less, of its materials
  changed<P extends PackLike>(pack: P, change: Amounts): P {
    const out = { ...pack }
    for (const [id, n] of Object.entries(change)) {
      const now = Math.max(0, round3(this.held(out, id) + n))
      const kind = this.materials[id]?.kind
      if (id.startsWith(BLOCK)) out.blocks = { ...out.blocks, [id.slice(BLOCK.length)]: now }
      else if (kind === 'vein') out.minerals = { ...out.minerals, [id]: now }
      else if (kind === 'part') out.parts = { ...out.parts, [id]: now }
      else Object.assign(out, { [id]: now })
    }
    return out
  }

  // A pack once what something takes is out of it
  without<P extends PackLike>(pack: P, takes: Amounts): P {
    return this.changed(pack, Object.fromEntries(Object.entries(takes).map(([id, n]) => [id, -n])))
  }

  // The room what a pack holds takes, m³
  used(pack: PackLike | null | undefined): number {
    return Object.keys(this.materials).reduce((sum, id) => sum + (this.room(id) ? this.held(pack, id) : 0), 0)
  }

  // The room some amounts take, m³
  roomOf(of: Amounts): number {
    return Object.entries(of).reduce((sum, [id, n]) => sum + (this.room(id) ? n : 0), 0)
  }

  // What of some amounts a pack is short of
  short(pack: PackLike | null | undefined, of: Amounts): string[] {
    return this.inOrder(of).filter((id) => this.held(pack, id) < of[id] - 1e-6)
  }

  // What is held, a word or two each: dust and rock always, then the rest there is of any
  holdings(held: (id: string) => number): string[] {
    const ids = ['dust', 'rock', ...KINDS.flatMap((kind) => this.inOrder(this.materials).filter((id) => this.materials[id].kind === kind && id !== 'dust' && id !== 'rock' && held(id) > 0))]
    return ids.map((id) => `${this.several(id)} ${this.room(id) || !this.materials[id] ? held(id).toFixed(2) : held(id)}`)
  }

  // The tools held that do something
  private having<K extends keyof Tool>(tools: Held, does: K): (Tool & Required<Pick<Tool, K>>)[] {
    return Object.values(this.tools).filter((t) => tools?.[t.id] && t[does]) as (Tool & Required<Pick<Tool, K>>)[]
  }

  // The strongest tool held to dig with
  digger(tools: Held) {
    return this.having(tools, 'digs').sort((a, b) => b.digs.power - a.digs.power)[0]
  }

  // The farthest-reaching scanner held
  scanner(tools: Held) {
    return this.having(tools, 'scans').sort((a, b) => b.scans.range - a.scans.range)[0]
  }

  // A tool held that is set down to guard
  guard(tools: Held) {
    return this.having(tools, 'guards')[0]
  }

  // Seconds of air a suit holds with the tools held; 0 when none adds any
  air(tools: Held): number {
    return Math.max(0, ...this.having(tools, 'air').map((t) => t.air))
  }

  // What a pack holds that fits a ship and adds thrust, or lets it jump
  fitting(pack: PackLike | null | undefined, does: 'thrust' | 'jump'): Material | undefined {
    return this.fitters(does).find((m) => this.held(pack, m.id) >= 1)
  }
  fitters(does: 'thrust' | 'jump'): Material[] {
    return Object.values(this.materials).filter((m) => m.fits?.[does]).sort((a, b) => a.order - b.order)
  }
}

const KINDS: readonly Material['kind'][] = ['ground', 'bulk', 'thing', 'vein', 'part']

// A game with nothing to dig or make, before its package has come
export const NOTHING = new Making()

// What a recipe says, its amounts filled in
export function told(text: string, amounts: Readonly<Record<string, string | number>>): string {
  return text.replace(/\{(\w+)\}/g, (all, key: string) => String(amounts[key] ?? all))
}

// So many of something: 1 pad, 3 pads
export const several = (n: number, what: string): string => `${n} ${what}${n === 1 ? '' : 's'}`

const FEW = ['no', 'one', 'two', 'three', 'four', 'five', 'six', 'seven', 'eight', 'nine', 'ten']

// So many of something in words: one ration, three rations
export function counted(n: number, what: string): string {
  return `${FEW[n] ?? n} ${what}${n === 1 ? '' : 's'}`
}

export const sentence = (words: string): string => words.charAt(0).toUpperCase() + words.slice(1)

// Words as a list: a, b and c
export function listed(words: readonly string[], or = 'and'): string {
  return words.length < 2 ? words.join('') : `${words.slice(0, -1).join(', ')} ${or} ${words[words.length - 1]}`
}

// A colour such as #9b7fc4 as linear RGB, as the ground is lit
function linear(color: string): [number, number, number] {
  const n = parseInt(color.slice(1), 16)
  return [n >> 16, (n >> 8) & 255, n & 255].map((v) => (v / 255 <= 0.04045 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4)) as [number, number, number]
}

