import type { Dialogue } from '../area/PieceSet.ts'
import { inOrder as stepsInOrder, type Step } from '../objectives/Steps.ts'
import { condition, type StoryState } from './Condition.ts'
import { drawCard, together, type Effect } from './DayCard.ts'
import type { CardDef, CompanionDef, Dish, EffectDef, FindDef, LinkDef, NightDef, Note, PagesDef, ReadingDef, Rules, SenseDef, Teaches, WardDef } from './Rules.ts'
import type { PlaceDef, StoryArea } from './Places.ts'
import type { AssetDef, ModelDef, PropDef } from './Props.ts'
import { moons } from '../sky/Moons.ts'
import type { CreatureKind, Skills } from '../combat/Combat.ts'
import { wordsOf, type Say, type WordScene } from './Words.ts'

// A game's package (backend/features/game/story): the steps, scenes, items
// and dialogues of a story, as the game.package query gives them. The
// server has checked it; the engine only plays it.
export interface StoryPackage {
  id: string
  title: string
  lines: Readonly<Record<string, LineDef>>
  steps: Readonly<Record<string, StoryStepDef>>
  scenes: Readonly<Record<string, SceneDef>>
  items: Readonly<Record<string, ItemDef>>
  dialogues: Readonly<Record<string, Dialogue>>
  play: PlayDef
  creatures: Readonly<Record<string, CreatureKind>>
  rules: Rules
  cards: Readonly<Record<string, CardDef>>
  dishes: Readonly<Record<string, Dish>>
  notes: Readonly<Record<string, Note>>
  links: Readonly<Record<string, LinkDef>>
  wards: Readonly<Record<string, WardDef>>
  senses: Readonly<Record<string, SenseDef>>
  finds: Readonly<Record<string, FindDef>>
  companions: Readonly<Record<string, CompanionDef>>
  nights: Readonly<Record<string, NightDef>>
  areas: Readonly<Record<string, StoryArea>>
  places: Readonly<Record<string, PlaceDef>>
  props: Readonly<Record<string, PropDef>>
  models: Readonly<Record<string, ModelDef>>
  assets: Readonly<Record<string, AssetDef>>
  lore: Readonly<Record<string, LoreDef>>
  maps?: Readonly<Record<string, MapDef>>
}

export type MapPoint = readonly [number, number]

// A map of the game's world or of one place in it (Map.go): points are in
// widths of the map from its north west corner
export interface MapDef {
  id: string
  title: string
  of?: string // by its lore
  width: number // km
  style: string // parchment, ink or plain
  stretch?: number // how many times taller the land begun from it is
  picture?: string // an asset shown in place of the land
  pins?: Readonly<Record<string, { at: MapPoint }>> // by the lore each is
  journeys?: boolean
  horse?: string // the item whoever rides holds
  speeds: { foot: number; horse: number; ship?: number } // km a day
  land?: string
  lakes?: string
  woods?: string
  lines?: readonly { line: string; name?: string; points: readonly MapPoint[] }[]
  regions?: readonly { name: string; at: MapPoint; size: number }[]
}

// Somebody, something or a truth of the game's world, as the player may read
// of it (Lore.go): once known holds, or from the start
export interface LoreDef {
  id: string
  title: string
  kind: 'person' | 'creature' | 'place' | 'society' | 'object' | 'rule' | 'event' | 'other'
  text: string
  known?: string
  // what it is in the game
  dialogues?: readonly string[]
  areas?: readonly string[]
  places?: readonly string[]
  items?: readonly string[]
  models?: readonly string[]
}

export interface LineDef {
  id: string
  title: string
  main?: boolean
  steps: readonly string[]
}

export interface StoryStepDef {
  id: string
  title: string
  how: string
  ready?: string
  reached?: string // of a world's goal: what says it is done
  gives?: Readonly<Record<string, number>>
  spends?: Readonly<Record<string, number>>
  teaches?: Teaches
  says?: string
  then?: { step: string; after?: number; sound?: string }
}

// Which steps the engine's mechanics open and reach (Play.go). One that is
// not there is not in the game.
export interface PlayDef {
  begins?: Reaches & { until?: string }
  road?: Reaches
  fight?: Reaches
  rest?: Reaches
  sleep?: Reaches
  card?: Reaches
  body?: Opens
  stillness?: Reaches
  cook?: Opens & { step?: string }
  herbal?: Opens & { step?: string; lists: readonly { at: string; when?: string }[] }
  almanac?: Opens & { step?: string }
  notes?: Opens
  focus?: Opens
  greets?: { when?: string; says: string }
  raider?: string
}

interface Opens {
  from?: string // the step it can be used from; none, always
}

interface Reaches extends Opens {
  step: string
}

export interface SceneDef extends Partial<Omit<ReadingDef, 'step'>> {
  id: string
  kind: string // captions, texts, pages or reading
  title: string
  when?: string
  lines?: readonly string[]
  every?: number
  step?: string
  texts?: Readonly<Record<string, string>>
  passes?: { days: number; hour: number }
  asleep?: boolean // pages: a dream a night in a blessed place brings
}

export interface ItemDef {
  id: string
  title: string
  note?: string
  color?: string
  gathered?: { at: string; order: number }
  effect?: EffectDef
  mends?: boolean // a warm night ends it
}

// Something that grows or lies about to be gathered
export interface Herb {
  id: string
  title: string
  note: string
  color: number
}

export interface Captions {
  lines: readonly string[]
  every: number // seconds
  step: string
  passes?: { days: number; hour: number }
}

// Fills a text's {names}; one it is not given stays as it is written
export function fill(text: string, vars: Readonly<Record<string, string | number>> = {}): string {
  return text.replace(/\{([a-zA-Z]+)\}/g, (whole, name: string) => (Object.hasOwn(vars, name) ? String(vars[name]) : whole))
}

export class Story {
  readonly pack: StoryPackage
  // the main line's steps in order
  readonly steps: readonly StoryStepDef[]
  readonly deck: readonly CardDef[]
  private readonly before = new Map<string, string>()

  constructor(pack: StoryPackage) {
    this.pack = pack
    const lines = Object.values(pack.lines)
    const main = lines.find((l) => l.main)
    if (!main) throw new Error(`the story ${pack.id} has no main line`)
    this.steps = main.steps.map((id) => pack.steps[id])
    this.deck = inOrder(pack.cards)
    for (const l of lines) l.steps.forEach((id, i) => i && this.before.set(id, l.steps[i - 1]))
  }

  step(id: string): StoryStepDef {
    const s = this.pack.steps[id]
    if (!s) throw new Error(`the story ${this.pack.id} has no step ${id}`)
    return s
  }

  // Whether a step can be reached now: not reached yet, and what it waits for holds
  ready(id: string, s: StoryState): boolean {
    if (s.done[id]) return false
    const when = this.step(id).ready
    if (when) return condition(when)(s)
    const before = this.before.get(id)
    return !before || !!s.done[before]
  }

  // What the player holds once a step is reached
  held(id: string, items: Readonly<Record<string, number>>): Record<string, number> {
    const { gives, spends } = this.step(id)
    const out = { ...items }
    for (const [item, n] of Object.entries(spends ?? {})) out[item] = Math.max(0, (out[item] ?? 0) - n)
    for (const [item, n] of Object.entries(gives ?? {})) out[item] = (out[item] ?? 0) + n
    return out
  }

  // The main line's steps with which are done, a later one counting the earlier
  progress(done: Readonly<Record<string, boolean>>): Step[] {
    return stepsInOrder(this.steps.map(({ id, title, how }) => ({ id, title, how, done: !!done[id] })))
  }

  // The step to play next, or null when the story is over
  next(done: Readonly<Record<string, boolean>>): string | null {
    return this.progress(done).find((s) => !s.done)?.id ?? null
  }

  words<S extends WordScene>(scene: S): Say<S> {
    return wordsOf(scene, () => this.pack.scenes[scene]?.texts)
  }

  get play(): PlayDef {
    return this.pack.play
  }

  // Whether one of the engine's mechanics can be used, as its From says
  open(what: 'body' | 'stillness' | 'cook' | 'herbal' | 'almanac' | 'notes' | 'focus', done: Readonly<Record<string, boolean>>): boolean {
    const m = this.play[what]
    return !!m && (!m.from || !!done[m.from])
  }

  // Whether the first rest is over, or there is none to wait for
  rested(done: Readonly<Record<string, boolean>>): boolean {
    return !this.play.rest || !!done[this.play.rest.step]
  }

  // What the herbal's page lists now
  herbal(s: StoryState): Herb[] {
    return (this.play.herbal?.lists ?? []).filter((l) => holds(l.when, s)).flatMap((l) => this.gathered(l.at))
  }

  // The night that can be waited for or is waited out now, held in the
  // blessed place the player is in (blessed) or at a house
  nightNow(s: StoryState, blessed: boolean): NightDef | null {
    return Object.values(this.pack.nights).find((n) => !s.done[n.holds] && (!n.here || blessed) && (this.ready(n.step ?? n.holds, s) || (!!n.step && !!s.done[n.step]))) ?? null
  }

  // The dream a night in a blessed place brings
  asleep(s: StoryState): (PagesDef & { step: string }) | null {
    const scene = Object.values(this.pack.scenes).find((x) => x.asleep && this.ready(x.step!, s))
    return scene ? this.pages(scene.id) : null
  }

  // What is held that a warm night ends
  mending(items: Readonly<Record<string, number>>): string[] {
    return Object.values(this.pack.items).filter((i) => i.mends && items[i.id]).map((i) => i.id)
  }

  // The step a scene ends in
  endOf(scene: string): string {
    return this.scene(scene).step ?? ''
  }

  isPages(scene: string): boolean {
    return this.scene(scene).kind === 'pages'
  }

  captions(scene: string): Captions {
    const { lines, every, step, passes } = this.scene(scene)
    if (!lines || !every || !step) throw new Error(`the scene ${scene} of ${this.pack.id} is not captions`)
    return { lines, every, step, passes }
  }

  // What is gathered in a kind of place, in order
  gathered(at: string): Herb[] {
    return Object.values(this.pack.items)
      .filter((i) => i.gathered?.at === at)
      .sort((a, b) => a.gathered!.order - b.gathered!.order)
      .map((i) => ({ id: i.id, title: i.title, note: i.note ?? '', color: parseInt((i.color ?? '#888888').slice(1), 16) }))
  }

  // --- The mechanics ---

  get rules(): Rules {
    return this.pack.rules
  }

  moons(night: number): ReturnType<typeof moons> {
    return moons(night, this.rules.moons)
  }

  // The card of a story's day, or null before the first morning (day 0)
  dayCard(seed: number, day: number): CardDef | null {
    return day < 1 || !this.deck.length ? null : drawCard(this.deck, seed + day)
  }

  // What the day's card and all that is held change together now
  effects(s: StoryState, card: CardDef | null): Effect {
    const held = Object.values(this.pack.items).filter((i) => i.effect && (s.items[i.id] ?? 0) >= 1)
    return together([card?.effect, ...held.map((i) => i.effect)].filter((e) => e && holds(e.when, s)))
  }

  // What can be cooked now
  dishes(s: StoryState): Dish[] {
    return inOrder(this.pack.dishes).filter((d) => holds(d.when, s))
  }

  pages(scene: string): PagesDef & { step: string } {
    const { kind, title, lines, step } = this.scene(scene)
    if (kind !== 'pages' || !lines || !step) throw new Error(`the scene ${scene} of ${this.pack.id} is not pages`)
    return { title, lines, step }
  }

  reading(scene: string): ReadingDef {
    const s = this.scene(scene)
    if (s.kind !== 'reading') throw new Error(`the scene ${scene} of ${this.pack.id} is not a reading`)
    return s as ReadingDef
  }

  // The reading that takes the place of a talk now
  readingWith(dialogue: string, s: StoryState): string | null {
    const all = Object.values(this.pack.scenes)
    return all.find((x) => x.kind === 'reading' && x.with === dialogue && this.ready(x.step!, s))?.id ?? null
  }

  // What the notes hold, from the steps reached
  notes(done: Readonly<Record<string, boolean>>): Note[] {
    return inOrder(this.pack.notes).filter((n) => done[n.step])
  }

  // What two notes put together tell, or null when they do not belong together
  link(a: string, b: string, vars: Readonly<Record<string, string | number>>): LinkDef | null {
    const l = Object.values(this.pack.links).find((x) => x.of.includes(a) && x.of.includes(b) && a !== b)
    return l ? { ...l, text: fill(l.text, vars) } : null
  }

  // The ward to lay next, if it is time for one
  nextWard(s: StoryState): WardDef | null {
    return inOrder(this.pack.wards).find((w) => !s.done[w.id] && holds(w.when, s)) ?? null
  }

  // The wards laid
  laid(done: Readonly<Record<string, boolean>>): WardDef[] {
    return inOrder(this.pack.wards).filter((w) => done[w.id])
  }

  // A smell or sound, if it is there now
  sense(id: string, s: StoryState): SenseDef | null {
    const d = this.pack.senses[id]
    return d && (!d.step || this.ready(d.step, s)) && holds(d.when, s) ? d : null
  }

  senses(s: StoryState): SenseDef[] {
    return inOrder(this.pack.senses).filter((d) => this.sense(d.id, s))
  }

  model(id: string): ModelDef {
    const m = this.pack.models[id]
    if (!m) throw new Error(`the story ${this.pack.id} has no model ${id}`)
    return m
  }

  finds(step: string): FindDef[] {
    return inOrder(this.pack.finds).filter((f) => f.step === step)
  }

  // Who goes with the player: the first by id
  get companion(): CompanionDef | null {
    const c = this.pack.companions
    return c[Object.keys(c).sort()[0]] ?? null
  }

  // The character's skills with what the steps reached have taught
  skills(base: Skills, done: Readonly<Record<string, boolean>>): Skills {
    const out = { ...base }
    for (const s of Object.values(this.pack.steps)) {
      if (!s.teaches || !done[s.id]) continue
      for (const [k, n] of Object.entries(s.teaches) as [keyof Skills, number][]) out[k] = Math.min(5, out[k] + n)
    }
    return out
  }

  private scene(id: string): SceneDef {
    const s = this.pack.scenes[id]
    if (!s) throw new Error(`the story ${this.pack.id} has no scene ${id}`)
    return s
  }
}

function inOrder<T extends { order: number }>(all: Readonly<Record<string, T>>): T[] {
  return Object.values(all).sort((a, b) => a.order - b.order)
}

export function holds(when: string | undefined, s: StoryState): boolean {
  return !when || condition(when)(s)
}

// What a person says now: of the dialogues that take the place of theirs,
// the first by id whose time it is, else their own
export function dialogueNow(all: Readonly<Record<string, Dialogue>>, id: string, s: StoryState | null): Dialogue | undefined {
  const instead = s
    ? Object.keys(all)
        .sort()
        .find((k) => all[k].for === id && all[k].when && condition(all[k].when)(s))
    : undefined
  return all[instead ?? id]
}
