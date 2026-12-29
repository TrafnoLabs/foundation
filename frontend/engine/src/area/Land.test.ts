import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { fitted, LandGround, shape, type Land, type Stroke } from './Land.ts'

// The same numbers as the server's (backend/features/game/ground)
const t = JSON.parse(readFileSync(new URL('../../../../backend/features/game/ground/testdata/ground.json', import.meta.url), 'utf8')) as {
  land: Land
  width: number
  depth: number
  cell: number
  level: [number, number, number, number][]
  corners: number[]
  points: [number, number][]
  high: number[]
  walk: boolean[]
  apart: number[]
  strokes: (Stroke & { changed: [number, number, number][] })[]
}
const rects = t.level.map(([x, z, w, d]) => ({ x, z, w, d }))
const g = new LandGround(t.land, t.width, t.depth, t.cell, rects)

test('ground is as high and as walked as the server has it', () => {
  const corners: number[] = []
  for (let z = 0; z <= t.depth; z++) for (let x = 0; x <= t.width; x++) corners.push(g.corner(x, z))
  assert.deepEqual(corners, t.corners)
  assert.deepEqual(t.points.map(([x, z]) => g.at(x, z)), t.high)
  assert.deepEqual(t.points.map(([x, z]) => g.walk(x, z)), t.walk)
  assert.deepEqual(g.apart(t.points.map(([x, z]) => ({ x, z }))), t.apart)
})

test('strokes shape the land as the server does, whole or dab by dab', () => {
  let was = fitted(t.land, t.width, t.depth)
  for (const { changed, ...s } of t.strokes) {
    const now = fitted(was, t.width, t.depth)
    const slow = fitted(was, t.width, t.depth)
    shape(now, s)
    const out: number[][] = []
    now.heights.forEach((row, z) => row.forEach((h, x) => h !== was.heights[z][x] && out.push([x, z, h])))
    assert.deepEqual(out, changed, s.tool)
    let to: number | undefined
    s.at.forEach((_, i) => (to = shape(slow, { ...s, at: s.at.slice(0, i + 1) }, i, to)))
    assert.deepEqual(slow, now, s.tool)
    was = now
  }
})

test('a shape laid on the land covers what it did, on the land', () => {
  const outline: [number, number][] = [
    [12, 21],
    [47, 21],
    [47, 24.5],
    [12, 24.5],
  ]
  const tris = g.drape(outline, 0.05)
  let area = 0
  for (let i = 0; i < tris.length; i += 9) {
    const [ax, , az, bx, , bz, cx, , cz] = tris.slice(i, i + 9)
    const a = ((bz - az) * (cx - ax) - (bx - ax) * (cz - az)) / 2
    assert.ok(a > 0, 'it is seen from above')
    area += a
    // the middle of each lies on the land, for each lies in one of its triangles
    const mid = (k: number) => (tris[i + k] + tris[i + 3 + k] + tris[i + 6 + k]) / 3
    assert.ok(Math.abs(mid(1) - 0.05 - g.at(mid(0), mid(2))) < 1e-6)
  }
  assert.ok(Math.abs(area - 35 * 3.5) < 1e-6, `${area}`)
})

test('a ray meets the ground where it is', () => {
  for (const [x, z] of [
    [33, 41],
    [71, 12],
    [104, 77],
  ]) {
    const y = g.at(x, z)
    const from: [number, number, number] = [x + 8, y + 90, z + 5]
    const at = g.hit(from, [x - from[0], y - from[1], z - from[2]])!
    assert.ok(Math.hypot(at[0] - x, at[1] - y, at[2] - z) < 0.01, `${at}`)
  }
  assert.equal(g.hit([5, 100, 5], [0, 1, 0]), null)
})
