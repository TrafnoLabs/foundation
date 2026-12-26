import { moons, type Calendar } from '../sky/Moons.ts'
import type { Skills } from '../combat/Combat.ts'

// What a game's mechanics are made of, as its package gives it
// (backend/features/game/story/Mechanics.go describes and checks each).

export interface Rules {
  clock: {
    secondsPerHour: number // real seconds to an hour of play
    firstNight: number // the calendar night the story starts on
    startHour: number
    dawn: number
    dusk: number
    wake: number
  }
  moons: Calendar & { greater: { dark: number; full: number }; lesser: { dark: number; full: number }; none: { greater: number; lesser: number } }
  hum: {
    breathIn: number // seconds
    breathOut: number
    chill: number // left by spending one
    hunger: number
    hungerMinutes: number // calm to famished
    chillFadeMinutes: number
    pool: { dark: number; base: number; greater: number; lesser: number; most: number }
  }
  body: { hum: number; chill: number; hunger: number } // the body a story starts with
  reading: { plain: number; still: number; moon: number; clear: number }
  senses: { focus: number; most: number }
}

export interface Card {
  id: string
  title: string
  meaning: string
}

// What a day's card or something held changes; what is left out, nothing
export interface EffectDef {
  speed?: number
  chill?: number
  cook?: number
  hum?: number
  reveal?: boolean
  ache?: number
  when?: string
  line?: string
}

export interface CardDef extends Card {
  order: number
  effect?: EffectDef
}

export interface Dish {
  id: string
  title: string
  line: string
  herb: string // the item it is made of
  also?: readonly string[] // the others it takes
  chill?: number // taken off
  hunger?: number // taken off
  clears?: readonly string[] // held items it ends
  cleared?: string // said when it ended one
  dream?: string // the pages the next sleep brings
  when?: string
  order: number
}

export interface Note {
  id: string
  kind: 'person' | 'place' | 'evidence'
  title: string
  text: string
  step: string // written down once it is reached
  order: number
}

export interface LinkDef {
  id: string
  of: readonly string[]
  text: string
  step?: string
}

export interface WardDef {
  id: string // the step laying it reaches
  at: string // the place it is laid at
  when?: string
  gathers?: readonly WardGather[]
  lacks: readonly { item: string; says: string }[] // worst first
  heals?: boolean // a night slept in its area is dreamless and heals
  order: number
}

// What waits to be taken for a ward while it is the next to lay and none is held
export interface WardGather {
  item: string
  place: string
  spot: string // what the server knows it by
  says: string
  model: string
  sense?: string
}

export interface Sensed {
  sense: 'smell' | 'sound'
  text: string // what the character senses
  from: string // where it comes from, named when focused
  range: number // metres it carries, unfocused
}

export interface SenseDef extends Sensed {
  id: string
  place?: string // else it is where a ward's gathering names it
  step?: string // there while this step can be reached
  when?: string // there while this holds
  order: number
}

export interface FindDef {
  id: string
  step: string
  place: string
  title: string
  text: string
  model: string
  order: number
  last?: boolean // it counts only once the others were seen,
  early?: string // and this is said before that
  x?: number // metres from the place
  z?: number
  along?: number // 0 at a road's start, 1 at its end
  side?: number // metres east (+) or west (-) of the road
  sense: Sensed
}

export interface CompanionDef {
  id: string
  name: string
  title: string
  dialogue: string // how they come to join
  step: string // with the player once it is reached
  color: string
  polearm: number // skill, 0 to 5
  aim: number // the weapon's reach to the heart
  reach: number // m
  every: number // seconds between strikes
  speed: number // m/s
  kill: string
  futile: string
}

export interface NightDef {
  id: string
  title: string
  hour: number
  length?: number
  raiders?: number
  step?: string // reached by waiting for it
  holds: string // reached at its dawn
  here?: boolean // held in the blessed place it is waited for in
  far: string
  come: string
  begins?: string
  says?: string
  lost: string
}

export interface PagesDef {
  title: string
  lines: readonly string[]
}

export interface ReadingDef {
  step: string
  with: string // the dialogue it takes the place of while its step can be reached
  opening: string
  kindly: string
  thin: string
  question: string
  cards: readonly { id: string; place: string; title: string; dim: string; clear: string }[]
  tells: readonly { id: string; label: string; answer: string }[]
}

export type Teaches = Partial<Record<keyof Skills, number>>

// The first night from one (itself included) that is so, or that night
// itself when none within a few rounds of the moons is
export function nightWhen(from: number, r: Rules, so: (m: ReturnType<typeof moons>) => boolean, within = 400): number | null {
  for (let n = from; n < from + within; n++) if (so(moons(n, r.moons))) return n
  return null
}

// The next night with no moon after a night, or, should the two never be
// dark together, the next the greater one is
export function nextNoMoon(after: number, r: Rules): number {
  const { none } = r.moons
  return nightWhen(after + 1, r, (m) => m.greater.lit < none.greater && m.lesser.lit < none.lesser) ?? nightWhen(after + 1, r, (m) => m.greater.lit < none.greater) ?? after + 1
}

// The next night (from this one) each moon is full
export function nextLesserFull(night: number, r: Rules): number {
  return nightWhen(night, r, (m) => m.lesser.lit > r.moons.lesser.full) ?? night
}

export function nextGreaterFull(night: number, r: Rules): number {
  return nightWhen(night, r, (m) => m.greater.lit > r.moons.greater.full) ?? night
}
