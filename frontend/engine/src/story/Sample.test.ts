import assert from 'node:assert/strict'
import { test } from 'node:test'
import { at, pack as whole, packed } from './Package.fixture.ts'
import { Story } from './Package.ts'

const pack = packed('sample')
const sample = new Story(pack)
const until = (step: string) => sample.steps.slice(0, sample.steps.findIndex((s) => s.id === step)).map((s) => s.id).join(' ')

test('the sample is played from its first step to its last, each opening the next', () => {
  const done: Record<string, boolean> = {}
  let items: Record<string, number> = {}
  for (const { id } of sample.steps) {
    assert.equal(sample.next(done), id)
    assert.ok(sample.ready(id, { ...at(''), done, items }), id)
    items = sample.held(id, items)
    done[id] = true
  }
  assert.equal(sample.next(done), null)
})

test('a mechanic can be used from its step on, and one left out never', () => {
  assert.ok(!sample.open('herbal', {}) && sample.open('herbal', { morning: true }))
  assert.ok(!sample.open('cook', { morning: true }) && sample.open('cook', { forage: true }))
  for (const what of ['body', 'stillness', 'almanac', 'notes'] as const) assert.ok(!sample.open(what, at(until('wheel')).done), what)
  assert.ok(!sample.rested({}) && sample.rested({ rest: true }))
  assert.ok(new Story({ ...pack, play: {} }).rested({}))
})

test('a dream comes asleep once its step can be reached, and what mends is known', () => {
  assert.equal(sample.asleep(at(until('cook'))), null)
  assert.equal(sample.asleep(at(until('dream')))?.step, 'dream')
  assert.deepEqual(sample.mending({ scratch: 1, mint: 2 }), ['scratch'])
  assert.deepEqual(sample.mending({ scratch: 0 }), [])
  assert.deepEqual(sample.herbal(at('')).map((h) => h.id), ['mint', 'sorrel'])
})

test('a night can be waited for until it is held, one held here only in a blessed place', () => {
  const night = { title: '', hour: 22, far: '', come: '', lost: '' }
  const story = new Story({ ...pack, nights: { here: { ...night, id: 'here', holds: 'fortune', here: true }, away: { ...night, id: 'away', step: 'forage', holds: 'cook' } } })
  const now = (done: string, blessed = false) => story.nightNow(at(done), blessed)?.id
  assert.equal(now(until('forage')), 'away')
  assert.equal(now(`${until('forage')} forage`), 'away')
  assert.equal(now(until('dream')), undefined)
  assert.equal(now(until('fortune')), undefined)
  assert.equal(now(until('fortune'), true), 'here')
  assert.equal(now(until('wheel'), true), undefined)
})

test('the sample shares no words with the built-in story', () => {
  const said = (p: typeof pack) => Object.values(p.steps).map((s) => s.says).filter(Boolean)
  assert.ok(said(pack).every((s) => !said(whole).includes(s)))
})
