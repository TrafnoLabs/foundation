// Setting a status and an away message (forge 26l-3a): the arguments of
// people.status.set and people.away.add, worked out in the person's own
// zone. Pure, so `yarn test` checks them across zones (status.test.ts).

import { dayKey, offsetMinutes } from '../time/format.ts'

// A day's working spans, as peopleProfile.workingHours keeps them
export interface Span {
  start: string
  end: string
}
export type WorkingHours = Partial<Record<Day, Span[]>>
export type Day = 'mon' | 'tue' | 'wed' | 'thu' | 'fri' | 'sat' | 'sun'
export const days: Day[] = ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun']
export const dayNames: Record<Day, string> = { mon: 'Monday', tue: 'Tuesday', wed: 'Wednesday', thu: 'Thursday', fri: 'Friday', sat: 'Saturday', sun: 'Sunday' }

// neighbour is the day before (-1) or after (1) a day in the week as listed,
// Monday to Sunday; none before Monday or after Sunday
export function neighbour(day: Day, step: -1 | 1): Day | undefined {
  return days[days.indexOf(day) + step]
}

// withDay is the week with one day's spans replaced; a day off is left out
export function withDay(hours: WorkingHours, day: Day, spans: Span[]): WorkingHours {
  const next = { ...hours }
  if (spans.length) next[day] = spans.map((s) => ({ ...s }))
  else delete next[day]
  return next
}

// instant is an RFC 3339 instant in UTC without milliseconds
export function instant(ms: number): string {
  return new Date(ms).toISOString().replace(/\.\d{3}Z$/, 'Z')
}

// localToInstant is the instant a local date (YYYY-MM-DD) and time (HH:MM,
// 24:00 the midnight after) mean in zone. A time the spring gap skips
// moves forward by the gap; one the autumn overlap repeats is the earlier,
// as the server's calendar does.
export function localToInstant(date: string, time: string, zone: string): string {
  const [y, m, d] = date.split('-').map(Number)
  const [h, min] = time.split(':').map(Number)
  const guess = Date.UTC(y, m - 1, d, h, min)
  const before = offsetMinutes(new Date(guess - 86_400_000), zone)
  const after = offsetMinutes(new Date(guess + 86_400_000), zone)
  // the earlier offset first: in an overlap it is the earlier instant
  for (const off of [Math.max(before, after), Math.min(before, after)]) {
    const t = guess - off * 60_000
    if (offsetMinutes(new Date(t), zone) === off) return instant(t)
  }
  // in the gap: the local time does not exist; move forward by the gap
  return instant(guess - Math.min(before, after) * 60_000)
}

// addDays is the date n days after date (YYYY-MM-DD)
export function addDays(date: string, n: number): string {
  const [y, m, d] = date.split('-').map(Number)
  return new Date(Date.UTC(y, m - 1, d + n)).toISOString().slice(0, 10)
}

// weekday is a date's day of the week
export function weekday(date: string): Day {
  const [y, m, d] = date.split('-').map(Number)
  return days[(new Date(Date.UTC(y, m - 1, d)).getUTCDay() + 6) % 7]
}

// nextWorkStart is when the person's next working span starts after now
// (within a week), else the next 9:00 AM
export function nextWorkStart(now: number, zone: string, hours?: WorkingHours): string {
  const today = dayKey(new Date(now), zone)
  for (let i = 0; i <= 7; i++) {
    const date = addDays(today, i)
    for (const span of hours?.[weekday(date)] ?? []) {
      const at = localToInstant(date, span.start, zone)
      if (Date.parse(at) > now) return at
    }
  }
  const nine = localToInstant(today, '09:00', zone)
  return Date.parse(nine) > now ? nine : localToInstant(addDays(today, 1), '09:00', zone)
}

// How long a do-not-disturb or a status lasts
export type Lasts = 'never' | '30m' | '1h' | '2h' | '4h' | 'today' | 'tomorrow' | 'week'

export const lastsLabels: Record<Lasts, string> = {
  never: "Don't clear",
  '30m': '30 minutes',
  '1h': '1 hour',
  '2h': '2 hours',
  '4h': '4 hours',
  today: 'Today',
  tomorrow: 'Until tomorrow',
  week: 'This week',
}

// until is when a choice ends, as an instant; empty for never. Today ends
// at the person's midnight, tomorrow when their next working day starts,
// this week at the midnight before Monday.
export function until(lasts: Lasts, now: number, zone: string, hours?: WorkingHours): string {
  const minutes = { '30m': 30, '1h': 60, '2h': 120, '4h': 240 }[lasts as '30m']
  if (minutes) return instant(now + minutes * 60_000)
  const today = dayKey(new Date(now), zone)
  switch (lasts) {
    case 'today':
      return localToInstant(addDays(today, 1), '00:00', zone)
    case 'tomorrow':
      return nextWorkStart(Date.parse(localToInstant(addDays(today, 1), '00:00', zone)) - 1, zone, hours)
    case 'week': {
      const left = 7 - days.indexOf(weekday(today))
      return localToInstant(addDays(today, left), '00:00', zone)
    }
  }
  return ''
}

export interface StatusArgs {
  kind: 'available' | 'dnd' | 'busy' | 'custom'
  emoji?: string
  text?: string
  until?: string
}

// dnd is people.status.set's arguments for Do not disturb
export function dnd(lasts: Lasts, now: number, zone: string, hours?: WorkingHours): StatusArgs {
  return { kind: 'dnd', until: until(lasts, now, zone, hours) }
}

// custom is a status with an emoji and a text; kind custom unless the
// person picked another
export function custom(o: { emoji?: string; text: string; kind?: StatusArgs['kind']; lasts: Lasts }, now: number, zone: string, hours?: WorkingHours): StatusArgs {
  return { kind: o.kind ?? 'custom', emoji: o.emoji?.trim() ?? '', text: o.text.trim(), until: until(o.lasts, now, zone, hours) }
}

export interface AwayForm {
  from: string // YYYY-MM-DD
  to: string // YYYY-MM-DD, inclusive for whole days
  allDay: boolean
  fromTime?: string // HH:MM, when not all day
  toTime?: string
  message?: string
  cover?: string
}

export interface AwayArgs {
  start: string
  end: string
  allDay: boolean
  message: string
  cover: string
}

// away is people.away.add's arguments: whole days run from the first
// day's midnight to the midnight after the last, in the person's zone
export function away(f: AwayForm, zone: string): AwayArgs {
  const start = f.allDay ? localToInstant(f.from, '00:00', zone) : localToInstant(f.from, f.fromTime || '00:00', zone)
  const end = f.allDay ? localToInstant(addDays(f.to, 1), '00:00', zone) : localToInstant(f.to, f.toTime || '00:00', zone)
  return { start, end, allDay: f.allDay, message: (f.message ?? '').trim(), cover: f.cover ?? '' }
}

// awayProblem says what is wrong with an away form, or nothing
export function awayProblem(f: AwayForm, zone: string): string {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(f.from) || !/^\d{4}-\d{2}-\d{2}$/.test(f.to)) return 'Give the first and last days'
  const a = away(f, zone)
  if (Date.parse(a.end) <= Date.parse(a.start)) return 'The end must be after the start'
  return ''
}

// behind says how far another zone is from the viewer's: "7 hours behind
// you", "5½ hours ahead of you", "same time as you"
export function behind(theirZone: string, viewerZone: string, at: number): string {
  const diff = offsetMinutes(new Date(at), theirZone) - offsetMinutes(new Date(at), viewerZone)
  if (diff === 0) return 'same time as you'
  const m = Math.abs(diff)
  const h = Math.floor(m / 60)
  const half = m % 60 === 30 ? '½' : m % 60 ? `:${String(m % 60).padStart(2, '0')}` : ''
  const amount = h === 0 && half === '½' ? '½ hour' : h === 0 ? `${m} minutes` : `${h}${half} hour${h === 1 && !half ? '' : 's'}`
  return `${amount} ${diff < 0 ? 'behind' : 'ahead of'} you`
}

// zoneCity names a zone by its city: America/Chicago is Chicago,
// America/Argentina/Buenos_Aires is Buenos Aires
export function zoneCity(zone: string): string {
  const last = zone.split('/').pop() ?? zone
  return last.replace(/_/g, ' ')
}

// zoneShort is the zone's short name at an instant where the language has
// one (CST, CET), else its offset (UTC+9)
export function zoneShort(zone: string, at: number, locale?: string): string {
  const short = new Intl.DateTimeFormat(locale, { timeZone: zone, timeZoneName: 'short' }).formatToParts(new Date(at)).find((p) => p.type === 'timeZoneName')?.value ?? ''
  if (short && !/^(GMT|UTC)/.test(short)) return short
  const m = offsetMinutes(new Date(at), zone)
  if (m === 0) return 'UTC'
  const h = Math.floor(Math.abs(m) / 60)
  const rest = Math.abs(m) % 60
  return `UTC${m < 0 ? '−' : '+'}${h}${rest ? `:${String(rest).padStart(2, '0')}` : ''}`
}

// localLine is a card's local time: "4:32 PM in Chicago (CST)", in the
// viewer's language when locale is left out
export function localLine(zone: string, at: number, locale?: string): string {
  const time = new Date(at).toLocaleTimeString(locale, { timeStyle: 'short', timeZone: zone })
  return `${time} in ${zoneCity(zone)} (${zoneShort(zone, at, locale)})`
}

// awayRange is an away period's dates as a card shows them: whole days in
// the person's own zone ("Dec 20 – Jan 2", the end being the midnight after
// the last day), else the times in the viewer's ("Dec 20, 9:00 AM – 5:00 PM")
export function awayRange(a: { start: string; end: string; allDay?: boolean }, theirZone: string, viewerZone: string, locale?: string): string {
  const s = Date.parse(a.start)
  const e = Date.parse(a.end)
  if (Number.isNaN(s) || Number.isNaN(e)) return ''
  const loc = locale
  if (a.allDay) {
    const first = new Date(s).toLocaleDateString(loc, { month: 'short', day: 'numeric', timeZone: theirZone })
    const last = new Date(e - 1).toLocaleDateString(loc, { month: 'short', day: 'numeric', timeZone: theirZone })
    return first === last ? first : `${first} – ${last}`
  }
  const day = (t: number) => new Date(t).toLocaleDateString(loc, { month: 'short', day: 'numeric', timeZone: viewerZone })
  const time = (t: number) => new Date(t).toLocaleTimeString(loc, { timeStyle: 'short', timeZone: viewerZone })
  return day(s) === day(e) ? `${day(s)}, ${time(s)} – ${time(e)}` : `${day(s)}, ${time(s)} – ${day(e)}, ${time(e)}`
}
