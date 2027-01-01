import assert from 'node:assert/strict'
import { test } from 'node:test'
import * as THREE from 'three/webgpu'
import { Pace } from '../render/Pace.ts'
import { layerOf, SIZE, surfaceNames, tileOf } from '../render/Surfaces.ts'
import { groundMap, holds } from './GroundMap.ts'
import { Heights, lightMap, type Lamp } from './LightMap.ts'
import { Folk } from './Folk.ts'
import { buildModel } from './Models.ts'
import { coverOf, madeOf } from './Parts.ts'
import { LandGround } from './Land.ts'
import { putOnLand } from './LandMesh.ts'
import { Weld } from './Weld.ts'

test('a surface goes on from one tile to the next', () => {
  for (const name of surfaceNames) {
    const t = tileOf(name)
    const at = (x: number, y: number) => t[(((y + SIZE) % SIZE) * SIZE + ((x + SIZE) % SIZE)) * 4]
    // how far apart neighbours are over the seam, and the most anywhere else
    const apart = (x: number) => Array.from({ length: SIZE }, (_, i) => Math.abs(at(x, i) - at(x - 1, i))).reduce((a, b) => a + b) / SIZE
    const down = (y: number) => Array.from({ length: SIZE }, (_, i) => Math.abs(at(i, y) - at(i, y - 1))).reduce((a, b) => a + b) / SIZE
    const others = Array.from({ length: SIZE - 1 }, (_, i) => i + 1)
    assert.ok(apart(0) <= Math.max(...others.map(apart)) + 2, `${name} across`)
    assert.ok(down(0) <= Math.max(...others.map(down)) + 2, `${name} down`)
    let sum = 0
    for (let i = 0; i < t.length; i += 4) sum += t[i]
    const mean = sum / (SIZE * SIZE)
    assert.ok(mean > 90 && mean < 165, `${name} changes its colour: ${mean}`)
  }
})

const lamp = (x: number, over: Partial<Lamp> = {}): Lamp => ({ x, y: 2, z: 5, color: [1, 1, 1], reach: 8, ...over })

test('a wall stops a lamp, and two lamps light more than one', () => {
  const open = new Heights(10, 10, 0.5, 0, () => 0)
  const red = (h: Heights, lamps: Lamp[], x: number, bounced = 0) => lightMap(h, lamps, bounced).light[(10 * h.w + x * 2) * 4]
  const one = red(open, [lamp(3)], 7)
  assert.ok(one > 0)
  assert.ok(Math.abs(red(open, [lamp(3), lamp(3)], 7) - 2 * one) < 1e-6)
  const walled = new Heights(10, 10, 0.5, 0, () => 0)
  const wall = [4.5, 4, 0, 5.5, 4, 0, 5.5, 4, 10, 4.5, 4, 0, 5.5, 4, 10, 4.5, 4, 10]
  walled.lay(wall)
  assert.equal(red(walled, [lamp(3)], 7), 0)
  assert.ok(Math.abs(red(walled, [lamp(3)], 7, 0.35) - 0.35 * one) < 1e-6)
  const tree = new Heights(10, 10, 0.5, 0, () => 0)
  tree.lay(wall, true)
  assert.ok(Math.abs(red(tree, [lamp(3)], 7) - one) < 1e-6)
  assert.ok(Math.max(...tree.all) === 4)
})

test('the ground shows what was laid last, and where it is bare', () => {
  const road = { color: 0x102030, over: 2, outline: [[4, 0], [6, 0], [6, 10], [4, 10]] as [number, number][] }
  const yard = { color: 0x405060, over: 1, outline: [[0, 0], [10, 0], [10, 5], [0, 5]] as [number, number][] }
  const g = groundMap(10, 10, 2, 0x708090, [road, yard], (c) => (c === 0x102030 ? 'cobbles' : c === 0x405060 ? 'earth' : 'grown'))
  const at = (x: number, z: number) => Array.from(g.texels.slice((Math.floor((z + 2) * 4) * g.w + Math.floor((x + 2) * 4)) * 4).slice(0, 4))
  assert.deepEqual(at(5, 2), [0x10, 0x20, 0x30, 255])
  assert.deepEqual(at(1, 2), [0x40, 0x50, 0x60, 128])
  assert.deepEqual(at(1, 8), [0x70, 0x80, 0x90, 0])
  const big = groundMap(900, 300, 28, 0, [], coverOf)
  assert.ok(big.w <= 1024 && big.d <= 1024)
  assert.ok(holds(road.outline, 5, 5) && holds([...road.outline].reverse(), 5, 5) && !holds(road.outline, 7, 5))
})

test('pieces are made one, turned outward and each of its surface', () => {
  const house = buildModel('farmhouse', 2, 2, 5)
  house.updateMatrixWorld(true)
  const weld = new Weld()
  const seen = new Set<string>()
  let corners = 0
  house.traverse((o) => {
    if (!(o instanceof THREE.Mesh)) return
    const made = madeOf(o)
    seen.add(made.surface)
    weld.add(o, made)
    corners += o.geometry.index?.count ?? o.geometry.getAttribute('position').count
  })
  assert.ok(weld.size > 0 && weld.size <= corners)
  assert.ok(seen.has('thatch') && seen.has('stone'))
  const g = weld.geometry()
  const made = g.getAttribute('made')
  const normal = g.getAttribute('normal')
  const at = g.getAttribute('position')
  const [up, down]: number[][] = [[], []]
  for (let i = 0; i < made.count; i++) {
    if (made.getX(i) !== layerOf('thatch') || Math.abs(normal.getY(i)) < 0.3) continue
    ;(normal.getY(i) > 0 ? up : down).push(at.getY(i))
  }
  const mean = (a: number[]) => a.reduce((x, y) => x + y) / a.length
  assert.ok(mean(up) > mean(down) + 0.1, 'a roof looks up, and is thick')
})

test('a slow machine draws fewer pixels, and a quick one all of them', () => {
  const run = (p: Pace, ms: number, seconds: number) => {
    for (let t = 0; t < seconds * 1000; t += ms) p.frame(ms)
    return p.share
  }
  assert.equal(run(new Pace(), 16.7, 10), 1)
  assert.equal(run(new Pace(), 60, 10), 0.5)
  assert.equal(run(new Pace(), 300, 10), 0.5)
  const p = new Pace()
  run(p, 30, 1)
  assert.ok(p.share < 1)
  assert.equal(run(p, 16.7, 60), 1)
  // one long frame is no slow machine
  const once = new Pace()
  once.frame(700)
  assert.equal(run(once, 16.7, 3), 1)
})

test('trees stand where they always did', () => {
  // the ways of every area laid out go round them
  const at = (buildModel('copse', 2, 2, 5).userData.blockers as number[][]).map((r) => [(r[0] + r[2]) / 2, (r[1] + r[3]) / 2].map((v) => Math.round(v * 100) / 100))
  assert.deepEqual(at, [[0.76, -2.98], [-0.27, -0.07], [-1.28, -1.85], [1.55, -1.84], [-0.52, -1.5], [-1.57, 2.94], [2.01, 2.6]])
})

test('the houses of a town are whole, each its own, and leave its alleys open', () => {
  for (const model of ['street', 'townhouse', 'tallhouse', 'shop', 'row', 'archway', 'alley', 'tavern', 'market', 'fountain', 'towngate']) {
    const [w, d] = model === 'tavern' ? [2, 2] : model === 'row' || model === 'archway' ? [2, 1] : [1, 1]
    const shape = (seed: number) => {
      const g = buildModel(model, w, d, 10, seed)
      g.updateMatrixWorld(true)
      return g
    }
    const g = shape(3)
    const size = new THREE.Box3().setFromObject(g)
    // nothing of it stands on a neighbour's ground, but for eaves and signs
    assert.ok(size.max.x <= w * 5 + 0.8 && size.min.x >= -w * 5 - 0.8 && size.max.z <= d * 5 + 1.2 && size.min.z >= -d * 5 - 1.2, `${model} ${JSON.stringify(size)}`)
    for (const [x1, z1, x2, z2] of (g.userData.blockers ?? []) as number[][]) assert.ok(x1 < x2 && z1 < z2 && x1 >= -w * 5 && x2 <= w * 5, model)
    const key = (o: THREE.Object3D) => JSON.stringify(new THREE.Box3().setFromObject(o)) + o.children.length
    assert.equal(key(shape(3)), key(g), 'the same each time')
    if (model === 'tallhouse') assert.notEqual(key(shape(4)), key(g))
    // one walks through from south to north
    if (model === 'alley' || model === 'archway') assert.ok((g.userData.blockers as number[][]).every((r) => r[0] >= 1.5 || r[2] <= -1.5), `${model} is closed`)
  }
})

test('people walk the streets, never through what stands there', () => {
  const folk = new Folk()
  const clear = (x: number, z: number) => Math.hypot(x - 15, z - 5) > 2
  folk.set([0, 1, 2].map((i) => ({ x: 5 + i * 10, z: 5, size: 10 })), clear, () => 0)
  assert.ok(folk.count > 0)
  const at = new THREE.Matrix4()
  const first: number[] = []
  let moved = 0
  for (let t = 0; t < 400; t++) {
    folk.step(t * 0.1, false)
    for (let i = 0; i < folk.count; i++) {
      ;(folk.group.children[0] as THREE.InstancedMesh).getMatrixAt(i, at)
      const [x, z] = [at.elements[12], at.elements[14]]
      assert.ok(clear(x, z) && x > 0 && x < 30 && z > 0 && z < 10)
      first[i] ??= x
      moved = Math.max(moved, Math.abs(x - first[i]))
    }
  }
  assert.ok(moved > 3)
})

test('the pieces of a walled city are whole and keep to their ground', () => {
  const sizes: Record<string, [number, number]> = { keep: [3, 3], temple: [2, 2], warehouse: [2, 1], hall: [2, 1], mansion: [2, 1], slipway: [1, 2], warship: [1, 3], carrack: [1, 3], brig: [1, 2], cog: [1, 2] }
  const ships = ['warship', 'carrack', 'brig', 'cog', 'fishingboat']
  const doors = ['ruin', 'keep', 'temple', 'warehouse', 'hall', 'mansion', ...ships.slice(0, 4)]
  for (const model of ['wall', 'walltower', 'wallcorner', 'citygate', 'ruin', 'keep', 'temple', 'well', 'statue', 'lamp', 'canal', 'canalbend', 'canalbridge', 'bridge', 'quay', 'slipway', 'warehouse', 'hall', 'stable', 'dyeworks', 'tannery', 'mansion', ...ships]) {
    const [w, d] = sizes[model] ?? [1, 1]
    const shape = (seed: number) => {
      const g = buildModel(model, w, d, 10, seed)
      g.updateMatrixWorld(true)
      return g
    }
    const g = shape(3)
    assert.ok(g.children.length > 1, `${model} is nothing`)
    const size = new THREE.Box3().setFromObject(g)
    // a ship's board reaches the shore, and a yard or a bowsprit stands out a little
    const over = ships.includes(model) ? 1.6 : 0.9
    assert.ok(size.max.x <= w * 5 + over && size.min.x >= -w * 5 - over && size.max.z <= d * 5 + 1.3 && size.min.z >= -d * 5 - 1.3, `${model} ${JSON.stringify(size)}`)
    for (const [x1, z1, x2, z2] of (g.userData.blockers ?? []) as number[][]) assert.ok(x1 < x2 && z1 < z2 && x1 >= -w * 5 - 0.31 && x2 <= w * 5 + 0.31, `${model} blocks ${[x1, z1, x2, z2]}`)
    const key = (o: THREE.Object3D) => JSON.stringify(new THREE.Box3().setFromObject(o)) + o.children.length
    assert.equal(key(shape(3)), key(g), `${model} the same each time`)
    assert.equal(!!g.userData.door, doors.includes(model), `${model} door`)
  }
  // a gate, a bridge and a canal's bridge are walked through
  const open = (model: string, x: number, z: number) => ((buildModel(model, 1, 1, 10, 1).userData.blockers ?? []) as number[][]).every((r) => x < r[0] || x > r[2] || z < r[1] || z > r[3])
  for (const z of [-4, 0, 4]) assert.ok(open('citygate', 0, z) && open('bridge', 0, z), 'a way through')
  for (const x of [-4, 0, 4]) assert.ok(open('canalbridge', x, 0))
  assert.ok(!open('canal', 0, 0) && !open('wall', 0, 0))
  // a shop is gone into, a house is not
  assert.ok(buildModel('shop', 1, 1, 10, 2).userData.door)
  assert.ok(!buildModel('townhouse', 1, 1, 10, 2).userData.door)
})

test('a ship lies on the water, and her board reaches from the shore to her deck', () => {
  // a quay 1.5 m over the water on the west, and deep water under her
  const land = new LandGround({ water: 0, heights: [[15, -200], [15, -200], [15, -200], [15, -200]] }, 1, 3, 10)
  const piece = new THREE.Group()
  piece.add(buildModel('warship', 1, 3, 10, 1))
  piece.position.set(5, 0, 15)
  putOnLand(piece, land)
  const model = piece.children[0]
  const hull = model.children.find((c) => c.userData.lies?.how === 'afloat')!
  const keel = new THREE.Box3().setFromObject(hull).min.y
  assert.ok(keel < -0.8 && keel > -2.5, `her keel is at ${keel}`)
  const board = model.children.find((c) => c.userData.lies?.how === 'gangway')!
  const reach = new THREE.Box3().setFromObject(board)
  assert.ok(reach.min.x < 0 && reach.min.y > 1.2 && reach.min.y < 1.8, `on the quay ${JSON.stringify(reach.min)}`)
  assert.ok(reach.max.y > 1.8 && reach.max.y < 4, `to her deck ${reach.max.y}`)
  // with no land she sits as she was made
  const flat = buildModel('cog', 1, 2, 10, 1)
  assert.ok(new THREE.Box3().setFromObject(flat).min.y < 0)
})

test('what stands in a room keeps to its cells', () => {
  for (const [model, w, d] of [['counter', 2, 1], ['candles', 1, 1], ['cards', 1, 1], ['chest', 1, 1], ['bunk', 1, 2], ['charts', 2, 1], ['crates', 1, 1], ['desk', 2, 1], ['books', 1, 1], ['herbs', 1, 1], ['cask', 1, 1], ['stair', 1, 1]] as const) {
    const g = buildModel(model, w, d, 2, 4)
    g.updateMatrixWorld(true)
    const size = new THREE.Box3().setFromObject(g)
    assert.ok(g.children.length > 1 && size.max.x <= w + 0.2 && size.min.x >= -w - 0.2 && size.max.z <= d + 0.75 && size.min.z >= -d - 0.2 && size.max.y < 2.6, `${model} ${JSON.stringify(size)}`)
    assert.ok(((g.userData.blockers ?? []) as number[][]).length > 0, model)
  }
})
