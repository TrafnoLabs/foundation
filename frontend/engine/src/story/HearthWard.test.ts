import assert from 'node:assert/strict'
import { test } from 'node:test'
import { bankSageSpot, wardLacks } from './HearthWard.ts'
import { at, pack, story } from './Package.fixture.ts'

test('a ward wants five stones and a sage (S24)', () => {
  assert.equal(wardLacks({ sage: 1 }), 'stones')
  assert.equal(wardLacks({ riverstones: 1 }), 'sage')
  assert.equal(wardLacks({ riverstones: 1, sage: 1 }), null)
  assert.deepEqual(bankSageSpot({ x: 10, z: 4 }), { x: 12.2, z: 4.6 })
})

test('the wards are laid one after another: the door, the hearths, the well once looked into', () => {
  const next = (done: string) => story.nextWard(at(done))?.id ?? null
  assert.equal(next(''), null)
  assert.equal(next('truedream'), 'ward')
  assert.equal(next('truedream ward'), null)
  assert.equal(next('truedream ward tried'), 'hearthward')
  assert.equal(next('truedream ward tried hearthward'), 'farmward')
  assert.equal(next('truedream ward tried hearthward farmward'), null)
  assert.equal(next('truedream ward tried hearthward farmward well'), 'wellward')
  assert.equal(next('truedream ward tried hearthward farmward well wellward'), null)
})

test("each has stones of its own, and an empty house's hearth is not a home's", () => {
  const wards = Object.values(pack.wards)
  assert.equal(new Set(wards.map((w) => w.stones)).size, wards.length)
  assert.equal(story.warded('hearth', { hearthward: true }), true)
  assert.equal(story.warded('home', { hearthward: true }), false)
  assert.equal(story.warded('home', { farmward: true }), true)
})
