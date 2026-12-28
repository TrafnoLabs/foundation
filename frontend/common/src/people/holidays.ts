// The tenant's holidays in the browser (forge 26l-5): how a holiday may come
// back, said for its own date, and the US federal ones to pick from. Which
// days are off in a year is worked out by the server (people.holidays).
// Pure, so `yarn test` checks it (holidays.test.ts).

import { addDays, dayNames, weekday } from './status.ts'

export type Repeats = 'once' | 'yearly' | 'weekday' | 'lastWeekday' | 'easter'
export type Observed = 'same' | 'nearest' | 'monday'

// A holiday as people.holidays gives it; date is its first day, YYYY-MM-DD
export interface Holiday {
  id: string
  name: string
  date: string
  days: number
  repeats: Repeats
  observed: Observed
}

// One date off; moved is the date the holiday itself falls on, when another
// is off for it
export interface HolidayDay {
  date: string
  name: string
  holiday: string
  moved?: string
}

const months = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December']
const nth = ['first', 'second', 'third', 'fourth']

const iso = (y: number, m: number, d: number) => new Date(Date.UTC(y, m - 1, d)).toISOString().slice(0, 10)
const parts = (date: string) => date.split('-').map(Number)
const between = (a: string, b: string) => Math.round((Date.parse(b) - Date.parse(a)) / 86_400_000)

export const isDate = (s: string) => /^\d{4}-\d{2}-\d{2}$/.test(s) && Number.isFinite(Date.parse(s)) && iso(...(parts(s) as [number, number, number])) === s

// easter is Easter Sunday, by the same computus as the server's
export function easter(year: number): string {
  const a = year % 19
  const b = Math.floor(year / 100)
  const c = year % 100
  const g = Math.floor((8 * b + 13) / 25)
  const h = (19 * a + b - Math.floor(b / 4) - g + 15) % 30
  const l = (32 + 2 * (b % 4) + 2 * Math.floor(c / 4) - h - (c % 4)) % 7
  const m = Math.floor((a + 11 * h + 22 * l) / 451)
  const n = h + l - 7 * m + 114
  return iso(year, Math.floor(n / 31), (n % 31) + 1)
}

// repeatText says how a holiday on date comes back
export function repeatText(repeats: Repeats, date: string): string {
  const [y, m, d] = parts(date)
  const day = dayNames[weekday(date)]
  const week = Math.floor((d - 1) / 7)
  switch (repeats) {
    case 'yearly':
      return `Every ${months[m - 1]} ${d}`
    case 'weekday':
      return `Every ${week < 4 ? nth[week] : 'last'} ${day} of ${months[m - 1]}`
    case 'lastWeekday':
      return `Every last ${day} of ${months[m - 1]}`
    case 'easter': {
      const n = between(easter(y), date)
      if (n === 0) return 'Every Easter Sunday'
      return `Every year, ${Math.abs(n)} ${Math.abs(n) === 1 ? 'day' : 'days'} ${n < 0 ? 'before' : 'after'} Easter`
    }
  }
  return 'Once'
}

// repeatChoices are the ways a holiday on date may come back; the last
// weekday only in a month's last seven days, and Easter only near it
export function repeatChoices(date: string): Repeats[] {
  if (!isDate(date)) return ['once']
  const [y, m, d] = parts(date)
  const out: Repeats[] = ['once', 'yearly']
  if (d <= 28) out.push('weekday')
  if (parts(addDays(date, 7))[1] !== m) out.push('lastWeekday')
  const n = between(easter(y), date)
  if (n >= -52 && n <= 61) out.push('easter')
  return out
}

export const observedText: Record<Observed, string> = {
  same: 'That day itself',
  nearest: 'The nearest weekday (Friday or Monday)',
  monday: 'The Monday after',
}

// lastDay is the last day of a holiday of several days
export const lastDay = (h: Pick<Holiday, 'date' | 'days'>) => addDays(h.date, Math.max(1, h.days) - 1)

// nthWeekday is a month's nth weekday (day 0 is Sunday); the last when n is 0
function nthWeekday(year: number, month: number, day: number, n: number): string {
  if (n === 0) {
    const last = new Date(Date.UTC(year, month, 0))
    return iso(year, month, last.getUTCDate() - ((last.getUTCDay() - day + 7) % 7))
  }
  const first = new Date(Date.UTC(year, month - 1, 1)).getUTCDay()
  return iso(year, month, 1 + ((day - first + 7) % 7) + 7 * (n - 1))
}

export type NewHoliday = Pick<Holiday, 'name' | 'date' | 'repeats' | 'observed'>

// usFederal are the holidays of US federal offices (5 U.S.C. 6103), first in
// year: one on a weekend is kept on the nearest weekday
export function usFederal(year: number): NewHoliday[] {
  const on = (name: string, month: number, day: number): NewHoliday => ({ name, date: iso(year, month, day), repeats: 'yearly', observed: 'nearest' })
  const nthOf = (name: string, month: number, day: number, n: number): NewHoliday => ({
    name,
    date: nthWeekday(year, month, day, n),
    repeats: n ? 'weekday' : 'lastWeekday',
    observed: 'same',
  })
  return [
    on("New Year's Day", 1, 1),
    nthOf('Martin Luther King Jr. Day', 1, 1, 3),
    nthOf("Washington's Birthday", 2, 1, 3),
    nthOf('Memorial Day', 5, 1, 0),
    on('Juneteenth', 6, 19),
    on('Independence Day', 7, 4),
    nthOf('Labor Day', 9, 1, 1),
    nthOf('Columbus Day', 10, 1, 2),
    on('Veterans Day', 11, 11),
    nthOf('Thanksgiving Day', 11, 4, 4),
    on('Christmas Day', 12, 25),
  ]
}

// dayText is a date as people read it, in the browser's language
export function dayText(date: string, options: Intl.DateTimeFormatOptions = { weekday: 'short', month: 'short', day: 'numeric', year: 'numeric' }): string {
  return new Date(`${date}T00:00:00Z`).toLocaleDateString(undefined, { ...options, timeZone: 'UTC' })
}

export interface Listed extends Holiday {
  next?: HolidayDay // its next day off; none when it is over
}

// listed is the holidays by their next day off, those over at the end; days
// are the days off from today
export function listed(holidays: readonly Holiday[], days: readonly HolidayDay[]): Listed[] {
  const next = new Map<string, HolidayDay>()
  for (const d of days) if (!next.has(d.holiday)) next.set(d.holiday, d)
  return holidays
    .map((h) => ({ ...h, next: next.get(h.id) }))
    .sort((a, b) => (a.next && b.next ? a.next.date.localeCompare(b.next.date) : a.next ? -1 : b.next ? 1 : b.date.localeCompare(a.date)))
}
