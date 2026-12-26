import type { Dialogue } from '../area/PieceSet.ts'
import type { Step } from '../objectives/FirstHour.ts'
import { condition, type StoryState } from './Condition.ts'

// A game's package (backend/features/game/story): the steps, scenes, items
// and dialogues of a story, as the game.package query gives them. The
// server has checked it; the engine only plays it.
export interface StoryPackage {
  id: string
  title: string
  lines: Readonly<Record<string, { id: string; title: string; main?: boolean; steps: readonly string[] }>>
  steps: Readonly<Record<string, StoryStepDef>>
  scenes: Readonly<Record<string, SceneDef>>
  items: Readonly<Record<string, ItemDef>>
  dialogues: Readonly<Record<string, Dialogue>>
}

export interface StoryStepDef {
  id: string
  title: string
  how: string
  ready?: string
  gives?: Readonly<Record<string, number>>
  spends?: Readonly<Record<string, number>>
  says?: string
}

export interface SceneDef {
  id: string
  kind: string // captions or texts
  title: string
  when?: string
  lines?: readonly string[]
  every?: number
  step?: string
  texts?: Readonly<Record<string, string>>
}

export interface ItemDef {
  id: string
  title: string
  note?: string
  color?: string
  gathered?: { at: string; order: number }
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
}

// Fills a text's {names}; one it is not given stays as it is written
export function fill(text: string, vars: Readonly<Record<string, string | number>> = {}): string {
  return text.replace(/\{([a-zA-Z]+)\}/g, (whole, name: string) => (Object.hasOwn(vars, name) ? String(vars[name]) : whole))
}

export class Story {
  readonly pack: StoryPackage
  // the main line's steps in order
  readonly steps: readonly StoryStepDef[]
  private readonly before = new Map<string, string>()

  constructor(pack: StoryPackage) {
    this.pack = pack
    const lines = Object.values(pack.lines)
    const main = lines.find((l) => l.main)
    if (!main) throw new Error(`the story ${pack.id} has no main line`)
    this.steps = main.steps.map((id) => pack.steps[id])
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
    const steps = this.steps.map(({ id, title, how }) => ({ id, title, how, done: !!done[id] }))
    for (let k = steps.length - 1, later = false; k >= 0; k--) {
      if (later) steps[k].done = true
      later ||= steps[k].done
    }
    return steps
  }

  // The step to play next, or null when the story is over
  next(done: Readonly<Record<string, boolean>>): string | null {
    return this.progress(done).find((s) => !s.done)?.id ?? null
  }

  text(scene: string, name: string, vars?: Readonly<Record<string, string | number>>): string {
    const t = this.scene(scene).texts?.[name]
    if (t === undefined) throw new Error(`the scene ${scene} of ${this.pack.id} has no text ${name}`)
    return fill(t, vars)
  }

  // Whether a scene can happen now
  open(scene: string, s: StoryState): boolean {
    const when = this.scene(scene).when
    return !when || condition(when)(s)
  }

  captions(scene: string): Captions {
    const { lines, every, step } = this.scene(scene)
    if (!lines || !every || !step) throw new Error(`the scene ${scene} of ${this.pack.id} is not captions`)
    return { lines, every, step }
  }

  // What is gathered in a kind of place, in order
  gathered(at: string): Herb[] {
    return Object.values(this.pack.items)
      .filter((i) => i.gathered?.at === at)
      .sort((a, b) => a.gathered!.order - b.gathered!.order)
      .map((i) => ({ id: i.id, title: i.title, note: i.note ?? '', color: parseInt((i.color ?? '#888888').slice(1), 16) }))
  }

  private scene(id: string): SceneDef {
    const s = this.pack.scenes[id]
    if (!s) throw new Error(`the story ${this.pack.id} has no scene ${id}`)
    return s
  }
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
