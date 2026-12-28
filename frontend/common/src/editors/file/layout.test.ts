import assert from 'node:assert/strict'
import { test } from 'node:test'
import { anchorOf, GAP, layoutOf, nextZoom, pageRead, pagesNear, topOf, wordsOf } from './layout.ts'

const letters = (n: number) => Array.from({ length: n }, () => [612, 792] as const)

test('a usual page fits the width, and none is wider', () => {
  const l = layoutOf([[612, 792], [1224, 792], [612, 792], [306, 396]], 600, 1)
  assert.deepEqual(l.pages.map((p) => p.width), [600, 600, 600, 300])
  assert.equal(l.width, 600)
  assert.equal(l.pages[1].top, GAP + l.pages[0].height + GAP)
  assert.equal(Math.round(l.pages[1].height), 388)
  assert.deepEqual(layoutOf([], 600, 1), { pages: [], width: 0, height: GAP })
})

test('a long file has only the pages near the screen drawn', () => {
  const l = layoutOf(letters(352), 800, 1)
  for (const top of [0, 1000, 150_000, l.height - 900]) {
    const [from, to] = pagesNear(l, top, 900)
    assert.ok(to - from <= 4, `${from} to ${to}`)
    assert.ok(l.pages[from].top <= Math.max(top, GAP) && l.pages[to].top + l.pages[to].height >= Math.min(top + 900, l.height - GAP))
  }
  assert.equal(pageRead(l, 0, 900), 1)
  assert.equal(pageRead(l, l.pages[13].top, 900), 14)
  assert.equal(pageRead(l, l.height, 900), 352)
})

test('zooming keeps the place', () => {
  const a = layoutOf(letters(20), 800, 1)
  const b = layoutOf(letters(20), 800, 2)
  const top = a.pages[7].top + a.pages[7].height / 4
  const anchor = anchorOf(a, top)
  assert.equal(anchor.page, 7)
  assert.ok(Math.abs(topOf(b, anchor) - (b.pages[7].top + b.pages[7].height / 4)) < 0.01)
  assert.equal(topOf(layoutOf([], 1, 1), anchor), 0)
  assert.equal(nextZoom(1, true), 1.25)
  assert.equal(nextZoom(1, false), 0.75)
  assert.equal(nextZoom(4, true), 4)
})

test('the words of a line', () => {
  assert.deepEqual(wordsOf({ text: '𝒂 rent of €4', words: [[0, 1, 2, 3, 4], [2, 5, 2, 9, 4], [10, 11, 2, 13, 4], [99, 0, 0, 0, 0]] }), [
    { text: '𝒂', box: [1, 2, 3, 4] },
    { text: 'rent', box: [5, 2, 9, 4] },
    { text: '€4', box: [11, 2, 13, 4] },
  ])
})
