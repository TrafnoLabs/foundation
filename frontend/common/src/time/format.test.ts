import { test } from 'node:test'
import assert from 'node:assert/strict'
import { dayKey, dayLabel, dividers, nearness, offsetMinutes, offsetText, quietText, stampText, stampTitle } from './format.ts'

const chicago = 'America/Chicago'
const berlin = 'Europe/Berlin'
const london = 'Europe/London'

test('dayKey splits at the zone midnight, east and west of UTC', () => {
  // 7 PM in Chicago on Dec 1 is already Dec 2 in UTC and in Berlin
  assert.equal(dayKey('2026-12-02T01:00:00Z', chicago), '2026-12-01')
  assert.equal(dayKey('2026-12-02T01:00:00Z', berlin), '2026-12-02')
  assert.equal(dayKey('2026-12-01T23:30:00Z', berlin), '2026-12-02')
  assert.equal(dayKey('2026-12-01T23:30:00Z', 'Pacific/Auckland'), '2026-12-02')
  assert.equal(dayKey('soon', chicago), '')
})

test('offsets follow daylight saving changes', () => {
  // Chicago moves from CDT to CST on 2026-11-01 at 2 AM local
  assert.equal(offsetMinutes('2026-11-01T06:30:00Z', chicago), -300)
  assert.equal(offsetMinutes('2026-11-01T07:30:00Z', chicago), -360)
  // London moves to BST on 2026-03-29 at 1 AM GMT
  assert.equal(offsetMinutes('2026-03-29T00:30:00Z', london), 0)
  assert.equal(offsetMinutes('2026-03-29T01:30:00Z', london), 60)
  assert.equal(offsetMinutes('2026-12-01T00:00:00Z', 'Asia/Kolkata'), 330)
  assert.equal(offsetText(-360), 'UTC−6')
  assert.equal(offsetText(330), 'UTC+5:30')
  assert.equal(offsetText(0), 'UTC')
})

test('a day across a daylight saving change is still one day', () => {
  // The night Chicago falls back has 25 hours: Nov 1 is Yesterday on Nov 2
  const now = new Date('2026-11-02T15:00:00Z')
  assert.equal(dayLabel('2026-11-01T05:30:00Z', { now, locale: 'en-US', zone: chicago }), 'Yesterday')
  assert.equal(dayLabel('2026-11-02T05:30:00Z', { now, locale: 'en-US', zone: chicago }), 'Yesterday')
  assert.equal(dayLabel('2026-11-02T06:30:00Z', { now, locale: 'en-US', zone: chicago }), 'Today')
})

test('auto reads by how long ago, in the viewer zone', () => {
  const now = new Date('2026-12-01T22:32:00Z') // Tue Dec 1, 4:32 PM in Chicago
  const o = { now, locale: 'en-US', zone: chicago }
  assert.equal(stampText('2026-12-01T22:32:00Z', 'auto', o), '4:32 PM')
  assert.equal(stampText('2026-11-30T22:32:00Z', 'auto', o), 'Yesterday 4:32 PM')
  assert.equal(stampText('2026-11-27T22:32:00Z', 'auto', o), 'Fri 4:32 PM')
  assert.equal(stampText('2026-11-20T22:32:00Z', 'auto', o), 'Nov 20, 4:32 PM')
  assert.equal(stampText('2025-11-28T22:32:00Z', 'auto', o), 'Nov 28, 2025')
  // The same instant is the next day in Berlin
  assert.equal(stampText('2026-12-01T22:32:00Z', 'auto', { now, locale: 'en-GB', zone: berlin }), '23:32')
  assert.equal(stampText('2026-12-01T23:30:00Z', 'auto', { now: new Date('2026-12-02T08:00:00Z'), locale: 'en-GB', zone: berlin }), '00:30')
})

test('12 and 24 hour clocks come from the language', () => {
  const v = '2026-12-01T22:32:00Z'
  assert.equal(stampText(v, 'time', { locale: 'en-US', zone: chicago }), '4:32 PM')
  assert.equal(stampText(v, 'time', { locale: 'de-DE', zone: chicago }), '16:32')
})

test('the tooltip names the zone and its offset', () => {
  assert.equal(stampTitle('2026-12-01T22:32:10Z', { locale: 'en-US', zone: chicago }), 'Tuesday, December 1, 2026 at 4:32:10 PM CST (UTC−6)')
  assert.equal(stampTitle('2026-12-01T22:32:10Z', { locale: 'en-GB', zone: berlin }), 'Tuesday, 1 December 2026 at 23:32:10 CET (UTC+1)')
  assert.match(stampTitle('2026-12-01T22:32:10Z', { locale: 'en-US', zone: 'Asia/Tokyo' }), /\(UTC\+9\)$/)
})

test('day labels', () => {
  const now = new Date('2026-12-01T18:00:00Z') // Tue
  const o = { now, locale: 'en-US', zone: chicago }
  assert.equal(dayLabel('2026-12-01T15:00:00Z', o), 'Today')
  assert.equal(dayLabel('2026-11-30T15:00:00Z', o), 'Yesterday')
  assert.equal(dayLabel('2026-11-28T15:00:00Z', o), 'Saturday')
  assert.equal(dayLabel('2026-11-20T15:00:00Z', o), 'November 20')
  assert.equal(dayLabel('2025-11-28T15:00:00Z', o), 'November 28, 2025')
})

test('dividers mark the first row of each local day', () => {
  const rows = ['2026-12-01T20:00:00Z', '2026-12-02T01:00:00Z', '2026-12-02T15:00:00Z', '', '2026-12-03T15:00:00Z']
  // In Chicago the first two are Dec 1; in Berlin the second is Dec 2
  assert.deepEqual(dividers(rows, chicago), [true, false, true, false, true])
  assert.deepEqual(dividers(rows, berlin), [true, true, false, false, true])
})

test('relative times', () => {
  const now = new Date('2026-12-01T18:00:00Z')
  assert.equal(stampText('2026-12-01T17:55:00Z', 'relative', { now, locale: 'en-US' }), '5 min. ago')
  assert.equal(stampText('2026-12-01T17:59:50Z', 'relative', { now, locale: 'en-US' }), 'Now')
})

test('a value that is only a date is the same day in every zone (forge 099-038)', () => {
  const now = new Date('2026-12-03T15:00:00Z')
  for (const zone of [chicago, 'UTC', 'Asia/Tokyo']) {
    const o = { now, locale: 'en-US', zone }
    assert.equal(dayKey('2026-11-20', zone), '2026-11-20')
    assert.equal(stampText('2026-11-20', 'date', o), 'Nov 20, 2026')
    assert.equal(stampText('2026-11-20', 'dateTime', o), 'Nov 20, 2026')
    assert.equal(stampText('2026-11-20', 'time', o), '')
    assert.equal(stampText('2026-11-20', 'auto', o), 'Nov 20')
    assert.equal(stampText('2025-11-20', 'auto', o), 'Nov 20, 2025')
    assert.equal(stampTitle('2026-11-20', o), 'Friday, November 20, 2026')
    assert.equal(dayLabel('2026-11-20', o), 'November 20')
  }
  // An instant still follows the zone
  assert.equal(stampText('2026-11-20T00:00:00Z', 'date', { now, locale: 'en-US', zone: chicago }), 'Nov 19, 2026')
  assert.equal(stampText('2026-13-45', 'date', { now }), '')
})

test('a date counts days from today in the zone', () => {
  // 9 PM on Dec 2 in Chicago, already Dec 3 in Tokyo
  const now = new Date('2026-12-03T03:00:00Z')
  for (const format of ['auto', 'relative'] as const) {
    assert.equal(stampText('2026-12-02', format, { now, locale: 'en-US', zone: chicago }), 'Today')
    assert.match(stampText('2026-12-02', format, { now, locale: 'en-US', zone: 'Asia/Tokyo' }), /^yesterday$/i)
  }
  assert.equal(dayLabel('2026-12-02', { now, locale: 'en-US', zone: chicago }), 'Today')
})

test('nearness says whether a time is past, within the hour or later', () => {
  const now = new Date('2026-12-03T03:00:00Z')
  assert.equal(nearness('2026-12-03T02:59:59Z', now), 'past')
  assert.equal(nearness('2026-12-03T04:00:00Z', now), 'soon')
  assert.equal(nearness('2026-12-03T04:00:01Z', now), 'later')
  assert.equal(nearness('', now), 'later')
})

test('quietText says how long nothing moved, from the limit on', () => {
  const now = new Date('2027-01-01T12:00:00Z')
  const say = (v: unknown, after?: number) => quietText(v, after, now, 'en-US')
  assert.equal(say('2027-01-01T11:16:00Z', 45), '')
  assert.equal(say('2027-01-01T11:15:00Z', 45), 'Quiet for 45 minutes')
  assert.equal(say('2027-01-01T10:01:00Z', 45), 'Quiet for 1 hour')
  assert.equal(say('2026-12-29T11:00:00Z', 45), 'Quiet for 3 days')
  assert.equal(say('2027-01-01T10:00:00Z'), '')
  assert.equal(say('', 45), '')
})
