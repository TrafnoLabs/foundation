import assert from 'node:assert/strict'
import { test } from 'node:test'
import { about } from '../story/World.fixture.ts'
import { globeOf } from '../voxel/Bodies.ts'
import { canJump, jumpTarget } from './Jump.ts'

const planet = globeOf(about.planet)!
const jump = about.jump!

test('a jump goes to the other body, over its top (V27)', () => {
  const out = jumpTarget({ x: 0, y: 130, z: 0 }, 100, planet, jump)
  assert.equal(out.to, 'planet')
  assert.equal(out.at.y, planet.radius + jump.height)
  assert.ok(Math.abs(out.at.x - planet.x) < 10)
  const back = jumpTarget(out.at, 100, planet, jump)
  assert.equal(back.to, 'moon')
  assert.equal(back.at.y, 100 + jump.height)
})

test('a jump needs a drive and half a battery (V27)', () => {
  assert.equal(canJump({}, 1, jump).ok, false)
  assert.equal(canJump({ jump: true }, 0.4, jump).ok, false)
  assert.deepEqual(canJump({ jump: true }, 0.5, jump), { ok: true })
  assert.equal(canJump({ jump: true }, 1, undefined).ok, false)
})
