import assert from 'node:assert/strict'
import { test } from 'node:test'
import * as THREE from 'three/webgpu'
import { airAt, between, Falling, fogReach, lookOf, usual, within, type Air } from './Air.ts'

const air: Air[] = [
  { title: 'The storm', when: 'done.storm', falls: 'rain', much: 0.9, wind: 10, windFrom: 'southwest' },
  { title: 'Night mist', from: 22, to: 4, sight: 60 },
  { title: 'Morning fog', from: 4, to: 10, sight: 25, sky: '#c9d2d6' },
]

test('the first entry that holds is seen, by the hour and by the story', () => {
  const calm = () => false
  assert.equal(airAt(air, 5, calm), 2)
  assert.equal(airAt(air, 10, calm), -1) // it ends at ten
  assert.equal(airAt(air, 4, calm), 2)
  assert.deepEqual([21.9, 22, 23.9, 0, 3.9].map((h) => airAt(air, h, calm)), [-1, 1, 1, 1, 1]) // over midnight
  assert.equal(airAt(air, 5, (w) => w === 'done.storm'), 0)
  assert.equal(airAt(undefined, 5, calm), -1)
  assert.equal(airAt([], 5, calm), -1)
  assert.ok(within({}, 13))
})

test('without an entry the light is the usual, and what one leaves out is too', () => {
  for (const night of [false, true]) {
    assert.deepEqual(lookOf(undefined, night), usual(night))
    assert.deepEqual(lookOf({ from: 1, to: 2 }, night), usual(night))
    assert.deepEqual(fogReach(usual(night).haze, 60, 100, 300), [100, 300])
  }
})

test('a sky is dark by night', () => {
  const by = (night: boolean) => lookOf({ sky: '#ffffff' }, night).sky.r
  assert.equal(by(false), 1)
  assert.ok(by(true) < 0.2)
})

test('wind blows away from where it comes from', () => {
  assert.deepEqual(lookOf({ wind: 5, windFrom: 'north' }, false).wind.toArray(), [0, 5])
  assert.deepEqual(lookOf({ wind: 5 }, false).wind.toArray(), [5, 0])
  assert.ok(Math.abs(lookOf(air[0], false).wind.length() - 10) < 1e-9)
})

test('half way between two looks', () => {
  const l = between(usual(false), lookOf({ bright: 0, falls: 'snow', much: 1, lies: 1, sight: 50 }, false), 0.5)
  assert.equal(l.bright, 0.5)
  assert.equal(l.snow, 0.5)
  assert.equal(l.lies, 0.5)
  assert.equal(l.haze, 0.01)
})

test('fog is counted from what the camera looks at', () => {
  const [near, far] = fogReach(1 / 25, 60, 400, 1000)
  assert.ok(near > 50 && near < 60) // the player is seen
  assert.equal(far, 85)
})

test('rain falls about the camera, stays when it turns, and stops', () => {
  const f = new Falling()
  const at = new THREE.Vector3(100, 0, 40)
  f.step(0.1, lookOf(air[0], false), at, 40, 1)
  assert.equal(f.count, 1260)
  const mesh = f.group.children[0] as THREE.InstancedMesh
  const p = (i: number) => new THREE.Vector3().setFromMatrixPosition((mesh.getMatrixAt(i, m), m))
  const m = new THREE.Matrix4()
  for (let i = 0; i < mesh.count; i++) {
    const d = p(i).sub(at)
    assert.ok(Math.abs(d.x) <= 28.1 && Math.abs(d.z) <= 28.1 && d.y >= 0 && d.y <= 25.3, `${i} at ${d.toArray()}`)
  }
  // the camera goes on a little: most drops are where they were
  const was = [...Array(200).keys()].map(p)
  f.step(0, lookOf(air[0], false), at.clone().add(new THREE.Vector3(1, 0, 0)), 40, 1)
  assert.ok(was.filter((w, i) => w.distanceTo(p(i)) < 0.01).length > 180)
  f.step(0.1, usual(false), at, 40, 1)
  assert.equal(f.count, 0)
  assert.equal(mesh.visible, false)
})
