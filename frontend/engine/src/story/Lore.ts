import type { StoryState } from './Condition.ts'
import { holds, type LineDef, type LoreDef, type StoryPackage } from './Package.ts'

// What a player has learned of a game's world (forge 394b-4): the lore whose
// time has come. It is worked out from the steps reached and the items held,
// and once learned it is known for good, though the hour or the moon that
// told it passes: so the saved game keeps the list. Nothing here ever says
// that there is something not known yet.

export type Loreful = Partial<Pick<StoryPackage, 'lore' | 'areas' | 'places' | 'maps'>> & { lines?: Readonly<Record<string, LineDef>> }

type Marks = Readonly<Record<string, boolean>>

// As the server keeps it, beside the player's place
export interface Knows {
  lore?: Marks // learned
  read?: Marks // and looked at since
  areas?: Marks // the story's areas they have been in
  way?: readonly string[] // those they came to, one after another
}

// What is new since it was last saved, as a save sends it
export interface Learned {
  lore?: string[]
  read?: string[]
  areas?: string[]
  way?: string[]
}

export const KINDS = ['person', 'creature', 'place', 'society', 'object', 'rule', 'event', 'other'] as const satisfies readonly LoreDef['kind'][]

// A text cut up at the names of what is known
export interface Piece {
  text: string
  lore?: string
}

export class Lore {
  private pack: Loreful = {}
  private readonly learned = new Set<string>()
  private readonly looked = new Set<string>()
  private readonly been = new Set<string>()
  private readonly came: string[] = []
  private unsaved: Required<Learned> = { lore: [], read: [], areas: [], way: [] }
  private names: { id: string; find: RegExp }[] | null = null

  constructor(pack: Loreful, saved?: Knows) {
    this.pack = pack
    this.came.push(...(saved?.way ?? []))
    for (const [ids, into] of [
      [saved?.lore, this.learned],
      [saved?.read, this.looked],
      [saved?.areas, this.been],
    ] as const) {
      for (const [id, is] of Object.entries(ids ?? {})) if (is) into.add(id)
    }
  }

  // The game as it is now: what it no longer has is no longer shown
  setPack(pack: Loreful): void {
    this.pack = pack
    this.names = null
  }

  // Learns whatever may be known in this state of play; true when that is something new
  learn(s: StoryState): boolean {
    const now = Object.values(this.pack.lore ?? {}).filter((l) => l.text && !this.learned.has(l.id) && holds(l.known, s))
    for (const l of now) this.learned.add(l.id)
    this.unsaved.lore.push(...now.map((l) => l.id))
    if (now.length) this.names = null
    return now.length > 0
  }

  // The player is in one of the story's areas
  be(area: string | undefined): void {
    if (!area) return
    if (this.way.at(-1) !== area) {
      this.came.push(area)
      this.unsaved.way.push(area)
    }
    if (this.been.has(area)) return
    this.been.add(area)
    this.unsaved.areas.push(area)
  }

  // The areas they came to, one after another
  get way(): readonly string[] {
    return this.came
  }

  // What is known, by name
  get known(): LoreDef[] {
    return Object.values(this.pack.lore ?? {})
      .filter((l) => l.text && this.learned.has(l.id))
      .sort((a, b) => bare(a.title).localeCompare(bare(b.title)))
  }

  get(id: string): LoreDef | null {
    return this.learned.has(id) ? (this.pack.lore?.[id] ?? null) : null
  }

  // What is known and was not there when the page was last opened
  get fresh(): string[] {
    return this.known.filter((l) => !this.looked.has(l.id)).map((l) => l.id)
  }

  // The page was opened: all that is on it has been seen
  look(): void {
    const now = this.fresh
    for (const id of now) this.looked.add(id)
    this.unsaved.read.push(...now)
  }

  // By kind, each word of what is searched for in the name or the text
  search(query = ''): { kind: LoreDef['kind']; lore: LoreDef[] }[] {
    const words = query.toLowerCase().split(/\s+/).filter(Boolean)
    const found = this.known.filter((l) => words.every((w) => `${l.title} ${l.text}`.toLowerCase().includes(w)))
    return KINDS.map((kind) => ({ kind, lore: found.filter((l) => l.kind === kind) })).filter((k) => k.lore.length)
  }

  // The names of the areas it is in, of those the player has been in
  where(l: LoreDef): string[] {
    const { areas = {}, places = {} } = this.pack
    const talks = (id: string) => l.dialogues?.some((d) => areas[id].with === d || areas[id].layout?.people?.some((p) => p.dialogue === d))
    const ids = new Set([...(l.areas ?? []), ...(l.places ?? []).map((p) => places[p]?.area), ...Object.keys(areas).filter(talks)])
    return [...ids].flatMap((id) => (id && areas[id] && this.been.has(id) && areas[id].title !== l.title ? [areas[id].title] : []))
  }

  // A text cut at the names of what is known; every other name stays as it
  // is written. of is what the text is about, whose own name leads nowhere.
  pieces(text: string, of?: string): Piece[] {
    this.names ??= this.known.map((l) => ({ id: l.id, find: named(l.title) })).sort((a, b) => b.find.source.length - a.find.source.length)
    let out: Piece[] = [{ text }]
    for (const { id, find } of this.names) {
      if (id === of) continue
      out = out.flatMap((p) => (p.lore ? [p] : cut(p.text, id, find)))
    }
    return out
  }

  // What to send with the next save, once
  toSave(): Learned | undefined {
    const { lore, read, areas, way } = this.unsaved
    this.unsaved = { lore: [], read: [], areas: [], way: [] }
    const out = { ...(lore.length && { lore }), ...(read.length && { read }), ...(areas.length && { areas }), ...(way.length && { way }) }
    return Object.keys(out).length ? out : undefined
  }

  get waiting(): boolean {
    return Object.values(this.unsaved).some((x) => x.length)
  }
}

// What a world's lore reads: the goals reached, and nothing of a story's
export function worldKnowledge(goals: readonly { id: string; done: boolean }[]): StoryState {
  return { done: Object.fromEntries(goals.map((g) => [g.id, g.done])), items: {}, told: '', day: 0, hour: 0, night: 0, dark: false, greater: 0, lesser: 0 }
}

const ARTICLE = /^(the|an?)\s+/i

function bare(title: string): string {
  return title.replace(ARTICLE, '')
}

// Finds a name in a text, whole. "The old ferry" is also "the old ferry" and
// "an old ferry"; a name of one word keeps its capital, so that somebody
// called Will is not found in "she will".
function named(title: string): RegExp {
  const words = bare(title).trim().split(/\s+/)
  return new RegExp(`(?<![\\p{L}\\p{N}])${words.map((w) => w.replace(/[\\^$.*+?()[\]{}|/-]/g, '\\$&')).join('\\s+')}(?![\\p{L}\\p{N}])`, words.length > 1 ? 'giu' : 'gu')
}

function cut(text: string, lore: string, find: RegExp): Piece[] {
  const out: Piece[] = []
  let at = 0
  for (const m of text.matchAll(find)) {
    if (m.index > at) out.push({ text: text.slice(at, m.index) })
    out.push({ text: m[0], lore })
    at = m.index + m[0].length
  }
  if (at < text.length) out.push({ text: text.slice(at) })
  return out
}
