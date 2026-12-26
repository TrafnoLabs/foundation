import { existsSync, readdirSync, readFileSync } from 'node:fs'
import type { StoryState } from './Condition.ts'
import { Story, type StoryPackage } from './Package.ts'

// A built-in story put together from its files as the server does it
// (backend/features/game/story)
export function packed(id: string): StoryPackage {
  const root = new URL(`../../../../backend/features/game/packages/${id}/`, import.meta.url)
  const read = (path: string) => JSON.parse(readFileSync(new URL(path, root), 'utf8'))
  const folder = (path: string) => {
    const dir = new URL(path, root)
    return existsSync(dir) ? Object.fromEntries(readdirSync(dir).map((f) => [f.slice(0, -'.json'.length), read(path + f)])) : {}
  }
  return {
    ...read('game.json'),
    lines: folder('story/lines/'),
    steps: folder('story/steps/'),
    scenes: folder('story/scenes/'),
    items: folder('items/'),
    dialogues: folder('dialogues/'),
    play: read('play.json'),
    creatures: folder('creatures/'),
    rules: read('rules.json'),
    cards: folder('cards/'),
    dishes: folder('dishes/'),
    notes: folder('journal/notes/'),
    links: folder('journal/links/'),
    wards: folder('wards/'),
    senses: folder('senses/'),
    finds: folder('finds/'),
    companions: folder('companions/'),
    nights: folder('nights/'),
    areas: folder('areas/'),
    places: folder('places/'),
    props: folder('props/'),
    models: folder('models/'),
  }
}

export const pack = packed('first-hour')
export const story = new Story(pack)
export const rules = pack.rules

// A state of play: steps reached by name, and whatever else matters
export const at = (steps: string, more: Partial<StoryState> = {}): StoryState => ({
  done: Object.fromEntries(steps.split(' ').filter(Boolean).map((s) => [s, true])),
  items: {},
  told: '',
  day: 1,
  hour: 12,
  night: 12,
  dark: false,
  greater: 0.5,
  lesser: 0.5,
  ...more,
})
