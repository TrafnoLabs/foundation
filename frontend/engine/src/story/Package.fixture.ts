import { existsSync, readdirSync, readFileSync } from 'node:fs'
import type { StoryState } from './Condition.ts'
import { Story, type ItemDef, type StoryPackage, type StoryStepDef } from './Package.ts'
import type { PlaceDef, StoryArea } from './Places.ts'
import type { ModelDef, PropDef } from './Props.ts'
import type { CompanionDef, Dish, FindDef, LinkDef, Note, SenseDef, WardDef } from './Rules.ts'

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
    maps: folder('maps/'),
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
    assets: folder('assets/'),
    lore: folder('lore/'),
  }
}

export const sample = packed('sample')

const step = (id: string, ready?: string, more: Partial<StoryStepDef> = {}): StoryStepDef => ({ id, title: id, how: id, ready, ...more })
const byId = <T extends { id: string }>(...all: T[]): Record<string, T> => Object.fromEntries(all.map((x) => [x.id, x]))
const talk = (id: string, when: string, reaches: string) => ({ ...sample.dialogues.miller, id, for: 'miller', when, reaches })
const parts = [{ shape: 'box', size: [1, 1, 1] }] as ModelDef['parts']
const post = (id: string): ModelDef => ({ id, parts })
const gathers = (item: string, spot: string) => ({ item, place: 'race', spot, says: item, model: 'post', sense: item })

// The sample grown by a side line that uses the mechanics it leaves out:
// charms to lay, notes, things to look at, a companion, and a road to go
export const pack: StoryPackage = {
  ...sample,
  lines: { ...sample.lines, river: { id: 'river', title: 'The river', steps: ['brew', 'sill', 'wheelhouse', 'print', 'ford', 'told', 'upriver', 'journey', 'wait', 'meeting', 'foreseen', 'a crop'] } },
  steps: {
    ...sample.steps,
    ...byId(
      step('brew', 'items.recipe >= 1 && items.mint >= 1 && items.sorrel >= 1 && lesser > 0.9', { gives: { recipe: 1 }, spends: { mint: 1, sorrel: 1 } }),
      step('sill', 'done.brew && items.salt >= 1 && items.twine >= 1', { gives: { charm: 1 }, spends: { salt: 1, twine: 1 } }),
      step('wheelhouse', 'done.sill && items.salt >= 1', { spends: { salt: 1 } }),
      step('print', 'done.wheelhouse'),
      step('ford'),
      step('told'),
      step('upriver'),
      step('journey'),
      step('wait'),
      step('meeting', 'done.wait && dark && greater < 0.1'),
      step('foreseen', 'done.wheel'),
      step('a crop', 'done.wheel'),
    ),
  },
  scenes: {
    ...sample.scenes,
    journey: { id: 'journey', kind: 'captions', title: 'Down the river', lines: ['Four days of water.'], every: 5, step: 'journey', passes: { days: 4, hour: 12 } },
  },
  items: {
    ...sample.items,
    ...byId<ItemDef>(
      { id: 'recipe', title: 'A recipe' },
      { id: 'salt', title: 'Salt' },
      { id: 'twine', title: 'Red twine' },
      { id: 'charm', title: 'A charm', effect: { chill: 0.75 } },
      { id: 'starlist', title: 'A list of stars', effect: { hum: 1, when: 'lesser > 0.5' } },
      { id: 'a crop', title: 'Barley', gathered: { at: 'shelves', order: 1 } },
      { id: 'oats', title: 'Oats', gathered: { at: 'shelves', order: 2 } },
      { id: 'rye', title: 'Rye', gathered: { at: 'shelves', order: 3 } },
    ),
  },
  dialogues: { ...sample.dialogues, ...byId(talk('miller-ford', 'done.ford && !done.told', 'told'), talk('miller-glad', 'done.wheel && (!done.ford || done.told)', 'wheel')) },
  cards: { ...sample.cards, draught: { id: 'draught', title: 'The Draught', meaning: 'Shut the door.', order: 4, effect: { line: 'the cold bites', chill: 1.5 } } },
  dishes: {
    ...sample.dishes,
    ...byId<Dish>(
      { id: 'porridge', title: 'Porridge', line: 'Thick.', herb: 'oats', hunger: 60, order: 2, when: 'items.recipe >= 1' },
      { id: 'brew', title: 'A dark brew', line: 'Bitter.', herb: 'mint', also: ['sorrel'], dream: 'water', order: 3, when: 'items.recipe >= 1 && lesser > 0.9 && !done.brew' },
    ),
  },
  notes: byId<Note>(
    { id: 'tamsin', kind: 'person', title: 'Tamsin Reed', text: 'A miller.', step: 'miller', order: 1 },
    { id: 'room', kind: 'place', title: 'The spare room', text: 'Dry.', step: 'road', order: 2 },
    { id: 'straw', kind: 'evidence', title: 'Straw', text: 'It stood up.', step: 'fight', order: 3 },
    { id: 'pin', kind: 'evidence', title: 'The pin', text: 'It was taken out.', step: 'fortune', order: 4 },
  ),
  links: byId<LinkDef>({ id: 'again', of: ['straw', 'pin'], text: 'It comes back on Day {day}, with no moon.', step: 'foreseen' }, { id: 'hers', of: ['tamsin', 'room'], text: 'The room is hers.' }),
  wards: byId<WardDef>(
    { id: 'sill', at: 'door', when: 'done.brew', gathers: [gathers('salt', 'race-1')], lacks: [{ item: 'salt', says: 'It wants salt' }, { item: 'twine', says: 'It wants twine' }], heals: true, order: 1 },
    { id: 'wheelhouse', at: 'race', when: 'done.sill && done.dream', gathers: [gathers('salt', 'race-2')], lacks: [{ item: 'salt', says: 'It wants salt' }], order: 2 },
  ),
  senses: {
    ...sample.senses,
    ...byId<SenseDef>(
      { id: 'straw', sense: 'smell', text: 'Dry straw', from: 'from the shed', range: 30, place: 'shed', when: 'done.shed && !done.fight', order: 2 },
      { id: 'hush', sense: 'sound', text: 'The frogs have stopped', from: 'from the race', range: 20, place: 'race', when: 'done.shed && !done.fight && dark', order: 3 },
      { id: 'herbs', sense: 'smell', text: '{herb}, green on the air', from: 'by the trees', range: 18, place: 'trees', step: 'forage', order: 4 },
      { id: 'salt', sense: 'sound', text: 'Grains running', from: 'by the race', range: 30, order: 5 },
    ),
  },
  finds: byId<FindDef>(
    find('boat', 'ford', 1, { x: -8, z: -6 }),
    find('net', 'ford', 2, { x: 7, z: 5 }),
    ...[0.2, 0.45, 0.95].map((along, i) => find(`mark-${i}`, 'upriver', i + 1, { along, side: 2, ...(i === 2 && { last: true, early: 'Go back and look.' }) })),
  ),
  companions: byId<CompanionDef>({ id: 'wright', name: 'Ode Marl', title: 'a wheelwright', dialogue: 'wright', step: 'wheelhouse', color: '#6e5a3c', polearm: 3, aim: 0.15, reach: 2.3, every: 2.6, speed: 3.6, kill: '{foe} falls.', futile: '{foe} shrugs.' }),
  areas: {
    ...sample.areas,
    spare: { ...sample.areas.spare, layout: { ...sample.areas.spare.layout!, pieces: [...sample.areas.spare.layout!.pieces, { piece: 'shelf', x: 0, z: 0 }, { piece: 'shelf', x: 3, z: 0 }] } },
    ...byId<StoryArea>({ id: 'ford', title: 'The ford', called: 'ford' }, { id: 'market', title: 'The market', called: 'market' }),
  },
  places: {
    ...sample.places,
    ...byId<PlaceDef>(
      { id: 'race', area: 'mill', at: { piece: 'yard', cell: [1.5, 1.5], by: [-7, -6] }, reach: 3 },
      { id: 'door', area: 'spare', at: { piece: 'door', cell: [0.5, 0.5] }, reach: 2 },
      { id: 'shelves', area: 'spare', at: { each: ['shelf'], shared: true, cell: [0, 0.5] }, reach: 2, when: 'done.wheel', gather: { step: 'a crop', says: '{herb}.', model: 'sprig', spot: 'sack-' } },
      { id: 'banks', area: 'ford', at: { middle: true }, when: 'done.print' },
      { id: 'towpath', area: 'ford', at: { middle: true, by: [8, 0], to: { edge: 'north', in: 2 } }, when: 'done.told' },
    ),
  },
  props: {
    ...sample.props,
    ...byId<PropDef>(
      { id: 'tracks', model: 'post', place: 'shed', when: 'done.shed', trail: { to: 'race', every: 1.5, from: 2, until: 2 } },
      { id: 'sill', model: 'post', place: 'door', when: 'done.sill' },
      { id: 'lamp', model: 'post', place: 'door' },
      { id: 'rut', model: 'post', place: 'towpath', along: [0.1, 0.9] },
    ),
  },
  models: { ...sample.models, ...byId(post('post')) },
}

function find(id: string, stepId: string, order: number, more: Partial<FindDef>): FindDef {
  return { id, step: stepId, order, title: id, text: id, model: 'post', place: stepId === 'ford' ? 'banks' : 'towpath', sense: { sense: 'smell', text: id, from: 'there', range: 26 }, ...more }
}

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
