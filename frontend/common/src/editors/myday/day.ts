// What My day shows (forge 79c-1), from what myday.mine gives. Kept free of
// React and the services so `node --test` runs its tests.

export type Part = 'waiting' | 'ready' | 'none' | 'silent'

export interface DayEvent {
  id: string
  title: string // empty when only that the time is taken may be seen
  start: string
  end: string
  allDay?: boolean
  location?: string
  calendar?: string
  on: string[]
  link?: string
}
export interface DayTask {
  id: string
  title: string
  due: string
  priority?: string
  link: string
}
export interface DayNotice {
  id: string
  title: string
  body?: string
  link?: string
  created?: string
}
// One thing in an application's section (099-120)
export interface DayItem {
  id: string
  title: string
  detail?: string
  due?: string // a date, or an instant
  on: string
  late?: boolean
  link?: string
}
export interface DaySection {
  app: string
  query: string
  title: string
  state: Part
  items: DayItem[]
  more?: number // than are given
}
export interface TenantDay {
  id: string
  name: string
  personal?: boolean
  current?: boolean
  asks?: boolean // for two-factor sign-in, before anything of it is shown
  calendar: Part
  events: DayEvent[]
  tasks: Part
  due: DayTask[]
  notices: Part
  notifications: DayNotice[]
  sections: DaySection[] // what its other applications add
}
export interface MyDay {
  today: string
  tomorrow: string
  tenants: TenantDay[]
}

export type RowOf<T> = T & { tenant: TenantDay; key: string }

// The colours tenants are told apart by, as the theme names them; red last,
// since it says that something is wrong
export const palette = ['primary', 'success', 'warning', 'info', 'secondary', 'error'] as const
export type Color = (typeof palette)[number]

// Each tenant's colour: by its id, so that it keeps it when it is renamed or
// another is joined
export function colorsOf(tenants: readonly { id: string }[]): Map<string, Color> {
  const ids = tenants.map((t) => t.id).sort((a, b) => a.length - b.length || (a < b ? -1 : a > b ? 1 : 0))
  return new Map(ids.map((id, i) => [id, palette[i % palette.length]]))
}

function joined<T extends { id: string }>(day: MyDay, of: (t: TenantDay) => readonly T[]): RowOf<T>[] {
  return day.tenants.flatMap((tenant) => of(tenant).map((x) => ({ ...x, tenant, key: `${tenant.id}/${x.id}` })))
}

const by = (a: string | undefined, b: string | undefined) => (a ?? '').localeCompare(b ?? '')

// One day's events of every tenant: whole days first, then by when they start
export function eventsOn(day: MyDay, date: string): RowOf<DayEvent>[] {
  return joined(day, (t) => t.events.filter((e) => e.on.includes(date))).sort(
    (a, b) => Number(!!b.allDay) - Number(!!a.allDay) || by(a.start, b.start) || by(a.end, b.end) || by(a.key, b.key),
  )
}

// The tasks due on one of the days; today's hold what is overdue, first
export function tasksOn(day: MyDay, date: string): RowOf<DayTask>[] {
  return joined(day, (t) => t.due.filter((x) => (date === day.today ? x.due <= date : x.due === date))).sort((a, b) => by(a.due, b.due) || by(a.title, b.title) || by(a.key, b.key))
}

export interface DayGroup {
  key: string
  title: string
  items: RowOf<DayItem>[]
  more: number
}

// What the applications add to one of the days: a group for each section that
// has something then, the same one of several tenants together, late first
export function groupsOn(day: MyDay, date: string): DayGroup[] {
  const groups = new Map<string, DayGroup>()
  for (const tenant of day.tenants) {
    for (const s of tenant.sections) {
      const items = s.items.filter((x) => x.on === date).map((x) => ({ ...x, tenant, key: `${tenant.id}/${s.query}/${x.id}` }))
      // what is past those given comes after them, so under the later day
      const more = date === (s.items.at(-1)?.on ?? day.today) ? (s.more ?? 0) : 0
      if (items.length + more === 0) continue
      const key = `${s.query}/${s.title}`
      const group = groups.get(key) ?? { key, title: s.title, items: [], more: 0 }
      group.items.push(...items)
      group.more += more
      groups.set(key, group)
    }
  }
  const at = (x: DayItem) => (x.due ? Date.parse(x.due) : Infinity)
  for (const g of groups.values()) g.items.sort((a, b) => Number(!!b.late) - Number(!!a.late) || (at(a) === at(b) ? 0 : at(a) - at(b)))
  return [...groups.values()].sort((a, b) => by(a.title, b.title) || by(a.key, b.key))
}

// How many things of one section are shown before the rest are asked for: with
// a dozen applications, one long list would push the others off the screen
const few = 5

// The things of a section to show, and how many are behind Show more: never
// a button for one row, which takes the same room
export function shownOf<T>(items: readonly T[], all: boolean): { shown: readonly T[]; hidden: number } {
  return all || items.length <= few + 1 ? { shown: items, hidden: 0 } : { shown: items.slice(0, few), hidden: items.length - few }
}

// When a thing of a section is due, in the reader's zone: a time of its day,
// or since when it is late; undefined when only the day is known
export function dueOf(x: Pick<DayItem, 'due' | 'late'>, zone: string, locale?: string): string | undefined {
  if (!x.due) return undefined
  const timed = x.due.length > 10
  if (x.late) return `Overdue since ${shortDate(timed ? dateIn(new Date(x.due), zone) : x.due, locale)}`
  return timed ? new Date(x.due).toLocaleTimeString(locale, { timeStyle: 'short', timeZone: zone }) : undefined
}

// A date without its weekday, December 26
export function shortDate(date: string, locale?: string): string {
  return new Date(`${date}T12:00:00Z`).toLocaleDateString(locale, { month: 'long', day: 'numeric', timeZone: 'UTC' })
}

// What is not read yet, the newest first
export function noticesOf(day: MyDay): RowOf<DayNotice>[] {
  return joined(day, (t) => t.notifications).sort((a, b) => by(b.created, a.created) || by(a.key, b.key))
}

// What is wrong with a tenant's answer, in words; undefined when all came
export function trouble(t: TenantDay): string | undefined {
  if (t.asks) return 'asks for two-factor sign-in first'
  const parts: [string, Part][] = [
    ['events', t.calendar],
    ['tasks', t.tasks],
    ['notifications', t.notices],
    ...t.sections.map((s): [string, Part] => [s.title.toLowerCase(), s.state]),
  ]
  const silent = parts.filter(([, p]) => p === 'silent').map(([name]) => name)
  if (silent.length === 0) return undefined
  if (silent.length === parts.length) return 'does not answer'
  return `does not give its ${silent.length > 2 ? `${silent.slice(0, -1).join(', ')} and ${silent.at(-1)}` : silent.join(' and ')}`
}

export function waiting(day: MyDay): boolean {
  return day.tenants.some((t) => !t.asks && [t.calendar, t.tasks, t.notices, ...t.sections.map((s) => s.state)].includes('waiting'))
}

// When an event is on one of the days, in the reader's zone: "9:00 AM – 10:00
// AM", and for one that began before the day or goes on after it "until
// 2:00 AM", "from 10:00 PM" or "All day"
export function whenOf(e: Pick<DayEvent, 'start' | 'end' | 'allDay'>, date: string, zone: string, locale?: string): string {
  if (e.allDay) return 'All day'
  const time = (at: string) => new Date(at).toLocaleTimeString(locale, { timeStyle: 'short', timeZone: zone })
  const starts = dateIn(new Date(e.start), zone)
  // midnight ends the day before
  const ends = e.start === e.end ? starts : dateIn(new Date(Date.parse(e.end) - 1), zone)
  if (starts < date && ends > date) return 'All day'
  if (starts < date) return `until ${time(e.end)}`
  if (ends > date) return `from ${time(e.start)}`
  return e.start === e.end ? time(e.start) : `${time(e.start)} – ${time(e.end)}`
}

// The date it is at an instant in a zone, 2026-12-29
export function dateIn(at: Date, zone: string): string {
  const p = new Intl.DateTimeFormat('en-US', { timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(at)
  const of = (type: string) => p.find((x) => x.type === type)?.value ?? ''
  return `${of('year')}-${of('month')}-${of('day')}`
}

// A date in words, Tuesday, December 29
export function dateText(date: string, locale?: string): string {
  return new Date(`${date}T12:00:00Z`).toLocaleDateString(locale, { weekday: 'long', month: 'long', day: 'numeric', timeZone: 'UTC' })
}
