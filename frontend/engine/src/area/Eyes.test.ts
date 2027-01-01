import assert from 'node:assert/strict'
import { test } from 'node:test'
import * as THREE from 'three/webgpu'
import { OrbitCamera } from '../camera/OrbitCamera.ts'
import { Keys } from '../input/Keys.ts'
import { Eyes, EYES } from './Eyes.ts'

const input = (o: object) => ({ takeMouse: () => ({ dx: 0, dy: 0 }), takeWheel: () => 0, locked: true, isDown: () => false, isButtonDown: () => false, ...o }) as never
const keys = new Keys({}, ['play', 'eyes'])
const near = (a: number, b: number, by = 1e-6) => assert.ok(Math.abs(a - b) < by, `${a} is not ${b}`)

test('the eyes look the way the camera from above looked', () => {
  const orbit = new OrbitCamera()
  orbit.yaw = 0.7
  orbit.apply()
  const from = orbit.camera.getWorldDirection(new THREE.Vector3())
  const eyes = new Eyes()
  eyes.open(orbit.camera, orbit.yaw)
  eyes.place(orbit.camera, { x: 3, y: 1, z: 4 }, 0.05, 0, 0)
  orbit.camera.updateMatrixWorld()
  const now = orbit.camera.getWorldDirection(new THREE.Vector3())
  near(Math.atan2(now.x, now.z), Math.atan2(from.x, from.z))
  near(orbit.camera.position.y, 1 + EYES)
  eyes.close(orbit.camera)
  assert.equal(orbit.camera.fov, 45)
  assert.equal(orbit.camera.near, 0.5)
})

test('the mouse to the right turns right, and never over backwards', () => {
  const eyes = new Eyes()
  eyes.look(0.05, input({ takeMouse: () => ({ dx: 100, dy: -9000 }) }), keys)
  assert.ok(eyes.ahead.x > 0) // from north toward east
  assert.ok(eyes.pitch > 1 && eyes.pitch < Math.PI / 2)
})

test('where the mouse cannot be caught, a drag turns', () => {
  const eyes = new Eyes()
  const at = { locked: false, pointerX: 10, pointerY: 0, isButtonDown: (n: number) => n === 0 }
  eyes.look(0.05, input(at), keys)
  assert.equal(eyes.yaw, 0)
  eyes.look(0.05, input({ ...at, pointerX: 60 }), keys)
  assert.ok(eyes.yaw < 0)
  const was = eyes.yaw
  eyes.look(0.05, input({ ...at, pointerX: 160 }), keys, false) // something is being read
  assert.equal(eyes.yaw, was)
})

test('it turns toward a way by itself, but not against the player', () => {
  const eyes = new Eyes()
  for (let i = 0; i < 60; i++) eyes.toward(1, 0, 0.05)
  near(eyes.aside(1, 0), 0, 0.01)
  eyes.look(0.05, input({ takeMouse: () => ({ dx: 50, dy: 0 }) }), keys)
  const was = eyes.yaw
  eyes.toward(-1, 0, 0.05)
  assert.equal(eyes.yaw, was)
})

test('aside is more to the right', () => {
  const eyes = new Eyes()
  near(eyes.aside(0, -1), 0)
  near(eyes.aside(1, 0), Math.PI / 2)
  near(eyes.aside(-1, 0), -Math.PI / 2)
})
