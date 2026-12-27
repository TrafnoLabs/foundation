import assert from 'node:assert/strict'
import { test } from 'node:test'
import { available, Fishing, grazerDir, herdOf } from './Wildlife.ts'
import { about } from '../story/World.fixture.ts'

const herd = about.herd!
const { radius } = about.planet!

test('a seed gives the same herd, and each grazer roams near its home', () => {
  const a = herdOf(7, herd)
  assert.equal(a.length, herd.groups * herd.each)
  assert.deepEqual(a, herdOf(7, herd))
  assert.notDeepEqual(a[0].home, herdOf(8, herd)[0].home)
  for (const g of a) {
    for (const t of [0, 13, 600]) {
      const d = grazerDir(g, t, radius)
      assert.ok(Math.abs(Math.hypot(d.x, d.y, d.z) - 1) < 1e-9)
      const metres = Math.acos(Math.min(1, d.x * g.home.x + d.y * g.home.y + d.z * g.home.z)) * radius
      assert.ok(metres <= g.roam + 0.01, `${g.id} ${metres}`)
    }
  }
  assert.ok(available(undefined, 0, herd) && !available(1000, 1000 + herd.back * 1000 - 1, herd) && available(1000, 1000 + herd.back * 1000, herd))
})

test('a fish bites after a wait and is caught only if struck in the window', () => {
  const f = new Fishing(3)
  f.cast()
  let ev = null
  let t = 0
  while (!ev && t < 10) {
    ev = f.step(0.1)
    t += 0.1
  }
  assert.equal(ev, 'bite')
  assert.ok(t >= 3)
  assert.equal(f.strike(), 'caught')
  f.cast()
  assert.equal(f.strike(), 'missed')
  f.cast()
  for (let i = 0; i < 200 && f.state !== 'idle'; i++) ev = f.step(0.1)
  assert.equal(ev, 'escaped')
})
