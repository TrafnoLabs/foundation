import assert from 'node:assert/strict'
import { test } from 'node:test'
import { colorsOf, dateIn, eventsOn, noticesOf, tasksOn, trouble, waiting, whenOf, type MyDay, type TenantDay } from './day.ts'

const tenant = (id: string, over: Partial<TenantDay> = {}): TenantDay => ({
  id, name: `T${id}`, calendar: 'ready', events: [], tasks: 'ready', due: [], notices: 'ready', notifications: [], ...over,
})
const event = (id: string, start: string, end: string, on: string[], allDay = false) => ({ id, title: id, start, end, on, allDay })
const today = '2026-12-29'
const tomorrow = '2026-12-30'
const day = (...tenants: TenantDay[]): MyDay => ({ today, tomorrow, tenants })

test('events of every tenant are in one order', () => {
  const d = day(
    tenant('1', { events: [event('b', '2026-12-29T15:00:00Z', '2026-12-29T16:00:00Z', [today]), event('t', '2026-12-30T15:00:00Z', '2026-12-30T16:00:00Z', [tomorrow])] }),
    tenant('2', { events: [event('a', '2026-12-29T14:00:00Z', '2026-12-29T18:00:00Z', [today]), event('whole', '2026-12-29T00:00:00Z', '2026-12-31T00:00:00Z', [today, tomorrow], true)] }),
  )
  assert.deepEqual(eventsOn(d, today).map((e) => e.key), ['2/whole', '2/a', '1/b'])
  assert.deepEqual(eventsOn(d, tomorrow).map((e) => e.key), ['2/whole', '1/t'])
})

test('what is overdue is under today, first', () => {
  const t = (id: string, due: string) => ({ id, title: id, due, link: '' })
  const d = day(tenant('1', { due: [t('now', today), t('next', tomorrow)] }), tenant('2', { due: [t('late', '2026-12-01')] }))
  assert.deepEqual(tasksOn(d, today).map((x) => x.id), ['late', 'now'])
  assert.deepEqual(tasksOn(d, tomorrow).map((x) => x.id), ['next'])
})

test('notifications are newest first, whoever sent them', () => {
  const n = (id: string, created: string) => ({ id, title: id, created })
  const d = day(tenant('1', { notifications: [n('new', '2026-12-29T10:00:00Z'), n('old', '2026-12-01T10:00:00Z')] }), tenant('2', { notifications: [n('mid', '2026-12-20T10:00:00Z')] }))
  assert.deepEqual(noticesOf(d).map((x) => x.id), ['new', 'mid', 'old'])
})

test('a tenant keeps its colour whatever the order, and two differ', () => {
  const a = colorsOf([{ id: '10' }, { id: '9' }])
  const b = colorsOf([{ id: '9' }, { id: '10' }, { id: '700' }])
  assert.equal(a.get('9'), b.get('9'))
  assert.equal(a.get('10'), b.get('10'))
  assert.notEqual(a.get('9'), a.get('10'))
})

test('what does not answer is said', () => {
  assert.equal(trouble(tenant('1')), undefined)
  assert.equal(trouble(tenant('1', { calendar: 'none' })), undefined)
  assert.equal(trouble(tenant('1', { calendar: 'silent', tasks: 'silent', notices: 'silent' })), 'does not answer')
  assert.equal(trouble(tenant('1', { tasks: 'silent' })), 'does not give its tasks')
  assert.match(trouble(tenant('1', { asks: true })) ?? '', /two-factor/)
  assert.equal(waiting(day(tenant('1', { tasks: 'waiting' }))), true)
  assert.equal(waiting(day(tenant('1', { asks: true, tasks: 'waiting' }))), false)
})

test('when an event is, on each day it is on', () => {
  const zone = 'America/Chicago'
  const text = (start: string, end: string, date: string) => whenOf({ start, end }, date, zone, 'en-US').replace(/\u202f/g, ' ')
  assert.equal(text('2026-12-29T15:00:00Z', '2026-12-29T16:30:00Z', today), '9:00 AM – 10:30 AM')
  assert.equal(text('2026-12-30T04:00:00Z', '2026-12-30T08:00:00Z', today), 'from 10:00 PM')
  assert.equal(text('2026-12-30T04:00:00Z', '2026-12-30T08:00:00Z', tomorrow), 'until 2:00 AM')
  assert.equal(text('2026-12-30T04:00:00Z', '2026-12-30T06:00:00Z', today), '10:00 PM – 12:00 AM') // midnight is still that day
  assert.equal(text('2026-12-28T04:00:00Z', '2026-12-31T08:00:00Z', today), 'All day')
  assert.equal(dateIn(new Date('2026-12-30T04:00:00Z'), zone), today)
})
