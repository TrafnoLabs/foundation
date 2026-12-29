import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { Lore } from './Lore.ts'
import type { LoreDef, MapDef, MapPoint } from './Package.ts'
import { arrived } from './Clock.ts'
import { timeText } from './MapPage.ts'
import { wordsOf } from './Words.ts'
import { drawMap, journey, landOf, mapsKnown, Ways, wayOn } from './WorldMap.ts'

// A map as Story Desk gives it, with how long its own journeys take
// (worldmap/sheet_test.go writes it)
const { map, ways } = JSON.parse(readFileSync(new URL('./testdata/map.json', import.meta.url), 'utf8')) as {
  map: MapDef
  ways: { From: MapPoint; To: MapPoint; By: 'foot' | 'horse'; Days: number }[]
}

const place = (id: string, title: string, areas: string[], known?: string): LoreDef => ({ id, title, kind: 'place', text: 'x', areas, known })
const world: MapDef = { ...map, id: 'world', title: 'The land', journeys: true, horse: 'pony', pins: { mill: { at: [0.3, 0.3] }, port: { at: [0.6, 0.4] }, cave: { at: [0.45, 0.6] } } }
const pack = { maps: { world }, areas: {}, lore: { mill: place('mill', 'The <mill>', ['yard', 'loft']), port: place('port', 'Port', ['quay']), cave: place('cave', 'The cave', ['dark'], 'done.find') } }
const state = { done: {}, items: {}, told: '', day: 0, hour: 9, night: 0, dark: false, greater: 0, lesser: 0 }

test('journeys take as long as in Story Desk', () => {
  const w = new Ways(map)
  for (const s of ways) {
    const days = w.trip(s.From, s.To, s.By)?.days ?? 0
    assert.ok(Math.abs(days / s.Days - 1) < 0.1, `${s.From} to ${s.To} by ${s.By}: ${days}, in Story Desk ${s.Days}`)
  }
})

test('nobody walks over the sea', () => {
  const land = landOf(map)!
  assert.ok(land.height.some((h) => h > 0.3))
  const strait = { ...map, land: btoa(String.fromCharCode(...Array.from({ length: 96 * 72 }, (_, i) => (i % 96 > 45 && i % 96 < 55 ? 10 : 100)))), lakes: '', lines: [] }
  assert.equal(new Ways(strait).trip([0.2, 0.3], [0.8, 0.3], 'foot'), null)
  assert.ok(new Ways({ ...strait, lines: [{ line: 'road', points: [[0.3, 0.3], [0.7, 0.3]] }] }).trip([0.2, 0.3], [0.8, 0.3], 'foot'))
})

test('a player sees the places they know of, and where they are', () => {
  const lore = new Lore(pack)
  lore.learn(state)
  let [m] = mapsKnown(pack, lore, 'loft')
  assert.deepEqual([m.pins.map((p) => p.id), m.here?.id], [['mill', 'port'], 'mill'])
  let svg = drawMap(m.map, { pins: m.pins, here: m.here?.id })
  assert.ok(svg.includes('The &#60;mill&#62;') && !svg.includes('<mill>'))
  assert.ok(!svg.includes('cave') && !JSON.stringify(m.pins).includes('cave'))
  lore.learn({ ...state, done: { find: true } })
  ;[m] = mapsKnown(pack, lore, 'loft')
  svg = drawMap(m.map, { pins: m.pins })
  assert.ok(svg.includes('The cave'))
})

test('the way behind them is by the places on the map', () => {
  const lore = new Lore(pack, { way: ['yard'] })
  for (const a of ['yard', 'loft', 'nowhere', 'quay', 'yard']) lore.be(a)
  assert.deepEqual(lore.toSave()?.way, ['loft', 'nowhere', 'quay', 'yard'])
  assert.deepEqual(wayOn(pack, world, lore.way), ['mill', 'port', 'mill'])
})

test('going from place to place takes the time the map has it take', () => {
  const w = new Ways(world)
  const foot = journey(pack, () => w, 'yard', 'quay', {})
  assert.ok(foot > 3, `${foot}`)
  assert.ok(journey(pack, () => w, 'yard', 'quay', { pony: 1 }) < foot)
  assert.equal(journey(pack, () => w, 'yard', 'loft', {}), 0)
  assert.equal(journey(pack, () => w, undefined, 'quay', {}), 0)
  assert.equal(journey({ ...pack, maps: { world: { ...world, journeys: false } } }, () => w, 'yard', 'quay', {}), 0)
})

test('the clock is as far on as the journey took', () => {
  assert.deepEqual(arrived({ day: 1, hour: 18 }, 2.8), { day: 4, hour: 2 })
  const words = wordsOf('map')
  assert.deepEqual([0.02, 0.44, 1.2, 3.6].map((d) => timeText(d, words)), ['an hour or less', '4 hours', 'a day', '4 days'])
})
