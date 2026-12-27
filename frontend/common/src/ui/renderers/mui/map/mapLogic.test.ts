// node --test src/**/*.test.ts (yarn test in frontend/common)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { clampView, drawn, fileName, kept, kmText, onMap, placesOf, scaleFor, thin, whole, withPicture, zoomed, type Point } from './mapLogic.ts'

const drag = (n: number, step: number): Point[] => Array.from({ length: n }, (_, i) => [0.1 + i * step, 0.2])

test('a gesture is small however slowly it was made, and ends where it ended', () => {
  const points = drag(1000, 0.0005)
  const t = thin(points, 0.01)
  assert.ok(t.length < 60, String(t.length))
  assert.deepEqual(t[0], points[0])
  assert.deepEqual(t[t.length - 1], points[999])
  assert.ok(thin(drag(5000, 0.0001), 0.00001).length <= 600)
  assert.deepEqual(thin([[0.5, 0.5]], 0.1), [[0.5, 0.5]])
})

test('each tool makes its edit', () => {
  assert.equal(drawn('sea', [[0.5, 0.5]], 0.04, '')!.kind, 'brush')
  assert.equal(drawn('road', [[0.5, 0.5], [0.5, 0.5]], 0.04, ''), undefined, 'a dot is no road')
  const river = drawn('river', drag(20, 0.01), 0.04, ' Tam ')!
  assert.deepEqual([river.kind, river.line, river.name], ['line', 'river', 'Tam'])
  assert.equal('name' in drawn('road', drag(20, 0.01), 0.04, ' ')!, false)
  assert.equal(drawn('region', [[0.5, 0.5]], 0.04, ' '), undefined, 'a region needs a name')
  assert.deepEqual(drawn('region', [[0.5, 0.5]], 0.04, 'The Marches'), { kind: 'region', name: 'The Marches', at: [0.5, 0.5] })
  assert.equal(drawn('move', drag(3, 0.1), 0.04, ''), undefined)
})

test('a part to keep is drawn from its middle, and a press takes it away', () => {
  const one = kept([], [0.5, 0.5], [0.5, 0.6])
  assert.deepEqual(one, [{ at: [0.5, 0.5], radius: 0.1 }])
  assert.deepEqual(kept(one, [0.52, 0.5], [0.52, 0.5]), [])
  assert.deepEqual(kept(one, [0.9, 0.5], [0.9, 0.5]), one)
})

test('a line somebody knows the length of sets the scale', () => {
  assert.equal(scaleFor([[0.2, 0.2], [0.45, 0.2]], 100), 400)
  assert.equal(scaleFor([[0.2, 0.2], [0.2, 0.2]], 100), undefined)
  assert.equal(scaleFor([[0.2, 0.2], [0.4, 0.2]], 0), undefined)
  assert.deepEqual([kmText(0.4), kmText(3.25), kmText(1234)], ['400 m', '3.3 km', '1,234 km'])
})

test('points and the view stay on the map', () => {
  assert.deepEqual(onMap([1.2, -1], 0.75), [1, 0])
  assert.deepEqual(clampView({ zoom: 0.2, x: 3, y: 3 }, 0.75), whole)
  const v = zoomed(whole, 2, [0.5, 0.25], 0.75)
  assert.deepEqual(v, { zoom: 2, x: 0.5, y: 0.25 }, 'what is under the pointer stays there')
  assert.deepEqual(zoomed(v, 0.5, [0.5, 0.25], 0.75), whole)
})

test('what the server sends is made safe to draw', () => {
  assert.equal(placesOf([{ id: 'a', at: [0.1, 0.2] }, { id: 'b' }, null, { at: [0, 0] }]).length, 1)
  assert.equal(placesOf(undefined).length, 0)
  assert.equal(withPicture('<image href="/api/v1/a?b=1&amp;c"/>', '/api/v1/a?b=1&c', 'data:x'), '<image href="data:x"/>')
  assert.equal(fileName('Salt: a "map"', 'svg'), 'Salt a map.svg')
})
