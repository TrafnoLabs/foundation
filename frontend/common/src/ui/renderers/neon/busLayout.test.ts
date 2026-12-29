import assert from 'node:assert/strict'
import { test } from 'node:test'
import { along, layoutOf, lengthOf, mapNodes, pulsesFor, type Rect } from './busLayout.ts'

const nodes = mapNodes([
  { id: 'web', side: 'front', rate: 14 }, { id: 'axiom', side: 'top', rate: 90 }, { id: 'postgres', side: 'under', rate: 50 },
  { id: 'monitor', side: 'bottom', rate: 5 }, { id: 'machines', side: 'bottom', rate: 2 }, { id: 'backups', side: 'bottom' }, { id: 'vault', side: 'side', tone: 'error', word: 'Down' },
  { id: 'web' }, null, { label: 'no id' },
])
const links = [{ from: 'web', to: 'axiom', rate: 14 }, { from: 'axiom', to: 'postgres', rate: 50 }, { from: 'axiom', to: 'gone', rate: 1 }]
const overlap = (a: Rect, b: Rect) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h

test('no box covers another or leaves the map, at any width', () => {
  assert.equal(nodes.length, 7)
  for (const [w, compact] of [[1400, false], [900, false], [640, false], [390, true], [300, true]] as [number, boolean][]) {
    const m = layoutOf(w, nodes, links, true, compact)
    const all = [...Object.values(m.boxes), m.hub]
    assert.equal(all.length, 8)
    all.forEach((a, i) => {
      assert.ok(a.x >= 0 && a.x + a.w <= w && a.y >= 0 && a.y + a.h <= m.h, `${w}: box ${i} is out`)
      all.slice(i + 1).forEach((b) => assert.ok(!overlap(a, b), `${w}: boxes overlap`))
    })
  }
})

test('only what is on the bus joins it, and what is down sends nothing', () => {
  const m = layoutOf(1200, nodes, links, true, false)
  assert.deepEqual(m.ways.filter((w) => w.kind === 'bus').map((w) => w.from), ['axiom', 'monitor', 'machines', 'backups'])
  assert.deepEqual(m.ways.filter((w) => w.kind === 'direct').map((w) => `${w.from}>${w.to}`), ['web>axiom', 'axiom>postgres'])
  assert.ok(m.rail)
  assert.ok(layoutOf(1200, nodes, links, false, false).ways.filter((w) => w.kind === 'bus').every((w) => !w.live))
  const ill = nodes.map((n) => (n.id === 'axiom' ? { ...n, tone: 'error' } : n))
  assert.ok(layoutOf(1200, ill, links, true, false).ways.filter((w) => [w.from, w.to].includes('axiom')).every((w) => !w.live))
})

test('a pulse goes from one end of its way to the other', () => {
  const way = layoutOf(1200, nodes, links, true, false).ways.find((w) => w.from === 'machines')!
  assert.deepEqual(along(way.at, 0), way.at[0])
  assert.deepEqual(along(way.at, lengthOf(way.at)), way.at[way.at.length - 1])
})

test('more messages are more pulses, and never a blur', () => {
  assert.equal(pulsesFor(0), 0)
  assert.ok(pulsesFor(1) < pulsesFor(10) && pulsesFor(10) < pulsesFor(100))
  assert.equal(pulsesFor(1e9), 6)
})

test('on a phone the boxes are taller when a part has a second line', () => {
  const tall = layoutOf(340, mapNodes([{ id: 'axiom', side: 'top' }, { id: 'postgres', side: 'under', more: '2 ms average response' }]), [], true, true)
  const plain = layoutOf(340, mapNodes([{ id: 'axiom', side: 'top' }, { id: 'postgres', side: 'under' }]), [], true, true)
  assert.equal(tall.boxes.postgres.h - plain.boxes.postgres.h, 10)
  assert.ok(tall.boxes.postgres.y >= tall.boxes.axiom.y + tall.boxes.axiom.h)
})
