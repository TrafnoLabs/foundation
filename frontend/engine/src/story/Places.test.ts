import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { fit, pieceOf, turned, type AreaDef, type Npc, type PieceSet, type Placement } from '../area/PieceSet.ts'
import { Ground } from './Ground.ts'
import { at, pack, story } from './Package.fixture.ts'
import { alongOf, isArea, spotOf, type World } from './Places.ts'
import { trailSteps } from './Props.ts'

const sets = Object.fromEntries(
  ['farmland', 'kitchen'].map((id) => [id, JSON.parse(readFileSync(new URL(`../../../../backend/features/game/piecesets/${id}.json`, import.meta.url), 'utf8')) as PieceSet]),
)

// An area as an author lays it out from the story's own
function laid(id: string): { area: AreaDef; set: PieceSet } {
  const { title, layout } = pack.areas[id]
  const { pieceSet, width, depth, pieces, people = [] } = layout!
  const named = pieces.map((p, i): Placement => ({ id: p.id ?? `p${i}`, piece: p.piece, x: p.x, z: p.z, rot: p.rot ?? 0 }))
  const npcs = Object.fromEntries(people.map((n, i): [string, Npc] => [`n${i}`, { ...n, id: `n${i}` }]))
  return { area: { id, name: title, pieceSet, width, depth, version: 1, pieces: Object.fromEntries(named.map((p) => [p.id, p])), npcs }, set: sets[pieceSet] }
}
const world = (id: string): World => ({ ...laid(id), start: 'farmstead', foes: pack.creatures, doors: () => [] })
const empty = (name: string, width: number, depth: number): World => ({ area: { id: name, name, pieceSet: 'farmland', width, depth, version: 1, pieces: {} }, set: sets.farmland, start: 'farmstead', foes: pack.creatures, doors: () => [] })
const play = (steps: string, more: Parameters<typeof at>[1] = {}, picked: string[] = [], seen: string[] = []) => ({ s: at(steps, more), picked: Object.fromEntries(picked.map((p) => [p, true])), seen: new Set(seen) })

test("every area's layout fits, piece by piece", () => {
  for (const a of Object.values(pack.areas)) {
    if (!a.layout) continue
    const { area, set } = laid(a.id)
    const placed: Record<string, Placement> = {}
    for (const p of Object.values(area.pieces)) {
      assert.equal(fit(set, area.width, area.depth, placed, p), '', `${a.id}: ${JSON.stringify(p)}`)
      placed[p.id] = p
    }
    // indoors, people stand on the floor
    for (const n of set.interior ? Object.values(area.npcs!) : []) {
      const [x, z] = [Math.floor(n.x / set.cell), Math.floor(n.z / set.cell)]
      const under = Object.values(placed).find((p) => {
        const t = turned(pieceOf(set, p.piece)!, p.rot)
        return x >= p.x && x < p.x + t.w && z >= p.z && z < p.z + t.d
      })
      assert.equal(under, undefined, `${n.name} stands on ${under?.piece}`)
    }
  }
})

test('an area is known by what is true of it, whatever it is called', () => {
  const is = (w: World) => Object.values(pack.areas).filter((a) => isArea(a, w)).map((a) => a.id)
  assert.deepEqual(is(world('farmstead')), ['farmstead'])
  assert.deepEqual(is(world('kitchen')), ['kitchen'])
  assert.deepEqual(is(world('cottage')), ['cottage'])
  assert.deepEqual(is(empty('Old Ashby green', 8, 12)), ['village'])
  assert.deepEqual(is(empty('Aldermere', 8, 12)), ['capital'])
  assert.deepEqual(is(empty('Elsewhere', 8, 12)), [])
  // one of a game's is the area it says, whatever stands in it
  const said = empty('Old Ashby green', 8, 12)
  assert.deepEqual(is({ ...said, area: { ...said.area, game: 'g', part: 'cottage' } }), ['cottage'])
  assert.deepEqual(is({ ...said, area: { ...said.area, game: 'g', part: 'mill' } }), [])
  // one the Hollowed came into is still empty
  const night = world('cottage')
  assert.deepEqual(is({ ...night, area: { ...night.area, npcs: { r: { id: 'r', name: 'Hollowed', kind: 'hollowed', x: 1, z: 1 } } } }), ['cottage'])
})

test('a place is where its pieces are', () => {
  const inYard = { piece: 'yard', cell: [1.5, 1.5], by: [-7, -6] } as const
  const one = (piece: string, x: number, z: number, cell = 4): World => ({ ...empty('x', 12, 12), set: { ...sets.farmland, cell }, area: { ...empty('x', 12, 12).area, pieces: { a: { id: 'a', piece, x, z, rot: 0 } } } })
  assert.deepEqual(spotOf(inYard, one('yard', 2, 4)), { x: 7, z: 16 })
  assert.equal(spotOf(inYard, one('barn', 2, 4)), null)
  assert.deepEqual(spotOf({ piece: 'barn', door: true, by: [0, 6] }, { ...one('barn', 2, 4), doors: () => [{ id: 'a', at: { x: 9, z: 9 } }] }), { x: 9, z: 15 })
  assert.deepEqual(spotOf({ piece: 'barn', door: true }, one('barn', 2, 4)), { x: 10, z: 18 })
  assert.deepEqual(spotOf({ edge: 'north', in: 3 }, empty('x', 2, 2)), { x: sets.farmland.cell, z: 3 })
  assert.equal(spotOf({ hearthstone: true }, empty('x', 2, 2)), null)
  const fields = empty('x', 12, 12)
  fields.area.pieces = { a: { id: 'a', piece: 'field', x: 8, z: 7, rot: 0 }, b: { id: 'b', piece: 'field', x: 10, z: 7, rot: 0 } }
  assert.deepEqual(spotOf({ piece: 'field', which: 'southeast', cell: [1, 2], by: [-0.5, 0.5] }, fields), { x: 11 * fields.set.cell - 0.5, z: 9 * fields.set.cell + 0.5 })
})

test('an open place stands on free ground near its piece', () => {
  const w = world('farmstead')
  const h = spotOf({ open: 3, near: 'signpost' }, w)!
  const cx = h.x / w.set.cell - 1.5
  const cz = h.z / w.set.cell - 1.5
  for (const p of Object.values(w.area.pieces)) {
    const { w: pw, d } = turned(pieceOf(w.set, p.piece)!, p.rot)
    assert.ok(p.x + pw <= cx || p.x >= cx + 3 || p.z + d <= cz || p.z >= cz + 3, `${p.piece} at ${p.x},${p.z} overlaps ${cx},${cz}`)
  }
  assert.equal(spotOf({ open: 50, near: 'signpost' }, w), null)
})

test('what is gathered has a spot each, the same each time', () => {
  const farm = new Ground(story, world('farmstead'))
  const spots = farm.spots(pack.places.trees)
  assert.deepEqual(spots.map((s) => s.herb.id), story.gathered('trees').map((h) => h.id))
  assert.deepEqual(new Ground(story, world('farmstead')).spots(pack.places.trees), spots)
  assert.equal(new Set(spots.map((s) => s.spot)).size, 3)
  const shelves = new Ground(story, world('cottage')).spots(pack.places.shelves)
  assert.deepEqual(shelves.map((s) => s.spot), ['bundle-lavender', 'bundle-mugwort', 'bundle-valerian', 'bundle-sage'])
  assert.ok(shelves.every((s, i) => !i || s.x > shelves[i - 1].x))
})

test('what is set in an area follows the story', () => {
  const farm = new Ground(story, world('farmstead'))
  const keys = (g: Ground, p: ReturnType<typeof play>) => g.things(p).map((t) => t.key)
  assert.deepEqual(keys(farm, play('')), [])
  const [first] = farm.spots(pack.places.trees)
  assert.equal(keys(farm, play('morning')).length, 3)
  assert.ok(!keys(farm, play('morning', {}, [first.spot])).includes(`spot-${first.spot}`))
  assert.deepEqual(keys(farm, play('howl')).sort(), ['drag-marks', 'scorch'])
  assert.ok(keys(farm, play('reading')).includes('flood') && !keys(farm, play('reading ditch')).includes('flood'))
  // the next ward's things wait at the culvert until they are held
  const wards = play('truedream')
  assert.ok(keys(farm, wards).includes('spot-culvert-stones'))
  assert.ok(!keys(farm, play('truedream', { items: { riverstones: 1 } })).includes('spot-culvert-stones'))
  const cottage = new Ground(story, world('cottage'))
  assert.ok(cottage.blessed && !farm.blessed)
  assert.deepEqual(keys(cottage, play('ward')).sort(), ['sill-pebbles', 'threshold-ward'])
})

test('what lies about is round the middle of its area, or along its road', () => {
  const g = new Ground(story, empty('Ashby', 8, 12))
  assert.deepEqual(g.finds(at('')), [])
  const lane = g.finds(at('track'))
  assert.deepEqual(lane.map((f) => f.model), ['ajar-door', 'cold-table', 'small-shoe', 'furrows'])
  assert.deepEqual([lane[0].x, lane[0].z], [32, 54])
  const north = g.finds(at('track council')).filter((f) => f.step === 'northroad')
  assert.equal(north.length, 4)
  for (let i = 1; i < 4; i++) assert.ok(north[i].z < north[i - 1].z)
  assert.ok(north[3].last && north[3].z > 2)
  assert.deepEqual(alongOf(pack.places.northroad.at, g.world, 1), { x: 48, z: 2 })
})

test('there is something to sense where something is', () => {
  const farm = new Ground(story, world('farmstead'))
  const ids = (p: ReturnType<typeof play>) => farm.senses(p).map((s) => s.id)
  assert.deepEqual(ids(play('reading')), ['ditch'])
  assert.deepEqual(ids(play('truedream')), ['riverstones'])
  const herbs = farm.senses(play('morning', { items: {} }))
  assert.equal(herbs.length, 3)
  assert.match(herbs[0].text, /thyme, /i)
  const village = new Ground(story, empty('Ashby', 8, 12))
  assert.equal(village.senses(play('track')).length, 4)
  assert.equal(village.senses(play('track', {}, [], ['ashby-door'])).length, 3)
  assert.equal(village.senses(play('track ashby')).length, 0)
})

test('a trail runs from one place toward another', () => {
  const marks = trailSteps({ x: 50, z: 40 }, { x: 20, z: 40 }, { to: 'barn', every: 1.5, from: 2, until: 2, wander: 0.35, faces: true })
  assert.ok(marks.length >= 15 && marks[0].x < 50 && marks.at(-1)!.x > 20)
  assert.ok(marks.every((p) => Math.abs(p.z - 40) < 0.5 && p.heading === marks[0].heading))
  const prints = trailSteps({ x: 0, z: 0 }, { x: 10, z: 0 }, { to: 'sign', every: 1.6, from: 2, until: 1, sway: 0.35, turn: 10 })
  assert.ok(prints.length >= 4 && prints.every((p) => p.x > 1 && p.x < 9 && Math.abs(p.z) < 0.5))
  assert.ok(prints[0].z > 0 !== prints[1].z > 0 && prints[0].heading === -prints[1].heading)
  assert.deepEqual(trailSteps({ x: 1, z: 1 }, { x: 1, z: 1 }, { to: 'x', every: 1, from: 0, until: 0 }), [])
})
