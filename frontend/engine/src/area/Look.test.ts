import assert from 'node:assert/strict'
import { test } from 'node:test'
import * as THREE from 'three/webgpu'
import { Pace } from '../render/Pace.ts'
import { layerOf, SIZE, surfaceNames, tileOf } from '../render/Surfaces.ts'
import { groundMap, holds } from './GroundMap.ts'
import { Heights, lightMap, type Lamp } from './LightMap.ts'
import { buildModel, isBare, madeOf } from './Models.ts'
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
  const g = groundMap(10, 10, 2, 0x708090, [road, yard], (c) => c === 0x102030)
  const at = (x: number, z: number) => Array.from(g.texels.slice((Math.floor((z + 2) * 4) * g.w + Math.floor((x + 2) * 4)) * 4).slice(0, 4))
  assert.deepEqual(at(5, 2), [0x10, 0x20, 0x30, 255])
  assert.deepEqual(at(1, 2), [0x40, 0x50, 0x60, 0])
  assert.deepEqual(at(1, 8), [0x70, 0x80, 0x90, 0])
  const big = groundMap(900, 300, 28, 0, [], isBare)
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
  let slopes = 0
  for (let i = 0; i < made.count; i++) {
    if (made.getX(i) !== layerOf('thatch') || Math.abs(normal.getY(i)) < 0.3) continue
    slopes += Math.sign(normal.getY(i))
  }
  assert.ok(slopes > 0, 'a roof looks up')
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
