import { test } from 'node:test'
import assert from 'node:assert/strict'
import { addDays, away, awayProblem, awayRange, behind, custom, dnd, localLine, localToInstant, neighbour, nextWorkStart, until, weekday, withDay, zoneCity } from './status.ts'

const tokyo = 'Asia/Tokyo'
const chicago = 'America/Chicago'
const berlin = 'Europe/Berlin'

test('local times become instants in their zone, across daylight saving', () => {
  assert.equal(localToInstant('2026-12-21', '09:00', tokyo), '2026-12-21T00:00:00Z')
  assert.equal(localToInstant('2026-12-21', '09:00', chicago), '2026-12-21T15:00:00Z')
  assert.equal(localToInstant('2026-07-01', '09:00', chicago), '2026-07-01T14:00:00Z')
  assert.equal(localToInstant('2026-12-21', '24:00', berlin), '2026-12-21T23:00:00Z')
  // 2:30 AM does not exist in Chicago on 2027-03-14: moved forward by the gap
  assert.equal(localToInstant('2027-03-14', '02:30', chicago), '2027-03-14T08:30:00Z')
  // 1:30 AM happens twice on 2026-11-01: the earlier, still CDT
  assert.equal(localToInstant('2026-11-01', '01:30', chicago), '2026-11-01T06:30:00Z')
})

test('dates and weekdays', () => {
  assert.equal(addDays('2026-12-31', 1), '2027-01-01')
  assert.equal(weekday('2026-12-07'), 'mon')
  assert.equal(weekday('2026-12-13'), 'sun')
})

test("a day's working hours copied to the day beside it", () => {
  assert.equal(neighbour('mon', 1), 'tue')
  assert.equal(neighbour('sun', -1), 'sat')
  assert.equal(neighbour('mon', -1), undefined)
  assert.equal(neighbour('sun', 1), undefined)
  const split = [{ start: '09:00', end: '12:00' }, { start: '13:00', end: '24:00' }]
  const week = { mon: split, tue: [{ start: '10:00', end: '11:00' }] }
  const copied = withDay(week, 'tue', week.mon)
  assert.deepEqual(copied, { mon: split, tue: split })
  assert.deepEqual(week.tue, [{ start: '10:00', end: '11:00' }]) // the week given is unchanged
  // copying a day off makes the other day off: left out, not empty
  assert.deepEqual(withDay(week, 'tue', []), { mon: split })
})

test('an away period set in Tokyo for whole days runs midnight to midnight there', () => {
  const a = away({ from: '2026-12-22', to: '2027-01-02', allDay: true, message: ' Back on the 3rd ', cover: '7' }, tokyo)
  assert.deepEqual(a, { start: '2026-12-21T15:00:00Z', end: '2027-01-02T15:00:00Z', allDay: true, message: 'Back on the 3rd', cover: '7' })
  // the same days set in Chicago
  const c = away({ from: '2026-12-22', to: '2027-01-02', allDay: true }, chicago)
  assert.equal(c.start, '2026-12-22T06:00:00Z')
  assert.equal(c.end, '2027-01-03T06:00:00Z')
  // with times
  const t = away({ from: '2026-12-22', to: '2026-12-22', allDay: false, fromTime: '13:00', toTime: '17:30' }, berlin)
  assert.equal(t.start, '2026-12-22T12:00:00Z')
  assert.equal(t.end, '2026-12-22T16:30:00Z')
  assert.equal(awayProblem({ from: '2026-12-22', to: '2026-12-22', allDay: false, fromTime: '17:00', toTime: '09:00' }, berlin), 'The end must be after the start')
  assert.equal(awayProblem({ from: '2026-12-22', to: '2026-12-21', allDay: true }, berlin), 'The end must be after the start')
  assert.equal(awayProblem({ from: '2026-12-22', to: '2026-12-22', allDay: true }, berlin), '')
  assert.equal(awayProblem({ from: '', to: '2026-12-21', allDay: true }, berlin), 'Give the first and last days')
})

test('do not disturb and statuses end when chosen, in the person zone', () => {
  // Friday 2026-12-11 16:00 in Chicago
  const now = Date.parse('2026-12-11T22:00:00Z')
  assert.deepEqual(dnd('1h', now, chicago), { kind: 'dnd', until: '2026-12-11T23:00:00Z' })
  assert.equal(until('today', now, chicago), '2026-12-12T06:00:00Z')
  // tomorrow is the next working day's start: Monday 9:00 in Chicago
  const week = { mon: [{ start: '09:00', end: '17:00' }], tue: [{ start: '09:00', end: '17:00' }] }
  assert.equal(until('tomorrow', now, chicago, week), '2026-12-14T15:00:00Z')
  // with no hours, tomorrow at 9:00
  assert.equal(until('tomorrow', now, chicago), '2026-12-12T15:00:00Z')
  // this week ends at the midnight before Monday
  assert.equal(until('week', now, chicago), '2026-12-14T06:00:00Z')
  assert.equal(until('never', now, chicago), '')
  assert.deepEqual(custom({ emoji: '🍜', text: ' Lunch ', lasts: '30m' }, now, chicago), { kind: 'custom', emoji: '🍜', text: 'Lunch', until: '2026-12-11T22:30:00Z' })
  // Tokyo is already Saturday: tomorrow is Monday there
  assert.equal(nextWorkStart(now, tokyo, week), '2026-12-14T00:00:00Z')
})

test('how far another zone is from the viewer', () => {
  const at = Date.parse('2026-12-11T12:00:00Z')
  assert.equal(behind(chicago, berlin, at), '7 hours behind you')
  assert.equal(behind(berlin, chicago, at), '7 hours ahead of you')
  assert.equal(behind('Asia/Kolkata', berlin, at), '4½ hours ahead of you')
  assert.equal(behind(berlin, berlin, at), 'same time as you')
  // across Chicago's spring change, Berlin's not yet: 6 hours for two weeks
  assert.equal(behind(chicago, berlin, Date.parse('2027-03-20T12:00:00Z')), '6 hours behind you')
})

test('a card names the local time and zone', () => {
  const at = Date.parse('2026-12-01T22:32:00Z')
  assert.equal(localLine(chicago, at, 'en-US'), '4:32 PM in Chicago (CST)')
  assert.equal(localLine(tokyo, at, 'en-US'), '7:32 AM in Tokyo (UTC+9)')
  assert.equal(zoneCity('America/Argentina/Buenos_Aires'), 'Buenos Aires')
  assert.equal(localLine(chicago, at, 'en-GB'), '16:32 in Chicago (UTC−6)')
  // the short name follows daylight saving
  assert.equal(localLine(chicago, Date.parse('2026-07-01T21:32:00Z'), 'en-US'), '4:32 PM in Chicago (CDT)')
})

test('a card shows an away period: whole days in their zone, times in the viewer', () => {
  const days = away({ from: '2026-12-20', to: '2027-01-02', allDay: true }, tokyo)
  assert.equal(awayRange(days, tokyo, chicago, 'en-US'), 'Dec 20 – Jan 2')
  const one = away({ from: '2026-12-21', to: '2026-12-21', allDay: true }, tokyo)
  assert.equal(awayRange(one, tokyo, chicago, 'en-US'), 'Dec 21')
  const hours = away({ from: '2026-12-21', to: '2026-12-21', allDay: false, fromTime: '09:00', toTime: '12:00' }, berlin)
  assert.equal(awayRange(hours, berlin, chicago, 'en-US'), 'Dec 21, 2:00 AM – 5:00 AM')
})
