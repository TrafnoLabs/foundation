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
const world = (id: string): World => ({ ...laid(id), start: 'mill', foes: pack.creatures, doors: () => [] })
const empty = (name: string, width: number, depth: number): World => ({ area: { id: name, name, pieceSet: 'farmland', width, depth, version: 1, pieces: {} }, set: sets.farmland, start: 'mill', foes: pack.creatures, doors: () => [] })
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
  assert.deepEqual(is(world('mill')), ['mill'])
  assert.deepEqual(is(world('spare')), ['spare'])
  assert.deepEqual(is(empty('The Old Ford', 8, 12)), ['ford'])
  assert.deepEqual(is(empty('Market day', 8, 12)), ['market'])
  assert.deepEqual(is(empty('Elsewhere', 8, 12)), [])
  // one of a game's is the area it says, whatever stands in it
  const said = empty('The Old Ford', 8, 12)
  assert.deepEqual(is({ ...said, area: { ...said.area, game: 'g', part: 'spare' } }), ['spare'])
  assert.deepEqual(is({ ...said, area: { ...said.area, game: 'g', part: 'barn' } }), [])
  // somebody living there makes it another place, a foe that came in does not
  const withA = (kind: string) => {
    const w = world('spare')
    return { ...w, area: { ...w.area, npcs: { r: { id: 'r', name: kind, kind, x: 1, z: 1 } } } }
  }
  assert.deepEqual(is(withA('strawman')), ['spare'])
  assert.deepEqual(is(withA('wife')), [])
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
  const w = world('mill')
  const h = spotOf({ open: 2, near: 'signpost' }, w)!
  const cx = h.x / w.set.cell - 1
  const cz = h.z / w.set.cell - 1
  for (const p of Object.values(w.area.pieces)) {
    const { w: pw, d } = turned(pieceOf(w.set, p.piece)!, p.rot)
    assert.ok(p.x + pw <= cx || p.x >= cx + 2 || p.z + d <= cz || p.z >= cz + 2, `${p.piece} at ${p.x},${p.z} overlaps ${cx},${cz}`)
  }
  assert.equal(spotOf({ open: 50, near: 'signpost' }, w), null)
})

test('what is gathered has a spot each, the same each time', () => {
  const mill = new Ground(story, world('mill'))
  const spots = mill.spots(pack.places.trees)
  assert.deepEqual(spots.map((s) => s.herb.id), ['mint', 'sorrel'])
  assert.deepEqual(new Ground(story, world('mill')).spots(pack.places.trees), spots)
  assert.equal(new Set(spots.map((s) => s.spot)).size, 2)
  // spread over the shelves, known by what each is
  const shelves = new Ground(story, world('spare')).spots(pack.places.shelves)
  assert.deepEqual(shelves.map((s) => s.spot), ['sack-barley', 'sack-oats', 'sack-rye'])
  assert.ok(shelves.every((s, i) => !i || s.x > shelves[i - 1].x))
})

test('what is set in an area follows the story', () => {
  const mill = new Ground(story, world('mill'))
  const keys = (g: Ground, p: ReturnType<typeof play>) => g.things(p).map((t) => t.key)
  assert.deepEqual(keys(mill, play('')), [])
  const [first] = mill.spots(pack.places.trees)
  assert.equal(keys(mill, play('morning')).length, 2)
  assert.ok(!keys(mill, play('morning', {}, [first.spot])).includes(`spot-${first.spot}`))
  assert.deepEqual(keys(mill, play('shed')), ['tracks'])
  assert.deepEqual(keys(mill, play('fortune', { items: { pin: 1 } })), ['pin'])
  assert.deepEqual(keys(mill, play('fortune wheel', { items: { pin: 1 } })), [])
  // the next ward's things wait where they are gathered until they are held
  assert.deepEqual(keys(mill, play('brew')), ['spot-race-1'])
  assert.deepEqual(keys(mill, play('brew', { items: { salt: 1 } })), [])
  assert.deepEqual(keys(mill, play('brew sill dream', {}, ['race-1'])), ['spot-race-2'])
  const spare = new Ground(story, world('spare'))
  assert.ok(spare.blessed && !mill.blessed)
  assert.deepEqual(keys(spare, play('sill')).sort(), ['lamp', 'sill'])
})

test('what lies about is round the middle of its area, or along its road', () => {
  const g = new Ground(story, empty('Ford', 8, 12))
  assert.deepEqual(g.finds(at('')), [])
  const banks = g.finds(at('print'))
  assert.deepEqual(banks.map((f) => f.id), ['boat', 'net'])
  assert.deepEqual([banks[0].x, banks[0].z], [32, 54])
  const road = g.finds(at('print told')).filter((f) => f.step === 'upriver')
  assert.equal(road.length, 3)
  for (let i = 1; i < 3; i++) assert.ok(road[i].z < road[i - 1].z)
  assert.ok(road[2].last && road[2].z > 2)
  assert.deepEqual(alongOf(pack.places.towpath.at, g.world, 1), { x: 48, z: 2 })
  const rut = g.things(play('told')).find((t) => t.key === 'rut')!
  assert.ok(rut.length! > 40 && rut.at[0].x === 48)
})

test('there is something to sense where something is', () => {
  const mill = new Ground(story, world('mill'))
  const ids = (p: ReturnType<typeof play>) => mill.senses(p).map((s) => s.id)
  assert.deepEqual(ids(play('noise')), ['shed'])
  assert.deepEqual(ids(play('brew')), ['salt'])
  const herbs = mill.senses(play('morning'))
  assert.equal(herbs.length, 2)
  assert.match(herbs[0].text, /^Mint, /)
  const ford = new Ground(story, empty('Ford', 8, 12))
  assert.equal(ford.senses(play('print')).length, 2)
  assert.equal(ford.senses(play('print', {}, [], ['boat'])).length, 1)
  assert.equal(ford.senses(play('print ford')).length, 0)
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
