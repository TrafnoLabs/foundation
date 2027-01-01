import assert from 'node:assert/strict'
import { test } from 'node:test'
import * as THREE from 'three/webgpu'
import { distanceTo, outlineOf, WalkGrid } from '../nav/WalkGrid.ts'
import { GameFiles } from '../story/Files.ts'
import type { ModelDef, Part } from '../story/Props.ts'
import type { Thing } from './PieceSet.ts'
import { floorAt, footing, solidOf, Things } from './Things.ts'

const box = (size: [number, number, number], at: [number, number, number], more: Partial<Part> = {}): Part => ({ shape: 'box', size, at, color: '#886644', ...more }) as Part
const model = (id: string, ...parts: Part[]) => ({ id, title: id, parts }) as unknown as ModelDef

const models = Object.fromEntries(
  [
    model('hut', box([4, 3, 3], [0, 1.5, 0])),
    model('quay', box([4, 0.4, 20], [0, 0.8, 0]), box([0.3, 1.2, 0.3], [1.8, 1.4, 9])),
    model('gate', box([0.4, 3, 0.4], [-2, 1.5, 0]), box([0.4, 3, 0.4], [2, 1.5, 0]), box([4.4, 0.4, 0.4], [0, 2.8, 0])),
    model('rug', box([2, 0.05, 2], [0, 0.025, 0])),
  ].map((m) => [m.id, m]),
)

function things(...list: Omit<Thing, 'id'>[]): Record<string, Thing> {
  return Object.fromEntries(list.map((t, i) => [`t${i + 1}`, { id: `t${i + 1}`, ...t }]))
}

function stood(list: Record<string, Thing>, ground: (x: number, z: number) => number = () => 0, water?: number) {
  const t = new Things(new GameFiles(), () => {})
  t.setModels(models)
  t.sync(list, ground, water)
  const grid = new WalkGrid(40, 40)
  t.block(grid)
  return { t, grid }
}

test('the outline round points, and how far a point is from it', () => {
  const o = outlineOf([{ x: 0, z: 0 }, { x: 2, z: 2 }, { x: 4, z: 0 }, { x: 4, z: 4 }, { x: 0, z: 4 }, { x: 2, z: 0 }])
  assert.equal(o.length, 4)
  assert.equal(distanceTo(o, { x: 1, z: 1 }), 0)
  assert.equal(distanceTo(o, { x: 7, z: 4 }), 3)
})

test('a house turned is gone round as it stands', () => {
  const { grid } = stood(things({ model: 'hut', x: 20, z: 20, facing: Math.PI / 4 }))
  const free = (x: number, z: number) => grid.walkable(...grid.cellOf({ x, z }))
  assert.ok(!free(20, 20))
  assert.ok(!free(22.5, 20.5), 'one of its corners')
  assert.ok(free(22.5, 22.5) && free(22.5, 17.5), 'not the corners of the box round it')
  const p = grid.findPath({ x: 20.5, z: 10.5 }, { x: 20.5, z: 30.5 })
  assert.ok(p && p.length > 2, 'the way goes round')
})

test('a house walked through is in nobody\'s way, and a small one is small', () => {
  const { grid } = stood(things({ model: 'hut', x: 20, z: 20, through: true }))
  assert.ok(grid.blocked.every((b) => !b))
  const half = stood(things({ model: 'hut', x: 20, z: 20, scale: 0.5 })).grid.blocked.reduce((a, b) => a + b, 0)
  const twice = stood(things({ model: 'hut', x: 20, z: 20, scale: 2 })).grid.blocked.reduce((a, b) => a + b, 0)
  assert.ok(half > 0 && half < twice)
})

test('a gate is walked through between its posts, under its beam', () => {
  const { grid } = stood(things({ model: 'gate', x: 20.5, z: 20.5 }))
  assert.ok(grid.walkable(...grid.cellOf({ x: 20.5, z: 20.5 })))
  assert.ok(!grid.walkable(...grid.cellOf({ x: 18.5, z: 20.5 })))
})

test('a quay over the water is walked on, but not its post', () => {
  const { t, grid } = stood(things({ model: 'quay', x: 20, z: 20 }), () => -2, 0)
  // it stands on the bed of the water, so its top is at -1 and under it
  assert.ok(!t.over(30, 20))
  assert.ok(Math.abs(t.floor(20, 20) + 1) < 1e-6)
  assert.ok(t.over(20, 20))
  assert.ok(grid.walkable(...grid.cellOf({ x: 20.5, z: 20.5 })))
  assert.ok(!grid.walkable(...grid.cellOf({ x: 18.2, z: 11 })), 'the post, which is turned with it')
})

test('a wall is no floor, and what is over the head is in nobody\'s way', () => {
  const wall = solidOf([0, 4].flatMap((x) => [0, 3].flatMap((y) => [0, 4].map((z) => new THREE.Vector3(x, y, z)))))
  const high = { ...wall, low: 2.5, high: 3 }
  const { floors, blocks } = footing([wall, high], () => 0)
  assert.deepEqual([floors.length, blocks.length], [0, 1])
  assert.equal(floorAt(floors, 1, 1, 0), 0)
})

test('its door is before its front, whichever way that looks', () => {
  const at = (facing: number) => stood(things({ model: 'hut', x: 20, z: 20, facing, link: 'inside' })).t.doors()[0].at
  const near = (p: { x: number; z: number }, x: number, z: number) => assert.ok(Math.hypot(p.x - x, p.z - z) < 1e-6, JSON.stringify(p))
  near(at(Math.PI), 20, 22.5) // south
  near(at(0), 20, 17.5)
  near(at(Math.PI / 2), 22.5, 20) // east
})

test('what is not another stays, and what changed is seen', () => {
  const { t } = stood(things({ model: 'hut', x: 5, z: 5 }, { model: 'rug', x: 9, z: 9 }))
  const was = [...t.group.children]
  assert.equal(t.sync(things({ model: 'hut', x: 5, z: 5 }, { model: 'rug', x: 9, z: 9 }), () => 0), false)
  assert.equal(t.sync(things({ model: 'hut', x: 6, z: 5 }, { model: 'rug', x: 9, z: 9 }), () => 0), true)
  assert.deepEqual(t.group.children, was, 'moved, not made again')
  t.setModels({ ...models, hut: model('hut', box([1, 1, 1], [0, 0.5, 0])) })
  assert.equal(t.sync(things({ model: 'hut', x: 6, z: 5 }, { model: 'rug', x: 9, z: 9 }), () => 0), true)
  assert.ok(t.group.children.includes(was[1]) && !t.group.children.includes(was[0]), 'only the model that changed')
  assert.equal(t.sync({}, () => 0), true)
  assert.equal(t.size, 0)
})

test('many plain shapes are one to draw', () => {
  const { t } = stood(things({ model: 'quay', x: 5, z: 5 }))
  let meshes = 0
  t.group.traverse((o) => (meshes += o instanceof THREE.Mesh ? 1 : 0))
  assert.equal(meshes, 1)
})

test('the mark round one is turned as it is', () => {
  const c = stood(things({ model: 'hut', x: 20, z: 20, facing: Math.PI / 4 })).t.corners('t1')!
  assert.equal(c.length, 4)
  assert.ok(Math.abs(Math.hypot(c[1].x - c[0].x, c[1].z - c[0].z) - 4) < 1e-6)
  assert.ok(Math.abs(Math.hypot(c[2].x - c[1].x, c[2].z - c[1].z) - 3) < 1e-6)
})

test('a model that is only a file keeps its place until the file is here', () => {
  const files = new GameFiles(() => new Promise(() => {})) // still on its way
  files.setAssets({ tower: { id: 'tower', type: 'glb', sha256: 'aa' } })
  const t = new Things(files, () => {})
  t.setModels({ tower: { id: 'tower', parts: [{ asset: 'tower' }] } })
  t.sync(things({ model: 'tower', x: 5, z: 5 }), () => 0)
  let kept = 0
  t.group.traverse((o) => (kept += o.userData.file ? 1 : 0))
  assert.equal(kept, 1, 'what the file fills in stands in the area')
})
