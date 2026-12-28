// mui.yearCalendar's days (forge 83a-2), pure so they are tested with
// node --test: a year as twelve months of weeks, which days a press or a
// drag covers, and where the arrow keys go. Days are plain YYYY-MM-DD, never
// a time of any zone.

export type DayKind = 'taken' | 'paid' | 'offered'

export interface MarkedDay {
  date: string
  kind: DayKind
  title?: string
}

export interface Month {
  key: string // YYYY-MM
  name: string
  weeks: (string | null)[][] // seven days each, null outside the month
}

const pad = (n: number) => String(n).padStart(2, '0')
const keyOf = (d: Date) => `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`
const dateOf = (key: string) => new Date(`${key}T00:00:00Z`)
const ISO = /^\d{4}-\d{2}-\d{2}$/

export const isDay = (v: unknown): v is string => typeof v === 'string' && ISO.test(v) && keyOf(dateOf(v)) === v

export function addDays(key: string, n: number): string {
  const d = dateOf(key)
  d.setUTCDate(d.getUTCDate() + n)
  return keyOf(d)
}

// The same day some months on, or that month's last
export function addMonths(key: string, n: number): string {
  const [y, m, day] = key.split('-').map(Number)
  const last = new Date(Date.UTC(y, m + n, 0)).getUTCDate()
  return keyOf(new Date(Date.UTC(y, m - 1 + n, Math.min(day, last))))
}

// The weekday a week starts on where the reader is: 0 for Sunday
export function firstWeekday(locale?: string): number {
  try {
    const l = new Intl.Locale(locale ?? new Intl.DateTimeFormat().resolvedOptions().locale) as Intl.Locale & { getWeekInfo?(): { firstDay: number }; weekInfo?: { firstDay: number } }
    return ((l.getWeekInfo?.() ?? l.weekInfo)?.firstDay ?? 7) % 7
  } catch {
    return 0
  }
}

export function monthsOf(year: number, first: number, locale?: string): Month[] {
  const named = new Intl.DateTimeFormat(locale, { month: 'long', timeZone: 'UTC' })
  return Array.from({ length: 12 }, (_, m) => {
    const start = new Date(Date.UTC(year, m, 1))
    const count = new Date(Date.UTC(year, m + 1, 0)).getUTCDate()
    const cells: (string | null)[] = Array.from({ length: (start.getUTCDay() - first + 7) % 7 }, () => null)
    for (let d = 1; d <= count; d++) cells.push(`${year}-${pad(m + 1)}-${pad(d)}`)
    while (cells.length % 7) cells.push(null)
    const weeks = []
    for (let i = 0; i < cells.length; i += 7) weeks.push(cells.slice(i, i + 7))
    return { key: `${year}-${pad(m + 1)}`, name: named.format(start), weeks }
  })
}

export function weekdayNames(first: number, locale?: string): { short: string; long: string }[] {
  const of = (weekday: 'narrow' | 'long') => new Intl.DateTimeFormat(locale, { weekday, timeZone: 'UTC' })
  const [narrow, long] = [of('narrow'), of('long')]
  // 1 February 2026 was a Sunday
  return Array.from({ length: 7 }, (_, i) => new Date(Date.UTC(2026, 1, 1 + first + i))).map((d) => ({ short: narrow.format(d), long: long.format(d) }))
}

// The marked days by date; anything that is no day is left out
export function daysFrom(v: unknown): Map<string, MarkedDay> {
  const out = new Map<string, MarkedDay>()
  for (const r of Array.isArray(v) ? (v as Record<string, unknown>[]) : []) {
    if (!r || !isDay(r.date)) continue
    const kind: DayKind = r.kind === 'paid' || r.kind === 'offered' ? r.kind : 'taken'
    out.set(r.date, { date: r.date, kind, title: typeof r.title === 'string' ? r.title : undefined })
  }
  return out
}

// A run in order, however it was dragged
export const runOf = (a: string, b: string): { from: string; to: string } => (a <= b ? { from: a, to: b } : { from: b, to: a })

// The day a key goes to, kept in the year; undefined for a key that moves nothing
export function step(day: string, key: string, year: number): string | undefined {
  const moves: Record<string, () => string> = { ArrowLeft: () => addDays(day, -1), ArrowRight: () => addDays(day, 1), ArrowUp: () => addDays(day, -7), ArrowDown: () => addDays(day, 7), PageUp: () => addMonths(day, -1), PageDown: () => addMonths(day, 1), Home: () => `${year}-01-01`, End: () => `${year}-12-31` }
  const to = moves[key]?.()
  if (to === undefined) return undefined
  return to < `${year}-01-01` || to > `${year}-12-31` ? day : to
}

// A day in full, with what it is, for a screen reader and its tooltip
export function dayName(day: string, mark: MarkedDay | undefined, words: Record<DayKind, string>, locale?: string): string {
  const full = new Intl.DateTimeFormat(locale, { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' }).format(dateOf(day))
  return [full, mark?.title, mark && words[mark.kind]].filter(Boolean).join(', ')
}
