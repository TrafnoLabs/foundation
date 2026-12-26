import type { StoryState } from './Condition.ts'
import { fill, holds, type Story } from './Package.ts'
import { alongOf, isArea, spotOf, spotsOf, type P, type PlaceDef, type Spot, type World } from './Places.ts'
import { trailSteps, type Step } from './Props.ts'
import type { FindDef, WardGather } from './Rules.ts'
import type { Source } from './Senses.ts'

export const FIND_REACH = 2.6 // metres

// Something drawn in the area
export interface Thing {
  key: string // its own while it stands as it is
  model: string
  at: readonly Step[] // one model at each
  length?: number // a model a metre long, drawn out to this
  item?: number // the color of what is gathered
  hidden?: boolean
}

export interface Play {
  s: StoryState
  picked: Readonly<Record<string, boolean>>
  seen: ReadonlySet<string> // finds looked at
}

// The story's places in the area the player is in (forge 393b-3): where
// each is, and what there is to see, gather and sense there now.
export class Ground {
  readonly world: World
  private readonly tale: Story
  private readonly seed: number
  private readonly areas: ReadonlySet<string>
  private readonly mine: readonly PlaceDef[]
  private readonly at = new Map<string, P | null>()
  private readonly gathered = new Map<string, readonly Spot[]>()

  constructor(tale: Story, world: World, seed = 1) {
    this.tale = tale
    this.world = world
    this.seed = seed
    this.areas = new Set(Object.values(tale.pack.areas).filter((a) => isArea(a, world)).map((a) => a.id))
    this.mine = Object.values(tale.pack.places).filter((p) => this.areas.has(p.area))
  }

  get blessed(): boolean {
    return [...this.areas].some((a) => this.tale.pack.areas[a].blessed)
  }

  // The places that are here now
  places(s: StoryState): PlaceDef[] {
    return this.mine.filter((p) => holds(p.when, s))
  }

  // Whether a place is in this area, there now or not
  has(id: string): boolean {
    return this.mine.some((p) => p.id === id)
  }

  // Where a place is, or null when it is not here now
  spot(id: string, s: StoryState): P | null {
    const place = this.mine.find((p) => p.id === id)
    if (!place || !holds(place.when, s)) return null
    let at = this.at.get(id)
    if (at === undefined) this.at.set(id, (at = spotOf(place.at, this.world)))
    return at
  }

  // Whether a point is at a place
  near(place: PlaceDef, p: P, s: StoryState): boolean {
    if (place.at.all) return holds(place.when, s)
    const at = this.spot(place.id, s)
    return !!at && Math.hypot(p.x - at.x, p.z - at.z) <= (place.reach ?? 0)
  }

  // The things gathered at a place, taken or not
  spots(place: PlaceDef): readonly Spot[] {
    let all = this.gathered.get(place.id)
    if (!all) this.gathered.set(place.id, (all = place.gather ? spotsOf(place, this.world, this.tale.gathered(place.id)) : []))
    return all
  }

  // What waits to be taken for the next ward
  forWard({ s, picked }: Play): (WardGather & P)[] {
    const out: (WardGather & P)[] = []
    for (const g of this.tale.nextWard(s)?.gathers ?? []) {
      const at = !(s.items[g.item] > 0) && !picked[g.spot] && this.spot(g.place, s)
      if (at) out.push({ ...g, ...at })
    }
    return out
  }

  // What there is to look at
  finds(s: StoryState): (FindDef & P)[] {
    const out: (FindDef & P)[] = []
    for (const f of Object.values(this.tale.pack.finds)) {
      const from = this.spot(f.place, s)
      if (!from) continue
      const { at } = this.tale.pack.places[f.place]
      const p = at.to ? alongOf(at, this.world, f.along ?? 0, f.side) : { x: from.x + (f.x ?? 0), z: from.z + (f.z ?? 0) }
      if (p) out.push({ ...f, ...p })
    }
    return out.sort((a, b) => a.order - b.order)
  }

  // Everything the story has set here now
  things(play: Play): Thing[] {
    const { s, picked } = play
    const out: Thing[] = []
    for (const p of Object.values(this.tale.pack.props)) {
      const at = this.spot(p.place, s)
      if (!at || !holds(p.when, s) || (p.step && !this.tale.ready(p.step, s))) continue
      const thing = { key: p.id, model: p.model, hidden: p.hidden }
      if (p.trail) {
        const to = this.spot(p.trail.to, s)
        if (to) out.push({ ...thing, at: trailSteps(at, to, p.trail, this.seed) })
      } else if (p.along) {
        const road = this.tale.pack.places[p.place].at
        const [a, b] = p.along.map((n) => alongOf(road, this.world, n)!)
        out.push({ ...thing, at: [{ x: a.x, z: (a.z + b.z) / 2, heading: 0 }], length: Math.abs(a.z - b.z) })
      } else out.push({ ...thing, at: [{ ...at, heading: 0 }] })
    }
    for (const place of this.places(s)) {
      const g = place.gather
      if (!g) continue
      for (const h of this.spots(place)) if (!picked[h.spot]) out.push({ key: `spot-${h.spot}`, model: g.model, at: [{ x: h.x, z: h.z, heading: 0 }], item: h.herb.color, hidden: g.hidden })
    }
    for (const g of this.forWard(play)) out.push({ key: `spot-${g.spot}`, model: g.model, at: [{ x: g.x, z: g.z, heading: 0 }], hidden: true })
    for (const f of this.finds(s)) out.push({ key: `find-${f.id}`, model: f.model, at: [{ x: f.x, z: f.z, heading: 0 }] })
    return out
  }

  // What there is to smell and hear
  senses(play: Play): Source[] {
    const { s, picked, seen } = play
    const out: Source[] = []
    const wards = this.forWard(play)
    for (const d of this.tale.senses(s)) {
      const add = (at: P, id: string = d.id, vars?: Record<string, string>) => out.push({ id, x: at.x, z: at.z, sense: d.sense, text: fill(d.text, vars), from: d.from, range: d.range })
      const place = d.place ? this.tale.pack.places[d.place] : undefined
      if (place?.gather) {
        if (this.places(s).includes(place)) for (const h of this.spots(place)) if (!picked[h.spot]) add(h, `spot-${h.spot}`, { herb: h.herb.title })
      } else if (place) {
        const at = this.spot(place.id, s)
        if (at) add(at)
      } else for (const g of wards) if (g.sense === d.id) add(g)
    }
    for (const f of this.finds(s)) if (this.tale.ready(f.step, s) && !seen.has(f.id)) out.push({ id: f.id, x: f.x, z: f.z, ...f.sense })
    return out
  }
}
