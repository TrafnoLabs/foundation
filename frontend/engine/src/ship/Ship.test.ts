import assert from 'node:assert/strict'
import { test } from 'node:test'
import { axisAngle, buildingDistance, CARGO_KG, IDLE_HELM, liftOf, lookQuat, rotate, ShipBody, type ShipTerrain } from './Ship.ts'
import type { ShipDesign } from '../story/World.ts'
import { blocks, design } from '../story/World.fixture.ts'

const skiff = design('skiff')!
const all = skiff.blocks.map((_, i) => i)

// A flat moon-like plane: solid below y = 0 (density is the height above it), pulled down at 1.62 m/s²
const flat: ShipTerrain = {
  density: (_x, y) => y,
  gravity: (_x, _y, _z, out) => Object.assign(out, { x: 0, y: -1.62, z: 0 }),
}
const run = (b: ShipBody, s: number, helm = IDLE_HELM) => {
  for (let t = 0; t < s; t += 1 / 60) b.step(1 / 60, helm)
}

test('quaternions: lookQuat faces forward with y up, rotate agrees', () => {
  const q = lookQuat({ x: 1, y: 0, z: 0 }, { x: 0, y: 1, z: 0 })
  const f = rotate(q, { x: 0, y: 0, z: -1 })
  assert.ok(Math.abs(f.x - 1) < 1e-6 && Math.abs(f.z) < 1e-6)
  const u = rotate(axisAngle({ x: 0, y: 0, z: 1 }, Math.PI / 2), { x: 1, y: 0, z: 0 })
  assert.ok(Math.abs(u.y - 1) < 1e-6)
})

test('a finished skiff hovers where it is left, against the pull', () => {
  const b = new ShipBody(skiff, all, { x: 0, y: 10, z: 0, q: [0, 0, 0, 1] }, flat, blocks)
  assert.ok(b.reach().y[1] > 1.62, 'its lift beats the moon')
  run(b, 5)
  assert.ok(Math.abs(b.y - 10) < 0.5, `holds its height: ${b.y}`)
})

test('with no lift thrusters it falls and rests on the ground', () => {
  const noLift = all.filter((i) => skiff.blocks[i].push !== 'up')
  const b = new ShipBody(skiff, noLift, { x: 0, y: 6, z: 0, q: [0, 0, 0, 1] }, flat, blocks)
  run(b, 6)
  assert.ok(b.grounded)
  // its lowest blocks (y = -1 thrusters are gone; the floor is y = 0) sit on the ground
  assert.ok(b.y > 0.3 && b.y < 1, `rests at ${b.y}`)
})

test('forward flies along its nose, and without a gyroscope it cannot turn', () => {
  const b = new ShipBody(skiff, all, { x: 0, y: 10, z: 0, q: [0, 0, 0, 1] }, flat, blocks)
  run(b, 2, { ...IDLE_HELM, forward: 1 })
  assert.ok(b.z < -2, `moved forward: ${b.z}`)
  const noGyro = all.filter((i) => skiff.blocks[i].type !== 'gyro')
  const c = new ShipBody(skiff, noGyro, { x: 0, y: 10, z: 0, q: [0, 0, 0, 1] }, flat, blocks)
  run(c, 1, { ...IDLE_HELM, yaw: 1 })
  assert.deepEqual(c.q, [0, 0, 0, 1])
  const d = new ShipBody(skiff, all, { x: 0, y: 10, z: 0, q: [0, 0, 0, 1] }, flat, blocks)
  run(d, 1, { ...IDLE_HELM, yaw: 1 })
  assert.notDeepEqual(d.q, [0, 0, 0, 1])
})

test('the dampeners stop it when the helm is let go', () => {
  const b = new ShipBody(skiff, all, { x: 0, y: 10, z: 0, q: [0, 0, 0, 1], v: [0, 0, -8] }, flat, blocks)
  run(b, 6)
  assert.ok(Math.hypot(b.v.x, b.v.y, b.v.z) < 0.2)
})

const prospector = design('prospector')!
const every = prospector.blocks.map((_, i) => i)

test('a prospector hovers on its battery, which drains, and falls once it is flat', () => {
  const b = new ShipBody(prospector, every, { x: 0, y: 10, z: 0, q: [0, 0, 0, 1], charge: 0.05 }, flat, blocks)
  assert.ok(b.powered && b.store > 0 && b.solar > 0)
  run(b, 2)
  assert.ok(b.charge < 0.05, `drains: ${b.charge}`)
  run(b, 30)
  assert.ok(b.charge < 1e-6, `flat: ${b.charge}`)
  assert.ok(b.power < 1, 'the panels alone cannot hold it up')
  run(b, 20)
  assert.ok(b.grounded, `falls: y ${b.y}`)
})

test('without a battery a prospector gets only what its panels give; parked, the panels charge it', () => {
  const noBattery = every.filter((i) => prospector.blocks[i].type !== 'battery')
  const b = new ShipBody(prospector, noBattery, { x: 0, y: 10, z: 0, q: [0, 0, 0, 1] }, flat, blocks)
  assert.equal(b.store, 0)
  run(b, 1)
  assert.ok(b.power < 1)
  const c = new ShipBody(prospector, every, { x: 0, y: 0.6, z: 0, q: [0, 0, 0, 1], charge: 0.2 }, flat, blocks)
  c.recharge(60)
  assert.ok(Math.abs(c.charge - (0.2 + (c.solar * 60) / c.store)) < 1e-9)
  // the skiff has no power blocks and does not count power
  assert.equal(new ShipBody(skiff, all, { x: 0, y: 10, z: 0, q: [0, 0, 0, 1] }, flat, blocks).powered, false)
})

test('a gentle landing breaks nothing; a fall from high breaks the blocks that struck, and it flies on without them', () => {
  const noLift = all.filter((i) => skiff.blocks[i].push !== 'up')
  const soft = new ShipBody(skiff, noLift, { x: 0, y: 4, z: 0, q: [0, 0, 0, 1] }, flat, blocks)
  run(soft, 4)
  assert.deepEqual(soft.takeBroken(), [])
  const hard = new ShipBody(skiff, noLift, { x: 0, y: 40, z: 0, q: [0, 0, 0, 1] }, flat, blocks)
  const mass = hard.mass
  run(hard, 9)
  const broken = hard.takeBroken()
  assert.ok(broken.length > 0, 'something broke')
  // the floor struck first: every broken block is on the bottom row (y 0, the lift thrusters being gone)
  assert.ok(broken.every((i) => skiff.blocks[i].at[1] === 0), JSON.stringify(broken.map((i) => skiff.blocks[i].at)))
  assert.ok(hard.mass < mass)
  assert.ok(broken.every((i) => !hard.blocks().includes(i)))
  assert.deepEqual(hard.takeBroken(), [])
})

const hauler = design('hauler')!

test('a finished hauler holds six holds and still hovers on the moon (V8)', () => {
  assert.equal(hauler.blocks.filter((b) => b.type === 'cargo').length, 6)
  const b = new ShipBody(hauler, hauler.blocks.map((_, i) => i), { x: 0, y: 10, z: 0, q: [0, 0, 0, 1], charge: 1 }, flat, blocks)
  assert.ok(b.reach().y[1] > 1.62 * 2, `lift ${b.reach().y[1]}`)
  run(b, 5)
  assert.ok(Math.abs(b.y - 10) < 0.5, `holds its height: ${b.y}`)
})

test('a cabin is solid to the walker but for its doorway, and holds them up on its roof', () => {
  const cabin = design('cabin')!
  const placed = cabin.blocks.map((_, i) => i)
  const pose = { x: 10, y: 0, z: 0, q: [0, 0, 0, 1] as [number, number, number, number] }
  assert.equal(cabin.static, true)
  // inside the back wall, and in the open doorway
  assert.ok(buildingDistance(cabin, blocks, placed, pose, { x: 10, y: 0, z: 2 }) < 0)
  assert.ok(buildingDistance(cabin, blocks, placed, pose, { x: 10, y: -1, z: -2 }) > 0.4)
  // just above the roof: half a metre over it
  assert.ok(Math.abs(buildingDistance(cabin, blocks, placed, pose, { x: 10, y: 2, z: 0 }) - 0.5) < 1e-9)
  // nothing placed, nothing solid
  assert.equal(buildingDistance(cabin, blocks, [], pose, { x: 10, y: 0, z: 2 }), Infinity)
})

test('the ore barge lifts its holds half full, a quarter more for each ion kit (V25)', () => {
  const barge = design('barge')!
  assert.equal(barge.blocks.length, 112)
  assert.equal(barge.blocks.filter((b) => b.type === 'cargo').length, 21)
  assert.equal(liftOf(barge), 0.5)
  assert.equal(liftOf(barge, 0.25), 0.75)
  assert.equal(liftOf(barge, 0.5), 1)
  assert.equal(liftOf({}, 0), 1)
  // it still hovers empty on its stock thrusters
  const b = new ShipBody(barge, barge.blocks.map((_, i) => i), { x: 0, y: 20, z: 0, q: [0, 0, 0, 1] }, flat, blocks)
  assert.ok(b.reach().y[1] > 1.62, `up ${b.reach().y[1]}`)
})

test('a full hold weighs: the barge climbs with half a hold, or a full one with two kits (V26)', () => {
  const made = (d: ShipDesign, load: number) => new ShipBody(d, d.blocks.map((_, i) => i), { x: 0, y: 20, z: 0, q: [0, 0, 0, 1], load }, flat, blocks)
  const barge = design('barge')!
  const empty = made(barge, 0)
  const half = made(barge, 63)
  assert.equal(half.mass - empty.mass, 63 * CARGO_KG)
  assert.ok(half.canLift(1.62), 'half a hold, stock')
  const full = made(barge, 126)
  assert.ok(!full.canLift(1.62), 'a full hold, stock')
  full.thrustScale = 1.5 // two ion kits
  assert.ok(full.canLift(1.62), 'a full hold, two kits')
  // the other ships climb full off the moon, and the hauler off the planet with air
  assert.ok(made(design('freighter')!, 66).canLift(1.62))
  assert.ok(made(design('hauler')!, 36).canLift(2.27))
  assert.ok(made(design('prospector')!, 6).canLift(2.27))
  // loading while it stands changes its weight
  empty.setLoad(126)
  assert.equal(empty.mass, full.mass)
})
