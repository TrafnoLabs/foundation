import type { Amounts, Recipe, ShipDesign } from '../story/World.ts'
import { listed, round3, type Making, type PackLike } from './Making.ts'
import { wordsOf, type Say } from '../story/Words.ts'

// A building's forge (forge 360 V20): a load of what is dug goes in, one
// kind at a time, and comes out a while later as what its recipe gives,
// into the pack or down a chute into storage (V36). A fuel in the pack
// makes a load faster (V33). The server decides (game.smelt,
// game.takeIngots); this only tells the player where the forge stands.

export const FORGE_LOAD = 2 // m³ a forge takes at a time when its design does not say

export interface ForgeState {
  ore: number // m³ in the forge, whatever it is
  at: number // Unix ms the load went in
  kind?: string // V30: a recipe's load; left out, the plain one's
  rate?: number // V33: how many times as fast it is done
}

// The recipe a load is for; none named, the plain one
export function forging(m: Making, load?: string): Recipe | undefined {
  return m.at('forge').find((r) => (load ? r.load === load : r.plain))
}

// Milliseconds a load takes
export function smeltMs(r: Recipe | undefined, load: number, rate = 1): number {
  return ((r?.seconds ?? 0) * 1000 * load) / rate
}

// Milliseconds left until the forge's load is ready, 0 when it is
export function smeltLeft(m: Making, f: ForgeState, now: number): number {
  return Math.max(0, smeltMs(forging(m, f.kind), f.ore, f.rate) - (now - f.at))
}

// What a load gives, as the server counts it
export function given(m: Making, r: Recipe, load: number): { what: string; count: number } {
  const [what, per] = Object.entries(r.gives ?? {})[0] ?? ['', 0]
  return { what, count: m.room(what) ? round3(load * per) : Math.floor(load * per + 1e-6) }
}

// What a load takes, with what goes in beside it
export function taken(m: Making, r: Recipe, load: number): Amounts {
  return Object.fromEntries(Object.entries(r.takes).map(([id, n]) => [id, id === r.load ? load : m.room(id) ? round3(load * n) : Math.ceil(load * n - 1e-6)]))
}

const alone = (r: Recipe) => Object.keys(r.takes).length === 1

// The most of a load up to cap: thousandths, as the server cuts it
const cut = (n: number, cap: number) => Math.floor(Math.min(n, cap) * 1000 + 1e-6) / 1000

// What the forge takes next from a pack: the plain load first, then what
// the pack holds most of, then what takes something beside it
export function nextLoad(m: Making, pack: PackLike | null, cap = FORGE_LOAD): { what: Recipe; load: number } | null {
  const loads = m.at('forge').map((what) => ({ what, load: cut(Math.min(...Object.entries(what.takes).map(([id, n]) => m.held(pack, id) / n)), cap), held: m.held(pack, what.load ?? '') }))
  const rank = (r: Recipe) => (r.plain ? 0 : alone(r) ? 1 : 2)
  return loads.filter((l) => l.load > 0.001 && l.load >= (l.what.least ?? 0)).sort((a, b) => rank(a.what) - rank(b.what) || (alone(a.what) ? b.held - a.held : 0))[0] ?? null
}

// The fuel a pack holds enough of for a load
export function fuelIn(m: Making, pack: PackLike | null) {
  return Object.values(m.materials)
    .sort((a, b) => a.order - b.order)
    .find((x) => x.fuel && m.held(pack, x.id) >= x.fuel.takes)
}

// What U at the forge does now, given the forge and the pack
export type ForgeAction =
  | { kind: 'smelt'; recipe: Recipe; load: number; fuel?: string; fromStock?: boolean } // V36: fed from storage
  | { kind: 'wait'; seconds: number }
  | { kind: 'take'; recipe: Recipe; what: string; count: number }
  | { kind: 'none'; why: string }

// V35: what a building's forge takes, m³ at a time, and how many times as
// fast it works (its design's can.forge)
export interface ForgeSpec {
  cap: number
  rate: number
}
export function forgeSpec(design: ShipDesign | undefined): ForgeSpec {
  const f = design?.can?.forge
  return { cap: f?.load ?? FORGE_LOAD, rate: f?.rate ?? 1 }
}

export function forgeAction(m: Making, f: ForgeState | null | undefined, pack: PackLike | null, now: number, spec: ForgeSpec = forgeSpec(undefined), stock?: Amounts, say: Say<'making'> = wordsOf('making')): ForgeAction {
  if (f) {
    const left = smeltLeft(m, f, now)
    if (left > 0) return { kind: 'wait', seconds: Math.ceil(left / 1000) }
    const recipe = forging(m, f.kind)
    if (!recipe) return { kind: 'none', why: say('forgeUnknown') }
    const out = given(m, recipe, f.ore)
    if (pack && !stock && m.room(out.what) && m.used(pack) + out.count > pack.capacity + 1e-4) return { kind: 'none', why: say('noRoom', { what: m.several(out.what) }) }
    return { kind: 'take', recipe, ...out }
  }
  const next = nextLoad(m, pack, spec.cap)
  // V36: with nothing in the pack, a refinery's storage feeds it
  const fed = !next && stock ? stockLoad(m, stock, spec.cap) : null
  const load = next ?? fed
  if (!load) return { kind: 'none', why: say('forgeNeeds', { what: wanted(m) || say('diggable') }) }
  const fuel = fuelIn(m, pack)?.id
  return { kind: 'smelt', recipe: load.what, load: load.load, ...(fuel ? { fuel } : {}), ...(fed ? { fromStock: true } : {}) }
}

// What the forge works, in words: ore, ferrite, or rock with sacks of lime
function wanted(m: Making): string {
  const loads = m.at('forge').map((r) => {
    const more = m.inOrder(r.takes).filter((id) => id !== r.load)
    return `${m.several(r.load ?? '')}${more.length ? ` with ${listed(more.map((id) => m.several(id)))}` : ''}`
  })
  return listed(loads, 'or')
}

// V36: what a storage building feeds a refinery's kilns: the vein it holds
// most of (what is plain, or takes something beside it, comes by hand)
export function stockLoad(m: Making, stock: Amounts, cap: number): { what: Recipe; load: number } | null {
  const held = (r: Recipe) => stock[r.load ?? ''] ?? 0
  const best = m
    .at('forge')
    .filter((r) => !r.plain && alone(r) && held(r) > 0.001)
    .sort((a, b) => held(b) - held(a))[0]
  return best ? { what: best, load: cut(held(best), cap) } : null
}

// V36: what U at storage puts in: every material and part in the pack but
// dust, and the fuel, which stays for the forge
export function storable(m: Making, pack: PackLike | null): Record<string, number> {
  const out: Record<string, number> = {}
  for (const id of m.inOrder(m.materials)) {
    const x = m.materials[id]
    const n = m.held(pack, id)
    if (id !== 'dust' && x.kind !== 'thing' && !x.fuel && n > 0.0005) out[id] = round3(n)
  }
  for (const [k, n] of Object.entries(pack?.blocks ?? {})) if (n > 0) out[`block:${k}`] = n // V37
  return out
}

// V36: what H at storage takes: the parts it holds (they take no room; V37:
// nor do finished blocks, block:<type>)
export function components(m: Making, stock: Amounts): Record<string, number> {
  return Object.fromEntries(Object.entries(stock).filter(([k, n]) => (m.materials[k]?.kind === 'part' || k.startsWith('block:')) && n > 0))
}
