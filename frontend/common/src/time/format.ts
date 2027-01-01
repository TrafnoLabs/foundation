// Times as chat shows them (forge 26l-1): an RFC 3339 instant in the
// viewer's zone and language, with the full date, time, zone and offset for
// a tooltip, and the viewer's local date for day dividers. Kept free of
// React for `yarn test`; TimeStamp.tsx draws it.

export type StampFormat = 'auto' | 'time' | 'date' | 'dateTime' | 'relative'

export interface StampOptions {
  now?: Date
  locale?: string
  zone?: string
}

const day = 24 * 3600 * 1000

function parse(value: unknown): Date | undefined {
  if (value instanceof Date) return Number.isNaN(value.getTime()) ? undefined : value
  if (typeof value !== 'string' || value === '') return undefined
  const d = new Date(value)
  return Number.isNaN(d.getTime()) ? undefined : d
}

// isDateOnly is whether value is a date without a time (2026-11-20). It names
// a day, not an instant, so it is that day in every zone, and is formatted in
// UTC, where parse puts its midnight (forge 099-038)
export function isDateOnly(value: unknown): boolean {
  return typeof value === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(value)
}

// dayKey is the local date of value in zone, YYYY-MM-DD ('' for a value
// that is not a time), so a list splits days at the viewer's midnight
export function dayKey(value: unknown, zone?: string): string {
  const d = parse(value)
  if (!d) return ''
  if (isDateOnly(value)) return value as string
  const parts = new Intl.DateTimeFormat('en-CA', { timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(d)
  const get = (t: string) => parts.find((p) => p.type === t)?.value ?? ''
  return `${get('year')}-${get('month')}-${get('day')}`
}

// daysBetween counts calendar days from key a to key b (b later is positive)
export function daysBetween(a: string, b: string): number {
  return Math.round((Date.parse(`${b}T00:00:00Z`) - Date.parse(`${a}T00:00:00Z`)) / day)
}

// nearness is whether value has passed, comes within the hour, or later (and
// for what is no time)
export function nearness(value: unknown, now: Date): 'past' | 'soon' | 'later' {
  const left = (parse(value)?.getTime() ?? Infinity) - now.getTime()
  return left <= 0 ? 'past' : left <= 3600 * 1000 ? 'soon' : 'later'
}

// quietText says how long it is since value, when something last moved, once
// that is after minutes or more; '' before then
export function quietText(value: unknown, after: number | undefined, now: Date, locale?: string): string {
  const since = (now.getTime() - (parse(value)?.getTime() ?? Infinity)) / 60000
  if (!after || !(since >= after)) return ''
  const [n, unit] = since < 60 ? [since, 'minute'] : since < 24 * 60 ? [since / 60, 'hour'] : [since / 1440, 'day']
  return `Quiet for ${new Intl.NumberFormat(locale, { style: 'unit', unit, unitDisplay: 'long', maximumFractionDigits: 0, roundingMode: 'floor' } as Intl.NumberFormatOptions).format(n)}`
}

const capital = (s: string) => (s ? s[0].toLocaleUpperCase() + s.slice(1) : s)

function relativeDay(n: number, locale?: string): string {
  return capital(new Intl.RelativeTimeFormat(locale, { numeric: 'auto' }).format(n, 'day'))
}

const units: [Intl.RelativeTimeFormatUnit, number][] = [
  ['year', 365 * 24 * 3600],
  ['month', 30 * 24 * 3600],
  ['week', 7 * 24 * 3600],
  ['day', 24 * 3600],
  ['hour', 3600],
  ['minute', 60],
]

function relative(d: Date, now: Date, locale?: string): string {
  const secs = Math.round((d.getTime() - now.getTime()) / 1000)
  const rtf = new Intl.RelativeTimeFormat(locale, { numeric: 'auto', style: 'short' })
  for (const [unit, size] of units) {
    if (Math.abs(secs) >= size) return rtf.format(Math.trunc(secs / size), unit)
  }
  return capital(new Intl.RelativeTimeFormat(locale, { numeric: 'auto' }).format(0, 'second'))
}

// dateText is stampText for a value that is only a date, d its midnight UTC
function dateText(value: string, d: Date, format: StampFormat, now: Date, { locale, zone }: StampOptions): string {
  const show = (f: Intl.DateTimeFormatOptions) => d.toLocaleDateString(locale, { ...f, timeZone: 'UTC' })
  const today = dayKey(now, zone)
  const ago = daysBetween(value, today)
  switch (format) {
    case 'time':
      return ''
    case 'date':
    case 'dateTime':
      return show({ dateStyle: 'medium' })
    case 'relative':
      return ago === 0 ? relativeDay(0, locale) : relative(d, new Date(`${today}T00:00:00Z`), locale)
  }
  if (ago === 0 || ago === 1) return relativeDay(-ago, locale)
  if (ago > 1 && ago < 7) return show({ weekday: 'short' })
  if (ago >= 0 && value.slice(0, 4) === today.slice(0, 4)) return show({ month: 'short', day: 'numeric' })
  return show({ month: 'short', day: 'numeric', year: 'numeric' })
}

// stampText is how a stamp reads: auto is the time today, Yesterday and the
// time, the weekday and time within the week, the date and time this year
// and the date before; '' for a value that is not a time. A value that is
// only a date reads the same way without a time of day
export function stampText(value: unknown, format: StampFormat = 'auto', o: StampOptions = {}): string {
  const d = parse(value)
  if (!d) return ''
  const { locale, zone } = o
  const now = o.now ?? new Date()
  if (isDateOnly(value)) return dateText(value as string, d, format, now, o)
  const time = () => d.toLocaleTimeString(locale, { timeStyle: 'short', timeZone: zone })
  switch (format) {
    case 'time':
      return time()
    case 'date':
      return d.toLocaleDateString(locale, { dateStyle: 'medium', timeZone: zone })
    case 'dateTime':
      return d.toLocaleString(locale, { dateStyle: 'medium', timeStyle: 'short', timeZone: zone })
    case 'relative':
      return relative(d, now, locale)
  }
  const ago = daysBetween(dayKey(d, zone), dayKey(now, zone))
  if (ago === 0) return time()
  if (ago === 1) return `${relativeDay(-1, locale)} ${time()}`
  if (ago > 1 && ago < 7) return `${d.toLocaleDateString(locale, { weekday: 'short', timeZone: zone })} ${time()}`
  const sameYear = dayKey(d, zone).slice(0, 4) === dayKey(now, zone).slice(0, 4)
  if (sameYear && ago >= 0) return d.toLocaleString(locale, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit', timeZone: zone })
  return d.toLocaleDateString(locale, { month: 'short', day: 'numeric', year: 'numeric', timeZone: zone })
}

// offsetMinutes is zone's offset from UTC at value, in minutes (−360 for
// Chicago in winter)
export function offsetMinutes(value: unknown, zone?: string): number {
  const d = parse(value)
  if (!d) return 0
  const parts = new Intl.DateTimeFormat('en-US', { timeZone: zone, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric', second: 'numeric' }).formatToParts(d)
  const get = (t: string) => Number(parts.find((p) => p.type === t)?.value ?? 0)
  const local = Date.UTC(get('year'), get('month') - 1, get('day'), get('hour') % 24, get('minute'), get('second'))
  return Math.round((local - Math.floor(d.getTime() / 1000) * 1000) / 60000)
}

// offsetText is UTC−6, UTC+5:30 or UTC
export function offsetText(minutes: number): string {
  if (minutes === 0) return 'UTC'
  const sign = minutes < 0 ? '−' : '+'
  const m = Math.abs(minutes)
  const h = Math.floor(m / 60)
  return `UTC${sign}${h}${m % 60 ? `:${String(m % 60).padStart(2, '0')}` : ''}`
}

// stampTitle is a stamp's tooltip: the full date and time with seconds, the
// zone's short name where the language has one, and its offset; the full
// date alone for a value that is only a date
export function stampTitle(value: unknown, o: StampOptions = {}): string {
  const d = parse(value)
  if (!d) return ''
  const { locale, zone } = o
  if (isDateOnly(value)) return d.toLocaleDateString(locale, { dateStyle: 'full', timeZone: 'UTC' })
  const main = d.toLocaleString(locale, { dateStyle: 'full', timeStyle: 'medium', timeZone: zone })
  const short = new Intl.DateTimeFormat(locale, { timeZone: zone, timeZoneName: 'short' }).formatToParts(d).find((p) => p.type === 'timeZoneName')?.value ?? ''
  const off = offsetText(offsetMinutes(d, zone))
  return /^(GMT|UTC)/.test(short) || short === '' ? `${main} (${off})` : `${main} ${short} (${off})`
}

// dayLabel is a day divider's text: Today, Yesterday, the weekday within
// the week, the month and day this year, else with the year
export function dayLabel(value: unknown, o: StampOptions = {}): string {
  const d = parse(value)
  if (!d) return ''
  const { locale } = o
  const now = o.now ?? new Date()
  const key = dayKey(value, o.zone)
  const today = dayKey(now, o.zone)
  const zone = isDateOnly(value) ? 'UTC' : o.zone
  const ago = daysBetween(key, today)
  if (ago === 0 || ago === 1) return relativeDay(-ago, locale)
  if (ago > 1 && ago < 7) return d.toLocaleDateString(locale, { weekday: 'long', timeZone: zone })
  const sameYear = key.slice(0, 4) === today.slice(0, 4)
  return d.toLocaleDateString(locale, sameYear ? { month: 'long', day: 'numeric', timeZone: zone } : { month: 'long', day: 'numeric', year: 'numeric', timeZone: zone })
}

// dividers says, for rows in display order, which start a new local day:
// the first row, and every row whose day differs from the row above it
export function dividers(values: unknown[], zone?: string): boolean[] {
  let last = '\0'
  return values.map((v) => {
    const k = dayKey(v, zone)
    const starts = k !== '' && k !== last
    if (k !== '') last = k
    return starts
  })
}
